package outbound

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// The per-host limiter map must stay bounded: a hostile feed can name a fresh
// image hostname on every item, and each distinct host dialed would otherwise
// keep a map entry (and its spacing state) forever.
func TestHostLimiterEvictsIdleHosts(t *testing.T) {
	c := client(t, Config{Spacing: time.Nanosecond})
	const capHosts = maxTrackedHosts

	// Hold one host in use across the flood: eviction must skip it.
	held, err := c.acquire(context.Background(), "held.test")
	if err != nil {
		t.Fatal(err)
	}
	defer held()

	for i := 0; i < capHosts+100; i++ {
		release, err := c.acquire(context.Background(), fmt.Sprintf("flood-%d.test", i))
		if err != nil {
			t.Fatal(err)
		}
		release()
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.hosts) > capHosts {
		t.Fatalf("tracked hosts = %d, want <= %d", len(c.hosts), capHosts)
	}
	if _, ok := c.hosts["held.test"]; !ok {
		t.Fatal("in-use host was evicted")
	}
}
