package contract

import (
	"errors"
	"strings"
	"testing"

	"rsi-platform/internal/rbac"
)

func TestLifecycleTransitions(t *testing.T) {
	person := Actor{Kind: Human, ID: "owner", Role: rbac.RoleProjectOwner, Org: "org"}
	platform := Actor{Kind: Platform, ID: "validator", Role: "PLATFORM", Org: "org"}
	agent := Actor{Kind: Agent, ID: "writer", Role: "AGENT", Org: "org"}
	ops := []struct {
		op    Action
		actor Actor
	}{
		{Create, person}, {EditDraft, person}, {Validate, platform}, {SubmitApproval, platform}, {Approve, person},
		{Reject, person}, {Unfreeze, person}, {Regenerate, platform}, {Regenerated, agent},
	}
	allowed := map[FreezeState]map[Action]FreezeState{
		"":              {Create: Draft},
		Draft:           {EditDraft: Draft, Validate: Validated},
		Validated:       {SubmitApproval: PendingApproval},
		PendingApproval: {Approve: Frozen, Reject: Draft},
		Frozen:          {Unfreeze: Unfrozen},
		Unfrozen:        {Regenerate: Regenerating},
		Regenerating:    {Regenerated: Draft, Validate: Validated},
	}
	for _, from := range []FreezeState{"", Draft, Validated, PendingApproval, Frozen, Unfrozen, Regenerating, "UNKNOWN"} {
		for _, tc := range ops {
			t.Run(string(from)+"/"+string(tc.op), func(t *testing.T) {
				got, err := NextState(from, tc.op, tc.actor)
				if want, ok := allowed[from][tc.op]; ok {
					if err != nil || got != want {
						t.Fatalf("got %q, %v; want %q", got, err, want)
					}
					return
				}
				wantErr := InvalidTransition
				if from == Frozen {
					wantErr = Immutable
				}
				if got != "" || !errors.Is(err, wantErr) {
					t.Fatalf("got %q, %v; want %v", got, err, wantErr)
				}
			})
		}
	}
}

func TestUnfreezeAuthority(t *testing.T) {
	for _, kind := range []ActorKind{Human, Platform, Agent, Model, "TASK", "META_OPTIMIZER", ""} {
		for _, role := range []string{rbac.RoleProjectOwner, rbac.RoleOrgAdmin, rbac.RoleApprover, rbac.RoleDeveloper, string(kind)} {
			t.Run(string(kind)+"/"+role, func(t *testing.T) {
				_, err := NextState(Frozen, Unfreeze, Actor{kind, "subject", role, "org"})
				want := kind == Human && (role == rbac.RoleProjectOwner || role == rbac.RoleOrgAdmin)
				if (err == nil) != want || (!want && !errors.Is(err, UnfreezeForbidden)) {
					t.Fatalf("want authorized=%v, got %v", want, err)
				}
			})
		}
	}
}

func TestContractServiceAuthority(t *testing.T) {
	allowed := map[ActorKind]map[Action]bool{
		Platform: {Read: true, Reference: true, Create: true, EditDraft: true, Validate: true, SubmitApproval: true, Regenerate: true, Regenerated: true},
		Agent:    {Read: true, Reference: true, Create: true, EditDraft: true, Regenerated: true},
		Model:    {Read: true, Reference: true, Create: true, EditDraft: true, Regenerated: true},
		Task:     {Reference: true},
	}
	for _, kind := range []ActorKind{Platform, Agent, Model, "TASK", "META_OPTIMIZER"} {
		for _, op := range []Action{Read, Reference, Create, EditDraft, Validate, SubmitApproval, Approve, Reject, Unfreeze, Regenerate, Regenerated} {
			actor := Actor{Kind: kind, Role: string(kind), ID: "component", Org: "org"}
			if err := actor.Authorize(op); (err == nil) != allowed[kind][op] {
				t.Errorf("%s %s: %v", kind, op, err)
			}
		}
	}
	for _, a := range []Actor{
		{Kind: Human, Role: rbac.RoleOrgAdmin, Org: "org"},
		{Kind: Human, Role: rbac.RoleOrgAdmin, ID: "user"},
		{Kind: Platform, Role: rbac.RoleProjectOwner, Org: "org", ID: "machine"},
	} {
		if err := a.Authorize(Read); !errors.Is(err, Forbidden) {
			t.Errorf("invalid identity accepted: %+v: %v", a, err)
		}
	}
}

func TestContractUnfreezeReason(t *testing.T) {
	for _, tc := range []struct {
		name, category, text string
		ok                   bool
	}{
		{"empty", "SOURCE_CHANGED", "", false},
		{"nine", "DEPENDENCY_CHANGED", strings.Repeat("界", 9), false},
		{"ten", "SOURCE_CHANGED", strings.Repeat("界", 10), true},
		{"five_hundred", "VALIDATION_DEFECT", strings.Repeat("界", 500), true},
		{"too_long", "SOURCE_CHANGED", strings.Repeat("界", 501), false},
		{"whitespace", "SOURCE_CHANGED", strings.Repeat("　", 40), false},
		{"punctuation", "ROLLBACK_REQUIRED", strings.Repeat("。！", 20), false},
		{"variation_selectors", "SOURCE_CHANGED", strings.Repeat("\ufe0f", 10), false},
		{"combining_only", "SOURCE_CHANGED", strings.Repeat("\u0301", 10), false},
		{"base_with_combining", "SOURCE_CHANGED", strings.Repeat("e\u0301", 10), true},
		{"other_short", "OTHER", strings.Repeat("因", 29), false},
		{"other_minimum", "OTHER", strings.Repeat("因", 30), true},
		{"trim_before_count", "ROLLBACK_REQUIRED", " " + strings.Repeat("变", 9) + "　", false},
		{"unknown_category", "REQUEST", strings.Repeat("因", 40), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := (UnfreezeReason{tc.category, tc.text}).Check()
			if (err == nil) != tc.ok || (!tc.ok && !errors.Is(err, UnfreezeReasonInvalid)) {
				t.Fatalf("reason: %v", err)
			}
		})
	}
}

func TestContractVersionAndReference(t *testing.T) {
	for start, want := range map[string]string{"1.0.0": "1.0.1", "2.9.9": "2.9.10"} {
		if got, err := NextPatch(start); err != nil || got != want {
			t.Fatalf("patch(%s) = %q, %v", start, got, err)
		}
	}
	for _, bad := range []string{"1.0", "1.0.", "1.0.-1", "1.0.+1", "01.0.0", "1.0.0-beta", "1.2.3.4", "1.0.9223372036854775807"} {
		if _, err := NextPatch(bad); !errors.Is(err, InvalidRequest) {
			t.Errorf("patch(%q): %v", bad, err)
		}
	}
	ref := ContractReference{"c", "1.0.0", "digest"}
	for _, tc := range []struct {
		id, version, hash string
		state             FreezeState
		want              error
	}{
		{"c", "1.0.0", "digest", Frozen, nil},
		{"d", "1.0.0", "digest", Frozen, NotFound},
		{"c", "1.0.1", "digest", Frozen, NotFound},
		{"c", "1.0.0", "old", Frozen, HashMismatch},
		{"c", "1.0.0", "digest", Unfrozen, InvalidTransition},
	} {
		if err := ref.Check(tc.id, tc.version, tc.hash, tc.state); !errors.Is(err, tc.want) {
			t.Errorf("reference %+v: %v", tc, err)
		}
	}
}
