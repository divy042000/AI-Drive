// Command aidrive is the AI-Drive indexer and command-line tool.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/format"
	"github.com/divy042000/AI-Drive/internal/indexer"
	"github.com/divy042000/AI-Drive/internal/logx"
	"github.com/divy042000/AI-Drive/internal/query"
	"github.com/divy042000/AI-Drive/internal/scanner"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/divy042000/AI-Drive/internal/version"
)

const usage = `aidrive - a map of your computer for AI agents

Usage:
  aidrive scan [--root PATH ...]     scan the configured folders now
  aidrive quickstart                 first run: choose folders, scan, try a search
  aidrive find QUERY [flags]         search the index
  aidrive projects|project-of|recent|overview   the project map (same tools agents get)
  aidrive learn enable|ingest|status|eval|disable   opt-in "used together" history
  aidrive related PATH               files or folders related to PATH, with reasons
  aidrive forget PATH | --all        delete access history
  aidrive setup claude-code|cursor|claude-desktop [--apply]   connect an AI agent
  aidrive doctor                     check the setup and say how to fix problems
  aidrive savings                    show how the tools have been used (not a savings claim)
  aidrive uninstall [--yes] [--keep-data]   remove the service and the AI-Drive data folder
  aidrive status                     show index size, freshness and last error
  aidrive config [init|path]         show the settings, create the file, or print its path
  aidrive run                        keep the index fresh (watch for changes)
  aidrive service install|uninstall|start|stop   run as a Windows service (needs admin)
  aidrive version

find flags:
  --kind file|dir   --ext EXT   --under FOLDER   --since 7d|24h|2026-01-31   --limit N   --offset N
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(2)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "version", "--version", "-v":
		fmt.Println("aidrive", version.Version)
	case "scan":
		err = cmdScan(args)
	case "find":
		err = cmdFind(args)
	case "projects", "recent", "overview", "project-of":
		err = cmdProjects(cmd, args)
	case "learn":
		err = cmdLearn(args)
	case "related":
		err = cmdRelated(args)
	case "forget":
		err = cmdForget(args)
	case "setup":
		err = cmdSetup(args)
	case "doctor":
		err = cmdDoctor(args)
	case "savings":
		err = cmdSavings(args)
	case "uninstall":
		err = cmdUninstall(args)
	case "quickstart":
		err = cmdQuickstart(args)
	case "status":
		err = cmdStatus(args)
	case "config":
		err = cmdConfig(args)
	case "run":
		err = cmdRun(args)
	case "service":
		err = cmdService(args)
	case "help", "--help", "-h":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

type multi []string

func (m *multi) String() string     { return strings.Join(*m, ",") }
func (m *multi) Set(v string) error { *m = append(*m, v); return nil }

func openStore() (*store.Store, error) { return store.Open(config.DBPath(), false) }

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ExitOnError)
	var roots multi
	fs.Var(&roots, "root", "folder to scan instead of the configured roots (repeatable)")
	quiet := fs.Bool("quiet", false, "no progress output")
	fs.Parse(args)

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(roots) > 0 {
		cfg.Roots = roots
	}
	st, err := openStore()
	if err != nil {
		return err
	}
	defer st.Close()
	logger, closer, err := logx.New(filepath.Join(config.LogDir(), "aidrive.log"), nil)
	if err == nil {
		defer closer.Close()
	}
	ix := indexer.New(st, cfg, logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	done := make(chan struct{})
	if !*quiet {
		go func() {
			t := time.NewTicker(time.Second)
			defer t.Stop()
			for {
				select {
				case <-done:
					return
				case <-t.C:
					s := ix.LiveStats()
					fmt.Fprintf(os.Stderr, "\r  scanning... %d files, %d folders", s.Files, s.Dirs)
				}
			}
		}()
	}
	stats, err := ix.FullScan(ctx)
	close(done)
	if !*quiet {
		fmt.Fprint(os.Stderr, "\r"+strings.Repeat(" ", 60)+"\r")
	}
	printStats(stats)
	return err
}

func printStats(s scanner.Stats) {
	fmt.Printf("Scan finished in %s\n", s.Duration.Round(10*time.Millisecond))
	fmt.Printf("  files: %d   folders: %d   links skipped: %d\n", s.Files, s.Dirs, s.Links)
	fmt.Printf("  excluded by rules: %d   unreadable folders: %d\n", s.Excluded, s.Denied)
	for _, m := range s.Missing {
		fmt.Printf("  root not found (old entries kept): %s\n", m)
	}
}

func cmdFind(args []string) error {
	fs := flag.NewFlagSet("find", flag.ExitOnError)
	kind := fs.String("kind", "", "file or dir")
	ext := fs.String("ext", "", "extension, for example pdf")
	under := fs.String("under", "", "only inside this folder")
	since := fs.String("since", "", "modified since: 7d, 24h or 2026-01-31")
	limit := fs.Int("limit", 20, "maximum results")
	offset := fs.Int("offset", 0, "skip this many ranked results")
	// allow the query before or after the flags
	var words []string
	var flagArgs []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flagArgs = append(flagArgs, args[i])
			if !strings.Contains(args[i], "=") && i+1 < len(args) {
				flagArgs = append(flagArgs, args[i+1])
				i++
			}
		} else {
			words = append(words, args[i])
		}
	}
	fs.Parse(flagArgs)
	after, err := query.ParseSince(*since, time.Now())
	if err != nil {
		return err
	}
	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		return fmt.Errorf("no index yet - run \"aidrive scan\" first (%w)", err)
	}
	defer st.Close()
	t0 := time.Now()
	page, err := query.Find(st.DB, query.Query{
		Text: strings.Join(words, " "), Kind: *kind, Ext: *ext, Under: *under,
		ModifiedAfter: after, Limit: *limit, Offset: *offset,
	}, time.Now())
	if err != nil {
		return err
	}
	text, next, more := format.Result(page, 1<<20)
	fmt.Println(text)
	fmt.Fprintf(os.Stderr, "(%d shown in %s", len(page.Items), time.Since(t0).Round(time.Millisecond))
	if more {
		fmt.Fprintf(os.Stderr, "; more: --offset %d", next)
	}
	fmt.Fprintln(os.Stderr, ")")
	if len(page.Stale) > 0 {
		fmt.Fprintf(os.Stderr, "(%d result(s) no longer exist on disk and were left out)\n", len(page.Stale))
	}
	return nil
}

func cmdStatus(args []string) error {
	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		fmt.Println("Index: none yet. Run \"aidrive scan\".")
		return nil
	}
	defer st.Close()
	c, err := st.Counts()
	if err != nil {
		return err
	}
	fmt.Println("AI-Drive", version.Version)
	fmt.Println("Data folder:  ", config.DataDir())
	fmt.Printf("Index:         %d entries (%d files, %d folders, %d links), %s on disk\n",
		c.Total(), c.Files, c.Dirs, c.Links, format.Size(st.FileSize()))
	if v := st.GetMeta("last_scan_at"); v != "" {
		secs, _ := strconv.ParseInt(v, 10, 64)
		fmt.Printf("Last full scan: %s (%s ago)\n", time.Unix(secs, 0).Format("2006-01-02 15:04"), time.Since(time.Unix(secs, 0)).Round(time.Minute))
	}
	if v := st.GetMeta("last_scan_stats"); v != "" {
		var s scanner.Stats
		if json.Unmarshal([]byte(v), &s) == nil {
			fmt.Printf("                took %s; %d unreadable folders; %d excluded\n", s.Duration.Round(10*time.Millisecond), s.Denied, s.Excluded)
		}
	}
	if v := st.GetMeta("last_seen_alive"); v != "" {
		secs, _ := strconv.ParseInt(v, 10, 64)
		age := time.Since(time.Unix(secs, 0))
		state := "running"
		if age > 90*time.Second {
			state = "NOT running"
		}
		fmt.Printf("Indexer:       %s (heartbeat %s ago, mode %s)\n", state, age.Round(time.Second), st.GetMeta("mode"))
	} else {
		fmt.Println("Indexer:       not started (run \"aidrive run\")")
	}
	if v := st.GetMeta("last_event_at"); v != "" {
		secs, _ := strconv.ParseInt(v, 10, 64)
		fmt.Printf("Last change applied: %s\n", time.Unix(secs, 0).Format("2006-01-02 15:04:05"))
	}
	if v := st.GetMeta("last_error"); v != "" {
		fmt.Println("Last error:   ", v)
	} else {
		fmt.Println("Last error:     none")
	}
	return nil
}

func cmdConfig(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "path":
		fmt.Println(config.Path())
	case "init":
		created, err := config.WriteDefault(config.Path())
		if err != nil {
			return err
		}
		if created {
			fmt.Println("Wrote", config.Path())
		} else {
			fmt.Println("Already exists:", config.Path())
		}
	case "":
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		fmt.Println("# file:", config.Path())
		if _, err := os.Stat(config.Path()); errors.Is(err, os.ErrNotExist) {
			fmt.Println("# (not created yet - showing defaults; run \"aidrive config init\" to create it)")
		}
		b, _ := json.MarshalIndent(cfg, "", "  ")
		fmt.Println(string(b))
	default:
		return fmt.Errorf("unknown config command %q", sub)
	}
	return nil
}
