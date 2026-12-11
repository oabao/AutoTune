package starrocks

import "rsi-platform/internal/adapter"

// DefaultProgram 返回 StarRocks 的内置程序声明（随平台出厂）。
//
// # 为什么声明放在这里而不是 Core
//
// 展示名里的版本号（4.0.11）是**样本口径**，属本包（platform-positioning §10.4：
// Adapter 与 Sample 分离，固定版本只能写在 Adapter/样本侧，不得回污 Core）。
//
// # 消费点
//
// internal/adapter/bootstrap.Programs → cmd/rsi-web/main.go 注入
// controlplane.NewRegistryWithAdapters → 成为 /api/v1/programs 里的一条内置程序。
func DefaultProgram() adapter.ProgramDecl {
	return adapter.ProgramDecl{
		ID:            "starrocks",
		Name:          "StarRocks 4.0.11（OLAP 数据库）",
		Language:      "C++",
		AdapterID:     "starrocks-adapter",
		DomainAdapter: "starrocks-adapter",
		Minimize:      []string{"query_latency_ms", "base_compaction_cost_time_ms"},
		ProgramType:   "distributed",
		SourceType:    "docker",
		Evolution: adapter.EvolutionContract{
			Version:            1,
			Declared:           true,
			MaxLevel:           adapter.LevelL1,
			Scopes:             []string{"runtime", "env", "jvm", "build", "dynamic"},
			AllowedChangeTypes: []string{"PARAMETER", "CONFIG", "RUNTIME"},
			VerificationByLevel: map[string]string{
				"L1": "verification.l1.default",
			},
			ApprovalLevel: "create_program",
		},
	}
}
