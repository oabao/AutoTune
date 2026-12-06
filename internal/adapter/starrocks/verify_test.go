package starrocks

// 本文件覆盖 N41：StarRocks 适配器的**回滚核验**（adapter.RollbackVerifier）。
//
// # 为什么 StarRocks 必须实现核验
//
// RollbackConfig 会把候选参数按作用域恢复到 FE（`admin set frontend config`）
// 与 BE（HTTP /api/update_config）。两条路径都可能「报成功但没生效」：
//
//	· BE 接口返回 200 但值没变（旧版本 BE、参数只读、请求被丢弃）；
//	· FE 连接还在、SQL 也成功了，但写进去的值被 StarRocks 规范化成别的形态；
//	· 回滚快照里根本没记录到原值（读当前配置那一步失败 → old 变成空串）。
//
// 所以核验必须**重新读一遍**（FE: admin show frontend config；BE: /varz），
// 与实验前读到的值逐个比对，而不是相信回滚返回值。
//
// # 这里能证明什么、不能证明什么
//
// 能证明：被回滚的每个参数，读回值与实验前一致（或数值等价）。
// 不能证明：其它没进快照的参数没被影响（快照只覆盖本次 apply 的键）。
//
// FE 的读回在真实环境走 MySQL（queryFrontendConfig）。单测没有集群，
// 通过 verifyFEValues 注入缝替换「读回」这一动作，比对逻辑本身仍是被测对象。

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// fakeBE 是内存里的 BE：/varz 暴露 Configurations 区块，/api/update_config 改值。
//
// ignoreWrites=true 时 update_config 依然返回 200 但**不改值**：
// 这正是「回滚报成功但环境没恢复」的形态，核验必须能抓到。
type fakeBE struct {
	mu           sync.Mutex
	values       map[string]string
	ignoreWrites bool
	varzHits     int
}

func newFakeBE(values map[string]string) *fakeBE {
	cp := make(map[string]string, len(values))
	for k, v := range values {
		cp[k] = v
	}
	return &fakeBE{values: cp}
}

func (f *fakeBE) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/varz":
		f.varzHits++
		keys := make([]string, 0, len(f.values))
		for k := range f.values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("<html><body><div>Configurations</div><pre>")
		for _, k := range keys {
			b.WriteString(k + "=" + f.values[k] + "\n")
		}
		b.WriteString("</pre><div>Memory</div></body></html>")
		_, _ = io.WriteString(w, b.String())
	case "/api/update_config":
		if !f.ignoreWrites {
			for k, vs := range r.URL.Query() {
				if len(vs) > 0 {
					f.values[k] = vs[0]
				}
			}
		}
		w.WriteHeader(http.StatusOK)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *fakeBE) value(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[key]
}

func (f *fakeBE) setIgnoreWrites(v bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ignoreWrites = v
}

// newBEAdapter 构造一个把 compact_threads 路由到 BE 的适配器（scope 缓存直接注入，
// 避免依赖 DiscoverParameters 去连 FE）。
func newBEAdapter(t *testing.T, f *fakeBE) (*Adapter, *adapter.Context, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := New("")
	a.mu.Lock()
	a.paramScopes = map[string]string{"compact_threads": "be"}
	a.mu.Unlock()
	ctx := &adapter.Context{
		WorkDir:       t.TempDir(),
		Environment:   map[string]string{"STARROCKS_BE_HTTP": srv.URL},
		Configuration: map[string]interface{}{},
	}
	return a, ctx, srv
}

// TestVerifyRolledBack_PassesAfterRealRollback 真回滚之后核验必须通过（BE 路径）。
func TestVerifyRolledBack_PassesAfterRealRollback(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 8}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if got := f.value("compact_threads"); got != "8" {
		t.Fatalf("前置条件不成立：应用后 BE compact_threads 应为 8，实际 %q", got)
	}
	if res, err := a.RollbackConfig(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v err=%v", res, err)
	}
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("真回滚之后核验应通过，实际 %v", err)
	}
	if got := f.value("compact_threads"); got != "4" {
		t.Fatalf("回滚后 BE 值应为 4，实际 %q", got)
	}
}

// TestVerifyRolledBack_DetectsPendingSnapshot 回滚没跑（快照还在）必须被查出。
func TestVerifyRolledBack_DetectsPendingSnapshot(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 8}); err != nil || res.Status != adapter.StatusSuccess {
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

// TestVerifyRolledBack_DetectsLyingRollback 回滚接口返回 200 但值没变必须被查出。
//
// 只看 RollbackConfig 返回值的实现会把它当成功（P0-2 修的正是这一类）。
func TestVerifyRolledBack_DetectsLyingRollback(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 8}); err != nil || res.Status != adapter.StatusSuccess {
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
	if !strings.Contains(err.Error(), "compact_threads") {
		t.Fatalf("错误文案应指出具体参数，实际 %v", err)
	}
}

// TestVerifyRolledBack_UnreadableBEIsNotPass BE 读不回来时「无法核验」，
// 绝不能因为读不到就判通过。
func TestVerifyRolledBack_UnreadableBEIsNotPass(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, srv := newBEAdapter(t, f)

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 8}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应用配置失败: %+v err=%v", res, err)
	}
	if res, err := a.RollbackConfig(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚失败: %+v err=%v", res, err)
	}
	srv.Close() // BE 已经不在了
	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("读不回 BE 配置时核验不得判通过")
	}
	if !strings.Contains(err.Error(), "无法读回") {
		t.Fatalf("错误文案应指出无法读回，实际 %v", err)
	}
}

// TestVerifyRolledBack_FEBranchComparesReadBack FE 分支：读回值不同必须失败、
// 相同必须通过。用注入缝替代 MySQL 读回（无集群环境），比对逻辑是真实被测对象。
func TestVerifyRolledBack_FEBranchComparesReadBack(t *testing.T) {
	a := New("")
	a.mu.Lock()
	a.rollbackExpect = map[string]rollbackExpectation{
		"query_timeout": {old: "60", scope: "fe"},
	}
	a.verifyFEValues = func() (map[string]string, error) {
		return map[string]string{"query_timeout": "120"}, nil
	}
	a.mu.Unlock()

	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("FE 参数读回值与实验前不一致时核验必须失败")
	}
	if !strings.Contains(err.Error(), "query_timeout") || !strings.Contains(err.Error(), "未恢复") {
		t.Fatalf("错误文案应指出 FE 参数未恢复，实际 %v", err)
	}

	// 读回值等于实验前 ⇒ 通过。
	a.mu.Lock()
	a.verifyFEValues = func() (map[string]string, error) {
		return map[string]string{"query_timeout": "60"}, nil
	}
	a.mu.Unlock()
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("FE 参数读回值等于实验前时核验应通过，实际 %v", err)
	}
}

// TestVerifyRolledBack_FEUnreadableParamIsNotPass 读回的 FE 配置里没有该参数时
// 只能判「无法核验」，不能当作已恢复。
func TestVerifyRolledBack_FEUnreadableParamIsNotPass(t *testing.T) {
	a := New("")
	a.mu.Lock()
	a.rollbackExpect = map[string]rollbackExpectation{
		"query_timeout": {old: "60", scope: "fe"},
	}
	a.verifyFEValues = func() (map[string]string, error) {
		return map[string]string{"other_param": "1"}, nil
	}
	a.mu.Unlock()

	err := a.VerifyRolledBack(context.Background())
	if err == nil {
		t.Fatal("读回的 FE 配置缺少该参数时核验不得判通过")
	}
	if !strings.Contains(err.Error(), "无法核验") {
		t.Fatalf("错误文案应指出无法核验，实际 %v", err)
	}
}

// TestVerifyRolledBack_NumericEquivalentIsAccepted 数值等价（"4" vs "4.0"）判通过。
//
// 这是**有意保留的唯一容差**：StarRocks 部分参数读回时形态会变（整型/浮点），
// 逐字比对会把正常回滚误判成脏。非数值参数仍然只认逐字相等 ——
// 给字符串参数做模糊比对就是自证。
func TestVerifyRolledBack_NumericEquivalentIsAccepted(t *testing.T) {
	a := New("")
	a.mu.Lock()
	a.rollbackExpect = map[string]rollbackExpectation{
		"query_timeout": {old: "60", scope: "fe"},
	}
	a.verifyFEValues = func() (map[string]string, error) {
		return map[string]string{"query_timeout": "60.0"}, nil
	}
	a.mu.Unlock()
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("数值等价应判通过，实际 %v", err)
	}

	// 非数值参数不做任何模糊匹配："abc" vs "ABC" 必须失败。
	a.mu.Lock()
	a.rollbackExpect = map[string]rollbackExpectation{
		"some_mode": {old: "abc", scope: "fe"},
	}
	a.verifyFEValues = func() (map[string]string, error) {
		return map[string]string{"some_mode": "ABC"}, nil
	}
	a.mu.Unlock()
	if err := a.VerifyRolledBack(context.Background()); err == nil {
		t.Fatal("字符串参数大小写不同应判失败（不得做模糊匹配）")
	}
}

// TestVerifyRolledBack_NoChangeIsTriviallyClean 从未 apply 过时无状态可核 ⇒ 通过。
//
// 语义：本次实验没有改动任何参数，环境与实验前一致是事实而不是猜测。
func TestVerifyRolledBack_NoChangeIsTriviallyClean(t *testing.T) {
	a := New("")
	if err := a.VerifyRolledBack(context.Background()); err != nil {
		t.Fatalf("从未应用配置时核验应通过（无状态变更），实际 %v", err)
	}
}

// TestAssessRollback_StarRocksVerifiedReachesEligible 端到端：BE 真回滚 + 核验通过
// ⇒ VERIFIED 且具备评价资格。
func TestAssessRollback_StarRocksVerifiedReachesEligible(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 8}); err != nil || res.Status != adapter.StatusSuccess {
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

// TestConfigValueEqual 直接钉住「允许的容差只有数值等价」这条规则。
func TestConfigValueEqual(t *testing.T) {
	cases := []struct {
		expected string
		actual   string
		want     bool
	}{
		{"4", "4", true},
		{"4", "4.0", true},
		{"4", "04", true}, // 数值等价（StarRocks 读回可能补零）
		{"4", "5", false}, //
		{"true", "true", true},
		{"true", "false", false},
		{"abc", "abc", true},
		{"abc", "ABC", false}, // 字符串只认逐字
		{"", "", true},        //
		{"", "4", false},      //
	}
	for _, c := range cases {
		if got := configValueEqual(c.expected, c.actual); got != c.want {
			t.Fatalf("configValueEqual(%q, %q) = %v，期望 %v", c.expected, c.actual, got, c.want)
		}
	}
	// 顺带确认数值比较不会把 "1e3" 之外的东西当数字。
	if _, err := strconv.ParseFloat("1e3", 64); err != nil {
		t.Fatalf("ParseFloat 行为前提不成立: %v", err)
	}
}
