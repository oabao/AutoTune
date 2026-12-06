package controlplane

import (
	"context"
	"database/sql"
	"log"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"rsi-platform/internal/store"
)

// 本文件是本包**全部测试的数据库装配**（唯一入口）。
//
// # 它解决什么问题
//
// 改动前，15 个测试文件各自 `store.Open(store.TestDSNControlPlane)`：
// 每个测试新开一个 GORM 连接池，测完**从不 Close**，于是同一个进程里累积
// 二十来个连接池，把 PostgreSQL 的 max_connections 打满。之后的测试拿到
// `FATAL: sorry, too many clients already (SQLSTATE 53300)`，表现是
// 「部分写入成功、部分失败」——例如 `TestPluginRegistryE2E` 只落库 2 个 Adapter
// 而不是 10 个，`TestSeedDemoAdminIdempotent` 查到的组织数为 0。
// 单独 `-run` 跑没问题（连接够用），全量跑必炸，而且每次失败的是「跑到第几个
// 测试时连接用光」决定的那一个 —— 所以每次都不一样。
//
// 叠加因素：同时有**两个 go test 进程**跑本包时，两边共用同一个物理库
// rsi_test_cp，A 的 `ResetDB`（TRUNCATE 全表）会落在 B「刚写完、还没读」的
// 窗口里，症状是「刚 seed 的 admin 被抹掉」「刚 upsert 的 adapter 行不见了」。
//
// # 修复
//
//  1. 全包**共用一个连接池**（testDB）：TestMain 里建立、显式限定
//     max_open/max_idle、迁移一次，退出前 Close。这是「连接耗尽」的正解。
//  2. 各测试不再自己 Open，改用 cpTestDB(t) / cpTestRepo(t)；PG 未就绪时
//     保留原来的 skip 语义（原来 18 处 `t.Skipf`，现在统一在 cpTestDB 里）。
//  3. 加一把 **PostgreSQL 咨询锁**做跨进程互斥：TRUNCATE 与业务读写之间的
//     竞争窗口无法用进程内锁挡住（竞争来自另一个进程），只能让整个测试进程
//     独占这个库。锁随连接关闭自动释放，进程被杀不会留下死锁。
//
// 只动测试装配，**不改任何被测逻辑**；没有删测试、没有改断言、没有加 skip。

const (
	// cpTestMaxOpenConns 是共享池的最大连接数。
	//
	// 包内测试函数串行执行（本包无 t.Parallel），只有少数测试会从 goroutine
	// 里访问 DB，8 条足够；刻意不放到几十条 —— 同一个 PostgreSQL 实例上还跑着
	// store/worker/knowledge 等包的测试库（rsi_test / rsi_test_domain / …），
	// 单实例的 max_connections 是共享预算。
	cpTestMaxOpenConns = 8
	// cpTestMaxIdleConns 留 4 条常驻，避免每次查询重新建连。
	cpTestMaxIdleConns = 4

	// cpTestLockKey 是 rsi_test_cp 的咨询锁键（"RSI_CP" 的十六进制）。
	cpTestLockKey int64 = 0x5253495F4350
	// cpTestLockWait 是等待其他测试进程释放测试库的上限。
	//
	// 超时后**带警告继续**而不是失败：宁可退化成旧的（可能随机失败的）行为，
	// 也不让一个卡住的邻居进程把 CI 挂死。
	cpTestLockWait = 10 * time.Minute
)

var (
	// testDB 是全包共享的唯一连接池；nil 表示测试库不可用（各测试 skip）。
	testDB *gorm.DB
	// testDBMigrateErr 记录 TestMain 里那次迁移的错误（非 nil 时各测试 Fatal）。
	//
	// 为什么单独记：「迁移失败」与「连不上」是两件事 —— 前者是**必须失败**的
	// 装配错误（各测试原本就是 t.Fatalf("Migrate 失败")），后者是环境缺失（skip）。
	testDBMigrateErr error
)

// TestMain 建立全包共享连接池 + 独占测试库，跑完清理。
func TestMain(m *testing.M) {
	db, sqlDB, err := openControlPlaneTestDB()
	if err != nil {
		// 测试库不可用：不介入，各测试的 skip 语义由 cpTestDB 保留。
		log.Printf("controlplane 测试库不可用（%v）：相关测试将跳过", err)
		os.Exit(m.Run())
	}

	testDB = db
	testDBMigrateErr = store.Migrate(db)

	releaseLock := acquireTestDBLock(sqlDB)

	code := m.Run()

	releaseLock()
	_ = sqlDB.Close()
	os.Exit(code)
}

// openControlPlaneTestDB 打开共享连接池并限定其容量。
//
// 返回 error 表示「测试库不可用」（测试应 skip），与「迁移失败」区分开。
func openControlPlaneTestDB() (*gorm.DB, *sql.DB, error) {
	db, err := store.Open(store.TestDSNControlPlane)
	if err != nil {
		return nil, nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	sqlDB.SetMaxOpenConns(cpTestMaxOpenConns)
	sqlDB.SetMaxIdleConns(cpTestMaxIdleConns)
	// 早失败：把「连不上」暴露在 TestMain，而不是让第一个用到 DB 的测试背锅。
	if err := sqlDB.Ping(); err != nil {
		_ = sqlDB.Close()
		return nil, nil, err
	}
	return db, sqlDB, nil
}

// acquireTestDBLock 在整个测试进程期间独占 rsi_test_cp，返回释放函数。
//
// 为什么需要它：连接池共用之后，同一进程内已经不会互相踩；但**两个 go test
// 进程**仍然会（A 的 TRUNCATE 落在 B 的读写窗口里）。进程内互斥锁挡不住这个，
// PostgreSQL 的 session 级咨询锁可以，且连接断开即自动释放。
//
// 为什么锁「整个测试进程」而不是只锁 ResetDB：竞争窗口不是「两次 ResetDB 之间」，
// 而是「A 的 ResetDB 与 B 的业务读写之间」，只串行化 ResetDB 完全无效。
//
// 返回的释放函数永不为 nil（取不到锁也能安全调用）。
func acquireTestDBLock(sqlDB *sql.DB) func() {
	noop := func() {}

	// 咨询锁是 **session 级**的：取锁与放锁必须在同一条物理连接上。
	// 从池里随手取两次会拿到不同后端，放锁就变成空操作（锁挂到进程退出）。
	ctx := context.Background()
	conn, err := sqlDB.Conn(ctx)
	if err != nil {
		log.Printf("controlplane 测试库保留连接失败（%v）：不启用测试库独占锁", err)
		return noop
	}

	deadline := time.Now().Add(cpTestLockWait)
	var lastLog time.Time
	for {
		var got bool
		if err := conn.QueryRowContext(ctx,
			"SELECT pg_try_advisory_lock($1)", cpTestLockKey).Scan(&got); err != nil {
			log.Printf("controlplane 测试库取锁失败（%v）：不启用测试库独占锁", err)
			_ = conn.Close()
			return noop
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
			log.Printf("警告：释放 rsi_test_cp 独占锁失败（连接关闭后自动释放）: %v", err)
		}
		_ = conn.Close()
	}
}

// cpTestDB 返回全包共享的连接池；测试库不可用时按原有语义跳过。
//
// PG 未就绪不再是「每个测试自己 Open 失败」，而是 TestMain 就确定了 ——
// 所以 skip 文案要把「为什么跳过」说清，否则本地没有 DB 的人只会看到一片
// SKIP 而不知道缺什么。
func cpTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	if testDB == nil {
		t.Skipf("PostgreSQL 未就绪（%s），跳过", store.TestDSNControlPlane)
	}
	if testDBMigrateErr != nil {
		// 迁移失败属于装配错误：原本每个测试自己 Migrate 时是 t.Fatalf，
		// 现在统一在 TestMain 迁移一次，失败必须照旧让测试红。
		t.Fatalf("Migrate 失败: %v", testDBMigrateErr)
	}
	return testDB
}

// cpTestRepo 返回共享连接池上的仓库，并先清空全库。
//
// 「清空」保留在每个测试自己手里（而不是 TestMain 统一做一次）：包内测试串行
// 执行，每个测试从干净库开始是它们既有的前提；改成「只在 TestMain 清一次」
// 会改变测试语义（例如 TestSeedDemoAdminIdempotent 的首次/二次 seed 对比、
// TestAdapterServiceSetStatusIdempotent 的前置状态都依赖它）。
// 共用同一个 ResetDB 实现后，变化只是「不再各自开连接池」。
func cpTestRepo(t *testing.T) *store.Repository {
	t.Helper()
	db := cpTestDB(t)
	if err := store.ResetDB(db); err != nil {
		t.Fatalf("ResetDB 失败: %v", err)
	}
	return store.NewRepository(db)
}
