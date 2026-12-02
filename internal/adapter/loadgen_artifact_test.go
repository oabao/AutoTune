package adapter

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// 本文件覆盖内置压测器产物的选择与完整性校验（T01 收尾）：
//   - 平台匹配成功 → 返回 artifact 且摘要与清单一致；
//   - 摘要不匹配 → **返回 error**（防篡改，绝不静默降级）；
//   - 产物不存在 / 无平台条目 / 无清单 → (nil, nil)（bin/ 不入库，这是常态）；
//   - 清单格式异常（缺字段 / 摘要长度不对）→ error；
//   - docker 客户端：镜像 inspect 失败时按「容器 = linux + 宿主架构」推断；
//   - RunLoadWindow 会把产物只读挂进客户端容器，并把 {{loadgen}} 换成容器内路径。

// writeFakeArtifact 在 dir 里铺一个假产物 + 清单，返回产物路径与摘要。
//
// 清单严格按 `shasum -a 256` 格式（摘要 + 两个空格 + 带 bin/ 前缀的路径），
// 与 make build-loadgen 的真实产出保持一致。
func writeFakeArtifact(t *testing.T, dir, name string, content []byte) (artifactPath string, digest string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("创建产物目录失败: %v", err)
	}
	artifactPath = filepath.Join(dir, name)
	if err := os.WriteFile(artifactPath, content, 0o755); err != nil {
		t.Fatalf("写入假产物失败: %v", err)
	}
	sum := sha256.Sum256(content)
	digest = hex.EncodeToString(sum[:])
	manifest := digest + "  bin/" + name + "\n"
	if err := os.WriteFile(filepath.Join(dir, LoadgenManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatalf("写入清单失败: %v", err)
	}
	return artifactPath, digest
}

// currentPlatformName 返回「按宿主平台」的产物文件名（local 客户端）。
func currentPlatformName() string {
	return LoadgenArtifactPrefix + runtime.GOOS + "_" + runtime.GOARCH
}

// TestResolveLoadgenArtifactSuccess 校验平台匹配 + 摘要一致。
func TestResolveLoadgenArtifactSuccess(t *testing.T) {
	dir := t.TempDir()
	name := currentPlatformName()
	want, digest := writeFakeArtifact(t, dir, name, []byte("fake-loadgen-binary"))

	artifact, err := resolveLoadgenArtifact(runtime.GOOS, runtime.GOARCH, []string{dir})
	if err != nil {
		t.Fatalf("应解析成功，实际错误: %v", err)
	}
	if artifact == nil {
		t.Fatalf("应返回产物，实际 nil")
	}
	if artifact.Path != want {
		t.Fatalf("Path = %q，期望 %q", artifact.Path, want)
	}
	if artifact.Name != name {
		t.Fatalf("Name = %q，期望 %q", artifact.Name, name)
	}
	if !strings.EqualFold(artifact.SHA256, digest) {
		t.Fatalf("SHA256 = %q，期望 %q", artifact.SHA256, digest)
	}

	// 传相对根目录时，Path 仍必须是绝对路径（docker -v 的挂载源不能是相对路径，
	// 否则 docker 会把它当成卷名）。
	cwd, cwdErr := os.Getwd()
	if cwdErr != nil {
		t.Fatalf("取工作目录失败: %v", cwdErr)
	}
	relativeRoot, relErr := filepath.Rel(cwd, dir)
	if relErr != nil {
		t.Fatalf("计算相对路径失败: %v", relErr)
	}
	relativeArtifact, err := resolveLoadgenArtifact(runtime.GOOS, runtime.GOARCH, []string{relativeRoot})
	if err != nil || relativeArtifact == nil {
		t.Fatalf("相对根目录也应解析成功，实际: (%+v,%v)", relativeArtifact, err)
	}
	if !filepath.IsAbs(relativeArtifact.Path) {
		t.Fatalf("产物 Path 必须是绝对路径（挂载源），实际: %q", relativeArtifact.Path)
	}
}

// TestResolveLoadgenArtifactHashMismatch 校验摘要不一致必须报错（防篡改，不降级）。
func TestResolveLoadgenArtifactHashMismatch(t *testing.T) {
	dir := t.TempDir()
	name := currentPlatformName()
	writeFakeArtifact(t, dir, name, []byte("original"))
	// 篡改产物（清单保持原样）。
	if err := os.WriteFile(filepath.Join(dir, name), []byte("tampered"), 0o755); err != nil {
		t.Fatalf("篡改产物失败: %v", err)
	}
	_, err := resolveLoadgenArtifact(runtime.GOOS, runtime.GOARCH, []string{dir})
	if err == nil {
		t.Fatalf("摘要不匹配必须返回错误（否则被替换的产物会静默生效）")
	}
	if !strings.Contains(err.Error(), "sha256") || !strings.Contains(err.Error(), "build-loadgen") {
		t.Fatalf("错误信息应说明是摘要问题并给出修法，实际: %v", err)
	}
}

// TestResolveLoadgenArtifactMissingFile 校验「清单有、文件没有」→ (nil, nil)。
func TestResolveLoadgenArtifactMissingFile(t *testing.T) {
	dir := t.TempDir()
	name := currentPlatformName()
	artifactPath, digest := writeFakeArtifact(t, dir, name, []byte("x"))
	if err := os.Remove(artifactPath); err != nil {
		t.Fatalf("删除产物失败: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, LoadgenManifestName),
		[]byte(digest+"  bin/"+name+"\n"), 0o644); err != nil {
		t.Fatalf("写入清单失败: %v", err)
	}
	artifact, err := resolveLoadgenArtifact(runtime.GOOS, runtime.GOARCH, []string{dir})
	if err != nil {
		t.Fatalf("缺文件不应报错（bin/ 不入库），实际: %v", err)
	}
	if artifact != nil {
		t.Fatalf("缺文件应返回 (nil,nil) 触发降级，实际: %+v", artifact)
	}
}

// TestResolveLoadgenArtifactNoManifest 校验没有清单时 → (nil, nil)（全新 clone 的常态）。
func TestResolveLoadgenArtifactNoManifest(t *testing.T) {
	artifact, err := resolveLoadgenArtifact(runtime.GOOS, runtime.GOARCH, []string{t.TempDir()})
	if err != nil || artifact != nil {
		t.Fatalf("无清单应返回 (nil,nil)，实际: (%+v,%v)", artifact, err)
	}
}

// TestResolveLoadgenArtifactPlatformMissing 校验无对应平台产物（如 darwin/amd64）→ (nil, nil)。
func TestResolveLoadgenArtifactPlatformMissing(t *testing.T) {
	dir := t.TempDir()
	// 只铺 linux_arm64，然后请求 darwin/amd64。
	writeFakeArtifact(t, dir, LoadgenArtifactPrefix+"linux_arm64", []byte("x"))
	artifact, err := resolveLoadgenArtifact("darwin", "amd64", []string{dir})
	if err != nil {
		t.Fatalf("平台缺失不应报错（应降级），实际: %v", err)
	}
	if artifact != nil {
		t.Fatalf("平台缺失应返回 (nil,nil)，实际: %+v", artifact)
	}
}

// TestParseLoadgenManifestRejectsBrokenLines 校验清单格式异常必须报错。
func TestParseLoadgenManifestRejectsBrokenLines(t *testing.T) {
	valid := strings.Repeat("a", sha256HexLen)
	cases := []struct {
		name string
		text string
	}{
		{name: "缺少路径字段", text: valid + "\n"},
		{name: "摘要长度不对", text: "abc  bin/rsi-loadgen-linux_amd64\n"},
		{name: "摘要非十六进制", text: strings.Repeat("z", sha256HexLen) + "  bin/rsi-loadgen-linux_amd64\n"},
		{name: "空清单", text: "\n\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseLoadgenManifest(tc.text); err == nil {
				t.Fatalf("格式异常应报错（静默跳过会让「清单被截断」表现为悄悄降级）")
			}
		})
	}
}

// TestParseLoadgenManifestAcceptsShasumFormats 校验 shasum 的两种路径写法与 CRLF。
func TestParseLoadgenManifestAcceptsShasumFormats(t *testing.T) {
	digest := strings.Repeat("b", sha256HexLen)
	text := digest + "  bin/rsi-loadgen-linux_amd64\r\n" +
		digest + " *bin/rsi-loadgen-linux_arm64\n"
	hashes, err := parseLoadgenManifest(text)
	if err != nil {
		t.Fatalf("应解析成功，实际错误: %v", err)
	}
	for _, name := range []string{"rsi-loadgen-linux_amd64", "rsi-loadgen-linux_arm64"} {
		if hashes[name] != digest {
			t.Fatalf("%s 的摘要应为 %s，实际: %q", name, digest, hashes[name])
		}
	}
}

// TestLoadgenPlatformDockerFallsBackToLinux 校验 docker 客户端在镜像平台读不到时
// 按「容器 = linux + 宿主架构」推断（不能拿宿主 GOOS=darwin 去选产物）。
func TestLoadgenPlatformDockerFallsBackToLinux(t *testing.T) {
	// 假 docker：image inspect 失败。
	writeFakeDocker(t, "#!/bin/sh\necho 'Error: No such image' >&2\nexit 1\n")
	goos, goarch := loadgenPlatform(&Environment{Kind: EnvDocker, Image: "alpine:3"})
	if goos != "linux" {
		t.Fatalf("docker 客户端应推断为 linux 平台，实际: %q", goos)
	}
	if goarch != runtime.GOARCH {
		t.Fatalf("架构应随宿主，实际: %q（宿主 %q）", goarch, runtime.GOARCH)
	}
}

// TestLoadgenPlatformDockerUsesImagePlatform 校验镜像平台可读时以镜像为准。
func TestLoadgenPlatformDockerUsesImagePlatform(t *testing.T) {
	writeFakeDocker(t, "#!/bin/sh\necho 'linux/amd64'\nexit 0\n")
	goos, goarch := loadgenPlatform(&Environment{Kind: EnvDocker, Image: "alpine:3"})
	if goos != "linux" || goarch != "amd64" {
		t.Fatalf("应以镜像平台为准，实际: %q/%q", goos, goarch)
	}
}

// TestLoadgenPlatformLocalUsesHost 校验 local 客户端用宿主平台。
func TestLoadgenPlatformLocalUsesHost(t *testing.T) {
	goos, goarch := loadgenPlatform(nil)
	if goos != runtime.GOOS || goarch != runtime.GOARCH {
		t.Fatalf("local 客户端应用宿主平台，实际: %q/%q", goos, goarch)
	}
}

// TestResolveLoadgenUsesDirEnv 校验 RSI_LOADGEN_DIR 生效（设置后只搜该目录）。
func TestResolveLoadgenUsesDirEnv(t *testing.T) {
	dir := t.TempDir()
	writeFakeArtifact(t, dir, currentPlatformName(), []byte("fake"))
	t.Setenv(LoadgenDirEnv, dir)
	artifact, err := ResolveLoadgen(nil)
	if err != nil {
		t.Fatalf("应解析成功，实际错误: %v", err)
	}
	if artifact == nil || artifact.Path != filepath.Join(dir, currentPlatformName()) {
		t.Fatalf("应命中 RSI_LOADGEN_DIR 下的产物，实际: %+v", artifact)
	}
}

// TestArtifactMountAndCommand 校验挂载点与命令口径（docker → 容器内路径，local → 宿主路径）。
func TestArtifactMountAndCommand(t *testing.T) {
	artifact := &LoadgenArtifact{Path: "/host/bin/rsi-loadgen-linux_arm64", Name: "rsi-loadgen-linux_arm64"}
	mount := artifact.Mount()
	if mount.ContainerPath != LoadgenContainerPath || !mount.ReadOnly || mount.HostPath != artifact.Path {
		t.Fatalf("挂载应为只读 + 固定挂载点，实际: %+v", mount)
	}
	if got := artifact.CommandFor(&Environment{Kind: EnvDocker}); got != LoadgenContainerPath {
		t.Fatalf("docker 客户端应使用容器内路径，实际: %q", got)
	}
	if got := artifact.CommandFor(nil); got != artifact.Path {
		t.Fatalf("local 客户端应使用宿主路径，实际: %q", got)
	}
	var nilArtifact *LoadgenArtifact
	if nilArtifact.CommandFor(nil) != "" || nilArtifact.Mount() != (EnvMount{}) {
		t.Fatalf("nil 产物应安全返回零值")
	}
}

// TestRunLoadWindowInjectsArtifactMount 是端到端断言：
// 有产物时 docker run 必须既带只读挂载，又把 {{loadgen}} 换成了挂载点。
func TestRunLoadWindowInjectsArtifactMount(t *testing.T) {
	logPath, _ := installFakeEvalDocker(t)
	dir := t.TempDir()
	// 假 docker 的 image inspect 不返回平台 → 回落 linux/<宿主架构>。
	artifactName := LoadgenArtifactPrefix + "linux_" + runtime.GOARCH
	artifactPath, _ := writeFakeArtifact(t, dir, artifactName, []byte("fake-loadgen"))
	t.Setenv(LoadgenDirEnv, dir)

	_, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		Env:             &Environment{Kind: EnvDocker, Image: "alpine:3", WorkDir: "/rsi/work"},
		WorkDir:         t.TempDir(),
		Plan:            &LoadPlan{Command: "{{loadgen}} -url {{target}} -duration 1", Protocol: LoadProtocolV1, Timeout: 5 * time.Second},
		Target:          LoadTarget{BaseURL: "http://rsi-serve-x:8080"},
		NetworkOverride: "rsi-eval-task-x",
	})
	if err == nil || !errors.Is(err, ErrLoadProtocol) {
		t.Fatalf("假 docker 不输出协议行，应得到 ErrLoadProtocol，实际: %v", err)
	}
	runs := callsContaining(t, logPath, "run --rm")
	if len(runs) != 1 {
		t.Fatalf("应只发起一次 docker run，实际: %v", suggestsCalls(t, logPath))
	}
	wantMount := "-v " + artifactPath + ":" + LoadgenContainerPath + ":ro"
	if !strings.Contains(runs[0], wantMount) {
		t.Fatalf("必须把产物只读挂进容器（%s），实际: %s", wantMount, runs[0])
	}
	if !strings.Contains(runs[0], LoadgenContainerPath+" -url") {
		t.Fatalf("{{loadgen}} 应替换为容器内挂载点，实际: %s", runs[0])
	}
	if strings.Contains(runs[0], "{{loadgen}}") {
		t.Fatalf("占位符必须全部替换，实际: %s", runs[0])
	}
}

// TestRunLoadWindowFallsBackWithoutArtifact 校验无产物时降级却仍能跑（不误判失败）。
func TestRunLoadWindowFallsBackWithoutArtifact(t *testing.T) {
	installFakeEvalDocker(t)
	dir := t.TempDir()
	argsLog := filepath.Join(dir, "args.log")
	loadgen := filepath.Join(dir, "own-loadgen")
	if err := os.WriteFile(loadgen, []byte(`#!/bin/sh
printf '%s\n' "$*" > "`+argsLog+`"
printf '%s\n' 'RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":1,"requests":7,"errors":0,"throughput":7,"error_rate":0,"latency_ms":{"mean":1}}'
`), 0o755); err != nil {
		t.Fatalf("写入自带压测器失败: %v", err)
	}
	t.Setenv(LoadgenDirEnv, t.TempDir()) // 无产物
	t.Setenv("RSI_LOADGEN_BIN", loadgen) // 降级到用户提供的可执行文件

	report, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir: dir,
		Plan:    &LoadPlan{Command: "{{loadgen}} -url {{target}}", Protocol: LoadProtocolV1},
		Target:  LoadTarget{BaseURL: "http://127.0.0.1:8080"},
	})
	if err != nil {
		t.Fatalf("无产物应降级而不是失败，实际: %v", err)
	}
	if report.Requests != 7 {
		t.Fatalf("应解析出降级客户端的载荷，实际: %+v", report)
	}
}

// timeoutSpyExecutor 记录 RunLoadWindow 实际传给执行层的 ExecRequest，并回放一份合法协议输出。
//
// 为什么要这层探针：超时推导如果只测纯函数，无法证明「推导出来的值真的交到了执行层」，
// 而「算对但没用」在执行层看来与「没算」完全一样。
type timeoutSpyExecutor struct {
	timeout time.Duration
	command string
	env     *Environment
	calls   int
	output  string
}

// Kind 实现 Executor。
func (e *timeoutSpyExecutor) Kind() EnvKind { return EnvDocker }

// Exec 实现 Executor：记录请求并回放协议行。
func (e *timeoutSpyExecutor) Exec(_ context.Context, req ExecRequest) (*ExecResult, error) {
	e.calls++
	e.timeout = req.Timeout
	e.command = req.Command
	e.env = req.Env
	output := e.output
	if output == "" {
		output = "loadgen: done\n" +
			`RSI_LOAD_RESULT:{"schema":"rsi.load.v1","window_seconds":10,"requests":10,"errors":0,` +
			`"throughput":1,"error_rate":0,"latency_ms":{"mean":1}}` + "\n"
	}
	return &ExecResult{Output: []byte(output), ExitCode: 0}, nil
}

// installTimeoutSpy 安装探针执行器，测试结束自动还原。
func installTimeoutSpy(t *testing.T) *timeoutSpyExecutor {
	t.Helper()
	spy := &timeoutSpyExecutor{}
	restore := loadWindowExecutor
	loadWindowExecutor = spy
	t.Cleanup(func() { loadWindowExecutor = restore })
	return spy
}

// TestLoadWindowTimeoutFor 校验推导公式本身（含「严格按公式、不再抬到 2min」）。
func TestLoadWindowTimeoutFor(t *testing.T) {
	cases := []struct {
		duration int
		want     time.Duration
		why      string
	}{
		{duration: 0, want: 2 * time.Minute, why: "未声明时长 → 2min 兜底"},
		{duration: -5, want: 2 * time.Minute, why: "非法时长同样兜底"},
		{duration: 10, want: 60 * time.Second, why: "10*3+30=60s（不得抬到 2min）"},
		{duration: 8, want: 54 * time.Second, why: "8*3+30=54s"},
		{duration: 300, want: 930 * time.Second, why: "300*3+30=930s"},
	}
	for _, tc := range cases {
		if got := loadWindowTimeoutFor(tc.duration); got != tc.want {
			t.Fatalf("loadWindowTimeoutFor(%d) = %s，期望 %s（%s）", tc.duration, got, tc.want, tc.why)
		}
	}
}

// TestRunLoadWindowDurationDerivesTimeout 是语义级断言：
// DurationSeconds=10 + Plan.Timeout=0 → 实际交给执行层的超时约 60s。
func TestRunLoadWindowDurationDerivesTimeout(t *testing.T) {
	spy := installTimeoutSpy(t)
	t.Setenv(LoadgenDirEnv, t.TempDir())

	report, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir:         t.TempDir(),
		DurationSeconds: 10,
		Plan:            &LoadPlan{Command: "rsi-loadgen -url {{target}} -duration 10", Protocol: LoadProtocolV1},
		Target:          LoadTarget{BaseURL: "http://127.0.0.1:8080"},
	})
	if err != nil {
		t.Fatalf("窗口应成功（探针回放合法协议行），实际: %v", err)
	}
	if report.Requests != 10 {
		t.Fatalf("应解析出探针的载荷，实际: %+v", report)
	}
	if spy.calls != 1 {
		t.Fatalf("应只调用执行层一次，实际: %d", spy.calls)
	}
	const want = 60 * time.Second
	if diff := spy.timeout - want; diff > time.Second || diff < -time.Second {
		t.Fatalf("DurationSeconds=10 应推导出 ~%s 的超时，实际传给执行层: %s", want, spy.timeout)
	}
}

// TestRunLoadWindowTimeoutPrecedence 校验优先级与兜底：
// Plan.Timeout > 0 时以驱动声明为准；DurationSeconds 缺失时用 2min。
func TestRunLoadWindowTimeoutPrecedence(t *testing.T) {
	t.Setenv(LoadgenDirEnv, t.TempDir())
	spy := installTimeoutSpy(t)

	// 驱动显式声明超时 → 原样使用，不被 Duration 覆盖。
	if _, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir:         t.TempDir(),
		DurationSeconds: 10,
		Plan:            &LoadPlan{Command: "rsi-loadgen -url {{target}}", Protocol: LoadProtocolV1, Timeout: 7 * time.Second},
		Target:          LoadTarget{BaseURL: "http://127.0.0.1:8080"},
	}); err != nil {
		t.Fatalf("窗口应成功，实际: %v", err)
	}
	if spy.timeout != 7*time.Second {
		t.Fatalf("Plan.Timeout 应优先，实际: %s", spy.timeout)
	}

	// 两个都没声明 → 2min 兜底。
	if _, err := RunLoadWindow(context.Background(), LoadWindowRequest{
		WorkDir: t.TempDir(),
		Plan:    &LoadPlan{Command: "rsi-loadgen -url {{target}}", Protocol: LoadProtocolV1},
		Target:  LoadTarget{BaseURL: "http://127.0.0.1:8080"},
	}); err != nil {
		t.Fatalf("窗口应成功，实际: %v", err)
	}
	if spy.timeout != 2*time.Minute {
		t.Fatalf("未声明时长应兜底 2min，实际: %s", spy.timeout)
	}
}
