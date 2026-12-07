package pulsar

// 本文件覆盖 N42：**原值快照读不到时不得开始实验**。
//
// # 缺陷（改前的事实）
//
// ApplyBrokerConfig 先读 `/admin/v2/brokers/configuration/values` 当回滚目标，
// 但那一次读的错误被完全丢弃（`_ = a.getJSON(...)`）。读失败时 current 为 nil，
// 于是 `a.lastApplied[key] = current[key]` 把「实验前原值」记成空串。
// 回滚时 POST `/admin/v2/brokers/configuration/{key}/`（空值）——
// 那不是恢复，是把参数改成空串。
//
// N41 的回滚核验能如实报 FAILED_ENV_DIRTY，但那时参数已经被改成空串了。
// 本文件钉住的是更靠前的一道门：**拿不到可信回滚目标就不改**。
//
// # 这里能证明什么
//
//   - 快照读不到 ⇒ apply 失败、快照为空、一个 POST 都没发（集群未改动）；
//   - 瞬时抖动 ⇒ 有限重试后成功（不是一抖动就判死）；
//   - 读成功但缺这个键 ⇒ 失败并点名（与「读不到」措辞不同）；
//   - 已记录过原值的键 ⇒ 不再读快照（后续候选不会被门口拦下）；
//   - 原值合法地就是空串 ⇒ 可信，照常应用并回滚成空串（不能一刀切拒绝空串）。

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// n42Broker 是内存在跑的 Pulsar Broker Admin API，只实现 N42 用到的端点。
//
// 与 verify_test.go 的 fakeBroker 分开：那一份是 N41 核验用例的夹具，
// 这里需要「第 N 次读快照成功/失败」这种可编程故障，混用会把两组用例的意图搅在一起。
type n42Broker struct {
	mu sync.Mutex
	// values 是 /configuration/values 的读数（也是 POST 改写的目标）。
	values map[string]string
	// snapshotFails 是「接下来多少次 GET /configuration/values 返回 500」。
	snapshotFails int
	// posts 按序记录收到的 POST 路径（回滚把参数设成空串时会以 "/" 结尾）。
	posts []string
}

func newN42Broker(values map[string]string) *n42Broker {
	cp := make(map[string]string, len(values))
	for k, v := range values {
		cp[k] = v
	}
	return &n42Broker{values: cp}
}

func (f *n42Broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	const valuesPath = "/admin/v2/brokers/configuration/values"
	switch {
	case r.URL.Path == "/admin/v2/brokers/version":
		_, _ = w.Write([]byte(`"3.1.0"`))
	case r.URL.Path == valuesPath && r.Method == http.MethodGet:
		if f.snapshotFails > 0 {
			f.snapshotFails--
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		body, err := json.Marshal(f.values)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	case strings.HasPrefix(r.URL.Path, "/admin/v2/brokers/configuration/") && r.Method == http.MethodPost:
		f.posts = append(f.posts, r.URL.Path)
		rest := strings.TrimPrefix(r.URL.Path, "/admin/v2/brokers/configuration/")
		if parts := strings.SplitN(rest, "/", 2); len(parts) == 2 {
			f.values[parts[0]] = parts[1]
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *n42Broker) postPaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.posts))
	copy(out, f.posts)
	return out
}

// emptyValuePosts 返回「值部分是空串」的 POST 路径 —— 也就是缺陷的最终落点。
func (f *n42Broker) emptyValuePosts() []string {
	var out []string
	for _, p := range f.postPaths() {
		if strings.HasSuffix(p, "/") {
			out = append(out, p)
		}
	}
	return out
}

func (f *n42Broker) setSnapshotFails(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshotFails = n
}

func (f *n42Broker) value(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[key]
}

// newN42Adapter 构造指向 fake Broker 的适配器（重试等待压到 0，避免用例变慢）。
func newN42Adapter(t *testing.T, f *n42Broker) (*Adapter, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := New(srv.URL, "pulsar://127.0.0.1:6650")
	a.snapshotBackoff = 0
	return a, srv
}

// snapshotOf 复制当前回滚快照（读值时加锁，避免与 apply 竞争）。
func (a *Adapter) snapshotOf() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]string, len(a.lastApplied))
	for k, v := range a.lastApplied {
		out[k] = v
	}
	return out
}

// statusOf 把 Result 折成便于断言的字符串。
func statusOf(res *adapter.Result) string {
	if res == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s(%s)", res.Status, res.Error)
}

// TestN42_AssessRollback_SnapshotFailureIsCleanNoState 回答「apply 因快照失败后上层怎么处置」。
//
// 这条用例钉的是**反作用评估的实测答案**，不是代码转述：快照读不到导致 apply 失败后，
// 候选循环会先调一次回滚。此时 lastApplied 是空的 ⇒ 回滚报「无待回滚的配置变更」
// ⇒ 核验发现无外部状态可比对 ⇒ 结论必须是 FAILED_NO_STATE_CHANGE（设计 §1.1 第 2 行
// 「可证明未改动外部状态」），于是：
//
//	· 不返回执行错误 ⇒ 候选循环不会中止整批实验，下一个候选照常进行；
//	· 不要求隔离 ⇒ 这个适配器实例没有被污染，可继续使用；
//	· 不被误判成 FAILED_ENV_DIRTY ⇒ 那条路径留给「真的回滚没生效」。
func TestN42_AssessRollback_SnapshotFailureIsCleanNoState(t *testing.T) {
	f := newN42Broker(map[string]string{n42Key: "10"})
	f.setSnapshotFails(99) // 一直失败
	a, _ := newN42Adapter(t, f)
	ctx := &adapter.Context{WorkDir: t.TempDir(), Configuration: map[string]interface{}{}}

	if res, _ := a.ApplyConfiguration(ctx, map[string]interface{}{n42Key: "30"}); res == nil || res.Status != adapter.StatusFailed {
		t.Fatalf("前置条件不成立：apply 应因快照读不到而失败，实际 %s", statusOf(res))
	}

	_, as, _ := adapter.AssessRollback(a, ctx)
	t.Logf("回滚结论: %s（设计表第 %d 行）", as.String(), as.Verdict.DesignRow())
	if as.Verdict != adapter.RollbackFailedNoState {
		t.Fatalf("应判 FAILED_NO_STATE_CHANGE（可证明未改动），实际 %+v", as)
	}
	if row := as.Verdict.DesignRow(); row != 2 {
		t.Errorf("应落在设计 §1.1 第 2 行「回滚失败但可证明未改动外部状态」，实际第 %d 行", row)
	}
	if as.RequiresIsolation {
		t.Errorf("未改动外部状态时不得要求隔离，实际 %+v", as)
	}

	// 引擎看到的是 RollbackTracker.Rollback 的返回值（engine.go:552 据它决定是否中止整批）。
	//
	// 注意 AssessRollback 自己的第三个返回值**不是**这个语义：它如实返回「回滚函数的
	// 错误」（这里是「无待回滚的配置变更」），由 tracker 按结论折算成 nil。
	// 钉住这一点，是为了避免后来者只测 AssessRollback 就以为「引擎会中止」。
	var tracker adapter.RollbackTracker
	if err := tracker.Rollback(a, ctx); err != nil {
		t.Fatalf("候选循环会因此中止整批实验（实际不会）: %v", err)
	}
	if got := tracker.Last().Verdict; got != adapter.RollbackFailedNoState {
		t.Fatalf("tracker 记录的结论应为 FAILED_NO_STATE_CHANGE，实际 %s", got)
	}
	if got := f.value(n42Key); got != "10" {
		t.Errorf("集群参数应保持原值 10，实际 %q", got)
	}
}

const n42Key = "backlogQuotaDefaultLimitGB"

// TestN42_ApplyBrokerConfig_SnapshotUnavailable_DoesNotTouchCluster 是缺陷的主证据。
//
// 读快照持续失败（重试用尽）时：apply 必须失败、不得留下空串快照、
// 并且**一个 POST 都不能发**（集群保持原样）。回滚也不能把参数设成空串。
func TestN42_ApplyBrokerConfig_SnapshotUnavailable_DoesNotTouchCluster(t *testing.T) {
	f := newN42Broker(map[string]string{n42Key: "10"})
	f.setSnapshotFails(99) // 一直失败，重试也无法恢复
	a, _ := newN42Adapter(t, f)

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{n42Key: "30"})
	snap := a.snapshotOf()
	t.Logf("apply 结果: %s err=%v 快照=%v Broker 收到 POST=%v", statusOf(res), err, snap, f.postPaths())

	if res != nil && res.Status == adapter.StatusSuccess {
		t.Errorf("快照读不到时 apply 不得报成功（否则就是在没有可信回滚目标的情况下开始实验）")
	}
	if len(snap) != 0 {
		t.Errorf("快照应保持为空（不能把未知原值记成空串），实际 %v", snap)
	}
	if posts := f.postPaths(); len(posts) != 0 {
		t.Errorf("没有可信回滚目标时不得改动集群，实际发出 POST %v", posts)
	}
	// 原因码（N45）：读不到 ⇒ 可重试的 SNAPSHOT_UNAVAILABLE。
	// 与下面的「缺键」用例是**两个码**：处置相反（重试 vs 对账），不能共用一条文案。
	if res != nil && res.Cause != adapter.SkipCauseSnapshotUnavailable {
		t.Errorf("读不到快照的原因码应为 SNAPSHOT_UNAVAILABLE，实际 %q", res.Cause)
	}

	// 缺陷的最终落点：回滚。
	rb, rbErr := a.RollbackConfig(&adapter.Context{})
	t.Logf("回滚结果: %s err=%v Broker 收到 POST=%v", statusOf(rb), rbErr, f.postPaths())
	if empty := f.emptyValuePosts(); len(empty) != 0 {
		t.Errorf("回滚把参数设成了空串（这就是 N42 的缺陷）: %v", empty)
	}
	if got := f.value(n42Key); got != "10" {
		t.Errorf("集群参数应保持原值 10，实际 %q", got)
	}
}

// TestN42_ApplyBrokerConfig_TransientFailure_RetriesThenApplies 瞬时抖动不能被判死。
//
// 前两次读快照失败、第三次成功 ⇒ 应正常应用，且快照记的是**真实原值**。
// 这条用例是「直接失败会不会把能跑的实验判死」这个反作用的实测回答。
func TestN42_ApplyBrokerConfig_TransientFailure_RetriesThenApplies(t *testing.T) {
	f := newN42Broker(map[string]string{n42Key: "10"})
	f.setSnapshotFails(2) // 小于默认重试次数，第三次成功
	a, _ := newN42Adapter(t, f)

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{n42Key: "30"})
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("两次抖动后第三次读成功，apply 应成功，实际 %s err=%v", statusOf(res), err)
	}
	if snap := a.snapshotOf(); snap[n42Key] != "10" {
		t.Fatalf("快照应记录真实原值 10，实际 %v", snap)
	}
	if got := f.value(n42Key); got != "30" {
		t.Fatalf("应用后 Broker 值应为 30，实际 %q", got)
	}
}

// TestN42_ApplyBrokerConfig_KeyMissingFromSnapshot_FailsBeforeMutation 区分原因：
// 「读不到」是基础设施问题，「读成功但没有这个参数」是参数名/可变更性问题。
func TestN42_ApplyBrokerConfig_KeyMissingFromSnapshot_FailsBeforeMutation(t *testing.T) {
	f := newN42Broker(map[string]string{"someOtherKey": "1"})
	a, _ := newN42Adapter(t, f)

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"typoKey": "30"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error，应走结构化失败: %v", err)
	}
	if res == nil || res.Status == adapter.StatusSuccess {
		t.Fatalf("参数名在快照里读不到时 apply 必须失败，实际 %s", statusOf(res))
	}
	if !strings.Contains(res.Error, "typoKey") {
		t.Errorf("失败文案应点名缺原值的参数，实际 %q", res.Error)
	}
	// N45-d：读数只是可变集 ⇒ 判不到「拼错」，只能判「不在可动态变更集内」。
	// 文案必须说清这个不确定性（而不是二选一地断言「拼错了」）。
	if !strings.Contains(res.Error, "可动态变更集") || !strings.Contains(res.Error, "无法区分") {
		t.Errorf("失败文案应指向「不在可变集内 / 无法区分写法错与不可变更」这一类原因，实际 %q", res.Error)
	}
	if posts := f.postPaths(); len(posts) != 0 {
		t.Errorf("缺原值时不得改动集群，实际发出 POST %v", posts)
	}
	if snap := a.snapshotOf(); len(snap) != 0 {
		t.Errorf("缺原值时不得留下快照，实际 %v", snap)
	}
	// 原因码（N45 → N45-d 收窄）：`/configuration/values` 只是**可动态变更集**，
	// 所以「不在里面」判不到拼错 ⇒ PARAM_NOT_IN_CHANGEABLE_SET（陈述观测事实，需对账）。
	// 收窄之前这里是 SNAPSHOT_KEY_MISSING（不可判）—— 判定力增加了，语义没变。
	if res.Cause != adapter.SkipCauseParamNotInChangeableSet {
		t.Errorf("不在可变集内的原因码应为 PARAM_NOT_IN_CHANGEABLE_SET，实际 %q", res.Cause)
	}
}

// TestN42_ApplyBrokerConfig_KnownSnapshotSkipsRead 后续候选不该被门口拦下。
//
// 第一个候选已经把「任务开始前的原值」记进快照，第二个候选再改同一个键时
// 不需要（也不应该）重新读快照 —— 此刻读到的可能是第一个候选写进去的值。
// 因此即使此刻读快照会失败，第二个候选仍应能应用。
func TestN42_ApplyBrokerConfig_KnownSnapshotSkipsRead(t *testing.T) {
	f := newN42Broker(map[string]string{n42Key: "10"})
	a, _ := newN42Adapter(t, f)

	if res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{n42Key: "30"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("第一个候选应成功 apply，实际 %s err=%v", statusOf(res), err)
	}
	f.setSnapshotFails(99) // 此后读快照一律失败

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{n42Key: "50"})
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("原值已在快照里时第二个候选应能应用（无需再读快照），实际 %s err=%v", statusOf(res), err)
	}
	if snap := a.snapshotOf(); snap[n42Key] != "10" {
		t.Fatalf("快照必须仍是任务开始前的原值 10，实际 %v", snap)
	}

	if res, err := a.RollbackConfig(&adapter.Context{}); err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚应成功，实际 %s err=%v", statusOf(res), err)
	}
	if got := f.value(n42Key); got != "10" {
		t.Fatalf("回滚后应恢复为 10，实际 %q", got)
	}
	if empty := f.emptyValuePosts(); len(empty) != 0 {
		t.Errorf("回滚不得把参数设成空串，实际 %v", empty)
	}
}

// TestN42_ApplyBrokerConfig_LegitEmptyOriginalIsTrusted 原值合法为空的参数不能被误杀。
//
// 「快照里没有这一项」与「快照里这一项是空串」必须分开：前者没有回滚目标，
// 后者有（原值就是空串）。一刀切拒绝空串会让这类参数永远调不了。
func TestN42_ApplyBrokerConfig_LegitEmptyOriginalIsTrusted(t *testing.T) {
	f := newN42Broker(map[string]string{"someStringConfig": ""})
	a, _ := newN42Adapter(t, f)

	res, err := a.ApplyConfiguration(&adapter.Context{}, map[string]interface{}{"someStringConfig": "v1"})
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("原值合法为空串时应正常应用，实际 %s err=%v", statusOf(res), err)
	}
	if snap := a.snapshotOf(); snap["someStringConfig"] != "" {
		t.Fatalf("快照应记空串原值，实际 %v", snap)
	}
	if res, err := a.RollbackConfig(&adapter.Context{}); err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚应成功，实际 %s err=%v", statusOf(res), err)
	}
	if got := f.value("someStringConfig"); got != "" {
		t.Fatalf("回滚应恢复成空串（那才是原值），实际 %q", got)
	}
}
