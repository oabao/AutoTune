package optimizerwiring

import "rsi-platform/internal/optimizer"

// fixedSearcher 返回预先给定的候选配置（确定性，不依赖随机数）。
//
// # 为什么本包要自带一份（P1c）
//
// 本类型与 `internal/optimizer/searcher_stub_test.go` 中的同名类型逐字一致，
// 唯一差别是 `SearchSpace` 需要写 `optimizer.` 前缀（包边界）。
//
// 它的消费点被 P1c 的「Core / 产品接线」切分拆到了两侧：
//
//	留在 internal/optimizer 的 8 个测试文件（engine_serve / skip_report / …）
//	迁到 tests/optimizerwiring 的 7 个文件（engine_rollback / dependency_gate / …）
//
// Go 的测试符号不能跨包引用，所以「放在一侧、另一侧 import」不可行 ⇒ 两侧各持一份。
// 两份的完整理由见 `internal/optimizer/searcher_stub_test.go` 的注释。
//
// ★ 正因如此，**15 个消费点一行都不用改**：调用点只写 `fixedSearcher{configs: ...}`，
// `optimizer.` 前缀只出现在本定义里。
type fixedSearcher struct {
	configs []map[string]interface{}
}

func (s fixedSearcher) Propose(space *optimizer.SearchSpace, n int) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(s.configs))
	for i, c := range s.configs {
		if n > 0 && i >= n {
			break
		}
		out = append(out, c)
	}
	return out
}

// 编译期锚点：本类型必须满足 optimizer.Searcher（签名逐字匹配即可，接口是结构化的）。
var _ optimizer.Searcher = fixedSearcher{}
