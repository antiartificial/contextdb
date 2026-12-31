package core

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// GovernancePolicy defines declarative per-namespace compliance and access rules
// enforced at ingest and retrieval boundaries.
type GovernancePolicy struct {
	DefaultTTLSeconds int64     `json:"default_ttl_seconds,omitempty"`
	RedactPII         bool      `json:"redact_pii,omitempty"`
	AllowedSources    []string  `json:"allowed_sources,omitempty"`
	DeniedSources     []string  `json:"denied_sources,omitempty"`
	RequiredTags      []string  `json:"required_tags,omitempty"`
	DeniedTags        []string  `json:"denied_tags,omitempty"`
	UpdatedAt         time.Time `json:"updated_at,omitempty"`
	UpdatedBy         string    `json:"updated_by,omitempty"`
}

// GovernancePolicyKVKey returns the KVStore key storing the policy for ns.
func GovernancePolicyKVKey(ns string) string {
	return "policy:ns:" + ns
}

// IsEmpty reports whether no governance restrictions are configured.
func (p *GovernancePolicy) IsEmpty() bool {
	if p == nil {
		return true
	}
	return p.DefaultTTLSeconds <= 0 &&
		!p.RedactPII &&
		len(p.AllowedSources) == 0 &&
		len(p.DeniedSources) == 0 &&
		len(p.RequiredTags) == 0 &&
		len(p.DeniedTags) == 0
}

// ValidateSource checks sourceID against AllowedSources and DeniedSources.
func (p *GovernancePolicy) ValidateSource(sourceID string) error {
	if p == nil {
		return nil
	}
	src := strings.TrimSpace(sourceID)
	for _, denied := range p.DeniedSources {
		if strings.EqualFold(strings.TrimSpace(denied), src) && src != "" {
			return fmt.Errorf("source %q is denied by namespace governance policy", src)
		}
	}
	if len(p.AllowedSources) > 0 {
		for _, allowed := range p.AllowedSources {
			if strings.EqualFold(strings.TrimSpace(allowed), src) && src != "" {
				return nil
			}
		}
		return fmt.Errorf("source %q is not in namespace governance policy allowed_sources", src)
	}
	return nil
}

var (
	rePIIEmail  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	rePIISSN    = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	rePIICard   = regexp.MustCompile(`\b(?:\d[ -]*?){13,16}\b`)
	rePIIAWSKey = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	rePIIToken  = regexp.MustCompile(`\b(?:sk-[A-Za-z0-9_\-]{12,}|cdb_[A-Za-z0-9_]{12,})\b`)
)

// RedactPIIString replaces common PII and credential patterns with typed redaction markers.
func RedactPIIString(s string) (string, int) {
	if s == "" {
		return s, 0
	}
	count := 0
	apply := func(re *regexp.Regexp, repl string) {
		matches := re.FindAllStringIndex(s, -1)
		if len(matches) > 0 {
			count += len(matches)
			s = re.ReplaceAllString(s, repl)
		}
	}
	apply(rePIIEmail, "[REDACTED_EMAIL]")
	apply(rePIISSN, "[REDACTED_SSN]")
	apply(rePIIAWSKey, "[REDACTED_AWS_KEY]")
	apply(rePIIToken, "[REDACTED_SECRET]")
	apply(rePIICard, "[REDACTED_CARD]")
	return s, count
}

// RedactProperties scrubs PII from string values inside props (excluding routing keys).
func RedactProperties(props map[string]any) int {
	if len(props) == 0 {
		return 0
	}
	total := 0
	for k, v := range props {
		if k == "source_id" || k == "branch_id" || k == "base_namespace" {
			continue
		}
		if s, ok := v.(string); ok {
			redacted, n := RedactPIIString(s)
			if n > 0 {
				props[k] = redacted
				total += n
			}
		}
	}
	return total
}

// AllowsNode evaluates ABAC RequiredTags and DeniedTags against node labels and "tags" property.
func (p *GovernancePolicy) AllowsNode(n Node) bool {
	if p == nil || (len(p.RequiredTags) == 0 && len(p.DeniedTags) == 0) {
		return true
	}
	tags := make(map[string]bool, len(n.Labels)+4)
	for _, lbl := range n.Labels {
		tags[strings.ToLower(strings.TrimSpace(lbl))] = true
	}
	if rawTags, ok := n.Properties["tags"]; ok {
		switch tv := rawTags.(type) {
		case string:
			for _, part := range strings.Split(tv, ",") {
				if trimmed := strings.ToLower(strings.TrimSpace(part)); trimmed != "" {
					tags[trimmed] = true
				}
			}
		case []string:
			for _, part := range tv {
				tags[strings.ToLower(strings.TrimSpace(part))] = true
			}
		case []any:
			for _, item := range tv {
				if s, ok := item.(string); ok {
					tags[strings.ToLower(strings.TrimSpace(s))] = true
				}
			}
		}
	}
	for _, denied := range p.DeniedTags {
		if tags[strings.ToLower(strings.TrimSpace(denied))] {
			return false
		}
	}
	for _, req := range p.RequiredTags {
		if !tags[strings.ToLower(strings.TrimSpace(req))] {
			return false
		}
	}
	return true
}
