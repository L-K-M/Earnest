package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// A public, unauthenticated device start must not store an unbounded
// client_name: the row lives in device_codes forever, so the name's length
// is capped before insert.
func TestDeviceStartRejectsOverlongClientName(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	a := NewAuth(db, time.Now, []byte(strings.Repeat("k", 32)))

	ok, err := a.StartDeviceAuth(ctx, strings.Repeat("n", maxDeviceClientName), "client-name-ok")
	if err != nil {
		t.Fatalf("name at the cap: %v", err)
	}
	var stored int
	if err := db.Pool().QueryRow(ctx, "SELECT octet_length(client_id) FROM device_codes WHERE device_code_hash=$1", hashSecret(ok.DeviceCode)).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != maxDeviceClientName {
		t.Fatalf("stored %d bytes, want %d", stored, maxDeviceClientName)
	}

	if _, err := a.StartDeviceAuth(ctx, strings.Repeat("n", maxDeviceClientName+1), "client-name-long"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("overlong name accepted: %v", err)
	}
	var count int
	if err := db.Pool().QueryRow(ctx, "SELECT count(*) FROM device_codes WHERE client_id=$1", strings.Repeat("n", maxDeviceClientName+1)).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("overlong name stored %d rows", count)
	}
}

// Polls are public: unknown codes must not be able to drive an unbounded
// number of database lookups from one client.
func TestDevicePollRateLimited(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	now := time.Now().UTC()
	a := NewAuth(db, func() time.Time { return now }, []byte(strings.Repeat("k", 32)))
	for i := 0; i < devicePollLimit; i++ {
		if _, err := a.PollDevice(ctx, "not-a-real-code", "client-poll"); !errors.Is(err, ErrExpiredToken) {
			t.Fatalf("poll %d: %v", i, err)
		}
	}
	if _, err := a.PollDevice(ctx, "not-a-real-code", "client-poll"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("overflow: %v", err)
	}
	// A different client keeps its own bucket, and starts do not count here.
	if _, err := a.PollDevice(ctx, "not-a-real-code", "client-other"); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("other client: %v", err)
	}
	if _, err := a.StartDeviceAuth(ctx, "phone", "client-poll"); err != nil {
		t.Fatalf("start in poll bucket: %v", err)
	}
	// An empty key skips the cap, which only tests use.
	if _, err := a.PollDevice(ctx, "not-a-real-code", ""); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("empty key: %v", err)
	}
	now = now.Add(devicePollWindow + time.Second)
	if _, err := a.PollDevice(ctx, "not-a-real-code", "client-poll"); !errors.Is(err, ErrExpiredToken) {
		t.Fatalf("window reset: %v", err)
	}
}

// Expired device_codes rows are unauthenticated writes that used to stay
// forever; the retention sweep must delete them once they are long past
// expiry, and keep fresh ones.
func TestPruneExpiredDeviceCodes(t *testing.T) {
	db := storetest.NewTemplate(t).New(t)
	ctx := context.Background()
	now := time.Now().UTC()
	a := NewAuth(db, func() time.Time { return now }, []byte(strings.Repeat("k", 32)))

	stale, err := a.StartDeviceAuth(ctx, "old phone", "client-prune")
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := a.StartDeviceAuth(ctx, "new phone", "client-prune")
	if err != nil {
		t.Fatal(err)
	}
	// Backdate the stale row past the retention margin (created_at must stay
	// before expires_at to satisfy the table's check).
	if _, err := db.Pool().Exec(ctx, "UPDATE device_codes SET created_at=$2, expires_at=$3 WHERE device_code_hash=$1",
		hashSecret(stale.DeviceCode), now.Add(-DeviceCodeRetention-2*time.Minute), now.Add(-DeviceCodeRetention-time.Minute)); err != nil {
		t.Fatal(err)
	}
	n, err := a.PruneExpiredDeviceCodes(ctx, DeviceCodeRetention)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("pruned %d rows, want 1", n)
	}
	var staleLeft, freshLeft int
	if err := db.Pool().QueryRow(ctx, "SELECT count(*) FROM device_codes WHERE device_code_hash=$1", hashSecret(stale.DeviceCode)).Scan(&staleLeft); err != nil {
		t.Fatal(err)
	}
	if err := db.Pool().QueryRow(ctx, "SELECT count(*) FROM device_codes WHERE device_code_hash=$1", hashSecret(fresh.DeviceCode)).Scan(&freshLeft); err != nil {
		t.Fatal(err)
	}
	if staleLeft != 0 || freshLeft != 1 {
		t.Fatalf("stale left %d, fresh left %d", staleLeft, freshLeft)
	}
	if _, err := a.PruneExpiredDeviceCodes(ctx, -time.Second); !errors.Is(err, ErrInvalid) {
		t.Fatalf("negative retention: %v", err)
	}
}
