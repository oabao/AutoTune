package controlplane

import (
	"fmt"

	"rsi-platform/internal/adapter"
)

// Resolution 是「程序接入单元」：语言 Adapter × 领域 Adapter 的组合解析结果。
type Resolution struct {
	ProgramID       string
	Language        *adapter.Manifest // 语言 Adapter Manifest（可能 nil）
	Domain          *adapter.Manifest // 领域 Adapter Manifest（可能 nil）
	LanguageAdapter adapter.Adapter   // 语言 Adapter 实例
	DomainAdapter   adapter.Adapter   // 领域 Adapter 实例（可能 nil）
	Primary         adapter.Adapter   // 生命周期主实现（domain 优先，否则 language）
}

// Resolve 解析程序的接入单元（带缓存，复用连接池/领域状态）。
func (r *Registry) Resolve(programID string) (*Resolution, error) {
	r.resolveMu.Lock()
	defer r.resolveMu.Unlock()
	if res, ok := r.resolutions[programID]; ok {
		return res, nil
	}

	p := r.find(programID)
	if p == nil {
		return nil, fmt.Errorf("未知程序: %s", programID)
	}
	res := &Resolution{ProgramID: programID}

	lang := adapter.CanonicalLanguage(p.Language)
	la, lm, err := r.registry.ResolveLanguage(lang)
	if err != nil {
		return nil, fmt.Errorf("解析语言适配器失败 (%s): %w", programID, err)
	}
	res.Language = lm
	res.LanguageAdapter = la
	res.Primary = la

	if p.DomainAdapter != "" {
		da, dm, derr := r.registry.ResolveDomainByID(p.DomainAdapter)
		if derr != nil {
			return nil, fmt.Errorf("解析领域适配器失败 (%s): %w", programID, derr)
		}
		res.Domain = dm
		res.DomainAdapter = da
		res.Primary = da // 领域优先
	}

	r.resolutions[programID] = res
	return res, nil
}

// InvalidateResolutions 清空 Resolve 缓存；Adapter 状态变更后由调用方触发。
//
// 一个 Adapter 状态变化会同时影响多个程序（如停用 cpp-adapter 影响 cpp-demo 与其它 C++ 程序），
// 且缓存 map 极小（≤6 项），故全量清空最简单可靠，不做按 key 精准失效。
func (r *Registry) InvalidateResolutions() {
	r.resolveMu.Lock()
	defer r.resolveMu.Unlock()
	r.resolutions = make(map[string]*Resolution)
}

// Adapter 返回程序生命周期主 Adapter（不再 switch；domain 优先，否则 language）。
func (r *Registry) Adapter(programID string) adapter.Adapter {
	res, err := r.Resolve(programID)
	if err != nil || res == nil {
		return nil
	}
	return res.Primary
}

// CapabilityFeasibility projects the primary adapter selected for this program.
func (r *Registry) CapabilityFeasibility(programID string) adapter.CapabilityFeasibility {
	res, err := r.Resolve(programID)
	if err != nil {
		return adapter.CapabilityFeasibility{Status: adapter.FeasibilityUnverified, Reason: "无法解析主 Adapter：" + err.Error()}
	}
	return adapter.CheckCapabilityFeasibility(res.Primary.Describe())
}
