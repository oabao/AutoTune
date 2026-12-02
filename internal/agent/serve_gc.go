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

// reapTaskServe 回收**本任务**遗留的孤儿 serve 容器（L3 兜底，任务结束钩子）。
//
// 三条约定的行为：
//  1. 只在「被测程序的运行环境确实是容器」时才碰 docker（local/remote 直接返回，
//     省掉一次无谓的 CLI 往返，也避免无 docker 的机器上刷告警）；
//  2. 按 TaskID 精确过滤（rsi.task=<id>），不误伤其他任务的容器；
//  3. **绝不返回 error、绝不 panic**：回收失败只 log，任务结果（Report / CompletenessStatus）
//     不受任何影响。清理失败最坏结果是有个容器多活一会儿，下次进程启动还会再扫一次。
func (r *Runner) reapTaskServe(actx *adapter.Context) {
	if r == nil {
		return
	}
	env := actx.RuntimeEnvironment()
	if env == nil || !adapter.NeedsServeContainer(env) {
		return
	}
	rt, err := adapter.ContainerRuntimeFor(adapter.EnvDocker)
	if err != nil {
		// remote 等场景由 NeedsServeContainer 提前拦掉；这里是防御性分支。
		return
	}
	taskID := strings.TrimSpace(r.currentTaskID())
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
