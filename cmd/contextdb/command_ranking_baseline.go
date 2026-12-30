package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

func writeRankingEvalBaselineArtifacts(dir string, report rankingEvalSnapshotReport) (rankingEvalBaselineArtifacts, error) {
	paths, err := rankingEvalBaselineArtifactPaths(dir, report.ContextDBVersion)
	if err != nil {
		return paths, err
	}
	if err := os.MkdirAll(paths.Dir, 0o755); err != nil {
		return paths, fmt.Errorf("create ranking eval baseline dir: %w", err)
	}
	if err := writeJSONFile(paths.JSONPath, report); err != nil {
		return paths, err
	}
	if err := writeTextFile(paths.MarkdownPath, buildRankingEvalMarkdown(report)); err != nil {
		return paths, err
	}
	return paths, nil
}

func rankingEvalBaselineArtifactPaths(dir, version string) (rankingEvalBaselineArtifacts, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return rankingEvalBaselineArtifacts{}, errors.New("baseline dir is required")
	}
	version = rankingEvalBaselineVersionLabel(version)
	return rankingEvalBaselineArtifacts{
		Version:      version,
		Dir:          dir,
		JSONPath:     filepath.Join(dir, "ranking-eval-"+version+".json"),
		MarkdownPath: filepath.Join(dir, "ranking-eval-"+version+".md"),
	}, nil
}

func buildRankingEvalBaselineRetentionReport(dir string, keep int) (rankingEvalBaselineRetentionReport, error) {
	dir = strings.TrimSpace(dir)
	report := rankingEvalBaselineRetentionReport{
		Dir:  dir,
		Keep: keep,
	}
	if dir == "" {
		report.ValidationErrors = append(report.ValidationErrors, "baseline retention dir is required")
		report.OK = false
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	if keep < 0 {
		report.ValidationErrors = append(report.ValidationErrors, "--baseline-retention-keep must be zero or positive")
		report.OK = false
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read ranking eval baseline dir: %v", err))
		report.OK = false
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	type artifactSet struct {
		version  rankingEvalBaselineVersion
		jsonPath string
		mdPath   string
	}
	artifacts := map[string]artifactSet{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "ranking-eval-") {
			continue
		}
		var kind string
		versionLabel := strings.TrimPrefix(name, "ranking-eval-")
		switch {
		case strings.HasSuffix(versionLabel, ".json"):
			kind = "json"
			versionLabel = strings.TrimSuffix(versionLabel, ".json")
		case strings.HasSuffix(versionLabel, ".md"):
			kind = "markdown"
			versionLabel = strings.TrimSuffix(versionLabel, ".md")
		default:
			continue
		}
		version, ok := parseRankingEvalBaselineVersion(versionLabel)
		if !ok {
			continue
		}
		normalized := rankingEvalBaselineVersionString(version)
		set := artifacts[normalized]
		set.version = version
		switch kind {
		case "json":
			set.jsonPath = filepath.Join(dir, name)
		case "markdown":
			set.mdPath = filepath.Join(dir, name)
		}
		artifacts[normalized] = set
	}
	sets := make([]artifactSet, 0, len(artifacts))
	for _, set := range artifacts {
		sets = append(sets, set)
	}
	sort.SliceStable(sets, func(i, j int) bool {
		return compareRankingEvalBaselineVersion(sets[i].version, sets[j].version) > 0
	})
	for i, set := range sets {
		item := rankingEvalBaselineRetentionItem{
			Version:      rankingEvalBaselineVersionString(set.version),
			Current:      i == 0,
			Status:       "pruneable",
			JSONPath:     set.jsonPath,
			MarkdownPath: set.mdPath,
		}
		if i < keep {
			item.Status = "retain"
			report.RetainedVersions++
		} else {
			report.PruneableVersions++
		}
		if item.JSONPath == "" {
			item.Missing = append(item.Missing, "json")
		}
		if item.MarkdownPath == "" {
			item.Missing = append(item.Missing, "markdown")
		}
		report.Baselines = append(report.Baselines, item)
	}
	report.TotalVersions = len(report.Baselines)
	report.DeleteCommands = buildRankingEvalBaselineDeleteCommands(report.Baselines)
	report.OK = true
	return report, nil
}

func buildRankingEvalBaselineArtifactManifest(report rankingEvalBaselineRetentionReport, generatedAt time.Time) (rankingEvalBaselineArtifactManifest, error) {
	if generatedAt.IsZero() {
		generatedAt = time.Now()
	}
	manifest := rankingEvalBaselineArtifactManifest{
		Kind:              "contextdb.ranking.baseline.artifact_manifest",
		SchemaVersion:     1,
		GeneratedAt:       generatedAt.UTC().Format(time.RFC3339),
		ContextDBVersion:  buildinfo.Version,
		Dir:               report.Dir,
		Keep:              report.Keep,
		TotalVersions:     report.TotalVersions,
		RetainedVersions:  report.RetainedVersions,
		PruneableVersions: report.PruneableVersions,
	}
	for _, baseline := range report.Baselines {
		for _, artifact := range []struct {
			kind string
			path string
		}{
			{kind: "json", path: baseline.JSONPath},
			{kind: "markdown", path: baseline.MarkdownPath},
		} {
			item := rankingEvalBaselineArtifactManifestItem{
				Version: baseline.Version,
				Status:  baseline.Status,
				Current: baseline.Current,
				Kind:    artifact.kind,
				Path:    artifact.path,
			}
			if strings.TrimSpace(artifact.path) == "" {
				item.Missing = true
				manifest.Artifacts = append(manifest.Artifacts, item)
				continue
			}
			info, err := os.Stat(artifact.path)
			if err != nil {
				if errors.Is(err, os.ErrNotExist) {
					item.Missing = true
					manifest.Artifacts = append(manifest.Artifacts, item)
					continue
				}
				return manifest, fmt.Errorf("stat ranking baseline artifact %s: %w", artifact.path, err)
			}
			if info.IsDir() {
				item.Missing = true
				manifest.Artifacts = append(manifest.Artifacts, item)
				continue
			}
			data, err := os.ReadFile(artifact.path)
			if err != nil {
				return manifest, fmt.Errorf("read ranking baseline artifact %s: %w", artifact.path, err)
			}
			sum := sha256.Sum256(data)
			item.Exists = true
			item.Bytes = int64(len(data))
			item.SHA256 = hex.EncodeToString(sum[:])
			manifest.Artifacts = append(manifest.Artifacts, item)
		}
	}
	return manifest, nil
}

func verifyRankingEvalBaselineArtifactManifest(manifestPath string) (rankingEvalBaselineArtifactManifestVerifyReport, error) {
	manifestPath = strings.TrimSpace(manifestPath)
	report := rankingEvalBaselineArtifactManifestVerifyReport{
		ManifestFile: manifestPath,
	}
	if manifestPath == "" {
		report.ValidationErrors = append(report.ValidationErrors, "--manifest is required")
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("read ranking baseline artifact manifest: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	var manifest rankingEvalBaselineArtifactManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("decode ranking baseline artifact manifest: %v", err))
		return report, errors.New(strings.Join(report.ValidationErrors, "; "))
	}
	report.ManifestKind = manifest.Kind
	report.ManifestGeneratedAt = manifest.GeneratedAt
	report.ContextDBVersion = manifest.ContextDBVersion
	report.TotalArtifacts = len(manifest.Artifacts)
	if manifest.Kind != "contextdb.ranking.baseline.artifact_manifest" {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported manifest kind %q", manifest.Kind))
	}
	if manifest.SchemaVersion != 1 {
		report.ValidationErrors = append(report.ValidationErrors, fmt.Sprintf("unsupported manifest schema_version %d", manifest.SchemaVersion))
	}
	for _, artifact := range manifest.Artifacts {
		item := rankingEvalBaselineArtifactManifestVerifyReportItem{
			Version:         artifact.Version,
			Status:          artifact.Status,
			Current:         artifact.Current,
			Kind:            artifact.Kind,
			Path:            artifact.Path,
			ExpectedMissing: artifact.Missing,
			ExpectedBytes:   artifact.Bytes,
			ExpectedSHA256:  artifact.SHA256,
		}
		path := strings.TrimSpace(artifact.Path)
		if artifact.Missing {
			report.MissingArtifacts++
			if path == "" {
				report.ArtifactVerifications = append(report.ArtifactVerifications, item)
				continue
			}
			info, statErr := os.Stat(path)
			switch {
			case statErr == nil && !info.IsDir():
				item.Exists = true
				item.ActualBytes = info.Size()
				msg := "artifact exists but manifest marks it missing"
				item.ValidationErrors = append(item.ValidationErrors, msg)
				report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, msg))
			case statErr == nil && info.IsDir():
				msg := "artifact path is a directory but manifest marks it missing"
				item.ValidationErrors = append(item.ValidationErrors, msg)
				report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, msg))
			case statErr != nil && !errors.Is(statErr, os.ErrNotExist):
				msg := fmt.Sprintf("stat artifact: %v", statErr)
				item.ValidationErrors = append(item.ValidationErrors, msg)
				report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, msg))
			}
			report.ArtifactVerifications = append(report.ArtifactVerifications, item)
			continue
		}
		if path == "" {
			item.ValidationErrors = append(item.ValidationErrors, "artifact path is empty")
			report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, "artifact path is empty"))
			report.ArtifactVerifications = append(report.ArtifactVerifications, item)
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("stat artifact: %v", err))
			report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, item.ValidationErrors[len(item.ValidationErrors)-1]))
			report.ArtifactVerifications = append(report.ArtifactVerifications, item)
			continue
		}
		if info.IsDir() {
			item.ValidationErrors = append(item.ValidationErrors, "artifact path is a directory")
			report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, "artifact path is a directory"))
			report.ArtifactVerifications = append(report.ArtifactVerifications, item)
			continue
		}
		content, err := os.ReadFile(path)
		if err != nil {
			item.ValidationErrors = append(item.ValidationErrors, fmt.Sprintf("read artifact: %v", err))
			report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, item.ValidationErrors[len(item.ValidationErrors)-1]))
			report.ArtifactVerifications = append(report.ArtifactVerifications, item)
			continue
		}
		sum := sha256.Sum256(content)
		item.Exists = true
		item.ActualBytes = int64(len(content))
		item.ActualSHA256 = hex.EncodeToString(sum[:])
		if artifact.Bytes != item.ActualBytes {
			msg := fmt.Sprintf("artifact byte size mismatch: expected %d got %d", artifact.Bytes, item.ActualBytes)
			item.ValidationErrors = append(item.ValidationErrors, msg)
			report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, msg))
		}
		if !strings.EqualFold(strings.TrimSpace(artifact.SHA256), item.ActualSHA256) {
			msg := "artifact sha256 mismatch"
			item.ValidationErrors = append(item.ValidationErrors, msg)
			report.ValidationErrors = append(report.ValidationErrors, artifactManifestValidationPrefix(item, msg))
		}
		if len(item.ValidationErrors) == 0 {
			report.VerifiedArtifacts++
		}
		report.ArtifactVerifications = append(report.ArtifactVerifications, item)
	}
	report.OK = len(report.ValidationErrors) == 0
	if !report.OK {
		return report, fmt.Errorf("ranking baseline artifact manifest verification failed: %s", strings.Join(report.ValidationErrors, "; "))
	}
	return report, nil
}

func buildRankingEvalBaselineArtifactManifestVerifyMarkdown(report rankingEvalBaselineArtifactManifestVerifyReport) string {
	var b strings.Builder
	b.WriteString("# Ranking Baseline Manifest Verification\n\n")
	status := "passed"
	if !report.OK {
		status = "failed"
	}
	fmt.Fprintf(&b, "- Status: `%s`\n", status)
	fmt.Fprintf(&b, "- Manifest: `%s`\n", markdownInline(report.ManifestFile))
	if strings.TrimSpace(report.ManifestGeneratedAt) != "" {
		fmt.Fprintf(&b, "- Generated at: `%s`\n", markdownInline(report.ManifestGeneratedAt))
	}
	if strings.TrimSpace(report.ContextDBVersion) != "" {
		fmt.Fprintf(&b, "- contextdb: `%s`\n", markdownInline(report.ContextDBVersion))
	}
	fmt.Fprintf(&b, "- Artifacts: `%d` total, `%d` verified, `%d` expected missing\n\n", report.TotalArtifacts, report.VerifiedArtifacts, report.MissingArtifacts)
	if len(report.ValidationErrors) > 0 {
		b.WriteString("## Validation Errors\n\n")
		for _, err := range report.ValidationErrors {
			fmt.Fprintf(&b, "- %s\n", markdownInline(err))
		}
		b.WriteByte('\n')
	}
	b.WriteString("## Artifact Summary\n\n")
	b.WriteString("| Version | Kind | Status | Result | Bytes |\n")
	b.WriteString("|:--------|:-----|:-------|:-------|------:|\n")
	for _, item := range report.ArtifactVerifications {
		result := "verified"
		switch {
		case len(item.ValidationErrors) > 0:
			result = "failed"
		case item.ExpectedMissing:
			result = "expected missing"
		case !item.Exists:
			result = "missing"
		}
		bytes := item.ActualBytes
		if bytes == 0 {
			bytes = item.ExpectedBytes
		}
		fmt.Fprintf(&b, "| `%s` | `%s` | `%s` | `%s` | %d |\n",
			markdownInline(item.Version),
			markdownInline(item.Kind),
			markdownInline(item.Status),
			markdownInline(result),
			bytes)
	}
	return b.String()
}

func buildRankingEvalBaselineArtifactManifestFailureAnnotations(report rankingEvalBaselineArtifactManifestVerifyReport) string {
	if report.OK && len(report.ValidationErrors) == 0 {
		return ""
	}
	var b strings.Builder
	itemFailures := 0
	for _, item := range report.ArtifactVerifications {
		for _, validationErr := range item.ValidationErrors {
			itemFailures++
			fmt.Fprintf(&b, "::error file=%s,title=%s::%s\n",
				ciAnnotationEscape(item.Path),
				ciAnnotationEscape("Ranking baseline manifest verification"),
				ciAnnotationEscape(artifactManifestValidationPrefix(item, validationErr)))
		}
	}
	if itemFailures == 0 {
		for _, validationErr := range report.ValidationErrors {
			fmt.Fprintf(&b, "::error title=%s::%s\n",
				ciAnnotationEscape("Ranking baseline manifest verification"),
				ciAnnotationEscape(validationErr))
		}
	}
	return b.String()
}

func buildRankingEvalBaselineDeleteCommands(baselines []rankingEvalBaselineRetentionItem) []string {
	seen := map[string]bool{}
	var paths []string
	for _, baseline := range baselines {
		if baseline.Status != "pruneable" {
			continue
		}
		for _, path := range []string{baseline.JSONPath, baseline.MarkdownPath} {
			path = strings.TrimSpace(path)
			if path == "" || seen[path] {
				continue
			}
			if info, err := os.Stat(path); err == nil && !info.IsDir() {
				seen[path] = true
				paths = append(paths, path)
			}
		}
	}
	sort.Strings(paths)
	commands := make([]string, 0, len(paths))
	for _, path := range paths {
		commands = append(commands, "rm -- "+shellQuote(path))
	}
	return commands
}

func buildRankingEvalBaselineDeleteScript(report rankingEvalBaselineRetentionReport) string {
	var b strings.Builder
	b.WriteString("#!/usr/bin/env bash\n")
	b.WriteString("set -euo pipefail\n")
	b.WriteString("# Dry-run deletion plan generated by contextdb eval ranking baseline retention.\n")
	b.WriteString("# Review every path before running these commands.\n")
	if len(report.DeleteCommands) == 0 {
		b.WriteString("# No pruneable ranking eval baseline artifacts were found.\n")
		return b.String()
	}
	for _, command := range report.DeleteCommands {
		b.WriteString(command)
		b.WriteByte('\n')
	}
	return b.String()
}

func resolveRankingEvalBaselineComparePath(dir, currentVersion string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return "", errors.New("compare baseline dir is required")
	}
	current, ok := parseRankingEvalBaselineVersion(rankingEvalBaselineVersionLabel(currentVersion))
	if !ok {
		return "", fmt.Errorf("current version %q is not a semantic version", currentVersion)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read ranking eval baseline dir: %w", err)
	}
	var candidates []rankingEvalBaselineVersion
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, "ranking-eval-") || !strings.HasSuffix(name, ".json") {
			continue
		}
		versionLabel := strings.TrimSuffix(strings.TrimPrefix(name, "ranking-eval-"), ".json")
		version, ok := parseRankingEvalBaselineVersion(versionLabel)
		if !ok || compareRankingEvalBaselineVersion(version, current) >= 0 {
			continue
		}
		version.Path = filepath.Join(dir, name)
		candidates = append(candidates, version)
	}
	if len(candidates) == 0 {
		return "", fmt.Errorf("no previous ranking eval baseline found in %s", dir)
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return compareRankingEvalBaselineVersion(candidates[i], candidates[j]) > 0
	})
	return candidates[0].Path, nil
}

func rankingEvalBaselineVersionLabel(version string) string {
	version = strings.TrimSpace(version)
	if version == "" {
		version = buildinfo.Version
	}
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return version
}

func parseRankingEvalBaselineVersion(version string) (rankingEvalBaselineVersion, bool) {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return rankingEvalBaselineVersion{}, false
	}
	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return rankingEvalBaselineVersion{}, false
	}
	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return rankingEvalBaselineVersion{}, false
	}
	patch, err := strconv.Atoi(parts[2])
	if err != nil {
		return rankingEvalBaselineVersion{}, false
	}
	return rankingEvalBaselineVersion{Major: major, Minor: minor, Patch: patch}, true
}

func rankingEvalBaselineVersionString(version rankingEvalBaselineVersion) string {
	return fmt.Sprintf("v%d.%d.%d", version.Major, version.Minor, version.Patch)
}

func compareRankingEvalBaselineVersion(left, right rankingEvalBaselineVersion) int {
	if left.Major != right.Major {
		return left.Major - right.Major
	}
	if left.Minor != right.Minor {
		return left.Minor - right.Minor
	}
	return left.Patch - right.Patch
}
