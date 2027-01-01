package store

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
)

// LagProbeFunc measures the current replication lag of a read replica.
type LagProbeFunc func(ctx context.Context) (time.Duration, error)

// ReplicaLagConfig tunes replica-lag health monitoring and primary fallback.
type ReplicaLagConfig struct {
	MaxLag        time.Duration // threshold above which reads fail over to primary
	ProbeInterval time.Duration // minimum interval between lag probes (default 2s)
	ProbeTimeout  time.Duration // per-probe timeout (default 1s)
}

// ReplicaLagStats summarizes current replica routing health and counters.
type ReplicaLagStats struct {
	Healthy       bool          `json:"healthy"`
	LastLag       time.Duration `json:"last_lag"`
	MaxLag        time.Duration `json:"max_lag"`
	ReplicaReads  int64         `json:"replica_reads"`
	FallbackReads int64         `json:"fallback_reads"`
	ProbeErrors   int64         `json:"probe_errors"`
	LastChecked   time.Time     `json:"last_checked,omitempty"`
}

// ReplicaLagMonitor caches replica lag checks and determines whether reads
// should route to the replica or fall back to primary.
type ReplicaLagMonitor struct {
	probe         LagProbeFunc
	maxLag        time.Duration
	probeInterval time.Duration
	probeTimeout  time.Duration
	nowFn         func() time.Time

	mu          sync.RWMutex
	healthy     bool
	lastLag     time.Duration
	lastChecked time.Time

	replicaReads  atomic.Int64
	fallbackReads atomic.Int64
	probeErrors   atomic.Int64
}

// NewReplicaLagMonitor builds a lag monitor with safe defaults.
func NewReplicaLagMonitor(probe LagProbeFunc, cfg ReplicaLagConfig) *ReplicaLagMonitor {
	if cfg.ProbeInterval <= 0 {
		cfg.ProbeInterval = 2 * time.Second
	}
	if cfg.ProbeTimeout <= 0 {
		cfg.ProbeTimeout = 1 * time.Second
	}
	return &ReplicaLagMonitor{
		probe:         probe,
		maxLag:        cfg.MaxLag,
		probeInterval: cfg.ProbeInterval,
		probeTimeout:  cfg.ProbeTimeout,
		nowFn:         time.Now,
		healthy:       true,
	}
}

// CheckNow forces an immediate lag probe and updates monitor state.
func (m *ReplicaLagMonitor) CheckNow(ctx context.Context) (time.Duration, error) {
	if m == nil || m.probe == nil {
		return 0, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	pctx, cancel := context.WithTimeout(ctx, m.probeTimeout)
	defer cancel()

	lag, err := m.probe(pctx)
	now := m.nowFn()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastChecked = now
	if err != nil {
		m.probeErrors.Add(1)
		m.healthy = false
		return 0, err
	}
	m.lastLag = lag
	m.healthy = m.maxLag <= 0 || lag <= m.maxLag
	return lag, nil
}

// UseReplica reports whether the read replica is within MaxLag. When the last
// probe is stale, it refreshes synchronously before deciding.
func (m *ReplicaLagMonitor) UseReplica(ctx context.Context) bool {
	if m == nil || m.probe == nil || m.maxLag <= 0 {
		if m != nil {
			m.replicaReads.Add(1)
		}
		return true
	}
	now := m.nowFn()
	m.mu.RLock()
	fresh := !m.lastChecked.IsZero() && now.Sub(m.lastChecked) < m.probeInterval
	healthy := m.healthy
	m.mu.RUnlock()

	if !fresh {
		_, _ = m.CheckNow(ctx)
		m.mu.RLock()
		healthy = m.healthy
		m.mu.RUnlock()
	}
	if healthy {
		m.replicaReads.Add(1)
		return true
	}
	m.fallbackReads.Add(1)
	return false
}

// Stats returns a point-in-time snapshot of routing metrics.
func (m *ReplicaLagMonitor) Stats() ReplicaLagStats {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return ReplicaLagStats{
		Healthy:       m.healthy,
		LastLag:       m.lastLag,
		MaxLag:        m.maxLag,
		ReplicaReads:  m.replicaReads.Load(),
		FallbackReads: m.fallbackReads.Load(),
		ProbeErrors:   m.probeErrors.Load(),
		LastChecked:   m.lastChecked,
	}
}

// LagAwareReadReplicaGraphStore routes reads to replica when replication lag
// is within budget and falls back automatically to primary when lag spikes or
// the replica probe fails.
type LagAwareReadReplicaGraphStore struct {
	primary GraphStore
	replica GraphStore
	monitor *ReplicaLagMonitor
}

// NewLagAwareReadReplicaGraphStore creates a lag-aware primary/replica GraphStore.
func NewLagAwareReadReplicaGraphStore(primary, replica GraphStore, monitor *ReplicaLagMonitor) *LagAwareReadReplicaGraphStore {
	if replica == nil {
		replica = primary
	}
	return &LagAwareReadReplicaGraphStore{primary: primary, replica: replica, monitor: monitor}
}

func (r *LagAwareReadReplicaGraphStore) reader(ctx context.Context) GraphStore {
	if r.monitor != nil && !r.monitor.UseReplica(ctx) {
		return r.primary
	}
	return r.replica
}

// Monitor returns the underlying ReplicaLagMonitor.
func (r *LagAwareReadReplicaGraphStore) Monitor() *ReplicaLagMonitor { return r.monitor }

// Writes -> primary
func (r *LagAwareReadReplicaGraphStore) UpsertNode(ctx context.Context, n core.Node) error {
	return r.primary.UpsertNode(ctx, n)
}
func (r *LagAwareReadReplicaGraphStore) TouchNode(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	return r.primary.TouchNode(ctx, ns, id, at)
}
func (r *LagAwareReadReplicaGraphStore) UpsertEdge(ctx context.Context, e core.Edge) error {
	return r.primary.UpsertEdge(ctx, e)
}
func (r *LagAwareReadReplicaGraphStore) InvalidateEdge(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	return r.primary.InvalidateEdge(ctx, ns, id, at)
}
func (r *LagAwareReadReplicaGraphStore) UpsertSource(ctx context.Context, s core.Source) error {
	return r.primary.UpsertSource(ctx, s)
}
func (r *LagAwareReadReplicaGraphStore) RetractNode(ctx context.Context, ns string, id uuid.UUID, reason string, at time.Time) error {
	return r.primary.RetractNode(ctx, ns, id, reason, at)
}
func (r *LagAwareReadReplicaGraphStore) UpdateCredibility(ctx context.Context, ns string, id uuid.UUID, delta float64) error {
	return r.primary.UpdateCredibility(ctx, ns, id, delta)
}
func (r *LagAwareReadReplicaGraphStore) GetNodeByFingerprint(ctx context.Context, ns, fp string) (*core.Node, error) {
	return r.primary.GetNodeByFingerprint(ctx, ns, fp)
}

// Reads -> lag-aware replica or primary fallback
func (r *LagAwareReadReplicaGraphStore) GetNode(ctx context.Context, ns string, id uuid.UUID) (*core.Node, error) {
	return r.reader(ctx).GetNode(ctx, ns, id)
}
func (r *LagAwareReadReplicaGraphStore) AsOf(ctx context.Context, ns string, id uuid.UUID, t time.Time) (*core.Node, error) {
	return r.reader(ctx).AsOf(ctx, ns, id, t)
}
func (r *LagAwareReadReplicaGraphStore) At(ctx context.Context, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error) {
	return r.reader(ctx).At(ctx, ns, id, validAt, knownAt)
}
func (r *LagAwareReadReplicaGraphStore) History(ctx context.Context, ns string, id uuid.UUID) ([]core.Node, error) {
	return r.reader(ctx).History(ctx, ns, id)
}
func (r *LagAwareReadReplicaGraphStore) GetEdges(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return r.reader(ctx).GetEdges(ctx, ns, nodeID)
}
func (r *LagAwareReadReplicaGraphStore) GetEdgesTo(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return r.reader(ctx).GetEdgesTo(ctx, ns, nodeID)
}
func (r *LagAwareReadReplicaGraphStore) EdgesFrom(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return r.reader(ctx).EdgesFrom(ctx, ns, nodeID, edgeTypes)
}
func (r *LagAwareReadReplicaGraphStore) EdgesTo(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return r.reader(ctx).EdgesTo(ctx, ns, nodeID, edgeTypes)
}
func (r *LagAwareReadReplicaGraphStore) Walk(ctx context.Context, q WalkQuery) ([]core.Node, error) {
	return r.reader(ctx).Walk(ctx, q)
}
func (r *LagAwareReadReplicaGraphStore) GetSourceByExternalID(ctx context.Context, ns, externalID string) (*core.Source, error) {
	return r.reader(ctx).GetSourceByExternalID(ctx, ns, externalID)
}
func (r *LagAwareReadReplicaGraphStore) Diff(ctx context.Context, ns string, t1, t2 time.Time) ([]NodeDiff, error) {
	return r.reader(ctx).Diff(ctx, ns, t1, t2)
}
func (r *LagAwareReadReplicaGraphStore) ValidAt(ctx context.Context, ns string, t time.Time, labels []string) ([]core.Node, error) {
	return r.reader(ctx).ValidAt(ctx, ns, t, labels)
}

func (r *LagAwareReadReplicaGraphStore) SearchText(ctx context.Context, q TextQuery) ([]core.ScoredNode, error) {
	target := r.reader(ctx)
	if li, ok := target.(LexicalIndex); ok {
		return li.SearchText(ctx, q)
	}
	nodes, err := target.ValidAt(ctx, q.Namespace, q.ValidAt, q.Labels)
	if err != nil {
		return nil, err
	}
	return RankTextCandidates(nodes, q), nil
}

func (r *LagAwareReadReplicaGraphStore) AllNodes(ctx context.Context, ns string) ([]core.Node, error) {
	type allNoder interface {
		AllNodes(ctx context.Context, ns string) ([]core.Node, error)
	}
	target := r.reader(ctx)
	if an, ok := target.(allNoder); ok {
		return an.AllNodes(ctx, ns)
	}
	return target.ValidAt(ctx, ns, time.Now(), nil)
}

func (r *LagAwareReadReplicaGraphStore) UpsertNodeIfVersion(ctx context.Context, n core.Node, expected uint64) (bool, error) {
	if cns, ok := r.primary.(ConditionalNodeStore); ok {
		return cns.UpsertNodeIfVersion(ctx, n, expected)
	}
	return false, fmt.Errorf("primary store does not support conditional upsert")
}

func (r *LagAwareReadReplicaGraphStore) UpsertNodeAndEdgeIfVersion(ctx context.Context, n core.Node, expected uint64, e core.Edge) (bool, error) {
	if anes, ok := r.primary.(AtomicNodeEdgeStore); ok {
		return anes.UpsertNodeAndEdgeIfVersion(ctx, n, expected, e)
	}
	return false, fmt.Errorf("primary store does not support atomic node+edge upsert")
}

func (r *LagAwareReadReplicaGraphStore) AcquireReviewLease(ctx context.Context, ns string) (func() error, error) {
	if rls, ok := r.primary.(ReviewLeaseStore); ok {
		return rls.AcquireReviewLease(ctx, ns)
	}
	return func() error { return nil }, nil
}

// LagAwareReadReplicaVectorIndex routes vector Search calls to replica while
// healthy and falls back to primary when replication lag exceeds budget.
type LagAwareReadReplicaVectorIndex struct {
	primary VectorIndex
	replica VectorIndex
	monitor *ReplicaLagMonitor
}

// NewLagAwareReadReplicaVectorIndex creates a lag-aware VectorIndex router.
func NewLagAwareReadReplicaVectorIndex(primary, replica VectorIndex, monitor *ReplicaLagMonitor) *LagAwareReadReplicaVectorIndex {
	if replica == nil {
		replica = primary
	}
	return &LagAwareReadReplicaVectorIndex{primary: primary, replica: replica, monitor: monitor}
}

func (r *LagAwareReadReplicaVectorIndex) Index(ctx context.Context, entry core.VectorEntry) error {
	return r.primary.Index(ctx, entry)
}

func (r *LagAwareReadReplicaVectorIndex) Delete(ctx context.Context, ns string, id uuid.UUID) error {
	return r.primary.Delete(ctx, ns, id)
}

func (r *LagAwareReadReplicaVectorIndex) DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error) {
	type nodeVectorDeleter interface {
		DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error)
	}
	if d, ok := r.primary.(nodeVectorDeleter); ok {
		return d.DeleteByNodeID(ctx, ns, nodeID)
	}
	if err := r.primary.Delete(ctx, ns, nodeID); err != nil {
		return 0, err
	}
	return 1, nil
}

func (r *LagAwareReadReplicaVectorIndex) Search(ctx context.Context, q VectorQuery) ([]core.ScoredNode, error) {
	if r.monitor != nil && !r.monitor.UseReplica(ctx) {
		return r.primary.Search(ctx, q)
	}
	return r.replica.Search(ctx, q)
}
