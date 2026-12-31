package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/internal/snapshot"
	"github.com/antiartificial/contextdb/pkg/client"
)

func runSnapshot(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb snapshot: expected export, import, verify, rehearse, receipt, or lifecycle")
		os.Exit(2)
	}
	switch args[0] {
	case "export":
		runSnapshotExport(args[1:])
	case "import":
		runSnapshotImport(args[1:])
	case "verify":
		runSnapshotVerify(args[1:])
	case "rehearse":
		runSnapshotRehearse(args[1:])
	case "receipt":
		runSnapshotReceipt(args[1:])
	case "lifecycle":
		runSnapshotLifecycle(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb snapshot: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runSnapshotExport(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot export", flag.ExitOnError)
	namespace := fs.String("namespace", "default", "namespace to export")
	outPath := fs.String("out", "-", "output NDJSON file, or - for stdout")
	seedRaw := fs.String("seeds", "", "comma-separated seed node IDs for filtered export")
	maxDepth := fs.Int("max-depth", 10, "maximum graph depth for seeded exports")
	backupMarker := fs.String("backup-marker", "", "marker file to write after successful export")
	manifestPath := fs.String("manifest", "", "JSON artifact manifest to write after successful export")
	sinceRaw := fs.String("since", "", "optional RFC3339 timestamp for incremental delta export")
	uploadURL := fs.String("upload-url", "", "optional presigned S3/GCS or HTTP PUT URL to upload the snapshot")
	objectToken := fs.String("object-token", os.Getenv("CONTEXTDB_SNAPSHOT_OBJECT_TOKEN"), "optional bearer token for object store upload")
	_ = fs.Parse(args)

	var since time.Time
	if strings.TrimSpace(*sinceRaw) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*sinceRaw))
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb snapshot export: invalid --since: %v\n", err)
			os.Exit(2)
		}
		since = parsed
	}

	db := openSnapshotDB()
	defer db.Close()

	var target io.Writer
	var uploadBuf bytes.Buffer
	out, closeOut, err := outputWriter(*outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot export: %v\n", err)
		os.Exit(2)
	}
	defer closeOut()
	target = out
	if strings.TrimSpace(*uploadURL) != "" {
		target = io.MultiWriter(out, &uploadBuf)
	}

	seeds, err := parseUUIDList(*seedRaw)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot export: %v\n", err)
		os.Exit(2)
	}
	if len(seeds) > 0 {
		err = db.ExportSnapshotFromSeeds(context.Background(), *namespace, seeds, *maxDepth, target)
	} else {
		err = db.ExportSnapshotSince(context.Background(), *namespace, since, target)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot export: %v\n", err)
		os.Exit(1)
	}
	if strings.TrimSpace(*uploadURL) != "" {
		if err := snapshot.UploadObject(context.Background(), *uploadURL, uploadBuf.Bytes(), snapshot.ObjectStoreOptions{BearerToken: *objectToken}); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb snapshot export upload: %v\n", err)
			os.Exit(1)
		}
	}
	exportedAt := time.Now()
	if err := writeBackupMarker(*backupMarker, exportedAt); err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot export: %v\n", err)
		os.Exit(1)
	}
	if err := writeSnapshotArtifactManifest(*manifestPath, snapshotArtifactManifestOptions{
		Namespace:    *namespace,
		BackupPath:   *outPath,
		BackupMarker: *backupMarker,
		CreatedAt:    exportedAt,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot export: %v\n", err)
		os.Exit(1)
	}
}

func runSnapshotImport(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot import", flag.ExitOnError)
	namespace := fs.String("namespace", "default", "namespace to import into")
	inPath := fs.String("in", "-", "input NDJSON file, or - for stdin")
	dryRun := fs.Bool("dry-run", false, "validate the snapshot without writing")
	reportOut := fs.Bool("report", false, "print a JSON import report")
	promotionNote := fs.String("promotion-note", "", "operator note to include in the promotion receipt")
	promotionReport := fs.String("promotion-report", "", "JSON promotion receipt to write after successful import")
	downloadURL := fs.String("download-url", "", "optional presigned S3/GCS or HTTP GET URL to download the snapshot")
	objectToken := fs.String("object-token", os.Getenv("CONTEXTDB_SNAPSHOT_OBJECT_TOKEN"), "optional bearer token for object store download")
	_ = fs.Parse(args)
	if *dryRun && strings.TrimSpace(*promotionReport) != "" {
		fmt.Fprintln(os.Stderr, "contextdb snapshot import: --promotion-report requires a real import, not --dry-run")
		os.Exit(2)
	}

	var in io.Reader
	if strings.TrimSpace(*downloadURL) != "" {
		raw, err := snapshot.DownloadObject(context.Background(), *downloadURL, snapshot.ObjectStoreOptions{BearerToken: *objectToken})
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb snapshot import download: %v\n", err)
			os.Exit(1)
		}
		in = bytes.NewReader(raw)
	} else {
		r, closeIn, err := inputReader(*inPath)
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb snapshot import: %v\n", err)
			os.Exit(2)
		}
		defer closeIn()
		in = r
	}

	db := openSnapshotDB()
	defer db.Close()
	var report client.SnapshotReport
	var err error
	if *dryRun {
		report, err = db.ValidateSnapshotReport(context.Background(), *namespace, in)
	} else {
		report, err = db.ImportSnapshotReport(context.Background(), *namespace, in)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot import: %v\n", err)
		os.Exit(1)
	}
	if !*dryRun {
		if err := writeSnapshotPromotionReceipt(*promotionReport, snapshotPromotionReceiptOptions{
			Namespace:  *namespace,
			BackupPath: *inPath,
			Note:       *promotionNote,
			ImportedAt: time.Now(),
			Report:     report,
		}); err != nil {
			fmt.Fprintf(os.Stderr, "contextdb snapshot import: %v\n", err)
			os.Exit(1)
		}
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else if *dryRun {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotVerify(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot verify", flag.ExitOnError)
	manifestPath := fs.String("manifest", "", "JSON artifact manifest to verify")
	inPath := fs.String("in", "", "input NDJSON file, defaults to manifest backup_file beside manifest")
	reportOut := fs.Bool("report", false, "print a JSON verification report")
	_ = fs.Parse(args)

	report, err := verifySnapshotArtifactManifest(*manifestPath, *inPath)
	if err != nil {
		if *reportOut && (report.Manifest != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot verify: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotRehearse(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot rehearse", flag.ExitOnError)
	namespace := fs.String("namespace", "restore-preview", "namespace to dry-run the import into")
	manifestPath := fs.String("manifest", "", "JSON artifact manifest to verify")
	inPath := fs.String("in", "", "input NDJSON file, defaults to manifest backup_file beside manifest")
	reportOut := fs.Bool("report", false, "print a JSON rehearsal report")
	_ = fs.Parse(args)

	db := openSnapshotDB()
	defer db.Close()
	report, err := rehearseSnapshotRestore(context.Background(), db, *namespace, *manifestPath, *inPath)
	if err != nil {
		if *reportOut && (report.Verification.Manifest != "" || len(report.Verification.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot rehearse: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runSnapshotReceipt(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb snapshot receipt: expected verify")
		os.Exit(2)
	}
	switch args[0] {
	case "verify":
		runSnapshotReceiptVerify(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb snapshot receipt: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runSnapshotReceiptVerify(args []string) {
	fs := flag.NewFlagSet("contextdb snapshot receipt verify", flag.ExitOnError)
	promotionReport := fs.String("promotion-report", "", "JSON promotion receipt to verify")
	manifestPath := fs.String("manifest", "", "JSON artifact manifest to compare against")
	reportOut := fs.Bool("report", false, "print a JSON receipt verification report")
	_ = fs.Parse(args)

	report, err := verifySnapshotPromotionReceipt(*promotionReport, *manifestPath)
	if err != nil {
		if *reportOut && (report.PromotionReport != "" || len(report.ValidationErrors) > 0) {
			writeIndentedJSON(report)
		}
		fmt.Fprintf(os.Stderr, "contextdb snapshot receipt verify: %v\n", err)
		os.Exit(1)
	}
	if *reportOut {
		writeIndentedJSON(report)
	} else {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func openSnapshotDB() *client.DB {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := client.Open(client.Options{
		Mode:        client.Mode(getenv("CONTEXTDB_MODE", "embedded")),
		DataDir:     os.Getenv("CONTEXTDB_DATA_DIR"),
		DSN:         os.Getenv("CONTEXTDB_DSN"),
		Addr:        os.Getenv("CONTEXTDB_ADDR"),
		DedupWrites: os.Getenv("CONTEXTDB_DEDUP_WRITES") == "true",
		Logger:      logger,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb snapshot: open database: %v\n", err)
		os.Exit(2)
	}
	return db
}

func writeBackupMarker(path string, at time.Time) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil
	}
	return os.WriteFile(path, []byte(at.UTC().Format(time.RFC3339)+"\n"), 0o644)
}
