package adapter

import "testing"

// 本文件覆盖 T02 新增的「serve 句柄可选访问契约」（serve_handle.go）：
//   - 三态能力判定：a==nil / 适配器没实现接口 / 实现了但返回 nil / 实现了且返回句柄；
//   - ★ ok 与 handle 两个返回值的**正交语义**（ok 说「支不支持」，handle 说「有没有」）。
//
// 为什么值得单独覆盖：平台层唯一的处置依据就是这个 ok——
//   - !ok ⇒ 适配器没开放句柄（接线缺陷，应跳过候选并报错）；
//   - ok && nil ⇒ 支持但当前没有存活句柄（启动失败或已被回收，同样跳过候选）。
//
// 两者都表现为「拿不到句柄」，但排障方向完全相反（一个要改代码、一个要查启动）。
// 若把 ok && nil 误写成 (nil,false)，上面两条就会合并成一条无信息量的错误。
// 写法沿用 load_driver_test.go 的三态用例，保持同一概念在项目里只有一种测试形态。

// serveHandleStub 实现 ServeHandleProvider：句柄由字段给定（可为 nil）。
//
// 内嵌 Adapter 接口承载「本用例用不到的方法」：ServeHandleOf 只做类型断言 + 调用
// 该接口方法，一次都不会调到 Discover / Benchmark 等方法。
type serveHandleStub struct {
	Adapter
	// handle 是复用的句柄（nil 表示「支持该能力但当前没有存活句柄」）。
	handle *ServeHandle
	// calls 记录被调用次数：用来证明 ok=true 时**真的调用**了适配器，
	// 而不是在断言成功后就不再委托（那会让「支持」变成假承诺）。
	calls int
}

// ServeHandleOf 实现 ServeHandleProvider。
func (s *serveHandleStub) ServeHandleOf(_ *Context) *ServeHandle {
	s.calls++
	return s.handle
}

// TestServeHandleOf_ThreeStates 覆盖四种形态（三态 + 「支持且有句柄」）。
func TestServeHandleOf_ThreeStates(t *testing.T) {
	handle := &ServeHandle{Kind: EnvLocal, Key: "prog-1|/tmp/wd", PID: 4242}
	ctx := &Context{ProgramID: "prog-1", WorkDir: "/tmp/wd"}

	// ① 适配器为 nil：不能 panic，且必须 !ok（没有适配器就没有能力）。
	if got, ok := ServeHandleOf(nil, ctx); ok || got != nil {
		t.Fatalf("nil 适配器应返回 (nil,false)，实际: (%v,%v)", got, ok)
	}

	// ② 适配器没实现 ServeHandleProvider（11 个适配器里的绝大多数）：
	// 必须 !ok，且不能因为「接口里恰好有个同名方法」之类的原因误判成支持。
	if got, ok := ServeHandleOf(&plainAdapter{}, ctx); ok || got != nil {
		t.Fatalf("未实现 ServeHandleProvider 应返回 (nil,false)，实际: (%v,%v)", got, ok)
	}

	// ③ ★ 实现了接口但返回 nil：必须 (nil,true)——这是「支持但没启动」的唯一表达。
	// 若这里返回 false，平台就无法区分「js 没开 serve 能力」与「js 起了但启动失败了」。
	unsupported := &serveHandleStub{}
	got, ok := ServeHandleOf(unsupported, ctx)
	if !ok {
		t.Fatalf("实现了 ServeHandleProvider 时 ok 必须为 true（否则「支持但未启动」无法与「不支持」区分）")
	}
	if got != nil {
		t.Fatalf("适配器返回 nil 时句柄必须为 nil，实际: %v", got)
	}
	if unsupported.calls != 1 {
		t.Fatalf("ok=true 时必须真的调用过适配器的 ServeHandleOf（调用 %d 次）", unsupported.calls)
	}

	// ④ 实现了接口且返回句柄：必须原样透传同一个实例（不得复制/包装）。
	provided := &serveHandleStub{handle: handle}
	got, ok = ServeHandleOf(provided, ctx)
	if !ok || got == nil {
		t.Fatalf("实现了 ServeHandleProvider 且返回句柄应得到 (handle,true)，实际: (%v,%v)", got, ok)
	}
	if got != handle {
		t.Fatalf("必须返回同一个句柄实例（复制会丢掉容器/进程引用）")
	}
	if provided.calls != 1 {
		t.Fatalf("应调用适配器的 ServeHandleOf 恰好 1 次，实际 %d 次", provided.calls)
	}
}

// TestServeHandleOf_NilContextIsSafe 钉住 nil ctx 不 panic。
//
// 为什么要测：本函数是平台层的接线入口，而 ctx 由调用方拼装——「句柄走查」
// 这类排障路径很容易在没读到候选上下文时就调用它。既然 ServeHandleOf 只做
// 类型断言 + 委托，nil ctx 由适配器自己决定语义（返回 nil 即「泛指，取不到」），
// 平台层不该在这里崩掉。
func TestServeHandleOf_NilContextIsSafe(t *testing.T) {
	stub := &serveHandleStub{handle: &ServeHandle{Kind: EnvLocal, Key: "k"}}
	got, ok := ServeHandleOf(stub, nil)
	if !ok || got == nil {
		t.Fatalf("nil ctx 时仍应正常委托并得到 (handle,true)，实际: (%v,%v)", got, ok)
	}
	if _, ok := ServeHandleOf(nil, nil); ok {
		t.Fatalf("nil 适配器 + nil ctx 必须返回 ok=false")
	}
}
