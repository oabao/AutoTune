package controlplane

import (
	"strings"
	"testing"
)

// 本文件是 ①-A 节点 4（填写并校验外部依赖信息）的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 4
//   「填写并校验外部依赖信息 —— 不足 → NEEDS_USER_INPUT」
//
// 与节点 9/19 的分工（避免职责重叠）：
//
//	节点 4：依赖**契约**是否完整可用、能否建立基本连接
//	节点 9：发现实际依赖调用、拓扑和数据流（可为空）
//	节点 19：容量和稳定工作点验证（无依赖才 SKIPPED）
//
// 少了这条边界，节点 4 会膨胀成「什么都校验」，
// 跑得慢且与节点 9/19 重复；而它真正该做的是尽早拦下「依赖信息都没填全」。

// TestFillDependency_EmptyIsValidWithExplicitAllowNone 验证显式声明无依赖是合法的。
//
// 设计文档 §2 节点 9 允许依赖为空，节点 19 无依赖则跳过。
// 但「显式声明无依赖」和「漏填」必须区分：
// 前者是事实，后者是缺陷。混在一起，漏填的程序会一路跑到节点 19
// 才发现「不知道有没有依赖」，那时已经浪费了 15 个节点的工作。
func TestFillDependency_EmptyIsValidWithExplicitAllowNone(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		AllowNone: true,
	})
	if err != nil {
		t.Fatalf("显式声明无依赖不应报错：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
	if !r.Context().Dependencies.AllowNone {
		t.Error("应记录 AllowNone 声明")
	}
}

// TestFillDependency_MissingInfoIsNeedsUserInput 验证依赖信息不足时返回 NEEDS_USER_INPUT。
//
// 这是设计文档 §2 节点的明确要求，也是最容易做错的地方：
// 用 FAILED 冒充会让前端只显示「执行失败」，用户不知道去填哪张表。
func TestFillDependency_MissingInfoIsNeedsUserInput(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		Dependencies: []DependencySpec{
			// 声明了一个依赖但没给 endpoint
			{ID: "dep1", Kind: "queue", Name: "msg-queue", Required: true},
		},
	})
	// NEEDS_USER_INPUT 不是错误：流程在等人，不是程序出错
	if err != nil {
		t.Fatalf("NEEDS_USER_INPUT 不应产生 error：%v", err)
	}
	if status != NodeStatusNeedsUserInput {
		t.Fatalf("状态应为 NEEDS_USER_INPUT，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeFillDependency)
	if res.Code != CodeNeedsUserInput {
		t.Errorf("错误码应为 %s，实际 %s", CodeNeedsUserInput, res.Code)
	}
	// 原因必须指出缺什么，否则用户不知道补哪个字段
	if !strings.Contains(res.Reason, "endpoint") {
		t.Errorf("原因应指出缺失字段，实际 %q", res.Reason)
	}
}

// TestFillDependency_EmptyWithoutAllowNoneIsNeedsUserInput 验证「既没填也没声明」是缺信息。
//
// 这是「漏填 vs 声明无依赖」的区分点：
//
//	AllowNone=true  且无依赖 → DONE（事实：本程序确实无外部依赖）
//	AllowNone=false 且无依赖 → NEEDS_USER_INPUT（缺陷：到底有没有依赖？）
//
// 不区分的后果：漏填的程序一路跑到节点 19，才发现
// 「不知道有没有依赖」，前面 15 个节点的工作全白做。
func TestFillDependency_EmptyWithoutAllowNoneIsNeedsUserInput(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		// 既不填依赖，也不声明无依赖
		AllowNone: false,
	})
	if err != nil {
		t.Fatalf("NEEDS_USER_INPUT 不应产生 error：%v", err)
	}
	if status != NodeStatusNeedsUserInput {
		t.Fatalf("既未填依赖也未声明无依赖时应为 NEEDS_USER_INPUT，实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeFillDependency)
	if !strings.Contains(res.Reason, "无外部依赖") {
		t.Errorf("原因应提示用户可以去勾选「无外部依赖」，实际 %q", res.Reason)
	}
}

// TestFillDependency_ForbidsPlaintextSecret 验证禁止明文凭证。
//
// 明文一旦落库，会同时出现在数据库、审计日志、前端接口三处，
// 后续任何一处泄露都不可挽回。必须在入口就拒。
func TestFillDependency_ForbidsPlaintextSecret(t *testing.T) {
	cases := []struct {
		name string
		dep  DependencySpec
	}{
		{"endpoint 里带密码", DependencySpec{
			ID: "d1", Kind: "database", Name: "db",
			Endpoint: "postgres://user:secret123@db:5432/app", Required: true,
		}},
		{"endpoint 里带 token 参数", DependencySpec{
			ID: "d2", Kind: "service", Name: "api",
			Endpoint: "http://api.example.com?token=abcdef123456", Required: true,
		}},
		{"metadata 里带明文密码", DependencySpec{
			ID: "d3", Kind: "database", Name: "db2",
			Endpoint: "db:5432", Required: true,
			Metadata: map[string]string{"password": "hunter2"},
		}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := NewAccessRunWithBuiltinNodes()
			registerTestEnvAndBind(t, r)

			status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
				Dependencies: []DependencySpec{c.dep},
			})
			if err == nil {
				t.Fatal("明文凭证应被拒绝")
			}
			if status != NodeStatusFailed {
				t.Errorf("明文凭证应为 FAILED（填错了，可改），实际 %s", status)
			}
		})
	}
}

// TestFillDependency_CredentialRefAllowed 验证只允许引用式凭证。
func TestFillDependency_CredentialRefAllowed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		Dependencies: []DependencySpec{
			{
				ID: "d1", Kind: "database", Name: "db",
				Endpoint: "db.internal:5432", Required: true,
				CredentialRef: "secret://rsi/db-password",
			},
		},
	})
	if err != nil {
		t.Fatalf("引用式凭证应被接受：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
}

// TestFillDependency_OptionalUnreachableIsDegraded 验证可选依赖不可达只降级。
//
// 可选依赖（如可选的监控上报）不通不该阻断整个接入流程，
// 但必须记录 degraded，让后续分析知道「这次少了一份数据」。
func TestFillDependency_OptionalUnreachableIsDegraded(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		Dependencies: []DependencySpec{
			{
				ID: "opt1", Kind: "service", Name: "metrics",
				Endpoint: "127.0.0.1:1", // 不可达端口
				Required: false,
				CheckMode: CheckModeTCP,
			},
		},
		// 用一个必然超时的极短超时
		DialTimeoutMs: 50,
	})
	if err != nil {
		t.Fatalf("可选依赖不可达不应报错：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("可选依赖不可达应为 DONE（降级），实际 %s", status)
	}
	if !r.Context().Dependencies.Degraded {
		t.Error("可选依赖不可达应标记 degraded")
	}
}

// TestFillDependency_RequiredUnreachableIsFailed 验证必需依赖不可达是 FAILED。
//
// 为何是 FAILED 而非 BLOCKED：端口暂时不通可能是网络抖动或服务重启，
// 重试能成。BLOCKED 会让运维以为「必须改配置」。
func TestFillDependency_RequiredUnreachableIsFailed(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		Dependencies: []DependencySpec{
			{
				ID: "req1", Kind: "database", Name: "db",
				Endpoint: "127.0.0.1:1",
				Required: true, CheckMode: CheckModeTCP,
			},
		},
		DialTimeoutMs: 50,
	})
	if err == nil {
		t.Fatal("必需依赖不可达应失败")
	}
	if status != NodeStatusFailed {
		t.Errorf("必需依赖不可达应为 FAILED（可重试），实际 %s", status)
	}
}

// TestFillDependency_SkipsDialWhenNoCheckMode 验证未指定校验方式时不做网络探测。
//
// 为什么：不是所有依赖都能在接入阶段探测（比如只允许运行时访问的队列）。
// 强制探测会把这些合法场景误判为不可达。
// 未指定 CheckMode 时只做契约完整性校验。
func TestFillDependency_SkipsDialWhenNoCheckMode(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnvAndBind(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		Dependencies: []DependencySpec{
			{
				ID: "d1", Kind: "queue", Name: "q",
				Endpoint: "unreachable.internal:6650",
				Required: true,
				// 不指定 CheckMode
			},
		},
	})
	if err != nil {
		t.Fatalf("未指定校验方式时不应探测网络：%v", err)
	}
	if status != NodeStatusDone {
		t.Errorf("状态应为 DONE，实际 %s", status)
	}
}

// TestFillDependency_ManifestHashStable 验证清单 hash 稳定且对内容敏感。
//
// 后续节点 21 要校验 dependency_hash，若顺序不同算出不同 hash，
// 同一份依赖清单会被判成「变了」，契约冻结反复失败。
func TestFillDependency_ManifestHashStable(t *testing.T) {
	depsA := []DependencySpec{
		{ID: "d1", Kind: "queue", Name: "q1", Endpoint: "a:1", Required: true},
		{ID: "d2", Kind: "database", Name: "db", Endpoint: "b:2", Required: true},
	}
	depsB := []DependencySpec{
		{ID: "d2", Kind: "database", Name: "db", Endpoint: "b:2", Required: true},
		{ID: "d1", Kind: "queue", Name: "q1", Endpoint: "a:1", Required: true},
	}

	h1 := ComputeDependencyHash(depsA, false)
	h2 := ComputeDependencyHash(depsB, false)
	if h1 != h2 {
		t.Error("依赖声明顺序不应影响 hash")
	}

	// 改一个端点必须变
	depsC := []DependencySpec{
		{ID: "d1", Kind: "queue", Name: "q1", Endpoint: "a:9999", Required: true},
	}
	if ComputeDependencyHash(depsC, false) == h1 {
		t.Error("端点变化时 hash 应改变")
	}
}

// TestFillDependency_RequiresBindingFirst 验证未绑定 Worker 时不可填依赖。
//
// 顺序理由：依赖探测需要一个执行边界（在哪个 Worker 上探）。
// 未绑定就探测，可能从控制面所在机器发起，那条网络路径与真实执行路径不同，
// 探通了不代表 Worker 上也通。
func TestFillDependency_RequiresBindingFirst(t *testing.T) {
	r := NewAccessRunWithBuiltinNodes()
	// 只登记环境，不绑定
	registerTestEnv(t, r)

	status, err := r.Step(AccessNodeFillDependency, &FillDependencyInput{
		AllowNone: true,
	})
	if err == nil {
		t.Fatal("未绑定 Worker 时不应填依赖")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}
