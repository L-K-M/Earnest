package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/L-K-M/Earnest/internal/api"
	"github.com/L-K-M/Earnest/internal/metrics"
	"github.com/L-K-M/Earnest/internal/service"
	"github.com/L-K-M/Earnest/internal/store/storetest"
)

type fakeProber struct {
	called bool
	url    string
	meta   service.FeedMeta
}

func TestWebMakeTargetsInstallDependencies(t *testing.T) {
	for _, target := range []string{"web-build", "web-check"} {
		t.Run(target, func(t *testing.T) {
			output, err := exec.Command("make", "-n", "-C", "../..", target).CombinedOutput()
			if err != nil {
				t.Fatalf("make dry run: %v\n%s", err, output)
			}
			commands := string(output)
			install := strings.Index(commands, "pnpm install --frozen-lockfile")
			if install < 0 || install > strings.Index(commands, "pnpm build") {
				t.Fatalf("%s does not install dependencies before building", target)
			}
		})
	}
}

func TestShutdownServersDrainsTogetherAndClosesOnTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var servers []*http.Server
	var started []<-chan struct{}
	var requests []<-chan error
	for range 2 {
		entered := make(chan struct{})
		release := make(chan struct{})
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(entered)
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}))
		t.Cleanup(func() { close(release); s.Close() })
		shutdown := make(chan struct{})
		s.Config.RegisterOnShutdown(func() { close(shutdown) })
		started = append(started, shutdown)
		servers = append(servers, s.Config)
		done := make(chan error, 1)
		requests = append(requests, done)
		go func() {
			res, err := s.Client().Get(s.URL)
			if res != nil {
				res.Body.Close()
			}
			done <- err
		}()
		<-entered
	}
	finished := make(chan struct{})
	go func() { shutdownServers(ctx, servers...); close(finished) }()
	for i, ch := range started {
		select {
		case <-ch:
		case <-ctx.Done():
			t.Errorf("server %d did not begin draining before the shared deadline", i)
		}
	}
	<-finished
	for i, ch := range requests {
		select {
		case err := <-ch:
			if err == nil {
				t.Errorf("server %d did not force-close its active request", i)
			}
		case <-time.After(time.Second):
			t.Errorf("server %d left its active request open after timeout", i)
		}
	}
}

func (f *fakeProber) Probe(context.Context, string, *service.FeedCredentials) (string, service.FeedMeta, []service.IngestItem, error) {
	f.called = true
	return f.url, f.meta, nil, nil
}

func TestFeedProberForwards(t *testing.T) {
	p := &feedProber{}
	if _, _, _, err := p.Probe(context.Background(), "https://example.com", nil); !errors.Is(err, service.ErrUnavailable) {
		t.Fatalf("unassigned probe error = %v, want ErrUnavailable", err)
	}
	p.delegate = &fakeProber{url: "https://example.com/feed.xml", meta: service.FeedMeta{Title: "Example"}}
	rawURL, meta, _, err := p.Probe(context.Background(), "https://example.com", nil)
	if err != nil {
		t.Fatal(err)
	}
	if rawURL != "https://example.com/feed.xml" || meta.Title != "Example" {
		t.Fatalf("forwarded probe = %q %+v", rawURL, meta)
	}
}

// The mount must reach the real Google Reader handler: ClientLogin
// answers 405 to GET without touching the service.
func TestGreaderMounted(t *testing.T) {
	mux := buildMux("http://localhost:8080", nil, nil, slog.Default(), metrics.New())
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/greader/accounts/ClientLogin", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestPrivatePorts(t *testing.T) {
	got := privatePorts([]string{"ollama:11434", "ntfy:80", "not-a-hostport"})
	if !reflect.DeepEqual(got, []uint16{11434, 80}) {
		t.Fatalf("ports = %v", got)
	}
	if ports := privatePorts(nil); len(ports) != 0 {
		t.Fatalf("ports = %v, want none", ports)
	}
}

func TestRetentionStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	done := make(chan struct{})
	go func() {
		// A cancelled context must return before the first sweep, so a nil
		// service is never dereferenced.
		runRetention(ctx, nil, nil, time.Hour, slog.Default())
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("retention loop did not stop")
	}
}

func TestOpenAPICommand(t *testing.T) {
	var buf bytes.Buffer
	if err := openapi(&buf); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(buf.Bytes()) {
		t.Fatalf("openapi output is not valid JSON: %.200s", buf.Bytes())
	}
	var doc struct {
		OpenAPI string `json:"openapi"`
	}
	if err := json.Unmarshal(buf.Bytes(), &doc); err != nil || doc.OpenAPI == "" {
		t.Fatalf("not an OpenAPI document: %v", err)
	}
}

// TestBuildMux needs a real service because the API layer takes concrete
// types; it skips without EARNEST_TEST_DATABASE_URL like every store test.
func TestBuildMux(t *testing.T) {
	template := storetest.NewTemplate(t)
	db := template.New(t)
	secret := bytes.Repeat([]byte{7}, 32)
	svc, err := service.New(db, service.Deps{FeedProber: &feedProber{}, SecretKey: secret})
	if err != nil {
		t.Fatal(err)
	}
	auth := service.NewAuth(db, time.Now, secret)
	handler := api.SecurityHeaders(buildMux("http://localhost:8080", svc, auth, slog.Default(), metrics.New()))

	for _, tc := range []struct {
		path       string
		wantStatus int
	}{
		{"/healthz", http.StatusOK},
		{"/metrics", http.StatusOK},
		{"/openapi.json", http.StatusOK},
		{"/api/greader/reader/api/0/stream/contents", http.StatusUnauthorized},
		{"/", http.StatusOK},
	} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.wantStatus {
			t.Errorf("GET %s: status = %d, want %d", tc.path, rec.Code, tc.wantStatus)
		}
		if rec.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s: no Content-Security-Policy header", tc.path)
		}
	}
	// The native API sits behind the gzip wrapper too.
	request := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, request)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Errorf("GET /v1/me: status %d, Vary %q", rec.Code, rec.Header().Get("Vary"))
	}
}

// API JSON is compressed for clients that accept gzip: the OpenAPI document,
// the native API and Google Reader share the wrapper.
func TestBuildMuxCompressesJSON(t *testing.T) {
	mux := buildMux("http://localhost:8080", nil, nil, slog.Default(), metrics.New())
	request := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, request)
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("GET /openapi.json: status %d, encoding %q", rec.Code, rec.Header().Get("Content-Encoding"))
	}
	reader, err := gzip.NewReader(rec.Body)
	if err != nil {
		t.Fatal(err)
	}
	var document map[string]any
	if err := json.NewDecoder(reader).Decode(&document); err != nil || document["openapi"] == nil {
		t.Fatalf("compressed OpenAPI document did not decode: %v", err)
	}
	greaderRequest := httptest.NewRequest(http.MethodGet, "/api/greader/reader/api/0/token", nil)
	greaderRequest.Header.Set("Accept-Encoding", "gzip")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, greaderRequest)
	if !strings.Contains(rec.Header().Get("Vary"), "Accept-Encoding") {
		t.Error("Google Reader responses do not vary by Accept-Encoding")
	}
}
