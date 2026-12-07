package rustadapter

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现回滚**核验**（N32 决策 P0-2，设计 phase-4-consensus §1.1）。
//
// # 为什么 Rust 适配器必须实现它
//
// 全平台的适配器里，唯一会把候选配置写进**用户仓库里的源文件**的就是这一支：
// `ApplyConfiguration` 会改写 `Cargo.toml` 的 `[profile.release]`
// （lto / codegen-units / strip / panic / opt-level / incremental），
// 并在旁边留一份 `<Cargo.toml>.rsi-orig` 备份。
//
// 也就是说「回滚到底有没有真的生效」在这里是可被外部观察的：
// 文件内容在磁盘上，读回来一比就知道。别的适配器（go / php 等）只改内存里的
// 配置 map，没有可读回的外部状态 —— 它们的正确表达是
// `RollbackConfigNoopDeclarer`（本次配置回滚无状态变更，可静态证明），不是伪造一个恒过核验。
//
// # 核验回答的问题
//
// 不是「RollbackConfig 有没有报错」，而是**「现在这个仓库还能不能拿去做下一次实验」**：
//
//	① 还有没有未恢复的快照（= 有文件还没回滚）？
//	② 每个被恢复的文件，读回来的内容是否等于实验前那份（sha256 比对）？
//	③ 侧车备份 `*.rsi-orig` 有没有残留在用户仓库里？
//
// ③ 单独列出来是因为它最容易被忽略：内容恢复对了但备份文件留在仓库里，
// 用户下次 `git status` 会看到一个自己没创建过的文件 —— 上一轮就是这样被发现的
// （真机事故：lto="fat" / codegen-units=1 / strip=true 被留在仓库里）。

// 编译期断言：Rust 适配器必须实现核验能力。
//
// 这个断言的意义不是「多实现一个接口」，而是把「本适配器有外部状态、
// 因此必须能被核验」这条契约钉在编译期 —— 有人删掉 VerifyRolledBack 时，
// 编译会直接失败，而不是静默退化成「未核验」。
var _ adapter.RollbackVerifier = (*Adapter)(nil)

// VerifyRolledBack 读回 Cargo.toml，核对它是否真的回到了实验前的内容。
//
// 与 RollbackConfig 的分工：
//
//	RollbackConfig    「去恢复」，返回自己做成了什么；
//	VerifyRolledBack  「去核对」，只看事实，不复用 RollbackConfig 的任何返回值。
//
// 两者必须独立：若核验直接相信回滚的返回值，那它核的只是「回滚有没有说谎」
// 这个无意义的问题。
//
// 已知边界（如实记录，不做假）：
//
//   - 只核验**文件**状态。`ctx.Configuration`（内存 map）在回滚后被恢复成快照，
//     但本接口拿不到 `*adapter.Context`（签名是标准库 context），
//     因此内存配置的正确性仍由适配器自身的测试与 `adapter.ResetConfiguration`
//     保证。核验能证明的是「用户仓库干净」，这恰好是唯一会持久化的那部分。
//   - 只核验**本次进程记录过的路径**。用户仓库里历史遗留的 `.rsi-orig`
//     （上一次运行留下的）不属于本次回滚的责任范围，不报为失败 ——
//     报它会让「别人的债」变成这次实验的失败原因。
func (a *Adapter) VerifyRolledBack(_ context.Context) error {
	a.tomlMu.Lock()
	pending := make([]string, 0, len(a.tomlBackups))
	for path := range a.tomlBackups {
		pending = append(pending, path)
	}
	records := make(map[string]*tomlRestoreRecord, len(a.restoreRecords))
	for path, rec := range a.restoreRecords {
		records[path] = rec
	}
	a.tomlMu.Unlock()

	sort.Strings(pending)
	if len(pending) > 0 {
		// 还有快照 = 有文件没恢复。这一条能独立成立，不必再去看文件内容：
		// 快照还在说明 RollbackConfig 中途失败或根本没被调用。
		return fmt.Errorf("%d 个 Cargo.toml 仍未回滚: %s", len(pending), strings.Join(pending, ", "))
	}

	paths := make([]string, 0, len(records))
	for path := range records {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	problems := make([]string, 0, len(paths))
	for _, path := range paths {
		rec := records[path]
		if rec == nil {
			continue
		}
		actual, err := os.ReadFile(path)
		if err != nil {
			problems = append(problems, fmt.Sprintf("无法读回 %s 核对恢复结果: %v", path, err))
			continue
		}
		if got := contentHash(actual); got != rec.expectedHash {
			problems = append(problems, fmt.Sprintf(
				"%s 内容与实验前不一致（期望 sha256 %s，实际 %s）",
				path, shortHash(rec.expectedHash), shortHash(got)))
		}
		if strings.TrimSpace(rec.backupPath) != "" {
			if _, statErr := os.Stat(rec.backupPath); statErr == nil {
				problems = append(problems, "残留侧车备份 "+rec.backupPath+"（用户仓库里不应留下该文件）")
			}
		}
	}
	if len(problems) > 0 {
		return fmt.Errorf("%s", strings.Join(problems, "；"))
	}
	return nil
}

// shortHash 截取摘要前 12 位用于错误文案（完整 64 位对排障没有额外价值）。
func shortHash(h string) string {
	if len(h) <= 12 {
		return h
	}
	return h[:12]
}
