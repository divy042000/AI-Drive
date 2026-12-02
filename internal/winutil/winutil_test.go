package winutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestLongPathExpandsShortNames(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "A Folder With A Long Name")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	in, _ := windows.UTF16PtrFromString(dir)
	buf := make([]uint16, 512)
	n, err := windows.GetShortPathName(in, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 {
		t.Skipf("no short name available here: %v", err)
	}
	short := windows.UTF16ToString(buf[:n])
	if !strings.Contains(short, "~") {
		t.Skip("8.3 names are disabled on this volume")
	}
	got := LongPath(short)
	if strings.Contains(got, "~") {
		t.Errorf("LongPath(%q) = %q still has a short name", short, got)
	}
	a, errA := os.Stat(got)
	b, errB := os.Stat(dir)
	if errA != nil || errB != nil || !os.SameFile(a, b) {
		t.Errorf("LongPath(%q) = %q is not the same folder as %q", short, got, dir)
	}
}

func TestLongPathLeavesMissingPathsAlone(t *testing.T) {
	p := `C:\this\does\not\exist\anywhere`
	if got := LongPath(p); got != p {
		t.Errorf("got %q", got)
	}
}
