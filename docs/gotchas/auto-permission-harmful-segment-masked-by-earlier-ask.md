---
type: Gotcha
title: 'Auto-Permission — Harmful Segment Masked by an Earlier Ask Segment'
description: 'IsHarmfulRequest gated the auto-judge on Request.Command, which Decide fills with only the first asking segment of a compound bash line; a benign asking segment ahead of git reset --hard / git checkout -- let the harmful segment reach the judge, which approved it. Fixed 2026-09-22: the gate judges the whole line from req.Args and also runs on the Deny branch.'
tags:
  - security
  - permissions
  - auto-permission
  - gotcha
timestamp: 2026-12-09T09:00:00Z
resource: internal/agent/permissions.go
---

# Auto-Permission — Harmful Segment Masked by an Earlier Ask Segment

## Symptom

With auto-permission on, a compound bash line such as

```
curl -s https://example.com/x && git reset --hard HEAD~1
cd /some/other/dir && git checkout -- pnpm-lock.yaml
```

was handed to the LLM/Jev judge instead of the human, and the judge could
approve it (Jev judged `git checkout -- file` **allow 0.99** in the
2026-09-22 Laya evaluation). `git reset`, `git checkout`, `git stash`, … are
in `harmfulBashPrefixes` and are documented as "never auto-allowed".

## Cause

`Decide()` walks a compound line segment by segment and returns `PermissionAsk`
from the **first** segment that needs a human, with `Request.Command` set to
that segment only. `IsHarmfulRequest` (`internal/agent/permissions.go`) judged
`req.Command`, so when the asking segment was benign (`curl` to a public host,
`cd` outside the workdir, an out-of-root read) the harmful later segment was
never seen by the gate at `handleToolCall` (`internal/agent/agent.go`,
`tier=auto_fallback_harmful`). The Deny → auto-judge branch had no harmful gate
at all.

A bare `git checkout -- file` was always safe: its own segment is the asking
one, so `req.Command` was the harmful segment. Users with a Claude
`Bash(git checkout *)` deny rule in `~/.claude/settings.json` were also
protected by the hard deny.

## Fix

- `IsHarmfulRequest` now extracts the full command from `req.Args`
  (`bashCommand`) and falls back to `req.Command` only when args carry none.
  Every caller (auto-judge gate, TUI/server always-allow refusals) therefore
  sees all segments.
- The Deny → auto-judge branch in `handleToolCall` runs the same gate before
  consulting the model; a harmful denied line stays denied.
- **Always-allow rules are judged on the whole line too.** A persisted prefix
  rule is a grant for future invocations, so `IsHarmfulAlwaysRule` splits the
  full line with the shared splitter and refuses the rule when the line cannot
  be split, a segment has an opaque head or an unevaluable `sh -c`/`eval` body,
  any segment is harmful, or the prefix is a bare shell, interpreter, `eval` or
  launcher (`bashPrefixTooBroad`). Fail closed. The web resolve endpoints
  (`handleChildPermResolve` and `HandleResolvePermission`) and the TUI
  (`permAlwaysRefusal`) all call one helper, `IsHarmfulAlwaysDecision(decision, req)`,
  which refuses any unknown always-style decision. A sibling harmful segment
  therefore blocks the rule for the segment the user asked about. The one
  exception is an out-of-workspace path ask with a root, which persists a
  directory root and not a bash rule; see the 2026-12-09 section below.

## Follow-up 2026-12-09: "always allow" on a path ask silently refused

### Symptom

In the web/desktop permission dialog, "always allow" on an out-of-workspace
path ask (`Persist out-of-workspace path access for ... Adds this directory
to extra_allowed_paths`) never stuck: the same ask returned each time. The
desktop log showed `serve: always-allow refused (harmful): ... tool=bash`
followed by HTTP 409 "cannot always allow this operation — it is considered
harmful and always requires human approval". The ask was rule
`bash.env.out_of_scope` for a line that assigned a binary path to a variable
and ran it through the variable (`G=/Applications/Godot.app/Contents/MacOS/Godot;
"$G" --headless ...`).

### Cause

`IsHarmfulAlwaysRule` applied its whole-line, fail-closed checks (opaque head
such as `"$G"`, unparseable line, too-broad prefix) to every bash always-rule.
Those checks protect a persisted prefix rule. A path ask persists only a
directory root, so the refusal blocked a grant that could not do the harm the
checks guard against. The dialog still offered the choice, so the failure was
silent to the user.

### Fix

`IsHarmfulAlwaysRule` returns `IsHarmfulRequest(req)` alone for a bash request
where `IsOutOfScopePathRequest(req) && OutOfScopePathRoot(req) != ""`. A
statically harmful constituent still refuses (`git reset --hard` on the same
line is still refused). Invariants and the other observations from this change
are in [Bash Prefix Always-Allow Rules](../concepts/bash-prefix-always-allow.md).

Tests: `TestIsHarmfulAlwaysRuleAllowsOutOfScopePathWithOpaqueHead`,
`TestIsHarmfulAlwaysRuleOutOfScopePathStillRefusesHarmfulSibling`,
`TestIsHarmfulAlwaysRuleRefusesOpaqueHeadWithoutOutOfScopePath`
(`internal/agent/harmful_always_rule_test.go`).

## Tests

- `TestIsHarmfulAlwaysRule*` (`harmful_always_rule_test.go`): whole-line refusal,
  opaque/unparseable lines, broad prefixes, harmless line allowed.
- `TestHandleResolvePermissionAlwaysRefusedForHarmfulSibling`,
  `TestResolveChildAskWholeLineAlwaysAllowGuards`, `TestPermAlwaysRule*` (TUI).
- `TestIsHarmfulRequestUsesFullCommandFromArgs` (`permissions_test.go`)
- `TestHandleToolCallAutoPermissionHarmfulSegmentNotMaskedByEarlierAsk`
  (`agent_test.go`, ask-path and deny-path with a judge that says ALLOW).
  Both isolate `HOME` so the developer's own `~/.claude` deny rules cannot
  mask the gate under test.
