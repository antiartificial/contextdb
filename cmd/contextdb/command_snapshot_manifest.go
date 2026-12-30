package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/snapshot"
	"github.com/antiartificial/contextdb/pkg/client"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func writeSnapshotArtifactManifest(path string, opts snapshotArtifactManifestOptions) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	manifest, err := buildSnapshotArtifactManifest(opts)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("encode artifact manifest: %w", err)
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func writeSnapshotPromotionReceipt(path string, opts snapshotPromotionReceiptOptions) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	receipt := buildSnapshotPromotionReceipt(opts)
	data, err := json.MarshalIndent(receipt, "", "  ")
	if err != nil {
		return fmt.Errorf("encode promotion receipt: %w", err)
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

func buildSnapshotPromotionReceipt(opts snapshotPromotionReceiptOptions) snapshotPromotionReceipt {
	return snapshotPromotionReceipt{
		SchemaVersion:    1,
		Namespace:        opts.Namespace,
		BackupFile:       strings.TrimSpace(opts.BackupPath),
		PromotedAt:       opts.ImportedAt.UTC().Format(time.RFC3339),
		ContextDBVersion: buildinfo.Version,
		PromotionNote:    strings.TrimSpace(opts.Note),
		ImportReport:     opts.Report,
	}
}

func verifySnapshotPromotionReceipt(promotionReportPath, manifestPath string) (snapshotPromotionReceiptVerifyReport, error) {
	promotionReportPath = strings.TrimSpace(promotionReportPath)
	manifestPath = strings.TrimSpace(manifestPath)
	if promotionReportPath == "" {
		return snapshotPromotionReceiptVerifyReport{}, fmt.Errorf("--promotion-report is required")
	}
	if manifestPath == "" {
		return snapshotPromotionReceiptVerifyReport{}, fmt.Errorf("--manifest is required")
	}
	receiptData, err := os.ReadFile(promotionReportPath)
	if err != nil {
		return snapshotPromotionReceiptVerifyReport{}, fmt.Errorf("read promotion receipt: %w", err)
	}
	var receipt snapshotPromotionReceipt
	if err := json.Unmarshal(receiptData, &receipt); err != nil {
		return snapshotPromotionReceiptVerifyReport{}, fmt.Errorf("decode promotion receipt: %w", err)
	}
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return snapshotPromotionReceiptVerifyReport{}, fmt.Errorf("read artifact manifest: %w", err)
	}
	var manifest snapshotArtifactManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return snapshotPromotionReceiptVerifyReport{}, fmt.Errorf("decode artifact manifest: %w", err)
	}
	importedRecords := snapshotArtifactCounts{
		Lines:   receipt.ImportReport.Lines,
		Nodes:   receipt.ImportReport.Nodes,
		Edges:   receipt.ImportReport.Edges,
		Sources: receipt.ImportReport.Sources,
	}
	report := snapshotPromotionReceiptVerifyReport{
		PromotionReport:    promotionReportPath,
		Manifest:           manifestPath,
		ReceiptNamespace:   receipt.Namespace,
		ImportNamespace:    receipt.ImportReport.Namespace,
		ReceiptBackupFile:  receipt.BackupFile,
		ManifestBackupFile: manifest.BackupFile,
		ReceiptVersion:     receipt.ContextDBVersion,
		ManifestVersion:    manifest.ContextDBVersion,
		ImportedRecords:    importedRecords,
		ManifestRecords:    manifest.Records,
		PromotedAt:         receipt.PromotedAt,
	}
	if receipt.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported receipt schema_version %d", receipt.SchemaVersion))
	}
	if manifest.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported manifest schema_version %d", manifest.SchemaVersion))
	}
	if strings.TrimSpace(receipt.Namespace) == "" {
		report.ValidationErrors = append(report.ValidationErrors, "receipt namespace is empty")
	}
	if receipt.Namespace != receipt.ImportReport.Namespace {
		report.ValidationErrors = append(report.ValidationErrors, "receipt namespace does not match import report namespace")
	}
	if filepath.Base(strings.TrimSpace(receipt.BackupFile)) != strings.TrimSpace(manifest.BackupFile) {
		report.ValidationErrors = append(report.ValidationErrors, "receipt backup_file does not match manifest backup_file")
	}
	if importedRecords != manifest.Records {
		report.ValidationErrors = append(report.ValidationErrors, "import report record counts do not match manifest record counts")
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, fmt.Errorf("promotion receipt verification failed: %s", strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func verifySnapshotLifecycleSummary(summaryPath string) (snapshotLifecycleVerifyReport, error) {
	summaryPath = strings.TrimSpace(summaryPath)
	if summaryPath == "" {
		return snapshotLifecycleVerifyReport{}, fmt.Errorf("--summary is required")
	}
	summaryData, err := os.ReadFile(summaryPath)
	if err != nil {
		return snapshotLifecycleVerifyReport{}, fmt.Errorf("read lifecycle summary: %w", err)
	}
	var summary snapshotLifecycleSummary
	if err := json.Unmarshal(summaryData, &summary); err != nil {
		return snapshotLifecycleVerifyReport{}, fmt.Errorf("decode lifecycle summary: %w", err)
	}
	baseDir := filepath.Dir(summaryPath)
	backupPath := resolveLifecycleSummaryPath(baseDir, summary.Backup)
	manifestPath := resolveLifecycleSummaryPath(baseDir, summary.Manifest)
	rehearsalPath := resolveLifecycleSummaryPath(baseDir, summary.Rehearsal)
	promotionPath := resolveLifecycleSummaryPath(baseDir, summary.Promotion)
	receiptCheckPath := resolveLifecycleSummaryPath(baseDir, summary.ReceiptCheck)
	report := snapshotLifecycleVerifyReport{
		Summary:      summaryPath,
		Namespace:    summary.Namespace,
		CreatedAt:    summary.CreatedAt,
		Promoted:     summary.Promoted,
		Backup:       backupPath,
		Manifest:     manifestPath,
		Rehearsal:    rehearsalPath,
		Promotion:    promotionPath,
		ReceiptCheck: receiptCheckPath,
	}
	if strings.TrimSpace(summary.Namespace) == "" {
		report.ValidationErrors = append(report.ValidationErrors, "namespace is empty")
	}
	if strings.TrimSpace(summary.CreatedAt) == "" {
		report.ValidationErrors = append(report.ValidationErrors, "created_at is empty")
	}
	report.BackupExists = lifecycleFileExists(backupPath)
	if !report.BackupExists {
		report.ValidationErrors = append(report.ValidationErrors, "backup file is missing")
	}
	report.ManifestExists = lifecycleFileExists(manifestPath)
	if !report.ManifestExists {
		report.ValidationErrors = append(report.ValidationErrors, "manifest file is missing")
	}
	if report.BackupExists && report.ManifestExists {
		manifestReport, err := verifySnapshotArtifactManifest(manifestPath, backupPath)
		report.ManifestOK = manifestReport.OK
		if err != nil {
			report.ValidationErrors = append(report.ValidationErrors, err.Error())
		}
		if manifestReport.OK && strings.TrimSpace(manifestReport.Manifest) != "" {
			var manifest snapshotArtifactManifest
			if err := readJSONFile(manifestPath, &manifest); err != nil {
				report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode artifact manifest: %v", err))
			} else if strings.TrimSpace(manifest.Namespace) != "" && manifest.Namespace != summary.Namespace {
				report.ValidationErrors = append(report.ValidationErrors, "manifest namespace does not match lifecycle namespace")
			}
		}
	}
	report.RehearsalExists = lifecycleFileExists(rehearsalPath)
	if !report.RehearsalExists {
		report.ValidationErrors = append(report.ValidationErrors, "rehearsal report is missing")
	} else {
		var rehearsal snapshotRehearsalReport
		if err := readJSONFile(rehearsalPath, &rehearsal); err != nil {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode rehearsal report: %v", err))
		} else {
			report.RehearsalOK = rehearsal.OK && rehearsal.Verification.OK
			if !report.RehearsalOK {
				report.ValidationErrors = append(report.ValidationErrors, "rehearsal report is not ok")
			}
		}
	}
	if summary.Promoted {
		report.PromotionExists = lifecycleFileExists(promotionPath)
		if !report.PromotionExists {
			report.ValidationErrors = append(report.ValidationErrors, "promotion receipt is missing")
		}
		report.ReceiptCheckOK = false
		if !lifecycleFileExists(receiptCheckPath) {
			report.ValidationErrors = append(report.ValidationErrors, "receipt verification report is missing")
		} else {
			var receiptCheck snapshotPromotionReceiptVerifyReport
			if err := readJSONFile(receiptCheckPath, &receiptCheck); err != nil {
				report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode receipt verification report: %v", err))
			} else {
				report.ReceiptCheckOK = receiptCheck.OK
				if !receiptCheck.OK {
					report.ValidationErrors = append(report.ValidationErrors, "receipt verification report is not ok")
				}
			}
		}
		if report.PromotionExists && report.ManifestExists {
			promotionReport, err := verifySnapshotPromotionReceipt(promotionPath, manifestPath)
			report.PromotionOK = promotionReport.OK
			if err != nil {
				report.ValidationErrors = append(report.ValidationErrors, err.Error())
			}
			if promotionReport.OK && promotionReport.ImportNamespace != summary.Namespace {
				report.ValidationErrors = append(report.ValidationErrors, "promotion namespace does not match lifecycle namespace")
			}
		}
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, fmt.Errorf("lifecycle summary verification failed: %s", strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func resolveLifecycleSummaryPath(baseDir, path string) string {
	path = strings.TrimSpace(path)
	if path == "" || filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(baseDir, path)
}

func lifecycleFileExists(path string) bool {
	if strings.TrimSpace(path) == "" {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func buildSnapshotArtifactManifest(opts snapshotArtifactManifestOptions) (snapshotArtifactManifest, error) {
	backupPath := strings.TrimSpace(opts.BackupPath)
	if backupPath == "" || backupPath == "-" {
		return snapshotArtifactManifest{}, fmt.Errorf("--manifest requires --out to be a file path")
	}
	data, err := os.ReadFile(backupPath)
	if err != nil {
		return snapshotArtifactManifest{}, fmt.Errorf("read backup for artifact manifest: %w", err)
	}
	counts, err := countSnapshotArtifactRecords(data)
	if err != nil {
		return snapshotArtifactManifest{}, err
	}
	sum := sha256.Sum256(data)
	return snapshotArtifactManifest{
		SchemaVersion:    1,
		Namespace:        opts.Namespace,
		BackupFile:       filepath.Base(backupPath),
		BackupBytes:      int64(len(data)),
		ChecksumSHA256:   hex.EncodeToString(sum[:]),
		CreatedAt:        opts.CreatedAt.UTC().Format(time.RFC3339),
		ContextDBVersion: buildinfo.Version,
		BackupMarker:     strings.TrimSpace(opts.BackupMarker),
		Records:          counts,
	}, nil
}

func verifySnapshotArtifactManifest(manifestPath, backupPath string) (snapshotArtifactVerifyReport, error) {
	manifestPath = strings.TrimSpace(manifestPath)
	if manifestPath == "" {
		return snapshotArtifactVerifyReport{}, fmt.Errorf("--manifest is required")
	}
	manifestData, err := os.ReadFile(manifestPath)
	if err != nil {
		return snapshotArtifactVerifyReport{}, fmt.Errorf("read artifact manifest: %w", err)
	}
	var manifest snapshotArtifactManifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		return snapshotArtifactVerifyReport{}, fmt.Errorf("decode artifact manifest: %w", err)
	}
	backupPath = strings.TrimSpace(backupPath)
	if backupPath == "" {
		if strings.TrimSpace(manifest.BackupFile) == "" {
			return snapshotArtifactVerifyReport{}, fmt.Errorf("manifest backup_file is empty; pass --in")
		}
		backupPath = filepath.Join(filepath.Dir(manifestPath), manifest.BackupFile)
	}
	backupData, err := os.ReadFile(backupPath)
	if err != nil {
		return snapshotArtifactVerifyReport{}, fmt.Errorf("read backup: %w", err)
	}
	counts, err := countSnapshotArtifactRecords(backupData)
	if err != nil {
		return snapshotArtifactVerifyReport{}, err
	}
	sum := sha256.Sum256(backupData)
	actualSHA := hex.EncodeToString(sum[:])
	report := snapshotArtifactVerifyReport{
		Manifest:         manifestPath,
		BackupFile:       backupPath,
		ExpectedBytes:    manifest.BackupBytes,
		ActualBytes:      int64(len(backupData)),
		ExpectedSHA256:   manifest.ChecksumSHA256,
		ActualSHA256:     actualSHA,
		ExpectedRecords:  manifest.Records,
		ActualRecords:    counts,
		ContextDBVersion: buildinfo.Version,
		ManifestVersion:  manifest.ContextDBVersion,
		SchemaVersion:    manifest.SchemaVersion,
	}
	if manifest.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported schema_version %d", manifest.SchemaVersion))
	}
	if manifest.BackupBytes != report.ActualBytes {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("backup_bytes mismatch: manifest=%d actual=%d", manifest.BackupBytes, report.ActualBytes))
	}
	if !strings.EqualFold(strings.TrimSpace(manifest.ChecksumSHA256), actualSHA) {
		report.ValidationErrors = append(report.ValidationErrors, "checksum_sha256 mismatch")
	}
	if manifest.Records != counts {
		report.ValidationErrors = append(report.ValidationErrors, "record counts mismatch")
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, fmt.Errorf("artifact manifest verification failed: %s", strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func rehearseSnapshotRestore(ctx context.Context, db *client.DB, namespace, manifestPath, backupPath string) (snapshotRehearsalReport, error) {
	verifyReport, err := verifySnapshotArtifactManifest(manifestPath, backupPath)
	report := snapshotRehearsalReport{
		Namespace:       namespace,
		RehearsedAt:     time.Now().UTC().Format(time.RFC3339),
		TargetNamespace: namespace,
		Verification:    verifyReport,
	}
	if err != nil {
		return report, err
	}
	report.RecommendedImportCommand = recommendedSnapshotImportCommand(namespace, verifyReport.BackupFile)
	in, closeIn, err := inputReader(verifyReport.BackupFile)
	if err != nil {
		return report, err
	}
	defer closeIn()
	restoreReport, err := db.ValidateSnapshotReport(ctx, namespace, in)
	report.Restore = restoreReport
	report.OK = err == nil
	if err != nil {
		return report, err
	}
	return report, nil
}

func recommendedSnapshotImportCommand(namespace, backupPath string) string {
	return "contextdb snapshot import --namespace " + shellQuote(namespace) + " --in " + shellQuote(backupPath) + " --report"
}

func countSnapshotArtifactRecords(data []byte) (snapshotArtifactCounts, error) {
	c, err := snapshot.CountArtifactRecords(data)
	if err != nil {
		return snapshotArtifactCounts{}, err
	}
	return snapshotArtifactCounts{
		Lines:   c.Lines,
		Nodes:   c.Nodes,
		Edges:   c.Edges,
		Sources: c.Sources,
	}, nil
}
