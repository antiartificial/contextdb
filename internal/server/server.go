package server

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	"github.com/antiartificial/contextdb/internal/admin"
	"github.com/antiartificial/contextdb/internal/federation"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/pkg/client"
)

const (
	defaultMaxBodyBytes   = 4 << 20 // 4 MiB
	defaultReadHeaderTime = 10 * time.Second
	defaultReadTime       = 30 * time.Second
	defaultWriteTime      = 60 * time.Second
	defaultIdleTime       = 120 * time.Second
)

// Config configures the unified server.
type Config struct {
	GRPCAddr     string // default: "127.0.0.1:7700"
	RESTAddr     string // default: "127.0.0.1:7701"
	ObserveAddr  string // default: "127.0.0.1:7702"
	Federation   federation.Config
	AuthTokens   string
	TLSCertFile  string
	TLSKeyFile   string
	CORSOrigins  []string
	MaxBodyBytes int64
}

func (c Config) withDefaults() Config {
	if c.GRPCAddr == "" {
		c.GRPCAddr = "127.0.0.1:7700"
	}
	if c.RESTAddr == "" {
		c.RESTAddr = "127.0.0.1:7701"
	}
	if c.ObserveAddr == "" {
		c.ObserveAddr = "127.0.0.1:7702"
	}
	if c.MaxBodyBytes <= 0 {
		c.MaxBodyBytes = defaultMaxBodyBytes
	}
	return c
}

// Server manages gRPC, REST, and observability listeners.
type Server struct {
	db     *client.DB
	reg    *observe.Registry
	config Config
	logger *slog.Logger
	auth   *TokenRegistry

	grpcServer *grpc.Server
	restServer *http.Server
	obsServer  *http.Server
	federation *federation.Federation
}

// New creates a new Server.
func New(db *client.DB, reg *observe.Registry, cfg Config, logger *slog.Logger) *Server {
	cfg = cfg.withDefaults()
	if logger == nil {
		logger = slog.Default()
	}
	auth, _ := NewTokenRegistry(cfg.AuthTokens)
	return &Server{
		db:     db,
		reg:    reg,
		config: cfg,
		logger: logger,
		auth:   auth,
	}
}

// Start starts all server listeners. Non-blocking.
func (s *Server) Start() error {
	if s.config.AuthTokens != "" {
		var err error
		if s.auth, err = NewTokenRegistry(s.config.AuthTokens); err != nil {
			return fmt.Errorf("configure auth: %w", err)
		}
	}
	useTLS := strings.TrimSpace(s.config.TLSCertFile) != "" || strings.TrimSpace(s.config.TLSKeyFile) != ""
	var grpcOpts []grpc.ServerOption
	if useTLS {
		if strings.TrimSpace(s.config.TLSCertFile) == "" || strings.TrimSpace(s.config.TLSKeyFile) == "" {
			return fmt.Errorf("both TLSCertFile and TLSKeyFile are required for TLS")
		}
		creds, err := credentials.NewServerTLSFromFile(s.config.TLSCertFile, s.config.TLSKeyFile)
		if err != nil {
			return fmt.Errorf("configure tls: %w", err)
		}
		grpcOpts = append(grpcOpts, grpc.Creds(creds))
	}

	// Bind every configured listener before serving any request. This makes a
	// port conflict an immediate startup error and avoids a partially running
	// server when REST or observability cannot bind.
	grpcLis, err := net.Listen("tcp", s.config.GRPCAddr)
	if err != nil {
		return fmt.Errorf("listen grpc %s: %w", s.config.GRPCAddr, err)
	}
	restLis, err := net.Listen("tcp", s.config.RESTAddr)
	if err != nil {
		_ = grpcLis.Close()
		return fmt.Errorf("listen rest %s: %w", s.config.RESTAddr, err)
	}
	var obsLis net.Listener
	if s.reg != nil {
		obsLis, err = net.Listen("tcp", s.config.ObserveAddr)
		if err != nil {
			_ = restLis.Close()
			_ = grpcLis.Close()
			return fmt.Errorf("listen observe %s: %w", s.config.ObserveAddr, err)
		}
	}

	// Start optional federation before exposing any request listener.
	if s.config.Federation.Enabled {
		graph, vecs, _, log := s.db.Stores()
		f := federation.New(graph, vecs, log, s.config.Federation, s.logger)
		if err := f.Start(context.Background()); err != nil {
			_ = grpcLis.Close()
			_ = restLis.Close()
			if obsLis != nil {
				_ = obsLis.Close()
			}
			return fmt.Errorf("start federation: %w", err)
		}
		s.federation = f
	}

	// gRPC server
	grpcOpts = append(grpcOpts,
		grpc.ChainUnaryInterceptor(s.auth.GRPCInterceptor(), TenantInterceptor()),
		grpc.ChainStreamInterceptor(s.auth.GRPCStreamInterceptor(), TenantStreamInterceptor()),
		FormatGRPCCodec(),
	)
	s.grpcServer = grpc.NewServer(grpcOpts...)
	grpcSvc := NewGRPCService(s.db)
	grpcSvc.Register(s.grpcServer)

	go func() {
		s.logger.Info("gRPC server started", "addr", s.config.GRPCAddr, "tls", useTLS)
		if err := s.grpcServer.Serve(grpcLis); err != nil {
			s.logger.Error("gRPC server error", "error", err)
		}
	}()

	// REST server
	restSvc := NewRESTServer(s.db)
	restHandler := corsMiddleware(s.config.CORSOrigins,
		maxBodyBytesMiddleware(s.config.MaxBodyBytes,
			s.auth.Middleware(TenantMiddleware(restSvc.Handler())),
		),
	)
	s.restServer = &http.Server{
		Addr:              s.config.RESTAddr,
		Handler:           restHandler,
		ReadHeaderTimeout: defaultReadHeaderTime,
		ReadTimeout:       defaultReadTime,
		WriteTimeout:      defaultWriteTime,
		IdleTimeout:       defaultIdleTime,
	}
	go func() {
		s.logger.Info("REST server started", "addr", s.config.RESTAddr, "tls", useTLS)
		var serveErr error
		if useTLS {
			serveErr = s.restServer.ServeTLS(restLis, s.config.TLSCertFile, s.config.TLSKeyFile)
		} else {
			serveErr = s.restServer.Serve(restLis)
		}
		if serveErr != nil && serveErr != http.ErrServerClosed {
			s.logger.Error("REST server error", "error", serveErr)
		}
	}()

	// Observe server (metrics, pprof, health, admin UI)
	if s.reg != nil {
		obsMux := http.NewServeMux()
		obsMux.Handle("/", observe.HandlerWithDB(s.reg, s.db))
		obsMux.Handle("/admin/", admin.NewWithTenant(s.db, TenantFromContext))
		obsHandler := corsMiddleware(s.config.CORSOrigins,
			maxBodyBytesMiddleware(s.config.MaxBodyBytes,
				s.auth.Middleware(TenantMiddleware(obsMux)),
			),
		)
		s.obsServer = &http.Server{
			Addr:              s.config.ObserveAddr,
			Handler:           obsHandler,
			ReadHeaderTimeout: defaultReadHeaderTime,
			ReadTimeout:       defaultReadTime,
			WriteTimeout:      defaultWriteTime,
			IdleTimeout:       defaultIdleTime,
		}
		go func() {
			s.logger.Info("observe server started", "addr", s.config.ObserveAddr, "tls", useTLS)
			var serveErr error
			if useTLS {
				serveErr = s.obsServer.ServeTLS(obsLis, s.config.TLSCertFile, s.config.TLSKeyFile)
			} else {
				serveErr = s.obsServer.Serve(obsLis)
			}
			if serveErr != nil && serveErr != http.ErrServerClosed {
				s.logger.Error("observe server error", "error", serveErr)
			}
		}()
	}

	return nil
}

func maxBodyBytesMiddleware(limit int64, next http.Handler) http.Handler {
	if limit <= 0 {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

func corsMiddleware(origins []string, next http.Handler) http.Handler {
	if len(origins) == 0 {
		return next
	}
	allowed := make(map[string]bool, len(origins))
	wildcard := false
	for _, o := range origins {
		o = strings.TrimSpace(o)
		if o == "*" {
			wildcard = true
		} else if o != "" {
			allowed[o] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" && (wildcard || allowed[origin]) {
			if wildcard {
				w.Header().Set("Access-Control-Allow-Origin", "*")
			} else {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Add("Vary", "Origin")
			}
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Tenant-ID")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Stop gracefully shuts down all servers.
func (s *Server) Stop() {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	if s.grpcServer != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.grpcServer.GracefulStop()
		}()
	}
	if s.restServer != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.restServer.Shutdown(ctx)
		}()
	}
	if s.obsServer != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = s.obsServer.Shutdown(ctx)
		}()
	}

	if s.federation != nil {
		wg.Add(1)
		go func() { defer wg.Done(); s.federation.Stop() }()
	}

	stopped := make(chan struct{})
	go func() {
		wg.Wait()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-ctx.Done():
		if s.grpcServer != nil {
			s.grpcServer.Stop()
		}
		if s.restServer != nil {
			_ = s.restServer.Close()
		}
		if s.obsServer != nil {
			_ = s.obsServer.Close()
		}
	}
	s.logger.Info("all servers stopped")
}
