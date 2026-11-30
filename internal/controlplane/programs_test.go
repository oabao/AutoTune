package controlplane

import (
	"testing"
)

func TestBuiltinProgramsDeclarative(t *testing.T) {
	ps := builtinPrograms()
	if len(ps) != 6 {
		t.Fatalf("期望 6 个内置程序，实际 %d", len(ps))
	}
	byID := map[string]programDef{}
	for _, p := range ps {
		byID[p.ID] = p
	}
	if got := byID["starrocks"].DomainAdapter; got != "starrocks-adapter" {
		t.Errorf("starrocks DomainAdapter 应为 starrocks-adapter，实际 %s", got)
	}
	if byID["starrocks"].ProgramType != "distributed" || byID["starrocks"].SourceType != "docker" {
		t.Errorf("starrocks programType/sourceType 错误")
	}
	if byID["pulsar"].DomainAdapter != "pulsar-adapter" {
		t.Errorf("pulsar DomainAdapter 错误")
	}
	if byID["go-demo"].DomainAdapter != "" {
		t.Errorf("go-demo 不应有 DomainAdapter")
	}
}

func TestProgramMetaFieldDriven(t *testing.T) {
	cases := map[string][2]string{
		"starrocks": {"distributed", "docker"},
		"pulsar":    {"distributed", "docker"},
		"go-demo":   {"service", "binary"},
		"py-demo":   {"service", "binary"},
		"cpp-demo":  {"service", "binary"},
		"java-demo": {"service", "binary"},
	}
	for id, want := range cases {
		pt, st := programMeta(id)
		if pt != want[0] || st != want[1] {
			t.Errorf("programMeta(%s)=%q,%q 期望 %q,%q", id, pt, st, want[0], want[1])
		}
	}
}

func TestContextDeclarativeConsistency(t *testing.T) {
	workDir := t.TempDir()
	demoBin := "/tmp/go-demo"
	r := NewRegistryWithAdapters(workDir, demoBin, nil)

	ctx := r.Context("go-demo")
	if ctx.ProgramID != "go-demo" || ctx.WorkDir != workDir {
		t.Errorf("go-demo Context 基础字段错误: %+v", ctx)
	}
	if ctx.Configuration["command"] != demoBin || ctx.Configuration["size"] != 1000000 || ctx.Configuration["workers"] != 32 {
		t.Errorf("go-demo Configuration 错误: %v", ctx.Configuration)
	}

	ctx = r.Context("py-demo")
	if ctx.Configuration["size"] != 1000000 || ctx.Configuration["workers"] != 4 {
		t.Errorf("py-demo Configuration 错误: %v", ctx.Configuration)
	}

	for _, id := range []string{"cpp-demo", "java-demo", "starrocks", "pulsar"} {
		ctx = r.Context(id)
		if ctx.Configuration != nil {
			t.Errorf("%s 不应有 Configuration，实际 %v", id, ctx.Configuration)
		}
		if ctx.WorkDir != workDir {
			t.Errorf("%s WorkDir 应为 %s，实际 %s", id, workDir, ctx.WorkDir)
		}
	}
}
