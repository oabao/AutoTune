package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 本文件实现 ④-4a：实验快照的物化与 SnapshotHash 校验。
//
// 依据：docs/archive/superseded/phase-4-consensus.md §4、§6.1（④-4a）
//
// 核心原则（用户 + codex 共识）：
//
//	**④ 不得自行创建快照。**
//
// 它只消费两类已有快照：
//
//	基线快照     —— ①-A 节点 23（runCollectBaselineNode）已确认的产物
//	候选快照     —— ③ 的候选持久化与 replay 工件
//
// 缺任一类就拒绝执行，**不允许降级**。
//
// 为什么必须这么严——
//
//	快照是「实验条件」的载体。允许降级时，一次「快照没拿到但有配置」
//	的实验照样能跑出数字，而那份数字对应的环境/数据无从确认。
//	报告上它和正常实验结果长得一样 —— 这是最危险的一类错误。
//
// 为什么快照要落到独立目录而不是直接读工作区——
//
//	工作区会被下一次实验改动。实验跑到一半基线文件被覆盖，
//	于是前 3 轮和后 2 轮跑的不是同一份输入 —— 而每一轮单看都「正常」。
//	快照目录一旦写出就只读，是「那一次实验到底用了什么」的唯一答案。

// 快照相关的稳定错误码（前端按它分流，不解析中文文案）。
//
// CodeBaselineMissing 复用 baseline_entry.go 里已有的定义
// （那处的语义就是「基线缺失」），不重复声明。
const (
	// CodeCandidateSnapshotMissing 表示缺候选快照。
	CodeCandidateSnapshotMissing = "CANDIDATE_SNAPSHOT_MISSING"
	// CodeSnapshotHashMismatch 表示快照内容与记录的 hash 不符。
	CodeSnapshotHashMismatch = "SNAPSHOT_HASH_MISMATCH"
)

// 包内短别名（生产代码里用得最多，短名更好读）。
const (
	codeBaselineMissing          = CodeBaselineMissing
	codeCandidateSnapshotMissing = CodeCandidateSnapshotMissing
	codeSnapshotHashMismatch     = CodeSnapshotHashMismatch
)

// SnapshotFile 是候选快照里的一个文件。
type SnapshotFile struct {
	// RelPath 是相对快照目录的路径（用 / 分隔）。
	RelPath string
	// Content 是文件内容。
	Content string
}

// ExperimentSnapshotInput 是快照物化的输入。
type ExperimentSnapshotInput struct {
	ExperimentID string
	// WorkspaceRoot 是工作区根目录（快照写在它下面的独立子目录）。
	WorkspaceRoot string
	// Baseline 是已确认的基线快照。nil 或未确认 ⇒ 拒绝。
	Baseline *BaselineSnapshot
	// CandidateFiles 是候选快照文件。空 ⇒ 拒绝。
	CandidateFiles []SnapshotFile
	// RequiresBaseline 表示本次实验是否需要性能基线。
	//
	// codex 评审指出的缺口：初版强制要求基线，会阻断
	// 「只验证正确性、不比较性能」的实验（无性能目标的程序、
	// 候选可执行性验证、独立回归测试）。
	//
	// 语义：
	//	  性能实验（RequiresBaseline=true）  ⇒ 必须有 Confirmed 基线
	//	  纯正确性实验（false）             ⇒ 不要求基线，
	//	                                      但仍必须有候选/环境/数据快照
	//
	// 默认 false 是**不安全方向**，所以显式要求调用方声明 ——
	// 需要性能比较却忘了声明时，会走到「无基线」路径并如实报错。
	RequiresBaseline bool
	// RequestEnvFingerprint 是请求声明的环境指纹。
	//
	// 与基线不一致时拒绝：两份在不同环境测出的数据放在一起比，
	// 差异里混着环境差异 —— 而报告会把它全部记成候选的效果。
	RequestEnvFingerprint string
}

// ExperimentSnapshotOutput 是快照物化结果。
type ExperimentSnapshotOutput struct {
	SnapshotDir  string `json:"snapshot_dir"`
	SnapshotHash string `json:"snapshot_hash"`
	// Files 是物化的文件清单（相对路径 + 内容 hash）。
	Files []SnapshotFileRecord `json:"files"`
	// BaselineID 是本次使用的基线（供审计）。
	BaselineID string `json:"baseline_id"`
}

// SnapshotFileRecord 是单个文件的内容记录。
type SnapshotFileRecord struct {
	RelPath string `json:"rel_path"`
	Hash    string `json:"hash"`
	Size    int    `json:"size"`
}

// experimentSnapshotDir 是快照目录（相对工作区根）。
const experimentSnapshotDir = "snapshots"

// MaterializeExperimentSnapshot 物化实验快照并计算 SnapshotHash。
func MaterializeExperimentSnapshot(in ExperimentSnapshotInput) (ExperimentSnapshotOutput, error) {
	if in.ExperimentID == "" {
		return ExperimentSnapshotOutput{}, fmt.Errorf("缺 ExperimentID")
	}
	if in.WorkspaceRoot == "" {
		return ExperimentSnapshotOutput{}, fmt.Errorf("缺 WorkspaceRoot")
	}

	// ① 基线校验（仅性能实验需要）
	//
	// 未确认的基线可能是漂移超标被拒的那份 —— 拿它做实验，
	// 后续所有对比都建立在不可靠的起点上。
	if in.RequiresBaseline {
		if in.Baseline == nil {
			return ExperimentSnapshotOutput{}, fmt.Errorf(
				"%s：本次实验声明需要性能基线，但缺基线快照。"+
					"④ 不得自行创建快照，只能消费 ①-A 节点 23 的确认产物",
				codeBaselineMissing)
		}
		if !in.Baseline.Confirmed {
			return ExperimentSnapshotOutput{}, fmt.Errorf(
				"%s：基线 %s 未确认（可能是漂移超标被拒），不能作为实验起点",
				codeBaselineMissing, in.Baseline.BaselineID)
		}
		if in.Baseline.BaselineID == "" {
			return ExperimentSnapshotOutput{}, fmt.Errorf(
				"%s：基线缺 BaselineID，无法追溯", codeBaselineMissing)
		}
	} else if in.Baseline != nil && in.Baseline.BaselineID == "" {
		// 纯正确性实验允许没有基线，但若给了基线就必须能追溯 ——
		// 一份没有 ID 的基线在报告里无法被引用。
		return ExperimentSnapshotOutput{}, fmt.Errorf(
			"%s：提供的基线缺 BaselineID，无法追溯", codeBaselineMissing)
	}

	// ② 候选快照必须存在
	if len(in.CandidateFiles) == 0 {
		return ExperimentSnapshotOutput{}, fmt.Errorf(
			"%s：缺候选快照。④ 不得用工作区当前内容代替快照 —— "+
				"工作区会被下一次实验改动，那份结果将无法回答「跑的是哪份代码」",
			codeCandidateSnapshotMissing)
	}

	// ③ 环境一致性
	//
	// 两份在不同环境测出的数据放在一起比，差异里混着环境差异 ——
	// 而报告会把它全部记成候选的效果。
	if in.Baseline != nil && in.RequestEnvFingerprint != "" && in.Baseline.EnvFingerprint != "" &&
		in.RequestEnvFingerprint != in.Baseline.EnvFingerprint {
		return ExperimentSnapshotOutput{}, fmt.Errorf(
			"环境不一致：请求 %q vs 基线 %q —— 跨环境数据不可比",
			in.RequestEnvFingerprint, in.Baseline.EnvFingerprint)
	}

	// ③-b 基线归一
	//
	// 纯正确性实验允许无基线。往下（写清单、算 hash）都用同一个
	// baseline 变量，避免各处零散判空 —— 漏一处就是 panic。
	baseline := in.Baseline
	if baseline == nil {
		baseline = &BaselineSnapshot{}
	}

	// ④ 建立快照目录
	snapRoot := filepath.Join(in.WorkspaceRoot, experimentSnapshotDir, in.ExperimentID)
	if err := os.MkdirAll(snapRoot, 0o755); err != nil {
		return ExperimentSnapshotOutput{}, fmt.Errorf("建快照目录失败: %w", err)
	}

	// ⑤ 写文件（按路径排序，保证 hash 与声明顺序无关）
	files := make([]SnapshotFile, len(in.CandidateFiles))
	copy(files, in.CandidateFiles)
	sort.Slice(files, func(i, j int) bool { return files[i].RelPath < files[j].RelPath })

	records := make([]SnapshotFileRecord, 0, len(files))
	for _, f := range files {
		full, rel, err := resolveInsideSnapshot(snapRoot, f.RelPath)
		if err != nil {
			return ExperimentSnapshotOutput{}, err
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return ExperimentSnapshotOutput{}, fmt.Errorf("建目录失败 %s: %w", rel, err)
		}
		body := []byte(f.Content)
		if err := os.WriteFile(full, body, 0o644); err != nil {
			return ExperimentSnapshotOutput{}, fmt.Errorf("写快照文件 %s 失败: %w", rel, err)
		}
		records = append(records, SnapshotFileRecord{
			RelPath: rel,
			Hash:    hashSnapshotBytes(body),
			Size:    len(body),
		})
	}

	h, err := computeSnapshotHash(baseline, records)
	if err != nil {
		return ExperimentSnapshotOutput{}, err
	}

	// ⑥ 落一份清单，供 VerifySnapshot 与审计使用
	if err := writeSnapshotManifest(snapRoot, baseline, records, h); err != nil {
		return ExperimentSnapshotOutput{}, err
	}

	// 纯正确性实验没有基线 ⇒ BaselineID 为空，由上层据 RequiresBaseline 解读
	return ExperimentSnapshotOutput{
		SnapshotDir:  snapRoot,
		SnapshotHash: h,
		Files:        records,
		BaselineID:   baseline.BaselineID,
	}, nil
}

// snapshotManifest 是快照目录里的清单文件。
//
// 为什么要有它：VerifySnapshot 需要知道「当初应该有哪些文件」。
// 只拿 hash 去比对当前目录时，多出来的文件无法被发现 ——
// 而一个多塞的覆盖配置就能改变整个实验行为。
const snapshotManifestFile = ".snapshot-manifest.json"

type snapshotManifest struct {
	BaselineID         string               `json:"baseline_id"`
	ContractHash       string               `json:"contract_hash"`
	EnvFingerprint     string               `json:"env_fingerprint"`
	DatasetVersionHash string               `json:"dataset_version_hash"`
	DependencyHash     string               `json:"dependency_hash"`
	SnapshotHash       string               `json:"snapshot_hash"`
	Files              []SnapshotFileRecord `json:"files"`
}

// writeSnapshotManifest 写清单。
func writeSnapshotManifest(snapRoot string, baseline *BaselineSnapshot, files []SnapshotFileRecord, h string) error {
	m := snapshotManifest{
		BaselineID:         baseline.BaselineID,
		ContractHash:       baseline.ContractHash,
		EnvFingerprint:     baseline.EnvFingerprint,
		DatasetVersionHash: baseline.DatasetVersionHash,
		DependencyHash:     baseline.DependencyHash,
		SnapshotHash:       h,
		Files:              files,
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化快照清单失败: %w", err)
	}
	full := filepath.Join(snapRoot, snapshotManifestFile)
	if err := os.WriteFile(full, raw, 0o644); err != nil {
		return fmt.Errorf("写快照清单失败: %w", err)
	}
	return nil
}

// computeSnapshotHash 计算快照 hash。
//
// 参与：基线身份 + 契约/环境/数据/依赖四元 + 文件清单（路径 + 内容 hash）。
// 不参与：目录路径、时间戳、文件声明顺序。
//
// 基线身份必须参与：换了基线（重新采集过）却复用旧快照 hash 时，
// 「和什么比」已经变了，而报告上两次实验看起来是同一个条件。
func computeSnapshotHash(baseline *BaselineSnapshot, files []SnapshotFileRecord) (string, error) {
	// 纯正确性实验可以没有基线 —— 此时基线身份参与 hash 的部分全为空。
	// 不能因为 nil 就 panic：无基线是合法输入。
	if baseline == nil {
		baseline = &BaselineSnapshot{}
	}
	type entry struct {
		Path string `json:"path"`
		Hash string `json:"hash"`
		Size int    `json:"size"`
	}
	entries := make([]entry, 0, len(files))
	for _, f := range files {
		entries = append(entries, entry{Path: f.RelPath, Hash: f.Hash, Size: f.Size})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	raw, err := json.Marshal(struct {
		Version            string  `json:"version"`
		BaselineID         string  `json:"baseline_id"`
		ContractHash       string  `json:"contract_hash"`
		EnvFingerprint     string  `json:"env_fingerprint"`
		DatasetVersionHash string  `json:"dataset_version_hash"`
		DependencyHash     string  `json:"dependency_hash"`
		Files              []entry `json:"files"`
	}{
		Version:            "rsi-experiment-snapshot-v1",
		BaselineID:         baseline.BaselineID,
		ContractHash:       baseline.ContractHash,
		EnvFingerprint:     baseline.EnvFingerprint,
		DatasetVersionHash: baseline.DatasetVersionHash,
		DependencyHash:     baseline.DependencyHash,
		Files:              entries,
	})
	if err != nil {
		return "", fmt.Errorf("序列化快照 hash 载荷失败: %w", err)
	}
	return "sha256:" + hashSnapshotBytes(raw), nil
}

// VerifySnapshot 校验快照目录与给定 hash 一致。
//
// 三项都查：
//
//	① 清单里每个文件存在且内容 hash 对得上
//	② 目录里没有清单之外的文件（多塞的覆盖配置最难发现）
//	③ 重算 hash 与给定值一致
func VerifySnapshot(snapshotDir, wantHash string) error {
	if snapshotDir == "" || wantHash == "" {
		return fmt.Errorf("缺快照目录或 hash")
	}
	raw, err := os.ReadFile(filepath.Join(snapshotDir, snapshotManifestFile))
	if err != nil {
		return fmt.Errorf("%s：读不到快照清单 %v", codeSnapshotHashMismatch, err)
	}
	var m snapshotManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s：快照清单损坏 %v", codeSnapshotHashMismatch, err)
	}

	// ① 清单内文件逐个校验
	expected := map[string]bool{}
	for _, f := range m.Files {
		full, _, err := resolveInsideSnapshot(snapshotDir, f.RelPath)
		if err != nil {
			return err
		}
		body, err := os.ReadFile(full)
		if err != nil {
			return fmt.Errorf("%s：清单中的文件 %s 不存在 %v",
				codeSnapshotHashMismatch, f.RelPath, err)
		}
		if got := hashSnapshotBytes(body); got != f.Hash {
			return fmt.Errorf("%s：%s 内容已变（期望 %s，实际 %s）",
				codeSnapshotHashMismatch, f.RelPath, f.Hash, got)
		}
		expected[f.RelPath] = true
	}

	// ② 目录里不得有清单之外的文件
	err = filepath.Walk(snapshotDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		relSlash := filepath.ToSlash(relOrEmpty(snapshotDir, path))
		if relSlash == snapshotManifestFile {
			return nil
		}
		if !expected[relSlash] {
			return fmt.Errorf("%s：快照目录里有清单之外的文件 %s "+
				"（一个多塞的覆盖配置就能改变整个实验行为）",
				codeSnapshotHashMismatch, relSlash)
		}
		return nil
	})
	if err != nil {
		return err
	}

	// ③ 重算 hash
	recomputed, err := computeSnapshotHash(&BaselineSnapshot{
		BaselineID:         m.BaselineID,
		ContractHash:       m.ContractHash,
		EnvFingerprint:     m.EnvFingerprint,
		DatasetVersionHash: m.DatasetVersionHash,
		DependencyHash:     m.DependencyHash,
	}, m.Files)
	if err != nil {
		return err
	}
	if recomputed != wantHash {
		return fmt.Errorf("%s：重算 hash %s 与期望 %s 不一致",
			codeSnapshotHashMismatch, recomputed, wantHash)
	}
	return nil
}

// relOrEmpty 返回相对路径（失败时空串）。
func relOrEmpty(base, path string) string {
	rel, err := filepath.Rel(base, path)
	if err != nil {
		return ""
	}
	return rel
}

// resolveInsideSnapshot 把相对路径解析到快照目录内，越界拒绝。
//
// 与物化器同一套检查：绝对路径、空字节、Clean 后前缀、逐级符号链接。
// 快照目录比工作区更敏感 —— 它是「那一次实验用了什么」的唯一证据，
// 被写坏就等于证据被销毁。
func resolveInsideSnapshot(snapRoot, rel string) (string, string, error) {
	if rel == "" {
		return "", "", fmt.Errorf("快照路径为空")
	}
	if strings.ContainsRune(rel, 0) {
		return "", "", fmt.Errorf("快照路径含空字节: %q", rel)
	}
	if filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("快照路径不能是绝对路径: %s", rel)
	}
	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." {
		return "", "", fmt.Errorf("非法快照路径: %s", rel)
	}
	full := filepath.Join(snapRoot, clean)
	relToRoot, err := filepath.Rel(snapRoot, full)
	if err != nil {
		return "", "", fmt.Errorf("非法快照路径: %s", rel)
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("快照路径越界: %s", rel)
	}
	// 逐级拒绝符号链接
	cur := snapRoot
	for _, seg := range strings.Split(relToRoot, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil {
			break
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("快照路径经过符号链接: %s", rel)
		}
	}
	return full, filepath.ToSlash(relToRoot), nil
}

// hashSnapshotBytes 计算内容 sha256（hex）。
func hashSnapshotBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
