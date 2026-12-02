// Package projects turns the flat file index into a map of projects: folders that
// hold a piece of work, found from marker files (.git, package.json, go.mod, ...)
// and from folders that are mostly documents. Everything is derived from the index
// at query time, so it is never out of step with it.
package projects

import (
	"database/sql"
	"path/filepath"
	"sort"
	"strings"
)

// Project is one detected project.
type Project struct {
	Path         string     `json:"path"`
	Name         string     `json:"name"`
	Kind         string     `json:"kind"`  // "code" or "documents"
	Types        []string   `json:"types"` // git, node, python, rust, go, dotnet, java, documents
	Languages    []Language `json:"languages,omitempty"`
	Files        int        `json:"files"`
	Size         int64      `json:"size"`
	LastActivity int64      `json:"last_activity"` // unix seconds, including nested projects
	Parent       string     `json:"parent,omitempty"`
	Children     []string   `json:"children,omitempty"`
}

// Language is a language and how many of the project's files use it.
type Language struct {
	Name  string `json:"name"`
	Files int    `json:"files"`
}

// markers maps a marker file or folder name (lower-case) to a project type.
var markers = map[string]string{
	".git":             "git",
	"package.json":     "node",
	"pyproject.toml":   "python",
	"requirements.txt": "python",
	"setup.py":         "python",
	"pom.xml":          "java",
	"build.gradle":     "java",
	"build.gradle.kts": "java",
	"cargo.toml":       "rust",
	"go.mod":           "go",
}

// markerExts are marker file extensions.
var markerExts = map[string]string{"sln": "dotnet", "csproj": "dotnet", "fsproj": "dotnet"}

// ignoredSegments are folder names inside which nothing counts as a project:
// package caches, tool data and build output are machine-made.
var ignoredSegments = map[string]bool{
	"node_modules": true, ".cargo": true, ".rustup": true, ".nuget": true, ".m2": true,
	".npm": true, "npm-cache": true, ".gradle": true, ".cache": true, ".git": true,
	".vscode": true, ".cursor": true, ".claude": true, ".idea": true, "site-packages": true,
	"__pycache__": true, ".venv": true, "venv": true, "target": true, "dist": true,
	"vendor": true, ".conda": true, "$recycle.bin": true,
}

// ignoredPairs are two-folder sequences that mark a cache (for example go\pkg\mod).
var ignoredPairs = [][2]string{{"go", "pkg"}}

// libraryFolders are well-known personal folders: they hold many documents but are not a project.
var libraryFolders = map[string]bool{
	"downloads": true, "desktop": true, "pictures": true, "videos": true, "music": true,
	"documents": true, "my pictures": true, "my music": true, "my videos": true, "temp": true,
	"scanned documents": true, "onedrive": true,
}

var docExts = map[string]bool{
	"doc": true, "docx": true, "pdf": true, "xls": true, "xlsx": true, "ppt": true, "pptx": true,
	"odt": true, "ods": true, "odp": true, "rtf": true, "csv": true,
}

var languages = map[string]string{
	"go": "Go", "py": "Python", "js": "JavaScript", "mjs": "JavaScript", "cjs": "JavaScript", "jsx": "JavaScript",
	"ts": "TypeScript", "tsx": "TypeScript", "rs": "Rust", "java": "Java", "kt": "Kotlin", "c": "C", "h": "C",
	"cpp": "C++", "cc": "C++", "hpp": "C++", "cs": "C#", "html": "HTML", "css": "CSS", "swift": "Swift",
	"rb": "Ruby", "php": "PHP", "sh": "Shell", "ps1": "PowerShell", "sql": "SQL", "dart": "Dart",
	"v": "Verilog", "vhd": "VHDL", "m": "MATLAB", "r": "R", "ino": "Arduino",
}

// IgnoredPath reports whether a path lies inside a cache or tool folder.
func IgnoredPath(p string) bool {
	segs := strings.Split(strings.ToLower(filepath.ToSlash(p)), "/")
	for i, s := range segs {
		if ignoredSegments[s] {
			return true
		}
		for _, pair := range ignoredPairs {
			if s == pair[0] && i+1 < len(segs) && segs[i+1] == pair[1] {
				return true
			}
		}
	}
	return false
}

type dirAgg struct {
	files, docs int
	size        int64
	mod         int64
	exts        map[string]int
}

func lower(p string) string { return strings.ToLower(filepath.Clean(p)) }

// Scan detects every project in the index.
func Scan(db *sql.DB) ([]*Project, error) {
	byDir := map[string]*Project{} // lower-case path -> project

	// Pass 1: marker files and folders.
	rows, err := db.Query(`SELECT path, name, ext FROM node
		WHERE name IN ('.git','package.json','pyproject.toml','requirements.txt','setup.py','pom.xml',
		               'build.gradle','build.gradle.kts','Cargo.toml','go.mod')
		   OR ext IN ('sln','csproj','fsproj')`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var path, name, ext string
		if err := rows.Scan(&path, &name, &ext); err != nil {
			rows.Close()
			return nil, err
		}
		typ, ok := markers[strings.ToLower(name)]
		if !ok {
			typ, ok = markerExts[ext]
		}
		if !ok {
			continue
		}
		dir := filepath.Dir(path)
		if IgnoredPath(dir) || libraryFolders[strings.ToLower(filepath.Base(dir))] {
			continue
		}
		key := lower(dir)
		p := byDir[key]
		if p == nil {
			p = &Project{Path: dir, Name: filepath.Base(dir), Kind: "code"}
			byDir[key] = p
		}
		p.addType(typ)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	// Pass 2: per-folder totals of the files directly inside each folder.
	aggs := map[string]*dirAgg{}
	dirPath := map[string]string{} // lower-case -> original path
	frows, err := db.Query(`SELECT path, ext, size, modified, kind FROM node WHERE kind IN (0, 1)`)
	if err != nil {
		return nil, err
	}
	for frows.Next() {
		var path, ext string
		var size, mod int64
		var kind int
		if err := frows.Scan(&path, &ext, &size, &mod, &kind); err != nil {
			frows.Close()
			return nil, err
		}
		if kind == 1 {
			dirPath[lower(path)] = path
			continue
		}
		dir := filepath.Dir(path)
		key := lower(dir)
		a := aggs[key]
		if a == nil {
			a = &dirAgg{exts: map[string]int{}}
			aggs[key] = a
			if _, ok := dirPath[key]; !ok {
				dirPath[key] = dir
			}
		}
		a.files++
		a.size += size
		if mod > a.mod {
			a.mod = mod
		}
		a.exts[ext]++
		if docExts[ext] {
			a.docs++
		}
	}
	if err := frows.Close(); err != nil {
		return nil, err
	}

	nearest := func(key string) *Project {
		for {
			if p, ok := byDir[key]; ok {
				return p
			}
			parent := lower(filepath.Dir(key))
			if parent == key || parent == "." {
				return nil
			}
			key = parent
		}
	}

	// Document projects: folders mostly made of documents, outside any code project.
	var candidates []string
	for key, a := range aggs {
		if a.files >= 8 && a.docs*100 >= a.files*70 {
			candidates = append(candidates, key)
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return len(candidates[i]) < len(candidates[j]) })
	for _, key := range candidates {
		dir := dirPath[key]
		if IgnoredPath(dir) || libraryFolders[strings.ToLower(filepath.Base(dir))] || nearest(key) != nil {
			continue
		}
		byDir[key] = &Project{Path: dir, Name: filepath.Base(dir), Kind: "documents", Types: []string{"documents"}}
	}

	// Add each folder's totals to the nearest project that contains it.
	langCount := map[*Project]map[string]int{}
	for key, a := range aggs {
		p := nearest(key)
		if p == nil || IgnoredPath(dirPath[key]) {
			continue
		}
		p.Files += a.files
		p.Size += a.size
		if a.mod > p.LastActivity {
			p.LastActivity = a.mod
		}
		lc := langCount[p]
		if lc == nil {
			lc = map[string]int{}
			langCount[p] = lc
		}
		for ext, n := range a.exts {
			if l, ok := languages[ext]; ok {
				lc[l] += n
			}
		}
	}

	out := make([]*Project, 0, len(byDir))
	for key, p := range byDir {
		for l, n := range langCount[p] {
			p.Languages = append(p.Languages, Language{Name: l, Files: n})
		}
		sort.Slice(p.Languages, func(i, j int) bool {
			if p.Languages[i].Files != p.Languages[j].Files {
				return p.Languages[i].Files > p.Languages[j].Files
			}
			return p.Languages[i].Name < p.Languages[j].Name
		})
		if len(p.Languages) > 3 {
			p.Languages = p.Languages[:3]
		}
		sort.Strings(p.Types)
		// Parent: the nearest project above this one.
		if parent := nearest(lower(filepath.Dir(key))); parent != nil && parent != p && lower(filepath.Dir(key)) != key {
			p.Parent = parent.Path
		}
		out = append(out, p)
	}
	byPath := map[string]*Project{}
	for _, p := range out {
		byPath[lower(p.Path)] = p
	}
	for _, p := range out {
		if p.Parent != "" {
			if par := byPath[lower(p.Parent)]; par != nil {
				par.Children = append(par.Children, p.Path)
			}
		}
	}
	// A parent's last activity includes its nested projects (deepest first).
	sort.Slice(out, func(i, j int) bool { return len(out[i].Path) > len(out[j].Path) })
	for _, p := range out {
		if par := byPath[lower(p.Parent)]; p.Parent != "" && par != nil && p.LastActivity > par.LastActivity {
			par.LastActivity = p.LastActivity
		}
	}
	for _, p := range out {
		sort.Strings(p.Children)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].LastActivity != out[j].LastActivity {
			return out[i].LastActivity > out[j].LastActivity
		}
		return out[i].Path < out[j].Path
	})
	return out, nil
}

func (p *Project) addType(t string) {
	for _, x := range p.Types {
		if x == t {
			return
		}
	}
	p.Types = append(p.Types, t)
}

// Filter narrows a project list.
type Filter struct {
	Type      string // git, node, python, rust, go, dotnet, java, documents
	Language  string // case-insensitive
	Name      string // words that must all appear in the name or path
	SinceUnix int64  // last activity at or after this time
}

// Apply returns the projects that match f, in the same order.
func Apply(ps []*Project, f Filter) []*Project {
	var out []*Project
	words := strings.Fields(strings.ToLower(f.Name))
next:
	for _, p := range ps {
		if f.Type != "" {
			ok := false
			for _, t := range p.Types {
				if strings.EqualFold(t, f.Type) {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		if f.Language != "" {
			ok := false
			for _, l := range p.Languages {
				if strings.EqualFold(l.Name, f.Language) {
					ok = true
				}
			}
			if !ok {
				continue
			}
		}
		if f.SinceUnix > 0 && p.LastActivity < f.SinceUnix {
			continue
		}
		hay := strings.ToLower(p.Name)
		for _, w := range words {
			if !strings.Contains(hay, w) {
				continue next
			}
		}
		out = append(out, p)
	}
	return out
}

// Of returns the innermost project that contains path, or nil.
func Of(ps []*Project, path string) *Project {
	key := lower(path)
	var best *Project
	for _, p := range ps {
		pk := lower(p.Path)
		if key == pk || strings.HasPrefix(key, pk+`\`) {
			if best == nil || len(p.Path) > len(best.Path) {
				best = p
			}
		}
	}
	return best
}
