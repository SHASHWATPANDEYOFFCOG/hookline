package ssrf

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func TestBlockedRanges(t *testing.T) {
	blocked := []string{
		"0.0.0.0", "0.1.2.3", // 0.0.0.0/8
		"127.0.0.1", "127.255.255.254", // loopback
		"10.0.0.1", "10.255.255.255", // private
		"172.16.0.1", "172.31.255.255", // private
		"192.168.1.1",                   // private
		"169.254.169.254", "169.254.0.1", // link-local + metadata
		"100.64.0.1", "100.127.255.255", // CGNAT
		"224.0.0.1", "255.255.255.255",
		"::1", "::", // IPv6 loopback, unspecified
		"fc00::1", "fd12:3456::1", // fc00::/7
		"fe80::1", "febf::1", // fe80::/10
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", // IPv4-mapped IPv6
		"64:ff9b::a00:1", // NAT64 of 10.0.0.1
	}
	for _, s := range blocked {
		if !IsBlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be blocked", s)
		}
	}
	allowed := []string{"1.1.1.1", "8.8.8.8", "172.32.0.1", "100.128.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"}
	for _, s := range allowed {
		if IsBlockedIP(netip.MustParseAddr(s)) {
			t.Errorf("%s should be allowed", s)
		}
	}
}

func TestValidateURL(t *testing.T) {
	ctx := context.Background()
	prod := Policy{}
	cases := []struct {
		url     string
		ok      bool
		blocked bool
	}{
		{"https://1.1.1.1/webhook", true, false},
		{"https://1.1.1.1:443/webhook", true, false},
		{"http://1.1.1.1/webhook", false, false},          // http needs dev flag
		{"https://1.1.1.1:8443/x", false, false},          // port
		{"ftp://1.1.1.1/x", false, false},                 // scheme
		{"https://user:pw@1.1.1.1/x", false, false},       // credentials
		{"https://127.0.0.1/x", false, true},              // loopback
		{"https://[::1]/x", false, true},                  // v6 loopback
		{"https://169.254.169.254/latest/meta-data", false, true},
		{"https://[::ffff:10.0.0.1]/x", false, true},      // mapped
		{"https://localhost/x", false, true},
		{"https://api.localhost/x", false, true},
		{"not a url", false, false},
	}
	for _, c := range cases {
		_, err := prod.ValidateURL(ctx, c.url)
		if (err == nil) != c.ok {
			t.Errorf("%s: ok=%v err=%v", c.url, c.ok, err)
		}
		if c.blocked && !errors.Is(err, ErrBlocked) {
			t.Errorf("%s: expected ErrBlocked, got %v", c.url, err)
		}
	}
	dev := Policy{AllowHTTP: true, AllowPrivate: true, AllowAnyPort: true}
	if _, err := dev.ValidateURL(ctx, "http://127.0.0.1:9000/hook"); err != nil {
		t.Fatalf("dev policy should allow local receiver: %v", err)
	}
}

func TestDialControl(t *testing.T) {
	p := Policy{}
	if err := p.Control("tcp4", "169.254.169.254:80", nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("metadata IP must be blocked at dial time, got %v", err)
	}
	if err := p.Control("tcp6", "[::ffff:127.0.0.1]:443", nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("mapped loopback must be blocked, got %v", err)
	}
	if err := p.Control("tcp4", "1.1.1.1:22", nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("port 22 must be blocked, got %v", err)
	}
	if err := p.Control("tcp4", "1.1.1.1:443", nil); err != nil {
		t.Fatalf("public 443 must be allowed, got %v", err)
	}
}
