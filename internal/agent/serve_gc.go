package agent

import (
	"context"
	"log"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
)

// 本文件是 serve 容器的 L3 兜底回收（孤儿 GC）在**任务维度**的接线。
//
// 背景：执行层早就提供了 ReapServe 能力（internal/adapter/container.go），但生产代码里
// 一直没有任何调用方 —— 平台被 kill -9 / 重启后，遗留的 serve 容器没有任何代码会去扫。
// 本文件补上「任务结束」这个触发点；「进程启动」那个触发点在 cmd/rsi-web/main.go。
//
// # 「孤儿」的判定不在本文件
//
// 是否删除由 adapter.shouldReapServe 决定，规则是「本机能探活时 owner pid 是唯一权威」：
//   - owner pid 存活   → 不是孤儿，**不删**（一轮优化可持续 2 天，按 TTL 杀活跃容器是真缺陷）；
//   - owner pid 已死   → 孤儿，立即删；
//   - owner 来自别的机器 / 无 owner 标签 → 只按 TTL（默认 24h）。
//
// 因此本钩子的实际作用范围是「**上一次进程**遗留的本任务容器」——本进程自己的容器由
// Stop / ctx watcher 负责，即使这里扫到也不会被误删（owner pid 还活着）。

// serveReapTimeout 是任务结束回收 serve 容器的超时上限。
//
// 取值理由：docker ps 一次 + 每个容器一次 inspect + rm -f，正常在百毫秒级；30s 足以
// 覆盖 docker daemon 卡顿，又不至于让任务收尾长时间挂住（清理是尽力而为，不是任务的一部分）。
const serveReapTimeout = 30 * time.Second

// ReapServeContainers 回收指定任务遗留的孤儿 serve 容器（L3 兜底）。
//
// 这是**包级**入口，供三个位置复用（不要各自再写一份）：
//   - `agent.Runner.Run` 的 defer（agent 被单独使用时）；
//   - `controlplane.Runner.execute` 的 defer（**两条执行路径的汇合点**：LLM 路径与
//     无模型回退路径都会经过它 —— 只在 agent 里做会漏掉回退路径）；
//   - 将来任何「跑完一个任务」的地方。
//
// 三条约定的行为：
//  1. 只在「被测程序的运行环境确实是容器」时才碰 docker（local/remote/未配置直接返回，
//     省掉一次无谓的 CLI 往返，也避免无 docker 的机器上刷告警）；
//  2. 按 taskID 精确过滤（`rsi.task=<id>`），不误伤其他任务的容器；taskID 为空则不扫描
//     （空过滤 = 全机扫描，在「任务结束」这个高频时机没必要，进程启动钩子会兜底）；
//  3. **绝不返回 error、绝不 panic**：回收失败只 log，任务结果（Report / CompletenessStatus）
//     不受任何影响。清理失败最坏结果是有个容器多活一会儿，下次进程启动还会再扫一次。
func ReapServeContainers(actx *adapter.Context, taskID string) {
	env := actx.RuntimeEnvironment()
	if env == nil || !adapter.NeedsServeContainer(env) {
		return
	}
	rt, err := adapter.ContainerRuntimeFor(adapter.EnvDocker)
	if err != nil {
		// remote 等场景由 NeedsServeContainer 提前拦掉；这里是防御性分支。
		return
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		// 没有任务归属就不扫：无 TaskID 的 ReapServe 是全机扫描，会看到别的任务的容器，
		// 虽然 owner-pid 判定不会误杀活跃容器，但在「任务结束」这个高频时机没必要。
		log.Printf("跳过 serve 容器回收：任务未声明 TaskID（进程启动时的全量回收会兜底）")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), serveReapTimeout)
	defer cancel()
	names, rerr := rt.ReapServe(ctx, adapter.ReapOptions{TaskID: taskID})
	if rerr != nil {
		log.Printf("任务 %s 结束时的 serve 容器回收失败（不影响任务结果）: %v", taskID, rerr)
		return
	}
	if len(names) > 0 {
		log.Printf("任务 %s 结束时回收了 %d 个遗留 serve 容器: %v", taskID, len(names), names)
	}
}

// reapTaskServe 是 ReapServeContainers 的 Runner 方法形式（保留给 agent 内部 defer 使用）。
//
// 任务 ID 的取值优先级与检查点一致：显式 SetTaskID > RunSpec.TaskID。
func (r *Runner) reapTaskServe(actx *adapter.Context) {
	if r == nil {
		return
	}
	ReapServeContainers(actx, r.currentTaskID())
}
