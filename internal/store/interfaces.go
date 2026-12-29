package store

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
)

// GraphStore manages nodes and edges with full bi-temporal semantics.
// All writes are non-destructive — invalidation sets a timestamp rather
// than removing data so temporal queries remain correct.
type GraphStore interface {
	// UpsertNode writes a node, creating or incrementing its version.
	UpsertNode(ctx context.Context, n core.Node) error

	// GetNode returns the current (highest-version) node by ID.
	GetNode(ctx context.Context, ns string, id uuid.UUID) (*core.Node, error)

	// GetNodeByFingerprint returns the current valid node matching a content
	// fingerprint in a namespace. Returns nil, nil when no match exists.
	GetNodeByFingerprint(ctx context.Context, ns, fingerprint string) (*core.Node, error)

	// TouchNode records that an existing node was observed again by updating its
	// transaction time without changing its semantic content.
	TouchNode(ctx context.Context, ns string, id uuid.UUID, at time.Time) error

	// AsOf is the legacy single-anchor lookup. At is the explicit bitemporal
	// lookup used by retrieval.
	AsOf(ctx context.Context, ns string, id uuid.UUID, t time.Time) (*core.Node, error)

	// At returns the node version known at knownAt if valid at validAt.
	At(ctx context.Context, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error)

	// History returns all versions of a node, oldest first.
	History(ctx context.Context, ns string, id uuid.UUID) ([]core.Node, error)

	// UpsertEdge writes an edge.
	UpsertEdge(ctx context.Context, e core.Edge) error

	// InvalidateEdge sets InvalidatedAt on an edge (non-destructive delete).
	InvalidateEdge(ctx context.Context, ns string, id uuid.UUID, at time.Time) error

	// GetEdges returns all currently active edges originating from nodeID.
	GetEdges(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error)

	// GetEdgesTo returns all currently active edges pointing at nodeID.
	GetEdgesTo(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error)

	// EdgesFrom returns all currently active edges originating from nodeID.
	// edgeTypes filters by type; nil = all types.
	EdgesFrom(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error)

	// EdgesTo returns all currently active edges pointing at nodeID.
	EdgesTo(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error)

	// Walk traverses the graph from seed nodes according to the query params.
	Walk(ctx context.Context, q WalkQuery) ([]core.Node, error)

	// UpsertSource writes a source record.
	UpsertSource(ctx context.Context, s core.Source) error

	// GetSource returns a source by external ID.
	GetSourceByExternalID(ctx context.Context, ns, externalID string) (*core.Source, error)

	// RetractNode marks a node as retracted by setting ValidUntil on its
	// current version and creating a "retracted" edge. The node remains
	// in history for temporal queries. reason is stored in edge properties.
	RetractNode(ctx context.Context, ns string, id uuid.UUID, reason string, at time.Time) error

	// UpdateCredibility applies a delta to a source's credibility score,
	// clamped to [0, 1].
	UpdateCredibility(ctx context.Context, ns string, id uuid.UUID, delta float64) error

	// Diff returns nodes that changed between t1 and t2 (by transaction time).
	// Returns added, modified, and removed nodes as NodeDiff entries.
	Diff(ctx context.Context, ns string, t1, t2 time.Time) ([]NodeDiff, error)

	// ValidAt returns all nodes that were valid at the given time.
	// Labels optionally filters results. If labels is nil, all valid nodes are returned.
	ValidAt(ctx context.Context, ns string, t time.Time, labels []string) ([]core.Node, error)
}

// ConditionalNodeStore supports optimistic, version-checked node edits.
// A false result means the caller must reload the node and retry its edit.
type ConditionalNodeStore interface {
	UpsertNodeIfVersion(ctx context.Context, n core.Node, expectedVersion uint64) (bool, error)
}

// AtomicNodeEdgeStore commits a version-checked node update and its audit edge
// together. A false result means the node version changed before the commit.
type AtomicNodeEdgeStore interface {
	UpsertNodeAndEdgeIfVersion(ctx context.Context, n core.Node, expectedVersion uint64, edge core.Edge) (bool, error)
}

// ReviewLeaseStore is optionally implemented by graph backends that can
// serialize review-worker cycles across processes. A busy lease returns
// ErrReviewLeaseBusy. The caller must invoke the returned release function.
type ReviewLeaseStore interface {
	AcquireReviewLease(ctx context.Context, namespace string) (release func() error, err error)
}

// NodeDiff represents a change between two points in time.
type NodeDiff struct {
	Node   core.Node
	Change DiffChange
}

// DiffChange describes the type of change.
type DiffChange string

const (
	DiffAdded    DiffChange = "added"
	DiffModified DiffChange = "modified"
	DiffRemoved  DiffChange = "removed"
)

// WalkQuery parameterises a graph traversal.
type WalkQuery struct {
	Namespace string
	SeedIDs   []uuid.UUID
	EdgeTypes []string // nil = all types
	MaxDepth  int
	Strategy  TraversalStrategy
	AsOf      time.Time // zero = now
	KnownAt   time.Time // transaction-time cutoff; zero = now
	MinWeight float64   // prune edges below this weight; 0 = no pruning
}

// TraversalStrategy selects the graph walk algorithm.
type TraversalStrategy string

const (
	StrategyBFS         TraversalStrategy = "bfs"
	StrategyWaterCircle TraversalStrategy = "water_circle"
	StrategyBeam        TraversalStrategy = "beam"
)

// VectorIndex manages embedding vectors and ANN search.
type VectorIndex interface {
	// Index stores or replaces a vector entry.
	Index(ctx context.Context, entry core.VectorEntry) error

	// Delete removes a vector entry by ID.
	Delete(ctx context.Context, ns string, id uuid.UUID) error

	// Search returns the top-K most similar entries to the query vector.
	// filter is an optional label/property predicate (nil = no filter).
	Search(ctx context.Context, q VectorQuery) ([]core.ScoredNode, error)
}

// LexicalIndex finds text candidates before retrieval applies its common
// temporal, source, label, and score contract. Implementations must return
// versions visible at both query times and stay within the namespace.
type LexicalIndex interface {
	SearchText(ctx context.Context, q TextQuery) ([]core.ScoredNode, error)
}

type TextQuery struct {
	Namespace string
	Text      string
	TopK      int
	Labels    []string
	ValidAt   time.Time
	KnownAt   time.Time
}

// VectorQuery parameterises an ANN search.
type VectorQuery struct {
	Namespace string
	Vector    []float32
	TopK      int
	Labels    []string  // if non-empty, only return nodes carrying all labels
	AsOf      time.Time // temporal anchor; zero = now
	KnownAt   time.Time // transaction-time cutoff; zero = now
}

// KVStore is the hot cache for active namespace context.
type KVStore interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, val []byte, ttlSeconds int) error
	Delete(ctx context.Context, key string) error
}

// EventLog is an append-only write-ahead log used by compaction workers.
type EventLog interface {
	Append(ctx context.Context, event Event) error
	Since(ctx context.Context, ns string, after time.Time) ([]Event, error)
	MarkProcessed(ctx context.Context, eventID uuid.UUID) error
	// SinceAll returns all events after the given time, regardless of Processed state.
	// Used by audit and replay callers to ensure no events are missed.
	SinceAll(ctx context.Context, ns string, after time.Time) ([]Event, error)
}

// EventLookup is optionally implemented by EventLog backends to support
// indexed point lookups without scanning an entire namespace log.
type EventLookup interface {
	HasEvent(ctx context.Context, ns string, id uuid.UUID) (bool, error)
	WriteIntentEvents(ctx context.Context, ns string, operationID uuid.UUID) ([]Event, error)
}

// EventType enumerates the kinds of writes recorded in the event log.
type EventType string

const (
	EventNodeUpsert             EventType = "node_upsert"
	EventEdgeUpsert             EventType = "edge_upsert"
	EventEdgeInvalidate         EventType = "edge_invalidate"
	EventNodeRetract            EventType = "node_retract"
	EventSourceUpdate           EventType = "source_update"
	EventFeedback               EventType = "feedback"
	EventReviewDecision         EventType = "review_decision"
	EventReviewEscalationDigest EventType = "review_escalation_digest"
	EventReviewHandoffReceipt   EventType = "review_handoff_delivery_receipt"
	EventAcquisitionReceipt     EventType = "acquisition_execution_receipt"
	// EventAcquisitionReviewCandidate holds acquisition output awaiting an explicit
	// operator decision. It never creates a graph node on its own.
	EventAcquisitionReviewCandidate EventType = "acquisition_review_candidate"
	EventAcquisitionReviewDecision  EventType = "acquisition_review_decision"
	// EventWriteIntent is a durable description of a cross-store write that
	// must be replayed until a matching EventWriteComplete is recorded.
	// It is deliberately distinct from compaction input events.
	EventWriteIntent EventType = "write_intent"
	// EventWriteComplete acknowledges that every side effect described by a
	// EventWriteIntent has completed.
	EventWriteComplete EventType = "write_complete"
	// EventWriteStage records an acknowledged individual side effect of a write
	// intent. It keeps replay from creating another graph node version.
	EventWriteStage       EventType = "write_stage"
	EventFeedbackIntent   EventType = "feedback_intent"
	EventFeedbackComplete EventType = "feedback_complete"
	EventFeedbackStage    EventType = "feedback_stage"
)

// Event is a single append-only log record.
type Event struct {
	ID        uuid.UUID
	Namespace string
	Type      EventType
	Payload   []byte // JSON-encoded core type
	TxTime    time.Time
	Processed bool
	Origin    string // peer ID that originated the event; empty = local
}
