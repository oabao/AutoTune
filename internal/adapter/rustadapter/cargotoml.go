package rustadapter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// 本文件实现 Cargo.toml 的解析、[profile.release] 改写与可回滚的备份/恢复。
//
// 为什么不用 TOML 库：铁律「不引入新 Go 依赖」。因此这里实现一个「表头感知」的
// 行级编辑器，只改动 [profile.release] 段内适配器管理的键，其余内容（注释、顺序、
// 其他段、行尾 CR）原样保留——这是「最小侵入改写」的关键。
//
// 回滚策略（双保险）：
//  1. 内存快照：首次改写前把原始内容存进 Adapter.tomlBackups，RollbackConfig 直接回写；
//  2. 侧车文件：同时写一份 `<Cargo.toml>.rsi-orig`，进程重启后仍可恢复原始内容。
//     侧车只创建一次（已存在则复用），因此连续多次 ApplyConfiguration 后回滚目标
//     仍是「进入调优前」的原始内容，而不是上一次改写的结果。

// cargoTomlBackupSuffix 是 Cargo.toml 的侧车备份后缀。
const cargoTomlBackupSuffix = ".rsi-orig"

// CargoManifest 是 Cargo.toml 的解析摘要（只解析适配器需要的字段）。
type CargoManifest struct {
	// Path 是 Cargo.toml 的绝对路径。
	Path string
	// Dir 是 Cargo.toml 所在目录（cargo 命令的工作目录）。
	Dir string
	// PackageName 是 [package] name（决定默认 bin 名）。
	PackageName string
	// PackageVersion 是 [package] version。
	PackageVersion string
	// Edition 是 [package] edition（2015/2018/2021/2024）。
	Edition string
	// RustVersion 是 [package] rust-version（MSRV）。
	RustVersion string
	// BinNames 是 [[bin]] 段声明的 bin 目标名（按出现顺序）。
	BinNames []string
	// HasLib 表示存在 [lib] 段（库 crate）。
	HasLib bool
	// HasBinSection 表示存在 [[bin]] 段。
	HasBinSection bool
	// IsWorkspace 表示存在 [workspace] 段（workspace 根）。
	IsWorkspace bool
}

// IsBin 判断 crate 是否可运行（有 [[bin]] 或 [package] 层默认 bin）。
func (m *CargoManifest) IsBin() bool {
	if m == nil {
		return false
	}
	return m.HasBinSection || len(m.BinNames) > 0 || m.PackageName != ""
}

// tomlBackup 是单个 Cargo.toml 的回滚快照。
type tomlBackup struct {
	// original 是首次改写前的原始内容。
	original []byte
	// originalValid 区分「原始内容为空文件」与「没有快照」两种情形。
	originalValid bool
	// backupPath 是侧车备份文件路径。
	backupPath string
}

// tomlRestoreRecord 是「本次回滚声称达到了什么状态」的期望值（N32 P0-2 核验用）。
//
// 为什么要把期望值单独记下来：回滚完成后 `tomlBackups` 就空了，
// 而核验要回答的恰恰是「文件现在的内容是不是我以为的那个」——
// 没有期望值，核验只能核「文件存在」，那等于没核。
//
// 记录在**写入之前**（而不是成功之后）：写入失败时同样需要这条期望值，
// 否则「回滚写失败」会变成「核验无话可说 ⇒ 通过」，正是要堵的那个洞。
type tomlRestoreRecord struct {
	// path 是被恢复的文件绝对路径。
	path string
	// expectedHash 是恢复后应有的内容 sha256（hex）。
	expectedHash string
	// backupPath 是侧车备份路径（核验时检查不得残留）。
	backupPath string
}

// contentHash 返回内容的 sha256 十六进制摘要。
//
// 用摘要而不是保存整份原始内容：核验只需要「是不是同一份」，
// 而 Cargo.toml 在多候选长跑里会被反复记录，保存全文是纯浪费。
func contentHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// readCargoManifest 在 dir 下定位并解析 Cargo.toml。
func readCargoManifest(dir string) (*CargoManifest, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("需要 work_dir（项目目录）")
	}
	path := findCargoToml(dir)
	if path == "" {
		return nil, fmt.Errorf("未找到 Cargo.toml（%s），不是 Rust/cargo 项目", dir)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return parseCargoToml(path, string(b)), nil
}

// findCargoToml 定位 Cargo.toml：优先 dir 根目录，其次深度受限扫描（跳过 target 等产物目录）。
func findCargoToml(dir string) string {
	if strings.TrimSpace(dir) == "" {
		return ""
	}
	direct := filepath.Join(dir, "Cargo.toml")
	if info, err := os.Stat(direct); err == nil && !info.IsDir() {
		return direct
	}
	files := collectFiles(dir, isCargoTomlFile)
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// isCargoTomlFile 判断是否 Cargo.toml（大小写不敏感，兼容 Windows）。
func isCargoTomlFile(path string) bool {
	return strings.EqualFold(filepath.Base(path), "Cargo.toml")
}

// parseCargoToml 解析 Cargo.toml 文本（表头感知的行级解析）。
func parseCargoToml(path, content string) *CargoManifest {
	m := &CargoManifest{Path: path, Dir: filepath.Dir(path)}
	section := ""
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if isTableHeader(line) {
			header := normalizeHeader(line)
			section = header
			switch header {
			case "bin":
				m.HasBinSection = true
			case "lib":
				m.HasLib = true
			case "workspace":
				m.IsWorkspace = true
			}
			continue
		}
		key, value, ok := splitTomlAssignment(line)
		if !ok {
			continue
		}
		switch section {
		case "package":
			switch key {
			case "name":
				if m.PackageName == "" {
					m.PackageName = value
				}
			case "version":
				m.PackageVersion = value
			case "edition":
				m.Edition = value
			case "rust-version":
				m.RustVersion = value
			}
		case "bin":
			if key == "name" && value != "" {
				m.BinNames = append(m.BinNames, value)
			}
		}
	}
	return m
}

// isTableHeader 判断是否为 TOML 表头行（`[x]` / `[[x]]`）。
//
// 值行不会「以 [ 开头且以 ] 结尾且不含 =」，例如数组值写作 `members = [`，
// 续行的 `]` 单独成行且不以 `[` 开头，因此不会被误判为表头。
func isTableHeader(line string) bool {
	t := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	return strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]") && !strings.Contains(t, "=")
}

// normalizeHeader 去掉表头两侧的方括号（`[[bin]]` → `bin`）。
func normalizeHeader(line string) string {
	return strings.Trim(strings.TrimSpace(line), "[]  \t\r")
}

// splitTomlAssignment 拆分 `key = value` 行，返回去引号的标量值。
func splitTomlAssignment(line string) (key, value string, ok bool) {
	idx := strings.Index(line, "=")
	if idx <= 0 {
		return "", "", false
	}
	key = strings.TrimSpace(line[:idx])
	if !isTomlKey(key) {
		return "", "", false
	}
	return key, tomlScalar(strings.TrimSpace(line[idx+1:])), true
}

// isTomlKey 判断是否裸键（字母/数字/下划线/短横线；引号键不参与适配器改写）。
func isTomlKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
		default:
			return false
		}
	}
	return true
}

// tomlScalar 从右值里取标量文本（去引号、去行尾注释）。
func tomlScalar(raw string) string {
	if strings.HasPrefix(raw, `"`) {
		if end := strings.Index(raw[1:], `"`); end >= 0 {
			return raw[1 : 1+end]
		}
		return strings.Trim(raw, `"`)
	}
	if i := strings.Index(raw, "#"); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw)
}

// binaryNameOf 推导可执行文件名：配置 bin_name > Cargo.toml 的首个 [[bin]] > [package] name。
func binaryNameOf(cfg map[string]interface{}, m *CargoManifest) string {
	if m == nil {
		return ""
	}
	if name := configString(cfg, ParamBinName, ""); name != "" {
		return name
	}
	if len(m.BinNames) > 0 {
		return m.BinNames[0]
	}
	return m.PackageName
}

// locateBinary 在 <dir>/target/release 下定位可执行文件（找不到返回空串）。
func locateBinary(dir, name string) string {
	if strings.TrimSpace(dir) == "" || strings.TrimSpace(name) == "" {
		return ""
	}
	for _, candidate := range []string{
		filepath.Join(dir, "target", "release", name),
		filepath.Join(dir, "target", "release", name+".exe"),
	} {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}

// applyCargoProfile 把 profile 键值写进 Cargo.toml 的 [profile.release] 段（纯函数，便于单测）。
//
// 行为：
//   - 已有 [profile.release]：原地替换同名键（保留行尾 CR），缺失键追加到段末；
//   - 没有该段：在文件末尾新建 `[profile.release]` 段；
//   - profile 为空：原样返回（幂等且无副作用）。
func applyCargoProfile(content string, profile map[string]string) (string, error) {
	if len(profile) == 0 {
		return content, nil
	}
	keys := profileKeys(profile)
	lines := strings.Split(content, "\n")

	start := -1
	for i, line := range lines {
		if isTableHeader(line) && normalizeHeader(line) == "profile.release" {
			start = i
			break
		}
	}
	if start < 0 {
		trimmed := strings.TrimRight(content, "\n")
		var b strings.Builder
		b.WriteString(trimmed)
		if trimmed != "" {
			b.WriteString("\n")
		}
		b.WriteString("\n[profile.release]\n")
		for _, k := range keys {
			b.WriteString(k + " = " + profile[k] + "\n")
		}
		return b.String(), nil
	}

	// 段范围：[start+1, end)，end 是下一个表头或文件末尾。
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if isTableHeader(lines[i]) {
			end = i
			break
		}
	}

	remaining := make(map[string]string, len(profile))
	for k, v := range profile {
		remaining[k] = v
	}
	for i := start + 1; i < end; i++ {
		key, ok := tomlKeyOfLine(lines[i])
		if !ok {
			continue
		}
		value, exists := remaining[key]
		if !exists {
			continue
		}
		cr := ""
		if strings.HasSuffix(lines[i], "\r") {
			cr = "\r"
		}
		lines[i] = key + " = " + value + cr
		delete(remaining, key)
	}
	if len(remaining) == 0 {
		return strings.Join(lines, "\n"), nil
	}

	// 插入点：段末，但跳过段尾部空行（保持「键紧贴段内容」的可读性）。
	insertAt := end
	for insertAt > start+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
		insertAt--
	}
	inserts := make([]string, 0, len(remaining))
	for _, k := range keys {
		if v, ok := remaining[k]; ok {
			inserts = append(inserts, k+" = "+v)
		}
	}
	merged := make([]string, 0, len(lines)+len(inserts))
	merged = append(merged, lines[:insertAt]...)
	merged = append(merged, inserts...)
	merged = append(merged, lines[insertAt:]...)
	return strings.Join(merged, "\n"), nil
}

// tomlKeyOfLine 返回赋值行的键（非赋值行/表头/注释返回 ok=false）。
func tomlKeyOfLine(line string) (string, bool) {
	t := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	if t == "" || strings.HasPrefix(t, "#") || strings.HasPrefix(t, "[") {
		return "", false
	}
	idx := strings.Index(t, "=")
	if idx <= 0 {
		return "", false
	}
	key := strings.TrimSpace(t[:idx])
	if !isTomlKey(key) {
		return "", false
	}
	return key, true
}

// ensureCargoTomlBackup 记录 path 的原始内容（幂等：已有快照则复用）。
//
// 侧车文件优先：若 `<path>.rsi-orig` 已存在（例如上一次进程留下的），
// 说明它比 current 更早、更原始，必须沿用它，否则回滚会回到「半改写」状态。
func (a *Adapter) ensureCargoTomlBackup(path string, current []byte) error {
	a.tomlMu.Lock()
	defer a.tomlMu.Unlock()
	if a.tomlBackups == nil {
		a.tomlBackups = make(map[string]*tomlBackup, 1)
	}
	if _, ok := a.tomlBackups[path]; ok {
		return nil
	}
	backupPath := path + cargoTomlBackupSuffix
	backup := &tomlBackup{original: current, originalValid: true, backupPath: backupPath}
	if existing, err := os.ReadFile(backupPath); err == nil {
		backup.original = existing
	} else if err := os.WriteFile(backupPath, current, 0o644); err != nil {
		return fmt.Errorf("写入 Cargo.toml 备份 %s 失败: %w", backupPath, err)
	}
	a.tomlBackups[path] = backup
	return nil
}

// applyCargoProfileToFile 把 profile 应用到 path 指向的 Cargo.toml（先备份，再写回）。
//
// 幂等：重复应用同一份 profile 时文件内容不变（第二次不会重复备份）。
func (a *Adapter) applyCargoProfileToFile(path string, profile map[string]string) error {
	if len(profile) == 0 {
		return nil
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	patched, err := applyCargoProfile(string(original), profile)
	if err != nil {
		return err
	}
	// 即使内容一致也要记录快照：保证「已应用 → 回滚」始终可用。
	if err := a.ensureCargoTomlBackup(path, original); err != nil {
		return err
	}
	if patched == string(original) {
		return nil
	}
	if err := os.WriteFile(path, []byte(patched), 0o644); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	return nil
}

// rollbackCargoToml 把所有被改写的 Cargo.toml 恢复到原始内容并清理侧车备份。
//
// 幂等：没有快照时返回空列表且无副作用。
//
// N32 P0-2 改了两处（都是为了「核验」能成立，不是为了改语义）：
//
//  1. **快照按「恢复成功」逐条删除，而不是开头整批清空。**
//     原实现先 `a.tomlBackups = nil` 再逐个写；中途某个文件写失败时，
//     剩下的快照就永久丢了 —— 既没法重试，核验也看不到「还有没恢复的」。
//     「先把证据清掉再动手」正是「报成功但其实没恢复」这类 bug 的温床。
//  2. 每次恢复都登记期望值（path + 内容 sha256 + 侧车路径），供
//     VerifyRolledBack 事后按事实比对。登记在写入**之前**：
//     写失败时这条期望值恰恰是最需要的证据。
func (a *Adapter) rollbackCargoToml() ([]string, error) {
	a.tomlMu.Lock()
	paths := make([]string, 0, len(a.tomlBackups))
	for path := range a.tomlBackups {
		paths = append(paths, path)
	}
	a.tomlMu.Unlock()

	sort.Strings(paths) // 保证错误信息与结果确定性
	restored := make([]string, 0, len(paths))
	for _, path := range paths {
		a.tomlMu.Lock()
		backup := a.tomlBackups[path]
		a.tomlMu.Unlock()
		if backup == nil {
			// 并发回滚已处理掉这一条（幂等：不重复写文件、不重复登记）。
			continue
		}
		data := backup.original
		if !backup.originalValid {
			if raw, err := os.ReadFile(backup.backupPath); err == nil {
				data = raw
			}
		}
		a.recordRestoreExpectation(path, data, backup.backupPath)
		if len(data) > 0 || backup.originalValid {
			if err := os.WriteFile(path, data, 0o644); err != nil {
				// 快照**保留**：本次没恢复成功，重试与核验都还要用它。
				return restored, fmt.Errorf("恢复 %s 失败: %w", path, err)
			}
		}
		_ = os.Remove(backup.backupPath)
		a.forgetTomlBackup(path)
		restored = append(restored, path)
	}
	return restored, nil
}

// recordRestoreExpectation 登记「这个文件回滚后应该长什么样」。
//
// 同一路径覆盖而非追加：一次回滚回合里同一文件只会有一个最终期望值，
// 追加会让核验在旧期望值上报假失败。
func (a *Adapter) recordRestoreExpectation(path string, data []byte, backupPath string) {
	a.tomlMu.Lock()
	defer a.tomlMu.Unlock()
	if a.restoreRecords == nil {
		a.restoreRecords = make(map[string]*tomlRestoreRecord, 1)
	}
	a.restoreRecords[path] = &tomlRestoreRecord{
		path:         path,
		expectedHash: contentHash(data),
		backupPath:   backupPath,
	}
}

// forgetTomlBackup 删除一条已完成恢复的快照。
func (a *Adapter) forgetTomlBackup(path string) {
	a.tomlMu.Lock()
	defer a.tomlMu.Unlock()
	delete(a.tomlBackups, path)
}
