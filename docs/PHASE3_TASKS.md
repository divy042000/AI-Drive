# Phase 3 checklist: install, trust and launch

Status as of 2026-12-02. Legend: [x] done and checked, [~] built, not fully verified, [ ] not done, [!] needs a person or an outside party.

- [x] FR-3.1 Install and uninstall without administrator rights: `scripts\install.ps1` (copies programs, PATH, start at sign-in,
      first run) and `scripts\uninstall.ps1`; `aidrive uninstall [--yes] [--keep-data]` with a guard that refuses to delete a
      folder that does not look like AI-Drive's own.
- [~] FR-3.1 `.msi` installer and `winget` package: not built (the PowerShell installer covers the same steps).
- [!] FR-3.1 Signed binaries: needs a code-signing certificate. The release workflow builds unsigned binaries with SHA-256 checksums.
- [x] FR-3.2 `aidrive setup claude-code|cursor|claude-desktop [--apply]`; merges into existing JSON, keeps a `.bak`, never overwrites invalid JSON.
- [x] FR-3.3 `aidrive quickstart`: shows the folders, asks, scans with progress, runs a test search, prints next steps.
- [x] FR-3.4 Privacy controls: include (`roots`), exclude (existing rules), **deny** and **redact** lists, enforced in every MCP tool. Tests cover each tool.
- [x] FR-3.5 Scope modes `roots` (default), `project`, `machine`; `AIDRIVE_SCOPE` override.
- [x] FR-3.6 `aidrive savings`: reports usage (calls and answer sizes) from a local log with no queries or paths. It deliberately
      does **not** claim savings: the pilot benchmark found none (FUNCTIONAL_SPEC section 11).
- [x] FR-3.7 `aidrive doctor`: index, indexer, journal availability, programs, service, agent connections, settings; prints fixes.
- [ ] FR-3.8 Windows On-Device Registry: not generally available to check; not done.
- [~] NFR-3.2 Security: no network listeners; MCP server is read-only (the index is opened read-only). Not applicable: named pipe (stdio is used).
      Dependency scanning (`govulncheck`) is in CI but has not run yet. Binaries unsigned.
- [x] NFR-3.3 Privacy: no telemetry; contents never stored; README excerpt opt-out; documented in `docs/PRIVACY.md`.
- [~] NFR-3.4 Compatibility: arm64 cross-compile check is in CI; only x64 Windows 11 has been run. Claude Code tested; Cursor and Claude Desktop config writers are unit-tested but not run in those apps.
- [ ] NFR-3.5 Windows polish: sleep, hibernate and reboot behaviour not tested.
- [x] NFR-3.6 Documentation: README, `docs/PRIVACY.md`, `docs/TROUBLESHOOTING.md`.
- [x] Release workflow: tag `v*` builds amd64 and arm64 zips with checksums (`.github/workflows/release.yml`); not yet run.
- [!] Public benchmark and README headline: the benchmark does not support a savings headline (see FUNCTIONAL_SPEC section 11).
- [!] MCP directory listings, launch post, GIF: need you; the launch plan should wait for the benchmark decision.
- [!] Exit gate: 5 outside testers install it unaided in under 5 minutes.
