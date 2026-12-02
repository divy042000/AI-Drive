# AI-Drive (working name), Phase 2: the location graph

- What it is: a local, open-source service for Windows that keeps a continuously updated graph of where things live on a computer (folders, files, projects, and the relationships between them) so AI agents and chat assistants can find things in one lookup instead of spending many tool calls and tokens listing and searching folders.
- Who it is for: developers and power users on Windows who use AI agents (Claude Code, Cursor, Copilot, Claude Desktop, ChatGPT desktop) on their own machines and are paying, in money or time, for those agents to explore the file system. Secondary: non-developers who want to ask in plain language where a file or folder is.
- What it sells, at what price: free and open source. Phase 1 (already planned) is a Windows chat interface where users bring their own LLM API keys (BYOK) and ask in natural language to find a file or folder. Phase 2 is the location graph that Phase 1 and outside agents query. No paid tier has been decided.
- Where and how: online, distributed through GitHub (repo github.com/divy042000/AI-Drive, currently empty). Runs locally on the user's Windows PC. How users find it and how agents connect to it (for example as an MCP server) are not yet decided.
- Budget and constraints: solo founder building it as an open-source project; Windows-only at first. Budget, timeline and team size not stated. The stated goal is attention and adoption in the open-source community, not revenue yet.

## Founder's own stated problem
"Currently AI takes large tokens to find things from places and to do work." The graph is meant to cut that cost.

## Not yet known (open questions)
- How many tokens or tool calls agents actually spend finding files today (no measurement yet).
- Which existing tools already do this (no competitor scan yet).
- Whether any revenue model is intended later.
