package agent

import (
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/adapter/sourceutil"
)

// Keep the mode and content of every entry, including empty directories,
// symlinks, additions and deletions. Never follow links out of the copy.
type sourceEntry struct {
	Mode fs.FileMode
	Hash string
}

type sourceSnapshot map[string]sourceEntry

func snapshotSource(root string) (sourceSnapshot, error) {
	out := make(sourceSnapshot)
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || name == root {
			return err
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		item := sourceEntry{Mode: info.Mode()}
		switch {
		case info.Mode().IsRegular():
			f, err := os.Open(name)
			if err != nil {
				return err
			}
			h := sha256.New()
			_, err = io.Copy(h, f)
			f.Close()
			if err != nil {
				return err
			}
			item.Hash = fmt.Sprintf("%x", h.Sum(nil))
		case info.Mode()&fs.ModeSymlink != 0:
			dest, err := os.Readlink(name)
			if err != nil {
				return err
			}
			item.Hash = fmt.Sprintf("%x", sha256.Sum256([]byte(dest)))
		case !info.IsDir():
			return fmt.Errorf("unsupported worktree entry %q (%s)", rel, info.Mode())
		}
		out[filepath.ToSlash(rel)] = item
		return nil
	})
	return out, err
}

type sourceChange struct {
	Path   string
	Before sourceEntry
	After  sourceEntry
}

func (s sourceSnapshot) changes(after sourceSnapshot) []sourceChange {
	var changes []sourceChange
	for path, old := range s {
		if current, ok := after[path]; !ok || old != current {
			changes = append(changes, sourceChange{path, old, current})
		}
	}
	for path, current := range after {
		if _, ok := s[path]; !ok {
			changes = append(changes, sourceChange{Path: path, After: current})
		}
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes
}

func changedPaths(changes []sourceChange) []adapter.ForbiddenTarget {
	var targets []adapter.ForbiddenTarget
	for _, change := range changes {
		targets = append(targets, adapter.ForbiddenTarget{Kind: adapter.TargetPath, Value: change.Path})
	}
	return targets
}

// Only the trusted classifier can assign a source level. Unknown transformations
// still carry their complete paths and digests through the terminal gate.
func localSourceLevel(changes []sourceChange, file, original, current string) adapter.EvolutionLevel {
	if len(changes) != 1 || changes[0].Path != filepath.ToSlash(filepath.Clean(file)) {
		return ""
	}
	c := changes[0]
	if c.Before.Mode != c.After.Mode || !c.After.Mode.IsRegular() ||
		c.Before.Hash != fmt.Sprintf("%x", sha256.Sum256([]byte(original))) ||
		c.After.Hash != fmt.Sprintf("%x", sha256.Sum256([]byte(current))) {
		return ""
	}
	if sourceutil.LocalImplementationEdit(file, original, current) {
		return adapter.LevelL2
	}
	return ""
}

func (r *Runner) sourceRequest(root, file, original, id string, before sourceSnapshot) (adapter.GateRequest, error) {
	generated, err := snapshotSource(root)
	if err != nil {
		return adapter.GateRequest{}, err
	}
	changes := before.changes(generated)
	if r.contract.Verification != nil {
		for _, change := range changes {
			if isTestPath(change.Path) || referencesVerificationFile(root, change.Path, r.contract.Verification.Build) {
				return adapter.GateRequest{}, fmt.Errorf("verification contract protects changed path %q", change.Path)
			}
		}
	}
	var current []byte
	if len(changes) == 1 && changes[0].Path == filepath.ToSlash(file) && changes[0].After.Mode.IsRegular() && changes[0].After.Hash != "" {
		current, err = os.ReadFile(filepath.Join(root, file))
		if err != nil {
			return adapter.GateRequest{}, err
		}
	}
	facts := adapter.AdmissionFacts{Kind: adapter.ChangeSource, Level: localSourceLevel(changes, file, original, string(current)),
		TouchedScopes: []string{"build"}, Targets: changedPaths(changes)}
	req := adapter.AdmissionRequest{Contract: r.contract, Facts: facts, Binding: adapter.BindPayload(r.contract, facts, changes)}
	actual, err := snapshotSource(root)
	if err != nil {
		return adapter.GateRequest{}, err
	}
	writes := before.changes(actual)
	return adapter.GateRequest{AdmissionRequest: adapter.VerifyPayload(req, changedPaths(writes), writes),
		CandidateID: id, FormID: "F5"}, nil
}

func referencesVerificationFile(root, changed string, build *adapter.BuildSpec) bool {
	if build == nil {
		return false
	}
	for _, check := range build.Checks {
		ref := check.ReferenceFile
		if ref == "" {
			continue
		}
		actual := filepath.Join(root, changed)
		if !filepath.IsAbs(ref) {
			if actual == filepath.Join(root, ref) {
				return true // flattened worktree
			}
			ref = filepath.Join(root, build.SourceDir, ref)
		}
		if filepath.Clean(ref) == actual {
			return true
		}
	}
	return false
}
