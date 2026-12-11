package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/agent"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
)

// errCheckpointUnavailable 表示检查点存储未接线（数据库不可用时的降级态）。
var errCheckpointUnavailable = errors.New("检查点存储不可用（数据库未接线）")

// checkpointStore 是 agent.CheckpointStore 的 PostgreSQL 实现。
//
// 存储层只负责「把快照按轮次存好、按任务取最新」，不理解 Evals/Tested 的业务含义：
// 那两个字段是 agent 包状态模型的序列化结果，语义归执行器所有。
type checkpointStore struct {
	repo *store.Repository
}

// 编译期断言：检查点存储实现 agent 侧接口（依赖方向：controlplane → agent）。
var _ agent.CheckpointStore = (*checkpointStore)(nil)

// NewCheckpointStore 创建检查点存储（repo 为 nil 时退化为不可用实现：读返回空、写返回错误）。
func NewCheckpointStore(repo *store.Repository) agent.CheckpointStore {
	return &checkpointStore{repo: repo}
}

// SaveCheckpoint 把一轮的检查点快照写入 task_checkpoints（同任务同轮幂等覆盖）。
func (s *checkpointStore) SaveCheckpoint(ctx context.Context, ckpt *agent.Checkpoint) error {
	if ckpt == nil {
		return errors.New("SaveCheckpoint: 检查点不能为空")
	}
	if s == nil || s.repo == nil {
		return errCheckpointUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	row, err := checkpointToRow(ckpt)
	if err != nil {
		return err
	}
	if err := s.repo.SaveTaskCheckpoint(row); err != nil {
		return fmt.Errorf("保存检查点失败: %w", err)
	}
	return nil
}

// LoadLatest 读取某任务最新的检查点；无检查点返回 (nil, nil)。
func (s *checkpointStore) LoadLatest(ctx context.Context, taskID string) (*agent.Checkpoint, error) {
	if s == nil || s.repo == nil {
		return nil, nil
	}
	if strings.TrimSpace(taskID) == "" {
		return nil, errors.New("LoadLatest: 任务 ID 不能为空")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	row, err := s.repo.LoadLatestCheckpoint(taskID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil // 「没有检查点」不是错误，由调用方决定提示文案
		}
		return nil, fmt.Errorf("读取检查点失败: %w", err)
	}
	return checkpointFromRow(row)
}

// List 返回某任务的全部检查点摘要（按轮次升序），供 API 展示轮次轨迹。
func (s *checkpointStore) List(ctx context.Context, taskID string) ([]CheckpointSummary, error) {
	if s == nil || s.repo == nil {
		return nil, errCheckpointUnavailable
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
	rows, err := s.repo.ListTaskCheckpoints(taskID)
	if err != nil {
		return nil, fmt.Errorf("读取检查点列表失败: %w", err)
	}
	out := make([]CheckpointSummary, 0, len(rows))
	for i := range rows {
		out = append(out, summarizeCheckpoint(&rows[i]))
	}
	return out, nil
}

// checkpointToRow 把 agent 侧检查点序列化为 DB 行（jsonb 字段保证是 [] / {} 而非 null）。
func checkpointToRow(ckpt *agent.Checkpoint) (*model.TaskCheckpoint, error) {
	evals, err := marshalJSONArray(ckpt.Evals)
	if err != nil {
		return nil, fmt.Errorf("序列化候选快照失败: %w", err)
	}
	tested, err := marshalJSONArray(ckpt.Tested)
	if err != nil {
		return nil, fmt.Errorf("序列化已测配置失败: %w", err)
	}
	baseline, err := marshalJSONObject(ckpt.Baseline)
	if err != nil {
		return nil, fmt.Errorf("序列化基线指标失败: %w", err)
	}
	row := model.NewTaskCheckpoint(ckpt.TaskID, ckpt.Round)
	row.Evals = evals
	row.Tested = tested
	row.Baseline = baseline
	row.GoalHash = ckpt.GoalHash
	if ckpt.FrozenContract != nil {
		row.FrozenContract, err = json.Marshal(ckpt.FrozenContract)
		if err != nil {
			return nil, err
		}
	}
	return row, nil
}

// checkpointFromRow 把 DB 行反序列化为 agent 侧检查点。
func checkpointFromRow(row *model.TaskCheckpoint) (*agent.Checkpoint, error) {
	if row == nil {
		return nil, nil
	}
	ckpt := &agent.Checkpoint{TaskID: row.TaskID, Round: row.Round, GoalHash: row.GoalHash}
	if len(row.FrozenContract) > 0 {
		if err := json.Unmarshal(row.FrozenContract, &ckpt.FrozenContract); err != nil {
			return nil, fmt.Errorf("解析冻结契约失败: %w", err)
		}
	}
	if len(row.Evals) > 0 {
		if err := json.Unmarshal(row.Evals, &ckpt.Evals); err != nil {
			return nil, fmt.Errorf("解析检查点候选快照失败: %w", err)
		}
	}
	if len(row.Tested) > 0 {
		if err := json.Unmarshal(row.Tested, &ckpt.Tested); err != nil {
			return nil, fmt.Errorf("解析检查点已测配置失败: %w", err)
		}
	}
	if len(row.Baseline) > 0 {
		if err := json.Unmarshal(row.Baseline, &ckpt.Baseline); err != nil {
			return nil, fmt.Errorf("解析检查点基线失败: %w", err)
		}
	}
	return ckpt, nil
}

// marshalJSONArray 序列化为 JSON 数组（nil → []），避免 jsonb 里出现 null。
func marshalJSONArray(v interface{}) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || string(b) == "null" {
		return []byte("[]"), nil
	}
	return b, nil
}

// marshalJSONObject 序列化为 JSON 对象（nil → {}），避免 jsonb 里出现 null。
func marshalJSONObject(v interface{}) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if len(b) == 0 || string(b) == "null" {
		return []byte("{}"), nil
	}
	return b, nil
}

// CheckpointSummary 是检查点的展示摘要（GET /api/v1/tasks/:id/checkpoints）。
type CheckpointSummary struct {
	Round     int    `json:"round"`
	CreatedAt string `json:"created_at"`
	Evals     int    `json:"evals"`
	Tested    int    `json:"tested"`
	GoalHash  string `json:"goal_hash,omitempty"`
}

// summarizeCheckpoint 统计一条检查点行的规模（不暴露候选内容，只给前端看进度）。
func summarizeCheckpoint(row *model.TaskCheckpoint) CheckpointSummary {
	out := CheckpointSummary{Round: row.Round, GoalHash: row.GoalHash}
	if !row.CreatedAt.IsZero() {
		out.CreatedAt = row.CreatedAt.Format(time.RFC3339)
	}
	var evals []json.RawMessage
	if len(row.Evals) > 0 && json.Unmarshal(row.Evals, &evals) == nil {
		out.Evals = len(evals)
	}
	var tested []string
	if len(row.Tested) > 0 && json.Unmarshal(row.Tested, &tested) == nil {
		out.Tested = len(tested)
	}
	return out
}

// CheckpointHandler 提供「检查点查询」与「从检查点续跑」两个 API。
type CheckpointHandler struct {
	runner *Runner
	store  *checkpointStore
}

// NewCheckpointHandler 创建检查点处理器（repo 为 nil 时查询降级为 503、续跑报未启用）。
func NewCheckpointHandler(runner *Runner, repo *store.Repository) *CheckpointHandler {
	return &CheckpointHandler{runner: runner, store: &checkpointStore{repo: repo}}
}

// Register 把 API 注册到业务鉴权路由组（`/api/v1` + RequireAuth）。
func (h *CheckpointHandler) Register(api *gin.RouterGroup) {
	api.POST("/tasks/:id/resume", h.Resume)
	api.GET("/tasks/:id/checkpoints", h.List)
}

// Resume 从最新检查点续跑一个被中断/失败的任务。
//
// 成功返回 {task_id, resumed_from_round, evals_restored}；失败按原因返回 400/404/503：
// 无检查点、状态不允许、目标已变更都是「不可续跑」这一类，前端据此提示改用 Rerun。
func (h *CheckpointHandler) Resume(c *gin.Context) {
	taskID := c.Param("id")
	task, err := h.runner.ResumeTask(c.Request.Context(), taskID)
	if err != nil {
		writeResumeError(c, err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{
		"task_id":            task.TaskID,
		"resumed_from_round": task.ResumedFromRound,
		"evals_restored":     task.EvalsRestored,
	})
}

// List 列出某任务的全部检查点（round / created_at / evals 数）。
func (h *CheckpointHandler) List(c *gin.Context) {
	taskID := c.Param("id")
	list, err := h.store.List(c.Request.Context(), taskID)
	if err != nil {
		if errors.Is(err, errCheckpointUnavailable) {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "数据库不可用", "code": "DB_UNAVAILABLE"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "code": "INTERNAL"})
		return
	}
	if list == nil {
		list = []CheckpointSummary{}
	}
	c.JSON(http.StatusOK, gin.H{"task_id": taskID, "checkpoints": list})
}

// writeResumeError 把续跑错误映射为统一错误体（前端据 code 给出明确提示）。
func writeResumeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrUnknownTask):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error(), "code": "TASK_NOT_FOUND"})
	case errors.Is(err, ErrNoCheckpoint):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "NO_CHECKPOINT"})
	case errors.Is(err, ErrResumeNotAllowed):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "TASK_NOT_RESUMABLE"})
	case errors.Is(err, agent.ErrGoalChanged):
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "GOAL_CHANGED"})
	case errors.Is(err, ErrCheckpointDisabled):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error(), "code": "CHECKPOINT_DISABLED"})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "code": "INTERNAL"})
	}
}
