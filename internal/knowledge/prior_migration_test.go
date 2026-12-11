package knowledge

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"rsi-platform/internal/store"
)

// Exercise the production Migrate in a private schema and roll back the DDL.
// A missing database is a failed integration check.
func TestPriorLegacyMigrationAndHydrate(t *testing.T) {
	db, err := store.Open(store.TestDSNDomain)
	if err != nil {
		t.Fatal(err)
	}
	tx := db.Begin()
	if tx.Error != nil {
		t.Fatal(tx.Error)
	}
	defer tx.Rollback()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	schema := fmt.Sprintf("p5_prior_%d", time.Now().UnixNano())
	must(tx.Exec("CREATE SCHEMA " + schema).Error)
	must(tx.Exec("SET LOCAL search_path TO " + schema).Error)
	must(tx.Exec(`CREATE TABLE knowledge_items (
		id text PRIMARY KEY, knowledge_type varchar(64) NOT NULL, title varchar(512) NOT NULL,
		description text, scope jsonb, evidence jsonb, confidence_level varchar(32) NOT NULL,
		confidence_score double precision, status varchar(32) NOT NULL DEFAULT 'ACTIVE', created_at timestamptz
	)`).Error)
	must(tx.Exec(`INSERT INTO knowledge_items
		(id, knowledge_type, title, description, scope, evidence, confidence_level)
		VALUES ('legacy','VALIDATED_PATTERN','measured','old claim','{"language":["lang"]}',
		'{"source_experiment_ids":["old-exp"]}','K4')`).Error)
	must(store.Migrate(tx))
	repo := store.NewRepository(tx)
	cache := NewStore(repo)
	must(cache.Hydrate())
	old, err := cache.Get("legacy")
	must(err)
	if old.Source != "" || old.Validity != nil || old.Hypothesis != "" || old.ExpectedDelta != nil ||
		len(old.Evidence.ArtifactIDs) != 0 || len(old.Evidence.SourceExperimentIDs) != 1 || old.Evidence.SourceExperimentIDs[0] != "old-exp" {
		t.Fatalf("legacy evidence changed: %+v", old)
	}
	k, ctx := measuredPrior()
	if len(cache.VerifiedPriors(ctx)) != 0 {
		t.Fatal("legacy K4 entered prior retrieval")
	}

	// Exercise conflict-update as well as INSERT. Every P5 column starts empty.
	initial := *old
	initial.ID = k.ID
	must(cache.Create(&initial))
	k.Validity.UnverifiedVersions = []string{"future"}
	must(cache.Create(k))
	must(store.Migrate(tx))
	restored := NewStore(repo)
	must(restored.Hydrate())
	got := restored.VerifiedPriors(ctx)
	if len(got) != 1 || got[0].ID != k.ID || restored.Count() != 2 {
		t.Fatalf("second migration/hydrate: %v, count %d", got, restored.Count())
	}
	got[0].CreatedAt = k.CreatedAt // existing row retains its original creation timestamp
	if !reflect.DeepEqual(got[0], k) {
		t.Fatalf("write-through/hydrate lost data: %+v, want %+v", got[0], k)
	}
	imported := &Knowledge{ID: "adapter-note", Title: "note", Type: TypeStructuredFact, Confidence: Confidence{Level: K1Observed}}
	must(restored.Import(imported))
	must(restored.Deprecate(imported.ID))
	must(NewStore(repo).Import(imported)) // concurrent/repeated startup, before hydration
	must(restored.Deprecate(k.ID))
	must(cache.Hydrate())
	savedImport, err := cache.Get(imported.ID)
	must(err)
	if savedImport.Source != SourceAdapterImport || savedImport.Status != StatusDeprecated {
		t.Fatalf("import overwrote an existing database row: %+v", savedImport)
	}
	if len(cache.VerifiedPriors(ctx)) != 0 {
		t.Fatal("deprecated row revived on hydrate")
	}
}

func TestPriorImportPreservesDeprecation(t *testing.T) {
	s := NewStore()
	k := &Knowledge{ID: "manual", Title: "documented observation", Type: TypeStructuredFact, Confidence: Confidence{Level: K1Observed}}
	if err := s.Import(k); err != nil {
		t.Fatal(err)
	}
	if err := s.Deprecate(k.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Import(k); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(k.ID)
	if err != nil || got.Source != SourceAdapterImport || got.Status != StatusDeprecated {
		t.Fatalf("duplicate import %+v, %v", got, err)
	}
	over, _ := measuredPrior()
	if err := s.Import(over); err == nil {
		t.Fatal("import accepted an experimental K4")
	}
}
