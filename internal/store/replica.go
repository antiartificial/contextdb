package store

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
)

// ReadReplicaGraphStore splits read queries to a read-only replica GraphStore
// while routing all mutations, version-checked upserts, and coordination leases
// to the primary GraphStore.
type ReadReplicaGraphStore struct {
	primary GraphStore
	replica GraphStore
}

// NewReadReplicaGraphStore creates a primary/replica GraphStore router.
func NewReadReplicaGraphStore(primary, replica GraphStore) *ReadReplicaGraphStore {
	if replica == nil {
		replica = primary
	}
	return &ReadReplicaGraphStore{primary: primary, replica: replica}
}

// Writes -> primary
func (r *ReadReplicaGraphStore) UpsertNode(ctx context.Context, n core.Node) error {
	return r.primary.UpsertNode(ctx, n)
}
func (r *ReadReplicaGraphStore) TouchNode(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	return r.primary.TouchNode(ctx, ns, id, at)
}
func (r *ReadReplicaGraphStore) UpsertEdge(ctx context.Context, e core.Edge) error {
	return r.primary.UpsertEdge(ctx, e)
}
func (r *ReadReplicaGraphStore) InvalidateEdge(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	return r.primary.InvalidateEdge(ctx, ns, id, at)
}
func (r *ReadReplicaGraphStore) UpsertSource(ctx context.Context, s core.Source) error {
	return r.primary.UpsertSource(ctx, s)
}
func (r *ReadReplicaGraphStore) RetractNode(ctx context.Context, ns string, id uuid.UUID, reason string, at time.Time) error {
	return r.primary.RetractNode(ctx, ns, id, reason, at)
}
func (r *ReadReplicaGraphStore) UpdateCredibility(ctx context.Context, ns string, id uuid.UUID, delta float64) error {
	return r.primary.UpdateCredibility(ctx, ns, id, delta)
}

// Reads -> replica
func (r *ReadReplicaGraphStore) GetNode(ctx context.Context, ns string, id uuid.UUID) (*core.Node, error) {
	return r.replica.GetNode(ctx, ns, id)
}
func (r *ReadReplicaGraphStore) GetNodeByFingerprint(ctx context.Context, ns, fp string) (*core.Node, error) {
	return r.primary.GetNodeByFingerprint(ctx, ns, fp) // dedup checks primary to prevent replica lag duplicates
}
func (r *ReadReplicaGraphStore) AsOf(ctx context.Context, ns string, id uuid.UUID, t time.Time) (*core.Node, error) {
	return r.replica.AsOf(ctx, ns, id, t)
}
func (r *ReadReplicaGraphStore) At(ctx context.Context, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error) {
	return r.replica.At(ctx, ns, id, validAt, knownAt)
}
func (r *ReadReplicaGraphStore) History(ctx context.Context, ns string, id uuid.UUID) ([]core.Node, error) {
	return r.replica.History(ctx, ns, id)
}
func (r *ReadReplicaGraphStore) GetEdges(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return r.replica.GetEdges(ctx, ns, nodeID)
}
func (r *ReadReplicaGraphStore) GetEdgesTo(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return r.replica.GetEdgesTo(ctx, ns, nodeID)
}
func (r *ReadReplicaGraphStore) EdgesFrom(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return r.replica.EdgesFrom(ctx, ns, nodeID, edgeTypes)
}
func (r *ReadReplicaGraphStore) EdgesTo(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return r.replica.EdgesTo(ctx, ns, nodeID, edgeTypes)
}
func (r *ReadReplicaGraphStore) Walk(ctx context.Context, q WalkQuery) ([]core.Node, error) {
	return r.replica.Walk(ctx, q)
}
func (r *ReadReplicaGraphStore) GetSourceByExternalID(ctx context.Context, ns, externalID string) (*core.Source, error) {
	return r.replica.GetSourceByExternalID(ctx, ns, externalID)
}
func (r *ReadReplicaGraphStore) Diff(ctx context.Context, ns string, t1, t2 time.Time) ([]NodeDiff, error) {
	return r.replica.Diff(ctx, ns, t1, t2)
}
func (r *ReadReplicaGraphStore) ValidAt(ctx context.Context, ns string, t time.Time, labels []string) ([]core.Node, error) {
	return r.replica.ValidAt(ctx, ns, t, labels)
}

// Optional extended interfaces.
func (r *ReadReplicaGraphStore) SearchText(ctx context.Context, q TextQuery) ([]core.ScoredNode, error) {
	if li, ok := r.replica.(LexicalIndex); ok {
		return li.SearchText(ctx, q)
	}
	if li, ok := r.primary.(LexicalIndex); ok {
		return li.SearchText(ctx, q)
	}
	nodes, err := r.replica.ValidAt(ctx, q.Namespace, q.ValidAt, q.Labels)
	if err != nil {
		return nil, err
	}
	return RankTextCandidates(nodes, q), nil
}

func (r *ReadReplicaGraphStore) AllNodes(ctx context.Context, ns string) ([]core.Node, error) {
	type allNoder interface {
		AllNodes(ctx context.Context, ns string) ([]core.Node, error)
	}
	if an, ok := r.replica.(allNoder); ok {
		return an.AllNodes(ctx, ns)
	}
	return r.replica.ValidAt(ctx, ns, time.Now(), nil)
}

func (r *ReadReplicaGraphStore) UpsertNodeIfVersion(ctx context.Context, n core.Node, expected uint64) (bool, error) {
	if cns, ok := r.primary.(ConditionalNodeStore); ok {
		return cns.UpsertNodeIfVersion(ctx, n, expected)
	}
	return false, fmt.Errorf("primary store does not support conditional upsert")
}

func (r *ReadReplicaGraphStore) UpsertNodeAndEdgeIfVersion(ctx context.Context, n core.Node, expected uint64, e core.Edge) (bool, error) {
	if anes, ok := r.primary.(AtomicNodeEdgeStore); ok {
		return anes.UpsertNodeAndEdgeIfVersion(ctx, n, expected, e)
	}
	return false, fmt.Errorf("primary store does not support atomic node+edge upsert")
}

func (r *ReadReplicaGraphStore) AcquireReviewLease(ctx context.Context, ns string) (func() error, error) {
	if rls, ok := r.primary.(ReviewLeaseStore); ok {
		return rls.AcquireReviewLease(ctx, ns)
	}
	return func() error { return nil }, nil
}

// ReadReplicaVectorIndex routes vector Search calls to replica and Index/Delete to primary.
type ReadReplicaVectorIndex struct {
	primary VectorIndex
	replica VectorIndex
}

// NewReadReplicaVectorIndex creates a primary/replica VectorIndex router.
func NewReadReplicaVectorIndex(primary, replica VectorIndex) *ReadReplicaVectorIndex {
	if replica == nil {
		replica = primary
	}
	return &ReadReplicaVectorIndex{primary: primary, replica: replica}
}

func (r *ReadReplicaVectorIndex) Index(ctx context.Context, entry core.VectorEntry) error {
	return r.primary.Index(ctx, entry)
}

func (r *ReadReplicaVectorIndex) Delete(ctx context.Context, ns string, id uuid.UUID) error {
	return r.primary.Delete(ctx, ns, id)
}

func (r *ReadReplicaVectorIndex) DeleteByNodeID(ctx context.Context, ns string, nodeID uuid.UUID) (int, error) {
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

func (r *ReadReplicaVectorIndex) Search(ctx context.Context, q VectorQuery) ([]core.ScoredNode, error) {
	return r.replica.Search(ctx, q)
}
