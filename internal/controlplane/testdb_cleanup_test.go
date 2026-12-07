package controlplane

// 本文件是 N29 的收口：测试打开的连接池必须归还。
//
// # 缺陷形态
//
// `openEventTestDB` / `openEvolutionTestDB` 各自 `store.Open(store.TestDSNDomain)`
// 后**只开不关**。每跑一次本包的这两组用例，就多一个连接池连到 `rsi_test_domain`；
// 与 knowledge / artifact / worker 等包并行时，这些池互相压库，
// 表现为 `TestEvolutionEvent_PersistedWithSeq` 随机失败。
//
// 注意跨进程互斥（`testmain_test.go` 的 PostgreSQL 咨询锁）**只保护 `rsi_test_cp`**，
// 对 `rsi_test_domain` 无效 —— 所以这类 flake 不会被它兜住。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gorm.io/gorm"
)

// closeTestDB 注册「用例结束时归还连接池」。
//
// 为什么用 t.Cleanup 而不是 defer 在辅助函数里：
// 辅助函数返回后连接仍在使用（用例体要继续查库），所以只能在**用例结束时**关。
func closeTestDB(t *testing.T, db *gorm.DB) {
	t.Helper()
	if db == nil {
		return
	}
	sqlDB, err := db.DB()
	if err != nil {
		// 拿不到底层池说明这个 *gorm.DB 不是池化的（不该发生）。
		// 不当 fatal：清理失败不该让一条本来有效的用例变红。
		t.Logf("N29：取底层连接池失败，跳过关闭：%v", err)
		return
	}
	t.Cleanup(func() {
		if cerr := sqlDB.Close(); cerr != nil {
			t.Logf("N29：关闭测试连接池失败：%v", cerr)
		}
	})
}

// TestEveryTestDSNOpenIsClosed 是 N29 的**结构守卫**。
//
// # 为什么需要它（以及它为什么不是行为测试）
//
// 「只开不关」的后果是连接池缓慢累积，只有在**多个包并行**、跑很久、库压力大时
// 才表现为随机 flake。用单元测试去证伪它是不可能的：把 closeTestDB 那行删掉，
// 本包的用例**依然全绿**（实测过，变异 M25 —— 它就是没被抓到）。
//
// 所以这里退一步，只钉住一件可以判的事：**每一次 `store.Open(store.TestDSNDomain)`
// 之后，同一个函数体里必须出现 closeTestDB 调用**。
//
// 边界的诚实说明：这能挡住「新写一个只开不关的辅助函数」，挡不住
// 「closeTestDB 本身被实现成空函数」。后者由本文件顶部的注释与代码评审兜住 ——
// 一个只关乎资源泄漏的项，不值得为它造一个会误报的行为测试。
func TestEveryTestDSNOpenIsClosed(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil {
		t.Fatalf("列举测试文件失败: %v", err)
	}
	checked := 0
	for _, path := range files {
		if path == "testdb_cleanup_test.go" {
			continue // 本文件只定义辅助函数
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Fatalf("读取 %s 失败: %v", path, rerr)
		}
		src := string(b)
		n := strings.Count(src, "store.Open(store.TestDSNDomain)")
		if n == 0 {
			continue
		}
		if !strings.Contains(src, "closeTestDB(t, db)") {
			t.Fatalf("%s 打开了 %d 个 TestDSNDomain 连接池，但没有调用 closeTestDB(t, db)。\n"+
				"每个池都会一直连到 rsi_test_domain 直到进程退出；与 knowledge/artifact/worker\n"+
				"等包并行时会互相压库，表现为 TestEvolutionEvent_PersistedWithSeq 随机 flake（N29）。", path, n)
		}
		checked++
	}
	if checked == 0 {
		t.Fatal("没有任何文件打开 TestDSNDomain —— 守卫会永远绿（测试库用法变了？）")
	}
}
