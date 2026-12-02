# Troubleshooting

Start with `aidrive doctor`: it checks the index, the indexer, the programs, the service and the agent
connections, and prints a fix next to anything wrong.

| Symptom | Likely cause | Fix |
| --- | --- | --- |
| "no index yet" | Nothing scanned | `aidrive quickstart` (or `aidrive scan`) |
| New files do not show up | The indexer is not running | `aidrive run`; to start it at sign-in, run `scripts\install.ps1`, or install the service as administrator |
| `doctor` says "not connected to any agent" | Agent not set up | `aidrive setup claude-code` (or `cursor`, `claude-desktop`) |
| The agent never calls AI-Drive | Agents prefer their own search tools | Add the one-line hint printed by `aidrive setup` to your agent instructions (for example `CLAUDE.md`) |
| A folder or file is missing from results | Excluded by a rule, a deny rule, or the scope | Check `exclude_*`, `deny_paths`, `scope` in `aidrive config path`; `scope = "project"` hides everything outside the agent's folder |
| Results show a path that no longer exists | Index is behind | Results are checked to exist before they are returned; run `aidrive scan` to refresh |
| A search with a very short word is slow | Words under 3 letters cannot use the name index | Add a longer word or a filter such as `--ext` |
| `aidrive service install` says access denied | Needs administrator | Open an administrator terminal |
| Windows SmartScreen warns about the programs | They are not code-signed yet | Verify the SHA-256 listed on the release page, then choose "Run anyway" |
| Index "written by a newer AI-Drive" | An older program opened a newer index | Update `aidrive.exe` and `aidrive-mcp.exe` together |

Logs are in `%LOCALAPPDATA%\AIDrive\logs`. To start over: `aidrive uninstall --yes`, then `aidrive quickstart`.
