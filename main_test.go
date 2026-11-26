package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// The client files must be revalidated on every load: a phone cannot force a
// refresh, and a changed main.js has to reach it on the next page load.
func TestStaticFilesRevalidate(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.js"), []byte("export {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := revalidate(http.FileServer(http.Dir(dir)))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/main.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /main.js = %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", got)
	}

	// and the revalidation itself is cheap: an unchanged file is a 304
	req := httptest.NewRequest("GET", "/main.js", nil)
	req.Header.Set("If-Modified-Since", rec.Header().Get("Last-Modified"))
	again := httptest.NewRecorder()
	h.ServeHTTP(again, req)
	if again.Code != http.StatusNotModified {
		t.Fatalf("revalidation = %d, want 304", again.Code)
	}
}
