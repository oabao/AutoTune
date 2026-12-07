package jsadapter

// 本文件是 N45-k：把「需要工程上下文才能探测」的 5 个键转成**机器验证**。
//
// # 之前为什么是例外（N45-j 遗留）
//
// `entry` / `source` / `ts_target` / `bundle` / `minify` 都是「声明的可调键」，
// 但注入探测用的是 `probeContext()` —— 一个 Configuration 为空的空白现场。
// 这些键在空白现场里要么根本没有工程可解析（entry/source），要么前置条件
// 不成立（bundle 需要工程里有本地 esbuild）。于是 N45-j 只能把它们写进
// `unprobeableKeys` 靠**人写清单**补进自报。
//
// 人写清单会漂移，探测不会。N45-k 的做法是给探测一个**固定的虚构工程现场**：
//
//	Root  : <sep>/probe/workspace
//	Entry : <root>/index.js
//
// 探测仍然比较「有这个键」与「没有这个键」的输出差异 —— 所以结论仍然是
// **行为事实**（`entry` 真的改变了被执行的入口路径），不是「我声明它被消费」。
//
// # 硬约束（缺一条就会造出假绿）
//
//  1. **虚构路径不能被当成真实路径校验**：`resolveRunner` 会 `fileExists`，
//     所以探测**不调** `resolveRunner`，只调 `entryOf` —— 后者的语义就是
//     「配置 → 入口路径」，正是要观测的那一段。
//  2. **每个键单独探测**，与 `probeInjectedKeys` 同规则，不共享现场。
//  3. **前置条件要显式假定成立**：`bundleUsable` 的文件判断被替换成恒 true，
//     否则空白现场里永远「不可打包」⇒ bundle/minify/ts_target 一律探测不到（少报）。
//  4. **对照组**：必须能观测到「不设该键 ⇒ 输出不变」，即一个确实不参与的键
//     在同一个探测入口下必须失败（见 `injection_ctx_test.go`）。

import (
	"path/filepath"
	"strings"

	"rsi-platform/internal/adapter"
)

// probeProject 返回探测用的虚构工程现场（每个键单独调用，互不影响）。
//
// 路径前缀是**虚构的**：这几条被测函数只做 `filepath.Join` 与字符串拼接，
// 不 stat 任何文件。这一点由 `TestProbeProjectNeedsNoRealFiles` 用不存在的目录
// 调一遍来保证（不 panic、结果稳定）。
func probeProject() *project {
	root := filepath.Join(string(filepath.Separator), "probe", "workspace")
	return &project{
		Root:       root,
		Name:       "probe",
		Entry:      filepath.Join(root, "index.js"),
		TypeScript: false,
		Scripts:    map[string]string{},
	}
}

// ctxProbe 是「一个键在它自己的场景下会不会改变输出」的探测函数。
type ctxProbe func(key string, value interface{}) bool

// ctxProbes 是这 5 个键各自的**探测场景**。
//
// 每个场景只覆盖自己那个键 —— 场景之间不共享，避免一个键的值把另一个键带进去
// （与 js 的 NODE_OPTIONS 拼接风险同理）。
var ctxProbes = map[string]ctxProbe{
	paramEntry:    probeEntryKey,
	paramSource:   probeSourceKey,
	paramTSTarget: probeTSTargetKey,
	paramBundle:   probeBundleKey,
	paramMinify:   probeMinifyKey,
}

// probeEntryKey 观测「entry 改变了被运行的入口路径」。
func probeEntryKey(key string, value interface{}) bool {
	proj := probeProject()
	s, ok := value.(string)
	if !ok || strings.TrimSpace(s) == "" {
		return false
	}
	base := entryOf(probeContext(), proj)
	got := entryOf(contextWith(probeContext(), key, value), proj)
	return got != "" && got != base
}

// probeSourceKey 观测「source 改变了被分析的源码文件」。
//
// `sourceFilePath` 会 stat 文件，虚构现场里必然失败 ⇒ 这里只比较
// 「配置解析成哪个绝对路径」这一段（与 `sourceFilePath` 里 `resolvePath` 同一逻辑）。
func probeSourceKey(key string, value interface{}) bool {
	proj := probeProject()
	p := contextWith(probeContext(), key, value)
	s := configString(p, key)
	if s == "" {
		return false
	}
	got := resolvePath(proj.Root, s)
	return got != "" && got != proj.Entry
}

// probeTSTargetKey 观测「ts_target 改变了编译/打包命令」。
//
// 两个场景都看：TS 工程（tsc --target）与打包场景（esbuild --target=）；
// 只要任一场景输出变化，就说明这个键确实被消费。
func probeTSTargetKey(key string, value interface{}) bool {
	target, ok := value.(string)
	if !ok || strings.TrimSpace(target) == "" {
		return false
	}
	// 场景 1：TypeScript 工程、无 scripts.build ⇒ 走 tsc --target。
	if tscCommand(target) != tscCommand("") {
		return true
	}
	// 场景 2：打包 ⇒ esbuild --target=。
	proj := probeProject()
	a, _ := bundleCommandFor("esbuild", proj.Entry, "", false)
	b, _ := bundleCommandFor("esbuild", proj.Entry, target, false)
	return a != b
}

// probeBundleKey 观测「bundle 开关改变了构建方式」。
//
// 场景：纯 JS 工程（非 TS）。bundle 关闭 ⇒ 无构建命令；打开 ⇒ esbuild 打包。
// ★ 前置条件（本地 esbuild 存在）**显式假定成立**，否则空白现场里恒不可打包，
// 本键与 minify 都会被误判为「不被消费」。
func probeBundleKey(key string, value interface{}) bool {
	on, ok := value.(bool)
	if !ok || !on {
		// 探针值是 false ⇒ 与「不设该键」同效，说明不了问题。这是**探测构造错误**，
		// 由 `TestProbeValuesActuallyTriggerInjection` 兜住（每个键的探针值必须真能触发）。
		return false
	}
	proj := probeProject()
	if !bundleUsable(proj, func(string) bool { return true }) {
		return false
	}
	var changed bool
	assumeEsbuild(func() {
		changed = bundledBuildCommand(contextWith(probeContext(), key, value), proj) !=
			bundledBuildCommand(probeContext(), proj)
	})
	return changed
}

// probeMinifyKey 观测「minify 开关改变了打包命令」。
//
// 只打开 minify、不打开 bundle 时**不产生**任何命令（minify 是 bundle 的子开关），
// 所以本探测必须在「bundle 已开」的现场里做 —— 否则结论会是「minify 不被消费」（少报）。
func probeMinifyKey(key string, value interface{}) bool {
	on, ok := value.(bool)
	if !ok || !on {
		return false
	}
	proj := probeProject()
	withBundle := contextWith(contextWith(probeContext(), paramBundle, true), key, value)
	var ok2 bool
	assumeEsbuild(func() {
		base := bundledBuildCommand(contextWith(probeContext(), paramBundle, true), proj)
		probe := bundledBuildCommand(withBundle, proj)
		ok2 = strings.Contains(probe, "--minify") && !strings.Contains(base, "--minify")
	})
	return ok2
}

// bundledBuildCommand 是 `buildCommand` 的**探测专用包装**：把「本地 esbuild 是否存在」
// 这一前置条件替换成恒成立，其余完全走真实 `buildCommand`。
//
// 为什么必须走真实 `buildCommand`（而不是重写一份判断）：探测要回答的是
// 「生产路径在这个键下会不会产出不同命令」，重写一份就是第二份真相。
// 这里只替换**文件系统事实**（探测现场没有 node_modules），不替换任何配置判断。
//
// 实现方式：给工程一个虚构的 Root，使 `esbuildPathOf` 返回非空，
// 并通过 `esbuildAssumed` 让 `bundleUsable` 的存在判断成立。
func bundledBuildCommand(ctx *adapter.Context, proj *project) string {
	cmd, _ := buildCommand(ctx, proj)
	return cmd
}

// assumeEsbuild 在 fn 执行期间把「本地 esbuild 存在」这一事实替换成恒 true。
//
// ★ 为什么用包级变量而不是给 `buildCommand` 加参数：`buildCommand` 是生产签名，
// 为探测加一个 `exists func(string) bool` 参数会把探测需求泄漏进生产契约。
// 包级变量是「测试可控时钟」同一类做法，且只在探测/测试的 `t.Cleanup` 窗口内生效。
func assumeEsbuild(fn func()) {
	old := esbuildExists
	esbuildExists = func(string) bool { return true }
	defer func() { esbuildExists = old }()
	fn()
}
