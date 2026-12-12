package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"gorm.io/gorm/clause"

	"rsi-platform/internal/contract"
	"rsi-platform/internal/model"
)

// contractOriginalTypes are the artifact kinds that may serve as a section's
// original observation. Everything else (including a TEST_REPORT) is rejected
// with the same generic error as a missing original.
var contractOriginalTypes = map[string]bool{
	"METRICS": true, "PROFILE": true, "BENCHMARK": true, "BUILD_LOG": true, "ENVIRONMENT": true,
}

// Resolve storage paths exclusively from the trusted Artifact Manager index.
// The client supplies index IDs. Only the original TEST_REPORT supplies a verdict.
func (r *Repository) contractEvidence(row *model.ContractRecord, ids []string) ([]contract.ValidationArtifact, error) {
	var files []model.ArtifactRecord
	var issues []error
	if len(ids) > 10 {
		return nil, fmt.Errorf("%w: received %d report references, require ten", contract.ValidationFailed, len(ids))
	}
	if len(ids) != 0 {
		rows, err := r.ArtifactRecordsInNamespace(ids, contract.ValidationReportNamespace(row.ContractID, row.Version, row.ContractHash))
		if err != nil {
			return nil, err
		}
		for _, file := range rows {
			if file.Type == "TEST_REPORT" {
				files = append(files, file)
			}
		}
	}
	if len(files) != len(ids) {
		// Missing, foreign and wrong-type references must be indistinguishable
		// to the caller; otherwise the error body becomes an existence oracle.
		return nil, fmt.Errorf("%w: validation evidence unavailable", contract.ValidationFailed)
	}
	reports := make([]contract.ValidationArtifact, 0, len(files))
	for _, file := range files {
		var report contract.ValidationArtifact
		if err := readContractArtifact(file, &report); err != nil {
			issues = append(issues, fmt.Errorf("%w: report %s: %v", contract.ValidationFailed, file.ID, err))
			continue
		}
		report.ReportURI = "artifact://" + file.ID + "/sha256:" + file.Hash
		reports = append(reports, report)
	}
	if len(issues) != 0 {
		return nil, errors.Join(issues...)
	}
	// Structural checks (sections, duplicates, envelope fields) come first;
	// only reports that identify the contract/version/input can prove provenance.
	ordered, err := contract.CheckEvidence(row.ContractID, row.Version, row.ContractHash, row.Hashes, row.Content, reports)
	if err != nil {
		return nil, err
	}
	for _, report := range ordered {
		if err := r.checkOriginalEvidence(report.EvidenceURI, row.ContractID, row.Version, report.Section, row.ContractHash, row.Content[report.Section]); err != nil {
			// Return immediately: a PostgreSQL JSONB cast error aborts the
			// transaction; continuing would surface a misleading 500.
			return nil, err
		}
	}
	return ordered, nil
}

func (r *Repository) bindContractReceipts(contractID string, reports []contract.ValidationArtifact) error {
	receipts := make([]model.ContractValidationReceipt, 0, len(reports))
	for _, report := range reports {
		_, hash, err := contractArtifactAddress(report.ReportURI)
		if err != nil {
			return err
		}
		receipts = append(receipts, model.ContractValidationReceipt{ContractID: contractID, ArtifactID: strings.ToLower(report.ArtifactID), ReportHash: hash})
	}
	// Acquire UUIDs in a common order even for overlapping report batches.
	sort.Slice(receipts, func(i, j int) bool { return receipts[i].ArtifactID < receipts[j].ArtifactID })
	for _, receipt := range receipts {
		res := r.db.Clauses(clause.OnConflict{DoNothing: true}).Create(&receipt)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			var saved model.ContractValidationReceipt
			if err := r.db.Take(&saved, "contract_id = ? AND artifact_id = ?", receipt.ContractID, receipt.ArtifactID).Error; err != nil {
				return err
			}
			if saved.ReportHash != receipt.ReportHash {
				return fmt.Errorf("%w: artifact_id %s already identifies a different report", contract.ValidationFailed, receipt.ArtifactID)
			}
		}
	}
	return nil
}

func contractArtifactAddress(uri string) (string, string, error) {
	body, ok := strings.CutPrefix(uri, "artifact://")
	id, sum, hasHash := strings.Cut(body, "/sha256:")
	if !ok || !hasHash || id == "" || strings.Contains(id, "/") || len(sum) != 64 || strings.ToLower(sum) != sum {
		return "", "", fmt.Errorf("%w: invalid evidence address", contract.ValidationFailed)
	}
	if _, err := hex.DecodeString(sum); err != nil {
		return "", "", fmt.Errorf("%w: invalid evidence digest", contract.ValidationFailed)
	}
	return id, sum, nil
}

func (r *Repository) checkOriginalEvidence(uri, contractID, version, section, inputHash string, expected json.RawMessage) error {
	id, sum, err := contractArtifactAddress(uri)
	if err != nil {
		return err
	}
	files, err := r.ArtifactRecordsInNamespace([]string{id}, contract.ValidationEvidenceNamespace(contractID, version, section, inputHash))
	if err != nil {
		return err
	}
	if len(files) != 1 || files[0].Hash != sum || !contractOriginalTypes[files[0].Type] {
		// A foreign, missing or wrong-type original must look identical to the caller.
		return fmt.Errorf("%w: validation evidence unavailable", contract.ValidationFailed)
	}
	data, err := readArtifactBytes(files[0])
	if err != nil {
		return fmt.Errorf("%w: original %s: %v", contract.ValidationFailed, id, err)
	}
	actual, err := r.canonicalJSONB(data)
	if err != nil {
		return fmt.Errorf("%w: original %s is not a JSON observation", contract.ValidationFailed, id)
	}
	want, err := r.canonicalJSONB(expected)
	if err != nil || actual != want {
		return fmt.Errorf("%w: original %s does not match the section input", contract.ValidationFailed, id)
	}
	return nil
}

// canonicalJSONB uses the same PostgreSQL JSONB representation as the contract
// digest, so 1e2 and 100 compare equal while distinct large integers do not.
func (r *Repository) canonicalJSONB(raw []byte) (string, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return "", errors.New("empty JSON")
	}
	var out string
	if err := r.db.Raw(`SELECT CAST(CAST(? AS jsonb) AS text)`, string(raw)).Scan(&out).Error; err != nil {
		return "", err
	}
	return out, nil
}

func readArtifactBytes(file model.ArtifactRecord) ([]byte, error) {
	data, err := os.ReadFile(file.StorageURI)
	if err != nil {
		return nil, errors.New("indexed evidence file unavailable")
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != file.Hash {
		return nil, errors.New("original evidence digest differs from the index")
	}
	return data, nil
}

func readContractArtifact(file model.ArtifactRecord, report *contract.ValidationArtifact) error {
	f, err := os.Open(file.StorageURI)
	if err != nil {
		return errors.New("indexed evidence file unavailable")
	}
	defer f.Close()
	digest := sha256.New()
	dec := json.NewDecoder(io.TeeReader(f, digest))
	if err := dec.Decode(report); err != nil {
		return fmt.Errorf("invalid original report: %w", err)
	}
	if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
		return errors.New("expected one complete JSON report")
	}
	sum := hex.EncodeToString(digest.Sum(nil))
	if sum != file.Hash {
		return errors.New("original evidence digest differs from the index")
	}
	return nil
}

// Re-open the exact reports that were validated. Replacing an index entry or
// losing a file after validation must prevent approval of the old receipt.
func (r *Repository) recheckContractEvidence(row *model.ContractRecord) error {
	ids := make([]string, 0, len(row.ValidationArtifacts))
	for _, a := range row.ValidationArtifacts {
		id, _, err := contractArtifactAddress(a.ReportURI)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	verified, err := r.contractEvidence(row, ids)
	if err != nil {
		return err
	}
	for i, a := range verified {
		if a.ReportURI != row.ValidationArtifacts[i].ReportURI || a.EvidenceURI != row.ValidationArtifacts[i].EvidenceURI || a.ArtifactID != row.ValidationArtifacts[i].ArtifactID {
			return fmt.Errorf("%w: stored evidence changed for %s", contract.ValidationFailed, a.Section)
		}
	}
	row.ValidationArtifacts = verified
	return nil
}
