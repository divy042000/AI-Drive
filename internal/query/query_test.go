package query

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/store"
)

// fixture creates real files (the search checks existence) and indexes them.
type fixture struct {
	st   *store.Store
	root string
	now  time.Time
}

func newFixture(t *testing.T, files map[string]time.Time) *fixture {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	w := st.NewWriter()
	for rel, mod := range files {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
		ext := ""
		if e := filepath.Ext(p); e != "" {
			ext = e[1:]
		}
		w.Upsert(store.Node{Path: p, Name: filepath.Base(p), Ext: ext, Size: 1, Modified: mod.Unix(), Depth: store.Depth(p), Gen: 1})
	}
	w.Close()
	return &fixture{st: st, root: root, now: time.Now()}
}

func (f *fixture) find(t *testing.T, q Query) Page {
	t.Helper()
	p, err := Find(f.st.DB, q, f.now)
	if err != nil {
		t.Fatalf("find %+v: %v", q, err)
	}
	return p
}

func names(p Page) []string {
	var out []string
	for _, n := range p.Items {
		out = append(out, n.Name)
	}
	return out
}

func TestRankingExactThenPrefixThenSubstring(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{
		`a\my-report-final.docx`: now,
		`a\report.docx`:          now.AddDate(-2, 0, 0), // exact-ish name but old
		`a\report`:               now.AddDate(-2, 0, 0),
		`a\reports-2024.xlsx`:    now,
		`a\unrelated.txt`:        now,
	})
	got := names(f.find(t, Query{Text: "report"}))
	if len(got) != 4 {
		t.Fatalf("got %v", got)
	}
	if got[0] != "report" {
		t.Errorf("exact name should rank first, got %v", got)
	}
	if got[1] != "reports-2024.xlsx" && got[1] != "report.docx" {
		t.Errorf("prefix matches should rank second, got %v", got)
	}
	if got[3] != "my-report-final.docx" {
		t.Errorf("plain substring should rank last, got %v", got)
	}
}

func TestSubstringCaseInsensitive(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{`x\BTEP_Final_Report.PDF`: now})
	for _, q := range []string{"btep", "final", "REPORT", "tep_fin", "btep report"} {
		if len(f.find(t, Query{Text: q}).Items) != 1 {
			t.Errorf("query %q should find the file", q)
		}
	}
}

func TestFilters(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{
		`p1\invoice.pdf`:    now,
		`p1\invoice.docx`:   now,
		`p2\invoice.pdf`:    now.AddDate(0, -3, 0),
		`p2\notes-invoice`: now,
	})
	if got := names(f.find(t, Query{Text: "invoice", Ext: "pdf"})); len(got) != 2 {
		t.Errorf("ext filter: %v", got)
	}
	if got := f.find(t, Query{Text: "invoice", Under: filepath.Join(f.root, "p1")}); len(got.Items) != 2 {
		t.Errorf("under filter: %v", names(got))
	}
	if got := f.find(t, Query{Text: "invoice", ModifiedAfter: now.AddDate(0, -1, 0).Unix()}); len(got.Items) != 3 {
		t.Errorf("modified filter: %v", names(got))
	}
	if got := f.find(t, Query{Ext: "pdf"}); len(got.Items) != 2 { // filters with no text
		t.Errorf("filter-only query: %v", names(got))
	}
}

func TestShortQueryUsesLike(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{`a\go.mod`: now, `a\readme.md`: now})
	if got := names(f.find(t, Query{Text: "go"})); len(got) != 1 || got[0] != "go.mod" {
		t.Errorf("short query: %v", got)
	}
}

func TestLikeWildcardsAreLiteral(t *testing.T) {
	now := time.Now()
	// The look-alike is newer and so would win the tie-break if "%" and "_"
	// acted as wildcards in the prefix test; the literal match must come first.
	f := newFixture(t, map[string]time.Time{`a\100%_done.txt`: now.AddDate(0, 0, -5), `a\100xdone.txt`: now})
	got := names(f.find(t, Query{Text: "100%_done"}))
	if len(got) == 0 || got[0] != "100%_done.txt" {
		t.Errorf("percent and underscore must be literal: %v", got)
	}
}

func TestFTSInjectionIsHarmless(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{`a\file.txt`: now})
	for _, q := range []string{`"`, `file" OR "x`, `a*`, `NEAR(`, `)(`, `' OR 1=1 --`} {
		if _, err := Find(f.st.DB, Query{Text: q}, now); err != nil {
			t.Errorf("query %q caused an error: %v", q, err)
		}
	}
}

func TestStaleResultsAreDroppedAndReported(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{`a\keep.txt`: now, `a\gone.txt`: now})
	os.Remove(filepath.Join(f.root, "a", "gone.txt"))
	p := f.find(t, Query{Text: ".txt"})
	if len(p.Items) != 1 || p.Items[0].Name != "keep.txt" {
		t.Errorf("items: %v", names(p))
	}
	if len(p.Stale) != 1 {
		t.Errorf("stale: %v", p.Stale)
	}
}

func TestPagination(t *testing.T) {
	now := time.Now()
	files := map[string]time.Time{}
	for i := 0; i < 25; i++ {
		files[filepath.Join("d", "item"+string(rune('a'+i))+".txt")] = now.Add(-time.Duration(i) * time.Minute)
	}
	f := newFixture(t, files)
	seen := map[string]bool{}
	offset := 0
	for pages := 0; pages < 10; pages++ {
		p := f.find(t, Query{Text: "item", Limit: 10, Offset: offset})
		for _, n := range p.Items {
			if seen[n.Path] {
				t.Fatalf("duplicate across pages: %s", n.Path)
			}
			seen[n.Path] = true
		}
		if !p.More {
			break
		}
		offset = p.NextOffset
	}
	if len(seen) != 25 {
		t.Errorf("paging returned %d of 25 items", len(seen))
	}
}

func TestFallbackToAnyWord(t *testing.T) {
	now := time.Now()
	f := newFixture(t, map[string]time.Time{`a\budget-2025.xlsx`: now})
	if got := f.find(t, Query{Text: "budget plan"}); len(got.Items) != 1 {
		t.Errorf("no file has both words, so the search should fall back to either word: %v", names(got))
	}
}

// A word that matches far more names than the candidate cap must still give
// useful, stable, non-repeating results (the newest matches), and quickly.
func TestVeryCommonWordIsBoundedAndPaginates(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	w := st.NewWriter()
	total := maxCandidates + 3000
	for i := 0; i < total; i++ {
		p := filepath.Join(`C:\fake`, "d"+string(rune('a'+i%20)), "common-"+itoa(i)+".txt")
		w.Upsert(store.Node{Path: p, Name: filepath.Base(p), Ext: "txt", Size: 1, Modified: now.Unix() - int64(total-i), Depth: store.Depth(p), Gen: 1})
	}
	w.Close()

	start := time.Now()
	p, err := Find(st.DB, Query{Text: "common", Limit: 20, NoCheck: true}, now)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("a very common word took %s", took)
	}
	if len(p.Items) != 20 || !p.More {
		t.Fatalf("got %d items, more=%v", len(p.Items), p.More)
	}
	// The newest entries (highest numbers, latest modified) must be the ones ranked.
	if p.Items[0].Modified < now.Unix()-int64(maxCandidates) {
		t.Errorf("first result is not among the newest matches: %+v", p.Items[0])
	}
	seen := map[string]bool{}
	off := 0
	for i := 0; i < 400 && off >= 0; i++ {
		pg, _ := Find(st.DB, Query{Text: "common", Limit: 200, Offset: off, NoCheck: true}, now)
		for _, n := range pg.Items {
			if seen[n.Path] {
				t.Fatalf("duplicate across pages: %s", n.Path)
			}
			seen[n.Path] = true
		}
		if !pg.More {
			break
		}
		off = pg.NextOffset
	}
	if len(seen) != maxCandidates {
		t.Errorf("paging reached %d results, want exactly the %d candidates", len(seen), maxCandidates)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

func TestEmptyQueryReturnsNothingBroken(t *testing.T) {
	f := newFixture(t, map[string]time.Time{`a\x.txt`: time.Now()})
	if _, err := Find(f.st.DB, Query{}, time.Now()); err != nil {
		t.Errorf("empty query: %v", err)
	}
}

// A search with only filters must see the oldest entries too, not just the newest ones.
func TestFilterOnlySearchFindsOldestEntries(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	now := time.Now()
	old := now.AddDate(-3, 0, 0).Unix()
	w := st.NewWriter()
	put := func(path, ext string, mod int64) {
		w.Upsert(store.Node{Path: path, Name: filepath.Base(path), Ext: ext, Size: 1, Modified: mod, Depth: store.Depth(path), Gen: 1})
	}
	put(`C:\old\budget.xlsx`, "xlsx", old) // inserted first, so it has the lowest id
	for i := 0; i < 3000; i++ {
		put(`C:\new\file`+strconvI(i)+`.txt`, "txt", now.Unix())
	}
	w.Close()

	page, err := Find(st.DB, Query{Ext: "xlsx", NoCheck: true, Limit: 5}, now)
	if err != nil || len(page.Items) != 1 || page.Items[0].Name != "budget.xlsx" {
		t.Fatalf("ext-only: %v %+v", err, names(page))
	}
	page, _ = Find(st.DB, Query{Under: `C:\old`, NoCheck: true, Limit: 5}, now)
	if len(page.Items) != 1 {
		t.Errorf("under-only: %v", names(page))
	}
	page, _ = Find(st.DB, Query{Text: "xl", NoCheck: true, Limit: 5}, now) // a short word has no trigram
	if len(page.Items) != 1 {
		t.Errorf("short word: %v", names(page))
	}
	page, _ = Find(st.DB, Query{Ext: "xlsx", ModifiedAfter: now.AddDate(-1, 0, 0).Unix(), NoCheck: true}, now)
	if len(page.Items) != 0 {
		t.Errorf("a date filter must still exclude old files: %v", names(page))
	}
}

func strconvI(i int) string { return strconv.Itoa(i) }
