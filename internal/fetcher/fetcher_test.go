package fetcher

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/feed"
	"github.com/L-K-M/Earnest/internal/outbound"
	"github.com/L-K-M/Earnest/internal/service"
)

type fakeService struct {
	outcomes []service.FetchOutcome
	// rejects are returned by successive RecordFetch calls, then nil.
	rejects []error
}

func (s *fakeService) ClaimDueFeeds(context.Context, time.Time, int, time.Duration) ([]service.FeedToFetch, error) {
	return nil, nil
}
func (s *fakeService) KnownIdentities(context.Context, int64, []string) (map[string]bool, error) {
	return map[string]bool{}, nil
}
func (s *fakeService) RecordFetch(_ context.Context, o service.FetchOutcome) (service.IngestSummary, error) {
	s.outcomes = append(s.outcomes, o)
	if len(s.rejects) > 0 {
		err := s.rejects[0]
		s.rejects = s.rejects[1:]
		return service.IngestSummary{}, err
	}
	return service.IngestSummary{}, nil
}
func testFetcher(t *testing.T, server *httptest.Server) (*Fetcher, *fakeService) {
	t.Helper()
	u, _ := url.Parse(server.URL)
	_, p, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(p)
	c, err := outbound.New(outbound.Config{AllowHosts: []string{u.Host}, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeService{}
	f, err := New(s, c, Config{ExtraPorts: []uint16{uint16(port)}})
	if err != nil {
		t.Fatal(err)
	}
	return f, s
}
func TestFetchConditionalAndChanges(t *testing.T) {
	content := "first"
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 2 {
			if r.Header.Get("If-None-Match") != "etag" {
				t.Error("missing condition")
			}
			w.WriteHeader(304)
			return
		}
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>Feed</title><item><guid>abc</guid><link>https://example.org/article</link><description>%s</description></item></channel></rss>`, content)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	ctx := context.Background()
	claim := service.FeedToFetch{FeedID: 1, URL: server.URL}
	if err := f.Fetch(ctx, claim); err != nil {
		t.Fatal(err)
	}
	claim.ETag = "etag"
	if err := f.Fetch(ctx, claim); err != nil {
		t.Fatal(err)
	}
	content = "changed"
	if err := f.Fetch(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[1].Status != service.FetchNotModified {
		t.Fatalf("status %s", s.outcomes[1].Status)
	}
	a, b := s.outcomes[0].Items[0], s.outcomes[2].Items[0]
	if a.IdentityHash != b.IdentityHash || a.ContentHash == b.ContentHash {
		t.Fatal("identity or content hash wrong")
	}
}
func TestFetchUTF8AfterASCIIPrefix(t *testing.T) {
	const title = "Let’s Talk About Why all This OT Stuff is Connected"
	const body = "It’s connected."
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Lobsters declares UTF-8 in XML, but not in its Content-Type.
		w.Header().Set("Content-Type", "application/rss+xml")
		fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Lobsters: Newest Comments</title>%s<item><guid>https://lobste.rs/c/example</guid><title>%s</title><description>%s</description></item></channel></rss>`, strings.Repeat(" ", 2048), title, body)
	}))
	defer server.Close()

	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if len(s.outcomes) != 1 {
		t.Fatalf("outcomes = %d, want 1", len(s.outcomes))
	}
	out := s.outcomes[0]
	if out.Status != service.FetchOK || len(out.Items) != 1 {
		t.Fatalf("outcome = %+v", out)
	}
	if item := out.Items[0]; item.Title != title || item.ContentText != body {
		t.Fatalf("title = %q, body = %q; want %q, %q", item.Title, item.ContentText, title, body)
	}
}

func TestFetchFailures(t *testing.T) {
	tests := []struct {
		name               string
		status             int
		body, retry, class string
	}{
		{"rate", 429, "", "120", "rate_limit"}, {"malformed", 200, "<rss><channel>", "", "parse"}, {"gone", 410, "", "", "gone"},
		{"challenge", 403, "", "", "challenge"}, {"server", 500, "", "", "http"}, {"client", 418, "", "", "http"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tt.retry != "" {
					w.Header().Set("Retry-After", tt.retry)
				}
				w.WriteHeader(tt.status)
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()
			f, s := testFetcher(t, server)
			if err := f.Fetch(context.Background(), service.FeedToFetch{URL: server.URL}); err != nil {
				t.Fatal(err)
			}
			o := s.outcomes[0]
			if o.Status != service.FetchFailed || o.ErrorClass != tt.class {
				t.Fatalf("outcome %+v", o)
			}
			if tt.retry != "" && o.RetryAfter != 120*time.Second {
				t.Fatalf("retry %v", o.RetryAfter)
			}
		})
	}
}
func TestProbeDiscovery(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><link rel="alternate" type="application/rss+xml" href="/rss.xml"></head></html>`)
			return
		}
		if r.URL.Path == "/rss.xml" {
			fmt.Fprint(w, `<rss version="2.0"><channel><title>News</title></channel></rss>`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	f, _ := testFetcher(t, server)
	found, meta, _, err := f.Probe(context.Background(), server.URL, nil)
	if err != nil || !strings.HasSuffix(found, "/rss.xml") || meta.Title != "News" {
		t.Fatalf("%s %+v %v", found, meta, err)
	}
}

// An XHTML page served as text/xml is still a page: its declared feed must be
// discovered even though the Content-Type says xml and the body starts with
// an XML declaration, not <!doctype html.
func TestProbeDiscoveryXHTMLServedAsXML(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			w.Header().Set("Content-Type", "text/xml")
			fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.0 Strict//EN" "http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd">
<html xmlns="http://www.w3.org/1999/xhtml"><head>
<link rel="alternate" type="application/atom+xml" href="/atom.xml" title="Atom"/>
</head><body></body></html>`)
			return
		}
		if r.URL.Path == "/atom.xml" {
			w.Header().Set("Content-Type", "application/atom+xml")
			fmt.Fprint(w, `<feed xmlns="http://www.w3.org/2005/Atom"><title>Journal</title><id>urn:test</id></feed>`)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	f, _ := testFetcher(t, server)
	found, meta, _, err := f.Probe(context.Background(), server.URL, nil)
	if err != nil || !strings.HasSuffix(found, "/atom.xml") || meta.Title != "Journal" {
		t.Fatalf("XHTML-as-xml: found=%s meta=%+v err=%v", found, meta, err)
	}
}

func TestRedirectAndRetryDate(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/feed", http.StatusMovedPermanently)
		case "/private":
			http.Redirect(w, r, "http://10.0.0.1/", http.StatusMovedPermanently)
		case "/rate":
			w.Header().Set("Retry-After", time.Now().Add(2*time.Hour).UTC().Format(http.TimeFormat))
			w.WriteHeader(503)
		default:
			fmt.Fprint(w, `<rss version="2.0"><channel><title>News</title></channel></rss>`)
		}
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	for _, path := range []string{"/redirect", "/private", "/rate"} {
		if err := f.Fetch(context.Background(), service.FeedToFetch{URL: server.URL + path}); err != nil {
			t.Fatal(err)
		}
	}
	if s.outcomes[0].PermanentRedirectURL != server.URL+"/feed" {
		t.Fatalf("redirect %+v", s.outcomes[0])
	}
	if s.outcomes[1].ErrorClass != "policy" {
		t.Fatalf("private %+v", s.outcomes[1])
	}
	if s.outcomes[2].RetryAfter < 119*time.Minute {
		t.Fatalf("retry %+v", s.outcomes[2])
	}
}

// The stored error_message is the sentence the owner reads on the feed health
// page and in the API (and on the native clients), so it must be actionable
// prose, not a Go error string, and must never echo the class prefix or a
// credential.
func TestFetchErrorSentence(t *testing.T) {
	t.Parallel()

	cases := []struct {
		class  string
		status int
		want   []string
	}{
		{"dns", 0, []string{"DNS"}},
		{"network", 0, []string{"cannot be reached"}},
		{"tls", 0, []string{"certificate"}},
		{"timeout", 0, []string{"too long"}},
		{"policy", 0, []string{"safety"}},
		{"size", 0, []string{"too large"}},
		{"gone", 410, []string{"HTTP 410", "moved"}},
		{"gone", 404, []string{"HTTP 404", "moved"}},
		{"rate_limit", 429, []string{"limiting"}},
		{"challenge", 403, []string{"blocked"}},
		{"http", 503, []string{"server failed", "HTTP 503"}},
		{"http", 401, []string{"sign-in", "sign in", "credentials", "HTTP 401"}},
		{"http", 0, []string{"redirects in a loop"}},
		{"parse", 200, []string{"readable feed"}},
		{"weird", 0, []string{"could not be fetched"}},
	}
	for _, c := range cases {
		msg := fetchErrorSentence(c.class, c.status)
		if msg == "" {
			t.Errorf("fetchErrorSentence(%q,%d) empty", c.class, c.status)
		}
		if strings.Contains(msg, c.class+":") || strings.Contains(msg, "http_") && c.class != "http" {
			t.Errorf("fetchErrorSentence(%q,%d) leaks class prefix: %q", c.class, c.status, msg)
		}
		for _, want := range c.want {
			if !strings.Contains(msg, want) {
				t.Errorf("fetchErrorSentence(%q,%d) = %q, want %q", c.class, c.status, msg, want)
			}
		}
	}
}

func TestFetchStoresReadableErrorMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/gone":
			w.WriteHeader(http.StatusGone)
			return
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
			return
		case "/limited":
			w.Header().Set("Retry-After", "120")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		case "/unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	cases := []struct {
		path  string
		class string
		want  []string
	}{
		{"/gone", "gone", []string{"HTTP 410", "moved"}},
		{"/missing", "gone", []string{"HTTP 404", "moved"}},
		{"/limited", "rate_limit", []string{"limiting"}},
		{"/unauthorized", "http", []string{"sign-in", "sign in", "credentials", "HTTP 401"}},
	}
	for i, tc := range cases {
		if err := f.Fetch(t.Context(), service.FeedToFetch{URL: server.URL + tc.path}); err != nil {
			t.Fatal(err)
		}
		got := s.outcomes[i]
		if got.ErrorClass != tc.class {
			t.Fatalf("%s outcome = %+v", tc.path, got)
		}
		for _, want := range tc.want {
			if !strings.Contains(got.ErrorMessage, want) {
				t.Fatalf("%s message = %q, want %q", tc.path, got.ErrorMessage, want)
			}
		}
		if strings.Contains(got.ErrorMessage, "http_") {
			t.Fatalf("%s message leaks class prefix: %q", tc.path, got.ErrorMessage)
		}
	}
}

func TestFetchFailureLogsCause(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(previous)
	if err := f.Fetch(t.Context(), service.FeedToFetch{FeedID: 42, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if got := s.outcomes[0]; got.ErrorClass != "http" {
		t.Fatalf("outcome = %+v", got)
	}
	text := logs.String()
	if got := strings.Count(text, `msg="feed fetch failed"`); got != 1 {
		t.Fatalf("failure log count = %d, want 1: %s", got, text)
	}
	for _, want := range []string{"feed_id=42", "class=http", "status=500", "error=", "http_5xx", "HTTP 500"} {
		if !strings.Contains(text, want) {
			t.Fatalf("log = %q, want %q", text, want)
		}
	}
}

func TestFetchFailureLogRedactsPrivateTargetAndSecrets(t *testing.T) {
	creds := &service.FeedCredentials{Username: "secret-user", Password: "secret-pass", Headers: map[string]string{"Authorization": "Bearer hidden-token"}}
	cases := []struct {
		name        string
		private     bool
		credentials *service.FeedCredentials
	}{
		{"private feed", true, nil},
		{"feed with credentials", false, creds},
		{"private feed with credentials", true, creds},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			u, err := url.Parse(server.URL)
			if err != nil {
				t.Fatal(err)
			}
			f, s := testFetcher(t, server)
			server.Close()
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(previous) })
			target := server.URL + "/private/feed?token=hidden-value"
			if err := f.Fetch(t.Context(), service.FeedToFetch{FeedID: 7, URL: target, Private: tc.private, Credentials: tc.credentials}); err != nil {
				t.Fatal(err)
			}
			if len(s.outcomes) != 1 || s.outcomes[0].Status != service.FetchFailed || s.outcomes[0].ErrorClass != "network" {
				t.Fatalf("outcome = %+v", s.outcomes)
			}
			text := logs.String()
			if got := strings.Count(text, `msg="feed fetch failed"`); got != 1 {
				t.Fatalf("failure log count = %d, want 1: %s", got, text)
			}
			for _, want := range []string{"feed_id=7", "class=network", "status=0", "error=", "connection refused"} {
				if !strings.Contains(text, want) {
					t.Fatalf("log = %q, want %q", text, want)
				}
			}
			for _, leak := range []string{u.Host, u.Hostname(), server.URL, "/private/feed", "hidden-value", "secret-user", "secret-pass", "hidden-token"} {
				if strings.Contains(text, leak) {
					t.Fatalf("log leaks %q: %s", leak, text)
				}
			}
		})
	}
}

func TestRedactFetchCause(t *testing.T) {
	item := service.FeedToFetch{
		Private:     true,
		Credentials: &service.FeedCredentials{Username: "secret-user", Password: "secret-pass", Headers: map[string]string{"Authorization": "Bearer hidden-token"}},
	}
	target := "https://feeds.example/private?token=hidden-value"
	cause := redactFetchCause(`connect: Get "`+target+`": dial tcp 203.0.113.9:443: connect: connection refused for secret-user/secret-pass hidden-token`, item, []string{target})
	for _, leak := range []string{"feeds.example", "203.0.113.9", "hidden-value", "secret-user", "secret-pass", "hidden-token"} {
		if strings.Contains(cause, leak) {
			t.Fatalf("redacted cause leaks %q: %s", leak, cause)
		}
	}
	if !strings.Contains(cause, "connection refused") {
		t.Fatalf("redacted cause = %q, want the technical cause preserved", cause)
	}
}

func TestBodyLimit(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(50<<20))
		data := make([]byte, 32<<10)
		for i := 0; i < 1600; i++ {
			if _, err := w.Write(data); err != nil {
				return
			}
		}
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].ErrorClass != "size" {
		t.Fatalf("%+v", s.outcomes[0])
	}
}

func TestPersistedErrorClasses(t *testing.T) {
	// Every outbound class has an explicit service-vocabulary mapping; feed
	// health rejects anything else.
	for _, tc := range []struct {
		class outbound.Class
		want  string
	}{
		{outbound.DNS, "dns"},
		{outbound.Connect, "network"},
		{outbound.TLS, "tls"},
		{outbound.Timeout, "timeout"},
		{outbound.DeniedAddress, "policy"},
		{outbound.TooLarge, "size"},
		{outbound.HTTPGone, "gone"},
		{outbound.HTTP429, "rate_limit"},
		{outbound.HTTP403, "challenge"},
		{outbound.HTTP5xx, "http"},
		{outbound.RedirectLoop, "http"},
		{outbound.Decode, "parse"},
		{classHTTP4xx, "http"},
		{classParse, "parse"},
		{"something_new", "parse"},
	} {
		if got := persistedErrorClass(tc.class); got != tc.want {
			t.Errorf("persistedErrorClass(%q) = %q, want %q", tc.class, got, tc.want)
		}
	}
}

func TestConnectRefusedMapsToNetwork(t *testing.T) {
	c, err := outbound.New(outbound.Config{AllowHosts: []string{"127.0.0.1:1"}, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeService{}
	f, err := New(s, c, Config{ExtraPorts: []uint16{1}})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Fetch(context.Background(), service.FeedToFetch{URL: "http://127.0.0.1:1/"}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].ErrorClass != "network" {
		t.Fatalf("%+v", s.outcomes[0])
	}
}

func TestCompressedBombAndSlowServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		gz := gzip.NewWriter(w)
		_, _ = gz.Write([]byte(strings.Repeat("a", 1<<20)))
		_ = gz.Close()
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].ErrorClass != "size" {
		t.Fatalf("gzip: %+v", s.outcomes[0])
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := f.Fetch(ctx, service.FeedToFetch{URL: server.URL + "/slow"}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[1].ErrorClass != "timeout" {
		t.Fatalf("slow: %+v", s.outcomes[1])
	}
}
func TestHostSpacing(t *testing.T) {
	var hits []time.Time
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits = append(hits, time.Now())
		fmt.Fprint(w, `<rss version="2.0"><channel><title>News</title></channel></rss>`)
	}))
	defer server.Close()
	f, _ := testFetcher(t, server)
	u, _ := url.Parse(server.URL)
	_, p, _ := net.SplitHostPort(u.Host)
	port, _ := strconv.Atoi(p)
	c, err := outbound.New(outbound.Config{AllowHosts: []string{u.Host}, Spacing: 50 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	f.client = c
	f.config.ExtraPorts = []uint16{uint16(port)}
	for _, path := range []string{"/one", "/two"} {
		if err := f.Fetch(context.Background(), service.FeedToFetch{URL: server.URL + path}); err != nil {
			t.Fatal(err)
		}
	}
	if len(hits) != 2 || hits[1].Sub(hits[0]) < 40*time.Millisecond {
		t.Fatalf("spacing: %v", hits)
	}
}

// The two article fetches must overlap: each handler only releases once both
// requests have arrived, so a serial fetcher times out and the items fall back
// to feed content. The articles use different hostnames because the outbound
// client spaces requests per hostname.
func TestFullTextExtractionOverlaps(t *testing.T) {
	var mu sync.Mutex
	arrived := 0
	release := make(chan struct{})
	articleHandler := func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		arrived++
		if arrived == 2 {
			close(release)
		}
		mu.Unlock()
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			http.Error(w, "timeout", http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, `<html><body><article><p>%s</p></article></body></html>`, strings.Repeat("word ", 200))
	}
	articleA := httptest.NewServer(http.HandlerFunc(articleHandler))
	defer articleA.Close()
	articleB := httptest.NewServer(http.HandlerFunc(articleHandler))
	defer articleB.Close()
	articleAURL := strings.Replace(articleA.URL, "127.0.0.1", "localhost", 1)
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>`+
			`<item><title>a</title><link>%s</link><description>short</description></item>`+
			`<item><title>b</title><link>%s</link><description>short</description></item>`+
			`</channel></rss>`, articleAURL, articleB.URL)
	}))
	defer feed.Close()

	hosts := make([]string, 0, 3)
	ports := make([]uint16, 0, 3)
	for _, raw := range []string{feed.URL, articleAURL, articleB.URL} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, u.Host)
		_, p, _ := net.SplitHostPort(u.Host)
		n, _ := strconv.Atoi(p)
		ports = append(ports, uint16(n))
	}
	c, err := outbound.New(outbound.Config{AllowHosts: hosts, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeService{}
	f, err := New(s, c, Config{ExtraPorts: ports})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: feed.URL, Extract: service.ExtractAlways}); err != nil {
		t.Fatal(err)
	}
	if len(s.outcomes) != 1 {
		t.Fatalf("outcomes: %d", len(s.outcomes))
	}
	items := s.outcomes[0].Items
	if len(items) != 2 {
		t.Fatalf("items: %d", len(items))
	}
	for i, item := range items {
		if item.ContentSource != service.ContentFromExtracted {
			t.Fatalf("item %d source = %s, want extracted (title %q)", i, item.ContentSource, item.Title)
		}
	}
}

func TestFetchIsolatesUnsalvageableItems(t *testing.T) {
	deep := strings.Repeat("<div>", 2000) + "deep" + strings.Repeat("</div>", 2000)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>Feed</title>
<item><guid>good</guid><link>https://example.org/ok</link><description>fine</description></item>
<item><guid>deep</guid><link>https://example.org/deep</link><description><![CDATA[%s]]></description></item>
</channel></rss>`, deep)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].Status != service.FetchOK {
		t.Fatalf("one unsalvageable item must not fail the fetch, got %s", s.outcomes[0].Status)
	}
	if len(s.outcomes[0].Items) != 2 {
		t.Fatalf("both items must reach ingest, got %d", len(s.outcomes[0].Items))
	}
	for _, item := range s.outcomes[0].Items {
		switch item.GUID {
		case "good":
			if item.ContentHTML != "fine" {
				t.Fatalf("good item lost its content: %q", item.ContentHTML)
			}
		case "deep":
			if item.ContentHTML != "" || item.ContentText != "" {
				t.Fatalf("unsalvageable item must store no content, got %q", item.ContentHTML)
			}
		default:
			t.Fatalf("unexpected guid %q", item.GUID)
		}
	}
}

func TestFetchDropsActiveSchemeLinks(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<rss version="2.0"><channel><title>Feed</title><link>../blog</link>
<item><guid>js</guid><link>javascript:alert(1)</link><description>body</description></item>
<item><guid>data</guid><link>data:text/html,hi</link><description>body</description></item>
<item><guid>relative</guid><link>relative/post</link><description>body</description></item>
<item><guid>ok</guid><link>https://example.org/ok</link><description>body</description></item>
</channel></rss>`)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].Status != service.FetchOK {
		t.Fatalf("status %s", s.outcomes[0].Status)
	}
	for _, item := range s.outcomes[0].Items {
		switch item.GUID {
		case "js", "data":
			if item.URL != "" {
				t.Fatalf("active-scheme link must not be stored, got %q", item.URL)
			}
			if item.ContentHTML != "body" {
				t.Fatalf("item should keep its content: %q", item.ContentHTML)
			}
		case "relative":
			if item.URL != server.URL+"/relative/post" {
				t.Fatalf("relative links must resolve against the fetch URL, got %q", item.URL)
			}
		case "ok":
			if item.URL != "https://example.org/ok" {
				t.Fatalf("http(s) links must be kept, got %q", item.URL)
			}
		default:
			t.Fatalf("unexpected guid %q", item.GUID)
		}
	}
}

func TestFetchBoundsExtractionWork(t *testing.T) {
	var pageHits atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/page") {
			pageHits.Add(1)
			fmt.Fprint(w, "<html><body><article><h1>Story</h1><p>a readable article body with enough words</p></article></body></html>")
			return
		}
		var b strings.Builder
		b.WriteString(`<rss version="2.0"><channel><title>Feed</title>`)
		for i := 0; i < 20; i++ {
			fmt.Fprintf(&b, `<item><guid>g%d</guid><link>%s/page%d</link><description>body %d</description></item>`, i, server.URL, i, i)
		}
		b.WriteString(`</channel></rss>`)
		fmt.Fprint(w, b.String())
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	claim := service.FeedToFetch{FeedID: 1, URL: server.URL, Extract: service.ExtractAlways, LeaseUntil: time.Now().Add(10 * time.Minute)}
	if err := f.Fetch(context.Background(), claim); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].Status != service.FetchOK || len(s.outcomes[0].Items) != 20 {
		t.Fatalf("all items must be ingested, got %s with %d items", s.outcomes[0].Status, len(s.outcomes[0].Items))
	}
	if got := pageHits.Load(); got != maxExtractsPerFetch {
		t.Fatalf("one pass must extract at most %d pages, got %d", maxExtractsPerFetch, got)
	}
}

func TestFetchStopsExtractingNearTheLeaseDeadline(t *testing.T) {
	var pageHits atomic.Int32
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/page") {
			pageHits.Add(1)
			fmt.Fprint(w, "<html><body><article><h1>Story</h1><p>a readable article body with enough words</p></article></body></html>")
			return
		}
		fmt.Fprintf(w, `<rss version="2.0"><channel><title>Feed</title><item><guid>g</guid><link>%s/page0</link><description>body</description></item></channel></rss>`, server.URL)
	}))
	defer server.Close()
	f, _ := testFetcher(t, server)
	claim := service.FeedToFetch{FeedID: 1, URL: server.URL, Extract: service.ExtractAlways, LeaseUntil: time.Now().Add(time.Second)}
	if err := f.Fetch(context.Background(), claim); err != nil {
		t.Fatal(err)
	}
	if got := pageHits.Load(); got != 0 {
		t.Fatalf("a lease about to expire must defer extraction, got %d page fetches", got)
	}
}

func TestItemsResolveRelativeLinksAgainstTheFetchURL(t *testing.T) {
	f, _ := testFetcher(t, httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	// The ingest boundary must never store a bare relative link (unusable in
	// a client) nor an active scheme; a relative reference resolves against
	// the fetch URL even though today's parsers pre-resolve most of them.
	items, err := f.items(context.Background(), service.FeedToFetch{FeedID: 1, URL: "https://feed.example/rss.xml"}, []feed.Item{
		{GUID: "relative", URL: "relative/post", ContentHTML: "body"},
		{GUID: "rooted", URL: "/posts/2", ContentHTML: "body"},
		{GUID: "active", URL: "javascript:alert(1)", ContentHTML: "body"},
		{GUID: "blank", URL: "   ", ContentHTML: "body"},
		{GUID: "fragment", URL: "#top", ContentHTML: "body"},
		{GUID: "query", URL: "?page=2", ContentHTML: "body"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"relative": "https://feed.example/relative/post",
		"rooted":   "https://feed.example/posts/2",
		"active":   "",
		"blank":    "",
		"fragment": "",
		"query":    "",
	}
	for _, item := range items {
		if item.URL != want[item.GUID] {
			t.Fatalf("%s link = %q, want %q", item.GUID, item.URL, want[item.GUID])
		}
	}
}

func TestItemsResolveRelativeLinksAgainstTheRedirectTarget(t *testing.T) {
	f, _ := testFetcher(t, httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})))
	// After a permanent redirect the bytes come from FetchURL, so a relative
	// link names a resource on the new origin, not the stale canonical one.
	items, err := f.items(context.Background(), service.FeedToFetch{FeedID: 1, URL: "https://old.example/rss.xml", FetchURL: "https://new.example/feed/rss.xml"}, []feed.Item{
		{GUID: "relative", URL: "post", ContentHTML: "body"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].URL != "https://new.example/feed/post" {
		t.Fatalf("items = %+v, want the link resolved against FetchURL", items)
	}
}

func TestSameOriginScoping(t *testing.T) {
	cases := []struct {
		a, b string
		same bool
	}{
		{"https://example.test/feed", "https://example.test/other", true},
		{"https://example.test/feed", "https://example.test:443/other", true},
		{"http://example.test/feed", "http://example.test:80/other", true},
		{"http://[::1]:8080/a", "http://[::1]:8080/b", true},
		{"https://example.test/feed", "https://other.test/feed", false},
		{"https://example.test/feed", "http://example.test/feed", false},
		{"https://example.test:8443/feed", "https://example.test/feed", false},
		{"/feed", "/other", false},
		{"https://example.test/feed", "not a url", false},
	}
	for _, c := range cases {
		if sameOrigin(c.a, c.b) != c.same || sameOrigin(c.b, c.a) != c.same {
			t.Fatalf("sameOrigin(%q,%q) != %v", c.a, c.b, c.same)
		}
	}
}

func testFetcherForServers(t *testing.T, servers ...*httptest.Server) (*Fetcher, *fakeService) {
	t.Helper()
	hosts := make([]string, 0, len(servers))
	ports := make([]uint16, 0, len(servers))
	for _, server := range servers {
		u, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, u.Host)
		_, p, _ := net.SplitHostPort(u.Host)
		n, _ := strconv.Atoi(p)
		ports = append(ports, uint16(n))
	}
	c, err := outbound.New(outbound.Config{AllowHosts: hosts, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeService{}
	f, err := New(s, c, Config{ExtraPorts: ports})
	if err != nil {
		t.Fatal(err)
	}
	return f, s
}

// Cancelling the context must not leave the producer blocked on a job channel
// whose workers have all exited.
func TestFullTextExtractionCancellationDoesNotHang(t *testing.T) {
	var once sync.Once
	arrived := make(chan struct{})
	release := make(chan struct{})
	article := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		once.Do(func() { close(arrived) })
		<-release
	}))
	defer article.Close()
	defer close(release)
	feedServed := make(chan struct{})
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(feedServed)
		_, _ = fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>%s</channel></rss>`,
			strings.Repeat(`<item><title>a</title><link>`+article.URL+`</link><description>short</description></item>`, 5))
	}))
	defer feed.Close()
	f, _ := testFetcherForServers(t, feed, article)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- f.Fetch(ctx, service.FeedToFetch{FeedID: 1, URL: feed.URL, Extract: service.ExtractAlways})
	}()
	<-feedServed
	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		cancel()
		t.Fatal("extraction never started")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Fetch deadlocked after cancellation")
	}
}

// The worker pool must still respect the per-pass cap: 20 extractable items
// whose pages overlap in flight yield at most maxExtractsPerFetch fetches,
// and the items keep their feed order.
func TestParallelExtractionHonoursCap(t *testing.T) {
	var hits, inFlight, maxInFlight atomic.Int32
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	pageHandler := func(w http.ResponseWriter, _ *http.Request) {
		n := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			m := maxInFlight.Load()
			if n <= m || maxInFlight.CompareAndSwap(m, n) {
				break
			}
		}
		// The first two requests block until both have arrived, so overlap is
		// observed deterministically; release then stays closed.
		if hits.Add(1) == 2 {
			once.Do(func() { close(release) })
		}
		select {
		case <-release:
		case <-time.After(5 * time.Second):
			http.Error(w, "timeout", http.StatusInternalServerError)
			return
		}
		fmt.Fprint(w, "<html><body><article><h1>Story</h1><p>a readable article body with enough words</p></article></body></html>")
	}
	pageA := httptest.NewServer(http.HandlerFunc(pageHandler))
	defer pageA.Close()
	pageB := httptest.NewServer(http.HandlerFunc(pageHandler))
	defer pageB.Close()
	// The outbound client serialises requests per hostname, so overlapping
	// fetches need distinct hostnames, not just distinct ports.
	pages := []string{strings.Replace(pageA.URL, "127.0.0.1", "localhost", 1), pageB.URL}
	feed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		var b strings.Builder
		b.WriteString(`<?xml version="1.0"?><rss version="2.0"><channel><title>t</title>`)
		for i := 0; i < 20; i++ {
			fmt.Fprintf(&b, `<item><guid>g%d</guid><link>%s/page%d</link><description>short</description></item>`, i, pages[i%len(pages)], i)
		}
		b.WriteString(`</channel></rss>`)
		fmt.Fprint(w, b.String())
	}))
	defer feed.Close()
	hosts := make([]string, 0, 3)
	ports := make([]uint16, 0, 3)
	for _, raw := range []string{feed.URL, pages[0], pages[1]} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		hosts = append(hosts, u.Host)
		_, p, _ := net.SplitHostPort(u.Host)
		n, _ := strconv.Atoi(p)
		ports = append(ports, uint16(n))
	}
	c, err := outbound.New(outbound.Config{AllowHosts: hosts, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	s := &fakeService{}
	f, err := New(s, c, Config{ExtraPorts: ports})
	if err != nil {
		t.Fatal(err)
	}
	claim := service.FeedToFetch{FeedID: 1, URL: feed.URL, Extract: service.ExtractAlways, LeaseUntil: time.Now().Add(10 * time.Minute)}
	if err := f.Fetch(context.Background(), claim); err != nil {
		t.Fatal(err)
	}
	items := s.outcomes[0].Items
	if s.outcomes[0].Status != service.FetchOK || len(items) != 20 {
		t.Fatalf("all items must be ingested, got %s with %d items", s.outcomes[0].Status, len(items))
	}
	for i, item := range items {
		if item.GUID != fmt.Sprintf("g%d", i) {
			t.Fatalf("item order changed at %d: %q", i, item.GUID)
		}
	}
	if got := hits.Load(); got != maxExtractsPerFetch {
		t.Fatalf("one pass must extract at most %d pages, got %d", maxExtractsPerFetch, got)
	}
	if got := maxInFlight.Load(); got < 2 {
		t.Fatalf("extractions did not overlap: max in-flight %d", got)
	}
}

func TestFetchScopesCredentialsToCanonicalOrigin(t *testing.T) {
	body := `<rss version="2.0"><channel><title>Feed</title><item><guid>abc</guid><link>https://example.org/article</link><description>d</description></item></channel></rss>`
	var movedAuth, homeAuth string
	var movedHits, homeHits atomic.Int32
	moved := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		movedHits.Add(1)
		movedAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, body)
	}))
	defer moved.Close()
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		homeHits.Add(1)
		homeAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, body)
	}))
	defer home.Close()
	ports := make([]uint16, 0, 2)
	for _, server := range []*httptest.Server{home, moved} {
		u, _ := url.Parse(server.URL)
		_, p, _ := net.SplitHostPort(u.Host)
		port, _ := strconv.Atoi(p)
		ports = append(ports, uint16(port))
	}
	c, err := outbound.New(outbound.Config{AllowHosts: []string{mustHost(t, home), mustHost(t, moved)}, Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	f, err := New(&fakeService{}, c, Config{ExtraPorts: ports})
	if err != nil {
		t.Fatal(err)
	}
	creds := &service.FeedCredentials{Username: "u", Password: "p"}
	ctx := context.Background()
	// A recorded permanent redirect to another origin must not carry the
	// feed's credentials to the new host.
	if err := f.Fetch(ctx, service.FeedToFetch{FeedID: 1, URL: home.URL + "/feed", FetchURL: moved.URL + "/feed", Credentials: creds}); err != nil {
		t.Fatal(err)
	}
	// The fetch must target the recorded redirect, or the leak check below
	// would pass vacuously.
	if movedHits.Load() != 1 || homeHits.Load() != 0 {
		t.Fatalf("fetch hit moved=%d home=%d, want the redirect target only", movedHits.Load(), homeHits.Load())
	}
	if movedAuth != "" {
		t.Fatalf("credentials leaked to the redirect target: %q", movedAuth)
	}
	// The feed's own origin still receives them, including on another path.
	if err := f.Fetch(ctx, service.FeedToFetch{FeedID: 1, URL: home.URL + "/feed", FetchURL: home.URL + "/other", Credentials: creds}); err != nil {
		t.Fatal(err)
	}
	if homeHits.Load() != 1 || homeAuth == "" {
		t.Fatal("credentials missing on the feed's own origin")
	}
}

type loopbackResolver struct{}

func (loopbackResolver) LookupNetIP(context.Context, string, string) ([]netip.Addr, error) {
	return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
}

// Plain HTTP keeps these tests local: credentials wrongly scoped to a
// non-ASCII name make the egress gate refuse the request.
func TestCredentialsStayOffLookAlikeHosts(t *testing.T) {
	const body = `<rss version="2.0"><channel><title>T</title></channel></rss>`
	for _, tc := range []struct {
		name, home, lookAlike string
		run                   func(t *testing.T, f *Fetcher, home, lookAlike string) error
	}{
		{
			name: "recorded permanent redirect", home: "wiki.test", lookAlike: "wİki.test",
			run: func(t *testing.T, f *Fetcher, home, lookAlike string) error {
				return f.Fetch(t.Context(), service.FeedToFetch{
					FeedID: 1, URL: home + "/feed", FetchURL: lookAlike + "/feed",
					Credentials: &service.FeedCredentials{Username: "u", Password: "p"},
				})
			},
		},
		{
			name: "discovered feed link", home: "wish.test", lookAlike: "wiſh.test",
			run: func(t *testing.T, f *Fetcher, home, _ string) error {
				_, _, _, err := f.Probe(t.Context(), home+"/page", &service.FeedCredentials{Username: "u", Password: "p"})
				return err
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var feedHits atomic.Int32
			var leaked atomic.Bool
			var link string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.Host, tc.home+":") && r.URL.Path != "/page" {
					http.NotFound(w, r) // not the look-alike: discovery's fallback paths
					return
				}
				if r.URL.Path == "/page" {
					w.Header().Set("Content-Type", "text/html")
					fmt.Fprintf(w, `<html><head><link rel="alternate" type="application/rss+xml" href="%s"></head></html>`, link)
					return
				}
				feedHits.Add(1)
				if r.Header.Get("Authorization") != "" {
					leaked.Store(true)
				}
				fmt.Fprint(w, body)
			}))
			defer server.Close()
			_, port, err := net.SplitHostPort(mustHost(t, server))
			if err != nil {
				t.Fatal(err)
			}
			number, err := strconv.Atoi(port)
			if err != nil {
				t.Fatal(err)
			}
			c, err := outbound.New(outbound.Config{
				Resolver:      loopbackResolver{},
				AllowHosts:    []string{tc.home + ":" + port},
				AllowPrefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
				Spacing:       time.Nanosecond,
			})
			if err != nil {
				t.Fatal(err)
			}
			f, err := New(&fakeService{}, c, Config{ExtraPorts: []uint16{uint16(number)}})
			if err != nil {
				t.Fatal(err)
			}
			lookAlike := "http://" + tc.lookAlike + ":" + port
			link = lookAlike + "/feed"

			if err := tc.run(t, f, "http://"+tc.home+":"+port, lookAlike); err != nil {
				t.Fatal(err)
			}
			if feedHits.Load() != 1 || leaked.Load() {
				t.Fatalf("look-alike was given credentials: hits %d, leaked %t", feedHits.Load(), leaked.Load())
			}
		})
	}
}

// A test over HTTP cannot cover this: cleartext credentials never travel to
// a non-ASCII name.
func TestDiscoveredFeedsKeepThePagesOrigin(t *testing.T) {
	for _, page := range []string{"https://m%C3%9Cnchen.test/", "https://w%C4%B0ki.test/", "https://wiki.test/"} {
		candidates, err := feed.Discover([]byte(`<link rel="alternate" type="application/rss+xml" href="/linked">`), page)
		if err != nil || len(candidates) == 0 {
			t.Fatalf("Discover(%q) = %v, %v", page, candidates, err)
		}
		for _, candidate := range candidates {
			if !sameOrigin(page, candidate.URL) {
				t.Errorf("%q from %q would lose the page's credentials", candidate.URL, page)
			}
		}
	}
}

func TestSameOriginComparesNamesAsDialled(t *testing.T) {
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{"https://WIKI.test/a", "https://wiki.test:443/b", true},
		{"https://wİki.test", "https://wiki.test", false},
		{"https://wσki.test", "https://wςki.test", false},
	} {
		if got := sameOrigin(tc.a, tc.b); got != tc.want {
			t.Errorf("sameOrigin(%q, %q) = %t, want %t", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestFetchCleartextCredentialsNeedExactHost(t *testing.T) {
	for _, tc := range []struct {
		name   string
		listed bool
		hits   int32
		status service.FetchStatus
	}{
		{name: "allowlisted", listed: true, hits: 1, status: service.FetchOK},
		// A legacy cleartext feed must fail before sending its stored credentials.
		{name: "unlisted", status: service.FetchFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hits atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				hits.Add(1)
				if user, password, ok := r.BasicAuth(); !ok || user != "u" || password != "p" {
					t.Error("credentials missing")
				}
				fmt.Fprint(w, `<rss version="2.0"><channel><title>T</title></channel></rss>`)
			}))
			defer server.Close()
			_, port, err := net.SplitHostPort(mustHost(t, server))
			if err != nil {
				t.Fatal(err)
			}
			number, err := strconv.Atoi(port)
			if err != nil {
				t.Fatal(err)
			}
			host := net.JoinHostPort("feeds.test", port)
			cfg := outbound.Config{
				Resolver:      loopbackResolver{},
				AllowPrefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
				Spacing:       time.Nanosecond,
			}
			if tc.listed {
				cfg.AllowHosts = []string{host}
			}
			c, err := outbound.New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			recorded := &fakeService{}
			f, err := New(recorded, c, Config{ExtraPorts: []uint16{uint16(number)}})
			if err != nil {
				t.Fatal(err)
			}
			item := service.FeedToFetch{FeedID: 1, URL: "http://" + host + "/rss", Credentials: &service.FeedCredentials{Username: "u", Password: "p"}}
			if err := f.Fetch(t.Context(), item); err != nil {
				t.Fatal(err)
			}
			if hits.Load() != tc.hits || recorded.outcomes[0].Status != tc.status {
				t.Fatalf("hits %d, outcome %+v", hits.Load(), recorded.outcomes[0])
			}
		})
	}
}

func mustHost(t *testing.T, server *httptest.Server) string {
	t.Helper()
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Host
}

// Feeds list items newest first, but a batch's seq must grow oldest to newest
// so a newest-first reader (ORDER BY seq DESC) shows the newest article first.
func TestFetchOrdersBatchOldestToNewest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>News</title>`+
			`<item><guid>newest</guid><title>Newest</title><pubDate>Wed, 03 Feb 2021 00:00:00 GMT</pubDate><description>n</description></item>`+
			`<item><guid>middle</guid><title>Middle</title><pubDate>Tue, 02 Feb 2021 00:00:00 GMT</pubDate><description>m</description></item>`+
			`<item><guid>oldest</guid><title>Oldest</title><pubDate>Mon, 01 Feb 2021 00:00:00 GMT</pubDate><description>o</description></item>`+
			`</channel></rss>`)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if s.outcomes[0].Status != service.FetchOK {
		t.Fatalf("status %s", s.outcomes[0].Status)
	}
	got := make([]string, 0, len(s.outcomes[0].Items))
	for _, item := range s.outcomes[0].Items {
		got = append(got, item.GUID)
	}
	if want := "oldest,middle,newest"; strings.Join(got, ",") != want {
		t.Fatalf("batch order = %q, want %q", strings.Join(got, ","), want)
	}
}

// Missing and equal publisher dates fall back to the feed's document order:
// an undated item is never treated as a year-one publication, and ties keep
// the order the publisher chose.
func TestFetchBatchOrderFallsBackToDocumentOrder(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>News</title>`+
			`<item><guid>equal-a</guid><title>A</title><pubDate>Tue, 02 Feb 2021 00:00:00 GMT</pubDate><description>a</description></item>`+
			`<item><guid>missing-a</guid><title>B</title><description>b</description></item>`+
			`<item><guid>older</guid><title>C</title><pubDate>Mon, 01 Feb 2021 00:00:00 GMT</pubDate><description>c</description></item>`+
			`<item><guid>equal-b</guid><title>D</title><pubDate>Tue, 02 Feb 2021 00:00:00 GMT</pubDate><description>d</description></item>`+
			`<item><guid>missing-b</guid><title>E</title><description>e</description></item>`+
			`<item><guid>newer</guid><title>F</title><pubDate>Wed, 03 Feb 2021 00:00:00 GMT</pubDate><description>f</description></item>`+
			`</channel></rss>`)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(s.outcomes[0].Items))
	for _, item := range s.outcomes[0].Items {
		got = append(got, item.GUID)
	}
	if want := "older,equal-a,equal-b,newer,missing-a,missing-b"; strings.Join(got, ",") != want {
		t.Fatalf("batch order = %q, want %q", strings.Join(got, ","), want)
	}
}

// Atom entries may carry only <updated>; that is still a usable publisher
// timestamp and must order the batch.
func TestFetchBatchOrderUsesUpdatedWithoutPublished(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>News</title>`+
			`<entry><id>newest</id><title>Newest</title><updated>2021-02-03T00:00:00Z</updated></entry>`+
			`<entry><id>oldest</id><title>Oldest</title><updated>2021-02-01T00:00:00Z</updated></entry>`+
			`</feed>`)
	}))
	defer server.Close()
	f, s := testFetcher(t, server)
	if err := f.Fetch(context.Background(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(s.outcomes[0].Items))
	for _, item := range s.outcomes[0].Items {
		if !item.PublicationFromUpdate {
			t.Errorf("Atom entry %q cannot use its update date as publication", item.Title)
		}
		got = append(got, item.Title)
	}
	if want := "Oldest,Newest"; strings.Join(got, ",") != want {
		t.Fatalf("batch order = %q, want %q", strings.Join(got, ","), want)
	}
}

func TestFetchQuerySecretNeedsHTTPS(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { hits.Add(1) }))
	defer server.Close()
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	c, err := outbound.New(outbound.Config{
		Resolver:      loopbackResolver{},
		AllowPrefixes: []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8")},
		Spacing:       time.Nanosecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	recorded := &fakeService{}
	f, err := New(recorded, c, Config{ExtraPorts: []uint16{uint16(port)}})
	if err != nil {
		t.Fatal(err)
	}

	if err := f.Fetch(t.Context(), service.FeedToFetch{FeedID: 1, URL: "http://feeds.test:" + u.Port() + "/rss?token=hidden-value"}); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 0 || len(recorded.outcomes) != 1 {
		t.Fatalf("secret travelled: hits %d", hits.Load())
	}
	if got := recorded.outcomes[0]; got.ErrorClass != "policy" || strings.Contains(got.ErrorMessage, "hidden-value") {
		t.Fatalf("feed health: %+v", got)
	}
}

func TestFetchKeepsSrcsetURLsWithCommas(t *testing.T) {
	const srcset = "https://cdn.test/a.jpg 6000w, https://cdn.test/a.jpg?resize=250,141 250w, https://cdn.test/a.jpg?resize=1536,864 1536w"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `<rss version="2.0"><channel><title>T</title><item><guid>g</guid><description><![CDATA[`+
			`<img src="https://cdn.test/a.jpg?w=800" width="800" height="450" srcset="`+srcset+`"><p>Text</p>]]></description></item></channel></rss>`)
	}))
	defer server.Close()
	f, recorded := testFetcher(t, server)

	if err := f.Fetch(t.Context(), service.FeedToFetch{FeedID: 1, URL: server.URL}); err != nil {
		t.Fatal(err)
	}
	if got := recorded.outcomes[0].Items[0].ContentHTML; !strings.Contains(got, `srcset="`+srcset+`"`) {
		t.Fatalf("stored srcset is corrupt: %s", got)
	}
}

func TestProbeDeniedAddressIsPolicy(t *testing.T) {
	c, err := outbound.New(outbound.Config{Spacing: time.Nanosecond})
	if err != nil {
		t.Fatal(err)
	}
	f, err := New(&fakeService{}, c, Config{})
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = f.Probe(t.Context(), "http://127.0.0.1:80/feed", nil)
	var pe *ProbeError
	if !errors.As(err, &pe) || pe.Class() != "policy" {
		t.Fatalf("Probe denied address class = %v (%v), want policy", pe, err)
	}
}

func TestHTMLDiscoverySkipsDeclarationsWithoutCopyingThePage(t *testing.T) {
	data := []byte(strings.Repeat("<?XmL ?>\n<!DocTYPE html>\n", 100) + "<HtML>")
	if !looksLikeHTMLPage(data) || looksLikeHTMLPage([]byte("<?xml ?> <rss>")) {
		t.Fatal("wrong root detection")
	}
	if allocs := testing.AllocsPerRun(5, func() { looksLikeHTMLPage(data) }); allocs > 2 {
		t.Fatalf("discovery allocated %.0f times for one page", allocs)
	}
}
