// Package watcher reports file changes under a folder using ReadDirectoryChangesW.
// It needs no administrator rights, but it only sees changes while it is running.
package watcher

import (
	"context"
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Event is one reported change.
type Event struct {
	Root     string
	Path     string // full path of the item that changed (empty on overflow)
	Overflow bool   // the change buffer overflowed: events were lost, rescan Root
}

const (
	notifyMask = windows.FILE_NOTIFY_CHANGE_FILE_NAME |
		windows.FILE_NOTIFY_CHANGE_DIR_NAME |
		windows.FILE_NOTIFY_CHANGE_SIZE |
		windows.FILE_NOTIFY_CHANGE_LAST_WRITE |
		windows.FILE_NOTIFY_CHANGE_CREATION
	bufSize = 256 * 1024
)

// Watch reports changes under root (all subfolders included) until ctx is
// cancelled or an error occurs. It blocks, so run it in a goroutine.
func Watch(ctx context.Context, root string, out chan<- Event) error {
	root = filepath.Clean(root)
	p, err := windows.UTF16PtrFromString(root)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(p, windows.FILE_LIST_DIRECTORY,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fmt.Errorf("watch %s: %w", root, err)
	}
	// Closing the handle from another goroutine is how a blocking read is stopped.
	stopped := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			windows.CancelIoEx(h, nil)
		case <-stopped:
		}
	}()
	defer func() {
		close(stopped)
		windows.CloseHandle(h)
	}()

	buf := make([]byte, bufSize)
	for {
		var n uint32
		err := windows.ReadDirectoryChanges(h, &buf[0], uint32(len(buf)), true, notifyMask, &n, nil, 0)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("watch %s: %w", root, err)
		}
		if n == 0 {
			// Too many changes at once for the buffer: some were lost.
			select {
			case out <- Event{Root: root, Overflow: true}:
			case <-ctx.Done():
				return nil
			}
			continue
		}
		for _, name := range parse(buf[:n]) {
			select {
			case out <- Event{Root: root, Path: filepath.Join(root, name)}:
			case <-ctx.Done():
				return nil
			}
		}
	}
}

// parse extracts the relative names from a FILE_NOTIFY_INFORMATION chain.
// Every action (added, removed, modified, renamed from, renamed to) is reported
// the same way: "this path may have changed, look at the disk".
func parse(b []byte) []string {
	var names []string
	off := uint32(0)
	for {
		if int(off)+12 > len(b) {
			return names
		}
		next := *(*uint32)(unsafe.Pointer(&b[off]))
		nameLen := *(*uint32)(unsafe.Pointer(&b[off+8]))
		start := off + 12
		if int(start+nameLen) > len(b) {
			return names
		}
		if nameLen >= 2 {
			u := unsafe.Slice((*uint16)(unsafe.Pointer(&b[start])), nameLen/2)
			names = append(names, windows.UTF16ToString(u))
		}
		if next == 0 {
			return names
		}
		off += next
	}
}
