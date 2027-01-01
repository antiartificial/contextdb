package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/matryer/is"
)

func TestBuildRankingEvalSnapshotReport(t *testing.T) {
	is := is.New(t)

	report, err := buildRankingEvalSnapshotReport(context.Background(), rankingEvalSnapshotOptions{
		TopK:        5,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.NoErr(err)
	is.Equal(report.SchemaVersion, 1)
	is.Equal(report.GeneratedAt, "2026-06-01T12:00:00Z")
	is.Equal(report.Corpus, "representative")
	is.Equal(report.TopK, 5)
	is.True(report.TotalQueries > 0)
	is.Equal(report.PassedQueries, report.TotalQueries)
	is.Equal(report.FailedQueries, 0)
	is.True(report.MeanReciprocal > 0)
	is.Equal(len(report.Queries), report.TotalQueries)
	is.True(len(report.Queries[0].TopResults) > 0)
	is.True(report.Queries[0].TopResults[0].Score > 0)
}

func TestBuildRankingEvalMarkdown(t *testing.T) {
	is := is.New(t)

	report, err := buildRankingEvalSnapshotReport(context.Background(), rankingEvalSnapshotOptions{
		TopK:        5,
		GeneratedAt: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	})

	is.NoErr(err)
	markdown := buildRankingEvalMarkdown(report)
	is.True(strings.Contains(markdown, "# Ranking Eval Recap"))
	is.True(strings.Contains(markdown, "Mean reciprocal rank"))
	is.True(strings.Contains(markdown, "representative"))
	is.True(strings.Contains(markdown, "## Query Results"))
	is.True(strings.Contains(markdown, report.Queries[0].ID))
	is.True(strings.Contains(markdown, "yes"))
	is.True(strings.Contains(markdown, "sim "))
}

func TestBuildRankingEvalDiffReport(t *testing.T) {
	is := is.New(t)

	current, err := buildRankingEvalSnapshotReport(context.Background(), rankingEvalSnapshotOptions{
		TopK:        5,
		GeneratedAt: time.Date(2026, 6, 2, 12, 0, 0, 0, time.UTC),
	})
	is.NoErr(err)
	previous := copyRankingEvalSnapshotReport(current)
	previous.GeneratedAt = "2026-06-01T12:00:00Z"
	previous.MeanReciprocal -= 0.1
	previous.PassedQueries--
	previous.Queries[0].Passed = false
	previous.Queries[0].CorrectRank = 3
	previous.Queries[0].ReciprocalRank = 1.0 / 3.0
	previous.Queries[0].TopResults[0].Score -= 0.2

	diff := buildRankingEvalDiffReport(previous, current)

	is.Equal(diff.SchemaVersion, 1)
	is.Equal(diff.ComparedQueries, current.TotalQueries)
	is.True(diff.MRRDelta > 0.099 && diff.MRRDelta < 0.101)
	is.Equal(diff.PassedDelta, 1)
	is.Equal(len(diff.PassChangedQueries), 1)
	is.Equal(diff.PassChangedQueries[0], current.Queries[0].ID)
	is.Equal(diff.LargestRankMovements[0].ID, current.Queries[0].ID)
	is.Equal(diff.LargestRankMovements[0].RankDelta, 2)
	is.True(diff.LargestScoreMovements[0].TopScoreDelta > 0)

	markdown := buildRankingEvalDiffMarkdown(diff)
	is.True(strings.Contains(markdown, "# Ranking Eval Diff"))
	is.True(strings.Contains(markdown, "Largest Rank Movements"))
	is.True(strings.Contains(markdown, current.Queries[0].ID))
	is.True(strings.Contains(markdown, "+0.200"))
}

func copyRankingEvalSnapshotReport(report rankingEvalSnapshotReport) rankingEvalSnapshotReport {
	report.Queries = append([]rankingEvalSnapshotQuery(nil), report.Queries...)
	for i := range report.Queries {
		report.Queries[i].TopResults = append([]rankingEvalSnapshotResult(nil), report.Queries[i].TopResults...)
	}
	return report
}
