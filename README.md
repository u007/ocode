# ocode

**The fastest, lightest AI coding agent in your terminal — and on your desktop.** A single static Go binary — under 50MB RAM, zero runtime dependencies, instant startup. The same agent powers the TUI, a React web UI, and a native Wails desktop shell.

> Started as an opencode clone, now diverged. See [Differences from opencode](#differences-from-opencode) for what changed and why.

> **Built with the Tencent HY3 model** — this repository was developed and maintained with assistance from Tencent's HY3 large language model.

[![Go Version](https://img.shields.io/badge/Go-1.26.1-00ADD8?logo=go)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)
[![Documentation](https://img.shields.io/badge/Docs-GitHub%20Pages-blue?logo=readthedocs)](https://u007.github.io/ocode-docs/)

> 📚 **Full documentation at [u007.github.io/ocode-docs](https://u007.github.io/ocode-docs/)** — TUI/web guides, config, tools, slash commands, screenshots. Source at [u007/ocode-docs](https://github.com/u007/ocode-docs).

> 🧩 **Companion marketplace — [claude-si](https://github.com/u007/claude-si).** Required for ocode's full feature set. This complementary mate adds live peer sessions, the decision council and the rule packs. Install it with the `claude` CLI: `claude plugin marketplace add u007/claude-si`. ocode discovers plugins that Claude Code installs. See [step 5](#5-install-the-companion-marketplace-claude-si) and the [claude-si README](https://github.com/u007/claude-si#readme).

---

## Highlights

The flagship capabilities that set ocode apart — all in one static Go binary that
powers a terminal TUI, a React web UI, and a native desktop app.

| Area | What you get |
|------|--------------|
| 🌍 **Remote projects** | SSH **and** WSL projects with one-click connect, automatic provisioning, and **self-updating remote binaries** — the agent runs on the host while files, git, terminals, and the web UI proxy over the wire. |
| 🌐 **Embedded browser** | A real browser panel (isolated local iframe **or** your Chrome over CDP) with tabs, address bar, dev console, a **password vault**, and **HTR** browser automation. |
| 🔊 **Text-to-speech** | Speak assistant replies with a browser-native or local engine (Kokoro / Piper / Paradee / Melo), with an optional **speech-summary** model that rewrites replies to be listened to, not read. |
| 🧠 **Project context** | Auto-loads `CLAUDE.md` / `AGENTS.md` / `OCODE.md` / `.cursorrules` / `.opencode/rules`, layered **memory**, and the **OKF knowledge bundle** with a dedicated context model. |
| 🧩 **Superpowers plugin** | A built-in, customized [Superpowers](https://github.com/u007/superpowers) workflow — brainstorm → plan → TDD → verify — plus 70+ bundled skills. |
| ⚙️ **Beautiful settings** | A 30+ section settings overlay (backend, browser, passwords, speech, connectors, profiles, compact, permissions, security, themes, MCP, …) shared by web and desktop. |
| 🔌 **opencode interop** | Reads your existing `opencode.json` — providers, models, MCP servers, permissions, plugins — so you can drop ocode into an opencode setup with no migration. |
| 🛡️ **Permissions & sandbox** | Four modes, per-tool and per-bash-prefix rules, custom banned commands, and an OS-level write-wall sandbox. |

---

## Why ocode?

### 🚀 50× lighter than the alternatives
JS-based coding agents routinely consume 500MB+ just to sit in a terminal. ocode is a **statically compiled Go binary** that sips 30–50MB of memory — even with a 1000-message conversation. Faster startup, lower overhead, more room for your actual work. No npm, no Bun, no node_modules.

### ⚡ Sub-millisecond transcript rendering
Our custom **FastViewport** component renders 1000 message pairs in **0.73ms** — a 41× improvement over the standard bubbles viewport. While other agents stutter on long conversations, ocode stays buttery smooth.

### 🧠 Multi-provider, multi-model, zero lock-in
OpenAI, Anthropic, Google Gemini, Zhipu Z.AI, Alibaba, GitHub Copilot, Novita AI, Ollama Cloud, OpenRouter, OrcaRouter, AIHubMix — bring your own model or use the one best suited to the task. Switch mid-conversation with `/model`. Use a cheap model for compaction and a powerful one for code. No vendor lock-in, no gatekeeping.

### 🔒 Permissions you can trust
First-class permission modes (`normal` / `yolo` / `locked` / `sandbox`) with per-tool rules, bash-prefix granularity, scope confinement, and an optional **LLM auto-permission model** that makes smart allow/deny decisions so you stay in flow. **Sandbox** runs shell without prompts while the OS (Seatbelt / Landlock / bwrap) blocks writes outside the workspace. The advisor module catches risky operations before they happen. No silent `rm -rf`.

### 🔧 Extensible by design
A clean Go package architecture makes it trivial to add providers, tools, plugins, commands, and skills. The skill ecosystem, plugin registry, and custom command loader mean ocode grows with your workflow — not the other way around.

---

## Installation & Setup

### Prerequisites

- **Go 1.26.1 or later** — [Download Go](https://go.dev/dl)
- **Git**
- **Node.js + pnpm** — only to build the web UI / desktop shell (`corepack enable` pins
  the pnpm version from `web/package.json`). A plain `go build` does **not** need Node.
- **An LLM provider account** — OpenAI, Anthropic, Google, Z.AI, Alibaba, GitHub Copilot,
  OpenRouter, OrcaRouter, AIHubMix, … (or a local Ollama instance)
- **OS:** macOS, Linux, or Windows (including native builds; WSL2 also supported)

### 1. Get the source

```bash
git clone https://github.com/u007/ocode.git
cd ocode
go mod download
```

### 2. Build

A fresh clone builds with no extra setup — only the committed `.gitkeep` placeholders are
needed for `go build`. Pick the variant you need:

```bash
# Minimal: CLI + TUI + headless + ACP (no web UI assets, no network fetch)
go build -o ocode .
./ocode                                # TUI (default)

# With the real web UI embedded
make build                             # needs Node/pnpm

# Full install: builds + installs ocode to $GOPATH/bin, with HTR + models.dev snapshot
make install

# Native desktop app (macOS, Wails v3)
make desktop-app                       # produces bin/ocode.app
```

| Command | Needs | Produces |
|---------|-------|----------|
| `go build -o ocode .` | Go only | CLI + TUI + headless + ACP; served SPA is empty. |
| `make build` | Go + Node/pnpm | Above + real web UI in `web/dist`. |
| `make install` | Go + Node/pnpm + network + out-of-tree HTR sources | Installed CLI with HTR bundle + models.dev snapshot (`-tags "htr models"`). |
| `make desktop-app` | macOS + Xcode CLT + Node/pnpm + network + HTR sources | `bin/ocode.app`. |
| `make build-all` | Go (cross-compile) | Binaries for darwin / linux / windows. |

The two bulky generated inputs — the HTR browser bundle (`htr` tag) and the models.dev
registry snapshot (`models` tag) — are gitignored and generated on demand;
`make install` / `make desktop-app` generate and embed both. See
[SETUP.md](SETUP.md) for the HTR/models bundle details.

### 3. Configure a model provider

On first launch ocode creates default config files:

- **`opencode.json`** (project root) — provider credentials and model settings
  (shared with opencode; read-only, safe to check in).
- **`ocodeconfig.json`** (global config dir — see `paths.GlobalConfigDir()`) — ocode-only state: permissions,
  editor, compact, profiles, … (written by ocode at runtime).

Add credentials in `opencode.json`:

```json
{
  "model": "gpt-4o",
  "apiKeys": {
    "openai": "sk-..."
  }
}
```

or with environment variables (ocode honours `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`,
`GOOGLE_API_KEY`, `ZHIPUAI_API_KEY` (Z.AI), `DASHSCOPE_API_KEY` (Alibaba),
`OPENCODE_API_KEY` (opencode-go / DeepSeek), `NOVITA_API_KEY`, `ORCAROUTER_API_KEY`,
`AIHUBMIX_API_KEY`, … — run `ocode models` for the full provider list), or a single global
override via `OPENCODE_AUTH_TOKEN` (CI/proxy use; API-key schemes only — not for
OAuth-subscription providers such as Anthropic Max or GitHub Copilot). You can also
authenticate interactively from the TUI with `/connect`, then pick a model with
`/model`. **Never commit real secrets** — keep credentials in env vars or the
git-ignored `ocodeconfig.json`/`auth.json` store.

### 4. Run

```bash
./ocode                 # TUI (default)
./ocode serve           # HTTP server + web UI
./ocode serve --open    # server + open browser
./ocode run "fix tests" # headless / CI
./ocode acp             # Zed editor integration
```

### 5. Install the companion marketplace (claude-si)

ocode's bundled skills and plugins work out of the box. The full feature set requires the [claude-si](https://github.com/u007/claude-si) plugin marketplace — a complementary mate that adds live peer sessions (`ocode-peers`), the decision council (`decisions`), the OKF knowledge workflow (`okf`), the rule packs, and `/review-changes`.

Install the marketplace with the `claude` CLI. ocode has no marketplace-install command; it discovers plugins that Claude Code installs under `~/.claude/plugins/installed_plugins.json`.

```sh
claude plugin marketplace add u007/claude-si
```

Then install the plugins you need:

```sh
claude plugin install ocode-peers@claude-si
claude plugin install okf@claude-si
claude plugin install decisions@claude-si
```

`context-status` writes a Claude Code `statusLine` setting, so it may do nothing in ocode. `migration-guard` uses PreToolUse hooks, which ocode does not run; only its rules text loads. Check each plugin README before relying on those plugins in ocode.

See the [claude-si README](https://github.com/u007/claude-si#readme) for the full plugin list and per-plugin setup.

### Setup & configuration reference

- **Setup:** See [SETUP.md](SETUP.md) for prerequisites, installation, and configuration in depth
- **Contributing:** See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and PR guidelines
- **Testing:** See [TESTING.md](TESTING.md) for feature coverage and known issues

---

## Quick Start

```bash
# Build and run — that's it
git clone https://github.com/u007/ocode.git
cd ocode
go build -o ocode .
./ocode                 # TUI (default)

# Other entry points, once built:
./ocode serve           # HTTP server + web UI
./ocode serve --open    # server + open browser
./ocode run "fix tests" # headless / CI
./ocode acp             # Zed editor integration
```

A fresh clone builds with **no extra setup**: the only embed inputs a plain build
needs are the committed `.gitkeep` placeholders for `web/dist/` and
`cmd/ocode-desktop/embedded-assets/`, so `go build` works without Node, a
network fetch, or any out-of-tree checkout. The two bulky generated inputs — the
HTR browser bundle and the models.dev registry snapshot — are gitignored and
behind `htr` / `models` build tags that only `make install` and the desktop
targets pass. The web UI is the one exception a plain `go build` skips: it embeds
an empty `dist`, so run `make build` (or `make web-build`) if you want the
served SPA.

| Entry point | What it does |
|-------------|--------------|
| `ocode` | Interactive Bubble Tea TUI — six tabs, slash commands, streaming agent loop |
| `ocode serve` / `ocode web` | In-process HTTP server + React SPA + SSE event bus; `web` is `serve --open` |
| `ocode run [flags] [prompt]` | Headless non-interactive run (CI, scripts, cron jobs) |
| `ocode acp` | Agent Client Protocol server over stdio for Zed |
| `bin/ocode-desktop` | Native Wails v3 desktop shell — same web UI, plus tray/dock/notifications |

- **Setup:** See [SETUP.md](SETUP.md) for prerequisites, installation, and configuration
- **Contributing:** See [CONTRIBUTING.md](CONTRIBUTING.md) for development setup and PR guidelines
- **Testing:** See [TESTING.md](TESTING.md) for feature coverage and known issues
- **Man pages:** `docs/man/ocode*.1`

---

## Releases

Pre-built binaries and installers are available in the [Releases folder](https://drive.google.com/drive/folders/168zPGETI9ofdENAOO9k9Z3XKAGOyylzC?usp=sharing) on Google Drive.

---

## Features

### 💬 Chat & Agent Loop

| Feature | Detail |
|---------|--------|
| **Multi-Provider LLM** | OpenAI, Anthropic (Claude thinking / extended thinking + prompt caching), Google Gemini, Z.AI (GLM), Alibaba (Qwen), GitHub Copilot, Novita AI, Ollama Cloud, OpenRouter, OrcaRouter, AIHubMix, Zhipu, DeepSeek (opencode-go route), Minimax, TypeSafe AI (Jev — decision-only, permission judge) |
| **Live Model Resolution** | OpenRouter and Novita AI models are resolved from each provider's live API at startup (30s TTL cache, graceful fallback to the static registry) so context sizes, pricing, and vision support are accurate for models absent from or renamed in models.dev (e.g. `openrouter/tencent/hy3:free`) |
| **Model Display Names** | `agent.ModelDisplayName` surfaces models.dev `name`; TUI picker shows `id — Name`, web `/api/models` exposes `display_name` |
| **Reasoning Effort** | Toggle thinking budget on Claude models via `Alt+T` (off/low/med/high/xhigh/max) or `/effort`; per-turn effort via `ocode run --effort` |
| **Prompt Caching** | Anthropic `cache_control` markers on system messages and large tool results; OpenAI server-side caching. Tools → system → messages prefix order is cache-stable. |
| **Context-Aware Compaction** | Ratio-triggered automatic summarization with custom model support, anchor-update across multiple compactions, `safeCut` invariant, `max_summary_input_tokens` batching, a separate first-token timeout, and a 30-minute overall safety cap |
| **Custom Compaction / Recap Models** | Offload summarization to a cheap/fast model while chatting on a powerful one — `compact.summary_provider/model` and `recap` model in `ocodeconfig.json`; `/recap` to drive manually |
| **Session Title Generation** | LLM-generated titles with race guard; `/title` to set/reset |
| **Async Sub-Agent Runs** | Launch background agents with transcript capture, process registry, detail-view drill-in, and a DAG scheduler (`id` / `depends_on`) that streams predecessor output into dependents |
| **Task Contracts** | Optional `expected_output` per `task` dispatch — small-model verifier checks shape and retries once in place |
| **Slash Command Queue** | Commands entered while streaming/compacting are queued and drained automatically — only instant UI commands bypass (see [Slash Commands](#-slash-commands)) |
| **Persistent Todo Plans** | `todowrite` / `todoread` / `todo_update` backed by `.ocode/todo/<session>.md` (revision + flock, snapshot-captured, re-anchored every turn) |
| **In-Chat Find Bar** | `Ctrl+F` / `/search` / `/find` on the chat tab — server-side over the **whole transcript**, not just the loaded window ("N total, M in view"), with prefix backfill when jumping to an older match |
| **Jump Between Your Prompts** | `Alt+↑` / `Alt+↓` (TUI and web/desktop) step between the user messages of one chat session with a `msg N/M` readout; counts the whole transcript, not the loaded window, and clamps at the ends instead of wrapping. Distinct from the composer's plain `↑`/`↓` prompt-history recall |
| **Auto-Continue** | `/autocontinue` auto-resumes a turn cut off by `/max-step` (optionally judged by a small model); persists across TUI and web turns |
| **Interrupted-Turn Notice** | A turn cut off after an answered ask surfaces a Continue action in the transcript |
| **Chat Display Controls** | Web/desktop Settings → Chat display offers Full, Balanced, and Quiet presets plus per-category expand/collapse overrides; display changes never alter the transcript or model context |
| **Deferred Message Restore** | Web/desktop **Restore to input** arms a durable, single-use rewind and keeps history unchanged until the edited draft is sent; the pending draft survives reload and can be cancelled safely |
| **Last Dispatched Model** | The web/desktop status bar shows the model resolved for the most recent backend-accepted turn, independent of the sidebar's currently selected model |
| **Hidden Question Recovery** | X/Escape hide a pending question locally without cancelling it; the transcript's **Open question** action reopens the same request |
| **List Dialog Keyboard Navigation** | Custom model/session/directory/question/settings popups support Up/Down, Home/End, Enter, and explicit multi-select Space with real focus and no wrapping |

### 🔧 Tool System — 40 Built-ins

| Tool | Description |
|------|-------------|
| `read`, `write`, `edit`, `delete` | Full file I/O with path confinement and permissions |
| `replace_lines`, `multiedit`, `multi_file_edit`, `apply_patch` | Line-range, multi-edit, multi-file, and structured diff patching |
| `undo_file_change` | Roll back any `write`/`edit`/`multiedit`/`multi_file_edit`/`replace_lines`/`delete` by `tool_call_id` (10-step window; refuses if a newer same-file write would conflict). Backed by `internal/snapshot`. |
| `bash` | Shell execution with background support, circular output buffer (256KB), `Ctrl+B` foreground→background, **live streaming** of combined stdout/stderr into the transcript |
| `bash_output`, `kill_shell`, `list_processes` | Inspect / kill / list background shells |
| `grep`, `glob`, `list`, `repo_overview`, `repo_clone` | Search, file glob, directory listing, repository analysis & cloning |
| `rgrep` | Ripgrep-backed search (registered when `rg` is on PATH): honors .gitignore/.ignore at every depth even outside git repos, searches hidden files, hard-excludes .git/node_modules. `grep` runs through the same engine when `rg` is available; the in-process walk is the fallback. `rg` is looked up once per app start |
| `lsp`, `lsp_diagnostics`, `ast`, `ast_grep`, `format` | Go-to-definition / hover / symbol search / diagnostics; semantic `ast` (auto-enabled when any LSP server is on PATH); structural `ast_grep` (opt-in `plugins.ast`); formatter dispatch |
| `agent` / `task` | Delegate work to sub-agents with permission isolation, DAG deps, and contract verification |
| `websearch`, `webfetch` | Web search and page fetching via DuckDuckGo; PDF responses are returned as extracted text |
| `github_pr`, `github_issue`, `github_workflow` | GitHub PR / issue / workflow inspection |
| `ocr` | Extract text from images (openai-compat, LM Studio native chat, or paddle); reuses stored `auth.json` creds |
| `imagegen` | Generate images via configured provider (Gemini Nano Banana, OpenAI, Novita, DeepInfra) |
| `videogen` | Generate short videos (3–15 s, native audio) with Gemini Omni Flash; `/video` configures model, aspect ratio, resolution and output path |
| `audiogen` | Generate speech WAV files with Gemini TTS, single- or multi-speaker; `/audio` configures model, voice and output path |
| `computer` | Opt-in host desktop screenshots and input actions; enable with `/computer enable` (takes effect in new sessions) |
| `browser` | Drive the embedded Chrome tabs of sessions served by an ocode server that starts the embedded browser (desktop, `ocode serve`, the TUI's `/rc` server): list, screenshot, read, click, fill, pick, fill-form, upload, wait, console, network. Mutating actions ask. The TUI's own chat agent does not get it |
| `cron` | Manage scheduled jobs from the agent (create/list/remove) |
| `plan_enter`, `plan_exit` | Structured planning phase (creates `plan.md`) |
| `todowrite`, `todoread`, `todo_update` | Persistent todo list (see above) |
| `skill`, `load_skill` | Load skill definitions on demand (alias pair) |
| `question` | Interactive user prompts with selectable options (TUI + web bridge) |
| `skill` + `load_skill` + plugin `CustomTool` | Plugins can contribute additional tools from a `tools/` directory |

Tool permissions are enforced per-tool and per bash-prefix (two-word granularity, e.g. `git push` allowed while `git push --force` always asks). See [Permissions](#-permissions-system).

### Git Integration

Full git capability built into the TUI — no context-switching to a separate tool:

| Feature | Shortcut |
|---------|----------|
| **Status & Diff** | Real-time diff with line numbers and soft-wrap |
| **Stage / Unstage / Discard** | `Ctrl+S` / `Ctrl+U` / `Ctrl+D` |
| **AI Commit Messages** | `Ctrl+G` auto-generates from staged changes using the small model, falling back to the main model (configurable `commit_msg_model`) |
| **Push / Pull / Fetch** | `Ctrl+O` / `Ctrl+P` / `Ctrl+G` |
| **Branch Management** | Create, delete, checkout branches |
| **Stash Operations** | Stash, apply, list stashes; the web Git tab adds per-file/multi-file stash, per-file restore, and delete |
| **AI Code Review** | `/review` reviews working directory, files, commits, branches, or GitHub PRs |

Web parity: the **Git** tab (`GET /api/git/*`) renders the same diff with file status,
provides Fetch, Pull, Push, and confirmed destructive actions, and its commit box
has the same AI message generator (✦ button → `POST /api/git/commit-message`, small
model with main-model fallback). Force push uses
`--force-with-lease`; the explicit **Reset to remote** action fetches and hard-resets
to the current branch's upstream. Status also reports conflicted paths and halted
Git operations separately from ordinary staged/unstaged changes, so badges and
resolution actions do not double-count a conflicted file. The authenticated
`POST /api/git/conflict/resolve` and `POST /api/git/operation` endpoints support
local and SSH/WSL projects, re-check the active operation before running Git,
and share the same action policy across transports. Remote path-safety checks
return a clear `400` for shell-metacharacter names; remote UI conflict and
operation panels remain a later phase. Local projects can also resolve a
conflicted file one block at a time (`GET|POST /api/git/conflict/chunks`): the
Git tab's **Blocks** toggle keeps ours, theirs or both for each block, and the
file is staged after its last block. Remote projects answer `501` for that
endpoint for now.

### 📁 File Browser

A full-featured tree-based file explorer with:

- **Tree navigation** with vertical scrollbar and scrollbar drag support
- **Preview panel** with syntax-highlighted content (progressive, binary-detected — routes to system opener)
- **Inline vim-style editor** (`i` insert, `:w`, `:q`, `:wq`) and external editor (tmux-split / tmux-window / plain exec via `/editor` + `/editor-mode`)
- **Content search** across files with incremental streaming results (`Ctrl+F`):
  Tab/Shift+Tab focuses the query, extension, match, case, whole-word, and
  ignored-file controls; Space/Left/Right toggles options; matching defaults to
  case-insensitive literal substrings and also supports regular expressions,
  case-sensitive matching, and whole-word matching. `Enter` runs the search or
  opens the selected result, `Esc` returns to the file browser, and
  `Ctrl+N`/`Ctrl+P` move through results. By default, hidden files, common
  ignored directories (`node_modules`, `vendor`, `target`, and `.history`),
  and paths matched by the root `.gitignore` or `.ignore` are excluded;
  `Ctrl+L` toggles searching those files back in
- **Fuzzy file finder** overlay with `Ctrl+G`
- **In-file search** with highlighted matches and `n`/`N` jumping
- **Hidden files toggle** (`Ctrl+H`) — hidden entries visually dimmed
- **Multi-select delete** with depth-sorted ordering (children before parents)
- **Double-click directory** opens in OS file explorer
- **Rename overwrite confirmation** — double-enter to confirm

Web parity: **Files** top tab (`GET /api/files/tree`, Monaco editor via `GET /api/files/content`, `PUT /api/files/content`, undo/redo).

### 🔄 Changes Tab (Per-Session)

- Lists **every file the current session touched** (main agent + sub-agents), derived from the snapshot store — not `git status`.
- Per-file unified diffs and **file-level or block-level undo**.
- TUI: `internal/tui/changes_model.go` + `internal/snapshot.Store`; Web: `ChangesPanel` via `GET /api/changes` + `POST /api/changes/undo-*`.

### 🎨 Theme System

- **Built-in themes:** Tokyo Night, Tokyo Night Storm, Catppuccin Mocha, LCARS (Star Trek-inspired), Pip-Boy (Vault Boy ASCII)
- **JSON theme loading** — drop custom themes on disk, no recompilation needed
- **Live theme preview** in the picker as you type
- **Theme sync endpoint** — Web UI maps theme colors to CSS variables (`GET /api/themes`, `GET /api/theme`)
- **`/theme`** / **`/themes`** command to switch instantly; `web/src` respects the same tokens

### ⚙️ Settings

The web/desktop **Settings** overlay is a single surface for nearly everything,
organized into 30+ groups: Backend, Browser, Passwords, Speech playback,
Connectors, Profiles, Profile Debug, Model Defaults & Recap, Commit Message,
Compact, Speech Summary, Chat display, Quick actions, Advisor, Permissions,
System Permissions, Security & Redaction, Terminal, Logs, OCR, Computer Use,
Discovery, TUI, Editor Mode, Image Generation, Paths & Uploads, Limits, Features,
Auto Share, Plugins & Local Models, Theme, MCP Servers, and Model Selection State.
Changes persist to `ocodeconfig.json` and apply live.

### 🧩 MCP Client

- **Local + Remote MCP servers** with full lifecycle management
- **Streamable HTTP transport** (`type: "http"`) with the MCP initialize handshake, session id and SSE-or-JSON responses, alongside the legacy POST/SSE remote servers
- **OAuth support** for remote server authentication (`/mcp-auth`). **ElevenLabs** is a one-click preset in Settings → MCP Servers (`POST /api/mcp/elevenlabs/connect`): it installs the server entry, starts the browser sign-in and reloads the tool set. ElevenLabs accepts OAuth only (an API key is rejected) and uses a Client ID Metadata Document from this repo as its OAuth client id
- **CLI:** `/mcp list`, `/mcp enable`, `/mcp disable`, `/mcp-auth`; headless `ocode mcp [add|list|ls|auth]`
- **Configurable timeouts** per server (`mcp` in `ocodeconfig.json` / `opencode.json`)

### 🪢 Plugin System

See **[docs/plugins.md](docs/plugins.md)** for the complete reference.

- **Provider plugin interface** for custom model backends (e.g. `internal/plugin/codex`, `grok`)
- **Plugin registry** with `list`, `install`, `update`, `remove`, `enable`, `disable`, `sync` operations (`/plugin`); Git-based (no marketplace)
- **Custom command loader** — plugins can register new slash commands from Markdown files (`internal/commands`)
- **Custom tools** — plugins can provide executable tools in a `tools/` directory
- **LLM instructions** — plugins inject context into the system prompt
- **MCP auto-registration** — plugins can register and unregister MCP servers on install/remove
- **Bundled plugins** under `.opencode/plugins` (embedded in the binary via `go:embed`)
- **Claude Code plugins** — `.claude-plugin/plugin.json` plugins install and load as-is, and plugins Claude Code installed are picked up too (an ocode plugin of the same name wins; ocode's enable/disable never touches Claude Code). See [docs/plugins.md](docs/plugins.md#claude-code-plugins)

### 🎯 Skills

- **On-demand skill loading** — skills are lightweight `SKILL.md` definitions loaded when relevant; backed by a retrieval corpus (discovery). Cold first turns keep the MCP surface name-only while the corpus warms, and `discover_more` applies the same relevance judge before attaching tools.
- **Skill search paths** (first match wins on directory name, so a name duplicated across roots resolves to the earliest): `~/.config/opencode/skills` → `~/.agents/skills` → `~/.claude/skills` → `<project>/.opencode/skills` → `<project>/.claude/skills` → `<project>/skills` → bundled. Each root is also scanned at `<root>/kaizen/` for per-model tuned skills. `~/.config/opencode/skills` is the installer's write target, so it wins over a same-named skill in the other roots; entries that are symlinks (e.g. into `~/.agents/skills`) resolve normally.
- **`/skills`** to browse and activate; **`/learn`** to list project-root skills and guide skill creation/update
- **Skill-as-command** — any installed skill is also available directly as a slash command: `/<skill-name>` (e.g. `/agent-browser`, `/pdf`) loads its `SKILL.md` as the run prompt (extra words become context)
- **`/discover`** — toggle retrieval-based skill/MCP discovery, pick the query-embedding model, manage ignored paths
- **Discovery corpus** — markdown docs + skills indexed via small-model summaries (cached at `.ocode/md-summaries.json`); names-index is system-cached, full content is volatile tail
- **Discovery API:** `GET/PUT /api/config/ocode/discovery` + `GET /api/skills` + `GET /api/commands`
- **Bundled skill library** — ~60+ bundled skills covering Google Workspace (`gws-*`), PDF tooling, context compression (`compress`, `caveman*`), browser automation (`agent-browser`, `htrcli`), web QA/testing (`webapp-qa`, `webapp-testing`), metrics-driven test pruning (`test-suite-cleanup`), framework migration (`nextjs-to-tanstack`), and skill authoring (`skill-creator`). `/plugin install @tanstack/intent` fetches the latest TanStack Intent skills from npm and lets you pick which to install into `~/.claude/skills`
- **Skill installer** with status detection (`/plugin`, `skill` tool)

### 🧠 LSP Integration

- **Eager server warm-up** — language servers start at app init based on project file extensions
- **Two-phase lifecycle** (`starting` → `ready`) with sidebar status display (`/lsp`, `GET /api/lsp/statuses`)
- **Go-to-definition**, hover documentation, symbol search, diagnostics (`lsp` + `lsp_diagnostics` + `ast` tools)
- **Shared LSP broker** (`internal/lsp/broker`) — authenticated loopback TCP, bounded framing, multiplexed RPC, optional multi-client sharing (gated)
- **Install hints** — actionable instructions when LSP binary is missing
- **Sidebar telemetry** and debug log entries for LSP events

### 🔐 Permissions System

| Mode | Behavior |
|------|----------|
| **Normal** | Follow tool & bash-prefix rules; project-confined writes auto-allowed; delete, shell, network, delegation ask |
| **YOLO** | Allow permission-gated tools without prompting (respecting hard safety blocks); `ocode --yolo` / `/yolo` |
| **Locked** | Read/search-only — no mutations |
| **Sandbox** | Shell runs without prompts, but the OS write-wall confines writes to the workspace + allowed dirs; touching secrets (`auth.json`, `~/.ssh`, `.env`) or config still asks. Network stays open — write protection, not full containment. Toggle with `/sandbox` or the web sidebar mode pill |

- **Per-session + persisted default:** the live mode applies to one chat session (stored in its metadata, surviving resume/restart) and never leaks across chats/projects; the mode a brand-new session starts in is `ocodeconfig.json` → `permissions.mode`, which also accepts `sandbox`.

- **Per-tool rules:** `allow` / `ask` / `deny` for every tool
- **Bash prefix rules:** Granular two-word subcommand control (e.g. `git push` allowed, `git push --force` always asks); managed via `/ban` (deny list) and `/permissions`
- **Path scope confinement** with tilde expansion and temp-directory auto-allow; project-scoped `extra_allowed_paths` in `.ocode/settings.json`
- **LLM auto-permission** — configure a fast model to handle allow/deny decisions autonomously (`permissions.auto_permission_model`)
- **Advisor module** — catches risky operations with configurable strictness and `advisor.checkpoints` (`["done"]` by default)
- **`/permissions`** to view/set rules interactively; **`/ban`** is a shortcut for the bash deny list (supports multi-word prefixes, `list`/`add`/`remove`/`clear` with confirmation)
- **Web parity:** `PermissionsForm` + `PermissionDialog` + `POST /api/permissions/resolve` + `POST /api/rc/permission/resolve`

### 🖱️ TUI Mouse Support

- **Clickable chrome** — tabs, sidebar buttons, file tree, menus
- **In-app text selection** — click-drag to select content, auto-copies to clipboard (`selection.go` + `clipboard.WriteAll`)
- **Hover effects** — underline-on-hover for clickable paths and UI elements (`MouseModeAllMotion`)
- **Scrollbar click + drag** — mouse-driven scrolling on all scrollable surfaces
- **Clickable file paths & URLs** — file-path tokens open in `$EDITOR`; URLs show a Y/N confirmation dialog before opening (`url_dialog.go`)
- **Clickable status/activity rows** clamped to one line so long content can't warp the layout

### 🖥️ Web UI

A React + shadcn/ui + Tailwind SPA that mirrors the TUI experience, served by the same Go binary (`internal/server` + `web/` embed). All state streams over SSE (`GET /api/events` with 20s `: ping` keepalive, multiproject tagged bus).

| Surface | What it does | Key files / API |
|---------|--------------|-----------------|
| **Chat** | Streaming agent responses with markdown, syntax highlighting, code blocks, tool-call cards, thinking blocks, todo plan, clickable paths/URLs | `ChatPanel`, `MessageBubble`, `TurnParts`; `POST /api/chat`, `POST /api/sessions/{id}/message`, `GET /api/chat/stream` |
| **Sessions & Tabs** | Session list/creation/resume, per-session sub-tabs (chat/agents), open-session bar, tab hierarchy, pagination & delete & share | `SessionSubTabs`, `OpenSessionBar`, `SessionTabSync`; `GET /api/sessions`, `GET /api/sessions/{id}/state`, `POST /api/sessions/{id}/compact` |
| **File Browser** | Tree + Monaco editor (uncontrolled, `defaultValue` + `lastEmittedRef`), preview, open/save/undo/redo | `FileTree`, `FileEditor`, `EditorTabBar`; `GET /api/files/tree`, `GET/PUT /api/files/content` |
| **Changes** | Per-session diff list with file/block undo | `ChangesPanel`; `GET /api/changes`, `POST /api/changes/undo-*` |
| **Git** | Repo-wide status & diff | `GitPanel`; `GET /api/git/*` |
| **Terminal** | xterm.js tabs over WebSocket, process list, scrollback, font/shell config | `TerminalTabs`, `TerminalPanel`; `GET /api/terminal/ws`, `GET /api/terminal/processes` |
| **Cron / Scheduler** | Scheduled jobs management (list/create/remove, outbox, targets) | `CronPanel`; `GET/POST /api/cron/*` |
| **Assets / Uploads** | Drag-and-drop uploads, upload dir, image preview | `AssetsPanel`; `POST /api/uploads`, `/api/files/open` |
| **Agents** | Parallel agent monitoring, runs stream | `AgentsPanel`; `GET /api/agents/runs/stream` |
| **Logs** | SSE-backed live log streaming with reconnection, retention cap, background buffering toggle | `LogPanel`, `LogsForm`; `GET /api/logs/stream`, `GET /api/logs` |
| **Settings** | 30+ section settings overlay (backend, browser, passwords, speech, connectors, profiles, compact, permissions, security, terminal, logs, OCR, discovery, TUI, editor, paths, features, limits, imagegen, videogen, audiogen, plugins, themes, MCP, …) | `SettingsPanel`; `GET/PUT /api/config/ocode/*`, `/api/config/*` |
| **Model Selection** | Model dialog with main/small/advisor tabs, display names | `ModelDialog`; `GET /api/models` |
| **Permissions / Questions** | Interactive allow/deny + question prompts, server-bridged | `PermissionDialog`, `QuestionDialog`; `POST /api/permissions`, `/api/questions` |
| **Remote Control** | `/rc` mirrors a TUI session to the browser in real time (multiproject event bus) | `POST /api/rc/*`, `GET /api/events` |
| **Slash Commands** | Autocomplete popup with keyboard nav, merges `GET /api/commands` + `GET /api/skills` | `ChatInput`, `CommandPalette` |
| **Live Status** | Real-time model, context, LSP, spending, modified files | `StatusPanel`, `CoworkSidebar`; `GET /api/tui-status`, `/api/spending` |
| **Web Shell** | `!` prefix runs local shell commands inline with live stdout/stderr streaming | `POST /api/shell` |
| **Theming** | CSS variables auto-mapped from TUI theme | `GET /api/themes`, `GET /api/theme` |
| **Composer** | Quick-actions strip (compact / continue / recap), ↑/↓ input history, auto-growing draft, per-turn Retry | `ChatInput`, `useChat`; `POST /api/sessions/{id}/message` |
| **Preview pane** | Sidebar preview for PDF (zoom / pan / find), DOCX, PPTX, Mermaid, images, text; live-refreshes and tail-follows AI edits; scoped to the chat sub-tab | `PreviewHost`, `PdfViewer`; `GET /api/files/content` |
| **Ask dialogs** | Permission / question prompts show the assistant message (and thinking) that led to the ask; bounded to the viewport | `PermissionDialog`, `QuestionDialog`, `AskContextPreview` |
| **Project list** | Per-project git changed-file count badge plus attention counts (streaming / stalled) | `ProjectSidebar` |
| **Cross-process sync** | Transcripts converge across ocode processes (desktop + dev server + TUI) via a 15s revision poll | `useSessionRevisionSync`; `GET /api/sessions/{id}/state` |
| **Mobile / Responsive** | Below `lg` (<1024px — phones *and* tablets) the tab bar collapses to a dropdown showing the active session; overlay sidebar with backdrop below 768px; narrow project rows wrap their status badges; action buttons stay right-aligned | `UnifiedTabBar`, `App.tsx` |

### 🌍 Remote Projects (SSH & WSL)

Work on a machine you're not sitting at. Add a remote host from the project
sidebar (or `ocode remote add …`) and the agent runs **on the host** — not in a
container, not on your laptop — while every surface you already use proxies over
the wire.

- **One-click connect, automatic provisioning.** The first connection uploads a
  version-matched CLI to `~/.ocode/bin/<version>/ocode`, activates it, and
  verifies `--version` before launch. No Go toolchain, no source checkout, no
  manual download on the host.
- **Self-updating remote binaries.** Remote installs are version-scoped: when
  you upgrade the desktop app, the next connect automatically uploads the new
  version and activates it. Stale version directories are garbage-collected (the
  two newest are kept), so the host never accumulates binaries.
- **WSL.** On Windows, a target can be a WSL distro (default or named) and runs
  through `wsl.exe` over the same provisioning path — the Linux CLI variant is
  uploaded automatically.
- **Full parity over the wire.** Chat, files, git, terminals, cron, and the web
  UI all work on a remote project. The remote auth token never reaches the
  browser; the proxy re-mints it per request.
- **Security by construction.** `BatchMode=yes` fail-fast ssh (no invisible
  password/passphrase prompts), a `--` separator plus leading-`-` rejection
  against option injection, a per-connection exec-slot pool, and a project trust
  boundary that keeps a remote path out of any local allowlist.
- **Profile & credential routing.** The desktop's active profile is honored on
  the host, so a remote project uses the same provider credentials as local.

### 🌐 Embedded Browser

A real browser surface inside the web/desktop UI — not a link that opens your
external browser.

- **Two modes.** **Local** serves pages in an isolated browse-origin iframe (the
  right target for private/loopback hosts); **chrome** drives your real Chrome
  over CDP, with a `capture.js` hook that rewrites asset URLs so SPAs and
  lazy-loaded chunks load correctly.
- **Full chrome.** Tabs, an address bar, a dev console, a screencast viewport,
  and new-tab events for `Cmd/Ctrl+click` / `window.open`. Navigation and title
  events are server-authoritative (a page can't spoof its own URL).
- **Password vault.** An `internal/vault` credential store with per-surface
  unlock grants and autofill in both local and Chrome modes, managed from
  Settings → Passwords.
- **HTR automation.** Drive Chrome/Firefox tabs — click, fill, type, select,
  extract text, screenshot, accessibility snapshots — through the shared HTR
  daemon and the bundled `htrcli` skill.

### 🔊 Text-to-Speech & Speech Summary

Hear assistant replies instead of reading them. A **Speech** toolbar speaks the
current message with a client-side FIFO queue and a now-playing
`project · session` label.

- **Engines.** **Browser Native** (default — no install, uses the OS voice) plus
  local engines: **Kokoro**, **Piper**, **Paradee**, and **Melo**, with per-model voice
  overrides.
- **Speech summary.** An optional small model rewrites a reply into 2–5 plain
  spoken sentences — no code, diffs, stack traces, paths, or URLs — before
  synthesis. Short plain-prose replies skip the model entirely, and a summariser
  failure is fail-open (the original text is spoken).
- **Settings.** Settings → **Speech playback** picks engine and voice;
  Settings → **Speech Summary** configures the summariser model.

### 🧩 Superpowers Plugin (built in)

ocode ships a customized [Superpowers](https://github.com/u007/superpowers)
plugin that gives agent work a disciplined shape: **brainstorm → write a plan →
execute with TDD → verify before completion → review the change set**. It
composes with the plugin registry and the bundled skill library, and every skill
is also available as a slash command.

### 🧠 Project Context & Memory

- **Automatic context loading.** At session start ocode loads `CLAUDE.md`
  (priority) or `AGENTS.md`, plus `OCODE.md`, `.cursorrules`, and
  `.opencode/rules/*.md` from the project root — no setup, no `/init` required.
  Subdirectory `CLAUDE.md` / `AGENTS.md` files are lazy-loaded per directory as
  the agent touches them.
- **Model-specific instructions.** `{MODEL}.OCODE.md` files (e.g.
  `deepseek-v4-flash.OCODE.md`) are loaded for the active model, with bundled
  fallbacks baked into the binary so every build ships its own model guidance.
- **Layered memory** (`/mem`). User / project / global scopes with an injection
  toggle; the most specific scope wins.
- **OKF knowledge bundle** (`/docs`). A curated `docs/` bundle with a
  `knowledge_lookup` tool backed by the `context` subagent — the bundle is never
  injected into the system prompt. Assign a dedicated **context model**
  (`/context-model`) to the context/doc-sync agent.

### 📊 Pulse Dashboard & Auto-Share

- **Pulse** (`Cmd+J`) — a cross-project dashboard of live activity. Click a card
  to jump straight into that session; toggling back restores what you were on.
- **Auto-share** — publish the instance over your Tailnet (tailscale funnel) at
  boot or on demand, so you can open the UI from a phone or another machine.
  Exposure is tailnet-only; reading the setting never publishes anything.

### ✨ Also worth knowing

- **Quick actions** — configurable composer chips (compact / continue / recap /
  custom) persisted in the `quick_actions` config.
- **Connectors** — manage the base provider credential store from Settings →
  Connectors; per-profile overlays stay a separate file.
- **Chat display verbosity** — Full / Balanced / Quiet presets with per-category
  overrides; presentation-only and never touches the transcript.
- **Session re-keying** (`/reset-id`) — a fresh session id for the same
  transcript, defeating provider session-id cache/routing grouping.
- **Cross-process sync** — transcripts converge across ocode processes (desktop
  + dev server + TUI) via a revision poll.
- **Mobile / responsive** — the tab bar collapses to a dropdown below `lg`
  (phones and tablets); the sidebar becomes an overlay below 768px.

### 📚 Knowledge Bundle (`/docs` — OKF v0.1)

An optional **OKF (Open Knowledge Format)** knowledge bundle at `docs/` that the agent curates automatically. When active, the agent gains a `knowledge_lookup` tool (backed by the `context` sub-agent) for semantic retrieval; the bundle is never injected into the system prompt.

| Command | Purpose |
|---------|---------|
| `/docs on` / `/docs off` | Toggle the knowledge system flag |
| `/docs init` | Create bundle marker (`docs/index.md` + `docs/log.md`) + dispatch the `context` subagent to classify existing docs and document the code's existing features (a re-run skips covered features and classified docs) |
| `/docs status` | Show bundle presence, doc counts, last log entry |
| `/docs update [focus]` | Force a maintenance pass (scan for staleness, duplicates) |
| `/docs cleanup [--yes]` | Dispatch the `context` subagent to audit for stale/duplicate/orphan docs and deprecate them; `--yes` then deletes the deprecated files |

Knowledge curation happens via the dedicated `context` subagent (the sole automated writer), which verifies doc claims against code before writing and deprecates rather than deletes. The main agent never gains `doc_write` or `doc_deprecate` tools. Docs: `docs/knowledge-bundle.md`, `docs/log.md`.

### 🗓️ Scheduled Jobs / Cron

Persistent, disk-backed cron engine + headless agent dispatcher. Jobs fire in the **long-lived host** (`ocode serve` / `ocode web` / desktop), not in the TUI.

- Create cron or one-shot jobs that run a prompt as a headless agent; results land in the outbox.
- TUI: `/cron [list|describe <id>|remove <id>|add <kind> <args> <message...>]`
- Web: **Cron** top tab (`CronPanel`, `CronJobDialog`, `CronOutboxPanel`, `CronTargetsPanel`) via `GET/POST /api/cron/*`
- Agent tool: `cron` (create/list/remove from within a turn)
- Storage: `scheduler.DefaultStorePath` (project-scoped); runner is `internal/server/scheduler_runner.go` / `internal/desktop/scheduler.go`
- Docs: `docs/scheduled-jobs.md`

### 🪟 Desktop App

A native desktop shell (`cmd/ocode-desktop`) that opens the same web UI in a Wails v3 window over an **in-process server** — no separate `ocode serve` step. The server binds `127.0.0.1` on a random port with a fresh per-launch auth token; all app logic stays behind the same HTTP/SSE API the browser uses.

**Native extras:**

- **System tray** — Show / Quit (`internal/desktop` + `cmd/ocode-desktop/native.go`)
- **Dock badge** with the running-agent count (macOS/Windows; Linux has no badge)
- **Finished/failed-run notifications** when the window is unfocused (clicking one focuses the window) — driven by `internal/desktop/watch.go` poll-and-diff watcher keyed by session+run
- **Custom app menu** — `Cmd+Q` gets a native "Quit ocode?" confirmation, while `Cmd+W` is deliberately left unbound so it falls through to the webview and closes the active session tab instead of quitting
- **Native error dialog** if the in-process server fails to boot (stderr is invisible from a Finder-launched `.app`)
- **Finder/Dock launch anchoring** — working directory anchored to `$HOME` instead of `/`, and that project's `opencode.json` is reloaded so provider overrides and file trees resolve correctly
- **Cron host** — scheduled jobs run inside the long-lived desktop host (`internal/desktop/scheduler.go`); manage them from the web UI's Cron panel
- **Embedded assets** — the React SPA (`web.FS()`), bundled skills, bundled plugin manifests, and bundled model configs are embedded via `go:embed` so the desktop binary is self-contained
- **Dev hot-reload** — set `OCODE_DESKTOP_DEV_URL` to your Vite dev server; the API still runs in-process and its address + token are logged on startup for the Vite `/api` proxy
- **Window lifecycle** — Wails v3 `application` + `dock` + `notifications`; `StartServer` (`internal/desktop/boot.go`) picks a sticky random loopback port, mints a 16-byte hex token, and exposes `Handle{URL,Token,Srv}`

```bash
make desktop        # build bin/ocode-desktop (requires cgo + platform SDK)
make desktop-app    # macOS: bundle bin/ocode.app via scripts/bundle-macos.sh
```

`make desktop-app` also cross-compiles the CLI for Linux and macOS, each in
amd64 and arm64 variants, and ships them in
`Contents/Resources/remote-binaries/<version>/`. SSH provisioning automatically
selects the target's bundled CLI and uploads it to `~/.ocode/bin/<version>/ocode`;
WSL uses the Linux variant through the same provisioning path. Connecting does
not require Go, a source checkout, or a binary download. Binaries are built from
the same source version as the app, and the uploaded CLI's `--version` is checked
before launch. This increases app size and desktop-app build time.

For bare desktop binaries, `make desktop-remote-binaries` prepares the sibling
`bin/remote-binaries/<version>/` directory; ship it alongside `ocode-desktop`.
Without a bundled artifact, provisioning can still compile from an ocode source
checkout with Go installed. The desktop GUI itself is never uploaded as a CLI.

Platform prerequisites: macOS — Xcode Command Line Tools; Linux — `libgtk-4-dev`, `libwebkitgtk-6.0-dev` (the `-tags gtk3` fallback needs `libgtk-3-dev`, `libwebkit2gtk-4.1-dev`; no dock badge on Linux); Windows — WebView2 runtime (bootstrapped by Wails). Pinned to `github.com/wailsapp/wails/v3 v3.1.0`.

The macOS bundle is unsigned (Gatekeeper prompts on other machines); signing/installers are tracked in `TODO.md`.

### 🔌 IDE & Editor Integrations

- **VS Code `/ide`** — lock discovery, WebSocket + MCP client, selection/open-editor/mention streaming, auto-attach; sidebar chip shows connection state; toggle via `/ide [claude|off|status]`
- **Zed / ACP (`ocode acp`)** — Agent Client Protocol server over stdio so ocode appears in Zed's agent panel alongside Claude Code / Codex; spec at `docs/acp-zed-spec.md`, guide at `docs/zed.md`
- **External editor** — `/editor [command]` + `/editor-mode [external|tmux-split|tmux-window]`; web Monaco editor with `cursorSmoothCaretAnimation:off` and external-sync guard

### 🤖 Telegram Bot (Optional)

Headless Telegram bridge (`docs/telegram-bot.md`) — run ocode as a Telegram bot that responds to messages via the same agent loop. Configure via env / `ocodeconfig.json`.

### 🎮 Slash Commands — Complete Reference

Type `/` in the chat input to open the palette. Commands execute inline or via `ocode run -command <name>`. Custom plugin commands and skill-as-command entries are merged in automatically.

| Command | Aliases | Purpose |
|---------|---------|---------|
| `/model` | `/models`, `/m` | List and switch LLM provider/model with fuzzy search |
| `/advisor` | | Set the advisor model for strategic guidance; `advisor.checkpoints` config (default `["done"]`, set `[]` to disable) lets the `advisor_gate` judge decide whether a review runs at the end of a turn and before a git commit executes. A checkpoint shows as a transcript line while it runs, and Escape cancels it |
| `/agents` | | Show active/queued subagents and the concurrency limit, or set it with `/agents limit <n>` (0 = unlimited; persisted to `ocodeconfig.json`) |
| `/agent` | | Switch agent definition (`build`, `plan`, `review`, `debug`, `docs`, …) |
| `/compact` | `[focus]` | Manually compact context; optional focus guides summary |
> **Web/Desktop feedback:** When running `/compact` in the web or desktop UI, a status indicator appears above the composer showing queued/running/complete/error state with elapsed time and before/after message counts. Errors persist until dismissed.

| `/recap` | `[model|status|enable|disable]` | Summarize conversation / manage recap model |
| `/context` | | Show context window token budget and system prompt, plus Knowledge Bundle, Memory, and Discovery sections |
| `/review` | `[file|commit|branch|pr]` | AI code review with actionable findings |
| `/standup` | | Bundled skill (`skills/standup`): caveman summary of recent commits + pending changes, with sorted TODOs and missed stubs |
| `/changes` | | Bundled skill (`skills/changes`): analysis of pending diffs, LSP errors, in-progress specs and risks |
| `/session` | `/sessions`, `/resume`, `/s` | List, pick, resume sessions |
| `/connect` | | Show/Set provider API keys |
| `/login` | | Log in and enable encrypted config sync |
| `/logout` | `/sync-logout` | Log out and stop config sync |
| `/new` | `/clear` | Start a fresh session |
| `/reset-id` | | Re-key this chat with a fresh session id (keeps the conversation) — useful when a provider groups cache/routing by session id |
| `/export` | | Save chat as Markdown |
| `/export-claude` | | Append chat to Claude Code JSONL |
| `/share` | | Generate shareable session link |
| `/title` | `[text]` | Set session title (no arg = reset to auto-generate) |
| `/rc` | `/remote-control` | Start/stop web UI to remote-control this session (`/rc off` to stop) |
| `/cd` | `/cwd` | Change the project root to another directory |
| `/add-dir` | `/add-dirs` | Add a directory to extra allowed paths |
| `/paths` | | Show all relevant filesystem paths: root, extra allowed paths, config files, and data directories |
| `/upload` | `/uploads` | Show or set the file upload directory |
| `/search` | `/find` | Find a message by keyword (opens the in-chat find bar) |
| `/btw` | `/by-the-way` | Add a quick aside to the conversation (`/btw <message>`) |
| `/docs` | `/doc-mode` | Manage OKF knowledge bundle (on, off, status, init, update, cleanup) |
| `/doc-sync` | `[session|all]` | Update `AGENTS.md`/rules/skills to reflect current changes (small model) |
| `/mem` | `[on|off|status|update [user|project|global] [focus]]` | Toggle memory context injection, inspect memory files, or update a memory scope |
| `/discover` | `[enable|disable|status|model [name]|ignore [add|remove|clear] [path]]` | Toggle retrieval-based skill/MCP discovery, pick the query-embedding model, manage ignored paths |
| `/orchestrate` | `<goal>` | Run the multi-agent orchestration pipeline on a coding goal (alias for `/orchestrator <goal>`; `ocode orchestrate` is the headless form) |
| `/goal` | `[<condition> \| clear]` | Keep working toward a condition: a judge checks after every turn and resumes until it is met, impossible, or paused. No args shows status; `clear` removes it. See `docs/concepts/goal-condition-loop.md` |
| `/init` | `[focus]` | Analyze project and generate `AGENTS.md` |
| `/learn` | `[focus]` | List project-root skills and guide skill creation/update |
| `/lsp` | `[show|open <path>|errors|all]` | Show current LSP diagnostics and error counts |
| `/undo` | | Revert last file change (snapshot-backed) |
| `/redo` | | Restore last undone change |
| `/ide` | `[claude|off|status]` | Connect to VS Code (Claude Code extension) for live file/selection context |
| `/theme` | `/themes` | List and switch themes (`/themes [name]`); live preview as you type |
| `/permissions` | `[auto-add|auto-remove|mode|auto|model|<tool>]` | View or set tool, bash auto-allow, and LLM auto-permissions |
| `/ban` | `[list|add <cmd...>|remove <cmd...>|clear]` | Manage banned bash command prefixes (multi-word prefixes supported; no prefixes banned by default) |
| `/yolo` | `[on|off|status]` | Toggle YOLO permissions mode |
| `/sandbox` | `[on|off|status]` | Toggle Sandbox permissions mode (OS write-wall confinement; no prompts for shell, secrets/config still ask) |
| `/small-model` | `[model]` | Show or switch the small model (used for lightweight tasks: title, discovery, compaction fallback) |
| `/explorer-model` | `[status|enable|disable|model [name]]` | Show or switch the explorer agent (explore/scout) model; falls back to small, then main |
| `/context-model` | `[status|enable|disable|model [name]]` | Show or switch the context agent (context/doc-sync) model; falls back to small, then main |
| `/github` | `<pr|issue|workflow> [args]` | GitHub PR / issue / workflow commands |
| `/plugin` | `[list|install <url[@ref]>|remove <name>|enable <name>|disable <name>|info <name>|create <name> [desc]|sync [name]|update [name]|confirm|cancel]` | Plugin management |
| `/skills` | | List available skills |
| `/commands` | | List all available commands (built-in + custom + skill-as-command) |
| `/tools` | `[name]` | Detect/install CLI utilities (`fd`, `rg`, `fzf`, `eza`, `bat`, `grep`); bare lists status, with a name installs it. Alias: `/tool` |
| `/fake-agent` | `[name|status]` | Show or switch the harness identity the LLM loop presents (`ocode`, `opencode`, `claude-code`, `cline`, `kilo-code`, `codex`); default `ocode` |
| `/mcp` | `[list|enable <server>|disable <server>]` | List or toggle MCP servers |
| `/mcp-auth` | `<server>` | Authenticate with a remote MCP server via OAuth |
| `/editor` | `[command]` | Choose default external editor |
| `/editor-mode` | `[external|tmux-split|tmux-window]` | Set editor open mode |
| `/sidebar` | | Toggle sidebar |
| `/thinking` | | Toggle visibility of agent thoughts (reasoning blocks) |
| `/effort` | `[off|low|med|high|xhigh|max]` | Show or set the reasoning effort (thinking budget) level |
| `/sound` | `[on|off|test]` | Toggle terminal bell on task completion |
| `/details` | | Toggle tool execution details in the transcript |
| `/max-step` | `/max-steps` `[n]` | Show or set the max tool-call steps before auto-summary |
| `/autocontinue` | | `[on|off|status|model [name]]` — auto-resume a turn cut off by `/max-step` (or judged interrupted by an optional judge model) |
| `/mask` | `[on|off|status|mode [lenient|full]|model [name]|list]` | Secret redaction: toggle, set mode, pick tier-2 local model, or list detected secrets |
| `/secret` | `<init|encrypt|decrypt|rekey> [path]` | Encrypt/decrypt a file or dir, or change the project passphrase |
| `/ocr` | `[status|enable|disable|model [name]]` | OCR status / toggle / model selection (from LM Studio) |
| `/image` | `[status|enable|disable|model [provider/model]]` | Image generation status / toggle / model selection |
| `/video` | `[status|enable|disable|model <id>|aspect 16:9\|9:16|resolution 360p\|720p\|1080p\|4k|timeout <s>]` | Video generation (Gemini Omni Flash) status / toggle / settings |
| `/audio` | `[status|enable|disable|model <id>|voice <name>|timeout <s>]` | Speech generation (Gemini TTS) status / toggle / settings |
| `/computer` | `[status|enable|disable]` | Show computer-use status or enable/disable desktop control for new sessions |
| `/localmodel` | | Manage locally-run chat/completion model instances (e.g. Bonsai 8B 1-bit) that LM Studio can't serve |
| `/localserver` | | Inspect or repair the cached local embed server (llama-server) binary; `fix` reinstalls it |
| `/usage` | `[hour|day|week|month|last-month|last-3-month|all]` | Show LLM token usage summary by model and date range |
| `/cron` | `[list|describe <id>|remove <id>|add <kind> <args> <message...>]` | Manage scheduled jobs (see `docs/scheduled-jobs.md`) |
| `/help` | | Show help for all commands |
| `/exit` | `/quit`, `/q` | Quit the app (always instant, even while streaming) |

> **Queuing note:** `/exit`/`/quit`/`/q` and ~30 local commands (`/model`, `/themes`, `/help`, `/thinking`, `/details`, `/sidebar`, `/context`, `/commands`, `/permissions`, `/yolo`, `/small-model`, `/editor`, `/lsp`, `/usage`, `/share`, `/connect`, `/agent`, `/mcp`, `/advisor`, `/mask`, `/rc`, `/search`, `/find`, `/docs`, `/orchestrate`, `/goal` (status and `clear` only; `/goal <condition>` starts a turn and queues), `/agents status`, `/add-dir`, `/add-dirs`, …) run instantly. Everything else — and any command that mutates persistent state mid-stream (`/doc-sync`, `/agents limit`) — queues behind the current turn and drains via `agentStreamDoneMsg` / `compactFinishedMsg`. `handleCommand` is the single chokepoint; keep it in sync with `CLAUDE.md`.

### 📊 Debug & Observability

- **Debug log panel** — filterable by kind (agent, tool, LSP, git, auth, MCP, plugin); ring cap 500, background buffering toggle + retention cap (web `LogsForm`)
- **Sidebar telemetry** — context window gauge, model info, LSP status, token counts, modified-files list
- **Token usage & costing** — `/usage` with per-model, per-date-range breakdown; `internal/pricing` + `internal/usage` tracks spend across providers; web `GET /api/spending`
- **Session export** — `/export` (Markdown) and `/export-claude` (Claude Code JSONL); `GET /api/sessions/{id}/export*`
- **TUI Output Safety** — `log.SetOutput(debugLogWriter)` while the alt-screen is live; no raw `fmt.Print` over the frame; subprocess output captured via buffer
- **Prompt cache stability** — tools→system→messages prefix order, deterministic tool ordering, sticky discovery set, split stable/volatile tail injection (`[ocode:discovery]` user-role coalesces without busting the system cache)

### 🛠️ Background Processes & Concurrency

- **Foreground → background** — `Ctrl+B` during a running bash tool moves it to the background, freeing the agent to continue
- **256KB circular output buffer** — tail long-running processes without OOM
- **Lifecycle tools** — `bash_output`, `kill_shell`, `list_processes`, `agent_status`, `task_status`, `wait`
- **Sub-agent process registry** — nested run tree with detail-view drill-in; concurrency limit via `/agents limit` + `AgentRunRegistry`
- **In-batch task DAG** — `task(id, depends_on)` builds a wave scheduler that injects predecessor output into dependents; cycle / duplicate-id / unknown-id / background-dep validation
- **Web terminal** — `GET /api/terminal/ws` WebSocket + `GET /api/terminal/processes` with scrollback, font/shell config

---

## CLI Reference

```bash
# TUI
ocode                          # start TUI
ocode -session <id>            # resume specific session
ocode -continue                # resume most recent session
ocode --yolo                   # auto-approve permissions
ocode --permission-mode auto|off
ocode --effort off|low|med|high|xhigh|max

# Server + Web UI
ocode serve [--port 8080] [--open] [--host 127.0.0.1]
ocode web                      # alias for serve --open

# Headless / CI / Cron target
ocode run [prompt...] [flags]
  -prompt, -p <text>           # prompt text
  -model, -m <provider/model>  # model override
  -agent <name>                # agent profile
  -effort <level>              # reasoning effort
  -session, -s <id>            # resume session
  -continue, -c                # continue last session
  -fork                        # fork from last session
  -file, -f <path>             # attach file(s) to message
  -format default|json|summary # output format
  -title <text>                # session title
  -attach <url>                # attach remote serve URL
  -port <n>                    # server port (when attaching)
  -yolo, --dangerously-skip-permissions
  -command <name>              # run a slash command headlessly
  -dir <path>                  # project root override
  -username, -u / -password, -P # basic auth for remote attach
  -timeout <seconds>
  --permission-mode auto|off
  -profile <name>              # config profile

# Integrations
ocode acp                      # ACP server over stdio (Zed)
ocode mcp [add|list|ls|auth]   # MCP server management
ocode models                   # list available models
ocode skills                   # skill management
ocode debug project-slug [path] # print project root/slug/session storage as JSON
ocode orchestrate <goal>       # orchestration pipeline
ocode lsp-daemon               # (internal) LSP broker daemon

# Desktop
make desktop                   # bin/ocode-desktop
make desktop-app               # bin/ocode.app (macOS bundle)
OCODE_DESKTOP_DEV_URL=http://localhost:5173 bin/ocode-desktop  # dev hot-reload
```

---

## Config

Configuration lives in two files, loaded from `~/.config/opencode/` and the nearest project root. Project-level `opencode.json` overrides global; `ocodeconfig.json` is the ocode-only writable store.

| File | Role |
|------|------|
| **`opencode.json`** | Upstream-compatible settings (provider creds, model prefs, `mcp` servers). **Read-only** — ocode never writes to it. Can be checked into git. |
| **`ocodeconfig.json`** | ocode-only state (permissions, editor, compaction, model history, profiles, discovery, limits, features). **Written by ocode** to persist runtime state. `.gitignore`-friendly. |

**Full opencode.json interop.** ocode reads your existing `opencode.json` —
provider credentials, model preferences, `mcp` servers, `permissions`, and the
`plugin` array — and never writes to it, so it can stay checked into git. Drop
ocode into an opencode setup and it just works; `ocodeconfig.json` is the
ocode-only writable store for runtime state.

Additional stores:

| Path | Purpose |
|------|---------|
| `.ocode/settings.json` | Project-scoped `extra_allowed_paths` (additive with global `ocodeconfig.json`) |
| `.ocode/todo/<session>.md` | Persistent todo plan (revision + flock) |
| `.ocode/md-summaries.json` | Discovery markdown summary cache (mtime+size gate, sha256 key) |
| `~/.local/share/opencode/project/<slug>/sessions/` | Chat session JSON/ojsonl (slug = SHA-256 prefix of git root) |
| `~/.local/share/opencode/usage/records.jsonl` | Token usage records |
| `~/.local/share/opencode/auth.json` | Provider API keys and OAuth tokens |
| `~/.local/state/opencode/model.json` | `last_model` + recent models (cross-process lockfile) |

### Profiles

Named config overlays (`profiles` in `ocodeconfig.json`) that swap model / provider / permissions / editor / MCP / terminal / TUI in one switch. Managed via web **Settings → Profiles** and `GET/PUT /api/config/ocode/*` + `GET /api/profiles`.

### Quick config examples

```jsonc
// ocodeconfig.json — compaction with a separate summary model
{
  "compact": {
    "enabled": true,
    "summary_provider": "anthropic",
    "summary_model": "claude-haiku-4-5",
    "token_threshold": 0.75,
    "keep_recent_turns": 3,
    "summary_timeout_seconds": 600,
    "summary_first_token_timeout_seconds": 300,
    "summary_max_retries": 1,
    "max_summary_input_tokens": 50000
  }
}
```

```jsonc
// ocodeconfig.json — auto-permissions with a fast judge model
{
  "permissions": {
    "auto_permission_model": "deepseek:deepseek-v4-flash",
    "auto_permission_deny_unsafe": true,
    "mode": "normal",
    "tools": {
      "read": "allow",
      "write": "allow",
      "bash": "ask"
    },
    "bash": {
      "prefixes": { "git": "allow", "make": "ask", "rm": "deny" }
    }
  }
}
```

### Server / Web API

The server exposes a REST + SSE surface under `/api/*` (see `internal/server/server.go:registerRoutes`). Highlights:

- **Chat & sessions:** `POST /api/chat`, `GET /api/sessions`, `GET /api/sessions/{id}/state`, `POST /api/sessions/{id}/message`, `POST /api/sessions/{id}/compact`, `POST/GET /api/sessions/{id}/rewinds`, `GET/DELETE /api/sessions/{id}/rewinds/{token}`, `GET /api/sessions/{id}/export*`, `GET /api/chat/stream` (SSE). A message send may include a prepared `rewindToken`; the durable truncate-and-replace commit completes before the `202` acknowledgement.
- **Models & agents:** `GET /api/models`, `GET /api/agents/runs/stream`
- **Files & git:** `GET /api/files/tree`, `GET/PUT /api/files/content`, `GET /api/git/status|diff`, `GET|POST /api/git/conflict/chunks`, `POST /api/git/fetch|pull|push|reset-remote|conflict/resolve|operation`, `GET /api/changes`, `POST /api/changes/undo-*`
- **Terminal & shell:** `POST /api/shell`, `GET /api/terminal/ws` (WebSocket), `GET /api/terminal/processes`
- **Config:** `GET/PUT /api/config/ocode/*` (recap, commit-msg, compact, permissions-auto, permissions-mode, discovery, tui, editor, imagegen, videogen, audiogen, paths, limits, features, autocontinue, browser, local-models, tts, fake-agent, …) + `/api/config/{model,thinking-budget,small-model,terminal,advisor,ocr,mask,agents}`
- **Permissions / questions / RC:** `GET/POST /api/permissions`, `POST /api/questions`, `POST /api/permissions/resolve`, `POST /api/rc/*`
- **MCP / plugins / skills / commands:** `GET /api/mcp`, `GET /api/plugins`, `GET /api/skills`, `GET /api/commands`
- **Events & logs:** `GET /api/events` (SSE, multiproject tagged bus), `GET /api/logs/stream`, `GET /api/tui-status`, `GET /api/spending`, `GET /api/lsp/statuses`
- **Cron:** `GET/POST /api/cron/*` (jobs, outbox, targets)
- **Projects:** `GET/POST /api/projects`, `DELETE /api/projects/{path...}`
- **Open tabs:** `GET/PUT /api/tabs` — every project's open session tabs, server-side so all windows/origins share one tab bar (`tabs_changed` bus event on write). `PUT` MERGES: each provided project replaces its entry, an empty tab list deletes it, and projects absent from the body are preserved — so one window (or a second server process sharing the data dir) can't drop another's projects
- **Uploads:** `POST /api/uploads` → `<project>/.ocode/uploads`
- Auth via `?token=` for EventSource/WS; rate-limited; loopback-bound by default.

---

## Differences from opencode

ocode shares opencode's overall shape (TUI agent, multi-provider, MCP, sessions) but diverges deliberately in language, architecture, and feature set.

### Language and runtime

| Area | opencode | ocode |
|------|----------|-------|
| Language | TypeScript + Bun + Effect | **Go 1.26.1** |
| TUI | Solid-based custom renderer | **Bubble Tea / Lipgloss v2** |
| Distribution | npm + Bun runtime | **Single static binary** |
| Memory | 500MB+ typical | **30–50MB typical** |
| Transcript render | O(N) per frame | **O(1) FastViewport (41× faster)** |

### Permissions

ocode adds **first-class permission modes** (`normal`, `yolo`, `locked`, `sandbox`) with per-tool rules, bash-prefix granularity, scope confinement, path expansion, OS-level sandbox confinement, and LLM-driven auto-permission decisions — stored in `ocodeconfig.json`. opencode handles permissions inline with less granularity.

### Sessions

- ocode can **list, pick, and resume** opencode sessions **and** Claude Code sessions (cloned as `claude-<id>`)
- Auto-save, session picker, `Ctrl+Y` retry on LLM timeout
- Session pagination, delete, share, and `.ojsonl` append-only storage with cross-project resume guard
- Per-session **Changes** tab backed by snapshot store (not just `git status`)

### TUI features unique to ocode

- **FastViewport** — custom 0.73ms transcript rendering vs standard viewport
- **Extended thinking toggle** on Claude models (`Alt+T`) + `/effort` levels
- **Foreground bash → background** (`Ctrl+B`)
- **Inline vim-like editor** in Files tab + external editor modes
- **Async sub-agent runs** with DAG, contracts, and drill-in detail view
- **ModalStack** — composable overlay system (permission dialogs, pickers, dialogs, list boxes)
- **In-app text selection** — click-drag copies, plain click activates
- **Hover effects** on all clickable surfaces + scrollbar drag
- **Clickable file paths & URLs** (URLs confirm before opening)
- **In-chat find bar** (`Ctrl+F` / `/search`)
- **Persistent todo plan** (`.ocode/todo/<session>.md`)
- **Six tabs:** Chat, Agents, Files, Changes, Git, Log

### Compaction

| Aspect | opencode | ocode |
|--------|----------|-------|
| Custom summary model | No — uses session model | **Yes** — separate `summary_provider`/`summary_model` |
| Tool-pair safety | Implicit | **Explicit `safeCut`** — proven symmetry on both sides |
| Markers | Typed message part | **Sentinel-tagged system message** `[ocode:compaction-summary]` |
| Batching | Single pass | **Multi-batch** when middle exceeds `max_summary_input_tokens` |
| First-token timeout | — | `summary_first_token_timeout_seconds` (default 300s); after the first streamed token, `summary_timeout_seconds` governs idle time |
| Overall bound | — | Fixed 30-minute maximum per compaction pass; failures leave the transcript unchanged |
| Recap model | — | **Separate `recap` model** (`/recap`) |

### Added in ocode (not in opencode)

- **Theme system** with JSON loading and live preview (Tokyo Night, Catppuccin, LCARS, Pip-Boy)
- **Plugin system** with provider interface and Git-based registry
- **Skill system** with retrieval-based discovery, corpus indexing, and skill-as-command
- **Knowledge bundle** (`/docs`, OKF v0.1) with `context` subagent curation
- **Scheduled jobs / Cron** — persistent disk-backed dispatcher
- **VS Code `/ide` integration** with lock discovery + Zed/ACP (`ocode acp`)
- **Web UI** — full React SPA (chat, files, changes, git, terminal, cron, assets, agents, logs, settings) with SSE event bus, multiproject routing, and `/rc` remote control
- **Desktop app** — native Wails v3 shell (tray, dock badge, notifications, cron host) with embedded SPA
- **AI code review** (`/review`) for working dir, commits, branches, PRs + GitHub CLI (`/github`)
- **LSP eager warm-up** with sidebar status, install hints, and shared broker
- **`/usage`** — per-model token cost tracking + `GET /api/spending`
- **File content search** with incremental streaming + fuzzy file finder
- **Custom command loader** from plugin Markdown files
- **Debug log panel** with filtered kinds and word-wrap + web Logs panel
- **Session pagination, delete, and share**
- **`commit_msg_model`** config for AI commit message generation
- **Safe built-in deny rules** for `git push --force` and `rm -rf`
- **Progressive file preview** with binary detection
- **OCR, image, video and audio generation** tools (`/ocr`, `/image`, `/video`, `/audio`)
- **Local model instance manager** (`/localmodel`) for models LM Studio can't serve
- **Secret redaction** (`/mask`) with tier-1 regex + tier-2 local LLM scanning, lenient/full modes, local-only endpoint guard
- **Telegram bot** bridge
- **Memory system** (`/mem`) — user / project / global scopes with injection toggle
- **Sandbox permission mode** — a 4th mode that runs shell without prompts while the OS write-wall (Seatbelt / Landlock / bwrap) confines writes to the workspace
- **Session re-keying** (`/reset-id`) — a fresh session id for the same transcript (defeats provider session-id cache/routing grouping)
- **Git stash UI** — per-file / multi-file stash, per-file restore, and delete (TUI + web)
- **PDF viewer** — zoom, Space-pan, and full-document find in the web preview
- **Cross-process session sync** — a transcript written by another ocode process converges via a revision poll
- **Auto-continue + interrupted-turn notice** — resume turns cut off by `/max-step` or by a lost ask continuation

### What ocode does **not** have (vs opencode)

- No plugin marketplace (plugin system is Git-based)
- Smaller skill ecosystem (growing; bundled ~60+ skills)
- No `plan-reminder` / `build-switch` prompt overlays (replaced by todo plans + discovery)

---

## Stack

- **Go 1.26.1** — single static binary, zero runtime deps
- **Bubble Tea / Bubbles / Lipgloss v2** — Charm ecosystem for TUI
- **React + shadcn/ui + Tailwind + Monaco + xterm.js** — Web UI frontend (Vite)
- **Wails v3** — Desktop shell (webview + Go backend)
- **FastViewport** — custom O(1) transcript viewport
- **MCP** — Model Context Protocol client (local + remote, OAuth)
- **SSE + WebSocket** — Streaming (chat, logs, agents, terminal)

---

## Layout

```
main.go                    Entry point (TUI + serve/web/run/acp/mcp/models/skills/orchestrate)
cmd/ocode-desktop/         Wails v3 desktop shell (native.go, main.go, embedded-assets)
internal/acp/              Agent Client Protocol server (Zed integration)
internal/agent/            LLM client, agent registry, permissions, tool truncation, title gen
internal/auth/             Multi-provider OAuth + keychain
internal/bundled/          Embedded plugin/skill/model-config FS helpers
internal/cli/              orchestration CLI (`ocode orchestrate`)
internal/commands/         Custom command loader (plugin Markdown)
internal/config/           Config loading (opencode.json / ocodeconfig.json + profiles)
internal/debuglog/         Shared debug log for TUI and non-TUI consumers
internal/desktop/          Desktop boot helper, window watcher, scheduler host
internal/github/           GitHub API client (PR, issues, workflows)
internal/hooks/            Git hooks integration
internal/ide/              VS Code / IDE lock discovery and client
internal/lsp/              Language server manager + shared broker (broker/)
internal/mcp/              MCP client (local + remote, OAuth)
internal/mcpcli/           MCP CLI integration
internal/memory/           User / project / global memory scopes
internal/models/           Model registry and pricing (models.dev + live resolution)
internal/pathscope/        Path scope utilities (temp dirs, expansion)
internal/plugin/           Plugin provider interface and registry
internal/plugins/          Plugin loader, manager, sync
internal/pricing/          LLM token cost tracking
internal/redact/           Secret redaction (tier-1 regex + tier-2 LLM)
internal/runcli/           Headless CLI mode
internal/scheduler/        Cron engine + job store
internal/server/           HTTP server (web UI, APIs, SSE, /rc, scheduler runner)
internal/session/          Session management (save, resume, export, migrate, ojsonl)
internal/skill/            Skill loader, installer, discovery corpus
internal/snapshot/         Per-agent snapshot store for undo_file_change
internal/theme/            Theme system (JSON loading, definitions)
internal/tool/             40 built-in tools
internal/tui/              Bubble Tea TUI (model, view, update, components, commands)
internal/usage/            Token usage tracking
internal/version/          Version info
internal/ocr/              OCR backends
web/                       React SPA (Vite + Tailwind + shadcn + Monaco + xterm.js)
docs/                      Design specs, plans, OKF knowledge bundle, man pages
skills/                    Bundled skill definitions (SKILL.md)
.opencode/plugins/         Bundled plugin manifests (embedded in binary)
```

---

## Disclaimer

### `/mask` — Secret Redaction

ocode includes a **secret redaction system** (`/mask`) that detects and masks common credential patterns (API keys, tokens, private keys, etc.) before they are sent to the LLM provider. It supports tier-1 regex detection, tier-2 local model scanning, and custom words in a local vault.

#### `/mask mode` — Controlling LLM Scan Aggressiveness

The `/mask mode` command controls how aggressively the tier-2 LLM scanner is invoked on typed user messages:

| Surface | lenient (default) | full |
|---------|-------------------|------|
| Typed user message | tier-2 LLM only if input contains a sensitive keyword or a known value-pattern (QuickScan) | tier-2 LLM **always** |
| Sensitive file read (`.env`, `*.pem`, …) | tier-2 **LLM** always | tier-2 **LLM** always |
| Other tool results (DB/bash/normal reads) | chat-mode **regex** only (no LLM) | chat-mode **regex** only (no LLM) |
| All messages, every step | tier-1 regex safety net (unchanged) | tier-1 regex safety net (unchanged) |

- **Mode** governs only the *typed user message* aggressiveness.
- **Sensitive file reads** (`.env`, `.pem`, `id_rsa*`, etc.) always use the LLM in both modes — these files often contain values without known formats that only the LLM catches.
- **DB/bash output** uses fast keyword+entropy regex only (no LLM). Known gaps: a value after a keyword (`password`, `secret`, …) is only flagged when it is high-entropy, so low-entropy/dictionary passwords (`password=hunter2`) and values containing shell metacharacters (e.g. `$`) are missed, as is tabular output with no `=`/`:` delimiter (e.g. `| password | hunter2 |`).
### `/mask model` — Configuring the Tier-2 Scanning Model

The `/mask model [name]` command sets the local LLM used for tier-2 contextual secret scanning.

- **Provider auto-detection:** when you select a model from a known local provider (e.g. `lmstudio/ternary-bonsai-8b-mlx`), the scanner's `base_url` is automatically set to the provider's default endpoint (`http://localhost:1234/v1` for LM Studio). The persisted/display name is normalized to `lmstudio/<name>` even if you typed a bare model id, and the scanner strips the prefix when sending the request. This matches how the main `/model` command works — no manual URL configuration needed.
- **Manual override:** set a custom `base_url` by editing `security.redaction.base_url` in your config (e.g. `"base_url": "http://localhost:11434"` for Ollama). Once manually set, the auto-detection is skipped for your custom URL.
- **Security:** only local endpoints (localhost, 127.0.0.1, ::1) are accepted by default. To allow a remote endpoint for the tier-2 scanner, set `security.redaction.allow_remote_tier2: true` in your config.
- **No model configured:** if redaction is enabled but no tier-2 model is set, scanning is regex-only (tier-1 + chat-mode tool-result regex). Set a model with `/mask model` to enable LLM tier-2.

**However, no automated system is perfect.** While we actively work to improve coverage, the redactor may occasionally miss secrets, especially non-standard formats, user-specific tokens, or credentials embedded in unusual contexts. **The `/mask` feature is a best-effort safeguard — it does not guarantee 100% prevention of secret exposure.** Always review what you share with LLM providers and rotate credentials regularly.

---

## Credits

- **Pip-Boy / Vault Boy ASCII art** — three variants shown randomly on the pipboy theme empty screen, sourced from [emojicombos.com/fallout-ascii-art](https://emojicombos.com/fallout-ascii-art)
- **LCARS / Star Trek ASCII art** — five variants shown randomly on the lcars theme empty screen

---

## License

MIT

See [NOTICE](NOTICE) — no-responsibility disclosure: AI/LLM outputs may be wrong or fabricated (varies by model/provider); software can have bugs/unintentional results; users must review all actions. MIT (`LICENSE`) covers the legal disclaimer; `NOTICE` explains it in practice. Not legal advice.
