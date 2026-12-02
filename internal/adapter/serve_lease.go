package adapter

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
)

// 本文件是 serve 的**进程内独占租约**（programID|abs(workDir) 粒度）。
//
// 为什么需要它（docs/design/serve-eval-design.md Part B6）：
//   - serve（`serve_target.go:30`）用 Key = programID|abs(workDir) 做「同 key 二次 Start 拒绝」，
//     正常情况下候选之间已被 optimizer.LockAdapter / agent 的同一把锁串行；
//   - 但新路径可能被 controlplane 直接调用（绕过那把锁），因此这里再加一层
//     防御性租约，成本近乎零。
//
// 为什么冲突时是「失败并跳过候选」而不是排队等待：
// 同一 workDir 上跑两个 serve，会争抢同一份构建产物与同一套端口语义，
// 两边测到的都可能不是自己配置对应的实例（假数据）；而排队会让一轮优化挂几十小时。
// 正确行为是失败并告知（上层 emit 事件后跳过该候选）。
//
// 明确不做跨进程租约（文件锁 / Redis）：跨实例的冲突本来就该「失败并告知」，
// 加跨进程锁只是把同一件事做得更复杂。

// ErrServeLeaseHeld 表示同一 serve 租约键已被占用（调用方应「失败并跳过候选」）。
var ErrServeLeaseHeld = errors.New("同一工程目录已有 serve 在运行")

var (
	// serveLeasesMu 保护 serveLeases（租约表本身不做长时间持有，只在取/放时短暂加锁）。
	serveLeasesMu sync.Mutex
	// serveLeases 记录当前被占用的租约键。
	serveLeases = make(map[string]bool, 8)
)

// ServeLeaseKey 按 serve 契约构造租约键：programID|abs(workDir)。
//
// abs(workDir) 的失败（极少见：路径不存在不影响 Abs）回落到原始字符串，
// 保证「键一定非空」，而不是让调用方因为一个路径问题失去互斥保护。
func ServeLeaseKey(programID, workDir string) string {
	wd := strings.TrimSpace(workDir)
	if wd != "" {
		if abs, err := filepath.Abs(wd); err == nil {
			wd = abs
		}
	}
	return strings.TrimSpace(programID) + "|" + wd
}

// AcquireServeLease 取得该键的独占租约，返回幂等的释放函数。
//
// 语义：
//   - 同一键二次获取返回 ErrServeLeaseHeld（**不阻塞、不排队**）；
//   - 不同键互不影响（不同程序 / 不同 workDir 的候选可以并行）；
//   - 返回的 release 可重复调用（内部 sync.Once），因此可以直接 defer，
//     也可以在校验失败路径上显式提前释放。
func AcquireServeLease(key string) (release func(), err error) {
	normalized := strings.TrimSpace(key)
	if normalized == "" {
		return nil, errors.New("serve 租约键为空：应按 programID|abs(workDir) 构造（见 ServeLeaseKey）")
	}
	serveLeasesMu.Lock()
	if serveLeases[normalized] {
		serveLeasesMu.Unlock()
		return nil, fmt.Errorf("%w（键: %s）：可能是另一个候选或另一个平台实例正在使用同一工程目录，本候选跳过以免测到别人的实例", ErrServeLeaseHeld, normalized)
	}
	serveLeases[normalized] = true
	serveLeasesMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			serveLeasesMu.Lock()
			delete(serveLeases, normalized)
			serveLeasesMu.Unlock()
		})
	}, nil
}

// serveLeaseCount 返回当前被占用的租约数（仅用于测试断言「无泄漏」）。
func serveLeaseCount() int {
	serveLeasesMu.Lock()
	defer serveLeasesMu.Unlock()
	return len(serveLeases)
}
