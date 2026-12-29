package core_test

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
)

func TestScoreNode_BoundedIntervalSpecificityOutranksStaleEvergreen(t *testing.T) {
	anchor := time.Date(2025, 2, 15, 12, 0, 0, 0, time.UTC)
	params := core.GeneralParams()
	params.AsOf = anchor

	evergreen := core.Node{
		ID:         uuid.New(),
		Namespace:  "policy",
		Confidence: 0.85,
		ValidFrom:  time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	}

	q1End := time.Date(2025, 3, 31, 0, 0, 0, 0, time.UTC)
	q1Claim := core.Node{
		ID:         uuid.New(),
		Namespace:  "policy",
		Confidence: 0.85,
		ValidFrom:  time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC),
		ValidUntil: &q1End,
	}

	sprintEnd := time.Date(2025, 2, 24, 0, 0, 0, 0, time.UTC)
	sprintClaim := core.Node{
		ID:         uuid.New(),
		Namespace:  "policy",
		Confidence: 0.85,
		ValidFrom:  time.Date(2025, 2, 10, 0, 0, 0, 0, time.UTC),
		ValidUntil: &sprintEnd,
	}

	snEvergreen := core.ScoreNode(evergreen, 0.8, 1.0, params)
	snQ1 := core.ScoreNode(q1Claim, 0.8, 1.0, params)
	snSprint := core.ScoreNode(sprintClaim, 0.8, 1.0, params)

	if !(snSprint.Score > snQ1.Score && snQ1.Score > snEvergreen.Score) {
		t.Fatalf("expected sprint (%.4f) > Q1 (%.4f) > evergreen (%.4f)", snSprint.Score, snQ1.Score, snEvergreen.Score)
	}
	if snSprint.Score > 1.0 || snQ1.Score > 1.0 {
		t.Fatalf("scores must remain <= 1.0: sprint=%.4f q1=%.4f", snSprint.Score, snQ1.Score)
	}
}
