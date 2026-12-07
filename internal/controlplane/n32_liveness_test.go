package controlplane

// 本文件是 N32 决策文档的 **S2：活跃性守卫**（同时覆盖 N33 的 ①-A）。
//
// # 它防的是什么
//
// ④ 的 23 节点流水线（`NewStageHandler` / `RunPipeline*` / `ConnectProduction` /
// `BeginAttempt`）与 ①-A 的 24 节点编排（`NewAccessRunWithBuiltinNodes` / `accessRun.Step`）
// 都是**全实现、无一执行**：功能代码齐全、测试齐全，但生产装配入口零调用。
//
// 这类缺陷的可怕之处在于它**不会红**：代码在、测试绿、报告能出，只有读代码的人
// 才知道它没跑。N32 的结论是「判定规格而非执行路径」，N33 是同一个病的第二个病灶。
//
// # 守卫怎么做
//
// 用 `go/ast` 扫描**全仓非测试文件**，断言这些符号的引用者只允许出现在
// **allowlist** 内（定义处 + 隔离区内部互相调用 + 装配入口）。
//
// 为什么是「引用者 allowlist」而不是「被引用次数」：次数会随测试/重构漂移，
// 而「谁在用它」是**语义**。新增一个真实调用方 = 一次显式决策，
// 必须在同一个 PR 里改这张 allowlist 并说明理由 —— 而不是静默上线。
//
// # 与 S1（build tag）的分工
//
// S1 让误用**编译不过**；S2 让「有人接线了但忘了改状态文档」也能被拦住。
// 两者互补：本文件不依赖 build tag，因此在未实施 S1 时同样有效。

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// isolationTarget 是一个「已声明不构成生产执行路径」的符号。
type isolationTarget struct {
	// symbol 是符号名（函数 / 方法 / 类型）。
	symbol string
	// why 是「为什么它不许在生产路径上被引用」。
	why string
	// allowed 是允许引用它的**文件**（相对仓库根，用 / 分隔）。
	// 空切片表示「除定义处外不许有任何引用」。
	allowed []string
}

// isolationTargets 是受守卫的符号表。
//
// 加一项必须写清 `why` —— 这张表的价值在于「为什么」，不是「有哪些」。
var isolationTargets = []isolationTarget{
	{
		symbol: "NewStageHandler",
		why: "④ 23 节点的处理器注册表：它是**判定规格**，不是执行路径。" +
			"当前行为由 optimizer.Runner / agent.Runner 决定（N32 决策文档选 c）",
		// 定义处 + 同文件的 transition 构造器（它内部要用）+ 隔离区测试。
		allowed: []string{
			"internal/controlplane/stage_handler.go",
		},
	},
	{
		symbol: "NewStageTransitionHandler",
		why: "同上（N32）：回跳驱动器与处理器注册表是同一套判定规格",
		allowed: []string{
			"internal/controlplane/stage_handler.go",
		},
	},
	{
		symbol: "ConnectProduction",
		why: "装配 `WorkerExperimentDispatcher` 的入口：它看起来完备，但生产零调用（N32 §3.1 S1 建议" +
			"与 S1 一起进隔离区，不删）",
		allowed: []string{
			"internal/controlplane/experiment_dispatcher_production.go",
		},
	},
	{
		symbol: "BeginAttempt",
		why: "`ConnectProduction` 的配套构造者（N22 的成果）。执行路径不接线时它同样零生产调用",
		allowed: []string{
			"internal/controlplane/experiment_dispatcher_production.go",
		},
	},
	{
		symbol: "RunPipeline",
		why: "④ 的管线驱动器：没有生产调用方（N32）。若将来接线，必须同时更新状态文档",
		allowed: []string{
			"internal/experiment/pipeline.go",
		},
	},
	{
		symbol: "RunPipelineWithTransitions",
		why: "同上，带回跳的变体",
		allowed: []string{
			"internal/experiment/pipeline.go",
		},
	},
	{
		symbol: "NewAccessRunWithBuiltinNodes",
		why: "①-A 的 24 节点编排（N33）：与 ④ 同一个病 —— 全实现、无一执行。" +
			"对外只经 `BuildAccessPlanResponse` 暴露**计划**（含 Implemented 字段），不执行",
		allowed: []string{
			"internal/controlplane/access_orchestration.go",
		},
	},
}

// TestIsolatedSymbolsHaveNoProductionCallers 是 S2/N33 的主断言。
func TestIsolatedSymbolsHaveNoProductionCallers(t *testing.T) {
	refs := scanRepoIdentRefs(t, repoRoot(t))

	// 先把每个符号的引用者算出来，再逐个断言 —— 这样失败信息能一次给全，
	// 而不是「改一个红一次」。
	for _, target := range isolationTargets {
		allow := make(map[string]bool, len(target.allowed))
		for _, a := range target.allowed {
			allow[a] = true
		}
		var offenders []string
		for file := range refs[target.symbol] {
			if !allow[file] {
				offenders = append(offenders, file)
			}
		}
		sort.Strings(offenders)
		if len(offenders) > 0 {
			t.Fatalf("符号 %q 出现了新的非测试引用者：\n  %s\n\n"+
				"它被声明为「不构成生产执行路径」：%s\n"+
				"如果这是**有意的接线**，请在同一改动里：① 更新 %s 的 allowed 列表 ② 更新阶段状态文档。\n"+
				"如果只是顺手调用，请改用真正在生产路径上的入口。",
				target.symbol, strings.Join(offenders, "\n  "), target.why, "isolationTargets")
		}
	}

	// 反向断言：每个受守卫符号必须**至少有一个**引用（定义处）。
	// 否则符号被删/改名后，本守卫会静默变成空转 —— 那正是「守卫永远绿」的经典形态。
	for _, target := range isolationTargets {
		if len(refs[target.symbol]) == 0 {
			t.Fatalf("符号 %q 在全仓找不到任何引用（改名/删除了？）—— "+
				"本守卫会因此在无人察觉的情况下失去意义", target.symbol)
		}
	}
}

// TestIsolationTargetsAreWellDocumented 钉住这张表的质量。
//
// 表格的价值全在「为什么」：一个没有理由的条目，下一个人只会看到
// 「这个符号不许用」而不知道原因，于是第一反应是把它从表里删掉。
func TestIsolationTargetsAreWellDocumented(t *testing.T) {
	if len(isolationTargets) < 7 {
		t.Fatalf("受守卫符号应有 7 个（④ 6 个 + ①-A 1 个），实际 %d 个。"+
			"少了就是有人把某一项移出了守卫范围 —— 请写明理由", len(isolationTargets))
	}
	seen := map[string]bool{}
	for _, target := range isolationTargets {
		if strings.TrimSpace(target.symbol) == "" {
			t.Fatal("受守卫符号名不许为空")
		}
		if seen[target.symbol] {
			t.Fatalf("符号 %q 重复登记", target.symbol)
		}
		seen[target.symbol] = true
		if len(target.why) < 20 {
			t.Fatalf("符号 %q 的 why 太短（%q）：必须说清「为什么它不许在生产路径上被引用」",
				target.symbol, target.why)
		}
		if len(target.allowed) == 0 {
			t.Fatalf("符号 %q 没有 allowed 列表：至少要有定义文件，否则守卫会把它自己的定义判成违规",
				target.symbol)
		}
		for _, a := range target.allowed {
			if strings.HasPrefix(a, "/") || strings.Contains(a, "\\") {
				t.Fatalf("allowed 路径 %q 必须是相对仓库根、用 / 分隔", a)
			}
		}
	}
}

// ============================================================
// 扫描实现
// ============================================================

// scanRepoIdentRefs 扫描全仓**非测试** .go 文件，返回 idents[符号名] = 引用它的文件集合。
//
// 只扫描非测试文件：测试里调用这些符号是**应该的**（它们正是被这样验证的），
// 把测试算进来会让守卫永远红。
func scanRepoIdentRefs(t *testing.T, root string) map[string]map[string]bool {
	t.Helper()
	out := make(map[string]map[string]bool, len(isolationTargets))
	for _, target := range isolationTargets {
		out[target.symbol] = map[string]bool{}
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			// 跳过 vendor / .git / 构建产物。
			if name == "vendor" || name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		// 只扫 platform 包（internal/ + cmd/），避免把 examples 的演示代码算进来。
		rel, rerr := filepath.Rel(root, path)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		if !strings.HasPrefix(rel, "internal/") && !strings.HasPrefix(rel, "cmd/") {
			return nil
		}
		fset := token.NewFileSet()
		f, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return nil // 解析失败不影响断言（go build 会先报）
		}
		ast.Inspect(f, func(n ast.Node) bool {
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if _, tracked := out[id.Name]; tracked {
				out[id.Name][rel] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatalf("扫描仓库失败: %v", err)
	}
	return out
}

// repoRoot 返回仓库根（本测试文件的目录往上两级）。
func repoRoot(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs("../..")
	if err != nil {
		t.Fatalf("定位仓库根失败: %v", err)
	}
	return abs
}

// TestAccessPlanReportsWiredState 钉住 S3：①-A 的「未接线」必须是**产品可见的事实**。
//
// # 为什么这条不能省
//
// `AccessNodeDetail.Implemented` 全是 true，前端渲染出来就是「24 步都可用」。
// 但那 24 个节点在生产路径上一次都没执行过（N33）—— 节点级能力与流程级活跃性
// 是两个维度，只报前者等于给读者一个必然误读的结论。
//
// 本用例与 `TestIsolatedSymbolsHaveNoProductionCallers` 联动：
// 若哪天有人真的给 ①-A 接线，那条守卫会红；届时必须同时把这里的
// `Wired` 改成 true（并且给出真实的驱动位置），而不是删掉本用例。
func TestAccessPlanReportsWiredState(t *testing.T) {
	resp := BuildAccessPlanResponse()

	if !resp.Wired { // 今天的事实是 false
		// 接线之后走到这里：说明 S2 守卫应当也已更新，两者必须一起改。
		if resp.WiredReason == "" {
			t.Fatal("Wired=true 时必须给出 wired_reason（驱动在哪里），否则运维无从核实")
		}
	} else {
		t.Fatal("①-A 当前在生产路径上无调用方（见 n32_liveness_test.go），" +
			"Wired 必须为 false —— 若确已接线，请在同一改动里更新 S2 的 allowlist 与状态文档")
	}
	if strings.TrimSpace(resp.WiredReason) == "" {
		t.Fatal("Wired=false 时必须说明原因：只给一个布尔值等于让读者自己猜哪一步没接")
	}
	// 节点级字段必须仍然如实（两个维度都要在）。
	if resp.Total != len(resp.Nodes) {
		t.Fatalf("Total(%d) 与 Nodes 长度(%d) 不一致", resp.Total, len(resp.Nodes))
	}
}

// TestAccessPlanFieldIsNotSilentlyAllImplemented 防「Implemented 全 true 被当成流程可用」。
//
// 本用例不重复断言每个节点的真实实现状况（那由 ①-A 自己的测试负责），
// 只钉住一件事：**当 Implemented 全为 true 时，Wired 字段必须存在**。
// 没有这条，删掉 Wired 字段也能通过上面那条（Go 里 bool 零值就是 false）。
func TestAccessPlanFieldIsNotSilentlyAllImplemented(t *testing.T) {
	resp := BuildAccessPlanResponse()
	allImplemented := len(resp.Nodes) > 0
	for _, n := range resp.Nodes {
		if !n.Implemented {
			allImplemented = false
			break
		}
	}
	if !allImplemented {
		return // 有未实现节点时，读者本来就不会误读，跳过
	}
	// 全部已实现的场景下，「有没有流程级字段」必须能从 JSON 里看出来。
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("序列化失败: %v", err)
	}
	if !strings.Contains(string(b), `"wired"`) {
		t.Fatalf("24 节点全部 Implemented=true 时，响应体必须带 \"wired\" 字段 —— "+
			"否则唯一可见的结论是「流程可用」，而事实是它从未被驱动。响应：%s", string(b))
	}
}
