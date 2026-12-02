// Package mcpserver exposes the index to AI agents over the Model Context Protocol.
package mcpserver

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/format"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/divy042000/AI-Drive/internal/version"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FindArgs are the arguments of the find tool.
type FindArgs struct {
	Query  string `json:"query" jsonschema:"words from the file or folder name, e.g. 'btep report' or 'billing'. Case-insensitive; every word must appear in the name."`
	Kind   string `json:"kind,omitempty" jsonschema:"'file' or 'dir' to restrict the results"`
	Ext    string `json:"ext,omitempty" jsonschema:"file extension without the dot, e.g. 'pdf'"`
	Under  string `json:"under,omitempty" jsonschema:"only look inside this folder (absolute path)"`
	Since  string `json:"since,omitempty" jsonschema:"only items modified since: '7d', '24h' or '2026-01-31'"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum results (default 15, max 50)"`
	Cursor string `json:"cursor,omitempty" jsonschema:"the cursor printed under a previous answer, to get the next results"`

	policy  *Policy
	history *learn.DB
}

// findDescription is deliberately short and plain: agents choose tools by it.
const findDescription = `Find files or folders anywhere on this computer by name, instantly, from an index. ` +
	`Use this FIRST to locate a file, document or project folder, instead of listing directories or running glob/grep over many folders. ` +
	`Matches parts of names, case-insensitive; with several words, all must appear. ` +
	`Returns full paths with size and modified date, best matches first. Each path was checked to exist just now.`

// New builds the MCP server around an open (read-only) index, with no privacy limits.
func New(st *store.Store) *mcp.Server { return NewWithOptions(st, Options{}) }

// NewWithOptions builds the server with a privacy policy and optional usage log.
func NewWithOptions(st *store.Store, opt Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{Name: "aidrive", Version: version.Version}, nil)
	mcp.AddTool(s, &mcp.Tool{
		Name:        "find",
		Description: findDescription,
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true, Title: "Find files and folders"},
	}, func(ctx context.Context, req *mcp.CallToolRequest, a FindArgs) (*mcp.CallToolResult, any, error) {
		a.policy, a.history = opt.Policy, opt.History
		return opt.answer("find", func() string { return Find(st, a, time.Now()) })
	})
	addProjectTools(s, st, opt)
	addRelatedTool(s, st, opt)
	return s
}

// Find runs the find tool and returns the answer text (always a short string, never an error:
// problems are explained in words so the agent can recover).
func Find(st *store.Store, a FindArgs, now time.Time) string {
	if strings.TrimSpace(a.Query) == "" && a.Ext == "" && a.Under == "" && a.Since == "" {
		return "Give at least a query (words from the name), or a filter such as ext, under or since."
	}
	after, err := query.ParseSince(a.Since, now)
	if err != nil {
		return err.Error()
	}
	limit := a.Limit
	if limit <= 0 {
		limit = 15
	}
	if limit > 50 {
		limit = 50
	}
	offset := 0
	if a.Cursor != "" {
		n, err := strconv.Atoi(a.Cursor)
		if err != nil || n < 0 {
			return fmt.Sprintf("Bad cursor %q: use the cursor value printed under a previous answer.", a.Cursor)
		}
		offset = n
	}
	c, err := st.Counts()
	if err != nil {
		return "The index could not be read: " + err.Error()
	}
	if c.Total() == 0 {
		return "The index is empty. Ask the user to run: aidrive scan"
	}
	page, err := query.Find(st.DB, query.Query{
		Text: a.Query, Kind: a.Kind, Ext: a.Ext, Under: a.Under,
		ModifiedAfter: after, Limit: limit, Offset: offset,
	}, now)
	if err != nil {
		return "Search failed: " + err.Error()
	}
	page = a.policy.filterPage(page)
	page = reorderByUse(a.history, page, a.Query, now)
	text, next, more := format.Result(page, format.MaxChars)
	var sb strings.Builder
	sb.WriteString(text)
	if more {
		fmt.Fprintf(&sb, "\n(more results: call find again with the same arguments and cursor \"%d\")", next)
	}
	if note := freshnessNote(st, now); note != "" {
		sb.WriteString("\n" + note)
	}
	return sb.String()
}

// freshnessNote warns when nothing is keeping the index up to date.
func freshnessNote(st *store.Store, now time.Time) string {
	alive, _ := strconv.ParseInt(st.GetMeta("last_seen_alive"), 10, 64)
	if alive == 0 {
		return "(note: the indexer is not running, so very recent changes may be missing; results were still checked to exist)"
	}
	if age := now.Sub(time.Unix(alive, 0)); age > 3*time.Minute {
		return fmt.Sprintf("(note: the indexer last reported %s ago; very recent changes may be missing)", age.Round(time.Minute))
	}
	return ""
}
