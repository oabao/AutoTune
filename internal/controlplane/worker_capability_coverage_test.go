package controlplane

import (
	"sort"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/worker"
)

// 本文件覆盖 N30 的**真实形态**（2026-12-06 修正了最初的错误判断）。
//
// # 我最初判断错了什么
//
// 我一开始认为「local-worker 只声明 go/cpp/java，其余 5 个适配器的分布式
// 永远静默失效」。写测试后被打回来两次：
//
//	① local-worker 是**进程内执行器**，按设计不参与 CanDispatch
//	   （dispatcher.go:349 要求 worker 声明 remote_exec，而 CapRemoteExec
//	   的注释明确写着「仅独立 rsi-worker 进程声明」）。
//	② 唯一参与 CanDispatch 的 rsi-worker 已经从 bootstrap.Builtins()
//	   **动态推导**能力（cmd/rsi-worker/main.go:46 的 defaultCapabilities），
//	   所以「声明与适配器集合不一致」这条路径本来就是通的。
//
// # 真实问题是什么
//
// `defaultCapabilities` 推导出 **13 个能力标签**：
//
//	cpp csharp go java javascript typescript js ts php python rust rs cargo
//
// 而内置只有 8 个语言适配器。多出来的 5 个是**同义变体与工具名**：
//
//	js / ts               ← jsadapter.SupportedLanguages 里的别名
//	rs / cargo            ← rustadapter.SupportedLanguages 里的别名与**工具名**
//	javascript / typescript ← jsadapter 的两套命名
//
// 这些别名对语言解析**毫无作用**：`ResolveLanguage` 匹配的是
// `manifest.Language`（单数，如 "javascript"），不是 SupportedLanguages
// （adapter/registry.go:262）。
//
// 后果不是「静默失效」（推导与检查用同一个 CanonicalLanguage，总能对上），
// 而是：
//
//	· 能力标签语义混乱：`cargo` 是包管理器不是语言，把 worker 标成
//	  「支持 cargo」毫无意义，未来按能力做路由/展示会被误导
//	· 需要显式声明能力的部署方（--capabilities 手工指定）必须知道
//	  这 13 个标签中的哪一个，而它无法从「我有 rust 适配器」推出来

// TestWorkerCapabilityLabelsAreOnePerLanguage 是 N30 的**核心**。
//
// 断言：rsi-worker 推导出的能力标签，每个都必须是某适配器
// `manifest.Language` 的归一化值 —— 不允许把 SupportedLanguages 里的
// 别名/工具名也变成能力标签。
//
// 为什么这样定标准：能力标签的消费方是 `CanDispatch` 的能力匹配，
// 而匹配的语义是「这台 worker 能跑哪种语言」。判断「能跑哪种语言」
// 的权威字段是 `manifest.Language`（ResolveLanguage 就是用它）。
// 别名是给人输入用的便利，不是能力维度。
func TestWorkerCapabilityLabelsAreOnePerLanguage(t *testing.T) {
	areg := bootstrap.Builtins()

	// 权威集合：各适配器的 manifest.Language 归一化值
	authoritative := map[string]string{} // canon → adapterID
	for _, m := range areg.List() {
		if m == nil || m.Type != adapter.AdapterTypeLanguage {
			continue
		}
		c := adapter.CanonicalLanguage(m.Language)
		if c == "" {
			continue
		}
		authoritative[c] = m.AdapterID
	}

	// 直接断言**生产实现**（不是复刻一份副本）。
	//
	// 这一点很关键：我第一版在这里复刻了 old defaultCapabilities 的推导逻辑，
	// 于是「生产已修好」而「测试断言的是副本」—— 测试仍红。
	// 现在调用的是 worker.CapabilitiesFromRegistry，生产改了测试会跟着变。
	derived := map[string]bool{}
	for _, c := range worker.CapabilitiesFromRegistry(areg) {
		derived[c] = true
	}

	var extra []string
	for c := range derived {
		if _, ok := authoritative[c]; !ok {
			extra = append(extra, c)
		}
	}
	sort.Strings(extra)

	if len(extra) > 0 {
		t.Fatalf("能力标签里有 %d 个不是任何适配器的 manifest.Language（是别名或工具名）：%v\n"+
			"权威标签应是：%v\n"+
			"这些标签对 ResolveLanguage 无用（它匹配 manifest.Language），"+
			"只会让「这台 worker 支持什么语言」变得不可推理。",
			len(extra), extra, capSortedKeys(authoritative))
	}
}

// TestEachLanguageAdapterIsReachableByItsOwnLanguage 是对照组：
// 每个语言适配器都必须能被自己的 manifest.Language 解析到。
//
// 没有这一条，把 SupportedLanguages 全部清空也能让上面通过 ——
// 而那样 RSI 就没有语言能力可声明了。
func TestEachLanguageAdapterIsReachableByItsOwnLanguage(t *testing.T) {
	areg := bootstrap.Builtins()
	for _, m := range areg.List() {
		if m == nil || m.Type != adapter.AdapterTypeLanguage {
			continue
		}
		if _, got, err := areg.ResolveLanguage(m.Language); err != nil {
			t.Fatalf("适配器 %s 声明的语言 %q 无法解析到自己: %v",
				m.AdapterID, m.Language, err)
		} else if got.AdapterID != m.AdapterID {
			t.Fatalf("语言 %q 解析到了 %s，期望 %s", m.Language, got.AdapterID, m.AdapterID)
		}
	}
}

// TestRemoteWorkerCanDispatchEveryLanguage 验证修正后 rsi-worker 能派发所有语言。
//
// 这是「修正后没把功能弄坏」的保证：能力标签收敛到 manifest.Language
// 之后，每种语言仍必须可派发。
func TestRemoteWorkerCanDispatchEveryLanguage(t *testing.T) {
	areg := bootstrap.Builtins()

	// 用生产推导（不是复刻），再补 remote_exec 成为可派发 worker
	caps := append([]string{}, worker.CapabilitiesFromRegistry(areg)...)
	caps = append(caps, worker.CapRemoteExec)
	seen := map[string]bool{}
	for _, c := range worker.CapabilitiesFromRegistry(areg) {
		seen[c] = true
	}

	mgr := worker.NewManager(30e9)
	if err := mgr.Register(&worker.Worker{
		ID: "remote-1", Status: worker.StatusReady,
		Resources:    worker.Resources{CPUTotal: 8, CPUAvailable: 8, MemoryTotalMB: 16384, MemoryAvailableMB: 16384},
		Capabilities: caps,
	}); err != nil {
		t.Fatalf("注册 worker: %v", err)
	}
	d := worker.NewDispatcher(mgr)

	if len(seen) == 0 {
		t.Fatal("没有任何语言能力，测试无意义")
	}
	for c := range seen {
		if !d.CanDispatch(worker.Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{c}}) {
			t.Fatalf("语言 %q 无法派发（能力标签收敛后不可用）", c)
		}
	}
}

// TestLocalWorkerIsNotDispatchTarget 锁住 ① —— 我最初判断错的那一点。
//
// local-worker **不声明** remote_exec，因此永远不是 CanDispatch 的目标。
// 这不是缺陷，是设计（worker.go:64 的注释写明）。
//
// 留这条测试的原因：我一开始就是在这里判断错的，把它钉住，
// 下次有人想「让 local-worker 也参与远程派发」时会先看到这条。
func TestLocalWorkerIsNotDispatchTarget(t *testing.T) {
	mgr := worker.NewManager(30e9)
	if err := mgr.Register(&worker.Worker{
		ID: "local-worker", Status: worker.StatusReady,
		Resources:    worker.Resources{CPUTotal: 4, CPUAvailable: 4, MemoryTotalMB: 8192, MemoryAvailableMB: 8192},
		Capabilities: []string{"go", "cpp", "java"}, // 生产声明，无 remote_exec
	}); err != nil {
		t.Fatalf("注册 worker: %v", err)
	}
	d := worker.NewDispatcher(mgr)

	if d.CanDispatch(worker.Requirements{CPU: 1, MemoryMB: 512, Capabilities: []string{"go"}}) {
		t.Fatal("local-worker 未声明 remote_exec 却被选为派发目标：" +
			"CanDispatch 的 remote_exec 门槛失效，任务可能被派给进程内 worker 后无人认领")
	}
}

// capSortedKeys 返回 map 的排序键（报错信息用，避免 map 遍历顺序不稳）。
//
// 不叫 sortedKeys：生产代码 freeze_hash.go:238 已有同名函数，
// 同包内重名会编译失败。
func capSortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
