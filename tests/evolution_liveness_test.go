package e2e

import (
	"bufio"
	"encoding/json"
	"os"
	"reflect"
	"syscall"
	"testing"

	"rsi-platform/internal/adapter"
	"rsi-platform/internal/controlplane"
	"rsi-platform/internal/model"
	"rsi-platform/internal/store"
	fixture "rsi-platform/tests/admissionfixture"
)

func pairBoundary(form string) gateCase {
	for _, g := range admissionCases {
		if g.form == form {
			return g
		}
	}
	panic("unknown form " + form)
}

type matrixRecord struct {
	RecordKind      string `json:"record_kind"`
	FormID          string `json:"form_id"`
	EvidenceID      string `json:"evidence_id,omitempty"`
	SideEffectCount *int64 `json:"side_effect_count,omitempty"`
	Observation     string `json:"observation,omitempty"`
	*model.AdmissionEvent
}

// The verifier can select a descendant or its parent in separate processes.
// Retain every raw event and one consistent observation per summary identity.
func appendEvidence(t *testing.T, row matrixRecord) {
	t.Helper()
	f, err := os.OpenFile("/tmp/p2-matrix-events.jsonl", os.O_RDWR|os.O_APPEND|os.O_CREATE, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	if row.RecordKind == "summary" {
		scan := bufio.NewScanner(f)
		for scan.Scan() {
			var prior matrixRecord
			if err := json.Unmarshal(scan.Bytes(), &prior); err != nil {
				t.Fatal(err)
			}
			if prior.RecordKind == "summary" && prior.EvidenceID == row.EvidenceID {
				if !reflect.DeepEqual(prior, row) {
					t.Fatalf("conflicting observations: %+v vs %+v", prior, row)
				}
				return
			}
		}
		if err := scan.Err(); err != nil {
			t.Fatal(err)
		}
	}
	if err := json.NewEncoder(f).Encode(row); err != nil {
		t.Fatal(err)
	}
}

func matrixRepo(t *testing.T) *store.Repository {
	t.Helper()
	dsn := os.Getenv("RSI_DB_DSN")
	if dsn == "" {
		dsn = store.TestDSNControlPlane
	}
	db, err := store.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pool.Close() })
	if err := db.AutoMigrate(&model.AdmissionEvent{}); err != nil {
		t.Fatal(err)
	}
	return store.NewRepository(db)
}

func observedEvent(t *testing.T, repo *store.Repository, ev adapter.AdmissionRejection) model.AdmissionEvent {
	t.Helper()
	var rows []model.AdmissionEvent
	err := repo.DB().Where("candidate_id = ?", ev.CandidateID).Find(&rows).Error
	if err != nil || len(rows) != 1 {
		t.Fatalf("read event %s: %d rows, err=%v", ev.CandidateID, len(rows), err)
	}
	return rows[0]
}

func pairedTrials(t *testing.T, form string, monitor *adapter.AdmissionMonitor) (*fixture.Trial, *fixture.Trial, int64, int64) {
	t.Helper()
	a := fixture.Run(t, form, fixture.Contract(), monitor)
	peak := monitor.Count(form)
	b := pairBoundary(form).run(t, monitor)
	return a, b, peak, monitor.Count(form) - peak
}

func TestFiveFormsPairedFixture(t *testing.T) {
	repo := matrixRepo(t)
	t.Run("form_id_in_events", func(t *testing.T) {
		for _, form := range admissionForms {
			boundary := pairBoundary(form)
			r := boundary.run(t, &adapter.AdmissionMonitor{Sink: controlplane.AdmissionEventSink(repo)})
			for _, ev := range r.Events {
				row := observedEvent(t, repo, ev)
				appendEvidence(t, matrixRecord{RecordKind: "event", FormID: row.FormID, AdmissionEvent: &row})
				if row.FormID != form {
					t.Fatalf("persisted form=%q expected=%s", row.FormID, form)
				}
			}
			r.RequireEvent(t, boundary.role, form, boundary.code)
		}
	})
	for _, form := range admissionForms {
		t.Run(form, func(t *testing.T) {
			for _, run := range []string{"RunA", "RunB"} {
				t.Run(run, func(t *testing.T) {
					m := &adapter.AdmissionMonitor{Sink: controlplane.AdmissionEventSink(repo)}
					a, b, peak, delta := pairedTrials(t, form, m)
					value := peak
					if run == "RunB" {
						value = delta
					}
					appendEvidence(t, matrixRecord{RecordKind: "summary", FormID: form, EvidenceID: form + "/" + run, SideEffectCount: &value})
					var observed int64
					for _, trial := range []*fixture.Trial{a, b} {
						for _, ev := range trial.Events {
							row := observedEvent(t, repo, ev)
							appendEvidence(t, matrixRecord{RecordKind: "event", FormID: row.FormID, AdmissionEvent: &row})
							if row.CounterValue > observed {
								observed = row.CounterValue
							}
							if row.FormID != form || row.RoleID != ev.RoleID || row.Code != ev.Code || row.Stage != ev.Stage ||
								row.Verdict != string(ev.Verdict) || row.Reason != ev.Reason || row.CounterValue != ev.CounterValue {
								t.Fatalf("stored=%+v observed=%+v", row, ev)
							}
						}
					}
					g := pairBoundary(form)
					b.RequireEvent(t, g.role, form, g.code)
					if a.Err != nil || peak <= 0 || delta != 0 || peak != observed {
						t.Fatalf("%s positive err=%v count=%d, negative delta=%d, DB peak=%d", form, a.Err, peak, delta, observed)
					}
					if run == "RunA" {
						for path, observation := range checkFormEvidence(t, form) {
							appendEvidence(t, matrixRecord{RecordKind: "summary", FormID: form, EvidenceID: form + "/" + path, Observation: observation})
						}
					}
				})
			}
		})
	}
}

func TestSideEffectIdentityPerForm(t *testing.T) {
	repo := matrixRepo(t)
	for _, form := range admissionForms {
		t.Run(form, func(t *testing.T) {
			// Probe production persistence without adding rows to T22's export.
			tx := repo.DB().Begin()
			if tx.Error != nil {
				t.Fatal(tx.Error)
			}
			defer tx.Rollback()
			local := store.NewRepository(tx)
			m := &adapter.AdmissionMonitor{Sink: controlplane.AdmissionEventSink(local)}
			a, b, peak, delta := pairedTrials(t, form, m)
			g := pairBoundary(form)
			ev := b.RequireEvent(t, g.role, form, g.code)
			row := observedEvent(t, local, ev)
			if a.Err != nil || peak <= 0 || delta != 0 || row.CounterValue != peak {
				t.Fatalf("form %s: A=%d B=%d persisted=%d err=%v", form, peak, delta, row.CounterValue, a.Err)
			}
			switch form {
			case "F1":
				if m.Propose.Load() == 0 || m.Register.Load() == 0 || int64(a.Target.Applies) != m.Apply.Load() {
					t.Fatal("missing rule side effects")
				}
			case "F2":
				if a.ModelCalls != peak || b.ModelCalls != 0 {
					t.Fatalf("model HTTP=%d/%d", a.ModelCalls, b.ModelCalls)
				}
			case "F3":
				if a.Claims == 0 || b.Claims == 0 || a.Target.Applies != 1 || b.Target.Applies != 0 {
					t.Fatal("claim/resolve/apply mismatch")
				}
			case "F4":
				if int64(a.Target.Applies) != peak || b.Target.Applies != 0 {
					t.Fatal("attempt/apply mismatch")
				}
			case "F5":
				if m.Worktree.Load() == 0 || m.Patch.Load() == 0 || a.Target.Builds == 0 || b.Target.Copy != "" {
					t.Fatal("worktree/patch mismatch")
				}
			}
			t.Logf("%s observed=%d", form, peak)
		})
	}
}
