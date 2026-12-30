package server

import (
	"time"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
)

type grpcGetNodeReq struct {
	Namespace string `json:"namespace"`
	ID        string `json:"id"`
}

type grpcGetNodeByFingerprintReq struct {
	Namespace   string `json:"namespace"`
	Fingerprint string `json:"fingerprint"`
}

type grpcTouchNodeReq struct {
	Namespace string    `json:"namespace"`
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
}

type grpcNodeResp struct {
	Node  *core.Node `json:"node"`
	Found bool       `json:"found"`
}

type grpcUpsertNodeReq struct {
	Node core.Node `json:"node"`
}

type grpcUpsertNodeIfVersionReq struct {
	Node            core.Node `json:"node"`
	ExpectedVersion uint64    `json:"expected_version"`
}

type grpcUpsertNodeAndEdgeIfVersionReq struct {
	Node            core.Node `json:"node"`
	ExpectedVersion uint64    `json:"expected_version"`
	Edge            core.Edge `json:"edge"`
}

type grpcHistoryReq struct {
	Namespace string `json:"namespace"`
	ID        string `json:"id"`
}

type grpcHistoryResp struct {
	Nodes []core.Node `json:"nodes"`
}

type grpcUpsertEdgeReq struct {
	Edge core.Edge `json:"edge"`
}

type grpcInvalidateEdgeReq struct {
	Namespace string    `json:"namespace"`
	ID        string    `json:"id"`
	At        time.Time `json:"at"`
}

type grpcEdgesReq struct {
	Namespace string   `json:"namespace"`
	NodeID    string   `json:"node_id"`
	Direction string   `json:"direction"` // "from" or "to"
	EdgeTypes []string `json:"edge_types"`
}

type grpcEdgesResp struct {
	Edges []core.Edge `json:"edges"`
}

type grpcWalkReq struct {
	Namespace string    `json:"namespace"`
	SeedIDs   []string  `json:"seed_ids"`
	EdgeTypes []string  `json:"edge_types"`
	MaxDepth  int       `json:"max_depth"`
	Strategy  string    `json:"strategy"`
	MinWeight float64   `json:"min_weight"`
	AsOf      time.Time `json:"as_of"`
	KnownAt   time.Time `json:"known_at"`
}

type grpcWalkResp struct {
	Nodes []core.Node `json:"nodes"`
}

type grpcManageSourceReq struct {
	Action     string      `json:"action"` // "upsert", "get", "update_credibility"
	Source     core.Source `json:"source"`
	Namespace  string      `json:"namespace"`
	ExternalID string      `json:"external_id"`
	Delta      float64     `json:"delta"`
	SourceID   string      `json:"source_id"`
}

type grpcManageSourceResp struct {
	Source *core.Source `json:"source"`
}

type grpcVectorIndexReq struct {
	Action string           `json:"action"` // "index" or "delete"
	Entry  core.VectorEntry `json:"entry"`
	NS     string           `json:"namespace"`
	ID     string           `json:"id"`
}

type grpcVectorSearchReq struct {
	Query store.VectorQuery `json:"query"`
}

type grpcVectorSearchResp struct {
	Results []core.ScoredNode `json:"results"`
}

type grpcKVReq struct {
	Action string `json:"action"` // "get", "set", "delete"
	Key    string `json:"key"`
	Value  []byte `json:"value"`
	TTL    int    `json:"ttl"`
}

type grpcKVResp struct {
	Value []byte `json:"value"`
}

type grpcEventAppendReq struct {
	Event store.Event `json:"event"`
}

type grpcEventSinceReq struct {
	Namespace string    `json:"namespace"`
	After     time.Time `json:"after"`
}

type grpcEventSinceResp struct {
	Events []store.Event `json:"events"`
}

type grpcEventMarkProcessedReq struct {
	EventID string `json:"event_id"`
}

// ─── Low-level store handlers ─────────────────────────────────────────────────
