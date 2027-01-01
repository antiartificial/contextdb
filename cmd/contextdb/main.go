package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/antiartificial/contextdb/internal/buildinfo"
	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/embedding"
	"github.com/antiartificial/contextdb/internal/ingest"
	"github.com/antiartificial/contextdb/internal/retrieval"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/internal/store"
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
		case "mcp":
			runMCP(os.Args[2:])
			return
		case "shell":
			runShell(os.Args[2:])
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
  mcp         Run the native Model Context Protocol (MCP) server (stdio or Streamable HTTP)
  shell       Start an interactive Pipe/CQL DSL and epistemics REPL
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
	mode := fs.String("mode", getenv("CONTEXTDB_MODE", "embedded"), "storage mode (embedded, standard, scaled, remote)")
	dataDir := fs.String("data-dir", os.Getenv("CONTEXTDB_DATA_DIR"), "BadgerDB data directory for embedded mode")
	dsn := fs.String("dsn", os.Getenv("CONTEXTDB_DSN"), "Postgres DSN for standard and scaled modes")
	readDSN := fs.String("read-dsn", os.Getenv("CONTEXTDB_READ_DSN"), "optional Postgres read-replica DSN for standard and scaled modes")
	readReplicaMaxLag := fs.Duration("read-replica-max-lag", parseEnvDuration("CONTEXTDB_READ_REPLICA_MAX_LAG", 0), "maximum tolerated read-replica replication lag before primary fallback")
	vectorEndpoint := fs.String("vector-endpoint", os.Getenv("CONTEXTDB_VECTOR_ENDPOINT"), "optional external HTTP vector index endpoint for scaled mode")
	vectorAPIKey := fs.String("vector-api-key", os.Getenv("CONTEXTDB_VECTOR_API_KEY"), "optional bearer token for external HTTP vector index")
	eventBusDSN := fs.String("event-bus-dsn", os.Getenv("CONTEXTDB_EVENT_BUS_DSN"), "optional Postgres DSN for LISTEN/NOTIFY cross-node event fan-out (defaults to --dsn in scaled mode)")
	eventBusChannel := fs.String("event-bus-channel", getenv("CONTEXTDB_EVENT_BUS_CHANNEL", "contextdb_events"), "Postgres LISTEN/NOTIFY channel for distributed event fan-out")
	rerankerURL := fs.String("reranker-url", os.Getenv("CONTEXTDB_RERANKER_URL"), "optional HTTP reranker endpoint URL (Cohere/Jina/Voyage/local)")
	rerankerModel := fs.String("reranker-model", getenv("CONTEXTDB_RERANKER_MODEL", "rerank-v3.5"), "HTTP reranker model name")
	rerankerAPIKey := fs.String("reranker-api-key", os.Getenv("CONTEXTDB_RERANKER_API_KEY"), "optional HTTP reranker bearer API key")
	nliURL := fs.String("nli-url", os.Getenv("CONTEXTDB_NLI_URL"), "optional HTTP NLI contradiction classifier endpoint URL")
	nliModel := fs.String("nli-model", os.Getenv("CONTEXTDB_NLI_MODEL"), "optional HTTP NLI contradiction classifier model name")
	nliAPIKey := fs.String("nli-api-key", os.Getenv("CONTEXTDB_NLI_API_KEY"), "optional HTTP NLI contradiction classifier bearer token")
	quantizeDefault, err := parseBoolEnv("CONTEXTDB_BADGER_QUANTIZE_INT8", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb serve: %v\n", err)
		os.Exit(2)
	}
	badgerQuantizeInt8 := fs.Bool("badger-quantize-int8", quantizeDefault, "enable int8 scalar quantization in BadgerDB HNSW index (4x lower RAM)")
	remoteAddr := fs.String("addr", os.Getenv("CONTEXTDB_ADDR"), "remote gRPC address for remote mode")
	remoteToken := fs.String("remote-token", os.Getenv("CONTEXTDB_AUTH_TOKEN"), "bearer token for remote mode")
	grpcAddr := fs.String("grpc-addr", getenv("CONTEXTDB_GRPC_ADDR", "127.0.0.1:7700"), "gRPC listen address")
	restAddr := fs.String("rest-addr", getenv("CONTEXTDB_REST_ADDR", "127.0.0.1:7701"), "REST/GraphQL listen address")
	obsAddr := fs.String("observe-addr", getenv("CONTEXTDB_OBS_ADDR", "127.0.0.1:7702"), "observability/admin listen address")
	logLevel := fs.String("log-level", getenv("CONTEXTDB_LOG_LEVEL", "info"), "log level (debug, info, warn, error)")
	logFormat := fs.String("log-format", getenv("CONTEXTDB_LOG_FORMAT", "text"), "log format (text, json)")
	maxBodyBytes := fs.Int64("max-body-bytes", int64(parseEnvInt("CONTEXTDB_MAX_BODY_BYTES", 4<<20)), "maximum HTTP request body size in bytes")
	rateLimitRPS := fs.Float64("rate-limit-rps", parseEnvFloat("CONTEXTDB_RATE_LIMIT_RPS", 0), "per-tenant HTTP rate limit in requests/sec (0 disables)")
	rateLimitBurst := fs.Int("rate-limit-burst", parseEnvInt("CONTEXTDB_RATE_LIMIT_BURST", 0), "per-tenant HTTP rate limit burst size (0 defaults to 2x RPS)")
	otlpEndpoint := fs.String("otlp-endpoint", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"), "optional OpenTelemetry OTLP/HTTP trace endpoint")
	authTokens := fs.String("auth-tokens", os.Getenv("CONTEXTDB_AUTH_TOKENS"), "JSON array of bearer tokens")
	oidcIssuer := fs.String("oidc-issuer", os.Getenv("CONTEXTDB_OIDC_ISSUER"), "OIDC/JWT issuer URL")
	oidcAudience := fs.String("oidc-audience", os.Getenv("CONTEXTDB_OIDC_AUDIENCE"), "expected OIDC/JWT audience claim")
	oidcJWKSURL := fs.String("oidc-jwks-url", os.Getenv("CONTEXTDB_OIDC_JWKS_URL"), "OIDC JWKS endpoint URL (defaults to <issuer>/.well-known/jwks.json)")
	oidcTenantClaim := fs.String("oidc-tenant-claim", getenv("CONTEXTDB_OIDC_TENANT_CLAIM", "tenant"), "JWT claim name carrying tenant ID")
	oidcPermsClaim := fs.String("oidc-permissions-claim", getenv("CONTEXTDB_OIDC_PERMISSIONS_CLAIM", "permissions"), "JWT claim name carrying permissions")
	dynamicKeysDefault, err := parseBoolEnv("CONTEXTDB_DYNAMIC_API_KEYS", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb serve: %v\n", err)
		os.Exit(2)
	}
	dynamicAPIKeys := fs.Bool("dynamic-api-keys", dynamicKeysDefault, "enable KV-backed dynamic API key authentication and /v1/admin/keys lifecycle")
	kmsProviderName := fs.String("kms-provider", os.Getenv("CONTEXTDB_KMS_PROVIDER"), "KMS provider (local, vault, aws, gcp)")
	kmsMasterKey := fs.String("kms-master-key", os.Getenv("CONTEXTDB_KMS_MASTER_KEY"), "optional local master key for AES-256-GCM envelope encryption of node properties")
	kmsVaultAddr := fs.String("kms-vault-addr", os.Getenv("CONTEXTDB_KMS_VAULT_ADDR"), "optional HashiCorp Vault Transit address for KMS envelope encryption")
	kmsVaultToken := fs.String("kms-vault-token", os.Getenv("CONTEXTDB_KMS_VAULT_TOKEN"), "optional HashiCorp Vault token for KMS envelope encryption")
	kmsVaultKey := fs.String("kms-vault-key", getenv("CONTEXTDB_KMS_VAULT_KEY", "contextdb"), "HashiCorp Vault Transit key name")
	kmsAWSRegion := fs.String("kms-aws-region", getenv("CONTEXTDB_KMS_AWS_REGION", os.Getenv("AWS_REGION")), "AWS KMS region")
	kmsAWSKeyID := fs.String("kms-aws-key-id", os.Getenv("CONTEXTDB_KMS_AWS_KEY_ID"), "AWS KMS key ID or alias")
	kmsAWSEndpoint := fs.String("kms-aws-endpoint", os.Getenv("CONTEXTDB_KMS_AWS_ENDPOINT"), "optional AWS KMS endpoint override")
	kmsGCPKeyName := fs.String("kms-gcp-key-name", os.Getenv("CONTEXTDB_KMS_GCP_KEY_NAME"), "GCP Cloud KMS CryptoKey resource name")
	kmsGCPToken := fs.String("kms-gcp-token", os.Getenv("CONTEXTDB_KMS_GCP_TOKEN"), "GCP Cloud KMS OAuth2 bearer token")
	kmsGCPEndpoint := fs.String("kms-gcp-endpoint", os.Getenv("CONTEXTDB_KMS_GCP_ENDPOINT"), "optional GCP Cloud KMS endpoint override")
	gdprSigningKey := fs.String("gdpr-signing-key", os.Getenv("CONTEXTDB_GDPR_SIGNING_KEY"), "optional persistent Ed25519 signing key (PEM, hex, or base64) for GDPR erasure certificates")
	dedupDefault, err := parseBoolEnv("CONTEXTDB_DEDUP_WRITES", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb serve: %v\n", err)
		os.Exit(2)
	}
	dedupWrites := fs.Bool("dedup-writes", dedupDefault, "enable content fingerprint deduplication by default")
	maxOpenConns := fs.Int("max-open-conns", parseEnvInt("CONTEXTDB_MAX_OPEN_CONNS", 10), "Postgres connection pool size")
	pgHNSWDims := fs.Int("pg-hnsw-dims", parseEnvInt("CONTEXTDB_PG_HNSW_DIMS", 0), "optional Postgres pgvector HNSW index vector dimensions (0 disables)")
	tlsCert := fs.String("tls-cert", os.Getenv("CONTEXTDB_TLS_CERT"), "TLS certificate PEM path")
	tlsKey := fs.String("tls-key", os.Getenv("CONTEXTDB_TLS_KEY"), "TLS private key PEM path")
	corsOrigins := fs.String("cors-origins", os.Getenv("CONTEXTDB_CORS_ORIGINS"), "comma-separated allowed CORS origins")
	embedProvider := fs.String("embed-provider", os.Getenv("CONTEXTDB_EMBED_PROVIDER"), "auto-embedding provider (openai, local)")
	embedBaseURL := fs.String("embed-base-url", os.Getenv("CONTEXTDB_EMBED_BASE_URL"), "auto-embedding endpoint base URL")
	embedModel := fs.String("embed-model", getenv("CONTEXTDB_EMBED_MODEL", "text-embedding-3-small"), "auto-embedding model name")
	embedDims := fs.Int("embed-dimensions", parseEnvInt("CONTEXTDB_EMBED_DIMENSIONS", 1536), "auto-embedding vector dimensions")
	workersDefault, err := parseBoolEnv("CONTEXTDB_WORKERS_ENABLED", false)
	if err != nil {
		fmt.Fprintf(os.Stderr, "contextdb serve: %v\n", err)
		os.Exit(2)
	}
	workersEnabled := fs.Bool("workers-enabled", workersDefault, "run background consolidation, SM-2 recall, and compaction workers inside serve")
	workerNamespaces := fs.String("worker-namespaces", os.Getenv("CONTEXTDB_WORKER_NAMESPACES"), "comma-separated namespaces managed by background workers")
	consolidationInterval := fs.Duration("consolidation-interval", parseEnvDuration("CONTEXTDB_CONSOLIDATION_INTERVAL", 30*time.Minute), "background consolidation interval (negative disables)")
	recallInterval := fs.Duration("recall-interval", parseEnvDuration("CONTEXTDB_RECALL_INTERVAL", 1*time.Hour), "background SM-2 recall interval (negative disables)")
	compactionInterval := fs.Duration("compaction-interval", parseEnvDuration("CONTEXTDB_COMPACTION_INTERVAL", 5*time.Minute), "background RAPTOR compaction interval (negative disables)")
	calibrationInterval := fs.Duration("calibration-interval", parseEnvDuration("CONTEXTDB_CALIBRATION_INTERVAL", 1*time.Hour), "background Platt calibration interval (negative disables)")
	workerShardIndex := fs.Int("worker-shard-index", parseEnvInt("CONTEXTDB_WORKER_SHARD_INDEX", 0), "zero-based shard index for lease-partitioned background workers")
	workerShardTotal := fs.Int("worker-shard-total", parseEnvInt("CONTEXTDB_WORKER_SHARD_TOTAL", 1), "total worker shards for namespace partitioning")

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

	var kmsProvider store.KMSProvider
	switch strings.ToLower(strings.TrimSpace(*kmsProviderName)) {
	case "vault":
		vp, err := store.NewVaultTransitKMSProvider(*kmsVaultAddr, *kmsVaultToken, *kmsVaultKey, nil)
		if err != nil {
			logger.Error("failed to configure vault kms", "error", err)
			os.Exit(2)
		}
		kmsProvider = vp
	case "aws":
		ap, err := store.NewAWSKMSProvider(store.AWSKMSConfig{
			Region:          *kmsAWSRegion,
			KeyID:           *kmsAWSKeyID,
			AccessKeyID:     os.Getenv("AWS_ACCESS_KEY_ID"),
			SecretAccessKey: os.Getenv("AWS_SECRET_ACCESS_KEY"),
			SessionToken:    os.Getenv("AWS_SESSION_TOKEN"),
			Endpoint:        *kmsAWSEndpoint,
		})
		if err != nil {
			logger.Error("failed to configure aws kms", "error", err)
			os.Exit(2)
		}
		kmsProvider = ap
	case "gcp":
		gp, err := store.NewGCPKMSProvider(store.GCPKMSConfig{
			KeyResourceName: *kmsGCPKeyName,
			AccessToken:     *kmsGCPToken,
			Endpoint:        *kmsGCPEndpoint,
		})
		if err != nil {
			logger.Error("failed to configure gcp kms", "error", err)
			os.Exit(2)
		}
		kmsProvider = gp
	default:
		if strings.TrimSpace(*kmsVaultAddr) != "" {
			vp, err := store.NewVaultTransitKMSProvider(*kmsVaultAddr, *kmsVaultToken, *kmsVaultKey, nil)
			if err != nil {
				logger.Error("failed to configure vault kms", "error", err)
				os.Exit(2)
			}
			kmsProvider = vp
		}
	}

	var reranker retrieval.Reranker
	if strings.TrimSpace(*rerankerURL) != "" {
		rr, err := retrieval.NewHTTPReranker(retrieval.HTTPRerankerConfig{
			Endpoint: *rerankerURL,
			Model:    *rerankerModel,
			APIKey:   *rerankerAPIKey,
		})
		if err != nil {
			logger.Error("failed to configure reranker", "error", err)
			os.Exit(2)
		}
		reranker = rr
	}

	var nliClassifier ingest.ContradictionClassifier
	if strings.TrimSpace(*nliURL) != "" {
		nliClassifier = &ingest.HTTPContradictionClassifier{
			Endpoint: *nliURL,
			Model:    *nliModel,
			APIKey:   *nliAPIKey,
		}
	}

	opts := client.Options{
		Mode:                    client.Mode(*mode),
		DataDir:                 *dataDir,
		DSN:                     *dsn,
		ReadDSN:                 *readDSN,
		ReadReplicaMaxLag:       *readReplicaMaxLag,
		VectorEndpoint:          *vectorEndpoint,
		VectorAPIKey:            *vectorAPIKey,
		Addr:                    *remoteAddr,
		AuthToken:               *remoteToken,
		MaxOpenConns:            *maxOpenConns,
		PostgresHNSWDims:        *pgHNSWDims,
		BadgerQuantizeInt8:      *badgerQuantizeInt8,
		DedupWrites:             *dedupWrites,
		Embedder:                embedder,
		EmbedModel:              *embedModel,
		Reranker:                reranker,
		ContradictionClassifier: nliClassifier,
		KMSProvider:        kmsProvider,
		KMSMasterKey:       *kmsMasterKey,
		Logger:             logger,
	}

	var workerCfg *compact.SupervisorConfig
	if *workersEnabled {
		nsList := splitComma(*workerNamespaces)
		if len(nsList) == 0 {
			logger.Error("CONTEXTDB_WORKERS_ENABLED requires --worker-namespaces or CONTEXTDB_WORKER_NAMESPACES")
			os.Exit(2)
		}
		workerCfg = &compact.SupervisorConfig{
			Namespaces:            nsList,
			ConsolidationInterval: *consolidationInterval,
			RecallInterval:        *recallInterval,
			CompactionInterval:    *compactionInterval,
			CalibrationInterval:   *calibrationInterval,
			ShardIndex:            *workerShardIndex,
			ShardTotal:            *workerShardTotal,
		}
	}

	resolvedEventBusDSN := strings.TrimSpace(*eventBusDSN)
	if resolvedEventBusDSN == "" && client.Mode(*mode) == client.ModeScaled {
		resolvedEventBusDSN = strings.TrimSpace(*dsn)
	}

	if err := runServerLifecycle(opts, server.Config{
		GRPCAddr:        *grpcAddr,
		RESTAddr:        *restAddr,
		ObserveAddr:     *obsAddr,
		AuthTokens:      *authTokens,
		OIDC: server.OIDCConfig{
			Issuer:           *oidcIssuer,
			Audience:         *oidcAudience,
			JWKSURL:          *oidcJWKSURL,
			TenantClaim:      *oidcTenantClaim,
			PermissionsClaim: *oidcPermsClaim,
		},
		DynamicAPIKeys:  *dynamicAPIKeys,
		GDPRSigningKey:  *gdprSigningKey,
		TLSCertFile:     *tlsCert,
		TLSKeyFile:      *tlsKey,
		CORSOrigins:     splitComma(*corsOrigins),
		MaxBodyBytes:    *maxBodyBytes,
		RateLimitRPS:    *rateLimitRPS,
		RateLimitBurst:  *rateLimitBurst,
		OTLPEndpoint:    *otlpEndpoint,
		EventBusDSN:     resolvedEventBusDSN,
		EventBusChannel: *eventBusChannel,
	}, workerCfg, logger); err != nil {
		logger.Error("server failed", "error", err)
		os.Exit(1)
	}
}

func runServerLifecycle(opts client.Options, cfg server.Config, workerCfg *compact.SupervisorConfig, logger *slog.Logger) error {
	db, err := client.Open(opts)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer db.Close()

	srv := server.New(db, db.Registry(), cfg, logger)
	if err := srv.Start(); err != nil {
		return fmt.Errorf("start server: %w", err)
	}

	var sup *compact.Supervisor
	if workerCfg != nil {
		graph, vecs, kv, evlog := db.Stores()
		sc := *workerCfg
		sc.KV = kv
		sc.Registry = db.Registry()
		if opts.Mode == client.ModeScaled || sc.ShardTotal > 1 {
			host, _ := os.Hostname()
			sc.LeaseCoordinator = compact.NewDistributedLeaseCoordinator(kv)
			sc.LeaseOwnerID = fmt.Sprintf("%s-%d", host, os.Getpid())
		}
		sup = compact.NewSupervisor(graph, vecs, evlog, sc, logger)
		sup.Start(context.Background())
		logger.Info("background workers started", "namespaces", sc.Namespaces)
	}

	logger.Info("contextdb started",
		"mode", opts.Mode,
		"grpc", cfg.GRPCAddr,
		"rest", cfg.RESTAddr,
		"observe", cfg.ObserveAddr,
		"auto_embed", opts.Embedder != nil,
		"workers", sup != nil,
	)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig

	logger.Info("shutting down...")
	if sup != nil {
		sup.Stop()
	}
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

func parseEnvFloat(key string, fallback float64) float64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	if v, err := strconv.ParseFloat(raw, 64); err == nil {
		return v
	}
	return fallback
}

func parseEnvDuration(key string, fallback time.Duration) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	if d, err := time.ParseDuration(raw); err == nil {
		return d
	}
	return fallback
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
