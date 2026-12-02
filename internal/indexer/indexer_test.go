package indexer

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/divy042000/AI-Drive/internal/winutil"
)

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// newIndexer returns an indexer over a fresh temporary folder.
func newIndexer(t *testing.T) (*Indexer, string) {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	cfg := config.Config{
		Roots:          []string{root},
		ExcludeNames:   []string{"appdata"},
		NoDescendNames: []string{"node_modules"},
		ExcludeGlobs:   []string{"*.tmp"},
		Workers:        2,
	}
	return New(st, cfg, quietLog()), winutil.LongPath(root)
}

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// eventually polls until cond is true or the time is up.
func eventually(t *testing.T, within time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out after %s waiting for: %s", within, what)
}

func TestFullScanThenReconcile(t *testing.T) {
	ix, root := newIndexer(t)
	write(t, filepath.Join(root, "a", "one.txt"), "1")
	if _, err := ix.FullScan(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !ix.St.Has(filepath.Join(root, "a", "one.txt")) {
		t.Fatal("scan missed a file")
	}
	if ix.St.GetMeta("last_scan_at") == "" || ix.St.GetMeta("last_scan_stats") == "" {
		t.Error("scan did not record its result")
	}

	ctx := context.Background()
	write(t, filepath.Join(root, "a", "two.txt"), "22")
	ix.Reconcile(ctx, filepath.Join(root, "a", "two.txt"))
	if !ix.St.Has(filepath.Join(root, "a", "two.txt")) {
		t.Error("new file not added")
	}
	os.Remove(filepath.Join(root, "a", "one.txt"))
	ix.Reconcile(ctx, filepath.Join(root, "a", "one.txt"))
	if ix.St.Has(filepath.Join(root, "a", "one.txt")) {
		t.Error("deleted file still indexed")
	}
}

func TestReconcileNewFolderScansItsContents(t *testing.T) {
	ix, root := newIndexer(t)
	ix.FullScan(context.Background())
	// A whole folder appears at once (a copy or a move), carrying files.
	write(t, filepath.Join(root, "moved-in", "deep", "x.txt"), "x")
	write(t, filepath.Join(root, "moved-in", "y.txt"), "y")
	ix.Reconcile(context.Background(), filepath.Join(root, "moved-in"))
	for _, p := range []string{"moved-in", "moved-in/deep", "moved-in/deep/x.txt", "moved-in/y.txt"} {
		if !ix.St.Has(filepath.Join(root, filepath.FromSlash(p))) {
			t.Errorf("%s missing after the folder appeared", p)
		}
	}
}

func TestReconcileFolderDeletedWithContents(t *testing.T) {
	ix, root := newIndexer(t)
	write(t, filepath.Join(root, "gone", "sub", "f.txt"), "x")
	ix.FullScan(context.Background())
	os.RemoveAll(filepath.Join(root, "gone"))
	ix.Reconcile(context.Background(), filepath.Join(root, "gone"))
	c, _ := ix.St.Counts()
	if c.Files != 0 || ix.St.Has(filepath.Join(root, "gone", "sub")) {
		t.Errorf("folder contents survived: %+v", c)
	}
}

func TestReconcileRespectsRules(t *testing.T) {
	ix, root := newIndexer(t)
	ix.FullScan(context.Background())
	write(t, filepath.Join(root, "proj", "node_modules", "pkg", "i.js"), "x")
	write(t, filepath.Join(root, "AppData", "s.txt"), "x")
	write(t, filepath.Join(root, "t.tmp"), "x")
	write(t, filepath.Join(root, "keep.txt"), "x")
	ctx := context.Background()
	ix.ReconcileAll(ctx, []string{
		filepath.Join(root, "proj", "node_modules", "pkg", "i.js"),
		filepath.Join(root, "AppData", "s.txt"),
		filepath.Join(root, "t.tmp"),
		filepath.Join(root, "keep.txt"),
	})
	if !ix.St.Has(filepath.Join(root, "keep.txt")) {
		t.Error("keep.txt should be indexed")
	}
	for _, p := range []string{"proj/node_modules/pkg/i.js", "AppData/s.txt", "t.tmp"} {
		if ix.St.Has(filepath.Join(root, filepath.FromSlash(p))) {
			t.Errorf("%s should be ignored by the rules", p)
		}
	}
}

func TestReconcileOutsideRootIsIgnored(t *testing.T) {
	ix, _ := newIndexer(t)
	other := t.TempDir()
	write(t, filepath.Join(other, "x.txt"), "x")
	ix.Reconcile(context.Background(), filepath.Join(other, "x.txt"))
	if c, _ := ix.St.Counts(); c.Total() != 0 {
		t.Error("paths outside every root must be ignored")
	}
}

func TestMissingRootKeepsOldEntries(t *testing.T) {
	ix, root := newIndexer(t)
	write(t, filepath.Join(root, "keep.txt"), "x")
	ix.FullScan(context.Background())
	// The configured root vanishes (an unplugged drive): old entries must stay.
	gone := filepath.Join(t.TempDir(), "unplugged")
	cfg := ix.Config()
	cfg.Roots = append(cfg.Roots, gone)
	ix.SetConfig(cfg)
	stats, err := ix.FullScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(stats.Missing) != 1 || !ix.St.Has(filepath.Join(root, "keep.txt")) {
		t.Errorf("missing=%v", stats.Missing)
	}
}

func TestRemovingARootRemovesItsEntries(t *testing.T) {
	ix, root := newIndexer(t)
	second := t.TempDir()
	write(t, filepath.Join(root, "a.txt"), "x")
	write(t, filepath.Join(second, "b.txt"), "x")
	cfg := ix.Config()
	cfg.Roots = []string{root, second}
	ix.SetConfig(cfg)
	ix.FullScan(context.Background())
	cfg.Roots = []string{root}
	ix.SetConfig(cfg)
	ix.FullScan(context.Background())
	if ix.St.Has(filepath.Join(second, "b.txt")) {
		t.Error("entries of a root that was removed from the config must go")
	}
	if !ix.St.Has(filepath.Join(root, "a.txt")) {
		t.Error("remaining root lost entries")
	}
}

// The live test: the real watcher, the real debouncer, a real file system.
func TestRunKeepsIndexFresh(t *testing.T) {
	ix, root := newIndexer(t)
	write(t, filepath.Join(root, "before.txt"), "x")
	t.Setenv("AIDRIVE_HOME", t.TempDir()) // the config watcher reads its path from here

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- ix.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	eventually(t, 30*time.Second, "the initial scan", func() bool { return ix.St.Has(filepath.Join(root, "before.txt")) })
	// The indexer may run in journal mode (administrator) or watcher mode; both must be fast.
	eventually(t, 5*time.Second, "heartbeat", func() bool { return ix.St.GetMeta("last_seen_alive") != "" })

	start := time.Now()
	write(t, filepath.Join(root, "fresh", "new.txt"), "x")
	eventually(t, 5*time.Second, "a new file in a new folder", func() bool { return ix.St.Has(filepath.Join(root, "fresh", "new.txt")) })
	t.Logf("new file visible after %s (mode %s)", time.Since(start).Round(time.Millisecond), ix.St.GetMeta("mode"))

	if err := os.Rename(filepath.Join(root, "fresh"), filepath.Join(root, "renamed")); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	eventually(t, 5*time.Second, "a renamed folder", func() bool {
		return ix.St.Has(filepath.Join(root, "renamed", "new.txt")) && !ix.St.Has(filepath.Join(root, "fresh", "new.txt"))
	})
	t.Logf("rename visible after %s", time.Since(start).Round(time.Millisecond))

	os.RemoveAll(filepath.Join(root, "renamed"))
	eventually(t, 5*time.Second, "a deleted folder", func() bool { return !ix.St.Has(filepath.Join(root, "renamed", "new.txt")) })

	// Noise inside node_modules must not enter the index.
	write(t, filepath.Join(root, "p", "node_modules", "x", "y.js"), "x")
	write(t, filepath.Join(root, "after.txt"), "x")
	eventually(t, 5*time.Second, "a later file", func() bool { return ix.St.Has(filepath.Join(root, "after.txt")) })
	if ix.St.Has(filepath.Join(root, "p", "node_modules", "x", "y.js")) {
		t.Error("a file inside node_modules was indexed")
	}
}
