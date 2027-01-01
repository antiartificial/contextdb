package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/antiartificial/contextdb/internal/evalcorpus"
)

func runEvalCorpus(args []string) {
	fs := flag.NewFlagSet("contextdb eval corpus", flag.ExitOnError)
	inPath := fs.String("in", "", "path to LongMemEval-S / LoCoMo JSONL dataset file")
	datasetPath := fs.String("dataset", "", "alias for --in (path to JSONL dataset file)")
	jsonOut := fs.String("json-out", "", "optional path to write JSON evaluation report")
	outPath := fs.String("out", "", "alias for --json-out")
	mdOut := fs.String("markdown-out", "", "optional path to write Markdown summary table")
	topK := fs.Int("top-k", 0, "optional retrieval top-k override applied to dataset cases")
	minTop1 := fs.Float64("min-top1", 0, "optional minimum Top-1 accuracy gate (0..1)")
	_ = fs.Parse(args)

	targetIn := strings.TrimSpace(*inPath)
	if targetIn == "" {
		targetIn = strings.TrimSpace(*datasetPath)
	}
	if targetIn == "" {
		fmt.Fprintln(os.Stderr, "contextdb eval corpus: --in <dataset.jsonl> is required")
		os.Exit(2)
	}
	targetJSONOut := strings.TrimSpace(*jsonOut)
	if targetJSONOut == "" {
		targetJSONOut = strings.TrimSpace(*outPath)
	}
	fh, err := os.Open(targetIn)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb eval corpus: open %s: %v\n", targetIn, err)
		os.Exit(1)
	}
	defer fh.Close()

	cases, err := evalcorpus.LoadJSONL(fh)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb eval corpus: parse jsonl: %v\n", err)
		os.Exit(1)
	}
	if *topK > 0 {
		for i := range cases {
			cases[i].TopK = *topK
		}
	}
	report, err := evalcorpus.Evaluate(context.Background(), cases, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb eval corpus: evaluate: %v\n", err)
		os.Exit(1)
	}
	md := report.RenderMarkdown()
	fmt.Print(md)

	if targetJSONOut != "" {
		raw, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(targetJSONOut, append(raw, '\n'), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval corpus: write json: %v\n", err)
			os.Exit(1)
		}
	}
	if strings.TrimSpace(*mdOut) != "" {
		if err := os.WriteFile(*mdOut, []byte(md), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb eval corpus: write markdown: %v\n", err)
			os.Exit(1)
		}
	}
	if *minTop1 > 0 && report.Top1Accuracy < *minTop1 {
		fmt.Fprintf(os.Stderr, "contextdb eval corpus: top-1 %.3f below gate %.3f\n", report.Top1Accuracy, *minTop1)
		os.Exit(1)
	}
}
