package mcpserver

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/learn"
)

func historyWith(t *testing.T, root string, groups ...[]string) *learn.DB {
	t.Helper()
	h, err := learn.OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close() })
	now := time.Now()
	var evs []learn.Event
	for gi, g := range groups {
		for s := 0; s < 3; s++ {
			for _, rel := range g {
				evs = append(evs, learn.Event{Path: filepath.Join(root, rel), TS: now.Add(-time.Duration(gi*3+s+1) * time.Hour).Unix(),
					Episode: fmt.Sprintf("g%d-s%d", gi, s), Source: "test"})
			}
		}
	}
	if _, err := h.Add(evs); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestRelatedToolShowsReasonsAndNotesMissingHistory(t *testing.T) {
	st, root := projectFixture(t)
	h := historyWith(t, root, []string{`billing\main.go`, `engine\src\lib.rs`})
	got := Related(st, RelatedArgs{Path: filepath.Join(root, `billing\main.go`), history: h}, time.Now())
	if !strings.Contains(got, filepath.Join(root, `engine\src\lib.rs`)) || !strings.Contains(got, "opened together in 3 sessions") {
		t.Errorf("related:\n%s", got)
	}
	if strings.Contains(got, "no usage history") {
		t.Errorf("history is on, so no warning expected:\n%s", got)
	}
	off := Related(st, RelatedArgs{Path: filepath.Join(root, `billing\main.go`)}, time.Now())
	if !strings.Contains(off, "no usage history") {
		t.Errorf("without history the answer must say so:\n%s", off)
	}
}

func TestRelatedToolHonoursThePrivacyPolicy(t *testing.T) {
	st, root := projectFixture(t)
	h := historyWith(t, root, []string{`billing\main.go`, `engine\src\lib.rs`, `billing\go.mod`})
	now := time.Now()
	deny := pol(root, config.Config{DenyPaths: []string{filepath.Join(root, "engine")}}, "")
	got := Related(st, RelatedArgs{Path: filepath.Join(root, `billing\main.go`), history: h, policy: deny}, now)
	if strings.Contains(got, "lib.rs") || !strings.Contains(got, "go.mod") {
		t.Errorf("a denied result leaked, or an allowed one was lost:\n%s", got)
	}
	if got := Related(st, RelatedArgs{Path: filepath.Join(root, `engine\src\lib.rs`), history: h, policy: deny}, now); !strings.Contains(got, "outside what this agent may see") {
		t.Errorf("a denied start path must be refused:\n%s", got)
	}
	redact := pol(root, config.Config{RedactPaths: []string{filepath.Join(root, "engine")}}, "")
	got = Related(st, RelatedArgs{Path: filepath.Join(root, `billing\main.go`), history: h, policy: redact}, now)
	if strings.Contains(got, "lib.rs") || !strings.Contains(got, Redacted) {
		t.Errorf("a redacted result must show <redacted>:\n%s", got)
	}
}

func TestFindRisesWithUseButExactNameStaysFirst(t *testing.T) {
	st, root := projectFixture(t)
	now := time.Now()
	// Without history: the order is whatever the search gives.
	plain := Find(st, FindArgs{Query: "go"}, now)
	// Boost whichever of the two files comes LATER without history, and require that it moves up.
	later, earlier := `billing\go.mod`, `billing\main.go`
	if strings.Index(plain, "go.mod") < strings.Index(plain, "main.go") {
		later, earlier = earlier, later
	}
	if strings.Index(plain, "go.mod") < 0 || strings.Index(plain, "main.go") < 0 {
		t.Fatalf("both files must appear:\n%s", plain)
	}
	h := historyWith(t, root, []string{later}, []string{later})
	boosted := Find(st, FindArgs{Query: "go", history: h}, now)
	if strings.Index(boosted, filepath.Base(later)) > strings.Index(boosted, filepath.Base(earlier)) {
		t.Errorf("the file in use should come first:\nplain:\n%s\nboosted:\n%s", plain, boosted)
	}
	// An exact name match always stays first, however popular the others are.
	h2 := historyWith(t, root, []string{`billing\main.go`, `billing\go.mod`}, []string{`billing\main.go`})
	exact := Find(st, FindArgs{Query: "go.mod", history: h2}, now)
	if first := strings.Split(strings.TrimSpace(exact), "\n")[0]; !strings.Contains(first, "go.mod") {
		t.Errorf("an exact match must stay first:\n%s", exact)
	}
}

func TestProjectsRiseWithUse(t *testing.T) {
	st, root := projectFixture(t)
	now := time.Now()
	order := func(h *learn.DB) []string {
		out := Projects(st, NewProjectCache(), ProjectsArgs{history: h}, now)
		var names []string
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, root) {
				names = append(names, filepath.Base(strings.SplitN(l, " |", 2)[0]))
			}
		}
		return names
	}
	base := order(nil)
	if len(base) < 2 {
		t.Fatalf("need two projects, got %v", base)
	}
	last := base[len(base)-1] // use the project that would otherwise come last
	h := historyWith(t, root, []string{last + `\x.txt`}, []string{last + `\y.txt`})
	if got := order(h); got[0] != last {
		t.Errorf("the project in use should come first: before %v, after %v", base, got)
	}
}
