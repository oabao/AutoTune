package model

import (
	"strconv"
	"time"
)

// AccessRun 是一次 ①-A 接入运行的整体记录（表 access_runs）。
//
// 为什么必须有这张表：
//
//	①-A 的 24 个节点产物原本只存在于内存 AccessContext 里。
//	进程重启后整条接入链从零开始 —— 而接入包含人工填依赖、
//	人工审批契约这类**不可自动重放**的动作，重来一遍成本极高，
//	且「上一轮为什么没通过」永远查不到。
//
// 为什么状态存成一列而不是解析 context_snapshot：
//
//	「这次接入到底完成到哪一步」是最常查的问题，必须能走索引。
//	埋在 jsonb 里只能全表扫着解析。
//
// 唯一约束 (run_id, attempt)：
//
//	重跑整个 ①-A 时 attempt 递增，两轮是两条独立记录 ——
//	覆盖上一轮的话，「上次为什么失败」就没了。
//	而同一轮重复保存必须是幂等更新：恢复流程会重写同一条，
//	写成插入时报唯一键冲突，会在最需要它工作的时候失败。
type AccessRun struct {
	ID        string `gorm:"primaryKey;size:160" json:"id"`
	RunID     string `gorm:"size:128;not null;uniqueIndex:uk_ar_run_attempt,priority:1;index:idx_ar_program" json:"run_id"`
	ProgramID string `gorm:"size:128;not null;index:idx_ar_program,priority:2" json:"program_id"`
	// Attempt 是本次接入的运行序号（重跑整个 ①-A 时递增，从 1 开始）。
	Attempt int `gorm:"not null;uniqueIndex:uk_ar_run_attempt,priority:2" json:"attempt"`

	// Status 取值 RUNNING / COMPLETED / FAILED / CANCELLED。
	//
	// 必须与节点状态分开：一次运行可能「节点全 PASS 但最后汇总失败」
	// （如基线漂移超标），也可能「某节点 FAILED 但整体已被人工取消」。
	Status string `gorm:"size:32;not null;index:idx_ar_status" json:"status"`

	// ContextSnapshot 是 AccessContext 的 JSON 序列化快照。
	//
	// 存整份上下文而不是拆成列：上下文有 15 个字段且会继续演进，
	// 拆列每加一个字段就要写一次迁移。而它只在恢复时整体读一次，
	// 不存在「按上下文字段过滤」的查询需求（那些需求查节点表）。
	ContextSnapshot []byte `gorm:"type:jsonb" json:"context_snapshot"`

	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// TableName 固定表名。
func (AccessRun) TableName() string { return "access_runs" }

// AccessRunID 生成主键：「ar_」+ runID + 「_」+ attempt。
//
// 主键带上 attempt，使「同一 run 同一 attempt 重复保存」是幂等 upsert
// （恢复流程会重写同一条，不能堆出重复行）。
func AccessRunID(runID string, attempt int) string {
	return "ar_" + runID + "_" + strconv.Itoa(attempt)
}

// NewAccessRun 创建一条接入运行记录（仅填主键与基本字段，其余由调用方赋值）。
func NewAccessRun(runID, programID string, attempt int) *AccessRun {
	now := time.Now().UTC()
	return &AccessRun{
		ID:        AccessRunID(runID, attempt),
		RunID:     runID,
		ProgramID: programID,
		Attempt:   attempt,
		Status:    "RUNNING",
		StartedAt: &now,
		CreatedAt: now,
		UpdatedAt: now,
	}
}

// AccessNodeRun 是 ①-A 某个节点在某次运行中的执行记录（表 access_node_runs）。
//
// 为什么节点要单独一张表、而不是塞进 access_runs 的 jsonb：
//
//	「节点 19 到底是 PASS 还是 SKIPPED」是审计与恢复最常问的问题。
//	塞进一个 blob 时只能整份读出来解析；拆成一表后 status 是可索引的列，
//	且每个节点的输入输出快照可以独立追加，不会让主记录膨胀到几 MB。
//
// 唯一约束 (access_run_id, node_no) 与 (access_run_id, node_code)：
//
//	同一次运行里同一节点只能有一条记录。允许两条的话，
//	恢复时不知道该信哪条 —— 而「信错了」意味着从错误节点继续。
type AccessNodeRun struct {
	ID          string `gorm:"primaryKey;size:192" json:"id"`
	AccessRunID string `gorm:"size:160;not null;index:idx_anr_run_node,priority:1;uniqueIndex:uk_anr_run_node,priority:1;uniqueIndex:uk_anr_run_code,priority:1" json:"access_run_id"`

	// NodeNo 是节点序号（1~24）。
	NodeNo int `gorm:"not null;index:idx_anr_run_node,priority:2;uniqueIndex:uk_anr_run_node,priority:2" json:"node_no"`
	// NodeCode 是稳定机器码，供跨版本对齐（节点顺序调整时 node_no 会变）。
	NodeCode string `gorm:"size:64;not null;uniqueIndex:uk_anr_run_code,priority:2" json:"node_code"`

	// Status 取值 PENDING / RUNNING / PASSED / FAILED / SKIPPED / BLOCKED。
	Status string `gorm:"size:32;not null;index:idx_anr_status" json:"status"`

	// Attempt 是该节点自身的执行次数（节点内重试，不产生新的 access_run）。
	Attempt int `gorm:"not null;default:1" json:"attempt"`

	// InputSnapshot / OutputSnapshot 是该节点的入参与产物快照。
	InputSnapshot  []byte `gorm:"type:jsonb" json:"input_snapshot"`
	OutputSnapshot []byte `gorm:"type:jsonb" json:"output_snapshot"`

	// ErrorCode 是稳定机器码（如 WORKPOINT_NOT_REACHED），供前端分流。
	// ErrorReason 是给人看的中文原因。
	//
	// 两者必须都存：只存 status=FAILED 时，审计分不清
	// 「工作点未达标」还是「依赖断了」，而这两者处置完全不同。
	ErrorCode   string `gorm:"size:128" json:"error_code"`
	ErrorReason string `gorm:"type:text" json:"error_reason"`

	StartedAt   *time.Time `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// TableName 固定表名。
func (AccessNodeRun) TableName() string { return "access_node_runs" }

// AccessNodeRunID 生成主键：「anr_」+ accessRunID + 「_」+ nodeNo。
//
// 与唯一约束 (access_run_id, node_no) 配合，使同节点重复保存幂等。
func AccessNodeRunID(accessRunID string, nodeNo int) string {
	return "anr_" + accessRunID + "_" + strconv.Itoa(nodeNo)
}

// NewAccessNodeRun 创建一条节点执行记录。
func NewAccessNodeRun(accessRunID string, nodeNo int, nodeCode string) *AccessNodeRun {
	now := time.Now().UTC()
	return &AccessNodeRun{
		ID:          AccessNodeRunID(accessRunID, nodeNo),
		AccessRunID: accessRunID,
		NodeNo:      nodeNo,
		NodeCode:    nodeCode,
		Status:      "PENDING",
		Attempt:     1,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
}
