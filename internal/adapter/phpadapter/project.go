package phpadapter

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件负责「工程发现」：从工作目录识别 PHP 工程结构——composer 清单、框架、
// 入口脚本、文档根目录、vendor 是否就绪、项目 PHP 文件规模。
//
// 适配器面向任意 PHP 工程（原生脚本 / Laravel / Symfony / Slim…），
// 因此入口探测必须容错：public/index.php（现代框架约定）优先，
// 其后是根目录 index.php、bin/console、artisan 等常见形态。

// project 是一个 PHP 工程的探测结果。
type project struct {
	// Root 是工程根目录（绝对路径）。
	Root string
	// Name / Version 来自 composer.json（缺失时为空）。
	Name    string
	Version string
	// ComposerJSON 表示工程根存在 composer.json。
	ComposerJSON bool
	// ComposerLock 表示存在 composer.lock（可复现安装）。
	ComposerLock bool
	// VendorReady 表示 vendor/ 目录已存在（依赖已安装）。
	VendorReady bool
	// Dependencies 是 composer 声明的第三方包数（不含 php / ext-* 平台包）。
	Dependencies int
	// DependencyNames 是依赖包名（排序后，便于可复现记录）。
	DependencyNames []string
	// PHPRequirement 是 composer.json 的 "require.php"（如 ">=8.1"）。
	PHPRequirement string
	// Frameworks 是识别出的框架标签（laravel / symfony / slim…）。
	Frameworks []string
	// Scripts 是 composer.json 的 scripts 映射（仅字符串型命令）。
	Scripts map[string]string
	// Entry 是探测到的入口脚本绝对路径（未探测到为空）。
	Entry string
	// Docroot 是入口脚本所在目录（内置服务器的默认文档根）。
	Docroot string
	// PHPFiles 是非 vendor 的 .php 文件数量（用于 OPcache 容量评估）。
	PHPFiles int
}

// composerFrameworkMap 把 composer 包名映射为框架标签。
var composerFrameworkMap = map[string]string{
	"laravel/framework":        "laravel",
	"laravel/lumen-framework":  "lumen",
	"symfony/framework-bundle": "symfony",
	"symfony/symfony":          "symfony",
	"slim/slim":                "slim",
	"yiisoft/yii2":             "yii2",
	"cakephp/cakephp":          "cakephp",
	"codeigniter4/framework":   "codeigniter",
	"phpunit/phpunit":          "phpunit",
}

// entryCandidates 是入口脚本探测的目录约定（框架约定优先于通用约定）。
var entryCandidates = []string{
	"public/index.php",
	"index.php",
	"web/index.php",
	"public_html/index.php",
	"html/index.php",
	"app/index.php",
	"src/index.php",
	"server.php",
	"bin/console",
	"artisan",
}

// scanSkipDirs 是源码规模统计时跳过的目录（第三方依赖与 VCS 元数据）。
var scanSkipDirs = map[string]bool{
	"vendor": true, ".git": true, "node_modules": true,
	".idea": true, ".vscode": true, "cache": true, "var": true,
}

// composerInfo 是 composer.json 的解析结果子集。
type composerInfo struct {
	Name           string
	Version        string
	Dependencies   []string
	PHPRequirement string
	Frameworks     []string
	Scripts        map[string]string
}

// parseComposerJSON 解析 composer.json。
//
// 用 map[string]interface{} 而非强类型 struct：composer 的 scripts 值既可能是
// 字符串也可能是字符串数组，强类型会让整个解析失败（进而误判「不是 PHP 项目」）。
func parseComposerJSON(b []byte) *composerInfo {
	info := &composerInfo{Scripts: map[string]string{}}
	var doc map[string]interface{}
	if err := json.Unmarshal(b, &doc); err != nil {
		return info
	}
	info.Name, _ = doc["name"].(string)
	info.Version, _ = doc["version"].(string)
	info.Scripts = stringMap(doc["scripts"])

	seen := map[string]bool{}
	var names []string
	frameworks := map[string]bool{}
	for _, field := range []string{"require", "require-dev"} {
		deps, ok := doc[field].(map[string]interface{})
		if !ok {
			continue
		}
		for pkg, raw := range deps {
			// 平台包（php / ext-* / lib-*）不是可安装依赖，单独处理 php 版本约束。
			if pkg == "php" {
				info.PHPRequirement, _ = raw.(string)
				continue
			}
			if strings.HasPrefix(pkg, "ext-") || strings.HasPrefix(pkg, "lib-") || pkg == "composer-plugin-api" {
				continue
			}
			if !seen[pkg] {
				seen[pkg] = true
				names = append(names, pkg)
			}
			if fw, ok := composerFrameworkMap[pkg]; ok {
				frameworks[fw] = true
			}
		}
	}
	sort.Strings(names)
	info.Dependencies = names
	for fw := range frameworks {
		info.Frameworks = append(info.Frameworks, fw)
	}
	sort.Strings(info.Frameworks)
	return info
}

// detectProject 探测工作目录下的 PHP 工程结构。
//
// 只要「有 composer.json」或「有可识别的入口脚本」就认为是 PHP 工程；
// 两者都没有时返回错误（帮助用户明确「这不是 PHP 项目」）。
func detectProject(dir string) (*project, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("work_dir 不能为空")
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("解析工作目录失败: %w", err)
	}
	st, statErr := os.Stat(root)
	if statErr != nil || !st.IsDir() {
		return nil, fmt.Errorf("工作目录不存在或不是目录: %s", root)
	}

	p := &project{Root: root, Scripts: map[string]string{}}
	if b, rerr := os.ReadFile(filepath.Join(root, "composer.json")); rerr == nil {
		p.ComposerJSON = true
		info := parseComposerJSON(b)
		p.Name = info.Name
		p.Version = info.Version
		p.DependencyNames = info.Dependencies
		p.Dependencies = len(info.Dependencies)
		p.PHPRequirement = info.PHPRequirement
		p.Frameworks = info.Frameworks
		p.Scripts = info.Scripts
	}
	p.ComposerLock = fileExists(filepath.Join(root, "composer.lock"))
	p.VendorReady = dirExists(filepath.Join(root, "vendor"))
	p.Entry = detectEntry(root)
	p.Docroot = filepath.Dir(p.Entry)
	if p.Entry == "" {
		p.Docroot = root
	}
	p.PHPFiles = countPHPFiles(root)

	if !p.ComposerJSON && p.Entry == "" {
		return nil, fmt.Errorf("未找到 composer.json 与入口脚本（public/index.php、index.php…），不是 PHP 项目: %s", root)
	}
	return p, nil
}

// detectEntry 按目录约定探测入口脚本（返回绝对路径，未命中返回空串）。
func detectEntry(root string) string {
	for _, rel := range entryCandidates {
		cand := filepath.Join(root, filepath.FromSlash(rel))
		if fileExists(cand) {
			return cand
		}
	}
	return ""
}

// countPHPFiles 统计非 vendor 的 .php 文件数量（用于 OPcache 容量评估）。
//
// 遍历上限 50000 个条目，避免超大工程把 Discover 拖慢；统计结果只用于
// 「opcache.max_accelerated_files 是否足够」的提示，不需要精确到个位。
func countPHPFiles(root string) int {
	const maxEntries = 50000
	count := 0
	entries := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil // 权限/瞬时错误直接跳过，保证 Discover 不因单个目录失败
		}
		entries++
		if entries > maxEntries {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if path != root && scanSkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".php") {
			count++
		}
		return nil
	})
	return count
}

// stringMap 将 JSON 对象转为 map[string]string（只保留字符串值）。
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

// resolvePath 将相对路径解析为相对 root 的绝对路径（绝对路径原样返回）。
func resolvePath(root, rel string) string {
	if filepath.IsAbs(rel) {
		return rel
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// relTo 返回 path 相对 root 的展示路径（无法相对化时返回原路径）。
func relTo(root, path string) string {
	if path == "" {
		return ""
	}
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return path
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
