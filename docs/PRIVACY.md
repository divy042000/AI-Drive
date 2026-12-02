# Privacy: exactly what AI-Drive stores and shows

AI-Drive runs only on your computer. It has no network listener, makes no network requests and sends
no telemetry.

## What is stored

In `%LOCALAPPDATA%\AIDrive` (or `%ProgramData%\AIDrive` when the Windows service is used):

| File | Holds |
| --- | --- |
| `index.db` | For each file and folder inside the folders you chose: its full path, name, extension, size, created and modified dates. **Never file contents.** |
| `config.toml` | Your settings: folders to index, exclusions, deny and redact lists, scope. |
| `logs\` | A small, rotating log of what the indexer did (counts and errors). |
| `usage.jsonl` | One line per agent tool call: the time, the tool name, the answer size and how long it took. **No search text and no paths.** Turn it off with `AIDRIVE_NO_USAGE_LOG=1`. |

The only time AI-Drive reads inside a file is the optional README excerpt: when an agent asks
`project_of`, the first heading and first line of that project's README (at most 200 characters)
are included in the answer. Turn it off with `AIDRIVE_NO_README=1`. Redacted and denied projects never
show an excerpt.

## What an agent can see

The MCP server (`aidrive-mcp.exe`) only reads the index; it cannot change your files or the index.
You control what it shows, in `config.toml`:

```toml
scope = "roots"                      # "roots" (default), "project" or "machine"
deny_paths   = ['C:\Users\you\Taxes', 'D:\Private']      # the agent never sees these
redact_paths = ['C:\Users\you\Clients']                  # the agent sees "<redacted>" instead of the path
```

- **deny_paths:** removed from every answer of every tool (`find`, `projects`, `project_of`, `recent`,
  `overview`). Asking about a denied path returns "outside what this agent may see".
- **redact_paths:** the item may appear in a list, but its path and name are replaced by `<redacted>`.
- **scope:**
  - `roots`: anything inside the folders you chose to index (the default).
  - `project`: only the folder the agent was started in and below it.
  - `machine`: everything in the index.
  - Override for one run with the environment variable `AIDRIVE_SCOPE`.

These rules are enforced in the server for every tool, not just when text is printed.

**Limits to know about.** The index records names. If a folder name is itself sensitive, put the
folder in `deny_paths` or leave it out of `roots`; do not rely on the agent to ignore it. Agents that have
their own file tools can still read your disk with those tools: AI-Drive limits only what *it* returns.

## Removing everything

`aidrive uninstall --yes` removes the service and the data folder. `scripts\uninstall.ps1` also removes the
programs and the start-at-sign-in shortcut. Your own files are never touched.

## The "used together" history (off by default)

`aidrive learn enable` turns on an optional history of which files you and your agents open in the same stretch
of work. It powers the `related` tool and lets files you use often rise in `find` and `projects`.

**What it reads, only when you run `aidrive learn ingest`:**

- Claude Code session files in `%USERPROFILE%\.claude\projects`. For each tool call that names a file (Read, Edit,
  Write), it keeps the file's **path and the time**. Message text and tool output are never kept.
- Windows' Recent list in `%APPDATA%\Microsoft\Windows\Recent`. For each shortcut, it keeps the document it points
  to and when.

**What it stores:** one row per access (path, time, an anonymous session label, the source) in `history.db`,
in the same data folder as the index. Nothing leaves the computer. Entries older than `learn_days` (default 90)
are deleted at each ingest.

**How to undo it:** `aidrive forget PATH` removes the history of a path and everything under it;
`aidrive forget --all` deletes the history file; `aidrive learn disable` stops using it.

**Agents:** `related`, and the ranking boost, read the history only while `learn = true` is set in `config.toml`.
The deny, redact and scope rules apply to `related` exactly as to every other tool.
