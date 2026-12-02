// Package store keeps the file index in a single SQLite database.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	_ "modernc.org/sqlite" // pure-Go SQLite driver
)

// Kinds of node.
const (
	KindFile = 0
	KindDir  = 1
	KindLink = 2 // symlink or junction: recorded, never entered
)

// Node is one file, folder or link in the index.
type Node struct {
	Path     string
	Name     string
	Ext      string // lower-case, no dot
	Kind     int
	Size     int64
	Created  int64 // unix seconds
	Modified int64 // unix seconds
	Depth    int
	Gen      int64
}

// KindName returns "file", "dir" or "link".
func KindName(k int) string {
	switch k {
	case KindDir:
		return "dir"
	case KindLink:
		return "link"
	}
	return "file"
}

const schemaVersion = 2

var migrations = []string{
	// version 1
	// A node is identified by (ph, name): the hash of its parent folder's path
	// and its own name, compared without regard to case like Windows does.
	// Siblings sit next to each other in that index, so scans insert quickly,
	// and the index stays small because it never repeats the long path text.
	// h (the hash of the node's own path) is kept for folders only: it is how a
	// folder's children are found ("everything below this folder").
	`CREATE TABLE node(
		id       INTEGER PRIMARY KEY,
		h        INTEGER,
		ph       INTEGER NOT NULL,
		path     TEXT NOT NULL COLLATE NOCASE,
		name     TEXT NOT NULL COLLATE NOCASE,
		ext      TEXT NOT NULL,
		kind     INTEGER NOT NULL,
		size     INTEGER NOT NULL,
		created  INTEGER NOT NULL,
		modified INTEGER NOT NULL,
		depth    INTEGER NOT NULL,
		gen      INTEGER NOT NULL
	);
	CREATE UNIQUE INDEX node_parent_name ON node(ph, name);
	CREATE TABLE meta(key TEXT PRIMARY KEY, value TEXT NOT NULL);
	CREATE VIRTUAL TABLE node_fts USING fts5(name, content='node', content_rowid='id', tokenize='trigram');
	CREATE TRIGGER node_ai AFTER INSERT ON node BEGIN
		INSERT INTO node_fts(rowid, name) VALUES (new.id, new.name);
	END;
	CREATE TRIGGER node_ad AFTER DELETE ON node BEGIN
		INSERT INTO node_fts(node_fts, rowid, name) VALUES ('delete', old.id, old.name);
	END;
	CREATE TRIGGER node_au AFTER UPDATE OF name ON node WHEN old.name IS NOT new.name COLLATE BINARY BEGIN
		INSERT INTO node_fts(node_fts, rowid, name) VALUES ('delete', old.id, old.name);
		INSERT INTO node_fts(rowid, name) VALUES (new.id, new.name);
	END;`,
	// version 2: filter-only searches (an extension, a date, a kind) no longer have to read every row.
	`CREATE INDEX node_ext_modified ON node(ext, modified);
	CREATE INDEX node_modified ON node(modified);`,
}

// Store is an open index database.
type Store struct {
	DB       *sql.DB
	path     string
	readOnly bool
	wmu      sync.Mutex // one writer transaction at a time
}

// Open opens (and, unless readOnly, creates and migrates) the database.
func Open(path string, readOnly bool) (*Store, error) {
	if !readOnly {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
	}
	cacheKB := 16 * 1024 // per connection; SQLite's default (2 MB) makes big scans slow
	if readOnly {
		cacheKB = 3 * 1024 // readers (the agent's MCP server, the CLI) stay small; the OS file cache does the rest
	}
	if v, err := strconv.Atoi(os.Getenv("AIDRIVE_SQLITE_CACHE_KB")); err == nil && v > 0 {
		cacheKB = v
	}
	q := "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-" + strconv.Itoa(cacheKB) + ")"
	if readOnly {
		q += "&_pragma=query_only(1)"
	}
	db, err := sql.Open("sqlite", path+q)
	if err != nil {
		return nil, err
	}
	if readOnly {
		db.SetMaxOpenConns(2)
		db.SetMaxIdleConns(1)
	} else {
		db.SetMaxOpenConns(4)
	}
	s := &Store{DB: db, path: path, readOnly: readOnly}
	if readOnly {
		if err := db.Ping(); err != nil {
			db.Close()
			return nil, err
		}
		return s, nil
	}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// Path is the database file location.
func (s *Store) Path() string { return s.path }

func (s *Store) migrate() error {
	var cur int
	var v sql.NullString
	err := s.DB.QueryRow(`SELECT value FROM meta WHERE key='schema_version'`).Scan(&v)
	if err != nil && !strings.Contains(err.Error(), "no such table") && err != sql.ErrNoRows {
		return err
	}
	if v.Valid {
		cur, _ = strconv.Atoi(v.String)
	}
	if cur > schemaVersion {
		return fmt.Errorf("index was written by a newer AI-Drive (schema %d, this build knows %d)", cur, schemaVersion)
	}
	for i := cur; i < schemaVersion; i++ {
		tx, err := s.DB.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(`INSERT INTO meta(key,value) VALUES('schema_version',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, strconv.Itoa(i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// ---- meta ----

func (s *Store) GetMeta(key string) string {
	var v string
	_ = s.DB.QueryRow(`SELECT value FROM meta WHERE key=?`, key).Scan(&v)
	return v
}

func (s *Store) SetMeta(key, value string) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, err := s.DB.Exec(`INSERT INTO meta(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// NextGen returns a new scan generation number.
func (s *Store) NextGen() (int64, error) {
	g, _ := strconv.ParseInt(s.GetMeta("gen"), 10, 64)
	g++
	return g, s.SetMeta("gen", strconv.FormatInt(g, 10))
}

// ---- writing ----

const upsertSQL = `INSERT INTO node(h,ph,path,name,ext,kind,size,created,modified,depth,gen)
VALUES(?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(ph, name) DO UPDATE SET
	h=excluded.h, path=excluded.path, name=excluded.name, ext=excluded.ext, kind=excluded.kind,
	size=excluded.size, created=excluded.created, modified=excluded.modified,
	depth=excluded.depth, gen=excluded.gen`

// HashPath is the 64-bit FNV-1a hash of the cleaned, lower-cased path.
// Windows paths are case-insensitive, so the hash is too.
func HashPath(p string) int64 {
	p = strings.ToLower(filepath.Clean(p))
	h := uint64(14695981039346656037)
	for i := 0; i < len(p); i++ {
		h ^= uint64(p[i])
		h *= 1099511628211
	}
	return int64(h)
}

// Writer batches inserts into transactions. The write lock is held only
// while a batch is open, so other writers can interleave between batches.
type Writer struct {
	s     *Store
	tx    *sql.Tx
	stmt  *sql.Stmt
	n     int
	batch int
}

// NewWriter returns a batch writer (default batch size 5000 rows).
func (s *Store) NewWriter() *Writer { return &Writer{s: s, batch: 5000} }

func (w *Writer) begin() error {
	w.s.wmu.Lock()
	tx, err := w.s.DB.Begin()
	if err != nil {
		w.s.wmu.Unlock()
		return err
	}
	stmt, err := tx.Prepare(upsertSQL)
	if err != nil {
		tx.Rollback()
		w.s.wmu.Unlock()
		return err
	}
	w.tx, w.stmt, w.n = tx, stmt, 0
	return nil
}

// Upsert inserts or updates a node (matched by path, case-insensitively).
func (w *Writer) Upsert(n Node) error {
	if w.tx == nil {
		if err := w.begin(); err != nil {
			return err
		}
	}
	var h any // only folders carry their own hash
	if n.Kind == KindDir {
		h = HashPath(n.Path)
	}
	_, err := w.stmt.Exec(h, HashPath(filepath.Dir(n.Path)), n.Path, n.Name, n.Ext,
		n.Kind, n.Size, n.Created, n.Modified, n.Depth, n.Gen)
	if err != nil {
		return err
	}
	w.n++
	if w.n >= w.batch {
		return w.Flush()
	}
	return nil
}

// Flush commits the open batch, if any.
func (w *Writer) Flush() error {
	if w.tx == nil {
		return nil
	}
	w.stmt.Close()
	err := w.tx.Commit()
	w.tx, w.stmt = nil, nil
	w.s.wmu.Unlock()
	return err
}

// Close flushes and releases the writer.
func (w *Writer) Close() error { return w.Flush() }

// subtreeBounds gives the half-open path range that covers everything under dir.
// '\' (0x5C) is followed by ']' (0x5D), so every path starting with dir+`\`
// sorts between the two bounds, whatever the case of the letters.
func subtreeBounds(dir string) (lo, hi string) {
	d := strings.TrimRight(dir, `\/`)
	return d + `\`, d + `]`
}

// DeleteTree removes a node and everything below it. It follows the
// parent-hash links, so it uses indexes only (no table scan).
func (s *Store) DeleteTree(path string) (int64, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	path = filepath.Clean(path)
	res, err := s.DB.Exec(`
		WITH RECURSIVE sub(h) AS (
			SELECT @h
			UNION
			SELECT n.h FROM node n JOIN sub ON n.ph = sub.h WHERE n.kind = 1 AND n.h IS NOT NULL
		)
		DELETE FROM node WHERE ph IN (SELECT h FROM sub) OR (ph = @ph AND name = @name)`,
		sql.Named("h", HashPath(path)), sql.Named("ph", HashPath(filepath.Dir(path))), sql.Named("name", filepath.Base(path)))
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// DeleteStale removes everything under root that was not seen in scan generation gen.
func (s *Store) DeleteStale(root string, gen int64) (int64, error) {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	lo, hi := subtreeBounds(root)
	r, err := s.DB.Exec(`DELETE FROM node WHERE gen < ? AND (path = ? OR (path > ? AND path < ?))`, gen, strings.TrimRight(root, `\/`), lo, hi)
	if err != nil {
		return 0, err
	}
	n, _ := r.RowsAffected()
	return n, nil
}

// DeleteOutside removes everything that is not under any of the given roots.
func (s *Store) DeleteOutside(roots []string) (int64, error) {
	if len(roots) == 0 {
		return 0, nil
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	var conds []string
	var args []any
	for _, r := range roots {
		lo, hi := subtreeBounds(r)
		conds = append(conds, `(path = ? OR (path > ? AND path < ?))`)
		args = append(args, strings.TrimRight(r, `\/`), lo, hi)
	}
	res, err := s.DB.Exec(`DELETE FROM node WHERE NOT (`+strings.Join(conds, " OR ")+`)`, args...)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// ---- reading ----

// Has reports whether a path is in the index.
func (s *Store) Has(path string) bool {
	var one int
	path = filepath.Clean(path)
	return s.DB.QueryRow(`SELECT 1 FROM node WHERE ph=? AND name=?`, HashPath(filepath.Dir(path)), filepath.Base(path)).Scan(&one) == nil
}

// Counts holds index totals.
type Counts struct{ Files, Dirs, Links int64 }

func (c Counts) Total() int64 { return c.Files + c.Dirs + c.Links }

func (s *Store) Counts() (Counts, error) {
	var c Counts
	rows, err := s.DB.Query(`SELECT kind, COUNT(*) FROM node GROUP BY kind`)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var k int
		var n int64
		if err := rows.Scan(&k, &n); err != nil {
			return c, err
		}
		switch k {
		case KindDir:
			c.Dirs = n
		case KindLink:
			c.Links = n
		default:
			c.Files = n
		}
	}
	return c, rows.Err()
}

// FileSize is the size of the database file plus its write-ahead log.
func (s *Store) FileSize() int64 {
	var total int64
	for _, suffix := range []string{"", "-wal"} {
		if fi, err := os.Stat(s.path + suffix); err == nil {
			total += fi.Size()
		}
	}
	return total
}

// Checkpoint folds the write-ahead log back into the main file.
func (s *Store) Checkpoint() error {
	_, err := s.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
	return err
}

// Rebuild drops all indexed data (used when the index is corrupt or reset).
func (s *Store) Reset() error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	if _, err := s.DB.Exec(`DELETE FROM node`); err != nil {
		return err
	}
	_, err := s.DB.Exec(`INSERT INTO node_fts(node_fts) VALUES('rebuild')`)
	return err
}

// Depth counts path separators; used for ranking shallower paths first.
func Depth(path string) int { return strings.Count(path, `\`) }
