# Competitors: AI-Drive Phase 2 (the location graph)

Researched 2026-12-02 from public sources: GitHub's public API (star and issue counts), project READMEs, Microsoft Learn, and tech press. Star counts are a snapshot. Savings figures in projects' own posts are self-reported, not independently checked.

## 1. Who is there (most direct first)

| Name | Type | What it does | Signal |
| --- | --- | --- | --- |
| [Windows File Explorer agent connector](https://learn.microsoft.com/en-us/windows/ai/mcp/file-connector) | Direct | Built into Windows: an MCP connector with a `search_files` tool (start folder, patterns, type and date filters; returns name, path, date, snippet). Semantic search on Copilot+ PCs. Needs user consent. | Microsoft; public preview since [Ignite, Nov 2025](https://blogs.windows.com/windowsdeveloper/2025/11/18/ignite-2025-furthering-windows-as-the-premier-platform-for-developers-governed-by-security); live for Insiders on Copilot+ PCs per [Thurrott](https://www.thurrott.com/windows/330450/new-windows-11-insider-build-brings-file-explorer-and-settings-connectors-for-ai-agents). No GA date found. |
| [mcp-everything-search](https://github.com/mamertofabian/mcp-everything-search) | Direct | MCP server: one whole-disk file search tool backed by Everything | 372 stars, MIT |
| [everything-mcp](https://github.com/Josephur/everything-mcp) | Direct | Everything for Claude Code; project-scoped by default, global flag for the whole system | 54 stars, MIT |
| [mcp-everything-search (essovius)](https://github.com/essovius/mcp-everything-search) | Direct | Everything command-line wrapper for Claude Desktop | 7 stars, MIT |
| [CodeGraph](https://github.com/colbymchenry/codegraph) | Indirect | Pre-indexed code graph of one repo, auto-synced, served over MCP | **79,378 stars**, MIT |
| [codebase-memory-mcp](https://github.com/DeusData/codebase-memory-mcp) | Indirect | Persistent local graph of code, docs and infrastructure | **49,480 stars**, MIT |
| [grepai](https://github.com/yoanbernabeu/grepai) | Indirect | Local semantic search and call graphs replacing grep | 1,958 stars, MIT |
| [tokensave](https://github.com/aovestdipaperino/tokensave) | Indirect | Code knowledge-graph MCP server, 40+ tools | 750 stars, MIT |
| [Spacedrive](https://github.com/spacedriveapp/spacedrive) | Indirect (vs Phase 1) | Open-source cross-platform file explorer | 39,660 stars, Apache-2.0 |
| [Mango Finder](https://github.com/moyangzhan/mango-finder) | Indirect (vs Phase 1) | Natural-language file search desktop app | 257 stars |
| [Windows semantic search](https://www.microsoft.com/en-us/windows/learning-center/find-files-fast-with-improved-search) | Substitute | Natural-language search in the taskbar, File Explorer and the Copilot app; Copilot+ PCs only | Built into Windows |
| [Everything](https://www.voidtools.com/) used directly | Substitute | Instant filename search | Free |
| The agent's own Glob/Grep/Read | Substitute | What agents do today | One user logged about [23 Read/Grep/Glob calls per prompt](https://dev.to/nicolalessi/i-tracked-every-token-my-ai-coding-agent-consumed-for-a-week-70-was-waste-465) (self-reported) |

Full rows with positioning lines: `founder/competitors.csv`.

## 2. Price range
All of them are free: open source (MIT or Apache-2.0) or bundled with Windows. **The price is zero across the board**, so AI-Drive competes on effort, trust and results, not price. The real "price" users pay is setup (installing Everything, SDK paths, config files), CPU and RAM, and privacy.

## 3. Positioning map
Axes that matter to this buyer: **scope** (one repo, or the whole machine) and **depth** (flat file search, or a graph of relationships).

```
                     RELATIONSHIP GRAPH
                           |
   CodeGraph (79k)         |
   codebase-memory (49k)   |        << EMPTY >>
   tokensave, grepai       |     (whole machine + graph)
                           |
  ONE REPO ----------------+---------------- WHOLE MACHINE
                           |
   Agent's own glob/grep   |   Windows File Explorer connector
                           |   Everything MCP wrappers (372, 54, 7)
                           |   Windows semantic search
                           |
                      FLAT FILE SEARCH
```

The code-graph quadrant is crowded and very popular. Whole-machine flat search is served by small wrappers and, now, by Windows itself. The top-right (whole machine plus relationships) has no clear occupant in this scan.

## 4. What their users complain about (GitHub issues, ranked)

1. **Windows is a second-class platform (strong, 10+ issues).** Flashing console windows from CodeGraph's background process ([#485](https://github.com/colbymchenry/codegraph/issues/485), [#510](https://github.com/colbymchenry/codegraph/issues/510), [#617](https://github.com/colbymchenry/codegraph/issues/617), [#2094](https://github.com/colbymchenry/codegraph/issues/2094)). codebase-memory-mcp has a tracking issue titled "task: Windows platform issues (8 bugs)" ([#394](https://github.com/DeusData/codebase-memory-mcp/issues/394)), plus "Windows-Indexing worker crashed on a file" ([#1145](https://github.com/DeusData/codebase-memory-mcp/issues/1145)) and a hang on startup ([#635](https://github.com/DeusData/codebase-memory-mcp/issues/635)).
2. **Memory, CPU and indexing big trees (strong, 7+ issues).** "Very high CPU usage" ([#45](https://github.com/DeusData/codebase-memory-mcp/issues/45)); "Memory not released after indexing: 20GB+ RSS for 5MB of indexed data" ([#832](https://github.com/DeusData/codebase-memory-mcp/issues/832)); out-of-memory crashes on large repos ([#1654](https://github.com/DeusData/codebase-memory-mcp/issues/1654)); "never finishes indexing large python project" ([#524](https://github.com/DeusData/codebase-memory-mcp/issues/524)); CodeGraph heap out-of-memory ([#610](https://github.com/colbymchenry/codegraph/issues/610), [#1553](https://github.com/colbymchenry/codegraph/issues/1553)).
3. **Setup and connecting to agents (strong, 6+ issues).** "mcp server is not available in Claude Code after install" ([#77](https://github.com/DeusData/codebase-memory-mcp/issues/77)); "Claude.ai Desktop App still cannot start mcp" ([#1582](https://github.com/DeusData/codebase-memory-mcp/issues/1582)); Everything wrapper users stuck on environment variables and the SDK ([#12](https://github.com/mamertofabian/mcp-everything-search/issues/12), [#26](https://github.com/mamertofabian/mcp-everything-search/issues/26), [#9](https://github.com/mamertofabian/mcp-everything-search/issues/9)); a schema error in Gemini CLI ([#21](https://github.com/mamertofabian/mcp-everything-search/issues/21)).
4. **Freshness and sync (3 issues).** "Does it sync automatically?" ([#393](https://github.com/colbymchenry/codegraph/issues/393)); rebuilding stale indexes after upgrades ([#1798](https://github.com/colbymchenry/codegraph/issues/1798)).
5. **Many projects, not one repo (thin: 2 issues).** "Multiple sub-Git projects cannot be indexed as a whole" ([#514](https://github.com/colbymchenry/codegraph/issues/514)); "Share .codegraph index across Git worktrees" ([#1236](https://github.com/colbymchenry/codegraph/issues/1236)). Thin, but it points straight at AI-Drive's scope.
6. **The agent ignores the tool (thin: 1 issue).** "Claude never use codebase-memory-mcp except if I edit the CLAUDE.MD file" ([#69](https://github.com/DeusData/codebase-memory-mcp/issues/69)). Thin, but any MCP tool faces this.

## 5. The gap
**There is a gap, but it is narrower than "AI file search".**

- *Not a gap:* "let agents search my whole disk". Three Everything MCP wrappers do it, and Windows now ships a built-in `search_files` connector for agents. Phase 1 (a natural-language chat to find files) is also covered by Windows semantic search and several open-source apps.
- *Not a gap:* "a graph so agents use fewer tokens inside a repo". CodeGraph (79k stars) and codebase-memory-mcp (49k) own it with exactly the pitch AI-Drive planned: "fewer tokens, fewer tool calls, 100% local".
- **The gap:** a **lightweight, Windows-native map across all of a user's projects and folders.** It would answer "which repo, folder or document is X in, and what belongs with it", then hand off to the code graphs. The evidence: the whole-machine-plus-graph quadrant is empty; code-graph users ask for multi-project indexing (#514, #1236); and the leaders' most common complaints are Windows bugs, memory blowups and setup failures. A tool that indexes metadata only (no code parsing), runs in tens of MB, installs with one command and is reliable on Windows answers all three.
- **Demand warning:** whole-disk search wrappers have at most 372 stars, while in-repo code graphs have up to 79k. Developers clearly care far more about the in-repo problem. The cross-project problem is real but unproven at scale. This is exactly what the board's benchmark condition has to test.

## 6. The threat
1. **Microsoft (highest).** The File Explorer connector already gives every Windows agent file search, with semantic search on Copilot+ PCs. If it reaches general availability on all PCs, flat whole-disk search for agents becomes a free OS default. AI-Drive must be clearly better than `search_files`: relationships, project awareness, speed and token cost.
2. **CodeGraph and codebase-memory-mcp.** Each has a big user base, and multi-project indexing is already requested in CodeGraph's issues. Adding a "workspace of repos" mode would take the developer side of the gap in a release or two.
3. **Everything MCP wrappers.** Any of them could add folder summaries and project detection over a weekend. The index is not the moat.
