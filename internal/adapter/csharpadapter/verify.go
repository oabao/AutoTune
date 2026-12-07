package csharpadapter

// 本文件实现回滚**核验**（N41，契约见 internal/adapter/rollback_verify.go）。
//
// # 为什么 C# 适配器必须能核验
//
// ApplyConfiguration 会把运行期调优项**固化进产物里的 runtimeconfig.json**
// （writeRuntimeConfig → os.WriteFile）。这是磁盘上的外部状态：
// 读回来一比对就知道回滚到底生效了没有。因此本适配器不能声明
// RollbackConfigIsVerifiableNoop（那会对一份真正被改过的文件说「没变」），
// 必须实现 VerifyRolledBack。
//
// # 核验回答的问题
//
// 不是「RollbackConfig 有没有报错」，而是**「这个产物目录还能不能拿去做下一次实验」**：
//
//	① 还有没有未恢复的基线（= 回滚压根没跑或中途失败）？
//	② 实验前文件里有的每个 configProperties 键，读回后是否还是实验前的值？
//	③ 实验期间被写进去、实验前并不存在的键，是否已被撤销（无残留）？
//
// ③ 单独列出来是因为它是最容易被漏掉的一格：`writeRuntimeConfig` 只做 merge
// （覆盖同名键、从不删键），所以「把基线属性写回去」不等于「文件回到实验前」——
// 候选新增的 System.GC.HeapHardLimit 会留在产物里，用户看到的是一份被悄悄改过的产物。
//
// # 与 RollbackConfig 的分工
//
//	RollbackConfig    「去恢复」，返回自己做成了什么；
//	VerifyRolledBack  「去核对」，只读事实，**不复用** RollbackConfig 的任何返回值。
//
// 期望值来自实验前捕获的基线（captureRuntimeConfigBaseline），不是「刚写进去的值」——
// 拿刚写进去的值当期望再比一次是自证，只能证明「写操作没报错」。
//
// # 已知边界（如实记录）
//
//   - 只核验**产物里的 runtimeconfig.json**。内存里的 ctx.Configuration 由
//     RollbackConfig 恢复、由适配器自身的测试保证；本接口签名只给标准库 context，
//     拿不到 *adapter.Context，读不到那份内存状态。
//   - 比对的是 configProperties 的**语义内容**（逐键值），不是文件字节。
//     代价：仅格式变化（缩进/键序）不会被判脏 —— 那是无害的；
//     收益：`dotnet publish` 重新生成同一份配置时不会把一次好回滚误判成脏
//     （误判脏的后果是这批指标被剥夺资格，比漏报格式差异严重得多）。

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// runtimeConfigBaseline 是「实验开始前」那一份产物 runtimeconfig.json 的事实记录。
//
// 两个用途（同一个结构，两个生命周期）：
//
//	实验进行中 —— Adapter.runtimeBase：未回滚的基线（核验第 ① 问的判据）；
//	回滚之后   —— Adapter.runtimeExpect：核验基准（第 ②③ 问的期望值来源）。
//
// 回滚时从前者搬到后者，而不是清掉：核验需要「实验前是什么」这个事实，
// 而清掉它就等于只能相信「回滚说的话」。
type runtimeConfigBaseline struct {
	// dir 是 outputDirOf(ctx) 的取值（与 writeRuntimeConfig 的 appDir 同一路径推导）。
	dir string
	// path 是 findRuntimeConfig(dir) 的取值（"" = 实验前该目录下没有 runtimeconfig.json）。
	path string
	// raw 是实验前文件的原始字节（用于**精确恢复**，避免 merge 留下的残留）。
	raw []byte
	// props 是实验前文件里的 configProperties（逐键比对的期望值）。
	props map[string]interface{}
	// existed 表示实验前该文件是否存在。
	existed bool
	// trusted 表示这份基线是否可信。false = 读取或解析实验前文件失败，
	// 此时**不能**用这份基线做比对（会把「读不到」粉饰成「对得上」），
	// 回滚也退回旧的合并写回路径。
	trusted bool
	// why 是 trusted=false 的原因（写进核验错误文案）。
	why string
	// written 是实验期间写进文件的 configProperties 键并集（残留检测用）。
	written map[string]interface{}
}

// 编译期断言：C# 适配器有外部状态（产物里的 runtimeconfig.json），因此必须能被核验。
//
// 有人删掉 VerifyRolledBack 时编译直接失败，而不是静默退化成「未核验」。
var _ adapter.RollbackVerifier = (*Adapter)(nil)

// captureRuntimeConfigBaseline 在**任何写入之前**捕获实验前的产物配置基线。
//
// 路径推导必须与 writeRuntimeConfig 完全一致（outputDirOf → findRuntimeConfig），
// 否则核验会对着另一个文件比对，结论再「通过」也没有意义。
func captureRuntimeConfigBaseline(dir string) *runtimeConfigBaseline {
	base := &runtimeConfigBaseline{
		dir:     dir,
		trusted: true,
		written: map[string]interface{}{},
		props:   map[string]interface{}{},
	}
	path := findRuntimeConfig(dir)
	if path == "" {
		// 实验前该目录下没有 runtimeconfig.json：可信事实（globs 成功且无匹配）。
		return base
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		base.trusted = false
		base.why = fmt.Sprintf("无法读取实验前的 %s: %v", path, err)
		return base
	}
	props, perr := parseRuntimeConfigProps(raw)
	if perr != nil {
		base.trusted = false
		base.why = fmt.Sprintf("无法解析实验前的 %s: %v", path, perr)
		return base
	}
	base.path = path
	base.raw = raw
	base.props = props
	base.existed = true
	return base
}

// noteWrittenRuntimeProps 记录「本轮实验写进过文件的 configProperties 键」。
//
// 只有键集合有意义（残留检测只需要知道「这个键是我们写的」），值仅用于排障文案。
func (a *Adapter) noteWrittenRuntimeProps(props map[string]interface{}) {
	if len(props) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.runtimeBase == nil {
		return
	}
	if a.runtimeBase.written == nil {
		a.runtimeBase.written = map[string]interface{}{}
	}
	for k, v := range props {
		a.runtimeBase.written[k] = v
	}
}

// VerifyRolledBack 读回产物 runtimeconfig.json，核对它是否真的回到了实验前。
//
// 返回 nil 表示**按事实核对**确认无误；返回 error 表示核验不通过，
// 文案写清「期望什么、实际什么」。
func (a *Adapter) VerifyRolledBack(_ context.Context) error {
	a.mu.Lock()
	pending := a.runtimeBase
	expect := a.runtimeExpect
	a.mu.Unlock()

	if pending != nil {
		// 基线还在 = 回滚没跑完（RollbackConfig 未调用或恢复失败）。
		// 这一条能独立成立，不必再去看文件内容。
		return fmt.Errorf("runtimeconfig.json 仍未回滚（实验前基线仍在快照中，路径 %s）", baselinePathOf(pending))
	}
	if expect == nil {
		// 从未应用过配置 ⇒ 本轮实验没有写任何产物文件，无外部状态需要核对。
		return nil
	}
	if !expect.trusted {
		// 基线不可信时**不得**判通过：那等于用一份读不到的证据替适配器担保。
		return fmt.Errorf("无法核验 runtimeconfig.json：%s", expect.why)
	}
	return verifyRuntimeConfigBaseline(expect)
}

// verifyRuntimeConfigBaseline 是核验的主体（纯读 + 比对，无副作用）。
func verifyRuntimeConfigBaseline(base *runtimeConfigBaseline) error {
	actualPath := findRuntimeConfig(base.dir)

	if !base.existed {
		if actualPath != "" {
			return fmt.Errorf("实验前 %s 下没有 runtimeconfig.json，回滚后却出现 %s（产物目录被留下了新文件）",
				base.dir, actualPath)
		}
		return nil
	}
	if actualPath == "" {
		// 实验前有、回滚后按同一路径推导找不到：无法确认恢复，也不假装通过。
		return fmt.Errorf("无法核验：实验前存在 %s，回滚后按同一路径推导已找不到 runtimeconfig.json", base.path)
	}

	raw, err := os.ReadFile(actualPath)
	if err != nil {
		return fmt.Errorf("无法读回 %s 核对恢复结果: %v", actualPath, err)
	}
	actualProps, perr := parseRuntimeConfigProps(raw)
	if perr != nil {
		return fmt.Errorf("无法核验：读回的 %s 不是合法 JSON: %v", actualPath, perr)
	}

	problems := make([]string, 0, len(base.props))
	// ② 实验前的每个键都必须逐键回到实验前的值。
	for _, key := range sortedPropKeys(base.props) {
		want := base.props[key]
		got, ok := actualProps[key]
		if !ok {
			problems = append(problems, fmt.Sprintf("%s 未恢复（实验前 %s，读回后该键已消失）",
				key, canonicalJSONValue(want)))
			continue
		}
		if !propValueEqual(want, got) {
			problems = append(problems, fmt.Sprintf("%s 未恢复到实验前（期望 %s，实际 %s）",
				key, canonicalJSONValue(want), canonicalJSONValue(got)))
		}
	}
	// ③ 实验期间写进去、实验前不存在的键必须已被撤销（merge 不删键的残留）。
	for _, key := range sortedPropKeys(base.written) {
		if _, inBaseline := base.props[key]; inBaseline {
			continue
		}
		if got, ok := actualProps[key]; ok {
			problems = append(problems, fmt.Sprintf("残留参数 %s=%s（实验前不存在，回滚未撤销）",
				key, canonicalJSONValue(got)))
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s 未恢复到实验前状态：%s", actualPath, strings.Join(problems, "；"))
	}
	return nil
}

// restoreRuntimeConfig 把产物 runtimeconfig.json 恢复到实验前状态。
//
// 两条路径：
//
//   - 基线可信且实验前文件存在 ⇒ 写回**原始字节**（精确恢复）。
//     绝不能用 writeRuntimeConfig 的合并写回：它只覆盖属性、不删除候选新增的键，
//     结果是「回滚报成功但产物里留下残留」（核验第 ③ 问会如实判脏）。
//   - 基线不可信 / 实验前没有该文件 ⇒ 沿用改造前的合并写回路径，
//     保证无基线场景的行为逐字节不变。
//
// 返回被恢复的文件路径（未产生文件副作用时返回空串）。
func restoreRuntimeConfig(base *runtimeConfigBaseline, appDir string, cfg map[string]interface{}) (string, error) {
	if base == nil || !base.trusted || !base.existed {
		if _, err := writeRuntimeConfig(appDir, cfg); err != nil {
			return "", err
		}
		return "", nil
	}
	if err := os.WriteFile(base.path, base.raw, 0o644); err != nil {
		return "", fmt.Errorf("写回 %s 失败: %w", base.path, err)
	}
	return base.path, nil
}

// parseRuntimeConfigProps 解析 runtimeconfig.json 里的 runtimeOptions.configProperties。
//
// 结构不合法（不是 JSON / runtimeOptions 不是对象 / configProperties 不是对象）
// 一律返回错误：核验宁可说「无法核验」，也不要把半个文件当成完整事实。
func parseRuntimeConfigProps(raw []byte) (map[string]interface{}, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, fmt.Errorf("文件为空")
	}
	root := map[string]interface{}{}
	if err := json.Unmarshal([]byte(trimmed), &root); err != nil {
		return nil, fmt.Errorf("JSON 解析失败: %w", err)
	}
	opts, ok := root["runtimeOptions"].(map[string]interface{})
	if !ok {
		if root["runtimeOptions"] == nil {
			// 没有 runtimeOptions 也是合法形态（例如空 {}）：configProperties 视为空集合。
			return map[string]interface{}{}, nil
		}
		return nil, fmt.Errorf("runtimeOptions 不是对象")
	}
	rawProps, exists := opts["configProperties"]
	if !exists || rawProps == nil {
		return map[string]interface{}{}, nil
	}
	props, ok := rawProps.(map[string]interface{})
	if !ok {
		return nil, fmt.Errorf("configProperties 不是对象")
	}
	return props, nil
}

// propValueEqual 比较两个 configProperties 值是否等价。
//
// 用 JSON 规范化后比较：baseline 的值来自 JSON 解析（数字是 float64），
// 而写入路径的期望值可能是 int64/bool（runtimeConfigProperties 的产出）。
// 直接 == 会把这些**同一语义**的值判成不同，从而造出一个恒假的核验。
func propValueEqual(want, got interface{}) bool {
	return canonicalJSONValue(want) == canonicalJSONValue(got)
}

// canonicalJSONValue 把值序列化成稳定字符串（排障文案与等值比较共用一份口径）。
func canonicalJSONValue(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprintf("%T(%v)", v, v)
	}
	return string(b)
}

// sortedPropKeys 返回字典序的键，保证核验文案与遍历顺序稳定。
func sortedPropKeys(m map[string]interface{}) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// baselinePathOf 返回基线对应的路径（用于错误文案；无文件时给出目录）。
func baselinePathOf(base *runtimeConfigBaseline) string {
	if base == nil {
		return ""
	}
	if base.path != "" {
		return base.path
	}
	if base.dir != "" {
		return base.dir
	}
	return "（未推导出产物目录）"
}
