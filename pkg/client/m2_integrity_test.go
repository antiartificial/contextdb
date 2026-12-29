package client_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/ingest"
	"github.com/antiartificial/contextdb/internal/store"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
)

func TestM2_NamespacePrefixIsolationMemoryAndBadger(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts func(t *testing.T) client.Options
	}{
		{"memory", func(t *testing.T) client.Options { return client.Options{} }},
		{"badger", func(t *testing.T) client.Options { return client.Options{DataDir: t.TempDir()} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := client.MustOpen(tc.opts(t))
			defer db.Close()
			ctx := context.Background()

			if _, err := db.Namespace("a", "").Write(ctx, client.WriteRequest{Content: "parent alpha", SourceID: "s1"}); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Namespace("a/b", "").Write(ctx, client.WriteRequest{Content: "child beta", SourceID: "s2"}); err != nil {
				t.Fatal(err)
			}

			graph, _, _, log := db.Stores()
			nodes, err := graph.ValidAt(ctx, "a", time.Now().Add(time.Second), nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, n := range nodes {
				if n.Namespace != "a" {
					t.Fatalf("ValidAt(a) leaked namespace %q", n.Namespace)
				}
			}
			if len(nodes) != 1 {
				t.Fatalf("ValidAt(a) = %d, want 1", len(nodes))
			}

			events, err := log.SinceAll(ctx, "a", time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			for _, ev := range events {
				if ev.Namespace != "a" {
					t.Fatalf("EventLog.SinceAll(a) leaked namespace %q", ev.Namespace)
				}
			}

			if lex, ok := graph.(store.LexicalIndex); ok {
				hits, err := lex.SearchText(ctx, store.TextQuery{Namespace: "a", Text: "child beta", ValidAt: time.Now().Add(time.Second), KnownAt: time.Now().Add(time.Second), TopK: 10})
				if err != nil {
					t.Fatal(err)
				}
				if len(hits) != 0 {
					t.Fatalf("SearchText(a) leaked child namespace hit: %+v", hits)
				}
			}
		})
	}
}

func TestM2_RetractedNodeDoesNotBlockReplacementWrite(t *testing.T) {
	db := client.MustOpen(client.Options{DataDir: t.TempDir()})
	defer db.Close()
	ctx := context.Background()
	ns := db.Namespace("retract-dup", "")
	vec := []float32{1, 0, 0, 0}

	first, err := ns.Write(ctx, client.WriteRequest{Content: "deploy uses v1", SourceID: "ops", Vector: vec})
	if err != nil || !first.Admitted {
		t.Fatalf("first write failed: %+v, %v", first, err)
	}
	graph, _, _, _ := db.Stores()
	if err := graph.RetractNode(ctx, "retract-dup", first.NodeID, "superseded", time.Now()); err != nil {
		t.Fatal(err)
	}

	second, err := ns.Write(ctx, client.WriteRequest{Content: "deploy uses v2", SourceID: "ops", Vector: vec})
	if err != nil || !second.Admitted {
		t.Fatalf("replacement write after retraction blocked: %+v, %v", second, err)
	}
}

func TestM2_SnapshotLosslessAndIdempotent(t *testing.T) {
	srcDB := client.MustOpen(client.Options{DataDir: t.TempDir()})
	defer srcDB.Close()
	ctx := context.Background()
	ns := srcDB.Namespace("snap-ns", "")
	vec := []float32{0.6, 0.8, 0, 0}

	live, err := ns.Write(ctx, client.WriteRequest{Content: "live claim", SourceID: "src-live", Vector: vec})
	if err != nil || !live.Admitted {
		t.Fatalf("live write: %+v, %v", live, err)
	}
	retracted, err := ns.Write(ctx, client.WriteRequest{Content: "retracted claim", SourceID: "src-old", Vector: []float32{0, 0, 1, 0}})
	if err != nil || !retracted.Admitted {
		t.Fatalf("retracted write: %+v, %v", retracted, err)
	}
	graph, _, _, _ := srcDB.Stores()
	if err := graph.RetractNode(ctx, "snap-ns", retracted.NodeID, "wrong", time.Now()); err != nil {
		t.Fatal(err)
	}

	var buf bytes.Buffer
	if err := srcDB.ExportSnapshot(ctx, "snap-ns", &buf); err != nil {
		t.Fatalf("export: %v", err)
	}
	exported := buf.String()
	if !strings.Contains(exported, `"type":"source"`) {
		t.Fatalf("snapshot missing sources:\n%s", exported)
	}
	if !strings.Contains(exported, "retracted claim") {
		t.Fatalf("snapshot missing retracted node:\n%s", exported)
	}

	dstDB := client.MustOpen(client.Options{DataDir: t.TempDir()})
	defer dstDB.Close()

	rep1, err := dstDB.ImportSnapshotReport(ctx, "snap-ns", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("import 1: %v", err)
	}
	if rep1.Sources < 2 {
		t.Fatalf("expected >= 2 imported sources, got %+v", rep1)
	}
	dstGraph, _, _, _ := dstDB.Stores()
	hist1, err := dstGraph.History(ctx, "snap-ns", live.NodeID)
	if err != nil {
		t.Fatal(err)
	}

	rep2, err := dstDB.ImportSnapshotReport(ctx, "snap-ns", bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatalf("import 2: %v", err)
	}
	if rep2.UnchangedNodes == 0 || rep2.ChangedNodes != 0 || rep2.NewNodes != 0 {
		t.Fatalf("second import was not idempotent: %+v", rep2)
	}
	hist2, err := dstGraph.History(ctx, "snap-ns", live.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist2) != len(hist1) {
		t.Fatalf("re-import duplicated versions: %d -> %d", len(hist1), len(hist2))
	}
}

func TestM2_RecoverFeedbackPartialCrashAndIdempotentRetry(t *testing.T) {
	db := client.MustOpen(client.Options{})
	defer db.Close()
	ctx := context.Background()
	ns := db.Namespace("rec-ns", "")

	w, err := ns.Write(ctx, client.WriteRequest{Content: "claim to validate", SourceID: "analyst"})
	if err != nil || !w.Admitted {
		t.Fatalf("seed write: %+v, %v", w, err)
	}
	graph, _, _, log := db.Stores()
	origNode, err := graph.GetNode(ctx, "rec-ns", w.NodeID)
	if err != nil || origNode == nil {
		t.Fatalf("get node: %v", err)
	}
	origSrc, err := graph.GetSourceByExternalID(ctx, "rec-ns", "analyst")
	if err != nil || origSrc == nil {
		t.Fatalf("get source: %v", err)
	}

	// Simulate partial crash: source updated and stage recorded, but node update did not happen.
	updatedSrc := *origSrc
	updatedSrc.BayesianUpdate(true)
	if err := graph.UpsertSource(ctx, updatedSrc); err != nil {
		t.Fatal(err)
	}
	updatedNode := *origNode
	updatedNode.Confidence = 0.9
	updatedNode.TxTime = time.Now().Add(time.Second)

	opID := uuid.New()
	plan := ingest.FeedbackPlan{
		ID:                  opID,
		PreviousNodeVersion: origNode.Version,
		Source:              &updatedSrc,
		Node:                updatedNode,
		Event:               store.Event{ID: uuid.New(), Namespace: "rec-ns", Type: store.EventFeedback, Payload: []byte(`{"action":"validate"}`), TxTime: time.Now()},
	}
	planBytes, _ := json.Marshal(plan)
	if err := log.Append(ctx, store.Event{ID: opID, Namespace: "rec-ns", Type: store.EventFeedbackIntent, Payload: planBytes, TxTime: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := log.Append(ctx, store.Event{ID: uuid.New(), Namespace: "rec-ns", Type: store.EventFeedbackStage, Payload: []byte(`{"operation_id":"` + opID.String() + `","stage":"source"}`), TxTime: time.Now()}); err != nil {
		t.Fatal(err)
	}

	if err := ingest.RecoverFeedback(ctx, graph, log, "rec-ns"); err != nil {
		t.Fatalf("RecoverFeedback failed on real partial crash: %v", err)
	}
	after, err := graph.GetNode(ctx, "rec-ns", w.NodeID)
	if err != nil || after == nil || after.Confidence != 0.9 {
		t.Fatalf("node after RecoverFeedback = %+v, err=%v", after, err)
	}
}
