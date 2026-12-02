package format

import (
	"strings"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
)

func TestSize(t *testing.T) {
	cases := map[int64]string{0: "0B", 1023: "1023B", 2048: "2KB", 5 << 20: "5.0MB", 3 << 30: "3.0GB"}
	for in, want := range cases {
		if got := Size(in); got != want {
			t.Errorf("Size(%d) = %s, want %s", in, got, want)
		}
	}
}

func TestLine(t *testing.T) {
	d := time.Date(2026, 3, 4, 12, 0, 0, 0, time.Local).Unix()
	if got := Line(store.Node{Path: `C:\a\b.txt`, Size: 2048, Modified: d}); got != `C:\a\b.txt | 2KB | 2026-03-04` {
		t.Errorf("file line: %s", got)
	}
	if got := Line(store.Node{Path: `C:\a`, Kind: store.KindDir, Modified: d}); got != `C:\a\ | dir | 2026-03-04` {
		t.Errorf("dir line: %s", got)
	}
}

func TestResultCutsAtBudgetAndGivesResumePoint(t *testing.T) {
	var p query.Page
	for i := 0; i < 50; i++ {
		p.Items = append(p.Items, store.Node{Path: `C:\` + strings.Repeat("x", 100) + string(rune('a'+i%26))})
		p.ItemNext = append(p.ItemNext, 100+i+1)
	}
	p.NextOffset = 150
	text, next, more := Result(p, 1000)
	lines := strings.Split(text, "\n")
	if len(lines) >= 50 || len(text) > 1000 {
		t.Fatalf("not cut: %d lines, %d chars", len(lines), len(text))
	}
	if !more || next != 100+len(lines) {
		t.Errorf("resume point wrong: more=%v next=%d lines=%d", more, next, len(lines))
	}
	if _, _, more := Result(query.Page{}, 1000); more {
		t.Error("an empty page has nothing more")
	}
}

func TestResultAlwaysShowsAtLeastOne(t *testing.T) {
	p := query.Page{Items: []store.Node{{Path: strings.Repeat("y", 500)}}, ItemNext: []int{1}, NextOffset: 1}
	if text, _, _ := Result(p, 10); !strings.HasPrefix(text, "yyy") {
		t.Error("a single long result must still be shown")
	}
}
