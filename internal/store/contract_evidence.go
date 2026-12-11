package store

import (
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

// Resolve storage paths exclusively from the trusted Artifact Manager index.
// The client supplies index IDs. Only the original TEST_REPORT supplies a verdict.
func (r *Repository) contractEvidence(row *model.ContractRecord, ids []string) ([]contract.ValidationArtifact, error) {
	var files []model.ArtifactRecord
	var issues []error
	if len(ids) > 10 {
		return nil, fmt.Errorf("%w: received %d report references, require ten", contract.ValidationFailed, len(ids))
	}
	if len(ids) != 0 {
		rows, err := r.ArtifactRecordsByID(ids)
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
		issues = append(issues, fmt.Errorf("%w: resolved %d distinct TEST_REPORT files from %d references", contract.ValidationFailed, len(files), len(ids)))
	}
	reports := make([]contract.ValidationArtifact, 0, len(files))
	for _, file := range files {
		var report contract.ValidationArtifact
		if err := readContractArtifact(file, &report); err != nil {
			issues = append(issues, fmt.Errorf("%w: report %s: %v", contract.ValidationFailed, file.ID, err))
			continue
		}
		if err := r.checkOriginalEvidence(report.EvidenceURI); err != nil {
			if !errors.Is(err, contract.ValidationFailed) {
				return nil, err
			}
			issues = append(issues, fmt.Errorf("%s: %w", report.Section, err))
			continue
		}
		report.ReportURI = "artifact://" + file.ID + "/sha256:" + file.Hash
		reports = append(reports, report)
	}
	ordered, err := contract.CheckEvidence(row.ContractID, row.Version, row.ContractHash, row.Hashes, row.Content, reports)
	if err != nil {
		issues = append(issues, err)
	}
	if len(issues) != 0 {
		return nil, errors.Join(issues...)
	}
	return ordered, nil
}

func (r *Repository) bindContractReceipts(reports []contract.ValidationArtifact) error {
	receipts := make([]model.ContractValidationReceipt, 0, len(reports))
	for _, report := range reports {
		_, hash, err := contractArtifactAddress(report.ReportURI)
		if err != nil {
			return err
		}
		receipts = append(receipts, model.ContractValidationReceipt{ArtifactID: strings.ToLower(report.ArtifactID), ReportHash: hash})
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
			if err := r.db.Take(&saved, "artifact_id = ?", receipt.ArtifactID).Error; err != nil {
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

func (r *Repository) checkOriginalEvidence(uri string) error {
	id, sum, err := contractArtifactAddress(uri)
	if err != nil {
		return err
	}
	files, err := r.ArtifactRecordsByID([]string{id})
	if err != nil {
		return err
	}
	if len(files) != 1 || files[0].Hash != sum {
		return fmt.Errorf("%w: no indexed original %s with reviewed digest", contract.ValidationFailed, id)
	}
	if err := readContractArtifact(files[0], nil); err != nil {
		return fmt.Errorf("%w: original %s: %v", contract.ValidationFailed, id, err)
	}
	return nil
}

func readContractArtifact(file model.ArtifactRecord, report *contract.ValidationArtifact) error {
	f, err := os.Open(file.StorageURI)
	if err != nil {
		return errors.New("indexed evidence file unavailable")
	}
	defer f.Close()
	digest := sha256.New()
	if report == nil {
		if _, err := io.Copy(digest, f); err != nil {
			return err
		}
	} else {
		dec := json.NewDecoder(io.TeeReader(f, digest))
		if err := dec.Decode(report); err != nil {
			return fmt.Errorf("invalid original report: %w", err)
		}
		if err := dec.Decode(&json.RawMessage{}); err != io.EOF {
			return errors.New("expected one complete JSON report")
		}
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
