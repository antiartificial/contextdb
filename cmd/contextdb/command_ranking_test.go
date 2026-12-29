package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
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
func TestRankingEvalBaselineArtifactPaths(t *testing.T) {
	is := is.New(t)

	dir := filepath.Join(t.TempDir(), "ranking-baselines")
	paths, err := rankingEvalBaselineArtifactPaths(dir, "0.61.0")

	is.NoErr(err)
	is.Equal(paths.Version, "v0.61.0")
	is.Equal(paths.Dir, dir)
	is.Equal(paths.JSONPath, filepath.Join(dir, "ranking-eval-v0.61.0.json"))
	is.Equal(paths.MarkdownPath, filepath.Join(dir, "ranking-eval-v0.61.0.md"))
}
func TestResolveRankingEvalBaselineComparePath(t *testing.T) {
	is := is.New(t)

	dir := t.TempDir()
	for _, name := range []string{
		"ranking-eval-v0.59.0.json",
		"ranking-eval-v0.60.0.json",
		"ranking-eval-v0.61.0.json",
		"ranking-eval-v0.60.0.md",
		"ranking-eval-not-semver.json",
	} {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644))
	}

	path, err := resolveRankingEvalBaselineComparePath(dir, "v0.61.0")

	is.NoErr(err)
	is.Equal(path, filepath.Join(dir, "ranking-eval-v0.60.0.json"))
}
func TestResolveRankingEvalBaselineComparePathRequiresPrevious(t *testing.T) {
	is := is.New(t)

	dir := t.TempDir()
	is.NoErr(os.WriteFile(filepath.Join(dir, "ranking-eval-v0.61.0.json"), []byte("{}\n"), 0o644))

	_, err := resolveRankingEvalBaselineComparePath(dir, "v0.61.0")

	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "no previous ranking eval baseline"))
}
func TestBuildRankingEvalBaselineRetentionReport(t *testing.T) {
	is := is.New(t)

	dir := t.TempDir()
	for _, name := range []string{
		"ranking-eval-v0.61.0.json",
		"ranking-eval-v0.61.0.md",
		"ranking-eval-v0.62.0.json",
		"ranking-eval-v0.63.0.json",
		"ranking-eval-v0.63.0.md",
		"ranking-eval-not-semver.json",
	} {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644))
	}

	report, err := buildRankingEvalBaselineRetentionReport(dir, 2)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.TotalVersions, 3)
	is.Equal(report.RetainedVersions, 2)
	is.Equal(report.PruneableVersions, 1)
	is.Equal(report.Baselines[0].Version, "v0.63.0")
	is.True(report.Baselines[0].Current)
	is.Equal(report.Baselines[0].Status, "retain")
	is.Equal(report.Baselines[1].Version, "v0.62.0")
	is.Equal(report.Baselines[1].Status, "retain")
	is.Equal(report.Baselines[1].Missing[0], "markdown")
	is.Equal(report.Baselines[2].Version, "v0.61.0")
	is.Equal(report.Baselines[2].Status, "pruneable")
	is.Equal(len(report.DeleteCommands), 2)
	is.True(strings.Contains(report.DeleteCommands[0], "ranking-eval-v0.61.0"))
	is.True(strings.Contains(report.DeleteCommands[1], "ranking-eval-v0.61.0"))
}
func TestBuildRankingEvalBaselineArtifactManifest(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
		"ranking-eval-v0.62.0.json": `{"version":"0.62.0"}`,
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	report, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)

	manifest, err := buildRankingEvalBaselineArtifactManifest(report, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))

	is.NoErr(err)
	is.Equal(manifest.Kind, "contextdb.ranking.baseline.artifact_manifest")
	is.Equal(manifest.SchemaVersion, 1)
	is.Equal(manifest.GeneratedAt, "2026-06-01T12:00:00Z")
	is.Equal(manifest.Dir, dir)
	is.Equal(manifest.Keep, 1)
	is.Equal(manifest.TotalVersions, 2)
	is.Equal(len(manifest.Artifacts), 4)
	var existingJSON rankingEvalBaselineArtifactManifestItem
	var missingMarkdown rankingEvalBaselineArtifactManifestItem
	for _, artifact := range manifest.Artifacts {
		if artifact.Version == "v0.62.0" && artifact.Kind == "json" {
			existingJSON = artifact
		}
		if artifact.Version == "v0.62.0" && artifact.Kind == "markdown" {
			missingMarkdown = artifact
		}
	}
	is.True(existingJSON.Exists)
	is.True(existingJSON.Bytes > 0)
	is.True(existingJSON.SHA256 != "")
	is.True(existingJSON.Current)
	is.Equal(existingJSON.Status, "retain")
	is.True(missingMarkdown.Missing)
	is.True(!missingMarkdown.Exists)
}
func TestVerifyRankingEvalBaselineArtifactManifest(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
		"ranking-eval-v0.62.0.json": `{"version":"0.62.0"}`,
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))

	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)

	is.NoErr(err)
	is.True(report.OK)
	is.Equal(report.ManifestFile, manifestPath)
	is.Equal(report.TotalArtifacts, 4)
	is.Equal(report.VerifiedArtifacts, 3)
	is.Equal(report.MissingArtifacts, 1)
}
func TestBuildRankingEvalBaselineArtifactManifestVerifyMarkdown(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
		"ranking-eval-v0.62.0.json": `{"version":"0.62.0"}`,
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)
	is.NoErr(err)

	markdown := buildRankingEvalBaselineArtifactManifestVerifyMarkdown(report)

	is.True(strings.Contains(markdown, "# Ranking Baseline Manifest Verification"))
	is.True(strings.Contains(markdown, "- Status: `passed`"))
	is.True(strings.Contains(markdown, "Artifacts: `4` total, `3` verified, `1` expected missing"))
	is.True(strings.Contains(markdown, "| `v0.62.0` | `json` | `retain` | `verified` |"))
	is.True(strings.Contains(markdown, "| `v0.62.0` | `markdown` | `retain` | `expected missing` |"))
}
func TestVerifyRankingEvalBaselineArtifactManifestDetectsHashDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "ranking-eval-v0.61.0.json")
	mdPath := filepath.Join(dir, "ranking-eval-v0.61.0.md")
	is.NoErr(os.WriteFile(jsonPath, []byte(`{"version":"0.61.0"}`), 0o644))
	is.NoErr(os.WriteFile(mdPath, []byte("# v0.61.0\n"), 0o644))
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	is.NoErr(os.WriteFile(jsonPath, []byte(`{"version":"0.61.0","changed":true}`), 0o644))

	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "artifact sha256 mismatch"))
}
func TestBuildRankingEvalBaselineArtifactManifestFailureAnnotations(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	jsonPath := filepath.Join(dir, "ranking-eval-v0.61.0.json")
	mdPath := filepath.Join(dir, "ranking-eval-v0.61.0.md")
	is.NoErr(os.WriteFile(jsonPath, []byte(`{"version":"0.61.0"}`), 0o644))
	is.NoErr(os.WriteFile(mdPath, []byte("# v0.61.0\n"), 0o644))
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	is.NoErr(os.WriteFile(jsonPath, []byte(`{"version":"0.61.0","changed":true}`), 0o644))
	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)
	is.True(err != nil)

	annotations := buildRankingEvalBaselineArtifactManifestFailureAnnotations(report)

	is.True(strings.Contains(annotations, "::error file="))
	is.True(strings.Contains(annotations, "title=Ranking baseline manifest verification"))
	is.True(strings.Contains(annotations, "artifact sha256 mismatch"))
	is.True(strings.Contains(annotations, "ranking-eval-v0.61.0.json"))
}
func TestBuildRankingEvalBaselineArtifactManifestFailureAnnotationsManifestError(t *testing.T) {
	is := is.New(t)
	report := rankingEvalBaselineArtifactManifestVerifyReport{
		ValidationErrors: []string{"unsupported manifest kind \"wrong:kind\""},
	}

	annotations := buildRankingEvalBaselineArtifactManifestFailureAnnotations(report)

	is.Equal(annotations, "::error title=Ranking baseline manifest verification::unsupported manifest kind \"wrong%3Akind\"\n")
}
func TestWriteRankingEvalBaselineArtifactManifestVerifyBundle(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)
	is.NoErr(err)
	bundleDir := filepath.Join(dir, "verification-bundle")

	is.NoErr(writeRankingEvalBaselineArtifactManifestVerifyBundle(bundleDir, report))

	jsonData, err := os.ReadFile(filepath.Join(bundleDir, "ranking-baseline-manifest-verification.json"))
	is.NoErr(err)
	is.True(strings.Contains(string(jsonData), `"ok": true`))
	markdownData, err := os.ReadFile(filepath.Join(bundleDir, "ranking-baseline-manifest-verification.md"))
	is.NoErr(err)
	is.True(strings.Contains(string(markdownData), "# Ranking Baseline Manifest Verification"))
	annotationsData, err := os.ReadFile(filepath.Join(bundleDir, "ranking-baseline-manifest-annotations.txt"))
	is.NoErr(err)
	is.Equal(string(annotationsData), "\n")
	indexData, err := os.ReadFile(filepath.Join(bundleDir, "ranking-baseline-manifest-verification-index.json"))
	is.NoErr(err)
	var index rankingEvalBaselineArtifactManifestVerifyBundleIndex
	is.NoErr(json.Unmarshal(indexData, &index))
	is.Equal(index.Kind, "contextdb.ranking.baseline.verification_bundle")
	is.Equal(index.SchemaVersion, 1)
	is.Equal(index.Status, "passed")
	is.True(index.OK)
	is.Equal(index.ManifestFile, manifestPath)
	is.Equal(len(index.Artifacts), 3)
	is.Equal(index.Artifacts[0].Kind, "json_report")
	is.True(strings.HasSuffix(index.Artifacts[0].Path, "ranking-baseline-manifest-verification.json"))
	is.True(index.Artifacts[0].Bytes > 0)
	is.True(index.Artifacts[0].SHA256 != "")
}
func TestVerifyRankingEvalBaselineArtifactManifestVerifyBundleIndex(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)
	is.NoErr(err)
	bundleDir := filepath.Join(dir, "verification-bundle")
	is.NoErr(writeRankingEvalBaselineArtifactManifestVerifyBundle(bundleDir, report))

	verifyReport, err := verifyRankingEvalBaselineArtifactManifestVerifyBundleIndex(filepath.Join(bundleDir, "ranking-baseline-manifest-verification-index.json"))

	is.NoErr(err)
	is.True(verifyReport.OK)
	is.Equal(verifyReport.Status, "passed")
	is.Equal(verifyReport.TotalArtifacts, 3)
	is.Equal(verifyReport.VerifiedArtifacts, 3)
}
func TestVerifyRankingEvalBaselineArtifactManifestVerifyBundleIndexDetectsArtifactDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)
	is.NoErr(err)
	bundleDir := filepath.Join(dir, "verification-bundle")
	is.NoErr(writeRankingEvalBaselineArtifactManifestVerifyBundle(bundleDir, report))
	is.NoErr(os.WriteFile(filepath.Join(bundleDir, "ranking-baseline-manifest-verification.md"), []byte("# changed\n"), 0o644))

	verifyReport, err := verifyRankingEvalBaselineArtifactManifestVerifyBundleIndex(filepath.Join(bundleDir, "ranking-baseline-manifest-verification-index.json"))

	is.True(err != nil)
	is.True(!verifyReport.OK)
	is.True(strings.Contains(strings.Join(verifyReport.ValidationErrors, "\n"), "artifact sha256 mismatch"))
}
func TestVerifyRankingEvalBaselineArtifactManifestVerifyBundleIndexDetectsJSONStatusDrift(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	files := map[string]string{
		"ranking-eval-v0.61.0.json": `{"version":"0.61.0"}`,
		"ranking-eval-v0.61.0.md":   "# v0.61.0\n",
	}
	for name, content := range files {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	}
	retention, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)
	manifest, err := buildRankingEvalBaselineArtifactManifest(retention, time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))
	is.NoErr(err)
	manifestPath := filepath.Join(dir, "ranking-baseline-manifest.json")
	is.NoErr(writeJSONFile(manifestPath, manifest))
	report, err := verifyRankingEvalBaselineArtifactManifest(manifestPath)
	is.NoErr(err)
	bundleDir := filepath.Join(dir, "verification-bundle")
	is.NoErr(writeRankingEvalBaselineArtifactManifestVerifyBundle(bundleDir, report))
	indexPath := filepath.Join(bundleDir, "ranking-baseline-manifest-verification-index.json")
	indexData, err := os.ReadFile(indexPath)
	is.NoErr(err)
	var index rankingEvalBaselineArtifactManifestVerifyBundleIndex
	is.NoErr(json.Unmarshal(indexData, &index))
	index.OK = false
	index.Status = "failed"
	is.NoErr(writeJSONFile(indexPath, index))

	verifyReport, err := verifyRankingEvalBaselineArtifactManifestVerifyBundleIndex(indexPath)

	is.True(err != nil)
	is.True(!verifyReport.OK)
	is.True(strings.Contains(strings.Join(verifyReport.ValidationErrors, "\n"), "does not match JSON report ok=true"))
}
func TestBuildRankingEvalBaselineDeleteScript(t *testing.T) {
	is := is.New(t)

	dir := t.TempDir()
	for _, name := range []string{
		"ranking-eval-v0.61.0.json",
		"ranking-eval-v0.61.0.md",
		"ranking-eval-v0.62.0.json",
		"ranking-eval-v0.62.0.md",
	} {
		is.NoErr(os.WriteFile(filepath.Join(dir, name), []byte("{}\n"), 0o644))
	}

	report, err := buildRankingEvalBaselineRetentionReport(dir, 1)
	is.NoErr(err)

	script := buildRankingEvalBaselineDeleteScript(report)

	is.True(strings.Contains(script, "#!/usr/bin/env bash"))
	is.True(strings.Contains(script, "contextdb eval ranking baseline retention"))
	is.True(strings.Contains(script, "rm -- '"+filepath.Join(dir, "ranking-eval-v0.61.0.json")+"'"))
	is.True(strings.Contains(script, "rm -- '"+filepath.Join(dir, "ranking-eval-v0.61.0.md")+"'"))
	is.True(!strings.Contains(script, "ranking-eval-v0.62.0.json"))
}
func TestBuildRankingEvalBaselineRetentionReportRejectsNegativeKeep(t *testing.T) {
	is := is.New(t)

	report, err := buildRankingEvalBaselineRetentionReport(t.TempDir(), -1)

	is.True(err != nil)
	is.True(!report.OK)
	is.True(strings.Contains(strings.Join(report.ValidationErrors, "\n"), "zero or positive"))
}
func copyRankingEvalSnapshotReport(report rankingEvalSnapshotReport) rankingEvalSnapshotReport {
	report.Queries = append([]rankingEvalSnapshotQuery(nil), report.Queries...)
	for i := range report.Queries {
		report.Queries[i].TopResults = append([]rankingEvalSnapshotResult(nil), report.Queries[i].TopResults...)
	}
	return report
}
