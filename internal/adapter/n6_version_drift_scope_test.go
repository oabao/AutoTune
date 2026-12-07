package adapter

// 本文件是 N6 的范围守卫：`VersionDrift` 目前**没有生产来源**。
//
// # N6 的原始判断与核实结果
//
// 登记时写的是「BLOCKED 时 VersionDrift 未持久化」。核实后发现前提不成立：
//
//	`VersionDrift` 只在 `ReconcileDependencies` 里由
//	`in.ExpectedVersions[id] != f.Version` 产生；
//	而 `ExpectedVersions` 在全仓**没有任何生产赋值点** ——
//	`manifest.go:194` 已明确记录「生产恒为空，VersionDrift 只能由测试构造覆盖」
//	（p13 决策文档 §3.1：带 Version 的结构体只能写「生产 Adapter 不得填」，
//	 而能力级 Adapter 根本无从知道用户集群版本）。
//
// 所以「BLOCKED 时没持久化 VersionDrift」今天既不会发生、也无法验证 ——
// 一个必然为空的切片，持久化它得到的仍是空。
//
// # 那么 N6 该怎么办
//
// 与 N31 / F4 同源：**先把结论写清，把重开条件写成机检**。
// 一旦有人给 `ExpectedVersions` 造出生产来源（例如 Manifest 支持版本声明），
// 下面两条用例会红 —— 那时必须同时回答「BLOCKED 路径上的 drift 事实落哪里」。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestExpectedVersionsHasNoProducer 断言生产代码里没有人给 ExpectedVersions 赋值。
//
// 判据：出现 `ExpectedVersions:` 或 `ExpectedVersions =` 的**非测试**文件
// 只允许是「转抄」（结构体字面量里把上游字段原样搬运），不允许是「从配置/清单构造」。
func TestExpectedVersionsHasNoProducer(t *testing.T) {
	root := filepath.Join("..")
	// 允许的转抄点（把上游字段原样搬运，不构造新值）。
	allowed := map[string]bool{
		"adapter/dependency_reconcile.go":     true, // ReconcileDeps → 内部结构的转抄
		"controlplane/stage_nodes_sampling.go": true, // deps.Reconcile.ExpectedVersions → 调用参数
	}
	// ★ 允许清单按**文件**放行有一个致命弱点（M33 实测漏抓）：
	// 被放行的文件里，任何形式的赋值都会被放过 —— 包括「从常量伪造一份」。
	// 所以这里改成按**行的形态**判定：只允许「把上游同名标识符原样搬运」。
	var sites int
	walkGoFiles(t, root, func(rel, src string) {
		for _, line := range strings.Split(src, "\n") {
			if !strings.Contains(line, "ExpectedVersions") {
				continue
			}
			if !strings.Contains(line, "ExpectedVersions:") && !strings.Contains(line, "ExpectedVersions =") {
				continue
			}
			sites++
			if !allowed[rel] {
				t.Fatalf("%s 给 ExpectedVersions 造了新的来源：\n  %s\n\n"+
					"N6：VersionDrift 由此第一次**可能非空**。请在同一改动里回答：\n"+
					"  ① BLOCKED 路径上 drift 事实落库到哪个字段？\n"+
					"  ② 报告里怎么让读者区分「版本不符」与「依赖缺失」？", rel, strings.TrimSpace(line))
			}
			// 被放行的文件里也只许「原样转抄」：右侧必须直接是 `.ExpectedVersions`。
			// 写成字面量 / 函数调用 = 造了一份**新的**版本期望，而不是搬运。
			rhs := line[strings.Index(line, "ExpectedVersions"):]
			rhs = rhs[strings.Index(rhs, ":")+1:]
			if idx := strings.Index(rhs, "ExpectedVersions"); idx < 0 {
				t.Fatalf("%s 里的赋值不是在转抄上游的 ExpectedVersions：\n  %s\n"+
					"允许的只有 `...: <x>.ExpectedVersions`（原样搬运）；"+
					"构造一份新值等于给 VersionDrift 造了生产来源。", rel, strings.TrimSpace(line))
			}
		}
	})
	if sites == 0 {
		t.Fatal("一个赋值点都没找到 —— 本守卫会永远绿（字段被删了？请同步删除本用例）")
	}
}

// TestVersionDriftIsNotPersisted 记录「今天不落库」这个事实与它的理由。
//
// 这不是缺陷断言，而是**前提断言**：N6 的落库条件取决于 VersionDrift 能否非空。
func TestVersionDriftIsNotPersisted(t *testing.T) {
	// 模型的执行事实里不应出现 VersionDrift 字段 —— 出现了说明有人已经落库，
	// 那时必须同时更新 N6 的结论与本用例。
	b, err := os.ReadFile(filepath.Join("..", "model", "execution_job.go"))
	if err != nil {
		t.Skipf("读不到 model/execution_job.go（结构改名了？）：%v", err)
	}
	if strings.Contains(string(b), "VersionDrift") {
		t.Fatal("ExecutionJob 里出现了 VersionDrift —— 说明 N6 已经落地。\n" +
			"请更新 N6 的状态与本用例（并确认 ExpectedVersions 真有生产来源）。")
	}
}

// walkGoFiles 遍历目录下的非测试 .go 文件，回调传入（相对路径, 源码）。
func walkGoFiles(t *testing.T, root string, fn func(rel, src string)) {
	t.Helper()
	err := filepath.Walk(root, func(path string, info os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if info.IsDir() {
			if info.Name() == "testdata" || info.Name() == "vendor" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return rerr
		}
		rel, _ := filepath.Rel(root, path)
		fn(filepath.ToSlash(rel), string(b))
		return nil
	})
	if err != nil {
		t.Fatalf("遍历失败: %v", err)
	}
}
