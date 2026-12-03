package adapter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件是不变量 **C10-3（serve 生命周期单收口）** 的可执行断言。
//
// # 为什么必须把它变成测试
//
// 设计（serve-eval-design.md C10-3）只留了一个 **code review 检查点**：
// 「serve 相关新增文件里不得出现 context.Watch / 自定义 done channel / StopServe 之外的
// 清理分支」。检查点在 PR 合入之后就没有守卫了——下一个在编排层「顺手加一个 ctx 监听兜底」
// 的人不会去翻设计文档，而这类改动的症状极其隐蔽：重复清理在正常路径上完全无害，
// 只在「Start 失败 / ctx 取消 / 采样中途崩溃」这些边界上变成「容器被删两次」或
// 「Stop 之后又被另一套逻辑 Start 回来」。
//
// # 这套断言判什么（5 条规则）
//
//	R1 编排层与采样层不得自建 ctx 监听 / done channel（watcher 属容器层 L1）
//	R2 optimizer/serve_evaluator.go 里 `defer s.stop(` 恰好 1 处（唯一收口点）
//	R3 同一文件里 `s.Adapter.Stop(` 恰好 1 处，且位于被 defer 的 s.stop 内（不早于 defer）
//	R4 agent/serve_eval.go 零清理调用，且必须出现 `optimizer.ServeEvaluator`（委托证据）
//	R5 整个 internal/ 只有 1 个 `func StopServe(` 定义（禁止第二套 Stop 实现）
//	R6 容器层 container.go 必须仍有 ctx watcher（否则「单收口」退化成「根本没有兜底」）
//
// # 为什么 R6 是正向断言
//
// 只写「禁止出现 watcher」会让「把 L1 watcher 整段删掉」也通过——那是把防泄漏能力
// 一起删掉，比多写一套 watcher 更危险。因此这条不变量必须同时锁住「哪里不许有」和
// 「哪里必须有」。
//
// 门禁：无（纯静态扫描，不碰 docker，常规 `go test` 就会跑）。

// serveLifecycleRole 是被扫描文件在生命周期里的角色（决定哪条规则适用）。
type serveLifecycleRole string

const (
	// roleOrchestrator 是编排层：准备网络 → Start → 采样 → defer Stop。
	roleOrchestrator serveLifecycleRole = "orchestrator"
	// roleSampling 是采样层：只消费句柄，绝不创建 / 销毁目标。
	roleSampling serveLifecycleRole = "sampling"
	// roleContainer 是容器层：三层防泄漏（L1 ctx watcher / L2 StopServe / L3 ReapServe）所在地。
	roleContainer serveLifecycleRole = "container"
)

// serveLifecycleFile 是一个被扫描的源文件。
type serveLifecycleFile struct {
	// Path 是相对仓库根的路径（同时用于报错定位与规则分发）。
	Path string
	// Role 是该文件在生命周期里的角色。
	Role serveLifecycleRole
	// Content 是文件内容。
	Content string
}

// serveLifecycleFiles 返回不变量 C10-3 覆盖的文件清单（相对仓库根）。
//
// 清单刻意写死而不是 glob：新增一个 serve 生命周期文件时必须有人显式把它加进来
// （并在 PR 里回答「它的清理逻辑在哪」）。用 glob 的话，新文件默认不进扫描集合，
// 守卫会「永远绿」。
func serveLifecycleFiles() []string {
	return []string{
		"internal/optimizer/serve_evaluator.go",
		"internal/agent/serve_eval.go",
		"internal/benchmark/serve_benchmark.go",
		"internal/adapter/serve_target.go",
		"internal/adapter/container.go",
	}
}

// serveLifecycleRoleOf 按路径给出角色（未知路径视为编排层——最严格的规则集）。
func serveLifecycleRoleOf(path string) serveLifecycleRole {
	switch {
	case strings.HasSuffix(path, "internal/adapter/container.go"),
		strings.HasSuffix(path, "internal/adapter/serve_target.go"):
		return roleContainer
	case strings.HasSuffix(path, "internal/benchmark/serve_benchmark.go"):
		return roleSampling
	default:
		return roleOrchestrator
	}
}

// countOccurrences 统计子串出现次数（不重叠）。
func countOccurrences(content, sub string) int {
	if sub == "" {
		return 0
	}
	return strings.Count(content, sub)
}

// checkServeLifecycle 校验不变量 C10-3，返回违规描述（空切片 = 通过）。
//
// 抽成纯函数（输入是文件内容）是为了能构造违规样本自检：
// 没有自检的守卫测试在词表/规则写错时会「永远绿」，比没有守卫更糟。
func checkServeLifecycle(files []serveLifecycleFile) []string {
	var violations []string
	add := func(path, format string, args ...interface{}) {
		violations = append(violations, path+": "+fmt.Sprintf(format, args...))
	}

	// R5 需要全 internal/ 的扫描结果，由调用方以「伪文件」形式放在 paths 里会失真，
	// 因此单独在 checkStopServeDefinitions 里做（见下）。这里只处理逐文件规则。
	for _, f := range files {
		if strings.TrimSpace(f.Content) == "" {
			// 空内容 = 读不到文件或文件被清空。不能静默通过：一个「扫了个空文件」的
			// 守卫会永远绿（这正是设计 C9 提到的「守卫永远绿」陷阱）。
			add(f.Path, "文件内容为空：请检查路径是否仍然存在（守卫扫不到代码等于没有守卫）")
			continue
		}
		switch f.Role {
		case roleOrchestrator:
			// R1（**只针对编排层**）：不得自建 ctx 监听 / done channel。
			// 依据：三层防泄漏已在容器层实现；编排层再造一套 = 同样的边界条件再错一次。
			//
			// ★ R1 刻意不覆盖采样层：采样层禁用 channel 是**误判**（T05 复核用注入证明过）——
			// 并行采样用带缓冲 channel 做信号量是标准写法，与本不变量毫无关系。
			// 采样层的判据换成 R7「零清理调用」（见下），那才是本不变量的实质。
			if n := countOccurrences(f.Content, "ctx.Done()"); n > 0 {
				add(f.Path, "R1 违规：出现 ctx.Done() %d 次。ctx 监听属容器层 L1（container.go），编排层只允许 defer Stop", n)
			}
			if n := countOccurrences(f.Content, "context.Watch("); n > 0 {
				add(f.Path, "R1 违规：出现 context.Watch( %d 次。生命周期监听必须留在容器层", n)
			}
			if n := countOccurrences(f.Content, "make(chan"); n > 0 {
				add(f.Path, "R1 违规：出现 make(chan %d 次。编排层不得创建用于「等待清理完成」的 channel", n)
			}
		case roleSampling:
			// R7（**正向断言**）：采样层只消费句柄，必须**零清理调用**。
			//
			// 为什么用「零清理调用」而不是「禁 channel」：T05 复核证明禁 channel 会误伤
			// 合法的并行采样实现（信号量/工作池），而真正要防的是「采样层自己把容器停掉 /
			// 删掉」——那会与编排层的唯一 defer 打架（双清理）。清理调用的名字是有限的
			// （StopServe / Stop / cleanupContainer / RemoveContainer），断言它们为零既精准
			// 又不会限制负载实现怎么写。
			for _, banned := range []string{"StopServe(", ".Stop(", "cleanupContainer", "RemoveContainer"} {
				if n := countOccurrences(f.Content, banned); n > 0 {
					add(f.Path, "R7 违规：采样层出现清理调用 %q %d 次。生命周期只能由编排层的唯一 defer 收口（C10-3），采样层只消费句柄", banned, n)
				}
			}
		case roleContainer:
			// 容器层允许 watcher（R6 单独正向断言 container.go）。
		default:
			add(f.Path, "未知角色 %q：新增生命周期文件必须先在 serveLifecycleRoleOf 里声明角色", f.Role)
		}

		if strings.HasSuffix(f.Path, "internal/optimizer/serve_evaluator.go") {
			// R2 / R3：唯一收口点。
			if n := countOccurrences(f.Content, "defer s.stop("); n != 1 {
				add(f.Path, "R2 违规：`defer s.stop(` 出现 %d 次，必须恰好 1 次（Start 之后唯一的清理注册点）", n)
			}
			if n := countOccurrences(f.Content, "s.Adapter.Stop("); n != 1 {
				add(f.Path, "R3 违规：`s.Adapter.Stop(` 出现 %d 次，必须恰好 1 次（只在被 defer 的 s.stop 内实现）", n)
			}
			// ★ 刻意**不**比较两者的出现顺序：`strings.Index` 比的是「defer 行」与
			// 「Stop **实现**所在行」的位置，而实现写在哪个函数后面是纯排版问题
			// （T05 复核把 stop() 上移到 Evaluate() 之前——语义零变化——就误红了）。
			// 「第二处 Stop」已被 R3 的计数（恰 1 次）与 R4（agent 零清理）覆盖，
			// 再叠一条基于位置的判据只会产生误报。
		}

		if strings.HasSuffix(f.Path, "internal/agent/serve_eval.go") {
			// R4：agent 层零清理调用 + 必须留下委托证据。
			for _, banned := range []string{"Adapter.Stop(", "StopServe(", ".Start("} {
				if n := countOccurrences(f.Content, banned); n > 0 {
					add(f.Path, "R4 违规：出现 %q %d 次。LLM Runner 必须完全委托 optimizer.ServeEvaluator，不得自建 Start/Stop", banned, n)
				}
			}
			if !strings.Contains(f.Content, "optimizer.ServeEvaluator") {
				add(f.Path, "R4 违规：未出现 `optimizer.ServeEvaluator`。本文件必须显式说明生命周期委托给了谁（否则读者会以为这里也有生命周期）")
			}
		}

		if strings.HasSuffix(f.Path, "internal/adapter/container.go") {
			// R6：容器层必须仍有 L1 watcher。
			if countOccurrences(f.Content, "ctx.Done()") == 0 {
				add(f.Path, "R6 违规：容器层不再有 ctx.Done()（L1 watcher 被删掉了）。单收口必须建立在容器层仍有兜底之上")
			}
			// 只断言「存在 make(chan struct{})」：原先还写了一条
			// `"done:      make(chan struct{})"`（带固定空格）的存在性判断，它被后一条
			// 完全包含、永不决定结果，且 gofmt 重排对齐后必然失配——属于纯死代码。
			if countOccurrences(f.Content, "make(chan struct{})") == 0 {
				add(f.Path, "R6 违规：容器层不再创建 watcher 的 done channel")
			}
		}
	}
	return violations
}

// countStopServeDefinitions 统计 internal/ 下 `func StopServe(` 的定义处数（R5）。
//
// 为什么只统计定义、不统计调用：调用点本来就该有多个（适配器 Stop / 任务级回收 /
// 孤儿回收都是合法调用方，分别对应 L2 与 L3）。真正危险的是**第二份实现**——
// 那意味着同一份「怎么停容器、怎么删网络、怎么忽略已死容器」的知识存在两份，
// 必然漂移。
func countStopServeDefinitions(t *testing.T, repoRoot string) map[string]int {
	t.Helper()
	found := make(map[string]int)
	internalRoot := filepath.Join(repoRoot, "internal")
	err := filepath.Walk(internalRoot, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if info.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if n := countOccurrences(string(content), "func StopServe("); n > 0 {
			rel, relErr := filepath.Rel(repoRoot, path)
			if relErr != nil {
				rel = path
			}
			found[filepath.ToSlash(rel)] = n
		}
		return nil
	})
	if err != nil {
		t.Fatalf("扫描 internal/ 下的 StopServe 定义失败: %v", err)
	}
	return found
}

// TestServeLifecycleInvariantSingleCleanupPoint 是 C10-3 的主断言。
func TestServeLifecycleInvariantSingleCleanupPoint(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("解析仓库根目录失败: %v", err)
	}

	paths := serveLifecycleFiles()
	if len(paths) < 5 {
		t.Fatalf("生命周期文件清单被缩短到 %d 个：C10-3 的覆盖面不能缩（清单至少含 optimizer/agent/benchmark/serve_target/container 五处）", len(paths))
	}
	files := make([]serveLifecycleFile, 0, len(paths))
	for _, rel := range paths {
		content, readErr := os.ReadFile(filepath.Join(repoRoot, rel))
		if readErr != nil {
			t.Fatalf("读取 %s 失败（文件被重命名/删除？守卫清单必须同步更新，否则本条测试会静默失去覆盖）: %v", rel, readErr)
		}
		files = append(files, serveLifecycleFile{Path: rel, Role: serveLifecycleRoleOf(rel), Content: string(content)})
	}

	if violations := checkServeLifecycle(files); len(violations) > 0 {
		t.Fatalf("不变量 C10-3（serve 生命周期单收口）被破坏，共 %d 处违规：\n  %s\n"+
			"修法：清理逻辑只允许出现在容器层（container.go 的 L1/L2/L3）与 optimizer.ServeEvaluator 的唯一 defer 里；\n"+
			"      编排层不要再加 ctx 监听 / done channel / 第二处 Stop",
			len(violations), strings.Join(violations, "\n  "))
	}

	// R5：StopServe 实现唯一。
	defs := countStopServeDefinitions(t, repoRoot)
	total := 0
	for path, n := range defs {
		total += n
		if n != 1 {
			t.Errorf("%s 里有 %d 处 `func StopServe(` 定义（同一文件重复定义？）", path, n)
		}
	}
	if total != 1 {
		t.Fatalf("internal/ 下 `func StopServe(` 定义应为 1 处，实际 %d 处：%v（禁止第二套 Stop 实现）", total, defs)
	}
	if _, ok := defs["internal/adapter/serve_target.go"]; !ok {
		t.Fatalf("StopServe 的唯一实现应位于 internal/adapter/serve_target.go，实际 %v", defs)
	}
}

// TestServeLifecycleInvariantCatchesViolation 是守卫的**自检**。
//
// 没有它，规则写错（比如把 ctx.Done() 拼成 ctx.Done( )）会让主断言永远绿，
// 而所有人都以为「C10-3 有测试守着」——那比没有守卫更危险（设计 C9 的同一条论证）。
func TestServeLifecycleInvariantCatchesViolation(t *testing.T) {
	goodOptimizer := "func (s *ServeEvaluator) Evaluate() {\n\tdefer s.stop(actx)\n}\n\nfunc (s *ServeEvaluator) stop() {\n\t_, _ = s.Adapter.Stop(actx)\n}\n"
	cases := []struct {
		name  string
		files []serveLifecycleFile
		want  string // 期望违规信息里出现的片段
	}{
		{
			name: "编排层自建 ctx watcher",
			files: []serveLifecycleFile{{
				Path:    "internal/optimizer/serve_evaluator.go",
				Role:    roleOrchestrator,
				Content: goodOptimizer + "\nfunc extra(actx *adapter.Context) {\n\tgo func() { <-ctx.Done() }()\n}\n",
			}},
			want: "R1 违规：出现 ctx.Done()",
		},
		{
			name: "编排层第二处清理注册",
			files: []serveLifecycleFile{{
				Path:    "internal/optimizer/serve_evaluator.go",
				Role:    roleOrchestrator,
				Content: goodOptimizer + "\nfunc again(s *ServeEvaluator, actx *adapter.Context) {\n\tdefer s.stop(actx)\n}\n",
			}},
			want: "R2 违规",
		},
		{
			name: "编排层第二处 Stop",
			files: []serveLifecycleFile{{
				Path:    "internal/optimizer/serve_evaluator.go",
				Role:    roleOrchestrator,
				Content: goodOptimizer + "\nfunc again(s *ServeEvaluator, actx *adapter.Context) {\n\t_, _ = s.Adapter.Stop(actx)\n}\n",
			}},
			want: "R3 违规",
		},
		{
			name: "agent 层自建清理",
			files: []serveLifecycleFile{{
				Path:    "internal/agent/serve_eval.go",
				Role:    roleOrchestrator,
				Content: "// 委托 optimizer.ServeEvaluator\nfunc (r *Runner) stop(actx *adapter.Context) {\n\t_, _ = r.adapter.Adapter.Stop(actx)\n}\n",
			}},
			want: "R4 违规",
		},
		{
			name: "采样层自行清理容器",
			files: []serveLifecycleFile{{
				Path:    "internal/benchmark/serve_benchmark.go",
				Role:    roleSampling,
				Content: "func (r *runner) RunCase() {\n\t_ = adapter.StopServe(ctx, r.h, 0)\n}\n",
			}},
			want: "R7 违规",
		},
		{
			name: "容器层 watcher 被删",
			files: []serveLifecycleFile{{
				Path:    "internal/adapter/container.go",
				Role:    roleContainer,
				Content: "func start() { /* watcher 被删 */ }\n",
			}},
			want: "R6 违规",
		},
		{
			name: "扫描到空文件",
			files: []serveLifecycleFile{{
				Path:    "internal/agent/serve_eval.go",
				Role:    roleOrchestrator,
				Content: "   \n",
			}},
			want: "文件内容为空",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			violations := checkServeLifecycle(c.files)
			if len(violations) == 0 {
				t.Fatalf("构造的违规样本未被守卫发现（规则失效）: %s", c.name)
			}
			joined := strings.Join(violations, "\n")
			if !strings.Contains(joined, c.want) {
				t.Fatalf("违规信息应包含 %q，实际:\n%s", c.want, joined)
			}
		})
	}

	// 反向自检：合法样本必须零违规（否则守卫会误伤正常代码，最终被人整体注释掉）。
	//
	// 第二个文件刻意放「采样层用带缓冲 channel 做并行闸门」：T05 复核时这条写法
	// 曾被旧的 R1 误判为违规（禁 chan），属于守卫过严的实证。它必须继续零违规。
	samplingWithSemaphore := "func newServeWindowSemaphore(n int) chan struct{} {\n\treturn make(chan struct{}, n)\n}\n"
	if violations := checkServeLifecycle([]serveLifecycleFile{
		{Path: "internal/optimizer/serve_evaluator.go", Role: roleOrchestrator, Content: goodOptimizer},
		{Path: "internal/benchmark/serve_benchmark.go", Role: roleSampling, Content: samplingWithSemaphore},
		{Path: "internal/adapter/container.go", Role: roleContainer, Content: "done: make(chan struct{})\nselect {\ncase <-ctx.Done():\n}\n"},
	}); len(violations) != 0 {
		t.Fatalf("合法样本被误判（并行信号量/正常容器层写法不应触发 C10-3）：%v", violations)
	}
}
