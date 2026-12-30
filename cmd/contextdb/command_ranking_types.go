package main

import (
	"github.com/antiartificial/contextdb/internal/core"
	"time"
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

type rankingEvalBaselineArtifacts struct {
	Version      string `json:"version"`
	Dir          string `json:"dir"`
	JSONPath     string `json:"json_path"`
	MarkdownPath string `json:"markdown_path"`
}

type rankingEvalBaselineRetentionReport struct {
	OK                bool                               `json:"ok"`
	Dir               string                             `json:"dir"`
	Keep              int                                `json:"keep"`
	TotalVersions     int                                `json:"total_versions"`
	RetainedVersions  int                                `json:"retained_versions"`
	PruneableVersions int                                `json:"pruneable_versions"`
	DeleteCommands    []string                           `json:"delete_commands,omitempty"`
	ValidationErrors  []string                           `json:"validation_errors,omitempty"`
	Baselines         []rankingEvalBaselineRetentionItem `json:"baselines"`
}

type rankingEvalBaselineRetentionItem struct {
	Version      string   `json:"version"`
	Current      bool     `json:"current"`
	Status       string   `json:"status"`
	JSONPath     string   `json:"json_path,omitempty"`
	MarkdownPath string   `json:"markdown_path,omitempty"`
	Missing      []string `json:"missing,omitempty"`
}

type rankingEvalBaselineArtifactManifest struct {
	Kind              string                                    `json:"kind"`
	SchemaVersion     int                                       `json:"schema_version"`
	GeneratedAt       string                                    `json:"generated_at"`
	ContextDBVersion  string                                    `json:"contextdb_version"`
	Dir               string                                    `json:"dir"`
	Keep              int                                       `json:"keep"`
	TotalVersions     int                                       `json:"total_versions"`
	RetainedVersions  int                                       `json:"retained_versions"`
	PruneableVersions int                                       `json:"pruneable_versions"`
	Artifacts         []rankingEvalBaselineArtifactManifestItem `json:"artifacts"`
}

type rankingEvalBaselineArtifactManifestItem struct {
	Version string `json:"version"`
	Status  string `json:"status"`
	Current bool   `json:"current"`
	Kind    string `json:"kind"`
	Path    string `json:"path"`
	Exists  bool   `json:"exists"`
	Bytes   int64  `json:"bytes,omitempty"`
	SHA256  string `json:"sha256,omitempty"`
	Missing bool   `json:"missing,omitempty"`
}

type rankingEvalBaselineArtifactManifestVerifyReport struct {
	OK                    bool                                                  `json:"ok"`
	ManifestFile          string                                                `json:"manifest_file"`
	ManifestKind          string                                                `json:"manifest_kind,omitempty"`
	ManifestGeneratedAt   string                                                `json:"manifest_generated_at,omitempty"`
	ContextDBVersion      string                                                `json:"contextdb_version,omitempty"`
	TotalArtifacts        int                                                   `json:"total_artifacts"`
	VerifiedArtifacts     int                                                   `json:"verified_artifacts"`
	MissingArtifacts      int                                                   `json:"missing_artifacts"`
	ValidationErrors      []string                                              `json:"validation_errors,omitempty"`
	ArtifactVerifications []rankingEvalBaselineArtifactManifestVerifyReportItem `json:"artifact_verifications"`
}

type rankingEvalBaselineArtifactManifestVerifyReportItem struct {
	Version          string   `json:"version"`
	Status           string   `json:"status"`
	Current          bool     `json:"current"`
	Kind             string   `json:"kind"`
	Path             string   `json:"path"`
	ExpectedMissing  bool     `json:"expected_missing,omitempty"`
	Exists           bool     `json:"exists"`
	ExpectedBytes    int64    `json:"expected_bytes,omitempty"`
	ActualBytes      int64    `json:"actual_bytes,omitempty"`
	ExpectedSHA256   string   `json:"expected_sha256,omitempty"`
	ActualSHA256     string   `json:"actual_sha256,omitempty"`
	ValidationErrors []string `json:"validation_errors,omitempty"`
}

type rankingEvalBaselineArtifactManifestVerifyBundleIndex struct {
	Kind             string                                                         `json:"kind"`
	SchemaVersion    int                                                            `json:"schema_version"`
	GeneratedAt      string                                                         `json:"generated_at"`
	Status           string                                                         `json:"status"`
	OK               bool                                                           `json:"ok"`
	ManifestFile     string                                                         `json:"manifest_file"`
	ContextDBVersion string                                                         `json:"contextdb_version,omitempty"`
	Artifacts        []rankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact `json:"artifacts"`
}

type rankingEvalBaselineArtifactManifestVerifyBundleIndexArtifact struct {
	Kind   string `json:"kind"`
	Path   string `json:"path"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

type rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReport struct {
	OK                    bool                                                                   `json:"ok"`
	IndexFile             string                                                                 `json:"index_file"`
	IndexKind             string                                                                 `json:"index_kind,omitempty"`
	SchemaVersion         int                                                                    `json:"schema_version,omitempty"`
	GeneratedAt           string                                                                 `json:"generated_at,omitempty"`
	Status                string                                                                 `json:"status,omitempty"`
	BundleOK              bool                                                                   `json:"bundle_ok"`
	ManifestFile          string                                                                 `json:"manifest_file,omitempty"`
	ContextDBVersion      string                                                                 `json:"contextdb_version,omitempty"`
	TotalArtifacts        int                                                                    `json:"total_artifacts"`
	VerifiedArtifacts     int                                                                    `json:"verified_artifacts"`
	ValidationErrors      []string                                                               `json:"validation_errors,omitempty"`
	ArtifactVerifications []rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReportItem `json:"artifact_verifications"`
}

type rankingEvalBaselineArtifactManifestVerifyBundleIndexVerifyReportItem struct {
	Kind             string   `json:"kind"`
	Path             string   `json:"path"`
	ResolvedPath     string   `json:"resolved_path,omitempty"`
	Exists           bool     `json:"exists"`
	ExpectedBytes    int64    `json:"expected_bytes,omitempty"`
	ActualBytes      int64    `json:"actual_bytes,omitempty"`
	ExpectedSHA256   string   `json:"expected_sha256,omitempty"`
	ActualSHA256     string   `json:"actual_sha256,omitempty"`
	ValidationErrors []string `json:"validation_errors,omitempty"`
}

type rankingEvalBaselineVersion struct {
	Path  string
	Major int
	Minor int
	Patch int
}
