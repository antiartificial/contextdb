package client

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/extract"
)

// IngestDocumentRequest ingests a multi-section document using sentence/paragraph
// chunking with exact byte-offset, page, and section provenance spans.
type IngestDocumentRequest struct {
	DocumentID   string   `json:"document_id"`
	Text         string   `json:"text"`
	SourceID     string   `json:"source_id"`
	SourceURL    string   `json:"source_url,omitempty"`
	Labels       []string `json:"labels,omitempty"`
	Confidence   float64  `json:"confidence,omitempty"`
	MaxChars     int      `json:"max_chars,omitempty"`
	OverlapChars int      `json:"overlap_chars,omitempty"`
}

// IngestDocumentResult reports chunks written for an ingested document.
type IngestDocumentResult struct {
	DocumentID    string      `json:"document_id"`
	ChunksTotal   int         `json:"chunks_total"`
	ChunksWritten int         `json:"chunks_written"`
	NodeIDs       []uuid.UUID `json:"node_ids"`
}

// Consolidate runs episodic-to-semantic sleep consolidation on this namespace.
func (h *NamespaceHandle) Consolidate(ctx context.Context, req compact.SleepConsolidateRequest) (*compact.SleepConsolidateReport, error) {
	req.Namespace = h.cfg.ID
	return compact.SleepConsolidate(ctx, h.db.graph, h.db.vecs, h.db.log, req)
}

func (h *NamespaceHandle) loadEntityAliasStore(ctx context.Context) (*core.EntityAliasStore, error) {
	var st core.EntityAliasStore
	if h == nil || h.db == nil || h.db.kv == nil {
		return &st, nil
	}
	raw, err := h.db.kv.Get(ctx, core.EntityAliasKVKey(h.cfg.ID))
	if err != nil || len(raw) == 0 {
		return &st, err
	}
	if err := json.Unmarshal(raw, &st); err != nil {
		return &st, fmt.Errorf("decode entity aliases: %w", err)
	}
	return &st, nil
}

func (h *NamespaceHandle) matchCanonicalEntities(ctx context.Context, text string) []string {
	st, err := h.loadEntityAliasStore(ctx)
	if err != nil {
		return nil
	}
	return st.MatchCanonicalEntities(text)
}

// RegisterEntityAlias associates one or more aliases with a canonical entity name in this namespace.
func (h *NamespaceHandle) RegisterEntityAlias(ctx context.Context, canonical string, aliases ...string) (map[string][]string, error) {
	if h == nil || h.db == nil || h.db.kv == nil {
		return nil, fmt.Errorf("kv store unavailable for entity aliases")
	}
	if strings.TrimSpace(canonical) == "" {
		return nil, fmt.Errorf("canonical entity name is required")
	}
	st, err := h.loadEntityAliasStore(ctx)
	if err != nil {
		return nil, err
	}
	st.Register(canonical, aliases...)
	raw, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	if err := h.db.kv.Set(ctx, core.EntityAliasKVKey(h.cfg.ID), raw, 0); err != nil {
		return nil, fmt.Errorf("persist entity aliases: %w", err)
	}
	return st.CanonicalToAliases, nil
}

// EntityAliases returns all canonical entity -> aliases mappings for this namespace.
func (h *NamespaceHandle) EntityAliases(ctx context.Context) (map[string][]string, error) {
	st, err := h.loadEntityAliasStore(ctx)
	if err != nil {
		return nil, err
	}
	if st.CanonicalToAliases == nil {
		return map[string][]string{}, nil
	}
	return st.CanonicalToAliases, nil
}

// IngestDocument chunks a raw document and writes each chunk with byte-offset,
// page, and section provenance metadata.
func (h *NamespaceHandle) IngestDocument(ctx context.Context, req IngestDocumentRequest) (*IngestDocumentResult, error) {
	if strings.TrimSpace(req.Text) == "" {
		return nil, fmt.Errorf("ingest document: text is required")
	}
	docID := strings.TrimSpace(req.DocumentID)
	if docID == "" {
		docID = "doc-" + uuid.New().String()[:8]
	}
	chunks := extract.ChunkDocument(req.Text, extract.ChunkOptions{
		MaxChars:     req.MaxChars,
		OverlapChars: req.OverlapChars,
		DocumentID:   docID,
		SourceURL:    req.SourceURL,
	})
	labels := req.Labels
	if len(labels) == 0 {
		labels = []string{"DocumentChunk"}
	}
	now := time.Now().UTC()
	out := &IngestDocumentResult{
		DocumentID:  docID,
		ChunksTotal: len(chunks),
		NodeIDs:     make([]uuid.UUID, 0, len(chunks)),
	}
	var prevID uuid.UUID
	for _, ch := range chunks {
		wr, err := h.Write(ctx, WriteRequest{
			Content:    ch.Text,
			SourceID:   req.SourceID,
			Labels:     labels,
			Confidence: req.Confidence,
			SkipDedup:  true,
			Provenance: &core.Provenance{
				DocumentID:  docID,
				SourceURL:   req.SourceURL,
				ChunkIndex:  ch.Index,
				StartOffset: ch.StartOffset,
				EndOffset:   ch.EndOffset,
				Page:        ch.Page,
				Section:     ch.Section,
				CapturedAt:  &now,
			},
		})
		if err != nil {
			return nil, fmt.Errorf("ingest document chunk %d: %w", ch.Index, err)
		}
		if wr.Admitted {
			out.ChunksWritten++
			out.NodeIDs = append(out.NodeIDs, wr.NodeID)
			if prevID != uuid.Nil {
				_ = h.db.graph.UpsertEdge(ctx, core.Edge{
					ID:        uuid.New(),
					Namespace: h.cfg.ID,
					Src:       wr.NodeID,
					Dst:       prevID,
					Type:      core.EdgeDerivedFrom,
					Weight:    0.5,
					ValidFrom: now,
					TxTime:    now,
				})
			}
			prevID = wr.NodeID
		}
	}
	return out, nil
}
