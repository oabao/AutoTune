package jsadapter

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件把「一次 Node 程序的性能证据采集」收口成一件事：跑两次、解析、落盘成
// 模型能直接读的诊断文件。
//
// # 为什么是两次运行，而不是一次
//
// 采集手段本身会改变被测对象，这在本机实测过（js-demo / workers=4 / rounds=5）：
//
//	不注入                 latency_ms ≈ 120~143
//	仅 --cpu-prof          latency_ms ≈ 171~199   （+40%）
//	仅 --require 探针       latency_ms ≈ 236~255   （+90%，因为每个新 worker 都要加载一次模块）
//	探针把自己从 worker execArgv 摘掉  latency_ms ≈ 107~139   （回到基线）
//
// 任何单一运行要么「时间口径失真」，要么「拿不到调用树」。因此拆成两次，各司其职：
//
//	运行 A（低开销）：只装主线程探针，且探针把自己从子线程 execArgv 里摘掉。
//	  → 用于一切**绝对时长**：进程墙钟、CPU 时间、事件循环 active/idle、Worker 生命周期。
//	运行 B（含采样）：--cpu-prof + 向 worker 注入探针。
//	  → 用于一切**结构与占比**：主线程调用树、按文件归因、worker 线程内部画像。
//
// 两次的墙钟差值就是「采集自身开销」，会被写进诊断文件首节显式披露。
// 不做这一步，报告里那些被采样器抬高的数字迟早会被当成结论用。

// evidenceRunFile 是运行 A 的证据文件名。
const (
	evidenceRuntimeFile      = "runtime.json"
	evidenceInstrumentedFile = "runtime-instrumented.json"
	evidenceMainProfileFile  = "main-thread.cpuprofile"
	evidenceDiagnosticsMD    = "diagnostics.md"
	evidenceDiagnosticsJSON  = "diagnostics.json"
)

// evidenceBundle 是一次证据采集的全部产物（落盘前在内存里组装）。
type evidenceBundle struct {
	// 采集元信息
	Entry    string
	Args     []string
	Node     string
	Platform string
	Root     string
	RelDir   string

	// 运行 A：低开销运行（只用主线程探针）
	Attribution *probeReport
	CommandA    string
	// ReproduceCommand 是**不含探针**的等价运行命令：给 agent 复现负载用。
	ReproduceCommand string
	OutputA          string
	ProgramSelf      *jsResult
	SelfOverhead     float64

	// 运行 B：含 CPU 采样与 worker 注入
	Instrumented  *probeReport
	CommandB      string
	MainProfile   *cpuProfileDoc
	WorkerProfile workerProfileSummary

	// Notes 记录采集过程中的降级（某一步失败但整体仍可用）。
	Notes []string
}

// CollectEvidence 采集本程序的结构化性能诊断材料并落盘。
//
// 落盘位置固定在工程根之下：`.rsi/evidence/`（diagnostics.md / diagnostics.json 及原始样本）。
// 返回的 Data 同时给出热点函数名（兼容既有函数级 Patch 路径）与诊断文件路径（供 agent 阅读）。
func (a *Adapter) CollectEvidence(ctx *adapter.Context) (*adapter.Result, error) {
	dir := adapter.ContractWorkDir(ctx)
	proj, err := detectProject(dir)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	root := proj.Root

	probeAbs, err := installProbe(root)
	if err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}
	if _, err := ensureEvidenceDir(root); err != nil {
		return adapter.NewFailedResult(err.Error()), nil
	}

	b := &evidenceBundle{
		Entry:    relTo(root, proj.Entry),
		Root:     root,
		RelDir:   filepath.ToSlash(evidenceOutputDir()),
		Platform: "",
	}

	// ---- 运行 A：低开销，只做主线程观测 ----
	passA, err := a.runProbePass(ctx, proj, probeAbs, probePassOptions{
		outFile:       evidenceRuntimeFile,
		workerProfile: false,
	})
	b.CommandA = passA.Command
	b.ReproduceCommand = passA.PlainCommand
	outA := passA.Output
	b.OutputA = truncateText(string(outA), 4000)
	if err != nil {
		// 运行 A 失败 ⇒ 没有可信的时间口径，整个证据不可用：直接失败并把原始输出带回。
		return adapter.NewFailedResult("运行时证据采集失败（主运行）: " + err.Error() + "\n" + b.OutputA), nil
	}
	b.Attribution = readProbeReport(filepath.Join(root, evidenceOutputDir(), evidenceRuntimeFile))
	if b.Attribution == nil {
		b.Notes = append(b.Notes, "运行 A 没有产出探针数据（runtime.json 缺失或无法解析）：时间去向与 Worker 生命周期两节将缺失")
	} else {
		b.Node = b.Attribution.Node
		b.Platform = b.Attribution.Platform
		b.Args = b.Attribution.Args
		// 程序自报的指标也一并留档：模型看到的「基线数字」和这里的自报值必须能对上。
		if raw, ok := extractJSONObject(outA); ok {
			var res jsResult
			if jerr := json.Unmarshal(raw, &res); jerr == nil {
				b.ProgramSelf = &res
			}
		}
	}

	// ---- 运行 B：--cpu-prof + worker 注入（结构证据） ----
	passB, berr := a.runProbePass(ctx, proj, probeAbs, probePassOptions{
		outFile:       evidenceInstrumentedFile,
		workerProfile: true,
		cpuProfile:    true,
	})
	b.CommandB = passB.Command
	if berr != nil {
		// 运行 B 失败不致命：绝对时长来自运行 A，缺的只是调用树。
		b.Notes = append(b.Notes, "运行 B（--cpu-prof + worker 注入）失败："+berr.Error()+"；调用树与 worker 内部画像两节将缺失")
	} else {
		b.Instrumented = readProbeReport(filepath.Join(root, evidenceOutputDir(), evidenceInstrumentedFile))
		profPath := filepath.Join(root, evidenceOutputDir(), evidenceMainProfileFile)
		if data, rerr := os.ReadFile(profPath); rerr == nil {
			doc, perr := parseFullCPUProfile(data)
			if perr != nil {
				b.Notes = append(b.Notes, "主线程 .cpuprofile 解析失败："+perr.Error())
			} else {
				b.MainProfile = doc
			}
		} else {
			b.Notes = append(b.Notes, "主线程 .cpuprofile 未生成："+rerr.Error())
		}
		b.WorkerProfile = loadWorkerProfiles(filepath.Join(root, evidenceOutputDir()))
		if b.WorkerProfile.Files == 0 {
			b.Notes = append(b.Notes, "未采集到 worker 内部画像（程序可能没有创建线程，或线程不支持预加载）")
		}
	}

	// 采集自身开销：用同一负载两次运行的墙钟差表达（百分比，避免绝对值误导）。
	if b.Attribution != nil && b.Instrumented != nil && b.Attribution.Total.WallMs > 0 {
		b.SelfOverhead = percentOf(b.Instrumented.Total.WallMs-b.Attribution.Total.WallMs, b.Attribution.Total.WallMs)
	}

	hotspots := b.hotspots()
	markdown := b.renderMarkdown()
	mdPath := filepath.Join(root, evidenceOutputDir(), evidenceDiagnosticsMD)
	jsonPath := filepath.Join(root, evidenceOutputDir(), evidenceDiagnosticsJSON)
	if werr := os.WriteFile(mdPath, []byte(markdown), 0o644); werr != nil {
		return adapter.NewFailedResult("写入诊断文件失败: " + werr.Error()), nil
	}
	if werr := os.WriteFile(jsonPath, b.renderJSON(hotspots), 0o644); werr != nil {
		b.Notes = append(b.Notes, "写入 diagnostics.json 失败："+werr.Error())
	}

	return &adapter.Result{
		Status: adapter.StatusSuccess,
		Data: map[string]interface{}{
			"hotspots":          hotspots,
			"diagnostics_path":  mdPath,
			"diagnostics_rel":   filepath.ToSlash(filepath.Join(evidenceOutputDir(), evidenceDiagnosticsMD)),
			"evidence_dir":      filepath.Join(root, evidenceOutputDir()),
			"summary":           b.summaryLine(),
			"reproduce_command": b.ReproduceCommand,
		},
	}, nil
}

// probePassOptions 描述一次采集运行的开关。
type probePassOptions struct {
	// outFile 是探针输出文件名（相对工程根，形如 `.rsi/evidence/runtime.json`）。
	outFile string
	// workerProfile 为 true 时保留向 worker 注入的探针（会抬高 worker 启动开销）。
	workerProfile bool
	// cpuProfile 为 true 时附加 --cpu-prof（采样主线程 CPU）。
	cpuProfile bool
}

// probePassResult 是一次采集运行的观测结果。
type probePassResult struct {
	// Output 是目标程序的合并输出（stdout+stderr）。
	Output []byte
	// Command 是实际执行的命令行（含探针注入）。
	Command string
	// PlainCommand 是等价的「不注入探针」的命令行，供 agent 复现负载。
	PlainCommand string
}

// buildProbeSpec 构造一次带探针的运行命令（纯函数，不执行）。
//
// 与执行分开的理由：命令里的路径表达是「容器能否跑起来」的关键（宿主绝对路径在容器里
// 不存在），而这类正确性不该靠「真的起一个容器」来验证 —— 那既慢又依赖本机有镜像。
// 拆出来之后可以把它当纯字符串断言（见 evidence_test.go 的容器路径用例）。
func (a *Adapter) buildProbeSpec(ctx *adapter.Context, proj *project, probeAbs string, opt probePassOptions) (*runSpec, string, error) {
	spec, err := a.newRunSpec(ctx, runModeBench)
	if err != nil {
		return nil, "", err
	}
	plain := spec.command()
	runEnv := ctx.RuntimeEnvironment()
	// 探针路径必须表达成「在 runtime 环境内可用」的形式：本地是绝对路径，
	// 容器内则是相对挂载点（./.rsi/probe/rsi_probe.cjs），否则容器里找不到模块。
	probeArg, perr := adapter.MustEnvPath(runEnv, proj.Root, probeAbs, "探针模块")
	if perr != nil {
		return nil, "", perr
	}

	outFileRel := filepath.ToSlash(filepath.Join(evidenceOutputDir(), opt.outFile))
	flags := []string{"--require", probeArg}
	if opt.cpuProfile {
		// 目录与文件名都用相对路径：node 的 cwd 就是工程根，本地与容器一致。
		flags = append(flags,
			"--cpu-prof",
			"--cpu-prof-dir="+filepath.ToSlash(evidenceOutputDir()),
			"--cpu-prof-name="+evidenceMainProfileFile,
		)
	}

	// V8 flag 必须位于入口文件之前；插在 V8 参数之后、入口之前，保持命令行可读。
	insertAt := 0
	if spec.UsesNode {
		insertAt = len(v8SettingsOf(ctx).flags())
	}
	if insertAt > len(spec.Args) {
		insertAt = len(spec.Args)
	}
	args := make([]string, 0, len(spec.Args)+len(flags))
	args = append(args, spec.Args[:insertAt]...)
	args = append(args, flags...)
	args = append(args, spec.Args[insertAt:]...)

	// 探针环境变量放在最后：sh 的多重赋值是「后者覆盖前者」，这样即使调用方在
	// ctx.Environment 里写了同名变量，也无法把证据写到自己没预期的位置去。
	spec.Env = append(spec.Env, [2]string{"RSI_PROBE_OUT", outFileRel})
	if opt.workerProfile {
		spec.Env = append(spec.Env, [2]string{"RSI_PROBE_WORKER_PROFILE", "1"})
	}

	probeSpec := &runSpec{Dir: spec.Dir, Bin: spec.Bin, Args: args, Env: spec.Env, Entry: spec.Entry, UsesNode: spec.UsesNode}
	return probeSpec, plain, nil
}

// runProbePass 执行一次带探针的运行。
func (a *Adapter) runProbePass(ctx *adapter.Context, proj *project, probeAbs string, opt probePassOptions) (probePassResult, error) {
	probeSpec, plain, err := a.buildProbeSpec(ctx, proj, probeAbs, opt)
	if err != nil {
		return probePassResult{}, err
	}
	out, runErr := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), probeSpec.Dir,
		probeSpec.command(), programTimeoutSeconds(ctx))
	return probePassResult{Output: out, Command: probeSpec.command(), PlainCommand: plain}, runErr
}

// readProbeReport 读取探针输出的主线程证据（缺失或损坏返回 nil，由调用方降级）。
func readProbeReport(path string) *probeReport {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var r probeReport
	if jerr := json.Unmarshal(data, &r); jerr != nil {
		return nil
	}
	if r.Schema == "" {
		return nil
	}
	return &r
}

// loadWorkerProfiles 读取证据目录下所有 worker 内部画像（按 threadId 升序）。
func loadWorkerProfiles(dir string) workerProfileSummary {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return workerProfileSummary{}
	}
	var files []workerProfileFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".worker.json") {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(dir, e.Name()))
		if rerr != nil {
			continue
		}
		var f workerProfileFile
		if jerr := json.Unmarshal(data, &f); jerr != nil {
			continue
		}
		files = append(files, f)
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].ThreadID < files[j].ThreadID })
	return summarizeWorkerProfiles(files)
}

// hotspots 从主线程 profile 提取热点函数名（供函数级 Patch 定位）。
//
// 过滤规则与历史行为一致：跳过 V8 合成节点、node: 内置模块、node_modules 第三方代码，
// 保证返回的是「目标程序自身」的函数名，可以直接交给 replaceJSFunction 做替换。
func (b *evidenceBundle) hotspots() []string {
	if b == nil || b.MainProfile == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, node := range b.MainProfile.sortedBySelf() {
		if node.Self == 0 || node.isSynthetic() {
			continue
		}
		name := node.Function
		if name == "" || cpuProfileInternalNames[name] || seen[name] {
			continue
		}
		if isThirdPartyURL(node.URL) {
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) >= hotspotLimit {
			break
		}
	}
	return out
}

// isThirdPartyURL 判断 url 是否属于「非目标程序自身」的代码。
func isThirdPartyURL(url string) bool {
	if strings.HasPrefix(url, "node:") {
		return true
	}
	return strings.Contains(filepathToSlash(url), "node_modules")
}

// summaryLine 返回一行可直接展示在事件流里的摘要（不含任何归因结论）。
func (b *evidenceBundle) summaryLine() string {
	if b == nil || b.Attribution == nil {
		return "运行时证据已落盘（探针数据缺失，仅含诊断文件）"
	}
	t := b.Attribution.Total
	parts := []string{fmt.Sprintf("墙钟 %.1f ms", t.WallMs)}
	if b.Attribution.EventLoop != nil {
		// 措辞刻意避开「主线程」：这一行会原样进入给编码 agent 的任务文本，
		// 而任务文本禁止出现任何指向具体手段的词（详见 agent.buildSourceTask 的约定）。
		parts = append(parts, fmt.Sprintf("事件循环活跃 %.1f%%",
			percentOf(b.Attribution.EventLoop.ActiveMs, t.WallMs)))
	}
	if s := summarizeWorkers(b.Attribution.Workers, t.WallMs); s.Count > 0 {
		parts = append(parts, fmt.Sprintf("观测到 %d 个 worker，构造→可用中位数 %.1f ms", s.Count, s.OnlineMedianMs))
	}
	return strings.Join(parts, "；")
}

// renderJSON 输出机器可读版本（供前端/后续工具消费，避免二次解析 Markdown）。
func (b *evidenceBundle) renderJSON(hotspots []string) []byte {
	payload := map[string]interface{}{
		"schema":          "rsi.js-evidence/1",
		"entry":           b.Entry,
		"args":            b.Args,
		"node":            b.Node,
		"platform":        b.Platform,
		"evidenceDir":     b.RelDir,
		"hotspots":        hotspots,
		"selfOverheadPct": b.SelfOverhead,
		"notes":           b.Notes,
	}
	if b.Attribution != nil {
		payload["attribution"] = map[string]interface{}{
			"total":         b.Attribution.Total,
			"eventLoop":     b.Attribution.EventLoop,
			"resourceUsage": b.Attribution.ResourceUsage,
			"workers":       b.Attribution.Workers,
			"workerSummary": summarizeWorkers(b.Attribution.Workers, b.Attribution.Total.WallMs),
		}
	}
	if b.Instrumented != nil {
		payload["instrumented"] = map[string]interface{}{
			"total":     b.Instrumented.Total,
			"eventLoop": b.Instrumented.EventLoop,
		}
	}
	if b.MainProfile != nil {
		payload["mainProfile"] = map[string]interface{}{
			"samples":     b.MainProfile.SampleNum,
			"durationMs":  round3(b.MainProfile.DurationMs),
			"intervalMs":  round3(b.MainProfile.IntervalMs),
			"attribution": b.MainProfile.attributionByLocation(),
		}
	}
	if b.WorkerProfile.Files > 0 {
		payload["workerProfiles"] = map[string]interface{}{
			"files":         b.WorkerProfile.Files,
			"samples":       b.WorkerProfile.Samples,
			"wallMsMedian":  b.WorkerProfile.WallMsMedian,
			"attribution":   b.WorkerProfile.Attribution,
			"perWorkerRows": b.WorkerProfile.PerWorker,
		}
	}
	if b.ProgramSelf != nil {
		payload["programSelfReport"] = b.ProgramSelf
	}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return []byte("{}")
	}
	return data
}
