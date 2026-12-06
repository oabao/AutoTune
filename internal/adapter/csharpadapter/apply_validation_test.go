package csharpadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复用用例：csharp 本来就有取值校验（类型/区间/枚举），但**未知参数被透传**
// —— `validateParameter` 对 parameterIndex 里没有的键直接 return nil。
// 于是 "gc_servr": true（漏写 e）被静默接受：DOTNET_gcServer 不会被设置，
// 指标等于基线却报 SUCCESS。本文件把这条缝钉住。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"gc_servr": true})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 gc_servr 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "gc_servr") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "gc_server") {
		t.Fatalf("失败文案应给出正确写法建议（gc_server），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["gc_servr"]; leaked {
		t.Fatalf("被拒绝的配置不得写入 ctx.Configuration，实际 %v", ctx.Configuration)
	}
}

// TestApplyConfiguration_AcceptsReservedKeys 保证内部运行期键不被误判成未知参数：
// command / output_dir / app_dll / project_file / source_file / task_id 由平台或
// 适配器自己写入，必须照旧透传。
func TestApplyConfiguration_AcceptsReservedKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}
	cfg := map[string]interface{}{
		cfgKeyCommand:     "/tmp/app/Demo",
		cfgKeyOutputDir:   "/tmp/app",
		cfgKeyAppDLL:      "/tmp/app/Demo.dll",
		cfgKeyProjectFile: "/tmp/Demo.csproj",
		cfgKeySourceFile:  "/tmp/Program.cs",
		serveTaskIDKey:    "task-n46",
	}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("内部运行期键应被接受，实际 %+v", res)
	}
}

// TestApplyConfiguration_AcceptsDeclaredKeys 保证可调参数与负载维度没有被误伤。
func TestApplyConfiguration_AcceptsDeclaredKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}
	cfg := map[string]interface{}{
		ParamGCServer: true,
		ParamWorkers:  8,
		ParamSize:     1000000,
		ParamIterations: 5,
	}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("已声明的键应被接受，实际 %+v", res)
	}
}
