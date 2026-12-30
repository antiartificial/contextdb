package client_test

import (
	"context"
	"testing"

	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

func TestBranchOverlayConflictInterferenceAndPromotion(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts func(t *testing.T) client.Options
	}{
		{"memory", func(t *testing.T) client.Options { return client.Options{Mode: client.ModeEmbedded} }},
		{"badger", func(t *testing.T) client.Options { return client.Options{Mode: client.ModeEmbedded, DataDir: t.TempDir()} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			db := client.MustOpen(tc.opts(t))
			defer db.Close()

			base := db.Namespace("ops", namespace.ModeBeliefSystem)
			if err := base.LabelSource(ctx, "sre-lead", []string{"moderator"}); err != nil {
				t.Fatalf("label source: %v", err)
			}
			if _, err := base.Write(ctx, client.WriteRequest{
				Content:    "Production deploy pipeline uses blue-green rollout",
				SourceID:   "sre-lead",
				Confidence: 0.95,
				Vector:     vec8(1),
			}); err != nil {
				t.Fatalf("write base: %v", err)
			}

			// Branch A writes a speculative low-confidence conflicting claim -> must trigger interference guard.
			branchA := base.Branch("agent-speculative")
			if _, err := branchA.Write(ctx, client.WriteRequest{
				Content:    "Production deploy pipeline uses canary rollout",
				SourceID:   "agent-a",
				Confidence: 0.35,
				Vector:     vec8(1),
			}); err != nil {
				t.Fatalf("write branchA: %v", err)
			}

			// Base namespace must NOT see unpromoted branch writes.
			baseOnly, err := base.Retrieve(ctx, client.RetrieveRequest{Text: "canary rollout", TopK: 5})
			if err != nil {
				t.Fatalf("base retrieve: %v", err)
			}
			for _, r := range baseOnly {
				if r.Node.Properties["branch_id"] != nil {
					t.Fatalf("unpromoted branch claim leaked into base namespace: %+v", r)
				}
			}

			// Branch A merged retrieval sees both base and branch claims.
			merged, err := branchA.Retrieve(ctx, client.RetrieveRequest{Text: "Production deploy pipeline", TopK: 5})
			if err != nil || len(merged) < 2 {
				t.Fatalf("expected merged branch+base results >= 2, err=%v len=%d", err, len(merged))
			}

			// Promoting Branch A without AllowInterference must be rejected cleanly.
			promA, err := branchA.Promote(ctx, client.BranchPromoteOptions{Actor: "agent-a"})
			if err != nil {
				t.Fatalf("promote branchA: %v", err)
			}
			if promA.Promoted || len(promA.InterferenceBlocked) == 0 {
				t.Fatalf("expected branchA promotion blocked by interference, got %+v", promA)
			}

			// Discard Branch A cleanly.
			discarded, err := branchA.Discard(ctx, "speculative hypothesis rejected")
			if err != nil || discarded != 1 {
				t.Fatalf("discard branchA: err=%v count=%d", err, discarded)
			}

			// Branch B writes a non-conflicting verified claim and promotes atomically into base.
			branchB := base.Branch("agent-verified")
			if _, err := branchB.Write(ctx, client.WriteRequest{
				Content:    "Database snapshots run nightly at 03:00 UTC",
				SourceID:   "agent-b",
				Confidence: 0.90,
				Vector:     vec8(4),
			}); err != nil {
				t.Fatalf("write branchB: %v", err)
			}
			promB, err := branchB.Promote(ctx, client.BranchPromoteOptions{Actor: "reviewer", Reason: "verified"})
			if err != nil {
				t.Fatalf("promote branchB: %v", err)
			}
			if !promB.Promoted || promB.PromotedCount != 1 {
				t.Fatalf("expected branchB promoted=1, got %+v", promB)
			}

			// Base namespace now retrieves the promoted claim with branch provenance.
			after, err := base.Retrieve(ctx, client.RetrieveRequest{Text: "Database snapshots nightly", TopK: 5})
			if err != nil || len(after) == 0 {
				t.Fatalf("base retrieve after promotion failed: err=%v len=%d", err, len(after))
			}
			if after[0].Node.Properties["promoted_from_branch"] != "agent-verified" {
				t.Fatalf("missing promoted_from_branch provenance: %+v", after[0].Node.Properties)
			}
		})
	}
}
