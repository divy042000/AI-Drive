# AI-Drive

A local, read-only map of your Windows computer that AI agents can query, so they find a file or
folder in one call instead of listing and searching folder after folder.

> **Status: Phase 1 (early, pre-release).** The indexer, search and MCP server work and are fast.
> **A first benchmark found no token saving on simple name lookups** (agents already find named files in
> 2-3 calls), so the benefit is unproven; see [`docs/FUNCTIONAL_SPEC.md`](docs/FUNCTIONAL_SPEC.md)
> section 11 before relying on any claim below.

## What it does

- Scans the folders you choose (default: your user profile) and keeps a small SQLite index of names,
  sizes and dates. It never reads file contents and never changes your files.
- Stays fresh while it runs: new, renamed, moved and deleted files show up in well under a second.
- Answers `find` from AI agents over the Model Context Protocol (MCP): works with Claude Code,
  Cursor, Claude Desktop and any other MCP client.
- Everything stays on your machine. No network access, no telemetry.

## Try it

Requires Go 1.26 or newer (Go downloads it automatically for this project).

```powershell
go build -o bin\aidrive.exe .\cmd\aidrive
go build -o bin\aidrive-mcp.exe .\cmd\aidrive-mcp

bin\aidrive.exe scan                  # first scan (about 20 seconds for 275,000 files)
bin\aidrive.exe find btep report      # search from the command line
bin\aidrive.exe run                   # keep the index fresh (leave it running)
bin\aidrive.exe status
```

Connect Claude Code:

```powershell
claude mcp add aidrive -- "C:\full\path\to\bin\aidrive-mcp.exe"
```

**Tell your agent to use it.** Agents often prefer their own search tools. Add this line to your
`CLAUDE.md` (or the equivalent instructions file of your agent):

> To locate a file or folder by name anywhere on this computer, call the `aidrive` `find` tool first,
> before searching with Glob, Grep, Bash or PowerShell.

## Commands

| Command | What it does |
| --- | --- |
| `aidrive scan [--root PATH]` | Scan now |
| `aidrive find QUERY [--kind file\|dir] [--ext pdf] [--under FOLDER] [--since 7d] [--limit N]` | Search |
| `aidrive quickstart` | First run: choose folders, scan, try a search |
| `aidrive projects` / `project-of` / `recent` / `overview` | The project map (the same tools agents get) |
| `aidrive setup claude-code|cursor|claude-desktop [--apply]` | Connect an AI agent |
| `aidrive doctor` | Check the setup and print fixes |
| `aidrive savings` | Show how the tools were used (usage, not a savings claim) |
| `aidrive uninstall [--yes]` | Remove the service and the data folder |
| `aidrive run` | Watch for changes and keep the index fresh |
| `aidrive status` | Index size, freshness, last error |
| `aidrive config [init\|path]` | Show or create the settings file |
| `aidrive service install\|uninstall\|start\|stop` | Run at boot as a Windows service (administrator) |

## Settings

`%LOCALAPPDATA%\AIDrive\config.toml` (create with `aidrive config init`). A running indexer picks up
changes within about 10 seconds.

```toml
roots = ['C:\Users\you', 'D:\']          # what to index
exclude_names   = ['appdata', '$recycle.bin']   # never indexed, anywhere
no_descend_names = ['.git', 'node_modules']     # the folder is listed, its contents are not
exclude_paths   = ['C:\Windows']                # never indexed
exclude_globs   = ['*.tmp', '~$*']
rescan_hours = 6
```

## How it works

```
 agent --MCP--> aidrive-mcp.exe --reads--> index.db <--writes-- aidrive run (indexer)
                                                                  |-- first scan: parallel directory walk
                                                                  |-- live updates: NTFS change journal (administrator)
                                                                  |                 or folder watching (no administrator)
                                                                  '-- safety-net rescan every few hours
```

## Development

```powershell
go vet ./...
go test ./... -count=1
```

Tools: `tools/genindex` (synthetic 1M-entry benchmark), `tools/benchsearch` (search latency on a real
index), `tools/sqlq` (read-only SQL against an index), `benchmark/` (agent token benchmark),
`scripts/verify-journal.ps1` (change-journal check; needs an administrator terminal).

## Licence

MIT. See `LICENSE`.

## What agents get

Five read-only MCP tools: `find` (by name), `projects` (your code and document projects, by type or
language), `project_of` (which project a path belongs to), `recent` (what you worked on lately) and
`overview` (a folder's layout in one answer).

## Privacy and control

Deny lists, redact lists and a scope mode (`roots`, `project`, `machine`) are enforced inside every tool.
No telemetry, no network access, no file contents stored. Details: [`docs/PRIVACY.md`](docs/PRIVACY.md).

## Install

```powershell
.\scripts\install.ps1      # per-user, no administrator needed; starts at sign-in
aidrive doctor             # checks everything and prints fixes
```

Releases (unsigned for now; verify the SHA-256 on the release page) are built by `.github/workflows/release.yml`.
Problems: [`docs/TROUBLESHOOTING.md`](docs/TROUBLESHOOTING.md).

## Status

Phases 1 to 3 are built (see `docs/PHASE1_TASKS.md`, `PHASE2_TASKS.md`, `PHASE3_TASKS.md`). The open question is
whether it saves agents effort: the pilot benchmarks found no saving on name lookups.
