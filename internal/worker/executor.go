// worker 侧执行引擎：把 JobSpec 还原为 adapter.Context + benchmark.RunBenchmark。
//
// 复用 adapter/benchmark/sandbox 执行原语，不重写执行逻辑。adapter 解析通过注入的
// resolve 函数完成（cmd/rsi-worker 注入 bootstrap.Builtins().Get），worker 包自身
// 不 import 任何具体语言/领域 adapter。
package worker

import (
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
	//  2. 实验结束后回滚适配器对用户工程文件的改写（回滚失败只忽略，不能把成功任务判失败）。
	unlock := adapter.LockAdapter(a)
	defer unlock()
	defer func() { _, _ = adapter.RollbackConfiguration(a, actx) }()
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
