package replay

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
)

func TestReplayExecutorGridDeterministic(t *testing.T) {
	art := newTestArtifact("task-det")
	scope := newTestScope("grid")
	ex := NewReplayExecutor(ExecutorOpts{})

	r1, err := ex.Execute(art, scope, &fakeAdapter{})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	if r1.Error != "" {
		t.Fatalf("回放基础设施失败: %s", r1.Error)
	}
	if !r1.Improved || r1.Improvement <= 0 {
		t.Fatalf("grid 搜索应产生改善，实际 %+v", r1)
	}
	if r1.ExperimentsUsed != 2 {
		t.Errorf("ExperimentsUsed 应为 2（首个改善候选序号），实际 %d", r1.ExperimentsUsed)
	}
	if r1.StrategyID != "search_algorithm" || r1.StrategyVersion != 1 {
		t.Errorf("Strategy 标识错误: %+v", r1)
	}

	r2, err := ex.Execute(art, scope, &fakeAdapter{})
	if err != nil {
		t.Fatalf("第二次 Execute 返回错误: %v", err)
	}
	if !reflect.DeepEqual(r1, r2) {
		t.Errorf("同工件同候选同 seed 两次回放结果应完全一致:\n%+v\nvs\n%+v", r1, r2)
	}
}

func TestReplayExecutorRandomDeterministic(t *testing.T) {
	art := newTestArtifact("task-rand")
	scope := newTestScope("random")
	ex := NewReplayExecutor(ExecutorOpts{})

	r1, err := ex.Execute(art, scope, &fakeAdapter{})
	if err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}
	r2, err := ex.Execute(art, scope, &fakeAdapter{})
	if err != nil {
		t.Fatalf("第二次 Execute 返回错误: %v", err)
	}
	if r1.Error != "" || r2.Error != "" {
		t.Fatalf("随机回放不应基础设施失败: %+v / %+v", r1, r2)
	}
	if !reflect.DeepEqual(r1, r2) {
		t.Errorf("随机搜索固定 seed 两次回放应一致:\n%+v\nvs\n%+v", r1, r2)
	}
}

func TestReplayExecutorConfigIsolation(t *testing.T) {
	onlineCfg := map[string]interface{}{"workers": 1, "extra": "keep"}
	art := newTestArtifact("task-iso")
	art.ConfigSnapshot.Configuration = CloneConfig(onlineCfg)
	onlineCtx := &adapter.Context{ProgramID: "test", Configuration: onlineCfg}

	ex := NewReplayExecutor(ExecutorOpts{})
	if _, err := ex.Execute(art, newTestScope("grid"), &fakeAdapter{}); err != nil {
		t.Fatalf("Execute 返回错误: %v", err)
	}

	// 在线 Context 与工件快照均不得被回放污染（引擎 ApplyConfiguration 只作用于重建后的副本）。
	if onlineCtx.Configuration["workers"] != 1 || onlineCtx.Configuration["extra"] != "keep" {
		t.Errorf("在线 Context 配置被污染: %+v", onlineCtx.Configuration)
	}
	if art.ConfigSnapshot.Configuration["workers"] != 1 || art.ConfigSnapshot.Configuration["extra"] != "keep" {
		t.Errorf("工件配置快照被污染: %+v", art.ConfigSnapshot.Configuration)
	}
}

func TestRebuildContextSourceMaterialize(t *testing.T) {
	content := "package main\n\nfunc main() {}\n"
	art := &ReplayArtifact{
		TaskID:     "task-src",
		ProgramID:  "go-demo",
		SourceType: "source",
		SourceSnapshot: &SourceSnapshot{
			File:    "examples/go-demo/main.go",
			Content: content,
			SHA256:  ComputeSHA256([]byte(content)),
		},
		ConfigSnapshot: ConfigSnapshot{
			WorkDir:       "/original/workdir",
			Configuration: map[string]interface{}{"workers": 4},
		},
		Workload: benchmark.Workload{ID: "wl-1"},
		Goal:     nil,
	}

	ctx, cleanup, err := RebuildContext(art)
	if err != nil {
		t.Fatalf("RebuildContext 失败: %v", err)
	}
	if ctx.WorkDir == "/original/workdir" || ctx.WorkDir == "" {
		t.Fatalf("source 型应物化到独立 worktree，实际 %q", ctx.WorkDir)
	}
	// 独立 worktree 应包含源码与 go.mod。
	if b, err := os.ReadFile(filepath.Join(ctx.WorkDir, "examples/go-demo/main.go")); err != nil || string(b) != content {
		t.Errorf("物化源码不一致: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ctx.WorkDir, "go.mod")); err != nil {
		t.Errorf("应生成 go.mod: %v", err)
	}
	// 配置应深拷贝。
	if ctx.Configuration["workers"] != 4 {
		t.Errorf("配置不一致: %+v", ctx.Configuration)
	}
	cleanup()
	if _, err := os.Stat(ctx.WorkDir); !os.IsNotExist(err) {
		t.Errorf("cleanup 应删除临时 worktree")
	}
}
