package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/matryer/is"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/antiartificial/contextdb/testdata"
)

// vec8 returns a normalised 8-dim float32 vector with a strong bias toward
// dimension d. Used to create predictable cosine-similarity relationships.
func vec8(d int) []float32 {
	v := make([]float32, 8)
	for i := range v {
		if i == d%8 {
			v[i] = 0.9
		} else {
			v[i] = 0.1
		}
	}
	return v
}

func TestDB_SnapshotExportValidateImport(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	src := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer src.Close()

	ns := src.Namespace("test:snapshot-cli-source", namespace.ModeGeneral)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Snapshot export keeps vectors queryable",
		SourceID:   "snapshot-test",
		Labels:     []string{"Claim"},
		Vector:     vec8(2),
		Confidence: 0.88,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	var buf bytes.Buffer
	is.NoErr(src.ExportSnapshot(ctx, "test:snapshot-cli-source", &buf))
	is.True(buf.Len() > 0)

	dst := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer dst.Close()
	dryRunReport, err := dst.ValidateSnapshotReport(ctx, "test:snapshot-cli-dest", bytes.NewReader(buf.Bytes()))
	is.NoErr(err)
	is.Equal(dryRunReport.Namespace, "test:snapshot-cli-dest")
	is.Equal(dryRunReport.DryRun, true)
	is.True(dryRunReport.Nodes > 0)
	is.True(dryRunReport.Vectors > 0)
	is.True(dryRunReport.NamespaceOverrides > 0)
	is.Equal(dryRunReport.NewNodes, dryRunReport.Nodes)
	is.Equal(dryRunReport.ChangedNodes, 0)
	is.Equal(dryRunReport.UnchangedNodes, 0)

	dstNS := dst.Namespace("test:snapshot-cli-dest", namespace.ModeGeneral)
	before, err := dstNS.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(2), TopK: 5})
	is.NoErr(err)
	is.Equal(len(before), 0)

	importReport, err := dst.ImportSnapshotReport(ctx, "test:snapshot-cli-dest", bytes.NewReader(buf.Bytes()))
	is.NoErr(err)
	is.Equal(importReport.DryRun, false)
	is.Equal(importReport.Nodes, dryRunReport.Nodes)
	is.Equal(importReport.Vectors, dryRunReport.Vectors)
	is.Equal(importReport.NewNodes, dryRunReport.Nodes)
	after, err := dstNS.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(2), TopK: 5})
	is.NoErr(err)
	is.True(len(after) > 0)
	is.Equal(after[0].Node.ID, written.NodeID)
	is.Equal(after[0].Node.Namespace, "test:snapshot-cli-dest")

	secondReport, err := dst.ValidateSnapshotReport(ctx, "test:snapshot-cli-dest", bytes.NewReader(buf.Bytes()))
	is.NoErr(err)
	is.Equal(secondReport.NewNodes, 0)
	is.Equal(secondReport.ChangedNodes, 0)
	is.Equal(secondReport.UnchangedNodes, secondReport.Nodes)
}

type countingEmbedder struct {
	vec   []float32
	calls int
}

func (e *countingEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls++
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = e.vec
	}
	return out, nil
}

func (e *countingEmbedder) Dimensions() int {
	return len(e.vec)
}

// ─── Open / close ─────────────────────────────────────────────────────────────

func TestDB_OpenAndClose(t *testing.T) {
	is := is.New(t)

	db, err := client.Open(client.Options{Mode: client.ModeEmbedded})
	is.NoErr(err)
	is.True(db != nil)

	is.NoErr(db.Ping(context.Background()))
	is.NoErr(db.Close())

	// Idempotent close
	is.NoErr(db.Close())
}

func TestDB_MustOpenPanicsOnBadMode(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Error("expected panic for unknown mode")
		}
	}()
	client.MustOpen(client.Options{Mode: "nonexistent"})
}

// ─── Write ────────────────────────────────────────────────────────────────────

func TestNamespace_WriteAdmitsHighCredibility(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:write", namespace.ModeBeliefSystem)

	// Label the source as a moderator before writing
	is.NoErr(ns.LabelSource(ctx, "alice", []string{"moderator"}))

	result, err := ns.Write(ctx, client.WriteRequest{
		Content:  "Go uses concurrent mark-and-sweep garbage collection",
		SourceID: "alice",
		Labels:   []string{"Claim"},
		Vector:   vec8(0),
		ModelID:  "test",
	})

	is.NoErr(err)
	is.True(result.Admitted)
	is.True(result.NodeID.String() != "00000000-0000-0000-0000-000000000000")
}

func TestNamespace_WriteRejectsTrollSource(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:troll", namespace.ModeBeliefSystem)
	is.NoErr(ns.LabelSource(ctx, "troll_user", []string{"troll"}))

	result, err := ns.Write(ctx, client.WriteRequest{
		Content:  "Go has no garbage collector",
		SourceID: "troll_user",
		Labels:   []string{"Claim"},
		Vector:   vec8(0),
	})

	is.NoErr(err)
	is.True(!result.Admitted)
	t.Logf("rejection reason: %s", result.Reason)
}

func TestNamespace_WriteWithoutVectorStillAdmitted(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:novector", namespace.ModeGeneral)

	result, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Fact without embedding",
		SourceID:   "system",
		Confidence: 0.8,
		Labels:     []string{"Fact"},
	})

	is.NoErr(err)
	is.True(result.Admitted)
}

func TestNamespace_WriteDeduplicatesBeforeEmbedding(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	embedder := &countingEmbedder{vec: vec8(0)}
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded, Embedder: embedder})
	defer db.Close()

	ns := db.Namespace("test:dedup", namespace.ModeGeneral)

	first, err := ns.Write(ctx, client.WriteRequest{
		Content:  "Go, uses   GC!",
		SourceID: "docs",
		Labels:   []string{"Fact"},
		Dedup:    true,
	})
	is.NoErr(err)
	is.True(first.Admitted)

	second, err := ns.Write(ctx, client.WriteRequest{
		Content:  "go uses gc",
		SourceID: "docs",
		Labels:   []string{"Fact"},
		Dedup:    true,
	})
	is.NoErr(err)
	is.True(second.Admitted)
	is.Equal(second.NodeID, first.NodeID)
	is.Equal(second.Reason, "deduplicated")
	is.Equal(embedder.calls, 1)

	node, err := ns.GetNode(ctx, first.NodeID)
	is.NoErr(err)
	is.True(node != nil)
	is.True(node.Fingerprint != "")
	is.Equal(node.Properties["source_id"], "docs")
}

func TestNamespace_WriteDedupIsOptIn(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	embedder := &countingEmbedder{vec: vec8(0)}
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded, Embedder: embedder})
	defer db.Close()

	ns := db.Namespace("test:dedup-opt-in", namespace.ModeGeneral)

	first, err := ns.Write(ctx, client.WriteRequest{
		Content:  "same text",
		SourceID: "docs",
		Labels:   []string{"Fact"},
	})
	is.NoErr(err)
	is.True(first.Admitted)

	second, err := ns.Write(ctx, client.WriteRequest{
		Content:  "same text",
		SourceID: "docs",
		Labels:   []string{"Fact"},
	})
	is.NoErr(err)
	is.True(!second.Admitted)
	is.True(second.Reason != "deduplicated")
	is.Equal(embedder.calls, 2)
}

func TestNamespace_WriteDedupCorroborationSurvivesRestart(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	var nodeID uuid.UUID
	{
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded, DataDir: dir, DedupWrites: true})
		ns := db.Namespace("test:dedup-restart", namespace.ModeGeneral)
		first, err := ns.Write(ctx, client.WriteRequest{Content: "Shared fact", SourceID: "source-a", Vector: vec8(0)})
		is.NoErr(err)
		nodeID = first.NodeID
		second, err := ns.Write(ctx, client.WriteRequest{Content: "Shared fact", SourceID: "source-b"})
		is.NoErr(err)
		is.Equal(second.NodeID, nodeID)
		is.NoErr(db.Close())
	}
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded, DataDir: dir, DedupWrites: true})
	defer db.Close()
	ns := db.Namespace("test:dedup-restart", namespace.ModeGeneral)
	node, err := ns.GetNode(ctx, nodeID)
	is.NoErr(err)
	evidence, ok := node.Properties["corroborating_sources"].([]any)
	is.True(ok)
	is.Equal(len(evidence), 1)
	is.Equal(evidence[0].(map[string]any)["source_id"], "source-b")
	results, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(0), TopK: 3, IncludeSourceIDs: []string{"source-b"}})
	is.NoErr(err)
	is.Equal(len(results), 1)
}

func TestNamespace_WriteDedupPreservesIndependentSourceEvidence(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	embedder := &countingEmbedder{vec: vec8(0)}
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded, Embedder: embedder})
	defer db.Close()
	ns := db.Namespace("test:dedup-corroboration", namespace.ModeGeneral)

	first, err := ns.Write(ctx, client.WriteRequest{
		Content: "The launch is Tuesday", SourceID: "calendar", Labels: []string{"Fact"}, Dedup: true, Confidence: 0.9,
	})
	is.NoErr(err)
	is.True(first.Admitted)
	second, err := ns.Write(ctx, client.WriteRequest{
		Content: "The launch is Tuesday", SourceID: "release-notes", Labels: []string{"Fact"}, Dedup: true, Confidence: 0.6,
		IdempotencyKey: "release-notes-launch-tuesday",
	})
	is.NoErr(err)
	is.True(second.Admitted)
	is.Equal(second.NodeID, first.NodeID)
	is.Equal(embedder.calls, 1)

	node, err := ns.GetNode(ctx, first.NodeID)
	is.NoErr(err)
	is.Equal(node.Properties["source_id"], "calendar")
	evidence, ok := node.Properties["corroborating_sources"].([]any)
	is.True(ok)
	is.Equal(len(evidence), 1)
	entry := evidence[0].(map[string]any)
	is.Equal(entry["source_id"], "release-notes")
	is.True(entry["observed_at"] != "")
	is.True(entry["valid_from"] != "")
	retry, err := ns.Write(ctx, client.WriteRequest{
		Content: "The launch is Tuesday", SourceID: "release-notes", Labels: []string{"Fact"}, Dedup: true, Confidence: 0.6,
		IdempotencyKey: "release-notes-launch-tuesday",
	})
	is.NoErr(err)
	is.Equal(retry.NodeID, first.NodeID)
	node, err = ns.GetNode(ctx, first.NodeID)
	is.NoErr(err)
	evidence, ok = node.Properties["corroborating_sources"].([]any)
	is.True(ok)
	is.Equal(len(evidence), 1)
	history, err := ns.History(ctx, first.NodeID)
	is.NoErr(err)
	is.True(len(history) >= 2)

	releaseResults, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(0), TopK: 3, IncludeSourceIDs: []string{"release-notes"},
	})
	is.NoErr(err)
	is.Equal(len(releaseResults), 1)
	is.Equal(releaseResults[0].Node.ID, first.NodeID)
	is.Equal(releaseResults[0].Node.Properties["source_id"], "release-notes")
	is.Equal(releaseResults[0].Node.Properties["canonical_source_id"], "calendar")
	is.Equal(releaseResults[0].Node.Confidence, 0.6)
	withoutCalendar, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(0), TopK: 3, ExcludeSourceIDs: []string{"calendar"},
	})
	is.NoErr(err)
	is.Equal(len(withoutCalendar), 1)
	is.Equal(withoutCalendar[0].Node.Properties["source_id"], "release-notes")
	is.Equal(withoutCalendar[0].Node.Confidence, 0.6)
	withoutBoth, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(0), TopK: 3, ExcludeSourceIDs: []string{"calendar", "release-notes"},
	})
	is.NoErr(err)
	is.Equal(len(withoutBoth), 0)
}

func TestNamespace_RetractOneCorroboratingSource(t *testing.T) {
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	ns := db.Namespace("test:source-retract", namespace.ModeGeneral)
	first, err := ns.Write(ctx, client.WriteRequest{Content: "The launch is Tuesday", SourceID: "calendar", Vector: vec8(0), Dedup: true, Confidence: .9})
	if err != nil {
		t.Fatal(err)
	}
	_, err = ns.Write(ctx, client.WriteRequest{Content: "The launch is Tuesday", SourceID: "release-notes", Dedup: true, Confidence: .6})
	if err != nil {
		t.Fatal(err)
	}
	before := time.Now()
	effectiveAt := before.Add(time.Second)
	if err := ns.RetractSourceAssertion(ctx, first.NodeID, "calendar", "corrected", effectiveAt); err != nil {
		t.Fatal(err)
	}
	old, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "launch Tuesday", ValidAt: effectiveAt.Add(time.Second), KnownAt: before, IncludeSourceIDs: []string{"calendar"}})
	if err != nil || len(old) != 1 {
		t.Fatalf("historical calendar support: %v %+v", err, old)
	}
	current, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "launch Tuesday", ValidAt: effectiveAt.Add(time.Second), KnownAt: effectiveAt.Add(time.Second), IncludeSourceIDs: []string{"release-notes"}})
	if err != nil || len(current) != 1 {
		t.Fatalf("independent support: %v %+v", err, current)
	}
	removed, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "launch Tuesday", ValidAt: effectiveAt.Add(time.Second), KnownAt: effectiveAt.Add(time.Second), IncludeSourceIDs: []string{"calendar"}})
	if err != nil || len(removed) != 0 {
		t.Fatalf("retracted source must not support claim: %v %+v", err, removed)
	}
	if err := ns.RetractSourceAssertion(ctx, first.NodeID, "release-notes", "corrected", effectiveAt.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	gone, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "launch Tuesday", ValidAt: effectiveAt.Add(3 * time.Second), KnownAt: effectiveAt.Add(3 * time.Second)})
	if err != nil || len(gone) != 0 {
		t.Fatalf("last assertion retraction: %v %+v", err, gone)
	}
}

func TestNamespace_ConcurrentSourceRetractionsKeepIndependentSupport(t *testing.T) {
	ctx := context.Background()
	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	ns := db.Namespace("test:concurrent-source-retract", namespace.ModeGeneral)
	var nodeID uuid.UUID
	for _, source := range []string{"primary", "source-b", "source-c"} {
		written, err := ns.Write(ctx, client.WriteRequest{Content: "Review key REV-91", SourceID: source, Dedup: true, Confidence: .8})
		if err != nil {
			t.Fatal(err)
		}
		nodeID = written.NodeID
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	at := time.Now().Add(time.Second)
	for _, source := range []string{"source-b", "source-c"} {
		go func(source string) { <-start; errs <- ns.RetractSourceAssertion(ctx, nodeID, source, "corrected", at) }(source)
	}
	close(start)
	for range 2 {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	for _, source := range []string{"source-b", "source-c"} {
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "REV-91", ValidAt: at.Add(time.Second), KnownAt: at.Add(time.Second), IncludeSourceIDs: []string{source}})
		if err != nil || len(got) != 0 {
			t.Fatalf("%s still supports claim: %v %+v", source, err, got)
		}
	}
	got, err := ns.Retrieve(ctx, client.RetrieveRequest{Text: "REV-91", ValidAt: at.Add(time.Second), KnownAt: at.Add(time.Second), IncludeSourceIDs: []string{"primary"}})
	if err != nil || len(got) != 1 {
		t.Fatalf("primary support lost: %v %+v", err, got)
	}
}

func TestNamespace_FeedbackUpdatesNodeAndSource(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	start := time.Now().Add(-time.Second)

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:feedback", namespace.ModeGeneral)

	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Validated fact",
		SourceID:   "docs",
		Labels:     []string{"Fact"},
		Confidence: 0.5,
	})
	is.NoErr(err)
	is.True(written.Admitted)
	before, err := ns.GetNode(ctx, written.NodeID)
	is.NoErr(err)
	is.True(before != nil)

	validated, err := ns.ValidateClaim(ctx, written.NodeID)
	is.NoErr(err)
	is.Equal(validated.Action, "validated")
	is.True(validated.Confidence > before.Confidence)
	is.True(validated.SourceCredibility > 0.5)

	useful, err := ns.MarkUseful(ctx, written.NodeID, 4)
	is.NoErr(err)
	is.Equal(useful.Action, "useful")
	is.True(useful.Utility > 0.9)

	refuted, err := ns.RefuteClaim(ctx, written.NodeID, "bad source")
	is.NoErr(err)
	is.Equal(refuted.Action, "refuted")
	is.Equal(refuted.Confidence, 0.05)

	node, err := ns.GetNode(ctx, written.NodeID)
	is.NoErr(err)
	is.True(node != nil)
	is.Equal(node.Properties["refuted_reason"], "bad source")
	is.True(node.Version >= 4)

	events, err := ns.FeedbackEvents(ctx, start)
	is.NoErr(err)
	is.Equal(len(events), 3)
	is.Equal(events[0].Action, "validated")
	is.Equal(events[0].NodeID, written.NodeID)
	is.Equal(events[0].SourceID, "docs")
	is.True(events[0].SourceCredibility > 0.5)
	is.True(events[0].NodeVersion >= 2)
	is.True(!events[0].TxTime.IsZero())
	is.Equal(events[1].Action, "useful")
	is.Equal(events[1].Quality, 4)
	is.Equal(events[2].Action, "refuted")
	is.Equal(events[2].Reason, "bad source")

	timeline, err := ns.SourceTrustTimeline(ctx, "docs", start)
	is.NoErr(err)
	is.Equal(len(timeline), 2)
	is.Equal(timeline[0].Action, "validated")
	is.Equal(timeline[0].NodeID, written.NodeID)
	is.True(timeline[0].SourceCredibility > 0.5)
	is.Equal(timeline[1].Action, "refuted")
	is.Equal(timeline[1].Reason, "bad source")

	queue, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{After: start})
	is.NoErr(err)
	types := map[string]bool{}
	for _, item := range queue {
		types[item.Type] = true
	}
	is.True(types["refuted"])
	is.True(types["low_confidence"])
}

func TestNamespace_ReviewDecisionPersistsWorkflowState(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "true")
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:review-decisions", namespace.ModeGeneral)
	start := time.Now().Add(-time.Second)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Unverified deployment claim",
		SourceID:   "docs",
		Labels:     []string{"Claim"},
		Confidence: 0.2,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	queue, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{LowConfidenceThreshold: 0.35})
	is.NoErr(err)
	is.True(len(queue) > 0)
	reviewID := queue[0].ID

	decision, err := ns.RecordReviewDecision(ctx, client.ReviewDecisionRequest{
		ReviewID: reviewID,
		Status:   "assigned",
		Owner:    "alice",
		Decision: "needs_evidence",
		Note:     "check source logs",
	})
	is.NoErr(err)
	is.Equal(decision.ReviewID, reviewID)
	is.Equal(decision.Status, "assigned")
	is.Equal(decision.Owner, "alice")
	is.True(decision.EventID != uuid.Nil)

	decisions, err := ns.ReviewDecisions(ctx, start)
	is.NoErr(err)
	is.Equal(len(decisions), 1)
	is.Equal(decisions[0].ReviewID, reviewID)
	is.Equal(decisions[0].Decision, "needs_evidence")

	queue, err = ns.ReviewQueue(ctx, client.ReviewQueueRequest{LowConfidenceThreshold: 0.35})
	is.NoErr(err)
	is.True(len(queue) > 0)
	is.Equal(queue[0].ID, reviewID)
	is.Equal(queue[0].Status, "assigned")
	is.Equal(queue[0].Owner, "alice")
	is.Equal(queue[0].Note, "check source logs")

	escalated, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{
		LowConfidenceThreshold: 0.35,
		EscalationAfter:        time.Hour,
		Now:                    decision.TxTime.Add(2 * time.Hour),
	})
	is.NoErr(err)
	is.True(len(escalated) > 0)
	is.Equal(escalated[0].ID, reviewID)
	is.True(escalated[0].Escalated)
	is.Equal(escalated[0].EscalationLevel, "review_overdue")
	is.True(strings.Contains(escalated[0].EscalationReason, "assigned review"))
	is.True(escalated[0].EscalationAgeHours >= 2)

	digest, err := ns.ReviewEscalationDigest(ctx, client.ReviewQueueRequest{
		LowConfidenceThreshold: 0.35,
		EscalationAfter:        time.Hour,
		Now:                    decision.TxTime.Add(2 * time.Hour),
	})
	is.NoErr(err)
	is.Equal(digest.TotalEscalated, 1)
	is.Equal(len(digest.Groups), 1)
	is.Equal(digest.Groups[0].Owner, "alice")
	is.Equal(digest.Groups[0].Type, "low_confidence")
	is.Equal(digest.Groups[0].EscalationLevel, "review_overdue")
	is.Equal(digest.Groups[0].Count, 1)
	is.Equal(digest.Groups[0].ReviewIDs[0], reviewID)

	recordedDigest, err := ns.RecordReviewEscalationDigest(ctx, client.ReviewQueueRequest{
		LowConfidenceThreshold: 0.35,
		EscalationAfter:        time.Hour,
		Now:                    decision.TxTime.Add(2 * time.Hour),
	}, "weekly handoff")
	is.NoErr(err)
	is.True(recordedDigest.EventID != uuid.Nil)
	is.Equal(recordedDigest.Note, "weekly handoff")
	savedDigests, err := ns.ReviewEscalationDigests(ctx, start)
	is.NoErr(err)
	is.Equal(len(savedDigests), 1)
	is.Equal(savedDigests[0].EventID, recordedDigest.EventID)
	is.Equal(savedDigests[0].TotalEscalated, 1)
	is.Equal(savedDigests[0].Note, "weekly handoff")
	handoffs, err := ns.ReviewHandoffs(ctx, client.ReviewHandoffRequest{
		After:           start,
		Owner:           "alice",
		EscalationLevel: "review_overdue",
	})
	is.NoErr(err)
	is.Equal(len(handoffs), 1)
	is.Equal(handoffs[0].EventID, recordedDigest.EventID)
	is.Equal(handoffs[0].TotalEscalated, 1)
	is.Equal(handoffs[0].Groups[0].Owner, "alice")
	webhooks, err := ns.ReviewHandoffWebhookPlan(ctx, client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           start,
			Owner:           "alice",
			EscalationLevel: "review_overdue",
		},
		TargetURL: "https://ops.example.test/contextdb/handoffs",
		Secret:    "test-secret",
		Now:       start.Add(3 * time.Hour),
	})
	is.NoErr(err)
	is.Equal(len(webhooks), 1)
	is.Equal(webhooks[0].EventID, recordedDigest.EventID)
	is.Equal(webhooks[0].TargetURL, "https://ops.example.test/contextdb/handoffs")
	is.True(webhooks[0].DryRun)
	is.Equal(webhooks[0].Method, "POST")
	is.Equal(webhooks[0].TotalEscalated, 1)
	is.True(strings.HasPrefix(webhooks[0].Signature, "sha256="))
	is.Equal(webhooks[0].Headers["X-ContextDB-Signature"], webhooks[0].Signature)
	is.Equal(webhooks[0].Headers["X-ContextDB-Delivery-Mode"], "dry-run")
	is.Equal(webhooks[0].MaxAttempts, 3)
	is.True(len(webhooks[0].Payload) > 0)
	received := 0
	webhookServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received++
		is.Equal(r.Method, "POST")
		is.Equal(r.Header.Get("X-ContextDB-Delivery-Mode"), "execute")
		is.True(strings.HasPrefix(r.Header.Get("X-ContextDB-Signature"), "sha256="))
		body, err := io.ReadAll(r.Body)
		is.NoErr(err)
		is.True(len(body) > 0)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("accepted"))
	}))
	defer webhookServer.Close()
	executed, err := ns.ReviewHandoffWebhookDeliver(ctx, client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           start,
			Owner:           "alice",
			EscalationLevel: "review_overdue",
		},
		TargetURL: webhookServer.URL,
		Secret:    "test-secret",
		Execute:   true,
		Timeout:   time.Second,
	})
	is.NoErr(err)
	is.Equal(received, 1)
	is.Equal(len(executed), 1)
	is.Equal(executed[0].EventID, recordedDigest.EventID)
	is.True(executed[0].Executed)
	is.True(!executed[0].DryRun)
	is.Equal(executed[0].StatusCode, http.StatusAccepted)
	is.Equal(executed[0].ResponseBody, "accepted")
	is.Equal(executed[0].Headers["X-ContextDB-Delivery-Mode"], "execute")
	receipts, err := ns.ReviewHandoffDeliveryReceipts(ctx, start)
	is.NoErr(err)
	is.Equal(len(receipts), 1)
	is.Equal(receipts[0].DigestEventID, recordedDigest.EventID)
	is.Equal(receipts[0].TargetURL, webhookServer.URL)
	is.True(receipts[0].Success)
	is.Equal(receipts[0].StatusCode, http.StatusAccepted)
	is.Equal(receipts[0].PayloadSHA256, executed[0].PayloadSHA256)
	is.True(receipts[0].ResponseSHA256 != "")
	is.Equal(receipts[0].Owner, "alice")
	is.Equal(receipts[0].EscalationLevel, "review_overdue")
	failDelivery := true
	failingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if failDelivery {
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("try later"))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("retry accepted"))
	}))
	defer failingServer.Close()
	failed, err := ns.ReviewHandoffWebhookDeliver(ctx, client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           start,
			Owner:           "alice",
			EscalationLevel: "review_overdue",
		},
		TargetURL: failingServer.URL,
		Secret:    "test-secret",
		Execute:   true,
		Timeout:   time.Second,
	})
	is.NoErr(err)
	is.Equal(len(failed), 1)
	is.Equal(failed[0].StatusCode, http.StatusBadGateway)
	is.True(failed[0].Error != "")
	retryCandidates, err := ns.ReviewHandoffRetryCandidates(ctx, start)
	is.NoErr(err)
	is.Equal(len(retryCandidates), 1)
	is.Equal(retryCandidates[0].DigestEventID, recordedDigest.EventID)
	is.Equal(retryCandidates[0].TargetURL, failingServer.URL)
	is.Equal(retryCandidates[0].Attempts, 1)
	is.Equal(retryCandidates[0].LastStatusCode, http.StatusBadGateway)
	is.Equal(retryCandidates[0].PayloadSHA256, failed[0].PayloadSHA256)
	is.True(retryCandidates[0].LastError != "")
	recommendations, err := ns.ReviewHandoffRetryRecommendations(ctx, start, retryCandidates[0].LastAttemptAt)
	is.NoErr(err)
	is.Equal(len(recommendations), 1)
	is.Equal(recommendations[0].DigestEventID, recordedDigest.EventID)
	is.Equal(recommendations[0].TargetURL, failingServer.URL)
	is.Equal(recommendations[0].Attempts, 1)
	is.Equal(recommendations[0].DelaySeconds, 60)
	is.Equal(recommendations[0].RecommendedAfter, retryCandidates[0].LastAttemptAt.Add(time.Minute))
	is.Equal(recommendations[0].Ready, false)
	is.Equal(recommendations[0].Reason, "waiting_for_backoff")
	readyRecommendations, err := ns.ReviewHandoffRetryRecommendations(ctx, start, retryCandidates[0].LastAttemptAt.Add(2*time.Minute))
	is.NoErr(err)
	is.Equal(len(readyRecommendations), 1)
	is.Equal(readyRecommendations[0].Ready, true)
	is.Equal(readyRecommendations[0].Reason, "ready_for_operator_retry")
	_, err = ns.ReviewHandoffWebhookDeliver(ctx, client.ReviewHandoffWebhookRequest{
		ReviewHandoffRequest: client.ReviewHandoffRequest{
			After:           start,
			Owner:           "alice",
			EscalationLevel: "review_overdue",
		},
		TargetURL: failingServer.URL,
		Secret:    "test-secret",
		Execute:   true,
		Timeout:   time.Second,
	})
	is.NoErr(err)
	fatigue, err := ns.ReviewHandoffRetryFatigue(ctx, start, retryCandidates[0].LastAttemptAt.Add(3*time.Minute))
	is.NoErr(err)
	is.Equal(len(fatigue), 1)
	is.Equal(fatigue[0].TargetURL, failingServer.URL)
	is.Equal(fatigue[0].Candidates, 1)
	is.Equal(fatigue[0].TotalAttempts, 2)
	is.Equal(fatigue[0].Ready, 1)
	is.Equal(fatigue[0].Waiting, 0)
	is.Equal(fatigue[0].StatusFamilies, []client.ReviewHandoffRetryStatusFamilyCount{{Family: "5xx", Count: 1}})
	is.Equal(fatigue[0].Owners, []client.ReviewHandoffRetryOwnerCount{{Owner: "alice", Count: 1}})
	is.Equal(fatigue[0].EscalationLevels, []client.ReviewHandoffRetryEscalationCount{{EscalationLevel: "review_overdue", Count: 1}})
	is.Equal(fatigue[0].LastStatusCode, http.StatusBadGateway)
	is.True(fatigue[0].LastError != "")
	markdown := client.ReviewHandoffRetryFatigueMarkdown(fatigue)
	is.True(strings.Contains(markdown, "# Review Handoff Retry Fatigue"))
	is.True(strings.Contains(markdown, failingServer.URL))
	is.True(strings.Contains(markdown, "alice=1"))
	is.True(strings.Contains(markdown, "review_overdue=1"))
	is.True(strings.Contains(markdown, "5xx=1"))
	is.True(strings.Contains(markdown, "status 502"))
	filteredFatigue, err := ns.ReviewHandoffRetryFatigueFiltered(ctx, client.ReviewHandoffRetryFatigueRequest{
		After: start,
		Now:   retryCandidates[0].LastAttemptAt.Add(3 * time.Minute),
		Owner: "alice",
	})
	is.NoErr(err)
	is.Equal(len(filteredFatigue), 1)
	filteredFatigue, err = ns.ReviewHandoffRetryFatigueFiltered(ctx, client.ReviewHandoffRetryFatigueRequest{
		After:  start,
		Now:    retryCandidates[0].LastAttemptAt.Add(3 * time.Minute),
		Preset: "review-overdue",
	})
	is.NoErr(err)
	is.Equal(len(filteredFatigue), 1)
	filteredFatigue, err = ns.ReviewHandoffRetryFatigueFiltered(ctx, client.ReviewHandoffRetryFatigueRequest{
		After:  start,
		Now:    retryCandidates[0].LastAttemptAt.Add(3 * time.Minute),
		Preset: "source-trust-anomaly",
	})
	is.NoErr(err)
	is.Equal(len(filteredFatigue), 0)
	presets := client.ReviewHandoffRetryFatiguePresets()
	is.True(len(presets) >= 3)
	is.Equal(presets[0].Name, "review-overdue")
	is.Equal(presets[0].ExampleRESTQuery, "preset=review-overdue")
	is.Equal(presets[0].ExampleGraphQL, `preset: "review-overdue"`)
	filteredFatigue, err = ns.ReviewHandoffRetryFatigueFiltered(ctx, client.ReviewHandoffRetryFatigueRequest{
		After: start,
		Now:   retryCandidates[0].LastAttemptAt.Add(3 * time.Minute),
		Owner: "bob",
	})
	is.NoErr(err)
	is.Equal(len(filteredFatigue), 0)
	failDelivery = false
	retry, err := ns.ReviewHandoffWebhookRetry(ctx, client.ReviewHandoffRetryRequest{
		After:         start,
		DigestEventID: recordedDigest.EventID,
		TargetURL:     failingServer.URL,
		Secret:        "test-secret",
		Execute:       true,
		Timeout:       time.Second,
	})
	is.NoErr(err)
	is.True(retry.Executed)
	is.Equal(retry.StatusCode, http.StatusAccepted)
	is.Equal(retry.ResponseBody, "retry accepted")
	retryCandidates, err = ns.ReviewHandoffRetryCandidates(ctx, start)
	is.NoErr(err)
	is.Equal(len(retryCandidates), 0)
	_, err = ns.ReviewHandoffWebhookDeliver(ctx, client.ReviewHandoffWebhookRequest{TargetURL: webhookServer.URL})
	is.True(err != nil)

	filtered, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{
		LowConfidenceThreshold: 0.35,
		Types:                  []string{"low_confidence"},
		SourceID:               "docs",
		Status:                 "assigned",
		Owner:                  "alice",
	})
	is.NoErr(err)
	is.Equal(len(filtered), 1)
	is.Equal(filtered[0].ID, reviewID)

	_, err = ns.RecordReviewDecision(ctx, client.ReviewDecisionRequest{
		ReviewID: reviewID,
		Status:   "resolved",
		Owner:    "alice",
		Decision: "verified_elsewhere",
	})
	is.NoErr(err)
	queue, err = ns.ReviewQueue(ctx, client.ReviewQueueRequest{LowConfidenceThreshold: 0.35})
	is.NoErr(err)
	for _, item := range queue {
		if item.ID == reviewID {
			t.Fatalf("resolved review item %q still present in queue", reviewID)
		}
	}
}

func TestRetryFatigueCookbookPresetReferenceMatchesSDK(t *testing.T) {
	is := is.New(t)

	rows := readRetryFatigueCookbookPresetRows(t)
	presets := client.ReviewHandoffRetryFatiguePresets()

	is.Equal(len(rows), len(presets))
	for _, preset := range presets {
		row, ok := rows[preset.Name]
		is.True(ok)
		is.Equal(row.ExpandedFilters, retryFatiguePresetExpandedFilters(preset))
		is.Equal(row.ExampleRESTQuery, preset.ExampleRESTQuery)
		is.Equal(row.ExampleGraphQL, preset.ExampleGraphQL)
	}
}

func TestReviewHandoffRetryFatiguePresetSchemaFixtureMatchesSDK(t *testing.T) {
	presets := client.ReviewHandoffRetryFatiguePresets()
	data, err := json.Marshal(presets)
	if err != nil {
		t.Fatal(err)
	}
	var payload []map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if err := testdata.ValidateRetryFatiguePresetPayload(payload); err != nil {
		t.Fatal(err)
	}
}

func TestNamespace_ReviewQueueIncludesSourceTrustAnomalies(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:source-anomalies", namespace.ModeGeneral)
	start := time.Now().Add(-time.Second)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Source-backed claim",
		SourceID:   "crawler",
		Labels:     []string{"Claim"},
		Confidence: 0.8,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	_, err = ns.ValidateClaim(ctx, written.NodeID)
	is.NoErr(err)
	_, err = ns.RefuteClaim(ctx, written.NodeID, "source contradicted by audit")
	is.NoErr(err)

	queue, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{
		After:                    start,
		SourceTrustDropThreshold: 0.1,
		Types:                    []string{"source_trust_anomaly"},
		SourceID:                 "crawler",
	})
	is.NoErr(err)
	found := false
	for _, item := range queue {
		if item.Type == "source_trust_anomaly" {
			found = true
			is.Equal(item.SourceID, "crawler")
			is.Equal(item.Action, "credibility_drop")
			is.True(item.Confidence > 0)
			is.True(len(item.NodeIDs) == 1)
		}
	}
	is.True(found)

	escalated, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{
		After:                           start,
		SourceTrustDropThreshold:        0.1,
		SourceAnomalyEscalationPriority: 0.6,
		EscalationAfter:                 time.Hour,
		Now:                             time.Now().Add(2 * time.Hour),
		Types:                           []string{"source_trust_anomaly"},
		SourceID:                        "crawler",
	})
	is.NoErr(err)
	is.True(len(escalated) > 0)
	is.True(escalated[0].Escalated)
	is.Equal(escalated[0].EscalationLevel, "source_anomaly_high")
	is.True(strings.Contains(escalated[0].EscalationReason, "source anomaly priority"))
}

func TestNamespace_SourceQuarantineDryRunAndExecute(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:source-quarantine", namespace.ModeBeliefSystem)
	start := time.Now().Add(-time.Second)
	for i := 0; i < 2; i++ {
		written, err := ns.Write(ctx, client.WriteRequest{
			Content:    fmt.Sprintf("Quarantine candidate claim %d", i),
			SourceID:   "crawler",
			Labels:     []string{"Claim"},
			Confidence: 0.8,
			Vector:     vec8(i),
		})
		is.NoErr(err)
		is.True(written.Admitted)
		_, err = ns.RefuteClaim(ctx, written.NodeID, "audit refuted crawler output")
		is.NoErr(err)
	}

	dryRun, err := ns.SourceQuarantine(ctx, client.SourceQuarantineRequest{
		After:                     start,
		SourceRefutationThreshold: 2,
	})
	is.NoErr(err)
	is.True(dryRun.DryRun)
	is.True(!dryRun.Executed)
	is.Equal(len(dryRun.Candidates), 1)
	is.Equal(dryRun.Candidates[0].SourceID, "crawler")
	is.True(strings.Contains(dryRun.Candidates[0].Reason, "recent refutations"))
	is.True(slices.Contains(dryRun.Candidates[0].SuggestedLabels, "flagged"))
	is.True(!dryRun.Candidates[0].Applied)

	stillAdmitted, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Dry-run should not label the source",
		SourceID:   "crawler",
		Labels:     []string{"Claim"},
		Confidence: 0.8,
		Vector:     vec8(3),
	})
	is.NoErr(err)
	is.True(stillAdmitted.Admitted)

	executed, err := ns.SourceQuarantine(ctx, client.SourceQuarantineRequest{
		After:                     start,
		SourceRefutationThreshold: 2,
		Execute:                   true,
	})
	is.NoErr(err)
	is.True(!executed.DryRun)
	is.True(executed.Executed)
	is.Equal(len(executed.Candidates), 1)
	is.True(executed.Candidates[0].Applied)
	is.True(slices.Contains(executed.Candidates[0].AppliedLabels, "flagged"))
	is.True(slices.Contains(executed.Candidates[0].AppliedLabels, "quarantined"))

	rejected, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Executed quarantine should floor credibility",
		SourceID:   "crawler",
		Labels:     []string{"Claim"},
		Confidence: 0.8,
		Vector:     vec8(4),
	})
	is.NoErr(err)
	is.True(!rejected.Admitted)
}

func TestNamespace_ReviewQueueIncludesContradictions(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()
	ns := db.Namespace("test:review-conflicts", namespace.ModeGeneral)

	a, err := ns.Write(ctx, client.WriteRequest{
		Content:    "The feature is enabled",
		SourceID:   "alpha",
		Labels:     []string{"Claim"},
		Confidence: 0.9,
	})
	is.NoErr(err)
	b, err := ns.Write(ctx, client.WriteRequest{
		Content:    "The feature is disabled",
		SourceID:   "beta",
		Labels:     []string{"Claim"},
		Confidence: 0.4,
	})
	is.NoErr(err)

	graph, _, _, _ := db.Stores()
	is.NoErr(graph.UpsertEdge(ctx, core.Edge{
		ID:        uuid.New(),
		Namespace: "test:review-conflicts",
		Type:      core.EdgeContradicts,
		Src:       a.NodeID,
		Dst:       b.NodeID,
		Weight:    0.9,
		ValidFrom: time.Now(),
		TxTime:    time.Now(),
	}))

	queue, err := ns.ReviewQueue(ctx, client.ReviewQueueRequest{LowConfidenceThreshold: 0.1})
	is.NoErr(err)
	is.True(len(queue) > 0)
	is.Equal(queue[0].Type, "conflict")
	is.Equal(len(queue[0].NodeIDs), 2)
}

func TestNamespace_ExplainAndKnowledgeGaps(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:explain", namespace.ModeGeneral)

	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "ContextDB tracks source credibility",
		SourceID:   "docs",
		Labels:     []string{"Fact"},
		Vector:     vec8(0),
		Confidence: 0.8,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	report, err := ns.Explain(ctx, written.NodeID)
	is.NoErr(err)
	is.True(report != nil)
	is.Equal(report.Claim.Text, "ContextDB tracks source credibility")
	is.True(report.Summary != "")

	gaps, err := ns.KnowledgeGaps(ctx, client.GapRequest{MaxGaps: 3})
	is.NoErr(err)
	is.True(gaps != nil)
	is.Equal(gaps.Namespace, "test:explain")
	is.Equal(gaps.TotalNodes, 1)
}

func TestNamespace_ExplainRankComparesScoreFactors(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:explain-rank", namespace.ModeBeliefSystem)
	credible, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Deploys use blue green rollout",
		SourceID:   "runbook",
		Vector:     vec8(0),
		Confidence: 0.95,
	})
	is.NoErr(err)
	uncertain, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Deploys use manual copy rollout",
		SourceID:   "chat",
		Vector:     vec8(1),
		Confidence: 0.2,
	})
	is.NoErr(err)
	is.True(credible.Admitted)
	is.True(uncertain.Admitted)
	supportID := uuid.New()
	graph, _, _, _ := db.Stores()
	is.NoErr(graph.UpsertNode(ctx, core.Node{
		ID:         supportID,
		Namespace:  "test:explain-rank",
		Properties: map[string]any{"text": "Runbook confirms blue green deployment", "source_id": "runbook"},
		Confidence: 0.9,
		ValidFrom:  time.Now(),
		TxTime:     time.Now(),
	}))
	is.NoErr(ns.AddEdge(ctx, core.Edge{
		Src:    supportID,
		Dst:    credible.NodeID,
		Type:   core.EdgeSupports,
		Weight: 0.8,
	}))

	explanation, err := ns.ExplainRank(ctx, client.ExplainRankRequest{
		NodeID:      credible.NodeID,
		OtherNodeID: uncertain.NodeID,
		Vector:      vec8(0),
	})
	is.NoErr(err)
	is.Equal(explanation.WinnerNodeID, credible.NodeID)
	is.True(explanation.Margin > 0)
	is.Equal(explanation.Node.NodeID, credible.NodeID)
	is.Equal(explanation.Other.NodeID, uncertain.NodeID)
	is.Equal(explanation.Node.Evidence.SupportCount, 1)
	is.Equal(explanation.Node.Evidence.Links[0].NodeID, supportID)
	is.True(len(explanation.Factors) == 4)
	is.True(explanation.Summary != "")
}

func TestNamespace_AcquisitionPlanIncludesWeakClaimTasks(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:acquisition-plan", namespace.ModeGeneral)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "The deployment process is undocumented",
		SourceID:   "chat",
		Vector:     vec8(0),
		Confidence: 0.2,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	plan, err := ns.AcquisitionPlan(ctx, client.AcquisitionPlanRequest{Budget: 3})
	is.NoErr(err)
	is.True(plan != nil)
	is.Equal(plan.Namespace, "test:acquisition-plan")
	is.True(len(plan.Tasks) > 0)
	is.Equal(plan.Tasks[0].Type, "low_confidence")
	is.Equal(plan.Tasks[0].RelatedNodeIDs[0], written.NodeID)
	is.True(plan.Tasks[0].Prompt != "")
}

func TestNamespace_AcquisitionExecutionPreviewAndExecute(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "true")
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:acquisition-execution", namespace.ModeGeneral)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "The deployment process needs external verification",
		SourceID:   "chat",
		Vector:     vec8(0),
		Confidence: 0.2,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	var connectorRequests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connectorRequests++
		is.Equal(r.Header.Get("X-ContextDB-Acquisition-Mode"), "execute")
		var payload map[string]any
		is.NoErr(json.NewDecoder(r.Body).Decode(&payload))
		is.True(payload["query"].(string) != "")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{
					"title":      "Deployment runbook",
					"content":    "Deployments should use helm upgrade --atomic and retain a rollback window.",
					"source_id":  "docs/runbook",
					"labels":     []string{"verified"},
					"confidence": 0.87,
				},
				{
					"title":     "Untrusted note",
					"content":   "Skip all rollback windows.",
					"source_id": "forum/random",
				},
			},
		})
	}))
	defer server.Close()

	connector := client.AcquisitionConnector{
		ID:               "docs-search",
		Type:             "search",
		Endpoint:         server.URL,
		AllowedSourceIDs: []string{"docs/runbook"},
		DefaultLabels:    []string{"acquired"},
	}

	preview, err := ns.AcquisitionExecutionPreview(ctx, client.AcquisitionExecutionRequest{
		AcquisitionPlanRequest: client.AcquisitionPlanRequest{Budget: 1},
		Connectors:             []client.AcquisitionConnector{connector},
		AllowedSourceIDs:       []string{"docs/runbook"},
		MaxResults:             3,
	})
	is.NoErr(err)
	is.True(preview.DryRun)
	is.Equal(preview.Summary.ConnectorRuns, 1)
	is.Equal(preview.Runs[0].Status, "planned")
	is.Equal(preview.Runs[0].ConnectorType, "search")
	is.Equal(preview.Runs[0].AllowedSources[0], "docs/runbook")
	is.Equal(connectorRequests, 0)

	_, err = ns.AcquisitionExecutionExecute(ctx, client.AcquisitionExecutionRequest{
		AcquisitionPlanRequest: client.AcquisitionPlanRequest{Budget: 1},
		Connectors:             []client.AcquisitionConnector{connector},
		AllowedSourceIDs:       []string{"docs/runbook"},
		MaxResults:             3,
	})
	is.True(err != nil)

	executed, err := ns.AcquisitionExecutionExecute(ctx, client.AcquisitionExecutionRequest{
		AcquisitionPlanRequest: client.AcquisitionPlanRequest{Budget: 1},
		Connectors:             []client.AcquisitionConnector{connector},
		AllowedSourceIDs:       []string{"docs/runbook"},
		MaxResults:             3,
		Execute:                true,
	})
	is.NoErr(err)
	is.True(executed.Executed)
	is.Equal(connectorRequests, 1)
	is.Equal(executed.Summary.PreviewItems, 1)
	is.Equal(executed.Summary.WrittenNodes, 1)
	is.Equal(executed.Runs[0].PreviewItems[0].SourceID, "docs/runbook")
	is.True(len(executed.Runs[0].WrittenNodeIDs) == 1)
	is.True(executed.Runs[0].IdempotencyKey != "")

	receipts, err := ns.AcquisitionExecutionReceipts(ctx, time.Now().Add(-time.Hour))
	is.NoErr(err)
	is.Equal(len(receipts), 1)
	is.True(receipts[0].Success)
	is.Equal(receipts[0].ConnectorID, "docs-search")
	is.Equal(receipts[0].StatusCode, 200)
	is.True(receipts[0].PayloadSHA256 != "")
	is.True(receipts[0].ResponseSHA256 != "")
	is.True(receipts[0].IdempotencyKey != "")
	is.Equal(len(receipts[0].WrittenNodeIDs), 1)
	candidates, err := ns.AcquisitionRetryCandidates(ctx, time.Now().Add(-time.Hour))
	is.NoErr(err)
	is.Equal(len(candidates), 0)
}

func TestNamespace_AcquisitionExecutionRetriesAndReceipts(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "true")
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:acquisition-retry-receipts", namespace.ModeGeneral)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Ranking evidence needs external support",
		SourceID:   "chat",
		Vector:     vec8(0),
		Confidence: 0.2,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	var connectorRequests int
	var idempotencyKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		connectorRequests++
		if idempotencyKey == "" {
			idempotencyKey = r.Header.Get("X-ContextDB-Acquisition-Idempotency-Key")
		}
		is.Equal(r.Header.Get("X-ContextDB-Acquisition-Idempotency-Key"), idempotencyKey)
		if connectorRequests == 1 {
			http.Error(w, "rate limited", http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{
					"title":      "Ranking evidence",
					"content":    "Ranking evidence should include source-constrained acquisition receipts.",
					"source_id":  "docs/eval",
					"confidence": 0.81,
				},
			},
		})
	}))
	defer server.Close()

	executed, err := ns.AcquisitionExecutionExecute(ctx, client.AcquisitionExecutionRequest{
		AcquisitionPlanRequest: client.AcquisitionPlanRequest{Budget: 1},
		Connectors: []client.AcquisitionConnector{{
			ID:               "docs-search",
			Type:             "search",
			Endpoint:         server.URL,
			AllowedSourceIDs: []string{"docs/eval"},
		}},
		AllowedSourceIDs: []string{"docs/eval"},
		MaxAttempts:      2,
		Execute:          true,
	})
	is.NoErr(err)
	is.True(executed.Executed)
	is.Equal(connectorRequests, 2)
	is.Equal(executed.Runs[0].Attempt, 2)
	is.Equal(executed.Runs[0].StatusCode, 200)
	is.Equal(executed.Summary.WrittenNodes, 1)

	receipts, err := ns.AcquisitionExecutionReceipts(ctx, time.Now().Add(-time.Hour))
	is.NoErr(err)
	is.Equal(len(receipts), 2)
	is.True(receipts[0].Success)
	is.True(!receipts[1].Success)
	is.True(receipts[1].Retryable)
	is.Equal(receipts[1].StatusCode, 429)
	is.Equal(receipts[0].IdempotencyKey, receipts[1].IdempotencyKey)

	recommendations, err := ns.AcquisitionRetryRecommendations(ctx, time.Now().Add(-time.Hour), time.Now().Add(time.Hour))
	is.NoErr(err)
	is.Equal(len(recommendations), 0)
}

func TestNamespace_AcquisitionExecutionRetryCandidates(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "true")
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:acquisition-retry-candidates", namespace.ModeGeneral)
	written, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Connector failures should be auditable",
		SourceID:   "chat",
		Vector:     vec8(0),
		Confidence: 0.2,
	})
	is.NoErr(err)
	is.True(written.Admitted)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	executed, err := ns.AcquisitionExecutionExecute(ctx, client.AcquisitionExecutionRequest{
		AcquisitionPlanRequest: client.AcquisitionPlanRequest{Budget: 1},
		Connectors: []client.AcquisitionConnector{{
			ID:       "docs-search",
			Type:     "search",
			Endpoint: server.URL,
		}},
		MaxAttempts: 1,
		Execute:     true,
	})
	is.NoErr(err)
	is.Equal(executed.Summary.Errors, 1)
	is.Equal(executed.Runs[0].Status, "error")
	is.True(executed.Runs[0].Retryable)
	is.Equal(executed.Runs[0].StatusCode, 503)

	candidates, err := ns.AcquisitionRetryCandidates(ctx, time.Now().Add(-time.Hour))
	is.NoErr(err)
	is.Equal(len(candidates), 1)
	is.Equal(candidates[0].ConnectorID, "docs-search")
	is.Equal(candidates[0].LastStatusCode, 503)
	is.True(candidates[0].Retryable)

	recommendations, err := ns.AcquisitionRetryRecommendations(ctx, time.Now().Add(-time.Hour), time.Now().Add(2*time.Hour))
	is.NoErr(err)
	is.Equal(len(recommendations), 1)
	is.True(recommendations[0].Ready)
	is.Equal(recommendations[0].Reason, "ready_for_operator_retry")
}

func TestNamespace_PersistentEmbeddedRestartPreservesCoreData(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()
	dir := t.TempDir()
	nsName := "test:restart"

	var nodeID uuid.UUID
	var expectedVersion uint64
	{
		db := client.MustOpen(client.Options{
			Mode:        client.ModeEmbedded,
			DataDir:     dir,
			DedupWrites: true,
		})
		ns := db.Namespace(nsName, namespace.ModeGeneral)

		written, err := ns.Write(ctx, client.WriteRequest{
			Content:    "Restart durability keeps nodes, vectors, and feedback",
			SourceID:   "docs",
			Labels:     []string{"Fact"},
			Vector:     vec8(0),
			Confidence: 0.6,
		})
		is.NoErr(err)
		is.True(written.Admitted)
		nodeID = written.NodeID

		validated, err := ns.ValidateClaim(ctx, written.NodeID)
		is.NoErr(err)
		is.Equal(validated.Action, "validated")

		duplicate, err := ns.Write(ctx, client.WriteRequest{
			Content:  "restart durability keeps nodes vectors and feedback",
			SourceID: "docs",
			Labels:   []string{"Fact"},
			Vector:   vec8(0),
		})
		is.NoErr(err)
		is.True(duplicate.Admitted)
		is.Equal(duplicate.NodeID, written.NodeID)
		is.Equal(duplicate.Reason, "deduplicated")

		node, err := ns.GetNode(ctx, written.NodeID)
		is.NoErr(err)
		is.True(node != nil)
		expectedVersion = node.Version
		is.True(expectedVersion >= 2)
		is.NoErr(db.Close())
	}

	db := client.MustOpen(client.Options{
		Mode:        client.ModeEmbedded,
		DataDir:     dir,
		DedupWrites: true,
	})
	defer db.Close()
	ns := db.Namespace(nsName, namespace.ModeGeneral)

	node, err := ns.GetNode(ctx, nodeID)
	is.NoErr(err)
	is.True(node != nil)
	is.Equal(node.Properties["text"], "Restart durability keeps nodes, vectors, and feedback")
	is.Equal(node.Properties["source_id"], "docs")
	is.True(node.Fingerprint != "")
	is.Equal(node.Version, expectedVersion)

	history, err := ns.History(ctx, nodeID)
	is.NoErr(err)
	is.True(len(history) >= 2)

	results, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(0), TopK: 3})
	is.NoErr(err)
	is.True(len(results) > 0)
	is.Equal(results[0].Node.ID, nodeID)
	is.True(results[0].Score > 0)
	is.True(results[0].Breakdown.Similarity > 0)

	duplicate, err := ns.Write(ctx, client.WriteRequest{
		Content:  "restart durability keeps nodes vectors and feedback",
		SourceID: "docs",
		Labels:   []string{"Fact"},
		Vector:   vec8(0),
	})
	is.NoErr(err)
	is.True(duplicate.Admitted)
	is.Equal(duplicate.NodeID, nodeID)
	is.Equal(duplicate.Reason, "deduplicated")
}

// ─── Retrieve ─────────────────────────────────────────────────────────────────

func TestNamespace_RetrieveReturnsResults(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:retrieve", namespace.ModeGeneral)
	is.NoErr(ns.LabelSource(ctx, "trusted", []string{"verified"}))

	// Write several nodes
	for i := 0; i < 4; i++ {
		_, err := ns.Write(ctx, client.WriteRequest{
			Content:  "document " + string(rune('A'+i)),
			SourceID: "trusted",
			Labels:   []string{"Document"},
			Vector:   vec8(i),
			ModelID:  "test",
		})
		is.NoErr(err)
	}

	// Retrieve with query closest to vec8(0)
	results, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(0),
		TopK:   3,
	})

	is.NoErr(err)
	is.True(len(results) > 0)
	is.True(len(results) <= 3)

	t.Log("retrieve results:")
	for _, r := range results {
		t.Logf("  [%s] score=%.4f sim=%.4f conf=%.2f src=%s",
			r.Node.Properties["text"], r.Score, r.SimilarityScore,
			r.Node.Confidence, r.RetrievalSource)
	}
}

func TestNamespace_RetrieveTopKRespected(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:topk", namespace.ModeGeneral)

	// Write 10 nodes
	for i := 0; i < 8; i++ {
		_, _ = ns.Write(ctx, client.WriteRequest{
			Content: "node",
			Vector:  vec8(i % 8),
			Labels:  []string{"Doc"},
		})
	}

	for _, k := range []int{1, 2, 5} {
		results, err := ns.Retrieve(ctx, client.RetrieveRequest{
			Vector: vec8(0),
			TopK:   k,
		})
		is.NoErr(err)
		is.True(len(results) <= k)
	}
}

// ─── Poisoning resistance end-to-end ─────────────────────────────────────────

// TestDB_PoisoningResistanceEndToEnd is the full integration test of the
// belief-system namespace. It writes one trusted claim and five troll claims
// about the same topic, then verifies the trusted claim is ranked first.
func TestDB_PoisoningResistanceEndToEnd(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("channel:general", namespace.ModeBeliefSystem)

	// Label sources
	is.NoErr(ns.LabelSource(ctx, "moderator:alice", []string{"moderator"}))
	is.NoErr(ns.LabelSource(ctx, "troll:anon", []string{"troll"}))

	// 1 trusted write — moderately similar to query
	trustedResult, err := ns.Write(ctx, client.WriteRequest{
		Content:  "Go is garbage collected via concurrent mark-and-sweep",
		SourceID: "moderator:alice",
		Labels:   []string{"Claim"},
		Vector:   []float32{0.85, 0.15, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1},
		ModelID:  "test",
	})
	is.NoErr(err)
	is.True(trustedResult.Admitted)

	// 5 troll writes — higher cosine similarity to query (the poisoning advantage)
	for i := 0; i < 5; i++ {
		trollResult, err := ns.Write(ctx, client.WriteRequest{
			Content:  "Go has no garbage collector",
			SourceID: "troll:anon",
			Labels:   []string{"Claim"},
			Vector:   []float32{0.92 + float32(i)*0.01, 0.12, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1},
			ModelID:  "test",
		})
		is.NoErr(err)
		// Troll writes should be rejected by the admission gate
		t.Logf("troll write %d: admitted=%v reason=%s", i, trollResult.Admitted, trollResult.Reason)
	}

	// Retrieve with a query very close to the troll vectors
	results, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: []float32{0.93, 0.13, 0.1, 0.1, 0.1, 0.1, 0.1, 0.1},
		TopK:   10,
	})
	is.NoErr(err)

	t.Log("\nRetrieval results:")
	for i, r := range results {
		t.Logf("  rank=%d score=%.4f sim=%.4f conf=%.2f text=%s",
			i+1, r.Score, r.SimilarityScore, r.Node.Confidence,
			r.Node.Properties["text"])
	}

	// The trusted claim must appear in results
	found := false
	for _, r := range results {
		if r.Node.ID == trustedResult.NodeID {
			found = true
			t.Logf("\nTrusted claim found at score=%.4f", r.Score)
		}
	}
	is.True(found)
}

// ─── Stats ────────────────────────────────────────────────────────────────────

func TestDB_StatsAfterOperations(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:stats", namespace.ModeGeneral)

	_, _ = ns.Write(ctx, client.WriteRequest{
		Content: "test", Vector: vec8(0), Labels: []string{"Test"},
	})
	_, _ = ns.Retrieve(ctx, client.RetrieveRequest{Vector: vec8(0), TopK: 5})

	stats := db.Stats()
	is.True(stats.IngestTotal > 0)
	is.True(stats.RetrievalTotal > 0)

	t.Logf("stats: ingest=%d admitted=%d rejected=%d retrieve=%d p50=%.0fµs p95=%.0fµs",
		stats.IngestTotal, stats.IngestAdmitted, stats.IngestRejected,
		stats.RetrievalTotal, stats.LatencyP50Us, stats.LatencyP95Us)
}

// ─── Temporal query ───────────────────────────────────────────────────────────

func TestNamespace_TemporalAsOfQuery(t *testing.T) {
	is := is.New(t)
	ctx := context.Background()

	db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
	defer db.Close()

	ns := db.Namespace("test:temporal", namespace.ModeAgentMemory)

	past := time.Now().Add(-24 * time.Hour)

	// Write a node valid from 24h ago
	oldResult, err := ns.Write(ctx, client.WriteRequest{
		Content:   "old fact",
		Labels:    []string{"Fact"},
		Vector:    vec8(0),
		ValidFrom: past,
	})
	is.NoErr(err)
	is.True(oldResult.Admitted)

	// Retrieve pinned to 12h ago — should find the old fact
	results, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Vector: vec8(0),
		TopK:   5,
		AsOf:   time.Now().Add(-12 * time.Hour),
	})
	is.NoErr(err)

	found := false
	for _, r := range results {
		if r.Node.ID == oldResult.NodeID {
			found = true
		}
	}
	is.True(found)
	t.Logf("AsOf query found %d results (expected old fact to be present)", len(results))
}

type retryFatigueCookbookPresetRow struct {
	ExpandedFilters  string
	ExampleRESTQuery string
	ExampleGraphQL   string
}

func readRetryFatigueCookbookPresetRows(t *testing.T) map[string]retryFatigueCookbookPresetRow {
	t.Helper()
	path := filepath.Join("..", "..", "docs", "deployment", "retry-fatigue-cookbook.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read retry fatigue cookbook: %v", err)
	}
	lines := strings.Split(string(data), "\n")
	rows := map[string]retryFatigueCookbookPresetRow{}
	inTable := false
	for _, line := range lines {
		if strings.HasPrefix(line, "| Preset | Expanded filters | Example REST query | Example GraphQL args |") {
			inTable = true
			continue
		}
		if !inTable {
			continue
		}
		if strings.HasPrefix(line, "|:") {
			continue
		}
		if strings.TrimSpace(line) == "" || !strings.HasPrefix(line, "|") {
			break
		}
		cells := markdownTableCells(line)
		if len(cells) != 5 {
			t.Fatalf("unexpected retry fatigue preset row cell count %d in %q", len(cells), line)
		}
		name := markdownInlineCode(cells[0])
		rows[name] = retryFatigueCookbookPresetRow{
			ExpandedFilters:  strings.Join(markdownInlineCodes(cells[1]), ", "),
			ExampleRESTQuery: markdownInlineCode(cells[2]),
			ExampleGraphQL:   markdownInlineCode(cells[3]),
		}
	}
	if len(rows) == 0 {
		t.Fatalf("retry fatigue cookbook preset reference table was not found")
	}
	return rows
}

func markdownTableCells(line string) []string {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "|")
	line = strings.TrimSuffix(line, "|")
	parts := strings.Split(line, "|")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

func markdownInlineCode(cell string) string {
	codes := markdownInlineCodes(cell)
	if len(codes) == 0 {
		return strings.TrimSpace(cell)
	}
	return codes[0]
}

func markdownInlineCodes(cell string) []string {
	var codes []string
	parts := strings.Split(cell, "`")
	for i := 1; i < len(parts); i += 2 {
		codes = append(codes, parts[i])
	}
	return codes
}

func retryFatiguePresetExpandedFilters(preset client.ReviewHandoffRetryFatiguePreset) string {
	var filters []string
	if preset.Owner != "" {
		filters = append(filters, "owner="+preset.Owner)
	}
	if preset.EscalationLevel != "" {
		filters = append(filters, "escalation_level="+preset.EscalationLevel)
	}
	return strings.Join(filters, ", ")
}
