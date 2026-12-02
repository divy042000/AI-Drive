package indexer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/usn"
	"github.com/divy042000/AI-Drive/internal/watcher"
	"github.com/divy042000/AI-Drive/internal/winutil"
)

var errReload = errors.New("configuration changed")

const (
	debounceDelay  = 300 * time.Millisecond
	pollEvery      = time.Second
	heartbeatEvery = 30 * time.Second
	configEvery    = 10 * time.Second
)

// Run keeps the index fresh until ctx is cancelled. It uses the NTFS change
// journal on volumes where that is allowed (administrator rights) and folder
// watching everywhere else, scans when it has to, and reloads the configuration
// file when it changes.
func (ix *Indexer) Run(ctx context.Context) error {
	_ = winutil.LowerPriority()
	for {
		rctx, cancel := context.WithCancel(ctx)
		reload := make(chan struct{}, 1)
		go ix.watchConfigFile(rctx, reload)
		err := ix.runOnce(rctx, reload)
		cancel()
		if ctx.Err() != nil {
			_ = ix.St.SetMeta("mode", "stopped")
			return nil
		}
		if errors.Is(err, errReload) {
			ix.Log.Info("configuration changed, restarting the watcher")
			continue
		}
		return err
	}
}

// watchConfigFile signals when config.toml changes and applies the new settings.
func (ix *Indexer) watchConfigFile(ctx context.Context, reload chan<- struct{}) {
	path := config.Path()
	last := modTime(path)
	t := time.NewTicker(configEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			mt := modTime(path)
			if mt.Equal(last) {
				continue
			}
			last = mt
			cfg, err := config.Load()
			if err != nil {
				ix.Log.Error("config file ignored", "err", err)
				ix.recordError(err)
				continue
			}
			ix.SetConfig(cfg)
			select {
			case reload <- struct{}{}:
			default:
			}
		}
	}
}

func modTime(p string) time.Time {
	fi, err := os.Stat(p)
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func usnKey(vol, what string) string { return "usn." + strings.ToLower(vol) + "." + what }

func (ix *Indexer) saveUSN(journals map[string]*usn.Follower) {
	for vol, f := range journals {
		_ = ix.St.SetMeta(usnKey(vol, "id"), strconv.FormatUint(f.Data.ID, 10))
		_ = ix.St.SetMeta(usnKey(vol, "next"), strconv.FormatInt(f.Next, 10))
	}
}

func (ix *Indexer) runOnce(ctx context.Context, reload <-chan struct{}) error {
	cfg := ix.Config()
	journals := map[string]*usn.Follower{}
	defer func() {
		for _, f := range journals {
			f.Close()
		}
	}()
	var watchRoots []string
	needScan := ix.St.GetMeta("last_scan_at") == ""
	tried := map[string]bool{}

	for _, root := range cfg.Roots {
		vol := filepath.VolumeName(root)
		if vol == "" || strings.HasPrefix(vol, `\\`) { // relative or network path: no journal
			watchRoots = append(watchRoots, root)
			needScan = true
			continue
		}
		key := strings.ToUpper(vol)
		if _, ok := journals[key]; ok {
			continue
		}
		if tried[key] { // opening this volume already failed
			watchRoots = append(watchRoots, root)
			continue
		}
		tried[key] = true
		f, err := usn.Open(key)
		if err != nil {
			ix.Log.Info("change journal not available, watching folders instead", "volume", key, "reason", err.Error())
			watchRoots = append(watchRoots, root)
			needScan = true // a restart cannot catch up on what it missed
			continue
		}
		savedID, _ := strconv.ParseUint(ix.St.GetMeta(usnKey(key, "id")), 10, 64)
		savedNext, _ := strconv.ParseInt(ix.St.GetMeta(usnKey(key, "next")), 10, 64)
		if f.Resume(savedID, savedNext) {
			ix.Log.Info("resuming from the change journal", "volume", key, "position", f.Next)
		} else {
			ix.Log.Info("journal position unknown, a full scan is needed", "volume", key)
			needScan = true
		}
		journals[key] = f
	}
	// Roots on a volume whose journal opened are covered by it; the rest are watched.
	var rootsToWatch []string
	for _, r := range watchRoots {
		if _, ok := journals[strings.ToUpper(filepath.VolumeName(r))]; !ok {
			rootsToWatch = append(rootsToWatch, r)
		}
	}
	mode := "watcher"
	switch {
	case len(journals) > 0 && len(rootsToWatch) > 0:
		mode = "journal+watcher"
	case len(journals) > 0:
		mode = "journal"
	}
	_ = ix.St.SetMeta("mode", mode)
	ix.Log.Info("indexer started", "mode", mode, "roots", len(cfg.Roots))

	// Start listening before any scan, so changes made during the scan are not lost.
	pathsCh := make(chan string, 8192)
	overflowCh := make(chan string, 16)
	for _, root := range rootsToWatch {
		go ix.keepWatching(ctx, root, pathsCh, overflowCh)
	}

	if needScan {
		if _, err := ix.FullScan(ctx); err != nil && ctx.Err() == nil {
			ix.Log.Error("initial scan failed", "err", err)
		}
		ix.saveUSN(journals)
	}

	pending := map[string]struct{}{}
	debounce := time.NewTimer(time.Hour)
	debounce.Stop()
	poll := time.NewTicker(pollEvery)
	defer poll.Stop()
	heart := time.NewTicker(heartbeatEvery)
	defer heart.Stop()
	var rescan <-chan time.Time
	if cfg.RescanHours > 0 {
		rt := time.NewTicker(time.Duration(cfg.RescanHours) * time.Hour)
		defer rt.Stop()
		rescan = rt.C
	}
	add := func(p string) {
		if len(pending) == 0 {
			debounce.Reset(debounceDelay)
		}
		pending[p] = struct{}{}
	}
	flush := func() {
		if len(pending) == 0 {
			return
		}
		paths := make([]string, 0, len(pending))
		for p := range pending {
			paths = append(paths, p)
		}
		clear(pending)
		ix.ReconcileAll(ctx, paths)
		_ = ix.St.SetMeta("last_event_at", strconv.FormatInt(time.Now().Unix(), 10))
		ix.saveUSN(journals)
	}
	beat := func() {
		_ = ix.St.SetMeta("last_seen_alive", strconv.FormatInt(time.Now().Unix(), 10))
		ix.saveUSN(journals)
	}
	beat()

	for {
		select {
		case <-ctx.Done():
			flush()
			beat()
			return nil
		case <-reload:
			flush()
			return errReload
		case p := <-pathsCh:
			add(p)
		case root := <-overflowCh:
			ix.Log.Warn("too many changes at once, rescanning", "root", root)
			flush()
			ix.rescanRoot(ctx, root)
		case <-debounce.C:
			flush()
		case <-poll.C:
			for vol, f := range journals {
				paths, err := f.Poll()
				for _, p := range paths {
					add(p)
				}
				if errors.Is(err, usn.ErrReset) {
					ix.Log.Warn("change journal was reset, rescanning", "volume", vol)
					flush()
					if nf, oerr := usn.Open(vol); oerr == nil {
						f.Close()
						journals[vol] = nf
					}
					if _, serr := ix.FullScan(ctx); serr != nil && ctx.Err() == nil {
						ix.Log.Error("rescan after journal reset failed", "err", serr)
					}
					ix.saveUSN(journals)
				} else if err != nil {
					ix.Log.Error("journal read failed", "volume", vol, "err", err)
					ix.recordError(err)
				}
			}
		case <-heart.C:
			beat()
		case <-rescan:
			if winutil.OnBattery() {
				ix.Log.Info("skipping the scheduled rescan on battery power")
				continue
			}
			flush()
			if _, err := ix.FullScan(ctx); err != nil && ctx.Err() == nil {
				ix.Log.Error("scheduled rescan failed", "err", err)
			}
			ix.saveUSN(journals)
		}
	}
}

// keepWatching watches one root and restarts the watch if it fails (for example
// when a drive is unplugged and plugged back in).
func (ix *Indexer) keepWatching(ctx context.Context, root string, paths chan<- string, overflow chan<- string) {
	events := make(chan watcher.Event, 1024)
	go func() {
		for ev := range events {
			if ev.Overflow {
				select {
				case overflow <- ev.Root:
				default:
				}
				continue
			}
			select {
			case paths <- ev.Path:
			case <-ctx.Done():
				return
			}
		}
	}()
	defer close(events)
	for ctx.Err() == nil {
		err := watcher.Watch(ctx, root, events)
		if err == nil || ctx.Err() != nil {
			return
		}
		ix.Log.Warn("watch stopped, retrying in 30s", "root", root, "err", err)
		ix.recordError(fmt.Errorf("watch %s: %w", root, err))
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
		}
		// Whatever changed while the watch was down is found by a rescan.
		ix.rescanRoot(ctx, root)
	}
}

func (ix *Indexer) rescanRoot(ctx context.Context, root string) {
	gen, err := ix.St.NextGen()
	if err != nil {
		return
	}
	if err := ix.newScanner().Scan(ctx, root, gen); err != nil && ctx.Err() == nil {
		ix.Log.Error("rescan failed", "root", root, "err", err)
	}
}
