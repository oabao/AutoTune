package controlplane

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/experiment"
)

// 本文件实现 ④-4b：构建与产物登记。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §6.1（④-4b）
//
// 职责边界**很窄**，刻意不扩张：
//
//	不判断候选好坏 —— 那是评价层的事
//	不重试         —— 那是 ④-7 的事
//	不清理         —— 那是 ④-4c / ④-7 的事
//
// 但它必须回答三个关系到「数据是否可信」的问题：
//
//	① 构建出来的是哪个东西？   ⇒ 产物 hash（不是「构建成功了」这句空话）
//	② 花了多久、输出是什么？   ⇒ 耗时 + 日志
//	③ 失败是候选的错还是环境的错？⇒ 复用 ④-3 的失败归类
//
// 为什么产物 hash 必须真算——
//
//	「构建成功」是状态，「产物是什么」才是可复现的前提。
//	只记成功时，两个不同的产物在报告里长得一样，
//	而其中一个可能就是让性能退化的那个。

// BuildRequest 是一次构建的输入。
//
// 与 adapter.Context 分开：adapter 是**执行面插件接口**，
// 它不知道实验/候选/快照这些控制面概念。本结构是控制面视角的
// 「构建这件事需要什么」，由本层翻译成 adapter.Context 再调插件。
type BuildRequest struct {
	ExperimentID   string
	CandidateID    string
	AdapterID      string
	AdapterVersion string
	// SnapshotDir 是 ④-4a 物化出的快照目录（构建的输入源）。
	SnapshotDir string
	// OutputDir 是产物输出目录。
	OutputDir string
	// BuildMode 来自 CapabilityProfile。
	BuildMode adapter.BuildMode
	// Configuration 是当前生效配置（部分构建需要）。
	Configuration map[string]interface{}
	// DeclaredExecutable 是 BuildSpec.ExecutablePath 的声明值（相对源码根）。
	//
	// 构建器在 Result.Data["executable"] 自报时以自报为准；都没有时
	// 由 SourceType 决定是报错还是放行（F8）。
	DeclaredExecutable string
	// SourceType 是程序声明（binary / source / docker）。
	//
	// 用于决定「缺可执行入口」是否致命：source 型程序缺入口 ⇒ 报错
	// （它必然要跑构建产物）；binary 型是预装二进制，入口来自 ContextConfig，
	// 不经过这里。
	SourceType string
}

// ArtifactRecord 是一个构建产物的登记记录。
type ArtifactRecord struct {
	RelPath string `json:"rel_path"`
	Hash    string `json:"hash"`
	Size    int64  `json:"size"`
}

// BuildOutput 是构建结果。
type BuildOutput struct {
	// Artifacts 是产物清单（按路径排序）。
	Artifacts []ArtifactRecord `json:"artifacts"`
	// BuildHash 是构建产物的整体 hash（用于 ContractHash 的 build_hash）。
	BuildHash string `json:"build_hash"`
	// Log 是构建输出（成功与失败都保留）。
	//
	// 成功也保留：失败往往不是这次，而是「上个月那次构建为什么慢」。
	Log string `json:"log"`
	// DurationMs 是构建耗时。
	DurationMs int64 `json:"duration_ms"`
	// Skipped 表示本次未执行构建（NONE / ARTIFACT 模式）。
	Skipped bool `json:"skipped"`
	// SkipReason 说明为什么跳过。
	SkipReason string `json:"skip_reason,omitempty"`

	// Executable 是**本次构建确定的**可执行入口（F8）。
	//
	// 修前这里没有这个字段，下游只能靠 <ws>/bin/<name> 猜 ——
	// 而 C#/Java/Rust 的产物位置都不是那样。猜错且工作区残留旧产物时，
	// 实验会静默跑在旧二进制上。
	//
	// 空值表示「本次不需要可执行入口」（BuildModeNone 的纯参数化程序），
	// 或「构建器与声明都没给出」—— 后者由 SourceType 决定是报错还是放行。
	Executable *ExecutableRef `json:"executable,omitempty"`
}

// Builder 是构建器端口。
//
// 由 Adapter SDK 实现（`adapter.Adapter.Build` 的薄适配），
// 本层只依赖这个接口 —— 便于测试用 fake 覆盖超时、失败、逃逸等场景。
type Builder interface {
	Build(ctx context.Context, req BuildRequest) (*adapter.Result, error)
}

// BuildError 是构建失败的分类结果。
type BuildError struct {
	// Failure 是 ④-3 的失败归类（候选问题 vs 环境问题）。
	Failure DispatchFailure
	// Log 是构建输出。
	Log string
	// Err 是底层错误。
	Err error
}

func (e *BuildError) Error() string {
	return fmt.Sprintf("构建失败（%s）：%s", e.Failure.Status, e.Failure.Reason)
}

func (e *BuildError) Unwrap() error { return e.Err }

// ExecuteBuild 执行一次构建并登记产物。
//
// 返回的 BuildOutput 在失败时也**非零**（带 Log 与 DurationMs）：
// 失败时丢日志的话，运维只看到「构建失败」四个字，
// 而真实原因（缺哪个头文件、哪个符号未定义）全丢了。
// 但失败时 Artifacts 与 BuildHash 一定为空 ——
// 半截产物被当成可用是更严重的问题。
func ExecuteBuild(ctx context.Context, req BuildRequest, b Builder) (BuildOutput, error) {
	out := BuildOutput{}

	// ① NONE / ARTIFACT 不调构建器
	//
	// 调了会怎样：一个不需要构建的程序（纯运行时参数）可能没有 Build 实现，
	// 调用直接报错，于是这个候选被记成「构建失败」—— 而它本该正常跑。
	switch req.BuildMode {
	case adapter.BuildModeNone:
		out.Skipped = true
		out.SkipReason = "构建模式 NONE：变更仅涉及运行时数据，无需构建"
		return out, nil
	case adapter.BuildModeArtifact:
		// ARTIFACT 不现场编译，但**必须登记实际使用的制品**。
		//
		// codex 评审：只返回 Skipped=true 时，后续部署节点无法区分
		// 「有合法制品」与「仅跳过构建」—— 前者可部署，后者无物可部署。
		out.Skipped = true
		out.SkipReason = "构建模式 ARTIFACT：使用预构建制品，不做现场编译"
		artifacts, hash, err := registerArtifacts(req.OutputDir, nil)
		if err != nil {
			return out, &BuildError{
				Failure: DispatchFailure{
					Status: experiment.ExperimentInfrastructureInvalid,
					Reason: "制品清单登记失败：" + err.Error(),
				},
				Err: err,
			}
		}
		if len(artifacts) == 0 {
			// 声明用制品却没有任何制品 ⇒ 后续无从部署。
			// 判基础设施故障（不是候选问题）：制品来源是平台侧配置。
			err := fmt.Errorf("ARTIFACT 模式但制品目录 %s 为空，无可部署制品", req.OutputDir)
			return out, &BuildError{
				Failure: DispatchFailure{
					Status: experiment.ExperimentInfrastructureInvalid,
					Reason: err.Error(),
				},
				Err: err,
			}
		}
		out.Artifacts = artifacts
		out.BuildHash = hash
		return out, nil
	}

	if b == nil {
		return out, &BuildError{Failure: DispatchFailure{
			Status: classifyNilBuilder(),
			Reason: "未提供构建器",
		}}
	}

	// ② 调构建
	start := nowMillis()
	res, err := b.Build(ctx, req)
	out.DurationMs = nowMillis() - start

	// ③ 底层错误 ⇒ 归类
	if err != nil {
		// 用结构化入口：上游返回 CodedError 时按 Code 判定，不看文案
		failure := ClassifyFailure(err)
		out.Log = extractBuildLog(res)
		return out, &BuildError{Failure: failure, Log: out.Log, Err: err}
	}

	// ④ 构建器自己报失败（err 为空但 Status 非 SUCCESS）
	out.Log = extractBuildLog(res)
	if res != nil && res.Status != "" && res.Status != adapter.StatusSuccess {
		reason := "构建器返回状态 " + res.Status
		if f, ok := res.Data["error"].(string); ok && f != "" {
			reason = f
		}
		// 用「构建器自报的失败原因」做归类：它比 Status 字符串
		// 更可能带出真实原因（"undefined: foo" vs "FAILED"）。
		failure := ClassifyFailure(fmt.Errorf("%s", reason))
		return out, &BuildError{Failure: failure, Log: out.Log, Err: fmt.Errorf("%s", reason)}
	}

	// ⑤ 登记产物（从 OutputDir 真实扫描 + 校验路径）
	artifacts, hash, err := registerArtifacts(req.OutputDir, res)
	if err != nil {
		return out, &BuildError{
			Failure: DispatchFailure{
				Status: classifyArtifactIssue(),
				Reason: err.Error(),
			},
			Log: out.Log,
			Err: err,
		}
	}
	out.Artifacts = artifacts
	out.BuildHash = hash

	// ⑥ 确定可执行入口（F8）
	//
	// 修前这里什么都不做，下游只能按 <ws>/bin/<name> 猜 ——
	// 而 C#/Java/Rust 的产物位置都不是那样，猜错且工作区残留旧产物时
	// 实验会静默跑在旧二进制上。
	ref, xerr := resolveBuildExecutable(req, res)
	if xerr != nil {
		return out, &BuildError{
			Failure: DispatchFailure{
				Status: experiment.ExperimentInfrastructureInvalid,
				Reason: "可执行入口未确定：" + xerr.Error(),
			},
			Log: out.Log,
			Err: xerr,
		}
	}
	out.Executable = ref
	return out, nil
}

// resolveBuildExecutable 从构建器自报 / 声明 / SourceType 决定入口。
//
// 三类程序的处置不同：
//
//	source  必须有入口（它跑的就是本次构建的产物）⇒ 缺则报错
//	binary  入口来自 ContextConfig["command"]，不归构建管 ⇒ 不要求
//	其他    （docker 等）同样不要求
func resolveBuildExecutable(req BuildRequest, res *adapter.Result) (*ExecutableRef, error) {
	reported := ""
	if res != nil && res.Data != nil {
		if s, ok := res.Data[buildExecutableKey].(string); ok {
			reported = s
		}
	}

	if reported == "" && req.DeclaredExecutable == "" {
		if req.SourceType == "source" {
			// 源码型程序没有入口就无法执行；而猜是**不能接受**的
			// （猜错会静默跑旧产物 —— 见 f8_executable_entry_repro_test.go）
			return nil, fmt.Errorf(
				"源码型程序（SourceType=source）必须给出可执行入口：" +
					"构建器需在 Result.Data[\"executable\"] 上报，或 BuildSpec 声明 ExecutablePath")
		}
		return nil, nil
	}

	ref, err := ResolveExecutable(req.OutputDir, req.DeclaredExecutable, reported)
	if err != nil {
		return nil, err
	}
	return &ref, nil
}

// buildExecutableKey 是 adapter.Result.Data 里可执行入口的键。
//
// 用独立 key 而不是从 artifacts 里挑：哪个文件是入口是**构建知识**，
// 只有构建器知道（Java 的 .jar、C# 的 .dll + 启动器都长得不像可执行文件）。
const buildExecutableKey = "executable"

// buildArtifactKey 是 adapter.Result.Data 里产物列表的键。
const buildArtifactKey = "artifacts"

// extractBuildLog 从 adapter.Result 里取构建日志。
func extractBuildLog(res *adapter.Result) string {
	if res == nil || res.Data == nil {
		return ""
	}
	if s, ok := res.Data["log"].(string); ok {
		return s
	}
	return ""
}

// registerArtifacts 扫描输出目录并登记产物。
//
// 两条都做，缺一不可：
//
//	① 用构建器自报的产物列表（它知道哪些是产物、哪些是中间文件）
//	② 校验每个路径确实在输出目录内
//
// 只做 ① 时，构建器报一个 `../escaped` 就能把文件写到任意位置 ——
// 构建器是外部实现，不能假定它可信。
// 只做 ②（全目录扫描）时，中间文件（.o / .d）会被当成产物登记，
// 而它们的 hash 会随编译顺序变化，导致 BuildHash 不稳定。
func registerArtifacts(outputDir string, res *adapter.Result) ([]ArtifactRecord, string, error) {
	if outputDir == "" {
		return nil, "", fmt.Errorf("缺产物输出目录")
	}

	// 收集构建器自报的产物
	var reported []string
	if res != nil && res.Data != nil {
		switch v := res.Data[buildArtifactKey].(type) {
		case []string:
			reported = append(reported, v...)
		case []interface{}:
			for _, it := range v {
				if s, ok := it.(string); ok {
					reported = append(reported, s)
				}
			}
		}
	}

	// 未自报产物时退化为「扫描目录里的常规文件」
	// （部分 Adapter 不返回清单，只写文件）
	if len(reported) == 0 {
		err := filepath.Walk(outputDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			rel, relErr := filepath.Rel(outputDir, path)
			if relErr != nil {
				return relErr
			}
			reported = append(reported, filepath.ToSlash(rel))
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			return nil, "", fmt.Errorf("扫描产物目录失败: %w", err)
		}
	}

	sort.Strings(reported)
	records := make([]ArtifactRecord, 0, len(reported))
	for _, rel := range reported {
		full, clean, err := resolveInsideDir(outputDir, rel)
		if err != nil {
			return nil, "", err
		}
		fi, err := os.Stat(full)
		if err != nil {
			return nil, "", fmt.Errorf("产物 %s 不存在: %w", clean, err)
		}
		if fi.IsDir() {
			continue
		}
		body, err := os.ReadFile(full)
		if err != nil {
			return nil, "", fmt.Errorf("读产物 %s 失败: %w", clean, err)
		}
		records = append(records, ArtifactRecord{
			RelPath: clean,
			Hash:    hashBuildBytes(body),
			Size:    fi.Size(),
		})
	}

	h, err := computeBuildHash(records)
	if err != nil {
		return nil, "", err
	}
	return records, h, nil
}

// computeBuildHash 计算构建产物整体 hash。
//
// 只含路径 + 内容 hash + 大小，不含时间/绝对路径/遍历顺序。
// 含时间的话同一份产物每次构建都算出新 hash，缓存永不命中。
func computeBuildHash(records []ArtifactRecord) (string, error) {
	sorted := make([]ArtifactRecord, len(records))
	copy(sorted, records)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].RelPath < sorted[j].RelPath })

	raw, err := json.Marshal(struct {
		Version   string           `json:"version"`
		Artifacts []ArtifactRecord `json:"artifacts"`
	}{Version: "rsi-build-v1", Artifacts: sorted})
	if err != nil {
		return "", fmt.Errorf("序列化构建产物清单失败: %w", err)
	}
	return hashBuildBytes(raw), nil
}

// resolveInsideDir 把相对路径解析到目录内，越界拒绝。
//
// 与物化器/快照同一套检查。这里特别重要：构建器是**外部实现**，
// 它返回的路径不能假定可信。
func resolveInsideDir(root, rel string) (string, string, error) {
	if rel == "" {
		return "", "", fmt.Errorf("产物路径为空")
	}
	if strings.ContainsRune(rel, 0) {
		return "", "", fmt.Errorf("产物路径含空字节: %q", rel)
	}
	if filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("产物路径不能是绝对路径: %s", rel)
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." {
		return "", "", fmt.Errorf("非法产物路径: %s", rel)
	}
	full := filepath.Join(root, clean)
	relToRoot, err := filepath.Rel(root, full)
	if err != nil {
		return "", "", fmt.Errorf("非法产物路径: %s", rel)
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("产物路径越出输出目录: %s", rel)
	}
	return full, filepath.ToSlash(relToRoot), nil
}

// hashBuildBytes 计算内容 sha256（hex）。
func hashBuildBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// ============================================================
// 小工具
// ============================================================

// nowMillis 返回当前毫秒时间戳。
func nowMillis() int64 { return time.Now().UnixMilli() }

// classifyNilBuilder 是「没有构建器」的状态归类。
//
// 判基础设施故障而非候选问题：配置错误属于平台侧问题，
// 不该让候选背这个锅。
func classifyNilBuilder() experiment.ExperimentStatus {
	return experiment.ExperimentInfrastructureInvalid
}

// classifyArtifactIssue 是「产物登记失败」的状态归类。
//
// 产物路径越界/不存在是构建器实现的问题，不是候选内容的问题。
func classifyArtifactIssue() experiment.ExperimentStatus {
	return experiment.ExperimentInfrastructureInvalid
}
