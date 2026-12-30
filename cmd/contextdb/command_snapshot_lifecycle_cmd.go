package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func runSnapshotLifecycle(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb snapshot lifecycle: expected verify, retention, or index")
		os.Exit(2)
	}
	switch args[0] {
	case "verify":
		runSnapshotLifecycleVerify(args[1:])
	case "retention":
		runSnapshotLifecycleRetention(args[1:])
	case "index":
		runSnapshotLifecycleIndex(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runSnapshotLifecycleVerify(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle verify", flag.ExitOnError)
	summaryPath := fs.String("summary", "", "JSON lifecycle summary to verify")
	reportOut := fs.Bool("report", false, "print a JSON lifecycle verification report")
	_ = fs.Parse(args)

	report, err := verifySnapshotLifecycleSummary(*summaryPath)
	if err != nil {
		if *reportOut && (report.Summary != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle verify: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotLifecycleIndex(args []string) {
	if len(args) > 0 && args[0] == "diff" {
		runSnapshotLifecycleIndexDiff(args[1:])
		return
	}
	if len(args) > 0 && args[0] == "publish" {
		runSnapshotLifecycleIndexPublish(args[1:])
		return
	}
	if len(args) > 0 && args[0] == "verify" {
		runSnapshotLifecycleIndexVerify(args[1:])
		return
	}
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index", flag.ExitOnError)
	dir := fs.String("dir", "", "directory containing lifecycle summary files")
	namespace := fs.String("namespace", "", "optional namespace filter")
	keep := fs.Int("keep", 14, "number of newest lifecycle bundles to mark as kept")
	outPath := fs.String("out", "", "JSON index file to write, defaults to contextdb-backups.index.json in --dir")
	reportOut := fs.Bool("report", false, "print the JSON lifecycle index")
	_ = fs.Parse(args)

	index, err := writeSnapshotLifecycleIndex(*outPath, snapshotLifecycleIndexOptions{
		Dir:       *dir,
		Namespace: *namespace,
		Keep:      *keep,
		CreatedAt: time.Now(),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(index)
	} else {
		fmt.Fprintln(os.Stdout, index.IndexFile)
	}
}

func runSnapshotLifecycleIndexPublish(args []string) {
	if len(args) > 0 && args[0] == "receipt" {
		runSnapshotLifecycleIndexPublishReceipt(args[1:])
		return
	}
	if len(args) > 0 && args[0] == "drift" {
		runSnapshotLifecycleIndexPublishDrift(args[1:])
		return
	}
	if len(args) > 0 && args[0] == "freshness" {
		runSnapshotLifecycleIndexPublishFreshness(args[1:])
		return
	}
	if len(args) > 0 && args[0] == "closure-bundle" {
		runSnapshotLifecycleIndexPublishClosureBundle(args[1:])
		return
	}
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index publish", flag.ExitOnError)
	inPath := fs.String("in", "", "JSON lifecycle index to publish")
	publishURL := fs.String("publish-url", os.Getenv("CONTEXTDB_LIFECYCLE_INDEX_PUBLISH_URL"), "backup index metadata publish endpoint")
	method := fs.String("method", getenv("CONTEXTDB_LIFECYCLE_INDEX_PUBLISH_METHOD", http.MethodPost), "HTTP method for publishing")
	token := fs.String("token", os.Getenv("CONTEXTDB_PUBLISH_TOKEN"), "optional bearer token for the publish endpoint")
	dryRunFlag := fs.Bool("dry-run", true, "validate and print the publish plan without sending it")
	execute := fs.Bool("execute", false, "send the backup index metadata to --publish-url")
	receiptOut := fs.String("receipt-out", "", "write a JSON publish receipt after successful --execute")
	reportOut := fs.Bool("report", false, "print a JSON backup index publish report")
	timeout := fs.Duration("timeout", 5*time.Second, "publish request timeout")
	_ = fs.Parse(args)

	dryRun := *dryRunFlag && !*execute
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	report, err := buildSnapshotLifecycleIndexPublishReport(ctx, http.DefaultClient, *inPath, snapshotLifecycleIndexPublishOptions{
		PublishURL: *publishURL,
		Method:     *method,
		Token:      *token,
		DryRun:     dryRun,
		ReceiptOut: *receiptOut,
	})
	if err != nil {
		if *reportOut && (report.IndexFile != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else if report.DryRun {
		fmt.Fprintln(os.Stdout, "dry-run ok")
	} else {
		fmt.Fprintln(os.Stdout, "published")
	}
}

func runSnapshotLifecycleIndexPublishClosureBundle(args []string) {
	if len(args) > 0 && args[0] == "verify" {
		runSnapshotLifecycleIndexPublishClosureBundleVerify(args[1:])
		return
	}
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index publish closure-bundle", flag.ExitOnError)
	dir := fs.String("dir", "", "published backup repair closure bundle directory")
	outPath := fs.String("out", "", "write the JSON closure bundle manifest, defaults to closure-manifest.json in --dir")
	reportOut := fs.Bool("report", false, "print the JSON closure bundle manifest")
	_ = fs.Parse(args)

	manifestOut := strings.TrimSpace(*outPath)
	if manifestOut == "" && strings.TrimSpace(*dir) != "" {
		manifestOut = filepath.Join(strings.TrimSpace(*dir), "closure-manifest.json")
	}
	manifest, err := buildPublishedBackupRepairClosureBundleManifest(*dir, time.Now())
	if manifestOut != "" {
		manifest.ManifestFile = manifestOut
		if writeErr := writeJSONFile(manifestOut, manifest); writeErr != nil && err == nil {
			err = fmt.Errorf("write closure bundle manifest: %w", writeErr)
		}
	}
	if *reportOut || err != nil {
		writeIndentedJSON(manifest)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish closure-bundle: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, manifestOut)
	}
}

func runSnapshotLifecycleIndexPublishClosureBundleVerify(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index publish closure-bundle verify", flag.ExitOnError)
	manifestPath := fs.String("manifest", "", "JSON closure bundle manifest to verify")
	dir := fs.String("dir", "", "override bundle directory when verifying a moved bundle")
	reportOut := fs.Bool("report", false, "print a JSON closure bundle verification report")
	_ = fs.Parse(args)

	report, err := verifyPublishedBackupRepairClosureBundleManifest(*manifestPath, *dir)
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish closure-bundle verify: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotLifecycleIndexPublishReceipt(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb snapshot lifecycle index publish receipt: expected verify")
		os.Exit(2)
	}
	switch args[0] {
	case "verify":
		runSnapshotLifecycleIndexPublishReceiptVerify(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish receipt: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runSnapshotLifecycleIndexPublishReceiptVerify(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index publish receipt verify", flag.ExitOnError)
	receiptPath := fs.String("receipt", "", "JSON lifecycle index publish receipt to verify")
	inPath := fs.String("in", "", "JSON lifecycle index to compare against the receipt")
	reportOut := fs.Bool("report", false, "print a JSON lifecycle index publish receipt verification report")
	_ = fs.Parse(args)

	report, err := verifySnapshotLifecycleIndexPublishReceipt(*receiptPath, *inPath)
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish receipt verify: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotLifecycleIndexPublishDrift(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index publish drift", flag.ExitOnError)
	inPath := fs.String("in", "", "local JSON lifecycle index to compare")
	publishedURL := fs.String("published-url", os.Getenv("CONTEXTDB_LIFECYCLE_INDEX_PUBLISHED_URL"), "published backup index metadata URL")
	method := fs.String("method", getenv("CONTEXTDB_LIFECYCLE_INDEX_PUBLISHED_METHOD", http.MethodGet), "HTTP method for fetching published metadata")
	token := fs.String("token", os.Getenv("CONTEXTDB_PUBLISH_TOKEN"), "optional bearer token for the published metadata endpoint")
	reportOut := fs.Bool("report", false, "print a JSON backup index publish drift report")
	timeout := fs.Duration("timeout", 5*time.Second, "published metadata request timeout")
	_ = fs.Parse(args)

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	report, err := buildSnapshotLifecycleIndexPublishDriftReport(ctx, http.DefaultClient, *inPath, snapshotLifecycleIndexPublishDriftOptions{
		PublishedURL: *publishedURL,
		Method:       *method,
		Token:        *token,
	})
	if err != nil {
		if *reportOut && (report.IndexFile != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish drift: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else if report.Drift {
		fmt.Fprintln(os.Stdout, "drift detected")
	} else {
		fmt.Fprintln(os.Stdout, "no drift")
	}
}

func runSnapshotLifecycleIndexPublishFreshness(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index publish freshness", flag.ExitOnError)
	publishedURL := fs.String("published-url", os.Getenv("CONTEXTDB_LIFECYCLE_INDEX_PUBLISHED_URL"), "published backup index metadata URL")
	method := fs.String("method", getenv("CONTEXTDB_LIFECYCLE_INDEX_PUBLISHED_METHOD", http.MethodGet), "HTTP method for fetching published metadata")
	token := fs.String("token", os.Getenv("CONTEXTDB_PUBLISH_TOKEN"), "optional bearer token for the published metadata endpoint")
	maxAge := fs.Duration("max-age", 24*time.Hour, "maximum acceptable age for published generated_at")
	reportOut := fs.Bool("report", false, "print a JSON backup index publish freshness report")
	timeout := fs.Duration("timeout", 5*time.Second, "published metadata request timeout")
	_ = fs.Parse(args)

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	report, err := buildSnapshotLifecycleIndexPublishFreshnessReport(ctx, http.DefaultClient, snapshotLifecycleIndexPublishFreshnessOptions{
		PublishedURL: *publishedURL,
		Method:       *method,
		Token:        *token,
		MaxAge:       *maxAge,
		Now:          time.Now(),
	})
	if err != nil {
		if *reportOut && (report.PublishedURL != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index publish freshness: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else if report.Fresh {
		fmt.Fprintln(os.Stdout, "fresh")
	} else {
		fmt.Fprintln(os.Stdout, "stale")
	}
}

func runSnapshotLifecycleIndexDiff(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index diff", flag.ExitOnError)
	oldPath := fs.String("old", "", "previous JSON lifecycle index to compare")
	newPath := fs.String("new", "", "new JSON lifecycle index to compare")
	reportOut := fs.Bool("report", false, "print a JSON lifecycle index diff report")
	_ = fs.Parse(args)

	report, err := diffSnapshotLifecycleIndexes(*oldPath, *newPath)
	if err != nil {
		if *reportOut && (report.OldIndex != "" || report.NewIndex != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index diff: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotLifecycleIndexVerify(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle index verify", flag.ExitOnError)
	inPath := fs.String("in", "", "JSON lifecycle index to verify")
	reportOut := fs.Bool("report", false, "print a JSON lifecycle index verification report")
	_ = fs.Parse(args)

	report, err := verifySnapshotLifecycleIndex(*inPath)
	if err != nil {
		if *reportOut && (report.IndexFile != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle index verify: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotLifecycleRetention(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot lifecycle retention", flag.ExitOnError)
	dir := fs.String("dir", "", "directory containing lifecycle summary files")
	namespace := fs.String("namespace", "", "optional namespace filter")
	keep := fs.Int("keep", 14, "number of newest lifecycle bundles to keep")
	reportOut := fs.Bool("report", false, "print a JSON retention report")
	emitDeleteScript := fs.Bool("emit-delete-script", false, "print a shell script for pruneable artifacts without deleting files")
	_ = fs.Parse(args)

	report, err := buildSnapshotLifecycleRetentionReport(*dir, *namespace, *keep)
	if err != nil {
		if *reportOut && (report.Dir != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot lifecycle retention: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else if *emitDeleteScript {
		fmt.Print(buildSnapshotLifecycleDeleteScript(report))
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}
