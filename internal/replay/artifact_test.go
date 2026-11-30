package replay

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/optimizer"
)

func TestCloneConfigDeepCopy(t *testing.T) {
	src := map[string]interface{}{
		"int":    32,
		"float":  1.5,
		"bool":   true,
		"str":    "hello",
		"nested": map[string]interface{}{"k": []interface{}{1, 2}},
	}
	clone := CloneConfig(src)

	clone["int"] = 99
	clone["nested"].(map[string]interface{})["k"].([]interface{})[0] = 99

	if src["int"] != 32 {
		t.Errorf("深拷贝后修改 clone 不应影响 src，src int = %v", src["int"])
	}
	nested := src["nested"].(map[string]interface{})["k"].([]interface{})
	if nested[0] != 1 {
		t.Errorf("深拷贝后修改 clone 不应影响 src 嵌套切片，src[0] = %v", nested[0])
	}
	if !reflect.DeepEqual(CloneConfig(src), src) {
		t.Errorf("CloneConfig 应保持值相等")
	}
}

func TestCloneBuildSpecDeepCopy(t *testing.T) {
	spec := &adapter.BuildSpec{
		SourceDir:    "src",
		BuildSystem:  "cmake",
		BuildCommand: "cmake --build build",
		Checks: []adapter.CorrectnessCheck{
			{Type: "unit", Name: "ut", Command: "make test", Mandatory: true},
		},
	}
	clone := CloneBuildSpec(spec)
	if clone == nil || clone.SourceDir != "src" {
		t.Fatalf("CloneBuildSpec 字段丢失: %+v", clone)
	}
	clone.Checks[0].Name = "mutated"
	if spec.Checks[0].Name != "ut" {
		t.Errorf("CloneBuildSpec 修改 clone 不应影响 src")
	}
	if CloneBuildSpec(nil) != nil {
		t.Errorf("CloneBuildSpec(nil) 应返回 nil")
	}
}

func TestDeriveReplaySeedDeterministic(t *testing.T) {
	a := DeriveReplaySeed("task-42")
	b := DeriveReplaySeed("task-42")
	if a != b {
		t.Errorf("同 TaskID 应派生相同 seed，%d != %d", a, b)
	}
	if a == DeriveReplaySeed("task-43") {
		t.Errorf("不同 TaskID 应派生不同 seed")
	}
	if a == 0 {
		t.Errorf("seed 不应为 0")
	}
}

func TestReplayArtifactPayloadRoundTrip(t *testing.T) {
	art := &ReplayArtifact{
		TaskID:         "task-1",
		ProgramID:      "go-demo",
		AdapterID:      "go-adapter",
		AdapterVersion: "1.0.0",
		SourceType:     "binary",
		Rounds:         3,
		ConfigSnapshot: ConfigSnapshot{
			ProgramVersion: "v1",
			WorkDir:        "/tmp/work",
			Environment:    map[string]string{"A": "B"},
			Configuration:  map[string]interface{}{"workers": 32},
		},
		BuildSpec: &adapter.BuildSpec{BuildSystem: "go"},
		Workload:  benchmark.Workload{ID: "wl-1", WarmupSeconds: 1},
		Goal:      &optimizer.Goal{ID: "g1", Minimize: []string{"cpu_seconds"}, MaxExperiments: 3},
		Baseline:  map[string]float64{"cpu_seconds": 1.0},
		StrategyContext: StrategyContext{
			ReplaySeed:       DeriveReplaySeed("task-1"),
			ActiveStrategies: map[string]int{"search_algorithm": 1},
		},
		File:       "/tmp/art",
		SHA256:     "deadbeef",
		CapturedAt: time.Now(),
	}

	payload, err := art.Payload()
	if err != nil {
		t.Fatalf("Payload 失败: %v", err)
	}

	var m map[string]interface{}
	if err := json.Unmarshal(payload, &m); err != nil {
		t.Fatalf("Payload 反序列化失败: %v", err)
	}
	if _, ok := m["file"]; ok {
		t.Errorf("Payload 不应包含 file")
	}
	if _, ok := m["sha256"]; ok {
		t.Errorf("Payload 不应包含 sha256")
	}
	if _, ok := m["captured_at"]; ok {
		t.Errorf("Payload 不应包含 captured_at")
	}

	// 规范化：同内容两次 Payload 字节一致（map 键已排序）。
	p2, _ := art.Payload()
	if !reflect.DeepEqual(payload, p2) {
		t.Errorf("Payload 应确定性输出")
	}

	if ComputeSHA256(payload) == "" {
		t.Errorf("ComputeSHA256 不应为空")
	}
}
