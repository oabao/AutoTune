package agent

import (
	"os"
	"path/filepath"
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
