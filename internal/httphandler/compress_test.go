package httphandler

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func serveCompressed(t *testing.T, handler http.Handler, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/memos", nil)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	Compress(handler).ServeHTTP(recorder, request)
	return recorder
}

func gunzip(t *testing.T, body []byte) string {
	t.Helper()
	reader, err := gzip.NewReader(bytes.NewReader(body))
	require.NoError(t, err)
	defer reader.Close()
	plain, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(plain)
}

func TestCompressJSON(t *testing.T) {
	body := strings.Repeat(`{"name":"memos/1","content":"a memo"},`, 200)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	})

	recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip, deflate"})

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "gzip", recorder.Header().Get("Content-Encoding"))
	require.Contains(t, recorder.Header().Values("Vary"), "Accept-Encoding")
	require.Equal(t, body, gunzip(t, recorder.Body.Bytes()))
}

func TestCompressLeavesPlainResponses(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"ok":true}`)
	})

	t.Run("client does not accept gzip", func(t *testing.T) {
		recorder := serveCompressed(t, handler, nil)
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
		require.Equal(t, `{"ok":true}`, recorder.Body.String())
	})

	t.Run("gzip is forbidden", func(t *testing.T) {
		recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip;q=0, deflate"})
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
		require.Equal(t, `{"ok":true}`, recorder.Body.String())
	})

	t.Run("response is already encoded", func(t *testing.T) {
		encoded := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Encoding", "br")
			_, _ = io.WriteString(w, `{"ok":true}`)
		})
		recorder := serveCompressed(t, encoded, map[string]string{"Accept-Encoding": "gzip"})
		require.Equal(t, "br", recorder.Header().Get("Content-Encoding"))
		require.Equal(t, `{"ok":true}`, recorder.Body.String())
	})

	t.Run("event stream", func(t *testing.T) {
		stream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"kind\":\"event\"}\n\n")
		})
		recorder := serveCompressed(t, stream, map[string]string{"Accept-Encoding": "gzip"})
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
		require.Equal(t, "data: {\"kind\":\"event\"}\n\n", recorder.Body.String())
	})

	t.Run("connect stream", func(t *testing.T) {
		stream := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/connect+proto")
			_, _ = io.WriteString(w, strings.Repeat("\x00", 2048))
		})
		recorder := serveCompressed(t, stream, map[string]string{"Accept-Encoding": "gzip"})
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
	})

	t.Run("binary body", func(t *testing.T) {
		binary := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(bytes.Repeat([]byte{0x89, 0x50, 0x4e, 0x47}, 1024))
		})
		recorder := serveCompressed(t, binary, map[string]string{"Accept-Encoding": "gzip"})
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
	})

	t.Run("range request", func(t *testing.T) {
		recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip", "Range": "bytes=0-9"})
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
	})

	t.Run("small announced body", func(t *testing.T) {
		small := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			body := `{"ok":true}`
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			_, _ = io.WriteString(w, body)
		})
		recorder := serveCompressed(t, small, map[string]string{"Accept-Encoding": "gzip"})
		require.Empty(t, recorder.Header().Get("Content-Encoding"))
		require.Equal(t, `{"ok":true}`, recorder.Body.String())
	})
}

func TestCompressSniffsContentType(t *testing.T) {
	body := strings.Repeat("a plain text body\n", 100)
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body)
	})

	recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip"})

	require.Equal(t, "gzip", recorder.Header().Get("Content-Encoding"))
	require.Equal(t, body, gunzip(t, recorder.Body.Bytes()))
}

func TestCompressStatusWithoutBody(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip"})
	require.Equal(t, http.StatusNoContent, recorder.Code)
	require.Empty(t, recorder.Header().Get("Content-Encoding"))
}

func TestCompressFlushes(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"first":true}`)
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, `{"second":true}`)
	})

	recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip"})
	require.True(t, recorder.Flushed)
	require.Equal(t, `{"first":true}{"second":true}`, gunzip(t, recorder.Body.Bytes()))
}

func TestCompressKeepsExplicitStatus(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, strings.Repeat(`{"ok":true}`, 100))
	})

	recorder := serveCompressed(t, handler, map[string]string{"Accept-Encoding": "gzip"})
	require.Equal(t, http.StatusCreated, recorder.Code)
	require.Equal(t, "gzip", recorder.Header().Get("Content-Encoding"))
}
