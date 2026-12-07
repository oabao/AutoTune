package corehygiene

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// BaselinePath 是基线的唯一位置（相对仓库根）。
//
// 消费点：LoadBaseline 的读取路径；writeBaseline 的写入路径；面板「基线路径」。
const BaselinePath = "docs/governance/core-hygiene-baseline.json"

// baselineSchemaVersion 是基线格式版本。改格式必须 +1，并让旧基线报 ErrBaselineInvalid
// （不猜兼容：猜错的代价是判定静默失效）。
//
// 消费点：LoadBaseline 的 schema 校验；面板「基线 schema 版本」。
const baselineSchemaVersion = 1

// baselineTextLimit 是基线里 Text 的最大字符数（rune 计）。
//
// 消费点：Violation.forBaseline。截断只为控制基线体积，Text 仍足以让人 review 命中内容。
const baselineTextLimit = 200

// Baseline 是基线文件的内存形态（与 JSON 字段一一对应）。
//
// 字段表（每个字段都必须写消费点 —— AGENTS.md「不许无消费者字段」）：
//
//	SchemaVersion   → 消费点：LoadBaseline 校验 ≠1 即报错，不猜兼容
//	CoreDirDigest   → 消费点：Check 的口径漂移判定（≠当前 CoreDirDigest ⇒ ERROR）
//	GeneratedAt     → 消费点：面板基线卡片「基线生成时间」（不参与判定）
//	FilesScanned    → 消费点：Check 的 <=0 ⇒ ErrNoCoreFiles；面板「基线扫描文件数」
//	Violations      → 消费点：toMultiset → diff（判定的唯一键是其中的 fingerprint）
//	DependencyEdges → 消费点：toMultiset → diff（与违规共用同一套比较器）
type Baseline struct {
	// SchemaVersion 基线格式版本。
	SchemaVersion int `json:"schema_version"`
	// CoreDirDigest 生成基线时的口径指纹。
	CoreDirDigest string `json:"core_dir_digest"`
	// GeneratedAt 基线生成时间（RFC3339，UTC）。
	GeneratedAt string `json:"generated_at"`
	// FilesScanned 生成基线时扫描到的文件数。
	FilesScanned int `json:"files_scanned"`
	// Violations 基线承认的违规身份多重集。
	Violations []Violation `json:"violations"`
	// DependencyEdges 基线承认的依赖边多重集。
	DependencyEdges []Edge `json:"dependency_edges"`
}

// LoadBaseline 读取并校验基线文件。
//
// 只做「文件存在 / JSON 合法 / schema 版本对」三项校验；口径指纹比对放在 Check 里
// （因为 digest 依赖当次扫描的 cfg）。
//
// 消费点：Check（判定主路径）；baseline_update_test.go（只减不增的写盘前置）。
func LoadBaseline(root string) (Baseline, error) {
	abs := filepath.Join(root, filepath.FromSlash(BaselinePath))
	blob, err := os.ReadFile(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Baseline{}, fmt.Errorf("%w：%s", ErrBaselineMissing, BaselinePath)
		}
		return Baseline{}, fmt.Errorf("%w：读取 %s 失败: %v", ErrBaselineInvalid, BaselinePath, err)
	}
	var b Baseline
	if err := json.Unmarshal(blob, &b); err != nil {
		return Baseline{}, fmt.Errorf("%w：%s 不是合法 JSON: %v", ErrBaselineInvalid, BaselinePath, err)
	}
	if b.SchemaVersion != baselineSchemaVersion {
		return Baseline{}, fmt.Errorf("%w：基线 schema_version=%d，本守卫只认 %d",
			ErrBaselineInvalid, b.SchemaVersion, baselineSchemaVersion)
	}
	if b.Violations == nil {
		b.Violations = []Violation{}
	}
	if b.DependencyEdges == nil {
		b.DependencyEdges = []Edge{}
	}
	return b, nil
}

// writeBaseline 把基线落盘（**只允许** baseline_update_test.go 调用）。
//
// 写盘前统一归一化：行号置 0、via_files 置空、生成时间用当前 UTC。
// 行号/via 文件进了账本 ⇒ 每次无关提交都产生无意义 diff ⇒ 逼人无脑 regenerate（等于放弃审批）。
//
// 消费点：baseline_update_test.go 的 TestRegenerateBaselineShrinkOnly。
func writeBaseline(root string, b Baseline) error {
	normalized := normalizeBaseline(b)
	blob, err := json.MarshalIndent(normalized, "", "  ")
	if err != nil {
		return fmt.Errorf("基线序列化失败: %w", err)
	}
	blob = append(blob, '\n')

	abs := filepath.Join(root, filepath.FromSlash(BaselinePath))
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return fmt.Errorf("创建基线目录失败: %w", err)
	}
	if err := os.WriteFile(abs, blob, 0o644); err != nil {
		return fmt.Errorf("写入基线失败: %w", err)
	}
	return nil
}

// normalizeBaseline 返回可落盘的副本：逐条归一化违规与边，并刷新 generated_at。
//
// 消费点：writeBaseline。
func normalizeBaseline(b Baseline) Baseline {
	out := Baseline{
		SchemaVersion:   baselineSchemaVersion,
		CoreDirDigest:   b.CoreDirDigest,
		GeneratedAt:     b.GeneratedAt,
		FilesScanned:    b.FilesScanned,
		Violations:      make([]Violation, 0, len(b.Violations)),
		DependencyEdges: make([]Edge, 0, len(b.DependencyEdges)),
	}
	if out.GeneratedAt == "" {
		out.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
	}
	for _, v := range b.Violations {
		out.Violations = append(out.Violations, v.forBaseline())
	}
	for _, e := range b.DependencyEdges {
		out.DependencyEdges = append(out.DependencyEdges, e.forBaseline())
	}
	return out
}
