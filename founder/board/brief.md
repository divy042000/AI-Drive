# Board brief: AI-Drive Phase 2 (the location graph)

You are reviewing a business idea. You cannot see the conversation it came from; this brief is everything you know. Do not invent facts (market sizes, competitor names with specifics you are unsure of, prices). If you need a number nobody has, name it as an open question.

## The idea (from founder/idea.md)

- What it is: a local, open-source service for Windows that keeps a continuously updated graph of where things live on a computer (folders, files, projects, and the relationships between them) so AI agents and chat assistants can find things in one lookup instead of spending many tool calls and tokens listing and searching folders.
- Who it is for: developers and power users on Windows who use AI agents (Claude Code, Cursor, Copilot, Claude Desktop, ChatGPT desktop) on their own machines and pay, in money or time, for those agents to explore the file system. Secondary: non-developers who want to ask in plain language where a file or folder is.
- What it sells, at what price: free and open source. Phase 1 (planned first) is a Windows chat interface where users bring their own LLM API keys (BYOK) and ask in natural language to find a file or folder. Phase 2, the subject of this review, is the location graph that Phase 1 and outside agents query. No paid tier has been decided.
- Where and how: distributed through GitHub; runs locally on the user's Windows PC. How agents connect (for example as an MCP server, the Model Context Protocol that Claude Code, Cursor and Claude Desktop support) is not yet decided.
- Budget and constraints: solo founder, open-source project, Windows-only at first. Budget, timeline and team size not stated. The goal is attention and adoption in open source, not revenue yet.

## The founder's stated problem
"Currently AI takes large tokens to find things from places and to do work." The graph is meant to cut that cost.

## Open questions nobody has answered yet
- How many tokens or tool calls agents actually spend finding files today.
- Which existing open-source projects already offer an index or graph of the file system to AI agents.
- Whether there is any plan to make money later.
