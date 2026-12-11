package model

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestObjectReferences(t *testing.T) {
	const id = "prg_test"
	want := ProgramObject(id)
	check := func(t *testing.T, entity interface{}) {
		t.Helper()
		b, err := json.Marshal(entity)
		if err != nil {
			t.Fatal(err)
		}
		var projected struct {
			Object    ObjectRef `json:"object"`
			ProgramID string    `json:"program_id"`
		}
		if err := json.Unmarshal(b, &projected); err != nil || projected.Object != want || projected.ProgramID != id {
			t.Fatalf("wire %s: %v", b, err)
		}
		restored := reflect.New(reflect.TypeOf(entity).Elem()).Interface()
		if err := json.Unmarshal(b, restored); err != nil || reflect.ValueOf(restored).Elem().FieldByName("Object").Interface() != want {
			t.Fatalf("round trip: %+v, %v", restored, err)
		}
	}
	t.Run("workload", func(t *testing.T) { check(t, NewWorkload(id, "w", "bench", nil)) })
	t.Run("goal", func(t *testing.T) { check(t, NewGoal(id, "g", nil, nil, nil, nil)) })
	t.Run("task", func(t *testing.T) {
		check(t, NewTask("org", "project", id, "version", "goal", "workload", "contract", "t"))
	})
}
