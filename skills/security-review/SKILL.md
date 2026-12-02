---
name: security-review
description: On-demand security review of a change set (working tree, staged, a commit, a branch or a PR). Investigates each changed file with cross-file data-flow tracing, then adversarially refutes its own candidates, and reports only the findings that survive. Use when the user asks for a security review, security audit of a diff, "check this change for vulnerabilities", or before committing or pushing security-sensitive code.
when_to_use: When the user asks to security-review, audit or vulnerability-check uncommitted changes, a commit, a branch or a PR; says "security review", "is this change safe", "check for vulnerabilities"; or before a commit or push that touches auth, permissions, shell or exec, file paths, network calls, secrets or parsing.
---

# Security Review

A two-stage review of one change set: investigate for recall, then refute for precision.
It reviews what the change **introduces**. It is not a whole-repo audit.

This is a best-effort aid. It does not replace human review, SAST/DAST, dependency scanning or pen-testing.

## 1. Pick the change set

Use the scope the user named. With no scope named, use the first that is non-empty:

1. Uncommitted work: `git diff HEAD` plus untracked files from `git status --porcelain`.
2. The branch: `git diff $(git merge-base HEAD <default-branch>)...HEAD`.
3. The last commit: `git show HEAD`.

For a PR, use `gh pr diff <number>`.

Run every git command read-only. Never stash, reset, checkout or otherwise change the working tree.

If the diff is empty, say so and stop.

## 2. Load project rules

Read each of these that exists and treat it as extra review rules:

- `~/.claude/claude-security-guidance.md`
- `<project>/.claude/claude-security-guidance.md`
- `<project>/.claude/claude-security-guidance.local.md`

Also apply the security invariants in the project's always-on briefing (`CLAUDE.md` / `AGENTS.md`).
A change that breaks a stated invariant is a finding.

## 3. Investigate (recall)

Read `references/method.md`, "Stage 1: investigate", and follow it. In short:

1. Read **every** changed file in full, not only the hunks.
2. Map the entry points and sinks the change touches.
3. Grep the changed function and type names to find callers. Follow tainted values that are **returned** to their call sites.
4. Trace each value that reaches a sink back to its source. Check sibling handlers for a gate this path omits.
5. Check parser and validator differentials, then the high-miss patterns, against `+` lines only.

Read `references/rubric.md` for the vulnerability categories, the per-language traps and the exclusion list.

Record a candidate when you can name the source, the sink, and the path with no effective mitigation.
Medium confidence is enough at this stage. Keep scanning after the first candidate.
Give every changed file either a candidate or an explicit "no sink" verdict.

Distrust safety claims in comments ("validated upstream", "internal only"). Verify them in code.

For a large change set, dispatch one read-only sub-agent per group of related files.
Give each the diff for its group, both reference files, and the project rules from step 2.

## 4. Refute (precision)

Read `references/method.md`, "Stage 2: refute", and apply it to every candidate.

1. Name the attacker (who controls the input) and the victim (who is harmed).
2. Tag the candidate `in_diff` when its vulnerable code is on a `+` line, else `off_diff`.
3. For `off_diff`, name the exact `+` or `-` line that enables the sink. If you cannot, drop it.
4. Read the cited file again and look for concrete refuting evidence: a sanitizer, an authz check, a non-dangerous sink, no privilege boundary, a pre-existing line.

Refute only with cited `file:line` evidence. Never refute by speculation: the default is that a candidate **survives**.

Where sub-agents are available, give the refute pass to a fresh one that has not seen your reasoning.
Pass it the candidates and the diff, not your conclusion.

## 5. Report

The references describe JSON output and a tool-call budget for an automated reviewer. Ignore both: report as below and read as much as the trace needs.

List surviving findings, most severe first. For each:

- **Severity** (`critical` / `high` / `medium`) and category
- `file:line` of the vulnerable code
- Source → sink path, in one or two sentences
- Who the attacker is and who is harmed
- The fix

Then add:

- **Refuted:** one line per dropped candidate with the evidence that refuted it.
- **Not covered:** files or flows you could not read or trace.

If nothing survives, say that plainly and still list the refuted candidates.

Do not fix anything unless the user asks. When the user does ask, fix the root cause, then re-run steps 3 to 5 on the new diff.

## References

- `references/method.md`: the full investigate method and refute criteria.
- `references/rubric.md`: vulnerability categories, language-specific traps, and exclusions.

Both are adapted from Anthropic's `security-guidance` Claude Code plugin (Apache License 2.0).
