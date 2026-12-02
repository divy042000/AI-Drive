// Package indexer keeps the index complete (full scans) and fresh (change events).
package indexer

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/scanner"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/divy042000/AI-Drive/internal/winutil"
)

// Indexer owns the store and applies scans and change events to it.
type Indexer struct {
	St  *store.Store
	Log *slog.Logger

	mu  sync.RWMutex
	cfg config.Config
	m   *config.Matcher

	// Live points at the counters of the scan in progress, if any.
	liveMu sync.Mutex
	live   *scanner.Scanner
}

func New(st *store.Store, cfg config.Config, log *slog.Logger) *Indexer {
	if log == nil {
		log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	ix := &Indexer{St: st, Log: log}
	ix.SetConfig(cfg)
	return ix
}

// SetConfig swaps in a new configuration (rules apply to the next scan or event).
func (ix *Indexer) SetConfig(cfg config.Config) {
	// The change journal reports long paths, so roots given as 8.3 short names
	// (C:\Users\RUNNER~1) must be expanded or every event looks outside them.
	cfg.Roots = append([]string(nil), cfg.Roots...)
	for i, r := range cfg.Roots {
		cfg.Roots[i] = winutil.LongPath(r)
	}
	ix.mu.Lock()
	ix.cfg = cfg
	ix.m = cfg.Matcher()
	ix.mu.Unlock()
}

func (ix *Indexer) Config() config.Config {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.cfg
}

func (ix *Indexer) matcher() *config.Matcher {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return ix.m
}

func (ix *Indexer) newScanner() *scanner.Scanner {
	return &scanner.Scanner{St: ix.St, M: ix.matcher(), Workers: ix.Config().Workers}
}

// LiveStats returns counters of the running scan (zero when idle).
func (ix *Indexer) LiveStats() scanner.Stats {
	ix.liveMu.Lock()
	defer ix.liveMu.Unlock()
	if ix.live == nil {
		return scanner.Stats{}
	}
	return ix.live.Live()
}

// FullScan scans every configured root, removes entries that no longer exist
// or are no longer wanted, and records the result in the meta table.
func (ix *Indexer) FullScan(ctx context.Context) (scanner.Stats, error) {
	start := time.Now()
	cfg := ix.Config()
	gen, err := ix.St.NextGen()
	if err != nil {
		return scanner.Stats{}, err
	}
	sc := ix.newScanner()
	ix.liveMu.Lock()
	ix.live = sc
	ix.liveMu.Unlock()
	defer func() {
		ix.liveMu.Lock()
		ix.live = nil
		ix.liveMu.Unlock()
	}()

	var missing []string
	for _, root := range cfg.Roots {
		if err := ctx.Err(); err != nil {
			return sc.Live(), err
		}
		if err := sc.Scan(ctx, root, gen); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// A drive that is unplugged keeps its old entries.
				missing = append(missing, root)
				ix.Log.Warn("root not found, keeping its old entries", "root", root)
				continue
			}
			if ctx.Err() != nil {
				return sc.Live(), ctx.Err()
			}
			ix.Log.Error("scan failed", "root", root, "err", err)
			ix.recordError(err)
			continue
		}
	}
	if _, err := ix.St.DeleteOutside(cfg.Roots); err != nil {
		ix.Log.Error("cleanup failed", "err", err)
	}
	stats := sc.Live()
	stats.Missing = missing
	stats.Duration = time.Since(start)
	b, _ := json.Marshal(stats)
	_ = ix.St.SetMeta("last_scan_at", strconv.FormatInt(time.Now().Unix(), 10))
	_ = ix.St.SetMeta("last_scan_stats", string(b))
	_ = ix.St.Checkpoint()
	ix.Log.Info("full scan done", "files", stats.Files, "dirs", stats.Dirs, "links", stats.Links,
		"excluded", stats.Excluded, "denied", stats.Denied, "took", stats.Duration.Round(time.Millisecond))
	return stats, nil
}

// ScanTree scans one folder (used when a folder appears or moves in).
func (ix *Indexer) ScanTree(ctx context.Context, dir string) error {
	gen, err := ix.St.NextGen()
	if err != nil {
		return err
	}
	return ix.newScanner().Scan(ctx, dir, gen)
}

// Reconcile makes the index match the disk for one path: it adds or updates
// the entry, or deletes it (and everything below it) when it is gone.
func (ix *Indexer) Reconcile(ctx context.Context, path string) {
	ix.ReconcileAll(ctx, []string{path})
}

// ReconcileAll applies Reconcile to many paths, sharing one transaction for the
// updates. The shared writer holds the database write lock while a batch is
// open, so it is always flushed before anything else that writes.
func (ix *Indexer) ReconcileAll(ctx context.Context, paths []string) {
	m := ix.matcher()
	gen, _ := strconv.ParseInt(ix.St.GetMeta("gen"), 10, 64)
	w := ix.St.NewWriter()
	flush := func() {
		if err := w.Flush(); err != nil {
			ix.Log.Error("commit failed", "err", err)
		}
	}
	defer flush()
	for _, path := range paths {
		if ctx.Err() != nil {
			return
		}
		path = filepath.Clean(path)
		fi, err := os.Lstat(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				flush()
				if _, err := ix.St.DeleteTree(path); err != nil {
					ix.Log.Error("delete failed", "path", path, "err", err)
				}
			}
			continue
		}
		kind := scanner.KindOf(fi.Mode(), fi)
		act := m.PathAction(path, kind != store.KindFile)
		if act == config.Skip {
			continue
		}
		existed := ix.St.Has(path)
		if err := w.Upsert(scanner.NodeFromInfo(path, fi, kind, gen)); err != nil {
			ix.Log.Error("upsert failed", "path", path, "err", err)
			continue
		}
		// A folder that is new to the index may carry contents (a moved or copied folder).
		if kind == store.KindDir && act == config.Index && !existed {
			flush()
			if err := ix.ScanTree(ctx, path); err != nil && ctx.Err() == nil {
				ix.Log.Error("subtree scan failed", "path", path, "err", err)
			}
		}
	}
}

func (ix *Indexer) recordError(err error) {
	_ = ix.St.SetMeta("last_error", time.Now().Format(time.RFC3339)+" "+err.Error())
}
