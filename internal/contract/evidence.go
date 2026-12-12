package contract

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"rsi-platform/internal/model"
)

type ValidationArtifact = model.ContractValidationArtifact

var sections = [...]string{
	"program_profile", "environment_resource", "dependency_hashes", "lifecycle_checks", "parameters",
	"renderers", "test_correctness_benchmark", "dependency_baseline", "rollback", "topology",
}

// ValidationReportNamespace binds a TEST_REPORT artifact to the exact contract
// version and input hash it was produced for. The namespace is checked from the
// trusted artifact index before the report file is opened.
func ValidationReportNamespace(contractID, version, inputHash string) string {
	return validationNamespace("report", contractID, version, "", inputHash)
}

// ValidationEvidenceNamespace binds a section's original observation to the
// same contract version/input hash and section. An observation saved for an
// older input therefore cannot vouch for a revised draft even when the section
// bytes are unchanged (e.g. a source_commit-only edit).
func ValidationEvidenceNamespace(contractID, version, section, inputHash string) string {
	return validationNamespace("evidence", contractID, version, section, inputHash)
}

func validationNamespace(kind, contractID, version, section, inputHash string) string {
	sum := sha256.Sum256([]byte(kind + "\x00" + contractID + "\x00" + version + "\x00" + section + "\x00" + inputHash))
	return "contract-validation-" + hex.EncodeToString(sum[:])
}

var artifactUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var sha256Digest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// JSONB content sections are nonempty objects or lists. Their actual checks
// (including source evidence, renderer and baseline results) come from reports.
func populated(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return false
	}
	switch raw[0] {
	case '{':
		var fields map[string]json.RawMessage
		return json.Unmarshal(raw, &fields) == nil && len(fields) > 0
	case '[':
		var entries []json.RawMessage
		return json.Unmarshal(raw, &entries) == nil && len(entries) > 0
	}
	return false
}

func checkReport(a ValidationArtifact, id, version, hash string) error {
	if !artifactUUID.MatchString(a.ArtifactID) || a.ContractID != id || a.Version != version || a.InputHash != hash {
		return fmt.Errorf("artifact %q does not identify this version and input", a.ArtifactID)
	}
	if a.ObservedAt.IsZero() || a.EvidenceURI == "" {
		return fmt.Errorf("artifact %s lacks observation time or evidence URI", a.ArtifactID)
	}
	switch a.Producer {
	case "worker", "adapter", "evaluator":
	case "human":
		if strings.TrimSpace(a.HumanRole) == "" || strings.TrimSpace(a.SessionID) == "" {
			return fmt.Errorf("human report requires role and session_id")
		}
	default:
		return fmt.Errorf("unknown producer %q", a.Producer)
	}
	switch a.Status {
	case "PASS":
		if a.FailureCode != "" {
			return fmt.Errorf("PASS carries failure_code %q", a.FailureCode)
		}
	case "FAIL", "BLOCKED":
		if strings.TrimSpace(a.FailureCode) == "" {
			return fmt.Errorf("%s requires failure_code", a.Status)
		}
		return fmt.Errorf("%s (%s)", a.Status, a.FailureCode)
	default:
		return fmt.Errorf("unknown status %q", a.Status)
	}
	return nil
}

// CheckEvidence returns reports in review order and identifies all missing or
// failed sections. No state change may consume the partial result of a failure.
func CheckEvidence(id, version, hash string, hashes map[string]string, content map[string]json.RawMessage, reports []ValidationArtifact) ([]ValidationArtifact, error) {
	var issues []string
	for _, key := range []string{"env_fingerprint", "dependency_hash", "dataset_version_hash", "source_tree_hash", "renderer_policy_hash"} {
		if !sha256Digest.MatchString(hashes[key]) {
			issues = append(issues, "missing or invalid "+key)
		}
	}
	var profile struct {
		SourceType string `json:"source_type"`
	}
	if raw := content["program_profile"]; len(raw) != 0 {
		if err := json.Unmarshal(raw, &profile); err != nil {
			issues = append(issues, "invalid program_profile")
		}
	}
	if image, present := hashes["image_digest"]; (present || strings.EqualFold(profile.SourceType, "docker")) && !sha256Digest.MatchString(image) {
		issues = append(issues, "missing or invalid image_digest")
	}
	bySection := make(map[string]ValidationArtifact, len(reports))
	ids := make(map[string]bool, len(reports))
	for _, a := range reports {
		key := strings.ToLower(a.ArtifactID)
		if _, exists := bySection[a.Section]; exists || ids[key] {
			issues = append(issues, "duplicate section or artifact_id: "+a.Section)
		}
		bySection[a.Section], ids[key] = a, true
	}
	if len(reports) != len(sections) {
		issues = append(issues, fmt.Sprintf("received %d reports, require %d", len(reports), len(sections)))
	}
	ordered := make([]ValidationArtifact, 0, len(sections))
	for _, section := range sections {
		if !populated(content[section]) {
			issues = append(issues, "missing content: "+section)
		}
		a, ok := bySection[section]
		if !ok {
			issues = append(issues, "missing report: "+section)
			continue
		}
		if err := checkReport(a, id, version, hash); err != nil {
			issues = append(issues, section+": "+err.Error())
		}
		ordered = append(ordered, a)
	}
	if len(issues) != 0 {
		return nil, fmt.Errorf("%w: %s", ValidationFailed, strings.Join(issues, ", "))
	}
	return ordered, nil
}
