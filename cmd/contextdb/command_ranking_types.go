package main

import (
	"time"

	"github.com/antiartificial/contextdb/internal/core"
)

type rankingEvalSnapshotOptions struct {
	TopK        int
	GeneratedAt time.Time
}

type rankingEvalSnapshotReport struct {
	SchemaVersion    int                        `json:"schema_version"`
	GeneratedAt      string                     `json:"generated_at"`
	ContextDBVersion string                     `json:"contextdb_version"`
	Corpus           string                     `json:"corpus"`
	TopK             int                        `json:"top_k"`
	TotalQueries     int                        `json:"total_queries"`
	PassedQueries    int                        `json:"passed_queries"`
	FailedQueries    int                        `json:"failed_queries"`
	MeanReciprocal   float64                    `json:"mean_reciprocal_rank"`
	Queries          []rankingEvalSnapshotQuery `json:"queries"`
}

type rankingEvalSnapshotQuery struct {
	ID                 string                      `json:"id"`
	Description        string                      `json:"description"`
	Namespace          string                      `json:"namespace"`
	Category           string                      `json:"category"`
	ExpectedRankCutoff int                         `json:"expected_rank_cutoff"`
	CorrectRank        int                         `json:"correct_rank,omitempty"`
	ReciprocalRank     float64                     `json:"reciprocal_rank"`
	Passed             bool                        `json:"passed"`
	TopResults         []rankingEvalSnapshotResult `json:"top_results"`
}

type rankingEvalSnapshotResult struct {
	Rank            int                 `json:"rank"`
	NodeID          string              `json:"node_id"`
	Text            string              `json:"text,omitempty"`
	Expected        bool                `json:"expected"`
	Score           float64             `json:"score"`
	SimilarityScore float64             `json:"similarity_score"`
	ConfidenceScore float64             `json:"confidence_score"`
	RecencyScore    float64             `json:"recency_score"`
	UtilityScore    float64             `json:"utility_score"`
	ScoreBreakdown  core.ScoreBreakdown `json:"score_breakdown"`
	RetrievalSource string              `json:"retrieval_source,omitempty"`
}

type rankingEvalDiffReport struct {
	SchemaVersion          int                    `json:"schema_version"`
	ContextDBVersion       string                 `json:"contextdb_version"`
	PreviousGeneratedAt    string                 `json:"previous_generated_at"`
	CurrentGeneratedAt     string                 `json:"current_generated_at"`
	Corpus                 string                 `json:"corpus"`
	TopK                   int                    `json:"top_k"`
	TotalQueries           int                    `json:"total_queries"`
	ComparedQueries        int                    `json:"compared_queries"`
	MissingPreviousQueries []string               `json:"missing_previous_queries,omitempty"`
	MissingCurrentQueries  []string               `json:"missing_current_queries,omitempty"`
	PreviousMRR            float64                `json:"previous_mean_reciprocal_rank"`
	CurrentMRR             float64                `json:"current_mean_reciprocal_rank"`
	MRRDelta               float64                `json:"mean_reciprocal_rank_delta"`
	PreviousPassedQueries  int                    `json:"previous_passed_queries"`
	CurrentPassedQueries   int                    `json:"current_passed_queries"`
	PassedDelta            int                    `json:"passed_delta"`
	PassChangedQueries     []string               `json:"pass_changed_queries,omitempty"`
	LargestRankMovements   []rankingEvalDiffQuery `json:"largest_rank_movements"`
	LargestScoreMovements  []rankingEvalDiffQuery `json:"largest_score_movements"`
	Queries                []rankingEvalDiffQuery `json:"queries"`
}

type rankingEvalDiffQuery struct {
	ID                     string  `json:"id"`
	Category               string  `json:"category"`
	PreviousPassed         bool    `json:"previous_passed"`
	CurrentPassed          bool    `json:"current_passed"`
	PreviousCorrectRank    int     `json:"previous_correct_rank,omitempty"`
	CurrentCorrectRank     int     `json:"current_correct_rank,omitempty"`
	RankDelta              int     `json:"rank_delta"`
	PreviousReciprocalRank float64 `json:"previous_reciprocal_rank"`
	CurrentReciprocalRank  float64 `json:"current_reciprocal_rank"`
	ReciprocalRankDelta    float64 `json:"reciprocal_rank_delta"`
	PreviousTopNodeID      string  `json:"previous_top_node_id,omitempty"`
	CurrentTopNodeID       string  `json:"current_top_node_id,omitempty"`
	PreviousTopText        string  `json:"previous_top_text,omitempty"`
	CurrentTopText         string  `json:"current_top_text,omitempty"`
	PreviousTopScore       float64 `json:"previous_top_score"`
	CurrentTopScore        float64 `json:"current_top_score"`
	TopScoreDelta          float64 `json:"top_score_delta"`
	TopResultChanged       bool    `json:"top_result_changed"`
}
