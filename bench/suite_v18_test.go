package bench_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

type suiteTrackResult struct {
	Suite          string  `json:"suite"`
	Cases          int     `json:"cases"`
	PlainRAGTop1   float64 `json:"plain_rag_top1"`
	ContextDBTop1  float64 `json:"contextdb_top1"`
	ImprovementPP  float64 `json:"improvement_pp"`
	P50LatencyMs   float64 `json:"p50_latency_ms"`
	P95LatencyMs   float64 `json:"p95_latency_ms"`
}

type publicBenchmarkReport struct {
	GeneratedAt string             `json:"generated_at"`
	Tracks      []suiteTrackResult `json:"tracks"`
}

func percentileMs(durs []time.Duration, p float64) float64 {
	if len(durs) == 0 {
		return 0
	}
	cp := append([]time.Duration(nil), durs...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	idx := int(float64(len(cp)-1) * p)
	return float64(cp[idx].Microseconds()) / 1000.0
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

// TestBenchmarkSuiteLongMemEvalLoCoMoContradiction runs standardized deterministic
// evaluation suites modeled on LongMemEval (temporal supersession), LoCoMo (multi-hop
// conversational recall under token budgets), and Contradiction-Stress (high-conflict
// source poisoning and refutation recovery).
func TestBenchmarkSuiteLongMemEvalLoCoMoContradiction(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()

	// ── Suite 1: LongMemEval-style temporal knowledge updates (12 scenarios) ──
	const longMemCases = 12
	longMemPlain, longMemCDB := 0, 0
	var longMemDurs []time.Duration
	for i := 0; i < longMemCases; i++ {
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
		ns := db.Namespace("longmemeval", namespace.ModeAgentMemory)

		qVec := normVec(1, 0.1, 0, 0, 0, 0, 0, 0)
		staleVec := normVec(0.995, 0.1, 0, 0, 0, 0, 0, 0)  // old preference, higher raw cosine
		updatedVec := normVec(0.86, 0.51, 0, 0, 0, 0, 0, 0) // current preference after supersession

		supersededAt := now.Add(-6 * time.Hour)
		_, _ = ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Session %d: user lives in Austin and prefers Go 1.22", i),
			SourceID: "session-1", Vector: staleVec, Confidence: 0.9,
			ValidFrom: now.Add(-72 * time.Hour), ValidUntil: &supersededAt,
		})
		cur, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Session %d update: user relocated to Seattle and prefers Go 1.25", i),
			SourceID: "session-4", Vector: updatedVec, Confidence: 0.92,
			ValidFrom: now.Add(-6 * time.Hour),
		})
		if err != nil {
			t.Fatal(err)
		}

		if cosineSim(updatedVec, qVec) > cosineSim(staleVec, qVec) {
			longMemPlain++
		}
		start := time.Now()
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{
			Text: "user relocation Go preference", Vector: qVec, TopK: 1, AsOf: now, ValidAt: now,
		})
		longMemDurs = append(longMemDurs, time.Since(start))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 && got[0].Node.ID == cur.NodeID {
			longMemCDB++
		}
		_ = db.Close()
	}

	// ── Suite 2: LoCoMo-style multi-session conversational recall + token budget (12 scenarios) ──
	const locomoCases = 12
	locomoPlain, locomoCDB := 0, 0
	var locomoDurs []time.Duration
	for i := 0; i < locomoCases; i++ {
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
		orgNS := db.Namespace("locomo-shared", namespace.ModeGeneral)
		sessNS := db.Namespace("locomo-dialog", namespace.ModeAgentMemory)

		qVec := normVec(0, 1, 0, 0, 0, 0, 0, 0)
		noiseVec := normVec(0.05, 0.998, 0, 0, 0, 0, 0, 0)  // noisy distractor in shared layer
		targetVec := normVec(0.35, 0.936, 0, 0, 0, 0, 0, 0) // verified conversational anchor in weighted session layer

		_, _ = orgNS.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Background %d: generic team calendar notes unrelated to milestone", i),
			SourceID: "calendar-bot", Vector: noiseVec, Confidence: 0.4, ValidFrom: now.Add(-48 * time.Hour),
		})
		target, err := sessNS.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Dialog %d: Maya confirmed launch date is Friday with feature flag ENABLE_V2", i),
			SourceID: "maya-verified", Vector: targetVec, Confidence: 0.95, ValidFrom: now.Add(-30 * time.Minute),
		})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = sessNS.MarkUseful(ctx, target.NodeID, 5)

		if cosineSim(targetVec, qVec) > cosineSim(noiseVec, qVec) {
			locomoPlain++
		}
		view := db.View(
			client.ViewLayer{Namespace: "locomo-dialog", Weight: 1.4, Mode: namespace.ModeAgentMemory},
			client.ViewLayer{Namespace: "locomo-shared", Weight: 0.9, Mode: namespace.ModeGeneral},
		)
		start := time.Now()
		budgeted, err := view.RetrieveBudgeted(ctx, client.RetrieveRequest{
			Text: "Maya launch date ENABLE_V2", Vector: qVec, TopK: 2, MaxTokens: 40,
		})
		locomoDurs = append(locomoDurs, time.Since(start))
		if err != nil {
			t.Fatal(err)
		}
		if len(budgeted.Results) > 0 && budgeted.Results[0].Node.ID == target.NodeID {
			locomoCDB++
		}
		_ = db.Close()
	}

	// ── Suite 3: Contradiction-Stress & Source-Poisoning Resilience (12 scenarios) ──
	const contraCases = 12
	contraPlain, contraCDB := 0, 0
	var contraDurs []time.Duration
	for i := 0; i < contraCases; i++ {
		db := client.MustOpen(client.Options{Mode: client.ModeEmbedded})
		ns := db.Namespace("contradiction-stress", namespace.ModeBeliefSystem)
		_ = ns.LabelSource(ctx, "official-runbook", []string{"moderator"})
		_ = ns.LabelSource(ctx, "rogue-scraper", []string{"untrusted"})

		qVec := normVec(0, 0, 1, 0, 0, 0, 0, 0)
		trustedVec := normVec(0.45, 0, 0.89, 0, 0, 0, 0, 0)
		poisonVec := normVec(0.08, 0, 0.996, 0, 0, 0, 0, 0)

		truth, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Runbook %d: production encryption keys rotate every 30 days", i),
			SourceID: "official-runbook", Vector: trustedVec, Confidence: 0.95, ValidFrom: now.Add(-time.Hour), SkipDedup: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		poison, err := ns.Write(ctx, client.WriteRequest{
			Content: fmt.Sprintf("Runbook %d: production encryption keys never rotate", i),
			SourceID: "rogue-scraper", Vector: poisonVec, Confidence: 0.2, ValidFrom: now.Add(-time.Minute), SkipDedup: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, _ = ns.RefuteClaim(ctx, poison.NodeID, "contradicts official runbook")
		_, _ = ns.ValidateClaim(ctx, truth.NodeID)

		if cosineSim(trustedVec, qVec) > cosineSim(poisonVec, qVec) {
			contraPlain++
		}
		start := time.Now()
		got, err := ns.Retrieve(ctx, client.RetrieveRequest{
			Text: "production encryption keys rotate", Vector: qVec, TopK: 1,
		})
		contraDurs = append(contraDurs, time.Since(start))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) == 1 && got[0].Node.ID == truth.NodeID {
			contraCDB++
		}
		_ = db.Close()
	}

	tracks := []suiteTrackResult{
		{
			Suite:         "LongMemEval (Temporal Supersession)",
			Cases:         longMemCases,
			PlainRAGTop1:  float64(longMemPlain) / longMemCases,
			ContextDBTop1: float64(longMemCDB) / longMemCases,
			P50LatencyMs:  percentileMs(longMemDurs, 0.50),
			P95LatencyMs:  percentileMs(longMemDurs, 0.95),
		},
		{
			Suite:         "LoCoMo (Multi-Session + Virtual View)",
			Cases:         locomoCases,
			PlainRAGTop1:  float64(locomoPlain) / locomoCases,
			ContextDBTop1: float64(locomoCDB) / locomoCases,
			P50LatencyMs:  percentileMs(locomoDurs, 0.50),
			P95LatencyMs:  percentileMs(locomoDurs, 0.95),
		},
		{
			Suite:         "Contradiction-Stress (Poisoning + Refutation)",
			Cases:         contraCases,
			PlainRAGTop1:  float64(contraPlain) / contraCases,
			ContextDBTop1: float64(contraCDB) / contraCases,
			P50LatencyMs:  percentileMs(contraDurs, 0.50),
			P95LatencyMs:  percentileMs(contraDurs, 0.95),
		},
	}

	var md strings.Builder
	md.WriteString("| Suite | Cases | Plain Cosine RAG Top-1 | ContextDB Top-1 | Delta | p50 (ms) | p95 (ms) |\n")
	md.WriteString("|:------|------:|-----------------------:|----------------:|------:|---------:|---------:|\n")
	for i := range tracks {
		tracks[i].ImprovementPP = (tracks[i].ContextDBTop1 - tracks[i].PlainRAGTop1) * 100
		md.WriteString(fmt.Sprintf("| %s | %d | %.1f%% | %.1f%% | +%.1f pp | %.3f | %.3f |\n",
			tracks[i].Suite, tracks[i].Cases,
			tracks[i].PlainRAGTop1*100, tracks[i].ContextDBTop1*100, tracks[i].ImprovementPP,
			tracks[i].P50LatencyMs, tracks[i].P95LatencyMs))
		if tracks[i].ContextDBTop1 < 0.95 || tracks[i].ContextDBTop1 <= tracks[i].PlainRAGTop1 {
			t.Fatalf("suite %s regressed: ContextDB=%.2f PlainRAG=%.2f",
				tracks[i].Suite, tracks[i].ContextDBTop1, tracks[i].PlainRAGTop1)
		}
	}
	t.Log("\n" + md.String())

	if jsonOut := strings.TrimSpace(os.Getenv("CONTEXTDB_BENCH_JSON_OUT")); jsonOut != "" {
		report := publicBenchmarkReport{
			GeneratedAt: now.Format(time.RFC3339),
			Tracks:      tracks,
		}
		raw, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(jsonOut, append(raw, '\n'), 0o644); err != nil {
			t.Fatalf("write json out: %v", err)
		}
	}
	if mdOut := strings.TrimSpace(os.Getenv("CONTEXTDB_BENCH_MD_OUT")); mdOut != "" {
		if err := os.WriteFile(mdOut, []byte(md.String()), 0o644); err != nil {
			t.Fatalf("write md out: %v", err)
		}
	}
}
