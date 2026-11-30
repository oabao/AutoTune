package javaadapter

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"rsi-platform/internal/adapter"
)

// requireJDK 无 JDK 时跳过编译/运行类测试（函数替换逻辑在 sourceutil 层已测）。
func requireJDK(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("java"); err != nil {
		t.Skip("未安装 JDK，跳过 Java 编译/运行测试")
	}
	if out, err := exec.Command("java", "-version").CombinedOutput(); err != nil || string(out) == "" {
		t.Skip("Java Runtime 不可用，跳过编译/运行测试")
	}
}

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
	requireJDK(t)
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	a := New()
	if res, err := a.Build(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("javac 编译应通过: %v %v", res, err)
	}
	if res, err := a.RunTests(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("正确性校验应通过: %v %v", res, err)
	}
}

func TestApplyPatch_ClosedFormThenRestore(t *testing.T) {
	requireJDK(t)
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	path, _ := sourcePath(ctx)
	orig, _ := os.ReadFile(path)
	defer func() { _ = os.WriteFile(path, orig, 0o644) }() // 测试后恢复

	a := New()
	if _, err := a.ApplyPatch(ctx, map[string]interface{}{
		"function": "sum",
		"code":     "static long sum(int n) {\n        return (long) n * (n - 1) / 2;\n    }",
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

func TestParseJFRMethods(t *testing.T) {
	out := `jdk.ExecutionSample {
  startTime = ...
  sampledThread = ...
  stackTrace = [
    Main.sum line: 4
    Main.main line: 14
  ]
}
jdk.ExecutionSample {
  stackTrace = [
    Main.sum line: 4
  ]
}
`
	got := parseJFRMethods(out)
	if len(got) == 0 || got[0] != "sum" {
		t.Fatalf("parseJFRMethods = %v, 应含 sum 且排序第一", got)
	}
}

func TestCollectProfile_JFRDriven(t *testing.T) {
	requireJDK(t)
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
