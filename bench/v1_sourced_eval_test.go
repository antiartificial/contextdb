package bench_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
	"github.com/google/uuid"
)

// TestV1SourcedEvalSuite verifies core v1.0.0 retrieval quality invariants:
// sourced identifiers, corrected claims, conflicting sources, late-arriving
// evidence, abstention on unrelated queries, and token-budget packing.
func TestV1SourcedEvalSuite(t *testing.T) {
	t.Run("badger", func(t *testing.T) {
		db := client.MustOpen(client.Options{
			Mode:    client.ModeEmbedded,
			DataDir: t.TempDir(),
		})
		defer db.Close()
		runV1SourcedEval(t, db, "eval-badger-"+uuid.NewString()[:8])
	})

	if dsn := os.Getenv("CONTEXTDB_TEST_POSTGRES_DSN"); dsn != "" {
		t.Run("postgres", func(t *testing.T) {
			db := client.MustOpen(client.Options{
				Mode: client.ModeStandard,
				DSN:  dsn,
			})
			defer db.Close()
			runV1SourcedEval(t, db, "eval-pg-"+uuid.NewString()[:8])
		})
	}
}

func runV1SourcedEval(t *testing.T, db *client.DB, nsName string) {
	t.Helper()
	ctx := context.Background()
	ns := db.Namespace(nsName, namespace.ModeGeneral)

	// 1. Sourced identifiers retrieved at rank 1.
	w1, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Invoice INV-4092 from Acme Corp totals $14,250 and is due May 15.",
		SourceID:   "erp:billing",
		Labels:     []string{"Invoice"},
		Vector:     []float32{0.95, 0.1, 0.0, 0.0},
		Confidence: 0.9,
		SkipDedup:  true,
	})
	if err != nil || !w1.Admitted {
		t.Fatalf("write INV-4092 failed: %+v %v", w1, err)
	}
	wOther, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Invoice INV-9911 from Beta LLC totals $900 and is paid.",
		SourceID:   "erp:billing",
		Labels:     []string{"Invoice"},
		Vector:     []float32{0.94, 0.12, 0.0, 0.0},
		Confidence: 0.9,
		SkipDedup:  true,
	})
	if err != nil || !wOther.Admitted {
		t.Fatalf("write INV-9911 failed: %+v %v", wOther, err)
	}

	gotID, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:   "status of INV-4092",
		Vector: []float32{0.94, 0.11, 0.0, 0.0},
		TopK:   5,
	})
	if err != nil || len(gotID) == 0 || gotID[0].Node.ID != w1.NodeID {
		t.Fatalf("expected INV-4092 at rank 1, got %+v err=%v", gotID, err)
	}

	// 2. Corrected/retracted claims: old claim hidden now, visible historically.
	past := time.Now().Add(-2 * time.Hour)
	oldClaim, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Service alpha-gateway uses TLS 1.1 on port 8443.",
		SourceID:   "ops:runbook-v1",
		Labels:     []string{"Security"},
		Vector:     []float32{0.0, 0.95, 0.1, 0.0},
		Confidence: 0.85,
		ValidFrom:  past,
		SkipDedup:  true,
	})
	if err != nil || !oldClaim.Admitted {
		t.Fatalf("write old claim: %+v %v", oldClaim, err)
	}
	graph, _, _, _ := db.Stores()
	retractAt := time.Now().Add(-30 * time.Minute)
	if err := graph.RetractNode(ctx, nsName, oldClaim.NodeID, "upgraded to TLS 1.3", retractAt); err != nil {
		t.Fatalf("retract old claim: %v", err)
	}
	newClaim, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Service alpha-gateway enforces TLS 1.3 on port 8443.",
		SourceID:   "ops:runbook-v2",
		Labels:     []string{"Security"},
		Vector:     []float32{0.0, 0.96, 0.08, 0.0},
		Confidence: 0.92,
		ValidFrom:  retractAt,
		SkipDedup:  true,
	})
	if err != nil || !newClaim.Admitted {
		t.Fatalf("write new claim: %+v %v", newClaim, err)
	}

	nowRes, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:   "alpha-gateway TLS version",
		Vector: []float32{0.0, 0.95, 0.09, 0.0},
		TopK:   5,
	})
	if err != nil || len(nowRes) == 0 {
		t.Fatalf("retrieve current TLS claim: %+v %v", nowRes, err)
	}
	if nowRes[0].Node.ID != newClaim.NodeID {
		t.Fatalf("expected updated claim %s at rank 1, got %s", newClaim.NodeID, nowRes[0].Node.ID)
	}
	for _, r := range nowRes {
		if r.Node.ID == oldClaim.NodeID {
			t.Fatalf("retracted claim %s leaked into current results", oldClaim.NodeID)
		}
	}

	histRes, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:    "alpha-gateway TLS version",
		Vector:  []float32{0.0, 0.95, 0.09, 0.0},
		ValidAt: past.Add(10 * time.Minute),
		TopK:    5,
	})
	if err != nil || len(histRes) == 0 || histRes[0].Node.ID != oldClaim.NodeID {
		t.Fatalf("expected historical claim %s at past ValidAt, got %+v err=%v", oldClaim.NodeID, histRes, err)
	}

	// 3. Conflicting sources: validated high-credibility source outranks refuted source.
	if err := ns.LabelSource(ctx, "audit:verified", []string{"trusted"}); err != nil {
		t.Fatalf("label verified source: %v", err)
	}
	if err := ns.LabelSource(ctx, "rumor:bot", []string{"unverified"}); err != nil {
		t.Fatalf("label rumor source: %v", err)
	}
	goodClaim, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Cluster quorum policy requires minimum 3 consensus voters.",
		SourceID:   "audit:verified",
		Labels:     []string{"Quorum"},
		Vector:     []float32{0.0, 0.0, 0.95, 0.1},
		Confidence: 0.9,
		SkipDedup:  true,
	})
	if err != nil || !goodClaim.Admitted {
		t.Fatalf("write good claim: %+v %v", goodClaim, err)
	}
	badClaim, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Cluster quorum policy allows 1 consensus voter safely.",
		SourceID:   "rumor:bot",
		Labels:     []string{"Quorum"},
		Vector:     []float32{0.0, 0.0, 0.95, 0.1},
		Confidence: 0.5,
		SkipDedup:  true,
	})
	if err != nil || !badClaim.Admitted {
		t.Fatalf("write bad claim: %+v %v", badClaim, err)
	}
	if _, err := ns.ValidateClaim(ctx, goodClaim.NodeID); err != nil {
		t.Fatalf("validate good claim: %v", err)
	}
	if _, err := ns.RefuteClaim(ctx, badClaim.NodeID, "violates Raft safety"); err != nil {
		t.Fatalf("refute bad claim: %v", err)
	}

	conflictRes, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:   "cluster quorum consensus voters",
		Vector: []float32{0.0, 0.0, 0.95, 0.1},
		Labels: []string{"Quorum"},
		TopK:   5,
	})
	if err != nil || len(conflictRes) < 2 {
		t.Fatalf("retrieve conflicting claims: %+v %v", conflictRes, err)
	}
	if conflictRes[0].Node.ID != goodClaim.NodeID {
		t.Fatalf("expected validated claim %s above refuted claim %s, got order %s then %s",
			goodClaim.NodeID, badClaim.NodeID, conflictRes[0].Node.ID, conflictRes[1].Node.ID)
	}

	// 4. Late-arriving evidence separated by KnownAt.
	beforeLate := time.Now()
	time.Sleep(15 * time.Millisecond)
	lateEventTime := beforeLate.Add(-4 * time.Hour)
	lateClaim, err := ns.Write(ctx, client.WriteRequest{
		Content:    "Incident INC-8801 root cause was DNS TTL misconfiguration.",
		SourceID:   "postmortem:sre",
		Labels:     []string{"Incident"},
		Vector:     []float32{0.0, 0.0, 0.1, 0.95},
		Confidence: 0.9,
		ValidFrom:  lateEventTime,
		SkipDedup:  true,
	})
	if err != nil || !lateClaim.Admitted {
		t.Fatalf("write late claim: %+v %v", lateClaim, err)
	}
	beforeKnown, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:    "INC-8801 root cause",
		Vector:  []float32{0.0, 0.0, 0.1, 0.95},
		ValidAt: lateEventTime.Add(time.Minute),
		KnownAt: beforeLate,
		TopK:    5,
	})
	if err != nil {
		t.Fatalf("retrieve before late arrival: %v", err)
	}
	for _, r := range beforeKnown {
		if r.Node.ID == lateClaim.NodeID {
			t.Fatalf("late-arriving claim %s leaked before its KnownAt timestamp", lateClaim.NodeID)
		}
	}
	afterKnown, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text:    "INC-8801 root cause",
		Vector:  []float32{0.0, 0.0, 0.1, 0.95},
		ValidAt: lateEventTime.Add(time.Minute),
		KnownAt: time.Now(),
		TopK:    5,
	})
	if err != nil || len(afterKnown) == 0 || afterKnown[0].Node.ID != lateClaim.NodeID {
		t.Fatalf("expected late-arriving claim %s after KnownAt, got %+v err=%v", lateClaim.NodeID, afterKnown, err)
	}

	// 5. Abstention on unrelated query (no lexical match and no vector).
	abstainRes, err := ns.Retrieve(ctx, client.RetrieveRequest{
		Text: "zxq9912 nonexistent quantum banana recipe",
		TopK: 5,
	})
	if err != nil {
		t.Fatalf("abstain retrieve error: %v", err)
	}
	if len(abstainRes) != 0 {
		t.Fatalf("expected abstention (0 results) on unrelated lexical query, got %d", len(abstainRes))
	}

	// 6. Token-budget packing strictly enforces MaxTokens.
	budgeted, err := ns.RetrieveBudgeted(ctx, client.RetrieveRequest{
		Vector:    []float32{0.94, 0.11, 0.0, 0.0},
		TopK:      10,
		MaxTokens: 20,
	})
	if err != nil {
		t.Fatalf("RetrieveBudgeted error: %v", err)
	}
	if budgeted.TokenBudget != 20 {
		t.Fatalf("expected token budget 20, got %d", budgeted.TokenBudget)
	}
	if budgeted.TokensUsed > 20 {
		t.Fatalf("tokens used %d exceeded budget 20", budgeted.TokensUsed)
	}
	if len(budgeted.Results) == 0 || !budgeted.Truncated || budgeted.OmittedCount == 0 {
		t.Fatalf("expected bounded truncation with omitted results, got %+v", budgeted)
	}
	if !strings.Contains(budgeted.CountingMethod, "heuristic") {
		t.Fatalf("unexpected counting method: %q", budgeted.CountingMethod)
	}
}
