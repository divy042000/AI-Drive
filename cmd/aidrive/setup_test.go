package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readJSON(t *testing.T, p string) map[string]any {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatalf("%s is not valid JSON: %v\n%s", p, err, b)
	}
	return m
}

func TestMergeKeepsOtherServersAndSettings(t *testing.T) {
	p := filepath.Join(t.TempDir(), "claude_desktop_config.json")
	os.WriteFile(p, []byte(`{"theme":"dark","mcpServers":{"other":{"command":"x"}}}`), 0o644)
	if err := mergeMCPConfig(p, `C:\bin\aidrive-mcp.exe`); err != nil {
		t.Fatal(err)
	}
	m := readJSON(t, p)
	servers := m["mcpServers"].(map[string]any)
	if servers["other"] == nil || servers["aidrive"] == nil || m["theme"] != "dark" {
		t.Errorf("merge lost something: %v", m)
	}
	if servers["aidrive"].(map[string]any)["command"] != `C:\bin\aidrive-mcp.exe` {
		t.Errorf("wrong command: %v", servers["aidrive"])
	}
	if _, err := os.Stat(p + ".bak"); err != nil {
		t.Error("the old file must be kept as .bak")
	}
	// Running it twice must not duplicate or break anything.
	if err := mergeMCPConfig(p, `C:\bin\aidrive-mcp.exe`); err != nil {
		t.Fatal(err)
	}
	if len(readJSON(t, p)["mcpServers"].(map[string]any)) != 2 {
		t.Error("a second merge changed the number of servers")
	}
}

func TestMergeCreatesMissingFileAndRefusesInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "sub", "mcp.json")
	if err := mergeMCPConfig(p, "x.exe"); err != nil {
		t.Fatal(err)
	}
	if readJSON(t, p)["mcpServers"] == nil {
		t.Error("new file has no servers")
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte(`{ this is not json`), 0o644)
	err := mergeMCPConfig(bad, "x.exe")
	if err == nil || !strings.Contains(err.Error(), "left alone") {
		t.Errorf("invalid JSON must be refused, got %v", err)
	}
	if b, _ := os.ReadFile(bad); string(b) != `{ this is not json` {
		t.Error("an invalid file must not be modified")
	}
}

func TestSafeToRemove(t *testing.T) {
	home, _ := os.UserHomeDir()
	for dir, want := range map[string]bool{
		`C:\`:                               false,
		"":                                  false,
		home:                                false,
		filepath.Join(t.TempDir(), "stuff"): false,
		`C:\Users\x\AppData\Local\AIDrive`:  true,
		`C:\ProgramData\AIDrive`:            true,
		`C:\Users\x\.aidrive`:               true,
	} {
		if got := safeToRemove(dir); got != want {
			t.Errorf("safeToRemove(%q) = %v, want %v", dir, got, want)
		}
	}
	custom := t.TempDir()
	os.WriteFile(filepath.Join(custom, "index.db"), []byte("x"), 0o644)
	if !safeToRemove(custom) {
		t.Error("a folder holding index.db is an AI-Drive data folder")
	}
}
