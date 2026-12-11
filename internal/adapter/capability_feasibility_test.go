package adapter

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// Explicit NONE is a complete declaration. With no other capability enabled,
// neither a cross-check nor a lifecycle/workload conflict can mask a missing check.
func declaredNoneProfile() CapabilityProfile {
	return CapabilityProfile{
		Build: BuildModeNone, Lifecycle: LifecycleModeNone, Params: ParamsModeNone,
		Config: ConfigModeNone, Source: SourceModeNone, Workload: WorkloadModeNone,
		Correctness: CorrectnessModeNone, Rollback: RollbackModeNone, Reconciliation: ReconciliationModeNone,
	}
}

func TestCapabilityFeasibility(t *testing.T) {
	valid := declaredNoneProfile()
	missing, invalid, explicit := valid, valid, valid
	missing.Config = ""
	invalid.Config = "file"
	explicit.Warmup = WarmupModeNone

	for _, tc := range []struct {
		name     string
		manifest *Manifest
		status   FeasibilityStatus
		reason   string
	}{
		{"no_manifest", nil, FeasibilityUnverified, "Manifest"},
		{"no_profile", &Manifest{}, FeasibilityUnverified, "CapabilityProfile"},
		{"one_missing", &Manifest{CapabilityProfile: &missing}, FeasibilityUnverified, "Config"},
		{"one_invalid", &Manifest{CapabilityProfile: &invalid}, FeasibilityUnverified, "Config"},
		{"inconsistent_manifest", &Manifest{Capabilities: []string{CapSourcePatch}, CapabilityProfile: &valid}, FeasibilityUnverified, "Source"},
		{"derived_warmup", &Manifest{CapabilityProfile: &valid}, FeasibilityVerified, "分级"},
		{"explicit_warmup", &Manifest{CapabilityProfile: &explicit}, FeasibilityVerified, "分级"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckCapabilityFeasibility(tc.manifest)
			if got.Status != tc.status || !strings.Contains(got.Reason, tc.reason) {
				t.Fatalf("got %+v, want %s with %q", got, tc.status, tc.reason)
			}
		})
	}
}

func TestCapabilityFeasibilityDimensions(t *testing.T) {
	// Each leaf corrupts just one field of a fresh, fully specified profile.
	check := func(t *testing.T, field string, set func(*CapabilityProfile, string), values ...string) {
		t.Helper()
		for _, value := range values {
			p := declaredNoneProfile()
			set(&p, value)
			got := CheckCapabilityFeasibility(&Manifest{CapabilityProfile: &p})
			if got.Status != FeasibilityUnverified || !strings.Contains(got.Reason, field) {
				t.Errorf("%s=%q: got %+v, want UNVERIFIED naming %s", field, value, got, field)
			}
		}
	}
	t.Run("Build", func(t *testing.T) {
		check(t, "Build", func(p *CapabilityProfile, v string) { p.Build = BuildMode(v) }, "", "INVALID")
	})
	t.Run("Lifecycle", func(t *testing.T) {
		check(t, "Lifecycle", func(p *CapabilityProfile, v string) { p.Lifecycle = LifecycleMode(v) }, "", "INVALID")
	})
	t.Run("Params", func(t *testing.T) {
		check(t, "Params", func(p *CapabilityProfile, v string) { p.Params = ParamsMode(v) }, "", "INVALID")
	})
	t.Run("Config", func(t *testing.T) {
		check(t, "Config", func(p *CapabilityProfile, v string) { p.Config = ConfigMode(v) }, "", "INVALID")
	})
	t.Run("Source", func(t *testing.T) {
		check(t, "Source", func(p *CapabilityProfile, v string) { p.Source = SourceMode(v) }, "", "INVALID")
	})
	t.Run("Workload", func(t *testing.T) {
		check(t, "Workload", func(p *CapabilityProfile, v string) { p.Workload = WorkloadMode(v) }, "", "INVALID")
	})
	t.Run("Correctness", func(t *testing.T) {
		check(t, "Correctness", func(p *CapabilityProfile, v string) { p.Correctness = CorrectnessMode(v) }, "", "INVALID")
	})
	t.Run("Rollback", func(t *testing.T) {
		check(t, "Rollback", func(p *CapabilityProfile, v string) { p.Rollback = RollbackMode(v) }, "", "INVALID")
	})
	t.Run("Reconciliation", func(t *testing.T) {
		check(t, "Reconciliation", func(p *CapabilityProfile, v string) { p.Reconciliation = ReconciliationMode(v) }, "", "INVALID")
	})
	t.Run("Warmup", func(t *testing.T) {
		check(t, "Warmup", func(p *CapabilityProfile, v string) { p.Warmup = WarmupMode(v) }, "INVALID")
	})
}

func TestCapabilityFeasibilityJSON(t *testing.T) {
	result := CheckCapabilityFeasibility(nil)
	raw, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]string
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"status": "UNVERIFIED", "reason": result.Reason}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("got %s, want %+v", raw, want)
	}
}
