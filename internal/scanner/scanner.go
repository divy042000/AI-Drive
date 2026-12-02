// Package scanner walks folders and writes what it finds into the store.
package scanner

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/store"
)

// Stats are the counters of a scan.
type Stats struct {
	Files    int64         `json:"files"`
	Dirs     int64         `json:"dirs"`
	Links    int64         `json:"links"`
	Excluded int64         `json:"excluded"`
	Denied   int64         `json:"denied"`
	Missing  []string      `json:"missing_roots,omitempty"`
	Duration time.Duration `json:"duration_ns"`
}

// Add merges another Stats into s.
func (s *Stats) Add(o Stats) {
	s.Files += o.Files
	s.Dirs += o.Dirs
	s.Links += o.Links
	s.Excluded += o.Excluded
	s.Denied += o.Denied
	s.Missing = append(s.Missing, o.Missing...)
}

// Scanner scans folders into a store.
type Scanner struct {
	St      *store.Store
	M       *config.Matcher
	Workers int

	files, dirs, links, excluded, denied atomic.Int64
}

// Live returns the counters so far (safe to call while a scan runs).
func (sc *Scanner) Live() Stats {
	return Stats{
		Files: sc.files.Load(), Dirs: sc.dirs.Load(), Links: sc.links.Load(),
		Excluded: sc.excluded.Load(), Denied: sc.denied.Load(),
	}
}

// NodeFromInfo builds a store node from file information.
func NodeFromInfo(path string, fi fs.FileInfo, kind int, gen int64) store.Node {
	n := store.Node{
		Path:     path,
		Name:     fi.Name(),
		Kind:     kind,
		Size:     fi.Size(),
		Created:  created(fi),
		Modified: fi.ModTime().Unix(),
		Depth:    store.Depth(path),
		Gen:      gen,
	}
	if kind == store.KindDir {
		n.Size = 0
	}
	if kind == store.KindFile {
		n.Ext = strings.ToLower(strings.TrimPrefix(filepath.Ext(n.Name), "."))
	}
	if n.Name == "" || n.Name == "." || n.Name == `\` {
		n.Name = path
	}
	return n
}

func created(fi fs.FileInfo) int64 {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.CreationTime.Nanoseconds() / 1e9
	}
	return fi.ModTime().Unix()
}

// KindOf classifies a directory entry type. Symlinks and junctions
// (mount points) are links: they are recorded but never entered, which
// prevents loops and double counting.
//
// Go reports a junction as "irregular" and not as a directory, so the Windows
// directory attribute decides (a cloud placeholder file is irregular too, but
// it is not a directory).
func KindOf(t fs.FileMode, fi fs.FileInfo) int {
	switch {
	case t&fs.ModeSymlink != 0:
		return store.KindLink
	case t&fs.ModeIrregular != 0 && hasDirAttr(fi):
		return store.KindLink
	case t.IsDir():
		return store.KindDir
	}
	return store.KindFile
}

func hasDirAttr(fi fs.FileInfo) bool {
	if fi == nil {
		return false
	}
	d, ok := fi.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY != 0
}

// Scan walks root and upserts everything into the store with generation gen.
// When the walk finishes without being cancelled, anything under root that was
// not seen is deleted. If root does not exist, nothing is deleted.
func (sc *Scanner) Scan(ctx context.Context, root string, gen int64) error {
	root = filepath.Clean(root)
	fi, err := os.Lstat(root)
	if err != nil {
		return err
	}
	w := sc.St.NewWriter()
	out := make(chan store.Node, 8192)
	var werr error
	var wdone sync.WaitGroup
	wdone.Add(1)
	go func() {
		defer wdone.Done()
		for n := range out {
			if werr == nil {
				werr = w.Upsert(n)
			}
		}
		if err := w.Close(); werr == nil {
			werr = err
		}
	}()

	if !strings.HasSuffix(root, `\`) { // a drive root has no node of its own
		kind := KindOf(fi.Mode(), fi)
		out <- NodeFromInfo(root, fi, kind, gen)
		if kind == store.KindDir {
			sc.dirs.Add(1)
		}
	}

	workers := sc.Workers
	if workers < 1 {
		workers = 4
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	var visit func(dir string)
	visit = func(dir string) {
		f, err := os.Open(dir)
		if err != nil {
			sc.denied.Add(1)
			return
		}
		entries, err := f.ReadDir(-1) // unsorted: cheaper than os.ReadDir
		f.Close()
		if err != nil {
			sc.denied.Add(1) // keep whatever was read before the error
		}
		for _, e := range entries {
			if ctx.Err() != nil {
				return
			}
			name := e.Name()
			full := filepath.Join(dir, name)
			info, err := e.Info() // free on Windows: the data came with the directory listing
			if err != nil {
				continue // vanished while we were reading
			}
			kind := KindOf(e.Type(), info)
			act := sc.M.Check(full, name, kind != store.KindFile)
			if act == config.Skip {
				sc.excluded.Add(1)
				continue
			}
			out <- NodeFromInfo(full, info, kind, gen)
			switch kind {
			case store.KindDir:
				sc.dirs.Add(1)
				if act == config.Index {
					select {
					case sem <- struct{}{}:
						wg.Add(1)
						go func(d string) {
							defer wg.Done()
							defer func() { <-sem }()
							visit(d)
						}(full)
					default:
						visit(full)
					}
				}
			case store.KindLink:
				sc.links.Add(1)
			default:
				sc.files.Add(1)
			}
		}
	}
	if fi.IsDir() && KindOf(fi.Mode(), fi) == store.KindDir {
		visit(root)
		wg.Wait()
	}
	close(out)
	wdone.Wait()
	if werr != nil {
		return werr
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	_, err = sc.St.DeleteStale(root, gen)
	return err
}
