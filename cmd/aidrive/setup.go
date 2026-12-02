package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/format"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/service"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/divy042000/AI-Drive/internal/winutil"
)

// agentHint is the one line that makes agents actually use the tool. Without it they mostly
// prefer their own search tools (see docs/FUNCTIONAL_SPEC.md section 11).
const agentHint = "To locate a file or folder by name anywhere on this computer, call the aidrive find tool " +
	"(mcp__aidrive__find) first, before searching with Glob, Grep, Bash or PowerShell."

// mcpExe returns the path of aidrive-mcp.exe next to this program.
func mcpExe() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	p := filepath.Join(filepath.Dir(self), "aidrive-mcp.exe")
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("aidrive-mcp.exe not found next to aidrive.exe (%s); build or reinstall it", filepath.Dir(self))
	}
	return p, nil
}

// agentConfigPath returns the MCP settings file of an agent that keeps one.
func agentConfigPath(agent string) string {
	switch agent {
	case "cursor":
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".cursor", "mcp.json")
	case "claude-desktop":
		return filepath.Join(os.Getenv("APPDATA"), "Claude", "claude_desktop_config.json")
	}
	return ""
}

// mergeMCPConfig adds the aidrive server to an MCP settings file, keeping everything else
// and saving the old file as .bak first. A file that is not valid JSON is never overwritten.
func mergeMCPConfig(path, exe string) error {
	root := map[string]any{}
	old, err := os.ReadFile(path)
	switch {
	case err == nil:
		if len(strings.TrimSpace(string(old))) > 0 {
			if err := json.Unmarshal(old, &root); err != nil {
				return fmt.Errorf("%s is not valid JSON, so it was left alone (%w)", path, err)
			}
		}
		if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
			return err
		}
	case errors.Is(err, fs.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	default:
		return err
	}
	servers, _ := root["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}
	servers["aidrive"] = map[string]any{"command": exe, "args": []string{}}
	root["mcpServers"] = servers
	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// cmdSetup connects AI-Drive to an agent: it prints the settings, or writes them with --apply.
func cmdSetup(args []string) error {
	fs := flag.NewFlagSet("setup", flag.ExitOnError)
	apply := fs.Bool("apply", false, "write the settings instead of only printing them")
	var pos, flagArgs []string
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			flagArgs = append(flagArgs, a)
		} else {
			pos = append(pos, a)
		}
	}
	fs.Parse(flagArgs)
	if len(pos) != 1 || (pos[0] != "claude-code" && pos[0] != "cursor" && pos[0] != "claude-desktop") {
		return fmt.Errorf("usage: aidrive setup claude-code|cursor|claude-desktop [--apply]")
	}
	agent := pos[0]
	exe, err := mcpExe()
	if err != nil {
		return err
	}
	switch agent {
	case "claude-code":
		cmdLine := fmt.Sprintf(`claude mcp add aidrive -- "%s"`, exe)
		if !*apply {
			fmt.Println("Run this once to connect Claude Code:\n\n  " + cmdLine)
		} else {
			out, err := exec.Command("claude", "mcp", "add", "aidrive", "--", exe).CombinedOutput()
			fmt.Print(string(out))
			if err != nil {
				return fmt.Errorf("claude mcp add failed: %w (run it yourself: %s)", err, cmdLine)
			}
			fmt.Println("Connected to Claude Code.")
		}
	default:
		path := agentConfigPath(agent)
		if !*apply {
			fmt.Printf("Add this to %s (under \"mcpServers\"):\n\n  \"aidrive\": {\"command\": %q, \"args\": []}\n\n", path, exe)
			fmt.Println("Or let aidrive do it (the old file is kept as .bak):  aidrive setup " + agent + " --apply")
		} else {
			if err := mergeMCPConfig(path, exe); err != nil {
				return err
			}
			fmt.Printf("Updated %s (backup: %s.bak). Restart %s to load it.\n", path, path, agent)
		}
	}
	fmt.Println("\nAgents often prefer their own search tools. Add this line to the agent's instructions")
	fmt.Println("(for Claude Code: CLAUDE.md) so it uses AI-Drive first:\n\n  " + agentHint)
	return nil
}

type checkResult struct {
	level, name, detail, fix string // level: OK, WARN or FAIL
}

func (c checkResult) print() {
	fmt.Printf("  [%-4s] %s", c.level, c.name)
	if c.detail != "" {
		fmt.Printf(": %s", c.detail)
	}
	fmt.Println()
	if c.fix != "" && c.level != "OK" {
		fmt.Printf("         fix: %s\n", c.fix)
	}
}

// fileMentions reports whether a text file exists and mentions the word.
func fileMentions(path, word string) bool {
	b, err := os.ReadFile(path)
	return err == nil && strings.Contains(strings.ToLower(string(b)), word)
}

// cmdDoctor checks the whole setup and says how to fix what is wrong.
func cmdDoctor(args []string) error {
	var res []checkResult
	add := func(level, name, detail, fix string) { res = append(res, checkResult{level, name, detail, fix}) }

	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		add("FAIL", "index", "none at "+config.DBPath(), "run: aidrive quickstart  (or aidrive scan)")
	} else {
		defer st.Close()
		c, _ := st.Counts()
		if c.Total() == 0 {
			add("FAIL", "index", "empty", "run: aidrive scan")
		} else {
			add("OK", "index", fmt.Sprintf("%d entries, %s", c.Total(), format.Size(st.FileSize())), "")
		}
		if v := st.GetMeta("last_seen_alive"); v == "" {
			add("WARN", "indexer", "has never run, so new files will not appear", "run: aidrive run  (or install the service: aidrive service install, as administrator)")
		} else {
			secs, _ := strconv.ParseInt(v, 10, 64)
			if age := time.Since(time.Unix(secs, 0)); age > 3*time.Minute {
				add("WARN", "indexer", fmt.Sprintf("last seen %s ago", age.Round(time.Minute)), "run: aidrive run  (or install the service)")
			} else {
				add("OK", "indexer", "running, mode "+st.GetMeta("mode"), "")
			}
		}
		if e := st.GetMeta("last_error"); e != "" {
			add("WARN", "last error", e, "see the log in "+config.LogDir())
		}
	}
	if winutil.IsAdmin() {
		add("OK", "change journal", "this shell is an administrator, so the fast journal mode is available", "")
	} else {
		add("OK", "change journal", "not an administrator: folder watching is used instead (fine for most people)", "")
	}
	if exe, err := mcpExe(); err != nil {
		add("FAIL", "aidrive-mcp.exe", err.Error(), "reinstall, or build it: go build -o bin\\aidrive-mcp.exe ./cmd/aidrive-mcp")
	} else {
		add("OK", "aidrive-mcp.exe", exe, "")
	}
	if out, err := exec.Command("sc", "query", service.Name).CombinedOutput(); err == nil && strings.Contains(string(out), "RUNNING") {
		add("OK", "service", "installed and running", "")
	} else if err == nil {
		add("WARN", "service", "installed but not running", "run: aidrive service start  (as administrator)")
	} else {
		add("OK", "service", "not installed (optional; use aidrive run or Startup instead)", "")
	}
	connected := []string{}
	if _, err := exec.LookPath("claude"); err == nil {
		if out, err := exec.Command("claude", "mcp", "list").CombinedOutput(); err == nil && strings.Contains(strings.ToLower(string(out)), "aidrive") {
			connected = append(connected, "claude-code")
		}
	}
	for _, a := range []string{"cursor", "claude-desktop"} {
		if fileMentions(agentConfigPath(a), "aidrive") {
			connected = append(connected, a)
		}
	}
	if len(connected) == 0 {
		add("WARN", "agents", "not connected to any agent", "run: aidrive setup claude-code  (or cursor, claude-desktop)")
	} else {
		sort.Strings(connected)
		add("OK", "agents", "connected to "+strings.Join(connected, ", "), "")
	}
	cfg, err := config.Load()
	if err != nil {
		add("FAIL", "settings", err.Error(), "fix or delete "+config.Path())
	} else {
		add("OK", "settings", fmt.Sprintf("scope %q, %d deny and %d redact rules", cfg.Scope, len(cfg.DenyPaths), len(cfg.RedactPaths)), "")
	}
	if !cfg.Learn {
		add("OK", "history", "off (optional): aidrive learn enable adds \"used together\" evidence", "")
	} else if h, err := learn.Open(config.HistoryPath(), true); err != nil {
		add("WARN", "history", "on, but nothing stored yet", "run: aidrive learn ingest")
	} else {
		a, _, e, _ := h.Count()
		h.Close()
		add("OK", "history", fmt.Sprintf("on: %d accesses in %d stretches of work", a, e), "")
	}
	fmt.Println("AI-Drive doctor")
	bad := 0
	for _, r := range res {
		r.print()
		if r.level == "FAIL" {
			bad++
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d problem(s) found", bad)
	}
	return nil
}

// cmdSavings reports how the tools have been used. It does not claim a saving: AI-Drive cannot
// see how many calls an agent would have made without it.
func cmdSavings(args []string) error {
	path := filepath.Join(config.DataDir(), "usage.jsonl")
	f, err := os.Open(path)
	if err != nil {
		fmt.Println("No usage recorded yet. Connect an agent (aidrive setup) and use it for a while.")
		return nil
	}
	defer f.Close()
	type rec struct {
		T     int64  `json:"t"`
		Tool  string `json:"tool"`
		Chars int    `json:"chars"`
	}
	calls := map[string]int{}
	chars := map[string]int{}
	var first, last int64
	total, totalChars := 0, 0
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r rec
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.Tool == "" {
			continue
		}
		calls[r.Tool]++
		chars[r.Tool] += r.Chars
		total++
		totalChars += r.Chars
		if first == 0 || r.T < first {
			first = r.T
		}
		if r.T > last {
			last = r.T
		}
	}
	if total == 0 {
		fmt.Println("No usage recorded yet.")
		return nil
	}
	fmt.Printf("AI-Drive usage, %s to %s\n", time.Unix(first, 0).Format("2006-01-02"), time.Unix(last, 0).Format("2006-01-02"))
	tools := make([]string, 0, len(calls))
	for t := range calls {
		tools = append(tools, t)
	}
	sort.Strings(tools)
	for _, t := range tools {
		fmt.Printf("  %-11s %5d calls, about %d tokens returned\n", t, calls[t], chars[t]/4)
	}
	fmt.Printf("  %-11s %5d calls, about %d tokens returned\n", "total", total, totalChars/4)
	fmt.Println("\nThis is usage, not savings. AI-Drive cannot see how many calls an agent would have made")
	fmt.Println("without it. A pilot benchmark found no saving on simple name lookups (see")
	fmt.Println("docs/FUNCTIONAL_SPEC.md section 11); treat any saving as unproven until you measure it.")
	fmt.Println("The log holds only tool names, answer sizes and times, never queries or paths.")
	return nil
}

// safeToRemove guards the uninstall: only a folder that looks like AI-Drive's own data folder.
func safeToRemove(dir string) bool {
	dir = filepath.Clean(dir)
	if dir == "" || dir == "." || filepath.Dir(dir) == dir { // empty or a drive root
		return false
	}
	if home, err := os.UserHomeDir(); err == nil && strings.EqualFold(dir, filepath.Clean(home)) {
		return false
	}
	switch strings.ToLower(filepath.Base(dir)) {
	case "aidrive", ".aidrive":
		return true
	}
	for _, marker := range []string{"index.db", "config.toml"} {
		if _, err := os.Stat(filepath.Join(dir, marker)); err == nil {
			return true
		}
	}
	return false
}

// cmdUninstall removes the service, the index, the settings and the logs.
func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ExitOnError)
	yes := fs.Bool("yes", false, "really remove everything (without it, only a list is shown)")
	keep := fs.Bool("keep-data", false, "keep the index, settings and logs")
	fs.Parse(args)
	dirs := []string{config.DataDir()}
	if sd := config.ServiceDir(); sd != "" && !strings.EqualFold(sd, dirs[0]) {
		dirs = append(dirs, sd)
	}
	fmt.Println("AI-Drive uninstall will:")
	fmt.Println("  - stop and remove the Windows service, if installed")
	if !*keep {
		for _, d := range dirs {
			fmt.Println("  - delete the data folder", d)
		}
	}
	fmt.Println("  - NOT touch your files, and NOT remove aidrive.exe itself (delete its folder, or run scripts\\uninstall.ps1)")
	if !*yes {
		fmt.Println("\nNothing was changed. Run again with --yes to do it.")
		return nil
	}
	_ = service.Stop()
	if err := service.Uninstall(); err == nil {
		fmt.Println("Service removed.")
	}
	if !*keep {
		for _, d := range dirs {
			if _, err := os.Stat(d); err != nil {
				continue
			}
			if !safeToRemove(d) {
				fmt.Println("Left alone (does not look like an AI-Drive folder):", d)
				continue
			}
			if err := os.RemoveAll(d); err != nil {
				fmt.Println("Could not fully remove", d, ":", err)
			} else {
				fmt.Println("Removed", d)
			}
		}
	}
	fmt.Println("\nAlso disconnect the agents:  claude mcp remove aidrive   (Cursor and Claude Desktop: delete the \"aidrive\" entry from their MCP settings)")
	return nil
}

// cmdQuickstart is the first-run experience: choose folders, scan with progress, run a test query.
func cmdQuickstart(args []string) error {
	fs := flag.NewFlagSet("quickstart", flag.ExitOnError)
	yes := fs.Bool("yes", false, "accept the default folders without asking")
	fs.Parse(args)
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fmt.Println("AI-Drive quickstart\n\nThese folders will be indexed (names, sizes and dates only; file contents are never read):")
	for _, r := range cfg.Roots {
		fmt.Println("  ", r)
	}
	if !*yes {
		fmt.Print("\nIndex these folders? [Y/n] ")
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(line)); a == "n" || a == "no" {
			fmt.Println("Edit the list with:  aidrive config init   then change \"roots\" in", config.Path())
			return nil
		}
	}
	if _, err := config.WriteDefault(config.Path()); err != nil {
		return err
	}
	if err := cmdScan(nil); err != nil {
		return err
	}
	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		return err
	}
	defer st.Close()
	var sample string
	_ = st.DB.QueryRow(`SELECT name FROM node WHERE kind = 0 AND length(name) >= 6 ORDER BY modified DESC LIMIT 1`).Scan(&sample)
	if sample != "" {
		fmt.Printf("\nTest query: a file you changed recently is %q. Finding it by name:\n\n", sample)
		if err := cmdFind([]string{strings.TrimSuffix(sample, filepath.Ext(sample)), "--limit", "3"}); err != nil {
			return err
		}
	}
	fmt.Println("\nNext: connect an agent with  aidrive setup claude-code  (or cursor, claude-desktop),")
	fmt.Println("then keep the index fresh with  aidrive run  (or  aidrive service install  as administrator).")
	return nil
}
