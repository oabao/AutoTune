package controlplane

// 本文件把「`QualificationsStatus` 是唯一真源」从注释变成**可执行约束**（T05）。
//
// # 为什么需要它
//
// `Candidate.Qualifications` 为空数组时，有两种完全相反的结论：
//
//	QualificationsStatus == not_persisted ⇒ 「不知道」（旧数据，没记录）
//	QualificationsStatus == recorded       ⇒ 「核对过、无问题」
//
// 而多数消费方语言把 JSON `null` 与 `[]` 都读成"空"，于是 `len(qs)==0`
// 看起来像一个无害的判断 —— 它恰好会把「不知道」读成「无问题」。
//
// # 为什么是结构扫描而不是行为断言
//
// 要防的不是某一个函数算错，而是**将来某个消费方顺手写的一句话**。
// 行为测试只能覆盖今天写下的调用点；这一整轮反复验证过：新增代码不会
// 自动继承旧测试的覆盖。
//
// 与 `optimizer/no_domain_words_test.go` 同一套路：扫描 + 自检（守卫本身必须有测试，
// 否则词表/正则写错时它会"永远绿"，而永远通过的守卫比没有守卫更危险）。

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// qualificationEmptinessPattern 匹配「用长度判断有没有资格」的写法。
//
// 覆盖三种等价写法：`== 0`、`< 1`、`<= 0`。
//
// **不禁止** `len(...Qualifications) > 0`：生产者侧用它决定是否分配 DTO 切片
// （`candidateFromOptimizer`），那不是结论判断。但消费方若用它得出
// 「有资格问题 / 没问题」，仍然错 —— 这一点写在 DTO 注释里，靠 review 守。
// 接收者用 `[^()]*`（而不是 `[A-Za-z0-9_.]*`）：要覆盖 `someMap["x"].Qualifications`
// 这类带下标的形态 —— 第一版漏了它，被下面的自检抓到（这正是自检存在的理由）。
var qualificationEmptinessPattern = regexp.MustCompile(`len\([^()]*\.Qualifications\)\s*(==\s*0|<=\s*0|<\s*1)`)

// TestNoQualificationEmptinessJudgment 扫描 controlplane 非测试代码。
func TestNoQualificationEmptinessJudgment(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("扫描包目录失败: %v", err)
	}
	var violations []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		blob, rerr := os.ReadFile(filepath.Join(".", name))
		if rerr != nil {
			t.Fatalf("读取 %s 失败: %v", name, rerr)
		}
		for i, line := range strings.Split(string(blob), "\n") {
			// 注释里提到这种写法是允许的（本文件的说明、DTO 注释的禁令）。
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if qualificationEmptinessPattern.MatchString(line) {
				violations = append(violations, name+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
	}
	if len(violations) > 0 {
		t.Fatalf("用 `len(...Qualifications)==0` 判断「没有资格」是错的：空数组在 "+
			"not_persisted（不知道）与 recorded（核对过、无问题）两种状态下都成立，结论相反。\n"+
			"请改读 Candidate.QualificationsStatus：\n%s", strings.Join(violations, "\n"))
	}
}

// TestQualificationEmptinessGuardCatchesRealViolation 是守卫的自检。
//
// 没有它，正则写错（例如漏了 `<= 0` 这种写法）时守卫会"永远绿" ——
// 一个永远通过的断言比没有断言更危险，因为它会让人以为约束已经被守住。
func TestQualificationEmptinessGuardCatchesRealViolation(t *testing.T) {
	cases := []string{
		`if len(c.Qualifications) == 0 {`,
		`if len(ev.Qualifications) <= 0 {`,
		`if len(dto.Qualifications) < 1 {`,
		`if len(someMap["x"].Qualifications)==0{`,
	}
	for _, line := range cases {
		if !qualificationEmptinessPattern.MatchString(line) {
			t.Fatalf("守卫没有抓到违规写法 %q —— 正则漏了这种形态，会造成假绿", line)
		}
	}
	// 反例：生产者侧的分配判断不该被误伤。
	allowed := []string{
		`if len(ec.Qualifications) > 0 {`,
		`if c.QualificationsStatus == QualificationsNotPersisted {`,
	}
	for _, line := range allowed {
		if qualificationEmptinessPattern.MatchString(line) {
			t.Fatalf("守卫误伤合法写法 %q（生产者侧分配 / status 判断）", line)
		}
	}
}
