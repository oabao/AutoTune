package optimizer

// fixedSearcher 返回预先给定的候选配置（确定性，不依赖随机数）。
//
// # 为什么它住在独立文件里（P1c）
//
// 本类型是**纯通用**的 Searcher 最小确定性实现 —— 不依赖任何具体 Adapter，
// 不含产品词。但它的消费点被 P1c 的「Core / 产品接线」切分拆到了两侧：
//
//	留在 internal/optimizer 的 8 个测试文件（engine_serve / skip_report / …）
//	迁到 tests/optimizerwiring 的 7 个文件（engine_rollback / dependency_gate / …）
//
// Go 的测试符号不能跨包引用，所以「放在一侧、另一侧 import」不可行 ⇒
// 两侧各持一份。**这不是重复代码**：12 行零逻辑的确定性桩，两份不会漂移；
// 而强行合并成导出的共享测试包（internal/optimizertest）会把它变成生产依赖，
// 代价远大于收益。
//
// 本文件不承载任何 Test/Benchmark —— 它只是桩的落脚点，故意单独成文件，
// 避免下一次「文件迁出」又把定义带走。
//
// 消费点（留在侧）：candidate_events_test.go / domain_unknown_test.go /
// domain_unknown_apply_skip_test.go / engine_serve_test.go /
// engine_serve_network_test.go / nothing_measured_test.go /
// param_injection_wiring_test.go / skip_report_test.go（共 8 个文件）。
type fixedSearcher struct {
	configs []map[string]interface{}
}

func (s fixedSearcher) Propose(space *SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(s.configs))
	for i, c := range s.configs {
		if n > 0 && i >= n {
			break
		}
		out = append(out, c)
	}
	return out
}
