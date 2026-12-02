// 跨文件代码索引 HTTP API（检索增强：让 AI 在几十万行项目里定位「该改哪里」）。
//
// 路由（均挂在 /api/v1 认证组下）：
//
//	POST /programs/:id/code-index            为程序源码目录建立索引（body: {root, language?}）
//	GET  /programs/:id/code-index            查看索引统计
//	GET  /programs/:id/code-index/search?name=xxx&fuzzy=true&kind=function&limit=50
//	GET  /programs/:id/code-index/callers?name=xxx
//	GET  /programs/:id/code-index/callees?name=xxx
//	GET  /programs/:id/code-index/chain?name=xxx&depth=2&direction=out
//	GET  /programs/:id/code-index/context?hotspots=a,b&max_symbols=20
//
// 索引在内存中按 programID 缓存（*codeindex.Store，读写锁；重建时整体替换）。
package main

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/codeindex"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/rbac"
)

// mountCodeIndexRoutes 挂载代码索引 API。programExists 用于校验程序 ID（nil 表示不校验）。
func mountCodeIndexRoutes(api *gin.RouterGroup, store *codeindex.Store, programExists func(string) bool) {
	if api == nil || store == nil {
		return
	}
	// 建索引是重操作（遍历磁盘 + 解析），按「创建程序」权限管控。
	api.POST("/programs/:id/code-index", controlplane.RequirePermission(rbac.ActionCreateProgram),
		func(c *gin.Context) { handleBuildCodeIndex(c, store, programExists) })
	api.GET("/programs/:id/code-index", func(c *gin.Context) { handleCodeIndexStats(c, store, programExists) })
	api.GET("/programs/:id/code-index/search", func(c *gin.Context) { handleCodeIndexSearch(c, store, programExists) })
	api.GET("/programs/:id/code-index/callers", func(c *gin.Context) { handleCodeIndexCallers(c, store, programExists) })
	api.GET("/programs/:id/code-index/callees", func(c *gin.Context) { handleCodeIndexCallees(c, store, programExists) })
	api.GET("/programs/:id/code-index/chain", func(c *gin.Context) { handleCodeIndexChain(c, store, programExists) })
	api.GET("/programs/:id/code-index/context", func(c *gin.Context) { handleCodeIndexContext(c, store, programExists) })
}

// checkProgram 校验程序存在性；返回 false 表示已写出错误响应。
func checkProgram(c *gin.Context, programExists func(string) bool) (string, bool) {
	id := strings.TrimSpace(c.Param("id"))
	if id == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少程序 ID"})
		return "", false
	}
	if programExists != nil && !programExists(id) {
		c.JSON(http.StatusNotFound, gin.H{"error": "未知程序: " + id})
		return "", false
	}
	return id, true
}

// requireIndex 取出已建索引；返回 nil 表示已写出错误响应。
func requireIndex(c *gin.Context, store *codeindex.Store, programID string) *codeindex.Index {
	idx, ok := store.Get(programID)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{
			"error": "该程序尚未建立代码索引，请先 POST /api/v1/programs/" + programID + "/code-index",
		})
		return nil
	}
	return idx
}

// handleBuildCodeIndex 建立（或重建）程序代码索引。
func handleBuildCodeIndex(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	var req struct {
		Root             string   `json:"root"`
		Language         string   `json:"language"`
		Extensions       []string `json:"extensions"`
		ExcludeDirs      []string `json:"exclude_dirs"`
		MaxFiles         int      `json:"max_files"`
		MaxFileSizeBytes int64    `json:"max_file_size_bytes"`
		FollowSymlinks   bool     `json:"follow_symlinks"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体解析失败: " + err.Error()})
		return
	}
	root := strings.TrimSpace(req.Root)
	if root == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 root（程序源码目录）"})
		return
	}
	opts := codeindex.BuildOptions{
		Extensions:       req.Extensions,
		ExcludeDirs:      req.ExcludeDirs,
		MaxFiles:         req.MaxFiles,
		MaxFileSizeBytes: req.MaxFileSizeBytes,
		FollowSymlinks:   req.FollowSymlinks,
	}

	// 语言：显式指定优先，否则按目录内文件扩展名推断（大仓库下用户通常懒得填）。
	langName := strings.TrimSpace(req.Language)
	if langName == "" {
		detected, found := codeindex.DetectLanguage(root, opts)
		if !found {
			c.JSON(http.StatusBadRequest, gin.H{
				"error": "无法从目录推断语言，请显式指定 language（go / python / cpp / java）",
			})
			return
		}
		langName = detected
	}
	lang, normalized, okLang := codeindex.LanguageByName(langName)
	if !okLang {
		c.JSON(http.StatusBadRequest, gin.H{
			"error": "不支持的语言: " + langName + "（支持 go / python / cpp / java）",
		})
		return
	}

	started := time.Now()
	idx, err := codeindex.Build(root, lang, opts)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "建立索引失败: " + err.Error()})
		return
	}
	store.Put(programID, idx)

	stats := idx.Stats(programID)
	stats.Language = normalized
	c.JSON(http.StatusOK, gin.H{
		"status":         "OK",
		"program_id":     programID,
		"language":       normalized,
		"stats":          stats,
		"duration_ms":    time.Since(started).Milliseconds(),
		"index_root":     idx.Root,
		"symbol_count":   idx.SymbolCount,
		"file_count":     idx.FileCount,
		"skipped_count":  idx.SkippedCount,
		"skip_reasons":   idx.SkipReasons,
		"files_indexed":  len(idx.Files),
		"build_finished": idx.BuiltAt,
	})
}

// handleCodeIndexStats 查看索引统计。
func handleCodeIndexStats(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	idx := requireIndex(c, store, programID)
	if idx == nil {
		return
	}
	c.JSON(http.StatusOK, idx.Stats(programID))
}

// handleCodeIndexSearch 按名检索符号。
func handleCodeIndexSearch(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	idx := requireIndex(c, store, programID)
	if idx == nil {
		return
	}
	q := codeindex.Query{
		Name:  strings.TrimSpace(c.Query("name")),
		Fuzzy: parseBoolQuery(c, "fuzzy", false),
		Kind:  strings.TrimSpace(c.Query("kind")),
		File:  strings.TrimSpace(c.Query("file")),
		Limit: parseIntQuery(c, "limit", 0),
	}
	results := idx.Search(q)
	c.JSON(http.StatusOK, gin.H{
		"program_id": programID,
		"query":      q,
		"count":      len(results),
		"symbols":    results,
	})
}

// handleCodeIndexCallers 反向查询：谁调用了 name。
func handleCodeIndexCallers(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	idx := requireIndex(c, store, programID)
	if idx == nil {
		return
	}
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 name"})
		return
	}
	results := idx.CallersOf(name)
	c.JSON(http.StatusOK, gin.H{"program_id": programID, "name": name, "count": len(results), "symbols": results})
}

// handleCodeIndexCallees 正向查询：name 调用了谁。
func handleCodeIndexCallees(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	idx := requireIndex(c, store, programID)
	if idx == nil {
		return
	}
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 name"})
		return
	}
	results := idx.CalleesOf(name)
	c.JSON(http.StatusOK, gin.H{"program_id": programID, "name": name, "count": len(results), "symbols": results})
}

// handleCodeIndexChain 调用链展开（direction = out / in）。
func handleCodeIndexChain(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	idx := requireIndex(c, store, programID)
	if idx == nil {
		return
	}
	name := strings.TrimSpace(c.Query("name"))
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 name"})
		return
	}
	depth := parseIntQuery(c, "depth", 2)
	direction := c.DefaultQuery("direction", "out")
	results := idx.CallChain(name, depth, direction)
	c.JSON(http.StatusOK, gin.H{
		"program_id": programID,
		"name":       name,
		"depth":      depth,
		"direction":  direction,
		"count":      len(results),
		"symbols":    results,
	})
}

// handleCodeIndexContext 为热点构建跨文件上下文（AI 改码前真正会用的接口）。
func handleCodeIndexContext(c *gin.Context, store *codeindex.Store, programExists func(string) bool) {
	programID, ok := checkProgram(c, programExists)
	if !ok {
		return
	}
	idx := requireIndex(c, store, programID)
	if idx == nil {
		return
	}
	hotspots := splitCSV(c.Query("hotspots"))
	if len(hotspots) == 0 {
		// 兼容 hotspots 多次传参的风格：?hotspots=a&hotspots=b
		hotspots = splitCSV(strings.Join(c.QueryArray("hotspots"), ","))
	}
	if len(hotspots) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "缺少 hotspots（逗号分隔的符号名）"})
		return
	}

	opts := codeindex.DefaultContextOptions()
	if v := parseIntQuery(c, "max_symbols", 0); v > 0 {
		opts.MaxSymbols = v
	}
	if v := parseIntQuery(c, "max_bytes", 0); v > 0 {
		opts.MaxBytes = v
	}
	if raw, exists := c.GetQuery("include_callers"); exists {
		opts.IncludeCallers = parseBoolValue(raw, true)
		if !opts.IncludeCallers {
			opts.CallerDepth = 0
		}
	}
	if v := parseIntQuery(c, "caller_depth", 0); v > 0 {
		opts.CallerDepth = v
	}

	started := time.Now()
	text, stats, err := codeindex.BuildContextWithStats(idx, idx.Root, hotspots, opts)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error(), "hotspots": hotspots})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"program_id":  programID,
		"hotspots":    hotspots,
		"context":     text,
		"stats":       stats,
		"duration_ms": time.Since(started).Milliseconds(),
	})
}

// splitCSV 拆分逗号分隔参数（去空白、去空项、去重）。
func splitCSV(raw string) []string {
	seen := make(map[string]bool, 4)
	out := make([]string, 0, 4)
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

// parseIntQuery 读取整数查询参数，缺失/非法时返回默认值。
func parseIntQuery(c *gin.Context, key string, def int) int {
	raw := strings.TrimSpace(c.Query(key))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return v
}

// parseBoolQuery 读取布尔查询参数，缺失/非法时返回默认值。
func parseBoolQuery(c *gin.Context, key string, def bool) bool {
	raw, exists := c.GetQuery(key)
	if !exists {
		return def
	}
	return parseBoolValue(raw, def)
}

// parseBoolValue 解析常见布尔写法（1/true/yes/on）。
func parseBoolValue(raw string, def bool) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}
