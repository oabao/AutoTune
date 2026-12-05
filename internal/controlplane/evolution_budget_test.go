package controlplane

import (
	"sync"
	"testing"
)

// 本文件是 ①-B 层级预算账本的规格测试。
//
// 设计依据：docs/design/evolution-core-flow-design.md §8
//
// 为什么必须分五级而不是一个总账本：
//
//	一个总账本无法回答「这组假设花掉多少」这个问题。
//	而 ② 在组级决策时必须知道「本组预算是否耗尽」——
//	否则它会一直生成候选直到全局预算用完，
//	第一组就把整个任务的预算吃掉，后面几组无预算可用。
//
// 层级结构：
//
//	①-B 任务级总账本
//	  └── ② 假设组预算池
//	       └── ③ 候选逻辑预算池
//	            └── ④ 实验尝试预算池
//	                 └── retry 重试预算池

// TestHierarchicalBudget_ChildCannotExceedParent 验证子池不能超过父池。
//
// 这是层级账本的核心不变式：
//
//	子池 Reserved + 子池 Available <= 父池 Available
//
// 破坏它的后果是所有子池都能各自「花满一遍」，
// 总消耗变成层数倍，预算形同虚设。
func TestHierarchicalBudget_ChildCannotExceedParent(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10, Retries: 5})

	// 子池要 8，父池只有 10，允许
	child, err := root.AllocateChild("group-1", BudgetVector{Experiments: 8, Retries: 4})
	if err != nil {
		t.Fatalf("父池够用时分配子池应成功：%v", err)
	}

	// 再来一个子池要 8，父池只剩 2，必须拒绝
	_, err = root.AllocateChild("group-2", BudgetVector{Experiments: 8})
	if err == nil {
		t.Fatal("父池余量不足时应拒绝分配")
	}
	if child.Available().Experiments != 8 {
		t.Errorf("子池可用应为 8，实际 %d", child.Available().Experiments)
	}
}

// TestHierarchicalBudget_NoOversellUnderConcurrency 验证并发预占不超卖。
//
// 这是账本最经典的正确性要求：
// 检查余量与扣减必须在同一临界区完成。
// 分开写（先查后扣）在并发下必然超卖 —— 两个 goroutine 都通过检查，然后都扣减。
func TestHierarchicalBudget_NoOversellUnderConcurrency(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})

	var wg sync.WaitGroup
	success := 0
	var mu sync.Mutex

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			if _, err := root.Reserve(BudgetVector{Experiments: 1}); err == nil {
				mu.Lock()
				success++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()

	if success != 10 {
		t.Errorf("应恰好成功 10 次（预算上限），实际 %d 次", success)
	}
	if got := root.Usage().ExperimentsConsumed; got != 0 {
		t.Errorf("仅预占未消费时 consumed 应为 0，实际 %d", got)
	}
	if got := root.Usage().ExperimentsReserved; got != 10 {
		t.Errorf("应预占 10，实际 %d", got)
	}
}

// TestHierarchicalBudget_ReleaseReturnsUnused 验证释放归还未用部分。
//
// 实验结束时释放「未使用的预占」，
// 否则一次超额预占会永久占住额度，后续候选无预算可用。
func TestHierarchicalBudget_ReleaseReturnsUnused(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})

	res, err := root.Reserve(BudgetVector{Experiments: 5})
	if err != nil {
		t.Fatalf("预占失败：%v", err)
	}

	// 只用了 2，释放剩下 3
	root.Release(res.ID, BudgetVector{Experiments: 2})

	u := root.Usage()
	if u.ExperimentsConsumed != 2 {
		t.Errorf("已消耗应为 2，实际 %d", u.ExperimentsConsumed)
	}
	if u.ExperimentsAvailable != 8 {
		t.Errorf("剩余可用应为 8（10-2），实际 %d", u.ExperimentsAvailable)
	}
}

// TestHierarchicalBudget_ReleaseIdempotent 验证重复释放幂等。
//
// 重复释放必须只生效一次。否则一次误调用就能把额度「刷」回来，
// 账本完全失去约束力。
func TestHierarchicalBudget_ReleaseIdempotent(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})

	res, _ := root.Reserve(BudgetVector{Experiments: 5})
	root.Release(res.ID, BudgetVector{Experiments: 2})
	first := root.Usage()

	// 再释放一次同一个 ID
	root.Release(res.ID, BudgetVector{Experiments: 2})
	second := root.Usage()

	if first != second {
		t.Errorf("重复释放不应改变账目：%+v vs %+v", first, second)
	}
}

// TestHierarchicalBudget_TerminalReleasesAll 验证终态释放全部预占。
//
// 任务终止时如果还有未释放的预占，
// 那份额度会永久悬空 —— 重启后新任务拿不到，
// 而老任务已经不在了，没人会去释放它。
func TestHierarchicalBudget_TerminalReleasesAll(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 20})

	_, _ = root.Reserve(BudgetVector{Experiments: 5})
	_, _ = root.Reserve(BudgetVector{Experiments: 3})

	root.ReleaseAll()

	u := root.Usage()
	if u.ExperimentsReserved != 0 {
		t.Errorf("终态后不应有未释放预占，实际 %d", u.ExperimentsReserved)
	}
	if u.ExperimentsAvailable != 20 {
		t.Errorf("全部释放后可用应为 20，实际 %d", u.ExperimentsAvailable)
	}
}

// TestHierarchicalBudget_ConsumptionPropagates 验证子池消耗向上传播。
//
// 父池必须知道子池实际花了多少，否则任务级总账本
// 永远显示「没花」，直到某一刻突然发现超额。
func TestHierarchicalBudget_ConsumptionPropagates(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
	group, err := root.AllocateChild("g1", BudgetVector{Experiments: 6})
	if err != nil {
		t.Fatalf("分配子池失败：%v", err)
	}

	res, err := group.Reserve(BudgetVector{Experiments: 4})
	if err != nil {
		t.Fatalf("子池预占失败：%v", err)
	}
	group.Release(res.ID, BudgetVector{Experiments: 4})

	// 子池消耗 4，父池也应看到 4
	if got := group.Usage().ExperimentsConsumed; got != 4 {
		t.Errorf("子池消耗应为 4，实际 %d", got)
	}
	if got := root.Usage().ExperimentsConsumed; got != 4 {
		t.Errorf("父池应看到子池的消耗 4，实际 %d", got)
	}
}

// TestHierarchicalBudget_VectorNonNegative 验证预算向量不能为负。
func TestHierarchicalBudget_VectorNonNegative(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})

	if _, err := root.Reserve(BudgetVector{Experiments: -1}); err == nil {
		t.Error("负数预占应被拒绝")
	}
	if _, err := root.AllocateChild("c", BudgetVector{Experiments: -5}); err == nil {
		t.Error("负数子池应被拒绝")
	}
}

// TestHierarchicalBudget_RetryPoolSeparate 验证重试池与实验池分开。
//
// 设计文档 §8.2：重试不占用首次实验额度。
// 理由：一个卡在重试的候选不应拖死其他候选。
func TestHierarchicalBudget_RetryPoolSeparate(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 5, Retries: 3})

	// 用光实验额度
	for i := 0; i < 5; i++ {
		if _, err := root.Reserve(BudgetVector{Experiments: 1}); err != nil {
			t.Fatalf("第 %d 次预占失败：%v", i+1, err)
		}
	}
	// 实验额度用完，但重试还能用
	if _, err := root.Reserve(BudgetVector{Experiments: 1}); err == nil {
		t.Error("实验额度已满，不应还能预占实验")
	}
	if _, err := root.Reserve(BudgetVector{Retries: 1}); err != nil {
		t.Errorf("重试额度独立，应仍可用：%v", err)
	}
}

// TestHierarchicalBudget_TreeDepth 验证五级结构可建。
func TestHierarchicalBudget_TreeDepth(t *testing.T) {
	task := NewBudgetPool("task", "", BudgetVector{Experiments: 100, Retries: 50})

	group, err := task.AllocateChild("group-1", BudgetVector{Experiments: 20, Retries: 10})
	if err != nil {
		t.Fatalf("组级分配失败：%v", err)
	}
	candidate, err := group.AllocateChild("cand-1", BudgetVector{Experiments: 5, Retries: 3})
	if err != nil {
		t.Fatalf("候选级分配失败：%v", err)
	}
	experiment, err := candidate.AllocateChild("exp-1", BudgetVector{Experiments: 1, Retries: 1})
	if err != nil {
		t.Fatalf("实验级分配失败：%v", err)
	}
	retry, err := experiment.AllocateChild("retry-1", BudgetVector{Retries: 1})
	if err != nil {
		t.Fatalf("重试级分配失败：%v", err)
	}

	if retry.Depth() != 5 {
		t.Errorf("重试池深度应为 5，实际 %d", retry.Depth())
	}
	if task.Depth() != 1 {
		t.Errorf("任务池深度应为 1，实际 %d", task.Depth())
	}
}

// TestHierarchicalBudget_NoDoubleDeduction 验证子池预占不会重复扣减父池可用。
//
// 这是我在实现时踩到的真实 bug：
//
//	AllocateChild 时已经把子池额度记进父池 reserved（「划走」），
//	而 availableLocked 又减了一遍子池的 reserved —— 重复扣减。
//
// 现象：父池 10、划给子池 6 后 available=4（对）；
// 子池再预占 2，父池 available 变成 2（错，应为 4）。
//
// 后果：父池会「凭空少掉」额度，后面想再分配子池时会误报余量不足，
// 导致后续假设组拿不到预算 —— 而账面上明明还有钱。
func TestHierarchicalBudget_NoDoubleDeduction(t *testing.T) {
	root := NewBudgetPool("root", "", BudgetVector{Experiments: 10})
	child, err := root.AllocateChild("g1", BudgetVector{Experiments: 6})
	if err != nil {
		t.Fatalf("分配子池失败：%v", err)
	}

	// 划走 6 后，父池可用应为 4
	if got := root.Available().Experiments; got != 4 {
		t.Fatalf("父池可用应为 4，实际 %d", got)
	}

	// 子池预占 2 —— 这是子池自己的事，不该再影响父池可用
	if _, err := child.Reserve(BudgetVector{Experiments: 2}); err != nil {
		t.Fatalf("子池预占失败：%v", err)
	}
	if got := root.Available().Experiments; got != 4 {
		t.Errorf("子池预占不应改变父池可用（应为 4），实际 %d —— 重复扣减", got)
	}

	// 子池消费 2 后，父池可用仍是 4（消耗不影响可用，只影响 consumed）
	res, _ := child.Reserve(BudgetVector{Experiments: 1})
	child.Release(res.ID, BudgetVector{Experiments: 1})
	if got := root.Available().Experiments; got != 4 {
		t.Errorf("子池消耗不应改变父池可用，实际 %d", got)
	}
	if got := root.Usage().ExperimentsConsumed; got != 1 {
		t.Errorf("父池应看到子池消耗 1，实际 %d", got)
	}
}
