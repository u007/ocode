# 05 — Where ui tools must not reach, and who must not answer

- TUI (this slice has no renderer): exclude `ui_ask` and `ui_render` from the TUI toolset so no turn pauses with nothing to answer.
  Add a TODO.md entry for a TUI renderer.
- Headless `run` (`internal/runcli/run.go:254`) and `/btw` (`BtwExcludedTools`, `agent/ask.go`): exclude.
- Sub-agents: add both to `mainAgentOnlyTools` (`agent/subagent.go`).
- Auto-continue question judge (`autocontinue_question_typesafe.go`) and its host hooks: never answer kind `ui`. Test.
- Pulse `question_answer`, peer `OpTool`, `/rc` bridge, `parkedQuestionFor`: refuse kind `ui`. Test each refusal.
- Advisor/goal pending-ask gates (`messagesHavePendingAsk`): must treat ui asks as pending. Test.
