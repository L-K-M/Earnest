package clientip

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

func TestKeyDirectPeer(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "203.0.113.7:51234"
	// A direct peer's forwarding header must be ignored.
	r.Header.Set("X-Forwarded-For", "198.51.100.9")
	key, ok := Key(r)
	if !ok || key != "203.0.113.7" {
		t.Fatalf("direct peer: got %q, %v", key, ok)
	}
}

func TestKeyLoopbackProxyForwarded(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	// Proxies append, so the rightmost entry is the one the proxy observed;
	// the client-chosen leftmost entry must be ignored.
	r.Header.Set("X-Forwarded-For", "203.0.113.99, 198.51.100.9")
	key, ok := Key(r)
	if !ok || key != "198.51.100.9" {
		t.Fatalf("forwarded: got %q, %v", key, ok)
	}
}

func TestKeyLoopbackProxySkipsLoopbackHops(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	r.Header.Set("X-Forwarded-For", "203.0.113.99, 127.0.0.1, 198.51.100.9")
	key, ok := Key(r)
	if !ok || key != "198.51.100.9" {
		t.Fatalf("chain: got %q, %v", key, ok)
	}
}

func TestKeyLoopbackProxyAllLoopbackChain(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	r.Header.Set("X-Forwarded-For", "127.0.0.1, ::1")
	if _, ok := Key(r); ok {
		t.Fatal("all-loopback chain must not yield a key")
	}
}

func TestKeyMappedLoopbackPeerUsesForwardedHeader(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "[::ffff:127.0.0.1]:8080"
	r.Header.Set("X-Forwarded-For", "198.51.100.9")
	key, ok := Key(r)
	if !ok || key != "198.51.100.9" {
		t.Fatalf("mapped loopback: got %q, %v", key, ok)
	}
}

func TestKeyMappedDirectPeerIsCanonicalized(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "[::ffff:203.0.113.7]:51234"
	key, ok := Key(r)
	if !ok || key != "203.0.113.7" {
		t.Fatalf("mapped direct peer: got %q, %v", key, ok)
	}
}

func TestKeyLoopbackProxyWithoutHeader(t *testing.T) {
	for _, remote := range []string{"127.0.0.1:8080", "[::1]:8080"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = remote
		if key, ok := Key(r); ok {
			t.Fatalf("loopback %q without header: got %q, true", remote, key)
		}
	}
}

func TestKeyNonIPRemoteAddr(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "localhost"
	if key, ok := Key(r); ok {
		t.Fatalf("non-IP RemoteAddr: got %q, true", key)
	}
}

func TestKeyLoopbackProxyGarbageHeader(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	r.Header.Set("X-Forwarded-For", "not-an-ip")
	if _, ok := Key(r); ok {
		t.Fatal("garbage forwarded header must not yield a key")
	}
}

func TestKeyUnspecifiedForwarded(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	r.Header.Set("X-Forwarded-For", "0.0.0.0")
	if _, ok := Key(r); ok {
		t.Fatal("unspecified forwarded address must not yield a key")
	}
}

func TestKeyMappedUnspecifiedForwarded(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	r.Header.Set("X-Forwarded-For", "::ffff:0.0.0.0")
	if _, ok := Key(r); ok {
		t.Fatal("mapped unspecified forwarded address must not yield a key")
	}
}

func TestKeyRepeatedForwardedHeaderLines(t *testing.T) {
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "127.0.0.1:8080"
	// A proxy may append its entry as a separate header line rather than
	// extending the existing one; the rightmost entry is still the observed peer.
	r.Header.Add("X-Forwarded-For", "203.0.113.99")
	r.Header.Add("X-Forwarded-For", "198.51.100.9")
	key, ok := Key(r)
	if !ok || key != "198.51.100.9" {
		t.Fatalf("repeated header lines: got %q, %v", key, ok)
	}
}

// gateway is a Docker bridge gateway: in Compose, a proxy on the host such as
// `tailscale serve` reaches the container from this address, not loopback.
var gateway = WithProxies([]netip.Prefix{netip.MustParsePrefix("172.18.0.1/32")})

func TestKeyConfiguredGatewayProxyForwarded(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = "172.18.0.1:40000"
	r.Header.Set("X-Forwarded-For", "203.0.113.9, 100.64.0.5")
	if got, ok := gateway.key(r); !ok || got != "100.64.0.5" {
		t.Fatalf("key = %q, %v; want the tailnet client the proxy appended", got, ok)
	}
}

func TestKeyUnconfiguredGatewayIsTheClient(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = "172.18.0.1:40000"
	r.Header.Set("X-Forwarded-For", "100.64.0.5")
	if got, ok := Loopback.key(r); !ok || got != "172.18.0.1" {
		t.Fatalf("key = %q, %v; an untrusted peer's header must be ignored", got, ok)
	}
}

func TestKeyConfiguredProxyKeepsLoopbackAndSkipsTrustedHops(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = "127.0.0.1:40000"
	r.Header.Set("X-Forwarded-For", "100.64.0.7, 172.18.0.1, 127.0.0.1")
	if got, ok := gateway.key(r); !ok || got != "100.64.0.7" {
		t.Fatalf("key = %q, %v; want the first untrusted entry from the right", got, ok)
	}
}

func TestKeyDirectPeerSpoofIgnoredWithConfiguredProxy(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = "192.0.2.10:40000"
	r.Header.Set("X-Forwarded-For", "100.64.0.5")
	if got, ok := gateway.key(r); !ok || got != "192.0.2.10" {
		t.Fatalf("key = %q, %v; a direct LAN client must not choose its bucket", got, ok)
	}
}

func TestMiddlewareResolvesKeyForHandlers(t *testing.T) {
	var got string
	var ok bool
	handler := Middleware(gateway, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok = Key(r)
	}))
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	r.RemoteAddr = "172.18.0.1:40000"
	r.Header.Set("X-Forwarded-For", "100.64.0.5")
	handler.ServeHTTP(httptest.NewRecorder(), r)
	if !ok || got != "100.64.0.5" {
		t.Fatalf("Key under Middleware = %q, %v; want the configured proxy honoured", got, ok)
	}
}

// One IPv6 /64 is one subscriber, not one address: an outsider rotating
// interface identifiers would otherwise get an unlimited number of
// rate-limit buckets (and the login/device maps grow per bucket).
func TestKeyIPv6GroupedBySlash64(t *testing.T) {
	seen := map[string]bool{}
	for i := 1; i <= 1000; i++ {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = fmt.Sprintf("[2001:db8:abcd:12:%x::1]:51234", i)
		key, ok := Key(r)
		if !ok {
			t.Fatal("no key for IPv6 peer")
		}
		seen[key] = true
	}
	if len(seen) != 1 {
		t.Fatalf("%d distinct buckets for 1000 addresses in one /64, want 1", len(seen))
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "[2001:db8:abcd:13::1]:51234"
	other, _ := Key(r)
	if other == "" || seen[other] {
		t.Fatalf("a different /64 must keep its own bucket, got %q", other)
	}
}

// The forwarded header is grouped the same way when a trusted proxy reports
// the client.
func TestKeyForwardedIPv6GroupedBySlash64(t *testing.T) {
	seen := map[string]bool{}
	for i := 1; i <= 100; i++ {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = "127.0.0.1:8080"
		r.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:abcd:99:%x::1", i))
		key, ok := Key(r)
		if !ok {
			t.Fatal("no key for forwarded IPv6")
		}
		seen[key] = true
	}
	if len(seen) != 1 {
		t.Fatalf("%d distinct buckets for forwarded addresses in one /64, want 1", len(seen))
	}
}

// Devices of one tailnet can share a /64 (fd7a:115c:a1e0::/64) and stay apart.
func TestKeyPrivateIPv6KeepsItsOwnBucket(t *testing.T) {
	seen := map[string]bool{}
	for _, address := range []string{"fd7a:115c:a1e0::1", "fd7a:115c:a1e0::2", "fd7a:115c:a1e0::3"} {
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = "[" + address + "]:51234"
		key, ok := Key(r)
		if !ok {
			t.Fatalf("no key for %s", address)
		}
		seen[key] = true
	}
	if len(seen) != 3 {
		t.Fatalf("%d buckets for three devices of one tailnet, want 3: %v", len(seen), seen)
	}
}
