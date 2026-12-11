package model

import "time"

// 本文件定义 knowledge / artifact / worker 三个运行态包的持久化实体（P0）。
//
// 字段与领域包（internal/knowledge、internal/artifact、internal/worker）一一对应，
// 但 model 包不依赖任何领域包：复合字段用本文件内的「镜像 struct」而非领域类型，
// JSONB 列统一走 gorm 的 serializer:json 机制，避免 int→float64 等往返失真。

// KnowledgeScope 镜像 knowledge.Scope（语言/领域/运行时适用范围）。
type KnowledgeScope struct {
	ProgramID string   `json:"program_id,omitempty"`
	Language  []string `json:"language,omitempty"`
	Domain    []string `json:"domain,omitempty"`
	Runtime   []string `json:"runtime,omitempty"`
}

// KnowledgeValidity stores exact version lists and the parameter-removal rule.
type KnowledgeValidity struct {
	VerifiedVersions           []string `json:"verified_versions,omitempty"`
	UnverifiedVersions         []string `json:"unverified_versions,omitempty"`
	InvalidIfMissingParameters []string `json:"invalid_if_missing_parameters,omitempty"`
}

// KnowledgeEvidence 镜像 knowledge.Evidence（证据来源）。
type KnowledgeEvidence struct {
	SourceTaskID        string   `json:"source_task_id,omitempty"`
	SourceExperimentIDs []string `json:"source_experiment_ids,omitempty"`
	ArtifactIDs         []string `json:"artifact_ids,omitempty"`
}

// WorkerResources 镜像 worker.Resources（资源总额快照）。
type WorkerResources struct {
	CPUTotal          int `json:"cpu_total"`
	CPUAvailable      int `json:"cpu_available"`
	MemoryTotalMB     int `json:"memory_total_mb"`
	MemoryAvailableMB int `json:"memory_available_mb"`
}

// Knowledge 是知识库条目的持久化实体（表 knowledge_items）。
// Confidence 拆为 confidence_level / confidence_score 两个标量列。
type Knowledge struct {
	Source          string             `gorm:"size:32" json:"source,omitempty"`
	Hypothesis      string             `gorm:"type:text" json:"hypothesis,omitempty"`
	ExpectedDelta   map[string]float64 `gorm:"type:jsonb;serializer:json" json:"expected_delta,omitempty"`
	Validity        *KnowledgeValidity `gorm:"type:jsonb;serializer:json" json:"validity,omitempty"`
	ID              string             `gorm:"primaryKey" json:"id"`
	KnowledgeType   string             `gorm:"size:64;not null;index" json:"knowledge_type"`
	Title           string             `gorm:"size:512;not null" json:"title"`
	Description     string             `gorm:"type:text" json:"description"`
	Scope           KnowledgeScope     `gorm:"type:jsonb;serializer:json" json:"scope"`
	Evidence        KnowledgeEvidence  `gorm:"type:jsonb;serializer:json" json:"evidence"`
	ConfidenceLevel string             `gorm:"size:32;not null" json:"confidence_level"`
	ConfidenceScore float64            `json:"confidence_score"`
	Status          string             `gorm:"size:32;not null;default:ACTIVE;index" json:"status"`
	CreatedAt       time.Time          `json:"created_at"`
}

// TableName 固定表名为 knowledge_items。
func (Knowledge) TableName() string { return "knowledge_items" }

// ArtifactRecord 是产物元数据索引的持久化实体（表 artifact_index）。
// 精确镜像 artifact.Artifact，不复用休眠的 model.Artifact（语义不一致）。
type ArtifactRecord struct {
	ID           string    `gorm:"primaryKey" json:"id"`
	ExperimentID string    `gorm:"index;not null" json:"experiment_id"`
	CandidateID  string    `gorm:"index" json:"candidate_id"`
	Type         string    `gorm:"size:64;not null" json:"type"`
	Hash         string    `gorm:"size:128;not null" json:"hash"`
	Size         int64     `gorm:"not null" json:"size"`
	ContentType  string    `gorm:"size:128" json:"content_type"`
	StorageURI   string    `gorm:"type:text;not null" json:"storage_uri"`
	CreatedAt    time.Time `json:"created_at"`
}

// TableName 固定表名为 artifact_index。
func (ArtifactRecord) TableName() string { return "artifact_index" }

// WorkerRecord 是 Worker 注册信息快照的持久化实体（表 worker_registry）。
// 只存注册信息 + 最后心跳 + 状态快照，不持久化 lease（活体概念）。
type WorkerRecord struct {
	ID            string            `gorm:"primaryKey" json:"id"`
	WorkerVersion int               `gorm:"not null;default:0" json:"worker_version,omitempty"`
	Status        string            `gorm:"size:32;not null;default:OFFLINE;index" json:"status"`
	Resources     WorkerResources   `gorm:"type:jsonb;serializer:json" json:"resources"`
	Capabilities  []string          `gorm:"type:jsonb;serializer:json" json:"capabilities"`
	Labels        map[string]string `gorm:"type:jsonb;serializer:json" json:"labels"`
	LastHeartbeat time.Time         `json:"last_heartbeat"`
	CreatedAt     time.Time         `json:"created_at"`
	UpdatedAt     time.Time         `json:"updated_at"`
}

// TableName 固定表名为 worker_registry。
func (WorkerRecord) TableName() string { return "worker_registry" }

// CandidateVisibility mirrors the optimizer's proposal record in task event history.
type CandidateVisibility struct {
	CandidateID string `json:"candidate_id"`
	Stage       string `json:"stage"`
	Count       int    `json:"count"`
}

// TaskEvent 是任务 Agent 事件的持久化实体（表 task_events）。
//
// 语义与 controlplane.AgentEvent 一一对应：一次优化任务产生的全部事件按 Seq 升序
// 构成可回放的「事件时间线」，前端回放历史任务时读的就是这张表（而非内存态）。
//
// Round 表示事件所属的自回归轮次：0 表示不属于任何轮次（DISCOVERING / BASELINING /
// ANALYZING / 源码优化等阶段），1..N 表示第 N 轮迭代产生的事件。
// At 用 RFC3339 字符串存储，与 AgentEvent.At 的线上格式完全一致，避免时区/精度往返失真。
type TaskEvent struct {
	ID      string `gorm:"primaryKey" json:"id"`
	TaskID  string `gorm:"not null;index:idx_task_events_task_seq,priority:1" json:"task_id"`
	Seq     int    `gorm:"not null;index:idx_task_events_task_seq,priority:2" json:"seq"`
	Round   int    `gorm:"not null;default:0" json:"round,omitempty"`
	Role    string `gorm:"size:64;not null" json:"role"`
	Type    string `gorm:"size:64;not null" json:"type"`
	Stage   string `gorm:"size:64" json:"stage,omitempty"`
	Message string `gorm:"type:text" json:"message"`
	At      string `gorm:"size:64" json:"at"`

	Visibility *CandidateVisibility `gorm:"column:candidate_visibility;type:jsonb;serializer:json" json:"candidate_visibility,omitempty"`
}

// TableName 固定表名为 task_events。
func (TaskEvent) TableName() string { return "task_events" }

// NewTaskEvent 组装一条任务事件持久化实体（ID 全局唯一，前缀 evt_）。
func NewTaskEvent(taskID string, seq, round int, role, typ, stage, message, at string) *TaskEvent {
	return &TaskEvent{
		ID:      newID("evt_"),
		TaskID:  taskID,
		Seq:     seq,
		Round:   round,
		Role:    role,
		Type:    typ,
		Stage:   stage,
		Message: message,
		At:      at,
	}
}
