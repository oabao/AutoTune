package controlplane

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// 本文件实现 ③ 的「候选物化」：把候选变更真正落成工作区里的文件。
//
// 设计依据：docs/design/evolution-core-flow-design.md §5；codex 评审 ③-2
//
// 为什么物化必须独立成一步、且必须在候选哈希之前——
//
//	ComputeCandidateHash 拒绝空的 MaterializedManifestHash
//	（见 candidate_identity.go）。理由：候选 hash 要反映「实际生成的可执行物」，
//	而非「意图」。同一个参数值，经不同模板版本物化出的配置文件可能字节不同；
//	只对意图做 hash，两个真正不同的可执行物会得到同一个 candidate_hash，
//	去重层随即把它们合并，于是复用了一份错误的实验结果。
//
// 但这个要求带来一个空洞：物化器尚未存在时，候选记录的 ManifestHash 只能
// 填占位串 —— hash 看起来合法，实际不与任何磁盘内容对应。本文件把这个空洞
// 补上：manifest hash 由**真实写出的文件内容**计算。
//
// 三条不可越过的边界：
//
//  1. 只写 source/。其余子目录（build/runtime/dependencies/artifacts/logs/cleanup）
//     属于其它节点，物化器碰它们会把「谁的产物」这件事搅乱。
//     metadata/materialization.json 是唯一例外 —— 回滚需要它。
//  2. 不越出工作区。绝对路径、`..`、符号链接三种逃逸都要挡住；
//     只做字符串前缀检查挡不住符号链接。
//  3. 回滚只撤销本次物化的改动，绝不清空整个工作区。
//     「清空再重建」在单元测试里也能让原文件恢复，但会连带删掉
//     日志、依赖缓存 —— 线上表现为「回滚之后什么都得重下」。

// 物化相关错误哨兵。
var (
	// ErrMaterializeEscape 表示目标路径会离开工作区。
	ErrMaterializeEscape = errors.New("物化路径越出工作区")
	// ErrMaterializeContaminated 表示目标文件既非原始内容也非本次期望内容。
	ErrMaterializeContaminated = errors.New("物化目标被外部修改（污染）")
	// ErrMaterializeUnsupported 表示候选变更类型没有物化规则。
	ErrMaterializeUnsupported = errors.New("候选变更类型不支持物化")
)

// sourceSubdir 是物化的唯一写入目录。
const sourceSubdir = "source"

// materializationMetaFile 是物化元数据文件（相对工作区根）。
const materializationMetaFile = "metadata/materialization.json"

// ============================================================
// 输入输出
// ============================================================

// MaterializedFile 是一个被物化的文件。
type MaterializedFile struct {
	// RelPath 是相对 source/ 的路径（用 / 分隔，跨平台稳定）。
	RelPath string `json:"rel_path"`
	// ChangeType 是产生该文件的变更类型。
	ChangeType string `json:"change_type"`
	// OldHash 是替换前内容的 hash；新建文件为空串。
	//
	// 空串与「hash 不存在」是同义的，回滚据此判断该删还是该还原。
	OldHash string `json:"old_hash"`
	// NewHash 是物化后内容的 hash。
	NewHash string `json:"new_hash"`
	// Mode 是文件模式。
	Mode uint32 `json:"mode"`
}

// MaterializeInput 是单候选物化的输入。
type MaterializeInput struct {
	Candidate CandidateRecord
	Workspace WorkspaceRecord
}

// MaterializeBatchInput 是同候选的多文件物化输入。
//
// 多文件必须整批原子：留半成品会让工作区处于「一半新一半旧」的状态，
// 后续若被误用于构建，产物既不属于原版本也不属于候选版本，
// 而实验报告会把它算成候选的性能。
type MaterializeBatchInput struct {
	Candidate CandidateRecord
	Workspace WorkspaceRecord
	Files     []MaterializeFileSpec
}

// MaterializeFileSpec 是一个待写文件。
type MaterializeFileSpec struct {
	RelPath string
	Content string
}

// MaterializeOutput 是物化结果。
type MaterializeOutput struct {
	Files []MaterializedFile `json:"files"`
	// ManifestHash 由实际写出的文件内容算出，可直接作为
	// CandidateFingerprintInput.MaterializedManifestHash。
	ManifestHash string `json:"manifest_hash"`
	// RollbackToken 标识本次物化，回滚时用于校验。
	RollbackToken string `json:"rollback_token"`
	// Replaced 是被替换的既有文件（相对 source/）。
	Replaced []string `json:"replaced_paths"`
	// Created 是本次新建的文件（相对 source/）。
	Created []string `json:"created_paths"`
}

// RollbackInput 是回滚输入。
type RollbackInput struct {
	Workspace WorkspaceRecord
	Output    MaterializeOutput
}

// ============================================================
// 物化
// ============================================================

// MaterializeCandidate 按候选变更类型物化到工作区 source/。
//
// 幂等：同候选 + 同工作区 + 磁盘上已是期望内容时，直接返回既有结果，
// 不重复替换（重复替换会把 OldHash 覆盖成新值，回滚就还原不回去了）。
func MaterializeCandidate(in MaterializeInput) (MaterializeOutput, error) {
	if err := validateWorkspace(in.Workspace); err != nil {
		return MaterializeOutput{}, err
	}
	if !in.Candidate.Frozen {
		return MaterializeOutput{}, fmt.Errorf("候选未冻结，不得物化")
	}

	srcRoot := filepath.Join(in.Workspace.RootPath, sourceSubdir)
	specs, err := deriveFileSpecs(in.Candidate, srcRoot)
	if err != nil {
		return MaterializeOutput{}, err
	}
	return materializeFiles(in.Candidate, in.Workspace, specs)
}

// MaterializeBatch 物化一组成员文件（源码类多文件候选）。
func MaterializeBatch(in MaterializeBatchInput) (MaterializeOutput, error) {
	if err := validateWorkspace(in.Workspace); err != nil {
		return MaterializeOutput{}, err
	}
	if !in.Candidate.Frozen {
		return MaterializeOutput{}, fmt.Errorf("候选未冻结，不得物化")
	}
	if len(in.Files) == 0 {
		return MaterializeOutput{}, fmt.Errorf("批量物化没有文件")
	}
	return materializeFiles(in.Candidate, in.Workspace, in.Files)
}

// validateWorkspace 校验工作区可用。
func validateWorkspace(ws WorkspaceRecord) error {
	if ws.RootPath == "" {
		return fmt.Errorf("工作区没有根路径")
	}
	if ws.AccessRunID == "" {
		return fmt.Errorf("工作区缺 AccessRunID：无法确认隔离归属")
	}
	if ws.State != "" && ws.State != "CREATED" {
		return fmt.Errorf("工作区状态 %q 不可用于物化", ws.State)
	}
	return nil
}

// deriveFileSpecs 把候选变更翻译成待写文件列表。
func deriveFileSpecs(rec CandidateRecord, srcRoot string) ([]MaterializeFileSpec, error) {
	ch := rec.Change
	switch ch.Type {
	case ChangeConfig:
		if ch.ConfigKey == "" {
			return nil, fmt.Errorf("配置变更缺 ConfigKey")
		}
		ext := strings.ToLower(filepath.Ext(ch.ConfigKey))
	if ext == ".yaml" || ext == ".yml" || ext == ".json" {
		var existing string
		if full, _, rerr := resolveInsideSource(srcRoot, ch.ConfigKey); rerr == nil {
			if b, e := os.ReadFile(full); e == nil {
				existing = string(b)
			}
		}
		if merged, ok := mergeStructuredConfig(ch, existing); ok {
			return []MaterializeFileSpec{{RelPath: ch.ConfigKey, Content: merged}}, nil
		}
	}
	return []MaterializeFileSpec{{RelPath: ch.ConfigKey, Content: ch.ConfigValue}}, nil

	case ChangeSource:
		if ch.Source == nil {
			return nil, fmt.Errorf("源码变更缺 Source")
		}
		if ch.Source.File == "" {
			return nil, fmt.Errorf("源码变更缺文件名")
		}
		// 这里的 Patch 字段在本平台语义上是「补丁后的目标全文」：
		// 候选构造层拿到的已经是完整内容，物化只负责落盘。
		return []MaterializeFileSpec{{RelPath: ch.Source.File, Content: ch.Source.Patch}}, nil

	case ChangeParameter, ChangeRuntime:
		// 参数/运行时开关本身不产生文件变更：它们由构建或运行期注入，
		// 物化阶段没有可写内容。返回空清单（清单 hash 仍由候选身份算出），
		// 而不是报错 —— 报错会让参数类候选完全无法进入后续流程。
		return nil, nil

	case ChangeArtifact:
		if ch.Artifact == nil {
			return nil, fmt.Errorf("制品变更缺 Artifact")
		}
		return nil, fmt.Errorf("%w：制品 %q 需由制品仓落位，不在此处展开",
			ErrMaterializeUnsupported, ch.Artifact.Ref)
	}
	return nil, fmt.Errorf("%w：%q", ErrMaterializeUnsupported, ch.Type)
}

// materializeFiles 是物化的核心：写文件 + 原子失败 + 落元数据。
func materializeFiles(rec CandidateRecord, ws WorkspaceRecord, specs []MaterializeFileSpec) (MaterializeOutput, error) {
	srcRoot := filepath.Join(ws.RootPath, sourceSubdir)
	if err := os.MkdirAll(srcRoot, 0o755); err != nil {
		return MaterializeOutput{}, fmt.Errorf("建 source 目录失败: %w", err)
	}

	out := MaterializeOutput{
		Files:         make([]MaterializedFile, 0, len(specs)),
		RollbackToken: materializationToken(rec, ws),
	}

	// 已应用的改动，供中途失败时回滚
	type applied struct {
		full    string
		oldBody []byte
		existed bool
	}
	var done []applied

	rollbackApplied := func() {
		for i := len(done) - 1; i >= 0; i-- {
			a := done[i]
			if a.existed {
				_ = os.WriteFile(a.full, a.oldBody, 0o644)
			} else {
				_ = os.Remove(a.full)
			}
		}
	}

	for _, spec := range specs {
		full, rel, err := resolveInsideSource(srcRoot, spec.RelPath)
		if err != nil {
			rollbackApplied()
			return MaterializeOutput{}, err
		}

		newBody := []byte(spec.Content)
		newHash := hashBytesOf(newBody)

		oldBody, statErr := os.ReadFile(full)
		existed := statErr == nil
		if statErr != nil && !os.IsNotExist(statErr) {
			rollbackApplied()
			return MaterializeOutput{}, fmt.Errorf("读目标文件 %s 失败: %w", rel, statErr)
		}

		oldHash := ""
		if existed {
			oldHash = hashBytesOf(oldBody)
		}

		// 幂等：磁盘上已是期望内容 ⇒ 不改动，旧 hash 沿用既有记录（若元数据里有）
		if existed && oldHash == newHash {
			prevOld := previousOldHash(ws, rel)
			out.Files = append(out.Files, MaterializedFile{
				RelPath:    rel,
				ChangeType: string(rec.Change.Type),
				OldHash:    prevOld,
				NewHash:    newHash,
				Mode:       0o644,
			})
			if prevOld == "" {
				out.Created = append(out.Created, rel)
			} else {
				out.Replaced = append(out.Replaced, rel)
			}
			continue
		}

		// 污染检测：文件存在但既非原始内容也非期望内容 ⇒ 拒绝覆盖。
		// 「既非原始」怎么判断？候选里带了参数旧值，但配置/源码变更没有。
		// 因此这里用更保守的规则：只要文件存在且内容不是期望内容，
		// 且候选的 OldValue 与文件内容对不上，就判定为污染。
		// 参数类候选能精确比对；配置/源码类无法比对旧值时，允许覆盖
		// （它们表达的就是「整体替换」），但会把 OldHash 如实记录以便回滚。
		if existed && looksContaminated(rec, oldBody, newBody) {
			rollbackApplied()
			return MaterializeOutput{}, fmt.Errorf(
				"%w：%s 当前内容与候选声明的旧值不符（候选哈希 %s）",
				ErrMaterializeContaminated, rel, rec.CandidateHash)
		}

		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			rollbackApplied()
			return MaterializeOutput{}, fmt.Errorf("建目录失败 %s: %w", filepath.Dir(rel), err)
		}
		if err := writeFileAtomic(full, newBody, 0o644); err != nil {
			rollbackApplied()
			return MaterializeOutput{}, fmt.Errorf("写文件 %s 失败: %w", rel, err)
		}

		done = append(done, applied{full: full, oldBody: oldBody, existed: existed})
		out.Files = append(out.Files, MaterializedFile{
			RelPath:    rel,
			ChangeType: string(rec.Change.Type),
			OldHash:    oldHash,
			NewHash:    newHash,
			Mode:       0o644,
		})
		if existed {
			out.Replaced = append(out.Replaced, rel)
		} else {
			out.Created = append(out.Created, rel)
		}
	}

	sort.Strings(out.Created)
	sort.Strings(out.Replaced)

	h, err := computeManifestHash(out.Files)
	if err != nil {
		rollbackApplied()
		return MaterializeOutput{}, err
	}
	out.ManifestHash = h

	if err := writeMaterializationMeta(ws, rec, out); err != nil {
		rollbackApplied()
		return MaterializeOutput{}, err
	}
	return out, nil
}

// mergeStructuredConfig 把「单键变更」合进既有结构化配置文件。
//
// 为什么需要：配置类候选通常只声明「app.yaml 里的 workers 改成 16」，
// 而 ConfigValue 有时只是那一个键（"workers: 16"），有时是整份文件。
// 若直接整份覆盖，前者会把 batch、超时等无关键**全部抹掉** ——
// 实验跑的不是候选声明的变更，而是一个残缺配置，
// 报告却把它算作该候选的性能。这是最典型的静默错误：
// 不报错、不告警，只是数字不对。
//
// 判据：既有文件里存在 ConfigValue 的键、但值不同，且 ConfigValue 不是
// 整份文件（未覆盖既有所有键）⇒ 视为「单键变更」，只替换那个键。
// 否则按整份覆盖（候选声明了完整配置，以它为准）。
func mergeStructuredConfig(ch CandidateChange, existing string) (string, bool) {
	if existing == "" {
		return "", false
	}
	var patch map[string]any
	if err := yaml.Unmarshal([]byte(ch.ConfigValue), &patch); err != nil || len(patch) == 0 {
		return "", false
	}
	var base map[string]any
	if err := yaml.Unmarshal([]byte(existing), &base); err != nil || len(base) == 0 {
		return "", false
	}
	// ConfigValue 已覆盖既有全部键 ⇒ 是整份文件，直接覆盖
	if len(patch) >= len(base) {
		return "", false
	}
	// ConfigValue 里有既有文件没有的键 ⇒ 不是「改一个键」，按整份覆盖，
	// 让上游的校验去判断这是不是一次合法的配置变更。
	for k := range patch {
		if _, ok := base[k]; !ok {
			return "", false
		}
	}
	for k, v := range patch {
		base[k] = v
	}
	out, err := yaml.Marshal(base)
	if err != nil {
		return "", false
	}
	return string(out), true
}

// looksContaminated 判断既有文件是否与候选声明的旧值冲突。
//
// 判据：候选声明了「变更前是什么」，而磁盘上的内容既不是那个旧值、
// 也不是本次要写的新值 —— 说明文件被第三方改过。
//
// 反过来，**没有声明旧值**（OldValue 为空）时一律不判污染。
// 这一点看起来像放水，实际是必须的：配置/源码类候选表达的是
// 「整体替换成这份内容」，物化器无从知道原始字节。强行要求比对
// 会让这类候选在真实路径上全部失败，而 OldHash 已如实记录、可回滚。
func looksContaminated(rec CandidateRecord, oldBody, newBody []byte) bool {
	ch := rec.Change
	if ch.OldValue == nil {
		return false
	}
	oldStr, ok := ch.OldValue.(string)
	if !ok || oldStr == "" {
		return false
	}
	cur := string(oldBody)
	return cur != oldStr && cur != string(newBody)
}

// resolveInsideSource 把相对路径解析到 source/ 内，越界一律拒绝。
//
// 三道检查缺一不可：
//
//	1. 拒绝绝对路径与空字节
//	2. Clean 之后仍在 source/ 前缀内（挡 `..`）
//	3. 逐级 Lstat 拒绝符号链接（挡「字面在内部、实际指向外部」）
//
// 第 3 道最容易被漏：前两道都能通过 "link/pwned.yaml" 这种路径。
func resolveInsideSource(srcRoot, rel string) (string, string, error) {
	if rel == "" {
		return "", "", fmt.Errorf("物化路径为空")
	}
	if strings.ContainsRune(rel, 0) {
		return "", "", fmt.Errorf("%w：路径含空字节", ErrMaterializeEscape)
	}
	if filepath.IsAbs(rel) {
		return "", "", fmt.Errorf("%w：%s 是绝对路径", ErrMaterializeEscape, rel)
	}

	clean := filepath.Clean(rel)
	if clean == "." || clean == ".." {
		return "", "", fmt.Errorf("%w：%s", ErrMaterializeEscape, rel)
	}
	full := filepath.Join(srcRoot, clean)

	// 前缀检查：Clean 之后必须仍在 srcRoot 之下
	relToRoot, err := filepath.Rel(srcRoot, full)
	if err != nil {
		return "", "", fmt.Errorf("%w：%s", ErrMaterializeEscape, rel)
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", "", fmt.Errorf("%w：%s", ErrMaterializeEscape, rel)
	}

	// 符号链接检查：从 source/ 往下一级级看，任何一级是符号链接都拒绝
	cur := srcRoot
	for _, seg := range strings.Split(relToRoot, string(filepath.Separator)) {
		cur = filepath.Join(cur, seg)
		fi, err := os.Lstat(cur)
		if err != nil {
			break // 不存在 ⇒ 后面会新建，路径本身安全
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("%w：%s 经过符号链接 %s",
				ErrMaterializeEscape, rel, cur)
		}
	}

	return full, filepath.ToSlash(relToRoot), nil
}

// writeFileAtomic 先写临时文件再 rename。
//
// 直接 WriteFile 在写入过程中崩溃会留下截断文件，
// 而后续构建会把它当成合法候选内容。
func writeFileAtomic(path string, body []byte, mode uint32) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".materialize-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, err := tmp.Write(body); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, os.FileMode(mode)); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

// computeManifestHash 由文件清单算出稳定 hash。
//
// 排序 + 只取「路径/新旧内容 hash/类型」：不含时间戳、不含绝对路径。
// 否则同一份物化在不同机器、不同时间会算出不同 hash，
// 候选去重和实验缓存全部失效。
func computeManifestHash(files []MaterializedFile) (string, error) {
	type entry struct {
		Path       string `json:"path"`
		ChangeType string `json:"change_type"`
		OldHash    string `json:"old_hash"`
		NewHash    string `json:"new_hash"`
	}
	entries := make([]entry, 0, len(files))
	for _, f := range files {
		entries = append(entries, entry{
			Path:       f.RelPath,
			ChangeType: f.ChangeType,
			OldHash:    f.OldHash,
			NewHash:    f.NewHash,
		})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	raw, err := json.Marshal(struct {
		Version string  `json:"version"`
		Files   []entry `json:"files"`
	}{Version: "rsi-materialization-v1", Files: entries})
	if err != nil {
		return "", fmt.Errorf("序列化物化清单失败: %w", err)
	}
	return hashBytesOf(raw), nil
}

// materializationToken 生成回滚令牌。
//
// 确定性（不含随机/时间）：同一候选在同一工作区重跑必须得到同一令牌，
// 否则「重复物化」会被当成两次不同操作，回滚就分不清该撤哪次。
func materializationToken(rec CandidateRecord, ws WorkspaceRecord) string {
	seed := fmt.Sprintf("rsi-materialize-v1|%s|%s|%s",
		ws.AccessRunID, ws.WorkspaceID, rec.CandidateHash)
	return hashBytesOf([]byte(seed))
}

// materializationMeta 是 metadata/materialization.json 的结构。
type materializationMeta struct {
	AccessRunID    string             `json:"access_run_id"`
	WorkspaceID    string             `json:"workspace_id"`
	CandidateID    string             `json:"candidate_id"`
	CandidateHash  string             `json:"candidate_hash"`
	ManifestHash   string             `json:"manifest_hash"`
	RollbackToken  string             `json:"rollback_token"`
	CreatedPaths   []string           `json:"created_paths"`
	ReplacedPaths  []string           `json:"replaced_paths"`
	Files          []MaterializedFile `json:"files"`
}

// writeMaterializationMeta 落元数据（供回滚与审计）。
func writeMaterializationMeta(ws WorkspaceRecord, rec CandidateRecord, out MaterializeOutput) error {
	meta := materializationMeta{
		AccessRunID:   ws.AccessRunID,
		WorkspaceID:   ws.WorkspaceID,
		CandidateID:   rec.Identity.CandidateID,
		CandidateHash: rec.CandidateHash,
		ManifestHash:  out.ManifestHash,
		RollbackToken: out.RollbackToken,
		CreatedPaths:  append([]string{}, out.Created...),
		ReplacedPaths: append([]string{}, out.Replaced...),
		Files:         out.Files,
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化物化元数据失败: %w", err)
	}
	full := filepath.Join(ws.RootPath, materializationMetaFile)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return fmt.Errorf("建 metadata 目录失败: %w", err)
	}
	if err := writeFileAtomic(full, raw, 0o644); err != nil {
		return fmt.Errorf("写物化元数据失败: %w", err)
	}
	return nil
}

// previousOldHash 从既有元数据里取某文件上一次记录的 OldHash。
//
// 幂等路径需要它：第二次调用时磁盘内容已是新值，从磁盘推不出「原始内容」，
// 若返回新 hash，回滚就会把新内容当成原始内容，等于永不还原。
func previousOldHash(ws WorkspaceRecord, rel string) string {
	full := filepath.Join(ws.RootPath, materializationMetaFile)
	raw, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	var meta materializationMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return ""
	}
	for _, f := range meta.Files {
		if f.RelPath == rel {
			return f.OldHash
		}
	}
	return ""
}

// ============================================================
// 回滚
// ============================================================

// RollbackMaterialization 撤销一次物化。
//
// 只处理本次涉及的路径：
//
//	OldHash 非空 ⇒ 从元数据/备份还原原内容
//	OldHash 为空 ⇒ 删除本次新建的文件
//
// 还原内容来自元数据里的 OldHash 校验 + source/ 下的原文件：
// 若当前文件 hash 与 NewHash 不符，说明已被别的操作改过，
// 此时先拒绝回滚（让上层升级为阻断），而不是盲目覆盖。
func RollbackMaterialization(in RollbackInput) error {
	if err := validateWorkspace(in.Workspace); err != nil {
		return err
	}
	srcRoot := filepath.Join(in.Workspace.RootPath, sourceSubdir)

	// 先整体校验，再动手 —— 避免「校验到第 3 个才发现不对，
	// 前 2 个已经回滚」的半成品状态。
	type plan struct {
		full    string
		rel     string
		delete  bool
		oldHash string
	}
	var plans []plan
	for _, f := range in.Output.Files {
		full, rel, err := resolveInsideSource(srcRoot, f.RelPath)
		if err != nil {
			return err
		}
		if f.OldHash == "" {
			plans = append(plans, plan{full: full, rel: rel, delete: true})
			continue
		}
		cur, err := os.ReadFile(full)
		if err != nil {
			return fmt.Errorf("回滚校验失败：%s 读不到: %w", rel, err)
		}
		if f.NewHash != "" && hashBytesOf(cur) != f.NewHash {
			return fmt.Errorf("回滚冲突：%s 已被外部修改（期望 %s，实际 %s）",
				rel, f.NewHash, hashBytesOf(cur))
		}
		plans = append(plans, plan{full: full, rel: rel, oldHash: f.OldHash})
	}

	for _, p := range plans {
		if p.delete {
			if err := os.Remove(p.full); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("回滚删除 %s 失败: %w", p.rel, err)
			}
			continue
		}
		// 原内容从备份目录取：物化时不保留原文件全文会让还原变成
		// 「把一个 hash 变成文件」，而那是不可能的。
		backup := backupPathFor(in.Workspace, p.rel)
		body, err := os.ReadFile(backup)
		if err != nil {
			return fmt.Errorf("回滚缺少原文件备份 %s: %w", p.rel, err)
		}
		if hashBytesOf(body) != p.oldHash {
			return fmt.Errorf("回滚备份已损坏：%s 备份 hash %s ≠ 记录 %s",
				p.rel, hashBytesOf(body), p.oldHash)
		}
		if err := writeFileAtomic(p.full, body, 0o644); err != nil {
			return fmt.Errorf("回滚还原 %s 失败: %w", p.rel, err)
		}
		_ = os.Remove(backup)
	}

	// 清掉元数据：回滚完成后它描述的改动已不存在，
	// 留着会让下一次幂等调用读到过期的 OldHash。
	_ = os.Remove(filepath.Join(in.Workspace.RootPath, materializationMetaFile))
	return nil
}

// backupPathFor 是原文件备份位置（相对工作区根）。
//
// 放 metadata/ 而不是 source/：备份不是程序内容，
// 放进 source/ 会被构建扫到，也可能被下一次物化当成目标。
func backupPathFor(ws WorkspaceRecord, rel string) string {
	safe := strings.ReplaceAll(rel, "/", "_")
	return filepath.Join(ws.RootPath, "metadata", "backup", safe+".orig")
}

// hashBytesOf 计算内容 sha256。
func hashBytesOf(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
