package rustadapter

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"rsi-platform/internal/adapter"
)

// 本文件验证「并发任务共享同一 Adapter 实例」的快照互踩问题与修复效果。
//
// 背景：Adapter 是进程级单例（bootstrap 只 New() 一次），而 apply/rollback 依赖实例级
// 快照（snapshot / tomlBackups）。两个任务并发跑同一程序时：
//   - A 的 rollback 会恢复「所有」备份并清空整个快照；
//   - B 的候选配置因此被抹掉（实验其实在测基线配置 = 假数据）；
//   - B 自己的 rollback 变成 no-op（rolled_back=false），改动无人负责。

// TestWithoutLock_TwoTasksClobberEachOther 复现修复前的真实交错（不加锁时的行为）。
//
// 这不是「期望行为」的测试，而是把竞态固化成用例：
// 一旦有人去掉 adapter.LockAdapter，下面两条断言就会证明事故会重演。
func TestWithoutLock_TwoTasksClobberEachOther(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New() // 单例：两个并发任务共用同一个实例
	ctxA := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
	ctxB := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}

	// 任务 A：应用候选（拍快照 + 备份 Cargo.toml）
	if res, err := a.ApplyConfiguration(ctxA, map[string]interface{}{ParamOptLevel: "z"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("A 应用配置失败: %+v err=%v", res, err)
	}
	// 任务 B：同一实例再应用候选 —— 快照已被 A 占用，B 不会拍自己的快照
	if res, err := a.ApplyConfiguration(ctxB, map[string]interface{}{ParamLTO: "fat"}); err != nil || res.Status != adapter.StatusSuccess {
		t.Fatalf("B 应用配置失败: %+v err=%v", res, err)
	}
	if got := readOrFail(t, tomlPath); !strings.Contains(got, `lto = "fat"`) {
		t.Fatalf("B 的候选应已写入 Cargo.toml:\n%s", got)
	}

	// 任务 A 先结束并回滚 → 会把 B 的备份一起恢复、并清空整个快照
	resA, err := a.RollbackConfig(ctxA)
	if err != nil || resA.Status != adapter.StatusSuccess {
		t.Fatalf("A 回滚失败: %+v err=%v", resA, err)
	}
	if got, _ := resA.Data["rolled_back"].(bool); !got {
		t.Fatalf("A 应报告 rolled_back=true，实际 %+v", resA.Data)
	}

	// 现象 1（数据失真）：B 的候选配置被 A 的回滚顺手抹掉 —— B 的实验实际测的是基线。
	if got := readOrFail(t, tomlPath); got != original {
		t.Fatalf("复现失败：期望 A 的回滚把 B 的候选一起还原（B 的改动被抹掉），实际\n%s", got)
	}
	// 现象 2（静默污染）：B 再回滚时已无快照 → rolled_back=false，B 的改动无人负责。
	resB, err := a.RollbackConfig(ctxB)
	if err != nil || resB.Status != adapter.StatusSuccess {
		t.Fatalf("B 回滚不应报错: %+v err=%v", resB, err)
	}
	if got, _ := resB.Data["rolled_back"].(bool); got {
		t.Fatalf("复现失败：期望 B 报告 rolled_back=false（快照被 A 清掉），实际 %+v", resB.Data)
	}
}

// TestWithAdapterLock_TwoTasksBothRollbackCleanly 修复后：同一实例加锁串行，
// 两个任务的 apply→实验→rollback 不再交错，各自的回滚都真实生效。
func TestWithAdapterLock_TwoTasksBothRollbackCleanly(t *testing.T) {
	dir := newTestRustProject(t)
	tomlPath := filepath.Join(dir, "Cargo.toml")
	original := readOrFail(t, tomlPath)

	a := New() // 单例

	runTask := func(cfg map[string]interface{}, wg *sync.WaitGroup, results *[]bool) {
		defer wg.Done()
		ctx := &adapter.Context{WorkDir: dir, Configuration: map[string]interface{}{}}
		unlock := adapter.LockAdapter(a) // 与 agent.Runner/optimizer.Engine 完全一致的加锁方式
		defer unlock()
		if res, err := a.ApplyConfiguration(ctx, cfg); err != nil || res.Status != adapter.StatusSuccess {
			t.Errorf("应用配置失败: %+v err=%v", res, err)
			return
		}
		// 模拟实验：此刻工程文件应体现本任务的候选配置
		res, err := a.RollbackConfig(ctx)
		if err != nil || res.Status != adapter.StatusSuccess {
			t.Errorf("回滚失败: %+v err=%v", res, err)
			return
		}
		rolled, _ := res.Data["rolled_back"].(bool)
		*results = append(*results, rolled)
	}

	var wg sync.WaitGroup
	results := make([]bool, 0, 2)
	wg.Add(2)
	go runTask(map[string]interface{}{ParamOptLevel: "z"}, &wg, &results)
	go runTask(map[string]interface{}{ParamLTO: "fat"}, &wg, &results)
	wg.Wait()

	if len(results) != 2 {
		t.Fatalf("两个任务都应完成回滚，实际 %d 个", len(results))
	}
	for i, rolled := range results {
		if !rolled {
			t.Fatalf("第 %d 个任务应真实回滚（rolled_back=true），实际 false", i+1)
		}
	}
	if got := readOrFail(t, tomlPath); got != original {
		t.Fatalf("并发任务结束后 Cargo.toml 必须恢复原样\n--- 原始 ---\n%s\n--- 实际 ---\n%s", original, got)
	}
	if _, err := os.Stat(tomlPath + ".rsi-orig"); !os.IsNotExist(err) {
		t.Fatalf("不应残留 Cargo.toml.rsi-orig（err=%v）", err)
	}
}
