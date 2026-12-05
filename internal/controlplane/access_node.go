package controlplane

import (
	"fmt"
	"strings"
)

// 本文件实现 ①-A 的「节点执行器」机制与第一个真实节点（登记程序）。
//
// 设计依据：docs/design/evolution-core-flow-design.md §2
//
// 为什么需要执行器注册机制——
//
// 骨架的 Step() 目前硬编码返回 NOT_IMPLEMENTED。如果每个节点都在 Step 里
// 加 if-else，24 个节点会让那个函数变成 500 行不可维护的巨型 switch。
//
// 改成「注册表 + 统一签名」后：
//   - 每个节点独立实现、独立测试
//   - 未注册的节点仍返回 NOT_IMPLEMENTED（诚实）
//   - 新增节点不用改 Step 本身

// NodeExecutor 是节点执行器签名。
//
// 入参是 *AccessNodeInput（含前序产物上下文），返回值是 NodeResult（含产物）。
//
// 为什么不是 PR #43 的 func(input interface{}) (NodeStatus, error)：
// 那个签名只能回答「成没成」，答不了「产出了什么」。
// 节点 2 的环境指纹、节点 3 的 WorkerID、节点 5 的工作区路径
// 无处安放，节点 21/22/23 做 hash 校验与契约冻结时拿不到数据。
//
// Status 取值：
//   - DONE：成功，有真实副作用
//   - SKIPPED：按设计跳过
//   - NEEDS_USER_INPUT：等用户补输入（不是错误，不阻断流程，重试无用）
//   - FAILED：本次失败，可重试
//   - BLOCKED：条件不满足，重试无用（会阻断后续节点）
//
// 执行器不应返回 NOT_IMPLEMENTED —— 那是「没注册」的语义，由 Step 判定。
type NodeExecutor func(input *AccessNodeInput) (NodeResult, error)

// Register 为节点注册执行器。
//
// 重复注册会覆盖（便于测试替换），但不允许注册未知节点 ID ——
// 那说明调用方拼错了节点名，静默接受会让「某个节点永远不被执行」。
func (r *accessRun) Register(id AccessNodeID, exec NodeExecutor) {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, ok := r.order[id]; !ok {
		// 未知节点：不注册。调用方能通过 CountExecutors 察觉。
		return
	}
	if r.executors == nil {
		r.executors = make(map[AccessNodeID]NodeExecutor)
	}
	r.executors[id] = exec
}

// CountExecutors 返回已注册的执行器数量（供测试与诊断）。
func (r *accessRun) CountExecutors() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.executors)
}

// ============================================================
// 节点 1：登记程序或运行制品
// ============================================================

// RegisterProgramInput 是「登记程序」节点的输入。
//
// 字段与 ProgramRequest 对齐但不直接复用：
//   - ProgramRequest 是 HTTP 层 DTO（含 binding tag、可能随 API 演进变化）
//   - 节点输入是流程契约（随流程语义演进）
//
// 混用会让「改 API 字段名」意外改变流程行为。
type RegisterProgramInput struct {
	Name        string `json:"name"`
	ProgramType string `json:"program_type"`
	SourceType  string `json:"source_type"`
	SourceURL   string `json:"source_url,omitempty"`
	LocalPath   string `json:"local_path,omitempty"`
	Description string `json:"description,omitempty"`
}

// RegisterProgramOutput 是「登记程序」节点的产出。
type RegisterProgramOutput struct {
	ProgramID string `json:"program_id"`
}

// runRegisterProgramNode 是节点 1 的执行器。
func runRegisterProgramNode(input *AccessNodeInput) (NodeResult, error) {
	out, status, err := runRegisterProgramNodeWithOutput(input)
	if err != nil {
		return NodeResult{Status: status, Code: "REGISTER_PROGRAM_INVALID", Reason: err.Error()}, err
	}
	return NodeResult{Status: status, Output: out}, nil
}

// runRegisterProgramNodeWithOutput 执行「登记程序」节点并返回产出。
//
// 校验规则（宁可在这里拒掉，也不要拖到后续节点）：
//
//	名称必填       —— 没有名字审计时无法回答"这是哪个程序"
//	类型必填       —— 决定走哪条能力发现路径
//	源码类型必给位置 —— 声明 git 却不给 URL，后续「构建发现」无从入手
//
// 最后一条尤其重要：这类缺失如果拖到第 6 个节点才发现，
// 前面 5 个节点的副作用（建工作区、绑 Agent）全白做。
func runRegisterProgramNodeWithOutput(input *AccessNodeInput) (*RegisterProgramOutput, NodeStatus, error) {
	if input == nil || input.Payload == nil {
		return nil, NodeStatusFailed, fmt.Errorf("登记程序节点缺少输入")
	}
	in, ok := input.Payload.(*RegisterProgramInput)
	if !ok || in == nil {
		return nil, NodeStatusFailed, fmt.Errorf("登记程序节点输入类型错误：期望 *RegisterProgramInput")
	}

	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, NodeStatusFailed, fmt.Errorf("程序名称不能为空：没有名称时审计无法回答「这是哪个程序」")
	}

	programType := strings.TrimSpace(in.ProgramType)
	if programType == "" {
		return nil, NodeStatusFailed, fmt.Errorf("程序类型不能为空：类型决定走哪条能力发现路径")
	}

	sourceType := strings.TrimSpace(in.SourceType)
	if sourceType == "" {
		return nil, NodeStatusFailed, fmt.Errorf("源码类型不能为空")
	}

	// 源码类型必须提供位置
	switch strings.ToLower(sourceType) {
	case "git", "repo", "repository":
		if strings.TrimSpace(in.SourceURL) == "" {
			return nil, NodeStatusFailed, fmt.Errorf(
				"源码类型为 %s 但未提供 SourceURL：后续「构建发现」无从入手", sourceType)
		}
	case "local", "directory":
		if strings.TrimSpace(in.LocalPath) == "" {
			return nil, NodeStatusFailed, fmt.Errorf(
				"源码类型为 %s 但未提供 LocalPath", sourceType)
		}
	case "archive", "artifact", "image":
		// 由 SourceURL 或 LocalPath 任一提供即可
		if strings.TrimSpace(in.SourceURL) == "" && strings.TrimSpace(in.LocalPath) == "" {
			return nil, NodeStatusFailed, fmt.Errorf(
				"源码类型为 %s 但未提供 SourceURL 或 LocalPath", sourceType)
		}
	}

	// 生成程序 ID。
	//
	// 用名称派生（稳定、可读），而不是随机 ID：
	// 同一程序重复登记时应得到同一 ID（幂等），
	// 随机 ID 会让「重复登记」变成「注册了两个程序」。
	programID := "prg_" + sanitizeIDPart(name)

	return &RegisterProgramOutput{ProgramID: programID}, NodeStatusDone, nil
}

// sanitizeIDPart 把名称规范化为可做 ID 的片段。
//
// 只保留字母数字与短横线，其余替换为下划线：
// 中文名会变成下划线，但那比 ID 里出现空格/引号/路径分隔符安全得多
// （后者会直接破坏存储与 URL）。
func sanitizeIDPart(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		// 全是非 ASCII（如纯中文名）：用固定前缀保证 ID 非空
		out = "unnamed"
	}
	return out
}
