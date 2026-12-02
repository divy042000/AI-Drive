# Offers lens
Score: 4/10 | Vote: FUND IF

## What is strong
- **The market is right.** Developers who run AI agents locally feel token and tool-call costs directly. They are easy to reach (GitHub, MCP server lists, agent communities), and the group is growing fast. For a project that wants adoption, this is a good place to fish.
- **The "price" can be close to zero.** Free, open source and local means no money changes hands and no file data leaves the machine. Plugged in as an MCP server, the adopter's effort could be one install plus one config line.
- **The dream outcome is easy to say:** "your agent finds any file in one call instead of ten."

## What would kill it (the top 3, most dangerous first)
1. **Likelihood: no proof the pain is big.** Nobody has measured how many tokens or calls agents spend finding files today. Agents already run fast glob/grep tools, and most work stays inside one project folder where search is cheap. If the saving is a few hundred tokens per task, the value equation falls apart. Every other weakness is minor next to this. (Measure it yourself: benchmark the same tasks with and without the graph.)
2. **Effort and sacrifice are higher than "free" suggests.** Adopters are asked to run an always-on background service that indexes their whole disk. That costs trust and privacy (a map of every file, readable by agents), disk and CPU, and setup time. On top of that it is Windows-only, and there is no agent connection yet, because the MCP decision is still open. For a skeptical developer, a closed-source-feeling daemon with full disk reach is a big ask, even when it is free.
3. **It may be a commodity.** On Windows, fast file indexes already exist: the built-in Windows Search and well-known free tools like Everything. Some of them may already be exposed to agents. If the only pitch is "a file index for agents", the honest answer may be "wrap an existing one". The "graph of relationships" (projects, related files) has to be the reason people say yes, and that part is not defined yet. (/founder-competitors answers this.)

Also: Phase 1 (a BYOK chat to find a file) is a weak offer on its own. Non-developers will not set up API keys to do what the Start menu search already does. It dilutes Phase 2.

## The questions I would ask the founder
- On 10 real agent tasks, how many tokens and tool calls go to finding things today, and how many with the graph? That is your proof, and your headline.
- What can the graph answer that a filename index plus grep cannot? Give three concrete queries.
- What does a new adopter do in their first five minutes, and when do they see the first saving?
- What do you promise about privacy (local-only, no telemetry, which folders get indexed, opt-in scopes)?
- Why do Phase 1 first, when the agent users with the pain are served by Phase 2?
- Is there ever a paid layer (team or enterprise, cross-machine sync, hosted)? If not, what keeps you maintaining it? (/founder-cfo, if a revenue path is wanted.)
- Would developers install a background indexer at all, and what would stop them? (/founder-consumer answers this.)

## If FUND IF: the conditions
1. **Publish a reproducible benchmark before launch** that shows a large token and tool-call saving on realistic multi-folder tasks. If the saving is small, stop.
2. **Ship as an MCP server first.** Install should take one command, and the user should see a saving in under five minutes. Skip Phase 1 until there is proof.
3. **Make trust part of the offer:** local-only, folder allow-lists, no telemetry, a readable index, and a clean uninstall.
4. **Name the edge over existing indexes** (the relationship graph), confirmed by /founder-competitors.
5. **Name it after the outcome** (fewer tokens, one-call lookup), not the mechanism.
