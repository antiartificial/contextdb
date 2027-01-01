package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/antiartificial/contextdb/internal/doctor"
)

func runDoctor(args []string) {
	fs := flag.NewFlagSet("contextdb doctor", flag.ExitOnError)
	baseURL := fs.String("url", getenv("CONTEXTDB_REST_URL", "http://127.0.0.1:7701"), "contextdb REST base URL")
	observeURL := fs.String("observe-url", os.Getenv("CONTEXTDB_OBSERVE_URL"), "optional contextdb observe base URL to check /readyz")
	token := fs.String("token", os.Getenv("CONTEXTDB_TOKEN"), "optional bearer token for authenticated servers")
	sampleWrite := fs.Bool("sample-write", false, "write and retrieve a sample probe node")
	sampleNamespace := fs.String("sample-namespace", "_doctor", "namespace to use with --sample-write")
	backupMarker := fs.String("backup-marker", "", "path to a backup marker file to check for recency")
	maxBackupAge := fs.Duration("max-backup-age", 24*time.Hour, "maximum acceptable age for --backup-marker")
	storeConsistency := fs.Bool("store-consistency", false, "check local graph, vector, and fingerprint consistency")
	storeNamespace := fs.String("store-namespace", "default", "namespace to check with --store-consistency")
	storeSample := fs.Int("store-sample", 100, "maximum valid graph nodes to sample with --store-consistency")
	_ = fs.Parse(args)

	report, err := doctor.Run(context.Background(), doctor.Options{
		BaseURL:         *baseURL,
		ObserveURL:      *observeURL,
		Token:           *token,
		SampleWrite:     *sampleWrite,
		SampleNamespace: *sampleNamespace,
		BackupMarker:    *backupMarker,
		MaxBackupAge:    *maxBackupAge,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb doctor: %v\n", err)
		os.Exit(2)
	}
	if *storeConsistency {
		db := openSnapshotDB()
		defer db.Close()
		graph, vecs, kv, _ := db.Stores()
		report.Checks = append(report.Checks, buildStoreConsistencyCheck(context.Background(), graph, vecs, kv, *storeNamespace, *storeSample))
		recomputeDoctorReportOK(&report)
	}
	writeIndentedJSON(report)
	if !report.OK {
		os.Exit(1)
	}
}

func recomputeDoctorReportOK(report *doctor.Report) {
	report.OK = true
	for _, check := range report.Checks {
		if !check.OK {
			report.OK = false
			return
		}
	}
}
