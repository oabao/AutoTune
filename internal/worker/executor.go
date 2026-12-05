// worker 侧执行引擎：把 JobSpec 还原为 adapter.Context + benchmark.RunBenchmark。
//
// 复用 adapter/benchmark/sandbox 执行原语，不重写执行逻辑。adapter 解析通过注入的
// resolve 函数完成（cmd/rsi-worker 注入 bootstrap.Builtins().Get），worker 包自身
// 不 import 任何具体语言/领域 adapter。
package worker

import (
	"log"
	"fmt"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/sandbox"
)

// sandboxLimitSetter 是可选接口：支持注入 sandbox 限制的 adapter（如 goadapter）。
// 通过接口断言而非具体类型断言，保持 worker 包与具体 adapter 解耦。
type sandboxLimitSetter interface {
	SetSandboxLimits(sandbox.Limits)
}

// Executor 在 worker 进程内执行 JobSpec。
type Executor struct {
	resolve func(adapterID string) (adapter.Adapter, error)
}

// NewExecutor 创建执行器。resolve 用于按 JobSpec.AdapterID 解析 adapter 实例。
func NewExecutor(resolve func(adapterID string) (adapter.Adapter, error)) *Executor {
	return &Executor{resolve: resolve}
}

// Run 执行一个 JobSpec，产出 BenchmarkResult。
//
// error 仅在基础设施失败（adapter 解析失败、采集执行失败）时返回；
// 正确性失败通过结果状态表达，不返回 error（与 benchmark.RunBenchmark 语义一致）。
func (e *Executor) Run(spec JobSpec) (*benchmark.BenchmarkResult, error) {
	if e.resolve == nil {
		return nil, fmt.Errorf("executor 未配置 adapter 解析器")
	}
	a, err := e.resolve(spec.AdapterID)
	if err != nil {
		return nil, fmt.Errorf("解析 adapter %s 失败: %w", spec.AdapterID, err)
	}
	if a == nil {
		return nil, fmt.Errorf("adapter %s 未找到", spec.AdapterID)
	}

	// 注入 sandbox 限制（P0 同构；仅支持 SetSandboxLimits 的 adapter 生效）。
	if sl, ok := a.(sandboxLimitSetter); ok {
		sl.SetSandboxLimits(spec.SandboxLimits)
	}

	// 重建 worker 侧执行上下文：command 放回 Configuration，供 adapter 解析目标二进制。
	cfg := make(map[string]interface{}, len(spec.Configuration)+1)
	cfg["command"] = spec.Source.Command
	for k, v := range spec.Configuration {
		cfg[k] = v
	}
	actx := &adapter.Context{
		ProgramID: spec.ProgramID,
		// TaskID 必须带上：容器 serve 的 rsi.task 标签与「任务结束回收」（ReapServe{TaskID}）
		// 都依赖它。worker 侧目前只跑 Benchmark（不跑 serve），但一旦接入 serve，缺这个字段
		// 会让回收静默跳过（ReapServeContainers 在 taskID 为空时刻意不扫描）。
		TaskID:        spec.TaskID,
		WorkDir:       spec.Source.WorkDir,
		Configuration: cfg,
	}
	// 与主进程同构的两件事（真机事故：worker 侧既不串行也不回滚，工程文件与快照都会被踩）：
	//  1. 按适配器实例加锁：同一实例的「apply → 实验 → rollback」必须串行；
	//  2. 实验结束后回滚适配器对用户工程文件的改写。
	//
	// 关于「回滚失败怎么办」——这里改过两次：
	//
	//	最初：完全不回滚（真机事故：用户的 Cargo.toml 被留在某个候选的 profile 上）。
	//	第一次修正：回滚，但失败只忽略（注释理由是「不能把成功任务判失败」）——
	//	  那条理由是错的：环境可能仍是候选状态，而后续实验会在脏环境上跑，
	//	  性能数字看起来完全正常。丢掉一个 error 换来的是**静默的数据污染**。
	//	现在（用户拍板）：回滚结果**必须带出**，由上层判定「保留指标但禁止进评价」。
	//	  Run 的签名保持 (result, error) 不变（既有调用点不破坏），
	//	  回滚报告通过 RunWithRollback 返回；Run 内部仍会把失败写进日志，
	//	  不再无声丢弃。
	unlock := adapter.LockAdapter(a)
	defer unlock()
	defer func() {
		if _, rerr := adapter.RollbackConfiguration(a, actx); rerr != nil {
			// 不再静默：至少留下可检索的告警。
			// 这里是 defer，无法改变已确定的返回值 —— 所以
			// 需要回滚结果的调用方必须用 RunWithRollback。
			log.Printf("worker: 实验 %s 回滚失败（环境可能仍是候选状态，需隔离该适配器实例）: %v",
				spec.ExperimentID, rerr)
		}
	}()
	if _, err := a.ApplyConfiguration(actx, spec.Configuration); err != nil {
		return nil, fmt.Errorf("应用配置失败: %w", err)
	}

	runSpec := benchmark.RunSpec{
		ExperimentID:   spec.ExperimentID,
		CandidateID:    spec.CandidateID,
		TaskID:         spec.TaskID,
		ProgramID:      spec.ProgramID,
		AdapterID:      spec.AdapterID,
		AdapterVersion: spec.AdapterVersion,
	}
	engine := benchmark.NewEngineWithRounds(spec.Rounds)
	return engine.RunBenchmark(a, actx, spec.Workload, runSpec)
}

// RollbackStatus 是一次回滚的结果摘要。
type RollbackStatus struct {
	// Attempted 表示是否真的尝试了回滚（适配器无能力时为 false）。
	Attempted bool
	// Succeeded 表示回滚是否报成功。
	Succeeded bool
	// Err 是回滚失败原因。
	Err error
}

// RunWithRollback 执行 JobSpec 并**返回回滚结果**。
//
// 与 Run 的唯一区别是把回滚结果带出来，供上层判定
// 「保留指标但禁止进评价」（用户拍板）。Run 保留原签名是为了
// 不破坏既有调用点，但它无法把回滚结果交给调用方 ——
// 需要判定的路径必须用本方法。
//
// 回滚在 benchmark 结束后、锁释放前执行（与 Run 相同的串行语义）。
func (e *Executor) RunWithRollback(spec JobSpec) (*benchmark.BenchmarkResult, RollbackStatus, error) {
	st := RollbackStatus{}

	if e.resolve == nil {
		return nil, st, fmt.Errorf("executor 未配置 adapter 解析器")
	}
	a, err := e.resolve(spec.AdapterID)
	if err != nil {
		return nil, st, fmt.Errorf("解析 adapter %s 失败: %w", spec.AdapterID, err)
	}
	if a == nil {
		return nil, st, fmt.Errorf("adapter %s 未找到", spec.AdapterID)
	}

	actx := &adapter.Context{
		ProgramID:     spec.ProgramID,
		TaskID:        spec.TaskID,
		WorkDir:       spec.Source.WorkDir,
		Configuration: spec.Configuration,
	}

	unlock := adapter.LockAdapter(a)
	defer unlock()

	if _, err := a.ApplyConfiguration(actx, spec.Configuration); err != nil {
		// 应用失败：仍需尝试回滚（可能已部分写入）
		out, rerr := adapter.RollbackConfiguration(a, actx)
		st.Attempted = out.Supported
		st.Succeeded = out.Supported && rerr == nil
		st.Err = rerr
		return nil, st, fmt.Errorf("应用配置失败: %w", err)
	}

	runSpec := benchmark.RunSpec{
		ExperimentID:   spec.ExperimentID,
		CandidateID:    spec.CandidateID,
		TaskID:         spec.TaskID,
		ProgramID:      spec.ProgramID,
		AdapterID:      spec.AdapterID,
		AdapterVersion: spec.AdapterVersion,
	}
	engine := benchmark.NewEngineWithRounds(spec.Rounds)
	res, runErr := engine.RunBenchmark(a, actx, spec.Workload, runSpec)

	// 回滚 + 如实带出结果
	out, rerr := adapter.RollbackConfiguration(a, actx)
	st.Attempted = out.Supported
	st.Succeeded = out.Supported && rerr == nil
	st.Err = rerr
	if rerr != nil {
		log.Printf("worker: 实验 %s 回滚失败（环境可能仍是候选状态，需隔离该适配器实例）: %v",
			spec.ExperimentID, rerr)
	}
	return res, st, runErr
}
