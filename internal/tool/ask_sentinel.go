package tool

import "strings"

// UnansweredAsk reports whether a tool result is an ask the user has not
// answered yet — a permission request or a question prompt. An answered ask has
// its sentinel content replaced in place (or rewritten as
// QuestionDismissedResult on a dismissal), so a resolved ask stops matching.
//
// This is the canonical predicate for "a dialog is on screen". It lives in
// internal/tool, next to the sentinels themselves, because both
// internal/agent (which cannot import internal/session — session imports agent)
// and internal/session need it and internal/tool imports neither.
//
// It deliberately does NOT match a tool result that merely MENTIONS
// WAITING_FOR_USER_RESPONSE (a grep hit on agent.go, say): only the `question`
// tool writes that marker, and it always writes it alongside
// SentinelQuestionPrompt. Requiring the prefix keeps this predicate in step
// with what the desktop/web app actually renders from the sentinel, so a gate
// keyed on it can never disagree with "is there a dialog open".
func UnansweredAsk(content string) bool {
	if strings.HasPrefix(content, SentinelPermissionAsk) {
		return true
	}
	return strings.HasPrefix(content, SentinelQuestionPrompt) &&
		strings.Contains(content, SentinelWaitingForUser)
}

// QuestionDismissed reports whether a tool result is a question prompt the user
// cancelled without answering: the in-place rewrite of the sentinel to
// QuestionDismissedResult. Surrounding whitespace is ignored.
//
// internal/server and internal/session both need this check, and each would
// otherwise carry its own copy of the comparison.
func QuestionDismissed(content string) bool {
	return strings.TrimSpace(content) == QuestionDismissedResult
}

// UIAnswerHookRunningResult is the tool result an answered ui ask holds while its
// answer hook runs. The sentinel is replaced right away, so the ask is no longer
// pending (no dialog reopens on reload) and no second answer can land. The hook
// stage later replaces it with the final {answers, hook} result, or with
// ToolCancelledResult when Stop arrives. It is plain prose, so it carries no
// sentinel prefix.
const UIAnswerHookRunningResult = "The user submitted the form. Its answer hook is running; the result follows."

// UIAnswerHookRunning reports whether a tool result is the interim result of a ui
// ask whose answer hook is still running. Only the exact text matches, so a
// stored row can be rewritten to this and no other prose.
func UIAnswerHookRunning(content string) bool {
	return strings.TrimSpace(content) == UIAnswerHookRunningResult
}

// UIAnswerHookLostResult replaces an interim UIAnswerHookRunningResult whose hook
// result could never be recorded: the session went busy past the wait, was
// superseded, or was reloaded from disk after a restart. Without it the row would
// keep saying "the result follows" forever. It is plain prose, so it carries no
// sentinel prefix. A live superseded row appends the vetted answers after it.
const UIAnswerHookLostResult = "The user submitted the form, but its answer hook's result could not be recorded, so the hook's output is not available."
