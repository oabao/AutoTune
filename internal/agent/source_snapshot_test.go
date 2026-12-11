package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rsi-platform/internal/adapter"
)

func TestSourceBindingCoversWholeWorktree(t *testing.T) {
	root := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	const original = "package p\nfunc f() int { return 1 }\n"
	write("target.go", original)
	write("removed", "old")
	write("other", "unchanged")
	before, err := snapshotSource(root)
	if err != nil {
		t.Fatal(err)
	}
	write("target.go", "package p\nfunc f() int { return 2 }\n")
	write("added", "new")
	write("other", "changed")
	if err := os.Remove(filepath.Join(root, "removed")); err != nil {
		t.Fatal(err)
	}
	r := &Runner{contract: adapter.TaskContract(nil)}
	req, err := r.sourceRequest(root, "target.go", original, "id", before)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"added", "other", "removed", "target.go"}
	if len(req.Binding.Writes) != len(want) || len(req.Facts.Targets) != len(want) {
		t.Fatalf("incomplete worktree diff: %+v", req)
	}
	for i, name := range want {
		if req.Binding.Writes[i].Value != name || req.Facts.Targets[i] != req.Binding.Writes[i] {
			t.Fatalf("missing change %s: %+v", name, req)
		}
	}
	if got := adapter.AdmitCandidate(req.AdmissionRequest); got.Code != adapter.CodeLevelUnknown {
		t.Fatalf("unclassified multi-file edit: %+v", got)
	}
	firstHash := req.Binding.PayloadHash
	write("other", "same changed path, different content")
	req, err = r.sourceRequest(root, "target.go", original, "id", before)
	if err != nil || firstHash == "" || req.Binding.PayloadHash == firstHash {
		t.Fatalf("other file did not affect digest: %+v, %v", req.Binding, err)
	}
}

func TestSourceVerificationProtectsTestAndReferenceFiles(t *testing.T) {
	const original = "package fixture\nfunc value() int { return 1 }\n"
	for _, path := range []string{"value_test.go", "reference.go"} {
		t.Run(path, func(t *testing.T) {
			root := t.TempDir()
			file := filepath.Join(root, path)
			if err := os.WriteFile(file, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			before, err := snapshotSource(root)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("package fixture\nfunc value() int { return 2 }\n"), 0600); err != nil {
				t.Fatal(err)
			}
			body := adapter.EvolutionContract{Declared: true, MaxLevel: adapter.LevelL2, AllowedChangeTypes: []string{"SOURCE"},
				Scopes: []string{"build"}, ApprovalLevel: "approve", VerificationByLevel: map[string]string{"L2": "verification.l2.source"}}
			f, err := adapter.FreezeVerification(body, strings.Repeat("a", 64), nil,
				&adapter.BuildSpec{Checks: []adapter.CorrectnessCheck{{ReferenceFile: "reference.go"}}})
			if err != nil {
				t.Fatal(err)
			}
			r := &Runner{contract: f}
			if _, err := r.sourceRequest(root, path, original, "candidate", before); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("verification asset write: %v", err)
			}
		})
	}
}
