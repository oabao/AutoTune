package controlplane

import (
	"strings"
	"testing"
	"time"

	"rsi-platform/internal/worker"
)

// 本文件是 ①-A 节点 3（绑定 Agent/Worker/Sandbox）的规格测试。
//
// 核心约束（codex 明确，我认同）：
//
//	绝不能创建第二套「资源占用租约」。
//
// worker.Manager 已有 Assign/RenewLease/ReleaseLease，负责
// CPU/内存扣减与过期回收。节点 3 若自己再记一份资源量，
// 取消时必然出现「释放两遍」或「一遍都没释放」——
// 前者会把可用资源虚增，后者会让 Worker 永久被占满。
//
// 所以节点 3 只做两件事：
//  1. 选一个满足条件的 Worker（这是 controlplane 的调度职责）
//  2. 通过 worker.Manager.Assign 创建真实租约，BindingRecord 只持引用

// newTestWorkerManager 构造一个带若干 Worker 的 manager。
func newTestWorkerManager(t *testing.T) *worker.Manager {
	t.Helper()
	m := worker.NewManager(time.Hour)
	now := time.Now()

	workers := []*worker.Worker{
		{
			ID: "w-small", Status: worker.StatusReady,
			Resources:    worker.Resources{CPUTotal: 2, CPUAvailable: 2, MemoryTotalMB: 2048, MemoryAvailableMB: 2048},
			Capabilities: []string{"build", "bench"},
			Labels:       map[string]string{"zone": "a"},
		},
		{
			ID: "w-big", Status: worker.StatusReady,
			Resources:    worker.Resources{CPUTotal: 16, CPUAvailable: 16, MemoryTotalMB: 32768, MemoryAvailableMB: 32768},
			Capabilities: []string{"build", "bench", "sandbox"},
			Labels:       map[string]string{"zone": "b"},
		},
		{
			ID: "w-offline", Status: worker.StatusOffline,
			Resources:    worker.Resources{CPUTotal: 32, CPUAvailable: 32, MemoryTotalMB: 65536, MemoryAvailableMB: 65536},
			Capabilities: []string{"build", "bench", "sandbox"},
			Labels:       map[string]string{"zone": "a"},
		},
		{
			ID: "w-nocap", Status: worker.StatusReady,
			Resources:    worker.Resources{CPUTotal: 32, CPUAvailable: 32, MemoryTotalMB: 65536, MemoryAvailableMB: 65536},
			Capabilities: []string{"build"}, // 缺 bench
			Labels:       map[string]string{"zone": "a"},
		},
	}
	for _, w := range workers {
		w.WorkerVersion = worker.CurrentWorkerVersion
		w.Capabilities = worker.ExecutorCapabilities(w.Capabilities...)
		w.LastHeartbeat = now
		if err := m.Register(w); err != nil {
			t.Fatalf("注册 %s 失败：%v", w.ID, err)
		}
	}
	return m
}

// registerTestEnv 先跑节点 2，让上下文具备环境指纹。
//
// 节点 3 有前置校验（没有环境指纹就 BLOCKED），这是刻意的：
// 不知道目标环境就选 Worker，可能选到 OS/架构不匹配的机器。
// 所以所有节点 3 的测试都必须先经历节点 2，
// 而不是绕过它直接构造上下文 —— 那样测不出真实链路。
func registerTestEnv(t *testing.T, r *accessRun) {
	t.Helper()
	if _, err := r.Step(AccessNodeRegisterEnvironment, &RegisterEnvironmentInput{
		OS: "linux", Kernel: "6.1.0", MemoryMB: 65536,
		CPU: CPUDescription{Model: "epyc", Arch: "amd64", Logical: 32},
		ResourcePolicy: ResourcePolicy{
			CPU: 16, MemoryMB: 32768, DiskMB: 102400,
			NetworkMode: "bridge", TimeoutSeconds: 1800,
			MaxConcurrency: 8, MaxExperiments: 100, MaxRetries: 3,
		},
	}); err != nil {
		t.Fatalf("登记环境失败：%v", err)
	}
}

// registerTestEnvAndBind 依次跑节点 2、节点 3，让上下文具备环境与绑定。
//
// 节点 4/5 都依赖前序产物，测试必须走完整链路而不是手工构造上下文 ——
// 手工构造会绕过真实校验，测不出「前序缺失时被拦下」这条约束。
func registerTestEnvAndBind(t *testing.T, r *accessRun) {
	t.Helper()
	registerTestEnv(t, r)

	mgr := worker.NewManager(time.Hour)
	now := time.Now()
	if err := mgr.Register(&worker.Worker{
		ID: "w-default", Status: worker.StatusReady, WorkerVersion: worker.CurrentWorkerVersion,
		Resources:     worker.Resources{CPUTotal: 32, CPUAvailable: 32, MemoryTotalMB: 65536, MemoryAvailableMB: 65536},
		Capabilities:  worker.ExecutorCapabilities("build", "bench", "sandbox"),
		Labels:        map[string]string{"zone": "a"},
		LastHeartbeat: now,
	}); err != nil {
		t.Fatalf("注册默认 Worker 失败：%v", err)
	}

	if _, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 4, MemoryMB: 4096, Capabilities: []string{"build"}},
		AccessRunID:  "run_test",
	}); err != nil {
		t.Fatalf("绑定默认 Worker 失败：%v", err)
	}
}

// TestBindAgent_SelectsSatisfyingWorker 验证选中满足资源与能力的 Worker。
func TestBindAgent_SelectsSatisfyingWorker(t *testing.T) {
	mgr := newTestWorkerManager(t)
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)

	status, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager: mgr,
		Requirements: worker.Requirements{
			CPU: 8, MemoryMB: 8192, Capabilities: []string{"build", "bench"},
		},
		AccessRunID: "run_1",
	})
	if err != nil {
		t.Fatalf("节点 3 执行失败：%v", err)
	}
	if status != NodeStatusDone {
		t.Fatalf("状态应为 DONE，实际 %s", status)
	}

	ctx := r.Context()
	if ctx.Binding.WorkerID != "w-big" {
		// w-small 只有 2 核、w-nocap 缺 bench、w-offline 不可用
		t.Errorf("应选中 w-big，实际 %s", ctx.Binding.WorkerID)
	}
	if ctx.Binding.LeaseID == "" {
		t.Error("必须通过 worker.Manager 创建真实租约，不能只记控制面绑定")
	}
}

// TestBindAgent_SkipsOfflineWorker 验证离线 Worker 不会被选中。
//
// w-offline 资源最充足（32 核），但状态是 OFFLINE。
// 只看资源不看状态，会把任务派给死节点，然后等超时才失败。
func TestBindAgent_SkipsOfflineWorker(t *testing.T) {
	mgr := newTestWorkerManager(t)
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)

	// 把 w-big 也下线，此时唯一满足 16 核/32G 的只剩 w-offline
	if err := mgr.SetStatus("w-big", worker.StatusOffline); err != nil {
		t.Fatalf("下线 w-big 失败：%v", err)
	}

	_, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 16, MemoryMB: 32768, Capabilities: []string{"build", "bench", "sandbox"}},
		AccessRunID:  "run_1",
	})
	// 唯一满足资源的是 w-offline，但它 OFFLINE，应失败而不是绑上去
	if err == nil {
		t.Fatal("只应选中离线 Worker 时不该成功")
	}

	// 断言没有绑到 w-offline
	if got := r.Context().Binding.WorkerID; got == "w-offline" {
		t.Error("不应绑定到离线 Worker")
	}

	// 此时在线的 Worker 是 w-small(2核) / w-nocap(缺 bench)，
	// 没有任何一台具备 build+bench+sandbox 全部能力 ——
	// 所以是 BLOCKED（重试无用，需要加 Worker），不是 FAILED。
	if got := r.StateOf(AccessNodeBindAgent); got != NodeStatusBlocked {
		t.Errorf("无在线 Worker 具备所需能力时应为 BLOCKED，实际 %s", got)
	}
}

// TestBindAgent_CapabilityMismatchIsBlocked 验证能力缺失是 BLOCKED 而非 FAILED。
//
// 区别很重要：
//   - FAILED：Worker 忙/资源暂时不够 → 等一下重试能成
//   - BLOCKED：没有任何 Worker 具备所需能力 → 重试一万次也没用，要加 Worker 或改需求
//
// 混用会让运维对着「失败」反复重试，而不去补能力。
func TestBindAgent_CapabilityMismatchIsBlocked(t *testing.T) {
	mgr := newTestWorkerManager(t)
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)

	status, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager: mgr,
		Requirements: worker.Requirements{
			CPU: 1, MemoryMB: 256,
			// 没有任何 Worker 声明这个能力
			Capabilities: []string{"gpu-cuda"},
		},
		AccessRunID: "run_1",
	})
	if err == nil {
		t.Fatal("能力缺失应失败")
	}
	if status != NodeStatusBlocked {
		t.Errorf("能力缺失应为 BLOCKED（重试无用），实际 %s", status)
	}

	res, _ := r.LastResult(AccessNodeBindAgent)
	if res.Code != CodeCapabilityMissing {
		t.Errorf("错误码应为 %s，实际 %s", CodeCapabilityMissing, res.Code)
	}
}

// TestBindAgent_RecordsLeaseReference 验证 BindingRecord 只持租约引用。
//
// 关键：BindingRecord 不重复记录 CPU/内存量。
// 若重复记录，取消时会出现「释放两遍」或「一遍都没释放」。
func TestBindAgent_RecordsLeaseReference(t *testing.T) {
	mgr := newTestWorkerManager(t)
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)

	if _, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 4, MemoryMB: 4096, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	ctx := r.Context()
	// 租约必须真的在 manager 里存在
	leases := mgr.LeasesForWorker(ctx.Binding.WorkerID)
	if len(leases) != 1 {
		t.Fatalf("manager 应有 1 个租约，实际 %d", len(leases))
	}
	if leases[0].LeaseID != ctx.Binding.LeaseID {
		t.Errorf("BindingRecord 的 LeaseID 应指向 manager 中的真实租约：%q vs %q",
			ctx.Binding.LeaseID, leases[0].LeaseID)
	}
	if ctx.Binding.ExpiresAt.IsZero() {
		t.Error("应记录租约过期时间，供恢复时判断是否失效")
	}
}

// TestBindAgent_FirstBindingGenerationIsOne 验证首次绑定 Generation 为 1。
func TestBindAgent_FirstBindingGenerationIsOne(t *testing.T) {
	mgr := newTestWorkerManager(t)
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)

	if _, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 2, MemoryMB: 1024, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	if got := r.Context().Binding.Generation; got != 1 {
		t.Errorf("首次绑定 Generation 应为 1，实际 %d", got)
	}
}

// TestBindAgent_NoDoubleResourceDeduction 验证不会双重扣减资源。
//
// 这是「不做第二套租约」的可执行证明。
//
// 注意 worker.Manager.UpdateResources 本身已有保护：
// 存在租约时忽略 Available 的覆盖（防止心跳把已分配资源冲回来）。
// 所以想模拟「双重扣减」必须**真的再 Assign 一次**，
// 靠 UpdateResources 传参是测不出来的 —— 第一版变异就栽在这里。
func TestBindAgent_NoDoubleResourceDeduction(t *testing.T) {
	mgr := newTestWorkerManager(t)

	before, err := mgr.Get("w-big")
	if err != nil {
		t.Fatalf("取 worker 失败：%v", err)
	}
	beforeCPU := before.Resources.CPUAvailable
	beforeLeases := len(mgr.LeasesForWorker("w-big"))

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)
	if _, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 4, MemoryMB: 4096, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	after, _ := mgr.Get("w-big")
	if got := beforeCPU - after.Resources.CPUAvailable; got != 4 {
		t.Errorf("可用 CPU 应只减少 4（申请量），实际减少 %d（双重扣减）", got)
	}

	// 只应产生 1 个租约
	if got := len(mgr.LeasesForWorker("w-big")) - beforeLeases; got != 1 {
		t.Errorf("一次绑定只应创建 1 个租约，实际 %d 个", got)
	}
}

// TestBindAgent_ConcurrentNotOversell 验证并发绑定不会超卖。
//
// w-small 只有 2 核，同时有两个 2 核请求，只能成一个。
func TestBindAgent_ConcurrentNotOversell(t *testing.T) {
	mgr := newTestWorkerManager(t)

	done := make(chan bool, 2)
	for i := 0; i < 2; i++ {
		go func() {
			r := NewAccessRunWithBuiltinNodes()
			registerTestEnv(t, r)
			_, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
				Manager: mgr,
				// 只要 build 能力；资源要求 2 核，w-small 正好够一份
				Requirements: worker.Requirements{CPU: 2, MemoryMB: 2048, Capabilities: []string{"build"}},
				AccessRunID:  "run_x",
				// 限定 zone=a 才有 w-small 和 w-nocap，避免都跑到 w-big
				Affinity: map[string]string{"zone": "a"},
			})
			done <- err == nil
		}()
	}

	success := 0
	for i := 0; i < 2; i++ {
		if <-done {
			success++
		}
	}
	// w-small(2核) + w-nocap(32核) 都满足 2 核请求，因此两个都能成。
	// 这里真正要断言的是「不会因并发导致资源变成负数」。
	for _, id := range []string{"w-small", "w-nocap"} {
		w, err := mgr.Get(id)
		if err != nil {
			t.Fatalf("取 %s 失败：%v", id, err)
		}
		if w.Resources.CPUAvailable < 0 {
			t.Errorf("%s 可用 CPU 变成负数 %d（超卖）", id, w.Resources.CPUAvailable)
		}
	}
	if success == 0 {
		t.Error("至少应有一个绑定成功")
	}
}

// TestBindAgent_AffinityRespected 验证亲和性标签被尊重。
//
// 测试构造要点（第一版这里写错过，测不出东西）：
//
//	若 zone=b 的 Worker 恰好也是 best-fit 首选，那么「忽略亲和性」
//	和「尊重亲和性」会选到同一台，删掉亲和性过滤测试照样通过。
//
//	所以必须构造「best-fit 会选 zone=b，但亲和性要求 zone=a」的局面：
//	zone=b 的 w-big 资源恰好贴合（4 核），zone=a 的 w-small 只有 2 核。
//	请求 2 核时 best-fit 本会选 w-small……不，仍会选小的。
//
//	更可靠的做法：只留一台 zone=b 的小机器和一台 zone=a 的大机器，
//	请求资源刚好只能被 zone=b 那台贴合满足 —— 于是不看亲和性必选错。
func TestBindAgent_AffinityRespected(t *testing.T) {
	mgr := worker.NewManager(time.Hour)
	now := time.Now()

	// w-b 资源恰好等于请求（best-fit 首选），但 zone=b
	// w-a 资源远超请求（best-fit 次选），zone=a
	for _, w := range []*worker.Worker{
		{
			ID: "w-b", Status: worker.StatusReady,
			Resources:    worker.Resources{CPUTotal: 2, CPUAvailable: 2, MemoryTotalMB: 2048, MemoryAvailableMB: 2048},
			Capabilities: []string{"build"},
			Labels:       map[string]string{"zone": "b"},
		},
		{
			ID: "w-a", Status: worker.StatusReady,
			Resources:    worker.Resources{CPUTotal: 64, CPUAvailable: 64, MemoryTotalMB: 262144, MemoryAvailableMB: 262144},
			Capabilities: []string{"build"},
			Labels:       map[string]string{"zone": "a"},
		},
	} {
		w.WorkerVersion = worker.CurrentWorkerVersion
		w.Capabilities = worker.ExecutorCapabilities(w.Capabilities...)
		w.LastHeartbeat = now
		if err := mgr.Register(w); err != nil {
			t.Fatalf("注册 %s 失败：%v", w.ID, err)
		}
	}

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)
	if _, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 2, MemoryMB: 2048, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
		Affinity:     map[string]string{"zone": "a"},
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}

	// 不检查亲和性的话，best-fit 会选资源最贴合的 w-b（zone=b）
	if got := r.Context().Binding.WorkerID; got != "w-a" {
		t.Errorf("亲和性要求 zone=a，应选 w-a，实际选了 %s", got)
	}
}

// TestBindAgent_StaleLeaseDetected 验证恢复时能发现租约失效。
//
// 场景：进程崩溃后恢复，从库里读回 BindingRecord，
// 但那次绑定的租约早已过期/被回收。此时必须判定绑定失效，
// 不能带着一个不存在的租约继续执行 —— 会以为资源还在，实际已经没了。
func TestBindAgent_StaleLeaseDetected(t *testing.T) {
	mgr := newTestWorkerManager(t)

	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)
	if _, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 2, MemoryMB: 1024, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
	}); err != nil {
		t.Fatalf("执行失败：%v", err)
	}
	ctx := r.Context()

	// 租约还在：应判定有效
	if !BindingLeaseValid(mgr, ctx.Binding) {
		t.Error("租约存在时应判定绑定有效")
	}

	// 释放租约（模拟过期回收）
	if err := mgr.ReleaseLease(ctx.Binding.LeaseID); err != nil {
		t.Fatalf("释放租约失败：%v", err)
	}

	// 租约已不存在：必须判定失效
	if BindingLeaseValid(mgr, ctx.Binding) {
		t.Error("租约已被回收却仍判定有效 —— 会带着不存在的租约继续执行")
	}
}

// TestBindAgent_NoWorkerIsFailedNotBlocked 验证「没 Worker」与「没能力」区分对待。
func TestBindAgent_NoWorkerAtAll(t *testing.T) {
	mgr := worker.NewManager(time.Hour) // 空注册表
	r := NewAccessRunWithBuiltinNodes()
	registerTestEnv(t, r)

	status, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 1, MemoryMB: 128, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
	})
	if err == nil {
		t.Fatal("没有 Worker 时应失败")
	}
	// 一个 Worker 都没有属于「暂时没资源」，可重试
	if status != NodeStatusFailed {
		t.Errorf("无可用 Worker 应为 FAILED（可重试），实际 %s", status)
	}
	res, _ := r.LastResult(AccessNodeBindAgent)
	if !strings.Contains(res.Reason, "Worker") {
		t.Errorf("原因应提示 Worker 相关，实际 %q", res.Reason)
	}
}

// TestBindAgent_RequiresEnvironmentFirst 验证没有环境指纹时不应绑定。
//
// 绑定发生在「已知环境」的前提下：不知道目标环境就选 Worker，
// 可能选到 OS/架构不匹配的机器（同构性是实验结论可比的前提）。
func TestBindAgent_RequiresEnvironmentFirst(t *testing.T) {
	mgr := newTestWorkerManager(t)
	// 刻意不调用 registerTestEnv：本测试就是要验证「缺环境时被拦下」
	r := NewAccessRunWithBuiltinNodes()

	// 跳过节点 2 直接跑节点 3
	status, err := r.Step(AccessNodeBindAgent, &BindAgentInput{
		Manager:      mgr,
		Requirements: worker.Requirements{CPU: 2, MemoryMB: 1024, Capabilities: []string{"build"}},
		AccessRunID:  "run_1",
	})
	if err == nil {
		t.Fatal("未登记环境时不应绑定成功")
	}
	if status != NodeStatusBlocked {
		t.Errorf("前序缺失应为 BLOCKED，实际 %s", status)
	}
}
