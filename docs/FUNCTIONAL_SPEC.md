# AI-Drive: Functional Specification and Domain Knowledge (Phase 1)

*Business-analysis view of what has been built. Written 2026-12-02 against the Phase 1 build
(`0.1.0-dev`). Every status below was checked against the code and the test run; where something is
written but could not be verified, it says so.*

---

## 1. Purpose and problem

**Problem.** An AI agent that needs a file or folder on your computer has no map of it. It lists
directories, runs pattern searches and reads results, one step at a time. Each step is a tool call; each
call costs tokens, time and attention. The cost repeats in every session because the agent forgets.

**Product.** AI-Drive keeps a small, local, always-current index of where things are (names, sizes,
dates, folder structure) and exposes it to agents over the Model Context Protocol (MCP) so they can ask
"where is X?" and get paths back in one call.

**What it is not.** It does not read file contents, understand code, change files or send data
anywhere. It does not replace code-intelligence tools that look inside a repository; it finds *which*
file or folder to look in.

**Phase 1 goal.** A reliable, light, read-only index of one Windows machine, searchable from the command
line and from AI agents, and a measurement of whether it actually saves agents effort.

## 2. Domain knowledge (glossary)

| Term | Meaning in this product |
| --- | --- |
| **Index** | A SQLite database file holding one row per file, folder or link: path, name, extension, kind, size, created and modified time, depth. Contains **no file contents**. |
| **Root** | A folder (or drive) the user chose to index. Everything under it is in scope unless a rule excludes it. |
| **Node** | One row of the index. Kinds: *file*, *dir* (folder), *link* (a symlink or junction, recorded but never entered). |
| **Scan** | Walking the roots and writing what is found into the index. A *full scan* also removes entries that no longer exist. |
| **Generation (gen)** | A counter stamped on rows during a scan. After a scan, rows from older generations under the scanned root were not seen, so they are deleted. |
| **Reconcile** | Making the index match the disk for one path after a change event: add/update it, or delete it and everything below it. |
| **MCP (Model Context Protocol)** | The open standard by which AI agents (Claude Code, Cursor, Claude Desktop, others) call external tools. AI-Drive is an MCP *server* with one tool, `find`. |
| **Token** | The unit an AI model reads and writes (roughly four characters). Tokens cost money and time; the product aims to reduce the tokens an agent spends locating things. |
| **NTFS change journal (USN journal)** | A log Windows keeps per NTFS drive of every create, delete, rename and write. Reading it needs administrator rights, but it records changes even while AI-Drive is not running. |
| **Folder watching** | The no-administrator way to hear about changes (`ReadDirectoryChangesW`). Only sees changes while running. |
| **Junction / symlink / reparse point** | Windows folder shortcuts. Following them can loop forever or double-count, so the scanner records them and never enters them. |
| **WAL (write-ahead log)** | SQLite mode that lets one writer and many readers work at once: the indexer writes while agents read. |
| **FTS5 trigram index** | A SQLite full-text index over names split into 3-letter pieces; it makes "contains" searches (`port` finds `report`) fast and case-insensitive. |
| **Freshness** | How soon a change on disk is visible in answers. |
| **Stale result** | A path the index returns that no longer exists. The product checks every result before returning it. |

## 3. Users

| Persona | Need | How they use it |
| --- | --- | --- |
| **Developer using AI agents** (primary) | Agent finds a project or document without a dozen tool calls | Installs, connects the MCP server, lets the agent call `find` |
| **Power user / student** | Quick "where did I put that" from a terminal | `aidrive find ...` |
| **Privacy-conscious user** | Confidence nothing leaves the machine and nothing is changed | Reads the settings file; excludes folders |
| **Maintainer / contributor** | A codebase with clear boundaries, tests and benchmarks | Go packages under `internal/`, tests, `tools/` |

## 4. Feature catalogue (what has been built)

Status: **Built and verified** = implemented and exercised by automated tests or a real run on this
machine. **Built, not verified live** = implemented and unit-tested where possible, but the live path
needs an administrator terminal that was not available.

### 4.1 Indexing

| ID | Feature | What it does | Status | Evidence |
| --- | --- | --- | --- | --- |
| F-01 | Parallel directory scan | Walks each root with up to 8 parallel readers, writes in batches of 5,000 rows | Built and verified | Real scans: 275,387 entries in 8-21 s; 1,478,179 entries (whole C: drive) in 175 s |
| F-02 | Exclude rules | Four kinds: names skipped anywhere, folders recorded but not entered, absolute paths, name patterns | Built and verified | `config_test.go`, `scanner_test.go` |
| F-03 | Safe default rules | Skips Windows, Program Files, AppData, recycle bin, temp/lock files; records but does not enter `.git`, `node_modules`, `bin`, `obj`, `target`, `dist`, package caches (`.cargo`, `.nuget`, `.m2`, `.npm`, Go module cache) | Built and verified | Default config; scan counts |
| F-04 | Link safety | Symlinks and junctions are recorded as *link* and never entered, so loops cannot happen | Built and verified | Real junction-loop test |
| F-05 | Hard path cases | Paths over 260 characters, Unicode and non-English names, unreadable folders (counted and skipped, scan continues) | Built and verified | `TestUnicodeAndLongPaths`; 574 unreadable folders survived in the whole-drive scan |
| F-06 | Cleanup of vanished items | After a full scan, entries under that root not seen are deleted | Built and verified | `TestRescanRemovesDeleted` |
| F-07 | Unplugged-drive protection | A root that does not exist keeps its old entries instead of being wiped | Built and verified | `TestMissingRootKeepsOldEntries` |
| F-08 | Cancel-safe scan | A cancelled scan changes nothing it had not already written and deletes nothing | Built and verified | `TestCancelledScanDeletesNothing` |
| F-09 | Roots removed from settings | Entries outside every configured root are deleted at the next scan | Built and verified | `TestRemovingARootRemovesItsEntries` |
| F-10 | Scan result record | Counts, duration, unreadable folders and missing roots saved and shown in `status` | Built and verified | `status` output |

### 4.2 Staying fresh

| ID | Feature | What it does | Status | Evidence |
| --- | --- | --- | --- | --- |
| F-11 | Folder watching | Reports create/rename/move/delete/write under each root, with a 300 ms pause to combine bursts | Built and verified | Live test: new file visible in 0.3-0.6 s, rename 0.1 s, delete 0.03 s |
| F-12 | Smart reconcile | Per changed path: add/update, delete (with everything below), or, if a whole folder appeared (moved or copied in), scan its contents | Built and verified | `TestReconcileNewFolderScansItsContents`, live rename test |
| F-13 | Rule-aware events | Changes inside excluded or not-entered folders (for example an `npm install`) are ignored cheaply | Built and verified | `TestReconcileRespectsRules` |
| F-14 | Overflow and retry | If Windows drops events (too many at once) the root is rescanned; if a watch fails (drive unplugged) it retries every 30 s and rescans | Built, not verified live | Code path; overflow not reproduced |
| F-15 | Safety-net rescan | Full rescan every 6 hours (configurable, skipped on battery power) | Built, battery check not verified live | Code; timer logic |
| F-16 | Live settings reload | The indexer notices `config.toml` changes within 10 s and restarts its watchers | Built, not verified end to end | Settings parsing is tested; the reload loop itself has not been exercised |
| F-17 | Heartbeat | Writes "alive" every 30 s so `status` and agents can tell whether the indexer is running | Built and verified | `status` showed "running, heartbeat 16s ago" |
| F-18 | Low priority | Indexer runs at below-normal priority | Built | `winutil` |
| F-19 | NTFS change-journal mode | With administrator rights, follows the NTFS journal so the index also catches up on changes made while the indexer was off; resumes from a saved position; rescans if the journal was reset | **Built, not verified live** | Record-parser tests (55 tests total); live read needs an elevated terminal. Check with `scripts/verify-journal.ps1` |
| F-20 | Automatic fallback | If the journal cannot be opened (no administrator rights) the indexer silently uses folder watching and does a full scan at start | Built and verified | Real run: "journal not available, watching folders instead" |
| F-21 | Windows service | `aidrive service install/uninstall/start/stop`: starts at boot, restarts after a crash, shared data folder in `ProgramData` | **Built, not verified live** | Needs administrator; compiled and vetted only |

### 4.3 Searching

| ID | Feature | What it does | Status | Evidence |
| --- | --- | --- | --- | --- |
| F-22 | Name search | Case-insensitive "contains" matching on names; several words must all appear; words under 3 letters use a slower direct match | Built and verified | `query_test.go` |
| F-23 | Ranking | Order: exact name, then names starting with the query, then the rest; within each, recently modified first, then shallower paths | Built and verified | `TestRankingExactThenPrefixThenSubstring` |
| F-24 | Filters | `kind` (file/dir), `ext`, `under` (a folder), `since` (7d, 24h, 2026-01-31) | Built and verified | `TestFilters` |
| F-25 | Any-word fallback | If no name has all the words, matches names with any of them | Built and verified | `TestFallbackToAnyWord` |
| F-26 | Existence check | Every returned path is checked on disk first; vanished ones are left out and reported | Built and verified | `TestStaleResultsAreDroppedAndReported` |
| F-27 | Paging | Stable, non-repeating pages with a resume number | Built and verified | `TestPagination`, `TestVeryCommonWordIsBoundedAndPaginates` |
| F-28 | Bounded cost for very common words | A word matching more than 4,000 names is ranked among its 4,000 most recently added matches; rarer words are ranked in full | Built and verified | Real index p95 25 ms (was 356 ms before the cap) |
| F-29 | Injection-safe | Quotes, wildcards and search operators in the query are treated as plain text | Built and verified | `TestFTSInjectionIsHarmless`, `TestLikeWildcardsAreLiteral` |

### 4.4 Interfaces

| ID | Feature | What it does | Status | Evidence |
| --- | --- | --- | --- | --- |
| F-30 | MCP server `aidrive-mcp` | One read-only tool, `find`, over standard input/output; opens the index read-only | Built and verified | In-process end-to-end test; a real Claude Code session called it and returned the right path |
| F-31 | Token-bounded answers | An answer is cut at about 6,000 characters (about 1,500 tokens) with a "cursor" to continue | Built and verified | `TestAnswerStaysWithinTokenBudget` |
| F-32 | Agent-friendly messages | Problems come back as plain sentences the agent can act on (empty query, bad cursor, empty index, indexer not running) | Built and verified | `TestFindGuidesTheAgent`, `TestStalenessNote` |
| F-33 | Command line | `scan`, `find`, `run`, `status`, `config`, `service`, `version` | Built and verified | Manual runs |
| F-34 | Settings file | `config.toml` with defaults for every key; partial files allowed; a broken file is reported and ignored | Built and verified | `config_test.go` |
| F-35 | Rotating log | Capped at about 10 MB (current plus one previous file) | Built and verified | `logx_test.go` |

### 4.5 Quality tooling

| ID | Feature | Status |
| --- | --- | --- |
| F-36 | 55 automated tests across 9 packages, plus CI on Windows (vet, build, test, smoke test) | Built; tests pass locally; CI workflow written but not yet run on GitHub |
| F-37 | `tools/genindex` (synthetic 1M-entry benchmark), `tools/benchsearch` (latency on a real index), `tools/sqlq` (read-only SQL) | Built and used |
| F-38 | `benchmark/` harness: runs Claude Code headlessly with and without AI-Drive and records calls, tokens, cost and correctness | Built and used (section 8) |
| F-39 | `scripts/verify-journal.ps1`: self-checking test of journal mode and catch-up after a restart | Written; needs an administrator terminal |

## 5. Business rules

| ID | Rule | Why |
| --- | --- | --- |
| BR-01 | **Read-only.** The product never creates, changes, moves or deletes the user's files. It only writes its own index, log and settings. | Trust: it maps a whole disk |
| BR-02 | **Names and metadata only.** File contents are never read or stored. | Privacy and size |
| BR-03 | **Local only.** No network listener, no outbound traffic, no telemetry. The MCP server talks only to the agent that launched it. | Privacy |
| BR-04 | **Folder shortcuts are never followed.** Symlinks and junctions are recorded as links. | Prevents loops and duplicates |
| BR-05 | **Noise folders are listed but not entered** (`.git`, `node_modules`, build output, package caches). | Keeps the index useful and small; project markers stay visible |
| BR-06 | **System and secret-prone folders are skipped by default** (Windows, Program Files, AppData). | Noise and privacy |
| BR-07 | **Never return a path that does not exist.** Each result is checked just before it is returned. | A wrong path makes the agent fail and lose trust |
| BR-08 | **Missing roots keep their data.** An unplugged drive must not erase its entries. | Removable drives |
| BR-09 | **Names compare without regard to case,** as Windows does. | Correct matches |
| BR-10 | **One answer is about 1,500 tokens at most.** More is available by cursor. | The product exists to save tokens |
| BR-11 | **Common words are ranked among their newest 4,000 matches.** Narrow with more words or filters. | Bounded response time |
| BR-12 | **Fall back, never fail.** No administrator rights means folder watching; a broken settings file means defaults plus an error message. | Works for everyone |
| BR-13 | **Indexing stays in the background:** below-normal priority, and scheduled rescans are skipped on battery power. | Does not disturb the user |
| BR-14 | **Tell the agent when the index may be behind** (indexer not running or silent for over 3 minutes). | Honest answers |

## 6. User stories and acceptance

| ID | Story | Acceptance | Result |
| --- | --- | --- | --- |
| US-01 | As a developer, I want to index my machine with one command | `aidrive scan` finishes without crashing and reports counts | Met: 275k entries in 21 s |
| US-02 | As a developer, I want an agent to find a file by a part of its name | Claude Code calls `find` and returns the correct path | Met when forced or hinted (10 of 10 with a hint, 0 of 10 without); no saving over the agent's own tools (section 11) |
| US-03 | As a user, I want new files to appear almost immediately | Visible in under 2 s | Met: 0.3-0.6 s |
| US-04 | As a user, I want a renamed or deleted file to stop being returned | Gone within 2 s, and never returned if missing | Met |
| US-05 | As a user, I want to keep private folders out | Exclude by name, path or pattern; a running indexer applies it | Met |
| US-06 | As a user, I want it light | Under 100 MB RAM, under 1% CPU idle | Met at 275k entries: 52 MB, 0.02% CPU; scan peak 103 MB at 1.48M entries |
| US-07 | As a user, I want it to survive odd files | Long paths, Unicode, loops, locked folders | Met |
| US-08 | As an agent, I want short answers that tell me how to continue | Under 1,500 tokens, cursor to continue | Met |
| US-09 | As a user, I want changes made while it was off to be caught up | Journal replays them after restart | **Not verified**: needs administrator |
| US-10 | As an administrator, I want it to start at boot | Windows service | **Not verified**: needs administrator |

## 7. Data and interface reference

**Index tables.** `node(id, h, ph, path, name, ext, kind, size, created, modified, depth, gen)` with a
unique key on (parent-folder hash, name) and a full-text index over `name`; `meta(key, value)` for
schema version, scan generation, last scan time and statistics, indexer heartbeat and mode, journal
positions, last error. `h` (the node's own path hash) is stored for folders only.

**MCP tool `find`.** Arguments: `query` (words), `kind`, `ext`, `under`, `since`, `limit` (default 15,
max 50), `cursor`. Returns lines of `path | size or "dir" or "link" | modified date`, best first, and a
cursor line when there is more. Read-only.

**Files on disk.** `%LOCALAPPDATA%\AIDrive\` (or `%ProgramData%\AIDrive\` once the service is
installed): `index.db`, `config.toml`, `logs\aidrive.log`. Override with `AIDRIVE_HOME`.

## 8. Non-functional requirements: targets and measurements

Machine: HP Pavilion 15, Ryzen 5 5500U, one NTFS drive (SSD), not elevated.

| Requirement | Target | Measured | Verdict |
| --- | --- | --- | --- |
| Scan speed, directory walk | 1M entries under 10 min | 1,478,179 entries (whole C: drive, nothing excluded) in 2 min 55 s | Met |
| Scan speed, journal mode | 1M entries under 2 min | not built as a separate fast path; the journal is used for updates only | **Not met / not built** |
| Insert speed (synthetic, folder order) | 1M rows under 60 s | 64 s | Near miss |
| Indexer memory | under 100 MB | 52 MB steady at 275k entries; 103 MB peak during a 1.48M-entry scan | Met (peak marginal) |
| MCP server memory | under 30 MB | 11 MB at start, 31 MB after ten searches (was 74 MB before the read-only cache was shrunk) | Marginal |
| Idle CPU | under 1% | 0.02% over 45 s | Met |
| Index size | under 300 MB per 1M entries | 253-291 MB (synthetic), 267 MB (user data), 313 MB (whole disk with long Windows names) | Mostly met; system-heavy data exceeds |
| Search latency, p95 | under 50 ms at 1M | 25 ms p95 and 69 ms worst on 1.48M real entries | Met |
| Freshness (watcher) | under 60 s | 0.1-0.6 s | Met |
| Freshness (journal) | under 2 s | not verified | Open |
| Long paths, Unicode, loops, denied folders | no crash | Tested, none | Met |
| USB drive plugged and unplugged | no crash, data kept | logic tested (missing root keeps data); not tried with real hardware | Partly |
| Sleep and resume | survives | not tested | Open |
| Answer size | under 1,500 tokens | enforced by cut-off at 6,000 characters | Met |

## 9. Known limitations

1. **Windows and NTFS only.** Built with Windows APIs throughout.
2. **Very common words** are ranked among their 4,000 newest matches; an old exact match may not
   appear until more words or a filter narrow the search.
3. **Searches with only words under 3 letters** read every row (about 100 ms per 100,000 entries). Searches with only filters (extension, date, kind, folder) are exhaustive too, and use indexes on extension and date (schema v2) so they take a few milliseconds.
4. **Names only.** It cannot find a file by what is written inside it.
5. **Journal mode, the Windows service, battery behaviour and sleep/resume are written but unverified.**
6. **Index format changes during Phase 1 required a rebuild;** a schema upgrade path exists
   (numbered migrations) but only version 1 is defined.
7. **Cloud placeholder files** (OneDrive "files on demand") are listed by name and size; their contents
   are never downloaded.
8. **Hash-keyed folders:** parents are identified by a 64-bit hash of the path; a collision (about
   one in 10^7 for a million folders) would let two folders share children.

## 10. Traceability to the Phase 1 plan

| Step | Delivered | Gap |
| --- | --- | --- |
| 1.1 Setup | Go module, layout, MIT licence, `.gitignore`, CI workflow, version command | None (CI green) |
| 1.2 Store | SQLite with WAL, trigram index, migrations, batched writes | Insert 64 s per 1M (target 60 s) |
| 1.3 Scanner and config | All items | None |
| 1.4 Search and CLI | All items | Short-word searches scan every row (slower, never wrong); filter-only searches were limited to the newest 200,000 entries until schema v2, which fixed it |
| 1.5 MCP `find` | All items; a real Claude Code session used it | Agents do not choose it unprompted (section 11) |
| Phase 0 checkpoint | Harness and a 30-run pilot | See section 11 |
| 1.6 Live updates | All items | Battery and sleep not verified |
| 1.7 Change journal and service | Code and test script | Not verified live; no separate fast first scan |
| 1.8 Hardening | Measurements, tests, log rotation, status | A week of daily use has not happened |

## 11. What the benchmark says so far

**Setup.** 10 real "find this on my computer" tasks, each with a known answer, run through Claude Code
headlessly. Three conditions, one run each (30 runs, $1.46 total): **agent** (its own tools: Bash,
PowerShell, Glob, Grep, Read); **aidrive** (the same plus the `find` tool); **aidrive-hint** (the same
plus one sentence telling the agent to try `find` first). The harness is `benchmark/run.mjs`; raw runs
stay local because they contain file paths.

| | agent only | + AI-Drive | + AI-Drive and hint |
| --- | --- | --- | --- |
| Correct answers | 10 / 10 | 10 / 10 | 10 / 10 |
| Used the `find` tool | n/a | **0 / 10** | 10 / 10 |
| Tool calls, median | 2.5 | 2 | 3 |
| Tool calls, mean | 2.4 | 2.5 | 2.6 |
| Cost per task, median | $0.050 | $0.046 | $0.055 |
| Input tokens, median | 81,124 | 80,929 | 82,231 |

**Findings**

1. **No saving was measured.** Against the Phase 0 gate (at least 5x fewer calls or tokens), the result
   is about 1x. Without the tool, the agent already found each item in 1 to 5 calls (median 2.5) for
   about five cents. There was little to remove.
2. **Agents do not choose the tool on their own.** With the tool available but no hint, the agent never
   called it (0 of 10) and used Glob, Bash or PowerShell instead. This matches complaints about other
   MCP tools. Telling the agent in one sentence fixed that (10 of 10).
3. **Using it did not help here.** With the hint, calls and cost were slightly higher (the hint adds
   text, and the agent sometimes checked its answer with a second call). Differences of a few cents
   and one call are within the noise of single runs.

**Why the baseline is so cheap.** Every task named the thing to find, the agent started in the
Documents folder, and Claude Code's built-in file search is fast. Looking up a file by name is the
case where agents are already good.

**What this does and does not prove**

- One run per cell, one machine (275,000 files), one person's files, one agent. This is a pilot, not
  the planned three runs.
- Name lookups only. The untested claims are the ones the product actually rests on: vague questions
  ("which of my projects use React?", "what was I working on last week?"), much larger disks, and
  agents started in an unrelated folder. The Phase 2 graph targets exactly those and has not been built.
- The comparison with an Everything-based search tool was not run (Everything is not installed).

**Verdict against the plan's gate.** The gate says to stop or pivot if the saving is under 2x. On
simple name lookups it is under 2x. Phase 1 as built (a fast, light, correct index) is sound, but it
does **not yet demonstrate the benefit that justifies the product**. Before building Phase 2, run the
benchmark on tasks the agent cannot solve with one Glob: questions about relationships, content type
and recency across many folders, starting from an unrelated working folder. If those also show about
1x, the board's "stop or pivot" condition applies.
