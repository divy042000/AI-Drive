// Package learn keeps an opt-in, local history of which files and folders are opened together,
// and turns it into "related items". The history holds paths and times only, never contents.
package learn

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// Event is one access: a file or folder that a person or an agent opened.
type Event struct {
	Path    string
	TS      int64  // unix seconds
	Episode string // accesses in one episode happened in one stretch of work (a session)
	Source  string // "claude-code", "recent", ...
}

// DB is the access history (its own SQLite file, separate from the index).
type DB struct {
	SQL  *sql.DB
	path string
}

const schema = `
CREATE TABLE IF NOT EXISTS access(
	path    TEXT NOT NULL COLLATE NOCASE,
	ts      INTEGER NOT NULL,
	episode TEXT NOT NULL,
	source  TEXT NOT NULL,
	UNIQUE(path, ts, episode)
);
CREATE INDEX IF NOT EXISTS access_episode ON access(episode);
CREATE INDEX IF NOT EXISTS access_path ON access(path, ts);
`

// Open opens (and, unless readOnly, creates) the history database.
func Open(path string, readOnly bool) (*DB, error) {
	if !readOnly {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	q := "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"
	if readOnly {
		q += "&_pragma=query_only(1)"
	}
	db, err := sql.Open("sqlite", path+q)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(2)
	if !readOnly {
		if _, err := db.Exec(schema); err != nil {
			db.Close()
			return nil, err
		}
	}
	return &DB{SQL: db, path: path}, nil
}

// OpenMemory opens a private in-memory history (tests and evaluation).
var memCount atomic.Int64

func OpenMemory() (*DB, error) {
	db, err := sql.Open("sqlite", fmt.Sprintf("file:learnmem%d?mode=memory&cache=shared&_pragma=busy_timeout(5000)", memCount.Add(1)))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{SQL: db}, nil
}

func (d *DB) Close() error { return d.SQL.Close() }

// Add stores events, ignoring ones already stored. It returns how many were new.
func (d *DB) Add(events []Event) (int, error) {
	tx, err := d.SQL.Begin()
	if err != nil {
		return 0, err
	}
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO access(path, ts, episode, source) VALUES(?,?,?,?)`)
	if err != nil {
		tx.Rollback()
		return 0, err
	}
	defer stmt.Close()
	added := 0
	for _, e := range events {
		if e.Path == "" || e.Episode == "" {
			continue
		}
		res, err := stmt.Exec(filepath.Clean(e.Path), e.TS, e.Episode, e.Source)
		if err != nil {
			tx.Rollback()
			return added, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added++
		}
	}
	return added, tx.Commit()
}

// Count returns the number of stored accesses, distinct paths and episodes.
func (d *DB) Count() (accesses, paths, episodes int, err error) {
	err = d.SQL.QueryRow(`SELECT COUNT(*), COUNT(DISTINCT path), COUNT(DISTINCT episode) FROM access`).Scan(&accesses, &paths, &episodes)
	return
}

// Expire deletes accesses older than the given number of days.
func (d *DB) Expire(days int, now time.Time) (int64, error) {
	if days <= 0 {
		days = 90
	}
	res, err := d.SQL.Exec(`DELETE FROM access WHERE ts < ?`, now.AddDate(0, 0, -days).Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// Forget deletes the history of a path and everything under it.
func (d *DB) Forget(path string) (int64, error) {
	p := filepath.Clean(path)
	res, err := d.SQL.Exec(`DELETE FROM access WHERE path = ? OR (path > ? AND path < ?)`, p, p+`\`, p+`]`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ForgetAll deletes the whole history, including the file on disk.
func ForgetAll(path string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Boost returns, for each path, a recency-weighted count of how often it was accessed
// (an access today counts 1, one a month ago about 0.37). Paths never accessed are absent.
func (d *DB) Boost(paths []string, now time.Time) map[string]float64 {
	out := map[string]float64{}
	if len(paths) == 0 {
		return out
	}
	q := `SELECT ts FROM access WHERE path = ?`
	for _, p := range paths {
		rows, err := d.SQL.Query(q, filepath.Clean(p))
		if err != nil {
			continue
		}
		for rows.Next() {
			var ts int64
			if rows.Scan(&ts) == nil {
				out[p] += decay(now.Unix()-ts, 30)
			}
		}
		rows.Close()
	}
	return out
}

// decay weights an event of the given age (seconds): 1 now, 1/e after halfLifeDays.
func decay(ageSeconds int64, days float64) float64 {
	if ageSeconds < 0 {
		ageSeconds = 0
	}
	return math.Exp(-float64(ageSeconds) / (days * 86400))
}

// Dump is a small helper for tests and diagnostics.
func (d *DB) Dump() string {
	rows, err := d.SQL.Query(`SELECT path, episode FROM access ORDER BY ts`)
	if err != nil {
		return err.Error()
	}
	defer rows.Close()
	var sb strings.Builder
	for rows.Next() {
		var p, e string
		rows.Scan(&p, &e)
		fmt.Fprintf(&sb, "%s [%s]\n", p, e)
	}
	return sb.String()
}

// LoadEvents returns the whole stored history.
func (d *DB) LoadEvents() ([]Event, error) {
	rows, err := d.SQL.Query(`SELECT path, ts, episode, source FROM access ORDER BY ts`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		if err := rows.Scan(&e.Path, &e.TS, &e.Episode, &e.Source); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Span returns the times of the oldest and newest access (zero when empty).
func (d *DB) Span() (first, last time.Time) {
	var a, b sql.NullInt64
	if d.SQL.QueryRow(`SELECT MIN(ts), MAX(ts) FROM access`).Scan(&a, &b) == nil && a.Valid {
		return time.Unix(a.Int64, 0), time.Unix(b.Int64, 0)
	}
	return
}

// BoostUnder is Boost for a whole folder: the recency-weighted count of accesses inside it.
func (d *DB) BoostUnder(folder string, now time.Time) float64 {
	f := filepath.Clean(folder)
	rows, err := d.SQL.Query(`SELECT ts FROM access WHERE path > ? AND path < ?`, f+`\`, f+`]`)
	if err != nil {
		return 0
	}
	defer rows.Close()
	var sum float64
	for rows.Next() {
		var ts int64
		if rows.Scan(&ts) == nil {
			sum += decay(now.Unix()-ts, 30)
		}
	}
	return sum
}
