package adapter

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// 本文件覆盖「同一 Adapter 实例串行、不同实例并行」的锁语义（并发任务快照互踩的修复）。

// TestLockAdapter_SameInstanceSerialized 同一实例上的临界区必须串行（并发度恒为 1）。
func TestLockAdapter_SameInstanceSerialized(t *testing.T) {
	a := &fakeRollbackAdapter{}
	var inFlight, maxInFlight int32

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock := LockAdapter(a)
			defer unlock()
			cur := atomic.AddInt32(&inFlight, 1)
			for {
				max := atomic.LoadInt32(&maxInFlight)
				if cur <= max || atomic.CompareAndSwapInt32(&maxInFlight, max, cur) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond) // 放大重叠窗口
			atomic.AddInt32(&inFlight, -1)
		}()
	}
	wg.Wait()

	if maxInFlight != 1 {
		t.Fatalf("同一实例的并发度必须为 1（串行），实际 %d", maxInFlight)
	}
}

// TestLockAdapter_DifferentInstancesParallel 不同实例之间必须真正并行（不能全局串行化）。
func TestLockAdapter_DifferentInstancesParallel(t *testing.T) {
	a := &fakeRollbackAdapter{}
	b := &fakeRollbackAdapter{}

	// 两个实例各拿一次锁；只有当两者同时持锁时 barrier 才会放行。
	bothHeld := make(chan struct{})
	var held int32
	release := make(chan struct{})

	var wg sync.WaitGroup
	hold := func(ad Adapter) {
		defer wg.Done()
		unlock := LockAdapter(ad)
		defer unlock()
		if atomic.AddInt32(&held, 1) == 2 {
			close(bothHeld)
		}
		<-release
	}

	wg.Add(2)
	go hold(a)
	go hold(b)

	select {
	case <-bothHeld:
		// 两个不同实例同时持锁 → 并行成立
	case <-time.After(3 * time.Second):
		close(release)
		wg.Wait()
		t.Fatalf("不同 Adapter 实例之间被串行化了（3s 内没有同时持锁）")
	}
	close(release)
	// ★ 必须在返回前 join 两个 goroutine：否则它们的 unlock 会漏到下一个用例，
	// 让 adapterLockCount 断言偶发失败（锁表按 Adapter 指针地址做 key，
	// 前一个用例的地址被回收复用后会进一步放大这个竞态）。
	// 这是本文件原先的 flaky 根因，与 programlock.go 的生产逻辑无关。
	wg.Wait()
}

// TestLockAdapter_UnlockIsIdempotentAndCleansUp 释放幂等且不残留锁表项（无泄漏）。
func TestLockAdapter_UnlockIsIdempotentAndCleansUp(t *testing.T) {
	a := &fakeRollbackAdapter{}
	before := adapterLockCount()

	unlock := LockAdapter(a)
	if got := adapterLockCount(); got != before+1 {
		t.Fatalf("持锁期间锁表项应 +1，实际 %d → %d", before, got)
	}
	unlock()
	unlock() // 重复释放必须安全（defer + 显式释放都可能触发）
	unlock()

	if got := adapterLockCount(); got != before {
		t.Fatalf("释放后锁表项应回到 %d，实际 %d（存在泄漏）", before, got)
	}

	// 释放后再次加锁仍然可用（表项可重建）。
	unlock2 := LockAdapter(a)
	unlock2()
	if got := adapterLockCount(); got != before {
		t.Fatalf("重建后释放应回到 %d，实际 %d", before, got)
	}
}

// TestLockAdapter_NilAdapterIsNoop nil / 非指针实现退化为无锁，不 panic。
func TestLockAdapter_NilAdapterIsNoop(t *testing.T) {
	unlock := LockAdapter(nil)
	unlock()
	unlock()
	if got := adapterLockCount(); got != 0 {
		t.Fatalf("nil adapter 不应产生锁表项，实际 %d", got)
	}
}

// TestLockAdapter_ReleasedOnPanic 覆盖 panic 路径：defer unlock 必须能放锁，否则后续任务永久阻塞。
func TestLockAdapter_ReleasedOnPanic(t *testing.T) {
	a := &fakeRollbackAdapter{}
	func() {
		defer func() { _ = recover() }()
		unlock := LockAdapter(a)
		defer unlock()
		panic("boom")
	}()

	done := make(chan struct{})
	go func() {
		unlock := LockAdapter(a)
		unlock()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("panic 后锁未释放，后续任务被永久阻塞")
	}
}
