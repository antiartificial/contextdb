package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/doctor"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func buildPublishedBackupRepairClosureBundleManifest(dir string, generatedAt time.Time) (publishedBackupRepairClosureBundleManifest, error) {
	dir = strings.TrimSpace(dir)
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	manifest := publishedBackupRepairClosureBundleManifest{
		Kind:             "contextdb.published_backup_repair.closure_bundle_manifest",
		SchemaVersion:    1,
		ContextDBVersion: buildinfo.Version,
		GeneratedAt:      generatedAt.UTC().Format(time.RFC3339),
		BundleDir:        dir,
	}
	if dir == "" {
		manifest.ValidationErrors = append(manifest.ValidationErrors, "--dir is required")
		return manifest, errors.New(strings.Join(manifest.ValidationErrors, "; "))
	}
	info, err := os.Stat(dir)
	if err != nil {
		manifest.ValidationErrors = append(manifest.ValidationErrors, fmt.Sprintf("stat bundle dir: %v", err))
		return manifest, errors.New(strings.Join(manifest.ValidationErrors, "; "))
	}
	if !info.IsDir() {
		manifest.ValidationErrors = append(manifest.ValidationErrors, "--dir must point to a directory")
		return manifest, errors.New(strings.Join(manifest.ValidationErrors, "; "))
	}
	for _, expected := range publishedBackupRepairClosureBundleArtifacts() {
		artifact := publishedBackupRepairClosureBundleArtifact{
			Step:    expected.step,
			Name:    expected.name,
			Purpose: expected.purpose,
			Path:    filepath.Join(dir, expected.name),
		}
		data, err := os.ReadFile(artifact.Path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				manifest.MissingArtifacts++
				manifest.ValidationErrors = append(manifest.ValidationErrors, fmt.Sprintf("missing %s", expected.name))
				manifest.Artifacts = append(manifest.Artifacts, artifact)
				continue
			}
			manifest.ValidationErrors = append(manifest.ValidationErrors, fmt.Sprintf("read %s: %v", expected.name, err))
			manifest.Artifacts = append(manifest.Artifacts, artifact)
			continue
		}
		sum := sha256.Sum256(data)
		artifact.Exists = true
		artifact.Bytes = int64(len(data))
		artifact.ChecksumSHA256 = hex.EncodeToString(sum[:])
		manifest.PresentArtifacts++
		manifest.TotalBytes += artifact.Bytes
		manifest.Artifacts = append(manifest.Artifacts, artifact)
	}
	manifest.RequiredArtifacts = len(manifest.Artifacts)
	manifest.OK = len(manifest.ValidationErrors) == 0
	if !manifest.OK {
		return manifest, errors.New(strings.Join(manifest.ValidationErrors, "; "))
	}
	return manifest, nil
}

func verifyPublishedBackupRepairClosureBundleManifest(manifestPath, bundleDirOverride string) (publishedBackupRepairClosureBundleVerifyReport, error) {
	manifestPath = strings.TrimSpace(manifestPath)
	report := publishedBackupRepairClosureBundleVerifyReport{
		Kind:             "contextdb.published_backup_repair.closure_bundle_verify",
		SchemaVersion:    1,
		ContextDBVersion: buildinfo.Version,
		VerifiedAt:       time.Now().UTC().Format(time.RFC3339),
		ManifestFile:     manifestPath,
	}
	if manifestPath == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--manifest is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	var manifest publishedBackupRepairClosureBundleManifest
	if err := readJSONFile(manifestPath, &manifest); err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read closure bundle manifest: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if manifest.Kind != "contextdb.published_backup_repair.closure_bundle_manifest" {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("kind = %q, want contextdb.published_backup_repair.closure_bundle_manifest", manifest.Kind))
	}
	if manifest.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("schema_version = %d, want 1", manifest.SchemaVersion))
	}
	bundleDir := strings.TrimSpace(bundleDirOverride)
	if bundleDir == "" {
		bundleDir = strings.TrimSpace(manifest.BundleDir)
	}
	if bundleDir == "" {
		bundleDir = filepath.Dir(manifestPath)
	}
	report.BundleDir = bundleDir
	if len(manifest.Artifacts) == 0 {
		report.ValidationErrors = append(report.ValidationErrors, "manifest has no artifacts")
	}
	for _, artifact := range manifest.Artifacts {
		item := publishedBackupRepairClosureBundleVerifyArtifact{
			Step:           artifact.Step,
			Name:           artifact.Name,
			Purpose:        artifact.Purpose,
			Path:           artifact.Path,
			ExpectedBytes:  artifact.Bytes,
			ExpectedSHA256: artifact.ChecksumSHA256,
		}
		if strings.TrimSpace(bundleDirOverride) != "" || strings.TrimSpace(item.Path) == "" {
			item.Path = filepath.Join(bundleDir, artifact.Name)
		}
		data, err := os.ReadFile(item.Path)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				item.ValidationErrors = append(item.ValidationErrors, "artifact missing")
			} else {
				item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("read artifact: %v", err))
			}
			report.Artifacts = append(report.Artifacts, item)
			continue
		}
		item.Exists = true
		item.ActualBytes = int64(len(data))
		sum := sha256.Sum256(data)
		item.ActualSHA256 = hex.EncodeToString(sum[:])
		if item.ExpectedBytes != item.ActualBytes {
			item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("bytes = %d, want %d", item.ActualBytes, item.ExpectedBytes))
		}
		if strings.TrimSpace(item.ExpectedSHA256) == "" {
			item.ValidationErrors = append(item.ValidationErrors, "missing expected checksum_sha256")
		} else if !strings.EqualFold(item.ExpectedSHA256, item.ActualSHA256) {
			item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("checksum_sha256 = %s, want %s", item.ActualSHA256, item.ExpectedSHA256))
		}
		report.Artifacts = append(report.Artifacts, item)
	}
	for _, item := range report.Artifacts {
		for _, validationErr := range item.ValidationErrors {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("%s: %s", item.Name, validationErr))
		}
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

type publishedBackupRepairClosureBundleExpectedArtifact struct {
	step    int
	name    string
	purpose string
}

func publishedBackupRepairClosureBundleArtifacts() []publishedBackupRepairClosureBundleExpectedArtifact {
	return []publishedBackupRepairClosureBundleExpectedArtifact{
		{step: 1, name: "01-doctor-freshness-before.json", purpose: "published backup freshness doctor report before repair"},
		{step: 2, name: "02-doctor-drift-before.json", purpose: "local-vs-published backup catalog drift doctor report before repair"},
		{step: 3, name: "03-publish-dry-run.json", purpose: "dry-run publish report reviewed before execute"},
		{step: 4, name: "04-publish-execute.json", purpose: "executed publish report"},
		{step: 4, name: "04-publish-receipt.json", purpose: "durable publish repair receipt"},
		{step: 5, name: "05-receipt-verify.json", purpose: "standalone repair receipt verification report"},
		{step: 6, name: "06-doctor-receipt-verify.json", purpose: "doctor report with published_backup_receipt_verify"},
		{step: 7, name: "07-doctor-final.json", purpose: "final doctor freshness and drift report after repair"},
	}
}

func fetchSnapshotLifecycleIndexPublishedPayload(ctx context.Context, client *http.Client, publishedURL, method, token string) (snapshotLifecycleIndexPublishPayload, string, error) {
	if client == nil {
		client = http.DefaultClient
	}
	req, err := http.NewRequestWithContext(ctx, method, publishedURL, nil)
	if err != nil {
		return snapshotLifecycleIndexPublishPayload{}, "", err
	}
	req.Header.Set("Accept", "application/json")
	if token = strings.TrimSpace(token); token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return snapshotLifecycleIndexPublishPayload{}, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return snapshotLifecycleIndexPublishPayload{}, resp.Status, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return snapshotLifecycleIndexPublishPayload{}, resp.Status, fmt.Errorf("published metadata returned status %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	payload, err := decodeSnapshotLifecycleIndexPublishedPayload(body)
	if err != nil {
		return snapshotLifecycleIndexPublishPayload{}, resp.Status, err
	}
	return payload, resp.Status, nil
}

func decodeSnapshotLifecycleIndexPublishedPayload(body []byte) (snapshotLifecycleIndexPublishPayload, error) {
	var payload snapshotLifecycleIndexPublishPayload
	if err := json.Unmarshal(body, &payload); err == nil && strings.TrimSpace(payload.Kind) != "" {
		return payload, nil
	}
	var wrapped struct {
		Payload snapshotLifecycleIndexPublishPayload `json:"payload"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return snapshotLifecycleIndexPublishPayload{}, fmt.Errorf("decode published metadata: %w", err)
	}
	if strings.TrimSpace(wrapped.Payload.Kind) == "" {
		return snapshotLifecycleIndexPublishPayload{}, errors.New("decode published metadata: missing payload kind")
	}
	return wrapped.Payload, nil
}

func diffSnapshotLifecycleIndexPublishPayloads(local, published snapshotLifecycleIndexPublishPayload) []string {
	var diffs []string
	compareString := func(name, a, b string) {
		if a != b {
			diffs = append(diffs, fmt.Sprintf("%s differs: local=%q published=%q", name, a, b))
		}
	}
	compareInt := func(name string, a, b int) {
		if a != b {
			diffs = append(diffs, fmt.Sprintf("%s differs: local=%d published=%d", name, a, b))
		}
	}
	compareString("kind", local.Kind, published.Kind)
	compareInt("schema_version", local.SchemaVersion, published.SchemaVersion)
	compareString("contextdb_version", local.ContextDBVersion, published.ContextDBVersion)
	compareString("namespace", local.Namespace, published.Namespace)
	compareInt("keep", local.Keep, published.Keep)
	compareInt("total_bundles", local.TotalBundles, published.TotalBundles)
	compareInt("keep_bundles", local.KeepBundles, published.KeepBundles)
	compareInt("pruneable_bundles", local.PruneableBundles, published.PruneableBundles)

	localBundles := map[string]snapshotLifecycleIndexPublishBundleSummary{}
	for _, bundle := range local.Bundles {
		localBundles[publishBundleKey(bundle)] = bundle
	}
	publishedBundles := map[string]snapshotLifecycleIndexPublishBundleSummary{}
	for _, bundle := range published.Bundles {
		publishedBundles[publishBundleKey(bundle)] = bundle
	}
	for key, localBundle := range localBundles {
		publishedBundle, ok := publishedBundles[key]
		if !ok {
			diffs = append(diffs, "bundle missing from published payload: "+key)
			continue
		}
		if localBundle.Promoted != publishedBundle.Promoted {
			diffs = append(diffs, fmt.Sprintf("bundle %s promoted differs: local=%t published=%t", key, localBundle.Promoted, publishedBundle.Promoted))
		}
		if localBundle.Decision != publishedBundle.Decision {
			diffs = append(diffs, fmt.Sprintf("bundle %s decision differs: local=%q published=%q", key, localBundle.Decision, publishedBundle.Decision))
		}
		if localBundle.ArtifactCount != publishedBundle.ArtifactCount {
			diffs = append(diffs, fmt.Sprintf("bundle %s artifact_count differs: local=%d published=%d", key, localBundle.ArtifactCount, publishedBundle.ArtifactCount))
		}
		if localBundle.ExistingBytes != publishedBundle.ExistingBytes {
			diffs = append(diffs, fmt.Sprintf("bundle %s existing_bytes differs: local=%d published=%d", key, localBundle.ExistingBytes, publishedBundle.ExistingBytes))
		}
		if localBundle.IndexedSHA256s != publishedBundle.IndexedSHA256s {
			diffs = append(diffs, fmt.Sprintf("bundle %s indexed_sha256s differs: local=%d published=%d", key, localBundle.IndexedSHA256s, publishedBundle.IndexedSHA256s))
		}
	}
	for key := range publishedBundles {
		if _, ok := localBundles[key]; !ok {
			diffs = append(diffs, "bundle missing from local payload: "+key)
		}
	}
	sort.Strings(diffs)
	return diffs
}

func buildPublishedBackupFreshnessCheck(ctx context.Context, client *http.Client, opts snapshotLifecycleIndexPublishFreshnessOptions) doctor.CheckResult {
	report, err := buildSnapshotLifecycleIndexPublishFreshnessReport(ctx, client, opts)
	detail := fmt.Sprintf("url=%s status=%s generated_at=%s age_seconds=%d max_age_seconds=%d",
		report.PublishedURL,
		report.Status,
		report.GeneratedAt,
		report.AgeSeconds,
		report.MaxAgeSeconds)
	if err != nil {
		if len(report.ValidationErrors) > 0 {
			detail += ": " + strings.Join(report.ValidationErrors, "; ")
		} else {
			detail += ": " + err.Error()
		}
		return doctor.CheckResult{Name: "published_backup_freshness", OK: false, Detail: strings.TrimSpace(detail)}
	}
	return doctor.CheckResult{Name: "published_backup_freshness", OK: true, Detail: strings.TrimSpace(detail)}
}

func buildPublishedBackupDriftCheck(ctx context.Context, client *http.Client, path string, opts snapshotLifecycleIndexPublishDriftOptions) doctor.CheckResult {
	report, err := buildSnapshotLifecycleIndexPublishDriftReport(ctx, client, path, opts)
	detail := fmt.Sprintf("index=%s url=%s status=%s drift=%t differences=%d",
		report.IndexFile,
		report.PublishedURL,
		report.Status,
		report.Drift,
		len(report.Differences))
	if err != nil {
		if len(report.Differences) > 0 {
			detail += ": " + strings.Join(report.Differences, "; ")
		} else if len(report.ValidationErrors) > 0 {
			detail += ": " + strings.Join(report.ValidationErrors, "; ")
		} else {
			detail += ": " + err.Error()
		}
		if strings.TrimSpace(report.RecommendedPublishCommand) != "" {
			detail += "; recommended_publish_command=" + report.RecommendedPublishCommand
		}
		return doctor.CheckResult{Name: "published_backup_drift", OK: false, Detail: strings.TrimSpace(detail)}
	}
	return doctor.CheckResult{Name: "published_backup_drift", OK: true, Detail: strings.TrimSpace(detail)}
}

func buildPublishedBackupReceiptVerifyCheck(receiptPath, indexPath string) doctor.CheckResult {
	report, err := verifySnapshotLifecycleIndexPublishReceipt(receiptPath, indexPath)
	detail := fmt.Sprintf("receipt=%s index=%s receipt_status=%s payload_sha256=%s",
		report.ReceiptFile,
		report.IndexFile,
		report.ReceiptStatus,
		report.ReceiptPayloadSHA256)
	if err != nil {
		if len(report.ValidationErrors) > 0 {
			detail += ": " + strings.Join(report.ValidationErrors, "; ")
		} else {
			detail += ": " + err.Error()
		}
		return doctor.CheckResult{Name: "published_backup_receipt_verify", OK: false, Detail: strings.TrimSpace(detail)}
	}
	return doctor.CheckResult{Name: "published_backup_receipt_verify", OK: true, Detail: strings.TrimSpace(detail)}
}
