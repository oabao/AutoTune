package jsadapter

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
//	D1 路径表达：docker 运行时环境下，拼进命令的入口/运行器必须是「容器内可表达」的相对路径；
//	    local / 未配置环境必须保持宿主绝对路径（零回归）。
//	D2 工具链门禁：是否以「宿主有 node」为前置条件，由执行环境决定。
//	D3 serve 模式：docker / remote 运行时环境显式拒绝，绝不在宿主静默起服务。

// dockerRuntimeEnv 返回一个「在容器里跑」的 runtime 环境（构造 run plan 不需要 docker 真实可用）。
func dockerRuntimeEnv() *adapter.Environment {
	return &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"}
}

// withRuntimeEnv 给 ctx 挂上 runtime 环境并返回同一个 ctx（便于链式调用）。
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

// lastArg 返回参数列表最后一项（入口文件所在位置），空列表返回空串。
func lastArg(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[len(args)-1]
}

// ---- D1：路径表达 ----

// TestNewRunSpecDockerUsesRelativeEntry 校验 docker 环境下入口被改写为 ./index.js。
func TestNewRunSpecDockerUsesRelativeEntry(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('{}');",
	})
	hostRoot := mustAbs(t, dir)

	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir}, dockerRuntimeEnv())
	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if spec.Bin != nodeBareName {
		t.Errorf("docker 下运行器应为裸名 node，实际 %q", spec.Bin)
	}
	if got := lastArg(spec.Args); got != "./index.js" {
		t.Errorf("docker 下入口应为 ./index.js，实际 %q（Args=%v）", got, spec.Args)
	}
	cmd := spec.command()
	if strings.Contains(cmd, hostRoot) {
		t.Errorf("docker 命令不得包含宿主绝对路径 %q: %s", hostRoot, cmd)
	}
	if !strings.Contains(cmd, "./index.js") {
		t.Errorf("docker 命令应包含相对入口: %s", cmd)
	}
	// Entry 仍保留宿主绝对路径（结果回显用的身份信息）。
	if spec.Entry != filepath.Join(hostRoot, "index.js") {
		t.Errorf("Entry 应保留宿主绝对路径，实际 %q", spec.Entry)
	}
}

// TestNewRunSpecLocalKeepsAbsolutePaths 是本机模式零回归基线：
// 未配置环境时，命令与改造前逐字节一致（入口仍是宿主绝对路径）。
func TestNewRunSpecLocalKeepsAbsolutePaths(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('{}');",
	})
	hostRoot := mustAbs(t, dir)

	for _, name := range []string{"nil", "local"} {
		ctx := &adapter.Context{WorkDir: dir}
		if name == "local" {
			withRuntimeEnv(ctx, &adapter.Environment{Kind: adapter.EnvLocal})
		}
		spec, err := New().newRunSpec(ctx, runModeOnce)
		if err != nil {
			t.Fatalf("[%s] newRunSpec 失败: %v", name, err)
		}
		want := filepath.Join(hostRoot, "index.js")
		if got := lastArg(spec.Args); got != want {
			t.Errorf("[%s] 入口应保持宿主绝对路径 %q，实际 %q", name, want, got)
		}
		if !strings.Contains(spec.command(), want) {
			t.Errorf("[%s] 命令应包含宿主绝对路径: %s", name, spec.command())
		}
		if spec.Bin != nodeBin() {
			t.Errorf("[%s] 本机模式运行器应原样保留 %q，实际 %q", name, nodeBin(), spec.Bin)
		}
	}
}

// TestNewRunSpecDockerRewritesTSXRunner 校验工程内 tsx 绝对路径被改写为相对路径。
func TestNewRunSpecDockerRewritesTSXRunner(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json":          `{"name":"tsdemo","devDependencies":{"tsx":"4.0.0"}}`,
		"tsconfig.json":         `{"compilerOptions":{"target":"ES2020"}}`,
		"src/index.ts":          "const x: number = 1; console.log(x);",
		"node_modules/.bin/tsx": "#!/bin/sh\n",
	})
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: dir}, dockerRuntimeEnv())
	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	if spec.Bin != "./node_modules/.bin/tsx" {
		t.Errorf("docker 下 tsx 应为 ./node_modules/.bin/tsx，实际 %q", spec.Bin)
	}
	if got := lastArg(spec.Args); got != "./src/index.ts" {
		t.Errorf("docker 下 TS 入口应为 ./src/index.ts，实际 %q", got)
	}
	if strings.Contains(spec.command(), mustAbs(t, dir)) {
		t.Errorf("docker 命令不得包含宿主绝对路径: %s", spec.command())
	}
}

// TestNewRunSpecDockerRejectsEntryOutsideWorkDir 校验「容器内不可见」的路径被显式拒绝。
func TestNewRunSpecDockerRejectsEntryOutsideWorkDir(t *testing.T) {
	root := t.TempDir()
	projDir := filepath.Join(root, "proj")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("创建工程目录失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "package.json"), []byte(`{"name":"demo"}`), 0o644); err != nil {
		t.Fatalf("写入 package.json 失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "outside.js"), []byte("console.log('{}');"), 0o644); err != nil {
		t.Fatalf("写入外部入口失败: %v", err)
	}

	cfg := map[string]interface{}{paramEntry: "../outside.js"}
	// 本机模式：宿主绝对路径天然有效，不报错。
	if _, err := New().newRunSpec(&adapter.Context{WorkDir: projDir, Configuration: cfg}, runModeOnce); err != nil {
		t.Fatalf("本机模式不应因入口在 work_dir 之外而失败: %v", err)
	}
	// docker 模式：路径不在挂载点内 → 可操作错误，而不是静默回退到宿主绝对路径。
	ctx := withRuntimeEnv(&adapter.Context{WorkDir: projDir, Configuration: cfg}, dockerRuntimeEnv())
	_, err := New().newRunSpec(ctx, runModeOnce)
	if err == nil {
		t.Fatalf("docker 模式应拒绝 work_dir 之外的入口")
	}
	if !strings.Contains(err.Error(), "不在工作目录") {
		t.Errorf("错误信息应说明路径不可见，实际: %v", err)
	}
}

// ---- D4 复核：环境变量在 docker 分支同样能传到容器 ----

// TestRunSpecDockerInlinesRuntimeEnv 校验 WORKERS / UV_THREADPOOL_SIZE 以内联前缀形式
// 出现在命令里且位于可执行文件之前 —— `sh -c "KEY=VAL node ..."` 在容器内同样生效，
// 因此 local 与 docker 走的是同一套环境变量传递机制，无需额外 EnvVars 通道。
func TestRunSpecDockerInlinesRuntimeEnv(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('{}');",
	})
	ctx := withRuntimeEnv(&adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramWorkers:          4,
			paramUVThreadpoolSize: 8,
		},
	}, dockerRuntimeEnv())

	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	cmd := spec.command()
	nodeIdx := strings.Index(cmd, nodeBareName+" ")
	if nodeIdx < 0 {
		t.Fatalf("命令里找不到 node: %s", cmd)
	}
	for _, want := range []string{"WORKERS=4", "WEB_CONCURRENCY=4", "UV_THREADPOOL_SIZE=8"} {
		idx := strings.Index(cmd, want)
		if idx < 0 {
			t.Errorf("命令缺少 %q: %s", want, cmd)
			continue
		}
		if idx > nodeIdx {
			t.Errorf("%q 必须作为命令前缀出现在 node 之前（sh 的 KEY=VAL 语义）: %s", want, cmd)
		}
	}
	// 前缀形式意味着环境变量随命令一起进入容器，不依赖宿主环境。
	for _, kv := range spec.Env {
		if kv[0] == "WORKERS" && kv[1] != "4" {
			t.Errorf("WORKERS 注入值错误: %v", kv)
		}
	}
}

// ---- D2：宿主工具链门禁 ----

// TestHostNodeRequired 校验「是否依赖宿主 node」的判定真值表。
func TestHostNodeRequired(t *testing.T) {
	docker := &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:20-alpine"}
	remote := &adapter.Environment{Kind: adapter.EnvRemote, Host: "10.0.0.1"}
	local := &adapter.Environment{Kind: adapter.EnvLocal}

	cases := []struct {
		name string
		ctx  *adapter.Context
		want bool
	}{
		{"nil ctx（6 个内置 demo 路径）", nil, true},
		{"未配置环境", &adapter.Context{}, true},
		{"runtime=local", withRuntimeEnv(&adapter.Context{}, local), true},
		// 只配了 runtime：build 未配置 ⇒ 构建仍在本机执行，宿主 node 依然必需。
		{"runtime=docker（build 未配置）", withRuntimeEnv(&adapter.Context{}, docker), true},
		{"runtime=remote（build 未配置）", withRuntimeEnv(&adapter.Context{}, remote), true},
		{"runtime=remote + build=remote", withBuildEnv(withRuntimeEnv(&adapter.Context{}, remote), remote), false},
		{"runtime=docker + build=local", withBuildEnv(withRuntimeEnv(&adapter.Context{}, docker), local), true},
		{"runtime=docker + build=docker", withBuildEnv(withRuntimeEnv(&adapter.Context{}, docker), docker), false},
		{"runtime=local + build=docker", withBuildEnv(withRuntimeEnv(&adapter.Context{}, local), docker), true},
	}
	for _, c := range cases {
		if got := hostNodeRequired(c.ctx); got != c.want {
			t.Errorf("[%s] hostNodeRequired = %v，期望 %v", c.name, got, c.want)
		}
	}
}

// ---- D3：serve 模式显式拒绝 ----

// TestStartRejectsDockerRuntime 校验 docker 运行时环境下 Start 返回明确错误。
func TestStartRejectsDockerRuntime(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('{}');",
	})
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
	if !strings.Contains(res.Error, "local") {
		t.Errorf("错误信息应给出改用 local 的出路，实际: %s", res.Error)
	}
}

// TestStartRejectsRemoteRuntime 校验 remote 运行时环境同样被显式拒绝。
func TestStartRejectsRemoteRuntime(t *testing.T) {
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"demo","version":"1.0.0","main":"index.js"}`,
		"index.js":     "console.log('{}');",
	})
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

// ---- 真实容器验证（无 docker / 无 node 镜像时跳过） ----

// dockerNodeImage 返回本机可用的 node 镜像（找不到返回空串）。
func dockerNodeImage(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath(dockerBinForTest()); err != nil {
		return ""
	}
	candidates := []string{
		"docker.1ms.run/library/node:20-alpine",
		"node:20-alpine",
		"docker.1ms.run/library/node:20",
		"node:20",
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

// TestDockerRealRelativeEntryRunsInContainer 用真实容器验证核心契约：
// EnvPath 产出的相对路径可在容器内执行并输出结构化 JSON（含 correctness:true），
// 而同一文件的宿主绝对路径在容器内必然失败。
func TestDockerRealRelativeEntryRunsInContainer(t *testing.T) {
	img := dockerNodeImage(t)
	if img == "" {
		t.Skip("docker 不可用或本机无 node 镜像，跳过真实容器验证")
	}
	dir := newTempProject(t, map[string]string{
		"package.json": `{"name":"docker-demo","version":"1.0.0","main":"index.js","type":"commonjs"}`,
		"index.js": "console.log(JSON.stringify({" +
			"status:'ok',correctness:true," +
			"workers:Number(process.env.WORKERS||0)," +
			"uv:process.env.UV_THREADPOOL_SIZE||''}));",
	})
	ctx := withRuntimeEnv(&adapter.Context{
		WorkDir: dir,
		Configuration: map[string]interface{}{
			paramWorkers:          4,
			paramUVThreadpoolSize: 8,
		},
	}, &adapter.Environment{Kind: adapter.EnvDocker, Image: img})

	spec, err := New().newRunSpec(ctx, runModeOnce)
	if err != nil {
		t.Fatalf("newRunSpec 失败: %v", err)
	}
	// (1) 相对路径 → 容器内可执行。
	out, runErr := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), spec.Dir, spec.command(), 180)
	if runErr != nil {
		t.Fatalf("相对路径应可在容器内执行，实际失败: %v（命令: %s，输出: %s）", runErr, spec.command(), string(out))
	}
	for _, want := range []string{`"correctness":true`, `"workers":4`, `"uv":"8"`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("容器输出缺少 %q（环境变量是否真的传进容器？）: %s", want, string(out))
		}
	}

	// (2) 同一文件的宿主绝对路径 → 容器内必然失败（对照组）。
	absCmd := nodeBareName + " " + shellQuote(spec.Entry)
	out2, runErr2 := adapter.RunSpecified(context.Background(), ctx.RuntimeEnvironment(), spec.Dir, absCmd, 180)
	if runErr2 == nil {
		t.Fatalf("容器内执行宿主绝对路径应失败，实际成功: %s", string(out2))
	}
	if !strings.Contains(string(out2), "Cannot find module") && !strings.Contains(string(out2), "MODULE_NOT_FOUND") {
		t.Errorf("对照组的失败原因应是找不到入口文件，实际: %s", string(out2))
	}
}
