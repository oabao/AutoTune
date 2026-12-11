package adapter

// FeasibilityStatus describes the adapter declaration shown on the contract page.
type FeasibilityStatus string

const (
	FeasibilityVerified   FeasibilityStatus = "VERIFIED"
	FeasibilityUnverified FeasibilityStatus = "UNVERIFIED"
)

// CapabilityFeasibility is the read-side projection of a capability declaration.
type CapabilityFeasibility struct {
	// Status → 消费点：契约页能力徽标、假设变更类型校验。
	Status FeasibilityStatus `json:"status"`
	// Reason → 消费点：契约页展示后端原因、假设校验返回缺失的维度。
	Reason string `json:"reason"`
}

// CheckCapabilityFeasibility requires explicit grades even where a legacy
// manifest or an Effective accessor would interpret an omitted grade as NONE.
func CheckCapabilityFeasibility(m *Manifest) CapabilityFeasibility {
	if m == nil {
		return CapabilityFeasibility{FeasibilityUnverified, "缺少 Adapter Manifest"}
	}
	p := m.CapabilityProfile
	if p == nil {
		return CapabilityFeasibility{FeasibilityUnverified, "未声明 CapabilityProfile"}
	}
	for _, field := range [...]struct{ name, value string }{
		{"Build", string(p.Build)},
		{"Lifecycle", string(p.Lifecycle)},
		{"Params", string(p.Params)},
		{"Config", string(p.Config)},
		{"Source", string(p.Source)},
		{"Workload", string(p.Workload)},
		{"Correctness", string(p.Correctness)},
		{"Rollback", string(p.Rollback)},
		{"Reconciliation", string(p.Reconciliation)},
	} {
		if field.value == "" {
			return CapabilityFeasibility{FeasibilityUnverified, field.name + " 未声明"}
		}
	}
	// ValidateCapabilityProfile checks each enum, including the raw optional
	// Warmup, the lifecycle/workload combination and the legacy manifest claims.
	if err := ValidateCapabilityProfile(m); err != nil {
		return CapabilityFeasibility{FeasibilityUnverified, err.Error()}
	}
	return CapabilityFeasibility{FeasibilityVerified, "Adapter 能力分级声明完整且一致"}
}
