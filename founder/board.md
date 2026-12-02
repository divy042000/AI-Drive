# Board summary: AI-Drive Phase 2 (the location graph)

## The vote
**2 FUND IF, 1 PASS. Average score 3.7 / 10.**

| Lens | Score | Vote |
| --- | --- | --- |
| Offers | 4 | FUND IF |
| Monopoly | 3 | PASS |
| Product | 4 | FUND IF |

Memos: `board/offers.md`, `board/monopoly.md`, `board/product.md`.

## Risks raised by more than one member
1. **The pain is unmeasured and may be small (all three).** Nobody knows how many tokens or tool calls agents spend finding files today. Inside one project, glob/grep already finds files in a few calls. If the saving is small, there is no product.
2. **It may be a commodity, or a feature others ship (all three).** Fast Windows file indexes already exist, and agent and OS vendors can build lookup in. The "graph of relationships" is the only possible edge, and it is not defined yet.
3. **Phase 1 dilutes Phase 2 (Offers, Product).** A BYOK chat app to find files competes with Start-menu search for free and serves different users. All members who gave conditions say to cut or postpone it.
4. **Trust, privacy and setup effort (Offers, Product).** An always-on indexer with whole-disk reach, file paths sent to cloud LLMs, and an undefined install and agent-connection flow. Each one is a drop-off point.

Raised by one member only, kept because they are serious:
- **Staleness (Product):** a graph that returns moved or deleted paths is worse than no graph.
- **No moat (Monopoly):** open source, no network effects, and a weekend MCP wrapper around an existing indexer gets most of the value.

## Where the board disagrees
Offers and Product see a reachable, growing audience and would fund a narrow, proven version. Monopoly passes because even a working version is easy to copy or absorb, and it asks for **10x** fewer tokens or calls, not just "large". The bar for its vote is higher than the others'.

## Conditions checklist
- [ ] **Benchmark first.** Measure tokens and tool calls on about 10 real multi-folder agent tasks, with and without the graph, against the agent's own tools plus an existing indexer. Publish it reproducibly. If the saving is small, stop. (Monopoly's bar: 10x.)
- [ ] **Define the graph's edge.** Write three concrete queries the graph answers that a filename index plus grep cannot. Confirm against existing tools with `/founder-competitors`.
- [ ] **Cut or postpone Phase 1.** Ship the graph as an agent tool first. MCP is the obvious interface to test.
- [ ] **First five minutes.** One installer, visible indexing progress, one copy-paste line to connect Claude Code (and ideally Cursor). First saving visible in under five minutes, for example "this lookup saved N tokens".
- [ ] **Freshness.** Live file watching, staleness detection, and a check that each returned path still exists.
- [ ] **Trust and privacy in v1.** Local-only, no telemetry, folder include and exclude lists, redaction of sensitive paths, a readable index, clean uninstall.
- [ ] **A defensible piece (Monopoly).** Relationship data that builds up over time on the machine (what the user and their agents actually open together) and cannot be rebuilt in one scan.
- [ ] **A named first niche and route to 100 users,** for example Windows developers juggling many repos, reached through MCP server listings and a benchmark post.
- [ ] **Name it after the outcome** (fewer tokens, one-call lookup), not the mechanism.
- [ ] **Sustainability (open question).** Is there ever a paid layer (teams, sync, hosted)? Run `/founder-cfo` only if a revenue path is wanted.

Open questions for the rest of the pack: who already does this (`/founder-competitors`) and whether developers would install a background indexer at all (`/founder-consumer`). The benchmark is the founder's own job; no skill can answer it.

## The strongest version the board can see
This differs from the pitch. Drop the BYOK chat app. Build a small, local MCP server for Windows developers who work across many repos and folders. It keeps a fresh index of their machine and learns which projects, files and folders belong together from what they and their agents actually use. Lead with one number: "your agent finds things in 1 call instead of N, saving X tokens per task", backed by a benchmark anyone can rerun. The moat is not the index, which anyone can build. It is the usage-built relationship graph, plus being the trusted, privacy-first tool for this job on Windows before agent and OS vendors make it a default feature.
