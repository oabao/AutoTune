package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/knowledge"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// TestRunnerPersistKnowledgeAndArtifacts 验证任务完成后知识沉淀与产物落盘的接线。
func TestRunnerPersistKnowledgeAndArtifacts(t *testing.T) {
	reg := NewRegistry(t.TempDir(), t.TempDir())
	r := NewRunner(reg, nil, nil, nil)
	ks := NewKnowledgeService()
	r.SetKnowledgeService(ks)
	am := artifact.NewManager(t.TempDir())
	r.SetArtifactManager(am)

	report := &optimizer.Report{
		Candidates: []*optimizer.EvaluatedCandidate{
			{
				Candidate:  &optimizer.Candidate{ID: "cand-1", Config: map[string]interface{}{"workers": 16}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassParetoOptimal, Metrics: map[string]float64{"cpu_seconds": 1.0}},
			},
			{
				Candidate:  &optimizer.Candidate{ID: "cand-2", Config: map[string]interface{}{"workers": 64}},
				Evaluation: &optimizer.Evaluation{Classification: optimizer.ClassInvalid, Metrics: map[string]float64{}},
			},
		},
	}

	r.persistKnowledgeAndArtifacts("task-1", "go-demo", report)

	if got := len(ks.ListByType(knowledge.TypeValidatedPattern)); got != 1 {
		t.Errorf("应沉淀 1 条 VALIDATED_PATTERN，实际 %d", got)
	}
	if got := len(am.List()); got != 2 {
		t.Errorf("应落盘 2 个 metrics 产物，实际 %d", got)
	}
}

// TestSaveBuildSpecCarriesProgramType 钉住 p1b-design §2.2(2) 的静默回归点。
//
// `programMeta(id)`（只查 builtinPrograms，返回 program_type/source_type）已被删除：
// 它对外置后的领域程序恒返回 ("","")，于是任务落库的 program_type 从 distributed
// 变成空 —— 属于产品数据污染，且**不会红**（没有断言、守卫也看不见）。
//
// 现在类型由调用方从程序声明取值（Registry.ProgramType / SourceType），
// 经 SaveBuildSpec 的 4 个入参落到程序资源行。本用例走的就是 main.go 的调用形状。
func TestSaveBuildSpecCarriesProgramType(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	persister := NewPersister(repo)

	reg := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t), stubProgramDecls()...)
	const id = "stub-domain-program"
	spec := &adapter.BuildSpec{SourceDir: "examples/demo", BuildSystem: "make", BuildCommand: "make"}

	// 与 cmd/rsi-web/main.go 的调用点同形：类型从注册表取，不由 Persister 自己查。
	if err := persister.SaveBuildSpec(id, reg.Name(id), reg.ProgramType(id), reg.SourceType(id), spec); err != nil {
		t.Fatalf("SaveBuildSpec 失败: %v", err)
	}

	prg, err := repo.GetProgram("prg_" + id)
	if err != nil {
		t.Fatalf("读取程序资源行失败: %v", err)
	}
	if prg.ProgramType != "distributed" {
		t.Errorf("program_type 应为 distributed，实际 %q（空值说明类型来源又回到了「只认内置程序」）", prg.ProgramType)
	}
	if prg.SourceType != "docker" {
		t.Errorf("source_type 应为 docker，实际 %q", prg.SourceType)
	}
}

// TestRunnerCreatePersistsDomainProgramType 从**任务创建入口**再钉一次同一件事。
//
// 上面那条只验 SaveBuildSpec 的参数落库；而 §2.2(2) 的原始缺陷在 `Runner.Create` 里
// （programMeta 只认内置程序 ⇒ 领域程序的任务落库 program_type 为空）。
// 这条走 Create（生产入口），断言资源行上的类型是 distributed/docker。
func TestRunnerCreatePersistsDomainProgramType(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	persister := NewPersister(repo)

	reg := NewRegistryWithAdapters(t.TempDir(), "/tmp/go-demo", stubAdapterRegistry(t), stubProgramDecls()...)
	r := NewRunner(reg, nil, persister, nil)

	const id = "stub-domain-program"
	if _, err := r.Create(CreateTaskRequest{
		ProgramID: id,
		Goal:      Goal{Minimize: []string{"cpu_seconds"}, MaxExperiments: 1},
		Rounds:    1,
	}); err != nil {
		t.Fatalf("Create 失败: %v", err)
	}

	prg, err := repo.GetProgram("prg_" + id)
	if err != nil {
		t.Fatalf("读取程序资源行失败: %v", err)
	}
	if prg.ProgramType != "distributed" || prg.SourceType != "docker" {
		t.Fatalf("任务创建时落库的类型应为 distributed/docker，实际 %q/%q"+
			"（空值说明类型来源退回了「只认内置程序」）", prg.ProgramType, prg.SourceType)
	}
}
