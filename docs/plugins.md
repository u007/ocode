---
type: Concept
title: Plugin System
description: 'Overview of ocode''s plugin system: plugin.json manifest format, custom tools, slash commands, MCP server registration, bundled skill-only plugins (atlas, agent-desktop), and plugin lifecycle management.'
tags:
  - plugins
  - extensibility
  - mcp
  - architecture
timestamp: 2026-12-24T12:00:00Z
---
# Plugin System

ocode's plugin system extends the agent with custom tools, slash commands, LLM instructions, and MCP server registrations — all without modifying the core binary.

## Quick Start

```bash
# Scaffold a new plugin (creates directory + plugin.json + commands/)
/plugin create my-plugin "Description of what it does"

# Install a plugin from GitHub
/plugin install github.com/username/my-plugin

# Install a bundled skill (e.g. standup, changes) into ~/.claude/skills
/plugin install standup

# Fetch the latest @tanstack/intent and pick which of its skills to install
/plugin install @tanstack/intent

# List installed plugins
/plugin list

# Enable/disable a plugin
/plugin enable my-plugin
/plugin disable my-plugin

# See plugin details
/plugin info my-plugin

# Update a plugin to the latest version
/plugin update my-plugin

# Remove a plugin
/plugin remove my-plugin
```

## How Plugins Work

A plugin is a directory on disk containing a `plugin.json` manifest file. Plugins are discovered from two search paths:

| Location | Path |
|---|---|
| **Global** | `~/.config/opencode/plugins/` (Unix) / `%APPDATA%/opencode/plugins/` (Windows) |
| **Project-local** | `.opencode/plugins/` (relative to project root) |

Plugins are additionally discovered from a **bundled/embedded** path — plugins
ships inside the ocode binary (e.g. the `orchestrator` plugin) are extracted to
the global data dir and treated as the lowest-precedence search path, so any
disk copy (global or project-local) overrides the embedded copy. All three paths
are merged when listing or loading plugins.

Each subdirectory inside these paths is treated as a plugin. A typical plugin layout:

```
plugins/my-plugin/
  plugin.json        # Manifest (required)
  tools/             # Custom tools (optional)
  commands/          # Custom slash commands (optional)
```

### Bundled Plugins That Ship a Skill

A bundled plugin can contribute nothing but a skill: its `plugin.json` declares empty
`commands` and `tools`, and the directory ships `skills/<name>/SKILL.md`. Two plugins
ship this way today, both under `.opencode/plugins/`:

| Plugin | Directory | Upstream binary | Platforms | Namespace | Toggle |
|---|---|---|---|---|---|
| `atlas` | `.opencode/plugins/atlas/` | `atlas` CLI (helper macOS account + signed daemon) | macOS only | `atlas:atlas` | `/plugin enable\|disable atlas` |
| `agent-desktop` | `.opencode/plugins/agent-desktop/` | `agent-desktop` CLI (`npm install -g agent-desktop`, or `brew install agent-desktop`) | macOS, Windows, Linux | `agent-desktop:agent-desktop` | `/plugin enable\|disable agent-desktop` |

Neither plugin bundles its upstream binary. The skill teaches the agent to drive the
CLI through ocode's `bash` tool, and the person installs the CLI once.

- **Actions are ordinary `bash` calls.** ocode has no agent-desktop tool, so every
  `agent-desktop` step runs through the normal `bash` tool and ocode's permission rules.
  `atlas` also declares an MCP server (see [Plugin MCP Servers](#plugin-mcp-servers)),
  and its other steps are `bash` calls. The terminal UI has no embedded view for either
  plugin; output (including a screenshot's returned `path`) is read from the command result.
- **Namespaced as `<plugin>:<skill>`.** The plugins expose `atlas:atlas` and
  `agent-desktop:agent-desktop`. A bare name resolves to the plugin skill only when no
  user/project skill has that name. Loaded plugin skill bodies carry a `Plugin root:`
  header and have `${CLAUDE_PLUGIN_ROOT}` expanded. Since 2026-12-03 the TUI offers every
  enabled plugin skill as the slash command `/<plugin>:<skill>` (for example `/atlas:atlas`);
  before that it registered plugin skills under the folder name (for example `/decide`). The
  web slash list (`GET /api/skills`) includes enabled plugin skills in both forms: a
  project-scoped request lists that project's plugins, and the unscoped request lists enabled
  plugins that no project owns (ocode's global and bundled plugins, plus Claude Code user-scope
  installs enabled in `~/.claude/settings.json`). The unscoped list never includes a project's
  plugins, including the process cwd's project plugins. Disabled plugins and disabled skill
  names are omitted from both lists.
- **Enabled by default, and read-only.** Bundled plugins appear enabled with no config
  entry. They cannot be removed, so the toggle is `/plugin disable <name>` /
  `/plugin enable <name>`, which writes an `external_plugins` entry.
- **A bundled `mcp` block would never register.** `mcp.auto_register` runs only at install
  time, and bundled plugins are never installed, so neither plugin ships an `mcp` block.
  Plugin servers go in `.mcp.json` instead, which is read at every load (see
  [Plugin MCP Servers](#plugin-mcp-servers)). For agent-desktop, the person adds
  `agent-desktop mcp` to their own config if they want the server.
- **Platform limits live in the skill, not in discovery.** Plugin discovery does not
  filter by platform, so both skills are listed everywhere; `atlas` refuses off macOS,
  and `agent-desktop` loads a per-OS skill from the installed binary.

#### `atlas`

`atlas` is the macOS example. It ships `skills/atlas/SKILL.md`, which teaches the agent
to drive the upstream `atlas` macOS CLI — a hidden second login for seeing and using GUI
apps without disturbing the person's desktop. Atlas itself is not bundled and needs its
own admin setup (a helper macOS account, a signed daemon); the skill tells the agent to
ask the person to finish that setup and never run the installer or `sudo`.

- The `atlas` MCP server (`.mcp.json`, started only after `/plugin enable atlas`, since
  the plugin is project-local) offers `atlas_atlas_status`, `atlas_show_screen`
  and `atlas_take_screenshot`. The web and desktop chat shows the live helper screen once
  `atlas_show_screen` is called; the terminal UI has no embedded view. Without the tools,
  screenshots are read from the CLI's returned `path`. `ATLAS_SESSION=ocode` supplies the
  session label ocode does not report.

#### `agent-desktop`

`agent-desktop` (`.opencode/plugins/agent-desktop/`) ships `skills/agent-desktop/SKILL.md`
adapted from Vercel Labs (Apache-2.0, upstream commit `b43ac4f6e892ef608f8851428613c4009f0e84c7`,
2026-11-05), plus `LICENSE` (Apache-2.0 full text) and `NOTICE.md` (upstream URL, commit
and the list of deltas). It reads and operates desktop apps on macOS, Windows and Linux
through the OS accessibility tree using semantic refs, with no pixel matching — the
accessible-element counterpart to ocode's screenshot + coordinate `computer` tool.

- **The person installs the binary; the agent never does.** The binary is not bundled.
  The person installs it once (`npm install -g agent-desktop`, or
  `brew install agent-desktop` on macOS/Linux). The skill forbids the agent from
  installing it, running `sudo`, or answering the macOS Accessibility prompt on the
  person's behalf; `agent-desktop permissions --guide` only prints guidance.
- **Upstream reference docs are fetched, not vendored.** The plugin deliberately does
  not ship upstream's `commands-observation`, `commands-interaction`, `commands-system`,
  `workflows` references or the per-OS skills (`agent-desktop-macos`, `-windows`,
  `-linux`). The skill loads them at runtime with
  `agent-desktop skills get desktop <reference>` and `agent-desktop skills get platform`,
  so the text always matches the installed binary's version and cannot drift.
- **`## In ocode` is the host-adaptation block.** It is the only part that is not
  upstream text: ocode permission rules apply to every command, the person installs the
  binary, it drives the person's own desktop, `--headed` needs explicit permission, and
  snapshots/clipboard/screenshots may carry private desktop content.
- **Ref actions are headless; `--headed` is not.** Ref actions use semantic
  accessibility calls, so they never take focus or move the pointer. `--headed` moves
  the real pointer and types real keys, so it is used only when the person explicitly
  allows physical input on their machine.
- **Prefer it over `computer` for real accessible elements.** Reach for ocode's
  `computer` tool only when the target is a pixel position no accessible element exposes.
- **Several agents on one desktop use one session label.** Put the same
  `--session NAME` on every command so traces stay separate.
- **Different from `atlas`, not a replacement.** `atlas` is macOS-only and needs a
  hidden helper login; `agent-desktop` runs on macOS/Windows/Linux and acts on the
  CURRENT desktop with no helper account. They complement each other, and neither
  replaces ocode's `computer` tool.
- **Toggle and tests.** `/plugin disable agent-desktop` / `/plugin enable agent-desktop`.
  `internal/plugins/agent_desktop_plugin_test.go` pins discovery (`TestAgentDesktopEmbeddedPluginDiscoverable`,
  including the `## In ocode` markers) and the disable/enable toggle (`TestAgentDesktopPluginDisableToggle`).
- **Validated, but not exercised live.** The vendored `SKILL.md` body is byte-identical
  to `agent-desktop skills get desktop` (CLI 1.2.0, JSON envelope version 2.6) apart
  from the inserted `## In ocode` block. `agent-desktop status` returns `ok` with
  Accessibility still `denied` for the launching app, so no GUI action has been sent yet.

## The `plugin.json` Manifest

| Field | Type | Required | Description |
|---|---|---|---|
| `name` | string | yes | Unique plugin name |
| `description` | string | no | Human-readable description |
| `version` | string | no | Plugin version string |
| `instructions` | string | no | Text injected into the LLM system prompt |
| `tools` | []string | no | Names of tools provided in `tools/` |
| `commands` | []string | no | Names of slash commands provided in `commands/` |
| `on_install` | []string | no | Commands to run after installation (no shell) |
| `mcp` | object | no | MCP server configuration (see below) |

### Example

```json
{
  "name": "my-plugin",
  "description": "Adds database inspection tools",
  "version": "1.0.0",
  "instructions": "The user has the db-inspect tool available. Use it to query database schemas and run EXPLAIN plans.",
  "tools": ["db-inspect"],
  "commands": ["db-status"],
  "on_install": ["go", "build", "-o", "{plugin_dir}/bin/tools"],
  "mcp": {
    "server": "db-server",
    "auto_register": true,
    "command": ["{plugin_dir}/bin/server"]
  }
}
```

## What Plugins Can Do

### 1. Inject LLM Context (`instructions`)

The `instructions` field is appended to the system prompt sent to the LLM every turn. Use this to teach the model about your plugin's tools, conventions, or domain knowledge.

Example:
```json
{
  "instructions": "The user has installed the 'postgres-helper' plugin. When asked about database queries, use the /pg-query tool to run EXPLAIN ANALYZE."
}
```

### 2. Provide Custom Tools (`tools/`)

Drop executable scripts, binaries, or tool implementations in a `tools/` subdirectory. Each tool is registered by name in `plugin.json` and becomes available to the agent.

The tool implementation follows whatever convention the agent supports (e.g. shell scripts, compiled Go plugins, etc.).

### 3. Provide Custom Slash Commands (`commands/`)

Each `.md` file in the `commands/` directory defines a slash command. Files use Markdown with optional YAML frontmatter:

```markdown
---
name: db-status
description: Show database connection status
---
Analyze the database connection by running `pg_isready` and report:
1. Connection status (accepting / rejecting / no route)
2. Latency in ms
3. Active connections count
```

The frontmatter fields:
- `name` — Command name (defaults to filename stem)
- `description` — Shown in help/autocomplete
- (optional `has_args: true` if the command accepts arguments)

The body is the prompt that will be sent to the agent when the user invokes `/db-status`.

### 4. Auto-Register MCP Servers (`mcp`)

If the plugin defines an `mcp` block with `auto_register: true`, the MCP server is automatically added to `opencode.json` on install and removed on uninstall.

```json
"mcp": {
  "server": "my-server",
  "auto_register": true,
  "command": ["{plugin_dir}/bin/mcp-server", "--port", "8080"]
}
```

- `server` — Name under which the server is registered in `opencode.json`
- `auto_register` — If true, register on install, unregister on remove
- `command` — The command to start the MCP server (no shell expansion; use `{plugin_dir}` for the plugin's absolute path)

### 5. Run Post-Install Scripts (`on_install`)

The `on_install` array specifies commands to run after a plugin is installed. These run directly via `exec.Command` (no shell — safe from injection):

```json
"on_install": ["{plugin_dir}/scripts/setup.sh"]
```

The `{plugin_dir}` token is replaced with the absolute path of the installed plugin directory.

## Claude Code Plugins

ocode also loads plugins in the **Claude Code format**, so one plugin repo
installs in both tools.

**Recognised layout.** A directory counts as a plugin when it holds an ocode
`plugin.json` **or** a Claude Code `.claude-plugin/plugin.json`. With both, the
ocode manifest wins and the Claude Code one only fills blank fields
(description, version). `/plugin install <git-url>` accepts either, so a Claude
Code plugin repo (e.g. `github.com/obra/superpowers`) installs as-is.

**Plugins Claude Code installed.** Plugins listed in
`~/.claude/plugins/installed_plugins.json` (or `$CLAUDE_CONFIG_DIR/plugins`)
are discovered too, **after** every ocode search path. A plugin is keyed by
name, so an ocode plugin always shadows a Claude Code install of the same name;
the Claude Code copy is used only when ocode has none. Project/local-scoped
Claude Code installs count only in the project they were installed for.

**Enable/disable.** ocode's own `/plugin enable|disable` (and the web toggle)
decides for every plugin, Claude Code ones included, and is stored only in
ocode's config — Claude Code's settings are never written, so toggling in ocode
never changes Claude Code. Without an ocode entry, a Claude Code plugin follows
Claude Code's `enabledPlugins` (enabled when unset). ocode never deletes a
Claude Code install; uninstall those from Claude Code.

**What a Claude Code plugin contributes.**

| Component | In ocode |
|---|---|
| `skills/<name>/SKILL.md` (+ manifest `skills` paths) | Skills named `<plugin>:<name>`, like Claude Code. A bare `<name>` resolves to the plugin skill only when no user/project skill has that name. |
| `commands/*.md` | Slash commands. `$ARGUMENTS` is replaced with the command's arguments, like `{{args}}`. |
| `hooks/hooks.json` and the manifest `hooks` field → `SessionStart` | The manifest field may be a path, a list of paths, or an inline hooks object; paths outside the plugin directory are ignored. Command hooks whose matcher accepts `startup` run once per process per project; their `hookSpecificOutput.additionalContext` (or plain stdout) is added to the system prompt next to plugin `instructions`. `${CLAUDE_PLUGIN_ROOT}` / `${CLAUDE_PROJECT_DIR}` are expanded and exported; cwd is the project root; 30 s default timeout, 60 s cap. Only plugins with a Claude Code manifest run hooks. |
| `PostToolUse` hooks | Run after a successful tool call when the matcher accepts the tool's Claude Code name (`bash` is `Bash`, `webfetch` is `WebFetch`, an MCP tool is `mcp__<server>__<tool>`). The hook gets `tool_name`, `tool_input`, `tool_response` (a string), `cwd` and `session_id` as JSON on stdin. `updatedToolOutput` replaces the result; a `decision: "block"` reason and `additionalContext` are appended to it. A failing or timed-out hook changes nothing and writes a debug line. Stop cancels a running hook. |
| `UserPromptSubmit` hooks | Run once per human prompt on the main agent (not on goal or auto-continue resumes, sub-agents or helper agents). Plain stdout or `additionalContext` is sent to the model as a user-role `[ocode:plugin-hook]` block for that turn and is never saved to the transcript. Blocking a prompt is not supported: a `decision: "block"` reply is logged and ignored. |
| `SubagentStart` hooks | Run once when a sub-agent is dispatched and the matcher accepts its agent name. The output becomes one fixed system message in the child's starting context. Not run again on resume. |
| `agents/*.md` | Sub-agents named `<plugin>:<name>`, below user and project agents of the same name. A model alias (`haiku`, `sonnet`, `opus`) inherits the parent's model. `tools:` is an allowlist mapped to ocode tools (`Read`, `Grep`, `Glob`, `LS`, `Bash`, `Edit`, `Write`, `MultiEdit`, `WebFetch`, `WebSearch`, `Skill`); other names grant nothing, and an agent whose list grants nothing is not loaded. A `permission:` block is ignored. |
| Other hook events (`PreToolUse`, `Stop`, `PreCompact`, ...) and non-command hook types | Not loaded |

The hook list of a session is read once and then fixed: a plugin enabled, disabled, installed or removed takes effect in new sessions.
| `.mcp.json`, manifest `mcpServers` | Stdio MCP servers, started while the plugin is enabled; see [Plugin MCP Servers](#plugin-mcp-servers) |

## Plugin MCP Servers

A plugin can declare MCP servers. ocode starts the **stdio** servers of every **enabled**
plugin, for ocode-format and Claude Code-format plugins alike.

```json
{
  "mcpServers": {
    "docs": {
      "command": "${CLAUDE_PLUGIN_ROOT}/bin/docs-server",
      "args": ["--root", "{plugin_dir}/data"],
      "env": { "DOCS_MODE": "read" }
    }
  }
}
```

- **Files read.** `.mcp.json` at the plugin root, then the Claude Code manifest's
  `mcpServers` field (an inline object, or a path to a JSON file inside the plugin dir; a
  path that escapes the plugin dir is refused). Each file takes either the wrapped
  `{"mcpServers": {...}}` shape or the bare `{"<name>": {...}}` map. The first definition
  of a name wins.
- **Stdio only.** An entry with a `command`, no `url`, and a `type` that is empty or
  `"stdio"` is started. Remote entries (`url`, `http`, `sse`) are skipped: they need OAuth
  flows, which ocode does not run for plugins.
- **Optional binaries.** An ocode-only `"requiresAny": ["<name>", "<path>"]` key starts a server only when at least one entry resolves, either a bare name on `PATH` or a path (a leading `~/` expands to your home directory) to an existing file.
- **Variables.** `${CLAUDE_PLUGIN_ROOT}` and `{plugin_dir}` expand to the plugin's absolute
  directory in `command`, `args` and `env` values. No other variable is expanded.
- **In memory only.** The servers are merged into the loaded config and never written to
  `opencode.json`. A file that fails to parse is logged once and that plugin loads with no
  servers; the plugin itself still loads.
- **Project-local plugins need an explicit enable.** A plugin under the project's own
  `.opencode/plugins` dir can come from a cloned repo you have not vetted. Its MCP servers
  start only when your config has an explicit enabled entry for it (`/plugin enable <name>`);
  `DefaultEnabled` alone does not start them, and ocode logs the gated plugin once. Its
  skills, commands and tools still load as before. Global, bundled and Claude Code plugins
  follow the normal enabled rule.
- **User config wins.** A server whose name is already in your config is used as written,
  even when that entry is disabled. To replace a plugin's server, add your own entry with the
  same name to `opencode.json`.
- **Turning it off.** The TUI `/mcp enable|disable` refuses any plugin-provided server, since
  it has no entry on disk to change. The web toggle refuses only a shared plugin's server. A
  project-local plugin's server is not in the web server's shared config, so the toggle answers
  "not found" for it. Disable the plugin with `/plugin disable <name>`, or override the server
  with your own entry.
- **Where it applies.** `ocode mcp list` (the project is the cwd), the TUI, `ocode run`, and ACP
  sessions (per session cwd). The web and desktop server merges only the shared plugins at
  startup (those that are not project-local), because its MCP tool cache is process-wide. Each
  session merges its own project's plugins. When that adds a server the shared config does not
  have, the session enumerates its own copy of that server instead of using the shared cache.
  The repo's `atlas` plugin ships one at `.opencode/plugins/atlas/.mcp.json`; being
  project-local, that server starts only after `/plugin enable atlas`.

The `ui://` views a plugin's or any server's tools can declare (MCP Apps widgets) are
documented in [MCP Apps widgets and plugin MCP servers](concepts/mcp-apps-widgets.md).

## Managing Plugins

All plugin management happens through the `/plugin` TUI command.

### TanStack Intent skills (`/plugin install @tanstack/intent`)

`@tanstack/intent` ships maintainer skills in its npm tarball under `meta/`. The command fetches the latest release from the npm registry, checks its sha512 against the registry metadata, and opens a checklist of its skills (Space toggles, Enter installs the checked ones). Each checked skill's whole directory is copied to `~/.claude/skills/<name>/`, the same target as `/plugin install <bundled-skill>`. Nothing from the package is executed.

- The four skills are `domain-discovery`, `generate-skill`, `skill-staleness-check` and `tree-generator`. `tree-generator` links to `../generate-skill/` by relative path, so install `generate-skill` with it. `domain-discovery` and `skill-staleness-check` name their companions in `metadata.skills` (`tree-generator`; `generate-skill` and `tree-generator`) rather than by link.
- An identical installed copy is left alone. A file that differs is kept as `<file>.bak.<UTC timestamp>` before the new copy is written. A symlinked skill directory is refused.
- Only the latest version is offered; `@<version>` is not accepted here.
- Web and desktop offer the same checklist. Typing `@tanstack/intent` in the Plugins panel or Settings → Plugins, or running `/plugin install @tanstack/intent` in chat, opens `IntentSkillsDialog`. It calls `GET /api/skills/tanstack-intent` (list) and `POST /api/skills/tanstack-intent/install` with `{"names": [...]}`. Both fetch the registry on every request, so the list and the installed copy are always the latest published release.
- The installed files are the published tarball bytes, byte-identical to the upstream repo's `packages/intent/meta/` at `main` (checked for all four skills).
- Closing the checklist aborts its list request, and the server cancels the registry fetch with the request context, so a closed dialog does not hold a browser connection slot.
- Known limits: the dialog does not thread `?host=`, so for a remote (SSH/WSL) project the skills install into the desktop machine's `~/.claude/skills`, not the remote host's. The existing `installPlugin` has the same limit. A successful install reloads the web slash list; the bundled-skill install path in `installPlugin` does not, which predates this change.
- Code: `internal/skill/intent.go` (fetch, extract, install), `internal/tui/commands.go` (routing), `internal/tui/model.go` (`openIntentSkillPicker`, `selectPickerMultiConfirm`), `internal/server/handler_intent_skills.go` (endpoints), `web/src/components/Layout/IntentSkillsDialog.tsx`, `web/src/components/Chat/commands.ts` (`openIntentSkillsDialog`).

## Web & Desktop UI

The web SPA and desktop shell expose the same plugin management through the
**Plugins** panel (open via the sidebar) and the `/plugin` chat command:

- The plugin list shows **every plugin discovered on disk** — global,
  project-local, and bundled/embedded — not only those registered in
  `external_plugins`. Disk-only plugins (e.g. bundled ones) appear enabled by
  default and can be toggled; the first toggle auto-creates an `external_plugins`
  entry so the state persists.
- A separate **Builtin plugins** section lists opt-in built-in tools. The `ast`
  plugin (ast-grep structural search/rewrite) is toggled here, mirroring the
  TUI's `Builtin plugins` section.
- Bundled/embedded plugins ship inside the binary and are **read-only**: the UI
  returns an error if you attempt to remove one (removing it would delete the
  embedded copy). Only installed plugins (global or project-local) can be
  removed.

The backing REST endpoints are `GET /api/plugins` (merged disk + config list),
`GET /api/plugins/{name}`, `PUT /api/plugins/{name}/enable|disable`,
`POST /api/plugins`, and `DELETE /api/plugins/{name}`.

## Architecture Decisions

### Transactional Install with Deferred Rollback

Plugin installation (`POST /api/plugins`) uses a deferred-rollback pattern. After the git clone succeeds, any post-clone step that fails — `RunOnInstall`, `AutoRegisterMCP`, or `SavePlugin` — triggers a rollback that undoes all prior side effects:

1. The cloned directory is removed via `os.RemoveAll`.
2. If MCP was auto-registered, `UnregisterMCP` cleans up the entry.
3. The config entry is not persisted.

The rollback is implemented as a `defer` closure gated by a `rollbackClone` flag. On success the flag is cleared, preventing the defer from running. This guarantees the install either fully succeeds (clone + post-clone steps + config + agent refresh) or fully rolls back — no partial state is left behind.

Code reference: `internal/server/handler_plugins.go` — `HandleInstallPlugin` (lines 266–308).

### Agent Session Rebuild After Plugin Lifecycle Changes

Every plugin mutation (install, enable, disable, remove) calls
`refreshAgentSessionsForPluginChange()` to rebuild resident agent sessions so
they pick up the new plugin tool set on the next turn.

The rebuild runs outside `Handler.mu` (building an agent session touches the
filesystem and may spawn plugin/MCP processes). Session IDs are snapshotted
under `h.mu`, then each session whose project root matches is rebuilt
individually. Sessions with an active turn are skipped — the in-flight turn
finishes on the old agent, and the next turn picks up the new plugin set.

Lock order is respected: `agentSession.mu → Handler.mu`, never the reverse.

Code reference: `internal/server/handler_plugins.go` — `refreshAgentSessionsForPluginChange` (lines 394–443).

### Project-Root-Aware Plugin Discovery

`LoadPluginsForProject(enabled, projectRoot)` decouples plugin discovery from
`os.Getwd()`. When `projectRoot` is provided, project-local plugins are
discovered relative to that root instead of the process working directory. This
is critical for the web/desktop server, where a Finder/Launcher-launched
process may have a CWD of `/` — the project root comes from the session's
bound project, not the process environment.

`FindPluginDirForProject` follows the same pattern. The legacy `LoadPlugins()`
and `FindPluginDir()` wrappers pass an empty `projectRoot`, falling back to the
legacy `findProjectRoot()` path for backward compatibility.

Code reference: `internal/plugins/loader.go` — `LoadPluginsForProject` (lines 36–99), `FindPluginDirForProject` (lines 112–148).

## Browser Configuration (`browser.*`)

The embedded browser panel's headless-Chrome (CDP) mode reads its settings
from the top-level `browser` section of `ocodeconfig.json`:

```jsonc
"browser": {
  "chrome_path": "",          // optional explicit Chrome/Chromium binary
  "idle_timeout_minutes": 10  // reap the shared Chrome process after N idle minutes
}
```

- `browser.chrome_path` — when empty, discovery probes `OCODE_CHROME_PATH`,
  then platform defaults (macOS `.app` paths, Linux `$PATH` names).
- `browser.idle_timeout_minutes` — how long the Chrome process stays alive
  after the last browser surface closes, before it is reaped and relaunched
  lazily on the next navigation. Absent or `0` keeps the default `10`.
- `browser.extensions` is **reserved** and rejected at load time
  (`browser.extensions is not supported yet`) — load fails rather than
  silently ignoring it.

**Profile persistence.** Chrome runs with a stable `--user-data-dir` at
`<global data dir>/browse/chrome-profile` (e.g.
`~/.local/share/opencode/browse/chrome-profile`), so cookies, localStorage
and logins survive ocode restarts and idle reaps. Stale `Singleton*` lock
files left by a crash are cleared at launch; if another live ocode process
holds the profile, that launch falls back to a throwaway temp profile and
logs it. Rendered page state is not persisted — the panel re-navigates to
the saved URL on restore.

Every local project's tab renders in Chrome, including localhost and private
hosts. The reverse-proxy iframe is used only for remote projects and an unknown
host. See `docs/concepts/browser-local-projects-render-in-chrome.md`.
