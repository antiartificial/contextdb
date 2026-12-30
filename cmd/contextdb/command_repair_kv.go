package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/doctor"
	"github.com/antiartificial/contextdb/internal/store"
	"os"
	"sort"
	"strings"
	"time"
)

func buildKVConsistencyCheck(ctx context.Context, kv store.KVStore, keys []string) doctor.CheckResult {
	var normalized []string
	seen := map[string]struct{}{}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, key)
	}
	if len(normalized) == 0 {
		return doctor.CheckResult{Name: "kv_consistency", OK: true, Detail: "keys=0 present=0 missing=0 refresh_candidates=0"}
	}
	if kv == nil {
		return doctor.CheckResult{Name: "kv_consistency", OK: false, Detail: fmt.Sprintf("keys=%d present=0 missing=%d refresh_candidates=%d: kv store unavailable", len(normalized), len(normalized), len(normalized))}
	}
	present := 0
	var issues []string
	for _, key := range normalized {
		value, err := kv.Get(ctx, key)
		if err != nil {
			issues = append(issues, fmt.Sprintf("kv lookup failed for %q: %v", key, err))
			continue
		}
		if len(value) == 0 {
			issues = append(issues, fmt.Sprintf("kv refresh candidate %q", key))
			continue
		}
		present++
	}
	missing := len(normalized) - present
	detail := fmt.Sprintf("keys=%d present=%d missing=%d refresh_candidates=%d", len(normalized), present, missing, len(issues))
	if len(issues) > 0 {
		return doctor.CheckResult{Name: "kv_consistency", OK: false, Detail: detail + ": " + strings.Join(issues, "; ")}
	}
	return doctor.CheckResult{Name: "kv_consistency", OK: true, Detail: detail}
}

func buildKVDerivedFreshnessCheck(ctx context.Context, kv store.KVStore, keys []string, maxAge time.Duration, now time.Time) doctor.CheckResult {
	normalized := normalizeKVRefreshKeys(keys)
	if len(normalized) == 0 {
		return doctor.CheckResult{Name: "kv_derived_freshness", OK: true, Detail: "keys=0 fresh=0 stale=0 missing=0 invalid=0"}
	}
	if maxAge <= 0 {
		maxAge = 24 * time.Hour
	}
	if now.IsZero() {
		now = time.Now()
	}
	if kv == nil {
		return doctor.CheckResult{Name: "kv_derived_freshness", OK: false, Detail: fmt.Sprintf("keys=%d fresh=0 stale=0 missing=%d invalid=0 max_age_seconds=%d: kv store unavailable", len(normalized), len(normalized), int(maxAge.Seconds()))}
	}
	fresh := 0
	stale := 0
	missing := 0
	invalid := 0
	var issues []string
	var derivedNamespaces []string
	for _, key := range normalized {
		data, err := kv.Get(ctx, key)
		if err != nil {
			invalid++
			issues = append(issues, fmt.Sprintf("kv lookup failed for %q: %v", key, err))
			continue
		}
		if len(data) == 0 {
			missing++
			issues = append(issues, fmt.Sprintf("derived kv value missing %q", key))
			continue
		}
		var value kvDerivedFreshnessValue
		if err := json.Unmarshal(data, &value); err != nil {
			invalid++
			issues = append(issues, fmt.Sprintf("derived kv value %q is invalid JSON: %v", key, err))
			continue
		}
		if !strings.HasPrefix(strings.TrimSpace(value.Kind), "contextdb.kv.derived.") {
			invalid++
			issues = append(issues, fmt.Sprintf("derived kv value %q has unsupported kind %q", key, value.Kind))
			continue
		}
		if strings.TrimSpace(value.Namespace) != "" {
			derivedNamespaces = append(derivedNamespaces, strings.TrimSpace(value.Namespace))
		}
		generatedAt, err := time.Parse(time.RFC3339, strings.TrimSpace(value.GeneratedAt))
		if err != nil {
			invalid++
			issues = append(issues, fmt.Sprintf("derived kv value %q generated_at is invalid: %v", key, err))
			continue
		}
		age := now.Sub(generatedAt)
		if age < 0 {
			age = 0
		}
		if age > maxAge {
			stale++
			issues = append(issues, fmt.Sprintf("derived kv value %q age %s exceeds max age %s", key, age.Round(time.Second), maxAge.Round(time.Second)))
			continue
		}
		fresh++
	}
	detail := fmt.Sprintf("keys=%d fresh=%d stale=%d missing=%d invalid=%d max_age_seconds=%d", len(normalized), fresh, stale, missing, invalid, int(maxAge.Seconds()))
	if len(issues) > 0 {
		detail += "; recommended_repair_command=" + recommendedKVDerivedFreshnessRepairCommand(normalized, derivedNamespaces)
		return doctor.CheckResult{Name: "kv_derived_freshness", OK: false, Detail: detail + ": " + strings.Join(issues, "; ")}
	}
	return doctor.CheckResult{Name: "kv_derived_freshness", OK: true, Detail: detail}
}

func recommendedKVDerivedFreshnessRepairCommand(keys, namespaces []string) string {
	command := "contextdb repair kv-cache"
	for _, key := range keys {
		command += " --key " + shellQuote(key)
	}
	command += " --derive recent-nodes --derive-namespace " + shellQuote(preferredKVDerivedFreshnessNamespace(keys, namespaces)) + " --report"
	return command
}

func preferredKVDerivedFreshnessNamespace(keys, namespaces []string) string {
	for _, namespace := range namespaces {
		if strings.TrimSpace(namespace) != "" {
			return strings.TrimSpace(namespace)
		}
	}
	for _, key := range keys {
		parts := strings.Split(strings.TrimSpace(key), ":")
		if len(parts) >= 4 && strings.TrimSpace(parts[2]) != "" {
			return strings.TrimSpace(parts[2])
		}
		if len(parts) >= 3 && strings.TrimSpace(parts[1]) != "" {
			return strings.TrimSpace(parts[1])
		}
	}
	return "default"
}

func buildKVRefreshReport(ctx context.Context, kv store.KVStore, opts kvRefreshOptions) (kvRefreshReport, error) {
	generatedAt := opts.GeneratedAt
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	report := kvRefreshReport{
		SchemaVersion:    1,
		ContextDBVersion: buildinfo.Version,
		GeneratedAt:      generatedAt.UTC().Format(time.RFC3339),
		DryRun:           !opts.Execute,
		Execute:          opts.Execute,
		Overwrite:        opts.Overwrite,
		TTLSeconds:       opts.TTLSeconds,
		ValueSource:      strings.TrimSpace(opts.ValueSource),
	}
	if report.ValueSource == "" {
		report.ValueSource = "literal"
	}
	keys := normalizeKVRefreshKeys(opts.Keys)
	report.Keys = len(keys)
	if len(keys) == 0 {
		report.ValidationErrors = append(report.ValidationErrors, "at least one --key is required")
	}
	if len(opts.Value) == 0 {
		report.ValidationErrors = append(report.ValidationErrors, "refresh value must not be empty")
	}
	if opts.TTLSeconds < 0 {
		report.ValidationErrors = append(report.ValidationErrors, "--ttl must be zero or positive")
	}
	if kv == nil {
		report.ValidationErrors = append(report.ValidationErrors, "kv store unavailable")
	}
	if len(report.ValidationErrors) > 0 {
		report.OK = false
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	for _, key := range keys {
		item := kvRefreshPlanItem{Key: key, ValueBytes: len(opts.Value), TTLSeconds: opts.TTLSeconds}
		value, err := kv.Get(ctx, key)
		if err != nil {
			item.Action = "error"
			item.Error = err.Error()
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("kv lookup failed for %q: %v", key, err))
			report.Items = append(report.Items, item)
			continue
		}
		item.Present = len(value) > 0
		if item.Present {
			report.Present++
		} else {
			report.Missing++
		}
		if item.Present && !opts.Overwrite {
			item.Action = "skip_present"
			report.Skipped++
			report.Items = append(report.Items, item)
			continue
		}
		report.RefreshCandidates++
		if !opts.Execute {
			item.Action = "plan_write"
			report.Items = append(report.Items, item)
			continue
		}
		if err := kv.Set(ctx, key, opts.Value, opts.TTLSeconds); err != nil {
			item.Action = "error"
			item.Error = err.Error()
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("kv write failed for %q: %v", key, err))
			report.Items = append(report.Items, item)
			continue
		}
		item.Action = "written"
		report.Written++
		report.Items = append(report.Items, item)
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func buildKVRefreshReceipt(report kvRefreshReport, value []byte) (kvRefreshReceipt, error) {
	if !report.Execute || report.DryRun {
		return kvRefreshReceipt{}, errors.New("kv refresh receipt requires executed report")
	}
	if report.ValueSource != "derived:recent-nodes" {
		return kvRefreshReceipt{}, errors.New("kv refresh receipt requires derived recent-nodes value source")
	}
	sum := sha256.Sum256(value)
	return kvRefreshReceipt{
		Kind:                     "contextdb.kv.refresh.receipt",
		SchemaVersion:            1,
		GeneratedAt:              report.GeneratedAt,
		ContextDBVersion:         buildinfo.Version,
		ValueSource:              report.ValueSource,
		ValueSHA256:              hex.EncodeToString(sum[:]),
		RecommendedDoctorCommand: kvRefreshReceiptDoctorCommand(report),
		Report:                   report,
	}, nil
}

func verifyKVRefreshReceipt(receiptPath, valuePath string) (kvRefreshReceiptVerifyReport, error) {
	report := kvRefreshReceiptVerifyReport{
		ReceiptFile: strings.TrimSpace(receiptPath),
		ValueFile:   strings.TrimSpace(valuePath),
	}
	if report.ReceiptFile == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--receipt is required")
		report.OK = false
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	data, err := os.ReadFile(report.ReceiptFile)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read receipt: %v", err))
		report.OK = false
		return report, err
	}
	var receipt kvRefreshReceipt
	if err := json.Unmarshal(data, &receipt); err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode receipt: %v", err))
		report.OK = false
		return report, err
	}

	report.Kind = receipt.Kind
	report.SchemaVersion = receipt.SchemaVersion
	report.ContextDBVersion = receipt.ContextDBVersion
	report.ValueSource = receipt.ValueSource
	report.StoredValueSHA256 = receipt.ValueSHA256
	report.RecommendedDoctorCommand = receipt.RecommendedDoctorCommand
	report.ComputedDoctorCommand = kvRefreshReceiptDoctorCommand(receipt.Report)
	report.WrittenKeys = kvRefreshReceiptWrittenKeys(receipt.Report)

	reportData, err := json.Marshal(receipt.Report)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("marshal embedded report: %v", err))
	} else {
		sum := sha256.Sum256(reportData)
		report.ComputedReportSHA256 = hex.EncodeToString(sum[:])
	}

	if receipt.Kind != "contextdb.kv.refresh.receipt" {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("kind = %q, want contextdb.kv.refresh.receipt", receipt.Kind))
	}
	if receipt.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("schema_version = %d, want 1", receipt.SchemaVersion))
	}
	if receipt.ValueSource != "derived:recent-nodes" {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("value_source = %q, want derived:recent-nodes", receipt.ValueSource))
	}
	if !receipt.Report.Execute || receipt.Report.DryRun {
		report.ValidationErrors = append(report.ValidationErrors, "embedded report must be executed")
	}
	if !receipt.Report.OK {
		report.ValidationErrors = append(report.ValidationErrors, "embedded report ok must be true")
	}
	if receipt.Report.ValueSource != receipt.ValueSource {
		report.ValidationErrors = append(report.ValidationErrors, "receipt value_source does not match embedded report value_source")
	}
	if receipt.GeneratedAt != receipt.Report.GeneratedAt {
		report.ValidationErrors = append(report.ValidationErrors, "receipt generated_at does not match embedded report generated_at")
	}
	if len(report.WrittenKeys) == 0 {
		report.ValidationErrors = append(report.ValidationErrors, "embedded report has no written keys")
	}
	if !isLowerHexSHA256(receipt.ValueSHA256) {
		report.ValidationErrors = append(report.ValidationErrors, "value_sha256 must be a lowercase SHA-256 hex digest")
	}
	if receipt.RecommendedDoctorCommand != report.ComputedDoctorCommand {
		report.ValidationErrors = append(report.ValidationErrors, "recommended_doctor_command does not match embedded report")
	}
	if report.ValueFile != "" {
		value, err := os.ReadFile(report.ValueFile)
		if err != nil {
			report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read value file: %v", err))
		} else {
			sum := sha256.Sum256(value)
			report.ComputedValueSHA256 = hex.EncodeToString(sum[:])
			if receipt.ValueSHA256 != report.ComputedValueSHA256 {
				report.ValidationErrors = append(report.ValidationErrors, "value_sha256 does not match --value-file")
			}
		}
	}

	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func kvRefreshReceiptWrittenKeys(report kvRefreshReport) []string {
	seen := map[string]struct{}{}
	out := []string{}
	for _, item := range report.Items {
		if item.Action != "written" {
			continue
		}
		key := strings.TrimSpace(item.Key)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, key)
	}
	return out
}

func kvRefreshValue(ctx context.Context, graph store.GraphStore, opts kvRefreshValueOptions) ([]byte, string, error) {
	value := strings.TrimSpace(opts.Value)
	valueFile := strings.TrimSpace(opts.ValueFile)
	derive := strings.TrimSpace(opts.Derive)
	explicitSources := 0
	for _, source := range []string{value, valueFile, derive} {
		if source != "" {
			explicitSources++
		}
	}
	if explicitSources > 1 {
		return nil, "", errors.New("--value, --value-file, and --derive are mutually exclusive")
	}
	if valueFile != "" {
		data, err := os.ReadFile(valueFile)
		if err != nil {
			return nil, "", fmt.Errorf("read --value-file: %w", err)
		}
		return data, "file:" + valueFile, nil
	}
	if derive != "" {
		switch derive {
		case "recent-nodes":
			value, err := deriveKVRefreshRecentNodesValue(ctx, graph, opts)
			if err != nil {
				return nil, "", err
			}
			data, err := json.MarshalIndent(value, "", "  ")
			if err != nil {
				return nil, "", fmt.Errorf("marshal derived recent-nodes value: %w", err)
			}
			data = append(data, '\n')
			return data, "derived:recent-nodes", nil
		default:
			return nil, "", fmt.Errorf("unsupported --derive %q", derive)
		}
	}
	return []byte(value), "literal", nil
}

func deriveKVRefreshRecentNodesValue(ctx context.Context, graph store.GraphStore, opts kvRefreshValueOptions) (kvRefreshRecentNodesValue, error) {
	if graph == nil {
		return kvRefreshRecentNodesValue{}, errors.New("graph store unavailable")
	}
	namespace := strings.TrimSpace(opts.DeriveNamespace)
	if namespace == "" {
		namespace = "default"
	}
	limit := opts.DeriveLimit
	if limit <= 0 {
		limit = 5
	}
	labels := normalizeKVRefreshKeys(opts.DeriveLabels)
	nodes, err := graph.ValidAt(ctx, namespace, time.Now(), labels)
	if err != nil {
		return kvRefreshRecentNodesValue{}, fmt.Errorf("derive recent-nodes: %w", err)
	}
	sort.SliceStable(nodes, func(i, j int) bool {
		left := nodes[i].TxTime
		if left.IsZero() {
			left = nodes[i].ValidFrom
		}
		right := nodes[j].TxTime
		if right.IsZero() {
			right = nodes[j].ValidFrom
		}
		return left.After(right)
	})
	if len(nodes) > limit {
		nodes = nodes[:limit]
	}
	value := kvRefreshRecentNodesValue{
		Kind:        "contextdb.kv.derived.recent_nodes.v1",
		Namespace:   namespace,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		Limit:       limit,
		Labels:      labels,
		Count:       len(nodes),
		Nodes:       make([]kvRefreshRecentNodeValue, 0, len(nodes)),
	}
	for _, node := range nodes {
		item := kvRefreshRecentNodeValue{
			ID:            node.ID.String(),
			Labels:        append([]string(nil), node.Labels...),
			Text:          core.NodeText(node),
			Confidence:    node.Confidence,
			EpistemicType: node.EpistemicType,
			Properties:    compactKVRefreshNodeProperties(node.Properties),
		}
		if !node.TxTime.IsZero() {
			item.TxTime = node.TxTime.UTC().Format(time.RFC3339)
		}
		if !node.ValidFrom.IsZero() {
			item.ValidFrom = node.ValidFrom.UTC().Format(time.RFC3339)
		}
		value.Nodes = append(value.Nodes, item)
	}
	return value, nil
}

func compactKVRefreshNodeProperties(properties map[string]any) map[string]any {
	if len(properties) == 0 {
		return nil
	}
	compact := make(map[string]any, len(properties))
	for key, value := range properties {
		switch key {
		case "text", "content":
			continue
		default:
			compact[key] = value
		}
	}
	if len(compact) == 0 {
		return nil
	}
	return compact
}

func normalizeKVRefreshKeys(keys []string) []string {
	var normalized []string
	seen := map[string]struct{}{}
	for _, key := range keys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		normalized = append(normalized, key)
	}
	return normalized
}

func buildKVRefreshReceiptVerifyCheck(receiptPath, valuePath string) doctor.CheckResult {
	report, err := verifyKVRefreshReceipt(receiptPath, valuePath)
	detail := fmt.Sprintf("receipt=%s value_file=%s value_sha256=%s written_keys=%d doctor_command=%s",
		report.ReceiptFile,
		report.ValueFile,
		report.StoredValueSHA256,
		len(report.WrittenKeys),
		report.ComputedDoctorCommand)
	if err != nil {
		if len(report.ValidationErrors) > 0 {
			detail += ": " + strings.Join(report.ValidationErrors, "; ")
		} else {
			detail += ": " + err.Error()
		}
		return doctor.CheckResult{Name: "kv_refresh_receipt_verify", OK: false, Detail: strings.TrimSpace(detail)}
	}
	return doctor.CheckResult{Name: "kv_refresh_receipt_verify", OK: true, Detail: strings.TrimSpace(detail)}
}
