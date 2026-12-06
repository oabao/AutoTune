package controlplane

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"rsi-platform/internal/adapter"
	"testing"
)

// 本文件是 **F8 的最小复现**（codex 评审要求：不能只写风险模型）。
//
// # 问题
//
// `RegistryJobSpecSource` 对 SourceType=source 的程序，用 relocateCommand
// **猜测**可执行入口：
//
//	取原 command 的文件名，挂到 <workspace>/bin/<name>
//
// 规则假设「所有工程都把产物放在 <root>/bin/<name>」。而真实工程不这样：
//
//	C# / .NET   dotnet publish -o bin/rsi-publish → <root>/bin/rsi-publish/<AssemblyName>
//	Java        maven → <root>/target/<artifact>-<version>.jar
//	Rust        cargo  → <root>/target/release/<crate-name>
//	Go          go build -o bin/x → <root>/bin/x   ← 只有这个符合假设
//
// # 后果（本文件要证明的）
//
// 猜错时 command 指向一个**不存在的路径**。而工作区里往往会留下
// **上一次**的产物（或注册表里声明的安装目录产物）—— 若那个路径恰好存在，
// 实验会跑在**旧二进制**上，指标看起来完全正常，但与本次候选无关。
//
// 这是执行层最危险的一类缺陷：**没有任何异常信号**。

// TestRelocateCommandOnlyWorksForGoLayout 用真实目录结构证明猜测规则只覆盖 Go 布局。
//
// 不 mock 文件系统：真实建出 C#/Java/Rust 的产物布局，看 relocateCommand
// 猜出来的路径是否存在。
func TestRelocateCommandOnlyWorksForGoLayout(t *testing.T) {
	ws := t.TempDir()

	// 真实产物布局（按各语言工具链的默认输出位置）
	layouts := []struct {
		lang string
		// produced 是构建**真正**产出的可执行文件（相对工作区）
		produced string
		// declared 是 BuildSpec.ContextConfig["command"] 里声明的原路径
		declared string
		// wantGuessWorks 表示 relocateCommand 的猜测是否恰好命中
		wantGuessWorks bool
	}{
		{
			lang: "go", produced: "bin/go-demo", declared: "/opt/build/go-demo/bin/go-demo",
			wantGuessWorks: true,
		},
		{
			lang: "csharp", produced: "bin/rsi-publish/Demo",
			declared: "/opt/build/Demo/bin/rsi-publish/Demo", wantGuessWorks: false,
		},
		{
			lang: "java", produced: "target/app-1.0.0.jar",
			declared: "/opt/build/App/target/app-1.0.0.jar", wantGuessWorks: false,
		},
		{
			lang: "rust", produced: "target/release/app",
			declared: "/opt/build/App/target/release/app", wantGuessWorks: false,
		},
	}

	for _, l := range layouts {
		t.Run(l.lang, func(t *testing.T) {
			// 真实建出产物
			full := filepath.Join(ws, l.produced)
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatalf("建目录: %v", err)
			}
			if err := os.WriteFile(full, []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatalf("写产物: %v", err)
			}

			guess := relocateCommand(l.declared, ws)
			// 去掉工作区前缀，得到相对路径，便于比较
			rel, err := filepath.Rel(ws, guess)
			if err != nil {
				t.Fatalf("Rel: %v", err)
			}

			exists := false
			if _, err := os.Stat(guess); err == nil {
				exists = true
			}

			if l.wantGuessWorks {
				if !exists {
					t.Fatalf("%s：猜测路径 %q 不存在，但本应命中（真实产物在 %q）",
						l.lang, rel, l.produced)
				}
				if rel != l.produced {
					t.Fatalf("%s：猜测 %q ≠ 真实产物 %q", l.lang, rel, l.produced)
				}
				return
			}

			// 非 Go 布局：猜测应当**命不中**
			if exists && rel == l.produced {
				t.Skipf("%s：猜测恰好命中，用例前提失效", l.lang)
			}
			if exists {
				t.Fatalf("%s：猜测路径 %q 存在但**不是**本次产物（真实产物在 %q）"+
					"—— 这正是最危险的情形：跑在一个陈旧/无关的二进制上",
					l.lang, rel, l.produced)
			}
			t.Logf("%s：猜测 %q **不存在**（真实产物在 %q）⇒ 实验会直接失败，不会静默跑错",
				l.lang, rel, l.produced)
		})
	}
}

// TestRelocateCommandSilentlyRunsStaleBinary 是**静默跑错**的完整复现。
//
// 与前一条的区别：前一条证明「猜不中」，这一条证明「猜不中**但旧产物还在**」时的
// 真实后果 —— 实验正常完成、产出指标、**没有任何错误**，只是跑的不是候选。
//
// 用真实 shell 脚本而不是 mock：脚本内容标识「哪一代产物」，
// 运行它并读输出即可确认跑的是哪一个。
func TestRelocateCommandSilentlyRunsStaleBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell 脚本用例仅适用于 unix")
	}
	ws := t.TempDir()

	// 本次候选的真实产物位置（Rust 风格：target/release/app）
	candidateBin := filepath.Join(ws, "target", "release", "app")
	if err := os.MkdirAll(filepath.Dir(candidateBin), 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	// 新版产物：输出 "NEW"
	if err := os.WriteFile(candidateBin, []byte("#!/bin/sh\necho NEW\n"), 0o755); err != nil {
		t.Fatalf("写候选产物: %v", err)
	}

	// **陈旧产物**：上一次实验遗留在 <root>/bin/ 下（relocateCommand 猜的位置）
	staleBin := filepath.Join(ws, "bin", "app")
	if err := os.MkdirAll(filepath.Dir(staleBin), 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	if err := os.WriteFile(staleBin, []byte("#!/bin/sh\necho OLD\n"), 0o755); err != nil {
		t.Fatalf("写陈旧产物: %v", err)
	}

	// relocateCommand 猜出来的路径 = 陈旧产物的位置
	guess := relocateCommand("/opt/build/App/target/release/app", ws)

	out, err := exec.Command(guess).Output()
	if err != nil {
		t.Fatalf("执行猜测路径: %v", err)
	}
	got := string(out)

	if got == "NEW\n" {
		t.Log("猜测恰好命中本次产物")
		return
	}

	// 关键断言：命中的是**陈旧产物**，而且**执行成功**
	if got != "OLD\n" {
		t.Fatalf("输出 = %q，既不是 NEW 也不是 OLD", got)
	}

	// 这条日志**不是断言缺陷可接受**，而是保留「修前会怎样」的现场记录。
	//
	// 修复（PR #125）后 relocateCommand 不再参与生产路径：源码型程序必须
	// 声明 BuildSpec.ExecutablePath，缺声明会在装配阶段报错。所以这条测试
	// 现在的作用是：证明「猜测路径确实会命中陈旧产物」，用来解释为什么
	// 必须禁止猜测；配合 TestResolveExecutableNeverGuesses 一起看。
	t.Logf("【修前现场】猜测路径 %q 执行成功并输出 %q（陈旧产物），"+
		"而本次候选产物在 %q —— 实验会正常完成但跑的不是候选",
		filepath.Join(ws, "bin", "app"), got, candidateBin)
}

// TestResolveExecutableNeverGuesses 是 F8 修复后的**核心断言**。
//
// 修复语义：入口只能来自「构建器自报」或「BuildSpec 声明」，
// 两者都没有**必须报错**，不能按 <ws>/bin/<name> 猜。
//
// 与上一条的关系：上一条证明「猜会命中陈旧产物」，这一条证明「现在不猜了」。
func TestResolveExecutableNeverGuesses(t *testing.T) {
	ws := t.TempDir()

	t.Run("都没给必须报错", func(t *testing.T) {
		if _, err := ResolveExecutable(ws, "", ""); err == nil {
			t.Fatal("构建器与声明都没给入口，却返回了值 —— 说明仍在猜")
		}
	})

	t.Run("构建器自报优先于声明", func(t *testing.T) {
		ref, err := ResolveExecutable(ws, "declared/path/app", "reported/path/app")
		if err != nil {
			t.Fatalf("ResolveExecutable: %v", err)
		}
		if ref.RelPath != "reported/path/app" {
			t.Fatalf("RelPath = %q，期望构建器自报值", ref.RelPath)
		}
		if ref.Origin != ExecutableOriginBuilder {
			t.Fatalf("Origin = %q，期望 builder（构建器真正跑了命令，最权威）", ref.Origin)
		}
	})

	t.Run("只有声明时用声明", func(t *testing.T) {
		ref, err := ResolveExecutable(ws, "target/release/app", "")
		if err != nil {
			t.Fatalf("ResolveExecutable: %v", err)
		}
		if ref.RelPath != "target/release/app" || ref.Origin != ExecutableOriginDeclared {
			t.Fatalf("ref = %+v，期望 declared", ref)
		}
	})

	t.Run("绝对路径被转成相对工作区", func(t *testing.T) {
		ref, err := ResolveExecutable(ws, filepath.Join(ws, "bin", "app"), "")
		if err != nil {
			t.Fatalf("ResolveExecutable: %v", err)
		}
		if ref.RelPath != "bin/app" {
			t.Fatalf("RelPath = %q，期望 bin/app（统一相对形式便于跨机器复算）", ref.RelPath)
		}
	})

	t.Run("越出工作区的路径必须拒绝", func(t *testing.T) {
		if _, err := ResolveExecutable(ws, "../outside/app", ""); err == nil {
			t.Fatal("越界路径被接受：后续归档工作区时该入口会失效，而失效发生在另一次实验里")
		}
		if _, err := ResolveExecutable(ws, "/usr/bin/env", ""); err == nil {
			t.Fatal("工作区外的绝对路径被接受")
		}
	})
}

// TestBuildOutputCarriesExecutable 是修复后的结构断言（原
// TestBuildOutputHasNoExecutableField 已删除 —— 它断言的是「没有字段」，修好就不成立了）。
//
// 复现证明了「下游拿不到入口就只能猜」，所以 BuildOutput 必须有这个字段。
func TestBuildOutputCarriesExecutable(t *testing.T) {
	out := BuildOutput{
		Artifacts: []ArtifactRecord{
			{RelPath: "target/release/app", Hash: "h1", Size: 100},
			{RelPath: "target/release/libapp.so", Hash: "h2", Size: 200},
		},
		BuildHash: "bh",
		Log:       "build ok",
		Executable: &ExecutableRef{
			RelPath: "target/release/app",
			Origin:  ExecutableOriginBuilder,
		},
	}

	if out.Executable == nil {
		t.Fatal("BuildOutput 无法承载可执行入口：下游只能重新猜一遍")
	}
	if out.Executable.RelPath != "target/release/app" {
		t.Fatalf("RelPath = %q", out.Executable.RelPath)
	}
	// 从产物清单**无法**反推出入口：libapp.so 也在里面，Java/C# 更糟
	// （.jar / .dll 都不像可执行文件）。这正是必须有独立字段的理由。
	if len(out.Artifacts) != 2 {
		t.Fatalf("产物数 = %d", len(out.Artifacts))
	}
}

// TestExecuteBuildResolvesExecutable 验证构建阶段真的产出了入口信息。
//
// 这是 F8 的**接线验证**：ResolveExecutable 写了但没人调用，等于 N18 的教训重演。
func TestExecuteBuildResolvesExecutable(t *testing.T) {
	outDir := t.TempDir()
	// 真实产物（C# 布局，正是旧猜测规则命不中的那种）
	bin := filepath.Join(outDir, "bin", "rsi-publish", "Demo")
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		t.Fatalf("建目录: %v", err)
	}
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("写产物: %v", err)
	}

	t.Run("构建器自报入口", func(t *testing.T) {
		b := &stubBuilder{res: &adapter.Result{
			Status: adapter.StatusSuccess,
			Data: map[string]interface{}{
				"artifacts":  []string{"bin/rsi-publish/Demo"},
				"executable": "bin/rsi-publish/Demo",
			},
		}}
		out, err := ExecuteBuild(nil, BuildRequest{
			BuildMode: adapter.BuildModeSource, OutputDir: outDir, SourceType: "source",
		}, b)
		if err != nil {
			t.Fatalf("ExecuteBuild: %v", err)
		}
		if out.Executable == nil || out.Executable.RelPath != "bin/rsi-publish/Demo" {
			t.Fatalf("Executable = %+v，期望 bin/rsi-publish/Demo", out.Executable)
		}
		if out.Executable.Origin != ExecutableOriginBuilder {
			t.Fatalf("Origin = %q，期望 builder", out.Executable.Origin)
		}
	})

	t.Run("源码型无入口必须失败", func(t *testing.T) {
		b := &stubBuilder{res: &adapter.Result{
			Status: adapter.StatusSuccess,
			Data:   map[string]interface{}{"artifacts": []string{"bin/rsi-publish/Demo"}},
		}}
		if _, err := ExecuteBuild(nil, BuildRequest{
			BuildMode: adapter.BuildModeSource, OutputDir: outDir, SourceType: "source",
		}, b); err == nil {
			t.Fatal("源码型程序构建成功但无入口，却未报错：下游只能猜")
		}
	})

	t.Run("声明值生效", func(t *testing.T) {
		b := &stubBuilder{res: &adapter.Result{
			Status: adapter.StatusSuccess,
			Data:   map[string]interface{}{"artifacts": []string{"bin/rsi-publish/Demo"}},
		}}
		out, err := ExecuteBuild(nil, BuildRequest{
			BuildMode: adapter.BuildModeSource, OutputDir: outDir, SourceType: "source",
			DeclaredExecutable: "bin/rsi-publish/Demo",
		}, b)
		if err != nil {
			t.Fatalf("ExecuteBuild: %v", err)
		}
		if out.Executable == nil || out.Executable.Origin != ExecutableOriginDeclared {
			t.Fatalf("Executable = %+v，期望 declared", out.Executable)
		}
	})

	t.Run("非源码型不需要入口", func(t *testing.T) {
		b := &stubBuilder{res: &adapter.Result{
			Status: adapter.StatusSuccess,
			Data:   map[string]interface{}{"artifacts": []string{"bin/rsi-publish/Demo"}},
		}}
		out, err := ExecuteBuild(nil, BuildRequest{
			BuildMode: adapter.BuildModeSource, OutputDir: outDir, SourceType: "binary",
		}, b)
		if err != nil {
			t.Fatalf("binary 型不应因为缺入口而失败: %v", err)
		}
		if out.Executable != nil {
			t.Fatalf("binary 型不该有构建入口，实际 %+v", out.Executable)
		}
	})
}

// stubBuilder 是最小 Builder 实现。
type stubBuilder struct{ res *adapter.Result }

func (s *stubBuilder) Build(ctx context.Context, req BuildRequest) (*adapter.Result, error) {
	return s.res, nil
}
