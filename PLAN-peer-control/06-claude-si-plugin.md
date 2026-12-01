# 06 — `ocode-peers` plugin (claude-si repo)

- `.claude-plugin/plugin.json`, marketplace entry (same name and version).
- `hooks/hooks.json`: SessionStart (`startup|clear|compact`) runs
  `ocode session ls --brief` in `CLAUDE_PROJECT_DIR`. No stdin needed, so it
  works in ocode too. Prints nothing when no peer is live. `ocode` missing →
  non-zero exit (visible error), never silent.
- `skills/ocode-peers/SKILL.md`: when and how to use each verb, the trust
  rules (never ask the user's agent to approve its own permissions; announce
  every `tell`, `stop`, `pause`), and checking touched files before editing.
- Tests in `tests/test_ocode_peers.py`: manifest/marketplace agreement, hook
  command shape, skill frontmatter.
- Update root README, CLAUDE.md (plugin count and an architecture section).
