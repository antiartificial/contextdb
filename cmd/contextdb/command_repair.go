package main

import (
	"context"
	"flag"
	"fmt"
	"os"
)

func runRepair(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb repair: expected vector-index")
		os.Exit(2)
	}
	switch args[0] {
	case "vector-index":
		runRepairVectorIndex(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb repair: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runRepairVectorIndex(args []string) {
	fs := flag.NewFlagSet("contextdb repair vector-index", flag.ExitOnError)
	namespace := fs.String("namespace", "default", "namespace to scan for vector index repair candidates")
	sampleLimit := fs.Int("sample", 100, "maximum valid graph nodes to scan")
	execute := fs.Bool("execute", false, "write rebuilt vector index entries for candidates")
	reportOut := fs.Bool("report", false, "print the JSON repair report")
	_ = fs.Parse(args)

	db := openSnapshotDB()
	defer db.Close()
	graph, vecs, _, _ := db.Stores()
	report, err := buildVectorIndexRepairReport(context.Background(), graph, vecs, *namespace, *sampleLimit, *execute)
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb repair vector-index: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, "ok")
	}
}
