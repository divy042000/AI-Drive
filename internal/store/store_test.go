package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "index.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func put(t *testing.T, s *Store, gen int64, nodes ...Node) {
	t.Helper()
	w := s.NewWriter()
	for _, n := range nodes {
		if n.Name == "" {
			n.Name = filepath.Base(n.Path)
		}
		n.Gen = gen
		n.Depth = Depth(n.Path)
		if err := w.Upsert(n); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestUpsertIsCaseInsensitiveOnPath(t *testing.T) {
	s := open(t)
	put(t, s, 1, Node{Path: `C:\Work\Report.txt`, Size: 1})
	put(t, s, 2, Node{Path: `c:\work\report.TXT`, Size: 2})
	c, _ := s.Counts()
	if c.Total() != 1 {
		t.Fatalf("want 1 row, got %d", c.Total())
	}
}

func TestDeleteTreeBoundary(t *testing.T) {
	s := open(t)
	put(t, s, 1,
		Node{Path: `C:\a`, Kind: KindDir},
		Node{Path: `C:\a\b.txt`},
		Node{Path: `C:\a\sub`, Kind: KindDir},
		Node{Path: `C:\a\sub\deeper`, Kind: KindDir},
		Node{Path: `C:\a\sub\deeper\c.txt`},
		Node{Path: `C:\ab`, Kind: KindDir}, // shares the prefix "C:\a" but is a different folder
		Node{Path: `C:\ab\keep.txt`},
		Node{Path: `C:\a.txt`},
	)
	n, err := s.DeleteTree(`C:\A`) // different case on purpose
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("deleted %d rows, want 5", n)
	}
	if s.Has(`C:\a\sub\deeper\c.txt`) {
		t.Error("a file three levels down survived")
	}
	if !s.Has(`C:\ab\keep.txt`) || !s.Has(`C:\a.txt`) {
		t.Error("deleted something outside the folder")
	}
}

func TestDeleteStale(t *testing.T) {
	s := open(t)
	put(t, s, 1, Node{Path: `C:\r\old.txt`}, Node{Path: `C:\r\same.txt`}, Node{Path: `C:\other\x.txt`})
	put(t, s, 2, Node{Path: `C:\r\same.txt`}, Node{Path: `C:\r\new.txt`})
	if _, err := s.DeleteStale(`C:\r`, 2); err != nil {
		t.Fatal(err)
	}
	if s.Has(`C:\r\old.txt`) {
		t.Error("old.txt should be gone")
	}
	if !s.Has(`C:\r\same.txt`) || !s.Has(`C:\r\new.txt`) || !s.Has(`C:\other\x.txt`) {
		t.Error("deleted too much")
	}
}

func TestDeleteOutside(t *testing.T) {
	s := open(t)
	put(t, s, 1, Node{Path: `C:\keep\a`}, Node{Path: `D:\keep2\b`}, Node{Path: `C:\drop\c`})
	if _, err := s.DeleteOutside([]string{`C:\keep`, `D:\keep2`}); err != nil {
		t.Fatal(err)
	}
	if s.Has(`C:\drop\c`) || !s.Has(`C:\keep\a`) || !s.Has(`D:\keep2\b`) {
		t.Error("DeleteOutside kept or removed the wrong rows")
	}
}

func TestMigrateTwiceAndReadOnly(t *testing.T) {
	p := filepath.Join(t.TempDir(), "index.db")
	s, err := Open(p, false)
	if err != nil {
		t.Fatal(err)
	}
	put(t, s, 1, Node{Path: `C:\x`})
	s.Close()
	s, err = Open(p, false) // reopening must not re-run the migration
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	ro, err := Open(p, true)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if !ro.Has(`C:\x`) {
		t.Error("read-only handle can't see data")
	}
	if _, err := ro.DB.Exec(`DELETE FROM node`); err == nil {
		t.Error("read-only handle must refuse writes")
	}
}

func TestMetaAndGen(t *testing.T) {
	s := open(t)
	g1, _ := s.NextGen()
	g2, _ := s.NextGen()
	if g2 != g1+1 {
		t.Errorf("gen %d then %d", g1, g2)
	}
	s.SetMeta("k", "v")
	if s.GetMeta("k") != "v" || s.GetMeta("missing") != "" {
		t.Error("meta round trip failed")
	}
}

func TestFTSStaysInSync(t *testing.T) {
	s := open(t)
	put(t, s, 1, Node{Path: `C:\x\quarterly_report.xlsx`})
	count := func(term string) int {
		var n int
		s.DB.QueryRow(`SELECT COUNT(*) FROM node_fts WHERE node_fts MATCH ?`, `"`+term+`"`).Scan(&n)
		return n
	}
	if count("quarterly") != 1 || count("PORT") != 1 { // substring and case-insensitive
		t.Fatal("trigram index did not find the name")
	}
	s.DeleteTree(`C:\x`)
	if count("quarterly") != 0 {
		t.Error("search index still has a deleted file")
	}
}

func TestUpgradeFromSchema1AddsIndexes(t *testing.T) {
	p := filepath.Join(t.TempDir(), "index.db")
	raw, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(migrations[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(`INSERT INTO meta(key,value) VALUES('schema_version','1')`); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	s, err := Open(p, false) // must apply migration 2 and keep working
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var n int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name IN ('node_ext_modified','node_modified')`).Scan(&n); err != nil || n != 2 {
		t.Errorf("indexes after upgrade = %d (err %v), want 2", n, err)
	}
	if v := s.GetMeta("schema_version"); v != "2" {
		t.Errorf("schema_version = %q", v)
	}
}
