package replay

import (
	"testing"

	"rsi-platform/internal/benchmark"
	"rsi-platform/internal/model"
	"rsi-platform/internal/optimizer"
)

func TestCaptureDetachesObjectReferences(t *testing.T) {
	ref := model.ProgramObject("a")
	recorder := NewRecorder(nil)
	art, err := recorder.Capture(CaptureSpec{TaskID: "task", ProgramID: ref.ID,
		Workload: benchmark.Workload{Object: &ref}, Goal: &optimizer.Goal{Object: &ref}})
	if err != nil {
		t.Fatal(err)
	}
	ref.ID = "mutated"
	if art.Workload.Object.ID != "a" || art.Goal.Object.ID != "a" {
		t.Fatalf("mutable object binding in artifact: workload=%v goal=%v", art.Workload.Object, art.Goal.Object)
	}
}
