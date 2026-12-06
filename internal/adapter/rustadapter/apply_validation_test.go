package rustadapter

import (
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

// N46 复用用例：rust 本来就有取值校验（类型/区间/枚举 + RUSTFLAGS 字符集），
// 但**未知参数被透传** —— `validateParameter` 对 parameterIndex 里没有的键直接
// return nil。"opt_levl": "3" 被静默接受：Cargo.toml 的 [profile.release] 不会
// 被改写，指标等于基线却报 SUCCESS。

func TestApplyConfiguration_RejectsUndeclaredParameter(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}

	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{"opt_levl": "3"})
	if err != nil {
		t.Fatalf("校验失败不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("未声明参数 opt_levl 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, "opt_levl") {
		t.Fatalf("失败文案必须点名被拒参数，实际 %q", res.Error)
	}
	if !strings.Contains(res.Error, "opt_level") {
		t.Fatalf("失败文案应给出正确写法建议（opt_level），实际 %q", res.Error)
	}
	if _, leaked := ctx.Configuration["opt_levl"]; leaked {
		t.Fatalf("被拒绝的配置不得写入 ctx.Configuration，实际 %v", ctx.Configuration)
	}
}

// TestApplyConfiguration_AcceptsReservedKeys 保证内部运行期键不被误判成未知参数。
func TestApplyConfiguration_AcceptsReservedKeys(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}
	cfg := map[string]interface{}{
		cfgKeyCommand:    "/tmp/target/release/rust-demo",
		cfgKeyBinPath:    "/tmp/target/release/rust-demo",
		cfgKeyCargoToml:  "/tmp/Cargo.toml",
		cfgKeySourceFile: "/tmp/src/main.rs",
		serveTaskIDKey:   "task-n46",
	}
	res, err := a.ApplyConfiguration(ctx, cfg)
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusSuccess {
		t.Fatalf("内部运行期键应被接受，实际 %+v", res)
	}
}

// TestApplyConfiguration_StillRejectsDangerousFlag 保证 RUSTFLAGS 注入校验没有被
// 共享实现削弱（这条规则是语言特有的，必须通过 ExtraCheck 挂上来）。
func TestApplyConfiguration_StillRejectsDangerousFlag(t *testing.T) {
	a := New()
	ctx := &adapter.Context{WorkDir: t.TempDir()}
	res, err := a.ApplyConfiguration(ctx, map[string]interface{}{
		ParamTargetFeatures: "+avx2 $(id)",
	})
	if err != nil {
		t.Fatalf("不应返回执行错误: %v", err)
	}
	if res.Status != adapter.StatusFailed {
		t.Fatalf("含命令注入字符的 target_features 必须被拒绝，实际 %+v", res)
	}
	if !strings.Contains(res.Error, ParamTargetFeatures) {
		t.Fatalf("失败文案应点名参数，实际 %q", res.Error)
	}
}
