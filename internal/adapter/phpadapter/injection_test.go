package phpadapter

// 本文件是 N45-j 在 PHP 上的验收。
//
// PHP 是这批里**调优面最宽**的一个（OPcache / 内存 / realpath / php-fpm 池 / serve / 构建），
// 探测目标因此是**六个只读配置的构建器**：iniSettingsOf / phpOptionArgs /
// composerInstallCommand / staticCheckCommand / listenPort / fpmPoolConfig / runExtras /
// runtimeEnv / serveModeOf / optimizeAutoloaderOf。
//
// 实测可探测 **29/35 = 83%**，例外 6 条（都需要 `*project`）。

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// TestProbeDistinguishesInjection 硬约束 ①：探测必须能说「不」（经**生产路径**）。
func TestProbeDistinguishesInjection(t *testing.T) {
	a := New()
	got := a.injectedKeysFrom([]string{paramOpcacheMemoryConsumption, "__probe_never_injected__"})
	joined := strings.Join(got, ",")
	if strings.Contains(joined, "__probe_never_injected__") {
		t.Fatalf("探测把「绝不会被注入」的键报成已注入（多报）：%v", got)
	}
	if !strings.Contains(joined, paramOpcacheMemoryConsumption) {
		t.Fatalf("探测漏掉了确实会被注入的键 %q：%v", paramOpcacheMemoryConsumption, got)
	}
}

// TestProbeIsPerKey 硬约束 ②：单独探测、互不带入。
func TestProbeIsPerKey(t *testing.T) {
	a := New()
	only := strings.Join(a.injectedKeysFrom([]string{paramOpcacheEnable}), ",")
	if strings.Contains(only, paramPM) {
		t.Fatalf("只设 opcache_enable 却把 pm 也算成注入：%s", only)
	}
}

// TestInjectedKeysAreIdempotent 硬约束 ③。
func TestInjectedKeysAreIdempotent(t *testing.T) {
	a := New()
	first := strings.Join(a.injectedKeys(), ",")
	for i := 0; i < 5; i++ {
		if got := strings.Join(a.injectedKeys(), ","); got != first {
			t.Fatalf("自报清单不稳定（第 %d 次）：%q vs %q", i, got, first)
		}
	}
}

// TestInjectedCoversEveryDeclaredKey 硬约束 ④：声明键必须全覆盖（少报最疼）。
func TestInjectedCoversEveryDeclaredKey(t *testing.T) {
	a := New()
	covered := map[string]bool{}
	for _, k := range a.injectedKeys() {
		covered[k] = true
	}
	declared := map[string]bool{}
	for _, s := range parameterSchemas() {
		declared[s.Name] = true
	}
	for _, d := range loadDimensions() {
		declared[d.Name] = true
	}
	for k := range declared {
		if !covered[k] {
			t.Fatalf("声明的可调键 %q 不在自报里（少报 ⇒ 候选会被误跳过）", k)
		}
	}
}

// TestUnprobeableKeysAreInReportOrExplicitlyNot 例外清单三个方向 + 防空转。
func TestUnprobeableKeysAreInReportOrExplicitlyNot(t *testing.T) {
	a := New()
	in := map[string]bool{}
	for _, k := range a.injectedKeys() {
		in[k] = true
	}
	var yes, no int
	for _, e := range unprobeableKeys {
		if strings.TrimSpace(e.reason) == "" {
			t.Fatalf("例外 %q 没写理由（空理由等于「我不知道为什么，但它例外」）", e.key)
		}
		if e.inReport {
			yes++
			if !in[e.key] {
				t.Fatalf("例外 %q 标记 inReport:true 但不在自报里（少报）", e.key)
			}
		} else {
			no++
			if in[e.key] {
				t.Fatalf("例外 %q 标记 inReport:false 却在自报里（多报）", e.key)
			}
		}
	}
	if yes == 0 || no == 0 {
		t.Fatalf("例外清单必须同时含 true/false 样本，实际 %d/%d", yes, no)
	}
}

// TestCoverageLowerBound 覆盖率下界。
//
// 实测 29/35 = 83% ⇒ 按团队规则（实际 ≥ 80% 用 80%）取 80%。
func TestCoverageLowerBound(t *testing.T) {
	declared := map[string]bool{}
	for _, s := range parameterSchemas() {
		declared[s.Name] = true
	}
	for _, d := range loadDimensions() {
		declared[d.Name] = true
	}
	total := len(declared)
	probeable := 0
	for _, k := range a().injectedKeys() {
		if declared[k] {
			probeable++
		}
	}
	ratio := float64(probeable) / float64(total)
	t.Logf("可探测覆盖：%d/%d = %.0f%%（例外 %d 条，均需 *project）", probeable, total, ratio*100, len(unprobeableKeys))
	if ratio < 0.8 {
		t.Fatalf("可探测比例跌到 %.0f%%（%d/%d），低于 80%% 下界：通常意味着某个键从可探测退化成例外了", ratio*100, probeable, total)
	}
}

func a() *Adapter { return New() }

// TestFailurePathDoesNotReport 钉住「失败路径不自报」。
func TestFailurePathDoesNotReport(t *testing.T) {
	ad := New()
	res, err := ad.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{"__unknown_key__": 1})
	if err != nil {
		t.Fatalf("apply 不应返回裸 error：%v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未知键必须被拒绝，实际 %+v", res)
	}
	// ★ 断言 `Reported`（语义位），不断言零值。
	if res.Injected.Reported {
		t.Fatalf("失败路径**不得**自报（配置未落地 ⇒ 平台不该判），实际 %+v", res.Injected)
	}
}

// TestProbeValueDiffersFromDefault 钉住「探针值撞默认」这个陷阱。
//
// 本包实测踩到两处：`serve_mode` 的默认/空值都回退 `builtin`（探针必须用映射不同的值）；
// `optimize_autoloader` 默认 true（探针必须用 false）。这条用例把「探针必须与默认不同」
// 变成可执行的检查：对每个布尔/枚举探针，若把它换成默认值，探测必须**失效**。
func TestProbeValueDiffersFromDefault(t *testing.T) {
	// serve_mode：默认与 "" 都映射到 builtin ⇒ 探针必须选 builtin 之外的值。
	if serveModeOf(&adapter.Context{Configuration: nil}) == "fpm" {
		t.Fatal("serve_mode 的默认已变成 fpm，探针值需要重新选")
	}
	if serveModeOf(&adapter.Context{Configuration: map[string]interface{}{paramServeMode: "fpm"}}) != "fpm" {
		t.Fatal("探针值 fpm 没有产生不同的映射 —— 探测会把它误判成不注入")
	}
	// optimize_autoloader：未配置时返回 true ⇒ 探针必须用 false。
	if !optimizeAutoloaderOf(&adapter.Context{Configuration: nil}) {
		t.Fatal("optimize_autoloader 的默认已变成 false，探针值需要重新选")
	}
	if optimizeAutoloaderOf(&adapter.Context{Configuration: map[string]interface{}{paramOptimizeAutoloader: false}}) {
		t.Fatal("探针值 false 没有改变行为 —— 探测会把它误判成不注入")
	}
}

// TestRealApplyReportsInjection 生产者连着。
func TestRealApplyReportsInjection(t *testing.T) {
	ad := New()
	res, err := ad.ApplyConfiguration(&adapter.Context{WorkDir: t.TempDir()},
		map[string]interface{}{paramOpcacheMemoryConsumption: 256})
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("apply 应成功，实际 %+v err=%v", res, err)
	}
	if !res.Injected.Reported {
		t.Fatal("必须自报")
	}
	report := adapter.ReconcileInjectedParams([]string{paramOpcacheMemoryConsumption, "__never__"},
		res.Injected, "php-adapter")
	code, ok := report.Cause()
	if !ok || code != adapter.SkipCauseParamAcceptedButIgnored {
		t.Fatalf("未被消费的键必须产生 PARAM_ACCEPTED_BUT_IGNORED，实际 (%q,%v)", code, ok)
	}
}
