// Package store is the only place in the game that knows about persistence.
// Everything else talks to the Store interface, so swapping sqlite for
// Postgres (or anything else) never touches game or server code.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	// pure Go sqlite driver: no cgo, so `go build` stays trivial
	_ "modernc.org/sqlite"
)

// Player is the durable part of a player: who they are and what they scored.
type Player struct {
	ID    int64
	Token string
	Name  string
	Score int
}

type Store interface {
	// Load returns the player for a browser token, if it exists.
	Load(ctx context.Context, token string) (Player, bool, error)
	// Create registers a new player, or returns the existing one if the token
	// is already taken.
	Create(ctx context.Context, token, name string) (Player, error)
	SaveScore(ctx context.Context, id int64, score int) error
	Close() error
}

const schema = `
CREATE TABLE IF NOT EXISTS players (
	id    INTEGER PRIMARY KEY AUTOINCREMENT,
	token TEXT    NOT NULL UNIQUE,
	name  TEXT    NOT NULL,
	score INTEGER NOT NULL DEFAULT 0
);`

type SQLite struct{ db *sql.DB }

// OpenSQLite opens or creates the database. The pragmas are the ones that
// matter for a small write-heavy game: WAL so readers never block the writer,
// NORMAL sync (a crash can lose the last second, not the database), a memory
// temp store, and a generous page cache + mmap for the token lookups.
func OpenSQLite(path string) (*SQLite, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}

	// One connection: sqlite serialises writes anyway, and this removes
	// SQLITE_BUSY between our own goroutines for good.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	for _, pragma := range []string{
		`PRAGMA journal_mode = WAL`,
		`PRAGMA synchronous = NORMAL`,
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA temp_store = MEMORY`,
		`PRAGMA cache_size = -8000`,   // 8 MiB page cache
		`PRAGMA mmap_size = 67108864`, // 64 MiB
		`PRAGMA foreign_keys = ON`,
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}

	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &SQLite{db: db}, nil
}

func (s *SQLite) Load(ctx context.Context, token string) (Player, bool, error) {
	var p Player
	err := s.db.QueryRowContext(ctx,
		`SELECT id, token, name, score FROM players WHERE token = ?`, token).
		Scan(&p.ID, &p.Token, &p.Name, &p.Score)
	if errors.Is(err, sql.ErrNoRows) {
		return Player{}, false, nil
	}
	if err != nil {
		return Player{}, false, err
	}
	return p, true, nil
}

func (s *SQLite) Create(ctx context.Context, token, name string) (Player, error) {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO players (token, name, score) VALUES (?, ?, 0)
		 ON CONFLICT(token) DO NOTHING`, token, name)
	if err != nil {
		return Player{}, err
	}
	p, ok, err := s.Load(ctx, token)
	if err != nil {
		return Player{}, err
	}
	if !ok {
		return Player{}, fmt.Errorf("player %q vanished after insert", token)
	}
	return p, nil
}

func (s *SQLite) SaveScore(ctx context.Context, id int64, score int) error {
	_, err := s.db.ExecContext(ctx, `UPDATE players SET score = ? WHERE id = ?`, score, id)
	return err
}

func (s *SQLite) Close() error { return s.db.Close() }
