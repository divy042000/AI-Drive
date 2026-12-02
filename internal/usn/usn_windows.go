// Package usn follows the NTFS change journal of a volume. The journal records
// every create, delete, rename and write, even while AI-Drive is not running,
// so the index can catch up after a restart. Opening a volume needs
// administrator rights.
package usn

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fsctlQueryUsnJournal = 0x000900f4
	fsctlReadUsnJournal  = 0x000900bb

	reasonDataOverwrite   = 0x00000001
	reasonDataExtend      = 0x00000002
	reasonDataTruncation  = 0x00000004
	reasonFileCreate      = 0x00000100
	reasonFileDelete      = 0x00000200
	reasonRenameOldName   = 0x00001000
	reasonRenameNewName   = 0x00002000
	reasonClose           = 0x80000000
	interestingReasonMask = reasonDataOverwrite | reasonDataExtend | reasonDataTruncation |
		reasonFileCreate | reasonFileDelete | reasonRenameOldName | reasonRenameNewName | reasonClose

	errJournalEntryDeleted = syscall.Errno(1181) // ERROR_JOURNAL_ENTRY_DELETED
	errJournalNotActive    = syscall.Errno(1179) // ERROR_JOURNAL_NOT_ACTIVE
)

// ErrReset means the journal no longer holds the position we asked for
// (it wrapped, was deleted or was recreated): the volume must be rescanned.
var ErrReset = errors.New("usn: journal position lost, rescan needed")

// JournalData is the state of a volume's journal.
type JournalData struct {
	ID             uint64
	FirstUsn       int64
	NextUsn        int64
	LowestValidUsn int64
	MaxUsn         int64
	MaximumSize    uint64
	AllocationDlta uint64
}

// Record is one journal entry.
type Record struct {
	FRN       uint64 // file reference number of the item
	ParentFRN uint64
	USN       int64
	Reason    uint32
	Attrs     uint32
	Name      string
}

// Parse decodes the output of FSCTL_READ_USN_JOURNAL: the next USN to ask for,
// followed by a chain of USN_RECORD_V2 entries. Unknown record versions and
// malformed records are skipped, never trusted.
func Parse(buf []byte) (next int64, recs []Record) {
	if len(buf) < 8 {
		return 0, nil
	}
	next = int64(binary.LittleEndian.Uint64(buf[:8]))
	off := 8
	for off+60 <= len(buf) {
		length := int(binary.LittleEndian.Uint32(buf[off:]))
		if length < 60 || off+length > len(buf) {
			break
		}
		rec := buf[off : off+length]
		off += (length + 7) &^ 7 // records are 8-byte aligned
		if binary.LittleEndian.Uint16(rec[4:]) != 2 {
			continue // only version 2 is understood
		}
		nameLen := int(binary.LittleEndian.Uint16(rec[56:]))
		nameOff := int(binary.LittleEndian.Uint16(rec[58:]))
		if nameLen%2 != 0 || nameOff < 60 || nameOff+nameLen > length {
			continue
		}
		u := make([]uint16, nameLen/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(rec[nameOff+2*i:])
		}
		recs = append(recs, Record{
			FRN:       binary.LittleEndian.Uint64(rec[8:]),
			ParentFRN: binary.LittleEndian.Uint64(rec[16:]),
			USN:       int64(binary.LittleEndian.Uint64(rec[24:])),
			Reason:    binary.LittleEndian.Uint32(rec[40:]),
			Attrs:     binary.LittleEndian.Uint32(rec[52:]),
			Name:      string(utf16.Decode(u)),
		})
	}
	return next, recs
}

// Follower reads the journal of one volume.
type Follower struct {
	Volume string // for example "C:"
	h      windows.Handle
	Data   JournalData
	Next   int64 // the position to read from next
	cache  map[uint64]string
}

// Open opens a volume ("C:") and reads the journal state.
// It fails with an access-denied error when not run as administrator.
func Open(volume string) (*Follower, error) {
	name, err := windows.UTF16PtrFromString(`\\.\` + volume)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, fmt.Errorf("open volume %s: %w", volume, err)
	}
	f := &Follower{Volume: volume, h: h, cache: map[uint64]string{}}
	var out [56]byte
	var n uint32
	if err := windows.DeviceIoControl(h, fsctlQueryUsnJournal, nil, 0, &out[0], uint32(len(out)), &n, nil); err != nil {
		windows.CloseHandle(h)
		return nil, fmt.Errorf("query journal of %s: %w", volume, err)
	}
	f.Data = JournalData{
		ID:             binary.LittleEndian.Uint64(out[0:]),
		FirstUsn:       int64(binary.LittleEndian.Uint64(out[8:])),
		NextUsn:        int64(binary.LittleEndian.Uint64(out[16:])),
		LowestValidUsn: int64(binary.LittleEndian.Uint64(out[24:])),
		MaxUsn:         int64(binary.LittleEndian.Uint64(out[32:])),
		MaximumSize:    binary.LittleEndian.Uint64(out[40:]),
		AllocationDlta: binary.LittleEndian.Uint64(out[48:]),
	}
	f.Next = f.Data.NextUsn
	return f, nil
}

func (f *Follower) Close() error { return windows.CloseHandle(f.h) }

// Resume tries to continue from a saved position. It reports false when the
// journal is a different one or no longer reaches back that far; in that case
// the caller must rescan the volume (reading continues from "now").
func (f *Follower) Resume(savedID uint64, savedNext int64) bool {
	if savedID == 0 || savedID != f.Data.ID {
		return false
	}
	if savedNext < f.Data.LowestValidUsn || savedNext > f.Data.NextUsn {
		return false
	}
	f.Next = savedNext
	return true
}

// Poll reads everything new in the journal and returns the paths that changed.
// Paths are deduplicated. It returns ErrReset if the journal lost our position.
func (f *Follower) Poll() ([]string, error) {
	seen := map[string]struct{}{}
	var paths []string
	buf := make([]byte, 64*1024)
	for {
		in := make([]byte, 40)
		binary.LittleEndian.PutUint64(in[0:], uint64(f.Next))
		binary.LittleEndian.PutUint32(in[8:], interestingReasonMask)
		// ReturnOnlyOnClose is off on purpose: a rename's old-name record is never a close
		// record, and without it the old path would stay in the index. Duplicates are merged below.
		binary.LittleEndian.PutUint32(in[12:], 0)
		binary.LittleEndian.PutUint64(in[24:], 0) // BytesToWaitFor = 0: return at once
		binary.LittleEndian.PutUint64(in[32:], f.Data.ID)
		var n uint32
		err := windows.DeviceIoControl(f.h, fsctlReadUsnJournal, &in[0], uint32(len(in)), &buf[0], uint32(len(buf)), &n, nil)
		if err != nil {
			if errors.Is(err, errJournalEntryDeleted) || errors.Is(err, errJournalNotActive) {
				return paths, ErrReset
			}
			return paths, fmt.Errorf("read journal of %s: %w", f.Volume, err)
		}
		next, recs := Parse(buf[:n])
		for _, r := range recs {
			parent, err := f.pathOf(r.ParentFRN)
			if err != nil {
				continue // the parent is already gone; its own delete event covers this
			}
			p := parent + `\` + r.Name
			if _, dup := seen[strings.ToLower(p)]; !dup {
				seen[strings.ToLower(p)] = struct{}{}
				paths = append(paths, p)
			}
		}
		// Stop when the position did not move (nothing new) or only the header came back.
		advanced := next > f.Next
		if advanced {
			f.Next = next
		}
		if n <= 8 || !advanced {
			return paths, nil
		}
	}
}

var (
	kernel32         = syscall.NewLazyDLL("kernel32.dll")
	procOpenFileById = kernel32.NewProc("OpenFileById")
)

type fileIDDescriptor struct {
	Size uint32
	Type uint32 // 0 = FileIdType
	ID   uint64
	_    uint64 // the union is 16 bytes wide
}

// pathOf turns a file reference number into a full path (cached).
func (f *Follower) pathOf(frn uint64) (string, error) {
	if p, ok := f.cache[frn]; ok {
		return p, nil
	}
	d := fileIDDescriptor{Size: uint32(unsafe.Sizeof(fileIDDescriptor{})), ID: frn}
	const (
		fileReadAttributes = 0x80
		backupSemantics    = 0x02000000
	)
	r, _, e := procOpenFileById.Call(uintptr(f.h), uintptr(unsafe.Pointer(&d)),
		fileReadAttributes, 7 /* share all */, 0, backupSemantics)
	h := windows.Handle(r)
	if h == windows.InvalidHandle || r == 0 {
		return "", fmt.Errorf("open by id: %w", e)
	}
	defer windows.CloseHandle(h)
	var buf [1024]uint16
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil || n == 0 || int(n) >= len(buf) {
		return "", fmt.Errorf("final path: %v", err)
	}
	p := windows.UTF16ToString(buf[:n])
	p = strings.TrimPrefix(p, `\\?\`)
	if len(f.cache) > 50000 {
		f.cache = map[uint64]string{}
	}
	f.cache[frn] = p
	return p, nil
}
