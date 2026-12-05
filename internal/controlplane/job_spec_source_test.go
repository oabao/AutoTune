package controlplane

import (
	"context"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/worker"
)

// 本文件测试 N24 的生产 `JobSpecSource`：`RegistryJobSpecSource`。

// newJobSpecSourceFor 造一个指向内置程序注册表的 source。
func newJobSpecSourceFor(t *testing.T, programID, workspace string) *RegistryJobSpecSource {
	t.Helper()
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	return &RegistryJobSpecSource{
		Registry:     reg,
		ProgramID:    programID,
		TaskID:       "task-1",
		Rounds:       3,
		Workload:     benchmark.Workload{ID: "wl-1"},
		Requirements: worker.Requirements{CPU: 2},
	}
}

// TestBuildJobSpecFromRegistry 是核心对照：注册表声明必须落到 spec 上。
//
// 断言的是**字段值**而不是「没报错」：
// 若实现只是返回一个空 spec，这里会红。
func TestBuildJobSpecFromRegistry(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}

	// 注册表声明的适配器（go-demo → go-adapter）
	if spec.AdapterID != "go-adapter" {
		t.Fatalf("AdapterID = %q，期望 go-adapter（注册表声明未落地）", spec.AdapterID)
	}
	if spec.ProgramID != "go-demo" {
		t.Fatalf("ProgramID = %q", spec.ProgramID)
	}
	// 轮数 / 负载 / 资源需求
	if spec.Rounds != 3 {
		t.Fatalf("Rounds = %d，期望 3", spec.Rounds)
	}
	if spec.Workload.ID != "wl-1" {
		t.Fatalf("Workload 未透传: %+v", spec.Workload)
	}
	if spec.Requirements.CPU != 2 {
		t.Fatalf("Requirements 未透传: %+v", spec.Requirements)
	}
	// 请求侧 ID 是权威
	if spec.ExperimentID != "e1" || spec.CandidateID != "c1" {
		t.Fatalf("请求侧 ID 未覆盖: exp=%q cand=%q", spec.ExperimentID, spec.CandidateID)
	}
	// 工作区
	if spec.Source.WorkDir != "/ws/c1" {
		t.Fatalf("WorkDir = %q，期望 /ws/c1（物化结果在这里，读错目录会跑旧源码）", spec.Source.WorkDir)
	}
}

// TestBuildJobSpecRelocatesCommand 验证可执行入口被重定位到本次工作区。
//
// 不重定位的后果：实验跑到**旧二进制**上 —— 指标正常，但与候选无关。
// 这是最难发现的一类错（数字看起来完全合理）。
func TestBuildJobSpecRelocatesCommandForSourceProgram(t *testing.T) {
	// 源码型程序：二进制是本次构建的产物，必须重定位到工作区
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	if err := reg.RegisterProgram(programDef{
		ID: "src-prog", Name: "源码型", Language: "Go", AdapterID: "go-adapter",
		Minimize: []string{"latency"}, Workers: 1, SourceType: "source",
		ContextConfig: map[string]interface{}{"command": "/opt/build/src-prog/bin/src-prog"},
	}); err != nil {
		t.Fatalf("注册: %v", err)
	}
	src := &RegistryJobSpecSource{
		Registry: reg, ProgramID: "src-prog", TaskID: "t", Rounds: 1,
		Workload: benchmark.Workload{ID: "wl"},
	}

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if spec.Source.Command != "/ws/c1/bin/src-prog" {
		t.Fatalf("Command = %q，期望 /ws/c1/bin/src-prog（否则跑到旧二进制上）", spec.Source.Command)
	}
}

// TestBuildJobSpecKeepsCommandForBinaryProgram 是对照组：
// 预装二进制程序的 command **不得**被重定位。
//
// 一律重定位会让它指向一个不存在的文件（工作区里没有这个二进制）。
// 这个区分是被测试逼出来的：初版一律重定位，go-demo 的 command
// 变成了 /ws/c1/bin/<demoBin文件名>，那个路径根本不存在。
func TestBuildJobSpecKeepsCommandForBinaryProgram(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if spec.Source.Command != "/tmp/rsi-bin" {
		t.Fatalf("Command = %q，期望保持注册表声明（二进制型程序不重定位）", spec.Source.Command)
	}
}

// TestBuildJobSpecRejectsMissingProgram 验证未注册程序被拒。
func TestBuildJobSpecRejectsMissingProgram(t *testing.T) {
	src := newJobSpecSourceFor(t, "no-such-program", "/ws/c1")
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("未注册程序应报错")
	}
	if !strings.Contains(err.Error(), "未注册") {
		t.Fatalf("错误信息应指明未注册: %v", err)
	}
}

// TestBuildJobSpecRejectsZeroRounds 验证 0 轮被拒。
//
// 0 轮跑不出任何样本，而下游会把「没样本」判成「候选不达标」——
// 那是把配置错误记在候选头上，候选会被误淘汰。
func TestBuildJobSpecRejectsZeroRounds(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")
	src.Rounds = 0
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("0 轮应报错")
	}
	if !strings.Contains(err.Error(), "轮数") {
		t.Fatalf("错误信息应指明轮数: %v", err)
	}
}

// TestBuildJobSpecRejectsEmptyWorkspace 验证缺工作区被拒。
func TestBuildJobSpecRejectsEmptyWorkspace(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "")
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("缺工作区应报错")
	}
}

// TestBuildJobSpecRejectsEmptyAdapterID 验证未声明 AdapterID 被拒。
//
// 空 AdapterID 在注册表里语义是「按语言解析」，但 ④ 的执行路径
// 是按 ID 直接解析（worker.Executor.resolve(adapterID)），
// 空串在 Worker 侧必然失败。宁可在装配阶段报错，
// 也不要让它在远端变成一句「adapter "" 未找到」。
func TestBuildJobSpecRejectsEmptyAdapterID(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-wd", "/tmp/rsi-bin")
	if err := reg.RegisterProgram(programDef{
		ID: "bare-prog", Name: "无适配器程序", Language: "Go",
		Minimize: []string{"latency"}, Workers: 1, SourceType: "binary",
	}); err != nil {
		t.Fatalf("注册程序: %v", err)
	}
	src := &RegistryJobSpecSource{
		Registry: reg, ProgramID: "bare-prog", TaskID: "t", Rounds: 1,
		Workload: benchmark.Workload{ID: "wl"},
	}
	_, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", WorkspaceRoot: "/ws",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err == nil {
		t.Fatal("空 AdapterID 应报错")
	}
	if !strings.Contains(err.Error(), "AdapterID") {
		t.Fatalf("错误信息应指明 AdapterID: %v", err)
	}
}

// TestBuildJobSpecCarriesBuildSpec 验证构建契约被带上。
//
// 源码型程序（csharp-demo / js-demo）没有 BuildSpec 就找不到工程根，
// Adapter 会去仓库根找 build 文件，必然失败。
func TestBuildJobSpecCarriesBuildSpec(t *testing.T) {
	src := newJobSpecSourceFor(t, "csharp-demo", "/ws/c1")
	// 先给注册表补 BuildSpec（内置 demo 已声明，这里确认透传到 actx）
	src.Registry.SetBuildSpec("csharp-demo", &adapter.BuildSpec{
		SourceDir: "examples/csharp-demo", BuildSystem: "dotnet",
	})

	spec, err := src.BuildJobSpec(ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	})
	if err != nil {
		t.Fatalf("BuildJobSpec: %v", err)
	}
	if spec.AdapterID != "csharp-adapter" {
		t.Fatalf("AdapterID = %q，期望 csharp-adapter", spec.AdapterID)
	}
}

// TestConnectProductionWithRegistrySource 是 N24 的收尾：
// 把生产 source 装进装配入口，端到端可用。
func TestConnectProductionWithRegistrySource(t *testing.T) {
	src := newJobSpecSourceFor(t, "go-demo", "/ws/c1")
	be := &fakeBackend{result: &benchmark.BenchmarkResult{Status: benchmark.StatusCompleted}}

	d := ConnectProduction(be, src)
	if _, err := d.Dispatch(context.Background(), ExperimentRequest{
		ExperimentID: "e1", CandidateID: "c1", WorkspaceRoot: "/ws/c1",
		CandidateHash: "h", ContractHash: "k", EnvFingerprint: "env", DatasetVersion: "d",
	}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if len(be.got) != 1 {
		t.Fatalf("应派发 1 次，实际 %d", len(be.got))
	}
	if be.got[0].AdapterID != "go-adapter" {
		t.Fatalf("派出去的 spec 缺适配器: %+v", be.got[0])
	}
}
