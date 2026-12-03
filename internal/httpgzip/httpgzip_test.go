package httpgzip

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var bigJSON = `{"items":[` + strings.Repeat(`{"entry_id":1,"seen":"seen"},`, 200) + `{}]}`

func serve(t *testing.T, method, accept string, handler http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, "/v1/bootstrap/state", nil)
	if accept != "" {
		request.Header.Set("Accept-Encoding", accept)
	}
	recorder := httptest.NewRecorder()
	JSON(handler).ServeHTTP(recorder, request)
	return recorder
}

func jsonHandler(body string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(status)
		// Several writes, as an encoder streaming a large page makes.
		for len(body) > 0 {
			n := min(300, len(body))
			_, _ = io.WriteString(w, body[:n])
			body = body[n:]
		}
	}
}

func TestJSONCompressesLargeJSONForGzipClients(t *testing.T) {
	response := serve(t, http.MethodGet, "br, gzip;q=0.8", jsonHandler(bigJSON, http.StatusOK))
	if got := response.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := response.Header().Get("Content-Length"); got != "" {
		t.Fatalf("Content-Length %q describes the uncompressed body", got)
	}
	if got := response.Header().Get("ETag"); got != `W/"v1"` {
		t.Fatalf("ETag = %q, want the weak form for the gzip body", got)
	}
	if !strings.Contains(response.Header().Get("Vary"), "Accept-Encoding") {
		t.Fatal("compressed response must vary by Accept-Encoding")
	}
	if response.Body.Len() >= len(bigJSON)/4 {
		t.Fatalf("compressed %d bytes to %d", len(bigJSON), response.Body.Len())
	}
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(reader)
	if err != nil || string(body) != bigJSON {
		t.Fatalf("decompressed body differs: %v", err)
	}
}

func TestJSONPassesThroughWhatItMustNotCompress(t *testing.T) {
	cases := []struct {
		name, method, accept string
		handler              http.HandlerFunc
		status               int
		body                 string
	}{
		{"small body", http.MethodGet, "gzip", jsonHandler(`{"ok":true}`, http.StatusOK), http.StatusOK, `{"ok":true}`},
		{"no gzip", http.MethodGet, "br", jsonHandler(bigJSON, http.StatusOK), http.StatusOK, bigJSON},
		{"gzip refused", http.MethodGet, "gzip;q=0, br", jsonHandler(bigJSON, http.StatusOK), http.StatusOK, bigJSON},
		{"no header", http.MethodGet, "", jsonHandler(bigJSON, http.StatusOK), http.StatusOK, bigJSON},
		{"post", http.MethodPost, "gzip", jsonHandler(bigJSON, http.StatusOK), http.StatusOK, bigJSON},
		{"image", http.MethodGet, "gzip", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = io.WriteString(w, bigJSON)
		}, http.StatusOK, bigJSON},
		{"already encoded", http.MethodGet, "gzip", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "br")
			_, _ = io.WriteString(w, bigJSON)
		}, http.StatusOK, bigJSON},
		{"not modified", http.MethodGet, "gzip", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotModified)
		}, http.StatusNotModified, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := serve(t, tc.method, tc.accept, tc.handler)
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d", response.Code, tc.status)
			}
			if got := response.Header().Get("Content-Encoding"); got == "gzip" {
				t.Fatal("compressed a response that must pass through")
			}
			if response.Body.String() != tc.body {
				t.Fatalf("body = %.40q…, want %.40q…", response.Body.String(), tc.body)
			}
		})
	}
}

func TestJSONProblemResponsesCompress(t *testing.T) {
	problem := `{"type":"/problems/invalid-input","title":"Bad Request","detail":"` + strings.Repeat("x", 2000) + `"}`
	response := serve(t, http.MethodGet, "gzip", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, problem)
	})
	if response.Code != http.StatusBadRequest || response.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("status %d, encoding %q", response.Code, response.Header().Get("Content-Encoding"))
	}
}

// An event stream must reach the client at its first flush, uncompressed,
// and keep its write deadlines: the change-hint stream depends on both.
func TestJSONLeavesEventStreamsStreaming(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(JSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		controller := http.NewResponseController(w)
		if err := controller.SetWriteDeadline(time.Now().Add(time.Minute)); err != nil {
			t.Errorf("write deadline did not reach the connection: %v", err)
		}
		_, _ = io.WriteString(w, "event: changes\ndata: {}\n\n")
		if err := controller.Flush(); err != nil {
			t.Errorf("flush: %v", err)
		}
		<-release
	})))
	defer server.Close()
	defer close(release)
	request, _ := http.NewRequest(http.MethodGet, server.URL, nil)
	request.Header.Set("Accept-Encoding", "gzip")
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}, Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if got := response.Header.Get("Content-Encoding"); got != "" {
		t.Fatalf("event stream encoded as %q", got)
	}
	line, err := bufio.NewReader(response.Body).ReadString('\n')
	if err != nil || line != "event: changes\n" {
		t.Fatalf("first event did not arrive before the handler returned: %q %v", line, err)
	}
}

// A compressed stream also flushes: whatever was written so far reaches the
// client as complete gzip output.
func TestJSONFlushSendsCompressedPrefix(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(JSON(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, bigJSON)
		_ = http.NewResponseController(w).Flush()
		<-release
	})))
	defer server.Close()
	defer close(release)
	request, _ := http.NewRequest(http.MethodGet, server.URL, nil)
	request.Header.Set("Accept-Encoding", "gzip")
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}, Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.Header.Get("Content-Encoding") != "gzip" {
		t.Fatal("large JSON was not compressed")
	}
	reader, err := gzip.NewReader(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	prefix := make([]byte, len(bigJSON))
	if _, err := io.ReadFull(reader, prefix); err != nil || string(prefix) != bigJSON {
		t.Fatalf("flushed prefix did not decompress: %v", err)
	}
}

func TestAcceptsEncoding(t *testing.T) {
	cases := []struct {
		header string
		want   bool
	}{
		{"gzip", true},
		{"GZIP", true},
		{"br, gzip;q=0.5", true},
		{"gzip;q=0", false},
		{"gzip; q=0.0", false},
		{"br", false},
		{"", false},
		{"x-gzip", false},
	}
	for _, tc := range cases {
		if got := AcceptsEncoding(tc.header, "gzip"); got != tc.want {
			t.Errorf("AcceptsEncoding(%q, gzip) = %v, want %v", tc.header, got, tc.want)
		}
	}
}
