package service

import (
	"context"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// Atom requires <updated> but not <published>, and Hugo's default template,
// xkcd and others publish only the former. Such an entry is dated by its
// update instead of by the fetch that found it, and keeps that first date
// when a later edit moves <updated>.
func TestIngestDatesUnpublishedItemsByTheirUpdate(t *testing.T) {
	template := storetest.NewTemplate(t)
	ctx := context.Background()
	written := time.Date(2026, 9, 27, 0, 0, 0, 0, time.UTC)

	t.Run("updates_without_publication_semantics_stay_undated", func(t *testing.T) {
		f := newCoreFixture(t, template)
		item := coreItem("modified-only")
		item.UpdatedAt = &written
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
		if got := storedPublication(t, f, item); got != nil {
			t.Fatalf("published_at = %v, want no publication date", got)
		}
	})

	t.Run("stored_date_and_stability", func(t *testing.T) {
		f := newCoreFixture(t, template)
		item := coreItem("updated-only")
		item.PublicationFromUpdate = true
		item.UpdatedAt = &written
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
		if got := storedPublication(t, f, item); got == nil || !got.Equal(written) {
			t.Fatalf("published_at = %v, want the item's update %v", got, written)
		}

		// An edit moves <updated>; the article was still published when first seen.
		edited := written.Add(48 * time.Hour)
		item.UpdatedAt = &edited
		item.ContentHash = coreHash("edited body")
		item.ContentHTML = "<p>edited</p>"
		summary, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}})
		if err != nil || summary.Updated != 1 {
			t.Fatalf("edit: %+v %v", summary, err)
		}
		if got := storedPublication(t, f, item); got == nil || !got.Equal(written) {
			t.Fatalf("edit moved published_at to %v, want %v", got, written)
		}

		// A publisher date, when one appears, still wins.
		explicit := written.Add(-24 * time.Hour)
		item.PublishedAt = &explicit
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
		if got := storedPublication(t, f, item); got == nil || !got.Equal(explicit) {
			t.Fatalf("published_at = %v, want the publisher's %v", got, explicit)
		}
	})

	t.Run("rows_stored_without_a_date_heal", func(t *testing.T) {
		f := newCoreFixture(t, template)
		item := coreItem("legacy")
		item.PublicationFromUpdate = true
		item.UpdatedAt = &written
		id := f.ingest(t, "legacy")
		if _, err := f.db.Pool().Exec(ctx, "UPDATE entries SET published_at=NULL,updated_at=NULL WHERE id=$1", id); err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
		if got := storedPublication(t, f, item); got == nil || !got.Equal(written) {
			t.Fatalf("published_at = %v, want %v after the next fetch", got, written)
		}
	})

	t.Run("an_edit_is_not_a_new_post", func(t *testing.T) {
		// The posting cadence learns from the stored date as well, so an edit
		// that moves <updated> does not look like a fresh publication.
		f := newCoreFixture(t, template)
		item := coreItem("edited")
		item.PublicationFromUpdate = true
		item.UpdatedAt = &written
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
		edited := written.Add(48 * time.Hour)
		item.UpdatedAt = &edited
		item.ContentHash = coreHash("edited body")
		item.ContentHTML = "<p>edited</p>"
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
			t.Fatal(err)
		}
		var sample *time.Time
		var interval float64
		if err := f.db.Pool().QueryRow(ctx, "SELECT posting_sample_at,coalesce(extract(epoch FROM posting_interval),0)::double precision FROM feeds WHERE id=$1", f.feed).Scan(&sample, &interval); err != nil {
			t.Fatal(err)
		}
		if sample == nil || !sample.Equal(written) || interval != 0 {
			t.Fatalf("after an edit the cadence sampled %v with a %vs interval, want %v and no interval", sample, interval, written)
		}
	})

	t.Run("old_backlog_is_not_todays_volume", func(t *testing.T) {
		f := newCoreFixture(t, template)
		var items []IngestItem
		for i, name := range []string{"first", "second", "third"} {
			at := written.Add(time.Duration(i) * 7 * 24 * time.Hour)
			item := coreItem(name)
			item.PublicationFromUpdate = true
			item.UpdatedAt = &at
			items = append(items, item)
		}
		if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: items}); err != nil {
			t.Fatal(err)
		}
		var rate float64
		var interval *time.Duration
		var seconds *float64
		if err := f.db.Pool().QueryRow(ctx, "SELECT posts_per_day,extract(epoch FROM posting_interval)::double precision FROM feeds WHERE id=$1", f.feed).Scan(&rate, &seconds); err != nil {
			t.Fatal(err)
		}
		if seconds != nil {
			d := time.Duration(*seconds * float64(time.Second))
			interval = &d
		}
		if rate != 0 {
			t.Fatalf("posts_per_day = %v for a backlog from September, want 0", rate)
		}
		if interval == nil || *interval != 7*24*time.Hour {
			t.Fatalf("posting_interval = %v, want the weekly gap between updates", interval)
		}
	})
}

func storedPublication(t *testing.T, f *coreFixture, item IngestItem) *time.Time {
	t.Helper()
	var at *time.Time
	if err := f.db.Pool().QueryRow(context.Background(), "SELECT published_at FROM entries WHERE feed_id=$1 AND identity_hash=$2", f.feed, mustCoreHash(t, item.IdentityHash)).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// A feed that stops sending <pubDate>/<published> on a later edit must not
// null the stored publication date: the article keeps its publication time
// instead of falling back to first_seen_at (which is when Earnest first saw
// it, not when it was published).
func TestIngestKeepsStoredPublicationDateWhenFeedDropsIt(t *testing.T) {
	template := storetest.NewTemplate(t)
	ctx := context.Background()
	published := time.Date(2026, 9, 27, 12, 0, 0, 0, time.UTC)

	f := newCoreFixture(t, template)
	item := coreItem("dated-then-undated")
	item.PublishedAt = &published
	if _, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{item}}); err != nil {
		t.Fatal(err)
	}
	if got := storedPublication(t, f, item); got == nil || !got.Equal(published) {
		t.Fatalf("first ingest published_at = %v, want %v", got, published)
	}

	// The publisher edits the article and the feed now omits the date.
	edited := coreItem("dated-then-undated")
	edited.PublishedAt = nil
	edited.ContentHash = coreHash("edited body")
	edited.ContentHTML = "<p>edited</p>"
	edited.ContentText = "edited"
	summary, err := f.s.RecordFetch(ctx, FetchOutcome{FeedID: f.feed, Status: FetchOK, Items: []IngestItem{edited}})
	if err != nil || summary.Updated != 1 {
		t.Fatalf("edit: summary=%+v err=%v, want 1 update", summary, err)
	}
	if got := storedPublication(t, f, item); got == nil || !got.Equal(published) {
		t.Fatalf("after the feed dropped the date, published_at = %v, want the stored %v", got, published)
	}
}
