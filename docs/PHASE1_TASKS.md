# Phase 1 checklist: what is done

Status as of 2026-12-02. The original plan is split into eight steps; this file records what was
actually delivered and what is still open. Details of each feature are in `FUNCTIONAL_SPEC.md`.

**Legend:** [x] done and checked  ·  [~] written but not verified live (needs an administrator
terminal or real hardware)  ·  [ ] not done

## 1.1 Project setup
- [x] Go module, folder layout (`cmd/`, `internal/`, `tools/`, `benchmark/`, `docs/`, `scripts/`)
- [x] MIT licence, `.gitignore`, README
- [x] GitHub Actions workflow (vet, build, test, smoke test on Windows) — runs green on GitHub (windows-latest)
- [x] `aidrive version`

## 1.2 Index store
- [x] SQLite in WAL mode at `%LOCALAPPDATA%\AIDrive\index.db`
- [x] Schema v1, numbered migrations, trigram name index kept in sync by triggers
- [x] Batched writes, upsert by path, delete a folder with everything under it
- [x] Unit tests
- [~] "1 million rows inserted in under 60 s": **64 s** on synthetic data written in folder order

## 1.3 Scanner and config
- [x] `config.toml` with defaults; exclude by name, path and pattern; "listed but not entered" folders
- [x] Parallel walk; links and junctions not followed; long paths; Unicode; unreadable folders skipped
- [x] `aidrive scan` with live progress and summary
- [x] Test-tree tools (`tools/genindex`, plus real-disk scans)
- [x] Done when: your user folder scans without crashing (275k entries in 8-21 s) and the whole C: drive
      scans without crashing (1,478,179 entries, 2 min 55 s)

## 1.4 Search and CLI `find`
- [x] `find` with kind, extension, folder and date filters; exact, prefix and substring ranking
- [x] Existence check on every result; compact output; `aidrive find`
- [x] Done when: p95 under 50 ms at 1M entries (**25 ms on 1.48M real entries**)

## 1.5 MCP server with `find`
- [x] `aidrive-mcp` over stdio, read-only database, short tool description
- [x] Answers capped at about 1,500 tokens with a cursor
- [x] Done when: Claude Code calls `find` and gets a correct answer (**yes when it is the only way;
      see the benchmark for what happens when other tools are available**)

## Checkpoint: Phase 0 benchmark
- [x] 10 tasks, a harness that counts calls, tokens and cost, three conditions
- [x] Pilot run (1 run per task and condition, not the planned 3): results in `FUNCTIONAL_SPEC.md` section 11
- [ ] The planned 3 runs per task, and the comparison with an Everything-based search tool (Everything
      is not installed here)

## 1.6 Live updates without administrator rights
- [x] Folder watching with a 300 ms pause to combine bursts; folders that appear with contents are scanned
- [x] Safety-net rescan every 6 hours; `aidrive run`; low priority
- [~] Skip the rescan on battery power (code only)
- [~] Start at sign-in: use the Windows service (1.7) or add `aidrive run` to the Startup folder
- [x] Done when: a rename shows up within 2 s (**0.1 s measured**)

## 1.7 NTFS change journal and service
- [x] Journal record parser with tests; position saved per drive; resume or rescan
- [x] Reading the live journal (create, rename, delete), checked by CI on an administrator runner
- [~] Replay after a restart and reset detection (needs administrator):
      run `scripts\verify-journal.ps1` in an administrator terminal
- [~] Windows service install, uninstall, start, stop, restart on failure (needs administrator)
- [ ] A separate fast first scan from the file table: **not built**. The directory walk already meets
      the 10-minute target; the 2-minute journal target is unproven.

## 1.8 Hardening
- [x] Measured: scan speed, memory (indexer 52 MB steady; MCP server 31 MB), idle CPU (0.02%), index size,
      search latency, freshness
- [x] Robustness tests: long paths, Unicode, junction loops, denied folders, missing root, cancelled scan
- [x] Capped, rotating log; `aidrive status`
- [~] USB drive unplugged and plugged back in (logic tested, no real drive); sleep and resume (not tested)
- [ ] One week of daily use
