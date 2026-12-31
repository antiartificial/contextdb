package core_test

import (
	"strings"
	"testing"

	"github.com/antiartificial/contextdb/internal/core"
)

func TestGovernancePolicySourceRedactionAndABAC(t *testing.T) {
	pol := &core.GovernancePolicy{
		RedactPII:      true,
		AllowedSources: []string{"trusted-a", "trusted-b"},
		DeniedSources:  []string{"trusted-b"},
		RequiredTags:   []string{"approved"},
		DeniedTags:     []string{"restricted"},
	}

	if err := pol.ValidateSource("trusted-a"); err != nil {
		t.Fatalf("expected trusted-a allowed, got %v", err)
	}
	if err := pol.ValidateSource("trusted-b"); err == nil {
		t.Fatalf("expected explicitly denied source trusted-b rejected")
	}
	if err := pol.ValidateSource("unknown-src"); err == nil {
		t.Fatalf("expected unlisted source rejected")
	}

	out, n := core.RedactPIIString("Contact alice@example.com SSN 123-45-6789 key sk-abcdefgh123456")
	if n < 3 || strings.Contains(out, "alice@example.com") || strings.Contains(out, "123-45-6789") || strings.Contains(out, "sk-abcdefgh123456") {
		t.Fatalf("PII redaction incomplete (n=%d): %q", n, out)
	}

	if !pol.AllowsNode(core.Node{Labels: []string{"Claim", "approved"}}) {
		t.Fatalf("expected approved node allowed")
	}
	if pol.AllowsNode(core.Node{Labels: []string{"Claim"}}) {
		t.Fatalf("expected node missing required tag rejected")
	}
	if pol.AllowsNode(core.Node{Labels: []string{"Claim", "approved"}, Properties: map[string]any{"tags": "restricted,internal"}}) {
		t.Fatalf("expected node with denied tag rejected")
	}
}
