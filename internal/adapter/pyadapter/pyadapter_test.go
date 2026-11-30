package pyadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestParseCProfile(t *testing.T) {
	out := `         1000004 function calls in 0.123 seconds
   Ordered by: internal time
   ncalls  tottime  percall  cumtime  percall filename:lineno(function)
        1    0.100    0.100    0.100    0.100 sum.py:16(parallel_sum)
        1    0.020    0.020    0.123    0.123 sum.py:40(main)
        1    0.010    0.010    0.010    0.010 argparse.py:120(add_argument)
  1000000    0.003    0.000    0.003    0.000 {built-in method builtins.sum}
`
	got := parseCProfile(out, "sum.py")
	want := []string{"parallel_sum", "main"}
	if len(got) != len(want) {
		t.Fatalf("parseCProfile = %v, want %v", got, want)
	}
	if got[0] != "parallel_sum" || got[1] != "main" {
		t.Fatalf("parseCProfile = %v", got)
	}
}

func TestBuildAndRunTests(t *testing.T) {
	workDir := repoRoot(t)
	ctx := &adapter.Context{WorkDir: workDir}
	a := New()
	if res, err := a.Build(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("语法检查应通过: %v %v", res, err)
	}
	if res, err := a.RunTests(ctx); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("正确性校验应通过: %v %v", res, err)
	}
}

// repoRoot 从当前测试文件定位项目根（examples/py-demo 的上一级）。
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

func TestLocateHotspots_ProfileDriven(t *testing.T) {
	ctx := &adapter.Context{WorkDir: repoRoot(t)}
	a := New()
	res, err := a.LocateHotspots(ctx)
	if err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("LocateHotspots 失败: %v %v", res, err)
	}
	hs, _ := res.Data["hotspots"].([]string)
	if len(hs) == 0 {
		t.Fatalf("热点应为空")
	}
	if !strings.Contains(strings.Join(hs, ","), "parallel_sum") {
		t.Fatalf("热点应包含 parallel_sum，got %v", hs)
	}
}
