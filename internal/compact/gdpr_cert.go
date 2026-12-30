package compact

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
)

// ErasureCertificate is a tamper-evident, offline-verifiable receipt proving
// completion of a GDPR right-to-erasure request across graph, vector, and KV stores.
type ErasureCertificate struct {
	CertificateID    string    `json:"certificate_id"`
	Version          string    `json:"version"`
	Algorithm        string    `json:"algorithm"` // "Ed25519" or "HMAC-SHA256"
	KeyID            string    `json:"key_id"`
	IssuedAt         time.Time `json:"issued_at"`
	Namespace        string    `json:"namespace"`
	SourceID         string    `json:"source_id"`
	Reason           string    `json:"reason,omitempty"`
	RequestedAt      time.Time `json:"requested_at"`
	CompletedAt      time.Time `json:"completed_at"`
	NodesRetracted   int       `json:"nodes_retracted"`
	VectorsDeleted   int       `json:"vectors_deleted"`
	EdgesInvalidated int       `json:"edges_invalidated"`
	EventsRedacted   int       `json:"events_redacted"`
	NodeIDs          []string  `json:"node_ids"`
	PayloadSHA256    string    `json:"payload_sha256"`
	Signature        string    `json:"signature"`
	PublicKey        string    `json:"public_key,omitempty"`
}

type canonicalErasurePayload struct {
	CertificateID    string   `json:"certificate_id"`
	Version          string   `json:"version"`
	Algorithm        string   `json:"algorithm"`
	KeyID            string   `json:"key_id"`
	IssuedAt         string   `json:"issued_at"`
	Namespace        string   `json:"namespace"`
	SourceID         string   `json:"source_id"`
	Reason           string   `json:"reason,omitempty"`
	RequestedAt      string   `json:"requested_at"`
	CompletedAt      string   `json:"completed_at"`
	NodesRetracted   int      `json:"nodes_retracted"`
	VectorsDeleted   int      `json:"vectors_deleted"`
	EdgesInvalidated int      `json:"edges_invalidated"`
	EventsRedacted   int      `json:"events_redacted"`
	NodeIDs          []string `json:"node_ids"`
}

func (c *ErasureCertificate) canonicalBytes() ([]byte, string, error) {
	ids := append([]string(nil), c.NodeIDs...)
	sort.Strings(ids)
	p := canonicalErasurePayload{
		CertificateID:    c.CertificateID,
		Version:          c.Version,
		Algorithm:        c.Algorithm,
		KeyID:            c.KeyID,
		IssuedAt:         c.IssuedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano),
		Namespace:        c.Namespace,
		SourceID:         c.SourceID,
		Reason:           c.Reason,
		RequestedAt:      c.RequestedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano),
		CompletedAt:      c.CompletedAt.UTC().Truncate(time.Microsecond).Format(time.RFC3339Nano),
		NodesRetracted:   c.NodesRetracted,
		VectorsDeleted:   c.VectorsDeleted,
		EdgesInvalidated: c.EdgesInvalidated,
		EventsRedacted:   c.EventsRedacted,
		NodeIDs:          ids,
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return nil, "", err
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

// ErasureSigner cryptographically signs GDPR erasure receipts.
type ErasureSigner struct {
	keyID  string
	alg    string
	edPriv ed25519.PrivateKey
	edPub  ed25519.PublicKey
	hmac   []byte
}

// NewEd25519ErasureSigner creates an Ed25519 certificate signer. If priv is nil,
// a fresh ephemeral key pair is generated.
func NewEd25519ErasureSigner(keyID string, priv ed25519.PrivateKey) (*ErasureSigner, error) {
	if keyID == "" {
		keyID = "gdpr-ed25519-1"
	}
	if len(priv) == 0 {
		pub, generated, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, fmt.Errorf("generate ed25519 key: %w", err)
		}
		return &ErasureSigner{keyID: keyID, alg: "Ed25519", edPriv: generated, edPub: pub}, nil
	}
	if len(priv) != ed25519.PrivateKeySize {
		return nil, fmt.Errorf("invalid ed25519 private key length %d", len(priv))
	}
	pub := priv.Public().(ed25519.PublicKey)
	return &ErasureSigner{keyID: keyID, alg: "Ed25519", edPriv: priv, edPub: pub}, nil
}

// NewHMACErasureSigner creates an HMAC-SHA256 certificate signer.
func NewHMACErasureSigner(keyID string, secret []byte) (*ErasureSigner, error) {
	if len(secret) == 0 {
		return nil, fmt.Errorf("hmac secret is required")
	}
	if keyID == "" {
		keyID = "gdpr-hmac-1"
	}
	cp := append([]byte(nil), secret...)
	return &ErasureSigner{keyID: keyID, alg: "HMAC-SHA256", hmac: cp}, nil
}

// PublicKey returns the Ed25519 public key (nil for HMAC signers).
func (s *ErasureSigner) PublicKey() ed25519.PublicKey {
	if s == nil {
		return nil
	}
	return s.edPub
}

// Sign builds and cryptographically signs an ErasureCertificate from report.
func (s *ErasureSigner) Sign(report *ErasureReport, reason string) (*ErasureCertificate, error) {
	if s == nil {
		return nil, fmt.Errorf("erasure signer is nil")
	}
	if report == nil {
		return nil, fmt.Errorf("erasure report is nil")
	}
	nodeIDs := make([]string, len(report.NodeIDs))
	for i, id := range report.NodeIDs {
		nodeIDs[i] = id.String()
	}
	sort.Strings(nodeIDs)

	cert := &ErasureCertificate{
		CertificateID:    uuid.New().String(),
		Version:          "1.0",
		Algorithm:        s.alg,
		KeyID:            s.keyID,
		IssuedAt:         time.Now().UTC().Truncate(time.Microsecond),
		Namespace:        report.Namespace,
		SourceID:         report.SourceID,
		Reason:           reason,
		RequestedAt:      report.RequestedAt.UTC().Truncate(time.Microsecond),
		CompletedAt:      report.CompletedAt.UTC().Truncate(time.Microsecond),
		NodesRetracted:   report.NodesRetracted,
		VectorsDeleted:   report.VectorsDeleted,
		EdgesInvalidated: report.EdgesInvalidated,
		EventsRedacted:   report.EventsRedacted,
		NodeIDs:          nodeIDs,
	}
	canonical, digestHex, err := cert.canonicalBytes()
	if err != nil {
		return nil, err
	}
	cert.PayloadSHA256 = digestHex

	switch s.alg {
	case "Ed25519":
		sig := ed25519.Sign(s.edPriv, canonical)
		cert.Signature = base64.RawURLEncoding.EncodeToString(sig)
		cert.PublicKey = base64.RawURLEncoding.EncodeToString(s.edPub)
	case "HMAC-SHA256":
		mac := hmac.New(sha256.New, s.hmac)
		_, _ = mac.Write(canonical)
		cert.Signature = base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	default:
		return nil, fmt.Errorf("unsupported algorithm %q", s.alg)
	}
	return cert, nil
}

// VerifyErasureCertificateEd25519 verifies an Ed25519 erasure certificate offline.
// If pub is nil, it falls back to cert.PublicKey.
func VerifyErasureCertificateEd25519(cert *ErasureCertificate, pub ed25519.PublicKey) error {
	if cert == nil {
		return fmt.Errorf("certificate is nil")
	}
	if cert.Algorithm != "Ed25519" {
		return fmt.Errorf("expected Ed25519 algorithm, got %q", cert.Algorithm)
	}
	if len(pub) == 0 {
		decoded, err := base64.RawURLEncoding.DecodeString(cert.PublicKey)
		if err != nil || len(decoded) != ed25519.PublicKeySize {
			return fmt.Errorf("invalid embedded ed25519 public key")
		}
		pub = ed25519.PublicKey(decoded)
	}
	canonical, digestHex, err := cert.canonicalBytes()
	if err != nil {
		return err
	}
	if cert.PayloadSHA256 != digestHex {
		return fmt.Errorf("payload_sha256 mismatch (altered certificate payload)")
	}
	sig, err := base64.RawURLEncoding.DecodeString(cert.Signature)
	if err != nil || len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("invalid ed25519 signature encoding")
	}
	if !ed25519.Verify(pub, canonical, sig) {
		return fmt.Errorf("invalid ed25519 signature")
	}
	return nil
}

// VerifyErasureCertificateHMAC verifies an HMAC-SHA256 erasure certificate offline.
func VerifyErasureCertificateHMAC(cert *ErasureCertificate, secret []byte) error {
	if cert == nil {
		return fmt.Errorf("certificate is nil")
	}
	if cert.Algorithm != "HMAC-SHA256" {
		return fmt.Errorf("expected HMAC-SHA256 algorithm, got %q", cert.Algorithm)
	}
	if len(secret) == 0 {
		return fmt.Errorf("hmac secret is required")
	}
	canonical, digestHex, err := cert.canonicalBytes()
	if err != nil {
		return err
	}
	if cert.PayloadSHA256 != digestHex {
		return fmt.Errorf("payload_sha256 mismatch (altered certificate payload)")
	}
	gotSig, err := base64.RawURLEncoding.DecodeString(cert.Signature)
	if err != nil {
		return fmt.Errorf("invalid hmac signature encoding")
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(canonical)
	if !hmac.Equal(gotSig, mac.Sum(nil)) {
		return fmt.Errorf("invalid hmac signature")
	}
	return nil
}
