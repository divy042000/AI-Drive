# AI-Drive: phase-wise implementation plan

**Product, in one sentence:** a local Windows service that keeps an up-to-date map of all your projects and folders and gives it to AI agents over MCP, so an agent finds where something lives in one call instead of many.

**Built on:** the board review (`founder/board.md`) and competitor scan (`founder/competitors.md`).
**Status:** draft, 2026-12-02. Every number below is a target to measure, not a result.

---

## 0. Scope and principles

**In scope:** whole-machine map of folders, files and projects (names and metadata, not contents); project detection; relationships between items; MCP tools for agents; Windows 10 and 11.

**Out of scope for v1:** parsing code inside a repo (CodeGraph and codebase-memory-mcp do that; we hand off to them); full-text or semantic search of file contents; a chat app or BYOK; macOS and Linux; cloud sync; any network access.

**Principles**
1. **Measure before building.** Phase 0 is a go/no-go gate.
2. **Read-only.** AI-Drive never creates, moves, edits or deletes user files.
3. **Local and private.** Nothing leaves the machine. No telemetry.
4. **Light.** Metadata only, so memory stays small.
5. **Windows first, done properly.** Windows reliability is the competitors' biggest weak spot.

---

## 1. Key decisions (to confirm before Phase 1)

| # | Decision | Recommendation | Why | Alternatives |
| --- | --- | --- | --- | --- |
| D1 | Language | **Go** | Single small `.exe`, low memory, an official MCP Go SDK, Windows APIs through `golang.org/x/sys/windows`, and easier for a solo developer than Rust | Rust (smallest footprint, steeper learning curve); C#/.NET with Native AOT (best Windows integration, official MCP C# SDK) |
| D2 | Storage | **SQLite** (one file, WAL mode, FTS5 for name search) | Embedded, reliable, easy to inspect, no server | An embedded key-value store; a graph database (overkill for v1) |
| D3 | Change tracking | **NTFS USN change journal** via a background service; **fallback** to folder watching plus periodic rescans when not admin | The journal catches every change on the drive cheaply, including while the app was off | Folder watching only (misses changes while off; many handles on big trees) |
| D4 | Process layout | **Two processes:** an indexer service (runs at startup, owns the database) and a small MCP server launched by the agent, talking over a named pipe | Reading the change journal needs admin rights; the agent-launched process should not. Keeps the database single-writer. | One process (simpler, but needs admin or loses the journal) |
| D5 | Licence | **MIT** | Same as the competitors; friendly to companies | Apache-2.0 |
| D6 | Name | Pick before public launch | "AI-Drive" sounds like cloud storage | Waypoint, DiskMap, ProjectAtlas (check GitHub, domains, trademarks) |

---

## 2. Architecture (target for v1)

```
  Claude Code / Cursor / Claude Desktop
              |  MCP (stdio)
              v
   aidrive-mcp.exe   (per agent session, user rights, read-only)
              |  named pipe (current user only)
              v
   aidrive-indexer   (Windows service or tray app, starts with Windows)
     |-- Scanner        first full scan (MFT enumeration, or a directory walk as fallback)
     |-- Change tracker USN journal reader, or folder watcher in fallback mode
     |-- Project detector  markers -> project nodes
     |-- Relationship builder  edges between items
     |-- Query engine   find / project_of / related / recent
              |
              v
   %LOCALAPPDATA%\AIDrive\index.db   (SQLite)
   %LOCALAPPDATA%\AIDrive\config.toml
```

**Data model (first draft)**
- `node(id, kind[file|folder|project], path, name, ext, size, created, modified, parent_id, volume, file_ref)`
- `project(node_id, type[git|node|python|dotnet|java|docs|...], languages, marker_files, last_activity)`
- `edge(src, dst, kind[contains|in_project|name_link|sibling_cluster|co_accessed], weight, updated)`
- `access(node_id, ts, source[user|agent])` (Phase 4, opt-in)
- `meta(key, value)`: schema version, journal ID and last USN per volume

---

## 3. Phases

Each phase lists **functional requirements (FR)**, **non-functional requirements (NFR)**, deliverables and an **exit gate**. Durations assume one developer part-time and are rough.

### Phase 0: Validate the problem (1–2 weeks) — go/no-go gate

**Goal:** prove agents waste enough calls and tokens finding things across folders to justify the product.

Functional requirements
- **FR-0.1** A benchmark set of at least 10 realistic cross-folder tasks on a real Windows machine (for example "open the billing project and add a field", "find last month's BTEP report and summarise it", "which of my repos use React?").
- **FR-0.2** A harness that runs each task with Claude Code and records tool calls, input and output tokens, wall time and success, from session transcripts.
- **FR-0.3** Three conditions per task: (a) the agent's own tools only, (b) an existing whole-disk search (an Everything MCP wrapper, and the Windows File Explorer connector where available), (c) a hand-built prototype map (a JSON file or a script answering `find` and `project_of`).
- **FR-0.4** At least 3 runs per task and condition; report the median.

Non-functional requirements
- **NFR-0.1** Reproducible: tasks, prompts, scripts and raw numbers committed to `benchmark/`.
- **NFR-0.2** Fair: same model, same prompts, fresh session for each run.

Deliverables: `benchmark/` folder and `benchmark/RESULTS.md`.

**Exit gate**
- **Go** if (c) cuts the tool calls or tokens spent *finding things* by **at least 5x versus (a)** and clearly beats (b). The board's Monopoly lens asks for 10x; treat 10x as the launch-headline target.
- **Pivot or stop** if the saving is under 2x, or (b) already gets most of it.

---

### Phase 1: Core indexer and `find` (3–4 weeks)

**Goal:** a reliable, light, always-fresh index of the machine that an agent can search.

**Step-by-step breakdown:** `docs/PHASE1_TASKS.md` (steps 1.1–1.8, with the Phase 0 benchmark run after step 1.5).

Functional requirements
- **FR-1.1** Full scan of selected roots on first run. Default roots: the user profile folders and non-system drives. Default excludes: `C:\Windows`, `Program Files`, `$Recycle.Bin`, `System Volume Information`, `AppData`, `node_modules`, `.git` internals, `__pycache__`, `.venv`, `bin/obj`, `target`, `dist`.
- **FR-1.2** Incremental updates for create, rename, move and delete using the USN journal, including changes made while the indexer was not running (resume from the last saved USN).
- **FR-1.3** Fallback mode without admin rights: folder watching plus a scheduled rescan.
- **FR-1.4** Detect journal overflow or reset (journal ID changed) and rescan the affected volume.
- **FR-1.5** Config file for include and exclude roots and glob patterns; changes apply without a restart.
- **FR-1.6** MCP server exposing **`find(query, kind?, ext?, under?, modified_after?, limit?)`**: fuzzy and partial name matching ranked by name match, recency and path depth.
- **FR-1.7** Every result's path is checked to exist before it is returned (no dead paths).
- **FR-1.8** CLI: `aidrive status | scan | find <q> | config`.

Non-functional requirements
- **NFR-1.1 Index speed:** first scan of 1 million entries in **under 2 minutes** with MFT enumeration and **under 10 minutes** with a directory walk.
- **NFR-1.2 Memory:** indexer **under 100 MB RAM** steady-state at 1 million entries; MCP process **under 30 MB**.
- **NFR-1.3 CPU:** **under 1% average** when idle; indexing runs at low priority and backs off when on battery.
- **NFR-1.4 Disk:** index **under 300 MB** per 1 million entries.
- **NFR-1.5 Query latency:** `find` p95 **under 50 ms** at 1 million entries.
- **NFR-1.6 Freshness:** a change on disk is visible to queries within **2 seconds** (journal mode) or **60 seconds** (fallback).
- **NFR-1.7 Robustness:** handles long paths (over 260 characters), Unicode and non-English names, junctions and symlinks without looping, locked or permission-denied folders, and removable or network drives coming and going. No crash on any single bad entry.
- **NFR-1.8 Token budget:** a `find` response is **under 1,500 tokens** by default (compact output, paging for more).

Deliverables: indexer, MCP server with `find`, CLI, unit and integration tests, a 1-million-entry synthetic test tree.
**Exit gate:** all NFR-1 targets met on the test tree and on your own machine for one week of daily use.

---

### Phase 2: Projects and the map (3–4 weeks)

**Goal:** turn the file list into a map of projects, which is the core difference from plain file search.

Functional requirements
- **FR-2.1** Project detection from markers: `.git`, `package.json`, `pyproject.toml`/`requirements.txt`, `*.sln`/`*.csproj`, `pom.xml`/`build.gradle`, `Cargo.toml`, `go.mod`; plus **document projects** (folders dominated by Office, PDF or image files).
- **FR-2.2** For each project: type, main languages (by file extension counts), a short README excerpt (first heading and line only, opt-out), size and last-activity date.
- **FR-2.3** Nested projects (monorepos, sub-repos) are kept as parent and child, not merged.
- **FR-2.4** MCP tool **`project_of(path)`**: which project a path belongs to, plus its summary.
- **FR-2.5** MCP tool **`projects(filter?)`**: list projects by type, language, name or recent activity.
- **FR-2.6** MCP tool **`recent(days?, kind?)`**: the most recently changed projects and folders.
- **FR-2.7** MCP tool **`overview(path?)`**: a compact outline of a folder or project (top-level layout, key files), so an agent skips the `ls` round-trips.
- **FR-2.8** Every result includes a freshness stamp (`indexed_at`) and an existence check.

Non-functional requirements
- **NFR-2.1** Project detection precision **at least 95%** on a hand-labelled sample of 100 folders.
- **NFR-2.2** `overview` output **under 1,000 tokens** for a typical project; configurable depth.
- **NFR-2.3** Tool descriptions are short and clear so agents actually choose them (competitor issue: agents ignore MCP tools unless told).
- **NFR-2.4** Phase 0 benchmark re-run: **at least 5x** fewer finding calls or tokens versus agent-only.

Deliverables: project layer, 4 new tools, re-run benchmark results.
**Exit gate:** NFR-2.4 met; you use it daily for two weeks without falling back to manual searching.

---

### Phase 3: Install, trust and public launch v0.1 (3 weeks)

**Goal:** someone else installs it in under five minutes and trusts it.

Functional requirements
- **FR-3.1** One-command install (`winget install` and a signed `.msi` or `.exe`), and a clean uninstall that removes the service, index and config.
- **FR-3.2** `aidrive setup claude-code` (and `cursor`, `claude-desktop`) writes the MCP config line, or prints it to paste.
- **FR-3.3** First-run experience: choose folders, see indexing progress, then a test query.
- **FR-3.4** Privacy controls: include and exclude lists, a **redact** list (paths shown as `<redacted>`), and a **deny** list the agent can never see.
- **FR-3.5** **Scope modes** for agent queries: `project` (current working folder only), `allowed roots` (default) or `whole machine` (opt-in).
- **FR-3.6** `aidrive savings`: an estimate of calls and tokens saved, from tool-call logs (stored locally only).
- **FR-3.7** `aidrive doctor`: checks service, journal access, pipe and agent config, and prints fixes.
- **FR-3.8** Optional registration in the Windows On-Device Registry (the agent connector registry) if it is generally available by then.

Non-functional requirements
- **NFR-3.1 Time to first value:** install to first useful answer in an agent in **under 5 minutes** on a typical developer machine.
- **NFR-3.2 Security:** no network listeners; named pipe locked to the current user; MCP server read-only; service runs with the least rights needed; signed binaries; dependencies scanned in CI.
- **NFR-3.3 Privacy:** zero telemetry; the index never contains file contents beyond the opt-out README excerpt; the docs state exactly what is stored.
- **NFR-3.4 Compatibility:** Windows 10 22H2 and Windows 11; x64 and ARM64; tested with Claude Code, Cursor and Claude Desktop.
- **NFR-3.5 Windows polish:** no console windows flashing, no UAC prompts after install, survives sleep, hibernate and reboot.
- **NFR-3.6 Documentation:** README with the benchmark headline, a GIF, setup per agent, privacy page, and troubleshooting.

Deliverables: installers, setup commands, docs, public benchmark, v0.1 release, MCP directory listings, launch post.
**Exit gate:** 5 outside testers install it unaided in under 5 minutes; no high-severity bugs open.

---

### Phase 4: The learning graph (4–6 weeks, after launch)

**Goal:** build the part a copycat cannot rebuild in one scan.

Functional requirements
- **FR-4.1** Opt-in access log: which files and folders the user and agents open, with timestamps (local only, auto-expires after a configurable period, default 90 days).
- **FR-4.2** Relationship edges: `co_accessed` (used in the same session), `name_link` (similar names across folders, such as `report_v2.docx` and `report_data.xlsx`), `sibling_cluster` (same folder, type and date).
- **FR-4.3** MCP tool **`related(path or project, limit?)`**: ranked related items with a one-line reason for each ("opened together 12 times").
- **FR-4.4** Ranking in `find` and `projects` uses access history (things you use most come first).
- **FR-4.5** `aidrive forget <path>` and `aidrive forget --all` to clear history.

Non-functional requirements
- **NFR-4.1** `related` precision **at least 70%** judged on 50 sampled queries.
- **NFR-4.2** Access logging adds **under 1% CPU** and **under 20 MB** RAM.
- **NFR-4.3** History is stored only on the machine and cleared completely by `forget --all`.

**Exit gate:** benchmark tasks that need related items (for example "the report and its data") improve measurably over Phase 3.

---

### Phase 5: Ecosystem and growth (ongoing)

Pick based on user feedback; none of these are committed.
- **FR-5.1** Hand-off to code graphs: when a query lands inside a repo, point to CodeGraph or codebase-memory-mcp if installed.
- **FR-5.2** More agents: Codex, Gemini CLI, Copilot agent mode, and others.
- **FR-5.3** Optional local content hints (for example, document titles from Office metadata), still opt-in.
- **FR-5.4** Optional demo chat window (the old Phase 1 idea) on top of the same tools.
- **FR-5.5** macOS and Linux ports, if the core proves itself.
- **FR-5.6** Team or paid options only if there is clear demand (`/founder-cfo` first).

---

## 4. Cross-cutting non-functional requirements (all phases)

| Area | Requirement |
| --- | --- |
| Reliability | Database crash-safe (SQLite WAL); the service restarts itself on failure; a corrupt index rebuilds automatically; schema migrations with no forced full rescan where possible. |
| Testing | Unit tests for scanner, tracker, detector and ranking; integration tests on a synthetic 1-million-entry tree; Windows CI on every pull request; a nightly benchmark run. |
| Observability | Local rotating logs (capped size, no personal data beyond paths); `aidrive status` shows index size, freshness, last error. |
| Maintainability | Clear module boundaries (scanner, tracker, store, query, MCP); public tool schemas versioned; contributor guide. |
| Accessibility | CLI output readable by screen readers; tray UI keyboard-accessible. |
| Licensing | MIT; third-party licences listed; no GPL dependencies in the binary. |

---

## 5. Risks and mitigations

| Risk | Mitigation |
| --- | --- |
| Phase 0 shows a small saving | Stop or pivot before Phase 1; the gate exists for this. |
| Microsoft's File Explorer connector becomes good enough | Benchmark against it in every phase; compete on project awareness, relationships and low token cost. |
| CodeGraph or similar adds multi-repo support | Stay metadata-only and machine-wide; integrate rather than compete (FR-5.1). |
| Agents don't call the tools | Short tool descriptions, a suggested CLAUDE.md snippet in `setup`, and benchmark the call rate. |
| Admin rights for the journal put people off | Fallback mode works without admin; explain the trade-off at install. |
| Privacy concerns about a whole-disk map | Default scoped roots, deny and redact lists, read-only, no network, clear docs. |

---

## 6. Rough timeline

| Phase | Duration | Cumulative |
| --- | --- | --- |
| 0 Validate | 1–2 weeks | week 2 |
| 1 Core indexer and `find` | 3–4 weeks | week 6 |
| 2 Projects and the map | 3–4 weeks | week 10 |
| 3 Install, trust, launch v0.1 | 3 weeks | week 13 |
| 4 Learning graph | 4–6 weeks | week 19 |
| 5 Ecosystem | ongoing | — |
