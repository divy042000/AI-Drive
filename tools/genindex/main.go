// Command genindex builds a synthetic index of N entries and measures the store:
// insert speed, size on disk and search latency. The paths are fake (they do not
// exist on disk), so searches skip the existence check. Entries are written in
// folder order, like a real scan does.
//
//	go run ./tools/genindex -n 1000000 -out C:\temp\big.db
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
)

var (
	users    = []string{"alice", "bob", "carol", "dave"}
	areas    = []string{"Documents", "Downloads", "Desktop", "Projects", "Work", "Archive", "Pictures", "Music"}
	words    = strings.Fields("report invoice budget summary notes draft final review meeting plan design spec readme config backup photo scan template analysis data export import client contract proposal timeline roadmap sprint release changelog license test build deploy script module service handler controller model view router schema migration")
	exts     = []string{"txt", "pdf", "docx", "xlsx", "go", "js", "py", "md", "png", "jpg", "json", "csv", "zip", "mp3"}
	projects = strings.Fields("billing-tool shardfs matrix-sim protein-analysis btep website-v2 data-lake ml-pipeline mobile-app")
)

type gen struct {
	rng  *rand.Rand
	w    *store.Writer
	n    int
	max  int
	now  int64
	fail error
}

func (g *gen) add(path string, kind int) bool {
	if g.n >= g.max {
		return false
	}
	name := filepath.Base(path)
	ext := ""
	if kind == store.KindFile {
		ext = strings.TrimPrefix(filepath.Ext(name), ".")
	}
	err := g.w.Upsert(store.Node{
		Path: path, Name: name, Ext: ext, Kind: kind, Size: int64(g.rng.Intn(5_000_000)),
		Created: g.now - int64(g.rng.Intn(3e7)), Modified: g.now - int64(g.rng.Intn(6e7)),
		Depth: store.Depth(path), Gen: 1,
	})
	if err != nil {
		g.fail = err
		return false
	}
	g.n++
	return true
}

// walk emits a folder, then its files, then its subfolders (the order a scan visits).
func (g *gen) walk(dir string, level int) {
	if !g.add(dir, store.KindDir) {
		return
	}
	files := 5 + g.rng.Intn(40)
	for i := 0; i < files; i++ {
		name := fmt.Sprintf("%s_%s_%d.%s", words[g.rng.Intn(len(words))], words[g.rng.Intn(len(words))], g.rng.Intn(5000), exts[g.rng.Intn(len(exts))])
		if !g.add(dir+`\`+name, store.KindFile) {
			return
		}
	}
	if level >= 5 {
		return
	}
	subs := 2 + g.rng.Intn(4)
	for i := 0; i < subs; i++ {
		g.walk(fmt.Sprintf(`%s\%s-%d`, dir, words[g.rng.Intn(len(words))], g.rng.Intn(60)), level+1)
		if g.n >= g.max {
			return
		}
	}
}

func main() {
	n := flag.Int("n", 1_000_000, "number of entries")
	out := flag.String("out", filepath.Join(os.TempDir(), "aidrive-bench.db"), "database file to create")
	queries := flag.Int("queries", 2000, "number of searches to time")
	reuse := flag.Bool("reuse", false, "reuse an existing database instead of building a new one (search timing only)")
	flag.Parse()

	if !*reuse {
		for _, s := range []string{"", "-wal", "-shm"} {
			os.Remove(*out + s)
		}
	}
	st, err := store.Open(*out, false)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	defer st.Close()

	g := &gen{rng: rand.New(rand.NewSource(1)), w: st.NewWriter(), max: *n, now: time.Now().Unix()}
	if *reuse {
		g.max = 0 // no inserting
		c, _ := st.Counts()
		g.n = int(c.Total())
	}
	t0 := time.Now()
	for g.n < g.max && g.fail == nil {
		for _, u := range users {
			for _, a := range areas {
				base := `C:\Users\` + u + `\` + a
				if g.rng.Intn(2) == 0 {
					for _, p := range projects {
						g.walk(base+`\`+p, 0)
					}
				} else {
					g.walk(base, 0)
				}
			}
		}
	}
	if g.fail != nil {
		fmt.Println(g.fail)
		os.Exit(1)
	}
	g.w.Close()
	st.Checkpoint()
	insert := time.Since(t0)
	fmt.Printf("insert   : %d entries in %s (%.0f rows/s)\n", g.n, insert.Round(time.Millisecond), float64(g.n)/insert.Seconds())
	fmt.Printf("size     : %.0f MB on disk (%.0f MB per million entries)\n", float64(st.FileSize())/1e6, float64(st.FileSize())/1e6/(float64(g.n)/1e6))

	// Search timing: realistic queries (one to three words, some with filters).
	rng := rand.New(rand.NewSource(2))
	var lat []time.Duration
	byKind := map[string][]time.Duration{}
	names := []string{"one common word", "two common words", "common word + ext", "word_word (specific)", "project dir name"}
	for i := 0; i < *queries; i++ {
		q := query.Query{Limit: 15, NoCheck: true}
		k := rng.Intn(5)
		switch k {
		case 0:
			q.Text = words[rng.Intn(len(words))]
		case 1:
			q.Text = words[rng.Intn(len(words))] + " " + words[rng.Intn(len(words))]
		case 2:
			q.Text = words[rng.Intn(len(words))]
			q.Ext = exts[rng.Intn(len(exts))]
		case 3:
			q.Text = fmt.Sprintf("%s_%s", words[rng.Intn(len(words))], words[rng.Intn(len(words))])
		case 4:
			q.Text = projects[rng.Intn(len(projects))]
			q.Kind = "dir"
		}
		t := time.Now()
		if _, err := query.Find(st.DB, q, time.Now()); err != nil {
			fmt.Println("query error:", err)
			os.Exit(1)
		}
		d := time.Since(t)
		lat = append(lat, d)
		byKind[names[k]] = append(byKind[names[k]], d)
	}
	pct := func(l []time.Duration, p int) time.Duration {
		sort.Slice(l, func(i, j int) bool { return l[i] < l[j] })
		return l[len(l)*p/100].Round(time.Microsecond)
	}
	fmt.Printf("search   : p50 %s  p95 %s  p99 %s  (%d queries)\n", pct(lat, 50), pct(lat, 95), pct(lat, 99), len(lat))
	for _, nm := range names {
		l := byKind[nm]
		if len(l) > 0 {
			fmt.Printf("           %-22s p50 %-10s p95 %-10s (%d)\n", nm, pct(l, 50), pct(l, 95), len(l))
		}
	}

	t1 := time.Now()
	del, _ := st.DeleteTree(`C:\Users\alice\Documents`)
	fmt.Printf("delete   : a folder tree of %d entries in %s\n", del, time.Since(t1).Round(time.Millisecond))
	t1 = time.Now()
	st.Has(`C:\Users\bob\Work\billing-tool\x`)
	fmt.Printf("lookup   : %s\n", time.Since(t1).Round(time.Microsecond))
}
