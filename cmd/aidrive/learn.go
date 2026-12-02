package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/store"
)

const learnHelp = `aidrive learn - the opt-in "used together" history

  aidrive learn enable     turn it on (nothing is read until you run ingest)
  aidrive learn disable    turn it off (the history is kept until you run: aidrive forget --all)
  aidrive learn ingest     read what was opened recently: agent file calls and Windows' Recent list
  aidrive learn status     what is stored
  aidrive learn eval       test it: learn from the earlier sessions, predict the later ones
`

func claudeProjectsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

func recentDir() string { return filepath.Join(os.Getenv("APPDATA"), "Microsoft", "Windows", "Recent") }

func requireLearn() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return cfg, err
	}
	if !cfg.Learn {
		return cfg, fmt.Errorf("the access history is off. Turn it on with: aidrive learn enable")
	}
	return cfg, nil
}

func cmdLearn(args []string) error {
	if len(args) == 0 {
		fmt.Print(learnHelp)
		return nil
	}
	switch args[0] {
	case "enable":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		cfg.Learn = true
		if err := config.Save(config.Path(), cfg); err != nil {
			return err
		}
		fmt.Println("Access history is ON. It lives only on this computer and expires after", max(cfg.LearnDays, 1), "days.")
		fmt.Println("\nWhat \"aidrive learn ingest\" reads, and keeps:")
		fmt.Println("  - Claude Code session files in", claudeProjectsDir(), "- only the path and time of each file the agent")
		fmt.Println("    read or edited. Message text and tool output are never read into the history.")
		fmt.Println("  - Windows' Recent list in", recentDir(), "- the document each shortcut points to, and when.")
		fmt.Println("\nNext: aidrive learn ingest     Undo any time: aidrive forget --all")
	case "disable":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		cfg.Learn = false
		if err := config.Save(config.Path(), cfg); err != nil {
			return err
		}
		fmt.Println("Access history is OFF. Stored history is kept; remove it with: aidrive forget --all")
	case "ingest":
		return learnIngest(args[1:])
	case "status":
		return learnStatus()
	case "eval":
		return learnEval(args[1:])
	default:
		fmt.Print(learnHelp)
		return fmt.Errorf("unknown learn command %q", args[0])
	}
	return nil
}

func learnIngest(args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ExitOnError)
	claude := fs.String("claude", claudeProjectsDir(), "folder with Claude Code session files (\"none\" to skip)")
	recent := fs.String("recent", recentDir(), "Windows Recent folder (\"none\" to skip)")
	fs.Parse(args)
	cfg, err := requireLearn()
	if err != nil {
		return err
	}
	days := cfg.LearnDays
	if days <= 0 {
		days = 90
	}
	since := time.Now().AddDate(0, 0, -days)
	h, err := learn.Open(config.HistoryPath(), false)
	if err != nil {
		return err
	}
	defer h.Close()
	total := 0
	if *claude != "none" {
		evs, err := learn.ReadClaudeTranscripts(*claude, since)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: agent sessions:", err)
		}
		n, err := h.Add(evs)
		if err != nil {
			return err
		}
		fmt.Printf("Agent sessions: %d file accesses read, %d new\n", len(evs), n)
		total += n
	}
	if *recent != "none" {
		evs, err := learn.ReadRecent(*recent)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warning: recent list:", err)
		}
		n, err := h.Add(evs)
		if err != nil {
			return err
		}
		fmt.Printf("Recent documents: %d read, %d new\n", len(evs), n)
		total += n
	}
	if gone, err := h.Expire(days, time.Now()); err == nil && gone > 0 {
		fmt.Printf("Expired %d accesses older than %d days\n", gone, days)
	}
	return printHistoryStatus(h)
}

func printHistoryStatus(h *learn.DB) error {
	a, p, e, err := h.Count()
	if err != nil {
		return err
	}
	fmt.Printf("History: %d accesses, %d files and folders, %d stretches of work", a, p, e)
	if first, last := h.Span(); !first.IsZero() {
		fmt.Printf(", %s to %s", first.Format("2006-01-02"), last.Format("2006-01-02"))
	}
	fmt.Println()
	return nil
}

func learnStatus() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fmt.Printf("Access history: %s (kept %d days)\n", map[bool]string{true: "ON", false: "OFF"}[cfg.Learn], max(cfg.LearnDays, 1))
	h, err := learn.Open(config.HistoryPath(), true)
	if err != nil {
		fmt.Println("Nothing stored yet.")
		return nil
	}
	defer h.Close()
	return printHistoryStatus(h)
}

func learnEval(args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	k := fs.Int("k", 5, "items judged per query")
	queries := fs.Int("queries", 300, "maximum test queries")
	minFiles := fs.Int("min-files", 3, "a test episode needs at least this many files")
	loo := fs.Bool("loo", false, "leave-one-out: test every session against all the others (not a forecast)")
	wCo := fs.Float64("w-co", 0, "weight of co-access evidence (0 = default 1)")
	wName := fs.Float64("w-name", 0, "weight of similar-name evidence (0 = default 0.6, negative = off)")
	wSib := fs.Float64("w-sib", 0, "weight of same-folder evidence (0 = default 0.3, negative = off)")
	fs.Parse(args)
	if _, err := requireLearn(); err != nil {
		return err
	}
	h, err := learn.Open(config.HistoryPath(), true)
	if err != nil {
		return fmt.Errorf("no history yet - run: aidrive learn ingest")
	}
	defer h.Close()
	events, err := h.LoadEvents()
	if err != nil {
		return err
	}
	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		return fmt.Errorf("no index yet - run: aidrive scan")
	}
	defer st.Close()
	rep, err := learn.Evaluate(events, st.DB, learn.EvalOptions{K: *k, MaxQueries: *queries, MinEpisodeFiles: *minFiles, LeaveOneOut: *loo, WCo: *wCo, WName: *wName, WSib: *wSib})
	if err != nil {
		return err
	}
	rep.Print(os.Stdout)
	return nil
}

// cmdRelated shows what is related to a file or folder, with the reason for each.
func cmdRelated(args []string) error {
	fs := flag.NewFlagSet("related", flag.ExitOnError)
	limit := fs.Int("limit", 8, "maximum results")
	var pos, flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if !strings.Contains(args[i], "=") && i+1 < len(args) {
				flagArgs = append(flagArgs, args[i+1])
				i++
			}
		} else {
			pos = append(pos, args[i])
		}
	}
	fs.Parse(flagArgs)
	if len(pos) == 0 {
		return fmt.Errorf("usage: aidrive related PATH [--limit N]")
	}
	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		return fmt.Errorf("no index yet - run \"aidrive scan\" first (%w)", err)
	}
	defer st.Close()
	e := &learn.Engine{Idx: st.DB, CheckExists: true}
	if h, err := learn.Open(config.HistoryPath(), true); err == nil {
		defer h.Close()
		e.H = h
	}
	rels, kind, err := e.Suggest(strings.Join(pos, " "), *limit, time.Now())
	if err != nil {
		return err
	}
	if len(rels) == 0 {
		fmt.Println("Nothing related found.")
		if e.H == nil {
			fmt.Println("(No usage history yet: aidrive learn enable, then aidrive learn ingest, adds \"used together\" evidence.)")
		}
		return nil
	}
	fmt.Printf("Related %s:\n", kind)
	for _, r := range rels {
		fmt.Printf("  %s\n      %s\n", r.Path, strings.Join(r.Reasons, "; "))
	}
	return nil
}

// cmdForget deletes access history: one path (and everything under it), or all of it.
func cmdForget(args []string) error {
	fs := flag.NewFlagSet("forget", flag.ExitOnError)
	all := fs.Bool("all", false, "delete the whole access history")
	var pos, flagArgs []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
		} else {
			pos = append(pos, a)
		}
	}
	fs.Parse(flagArgs)
	if *all {
		if err := learn.ForgetAll(config.HistoryPath()); err != nil {
			return err
		}
		fmt.Println("The whole access history was deleted.")
		return nil
	}
	if len(pos) == 0 {
		return fmt.Errorf("usage: aidrive forget PATH   or   aidrive forget --all")
	}
	h, err := learn.Open(config.HistoryPath(), false)
	if err != nil {
		return err
	}
	defer h.Close()
	n, err := h.Forget(strings.Join(pos, " "))
	if err != nil {
		return err
	}
	fmt.Printf("Forgot %d accesses under %s\n", n, strings.Join(pos, " "))
	return nil
}
