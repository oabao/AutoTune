package csharpadapter

import (
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/controlplane"
)

// 本文件守住一条跨包约定（R5）：内置程序 csharp-demo 声明的 BuildCommand
// 必须把产物发布到「适配器默认会去找的那个目录」。
//
// 为什么必须钉住：BuildCommand 与 outputDirOf 分处两个包、两个人维护，
// 一旦不一致，构建本身会成功（dotnet publish 退出码 0），但 locateArtifacts 落空，
// 运行链路会回退到按需 publish —— 轻则白跑一次构建，重则撞上宿主工具链门禁，
// 报出的错误与真实成因（目录不一致）毫无关系，排查成本极高。

// outputArgOf 从 parseTargetOutput 命令里取出 -o / --output 的值（没有则返回空串）。
func outputArgOf(command string) string {
	fields := strings.Fields(command)
	for i, f := range fields {
		switch {
		case f == "-o" || f == "--output":
			if i+1 < len(fields) {
				return fields[i+1]
			}
			return ""
		case strings.HasPrefix(f, "--output="):
			return strings.TrimPrefix(f, "--output=")
		}
	}
	return ""
}

// TestBuiltinCSharpDemoBuildOutputMatchesAdapterDefault 断言两处目录指向同一位置：
// 把 BuildCommand 的 -o 按「相对 work_dir」解析后，必须等于 outputDirOf 的默认值。
func TestBuiltinCSharpDemoBuildOutputMatchesAdapterDefault(t *testing.T) {
	reg := controlplane.NewRegistry(t.TempDir(), "")
	prog, ok := reg.ProgramInfo("csharp-demo")
	if !ok {
		t.Fatalf("内置程序 csharp-demo 不存在")
	}
	spec := prog.BuildSpec
	if spec == nil {
		t.Fatalf("csharp-demo 必须带 BuildSpec（否则平台不知道如何构建）")
	}
	if strings.TrimSpace(spec.SourceDir) == "" {
		t.Fatalf("csharp-demo 的 BuildSpec.SourceDir 不能为空（run 的 work_dir 由它推导）")
	}

	outArg := outputArgOf(spec.BuildCommand)
	if outArg == "" {
		t.Fatalf("BuildCommand 必须用 -o 指定发布目录，实际 %q", spec.BuildCommand)
	}
	if filepath.IsAbs(outArg) {
		t.Fatalf("-o 必须是相对 work_dir 的路径（容器内看不到宿主绝对路径），实际 %q", outArg)
	}

	// BuildCommand 的执行目录就是 buildDir(ctx)（见 publish 的 RunSpecified(..., base, ...)），
	// 因此 -o 的相对值以 buildDir 为基准解析。
	ctx := &adapter.Context{WorkDir: t.TempDir(), Build: spec}
	base := buildDir(ctx)
	if got, want := filepath.Join(base, outArg), outputDirOf(ctx); got != want {
		t.Fatalf("BuildCommand 发布目录 %q 与适配器默认产物目录 %q 不一致（-o=%q）", got, want, outArg)
	}

	// 再把默认值本身的形状钉死：改动任一侧都会让上面或这里变红，逼迫同步修改。
	if want := filepath.Join(base, "bin", "rsi-publish"); outputDirOf(ctx) != want {
		t.Fatalf("适配器默认产物目录 = %q，期望 %q", outputDirOf(ctx), want)
	}
	// 没配 output_dir 时，走的必须是默认值（配置优先级不能被误改）。
	if cfg := configString(configOf(ctx), cfgKeyOutputDir, ""); cfg != "" {
		t.Fatalf("测试上下文不应带 output_dir 配置，实际 %q", cfg)
	}
}
