package e2e

import (
	"sort"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/bootstrap"
	"rsi-platform/internal/controlplane"
)

// expectedProgramIDs 是 §4 Q7 表的 11 个内置程序 ID（9 demo + 2 领域）。
func expectedProgramIDs() []string {
	return []string{
		"go-demo", "py-demo", "cpp-demo", "java-demo", "csharp-demo",
		"js-demo", "js-serve-demo", "rust-demo", "php-demo",
		"starrocks", "pulsar",
	}
}

func newDeclarationRegistry() *controlplane.Registry {
	return controlplane.NewRegistryWithAdapters("", "/usr/local/bin/rsi-demo", nil, bootstrap.Programs()...)
}

func TestEveryRegisteredProgramDeclaresContract(t *testing.T) {
	reg := newDeclarationRegistry()
	programs := reg.Programs()

	t.Run("id_set_identity", func(t *testing.T) {
		got := make([]string, 0, len(programs))
		for _, p := range programs {
			got = append(got, p.ID)
		}
		sort.Strings(got)
		want := append([]string(nil), expectedProgramIDs()...)
		sort.Strings(want)
		if len(got) != 11 {
			t.Fatalf("unique=%d want 11", len(got))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("ID 集合不一致：got[%d]=%q want[%d]=%q", i, got[i], i, want[i])
			}
		}
	})

	t.Run("five_field_legality", func(t *testing.T) {
		for _, p := range programs {
			c, ok := reg.GetEvolutionContract(p.ID)
			if !ok {
				t.Fatalf("程序 %s 没有 EvolutionContract", p.ID)
			}
			if !c.Declared {
				t.Fatalf("内置程序 %s 必须显式 Declared=true", p.ID)
			}
			if err := adapter.ValidateDeclaration(c); err != nil {
				t.Fatalf("程序 %s 声明非法: %v", p.ID, err)
			}
		}
	})

	t.Run("legal_facts_pass", func(t *testing.T) {
		for _, p := range programs {
			c, ok := reg.GetEvolutionContract(p.ID)
			if !ok {
				t.Fatalf("程序 %s 没有 EvolutionContract", p.ID)
			}
			if len(c.Scopes) == 0 {
				t.Fatalf("程序 %s 的 Scopes 为空，无法构造合法候选", p.ID)
			}
			facts := adapter.AdmissionFacts{
				Kind:          adapter.ChangeParameter,
				Level:         c.MaxLevel,
				TouchedScopes: []string{c.Scopes[0]},
				Targets:       []adapter.ForbiddenTarget{{Kind: adapter.TargetParam, Value: "workers"}},
			}
			req := adapter.AdmissionRequest{
				Contract: adapter.FrozenContract{
					Version: c.Version,
					Hash:    adapter.ContractHash(c),
					Body:    c,
				},
				Facts: facts,
				Binding: adapter.PayloadBinding{
					ContractHash: adapter.ContractHash(c),
					FactsHash:    adapter.FactsHash(facts),
					PayloadHash:  "test-payload",
					Writes:       facts.Targets,
				},
				Stage: adapter.StagePrescreen,
			}
			got := adapter.AdmitCandidate(req)
			if got.Verdict != adapter.VerdictPass {
				t.Fatalf("程序 %s 的合法候选应 PASS，got %s/%s reason=%q", p.ID, got.Verdict, got.Code, got.Reason)
			}
		}
	})
}

func TestGetEvolutionContractReturnsCopy(t *testing.T) {
	reg := newDeclarationRegistry()
	first, ok := reg.GetEvolutionContract("go-demo")
	if !ok {
		t.Fatal("go-demo 没有 EvolutionContract")
	}
	if len(first.Scopes) == 0 {
		t.Fatal("go-demo Scopes 不应为空")
	}
	first.Scopes[0] = "MUTATED"
	first.VerificationByLevel["L2"] = "MUTATED"

	second, ok := reg.GetEvolutionContract("go-demo")
	if !ok {
		t.Fatal("go-demo 第二次读取失败")
	}
	if second.Scopes[0] == "MUTATED" {
		t.Fatal("GetEvolutionContract 返回了共享切片，契约可被调用方改坏")
	}
	if second.VerificationByLevel["L2"] == "MUTATED" {
		t.Fatal("GetEvolutionContract 返回了共享 map，契约可被调用方改坏")
	}
}
