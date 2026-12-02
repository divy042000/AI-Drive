package usn

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

// rec builds one USN_RECORD_V2 exactly as Windows lays it out.
func rec(version uint16, frn, parent uint64, usn int64, reason uint32, name string) []byte {
	u := utf16.Encode([]rune(name))
	length := 60 + 2*len(u)
	padded := (length + 7) &^ 7
	b := make([]byte, padded)
	binary.LittleEndian.PutUint32(b[0:], uint32(length))
	binary.LittleEndian.PutUint16(b[4:], version)
	binary.LittleEndian.PutUint64(b[8:], frn)
	binary.LittleEndian.PutUint64(b[16:], parent)
	binary.LittleEndian.PutUint64(b[24:], uint64(usn))
	binary.LittleEndian.PutUint32(b[40:], reason)
	binary.LittleEndian.PutUint16(b[56:], uint16(2*len(u)))
	binary.LittleEndian.PutUint16(b[58:], 60)
	for i, c := range u {
		binary.LittleEndian.PutUint16(b[60+2*i:], c)
	}
	return b
}

func out(next int64, recs ...[]byte) []byte {
	b := make([]byte, 8)
	binary.LittleEndian.PutUint64(b, uint64(next))
	for _, r := range recs {
		b = append(b, r...)
	}
	return b
}

func TestParse(t *testing.T) {
	buf := out(5000,
		rec(2, 100, 5, 4000, reasonFileCreate|reasonClose, "hello.txt"),
		rec(2, 101, 5, 4100, reasonFileDelete|reasonClose, "資料_ünï.docx"),
		rec(2, 102, 6, 4200, reasonRenameNewName, "a"),
	)
	next, recs := Parse(buf)
	if next != 5000 {
		t.Errorf("next = %d", next)
	}
	if len(recs) != 3 {
		t.Fatalf("got %d records", len(recs))
	}
	if recs[0].Name != "hello.txt" || recs[0].FRN != 100 || recs[0].ParentFRN != 5 || recs[0].USN != 4000 {
		t.Errorf("record 0: %+v", recs[0])
	}
	if recs[1].Name != "資料_ünï.docx" {
		t.Errorf("unicode name: %q", recs[1].Name)
	}
	if recs[2].ParentFRN != 6 || recs[2].Reason != reasonRenameNewName {
		t.Errorf("record 2: %+v", recs[2])
	}
}

func TestParseHeaderOnly(t *testing.T) {
	next, recs := Parse(out(777))
	if next != 777 || len(recs) != 0 {
		t.Errorf("next=%d recs=%d", next, len(recs))
	}
}

func TestParseSkipsUnknownVersionsAndKeepsGoing(t *testing.T) {
	buf := out(9, rec(3, 1, 1, 1, 0, "v3.txt"), rec(2, 2, 1, 2, 0, "ok.txt"))
	_, recs := Parse(buf)
	if len(recs) != 1 || recs[0].Name != "ok.txt" {
		t.Errorf("records: %+v", recs)
	}
}

func TestParseNeverPanicsOnGarbage(t *testing.T) {
	good := out(1, rec(2, 1, 1, 1, 0, "file.txt"))
	// Truncate at every possible length, and corrupt every byte: no panic, no out-of-range read.
	for i := 0; i <= len(good); i++ {
		Parse(good[:i])
	}
	for i := range good {
		bad := append([]byte(nil), good...)
		bad[i] ^= 0xFF
		Parse(bad)
	}
	Parse(nil)
}

func TestParseRejectsBadNameBounds(t *testing.T) {
	r := rec(2, 1, 1, 1, 0, "x")
	binary.LittleEndian.PutUint16(r[56:], 4000) // name length beyond the record
	if _, recs := Parse(out(1, r)); len(recs) != 0 {
		t.Errorf("a record with an impossible name length must be skipped: %+v", recs)
	}
}

func TestResume(t *testing.T) {
	f := &Follower{Data: JournalData{ID: 42, LowestValidUsn: 100, NextUsn: 500}}
	if !f.Resume(42, 300) || f.Next != 300 {
		t.Error("a valid saved position should resume")
	}
	if f.Resume(41, 300) {
		t.Error("a different journal ID must not resume")
	}
	if f.Resume(42, 50) {
		t.Error("a position older than the journal reaches must not resume")
	}
	if f.Resume(42, 900) {
		t.Error("a position from the future must not resume")
	}
	if f.Resume(0, 300) {
		t.Error("no saved state must not resume")
	}
}
