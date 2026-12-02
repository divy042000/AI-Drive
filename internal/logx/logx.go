// Package logx provides a size-capped rotating log file.
package logx

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
)

// Rotator is an io.Writer that keeps at most about 2x maxBytes on disk
// (the current file plus one previous file).
type Rotator struct {
	mu       sync.Mutex
	path     string
	maxBytes int64
	f        *os.File
	size     int64
}

// NewRotator opens (or creates) the log file.
func NewRotator(path string, maxBytes int64) (*Rotator, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	r := &Rotator{path: path, maxBytes: maxBytes}
	if err := r.open(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *Rotator) open() error {
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err == nil {
		r.size = fi.Size()
	}
	r.f = f
	return nil
}

func (r *Rotator) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.size+int64(len(p)) > r.maxBytes {
		r.f.Close()
		_ = os.Remove(r.path + ".1")
		_ = os.Rename(r.path, r.path+".1")
		if err := r.open(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *Rotator) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f.Close()
}

// New returns a logger writing to the rotating file (and to extra, if not nil).
func New(path string, extra io.Writer) (*slog.Logger, io.Closer, error) {
	rot, err := NewRotator(path, 5<<20)
	if err != nil {
		return nil, nil, err
	}
	var w io.Writer = rot
	if extra != nil {
		w = io.MultiWriter(rot, extra)
	}
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelInfo})), rot, nil
}
