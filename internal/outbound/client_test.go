package outbound

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestValidateURLBlocksPrivateAndMetadataTargets(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "")
	t.Setenv("CONTEXTDB_OUTBOUND_ALLOWLIST", "")
	blocked := []string{
		"http://127.0.0.1:7701/v1/stats",
		"http://[::1]:7701/v1/stats",
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/internal",
		"http://192.168.1.5/admin",
		"http://100.64.0.1/tailscale",
		"http://localhost:8080/",
		"file:///etc/passwd",
		"gopher://127.0.0.1:6379/",
	}
	for _, raw := range blocked {
		if _, err := ValidateURL(raw); err == nil {
			t.Fatalf("expected %q to be blocked", raw)
		}
	}
	if _, err := ValidateURL("https://example.com/webhook"); err != nil {
		t.Fatalf("expected public https URL to pass, got %v", err)
	}
}

func TestValidateURLEnforcesAllowlist(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "")
	t.Setenv("CONTEXTDB_OUTBOUND_ALLOWLIST", "hooks.example.com,https://api.trusted.org/v1/")
	if _, err := ValidateURL("https://hooks.example.com/ingest"); err != nil {
		t.Fatalf("allowlisted host failed: %v", err)
	}
	if _, err := ValidateURL("https://api.trusted.org/v1/search"); err != nil {
		t.Fatalf("allowlisted prefix failed: %v", err)
	}
	if _, err := ValidateURL("https://evil.example.net/hook"); err == nil {
		t.Fatalf("expected non-allowlisted host to fail")
	}
	bypasses := []string{
		"https://api.trusted.org.evil.com/v1/search",
		"https://api.trusted.org@evil.com/v1/search",
		"https://api.trusted.org/v1evil/search",
		"https://api.trusted.org/v1/../admin",
		"http://0.1.2.3/internal",
	}
	for _, bad := range bypasses {
		if _, err := ValidateURL(bad); err == nil {
			t.Fatalf("expected allowlist bypass %q to fail", bad)
		}
	}
}

func TestSafeClientBlocksLoopbackAtDialTime(t *testing.T) {
	t.Setenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND", "")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	client := NewSafeClient(2 * time.Second)
	if _, err := client.Get(ts.URL); err == nil {
		t.Fatalf("expected safe client to block loopback server %s", ts.URL)
	}
}

func TestClampTimeoutCapsUpperBound(t *testing.T) {
	if got := ClampTimeout(10*time.Minute, 5*time.Second); got != MaxTimeout {
		t.Fatalf("ClampTimeout = %v, want %v", got, MaxTimeout)
	}
	if got := ClampTimeout(0, 5*time.Second); got != 5*time.Second {
		t.Fatalf("ClampTimeout fallback = %v, want 5s", got)
	}
}
