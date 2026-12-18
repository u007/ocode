# 06 — Docs and tests

Docs: `docs/concepts/generative-ui-ask.md` (OKF frontmatter, add to `docs/index.md` + `log.md`), a CLAUDE.md invariant block
(kind-tagged single pipeline, spec in tool args, hook in continuation goroutine, model names hooks only, project-hook trust rule,
exclusions). Re-derive any cited `file.go:N` anchors on touched pages.

Go tests: tool validation (caps, bad root, dangling child); static `Definition()` byte-stable; kind round trip through
parse/pending; answer validation rejects; hook success, timeout, non-zero exit, cancel kills the child, result_spec validated;
hook runs outside `as.mu` (a concurrent `/state` read does not block); exclusions list; judge/pulse/peer/rc refusals;
description vs TS catalog drift (reads catalog file component names).
Web tests (vitest): view renders valid spec, error card on invalid spec, dialog submit posts state, `open_link` uses chooser,
inline result view, `pending_asks` reload shows the dialog.
Live check: serve on a private port, headless Chrome via htrcli CDP, drive one `ui_ask` through a gated test.
TODO.md: TUI renderer; hook enable UI in Settings.
