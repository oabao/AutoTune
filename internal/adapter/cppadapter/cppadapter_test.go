package cppadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, _ := os.Getwd()
	for i := 0; i < 6; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		dir = filepath.Dir(dir)
	}
	t.Fatal("未找到项目根")
	return ""
}

func TestBuildAndRunTests(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	a := New()
	if res, err := a.Build(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("g++ 编译应通过: %v %v", res, err)
	}
	if res, err := a.RunTests(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("正确性校验应通过: %v %v", res, err)
	}
}

func TestApplyPatch_ClosedFormThenRestore(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	path, _ := sourcePath(ctx)
	orig, _ := os.ReadFile(path)
	defer func() { _ = os.WriteFile(path, orig, 0o644) }() // 测试后恢复

	a := New()
	// 替换 sum 为闭式解，应通过正确性校验。
	if _, err := a.ApplyPatch(ctx, map[string]interface{}{
		"function": "sum",
		"code":     "static long sum(int n) {\n    return (long)n * (n - 1) / 2;\n}",
	}); err != nil {
		t.Fatalf("ApplyPatch 失败: %v", err)
	}
	if res, err := a.RunTests(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("替换后正确性校验应通过: %v %v", res, err)
	}
}

func TestLocateHotspots(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	a := New()
	res, err := a.LocateHotspots(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("LocateHotspots 失败: %v %v", res, err)
	}
	hs, _ := res.Data["hotspots"].([]string)
	if len(hs) == 0 {
		t.Fatalf("热点不应为空")
	}
}

func TestParseSample(t *testing.T) {
	out := `Call graph:
    2327 Thread_101518407
      2327 start
        2327 main
          2327 sum(int)

Sort by top of stack, same collapsed (when >= 5):
        sum(int)  (in cpp-demo-bin)        2327

Binary Images:
`
	got := parseSample(out)
	if len(got) == 0 || got[0] != "sum" {
		t.Fatalf("parseSample = %v, 应含 sum", got)
	}
}

func TestCollectProfile_SampleDriven(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	a := New()
	res, err := a.CollectProfile(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("CollectProfile 失败: %v %v", res, err)
	}
	hs, _ := res.Data["hotspots"].([]string)
	if len(hs) == 0 {
		t.Fatalf("热点不应为空")
	}
}

func TestBuild_UsesBuildSpecCommand(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t), Build: &adapter.BuildSpec{BuildCommand: "echo custom-build-ok"}}
	a := New()
	res, err := a.Build(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("契约构建命令应被使用: %v %v", res, err)
	}
}

func TestRunTests_ValidationCommandGate(t *testing.T) {
	// 验证命令失败应被拦截（门禁），证明契约真实执行而非摆设。
	ctx := &adapter.Context{WorkDir: repoRoot(t), Build: &adapter.BuildSpec{ValidationCmd: "exit 1"}}
	a := New()
	res, _ := a.RunTests(ctx)
	if res.Status == adapter.StatusSuccess {
		t.Fatalf("验证命令 exit 1 应导致失败（门禁拦截）")
	}
	// 验证命令成功应通过。
	ctx.Build.ValidationCmd = "true"
	res, err := a.RunTests(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("验证命令 true 应通过: %v %v", res, err)
	}
}

func TestBuild_StructuredResult(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	a := New()
	res, err := a.Build(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Build 失败: %v %v", res, err)
	}
	br, ok := res.Data["build"].(adapter.BuildResult)
	if !ok {
		t.Fatalf("Build 应返回结构化 build 结果")
	}
	if br.Status != adapter.StatusSuccess || len(br.Artifacts) == 0 {
		t.Fatalf("build 结果应含制品，got %+v", br)
	}
	if br.Artifacts[0].Hash == "" || br.Artifacts[0].Size <= 0 {
		t.Fatalf("制品应有哈希与大小，got %+v", br.Artifacts[0])
	}
}

func TestBuild_StaticCheckRecorded(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t), Build: &adapter.BuildSpec{StaticCheckCmd: "echo static-check-warning"}}
	a := New()
	res, err := a.Build(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("Build 失败: %v %v", res, err)
	}
	br, _ := res.Data["build"].(adapter.BuildResult)
	if !strings.Contains(br.StaticCheck, "static-check-warning") {
		t.Fatalf("静态检查输出应被记录，got %q", br.StaticCheck)
	}
}
