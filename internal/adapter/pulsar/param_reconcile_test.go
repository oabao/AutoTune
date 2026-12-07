package pulsar

// 本文件是 N45-d T04 的 conformance 测试：**Pulsar 的判定力只有一判**。
//
// `/configuration/values` 是**可动态变更集**，不是全量参数表。因此：
//
//	在集合里   ⇒ 可应用
//	不在集合里 ⇒ 「不可这样改」。**判不到拼写** —— 一个只能改 broker.conf 的参数
//	             同样不在这个集合里，而读数本身无法区分两者。
//
// 这条限制是**数据源的性质**，在任何环境都一样（不存在「这台机器能判、那台不能」）。
// 本文件同时守住「不许为了多判一次而新增外部读」。

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// countingBroker 是只看「读了几次」的 Broker：N45-d 的硬约束是不新增外部读，
// 所以这条断言必须由一个会计数的夹具来钉（n42Broker 不计数，也不该为一个新用例改它）。
type countingBroker struct {
	mu     sync.Mutex
	values map[string]string
	reads  int
	posts  int
}

func (f *countingBroker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/admin/v2/brokers/configuration/values":
		f.reads++
		_ = json.NewEncoder(w).Encode(f.values)
	case r.Method == http.MethodPost:
		f.posts++
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *countingBroker) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

func newCountingAdapter(t *testing.T, values map[string]string) (*Adapter, *countingBroker) {
	t.Helper()
	f := &countingBroker{values: values}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return New(srv.URL, "pulsar://127.0.0.1:6650"), f
}

// TestBrokerCatalog_SingleJudgement 验证一判：在集合里可应用，不在则需对账。
func TestBrokerCatalog_SingleJudgement(t *testing.T) {
	// ① 在可变集里 ⇒ 正常应用。
	f := newN42Broker(map[string]string{"brokerDeleteInactiveTopics": "60"})
	a, _ := newN42Adapter(t, f)
	if res, err := a.ApplyConfiguration(&adapter.Context{},
		map[string]interface{}{"brokerDeleteInactiveTopics": "30"}); err != nil ||
		res.Status != adapter.StatusSuccess {
		t.Fatalf("在可变集里的参数应可应用，实际 %+v err=%v", res, err)
	}

	// ② 不在可变集里 ⇒ PARAM_NOT_IN_CHANGEABLE_SET + 明确说「判不到拼写」。
	f2 := newN42Broker(map[string]string{"someOtherKey": "1"})
	a2, _ := newN42Adapter(t, f2)
	res, err := a2.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"typoKey": "30"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Cause != adapter.SkipCauseParamNotInChangeableSet {
		t.Fatalf("不在可变集内 ⇒ PARAM_NOT_IN_CHANGEABLE_SET，实际 %q（文案：%s）", res.Cause, res.Error)
	}
	// 关键：不许断言「拼错了」——那是我们判不到的事。
	if strings.Contains(res.Error, "拼写不符") || strings.Contains(res.Error, "不存在") {
		t.Fatalf("文案不得断言「不存在/拼错」（读数支持不了这个结论）：%q", res.Error)
	}
	if !strings.Contains(res.Error, "无法区分") {
		t.Fatalf("文案必须如实说明判不到拼写：%q", res.Error)
	}
	if posts := f2.postPaths(); len(posts) != 0 {
		t.Fatalf("判定不通过时不得下发任何变更，实际 POST %v", posts)
	}
	if snap := a2.snapshotOf(); len(snap) != 0 {
		t.Fatalf("判定不通过时不得留下快照，实际 %v", snap)
	}
}

// TestBrokerCatalogDoesNotAddReads 验证「不新增任何外部读」。
//
// 设计里明确否掉了「多读一次 /configuration/runtime 来补判定力」的方案：
// 多读一次 = 多一条失败路径 + 一个第二真相来源。所以一次 apply 只应读一次
// /configuration/values，且对账用的就是这一次读数。
func TestBrokerCatalogDoesNotAddReads(t *testing.T) {
	a, f := newCountingAdapter(t, map[string]string{"brokerDeleteInactiveTopics": "60"})
	res, err := a.ApplyConfiguration(&adapter.Context{},
		map[string]interface{}{"brokerDeleteInactiveTopics": "30"})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("前置条件不成立：apply 应成功，实际 %+v err=%v", res, err)
	}
	if got := f.readCount(); got != 1 {
		t.Fatalf("一次 apply 只应读一次可变集（N45-d 不新增外部读），实际 %d 次", got)
	}
	if f.posts != 1 {
		t.Fatalf("应下发一次，实际 %d 次", f.posts)
	}
}

// TestBrokerCatalogSkipsReadWhenOriginalKnown 验证既有优化没有被对账破坏。
//
// 后续候选改同一个键时不需要重新读快照（读到的可能是上一个候选写进去的值）。
// 对账证据来自同一次读数，所以这条路径同样不需要额外读。
func TestBrokerCatalogSkipsReadWhenOriginalKnown(t *testing.T) {
	a, f := newCountingAdapter(t, map[string]string{n42Key: "10"})
	ctx := &adapter.Context{}
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{n42Key: "30"}); err != nil ||
		res.Status != adapter.StatusSuccess {
		t.Fatalf("第一次 apply 应成功，实际 %+v err=%v", res, err)
	}
	before := f.readCount()
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{n42Key: "40"}); err != nil ||
		res.Status != adapter.StatusSuccess {
		t.Fatalf("第二次 apply 应成功，实际 %+v err=%v", res, err)
	}
	if got := f.readCount(); got != before {
		t.Fatalf("原值已知时不应再读快照（对账也不该引入新读），实际多了 %d 次", got-before)
	}
}
