// Package ssrf stops endpoint URLs from reaching internal networks or cloud metadata.
//
// Two layers: ValidateURL runs when an endpoint is created or updated (scheme, port, and the
// addresses the host resolves to right now), and Dialer().Control re-checks the exact IP
// being connected to at dial time. The second layer is what defeats DNS rebinding, where a
// hostname resolves to a public IP at creation and to 169.254.169.254 at delivery.
package ssrf

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// ErrBlocked marks an address or URL refused by policy. Callers record ssrf_blocked.
var ErrBlocked = errors.New("ssrf: destination blocked")

var blockedPrefixes = mustPrefixes(
	"0.0.0.0/8",          // "this" network
	"10.0.0.0/8",         // private
	"100.64.0.0/10",      // CGNAT
	"127.0.0.0/8",        // loopback
	"169.254.0.0/16",     // link-local, includes 169.254.169.254 metadata
	"172.16.0.0/12",      // private
	"192.0.0.0/24",       // IETF protocol assignments
	"192.0.2.0/24",       // TEST-NET-1
	"192.168.0.0/16",     // private
	"198.18.0.0/15",      // benchmarking
	"198.51.100.0/24",    // TEST-NET-2
	"203.0.113.0/24",     // TEST-NET-3
	"224.0.0.0/4",        // multicast
	"240.0.0.0/4",        // reserved, includes 255.255.255.255
	"::/128",             // unspecified
	"::1/128",            // loopback
	"64:ff9b::/96",       // NAT64 can embed private IPv4
	"100::/64",           // discard
	"2001:db8::/32",      // documentation
	"fc00::/7",           // unique local
	"fe80::/10",          // link-local
	"ff00::/8",           // multicast
)

func mustPrefixes(cidrs ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(cidrs))
	for i, c := range cidrs {
		out[i] = netip.MustParsePrefix(c)
	}
	return out
}

// Policy configures what is allowed. The zero value is the production policy.
type Policy struct {
	AllowHTTP    bool // dev flag ALLOW_HTTP_ENDPOINTS
	AllowPrivate bool // dev/test flag: permit loopback/private targets (local chaos receiver)
	AllowAnyPort bool // dev/test flag paired with AllowPrivate (receiver on :9000)
}

// IsBlockedIP reports whether ip is in a blocked range. IPv4-mapped IPv6 (::ffff:10.0.0.1)
// is unmapped first so it cannot smuggle a private IPv4 address past the IPv4 rules.
func IsBlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

func (p Policy) ipAllowed(ip netip.Addr) bool {
	if p.AllowPrivate {
		return true
	}
	return !IsBlockedIP(ip)
}

// ValidateURL checks syntax, scheme, port and credentials, then resolves the host and
// rejects it if any resolved address is blocked.
func (p Policy) ValidateURL(ctx context.Context, raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("must be an absolute URL")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !p.AllowHTTP {
			return nil, fmt.Errorf("must use https")
		}
	default:
		return nil, fmt.Errorf("scheme %q is not allowed", u.Scheme)
	}
	if u.User != nil {
		return nil, fmt.Errorf("must not contain credentials")
	}
	if u.Fragment != "" {
		return nil, fmt.Errorf("must not contain a fragment")
	}
	if port := u.Port(); port != "" && !p.AllowAnyPort {
		if port != "443" && port != "80" {
			return nil, fmt.Errorf("port %s is not allowed (only 80 and 443)", port)
		}
	}
	host := u.Hostname()
	if strings.EqualFold(host, "localhost") || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		if !p.AllowPrivate {
			return nil, fmt.Errorf("%w: localhost", ErrBlocked)
		}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if !p.ipAllowed(ip) {
			return nil, fmt.Errorf("%w: %s is a private or reserved address", ErrBlocked, ip)
		}
		return u, nil
	}
	rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupNetIP(rctx, "ip", host)
	if err != nil || len(addrs) == 0 {
		return nil, fmt.Errorf("host %q does not resolve", host)
	}
	for _, a := range addrs {
		if !p.ipAllowed(a) {
			return nil, fmt.Errorf("%w: %s resolves to a private or reserved address", ErrBlocked, host)
		}
	}
	return u, nil
}

// Control is a net.Dialer Control hook. It runs after DNS resolution with the literal IP
// being dialed, so a rebinding attack cannot slip past it.
func (p Policy) Control(network, address string, _ syscall.RawConn) error {
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: bad address %q", ErrBlocked, address)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return fmt.Errorf("%w: unparseable ip %q", ErrBlocked, host)
	}
	if !p.ipAllowed(ip) {
		return fmt.Errorf("%w: %s", ErrBlocked, ip)
	}
	if !p.AllowAnyPort {
		if port, _ := strconv.Atoi(portStr); port != 443 && port != 80 {
			return fmt.Errorf("%w: port %d", ErrBlocked, port)
		}
	}
	return nil
}

// Dialer returns a dialer with a 5 s connect timeout and the dial-time IP check.
func (p Policy) Dialer() *net.Dialer {
	return &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second, Control: p.Control}
}
