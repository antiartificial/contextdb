package compact

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/antiartificial/contextdb/internal/store"
)

const gdprKeyStoreKVKey = "gdpr:signing_keys:v1"

// GDPRPublicJWK represents an RFC 8037 OKP Ed25519 public key in JWKS format.
type GDPRPublicJWK struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	X   string `json:"x"`
}

// GDPRJWKSet is a standard JWKS document for offline erasure certificate verification.
type GDPRJWKSet struct {
	Keys []GDPRPublicJWK `json:"keys"`
}

type storedGDPRKey struct {
	KeyID      string    `json:"key_id"`
	PrivateKey string    `json:"private_key"` // base64url raw 64-byte Ed25519 private key
	PublicKey  string    `json:"public_key"`  // base64url raw 32-byte Ed25519 public key
	CreatedAt  time.Time `json:"created_at"`
	Active     bool      `json:"active"`
}

// GDPRKeyStore manages persistent Ed25519 signing keys for GDPR erasure certificates
// and publishes their public keys as JWKS for offline auditor verification.
type GDPRKeyStore struct {
	kv            store.KVStore
	configuredKey string

	mu     sync.RWMutex
	active *ErasureSigner
	pubs   map[string]ed25519.PublicKey
	order  []string
}

// NewGDPRKeyStore constructs a persistent Ed25519 key store backed by kv.
// When configuredKey is non-empty (PEM PKCS#8, 64-hex seed, 128-hex private key,
// or base64 32/64-byte key), it takes precedence over auto-generated KV keys.
func NewGDPRKeyStore(kv store.KVStore, configuredKey string) *GDPRKeyStore {
	return &GDPRKeyStore{
		kv:            kv,
		configuredKey: strings.TrimSpace(configuredKey),
		pubs:          make(map[string]ed25519.PublicKey),
	}
}

func keyIDForPub(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return "gdpr-" + hex.EncodeToString(sum[:6])
}

func parseEd25519KeyMaterial(raw string) (ed25519.PrivateKey, error) {
	raw = strings.TrimSpace(raw)
	if block, _ := pem.Decode([]byte(raw)); block != nil {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err != nil {
			return nil, fmt.Errorf("parse gdpr pem private key: %w", err)
		}
		priv, ok := parsed.(ed25519.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("gdpr pem key is not Ed25519")
		}
		return priv, nil
	}
	if b, err := hex.DecodeString(raw); err == nil {
		if len(b) == ed25519.SeedSize {
			return ed25519.NewKeyFromSeed(b), nil
		}
		if len(b) == ed25519.PrivateKeySize {
			return ed25519.PrivateKey(b), nil
		}
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil {
			if len(b) == ed25519.SeedSize {
				return ed25519.NewKeyFromSeed(b), nil
			}
			if len(b) == ed25519.PrivateKeySize {
				return ed25519.PrivateKey(b), nil
			}
		}
	}
	return nil, fmt.Errorf("invalid gdpr ed25519 signing key material (expected PEM, 32-byte seed, or 64-byte key)")
}

func (ks *GDPRKeyStore) ensureLoaded(ctx context.Context) error {
	ks.mu.RLock()
	if ks.active != nil {
		ks.mu.RUnlock()
		return nil
	}
	ks.mu.RUnlock()

	ks.mu.Lock()
	defer ks.mu.Unlock()
	if ks.active != nil {
		return nil
	}

	if ks.configuredKey != "" {
		priv, err := parseEd25519KeyMaterial(ks.configuredKey)
		if err != nil {
			return err
		}
		pub := priv.Public().(ed25519.PublicKey)
		kid := keyIDForPub(pub)
		signer, err := NewEd25519ErasureSigner(kid, priv)
		if err != nil {
			return err
		}
		ks.active = signer
		ks.pubs[kid] = pub
		ks.order = []string{kid}
		return nil
	}

	// Attempt to load persisted keys from KVStore.
	if ks.kv != nil {
		if raw, err := ks.kv.Get(ctx, gdprKeyStoreKVKey); err == nil && len(raw) > 0 {
			var records []storedGDPRKey
			if err := json.Unmarshal(raw, &records); err == nil && len(records) > 0 {
				for _, rec := range records {
					pubBytes, err := base64.RawURLEncoding.DecodeString(rec.PublicKey)
					if err != nil || len(pubBytes) != ed25519.PublicKeySize {
						continue
					}
					ks.pubs[rec.KeyID] = ed25519.PublicKey(pubBytes)
					ks.order = append(ks.order, rec.KeyID)
					if rec.Active && rec.PrivateKey != "" {
						privBytes, err := base64.RawURLEncoding.DecodeString(rec.PrivateKey)
						if err == nil && len(privBytes) == ed25519.PrivateKeySize {
							if s, err := NewEd25519ErasureSigner(rec.KeyID, ed25519.PrivateKey(privBytes)); err == nil {
								ks.active = s
							}
						}
					}
				}
				if ks.active != nil {
					return nil
				}
			}
		}
	}

	// First-time bootstrap: generate a persistent Ed25519 key pair and save to KVStore.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return fmt.Errorf("generate persistent gdpr key: %w", err)
	}
	kid := keyIDForPub(pub)
	signer, err := NewEd25519ErasureSigner(kid, priv)
	if err != nil {
		return err
	}
	if ks.kv != nil {
		rec := []storedGDPRKey{{
			KeyID:      kid,
			PrivateKey: base64.RawURLEncoding.EncodeToString(priv),
			PublicKey:  base64.RawURLEncoding.EncodeToString(pub),
			CreatedAt:  time.Now().UTC(),
			Active:     true,
		}}
		if raw, err := json.Marshal(rec); err == nil {
			if err := ks.kv.Set(ctx, gdprKeyStoreKVKey, raw, 0); err != nil {
				return fmt.Errorf("persist gdpr signing key: %w", err)
			}
		}
	}
	ks.active = signer
	ks.pubs[kid] = pub
	ks.order = []string{kid}
	return nil
}

// Signer returns the active persistent Ed25519 erasure signer.
func (ks *GDPRKeyStore) Signer(ctx context.Context) (*ErasureSigner, error) {
	if err := ks.ensureLoaded(ctx); err != nil {
		return nil, err
	}
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	return ks.active, nil
}

// JWKS returns all trusted Ed25519 public keys in standard JWKS format.
func (ks *GDPRKeyStore) JWKS(ctx context.Context) (GDPRJWKSet, error) {
	if err := ks.ensureLoaded(ctx); err != nil {
		return GDPRJWKSet{}, err
	}
	ks.mu.RLock()
	defer ks.mu.RUnlock()
	keys := make([]GDPRPublicJWK, 0, len(ks.order))
	for _, kid := range ks.order {
		pub := ks.pubs[kid]
		keys = append(keys, GDPRPublicJWK{
			Kty: "OKP",
			Crv: "Ed25519",
			Use: "sig",
			Alg: "EdDSA",
			Kid: kid,
			X:   base64.RawURLEncoding.EncodeToString(pub),
		})
	}
	return GDPRJWKSet{Keys: keys}, nil
}

// Verify checks cert strictly against the trusted public keys held by this key store.
func (ks *GDPRKeyStore) Verify(ctx context.Context, cert *ErasureCertificate) error {
	if cert == nil {
		return fmt.Errorf("certificate is nil")
	}
	if err := ks.ensureLoaded(ctx); err != nil {
		return err
	}
	ks.mu.RLock()
	pub, ok := ks.pubs[cert.KeyID]
	ks.mu.RUnlock()
	if !ok {
		return fmt.Errorf("untrusted gdpr signing key_id %q", cert.KeyID)
	}
	return VerifyErasureCertificateEd25519(cert, pub)
}
