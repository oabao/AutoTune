package e2e

import (
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/controlplane"
)

func TestBuiltinProgramCapabilityFeasibility(t *testing.T) {
	adapters := adapter.NewRegistry()
	instances := bootstrap.Instances()
	if len(instances) != 10 {
		t.Fatalf("adapter instances=%d, want 10", len(instances))
	}
	for _, a := range instances {
		m := a.Describe()
		if m == nil || m.CapabilityProfile == nil {
			t.Fatalf("%T has no capability profile", a)
		}
		if err := m.CapabilityProfile.Validate(); err != nil {
			t.Fatalf("%s: %v", m.AdapterID, err)
		}
		if err := adapter.ValidateAdapterCapabilities(a); err != nil {
			t.Fatalf("%s: %v", m.AdapterID, err)
		}
		if err := adapters.Register(a); err != nil {
			t.Fatal(err)
		}
	}

	reg := controlplane.NewRegistryWithAdapters("", "", adapters, bootstrap.Programs()...)
	programs := reg.Programs()
	seen := make(map[string]bool)
	for _, p := range programs {
		seen[p.ID] = true
		t.Run(p.ID, func(t *testing.T) {
			res, err := reg.Resolve(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Primary.Describe().AdapterID; got != p.AdapterID {
				t.Fatalf("primary=%q, program declares %q", got, p.AdapterID)
			}
			if got := reg.CapabilityFeasibility(p.ID); got.Status != adapter.FeasibilityVerified || got.Reason == "" {
				t.Fatalf("program %s, primary %s: %+v", p.ID, p.AdapterID, got)
			}
		})
	}
	if len(programs) != 11 || len(seen) != 11 {
		t.Fatalf("programs=%d, unique=%d, want 11/11", len(programs), len(seen))
	}
	for _, id := range expectedProgramIDs() {
		if !seen[id] {
			t.Errorf("missing program %q", id)
		}
	}
}
