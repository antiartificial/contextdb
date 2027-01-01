package main

import (
	"context"
	"flag"
	"fmt"
	"github.com/antiartificial/contextdb/internal/buildinfo"
	"os"
	"strings"
	"time"
)

func runEval(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb eval: expected ranking or corpus")
		os.Exit(2)
	}
	switch args[0] {
	case "ranking":
		runEvalRanking(args[1:])
	case "corpus":
		runEvalCorpus(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb eval: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runEvalRanking(args []string) {
	if len(args) > 0 && args[0] == "baseline" {
		runEvalRankingBaseline(args[1:])
		return
	}
	fs := flag.NewFlagSet("contextdb eval ranking", flag.ExitOnError)
	outPath := fs.String("out", "", "JSON ranking eval snapshot to write")
	markdownOutPath := fs.String("markdown-out", "", "Markdown ranking eval recap to write")
	comparePath := fs.String("compare", "", "previous JSON ranking eval snapshot to compare")
	baselineDir := fs.String("baseline-dir", "", "directory for versioned ranking eval baseline artifacts")
	compareBaselineDir := fs.String("compare-baseline-dir", "", "directory containing previous versioned ranking eval baselines")
	baselineRetentionDir := fs.String("baseline-retention-dir", "", "directory containing versioned ranking eval baselines to inspect")
	baselineRetentionKeep := fs.Int("baseline-retention-keep", 5, "number of newest ranking eval baseline versions to retain")
	emitDeleteScript := fs.Bool("emit-delete-script", false, "print a shell script for pruneable ranking eval baselines without deleting files")
	baselineManifestOut := fs.String("baseline-manifest-out", "", "write a JSON manifest for ranking eval baseline artifacts")
	diffOutPath := fs.String("diff-out", "", "JSON ranking eval diff to write")
	diffMarkdownOutPath := fs.String("diff-markdown-out", "", "Markdown ranking eval diff to write")
	reportOut := fs.Bool("report", false, "print the JSON ranking eval snapshot")
	markdownReportOut := fs.Bool("markdown", false, "print the Markdown ranking eval recap")
	diffReportOut := fs.Bool("diff-report", false, "print the JSON ranking eval diff")
	diffMarkdownReportOut := fs.Bool("diff-markdown", false, "print the Markdown ranking eval diff")
	topK := fs.Int("top-k", 5, "number of ranked results to include per query")
	_ = fs.Parse(args)

	if strings.TrimSpace(*baselineRetentionDir) != "" {
		report, err := buildRankingEvalBaselineRetentionReport(*baselineRetentionDir, *baselineRetentionKeep)
		if err == nil && strings.TrimSpace(*baselineManifestOut) != "" {
			manifest, manifestErr := buildRankingEvalBaselineArtifactManifest(report, time.Now())
			if manifestErr != nil {
				err = manifestErr
			} else if writeErr := writeJSONFile(*baselineManifestOut, manifest); writeErr != nil {
				err = writeErr
			}
		}
		if *emitDeleteScript {
			fmt.Print(buildRankingEvalBaselineDeleteScript(report))
		} else {
			writeIndentedJSON(report)
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
			os.Exit(1)
		}
		return
	}

	report, err := buildRankingEvalSnapshotReport(context.Background(), rankingEvalSnapshotOptions{
		TopK:        *topK,
		GeneratedAt: time.Now(),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
		os.Exit(1)
	}
	if strings.TrimSpace(*outPath) != "" {
		if err := writeJSONFile(*outPath, report); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
			os.Exit(1)
		}
	}
	if strings.TrimSpace(*markdownOutPath) != "" {
		if err := writeTextFile(*markdownOutPath, buildRankingEvalMarkdown(report)); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
			os.Exit(1)
		}
	}
	if strings.TrimSpace(*baselineDir) != "" {
		if _, err := writeRankingEvalBaselineArtifacts(*baselineDir, report); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
			os.Exit(1)
		}
	}
	if *markdownReportOut {
		fmt.Print(buildRankingEvalMarkdown(report))
	}

	resolvedComparePath := strings.TrimSpace(*comparePath)
	resolvedCompareBaselineDir := strings.TrimSpace(*compareBaselineDir)
	if resolvedComparePath != "" && resolvedCompareBaselineDir != "" {
		fmt.Fprintln(os.Stderr, "contextdb eval ranking: --compare and --compare-baseline-dir are mutually exclusive")
		os.Exit(2)
	}
	if resolvedComparePath == "" && resolvedCompareBaselineDir != "" {
		resolved, err := resolveRankingEvalBaselineComparePath(resolvedCompareBaselineDir, buildinfo.Version)
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
			os.Exit(1)
		}
		resolvedComparePath = resolved
	}
	diffRequested := resolvedComparePath != ""
	if diffRequested {
		previous, err := readRankingEvalSnapshotReport(resolvedComparePath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
			os.Exit(1)
		}
		diff := buildRankingEvalDiffReport(previous, report)
		if strings.TrimSpace(*diffOutPath) != "" {
			if err := writeJSONFile(*diffOutPath, diff); err != nil {
				fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
				os.Exit(1)
			}
		}
		if strings.TrimSpace(*diffMarkdownOutPath) != "" {
			if err := writeTextFile(*diffMarkdownOutPath, buildRankingEvalDiffMarkdown(diff)); err != nil {
				fmt.Fprintf(os.Stderr, "contextdb eval ranking: %v\n", err)
				os.Exit(1)
			}
		}
		if *diffMarkdownReportOut {
			fmt.Print(buildRankingEvalDiffMarkdown(diff))
		}
		if *diffReportOut || (strings.TrimSpace(*outPath) == "" && !*reportOut && strings.TrimSpace(*markdownOutPath) == "" && strings.TrimSpace(*baselineDir) == "" && !*markdownReportOut && strings.TrimSpace(*diffOutPath) == "" && strings.TrimSpace(*diffMarkdownOutPath) == "" && !*diffMarkdownReportOut) {
			writeIndentedJSON(diff)
		}
	}
	if *reportOut || (!diffRequested && strings.TrimSpace(*outPath) == "" && strings.TrimSpace(*markdownOutPath) == "" && strings.TrimSpace(*baselineDir) == "" && !*markdownReportOut) {
		writeIndentedJSON(report)
	}
}

func runEvalRankingBaseline(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb eval ranking baseline: expected manifest")
		os.Exit(2)
	}
	switch args[0] {
	case "manifest":
		runEvalRankingBaselineManifest(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb eval ranking baseline: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runEvalRankingBaselineManifest(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb eval ranking baseline manifest: expected verify")
		os.Exit(2)
	}
	switch args[0] {
	case "verify":
		runEvalRankingBaselineManifestVerify(args[1:])
	case "bundle":
		runEvalRankingBaselineManifestBundle(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb eval ranking baseline manifest: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runEvalRankingBaselineManifestVerify(args []string) {
	fs := flag.NewFlagSet("contextdb eval ranking baseline manifest verify", flag.ExitOnError)
	manifestPath := fs.String("manifest", "", "JSON ranking baseline artifact manifest to verify")
	reportOut := fs.Bool("report", false, "print a JSON ranking baseline manifest verification report")
	markdownOut := fs.Bool("markdown", false, "print a Markdown ranking baseline manifest verification summary")
	markdownOutPath := fs.String("markdown-out", "", "Markdown ranking baseline manifest verification summary to write")
	annotationsOut := fs.Bool("annotations", false, "print CI annotation lines for ranking baseline manifest verification failures")
	annotationsOutPath := fs.String("annotations-out", "", "CI annotation lines for ranking baseline manifest verification failures to write")
	bundleDir := fs.String("bundle-dir", "", "directory for JSON, Markdown, and annotation verification artifacts")
	_ = fs.Parse(args)

	report, err := verifyRankingEvalBaselineArtifactManifest(*manifestPath)
	if strings.TrimSpace(*bundleDir) != "" {
		if writeErr := writeRankingEvalBaselineArtifactManifestVerifyBundle(*bundleDir, report); writeErr != nil && err == nil {
			err = writeErr
		}
	}
	if strings.TrimSpace(*markdownOutPath) != "" {
		if writeErr := writeTextFile(*markdownOutPath, buildRankingEvalBaselineArtifactManifestVerifyMarkdown(report)); writeErr != nil && err == nil {
			err = writeErr
		}
	}
	if strings.TrimSpace(*annotationsOutPath) != "" {
		if writeErr := writeTextFile(*annotationsOutPath, buildRankingEvalBaselineArtifactManifestFailureAnnotations(report)); writeErr != nil && err == nil {
			err = writeErr
		}
	}
	if *markdownOut {
		fmt.Print(buildRankingEvalBaselineArtifactManifestVerifyMarkdown(report))
	}
	if *annotationsOut {
		annotations := buildRankingEvalBaselineArtifactManifestFailureAnnotations(report)
		if strings.TrimSpace(annotations) == "" {
			fmt.Fprintln(os.Stdout, "ok")
		} else {
			fmt.Print(annotations)
		}
	}
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb eval ranking baseline manifest verify: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut && !*markdownOut && strings.TrimSpace(*markdownOutPath) == "" && !*annotationsOut && strings.TrimSpace(*annotationsOutPath) == "" && strings.TrimSpace(*bundleDir) == "" {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runEvalRankingBaselineManifestBundle(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb eval ranking baseline manifest bundle: expected verify")
		os.Exit(2)
	}
	switch args[0] {
	case "verify":
		runEvalRankingBaselineManifestBundleVerify(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb eval ranking baseline manifest bundle: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runEvalRankingBaselineManifestBundleVerify(args []string) {
	fs := flag.NewFlagSet("contextdb eval ranking baseline manifest bundle verify", flag.ExitOnError)
	indexPath := fs.String("index", "", "ranking baseline verification bundle index JSON to verify")
	reportOut := fs.Bool("report", false, "print a JSON ranking baseline verification bundle report")
	_ = fs.Parse(args)

	report, err := verifyRankingEvalBaselineArtifactManifestVerifyBundleIndex(*indexPath)
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb eval ranking baseline manifest bundle verify: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, "ok")
	}
}
