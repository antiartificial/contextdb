package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/snapshot"
)

type snapshotArtifactManifestOptions struct {
	Namespace    string
	BackupPath   string
	BackupMarker string
	CreatedAt    time.Time
}

type snapshotArtifactCounts struct {
	Lines   int `json:"lines"`
	Nodes   int `json:"nodes"`
	Edges   int `json:"edges"`
	Sources int `json:"sources"`
}

type snapshotArtifactManifest struct {
	SchemaVersion    int                    `json:"schema_version"`
	Namespace        string                 `json:"namespace"`
	BackupFile       string                 `json:"backup_file"`
	BackupBytes      int64                  `json:"backup_bytes"`
	ChecksumSHA256   string                 `json:"checksum_sha256"`
	CreatedAt        string                 `json:"created_at"`
	ContextDBVersion string                 `json:"contextdb_version"`
	BackupMarker     string                 `json:"backup_marker,omitempty"`
	Records          snapshotArtifactCounts `json:"records"`
}

type snapshotArtifactVerifyReport struct {
	OK               bool                   `json:"ok"`
	Manifest         string                 `json:"manifest"`
	BackupFile       string                 `json:"backup_file"`
	ExpectedBytes    int64                  `json:"expected_bytes"`
	ActualBytes      int64                  `json:"actual_bytes"`
	ExpectedSHA256   string                 `json:"expected_sha256"`
	ActualSHA256     string                 `json:"actual_sha256"`
	ExpectedRecords  snapshotArtifactCounts `json:"expected_records"`
	ActualRecords    snapshotArtifactCounts `json:"actual_records"`
	ContextDBVersion string                 `json:"contextdb_version"`
	ManifestVersion  string                 `json:"manifest_version"`
	SchemaVersion    int                    `json:"schema_version"`
	ValidationErrors []string               `json:"validation_errors,omitempty"`
}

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
