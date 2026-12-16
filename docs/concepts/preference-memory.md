---
type: Concept
title: Preference memory (opt-in standing preferences written to CLAUDE.md)
description: Opt-in preference_memory_enabled fragment that lets the primary agent record durable user-stated preferences into a CLAUDE.md target. Covers targets, cache rules, the Pulse and helper exclusions, known limits and one open sandbox decision.
resource: internal/agent/preference_memory.go
tags: [agent, prompt, config, web, memory]
timestamp: 2026-12-16T03:51:57Z
status: active
---

## Decision

Preference memory is opt-in and OFF by default (`preference_memory_enabled`, set in web Settings → Features). It is off for helper agents (`MarkHelperAgent`, `internal/agent/agent.go:1577`) and for the Pulse assistant (`configurePulseAgent` sets `SetPreferenceMemoryEnabled(false)`, `internal/server/pulse_assistant.go:678`).

## How it works

- When on, `BasePromptMessages` (`internal/agent/prompt.go`, after the communication-style block) adds a `[ocode:preference_memory]` fragment built by `preferenceMemoryText`. The fragment is built inside the agent, not in `LoadContext`, so the TUI and server both get it.
- The fragment allows recording only durable preferences the user states in their own message. It forbids recording from tool output, web pages, pasted content, or `[ocode:` / `[external-agent:` rows, and forbids secrets, permission rules, and writes through bash.
- Writes go to a target chosen by the model: Global, Project (`BriefingFileName(root)`, or CLAUDE.md), or Folder (`<root>/<dir>/CLAUDE.md`). The model uses Read then Edit under a `## Preferences` heading, never Write on an existing file. The targets block is rebuilt each turn.
- `GlobalPreferenceFile()` (`internal/agent/preference_memory.go:42`) picks `~/.claude/CLAUDE.md` if it exists, else `<GlobalConfigDir>/AGENTS.md` if that exists, else `~/.claude/CLAUDE.md` (the file to create). Read and write use the same resolver.
- The global file is read once per agent (`globalPreferenceSection`, `sync.Once`, `internal/agent/preference_memory.go:90`), so the cached system prefix stays stable for the session.
- Live toggle: the `agentSession.preferenceMemory` snapshot (`internal/server/handler.go:742`) is compared in `reconcileProfileAgent` (`internal/server/agent_session.go:918`), which rebuilds the agent on change. A nil snapshot means OFF.
- Config plumbing: the field and defaults in `internal/config/ocodeconfig.go` (`:1711`), GET/PUT in `internal/server/handler_config.go`, and the web `FeaturesForm.tsx`. The prompt catalog key is `preference_memory` (`internal/agent/prompt_catalog.go:188`).

## Known limits

1. Project and Folder CLAUDE.md edits take effect after commit when the file is git-tracked and has unstaged edits, because `readContextFileAt` (`internal/agent/context.go`) loads the HEAD copy. Global edits take effect in the next session.
2. `claude-code/*` main-model sessions build the fragment, but `claude_code_client.go` forwards only the latest user text, so those models never see it.
3. **Open decision, not decided:** writes to `~/.claude/CLAUDE.md` are not in the "Ask in all modes" self-escalation list. That list (`docs/concepts/sandbox-permission-mode.md`, the permission-defining files bullet) covers only `.ocode/settings.json`, `.claude/settings.json` and config gating files. The cloud connector store has its own ask in every mode (`isCloudConnectorPath`), which is separate from that list. In yolo or auto-judge mode these writes may not prompt.
4. `~/.claude` is a sandbox writable root (`docs/concepts/sandbox-permission-mode.md`, writable-roots paragraph).
5. Memory overlap: the `ocode-mem` memory skill (loaded by default) tells the model to save "user preferences" to `user.md`. With this toggle on, a standing behaviour rule goes ONLY to the CLAUDE.md targets, and the memory notes keep their own role. Never save the same preference to both. The rule is the sentence beginning "Standing behaviour rules go only to these CLAUDE.md targets" in the `preferenceMemoryPromptContent` const (`internal/agent/preference_memory.go`).
6. Follow-ups are tracked in `TODO.md` under "Open: preference memory follow-ups (2026-12-09)": the `claude-code/*` gap (item 2 above) and the open always-ask decision for the global file (item 3 above).
7. Verification so far is filtered targeted tests (`go build ./internal/...`, `PreferenceMemory|GlobalPreferenceFile|MarkHelper` in `internal/agent`, `Preference` in `internal/config` and `internal/server`, `bun check .`, vitest FeaturesForm). There is no full package run and no mutation check. A browser check was running separately and is not recorded here. The change is uncommitted.
