package main

import (
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/divy042000/AI-Drive/internal/config"
	"github.com/divy042000/AI-Drive/internal/mcpserver"
	"github.com/divy042000/AI-Drive/internal/store"
)

// cmdProjects runs the same code as the MCP project tools, from the command line:
//
//	aidrive projects [--type rust] [--lang Go] [--name word] [--since 30] [--limit 20]
//	aidrive project-of <path>
//	aidrive recent [--days 14] [--limit 15]
//	aidrive overview <path> [--depth 2]
func cmdProjects(cmd string, args []string) error {
	fs := flag.NewFlagSet(cmd, flag.ExitOnError)
	typ := fs.String("type", "", "project type: git, node, python, rust, go, dotnet, java, documents")
	lang := fs.String("lang", "", "main language")
	name := fs.String("name", "", "words in the project name")
	since := fs.Int("since", 0, "only projects active in the last N days")
	days := fs.Int("days", 14, "recent: look back this many days")
	depth := fs.Int("depth", 1, "overview: levels to show")
	limit := fs.Int("limit", 15, "maximum results")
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
	st, err := store.Open(config.DBPath(), true)
	if err != nil {
		return fmt.Errorf("no index yet - run \"aidrive scan\" first (%w)", err)
	}
	defer st.Close()
	cache := mcpserver.NewProjectCache()
	now := time.Now()
	path := strings.Join(pos, " ")
	switch cmd {
	case "projects":
		fmt.Println(mcpserver.Projects(st, cache, mcpserver.ProjectsArgs{Type: *typ, Language: *lang, Name: *name, SinceDays: *since, Limit: *limit}, now))
	case "project-of":
		fmt.Println(mcpserver.ProjectOf(st, cache, mcpserver.ProjectOfArgs{Path: path}, now))
	case "recent":
		fmt.Println(mcpserver.Recent(st, cache, mcpserver.RecentArgs{Days: *days, Limit: *limit}, now))
	case "overview":
		fmt.Println(mcpserver.Overview(st, mcpserver.OverviewArgs{Path: path, Depth: *depth}, now))
	}
	return nil
}
