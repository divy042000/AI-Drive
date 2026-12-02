// Command benchsearch times searches on a real index, using words taken from
// real file names (so the mix of rare and common words is realistic).
//
//	go run ./tools/benchsearch -db PATH [-n 1500]
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/store"
)

func main() {
	dbPath := flag.String("db", config.DBPath(), "index database")
	n := flag.Int("n", 1500, "number of searches")
	flag.Parse()

	st, err := store.Open(*dbPath, true)
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	defer st.Close()
	var maxID int64
	st.DB.QueryRow(`SELECT MAX(id) FROM node`).Scan(&maxID)
	rng := rand.New(rand.NewSource(7))

	type sample struct {
		q string
		d time.Duration
		c int
	}
	var all []sample
	for len(all) < *n {
		var name string
		if st.DB.QueryRow(`SELECT name FROM node WHERE id >= ? ORDER BY id LIMIT 1`, rng.Int63n(maxID)+1).Scan(&name) != nil {
			continue
		}
		toks := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
		var ok []string
		for _, t := range toks {
			if len(t) >= 3 {
				ok = append(ok, t)
			}
		}
		if len(ok) == 0 {
			continue
		}
		q := ok[rng.Intn(len(ok))]
		if len(ok) > 1 && rng.Intn(3) == 0 { // a third of searches use two words
			q = ok[rng.Intn(len(ok))] + " " + ok[rng.Intn(len(ok))]
		}
		t0 := time.Now()
		p, err := query.Find(st.DB, query.Query{Text: q, Limit: 15, NoCheck: true}, time.Now())
		d := time.Since(t0)
		if err != nil {
			fmt.Println("error:", q, err)
			os.Exit(1)
		}
		all = append(all, sample{q, d, len(p.Items)})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].d < all[j].d })
	pc := func(p int) time.Duration { return all[len(all)*p/100].d.Round(time.Microsecond) }
	fmt.Printf("%d searches on real names: p50 %s  p90 %s  p95 %s  p99 %s  max %s\n",
		len(all), pc(50), pc(90), pc(95), pc(99), all[len(all)-1].d.Round(time.Microsecond))
	fmt.Println("slowest:")
	for _, s := range all[len(all)-6:] {
		fmt.Printf("  %-28q %s\n", s.q, s.d.Round(time.Millisecond))
	}
}
