package logx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotationKeepsDiskUseBounded(t *testing.T) {
	p := filepath.Join(t.TempDir(), "logs", "a.log")
	r, err := NewRotator(p, 1000)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	line := strings.Repeat("x", 99) + "\n"
	for i := 0; i < 200; i++ { // 20,000 bytes written
		if _, err := r.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	var total int64
	entries, _ := os.ReadDir(filepath.Dir(p))
	for _, e := range entries {
		fi, _ := e.Info()
		total += fi.Size()
	}
	if total > 2100 {
		t.Errorf("log files use %d bytes after writing 20000; the cap is about 2000", total)
	}
	if _, err := os.Stat(p + ".1"); err != nil {
		t.Errorf("expected one rotated file: %v", err)
	}
}

func TestReopenAppends(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.log")
	r, _ := NewRotator(p, 10000)
	r.Write([]byte("one\n"))
	r.Close()
	r, _ = NewRotator(p, 10000)
	r.Write([]byte("two\n"))
	r.Close()
	b, _ := os.ReadFile(p)
	if string(b) != "one\ntwo\n" {
		t.Errorf("got %q", b)
	}
}
