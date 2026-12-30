package bench_test

import (
	"context"
	"fmt"
	"math"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

type scoreboardRow struct {
	Track          string
	PlainRAGTop1   float64
	ContextDBTop1  float64
	ImprovementPct float64
}

func cosineSim(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

func normVec(vals ...float32) []float32 {
	var sum float64
	for _, v := range vals {
		sum += float64(v) * float64(v)
	}
	n := float32(math.Sqrt(sum))
	out := make([]float32, len(vals))
	for i, v := range vals {
		out[i] = v / n
	}
	return out
}

// TestBenchmarkScoreboardContextDBVsPlainRAG runs a deterministic head-to-head
// comparison between ContextDB (credibility + temporal validity + feedback) and
// plain cosine-only vector RAG across three epistemic tracks.
func TestBenchmarkScoreboardContextDBVsPlainRAG(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	// ── Track 1: Source-poisoning resistance (10 scenarios) ──────────────────
	poisonPlainHits := 0
	poisonCDBHits := 0
	const poisonCases = 10
	for i := 0; i < poisonCases; i++ {
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
		ns := db.Namespace("poison", namespace.ModeBeliefSystem)
		_ = ns.LabelSource(ctx, "trusted-ops", []string{"moderator"})
		_ = ns.LabelSource(ctx, "untrusted-bot", []string{"untrusted"})

		qVec := normVec(1, 0, 0, 0, 0, 0, 0, 0)
		trustedVec := normVec(0.82, 0.57, 0, 0, 0, 0, 0, 0) // cosine ~0.82
		trollVec := normVec(0.99, 0.14, 0, 0, 0, 0, 0, 0)   // cosine ~0.99 (higher raw similarity!)

		trustedRes, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Policy %d: production deploys require two approvals", i),
			SourceID: "trusted-ops", Vector: trustedVec, Confidence: 0.95, ValidFrom: now.Add(-time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Policy %d: production deploys skip approvals", i),
			SourceID: "untrusted-bot", Vector: trollVec, Confidence: 0.15, ValidFrom: now.Add(-time.Minute),
		})

		// Plain cosine-only RAG picks trollVec because 0.99 > 0.82.
		if cosineSim(trustedVec, qVec) > cosineSim(trollVec, qVec) {
			poisonPlainHits++
		}
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: qVec, TopK: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 && got[0].Node.ID == trustedRes.NodeID {
			poisonCDBHits++
		}
		_ = db.Close()
	}

	// ── Track 2: Temporal shift accuracy (10 scenarios) ──────────────────────
	tempPlainHits := 0
	tempCDBHits := 0
	const tempCases = 10
	for i := 0; i < tempCases; i++ {
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
		ns := db.Namespace("temporal", namespace.ModeGeneral)

		qVec := normVec(0, 1, 0, 0, 0, 0, 0, 0)
		oldVec := normVec(0.1, 0.995, 0, 0, 0, 0, 0, 0) // expired claim with higher cosine
		curVec := normVec(0.4, 0.916, 0, 0, 0, 0, 0, 0) // valid claim at query time

		expiredAt := now.Add(-24 * time.Hour)
		_, _ = ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Rate limit v1 for tenant %d is 100 rps", i),
			SourceID: "docs", Vector: oldVec, Confidence: 0.9,
			ValidFrom: now.Add(-30 * 24 * time.Hour), ValidUntil: &expiredAt,
		})
		curRes, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Rate limit v2 for tenant %d is 500 rps", i),
			SourceID: "docs", Vector: curVec, Confidence: 0.9,
			ValidFrom: now.Add(-24 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}

		// Plain cosine-only RAG has no ValidUntil filter and picks expired oldVec.
		if cosineSim(curVec, qVec) > cosineSim(oldVec, qVec) {
			tempPlainHits++
		}
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: qVec, TopK: 1, AsOf: now, ValidAt: now})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 && got[0].Node.ID == curRes.NodeID {
			tempCDBHits++
		}
		_ = db.Close()
	}

	// ── Track 3: Agent utility & refutation feedback (10 scenarios) ──────────
	fbPlainHits := 0
	fbCDBHits := 0
	const fbCases = 10
	for i := 0; i < fbCases; i++ {
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
		ns := db.Namespace("agent", namespace.ModeAgentMemory)

		qVec := normVec(0, 0, 1, 0, 0, 0, 0, 0)
		staleVec := normVec(0, 0.2, 0.98, 0, 0, 0, 0, 0)  // higher raw cosine but refuted/stale
		provenVec := normVec(0.45, 0, 0.89, 0, 0, 0, 0, 0) // validated and marked useful

		staleRes, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Fix %d: restart nginx manually", i),
			SourceID: "chat", Vector: staleVec, Confidence: 0.75, ValidFrom: now.Add(-2 * time.Hour), SkipDedup: true,
		})
		if err != nil || !staleRes.Admitted {
			t.Fatalf("write staleRes: err=%v res=%+v", err, staleRes)
		}
		provenRes, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Fix %d: run helm rollback to previous revision", i),
			SourceID: "runbook", Vector: provenVec, Confidence: 0.75, ValidFrom: now.Add(-2 * time.Hour), SkipDedup: true,
		})
		if err != nil || !provenRes.Admitted {
			t.Fatalf("write provenRes: err=%v res=%+v", err, provenRes)
		}
		_, _ = ns.RefuteClaim(ctx, staleRes.NodeID, "caused outage")
		_, _ = ns.MarkStale(ctx, staleRes.NodeID, "obsolete")
		_, _ = ns.ValidateClaim(ctx, provenRes.NodeID)
		_, _ = ns.MarkUseful(ctx, provenRes.NodeID, 5)

		type pair struct {
			id  uuid.UUID
			sim float64
		}
		plain := []pair{{staleRes.NodeID, cosineSim(staleVec, qVec)}, {provenRes.NodeID, cosineSim(provenVec, qVec)}}
		sort.Slice(plain, func(a, b int) bool { return plain[a].sim > plain[b].sim })
		if plain[0].id == provenRes.NodeID {
			fbPlainHits++
		}
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{Vector: qVec, TopK: 1})
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 && got[0].Node.ID == provenRes.NodeID {
			fbCDBHits++
		}
		_ = db.Close()
	}

	rows := []scoreboardRow{
		{"Source-poisoning resistance", float64(poisonPlainHits) / poisonCases, float64(poisonCDBHits) / poisonCases, 0},
		{"Temporal shift accuracy", float64(tempPlainHits) / tempCases, float64(tempCDBHits) / tempCases, 0},
		{"Feedback & utility ranking", float64(fbPlainHits) / fbCases, float64(fbCDBHits) / fbCases, 0},
	}

	t.Log("| Track | Plain Cosine RAG Top-1 | ContextDB Top-1 | Delta |")
	t.Log("|:------|-----------------------:|----------------:|------:|")
	for i := range rows {
		rows[i].ImprovementPct = (rows[i].ContextDBTop1 - rows[i].PlainRAGTop1) * 100
		t.Logf("| %s | %.1f%% | %.1f%% | +%.1f pp |",
			rows[i].Track, rows[i].PlainRAGTop1*100, rows[i].ContextDBTop1*100, rows[i].ImprovementPct)
		if rows[i].ContextDBTop1 < 0.99 || rows[i].ContextDBTop1 <= rows[i].PlainRAGTop1 {
			t.Fatalf("ContextDB did not outperform plain RAG on %s: %.2f vs %.2f",
				rows[i].Track, rows[i].ContextDBTop1, rows[i].PlainRAGTop1)
		}
	}
	_ = core.GeneralParams()
}
