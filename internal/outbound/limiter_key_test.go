package outbound

import (
	"context"
	"testing"
	"time"
)

// One host must have one limiter, whatever spelling the feed used: ASCII
// case, a final dot, IPv6 textual variants and IDNA punycode all dial the
// same server, so each of them currently gets its own spacing window and
// the publisher sees k requests per spacing period instead of one.
func TestLimiterKeyCanonicalizesHostSpellings(t *testing.T) {
	c := client(t, Config{Spacing: time.Millisecond})
	variants := []string{
		"example.test",
		"Example.Test",  // ASCII case
		"example.test.", // final dot, same DNS name
		"2001:db8::1",   // IPv6 short form
		"2001:0db8:0000:0000:0000:0000:0000:0001", // same address, long form
		"2001:db8:0:0:0:0:0:1",                    // same address, another form
		"bücher.test",                             // IDNA name
		"xn--bcher-kva.test",                      // its punycode
	}
	// Read the keys while a request holds its limiter: an idle one may be
	// dropped at any time.
	seen := map[string]bool{}
	for _, v := range variants {
		r, err := c.acquire(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		c.mu.Lock()
		for k := range c.hosts {
			seen[k] = true
		}
		c.mu.Unlock()
		r()
	}
	keys := make([]string, 0, len(seen))
	for k := range seen {
		keys = append(keys, k)
	}
	t.Logf("limiter keys for %d spellings: %v", len(variants), keys)
	if len(keys) != 3 {
		t.Fatalf("distinct limiter keys = %d, want 3 (example.test, 2001:db8::1, bücher.test): %v", len(keys), keys)
	}
}
