package compact_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/compact"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestGDPRKeyStorePersistsAcrossRestartAndPublishesJWKS(t *testing.T) {
	ctx := context.Background()
	kv := memstore.NewKVStore()

	// Instance 1 generates and persists an Ed25519 key in KV.
	ks1 := compact.NewGDPRKeyStore(kv, "")
	signer1, err := ks1.Signer(ctx)
	if err != nil {
		t.Fatalf("ks1 Signer: %v", err)
	}
	rep := &compact.ErasureReport{
		RequestedAt:    time.Now().UTC(),
		CompletedAt:    time.Now().UTC(),
		Namespace:      "eu/users",
		SourceID:       "user:42",
		NodesRetracted: 2,
		VectorsDeleted: 2,
		NodeIDs:        []uuid.UUID{uuid.New()},
	}
	cert, err := signer1.Sign(rep, "article 17")
	if err != nil {
		t.Fatalf("sign: %v", err)
	}

	// Instance 2 simulates server restart backed by the same KVStore.
	ks2 := compact.NewGDPRKeyStore(kv, "")
	jwks, err := ks2.JWKS(ctx)
	if err != nil || len(jwks.Keys) != 1 {
		t.Fatalf("JWKS after restart: err=%v jwks=%+v", err, jwks)
	}
	if jwks.Keys[0].Kty != "OKP" || jwks.Keys[0].Crv != "Ed25519" || jwks.Keys[0].Kid != cert.KeyID {
		t.Fatalf("unexpected JWKS entry: %+v", jwks.Keys[0])
	}

	// Offline verification using only the JWKS public key `x`.
	pubBytes, err := base64.RawURLEncoding.DecodeString(jwks.Keys[0].X)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		t.Fatalf("decode JWKS x: err=%v len=%d", err, len(pubBytes))
	}
	if err := compact.VerifyErasureCertificateEd25519(cert, ed25519.PublicKey(pubBytes)); err != nil {
		t.Fatalf("offline JWKS verify failed: %v", err)
	}

	// Verify against ks2 succeeds.
	if err := ks2.Verify(ctx, cert); err != nil {
		t.Fatalf("ks2.Verify failed: %v", err)
	}

	// Certificate signed by a rogue key must be rejected by ks2.Verify.
	rogue, _ := compact.NewEd25519ErasureSigner("rogue-key", nil)
	rogueCert, _ := rogue.Sign(rep, "forged")
	if err := ks2.Verify(ctx, rogueCert); err == nil {
		t.Fatalf("expected rogue-signed certificate to fail ks2.Verify")
	}
}
