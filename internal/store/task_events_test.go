package store

import (
	"testing"

	"rsi-platform/internal/model"
)

// TestCreateAndListTaskEvents 验证任务事件落库后能按 seq 升序读回（回放的顺序契约）。
func TestCreateAndListTaskEvents(t *testing.T) {
	repo := newTestRepo(t)

	// 故意乱序写入，验证读取顺序由 seq 决定而非插入顺序。
	rows := []*model.TaskEvent{
		model.NewTaskEvent("task-a", 3, 1, "evaluator", "evaluation", "EVALUATING", "候选评价完成", "2026-01-01T00:00:03Z"),
		model.NewTaskEvent("task-a", 1, 0, "planner", "status", "DISCOVERING", "开始发现参数", "2026-01-01T00:00:01Z"),
		model.NewTaskEvent("task-a", 2, 1, "optimizer", "status", "OPTIMIZING", "第 1 轮生成候选", "2026-01-01T00:00:02Z"),
	}
	for _, row := range rows {
		if err := repo.CreateTaskEvent(row); err != nil {
			t.Fatalf("事件落库失败: %v", err)
		}
	}

	got, err := repo.ListTaskEvents("task-a")
	if err != nil {
		t.Fatalf("事件读取失败: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("应读回 3 条事件，实际 %d", len(got))
	}
	for i, want := range []int{1, 2, 3} {
		if got[i].Seq != want {
			t.Fatalf("第 %d 条事件 seq 应为 %d，实际 %d", i, want, got[i].Seq)
		}
	}
	if got[0].Round != 0 {
		t.Errorf("DISCOVERING 事件 Round 应为 0，实际 %d", got[0].Round)
	}
	if got[1].Round != 1 || got[2].Round != 1 {
		t.Errorf("第 1 轮事件 Round 应为 1，实际 %d/%d", got[1].Round, got[2].Round)
	}
	if got[1].Message != "第 1 轮生成候选" || got[1].Role != "optimizer" || got[1].Stage != "OPTIMIZING" {
		t.Errorf("事件字段往返不一致: %+v", got[1])
	}
	if got[1].At != "2026-01-01T00:00:02Z" {
		t.Errorf("At 应原样保存，实际 %q", got[1].At)
	}
}

// TestListTaskEventsIsolatedByTask 验证事件按任务隔离（不会串到别的任务）。
func TestListTaskEventsIsolatedByTask(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.CreateTaskEvent(model.NewTaskEvent("task-x", 1, 0, "planner", "status", "CREATED", "x", "t")); err != nil {
		t.Fatalf("落库失败: %v", err)
	}
	if err := repo.CreateTaskEvent(model.NewTaskEvent("task-y", 1, 0, "planner", "status", "CREATED", "y", "t")); err != nil {
		t.Fatalf("落库失败: %v", err)
	}

	got, err := repo.ListTaskEvents("task-x")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if len(got) != 1 || got[0].TaskID != "task-x" {
		t.Fatalf("task-x 应只有自己的 1 条事件，实际 %+v", got)
	}

	empty, err := repo.ListTaskEvents("task-unknown")
	if err != nil {
		t.Fatalf("读取失败: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("未知任务应返回空列表，实际 %d 条", len(empty))
	}
}
