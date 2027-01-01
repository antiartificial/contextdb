package main

import (
	"context"
	"flag"
	"fmt"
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
	fs := flag.NewFlagSet("contextdb eval ranking", flag.ExitOnError)
	outPath := fs.String("out", "", "JSON ranking eval snapshot to write")
	markdownOutPath := fs.String("markdown-out", "", "Markdown ranking eval recap to write")
	comparePath := fs.String("compare", "", "previous JSON ranking eval snapshot to compare")
	diffOutPath := fs.String("diff-out", "", "JSON ranking eval diff to write")
	diffMarkdownOutPath := fs.String("diff-markdown-out", "", "Markdown ranking eval diff to write")
	reportOut := fs.Bool("report", false, "print the JSON ranking eval snapshot")
	markdownReportOut := fs.Bool("markdown", false, "print the Markdown ranking eval recap")
	diffReportOut := fs.Bool("diff-report", false, "print the JSON ranking eval diff")
	diffMarkdownReportOut := fs.Bool("diff-markdown", false, "print the Markdown ranking eval diff")
	topK := fs.Int("top-k", 5, "number of ranked results to include per query")
	_ = fs.Parse(args)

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
	if *markdownReportOut {
		fmt.Print(buildRankingEvalMarkdown(report))
	}

	resolvedComparePath := strings.TrimSpace(*comparePath)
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
		if *diffReportOut || (strings.TrimSpace(*outPath) == "" && !*reportOut && strings.TrimSpace(*markdownOutPath) == "" && !*markdownReportOut && strings.TrimSpace(*diffOutPath) == "" && strings.TrimSpace(*diffMarkdownOutPath) == "" && !*diffMarkdownReportOut) {
			writeIndentedJSON(diff)
		}
	}
	if *reportOut || (!diffRequested && strings.TrimSpace(*outPath) == "" && strings.TrimSpace(*markdownOutPath) == "" && !*markdownReportOut) {
		writeIndentedJSON(report)
	}
}
