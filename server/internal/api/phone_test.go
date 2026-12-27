package api

import (
	"io"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestPhoneAppFiles(t *testing.T) {
	h := New(Config{App: fstest.MapFS{
		"index.html":            {Data: []byte("<p>app")},
		"canvaskit/engine.wasm": {Data: []byte("plain")}, "canvaskit/engine.wasm.gz": {Data: []byte("packed")},
	}})
	for _, c := range []struct{ path, accept, kind, encoding, body string }{
		{"/app/", "gzip", "text/html; charset=utf-8", "", "<p>app"},
		{"/app/canvaskit/engine.wasm", "gzip, br", "application/wasm", "gzip", "packed"},
		{"/app/canvaskit/engine.wasm", "", "application/wasm", "", "plain"},
	} {
		r := httptest.NewRequest("GET", c.path, nil)
		r.Header.Set("Accept-Encoding", c.accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		b, _ := io.ReadAll(w.Body)
		if w.Code != 200 || string(b) != c.body || w.Header().Get("Content-Type") != c.kind || w.Header().Get("Content-Encoding") != c.encoding {
			t.Errorf("%s (%s) = %d %q %v", c.path, c.accept, w.Code, b, w.Header())
		}
	}
}
