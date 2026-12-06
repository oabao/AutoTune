package controlplane

import (
	"fmt"
	"path/filepath"
	"strings"
)

// 本文件实现 F8 的修法：**可执行入口由构建阶段声明，不由下游猜测**。
//
// # 问题回顾
//
// 修前 `RegistryJobSpecSource` 对 SourceType=source 的程序，用
// `relocateCommand` 按 `<ws>/bin/<name>` **猜**可执行入口。
// 复现（f8_executable_entry_repro_test.go）证明：
//
//   - C#/Java/Rust 的真实产物位置**全部猜不中**
//     （`bin/rsi-publish/<exe>` / `target/<jar>` / `target/release/<bin>`）
//   - 更危险的是：工作区残留旧产物时，猜出来的路径**执行成功且输出旧版本**，
//     实验正常完成、指标正常，但跑的不是候选
//
// # 修法
//
// 入口信息有两个来源，**优先级明确**：
//
//	① 构建器自报（`adapter.Result.Data["executable"]`）—— 最权威，
//	   因为它是真正跑了构建命令的那个实现说的
//	② BuildSpec.ExecutablePath —— 声明值（如 "target/release/app"），
//	   构建器没自报时使用
//
// 两者都没有时：
//
//	若程序是 SourceType=source ⇒ **报错**，不猜。猜错会静默跑旧产物，
//	这比「因为缺声明而失败」严重得多。
//
// # 为什么不用「从 Artifacts 里挑一个可执行的」
//
// Java 的产物是 .jar、C# 是 .dll + 启动器、有些工程既产 lib 又产 bin。
// 「哪个是入口」是**构建知识**，只有构建器与声明者知道；
// 从文件列表反推必然出错，而且错得无声。

// ExecutableRef 是一次构建确定的「该运行哪个文件」。
type ExecutableRef struct {
	// RelPath 是相对**工作区根**的路径（统一相对形式，便于跨机器复算）。
	RelPath string `json:"rel_path"`
	// Origin 说明这个值从哪来（审计用）。
	//
	//	"builder"    ← 构建器自报（最权威）
	//	"declared"   ← BuildSpec.ExecutablePath 声明
	//	"relocated"  ← 旧逻辑猜测（仅用于兼容，且会被标记为不可信）
	Origin string `json:"origin"`
}

// 入口来源常量。
const (
	ExecutableOriginBuilder   = "builder"
	ExecutableOriginDeclared  = "declared"
	ExecutableOriginRelocated = "relocated"
)

// ResolveExecutable 确定本次实验该运行的可执行入口。
//
// 参数：
//   - workspaceRoot：本次候选的工作区根（绝对路径）
//   - declared：BuildSpec.ExecutablePath（可为空）
//   - builderReported：构建器在 adapter.Result.Data["executable"] 里上报的值（可为空）
//
// 返回：相对工作区根的入口路径 + 来源。**不做任何猜测**。
func ResolveExecutable(workspaceRoot, declared, builderReported string) (ExecutableRef, error) {
	if workspaceRoot == "" {
		return ExecutableRef{}, fmt.Errorf("缺工作区根：无法定位可执行入口")
	}

	// ① 构建器自报优先：它真正跑了构建命令，知道产物落在哪
	if p := strings.TrimSpace(builderReported); p != "" {
		ref, err := toWorkspaceRelative(workspaceRoot, p)
		if err != nil {
			return ExecutableRef{}, fmt.Errorf("构建器上报的入口 %q 无效：%w", p, err)
		}
		ref.Origin = ExecutableOriginBuilder
		return ref, nil
	}

	// ② 声明值
	if p := strings.TrimSpace(declared); p != "" {
		ref, err := toWorkspaceRelative(workspaceRoot, p)
		if err != nil {
			return ExecutableRef{}, fmt.Errorf("声明入口 %q 无效：%w", p, err)
		}
		ref.Origin = ExecutableOriginDeclared
		return ref, nil
	}

	// ③ 都没有 ⇒ 报错，不猜
	return ExecutableRef{}, fmt.Errorf(
		"无法确定可执行入口：构建器未上报 executable，BuildSpec 也未声明 ExecutablePath。" +
			"拒绝按 <workspace>/bin/<name> 猜测 —— 猜错会让实验静默跑在上一次的旧产物上")
}

// toWorkspaceRelative 把绝对或相对路径统一成「相对工作区根」的形式，并做越界检查。
//
// 越界检查不能省：入口若指向工作区之外（如 /usr/bin/env），
// 后续把工作区整体归档/复制时这个入口就失效了，而失效发生在
// **另一次实验**里 —— 那时已经很难追溯到是这里写错了。
func toWorkspaceRelative(workspaceRoot, p string) (ExecutableRef, error) {
	clean := filepath.Clean(p)
	if !filepath.IsAbs(clean) && !strings.HasPrefix(clean, workspaceRoot) {
		// 已经是相对路径：直接校验不越界
		if strings.HasPrefix(clean, "..") {
			return ExecutableRef{}, fmt.Errorf("路径 %q 越出工作区", p)
		}
		return ExecutableRef{RelPath: filepath.ToSlash(clean)}, nil
	}

	rel, err := filepath.Rel(filepath.Clean(workspaceRoot), clean)
	if err != nil {
		return ExecutableRef{}, err
	}
	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ExecutableRef{}, fmt.Errorf("路径 %q 不在工作区 %q 内", p, workspaceRoot)
	}
	return ExecutableRef{RelPath: filepath.ToSlash(rel)}, nil
}

// ExecutableAbs 把入口 ref 还原成绝对路径（供执行侧使用）。
func ExecutableAbs(workspaceRoot string, ref ExecutableRef) string {
	if ref.RelPath == "" {
		return ""
	}
	return filepath.Join(workspaceRoot, filepath.FromSlash(ref.RelPath))
}
