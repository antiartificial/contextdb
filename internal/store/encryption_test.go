package store_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	badger "github.com/dgraph-io/badger/v4"
	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	badgerstore "github.com/antiartificial/contextdb/internal/store/badger"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestEnvelopeEncryptionHidesPlaintextInRawBadgerDump(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	kms, err := store.NewLocalKMSProvider("test-kek-1", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewLocalKMSProvider: %v", err)
	}

	bdb, err := badgerstore.Open(dir)
	if err != nil {
		t.Fatalf("open badger: %v", err)
	}
	rawGraph := badgerstore.NewGraphStore(bdb.Inner())
	kv := badgerstore.NewKVStore(bdb.Inner())
	encGraph := store.NewEncryptedGraphStore(rawGraph, kv, kms)

	nodeID := uuid.New()
	secretSSN := "SSN-987-65-4321"
	secretEmail := "patient-zero@confidential.example"
	node := core.Node{
		ID:         nodeID,
		Namespace:  "acme/medical",
		Labels:     []string{"Claim", "PII"},
		Properties: map[string]any{"text": "Record for " + secretSSN, "email": secretEmail, "source_id": "ehr-1"},
		Confidence: 0.92,
		ValidFrom:  time.Now().UTC(),
		TxTime:     time.Now().UTC(),
	}
	if err := encGraph.UpsertNode(ctx, node); err != nil {
		t.Fatalf("UpsertNode: %v", err)
	}

	// Transparent read returns decrypted properties.
	got, err := encGraph.GetNode(ctx, "acme/medical", nodeID)
	if err != nil || got == nil {
		t.Fatalf("GetNode: err=%v node=%v", err, got)
	}
	if got.Properties["text"] != "Record for "+secretSSN || got.Properties["email"] != secretEmail {
		t.Fatalf("decrypted properties mismatch: %+v", got.Properties)
	}
	if got.Properties["source_id"] != "ehr-1" {
		t.Fatalf("expected unencrypted routing source_id preserved, got %+v", got.Properties)
	}

	// Raw underlying GraphStore read must NOT contain plaintext sensitive properties.
	rawNode, err := rawGraph.GetNode(ctx, "acme/medical", nodeID)
	if err != nil || rawNode == nil {
		t.Fatalf("raw GetNode: %v", err)
	}
	if _, hasText := rawNode.Properties["text"]; hasText {
		t.Fatalf("raw stored node exposed plaintext text: %+v", rawNode.Properties)
	}
	if _, hasEnc := rawNode.Properties["_enc"]; !hasEnc {
		t.Fatalf("raw stored node missing _enc envelope: %+v", rawNode.Properties)
	}
	bdb.Close()

	// Raw BadgerDB dump scan across EVERY key/value must NOT contain secretSSN or secretEmail.
	opts := badger.DefaultOptions(dir).WithReadOnly(true).WithLogger(nil)
	rawDB, err := badger.Open(opts)
	if err != nil {
		t.Fatalf("reopen raw badger readonly: %v", err)
	}
	defer rawDB.Close()
	err = rawDB.View(func(txn *badger.Txn) error {
		it := txn.NewIterator(badger.DefaultIteratorOptions)
		defer it.Close()
		for it.Rewind(); it.Valid(); it.Next() {
			val, err := it.Item().ValueCopy(nil)
			if err != nil {
				return err
			}
			if bytes.Contains(val, []byte(secretSSN)) || bytes.Contains(val, []byte(secretEmail)) {
				t.Fatalf("raw BadgerDB key %q leaked plaintext PII!", string(it.Item().Key()))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan raw badger: %v", err)
	}
}

func TestVaultTransitKMSProviderAdapter(t *testing.T) {
	// Mock Vault Transit API that XOR-wraps with a fixed byte for round-trip verification.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Vault-Token") != "vault-test-token" {
			http.Error(w, "unauthorized", http.StatusForbidden)
			return
		}
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch r.URL.Path {
		case "/v1/transit/encrypt/contextdb-kek":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]string{"ciphertext": "vault:v1:" + req["plaintext"] + ":" + req["context"]},
			})
		case "/v1/transit/decrypt/contextdb-kek":
			ct := req["ciphertext"]
			parts := bytes.Split([]byte(ct), []byte(":"))
			if len(parts) != 4 || string(parts[3]) != req["context"] {
				http.Error(w, "context mismatch", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": map[string]string{"plaintext": string(parts[2])},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	provider, err := store.NewVaultTransitKMSProvider(srv.URL, "vault-test-token", "contextdb-kek", srv.Client())
	if err != nil {
		t.Fatalf("NewVaultTransitKMSProvider: %v", err)
	}
	memGraph := memstore.NewGraphStore()
	memKV := memstore.NewKVStore()
	enc := store.NewEncryptedGraphStore(memGraph, memKV, provider)

	id := uuid.New()
	n := core.Node{
		ID:         id,
		Namespace:  "corp/finance",
		Properties: map[string]any{"text": "Q4 confidential revenue $42M"},
		ValidFrom:  time.Now().UTC(),
		TxTime:     time.Now().UTC(),
	}
	if err := enc.UpsertNode(context.Background(), n); err != nil {
		t.Fatalf("UpsertNode: %v", err)
	}
	// Reload via fresh EncryptedGraphStore instance to exercise UnwrapDEK over Vault Transit.
	enc2 := store.NewEncryptedGraphStore(memGraph, memKV, provider)
	got, err := enc2.GetNode(context.Background(), "corp/finance", id)
	if err != nil || got == nil || got.Properties["text"] != "Q4 confidential revenue $42M" {
		t.Fatalf("vault transit round-trip failed: err=%v got=%+v", err, got)
	}
	_ = base64.StdEncoding
}
