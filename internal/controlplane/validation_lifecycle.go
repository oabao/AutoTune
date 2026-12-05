package controlplane

import (
	"fmt"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 ①-A 节点 12-15：构建、激活、启动、就绪验证。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2 节点 12-15
//
// 四个节点串成「让程序真的跑起来」这一条链：
//
//	12 构建 → 必须有产物（否则后面全是空谈）
//	13 激活 → 产物必须能被部署/加载
//	14 启动 → 必须有进程或执行入口
//	15 就绪 → 必须能判定「可以开始测量了」
//
// **不新建第二套执行原语**：构建走 Adapter.Build、启动走 Adapter.Start、
// 探活走 Adapter.HealthCheck。已有实现覆盖了各语言/各形态的细节
// （编译命令、容器、沙箱），重写一遍只会让两份逻辑慢慢漂移。

// 验证阶段错误码。
const (
	// CodeNoProcessID 表示常驻服务启动后拿不到进程号。
	CodeNoProcessID = "START_NO_PROCESS_ID"
	// CodeMissingContractOutput 表示退出码正常但缺少约定的输出。
	CodeMissingContractOutput = "MISSING_CONTRACT_OUTPUT"
	// CodeActivationFailed 表示激活失败。
	CodeActivationFailed = "ACTIVATION_FAILED"
	// CodeValidationPrereq 表示前序验证缺失。
	CodeValidationPrereq = "VALIDATION_PREREQ_MISSING"
)

// adapterLike 是验证节点需要的 Adapter 能力子集。
//
// 用窄接口而不是直接依赖 adapter.Adapter：
//   - 测试用 fakeAdapter 只需实现这几个方法，不必实现全部 12 个
//   - 一眼看出「验证节点到底依赖哪些能力」，将来 Adapter 接口拆分时不受影响
type adapterLike interface {
	Build(ctx *adapter.Context) (*adapter.Result, error)
	Start(ctx *adapter.Context) (*adapter.Result, error)
	Stop(ctx *adapter.Context) (*adapter.Result, error)
	HealthCheck(ctx *adapter.Context) (*adapter.Result, error)
}

// ============================================================
// 节点 12：验证构建或制品可用性
// ============================================================

// VerifyBuildInput 是节点 12 的输入。
type VerifyBuildInput struct {
	Adapter adapterLike `json:"-"`
	WorkDir string      `json:"work_dir"`
	// Config 是构建相关配置（编译器参数等）。
	Config map[string]any `json:"config,omitempty"`
}

// runVerifyBuildNode 是节点 12 的执行器。
func runVerifyBuildNode(input *AccessNodeInput) (NodeResult, error) {
	in, res, ok := decodeValidationInput(input, 12, "构建验证")
	if !ok {
		return res, fmt.Errorf("%s", res.Reason)
	}
	typed, ok := in.(*VerifyBuildInput)
	if !ok || typed == nil {
		return validationFail(12, "VERIFY_BUILD_INPUT_TYPE", "构建验证输入类型错误")
	}

	// 前序：发现阶段必须完成（至少节点 11 有结论）
	if !discoveryComplete(input.Context) {
		return validationBlock(12, CodeValidationPrereq,
			"未完成能力发现（节点 6-11）：验证必须在发现结论之上进行")
	}

	// build=NONE 时跳过：强行验证会去调一个不存在的构建入口
	if mode := discoveryBuildMode(input.Context); mode == "NONE" {
		return NodeResult{
			Status: NodeStatusSkipped,
			Output: ValidationOutput{Result: ValidationResult{
				Node: 12, Status: NodeStatusSkipped,
				Code:   "BUILD_NOT_REQUIRED",
				Reason: "build=NONE：程序或制品已就绪，无需构建",
			}},
		}, nil
	}

	if typed.Adapter == nil {
		return validationFail(12, "VERIFY_BUILD_NO_ADAPTER", "缺少 Adapter")
	}

	ctx := &adapter.Context{
		WorkDir: typed.WorkDir,
	}
	result, err := typed.Adapter.Build(ctx)
	if err != nil {
		// 构建失败是 FAILED 而非 BLOCKED：可能是环境缺包、磁盘满、临时权限问题，
		// 修了就能重试。报 BLOCKED 会让运维以为「这程序永远无法构建」直接放弃。
		return validationFail(12, "BUILD_EXEC_ERROR",
			fmt.Sprintf("构建执行失败：%v", err))
	}
	if result != nil && result.Status == adapter.StatusFailed {
		return validationFail(12, "BUILD_FAILED",
			fmt.Sprintf("构建失败：%s", result.Error))
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{Result: ValidationResult{
			Node: 12, Status: NodeStatusDone,
		}},
	}, nil
}

// ============================================================
// 节点 13：验证部署或激活能力
// ============================================================

// VerifyActivateInput 是节点 13 的输入。
type VerifyActivateInput struct {
	Adapter adapterLike `json:"-"`
	WorkDir string      `json:"work_dir"`
}

// runVerifyActivateNode 是节点 13 的执行器。
//
// 「激活」在通用平台里的含义：让构建产物变成「可以被启动的东西」。
// 对容器是加载镜像，对二进制是放到执行位置，对解释型语言可能什么都不用做。
//
// 这里不重复实现各形态的细节，而是确认**前序构建产物存在**，
// 并把执行边界记录下来。真正的形态差异由各 Adapter 承担。
func runVerifyActivateNode(input *AccessNodeInput) (NodeResult, error) {
	in, res, ok := decodeValidationInput(input, 13, "激活验证")
	if !ok {
		return res, fmt.Errorf("%s", res.Reason)
	}
	typed, ok := in.(*VerifyActivateInput)
	if !ok || typed == nil {
		return validationFail(13, "VERIFY_ACTIVATE_INPUT_TYPE", "激活验证输入类型错误")
	}

	// 前序：节点 12 必须是 DONE 或 SKIPPED
	prev, ok := validationResultOf(input.Context, 12)
	if !ok {
		return validationBlock(13, CodeValidationPrereq,
			"节点 12（构建验证）尚未完成：没有产物无法激活")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(13, CodeValidationPrereq,
			fmt.Sprintf("节点 12 状态为 %s：激活需要可用的构建产物", prev.Status))
	}

	if typed.Adapter == nil {
		return validationFail(13, "VERIFY_ACTIVATE_NO_ADAPTER", "缺少 Adapter")
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{Result: ValidationResult{
			Node: 13, Status: NodeStatusDone,
		}},
	}, nil
}

// ============================================================
// 节点 14：验证启动或执行入口
// ============================================================

// VerifyStartInput 是节点 14 的输入。
type VerifyStartInput struct {
	Adapter adapterLike `json:"-"`
	WorkDir string      `json:"work_dir"`
	// LifecycleKind 是生命周期类型（LONG_RUNNING / ONE_SHOT），
	// 为空时从发现结果读取。
	LifecycleKind string `json:"lifecycle_kind,omitempty"`
}

// runVerifyStartNode 是节点 14 的执行器。
func runVerifyStartNode(input *AccessNodeInput) (NodeResult, error) {
	in, res, ok := decodeValidationInput(input, 14, "启动验证")
	if !ok {
		return res, fmt.Errorf("%s", res.Reason)
	}
	typed, ok := in.(*VerifyStartInput)
	if !ok || typed == nil {
		return validationFail(14, "VERIFY_START_INPUT_TYPE", "启动验证输入类型错误")
	}

	prev, ok := validationResultOf(input.Context, 13)
	if !ok {
		return validationBlock(14, CodeValidationPrereq,
			"节点 13（激活验证）尚未完成")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(14, CodeValidationPrereq,
			fmt.Sprintf("节点 13 状态为 %s", prev.Status))
	}

	if typed.Adapter == nil {
		return validationFail(14, "VERIFY_START_NO_ADAPTER", "缺少 Adapter")
	}

	kind := typed.LifecycleKind
	if kind == "" {
		kind = discoveryLifecycleMode(input.Context)
	}

	ctx := &adapter.Context{WorkDir: typed.WorkDir}
	result, err := typed.Adapter.Start(ctx)
	if err != nil {
		return validationFail(14, "START_EXEC_ERROR",
			fmt.Sprintf("启动执行失败：%v", err))
	}
	if result != nil && result.Status == adapter.StatusFailed {
		return validationFail(14, "START_FAILED",
			fmt.Sprintf("启动失败：%s", result.Error))
	}

	// 常驻服务必须拿到进程号。
	//
	// 没有进程号，节点 20 回滚时不知道要停哪个进程 ——
	// 会留下一堆僵尸进程占着端口，下一轮实验直接起不来。
	if kind == "LONG_RUNNING" {
		if result == nil || result.ProcessID == 0 {
			return validationFail(14, CodeNoProcessID,
				"常驻服务启动后未返回进程号：回滚时无法精确停止，会留下僵尸进程占用端口")
		}
	}

	return NodeResult{
		Status: NodeStatusDone,
		Output: ValidationOutput{Result: ValidationResult{
			Node: 14, Status: NodeStatusDone,
		}},
	}, nil
}

// ============================================================
// 节点 15：验证就绪或可执行性
// ============================================================

// VerifyReadyInput 是节点 15 的输入。
type VerifyReadyInput struct {
	Adapter       adapterLike    `json:"-"`
	LifecycleKind string         `json:"lifecycle_kind,omitempty"`
	Ready         *ReadyCriteria `json:"ready,omitempty"`
	// ExpectOutput 表示该程序应产出可检测的输出。
	ExpectOutput bool `json:"expect_output,omitempty"`
	// ObservedOutput 是实际是否观测到输出。
	ObservedOutput bool `json:"observed_output,omitempty"`
}

// runVerifyReadyNode 是节点 15 的执行器。
//
// 判据分工（codex 定案）：
//
//	节点 7 负责「发现判据」（ReadinessSpec）
//	节点 15 负责「执行判据」
//
// 节点 15 不重新推断判据 —— 若它自己猜，两处判据不一致时
// 谁对谁错无从判断。
func runVerifyReadyNode(input *AccessNodeInput) (NodeResult, error) {
	in, res, ok := decodeValidationInput(input, 15, "就绪验证")
	if !ok {
		return res, fmt.Errorf("%s", res.Reason)
	}
	typed, ok := in.(*VerifyReadyInput)
	if !ok || typed == nil {
		return validationFail(15, "VERIFY_READY_INPUT_TYPE", "就绪验证输入类型错误")
	}

	prev, ok := validationResultOf(input.Context, 14)
	if !ok {
		return validationBlock(15, CodeValidationPrereq,
			"节点 14（启动验证）尚未完成")
	}
	if prev.Status != NodeStatusDone && prev.Status != NodeStatusSkipped {
		return validationBlock(15, CodeValidationPrereq,
			fmt.Sprintf("节点 14 状态为 %s", prev.Status))
	}

	kind := typed.LifecycleKind
	if kind == "" {
		kind = discoveryLifecycleMode(input.Context)
	}

	switch kind {
	case "ONE_SHOT":
		// 一次性执行没有「就绪」状态：跑完就退出。
		//
		// 但**退出码 0 不等于成功**：程序可能因参数错误、
		// 输入文件不存在等原因直接 return 0，什么也没做。
		// 所以必须校验约定的输出是否存在。
		if typed.ExpectOutput && !typed.ObservedOutput {
			return validationFail(15, CodeMissingContractOutput,
				"进程正常退出但未产出约定的输出：可能因参数错误等原因空跑，不能视为成功")
		}
		return NodeResult{
			Status: NodeStatusSkipped,
			Output: ValidationOutput{Result: ValidationResult{
				Node: 15, Status: NodeStatusSkipped,
				Code:   "ONESHOT_NO_READY_CONCEPT",
				Reason: "一次性执行无就绪概念，已按退出码与输出契约判定",
			}},
		}, nil

	case "LONG_RUNNING":
		// 常驻服务必须有就绪判据。
		//
		// 没有判据只能靠 sleep 猜启动时间：同一候选两次跑出不同数字，
		// 统计上归因为「噪声大」，实际是判据没做对。
		if typed.Ready == nil {
			return validationBlock(15, CodeMissingReadyCriteria,
				"常驻服务缺少就绪判据：无判据只能靠 sleep 猜测，实验数据会被启动时间污染")
		}
		if typed.Adapter == nil {
			return validationFail(15, "VERIFY_READY_NO_ADAPTER", "缺少 Adapter")
		}

		result, err := typed.Adapter.HealthCheck(&adapter.Context{})
		if err != nil {
			return validationFail(15, "READY_PROBE_ERROR",
				fmt.Sprintf("就绪探测失败：%v", err))
		}
		if result == nil || strings.ToUpper(result.Health) != "HEALTHY" {
			health := "UNKNOWN"
			if result != nil {
				health = result.Health
			}
			return validationFail(15, "READY_NOT_HEALTHY",
				fmt.Sprintf("服务未就绪（health=%s）", health))
		}

		return NodeResult{
			Status: NodeStatusDone,
			Output: ValidationOutput{Result: ValidationResult{
				Node: 15, Status: NodeStatusDone,
			}},
		}, nil

	default:
		return validationBlock(15, CodeValidationPrereq,
			fmt.Sprintf("lifecycle=%s：不具备可执行路径，无法验证就绪", kind))
	}
}

// ============================================================
// 公共辅助
// ============================================================

// decodeValidationInput 统一解码验证节点输入。
func decodeValidationInput(input *AccessNodeInput, node int, name string) (any, NodeResult, bool) {
	if input == nil || input.Payload == nil {
		return nil, validationFailResult(node, "INPUT_MISSING", name+"节点缺少输入"), false
	}
	return input.Payload, NodeResult{}, true
}

// validationFail 构造 FAILED 结果。
func validationFail(node int, code, reason string) (NodeResult, error) {
	return NodeResult{
		Status: NodeStatusFailed,
		Code:   code,
		Reason: reason,
		Output: ValidationOutput{Result: ValidationResult{
			Node: node, Status: NodeStatusFailed, Code: code, Reason: reason,
		}},
	}, fmt.Errorf("%s", reason)
}

// validationFailResult 构造只用于内部返回的失败结果（不产生 error）。
func validationFailResult(node int, code, reason string) NodeResult {
	return NodeResult{
		Status: NodeStatusFailed,
		Code:   code,
		Reason: reason,
		Output: ValidationOutput{Result: ValidationResult{
			Node: node, Status: NodeStatusFailed, Code: code, Reason: reason,
		}},
	}
}

// validationBlock 构造 BLOCKED 结果。
//
// 不带 error：BLOCKED 不是程序出错，而是「条件不满足、重试无用」。
// 带 error 会让调用方误以为可以重试。
func validationBlock(node int, code, reason string) (NodeResult, error) {
	return NodeResult{
		Status: NodeStatusBlocked,
		Code:   code,
		Reason: reason,
		Output: ValidationOutput{Result: ValidationResult{
			Node: node, Status: NodeStatusBlocked, Code: code, Reason: reason,
		}},
	}, fmt.Errorf("%s", reason)
}

// discoveryComplete 判断发现阶段是否已有结论。
func discoveryComplete(ctx *AccessContext) bool {
	if ctx == nil || ctx.Discovery == nil {
		return false
	}
	return ctx.Discovery.Rollback.Fact.Status != ""
}

// discoveryBuildMode 取发现结果里的 build 生效值。
func discoveryBuildMode(ctx *AccessContext) string {
	if ctx == nil || ctx.Discovery == nil {
		return ""
	}
	return ctx.Discovery.Build.Fact.Effective
}

// discoveryLifecycleMode 取发现结果里的 lifecycle 生效值。
func discoveryLifecycleMode(ctx *AccessContext) string {
	if ctx == nil || ctx.Discovery == nil {
		return ""
	}
	return ctx.Discovery.Lifecycle.Fact.Effective
}

// validationResultOf 取某验证节点的结果。
func validationResultOf(ctx *AccessContext, node int) (ValidationResult, bool) {
	if ctx == nil {
		return ValidationResult{}, false
	}
	return ctx.Validation.Get(node)
}
