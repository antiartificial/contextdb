package store

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// AWSKMSConfig configures the native AWS KMS SigV4 provider.
type AWSKMSConfig struct {
	Region          string
	KeyID           string
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Endpoint        string // optional override (e.g. LocalStack or test server)
	HTTPClient      *http.Client
}

// AWSKMSProvider implements KMSProvider over AWS KMS JSON RPC using AWS SigV4.
type AWSKMSProvider struct {
	cfg   AWSKMSConfig
	nowFn func() time.Time
}

// NewAWSKMSProvider constructs a native AWS KMS provider with zero external SDK deps.
func NewAWSKMSProvider(cfg AWSKMSConfig) (*AWSKMSProvider, error) {
	cfg.Region = strings.TrimSpace(cfg.Region)
	cfg.KeyID = strings.TrimSpace(cfg.KeyID)
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.KeyID == "" {
		return nil, fmt.Errorf("aws kms requires key_id")
	}
	if strings.TrimSpace(cfg.AccessKeyID) == "" || strings.TrimSpace(cfg.SecretAccessKey) == "" {
		return nil, fmt.Errorf("aws kms requires access_key_id and secret_access_key")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		cfg.Endpoint = fmt.Sprintf("https://kms.%s.amazonaws.com", cfg.Region)
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &AWSKMSProvider{cfg: cfg, nowFn: time.Now}, nil
}

func (a *AWSKMSProvider) KeyID() string { return "aws-kms:" + a.cfg.KeyID }

func (a *AWSKMSProvider) WrapDEK(ctx context.Context, tenant string, plaintextDEK []byte) ([]byte, error) {
	reqBody := map[string]any{
		"KeyId":             a.cfg.KeyID,
		"Plaintext":         base64.StdEncoding.EncodeToString(plaintextDEK),
		"EncryptionContext": map[string]string{"tenant": tenant},
	}
	var out struct {
		CiphertextBlob string `json:"CiphertextBlob"`
	}
	if err := a.call(ctx, "TrentService.Encrypt", reqBody, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.CiphertextBlob)
}

func (a *AWSKMSProvider) UnwrapDEK(ctx context.Context, tenant string, wrappedDEK []byte) ([]byte, error) {
	reqBody := map[string]any{
		"KeyId":             a.cfg.KeyID,
		"CiphertextBlob":    base64.StdEncoding.EncodeToString(wrappedDEK),
		"EncryptionContext": map[string]string{"tenant": tenant},
	}
	var out struct {
		Plaintext string `json:"Plaintext"`
	}
	if err := a.call(ctx, "TrentService.Decrypt", reqBody, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.Plaintext)
}

func (a *AWSKMSProvider) call(ctx context.Context, target string, payload any, dst any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.cfg.Endpoint+"/", bytes.NewReader(raw))
	if err != nil {
		return err
	}
	u, err := url.Parse(a.cfg.Endpoint)
	if err != nil {
		return err
	}
	now := a.nowFn().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(raw)

	req.Header.Set("Content-Type", "application/x-amz-json-1.1")
	req.Header.Set("X-Amz-Target", target)
	req.Header.Set("X-Amz-Date", amzDate)
	if a.cfg.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", a.cfg.SessionToken)
	}

	// Build AWS SigV4 Authorization header.
	canonicalHeaders := fmt.Sprintf("content-type:application/x-amz-json-1.1\nhost:%s\nx-amz-date:%s\nx-amz-target:%s\n",
		u.Host, amzDate, target)
	signedHeaders := "content-type;host;x-amz-date;x-amz-target"
	if a.cfg.SessionToken != "" {
		canonicalHeaders = fmt.Sprintf("content-type:application/x-amz-json-1.1\nhost:%s\nx-amz-date:%s\nx-amz-security-token:%s\nx-amz-target:%s\n",
			u.Host, amzDate, a.cfg.SessionToken, target)
		signedHeaders = "content-type;host;x-amz-date;x-amz-security-token;x-amz-target"
	}
	canonicalReq := strings.Join([]string{
		http.MethodPost,
		"/",
		"",
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := fmt.Sprintf("%s/%s/kms/aws4_request", dateStamp, a.cfg.Region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalReq)),
	}, "\n")
	signingKey := awsSigV4SigningKey(a.cfg.SecretAccessKey, dateStamp, a.cfg.Region, "kms")
	sig := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))
	authHeader := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		a.cfg.AccessKeyID, scope, signedHeaders, sig)
	req.Header.Set("Authorization", authHeader)

	resp, err := a.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("aws kms %s status %d: %s", target, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key, msg []byte) []byte {
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(msg)
	return m.Sum(nil)
}

func awsSigV4SigningKey(secret, dateStamp, region, service string) []byte {
	kDate := hmacSHA256([]byte("AWS4"+secret), []byte(dateStamp))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte(service))
	return hmacSHA256(kService, []byte("aws4_request"))
}

// GCPKMSConfig configures the native GCP Cloud KMS REST provider.
type GCPKMSConfig struct {
	// KeyResourceName is the full Cloud KMS CryptoKey resource name:
	// projects/{project}/locations/{loc}/keyRings/{ring}/cryptoKeys/{key}
	KeyResourceName string
	AccessToken     string
	TokenFunc       func(context.Context) (string, error)
	Endpoint        string // defaults to https://cloudkms.googleapis.com
	HTTPClient      *http.Client
}

// GCPKMSProvider implements KMSProvider over Google Cloud KMS REST v1 API.
type GCPKMSProvider struct {
	cfg GCPKMSConfig
}

// NewGCPKMSProvider constructs a native GCP Cloud KMS provider.
func NewGCPKMSProvider(cfg GCPKMSConfig) (*GCPKMSProvider, error) {
	cfg.KeyResourceName = strings.TrimLeft(strings.TrimSpace(cfg.KeyResourceName), "/")
	if cfg.KeyResourceName == "" {
		return nil, fmt.Errorf("gcp kms requires key_resource_name")
	}
	if strings.TrimSpace(cfg.AccessToken) == "" && cfg.TokenFunc == nil {
		return nil, fmt.Errorf("gcp kms requires access_token or token_func")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		cfg.Endpoint = "https://cloudkms.googleapis.com"
	}
	cfg.Endpoint = strings.TrimRight(cfg.Endpoint, "/")
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 10 * time.Second}
	}
	return &GCPKMSProvider{cfg: cfg}, nil
}

func (g *GCPKMSProvider) KeyID() string { return "gcp-kms:" + g.cfg.KeyResourceName }

func (g *GCPKMSProvider) WrapDEK(ctx context.Context, tenant string, plaintextDEK []byte) ([]byte, error) {
	body := map[string]string{
		"plaintext":                   base64.StdEncoding.EncodeToString(plaintextDEK),
		"additionalAuthenticatedData": base64.StdEncoding.EncodeToString([]byte("contextdb:dek:" + tenant)),
	}
	var out struct {
		Ciphertext string `json:"ciphertext"`
	}
	if err := g.call(ctx, ":encrypt", body, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.Ciphertext)
}

func (g *GCPKMSProvider) UnwrapDEK(ctx context.Context, tenant string, wrappedDEK []byte) ([]byte, error) {
	body := map[string]string{
		"ciphertext":                  base64.StdEncoding.EncodeToString(wrappedDEK),
		"additionalAuthenticatedData": base64.StdEncoding.EncodeToString([]byte("contextdb:dek:" + tenant)),
	}
	var out struct {
		Plaintext string `json:"plaintext"`
	}
	if err := g.call(ctx, ":decrypt", body, &out); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(out.Plaintext)
}

func (g *GCPKMSProvider) call(ctx context.Context, action string, body any, dst any) error {
	tok := g.cfg.AccessToken
	if g.cfg.TokenFunc != nil {
		var err error
		tok, err = g.cfg.TokenFunc(ctx)
		if err != nil {
			return fmt.Errorf("gcp kms token: %w", err)
		}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("%s/v1/%s%s", g.cfg.Endpoint, g.cfg.KeyResourceName, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+tok)

	resp, err := g.cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("gcp kms %s status %d: %s", action, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return json.NewDecoder(resp.Body).Decode(dst)
}
