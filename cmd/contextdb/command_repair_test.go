package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/matryer/is"

	"github.com/antiartificial/contextdb/internal/core"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestBuildStoreConsistencyCheck(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	vecs := memstore.NewVectorIndex()
	kv := memstore.NewKVStore()
	nodeID := uuid.New()
	node := core.Node{
		ID:          nodeID,
		Namespace:   "prod",
		Properties:  map[string]any{"text": "store consistency probe"},
		Vector:      []float32{1, 0, 0, 0},
		Fingerprint: core.ContentFingerprint("store consistency probe"),
		Confidence:  0.9,
		ValidFrom:   time.Now().Add(-time.Minute),
		TxTime:      time.Now().Add(-time.Minute),
	}
	is.NoErr(graph.UpsertNode(ctx, node))
	vecs.RegisterNode(node)
	is.NoErr(vecs.Index(ctx, core.VectorEntry{Namespace: "prod", NodeID: &nodeID, Vector: node.Vector}))

	check := buildStoreConsistencyCheck(ctx, graph, vecs, kv, "prod", 10)

	is.True(check.OK)
	is.Equal(check.Name, "store_consistency")
	is.True(strings.Contains(check.Detail, "sampled=1"))
	is.True(strings.Contains(check.Detail, "fingerprints=1"))
	is.True(strings.Contains(check.Detail, "vectors=1"))
}
func TestBuildStoreConsistencyCheckFindsVectorRebuildCandidate(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	vecs := memstore.NewVectorIndex()
	kv := memstore.NewKVStore()
	node := core.Node{
		ID:         uuid.New(),
		Namespace:  "prod",
		Properties: map[string]any{"text": "missing vector index"},
		Vector:     []float32{1, 0, 0, 0},
		Confidence: 0.9,
		ValidFrom:  time.Now().Add(-time.Minute),
		TxTime:     time.Now().Add(-time.Minute),
	}
	is.NoErr(graph.UpsertNode(ctx, node))

	check := buildStoreConsistencyCheck(ctx, graph, vecs, kv, "prod", 10)

	is.True(!check.OK)
	is.True(strings.Contains(check.Detail, "vector rebuild candidate"))
}
func TestBuildKVConsistencyCheck(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	is.NoErr(kv.Set(ctx, "context:prod:hot", []byte("cached"), 0))

	check := buildKVConsistencyCheck(ctx, kv, []string{"context:prod:hot", "context:prod:hot"})

	is.True(check.OK)
	is.Equal(check.Name, "kv_consistency")
	is.True(strings.Contains(check.Detail, "keys=1"))
	is.True(strings.Contains(check.Detail, "present=1"))
	is.True(strings.Contains(check.Detail, "missing=0"))
}
func TestBuildKVConsistencyCheckFindsRefreshCandidate(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()

	check := buildKVConsistencyCheck(ctx, kv, []string{"context:prod:missing"})

	is.True(!check.OK)
	is.True(strings.Contains(check.Detail, "refresh_candidates=1"))
	is.True(strings.Contains(check.Detail, "kv refresh candidate"))
}
func TestBuildKVDerivedFreshnessCheck(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	now := time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC)
	value := kvRefreshRecentNodesValue{
		Kind:        "contextdb.kv.derived.recent_nodes.v1",
		Namespace:   "prod",
		GeneratedAt: now.Add(-30 * time.Minute).Format(time.RFC3339),
		Limit:       5,
		Nodes:       []kvRefreshRecentNodeValue{},
	}
	data, err := json.Marshal(value)
	is.NoErr(err)
	is.NoErr(kv.Set(ctx, "context:prod:recent-nodes", data, 0))

	check := buildKVDerivedFreshnessCheck(ctx, kv, []string{"context:prod:recent-nodes"}, time.Hour, now)

	is.True(check.OK)
	is.Equal(check.Name, "kv_derived_freshness")
	is.True(strings.Contains(check.Detail, "keys=1"))
	is.True(strings.Contains(check.Detail, "fresh=1"))
	is.True(strings.Contains(check.Detail, "stale=0"))
}
func TestBuildKVDerivedFreshnessCheckFindsStaleValue(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	now := time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC)
	value := kvRefreshRecentNodesValue{
		Kind:        "contextdb.kv.derived.recent_nodes.v1",
		Namespace:   "prod",
		GeneratedAt: now.Add(-3 * time.Hour).Format(time.RFC3339),
		Limit:       5,
		Nodes:       []kvRefreshRecentNodeValue{},
	}
	data, err := json.Marshal(value)
	is.NoErr(err)
	is.NoErr(kv.Set(ctx, "context:prod:recent-nodes", data, 0))

	check := buildKVDerivedFreshnessCheck(ctx, kv, []string{"context:prod:recent-nodes"}, time.Hour, now)

	is.True(!check.OK)
	is.True(strings.Contains(check.Detail, "stale=1"))
	is.True(strings.Contains(check.Detail, "exceeds max age"))
	is.True(strings.Contains(check.Detail, "recommended_repair_command=contextdb repair kv-cache"))
	is.True(strings.Contains(check.Detail, "--key 'context:prod:recent-nodes'"))
	is.True(strings.Contains(check.Detail, "--derive recent-nodes"))
	is.True(strings.Contains(check.Detail, "--derive-namespace 'prod'"))
	is.True(strings.Contains(check.Detail, "--report"))
}
func TestBuildKVDerivedFreshnessCheckRejectsInvalidValue(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	is.NoErr(kv.Set(ctx, "context:prod:recent-nodes", []byte(`{"kind":"literal","generated_at":"not-time"}`), 0))

	check := buildKVDerivedFreshnessCheck(ctx, kv, []string{"context:prod:recent-nodes", "context:prod:missing"}, time.Hour, time.Now())

	is.True(!check.OK)
	is.True(strings.Contains(check.Detail, "missing=1"))
	is.True(strings.Contains(check.Detail, "invalid=1"))
	is.True(strings.Contains(check.Detail, "unsupported kind"))
	is.True(strings.Contains(check.Detail, "recommended_repair_command=contextdb repair kv-cache"))
	is.True(strings.Contains(check.Detail, "--derive recent-nodes"))
}
func TestBuildKVRefreshReportDryRun(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	is.NoErr(kv.Set(ctx, "context:prod:present", []byte("cached"), 0))

	report, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:missing", "context:prod:present", "context:prod:missing"},
		Value:       []byte("refreshed"),
		ValueSource: "literal",
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.DryRun)
	is.Equal(report.GeneratedAt, "2026-06-01T12:00:00Z")
	is.Equal(report.Keys, 2)
	is.Equal(report.Present, 1)
	is.Equal(report.Missing, 1)
	is.Equal(report.RefreshCandidates, 1)
	is.Equal(report.Written, 0)
	is.Equal(report.Skipped, 1)
	is.Equal(report.Items[0].Action, "plan_write")
	is.Equal(report.Items[1].Action, "skip_present")
	value, err := kv.Get(ctx, "context:prod:missing")
	is.NoErr(err)
	is.Equal(len(value), 0)
}
func TestBuildKVRefreshReportExecute(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()

	report, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:       []string{"context:prod:missing"},
		Value:      []byte("refreshed"),
		TTLSeconds: 60,
		Execute:    true,
	})

	is.NoErr(err)
	is.True(report.OK)
	is.True(!report.DryRun)
	is.Equal(report.RefreshCandidates, 1)
	is.Equal(report.Written, 1)
	is.Equal(report.Items[0].Action, "written")
	is.Equal(report.Items[0].TTLSeconds, 60)
	value, err := kv.Get(ctx, "context:prod:missing")
	is.NoErr(err)
	is.Equal(string(value), "refreshed")
}
func TestBuildKVRefreshReceipt(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	value := []byte(`{"kind":"contextdb.kv.derived.recent_nodes","generated_at":"2026-06-01T12:00:00Z"}`)

	report, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:support:recent-nodes"},
		Value:       value,
		ValueSource: "derived:recent-nodes",
		Execute:     true,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	receipt, err := buildKVRefreshReceipt(report, value)

	is.NoErr(err)
	is.Equal(receipt.Kind, "contextdb.kv.refresh.receipt")
	is.Equal(receipt.SchemaVersion, 1)
	is.Equal(receipt.GeneratedAt, "2026-06-01T12:00:00Z")
	is.Equal(receipt.ValueSource, "derived:recent-nodes")
	is.True(receipt.ValueSHA256 != "")
	is.Equal(receipt.Report.Written, 1)
	is.Equal(receipt.RecommendedDoctorCommand, "contextdb doctor --kv-derived-key 'context:prod:support:recent-nodes' --report")
}
func TestVerifyKVRefreshReceipt(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	kv := memstore.NewKVStore()
	value := []byte(`{"kind":"contextdb.kv.derived.recent_nodes","generated_at":"2026-06-01T12:00:00Z"}`)

	refreshReport, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:support:recent-nodes"},
		Value:       value,
		ValueSource: "derived:recent-nodes",
		Execute:     true,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	receipt, err := buildKVRefreshReceipt(refreshReport, value)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "kv-refresh.receipt.json")
	valuePath := filepath.Join(dir, "kv-refresh.value.json")
	is.NoErr(writeJSONFile(receiptPath, receipt))
	is.NoErr(os.WriteFile(valuePath, value, 0o644))

	report, err := verifyKVRefreshReceipt(receiptPath, valuePath)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.StoredValueSHA256, report.ComputedValueSHA256)
	is.True(report.ComputedReportSHA256 != "")
	is.Equal(len(report.WrittenKeys), 1)
	is.Equal(report.WrittenKeys[0], "context:prod:support:recent-nodes")
	is.Equal(report.ComputedDoctorCommand, "contextdb doctor --kv-derived-key 'context:prod:support:recent-nodes' --report")
}
func TestVerifyKVRefreshReceiptRejectsMismatchedValue(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	kv := memstore.NewKVStore()
	value := []byte(`{"kind":"contextdb.kv.derived.recent_nodes","generated_at":"2026-06-01T12:00:00Z"}`)

	refreshReport, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:support:recent-nodes"},
		Value:       value,
		ValueSource: "derived:recent-nodes",
		Execute:     true,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	receipt, err := buildKVRefreshReceipt(refreshReport, value)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "kv-refresh.receipt.json")
	valuePath := filepath.Join(dir, "kv-refresh.value.json")
	is.NoErr(writeJSONFile(receiptPath, receipt))
	is.NoErr(os.WriteFile(valuePath, []byte(`{"kind":"other"}`), 0o644))

	report, err := verifyKVRefreshReceipt(receiptPath, valuePath)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "value_sha256 does not match"))
}
func TestPublicKVRefreshReceiptFixturesVerify(t *testing.T) {
	is := is.New(t)
	receiptPath := filepath.Join("..", "..", "docs", "public", "fixtures", "kv-refresh", "valid-receipt.json")
	valuePath := filepath.Join("..", "..", "docs", "public", "fixtures", "kv-refresh", "valid-value.json")

	report, err := verifyKVRefreshReceipt(receiptPath, valuePath)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.StoredValueSHA256, "22ec5bee03ae1823e17a0c5c0ef91a64f9a47653ceb918551fafd92e3809986a")
	is.Equal(report.ComputedValueSHA256, report.StoredValueSHA256)
	is.Equal(report.ComputedDoctorCommand, "contextdb doctor --kv-derived-key 'context:prod:support:recent-nodes' --report")
	is.Equal(len(report.WrittenKeys), 1)
	is.Equal(report.WrittenKeys[0], "context:prod:support:recent-nodes")
}
func TestPublicKVRefreshReceiptMismatchFixtureFails(t *testing.T) {
	is := is.New(t)
	receiptPath := filepath.Join("..", "..", "docs", "public", "fixtures", "kv-refresh", "valid-receipt.json")
	valuePath := filepath.Join("..", "..", "docs", "public", "fixtures", "kv-refresh", "mismatched-value.json")

	report, err := verifyKVRefreshReceipt(receiptPath, valuePath)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "value_sha256 does not match"))
}
func TestBuildKVRefreshReceiptVerifyCheck(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	kv := memstore.NewKVStore()
	value := []byte(`{"kind":"contextdb.kv.derived.recent_nodes","generated_at":"2026-06-01T12:00:00Z"}`)
	refreshReport, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:support:recent-nodes"},
		Value:       value,
		ValueSource: "derived:recent-nodes",
		Execute:     true,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	receipt, err := buildKVRefreshReceipt(refreshReport, value)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "kv-refresh.receipt.json")
	valuePath := filepath.Join(dir, "kv-refresh.value.json")
	is.NoErr(writeJSONFile(receiptPath, receipt))
	is.NoErr(os.WriteFile(valuePath, value, 0o644))

	check := buildKVRefreshReceiptVerifyCheck(receiptPath, valuePath)

	is.True(check.OK)
	is.Equal(check.Name, "kv_refresh_receipt_verify")
	is.True(strings.Contains(check.Detail, "written_keys=1"))
	is.True(strings.Contains(check.Detail, "value_sha256="+receipt.ValueSHA256))
	is.True(strings.Contains(check.Detail, "doctor_command=contextdb doctor --kv-derived-key 'context:prod:support:recent-nodes' --report"))
}
func TestBuildKVRefreshReceiptVerifyCheckReportsDrift(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	kv := memstore.NewKVStore()
	value := []byte(`{"kind":"contextdb.kv.derived.recent_nodes","generated_at":"2026-06-01T12:00:00Z"}`)
	refreshReport, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:support:recent-nodes"},
		Value:       value,
		ValueSource: "derived:recent-nodes",
		Execute:     true,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	receipt, err := buildKVRefreshReceipt(refreshReport, value)
	is.NoErr(err)
	receiptPath := filepath.Join(dir, "kv-refresh.receipt.json")
	valuePath := filepath.Join(dir, "kv-refresh.value.json")
	is.NoErr(writeJSONFile(receiptPath, receipt))
	is.NoErr(os.WriteFile(valuePath, []byte(`{"kind":"other"}`), 0o644))

	check := buildKVRefreshReceiptVerifyCheck(receiptPath, valuePath)

	is.True(!check.OK)
	is.Equal(check.Name, "kv_refresh_receipt_verify")
	is.True(strings.Contains(check.Detail, "value_sha256 does not match"))
}
func TestBuildKVRefreshReceiptRejectsDryRun(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	report, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:        []string{"context:prod:support:recent-nodes"},
		Value:       []byte("refreshed"),
		ValueSource: "derived:recent-nodes",
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)

	_, err = buildKVRefreshReceipt(report, []byte("refreshed"))

	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "requires executed report"))
}
func TestBuildKVRefreshReportOverwrite(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()
	is.NoErr(kv.Set(ctx, "context:prod:present", []byte("cached"), 0))

	report, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys:      []string{"context:prod:present"},
		Value:     []byte("refreshed"),
		Overwrite: true,
		Execute:   true,
	})

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.Present, 1)
	is.Equal(report.RefreshCandidates, 1)
	is.Equal(report.Written, 1)
	value, err := kv.Get(ctx, "context:prod:present")
	is.NoErr(err)
	is.Equal(string(value), "refreshed")
}
func TestBuildKVRefreshReportRequiresValue(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	kv := memstore.NewKVStore()

	report, err := buildKVRefreshReport(ctx, kv, kvRefreshOptions{
		Keys: []string{"context:prod:missing"},
	})

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "refresh value"))
}
func TestKVRefreshValueDerivesRecentNodes(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	olderID := uuid.New()
	newerID := uuid.New()
	is.NoErr(graph.UpsertNode(ctx, core.Node{
		ID:         olderID,
		Namespace:  "prod",
		Labels:     []string{"SessionContext"},
		Properties: map[string]any{"content": "older deploy note", "source": "standup"},
		ValidFrom:  time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC),
		TxTime:     time.Date(2026, 5, 1, 9, 0, 0, 0, time.UTC),
		Confidence: 0.8,
	}))
	is.NoErr(graph.UpsertNode(ctx, core.Node{
		ID:            newerID,
		Namespace:     "prod",
		Labels:        []string{"SessionContext"},
		Properties:    map[string]any{"content": "newer deploy note", "priority": "high"},
		ValidFrom:     time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC),
		TxTime:        time.Date(2026, 5, 1, 10, 0, 0, 0, time.UTC),
		Confidence:    0.9,
		EpistemicType: core.EpistemicObservation,
	}))

	data, source, err := kvRefreshValue(ctx, graph, kvRefreshValueOptions{
		Derive:          "recent-nodes",
		DeriveNamespace: "prod",
		DeriveLabels:    []string{"SessionContext"},
		DeriveLimit:     1,
	})

	is.NoErr(err)
	is.Equal(source, "derived:recent-nodes")
	var value kvRefreshRecentNodesValue
	is.NoErr(json.Unmarshal(data, &value))
	is.Equal(value.Kind, "contextdb.kv.derived.recent_nodes.v1")
	is.Equal(value.Namespace, "prod")
	is.Equal(value.Count, 1)
	is.Equal(value.Nodes[0].ID, newerID.String())
	is.Equal(value.Nodes[0].Text, "newer deploy note")
	is.Equal(value.Nodes[0].EpistemicType, core.EpistemicObservation)
	is.Equal(value.Nodes[0].Properties["priority"], "high")
}
func TestKVRefreshValueRejectsMixedSources(t *testing.T) {
	is := is.New(t)

	_, _, err := kvRefreshValue(context.Background(), memstore.NewGraphStore(), kvRefreshValueOptions{
		Value:  "literal",
		Derive: "recent-nodes",
	})

	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "mutually exclusive"))
}
func TestBuildVectorIndexRepairReportDryRun(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	vecs := memstore.NewVectorIndex()
	node := core.Node{
		ID:         uuid.New(),
		Namespace:  "prod",
		Properties: map[string]any{"text": "dry run repair candidate"},
		Vector:     []float32{1, 0, 0, 0},
		Confidence: 0.9,
		ValidFrom:  time.Now().Add(-time.Minute),
		TxTime:     time.Now().Add(-time.Minute),
	}
	is.NoErr(graph.UpsertNode(ctx, node))

	report, err := buildVectorIndexRepairReport(ctx, graph, vecs, "prod", 10, false)

	is.NoErr(err)
	is.True(report.OK)
	is.True(report.DryRun)
	is.Equal(report.SampledNodes, 1)
	is.Equal(report.VectorNodes, 1)
	is.Equal(report.CandidateIDs, []string{node.ID.String()})
	is.Equal(len(report.ReindexedIDs), 0)

	check := buildStoreConsistencyCheck(ctx, graph, vecs, memstore.NewKVStore(), "prod", 10)
	is.True(!check.OK)
}
func TestBuildVectorIndexRepairReportExecute(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	vecs := memstore.NewVectorIndex()
	node := core.Node{
		ID:         uuid.New(),
		Namespace:  "prod",
		Properties: map[string]any{"text": "execute repair candidate"},
		Vector:     []float32{1, 0, 0, 0},
		Confidence: 0.9,
		ValidFrom:  time.Now().Add(-time.Minute),
		TxTime:     time.Now().Add(-time.Minute),
	}
	is.NoErr(graph.UpsertNode(ctx, node))

	report, err := buildVectorIndexRepairReport(ctx, graph, vecs, "prod", 10, true)

	is.NoErr(err)
	is.True(report.OK)
	is.True(!report.DryRun)
	is.Equal(report.CandidateIDs, []string{node.ID.String()})
	is.Equal(report.ReindexedIDs, []string{node.ID.String()})

	check := buildStoreConsistencyCheck(ctx, graph, vecs, memstore.NewKVStore(), "prod", 10)
	is.True(check.OK)
}
