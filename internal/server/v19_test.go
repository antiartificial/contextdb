package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/antiartificial/contextdb/pkg/client"
)

func TestV19ConsolidationEntityAliasesDocumentChunkingAndGDPREntityErasure(t *testing.T) {
	db, err := client.Open(client.Options{VectorDimensions: 4})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	rest := NewRESTServer(db)
	handler := rest.Handler()

	doReq := func(method, path string, body any) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		if body != nil {
			_ = json.NewEncoder(&buf).Encode(body)
		}
		req := httptest.NewRequest(method, path, &buf)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	// 1. Register canonical entity aliases.
	rec := doReq(http.MethodPost, "/v1/namespaces/ops/entities/aliases", map[string]any{
		"canonical": "Amazon Web Services",
		"aliases":   []string{"AWS", "aws-prod"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("register alias status %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Write two episodic claims referencing alias "aws-prod".
	for _, txt := range []string{
		"Session 1: aws-prod deployment pipeline uses blue-green cutover",
		"Session 2: aws-prod deployment pipeline verified zero-downtime cutover",
	} {
		rec = doReq(http.MethodPost, "/v1/namespaces/ops/write", map[string]any{
			"content":    txt,
			"source_id":  "agent-ops",
			"mem_type":   "episodic",
			"labels":     []string{"Episode"},
			"confidence": 0.85,
			"vector":     []float32{1, 0, 0, 0},
			"skip_dedup": true,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("write episode status %d: %s", rec.Code, rec.Body.String())
		}
	}

	// 3. Sleep consolidation distills episodes into a semantic fact and archives originals.
	rec = doReq(http.MethodPost, "/v1/namespaces/ops/consolidate", map[string]any{
		"age_threshold_seconds": 0,
		"min_cluster_size":      2,
		"archive_originals":     true,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("consolidate status %d: %s", rec.Code, rec.Body.String())
	}
	var consResp struct {
		ClustersCreated  int `json:"clusters_created"`
		EpisodesArchived int `json:"episodes_archived"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &consResp); err != nil {
		t.Fatalf("decode consolidate: %v", err)
	}
	if consResp.ClustersCreated != 1 || consResp.EpisodesArchived != 2 {
		t.Fatalf("unexpected consolidate report: %+v", consResp)
	}

	// 4. Structured document ingest creates chunks with citation spans.
	rec = doReq(http.MethodPost, "/v1/namespaces/ops/ingest-document", map[string]any{
		"document_id": "runbook-2026",
		"source_id":   "sre-docs",
		"max_chars":   80,
		"text":        "# Storage\nAWS backups replicate cross-region every hour.\f\n# Failover\nPromote the standby replica within five minutes.\n",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest-document status %d: %s", rec.Code, rec.Body.String())
	}
	var docResp struct {
		ChunksWritten int `json:"chunks_written"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &docResp); err != nil {
		t.Fatalf("decode ingest-document: %v", err)
	}
	if docResp.ChunksWritten < 2 {
		t.Fatalf("expected >= 2 document chunks, got %+v", docResp)
	}

	// 5. GDPR erasure by canonical entity name ("Amazon Web Services") erases nodes mentioning "AWS" and "aws-prod"!
	rec = doReq(http.MethodPost, "/v1/namespaces/ops/gdpr/erase", map[string]any{
		"entity_name": "Amazon Web Services",
		"reason":      "vendor offboarding",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("gdpr erase by entity status %d: %s", rec.Code, rec.Body.String())
	}
	var eraseResp struct {
		NodesRetracted int `json:"NodesRetracted"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &eraseResp); err != nil {
		t.Fatalf("decode gdpr erase: %v", err)
	}
	if eraseResp.NodesRetracted < 2 {
		t.Fatalf("expected canonical entity erasure to retract alias-matched nodes, got %d", eraseResp.NodesRetracted)
	}
}
