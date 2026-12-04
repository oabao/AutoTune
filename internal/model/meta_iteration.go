package model

import "time"

// MetaIteration 是 Meta-Optimizer 每一轮自动/手动迭代的持久化记录（表 meta_iterations）。
//
// 语义：一次优化闭环（收集历史 → LLM 提出策略改进 → 注册 CANDIDATE → 影子回放 → 晋级）
// 对应一行。与 MetaService.RunIteration 的返回值 MetaIterationResult 一一对应，额外补充
// 触发来源、时间戳与失败原因，使「定期自动进化」的历史可审计、可回放。
//
// Trigger 取值："schedule"（定时器触发）/ "manual"（HTTP 手动触发）。
// Config 存 LLM 给出的策略配置 JSON 快照，用 jsonb + serializer:json 避免 int→float64 往返失真。
type MetaIteration struct {
	ID           string                 `gorm:"primaryKey" json:"id"`
	StartedAt    time.Time              `json:"started_at"`
	FinishedAt   time.Time              `json:"finished_at"`
	Trigger      string                 `gorm:"size:32;index" json:"trigger"`
	HistoryCount int                    `json:"history_count"`
	StrategyType string                 `gorm:"size:64;index" json:"strategy_type"`
	StrategyID   string                 `gorm:"size:128" json:"strategy_id"`
	Version      int                    `json:"version"`
	ShadowPassed bool                   `json:"shadow_passed"`
	ShadowReason string                 `gorm:"type:text" json:"shadow_reason"`
	Promoted     bool                   `json:"promoted"`
	ReplayCount  int                    `json:"replay_count"`
	Skipped      int                    `json:"skipped"`
	Failed       bool                   `json:"failed"`
	Error        string                 `gorm:"type:text" json:"error"`
	Rationale    string                 `gorm:"type:text" json:"rationale"`
	Config       map[string]interface{} `gorm:"type:jsonb;serializer:json" json:"config"`
	// ReplayNotices 是本轮影子回放中发生的**降级**说明（一条一行、已按任务号去重），
	// 与 MetaIterationResult.ReplayNotices 同源。
	//
	// 为什么要单独一列：Promoted 只回答「结论是什么」，不回答「结论有多可信」。
	// 回放降级不阻断流程（老工件没记录门槛时回落当前 Adapter 声明），若只留在服务日志，
	// 历史里就只剩一个「已晋级」的漂亮结论，没人知道它其实是「用今天的手册重跑一遍」
	// 得来的（不许静默降级）。jsonb + serializer:json 与 Config 一致：
	// 字符串数组按 JSON 落盘，读写都不依赖分隔符猜测。
	ReplayNotices []string `gorm:"type:jsonb;serializer:json" json:"replay_notices,omitempty"`
}

// TableName 固定表名为 meta_iterations。
func (MetaIteration) TableName() string { return "meta_iterations" }

// NewMetaIteration 组装一条迭代记录（ID 全局唯一，前缀 metait_）。
//
// trigger 为空时兜底 "manual"，避免持久化出无来源的迭代行。
func NewMetaIteration(trigger string, startedAt time.Time) *MetaIteration {
	if trigger == "" {
		trigger = "manual"
	}
	return &MetaIteration{
		ID:        newID("metait_"),
		Trigger:   trigger,
		StartedAt: startedAt,
	}
}
