package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/store"
)

// projectFixture builds a small real tree on disk and indexes it, folders included.
func projectFixture(t *testing.T) (*store.Store, string) {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	files := map[string]string{
		`billing\go.mod`:           "module billing",
		`billing\main.go`:          "package main",
		`billing\README.md`:        "# Billing\n\nInvoices for small shops.\n",
		`billing\web\package.json`: "{}",
		`billing\web\app.tsx`:      "x",
		`billing\docs\notes.txt`:   "x",
		`engine\Cargo.toml`:        "[package]",
		`engine\src\lib.rs`:        "x",
	}
	now := time.Now().Unix()
	w := st.NewWriter()
	seen := map[string]bool{}
	addDir := func(p string) {
		if seen[p] {
			return
		}
		seen[p] = true
		w.Upsert(store.Node{Path: p, Name: filepath.Base(p), Kind: store.KindDir, Modified: now, Depth: store.Depth(p), Gen: 1})
	}
	for rel, content := range files {
		p := filepath.Join(root, rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(content), 0o644)
		for d := filepath.Dir(p); len(d) > len(root); d = filepath.Dir(d) {
			addDir(d)
		}
		w.Upsert(store.Node{Path: p, Name: filepath.Base(p), Ext: strings.TrimPrefix(filepath.Ext(p), "."),
			Size: int64(len(content)), Modified: now, Depth: store.Depth(p), Gen: 1})
	}
	w.Close()
	st.SetMeta("last_scan_at", "1700000000")
	return st, root
}

func TestProjectsToolListsAndFilters(t *testing.T) {
	st, root := projectFixture(t)
	now := time.Now()
	all := Projects(st, NewProjectCache(), ProjectsArgs{}, now)
	if !strings.Contains(all, filepath.Join(root, "billing")) || !strings.Contains(all, filepath.Join(root, "engine")) {
		t.Errorf("top-level projects missing:\n%s", all)
	}
	if strings.Contains(all, `billing\web |`) {
		t.Errorf("a nested project should be hidden by default:\n%s", all)
	}
	if !strings.Contains(all, "1 nested projects hidden") || !strings.Contains(all, "indexed_at:") {
		t.Errorf("missing hidden-count note or freshness stamp:\n%s", all)
	}
	rust := Projects(st, NewProjectCache(), ProjectsArgs{Language: "rust"}, now)
	if !strings.Contains(rust, "engine") || strings.Contains(rust, "billing") {
		t.Errorf("language filter:\n%s", rust)
	}
	nested := Projects(st, NewProjectCache(), ProjectsArgs{Type: "node"}, now)
	if !strings.Contains(nested, `billing\web`) {
		t.Errorf("a type filter should include nested projects:\n%s", nested)
	}
	if got := Projects(st, NewProjectCache(), ProjectsArgs{Name: "zzz"}, now); !strings.HasPrefix(got, "No projects match") {
		t.Errorf("no-match text: %s", got)
	}
}

func TestProjectOfAndReadme(t *testing.T) {
	st, root := projectFixture(t)
	now := time.Now()
	got := ProjectOf(st, NewProjectCache(), ProjectOfArgs{Path: filepath.Join(root, `billing\web\app.tsx`)}, now)
	if !strings.HasPrefix(got, filepath.Join(root, `billing\web`)) {
		t.Errorf("innermost project expected:\n%s", got)
	}
	got = ProjectOf(st, NewProjectCache(), ProjectOfArgs{Path: filepath.Join(root, `billing\main.go`)}, now)
	if !strings.Contains(got, "about: Billing: Invoices for small shops.") {
		t.Errorf("readme excerpt missing:\n%s", got)
	}
	t.Setenv("AIDRIVE_NO_README", "1")
	got = ProjectOf(st, NewProjectCache(), ProjectOfArgs{Path: filepath.Join(root, `billing\main.go`)}, now)
	if strings.Contains(got, "about:") {
		t.Errorf("readme must be skipped when opted out:\n%s", got)
	}
	if got := ProjectOf(st, NewProjectCache(), ProjectOfArgs{Path: filepath.Join(root, "nope.txt")}, now); !strings.Contains(got, "does not exist") {
		t.Errorf("missing path: %s", got)
	}
}

func TestOverviewStaysSmallAndPointsAtKeyFiles(t *testing.T) {
	st, root := projectFixture(t)
	got := Overview(st, OverviewArgs{Path: filepath.Join(root, "billing")}, time.Now())
	for _, want := range []string{`web\ (`, `docs\ (`, "go.mod", "key files:", "README.md"} {
		if !strings.Contains(got, want) {
			t.Errorf("overview lacks %q:\n%s", want, got)
		}
	}
	if len(got) > 4200 {
		t.Errorf("overview is %d characters; the cap is about 1,000 tokens", len(got))
	}
	deep := Overview(st, OverviewArgs{Path: filepath.Join(root, "billing"), Depth: 2}, time.Now())
	if !strings.Contains(deep, `web\package.json`) {
		t.Errorf("depth 2 should show nested files:\n%s", deep)
	}
	if got := Overview(st, OverviewArgs{Path: filepath.Join(root, "nope")}, time.Now()); !strings.Contains(got, "not an existing folder") {
		t.Errorf("missing folder: %s", got)
	}
}

func TestRecentListsProjectsNewestFirst(t *testing.T) {
	st, root := projectFixture(t)
	got := Recent(st, NewProjectCache(), RecentArgs{Days: 7}, time.Now())
	if !strings.Contains(got, "project: "+filepath.Join(root, "billing")) {
		t.Errorf("recent:\n%s", got)
	}
	if got := Recent(st, NewProjectCache(), RecentArgs{Days: 7}, time.Now().AddDate(1, 0, 0)); !strings.HasPrefix(got, "Nothing changed") {
		t.Errorf("a year later nothing is recent: %s", got)
	}
}
