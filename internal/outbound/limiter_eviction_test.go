package outbound

import (
	"context"
	"testing"
	"time"
)

func TestLimiterEvictsIdleHost(t *testing.T) {
	c := client(t, Config{Spacing: time.Millisecond})
	release, err := c.acquire(context.Background(), "idle.test")
	if err != nil {
		t.Fatal(err)
	}
	held := true
	defer func() {
		if held {
			release()
		}
	}()

	// An active host must remain registered even after its spacing elapsed.
	time.Sleep(5 * time.Millisecond)
	c.mu.Lock()
	_, present := c.hosts["idle.test"]
	c.mu.Unlock()
	if !present {
		t.Fatal("active host limiter was evicted")
	}

	release()
	held = false
	deadline := time.Now().Add(2 * time.Second)
	for {
		c.mu.Lock()
		count := len(c.hosts)
		c.mu.Unlock()
		if count == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("idle host limiter remains after release: %d entries", count)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
