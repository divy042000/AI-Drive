package mcpserver

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/divy042000/AI-Drive/internal/format"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/projects"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ProjectsArgs are the arguments of the projects tool.
type ProjectsArgs struct {
	Type          string `json:"type,omitempty" jsonschema:"project type: git, node, python, rust, go, dotnet, java or documents"`
	Language      string `json:"language,omitempty" jsonschema:"main language, e.g. 'Go', 'Python', 'TypeScript'"`
	Name          string `json:"name,omitempty" jsonschema:"words that must appear in the project name"`
	SinceDays     int    `json:"since_days,omitempty" jsonschema:"only projects with activity in the last N days"`
	IncludeNested bool   `json:"include_nested,omitempty" jsonschema:"also list projects nested inside others (shown automatically when you filter by type or language)"`
	Limit         int    `json:"limit,omitempty" jsonschema:"maximum results (default 15, max 50)"`

	policy  *Policy
	history *learn.DB
}

// ProjectOfArgs are the arguments of the project_of tool.
type ProjectOfArgs struct {
	Path string `json:"path" jsonschema:"absolute path of a file or folder"`

	policy *Policy
}

// RecentArgs are the arguments of the recent tool.
type RecentArgs struct {
	Days  int `json:"days,omitempty" jsonschema:"look back this many days (default 14)"`
	Limit int `json:"limit,omitempty" jsonschema:"maximum results (default 15, max 50)"`

	policy *Policy
}

// OverviewArgs are the arguments of the overview tool.
type OverviewArgs struct {
	Path  string `json:"path" jsonschema:"absolute path of a folder or project"`
	Depth int    `json:"depth,omitempty" jsonschema:"how many levels to show (default 1, max 3)"`

	policy *Policy
}

const (
	projectsDescription = `List the user's projects (code repositories and document folders) with type, main languages, size and last activity. ` +
		`Use this to answer "which of my projects use X" or "what was I working on", instead of searching folder by folder.`
	projectOfDescription = `Tell which project a file or folder belongs to, with a short summary of that project. ` +
		`Use this when you have a path and need to know what it is part of.`
	recentDescription = `Show what the user changed most recently: projects and other folders, newest first. ` +
		`Use this for "what was I working on", "my latest work" or "recent files".`
	overviewDescription = `Show the layout of a folder or project in one answer: sub-folders, files and key files (README, package.json, go.mod ...). ` +
		`Use this instead of listing directories one at a time.`
)

// ProjectCache keeps the detected projects for a short time: detection reads the whole index.
type ProjectCache struct {
	mu   sync.Mutex
	at   time.Time
	list []*projects.Project
}

const ProjectCacheTTL = 20 * time.Second

func (c *ProjectCache) get(st *store.Store, now time.Time) ([]*projects.Project, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.list != nil && now.Sub(c.at) < ProjectCacheTTL {
		return c.list, nil
	}
	ps, err := projects.Scan(st.DB)
	if err != nil {
		return nil, err
	}
	c.list, c.at = ps, now
	return ps, nil
}

func textResult(s string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}, nil, nil
}

// NewProjectCache returns an empty cache for the project tools.
func NewProjectCache() *ProjectCache { return &ProjectCache{} }

func addProjectTools(s *mcp.Server, st *store.Store, opt Options) {
	cache := NewProjectCache()
	ro := func(title string) *mcp.ToolAnnotations { return &mcp.ToolAnnotations{ReadOnlyHint: true, Title: title} }
	mcp.AddTool(s, &mcp.Tool{Name: "projects", Description: projectsDescription, Annotations: ro("List projects")},
		func(ctx context.Context, req *mcp.CallToolRequest, a ProjectsArgs) (*mcp.CallToolResult, any, error) {
			a.policy, a.history = opt.Policy, opt.History
			return opt.answer("projects", func() string { return Projects(st, cache, a, time.Now()) })
		})
	mcp.AddTool(s, &mcp.Tool{Name: "project_of", Description: projectOfDescription, Annotations: ro("Project of a path")},
		func(ctx context.Context, req *mcp.CallToolRequest, a ProjectOfArgs) (*mcp.CallToolResult, any, error) {
			a.policy = opt.Policy
			return opt.answer("project_of", func() string { return ProjectOf(st, cache, a, time.Now()) })
		})
	mcp.AddTool(s, &mcp.Tool{Name: "recent", Description: recentDescription, Annotations: ro("Recent work")},
		func(ctx context.Context, req *mcp.CallToolRequest, a RecentArgs) (*mcp.CallToolResult, any, error) {
			a.policy = opt.Policy
			return opt.answer("recent", func() string { return Recent(st, cache, a, time.Now()) })
		})
	mcp.AddTool(s, &mcp.Tool{Name: "overview", Description: overviewDescription, Annotations: ro("Folder overview")},
		func(ctx context.Context, req *mcp.CallToolRequest, a OverviewArgs) (*mcp.CallToolResult, any, error) {
			a.policy = opt.Policy
			return opt.answer("overview", func() string { return Overview(st, a, time.Now()) })
		})
}

func clampLimit(n int) int {
	if n <= 0 {
		return 15
	}
	if n > 50 {
		return 50
	}
	return n
}

// stamp is the freshness line every project answer ends with.
func stamp(st *store.Store, now time.Time) string {
	var latest int64
	for _, k := range []string{"last_scan_at", "last_event_at"} {
		if v, _ := strconv.ParseInt(st.GetMeta(k), 10, 64); v > latest {
			latest = v
		}
	}
	s := "indexed_at: never"
	if latest > 0 {
		s = "indexed_at: " + time.Unix(latest, 0).Format("2006-01-02 15:04")
	}
	if note := freshnessNote(st, now); note != "" {
		s += " " + note
	}
	return s
}

func day(unix int64) string {
	if unix <= 0 {
		return "unknown"
	}
	return time.Unix(unix, 0).Format("2006-01-02")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func describe(p *projects.Project, pol *Policy) string {
	var langs []string
	for _, l := range p.Languages {
		langs = append(langs, l.Name)
	}
	s := fmt.Sprintf("%s | %s", pol.Show(p.Path), strings.Join(p.Types, ","))
	if len(langs) > 0 {
		s += " | " + strings.Join(langs, ", ")
	}
	s += fmt.Sprintf(" | %d files, %s | active %s", p.Files, format.Size(p.Size), day(p.LastActivity))
	if p.Parent != "" {
		if pol.Redacts(p.Parent) {
			s += " | inside " + Redacted
		} else {
			s += " | inside " + filepath.Base(p.Parent)
		}
	}
	if len(p.Children) > 0 {
		s += fmt.Sprintf(" | %d nested", len(p.Children))
	}
	return s
}

func prepared(st *store.Store, cache *ProjectCache, now time.Time) ([]*projects.Project, string) {
	c, err := st.Counts()
	if err != nil {
		return nil, "The index could not be read: " + err.Error()
	}
	if c.Total() == 0 {
		return nil, "The index is empty. Ask the user to run: aidrive scan"
	}
	ps, err := cache.get(st, now)
	if err != nil {
		return nil, "Project detection failed: " + err.Error()
	}
	return ps, ""
}

// Projects runs the projects tool.
func Projects(st *store.Store, cache *ProjectCache, a ProjectsArgs, now time.Time) string {
	ps, msg := prepared(st, cache, now)
	if msg != "" {
		return msg
	}
	f := projects.Filter{Type: a.Type, Language: a.Language, Name: a.Name}
	if a.SinceDays > 0 {
		f.SinceUnix = now.AddDate(0, 0, -a.SinceDays).Unix()
	}
	all := projects.Apply(ps, f)
	showNested := a.IncludeNested || a.Type != "" || a.Language != "" || a.Name != ""
	hidden := 0
	var live []*projects.Project
	for _, p := range all {
		if p.Parent != "" && !showNested {
			hidden++
			continue
		}
		if a.policy.Allows(p.Path) && exists(p.Path) {
			live = append(live, p)
		}
	}
	if len(live) == 0 {
		return "No projects match. Try fewer filters. " + stamp(st, now)
	}
	live = reorderProjectsByUse(a.history, live, now)
	limit := clampLimit(a.Limit)
	var sb strings.Builder
	shown := 0
	for _, p := range live {
		if shown >= limit {
			break
		}
		line := describe(p, a.policy) + "\n"
		if sb.Len()+len(line) > format.MaxChars {
			break
		}
		sb.WriteString(line)
		shown++
	}
	if shown < len(live) {
		fmt.Fprintf(&sb, "(%d more not shown; add a filter such as type, language, name or since_days)\n", len(live)-shown)
	}
	if hidden > 0 {
		fmt.Fprintf(&sb, "(%d nested projects hidden; set include_nested, or filter by type or language, to see them)\n", hidden)
	}
	sb.WriteString(stamp(st, now))
	return sb.String()
}

// ProjectOf runs the project_of tool.
func ProjectOf(st *store.Store, cache *ProjectCache, a ProjectOfArgs, now time.Time) string {
	if strings.TrimSpace(a.Path) == "" {
		return "Give the absolute path of a file or folder."
	}
	ps, msg := prepared(st, cache, now)
	if msg != "" {
		return msg
	}
	path := filepath.Clean(a.Path)
	if !a.policy.Allows(path) {
		return fmt.Sprintf("%s is outside what this agent may see (a privacy setting).", a.policy.Show(path))
	}
	if !exists(path) {
		return fmt.Sprintf("%s does not exist (it may have been moved or deleted). %s", path, stamp(st, now))
	}
	p := projects.Of(ps, path)
	if p != nil && !a.policy.Allows(p.Path) {
		p = nil
	}
	if p == nil {
		return fmt.Sprintf("%s is not inside any detected project (no .git, package.json, go.mod or similar above it). %s", path, stamp(st, now))
	}
	var sb strings.Builder
	sb.WriteString(describe(p, a.policy) + "\n")
	if line := ReadmeExcerpt(p.Path); line != "" && !a.policy.Redacts(p.Path) {
		sb.WriteString("about: " + line + "\n")
	}
	for _, c := range p.Children {
		if !a.policy.Allows(c) {
			continue
		}
		fmt.Fprintf(&sb, "nested project: %s\n", a.policy.Show(c))
	}
	sb.WriteString(stamp(st, now))
	return sb.String()
}

// Recent runs the recent tool.
func Recent(st *store.Store, cache *ProjectCache, a RecentArgs, now time.Time) string {
	ps, msg := prepared(st, cache, now)
	if msg != "" {
		return msg
	}
	days := a.Days
	if days <= 0 {
		days = 14
	}
	since := now.AddDate(0, 0, -days).Unix()
	limit := clampLimit(a.Limit)
	var sb strings.Builder
	n := 0
	for _, p := range ps { // newest first
		if p.LastActivity < since || n >= limit {
			break
		}
		if !a.policy.Allows(p.Path) || !exists(p.Path) {
			continue
		}
		fmt.Fprintf(&sb, "project: %s\n", describe(p, a.policy))
		n++
	}
	// Folders outside every project that changed recently.
	rows, err := st.DB.Query(`SELECT path, modified FROM node WHERE kind = 1 AND modified >= ? ORDER BY modified DESC LIMIT 400`, since)
	if err == nil {
		defer rows.Close()
		for rows.Next() && n < limit {
			var path string
			var mod int64
			if rows.Scan(&path, &mod) != nil {
				continue
			}
			if projects.IgnoredPath(path) || !a.policy.Allows(path) || projects.Of(ps, path) != nil || !exists(path) {
				continue
			}
			line := fmt.Sprintf("folder: %s | changed %s\n", a.policy.Show(path), day(mod))
			if sb.Len()+len(line) > format.MaxChars {
				break
			}
			sb.WriteString(line)
			n++
		}
	}
	if n == 0 {
		return fmt.Sprintf("Nothing changed in the last %d days. %s", days, stamp(st, now))
	}
	sb.WriteString(stamp(st, now))
	return sb.String()
}

// keyFiles are names worth pointing out in an overview.
var keyFiles = map[string]bool{
	"readme.md": true, "readme": true, "readme.txt": true, "package.json": true, "go.mod": true,
	"cargo.toml": true, "pyproject.toml": true, "requirements.txt": true, "makefile": true,
	"dockerfile": true, "pom.xml": true, "claude.md": true, "license": true,
}

const overviewMaxChars = 3800 // about 1,000 tokens

// Overview runs the overview tool.
func Overview(st *store.Store, a OverviewArgs, now time.Time) string {
	if strings.TrimSpace(a.Path) == "" {
		return "Give the absolute path of a folder or project."
	}
	dir := filepath.Clean(a.Path)
	if !a.policy.Allows(dir) {
		return fmt.Sprintf("%s is outside what this agent may see (a privacy setting).", a.policy.Show(dir))
	}
	fi, err := os.Stat(dir)
	if err != nil || !fi.IsDir() {
		return fmt.Sprintf("%s is not an existing folder. %s", dir, stamp(st, now))
	}
	depth := a.Depth
	if depth <= 0 {
		depth = 1
	}
	if depth > 3 {
		depth = 3
	}
	base := store.Depth(dir)
	lo, hi := strings.TrimRight(dir, `\`)+`\`, strings.TrimRight(dir, `\`)+`]`
	rows, err := st.DB.Query(`SELECT path, name, kind, size, modified, depth FROM node
		WHERE path >= ? AND path < ? AND depth > ? AND depth <= ?`, lo, hi, base, base+depth)
	if err != nil {
		return "Overview failed: " + err.Error()
	}
	type item struct {
		path, name string
		kind       int
		size, mod  int64
		depth      int
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.path, &it.name, &it.kind, &it.size, &it.mod, &it.depth) == nil && !projects.IgnoredPath(it.path) && a.policy.Allows(it.path) {
			items = append(items, it)
		}
	}
	rows.Close()
	if len(items) == 0 {
		return fmt.Sprintf("%s has nothing in the index (it may be excluded or empty). %s", dir, stamp(st, now))
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if (a.kind == store.KindDir) != (b.kind == store.KindDir) {
			return a.kind == store.KindDir
		}
		return strings.ToLower(a.path) < strings.ToLower(b.path)
	})
	var sb strings.Builder
	fmt.Fprintf(&sb, "%s\n", a.policy.Show(dir))
	var keys []string
	shown := 0
	for _, it := range items {
		if keyFiles[strings.ToLower(it.name)] && !a.policy.Redacts(it.path) {
			keys = append(keys, strings.TrimPrefix(it.path, dir+`\`))
		}
		rel := strings.TrimPrefix(it.path, dir+`\`)
		if a.policy.Redacts(it.path) {
			rel = Redacted
		}
		var line string
		if it.kind == store.KindDir {
			var n int
			_ = st.DB.QueryRow(`SELECT COUNT(*) FROM node WHERE ph = ?`, store.HashPath(it.path)).Scan(&n)
			line = fmt.Sprintf("%s\\ (%d items)\n", rel, n)
		} else {
			line = fmt.Sprintf("%s | %s | %s\n", rel, format.Size(it.size), day(it.mod))
		}
		if sb.Len()+len(line) > overviewMaxChars {
			break
		}
		sb.WriteString(line)
		shown++
	}
	if shown < len(items) {
		fmt.Fprintf(&sb, "(%d more not shown; ask for a sub-folder or a lower depth)\n", len(items)-shown)
	}
	if len(keys) > 0 {
		if len(keys) > 8 {
			keys = keys[:8]
		}
		fmt.Fprintf(&sb, "key files: %s\n", strings.Join(keys, ", "))
	}
	sb.WriteString(stamp(st, now))
	return sb.String()
}

// ReadmeExcerpt returns the first heading and first sentence of a project's README,
// at most 200 characters, or "" when there is none. It is the only place AI-Drive reads
// file contents; set AIDRIVE_NO_README=1 to turn it off.
func ReadmeExcerpt(dir string) string {
	if os.Getenv("AIDRIVE_NO_README") != "" {
		return ""
	}
	for _, name := range []string{"README.md", "readme.md", "README.txt", "README"} {
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 4096), 64*1024)
		var heading, para string
		for sc.Scan() && para == "" {
			line := strings.TrimSpace(sc.Text())
			switch {
			case line == "" || strings.HasPrefix(line, "!") || strings.HasPrefix(line, "[") || strings.HasPrefix(line, "<") || strings.HasPrefix(line, ">") || strings.HasPrefix(line, "---"):
			case strings.HasPrefix(line, "#"):
				if heading == "" {
					heading = strings.TrimSpace(strings.TrimLeft(line, "#"))
				}
			default:
				para = line
			}
		}
		s := strings.TrimSpace(heading + ": " + para)
		s = strings.Trim(s, ": ")
		if len(s) > 200 {
			s = s[:197] + "..."
		}
		return s
	}
	return ""
}
