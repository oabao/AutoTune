package controlplane

import (
	"errors"
	"testing"
)

// 本文件是「①-A 节点执行器」的 TDD 红灯测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2
//
// 上一 PR 搭好了 24 节点骨架，但所有节点都返回 NOT_IMPLEMENTED。
// 本 PR 引入「执行器注册机制」+ 第一个真实节点（登记程序）。
//
// 为什么先做「执行器机制」而不是直接写节点——
//
// 骨架的 Step() 目前硬编码返回 NOT_IMPLEMENTED。如果每个节点都在 Step 里
// 加 if-else，24 个节点会让那个函数变成 500 行不可维护的巨型 switch。
//
// 改成「注册表 + 统一签名」后：
//   - 每个节点独立实现、独立测试
//   - 未注册的节点仍返回 NOT_IMPLEMENTED（诚实）
//   - 新增节点不用改 Step 本身

// TestNodeExecutorRegistry 钉住：能注册执行器并查到。
func TestNodeExecutorRegistry(t *testing.T) {
	r := newAccessRun()

	called := false
	r.Register(AccessNodeRegisterProgram, func(input *AccessNodeInput) (NodeResult, error) {
		called = true
		return NodeResult{Status: NodeStatusDone}, nil
	})

	state, err := r.Step(AccessNodeRegisterProgram, nil)
	if err != nil {
		t.Fatalf("已注册节点不应报错：%v", err)
	}
	if !called {
		t.Error("执行器应被调用")
	}
	if state != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", state)
	}
}

// TestNodeUnregisteredStillNotImplemented 钉住：未注册的节点仍返回 NOT_IMPLEMENTED。
//
// 这是骨架的诚实性契约：不能因为引入了注册机制，
// 就让未实现的节点静默变成 DONE。
func TestNodeUnregisteredStillNotImplemented(t *testing.T) {
	r := newAccessRun()

	state, err := r.Step(AccessNodeRegisterEnvironment, nil)

	if state != NodeStatusNotImplemented {
		t.Errorf("未注册节点应返回 NOT_IMPLEMENTED，实际 %s", state)
	}
	if err != nil {
		t.Errorf("未实现不是错误，实际 %v", err)
	}
}

// TestNodeExecutorFailurePropagates 钉住：执行器返回错误时状态为 FAILED。
func TestNodeExecutorFailurePropagates(t *testing.T) {
	r := newAccessRun()

	boom := errors.New("构建失败")
	r.Register(AccessNodeDiscoverProgram, func(input *AccessNodeInput) (NodeResult, error) {
		return NodeResult{Status: NodeStatusFailed}, boom
	})

	state, err := r.Step(AccessNodeDiscoverProgram, nil)
	if state != NodeStatusFailed {
		t.Errorf("状态应为 FAILED，实际 %s", state)
	}
	if !errors.Is(err, boom) {
		t.Errorf("错误应原样传出，实际 %v", err)
	}
}

// TestNodeBlockedStopsSubsequent 钉住：节点返回 BLOCKED 后，后续节点不可执行。
//
// 这是 ①-A 最关键的安全约束：缺正确性能力后，后面的冻结、基线、进入进化
// 全部不能跑。否则会在没有正确性验证的前提下"冻结"一份契约。
func TestNodeBlockedStopsSubsequent(t *testing.T) {
	r := newAccessRun()

	r.Register(AccessNodeVerifyCorrectness, func(input *AccessNodeInput) (NodeResult, error) {
		return NodeResult{Status: NodeStatusBlocked, Reason: "缺少正确性能力"},
			errors.New("缺少正确性能力")
	})

	if _, err := r.Step(AccessNodeVerifyCorrectness, nil); err == nil {
		t.Fatal("BLOCKED 应返回错误")
	}

	// 后续节点（冻结、基线、进入进化）都不可执行
	subsequent := []AccessNodeID{
		AccessNodeCheckDepCapacity,
		AccessNodeVerifyRollback,
		AccessNodeVerifyHash,
		AccessNodeFreezeContract,
		AccessNodeCollectBaseline,
		AccessNodeEnterEvolution,
	}
	for _, id := range subsequent {
		if r.CanProceed(id) {
			t.Errorf("%s 应因前序 BLOCKED 而不可执行", id)
		}
	}
}

// TestNodeRegisterProgramValidatesInput 钉住：登记程序节点必须校验输入。
//
// 空名称、空类型不应"注册成功"—— 那会让后续所有节点都在
// 一个没有身份的程序上执行，审计时无法回答"这是哪个程序"。
func TestNodeRegisterProgramValidatesInput(t *testing.T) {
	cases := []struct {
		name  string
		input interface{}
	}{
		{"nil 输入", nil},
		{"空结构", &RegisterProgramInput{}},
		{"缺名称", &RegisterProgramInput{ProgramType: "web_service", SourceType: "git"}},
		{"缺类型", &RegisterProgramInput{Name: "demo", SourceType: "git"}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := runRegisterProgramNode(&AccessNodeInput{Payload: c.input})
			if err == nil {
				t.Errorf("非法输入应返回错误，实际 status=%s", res.Status)
			}
			if res.Status != NodeStatusFailed {
				t.Errorf("非法输入状态应为 FAILED，实际 %s", res.Status)
			}
		})
	}
}

// TestNodeRegisterProgramSuccess 钉住：合法输入返回 DONE 并产出程序 ID。
func TestNodeRegisterProgramSuccess(t *testing.T) {
	out, status, err := runRegisterProgramNodeWithOutput(&AccessNodeInput{Payload: &RegisterProgramInput{
		Name:        "demo-program",
		ProgramType: "web_service",
		SourceType:  "git",
		SourceURL:   "https://example.com/repo.git",
	}})

	if err != nil {
		t.Fatalf("合法输入不应报错：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
	if out == nil || out.ProgramID == "" {
		t.Error("应产出程序 ID")
	}
}

// TestNodeRegisterProgramRequiresSource 钉住：源码类型必须提供源码位置。
//
// 声明 source_type=git 却不给 URL，后续「构建发现」节点无从入手。
// 这类输入必须在登记时就拒掉，不能拖到后面才发现。
func TestNodeRegisterProgramRequiresSource(t *testing.T) {
	_, status, err := runRegisterProgramNodeWithOutput(&AccessNodeInput{Payload: &RegisterProgramInput{
		Name:        "demo",
		ProgramType: "web_service",
		SourceType:  "git",
		// 缺 SourceURL
	}})

	if err == nil {
		t.Error("声明 git 源却不给 URL 应报错")
	}
	if status != NodeStatusFailed {
		t.Errorf("状态应为 FAILED，实际 %s", status)
	}
}
