package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
)

func TestSQLiteRemembersAcrossRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "players.db")

	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, ok, err := st.Load(ctx, "unknown"); err != nil || ok {
		t.Fatalf("unknown token: ok=%v err=%v", ok, err)
	}

	p, err := st.Create(ctx, "abc123", "Brave Otter")
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "Brave Otter" || p.Score != 0 || p.ID == 0 {
		t.Fatalf("bad new player: %+v", p)
	}

	if err := st.SaveStats(ctx, p.ID, 420, 2, 1); err != nil {
		t.Fatal(err)
	}

	// WAL is the whole point of the pragmas; a file db must report it.
	var mode string
	if err := st.db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal mode = %q, want wal", mode)
	}
	// the performance pragmas are per connection, so check ours, not python's
	var sync, cache int
	if err := st.db.QueryRow(`PRAGMA synchronous`).Scan(&sync); err != nil || sync != 1 {
		t.Fatalf("synchronous = %d (%v), want 1 (NORMAL)", sync, err)
	}
	if err := st.db.QueryRow(`PRAGMA cache_size`).Scan(&cache); err != nil || cache != -8000 {
		t.Fatalf("cache_size = %d (%v), want -8000", cache, err)
	}

	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	got, ok, err := st.Load(ctx, "abc123")
	if err != nil || !ok {
		t.Fatalf("reload: ok=%v err=%v", ok, err)
	}
	if got.Name != "Brave Otter" || got.Score != 420 || got.Kicks != 2 || got.Kicked != 1 {
		t.Fatalf("stats did not survive the restart: %+v", got)
	}
}

// A click-happy browser can open two sockets with the same token.
func TestCreateIsIdempotent(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "players.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a, err := st.Create(ctx, "tok", "First Name")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.Create(ctx, "tok", "Second Name")
	if err != nil {
		t.Fatal(err)
	}
	if a.ID != b.ID || b.Name != "First Name" {
		t.Fatalf("duplicate token made a second player: %+v vs %+v", a, b)
	}
}

// The kick counters are as durable as the score, and a database written before
// they existed gains the columns instead of losing its players.
func TestSaveStatsSurvivesRestartAndMigrates(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "players.db")

	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`CREATE TABLE players (
		id    INTEGER PRIMARY KEY AUTOINCREMENT,
		token TEXT    NOT NULL UNIQUE,
		name  TEXT    NOT NULL,
		score INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`INSERT INTO players (token, name, score) VALUES ('old', 'Old Timer', 99)`); err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.Load(ctx, "old")
	if err != nil || !ok {
		t.Fatalf("old player: ok=%v err=%v", ok, err)
	}
	if got.Score != 99 || got.Kicks != 0 || got.Kicked != 0 {
		t.Fatalf("old player after migration: %+v", got)
	}
	if err := st.SaveStats(ctx, got.ID, 120, 7, 3); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	got, ok, err = st.Load(ctx, "old")
	if err != nil || !ok {
		t.Fatalf("reload: ok=%v err=%v", ok, err)
	}
	if got.Score != 120 || got.Kicks != 7 || got.Kicked != 3 {
		t.Fatalf("stats did not survive the restart: %+v", got)
	}
}
