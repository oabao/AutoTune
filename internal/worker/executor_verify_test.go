package worker

import (
	"context"
	"errors"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/model"
)

// 本文件覆盖 N32 P0-2 在 **worker 执行层**的落点。
//
// 修前的事实（`executor.go` 的 rollback 函数）：
//
//	st.Attempted = out.Supported
//	st.Succeeded = out.Supported && rerr == nil
//
// 也就是说 worker 带出的「回滚事实」全部来自适配器自述。适配器报 success
// 而实际没恢复时，控制面拿到的就是 {Attempted:true, Succeeded:true}，
// 与真回滚完全无法区分 —— 而控制面正是用这两个字段判「已恢复」的。
//
// 修后：worker 调 adapter.AssessRollback（与 optimizer / agent 同一份判定），
// 把核验结论一并带出（Verified / Verdict），并让「确认脏」进入隔离门禁。

// workerVerifyAdapter 是「报成功但核验不通过」的适配器。
type workerVerifyAdapter struct {
	adapter.Adapter // 内嵌 nil 接口：本文件只走回滚路径

	verifyErr error
}

func (w *workerVerifyAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	// 报成功、声称恢复了文件 —— 这正是最危险的形态。
	return &adapter.Result{Status: adapter.StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         true,
		"restored_cargo_toml": []string{"/repo/Cargo.toml"},
	}}, nil
}

func (w *workerVerifyAdapter) VerifyRolledBack(context.Context) error { return w.verifyErr }

// workerUnverifiedAdapter 有回滚能力但无核验能力（绝大多数适配器的现状）。
type workerUnverifiedAdapter struct{ adapter.Adapter }

func (w *workerUnverifiedAdapter) RollbackConfig(*adapter.Context) (*adapter.Result, error) {
	return &adapter.Result{Status: adapter.StatusSuccess}, nil
}

func newTestExecutor() *Executor {
	return NewExecutor(func(string) (adapter.Adapter, error) { return nil, nil })
}

// TestWorkerRollback_CarriesVerificationResult worker 必须把核验结论带出来。
//
// 三条断言对应三种「Succeeded 相同但含义完全不同」的情形：
//
//	核验通过   ⇒ Verified=true  ⇒ 可以进有效评价
//	无核验能力 ⇒ Verified=false ⇒ 不假定通过
//	核验失败   ⇒ Verified=false + Dirty=true ⇒ 不假定通过 **且隔离实例**
func TestWorkerRollback_CarriesVerificationResult(t *testing.T) {
	ex := newTestExecutor()

	t.Run("核验通过", func(t *testing.T) {
		st := ex.rollback(&workerVerifyAdapter{verifyErr: nil}, &adapter.Context{}, "e1")
		if !st.Attempted || !st.Succeeded {
			t.Fatalf("回滚报成功，Attempted/Succeeded 都应为 true，实际 %+v", st)
		}
		if !st.Verified {
			t.Fatal("核验通过时 Verified 必须为 true")
		}
		if st.Dirty() {
			t.Fatal("核验通过不应判脏")
		}
		if st.Verdict != string(adapter.RollbackVerified) {
			t.Fatalf("Verdict = %q，期望 %q", st.Verdict, adapter.RollbackVerified)
		}
	})

	t.Run("无核验能力", func(t *testing.T) {
		st := ex.rollback(&workerUnverifiedAdapter{}, &adapter.Context{}, "e2")
		if !st.Succeeded {
			t.Fatal("适配器报成功，Succeeded 应为 true（这是适配器侧事实）")
		}
		if st.Verified {
			t.Fatal("无核验能力时 Verified 必须为 false —— 不能假定通过")
		}
		if st.Dirty() {
			t.Fatal("「未核验」不是「确认脏」，不得触发隔离")
		}
	})

	t.Run("核验失败", func(t *testing.T) {
		st := ex.rollback(&workerVerifyAdapter{verifyErr: errors.New("Cargo.toml 仍是候选内容")}, &adapter.Context{}, "e3")
		if !st.Succeeded {
			t.Fatal("适配器仍然报了成功，Succeeded 应保持 true（不许篡改适配器事实）")
		}
		if st.Verified {
			t.Fatal("核验失败时 Verified 必须为 false")
		}
		if !st.Dirty() {
			t.Fatal("核验失败 = 有证据表明环境仍脏，Dirty 必须为 true")
		}
	})
}

// TestRollbackFactPersistenceKeepsVerificationAndDirty
// 「报成功但没恢复」必须能传到隔离门禁 —— 这是修前完全做不到的：
// 那时 Succeeded=true，RollbackRequiresIsolation() 恒为 false。
func TestRollbackFactPersistenceKeepsVerificationAndDirty(t *testing.T) {
	ex := newTestExecutor()
	st := ex.rollback(&workerVerifyAdapter{verifyErr: errors.New("内容与实验前不一致")}, &adapter.Context{}, "e4")

	rec := &model.ExecutionJob{JobID: "j1", ExperimentID: "e4"}
	rec.ApplyRollback(model.RollbackStatusInput{
		Attempted: st.Attempted,
		Succeeded: st.Succeeded,
		Verified:  st.Verified,
		Dirty:     st.Dirty(),
		ErrText:   "核验失败",
	})

	if !rec.RollbackVerified == st.Verified {
		t.Fatalf("落库的 RollbackVerified(=false 期望) 与执行事实不一致: %+v", rec)
	}
	if !rec.RollbackDirty {
		t.Fatal("核验确认脏的事实必须落库（否则实例隔离门禁看不到它）")
	}
	if !rec.RollbackRequiresIsolation() {
		t.Fatal("适配器报成功但核验确认脏 ⇒ 必须要求隔离该实例")
	}
}

// TestRollbackFactUnverifiedDoesNotIsolate 「未核验」不得触发实例隔离。
//
// 与上一条互为对照：若把「没核验」也当隔离条件，所有纯参数化适配器的
// 实例都会被隔离，隔离门禁随即退化成噪音 —— 真正脏的那一次会被淹没。
func TestRollbackFactUnverifiedDoesNotIsolate(t *testing.T) {
	ex := newTestExecutor()
	st := ex.rollback(&workerUnverifiedAdapter{}, &adapter.Context{}, "e5")

	rec := &model.ExecutionJob{JobID: "j2", ExperimentID: "e5"}
	rec.ApplyRollback(model.RollbackStatusInput{
		Attempted: st.Attempted,
		Succeeded: st.Succeeded,
		Verified:  st.Verified,
		Dirty:     st.Dirty(),
	})
	if rec.RollbackVerified {
		t.Fatal("未核验不得落库为已核验")
	}
	if rec.RollbackRequiresIsolation() {
		t.Fatal("「未核验」不应要求隔离实例（能力缺失 ≠ 发现污染）")
	}
}
