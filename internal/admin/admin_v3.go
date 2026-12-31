package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/antiartificial/contextdb/internal/store"
)

const (
	adminAPIKeyPrefix   = "auth:apikey:"
	adminAPIKeyIndexKey = "auth:apikey:index"
)

type adminAPIKeyRecord struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Tenant      string     `json:"tenant"`
	Permissions []string   `json:"permissions"`
	Prefix      string     `json:"prefix"`
	Salt        string     `json:"salt,omitempty"`
	SecretHash  string     `json:"secret_hash,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	CreatedBy   string     `json:"created_by,omitempty"`
}

func (r adminAPIKeyRecord) redacted() adminAPIKeyRecord {
	r.Salt = ""
	r.SecretHash = ""
	return r
}

func (h *adminHandler) registerV3Routes() {
	h.mux.HandleFunc("GET /admin/api/events/stream", h.handleAdminEventStream)
	h.mux.HandleFunc("GET /admin/api/keys", h.handleAdminListAPIKeys)
	h.mux.HandleFunc("POST /admin/api/keys", h.handleAdminCreateAPIKey)
	h.mux.HandleFunc("POST /admin/api/keys/{id}/revoke", h.handleAdminRevokeAPIKey)
}

func (h *adminHandler) callerTenant(r *http.Request) string {
	if h.tenantFn == nil {
		return ""
	}
	return strings.TrimSpace(h.tenantFn(r.Context()))
}

// handleAdminEventStream streams live namespace events as Server-Sent Events (SSE)
// for the Admin UI v3 Graph Explorer and Operations panels.
func (h *adminHandler) handleAdminEventStream(w http.ResponseWriter, r *http.Request) {
	ns := strings.TrimSpace(r.URL.Query().Get("ns"))
	if ns == "" {
		ns = "default"
	}
	scopedNS := h.scopedNamespace(r.Context(), ns)
	limit := parseAdminLimit(r.URL.Query().Get("limit"), 25, 200)
	once := r.URL.Query().Get("once") == "1" || strings.EqualFold(r.URL.Query().Get("once"), "true")

	_, _, _, evlog := h.db.Stores()
	if evlog == nil {
		http.Error(w, "event log unavailable", http.StatusServiceUnavailable)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	seen := make(map[string]bool)
	emit := func(ev store.Event) {
		id := ev.ID.String()
		if seen[id] {
			return
		}
		seen[id] = true
		var payload any
		if len(ev.Payload) > 0 {
			_ = json.Unmarshal(ev.Payload, &payload)
		}
		body, err := json.Marshal(map[string]any{
			"id":        id,
			"namespace": ev.Namespace,
			"type":      string(ev.Type),
			"tx_time":   ev.TxTime,
			"payload":   payload,
		})
		if err != nil {
			return
		}
		_, _ = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", id, ev.Type, body)
	}

	since := time.Time{}
	if rawSince := strings.TrimSpace(r.URL.Query().Get("since")); rawSince != "" {
		if parsed, err := time.Parse(time.RFC3339, rawSince); err == nil {
			since = parsed
		}
	}

	initial, err := evlog.SinceAll(r.Context(), scopedNS, since)
	if err == nil {
		if len(initial) > limit {
			initial = initial[len(initial)-limit:]
		}
		for _, ev := range initial {
			emit(ev)
			if ev.TxTime.After(since) {
				since = ev.TxTime
			}
		}
	}
	_, _ = fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	if once {
		return
	}

	pollTicker := time.NewTicker(500 * time.Millisecond)
	pingTicker := time.NewTicker(15 * time.Second)
	defer pollTicker.Stop()
	defer pingTicker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-pollTicker.C:
			events, err := evlog.SinceAll(r.Context(), scopedNS, since)
			if err != nil || len(events) == 0 {
				continue
			}
			sent := false
			for _, ev := range events {
				if !seen[ev.ID.String()] {
					emit(ev)
					sent = true
				}
				if ev.TxTime.After(since) {
					since = ev.TxTime
				}
			}
			if sent {
				flusher.Flush()
			}
		case <-pingTicker.C:
			_, _ = fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}

func writeAdminJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func (h *adminHandler) handleAdminListAPIKeys(w http.ResponseWriter, r *http.Request) {
	_, _, kv, _ := h.db.Stores()
	if kv == nil {
		writeAdminJSON(w, http.StatusOK, map[string]any{"keys": []adminAPIKeyRecord{}, "count": 0})
		return
	}
	tenant := h.callerTenant(r)
	ids := loadAdminKeyIndex(r, kv)
	out := make([]adminAPIKeyRecord, 0, len(ids))
	for _, id := range ids {
		raw, err := kv.Get(r.Context(), adminAPIKeyPrefix+id)
		if err != nil || len(raw) == 0 {
			continue
		}
		var rec adminAPIKeyRecord
		if err := json.Unmarshal(raw, &rec); err != nil {
			continue
		}
		if tenant != "" && rec.Tenant != tenant {
			continue
		}
		out = append(out, rec.redacted())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	writeAdminJSON(w, http.StatusOK, map[string]any{"keys": out, "count": len(out)})
}

func (h *adminHandler) handleAdminCreateAPIKey(w http.ResponseWriter, r *http.Request) {
	_, _, kv, _ := h.db.Stores()
	if kv == nil {
		http.Error(w, "kv store unavailable", http.StatusServiceUnavailable)
		return
	}
	var req struct {
		Name        string     `json:"name"`
		Tenant      string     `json:"tenant"`
		Permissions []string   `json:"permissions"`
		TTLSeconds  int64      `json:"ttl_seconds,omitempty"`
		ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	callerTenant := h.callerTenant(r)
	tenant := strings.TrimSpace(req.Tenant)
	if callerTenant != "" {
		if tenant != "" && tenant != callerTenant {
			http.Error(w, "cannot issue key for another tenant", http.StatusForbidden)
			return
		}
		tenant = callerTenant
	}
	if tenant == "" {
		http.Error(w, "tenant is required", http.StatusBadRequest)
		return
	}
	perms := req.Permissions
	if len(perms) == 0 {
		perms = []string{"read"}
	}
	for _, p := range perms {
		if p != "read" && p != "write" && p != "admin" {
			http.Error(w, fmt.Sprintf("unknown permission %q", p), http.StatusBadRequest)
			return
		}
	}
	exp := req.ExpiresAt
	if exp == nil && req.TTLSeconds > 0 {
		t := time.Now().UTC().Add(time.Duration(req.TTLSeconds) * time.Second)
		exp = &t
	}

	keyID, err := adminRandomHex(8)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	secret, err := adminRandomHex(24)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	salt, err := adminRandomHex(16)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	rawKey := fmt.Sprintf("cdb_%s_%s", keyID, secret)
	sum := sha256.Sum256([]byte(salt + ":" + rawKey))
	rec := adminAPIKeyRecord{
		ID:          keyID,
		Name:        strings.TrimSpace(req.Name),
		Tenant:      tenant,
		Permissions: append([]string(nil), perms...),
		Prefix:      "cdb_" + keyID,
		Salt:        salt,
		SecretHash:  hex.EncodeToString(sum[:]),
		CreatedAt:   time.Now().UTC(),
		ExpiresAt:   exp,
		CreatedBy:   "admin-ui",
	}
	rawRec, err := json.Marshal(rec)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := kv.Set(r.Context(), adminAPIKeyPrefix+keyID, rawRec, 0); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	ids := loadAdminKeyIndex(r, kv)
	ids = append(ids, keyID)
	idxRaw, _ := json.Marshal(ids)
	if err := kv.Set(r.Context(), adminAPIKeyIndexKey, idxRaw, 0); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeAdminJSON(w, http.StatusCreated, map[string]any{
		"key":    rawKey,
		"record": rec.redacted(),
	})
}

func (h *adminHandler) handleAdminRevokeAPIKey(w http.ResponseWriter, r *http.Request) {
	_, _, kv, _ := h.db.Stores()
	if kv == nil {
		http.Error(w, "kv store unavailable", http.StatusServiceUnavailable)
		return
	}
	keyID := strings.TrimSpace(r.PathValue("id"))
	if keyID == "" {
		http.Error(w, "key id is required", http.StatusBadRequest)
		return
	}
	raw, err := kv.Get(r.Context(), adminAPIKeyPrefix+keyID)
	if err != nil || len(raw) == 0 {
		http.Error(w, "api key not found", http.StatusNotFound)
		return
	}
	var rec adminAPIKeyRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if tenant := h.callerTenant(r); tenant != "" && rec.Tenant != tenant {
		http.Error(w, "api key not found", http.StatusNotFound)
		return
	}
	now := time.Now().UTC()
	rec.RevokedAt = &now
	updated, _ := json.Marshal(rec)
	if err := kv.Set(r.Context(), adminAPIKeyPrefix+keyID, updated, 0); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeAdminJSON(w, http.StatusOK, map[string]any{
		"revoked": true,
		"record":  rec.redacted(),
	})
}

func loadAdminKeyIndex(r *http.Request, kv store.KVStore) []string {
	raw, err := kv.Get(r.Context(), adminAPIKeyIndexKey)
	if err != nil || len(raw) == 0 {
		return nil
	}
	var ids []string
	if err := json.Unmarshal(raw, &ids); err != nil {
		return nil
	}
	return ids
}

func adminRandomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
