package controlplane

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"rsi-platform/internal/knowledge"
)

func TestKnowledgeCatalogHTTP(t *testing.T) {
	svc := NewKnowledgeService()
	router := gin.New()
	router.GET("/api/v1/knowledge", svc.ListHTTP)
	request := func(kind string) []map[string]any {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/knowledge?type="+kind, nil))
		var response struct {
			Items []map[string]any `json:"items"`
		}
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Items == nil {
			t.Fatalf("response %d %s", w.Code, w.Body)
		}
		return response.Items
	}
	if rows := request("pattern"); len(rows) != 0 {
		t.Fatal(rows)
	}
	item := &knowledge.Knowledge{ID: "doc", Title: "tuning note", Type: knowledge.TypeStructuredFact,
		Confidence: knowledge.Confidence{Level: knowledge.K1Observed}}
	if err := svc.Import([]*knowledge.Knowledge{item}); err != nil {
		t.Fatal(err)
	}
	if rows := request("issue"); len(rows) != 1 || rows[0]["source"] != "ADAPTER_IMPORT" || rows[0]["validity"] != nil {
		t.Fatalf("imported fact: %v", rows)
	}

	ctx := knowledge.PriorContext{ProgramID: "p", Language: "lang", Runtime: "local", Version: "1", Parameters: []string{"p"}}
	pattern := knowledge.ExtractKnowledge(knowledge.ExperimentOutcome{
		TaskID: "t", ExperimentID: "e", CandidateID: "c", Config: map[string]any{"p": 2},
		Correctness: true, Classification: "PARETO_OPTIMAL", Baseline: map[string]float64{"cost": 5},
		Metrics: map[string]float64{"cost": 2}, ArtifactIDs: []string{"a"}, Context: ctx,
	})[0]
	if err := svc.store.Create(pattern); err != nil {
		t.Fatal(err)
	}
	rows := request("pattern")
	if len(rows) != 1 {
		t.Fatal(rows)
	}
	row := rows[0]
	for _, key := range []string{"knowledge_id", "knowledge_type", "title", "description", "scope", "confidence", "status", "created_at", "source", "hypothesis", "expected_delta", "evidence", "validity"} {
		if _, ok := row[key]; !ok {
			t.Errorf("catalog lost %s: %v", key, row)
		}
	}
	if row["scope"].(map[string]any)["program_id"] != "p" || row["expected_delta"].(map[string]any)["cost"] != float64(-3) ||
		row["evidence"].(map[string]any)["source_task_id"] != "t" {
		t.Fatalf("incorrect measured record: %v", row)
	}
	legacy := &knowledge.Knowledge{
		ID: "legacy", Type: knowledge.TypeValidatedPattern, Title: "old history",
		Confidence: knowledge.Confidence{Level: knowledge.K4Validated},
		Evidence:   knowledge.Evidence{SourceExperimentIDs: []string{"old-experiment"}},
	}
	if err := svc.store.Create(legacy); err != nil {
		t.Fatal(err)
	}
	history := request("history")
	if len(history) != 3 {
		t.Fatalf("history rows: %v", history)
	}
	for _, item := range history {
		if item["knowledge_id"] == legacy.ID {
			if item["source"] != nil || item["validity"] != nil {
				t.Fatalf("catalog invented legacy provenance: %v", item)
			}
			return
		}
	}
	t.Fatal("legacy K4 missing from history")
}
