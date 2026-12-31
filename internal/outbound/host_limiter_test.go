package outbound

import (
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestHostLimiterEvictsIdleHosts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const spacing = time.Second
		c := client(t, Config{Spacing: spacing})
		held, err := c.acquire(context.Background(), "held.test")
		if err != nil {
			t.Fatal(err)
		}
		defer held()

		// A feed can name a different image host for every item. All the
		// idle limiters should expire together, leaving the active one.
		for i := 0; i < 128; i++ {
			release, err := c.acquire(context.Background(), fmt.Sprintf("image-%d.test", i))
			if err != nil {
				t.Fatal(err)
			}
			release()
		}

		time.Sleep(spacing)
		synctest.Wait()
		c.mu.Lock()
		defer c.mu.Unlock()
		if len(c.hosts) != 1 || c.hosts["held.test"] == nil {
			t.Fatalf("expected only the active host after expiry, got %d hosts", len(c.hosts))
		}
	})
}
