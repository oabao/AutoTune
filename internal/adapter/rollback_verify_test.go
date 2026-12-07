package adapter

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// 本文件覆盖 N32 P0-2：**回滚核验**下沉到生产路径。
//
// 要证明的核心缺陷（修复前）：
//
//	`RollbackTracker.Rollback` 只做 `if err != nil`。一个适配器返回
//	`Status: success` + `restored_cargo_toml: [...]` 而实际什么都没写回时，
//	平台会把「已恢复被修改的工程文件：<path>」写进面向用户的文案，
//	用户于是相信自己的仓库是干净的 —— 这是「假成功」，比「失败被忽略」更坏：
//	失败至少留一条告警，假成功什么都不留。

// ---------- 夹具 ----------

// lyingRollbackAdapter 模拟「回滚函数报成功、声称恢复了文件，但文件根本没动」。
//
// 这不是凭空构造的坏适配器：路径算错、快照丢了、写到别的目录、写成功但被
// 后续步骤覆盖，都会得到同一个外部表现 —— 每个环节都报成功，文件还是候选内容。
type lyingRollbackAdapter struct {
	Adapter // 内嵌 nil 接口：本文件只走回滚相关路径

	path      string // 被改写的工程文件
	original  string // 实验前内容（核验的期望值）
	verifyHit *int   // 记录核验调用次数（保证「真的核验了」而不是只看返回值）
}

func (l *lyingRollbackAdapter) RollbackConfig(*Context) (*Result, error) {
	// 报成功、声称恢复了文件，但**没有写回任何内容**。
	return &Result{Status: StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         true,
		"restored_cargo_toml": []string{l.path},
	}}, nil
}

// VerifyRolledBack 按事实读回文件比对（这正是核验应该做的事）。
func (l *lyingRollbackAdapter) VerifyRolledBack(context.Context) error {
	if l.verifyHit != nil {
		*l.verifyHit++
	}
	got, err := os.ReadFile(l.path)
	if err != nil {
		return err
	}
	if string(got) != l.original {
		return errors.New("Cargo.toml 内容与实验前不一致（仍是候选内容）")
	}
	return nil
}

// unverifiedRollbackAdapter 有回滚能力、但既无核验能力也未声明无状态变更。
// 它代表当前绝大多数适配器的真实状态。
type unverifiedRollbackAdapter struct{ Adapter }

func (u *unverifiedRollbackAdapter) RollbackConfig(*Context) (*Result, error) {
	return &Result{Status: StatusSuccess, Data: map[string]interface{}{
		"rolled_back":         true,
		"restored_cargo_toml": []string{"/repo/Cargo.toml"},
	}}, nil
}

// verifiedRollbackAdapter 有核验能力且核验通过。
type verifiedRollbackAdapter struct{ Adapter }

func (v *verifiedRollbackAdapter) RollbackConfig(*Context) (*Result, error) {
	return NewSuccessResult(), nil
}
func (v *verifiedRollbackAdapter) VerifyRolledBack(context.Context) error { return nil }

// noopDeclaringAdapter 显式声明「回滚无状态变更、可静态证明」。
type noopDeclaringAdapter struct{ Adapter }

func (n *noopDeclaringAdapter) RollbackConfig(*Context) (*Result, error) {
	return NewSuccessResult(), nil
}
func (n *noopDeclaringAdapter) RollbackConfigIsVerifiableNoop(context.Context) bool { return true }

// failedButCleanAdapter 回滚函数报错，但核验证明环境未被改动（设计表第 2 行）。
type failedButCleanAdapter struct{ Adapter }

func (f *failedButCleanAdapter) RollbackConfig(*Context) (*Result, error) {
	return nil, errors.New("清理侧车备份失败: permission denied")
}
func (f *failedButCleanAdapter) VerifyRolledBack(context.Context) error { return nil }

// failedUnknownAdapter 回滚报错且没有核验能力（设计表第 3 行）。
type failedUnknownAdapter struct{ Adapter }

func (f *failedUnknownAdapter) RollbackConfig(*Context) (*Result, error) {
	return nil, errors.New("restore failed: permission denied")
}

// ---------- 复现测试 ----------

// TestRollbackTracker_ReportedSuccessButFileNotRestored 是本次缺陷的复现测试。
//
// 它分两段：
//
//	① 证明「原语分不出来」：RollbackConfiguration 对同一份「假成功」返回
//	   err == nil、RolledBack == true、RestoredFiles 非空，而磁盘上的文件
//	   仍是候选内容。也就是说**只看原语的话，这个环境与真回滚完全无法区分**
//	   —— 修前的 RollbackTracker 正是只看原语。
//	② 证明「带上核验之后能分出来」：Rollback 的结论是 FAILED_ENV_DIRTY，
//	   资格被剥夺、实例被标记隔离、文案不再只说「已恢复」。
func TestRollbackTracker_ReportedSuccessButFileNotRestored(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "Cargo.toml")
	const original = "[package]\nname = \"demo\"\n"
	const candidate = "[package]\nname = \"demo\"\n\n[profile.release]\nlto = \"fat\"\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatalf("准备工程文件失败: %v", err)
	}
	// 模拟 ApplyConfiguration 已经把候选写进了用户工程。
	if err := os.WriteFile(path, []byte(candidate), 0o644); err != nil {
		t.Fatalf("写入候选配置失败: %v", err)
	}

	verifyHits := 0
	a := &lyingRollbackAdapter{path: path, original: original, verifyHit: &verifyHits}

	// ① 原语视角：一切「成功」。
	out, err := RollbackConfiguration(a, &Context{})
	if err != nil {
		t.Fatalf("适配器报成功时原语不应返回 error: %v", err)
	}
	if !out.Supported || !out.RolledBack || len(out.RestoredFiles) != 1 {
		t.Fatalf("原语应认为「回滚已执行且恢复了 1 个文件」，实际 %+v", out)
	}
	if got, _ := os.ReadFile(path); string(got) != candidate {
		t.Fatalf("复现前提不成立：文件应仍是候选内容，实际\n%s", got)
	}
	t.Log("复现：原语返回 err=nil / rolled_back=true / restored_cargo_toml=[...]，但文件仍是候选内容")

	// ② 核验视角：结论必须是否定的。
	var tr RollbackTracker
	rerr := tr.Rollback(a, &Context{})
	if verifyHits == 0 {
		t.Fatal("回滚报成功后**必须**调用核验（这是本次修复的核心），实际一次都没调")
	}
	as := tr.Last()
	if as.Verdict != RollbackFailedDirty {
		t.Fatalf("结论应为 %s（适配器报成功但环境未恢复），实际 %s", RollbackFailedDirty, as.Verdict)
	}
	if as.Eligible() {
		t.Fatal("「报成功但没恢复」的环境不得具备评价资格")
	}
	if !as.RequiresIsolation {
		t.Fatal("环境仍为候选状态时必须标记隔离该适配器实例")
	}
	// 有证据的脏环境必须让候选循环停下（defer 收尾处忽略返回值，
	// 所以这不会把成功的任务判失败）。
	if rerr == nil {
		t.Fatal("确认环境未恢复时 Rollback 应返回错误，以便候选循环中止")
	}
	if !strings.Contains(rerr.Error(), "未恢复") {
		t.Fatalf("错误文案应指向「核验发现未恢复」，实际 %v", rerr)
	}

	msg := tr.Message()
	if !strings.Contains(msg, "回滚后环境仍为候选状态") {
		t.Fatalf("面向用户的文案必须说明环境仍是候选状态，实际 %q", msg)
	}
}

// TestRollbackTracker_UnverifiedNeverAssumesPass 无核验能力时不得假定通过。
//
// 这一条是「不能假定通过」的直接断言：适配器说回滚成功、也报了恢复的文件，
// 但没有任何人能核对 ⇒ 不具备资格。同时**不**中止候选循环
// （没有证据表明环境脏；若中止，等于把所有无核验能力的适配器一起拒掉）。
func TestRollbackTracker_UnverifiedNeverAssumesPass(t *testing.T) {
	var tr RollbackTracker
	if err := tr.Rollback(&unverifiedRollbackAdapter{}, &Context{}); err != nil {
		t.Fatalf("「未核验」不足以中止实验，Rollback 应返回 nil，实际 %v", err)
	}
	as := tr.Last()
	if as.Verdict != RollbackUnverified {
		t.Fatalf("结论应为 %s，实际 %s", RollbackUnverified, as.Verdict)
	}
	if as.Eligible() {
		t.Fatal("未核验的结果不得假定通过（设计 §7.1：没核对 ≠ 核对通过）")
	}
	if as.RequiresIsolation {
		t.Fatal("「未核验」是能力缺失而非发现污染，不应隔离实例")
	}
	msg := tr.Message()
	if !strings.Contains(msg, "未经状态核对") {
		t.Fatalf("文案必须如实说未经核对，实际 %q", msg)
	}
	// 旧文案仍然保留（适配器确实说自己恢复了），但不再单独出现。
	if !strings.Contains(msg, "已恢复被修改的工程文件") {
		t.Fatalf("适配器自述的事实应保留，实际 %q", msg)
	}
}

// TestRollbackTracker_VerifiedAndNoopAreEligible 核验通过 / 显式声明无变更都具备资格。
func TestRollbackTracker_VerifiedAndNoopAreEligible(t *testing.T) {
	cases := []struct {
		name    string
		adapter Adapter
		want    RollbackVerdict
	}{
		{"核验通过", &verifiedRollbackAdapter{}, RollbackVerified},
		{"显式声明无状态变更", &noopDeclaringAdapter{}, RollbackVerifiedNoop},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var tr RollbackTracker
			if err := tr.Rollback(c.adapter, &Context{}); err != nil {
				t.Fatalf("不应返回错误: %v", err)
			}
			as := tr.Last()
			if as.Verdict != c.want {
				t.Fatalf("结论 = %s，期望 %s", as.Verdict, c.want)
			}
			if !as.Eligible() {
				t.Fatalf("%s 应具备评价资格", c.want)
			}
		})
	}
}

// TestRollbackTracker_FailedButProvablyClean 覆盖设计表第 2 行。
//
// 「回滚报错但核验证明环境未改动」不能中止实验、也不能让用户去手工恢复 ——
// 它恰恰是「一次清理问题不该废掉一批本来有效的数据」那条原则的落地点。
func TestRollbackTracker_FailedButProvablyClean(t *testing.T) {
	var tr RollbackTracker
	if err := tr.Rollback(&failedButCleanAdapter{}, &Context{}); err != nil {
		t.Fatalf("已证明未改动外部状态时不应中止实验，实际 %v", err)
	}
	as := tr.Last()
	if as.Verdict != RollbackFailedNoState {
		t.Fatalf("结论 = %s，期望 %s", as.Verdict, RollbackFailedNoState)
	}
	if !as.Eligible() {
		t.Fatal("证明未改动外部状态 ⇒ 可进有效评价（设计表第 2 行）")
	}
	if as.RequiresIsolation {
		t.Fatal("已证明未改动 ⇒ 不必隔离实例")
	}
	// 文案不得把用户引向「请检查 *.rsi-orig 备份并人工恢复」：
	// 环境是干净的，那是一次没必要的修复。
	if msg := tr.Message(); strings.Contains(msg, "人工恢复") {
		t.Fatalf("已证明干净时不应要求人工恢复，实际 %q", msg)
	}
}

// TestRollbackTracker_FailedUnknownStillAborts 覆盖设计表第 3 行。
func TestRollbackTracker_FailedUnknownStillAborts(t *testing.T) {
	var tr RollbackTracker
	err := tr.Rollback(&failedUnknownAdapter{}, &Context{})
	if err == nil {
		t.Fatal("回滚失败且状态未知时必须返回错误（候选循环要中止）")
	}
	as := tr.Last()
	if as.Verdict != RollbackFailedUnknown {
		t.Fatalf("结论 = %s，期望 %s", as.Verdict, RollbackFailedUnknown)
	}
	if as.Eligible() {
		t.Fatal("状态未知的结果不得具备评价资格")
	}
	if !as.RequiresIsolation {
		t.Fatal("回滚失败且状态未知 ⇒ 必须隔离实例")
	}
	msg := tr.Message()
	for _, want := range []string{"恢复被修改的工程文件失败", "permission denied", ".rsi-orig"} {
		if !strings.Contains(msg, want) {
			t.Errorf("失败文案应包含 %q，实际 %q", want, msg)
		}
	}
}

// TestRollbackTracker_NotAttemptedIsEligible 无回滚能力的适配器具备资格。
//
// 容易写错的一点（曾在实现中出现）：在 `!out.Supported` 处提前 return
// 会让 Last() 退化成零值 ⇒ Eligible=false ⇒ 所有纯参数化适配器的结果
// 都被判不可评价。这里把该行为钉住。
func TestRollbackTracker_NotAttemptedIsEligible(t *testing.T) {
	var tr RollbackTracker
	if err := tr.Rollback(plainAdapter{}, &Context{}); err != nil {
		t.Fatalf("无回滚能力不应报错: %v", err)
	}
	as := tr.Last()
	if as.Verdict != RollbackNotAttempted {
		t.Fatalf("结论 = %s，期望 %s", as.Verdict, RollbackNotAttempted)
	}
	if !as.Eligible() {
		t.Fatal("未改动环境的适配器，其指标应具备评价资格")
	}
	if msg := tr.Message(); msg != "" {
		t.Fatalf("无事可报时不应刷事件，实际 %q", msg)
	}
}

// TestRollbackVerdict_DesignTable 锁定「7 个状态 → 设计表 5 行」的映射。
//
// 这类映射一旦只写在注释里，代码与文档迟早会各自漂移。这里做成断言：
// 任何改动 Verdict / Eligible / DesignRow 的动作都必须同时面对这张表。
func TestRollbackVerdict_DesignTable(t *testing.T) {
	cases := []struct {
		verdict   RollbackVerdict
		row       int
		eligible  bool
		isolation bool // 该结论是否要求隔离（由 AssessRollback 决定，这里仅记录期望）
		why       string
	}{
		{RollbackNotAttempted, 0, true, false, "表外：适配器无回滚能力 ⇒ 环境未被改动"},
		{RollbackVerified, 1, true, false, "表行 1：成功且核验通过"},
		{RollbackVerifiedNoop, 1, true, false, "表行 1 的免核验等价（能力契约声明）"},
		{RollbackFailedNoState, 2, true, false, "表行 2：失败但可证明未改动外部状态"},
		{RollbackFailedUnknown, 3, false, true, "表行 3：失败且状态未知"},
		{RollbackFailedDirty, 4, false, true, "表行 4：失败且确认仍是候选状态"},
		{RollbackUnverified, 0, false, false, "表外：成功但无核验能力 ⇒ 未核对不等于核对通过"},
	}
	for _, c := range cases {
		if got := c.verdict.DesignRow(); got != c.row {
			t.Errorf("%s 的 DesignRow = %d，期望 %d（%s）", c.verdict, got, c.row, c.why)
		}
		if got := c.verdict.Eligible(); got != c.eligible {
			t.Errorf("%s 的 Eligible = %v，期望 %v（%s）", c.verdict, got, c.eligible, c.why)
		}
	}
	// 未知取值必须保守（不具备资格），不能因为「没写到这个 case」而放行。
	var unknown RollbackVerdict = "SOMETHING_NEW"
	if unknown.Eligible() {
		t.Fatal("未知结论必须按「不具备资格」处理")
	}
}

// TestAssessRollback_VerifyErrorOutranksSuccess 核验失败优先于「适配器说成功」。
func TestAssessRollback_VerifyErrorOutranksSuccess(t *testing.T) {
	a := &lyingRollbackAdapter{path: filepath.Join(t.TempDir(), "missing.toml"), original: "x"}
	_, as, err := AssessRollback(a, &Context{})
	if err != nil {
		t.Fatalf("回滚函数本身没报错，不应返回 error: %v", err)
	}
	if as.Verdict != RollbackFailedDirty {
		t.Fatalf("核验失败时结论必须是 %s，实际 %s", RollbackFailedDirty, as.Verdict)
	}
	if !as.RequiresIsolation {
		t.Fatal("核验失败必须要求隔离")
	}
	if as.VerifyErr == "" {
		t.Fatal("核验错误文本必须带出（排障需要知道期望什么、实际什么）")
	}
}

// TestVerifiedNoopReasonStatesItsScope 钉住 N38：声明的**范围**必须出现在结论里。
//
// # 为什么这条必须存在
//
// `RollbackConfigNoopDeclarer` 只证明「配置这一格干净」，不证明 serve 临时文件
// 与源码补丁的清理。若结论文案笼统写成「回滚无状态变更」，读者会以为整个环境
// 都干净 —— 而 php 的真实情况是 `.rsi/` 可能残留、L3 可能改写源码。
//
// 断言方式：文案里必须同时出现「配置」与「不含 serve」这两层限定。
// 只断言「包含 配置」不够：`"回滚已执行（配置无状态变更）"` 这种写法也能通过，
// 但它同样没告诉读者**哪些不算**。所以两层都要，且必须是否定式的那一层。
func TestVerifiedNoopReasonStatesItsScope(t *testing.T) {
	var tr RollbackTracker
	if err := tr.Rollback(&noopDeclaringAdapter{}, &Context{}); err != nil {
		t.Fatalf("不应返回错误: %v", err)
	}
	as := tr.Last()
	if as.Verdict != RollbackVerifiedNoop {
		t.Fatalf("结论 = %s，期望 %s", as.Verdict, RollbackVerifiedNoop)
	}
	for _, want := range []string{"配置回滚", "不含"} {
		if !strings.Contains(as.Reason, want) {
			t.Fatalf("结论必须写明声明范围（缺 %q）：%q\n"+
				"范围：只覆盖本次配置回滚，不含 serve 临时文件与源码补丁的清理", want, as.Reason)
		}
	}
	// 对照：Verified 的文案**不该**出现「配置回滚」限定 ——
	// 它是真核验（读了文件/配置比对），范围是整个被改动的状态，不是只有配置。
	var tr2 RollbackTracker
	if err := tr2.Rollback(&verifiedRollbackAdapter{}, &Context{}); err != nil {
		t.Fatalf("不应返回错误: %v", err)
	}
	if r := tr2.Last().Reason; strings.Contains(r, "不含") {
		t.Fatalf("核验通过的文案不该带「不含…」的免责限定（那是免核验声明才需要的）：%q", r)
	}
}
