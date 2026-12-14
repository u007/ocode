---
type: Concept
title: Per-profile git identity and Claude Code account
description: How a config profile supplies git name, email, SSH key and Claude Code config dir to a project's child processes as env vars (never repo git config), resolved from the directory's project binding, with the spawn sites that must apply it and what is not covered.
resource: internal/profileenv
tags:
  - profiles
  - git
  - ssh
  - claude-code
  - identity
  - env
timestamp: 2026-12-14T05:53:44Z
status: active
---

# Per-profile git identity and Claude Code account

A config profile can carry a git identity and a Claude Code account. Commits, network git and Claude Code spawns made inside a bound project use the profile's values. Nothing is written into the repository's git config.

## What a profile stores

`ProfileDelta` (`internal/config/ocodeconfig.go`) has four identity fields:

- `git_name`
- `git_email`
- `git_ssh_key`
- `claude_config_dir`

Set them in Settings > Profiles, or through `GET` and `PUT /api/profiles/{name}/identity`.

## Which profile applies

`internal/profileenv` resolves the profile for a directory in two steps:

1. Find the project binding for the directory: the longest path prefix in `projects.json`. Only local projects bind.
2. Use the profile bound to that project.

There is no window-profile fallback. A directory with no bound local project gets no profile identity.

`OCODE_PROFILE` overrides the profile name, but only inside a bound project. `profileenv` reads `projects.json` directly because importing the projects package would close an import cycle (projects, remote, tool, profileenv).

> Multi-tenant caveat: `OCODE_PROFILE` is read from the process environment via `os.Getenv`, so it is the same for every session in a single `ocode serve` process. If set, every bound project receives that one identity instead of its own bound profile. It is intended for single-user local use, not for isolating identity across projects on a shared server.

## How it is applied

Values go to the child process as environment variables:

- `GIT_AUTHOR_NAME`, `GIT_AUTHOR_EMAIL`, `GIT_COMMITTER_NAME`, `GIT_COMMITTER_EMAIL`
- `GIT_SSH_COMMAND`, built with `-i <key>` and `IdentitiesOnly=yes`
- `CLAUDE_CONFIG_DIR`

ocode does not write `user.name`, `user.email` or `core.sshCommand` into the repository.

Spawn sites that apply it:

| Spawn | Entry point |
| --- | --- |
| Git tab and other git subprocesses | `gitexec.Env(dir)` |
| Network git (fetch, pull, push) | `runGitNetwork`, using `profileenv.SSHCommand` |
| `!` shell and the bash tool | `shell.Build`, through the `shell.DirEnv` hook |
| Persistent shell sessions | `profileenv.For` (`internal/server/shell_sessions.go`) |
| Web PTY terminal | `profileenv.Apply` (`internal/server/handler_terminal.go`) |
| Claude Code spawns | `profileenv.Apply` (`internal/agent/claude_code_client.go`, `internal/agent/advisor_tool.go`) |

`shell` cannot import `profileenv` (`profileenv` imports `config`, which imports `shell`), so `profileenv` installs `shell.DirEnv` at init.

Any new git or shell spawn inside a project must use one of these entry points. A bare `exec.Command("git", ...)` or a bare shell spawn skips the profile.

## Verified

End to end: a `!` commit, and Git tab commit, fetch, pull and push, with a fake ssh.

## Not covered

- Remote SSH and WSL projects.
- Hooks, and MCP and LSP child processes.
- Plugin and skill listing.
- Open shells keep the environment they started with until they are reopened.
- Changing a profile's `claude_config_dir` breaks resuming existing Claude Code chats: ocode detects the change and starts a fresh Claude Code conversation instead of resuming the old one. If the stored session ID is stale for any other reason, `--resume` fails against the old config folder and the user starts a new chat manually.
