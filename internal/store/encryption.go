package store

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
)

const (
	encryptedPropKey = "_enc"
	dekKVPrefix      = "kms:dek:"
)

// KMSProvider wraps and unwraps per-tenant data encryption keys (DEKs).
// Implementations include LocalKMSProvider (dev/testing), HTTP/Vault Transit,
// AWS KMS, and GCP KMS adapters.
type KMSProvider interface {
	KeyID() string
	WrapDEK(ctx context.Context, tenant string, plaintextDEK []byte) ([]byte, error)
	UnwrapDEK(ctx context.Context, tenant string, wrappedDEK []byte) ([]byte, error)
}

// LocalKMSProvider implements KMSProvider using a local 256-bit master key
// with AES-256-GCM key wrapping bound to the tenant identifier via AAD.
type LocalKMSProvider struct {
	keyID string
	aead  cipher.AEAD
}

// NewLocalKMSProvider constructs a LocalKMSProvider from raw, hex, or base64 key material.
// If the input is not already 32 bytes (or 64 hex chars), SHA-256 derives a 32-byte key.
func NewLocalKMSProvider(keyID, masterKey string) (*LocalKMSProvider, error) {
	masterKey = strings.TrimSpace(masterKey)
	if masterKey == "" {
		return nil, fmt.Errorf("kms master key is required")
	}
	if strings.TrimSpace(keyID) == "" {
		keyID = "local-master"
	}
	var keyBytes []byte
	if decoded, err := hex.DecodeString(masterKey); err == nil && len(decoded) == 32 {
		keyBytes = decoded
	} else if decoded, err := base64.StdEncoding.DecodeString(masterKey); err == nil && len(decoded) == 32 {
		keyBytes = decoded
	} else {
		sum := sha256.Sum256([]byte(masterKey))
		keyBytes = sum[:]
	}
	blk, err := aes.NewCipher(keyBytes)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	return &LocalKMSProvider{keyID: keyID, aead: aead}, nil
}

func (p *LocalKMSProvider) KeyID() string { return p.keyID }

func (p *LocalKMSProvider) WrapDEK(_ context.Context, tenant string, plaintextDEK []byte) ([]byte, error) {
	nonce := make([]byte, p.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	ct := p.aead.Seal(nonce, nonce, plaintextDEK, []byte("contextdb:dek:"+tenant))
	return ct, nil
}

func (p *LocalKMSProvider) UnwrapDEK(_ context.Context, tenant string, wrappedDEK []byte) ([]byte, error) {
	ns := p.aead.NonceSize()
	if len(wrappedDEK) <= ns {
		return nil, fmt.Errorf("wrapped DEK too short")
	}
	return p.aead.Open(nil, wrappedDEK[:ns], wrappedDEK[ns:], []byte("contextdb:dek:"+tenant))
}

// VaultTransitKMSProvider wraps/unwraps tenant DEKs using HashiCorp Vault's
// Transit Secrets Engine HTTP API (or a compatible KMS HTTP proxy for AWS/GCP).
type VaultTransitKMSProvider struct {
	addr    string
	token   string
	keyName string
	client  *http.Client
}

// NewVaultTransitKMSProvider creates a Vault Transit KMS adapter.
func NewVaultTransitKMSProvider(addr, token, keyName string, hc *http.Client) (*VaultTransitKMSProvider, error) {
	addr = strings.TrimRight(strings.TrimSpace(addr), "/")
	if addr == "" || strings.TrimSpace(keyName) == "" {
		return nil, fmt.Errorf("vault transit kms requires addr and keyName")
	}
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	return &VaultTransitKMSProvider{addr: addr, token: token, keyName: keyName, client: hc}, nil
}

func (v *VaultTransitKMSProvider) KeyID() string { return "vault:" + v.keyName }

func (v *VaultTransitKMSProvider) WrapDEK(ctx context.Context, tenant string, plaintextDEK []byte) ([]byte, error) {
	payload := map[string]string{
		"plaintext": base64.StdEncoding.EncodeToString(plaintextDEK),
		"context":   base64.StdEncoding.EncodeToString([]byte(tenant)),
	}
	var out struct {
		Data struct {
			Ciphertext string `json:"ciphertext"`
		} `json:"data"`
	}
	if err := v.doRequest(ctx, "/v1/transit/encrypt/"+v.keyName, payload, &out); err != nil {
		return nil, err
	}
	if out.Data.Ciphertext == "" {
		return nil, fmt.Errorf("vault transit returned empty ciphertext")
	}
	return []byte(out.Data.Ciphertext), nil
}

func (v *VaultTransitKMSProvider) UnwrapDEK(ctx context.Context, tenant string, wrappedDEK []byte) ([]byte, error) {
	payload := map[string]string{
		"ciphertext": string(wrappedDEK),
		"context":    base64.StdEncoding.EncodeToString([]byte(tenant)),
	}
	var out struct {
		Data struct {
			Plaintext string `json:"plaintext"`
		} `json:"data"`
	}
	if err := v.doRequest(ctx, "/v1/transit/decrypt/"+v.keyName, payload, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.Data.Plaintext)
}

func (v *VaultTransitKMSProvider) doRequest(ctx context.Context, path string, body any, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.addr+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if v.token != "" {
		req.Header.Set("X-Vault-Token", v.token)
	}
	resp, err := v.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("vault transit %s status %d", path, resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

type encryptedEnvelope struct {
	Version    int    `json:"v"`
	KeyVersion int    `json:"kv,omitempty"`
	Alg        string `json:"alg"`
	KeyID      string `json:"kid"`
	Tenant     string `json:"tenant"`
	Nonce      string `json:"nonce"`
	CT         string `json:"ct"`
}

// Operational metadata keys preserved outside the encrypted property payload
// so source attribution, GDPR source matching, and branch routing keep working
// while sensitive text, provenance, and custom properties are ciphertext at rest.
var unencryptedPropertyKeys = map[string]bool{
	"source_id":      true,
	"branch_id":      true,
	"base_namespace": true,
	"erased":         true,
	"erased_at":      true,
	"raptor_level":   true,
	"epistemic_type": true,
}

// EncryptedGraphStore wraps any GraphStore (Memory, BadgerDB, Postgres) with
// tenant-scoped AES-256-GCM envelope encryption for node properties.
type EncryptedGraphStore struct {
	inner GraphStore
	kv    KVStore
	kms   KMSProvider

	mu        sync.RWMutex
	deks      map[string][]byte // "tenant:vN" -> 32-byte plaintext DEK
	activeVer map[string]int    // tenant -> active DEK version
}

// NewEncryptedGraphStore decorates inner with KMS envelope encryption.
func NewEncryptedGraphStore(inner GraphStore, kv KVStore, kms KMSProvider) *EncryptedGraphStore {
	return &EncryptedGraphStore{
		inner:     inner,
		kv:        kv,
		kms:       kms,
		deks:      make(map[string][]byte),
		activeVer: make(map[string]int),
	}
}

func tenantForNamespace(ns string) string {
	if idx := strings.IndexByte(ns, '/'); idx > 0 {
		return ns[:idx]
	}
	if idx := strings.Index(ns, "@branch/"); idx > 0 {
		return ns[:idx]
	}
	return ns
}

func (e *EncryptedGraphStore) tenantDEK(ctx context.Context, tenant string) ([]byte, error) {
	e.mu.RLock()
	if dek, ok := e.deks[tenant]; ok {
		e.mu.RUnlock()
		return dek, nil
	}
	e.mu.RUnlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if dek, ok := e.deks[tenant]; ok {
		return dek, nil
	}

	if e.kv != nil {
		if wrapped, err := e.kv.Get(ctx, dekKVPrefix+tenant); err == nil && len(wrapped) > 0 {
			dek, err := e.kms.UnwrapDEK(ctx, tenant, wrapped)
			if err != nil {
				return nil, fmt.Errorf("unwrap DEK for tenant %q: %w", tenant, err)
			}
			e.deks[tenant] = dek
			return dek, nil
		}
	}

	dek := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, dek); err != nil {
		return nil, fmt.Errorf("generate DEK: %w", err)
	}
	wrapped, err := e.kms.WrapDEK(ctx, tenant, dek)
	if err != nil {
		return nil, fmt.Errorf("wrap DEK for tenant %q: %w", tenant, err)
	}
	if e.kv != nil {
		if err := e.kv.Set(ctx, dekKVPrefix+tenant, wrapped, 0); err != nil {
			return nil, fmt.Errorf("persist wrapped DEK: %w", err)
		}
	}
	e.deks[tenant] = dek
	return dek, nil
}

func (e *EncryptedGraphStore) encryptNode(ctx context.Context, n core.Node) (core.Node, error) {
	if len(n.Properties) == 0 {
		return n, nil
	}
	if _, already := n.Properties[encryptedPropKey]; already {
		return n, nil
	}
	sensitive := make(map[string]any)
	plain := make(map[string]any)
	for k, v := range n.Properties {
		if unencryptedPropertyKeys[k] {
			plain[k] = v
		} else {
			sensitive[k] = v
		}
	}
	if len(sensitive) == 0 {
		return n, nil
	}

	tenant := tenantForNamespace(n.Namespace)
	keyVer := e.activeDEKVersion(ctx, tenant)
	dek, err := e.tenantDEKVersion(ctx, tenant, keyVer)
	if err != nil {
		return core.Node{}, err
	}
	blk, err := aes.NewCipher(dek)
	if err != nil {
		return core.Node{}, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return core.Node{}, err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return core.Node{}, err
	}
	rawSensitive, err := json.Marshal(sensitive)
	if err != nil {
		return core.Node{}, err
	}
	aad := []byte(n.Namespace + "|" + n.ID.String())
	ct := aead.Seal(nil, nonce, rawSensitive, aad)

	plain[encryptedPropKey] = encryptedEnvelope{
		Version:    1,
		KeyVersion: keyVer,
		Alg:        "AES-256-GCM",
		KeyID:      e.kms.KeyID(),
		Tenant:     tenant,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		CT:         base64.StdEncoding.EncodeToString(ct),
	}
	out := n
	out.Properties = plain
	return out, nil
}

func (e *EncryptedGraphStore) decryptNode(ctx context.Context, n *core.Node) (*core.Node, error) {
	if n == nil || len(n.Properties) == 0 {
		return n, nil
	}
	rawEnv, ok := n.Properties[encryptedPropKey]
	if !ok {
		return n, nil
	}
	envBytes, err := json.Marshal(rawEnv)
	if err != nil {
		return nil, fmt.Errorf("marshal encrypted envelope: %w", err)
	}
	var env encryptedEnvelope
	if err := json.Unmarshal(envBytes, &env); err != nil {
		return nil, fmt.Errorf("parse encrypted envelope: %w", err)
	}
	tenant := env.Tenant
	if tenant == "" {
		tenant = tenantForNamespace(n.Namespace)
	}
	keyVer := env.KeyVersion
	if keyVer <= 0 {
		keyVer = 1
	}
	dek, err := e.tenantDEKVersion(ctx, tenant, keyVer)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(dek)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	nonce, err := base64.StdEncoding.DecodeString(env.Nonce)
	if err != nil {
		return nil, fmt.Errorf("decode envelope nonce: %w", err)
	}
	ct, err := base64.StdEncoding.DecodeString(env.CT)
	if err != nil {
		return nil, fmt.Errorf("decode envelope ciphertext: %w", err)
	}
	aad := []byte(n.Namespace + "|" + n.ID.String())
	plaintext, err := aead.Open(nil, nonce, ct, aad)
	if err != nil {
		return nil, fmt.Errorf("decrypt node %s properties: %w", n.ID, err)
	}
	var sensitive map[string]any
	if err := json.Unmarshal(plaintext, &sensitive); err != nil {
		return nil, fmt.Errorf("unmarshal decrypted properties: %w", err)
	}
	merged := make(map[string]any, len(n.Properties)+len(sensitive))
	for k, v := range n.Properties {
		if k == encryptedPropKey {
			continue
		}
		merged[k] = v
	}
	for k, v := range sensitive {
		merged[k] = v
	}
	out := *n
	out.Properties = merged
	return &out, nil
}

func (e *EncryptedGraphStore) decryptSlice(ctx context.Context, nodes []core.Node) ([]core.Node, error) {
	out := make([]core.Node, len(nodes))
	for i := range nodes {
		dec, err := e.decryptNode(ctx, &nodes[i])
		if err != nil {
			return nil, err
		}
		out[i] = *dec
	}
	return out, nil
}

// GraphStore implementation

func (e *EncryptedGraphStore) UpsertNode(ctx context.Context, n core.Node) error {
	enc, err := e.encryptNode(ctx, n)
	if err != nil {
		return err
	}
	return e.inner.UpsertNode(ctx, enc)
}

func (e *EncryptedGraphStore) GetNode(ctx context.Context, ns string, id uuid.UUID) (*core.Node, error) {
	n, err := e.inner.GetNode(ctx, ns, id)
	if err != nil || n == nil {
		return n, err
	}
	return e.decryptNode(ctx, n)
}

func (e *EncryptedGraphStore) GetNodeByFingerprint(ctx context.Context, ns, fp string) (*core.Node, error) {
	n, err := e.inner.GetNodeByFingerprint(ctx, ns, fp)
	if err != nil || n == nil {
		return n, err
	}
	return e.decryptNode(ctx, n)
}

func (e *EncryptedGraphStore) TouchNode(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	return e.inner.TouchNode(ctx, ns, id, at)
}

func (e *EncryptedGraphStore) AsOf(ctx context.Context, ns string, id uuid.UUID, t time.Time) (*core.Node, error) {
	n, err := e.inner.AsOf(ctx, ns, id, t)
	if err != nil || n == nil {
		return n, err
	}
	return e.decryptNode(ctx, n)
}

func (e *EncryptedGraphStore) At(ctx context.Context, ns string, id uuid.UUID, validAt, knownAt time.Time) (*core.Node, error) {
	n, err := e.inner.At(ctx, ns, id, validAt, knownAt)
	if err != nil || n == nil {
		return n, err
	}
	return e.decryptNode(ctx, n)
}

func (e *EncryptedGraphStore) History(ctx context.Context, ns string, id uuid.UUID) ([]core.Node, error) {
	nodes, err := e.inner.History(ctx, ns, id)
	if err != nil {
		return nil, err
	}
	return e.decryptSlice(ctx, nodes)
}

func (e *EncryptedGraphStore) UpsertEdge(ctx context.Context, edge core.Edge) error {
	return e.inner.UpsertEdge(ctx, edge)
}

func (e *EncryptedGraphStore) InvalidateEdge(ctx context.Context, ns string, id uuid.UUID, at time.Time) error {
	return e.inner.InvalidateEdge(ctx, ns, id, at)
}

func (e *EncryptedGraphStore) GetEdges(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return e.inner.GetEdges(ctx, ns, nodeID)
}

func (e *EncryptedGraphStore) GetEdgesTo(ctx context.Context, ns string, nodeID uuid.UUID) ([]core.Edge, error) {
	return e.inner.GetEdgesTo(ctx, ns, nodeID)
}

func (e *EncryptedGraphStore) EdgesFrom(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return e.inner.EdgesFrom(ctx, ns, nodeID, edgeTypes)
}

func (e *EncryptedGraphStore) EdgesTo(ctx context.Context, ns string, nodeID uuid.UUID, edgeTypes []string) ([]core.Edge, error) {
	return e.inner.EdgesTo(ctx, ns, nodeID, edgeTypes)
}

func (e *EncryptedGraphStore) Walk(ctx context.Context, q WalkQuery) ([]core.Node, error) {
	nodes, err := e.inner.Walk(ctx, q)
	if err != nil {
		return nil, err
	}
	return e.decryptSlice(ctx, nodes)
}

func (e *EncryptedGraphStore) UpsertSource(ctx context.Context, s core.Source) error {
	return e.inner.UpsertSource(ctx, s)
}

func (e *EncryptedGraphStore) GetSourceByExternalID(ctx context.Context, ns, externalID string) (*core.Source, error) {
	return e.inner.GetSourceByExternalID(ctx, ns, externalID)
}

func (e *EncryptedGraphStore) RetractNode(ctx context.Context, ns string, id uuid.UUID, reason string, at time.Time) error {
	return e.inner.RetractNode(ctx, ns, id, reason, at)
}

func (e *EncryptedGraphStore) UpdateCredibility(ctx context.Context, ns string, id uuid.UUID, delta float64) error {
	return e.inner.UpdateCredibility(ctx, ns, id, delta)
}

func (e *EncryptedGraphStore) Diff(ctx context.Context, ns string, t1, t2 time.Time) ([]NodeDiff, error) {
	diffs, err := e.inner.Diff(ctx, ns, t1, t2)
	if err != nil {
		return nil, err
	}
	for i := range diffs {
		dec, err := e.decryptNode(ctx, &diffs[i].Node)
		if err != nil {
			return nil, err
		}
		diffs[i].Node = *dec
	}
	return diffs, nil
}

func (e *EncryptedGraphStore) ValidAt(ctx context.Context, ns string, t time.Time, labels []string) ([]core.Node, error) {
	nodes, err := e.inner.ValidAt(ctx, ns, t, labels)
	if err != nil {
		return nil, err
	}
	return e.decryptSlice(ctx, nodes)
}

// Optional extended interfaces delegated cleanly.

func (e *EncryptedGraphStore) AllNodes(ctx context.Context, ns string) ([]core.Node, error) {
	type allNoder interface {
		AllNodes(ctx context.Context, ns string) ([]core.Node, error)
	}
	if an, ok := e.inner.(allNoder); ok {
		nodes, err := an.AllNodes(ctx, ns)
		if err != nil {
			return nil, err
		}
		return e.decryptSlice(ctx, nodes)
	}
	return e.ValidAt(ctx, ns, time.Now(), nil)
}

func (e *EncryptedGraphStore) UpsertNodeIfVersion(ctx context.Context, n core.Node, expected uint64) (bool, error) {
	cns, ok := e.inner.(ConditionalNodeStore)
	if !ok {
		return false, fmt.Errorf("underlying graph store does not support conditional upsert")
	}
	enc, err := e.encryptNode(ctx, n)
	if err != nil {
		return false, err
	}
	return cns.UpsertNodeIfVersion(ctx, enc, expected)
}

func (e *EncryptedGraphStore) UpsertNodeAndEdgeIfVersion(ctx context.Context, n core.Node, expected uint64, edge core.Edge) (bool, error) {
	anes, ok := e.inner.(AtomicNodeEdgeStore)
	if !ok {
		return false, fmt.Errorf("underlying graph store does not support atomic node+edge upsert")
	}
	enc, err := e.encryptNode(ctx, n)
	if err != nil {
		return false, err
	}
	return anes.UpsertNodeAndEdgeIfVersion(ctx, enc, expected, edge)
}

func (e *EncryptedGraphStore) AcquireReviewLease(ctx context.Context, ns string) (func() error, error) {
	rls, ok := e.inner.(ReviewLeaseStore)
	if !ok {
		return func() error { return nil }, nil
	}
	return rls.AcquireReviewLease(ctx, ns)
}
