package starrocks

// 本文件是 N45-d T03 的 conformance 测试：**StarRocks 两个通道的判定力**。
//
// 判据树本身在 adapter/param_reconcile_test.go 里逐格钉住了，这里只验三件
// 「纯函数层验不到」的事：
//
//	① 生产形态（读数带全貌）真的能走到三判 / 两判；
//	② 读数**不带**全貌时，行为与改前**一字不差**（这是本设计的安全阀）；
//	③ 一次 apply 只读一次：对账不新增任何外部读。
//
// 全部不需要集群（FE 用 feAPI 注入缝，BE 用 httptest）。

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// catalogFE 是「读数带全貌」的 FE 通道：一次读同时给值与可变性。
type catalogFE struct {
	mu     sync.Mutex
	values map[string]feParamEntry
	// reads 记录读次数：N45-d 的硬约束是「不新增外部读」，一次 apply 只该读一次。
	reads int
	sets  []string
}

func newCatalogFE(entries map[string]feParamEntry) *catalogFE {
	cp := make(map[string]feParamEntry, len(entries))
	for k, v := range entries {
		cp[k] = v
	}
	return &catalogFE{values: cp}
}

func (f *catalogFE) Snapshot() (map[string]string, error) {
	// ★ 也计数：reads 断言的是「一次 apply 一共读了几次 FE」，
	// 只数 Catalog 会让「先 Snapshot 再 Catalog」这种双读实现漏过断言（实测过）。
	f.mu.Lock()
	f.reads++
	f.mu.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]string, len(f.values))
	for k, v := range f.values {
		out[k] = v.Value
	}
	return out, nil
}

// Catalog 是可选能力（feParamCatalog）：带 IsMutable。
func (f *catalogFE) Catalog() (map[string]feParamEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	out := make(map[string]feParamEntry, len(f.values))
	for k, v := range f.values {
		out[k] = v
	}
	return out, nil
}

func (f *catalogFE) Set(key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sets = append(f.sets, key+"="+value)
	entry := f.values[key]
	entry.Value = value
	f.values[key] = entry
	return nil
}

func (f *catalogFE) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// newCatalogAdapter 构造一个 FE 作用域**已观测**的适配器（生产形态）。
//
// 关键：feObserved=true —— 只有观测过 FE 参数集，才允许判「FE 里没有这个键」。
// 直接注入 paramScopes 而不记账（n42 那些测试的做法）会让 feObserved 保持 false，
// 于是结论停在「不可判」——那正是防冤死候选的那道闸。
func newCatalogAdapter(t *testing.T, f *catalogFE, observed bool) *Adapter {
	t.Helper()
	a := New("")
	a.mu.Lock()
	a.feAPI = f
	a.feObserved = observed
	a.mu.Unlock()
	return a
}

// TestFECatalog_TriState 验证 FE 的三判：可变 / 不可变 / 不存在。
func TestFECatalog_TriState(t *testing.T) {
	cases := []struct {
		name     string
		entries  map[string]feParamEntry
		key      string
		observed bool
		wantOK   bool
		wantCode adapter.SkipCause
	}{
		{
			name:     "存在且可动态变更 ⇒ 应用成功",
			entries:  map[string]feParamEntry{"cfg": {Value: "60"}},
			key:      "cfg",
			observed: true,
			wantOK:   false,
		},
		{
			// ★ 真机实测（§1.3）：IsMutable=false 的参数 `admin set` 照样成功、值真的变。
			// 所以「实验前静态」**不是**拒绝理由，它只产告警（见 TestFECatalog_StaticParamWarnsOnly）。
			name:     "存在但实验前是静态 ⇒ 仍然放行（不拒绝）",
			entries:  map[string]feParamEntry{"cfg": {Value: "60", Static: true}},
			key:      "cfg",
			observed: true,
			wantOK:   false,
		},
		{
			name:     "全量表里没有 + 作用域已观测 ⇒ PARAM_KEY_NOT_FOUND",
			entries:  map[string]feParamEntry{"other": {Value: "1"}},
			key:      "typo_key",
			observed: true,
			wantOK:   true,
			wantCode: adapter.SkipCauseParamKeyNotFound,
		},
		{
			// ★ 防冤死候选的那一格：FE 参数集没观测过 ⇒ 不许判「键不存在」。
			name:     "全量表里没有但作用域未观测 ⇒ 不可判",
			entries:  map[string]feParamEntry{"other": {Value: "1"}},
			key:      "typo_key",
			observed: false,
			wantOK:   true,
			wantCode: adapter.SkipCauseSnapshotKeyMissing,
		},
	}
	for _, tc := range cases {
		f := newCatalogFE(tc.entries)
		a := newCatalogAdapter(t, f, tc.observed)
		res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
			map[string]interface{}{tc.key: "120"})
		if err != nil {
			t.Fatalf("%s：apply 不应返回裸 error：%v", tc.name, err)
		}
		if !tc.wantOK {
			if res.Status != adapter.StatusSuccess {
				t.Fatalf("%s：应成功，实际 %s / %q", tc.name, res.Status, res.Error)
			}
			if len(f.sets) != 1 {
				t.Fatalf("%s：成功路径应下发一次，实际 %v", tc.name, f.sets)
			}
			continue
		}
		if res.Status != adapter.StatusFailed {
			t.Fatalf("%s：应失败，实际 %s", tc.name, res.Status)
		}
		if res.Cause != tc.wantCode {
			t.Fatalf("%s：码应为 %q，实际 %q（文案：%s）", tc.name, tc.wantCode, res.Cause, res.Error)
		}
		if !strings.Contains(res.Error, tc.key) {
			t.Fatalf("%s：文案必须点名参数，实际 %q", tc.name, res.Error)
		}
		if len(f.sets) != 0 {
			t.Fatalf("%s：判定不通过时不得下发任何变更（集群未改动），实际 %v", tc.name, f.sets)
		}
	}
}

// TestFECatalogReadsOnlyOnce 验证「对账不新增任何外部读」。
//
// 一次 apply 里要同时拿到「回滚目标」和「全貌」：实现必须用同一次读，
// 否则两份读数会让回滚目标与对账证据来自不同瞬间（N42 的规矩是同一条通道的同一个读数）。
func TestFECatalogReadsOnlyOnce(t *testing.T) {
	f := newCatalogFE(map[string]feParamEntry{"cfg": {Value: "60"}})
	a := newCatalogAdapter(t, f, true)
	if res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"cfg": "120"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("前置条件不成立：apply 应成功，实际 %+v err=%v", res, err)
	}
	if got := f.readCount(); got != 1 {
		t.Fatalf("一次 apply 只应读一次 FE（N45-d 不新增外部读），实际 %d 次", got)
	}
}

// TestFEWithoutCatalogKeepsTodaysBehaviour 验证安全阀：读数不带全貌 ⇒ 与改前一致。
//
// n42FE（既有测试夹具）不实现 Catalog()，所以它走的必须是**原路径**：
// 缺键 ⇒ SNAPSHOT_KEY_MISSING + 原文案。这条同时也是 n42_snapshot_test.go 里
// FE 缺键用例「不该红」的原因说明。
func TestFEWithoutCatalogKeepsTodaysBehaviour(t *testing.T) {
	f := newN42FE(map[string]string{"other_param": "1"})
	a := newN42FEAdapter(t, f)
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"typo_param": "120"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Cause != adapter.SkipCauseSnapshotKeyMissing {
		t.Fatalf("读数不带全貌时必须是 SNAPSHOT_KEY_MISSING（改前行为），实际 %q", res.Cause)
	}
	// 原文案一字不改。
	if !strings.Contains(res.Error, "可能是参数名拼错、该参数不允许动态变更") {
		t.Fatalf("不可判时必须沿用原话术，实际 %q", res.Error)
	}
}

// TestBECatalog_TwoState 验证 BE 的两判（/varz 是全量表，但没有可变性列）。
func TestBECatalog_TwoState(t *testing.T) {
	// ① 存在 ⇒ 应用成功（可变性未知，留给下发的真实结果）。
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)
	a.mu.Lock()
	a.beObserved = true // 生产形态：/varz 已在发现阶段读到过
	a.mu.Unlock()
	if res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"compact_threads": 8}); err != nil ||
		res.Status != adapter.StatusSuccess {
		t.Fatalf("存在的 BE 参数应可应用，实际 %+v err=%v", res, err)
	}

	// ② 不存在 ⇒ PARAM_KEY_NOT_FOUND（首次有依据地怪候选）。
	f2 := newFakeBE(map[string]string{"compact_threads": "4"})
	a2, ctx2, _ := newBEAdapter(t, f2)
	a2.mu.Lock()
	a2.paramScopes["typo_be_key"] = paramScopeBE
	a2.beObserved = true
	a2.mu.Unlock()
	res, err := a2.ApplyConfiguration(ctx2, map[string]interface{}{"typo_be_key": 8})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Cause != adapter.SkipCauseParamKeyNotFound {
		t.Fatalf("全量表里没有这个键 ⇒ PARAM_KEY_NOT_FOUND，实际 %q（文案：%s）", res.Cause, res.Error)
	}
	if !strings.Contains(res.Error, "typo_be_key") {
		t.Fatalf("文案必须点名参数，实际 %q", res.Error)
	}
	if got := f2.value("typo_be_key"); got != "" {
		t.Fatalf("判定不通过时不得改动 BE，实际被写成 %q", got)
	}
	if snap := a2.snapshotOfStarRocks(); len(snap) != 0 {
		t.Fatalf("判定不通过时不得留下快照，实际 %v", snap)
	}
}

// TestBEScopeUnobservedStaysUndecidable 验证 BE 侧的同一条防冤死闸。
//
// BE 参数集没观测过（发现阶段 /varz 读失败）⇒ 不许判「BE 里没有这个键」。
// 否则一个真实的 BE 参数被路由到 FE、或 BE 参数集缺了一块，都会被算成候选的错。
func TestBEScopeUnobservedStaysUndecidable(t *testing.T) {
	f := newFakeBE(map[string]string{"compact_threads": "4"})
	a, ctx, _ := newBEAdapter(t, f)
	a.mu.Lock()
	a.paramScopes["typo_be_key"] = paramScopeBE
	a.beObserved = false // 发现阶段没读到 BE 参数集
	a.mu.Unlock()

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"typo_be_key": 8})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Cause == adapter.SkipCauseParamKeyNotFound {
		t.Fatalf("作用域未观测时不得判「键不存在」（会冤死候选），实际 %q", res.Cause)
	}
	if res.Cause != adapter.SkipCauseSnapshotKeyMissing {
		t.Fatalf("作用域未观测 ⇒ 不可判，实际 %q", res.Cause)
	}
}

// TestFECatalogUnavailableStillRetryable 验证「读不到」仍是可重试的那个码。
//
// 对账能力不该改变「读不到」的处置：那是环境问题（可重试），与「键不可改」相反。
func TestFECatalogUnavailableStillRetryable(t *testing.T) {
	a := New("")
	a.snapshotAttempts = 2
	a.snapshotBackoff = 0
	a.mu.Lock()
	a.feAPI = &failingCatalogFE{}
	a.mu.Unlock()

	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"cfg": "1"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Cause != adapter.SkipCauseSnapshotUnavailable {
		t.Fatalf("读不到应仍可重试（SNAPSHOT_UNAVAILABLE），实际 %q", res.Cause)
	}
	if res.Cause.Retriable() != true {
		t.Fatal("SNAPSHOT_UNAVAILABLE 必须标成可重试")
	}
}

// failingCatalogFE 是「读不到」的通道替身（Catalog 也实现，但一定报错）。
type failingCatalogFE struct{}

func (failingCatalogFE) Snapshot() (map[string]string, error) {
	return nil, errors.New("dial tcp 127.0.0.1:9030: connect: connection refused")
}

func (failingCatalogFE) Catalog() (map[string]feParamEntry, error) {
	return nil, errors.New("dial tcp 127.0.0.1:9030: connect: connection refused")
}

func (failingCatalogFE) Set(string, string) error { return nil }

// beVarzOnly 是只实现 /varz 的 BE（POST 一律失败），用于验证「两判」只依赖读数。
type beVarzOnly struct{ values map[string]string }

func (f *beVarzOnly) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/varz" {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	var b strings.Builder
	b.WriteString("<html><body><div>Configurations</div><pre>")
	for k, v := range f.values {
		b.WriteString(k + "=" + v + "\n")
	}
	b.WriteString("</pre><div>Memory</div></body></html>")
	_, _ = io.WriteString(w, b.String())
}

// TestBEVarzIsFullTable 记录「/varz 是全量表」这条数据源事实。
//
// 两判的全部依据就是它：只有全量表，「没有这个键」才等于「不存在」。
// 如果哪天 /varz 变成只返回部分配置，这条会红 —— 那正是必须重新评估判定力的时刻。
func TestBEVarzIsFullTable(t *testing.T) {
	f := &beVarzOnly{values: map[string]string{"compact_threads": "4", "empty_key": ""}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	a := New("")
	a.mu.Lock()
	a.paramScopes = map[string]string{"compact_threads": paramScopeBE, "empty_key": paramScopeBE, "missing_key": paramScopeBE}
	a.beObserved = true
	a.mu.Unlock()
	ctx := &adapter.Context{WorkDir: t.TempDir(), Environment: map[string]string{"STARROCKS_BE_HTTP": srv.URL}}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"missing_key": 1})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Cause != adapter.SkipCauseParamKeyNotFound {
		t.Fatalf("全量表缺键 ⇒ PARAM_KEY_NOT_FOUND，实际 %q", res.Cause)
	}
}

// TestFECatalog_StaticParamWarnsOnly 是 §1.3 的端到端守门：**告警，不拒绝**。
//
// 真机实测（本机 starrocks 容器）：
//
//	初始 audit_log_json_format=false IsMutable=false
//	admin set ... = "true"  ⇒ 没有报错
//	之后 值=true IsMutable=true     ← 连可变性都被改了
//
// ⇒ 实验前静态**不是**拒绝理由（拒绝会静默杀掉一个会成功的合法候选），
// 但它带来两处「这份数据能不能当证据」的问题，必须以告警透出：
//
//	① 取值可能未在运行时生效 ⇒ 指标等于基线时不能判「这个参数没用」；
//	② IsMutable 被永久翻成 true，回滚恢复不了，而核验只比取值 ⇒ 核验看不见的漂移。
func TestFECatalog_StaticParamWarnsOnly(t *testing.T) {
	f := newCatalogFE(map[string]feParamEntry{"audit_log_json_format": {Value: "false", Static: true}})
	a := newCatalogAdapter(t, f, true)

	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"audit_log_json_format": "true"})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	// ① 必须成功（真机证明它改得动）。
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("实验前静态的参数必须放行（真机证明 set 会成功），实际 %s / %q", res.Status, res.Error)
	}
	if res.Cause != adapter.SkipCauseUnclassified {
		t.Fatalf("放行路径不得带任何原因码，实际 %q", res.Cause)
	}
	// ② 真的下发了（不是「判过了但没写」）。
	if len(f.sets) != 1 || f.sets[0] != "audit_log_json_format=true" {
		t.Fatalf("应真的下发一次 set，实际 %v", f.sets)
	}
	// ③ 两条告警，**逐字**比对。
	//
	// ★ 预期文本在这里**独立写出**，不调用 staticParamNotes 生成：
	// 调生成函数就是自我实现的断言 —— 改坏生成函数（改一个字、丢一条）它照样绿。
	// 这段文案解释的是本产品的静态参数语义（是否需重启、能否回滚），
	// 所以所有者是本 Adapter；任何措辞改动都必须同步改这里的预期，改不动就说明改错了。
	wantWarnings := []string{
		"参数 audit_log_json_format 在实验前是静态参数（IsMutable=false）：`admin set` 成功只说明配置表里的值变了，" +
			"**不说明运行时行为已生效**（静态参数通常需要重启）；若该候选的指标与基线相同，" +
			"不能据此判定「这个参数没用」（N45-i）",
		"本次变更把参数 audit_log_json_format 从静态提升为动态（IsMutable 由 false 变 true），这个副作用**不可回滚**：" +
			"取值可以写回原值，动态能力状态恢复不了，而回滚核验只比对取值 ⇒ 这是一处核验看不见的环境漂移（N45-i）",
	}
	if len(res.Warnings) != 2 {
		t.Fatalf("必须带两条告警（未生效风险 + 状态不可回滚），实际 %d 条：%v", len(res.Warnings), res.Warnings)
	}
	if !reflect.DeepEqual(res.Warnings, wantWarnings) {
		t.Fatalf("告警文案必须逐字一致（文案的所有者是这个 Adapter，Core 只透传）：\n got=%v\nwant=%v",
			res.Warnings, wantWarnings)
	}
	// ④ 回滚目标仍在（告警不等于「不用回滚」）。
	if snap := a.snapshotOfStarRocks(); len(snap) != 1 {
		t.Fatalf("仍必须记录回滚目标，实际 %v", snap)
	}
}

// TestFECatalog_StaticParamNotesNeverEmpty 是**生产侧**的契约守门。
//
// Core 的契约是「键在 StaticNotes 里 ⇒ 值必须非空」，违反时 ReconcileDomainParams
// 直接返回契约错误（调用点落 PLATFORM_WIRING）。本用例把这条契约钉在**产生点**上：
// 漏填要在最近的测试里炸，而不是等到运行时把一次 apply 变成「平台接线缺口」。
//
// 同时钉住两条「不产条目」的判据：动态参数不产条目；读数里没有的键不产条目
// （「没有读数」不许被当成「静态」）。catalog 为 nil 时整体为 nil。
func TestFECatalog_StaticParamNotesNeverEmpty(t *testing.T) {
	catalog := map[string]feParamEntry{
		"static_a": {Value: "1", Static: true},
		"static_b": {Value: "2", Static: true},
		"dynamic":  {Value: "3", Static: false},
	}
	notes := staticParamNotes([]string{"static_a", "static_b", "dynamic", "missing"}, catalog)
	if len(notes) != 2 {
		t.Fatalf("只有两个静态键应产条目，实际 %d 个：%v", len(notes), notes)
	}
	for _, key := range []string{"static_a", "static_b"} {
		list, ok := notes[key]
		if !ok {
			// 注意这里**不会**被 Core 的契约校验兜住：生成函数没产条目 ⇒ Core 收到的 map 里
			// 根本没有这个键 ⇒ Core 认为是「该产品没有静态参数」，不报错、也不出告警。
			// 也就是说这是**唯一一个「漏填不会被 Core 发现」的位置**，只能靠本测试在产生点炸。
			t.Fatalf("静态键 %s 必须产条目（漏了 Core 无从发现：map 里没这个键 = 未声明，不会报契约错误），实际 notes=%v", key, notes)
		}
		if len(list) == 0 {
			t.Fatalf("静态键 %s 的文案不得为空（Core 契约要求非空）", key)
		}
		for i, note := range list {
			if strings.TrimSpace(note) == "" {
				t.Fatalf("静态键 %s 的第 %d 条文案是空白（Core 契约要求每条非空白）", key, i+1)
			}
		}
	}
	// 动态参数与读数里没有的键都不得产条目。
	for _, key := range []string{"dynamic", "missing"} {
		if _, ok := notes[key]; ok {
			t.Fatalf("%s 不该出现在静态告警里（它不是「实验前静态」）：%v", key, notes[key])
		}
	}
	// 读数不带全貌 ⇒ 不知道谁是静态 ⇒ 一个条目都不产（不许猜）。
	if got := staticParamNotes([]string{"static_a"}, nil); got != nil {
		t.Fatalf("catalog 为 nil 时不得产条目（「没有读数」不是「静态」），实际 %v", got)
	}
}

// TestFECatalog_DynamicParamNoWarnings 是对照组：实验前就可动态变更 ⇒ 无告警。
//
// 没有这条，「无告警」与「忘了算告警」就不可区分。
func TestFECatalog_DynamicParamNoWarnings(t *testing.T) {
	f := newCatalogFE(map[string]feParamEntry{"cfg": {Value: "60"}}) // Static=false
	a := newCatalogAdapter(t, f, true)
	res, err := a.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"cfg": "120"})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("应成功，实际 %+v err=%v", res, err)
	}
	if len(res.Warnings) != 0 {
		t.Fatalf("实验前可动态变更的参数不该有告警，实际 %v", res.Warnings)
	}
}

// TestBEDiscoveryThenApplyJudgesKeyNotFound 是**生产路径**的两判证据。
//
// # 为什么必须有它
//
// N45-d 的两判（PARAM_KEY_NOT_FOUND）依赖一个前提：作用域**观测过**
// （`beObserved=true`）。而这个记账只发生在发现阶段。只测「直接注入 paramScopes」的
// 夹具（n42 那批）覆盖不到它 —— 那种夹具不会记账，结论只能停在「不可判」。
// 于是「生产路径能判缺键」就会一直是一句没有证据的声明。
//
// 本用例走 `assembleDiscoveredParams`（`DiscoverParameters` 在拿到两处读数之后
// 调用的**同一个函数**），再走真实的 ApplyConfiguration：
//
//	发现阶段（FE 正常、BE 正常）⇒ 两个观测位都记账 ⇒ paramScopes 填充
//	apply 一个 BE 键（/varz 里没有）⇒ 两判 ⇒ PARAM_KEY_NOT_FOUND
//
// 未覆盖的只有 `connect()` 与两处 HTTP/SQL 往返（那是 IO，不是判定）。
func TestBEDiscoveryThenApplyJudgesKeyNotFound(t *testing.T) {
	// ① 发现阶段：FE 读到了（含一个参数），BE 读到了（含 compact_threads）。
	be := newFakeBE(map[string]string{"compact_threads": "4"})
	srv := httptest.NewServer(be)
	t.Cleanup(srv.Close)

	a := New("")
	res := a.assembleDiscoveredParams(
		[]feConfig{{Key: "fe_param", Value: "1", IsMutable: true}}, nil,
		[]kv{{key: "compact_threads", value: "4"}}, nil)
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("发现阶段应成功，实际 %+v", res)
	}
	if !a.scopeObserved(paramScopeBE) || !a.scopeObserved(paramScopeFE) {
		t.Fatal("发现成功后两个作用域都应被记账为「已观测」")
	}

	// ② apply 一个 BE 路由的键，而 /varz 全量表里没有它。
	a.mu.Lock()
	a.paramScopes["typo_be_key"] = paramScopeBE
	a.mu.Unlock()
	ctx := &adapter.Context{WorkDir: t.TempDir(),
		Environment: map[string]string{"STARROCKS_BE_HTTP": srv.URL}}

	applyRes, err := a.ApplyConfiguration(ctx, map[string]interface{}{"typo_be_key": 8})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if applyRes.Status != adapter.StatusFailed {
		t.Fatalf("全量表里没有这个键 ⇒ apply 必须失败，实际 %+v", applyRes)
	}
	if applyRes.Cause != adapter.SkipCauseParamKeyNotFound {
		t.Fatalf("生产路径上应两判 ⇒ PARAM_KEY_NOT_FOUND，实际 %q（文案：%s）", applyRes.Cause, applyRes.Error)
	}
	if !applyRes.Cause.BlamesCandidate() {
		t.Fatal("PARAM_KEY_NOT_FOUND 必须怪候选（这是首次有依据地怪它）")
	}
	// 关键：不能改动集群。
	if got := be.value("typo_be_key"); got != "" {
		t.Fatalf("判定不通过时不得改动 BE，实际写成 %q", got)
	}
	if snap := a.snapshotOfStarRocks(); len(snap) != 0 {
		t.Fatalf("判定不通过时不得留下快照，实际 %v", snap)
	}
}

// TestBEDiscoveryFailureKeepsScopeUnobserved 是对照组：BE 发现失败 ⇒ 不记账 ⇒ 不可判。
//
// 没有这条，「记账」与「永远记 true」不可区分（变异 MB4 就是后者）。
func TestBEDiscoveryFailureKeepsScopeUnobserved(t *testing.T) {
	be := newFakeBE(map[string]string{"compact_threads": "4"})
	srv := httptest.NewServer(be)
	t.Cleanup(srv.Close)

	a := New("")
	res := a.assembleDiscoveredParams(
		[]feConfig{{Key: "fe_param", Value: "1", IsMutable: true}}, nil,
		nil, errors.New("BE /varz 读失败"))
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("FE 读到了就应成功（BE 失败不该让整个发现失败），实际 %+v", res)
	}
	if a.scopeObserved(paramScopeBE) {
		t.Fatal("BE 读失败时 beObserved 必须为 false（否则会冤死 BE 候选）")
	}
	if !a.scopeObserved(paramScopeFE) {
		t.Fatal("FE 读到了，feObserved 应为 true")
	}

	// BE 作用域未观测 ⇒ 缺键落「不可判」，不能怪候选。
	a.mu.Lock()
	a.paramScopes["typo_be_key"] = paramScopeBE
	a.mu.Unlock()
	ctx := &adapter.Context{WorkDir: t.TempDir(),
		Environment: map[string]string{"STARROCKS_BE_HTTP": srv.URL}}
	applyRes, err := a.ApplyConfiguration(ctx, map[string]interface{}{"typo_be_key": 8})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if applyRes.Cause != adapter.SkipCauseSnapshotKeyMissing {
		t.Fatalf("BE 未观测 ⇒ 不可判（SNAPSHOT_KEY_MISSING），实际 %q", applyRes.Cause)
	}
}
