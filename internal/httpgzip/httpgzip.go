// Package httpgzip compresses JSON API responses for clients that accept
// gzip, and parses Accept-Encoding for the precompressed web bundle.
package httpgzip

import (
	"compress/gzip"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// minSize is the smallest body worth compressing. Below it the gzip framing
// and the CPU spent outweigh the bytes saved.
const minSize = 1024

var writers = sync.Pool{New: func() any { return gzip.NewWriter(io.Discard) }}

// JSON compresses GET responses whose body is JSON (application/json or a
// +json type such as problem+json) and at least minSize bytes, when the
// request accepts gzip. A bootstrap page of reading state shrinks about
// tenfold, which matters to phones syncing over a tailnet.
//
// Only GET is compressed, so a request body can never be reflected next to a
// secret in a compressed response (BREACH); the session's CSRF token is only
// ever returned by a POST. Event streams, images, empty and not-modified
// responses, and bodies that already carry a Content-Encoding pass through
// unchanged. Flush, write deadlines and the other ResponseController features
// reach the underlying writer, so server-sent events keep streaming.
func JSON(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		if !AcceptsEncoding(r.Header.Get("Accept-Encoding"), "gzip") {
			next.ServeHTTP(w, r)
			return
		}
		cw := &writer{ResponseWriter: w}
		defer cw.finish()
		next.ServeHTTP(cw, r)
	})
}

// AcceptsEncoding reports whether an Accept-Encoding header allows encoding,
// honouring an explicit q=0 refusal.
func AcceptsEncoding(header, encoding string) bool {
	for _, part := range strings.Split(header, ",") {
		token, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(token), encoding) {
			continue
		}
		for _, param := range strings.Split(params, ";") {
			if value, ok := strings.CutPrefix(strings.TrimSpace(param), "q="); ok {
				if q, err := strconv.ParseFloat(value, 64); err == nil && q == 0 {
					return false
				}
			}
		}
		return true
	}
	return false
}

// writer holds back the status and the first minSize bytes, so it can decide
// whether to compress once it knows the body's type and size. After the
// decision it writes through, compressed or not.
type writer struct {
	http.ResponseWriter
	status  int
	buffer  []byte
	decided bool
	gz      *gzip.Writer
}

func (w *writer) WriteHeader(status int) {
	if w.decided {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if status >= 100 && status < 200 {
		// Informational responses carry no body and go out at once.
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status == 0 {
		w.status = status
	}
}

func (w *writer) Write(p []byte) (int, error) {
	if w.decided {
		if w.gz != nil {
			return w.gz.Write(p)
		}
		return w.ResponseWriter.Write(p)
	}
	w.buffer = append(w.buffer, p...)
	if len(w.buffer) >= minSize {
		if err := w.decide(); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// decide sends the header, compressed or not, followed by the held-back body.
func (w *writer) decide() error {
	w.decided = true
	if w.status == 0 {
		w.status = http.StatusOK
	}
	header := w.Header()
	if len(w.buffer) >= minSize && compressible(w.status, header) {
		header.Del("Content-Length")
		header.Set("Content-Encoding", "gzip")
		// A strong validator names exact bytes; the gzip body differs.
		if tag := header.Get("ETag"); tag != "" && !strings.HasPrefix(tag, "W/") {
			header.Set("ETag", "W/"+tag)
		}
		w.gz = writers.Get().(*gzip.Writer)
		w.gz.Reset(w.ResponseWriter)
	}
	w.ResponseWriter.WriteHeader(w.status)
	body := w.buffer
	w.buffer = nil
	if len(body) == 0 {
		return nil
	}
	var err error
	if w.gz != nil {
		_, err = w.gz.Write(body)
	} else {
		_, err = w.ResponseWriter.Write(body)
	}
	return err
}

func compressible(status int, header http.Header) bool {
	if status == http.StatusNoContent || status == http.StatusNotModified || header.Get("Content-Encoding") != "" {
		return false
	}
	media, _, err := mime.ParseMediaType(header.Get("Content-Type"))
	if err != nil {
		return false
	}
	return media == "application/json" || strings.HasPrefix(media, "application/") && strings.HasSuffix(media, "+json")
}

// Flush sends what the handler has written so far. A stream decides at its
// first flush, so an event stream is never held back for minSize bytes.
func (w *writer) Flush() {
	_ = w.FlushError()
}

// FlushError is Flush for http.ResponseController, reporting failure.
func (w *writer) FlushError() error {
	if !w.decided {
		if err := w.decide(); err != nil {
			return err
		}
	}
	if w.gz != nil {
		if err := w.gz.Flush(); err != nil {
			return err
		}
	}
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection's writer, for
// write deadlines and the other features this wrapper does not change.
func (w *writer) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// finish sends a response the handler wrote below minSize and completes the
// gzip stream. A handler that wrote nothing leaves the default response to
// net/http.
func (w *writer) finish() {
	if !w.decided && (w.status != 0 || len(w.buffer) > 0) {
		_ = w.decide()
	}
	if w.gz != nil {
		_ = w.gz.Close()
		w.gz.Reset(io.Discard)
		writers.Put(w.gz)
		w.gz = nil
	}
}
