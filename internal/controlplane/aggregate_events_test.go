package controlplane

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// 假 EventFeed：精确控制「任务在不在内存」「事件顺序」「channel 何时关闭」
// ---------------------------------------------------------------------------

type fakeEventFeed struct {
	mu       sync.Mutex
	history  map[string][]AgentEvent
	chans    map[string]chan AgentEvent
	once     map[string]*sync.Once
	cancels  map[string]int
	asked    []string
	notFound map[string]bool
}

func newFakeEventFeed() *fakeEventFeed {
	return &fakeEventFeed{
		history:  make(map[string][]AgentEvent),
		chans:    make(map[string]chan AgentEvent),
		once:     make(map[string]*sync.Once),
		cancels:  make(map[string]int),
		notFound: make(map[string]bool),
	}
}

// addTask 注册一个「在内存运行态」的任务（可带历史事件）。
func (f *fakeEventFeed) addTask(id string, hist ...AgentEvent) chan AgentEvent {
	ch := make(chan AgentEvent, 16)
	f.mu.Lock()
	f.chans[id] = ch
	f.history[id] = hist
	f.once[id] = &sync.Once{}
	f.mu.Unlock()
	return ch
}

// markMissing 让 Subscribe 对该任务返回 false（模拟已结束 / 进程重启）。
func (f *fakeEventFeed) markMissing(id string) {
	f.mu.Lock()
	f.notFound[id] = true
	f.mu.Unlock()
}

// closeTask 模拟任务结束（broker 关闭 channel）。
func (f *fakeEventFeed) closeTask(id string) {
	f.mu.Lock()
	once := f.once[id]
	f.mu.Unlock()
	if once != nil {
		once.Do(func() {
			f.mu.Lock()
			ch := f.chans[id]
			f.mu.Unlock()
			if ch != nil {
				close(ch)
			}
		})
	}
}

func (f *fakeEventFeed) Subscribe(id string) ([]AgentEvent, <-chan AgentEvent, func(), bool) {
	f.mu.Lock()
	f.asked = append(f.asked, id)
	missing := f.notFound[id]
	ch, ok := f.chans[id]
	hist := append([]AgentEvent(nil), f.history[id]...)
	once := f.once[id]
	f.mu.Unlock()
	if missing || !ok {
		return nil, nil, nil, false
	}
	cancel := func() {
		f.mu.Lock()
		f.cancels[id]++
		f.mu.Unlock()
		if once != nil {
			once.Do(func() { close(ch) })
		}
	}
	return hist, ch, cancel, true
}

func (f *fakeEventFeed) cancelCount(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancels[id]
}

func (f *fakeEventFeed) askedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

// ---------------------------------------------------------------------------
// 测试辅助：起一个真实 HTTP 服务并逐帧读取 SSE
// ---------------------------------------------------------------------------

func newAggregateServer(t *testing.T, feed EventFeed) *httptest.Server {
	t.Helper()
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	api := engine.Group("/api/v1")
	NewAggregateEventHandler(feed).Register(api)
	srv := httptest.NewServer(engine)
	t.Cleanup(srv.Close)
	return srv
}

// sseFrame 是读到的一帧：comment=true 表示心跳注释帧。
type sseFrame struct {
	comment bool
	payload string
}

// sseReader 把响应体解析成帧流（后台 goroutine + 超时，避免测试挂死）。
type sseReader struct {
	frames chan sseFrame
	cancel context.CancelFunc
}

func openSSE(t *testing.T, url string) *sseReader {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		cancel()
		t.Fatalf("构造请求失败: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		t.Fatalf("请求聚合流失败: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		cancel()
		resp.Body.Close()
		t.Fatalf("期望 200，实际 %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		cancel()
		resp.Body.Close()
		t.Fatalf("Content-Type 应为 text/event-stream，实际 %q", ct)
	}

	reader := &sseReader{frames: make(chan sseFrame, 64), cancel: cancel}
	go func() {
		defer close(reader.frames)
		defer resp.Body.Close()
		buf := bufio.NewReader(resp.Body)
		var data strings.Builder
		for {
			line, err := buf.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				if data.Len() > 0 {
					reader.frames <- sseFrame{payload: data.String()}
					data.Reset()
				}
			case strings.HasPrefix(line, ":"):
				reader.frames <- sseFrame{comment: true, payload: strings.TrimSpace(line[1:])}
			case strings.HasPrefix(line, "data:"):
				if data.Len() > 0 {
					data.WriteString("\n")
				}
				data.WriteString(strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
			}
		}
	}()
	return reader
}

func (r *sseReader) close() {
	r.cancel()
}

// next 读下一帧（超时失败）。
func (r *sseReader) next(t *testing.T) sseFrame {
	t.Helper()
	select {
	case frame, ok := <-r.frames:
		if !ok {
			t.Fatalf("连接已关闭，未读到期望的帧")
		}
		return frame
	case <-time.After(3 * time.Second):
		t.Fatalf("等待 SSE 帧超时")
	}
	return sseFrame{}
}

// nextData 读下一帧 data 并反序列化成 map（跳过心跳注释帧）。
func (r *sseReader) nextData(t *testing.T) map[string]interface{} {
	t.Helper()
	for i := 0; i < 20; i++ {
		frame := r.next(t)
		if frame.comment {
			continue
		}
		var out map[string]interface{}
		if err := json.Unmarshal([]byte(frame.payload), &out); err != nil {
			t.Fatalf("帧不是合法 JSON (%q): %v", frame.payload, err)
		}
		return out
	}
	t.Fatalf("连续 20 帧都是注释帧，未读到数据帧")
	return nil
}

func testEvent(seq int) AgentEvent {
	return AgentEvent{
		Seq:     seq,
		Round:   1,
		Role:    "optimizer",
		Type:    "log",
		Stage:   "OPTIMIZING",
		Message: "候选生成",
		At:      "2025-01-01T00:00:00Z",
	}
}

// ---------------------------------------------------------------------------
// 用例 1：握手帧 + 多任务历史 + 实时事件分流 + task_id 字段
// ---------------------------------------------------------------------------

func TestAggregateStreamHandshakeHistoryAndLiveEvents(t *testing.T) {
	feed := newFakeEventFeed()
	chA := feed.addTask("a", testEvent(1), testEvent(2))
	chB := feed.addTask("b")
	feed.markMissing("gone")

	srv := newAggregateServer(t, feed)
	reader := openSSE(t, srv.URL+"/api/v1/optimization/events/stream?tasks=a,b,gone")
	defer reader.close()

	// ① 握手帧
	hello := reader.nextData(t)
	if hello["stream"] != "hello" {
		t.Fatalf("首帧应为 hello，实际 %v", hello)
	}
	if live := toStrings(t, hello["live"]); len(live) != 2 || live[0] != "a" || live[1] != "b" {
		t.Fatalf("live 应为 [a b]，实际 %v", live)
	}
	if un := toStrings(t, hello["unavailable"]); len(un) != 1 || un[0] != "gone" {
		t.Fatalf("unavailable 应为 [gone]，实际 %v", un)
	}
	if hb, ok := hello["heartbeat_seconds"].(float64); !ok || hb <= 0 {
		t.Fatalf("heartbeat_seconds 应为正数，实际 %v", hello["heartbeat_seconds"])
	}

	// ② 任务 a 的 2 条历史事件（带 task_id，且 seq 升序）
	for wantSeq := 1; wantSeq <= 2; wantSeq++ {
		frame := reader.nextData(t)
		if frame["task_id"] != "a" {
			t.Fatalf("历史帧 task_id 应为 a，实际 %v", frame["task_id"])
		}
		if int(frame["seq"].(float64)) != wantSeq {
			t.Fatalf("历史帧 seq 应为 %d，实际 %v", wantSeq, frame["seq"])
		}
		if frame["stage"] != "OPTIMIZING" || frame["role"] != "optimizer" {
			t.Fatalf("历史帧字段未扁平化: %v", frame)
		}
	}

	// ③ 实时事件：两个任务交错推送，必须各自带上正确的 task_id
	chA <- testEvent(3)
	chB <- testEvent(1)

	first := reader.nextData(t)
	second := reader.nextData(t)
	got := map[string]int{}
	for _, frame := range []map[string]interface{}{first, second} {
		id, _ := frame["task_id"].(string)
		got[id] = int(frame["seq"].(float64))
	}
	if got["a"] != 3 {
		t.Fatalf("任务 a 应收到 seq=3，实际 %v", got)
	}
	if got["b"] != 1 {
		t.Fatalf("任务 b 应收到 seq=1，实际 %v", got)
	}

	// ④ 客户端断开 → 所有订阅被 cancel（无泄漏）
	reader.close()
	waitFor(t, func() bool { return feed.cancelCount("a") == 1 && feed.cancelCount("b") == 1 },
		"客户端断开后应 cancel 全部订阅")
}

// ---------------------------------------------------------------------------
// 用例 2：单个任务结束只发 task-closed，其它任务继续推送
// ---------------------------------------------------------------------------

func TestAggregateStreamTaskClosedDoesNotAffectOthers(t *testing.T) {
	feed := newFakeEventFeed()
	feed.addTask("a")
	chB := feed.addTask("b")

	srv := newAggregateServer(t, feed)
	reader := openSSE(t, srv.URL+"/api/v1/optimization/events/stream?tasks=a,b")
	defer reader.close()

	hello := reader.nextData(t)
	if hello["stream"] != "hello" {
		t.Fatalf("首帧应为 hello，实际 %v", hello)
	}

	// a 结束
	feed.closeTask("a")
	closed := reader.nextData(t)
	if closed["stream"] != "task-closed" || closed["task_id"] != "a" {
		t.Fatalf("应收到 a 的 task-closed 帧，实际 %v", closed)
	}

	// b 继续工作
	chB <- testEvent(5)
	frame := reader.nextData(t)
	if frame["task_id"] != "b" || int(frame["seq"].(float64)) != 5 {
		t.Fatalf("b 的实时事件应继续送达，实际 %v", frame)
	}
}

// ---------------------------------------------------------------------------
// 用例 3：心跳帧
// ---------------------------------------------------------------------------

func TestAggregateStreamHeartbeat(t *testing.T) {
	feed := newFakeEventFeed()
	feed.addTask("a")

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	handler := NewAggregateEventHandler(feed)
	handler.heartbeat = 20 * time.Millisecond // 缩短心跳，测试不必等 15s
	handler.Register(engine.Group("/api/v1"))

	srv := httptest.NewServer(engine)
	defer srv.Close()

	reader := openSSE(t, srv.URL+"/api/v1/optimization/events/stream?tasks=a")
	defer reader.close()

	// 先消费握手帧
	if frame := reader.nextData(t); frame["stream"] != "hello" {
		t.Fatalf("首帧应为 hello，实际 %v", frame)
	}

	sawPing := false
	for i := 0; i < 10 && !sawPing; i++ {
		frame := reader.next(t)
		if frame.comment && strings.Contains(frame.payload, "ping") {
			sawPing = true
		}
	}
	if !sawPing {
		t.Fatalf("10 帧内未收到 ': ping' 心跳")
	}
}

// ---------------------------------------------------------------------------
// 用例 4：参数校验（空 / 超上限 / 去重）
// ---------------------------------------------------------------------------

func TestAggregateStreamRejectsInvalidTasks(t *testing.T) {
	feed := newFakeEventFeed()
	srv := newAggregateServer(t, feed)

	cases := []struct {
		name  string
		query string
		want  int
	}{
		{name: "空列表", query: "", want: http.StatusBadRequest},
		{name: "只有逗号", query: "tasks=,,,", want: http.StatusBadRequest},
		{
			name:  "超过上限",
			query: "tasks=" + manyIDs(MaxAggregateTasks+2),
			want:  http.StatusBadRequest,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := http.Get(srv.URL + "/api/v1/optimization/events/stream?" + tc.query)
			if err != nil {
				t.Fatalf("请求失败: %v", err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Fatalf("期望 %d，实际 %d", tc.want, resp.StatusCode)
			}
		})
	}
	if calls := feed.askedIDs(); len(calls) != 0 {
		t.Fatalf("参数非法时不应触发任何 Subscribe，实际 %v", calls)
	}
}

func TestParseTaskIDListDedupAndTrim(t *testing.T) {
	ids, err := ParseTaskIDList(" a , b ,, a ,c ", 8)
	if err != nil {
		t.Fatalf("不应报错: %v", err)
	}
	want := []string{"a", "b", "c"}
	if len(ids) != len(want) {
		t.Fatalf("期望 %v，实际 %v", want, ids)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("期望 %v，实际 %v", want, ids)
		}
	}
}

// ---------------------------------------------------------------------------
// 用例 5：喂入 nil feed 时端点安全降级（503，而不是 panic）
// ---------------------------------------------------------------------------

func TestAggregateStreamWithoutFeedReturns503(t *testing.T) {
	var runner *Runner // typed-nil：构造器必须把它归一成 nil 接口
	handler := NewAggregateEventHandler(runner)
	if handler.feed != nil {
		t.Fatalf("typed-nil *Runner 应被归一成 nil EventFeed")
	}

	gin.SetMode(gin.TestMode)
	engine := gin.New()
	handler.Register(engine.Group("/api/v1"))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/optimization/events/stream?tasks=a", nil)
	engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("期望 503，实际 %d（body=%s）", rec.Code, rec.Body.String())
	}
}

// ---------------------------------------------------------------------------
// 辅助
// ---------------------------------------------------------------------------

func toStrings(t *testing.T, value interface{}) []string {
	t.Helper()
	raw, ok := value.([]interface{})
	if !ok {
		t.Fatalf("字段不是数组: %#v", value)
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		str, ok := item.(string)
		if !ok {
			t.Fatalf("数组元素不是字符串: %#v", item)
		}
		out = append(out, str)
	}
	return out
}

// manyIDs 生成 n 个互不相同的任务 ID（逗号分隔）。
func manyIDs(n int) string {
	ids := make([]string, 0, n)
	for i := 0; i < n; i++ {
		ids = append(ids, "task-"+strconv.Itoa(i))
	}
	return strings.Join(ids, ",")
}

// waitFor 轮询等待条件成立（最多 2s），用于验证「断开后订阅被回收」这类异步清理。
func waitFor(t *testing.T, cond func() bool, message string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%s", message)
}
