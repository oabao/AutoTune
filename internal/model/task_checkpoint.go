package model

import (
	"strconv"
	"time"
)

// TaskCheckpoint 是优化任务的检查点（支持「断点续跑」）。
//
// 背景：优化执行器（optimizer.Engine / agent.Runner）的迭代状态（已完成评价的候选、
// 已测过的配置 key、当前轮次、基线指标）原本只存在于进程内存，进程退出即全部丢失——
// 一个跑了两天的长任务重启后只能从头再来。检查点把这些「续跑所需的最小状态」按轮次
// 快照落库，重启后可从中断的下一轮继续。
//
// 设计取舍：
//   - 每轮结束写一条，而不是覆盖同一条：保留轮次演进轨迹，且「取 round 最大的一条」
//     语义天然幂等（某轮写失败不影响之前轮次仍可用）；
//   - Evals/Tested/Baseline 用 jsonb 原样存序列化结果：结构由 agent.Checkpoint 定义，
//     存储层不理解内容，避免存储层与执行器状态模型耦合；
//   - GoalHash 是目标（minimize/constraints/max_experiments）的稳定哈希，续跑时校验，
//     目标变了就不能拿旧结果背书新目标。
type TaskCheckpoint struct {
	ID     string `gorm:"primaryKey" json:"id"`
	TaskID string `gorm:"index;not null" json:"task_id"`
	// Round 表示「已完成到第几轮」，续跑从 Round+1 开始。
	Round int `gorm:"index;not null" json:"round"`
	// Evals 是已完成评价的候选快照（JSON 数组）。
	Evals []byte `gorm:"type:jsonb" json:"evals"`
	// Tested 是已测过的配置 key 列表（JSON 数组），续跑时用于跳过重复实验。
	Tested []byte `gorm:"type:jsonb" json:"tested"`
	// Baseline 是基线指标快照（JSON 对象），续跑时免去重新采集基线。
	Baseline       []byte `gorm:"type:jsonb" json:"baseline"`
	FrozenContract []byte `gorm:"type:jsonb" json:"frozen_contract,omitempty"`
	// GoalHash 是目标快照哈希（续跑时校验目标没变）。
	GoalHash  string    `gorm:"size:128;index" json:"goal_hash"`
	CreatedAt time.Time `json:"created_at"`
}

// CheckpointID 生成检查点主键：「ckpt_」+ taskID + 「_」+ round。
//
// 主键带上轮次，使「同一任务同一轮重复保存」是幂等 upsert
// （同一轮重跑失败后重试不会堆积重复行）。
func CheckpointID(taskID string, round int) string {
	return "ckpt_" + taskID + "_" + strconv.Itoa(round)
}

// NewTaskCheckpoint 创建一条检查点行（仅填主键与轮次，快照内容由调用方赋值）。
func NewTaskCheckpoint(taskID string, round int) *TaskCheckpoint {
	return &TaskCheckpoint{
		ID:        CheckpointID(taskID, round),
		TaskID:    taskID,
		Round:     round,
		CreatedAt: now(),
	}
}
