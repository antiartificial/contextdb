package compact

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/extract"
	"github.com/antiartificial/contextdb/internal/observe"
	"github.com/antiartificial/contextdb/internal/store"
)

// SupervisorConfig configures server-managed background maintenance workers.
// Any interval < 0 disables that specific worker; 0 uses its default.
type SupervisorConfig struct {
	Namespaces            []string
	ConsolidationInterval time.Duration
	RecallInterval        time.Duration
	CompactionInterval    time.Duration
	CalibrationInterval   time.Duration // 0 disables unless KV is provided with positive interval
	KV                    store.KVStore
	LLM                   extract.Provider
	Registry              *observe.Registry
	LeaseCoordinator      *DistributedLeaseCoordinator
	LeaseOwnerID          string
	LeaseTTL              time.Duration
	ShardIndex            int
	ShardTotal            int
}

func (c SupervisorConfig) withDefaults() SupervisorConfig {
	if c.ConsolidationInterval == 0 {
		c.ConsolidationInterval = 30 * time.Minute
	}
	if c.RecallInterval == 0 {
		c.RecallInterval = 1 * time.Hour
	}
	if c.CompactionInterval == 0 {
		c.CompactionInterval = 5 * time.Minute
	}
	return c
}

// Supervisor manages consolidation, SM-2 active recall, and RAPTOR compaction
// inside contextdb serve. When the underlying GraphStore implements
// store.ReviewLeaseStore (such as PostgreSQL), cycles acquire an exclusive
// per-(worker, namespace) lease so only one replica runs a given cycle at once.
type Supervisor struct {
	graph        store.GraphStore
	vecs         store.VectorIndex
	log          store.EventLog
	config       SupervisorConfig
	logger       *slog.Logger
	consolidator *Consolidator
	recall       *RecallWorker
	compactor    *Worker
	calibrator   *CalibrationWorker

	cyclesTotal       *observe.Counter
	errorsTotal       *observe.Counter
	leaseSkippedTotal *observe.Counter
	cycleDurationUs   *observe.Histogram

	mu      sync.Mutex
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	running bool
}

// NewSupervisor constructs a lifecycle-managed worker supervisor.
func NewSupervisor(
	graph store.GraphStore,
	vecs store.VectorIndex,
	log store.EventLog,
	cfg SupervisorConfig,
	logger *slog.Logger,
) *Supervisor {
	cfg = cfg.withDefaults()
	if logger == nil {
		logger = slog.Default()
	}
	cleanNS := make([]string, 0, len(cfg.Namespaces))
	for _, ns := range cfg.Namespaces {
		if s := strings.TrimSpace(ns); s != "" {
			cleanNS = append(cleanNS, s)
		}
	}
	if cfg.ShardTotal > 1 {
		cleanNS = PartitionNamespaces(cleanNS, cfg.ShardIndex, cfg.ShardTotal)
	}
	cfg.Namespaces = cleanNS

	s := &Supervisor{
		graph:  graph,
		vecs:   vecs,
		log:    log,
		config: cfg,
		logger: logger,
	}
	if cfg.ConsolidationInterval > 0 {
		s.consolidator = NewConsolidator(graph, vecs, log, cfg.LLM, ConsolidationConfig{
			Interval:   cfg.ConsolidationInterval,
			Namespaces: cleanNS,
		}, logger)
	}
	if cfg.RecallInterval > 0 {
		s.recall = NewRecallWorker(graph, vecs, RecallConfig{
			Interval:   cfg.RecallInterval,
			Namespaces: cleanNS,
		}, logger)
	}
	if cfg.CompactionInterval > 0 {
		s.compactor = NewWorker(graph, vecs, log, cfg.LLM, RaptorConfig{
			Interval:   cfg.CompactionInterval,
			Namespaces: cleanNS,
		}, logger)
	}
	if cfg.CalibrationInterval > 0 && cfg.KV != nil {
		s.calibrator = NewCalibrationWorker(log, cfg.KV, 10, logger)
	}
	if cfg.Registry != nil {
		s.cyclesTotal = cfg.Registry.GetOrNewCounter("contextdb_worker_cycles_total", "Total completed background worker namespace cycles")
		s.errorsTotal = cfg.Registry.GetOrNewCounter("contextdb_worker_errors_total", "Total failed background worker namespace cycles")
		s.leaseSkippedTotal = cfg.Registry.GetOrNewCounter("contextdb_worker_lease_skipped_total", "Total background worker cycles skipped because another replica held the lease")
		s.cycleDurationUs = cfg.Registry.GetOrNewHistogram("contextdb_worker_cycle_duration_us", "Background worker namespace cycle duration in microseconds", observe.DefaultLatencyBuckets)
	}
	return s
}

// Start launches all enabled background worker loops. Safe to call once;
// subsequent calls while running are no-ops.
func (s *Supervisor) Start(parent context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || len(s.config.Namespaces) == 0 {
		return
	}
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.running = true

	if s.consolidator != nil {
		s.startLoop(ctx, "consolidation", s.config.ConsolidationInterval, s.consolidator.processNamespace)
	}
	if s.recall != nil {
		s.startLoop(ctx, "recall", s.config.RecallInterval, s.recall.processCycle)
	}
	if s.compactor != nil {
		s.startLoop(ctx, "compaction", s.config.CompactionInterval, s.compactor.processNamespace)
	}
	if s.calibrator != nil {
		s.startLoop(ctx, "calibration", s.config.CalibrationInterval, func(c context.Context, ns string) error {
			_, err := s.calibrator.FitNamespace(c, ns)
			return err
		})
	}
}

// Stop cancels all worker loops and waits for in-flight cycles to finish.
func (s *Supervisor) Stop() {
	s.mu.Lock()
	if !s.running {
		s.mu.Unlock()
		return
	}
	cancel := s.cancel
	s.running = false
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	s.wg.Wait()
}

// RunOnce executes a single coordinated pass of all enabled workers across all
// configured namespaces. Useful for tests and deterministic maintenance hooks.
func (s *Supervisor) RunOnce(ctx context.Context) {
	for _, ns := range s.config.Namespaces {
		if s.consolidator != nil {
			s.runLeased(ctx, "consolidation", ns, s.consolidator.processNamespace)
		}
		if s.recall != nil {
			s.runLeased(ctx, "recall", ns, s.recall.processCycle)
		}
		if s.compactor != nil {
			s.runLeased(ctx, "compaction", ns, s.compactor.processNamespace)
		}
		if s.calibrator != nil {
			s.runLeased(ctx, "calibration", ns, func(c context.Context, n string) error {
				_, err := s.calibrator.FitNamespace(c, n)
				return err
			})
		}
	}
}

func (s *Supervisor) startLoop(ctx context.Context, name string, interval time.Duration, fn func(context.Context, string) error) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				for _, ns := range s.config.Namespaces {
					if ctx.Err() != nil {
						return
					}
					s.runLeased(ctx, name, ns, fn)
				}
			}
		}
	}()
}

func (s *Supervisor) runLeased(ctx context.Context, worker, ns string, fn func(context.Context, string) error) {
	if s.config.LeaseCoordinator != nil {
		key := "worker:" + worker + ":" + ns
		owner := s.config.LeaseOwnerID
		if owner == "" {
			owner = "supervisor"
		}
		ttl := s.config.LeaseTTL
		if ttl <= 0 {
			ttl = 60 * time.Second
		}
		acquired, err := s.config.LeaseCoordinator.Acquire(ctx, key, owner, ttl)
		if err != nil {
			if s.errorsTotal != nil {
				s.errorsTotal.Inc()
			}
			s.logger.Warn("distributed worker lease error", "worker", worker, "namespace", ns, "error", err)
			return
		}
		if !acquired {
			if s.leaseSkippedTotal != nil {
				s.leaseSkippedTotal.Inc()
			}
			s.logger.Debug("distributed worker lease busy; skipping cycle", "worker", worker, "namespace", ns)
			return
		}
		defer func() {
			_ = s.config.LeaseCoordinator.Release(context.Background(), key, owner)
		}()
	} else if leases, ok := s.graph.(store.ReviewLeaseStore); ok {
		key := "worker:" + worker + ":" + ns
		release, err := leases.AcquireReviewLease(ctx, key)
		if errors.Is(err, store.ErrReviewLeaseBusy) {
			if s.leaseSkippedTotal != nil {
				s.leaseSkippedTotal.Inc()
			}
			s.logger.Debug("background worker lease busy; skipping cycle", "worker", worker, "namespace", ns)
			return
		}
		if err != nil {
			if s.errorsTotal != nil {
				s.errorsTotal.Inc()
			}
			s.logger.Warn("background worker lease error", "worker", worker, "namespace", ns, "error", err)
			return
		}
		defer func() {
			if err := release(); err != nil {
				s.logger.Warn("background worker lease release failed", "worker", worker, "namespace", ns, "error", err)
			}
		}()
	}

	start := time.Now()
	err := fn(ctx, ns)
	if s.cycleDurationUs != nil {
		s.cycleDurationUs.ObserveDuration(time.Since(start))
	}
	if err != nil {
		if s.errorsTotal != nil {
			s.errorsTotal.Inc()
		}
		s.logger.Warn("background worker cycle failed", "worker", worker, "namespace", ns, "error", err)
		return
	}
	if s.cyclesTotal != nil {
		s.cyclesTotal.Inc()
	}
}
