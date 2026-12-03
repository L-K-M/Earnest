package service

import (
	"context"
	"testing"

	"github.com/L-K-M/Earnest/internal/store/storetest"
)

// A feed.failing webhook hears when a subscribed feed turns failing: once per
// failing streak, not on every retry, and again after the feed recovered.
// RecordFetch used to record failures without emitting anything, so the
// event could be subscribed to but never fired.
func TestRecordFetchAnnouncesAFeedTurningFailing(t *testing.T) {
	f := newWebhookFixture(t, storetest.NewTemplate(t), nil)
	ctx := context.Background()
	if _, err := f.s.CreateWebhook(ctx, f.a, WebhookInput{URL: "https://hooks.example.test/", Events: []string{"feed.failing"}}, "failing-hook"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.CreateWebhook(ctx, f.a, WebhookInput{URL: "https://quiet.example.test/", Events: []string{"edition.ready"}}, "quiet-hook"); err != nil {
		t.Fatal(err)
	}
	record := func(outcome FetchOutcome) {
		t.Helper()
		if _, err := f.s.RecordFetch(ctx, outcome); err != nil {
			t.Fatal(err)
		}
	}
	failure := FetchOutcome{FeedID: f.feed, Status: FetchFailed, ErrorClass: "timeout"}

	record(failure)
	if n := jobCount(t, f); n != 1 {
		t.Fatalf("the first failure queued %d feed.failing deliveries, want 1", n)
	}
	record(failure)
	if n := jobCount(t, f); n != 1 {
		t.Fatalf("a retry within the first failing streak queued another delivery: %d total, want 1", n)
	}
	record(FetchOutcome{FeedID: f.feed, Status: FetchNotModified})
	record(failure)
	if n := jobCount(t, f); n != 2 {
		t.Fatalf("failing again after a recovery queued %d feed.failing deliveries, want 2 total", n)
	}
	record(failure)
	if n := jobCount(t, f); n != 2 {
		t.Fatalf("a retry within the second failing streak queued another delivery: %d total, want 2", n)
	}
}
