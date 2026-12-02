// Package config loads AI-Drive settings and decides which paths are indexed.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the user-editable configuration (config.toml in the data folder).
type Config struct {
	// Roots are the folders (or drive roots) that get indexed.
	Roots []string `toml:"roots"`
	// ExcludeNames are directory or file names skipped entirely, anywhere.
	ExcludeNames []string `toml:"exclude_names"`
	// NoDescendNames are directories that are recorded but never entered
	// (so a project marker like .git is visible, but its insides are not).
	NoDescendNames []string `toml:"no_descend_names"`
	// ExcludePaths are absolute folders skipped entirely, with everything under them.
	ExcludePaths []string `toml:"exclude_paths"`
	// ExcludeGlobs are name patterns (for example "*.tmp") skipped entirely.
	ExcludeGlobs []string `toml:"exclude_globs"`
	// RescanHours is the interval for the safety-net rescan; 0 disables it.
	RescanHours int `toml:"rescan_hours"`
	// Workers is the number of parallel directory readers during a scan.
	Workers int `toml:"workers"`
	// DenyPaths are folders the agent can never see: they are removed from every answer.
	DenyPaths []string `toml:"deny_paths"`
	// RedactPaths are folders whose existence is shown to the agent but not their path or name.
	RedactPaths []string `toml:"redact_paths"`
	// Scope is what agent queries may see: "roots" (default, the indexed folders), "project"
	// (only the folder the agent was started in) or "machine" (everything in the index).
	Scope string `toml:"scope"`
	// Learn turns on the opt-in access history (which files you and your agents open together).
	Learn bool `toml:"learn"`
	// LearnDays is how long access history is kept; older entries are deleted. 0 means 90.
	LearnDays int `toml:"learn_days"`
}

// Default returns the built-in configuration for this machine.
func Default() Config {
	return Config{
		Roots: defaultRoots(),
		ExcludeNames: []string{
			"$recycle.bin", "system volume information", "appdata", "$windows.~bt", "$windows.~ws",
		},
		NoDescendNames: []string{
			".git", "node_modules", "__pycache__", ".venv", "venv", ".gradle", ".idea",
			"bin", "obj", "target", "dist", ".next", ".cache",
			// package caches: huge, machine-made, never what a person is looking for
			".cargo", ".rustup", ".nuget", ".m2", ".npm", ".conda",
		},
		ExcludePaths: defaultExcludePaths(),
		ExcludeGlobs: []string{"*.tmp", "~$*", "thumbs.db", "desktop.ini"},
		RescanHours:  6,
		Workers:      8,
		Scope:        "roots",
		LearnDays:    90,
	}
}

// DataDir is where the index, config and logs live. AIDRIVE_HOME overrides it.
func DataDir() string {
	if v := os.Getenv("AIDRIVE_HOME"); v != "" {
		return v
	}
	if sd := serviceDataDir(); sd != "" {
		return sd
	}
	if v := os.Getenv("LOCALAPPDATA"); v != "" {
		return filepath.Join(v, "AIDrive")
	}
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".aidrive")
}

func Path() string   { return filepath.Join(DataDir(), "config.toml") }
func DBPath() string { return filepath.Join(DataDir(), "index.db") }
func LogDir() string { return filepath.Join(DataDir(), "logs") }

// HistoryPath is the opt-in access history; it is kept apart from the index so a rebuilt index keeps it
// and "aidrive forget --all" can delete it as one file.
func HistoryPath() string { return filepath.Join(DataDir(), "history.db") }

// Load reads config.toml. Keys that are missing keep their default values.
// A missing file is not an error: the defaults are returned.
func Load() (Config, error) { return LoadFrom(Path()) }

func LoadFrom(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if _, err := toml.Decode(string(b), &c); err != nil {
		return Default(), fmt.Errorf("%s: %w", path, err)
	}
	if c.Workers < 1 {
		c.Workers = 1
	}
	return c, nil
}

// WriteDefault writes a commented default config unless one already exists.
func WriteDefault(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	var sb strings.Builder
	sb.WriteString("# AI-Drive configuration. Changes are picked up within about 10 seconds\n")
	sb.WriteString("# by a running indexer. Delete a key to go back to its default.\n\n")
	if err := toml.NewEncoder(&sb).Encode(Default()); err != nil {
		return false, err
	}
	return true, os.WriteFile(path, []byte(sb.String()), 0o644)
}

// Save writes cfg to path, replacing any existing file.
func Save(path string, cfg Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var sb strings.Builder
	sb.WriteString("# AI-Drive configuration. Changes are picked up within about 10 seconds\n")
	sb.WriteString("# by a running indexer. Delete a key to go back to its default.\n\n")
	if err := toml.NewEncoder(&sb).Encode(cfg); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

// Action says what the scanner does with an entry.
type Action int

const (
	Index      Action = iota // record it and, for folders, enter it
	RecordOnly               // record it but do not enter it
	Skip                     // ignore it completely
)

// Matcher applies the exclude rules. Build it with Config.Matcher.
type Matcher struct {
	names     map[string]struct{}
	noDescend map[string]struct{}
	paths     []string
	globs     []string
	roots     []string
}

func (c Config) Matcher() *Matcher {
	m := &Matcher{names: map[string]struct{}{}, noDescend: map[string]struct{}{}}
	for _, n := range c.ExcludeNames {
		m.names[strings.ToLower(n)] = struct{}{}
	}
	for _, n := range c.NoDescendNames {
		m.noDescend[strings.ToLower(n)] = struct{}{}
	}
	for _, p := range c.ExcludePaths {
		m.paths = append(m.paths, normalize(p))
	}
	for _, g := range c.ExcludeGlobs {
		m.globs = append(m.globs, strings.ToLower(g))
	}
	for _, r := range c.Roots {
		m.roots = append(m.roots, normalize(r))
	}
	return m
}

func normalize(p string) string {
	p = filepath.Clean(p)
	return strings.ToLower(strings.TrimRight(p, `\/`))
}

// Roots returns the normalised (lower-case) roots.
func (m *Matcher) Roots() []string { return m.roots }

// Check decides what to do with a single entry found while walking.
func (m *Matcher) Check(full, name string, isDir bool) Action {
	ln := strings.ToLower(name)
	if _, ok := m.names[ln]; ok {
		return Skip
	}
	for _, g := range m.globs {
		if ok, _ := filepath.Match(g, ln); ok {
			return Skip
		}
	}
	if len(m.paths) > 0 {
		lp := strings.ToLower(full)
		for _, p := range m.paths {
			if lp == p || strings.HasPrefix(lp, p+`\`) {
				return Skip
			}
		}
	}
	if isDir {
		if _, ok := m.noDescend[ln]; ok {
			return RecordOnly
		}
	}
	return Index
}

// RootOf returns the configured root that contains path (or equals it).
func (m *Matcher) RootOf(path string) (root string, ok bool) {
	lp := strings.ToLower(filepath.Clean(path))
	best := ""
	for _, r := range m.roots {
		if lp == r || strings.HasPrefix(lp, r+`\`) {
			if len(r) > len(best) {
				best = r
			}
		}
	}
	return best, best != ""
}

// PathAction decides what to do with a path reported by a change event,
// by checking every folder between the root and the path.
func (m *Matcher) PathAction(path string, isDir bool) Action {
	root, ok := m.RootOf(path)
	if !ok {
		return Skip
	}
	clean := filepath.Clean(path)
	if strings.ToLower(clean) == root {
		return Index
	}
	rel := strings.TrimLeft(clean[len(root):], `\/`)
	parts := strings.Split(rel, `\`)
	cur := clean[:len(clean)-len(rel)]
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		last := i == len(parts)-1
		act := m.Check(cur, part, !last || isDir)
		if act == Skip {
			return Skip
		}
		if act == RecordOnly && !last {
			return Skip // an ancestor is recorded but not entered
		}
		if last {
			return act
		}
	}
	return Index
}
