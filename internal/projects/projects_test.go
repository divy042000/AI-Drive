package projects

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/divy042000/AI-Drive/internal/store"
)

type tree struct {
	t *testing.T
	w *store.Writer
	n int64
}

func (tr *tree) add(path string, kind int, mod int64) {
	tr.t.Helper()
	name := filepath.Base(path)
	ext := ""
	if kind == store.KindFile {
		ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	}
	err := tr.w.Upsert(store.Node{Path: path, Name: name, Ext: ext, Kind: kind, Size: 100,
		Modified: mod, Depth: store.Depth(path), Gen: 1})
	if err != nil {
		tr.t.Fatal(err)
	}
}

func (tr *tree) file(p string, mod int64) { tr.add(p, store.KindFile, mod) }
func (tr *tree) dir(p string)             { tr.add(p, store.KindDir, 0) }

func build(t *testing.T) []*Project {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	tr := &tree{t: t, w: st.NewWriter()}

	// A Go project with a nested Node web app, as in a monorepo.
	tr.dir(`C:\u\billing`)
	tr.dir(`C:\u\billing\.git`)
	tr.file(`C:\u\billing\go.mod`, 500)
	tr.file(`C:\u\billing\main.go`, 600)
	tr.file(`C:\u\billing\util.go`, 600)
	tr.dir(`C:\u\billing\web`)
	tr.file(`C:\u\billing\web\package.json`, 900)
	tr.file(`C:\u\billing\web\app.tsx`, 900)
	tr.dir(`C:\u\billing\node_modules`)
	tr.file(`C:\u\billing\node_modules\left-pad\package.json`, 1)
	// A Rust project.
	tr.file(`C:\u\engine\Cargo.toml`, 300)
	tr.file(`C:\u\engine\src\lib.rs`, 300)
	// A package cache that must not be reported.
	tr.file(`C:\u\go\pkg\mod\x@v1\go.mod`, 100)
	tr.file(`C:\u\.cargo\registry\foo\Cargo.toml`, 100)
	// A document project: ten documents, no code markers.
	for _, n := range []string{"a.docx", "b.docx", "c.pdf", "d.pdf", "e.xlsx", "f.xlsx", "g.pptx", "h.pdf", "i.docx", "j.pdf"} {
		tr.file(`C:\u\thesis\`+n, 200)
	}
	// A library folder full of PDFs is not a project.
	for _, n := range []string{"1.pdf", "2.pdf", "3.pdf", "4.pdf", "5.pdf", "6.pdf", "7.pdf", "8.pdf", "9.pdf"} {
		tr.file(`C:\u\Downloads\`+n, 200)
	}
	// A folder of mixed files is not a document project.
	for _, n := range []string{"a.txt", "b.txt", "c.txt", "d.txt", "e.txt", "f.txt", "g.txt", "h.docx", "i.pdf"} {
		tr.file(`C:\u\misc\`+n, 200)
	}
	if err := tr.w.Flush(); err != nil {
		t.Fatal(err)
	}
	ps, err := Scan(st.DB)
	if err != nil {
		t.Fatal(err)
	}
	return ps
}

func find(ps []*Project, path string) *Project {
	for _, p := range ps {
		if strings.EqualFold(p.Path, path) {
			return p
		}
	}
	return nil
}

func TestDetectsExpectedProjectsOnly(t *testing.T) {
	ps := build(t)
	want := map[string]bool{`C:\u\billing`: true, `C:\u\billing\web`: true, `C:\u\engine`: true, `C:\u\thesis`: true}
	got := map[string]bool{}
	for _, p := range ps {
		got[p.Path] = true
	}
	for p := range want {
		if !got[p] {
			t.Errorf("missing project %s (got %v)", p, got)
		}
	}
	for p := range got {
		if !want[p] {
			t.Errorf("unexpected project %s", p)
		}
	}
}

func TestTypesLanguagesAndNesting(t *testing.T) {
	ps := build(t)
	b := find(ps, `C:\u\billing`)
	if b == nil {
		t.Fatal("no billing")
	}
	if strings.Join(b.Types, ",") != "git,go" {
		t.Errorf("types = %v", b.Types)
	}
	if len(b.Languages) == 0 || b.Languages[0].Name != "Go" || b.Languages[0].Files != 2 {
		t.Errorf("languages = %+v", b.Languages)
	}
	if len(b.Children) != 1 || b.Children[0] != `C:\u\billing\web` {
		t.Errorf("children = %v", b.Children)
	}
	web := find(ps, `C:\u\billing\web`)
	if web.Parent != `C:\u\billing` || web.Types[0] != "node" {
		t.Errorf("web = %+v", web)
	}
	if len(web.Languages) == 0 || web.Languages[0].Name != "TypeScript" {
		t.Errorf("web languages = %+v", web.Languages)
	}
	// The web files belong to web, not to billing; billing's activity still includes web's.
	if b.LastActivity != 900 {
		t.Errorf("billing last activity = %d, want 900 (from the nested project)", b.LastActivity)
	}
	if b.Files != 3 { // go.mod, main.go, util.go
		t.Errorf("billing files = %d", b.Files)
	}
}

func TestDocumentProject(t *testing.T) {
	th := find(build(t), `C:\u\thesis`)
	if th == nil || th.Kind != "documents" || th.Files != 10 {
		t.Fatalf("thesis = %+v", th)
	}
}

func TestOfFindsInnermostProject(t *testing.T) {
	ps := build(t)
	if p := Of(ps, `C:\u\billing\web\app.tsx`); p == nil || p.Path != `C:\u\billing\web` {
		t.Errorf("web file -> %+v", p)
	}
	if p := Of(ps, `C:\U\BILLING\main.go`); p == nil || p.Path != `C:\u\billing` {
		t.Errorf("case-insensitive -> %+v", p)
	}
	if p := Of(ps, `C:\u\misc\a.txt`); p != nil {
		t.Errorf("misc file is in no project, got %+v", p)
	}
	if p := Of(ps, `C:\u\billingX\a.txt`); p != nil {
		t.Errorf("a sibling with a longer name must not match, got %+v", p)
	}
}

func TestFilters(t *testing.T) {
	ps := build(t)
	if got := Apply(ps, Filter{Type: "rust"}); len(got) != 1 || got[0].Name != "engine" {
		t.Errorf("rust = %v", got)
	}
	if got := Apply(ps, Filter{Language: "go"}); len(got) != 1 || got[0].Name != "billing" {
		t.Errorf("go = %v", got)
	}
	if got := Apply(ps, Filter{Name: "THES"}); len(got) != 1 {
		t.Errorf("name = %v", got)
	}
	if got := Apply(ps, Filter{SinceUnix: 800}); len(got) != 2 { // billing (via web) and web
		t.Errorf("since = %d", len(got))
	}
}

func TestIgnoredPath(t *testing.T) {
	for p, want := range map[string]bool{
		`C:\u\proj\node_modules\x`:      true,
		`C:\Users\me\go\pkg\mod\a@v1`:   true,
		`C:\Users\me\.cargo\registry\x`: true,
		`C:\Users\me\go\src\proj`:       false,
		`C:\Users\me\Documents\proj`:    false,
	} {
		if IgnoredPath(p) != want {
			t.Errorf("IgnoredPath(%q) = %v, want %v", p, !want, want)
		}
	}
}
