package adapter

import (
	"sort"
	"strings"
	"testing"
)

// 本文件覆盖 IsBuiltinLoadMetric（http_load_driver.go），它是「Manifest 声明的指标名」
// 与「内置压测通路真能产出的指标名」之间的唯一判据。
//
// 为什么必须测：Adapter 用它对 Manifest 筛一遍再传给 HTTPLoadOptions.DeclaredMetrics。
//   - 该返回 true 却返回 false ⇒ 内置驱动把整条 serve 链路判成「声明了给不出的补充指标」
//     直接拒绝执行（表现为「serve 评测跑不起来」，与指标本身无关）；
//   - 该返回 false 却返回 true ⇒ 用户声明了 extra 指标却永远取不到值，
//     优化目标恒定、优化在空转，且**没有任何错误提示**（这才是最贵的一种错）。
//
// ★ 断言直接以 builtinLoadMetricNames 为基准遍历，而不是手抄一遍指标名：
// 手抄的清单会在「驱动新增一个指标」时静默过期，本用例就失去了守卫作用。

// TestIsBuiltinLoadMetric_EveryWhitelistedName 遍历白名单本身，保证「表里有 ⇒ 判 true」。
func TestIsBuiltinLoadMetric_EveryWhitelistedName(t *testing.T) {
	if len(builtinLoadMetricNames) == 0 {
		t.Fatal("内置指标白名单不能为空（否则所有 Manifest 声明都会被判成不支持）")
	}
	names := make([]string, 0, len(builtinLoadMetricNames))
	for name := range builtinLoadMetricNames {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if !IsBuiltinLoadMetric(name) {
			t.Errorf("白名单里的 %q 必须被判为内置指标", name)
		}
		// 前后空白必须被 TrimSpace 吃掉：Manifest 里手写指标名时
		// 留一个空格（" throughput"）是常见现象，那些名字仍由同一通路产出。
		if !IsBuiltinLoadMetric(" " + name + "\t") {
			t.Errorf("带前后空白的 %q 必须被判为内置指标（实现里有 TrimSpace）", name)
		}
	}
	t.Logf("内置指标白名单（%d 个）：%s", len(names), strings.Join(names, ", "))
}

// TestIsBuiltinLoadMetric_OnceSemanticsNamesAreNotBuiltin 是本函数存在的**理由本身**。
//
// once 语义下由被测程序自报的指标名（latency_ms / memory_bytes / wall_ms）与内置
// 通路给出的名字（latency_p99_ms / memory_peak_bytes）**长得很像但不是同一个东西**。
// 如果把它们判成内置指标，驱动会照单全收，然后用户看着「latency_ms 一直是 0」排查半天；
// 反过来（把它们筛掉）才是正确行为：serve 模式的延迟由平台换名产出。
func TestIsBuiltinLoadMetric_OnceSemanticsNamesAreNotBuiltin(t *testing.T) {
	// 这几个名字来自 js 适配器 Manifest（manifest.go 的 MetricSchemas）里的 once 语义声明。
	notBuiltin := []string{"latency_ms", "memory_bytes", "wall_ms"}
	for _, name := range notBuiltin {
		if IsBuiltinLoadMetric(name) {
			t.Errorf("%q 是 once 语义下由程序自报的指标，不能算内置通路产出（serve 模式下由平台换名给出）", name)
		}
	}
	// 名字相似但确实由内置通路产出：必须判 true，否则 js 的 serve 链路会被整条拒掉。
	builtin := []string{"latency_p99_ms", "latency_mean_ms", "memory_peak_bytes", "cpu_seconds", "throughput", "error_rate"}
	for _, name := range builtin {
		if !IsBuiltinLoadMetric(name) {
			t.Errorf("%q 由 rsi-loadgen / 平台资源采样产出，必须判为内置指标", name)
		}
	}
}

// TestIsBuiltinLoadMetric_MissesAndEdgeCases 覆盖不命中与边界输入。
func TestIsBuiltinLoadMetric_MissesAndEdgeCases(t *testing.T) {
	cases := []struct {
		name string
		want bool
		why  string
	}{
		{name: "", want: false, why: "空名不是指标（否则 validateDeclaredMetrics 会把空声明当成已支持）"},
		{name: "   ", want: false, why: "全空白 TrimSpace 后为空，同样不算内置指标"},
		{name: "throughput_p99", want: false, why: "前缀相同不等于同一个指标名"},
		{name: "latency_p999_ms", want: false, why: "分位名必须精确匹配，不能靠前缀猜"},
		{name: "cpu-seconds", want: false, why: "连字符不是合法指标名（下划线才是）"},
		{name: " cpu_seconds ", want: true, why: "前后空白不影响判定"},
		{name: "\nthroughput\n", want: true, why: "换行同样属于空白"},
	}
	for _, tc := range cases {
		if got := IsBuiltinLoadMetric(tc.name); got != tc.want {
			t.Errorf("IsBuiltinLoadMetric(%q) = %v，期望 %v（%s）", tc.name, got, tc.want, tc.why)
		}
	}
}
