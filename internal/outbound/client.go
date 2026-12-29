// Package outbound provides SSRF-hardened HTTP validation and transport for
// server-initiated webhook and acquisition connector requests.
package outbound

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strings"
	"time"
)

const (
	// DefaultTimeout is used when a caller omits or passes a non-positive timeout.
	DefaultTimeout = 10 * time.Second
	// MaxTimeout caps caller-supplied outbound request timeouts.
	MaxTimeout = 30 * time.Second
	// MaxErrorBodyBytes caps bytes read for error diagnostics without echoing
	// large internal payloads.
	MaxErrorBodyBytes = 512
)

var (
	cgnatPrefix       = netip.MustParsePrefix("100.64.0.0/10")
	thisNetworkPrefix = netip.MustParsePrefix("0.0.0.0/8")
)

// ClampTimeout returns a bounded timeout in (0, MaxTimeout].
func ClampTimeout(d, fallback time.Duration) time.Duration {
	if d <= 0 {
		d = fallback
	}
	if d <= 0 {
		d = DefaultTimeout
	}
	if d > MaxTimeout {
		return MaxTimeout
	}
	return d
}

// AllowPrivate reports whether outbound calls to private/loopback targets are
// explicitly enabled by operator environment configuration.
func AllowPrivate() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("CONTEXTDB_ALLOW_PRIVATE_OUTBOUND")), "true")
}

// ValidateURL checks scheme, host, allowlist, and literal IP restrictions before
// any outbound request is constructed.
func ValidateURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return nil, fmt.Errorf("invalid outbound url: %w", err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("outbound url must use http or https")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return nil, fmt.Errorf("outbound url requires a host")
	}
	if allowlist := parseAllowlist(os.Getenv("CONTEXTDB_OUTBOUND_ALLOWLIST")); len(allowlist) > 0 {
		if !matchesAllowlist(u, host, allowlist) {
			return nil, fmt.Errorf("outbound host %q is not in CONTEXTDB_OUTBOUND_ALLOWLIST", host)
		}
	}
	if !AllowPrivate() {
		lower := strings.ToLower(host)
		if lower == "localhost" || strings.HasSuffix(lower, ".localhost") || strings.HasSuffix(lower, ".internal") {
			return nil, fmt.Errorf("outbound target %q is blocked by private-network policy", host)
		}
		if addr, err := netip.ParseAddr(host); err == nil {
			if isBlockedAddr(addr) {
				return nil, fmt.Errorf("outbound target %q is blocked by private-network policy", host)
			}
		}
	}
	return u, nil
}

// NewSafeClient returns an http.Client that caps timeouts, refuses HTTP
// redirects, and validates resolved destination IPs at dial time.
func NewSafeClient(timeout time.Duration) *http.Client {
	timeout = ClampTimeout(timeout, DefaultTimeout)
	allowPrivate := AllowPrivate()
	dialer := &net.Dialer{
		Timeout:   timeout,
		KeepAlive: 30 * time.Second,
	}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %q", host)
			}
			var allowed []netip.Addr
			for _, ip := range ips {
				if !allowPrivate && isBlockedAddr(ip) {
					return nil, fmt.Errorf("outbound IP %s for %q is blocked by private-network policy", ip.String(), host)
				}
				allowed = append(allowed, ip)
			}
			var lastErr error
			for _, ip := range allowed {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
		TLSHandshakeTimeout:   min(timeout, 10*time.Second),
		ResponseHeaderTimeout: timeout,
		MaxIdleConns:          16,
		IdleConnTimeout:       30 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func isBlockedAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	return !addr.IsValid() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() ||
		thisNetworkPrefix.Contains(addr) ||
		cgnatPrefix.Contains(addr)
}

func parseAllowlist(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func matchesAllowlist(u *url.URL, host string, allowlist []string) bool {
	if u.User != nil {
		return false
	}
	lowerHost := strings.ToLower(host)
	cleanTargetPath := path.Clean("/" + u.Path)
	for _, rawRule := range allowlist {
		rule := strings.TrimSpace(rawRule)
		if rule == "" {
			continue
		}
		lowerRule := strings.ToLower(rule)
		if strings.HasPrefix(lowerRule, "http://") || strings.HasPrefix(lowerRule, "https://") {
			parsed, err := url.Parse(rule)
			if err != nil || parsed.User != nil {
				continue
			}
			if !strings.EqualFold(u.Scheme, parsed.Scheme) {
				continue
			}
			if !strings.EqualFold(host, parsed.Hostname()) {
				continue
			}
			if parsed.Port() != "" && u.Port() != parsed.Port() {
				continue
			}
			if parsed.Path != "" && parsed.Path != "/" {
				cleanRulePath := path.Clean("/" + parsed.Path)
				if cleanTargetPath != cleanRulePath && !strings.HasPrefix(cleanTargetPath, strings.TrimSuffix(cleanRulePath, "/")+"/") {
					continue
				}
			}
			return true
		}
		if lowerHost == lowerRule || strings.HasSuffix(lowerHost, "."+lowerRule) {
			return true
		}
	}
	return false
}
