package controlplane

import (
	"testing"

	"rsi-platform/internal/adapter"
)

// TestContextDoesNotAliasRegistry 验证 Registry.Context 不把注册表对象的指针交给任务。
//
// # 为什么必须有这条（埋雷防护）
//
// 历史上 Context() 直接写 `Build: r.buildSpecs[programID], Environments: p.Environments`，
// 于是任务拿到的是**指回注册表的指针**。目前没有任何地方写 ctx.Build.<字段>，所以还没出错；
// 但只要有人为了「给这个任务单独调超时 / 加环境变量」写一句
//
//	ctx.Build.BuildTimeoutSeconds = 120
//	ctx.Environments.Runtime.Env["X"] = "1"
//
// 就会**永久改掉注册表**：该程序之后的所有任务都用被改过的契约，且「重启就好了」的直觉是错的
// （如果被持久化）。这类 bug 只有在「某些任务表现异常」时才会被发现，排查成本极高。
//
// 这条测试用「改任务 ctx → 再看注册表」的方式把约束钉死：拷贝一旦被去掉就会红。
func TestContextDoesNotAliasRegistry(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-alias-test", "")
	if err := reg.RegisterProgram(programDef{ID: "alias-prog", Name: "alias", Language: "JavaScript"}); err != nil {
		t.Fatalf("注册测试程序失败: %v", err)
	}
	reg.SetBuildSpec("alias-prog", &adapter.BuildSpec{
		SourceDir:           "examples/demo",
		BuildCommand:        "make",
		BuildTimeoutSeconds: 300,
		Env:                 &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:22", Env: map[string]string{"A": "1"}},
	})
	reg.SetProgramEnvironments("alias-prog", &adapter.ProgramEnvironments{
		Runtime: &adapter.Environment{Kind: adapter.EnvDocker, Image: "node:22", Env: map[string]string{"R": "1"}},
	})

	ctx := reg.Context("alias-prog")
	if ctx == nil || ctx.Build == nil || ctx.Environments == nil {
		t.Fatalf("Context 应带回 Build 与 Environments：%+v", ctx)
	}

	// 模拟「某个任务想单独调自己的构建契约 / 环境」——这是最自然的下一步需求。
	ctx.Build.BuildTimeoutSeconds = 120
	ctx.Build.Env.Image = "node:18"
	ctx.Build.Env.Env["A"] = "999"
	ctx.Environments.Runtime.Image = "node:18"
	ctx.Environments.Runtime.Env["R"] = "999"
	ctx.Environments.Runtime.Env["NEW"] = "x"

	// 注册表必须原封不动。
	orig := reg.GetBuildSpec("alias-prog")
	if orig == nil {
		t.Fatal("注册表里的 BuildSpec 不应丢失")
	}
	if orig.BuildTimeoutSeconds != 300 {
		t.Fatalf("注册表被任务 ctx 污染：BuildTimeoutSeconds=%d（应为 300）", orig.BuildTimeoutSeconds)
	}
	if orig.Env.Image != "node:22" || orig.Env.Env["A"] != "1" || len(orig.Env.Env) != 1 {
		t.Fatalf("注册表 Build.Env 被污染：%+v", orig.Env)
	}

	envs := reg.ProgramEnvironments("alias-prog")
	if envs == nil || envs.Runtime == nil {
		t.Fatal("注册表里的 Environments 不应丢失")
	}
	if envs.Runtime.Image != "node:22" {
		t.Fatalf("注册表 Runtime.Image 被污染：%s", envs.Runtime.Image)
	}
	if envs.Runtime.Env["R"] != "1" || len(envs.Runtime.Env) != 1 {
		t.Fatalf("注册表 Runtime.Env 被污染：%v", envs.Runtime.Env)
	}
}

// TestProgramDTODoesNotAliasRegistry 验证 programDTO 也不把注册表指针交出去。
//
// DTO 目前只用于序列化，但「只读」靠调用方自觉而非类型保证；某个 handler 顺手改
// dto.BuildSpec 就会回写注册表。这条守住同一个不变量。
func TestProgramDTODoesNotAliasRegistry(t *testing.T) {
	reg := NewRegistry("/tmp/rsi-alias-test", "")
	if err := reg.RegisterProgram(programDef{ID: "alias-prog", Name: "alias", Language: "JavaScript"}); err != nil {
		t.Fatalf("注册测试程序失败: %v", err)
	}
	reg.SetBuildSpec("alias-prog", &adapter.BuildSpec{
		SourceDir:           "examples/demo",
		BuildTimeoutSeconds: 300,
		Env:                 &adapter.Environment{Kind: adapter.EnvDocker, Env: map[string]string{"A": "1"}},
	})

	dto, ok := reg.ProgramInfo("alias-prog")
	if !ok {
		t.Fatal("ProgramInfo 应包含刚注册的程序")
	}
	if dto.BuildSpec == nil {
		t.Fatal("DTO 应带回 BuildSpec")
	}

	dto.BuildSpec.BuildTimeoutSeconds = 120
	dto.BuildSpec.Env.Env["A"] = "999"

	orig := reg.GetBuildSpec("alias-prog")
	if orig.BuildTimeoutSeconds != 300 || orig.Env.Env["A"] != "1" {
		t.Fatalf("注册表被 DTO 污染：timeout=%d env=%v", orig.BuildTimeoutSeconds, orig.Env.Env)
	}
}
