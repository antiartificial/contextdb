package store_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/core"
	"github.com/antiartificial/contextdb/internal/store"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestAWSAndGCPKMSProvidersAndOnlineDEKRotation(t *testing.T) {
	ctx := context.Background()

	// 1. Mock AWS KMS server verifying SigV4 header presence & EncryptionContext binding.
	awsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/") || r.Header.Get("X-Amz-Date") == "" {
			http.Error(w, "missing sigv4", http.StatusForbidden)
			return
		}
		var req map[string]any
		_ = json.NewDecoder(r.Body).Decode(&req)
		ec, _ := req["EncryptionContext"].(map[string]any)
		tenant, _ := ec["tenant"].(string)
		switch r.Header.Get("X-Amz-Target") {
		case "TrentService.Encrypt":
			pt, _ := base64.StdEncoding.DecodeString(req["Plaintext"].(string))
			blob := append([]byte(tenant+"|"), pt...)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"CiphertextBlob": base64.StdEncoding.EncodeToString(blob),
			})
		case "TrentService.Decrypt":
			blob, _ := base64.StdEncoding.DecodeString(req["CiphertextBlob"].(string))
			prefix := tenant + "|"
			if !strings.HasPrefix(string(blob), prefix) {
				http.Error(w, "invalid encryption context", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{
				"Plaintext": base64.StdEncoding.EncodeToString(blob[len(prefix):]),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer awsSrv.Close()

	awsProvider, err := store.NewAWSKMSProvider(store.AWSKMSConfig{
		Region:          "us-west-2",
		KeyID:           "alias/contextdb-prod",
		AccessKeyID:     "AKIAIOSFODNN7EXAMPLE",
		SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY",
		Endpoint:        awsSrv.URL,
		HTTPClient:      awsSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewAWSKMSProvider: %v", err)
	}

	rawGraph := memstore.NewGraphStore()
	kv := memstore.NewKVStore()
	enc := store.NewEncryptedGraphStore(rawGraph, kv, awsProvider)

	n1 := uuid.New()
	if err := enc.UpsertNode(ctx, core.Node{
		ID: n1, Namespace: "acme/vault",
		Properties: map[string]any{"text": "AWS KMS secret v1", "source_id": "s1"},
		ValidFrom:  time.Now().UTC(), TxTime: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("UpsertNode v1: %v", err)
	}

	// Rotate DEK from v1 -> v2 and re-encrypt acme/vault online.
	rot, err := enc.RotateTenantDEK(ctx, "acme", []string{"acme/vault"})
	if err != nil || rot.PreviousVersion != 1 || rot.NewVersion != 2 || rot.Reencrypted != 1 {
		t.Fatalf("RotateTenantDEK failed: err=%v rep=%+v", err, rot)
	}

	// Fresh EncryptedGraphStore instance must unwrap v2 DEK via AWS KMS and decrypt cleanly.
	encReloaded := store.NewEncryptedGraphStore(rawGraph, kv, awsProvider)
	got, err := encReloaded.GetNode(ctx, "acme/vault", n1)
	if err != nil || got == nil || got.Properties["text"] != "AWS KMS secret v1" {
		t.Fatalf("reloaded read after rotation failed: err=%v got=%+v", err, got)
	}
	// Verify raw stored envelope was bumped to kv=2.
	rawStored, _ := rawGraph.GetNode(ctx, "acme/vault", n1)
	envBytes, _ := json.Marshal(rawStored.Properties["_enc"])
	if !strings.Contains(string(envBytes), `"kv":2`) {
		t.Fatalf("expected re-encrypted envelope kv:2, got %s", string(envBytes))
	}

	// 2. Mock GCP Cloud KMS server verifying Bearer auth + AAD binding.
	gcpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer gcp-oauth-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req map[string]string
		_ = json.NewDecoder(r.Body).Decode(&req)
		aad := req["additionalAuthenticatedData"]
		if strings.HasSuffix(r.URL.Path, ":encrypt") {
			pt, _ := base64.StdEncoding.DecodeString(req["plaintext"])
			ct := append([]byte(aad+"|"), pt...)
			_ = json.NewEncoder(w).Encode(map[string]string{"ciphertext": base64.StdEncoding.EncodeToString(ct)})
			return
		}
		if strings.HasSuffix(r.URL.Path, ":decrypt") {
			ct, _ := base64.StdEncoding.DecodeString(req["ciphertext"])
			prefix := aad + "|"
			if !strings.HasPrefix(string(ct), prefix) {
				http.Error(w, "aad mismatch", http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"plaintext": base64.StdEncoding.EncodeToString(ct[len(prefix):])})
			return
		}
		http.NotFound(w, r)
	}))
	defer gcpSrv.Close()

	gcpProvider, err := store.NewGCPKMSProvider(store.GCPKMSConfig{
		KeyResourceName: "projects/p1/locations/global/keyRings/r1/cryptoKeys/k1",
		AccessToken:     "gcp-oauth-tok",
		Endpoint:        gcpSrv.URL,
		HTTPClient:      gcpSrv.Client(),
	})
	if err != nil {
		t.Fatalf("NewGCPKMSProvider: %v", err)
	}
	gcpEnc := store.NewEncryptedGraphStore(memstore.NewGraphStore(), memstore.NewKVStore(), gcpProvider)
	n2 := uuid.New()
	if err := gcpEnc.UpsertNode(ctx, core.Node{
		ID: n2, Namespace: "beta/secure",
		Properties: map[string]any{"text": "GCP Cloud KMS secret"},
		ValidFrom:  time.Now().UTC(), TxTime: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("GCP UpsertNode: %v", err)
	}
	got2, err := gcpEnc.GetNode(ctx, "beta/secure", n2)
	if err != nil || got2 == nil || got2.Properties["text"] != "GCP Cloud KMS secret" {
		t.Fatalf("GCP decrypt failed: err=%v got=%+v", err, got2)
	}
}
