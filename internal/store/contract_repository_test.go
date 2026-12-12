package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
	"rsi-platform/internal/rbac"
	"rsi-platform/internal/store"
	"rsi-platform/tests/contractfixture"
)

var (
	owner    = contract.Actor{Kind: contract.Human, ID: "a1-owner", Role: rbac.RoleProjectOwner, Org: "test-org"}
	verifier = contract.Actor{Kind: contract.Platform, ID: "a1-validator", Role: "PLATFORM", Org: "test-org"}
)

func newDraft(t *testing.T, repo *store.Repository) *model.ContractRecord {
	t.Helper()
	row, err := repo.CreateDraft(owner, contractfixture.Draft())
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func freezeVersion(t *testing.T, repo *store.Repository, archive *artifact.Manager, row *model.ContractRecord) *model.ContractRecord {
	t.Helper()
	ids := contractfixture.Reports(t, archive, row, nil)
	for _, step := range []struct {
		actor  contract.Actor
		action contract.Action
		change store.ContractChange
	}{
		{verifier, contract.Validate, store.ContractChange{ValidationArtifacts: ids}},
		{verifier, contract.SubmitApproval, store.ContractChange{}},
		{owner, contract.Approve, store.ContractChange{ApprovedBy: owner.ID, ReviewedHash: row.ContractHash, Reason: "reviewed gates"}},
	} {
		next, err := repo.UpdateStateCAS(step.actor, row.ContractID, row.RowVersion, step.action, step.change)
		if err != nil {
			t.Fatalf("%s: %v", step.action, err)
		}
		row = next
	}
	return row
}

func forkCommand(row *model.ContractRecord) store.UnfreezeCommand {
	return store.UnfreezeCommand{
		ContractHash: row.ContractHash, Confirmed: true,
		UnfreezeReason: contract.UnfreezeReason{Category: "SOURCE_CHANGED", Text: "upstream source commit changed"},
	}
}

func TestContractVersionStorage(t *testing.T) {
	repo := store.NewTestRepository(t)
	row := newDraft(t, repo)
	if row.Version != "1.0.0" || row.RowVersion != 1 || row.FreezeState != contract.Draft || row.ContractID == "" || row.Approval != nil {
		t.Fatalf("invalid initial row: %+v", row)
	}
	for _, version := range []string{"", row.Version} {
		got, err := repo.GetContractRecord(owner, row.ContractID, version)
		if err != nil || got.ContractHash != row.ContractHash || got.ProgramID != row.ProgramID || got.SchemaVersion != contract.SchemaVersion ||
			!strings.Contains(string(got.Content["program_profile"]), "9007199254740993") {
			t.Fatalf("read %q: %+v, %v", version, got, err)
		}
	}
	rows, err := repo.ListContractVersions(owner, row.ContractID)
	if err != nil || len(rows) != 1 || rows[0].Version != row.Version {
		t.Fatalf("versions: %+v, %v", rows, err)
	}
	duplicate := *row
	duplicate.RowVersion++
	var pg *pgconn.PgError
	if err := repo.DB().Create(&duplicate).Error; !errors.As(err, &pg) || pg.Code != "23505" {
		t.Fatalf("duplicate (contract_id, version): %v", err)
	}
	another := newDraft(t, repo)
	if another.ContractID == row.ContractID || another.Version != row.Version || another.ContractHash != row.ContractHash {
		t.Fatalf("distinct identity, same inputs: %+v", another)
	}
	bad := contractfixture.Draft()
	bad.ContractHash = row.ContractHash
	bad.Content["program_profile"] = json.RawMessage(`{"entry":"cmd/other","build_id":9007199254740992}`)
	if _, err := repo.CreateDraft(owner, bad); !errors.Is(err, contract.HashMismatch) {
		t.Fatalf("accepted old digest for changed content: %v", err)
	}
	if err := store.ResetDB(repo.DB()); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.GetContractRecord(owner, row.ContractID, ""); !errors.Is(err, contract.NotFound) {
		t.Fatalf("ResetDB left a contract: %v", err)
	}
}

func TestContractStateCAS(t *testing.T) {
	repo := store.NewTestRepository(t)
	row := newDraft(t, repo)
	ids := contractfixture.Reports(t, artifact.NewManager(t.TempDir(), repo), row, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	writers := repo.WithContext(ctx)
	// Hold each writer at its SQL UPDATE until both read and checked revision 1.
	updates := repo.DB().Callback().Update()
	ready := make(chan struct{})
	var arrived atomic.Int32
	const hook = "test:a1_contract_cas"
	if err := updates.Before("gorm:update").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Context == ctx && tx.Statement.Table == "contract_records" {
			if arrived.Add(1) == 2 {
				close(ready)
			}
			select {
			case <-ready:
			case <-ctx.Done():
				tx.AddError(ctx.Err())
			}
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { updates.Remove(hook) })
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := writers.UpdateStateCAS(owner, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
			results <- err
		}()
	}
	first, second := <-results, <-results
	if second == nil {
		first, second = second, first
	}
	if arrived.Load() != 2 || first != nil || !errors.Is(second, store.ErrVersionConflict) {
		t.Fatalf("reached UPDATE=%d; results %v, %v", arrived.Load(), first, second)
	}
	latest, err := repo.GetContractRecord(owner, row.ContractID, "")
	if err != nil || latest.RowVersion != 2 || latest.FreezeState != contract.Validated || len(latest.ValidationArtifacts) != 10 {
		t.Fatalf("CAS winner: %+v %v", latest, err)
	}
	events, err := repo.ListContractAudit(owner, row.ContractID)
	if err != nil || len(events) != 2 {
		t.Fatalf("CAS audits: %+v %v", events, err)
	}
}

func TestContractDigestBinding(t *testing.T) {
	repo := store.NewTestRepository(t)
	original := newDraft(t, repo)
	for _, tc := range []struct {
		name string
		edit func(*model.ContractDraft)
	}{
		{"program", func(d *model.ContractDraft) { d.ProgramID += "-other" }},
		{"commit", func(d *model.ContractDraft) { d.SourceCommit += "1" }},
		{"fingerprint", func(d *model.ContractDraft) { d.Hashes["dependency_hash"] = d.Hashes["source_tree_hash"] }},
		{"large_integer", func(d *model.ContractDraft) {
			d.Content["program_profile"] = json.RawMessage(`{"entry":"cmd/example","build_id":9007199254740992}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := contractfixture.Draft()
			d.ContractHash = original.ContractHash
			tc.edit(&d)
			if _, err := repo.CreateDraft(owner, d); !errors.Is(err, contract.HashMismatch) {
				t.Fatalf("stale digest accepted: %v", err)
			}
		})
	}
	equivalent := contractfixture.Draft()
	equivalent.Content["program_profile"] = json.RawMessage(`{ "build_id": 9007199254740993, "entry": "cmd/example" }`)
	equivalent.ContractHash, equivalent.Agent, equivalent.Model = original.ContractHash, "another-agent", "another-model"
	got, err := repo.CreateDraft(owner, equivalent)
	if err != nil || got.ContractHash != original.ContractHash {
		t.Fatalf("equivalent JSONB payload: %+v %v", got, err)
	}
}

func TestFrozenContractDatabaseGuard(t *testing.T) {
	repo := store.NewTestRepository(t)
	row := freezeVersion(t, repo, artifact.NewManager(t.TempDir(), repo), newDraft(t, repo))
	for _, query := range []string{
		"UPDATE contract_records SET contract_hash = 'changed' WHERE contract_id = ?",
		"UPDATE contract_records SET freeze_state = 'DRAFT' WHERE contract_id = ?",
		"DELETE FROM contract_records WHERE contract_id = ?",
	} {
		err := repo.DB().Exec(query, row.ContractID).Error
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "PCA01" || !strings.Contains(pg.Message, "CONTRACT_IMMUTABLE") {
			t.Fatalf("expected freeze trigger, got %v for %s", err, query)
		}
	}
	frozen, err := repo.GetContractRecord(owner, row.ContractID, row.Version)
	if err != nil || frozen.ContractHash != row.ContractHash || frozen.FreezeState != contract.Frozen || frozen.RowVersion != row.RowVersion {
		t.Fatalf("trigger failed to preserve snapshot: %+v %v", frozen, err)
	}
}

func TestConcurrentContractUnfreeze(t *testing.T) {
	repo := store.NewTestRepository(t)
	row := freezeVersion(t, repo, artifact.NewManager(t.TempDir(), repo), newDraft(t, repo))
	cmd := forkCommand(row)
	start := make(chan struct{})
	results := make(chan error, 2)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := repo.WithContext(ctx).UnfreezeContract(owner, row.ContractID, row.RowVersion, cmd)
			results <- err
		}()
	}
	close(start)
	first, second := <-results, <-results
	if second == nil {
		first, second = second, first
	}
	if first != nil || !errors.Is(second, store.ErrContractVersionExists) {
		t.Fatalf("one successful fork and one allocation conflict required: %v, %v", first, second)
	}
	rows, err := repo.ListContractVersions(owner, row.ContractID)
	if err != nil || len(rows) != 2 {
		t.Fatalf("versions=%+v, err=%v", rows, err)
	}
	child, parent := rows[0], rows[1]
	if child.Version != "1.0.1" || child.FreezeState != contract.Unfrozen || child.Unfreeze == nil ||
		child.Unfreeze.PreviousVersion != row.Version || child.Unfreeze.Text != cmd.Text || child.Approval != nil ||
		child.RowVersion != row.RowVersion+1 || len(child.ValidationArtifacts) != 0 || child.ContractHash != row.ContractHash ||
		parent.Version != row.Version || parent.ContractHash != row.ContractHash || parent.RowVersion != row.RowVersion ||
		parent.FreezeState != contract.Frozen || parent.Approval == nil || parent.Approval.Status != "APPROVED" {
		t.Fatalf("invalid fork: parent=%+v child=%+v", parent, child)
	}
	latest, err := repo.GetContractRecord(owner, row.ContractID, "")
	if err != nil || latest.Version != child.Version {
		t.Fatalf("latest: %+v, %v", latest, err)
	}
	events, err := repo.ListContractAudit(owner, row.ContractID)
	if err != nil || len(events) != 5 || events[4].Action != "contract.unfreeze" {
		t.Fatalf("unexpected fork audits: %+v %v", events, err)
	}
}

func TestContractUnfreezeLocksParent(t *testing.T) {
	repo := store.NewTestRepository(t)
	row := freezeVersion(t, repo, artifact.NewManager(t.TempDir(), repo), newDraft(t, repo))
	err := repo.Transaction(func(tx *store.Repository) error {
		if _, err := tx.UnfreezeContract(owner, row.ContractID, row.RowVersion, forkCommand(row)); err != nil {
			return err
		}
		// A distinct connection probes the ORIGINAL row before the outer
		// commit. A unique index on the child alone cannot make this fail.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		probe := repo.WithContext(ctx).DB().Exec("SELECT 1 FROM contract_records WHERE contract_id = ? AND version = ? FOR UPDATE NOWAIT",
			row.ContractID, row.Version).Error
		var pg *pgconn.PgError
		if !errors.As(probe, &pg) || pg.Code != "55P03" {
			return fmt.Errorf("expected PostgreSQL lock_not_available on parent, got %v", probe)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestContractAuditRollback(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	draft := newDraft(t, repo)
	ids := contractfixture.Reports(t, archive, draft, nil)
	frozen := freezeVersion(t, repo, archive, newDraft(t, repo))
	undoDDL := errors.New("discard test constraint")
	err := repo.Transaction(func(tx *store.Repository) error {
		// PostgreSQL rejects only the audit INSERT. The version INSERT/UPDATE
		// immediately before it has already succeeded inside the savepoint.
		if err := tx.DB().Exec(`ALTER TABLE audit_logs ADD CONSTRAINT a1_fail_event
			CHECK (action NOT IN ('contract.create','contract.validate','contract.unfreeze')) NOT VALID`).Error; err != nil {
			return err
		}
		_, createErr := tx.CreateDraft(owner, contractfixture.Draft())
		_, updateErr := tx.UpdateStateCAS(owner, draft.ContractID, draft.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
		_, forkErr := tx.UnfreezeContract(owner, frozen.ContractID, frozen.RowVersion, forkCommand(frozen))
		for _, failure := range []error{createErr, updateErr, forkErr} {
			var pg *pgconn.PgError
			if !errors.As(failure, &pg) || pg.ConstraintName != "a1_fail_event" {
				return fmt.Errorf("expected audit constraint failure, got %v", failure)
			}
		}
		var records, events, receipts int64
		if err := tx.DB().Model(&model.ContractRecord{}).Count(&records).Error; err != nil {
			return err
		}
		if err := tx.DB().Model(&model.AuditLog{}).Where("action LIKE 'contract.%'").Count(&events).Error; err != nil {
			return err
		}
		if err := tx.DB().Model(&model.ContractValidationReceipt{}).Count(&receipts).Error; err != nil {
			return err
		}
		got, err := tx.GetContractRecord(owner, draft.ContractID, "")
		if err != nil || got.FreezeState != contract.Draft || got.RowVersion != draft.RowVersion || records != 2 || events != 5 || receipts != 10 {
			return fmt.Errorf("audit failure left data: records=%d events=%d receipts=%d row=%+v err=%v", records, events, receipts, got, err)
		}
		return undoDDL
	})
	if !errors.Is(err, undoDDL) {
		t.Fatal(err)
	}
	// A later outer rollback must also remove an already successful audit INSERT.
	err = repo.Transaction(func(tx *store.Repository) error {
		if _, err := tx.UnfreezeContract(owner, frozen.ContractID, frozen.RowVersion, forkCommand(frozen)); err != nil {
			return err
		}
		return undoDDL
	})
	if !errors.Is(err, undoDDL) {
		t.Fatal(err)
	}
	history, err := repo.ListContractVersions(owner, frozen.ContractID)
	if err != nil || len(history) != 1 {
		t.Fatalf("rolled-back fork visible: %+v %v", history, err)
	}
	events, err := repo.ListContractAudit(owner, frozen.ContractID)
	if err != nil || len(events) != 4 {
		t.Fatalf("orphan audit: %+v %v", events, err)
	}
}

func TestContractEvidenceRecheckedAtApproval(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)
	ids := contractfixture.Reports(t, archive, row, nil)
	row, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
	if err != nil {
		t.Fatal(err)
	}
	row, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.SubmitApproval, store.ContractChange{})
	if err != nil {
		t.Fatal(err)
	}
	approval := store.ContractChange{
		ReviewedHash: row.ContractHash, ApprovedBy: owner.ID, Reason: "reviewed all evidence",
	}
	uri := strings.TrimPrefix(row.ValidationArtifacts[0].EvidenceURI, "artifact://")
	rawID, _, _ := strings.Cut(uri, "/")
	for name, id := range map[string]string{"raw_observation": rawID, "report": ids[0]} {
		t.Run(name, func(t *testing.T) {
			file, err := archive.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			original, err := archive.Read(id)
			if err != nil {
				t.Fatal(err)
			}
			// Still valid JSON, with identical decoded fields but different bytes.
			if err := os.WriteFile(file.StorageURI, append(original, '\n'), 0600); err != nil {
				t.Fatal(err)
			}
			_, err = repo.UpdateStateCAS(owner, row.ContractID, row.RowVersion, contract.Approve, approval)
			if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), "digest") {
				t.Fatalf("approved changed %s: %v", name, err)
			}
			if err := os.WriteFile(file.StorageURI, original, 0600); err != nil {
				t.Fatal(err)
			}
		})
	}
	if _, err := repo.UpdateStateCAS(owner, row.ContractID, row.RowVersion, contract.Approve, approval); err != nil {
		t.Fatalf("approval after restoring identical evidence: %v", err)
	}
}

func TestContractEvidenceRecheckedAtSubmit(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)
	ids := contractfixture.Reports(t, archive, row, nil)
	row, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
	if err != nil {
		t.Fatal(err)
	}
	file, err := archive.Get(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	original, err := archive.Read(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file.StorageURI, append(original, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.SubmitApproval, store.ContractChange{})
	if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), "digest") {
		t.Fatalf("submitted changed evidence: %v", err)
	}
	if err := os.WriteFile(file.StorageURI, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.SubmitApproval, store.ContractChange{}); err != nil {
		t.Fatalf("submit after restoring identical evidence: %v", err)
	}
}

func TestContractValidationReceiptIdentity(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)
	ids := contractfixture.Reports(t, archive, row, nil)
	for _, step := range []struct {
		actor contract.Actor
		op    contract.Action
		cmd   store.ContractChange
	}{
		{verifier, contract.Validate, store.ContractChange{ValidationArtifacts: ids}},
		{verifier, contract.SubmitApproval, store.ContractChange{}},
		{owner, contract.Reject, store.ContractChange{Reason: "please review the evidence again"}},
	} {
		next, err := repo.UpdateStateCAS(step.actor, row.ContractID, row.RowVersion, step.op, step.cmd)
		if err != nil {
			t.Fatal(err)
		}
		row = next
	}
	original, err := archive.Read(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	// Same UUID, status, section and contract. The new bytes have a valid
	// independent index digest, so only the persisted UUID binding can reject it.
	changed, err := archive.Save(contract.ValidationReportNamespace(row.ContractID, row.Version, row.ContractHash), "", artifact.ArtifactTestReport, append(original, '\n'))
	if err != nil {
		t.Fatal(err)
	}
	replaced := append([]string(nil), ids...)
	replaced[0] = changed.ID
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: replaced})
	if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), "different report") {
		t.Fatalf("changed receipt accepted: %v", err)
	}
	// The failed rebinding rolled back the row CAS. Unchanged reports may be
	// consumed again on the same revision without duplicate UUID rows.
	revalidated, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
	if err != nil || revalidated.FreezeState != contract.Validated || revalidated.RowVersion != row.RowVersion+1 {
		t.Fatalf("receipt replay: %+v %v", revalidated, err)
	}
	var count int64
	if err := repo.DB().Model(&model.ContractValidationReceipt{}).Count(&count).Error; err != nil || count != 10 {
		t.Fatalf("receipt count=%d err=%v", count, err)
	}
	if err := store.ResetDB(repo.DB()); err != nil {
		t.Fatal(err)
	}
	if err := repo.DB().Model(&model.ContractValidationReceipt{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("ResetDB left %d receipts: %v", count, err)
	}
}

func TestContractValidationEvidence(t *testing.T) {
	repo := store.NewTestRepository(t)
	row := newDraft(t, repo)
	archive := artifact.NewManager(t.TempDir(), repo)
	for _, tc := range []struct {
		name, marker string
		edit         func(*contract.ValidationArtifact)
	}{
		{"wrong_contract", "does not identify", func(a *contract.ValidationArtifact) { a.ContractID = "another" }},
		{"wrong_version", "does not identify", func(a *contract.ValidationArtifact) { a.Version = "1.0.1" }},
		{"stale_input", "does not identify", func(a *contract.ValidationArtifact) { a.InputHash = "stale" }},
		{"invalid_uuid", "does not identify", func(a *contract.ValidationArtifact) { a.ArtifactID = "unindexed" }},
		{"unindexed_original", "validation evidence unavailable", func(a *contract.ValidationArtifact) {
			a.EvidenceURI = "artifact://missing/sha256:" + strings.Repeat("0", 64)
		}},
		{"wrong_original_digest", "validation evidence unavailable", func(a *contract.ValidationArtifact) {
			prefix, _, _ := strings.Cut(a.EvidenceURI, "/sha256:")
			a.EvidenceURI = prefix + "/sha256:" + strings.Repeat("0", 64)
		}},
		{"duplicate_section", "duplicate", func(a *contract.ValidationArtifact) { a.Section = "topology" }},
		{"invalid_producer", "unknown producer", func(a *contract.ValidationArtifact) { a.Producer = "model" }},
		{"human_without_session", "session_id", func(a *contract.ValidationArtifact) { a.Producer, a.HumanRole = "human", rbac.RoleApprover }},
		{"human_without_role", "role", func(a *contract.ValidationArtifact) { a.Producer, a.SessionID = "human", "session" }},
		{"missing_time", "observation time", func(a *contract.ValidationArtifact) { a.ObservedAt = time.Time{} }},
		{"failed", "PROBE_FAILED", func(a *contract.ValidationArtifact) { a.Status, a.FailureCode = "FAIL", "PROBE_FAILED" }},
		{"blocked", "MISSING_WORK_POINT", func(a *contract.ValidationArtifact) { a.Status, a.FailureCode = "BLOCKED", "MISSING_WORK_POINT" }},
		{"blocked_without_code", "requires failure_code", func(a *contract.ValidationArtifact) { a.Status = "BLOCKED" }},
		{"false_pass", "PASS carries failure_code", func(a *contract.ValidationArtifact) { a.FailureCode = "PROBE_FAILED" }},
		{"unknown_status", "unknown status", func(a *contract.ValidationArtifact) { a.Status = "UNKNOWN" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ids := contractfixture.Reports(t, archive, row, func(a *contract.ValidationArtifact) {
				if a.Section == "rollback" {
					tc.edit(a)
				}
			})
			_, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
			if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), tc.marker) {
				t.Fatalf("expected %q, got %v", tc.marker, err)
			}
		})
	}
	ids := contractfixture.Reports(t, archive, row, nil)
	_, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids[1:]})
	if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), "missing report: program_profile") {
		t.Fatalf("missing section report: %v", err)
	}
	incomplete := contractfixture.Draft()
	incomplete.Content["program_profile"] = json.RawMessage(`{"source_type":"docker"}`)
	delete(incomplete.Content, "parameters")
	incomplete.Content["rollback"] = json.RawMessage(`{}`)
	delete(incomplete.Hashes, "source_tree_hash")
	row, err = repo.UpdateStateCAS(owner, row.ContractID, row.RowVersion, contract.EditDraft, store.ContractChange{Draft: &incomplete})
	if err != nil {
		t.Fatal(err)
	}
	ids = contractfixture.Reports(t, archive, row, nil)
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate, store.ContractChange{ValidationArtifacts: ids})
	for _, problem := range []string{"source_tree_hash", "image_digest", "missing content: rollback", "missing content: parameters"} {
		if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), problem) {
			t.Fatalf("expected %q even with ten PASS reports, got %v", problem, err)
		}
	}
	events, err := repo.ListContractAudit(owner, row.ContractID)
	if err != nil || len(events) != 2 {
		t.Fatalf("invalid validation recorded a transition: %+v %v", events, err)
	}
}

func TestContractEvidenceRejectsForeignArtifacts(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)

	targetReports := contractfixture.Reports(t, archive, row, nil)
	var foreignReports []string
	for _, id := range targetReports {
		data, err := archive.Read(id)
		if err != nil {
			t.Fatal(err)
		}
		copied, err := archive.Save("validation-foreign", "", artifact.ArtifactTestReport, data)
		if err != nil {
			t.Fatal(err)
		}
		foreignReports = append(foreignReports, copied.ID)
	}
	_, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: foreignReports})
	if !errors.Is(err, contract.ValidationFailed) {
		t.Fatalf("foreign report namespace accepted: %v", err)
	}

	foreignOriginal, err := archive.Save("validation-foreign", "", artifact.ArtifactMetrics, []byte(row.Content["program_profile"]))
	if err != nil {
		t.Fatal(err)
	}
	foreignOriginalURI := "artifact://" + foreignOriginal.ID + "/sha256:" + foreignOriginal.Hash
	foreignEvidence := contractfixture.Reports(t, archive, row, func(a *contract.ValidationArtifact) {
		if a.Section == "program_profile" {
			a.EvidenceURI = foreignOriginalURI
		}
	})
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: foreignEvidence})
	if !errors.Is(err, contract.ValidationFailed) {
		t.Fatalf("foreign original accepted: %v", err)
	}

	after, err := repo.GetContractRecord(owner, row.ContractID, "")
	if err != nil {
		t.Fatal(err)
	}
	if after.FreezeState != contract.Draft || after.RowVersion != row.RowVersion || len(after.ValidationArtifacts) != 0 {
		t.Fatalf("failed validation advanced state: %+v", after)
	}
	events, err := repo.ListContractAudit(owner, row.ContractID)
	if err != nil || len(events) != 1 || events[0].Action != "contract.create" {
		t.Fatalf("failed validation wrote audit: %+v %v", events, err)
	}
	var receipts int64
	if err := repo.DB().Model(&model.ContractValidationReceipt{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("failed validation wrote receipts: %d %v", receipts, err)
	}
}

func TestContractEvidenceRejectsStaleOriginal(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)

	edited := contractfixture.Draft()
	edited.Content["rollback"] = json.RawMessage(`{"probe":"restore-and-check-health"}`)
	row, err := repo.UpdateStateCAS(owner, row.ContractID, row.RowVersion, contract.EditDraft,
		store.ContractChange{Draft: &edited})
	if err != nil {
		t.Fatal(err)
	}
	stale := *row
	stale.Content = map[string]json.RawMessage{}
	for name, raw := range row.Content {
		stale.Content[name] = raw
	}
	stale.Content["rollback"] = json.RawMessage(`{"probe":"restore-original"}`)
	ids := contractfixture.Reports(t, archive, &stale, nil)
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: ids})
	if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), "section input") {
		t.Fatalf("stale original accepted: %v", err)
	}
	after, err := repo.GetContractRecord(owner, row.ContractID, "")
	if err != nil || after.FreezeState != contract.Draft || len(after.ValidationArtifacts) != 0 {
		t.Fatalf("stale original advanced state: %+v %v", after, err)
	}
}

func TestContractEvidenceBindsOldOriginalToInput(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)
	oldIDs := contractfixture.Reports(t, archive, row, nil)
	oldReportBytes, err := archive.Read(oldIDs[0])
	if err != nil {
		t.Fatal(err)
	}
	var oldReport contract.ValidationArtifact
	if err := json.Unmarshal(oldReportBytes, &oldReport); err != nil {
		t.Fatal(err)
	}

	edited := contractfixture.Draft()
	edited.SourceCommit = "a-new-source-commit"
	row, err = repo.UpdateStateCAS(owner, row.ContractID, row.RowVersion, contract.EditDraft,
		store.ContractChange{Draft: &edited})
	if err != nil {
		t.Fatal(err)
	}
	ids := contractfixture.Reports(t, archive, row, func(a *contract.ValidationArtifact) {
		if a.Section == oldReport.Section {
			a.EvidenceURI = oldReport.EvidenceURI
		}
	})
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: ids})
	if !errors.Is(err, contract.ValidationFailed) {
		t.Fatalf("old original accepted for new input hash: %v", err)
	}
	after, err := repo.GetContractRecord(owner, row.ContractID, "")
	if err != nil || after.FreezeState != contract.Draft || after.RowVersion != row.RowVersion || len(after.ValidationArtifacts) != 0 {
		t.Fatalf("stale original advanced state: %+v %v", after, err)
	}
	events, err := repo.ListContractAudit(owner, row.ContractID)
	if err != nil || len(events) != 2 {
		t.Fatalf("stale original wrote audit: %+v %v", events, err)
	}
	var receipts int64
	if err := repo.DB().Model(&model.ContractValidationReceipt{}).Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("stale original wrote receipts: %d %v", receipts, err)
	}
}

func TestContractEvidenceCanonicalizesJSONBNumbers(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	draft := contractfixture.Draft()
	draft.Content["program_profile"] = json.RawMessage(`{"value":100}`)
	row, err := repo.CreateDraft(owner, draft)
	if err != nil {
		t.Fatal(err)
	}
	reportRow := *row
	reportRow.Content = map[string]json.RawMessage{}
	for name, raw := range row.Content {
		reportRow.Content[name] = raw
	}
	reportRow.Content["program_profile"] = json.RawMessage(`{"value":1e2}`)
	ids := contractfixture.Reports(t, archive, &reportRow, nil)
	if _, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: ids}); err != nil {
		t.Fatalf("equivalent JSONB number rejected: %v", err)
	}

	large := contractfixture.Draft()
	large.Content["program_profile"] = json.RawMessage(`{"value":9007199254740993}`)
	row, err = repo.CreateDraft(owner, large)
	if err != nil {
		t.Fatal(err)
	}
	reportRow = *row
	reportRow.Content = map[string]json.RawMessage{}
	for name, raw := range row.Content {
		reportRow.Content[name] = raw
	}
	reportRow.Content["program_profile"] = json.RawMessage(`{"value":9007199254740992}`)
	ids = contractfixture.Reports(t, archive, &reportRow, nil)
	_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: ids})
	if !errors.Is(err, contract.ValidationFailed) || !strings.Contains(err.Error(), "section input") {
		t.Fatalf("adjacent large integers accepted: %v", err)
	}
}

func TestContractValidationReceiptsAreContractScoped(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	rowA := newDraft(t, repo)
	rowB := newDraft(t, repo)
	idsA := contractfixture.Reports(t, archive, rowA, nil)
	dataA, err := archive.Read(idsA[0])
	if err != nil {
		t.Fatal(err)
	}
	var reportA contract.ValidationArtifact
	if err := json.Unmarshal(dataA, &reportA); err != nil {
		t.Fatal(err)
	}
	idsB := contractfixture.Reports(t, archive, rowB, func(a *contract.ValidationArtifact) {
		if a.Section == reportA.Section {
			a.ArtifactID = reportA.ArtifactID
		}
	})
	for _, step := range []struct {
		row *model.ContractRecord
		ids []string
	}{{rowA, idsA}, {rowB, idsB}} {
		if _, err := repo.UpdateStateCAS(verifier, step.row.ContractID, step.row.RowVersion, contract.Validate,
			store.ContractChange{ValidationArtifacts: step.ids}); err != nil {
			t.Fatalf("validation %s: %v", step.row.ContractID, err)
		}
	}
	var count int64
	if err := repo.DB().Model(&model.ContractValidationReceipt{}).Count(&count).Error; err != nil || count != 20 {
		t.Fatalf("receipts are not contract-scoped: count=%d err=%v", count, err)
	}
	var shared int64
	if err := repo.DB().Model(&model.ContractValidationReceipt{}).
		Where("artifact_id = ?", strings.ToLower(reportA.ArtifactID)).Count(&shared).Error; err != nil || shared != 2 {
		t.Fatalf("same UUID must be registered per contract: %d %v", shared, err)
	}
}

func TestContractEvidenceOriginalTypeIsBound(t *testing.T) {
	repo := store.NewTestRepository(t)
	archive := artifact.NewManager(t.TempDir(), repo)
	row := newDraft(t, repo)
	ids := contractfixture.Reports(t, archive, row, nil)
	reportData, err := archive.Read(ids[0])
	if err != nil {
		t.Fatal(err)
	}
	var report contract.ValidationArtifact
	if err := json.Unmarshal(reportData, &report); err != nil {
		t.Fatal(err)
	}
	wrongType, err := archive.Save(
		contract.ValidationEvidenceNamespace(row.ContractID, row.Version, report.Section, row.ContractHash),
		"", artifact.ArtifactSource, []byte(reportSection(t, row, report.Section)))
	if err != nil {
		t.Fatal(err)
	}
	wrongTypeIDs := contractfixture.Reports(t, archive, row, func(a *contract.ValidationArtifact) {
		if a.Section == report.Section {
			a.EvidenceURI = "artifact://" + wrongType.ID + "/sha256:" + wrongType.Hash
		}
	})
	_, wrongErr := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: wrongTypeIDs})
	missingIDs := contractfixture.Reports(t, archive, row, func(a *contract.ValidationArtifact) {
		if a.Section == report.Section {
			a.EvidenceURI = "artifact://missing/sha256:" + strings.Repeat("0", 64)
		}
	})
	_, missingErr := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
		store.ContractChange{ValidationArtifacts: missingIDs})
	if !errors.Is(wrongErr, contract.ValidationFailed) || !errors.Is(missingErr, contract.ValidationFailed) ||
		wrongErr.Error() != missingErr.Error() {
		t.Fatalf("wrong-type original distinguishable: %v / %v", wrongErr, missingErr)
	}
}

func reportSection(t *testing.T, row *model.ContractRecord, section string) []byte {
	t.Helper()
	raw, ok := row.Content[section]
	if !ok {
		t.Fatalf("missing section %s", section)
	}
	return raw
}

func TestContractEvidenceInvalidJSONIsValidationFailure(t *testing.T) {
	for _, section := range []string{"program_profile", "topology"} {
		t.Run(section, func(t *testing.T) {
			repo := store.NewTestRepository(t)
			archive := artifact.NewManager(t.TempDir(), repo)
			row := newDraft(t, repo)
			ids := contractfixture.Reports(t, archive, row, nil)
			invalid, err := archive.Save(
				contract.ValidationEvidenceNamespace(row.ContractID, row.Version, section, row.ContractHash),
				"", artifact.ArtifactMetrics, []byte("{invalid"))
			if err != nil {
				t.Fatal(err)
			}
			badIDs := contractfixture.Reports(t, archive, row, func(a *contract.ValidationArtifact) {
				if a.Section == section {
					a.EvidenceURI = "artifact://" + invalid.ID + "/sha256:" + invalid.Hash
				}
			})
			_, err = repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
				store.ContractChange{ValidationArtifacts: badIDs})
			if !errors.Is(err, contract.ValidationFailed) {
				t.Fatalf("invalid JSON not a validation failure: %v", err)
			}
			if _, err := repo.UpdateStateCAS(verifier, row.ContractID, row.RowVersion, contract.Validate,
				store.ContractChange{ValidationArtifacts: ids}); err != nil {
				t.Fatalf("transaction did not recover after invalid JSON: %v", err)
			}
		})
	}
}
