package worker

// 本文件守一条**流程规矩**（架构师在 N36 里提的）：
//
//	协议每加一个字段，同一段文字里必须写出**消费点**；写不出就不许加。
//
// 这条规矩来自两次实测事故（都在 N36 里）：
//   - `Facts.Warnings`：有生产者、无消费者 —— 告警只挂在**成功**的 Result 上，
//     而 Facts 只在失败分支填 ⇒ 字段永远是空切片，扫协议时却看起来已经接好了；
//   - `InsufficientWindows`：有写入点、无读取点 —— 远端「窗口不足」因此退化成未归因。
//
// 静态分析没法可靠区分「读」与「写」，所以这里不做假承诺，只做两件真能拦住人的事：
//  1. 字段集**冻结**（加字段必须改本文件 —— 改的时候就会读到上面这段）；
//  2. 每个字段必须在 `failure_facts.go` 的字段表里出现，且表里为它写了 `→ 消费点：`。
//
// # 守卫自己也要被变异证明（否则它只是「看起来在守」）
//
// 这条守卫的第一版按「从字段名起 200 字符窗口」找标注，结果**下一个字段的标注会替上一个
// 字段过关** —— 删掉 `Stage` 的标注（MN15）竟然不变红。改成逐行匹配才真生效。
//
// 三个变异各自钉住不同的失败方式：
//
//	MN14 把 `Warnings` 字段加回来        ⇒ 字段集冻结那条红（新增字段必须先回答「消费点在哪」）
//	MN15 **删掉**某个字段的标注          ⇒ 逐行断言红
//	MN17 把标注**挪到相邻字段那一行**    ⇒ 逐行断言红（★ 窗口式匹配在这里会过关）
//
// MN17 是对「逐行」这个选择的独立验证：它证明拦住 MN15 的不是「附近有字」而是「这一行有字」。
// 每一次写「就近匹配」型守卫时都值得问一句：把证据挪到隔壁一行，它还红吗？

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// TestFailureFactsFieldSetIsFrozen 冻结字段集 + 检查每个字段的协议 tag 与消费点声明。
func TestFailureFactsFieldSetIsFrozen(t *testing.T) {
	typ := reflect.TypeOf(FailureFacts{})
	want := []string{"Stage", "Cause", "WarmupKind", "InsufficientWindows"}

	if typ.NumField() != len(want) {
		t.Fatalf("FailureFacts 现有 %d 个字段，期望 %d 个：**加字段前请先回答「它的消费点在哪」**，\n"+
			"并在 failure_facts.go 的字段表里写出 `→ 消费点：…`（写不出就不许加 —— N36 的两次事故都源于此）；"+
			"同时把本测试与 TestFailureFactsIsZero 的表补上", typ.NumField(), len(want))
	}
	blob, err := os.ReadFile("failure_facts.go")
	if err != nil {
		t.Fatalf("读取 failure_facts.go 失败: %v", err)
	}
	src := string(blob)
	for _, name := range want {
		field, ok := typ.FieldByName(name)
		if !ok {
			t.Fatalf("字段 %s 不见了（字段集应与本测试一致）", name)
		}
		// ① 协议字段必须有显式 json tag（N36-a 的教训：没有 tag = 协议依赖 Go 字段名）。
		if tag := field.Tag.Get("json"); tag == "" {
			t.Fatalf("字段 %s 缺 json tag（协议字段必须显式声明）", name)
		}
		// ② 字段表里必须为它写出消费点。
		if !strings.Contains(src, name) {
			t.Fatalf("字段 %s 在 failure_facts.go 里找不到", name)
		}
		// ★ 只看**这一行**：早先的版本取 idx 起 200 字符的窗口，结果下一个字段的
		// 标注会替上一个字段过关（实测：删掉 Stage 的标注仍然绿）。逐行匹配才成立。
		// 字段表在**类型注释**里，所以每一行都以 `//` 开头；而结构体里同名的字段声明行
		// 也以字段名开头 —— 必须要求「这一行同时有 → 消费点：」，才不会把声明行当成
		// 字段表（早先的版本正是这样误判的）。
		found := false
		for _, candidate := range strings.Split(src, "\n") {
			line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(candidate), "//"))
			if !strings.HasPrefix(line, name) {
				continue
			}
			if strings.Contains(line, "→ 消费点：") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("字段 %s 在类型注释的字段表里没有 `名称 → 消费点：…` 这一行：\n"+
				"写不出消费点的字段不许加（N36 里 Facts.Warnings 与 InsufficientWindows 都栽在这里）", name)
		}
	}
}
