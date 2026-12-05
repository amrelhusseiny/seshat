package httphandler

import (
	"compress/gzip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// compressMinLength is the smallest announced body worth compressing; below it
// the gzip framing can cost more than it saves.
const compressMinLength = 512

// gzipWriters reuses gzip writers between responses. A writer allocates its
// compression state on first use, which is far more than a small response.
// BestSpeed is deliberate: on a 62 KiB JSON page it compresses in 0.9 ms
// instead of 1.7 ms at the default level, for a few percent larger bodies.
var gzipWriters = sync.Pool{
	New: func() any {
		writer, _ := gzip.NewWriterLevel(io.Discard, gzip.BestSpeed)
		return writer
	},
}

// Compress answers with a gzip body when the client accepts one and the
// response is text. JSON API responses can be megabytes on a large instance,
// and the SPA's own assets are served compressed by the frontend service.
func Compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" || !acceptsGzip(r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		// Say the body varies even when this response stays plain, so a cache
		// never hands a compressed body to a client that cannot read it.
		w.Header().Add("Vary", "Accept-Encoding")
		writer := &compressWriter{ResponseWriter: w}
		defer writer.close()
		next.ServeHTTP(writer, r)
	})
}

type compressWriter struct {
	http.ResponseWriter

	status  int
	started bool
	gzip    *gzip.Writer
}

// WriteHeader records the status without sending it. The body's type, and so
// whether it is worth compressing, is only known when the first bytes arrive.
func (w *compressWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
}

func (w *compressWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if !w.started {
		w.start(body)
	}
	if w.gzip != nil {
		return w.gzip.Write(body)
	}
	return w.ResponseWriter.Write(body)
}

func (w *compressWriter) start(body []byte) {
	w.started = true
	header := w.Header()
	if w.status < http.StatusOK || w.status == http.StatusNoContent || w.status == http.StatusNotModified || header.Get("Content-Encoding") != "" {
		w.ResponseWriter.WriteHeader(w.status)
		return
	}
	contentType := header.Get("Content-Type")
	if contentType == "" && len(body) > 0 {
		contentType = http.DetectContentType(body)
	}
	if !compressibleContentType(contentType) {
		w.ResponseWriter.WriteHeader(w.status)
		return
	}
	// A body whose size the handler already announced is compressed only when
	// it is large enough to pay for the framing.
	if length := header.Get("Content-Length"); length != "" {
		size, err := strconv.Atoi(length)
		if err != nil || size < compressMinLength {
			w.ResponseWriter.WriteHeader(w.status)
			return
		}
	}

	w.gzip = gzipWriters.Get().(*gzip.Writer)
	w.gzip.Reset(w.ResponseWriter)
	header.Del("Content-Length")
	header.Set("Content-Encoding", "gzip")
	w.ResponseWriter.WriteHeader(w.status)
}

func (w *compressWriter) Flush() {
	// Flushing before the first body byte still has to settle the headers, or
	// the server would send them without compression and a later write would
	// try to send them again.
	if !w.started {
		if w.status == 0 {
			w.status = http.StatusOK
		}
		w.start(nil)
	}
	if w.gzip != nil {
		_ = w.gzip.Flush()
	}
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *compressWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *compressWriter) close() {
	if !w.started {
		if w.status == 0 {
			w.status = http.StatusOK
		}
		w.start(nil)
	}
	if w.gzip == nil {
		return
	}
	_ = w.gzip.Close()
	gzipWriters.Put(w.gzip)
	w.gzip = nil
}

// compressibleContentType reports whether a media type benefits from gzip.
// Streams, already-compressed formats and Connect's framed streams keep their
// bytes as they are.
func compressibleContentType(contentType string) bool {
	mediaType, _, _ := strings.Cut(contentType, ";")
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	if mediaType == "" || mediaType == "text/event-stream" || strings.HasPrefix(mediaType, "application/connect+") {
		return false
	}
	if strings.HasPrefix(mediaType, "text/") {
		return true
	}
	switch mediaType {
	case "application/json", "application/xml", "application/proto", "application/x-ndjson", "application/manifest+json",
		"application/javascript", "image/svg+xml":
		return true
	default:
		return false
	}
}

// acceptsGzip reports whether an Accept-Encoding header allows gzip. A gzip
// entry with q=0 explicitly forbids it, even alongside other encodings.
func acceptsGzip(acceptEncoding string) bool {
	for _, entry := range strings.Split(acceptEncoding, ",") {
		parts := strings.Split(strings.TrimSpace(entry), ";")
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "gzip") {
			continue
		}
		for _, parameter := range parts[1:] {
			name, value, ok := strings.Cut(strings.TrimSpace(parameter), "=")
			if ok && strings.EqualFold(strings.TrimSpace(name), "q") && strings.TrimSpace(value) == "0" {
				return false
			}
		}
		return true
	}
	return false
}
