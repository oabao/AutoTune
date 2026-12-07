package optimizer

// 本文件是 N31 的守卫：`WarmupReport.FailureStage` 必须**保持无生产者**，
// 直到有人能真正产生它。
//
// # 这条守卫在防什么
//
// 最诱人的「修复」是给某个适配器填一个 FIRST_ROUND，让字段看起来有值。
// 那个值必然是猜的：
//
//	`runWarmup` 的语义是「跑一次、失败就分流」—— 失败后**不再跑正式轮次**，
//	所以「首轮失败但后续恢复」这个信息在失败那一刻还不存在。
//
// 而猜错的代价不对称：填 FIRST_ROUND ⇒ 受污染样本进主统计（F12 的原始缺陷）；
// 留空 ⇒ 保守按「全部污染」处理（少用几个样本）。前者产出假数据，后者只是少用。
//
// # 还顺便钉住两件事
//
//   - 活跃路径（optimizer / agent）不读这个信号 —— 这是「零值是正确取值」的依据
//   - 唯一消费方仍在 ④ 死路径内 —— 防止它被「顺手搬到活路径」

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestWarmupFailureStageHasNoProducer 断言生产代码里没有人往 adapter.Result.Data 写 StageKey。
//
// 只看**写入**（`Data[...] =` 或 map 字面量），不看读取：
// `warmup.StageOfResult` 读它是**正确**的（那是读取端），把它一起判红会让守卫反过来
// 逼人删掉读取逻辑。
func TestWarmupFailureStageHasNoProducer(t *testing.T) {
	dirs := []string{"../benchmark", "../agent", "../controlplane", "../adapter", "../worker"}
	scanned := 0
	for _, dir := range dirs {
		for _, f := range goFilesNonTest(t, dir) {
			scanned++
			code := codeWithoutComments(t, f)
			// ★ 判定依据是**键名出现**（`StageKey` 常量或 `"warmup_failure_stage"` 字面量），
			// 而不是「键必须写成 Data[StageKey]」—— 第一版写成要求同一行含 `Data[`，
			// 于是 `d[warmup.StageKey] = 1`（别名 map）逃掉了（M20 实测漏抓）。
			//
			// 排除读取端：`StageOfResult` 里 `res.Data[StageKey]` 是**取键**，
			// 形态是 `:=` / `, ok :=`，不是 `] =`。
			for _, line := range strings.Split(code, "\n") {
				if !strings.Contains(line, "StageKey") && !strings.Contains(line, "warmup_failure_stage") {
					continue
				}
				write := strings.Contains(line, "] =") || strings.Contains(line, "]=") ||
					strings.Contains(line, "]:")
				// `[k] :=` / `, ok := m[k]` 是读取；`m[k] = v` / `{k: v}` 是写入。
				if strings.Contains(line, "]:=") || strings.Contains(line, "ok :=") {
					write = false
				}
				if !write {
					continue
				}
				t.Fatalf("%s 给预热阶段造了生产者：\n  %s\n\n"+
					"N31：`FailureStage` 目前**必须**保持无生产者 ——\n"+
					"`runWarmup` 失败后不再跑正式轮次，「首轮失败但后续恢复」这个信息"+
					"在失败那一刻还不存在，填出来的值只能是猜的。\n"+
					"猜成 FIRST_ROUND ⇒ 受污染样本进主统计（F12 的原始缺陷）。\n"+
					"若确已实现（例如执行体改为「失败后再试一轮正式轮次」），"+
					"请在同一改动里更新 benchmark/warmup.go 的注释与本用例。", f, strings.TrimSpace(line))
			}
		}
	}
	if scanned == 0 {
		t.Fatal("一个文件都没扫到 —— 守卫会永远绿")
	}
}

// TestActivePathDoesNotReadWarmupStage 断言活跃路径不读预热阶段信号。
//
// 这是「零值是正确取值」这条结论的依据：既然没人读，留空的代价只是
// 「将来要用时得重新产生」，而不是「今天的结论被一个空值弄错」。
func TestActivePathDoesNotReadWarmupStage(t *testing.T) {
	// 活跃路径 = optimizer（本包）+ agent，即真正的两个执行体。
	// optimizer 排除本文件自身（它天生含这些字样）。
	for _, dir := range []string{".", "../agent"} {
		for _, f := range goFilesNonTest(t, dir) {
			if strings.HasSuffix(f, "n31_stage_has_no_producer_test.go") {
				continue
			}
			code := codeWithoutComments(t, f)
			// ⚠️ 同名不同物：`worker.FailureStage` 是**远端失败**的阶段
			// （apply / measure，N36），与预热的 `warmup.Stage` 毫无关系。
			// agent/serve_eval.go 读的是前者 —— 那是正确的接线，不该被本守卫判红。
			// 所以这里先剥掉 `worker.` 前缀的那种用法，只留「预热阶段」的真身。
			code = strings.ReplaceAll(code, "worker.FailureStage", "worker.<remote-stage>")
			code = strings.ReplaceAll(code, "rf.FailureStage", "rf.<remote-stage>")
			for _, bad := range []string{"FailureStage", "WarmupScope", "warmupScopeOf"} {
				if strings.Contains(code, bad) {
					t.Fatalf("%s 读到了 %q —— 活跃路径此前完全不依赖预热阶段信号。\n"+
						"若确要接：N31 的结论（「零值是正确取值」）必须重新论证 —— "+
						"接上之后一个空值就会变成结论的一部分（保守按全部污染处理）。\n"+
						"（注意：`worker.FailureStage` 是远端失败阶段，与预热阶段同名不同物，已排除）",
						f, bad)
				}
			}
		}
	}
}

// TestDeadPathIsTheOnlyConsumer 断言唯一消费方仍在 ④ 流水线内。
//
// 消费方在死路径上是**已知事实**，不是缺陷（N32 已判定 23 节点流水线不构成执行路径）。
// 本用例只是钉住它，让「阶段信号唯一消费者是死路径」这句话不会悄悄变成谎话。
func TestDeadPathIsTheOnlyConsumer(t *testing.T) {
	src := codeWithoutComments(t, "../controlplane/stage_handler.go")
	if !strings.Contains(src, "func warmupScopeOf(") {
		t.Fatal("没找到 warmupScopeOf：消费方被改名/移动了？" +
			"若已删除，请同时删掉本用例并更新 benchmark/warmup.go 里 FailureStage 的注释")
	}
	sampling := codeWithoutComments(t, "../controlplane/stage_nodes_sampling.go")
	if !strings.Contains(sampling, "warmupScopeOf(") {
		t.Fatal("warmupScopeOf 不再被采样节点使用 —— 那 FailureStage 就彻底没有消费方了，" +
			"benchmark/warmup.go 里「唯一消费方在死路径」的注释需要改成「无消费方」")
	}
}

// ============================================================
// 辅助
// ============================================================

// goFilesNonTest 返回目录下（**递归**）的非测试 .go 文件。
//
// ★ 必须递归：第一版写成不递归，于是 `../adapter` 只扫到 adapter 根目录，
// 10 个语言适配器子包（goadapter / php / js …）**一个都没扫**——
// 而「有没有人给 StageKey 造生产者」恰恰最可能发生在适配器里。
// 变异 M20 把一个生产者写进 goadapter，守卫全绿，才发现这个洞。
//
// 跳过的目录：vendor / node_modules / testdata / .git（都不是生产代码）。
func goFilesNonTest(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case "vendor", "node_modules", "testdata", ".git":
				return filepath.SkipDir
			}
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		out = append(out, path)
		return nil
	})
	if err != nil {
		t.Fatalf("遍历 %s 失败: %v", dir, err)
	}
	if len(out) == 0 {
		t.Fatalf("目录 %s 下没扫到任何非测试 .go 文件", dir)
	}
	return out
}

// codeWithoutComments 读取源码并**剥掉注释**，只留下代码。
//
// 为什么必须剥：本项的结论要靠注释写清楚（「零值是正确取值」），
// 而注释里必然出现 `FailureStage` / `StageKey` 这些字样。不剥注释的话，
// 守卫会被自己写下的说明判红 —— 那样人只会去删注释，而不是守规则。
func codeWithoutComments(t *testing.T, path string) string {
	t.Helper()
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
	if err != nil {
		t.Fatalf("解析 %s 失败: %v", path, err)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	buf := []byte(string(src))
	for _, group := range f.Comments {
		for _, c := range group.List {
			off := fset.Position(c.Pos()).Offset
			end := fset.Position(c.End()).Offset
			for i := off; i < end && i < len(buf); i++ {
				if buf[i] != '\n' {
					buf[i] = ' '
				}
			}
		}
	}
	return string(buf)
}
