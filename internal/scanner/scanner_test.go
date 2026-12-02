package scanner

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/store"
)

func mk(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func setup(t *testing.T, cfg config.Config) (*Scanner, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "index.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return &Scanner{St: st, M: cfg.Matcher(), Workers: 4}, st
}

func TestScanBasicsAndRules(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "docs", "report.docx"), "abc")
	mk(t, filepath.Join(root, "proj", ".git", "HEAD"), "ref")
	mk(t, filepath.Join(root, "proj", "node_modules", "x", "index.js"), "js")
	mk(t, filepath.Join(root, "proj", "main.go"), "package main")
	mk(t, filepath.Join(root, "AppData", "secret.txt"), "s")
	mk(t, filepath.Join(root, "scratch.tmp"), "t")

	cfg := config.Config{
		Roots:          []string{root},
		ExcludeNames:   []string{"appdata"},
		NoDescendNames: []string{".git", "node_modules"},
		ExcludeGlobs:   []string{"*.tmp"},
	}
	sc, st := setup(t, cfg)
	if err := sc.Scan(context.Background(), root, 1); err != nil {
		t.Fatal(err)
	}
	has := func(parts ...string) bool { return st.Has(filepath.Join(append([]string{root}, parts...)...)) }

	for _, p := range [][]string{{"docs", "report.docx"}, {"proj", "main.go"}, {"proj", ".git"}, {"proj", "node_modules"}} {
		if !has(p...) {
			t.Errorf("expected %v in the index", p)
		}
	}
	for _, p := range [][]string{{"proj", ".git", "HEAD"}, {"proj", "node_modules", "x"}, {"AppData"}, {"AppData", "secret.txt"}, {"scratch.tmp"}} {
		if has(p...) {
			t.Errorf("did not expect %v in the index", p)
		}
	}
	if sc.Live().Excluded != 2 { // AppData and scratch.tmp
		t.Errorf("excluded counter = %d", sc.Live().Excluded)
	}
}

func TestRescanRemovesDeleted(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "a", "1.txt"), "1")
	mk(t, filepath.Join(root, "a", "2.txt"), "2")
	sc, st := setup(t, config.Config{Roots: []string{root}})
	sc.Scan(context.Background(), root, 1)
	os.Remove(filepath.Join(root, "a", "1.txt"))
	mk(t, filepath.Join(root, "a", "3.txt"), "3")
	sc.Scan(context.Background(), root, 2)
	if st.Has(filepath.Join(root, "a", "1.txt")) {
		t.Error("deleted file should be gone after a rescan")
	}
	if !st.Has(filepath.Join(root, "a", "3.txt")) || !st.Has(filepath.Join(root, "a", "2.txt")) {
		t.Error("rescan lost a file")
	}
}

func TestUnicodeAndLongPaths(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "资料", "報告書_ünï.txt"), "x")
	deep := root
	for i := 0; i < 14; i++ {
		deep = filepath.Join(deep, strings.Repeat("d", 24)) // pushes the path well past 260 characters
	}
	long := filepath.Join(deep, "deep-file.txt")
	mk(t, long, "x")
	if len(long) <= 260 {
		t.Fatalf("test path is only %d chars", len(long))
	}
	sc, st := setup(t, config.Config{Roots: []string{root}})
	if err := sc.Scan(context.Background(), root, 1); err != nil {
		t.Fatal(err)
	}
	if !st.Has(filepath.Join(root, "资料", "報告書_ünï.txt")) {
		t.Error("unicode name missing")
	}
	if !st.Has(long) {
		t.Error("path longer than 260 characters missing")
	}
}

func TestJunctionLoopIsNotFollowed(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "real", "file.txt"), "x")
	// A junction that points back at its own parent would loop forever if followed.
	out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(root, "real", "loop"), root).CombinedOutput()
	if err != nil {
		t.Skipf("cannot create a junction here: %v %s", err, out)
	}
	sc, st := setup(t, config.Config{Roots: []string{root}})
	if err := sc.Scan(context.Background(), root, 1); err != nil {
		t.Fatal(err)
	}
	if !st.Has(filepath.Join(root, "real", "loop")) {
		t.Error("the junction itself should be recorded")
	}
	if st.Has(filepath.Join(root, "real", "loop", "real")) {
		t.Error("the junction must not be entered")
	}
	c, _ := st.Counts()
	if c.Links != 1 {
		t.Errorf("links = %d, want 1", c.Links)
	}
}

func TestMissingRootDoesNotDelete(t *testing.T) {
	root := t.TempDir()
	mk(t, filepath.Join(root, "a.txt"), "x")
	sc, st := setup(t, config.Config{Roots: []string{root}})
	sc.Scan(context.Background(), root, 1)
	gone := filepath.Join(root, "unplugged")
	if err := sc.Scan(context.Background(), gone, 2); err == nil {
		t.Fatal("scanning a missing root should return an error")
	}
	if !st.Has(filepath.Join(root, "a.txt")) {
		t.Error("an error on one root must not delete other data")
	}
}

func TestCancelledScanDeletesNothing(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 50; i++ {
		mk(t, filepath.Join(root, "d", strings.Repeat("x", i+1)+".txt"), "x")
	}
	sc, st := setup(t, config.Config{Roots: []string{root}})
	sc.Scan(context.Background(), root, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := sc.Scan(ctx, root, 2); err == nil {
		t.Fatal("a cancelled scan should report an error")
	}
	c, _ := st.Counts()
	if c.Files != 50 {
		t.Errorf("cancelled scan changed the index: %d files left", c.Files)
	}
}
