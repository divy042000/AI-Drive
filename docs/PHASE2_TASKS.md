# Phase 2 checklist: projects and the map

Status as of 2026-12-02. Legend: [x] done and checked, [~] built, not fully verified, [ ] not done.

- [x] FR-2.1 Project detection from markers (.git, package.json, pyproject.toml, requirements.txt, setup.py,
      *.sln/*.csproj, pom.xml, build.gradle, Cargo.toml, go.mod) and document projects (folders of mostly
      Office/PDF files, outside any code project, not a well-known library folder). `internal/projects`.
- [x] FR-2.2 Per project: type, top 3 languages by file count, size, last activity, README excerpt
      (first heading and line; the only place file contents are read; opt out with `AIDRIVE_NO_README=1`).
- [x] FR-2.3 Nested projects are kept as parent and child; a parent's last activity includes its children.
- [x] FR-2.4 MCP tool `project_of(path)`.
- [x] FR-2.5 MCP tool `projects(type, language, name, since_days, include_nested, limit)`. Nested projects are
      hidden unless asked for or a type/language/name filter is set.
- [x] FR-2.6 MCP tool `recent(days, limit)`: projects first, then recently changed folders outside any project.
- [x] FR-2.7 MCP tool `overview(path, depth)`: folders with item counts, files, key files; capped near 1,000 tokens.
- [x] FR-2.8 Every answer ends with `indexed_at` and the existing freshness note; every path is checked to exist.
- [x] The same code runs from the command line: `aidrive projects | project-of | recent | overview`.
- [x] Unit tests for detection, filters, nesting, ignore rules, and each tool (including the 1,000-token cap).
- [~] NFR-2.1 Precision of at least 95% on 100 hand-labelled folders: **not measured**. It needs a human to
      label a sample; run `aidrive projects --limit 50` and mark each line right or wrong.
- [~] Speed: detection reads the whole index; about 2.6 s on 275k entries while the machine was busy
      (cached for 20 s in the MCP server). Worth optimising if it feels slow.
- [ ] NFR-2.4 Benchmark re-run with the new tools: the Phase 0 pilot found about 1x savings on name lookups,
      so this is the decision point for the whole project.
- [ ] Use it daily for two weeks.
