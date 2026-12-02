# Monopoly lens
Score: 3/10 | Vote: PASS

## What is strong
- **A real, measurable cost.** Agents do spend tool calls and tokens listing and searching folders, and the cost repeats every session. A lookup that replaces many calls with one is easy to show in a before-and-after benchmark.
- **Timing is real.** Agents running locally, and a shared way to plug in tools (MCP), are both new. That makes a "drop-in location service for agents" possible to distribute in a way it was not two years ago.
- **A small first market exists.** Windows developers who use Claude Code, Cursor or Claude Desktop are a small group that can be named and reached through GitHub and the MCP server listings. A product built for them alone could get noticed.
- **Free and open source lowers the cost of trying it.** For the stated goal (attention, not revenue), that suits the first 100 users.

## What would kill it (the top 3, most dangerous first)
1. **The platform owners build it in.** The value sits between the OS and the agent, and both sides can take it. Agent vendors can add their own workspace indexing or caching. The OS vendor already ships a file index and is pushing AI into the OS. Any of them shipping "fast file lookup" as a default feature wipes out the reason to install a separate service. Nothing in the brief protects against this.
2. **The improvement is small, not 10x.** Inside a project, agents already find files with glob and grep-style tools in a handful of calls. Whole-disk filename search already exists on Windows as fast indexers. The graph's real gain is "relationships between projects and folders", which is unproven. Unless the benchmark shows a 10x cut in tokens or calls on real tasks, this is a feature, not a product.
3. **Nothing stops a copycat in month six.** It is open source, there are no network effects (each graph is private to one machine), no economies of scale, and no brand yet. A weekend MCP server that wraps an existing indexer gets most of the value. There is no stated secret.

## The questions I would ask the founder
- How many tokens and tool calls does an agent spend finding files today, on 10 real tasks, and how many with the graph? (Your own benchmark; nobody else will answer this.)
- Which open-source projects already give agents a file-system index or MCP file search, and why do they lose? (/founder-competitors)
- What do you know about where things live on a machine that the OS and agent vendors do not? That is the secret, and right now there is none.
- What does "relationships" mean, concretely, and which task does it make 10x easier than search?
- How do the first 100 users arrive: an MCP listing, a launch post, a benchmark people share? What does each cost in your time? (/founder-consumer to test whether the pitch lands)
- If this works, what keeps it alive in ten years once it is a checkbox in the agent or the OS? Is there any plan to make money? (/founder-cfo if one appears)

## If FUND IF: the conditions
Not applicable at PASS. What would move the vote to FUND IF:
- A published benchmark showing at least 10x fewer tokens or calls on real agent tasks than the agent's own tools plus an existing indexer.
- A defensible piece no copycat gets for free, such as relationship data that builds up over time on the user's machine and cannot be rebuilt in one scan.
- A clear first niche (for example, Windows developers juggling many repos) with a named route to the first 100 users.
