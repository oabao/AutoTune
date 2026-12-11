package controlplane

import (
	"errors"
	"testing"
	"time"

	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
	"rsi-platform/internal/store"
)

// fakeEventStore 是 eventStore 的可控假实现：记录写入行，可注入错误。
type fakeEventStore struct {
	rows []*model.TaskEvent
	err  error
}

func (f *fakeEventStore) CreateTaskEvent(row *model.TaskEvent) error {
	if f.err != nil {
		return f.err
	}
	f.rows = append(f.rows, row)
	return nil
}

// newRunnerWithTask 构造一个「内存中已有任务、带 broker」的 Runner（不启动真实优化执行）。
func newRunnerWithTask(t *testing.T, taskID string, es eventStore) *Runner {
	t.Helper()
	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, nil, nil)
	if es != nil {
		r.SetEventStore(es)
	}
	r.mu.Lock()
	r.tasks[taskID] = &Task{TaskID: taskID, Status: "CREATED", Events: []AgentEvent{}}
	r.brokers[taskID] = newEventBroker()
	r.mu.Unlock()
	return r
}

// TestRunnerEmitPersistsEventBeforeBroadcast 验证 emit 把事件落库（含 Round）并同时推 SSE。
func TestRunnerEmitPersistsEventBeforeBroadcast(t *testing.T) {
	const taskID = "task-evt-1"
	fs := &fakeEventStore{}
	r := newRunnerWithTask(t, taskID, fs)

	hist, ch, cancel, ok := r.Subscribe(taskID)
	if !ok {
		t.Fatal("任务应可订阅")
	}
	defer cancel()
	if len(hist) != 0 {
		t.Fatalf("初始应无历史事件，实际 %d", len(hist))
	}

	r.emit(taskID, AgentEvent{Role: "optimizer", Type: "status", Stage: "ITERATING", Round: 2, Message: "第 2 轮生成候选"})

	// 落库：seq 由 Runner 分配（从 1 开始），Round 原样写入。
	if len(fs.rows) != 1 {
		t.Fatalf("应落库 1 条事件，实际 %d", len(fs.rows))
	}
	row := fs.rows[0]
	if row.TaskID != taskID || row.Seq != 1 || row.Round != 2 {
		t.Fatalf("落库行不符合预期: %+v", row)
	}
	if row.Role != "optimizer" || row.Stage != "ITERATING" || row.Message != "第 2 轮生成候选" {
		t.Fatalf("落库行字段不符合预期: %+v", row)
	}
	if row.At == "" {
		t.Error("落库行应带时间戳")
	}
	if row.ID == "" || row.ID[:4] != "evt_" {
		t.Errorf("事件 ID 应有 evt_ 前缀，实际 %q", row.ID)
	}

	// 内存态：同一事件也能从任务历史读到。
	if hist2, found := r.EventHistory(taskID); !found || len(hist2) != 1 || hist2[0].Round != 2 {
		t.Fatalf("内存态事件不符合预期: %+v", hist2)
	}

	// SSE：订阅者应收到同一事件（实时推送不被落库破坏）。
	select {
	case e := <-ch:
		if e.Seq != 1 || e.Round != 2 || e.Message != "第 2 轮生成候选" {
			t.Fatalf("SSE 推送事件不符合预期: %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("SSE 未推送事件")
	}
}

// TestRunnerEmitPersistFailureDoesNotBreakTask 验证落库失败只记日志：事件仍在内存态可读、SSE 仍推送、任务不中断。
func TestRunnerEmitPersistFailureDoesNotBreakTask(t *testing.T) {
	const taskID = "task-evt-2"
	fs := &fakeEventStore{err: errors.New("db down")}
	r := newRunnerWithTask(t, taskID, fs)

	_, ch, cancel, ok := r.Subscribe(taskID)
	if !ok {
		t.Fatal("任务应可订阅")
	}
	defer cancel()

	// 落库必定失败，但 emit 不应 panic 也不应中断后续事件。
	r.emit(taskID, AgentEvent{Role: "planner", Type: "status", Stage: "DISCOVERING", Message: "第一次"})
	r.emit(taskID, AgentEvent{Role: "planner", Type: "status", Stage: "BASELINING", Round: 1, Message: "第二次"})

	hist, found := r.EventHistory(taskID)
	if !found || len(hist) != 2 {
		t.Fatalf("落库失败时内存态仍应保留 2 条事件，实际 %+v", hist)
	}
	if hist[0].Seq != 1 || hist[1].Seq != 2 {
		t.Errorf("seq 应连续分配，实际 %d/%d", hist[0].Seq, hist[1].Seq)
	}
	if hist[1].Round != 1 {
		t.Errorf("第二条事件 Round 应为 1，实际 %d", hist[1].Round)
	}

	for i := 0; i < 2; i++ {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("第 %d 条事件未通过 SSE 推送", i+1)
		}
	}

	// 任务状态未被落库失败污染（仍随 stage 正常推进）。
	if got := r.mustTask(t, taskID).Status; got != "BASELINING" {
		t.Errorf("任务状态应推进到 BASELINING，实际 %q", got)
	}
}

// TestRunnerObserverPassesRound 验证 optimizer.Event.Round 经 observer 透传到 AgentEvent。
func TestRunnerObserverPassesRound(t *testing.T) {
	const taskID = "task-evt-3"
	fs := &fakeEventStore{}
	r := newRunnerWithTask(t, taskID, fs)

	obs := r.observer(taskID)
	obs(optimizer.Event{Role: "optimizer", Type: "status", Stage: "ITERATING", Round: 3, Message: "第 3 轮"})
	obs(optimizer.Event{Role: "planner", Type: "status", Stage: "DISCOVERING", Message: "无轮次阶段"})

	hist, found := r.EventHistory(taskID)
	if !found || len(hist) != 2 {
		t.Fatalf("应有 2 条事件，实际 %+v", hist)
	}
	if hist[0].Round != 3 {
		t.Errorf("轮次事件 Round 应为 3，实际 %d", hist[0].Round)
	}
	if hist[1].Round != 0 {
		t.Errorf("非轮次阶段 Round 应为 0，实际 %d", hist[1].Round)
	}
	if len(fs.rows) != 2 || fs.rows[0].Round != 3 || fs.rows[1].Round != 0 {
		t.Fatalf("落库 Round 未透传: %+v", fs.rows)
	}
}

// TestRunnerEmitToDBAndReplay 走真实 PostgreSQL：emit → 事件表 → 回放 API 数据源可读到。
func TestRunnerEmitToDBAndReplay(t *testing.T) {
	db := cpTestDB(t)
	if err := store.Migrate(db); err != nil {
		t.Fatalf("Migrate 失败: %v", err)
	}
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	repo := store.NewRepository(db)
	persister := NewPersister(repo)

	// 建任务行（回放 API 需要任务存在）。
	task := model.NewTask("org_e2e", "prj_e2e", "prg_e2e", "pvr_e2e", "goal_e2e", "wl_e2e", "cc_e2e", "事件回放任务")
	if err := repo.Create(task); err != nil {
		t.Fatalf("任务落库失败: %v", err)
	}

	r := NewRunner(NewRegistry(t.TempDir(), t.TempDir()), nil, persister, nil)
	r.mu.Lock()
	r.tasks[task.ID] = &Task{TaskID: task.ID, Status: "CREATED", Events: []AgentEvent{}}
	r.brokers[task.ID] = newEventBroker()
	r.mu.Unlock()

	r.emit(task.ID, AgentEvent{Role: "planner", Type: "status", Stage: "DISCOVERING", Message: "开始"})
	r.observer(task.ID)(optimizer.Event{
		Role: "optimizer", Type: "status", Stage: "OPTIMIZING", Round: 1, Message: "第 1 轮",
		Visibility: &optimizer.CandidateVisibility{CandidateID: "proposal-2", Stage: "TRUNCATED", Count: 1},
	})
	r.emit(task.ID, AgentEvent{Role: "evaluator", Type: "evaluation", Stage: "EVALUATING", Round: 1, Message: "评价完成"})

	rows, err := repo.ListTaskEvents(task.ID)
	if err != nil {
		t.Fatalf("事件读取失败: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("DB 中应有 3 条事件，实际 %d", len(rows))
	}
	for i, wantSeq := range []int{1, 2, 3} {
		if rows[i].Seq != wantSeq {
			t.Fatalf("第 %d 条事件 seq 应为 %d，实际 %d", i, wantSeq, rows[i].Seq)
		}
	}
	if rows[0].Round != 0 || rows[1].Round != 1 || rows[2].Round != 1 {
		t.Fatalf("Round 落库不符合预期: %d/%d/%d", rows[0].Round, rows[1].Round, rows[2].Round)
	}

	// 回放 API 应能直接从 DB 读到完整时间线（不依赖内存态）。
	h := NewTaskEventHandler(repo, nil)
	rec := doGET(t, h, "/api/v1/tasks/"+task.ID+"/events")
	if rec.Code != 200 {
		t.Fatalf("期望 200，实际 %d，body=%s", rec.Code, rec.Body.String())
	}
	body := decodeJSON(t, rec.Body.Bytes())
	if body["source"] != "db" {
		t.Errorf("source 应为 db，实际 %v", body["source"])
	}
	events, _ := body["events"].([]interface{})
	if len(events) != 3 {
		t.Fatalf("应返回 3 条事件，实际 %d", len(events))
	}
	first, _ := events[0].(map[string]interface{})
	if first["message"] != "开始" {
		t.Errorf("首条事件不符合预期: %+v", first)
	}
	second, _ := events[1].(map[string]interface{})
	if round, _ := second["round"].(float64); round != 1 {
		t.Errorf("第 2 条事件 round 应为 1，实际 %v", second["round"])
	}
	v, ok := second["candidate_visibility"].(map[string]interface{})
	if !ok || v["candidate_id"] != "proposal-2" || v["stage"] != "TRUNCATED" || v["count"] != float64(1) {
		t.Fatalf("database replay lost the proposal record: %+v", second)
	}
	if _, ok := first["candidate_visibility"]; ok {
		t.Fatalf("ordinary event unexpectedly contains a proposal record: %+v", first)
	}
}

// mustTask 返回内存态任务（不存在则测试失败）。
func (r *Runner) mustTask(t *testing.T, taskID string) *Task {
	t.Helper()
	r.mu.RLock()
	defer r.mu.RUnlock()
	task, ok := r.tasks[taskID]
	if !ok {
		t.Fatalf("内存中不存在任务 %s", taskID)
	}
	return task
}
