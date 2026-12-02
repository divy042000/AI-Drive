// Command aidrive-mcp is the MCP server that AI agents launch. It talks MCP over
// standard input and output and only ever reads the index.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/learn"
	"github.com/divy042000/AI-Drive/internal/mcpserver"
	"github.com/divy042000/AI-Drive/internal/store"
	"github.com/divy042000/AI-Drive/internal/version"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if len(os.Args) > 1 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("aidrive-mcp", version.Version)
		return
	}
	// Standard output carries the protocol, so anything human-readable goes to standard error.
	dbPath := config.DBPath()
	if _, err := os.Stat(dbPath); err != nil {
		fmt.Fprintf(os.Stderr, "aidrive-mcp: no index at %s - run \"aidrive scan\" first\n", dbPath)
		os.Exit(1)
	}
	st, err := store.Open(dbPath, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, "aidrive-mcp: cannot open the index:", err)
		os.Exit(1)
	}
	defer st.Close()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "aidrive-mcp: settings ignored, using defaults:", err)
	}
	if v := os.Getenv("AIDRIVE_SCOPE"); v != "" {
		cfg.Scope = v
	}
	cwd, _ := os.Getwd()
	opt := mcpserver.Options{Policy: mcpserver.NewPolicy(cfg, cwd)}
	if os.Getenv("AIDRIVE_NO_USAGE_LOG") == "" {
		opt.UsageLog = filepath.Join(config.DataDir(), "usage.jsonl")
	}
	if cfg.Learn { // the opt-in history; opened read-only, and only when the user turned it on
		if h, err := learn.Open(config.HistoryPath(), true); err == nil {
			opt.History = h
			defer h.Close()
		}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := mcpserver.NewWithOptions(st, opt).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "aidrive-mcp:", err)
		os.Exit(1)
	}
}
