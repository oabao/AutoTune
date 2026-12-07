package pulsar

// 本文件是 TARGET_REJECTED_VALUE 在 Pulsar 下发通道上的 conformance 测试。
//
// Pulsar 的 apply 是「逐键 POST /admin/v2/brokers/configuration/{key}/{value}」：
// Broker 回非 2xx ⇒ 目标明确拒绝这个取值（有码）；POST 本身发不出去（连接层）
// ⇒ 环境（无码，处置是可重试）。全部不需要真集群。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// rejectingBroker 是可编程的 Broker Admin API：
// /configuration/values 正常（快照读得到原值），POST 按 status 决定接受/拒绝。
type rejectingBroker struct {
	mu     sync.Mutex
	values map[string]string
	// status 是 POST 返回的状态码（0 表示照常成功）。
	status int
	// dropConn 为真时 POST 直接掐断连接（模拟「发出去了但没收到响应」）。
	dropConn bool
	// posts 记录收到的 POST 次数。
	posts int
}

func (f *rejectingBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/admin/v2/brokers/configuration/values":
		_ = json.NewEncoder(w).Encode(f.values)
	case r.Method == http.MethodPost:
		f.posts++
		if f.dropConn {
			// 掐断连接：客户端拿到的是 EOF（没有响应）⇒ 不是「值被拒」。
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
				}
				return
			}
			return
		}
		if f.status != 0 {
			w.WriteHeader(f.status)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newRejectingPulsarAdapter(t *testing.T, f *rejectingBroker) (*Adapter, *adapter.Context) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := New(srv.URL, "pulsar://127.0.0.1:6650")
	return a, &adapter.Context{WorkDir: t.TempDir(), Configuration: map[string]interface{}{}}
}

// TestBrokerValueRejectedCarriesCode 断言 Broker 回非 2xx ⇒ 带码，文案一字不改。
func TestBrokerValueRejectedCarriesCode(t *testing.T) {
	f := &rejectingBroker{values: map[string]string{"brokerDeleteInactiveTopics": "60"}, status: http.StatusBadRequest}
	a, ctx := newRejectingPulsarAdapter(t, f)

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerDeleteInactiveTopics": "999999"})
	if err != nil {
		t.Fatalf("apply 失败应通过 Result 表达，不应返回 error：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("Broker 拒绝时 apply 必须失败，实际 %+v", res)
	}
	if res.Cause != adapter.SkipCauseTargetRejectedValue {
		t.Fatalf("Broker 回 400 ⇒ 应带 TARGET_REJECTED_VALUE，实际 %q（文案：%s）", res.Cause, res.Error)
	}
	if res.Error != "部分配置变更失败: brokerDeleteInactiveTopics: HTTP 400" {
		t.Fatalf("文案被改写了：%q", res.Error)
	}
	if f.posts != 1 {
		t.Fatalf("应发生 1 次下发，实际 %d", f.posts)
	}
}

// TestBrokerPostWithoutResponseStaysUnclassified 断言「没收到响应」⇒ 无码。
//
// 判据是「目标回了响应并拒绝」：POST 发出去但连接被掐断（EOF）属于环境/网络，
// 处置是重试，换候选没有意义 —— 这类失败绝不能被打上 TARGET_REJECTED_VALUE
// （那会把「重试可能好」谎报成「这个值不行」）。
func TestBrokerPostWithoutResponseStaysUnclassified(t *testing.T) {
	f := &rejectingBroker{values: map[string]string{"brokerDeleteInactiveTopics": "60"}, dropConn: true}
	a, ctx := newRejectingPulsarAdapter(t, f)

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerDeleteInactiveTopics": "999999"})
	if err != nil {
		t.Fatalf("apply 失败应通过 Result 表达：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("没收到响应时 apply 必须失败，实际 %+v", res)
	}
	if res.Cause != adapter.SkipCauseUnclassified {
		t.Fatalf("没收到响应不得被归成「目标拒绝取值」，实际 %q（文案：%s）", res.Cause, res.Error)
	}
	if f.posts == 0 {
		t.Fatal("前置条件不成立：应当真的发生了下发尝试")
	}
}

// TestBrokerUnreachableFailsAtSnapshot 记录一条既有行为：Broker 完全不可达时，
// 失败发生在**快照读**（N42 的 SNAPSHOT_UNAVAILABLE），根本到不了下发那一步。
//
// 保留它是因为它会让人误以为「连接失败会被归成目标拒绝取值」——事实上更早的
// 那道门就把它拦下了，且带的是另一个码（可重试）。
func TestBrokerUnreachableFailsAtSnapshot(t *testing.T) {
	f := &rejectingBroker{values: map[string]string{"brokerDeleteInactiveTopics": "60"}}
	a, ctx := newRejectingPulsarAdapter(t, f)
	a.adminURL = "http://127.0.0.1:1"

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerDeleteInactiveTopics": "999999"})
	if err != nil {
		t.Fatalf("apply 失败应通过 Result 表达：%v", err)
	}
	if res.Cause != adapter.SkipCauseSnapshotUnavailable {
		t.Fatalf("不可达应落在快照读那道门（SNAPSHOT_UNAVAILABLE），实际 %q", res.Cause)
	}
}
