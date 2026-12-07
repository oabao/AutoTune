package experiment

// 本文件是 F4 的**范围守卫**：`SampleSelection` 的存在范围必须与它的事实来源一致。
//
// # F4 的真实形态（核实结论，与登记时的猜测不同）
//
// 登记时写的是「`SampleSelection` 尚未落库，应作为不可变证据」。核实后发现更根本的问题：
//
//	`SampleSelection` 唯一的生产者是 `PrepareSamplesForStats` / `SelectSamplesForStats`，
//	它们唯一的生产调用方是 ④ 的 23 节点流水线（`stage_nodes_sampling.go`）——
//	而那条流水线已被 N32 判定为「不是执行路径」。
//
// 活跃路径（`benchmark.Engine.RunBenchmark`）**不做样本剔除**：所有轮次全进统计，
// 不产出任何 `SampleSelection`。所以「把它落库」今天等于给一张没人产生的表建 schema。
//
// # 那么 F4 该怎么办
//
// 不是「不做」，而是**顺序反了**：先要让活路径具备剔除能力（N32 的 P0-1 下沉项），
// 然后才有东西可落库。本守卫的作用是让这个前提不被遗忘 ——
// 一旦有人给活路径接上剔除，它的 `SampleSelection` 就必须同时有落库出口，
// 否则「剔了哪几个、为什么剔」又变成只存在于内存里的证据。

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSampleSelectionIsProducedOnlyByPipeline 钉住生产者范围。
func TestSampleSelectionIsProducedOnlyByPipeline(t *testing.T) {
	root := filepath.Join("..", "..", "internal")
	var producers []string
	err := filepath.WalkDir(root, func(path string, info fs.DirEntry, e error) error {
		if e != nil || info.IsDir() || !strings.HasSuffix(path, ".go") ||
			strings.HasSuffix(path, "_test.go") {
			return e
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		src := string(b)
		// 生产者 = 调用 SelectSamplesForStats / PrepareSamplesForStats 的非测试文件。
		if strings.Contains(src, "SelectSamplesForStats(") || strings.Contains(src, "PrepareSamplesForStats(") {
			rel, _ := filepath.Rel(root, path)
			producers = append(producers, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
	if len(producers) == 0 {
		t.Fatal("没找到任何生产者 —— 本守卫会永远绿（选择器被删了？）")
	}
	// 每个生产者都必须登记在案。新增生产者（尤其是活路径）必须同时回答
	// 「它的结果落库到哪里」—— 那正是 F4 的落库条件。
	allowed := map[string]bool{
		// 定义处
		"experiment/sample_selection.go": true,
		// ④ 流水线的采样节点（已被 N32 判定为非执行路径）
		"controlplane/stage_nodes_sampling.go": true,
	}
	for _, p := range producers {
		if !allowed[p] {
			t.Fatalf("`SampleSelection` 出现了新的生产方：%s\n\n"+
				"F4：选择结果必须落库作为不可变证据。\n"+
				"当初没落库是因为它只存在于 ④ 死路径上（活路径不做剔除，全进统计）——\n"+
				"若你把它接进了活路径，请在同一改动里给出落库出口，\n"+
				"否则「剔了哪几个、为什么剔」又变成只存在于内存里的证据。", p)
		}
	}
}

// TestActivePathDoesNotExcludeSamples 记录「活路径不剔除」这个事实。
//
// 它不是缺陷断言，而是**前提断言**：F4 的落库条件取决于它。
// 哪天活路径开始剔除，本用例会红 —— 那时必须补落库（见上一条）。
func TestActivePathDoesNotExcludeSamples(t *testing.T) {
	src := mustReadRaw(t, filepath.Join("..", "benchmark", "benchmark.go"))
	for _, banned := range []string{"SampleSelection", "Excluded", "DegradedExcluded"} {
		if strings.Contains(src, banned) {
			t.Fatalf("benchmark.Engine 里出现了 %q —— 说明活路径开始做样本剔除/记录了。\n"+
				"F4 的落库条件由此成立：必须同时把选择结果落成不可变证据，"+
				"否则「剔了哪几个」只存在于内存。\n请补落库并更新本用例。", banned)
		}
	}
}

func mustReadRaw(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(b)
}
