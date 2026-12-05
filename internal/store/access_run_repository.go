package store

import (
	"fmt"
	"time"

	"gorm.io/gorm/clause"

	"rsi-platform/internal/model"
)

// 本文件实现 ①-A 接入运行的持久化（表 access_runs / access_node_runs）。
//
// 为什么需要它：
//
//	①-A 的 24 个节点产物原本只存在于内存 AccessContext 里。
//	进程重启后整条接入链从零开始 —— 而接入包含人工填依赖、
//	人工审批契约这类**不可自动重放**的动作。
//
// 为什么保存用 upsert 而不是 insert：
//
//	恢复流程会重写同一条记录（把 RUNNING 改成 COMPLETED、补节点结果）。
//	写成纯 insert 时，第二次保存报唯一键冲突 ——
//	而恢复流程本身是故障处理路径，在最需要它工作的时候失败。

// SaveAccessRun 保存（或幂等更新）一次接入运行。
func (r *Repository) SaveAccessRun(run *model.AccessRun) error {
	if run == nil {
		return fmt.Errorf("接入运行记录为空")
	}
	if run.RunID == "" {
		return fmt.Errorf("接入运行缺 RunID")
	}
	if run.Attempt <= 0 {
		return fmt.Errorf("接入运行 Attempt 必须 > 0，实际 %d", run.Attempt)
	}
	if run.ID == "" {
		run.ID = model.AccessRunID(run.RunID, run.Attempt)
	}
	run.UpdatedAt = time.Now().UTC()
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"program_id", "status", "context_snapshot",
			"started_at", "completed_at", "updated_at",
		}),
	}).Create(run).Error
}

// LoadAccessRun 按 (runID, attempt) 读取一次接入运行。
//
// 查不到时返回明确错误而不是空结构：返回空结构会让调用方
// 把「不存在」当成「存在但全空」，进而用一份空白上下文恢复 ——
// 表现为「恢复到一半发现字段全没了」。
func (r *Repository) LoadAccessRun(runID string, attempt int) (*model.AccessRun, error) {
	var run model.AccessRun
	err := r.db.Where("run_id = ? AND attempt = ?", runID, attempt).First(&run).Error
	if err != nil {
		return nil, fmt.Errorf("读取接入运行 %s#%d 失败: %w", runID, attempt, err)
	}
	return &run, nil
}

// LoadLatestAccessRun 读取某次接入最新 attempt 的记录。
//
// 恢复时优先用它：恢复要的是「最近一次运行到哪了」，
// 而不是「第 1 次运行到哪了」。
func (r *Repository) LoadLatestAccessRun(runID string) (*model.AccessRun, error) {
	var run model.AccessRun
	err := r.db.Where("run_id = ?", runID).Order("attempt DESC").First(&run).Error
	if err != nil {
		return nil, fmt.Errorf("读取接入运行 %s 的最新记录失败: %w", runID, err)
	}
	return &run, nil
}

// SaveAccessNodeRun 保存（或幂等更新）一条节点执行记录。
func (r *Repository) SaveAccessNodeRun(nr *model.AccessNodeRun) error {
	if nr == nil {
		return fmt.Errorf("节点执行记录为空")
	}
	if nr.AccessRunID == "" {
		return fmt.Errorf("节点执行记录缺 AccessRunID")
	}
	if nr.NodeNo <= 0 {
		return fmt.Errorf("节点序号必须 > 0，实际 %d", nr.NodeNo)
	}
	if nr.NodeCode == "" {
		return fmt.Errorf("节点缺 NodeCode：跨版本对齐依赖它（节点顺序调整时 node_no 会变）")
	}
	if nr.ID == "" {
		nr.ID = model.AccessNodeRunID(nr.AccessRunID, nr.NodeNo)
	}
	if nr.Attempt <= 0 {
		nr.Attempt = 1
	}
	nr.UpdatedAt = time.Now().UTC()
	return r.db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"node_code", "status", "attempt",
			"input_snapshot", "output_snapshot",
			"error_code", "error_reason",
			"started_at", "completed_at", "updated_at",
		}),
	}).Create(nr).Error
}

// ListAccessNodeRuns 列出某次运行的全部节点记录，**按 node_no 升序**。
//
// 必须有序：恢复时是从节点 2 继续还是从节点 19 继续，
// 取决于最后一个已完成节点是谁。乱序返回会让恢复从错误的节点开始。
func (r *Repository) ListAccessNodeRuns(accessRunID string) ([]model.AccessNodeRun, error) {
	if accessRunID == "" {
		return nil, fmt.Errorf("缺 AccessRunID")
	}
	var list []model.AccessNodeRun
	if err := r.db.Where("access_run_id = ?", accessRunID).
		Order("node_no ASC").Find(&list).Error; err != nil {
		return nil, fmt.Errorf("列出节点执行记录失败: %w", err)
	}
	return list, nil
}
