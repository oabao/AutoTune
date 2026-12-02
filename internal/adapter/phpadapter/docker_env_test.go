package phpadapter

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件覆盖 T03 的三条契约：
//
//	D1 路径表达：docker 运行时环境下，入口 / `-t <docroot>` / router 三处路径必须是
//	    「容器内可表达」的相对路径；local / 未配置环境必须保持宿主绝对路径（零回归）。
//	D2 工具链门禁：composer 与 `php -l` 的门禁只在「构建依赖宿主工具链」时成立。
//	D3 serve 模式：docker / remote 运行时环境显式拒绝，绝不在宿主静默起服务。

// dockerRuntimeEnv 返回一个「在容器里跑」的 runtime 环境（构造 run plan 不需要 docker 真实可用）。
func dockerRuntimeEnv() *adapter.Environment {
	return &adapter.Environment{Kind: adapter.EnvDocker, Image: "php:8.3-cli"}
}

// withRuntimeEnv 给 ctx 挂上 runtime 环境并返回同一个 ctx。
func withRuntimeEnv(ctx *adapter.Context, env *adapter.Environment) *adapter.Context {
	ctx.Environments = &adapter.ProgramEnvironments{Runtime: env}
	return ctx
}

// withBuildEnv 给 ctx 挂上 build 环境并返回同一个 ctx。
func withBuildEnv(ctx *adapter.Context, env *adapter.Environment) *adapter.Context {
	if ctx.Environments == nil {
		ctx.Environments = &adapter.ProgramEnvironments{}
	}
	ctx.Environments.Build = env
	return ctx
}

// absPath 返回绝对化后的路径（本包测试内的局部助手）。
func absPath(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	if err != nil {
		t.Fatalf("Abs 失败: %v", err)
	}
	return abs
}

// containsSequence 判断 args 中是否存在连续子序列 seq（用于断言 `-t <docroot>` 这类成对参数）。
func containsSequence(args []string, seq ...string) bool {
	if len(seq) == 0 || len(args) < len(seq) {
		return false
	}
	for i := 0; i+len(seq) <= len(args); i++ {
		match := true
		for j, want := range seq {
			if args[i+j] != want {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

// phpDemoFiles 是最小可运行 PHP 工程的测试夹具（入口为根目录 index.php）。
func phpDemoFiles() map[string]string {
	return map[string]string{
		"composer.json": `{"name":"demo/app","require":{"php":">=8.1"}}`,
		"index.php":     "<?php echo '{\"status\":\"ok\"}';",
	}
}

// ---- D1：路径表达 ----

// TestNewRunSpecDockerUsesRelativeEntry 校验 docker + CLI 形态下入口脚本被改写为 ./index.php。
func TestNewRunSpecDockerUsesRelativeEntry(t *testing.T) {
	dir := newTempProject(t, phpDemoFiles())
	hostRoot := absPath(t, dir)

	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir}, dockerRuntimeEnv())
	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if spec.Bin != "php" {
		t.Errorf("docker 下 SAPI 应为裸名 php，实际 %q", spec.Bin)
	}
	if len(spec.Args) == 0 || spec.Args[len(spec.Args)-1] != "./index.php" {
		t.Errorf("docker 下入口应为 ./index.php，实际 %v", spec.Args)
	}
	cmd := spec.command()
	if strings.Contains(cmd, hostRoot) {
		t.Errorf("docker 命令不得包含宿主绝对路径 %q: %s", hostRoot, cmd)
	}
	// Entry 保留宿主绝对路径（结果回显用的身份信息）。
	if spec.Entry != filepath.Join(hostRoot, "index.php") {
		t.Errorf("Entry 应保留宿主绝对路径，实际 %q", spec.Entry)
	}
}

// TestNewRunSpecLocalKeepsAbsolutePaths 是本机模式零回归基线。
func TestNewRunSpecLocalKeepsAbsolutePaths(t *testing.T) {
	dir := newTempProject(t, phpDemoFiles())
	hostRoot := absPath(t, dir)
	want := filepath.Join(hostRoot, "index.php")

	for _, name := range []string{"nil", "local"} {
		ctx := &adapter.Context{WorkDir: dir}
		if name == "local" {
			withRuntimeEnv(ctx, &adapter.Environment{Kind: adapter.EnvLocal})
		}
		spec, err := New().newRunSpec(ctx, runModeOnce)
		if err != nil {
			t.Fatalf("[%s] newRunSpec 失败: %v", name, err)
		}
		if got := spec.Args[len(spec.Args)-1]; got != want {
			t.Errorf("[%s] 入口应保持宿主绝对路径 %q，实际 %q", name, want, got)
		}
		if !strings.Contains(spec.command(), want) {
			t.Errorf("[%s] 命令应包含宿主绝对路径: %s", name, spec.command())
		}
		if spec.Bin != phpBin() {
			t.Errorf("[%s] 本机模式可执行文件应原样保留 %q，实际 %q", name, phpBin(), spec.Bin)
		}
	}
}

// TestNewRunSpecDockerBuiltinRelativeDocrootAndRouter 校验 builtin 形态下
// `-t <docroot>` 与 router 两处路径同样被改写为相对路径。
func TestNewRunSpecDockerBuiltinRelativeDocrootAndRouter(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"composer.json":     `{"name":"demo/app"}`,
		"public/index.php":  "<?php echo 'ok';",
		"public/router.php": "<?php return false;",
	})
	hostRoot := absPath(t, dir)

	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir}, dockerRuntimeEnv())
	spec, err := New().newRunSpec(ctx, runModeServe)
	if err != nil {
		t.Fatalf("newRunSpec(serve) 失败: %v", err)
	}
	if !containsSequence(spec.Args, "-t", "./public") {
		t.Errorf("docker 下 -t 应为相对路径 ./public，实际 %v", spec.Args)
	}
	// public/index.php 是「子目录下的前端控制器」，必须同时作为 router 传入；
	// 两处都必须是相对路径（组内最后一项即 router）。
	if got := spec.Args[len(spec.Args)-1]; got != "./public/index.php" {
		t.Errorf("docker 下 router 应为 ./public/index.php，实际 %q（Args=%v）", got, spec.Args)
	}
	cmd := spec.command()
	if strings.Contains(cmd, hostRoot) {
		t.Errorf("docker 命令不得包含宿主绝对路径 %q: %s", hostRoot, cmd)
	}

	// 本机模式对照：三处仍是宿主绝对路径（零回归）。
	localSpec, err := New().newRunSpec(&adapter.Context{WorkDir: dir}, runModeServe)
	if err != nil {
		t.Fatalf("本机 newRunSpec(serve) 失败: %v", err)
	}
	if !containsSequence(localSpec.Args, "-t", filepath.Join(hostRoot, "public")) {
		t.Errorf("本机模式下 -t 应保持宿主绝对路径，实际 %v", localSpec.Args)
	}
}

// TestNewRunSpecDockerRejectsDocrootOutsideWorkDir 校验 docroot 配到工作目录之外时显式报错。
func TestNewRunSpecDockerRejectsDocrootOutsideWorkDir(t *testing.T) {
	root := t.TempDir()
	projDir := filepath.Join(root, "proj")
	if err := os.MkdirAll(filepath.Join(projDir, "public"), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "public", "index.php"), []byte("<?php echo 'ok';"), 0o644); err != nil {
		t.Fatalf("写入入口失败: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "outside"), 0o755); err != nil {
		t.Fatalf("创建外部目录失败: %v", err)
	}

	cfg := map[string]interface{}{paramDocroot: "../outside"}
	// 本机模式：宿主绝对路径天然有效。
	if _, err := New().newRunSpec(&adapter.Context{WorkDir: projDir, Configuration: cfg}, runModeServe); err != nil {
		t.Fatalf("本机模式不应因 docroot 在 work_dir 之外而失败: %v", err)
	}
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: projDir, Configuration: cfg}, dockerRuntimeEnv())
	_, err := New().newRunSpec(ctx, runModeServe)
	if err == nil {
		t.Fatalf("docker 模式应拒绝 work_dir 之外的 docroot")
	}
	if !strings.Contains(err.Error(), "不在工作目录") {
		t.Errorf("错误信息应说明路径不可见，实际: %v", err)
	}
}

// TestPHPBinFor 校验可执行文件名的环境化。
func TestPHPBinFor(t *testing.T) {
	t.Setenv("RSI_PHP_BIN", "/opt/homebrew/bin/php8.3")
	bin := phpBin()
	if bin != "/opt/homebrew/bin/php8.3" {
		t.Fatalf("phpBin 未读取 RSI_PHP_BIN，实际 %q", bin)
	}
	if got := phpBinFor(nil, bin); got != bin {
		t.Errorf("本机模式应原样返回，实际 %q", got)
	}
	if got := phpBinFor(&adapter.Environment{Kind: adapter.EnvLocal}, bin); got != bin {
		t.Errorf("local 应原样返回，实际 %q", got)
	}
	if got := phpBinFor(dockerRuntimeEnv(), bin); got != "php8.3" {
		t.Errorf("docker 下应退化为命令名 php8.3，实际 %q", got)
	}
	// 裸名同样保持原样。
	if got := phpBinFor(dockerRuntimeEnv(), "php-fpm"); got != "php-fpm" {
		t.Errorf("裸名应保持原样，实际 %q", got)
	}
}

// ---- D2：宿主工具链门禁 ----

// TestHostToolchainGates 校验 composer / php -l 门禁随构建环境变化。
//
// 宿主未安装 php / composer（CI 与开发者机器都可能如此），因此这里直接测门禁函数，
// 而不是跑完整 Build —— 核心断言是「docker/remote 构建环境不因宿主缺工具而失败」。
func TestHostToolchainGates(t *testing.T) {
	docker := dockerRuntimeEnv()
	remote := &adapter.Environment{Kind: adapter.EnvRemote, Host: "10.0.0.1"}
	local := &adapter.Environment{Kind: adapter.EnvLocal}

	cases := []struct {
		name    string
		env     *adapter.Environment
		wantErr bool
	}{
		{"nil（本机构建）", nil, true},
		{"local", local, true},
		{"docker", docker, false},
		{"remote", remote, false},
	}
	for _, c := range cases {
		if err := composerHostGate(c.env); (err != nil) != c.wantErr {
			t.Errorf("[%s] composerHostGate err = %v，期望有错=%v", c.name, err, c.wantErr)
		}
		if err := lintHostGate(c.env); (err != nil) != c.wantErr {
			t.Errorf("[%s] lintHostGate err = %v，期望有错=%v", c.name, err, c.wantErr)
		}
	}
	// 门禁文案保留原有可操作提示（本机构建时用户仍需看到「请安装 composer」）。
	if err := composerHostGate(nil); err == nil || !strings.Contains(err.Error(), "composer") {
		t.Errorf("本机构建缺 composer 时应提示安装 composer，实际: %v", err)
	}
	if err := lintHostGate(nil); err == nil || !strings.Contains(err.Error(), "php -l") {
		t.Errorf("本机构建缺 php 时应提示 php -l，实际: %v", err)
	}
}

// TestHostPHPRequired 校验「是否依赖宿主 php」的判定真值表。
func TestHostPHPRequired(t *testing.T) {
	docker := dockerRuntimeEnv()
	remote := &adapter.Environment{Kind: adapter.EnvRemote, Host: "10.0.0.1"}
	local := &adapter.Environment{Kind: adapter.EnvLocal}

	cases := []struct {
		name string
		ctx  *adapter.Context
		want bool
	}{
		{"nil ctx", nil, true},
		{"未配置环境", &adapter.Context{}, true},
		{"runtime=local", withRuntimeEnv(&adapter.Context{}, local), true},
		// 只配了 runtime：build 未配置 ⇒ 构建仍在本机执行，宿主 php 依然必需。
		{"runtime=docker（build 未配置）", withRuntimeEnv(&adapter.Context{}, docker), true},
		{"runtime=remote（build 未配置）", withRuntimeEnv(&adapter.Context{}, remote), true},
		{"runtime=docker + build=local", withBuildEnv(withRuntimeEnv(&adapter.Context{}, docker), local), true},
		{"runtime=docker + build=docker", withBuildEnv(withRuntimeEnv(&adapter.Context{}, docker), docker), false},
		{"runtime=remote + build=remote", withBuildEnv(withRuntimeEnv(&adapter.Context{}, remote), remote), false},
	}
	for _, c := range cases {
		if got := hostPHPRequired(c.ctx); got != c.want {
			t.Errorf("[%s] hostPHPRequired = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// TestValidateEnvironmentDowngradesForDocker 校验「宿主没有 php 且构建/运行都在容器里」
// 时，ValidateEnvironment 不再把工程直接判死（本机无 php 的环境也能跑这条断言）。
func TestValidateEnvironmentDowngradesForDocker(t *testing.T) {
	if _, err := exec.LookPath(phpBin()); err == nil {
		t.Skip("本机已安装 PHP，无法验证降级分支")
	}
	ctx := withBuildEnv(withRuntimeEnv(&adapter.Context{}, dockerRuntimeEnv()), dockerRuntimeEnv())
	res, err := New().ValidateEnvironment(ctx)
	if err != nil {
		t.Fatalf("ValidateEnvironment 不应返回底层 error: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("docker 环境下宿主缺 php 不应判定失败，实际: %+v", res)
	}
	if res.Data["host_php"] != false {
		t.Errorf("应标注 host_php=false，实际 %v", res.Data["host_php"])
	}
	// 反例：本机执行时仍然保持原有硬门禁。
	localRes, _ := New().ValidateEnvironment(&adapter.Context{})
	if localRes.Status != adapter.StatusFailed {
		t.Errorf("本机模式宿主缺 php 应判定失败，实际: %+v", localRes)
	}
}

// ---- D3：serve 模式显式拒绝 ----

// TestStartRejectsDockerRuntime 校验 docker 运行时环境下 Start 返回明确错误。
func TestStartRejectsDockerRuntime(t *testing.T) {
	dir := newTempProject(t, phpDemoFiles())
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir}, dockerRuntimeEnv())
	res, err := New().Start(ctx)
	if err != nil {
		t.Fatalf("Start 不应返回底层 error（应结构化失败）: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("docker 下 Start 应失败，实际状态 %s", res.Status)
	}
	if !strings.Contains(res.Error, "serve 模式暂不支持 docker 运行时环境") {
		t.Errorf("错误信息应明确拒绝 docker serve，实际: %s", res.Error)
	}
	if !strings.Contains(res.Error, "once/bench") {
		t.Errorf("错误信息应给出改用的运行模式，实际: %s", res.Error)
	}
}

// TestStartRejectsRemoteRuntime 校验 remote 运行时环境同样被显式拒绝。
func TestStartRejectsRemoteRuntime(t *testing.T) {
	dir := newTempProject(t, phpDemoFiles())
	env := &adapter.Environment{Kind: adapter.EnvRemote, Host: "10.0.0.1"}
	res, _ := New().Start(withRuntimeEnv(&adapter.Context{WorkDir: dir}, env))
	if res.Status != adapter.StatusFailed || !strings.Contains(res.Error, "remote") {
		t.Errorf("remote 下 Start 应被拒绝，实际 %+v", res)
	}
}

// TestServeRejectionAllowsLocal 校验本机模式不受 serve 拒绝影响（零回归）。
func TestServeRejectionAllowsLocal(t *testing.T) {
	if got := serveRejection(nil); got != "" {
		t.Errorf("nil ctx 不应被拒绝，实际 %q", got)
	}
	if got := serveRejection(&adapter.Context{}); got != "" {
		t.Errorf("未配置环境不应被拒绝，实际 %q", got)
	}
	if got := serveRejection(withRuntimeEnv(&adapter.Context{}, &adapter.Environment{Kind: adapter.EnvLocal})); got != "" {
		t.Errorf("runtime=local 不应被拒绝，实际 %q", got)
	}
}

// ---- 真实容器验证（无 docker / 无 php 镜像时跳过） ----

// dockerPHPImage 返回本机可用的 php 镜像（找不到返回空串）。
func dockerPHPImage(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath(dockerBinForTest()); err != nil {
		return ""
	}
	candidates := []string{
		"php:8.3-cli",
		"docker.1ms.run/library/php:8.3-cli",
		"php:8.2-cli",
		"docker.1ms.run/library/php:8.2-cli",
	}
	for _, img := range candidates {
		cctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		err := exec.CommandContext(cctx, dockerBinForTest(), "image", "inspect", img, "--format", "{{.Id}}").Run()
		cancel()
		if err == nil {
			return img
		}
	}
	return ""
}

// dockerBinForTest 返回 docker CLI 名（与执行层保持同一覆盖口径）。
func dockerBinForTest() string {
	if bin := strings.TrimSpace(os.Getenv("RSI_DOCKER_BIN")); bin != "" {
		return bin
	}
	return "docker"
}

// TestDockerRealRelativeEntryRunsInContainer 用真实容器验证相对路径可执行、宿主绝对路径不可执行。
func TestDockerRealRelativeEntryRunsInContainer(t *testing.T) {
	img := dockerPHPImage(t)
	if img == "" {
		t.Skip("docker 不可用或本机无 php 镜像，跳过真实容器验证")
	}
	dir := newTempProject(t, map[string]string{
		"composer.json": `{"name":"docker-demo/app"}`,
		"index.php":     "<?php echo '{\"status\":\"ok\",\"correctness\":true}';",
	})
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir},
		&adapter.Environment{Kind: adapter.EnvDocker, Image: img})

	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	out, runErr := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), spec.Dir, spec.command(), 180)
	if runErr != nil {
		t.Fatalf("相对路径应可在容器内执行，实际失败: %v（输出: %s）", runErr, string(out))
	}
	if !strings.Contains(string(out), `"correctness":true`) {
		t.Errorf("容器输出缺少结构化结果: %s", string(out))
	}

	// 对照组：宿主绝对路径在容器内必然失败。
	absCmd := "php " + shellQuote(spec.Entry)
	out2, runErr2 := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), spec.Dir, absCmd, 180)
	if runErr2 == nil {
		t.Fatalf("容器内执行宿主绝对路径应失败，实际成功: %s", string(out2))
	}
}
