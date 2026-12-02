package learn

import (
	"database/sql"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// EvalOptions control the evaluation.
type EvalOptions struct {
	TrainFraction   float64 // share of episodes (the earliest) used for learning; default 0.7
	MaxQueries      int     // cap on the number of test queries; default 300
	K               int     // how many related items are judged; default 5
	MinEpisodeFiles int     // a test episode needs at least this many distinct files; default 3
	// LeaveOneOut tests every episode against all the others (cross-validation) instead of the later
	// ones against the earlier ones. It shows what co-access can do with the most history, but it is
	// not a forecast.
	LeaveOneOut bool
	// Weights for the combined method (zero values mean the engine defaults).
	WCo, WName, WSib float64
}

// MethodResult is how one method did on the test queries.
type MethodResult struct {
	Name      string
	Answered  float64 // share of queries for which the method returned anything
	Hit       float64 // share of queries where at least one returned item was really used together
	Precision float64 // share of all returned items that were really used together

	// The same hit and precision, over only the queries whose own file had been used before.
	SeenHit, SeenPrecision float64
}

// Report is the outcome of an evaluation.
type Report struct {
	Mode                                  string
	Episodes, TrainEpisodes, TestEpisodes int
	Queries                               int
	SeenInTraining                        int // queries whose own path was used in the episodes learned from
	Methods                               []MethodResult
	TrainEnd                              time.Time
}

type episode struct {
	id    string
	start int64
	paths map[string]struct{}
}

func groupEpisodes(events []Event) []*episode {
	by := map[string]*episode{}
	for _, e := range events {
		x := by[e.Episode]
		if x == nil {
			x = &episode{id: e.Episode, start: e.TS, paths: map[string]struct{}{}}
			by[e.Episode] = x
		}
		if e.TS < x.start {
			x.start = e.TS
		}
		x.paths[strings.ToLower(e.Path)] = struct{}{}
	}
	out := make([]*episode, 0, len(by))
	for _, x := range by {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].start != out[j].start {
			return out[i].start < out[j].start
		}
		return out[i].id < out[j].id
	})
	return out
}

type evalQuery struct {
	path  string
	ep    string
	truth map[string]bool
	seen  bool
}

// Evaluate asks: can `related` predict which files are used together? Every query is a file used
// in a test episode; the right answers are the other files used in that same episode.
//
// By default it learns from the earlier episodes and tests on the later ones, which is the honest
// forecast. One caution: the name and folder signals read the index as it is now, so they can see
// modification times that came after the test episodes; their scores here are optimistic.
func Evaluate(events []Event, idx *sql.DB, opt EvalOptions) (Report, error) {
	if opt.TrainFraction <= 0 || opt.TrainFraction >= 1 {
		opt.TrainFraction = 0.7
	}
	if opt.MaxQueries <= 0 {
		opt.MaxQueries = 300
	}
	if opt.K <= 0 {
		opt.K = 5
	}
	if opt.MinEpisodeFiles <= 0 {
		opt.MinEpisodeFiles = 3
	}
	eps := groupEpisodes(events)
	rep := Report{Episodes: len(eps), Mode: "later sessions predicted from earlier ones"}
	if len(eps) < 4 {
		return rep, fmt.Errorf("only %d episodes: too little history to evaluate", len(eps))
	}
	var train, test []*episode
	if opt.LeaveOneOut {
		rep.Mode = "each session predicted from all the others (leave-one-out; not a forecast)"
		train, test = eps, eps
	} else {
		cut := int(float64(len(eps)) * opt.TrainFraction)
		train, test = eps[:cut], eps[cut:]
	}
	rep.TrainEpisodes, rep.TestEpisodes = len(train), len(test)

	trainIDs := map[string]bool{}
	for _, x := range train {
		trainIDs[x.id] = true
	}
	var trainEvents []Event
	var trainEnd int64
	popularity := map[string]int{}
	inEpisode := map[string]map[string]int{} // episode -> path -> accesses, to take one episode back out
	original := map[string]string{}
	for _, e := range events {
		k := strings.ToLower(e.Path)
		original[k] = e.Path
		if !trainIDs[e.Episode] {
			continue
		}
		trainEvents = append(trainEvents, e)
		if e.TS > trainEnd {
			trainEnd = e.TS
		}
		popularity[k]++
		if inEpisode[e.Episode] == nil {
			inEpisode[e.Episode] = map[string]int{}
		}
		inEpisode[e.Episode][k]++
	}
	rep.TrainEnd = time.Unix(trainEnd, 0)
	h, err := OpenMemory()
	if err != nil {
		return rep, err
	}
	defer h.Close()
	if _, err := h.Add(trainEvents); err != nil {
		return rep, err
	}

	// Which paths were used in the episodes learned from (for a leave-one-out query, in the others).
	usedElsewhere := func(q evalQuery) bool {
		n := popularity[q.path]
		if opt.LeaveOneOut {
			n -= inEpisode[q.ep][q.path]
		}
		return n > 0
	}

	var queries []evalQuery
	for _, x := range test {
		if len(x.paths) < opt.MinEpisodeFiles {
			continue
		}
		members := make([]string, 0, len(x.paths))
		for p := range x.paths {
			members = append(members, p)
		}
		sort.Strings(members)
		for _, p := range members {
			truth := map[string]bool{}
			for _, o := range members {
				if o != p {
					truth[o] = true
				}
			}
			queries = append(queries, evalQuery{path: p, ep: x.id, truth: truth})
		}
	}
	if len(queries) > opt.MaxQueries { // an even spread, so no single episode dominates
		step := float64(len(queries)) / float64(opt.MaxQueries)
		kept := make([]evalQuery, 0, opt.MaxQueries)
		for i := 0; i < opt.MaxQueries; i++ {
			kept = append(kept, queries[int(float64(i)*step)])
		}
		queries = kept
	}
	if len(queries) == 0 {
		return rep, fmt.Errorf("no test episode has %d or more files", opt.MinEpisodeFiles)
	}
	for i := range queries {
		queries[i].seen = usedElsewhere(queries[i])
		if queries[i].seen {
			rep.SeenInTraining++
		}
	}
	rep.Queries = len(queries)

	now := time.Unix(trainEnd, 0)
	viaEngine := func(base Engine) func(q evalQuery) []string {
		return func(q evalQuery) []string {
			e := base
			if opt.LeaveOneOut {
				e.SkipEpisode = q.ep
			}
			rels, err := e.Related(original[q.path], opt.K, now)
			if err != nil {
				return nil
			}
			out := make([]string, 0, len(rels))
			for _, r := range rels {
				out = append(out, strings.ToLower(r.Path))
			}
			return out
		}
	}
	type pc struct {
		p string
		n int
	}
	mostUsed := func(q evalQuery) []string {
		var pop []pc
		for p, n := range popularity {
			if opt.LeaveOneOut {
				n -= inEpisode[q.ep][p]
			}
			if n > 0 && p != q.path {
				pop = append(pop, pc{p, n})
			}
		}
		sort.Slice(pop, func(i, j int) bool {
			if pop[i].n != pop[j].n {
				return pop[i].n > pop[j].n
			}
			return pop[i].p < pop[j].p
		})
		var out []string
		for i := 0; i < len(pop) && i < opt.K; i++ {
			out = append(out, pop[i].p)
		}
		return out
	}
	type method struct {
		name string
		run  func(q evalQuery) []string
	}
	methods := []method{
		{"most-used files (no context)", mostUsed},
		{"same-folder siblings only", viaEngine(Engine{Idx: idx, WCo: -1, WName: -1})},
		{"similar names only", viaEngine(Engine{Idx: idx, WCo: -1, WSib: -1})},
		{"co-access history only", viaEngine(Engine{H: h, WName: -1, WSib: -1})},
		{"related (all signals)", viaEngine(Engine{H: h, Idx: idx, WCo: opt.WCo, WName: opt.WName, WSib: opt.WSib})},
	}
	for _, m := range methods {
		var answered, hits, returned, right, seenN, seenHits, seenReturned, seenRight int
		for _, q := range queries {
			got := m.run(q)
			if len(got) > 0 {
				answered++
			}
			any := false
			for _, p := range got {
				returned++
				if q.seen {
					seenReturned++
				}
				if q.truth[p] {
					right++
					if q.seen {
						seenRight++
					}
					any = true
				}
			}
			if any {
				hits++
			}
			if q.seen {
				seenN++
				if any {
					seenHits++
				}
			}
		}
		res := MethodResult{Name: m.name, Answered: float64(answered) / float64(len(queries)), Hit: float64(hits) / float64(len(queries))}
		if returned > 0 {
			res.Precision = float64(right) / float64(returned)
		}
		if seenN > 0 {
			res.SeenHit = float64(seenHits) / float64(seenN)
		}
		if seenReturned > 0 {
			res.SeenPrecision = float64(seenRight) / float64(seenReturned)
		}
		rep.Methods = append(rep.Methods, res)
	}
	return rep, nil
}

// Print writes the report as a table.
func (r Report) Print(w io.Writer) {
	fmt.Fprintf(w, "Evaluation: %s\n", r.Mode)
	fmt.Fprintf(w, "%d episodes; %d test queries, of which %d are files used in other sessions.\n", r.Episodes, r.Queries, r.SeenInTraining)
	fmt.Fprintf(w, "A query is a file; the right answers are the other files used in the same stretch of work.\n\n")
	fmt.Fprintf(w, "  %-30s | %-26s | %-18s\n", "", "all queries", "files seen before")
	fmt.Fprintf(w, "  %-30s | %8s %8s %8s | %8s %8s\n", "method", "answered", "hit@5", "precis.", "hit@5", "precis.")
	for _, m := range r.Methods {
		fmt.Fprintf(w, "  %-30s | %7.0f%% %7.0f%% %7.0f%% | %7.0f%% %7.0f%%\n",
			m.Name, m.Answered*100, m.Hit*100, m.Precision*100, m.SeenHit*100, m.SeenPrecision*100)
	}
	fmt.Fprintln(w, "\n  answered = returned anything; hit@5 = at least one of the top 5 was really used together;")
	fmt.Fprintln(w, "  precis. = share of all returned items that were really used together.")
}
