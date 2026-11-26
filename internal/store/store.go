// Package store is the only place in the game that knows about persistence.
// main.go talks to *SQLite directly; a different backend means a new type here.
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
	ID     int64
	Token  string
	Name   string
	Score  int
	Kicks  int // times they kicked another player
	Kicked int // times another player kicked them
}

const schema = `
CREATE TABLE IF NOT EXISTS players (
	id     INTEGER PRIMARY KEY AUTOINCREMENT,
	token  TEXT    NOT NULL UNIQUE,
	name   TEXT    NOT NULL,
	score  INTEGER NOT NULL DEFAULT 0,
	kicks  INTEGER NOT NULL DEFAULT 0,
	kicked INTEGER NOT NULL DEFAULT 0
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
	// kick counters came later, so databases made before them need the columns
	// added. Ask the table itself instead of matching the driver's error text.
	for _, col := range []string{"kicks", "kicked"} {
		has, err := hasColumn(db, col)
		if err != nil {
			db.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
		if !has {
			if _, err := db.Exec(`ALTER TABLE players ADD COLUMN ` + col + ` INTEGER NOT NULL DEFAULT 0`); err != nil {
				db.Close()
				return nil, fmt.Errorf("migrate %s: %w", col, err)
			}
		}
	}
	return &SQLite{db: db}, nil
}

// hasColumn reports whether the players table already has the column.
func hasColumn(db *sql.DB, col string) (bool, error) {
	rows, err := db.Query(`PRAGMA table_info(players)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notnull, pk int
		var name, ctype string
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == col {
			return true, nil
		}
	}
	return false, rows.Err()
}

func (s *SQLite) Load(ctx context.Context, token string) (Player, bool, error) {
	var p Player
	err := s.db.QueryRowContext(ctx,
		`SELECT id, token, name, score, kicks, kicked FROM players WHERE token = ?`, token).
		Scan(&p.ID, &p.Token, &p.Name, &p.Score, &p.Kicks, &p.Kicked)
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

func (s *SQLite) SaveStats(ctx context.Context, id int64, score, kicks, kicked int) error {
	_, err := s.db.ExecContext(ctx,
		`UPDATE players SET score = ?, kicks = ?, kicked = ? WHERE id = ?`, score, kicks, kicked, id)
	return err
}

func (s *SQLite) Close() error { return s.db.Close() }
