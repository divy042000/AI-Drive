package learn

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/divy042000/AI-Drive/internal/projects"
	"github.com/divy042000/AI-Drive/internal/store"
)

// Engine finds items related to a path from three kinds of evidence:
//
//	co_accessed     opened in the same stretch of work (needs the access history)
//	name_link       a similar name elsewhere (needs only the index)
//	sibling_cluster same folder, same type, changed around the same time (needs only the index)
type Engine struct {
	H   *DB     // access history; may be nil (then only name and sibling evidence is used)
	Idx *sql.DB // the file index; may be nil (then only co-access evidence is used)

	// Weights of the three kinds of evidence. Zero values mean the defaults (1, 0.15, 0.3);
	// set a weight to a negative number to switch that kind off.
	WCo, WName, WSib float64

	CheckExists bool // drop results that no longer exist on disk

	// SkipEpisode leaves one episode out of the co-access evidence (used by the evaluation).
	SkipEpisode string
}

// Rel is one related item.
type Rel struct {
	Path    string
	Score   float64
	Reasons []string
	Co      int   // number of shared episodes
	Last    int64 // when they were last used together
}

func (e *Engine) weights() (co, name, sib float64) {
	co, name, sib = e.WCo, e.WName, e.WSib
	if co == 0 {
		co = 1
	}
	if name == 0 {
		name = 0.15
	}
	if sib == 0 {
		sib = 0.3
	}
	return max(co, 0), max(name, 0), max(sib, 0)
}

type cand struct {
	co      float64
	coN     int
	last    int64
	nameJ   float64
	shared  []string
	sib     float64
	sibNote string
}

// stopTokens are name parts that say nothing about what a file is about.
var stopTokens = map[string]bool{
	"main": true, "index": true, "test": true, "tests": true, "readme": true, "license": true,
	"config": true, "package": true, "lock": true, "init": true, "util": true, "utils": true,
	"types": true, "type": true, "spec": true, "setup": true, "app": true, "the": true, "and": true,
	"copy": true, "final": true, "new": true, "old": true, "draft": true,
}

// Tokens splits a file name into lower-case words (also at camelCase and digit boundaries) and
// drops the extension, numbers and words that say nothing.
func Tokens(name string) []string {
	stem := strings.TrimSuffix(name, filepath.Ext(name))
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	prev := rune(0)
	for _, r := range stem {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			flush()
			cur = append(cur, r)
		default:
			cur = append(cur, r)
		}
		prev = r
	}
	flush()
	var out []string
	seen := map[string]bool{}
	for _, w := range words {
		if len(w) < 3 || stopTokens[w] || seen[w] || strings.Trim(w, "0123456789") == "" {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	return out
}

func jaccard(a, b []string) (float64, []string) {
	set := map[string]bool{}
	for _, x := range a {
		set[x] = true
	}
	var shared []string
	for _, y := range b {
		if set[y] {
			shared = append(shared, y)
		}
	}
	union := len(a) + len(b) - len(shared)
	if union == 0 {
		return 0, nil
	}
	return float64(len(shared)) / float64(union), shared
}

// Related returns up to limit items related to path (a file, or a folder or project).
func (e *Engine) Related(path string, limit int, now time.Time) ([]Rel, error) {
	isDir := false
	if fi, err := os.Stat(filepath.Clean(path)); err == nil && fi.IsDir() {
		isDir = true
	}
	return e.related(path, isDir, limit, now)
}

func (e *Engine) related(path string, isDir bool, limit int, now time.Time) ([]Rel, error) {
	if limit <= 0 {
		limit = 5
	}
	path = filepath.Clean(path)
	cands := map[string]*cand{}
	get := func(p string) *cand {
		k := strings.ToLower(p)
		c := cands[k]
		if c == nil {
			c = &cand{}
			cands[k] = c
		}
		return c
	}
	paths := map[string]string{} // lower-case -> original spelling
	note := func(p string) string {
		k := strings.ToLower(p)
		if _, ok := paths[k]; !ok {
			paths[k] = p
		}
		return k
	}

	wCo, wName, wSib := e.weights()
	if e.H != nil && wCo > 0 {
		if err := e.coAccessed(path, isDir, now, func(p string, w float64, ts int64) {
			c := get(note(p))
			c.co += w
			c.coN++
			if ts > c.last {
				c.last = ts
			}
		}); err != nil {
			return nil, err
		}
	}
	if e.Idx != nil && !isDir {
		if wName > 0 {
			e.nameLinks(path, func(p string, j float64, shared []string) {
				c := get(note(p))
				if j > c.nameJ {
					c.nameJ, c.shared = j, shared
				}
			})
		}
		if wSib > 0 {
			e.siblings(path, func(p string, s float64) {
				c := get(note(p))
				if s > c.sib {
					c.sib = s
				}
			})
		}
	}

	self := strings.ToLower(path)
	var out []Rel
	for k, c := range cands {
		p := paths[k]
		if k == self || (isDir && underFolder(k, self)) {
			continue
		}
		score := wCo*(1-math.Exp(-c.co)) + wName*c.nameJ + wSib*c.sib
		if score <= 0 {
			continue
		}
		if e.CheckExists {
			if _, err := os.Lstat(p); err != nil {
				continue
			}
		}
		r := Rel{Path: p, Score: score, Co: c.coN, Last: c.last}
		if c.coN > 0 {
			when := ""
			if c.last > 0 {
				when = " (last " + time.Unix(c.last, 0).Format("2006-01-02") + ")"
			}
			r.Reasons = append(r.Reasons, fmt.Sprintf("opened together in %d session%s%s", c.coN, plural(c.coN), when))
		}
		if c.nameJ > 0 {
			shared := c.shared
			if len(shared) > 2 {
				shared = shared[:2]
			}
			r.Reasons = append(r.Reasons, fmt.Sprintf("similar name (shares %q)", strings.Join(shared, " ")))
		}
		if c.sib > 0 {
			r.Reasons = append(r.Reasons, "same folder and type, changed around the same time")
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Path < out[j].Path
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func underFolder(lowerPath, lowerFolder string) bool {
	return lowerPath == lowerFolder || strings.HasPrefix(lowerPath, lowerFolder+`\`)
}

// coAccessed reports every other path that shares an episode with path (or, for a folder,
// with anything inside it), weighted by how recent the episode is and how few files it touched.
func (e *Engine) coAccessed(path string, isDir bool, now time.Time, emit func(p string, w float64, ts int64)) error {
	var rows *sql.Rows
	var err error
	if isDir {
		rows, err = e.H.SQL.Query(`SELECT episode, MAX(ts) FROM access WHERE path > ? AND path < ? GROUP BY episode`, path+`\`, path+`]`)
	} else {
		rows, err = e.H.SQL.Query(`SELECT episode, MAX(ts) FROM access WHERE path = ? GROUP BY episode`, path)
	}
	if err != nil {
		return err
	}
	type ep struct {
		id string
		ts int64
	}
	var eps []ep
	for rows.Next() {
		var x ep
		if rows.Scan(&x.id, &x.ts) == nil {
			eps = append(eps, x)
		}
	}
	rows.Close()
	self := strings.ToLower(path)
	for _, x := range eps {
		if x.id == e.SkipEpisode {
			continue
		}
		prow, err := e.H.SQL.Query(`SELECT DISTINCT path FROM access WHERE episode = ?`, x.id)
		if err != nil {
			return err
		}
		var members []string
		for prow.Next() {
			var p string
			if prow.Scan(&p) == nil {
				members = append(members, p)
			}
		}
		prow.Close()
		// A big session says little about any two of its files, so it counts for less.
		w := decay(now.Unix()-x.ts, 60) / math.Log2(2+float64(len(members)))
		for _, p := range members {
			lp := strings.ToLower(p)
			if lp == self || (isDir && underFolder(lp, self)) {
				continue
			}
			emit(p, w, x.ts)
		}
	}
	return nil
}

// nameLinks finds files elsewhere whose names share meaningful words with path's name.
func (e *Engine) nameLinks(path string, emit func(p string, j float64, shared []string)) {
	toks := Tokens(filepath.Base(path))
	if len(toks) == 0 {
		return
	}
	probe := append([]string(nil), toks...)
	sort.Slice(probe, func(i, j int) bool { return len(probe[i]) > len(probe[j]) })
	if len(probe) > 3 {
		probe = probe[:3]
	}
	seen := map[string]bool{}
	for _, t := range probe {
		if len(t) < 4 {
			continue
		}
		rows, err := e.Idx.Query(`SELECT n.path, n.name FROM node_fts f JOIN node n ON n.id = f.rowid
			WHERE node_fts MATCH ? AND n.kind = 0 LIMIT 300`, `"`+strings.ReplaceAll(t, `"`, ``)+`"`)
		if err != nil {
			continue
		}
		for rows.Next() {
			var p, name string
			if rows.Scan(&p, &name) != nil || seen[strings.ToLower(p)] || strings.EqualFold(p, path) {
				continue
			}
			seen[strings.ToLower(p)] = true
			j, shared := jaccard(toks, Tokens(name))
			if len(shared) == 0 || j < 0.5 {
				continue
			}
			emit(p, j, shared)
		}
		rows.Close()
	}
}

// siblings finds files in the same folder with the same extension changed within a day.
func (e *Engine) siblings(path string, emit func(p string, s float64)) {
	dir, name := filepath.Dir(path), filepath.Base(path)
	var ext string
	var mod int64
	if err := e.Idx.QueryRow(`SELECT ext, modified FROM node WHERE ph = ? AND name = ? AND kind = 0`, store.HashPath(dir), name).Scan(&ext, &mod); err != nil {
		return
	}
	rows, err := e.Idx.Query(`SELECT path, modified FROM node WHERE ph = ? AND ext = ? AND kind = 0 AND name <> ? AND ABS(modified - ?) <= 86400 LIMIT 60`,
		store.HashPath(dir), ext, name, mod)
	if err != nil {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var m int64
		if rows.Scan(&p, &m) == nil {
			dt := math.Abs(float64(m - mod))
			emit(p, 0.5+0.5*(1-dt/86400))
		}
	}
}

// Groups returns the related projects of a folder: the places it is used together with,
// each shown as its project (or its parent folder when it is in no project).
func (e *Engine) Groups(path string, limit int, now time.Time) ([]Rel, error) {
	rels, err := (&Engine{H: e.H, WName: -1, WSib: -1}).related(path, true, 2000, now)
	if err != nil {
		return nil, err
	}
	var ps []*projects.Project
	if e.Idx != nil {
		ps, _ = projects.Scan(e.Idx)
	}
	type g struct {
		score float64
		n     int
		last  int64
	}
	groups := map[string]*g{}
	names := map[string]string{}
	for _, r := range rels {
		key := filepath.Dir(r.Path)
		if p := projects.Of(ps, r.Path); p != nil {
			key = p.Path
		}
		lk := strings.ToLower(key)
		if underFolder(strings.ToLower(filepath.Clean(path)), lk) { // the folder itself, or a place that contains it
			continue
		}
		names[lk] = key
		x := groups[lk]
		if x == nil {
			x = &g{}
			groups[lk] = x
		}
		x.score += r.Score
		if r.Co > x.n {
			x.n = r.Co
		}
		if r.Last > x.last {
			x.last = r.Last
		}
	}
	var out []Rel
	for lk, x := range groups {
		out = append(out, Rel{Path: names[lk], Score: x.score, Co: x.n, Last: x.last,
			Reasons: []string{fmt.Sprintf("used in the same session in up to %d session%s (last %s)", x.n, plural(x.n), time.Unix(x.last, 0).Format("2006-01-02"))}})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Path < out[j].Path
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// Suggest returns related items for a file (kind "files") or for a folder or project (kind "folders").
func (e *Engine) Suggest(path string, limit int, now time.Time) (rels []Rel, kind string, err error) {
	if fi, serr := os.Stat(filepath.Clean(path)); serr == nil && fi.IsDir() {
		rels, err = e.Groups(path, limit, now)
		return rels, "folders", err
	}
	rels, err = e.Related(path, limit, now)
	return rels, "files", err
}
