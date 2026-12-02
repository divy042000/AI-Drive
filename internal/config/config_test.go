package config

import (
	"os"
	"path/filepath"
	"testing"
)

func testCfg() Config {
	return Config{
		Roots:          []string{`C:\Users\me`, `D:\`},
		ExcludeNames:   []string{"AppData"},
		NoDescendNames: []string{"node_modules", ".git"},
		ExcludePaths:   []string{`C:\Users\me\Secret`},
		ExcludeGlobs:   []string{"*.tmp", "~$*"},
	}
}

func TestCheck(t *testing.T) {
	m := testCfg().Matcher()
	cases := []struct {
		full, name string
		dir        bool
		want       Action
	}{
		{`C:\Users\me\AppData`, "AppData", true, Skip},
		{`C:\Users\me\appdata`, "appdata", true, Skip}, // case-insensitive
		{`C:\Users\me\app\node_modules`, "node_modules", true, RecordOnly},
		{`C:\Users\me\node_modules`, "node_modules", false, Index}, // a file with that name is fine
		{`C:\Users\me\Secret`, "Secret", true, Skip},
		{`C:\Users\me\Secret\a.txt`, "a.txt", false, Skip},
		{`C:\Users\me\SecretAgent`, "SecretAgent", true, Index}, // boundary: not a prefix match
		{`C:\Users\me\x.tmp`, "x.tmp", false, Skip},
		{`C:\Users\me\~$doc.docx`, "~$doc.docx", false, Skip},
		{`C:\Users\me\Documents`, "Documents", true, Index},
	}
	for _, c := range cases {
		if got := m.Check(c.full, c.name, c.dir); got != c.want {
			t.Errorf("Check(%s) = %v, want %v", c.full, got, c.want)
		}
	}
}

func TestPathAction(t *testing.T) {
	m := testCfg().Matcher()
	cases := []struct {
		path string
		dir  bool
		want Action
	}{
		{`C:\Users\me\Documents\a.txt`, false, Index},
		{`C:\Users\me\proj\node_modules`, true, RecordOnly},         // the folder itself is recorded
		{`C:\Users\me\proj\node_modules\x\y.js`, false, Skip},      // but nothing inside it
		{`C:\Users\me\proj\.git\HEAD`, false, Skip},
		{`C:\Users\me\AppData\Local\a.txt`, false, Skip},
		{`C:\Other\file.txt`, false, Skip},                          // outside every root
		{`D:\games\readme.txt`, false, Index},                      // drive root
		{`d:\GAMES\README.TXT`, false, Index},                      // case-insensitive
		{`C:\Users\me`, true, Index},                               // the root itself
	}
	for _, c := range cases {
		if got := m.PathAction(c.path, c.dir); got != c.want {
			t.Errorf("PathAction(%s) = %v, want %v", c.path, got, c.want)
		}
	}
}

func TestLoadMergesDefaults(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte("rescan_hours = 1\nroots = [\"E:\\\\data\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := LoadFrom(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.RescanHours != 1 || len(c.Roots) != 1 || c.Roots[0] != `E:\data` {
		t.Errorf("explicit keys not applied: %+v", c)
	}
	if len(c.NoDescendNames) == 0 || c.Workers == 0 {
		t.Errorf("missing keys should keep defaults: %+v", c)
	}
}

func TestLoadMissingFile(t *testing.T) {
	c, err := LoadFrom(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil || len(c.ExcludeNames) == 0 {
		t.Fatalf("missing file should give defaults, got %v %+v", err, c)
	}
}

func TestBadFileFallsBackWithError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.toml")
	os.WriteFile(p, []byte("roots = ["), 0o644)
	if _, err := LoadFrom(p); err == nil {
		t.Fatal("expected a parse error")
	}
}

func TestWriteDefaultRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.toml")
	created, err := WriteDefault(p)
	if err != nil || !created {
		t.Fatalf("WriteDefault: %v %v", created, err)
	}
	if created, _ := WriteDefault(p); created {
		t.Error("must not overwrite an existing file")
	}
	c, err := LoadFrom(p)
	if err != nil || len(c.NoDescendNames) == 0 {
		t.Fatalf("round trip failed: %v %+v", err, c)
	}
}
