package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store"
	"github.com/L-K-M/Earnest/internal/store/storetest"
	"github.com/L-K-M/Earnest/internal/syncmodel"
)

// A clock can be finer than the database's microseconds. The change-log event
// must still carry exactly the time that the row stores: a client that replays
// the log has to reach the same state as one that bootstraps.
func TestStateEventsCarryStoredPrecision(t *testing.T) {
	template := storetest.NewTemplate(t)
	occurred := time.Now().UTC().Add(-time.Minute).Truncate(time.Second).Add(744348955 * time.Nanosecond)
	want := occurred.Truncate(time.Microsecond)

	for _, tc := range []struct {
		name  string
		write func(context.Context, *syncTestFixture, Actor, syncmodel.Write, int64) error
	}{
		{"batch", func(ctx context.Context, f *syncTestFixture, a Actor, w syncmodel.Write, _ int64) error {
			_, err := f.s.Batch(ctx, a, []syncmodel.Write{w})
			return err
		}},
		{"through", func(ctx context.Context, f *syncTestFixture, a Actor, w syncmodel.Write, sub int64) error {
			end := uint64(1)
			_, err := f.s.Through(ctx, a, ThroughRequest{Write: w, ThroughSeq: &end, Scope: syncmodel.Scope{Kind: syncmodel.ScopeSubscriptions, IDs: []syncmodel.ID{syncmodel.ID(sub)}}})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			f := newSyncTestFixture(t, template)
			user := f.user(t, "reader")
			principal := f.principal(t, user, PrincipalHuman, "reader")
			actor := f.actor(user, principal, PrincipalHuman)
			feed := f.feed(t, "precise", 0)
			sub := f.subscribe(t, user, feed)
			entry := f.entryAt(t, feed, 1, time.Now().Add(-time.Hour), nil)
			cursor, err := f.s.BootstrapCursor(ctx, actor)
			if err != nil {
				t.Fatal(err)
			}

			if err := tc.write(ctx, f, actor, syncmodel.Write{
				OpID: "precise", Principal: syncmodel.ID(principal), EntryID: syncmodel.ID(entry),
				Register: syncmodel.Seen, Value: syncmodel.SeenValue,
				Base: cursor, OccurredAt: occurred, Kind: syncmodel.Explicit,
			}, sub); err != nil {
				t.Fatal(err)
			}

			stored, err := store.LoadState(ctx, f.db.Pool(), principal, entry)
			if err != nil {
				t.Fatal(err)
			}
			if !stored.Seen.OccurredAt.Equal(want) {
				t.Fatalf("stored time = %s, want %s", stored.Seen.OccurredAt, want)
			}
			page, err := f.s.Changes(ctx, actor, cursor, 10)
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Changes) != 1 {
				t.Fatalf("changes = %d, want 1", len(page.Changes))
			}
			var change syncmodel.Change
			if err := json.Unmarshal(page.Changes[0].Payload, &change); err != nil {
				t.Fatal(err)
			}
			results := change.Results
			if change.Range != nil {
				results = change.Range.Results
			}
			if len(results) != 1 || results[0].State != stored {
				t.Fatalf("event state = %+v, stored %+v", results, stored)
			}
		})
	}
}
