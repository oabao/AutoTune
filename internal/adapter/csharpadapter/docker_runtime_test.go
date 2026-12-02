package csharpadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T02 的容器执行契约（D1/D2/D3/D4），与 rustadapter/docker_runtime_test.go 同构：
//   - D1：docker 环境下 program / 入口 dll 必须改写成相对 workDir 的表达；
//   - D2：宿主 dotnet 门禁在 docker/remote 下不再否决构建与运行；
//   - D3：serve（Start）在 docker 下显式拒绝，绝不静默在宿主执行；
//   - D4：docker 分支必须注入 DOTNET_* 运行时调优变量。
//
// 手法：RSI_DOCKER_BIN 指向假 docker 脚本（记录 argv + 输出目标程序 JSON），
// 执行全链路都是真实代码，只有 docker CLI 被替换。

// dockerEnvOf 返回 docker 运行时环境（假 docker 不校验镜像）。
func dockerEnvOf() *adapter.Environment {
	return &adapter.Environment{Kind: adapter.EnvDocker, Image: "mcr.microsoft.com/dotnet/runtime:8.0"}
}

// installFakeDocker 安装假 docker 脚本并返回参数日志路径。
func installFakeDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	body := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > \"$RSI_FAKE_DOCKER_LOG\"\n" +
		"printf '%s\\n' '{\"status\":\"ok\",\"throughput\":88.5,\"latency_ms\":2.5," +
		"\"cpu_seconds\":0.5,\"memory_bytes\":4096,\"checksum\":\"fake-docker\",\"correctness\":true}'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("写入假 docker 脚本失败: %v", err)
	}
	logPath := filepath.Join(dir, "docker-args.log")
	t.Setenv("RSI_DOCKER_BIN", script)
	t.Setenv("RSI_FAKE_DOCKER_LOG", logPath)
	return logPath
}

// readFileOrFail 读取文件内容（失败即 t.Fatalf）。
func readFileOrFail(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("读取 %s 失败: %v", path, err)
	}
	return string(data)
}

// newPublishedProject 铺一个 C# 项目并在默认发布目录预置 apphost 与 dll 产物。
//
// 只预置文件、不做真实 publish：本用例校验「命令怎么拼」，不是 dotnet 本身。
func newPublishedProject(t *testing.T) (dir, appHost, dll string) {
	t.Helper()
	dir = newTestProject(t)
	outDir := filepath.Join(dir, "bin", "rsi-publish")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("创建发布目录失败: %v", err)
	}
	appHost = filepath.Join(outDir, "Demo")
	if err := os.WriteFile(appHost, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写入 apphost 失败: %v", err)
	}
	dll = filepath.Join(outDir, "Demo.dll")
	if err := os.WriteFile(dll, []byte("MZ"), 0o644); err != nil {
		t.Fatalf("写入 dll 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "Demo.runtimeconfig.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("写入 runtimeconfig 失败: %v", err)
	}
	return dir, appHost, dll
}

// TestResolveRunPlan_LocalKeepsAbsoluteProgram 是本机零回归用例。
func TestResolveRunPlan_LocalKeepsAbsoluteProgram(t *testing.T) {
	dir, appHost, _ := newPublishedProject(t)
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeyCommand: appHost},
	}
	plan, err := New().resolveRunPlan(ctx, "once")
	if err != nil {
		t.Fatalf("resolveRunPlan 返回错误: %v", err)
	}
	if plan.program != appHost {
		t.Fatalf("本机模式 program 必须保持宿主绝对路径 %q，实际 %q", appHost, plan.program)
	}
	if len(plan.env) == 0 {
		t.Errorf("本机模式 plan.env 不应为空")
	}
}

// TestResolveRunPlan_DockerUsesRelativeProgram 覆盖 D1：apphost 入口改写成相对路径。
func TestResolveRunPlan_DockerUsesRelativeProgram(t *testing.T) {
	dir, appHost, _ := newPublishedProject(t)
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeyCommand: appHost},
		Environments:  &adapter.ProgramEnvironments{Runtime: dockerEnvOf()},
	}
	plan, err := New().resolveRunPlan(ctx, "once")
	if err != nil {
		t.Fatalf("resolveRunPlan 返回错误: %v", err)
	}
	want := "./bin/rsi-publish/Demo"
	if plan.program != want {
		t.Fatalf("docker 下 program = %q，期望 %q", plan.program, want)
	}
}

// TestResolveRunPlan_DockerWrapsDllWithBareDotnet 覆盖 D1 + D2：
// dll 入口在 docker 下必须用裸命令名 dotnet（宿主绝对路径在容器内不存在），
// 且 args[0] 是相对 workDir 的 dll 路径。
func TestResolveRunPlan_DockerWrapsDllWithBareDotnet(t *testing.T) {
	dir, _, dll := newPublishedProject(t)
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeyAppDLL: dll},
		Environments:  &adapter.ProgramEnvironments{Runtime: dockerEnvOf()},
	}
	plan, err := New().resolveRunPlan(ctx, "once")
	if err != nil {
		t.Fatalf("resolveRunPlan 返回错误: %v", err)
	}
	if plan.program != "dotnet" {
		t.Fatalf("docker 下 dll 入口的 program 应为裸名 dotnet，实际 %q", plan.program)
	}
	if len(plan.args) == 0 || plan.args[0] != "./bin/rsi-publish/Demo.dll" {
		t.Fatalf("docker 下 dll 参数应为相对路径，实际 %v", plan.args)
	}
}

// TestResolveRunPlan_DockerRejectsOutsideWorkDir 覆盖 D1 的失败语义（不可静默回退）。
func TestResolveRunPlan_DockerRejectsOutsideWorkDir(t *testing.T) {
	dir, _, _ := newPublishedProject(t)
	outside := filepath.Join(t.TempDir(), "elsewhere", "Demo.dll")
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeyCommand: outside},
		Environments:  &adapter.ProgramEnvironments{Runtime: dockerEnvOf()},
	}
	_, err := New().resolveRunPlan(ctx, "once")
	if err == nil {
		t.Fatalf("workDir 之外的入口在 docker 下应返回错误")
	}
	if !strings.Contains(err.Error(), "不在工作目录") {
		t.Fatalf("错误信息应说明路径不在工作目录之内，实际 %q", err.Error())
	}
}

// TestExecPlan_DockerInjectsRuntimeEnv 覆盖 D4：docker 分支必须注入 DOTNET_* 调优变量。
func TestExecPlan_DockerInjectsRuntimeEnv(t *testing.T) {
	dir, appHost, _ := newPublishedProject(t)
	logPath := installFakeDocker(t)
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			cfgKeyCommand:             appHost,
			ParamGCServer:             true,
			ParamThreadPoolMinThreads: 8,
			ParamTieredCompilation:    false,
		},
		Environments: &adapter.ProgramEnvironments{Runtime: dockerEnvOf()},
	}
	a := New()
	plan, err := a.resolveRunPlan(ctx, "once")
	if err != nil {
		t.Fatalf("resolveRunPlan 返回错误: %v", err)
	}
	r, err := a.execPlan(ctx, plan)
	if err != nil {
		t.Fatalf("execPlan 返回错误: %v", err)
	}
	if r.Checksum != "fake-docker" {
		t.Fatalf("未解析到目标程序输出，checksum = %q", r.Checksum)
	}

	got := readFileOrFail(t, logPath)
	for _, want := range []string{
		"DOTNET_gcServer='1'",
		"DOTNET_ThreadPool_MinThreads='8'",
		"DOTNET_TieredCompilation='0'",
		"./bin/rsi-publish/Demo",
		"--mode=once",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("docker 命令缺少 %q；实际命令：\n%s", want, got)
		}
	}
	if strings.Contains(got, appHost) {
		t.Errorf("docker 命令里不允许出现宿主绝对路径：\n%s", got)
	}
}

// TestPublish_DockerSkipsHostToolchainGate 覆盖 D2：
// 宿主没有 dotnet 时，本机编译必须失败；docker 编译环境必须放行（SDK 由镜像提供）。
func TestPublish_DockerSkipsHostToolchainGate(t *testing.T) {
	// 把 dotnet 定位指向不存在的路径 → 模拟「宿主没有 SDK」。
	t.Setenv(envDotnetBin, filepath.Join(t.TempDir(), "no-such-dotnet"))
	if _, _, ok := dotnetInfo(); ok {
		t.Fatalf("RSI_DOTNET_BIN 指向不存在的文件时 dotnetInfo 应失败")
	}
	a := New()

	t.Run("本机环境仍按宿主门禁拒绝", func(t *testing.T) {
		dir := newTestProject(t)
		_, err := a.publish(&adapter.Context{WorkDir: dir})
		if err == nil {
			t.Fatalf("本机无 SDK 时发布应失败")
		}
		if !strings.Contains(err.Error(), "dotnet SDK 不可用") {
			t.Fatalf("本机错误应说明 SDK 不可用，实际 %q", err.Error())
		}
	})

	t.Run("docker 环境不再被宿主门禁否决", func(t *testing.T) {
		dir := newTestProject(t)
		// image 留空 → 执行层立刻报「缺少 image 字段」，不触发真实容器/网络。
		ctx := &adapter.Context{
			WorkDir:      dir,
			Environments: &adapter.ProgramEnvironments{Build: &adapter.Environment{Kind: adapter.EnvDocker}},
		}
		_, err := a.publish(ctx)
		if err == nil {
			t.Fatalf("docker 环境缺少 image 时应由执行层报错")
		}
		if strings.Contains(err.Error(), "dotnet SDK 不可用") {
			t.Fatalf("docker 环境不应因宿主缺 SDK 而失败，实际 %q", err.Error())
		}
		if !strings.Contains(err.Error(), "dotnet publish 失败") {
			t.Fatalf("错误应来自执行层（dotnet publish 失败），实际 %q", err.Error())
		}
	})
}

// TestValidateEnvironment_DockerSkipsHostGate 覆盖 D2 的校验入口。
func TestValidateEnvironment_DockerSkipsHostGate(t *testing.T) {
	t.Setenv(envDotnetBin, filepath.Join(t.TempDir(), "no-such-dotnet"))
	a := New()

	res, err := a.ValidateEnvironment(&adapter.Context{})
	if err != nil {
		t.Fatalf("ValidateEnvironment 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("本机无 SDK 时应返回 FAILED，实际 %s", res.Status)
	}

	docker := &adapter.Context{Environments: &adapter.ProgramEnvironments{Runtime: dockerEnvOf()}}
	res, err = a.ValidateEnvironment(docker)
	if err != nil {
		t.Fatalf("ValidateEnvironment 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("docker 运行环境应放行，实际 %+v", res)
	}
	if got := res.Data["toolchain_source"]; got != "environment" {
		t.Errorf("Data[toolchain_source] = %v，期望 environment", got)
	}
}

// TestStart_RemoteRejected 覆盖 D3 的剩余部分：serve 模式在 remote 下必须显式拒绝。
//
// docker 已于 T5-2 改为「在容器里真跑」，用例见 serve_container_test.go。
func TestStart_RemoteRejected(t *testing.T) {
	dir, appHost, _ := newPublishedProject(t)
	ctx := &adapter.Context{
		WorkDir:       dir,
		Configuration: map[string]interface{}{cfgKeyCommand: appHost},
		Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvRemote, Host: "10.0.0.1"},
		},
	}
	a := New()
	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("remote 下 Start 应返回 FAILED，实际 %+v", res)
	}
	for _, want := range []string{"serve 模式暂不支持 remote", "once/bench", "local"} {
		if !strings.Contains(res.Error, want) {
			t.Errorf("错误信息应包含 %q，实际 %q", want, res.Error)
		}
	}
	if a.serveOf(serveKey(ctx)) != nil {
		t.Fatalf("remote 下不允许启动任何 serve 目标")
	}
}

// TestStart_LocalStillStarts 是本机零回归用例。
func TestStart_LocalStillStarts(t *testing.T) {
	dir, _, _ := newPublishedProject(t)
	script := filepath.Join(dir, "bin", "rsi-publish", "DemoSleep")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 5\n"), 0o755); err != nil {
		t.Fatalf("写入产物失败: %v", err)
	}
	ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{cfgKeyCommand: script}}
	a := New()
	res, err := a.Start(ctx)
	if err != nil {
		t.Fatalf("Start 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("本机模式 Start 应成功，实际 %+v", res)
	}
	if got := res.Data["program"]; got != script {
		t.Errorf("Data[program] = %v，期望 %v", got, script)
	}
	if _, err := a.Stop(&adapter.Context{}); err != nil {
		t.Fatalf("Stop 返回错误: %v", err)
	}
}
