package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
)

func buildSnapshotLifecycleIndexPublishReport(ctx context.Context, client *http.Client, path string, opts snapshotLifecycleIndexPublishOptions) (snapshotLifecycleIndexPublishReport, error) {
	path = strings.TrimSpace(path)
	report := snapshotLifecycleIndexPublishReport{
		DryRun:      opts.DryRun,
		IndexFile:   path,
		PublishURL:  strings.TrimSpace(opts.PublishURL),
		ReceiptFile: strings.TrimSpace(opts.ReceiptOut),
		Method:      strings.ToUpper(strings.TrimSpace(opts.Method)),
	}
	if report.Method == "" {
		report.Method = http.MethodPost
	}
	if path == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--in is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	index, err := readSnapshotLifecycleIndex(path)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read lifecycle index: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if index.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported index schema_version %d", index.SchemaVersion))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	report.Payload = buildSnapshotLifecycleIndexPublishPayload(index)
	if opts.DryRun && report.ReceiptFile != "" {
		report.ValidationErrors = append(report.ValidationErrors, "--receipt-out requires --execute")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if opts.DryRun {
		report.OK = true
		return report, nil
	}
	if report.PublishURL == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--publish-url or CONTEXTDB_LIFECYCLE_INDEX_PUBLISH_URL is required when --execute is set")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	status, response, err := publishJSON(ctx, client, report.PublishURL, report.Method, strings.TrimSpace(opts.Token), report.Payload)
	report.Status = status
	report.Response = response
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, err.Error())
		return report, err
	}
	report.OK = true
	report.Published = true
	if report.ReceiptFile != "" {
		receipt, err := buildSnapshotLifecycleIndexPublishReceipt(report)
		if err != nil {
			report.ValidationErrors = append(report.ValidationErrors, err.Error())
			report.OK = false
			return report, err
		}
		if err := writeJSONFile(report.ReceiptFile, receipt); err != nil {
			err = fmt.Errorf("write publish receipt: %w", err)
			report.ValidationErrors = append(report.ValidationErrors, err.Error())
			report.OK = false
			return report, err
		}
	}
	return report, nil
}

func buildSnapshotLifecycleIndexPublishReceipt(report snapshotLifecycleIndexPublishReport) (snapshotLifecycleIndexPublishReceipt, error) {
	payloadSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(report.Payload)
	if err != nil {
		return snapshotLifecycleIndexPublishReceipt{}, fmt.Errorf("encode publish receipt payload hash: %w", err)
	}
	return snapshotLifecycleIndexPublishReceipt{
		Kind:          "contextdb.lifecycle.index.publish.receipt",
		SchemaVersion: 1,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		IndexFile:     report.IndexFile,
		PublishURL:    report.PublishURL,
		Method:        report.Method,
		Status:        report.Status,
		Response:      report.Response,
		PayloadSHA256: payloadSHA,
		Payload:       report.Payload,
	}, nil
}

func verifySnapshotLifecycleIndexPublishReceipt(receiptPath, indexPath string) (snapshotLifecycleIndexPublishReceiptVerifyReport, error) {
	receiptPath = strings.TrimSpace(receiptPath)
	indexPath = strings.TrimSpace(indexPath)
	report := snapshotLifecycleIndexPublishReceiptVerifyReport{
		ReceiptFile: receiptPath,
		IndexFile:   indexPath,
	}
	if receiptPath == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--receipt is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if indexPath == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--in is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	receiptData, err := os.ReadFile(receiptPath)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read publish receipt: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	var receipt snapshotLifecycleIndexPublishReceipt
	if err := json.Unmarshal(receiptData, &receipt); err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode publish receipt: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	index, err := readSnapshotLifecycleIndex(indexPath)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read lifecycle index: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	expectedPayload := buildSnapshotLifecycleIndexPublishPayload(index)
	expectedSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(expectedPayload)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, err.Error())
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	receiptSHA, err := snapshotLifecycleIndexPublishPayloadSHA256(receipt.Payload)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, err.Error())
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	report.ReceiptKind = receipt.Kind
	report.ReceiptGeneratedAt = receipt.GeneratedAt
	report.ReceiptIndexFile = receipt.IndexFile
	report.ReceiptStatus = receipt.Status
	report.ReceiptPayloadSHA256 = strings.TrimSpace(receipt.PayloadSHA256)
	report.ExpectedPayloadSHA256 = expectedSHA
	report.ReceiptPayload = receipt.Payload
	report.ExpectedPayload = expectedPayload
	if receipt.Kind != "contextdb.lifecycle.index.publish.receipt" {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported receipt kind %q", receipt.Kind))
	}
	if receipt.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported receipt schema_version %d", receipt.SchemaVersion))
	}
	if strings.TrimSpace(receipt.PayloadSHA256) == "" {
		report.ValidationErrors = append(report.ValidationErrors, "receipt payload_sha256 is empty")
	} else if !strings.EqualFold(strings.TrimSpace(receipt.PayloadSHA256), receiptSHA) {
		report.ValidationErrors = append(report.ValidationErrors, "receipt payload_sha256 does not match receipt payload")
	}
	if !strings.EqualFold(receiptSHA, expectedSHA) || !reflect.DeepEqual(receipt.Payload, expectedPayload) {
		report.ValidationErrors = append(report.ValidationErrors, "receipt payload does not match lifecycle index publish payload")
	}
	if filepath.Base(strings.TrimSpace(receipt.IndexFile)) != filepath.Base(indexPath) {
		report.ValidationErrors = append(report.ValidationErrors, "receipt index_file does not match lifecycle index")
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, fmt.Errorf("publish receipt verification failed: %s", strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func snapshotLifecycleIndexPublishPayloadSHA256(payload snapshotLifecycleIndexPublishPayload) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("encode publish payload hash: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func buildSnapshotLifecycleIndexPublishPayload(index snapshotLifecycleIndex) snapshotLifecycleIndexPublishPayload {
	payload := snapshotLifecycleIndexPublishPayload{
		Kind:             "contextdb.lifecycle.index",
		SchemaVersion:    index.SchemaVersion,
		IndexFile:        filepath.Base(strings.TrimSpace(index.IndexFile)),
		GeneratedAt:      index.GeneratedAt,
		ContextDBVersion: index.ContextDBVersion,
		Dir:              filepath.Base(strings.TrimSpace(index.Dir)),
		Namespace:        index.Namespace,
		Keep:             index.Keep,
		TotalBundles:     index.TotalBundles,
		KeepBundles:      index.KeepBundles,
		PruneableBundles: index.PruneableBundles,
	}
	for _, bundle := range index.Bundles {
		summary := snapshotLifecycleIndexPublishBundleSummary{
			Namespace:     bundle.Namespace,
			CreatedAt:     bundle.CreatedAt,
			Summary:       filepath.Base(strings.TrimSpace(bundle.Summary)),
			Promoted:      bundle.Promoted,
			Decision:      bundle.Decision,
			ArtifactCount: len(bundle.Artifacts),
		}
		for _, artifact := range bundle.Artifacts {
			if artifact.Exists {
				summary.ExistingBytes += artifact.Bytes
			}
			if strings.TrimSpace(artifact.ChecksumSHA256) != "" {
				summary.IndexedSHA256s++
			}
		}
		payload.Bundles = append(payload.Bundles, summary)
	}
	return payload
}

func buildSnapshotLifecycleIndexPublishDriftReport(ctx context.Context, client *http.Client, path string, opts snapshotLifecycleIndexPublishDriftOptions) (snapshotLifecycleIndexPublishDriftReport, error) {
	path = strings.TrimSpace(path)
	report := snapshotLifecycleIndexPublishDriftReport{
		IndexFile:    path,
		PublishedURL: strings.TrimSpace(opts.PublishedURL),
		Method:       strings.ToUpper(strings.TrimSpace(opts.Method)),
	}
	if report.Method == "" {
		report.Method = http.MethodGet
	}
	if path == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--in is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if report.PublishedURL == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--published-url or CONTEXTDB_LIFECYCLE_INDEX_PUBLISHED_URL is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	index, err := readSnapshotLifecycleIndex(path)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read lifecycle index: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if index.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported index schema_version %d", index.SchemaVersion))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	report.LocalPayload = buildSnapshotLifecycleIndexPublishPayload(index)
	published, status, err := fetchSnapshotLifecycleIndexPublishedPayload(ctx, client, report.PublishedURL, report.Method, opts.Token)
	report.Status = status
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, err.Error())
		return report, err
	}
	report.PublishedPayload = published
	report.Differences = diffSnapshotLifecycleIndexPublishPayloads(report.LocalPayload, report.PublishedPayload)
	report.Drift = len(report.Differences) > 0
	report.OK = !report.Drift
	if report.Drift {
		report.RecommendedPublishCommand = recommendedSnapshotLifecycleIndexPublishCommand(path, report.PublishedURL)
		return report, fmt.Errorf("published lifecycle index drift found: %s", strings.Join(report.Differences, "; "))
	}
	return report, nil
}

func recommendedSnapshotLifecycleIndexPublishCommand(indexPath, publishURL string) string {
	command := "contextdb snapshot lifecycle index publish --in " + shellQuote(indexPath) + " --report"
	if strings.TrimSpace(publishURL) != "" {
		command += " --publish-url " + shellQuote(publishURL)
	}
	return command
}

func buildSnapshotLifecycleIndexPublishFreshnessReport(ctx context.Context, client *http.Client, opts snapshotLifecycleIndexPublishFreshnessOptions) (snapshotLifecycleIndexPublishFreshnessReport, error) {
	now := opts.Now
	if now.IsZero() {
		now = time.Now()
	}
	maxAge := opts.MaxAge
	if maxAge <= 0 {
		maxAge = 24 * time.Hour
	}
	report := snapshotLifecycleIndexPublishFreshnessReport{
		PublishedURL:  strings.TrimSpace(opts.PublishedURL),
		Method:        strings.ToUpper(strings.TrimSpace(opts.Method)),
		CheckedAt:     now.UTC().Format(time.RFC3339),
		MaxAgeSeconds: int64(maxAge.Seconds()),
	}
	if report.Method == "" {
		report.Method = http.MethodGet
	}
	if report.PublishedURL == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--published-url or CONTEXTDB_LIFECYCLE_INDEX_PUBLISHED_URL is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	published, status, err := fetchSnapshotLifecycleIndexPublishedPayload(ctx, client, report.PublishedURL, report.Method, opts.Token)
	report.Status = status
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, err.Error())
		return report, err
	}
	report.PublishedPayload = published
	generatedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(published.GeneratedAt))
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("published generated_at is invalid: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	report.GeneratedAt = generatedAt.UTC().Format(time.RFC3339)
	age := now.Sub(generatedAt)
	if age < 0 {
		age = 0
	}
	report.AgeSeconds = int64(age.Seconds())
	report.Fresh = age <= maxAge
	report.OK = report.Fresh
	if !report.Fresh {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("published generated_at age %s exceeds max age %s", age.Round(time.Second), maxAge.Round(time.Second)))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}
