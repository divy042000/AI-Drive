// Command aidrive-mcp is the MCP server that AI agents launch. It talks MCP over
// standard input and output and only ever reads the index.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/divy042000/AI-Drive/internal/config"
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

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := mcpserver.New(st).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, "aidrive-mcp:", err)
		os.Exit(1)
	}
}
