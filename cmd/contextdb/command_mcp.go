package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/antiartificial/contextdb/internal/mcp"
	"github.com/antiartificial/contextdb/internal/server"
	"github.com/antiartificial/contextdb/pkg/client"
)

func runMCP(args []string) {
	if len(args) == 0 || args[0] == "serve" {
		if len(args) > 0 {
			args = args[1:]
		}
		runMCPServe(args)
		return
	}
	fmt.Fprintf(os.Stderr, "contextdb mcp: unknown subcommand %q (expected: serve)\n", args[0])
	os.Exit(2)
}

func runMCPServe(args []string) {
	fs := flag.NewFlagSet("contextdb mcp serve", flag.ExitOnError)
	transport := fs.String("transport", getenv("CONTEXTDB_MCP_TRANSPORT", "stdio"), "MCP transport (stdio or http)")
	addr := fs.String("addr", getenv("CONTEXTDB_MCP_ADDR", "127.0.0.1:7703"), "HTTP listen address when --transport=http")
	remoteURL := fs.String("url", os.Getenv("CONTEXTDB_REST_URL"), "optional remote ContextDB REST URL (if set, forwards calls over HTTP)")
	token := fs.String("token", os.Getenv("CONTEXTDB_TOKEN"), "bearer token for remote ContextDB REST URL")
	authTokens := fs.String("auth-tokens", os.Getenv("CONTEXTDB_AUTH_TOKENS"), "optional JSON array of bearer tokens to guard HTTP MCP transport")
	mode := fs.String("mode", getenv("CONTEXTDB_MODE", "embedded"), "storage mode when running embedded (embedded, standard)")
	dataDir := fs.String("data-dir", os.Getenv("CONTEXTDB_DATA_DIR"), "BadgerDB data directory for embedded mode")
	dsn := fs.String("dsn", os.Getenv("CONTEXTDB_DSN"), "Postgres DSN for standard mode")
	embedProvider := fs.String("embed-provider", os.Getenv("CONTEXTDB_EMBED_PROVIDER"), "optional auto-embedding provider (openai, local)")
	embedBaseURL := fs.String("embed-base-url", os.Getenv("CONTEXTDB_EMBED_BASE_URL"), "optional auto-embedding endpoint base URL")
	embedModel := fs.String("embed-model", getenv("CONTEXTDB_EMBED_MODEL", "text-embedding-3-small"), "auto-embedding model name")
	embedDims := fs.Int("embed-dimensions", parseEnvInt("CONTEXTDB_EMBED_DIMENSIONS", 1536), "auto-embedding vector dimensions")
	_ = fs.Parse(args)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var backend mcp.Backend
	if strings.TrimSpace(*remoteURL) != "" {
		backend = mcp.NewHTTPBackend(*remoteURL, *token, nil)
	} else {
		embedder, err := buildServerEmbedder(*embedProvider, *embedBaseURL, *embedModel, *embedDims)
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb mcp serve: configure embedder: %v\n", err)
			os.Exit(2)
		}
		db, err := client.Open(client.Options{
			Mode:       client.Mode(*mode),
			DataDir:    *dataDir,
			DSN:        *dsn,
			Embedder:   embedder,
			EmbedModel: *embedModel,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "contextdb mcp serve: open database: %v\n", err)
			os.Exit(1)
		}
		defer db.Close()
		backend = mcp.NewEmbeddedBackend(db)
	}

	mcpSrv := mcp.NewServer(backend)

	switch strings.ToLower(strings.TrimSpace(*transport)) {
	case "stdio":
		if err := mcpSrv.ServeStdio(ctx, os.Stdin, os.Stdout); err != nil && ctx.Err() == nil {
			fmt.Fprintf(os.Stderr, "contextdb mcp serve: %v\n", err)
			os.Exit(1)
		}
	case "http":
		var handler http.Handler = mcpSrv.HTTPHandler()
		if strings.TrimSpace(*authTokens) != "" {
			reg, err := server.NewTokenRegistry(*authTokens)
			if err != nil {
				fmt.Fprintf(os.Stderr, "contextdb mcp serve: auth tokens: %v\n", err)
				os.Exit(2)
			}
			handler = reg.Middleware(handler)
		}
		httpSrv := &http.Server{
			Addr:              *addr,
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       120 * time.Second,
		}
		go func() {
			<-ctx.Done()
			shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = httpSrv.Shutdown(shutCtx)
		}()
		fmt.Fprintf(os.Stderr, "contextdb mcp HTTP listening on %s/mcp\n", *addr)
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fmt.Fprintf(os.Stderr, "contextdb mcp serve: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "contextdb mcp serve: unsupported transport %q (expected stdio or http)\n", *transport)
		os.Exit(2)
	}
}
