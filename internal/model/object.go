package model

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// ObjectRef identifies the subject of a workload, goal, task or observation.
// Kind and ID together form the key used by metric aggregation.
type ObjectRef struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}

const ProgramKind = "program"

func ProgramObject(id string) ObjectRef {
	return ObjectRef{Kind: ProgramKind, ID: id}
}

// Clone detaches an optional owner from a queued job or replay snapshot.
func (ref *ObjectRef) Clone() *ObjectRef {
	if ref == nil {
		return nil
	}
	copy := *ref
	return &copy
}

// ObjectRef translates the relational key through the workbench registration.
func (p Program) ObjectRef() ObjectRef {
	if p.RegistryKey != "" {
		return ProgramObject(p.RegistryKey)
	}
	return ProgramObject(p.ID)
}

func (ref ObjectRef) Validate() error {
	if ref.Kind == "" || ref.ID == "" || strings.TrimSpace(ref.Kind) != ref.Kind || strings.TrimSpace(ref.ID) != ref.ID ||
		!utf8.ValidString(ref.Kind) || !utf8.ValidString(ref.ID) {
		return fmt.Errorf("invalid object reference (kind=%q, id=%q)", ref.Kind, ref.ID)
	}
	return nil
}

// ObjectRefs is an ordered wire representation of a set. A nil set denotes a
// legacy caller. An explicitly supplied set must name exactly one execution target.
type ObjectRefs []ObjectRef

func (refs ObjectRefs) ExecutionProgram(legacy string) (string, error) {
	if refs == nil {
		return legacy, nil
	}
	if len(refs) != 1 {
		return "", fmt.Errorf("execution supports exactly one object, got %d objects", len(refs))
	}
	ref := refs[0]
	if err := ref.Validate(); err != nil {
		return "", err
	}
	if ref.Kind != ProgramKind {
		return "", fmt.Errorf("execution does not support object kind %q", ref.Kind)
	}
	if legacy != "" && ref.ID != legacy {
		return "", fmt.Errorf("object %q conflicts with program_id %q", ref.ID, legacy)
	}
	return ref.ID, nil
}

func (ref ObjectRef) MatchProgram(id string) error {
	_, err := (ObjectRefs{ref}).ExecutionProgram(id)
	return err
}
