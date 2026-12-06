package pulsar

// 本文件覆盖 N41：Pulsar 适配器的**回滚核验**（adapter.RollbackVerifier）。
//
// # 为什么 Pulsar 必须实现核验
//
// RollbackConfig 逐个 POST `/admin/v2/brokers/configuration/{key}/{value}`。
// 这条路径有三种「报成功但没恢复」的形态：
//
//	· POST 返回 200/204 但参数是 dynamic=false（改了不生效，或下次重启才生效）；
//	· Broker 侧丢弃了更新（返回码正常，值不变）；
//	· 回滚快照里原值是空串（应用前那次读配置失败）—— POST 空值几乎不可能成功。
//
// 核验要**重新 GET** `/admin/v2/brokers/configuration/values` 读回来比对，
// 而不是相信那串 POST 的返回码。
//
// # 这里能证明什么、不能证明什么
//
// 能证明：本次回滚涉及的每个参数，从 `/configuration/values` 读回的值与实验前一致。
// 不能证明：dynamic=false 的参数是否会在将来生效（读回值相同不代表重启后仍相同），
// 也不能证明其它未进快照的参数没被影响。遇到 dynamic=false 的失配，
// 错误文案会如实写「该参数 dynamic=false，可能未立即生效」而不是含糊地说「未恢复」。

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// fakeBroker 是内存里的 Pulsar Broker Admin API（只实现核验依赖的三个端点）。
//
// ignoreWrites=true 时 configuration 的 POST 返回 204 但**不改值**：
// 「报成功但没恢复」的标准形态。
type fakeBroker struct {
	mu           sync.Mutex
	values       map[string]string
	dynamic      map[string]bool
	ignoreWrites bool
	valuesBroken bool // true 时 /configuration/values 返回 500
}

func newFakeBroker(values map[string]string, dynamic map[string]bool) *fakeBroker {
	cp := make(map[string]string, len(values))
	for k, v := range values {
		cp[k] = v
	}
	dc := make(map[string]bool, len(values))
	for k, v := range dynamic {
		dc[k] = v
	}
	return &fakeBroker{values: cp, dynamic: dc}
}

func (f *fakeBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	switch {
	case r.URL.Path == "/admin/v2/brokers/version":
		_, _ = io.WriteString(w, `"2.10.0"`)
	case r.URL.Path == "/admin/v2/brokers/configuration/values" && r.Method == http.MethodGet:
		if f.valuesBroken {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		writeJSON(w, f.values)
	case r.URL.Path == "/admin/v2/brokers/configuration" && r.Method == http.MethodGet:
		out := make(map[string]map[string]interface{}, len(f.values))
		for k, v := range f.values {
			out[k] = map[string]interface{}{"value": v, "dynamic": f.dynamic[k]}
		}
		writeJSON(w, out)
	case strings.HasPrefix(r.URL.Path, "/admin/v2/brokers/configuration/") && r.Method == http.MethodPost:
		rest := strings.TrimPrefix(r.URL.Path, "/admin/v2/brokers/configuration/")
		parts := strings.SplitN(rest, "/", 2)
		if len(parts) == 2 && !f.ignoreWrites {
			f.values[parts[0]] = parts[1]
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

func (f *fakeBroker) value(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[key]
}

func (f *fakeBroker) setIgnoreWrites(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ignoreWrites = v
}

func (f *fakeBroker) breakValues(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.valuesBroken = v
}

func (f *fakeBroker) deleteKey(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.values, key)
}

// newVerifyBrokerAdapter 构造指向 fake broker 的适配器。
func newVerifyBrokerAdapter(t *testing.T, f *fakeBroker) (*Adapter, *adapter.Context) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := New(srv.URL, "pulsar://127.0.0.1:6650")
	return a, &adapter.Context{WorkDir: t.TempDir(), Configuration: map[string]interface{}{}}
}

// TestVerifyRolledBack_PassesAfterRealRollback 真回滚之后核验必须通过。
func TestVerifyRolledBack_PassesAfterRealRollback(t *testing.T) {
	f := newFakeBroker(
		map[string]string{"brokerShutdownTimeoutMs": "5000", "loadBalancerSheddingEnabled": "true"},
		map[string]bool{"brokerShutdownTimeoutMs": true, "loadBalancerSheddingEnabled": true},
	)
	a, ctx := newVerifyBrokerAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if got := f.value("brokerShutdownTimeoutMs"); got != "1500" {
		t.Fatalf("前置条件不成立：应用后应为 1500，实际 %q", got)
	}
	if res, err := a.RollbackConfig(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v err=%v", res, err)
	}
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("真回滚之后核验应通过，实际 %v", err)
	}
	if got := f.value("brokerShutdownTimeoutMs"); got != "5000" {
		t.Fatalf("回滚后应恢复为 5000，实际 %q", got)
	}
}

// TestVerifyRolledBack_DetectsPendingSnapshot 回滚没跑（快照还在）必须被查出。
func TestVerifyRolledBack_DetectsPendingSnapshot(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{"brokerShutdownTimeoutMs": true})
	a, ctx := newVerifyBrokerAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("存在未回滚快照时核验必须失败")
	}
	if !strings.Contains(err.Error(), "仍未回滚") {
		t.Fatalf("错误文案应指出剩余未回滚的参数，实际 %v", err)
	}
}

// TestVerifyRolledBack_DetectsLyingRollback POST 返回 204 但值没变必须被查出，
// 且错误文案要如实说明该参数是 dynamic=false（可能未立即生效）。
func TestVerifyRolledBack_DetectsLyingRollback(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{"brokerShutdownTimeoutMs": false})
	a, ctx := newVerifyBrokerAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	f.setIgnoreWrites(true) // 回滚请求被「接受」但值不变
	if res, err := a.RollbackConfig(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("前置条件不成立：回滚应（假）成功，实际 %+v err=%v", res, err)
	}
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("回滚没真正生效时核验必须失败")
	}
	if !strings.Contains(err.Error(), "未恢复") {
		t.Fatalf("错误文案应指出参数未恢复，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "brokerShutdownTimeoutMs") {
		t.Fatalf("错误文案应指出具体参数，实际 %v", err)
	}
	if !strings.Contains(err.Error(), "dynamic=false") {
		t.Fatalf("错误文案应如实标出该参数 dynamic=false（可能未立即生效），实际 %v", err)
	}
}

// TestVerifyRolledBack_UnreadableValuesIsNotPass 读不回配置时不得判通过。
func TestVerifyRolledBack_UnreadableValuesIsNotPass(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{"brokerShutdownTimeoutMs": true})
	a, ctx := newVerifyBrokerAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if res, err := a.RollbackConfig(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v err=%v", res, err)
	}
	f.breakValues(true)
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("读不回 /configuration/values 时核验不得判通过")
	}
	if !strings.Contains(err.Error(), "无法读回") {
		t.Fatalf("错误文案应指出无法读回，实际 %v", err)
	}
}

// TestVerifyRolledBack_MissingParamIsUnverifiable 读回的配置里没有该参数 ⇒ 无法核验。
//
// 不能把「读不到」当成「已恢复」：那正是自证。
func TestVerifyRolledBack_MissingParamIsUnverifiable(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{"brokerShutdownTimeoutMs": true})
	a, ctx := newVerifyBrokerAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if res, err := a.RollbackConfig(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v err=%v", res, err)
	}
	f.deleteKey("brokerShutdownTimeoutMs") // 参数从读回结果里消失
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("参数无法读回时核验不得判通过")
	}
	if !strings.Contains(err.Error(), "无法核验") {
		t.Fatalf("错误文案应指出无法核验，实际 %v", err)
	}
}

// TestVerifyRolledBack_NoChangeIsTriviallyClean 从未 apply 过时无状态可核 ⇒ 通过。
func TestVerifyRolledBack_NoChangeIsTriviallyClean(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{})
	a, _ := newVerifyBrokerAdapter(t, f)
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("从未应用配置时核验应通过（无状态变更），实际 %v", err)
	}
}

// TestAssessRollback_PulsarLyingRollbackIsFailedEnvDirty 端到端：回滚假成功 + 核验失败
// ⇒ FAILED_ENV_DIRTY、无资格、要求隔离。
func TestAssessRollback_PulsarLyingRollbackIsFailedEnvDirty(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{"brokerShutdownTimeoutMs": true})
	a, ctx := newVerifyBrokerAdapter(t, f)
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	f.setIgnoreWrites(true)
	_, as, err := adapter.AssessRollback(a, ctx)
	if err != nil {
		t.Fatalf("回滚本身报成功，不应返回执行错误: %v", err)
	}
	if as.Verdict != adapter.RollbackFailedDirty {
		t.Fatalf("回滚假成功 + 核验失败应判 FAILED_ENV_DIRTY，实际 %+v", as)
	}
	if as.Eligible() {
		t.Fatalf("FAILED_ENV_DIRTY 不得具备评价资格，实际 %+v", as)
	}
	if !as.RequiresIsolation {
		t.Fatalf("FAILED_ENV_DIRTY 必须要求隔离，实际 %+v", as)
	}
}

// TestAssessRollback_PulsarVerifiedReachesEligible 端到端：真回滚 + 核验通过
// ⇒ VERIFIED 且具备资格（解除「无法评价」）。
func TestAssessRollback_PulsarVerifiedReachesEligible(t *testing.T) {
	f := newFakeBroker(map[string]string{"brokerShutdownTimeoutMs": "5000"}, map[string]bool{"brokerShutdownTimeoutMs": true})
	a, ctx := newVerifyBrokerAdapter(t, f)
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"brokerShutdownTimeoutMs": 1500}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	_, as, err := adapter.AssessRollback(a, ctx)
	if err != nil {
		t.Fatalf("回滚不应报错: %v", err)
	}
	if as.Verdict != adapter.RollbackVerified || !as.Eligible() {
		t.Fatalf("真回滚 + 核验通过应判 VERIFIED 且具备资格，实际 %+v", as)
	}
}

// TestSortedKeysStable 核验文案里的参数顺序必须稳定（否则日志无法比对）。
func TestSortedKeysStable(t *testing.T) {
	got := sortedKeys(map[string]string{"b": "1", "a": "2"})
	if len(got) != 2 || got[0] != "a" || got[1] != "b" {
		t.Fatalf("sortedKeys 应返回字典序，实际 %v", got)
	}
	sort.Strings(got) // 保证下面的断言与实现无关
}
