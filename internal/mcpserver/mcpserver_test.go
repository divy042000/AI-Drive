package mcpserver

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func fixture(t *testing.T, names ...string) (*store.Store, string) {
	t.Helper()
	root := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	w := st.NewWriter()
	for _, n := range names {
		p := filepath.Join(root, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("hello"), 0o644)
		w.Upsert(store.Node{Path: p, Name: filepath.Base(p), Ext: strings.TrimPrefix(filepath.Ext(p), "."), Size: 5,
			Modified: time.Now().Unix(), Depth: store.Depth(p), Gen: 1})
	}
	w.Close()
	return st, root
}

func TestFindText(t *testing.T) {
	st, root := fixture(t, `billing\invoice-2025.pdf`, `billing\notes.txt`)
	got := Find(st, FindArgs{Query: "invoice"}, time.Now())
	if !strings.Contains(got, filepath.Join(root, `billing\invoice-2025.pdf`)) {
		t.Errorf("answer lacks the path:\n%s", got)
	}
	if strings.Contains(got, "notes.txt") {
		t.Errorf("answer includes a non-match:\n%s", got)
	}
}

func TestFindGuidesTheAgent(t *testing.T) {
	st, _ := fixture(t, `a.txt`)
	now := time.Now()
	if got := Find(st, FindArgs{}, now); !strings.Contains(got, "Give at least a query") {
		t.Errorf("empty call: %q", got)
	}
	if got := Find(st, FindArgs{Query: "a", Since: "yesterday"}, now); !strings.Contains(got, "bad 'since'") {
		t.Errorf("bad since: %q", got)
	}
	if got := Find(st, FindArgs{Query: "a", Cursor: "abc"}, now); !strings.Contains(got, "Bad cursor") {
		t.Errorf("bad cursor: %q", got)
	}
	if got := Find(st, FindArgs{Query: "zzzzzz"}, now); !strings.Contains(got, "No matches") {
		t.Errorf("no match: %q", got)
	}
	empty, err := store.Open(filepath.Join(t.TempDir(), "e.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer empty.Close()
	if got := Find(empty, FindArgs{Query: "x"}, now); !strings.Contains(got, "index is empty") {
		t.Errorf("empty index: %q", got)
	}
}

func TestAnswerStaysWithinTokenBudget(t *testing.T) {
	var names []string
	for i := 0; i < 80; i++ {
		names = append(names, filepath.Join("deep", strings.Repeat("folder-", 8), "report-"+strings.Repeat("x", 30)+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt"))
	}
	st, _ := fixture(t, names...)
	got := Find(st, FindArgs{Query: "report", Limit: 50}, time.Now())
	if len(got) > 6500 { // about 1,500 tokens plus the footer
		t.Errorf("answer is %d characters, over budget", len(got))
	}
	if !strings.Contains(got, "cursor") {
		t.Errorf("a cut answer must say how to continue:\n%s", got[len(got)-200:])
	}
	// Following the cursor must not repeat what was already shown.
	i := strings.Index(got, `cursor "`)
	cursor := got[i+8 : i+8+strings.Index(got[i+8:], `"`)]
	second := Find(st, FindArgs{Query: "report", Limit: 50, Cursor: cursor}, time.Now())
	first := strings.Split(got, "\n")[0]
	if strings.Contains(second, first) {
		t.Errorf("page two repeats page one's first line")
	}
}

func TestStalenessNote(t *testing.T) {
	st, _ := fixture(t, `a.txt`)
	if got := Find(st, FindArgs{Query: "a.txt"}, time.Now()); !strings.Contains(got, "indexer is not running") {
		t.Errorf("expected a note when no indexer heartbeat exists:\n%s", got)
	}
	st.SetMeta("last_seen_alive", strconv.FormatInt(time.Now().Unix(), 10))
	if got := Find(st, FindArgs{Query: "a.txt"}, time.Now()); strings.Contains(got, "note:") {
		t.Errorf("no note expected while the indexer is alive:\n%s", got)
	}
}

// End to end: a real MCP client talks to the server over an in-memory pipe.
func TestEndToEndOverMCP(t *testing.T) {
	st, root := fixture(t, `proj\main.go`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	ct, stt := mcp.NewInMemoryTransports()
	srv := New(st)
	go srv.Run(ctx, stt)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
	sess, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()

	tools, err := sess.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tl := range tools.Tools {
		names[tl.Name] = true
		if len(tl.Description) > 600 {
			t.Errorf("tool %s description is %d characters; keep it short", tl.Name, len(tl.Description))
		}
	}
	for _, want := range []string{"find", "projects", "project_of", "recent", "overview", "related"} {
		if !names[want] {
			t.Errorf("tool %s missing; have %v", want, names)
		}
	}
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: "find", Arguments: map[string]any{"query": "main"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("bad result: %+v", res)
	}
	text := res.Content[0].(*mcp.TextContent).Text
	if !strings.Contains(text, filepath.Join(root, `proj\main.go`)) {
		t.Errorf("answer: %s", text)
	}
}
