package worker

// 本文件是 N36 §8.3 的回归：**回滚失败时整份 ResultReport 必须仍能被控制面解码**。
//
// # 缺陷（实测过的，不是推断）
//
// `RollbackStatus.Err` 曾是 `error` 类型、且五个字段全无 json tag。回滚函数一报错
// （`executor.go` 的 `st.ErrText = rerr.Error()` 那一行的前身），JSON 就变成：
//
//	"rollback":{"Attempted":true,…,"Err":{}}
//
// 而 `controlplane/worker_handler.go` 的 `bindJSON(&rep)` 会以
// `json: cannot unmarshal object into Go struct field RollbackStatus.rollback.Err of type error`
// 失败 ⇒ **HTTP 400，整份报告被丢掉**：指标 + 回滚 Verdict + 核验事实一起没了。
//
// 也就是说：**在最需要这份事实的那一秒（回滚真失败），报告送不进来**。
//
// # 本文件守什么
//
//	① 回滚失败的报告能 round-trip（这是主用例）
//	② 四个既有 wire key 的名字**一个字不改**（改小写会让旧控制面读不到 Attempted
//	   ⇒ 判成「没尝试回滚」⇒ 隔离门禁静默失效）
//	③ 协议里不出现 error 类型（用一条「解码成任意 map」的断言兜住形状）

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestRollbackFailureReportRoundTrips 主用例：回滚失败的报告必须能编码再解码。
func TestRollbackFailureReportRoundTrips(t *testing.T) {
	rep := ResultReport{
		WorkerID: "w1", JobID: "j1", LeaseID: "l1", Attempt: 1,
		Error: "远端执行失败",
		Rollback: RollbackStatus{
			Attempted: true, Succeeded: false, Verified: false,
			Verdict: "FAILED_DIRTY", ErrText: "restore failed: disk full",
		},
	}
	blob, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	var back ResultReport
	if err := json.Unmarshal(blob, &back); err != nil {
		t.Fatalf("回滚失败时报告必须仍可解码（N36 §8.3 的原始缺陷），实际：%v\nwire=%s", err, blob)
	}
	if back.Rollback.ErrText != "restore failed: disk full" {
		t.Fatalf("回滚失败原因必须原样过协议，实际 %q", back.Rollback.ErrText)
	}
	if !back.Rollback.Attempted || back.Rollback.Succeeded {
		t.Fatalf("回滚事实过协议后失真：%+v", back.Rollback)
	}
	if back.Rollback.Verdict != "FAILED_DIRTY" {
		t.Fatalf("Verdict 必须过协议（隔离门禁靠它判 Dirty），实际 %q", back.Rollback.Verdict)
	}
}

// TestRollbackWireKeysAreFrozen 钉住四个既有 wire key 的**大小写**。
//
// 这不是风格问题：`RollbackStatus` 早就上了协议（随 `ResultReport.Rollback`），
// 所以 wire key 事实上就是 `Attempted`/`Succeeded`/`Verified`/`Verdict`。
// 谁把它们「顺手统一成小写」，旧控制面就读不到 `Attempted` ⇒ 判成「没尝试回滚」
// ⇒ `dispatcher.go` 的 `Attempted && !Succeeded` 永远不成立 ⇒ **隔离门禁静默失效**。
func TestRollbackWireKeysAreFrozen(t *testing.T) {
	blob, err := json.Marshal(RollbackStatus{Attempted: true, Verdict: "PASSED"})
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	var raw map[string]interface{}
	if err := json.Unmarshal(blob, &raw); err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	for _, key := range []string{"Attempted", "Succeeded", "Verified", "Verdict"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("wire key %q 不见了（改大小写会让旧控制面读不到，隔离门禁会静默失效）：%s", key, blob)
		}
		if _, ok := raw[strings.ToLower(key)]; ok {
			t.Fatalf("wire key 被改成了小写 %q：%s", strings.ToLower(key), blob)
		}
	}
}

// TestRollbackStatusHasNoErrorOnWire 兜住「协议层不出现 error 类型」。
//
// 判据是**形状**而不是类型声明：编码后每个值都必须是 JSON 标量/数组/对象之一，
// 而 `error` 编出来是 `{}` —— 一个空对象。用「失败原因非空时必须出现为字符串」来断言。
func TestRollbackStatusHasNoErrorOnWire(t *testing.T) {
	blob, err := json.Marshal(RollbackStatus{
		Attempted: true, Verdict: "FAILED", ErrText: "boom",
	})
	if err != nil {
		t.Fatalf("编码失败: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(blob, &raw); err != nil {
		t.Fatalf("解码失败: %v", err)
	}
	text, ok := raw["ErrText"]
	if !ok {
		t.Fatalf("失败原因必须以 ErrText 过协议：%s", blob)
	}
	if string(text) == "{}" || string(text) == "null" {
		t.Fatalf("失败原因被编成了 %s —— 协议层不许出现 error 类型：%s", text, blob)
	}
	if string(text) != `"boom"` {
		t.Fatalf("失败原因应是原文字符串，实际 %s", text)
	}
}
