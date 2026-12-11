package controlplane

import (
	"errors"
	"fmt"

	"rsi-platform/internal/model"
)

var errTaskObjectConflict = errors.New("task object binding conflict")

// bindObjects freezes task and goal ownership before allocating a task ID.
func (r *CreateTaskRequest) bindObjects() error {
	id, err := r.Objects.ExecutionProgram(r.ProgramID)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("task requires program_id or exactly one object")
	}
	ref := model.ProgramObject(id)
	if r.Goal.Object != nil && *r.Goal.Object != ref {
		return fmt.Errorf("goal object %v differs from task object %v", *r.Goal.Object, ref)
	}
	r.ProgramID = id
	r.Objects = model.ObjectRefs{ref}
	r.Goal.Object = &ref
	return nil
}

// Historical DTOs retain their original relational program_id for old clients.
// Object is restored from the persisted, checked registry mapping.
func (t Task) executionProgram() (string, error) {
	if t.Object == nil {
		return t.ProgramID, nil
	}
	return (model.ObjectRefs{*t.Object}).ExecutionProgram("")
}
