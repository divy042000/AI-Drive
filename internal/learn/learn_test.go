package learn

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/divy042000/AI-Drive/internal/store"
)

func mem(t *testing.T) *DB {
	t.Helper()
	d, err := OpenMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

var t0 = time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)

func ev(path, episode string, minutesAgo int) Event {
	return Event{Path: path, Episode: episode, TS: t0.Add(-time.Duration(minutesAgo) * time.Minute).Unix(), Source: "test"}
}

func TestAddIgnoresDuplicatesAndCounts(t *testing.T) {
	d := mem(t)
	n, err := d.Add([]Event{ev(`C:\p\a.go`, "s1#0", 5), ev(`C:\p\a.go`, "s1#0", 5), ev(`C:\p\b.go`, "s1#0", 4)})
	if err != nil || n != 2 {
		t.Fatalf("added %d, %v", n, err)
	}
	if n, _ = d.Add([]Event{ev(`C:\P\A.GO`, "s1#0", 5)}); n != 0 {
		t.Errorf("paths are case-insensitive, so this is a duplicate; added %d", n)
	}
	a, p, e, _ := d.Count()
	if a != 2 || p != 2 || e != 1 {
		t.Errorf("counts = %d %d %d", a, p, e)
	}
}

func TestExpireAndForget(t *testing.T) {
	d := mem(t)
	d.Add([]Event{
		{Path: `C:\p\old.go`, TS: t0.AddDate(0, 0, -100).Unix(), Episode: "e1"},
		{Path: `C:\p\new.go`, TS: t0.Unix(), Episode: "e2"},
		{Path: `C:\p\sub\x.go`, TS: t0.Unix(), Episode: "e2"},
		{Path: `C:\other\y.go`, TS: t0.Unix(), Episode: "e2"},
		{Path: `C:\pp\z.go`, TS: t0.Unix(), Episode: "e2"},
	})
	if n, _ := d.Expire(90, t0); n != 1 {
		t.Errorf("expired %d, want 1", n)
	}
	if n, _ := d.Forget(`C:\p`); n != 2 { // new.go and sub\x.go, but not C:\pp
		t.Errorf("forgot %d, want 2 (a sibling folder with a longer name must stay)", n)
	}
	if _, p, _, _ := d.Count(); p != 2 {
		t.Errorf("paths left = %d, want 2", p)
	}
}

func TestForgetAllRemovesTheFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "history.db")
	d, err := Open(p, false)
	if err != nil {
		t.Fatal(err)
	}
	d.Add([]Event{ev(`C:\a`, "e", 1)})
	d.Close()
	if err := ForgetAll(p); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("the history file must be gone")
	}
	if err := ForgetAll(p); err != nil {
		t.Errorf("forgetting nothing is not an error: %v", err)
	}
}

func TestTokens(t *testing.T) {
	got := strings.Join(Tokens("BTEP_Report-v2_finalData.xlsx"), ",")
	if got != "btep,report,data" {
		t.Errorf("tokens = %q (camelCase splits, numbers and filler words drop)", got)
	}
	if len(Tokens("main.go")) != 0 || len(Tokens("12345.txt")) != 0 {
		t.Error("generic and numeric names have no tokens")
	}
}

func TestRelatedByCoAccessRanksFrequentRecentPartnersFirst(t *testing.T) {
	d := mem(t)
	var evs []Event
	// plan.md is used with design.md in four small sessions, and once with misc.md.
	for i := 0; i < 4; i++ {
		ep := fmt.Sprintf("s%d#0", i)
		evs = append(evs, ev(`C:\p\plan.md`, ep, 100*(i+1)), ev(`C:\p\design.md`, ep, 100*(i+1)))
	}
	evs = append(evs, ev(`C:\p\plan.md`, "s9#0", 500), ev(`C:\p\misc.md`, "s9#0", 500))
	d.Add(evs)
	rels, err := (&Engine{H: d}).Related(`C:\p\plan.md`, 5, t0)
	if err != nil || len(rels) != 2 {
		t.Fatalf("%v %+v", err, rels)
	}
	if rels[0].Path != `C:\p\design.md` || rels[0].Co != 4 || rels[1].Path != `C:\p\misc.md` {
		t.Errorf("order wrong: %+v", rels)
	}
	if !strings.Contains(rels[0].Reasons[0], "opened together in 4 sessions") {
		t.Errorf("reason: %v", rels[0].Reasons)
	}
	if rels[0].Score <= rels[1].Score {
		t.Error("more sessions must score higher")
	}
}

func TestBigSessionsCountForLess(t *testing.T) {
	d := mem(t)
	d.Add([]Event{ev(`C:\q\a`, "small#0", 10), ev(`C:\q\b`, "small#0", 10)})
	var big []Event
	big = append(big, ev(`C:\q\a`, "big#0", 10))
	for i := 0; i < 60; i++ {
		big = append(big, ev(fmt.Sprintf(`C:\q\n%d`, i), "big#0", 10))
	}
	d.Add(big)
	rels, _ := (&Engine{H: d}).Related(`C:\q\a`, 3, t0)
	if len(rels) == 0 || rels[0].Path != `C:\q\b` {
		t.Errorf("the partner from a 2-file session must outrank files from a 60-file session: %+v", rels)
	}
}

func TestRecentUseOutweighsOldUse(t *testing.T) {
	d := mem(t)
	day := 24 * 60
	d.Add([]Event{
		ev(`C:\r\x`, "old#0", 200*day), ev(`C:\r\old`, "old#0", 200*day),
		ev(`C:\r\x`, "new#0", 2*day), ev(`C:\r\new`, "new#0", 2*day),
	})
	rels, _ := (&Engine{H: d}).Related(`C:\r\x`, 2, t0)
	if len(rels) != 2 || rels[0].Path != `C:\r\new` {
		t.Errorf("recent partner should come first: %+v", rels)
	}
}

// indexFixture builds an index with files in two folders.
func indexFixture(t *testing.T) *Engine {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "i.db"), false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	w := st.NewWriter()
	add := func(p string, mod time.Time) {
		w.Upsert(store.Node{Path: p, Name: filepath.Base(p), Ext: strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), "."),
			Size: 1, Modified: mod.Unix(), Depth: store.Depth(p), Gen: 1})
	}
	add(`C:\w\reports\BTEP_report_draft.docx`, t0)
	add(`C:\w\data\btep_report_data.xlsx`, t0.AddDate(0, -3, 0))
	add(`C:\w\reports\BTEP_summary.docx`, t0.Add(-2*time.Hour)) // sibling: same folder, same type, close in time
	add(`C:\w\reports\notes.docx`, t0.AddDate(0, -2, 0))        // same folder and type, but months away
	add(`C:\w\other\holiday_photos.zip`, t0)                    // unrelated
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	return &Engine{Idx: st.DB}
}

func TestRelatedByNameAndSiblings(t *testing.T) {
	e := indexFixture(t)
	rels, err := e.Related(`C:\w\reports\BTEP_report_draft.docx`, 5, t0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Rel{}
	for _, r := range rels {
		got[r.Path] = r
	}
	data, ok := got[`C:\w\data\btep_report_data.xlsx`]
	if !ok || !strings.Contains(strings.Join(data.Reasons, " "), "similar name") {
		t.Errorf("the data file with a similar name must be found with its reason: %+v", rels)
	}
	sum, ok := got[`C:\w\reports\BTEP_summary.docx`]
	if !ok || !strings.Contains(strings.Join(sum.Reasons, " "), "same folder") {
		t.Errorf("the sibling changed two hours apart must be found: %+v", rels)
	}
	if _, bad := got[`C:\w\reports\notes.docx`]; bad {
		t.Error("a same-type file changed months apart is not a sibling cluster member")
	}
	if _, bad := got[`C:\w\other\holiday_photos.zip`]; bad {
		t.Error("an unrelated file must not appear")
	}
}

func TestCoAccessBeatsNameWhenBothPresent(t *testing.T) {
	e := indexFixture(t)
	h := mem(t)
	for i := 0; i < 3; i++ {
		ep := fmt.Sprintf("s%d#0", i)
		h.Add([]Event{ev(`C:\w\reports\BTEP_report_draft.docx`, ep, 30), ev(`C:\w\other\holiday_photos.zip`, ep, 30)})
	}
	e.H = h
	rels, _ := e.Related(`C:\w\reports\BTEP_report_draft.docx`, 3, t0)
	if len(rels) == 0 || !strings.Contains(strings.Join(rels[0].Reasons, " "), "opened together") {
		t.Errorf("something actually used together should rank first: %+v", rels)
	}
}

func TestSwitchingEvidenceOff(t *testing.T) {
	e := indexFixture(t)
	e.WName, e.WSib = -1, -1
	rels, _ := e.Related(`C:\w\reports\BTEP_report_draft.docx`, 5, t0)
	if len(rels) != 0 {
		t.Errorf("with name and sibling evidence off and no history there is nothing to say: %+v", rels)
	}
}

func TestGroupsRelatedFoldersNotFiles(t *testing.T) {
	d := mem(t)
	var evs []Event
	for i := 0; i < 3; i++ {
		ep := fmt.Sprintf("s%d#0", i)
		evs = append(evs, ev(`C:\home\app\main.go`, ep, 60), ev(`C:\home\lib\util.go`, ep, 60), ev(`C:\home\lib\more.go`, ep, 60))
	}
	d.Add(evs)
	g, err := (&Engine{H: d}).Groups(`C:\home\app`, 3, t0)
	if err != nil {
		t.Fatal(err)
	}
	if len(g) == 0 || g[0].Path != `C:\home\lib` {
		t.Errorf("groups: %+v", g)
	}
}

// ---- sources ----

func TestParseLNKTarget(t *testing.T) {
	build := func(base, suffix string) []byte {
		hdr := make([]byte, 0x4C)
		binary.LittleEndian.PutUint32(hdr, 0x4C)
		binary.LittleEndian.PutUint32(hdr[0x14:], 0x2) // HasLinkInfo only
		li := make([]byte, 0x1C)
		baseOff := len(li)
		li = append(li, []byte(base)...)
		li = append(li, 0)
		sufOff := len(li)
		li = append(li, []byte(suffix)...)
		li = append(li, 0)
		binary.LittleEndian.PutUint32(li[0:], uint32(len(li)))
		binary.LittleEndian.PutUint32(li[4:], 0x1C)
		binary.LittleEndian.PutUint32(li[8:], 0x1) // local base path present
		binary.LittleEndian.PutUint32(li[16:], uint32(baseOff))
		binary.LittleEndian.PutUint32(li[24:], uint32(sufOff))
		return append(hdr, li...)
	}
	if got, ok := ParseLNKTarget(build(`C:\Users\me\Documents`, `report.docx`)); !ok || got != `C:\Users\me\Documentsreport.docx` {
		t.Errorf("base and suffix are joined as stored: %q %v", got, ok)
	}
	if got, ok := ParseLNKTarget(build(`C:\Users\me\Documents\`, `report.docx`)); !ok || got != `C:\Users\me\Documents\report.docx` {
		t.Errorf("got %q %v", got, ok)
	}
	for _, bad := range [][]byte{nil, []byte("not a shortcut"), make([]byte, 100)} {
		if _, ok := ParseLNKTarget(bad); ok {
			t.Error("malformed input must be rejected, not guessed at")
		}
	}
}

func TestReadClaudeTranscriptsKeepsOnlyFilePathsAndSplitsEpisodes(t *testing.T) {
	dir := t.TempDir()
	line := func(sess, ts, tool, path string) string {
		return fmt.Sprintf(`{"sessionId":%q,"timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"SECRET WORDS"},{"type":"tool_use","name":%q,"input":{"file_path":%q}}]}}`, sess, ts, tool, path)
	}
	lines := []string{
		line("s1", "2026-11-20T10:00:00Z", "Read", `C:\proj\a.go`),
		line("s1", "2026-11-20T10:05:00Z", "Edit", `C:\proj\b.go`),
		line("s1", "2026-11-20T12:00:00Z", "Read", `C:\proj\c.go`), // a long pause: a new episode
		line("s1", "2026-11-20T12:01:00Z", "Bash", `C:\proj\ignored.go`),
		line("s1", "2026-11-20T12:02:00Z", "Read", `C:\proj\node_modules\x\y.js`),
		line("s1", "2026-11-20T12:03:00Z", "Read", `relative/path.go`),
		`{"sessionId":"s1","timestamp":"2026-11-20T12:04:00Z","message":{"content":"plain text, no tool"}}`,
		`not json at all`,
	}
	if err := os.WriteFile(filepath.Join(dir, "x.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	evs, err := ReadClaudeTranscripts(dir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 3 {
		t.Fatalf("events = %+v", evs)
	}
	eps := map[string]string{}
	for _, e := range evs {
		eps[filepath.Base(e.Path)] = e.Episode
		if strings.Contains(e.Path+e.Episode+e.Source, "SECRET") {
			t.Error("message text must never be kept")
		}
	}
	if eps["a.go"] != eps["b.go"] || eps["a.go"] == eps["c.go"] {
		t.Errorf("episodes: %v", eps)
	}
}

// A planted structure: three groups of files, each always used together. Learning from the
// earlier episodes must predict the later ones far better than "the most used files".
func TestEvaluateFindsPlantedStructure(t *testing.T) {
	groups := [][]string{
		{`C:\g1\a.go`, `C:\g1\b.go`, `C:\g1\c.go`, `C:\g1\d.go`},
		{`C:\g2\a.go`, `C:\g2\b.go`, `C:\g2\c.go`, `C:\g2\d.go`},
		{`C:\g3\a.go`, `C:\g3\b.go`, `C:\g3\c.go`, `C:\g3\d.go`},
	}
	var evs []Event
	for i := 0; i < 18; i++ {
		g := groups[i%3]
		for _, p := range g {
			evs = append(evs, Event{Path: p, Episode: fmt.Sprintf("e%02d", i), TS: t0.Add(time.Duration(i) * 24 * time.Hour).Unix()})
		}
	}
	rep, err := Evaluate(evs, nil, EvalOptions{})
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]MethodResult{}
	for _, m := range rep.Methods {
		by[m.Name] = m
	}
	co, pop := by["co-access history only"], by["most-used files (no context)"]
	if co.Hit < 0.99 || co.Precision < 0.99 {
		t.Errorf("co-access should recover planted groups: %+v", co)
	}
	if pop.Precision > 0.5 {
		t.Errorf("popularity should not: %+v", pop)
	}
	if rep.TrainEpisodes != 12 || rep.TestEpisodes != 6 {
		t.Errorf("split = %d/%d", rep.TrainEpisodes, rep.TestEpisodes)
	}
}

func TestEvaluateRefusesTooLittleHistory(t *testing.T) {
	if _, err := Evaluate([]Event{ev(`C:\a`, "e1", 1), ev(`C:\b`, "e1", 1)}, nil, EvalOptions{}); err == nil {
		t.Error("two files in one episode is not enough to evaluate")
	}
}

func TestGroupsSkipTheFolderAndItsParents(t *testing.T) {
	d := mem(t)
	for i := 0; i < 2; i++ {
		ep := fmt.Sprintf("p%d#0", i)
		d.Add([]Event{ev(`C:\home\app\sub\a.go`, ep, 10), ev(`C:\home\app\other.go`, ep, 10), ev(`C:\home\lib\u.go`, ep, 10)})
	}
	g, _ := (&Engine{H: d}).Groups(`C:\home\app\sub`, 5, t0)
	for _, r := range g {
		if r.Path == `C:\home\app\sub` || r.Path == `C:\home\app` {
			t.Errorf("a folder must not be listed as related to itself or its own parent: %+v", g)
		}
	}
	if len(g) == 0 || g[0].Path != `C:\home\lib` {
		t.Errorf("groups: %+v", g)
	}
}
