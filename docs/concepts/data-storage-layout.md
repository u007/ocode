---
type: Concept
title: Data Storage Layout
description: Cross-platform global data directory, its sub-directories, and how the project slug keys sessions.
resource: "CLAUDE.md"
tags:
  - storage
  - paths
  - sessions
timestamp: 2026-12-16T03:51:57Z
---
# Data Storage Layout

All persistent state lives under a single cross-platform global directory
resolved by `internal/paths.GlobalDataDir()`:

| Platform | Path |
|----------|------|
| macOS    | `~/.local/share/opencode` |
| Linux    | `$XDG_DATA_HOME/opencode` (or `~/.local/share/opencode`) |
| Windows  | `%LOCALAPPDATA%\opencode` |

Sub-directories:
- `project/{slug}/sessions/` — chat session JSON files (one per session)
- `usage/` — LLM token usage records (`records.jsonl`)
- `models/` — GGUF files downloaded from Hugging Face through the Models view
  (`discovery.InstalledModelsDir()`, `internal/discovery/installed.go`). Holds
  `index.json` (the installed-model index, mode 0600) and `.index.lock`, with
  each file at `<owner>/<name>/<file>`. A download in progress keeps
  `<file>.part` and `<file>.part.etag` beside its destination. The resolver
  returns an error when the data directory cannot be resolved; it never falls
  back to a temp directory. Design: [local-model-hub.md](local-model-hub.md).
- `discovery/` — the cache for local engine binaries and built-in model files
  (`discoveryCacheDir()`, `internal/agent/discovery_glue.go`). Entries:
  `local-<os>-<arch>/` (the llama-server release extracted from its tarball,
  and the built-in GGUFs); `corpus-<model>.json` (one embedding vector set per
  model, `internal/discovery/cache.go`); `locks/` (spawn and chat-start lock
  files); and `mlx_embed_server.py`. Unlike `models/`, it falls back to
  `os.TempDir()` when the data directory cannot be resolved.
- `logs/` — `internal/paths.LogsDir()`, shared by every ocode process; each
  uses its own filename: TUI `tui-crash.log` (stderr), `compact.log`,
  `tokens.log`; desktop app `desktop.log` (the standard `log` + default `slog`
  output, which a double-clicked `.app` would otherwise send to `/dev/null`;
  rotates to `.1` at 5 MB via `internal/logfile`). Always resolve the dir via
  `paths.LogsDir()`, never `filepath.Join(GlobalDataDir(), "logs")`.
- `auth.json` — provider API keys and OAuth tokens
- `projects.json` / `project_groups.json` — web sidebar project list
- `tabs.json` — open session tabs per project for the web/desktop UI
  (`GET/PUT /api/tabs`). Server-side, never `localStorage`: localStorage is
  per-origin, so a shared URL or a different port would otherwise open with
  zero tabs. Every server process on the machine shares this one file, so the
  store merges under a cross-process lock (`internal/tabs`): a `PUT` replaces
  only the projects it names, an empty tab list deletes a project, and
  projects absent from the body are preserved. Never turn this back into a
  whole-map replace — that silently drops another window/process's projects.
- `servers/` — one `serve-<pid>.json` per live server process
  (`paths.ServersDir()`, `internal/server/serve_registry.go`), written from
  `Server.Serve` once the listener binds (so the desktop shell and the TUI's
  embedded server are recorded too) and removed on a clean exit, with fields
  `pid`, `version`, `addr`, `workdir`, `started_at`. The owner holds an
  advisory lock on the file for its lifetime; the OS drops that lock when the
  process dies, which is what makes the owner provable — a pid alone is
  recyclable. Diagnostic and self-cleaning only: an unlocked record whose pid
  is gone is deleted by the next scan, an undecodable record is deleted only
  when its owner's lock is free AND the pid in its file name is gone (a newer
  build's format is kept), and same-version siblings are silently ignored. A
  locked record whose address is not listening is not announced; an unlocked
  record whose pid is alive is reported as unverified and left on disk.
  Not authoritative state — nothing auto-kills another server. It exists so
  two local servers of different versions that both target the same remote host
  can see each other: an explicit restart from either one kills the remote
  `ocode serve`, and with it the in-flight turns of the other; a starting server logs a warning naming the
  stale sibling's version, address, pid and cwd. Only a lock-verified sibling
  gets a `stop it: kill <pid>` hint; an unverified one is reported without a
  stop command, because its pid may belong to an unrelated process.

The `{slug}` is a SHA-256 prefix of the git repo root (`git rev-parse --show-toplevel`), so
sessions are scoped per checkout: each linked git worktree has its own slug and its own
`project/{slug}/sessions/` directory and does not share the main checkout's sessions. Only the web
project list groups a linked worktree under its main checkout; storage is unaffected (see
[git-worktrees.md](git-worktrees.md)). The TUI's `m.workDir` is the source of truth for project
resolution (set via `/cd`, `--dir`, or `session.SetWorkDir`); `os.Getwd()` is not — `/cd`
can change the project root without changing the process CWD on every
caller.

The cloud connector files are the one exception to the `{slug}` rule. The connectors
file lives at `cloud-connectors/{id}/storage-connectors.json` under the global data dir,
and the encrypted secrets file beside it is `cloud-connectors/{id}/cloudconnect-secrets.enc`
(`internal/config/storage_connectors.go`, `liveCloudFilePath`). An empty project root keeps
both files unscoped at the data-dir root. The `{id}` is the first 12 hex characters of the SHA-256 of the exact project root
(trimmed, cleaned, symlinks resolved; lower-cased on Windows). It is not keyed by the
git toplevel because `{slug}` would make sibling projects in one repository
(`/repo/apps/a`, `/repo/apps/b`) share and overwrite one set of connections. A project
that is its own toplevel gets the same id as its slug. There is no fallback to a
repository-wide file. Renaming or moving a project folder changes `{id}`, so its
connections are not found. A legacy `<project>/.ocode/storage-connectors.json` and
`<project>/.ocode/cloudconnect-secrets.enc` move to the new paths on first read or save. Only a regular file is adopted: a symlink at either legacy path is never read, migrated or removed. The guard and accepted limits are in `cloud-connectors-encryption.md`.
If a different live file already exists, the live one wins and the old bytes are kept
beside it as `<stem>.legacy-<hash><ext>`; the old copy is removed only after its bytes are
synced to disk. Migration and saves hold a cross-process lock on `<live file>.lock`, and
writes are atomic and fsynced. A save whose migration fails returns an error and writes
nothing.
