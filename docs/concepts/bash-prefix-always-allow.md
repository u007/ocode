---
type: Concept
title: Bash Prefix Always-Allow Rules
description: Bash always-allow rules - prefix candidates, the synthetic-prefix closure, the harmful-always guard and its out-of-workspace path-root exemption, persistence, and static dev-tool allows.
resource: internal/agent/bash_prefix_candidates.go
tags:
  - permissions
  - bash
  - auto-permission
  - always-allow
  - prefix
timestamp: 2026-12-22T08:49:40Z
---

# Bash Prefix Always-Allow Rules

When a bash ask asks whether to persist an "always allow this rule", the permission system derives word-prefix candidates from the literal command, narrowest first. The user picks one (or takes the narrowest) and the persisted rule lives in `permissions.bash.prefixes` (keyed by literal word string, no `*` suffix).

## What the dialog offers

- Web (`PermissionDialog`, fed by `handler_permissions_resolve.go`): the confirmed ask renders each candidate as a radio choice shown `<prefix> *`. The `*` means "commands whose first N words are exactly these"; the stored value has no star.
- TUI: the confirmation step lists `[1]..[n]` on the same line; a digit picks and confirms that prefix; `y` confirms the narrowest (the current default); `n`/Back returns to the decision buttons (it does not deny).
- Empty selection (`prefix` field `""` in the POST body) resolves to the narrowest candidate.

## Derivation rules (`BashPrefixCandidates`, `bash_prefix_candidates.go`)

The derivation is literal: it takes the command words as `parseShellCommandLine` sees them, because `matchBashPrefixRuleWords` matches on literal word prefixes.

- Returns `nil` (no safe prefix) for: compound lines (`;` / `&&` / `||`), wrapper invocations (`env VAR=... cmd`, `sudo cmd`, `sh -c "..."`), shell control keywords (`for`, `while`, `case`, `select`), or any head that produces no literal command (`git` without a known subcommand).
- `git` is capped at two words (`git <subcommand>`): a bare `"git"` allow is rejected by `ValidateBashPrefixRule` (would blanket-approve destructive subcommands), and a three-word `git` rule (`git commit -m`) leaks an argument.
- Option tokens (`-...`) truncate the candidate: `ls -la` → `ls`; `rm -rf build` stops before `-rf` (so the reusable prefix is `rm`, not `rm -rf build`).
- A non-head word in a multi-word candidate must be a bare token (`isBareCommandWord`: no flag, path, glob, expansion syntax, or whitespace). The word list is cut at the first non-bare word, and later bare words never re-attach: `go test ./...` → `go test` / `go`; `cat README.md extra` → `cat`; `npm run "my script"` → `npm run` / `npm` (a quoted word with whitespace would split into two words when the rule is matched).
- The cap is three words (`maxBashPrefixCandidateWords`); the list is ordered narrowest → broadest.

Examples: `npm run build` → `["npm run build", "npm run", "npm"]`; `go test ./...` → `["go test", "go"]`; `ls -la` → `["ls"]`.

## The synthetic-prefix closure (`AlwaysRuleChoiceAvailable`)

`AlwaysRuleChoiceAvailable` is now a method on `*PermissionManager` (`internal/agent/permissions.go`) and returns `false` for every bash ask without a real command prefix — including interpreter asks whose source does not pass the shared `interpreterScriptGrant` validation (`SourceMode == "script_file"`, entrypoint inside allowed roots, not under a temp dir, readable, valid UTF-8/non-binary) and elevation asks. That closes a previous blanket-bash bug: before, asks whose scope was `"tool"` (no literal command head, e.g. a `.sensitive_path`-scoped ask) or synthetic prefixes (`sandbox.sensitive`, `sandbox.exfiltration_risk`, `bash.interpreter.python3`, `permission.escalation`) could fall through to the `permissions.tools.bash = allow` tool-level rule and blanket-approve every future shell command. Out-of-scope path asks (persist the path root) still offer their own always-allow path. Only `script_file` interpreter runs that pass the shared gate still offer their own always-allow path; transient heredoc, inline-eval and stdin-pipe source offers no always-allow choice, mirrored in the TUI and the web dialog.

## Where the pieces live (file names, not line anchors)

- Derivation: `internal/agent/bash_prefix_candidates.go` (`BashPrefixCandidates`, `IsSyntheticBashPrefix`, `validBashPrefixCandidates`, `singleCommandWords`).
- Request field: `PermissionRequest.PrefixCandidates` in `internal/agent/permissions.go`; event serialization in `internal/server/handler_permissions_resolve.go` (`PermissionEvent.PrefixCandidates`, JSON `prefix_candidates`).
- Resolution + persistence: `agent.ResolveBashPrefixChoice` (`internal/agent/permissions.go`) validates the requested prefix against the ask's candidates; `config.SaveSingleBashPrefixRule` writes `permissions.bash.prefixes` (`internal/config/ocodeconfig.go`).
- Always-rule gate: `AlwaysRuleChoiceAvailable` (`internal/agent/permissions.go`, a `*PermissionManager` method); the permission event carries `always_rule_available`, computed server-side once in `newPermissionEvent` (`internal/server/handler_permissions_resolve.go`, JSON `always_rule_available`, omitted when false); confirmation UI: web `PermissionDialog.tsx` reads the flag (no `alwaysRuleAvailable` TypeScript mirror), TUI `model.go`.
- Matching persisted rules: `matchBashPrefixRuleWords` honors broader rules (`permissions.bash.prefixes`) in addition to the exact key lookup, so a broader persisted prefix stops re-asking; `ValidateBashPrefixRule` is unchanged (`"git"` denied; `"rm"` / `"curl"` still persistable because destructive-rm and exfiltration gates run before prefix matching).

## The harmful-always guard and out-of-workspace path asks

`IsHarmfulAlwaysRule` (`internal/agent/permissions.go`) decides whether an "always" answer may persist at all. For `always_rule` on bash it judges the whole line and refuses on any of: an unsplittable line, an opaque constituent head (`"$G" --headless`, an `eval` body), a `sh -c` body that does not parse, a harmful constituent, or a prefix too broad to persist (`bashPrefixTooBroad`). Those checks exist because `always_rule` normally persists a bash prefix rule that governs future invocations.

An out-of-workspace path ask is different. `IsOutOfScopePathRequest` plus a non-empty `OutOfScopePathRoot` means "always" persists a **directory root** to `extra_allowed_paths` (`persistAlwaysAllow` → `tool.AddExtraAllowedPath` and `config.SaveExtraAllowedPath`), never a bash rule. For that case `IsHarmfulAlwaysRule` returns only `IsHarmfulRequest(req)`: a statically harmful constituent (`git reset --hard`) still refuses, and the opaque-head and broad-prefix checks are skipped. `IsHarmfulAlwaysDecision` is the single entry point the web resolve endpoint (both call sites in `handler_permissions_resolve.go`) and the TUI dialog (`internal/tui/model.go`) share, so the exemption applies on every surface.

Invariants for this guard:

- Do not re-apply the opaque-head or broad-prefix checks to a path-root grant. They cannot protect it, and applying them makes the grant fail with HTTP 409 while the dialog still offers the choice.
- Do not relax those checks for a prefix-rule grant. The exemption is keyed on the path-root condition, not on the bash tool name.
- A path-root grant is a directory grant, so keep its root computed by `OutOfScopePathRoot`; never persist the raw command.

Tests: `internal/agent/harmful_always_rule_test.go` (`TestIsHarmfulAlwaysRuleAllowsOutOfScopePathWithOpaqueHead`, `TestIsHarmfulAlwaysRuleOutOfScopePathStillRefusesHarmfulSibling`, `TestIsHarmfulAlwaysRuleRefusesOpaqueHeadWithoutOutOfScopePath`).

Observed, not changed by this fix:

- `pathRootFromTarget` (`internal/agent/permission_paths.go`) persists the **parent** directory when the target is a file, while the dialog text says "this directory".
- `tool.AddExtraAllowedPath` (`internal/tool/file.go`) returns true whenever `normalizeRootPath` succeeds, including for a root already registered. The `// already registered` early return in `persistAlwaysAllow` (`internal/server/handler_permissions_resolve.go`) is therefore reached only when normalization fails, and its comment is wrong. A repeat grant still reaches `SaveExtraAllowedPath`, which deduplicates.
- On the server, `config.SaveExtraAllowedPath` (`internal/config/ocodeconfig.go`) writes to `.ocode/settings.json` of the project found from the process-wide `config.SetWorkDir` (set by `Handler.SetWorkDir`), which is the server's default project, not the session's project.

## Static development-tool allows are not prefix rules

The 2026-11-25 HYBRID policy statically allows known formatter/linter/type-checker tools and ordinary test commands through `bashSubcommandAllow` / `runnerSafeTools`, after `developmentToolArgsAllowed` accepts their arguments. Those calls never produce an ask, so no `permissions.bash.prefixes` rule is created.

The argument gate runs **before** persisted prefix allows. A saved `go test`, `pytest`, or formatter prefix therefore cannot bypass a rejected escape flag such as `go test -exec`, `pytest -p`, a plugin/custom-code loader, an outside-root path, or an unresolved variable; the call still falls through to the auto-permission judge or a human. Hard bans/harmful checks and Claude ask/allow rules remain ahead of the gate. Full policy: [Auto-Permission Enforced Categories](auto-permission-enforced-categories.md#hybrid-development-tool-auto-allow-user-decision-2026-11-25).

## Invariants

- A synthetic prefix (`sandbox.*`, `bash.interpreter.*`, `permission.*`, `""`) can never reach the always-rule branch; `IsSyntheticBashPrefix` is the gate.
- A bare `"git"` allow is rejected by `ValidateBashPrefixRule`; only `git <subcommand>` is a valid persisted prefix.
- The stored value never contains the `*` suffix; the `*` is UI-only.
- A broader persisted prefix (e.g. `"npm"`) stops asking for narrower invocations (`"npm run build"`), because the word-prefix matcher checks broader rules too.
- A persisted prefix cannot override `developmentToolArgsAllowed`; the development-tool argument gate runs before prefix-rule allows.
