package client

import (
	"context"
	"testing"

	"github.com/antiartificial/contextdb/internal/namespace"
)

func TestBranchQuorumAndReviewQueueIntegration(t *testing.T) {
	ctx := context.Background()
	db, err := Open(Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	base := db.Namespace("ops", namespace.ModeBeliefSystem)
	branch := base.Branch("rollout-plan")

	if _, err := branch.Write(ctx, WriteRequest{
		Content:    "Database failover runbook verified in staging",
		SourceID:   "agent-alpha",
		Confidence: 0.9,
		Vector:     []float32{1, 0, 0, 0},
	}); err != nil {
		t.Fatalf("branch write: %v", err)
	}

	// 1. First endorsement from agent-alpha; duplicate endorsement must not inflate quorum.
	endorsements, err := branch.Endorse(ctx, "agent-alpha", "staging check passed")
	if err != nil {
		t.Fatalf("endorse 1: %v", err)
	}
	if len(endorsements) != 1 {
		t.Fatalf("expected 1 endorsement, got %d", len(endorsements))
	}
	endorsements, err = branch.Endorse(ctx, "agent-alpha", "re-confirmed")
	if err != nil {
		t.Fatalf("endorse duplicate: %v", err)
	}
	if len(endorsements) != 1 {
		t.Fatalf("duplicate agent endorsement should deduplicate, got %d", len(endorsements))
	}

	// 2. Promote with RequiredQuorum=2 must block and queue a review item.
	blocked, err := branch.Promote(ctx, BranchPromoteOptions{
		RequiredQuorum:        2,
		QueueBlockedForReview: true,
		Actor:                 "agent-alpha",
	})
	if err != nil {
		t.Fatalf("promote blocked: %v", err)
	}
	if blocked.Promoted {
		t.Fatalf("expected promotion to block below quorum")
	}
	if blocked.EndorsementCount != 1 || blocked.RequiredQuorum != 2 {
		t.Fatalf("unexpected quorum counts: %+v", blocked)
	}
	if blocked.ReviewItemID != "branch_promote:rollout-plan" {
		t.Fatalf("expected review item ID branch_promote:rollout-plan, got %q", blocked.ReviewItemID)
	}

	queue, err := base.ReviewQueue(ctx, ReviewQueueRequest{Types: []string{"branch_promotion_blocked"}})
	if err != nil {
		t.Fatalf("review queue: %v", err)
	}
	if len(queue) != 1 || queue[0].ID != "branch_promote:rollout-plan" {
		t.Fatalf("expected blocked branch promotion in review queue, got %+v", queue)
	}

	// 3. Second distinct agent endorses; promotion now succeeds and clears the review queue item.
	endorsements, err = branch.Endorse(ctx, "agent-beta", "peer reviewed")
	if err != nil {
		t.Fatalf("endorse 2: %v", err)
	}
	if len(endorsements) != 2 {
		t.Fatalf("expected 2 endorsements, got %d", len(endorsements))
	}

	promoted, err := branch.Promote(ctx, BranchPromoteOptions{
		RequiredQuorum: 2,
		Actor:          "agent-beta",
		Reason:         "quorum met",
	})
	if err != nil {
		t.Fatalf("promote quorum met: %v", err)
	}
	if !promoted.Promoted || promoted.PromotedCount != 1 {
		t.Fatalf("expected successful promotion, got %+v", promoted)
	}

	queueAfter, err := base.ReviewQueue(ctx, ReviewQueueRequest{Types: []string{"branch_promotion_blocked"}})
	if err != nil {
		t.Fatalf("review queue after: %v", err)
	}
	if len(queueAfter) != 0 {
		t.Fatalf("expected review queue item to clear after promotion, got %+v", queueAfter)
	}

	remainingEndorsements, err := branch.Endorsements(ctx)
	if err != nil {
		t.Fatalf("endorsements after promote: %v", err)
	}
	if len(remainingEndorsements) != 0 {
		t.Fatalf("expected endorsements to be cleared after promotion, got %+v", remainingEndorsements)
	}
}
