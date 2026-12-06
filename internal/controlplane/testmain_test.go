package controlplane

import (
	"context"
	"log"
	"os"
	"testing"
	"time"

	"rsi-platform/internal/store"
)

// 本文件解决「多个 go test 进程同时跑本包」时的共享测试库竞争。
//
// # 症状
//
// `go test -count=1 ./internal/controlplane/` 会随机失败，且**每次失败的测试都不一样**：
//
//	TestSeedDemoAdminIdempotent       admin ID 应为 usr-demo-admin，实际 usr_7df9ec…
//	TestLoginHandlerHTTP              用户 "admin" 无成员关系 → 401
//	TestAdapterServiceSetStatusIdempotent  DB status 应为 disabled，实际 err=not found
//	TestPluginRegistryE2E             应落库 10 个 Adapter，实际 0
//
// 单独 `-run` 跑其中任何一个都通过；在纯净 origin/main 上同样复现。
//
// # 根因（实测确认，不是推断）
//
// 本包 15 个测试文件各自 `store.Open(store.TestDSNControlPlane)` + `store.ResetDB`，
// 全部指向同一个物理库 rsi_test_cp。**包内**测试函数是串行执行的（本包无 t.Parallel），
// 所以同一个进程内并不存在竞争；真正的竞争来自**第二个 go test 进程**：
// A 进程的 TRUNCATE 落在 B 进程「刚写完、还没读」的窗口里，于是
//   - B 刚 seed 的 admin 用户被 A truncate → 登录 401 / 成员关系查不到；
//   - B 刚 upsert 的 adapter_registry 行被 A truncate → 「实际 0 个 Adapter」；
//   - A 留在库里的 user(name='admin') 被 B 的 GetUserByName 查到 → 拿到随机 ID。
//
// 诊断证据：pg_stat_activity 中 rsi_test_cp 的连接数在 5 秒内由 3 涨到 14，
// 并可见另一个进程正在执行本包的 TRUNCATE / SELECT 序列 —— 即当时确有并行测试进程。
//
// # 为什么用跨进程咨询锁，而不是 sync.Mutex
//
// 进程内互斥锁挡不住另一个进程，而竞争恰恰全部来自另一个进程
// （并行跑测试、CI 多份并发、本地边改边跑）。PostgreSQL 的 session 级咨询锁
// 是**跨进程**的，连接断开即自动释放（进程被杀不会留下死锁）。
//
// # 为什么锁「整个测试进程」而不是只锁 ResetDB
//
// 竞争窗口不是「两次 ResetDB 之间」，而是「A 的 ResetDB 与 B 的业务读写之间」。
// 只串行化 ResetDB 无法阻止 A 在 B 的两条语句之间做 truncate，
// 必须让整个进程的「使用测试库」生命周期互斥。
//
// # 边界
//
// 只动测试装配，不改任何被测逻辑；DB 不可用时内核不介入（各测试自己的
// t.Skipf 照旧生效），也不因为拿不到锁而让测试失败。

// cpTestLockKey 是 rsi_test_cp 的咨询锁键（"RSI_CP" 的十六进制）。
const cpTestLockKey int64 = 0x5253495F4350

// cpTestLockWait 是等待其他测试进程释放测试库的上限。
//
// 超过它就**带着警告继续**而不是失败：宁可偶尔退化成旧的（可能随机失败的）行为，
// 也不要让一个卡住的邻居进程把整条 CI 挂死。
const cpTestLockWait = 10 * time.Minute

// TestMain 在整个测试进程期间独占 rsi_test_cp。
func TestMain(m *testing.M) {
	release, ok := lockControlPlaneTestDB()
	if !ok {
		// 测试库不可用 / 拿不到连接：照常跑，各测试自己 Skip。
		os.Exit(m.Run())
	}
	code := m.Run()
	release()
	os.Exit(code)
}

// lockControlPlaneTestDB 取得跨进程独占锁，返回释放函数。
//
// 返回 ok=false 表示「锁机制不可用」（DB 连不上等），调用方应继续执行测试。
func lockControlPlaneTestDB() (release func(), ok bool) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		log.Printf("controlplane 测试库不可用（%v）：不启用测试库独占锁，各测试自行处理", err)
		return nil, false
	}
	sqlDB, err := db.DB()
	if err != nil {
		log.Printf("controlplane 测试库取连接池失败（%v）：不启用测试库独占锁", err)
		return nil, false
	}

	// 咨询锁是 **session 级**的：取锁与放锁必须在同一条物理连接上，
	// 从连接池里随手取两次会拿到不同后端，放锁就变成空操作（锁挂到进程退出）。
	ctx := context.Background()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		log.Printf("controlplane 测试库保留连接失败（%v）：不启用测试库独占锁", err)
		_ = sqlDB.Close()
		return nil, false
	}

	deadline := time.Now().Add(cpTestLockWait)
	var lastLog time.Time
	for {
		var got bool
		if err := conn.QueryRowContext(ctx,
			"SELECT pg_try_advisory_lock($1)", cpTestLockKey).Scan(&got); err != nil {
			log.Printf("controlplane 测试库取锁失败（%v）：不启用测试库独占锁", err)
			_ = conn.Close()
			_ = sqlDB.Close()
			return nil, false
		}
		if got {
			break
		}
		if time.Now().After(deadline) {
			log.Printf("警告：等待其他 go test 进程释放 rsi_test_cp（controlplane 测试库）超过 %s，"+
				"未取到独占锁继续执行 —— 若同时有另一个测试进程在跑，可能出现随机失败", cpTestLockWait)
			break
		}
		if lastLog.IsZero() || time.Since(lastLog) > 5*time.Second {
			log.Printf("等待其他 go test 进程释放 rsi_test_cp（controlplane 包独占测试库）…")
			lastLog = time.Now()
		}
		time.Sleep(200 * time.Millisecond)
	}

	return func() {
		if _, err := conn.ExecContext(context.Background(),
			"SELECT pg_advisory_unlock($1)", cpTestLockKey); err != nil {
			log.Printf("警告：释放 rsi_test_cp 独占锁失败（进程退出后自动释放）: %v", err)
		}
		_ = conn.Close()
		_ = sqlDB.Close()
	}, true
}
