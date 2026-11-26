package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"planetkick/internal/game"
	"planetkick/internal/store"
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

// The join/leave path logs and mutates the client map from several goroutines
// at once; under -race this is what catches a map read outside the lock.
func TestHubJoinLeaveConcurrently(t *testing.T) {
	st, err := store.OpenSQLite("")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	h := &hub{w: game.NewWorld(1), cs: map[int]*client{}, db: st, saves: make(chan statsUpdate, 256)}
	go saveStats(st, h.saves)
	go h.run()

	srv := httptest.NewServer(http.HandlerFunc(h.handleWS))
	defer srv.Close()
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws?p="

	var wg sync.WaitGroup
	for round := 0; round < 6; round++ {
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				ws, _, err := websocket.DefaultDialer.Dial(url+fmt.Sprintf("%032x", i), nil)
				if err != nil {
					return
				}
				defer ws.Close()
				ws.SetReadDeadline(time.Now().Add(2 * time.Second))
				for {
					var m map[string]any
					if ws.ReadJSON(&m) != nil {
						return
					}
					if m["t"] == "w" {
						ws.WriteJSON(map[string]any{"t": "i", "m": []float64{1e308, 1e308, -1e308}, "k": true})
					}
				}
			}(i)
		}
		wg.Wait()
	}
}
