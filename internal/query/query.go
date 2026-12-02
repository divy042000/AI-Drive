// Package query searches the index.
package query

import (
	"database/sql"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/divy042000/AI-Drive/internal/store"
)

// Query is a search request.
type Query struct {
	Text          string // words to look for in names; may be empty when filters are given
	Kind          string // "", "file", "dir"
	Ext           string // extension without the dot
	Under         string // only inside this folder
	ModifiedAfter int64  // unix seconds; 0 = no limit
	Limit         int    // default 20, max 200
	Offset        int    // pagination: number of ranked rows already consumed
	NoCheck       bool   // skip the "does it still exist" check (benchmarks on synthetic data only)
}

// Page is one page of results.
type Page struct {
	Items      []store.Node
	ItemNext   []int // ItemNext[i] is the Offset that resumes right after Items[i]
	NextOffset int   // pass as Offset to get the next page
	More       bool  // true if there may be more
	Stale      []string
}

const (
	poolFactor = 3
	// maxCandidates bounds the work for a very common word. A word that matches
	// more names than this is ranked among its most recently added matches;
	// rarer words are always ranked in full.
	maxCandidates = 4000
	// scanWindow bounds queries that have no word of three or more letters to
	// use the name index with: they look at the newest entries only.
	scanWindow = 200000
)

// Find runs a search. Results whose path no longer exists on disk are dropped
// and reported in Page.Stale (so the indexer can delete them).
func Find(db *sql.DB, q Query, now time.Time) (Page, error) {
	if q.Limit <= 0 {
		q.Limit = 20
	}
	if q.Limit > 200 {
		q.Limit = 200
	}
	if q.Offset < 0 {
		q.Offset = 0
	}
	tokens := tokenize(q.Text)
	page, err := run(db, q, tokens, false, now)
	if err != nil {
		return page, err
	}
	// Nothing matched all the words: fall back to matching any of them.
	if len(page.Items) == 0 && q.Offset == 0 && len(tokens) > 1 {
		return run(db, q, tokens, true, now)
	}
	return page, nil
}

func run(db *sql.DB, q Query, tokens []string, anyWord bool, now time.Time) (Page, error) {
	var args []any
	add := func(name string, v any) string {
		args = append(args, sql.Named(name, v))
		return "@" + name
	}

	var long, short []string
	for _, t := range tokens {
		if len([]rune(t)) >= 3 {
			long = append(long, t)
		} else {
			short = append(short, t)
		}
	}

	// Parameters are registered once and the conditions are written for a table alias.
	var shortNames []string
	if !anyWord || len(long) == 0 {
		for i, t := range short {
			shortNames = append(shortNames, add("s"+string(rune('a'+i)), "%"+likeEscape(t)+"%"))
		}
	}
	var extName, loName, hiName, afterName string
	if q.Ext != "" {
		extName = add("ext", strings.ToLower(strings.TrimPrefix(q.Ext, ".")))
	}
	if q.Under != "" {
		d := strings.TrimRight(q.Under, `\/`)
		loName, hiName = add("lo", d+`\`), add("hi", d+`]`)
	}
	if q.ModifiedAfter > 0 {
		afterName = add("after", q.ModifiedAfter)
	}
	conds := func(a string) []string {
		var w []string
		for _, s := range shortNames {
			w = append(w, a+`.name LIKE `+s+` ESCAPE '\'`)
		}
		switch q.Kind {
		case "file":
			w = append(w, a+`.kind = 0`)
		case "dir", "folder":
			w = append(w, a+`.kind = 1`)
		}
		if extName != "" {
			w = append(w, a+`.ext = `+extName)
		}
		if loName != "" {
			w = append(w, `(`+a+`.path > `+loName+` AND `+a+`.path < `+hiName+`)`)
		}
		if afterName != "" {
			w = append(w, a+`.modified >= `+afterName)
		}
		return w
	}

	var where []string
	if len(long) > 0 {
		// Word search: the trigram index finds the candidates, newest first,
		// capped, with the filters applied while collecting them.
		var parts []string
		for _, t := range long {
			parts = append(parts, `"`+strings.ReplaceAll(t, `"`, `""`)+`"`)
		}
		op := " AND "
		if anyWord {
			op = " OR "
		}
		inner := `SELECT node_fts.rowid FROM node_fts`
		fl := conds("nn")
		if len(fl) > 0 {
			inner += ` JOIN node nn ON nn.id = node_fts.rowid`
		}
		inner += ` WHERE node_fts MATCH ` + add("fts", strings.Join(parts, op))
		if len(fl) > 0 {
			inner += ` AND ` + strings.Join(fl, " AND ")
		}
		inner += ` ORDER BY node_fts.rowid DESC LIMIT ` + add("cand", maxCandidates)
		where = append(where, `n.id IN (`+inner+`)`)
	} else {
		where = conds("n")
		if len(where) > 0 { // text-less or short-word search: look at the newest entries
			where = append(where, `n.id > (SELECT COALESCE(MAX(id),0) FROM node) - `+add("window", scanWindow))
		}
	}

	full := strings.TrimSpace(q.Text)
	tier := `2`
	if full != "" {
		tier = `CASE WHEN n.name = ` + add("exact", full) + ` COLLATE NOCASE THEN 0
			WHEN n.name LIKE ` + add("prefix", likeEscape(full)+"%") + ` ESCAPE '\' THEN 1 ELSE 2 END`
	}
	recent := add("recent", now.AddDate(0, 0, -30).Unix())
	year := add("year", now.AddDate(-1, 0, 0).Unix())

	sqlText := `SELECT n.path, n.name, n.ext, n.kind, n.size, n.created, n.modified, n.depth, ` + tier + ` AS tier
		FROM node n`
	if len(where) > 0 {
		sqlText += ` WHERE ` + strings.Join(where, " AND ")
	}
	sqlText += ` ORDER BY tier,
		CASE WHEN n.modified >= ` + recent + ` THEN 0 WHEN n.modified >= ` + year + ` THEN 1 ELSE 2 END,
		n.depth, n.modified DESC
		LIMIT ` + add("limit", q.Limit*poolFactor) + ` OFFSET ` + add("offset", q.Offset)

	rows, err := db.Query(sqlText, args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()

	var page Page
	consumed := 0
	fetched := 0
	for rows.Next() {
		var n store.Node
		var tierVal int
		if err := rows.Scan(&n.Path, &n.Name, &n.Ext, &n.Kind, &n.Size, &n.Created, &n.Modified, &n.Depth, &tierVal); err != nil {
			return page, err
		}
		fetched++
		if len(page.Items) >= q.Limit {
			page.More = true
			break
		}
		consumed++
		if !q.NoCheck {
			if _, err := os.Lstat(n.Path); err != nil {
				page.Stale = append(page.Stale, n.Path)
				continue
			}
		}
		page.Items = append(page.Items, n)
		page.ItemNext = append(page.ItemNext, q.Offset+consumed)
	}
	if err := rows.Err(); err != nil {
		return page, err
	}
	if fetched == q.Limit*poolFactor && !page.More {
		page.More = true
	}
	page.NextOffset = q.Offset + consumed
	return page, nil
}

// tokenize splits text into lower-case words on anything that is not a letter or digit.
func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
