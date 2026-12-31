package feed

import (
	"reflect"
	"strings"
	"testing"
)

func discoveredURLs(feeds []DiscoveredFeed) []string {
	urls := make([]string, 0, len(feeds))
	for _, f := range feeds {
		urls = append(urls, f.URL)
	}
	return urls
}

func TestDiscoverExplicitLinks(t *testing.T) {
	t.Parallel()

	page := `<!doctype html><html><head>
	<base href="https://example.com/blog/">
	<link rel="alternate" type="application/rss+xml" title="Posts RSS" href="/feed.xml">
	<link rel="alternate" type="application/atom+xml" href="atom.xml">
	<link rel="stylesheet" type="text/css" href="style.css">
	<link rel="ALTERNATE home" type="application/feed+json" href="feed.json">
	<link rel="alternate" type="application/rss+xml" href="javascript:alert(1)">
	</head><body></body></html>`

	got, err := Discover([]byte(page), "https://example.com/blog/index.html")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	want := []string{
		"https://example.com/feed.xml",
		"https://example.com/blog/atom.xml",
		"https://example.com/blog/feed.json",
		"https://example.com/feed",
		"https://example.com/rss",
		"https://example.com/atom.xml",
		"https://example.com/index.xml",
		"https://example.com/feed.json",
		"https://example.com/blog/feed",
		"https://example.com/blog/index.xml",
	}
	if !reflect.DeepEqual(discoveredURLs(got), want) {
		t.Fatalf("candidates = %v, want %v", discoveredURLs(got), want)
	}
	if got[0].Title != "Posts RSS" || got[0].Type != "application/rss+xml" {
		t.Fatalf("first candidate metadata = %+v", got[0])
	}
}

func TestDiscoverFallbackPathsOnly(t *testing.T) {
	t.Parallel()

	got, err := Discover([]byte("<html><body>No feeds here.</body></html>"), "https://example.com/")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	want := []string{
		"https://example.com/feed",
		"https://example.com/rss",
		"https://example.com/atom.xml",
		"https://example.com/index.xml",
		"https://example.com/feed.json",
	}
	if !reflect.DeepEqual(discoveredURLs(got), want) {
		t.Fatalf("candidates = %v, want %v", discoveredURLs(got), want)
	}
}

func TestDiscoverDeduplicatesFallbacks(t *testing.T) {
	t.Parallel()

	page := `<html><head><link rel="alternate" type="application/rss+xml" href="/feed"></head></html>`
	got, err := Discover([]byte(page), "https://example.com/")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	want := []string{
		"https://example.com/feed",
		"https://example.com/rss",
		"https://example.com/atom.xml",
		"https://example.com/index.xml",
		"https://example.com/feed.json",
	}
	if !reflect.DeepEqual(discoveredURLs(got), want) {
		t.Fatalf("candidates = %v, want %v", discoveredURLs(got), want)
	}
}

// Unicode lowercasing can name another server, such as wiki.test for
// wİki.test, and always names another origin for credential scoping.
func TestDiscoverKeepsTheHostAsWritten(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ page, linked, fallback string }{
		{"https://w%C4%B0ki.test/", "https://w%C4%B0ki.test/linked", "https://w%C4%B0ki.test/feed"},
		{"https://M%C3%9CNCHEN.test:443/", "https://m%C3%9Cnchen.test/linked", "https://m%C3%9Cnchen.test/feed"},
	} {
		page := `<html><head><link rel="alternate" type="application/rss+xml" href="/linked"></head></html>`
		got, err := Discover([]byte(page), tc.page)
		if err != nil {
			t.Fatalf("Discover(%q): %v", tc.page, err)
		}
		if urls := discoveredURLs(got); len(urls) < 2 || urls[0] != tc.linked || urls[1] != tc.fallback {
			t.Errorf("Discover(%q) = %v, want %q and %q first", tc.page, urls, tc.linked, tc.fallback)
		}
	}
}

func TestDiscoverYouTube(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pageURL string
		want    string
	}{
		{"https://www.youtube.com/channel/UCabc123DEF", "https://www.youtube.com/feeds/videos.xml?channel_id=UCabc123DEF"},
		{"https://youtube.com/channel/UCabc123DEF/about", "https://www.youtube.com/feeds/videos.xml?channel_id=UCabc123DEF"},
		{"https://m.youtube.com/user/legacyname", "https://www.youtube.com/feeds/videos.xml?user=legacyname"},
		{"https://www.youtube.com/c/customname", ""},
		{"https://www.youtube.com/@handle", ""},
		{"https://youtu.be/dQw4w9WgXcQ", ""},
	}
	for _, tt := range tests {
		got, err := Discover([]byte("<html></html>"), tt.pageURL)
		if err != nil {
			t.Fatalf("Discover(%q): %v", tt.pageURL, err)
		}
		if tt.want == "" {
			for _, f := range got {
				if strings.Contains(f.URL, "youtube.com/feeds/") {
					t.Errorf("Discover(%q) mapped to %q, want none", tt.pageURL, f.URL)
				}
			}
			continue
		}
		found := false
		for _, f := range got {
			if f.URL == tt.want {
				found = true
			}
		}
		if !found {
			t.Errorf("Discover(%q) candidates = %v, want %q", tt.pageURL, discoveredURLs(got), tt.want)
		}
	}
}

func TestDiscoverReddit(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pageURL string
		want    string
	}{
		{"https://www.reddit.com/r/golang/", "https://www.reddit.com/r/golang/.rss"},
		{"https://old.reddit.com/r/golang/top/", "https://www.reddit.com/r/golang/.rss"},
		{"https://www.reddit.com/user/someone", "https://www.reddit.com/user/someone/.rss"},
		{"https://www.reddit.com/r/golang/.rss", ""},
	}
	for _, tt := range tests {
		got, err := Discover([]byte("<html></html>"), tt.pageURL)
		if err != nil {
			t.Fatalf("Discover(%q): %v", tt.pageURL, err)
		}
		if tt.want == "" {
			for _, f := range got {
				if strings.Contains(f.URL, "/.rss") {
					t.Errorf("Discover(%q) mapped to %q, want none", tt.pageURL, f.URL)
				}
			}
			continue
		}
		found := false
		for _, f := range got {
			if f.URL == tt.want {
				found = true
			}
		}
		if !found {
			t.Errorf("Discover(%q) candidates = %v, want %q", tt.pageURL, discoveredURLs(got), tt.want)
		}
	}
}

func TestDiscoverRejectsBadPageURL(t *testing.T) {
	t.Parallel()

	if _, err := Discover([]byte("<html></html>"), "not a url"); err == nil {
		t.Fatal("expected an error for a relative page URL")
	}
}

func TestDiscoverSkipsAlternateWithoutType(t *testing.T) {
	t.Parallel()

	page := `<html><head><link rel="alternate" href="/untyped"></head></html>`
	got, err := Discover([]byte(page), "https://example.com/")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	for _, f := range got {
		if f.URL == "https://example.com/untyped" {
			t.Fatalf("alternate without a type was accepted: %+v", got)
		}
	}
	if len(got) != len(fallbackFeedPaths) {
		t.Fatalf("candidates = %v, want just the fallback paths", discoveredURLs(got))
	}
}

// A page below the site root gets at most two more candidates, under its own
// directory, appended after the root fallbacks so a subscriber only pays for
// them when every declared link and root path failed. A root page gets none.
func TestDiscoverBelowPagePath(t *testing.T) {
	t.Parallel()

	got, err := Discover([]byte("<html><body>x</body></html>"), "https://example.com/blog/post-1.html")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	urls := discoveredURLs(got)
	wantTail := []string{"https://example.com/blog/feed", "https://example.com/blog/index.xml"}
	if got[len(got)-2:][0].URL != wantTail[0] || got[len(got)-1:][0].URL != wantTail[1] {
		t.Fatalf("last candidates = %v, want %v", urls[len(urls)-2:], wantTail)
	}
	// The root fallbacks still come before the below-path candidates.
	rootIdx := len(urls) - 2 - len(fallbackFeedPaths)
	if rootIdx < 0 || urls[rootIdx] != "https://example.com/feed" {
		t.Fatalf("root fallbacks not before below-path: %v", urls)
	}

	got, err = Discover([]byte("<html></html>"), "https://example.com/")
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(got) != len(fallbackFeedPaths) {
		t.Fatalf("root page candidates = %v, want only the root fallbacks", discoveredURLs(got))
	}
}
