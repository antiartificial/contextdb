package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestWriteBackupMarker(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), ".last-backup")
	at := time.Date(2026, 5, 30, 18, 30, 0, 0, time.FixedZone("test", -5*60*60))

	err := writeBackupMarker(path, at)

	is.NoErr(err)
	data, err := os.ReadFile(path)
	is.NoErr(err)
	is.Equal(string(data), "2026-05-30T23:30:00Z\n")
}
func TestBuildSnapshotArtifactManifest(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	backup := filepath.Join(dir, "my-app-20260530T233000Z.ndjson")
	data := []byte(`{"type":"node","data":{"id":"550e8400-e29b-41d4-a716-446655440000"}}
{"type":"edge","data":{"id":"660e8400-e29b-41d4-a716-446655440000"}}
{"type":"source","data":{"id":"docs"}}
`)
	is.NoErr(os.WriteFile(backup, data, 0o644))
	at := time.Date(2026, 5, 30, 18, 30, 0, 0, time.FixedZone("test", -5*60*60))

	manifest, err := buildSnapshotArtifactManifest(snapshotArtifactManifestOptions{
		Namespace:    "my-app",
		BackupPath:   backup,
		BackupMarker: filepath.Join(dir, ".last-backup"),
		CreatedAt:    at,
	})

	is.NoErr(err)
	is.Equal(manifest.SchemaVersion, 1)
	is.Equal(manifest.Namespace, "my-app")
	is.Equal(manifest.BackupFile, "my-app-20260530T233000Z.ndjson")
	is.Equal(manifest.BackupBytes, int64(len(data)))
	is.Equal(manifest.ChecksumSHA256, "0094fb7d1c81b4f5d561d1f90010f07a2abb51dbd6b7506594e0223154d23012")
	is.Equal(manifest.CreatedAt, "2026-05-30T23:30:00Z")
	is.Equal(manifest.ContextDBVersion, buildinfo.Version)
	is.Equal(manifest.Records.Lines, 3)
	is.Equal(manifest.Records.Nodes, 1)
	is.Equal(manifest.Records.Edges, 1)
	is.Equal(manifest.Records.Sources, 1)
}
func TestBuildSnapshotArtifactManifestRequiresFileOutput(t *testing.T) {
	is := is.New(t)

	_, err := buildSnapshotArtifactManifest(snapshotArtifactManifestOptions{
		Namespace:  "my-app",
		BackupPath: "-",
		CreatedAt:  time.Now(),
	})

	is.True(err != nil)
}
func TestVerifySnapshotArtifactManifest(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	backup := filepath.Join(dir, "my-app.ndjson")
	manifestPath := filepath.Join(dir, "my-app.manifest.json")
	data := []byte(`{"type":"node","data":{"id":"550e8400-e29b-41d4-a716-446655440000"}}
`)
	is.NoErr(os.WriteFile(backup, data, 0o644))
	manifest, err := buildSnapshotArtifactManifest(snapshotArtifactManifestOptions{
		Namespace:  "my-app",
		BackupPath: backup,
		CreatedAt:  time.Date(2026, 5, 30, 18, 30, 0, 0, time.UTC),
	})
	is.NoErr(err)
	manifestData, err := json.Marshal(manifest)
	is.NoErr(err)
	is.NoErr(os.WriteFile(manifestPath, manifestData, 0o644))

	report, err := verifySnapshotArtifactManifest(manifestPath, "")

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.BackupFile, backup)
	is.Equal(report.ActualBytes, int64(len(data)))
	is.Equal(report.ActualRecords.Nodes, 1)
	is.Equal(len(report.ValidationErrors), 0)
}
func TestVerifySnapshotArtifactManifestRejectsChecksumMismatch(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	backup := filepath.Join(dir, "my-app.ndjson")
	manifestPath := filepath.Join(dir, "my-app.manifest.json")
	is.NoErr(os.WriteFile(backup, []byte(`{"type":"node","data":{}}
`), 0o644))
	manifest, err := buildSnapshotArtifactManifest(snapshotArtifactManifestOptions{
		Namespace:  "my-app",
		BackupPath: backup,
		CreatedAt:  time.Now(),
	})
	is.NoErr(err)
	manifestData, err := json.Marshal(manifest)
	is.NoErr(err)
	is.NoErr(os.WriteFile(manifestPath, manifestData, 0o644))
	is.NoErr(os.WriteFile(backup, []byte(`{"type":"source","data":{}}
`), 0o644))

	report, err := verifySnapshotArtifactManifest(manifestPath, backup)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(len(report.ValidationErrors) > 0)
}
func TestRehearseSnapshotRestore(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	src := client.MustOpen(client.Options{})
	defer src.Close()
	dst := client.MustOpen(client.Options{})
	defer dst.Close()
	ns := src.Namespace("my-app", "general")
	_, err := ns.Write(ctx, client.WriteRequest{
		Content:    "restore rehearsal checks backup before dry-run import",
		SourceID:   "test",
		Confidence: 0.9,
		Vector:     []float32{0.1, 0.2, 0.3},
	})
	is.NoErr(err)
	backup := filepath.Join(dir, "my-app.ndjson")
	manifestPath := filepath.Join(dir, "my-app.manifest.json")
	out, err := os.Create(backup)
	is.NoErr(err)
	is.NoErr(src.ExportSnapshot(ctx, "my-app", out))
	is.NoErr(out.Close())
	is.NoErr(writeSnapshotArtifactManifest(manifestPath, snapshotArtifactManifestOptions{
		Namespace:  "my-app",
		BackupPath: backup,
		CreatedAt:  time.Now(),
	}))

	report, err := rehearseSnapshotRestore(ctx, dst, "restore-preview", manifestPath, "")

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.Verification.OK)
	is.Equal(report.Namespace, "restore-preview")
	is.Equal(report.TargetNamespace, "restore-preview")
	is.True(report.RehearsedAt != "")
	is.Equal(report.RecommendedImportCommand, "contextdb snapshot import --namespace 'restore-preview' --in '"+backup+"' --report")
	is.Equal(report.Restore.DryRun, true)
	is.True(report.Restore.Nodes > 0)
	is.True(report.Restore.NewNodes > 0)
}
func TestRecommendedSnapshotImportCommandQuotesValues(t *testing.T) {
	is := is.New(t)

	command := recommendedSnapshotImportCommand("restore preview", "/tmp/aaron's backup.ndjson")

	is.Equal(command, "contextdb snapshot import --namespace 'restore preview' --in '/tmp/aaron'\"'\"'s backup.ndjson' --report")
}
func TestBuildSnapshotPromotionReceipt(t *testing.T) {
	is := is.New(t)
	at := time.Date(2026, 5, 30, 18, 30, 0, 0, time.FixedZone("test", -5*60*60))

	receipt := buildSnapshotPromotionReceipt(snapshotPromotionReceiptOptions{
		Namespace:  "prod",
		BackupPath: " backup.ndjson ",
		Note:       " promoted after rehearsal ",
		ImportedAt: at,
		Report: client.SnapshotReport{
			Namespace: "prod",
			Nodes:     3,
			NewNodes:  2,
		},
	})

	is.Equal(receipt.SchemaVersion, 1)
	is.Equal(receipt.Namespace, "prod")
	is.Equal(receipt.BackupFile, "backup.ndjson")
	is.Equal(receipt.PromotedAt, "2026-05-30T23:30:00Z")
	is.Equal(receipt.ContextDBVersion, buildinfo.Version)
	is.Equal(receipt.PromotionNote, "promoted after rehearsal")
	is.Equal(receipt.ImportReport.Nodes, 3)
	is.Equal(receipt.ImportReport.NewNodes, 2)
}
func TestWriteSnapshotPromotionReceipt(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "promotion.json")

	err := writeSnapshotPromotionReceipt(path, snapshotPromotionReceiptOptions{
		Namespace:  "prod",
		BackupPath: "backup.ndjson",
		ImportedAt: time.Date(2026, 5, 30, 23, 30, 0, 0, time.UTC),
		Report:     client.SnapshotReport{Namespace: "prod", Nodes: 1},
	})

	is.NoErr(err)
	data, err := os.ReadFile(path)
	is.NoErr(err)
	var receipt snapshotPromotionReceipt
	is.NoErr(json.Unmarshal(data, &receipt))
	is.Equal(receipt.Namespace, "prod")
	is.Equal(receipt.ImportReport.Nodes, 1)
}
func TestVerifySnapshotPromotionReceipt(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "backup.manifest.json")
	receiptPath := filepath.Join(dir, "promotion.json")
	manifest := snapshotArtifactManifest{
		SchemaVersion:    1,
		Namespace:        "source",
		BackupFile:       "backup.ndjson",
		BackupBytes:      100,
		ChecksumSHA256:   "abc",
		CreatedAt:        "2026-05-30T23:00:00Z",
		ContextDBVersion: buildinfo.Version,
		Records:          snapshotArtifactCounts{Lines: 3, Nodes: 2, Edges: 1},
	}
	manifestData, err := json.Marshal(manifest)
	is.NoErr(err)
	is.NoErr(os.WriteFile(manifestPath, manifestData, 0o644))
	receipt := buildSnapshotPromotionReceipt(snapshotPromotionReceiptOptions{
		Namespace:  "prod",
		BackupPath: filepath.Join(dir, "backup.ndjson"),
		ImportedAt: time.Date(2026, 5, 30, 23, 30, 0, 0, time.UTC),
		Report: client.SnapshotReport{
			Namespace: "prod",
			Lines:     3,
			Nodes:     2,
			Edges:     1,
		},
	})
	receiptData, err := json.Marshal(receipt)
	is.NoErr(err)
	is.NoErr(os.WriteFile(receiptPath, receiptData, 0o644))

	report, err := verifySnapshotPromotionReceipt(receiptPath, manifestPath)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.ReceiptNamespace, "prod")
	is.Equal(report.ImportNamespace, "prod")
	is.Equal(report.ImportedRecords.Nodes, 2)
	is.Equal(report.ManifestRecords.Nodes, 2)
}
func TestVerifySnapshotPromotionReceiptRejectsRecordMismatch(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	manifestPath := filepath.Join(dir, "backup.manifest.json")
	receiptPath := filepath.Join(dir, "promotion.json")
	manifestData, err := json.Marshal(snapshotArtifactManifest{
		SchemaVersion:    1,
		BackupFile:       "backup.ndjson",
		ContextDBVersion: buildinfo.Version,
		Records:          snapshotArtifactCounts{Lines: 2, Nodes: 2},
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(manifestPath, manifestData, 0o644))
	receiptData, err := json.Marshal(buildSnapshotPromotionReceipt(snapshotPromotionReceiptOptions{
		Namespace:  "prod",
		BackupPath: filepath.Join(dir, "backup.ndjson"),
		ImportedAt: time.Now(),
		Report:     client.SnapshotReport{Namespace: "prod", Lines: 1, Nodes: 1},
	}))
	is.NoErr(err)
	is.NoErr(os.WriteFile(receiptPath, receiptData, 0o644))

	report, err := verifySnapshotPromotionReceipt(receiptPath, manifestPath)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(len(report.ValidationErrors) > 0)
}
func TestVerifySnapshotLifecycleSummaryWithoutPromotion(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	backup := filepath.Join(dir, "backup.ndjson")
	manifestPath := filepath.Join(dir, "backup.manifest.json")
	rehearsalPath := filepath.Join(dir, "backup.rehearsal.json")
	summaryPath := filepath.Join(dir, "backup.lifecycle.json")
	data := []byte(`{"type":"node","data":{"id":"550e8400-e29b-41d4-a716-446655440000"}}
`)
	is.NoErr(os.WriteFile(backup, data, 0o644))
	is.NoErr(writeSnapshotArtifactManifest(manifestPath, snapshotArtifactManifestOptions{
		Namespace:  "prod",
		BackupPath: backup,
		CreatedAt:  time.Date(2026, 5, 30, 23, 30, 0, 0, time.UTC),
	}))
	rehearsalData, err := json.Marshal(snapshotRehearsalReport{
		OK:              true,
		Namespace:       "prod-restore-preview",
		RehearsedAt:     "2026-05-30T23:31:00Z",
		TargetNamespace: "prod-restore-preview",
		Verification:    snapshotArtifactVerifyReport{OK: true},
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(rehearsalPath, rehearsalData, 0o644))
	summaryData, err := json.Marshal(snapshotLifecycleSummary{
		Namespace:    "prod",
		CreatedAt:    "2026-05-30T23:32:00Z",
		Backup:       backup,
		Manifest:     manifestPath,
		Rehearsal:    rehearsalPath,
		Promotion:    filepath.Join(dir, "backup.promotion.json"),
		ReceiptCheck: filepath.Join(dir, "backup.receipt-check.json"),
		Promoted:     false,
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(summaryPath, summaryData, 0o644))

	report, err := verifySnapshotLifecycleSummary(summaryPath)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.Namespace, "prod")
	is.True(report.BackupExists)
	is.True(report.ManifestOK)
	is.True(report.RehearsalOK)
	is.True(!report.PromotionOK)
	is.Equal(len(report.ValidationErrors), 0)
}
func TestVerifySnapshotLifecycleSummaryWithPromotion(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	backup := filepath.Join(dir, "backup.ndjson")
	manifestPath := filepath.Join(dir, "backup.manifest.json")
	rehearsalPath := filepath.Join(dir, "backup.rehearsal.json")
	promotionPath := filepath.Join(dir, "backup.promotion.json")
	receiptCheckPath := filepath.Join(dir, "backup.receipt-check.json")
	summaryPath := filepath.Join(dir, "backup.lifecycle.json")
	data := []byte(`{"type":"node","data":{"id":"550e8400-e29b-41d4-a716-446655440000"}}
{"type":"source","data":{"id":"docs"}}
`)
	is.NoErr(os.WriteFile(backup, data, 0o644))
	is.NoErr(writeSnapshotArtifactManifest(manifestPath, snapshotArtifactManifestOptions{
		Namespace:  "prod",
		BackupPath: backup,
		CreatedAt:  time.Date(2026, 5, 30, 23, 30, 0, 0, time.UTC),
	}))
	rehearsalData, err := json.Marshal(snapshotRehearsalReport{
		OK:              true,
		Namespace:       "prod-restore-preview",
		RehearsedAt:     "2026-05-30T23:31:00Z",
		TargetNamespace: "prod-restore-preview",
		Verification:    snapshotArtifactVerifyReport{OK: true},
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(rehearsalPath, rehearsalData, 0o644))
	receipt := buildSnapshotPromotionReceipt(snapshotPromotionReceiptOptions{
		Namespace:  "prod",
		BackupPath: backup,
		ImportedAt: time.Date(2026, 5, 30, 23, 32, 0, 0, time.UTC),
		Report: client.SnapshotReport{
			Namespace: "prod",
			Lines:     2,
			Nodes:     1,
			Sources:   1,
		},
	})
	promotionData, err := json.Marshal(receipt)
	is.NoErr(err)
	is.NoErr(os.WriteFile(promotionPath, promotionData, 0o644))
	receiptCheckData, err := json.Marshal(snapshotPromotionReceiptVerifyReport{OK: true})
	is.NoErr(err)
	is.NoErr(os.WriteFile(receiptCheckPath, receiptCheckData, 0o644))
	summaryData, err := json.Marshal(snapshotLifecycleSummary{
		Namespace:    "prod",
		CreatedAt:    "2026-05-30T23:33:00Z",
		Backup:       backup,
		Manifest:     manifestPath,
		Rehearsal:    rehearsalPath,
		Promotion:    promotionPath,
		ReceiptCheck: receiptCheckPath,
		Promoted:     true,
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(summaryPath, summaryData, 0o644))

	report, err := verifySnapshotLifecycleSummary(summaryPath)

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.PromotionExists)
	is.True(report.PromotionOK)
	is.True(report.ReceiptCheckOK)
}
func TestVerifySnapshotLifecycleSummaryRejectsBadReceiptCheck(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	backup := filepath.Join(dir, "backup.ndjson")
	manifestPath := filepath.Join(dir, "backup.manifest.json")
	rehearsalPath := filepath.Join(dir, "backup.rehearsal.json")
	promotionPath := filepath.Join(dir, "backup.promotion.json")
	receiptCheckPath := filepath.Join(dir, "backup.receipt-check.json")
	summaryPath := filepath.Join(dir, "backup.lifecycle.json")
	is.NoErr(os.WriteFile(backup, []byte(`{"type":"node","data":{}}
`), 0o644))
	is.NoErr(writeSnapshotArtifactManifest(manifestPath, snapshotArtifactManifestOptions{
		Namespace:  "prod",
		BackupPath: backup,
		CreatedAt:  time.Now(),
	}))
	rehearsalData, err := json.Marshal(snapshotRehearsalReport{OK: true, Verification: snapshotArtifactVerifyReport{OK: true}})
	is.NoErr(err)
	is.NoErr(os.WriteFile(rehearsalPath, rehearsalData, 0o644))
	promotionData, err := json.Marshal(buildSnapshotPromotionReceipt(snapshotPromotionReceiptOptions{
		Namespace:  "prod",
		BackupPath: backup,
		ImportedAt: time.Now(),
		Report:     client.SnapshotReport{Namespace: "prod", Lines: 1, Nodes: 1},
	}))
	is.NoErr(err)
	is.NoErr(os.WriteFile(promotionPath, promotionData, 0o644))
	receiptCheckData, err := json.Marshal(snapshotPromotionReceiptVerifyReport{
		OK:               false,
		ValidationErrors: []string{"record counts mismatch"},
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(receiptCheckPath, receiptCheckData, 0o644))
	summaryData, err := json.Marshal(snapshotLifecycleSummary{
		Namespace:    "prod",
		CreatedAt:    "2026-05-30T23:33:00Z",
		Backup:       backup,
		Manifest:     manifestPath,
		Rehearsal:    rehearsalPath,
		Promotion:    promotionPath,
		ReceiptCheck: receiptCheckPath,
		Promoted:     true,
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(summaryPath, summaryData, 0o644))

	report, err := verifySnapshotLifecycleSummary(summaryPath)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(!report.ReceiptCheckOK)
	is.True(len(report.ValidationErrors) > 0)
}
func TestBuildSnapshotLifecycleRetentionReport(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	writeLifecycleFixture(t, dir, "prod", "2026-05-31T23:30:00Z", true)
	writeLifecycleFixture(t, dir, "prod", "2026-06-01T23:30:00Z", false)

	report, err := buildSnapshotLifecycleRetentionReport(dir, "prod", 2)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.TotalBundles, 3)
	is.Equal(report.KeepBundles, 2)
	is.Equal(report.PruneableBundles, 1)
	is.Equal(report.Bundles[0].Decision, "keep")
	is.Equal(report.Bundles[0].CreatedAt, "2026-06-01T23:30:00Z")
	is.Equal(report.Bundles[1].Decision, "keep")
	is.Equal(report.Bundles[2].Decision, "pruneable")
	is.Equal(len(report.Bundles[0].Artifacts), 6)
	is.True(report.Bundles[0].Artifacts[0].Exists)
	is.Equal(report.Bundles[0].Artifacts[0].Kind, "summary")
	is.True(len(report.DeleteCommands) > 0)
}
func TestBuildSnapshotLifecycleRetentionReportFiltersNamespace(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	writeLifecycleFixture(t, dir, "staging", "2026-05-31T23:30:00Z", false)

	report, err := buildSnapshotLifecycleRetentionReport(dir, "prod", 1)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.TotalBundles, 1)
	is.Equal(report.Bundles[0].Namespace, "prod")
}
func TestBuildSnapshotLifecycleRetentionReportRejectsInvalidKeep(t *testing.T) {
	is := is.New(t)

	report, err := buildSnapshotLifecycleRetentionReport(t.TempDir(), "", 0)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(len(report.ValidationErrors) > 0)
}
func TestBuildSnapshotLifecycleDeleteScript(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	writeLifecycleFixture(t, dir, "prod", "2026-05-31T23:30:00Z", false)

	report, err := buildSnapshotLifecycleRetentionReport(dir, "prod", 1)
	is.NoErr(err)
	script := buildSnapshotLifecycleDeleteScript(report)

	is.True(strings.HasPrefix(script, "#!/usr/bin/env bash\n"))
	is.True(strings.Contains(script, "rm -- "))
	is.True(strings.Contains(script, "prod-20260530T233000.lifecycle.json"))
	is.True(!strings.Contains(script, "prod-20260531T233000.lifecycle.json"))
}
func TestWriteSnapshotLifecycleIndex(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	writeLifecycleFixture(t, dir, "prod", "2026-05-31T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")

	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.NoErr(err)
	is.Equal(index.SchemaVersion, 1)
	is.Equal(index.IndexFile, out)
	is.Equal(index.GeneratedAt, "2026-06-01T12:00:00Z")
	is.Equal(index.TotalBundles, 2)
	is.Equal(index.KeepBundles, 1)
	is.Equal(index.PruneableBundles, 1)
	is.True(len(index.DeleteCommands) > 0)
	is.True(index.Bundles[0].Artifacts[0].ChecksumSHA256 != "")
	data, err := os.ReadFile(out)
	is.NoErr(err)
	var decoded snapshotLifecycleIndex
	is.NoErr(json.Unmarshal(data, &decoded))
	is.Equal(decoded.TotalBundles, 2)
}
func TestBuildSnapshotLifecycleIndexUsesDefaultPath(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)

	index, err := buildSnapshotLifecycleIndex("", snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.NoErr(err)
	is.Equal(index.IndexFile, filepath.Join(dir, "contextdb-backups.index.json"))
	is.Equal(index.TotalBundles, 1)
}
func TestVerifySnapshotLifecycleIndex(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	report, err := verifySnapshotLifecycleIndex(out)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.TotalBundles, 1)
	is.True(report.TotalArtifacts > 0)
	is.Equal(report.VerifiedArtifacts, report.TotalArtifacts)
	is.Equal(len(report.ValidationErrors), 0)
}
func TestVerifySnapshotLifecycleIndexRejectsChecksumMismatch(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	var target string
	for _, artifact := range index.Bundles[0].Artifacts {
		if artifact.Kind == "summary" {
			target = artifact.Path
			break
		}
	}
	is.NoErr(os.WriteFile(target, []byte(`{"changed":true}`), 0o644))

	report, err := verifySnapshotLifecycleIndex(out)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(len(report.ValidationErrors) > 0)
}
func TestDiffSnapshotLifecycleIndexesMatches(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	oldPath := filepath.Join(dir, "old.index.json")
	newPath := filepath.Join(dir, "new.index.json")
	_, err := writeSnapshotLifecycleIndex(oldPath, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	_, err = writeSnapshotLifecycleIndex(newPath, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	report, err := diffSnapshotLifecycleIndexes(oldPath, newPath)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.OldBundles, 1)
	is.Equal(report.NewBundles, 1)
	is.Equal(len(report.ChangedBundles), 0)
}
func TestDiffSnapshotLifecycleIndexesDetectsAddedBundle(t *testing.T) {
	is := is.New(t)
	oldDir := t.TempDir()
	newDir := t.TempDir()
	writeLifecycleFixture(t, oldDir, "prod", "2026-05-30T23:30:00Z", false)
	writeLifecycleFixture(t, newDir, "prod", "2026-05-30T23:30:00Z", false)
	writeLifecycleFixture(t, newDir, "prod", "2026-05-31T23:30:00Z", false)
	oldPath := filepath.Join(oldDir, "contextdb-backups.index.json")
	newPath := filepath.Join(newDir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(oldPath, snapshotLifecycleIndexOptions{
		Dir:       oldDir,
		Namespace: "prod",
		Keep:      2,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	_, err = writeSnapshotLifecycleIndex(newPath, snapshotLifecycleIndexOptions{
		Dir:       newDir,
		Namespace: "prod",
		Keep:      2,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	report, err := diffSnapshotLifecycleIndexes(oldPath, newPath)

	is.True(err != nil)
	is.True(!report.OK)
	is.Equal(len(report.AddedBundles), 1)
	is.True(strings.Contains(report.AddedBundles[0], "2026-05-31T23:30:00Z"))
}
func TestDiffSnapshotLifecycleIndexesDetectsArtifactHashChange(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	oldPath := filepath.Join(dir, "old.index.json")
	newPath := filepath.Join(dir, "new.index.json")
	oldIndex, err := writeSnapshotLifecycleIndex(oldPath, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	var backupPath string
	for _, artifact := range oldIndex.Bundles[0].Artifacts {
		if artifact.Kind == "backup" {
			backupPath = artifact.Path
			break
		}
	}
	is.NoErr(os.WriteFile(backupPath, []byte("{\"changed\":true}\n"), 0o644))
	_, err = writeSnapshotLifecycleIndex(newPath, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	report, err := diffSnapshotLifecycleIndexes(oldPath, newPath)

	is.True(err != nil)
	is.True(!report.OK)
	is.Equal(len(report.ChangedBundles), 1)
	is.Equal(len(report.ChangedBundles[0].ArtifactChanges), 1)
	is.Equal(report.ChangedBundles[0].ArtifactChanges[0].Change, "changed")
}
func TestBuildSnapshotLifecycleIndexPublishReportDryRun(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	report, err := buildSnapshotLifecycleIndexPublishReport(context.Background(), nil, out, snapshotLifecycleIndexPublishOptions{
		DryRun: true,
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.DryRun)
	is.True(!report.Published)
	is.Equal(report.Payload.Kind, "contextdb.lifecycle.index")
	is.Equal(report.Payload.TotalBundles, 1)
	is.Equal(report.Payload.Bundles[0].Summary, "prod-20260530T233000.lifecycle.json")
	is.True(report.Payload.Bundles[0].ArtifactCount > 0)
}
func TestBuildSnapshotLifecycleIndexPublishReportExecutesHTTPPublish(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		is.Equal(r.Method, http.MethodPost)
		is.Equal(r.Header.Get("Authorization"), "Bearer index-token")
		var payload snapshotLifecycleIndexPublishPayload
		is.NoErr(json.NewDecoder(r.Body).Decode(&payload))
		is.Equal(payload.Kind, "contextdb.lifecycle.index")
		is.Equal(payload.TotalBundles, 1)
		is.Equal(payload.Bundles[0].Namespace, "prod")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"published":true}`))
	}))
	defer srv.Close()

	report, err := buildSnapshotLifecycleIndexPublishReport(context.Background(), srv.Client(), out, snapshotLifecycleIndexPublishOptions{
		PublishURL: srv.URL,
		Method:     http.MethodPost,
		Token:      "index-token",
		DryRun:     false,
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.Published)
	is.Equal(report.Status, "201 Created")
	is.Equal(report.Response, `{"published":true}`)
}
func TestBuildSnapshotLifecycleIndexPublishReportWritesReceipt(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"published":true,"revision":"abc123"}`))
	}))
	defer srv.Close()
	receiptPath := filepath.Join(dir, "published-backup-repair.receipt.json")

	report, err := buildSnapshotLifecycleIndexPublishReport(context.Background(), srv.Client(), out, snapshotLifecycleIndexPublishOptions{
		PublishURL: srv.URL,
		Method:     http.MethodPost,
		DryRun:     false,
		ReceiptOut: receiptPath,
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.Published)
	is.Equal(report.ReceiptFile, receiptPath)
	data, err := os.ReadFile(receiptPath)
	is.NoErr(err)
	var receipt snapshotLifecycleIndexPublishReceipt
	is.NoErr(json.Unmarshal(data, &receipt))
	is.Equal(receipt.Kind, "contextdb.lifecycle.index.publish.receipt")
	is.Equal(receipt.SchemaVersion, 1)
	is.True(receipt.GeneratedAt != "")
	is.Equal(receipt.IndexFile, out)
	is.Equal(receipt.PublishURL, srv.URL)
	is.Equal(receipt.Status, "202 Accepted")
	is.Equal(receipt.Response, `{"published":true,"revision":"abc123"}`)
	is.True(receipt.PayloadSHA256 != "")
	is.Equal(receipt.Payload.Kind, "contextdb.lifecycle.index")
	is.Equal(receipt.Payload.TotalBundles, 1)
}
func TestBuildSnapshotLifecycleIndexPublishReportRejectsReceiptDryRun(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "published-backup-repair.receipt.json")

	report, err := buildSnapshotLifecycleIndexPublishReport(context.Background(), nil, out, snapshotLifecycleIndexPublishOptions{
		DryRun:     true,
		ReceiptOut: receiptPath,
	})

	is.True(err != nil)
	is.True(!report.OK)
	is.Equal(report.ReceiptFile, receiptPath)
	is.True(strings.Contains(report.ValidationErrors[0], "--receipt-out requires --execute"))
	_, statErr := os.Stat(receiptPath)
	is.True(os.IsNotExist(statErr))
}
func TestVerifySnapshotLifecycleIndexPublishReceipt(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	payloadSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(payload)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "published-backup-repair.receipt.json")
	receipt := snapshotLifecycleIndexPublishReceipt{
		Kind:          "contextdb.lifecycle.index.publish.receipt",
		SchemaVersion: 1,
		GeneratedAt:   "2026-06-01T12:01:00Z",
		IndexFile:     out,
		PublishURL:    "https://ops.example.test/contextdb/backups",
		Method:        http.MethodPost,
		Status:        "202 Accepted",
		PayloadSHA256: payloadSHA,
		Payload:       payload,
	}
	data, err := json.Marshal(receipt)
	is.NoErr(err)
	is.NoErr(os.WriteFile(receiptPath, data, 0o644))

	report, err := verifySnapshotLifecycleIndexPublishReceipt(receiptPath, out)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.ReceiptFile, receiptPath)
	is.Equal(report.IndexFile, out)
	is.Equal(report.ReceiptPayloadSHA256, payloadSHA)
	is.Equal(report.ExpectedPayloadSHA256, payloadSHA)
	is.Equal(report.ReceiptPayload.TotalBundles, 1)
	is.Equal(report.ExpectedPayload.TotalBundles, 1)
}
func TestVerifySnapshotLifecycleIndexPublishReceiptDetectsPayloadDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	payload.TotalBundles = 99
	payloadSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(payload)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "published-backup-repair.receipt.json")
	data, err := json.Marshal(snapshotLifecycleIndexPublishReceipt{
		Kind:          "contextdb.lifecycle.index.publish.receipt",
		SchemaVersion: 1,
		GeneratedAt:   "2026-06-01T12:01:00Z",
		IndexFile:     out,
		Status:        "202 Accepted",
		PayloadSHA256: payloadSHA,
		Payload:       payload,
	})
	is.NoErr(err)
	is.NoErr(os.WriteFile(receiptPath, data, 0o644))

	report, err := verifySnapshotLifecycleIndexPublishReceipt(receiptPath, out)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(report.ValidationErrors[0], "receipt payload does not match lifecycle index publish payload"))
}
func TestBuildSnapshotLifecycleIndexPublishReportRequiresPublishURLWhenExecuting(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	_, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	report, err := buildSnapshotLifecycleIndexPublishReport(context.Background(), nil, out, snapshotLifecycleIndexPublishOptions{
		DryRun: false,
	})

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(report.ValidationErrors[0], "--publish-url"))
}
func TestBuildSnapshotLifecycleIndexPublishDriftReportNoDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		is.Equal(r.Method, http.MethodGet)
		is.Equal(r.Header.Get("Authorization"), "Bearer index-token")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	report, err := buildSnapshotLifecycleIndexPublishDriftReport(context.Background(), srv.Client(), out, snapshotLifecycleIndexPublishDriftOptions{
		PublishedURL: srv.URL,
		Token:        "index-token",
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(!report.Drift)
	is.Equal(report.Status, "200 OK")
	is.Equal(len(report.Differences), 0)
	is.Equal(report.LocalPayload.TotalBundles, 1)
	is.Equal(report.PublishedPayload.TotalBundles, 1)
}
func TestBuildSnapshotLifecycleIndexPublishDriftReportFindsDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	payload.TotalBundles = 2
	payload.Bundles[0].Decision = "prune"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(snapshotLifecycleIndexPublishReport{Payload: payload})
	}))
	defer srv.Close()

	report, err := buildSnapshotLifecycleIndexPublishDriftReport(context.Background(), srv.Client(), out, snapshotLifecycleIndexPublishDriftOptions{
		PublishedURL: srv.URL,
	})

	is.True(err != nil)
	is.True(!report.OK)
	is.True(report.Drift)
	is.True(len(report.Differences) >= 2)
	is.True(strings.Contains(strings.Join(report.Differences, "\n"), "total_bundles differs"))
	is.True(strings.Contains(strings.Join(report.Differences, "\n"), "decision differs"))
	is.True(strings.Contains(report.RecommendedPublishCommand, "contextdb snapshot lifecycle index publish"))
	is.True(strings.Contains(report.RecommendedPublishCommand, "--in '"+out+"'"))
	is.True(strings.Contains(report.RecommendedPublishCommand, "--publish-url '"+srv.URL+"'"))
}
func TestBuildSnapshotLifecycleIndexPublishFreshnessReportFresh(t *testing.T) {
	is := is.New(t)
	payload := snapshotLifecycleIndexPublishPayload{
		Kind:        "contextdb.lifecycle.index",
		GeneratedAt: "2026-06-01T11:30:00Z",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		is.Equal(r.Method, http.MethodGet)
		is.Equal(r.Header.Get("Authorization"), "Bearer index-token")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	report, err := buildSnapshotLifecycleIndexPublishFreshnessReport(context.Background(), srv.Client(), snapshotLifecycleIndexPublishFreshnessOptions{
		PublishedURL: srv.URL,
		Token:        "index-token",
		MaxAge:       time.Hour,
		Now:          time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.Fresh)
	is.Equal(report.Status, "200 OK")
	is.Equal(report.GeneratedAt, "2026-06-01T11:30:00Z")
	is.Equal(report.AgeSeconds, int64(1800))
	is.Equal(report.MaxAgeSeconds, int64(3600))
}
func TestBuildSnapshotLifecycleIndexPublishFreshnessReportStale(t *testing.T) {
	is := is.New(t)
	payload := snapshotLifecycleIndexPublishPayload{
		Kind:        "contextdb.lifecycle.index",
		GeneratedAt: "2026-06-01T10:30:00Z",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(snapshotLifecycleIndexPublishReport{Payload: payload})
	}))
	defer srv.Close()

	report, err := buildSnapshotLifecycleIndexPublishFreshnessReport(context.Background(), srv.Client(), snapshotLifecycleIndexPublishFreshnessOptions{
		PublishedURL: srv.URL,
		MaxAge:       time.Hour,
		Now:          time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.True(err != nil)
	is.True(!report.OK)
	is.True(!report.Fresh)
	is.Equal(report.AgeSeconds, int64(5400))
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "exceeds max age"))
}
func TestBuildPublishedBackupFreshnessCheck(t *testing.T) {
	is := is.New(t)
	payload := snapshotLifecycleIndexPublishPayload{
		Kind:        "contextdb.lifecycle.index",
		GeneratedAt: "2026-06-01T11:30:00Z",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		is.Equal(r.Header.Get("Authorization"), "Bearer index-token")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	check := buildPublishedBackupFreshnessCheck(context.Background(), srv.Client(), snapshotLifecycleIndexPublishFreshnessOptions{
		PublishedURL: srv.URL,
		Token:        "index-token",
		MaxAge:       time.Hour,
		Now:          time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.True(check.OK)
	is.Equal(check.Name, "published_backup_freshness")
	is.True(strings.Contains(check.Detail, "age_seconds=1800"))
	is.True(strings.Contains(check.Detail, "max_age_seconds=3600"))
}
func TestBuildPublishedBackupFreshnessCheckReportsStale(t *testing.T) {
	is := is.New(t)
	payload := snapshotLifecycleIndexPublishPayload{
		Kind:        "contextdb.lifecycle.index",
		GeneratedAt: "2026-06-01T10:30:00Z",
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(snapshotLifecycleIndexPublishReport{Payload: payload})
	}))
	defer srv.Close()

	check := buildPublishedBackupFreshnessCheck(context.Background(), srv.Client(), snapshotLifecycleIndexPublishFreshnessOptions{
		PublishedURL: srv.URL,
		MaxAge:       time.Hour,
		Now:          time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.True(!check.OK)
	is.Equal(check.Name, "published_backup_freshness")
	is.True(strings.Contains(check.Detail, "age_seconds=5400"))
	is.True(strings.Contains(check.Detail, "exceeds max age"))
}
func TestBuildPublishedBackupDriftCheck(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		is.Equal(r.Header.Get("Authorization"), "Bearer index-token")
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer srv.Close()

	check := buildPublishedBackupDriftCheck(context.Background(), srv.Client(), out, snapshotLifecycleIndexPublishDriftOptions{
		PublishedURL: srv.URL,
		Token:        "index-token",
	})

	is.True(check.OK)
	is.Equal(check.Name, "published_backup_drift")
	is.True(strings.Contains(check.Detail, "drift=false"))
	is.True(strings.Contains(check.Detail, "differences=0"))
}
func TestBuildPublishedBackupDriftCheckReportsDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	payload.TotalBundles = 2
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(snapshotLifecycleIndexPublishReport{Payload: payload})
	}))
	defer srv.Close()

	check := buildPublishedBackupDriftCheck(context.Background(), srv.Client(), out, snapshotLifecycleIndexPublishDriftOptions{
		PublishedURL: srv.URL,
	})

	is.True(!check.OK)
	is.Equal(check.Name, "published_backup_drift")
	is.True(strings.Contains(check.Detail, "drift=true"))
	is.True(strings.Contains(check.Detail, "total_bundles differs"))
	is.True(strings.Contains(check.Detail, "recommended_publish_command=contextdb snapshot lifecycle index publish"))
}
func TestBuildPublishedBackupReceiptVerifyCheck(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	payloadSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(payload)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "published-backup-repair.receipt.json")
	is.NoErr(writeJSONFile(receiptPath, snapshotLifecycleIndexPublishReceipt{
		Kind:          "contextdb.lifecycle.index.publish.receipt",
		SchemaVersion: 1,
		GeneratedAt:   "2026-06-01T12:01:00Z",
		IndexFile:     out,
		Status:        "202 Accepted",
		PayloadSHA256: payloadSHA,
		Payload:       payload,
	}))

	check := buildPublishedBackupReceiptVerifyCheck(receiptPath, out)

	is.True(check.OK)
	is.Equal(check.Name, "published_backup_receipt_verify")
	is.True(strings.Contains(check.Detail, "receipt_status=202 Accepted"))
	is.True(strings.Contains(check.Detail, "payload_sha256="+payloadSHA))
}
func TestBuildPublishedBackupReceiptVerifyCheckReportsDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	writeLifecycleFixture(t, dir, "prod", "2026-05-30T23:30:00Z", false)
	out := filepath.Join(dir, "contextdb-backups.index.json")
	index, err := writeSnapshotLifecycleIndex(out, snapshotLifecycleIndexOptions{
		Dir:       dir,
		Namespace: "prod",
		Keep:      1,
		CreatedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	payload := buildSnapshotLifecycleIndexPublishPayload(index)
	payload.TotalBundles = 99
	payloadSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(payload)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "published-backup-repair.receipt.json")
	is.NoErr(writeJSONFile(receiptPath, snapshotLifecycleIndexPublishReceipt{
		Kind:          "contextdb.lifecycle.index.publish.receipt",
		SchemaVersion: 1,
		GeneratedAt:   "2026-06-01T12:01:00Z",
		IndexFile:     out,
		Status:        "202 Accepted",
		PayloadSHA256: payloadSHA,
		Payload:       payload,
	}))

	check := buildPublishedBackupReceiptVerifyCheck(receiptPath, out)

	is.True(!check.OK)
	is.Equal(check.Name, "published_backup_receipt_verify")
	is.True(strings.Contains(check.Detail, "receipt payload does not match lifecycle index publish payload"))
}
func writeLifecycleFixture(t *testing.T, dir, namespace, createdAt string, promoted bool) {
	t.Helper()
	stamp := strings.NewReplacer("-", "", ":", "").Replace(createdAt[:19])
	prefix := filepath.Join(dir, namespace+"-"+stamp)
	files := map[string]string{
		"backup":    prefix + ".ndjson",
		"manifest":  prefix + ".manifest.json",
		"rehearsal": prefix + ".rehearsal.json",
	}
	if promoted {
		files["promotion"] = prefix + ".promotion.json"
		files["receipt_check"] = prefix + ".receipt-check.json"
	}
	for _, path := range files {
		if err := os.WriteFile(path, []byte("{}\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	summary := snapshotLifecycleSummary{
		Namespace:    namespace,
		CreatedAt:    createdAt,
		Backup:       files["backup"],
		Manifest:     files["manifest"],
		Rehearsal:    files["rehearsal"],
		Promotion:    files["promotion"],
		ReceiptCheck: files["receipt_check"],
		Promoted:     promoted,
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prefix+".lifecycle.json", data, 0o644); err != nil {
		t.Fatal(err)
	}
}
func TestPublishedBackupRepairGuardDocumentsDoctorReceiptClosureLane(t *testing.T) {
	is := is.New(t)

	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "deployment", "published-backup-repair-guard.md"))
	is.NoErr(err)
	doc := string(data)

	required := []string{
		"## Doctor Receipt Closure Lane",
		"contextdb doctor --published-backup-url",
		"contextdb doctor --published-backup-index",
		"recommended_publish_command",
		"contextdb snapshot lifecycle index publish --in",
		"--execute --token",
		"--receipt-out",
		"contextdb snapshot lifecycle index publish receipt verify",
		"--published-backup-receipt",
		"published_backup_receipt_verify",
		"## Closure Artifact Bundle",
		"01-doctor-freshness-before.json",
		"02-doctor-drift-before.json",
		"03-publish-dry-run.json",
		"04-publish-execute.json",
		"04-publish-receipt.json",
		"05-receipt-verify.json",
		"06-doctor-receipt-verify.json",
		"07-doctor-final.json",
		"contextdb snapshot lifecycle index publish closure-bundle",
		"closure-manifest.json",
		"final doctor run proves the published catalog is fresh and matches the local lifecycle index",
	}
	for _, want := range required {
		is.True(strings.Contains(doc, want))
	}
}
func TestBuildPublishedBackupRepairClosureBundleManifest(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	for _, artifact := range publishedBackupRepairClosureBundleArtifacts() {
		is.NoErr(os.WriteFile(filepath.Join(dir, artifact.name), []byte(artifact.name+"\n"), 0o644))
	}

	manifest, err := buildPublishedBackupRepairClosureBundleManifest(dir, time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC))

	is.NoErr(err)
	is.True(manifest.OK)
	is.Equal(manifest.Kind, "contextdb.published_backup_repair.closure_bundle_manifest")
	is.Equal(manifest.RequiredArtifacts, 8)
	is.Equal(manifest.PresentArtifacts, 8)
	is.Equal(manifest.MissingArtifacts, 0)
	is.Equal(manifest.GeneratedAt, "2026-05-31T12:00:00Z")
	is.True(manifest.TotalBytes > 0)
	is.Equal(len(manifest.Artifacts), 8)
	is.Equal(manifest.Artifacts[0].Name, "01-doctor-freshness-before.json")
	is.True(manifest.Artifacts[0].Exists)
	is.True(manifest.Artifacts[0].Bytes > 0)
	is.True(manifest.Artifacts[0].ChecksumSHA256 != "")
}
func TestBuildPublishedBackupRepairClosureBundleManifestReportsMissingArtifacts(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	is.NoErr(os.WriteFile(filepath.Join(dir, "01-doctor-freshness-before.json"), []byte("{}\n"), 0o644))

	manifest, err := buildPublishedBackupRepairClosureBundleManifest(dir, time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC))

	is.True(err != nil)
	is.True(!manifest.OK)
	is.Equal(manifest.RequiredArtifacts, 8)
	is.Equal(manifest.PresentArtifacts, 1)
	is.Equal(manifest.MissingArtifacts, 7)
	is.True(strings.Contains(strings.Join(manifest.ValidationErrors, "\n"), "missing 02-doctor-drift-before.json"))
}
func TestVerifyPublishedBackupRepairClosureBundleManifest(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	for _, artifact := range publishedBackupRepairClosureBundleArtifacts() {
		is.NoErr(os.WriteFile(filepath.Join(dir, artifact.name), []byte(artifact.name+"\n"), 0o644))
	}
	manifest, err := buildPublishedBackupRepairClosureBundleManifest(dir, time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "closure-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))

	report, err := verifyPublishedBackupRepairClosureBundleManifest(manifestPath, "")

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.ManifestFile, manifestPath)
	is.Equal(report.BundleDir, dir)
	is.Equal(len(report.Artifacts), 8)
	is.Equal(report.Artifacts[0].ExpectedSHA256, manifest.Artifacts[0].ChecksumSHA256)
	is.Equal(report.Artifacts[0].ActualSHA256, manifest.Artifacts[0].ChecksumSHA256)
}
func TestVerifyPublishedBackupRepairClosureBundleManifestDetectsChecksumDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	for _, artifact := range publishedBackupRepairClosureBundleArtifacts() {
		is.NoErr(os.WriteFile(filepath.Join(dir, artifact.name), []byte(artifact.name+"\n"), 0o644))
	}
	manifest, err := buildPublishedBackupRepairClosureBundleManifest(dir, time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "closure-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	is.NoErr(os.WriteFile(filepath.Join(dir, "03-publish-dry-run.json"), []byte("changed\n"), 0o644))

	report, err := verifyPublishedBackupRepairClosureBundleManifest(manifestPath, "")

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "03-publish-dry-run.json: bytes"))
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "checksum_sha256"))
}
