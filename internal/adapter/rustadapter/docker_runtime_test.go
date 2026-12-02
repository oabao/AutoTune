package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T02 的容器执行契约（D1/D2/D3/D4）：
//   - D1：docker 环境下的 run plan 必须把宿主绝对路径改写成相对 workDir 的表达；
//   - D2：宿主工具链门禁在 docker/remote 下不再否决构建；
//   - D3：serve（Start）在 docker 下显式拒绝，绝不静默在宿主执行；
//   - D4：docker 分支必须注入运行时调优环境变量（RAYON_*/TOKIO_*/MALLOC_*）。
//
// 关键手法：用 RSI_DOCKER_BIN 指向一个假 docker 脚本，它把收到的全部参数写到日志文件，
// 再输出一份符合目标程序协议的单行 JSON。这样执行全链路（RunSpecified → DockerExecutor
// → docker run 参数拼装）都是真实代码，只有「docker CLI 本身」被替换，无需真实容器。

// dockerEnvOf 返回一个 docker 运行时环境（镜像名随便给，假 docker 不校验）。
func dockerEnvOf() *adapter.Environment {
	return &adapter.Environment{Kind: adapter.EnvDocker, Image: "rust:alpine"}
}

// installFakeDocker 安装假 docker 脚本并返回日志文件路径。
//
// 脚本行为：把 argv 逐行写入 $RSI_FAKE_DOCKER_LOG，然后打印一份目标程序 JSON。
func installFakeDocker(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "docker")
	body := "#!/bin/sh\n" +
		"printf '%s\\n' \"$@\" > \"$RSI_FAKE_DOCKER_LOG\"\n" +
		"printf '%s\\n' '{\"status\":\"ok\",\"throughput\":123.5,\"latency_ms\":1.5," +
		"\"cpu_seconds\":0.25,\"memory_bytes\":2048,\"checksum\":\"fake-docker\",\"correctness\":true}'\n"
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

// newBuiltRustProject 铺一个 cargo 项目，并预置 target/release/rust-demo 产物文件。
//
// 只预置文件、不做真实编译：本用例校验的是「命令怎么拼」，不是 cargo 本身。
func newBuiltRustProject(t *testing.T) (dir string, binPath string) {
	t.Helper()
	dir = newTestRustProject(t)
	binPath = filepath.Join(dir, "target", "release", "rust-demo")
	if err := os.MkdirAll(filepath.Dir(binPath), 0o755); err != nil {
		t.Fatalf("创建 target/release 失败: %v", err)
	}
	if err := os.WriteFile(binPath, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写入产物失败: %v", err)
	}
	return dir, binPath
}

// TestResolveRunPlan_LocalKeepsAbsoluteProgram 是本机零回归用例：
// env 为 nil/local 时 program 必须仍是宿主绝对路径（逐字节不变）。
func TestResolveRunPlan_LocalKeepsAbsoluteProgram(t *testing.T) {
	dir, binPath := newBuiltRustProject(t)
	a := New()
	for _, tc := range []struct {
		name string
		ctx  *adapter.Context
	}{
		{"nil 环境", &adapter.Context{WorkDir: dir}},
		{"local 环境", &adapter.Context{WorkDir: dir, Environments: &adapter.ProgramEnvironments{
			Runtime: &adapter.Environment{Kind: adapter.EnvLocal},
		}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plan, err := a.resolveRunPlan(tc.ctx, "once")
			if err != nil {
				t.Fatalf("resolveRunPlan 返回错误: %v", err)
			}
			if plan.program != binPath {
				t.Fatalf("本机模式 program 必须保持宿主绝对路径 %q，实际 %q", binPath, plan.program)
			}
			if plan.dir != dir {
				t.Errorf("plan.dir = %q，期望 %q", plan.dir, dir)
			}
			// 本机模式仍用完整进程环境（os.Environ + 调优变量），不只是调优变量。
			if len(plan.env) == 0 {
				t.Errorf("本机模式 plan.env 不应为空")
			}
		})
	}
}

// TestResolveRunPlan_DockerUsesRelativePaths 覆盖 D1：docker 下 program 必须是相对路径。
func TestResolveRunPlan_DockerUsesRelativePaths(t *testing.T) {
	dir, _ := newBuiltRustProject(t)
	ctx := &adapter.Context{
		WorkDir:      dir,
		Environments: &adapter.ProgramEnvironments{Runtime: dockerEnvOf()},
	}
	plan, err := New().resolveRunPlan(ctx, "once")
	if err != nil {
		t.Fatalf("resolveRunPlan 返回错误: %v", err)
	}
	want := "./target/release/rust-demo"
	if plan.program != want {
		t.Fatalf("docker 下 program = %q，期望 %q（相对 workDir 的容器内路径）", plan.program, want)
	}
	if strings.HasPrefix(plan.program, "/") {
		t.Fatalf("docker 下 program 不允许是宿主绝对路径: %q", plan.program)
	}
}

// TestResolveRunPlan_DockerRejectsOutsideWorkDir 覆盖 D1 的失败语义：
// 产物在 workDir 之外（容器内不可见）时必须返回可操作错误，而不是静默回退成绝对路径。
func TestResolveRunPlan_DockerRejectsOutsideWorkDir(t *testing.T) {
	dir, _ := newBuiltRustProject(t)
	// 显式把 command 指到 workDir 之外：容器里这个路径不存在。
	outside := filepath.Join(t.TempDir(), "elsewhere", "rust-demo")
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

// TestExecPlan_DockerInjectsRuntimeEnv 覆盖 D4：docker 分支必须注入运行时调优变量，
// 且执行的 program 是相对路径（同一个断言里把 D1 与 D4 一起钉住）。
func TestExecPlan_DockerInjectsRuntimeEnv(t *testing.T) {
	dir, _ := newBuiltRustProject(t)
	logPath := installFakeDocker(t)
	ctx := &adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			ParamRayonThreads:       4,
			ParamTokioWorkerThreads: 2,
			ParamWorkers:            3,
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
		"RAYON_NUM_THREADS='4'",
		"TOKIO_WORKER_THREADS='2'",
		"RUST_DEMO_WORKERS='3'",
		"./target/release/rust-demo",
		"--mode=once",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("docker 命令缺少 %q；实际命令：\n%s", want, got)
		}
	}
	if strings.Contains(got, dir+"/target/release/rust-demo") {
		t.Errorf("docker 命令里不允许出现宿主绝对路径：\n%s", got)
	}
}

// TestRunCargoBuild_DockerSkipsHostToolchainGate 覆盖 D2：
// 宿主没有 cargo 时，本机编译必须失败；docker 编译环境必须放行（改为在环境内解析 cargo）。
func TestRunCargoBuild_DockerSkipsHostToolchainGate(t *testing.T) {
	// 把 cargo 定位指向不存在的路径 → 模拟「宿主没有 cargo」。
	t.Setenv(envCargoBin, filepath.Join(t.TempDir(), "no-such-cargo"))
	if _, _, ok := cargoInfo(); ok {
		t.Fatalf("RSI_CARGO_BIN 指向不存在的文件时 cargoInfo 应失败")
	}
	a := New()

	t.Run("本机环境仍按宿主门禁拒绝", func(t *testing.T) {
		dir := newTestRustProject(t)
		_, err := a.runCargoBuild(&adapter.Context{WorkDir: dir})
		if err == nil {
			t.Fatalf("本机无 cargo 时构建应失败")
		}
		if !strings.Contains(err.Error(), "工具链不可用") {
			t.Fatalf("本机错误应说明工具链不可用，实际 %q", err.Error())
		}
	})

	t.Run("docker 环境不再被宿主门禁否决", func(t *testing.T) {
		dir := newTestRustProject(t)
		// image 留空 → 执行层立刻报「缺少 image 字段」，不触发真实容器/网络。
		ctx := &adapter.Context{
			WorkDir:      dir,
			Environments: &adapter.ProgramEnvironments{Build: &adapter.Environment{Kind: adapter.EnvDocker}},
		}
		_, err := a.runCargoBuild(ctx)
		if err == nil {
			t.Fatalf("docker 环境缺少 image 时应由执行层报错")
		}
		if strings.Contains(err.Error(), "工具链不可用") {
			t.Fatalf("docker 环境不应因宿主缺 cargo 而失败，实际 %q", err.Error())
		}
		if !strings.Contains(err.Error(), "cargo build 失败") {
			t.Fatalf("错误应来自执行层（cargo build 失败），实际 %q", err.Error())
		}
	})
}

// TestValidateEnvironment_DockerSkipsHostGate 覆盖 D2 的校验入口：
// docker 运行时环境下，宿主没有 cargo 也不应判定工具链不可用。
func TestValidateEnvironment_DockerSkipsHostGate(t *testing.T) {
	t.Setenv(envCargoBin, filepath.Join(t.TempDir(), "no-such-cargo"))
	a := New()

	local := &adapter.Context{}
	res, err := a.ValidateEnvironment(local)
	if err != nil {
		t.Fatalf("ValidateEnvironment 不应返回 Go error: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("本机无 cargo 时应返回 FAILED，实际 %s", res.Status)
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
// 关键点：错误信息要给出出路（改用 once/bench 或把 runtime 设为 local/docker），
// 并且绝不能真的在宿主把进程拉起来（否则会产出与被测环境无关的假数据）。
// docker 已于 T5-2 改为「在容器里真跑」，用例见 serve_container_test.go。
func TestStart_RemoteRejected(t *testing.T) {
	dir, _ := newBuiltRustProject(t)
	ctx := &adapter.Context{
		WorkDir:      dir,
		Environments: &adapter.ProgramEnvironments{Runtime: &adapter.Environment{Kind: adapter.EnvRemote, Host: "10.0.0.1"}},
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

// TestStart_LocalStillStarts 是本机零回归用例：local 模式下 Start 行为保持不变。
func TestStart_LocalStillStarts(t *testing.T) {
	dir := newTestRustProject(t)
	// 用一个真实的可执行脚本冒充产物（sleep 保证进程存活到 Stop）。
	script := filepath.Join(dir, "target", "release", "rust-demo")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatalf("创建 target/release 失败: %v", err)
	}
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 5\n"), 0o755); err != nil {
		t.Fatalf("写入产物失败: %v", err)
	}
	a := New()
	res, err := a.Start(&adapter.Context{WorkDir: dir})
	if err != nil {
		t.Fatalf("Start 返回错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("本机模式 Start 应成功，实际 %+v", res)
	}
	if res.ProcessID <= 0 {
		t.Errorf("应返回有效进程号，实际 %d", res.ProcessID)
	}
	if got := res.Data["program"]; got != script {
		t.Errorf("Data[program] = %v，期望 %v", got, script)
	}
	if _, err := a.Stop(&adapter.Context{}); err != nil {
		t.Fatalf("Stop 返回错误: %v", err)
	}
}
