package jsadapter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件负责「工程发现」：从工作目录识别 Node.js / TypeScript 工程结构，
// 包括包管理器（npm/pnpm/yarn）、是否 TypeScript、入口文件、依赖数量等。
//
// 适配器面向任意 Node 工程，因此入口探测必须容错：package.json 的 main、
// scripts.start 里的 node 目标、常见目录约定（src/index.ts、dist/index.js…）依次尝试。

// project 是一个 Node.js / TypeScript 工程的探测结果。
type project struct {
	// Root 是工程根目录（绝对路径）。
	Root string
	// Name / Version 来自 package.json（缺失时为空）。
	Name    string
	Version string
	// PackageManager 是识别出的包管理器：npm / pnpm / yarn。
	PackageManager string
	// LockFile 是识别出的锁文件名（缺失时为空）。
	LockFile string
	// TypeScript 表示存在 tsconfig.json。
	TypeScript bool
	// ModuleType 是 package.json 的 "type"（module / commonjs，缺失时为空）。
	ModuleType string
	// HasNodeModules 表示依赖目录已存在（含 monorepo 上级目录）。
	HasNodeModules bool
	// Dependencies 是 dependencies + devDependencies 的条目数。
	Dependencies int
	// DependencyNames 是依赖包名（排序后，用于构建结果的可复现记录）。
	DependencyNames []string
	// Scripts 是 package.json 的 scripts 映射。
	Scripts map[string]string
	// Main 是 package.json 的 main 字段（可能指向尚未构建的产物）。
	Main string
	// Entry 是探测到的入口文件绝对路径（未探测到为空）。
	Entry string
}

// entryCandidates 是入口文件探测的目录约定，运行时优先（JS/dist 先于 TS 源码）。
//
// 顺序设计：Node 只能直接执行 JS，因此「可直接运行的产物」优先于 TypeScript 源码；
// 只有当工程存在 tsx/ts-node 时，TypeScript 源码入口才会被实际使用（见 resolveRunner）。
var entryCandidates = []string{
	"index.js", "index.mjs", "index.cjs",
	"main.js", "server.js", "app.js",
	"src/index.js", "src/main.js", "src/server.js", "src/app.js",
	"dist/index.js", "dist/main.js", "dist/server.js",
	"build/index.js", "lib/index.js",
	"index.ts", "src/index.ts", "src/main.ts", "src/server.ts", "src/app.ts", "main.ts",
}

// readPackageJSON 读取并解析 package.json；文件缺失或非法时返回 error。
func readPackageJSON(root string) (map[string]interface{}, error) {
	path := filepath.Join(root, "package.json")
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("未找到 package.json（%s）: %w", path, err)
	}
	var pkg map[string]interface{}
	if err := json.Unmarshal(b, &pkg); err != nil {
		return nil, fmt.Errorf("解析 package.json 失败（%s）: %w", path, err)
	}
	return pkg, nil
}

// detectProject 探测工作目录下的 Node.js / TypeScript 工程结构。
//
// 只要「有 package.json」或「有可识别的入口文件」就认为是一个 Node 工程；
// 两者都没有时返回错误（帮助用户明确「这不是 JS 项目」）。
func detectProject(dir string) (*project, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("work_dir 不能为空")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("解析工作目录失败: %w", err)
	}
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return nil, fmt.Errorf("工作目录不存在或不是目录: %s", root)
	}

	p := &project{Root: root, PackageManager: "npm", Scripts: map[string]string{}}
	pkg, pkgErr := readPackageJSON(root)
	if pkgErr == nil && pkg != nil {
		p.Name, _ = pkg["name"].(string)
		p.Version, _ = pkg["version"].(string)
		p.ModuleType, _ = pkg["type"].(string)
		p.Main, _ = pkg["main"].(string)
		p.Scripts = stringMap(pkg["scripts"])
		p.Dependencies, p.DependencyNames = collectDependencies(pkg)
	}
	p.PackageManager, p.LockFile = detectPackageManager(root)
	p.TypeScript = fileExists(filepath.Join(root, "tsconfig.json"))
	p.HasNodeModules = dirExists(filepath.Join(root, "node_modules"))
	if !p.HasNodeModules {
		// monorepo / workspace：依赖可能被提升到上级目录。
		parent := filepath.Dir(root)
		if parent != root && dirExists(filepath.Join(parent, "node_modules")) {
			p.HasNodeModules = true
		}
	}
	p.Entry = detectEntry(root, p)

	if pkgErr != nil && p.Entry == "" {
		return nil, fmt.Errorf("未找到 package.json 与入口文件（.js/.ts/.mjs/.cjs），不是 Node.js/TypeScript 项目: %s", root)
	}
	return p, nil
}

// detectPackageManager 按锁文件识别包管理器，返回 (包管理器, 锁文件名)。
func detectPackageManager(root string) (pm string, lockFile string) {
	candidates := []struct {
		file string
		pm   string
	}{
		{"pnpm-lock.yaml", "pnpm"},
		{"yarn.lock", "yarn"},
		{"package-lock.json", "npm"},
		{"npm-shrinkwrap.json", "npm"},
	}
	for _, c := range candidates {
		if fileExists(filepath.Join(root, c.file)) {
			return c.pm, c.file
		}
	}
	return "npm", ""
}

// detectEntry 探测入口文件：package.json main → scripts.start 的 node 目标 → 目录约定。
func detectEntry(root string, p *project) string {
	if p == nil {
		return ""
	}
	if strings.TrimSpace(p.Main) != "" {
		if cand := resolvePath(root, p.Main); fileExists(cand) {
			return cand
		}
	}
	if target := nodeScriptTarget(p.Scripts["start"]); target != "" {
		if cand := resolvePath(root, target); fileExists(cand) {
			return cand
		}
	}
	for _, rel := range entryCandidates {
		if cand := filepath.Join(root, filepath.FromSlash(rel)); fileExists(cand) {
			return cand
		}
	}
	return ""
}

var nodeScriptTokenRe = regexp.MustCompile(`^[^\s-].*\.(?:js|mjs|cjs|ts|mts|cts)$`)

// nodeScriptTarget 从 `scripts.start` 中提取 node 脚本路径，例如：
//
//	"node src/index.js --port 3000"          → src/index.js
//	"node --max-old-space-size=512 dist/a.js" → dist/a.js
func nodeScriptTarget(script string) string {
	for _, tok := range strings.Fields(strings.TrimSpace(script)) {
		tok = strings.Trim(tok, `"'`)
		if strings.HasPrefix(tok, "-") {
			continue
		}
		if nodeScriptTokenRe.MatchString(tok) {
			return tok
		}
	}
	return ""
}

// stringMap 将 JSON 对象转为 map[string]string（忽略非字符串值）。
func stringMap(v interface{}) map[string]string {
	out := map[string]string{}
	obj, ok := v.(map[string]interface{})
	if !ok {
		return out
	}
	for k, val := range obj {
		if s, ok := val.(string); ok {
			out[k] = s
		}
	}
	return out
}

// collectDependencies 统计 dependencies + devDependencies 条目并返回排序后的包名。
func collectDependencies(pkg map[string]interface{}) (int, []string) {
	seen := map[string]bool{}
	var names []string
	for _, field := range []string{"dependencies", "devDependencies"} {
		obj, ok := pkg[field].(map[string]interface{})
		if !ok {
			continue
		}
		for name := range obj {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	sort.Strings(names)
	return len(names), names
}

// nodeBin 定位 Node 可执行文件（RSI_NODE_BIN > PATH 中的 node）。
func nodeBin() string {
	if p := strings.TrimSpace(os.Getenv("RSI_NODE_BIN")); p != "" {
		return p
	}
	return "node"
}

// packageManagerOf 返回生效的包管理器（用户配置优先，其次锁文件识别）。
func packageManagerOf(ctx *adapter.Context, p *project) string {
	if pm := strings.ToLower(configString(ctx, paramPackageManager)); pm == "npm" || pm == "pnpm" || pm == "yarn" {
		// 未显式区分时以锁文件为准：用户把默认值 "npm" 写进配置并不代表工程用 npm。
		if p != nil && p.PackageManager != "" && p.PackageManager != "npm" {
			return p.PackageManager
		}
		return pm
	}
	if p != nil && p.PackageManager != "" {
		return p.PackageManager
	}
	return "npm"
}

// resolvePath 将相对路径解析为相对 root 的绝对路径（绝对路径原样返回）。
func resolvePath(root, rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// fileExists 判断路径存在且是普通文件。
func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// dirExists 判断路径存在且是目录。
func dirExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// lookPath 是 exec.LookPath 的薄封装，便于测试替换语义（保持单一入口）。
func lookPath(name string) (string, error) {
	return exec.LookPath(name)
}

// ---- 配置读取助手（统一把 map[string]interface{} 归一化为强类型值） ----

// configValue 读取原始配置值。
func configValue(ctx *adapter.Context, key string) (interface{}, bool) {
	if ctx == nil || ctx.Configuration == nil {
		return nil, false
	}
	v, ok := ctx.Configuration[key]
	return v, ok
}

// configString 读取字符串配置项（非字符串按 fmt.Sprint 归一化）。
func configString(ctx *adapter.Context, key string) string {
	v, ok := configValue(ctx, key)
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// configInt 读取整数配置项（兼容 int/int64/float64/json.Number/字符串）。
func configInt(ctx *adapter.Context, key string) (int, bool) {
	v, ok := configValue(ctx, key)
	if !ok || v == nil {
		return 0, false
	}
	return toInt(v)
}

// configBool 读取布尔配置项（兼容 bool / 数字 / "true"/"false" 字符串）。
func configBool(ctx *adapter.Context, key string) (bool, bool) {
	v, ok := configValue(ctx, key)
	if !ok || v == nil {
		return false, false
	}
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		switch strings.ToLower(strings.TrimSpace(b)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	}
	if n, ok := toInt(v); ok {
		return n != 0, true
	}
	return false, false
}

// toInt 将任意配置值转为 int。
func toInt(v interface{}) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case uint:
		return int(n), true
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		return int(n), true
	case float32:
		return int(n), true
	case float64:
		return int(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil {
			return 0, false
		}
		return int(f), true
	case string:
		s := strings.TrimSpace(n)
		if s == "" {
			return 0, false
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
		return int(f), true
	}
	return 0, false
}

// formatNumber 把配置值格式化为命令行安全的十进制字符串。
//
// 关键点：JSON 解出的数字是 float64，fmt.Sprint(1000000.0) 会产出 "1e+06"，
// 目标程序的参数解析器可能因此失败，所以整数必须显式转成整型字符串。
func formatNumber(v interface{}) string {
	switch n := v.(type) {
	case float64:
		if n == math.Trunc(n) && math.Abs(n) < 1e15 {
			return strconv.FormatInt(int64(n), 10)
		}
		return strconv.FormatFloat(n, 'f', -1, 64)
	case float32:
		return formatNumber(float64(n))
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(n)
	case json.Number:
		return n.String()
	case string:
		return strings.TrimSpace(n)
	case bool:
		if n {
			return "true"
		}
		return "false"
	}
	return fmt.Sprint(v)
}

// validEnvKey 判断环境变量名是否合法（POSIX 标识符规则）。
func validEnvKey(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r == '_':
		case r >= '0' && r <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// shellQuote 用 POSIX 单引号安全引用一个参数（命令通过 `sh -c` 执行）。
func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9':
		case r == '_', r == '@', r == '%', r == '+', r == '=', r == ':', r == ',',
			r == '.', r == '/', r == '-':
		default:
			safe = false
		}
		if !safe {
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// truncateText 截断长文本用于错误信息展示（避免日志噪声淹没关键信息）。
func truncateText(s string, max int) string {
	s = strings.TrimSpace(s)
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
