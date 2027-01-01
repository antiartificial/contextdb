package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/testdata"
)

func (h *adminHandler) handleRankingEval(w http.ResponseWriter, r *http.Request) {
	topK, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get("top_k")))
	if err != nil || topK <= 0 {
		topK = 5
	}
	if topK > 25 {
		http.Error(w, "top_k must be 25 or less", http.StatusBadRequest)
		return
	}
	corpus := testdata.Build()
	report, err := buildAdminRankingEvalReportForCorpus(r.Context(), topK, time.Now().UTC(), corpus)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	report.EvaluationID = uuid.NewString()
	h.evalMu.Lock()
	h.evaluations[report.EvaluationID] = corpus.Graph
	h.evaluationOrder = append(h.evaluationOrder, report.EvaluationID)
	if len(h.evaluationOrder) > 3 {
		delete(h.evaluations, h.evaluationOrder[0])
		h.evaluationOrder = h.evaluationOrder[1:]
	}
	h.evalMu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(report)
}

func buildAdminRankingEvalReport(ctx context.Context, topK int, generatedAt time.Time) (adminRankingEvalReport, error) {
	return buildAdminRankingEvalReportForCorpus(ctx, topK, generatedAt, testdata.Build())
}

func buildAdminRankingEvalReportForCorpus(ctx context.Context, topK int, generatedAt time.Time, corpus *testdata.Corpus) (adminRankingEvalReport, error) {
	if topK <= 0 {
		topK = 5
	}
	if generatedAt.IsZero() {
		generatedAt = time.Now().UTC()
	}
	engine := retrieval.Engine{
		Graph:   corpus.Graph,
		Vectors: corpus.Vecs,
		KV:      corpus.KV,
	}
	report := adminRankingEvalReport{
		SchemaVersion:    1,
		GeneratedAt:      generatedAt.UTC().Format(time.RFC3339),
		ContextDBVersion: buildinfo.Version,
		Corpus:           "representative",
		TopK:             topK,
		TotalQueries:     len(corpus.QuerySet),
	}
	reciprocalSum := 0.0
	categoryStats := map[string]*adminRankingEvalCategory{}
	for _, query := range corpus.QuerySet {
		cfg := namespace.Defaults(query.Namespace, adminRankingEvalCorpusMode(query.Namespace))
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
		queryReport := adminRankingEvalQuery{
			ID:                 query.ID,
			Description:        query.Description,
			Namespace:          query.Namespace,
			Category:           query.Category,
			ExpectedRankCutoff: adminRankingEvalExpectedRankCutoff(query.Category),
		}
		if queryReport.ExpectedRankCutoff > len(results) {
			queryReport.ExpectedRankCutoff = len(results)
		}
		for i, result := range results {
			rank := i + 1
			expected := adminRankingEvalContainsNode(query.CorrectNodeIDs, result.Node.ID)
			if expected && queryReport.CorrectRank == 0 {
				queryReport.CorrectRank = rank
				queryReport.ReciprocalRank = 1 / float64(rank)
				reciprocalSum += queryReport.ReciprocalRank
			}
			text, _ := result.Node.Properties["text"].(string)
			queryReport.TopResults = append(queryReport.TopResults, adminRankingEvalResult{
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
		stats := categoryStats[queryReport.Category]
		if stats == nil {
			stats = &adminRankingEvalCategory{Category: queryReport.Category}
			categoryStats[queryReport.Category] = stats
		}
		stats.TotalQueries++
		if queryReport.Passed {
			stats.PassedQueries++
		}
		stats.MeanReciprocal += queryReport.ReciprocalRank
	}
	report.FailedQueries = report.TotalQueries - report.PassedQueries
	if report.TotalQueries > 0 {
		report.MeanReciprocal = reciprocalSum / float64(report.TotalQueries)
	}
	for _, stats := range categoryStats {
		stats.FailedQueries = stats.TotalQueries - stats.PassedQueries
		stats.PassRate = ratio(float64(stats.PassedQueries), float64(stats.TotalQueries))
		stats.MeanReciprocal = ratio(stats.MeanReciprocal, float64(stats.TotalQueries))
		report.Categories = append(report.Categories, *stats)
	}
	sort.SliceStable(report.Categories, func(i, j int) bool {
		return report.Categories[i].Category < report.Categories[j].Category
	})
	return report, nil
}

func adminRankingEvalExpectedRankCutoff(category string) int {
	switch category {
	case "poisoning", "temporal", "procedural":
		return 1
	default:
		return 3
	}
}

func adminRankingEvalCorpusMode(ns string) namespace.Mode {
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

func adminRankingEvalContainsNode(ids []uuid.UUID, id uuid.UUID) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

