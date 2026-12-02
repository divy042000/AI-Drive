package mcpserver

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/format"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/projects"
	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// RelatedArgs are the arguments of the related tool.
type RelatedArgs struct {
	Path  string `json:"path" jsonschema:"absolute path of a file, folder or project"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum results (default 8, max 20)"`

	policy  *Policy
	history *learn.DB
}

const relatedDescription = `List files (or, for a folder or project, other folders) that belong with a path, each with the reason: ` +
	`used in the same sessions, a similar name, or the same folder changed at the same time. ` +
	`Use this to find "the data file for this report" or "what else I touch with this project".`

func addRelatedTool(s *mcp.Server, st *store.Store, opt Options) {
	mcp.AddTool(s, &mcp.Tool{Name: "related", Description: relatedDescription,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, Title: "Related items"}},
		func(ctx context.Context, req *mcp.CallToolRequest, a RelatedArgs) (*mcp.CallToolResult, any, error) {
			a.policy, a.history = opt.Policy, opt.History
			return opt.answer("related", func() string { return Related(st, a, time.Now()) })
		})
}

// Related runs the related tool.
func Related(st *store.Store, a RelatedArgs, now time.Time) string {
	if strings.TrimSpace(a.Path) == "" {
		return "Give the absolute path of a file, folder or project."
	}
	if !a.policy.Allows(a.Path) {
		return fmt.Sprintf("%s is outside what this agent may see (a privacy setting).", a.policy.Show(a.Path))
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 8
	}
	if limit > 20 {
		limit = 20
	}
	e := &learn.Engine{H: a.history, Idx: st.DB, CheckExists: true}
	// Ask for more than needed: some results may be filtered out by the privacy settings.
	rels, kind, err := e.Suggest(a.Path, limit*3, now)
	if err != nil {
		return "Search for related items failed: " + err.Error()
	}
	var sb strings.Builder
	n := 0
	for _, r := range rels {
		if n >= limit {
			break
		}
		if !a.policy.Allows(r.Path) {
			continue
		}
		line := fmt.Sprintf("%s | %s\n", a.policy.Show(r.Path), strings.Join(r.Reasons, "; "))
		if a.policy.Redacts(r.Path) {
			line = fmt.Sprintf("%s | %s\n", Redacted, strings.Join(r.Reasons, "; "))
		}
		if sb.Len()+len(line) > format.MaxChars {
			break
		}
		sb.WriteString(line)
		n++
	}
	if n == 0 {
		sb.WriteString("Nothing related found.")
	} else {
		fmt.Fprintf(&sb, "(related %s)", kind)
	}
	if a.history == nil {
		sb.WriteString("\n(no usage history yet, so \"used together\" evidence is missing; the user can turn it on with: aidrive learn enable)")
	}
	sb.WriteString("\n" + stamp(st, now))
	return sb.String()
}

// reorderByUse lets files the user opens often rise within one page of search results.
// A name that matches the query exactly always stays first. Cursor positions are kept
// consistent: the page holds the same items, so the numbers still add up.
func reorderByUse(h *learn.DB, pg query.Page, text string, now time.Time) query.Page {
	if h == nil || len(pg.Items) < 2 {
		return pg
	}
	paths := make([]string, len(pg.Items))
	for i, n := range pg.Items {
		paths[i] = n.Path
	}
	boost := h.Boost(paths, now)
	if len(boost) == 0 {
		return pg
	}
	text = strings.TrimSpace(text)
	idx := make([]int, len(pg.Items))
	for i := range idx {
		idx[i] = i
	}
	exact := func(i int) bool { return text != "" && strings.EqualFold(pg.Items[i].Name, text) }
	sort.SliceStable(idx, func(a, b int) bool {
		ia, ib := idx[a], idx[b]
		if exact(ia) != exact(ib) {
			return exact(ia)
		}
		return boost[pg.Items[ia].Path] > boost[pg.Items[ib].Path]
	})
	items := make([]store.Node, len(idx))
	next := append([]int(nil), pg.ItemNext...)
	sort.Ints(next) // the same set of cursor positions, in order
	for pos, i := range idx {
		items[pos] = pg.Items[i]
	}
	pg.Items, pg.ItemNext = items, next
	return pg
}

// reorderProjectsByUse puts the projects the user works in most (recently) first;
// projects with no recorded use keep their last-activity order after them.
func reorderProjectsByUse(h *learn.DB, ps []*projects.Project, now time.Time) []*projects.Project {
	if h == nil || len(ps) < 2 {
		return ps
	}
	score := map[*projects.Project]float64{}
	any := false
	for _, p := range ps {
		if s := h.BoostUnder(p.Path, now); s > 0 {
			score[p] = s
			any = true
		}
	}
	if !any {
		return ps
	}
	out := append([]*projects.Project(nil), ps...)
	sort.SliceStable(out, func(i, j int) bool { return score[out[i]] > score[out[j]] })
	return out
}
