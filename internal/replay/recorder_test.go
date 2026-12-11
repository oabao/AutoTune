package replay

import (
	"encoding/json"
	"reflect"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/artifact"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

func TestRecorderCaptureSixElements(t *testing.T) {
	am := artifact.NewManager(t.TempDir())
	r := NewRecorder(am)

	content := "package main\nfunc main() {}\n"
	srcSnapshot := &SourceSnapshot{File: "examples/go-demo/main.go", Content: content, SHA256: ComputeSHA256([]byte(content))}

	cfg := map[string]interface{}{
		"command": "/tmp/go-demo",
		"workers": 32,
		"nested":  map[string]interface{}{"k": []interface{}{1, 2}},
	}
	goal := &optimizer.Goal{ID: "g1", Minimize: []string{"cpu_seconds"}, MaxExperiments: 3}
	wl := benchmark.Workload{ID: "wl-1", DurationSeconds: 5, WarmupSeconds: 1, Concurrency: 2, RequestRate: 100}

	spec := CaptureSpec{
		TaskID:         "task-1",
		ProgramID:      "go-demo",
		AdapterID:      "go-adapter",
		AdapterVersion: "1.0.0",
		SourceType:     "binary",
		Rounds:         3,
		SourceSnapshot: srcSnapshot,
		ConfigSnapshot: ConfigSnapshot{
			ProgramVersion: "v1",
			WorkDir:        "/tmp/work",
			Environment:    map[string]string{"A": "B"},
			Configuration:  cfg,
		},
		BuildSpec:        &adapter.BuildSpec{BuildSystem: "go"},
		Workload:         wl,
		Goal:             goal,
		Baseline:         map[string]float64{"cpu_seconds": 1.0},
		ActiveStrategies: map[string]int{"search_algorithm": 1},
	}

	art, err := r.Capture(spec)
	if err != nil {
		t.Fatalf("Capture 失败: %v", err)
	}

	// 六要素齐全。
	if art.SourceSnapshot == nil || art.SourceSnapshot.SHA256 != srcSnapshot.SHA256 {
		t.Errorf("SourceSnapshot 缺失或不一致")
	}
	if !reflect.DeepEqual(art.Workload, wl) {
		t.Errorf("Workload 不一致: %+v vs %+v", art.Workload, wl)
	}
	if !reflect.DeepEqual(art.ConfigSnapshot.Configuration, cfg) {
		t.Errorf("Configuration 不一致")
	}
	if art.Goal == nil || !reflect.DeepEqual(art.Goal.Minimize, goal.Minimize) {
		t.Errorf("Goal 不一致")
	}
	if art.Baseline["cpu_seconds"] != 1.0 {
		t.Errorf("Baseline 不一致")
	}
	if art.StrategyContext.ActiveStrategies["search_algorithm"] != 1 {
		t.Errorf("ActiveStrategies 不一致")
	}
	if art.StrategyContext.ReplaySeed != DeriveReplaySeed("task-1") {
		t.Errorf("ReplaySeed 应由 TaskID 派生")
	}

	// sha256 与 artifact.Manager 存的一致。
	if art.File == "" || art.SHA256 == "" {
		t.Fatalf("工件应已落盘")
	}
	saved, err := am.Get(artifactIDOf(art, am))
	if err != nil {
		t.Fatalf("读取落盘工件失败: %v", err)
	}
	if saved.Hash != art.SHA256 {
		t.Errorf("art.SHA256 与 artifact.Manager.Hash 不一致")
	}
	if art.SHA256 != ComputeSHA256(mustPayload(t, art)) {
		t.Errorf("art.SHA256 与 Payload 字节哈希不一致")
	}

	// Get / List 索引。
	got, ok := r.Get("task-1")
	if !ok || got != art {
		t.Errorf("Get 应返回同一工件")
	}
	if list := r.List(); len(list) != 1 || list[0].TaskID != "task-1" {
		t.Errorf("List 应稳定返回 1 个工件")
	}
}

func TestRecorderCaptureDeepCopyIsolation(t *testing.T) {
	r := NewRecorder(nil) // 仅内存态

	cfg := map[string]interface{}{"workers": 32}
	goal := &optimizer.Goal{ID: "g", Minimize: []string{"cpu_seconds"}, MaxExperiments: 2}

	art, err := r.Capture(CaptureSpec{
		TaskID:         "task-iso",
		ProgramID:      "go-demo",
		AdapterID:      "go-adapter",
		SourceType:     "binary",
		Rounds:         3,
		ConfigSnapshot: ConfigSnapshot{Configuration: cfg},
		Workload:       benchmark.Workload{ID: "wl"},
		Goal:           goal,
		Baseline:       map[string]float64{"cpu_seconds": 2.0},
	})
	if err != nil {
		t.Fatalf("Capture 失败: %v", err)
	}

	// 修改工件不应影响输入 spec 的原始对象。
	art.ConfigSnapshot.Configuration["workers"] = 99
	art.Goal.Minimize[0] = "memory_bytes"
	art.Baseline["cpu_seconds"] = 0

	if cfg["workers"] != 32 {
		t.Errorf("工件配置修改泄漏回输入 cfg")
	}
	if goal.Minimize[0] != "cpu_seconds" {
		t.Errorf("工件 Goal 修改泄漏回输入 goal")
	}

	// 仅内存态也应生成 sha256。
	if art.SHA256 == "" || art.File != "" {
		t.Errorf("仅内存态应有 SHA256 且无落盘 URI")
	}
}

func TestRecorderListBySourceType(t *testing.T) {
	r := NewRecorder(nil)
	mustCaptureOK(t, r, "task-bin", "binary")
	mustCaptureOK(t, r, "task-docker", "docker")

	binaries := r.ListBySourceType("binary")
	if len(binaries) != 1 || binaries[0].TaskID != "task-bin" {
		t.Fatalf("应只返回 binary 工件，实际 %+v", binaries)
	}
	dockers := r.ListBySourceType("docker")
	if len(dockers) != 1 || dockers[0].TaskID != "task-docker" {
		t.Fatalf("应只返回 docker 工件，实际 %+v", dockers)
	}
	if got := r.ListBySourceType("source"); len(got) != 0 {
		t.Fatalf("source 应无工件，实际 %+v", got)
	}
}

func mustCaptureOK(t *testing.T, r *Recorder, taskID, sourceType string) {
	t.Helper()
	if _, err := r.Capture(CaptureSpec{
		TaskID:         taskID,
		ProgramID:      "go-demo",
		AdapterID:      "go-adapter",
		SourceType:     sourceType,
		Rounds:         3,
		ConfigSnapshot: ConfigSnapshot{Configuration: map[string]interface{}{"workers": 1}},
		Workload:       benchmark.Workload{ID: "wl-1"},
		Goal:           &optimizer.Goal{ID: "g", Minimize: []string{"cost"}, MaxExperiments: 3},
	}); err != nil {
		t.Fatalf("Capture 失败: %v", err)
	}
}

func artifactIDOf(art *ReplayArtifact, am *artifact.Manager) string {
	for _, a := range am.List() {
		if a.StorageURI == art.File {
			return a.ID
		}
	}
	return ""
}

func mustPayload(t *testing.T, art *ReplayArtifact) []byte {
	t.Helper()
	b, err := art.Payload()
	if err != nil {
		t.Fatalf("Payload 失败: %v", err)
	}
	return b
}

func TestCapturePreservesReviewedVerification(t *testing.T) {
	goal := &optimizer.Goal{Minimize: []string{"size"}, MaxExperiments: 1}
	id, err := goal.EvaluatorConfigID()
	if err != nil {
		t.Fatal(err)
	}
	task, err := adapter.FreezeVerification(adapter.ConservativeDefaultContract(), id, nil, &adapter.BuildSpec{TestCommand: "original"})
	if err != nil {
		t.Fatal(err)
	}
	r := NewRecorder(artifact.NewManager(t.TempDir()))
	spec := CaptureSpec{TaskID: "frozen", Goal: goal, Verification: &task}
	art, err := r.Capture(spec)
	if err != nil {
		t.Fatal(err)
	}
	task.Verification.Build.TestCommand = "different"
	if _, err := r.Capture(spec); err == nil {
		t.Fatal("recorder accepted a changed snapshot")
	}
	data, err := art.Payload()
	if err != nil {
		t.Fatal(err)
	}
	var restored ReplayArtifact
	if err := json.Unmarshal(data, &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Verification == nil || restored.Verification.VerificationHash != task.VerificationHash {
		t.Fatal("artifact lost the task reference")
	}
	if err := restored.Verification.CheckVerification(); err != nil || restored.Verification.Verification.Build.TestCommand != "original" {
		t.Fatalf("captured check changed: %v", err)
	}
}
