package optimizer

import (
	"strings"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/knowledge"
)

// ProgramInfo 是目标程序的统一分析结果（D02 §4 Program Model 的 MVP 子集）。
type ProgramInfo struct {
	version    string
	domain     string
	ProgramID  string                    `json:"program_id"`
	Language   string                    `json:"language"`
	Module     string                    `json:"module"`
	GoVersion  string                    `json:"go_version,omitempty"`
	Parameters []adapter.ParameterSchema `json:"parameters"`
}

// AnalyzeProgram 通过 Adapter 采集程序信息（D07 §3.3 来源一：Adapter 真实发现）。
//
// 复用 Adapter 的 Discover / Inspect / DiscoverParameters，不做源码静态分析（L3 能力后续）。
func AnalyzeProgram(a adapter.Adapter, ctx *adapter.Context) (*ProgramInfo, error) {
	info := &ProgramInfo{ProgramID: ctx.ProgramID, version: strings.TrimSpace(ctx.ProgramVersion)}

	if r, err := a.Discover(ctx); err == nil && r.Status == adapter.StatusSuccess {
		info.Language = strOf(r.Data["language"])
		info.Module = strOf(r.Data["module"])
		info.domain = strings.TrimSpace(strOf(r.Data["domain"]))
		if info.Language == "" && info.domain != "" {
			if manifest := a.Describe(); manifest != nil {
				info.Language = manifest.Language
			}
		}
		version := strings.TrimSpace(strOf(r.Data["version"]))
		if info.version == "" {
			info.version = version
		} else if version != "" && version != info.version {
			info.version = ""
		}
	}
	if r, err := a.Inspect(ctx); err == nil && r.Status == adapter.StatusSuccess {
		if m := strOf(r.Data["module"]); m != "" {
			info.Module = m
		}
		info.GoVersion = strOf(r.Data["go_version"])
	}
	if r, err := a.DiscoverParameters(ctx); err == nil && r.Status == adapter.StatusSuccess {
		info.Parameters = r.Parameters
	}
	return info, nil
}

// PriorContext captures the effective search surface after BuildSpace filters
// unsupported parameters. The environment kind follows the SDK's local default.
func (p *ProgramInfo) PriorContext(ctx *adapter.Context, space *SearchSpace) knowledge.PriorContext {
	runtime := string(adapter.EnvLocal)
	if env := ctx.RuntimeEnvironment(); env != nil && env.Kind != "" {
		runtime = string(env.Kind)
	}
	c := knowledge.PriorContext{
		ProgramID: p.ProgramID, Version: p.version, Language: p.Language,
		Domain: p.domain, Runtime: runtime,
	}
	for _, param := range space.Parameters {
		c.Parameters = append(c.Parameters, param.Name)
	}
	return c
}

func strOf(v interface{}) string {
	s, _ := v.(string)
	return s
}
