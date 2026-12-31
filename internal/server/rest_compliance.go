package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/namespace"
	"github.com/antiartificial/contextdb/internal/store"
)

func (s *RESTServer) gdprKeyStore() *compact.GDPRKeyStore {
	s.gdprMu.Lock()
	defer s.gdprMu.Unlock()
	if s.gdprKeys == nil {
		_, _, kv, _ := s.db.Stores()
		s.gdprKeys = compact.NewGDPRKeyStore(kv, s.gdprSigningKey)
	}
	return s.gdprKeys
}

// WithGDPRSigningKey configures a persistent Ed25519 signing key (PEM, hex, or base64)
// for GDPR erasure certificates.
func (s *RESTServer) WithGDPRSigningKey(key string) *RESTServer {
	s.gdprMu.Lock()
	s.gdprSigningKey = strings.TrimSpace(key)
	s.gdprKeys = nil
	s.gdprMu.Unlock()
	return s
}

func (s *RESTServer) registerComplianceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/gdpr/public-keys", s.handleGDPRPublicKeys)
	mux.HandleFunc("POST /v1/gdpr/certificates/verify", s.handleVerifyGDPRCertificate)
	mux.HandleFunc("POST /v1/admin/kms/rotate", s.handleRotateTenantDEK)
	mux.HandleFunc("GET /v1/namespaces/{ns}/policy", s.handleGetGovernancePolicy)
	mux.HandleFunc("PUT /v1/namespaces/{ns}/policy", s.handlePutGovernancePolicy)
}

func (s *RESTServer) handleGDPRPublicKeys(w http.ResponseWriter, r *http.Request) {
	jwks, err := s.gdprKeyStore().JWKS(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, jwks)
}

func (s *RESTServer) handleVerifyGDPRCertificate(w http.ResponseWriter, r *http.Request) {
	var cert compact.ErasureCertificate
	if err := json.NewDecoder(r.Body).Decode(&cert); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.gdprKeyStore().Verify(r.Context(), &cert); err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"valid": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"valid":          true,
		"certificate_id": cert.CertificateID,
		"key_id":         cert.KeyID,
	})
}

func (s *RESTServer) handleRotateTenantDEK(w http.ResponseWriter, r *http.Request) {
	graph, _, _, _ := s.db.Stores()
	encGraph, ok := graph.(*store.EncryptedGraphStore)
	if !ok {
		writeError(w, http.StatusBadRequest, fmt.Errorf("envelope encryption is not enabled on this server"))
		return
	}
	var req struct {
		Tenant     string   `json:"tenant"`
		Namespaces []string `json:"namespaces"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&req)
	}
	callerTenant := TenantFromContext(r.Context())
	tenant := strings.TrimSpace(req.Tenant)
	if callerTenant != "" {
		if tenant != "" && tenant != callerTenant {
			writeError(w, http.StatusForbidden, fmt.Errorf("cannot rotate DEK for another tenant"))
			return
		}
		tenant = callerTenant
	}
	if tenant == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("tenant is required"))
		return
	}

	scopedNS := make([]string, 0, len(req.Namespaces))
	for _, ns := range req.Namespaces {
		ns = strings.TrimSpace(ns)
		if ns == "" {
			continue
		}
		scopedNS = append(scopedNS, scopeNamespace(r.Context(), ns))
	}

	report, err := encGraph.RotateTenantDEK(r.Context(), tenant, scopedNS)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *RESTServer) handleGetGovernancePolicy(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	pol, err := s.db.Namespace(ns, namespace.ModeGeneral).GovernancePolicy(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	if pol == nil {
		writeJSON(w, http.StatusOK, map[string]any{"namespace": ns, "configured": false, "policy": core.GovernancePolicy{}})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"namespace": ns, "configured": true, "policy": pol})
}

func (s *RESTServer) handlePutGovernancePolicy(w http.ResponseWriter, r *http.Request) {
	ns := scopeNamespace(r.Context(), r.PathValue("ns"))
	var pol core.GovernancePolicy
	if err := json.NewDecoder(r.Body).Decode(&pol); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	pol.UpdatedBy = TokenFromContext(r.Context()).Raw
	saved, err := s.db.Namespace(ns, namespace.ModeGeneral).SetGovernancePolicy(r.Context(), pol)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"namespace": ns, "configured": true, "policy": saved})
}
