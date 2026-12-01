# ocode Setup Guide

## Prerequisites

- **Go 1.26.1 or later** — [Download Go](https://go.dev/dl)
- **Git** — for cloning and version control
- **An LLM provider account** — OpenAI, Anthropic, Google, Z.AI, Alibaba, or GitHub Copilot
- **Terminal** — macOS, Linux, or Windows with WSL2

## Installation

### 1. Clone the repository

```bash
git clone https://github.com/u007/ocode.git
cd ocode
```

### 2. Download dependencies

```bash
go mod download
```

### 3. Run locally

```bash
go run .
```

Or build a static binary:

```bash
go build -o ocode .
./ocode
```

### 4. Install the companion plugin marketplace (claude-si)

ocode's bundled skills and plugins work out of the box. The full feature set requires the [claude-si](https://github.com/u007/claude-si) plugin marketplace — a complementary mate that adds live peer sessions (`ocode-peers`), the decision council (`decisions`), the OKF knowledge workflow (`okf`), the rule packs, and `/review-changes`.

Install it with the `claude` CLI. ocode has no marketplace-install command; it discovers plugins that Claude Code installs under `~/.claude/plugins/installed_plugins.json`.

```sh
claude plugin marketplace add u007/claude-si
claude plugin install ocode-peers@claude-si
claude plugin install okf@claude-si
claude plugin install decisions@claude-si
```

`context-status` writes a Claude Code `statusLine` setting, so it may do nothing in ocode. `migration-guard` uses PreToolUse hooks, which ocode does not run; only its rules text loads. See the [claude-si README](https://github.com/u007/claude-si#readme) for the full plugin list and per-plugin setup.

### Build variants

| Command | Needs | Produces |
|---------|-------|----------|
| `go build -o ocode .` | Go only | CLI + TUI + headless + ACP. No web UI (the embedded `dist` is empty). |
| `make build` | Go + Node/pnpm | Same, plus the real web UI in `web/dist`. |
| `make install` | Go + Node/pnpm + network + out-of-tree HTR sources | Installed CLI **with** the HTR browser bundle and the models.dev snapshot (`-tags "htr models"`). |
| `make desktop-app` | macOS + Xcode CLT + Node/pnpm + network + HTR sources | Signed-ready `bin/ocode.app` for the desktop shell. |

Notes:

- A plain `go build` works in a fresh clone with no extra setup — every embed
  input it needs is either a committed placeholder or behind a build tag.
- **Two optional bundles are gated behind build tags, and neither is committed.**
  They are generated on demand, so a source build never needs them:
  - `internal/browse/cdp/htr-assets.zip` — tag `htr`, built by
    `make prepare-htr-assets` (set `HTRCLI_ROOT` / `HTR_EXTENSION_DIR`, or
    provide `HTRCLI_BIN`). Without it the HTR browser feature reports itself
    unavailable at runtime.
  - `internal/agent/models-snapshot.json` — tag `models`, built by
    `make models-snapshot` (fetches models.dev). Without it the model registry
    resolves from `~/.config/opencode/models.json` and a live models.dev fetch,
    which is the normal path once any embedded snapshot goes stale. The practical
    loss is offline model metadata (context windows, pricing) for a user with no
    cache and no network.
- A tagged build without its input **fails loudly** rather than silently
  producing a degraded binary. `make install` and the desktop targets pass
  `-tags "htr models"` and depend on both generators.

## Configuration

### Initial Setup (First Run)

On first launch, ocode creates default config files:

- **`opencode.json`** (project root) — LLM provider credentials and model settings (shared with opencode)
- **`ocodeconfig.json`** (`~/.config/opencode/`) — ocode-only state: permissions, editor config. This is now global-only; project-level copies are no longer loaded.

You'll be prompted to authenticate with your LLM provider(s) via OAuth or API key.

### Adding Provider Credentials

Edit `opencode.json` to add API keys or provider configuration:

```json
{
  "provider": "anthropic",
  "apiKey": "sk-ant-...",
  "model": "claude-3-5-sonnet"
}
```

Or use environment variables (ocode respects `OPENAI_API_KEY`, `ANTHROPIC_API_KEY`, `ORCAROUTER_API_KEY`, `AIHUBMIX_API_KEY`, etc.). OrcaRouter models use the OpenAI-compatible `https://api.orcarouter.ai/v1` endpoint; for example, `orcarouter/auto`. AIHubMix models use `https://aihubmix.com/v1`; for example, `aihubmix/gpt-4o-mini`.

**Global override:** Set `OPENCODE_AUTH_TOKEN` to use a single token for all providers, bypassing per-provider configuration and stored credentials. This is useful for CI/CD or when using a proxy that handles authentication.

> ⚠️ The override is sent as a **plain API key** (`Authorization`/`x-api-key` header), not via the OAuth flow. It is **not** appropriate for OAuth-subscription providers (Anthropic Max/Console, GitHub Copilot): setting it suppresses the stored OAuth credential and sends the token with the wrong scheme, producing 401s. Use it only with providers that accept a bare API-key token.

### Permissions & Safety

ocode starts in **normal mode** (project-confined file writes allowed, dangerous tools ask). Configure in `ocodeconfig.json`:

```json
{
  "permissions": {
    "mode": "normal",
    "tools": {
      "read": "allow",
      "write": "allow",
      "bash": "ask"
    }
  }
}
```

Or use `/permissions` in the TUI to view/edit rules interactively, or `/ban` to manage the bash deny list (bans are opt-in, supports multi-word prefixes like `grep -n`, and `/ban clear` asks for confirmation first).

For hands-off operation, set an `auto_permission_model`:

```json
{
  "permissions": {
    "auto_permission_model": "deepseek:deepseek-v4-flash"
  }
}
```

## Development

### Running Tests

```bash
go test ./...
```

### Building for distribution

```bash
go build -o ocode .
# Binary is portable; ship it anywhere Go 1.26+ can run
```

### Debugging

Enable verbose logging:

```bash
DEBUG=1 go run .
```

ocode logs to stderr and a debug panel in the TUI (visible in the Files tab).

## Profiles — multiple API keys & seamless switching (desktop)

ocode supports sparse per-window profiles for seamless key/config switching without touching the upstream `opencode` auth contract.

- **Storage:** base `~/.config/ocode/ocodeconfig.json` + sparse `profiles:{name: delta}` + sidecar `~/.local/share/ocode/auth.profiles.json` (0600 tmp→rename) + `window-state.json` per-window active profile + `OCODE_PROFILE` env ephemeral override.
- **Precedence:** `OPENCODE_AUTH_TOKEN` > `OCODE_PROFILE` env > provider `EnvVar` > `ocodeconfig.profiles[active].provider.apiKey` > `auth.profiles[active]` > base `auth.json`.
- **CLI alias:** `alias ocode2='OCODE_PROFILE=work ocode'` or `ocode --profile work` hot-swaps model/keys for that invocation; desktop `OCODE_PROFILE=work ocode-desktop` works the same.
- **Desktop UI:** header pill `Base ▾` / `work •3 ▾` per-window (sessionStorage `ocode.windowId` distinct per tab/window), click `PUT /api/window/{id}/activeProfile`; per-session `WindowID` binding via `X-Window-Id`/`windowId` on `POST /api/chat` and `POST /api/sessions/{id}/message` ensures true per-window isolation (`buildAgentSession` resolves `sessionEntry.WindowID -> getWindowProfile`, not global fallback). `Settings → Profiles` card for `+New` / `Rename` / `Delete` with confirmation (blocked while active, server 409), expandable per-profile masked `auth.profiles.json` keys (`PUT/DELETE .../auth/{provider}` never returns raw key) + per-field `Reset to base` (`DELETE .../overrides/{field}` dot-notation `provider.openai`). Switch takes effect on next turn (mid-stream turn finishes on old profile).
- **Remote SSH/WSL projects:** the chat agent runs on the host (chat traffic is proxied to its `ocode serve --remote` process), which has no `window-state.json`. The local server stamps the originating window's active profile onto every proxied chat/send request (`X-Ocode-Active-Profile` + `X-Ocode-Profile-Authoritative`, or `X-Ocode-Profile-Reset` when the window is on Default), and the remote applies it in memory before building the agent — so a profile selected in the desktop pill (or `OCODE_PROFILE`) also drives remote chats. The profile's credentials and config deltas reach the host via the connect-time credential sync; only the *selection* travels per request.
- **Validation:** profile names `[a-z0-9_-]{1,32}`; server validates on every write.
- **Known limits (v1):** `RenameProfile` is three unguarded writes (config + sidecar + window-state) — mid-failure can orphan creds/dangle refs (compensating transaction deferred); `POST .../test` key probe not yet wired (existing `auth/test.go` generic probe available).

## Troubleshooting

### "Cannot find Go"

Ensure Go 1.26.1+ is installed and in your `$PATH`:

```bash
go version
```

### Auth fails silently

Check that you have the right provider credentials in `opencode.json` or environment variables. ocode falls back to keychain on macOS/Linux.

### TUI doesn't render

Ensure your terminal supports 256 colors and mouse input. Test with:

```bash
echo $TERM
```

Preferred: `xterm-256color`, `screen-256color`, `tmux-256color`, or modern terminals (iTerm2, Ghostty, Warp).

### Config file conflicts

`opencode.json` (project root) holds provider config; `ocodeconfig.json` (`~/.config/opencode/`) holds ocode-specific state. If you need to reset ocode settings:

```bash
rm -rf ~/.config/opencode/
```

ocode recreates defaults on next run.

## File Structure

```
.
├── main.go                    entry point
├── go.mod / go.sum            dependencies
├── internal/
│   ├── agent/                 LLM client, agent registry, permissions
│   ├── auth/                  OAuth and keychain auth
│   ├── config/                opencode.json / ocodeconfig.json loading
│   ├── mcp/                   MCP client
│   ├── server/                HTTP API
│   ├── tool/                  built-in tools (read, write, bash, git, etc.)
│   ├── tui/                   Bubble Tea TUI
│   └── version/               version info
├── docs/                      design specs
└── opencode.json              (created at first run) provider config
```

> Global ocode state lives at `~/.config/opencode/ocodeconfig.json` (macOS/Linux).

## Next Steps

1. Run `go run .` to start the TUI
2. Set your preferred LLM provider via `/config` or edit `opencode.json`
3. Type a message and press `Ctrl+Enter` to chat
4. Press `?` to see all keyboard shortcuts
5. Check `/help` for slash commands

For detailed documentation, see [README.md](README.md).
