package main

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/testdata"
	"github.com/google/uuid"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

func buildRankingEvalSnapshotReport(ctx context.Context, opts rankingEvalSnapshotOptions) (rankingEvalSnapshotReport, error) {
	topK := opts.TopK
	if topK <= 0 {
		topK = 5
	}
	generatedAt := opts.GeneratedAt
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	corpus := testdata.Build()
	engine := retrieval.Engine{
		Graph:   corpus.Graph,
		Vectors: corpus.Vecs,
		KV:      corpus.KV,
	}
	report := rankingEvalSnapshotReport{
		SchemaVersion:    1,
		GeneratedAt:      generatedAt.UTC().Format(time.RFC3339),
		ContextDBVersion: buildinfo.Version,
		Corpus:           "representative",
		TopK:             topK,
		TotalQueries:     len(corpus.QuerySet),
	}
	reciprocalSum := 0.0
	for _, query := range corpus.QuerySet {
		cfg := namespace.Defaults(query.Namespace, rankingEvalCorpusMode(query.Namespace))
		results, err := engine.Retrieve(ctx, retrieval.Query{
			Namespace:   query.Namespace,
			Vector:      query.Vector,
			TopK:        topK,
			Strategy:    retrieval.HybridStrategy{VectorWeight: 1, Traversal: cfg.Traversal, MaxDepth: cfg.MaxDepth},
			ScoreParams: cfg.ScoreParams,
		})
		if err != nil {
			return report, fmt.Errorf("ranking eval %s: %w", query.ID, err)
		}
		queryReport := rankingEvalSnapshotQuery{
			ID:                 query.ID,
			Description:        query.Description,
			Namespace:          query.Namespace,
			Category:           query.Category,
			ExpectedRankCutoff: rankingEvalExpectedRankCutoff(query.Category),
		}
		if queryReport.ExpectedRankCutoff > len(results) {
			queryReport.ExpectedRankCutoff = len(results)
		}
		for i, result := range results {
			rank := i + 1
			expected := rankingEvalContainsNode(query.CorrectNodeIDs, result.Node.ID)
			if expected && queryReport.CorrectRank == 0 {
				queryReport.CorrectRank = rank
				queryReport.ReciprocalRank = 1 / float64(rank)
				reciprocalSum += queryReport.ReciprocalRank
			}
			text, _ := result.Node.Properties["text"].(string)
			queryReport.TopResults = append(queryReport.TopResults, rankingEvalSnapshotResult{
				Rank:            rank,
				NodeID:          result.Node.ID.String(),
				Text:            text,
				Expected:        expected,
				Score:           result.Score,
				SimilarityScore: result.SimilarityScore,
				ConfidenceScore: result.ConfidenceScore,
				RecencyScore:    result.RecencyScore,
				UtilityScore:    result.UtilityScore,
				ScoreBreakdown:  result.Breakdown,
				RetrievalSource: result.RetrievalSource,
			})
		}
		queryReport.Passed = queryReport.CorrectRank > 0 && queryReport.CorrectRank <= queryReport.ExpectedRankCutoff
		if queryReport.Passed {
			report.PassedQueries++
		}
		report.Queries = append(report.Queries, queryReport)
	}
	report.FailedQueries = report.TotalQueries - report.PassedQueries
	if report.TotalQueries > 0 {
		report.MeanReciprocal = reciprocalSum / float64(report.TotalQueries)
	}
	return report, nil
}

func buildRankingEvalMarkdown(report rankingEvalSnapshotReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Ranking Eval Recap\n\n")
	fmt.Fprintf(&b, "- Generated: `%s`\n", markdownInline(report.GeneratedAt))
	fmt.Fprintf(&b, "- ContextDB version: `%s`\n", markdownInline(report.ContextDBVersion))
	fmt.Fprintf(&b, "- Corpus: `%s`\n", markdownInline(report.Corpus))
	fmt.Fprintf(&b, "- Top K: `%d`\n", report.TopK)
	fmt.Fprintf(&b, "- Total queries: `%d`\n", report.TotalQueries)
	fmt.Fprintf(&b, "- Passed: `%d`\n", report.PassedQueries)
	fmt.Fprintf(&b, "- Failed: `%d`\n", report.FailedQueries)
	fmt.Fprintf(&b, "- Mean reciprocal rank: `%.3f`\n\n", report.MeanReciprocal)

	if report.FailedQueries > 0 {
		fmt.Fprintf(&b, "## Failed Queries\n\n")
		fmt.Fprintf(&b, "| Query | Category | Correct rank | Cutoff | Top result |\n")
		fmt.Fprintf(&b, "| --- | --- | ---: | ---: | --- |\n")
		for _, query := range report.Queries {
			if query.Passed {
				continue
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %d | %s |\n",
				markdownCell(query.ID),
				markdownCell(query.Category),
				markdownCell(formatRankingEvalRank(query.CorrectRank)),
				query.ExpectedRankCutoff,
				markdownCell(formatRankingTopResult(query)))
		}
		fmt.Fprintf(&b, "\n")
	}

	fmt.Fprintf(&b, "## Query Results\n\n")
	fmt.Fprintf(&b, "| Query | Category | Passed | Correct rank | Reciprocal rank | Top result | Score | Score breakdown |\n")
	fmt.Fprintf(&b, "| --- | --- | --- | ---: | ---: | --- | ---: | --- |\n")
	for _, query := range report.Queries {
		top := rankingEvalTopResult(query)
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %.3f | %s | %.3f | %s |\n",
			markdownCell(query.ID),
			markdownCell(query.Category),
			markdownCell(formatRankingEvalPass(query.Passed)),
			markdownCell(formatRankingEvalRank(query.CorrectRank)),
			query.ReciprocalRank,
			markdownCell(formatRankingTopResult(query)),
			top.Score,
			markdownCell(formatRankingScoreBreakdown(top)))
	}
	return b.String()
}

func readRankingEvalSnapshotReport(path string) (rankingEvalSnapshotReport, error) {
	var report rankingEvalSnapshotReport
	data, err := os.ReadFile(path)
	if err != nil {
		return report, fmt.Errorf("read ranking eval snapshot: %w", err)
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, fmt.Errorf("decode ranking eval snapshot: %w", err)
	}
	return report, nil
}

func buildRankingEvalDiffReport(previous, current rankingEvalSnapshotReport) rankingEvalDiffReport {
	diff := rankingEvalDiffReport{
		SchemaVersion:         1,
		ContextDBVersion:      buildinfo.Version,
		PreviousGeneratedAt:   previous.GeneratedAt,
		CurrentGeneratedAt:    current.GeneratedAt,
		Corpus:                current.Corpus,
		TopK:                  current.TopK,
		TotalQueries:          current.TotalQueries,
		PreviousMRR:           previous.MeanReciprocal,
		CurrentMRR:            current.MeanReciprocal,
		MRRDelta:              current.MeanReciprocal - previous.MeanReciprocal,
		PreviousPassedQueries: previous.PassedQueries,
		CurrentPassedQueries:  current.PassedQueries,
		PassedDelta:           current.PassedQueries - previous.PassedQueries,
	}
	if diff.Corpus == "" {
		diff.Corpus = previous.Corpus
	}
	if diff.TopK == 0 {
		diff.TopK = previous.TopK
	}
	previousByID := rankingEvalQueriesByID(previous.Queries)
	currentByID := rankingEvalQueriesByID(current.Queries)
	for _, query := range current.Queries {
		previousQuery, ok := previousByID[query.ID]
		if !ok {
			diff.MissingPreviousQueries = append(diff.MissingPreviousQueries, query.ID)
			continue
		}
		queryDiff := buildRankingEvalQueryDiff(previousQuery, query)
		diff.Queries = append(diff.Queries, queryDiff)
		diff.ComparedQueries++
		if queryDiff.PreviousPassed != queryDiff.CurrentPassed {
			diff.PassChangedQueries = append(diff.PassChangedQueries, query.ID)
		}
	}
	for _, query := range previous.Queries {
		if _, ok := currentByID[query.ID]; !ok {
			diff.MissingCurrentQueries = append(diff.MissingCurrentQueries, query.ID)
		}
	}
	sort.Strings(diff.MissingPreviousQueries)
	sort.Strings(diff.MissingCurrentQueries)
	sort.Strings(diff.PassChangedQueries)

	diff.LargestRankMovements = append([]rankingEvalDiffQuery(nil), diff.Queries...)
	sort.SliceStable(diff.LargestRankMovements, func(i, j int) bool {
		left := absInt(diff.LargestRankMovements[i].RankDelta)
		right := absInt(diff.LargestRankMovements[j].RankDelta)
		if left == right {
			return diff.LargestRankMovements[i].ID < diff.LargestRankMovements[j].ID
		}
		return left > right
	})
	diff.LargestRankMovements = rankingEvalTopDiffs(diff.LargestRankMovements, 5)

	diff.LargestScoreMovements = append([]rankingEvalDiffQuery(nil), diff.Queries...)
	sort.SliceStable(diff.LargestScoreMovements, func(i, j int) bool {
		left := math.Abs(diff.LargestScoreMovements[i].TopScoreDelta)
		right := math.Abs(diff.LargestScoreMovements[j].TopScoreDelta)
		if left == right {
			return diff.LargestScoreMovements[i].ID < diff.LargestScoreMovements[j].ID
		}
		return left > right
	})
	diff.LargestScoreMovements = rankingEvalTopDiffs(diff.LargestScoreMovements, 5)
	return diff
}

func buildRankingEvalQueryDiff(previous, current rankingEvalSnapshotQuery) rankingEvalDiffQuery {
	previousTop := rankingEvalTopResult(previous)
	currentTop := rankingEvalTopResult(current)
	return rankingEvalDiffQuery{
		ID:                     current.ID,
		Category:               current.Category,
		PreviousPassed:         previous.Passed,
		CurrentPassed:          current.Passed,
		PreviousCorrectRank:    previous.CorrectRank,
		CurrentCorrectRank:     current.CorrectRank,
		RankDelta:              rankingEvalRankDelta(previous.CorrectRank, current.CorrectRank),
		PreviousReciprocalRank: previous.ReciprocalRank,
		CurrentReciprocalRank:  current.ReciprocalRank,
		ReciprocalRankDelta:    current.ReciprocalRank - previous.ReciprocalRank,
		PreviousTopNodeID:      previousTop.NodeID,
		CurrentTopNodeID:       currentTop.NodeID,
		PreviousTopText:        previousTop.Text,
		CurrentTopText:         currentTop.Text,
		PreviousTopScore:       previousTop.Score,
		CurrentTopScore:        currentTop.Score,
		TopScoreDelta:          currentTop.Score - previousTop.Score,
		TopResultChanged:       rankingEvalResultIdentity(previousTop) != rankingEvalResultIdentity(currentTop),
	}
}

func buildRankingEvalDiffMarkdown(diff rankingEvalDiffReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Ranking Eval Diff\n\n")
	fmt.Fprintf(&b, "- Previous: `%s`\n", markdownInline(diff.PreviousGeneratedAt))
	fmt.Fprintf(&b, "- Current: `%s`\n", markdownInline(diff.CurrentGeneratedAt))
	fmt.Fprintf(&b, "- ContextDB version: `%s`\n", markdownInline(diff.ContextDBVersion))
	fmt.Fprintf(&b, "- Corpus: `%s`\n", markdownInline(diff.Corpus))
	fmt.Fprintf(&b, "- Compared queries: `%d`\n", diff.ComparedQueries)
	fmt.Fprintf(&b, "- MRR delta: `%+.3f` (`%.3f` -> `%.3f`)\n", diff.MRRDelta, diff.PreviousMRR, diff.CurrentMRR)
	fmt.Fprintf(&b, "- Passed delta: `%+d` (`%d` -> `%d`)\n\n", diff.PassedDelta, diff.PreviousPassedQueries, diff.CurrentPassedQueries)

	if len(diff.PassChangedQueries) > 0 || len(diff.MissingPreviousQueries) > 0 || len(diff.MissingCurrentQueries) > 0 {
		fmt.Fprintf(&b, "## Attention\n\n")
		if len(diff.PassChangedQueries) > 0 {
			fmt.Fprintf(&b, "- Pass changed: `%s`\n", markdownInline(strings.Join(diff.PassChangedQueries, ", ")))
		}
		if len(diff.MissingPreviousQueries) > 0 {
			fmt.Fprintf(&b, "- Missing in previous snapshot: `%s`\n", markdownInline(strings.Join(diff.MissingPreviousQueries, ", ")))
		}
		if len(diff.MissingCurrentQueries) > 0 {
			fmt.Fprintf(&b, "- Missing in current snapshot: `%s`\n", markdownInline(strings.Join(diff.MissingCurrentQueries, ", ")))
		}
		fmt.Fprintf(&b, "\n")
	}

	writeRankingEvalDiffTable(&b, "Largest Rank Movements", diff.LargestRankMovements)
	writeRankingEvalDiffTable(&b, "Largest Score Movements", diff.LargestScoreMovements)
	return b.String()
}

func writeRankingEvalDiffTable(b *strings.Builder, title string, queries []rankingEvalDiffQuery) {
	fmt.Fprintf(b, "## %s\n\n", title)
	fmt.Fprintf(b, "| Query | Category | Rank | Rank delta | Top score | Score delta | Top changed |\n")
	fmt.Fprintf(b, "| --- | --- | --- | ---: | --- | ---: | --- |\n")
	for _, query := range queries {
		fmt.Fprintf(b, "| %s | %s | %s -> %s | %+d | %.3f -> %.3f | %+.3f | %s |\n",
			markdownCell(query.ID),
			markdownCell(query.Category),
			markdownCell(formatRankingEvalRank(query.PreviousCorrectRank)),
			markdownCell(formatRankingEvalRank(query.CurrentCorrectRank)),
			query.RankDelta,
			query.PreviousTopScore,
			query.CurrentTopScore,
			query.TopScoreDelta,
			markdownCell(formatRankingEvalPass(query.TopResultChanged)))
	}
	fmt.Fprintf(b, "\n")
}

func rankingEvalQueriesByID(queries []rankingEvalSnapshotQuery) map[string]rankingEvalSnapshotQuery {
	byID := make(map[string]rankingEvalSnapshotQuery, len(queries))
	for _, query := range queries {
		byID[query.ID] = query
	}
	return byID
}

func rankingEvalRankDelta(previousRank, currentRank int) int {
	if previousRank == 0 || currentRank == 0 {
		return currentRank - previousRank
	}
	return previousRank - currentRank
}

func rankingEvalTopDiffs(queries []rankingEvalDiffQuery, limit int) []rankingEvalDiffQuery {
	if len(queries) <= limit {
		return queries
	}
	return queries[:limit]
}

func rankingEvalResultIdentity(result rankingEvalSnapshotResult) string {
	if strings.TrimSpace(result.Text) != "" {
		return strings.TrimSpace(result.Text)
	}
	return result.NodeID
}

func rankingEvalTopResult(query rankingEvalSnapshotQuery) rankingEvalSnapshotResult {
	if len(query.TopResults) == 0 {
		return rankingEvalSnapshotResult{}
	}
	return query.TopResults[0]
}

func formatRankingTopResult(query rankingEvalSnapshotQuery) string {
	top := rankingEvalTopResult(query)
	if top.NodeID == "" {
		return "none"
	}
	expected := ""
	if top.Expected {
		expected = " expected"
	}
	return fmt.Sprintf("#%d %s%s", top.Rank, top.NodeID, expected)
}

func formatRankingScoreBreakdown(result rankingEvalSnapshotResult) string {
	if result.NodeID == "" {
		return "none"
	}
	breakdown := result.ScoreBreakdown
	return fmt.Sprintf("sim %.3f, conf %.3f, rec %.3f, util %.3f",
		breakdown.Similarity,
		breakdown.Confidence,
		breakdown.Recency,
		breakdown.Utility)
}

func formatRankingEvalRank(rank int) string {
	if rank == 0 {
		return "missing"
	}
	return strconv.Itoa(rank)
}

func formatRankingEvalPass(passed bool) string {
	if passed {
		return "yes"
	}
	return "no"
}

func rankingEvalExpectedRankCutoff(category string) int {
	switch category {
	case "poisoning", "temporal", "procedural":
		return 1
	default:
		return 3
	}
}

func rankingEvalCorpusMode(ns string) namespace.Mode {
	switch ns {
	case testdata.NSChannel:
		return namespace.ModeBeliefSystem
	case testdata.NSAgent:
		return namespace.ModeAgentMemory
	case testdata.NSProcedural:
		return namespace.ModeProcedural
	default:
		return namespace.ModeGeneral
	}
}

func rankingEvalContainsNode(ids []uuid.UUID, id uuid.UUID) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}
