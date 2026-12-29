package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/embedding"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/internal/store/postgres"
	"github.com/antiartificial/contextdb/pkg/client"
)

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "serve":
			runServe(os.Args[2:])
			return
		case "version", "--version", "-v":
			info := buildinfo.Current(postgres.AvailableMigrations())
			fmt.Printf("contextdb %s (api %s, latest migration %d)\n", info.Version, info.APIVersion, info.LatestMigration)
			return
		case "help", "--help", "-h":
			printUsage(os.Stdout)
			return
		case "worker":
			runWorker(os.Args[2:])
			return
		case "doctor":
			runDoctor(os.Args[2:])
			return
		case "snapshot":
			runSnapshot(os.Args[2:])
			return
		case "eval":
			runEval(os.Args[2:])
			return
		case "repair":
			runRepair(os.Args[2:])
			return
		case "connectors":
			runConnectors(os.Args[2:])
			return
		case "docs":
			runDocs(os.Args[2:])
			return
		default:
			if strings.HasPrefix(os.Args[1], "-") {
				runServe(os.Args[1:])
				return
			}
			fmt.Fprintf(os.Stderr, "contextdb: unknown command %q\n\n", os.Args[1])
			printUsage(os.Stderr)
			os.Exit(2)
		}
	}
	runServe(nil)
}

func printUsage(w *os.File) {
	fmt.Fprintln(w, `Usage: contextdb <command> [flags]

Commands:
  serve       Run the ContextDB gRPC, REST/GraphQL, and observability server (default)
  doctor      Verify server health, readiness, migrations, and optional local consistency
  snapshot    Export, import, verify, and rehearse namespace snapshots
  worker      Run review worker cycles against a ContextDB server
  connectors  Serve provider acquisition connectors (openai, xai, anthropic)
  eval        Run ranking evaluation reports and baseline checks
  repair      Plan or execute dry-run-first index and cache repairs
  docs        Verify published schema catalogs
  version     Print version and schema migration metadata
  help        Show this help message`)
}

func runServe(args []string) {
	fs := flag.NewFlagSet("contextdb serve", flag.ExitOnError)
	mode := fs.String("mode", getenv("CONTEXTDB_MODE", "embedded"), "storage mode (embedded, standard, remote)")
	dataDir := fs.String("data-dir", os.Getenv("CONTEXTDB_DATA_DIR"), "BadgerDB data directory for embedded mode")
	dsn := fs.String("dsn", os.Getenv("CONTEXTDB_DSN"), "Postgres DSN for standard mode")
	remoteAddr := fs.String("addr", os.Getenv("CONTEXTDB_ADDR"), "remote gRPC address for remote mode")
	remoteToken := fs.String("remote-token", os.Getenv("CONTEXTDB_AUTH_TOKEN"), "bearer token for remote mode")
	grpcAddr := fs.String("grpc-addr", getenv("CONTEXTDB_GRPC_ADDR", "127.0.0.1:7700"), "gRPC listen address")
	restAddr := fs.String("rest-addr", getenv("CONTEXTDB_REST_ADDR", "127.0.0.1:7701"), "REST/GraphQL listen address")
	obsAddr := fs.String("observe-addr", getenv("CONTEXTDB_OBS_ADDR", "127.0.0.1:7702"), "observability/admin listen address")
	logLevel := fs.String("log-level", getenv("CONTEXTDB_LOG_LEVEL", "info"), "log level (debug, info, warn, error)")
	logFormat := fs.String("log-format", getenv("CONTEXTDB_LOG_FORMAT", "text"), "log format (text, json)")
	maxBodyBytes := fs.Int64("max-body-bytes", int64(parseEnvInt("CONTEXTDB_MAX_BODY_BYTES", 4<<20)), "maximum HTTP request body size in bytes")
	authTokens := fs.String("auth-tokens", os.Getenv("CONTEXTDB_AUTH_TOKENS"), "JSON array of bearer tokens")
	dedupDefault, err := parseBoolEnv("CONTEXTDB_DEDUP_WRITES", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb serve: %v\n", err)
		os.Exit(2)
	}
	dedupWrites := fs.Bool("dedup-writes", dedupDefault, "enable content fingerprint deduplication by default")
	maxOpenConns := fs.Int("max-open-conns", parseEnvInt("CONTEXTDB_MAX_OPEN_CONNS", 10), "Postgres connection pool size")
	tlsCert := fs.String("tls-cert", os.Getenv("CONTEXTDB_TLS_CERT"), "TLS certificate PEM path")
	tlsKey := fs.String("tls-key", os.Getenv("CONTEXTDB_TLS_KEY"), "TLS private key PEM path")
	corsOrigins := fs.String("cors-origins", os.Getenv("CONTEXTDB_CORS_ORIGINS"), "comma-separated allowed CORS origins")
	embedProvider := fs.String("embed-provider", os.Getenv("CONTEXTDB_EMBED_PROVIDER"), "auto-embedding provider (openai, local)")
	embedBaseURL := fs.String("embed-base-url", os.Getenv("CONTEXTDB_EMBED_BASE_URL"), "auto-embedding endpoint base URL")
	embedModel := fs.String("embed-model", getenv("CONTEXTDB_EMBED_MODEL", "text-embedding-3-small"), "auto-embedding model name")
	embedDims := fs.Int("embed-dimensions", parseEnvInt("CONTEXTDB_EMBED_DIMENSIONS", 1536), "auto-embedding vector dimensions")

	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "contextdb serve: unexpected arguments: %v\n", fs.Args())
		os.Exit(2)
	}

	logger, err := newLogger(*logFormat, *logLevel)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb serve: %v\n", err)
		os.Exit(2)
	}
	slog.SetDefault(logger)

	if fed, err := parseBoolEnv("CONTEXTDB_FEDERATION_ENABLED", false); err != nil {
		logger.Error("invalid CONTEXTDB_FEDERATION_ENABLED", "error", err)
		os.Exit(2)
	} else if fed {
		logger.Error("federation was removed in v1.0; use standard Postgres mode for multi-replica deployments and unset CONTEXTDB_FEDERATION_ENABLED")
		os.Exit(2)
	}

	embedder, err := buildServerEmbedder(*embedProvider, *embedBaseURL, *embedModel, *embedDims)
	if err != nil {
		logger.Error("failed to configure embedder", "error", err)
		os.Exit(2)
	}

	opts := client.Options{
		Mode:         client.Mode(*mode),
		DataDir:      *dataDir,
		DSN:          *dsn,
		Addr:         *remoteAddr,
		AuthToken:    *remoteToken,
		MaxOpenConns: *maxOpenConns,
		DedupWrites:  *dedupWrites,
		Embedder:     embedder,
		EmbedModel:   *embedModel,
		Logger:       logger,
	}

	if err := runServerLifecycle(opts, server.Config{
		GRPCAddr:     *grpcAddr,
		RESTAddr:     *restAddr,
		ObserveAddr:  *obsAddr,
		AuthTokens:   *authTokens,
		TLSCertFile:  *tlsCert,
		TLSKeyFile:   *tlsKey,
		CORSOrigins:  splitComma(*corsOrigins),
		MaxBodyBytes: *maxBodyBytes,
	}, logger); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func runServerLifecycle(opts client.Options, cfg server.Config, logger *slog.Logger) error {
	db, err := client.Open(opts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	srv := server.New(db, db.Registry(), cfg, logger)
	if err := srv.Start(); err != nil {
		return fmt.Errorf("start server: %w", err)
	}

	logger.Info("contextdb started",
		"mode", opts.Mode,
		"grpc", cfg.GRPCAddr,
		"rest", cfg.RESTAddr,
		"observe", cfg.ObserveAddr,
		"auto_embed", opts.Embedder != nil,
	)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	logger.Info("shutting down...")
	srv.Stop()
	return nil
}

func buildServerEmbedder(provider, baseURL, model string, dims int) (embedding.Embedder, error) {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "":
		return nil, nil
	case "openai":
		apiKey := strings.TrimSpace(os.Getenv("OPENAI_API_KEY"))
		if apiKey == "" && strings.TrimSpace(baseURL) == "" {
			return nil, fmt.Errorf("CONTEXTDB_EMBED_PROVIDER=openai requires OPENAI_API_KEY or CONTEXTDB_EMBED_BASE_URL")
		}
		return embedding.NewCached(embedding.NewOpenAI(baseURL, apiKey, model, dims), 4096), nil
	case "local":
		if strings.TrimSpace(baseURL) == "" {
			baseURL = "http://127.0.0.1:11434/v1"
		}
		return embedding.NewCached(embedding.NewOpenAI(baseURL, "", model, dims), 4096), nil
	default:
		return nil, fmt.Errorf("unsupported embed provider %q (expected openai or local)", provider)
	}
}

func newLogger(format, level string) (*slog.Logger, error) {
	opts := &slog.HandlerOptions{Level: parseLogLevel(level)}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "text":
		return slog.New(slog.NewTextHandler(os.Stdout, opts)), nil
	case "json":
		return slog.New(slog.NewJSONHandler(os.Stdout, opts)), nil
	default:
		return nil, fmt.Errorf("unsupported log format %q (expected text or json)", format)
	}
}

func parseBoolEnv(key string, fallback bool) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid boolean %s=%q", key, raw)
	}
	return v, nil
}
