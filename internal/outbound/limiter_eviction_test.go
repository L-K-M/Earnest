package outbound

import (
	"context"
	"testing"
	"time"
)

func TestLimiterSpacingWithQueuedWaiters(t *testing.T) {
	const spacing = 200 * time.Millisecond
	c := client(t, Config{Spacing: spacing})
	releaseHolder, err := c.acquire(context.Background(), "busy.test")
	if err != nil {
		t.Fatal(err)
	}
	holderReleased := false
	defer func() {
		if !holderReleased {
			releaseHolder()
		}
	}()

	// Hold the host longer than its spacing so both waiters start with an
	// already-elapsed deadline; each must still get a full spacing.
	time.Sleep(spacing + 50*time.Millisecond)
	type acquired struct {
		at      time.Time
		release func()
		err     error
	}
	acquiredCh := make(chan acquired, 2)
	for i := 0; i < 2; i++ {
		go func() {
			release, err := c.acquire(context.Background(), "busy.test")
			acquiredCh <- acquired{at: time.Now(), release: release, err: err}
		}()
	}
	// Wait until both waiters are registered before releasing the holder, so
	// they are queued on its gate instead of arriving later.
	deadline := time.Now().Add(2 * time.Second)
	refs := 0
	for {
		c.mu.Lock()
		if h := c.hosts["busy.test"]; h != nil {
			refs = h.refs
		}
		c.mu.Unlock()
		if refs == 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("waiters did not queue on host limiter: refs = %d", refs)
		}
		time.Sleep(time.Millisecond)
	}
	releaseHolder()
	holderReleased = true

	second := <-acquiredCh
	if second.err != nil {
		t.Fatal(second.err)
	}
	second.release()
	third := <-acquiredCh
	if third.err != nil {
		t.Fatal(third.err)
	}
	third.release()

	if gap := third.at.Sub(second.at); gap < spacing-25*time.Millisecond {
		t.Fatalf("second and third starts only %v apart, want %v", gap, spacing)
	}
}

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
