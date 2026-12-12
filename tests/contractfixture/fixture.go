// Package contractfixture publishes test inputs through the real artifact
// store. The repository and HTTP suites consume the same file-backed reports.
package contractfixture

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"rsi-platform/internal/artifact"
	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
)

var sectionInputs = []struct {
	name, content, producer string
}{
	{"program_profile", `{"entry":"cmd/example","build_id":9007199254740993}`, "adapter"},
	{"environment_resource", `{"cpu_limit":2,"memory_mib":256}`, "worker"},
	{"dependency_hashes", `[{"name":"sample","version":"1.2.3"}]`, "adapter"},
	{"lifecycle_checks", `{"ready_probe":"/health"}`, "worker"},
	{"parameters", `[{"id":"workers","source":"cmd/example/main.go"}]`, "adapter"},
	{"renderers", `[{"kind":"flag","location":"--workers"}]`, "worker"},
	{"test_correctness_benchmark", `{"metric":"latency","unit":"ms"}`, "evaluator"},
	{"dependency_baseline", `{"load":32,"errors":0}`, "worker"},
	{"rollback", `{"probe":"restore-original"}`, "worker"},
	{"topology", `{"components":["server"]}`, "adapter"},
}

func Draft() model.ContractDraft {
	d := model.ContractDraft{
		ProgramID: "fixture-program", SourceCommit: "f367a31", Agent: "discovery", Model: "test-model",
		Hashes: make(map[string]string), Content: make(map[string]json.RawMessage),
	}
	for _, section := range sectionInputs {
		d.Content[section.name] = json.RawMessage(section.content)
	}
	for _, key := range []string{"env_fingerprint", "dependency_hash", "dataset_version_hash", "source_tree_hash", "renderer_policy_hash"} {
		d.Hashes[key] = fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(key)))
	}
	return d
}

// Reports records each validator's input binding. edit can supply an actual
// failed/stale report to exercise rejection at the normal ingestion boundary.
func Reports(t testing.TB, archive *artifact.Manager, row *model.ContractRecord, edit func(*contract.ValidationArtifact)) []string {
	t.Helper()
	var ids []string
	for _, section := range sectionInputs {
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			t.Fatal(err)
		}
		b[6], b[8] = (b[6]&0x0f)|0x40, (b[8]&0x3f)|0x80
		originalContent := row.Content[section.name]
		if len(bytes.TrimSpace(originalContent)) == 0 {
			originalContent = json.RawMessage(section.content)
		}
		original, err := archive.Save(contract.ValidationEvidenceNamespace(row.ContractID, row.Version, section.name, row.ContractHash), "", artifact.ArtifactMetrics, []byte(originalContent))
		if err != nil {
			t.Fatal(err)
		}
		report := contract.ValidationArtifact{
			ArtifactID: fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]),
			Section:    section.name, ContractID: row.ContractID, Version: row.Version, InputHash: row.ContractHash,
			Producer: section.producer, ObservedAt: time.Now().UTC(), Status: "PASS",
			EvidenceURI: "artifact://" + original.ID + "/sha256:" + original.Hash,
		}
		if edit != nil {
			edit(&report)
		}
		data, err := json.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		file, err := archive.Save(contract.ValidationReportNamespace(row.ContractID, row.Version, row.ContractHash), "", artifact.ArtifactTestReport, data)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, file.ID)
	}
	return ids
}
