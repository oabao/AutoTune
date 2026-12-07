package adapterwiring

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// 本文件是 N45-d 的**静态守卫**：`ParamEvidence{}` 只允许在指定的几个地方构造。
//
// # 为什么要守这件事
//
// N45-d 的全部价值建立在一条前提上：**证据来自「本次操作已经在做的那个动作」**。
// 一旦有人新增一个构造点（比如在 DiscoverParameters 期、在注册期、或者在某个
// 「顺手补一份」的工具函数里），那份证据就不再是「现场读到的」，而是二手拼装的 ——
// 它照样能产出看起来理直气壮的结论，而错的结论比没有结论危险得多。
//
// # 白名单的每一条都要写理由
//
// 白名单不是「先放过」，是「这四个地方就是证据的定义位置」。新增一条必须在这里
// 写清「它为什么仍然属于现场证据」，否则守卫会退化成一份可以随便加的名单。

// paramEvidenceAllowed 是允许构造 ParamEvidence 的生产文件（相对 internal/）。
//
// 说明：`_test.go` 不在扫描范围内（测试需要构造各种证据形态，那是驱动器的职责，
// 见设计 §4「只在测试里」被否掉的理由：测试只能当驱动器，不能当唯一执行点）。
var paramEvidenceAllowed = map[string]string{
	// StarRocks FE 的原值快照读（prepareFESnapshot）：本次 apply 已经在跑那条 SQL。
	"adapter/starrocks/starrocks.go": "FE 快照读现场（prepareFESnapshot）",
	// StarRocks BE 的 /varz 快照读（ApplyBEConfig）：本次 apply 已经在读它。
	"adapter/starrocks/component.go": "BE 快照读现场（ApplyBEConfig）",
	// Pulsar 的 /configuration/values 快照读（prepareBrokerSnapshot）。
	"adapter/pulsar/component.go": "Broker 快照读现场（prepareBrokerSnapshot）",
}

// TestParamEvidenceOnlyConstructedAtKnownSites 扫描 internal/ 下的源码。
func TestParamEvidenceOnlyConstructedAtKnownSites(t *testing.T) {
	// go test 的工作目录是包目录 = tests/adapterwiring ⇒ 仓库根是 "../.."，内部源码树
	// 是 "../../internal"。白名单键（相对 internal/）一字不改 ⇒ 守卫语义完全不变。
	root := filepath.Join("..", "..", "internal")
	violations, err := scanParamEvidenceLiterals(root, paramEvidenceAllowed)
	if err != nil {
		t.Fatalf("扫描源码失败: %v", err)
	}
	if len(violations) > 0 {
		t.Fatalf("ParamEvidence 只允许在「本次操作已经在做的那个动作」里构造（见 param_reconcile.go 的文件注释）：\n%s\n"+
			"新增构造点前请先回答：这份证据是**现场读到的**，还是二手拼装的？后者会让归因看起来有依据却是错的。",
			strings.Join(violations, "\n"))
	}
}

// TestParamEvidenceGuardCatchesRealViolation 是守卫的自检用例。
//
// 没有它，正则写错（比如漏了 `&` 前缀、或把 `ParamEvidence{}` 写成完全匹配）时
// 守卫会「永远绿」—— 一个永远通过的断言比没有断言更危险。
func TestParamEvidenceGuardCatchesRealViolation(t *testing.T) {
	dir := t.TempDir()
	body := `package demo

func build() ParamEvidence {
	return ParamEvidence{Requested: []string{"k"}, Observed: true}
}

func buildPtr() *ParamEvidence {
	return &ParamEvidence{Observed: true}
}
`
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(body), 0o600); err != nil {
		t.Fatalf("写入样例失败: %v", err)
	}
	violations, err := scanParamEvidenceLiterals(dir, map[string]string{})
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	if len(violations) != 2 {
		t.Fatalf("应抓到 2 处构造（值形态 + 指针形态），实际 %d 处：%v", len(violations), violations)
	}
	if !strings.Contains(violations[0], "sample.go:") {
		t.Fatalf("违规信息必须带「文件:行」：%v", violations)
	}
}

// TestParamEvidenceGuardIgnoresAllowedAndTests 断言白名单与测试文件不被误伤。
func TestParamEvidenceGuardIgnoresAllowedAndTests(t *testing.T) {
	dir := t.TempDir()
	allowed := filepath.Join(dir, "allowed.go")
	allowedTest := filepath.Join(dir, "allowed_test.go")
	body := "package demo\n\nvar ev = ParamEvidence{Observed: true}\n"
	if err := os.WriteFile(allowed, []byte(body), 0o600); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if err := os.WriteFile(allowedTest, []byte(body), 0o600); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	// 用相对路径做白名单键（扫描器按相对 root 报告文件名）。
	if _, err := scanParamEvidenceLiterals(dir, map[string]string{"allowed.go": "自检"}); err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	violations, err := scanParamEvidenceLiterals(dir, map[string]string{"allowed.go": "自检"})
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("白名单文件与非测试文件之外的 _test.go 都不该被算违规，实际：%v", violations)
	}
}

// TestParamEvidenceTypeNotCountedAsLiteral 断言类型声明与字段引用不被当成构造点。
//
// `type ParamEvidence struct{...}`、`ev Observed` 这些形态必须不命中，否则守卫会
// 天天误报然后被注释掉。
func TestParamEvidenceTypeNotCountedAsLiteral(t *testing.T) {
	dir := t.TempDir()
	body := `package demo

type wrapper struct {
	Ev ParamEvidence
}

func read(ev ParamEvidence) bool { return ev.Observed }

func compose() []ParamEvidence { return nil }
`
	if err := os.WriteFile(filepath.Join(dir, "decl.go"), []byte(body), 0o600); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	violations, err := scanParamEvidenceLiterals(dir, map[string]string{})
	if err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	if len(violations) != 0 {
		t.Fatalf("类型声明/参数声明不是构造点，不得命中：%v", violations)
	}
}

// scanParamEvidenceLiterals 扫描 root 下全部 .go 文件里的 `ParamEvidence{` 字面量。
//
// 跳过：_test.go（驱动器）、白名单文件、以及 param_reconcile.go 自身（类型定义所在）。
func scanParamEvidenceLiterals(root string, allowed map[string]string) ([]string, error) {
	violations := make([]string, 0, 4)
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			// 跳过 node_modules / .git 之类的非源码目录。
			base := info.Name()
			if base == "node_modules" || base == ".git" || base == "web" || base == "demo" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		blob, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		if _, ok := allowed[rel]; ok {
			return nil
		}
		if strings.HasSuffix(rel, "adapter/param_reconcile.go") {
			return nil
		}
		for _, line := range hitLines(string(blob), "ParamEvidence{") {
			violations = append(violations, rel+":"+strconv.Itoa(line)+": ParamEvidence 字面量")
		}
		return nil
	})
	return violations, err
}

// hitLines 返回包含 needle 的行号（1-based）。
func hitLines(text, needle string) []int {
	lines := make([]int, 0, 2)
	for i, line := range strings.Split(text, "\n") {
		if strings.Contains(line, needle) {
			lines = append(lines, i+1)
		}
	}
	return lines
}
