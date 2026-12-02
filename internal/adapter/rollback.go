package adapter

import (
	"fmt"
	"sort"
	"strings"
	"sync"
)

// 本文件承载「参数实验结束后恢复用户工程文件」的契约（D03 §3.3 原则二的安全阀）。
//
// 背景（真机事故）：部分适配器把候选配置直接写进用户工程的声明文件
// （Rust 改写 Cargo.toml 的 [profile.release]，还会留一份 <file>.rsi-orig 备份）。
// 适配器的 ApplyConfiguration 会存快照、RollbackConfig 能恢复，但**此前没有任何调用方**：
//   - 候选之间不回滚 → 下一个候选在被污染的工程文件上应用配置（基线不可信）；
//   - 任务结束/失败/取消后不回滚 → 用户的仓库被永久改写成某个候选的 profile，
//     用户毫不知情（事故现象：lto="fat" / codegen-units=1 / strip=true 被留在仓库里）。
//
// 因此这里提供三样东西：
//   1. ConfigRollbacker —— 适配器的可选能力接口（不改动 Adapter 必需方法集）；
//   2. RollbackTracker  —— 一次任务内的回滚累计器（供 Run 结束统一告知用户）；
//   3. 统一文案           —— 「已恢复被修改的工程文件 / 恢复失败，请检查 *.rsi-orig」。

// ConfigRollbacker 是 Adapter 的可选能力：撤销 ApplyConfiguration 对用户工程文件的改写。
//
// 只改内存/环境变量的适配器不需要实现；实现了就必须保证幂等
// （无快照时返回 rolled_back=false，可重复调用）。
type ConfigRollbacker interface {
	RollbackConfig(ctx *Context) (*Result, error)
}

// RollbackOutcome 是一次回滚的结构化结果。
type RollbackOutcome struct {
	// Supported 表示该适配器是否具备回滚能力（false 时应视为「无需回滚」）。
	Supported bool
	// RolledBack 表示是否真的撤销了改动（无快照时为 false）。
	RolledBack bool
	// RestoredFiles 是被恢复的工程文件（绝对路径），用于向用户展示。
	RestoredFiles []string
}

// RollbackConfiguration 调用适配器的回滚能力；未实现时返回 Supported=false 且不报错。
func RollbackConfiguration(a Adapter, ctx *Context) (RollbackOutcome, error) {
	out := RollbackOutcome{}
	rb, ok := a.(ConfigRollbacker)
	if !ok {
		return out, nil
	}
	out.Supported = true
	res, err := rb.RollbackConfig(ctx)
	if err != nil {
		return out, err
	}
	if res == nil {
		return out, nil
	}
	if res.Status != StatusSuccess {
		msg := strings.TrimSpace(res.Error)
		if msg == "" {
			msg = "适配器返回失败状态"
		}
		return out, fmt.Errorf("%s", msg)
	}
	if b, ok := res.Data["rolled_back"].(bool); ok {
		out.RolledBack = b
	}
	out.RestoredFiles = restoredFilesOf(res.Data)
	return out, nil
}

// restoredFilesOf 从回滚结果里收集被恢复的工程文件路径。
//
// 约定：适配器把「被恢复的文件列表」放在 Data 里以 restored_ 开头的键下
// （当前是 restored_cargo_toml: []string）。这里按约定取值而不写死键名，
// 后续新增语言适配器（pom.xml / go.mod …）无需改本函数。
func restoredFilesOf(data map[string]interface{}) []string {
	if data == nil {
		return nil
	}
	keys := make([]string, 0, len(data))
	for k := range data {
		if strings.HasPrefix(k, "restored_") {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out []string
	for _, k := range keys {
		switch v := data[k].(type) {
		case []string:
			out = append(out, v...)
		case string:
			if strings.TrimSpace(v) != "" {
				out = append(out, v)
			}
		}
	}
	return out
}

// RollbackTracker 累计「一次任务内」的回滚情况，供任务结束时统一报告。
//
// 零值可用（内部 map/slice 懒初始化）；并发安全（Rollback 可能来自实验循环与 defer 两处）。
type RollbackTracker struct {
	mu    sync.Mutex
	files map[string]struct{}
	errs  []string
}

// Reset 清空累计状态（每次 Run 开始时调用，避免复用同一实例时串台）。
func (t *RollbackTracker) Reset() {
	if t == nil {
		return
	}
	t.mu.Lock()
	t.files = nil
	t.errs = nil
	t.mu.Unlock()
}

// Rollback 执行一次回滚并累计结果。
//
// 语义约定：
//   - 适配器不支持回滚 → 直接返回（no-op），不记错误；
//   - 回滚出错 → 记录错误，**不返回 error**：回滚是收尾动作，不能让原本成功的任务变成失败；
//   - 多次调用安全：适配器侧无快照时不会重复改动文件。
func (t *RollbackTracker) Rollback(a Adapter, ctx *Context) {
	if t == nil {
		return
	}
	out, err := RollbackConfiguration(a, ctx)
	if !out.Supported {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if err != nil {
		t.errs = append(t.errs, err.Error())
		return
	}
	if len(out.RestoredFiles) == 0 {
		return
	}
	if t.files == nil {
		t.files = make(map[string]struct{}, len(out.RestoredFiles))
	}
	for _, f := range out.RestoredFiles {
		t.files[f] = struct{}{}
	}
}

// Message 返回面向用户的一段汇总文案；没有任何需要报告的内容时返回空串。
//
// 只在「真的动过工程文件」或「回滚失败」时才返回文案：
// 纯内存配置的回滚对用户不可见，不该刷事件。
func (t *RollbackTracker) Message() string {
	if t == nil {
		return ""
	}
	t.mu.Lock()
	files := make([]string, 0, len(t.files))
	for f := range t.files {
		files = append(files, f)
	}
	errs := append([]string(nil), t.errs...)
	t.mu.Unlock()
	if len(files) == 0 && len(errs) == 0 {
		return ""
	}
	sort.Strings(files)
	parts := make([]string, 0, 2)
	if len(files) > 0 {
		parts = append(parts, "已恢复被修改的工程文件："+strings.Join(files, ", "))
	}
	if len(errs) > 0 {
		parts = append(parts, fmt.Sprintf(
			"恢复被修改的工程文件失败：%s；请检查工程目录下的 *.rsi-orig 备份并人工恢复",
			strings.Join(errs, "; ")))
	}
	return strings.Join(parts, "；")
}
