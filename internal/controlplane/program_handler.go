package controlplane

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
)

// 本文件实现「程序注册」能力：用户通过 API 把自己的程序接入平台，
// 而不是只能从写死的 6 个 demo 里选一个。
//
// 端点（挂载于 /api/v1）：
//
//	POST   /programs        创建程序（可选带三类环境 + 构建契约）
//	GET    /programs/:id    单个程序详情（含 environments / build_spec）
//	PUT    /programs/:id    全量更新（内置程序的 Builtin 标记不可变）
//	DELETE /programs/:id    删除（内置程序不可删）
//
// 内置声明用于首次插入和历史空值回填，演进契约以 DB 为准。持久化成功后发布
// 到注册表；未配置 DB 时，普通程序编辑保留内存模式并返回 X-RSI-Persisted: false。

// 合法程序类型 / 来源类型（与 programDef 的声明式取值一致）。
var (
	validProgramTypes = map[string]bool{"service": true, "cli": true, "distributed": true}
	validSourceTypes  = map[string]bool{"binary": true, "docker": true, "source": true}
	validEnvKinds     = map[string]bool{"": true, "local": true, "docker": true, "remote": true}
)

// programIDPattern 约束程序 ID：字母数字开头，允许 . _ –，最长 64（用于 URL 路径与日志）。
var programIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ProgramRequest 是创建/更新程序的请求体。
//
// 字段与 programDef 一一对应；environments / build_spec 复用 adapter 的线上结构，
// 避免再定义一层 DTO（字段名即前端/API 契约）。
type ProgramRequest struct {
	// ID 可选：不填则自动生成（slug + 去重后缀）。
	ID string `json:"id"`
	// Name 程序展示名（必填）。
	Name string `json:"name"`
	// Language 主语言（可省略；省略时从 Adapter Manifest 推断）。
	Language string `json:"language"`
	// AdapterID 解析该程序使用的 Adapter（必须是已注册的 Adapter）。
	AdapterID string `json:"adapter_id"`
	// Minimize 默认优化目标指标（必填，不能为空）。
	Minimize []string `json:"minimize"`
	// Workers 并行度（<=0 视为 1）。
	Workers int `json:"workers"`
	// WarmupSeconds 预热时长（<0 视为 0）。
	WarmupSeconds int `json:"warmup_seconds"`
	// ProgramType service/cli/distributed（省略视为 service）。
	ProgramType string `json:"program_type"`
	// SourceType binary/docker/source（省略视为 source）。
	SourceType string `json:"source_type"`
	// DomainAdapter 可选领域适配器 ID。
	DomainAdapter string `json:"domain_adapter"`
	// ContextConfig 程序上下文默认配置。
	ContextConfig map[string]interface{} `json:"context_config"`
	// Environments 三类执行环境（编译/运行/压测客户端）。
	Environments *adapter.ProgramEnvironments `json:"environments"`
	// BuildSpec 构建/测试/验证契约。
	BuildSpec *adapter.BuildSpec `json:"build_spec"`
	// LoadMatrix 是负载矩阵配置（可选；nil/省略 = 单场景 Benchmark 历史路径）。
	//
	// 矩阵的 cases 由用户显式给出，或按 strategy + Adapter 声明的维度自动生成
	// （strategy 只影响校验期的可行性；落库保存的是用户提交的矩阵）。
	LoadMatrix *benchmark.LoadMatrix `json:"load_matrix"`
}

// ProgramHandler 处理程序注册的 CRUD HTTP 请求。
type ProgramHandler struct {
	reg  *Registry
	repo *store.Repository
}

// NewProgramHandler 构造程序注册处理器（repo 可为 nil：DB 不可用时退化为内存态）。
func NewProgramHandler(reg *Registry, repo *store.Repository) *ProgramHandler {
	return &ProgramHandler{reg: reg, repo: repo}
}

// Register 注册程序 CRUD 路由（不含权限中间件，便于单测直接挂载）。
//
// 生产路径（cmd/rsi-web/main.go）显式逐条注册，以便对写操作叠加 RBAC 中间件。
func (h *ProgramHandler) Register(r gin.IRouter) {
	r.POST("/programs", h.Create)
	r.GET("/programs/:id", h.Get)
	r.PUT("/programs/:id", h.Update)
	r.DELETE("/programs/:id", h.Delete)
}

// Create 处理 POST /programs。
func (h *ProgramHandler) Create(c *gin.Context) {
	var req ProgramRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体解析失败: " + err.Error()})
		return
	}

	h.reg.writeMu.Lock()
	defer h.reg.writeMu.Unlock()
	id, err := h.resolveNewProgramID(req.ID, req.Name)
	if err != nil {
		writeProgramError(c, err)
		return
	}
	def, spec, err := h.buildDef(req, id, nil)
	if err != nil {
		writeProgramError(c, err)
		return
	}
	def.CreatedAt = time.Now().UTC()
	def.UpdatedAt = def.CreatedAt
	if h.repo != nil {
		rec, err := programRecordFromDef(def, spec, def.UpdatedAt)
		if err == nil {
			err = h.repo.CreateRegistryProgram(rec)
		}
		if err != nil {
			var dbErr interface{ SQLState() string }
			if errors.As(err, &dbErr) && dbErr.SQLState() == "23505" {
				err = fmt.Errorf("%w: %s", ErrProgramExists, id)
			}
			writeProgramError(c, err)
			return
		}
	} else {
		c.Header("X-RSI-Persisted", "false")
	}
	c.JSON(http.StatusCreated, h.reg.publishProgram(def, spec))
}

// Get 处理 GET /programs/:id。
func (h *ProgramHandler) Get(c *gin.Context) {
	id := c.Param("id")
	info, ok := h.reg.ProgramInfo(id)
	if !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "未知程序: " + id})
		return
	}
	if h.repo != nil {
		c.Header("ETag", fmt.Sprintf(`"%d"`, info.rowVersion))
	}
	c.JSON(http.StatusOK, info)
}

// Update 处理 PUT /programs/:id（全量替换，Builtin 标记与创建时间保持不变）。
func (h *ProgramHandler) Update(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		ProgramRequest
		Contract json.RawMessage `json:"evolution_contract"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体解析失败: " + err.Error()})
		return
	}
	if req.ID != "" && req.ID != id {
		c.JSON(http.StatusBadRequest, gin.H{"error": "请求体 id 与路径 id 不一致: " + req.ID + " != " + id})
		return
	}
	edit := func(current programDef, _ *adapter.BuildSpec) (programDef, *adapter.BuildSpec, error) {
		def, spec, err := h.buildDef(req.ProgramRequest, id, &current)
		if err != nil {
			return def, nil, err
		}
		def.Evolution = current.Evolution
		if req.Contract != nil {
			def.Evolution, err = mergeEvolutionContract(current.Evolution, req.Contract, c.GetString(ctxUserRole))
		}
		return def, spec, err
	}
	info, err := h.updateProgram(id, c.GetHeader("If-Match"), req.Contract != nil, edit)
	if err != nil {
		writeProgramError(c, err)
		return
	}
	if h.repo == nil {
		c.Header("X-RSI-Persisted", "false")
	} else {
		c.Header("ETag", fmt.Sprintf(`"%d"`, info.rowVersion))
	}
	c.JSON(http.StatusOK, info)
}

// Delete 处理 DELETE /programs/:id（内置程序不可删除）。
func (h *ProgramHandler) Delete(c *gin.Context) {
	id := c.Param("id")
	h.reg.writeMu.Lock()
	defer h.reg.writeMu.Unlock()
	if !h.reg.Exists(id) {
		writeProgramError(c, fmt.Errorf("%w: %s", ErrProgramNotFound, id))
		return
	}
	if h.reg.Builtin(id) {
		writeProgramError(c, fmt.Errorf("%w: %s", ErrBuiltinProgram, id))
		return
	}
	if h.repo != nil {
		if err := h.repo.DeleteRegistryProgram(id); err != nil && !errors.Is(err, store.ErrNotFound) {
			writeProgramError(c, err)
			return
		}
	}
	if err := h.reg.DeleteProgram(id); err != nil {
		writeProgramError(c, err)
		return
	}
	// 204 No Content：与前端 requestVoid（DELETE 无响应体）契约一致。
	c.Status(http.StatusNoContent)
}

// resolveNewProgramID 校验或生成新程序 ID（不能与内置程序或已有程序冲突）。
func (h *ProgramHandler) resolveNewProgramID(requested, name string) (string, error) {
	if id := strings.TrimSpace(requested); id != "" {
		if !programIDPattern.MatchString(id) {
			return "", newValidationError("非法程序 id: " + id + "（允许字母数字开头，含 . _ -，最长 64）")
		}
		if h.reg.Exists(id) {
			return "", fmt.Errorf("%w: %s", ErrProgramExists, id)
		}
		return id, nil
	}
	base := slugifyASCII(name)
	if base == "" {
		base = "program"
	}
	for i := 0; i < 8; i++ {
		candidate := base
		if i > 0 {
			candidate = fmt.Sprintf("%s-%d", base, i+1)
		}
		if !h.reg.Exists(candidate) {
			return candidate, nil
		}
	}
	return fmt.Sprintf("%s-%s", base, randomHex(4)), nil
}

// buildDef 校验请求并组装 programDef（existing 为 nil 表示创建）。
func (h *ProgramHandler) buildDef(req ProgramRequest, id string, existing *programDef) (programDef, *adapter.BuildSpec, error) {
	def := programDef{ID: id}
	if existing != nil {
		def.Builtin = existing.Builtin
		def.CreatedAt = existing.CreatedAt
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		return def, nil, newValidationError("name 不能为空")
	}
	def.Name = name

	adapterID := strings.TrimSpace(req.AdapterID)
	switch {
	case adapterID != "":
		manifest := h.reg.AdapterManifest(adapterID)
		if manifest == nil {
			return def, nil, newValidationError("adapter_id 未注册: " + adapterID + "（可用 GET /api/v1/adapters 查看已注册适配器）")
		}
		def.AdapterID = adapterID
		if def.Language = strings.TrimSpace(req.Language); def.Language == "" {
			def.Language = manifest.Language
			if def.Language == "" && len(manifest.SupportedLanguages) > 0 {
				def.Language = manifest.SupportedLanguages[0]
			}
		}
	case existing != nil && existing.Builtin:
		// 内置程序按 Language / DomainAdapter 解析（历史路径），允许不填 adapter_id。
		def.AdapterID = existing.AdapterID
		def.Language = firstNonEmpty(strings.TrimSpace(req.Language), existing.Language)
	default:
		return def, nil, newValidationError("adapter_id 不能为空（必须使用已注册的 Adapter）")
	}

	def.Minimize = normalizeStringList(req.Minimize)
	if len(def.Minimize) == 0 {
		return def, nil, newValidationError("minimize 不能为空（至少声明一个优化目标指标，如 cpu_seconds）")
	}

	def.ProgramType = strings.ToLower(firstNonEmpty(strings.TrimSpace(req.ProgramType), "service"))
	if !validProgramTypes[def.ProgramType] {
		return def, nil, newValidationError("非法 program_type: " + def.ProgramType + "（支持 service / cli / distributed）")
	}
	def.SourceType = strings.ToLower(firstNonEmpty(strings.TrimSpace(req.SourceType), "source"))
	if !validSourceTypes[def.SourceType] {
		return def, nil, newValidationError("非法 source_type: " + def.SourceType + "（支持 binary / docker / source）")
	}

	def.Workers = req.Workers
	if def.Workers <= 0 {
		def.Workers = 1
	}
	def.WarmupSeconds = req.WarmupSeconds
	if def.WarmupSeconds < 0 {
		def.WarmupSeconds = 0
	}
	def.DomainAdapter = strings.TrimSpace(req.DomainAdapter)
	if def.DomainAdapter == "" && existing != nil {
		def.DomainAdapter = existing.DomainAdapter
	}
	if def.DomainAdapter != "" && h.reg.AdapterManifest(def.DomainAdapter) == nil {
		return def, nil, newValidationError("domain_adapter 未注册: " + def.DomainAdapter)
	}
	def.ContextConfig = req.ContextConfig
	if def.ContextConfig == nil && existing != nil {
		def.ContextConfig = copyConfig(existing.ContextConfig)
	}

	if err := validateEnvironments(req.Environments); err != nil {
		return def, nil, err
	}
	def.Environments = req.Environments

	if err := validateBuildSpec(req.BuildSpec); err != nil {
		return def, nil, err
	}
	matrix, err := h.normalizeLoadMatrix(req.LoadMatrix, def)
	if err != nil {
		return def, nil, err
	}
	def.LoadMatrix = matrix
	return def, req.BuildSpec, nil
}

// loadDimensionsFor 返回程序对应 Adapter 声明的负载维度。
//
// 优先看 AdapterID（用户注册程序的主 Adapter），回退到 DomainAdapter（领域程序）；
// 两者都没有声明维度时返回 nil —— 此时不允许配置负载矩阵。
func (h *ProgramHandler) loadDimensionsFor(def programDef) []adapter.LoadDimension {
	for _, id := range []string{def.AdapterID, def.DomainAdapter} {
		if strings.TrimSpace(id) == "" {
			continue
		}
		if m := h.reg.AdapterManifest(id); m != nil && len(m.LoadDimensions) > 0 {
			return m.LoadDimensions
		}
	}
	return nil
}

// normalizeLoadMatrix 校验并落定负载矩阵（nil 表示未配置，原样返回 nil）。
//
// 规则（与 benchmark.LoadMatrix 语义一致）：
//   - 用户已显式给出 cases：以 cases 为准，strategy 只作为元信息保留；
//   - cases 为空：按 strategy + Adapter 声明的维度现场生成并保存（避免前端重复算组合）。
//
// 校验事实源是「该程序 Adapter 声明的维度」，因此不会接受平台上不存在的参数名。
func (h *ProgramHandler) normalizeLoadMatrix(m *benchmark.LoadMatrix, def programDef) (*benchmark.LoadMatrix, error) {
	if m == nil {
		return nil, nil
	}
	dims := h.loadDimensionsFor(def)
	out := *m
	out.Cases = m.Cases

	plan := out
	if len(m.Cases) > 0 {
		// 显式用例优先：把策略降级为 explicit，保证生成逻辑原样保留用户输入。
		plan.Strategy = benchmark.StrategyExplicit
	} else if strings.TrimSpace(string(m.Strategy)) == "" || m.Strategy == benchmark.StrategyExplicit {
		return nil, newValidationError("load_matrix 未给出 cases 时必须声明 strategy=cartesian 或 sampling（由平台按维度生成用例）")
	}
	cases, err := benchmark.GenerateCases(plan, dims)
	if err != nil {
		return nil, newValidationError("load_matrix 无法生成用例: " + err.Error())
	}
	out.Cases = cases

	if err := out.Validate(dims); err != nil {
		return nil, newValidationError("load_matrix 不合法: " + err.Error())
	}
	return &out, nil
}

var (
	errIfMatchRequired  = errors.New("需要 If-Match")
	errApprovalRequired = errors.New("APPROVAL_REQUIRED")
	errCreatePermission = errors.New("权限不足")
	errContractNeedsDB  = errors.New("契约写入需要数据库")
)

// updateProgram commits an edit against the authoritative row before publishing
// it. The callback receives the DB's program and build spec in the CAS transaction.
func (h *ProgramHandler) updateProgram(id, ifMatch string, contractWrite bool, edit func(programDef, *adapter.BuildSpec) (programDef, *adapter.BuildSpec, error)) (Program, error) {
	h.reg.writeMu.Lock()
	defer h.reg.writeMu.Unlock()
	if contractWrite && ifMatch == "" {
		return Program{}, errIfMatchRequired
	}
	apply := func(def programDef, spec *adapter.BuildSpec) (programDef, *adapter.BuildSpec, error) {
		version := strconv.FormatInt(def.EvolutionVersion, 10)
		if ifMatch != "" && ifMatch != version && ifMatch != strconv.Quote(version) {
			return def, nil, store.ErrVersionConflict
		}
		return edit(def, spec)
	}
	var next programDef
	var spec *adapter.BuildSpec
	var err error
	if h.repo == nil {
		current := h.reg.find(id)
		if current == nil {
			return Program{}, fmt.Errorf("%w: %s", ErrProgramNotFound, id)
		}
		if contractWrite || ifMatch != "" {
			return Program{}, errContractNeedsDB
		}
		next, spec, err = apply(*current, h.reg.GetBuildSpec(id))
		next.UpdatedAt = time.Now().UTC()
	} else {
		err = h.repo.Transaction(func(tx *store.Repository) error {
			row, err := tx.GetRegistryProgram(id)
			if err != nil {
				return err
			}
			def, oldSpec, err := programDefFromRecord(row)
			if err != nil {
				return err
			}
			next, spec, err = apply(def, oldSpec)
			if err != nil {
				return err
			}
			next.EvolutionVersion = row.EvolutionVersion
			rec, err := programRecordFromDef(next, spec, time.Now().UTC())
			if err != nil {
				return err
			}
			if reflect.DeepEqual(next.Evolution, def.Evolution) {
				// Preserve SQL NULL and any JSON fields introduced by a newer writer.
				rec.EvolutionContract = row.EvolutionContract
			}
			rec.Status = row.Status
			if err := tx.SaveRegistryProgram(rec); err != nil {
				return err
			}
			next.EvolutionVersion = rec.EvolutionVersion
			next.UpdatedAt = rec.UpdatedAt
			return nil
		})
	}
	if err != nil {
		return Program{}, err
	}
	return h.reg.publishProgram(next, spec), nil
}

// Contract updates accept partial objects. Row versions belong to the database,
// and the contract's version and hash are derived from the accepted content.
func mergeEvolutionContract(current adapter.EvolutionContract, patch json.RawMessage, role string) (adapter.EvolutionContract, error) {
	if !rbac.HasPermission(role, rbac.ActionCreateProgram) {
		return current, errCreatePermission
	}
	var fields map[string]interface{}
	dec := json.NewDecoder(bytes.NewReader(patch))
	dec.UseNumber()
	if err := dec.Decode(&fields); err != nil || fields == nil {
		return current, newValidationError("evolution_contract 必须是 JSON 对象")
	}
	body, err := adapter.EvolutionContractToMap(current)
	if err != nil {
		return current, err
	}
	body["declared"] = true
	for k, v := range fields {
		if _, ok := body[k]; !ok {
			return current, newValidationError("未知契约字段: " + k)
		}
		if k != "version" && k != "hash" {
			body[k] = v
		}
	}
	next, err := adapter.EvolutionContractFromMap(body)
	if err != nil {
		return current, newValidationError(err.Error())
	}
	if !next.Declared {
		return current, newValidationError("写入的演进契约必须显式声明")
	}
	if level, ok := adapter.ParseEvolutionLevel(string(next.MaxLevel)); ok {
		next.MaxLevel = level
	}
	if err := adapter.ValidateDeclaration(next); err != nil {
		return current, newValidationError(err.Error())
	}
	if adapter.WidensEvolutionContract(current, next) && !rbac.HasPermission(role, rbac.ActionApprove) {
		return current, errApprovalRequired
	}
	if adapter.ContractHash(next) != adapter.ContractHash(current) {
		if current.Version == math.MaxInt {
			return current, newValidationError("演进契约版本已达上限")
		}
		next.Version++
		next.Hash = adapter.ContractHash(next)
	}
	return next, nil
}

// validateEnvironments 校验三类环境配置。
func validateEnvironments(envs *adapter.ProgramEnvironments) error {
	if envs == nil {
		return nil
	}
	roles := map[adapter.EnvRole]*adapter.Environment{
		adapter.RoleBuild:   envs.Build,
		adapter.RoleRuntime: envs.Runtime,
		adapter.RoleClient:  envs.Client,
	}
	for role, env := range roles {
		if env == nil {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(string(env.Kind)))
		if !validEnvKinds[kind] {
			return newValidationError(fmt.Sprintf("非法环境类型 environments.%s.kind=%q（支持 local / docker / remote）", role, env.Kind))
		}
		if kind == string(adapter.EnvDocker) && strings.TrimSpace(env.Image) == "" {
			return newValidationError(fmt.Sprintf("environments.%s 为 docker 时必须指定 image", role))
		}
		if env.CPULimit < 0 || env.MemLimitMB < 0 {
			return newValidationError(fmt.Sprintf("environments.%s 的 cpu_limit / mem_limit_mb 不能为负", role))
		}
	}
	return nil
}

// validateBuildSpec 校验构建契约（超时不能为负）。
func validateBuildSpec(spec *adapter.BuildSpec) error {
	if spec == nil {
		return nil
	}
	if spec.BuildTimeoutSeconds < 0 || spec.TestTimeoutSeconds < 0 || spec.ValidationTimeoutSeconds < 0 {
		return newValidationError("build_spec 的超时（秒）不能为负")
	}
	return nil
}

// writeProgramError 把内部错误映射为 HTTP 状态码。
func writeProgramError(c *gin.Context, err error) {
	switch {
	case err == nil:
		return
	case errors.Is(err, ErrProgramNotFound), errors.Is(err, store.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": err.Error()})
	case errors.Is(err, ErrBuiltinProgram), errors.Is(err, errCreatePermission), errors.Is(err, errApprovalRequired):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, errIfMatchRequired):
		c.JSON(http.StatusPreconditionRequired, gin.H{"error": err.Error()})
	case errors.Is(err, store.ErrVersionConflict):
		c.JSON(http.StatusPreconditionFailed, gin.H{"error": err.Error()})
	case errors.Is(err, errContractNeedsDB):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	case errors.Is(err, ErrProgramExists):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	default:
		var ve *validationError
		if errors.As(err, &ve) {
			c.JSON(http.StatusBadRequest, gin.H{"error": ve.Error()})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// validationError 表示请求参数不合法（映射 400）。
type validationError struct{ msg string }

func newValidationError(msg string) *validationError { return &validationError{msg: msg} }

// Error 实现 error。
func (e *validationError) Error() string { return e.msg }

// normalizeStringList 去空白、去空项、去重（保持输入顺序）。
func normalizeStringList(in []string) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]bool, len(in))
	for _, s := range in {
		v := strings.TrimSpace(s)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// firstNonEmpty 返回第一个非空白字符串。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// slugifyASCII 把程序名转为全小写 ASCII slug（中文等非 ASCII 字符被丢弃）。
func slugifyASCII(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == ' ' || r == '_' || r == '-' || r == '.':
			if b.Len() > 0 && !prevDash {
				b.WriteRune('-')
				prevDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// randomHex 返回 n 字节随机数的十六进制串（用于 auto id 后缀）。
func randomHex(n int) string {
	if n <= 0 {
		n = 4
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// crypto/rand 失败极罕见；退化为时间戳后缀，仍保证 ID 唯一性足够。
		return fmt.Sprintf("%x", time.Now().UnixNano())[:n*2]
	}
	return hex.EncodeToString(buf)
}

// ---- 持久化转换（programDef ↔ model.ProgramRegistry）----

// programRecordFromDef 组装持久化实体（environments / build_spec 序列化为 JSON map）。
func programRecordFromDef(def programDef, spec *adapter.BuildSpec, now time.Time) (*model.ProgramRegistry, error) {
	rec := model.NewProgramRegistry(def.ID, def.Name)
	rec.Language = def.Language
	rec.AdapterID = def.AdapterID
	rec.Minimize = def.Minimize
	if rec.Minimize == nil {
		rec.Minimize = []string{}
	}
	rec.Workers = def.Workers
	rec.WarmupSeconds = def.WarmupSeconds
	rec.ProgramType = def.ProgramType
	rec.SourceType = def.SourceType
	rec.DomainAdapter = def.DomainAdapter
	rec.ContextConfig = def.ContextConfig
	if rec.ContextConfig == nil {
		rec.ContextConfig = map[string]interface{}{}
	}
	rec.Environments = environmentsToMap(def.Environments)
	rec.BuildSpec = buildSpecToAny(spec)
	if !reflect.ValueOf(def.Evolution).IsZero() {
		contract, err := adapter.EvolutionContractToMap(def.Evolution)
		if err != nil {
			return nil, fmt.Errorf("encode evolution contract for %s: %w", def.ID, err)
		}
		rec.EvolutionContract = contract
	}
	rec.EvolutionVersion = def.EvolutionVersion
	rec.LoadMatrix = loadMatrixToMap(def.LoadMatrix)
	rec.Builtin = def.Builtin
	if !def.CreatedAt.IsZero() {
		rec.CreatedAt = def.CreatedAt
	}
	rec.UpdatedAt = now
	return rec, nil
}

// programDefFromRecord 把持久化实体还原为内存 programDef + 构建契约。
func programDefFromRecord(rec *model.ProgramRegistry) (programDef, *adapter.BuildSpec, error) {
	evolution, err := adapter.EvolutionContractFromMap(rec.EvolutionContract)
	if err != nil {
		return programDef{}, nil, fmt.Errorf("decode evolution contract for %s: %w", rec.ID, err)
	}
	def := programDef{
		ID:            rec.ID,
		Name:          rec.Name,
		Language:      rec.Language,
		AdapterID:     rec.AdapterID,
		Minimize:      rec.Minimize,
		Workers:       rec.Workers,
		WarmupSeconds: rec.WarmupSeconds,
		ProgramType:   rec.ProgramType,
		SourceType:    rec.SourceType,
		DomainAdapter: rec.DomainAdapter,
		ContextConfig: rec.ContextConfig,
		Environments:  environmentsFromMap(rec.Environments),
		LoadMatrix:    loadMatrixFromMap(rec.LoadMatrix),
		Builtin:       rec.Builtin,
		CreatedAt:     rec.CreatedAt,
		UpdatedAt:     rec.UpdatedAt,

		Evolution:        evolution,
		EvolutionVersion: rec.EvolutionVersion,
	}
	if def.ProgramType == "" {
		def.ProgramType = "service"
	}
	if def.SourceType == "" {
		def.SourceType = "source"
	}
	return def, buildSpecFromAnyOrNil(rec.BuildSpec), nil
}

// environmentsToMap 将环境配置序列化为 JSONB 友好的 map（nil 保持 nil）。
func environmentsToMap(envs *adapter.ProgramEnvironments) map[string]interface{} {
	if envs == nil {
		return nil
	}
	b, err := json.Marshal(envs)
	if err != nil {
		return nil
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil
	}
	return m
}

// environmentsFromMap 从 JSONB map 还原环境配置（空 map 视为未配置）。
func environmentsFromMap(m map[string]interface{}) *adapter.ProgramEnvironments {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	var envs adapter.ProgramEnvironments
	if err := json.Unmarshal(b, &envs); err != nil {
		return nil
	}
	if envs.Build == nil && envs.Runtime == nil && envs.Client == nil {
		return nil
	}
	return &envs
}

// buildSpecFromAnyOrNil 把 JSONB map 还原为构建契约（空 map 返回 nil）。
func buildSpecFromAnyOrNil(m map[string]interface{}) *adapter.BuildSpec {
	if len(m) == 0 {
		return nil
	}
	return buildSpecFromAny(m)
}

// loadMatrixToMap 将负载矩阵序列化为 JSONB 友好的 map（nil 保持 nil）。
func loadMatrixToMap(m *benchmark.LoadMatrix) map[string]interface{} {
	if m == nil {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	var out map[string]interface{}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil
	}
	return out
}

// loadMatrixFromMap 从 JSONB map 还原负载矩阵（空 map 视为未配置）。
func loadMatrixFromMap(m map[string]interface{}) *benchmark.LoadMatrix {
	if len(m) == 0 {
		return nil
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	var matrix benchmark.LoadMatrix
	if err := json.Unmarshal(b, &matrix); err != nil {
		return nil
	}
	if len(matrix.Cases) == 0 {
		return nil
	}
	return &matrix
}

// SyncPrograms seeds missing rows, repairs legacy NULLs and publishes a snapshot
// only after all DB writes (including drift warnings) have committed.
func SyncPrograms(reg *Registry, repo *store.Repository) error {
	if reg == nil || repo == nil {
		return nil
	}
	reg.writeMu.Lock()
	defer reg.writeMu.Unlock()
	programs := append([]programDef(nil), reg.builtinSeeds...)
	specs := make(map[string]*adapter.BuildSpec)
	err := repo.Transaction(func(tx *store.Repository) error {
		now := time.Now().UTC()
		seedIndex := make(map[string]int, len(reg.builtinSeeds))
		for i, seed := range reg.builtinSeeds {
			seedIndex[seed.ID] = i
			row, err := programRecordFromDef(seed, seed.BuildSpec, now)
			if err != nil {
				return err
			}
			if err := tx.EnsureRegistryProgram(row); err != nil {
				return fmt.Errorf("内置程序 %s 落库失败: %w", seed.ID, err)
			}
			if seed.BuildSpec != nil {
				specs[seed.ID] = seed.BuildSpec
			}
		}
		rows, err := tx.ListRegistryPrograms()
		if err != nil {
			return err
		}
		admin := NewAdminService(tx)
		for i := range rows {
			row := &rows[i]
			def, spec, err := programDefFromRecord(row)
			if err != nil {
				return err
			}
			index, builtin := seedIndex[row.ID]
			if builtin {
				seed := reg.builtinSeeds[index]
				dirty := false
				if row.EvolutionContract == nil {
					if !reflect.ValueOf(seed.Evolution).IsZero() {
						row.EvolutionContract, err = adapter.EvolutionContractToMap(seed.Evolution)
						if err != nil {
							return err
						}
						def.Evolution = seed.Evolution
						dirty = true
					}
				} else if codeHash, dbHash := adapter.ContractHash(seed.Evolution), adapter.ContractHash(def.Evolution); codeHash != dbHash {
					detail := fmt.Sprintf("代码与 DB 的演进契约不同: code_hash=%s db_hash=%s row_version=%d", codeHash, dbHash, row.EvolutionVersion)
					if err := admin.Audit("system", "sync_evolution_contract", row.ID, "WARN", detail); err != nil {
						return err
					}
				}
				if len(row.BuildSpec) == 0 && seed.BuildSpec != nil {
					spec = seed.BuildSpec
					row.BuildSpec = buildSpecToAny(spec)
					dirty = true
				}
				if dirty {
					if err := tx.SaveRegistryProgram(row); err != nil {
						return fmt.Errorf("回填程序 %s 失败: %w", row.ID, err)
					}
				}
				live := &programs[index]
				live.Evolution = def.Evolution
				live.EvolutionVersion = row.EvolutionVersion
				if def.Environments != nil {
					live.Environments = def.Environments
				}
			} else if !def.Builtin {
				programs = append(programs, def)
			} else {
				continue
			}
			if spec != nil {
				specs[def.ID] = spec
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	reg.mu.Lock()
	reg.programs = programs
	reg.buildSpecs = specs
	reg.mu.Unlock()
	reg.InvalidateResolutions()
	return nil
}
