package adapter

import (
	"strings"
	"testing"
)

// TestProgramEnvironmentsIsolated 覆盖 Isolated() 的全部分支判定。
func TestProgramEnvironmentsIsolated(t *testing.T) {
	dockerA := &Environment{Kind: EnvDocker, Image: "golang:1.22"}
	dockerA2 := &Environment{Kind: EnvDocker, Image: "golang:1.22"}
	dockerB := &Environment{Kind: EnvDocker, Image: "debian:bookworm-slim"}
	localEnv := &Environment{Kind: EnvLocal}
	emptyKind := &Environment{} // Kind 为空视为 local
	remoteEnv := &Environment{Kind: EnvRemote, Host: "10.0.0.1"}

	cases := []struct {
		name string
		envs *ProgramEnvironments
		want bool
	}{
		{"nil 结构体", nil, false},
		{"runtime/client 都为 nil（都走本地）", &ProgramEnvironments{}, false},
		{"runtime/client 都显式 local", &ProgramEnvironments{Runtime: localEnv, Client: localEnv}, false},
		{"runtime 空 Kind + client local（等价 local）", &ProgramEnvironments{Runtime: emptyKind, Client: localEnv}, false},
		{"client 未配置（客户端在平台本地跑）", &ProgramEnvironments{Runtime: dockerA}, true},
		{"runtime 未配置 + client docker（Kind 不同）", &ProgramEnvironments{Client: dockerA}, true},
		{"runtime docker + client local（Kind 不同）", &ProgramEnvironments{Runtime: dockerA, Client: localEnv}, true},
		{"runtime local + client docker（Kind 不同）", &ProgramEnvironments{Runtime: localEnv, Client: dockerA}, true},
		{"runtime docker + client docker 镜像不同", &ProgramEnvironments{Runtime: dockerA, Client: dockerB}, true},
		{"runtime docker + client docker 同镜像（不同对象）", &ProgramEnvironments{Runtime: dockerA, Client: dockerA2}, false},
		{"runtime docker + client docker 同镜像（同一对象）", &ProgramEnvironments{Runtime: dockerA, Client: dockerA}, false},
		{"runtime remote + client docker（Kind 不同）", &ProgramEnvironments{Runtime: remoteEnv, Client: dockerA}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.envs.Isolated(); got != tc.want {
				t.Fatalf("Isolated() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestProgramEnvironmentsIsolationWarning 校验告警文案与 Isolated() 一一对应。
func TestProgramEnvironmentsIsolationWarning(t *testing.T) {
	isolated := &ProgramEnvironments{
		Runtime: &Environment{Kind: EnvDocker, Image: "golang:1.22"},
		Client:  &Environment{Kind: EnvDocker, Image: "debian:bookworm-slim"},
	}
	if w := isolated.IsolationWarning(); w != "" {
		t.Fatalf("已隔离环境不应产生告警，实际: %q", w)
	}

	bothNil := &ProgramEnvironments{}
	w := bothNil.IsolationWarning()
	if w == "" {
		t.Fatal("runtime/client 都未配置时应给出告警")
	}
	if !strings.Contains(w, "同机进程") {
		t.Fatalf("告警应说明「同机进程」，实际: %q", w)
	}

	sameDocker := &ProgramEnvironments{
		Runtime: &Environment{Kind: EnvDocker, Image: "golang:1.22"},
		Client:  &Environment{Kind: EnvDocker, Image: "golang:1.22"},
	}
	w = sameDocker.IsolationWarning()
	if !strings.Contains(w, "同一镜像") || !strings.Contains(w, "golang:1.22") {
		t.Fatalf("同镜像告警应包含镜像名，实际: %q", w)
	}

	localBoth := &ProgramEnvironments{
		Runtime: &Environment{Kind: EnvLocal},
		Client:  &Environment{Kind: EnvLocal},
	}
	w = localBoth.IsolationWarning()
	if !strings.Contains(w, "local") {
		t.Fatalf("同为 local 的告警应提示 local，实际: %q", w)
	}
}

// TestProgramEnvironmentsFor 校验按角色取环境。
func TestProgramEnvironmentsFor(t *testing.T) {
	p := &ProgramEnvironments{
		Build:   &Environment{Kind: EnvDocker, Image: "build-img"},
		Runtime: &Environment{Kind: EnvDocker, Image: "runtime-img"},
		Client:  &Environment{Kind: EnvDocker, Image: "client-img"},
	}
	if env := p.For(RoleBuild); env == nil || env.Image != "build-img" {
		t.Fatalf("RoleBuild 解析错误: %+v", env)
	}
	if env := p.For(RoleRuntime); env == nil || env.Image != "runtime-img" {
		t.Fatalf("RoleRuntime 解析错误: %+v", env)
	}
	if env := p.For(RoleClient); env == nil || env.Image != "client-img" {
		t.Fatalf("RoleClient 解析错误: %+v", env)
	}
	if env := p.For(EnvRole("unknown")); env != nil {
		t.Fatalf("未知角色应返回 nil，实际: %+v", env)
	}
	var nilEnvs *ProgramEnvironments
	if env := nilEnvs.For(RoleBuild); env != nil {
		t.Fatalf("nil 结构体应返回 nil，实际: %+v", env)
	}
}

// TestContextEnvironmentResolution 校验 Context 上三类环境的解析优先级。
func TestContextEnvironmentResolution(t *testing.T) {
	buildEnv := &Environment{Kind: EnvDocker, Image: "build-img"}
	runtimeEnv := &Environment{Kind: EnvDocker, Image: "runtime-img"}
	clientEnv := &Environment{Kind: EnvDocker, Image: "client-img"}

	ctx := &Context{
		Build:        &BuildSpec{Env: buildEnv},
		Environments: &ProgramEnvironments{Build: buildEnv, Runtime: runtimeEnv, Client: clientEnv},
	}
	if got := ctx.BuildEnvironment(); got != buildEnv {
		t.Fatalf("BuildEnvironment 应返回 BuildSpec.Env，实际: %+v", got)
	}
	if got := ctx.RuntimeEnvironment(); got != runtimeEnv {
		t.Fatalf("RuntimeEnvironment 解析错误: %+v", got)
	}
	if got := ctx.ClientEnvironment(); got != clientEnv {
		t.Fatalf("ClientEnvironment 解析错误: %+v", got)
	}
	// 验证环境优先 runtime。
	if got := ctx.ValidationEnvironment(); got != runtimeEnv {
		t.Fatalf("ValidationEnvironment 应优先 runtime，实际: %+v", got)
	}

	// 未配置 Environments 时，验证环境回退到编译环境。
	fallback := &Context{Build: &BuildSpec{Env: buildEnv}}
	if got := fallback.ValidationEnvironment(); got != buildEnv {
		t.Fatalf("ValidationEnvironment 应回退编译环境，实际: %+v", got)
	}

	// 全部未配置 → nil（本地执行，保障 6 个 demo 行为不变）。
	empty := &Context{}
	if empty.BuildEnvironment() != nil || empty.RuntimeEnvironment() != nil ||
		empty.ClientEnvironment() != nil || empty.ValidationEnvironment() != nil {
		t.Fatal("未配置环境时所有解析结果都应为 nil（本地执行）")
	}
}

// TestBuildSpecTimeouts 校验超时字段的默认值回退。
func TestBuildSpecTimeouts(t *testing.T) {
	var nilSpec *BuildSpec
	if got := nilSpec.BuildTimeout(); got != 600 {
		t.Fatalf("nil BuildSpec 构建超时应回退 600，实际 %d", got)
	}
	spec := &BuildSpec{BuildTimeoutSeconds: 120, ValidationTimeoutSeconds: 30}
	if got := spec.BuildTimeout(); got != 120 {
		t.Fatalf("BuildTimeout 期望 120，实际 %d", got)
	}
	if got := spec.TestTimeout(); got != 600 {
		t.Fatalf("未设置时 TestTimeout 应回退 600，实际 %d", got)
	}
	if got := spec.ValidationTimeout(); got != 30 {
		t.Fatalf("ValidationTimeout 期望 30，实际 %d", got)
	}
}

// TestEffectiveBuildTimeoutNilSafe 校验 nil Context / nil Build 下不会 panic 且回退默认超时。
func TestEffectiveBuildTimeoutNilSafe(t *testing.T) {
	if got := EffectiveBuildTimeout(nil); got != 600 {
		t.Fatalf("nil Context 应回退 600，实际 %d", got)
	}
	if got := EffectiveBuildTimeout(&Context{}); got != 600 {
		t.Fatalf("nil Build 应回退 600，实际 %d", got)
	}
	if got := EffectiveBuildTimeout(&Context{Build: &BuildSpec{BuildTimeoutSeconds: 42}}); got != 42 {
		t.Fatalf("期望 42，实际 %d", got)
	}
}
