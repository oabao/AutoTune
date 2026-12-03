package jsadapter

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件验证「运行时证据采集」这条链路真的能产出可用的诊断材料。
//
// 这些用例必须跑真实 Node 进程（探针是 Node 模块，mock 不出任何有价值的证据），
// 未安装 Node 时统一 skip —— 用假数据凑一个「通过」比失败更危险。

// workerProgram 复刻「每次调用都新建线程」的调用模式（与示例程序同构），
// 但它是测试自带的固件，与 examples/js-demo 完全独立：被测示例的优化必须由模型完成，
// 测试不能依赖它的当前实现（否则模型一改，测试就红，形成「改对了反而失败」的倒挂）。
const workerProgram = `'use strict';
const { Worker } = require('worker_threads');
const CODE = 'const {parentPort, workerData} = require("worker_threads");'
  + 'let s = 0; for (let i = workerData.a; i < workerData.b; i += 1) { s += i; }'
  + 'parentPort.postMessage(s);';

function syncSum(a, b) {
  let s = 0;
  for (let i = a; i < b; i += 1) { s += i; }
  return s;
}

async function fanOut(n, workers) {
  if (workers <= 1) { return syncSum(0, n); }
  const step = Math.floor(n / workers);
  const jobs = [];
  for (let w = 0; w < workers; w += 1) {
    const a = w * step;
    const b = w === workers - 1 ? n : a + step;
    jobs.push(new Promise((resolve, reject) => {
      const worker = new Worker(CODE, { eval: true, workerData: { a, b } });
      worker.once('message', (v) => resolve(Number(v)));
      worker.once('error', reject);
    }));
  }
  const parts = await Promise.all(jobs);
  return parts.reduce((x, y) => x + y, 0);
}

(async () => {
  const size = 120000;
  const rounds = 4;
  let sum = 0;
  const t0 = process.hrtime.bigint();
  for (let r = 0; r < rounds; r += 1) { sum = await fanOut(size, 4); }
  const ms = Number(process.hrtime.bigint() - t0) / 1e6;
  console.log(JSON.stringify({
    status: 'ok', latency_ms: ms, cpu_seconds: 0, throughput: 0,
    memory_bytes: process.memoryUsage().rss, checksum: 'c' + sum,
    correctness: sum === (size * (size - 1)) / 2, workers: 4, size, rounds,
  }));
})();
`

// cpuProgram 是纯 CPU 密集的单线程程序，用来验证「调用树与位置归因」能定位到行号。
const cpuProgram = `'use strict';
function hotLoop(n) {
  let total = 0;
  for (let i = 0; i < n; i += 1) { total += i % 7; }
  return total;
}
function coldPath() { return 1; }
const result = hotLoop(4000000) + coldPath();
console.log(JSON.stringify({ status: 'ok', latency_ms: 1, cpu_seconds: 1,
  throughput: 1, memory_bytes: 1, checksum: 'c' + result, correctness: true }));
`

// TestCollectEvidenceOnWorkerProgram 验证：证据能暴露「线程生命周期」，
// 且诊断文件确实落在工程目录内、内容覆盖全部要求的章节。
func TestCollectEvidenceOnWorkerProgram(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"worker-demo","version":"1.0.0"}`,
		"index.js":     workerProgram,
	})

	res, err := New().CollectEvidence(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("CollectEvidence 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("CollectEvidence 失败: %s", res.Error)
	}

	// 1. 诊断文件必须落在工程内的固定路径（agent 只能看到 worktree 内的文件）。
	mdPath, _ := res.Data["diagnostics_path"].(string)
	if mdPath == "" {
		t.Fatalf("Data 缺少 diagnostics_path: %v", res.Data)
	}
	if !strings.HasPrefix(mdPath, dir) {
		t.Fatalf("诊断文件必须落在工程目录内，实际 %s", mdPath)
	}
	md, rerr := os.ReadFile(mdPath)
	if rerr != nil {
		t.Fatalf("读取诊断文件失败: %v", rerr)
	}
	text := string(md)

	// 2. 章节齐全（缺任何一节都意味着某类证据没采到）。
	for _, section := range []string{
		"## 1. 采集口径",
		"## 2. 时间去向总览",
		"## 3. Worker 生命周期",
		"## 4. 主线程 CPU Profile",
		"## 5. Worker 内部画像",
		"## 6. 被测程序自报指标",
	} {
		if !strings.Contains(text, section) {
			t.Errorf("诊断文件缺少章节 %q", section)
		}
	}

	// 3. 采集口径必须显式披露「两次运行」与自身开销（不披露就等于把采样开销当基线卖）。
	if !strings.Contains(text, "采集自身开销") {
		t.Error("诊断文件必须披露采集自身开销")
	}
	if !strings.Contains(text, "运行 A") || !strings.Contains(text, "运行 B") {
		t.Error("诊断文件必须说明两次运行的分工")
	}

	// 4. Worker 生命周期必须出现真实数字（不是空表）。
	if !strings.Contains(text, "从调用 `new Worker()` 到 `online`") {
		t.Error("缺少 Worker 生命周期的聚合指标")
	}

	// 5. 原始样本必须留档，便于模型直接读 JSON。
	for _, name := range []string{"runtime.json", "runtime-instrumented.json", "diagnostics.json"} {
		if _, serr := os.Stat(filepath.Join(dir, evidenceOutputDir(), name)); serr != nil {
			t.Errorf("证据文件 %s 未落盘: %v", name, serr)
		}
	}

	// 6. 探针必须留在工程内且可被复用（模型可以自己重跑同一负载）。
	probe := filepath.Join(dir, evidenceProbeDir(), probeFileName)
	if _, serr := os.Stat(probe); serr != nil {
		t.Errorf("探针模块未落盘: %v", serr)
	}

	// 7. 诊断文件绝不允许出现方向性提示：一旦出现，就是在替模型下结论。
	for _, banned := range forbiddenHintWords {
		if strings.Contains(text, banned) {
			t.Errorf("诊断文件出现方向性提示词 %q（证据只陈述观测事实，不替模型下结论）", banned)
		}
	}

	// 8. 结构化 JSON 必须可解析，且带 worker 聚合。
	var payload map[string]interface{}
	raw, jerr := os.ReadFile(filepath.Join(dir, evidenceOutputDir(), "diagnostics.json"))
	if jerr != nil {
		t.Fatalf("读取 diagnostics.json 失败: %v", jerr)
	}
	if jerr := json.Unmarshal(raw, &payload); jerr != nil {
		t.Fatalf("diagnostics.json 不是合法 JSON: %v", jerr)
	}
	attr, ok := payload["attribution"].(map[string]interface{})
	if !ok {
		t.Fatalf("diagnostics.json 缺少 attribution: %v", payload)
	}
	summary, ok := attr["workerSummary"].(map[string]interface{})
	if !ok {
		t.Fatalf("attribution 缺少 workerSummary: %v", attr)
	}
	if count, _ := summary["Count"].(float64); count <= 0 {
		t.Errorf("应观测到 worker 创建，实际 Count=%v", summary["Count"])
	}
}

// TestCollectEvidenceLocatesHotFunction 验证：调用树与「文件:行」归因真的能定位到代码。
func TestCollectEvidenceLocatesHotFunction(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"cpu-demo","version":"1.0.0"}`,
		"index.js":     cpuProgram,
	})

	res, err := New().CollectEvidence(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("CollectEvidence 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("CollectEvidence 失败: %s", res.Error)
	}
	hotspots, _ := res.Data["hotspots"].([]string)
	if len(hotspots) == 0 {
		t.Fatalf("热点函数不应为空")
	}
	if !strings.Contains(strings.Join(hotspots, ","), "hotLoop") {
		t.Fatalf("热点应命中 hotLoop，实际 %v", hotspots)
	}

	mdPath, _ := res.Data["diagnostics_path"].(string)
	md, _ := os.ReadFile(mdPath)
	text := string(md)
	// 行号归因：hotLoop 在 index.js 第 2 行定义。
	if !strings.Contains(text, "index.js:2") {
		t.Errorf("诊断文件应包含按行号归因（index.js:2），实际内容片段：\n%s", headOf(text, 4000))
	}
	// 自底向上必须给出「调用来源」。
	if !strings.Contains(text, "主要调用来源") {
		t.Error("诊断文件缺少自底向上调用的来源列")
	}
}

// TestCollectEvidenceFallbackWhenProgramFails 验证：程序自身失败时，
// 证据采集返回明确失败（而不是拿一份空报告假装成功）。
func TestCollectEvidenceFallbackWhenProgramFails(t *testing.T) {
	requireNode(t)
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"boom","version":"1.0.0"}`,
		"index.js":     `process.stderr.write('fatal: boom\n'); process.exit(3);`,
	})
	res, err := New().CollectEvidence(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("CollectEvidence 返回错误: %v", err)
	}
	if res.Status == adapter.StatusSuccess {
		t.Fatalf("程序非零退出时证据采集必须失败，实际成功: %v", res.Data)
	}
	if !strings.Contains(res.Error, "主运行") {
		t.Errorf("失败原因应指明是主运行失败，实际: %s", res.Error)
	}
}

// forbiddenHintWords 是诊断文件里绝不能出现的方向性提示词。
//
// 为什么把这条约束写成测试而不是只写在文档里：这份文件是模型唯一的输入，
// 一句话的暗示就会让「模型自己发现问题」退化成「照着提示改」。
var forbiddenHintWords = []string{
	"建议", "推荐", "应该", "可以尝试", "优化方案",
	"线程池", "复用 worker", "worker 复用", "复用线程", "减少创建", "预创建",
	"缓存 worker", "连接池",
}

// headOf 返回文本前 n 个字节，用于失败信息里给出上下文。
func headOf(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// TestCollectEvidenceOnRealJSDemo 是对**真实示例程序**的取证验收（默认跳过）。
//
// 为什么不在测试里自己造一个同构程序就够了：示例程序是「用户真实交付的形态」——
// 带 serve 模式、带 rounds 循环、带 eval 形式的 worker 代码。自造固件一旦和解例漂移，
// 「平台在真实程序上到底能看到什么」就没人回答了。
//
// 用法（先把示例复制到临时目录，避免测试往仓库里写 `.rsi/`）：
//
//	cp -R examples/js-demo /tmp/jsdemo && RSI_JS_DEMO_DIR=/tmp/jsdemo \
//	  go test ./internal/adapter/jsadapter/ -run TestCollectEvidenceOnRealJSDemo -v
func TestCollectEvidenceOnRealJSDemo(t *testing.T) {
	requireNode(t)
	dir := os.Getenv("RSI_JS_DEMO_DIR")
	if dir == "" {
		t.Skip("未设置 RSI_JS_DEMO_DIR，跳过真实示例程序的取证验收")
	}
	if _, err := os.Stat(filepath.Join(dir, "index.js")); err != nil {
		t.Fatalf("RSI_JS_DEMO_DIR 下没有 index.js: %v", err)
	}
	res, err := New().CollectEvidence(&adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			"workers": 4, "size": 100000, "rounds": 5,
			"mode_flag": "--mode",
		},
	})
	if err != nil {
		t.Fatalf("CollectEvidence 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("真实示例程序取证失败: %s", res.Error)
	}
	summary, _ := res.Data["summary"].(string)
	t.Logf("采集摘要: %s", summary)

	// 真实程序上必须能观测到「多次创建执行体」这个客观事实。
	raw, rerr := os.ReadFile(filepath.Join(dir, evidenceOutputDir(), evidenceRuntimeFile))
	if rerr != nil {
		t.Fatalf("读取原始证据失败: %v", rerr)
	}
	var report probeReport
	if jerr := json.Unmarshal(raw, &report); jerr != nil {
		t.Fatalf("原始证据不是合法 JSON: %v", jerr)
	}
	if len(report.Workers) == 0 {
		t.Fatalf("真实示例程序应观测到 Worker 生命周期")
	}
	if report.Total.WallMs <= 0 || report.EventLoop == nil {
		t.Fatalf("真实示例程序的墙钟/事件循环读数缺失: %+v", report.Total)
	}
	t.Logf("观测到 %d 次 Worker 创建，墙钟 %.1f ms，主线程事件循环活跃 %.1f ms",
		len(report.Workers), report.Total.WallMs, report.EventLoop.ActiveMs)

	// 诊断文件同样不得出现方向性提示。
	md, _ := os.ReadFile(filepath.Join(dir, evidenceOutputDir(), evidenceDiagnosticsMD))
	for _, banned := range forbiddenHintWords {
		if strings.Contains(string(md), banned) {
			t.Errorf("真实示例程序的诊断文件出现方向性提示词 %q", banned)
		}
	}
}

// TestBuildProbeSpecContainerPaths 验证容器执行时的路径表达。
//
// 为什么必须断言这里：探针与会话产物若写成宿主绝对路径（/Users/.../.rsi/...），
// 本地跑得好好的，容器里必然 `Cannot find module` / ENOENT —— 而这类失败在
// 「本机验证通过」之后极难被怀疑。路径必须在 runtime 环境内可表达：
// 相对挂载点（容器工作目录 = 宿主 workDir）。
func TestBuildProbeSpecContainerPaths(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"c","version":"1.0.0"}`,
		"index.js":     `console.log('{}')`,
	})
	proj, err := detectProject(dir)
	if err != nil {
		t.Fatalf("探测工程失败: %v", err)
	}
	probeAbs, perr := installProbe(dir)
	if perr != nil {
		t.Fatalf("安装探针失败: %v", perr)
	}
	ctx := &adapter.Context{
		WorkDir: dir,
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:22-alpine", WorkDir: dir},
		},
	}

	spec, plain, berr := New().buildProbeSpec(ctx, proj, probeAbs, probePassOptions{
		outFile: evidenceRuntimeFile, workerProfile: true, cpuProfile: true,
	})
	if berr != nil {
		t.Fatalf("构造命令失败: %v", berr)
	}
	cmd := spec.command()

	// 1. 探针必须用容器内相对路径，且不得出现宿主绝对路径。
	if !strings.Contains(cmd, "--require ./.rsi/probe/"+probeFileName) {
		t.Fatalf("探针路径应按容器工作目录表达，实际命令：%s", cmd)
	}
	if strings.Contains(cmd, dir) {
		t.Fatalf("命令里不应出现宿主绝对路径（容器内不可见）：%s", cmd)
	}
	// 2. 证据输出与会话目录同样必须相对。
	if !strings.Contains(cmd, "RSI_PROBE_OUT=.rsi/evidence/"+evidenceRuntimeFile) {
		t.Fatalf("证据输出路径应相对，实际命令：%s", cmd)
	}
	if !strings.Contains(cmd, "--cpu-prof-dir=.rsi/evidence") {
		t.Fatalf("cpuprofile 目录应相对，实际命令：%s", cmd)
	}
	// 3. 复现命令（不含探针）里绝不能出现探针参数。
	if strings.Contains(plain, probeFileName) || strings.Contains(plain, "RSI_PROBE_OUT") {
		t.Fatalf("复现命令不应携带采集参数：%s", plain)
	}
	// 4. V8 flag 必须排在入口文件之前（Node 只认入口前的 flag）。
	if idx := strings.Index(cmd, "--require"); idx < 0 || idx > strings.Index(cmd, "index.js") {
		t.Fatalf("注入 flag 必须位于入口文件之前：%s", cmd)
	}
}
