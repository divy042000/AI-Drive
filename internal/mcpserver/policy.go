package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Redacted is what an agent sees in place of a redacted path.
const Redacted = "<redacted>"

// Policy decides what an agent may see. A nil *Policy allows everything.
// It is enforced inside every tool, so a path that is denied never reaches the agent.
type Policy struct {
	deny   []string
	redact []string
	scope  string // "roots", "project" or "machine"
	roots  []string
	cwd    string
}

func norm(p string) string {
	return strings.ToLower(strings.TrimRight(filepath.Clean(p), `\/`))
}

func normAll(in []string) []string {
	var out []string
	for _, p := range in {
		if strings.TrimSpace(p) != "" {
			out = append(out, norm(p))
		}
	}
	return out
}

// NewPolicy builds the policy from the settings. cwd is the folder the agent was started in
// (used by the "project" scope).
func NewPolicy(cfg config.Config, cwd string) *Policy {
	scope := strings.ToLower(strings.TrimSpace(cfg.Scope))
	switch scope {
	case "project", "machine", "roots":
	default:
		scope = "roots"
	}
	return &Policy{
		deny: normAll(cfg.DenyPaths), redact: normAll(cfg.RedactPaths),
		scope: scope, roots: normAll(cfg.Roots), cwd: norm(cwd),
	}
}

func under(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, folder+`\`)
}

func underAny(path string, folders []string) bool {
	for _, f := range folders {
		if under(path, f) {
			return true
		}
	}
	return false
}

// Allows reports whether the agent may see this path at all.
func (p *Policy) Allows(path string) bool {
	if p == nil {
		return true
	}
	n := norm(path)
	if underAny(n, p.deny) {
		return false
	}
	switch p.scope {
	case "project":
		return p.cwd != "" && under(n, p.cwd)
	case "roots":
		return len(p.roots) == 0 || underAny(n, p.roots)
	}
	return true
}

// Redacts reports whether the path must be hidden behind <redacted>.
func (p *Policy) Redacts(path string) bool {
	return p != nil && underAny(norm(path), p.redact)
}

// Show returns the path as the agent may see it.
func (p *Policy) Show(path string) string {
	if p.Redacts(path) {
		return Redacted
	}
	return path
}

// Scope returns the active scope name.
func (p *Policy) Scope() string {
	if p == nil {
		return "machine"
	}
	return p.scope
}

// filterPage removes denied results from a search page and hides redacted ones.
// The cursor positions stay aligned with the items that remain.
func (p *Policy) filterPage(pg query.Page) query.Page {
	if p == nil {
		return pg
	}
	var items []store.Node
	var next []int
	for i, n := range pg.Items {
		if !p.Allows(n.Path) {
			continue
		}
		if p.Redacts(n.Path) {
			n.Path, n.Name = Redacted, Redacted
		}
		items = append(items, n)
		next = append(next, pg.ItemNext[i])
	}
	pg.Items, pg.ItemNext = items, next
	return pg
}

// Options configure a server.
type Options struct {
	Policy   *Policy   // nil allows everything
	UsageLog string    // file that receives one JSON line per tool call (no queries, no paths); "" disables it
	History  *learn.DB // opt-in access history (read-only); nil when learning is off
}

// answer runs one tool, records its use and wraps the text as a tool result.
func (o Options) answer(tool string, f func() string) (*mcp.CallToolResult, any, error) {
	t0 := time.Now()
	text := f()
	o.record(tool, len(text), time.Since(t0))
	return textResult(text)
}

// record appends a usage line. It stores only the tool name, the answer size and the time taken,
// so the log can show how the tools are used without ever holding what was searched for.
func (o Options) record(tool string, chars int, d time.Duration) {
	if o.UsageLog == "" {
		return
	}
	line, _ := json.Marshal(map[string]any{"t": time.Now().Unix(), "tool": tool, "chars": chars, "ms": d.Milliseconds()})
	f, err := os.OpenFile(o.UsageLog, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	f.Write(append(line, '\n'))
}
