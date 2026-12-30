package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

func runRepair(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb repair: expected vector-index or kv-cache")
		os.Exit(2)
	}
	switch args[0] {
	case "vector-index":
		runRepairVectorIndex(args[1:])
	case "kv-cache":
		runRepairKVCache(args[1:])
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

func runRepairKVCache(args []string) {
	if len(args) > 0 && args[0] == "receipt" {
		runRepairKVCacheReceipt(args[1:])
		return
	}
	fs := flag.NewFlagSet("contextdb repair kv-cache", flag.ExitOnError)
	var keys repeatedStringFlag
	fs.Var(&keys, "key", "KV hot key to refresh; repeat for multiple keys")
	value := fs.String("value", "", "literal value to write for each refresh candidate")
	valueFile := fs.String("value-file", "", "file containing the value to write for each refresh candidate")
	derive := fs.String("derive", "", "derive a reviewed refresh value; supported: recent-nodes")
	deriveNamespace := fs.String("derive-namespace", "default", "namespace to read when deriving a refresh value")
	var deriveLabels repeatedStringFlag
	fs.Var(&deriveLabels, "derive-label", "label filter for derived refresh values; repeat for multiple labels")
	deriveLimit := fs.Int("derive-limit", 5, "maximum nodes to include in derived refresh values")
	ttl := fs.Int("ttl", 0, "TTL seconds for refreshed keys; 0 means no explicit expiry")
	overwrite := fs.Bool("overwrite", false, "refresh keys even when they already have values")
	execute := fs.Bool("execute", false, "write reviewed KV refresh candidates")
	receiptOut := fs.String("receipt-out", "", "write a JSON derived KV refresh receipt after successful --execute")
	reportOut := fs.Bool("report", false, "print the JSON KV refresh report")
	_ = fs.Parse(args)

	db := openSnapshotDB()
	defer db.Close()
	graph, _, kv, _ := db.Stores()
	valueBytes, valueSource, err := kvRefreshValue(context.Background(), graph, kvRefreshValueOptions{
		Value:           *value,
		ValueFile:       *valueFile,
		Derive:          *derive,
		DeriveNamespace: *deriveNamespace,
		DeriveLabels:    deriveLabels,
		DeriveLimit:     *deriveLimit,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb repair kv-cache: %v\n", err)
		os.Exit(2)
	}
	if strings.TrimSpace(*receiptOut) != "" {
		if !*execute {
			fmt.Fprintln(os.Stderr, "contextdb repair kv-cache: --receipt-out requires --execute")
			os.Exit(2)
		}
		if valueSource != "derived:recent-nodes" {
			fmt.Fprintln(os.Stderr, "contextdb repair kv-cache: --receipt-out requires --derive recent-nodes")
			os.Exit(2)
		}
	}
	report, err := buildKVRefreshReport(context.Background(), kv, kvRefreshOptions{
		Keys:        keys,
		Value:       valueBytes,
		ValueSource: valueSource,
		TTLSeconds:  *ttl,
		Overwrite:   *overwrite,
		Execute:     *execute,
		GeneratedAt: time.Now(),
	})
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb repair kv-cache: %v\n", err)
		os.Exit(1)
	}
	if strings.TrimSpace(*receiptOut) != "" {
		receipt, receiptErr := buildKVRefreshReceipt(report, valueBytes)
		if receiptErr != nil {
			fmt.Fprintf(os.Stderr, "contextdb repair kv-cache: %v\n", receiptErr)
			os.Exit(1)
		}
		if writeErr := writeJSONFile(*receiptOut, receipt); writeErr != nil {
			fmt.Fprintf(os.Stderr, "contextdb repair kv-cache: %v\n", writeErr)
			os.Exit(1)
		}
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

func runRepairKVCacheReceipt(args []string) {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "contextdb repair kv-cache receipt: expected verify")
		os.Exit(2)
	}
	switch args[0] {
	case "verify":
		runRepairKVCacheReceiptVerify(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "contextdb repair kv-cache receipt: unknown subcommand %q\n", args[0])
		os.Exit(2)
	}
}

func runRepairKVCacheReceiptVerify(args []string) {
	fs := flag.NewFlagSet("contextdb repair kv-cache receipt verify", flag.ExitOnError)
	receiptPath := fs.String("receipt", "", "JSON derived KV refresh receipt to verify")
	valueFile := fs.String("value-file", "", "optional reviewed derived value file to hash and compare with receipt")
	reportOut := fs.Bool("report", false, "print a JSON derived KV refresh receipt verification report")
	_ = fs.Parse(args)

	report, err := verifyKVRefreshReceipt(*receiptPath, *valueFile)
	if *reportOut || err != nil {
		writeIndentedJSON(report)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb repair kv-cache receipt verify: %v\n", err)
		os.Exit(1)
	}
	if !*reportOut {
		fmt.Fprintln(os.Stdout, "ok")
	}
}

type kvRefreshOptions struct {
	Keys        []string
	Value       []byte
	ValueSource string
	TTLSeconds  int
	Overwrite   bool
	Execute     bool
	GeneratedAt time.Time
}

type kvRefreshValueOptions struct {
	Value           string
	ValueFile       string
	Derive          string
	DeriveNamespace string
	DeriveLabels    []string
	DeriveLimit     int
}

type kvRefreshRecentNodesValue struct {
	Kind        string                     `json:"kind"`
	Namespace   string                     `json:"namespace"`
	GeneratedAt string                     `json:"generated_at"`
	Limit       int                        `json:"limit"`
	Labels      []string                   `json:"labels,omitempty"`
	Count       int                        `json:"count"`
	Nodes       []kvRefreshRecentNodeValue `json:"nodes"`
}

type kvRefreshRecentNodeValue struct {
	ID            string         `json:"id"`
	TxTime        string         `json:"tx_time,omitempty"`
	ValidFrom     string         `json:"valid_from,omitempty"`
	Labels        []string       `json:"labels,omitempty"`
	Text          string         `json:"text,omitempty"`
	Confidence    float64        `json:"confidence,omitempty"`
	EpistemicType string         `json:"epistemic_type,omitempty"`
	Properties    map[string]any `json:"properties,omitempty"`
}

type kvRefreshReport struct {
	SchemaVersion     int                 `json:"schema_version"`
	ContextDBVersion  string              `json:"contextdb_version"`
	GeneratedAt       string              `json:"generated_at"`
	DryRun            bool                `json:"dry_run"`
	Execute           bool                `json:"execute"`
	Overwrite         bool                `json:"overwrite"`
	TTLSeconds        int                 `json:"ttl_seconds"`
	ValueSource       string              `json:"value_source"`
	Keys              int                 `json:"keys"`
	Present           int                 `json:"present"`
	Missing           int                 `json:"missing"`
	RefreshCandidates int                 `json:"refresh_candidates"`
	Written           int                 `json:"written"`
	Skipped           int                 `json:"skipped"`
	OK                bool                `json:"ok"`
	ValidationErrors  []string            `json:"validation_errors,omitempty"`
	Items             []kvRefreshPlanItem `json:"items"`
}

type kvRefreshReceipt struct {
	Kind                     string          `json:"kind"`
	SchemaVersion            int             `json:"schema_version"`
	GeneratedAt              string          `json:"generated_at"`
	ContextDBVersion         string          `json:"contextdb_version"`
	ValueSource              string          `json:"value_source"`
	ValueSHA256              string          `json:"value_sha256"`
	RecommendedDoctorCommand string          `json:"recommended_doctor_command,omitempty"`
	Report                   kvRefreshReport `json:"report"`
}

type kvRefreshReceiptVerifyReport struct {
	OK                       bool     `json:"ok"`
	ReceiptFile              string   `json:"receipt_file"`
	ValueFile                string   `json:"value_file,omitempty"`
	Kind                     string   `json:"kind,omitempty"`
	SchemaVersion            int      `json:"schema_version,omitempty"`
	ContextDBVersion         string   `json:"contextdb_version,omitempty"`
	ValueSource              string   `json:"value_source,omitempty"`
	StoredValueSHA256        string   `json:"stored_value_sha256,omitempty"`
	ComputedValueSHA256      string   `json:"computed_value_sha256,omitempty"`
	ComputedReportSHA256     string   `json:"computed_report_sha256,omitempty"`
	RecommendedDoctorCommand string   `json:"recommended_doctor_command,omitempty"`
	ComputedDoctorCommand    string   `json:"computed_doctor_command,omitempty"`
	WrittenKeys              []string `json:"written_keys,omitempty"`
	ValidationErrors         []string `json:"validation_errors,omitempty"`
}

type kvRefreshPlanItem struct {
	Key        string `json:"key"`
	Present    bool   `json:"present"`
	Action     string `json:"action"`
	ValueBytes int    `json:"value_bytes,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
	Error      string `json:"error,omitempty"`
}

type kvDerivedFreshnessValue struct {
	Kind        string `json:"kind"`
	Namespace   string `json:"namespace,omitempty"`
	GeneratedAt string `json:"generated_at"`
}
