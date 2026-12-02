package mcpserver

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
)

func pol(root string, cfg config.Config, cwd string) *Policy {
	if cfg.Roots == nil {
		cfg.Roots = []string{root}
	}
	return NewPolicy(cfg, cwd)
}

func TestDenyRemovesPathsFromEveryTool(t *testing.T) {
	st, root := projectFixture(t)
	p := pol(root, config.Config{DenyPaths: []string{filepath.Join(root, "engine")}}, "")
	now := time.Now()

	if got := Find(st, FindArgs{Query: "lib", policy: p}, now); strings.Contains(got, "lib.rs") {
		t.Errorf("find leaked a denied file:\n%s", got)
	}
	if got := Find(st, FindArgs{Query: "main", policy: p}, now); !strings.Contains(got, "main.go") {
		t.Errorf("find lost an allowed file:\n%s", got)
	}
	cache := NewProjectCache()
	if got := Projects(st, cache, ProjectsArgs{policy: p}, now); strings.Contains(got, "engine") || !strings.Contains(got, "billing") {
		t.Errorf("projects:\n%s", got)
	}
	if got := ProjectOf(st, cache, ProjectOfArgs{Path: filepath.Join(root, `engine\src\lib.rs`), policy: p}, now); !strings.Contains(got, "outside what this agent may see") {
		t.Errorf("project_of:\n%s", got)
	}
	if got := Overview(st, OverviewArgs{Path: filepath.Join(root, "engine"), policy: p}, now); !strings.Contains(got, "outside what this agent may see") {
		t.Errorf("overview of a denied folder:\n%s", got)
	}
	if got := Recent(st, cache, RecentArgs{Days: 7, policy: p}, now); strings.Contains(got, "engine") {
		t.Errorf("recent:\n%s", got)
	}
}

func TestRedactHidesPathsButKeepsTheShape(t *testing.T) {
	st, root := projectFixture(t)
	p := pol(root, config.Config{RedactPaths: []string{filepath.Join(root, `billing\web`)}}, "")
	now := time.Now()
	cache := NewProjectCache()

	got := Overview(st, OverviewArgs{Path: filepath.Join(root, "billing"), policy: p}, now)
	if !strings.Contains(got, Redacted) || strings.Contains(got, `web\`) {
		t.Errorf("overview should show <redacted> in place of web:\n%s", got)
	}
	got = Projects(st, cache, ProjectsArgs{Type: "node", policy: p}, now)
	if !strings.Contains(got, Redacted) || strings.Contains(got, `billing\web`) {
		t.Errorf("projects should hide the redacted project's path:\n%s", got)
	}
	got = Find(st, FindArgs{Query: "app", policy: p}, now)
	if strings.Contains(got, "app.tsx") {
		t.Errorf("find leaked a redacted name:\n%s", got)
	}
	got = ProjectOf(st, cache, ProjectOfArgs{Path: filepath.Join(root, `billing\web\app.tsx`), policy: p}, now)
	if strings.Contains(got, `billing\web`) {
		t.Errorf("project_of leaked a redacted path:\n%s", got)
	}
}

func TestProjectScopeLimitsToTheWorkingFolder(t *testing.T) {
	st, root := projectFixture(t)
	p := pol(root, config.Config{Scope: "project"}, filepath.Join(root, "engine"))
	now := time.Now()
	if got := Find(st, FindArgs{Query: "main", policy: p}, now); strings.Contains(got, "main.go") {
		t.Errorf("a file outside the working folder leaked:\n%s", got)
	}
	if got := Find(st, FindArgs{Query: "lib", policy: p}, now); !strings.Contains(got, "lib.rs") {
		t.Errorf("a file inside the working folder is missing:\n%s", got)
	}
	if got := Projects(st, NewProjectCache(), ProjectsArgs{policy: p}, now); strings.Contains(got, "billing") {
		t.Errorf("projects outside scope leaked:\n%s", got)
	}
}

func TestRootsScopeHidesAnythingOutsideTheConfiguredRoots(t *testing.T) {
	st, root := projectFixture(t)
	p := pol(root, config.Config{Roots: []string{filepath.Join(root, "engine")}}, "")
	if p.Allows(filepath.Join(root, `billing\main.go`)) || !p.Allows(filepath.Join(root, `engine\Cargo.toml`)) {
		t.Error("roots scope is wrong")
	}
	_ = st
	if !(*Policy)(nil).Allows(`C:\anything`) {
		t.Error("a nil policy must allow everything")
	}
}

func TestUsageLogHoldsNoQueriesOrPaths(t *testing.T) {
	st, root := projectFixture(t)
	logPath := filepath.Join(t.TempDir(), "usage.jsonl")
	opt := Options{UsageLog: logPath}
	res, _, err := opt.answer("find", func() string { return Find(st, FindArgs{Query: "secretword"}, time.Now()) })
	if err != nil || res == nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if !strings.Contains(s, `"tool":"find"`) || !strings.Contains(s, `"chars"`) {
		t.Errorf("usage line missing fields: %s", s)
	}
	if strings.Contains(s, "secretword") || strings.Contains(s, root) {
		t.Errorf("usage log must not hold queries or paths: %s", s)
	}
}
