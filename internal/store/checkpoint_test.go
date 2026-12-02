package store

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"rsi-platform/internal/model"
)

// newCheckpointRow 构造一条检查点行（内容带轮次标记，便于断言取到的是最新一条）。
func newCheckpointRow(taskID string, round int) *model.TaskCheckpoint {
	row := model.NewTaskCheckpoint(taskID, round)
	n := strconv.Itoa(round)
	row.Evals = []byte(`[{"candidate_id":"cand-` + n + `"}]`)
	row.Tested = []byte(`["key-` + n + `"]`)
	row.Baseline = []byte(`{"cpu_seconds":` + n + `}`)
	row.GoalHash = "hash-" + n
	return row
}

// TestSaveTaskCheckpointAndLoadLatest 验证按轮次落库后能取到 round 最大的检查点。
func TestSaveTaskCheckpointAndLoadLatest(t *testing.T) {
	repo := newTestRepo(t)

	for round := 1; round <= 3; round++ {
		if err := repo.SaveTaskCheckpoint(newCheckpointRow("task-1", round)); err != nil {
			t.Fatalf("保存第 %d 轮检查点失败: %v", round, err)
		}
	}

	got, err := repo.LoadLatestCheckpoint("task-1")
	if err != nil {
		t.Fatalf("读取最新检查点失败: %v", err)
	}
	if got.Round != 3 {
		t.Fatalf("应取 round 最大的一条（3），实际 %d", got.Round)
	}
	if got.GoalHash != "hash-3" {
		t.Errorf("目标哈希不符: %s", got.GoalHash)
	}
	if !strings.Contains(string(got.Evals), "cand-3") {
		t.Errorf("候选快照不符: %s", got.Evals)
	}
	if !strings.Contains(string(got.Tested), "key-3") {
		t.Errorf("已测配置不符: %s", got.Tested)
	}
	if !strings.Contains(string(got.Baseline), "3") {
		t.Errorf("基线快照不符: %s", got.Baseline)
	}
}

// TestSaveTaskCheckpointIsIdempotent 验证同轮重复保存是覆盖而非新增行。
func TestSaveTaskCheckpointIsIdempotent(t *testing.T) {
	repo := newTestRepo(t)

	first := newCheckpointRow("task-1", 1)
	if err := repo.SaveTaskCheckpoint(first); err != nil {
		t.Fatalf("首次保存失败: %v", err)
	}
	second := newCheckpointRow("task-1", 1)
	second.Evals = []byte(`[{"candidate_id":"cand-retry"}]`)
	second.GoalHash = "hash-retry"
	if err := repo.SaveTaskCheckpoint(second); err != nil {
		t.Fatalf("重复保存失败: %v", err)
	}

	list, err := repo.ListTaskCheckpoints("task-1")
	if err != nil {
		t.Fatalf("列出检查点失败: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("同轮重复保存应只留 1 行，实际 %d", len(list))
	}
	if !strings.Contains(string(list[0].Evals), "cand-retry") || list[0].GoalHash != "hash-retry" {
		t.Errorf("重复保存应覆盖为最新内容: %+v", list[0])
	}
}

// TestListTaskCheckpointsSortedByRound 验证列表按轮次升序（供前端画轮次轨迹）。
func TestListTaskCheckpointsSortedByRound(t *testing.T) {
	repo := newTestRepo(t)

	// 乱序写入，读取时应按 round 升序。
	for _, round := range []int{3, 1, 2} {
		if err := repo.SaveTaskCheckpoint(newCheckpointRow("task-1", round)); err != nil {
			t.Fatalf("保存第 %d 轮失败: %v", round, err)
		}
	}
	if err := repo.SaveTaskCheckpoint(newCheckpointRow("task-other", 9)); err != nil {
		t.Fatalf("保存其它任务检查点失败: %v", err)
	}

	list, err := repo.ListTaskCheckpoints("task-1")
	if err != nil {
		t.Fatalf("列出检查点失败: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("应只返回本任务的 3 条，实际 %d", len(list))
	}
	for i, want := range []int{1, 2, 3} {
		if list[i].Round != want {
			t.Errorf("第 %d 条轮次应为 %d，实际 %d", i, want, list[i].Round)
		}
	}
}

// TestLoadLatestCheckpointMissing 验证无检查点时返回 ErrNotFound（上层据此提示「请用 Rerun」）。
func TestLoadLatestCheckpointMissing(t *testing.T) {
	repo := newTestRepo(t)
	if _, err := repo.LoadLatestCheckpoint("task-none"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("无检查点应返回 ErrNotFound，got %v", err)
	}
	list, err := repo.ListTaskCheckpoints("task-none")
	if err != nil {
		t.Fatalf("空列表不应报错，got %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("应为空列表，实际 %d", len(list))
	}
}

// TestSaveTaskCheckpointValidatesInput 验证空 ID / 空任务 ID 被拒绝（防止脏写）。
func TestSaveTaskCheckpointValidatesInput(t *testing.T) {
	repo := newTestRepo(t)
	if err := repo.SaveTaskCheckpoint(nil); err == nil {
		t.Error("nil 行应报错")
	}
	if err := repo.SaveTaskCheckpoint(&model.TaskCheckpoint{}); err == nil {
		t.Error("空 ID 应报错")
	}
	if err := repo.SaveTaskCheckpoint(&model.TaskCheckpoint{ID: "ckpt_x"}); err == nil {
		t.Error("空任务 ID 应报错")
	}
}
