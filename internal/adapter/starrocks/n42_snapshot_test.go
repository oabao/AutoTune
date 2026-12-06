package starrocks

// 本文件覆盖 N42：**原值快照读不到时不得开始实验**（StarRocks 的 FE / BE 两条路径）。
//
// # 缺陷（改前的事实）
//
// ApplyConfiguration 的 FE 分支先跑 `admin show frontend config` 当回滚目标，
// 但那一次读的错误被静默跳过（`if fps, ferr := ...; ferr == nil { ... }`）。
// 读失败时 feCurrent 是空 map，于是 `a.lastApplied[key] = feCurrent[key]` 把
// 「实验前原值」记成空串；回滚时 `admin set frontend config ("k" = "")` ——
// 那不是恢复，是把参数改成空串。
// BE 分支的读失败已经会报错（ApplyBEConfig），但「读成功、却读不到这个键」同样记空串，
// 属于同一类缺陷的另一个入口。
//
// N41 的回滚核验能如实报 FAILED_ENV_DIRTY，但那时参数已经被改成空串了。
// 本文件钉住的是更靠前的一道门：**拿不到可信回滚目标就不改**。
//
// # 为什么用 feAPI 注入缝
//
// FE 读写都要 MySQL，单测没有集群。缺陷发生在「写之前」，所以必须能替换「读原值」
// 这一个外部动作，否则「读失败 ⇒ 一项都不改」这条语义只能靠读代码相信。
// 判断逻辑（哪些键缺原值、要不要失败、快照记什么）仍是被测对象本体。

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// n42FE 是内存里的 FE：Snapshot 读 values，Set 改 values（与真 FE 同构）。
type n42FE struct {
	mu sync.Mutex
	// values 是 `admin show frontend config` 的读数。
	values map[string]string
	// snapshotFails 是「接下来多少次 Snapshot 返回连接失败」。
	snapshotFails int
	// sets 记录写入（回滚把参数设成空串时会出现在这里）。
	sets map[string]string
	// setOrder 记录写入顺序（便于定位是 apply 还是 rollback 写的）。
	setOrder []string
}

func newN42FE(values map[string]string) *n42FE {
	cp := make(map[string]string, len(values))
	for k, v := range values {
		cp[k] = v
	}
	return &n42FE{values: cp, sets: map[string]string{}}
}

func (f *n42FE) Snapshot() (map[string]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.snapshotFails > 0 {
		f.snapshotFails--
		return nil, fmt.Errorf("dial tcp 127.0.0.1:9030: connect: connection refused")
	}
	out := make(map[string]string, len(f.values))
	for k, v := range f.values {
		out[k] = v
	}
	return out, nil
}

func (f *n42FE) Set(key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[key] = value
	f.sets[key] = value
	f.setOrder = append(f.setOrder, key+"="+value)
	return nil
}

func (f *n42FE) value(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[key]
}

func (f *n42FE) setSnapshotFails(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snapshotFails = n
}

func (f *n42FE) writes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.setOrder))
	copy(out, f.setOrder)
	return out
}

// emptyValueWrites 返回「值部分是空串」的写入 —— 也就是缺陷的最终落点。
func (f *n42FE) emptyValueWrites() []string {
	var out []string
	for _, w := range f.writes() {
		if strings.HasSuffix(w, "=") {
			out = append(out, w)
		}
	}
	return out
}

// newN42FEAdapter 构造只走 FE 路径的适配器（scope 缓存为空 ⇒ 参数默认判 fe）。
func newN42FEAdapter(t *testing.T, f *n42FE) *Adapter {
	t.Helper()
	a := New("") // dsn 留空：生产路径的 MySQL 连接在本组用例里永不被使用
	a.mu.Lock()
	a.feAPI = f
	a.paramScopes = map[string]string{}
	a.mu.Unlock()
	a.snapshotBackoff = 0
	return a
}

// snapshotOfStarRocks 复制当前回滚快照。
func (a *Adapter) snapshotOfStarRocks() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]string, len(a.lastApplied))
	for k, v := range a.lastApplied {
		out[k] = v
	}
	return out
}

// statusOfStarRocks 把 Result 折成便于断言的字符串。
func statusOfStarRocks(res *adapter.Result) string {
	if res == nil {
		return "<nil>"
	}
	return fmt.Sprintf("%s(%s)", res.Status, res.Error)
}

const n42FEKey = "query_timeout"

// TestN42_ApplyConfiguration_FESnapshotUnavailable_DoesNotTouchCluster 是缺陷的主证据。
func TestN42_ApplyConfiguration_FESnapshotUnavailable_DoesNotTouchCluster(t *testing.T) {
	f := newN42FE(map[string]string{n42FEKey: "60"})
	f.setSnapshotFails(99) // 一直失败，重试也无法恢复
	a := newN42FEAdapter(t, f)

	ctx := &adapter.Context{WorkDir: t.TempDir(), Configuration: map[string]interface{}{}}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{n42FEKey: "120"})
	snap := a.snapshotOfStarRocks()
	t.Logf("apply 结果: %s err=%v 快照=%v FE 收到写入=%v", statusOfStarRocks(res), err, snap, f.writes())

	if err != nil {
		t.Fatalf("apply 不应返回裸 error，应走结构化失败: %v", err)
	}
	if res != nil && res.Status == adapter.StatusSuccess {
		t.Errorf("FE 快照读不到时 apply 不得报成功（否则就是在没有可信回滚目标的情况下开始实验）")
	}
	if len(snap) != 0 {
		t.Errorf("快照应保持为空（不能把未知原值记成空串），实际 %v", snap)
	}
	if writes := f.writes(); len(writes) != 0 {
		t.Errorf("没有可信回滚目标时不得改动集群，实际写入 %v", writes)
	}
	// 原因码（N45）：读不到 ⇒ 可重试的 SNAPSHOT_UNAVAILABLE。
	if res != nil && res.Cause != adapter.SkipCauseSnapshotUnavailable {
		t.Errorf("读不到快照的原因码应为 SNAPSHOT_UNAVAILABLE，实际 %q", res.Cause)
	}

	// 缺陷的最终落点：回滚。
	rb, rbErr := a.RollbackConfig(ctx)
	t.Logf("回滚结果: %s err=%v FE 收到写入=%v", statusOfStarRocks(rb), rbErr, f.writes())
	if empty := f.emptyValueWrites(); len(empty) != 0 {
		t.Errorf("回滚把参数设成了空串（这就是 N42 的缺陷）: %v", empty)
	}
	if got := f.value(n42FEKey); got != "60" {
		t.Errorf("集群参数应保持原值 60，实际 %q", got)
	}
}

// TestN42_ApplyConfiguration_FESnapshotTransientFailure_RetriesThenApplies 瞬时抖动不能被判死。
func TestN42_ApplyConfiguration_FESnapshotTransientFailure_RetriesThenApplies(t *testing.T) {
	f := newN42FE(map[string]string{n42FEKey: "60"})
	f.setSnapshotFails(2) // 小于默认重试次数，第三次成功
	a := newN42FEAdapter(t, f)

	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()}, map[string]interface{}{n42FEKey: "120"})
	if err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("两次抖动后第三次读成功，apply 应成功，实际 %s err=%v", statusOfStarRocks(res), err)
	}
	if snap := a.snapshotOfStarRocks(); snap[n42FEKey] != "60" {
		t.Fatalf("快照应记录真实原值 60，实际 %v", snap)
	}
	if got := f.value(n42FEKey); got != "120" {
		t.Fatalf("应用后 FE 值应为 120，实际 %q", got)
	}
}

// TestN42_ApplyConfiguration_FEKeyMissingFromSnapshot_FailsBeforeMutation 区分原因：
// 「读不到」是基础设施问题，「读成功但没有这个参数」是参数名/可变更性问题。
func TestN42_ApplyConfiguration_FEKeyMissingFromSnapshot_FailsBeforeMutation(t *testing.T) {
	f := newN42FE(map[string]string{"other_param": "1"})
	a := newN42FEAdapter(t, f)

	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()}, map[string]interface{}{"typo_param": "120"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error，应走结构化失败: %v", err)
	}
	if res == nil || res.Status == adapter.StatusSuccess {
		t.Fatalf("参数名在快照里读不到时 apply 必须失败，实际 %s", statusOfStarRocks(res))
	}
	if !strings.Contains(res.Error, "typo_param") {
		t.Errorf("失败文案应点名缺原值的参数，实际 %q", res.Error)
	}
	if writes := f.writes(); len(writes) != 0 {
		t.Errorf("缺原值时不得改动集群，实际写入 %v", writes)
	}
	if snap := a.snapshotOfStarRocks(); len(snap) != 0 {
		t.Errorf("缺原值时不得留下快照，实际 %v", snap)
	}
	// 原因码（N45）：读成功但缺键 ⇒ SNAPSHOT_KEY_MISSING（重试无效，需对账声明）。
	if res.Cause != adapter.SkipCauseSnapshotKeyMissing {
		t.Errorf("缺键的原因码应为 SNAPSHOT_KEY_MISSING，实际 %q", res.Cause)
	}
}

// TestN42_ApplyConfiguration_FESnapshotOK_RollbackRestoresTrueOriginal
// 正向路径：原值读到了 ⇒ 应用成功、回滚恢复到**真原值**（不是空串）。
func TestN42_ApplyConfiguration_FESnapshotOK_RollbackRestoresTrueOriginal(t *testing.T) {
	f := newN42FE(map[string]string{n42FEKey: "60"})
	a := newN42FEAdapter(t, f)
	ctx := &adapter.Context{WorkDir: t.TempDir()}

	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{n42FEKey: "120"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("原值读得到时 apply 应成功，实际 %s err=%v", statusOfStarRocks(res), err)
	}
	if got := f.value(n42FEKey); got != "120" {
		t.Fatalf("应用后 FE 值应为 120，实际 %q", got)
	}
	if res, err := a.RollbackConfig(ctx); err != nil || res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("回滚应成功，实际 %s err=%v", statusOfStarRocks(res), err)
	}
	if got := f.value(n42FEKey); got != "60" {
		t.Fatalf("回滚后 FE 值应恢复为 60，实际 %q（空串说明回滚目标是空串）", got)
	}
	if empty := f.emptyValueWrites(); len(empty) != 0 {
		t.Errorf("回滚不得把参数设成空串，实际 %v", empty)
	}
}

// TestN42_ApplyConfiguration_BEKeyMissingFromSnapshot_FailsBeforeMutation
// BE 路径的同类缺陷入口：读成功但读不到这个键时也不得记空串就下发。
func TestN42_ApplyConfiguration_BEKeyMissingFromSnapshot_FailsBeforeMutation(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)
	// 把待应用的键显式路由到 BE 路径（newBEAdapter 只预置了 compact_threads 的 scope；
	// paramScope 对未知键默认判 fe，那样就测不到 BE 分支了）。
	a.mu.Lock()
	a.paramScopes["typo_be_key"] = "be"
	a.mu.Unlock()

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"typo_be_key": 8})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error，应走结构化失败: %v", err)
	}
	if res == nil || res.Status == adapter.StatusSuccess {
		t.Fatalf("BE 参数在 /varz 里读不到原值时 apply 必须失败，实际 %s", statusOfStarRocks(res))
	}
	if !strings.Contains(res.Error, "typo_be_key") {
		t.Errorf("失败文案应点名缺原值的参数，实际 %q", res.Error)
	}
	if got := f.value("typo_be_key"); got != "" {
		t.Errorf("缺原值时不得改动 BE，实际被写成 %q", got)
	}
	if snap := a.snapshotOfStarRocks(); len(snap) != 0 {
		t.Errorf("缺原值时不得留下快照，实际 %v", snap)
	}
	// 原因码（N45）：BE 侧缺键同样是 SNAPSHOT_KEY_MISSING（与 FE 侧同一个码 ——
	// 两条路径处理同一个事实，各给一个码就会让报告按「哪个组件」分裂）。
	if res.Cause != adapter.SkipCauseSnapshotKeyMissing {
		t.Errorf("BE 缺键的原因码应为 SNAPSHOT_KEY_MISSING，实际 %q", res.Cause)
	}
}

// TestN42_ApplyConfiguration_BELegitEmptyOriginalIsTrusted 是
// TestN42_ApplyBrokerConfig_LegitEmptyOriginalIsTrusted（pulsar 侧）的**对照用例**，
// 补它的原因是一次变异暴露的覆盖缺口：
//
//	把 MissingSnapshotKeys 的 `_, ok := snapshot[k]`（comma-ok）改成
//	`snapshot[k] == ""`（空串即视为缺原值）后，
//	**pulsar 的用例红了，starrocks 全绿** —— 说明 starrocks 侧没有「合法空串原值」这条用例。
//
// 而这个场景是真实的：BE 参数的原值完全可能是空串（未设置的可选项）。
// 若无此用例，一次「把 comma-ok 简化成空串判断」的重构会静默把
// 「原值是空串」误判成「没有原值」⇒ 拒绝应用 ⇒ 那一类参数再也调不动，
// 而错误文案会说「快照缺少该参数」，指向一个不存在的问题。
func TestN42_ApplyConfiguration_BELegitEmptyOriginalIsTrusted(t *testing.T) {
	f := newFakeBE(map[string]string{"some_be_string": ""}) // 原值合法为空串
	a, ctx, _ := newBEAdapter(t, f)
	a.mu.Lock()
	a.paramScopes["some_be_string"] = "be"
	a.mu.Unlock()

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"some_be_string": "v1"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error，应走结构化结果: %v", err)
	}
	if res == nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("原值合法为空串时应正常应用，实际 %s", statusOfStarRocks(res))
	}
	if got := f.value("some_be_string"); got != "v1" {
		t.Fatalf("BE 应被改成 v1，实际 %q", got)
	}
	// 合法空串原值不是「缺失」：成功结果上不得带任何原因码（N45）。
	if res.Cause != adapter.SkipCauseUnclassified {
		t.Fatalf("原值合法为空串时不该带原因码，实际 %q", res.Cause)
	}

	// 回滚必须恢复成**空串**——那才是原值，不是「没有原值」。
	if rb, err := a.RollbackConfig(ctx); err != nil || rb == nil || rb.Status != adapter.StatusSuccess {
		t.Fatalf("回滚应成功，实际 %s err=%v", statusOfStarRocks(rb), err)
	}
	if got := f.value("some_be_string"); got != "" {
		t.Fatalf("回滚应恢复成空串（那才是原值），实际 %q", got)
	}
}
