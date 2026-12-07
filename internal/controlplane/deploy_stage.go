package controlplane

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件实现 ④-4d：部署、启动、readiness 与清理。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §6.1（④-4d）、设计文档 §6 节点 8/9/20
//
// 这一层的核心矛盾：**每个启动都可能失败，而失败后必须清理。**
//
// 三条容易漏的规则（各有对应测试）：
//
//	① ONE_SHOT 不等 readiness —— 批处理跑完就退出，健康检查永远拿不到「就绪」
//	② 启动超时后必须清理 —— 否则进程还在跑，占着端口，下一个候选起不来
//	③ 清理失败单独报告 —— 混进「启动失败」会带偏排障方向
//
// 与 ④-4c 回滚的分工（容易混）：
//
//	④-4c 回滚  = 撤销**配置**对工程文件的改写（apply → rollback）
//	④-4d 清理  = 停止**进程**并释放端口/资源（start → stop）
//
// 两者都必须做，且失败后果不同：配置没回滚 ⇒ 工程文件被污染；
// 进程没停 ⇒ 资源被占，下一个候选起不来。

// DeployRequest 是一次部署的输入。
type DeployRequest struct {
	ExperimentID string
	CandidateID  string
	// Lifecycle 来自 CapabilityProfile。
	Lifecycle adapter.LifecycleMode
	// ReadinessPollInterval 是就绪轮询间隔（0 用默认）。
	ReadinessPollInterval time.Duration
	// ReadinessTimeout 是就绪等待上限（0 用默认）。
	ReadinessTimeout time.Duration
}

// 默认 readiness 参数。
const (
	// defaultReadinessPollInterval 是默认轮询间隔。
	defaultReadinessPollInterval = 500 * time.Millisecond
	// defaultReadinessTimeout 是默认等待上限。
	//
	// 取 60s：常驻服务冷启动（JIT、连接池、缓存预热）通常在此之内。
	// 太长会让卡死的启动占满预算；太短会把慢启动误判成失败。
	defaultReadinessTimeout = 60 * time.Second
)

// DeployOutput 是部署结果。
type DeployOutput struct {
	// Skipped 表示未执行部署（LifecycleModeNone）。
	Skipped bool `json:"skipped"`
	// SkippedReadiness 表示未做就绪检查（ONE_SHOT 或 NONE）。
	//
	// 必须显式标出而不是留空：报告里「就绪检查通过」与
	// 「没做就绪检查」是两件事。
	SkippedReadiness bool `json:"skipped_readiness"`
	// Ready 表示确认就绪（LONG_RUNNING 且轮询成功）。
	Ready bool `json:"ready"`
	// StartDurationMs 是启动耗时。
	StartDurationMs int64 `json:"start_duration_ms"`
	// ReadinessPolls 是就绪轮询次数（排障用）。
	ReadinessPolls int `json:"readiness_polls"`
	// CleanupFailed 表示清理失败（进程可能仍在运行）。
	CleanupFailed bool `json:"cleanup_failed"`
	// CleanupReason 是清理失败原因。
	CleanupReason string `json:"cleanup_reason,omitempty"`
}

// DeployError 是部署失败的分类结果。
type DeployError struct {
	// Failure 是 ④-3 的失败归类。
	Failure DispatchFailure
	// Phase 标识失败发生在哪一步（START / READINESS / CANCEL）。
	Phase string
	// Err 是底层错误。
	Err error
}

func (e *DeployError) Error() string {
	return fmt.Sprintf("部署失败（%s / %s）：%s", e.Phase, e.Failure.Status, e.Failure.Reason)
}

func (e *DeployError) Unwrap() error { return e.Err }

// Deployer 是部署能力的最小接口。
//
// 只声明 Start/Stop/HealthCheck 三个方法，不依赖全量 adapter.Adapter：
// 测试夹具只需实现这三个方法就能验部署逻辑，
// 而不是被逼着实现 Discover/Build/Benchmark 等十几个无关方法。
type Deployer interface {
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
	HealthCheck(ctx context.Context) error
}

// DeployRun 是一次部署的句柄（支持幂等清理）。
type DeployRun struct {
	adapter adepAdapterAny
	req     DeployRequest

	mu       sync.Mutex
	started  bool
	// attemptedStart 表示「调过 Start」，无论成功与否。
	//
	// 与 started 的区别（这个区别关掉了「部分组件残留」这个缺口）：
	//
	//	started=true         ⇒ 启动报成功，必须 Stop
	//	started=false + attemptedStart=true
	//	                     ⇒ 启动报失败，但**可能已起了部分组件**
	//	                       （多组件适配器：起了 3 个，第 4 个失败）
	//	started=false + attemptedStart=false
	//	                     ⇒ 根本没调 Start，无需清理
	//
	// 只判 started 的实现会在第 2 种情形下跳过清理 ——
	// 而那一半已经起好的组件就永远留在机器上。
	attemptedStart bool
	// cleaning 表示正在清理中（并发调用者需等待）。
	//
	// 只有 cleaned 一个标志时，第一次调用在 Stop **之前**就置
	// cleaned=true —— 此时第二个并发调用会直接返回旧结果（nil），
	// 即使第一次 Stop 尚未完成或最终失败。
	// 这是「并发调用者拿不到最终清理结果」的真实缺口（codex 评审指出）。
	cleaning bool
	cleaned  bool
	cleanErr error
	// cleanDone 用于让并发调用者等待首次清理完成。
	cleanDone chan struct{}
}

// adepAdapterAny 是内部用的宽类型（接受任何实现了 Deployer 的值）。
type adepAdapterAny = any

// NewDeployRun 创建部署句柄。
func NewDeployRun(a any, req DeployRequest) *DeployRun {
	return &DeployRun{adapter: a, req: req}
}

// Cleanup 停止进程并释放资源。幂等：重复调用只执行一次。
//
// 幂等的必要性：正常完成路径调一次、失败路径又调一次 ——
// 第二次对一个已停止的进程调 Stop，可能报错（掩盖真实结果），
// 也可能停掉复用了同一 PID 的新进程。
func (r *DeployRun) Cleanup(ctx context.Context) error {
	for {
		r.mu.Lock()
		if r.cleaned {
			err := r.cleanErr
			r.mu.Unlock()
			return err
		}
		if !r.started && !r.attemptedStart {
			// 连 Start 都没调过 ⇒ 无需停止
			r.cleaned = true
			r.mu.Unlock()
			return nil
		}
		if r.cleaning {
			// 另一个调用者正在清理：等它结束再取结果。
			// 直接返回旧值会让并发调用者拿到「还没清理完」的成功。
			done := r.cleanDone
			r.mu.Unlock()
			<-done
			continue
		}
		// 由本次调用负责清理
		r.cleaning = true
		r.cleanDone = make(chan struct{})
		done := r.cleanDone
		r.mu.Unlock()

		d, ok := r.adapter.(Deployer)
		var err error
		if ok {
			err = d.Stop(ctx)
		}

		r.mu.Lock()
		r.cleanErr = err
		r.cleaned = true
		r.cleaning = false
		close(done)
		r.mu.Unlock()

		if err != nil {
			return fmt.Errorf("停止进程失败: %w", err)
		}
		return nil
	}
}

// DeployAndWait 部署并等待就绪。
//
// 返回的 DeployOutput 在失败时也非零（带 CleanupFailed / CleanupReason），
// 让调用方能同时看到「为什么失败」与「清理是否也失败」。
// DeployAndWait 部署并等待就绪。
//
// **返回 DeployRun 句柄** —— 调用方必须用它清理。
//
// 历史缺口（codex 评审指出）：初版把 DeployRun 藏在局部变量里，
// 成功返回时调用方拿不到它 ⇒ 无法 Cleanup ⇒ 长驻进程一直跑着。
// 现在句柄随结果一起返回，编排器的 defer 才能清理。
func DeployAndWait(ctx context.Context, a any, req DeployRequest) (DeployOutput, *DeployRun, error) {
	out := DeployOutput{}

	// ① NONE 不部署
	//
	// 静态分析类程序没有「启动」概念。调 Start 会报错，
	// 于是整类场景走不通。
	if req.Lifecycle == adapter.LifecycleModeNone {
		out.Skipped = true
		out.SkippedReadiness = true
		return out, nil, nil
	}

	d, ok := a.(Deployer)
	if !ok {
		return out, nil, &DeployError{
			Phase: "START",
			Failure: DispatchFailure{
				Status: experiment.ExperimentInfrastructureInvalid,
				Reason: "适配器未实现部署能力（Start/Stop/HealthCheck）",
			},
		}
	}

	run := NewDeployRun(a, req)

	// ② 启动
	//
	// 先标记「调过 Start」再调：无论成功与否，都可能有部分组件已起。
	run.mu.Lock()
	run.attemptedStart = true
	run.mu.Unlock()

	start := nowMillis()
	startErr := d.Start(ctx)
	out.StartDurationMs = nowMillis() - start
	if startErr != nil {
		// 启动报失败，但**仍返回句柄**：
		// 多组件适配器可能已起了部分组件（起了 3 个，第 4 个失败）。
		// 不返回句柄时这些组件永远没人停 —— 而「启动失败」
		// 恰恰是最容易留下残留的路径。
		//
		// Cleanup 内部按 attemptedStart 判断是否调 Stop，
		// 所以单进程「真的没起来」的情形也不会误调。
		failure := classifyDeployError(startErr, "START")
		return out, run, &DeployError{Phase: "START", Failure: failure, Err: startErr}
	}
	run.mu.Lock()
	run.started = true
	run.mu.Unlock()

	// ③ 就绪
	if req.Lifecycle == adapter.LifecycleModeOneShot {
		// ONE_SHOT 跑完就退出，健康检查永远拿不到「就绪」——
		// 等下去会把一个正常执行的批处理判成启动失败。
		out.SkippedReadiness = true
		// ONE_SHOT 也返回句柄：程序虽会自行退出，
		// 但万一卡住仍需 Stop —— 句柄是唯一的清理入口。
		return out, run, nil
	}

	pollInterval := req.ReadinessPollInterval
	if pollInterval <= 0 {
		pollInterval = defaultReadinessPollInterval
	}
	timeout := req.ReadinessTimeout
	if timeout <= 0 {
		timeout = defaultReadinessTimeout
	}

	deadline := time.Now().Add(timeout)
	for {
		select {
		case <-ctx.Done():
			// 取消：仍须清理（可能已在启动中途留下残留）
			cleanupErr := run.Cleanup(context.Background())
			out.CleanupFailed = cleanupErr != nil
			if cleanupErr != nil {
				out.CleanupReason = cleanupErr.Error()
			}
			return out, run, &DeployError{
				Phase: "CANCEL",
				Failure: DispatchFailure{
					Status: experiment.ExperimentCancelled,
					Reason: "部署被取消",
				},
				Err: ctx.Err(),
			}
		default:
		}

		out.ReadinessPolls++
		if err := d.HealthCheck(ctx); err == nil {
			out.Ready = true
			return out, run, nil
		}

		if time.Now().After(deadline) {
			// 就绪超时：**必须清理**。
			// 不清理的话进程还在跑、占着端口，下一个候选启动时
			// 端口被占 ⇒ 报「启动失败」，而根因是上一个没被收走。
			cleanupErr := run.Cleanup(context.Background())
			out.CleanupFailed = cleanupErr != nil
			if cleanupErr != nil {
				out.CleanupReason = cleanupErr.Error()
			}
			return out, run, &DeployError{
				Phase: "READINESS",
				Failure: DispatchFailure{
					Status: experiment.ExperimentTimeout,
					Reason: fmt.Sprintf("就绪超时（%v 内轮询 %d 次仍未就绪）",
						timeout, out.ReadinessPolls),
				},
				Err: ctx.Err(),
			}
		}

		select {
		case <-ctx.Done():
		case <-time.After(pollInterval):
		}
	}
}

// classifyDeployError 把部署错误归入 ④-3 的分类。
//
// 方向与 ④-3 一致：**认不出的判基础设施故障**。
// 部署失败（端口占用、权限不足、依赖未起）都不是候选的问题 ——
// 判成候选问题会让 ③ 换掉一个完全正常的候选。
//
// 但「部署阶段一出现候选字样就改判 infra」是**过宽**的（F1）：
//
//	候选代码真的写错了（编译不过、非法参数被程序自己拒绝），
//	会被当成环境故障 ⇒ ③ 按「可重试」处理 ⇒ **反复重试同一个坏候选**，
//	永远换不掉。优化会被永久钉死在一个错误候选上。
//
// 正解不是删掉降级，而是**区分证据强度**：
//
//	① 结构化 Code（CodedError，如 COMPILE_ERROR / BUILD_FAILED）
//	   ⇒ 强证据：错误码是稳定契约，不随文案漂移。
//	      执行面明确说「这是候选内容的问题」⇒ **保持** CandidateProblem。
//	      部署阶段出现的这类错误是**真实的**（例如容器启动命令本身
//	      调了构建，或启动前做了参数校验并明确报编译/语法错）。
//
//	② 只有关键词命中（关键词表）
//	   ⇒ 弱证据：部署阶段出现的 "build failed" 多半是启动脚本
//	      打印的历史日志，不是候选把代码写错了。「多半」不够格改变
//	      归因方向 ⇒ 保守降级为基础设施（可重试方向）。
//
// 换句话说：原注释的理由仍然成立，但它只对**弱证据**成立。
// 原来的实现把这个理由套到了全部证据上，这才是缺陷。
func classifyDeployError(err error, phase string) DispatchFailure {
	if err == nil {
		return DispatchFailure{Reason: "无错误"}
	}

	// 先看有没有结构化错误码。`ClassifyDispatchFailureCoded` 的第二个
	// 返回值就是「证据强度」：true 表示按 Code 判定（完全不读文案）。
	//
	// 之所以要在这里显式拿这个布尔：`ClassifyFailure` 把它丢掉了，
	// 于是调用方无法区分「Code 说的」与「关键词猜的」——
	// 而这两者的可信度差一个量级。
	var f DispatchFailure
	if coded, ok := ClassifyDispatchFailureCoded(err); ok {
		f = coded
	} else {
		// 弱证据路径：复用 ④-3 的分类器处理依赖类/超时类关键词。
		f = ClassifyDispatchFailure(err)
		// 但「构建失败」类的判定在部署阶段不适用：
		// 部署阶段出现的 "build failed" 多半是启动脚本打印的历史日志，
		// 不是候选把代码写错了。弱证据不足以改归因方向 ⇒ 保守降级。
		if f.CandidateProblem {
			f = DispatchFailure{
				Status: experiment.ExperimentInfrastructureInvalid,
				Reason: phase + " 阶段失败（部署问题，非候选内容问题）：" + err.Error(),
			}
		}
	}
	if !strings.Contains(f.Reason, phase) {
		f.Reason = phase + "：" + f.Reason
	}
	return f
}

// deployStatusesUsed 让 errors.Is 的用法在编译期被检查（防止常量拼错）。
var _ = errors.Is

// markStarted 标记进程已启动（供测试与内部编排使用）。
func (r *DeployRun) markStarted() {
	r.mu.Lock()
	r.started = true
	r.mu.Unlock()
}
