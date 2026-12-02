# Product lens
Score: 4/10 | Vote: FUND IF

## What is strong
- The core moment is easy to picture. An agent asks "where is the invoices project?" and gets a path back in one call instead of ten `ls`/`grep` rounds. Its value is speed and fewer tokens, and an agent user feels both every day.
- Local and open source is the right shape for something that reads your whole disk. Trust is the product here, and it starts from the right side.
- Windows-first is a real focus. Agent tooling mostly assumes macOS/Linux, so one platform done well can work as a wedge.

## What would kill it (the top 3, most dangerous first)
1. **Two products, no one thing.** Phase 1 (a BYOK chat app for finding files) and Phase 2 (a graph that agents query) have different users, different first five minutes and different competitors. The chat app competes with Windows Search and Everything-style tools that need no API key. The graph competes with whatever agents already do. Building the chat first spends the founder's scarce time on the weaker product, and the review subject (the graph) has no interface decided. Pick one. Under the Product lens, it is the graph as an agent tool. The chat is a demo, not a product.
2. **A stale graph is worse than no graph.** Files move, get renamed and get deleted all day. If the graph returns a path that no longer exists, the agent fails, falls back to searching anyway, and the user loses trust after one miss. This seam (file-system watching, the first full index on a large disk, drift, excluded folders like `node_modules`) is the whole product, not plumbing. Nothing in the brief says how it is handled.
3. **The first five minutes are undefined.** Install from GitHub on Windows, wait for indexing (how long on a 1 TB drive?), then wire it into Claude Code, Cursor or Desktop by a method not yet chosen. Each step is a drop-off point. If connecting takes more than one copy-paste config line, most developers will not finish setup. The value is also invisible unless someone shows "this saved you N tokens."

Also unresolved: the privacy of file names. Paths leak client names, health data and project codenames. Every lookup result goes to a cloud LLM. Users need to control what gets indexed and what is returned.

## The questions I would ask the founder
- Say it in one sentence. Is it "a chat app that finds files" or "a map of your disk for AI agents"? It cannot be both on day one.
- How many tokens and tool calls does an agent spend finding files today, measured? Without that baseline, the pitch cannot be proven (/founder-consumer can test whether users feel this pain; a measured benchmark is the founder's own job).
- What already gives agents a file index, and why is a graph better than a fast filename search (/founder-competitors)?
- What does a query return, and in what format? How does the agent know a result is fresh?
- How long does a first index take on a typical developer machine, and what does it cost in CPU and disk while it runs?
- Is there ever a paid tier, and does it change what gets built now (/founder-cfo)?

## If FUND IF: the conditions
1. Cut Phase 1. Ship the graph as an agent tool first (MCP is the obvious choice to test), and treat any chat UI as a later demo.
2. Define and publish the first five minutes: one installer, a visible indexing progress bar, and one-line agent setup for at least Claude Code.
3. Solve freshness before launch: live file watching, staleness detection on every result, and a fallback that verifies a path exists before returning it.
4. Ship privacy controls in v1: include and exclude rules and a redaction option for sensitive paths.
5. Publish a reproducible benchmark showing tokens and tool calls saved on real tasks. If the saving is small, PASS.
