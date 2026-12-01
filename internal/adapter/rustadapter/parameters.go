package rustadapter

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"rsi-platform/internal/adapter"
)

// 本文件实现 Rust 参数模型的值处理、校验与「参数 → 生效配置」的映射：
//
//	参数 ──┬─→ Cargo.toml [profile.release]（cargoProfile）
//	       ├─→ RUSTFLAGS（rustFlags，编译期代码生成）
//	       └─→ 运行时环境变量（runtimeEnvironment）
//
// 铁律：只映射「显式配置」的参数。未配置时保持 cargo/运行时默认值，
// 这样实验记录里的候选配置与实际生效配置一一对应，不会互相污染。

// safeFlagValueRe 校验放入 RUSTFLAGS 的自由文本，只允许字母数字与 +-_,. ：
// 这些值最终会拼进 `sh -c` 命令行（见 buildEnvPrefix），必须阻止命令注入。
var safeFlagValueRe = regexp.MustCompile(`^[A-Za-z0-9_+.,-]+$`)

// validateParameter 校验单个参数取值（未知键视为内部运行期配置，透传不校验）。
func validateParameter(name string, value interface{}) error {
	schema, ok := parameterIndex[name]
	if !ok {
		return nil
	}
	switch schema.Type {
	case "boolean":
		if _, ok := asBool(value); !ok {
			return fmt.Errorf("参数 %s 需要布尔值，实际 %v（%T）", name, value, value)
		}
	case "integer":
		n, ok := asInt(value)
		if !ok {
			return fmt.Errorf("参数 %s 需要整数，实际 %v（%T）", name, value, value)
		}
		if min, ok := asInt(schema.Minimum); ok && n < min {
			return fmt.Errorf("参数 %s 取值 %d 小于下界 %d", name, n, min)
		}
		if max, ok := asInt(schema.Maximum); ok && n > max {
			return fmt.Errorf("参数 %s 取值 %d 超过上界 %d", name, n, max)
		}
	case "enum":
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("参数 %s 需要字符串枚举值，实际 %v（%T）", name, value, value)
		}
		for _, candidate := range schema.Enum {
			if str == candidate {
				return nil
			}
		}
		return fmt.Errorf("参数 %s 取值 %q 不在候选 %v 内", name, str, schema.Enum)
	case "string":
		str, ok := value.(string)
		if !ok {
			return fmt.Errorf("参数 %s 需要字符串，实际 %v（%T）", name, value, value)
		}
		switch name {
		case ParamTargetCPU, ParamTargetFeatures:
			if trimmed := strings.TrimSpace(str); trimmed != "" && !safeFlagValueRe.MatchString(trimmed) {
				return fmt.Errorf("参数 %s 取值 %q 含非法字符（仅允许字母数字与 +-_,. ）", name, str)
			}
		}
	}
	return nil
}

// normalizeValue 把外部传入的宽松取值归一化为 Schema 类型（如 "true"→true、3.0→3）。
func normalizeValue(name string, value interface{}) interface{} {
	schema, ok := parameterIndex[name]
	if !ok {
		return value
	}
	switch schema.Type {
	case "boolean":
		if b, ok := asBool(value); ok {
			return b
		}
	case "integer":
		if n, ok := asInt(value); ok {
			return n
		}
	}
	return value
}

// asBool 把 bool / "true" / "1" / 1 归一化为 bool。
func asBool(v interface{}) (bool, bool) {
	switch t := v.(type) {
	case bool:
		return t, true
	case string:
		switch strings.ToLower(strings.TrimSpace(t)) {
		case "true", "1", "yes", "on":
			return true, true
		case "false", "0", "no", "off":
			return false, true
		}
	case float64:
		return t != 0, true
	case float32:
		return t != 0, true
	case int:
		return t != 0, true
	case int64:
		return t != 0, true
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n != 0, true
		}
	}
	return false, false
}

// asInt 把 int / float64 / json.Number / 数字字符串归一化为 int。
func asInt(v interface{}) (int, bool) {
	switch t := v.(type) {
	case int:
		return t, true
	case int32:
		return int(t), true
	case int64:
		return int(t), true
	case float64:
		return int(t), true
	case float32:
		return int(t), true
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return int(n), true
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(t)); err == nil {
			return n, true
		}
	}
	return 0, false
}

// lookupBool 读取布尔参数，返回 (值, 是否显式配置)。
func lookupBool(cfg map[string]interface{}, name string) (bool, bool) {
	if cfg == nil {
		return false, false
	}
	raw, ok := cfg[name]
	if !ok {
		return false, false
	}
	return asBool(raw)
}

// lookupInt 读取整数参数，返回 (值, 是否显式配置)。
func lookupInt(cfg map[string]interface{}, name string) (int, bool) {
	if cfg == nil {
		return 0, false
	}
	raw, ok := cfg[name]
	if !ok {
		return 0, false
	}
	return asInt(raw)
}

// lookupString 读取非空字符串参数，返回 (值, 是否显式配置)。
//
// "false"/"abort" 这类枚举值本身就是字符串，因此这里不做「真假」判断，
// 只把空白串视为「未配置」。
func lookupString(cfg map[string]interface{}, name string) (string, bool) {
	if cfg == nil {
		return "", false
	}
	raw, ok := cfg[name]
	if !ok {
		return "", false
	}
	s, ok := raw.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	return s, true
}

// configString 读取字符串参数，未配置时返回 def。
func configString(cfg map[string]interface{}, name, def string) string {
	if v, ok := lookupString(cfg, name); ok {
		return v
	}
	return def
}

// ---- 参数 → Cargo.toml [profile.release] ----

// cargoProfile 把参数映射为 [profile.release] 的键值（值已是合法 TOML 字面量）。
//
// 只包含「显式配置」的键：未配置时完全不碰 Cargo.toml（幂等且无副作用）。
func cargoProfile(cfg map[string]interface{}) map[string]string {
	out := make(map[string]string, 6)
	if cfg == nil {
		return out
	}
	if v, ok := lookupString(cfg, ParamOptLevel); ok {
		out["opt-level"] = tomlNumberOrString(v)
	}
	if v, ok := lookupString(cfg, ParamLTO); ok {
		switch v {
		case "false":
			out["lto"] = "false"
		case "true":
			out["lto"] = "true"
		default:
			out["lto"] = quoteTOML(v) // thin / fat
		}
	}
	if v, ok := lookupInt(cfg, ParamCodegenUnits); ok && v > 0 {
		out["codegen-units"] = strconv.Itoa(v)
	}
	if v, ok := lookupString(cfg, ParamPanic); ok {
		out["panic"] = quoteTOML(v)
	}
	if v, ok := lookupString(cfg, ParamStrip); ok {
		switch v {
		case "false":
			out["strip"] = "false"
		case "true":
			out["strip"] = "true"
		default:
			out["strip"] = quoteTOML(v) // debuginfo / symbols
		}
	}
	if v, ok := lookupBool(cfg, ParamIncremental); ok {
		out["incremental"] = strconv.FormatBool(v)
	}
	return out
}

// profileKeys 返回 managedProfileKeys 的稳定顺序（写 Cargo.toml 时保证输出确定）。
func profileKeys(profile map[string]string) []string {
	keys := make([]string, 0, len(profile))
	for k := range profile {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// tomlNumberOrString 输出 opt-level 的 TOML 字面量：
// 纯数字直接写 `3`，`s`/`z` 需要引号（TOML 字符串）。
func tomlNumberOrString(v string) string {
	if _, err := strconv.Atoi(v); err == nil {
		return v
	}
	return quoteTOML(v)
}

// quoteTOML 用双引号包裹字符串并转义内部引号/反斜杠。
func quoteTOML(s string) string {
	escaped := strings.ReplaceAll(s, `\`, `\\`)
	escaped = strings.ReplaceAll(escaped, `"`, `\"`)
	return `"` + escaped + `"`
}

// ---- 参数 → RUSTFLAGS ----

// rustFlags 生成构建期 RUSTFLAGS（空串表示不设置，保持 cargo 默认）。
//
// 注意：RUSTFLAGS 是「构建期」开关，改它必须重新 cargo build 才生效，
// 因此相关参数的 Scope 均声明为 build。
func rustFlags(cfg map[string]interface{}) string {
	if cfg == nil {
		return ""
	}
	parts := make([]string, 0, 2)
	if cpu, ok := lookupString(cfg, ParamTargetCPU); ok {
		parts = append(parts, "-C target-cpu="+cpu)
	}
	if features, ok := lookupString(cfg, ParamTargetFeatures); ok {
		parts = append(parts, "-C target-feature="+features)
	}
	return strings.Join(parts, " ")
}

// ---- 参数 → 运行时环境变量 ----

// runtimeEnvironment 把运行时参数映射为被测程序识别的环境变量（按字典序返回，保证确定性）。
func runtimeEnvironment(cfg map[string]interface{}) []string {
	if cfg == nil {
		return nil
	}
	env := make([]string, 0, 8)
	if v, ok := lookupInt(cfg, ParamRayonThreads); ok && v > 0 {
		env = append(env, "RAYON_NUM_THREADS="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamTokioWorkerThreads); ok && v > 0 {
		env = append(env, "TOKIO_WORKER_THREADS="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamMallocArenaMax); ok && v > 0 {
		env = append(env, "MALLOC_ARENA_MAX="+strconv.Itoa(v))
	}
	// 工作负载参数同时用环境变量传一份（命令行参数在 workloadArgs 中传），
	// 兼容只读环境变量的被测程序。
	if v, ok := lookupInt(cfg, ParamWorkers); ok {
		env = append(env, "RUST_DEMO_WORKERS="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamSize); ok {
		env = append(env, "RUST_DEMO_SIZE="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamIterations); ok {
		env = append(env, "RUST_DEMO_ITERATIONS="+strconv.Itoa(v))
	}
	sort.Strings(env)
	return env
}

// workloadArgs 组装传给被测程序的工作负载参数（与 go-demo/csharp-demo 同一套结构化协议）。
func workloadArgs(cfg map[string]interface{}, mode string) []string {
	args := []string{"--mode=" + mode}
	if v, ok := lookupInt(cfg, ParamWorkers); ok {
		args = append(args, "--workers="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamSize); ok {
		args = append(args, "--size="+strconv.Itoa(v))
	}
	if v, ok := lookupInt(cfg, ParamIterations); ok {
		args = append(args, "--iterations="+strconv.Itoa(v))
	}
	return args
}

// ---- 上下文助手 ----

// configOf 返回 ctx 的配置（ctx 为 nil 时返回 nil）。
func configOf(ctx *adapter.Context) map[string]interface{} {
	if ctx == nil {
		return nil
	}
	return ctx.Configuration
}

// cloneConfig 浅拷贝配置（值均为标量，浅拷贝足够；nil 返回 nil）。
func cloneConfig(src map[string]interface{}) map[string]interface{} {
	if src == nil {
		return nil
	}
	out := make(map[string]interface{}, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// buildDir 返回用户契约的源码目录（未指定则 WorkDir）。
func buildDir(ctx *adapter.Context) string {
	if ctx == nil {
		return ""
	}
	if ctx.Build != nil && strings.TrimSpace(ctx.Build.SourceDir) != "" {
		return filepath.Join(ctx.WorkDir, ctx.Build.SourceDir)
	}
	return ctx.WorkDir
}

// truncate 截断字符串用于错误信息（max<=0 或无需截断时原样返回）。
func truncate(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
