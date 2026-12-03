package adapter

import "testing"

// TestCloneBuildSpecDoesNotAlias 验证 CloneBuildSpec 产出的是独立副本。
//
// 这条守的是 Registry.Context 的隐患：历史上它把注册表里的 *BuildSpec 直接交给任务 ctx。
// 一旦有人为了「给这个任务单独调超时」写 ctx.Build.BuildTimeoutSeconds = 120，
// 就会永久改掉注册表，之后该程序所有任务都用被改过的契约。拷贝后这类写入只影响副本。
func TestCloneBuildSpecDoesNotAlias(t *testing.T) {
	orig := &BuildSpec{
		SourceDir:           "examples/js-demo",
		BuildCommand:        "npm run build",
		BuildTimeoutSeconds: 300,
		Env: &Environment{
			Kind:   EnvDocker,
			Image:  "node:22",
			Mounts: []EnvMount{{HostPath: "/a", ContainerPath: "/b"}},
			Env:    map[string]string{"A": "1"},
		},
		Checks: []CorrectnessCheck{{Type: "stdout_contains", Name: "c1", Mandatory: true}},
	}

	cp := CloneBuildSpec(orig)
	if cp == nil {
		t.Fatal("CloneBuildSpec 不应返回 nil")
	}
	if cp == orig {
		t.Fatal("必须返回新对象，不能是同一个指针")
	}

	// 改副本的标量字段 → 不影响原对象
	cp.BuildTimeoutSeconds = 120
	cp.BuildCommand = "changed"
	if orig.BuildTimeoutSeconds != 300 || orig.BuildCommand != "npm run build" {
		t.Fatalf("改副本影响到了原对象：%+v", orig)
	}

	// 改副本的嵌套 Env / Mounts / Checks → 不影响原对象
	cp.Env.Image = "node:18"
	cp.Env.Env["A"] = "999"
	cp.Env.Env["B"] = "2"
	cp.Env.Mounts[0].HostPath = "/changed"
	cp.Checks[0].Name = "changed"

	if orig.Env.Image != "node:22" {
		t.Fatalf("Env.Image 被别名污染：%s", orig.Env.Image)
	}
	if orig.Env.Env["A"] != "1" {
		t.Fatalf("Env.Env 被别名污染：%v", orig.Env.Env)
	}
	if len(orig.Env.Env) != 1 {
		t.Fatalf("Env.Env 新增键污染到了原对象：%v", orig.Env.Env)
	}
	if orig.Env.Mounts[0].HostPath != "/a" {
		t.Fatalf("Env.Mounts 被别名污染：%+v", orig.Env.Mounts)
	}
	if orig.Checks[0].Name != "c1" {
		t.Fatalf("Checks 被别名污染：%+v", orig.Checks)
	}
}

// TestCloneEnvironmentsDoesNotAlias 验证 CloneEnvironments 对三个子环境都做了独立拷贝。
//
// 典型触发场景：某个任务想单独给 runtime 加一个环境变量
// → ctx.Environments.Runtime.Env["X"] = ... → 该程序后续所有任务都带上这个变量。
func TestCloneEnvironmentsDoesNotAlias(t *testing.T) {
	orig := &ProgramEnvironments{
		Build:   &Environment{Kind: EnvLocal},
		Runtime: &Environment{Kind: EnvDocker, Image: "node:22", Env: map[string]string{"R": "1"}},
		Client:  &Environment{Kind: EnvLocal},
	}

	cp := CloneEnvironments(orig)
	if cp == nil || cp == orig {
		t.Fatal("必须返回新对象")
	}

	cp.Runtime.Image = "node:18"
	cp.Runtime.Env["R"] = "999"
	cp.Runtime.Env["NEW"] = "x"
	cp.Build.Kind = EnvDocker

	if orig.Runtime.Image != "node:22" {
		t.Fatalf("Runtime.Image 被别名污染：%s", orig.Runtime.Image)
	}
	if orig.Runtime.Env["R"] != "1" || len(orig.Runtime.Env) != 1 {
		t.Fatalf("Runtime.Env 被别名污染：%v", orig.Runtime.Env)
	}
	if orig.Build.Kind != EnvLocal {
		t.Fatalf("Build 被别名污染：%s", orig.Build.Kind)
	}
	if cp.Build == orig.Build || cp.Client == orig.Client {
		t.Fatal("三个子环境都必须是新对象")
	}
}

// TestCloneNilReturnsNil 验证 nil 输入返回 nil（调用方无需额外判空）。
func TestCloneNilReturnsNil(t *testing.T) {
	if CloneBuildSpec(nil) != nil {
		t.Fatal("CloneBuildSpec(nil) 应为 nil")
	}
	if CloneEnvironments(nil) != nil {
		t.Fatal("CloneEnvironments(nil) 应为 nil")
	}
	if CloneEnvironment(nil) != nil {
		t.Fatal("CloneEnvironment(nil) 应为 nil")
	}
}
