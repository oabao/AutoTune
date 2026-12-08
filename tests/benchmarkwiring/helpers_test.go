package benchmarkwiring

import "rsi-platform/internal/benchmark"

// metricNames 与 internal/benchmark/serve_benchmark_test.go:910 的定义**逐字一致**，
// 唯一差别是 MetricStats 需要写 benchmark. 前缀（包边界）。
//
// # 为什么本包要自带一份（P1d）
//
// 它的消费点被 P1d 的「Core / 产品接线」切分拆到了两侧：
//
//	留在 internal/benchmark 的 2 个测试文件（serve_benchmark_test.go 8 处、
//	  serve_probe_target_test.go 1 处）
//	迁到 tests/benchmarkwiring 的 1 个文件（serve_benchmark_real_test.go 2 处）
//
// Go 的测试符号不能跨包引用，所以「放在一侧、另一侧 import」不可行 ⇒ 两侧各持一份。
// 与 P1c 的 fixedSearcher 同一手法（见 docs/governance/p1c-design.md §4）。
//
// 原定义住在 serve_benchmark_test.go 里而不是独立文件：它的定义文件**不迁出**，
// 抽出独立文件只增加 churn。若将来 serve_benchmark_test.go 需要迁出，
// **先**把本函数抽到 internal/benchmark/test_helpers_test.go 再迁（否则会一带两断）。
func metricNames(metrics map[string]*benchmark.MetricStats) []string {
	names := make([]string, 0, len(metrics))
	for name := range metrics {
		names = append(names, name)
	}
	return names
}
