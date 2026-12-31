package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/pkg/client"
)

func (s *RESTServer) registerCognitiveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/namespaces/{ns}/consolidate", s.handleConsolidate)
	mux.HandleFunc("POST /v1/namespaces/{ns}/entities/aliases", s.handleRegisterEntityAlias)
	mux.HandleFunc("GET /v1/namespaces/{ns}/entities/aliases", s.handleListEntityAliases)
	mux.HandleFunc("POST /v1/namespaces/{ns}/ingest-document", s.handleIngestDocument)
}

func (s *RESTServer) handleConsolidate(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	var req struct {
		AgeThresholdSeconds int64   `json:"age_threshold_seconds,omitempty"`
		MinClusterSize      int     `json:"min_cluster_size,omitempty"`
		SimilarityThreshold float64 `json:"similarity_threshold,omitempty"`
		ArchiveOriginals    bool    `json:"archive_originals,omitempty"`
		DryRun              bool    `json:"dry_run,omitempty"`
		Mode                string  `json:"mode,omitempty"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	report, err := s.db.Namespace(ns, resolveMode(req.Mode)).Consolidate(r.Context(), client.SleepConsolidateRequest{
		AgeThreshold:        time.Duration(req.AgeThresholdSeconds) * time.Second,
		MinClusterSize:      req.MinClusterSize,
		SimilarityThreshold: req.SimilarityThreshold,
		ArchiveOriginals:    req.ArchiveOriginals,
		DryRun:              req.DryRun,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *RESTServer) handleRegisterEntityAlias(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	var req struct {
		Canonical string   `json:"canonical"`
		Aliases   []string `json:"aliases"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	aliases, err := s.db.Namespace(ns, namespace.ModeGeneral).RegisterEntityAlias(r.Context(), req.Canonical, req.Aliases...)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"namespace": ns, "aliases": aliases})
}

func (s *RESTServer) handleListEntityAliases(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	aliases, err := s.db.Namespace(ns, namespace.ModeGeneral).EntityAliases(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"namespace": ns, "aliases": aliases})
}

func (s *RESTServer) handleIngestDocument(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	var req struct {
		client.IngestDocumentRequest
		Mode string `json:"mode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("text is required"))
		return
	}
	res, err := s.db.Namespace(ns, resolveMode(req.Mode)).IngestDocument(r.Context(), req.IngestDocumentRequest)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
