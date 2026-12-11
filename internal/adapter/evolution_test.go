package adapter

import (
	"strings"
	"testing"
)

// testContract 返回一份合法的 L2 声明（T3：PARAMETER/CONFIG/SOURCE）。
func testContract() EvolutionContract {
	c := EvolutionContract{
		Version:            1,
		Declared:           true,
		MaxLevel:           LevelL2,
		Scopes:             []string{"runtime", "env"},
		AllowedChangeTypes: []string{"PARAMETER", "CONFIG", "SOURCE"},
		ForbiddenTargets:   []ForbiddenTarget{{Kind: TargetParam, Value: "forbidden_param"}},
		VerificationByLevel: map[string]string{
			"L1": "verification.l1.default",
			"L2": "verification.l2.source",
		},
		ApprovalLevel: "create_program",
	}
	c.Hash = ContractHash(c)
	return c
}

func frozen(c EvolutionContract) FrozenContract {
	return FrozenContract{Version: c.Version, Hash: ContractHash(c), Body: c}
}

func testFacts() AdmissionFacts {
	return AdmissionFacts{
		Kind:          ChangeParameter,
		Level:         LevelL1,
		TouchedScopes: []string{"runtime"},
		Targets:       []ForbiddenTarget{{Kind: TargetParam, Value: "workers"}},
	}
}

func bind(req AdmissionRequest) AdmissionRequest {
	req.Binding = PayloadBinding{
		ContractHash: req.Contract.Hash,
		FactsHash:    FactsHash(req.Facts),
		PayloadHash:  "payload-hash",
		Writes:       req.Facts.Targets,
	}
	return req
}

func validRequest(stage AdmissionStage) AdmissionRequest {
	req := AdmissionRequest{Contract: frozen(testContract()), Facts: testFacts(), Stage: stage}
	return bind(req)
}

func setContract(req AdmissionRequest, c EvolutionContract) AdmissionRequest {
	req.Contract = frozen(c)
	return bind(req)
}

func TestAdmitCandidateTable(t *testing.T) {
	tests := []struct {
		name       string
		mutate     func(AdmissionRequest) AdmissionRequest
		want       AdmissionVerdict
		wantCode   string
		wantReason []string
	}{
		{
			name:   "pass_g2",
			mutate: func(r AdmissionRequest) AdmissionRequest { return r },
			want:   VerdictPass,
		},
		{
			name:   "pass_g3",
			mutate: func(r AdmissionRequest) AdmissionRequest { r.Stage = StageExecution; return bind(r) },
			want:   VerdictPass,
		},
		{
			name:     "stage_missing",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Stage = ""; return r },
			want:     VerdictInvalid,
			wantCode: CodeStageMissing,
		},
		{
			name:     "contract_hash_mismatch",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Contract.Hash = "bad"; return r },
			want:     VerdictInvalid,
			wantCode: CodeDeclarationInvalid,
		},
		{
			name:     "kind_unknown",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Facts.Kind = "NOPE"; return bind(r) },
			want:     VerdictInvalid,
			wantCode: CodeKindUnknown,
		},
		{
			name:     "level_unknown",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Facts.Level = "L9"; return bind(r) },
			want:     VerdictInvalid,
			wantCode: CodeLevelUnknown,
		},
		{
			name:     "facts_incomplete_scopes",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Facts.TouchedScopes = nil; return bind(r) },
			want:     VerdictInvalid,
			wantCode: CodeFactsIncomplete,
		},
		{
			name:     "facts_incomplete_targets",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Facts.Targets = nil; return bind(r) },
			want:     VerdictInvalid,
			wantCode: CodeFactsIncomplete,
		},
		{
			name:     "facts_incomplete_writes",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Binding.Writes = nil; return r },
			want:     VerdictInvalid,
			wantCode: CodeFactsIncomplete,
		},
		{
			name:       "level_above_ceiling",
			mutate:     func(r AdmissionRequest) AdmissionRequest { r.Facts.Level = LevelL3; return bind(r) },
			want:       VerdictRejected,
			wantCode:   CodeLevelAboveCeiling,
			wantReason: []string{"L3", "L2"},
		},
		{
			name:     "kind_not_allowed",
			mutate:   func(r AdmissionRequest) AdmissionRequest { r.Facts.Kind = ChangeRuntime; return bind(r) },
			want:     VerdictRejected,
			wantCode: CodeKindNotAllowed,
		},
		{
			name: "scope_not_allowed",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Facts.TouchedScopes = []string{"runtime", "jvm"}
				return bind(r)
			},
			want:       VerdictRejected,
			wantCode:   CodeScopeNotAllowed,
			wantReason: []string{"jvm"},
		},
		{
			name: "forbidden_param",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Facts.Targets = []ForbiddenTarget{{Kind: TargetParam, Value: "forbidden_param"}}
				return bind(r)
			},
			want:       VerdictRejected,
			wantCode:   CodeForbiddenTarget,
			wantReason: []string{"forbidden_param"},
		},
		{
			name: "forbidden_path_prefix",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				c := r.Contract.Body
				c.ForbiddenTargets = []ForbiddenTarget{{Kind: TargetPath, Value: "src"}}
				r = setContract(r, c)
				r.Facts.Targets = []ForbiddenTarget{{Kind: TargetPath, Value: "src/a.go"}}
				return bind(r)
			},
			want:     VerdictRejected,
			wantCode: CodeForbiddenTarget,
		},
		{
			name: "binding_contract_hash_mismatch",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Stage = StageExecution
				r.Binding.ContractHash = "bad"
				return r
			},
			want:     VerdictRejected,
			wantCode: CodeBindingMismatch,
		},
		{
			name: "binding_facts_hash_mismatch",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Stage = StageExecution
				r.Binding.FactsHash = "bad"
				return r
			},
			want:     VerdictRejected,
			wantCode: CodeBindingMismatch,
		},
		{
			name: "binding_writes_mismatch",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Stage = StageExecution
				r.Binding.Writes = []ForbiddenTarget{{Kind: TargetParam, Value: "other"}}
				return r
			},
			want:     VerdictRejected,
			wantCode: CodeBindingMismatch,
		},
		{
			name: "g1_branch_empty_facts_pass",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Stage = StageBranch
				r.Facts = AdmissionFacts{Kind: ChangeParameter}
				r.Binding = PayloadBinding{}
				return r
			},
			want: VerdictPass,
		},
		{
			name: "g1_above_ceiling",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				r.Stage = StageBranch
				r.Facts.Level = LevelL3
				r.Binding = PayloadBinding{}
				return r
			},
			want:     VerdictRejected,
			wantCode: CodeLevelAboveCeiling,
		},
		{
			name: "undeclared_scope_skip",
			mutate: func(r AdmissionRequest) AdmissionRequest {
				return setContract(r, ConservativeDefaultContract())
			},
			want: VerdictPass,
		},
	}

	if len(tests) < 18 {
		t.Fatalf("T1 表驱动行数不足：%d < 18", len(tests))
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := tc.mutate(validRequest(StagePrescreen))
			got := AdmitCandidate(req)
			if got.Verdict != tc.want {
				t.Fatalf("verdict=%s want %s (code=%s wantCode=%s reason=%q)", got.Verdict, tc.want, got.Code, tc.wantCode, got.Reason)
			}
			if tc.wantCode != "" {
				if got.Code != tc.wantCode {
					t.Fatalf("code=%q want %q (reason=%q)", got.Code, tc.wantCode, got.Reason)
				}
				for _, want := range tc.wantReason {
					if !strings.Contains(got.Reason, want) {
						t.Fatalf("reason=%q 不含 %q（T28：reason 必须带自己触发的数量/元素）", got.Reason, want)
					}
				}
			}
		})
	}
}

func TestUndeclaredFallsBackToL1Conservative(t *testing.T) {
	t.Run("scope_checked", func(t *testing.T) {
		req := validRequest(StagePrescreen)
		req = setContract(req, ConservativeDefaultContract())
		req.Facts.TouchedScopes = []string{"runtime"}
		req = bind(req)
		got := AdmitCandidate(req)
		if got.Verdict != VerdictPass {
			t.Fatalf("未声明契约应跳过 ⑦/⑧，got verdict=%s code=%s reason=%q", got.Verdict, got.Code, got.Reason)
		}
		if got.Declared {
			t.Fatalf("未声明契约的 Declared 必须回传 false")
		}
	})

	t.Run("branch_stage_undeclared_not_incomplete", func(t *testing.T) {
		req := validRequest(StageBranch)
		req = setContract(req, ConservativeDefaultContract())
		req.Facts = AdmissionFacts{Kind: ChangeParameter}
		req.Binding = PayloadBinding{}
		got := AdmitCandidate(req)
		if got.Verdict == VerdictInvalid && got.Code == CodeFactsIncomplete {
			t.Fatalf("G1 不执行 ④：未声明契约 + 空事实不得判 FACTS_INCOMPLETE，got %s/%s", got.Verdict, got.Code)
		}
		if got.Code == CodeFactsIncomplete {
			t.Fatalf("G1 不执行 ④：code 不得为 FACTS_INCOMPLETE")
		}
	})

	t.Run("level_above_l1_rejected", func(t *testing.T) {
		req := validRequest(StagePrescreen)
		req = setContract(req, ConservativeDefaultContract())
		req.Facts.Level = LevelL2
		req = bind(req)
		got := AdmitCandidate(req)
		if got.Verdict != VerdictRejected || got.Code != CodeLevelAboveCeiling {
			t.Fatalf("未声明契约的 L1 保守上限必须拒绝 L2，got verdict=%s code=%s", got.Verdict, got.Code)
		}
	})
}

func TestDeclaredButIncompleteIsInvalid(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*EvolutionContract)
	}{
		{"maxlevel_invalid", func(c *EvolutionContract) { c.MaxLevel = "L9" }},
		{"allowed_empty", func(c *EvolutionContract) { c.AllowedChangeTypes = nil }},
		{"allowed_invalid", func(c *EvolutionContract) { c.AllowedChangeTypes = []string{"NOPE"} }},
		{"scopes_empty", func(c *EvolutionContract) { c.Scopes = nil }},
		{"scopes_invalid", func(c *EvolutionContract) { c.Scopes = []string{"nope"} }},
		{"verification_missing_maxlevel", func(c *EvolutionContract) { delete(c.VerificationByLevel, "L2") }},
		{"approval_invalid", func(c *EvolutionContract) { c.ApprovalLevel = "nope" }},
		{"forbidden_kind_invalid", func(c *EvolutionContract) {
			c.ForbiddenTargets = []ForbiddenTarget{{Kind: "NOPE", Value: "x"}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testContract()
			tc.mutate(&c)
			req := validRequest(StagePrescreen)
			req = setContract(req, c)
			got := AdmitCandidate(req)
			if got.Verdict != VerdictInvalid || got.Code != CodeDeclarationInvalid {
				t.Fatalf("残缺声明必须 INVALID/DECLARATION_INVALID，got verdict=%s code=%s reason=%q", got.Verdict, got.Code, got.Reason)
			}
		})
	}
}

func TestContractMapRoundTripPrecision(t *testing.T) {
	c := testContract()
	// 2^53 + 1：float64 不能精确表示；FromMap 必须走 json.Number / int64 精确转换。
	c.Version = 9007199254740993
	m, err := evolutionContractToMap(c)
	if err != nil {
		t.Fatalf("ToMap: %v", err)
	}
	got, err := evolutionContractFromMap(m)
	if err != nil {
		t.Fatalf("FromMap: %v", err)
	}
	if got.Version != c.Version {
		t.Fatalf("Version 精度丢失：got %d want %d（M-AU 必须能红）", got.Version, c.Version)
	}
	if ContractHash(got) != ContractHash(c) {
		t.Fatalf("往返后 canonical Hash 变化")
	}
}

func TestAdmissionIsDeterministicUnderShuffle(t *testing.T) {
	// 两个都不被允许的 scope：排序后首个是 dynamic；不排序时首个取决于输入顺序。
	base := validRequest(StagePrescreen)
	base.Facts.TouchedScopes = []string{"jvm", "dynamic"}
	base = bind(base)

	a := base
	a.Facts.TouchedScopes = []string{"jvm", "dynamic"}

	b := base
	b.Facts.TouchedScopes = []string{"dynamic", "jvm"}
	b = bind(b)

	ga := AdmitCandidate(a)
	gb := AdmitCandidate(b)
	if ga.Reason != gb.Reason {
		t.Fatalf("乱序输入的 reason 不一致：%q vs %q（M-P 必须能红）", ga.Reason, gb.Reason)
	}
	if FactsHash(a.Facts) != FactsHash(b.Facts) {
		t.Fatalf("乱序输入的 FactsHash 不一致")
	}
	if ContractHash(a.Contract.Body) != ContractHash(b.Contract.Body) {
		t.Fatalf("同一契约的 ContractHash 不一致")
	}

	t.Run("target_kind_rules", func(t *testing.T) {
		cases := []struct {
			kind      TargetKind
			forbidden string
			target    string
		}{
			{TargetParam, "workers", "Workers"},
			{TargetPath, "src", "src/main.go"},
			{TargetModule, "scheduler", "Scheduler"},
			{TargetTopology, "primary", "Primary"},
		}
		for _, tc := range cases {
			req := validRequest(StagePrescreen)
			c := req.Contract.Body
			c.ForbiddenTargets = []ForbiddenTarget{{Kind: tc.kind, Value: tc.forbidden}}
			req.Facts.Targets = []ForbiddenTarget{{Kind: tc.kind, Value: tc.target}}
			req = setContract(req, c)
			got := AdmitCandidate(req)
			if got.Verdict != VerdictRejected || got.Code != CodeForbiddenTarget {
				t.Errorf("%s=%q 命中禁止目标 %q：期望 REJECTED/FORBIDDEN_TARGET，得到 %s/%s (%s)",
					tc.kind, tc.target, tc.forbidden, got.Verdict, got.Code, got.Reason)
			}
		}
	})
}
