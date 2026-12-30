package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func writeRankingEvalBaselineArtifactManifestVerifyBundle(dir string, report rankingEvalBaselineArtifactManifestVerifyReport) error {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return errors.New("--bundle-dir is required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create ranking baseline verification bundle dir: %w", err)
	}
	if err := writeJSONFile(filepath.Join(dir, "ranking-baseline-manifest-verification.json"), report); err != nil {
		return err
	}
	if err := writeTextFile(filepath.Join(dir, "ranking-baseline-manifest-verification.md"), buildRankingEvalBaselineArtifactManifestVerifyMarkdown(report)); err != nil {
		return err
	}
	if err := writeTextFile(filepath.Join(dir, "ranking-baseline-manifest-annotations.txt"), buildRankingEvalBaselineArtifactManifestFailureAnnotations(report)); err != nil {
		return err
	}
	if err := writeRankingEvalBaselineArtifactManifestVerifyBundleIndex(dir, report, time.Now().UTC()); err != nil {
		return err
	}
	return nil
}

func writeRankingEvalBaselineArtifactManifestVerifyBundleIndex(dir string, report rankingEvalBaselineArtifactManifestVerifyReport, generatedAt time.Time) error {
	status := "passed"
	if !report.OK {
		status = "failed"
	}
	index := rankingEvalBaselineArtifactManifestVerifyBundleIndex{
		Kind:             "contextdb.ranking.baseline.verification_bundle",
		SchemaVersion:    1,
		GeneratedAt:      generatedAt.Format(time.RFC3339),
		Status:           status,
		OK:               report.OK,
		ManifestFile:     report.ManifestFile,
		ContextDBVersion: report.ContextDBVersion,
	}
	for _, artifact := range []struct {
		kind string
		path string
	}{
		{kind: "json_report", path: filepath.Join(dir, "ranking-baseline-manifest-verification.json")},
		{kind: "markdown_summary", path: filepath.Join(dir, "ranking-baseline-manifest-verification.md")},
		{kind: "ci_annotations", path: filepath.Join(dir, "ranking-baseline-manifest-annotations.txt")},
	} {
		item, err := buildRankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact(artifact.kind, artifact.path)
		if err != nil {
			return err
		}
		index.Artifacts = append(index.Artifacts, item)
	}
	return writeJSONFile(filepath.Join(dir, "ranking-baseline-manifest-verification-index.json"), index)
}

func buildRankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact(kind, path string) (rankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return rankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact{}, fmt.Errorf("read ranking baseline verification bundle artifact: %w", err)
	}
	sum := sha256.Sum256(data)
	return rankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact{
		Kind:   kind,
		Path:   path,
		Bytes:  int64(len(data)),
		SHA256: hex.EncodeToString(sum[:]),
	}, nil
}

func verifyRankingEvalBaselineArtifactManifestVerifyBundleIndex(indexPath string) (rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReport, error) {
	indexPath = strings.TrimSpace(indexPath)
	report := rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReport{
		IndexFile: indexPath,
	}
	if indexPath == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--index is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	data, err := os.ReadFile(indexPath)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read ranking baseline verification bundle index: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	var index rankingEvalBaselineArtifactManifestVerifyBundleIndex
	if err := json.Unmarshal(data, &index); err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode ranking baseline verification bundle index: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	report.IndexKind = index.Kind
	report.SchemaVersion = index.SchemaVersion
	report.GeneratedAt = index.GeneratedAt
	report.Status = index.Status
	report.BundleOK = index.OK
	report.ManifestFile = index.ManifestFile
	report.ContextDBVersion = index.ContextDBVersion
	report.TotalArtifacts = len(index.Artifacts)
	if index.Kind != "contextdb.ranking.baseline.verification_bundle" {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported bundle index kind %q", index.Kind))
	}
	if index.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported bundle index schema_version %d", index.SchemaVersion))
	}
	expectedStatus := "failed"
	if index.OK {
		expectedStatus = "passed"
	}
	if index.Status != expectedStatus {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("bundle index status %q does not match ok=%t", index.Status, index.OK))
	}

	seenKinds := map[string]bool{}
	var jsonReport *rankingEvalBaselineArtifactManifestVerifyReport
	for _, artifact := range index.Artifacts {
		item := verifyRankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact(indexPath, artifact)
		seenKinds[item.Kind] = true
		if len(item.ValidationErrors) == 0 {
			report.VerifiedArtifacts++
		} else {
			for _, validationErr := range item.ValidationErrors {
				report.ValidationErrors = append(report.ValidationErrors, bundleIndexValidationPrefix(item, validationErr))
			}
		}
		if artifact.Kind == "json_report" && len(item.ValidationErrors) == 0 {
			parsed, parseErr := readRankingEvalBaselineArtifactManifestVerifyBundleJSONReport(item.ResolvedPath)
			if parseErr != nil {
				msg := parseErr.Error()
				item.ValidationErrors = append(item.ValidationErrors, msg)
				report.ValidationErrors = append(report.ValidationErrors, bundleIndexValidationPrefix(item, msg))
				report.VerifiedArtifacts--
			} else {
				jsonReport = &parsed
			}
		}
		report.ArtifactVerifications = append(report.ArtifactVerifications, item)
	}
	for _, requiredKind := range []string{"json_report", "markdown_summary", "ci_annotations"} {
		if !seenKinds[requiredKind] {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("bundle index missing %s artifact", requiredKind))
		}
	}
	if jsonReport != nil {
		if jsonReport.OK != index.OK {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("bundle index ok=%t does not match JSON report ok=%t", index.OK, jsonReport.OK))
		}
		if strings.TrimSpace(index.ManifestFile) != "" && strings.TrimSpace(jsonReport.ManifestFile) != "" && index.ManifestFile != jsonReport.ManifestFile {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("bundle index manifest_file %q does not match JSON report manifest_file %q", index.ManifestFile, jsonReport.ManifestFile))
		}
		if strings.TrimSpace(index.ContextDBVersion) != "" && strings.TrimSpace(jsonReport.ContextDBVersion) != "" && index.ContextDBVersion != jsonReport.ContextDBVersion {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("bundle index contextdb_version %q does not match JSON report contextdb_version %q", index.ContextDBVersion, jsonReport.ContextDBVersion))
		}
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, fmt.Errorf("ranking baseline verification bundle index failed: %s", strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func verifyRankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact(indexPath string, artifact rankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact) rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReportItem {
	item := rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReportItem{
		Kind:           artifact.Kind,
		Path:           artifact.Path,
		ExpectedBytes:  artifact.Bytes,
		ExpectedSHA256: artifact.SHA256,
	}
	if strings.TrimSpace(item.Kind) == "" {
		item.ValidationErrors = append(item.ValidationErrors, "artifact kind is empty")
	}
	path := strings.TrimSpace(artifact.Path)
	if path == "" {
		item.ValidationErrors = append(item.ValidationErrors, "artifact path is empty")
		return item
	}
	resolvedPath := resolveRankingEvalBaselineVerificationBundleArtifactPath(indexPath, path)
	item.ResolvedPath = resolvedPath
	info, err := os.Stat(resolvedPath)
	if err != nil {
		item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("stat artifact: %v", err))
		return item
	}
	if info.IsDir() {
		item.ValidationErrors = append(item.ValidationErrors, "artifact path is a directory")
		return item
	}
	content, err := os.ReadFile(resolvedPath)
	if err != nil {
		item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("read artifact: %v", err))
		return item
	}
	sum := sha256.Sum256(content)
	item.Exists = true
	item.ActualBytes = int64(len(content))
	item.ActualSHA256 = hex.EncodeToString(sum[:])
	if artifact.Bytes != item.ActualBytes {
		item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("artifact byte size mismatch: expected %d got %d", artifact.Bytes, item.ActualBytes))
	}
	if !strings.EqualFold(strings.TrimSpace(artifact.SHA256), item.ActualSHA256) {
		item.ValidationErrors = append(item.ValidationErrors, "artifact sha256 mismatch")
	}
	return item
}

func resolveRankingEvalBaselineVerificationBundleArtifactPath(indexPath, artifactPath string) string {
	if filepath.IsAbs(artifactPath) {
		return artifactPath
	}
	if _, err := os.Stat(artifactPath); err == nil {
		return artifactPath
	}
	return filepath.Join(filepath.Dir(indexPath), filepath.Base(artifactPath))
}

func readRankingEvalBaselineArtifactManifestVerifyBundleJSONReport(path string) (rankingEvalBaselineArtifactManifestVerifyReport, error) {
	var report rankingEvalBaselineArtifactManifestVerifyReport
	data, err := os.ReadFile(path)
	if err != nil {
		return report, fmt.Errorf("read JSON report: %w", err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, fmt.Errorf("decode JSON report: %w", err)
	}
	return report, nil
}
