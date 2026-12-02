# Phase 4 checklist: the learning graph

Status as of 2026-12-02. Legend: [x] done and checked, [~] built, not fully verified, [ ] not done.

- [x] FR-4.1 Opt-in access history, local only, expiring (default 90 days): `internal/learn`, `history.db`,
      `aidrive learn enable|ingest|status|disable`. Sources: Claude Code session files (paths and times only) and Windows' Recent list.
- [x] FR-4.2 Relationship evidence: `co_accessed` (same stretch of work, weighted by recency and session size),
      `name_link` (shared meaningful words in names), `sibling_cluster` (same folder, type, changed within a day).
- [x] FR-4.3 MCP tool `related(path, limit)` and `aidrive related`: ranked items with a one-line reason each; folders get related folders.
      Honours the deny, redact and scope rules (tested).
- [x] FR-4.4 `find` lets files in use rise within a page (an exact name stays first); `projects` lists projects in use first.
- [x] FR-4.5 `aidrive forget PATH` and `aidrive forget --all`.
- [x] NFR-4.3 History is stored only on the machine and `forget --all` deletes the file (tested).
- [~] NFR-4.1 Precision: measured with a held-out evaluation, not 50 hand-judged queries. See below; it is below the 70% target.
- [ ] NFR-4.2 Access logging cost (under 1% CPU, 20 MB): ingestion is a command you run, not a background logger, so nothing runs
      continuously; not measured.
- [ ] Exit gate: benchmark tasks that need related items improve over Phase 3: not run.

## What the held-out evaluation found (`aidrive learn eval`)

Data: 91 stretches of work, 1,568 file accesses, from one developer's Claude Code sessions and Recent list.
A query is a file; the right answers are the other files used in the same stretch of work.

| | forecast (earlier -> later) | leave-one-out |
| --- | --- | --- |
| most-used files | hit@5 15%, precision 3% | 54%, 39% |
| same-folder siblings | 47%, 34% | 46%, 37% |
| co-access history only | 2%, 3% (answers 11% of queries) | 43%, 52% (answers 55%) |
| **related (all signals)** | **51%, 24%** | **66%, 39%** |

- `related` beats the baselines on both tests. It is well short of the 70% precision target.
- Co-access cannot help with files never used before; in the forecast only 14 of 131 test files had been used earlier.
- The sibling signal reads today's modified times, which include edits made during the test sessions, so its forecast score is optimistic.
- The name signal hurt precision on this code-heavy history (5-8%), so its default weight is 0.15 (was 0.6). Both tests were used to
  choose it. Cross-folder document pairs, the reason for that signal, are barely present in this data and are untested.
- One person, six weeks, 91 sessions. Treat these numbers as a first measurement, not a result.
