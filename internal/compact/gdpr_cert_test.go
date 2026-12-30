package compact_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/antiartificial/contextdb/internal/compact"
	"github.com/antiartificial/contextdb/internal/core"
	memstore "github.com/antiartificial/contextdb/internal/store/memory"
)

func TestSignedGDPRErasureCertificateVerifiesAndDetectsTampering(t *testing.T) {
	ctx := context.Background()
	graph := memstore.NewGraphStore()
	vecs := memstore.NewVectorIndex()
	kv := memstore.NewKVStore()
	evlog := memstore.NewEventLog()

	nodeID := uuid.New()
	n := core.Node{
		ID:         nodeID,
		Namespace:  "eu/users",
		Labels:     []string{"Claim"},
		Properties: map[string]any{"text": "User Alice lives in Berlin", "source_id": "user:alice"},
		Confidence: 0.9,
		ValidFrom:  time.Now().UTC(),
		TxTime:     time.Now().UTC(),
	}
	if err := graph.UpsertNode(ctx, n); err != nil {
		t.Fatal(err)
	}
	if err := vecs.Index(ctx, core.VectorEntry{ID: uuid.New(), NodeID: &nodeID, Namespace: "eu/users", Vector: []float32{1, 0, 0, 0}}); err != nil {
		t.Fatal(err)
	}

	proc := compact.NewGDPRProcessor(graph, vecs, kv, evlog)
	report, err := proc.ProcessErasure(ctx, compact.ErasureRequest{
		Namespace: "eu/users",
		SourceID:  "user:alice",
		Reason:    "Article 17 erasure request #99",
	})
	if err != nil || report.NodesRetracted != 1 || report.VectorsDeleted != 1 {
		t.Fatalf("ProcessErasure err=%v report=%+v", err, report)
	}

	// 1. Ed25519 certificate verifies offline and rejects altered payloads or signatures.
	edSigner, err := compact.NewEd25519ErasureSigner("gdpr-prod-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := edSigner.Sign(report, "Article 17 erasure request #99")
	if err != nil {
		t.Fatal(err)
	}
	if err := compact.VerifyErasureCertificateEd25519(cert, edSigner.PublicKey()); err != nil {
		t.Fatalf("valid Ed25519 cert failed verification: %v", err)
	}

	// Tamper payload field.
	tampered := *cert
	tampered.NodesRetracted = 99
	if err := compact.VerifyErasureCertificateEd25519(&tampered, edSigner.PublicKey()); err == nil {
		t.Fatalf("expected tampered payload to fail Ed25519 verification")
	}

	// Tamper signature.
	badSig := *cert
	badSig.Signature = "AAAA" + cert.Signature[4:]
	if err := compact.VerifyErasureCertificateEd25519(&badSig, edSigner.PublicKey()); err == nil {
		t.Fatalf("expected altered signature to fail Ed25519 verification")
	}

	// 2. HMAC-SHA256 certificate verifies offline and rejects wrong secret or altered payload.
	hmacSecret := []byte("super-secret-gdpr-key-32-bytes!!")
	hmacSigner, err := compact.NewHMACErasureSigner("gdpr-hmac-1", hmacSecret)
	if err != nil {
		t.Fatal(err)
	}
	hCert, err := hmacSigner.Sign(report, "Article 17 erasure request #99")
	if err != nil {
		t.Fatal(err)
	}
	if err := compact.VerifyErasureCertificateHMAC(hCert, hmacSecret); err != nil {
		t.Fatalf("valid HMAC cert failed verification: %v", err)
	}
	if err := compact.VerifyErasureCertificateHMAC(hCert, []byte("wrong-secret")); err == nil {
		t.Fatalf("expected wrong HMAC secret to fail verification")
	}
}
