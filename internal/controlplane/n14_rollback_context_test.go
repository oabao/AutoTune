package controlplane

// 本文件是 N14 的验收：回滚 / apply 必须看到**目标程序上下文**。
//
// # 为什么必须有这个用例（而不是「改了签名就算修了」）
//
// 改签名本身不证明任何事：如果测试里传 nil，走的还是旧路径。
// 真正要证明的是「一个**需要 WorkDir 才能回滚**的适配器，经生产调用链能拿到它」。
// 现有 15 个适配器的回滚都只读自己保存的快照，所以它们的测试对一个空上下文
// 完全无感 —— 那正是这个缺陷活了这么久的原因。

import (
	"context"
	"testing"

	"rsi-platform/internal/adapter"
)

// workDirDependentAdapter 模拟「按 WorkDir 定位快照」的适配器。
//
// 它把一个「必须看到目标目录」的约束变成可断言的：看到 ⇒ 回滚成功；
// 看不到 ⇒ 回滚失败并说明原因。真实适配器里（例如读回 runtimeconfig.json 的
// csharp、读回 admin values 的 pulsar）形状与此一致。
type workDirDependentAdapter struct {
	applied  map[string]interface{}
	sawWork  string
	sawPID   string
	sawTask  string
	failures int
}

func (a *workDirDependentAdapter) ApplyConfiguration(ctx *adapter.Context, cfg map[string]interface{}) (*adapter.Result, error) {
	a.sawWork, a.sawPID, a.sawTask = ctx.WorkDir, ctx.ProgramID, ctx.TaskID
	a.applied = map[string]interface{}{}
	for k, v := range cfg {
		a.applied[k] = v
	}
	return adapter.NewSuccessResult(), nil
}

func (a *workDirDependentAdapter) RollbackConfig(ctx *adapter.Context) (*adapter.Result, error) {
	if ctx.WorkDir == "" {
		a.failures++
		return adapter.NewFailedResultWithCause(adapter.SkipCauseEnvironmentNotReady,
			"回滚需要目标工作目录，但上下文里没有 WorkDir"), nil
	}
	return adapter.NewSuccessResult(), nil
}

// TestApplyRunRollbackSeesTargetContext 是主断言：目标上下文真的传到了适配器。
func TestApplyRunRollbackSeesTargetContext(t *testing.T) {
	a := &workDirDependentAdapter{}
	target := &adapter.Context{
		ProgramID: "prog-1",
		TaskID:    "task-1",
		WorkDir:   "/srv/apps/demo",
	}
	rep := ApplyRunRollback(context.Background(), a, target, nil)
	if !rep.Succeeded {
		t.Fatalf("带 WorkDir 的目标上下文回滚应成功，实际失败：%s", rep.Reason)
	}
	if a.failures != 0 {
		t.Fatal("适配器报告「没有 WorkDir」—— 说明目标上下文没有真正传下去")
	}
}

// TestApplyRunRollbackNilTargetIsHonestFailure 是对照组：没给目标上下文时必须失败。
//
// 没有这条，「不管传什么都拼一个非空 WorkDir」的假实现也能通过上面那条 ——
// 而那种实现会在真实环境里回滚到**错误的目录**，比失败更糟。
func TestApplyRunRollbackNilTargetIsHonestFailure(t *testing.T) {
	a := &workDirDependentAdapter{}
	rep := ApplyRunRollback(context.Background(), a, nil, nil)
	if rep.Succeeded {
		t.Fatal("没有目标上下文时不该宣称回滚成功 —— 空目录里的「成功」是假成功")
	}
	if a.failures == 0 {
		t.Fatal("适配器应当被真的调用一次（并自己判失败），而不是被提前短路")
	}
}

// TestApplyRunRollbackDoesNotMutateCallerContext 钉住「拷贝而非透传指针」。
//
// 回滚是清理路径：适配器可能改写 Configuration 把快照写回。若直接传调用方的
// 指针，那次改写会外溢到调用方持有的任务上下文 —— 而调用方随后可能还要用它
// 核对「候选是否被回收干净」。
func TestApplyRunRollbackDoesNotMutateCallerContext(t *testing.T) {
	a := &workDirDependentAdapter{}
	target := &adapter.Context{WorkDir: "/srv/apps/demo", Configuration: map[string]interface{}{"workers": 4}}
	ApplyRunRollback(context.Background(), a, target, nil)
	if len(target.Configuration) != 1 || target.Configuration["workers"] != 4 {
		t.Fatalf("调用方的任务上下文被改动了：%+v", target.Configuration)
	}
	if target.WorkDir != "/srv/apps/demo" {
		t.Fatalf("调用方的 WorkDir 被改动了：%q", target.WorkDir)
	}
}

// TestCloneContextForRollbackCopiesIdentityOnly 钉住拷贝的**边界**。
//
// 拷标识（ProgramID/TaskID/WorkDir/EvalNetwork），不拷候选配置（Configuration）：
// 把旧配置传进回滚，只会诱使适配器拿它当「要恢复成的目标」。
func TestCloneContextForRollbackCopiesIdentityOnly(t *testing.T) {
	src := &adapter.Context{
		ProgramID: "p", TaskID: "t", ProgramVersion: "v1", WorkDir: "/w", EvalNetwork: "net",
		Configuration: map[string]interface{}{"a": 1},
		Environment:   map[string]string{"X": "1"},
	}
	got := adapter.CloneContextForRollback(src)
	for name, pair := range map[string][2]string{
		"ProgramID": {got.ProgramID, "p"}, "TaskID": {got.TaskID, "t"},
		"ProgramVersion": {got.ProgramVersion, "v1"}, "WorkDir": {got.WorkDir, "/w"},
		"EvalNetwork": {got.EvalNetwork, "net"},
	} {
		if pair[0] != pair[1] {
			t.Fatalf("%s 应被拷贝：期望 %q 实际 %q", name, pair[1], pair[0])
		}
	}
	if got.Configuration != nil {
		t.Fatalf("Configuration 不该被拷贝（回滚用适配器自己的快照），实际 %+v", got.Configuration)
	}
	if got.Environment != nil {
		t.Fatalf("Environment 不该被拷贝，实际 %+v", got.Environment)
	}
	// nil 入参必须返回可用上下文（不返回 nil）。
	if c := adapter.CloneContextForRollback(nil); c == nil {
		t.Fatal("nil 入参必须返回非 nil（调用方不该到处判空）")
	}
}
