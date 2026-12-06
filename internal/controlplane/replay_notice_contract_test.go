package controlplane

// 本文件守住一条**跨包**承诺（T05 / T06）：
//
//	`replay.ReplayResult.Notices` 是用户可见说明的**唯一**出口；
//	`Error` 只决定「是否 Skipped」，不会出现在用户看到的说明里。
//
// # 为什么这条必须有测试（而不是只写在注释里）
//
// 那句断言写在 `internal/replay/executor.go` 的 `Notices` 字段注释里，
// 而它描述的是**本包**的 `replayNoticesOf`。跨包断言的特点是：
//
//	**失效点与误导点不在一处** —— 改 `replayNoticesOf` 的人在 internal/controlplane，
//	永远看不到 internal/replay 里那句关于它的话；等发现时，已经有一批
//	「Skipped 但没有原因」的回放在线上跑过。
//
// 所以光靠注释注定失效：注释只能提醒**读到它的人**，而违反它的人在另一个包里。
// 这里把承诺变成可执行断言 —— 违反就会响。
//
// 本文件**只**测这条跨文件契约。「去重 / 任务号前缀 / 排序 / nil 防御」已由
// `meta_replay_notice_test.go` 的 `TestReplayNoticesOfDedupesAndPrefixesTaskID`
// 覆盖，不在这里重复：同一行为写两份断言，改一处忘改另一处时会出现
// "一份绿一份红"，而没人知道哪份才是规格。
//
// # 「重复」与「不同契约」不是一回事 —— 不要以"去重"为名合并这两条
//
//	本文件的测试   守「Error 不得泄漏进用户可见说明」  ← 不同承诺
//	既有那条测试   守「去重 / 前缀 / 排序 / nil 防御」  ← 不同承诺
//
// 两条是**同一模块的不同承诺**，都该留。合并成一条的后果不是"少一条测试"，
// 而是：以后改坏其中一个承诺时，合并后的用例会**整体失败**，
// 而修的人很可能顺手改断言让它变绿 —— 那等于把两个承诺一起放弃。
// 只有分开，失败才能指向**具体被破坏的那个承诺**。

import (
	"strings"
	"testing"

	"rsi-platform/internal/replay"
)

// TestReplayNoticesOfIgnoresErrorField 钉住「Error 不进用户可见说明」。
//
// 破坏方式（正是这条测试要防的）：让 `replayNoticesOf` 也读 `r.Error`
// —— 比如有人觉得「Skipped 的原因也该给用户看」，顺手把 Error 拼进 notices。
// 那样做看似更周到，实际会让**基础设施错误**（含栈信息、路径、内部细节）
// 直接出现在前端说明里，而且与 T06 的两类 Error（基础设施 / 资格剥夺）
// 的分工一起被抹平。
func TestReplayNoticesOfIgnoresErrorField(t *testing.T) {
	// ① 只有 Error、没有 Notices ⇒ 用户可见说明必须为空。
	onlyError := []*replay.ReplayResult{
		{
			TaskID: "task-only-error",
			Error:  "候选数据因资格被剥夺而不可用（平台/环境侧，非策略问题）：3 个候选全部未进入 Pareto 前沿",
		},
	}
	if got := replayNoticesOf(onlyError); len(got) != 0 {
		t.Fatalf("Error 不得进入用户可见说明（Notices 才是唯一出口），实际产出 %v\n"+
			"若这是刻意的：请同时更新 executor.go 里 Notices 字段的契约注释，"+
			"并确认 T06 的两类 Error 不会把基础设施细节漏给前端", got)
	}

	// ② 有 Notices ⇒ 原样带出（且带上任务号前缀）。
	withNotices := []*replay.ReplayResult{
		{TaskID: "task-a", Notices: []string{"工件未记录生效门槛"}},
	}
	got := replayNoticesOf(withNotices)
	if len(got) != 1 || got[0] != "回放任务 task-a：工件未记录生效门槛" {
		t.Fatalf("Notices 应原样带出（带任务号前缀），实际 %v", got)
	}

	// ③ 两者都有 ⇒ 只出 Notices 那部分，Error 仍不出现在说明里。
	both := []*replay.ReplayResult{
		{TaskID: "task-b", Error: "内部细节：xxx panic", Notices: []string{"部分候选不可用"}},
	}
	mixed := replayNoticesOf(both)
	if len(mixed) != 1 {
		t.Fatalf("两者都有时应只带出 Notices 一条，实际 %v", mixed)
	}
	if strings.Contains(mixed[0], "内部细节") {
		t.Fatalf("Error 内容漏进了用户可见说明: %q", mixed[0])
	}
}
