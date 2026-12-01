package controlplane

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// ---------------------------------------------------------------------------
// 多任务聚合 SSE（Server-Sent Events）
// ---------------------------------------------------------------------------
//
// 背景：单任务端点 `GET /optimization/events/stream` 之前是「一个任务一条连接」——
// 大屏上有 8 个运行中任务，浏览器就要维持 8 条 HTTP 长连接。HTTP/1.1 下同域并发连接
// 上限只有 6 条，超出的连接会被浏览器排队，表现为「部分任务的事件流迟迟不出现」。
//
// 本文件提供聚合端点，一条连接订阅多个任务：
//
//	GET /api/v1/optimization/events/stream?tasks=id1,id2,id3
//
// 帧格式（全部是 `data: <json>\n\n`，心跳是注释帧 `: ping\n\n`）：
//
//	① 握手帧（连接建立后立即下发，用于告知前端哪些任务真的能收到实时推送）
//	   {"stream":"hello","tasks":["a","b"],"live":["a"],"unavailable":["b"],
//	    "heartbeat_seconds":15,"at":"2025-01-01T00:00:00Z"}
//
//	② 事件帧（扁平化的 AgentEvent + task_id，前端据此分流到对应任务的 tab）
//	   {"task_id":"a","seq":7,"round":2,"role":"optimizer","type":"log",
//	    "stage":"OPTIMIZING","message":"...","at":"..."}
//
//	③ 任务结束帧（该任务的 broker channel 已关闭，其它任务不受影响）
//	   {"stream":"task-closed","task_id":"a","at":"..."}
//
// 兼容性：原有单任务端点 `/optimization/tasks/:id/events` **完全不动**，
// 其它页面（任务详情页）继续用它。
// ---------------------------------------------------------------------------

// MaxAggregateTasks 是单条聚合流允许订阅的任务数上限。
//
// 取 16 而不是无限：既是防止恶意长尾请求把 broker 订阅表打满，
// 也和大屏「球体承载 5 条纬线 + 下方进度列表」的实际展示规模留出足够余量。
const MaxAggregateTasks = 16

// aggregateHeartbeat 是聚合流的默认心跳间隔。
//
// 15s 与单任务端点一致：反向代理（nginx/网关）的默认空闲超时通常是 30~60s，
// 15s 一次注释帧足以保活，同时不会制造无意义的流量。
const aggregateHeartbeat = 15 * time.Second

// EventFeed 是聚合流所需的最小订阅能力（*Runner 天然满足）。
//
// 之所以抽成接口而不是直接依赖 *Runner：单测可以用假实现精确控制
// 「任务不存在」「channel 关闭」「事件顺序」这些边界，不必起完整 Runner。
type EventFeed interface {
	Subscribe(id string) ([]AgentEvent, <-chan AgentEvent, func(), bool)
}

// AggregateAgentEvent 是聚合流的单条事件帧。
//
// AgentEvent 以匿名方式内嵌，encoding/json 会把它的字段「扁平化」到同一层，
// 于是前端拿到的就是 `{"task_id":"a","seq":1,"role":"..."}` —— 既有任务上下文，
// 又和单任务端点的 AgentEvent 字段完全一致，前端可直接复用同一个解析器。
type AggregateAgentEvent struct {
	TaskID string `json:"task_id"`
	AgentEvent
}

// AggregateStreamInfo 是聚合流的握手帧（stream=hello）。
type AggregateStreamInfo struct {
	Stream string `json:"stream"`
	// Tasks 是客户端请求的任务列表（去重后，保持请求顺序）。
	Tasks []string `json:"tasks"`
	// Live 是成功建立实时订阅的任务（能收到后续事件推送）。
	Live []string `json:"live"`
	// Unavailable 是当前不在本进程运行态的任务（已结束 / 进程重启）。
	// 前端收到后应改走历史回放接口（GET /tasks/{id}/events）补齐时间线。
	Unavailable []string `json:"unavailable"`
	// HeartbeatSeconds 是服务端心跳间隔，便于前端做超时判定。
	HeartbeatSeconds int `json:"heartbeat_seconds"`
	// At 是握手发生时间（RFC3339）。
	At string `json:"at"`
}

// AggregateTaskClosed 是「某任务实时通道已关闭」的控制帧。
//
// 它只表示该任务的推送结束，连接本身继续服务其余任务 —— 这是与单任务 SSE
// 最大的行为差异（单任务端点此时会直接结束响应）。
type AggregateTaskClosed struct {
	Stream string `json:"stream"`
	TaskID string `json:"task_id"`
	At     string `json:"at"`
}

// AggregateEventHandler 提供多任务聚合 SSE 端点。
type AggregateEventHandler struct {
	feed      EventFeed
	heartbeat time.Duration
	maxTasks  int
}

// NewAggregateEventHandler 创建聚合流处理器。
//
// feed 为 nil（或 typed-nil 的 *Runner）时端点返回 503，
// 避免在没有任务编排能力的环境里挂一个永远空转的长连接。
func NewAggregateEventHandler(feed EventFeed) *AggregateEventHandler {
	// 防「typed nil」陷阱：nil *Runner 装进接口后不是 nil 接口。
	if runner, ok := feed.(*Runner); ok && runner == nil {
		feed = nil
	}
	return &AggregateEventHandler{
		feed:      feed,
		heartbeat: aggregateHeartbeat,
		maxTasks:  MaxAggregateTasks,
	}
}

// Register 把聚合端点挂到业务鉴权路由组（`/api/v1` + RequireAuth）。
func (h *AggregateEventHandler) Register(api *gin.RouterGroup) {
	api.GET("/optimization/events/stream", h.Stream)
}

// Stream 处理 GET /optimization/events/stream?tasks=id1,id2。
//
// 生命周期：
//  1. 解析 + 校验任务列表（非法 → 400，不建立长连接）；
//  2. 逐个 Subscribe；订阅成功的进 live，失败的进 unavailable（不阻断整体）；
//  3. 逐个任务写历史事件（保证「接上就能看到完整时间线」）；
//  4. 每个任务的 channel 由一个 goroutine 扇入到 merged channel，
//     channel 关闭时向 closedCh 投递一条 task-closed；
//  5. 主循环 select：客户端断开 / 心跳 / 事件 / 任务结束；
//  6. 返回前统一 cancel 全部订阅并等待扇入 goroutine 退出（无泄漏）。
func (h *AggregateEventHandler) Stream(c *gin.Context) {
	if h.feed == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "任务事件流不可用（未初始化任务编排器）",
			"code":  "STREAM_UNAVAILABLE",
		})
		return
	}

	ids, err := ParseTaskIDList(c.Query("tasks"), h.maxTasks)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "code": "INVALID_TASKS"})
		return
	}

	type taskSub struct {
		id     string
		ch     <-chan AgentEvent
		cancel func()
	}

	subs := make([]taskSub, 0, len(ids))
	histories := make(map[string][]AgentEvent, len(ids))
	live := make([]string, 0, len(ids))
	unavailable := make([]string, 0, len(ids))

	for _, id := range ids {
		hist, ch, cancel, ok := h.feed.Subscribe(id)
		if !ok || ch == nil {
			if cancel != nil {
				cancel()
			}
			unavailable = append(unavailable, id)
			continue
		}
		subs = append(subs, taskSub{id: id, ch: ch, cancel: cancel})
		histories[id] = hist
		live = append(live, id)
	}

	// 无论怎么返回，都要释放全部 broker 订阅（否则 broker 的 subs 表会泄漏）。
	defer func() {
		for _, sub := range subs {
			if sub.cancel != nil {
				sub.cancel()
			}
		}
	}()

	// 一个任务都订阅不上时：仍然返回 200 + 握手帧（unavailable 全量），
	// 让前端明确知道「这些任务要自己走回放接口」，而不是报错。
	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Status(http.StatusOK)

	flusher, _ := c.Writer.(http.Flusher)
	flush := func() {
		if flusher != nil {
			flusher.Flush()
		}
	}

	now := func() string { return time.Now().Format(time.RFC3339) }

	if err := writeSSEJSON(c.Writer, AggregateStreamInfo{
		Stream:           "hello",
		Tasks:            ids,
		Live:             live,
		Unavailable:      unavailable,
		HeartbeatSeconds: int(h.heartbeat / time.Second),
		At:               now(),
	}); err != nil {
		return
	}

	// 历史事件按「任务顺序 + seq 升序」下发：前端先收到的先渲染，不依赖时间戳排序。
	for _, sub := range subs {
		for _, e := range histories[sub.id] {
			if err := writeSSEJSON(c.Writer, AggregateAgentEvent{TaskID: sub.id, AgentEvent: e}); err != nil {
				return
			}
		}
	}
	flush()

	if len(subs) == 0 {
		// 没有任何实时任务：握手帧已经说清楚，保持心跳即可（前端可能正在等任务启动）。
		// 这里不立刻结束连接 —— 前端在任务列表变化时会主动重连，语义更简单。
		select {
		case <-c.Request.Context().Done():
		}
		return
	}

	// ===== 扇入：多任务 channel → 单条输出流 =====
	merged := make(chan AggregateAgentEvent, 256)
	closedCh := make(chan string, len(subs))
	done := make(chan struct{})

	var wg sync.WaitGroup
	for _, sub := range subs {
		wg.Add(1)
		go func(id string, ch <-chan AgentEvent) {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				case e, open := <-ch:
					if !open {
						// 该任务结束 / 被取消：只通知这一条，其它任务继续。
						select {
						case closedCh <- id:
						default: // closedCh 满了也不阻塞（前端靠任务列表轮询兜底）
						}
						return
					}
					select {
					case merged <- AggregateAgentEvent{TaskID: id, AgentEvent: e}:
					case <-done:
						return
					}
				}
			}
		}(sub.id, sub.ch)
	}

	// 退出时先关 done 唤醒扇入 goroutine，再等它们退出（顺序不能反，否则可能等死）。
	defer func() {
		close(done)
		wg.Wait()
	}()

	heartbeat := time.NewTicker(h.heartbeat)
	defer heartbeat.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(c.Writer, ": ping\n\n"); err != nil {
				return
			}
			flush()
		case id := <-closedCh:
			if err := writeSSEJSON(c.Writer, AggregateTaskClosed{
				Stream: "task-closed",
				TaskID: id,
				At:     now(),
			}); err != nil {
				return
			}
			flush()
		case agg := <-merged:
			if err := writeSSEJSON(c.Writer, agg); err != nil {
				return
			}
			flush()
		}
	}
}

// ParseTaskIDList 解析 `?tasks=id1,id2` 形式的任务列表。
//
// 规则：逗号分隔、去空白、去空项、去重（保持首次出现顺序）。
// 空列表或超过上限返回 error（调用方回 400，而不是建立一条空转的长连接）。
func ParseTaskIDList(raw string, maxTasks int) ([]string, error) {
	ids := make([]string, 0, 4)
	seen := make(map[string]struct{})
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("tasks 不能为空（形如 ?tasks=id1,id2）")
	}
	if maxTasks > 0 && len(ids) > maxTasks {
		return nil, fmt.Errorf("单条聚合流最多订阅 %d 个任务，收到 %d 个", maxTasks, len(ids))
	}
	return ids, nil
}

// writeSSEJSON 写一帧 `data: <json>\n\n`。
func writeSSEJSON(w io.Writer, v interface{}) error {
	b, err := json.Marshal(v)
	if err != nil {
		// 序列化失败属于程序 bug（AgentEvent 全是基本类型），记日志后跳过该帧。
		log.Printf("警告：聚合 SSE 帧序列化失败: %v", err)
		return nil
	}
	if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
		return err
	}
	return nil
}
