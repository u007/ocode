package server

import (
	"encoding/json"
	"log"
	"log/slog"
	"net/http"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/tool"
)

// QuestionEvent is the `question` SSE frame emitted on the session mirror when
// the agent pauses on a question-family ask. It carries the raw
// tool.QuestionPrompt list (header/question/options/multiple) and the tool-call
// ID, which doubles as the request id the browser echoes back to answer. The
// "Something else" free-text option is NOT included here — the client adds it
// automatically, exactly as the TUI does (see questionOtherIndex in
// internal/tui/question_prompt.go).
//
// A model-composed UI ask (ui_ask) is the same frame with a single element whose
// Kind is "ui"; its spec and hook are on that element (see parseUIAsk).
type QuestionEvent struct {
	RequestID string                `json:"request_id"`
	Questions []tool.QuestionPrompt `json:"questions"`
}

// questionAnswerPayload mirrors the JSON the TUI writes back as the `question`
// tool result (internal/tui/question_prompt.go). The server re-marshals the
// answers the browser sends into this exact shape so the model receives an
// identical tool result regardless of which UI answered.
type questionAnswerPayload struct {
	Header   string                `json:"header,omitempty"`
	Question string                `json:"question"`
	Answers  []questionAnswerValue `json:"answers"`
}

type questionAnswerValue struct {
	Label  string `json:"label"`
	Text   string `json:"text,omitempty"`
	Custom bool   `json:"custom,omitempty"`
}

// askPayloadBody returns the payload of a question-family ask: everything after
// the QUESTION_PROMPT sentinel and before the waiting marker. The marker is cut
// at its LAST occurrence, so a spec or question that quotes the marker text
// cannot truncate its own JSON.
func askPayloadBody(content string) (string, bool) {
	_, payload, found := strings.Cut(content, tool.SentinelQuestionPrompt)
	if !found {
		return "", false
	}
	payload = strings.TrimSpace(payload)
	if wait := strings.LastIndex(payload, tool.SentinelWaitingForUser); wait >= 0 {
		payload = strings.TrimSpace(payload[:wait])
	}
	if payload == "" {
		return "", false
	}
	return payload, true
}

// parseQuestionAsk extracts the QuestionPrompt list from a paused `question`
// tool result. Mirrors the TUI's parseQuestionPrompt so both UIs read the same
// payload. It returns false for a ui ask: a ui element is not a question, and a
// question-only consumer must never render one as an empty dialog.
func parseQuestionAsk(content string) ([]tool.QuestionPrompt, bool) {
	payload, ok := askPayloadBody(content)
	if !ok || payload[0] != '[' {
		return nil, false
	}
	var prompts []tool.QuestionPrompt
	if err := json.Unmarshal([]byte(payload), &prompts); err != nil || len(prompts) == 0 {
		return nil, false
	}
	for _, p := range prompts {
		if p.Kind != "" && p.Kind != tool.AskKindQuestion {
			return nil, false
		}
	}
	return prompts, true
}

// parseUIAsk extracts the element of a kind "ui" ask. A ui ask's payload is the
// same JSON array with exactly one element, whose kind is "ui" and which carries
// the spec, hook and submit label. It returns false for a question. The spec is
// not validated here: a stored ask must still show its error when the spec is
// bad, and answers are validated against it before anything runs.
func parseUIAsk(content string) (tool.QuestionPrompt, bool) {
	payload, ok := askPayloadBody(content)
	if !ok || payload[0] != '[' {
		return tool.QuestionPrompt{}, false
	}
	var prompts []tool.QuestionPrompt
	if err := json.Unmarshal([]byte(payload), &prompts); err != nil || len(prompts) != 1 || prompts[0].Kind != tool.AskKindUI {
		return tool.QuestionPrompt{}, false
	}
	return prompts[0], true
}

// isUIAskEvent reports whether a question-family event is a ui ask.
func isUIAskEvent(ev QuestionEvent) bool {
	return len(ev.Questions) == 1 && ev.Questions[0].Kind == tool.AskKindUI
}

// parseAskEvent builds the SSE/pending-ask event for an unanswered
// question-family ask, whatever its kind.
func parseAskEvent(requestID, content string) (QuestionEvent, bool) {
	if prompts, ok := parseQuestionAsk(content); ok {
		return QuestionEvent{RequestID: requestID, Questions: prompts}, true
	}
	ui, ok := parseUIAsk(content)
	if !ok {
		return QuestionEvent{}, false
	}
	return QuestionEvent{RequestID: requestID, Questions: []tool.QuestionPrompt{ui}}, true
}

// askKindOf reports the kind of an unanswered question-family ask: "question",
// "ui", or "" when content is not an ask whose payload parses. A dismissed prompt
// is "" because its sentinel is gone; see HandleAnswerQuestion.
func askKindOf(content string) string {
	if !isQuestionAsk(content) {
		return ""
	}
	if _, ok := parseQuestionAsk(content); ok {
		return tool.AskKindQuestion
	}
	if _, ok := parseUIAsk(content); ok {
		return tool.AskKindUI
	}
	return ""
}

// isQuestionAsk reports whether a tool result is an unanswered question-family
// ask of either kind (still carrying the waiting-for-user sentinel). The shared
// sentinel is what lets the question path, the pending-ask scan, the dismissal
// and the advisor/goal gates treat a ui ask exactly like a question.
func isQuestionAsk(content string) bool {
	return strings.HasPrefix(content, tool.SentinelQuestionPrompt) &&
		strings.Contains(content, tool.SentinelWaitingForUser)
}

// tailIsQuestionAsk reports whether the most recent tool-call round still has
// an unresolved question-family ask anywhere in it. Mirror of tailIsPermissionAsk
// in run_states.go — see trailingToolRunStart for why the whole round (not
// just the literal last message) must be scanned.
func tailIsQuestionAsk(msgs []agent.Message) bool {
	for i := trailingToolRunStart(msgs); i < len(msgs); i++ {
		if isQuestionAsk(msgs[i].Content) {
			return true
		}
	}
	return false
}

// dismissOpenQuestions rewrites every unanswered question-family ask in the
// trailing tool round to tool.QuestionDismissedResult. A user row appended after
// an open ask moves it off the tail, so applyQuestionAnswer and the pending-ask
// scan can never resolve it again and it would stay "unanswered" forever. Sending
// a new message therefore dismisses the open question. The caller holds as.mu.
func (h *Handler) dismissOpenQuestions(sessionID string, as *agentSession) {
	var asks []int
	for i := trailingToolRunStart(as.messages); i < len(as.messages); i++ {
		if isQuestionAsk(as.messages[i].Content) {
			asks = append(asks, i)
		}
	}
	h.dismissQuestionsAt(sessionID, as, asks)
}

// dismissQuestionsAt rewrites each question-family ask at idxs to
// tool.QuestionDismissedResult, mirrors each rewritten row to disk, and tells
// every watcher. One place owns the persist-and-notify contract so the bulk
// (a typed message) and single (Esc) dismissals cannot drift. The caller holds
// as.mu and idxs index as.messages.
func (h *Handler) dismissQuestionsAt(sessionID string, as *agentSession, idxs []int) {
	if len(idxs) == 0 {
		return
	}
	working := append([]agent.Message(nil), as.messages...)
	for _, i := range idxs {
		working[i].Content = tool.QuestionDismissedResult
		h.rewriteAskResult(sessionID, working, i)
	}
	as.messages = working
	// The request_id lets a client that shows more than one question round drop
	// only the resolved one; `messages` replaces the raw sentinel on screen.
	for _, i := range idxs {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "question_resolved",
			Data:      map[string]string{"request_id": working[i].ToolID},
		})
	}
	h.broadcastEvent(SSEEvent{SessionID: sessionID, Event: "messages", Data: as.messages})
}

// applyQuestionAnswer replaces the pending question-family ask (a tool result at
// the tail whose ToolID matches requestID) with the answer JSON, in place. It
// returns true when a matching unanswered ask was found. A dismissed prompt
// (tool.QuestionDismissedResult) is answerable too while it is still the tail,
// because the transcript card can reopen it; the answer then replaces the
// dismissal. Replacing in place — rather than appending a second tool result
// like the TUI does and relying on session sanitisation — keeps exactly one
// tool result per tool_use_id, which the re-Step sends straight to the provider
// without a duplicate-id 400.
func applyQuestionAnswer(msgs []agent.Message, requestID, answerJSON string) bool {
	if len(msgs) == 0 {
		return false
	}
	last := &msgs[len(msgs)-1]
	if last.Role != "tool" || last.ToolID != requestID || (!isQuestionAsk(last.Content) && !tool.QuestionDismissed(last.Content)) {
		return false
	}
	last.Content = answerJSON
	return true
}

// HandleDismissQuestion cancels a pending question-family prompt without
// answering it. Body: {request_id, session_id?}. This is the web/desktop
// equivalent of the TUI's Esc-to-cancel on a question dialog: the sentinel tool
// result is rewritten in place with tool.QuestionDismissedResult, so the
// transcript stops reading as a pending ask (the dialog will not reopen on
// reload/reconcile, tailIsQuestionAsk goes false, and pending_asks drops it) and
// the model still sees that the question went unanswered on its next turn.
//
// Unlike HandleAnswerQuestion this does NOT re-Step the agent: there is no
// answer to act on, so the session simply goes idle and the user's next message
// starts an ordinary turn. Re-stepping would spend a model round-trip narrating
// a non-answer and could raise a fresh ask the user must dismiss again. The
// dismissed result can still be answered from the transcript card while it is
// the trailing tool round (see HandleAnswerQuestion); that answer rewrites the
// stored dismissal row too (session.RewriteAskResultForDir accepts it).
//
// In /rc bridge mode the dismissal is forwarded to the TUI (which owns the
// agent and its own dialog), mirroring HandleAnswerQuestion.
func (h *Handler) HandleDismissQuestion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RequestID string `json:"request_id"`
		SessionID string `json:"session_id,omitempty"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.RequestID == "" {
		writeError(w, http.StatusBadRequest, "request_id is required")
		return
	}
	// Trace which caller dismissed (dialog button, Pulse write tool, other).
	// A Pulse request is in-process (pulseCall): it has no RemoteAddr, so
	// isPulseOrigin is what identifies it. User-Agent and Referer are not
	// logged: a Referer can carry a URL with tokens or paths.
	slog.Info("question dismiss", "session", req.SessionID, "request_id", req.RequestID,
		"pulse", isPulseOrigin(r), "remote", r.RemoteAddr)

	// A question parked by a live agent turn (the Claude Code bridge) is
	// answered here WITHOUT as.mu: the turn holds that lock while it waits.
	owner, parkedAs, parked, stale := h.parkedQuestionFor(req.SessionID, req.RequestID)
	if parked != nil {
		h.resolveParkedQuestion(w, owner, parkedAs, req.RequestID, childQuestionOutcome{dismissed: true})
		return
	}
	if stale {
		writeError(w, http.StatusNotFound, "no pending question found for request_id")
		return
	}

	if rc := h.RCBridge(); rc != nil {
		// The TUI owns the agent and its question dialog; forward the dismissal
		// so it clears its own dialog and rewrites its transcript. No
		// server-side broadcast here — the TUI broadcasts question_resolved
		// itself once it applies the dismissal (same as the answer path).
		if !rc.SendResolution(RCResolution{RequestID: req.RequestID, Dismiss: true}) {
			writeError(w, http.StatusServiceUnavailable, "resolve channel full; try again")
			return
		}
		writeJSON(w, http.StatusOK, ChatResponse{})
		return
	}

	// Locate the session whose pending question matches request_id. Prefer the
	// explicit session_id; otherwise scan (tool-call IDs are unique). The
	// session comes back with its lock held, so the tail cannot be dismissed
	// out from under us by a racing answer.
	as, sessID, busy := h.findPendingSession(req.SessionID, req.RequestID, func(m agent.Message) bool {
		return m.Role == "tool" && isQuestionAsk(m.Content)
	})
	if busy {
		writeSessionBusy(w)
		return
	}
	if as == nil {
		writeError(w, http.StatusNotFound, "no pending question found for request_id")
		return
	}
	defer as.mu.Unlock()

	askIdx := -1
	for i := trailingToolRunStart(as.messages); i < len(as.messages); i++ {
		if as.messages[i].ToolID == req.RequestID && isQuestionAsk(as.messages[i].Content) {
			askIdx = i
			break
		}
	}
	if askIdx < 0 {
		writeError(w, http.StatusConflict, "question already answered, dismissed, or superseded")
		return
	}

	h.dismissQuestionsAt(sessID, as, []int{askIdx})

	writeJSON(w, http.StatusOK, ChatResponse{SessionID: sessID, Model: as.model})
}

// answersAbsent reports whether the request body carried no answers value, or
// an explicit null. Both are the same "answers is required" refusal.
func answersAbsent(raw json.RawMessage) bool {
	t := strings.TrimSpace(string(raw))
	return t == "" || t == "null"
}

// decodeQuestionAnswers parses the answers of a question-kind ask. A ui answer is
// an object and is refused here, so the parked and bridged paths, which can only
// resolve questions, never receive one.
func decodeQuestionAnswers(w http.ResponseWriter, raw json.RawMessage) ([]questionAnswerPayload, bool) {
	var answers []questionAnswerPayload
	if err := json.Unmarshal(raw, &answers); err != nil || answers == nil {
		writeError(w, http.StatusBadRequest, "answers must be a list of question answers")
		return nil, false
	}
	return answers, true
}

// resumeWithAnswer applies answerJSON to the pending ask at the tail of the
// session and resumes the turn. The caller holds as.mu. It returns false, with
// the lock still held, when the ask is no longer the tail.
func (h *Handler) resumeWithAnswer(sessID string, as *agentSession, requestID, answerJSON, display string) bool {
	working := append([]agent.Message(nil), as.messages...)
	if !applyQuestionAnswer(working, requestID, answerJSON) {
		return false
	}
	if display != "" {
		// The model reads the truncated answerJSON. The web shows the whole result.
		working[len(working)-1].DisplayContent = display
	}
	h.publishAndContinue(sessID, as, working, requestID)
	return true
}

// publishAndContinue mirrors the answered tail to disk, publishes the transcript
// and hands the held lock to the continuation. The caller holds as.mu and has
// already written the answer into working's tail.
func (h *Handler) publishAndContinue(sessID string, as *agentSession, working []agent.Message, requestID string) {
	// Mirror the answered sentinel onto disk before anything else persists
	// this transcript (see rewriteAskResult).
	h.rewriteAskResult(sessID, working, len(working)-1)

	// Publish the answered transcript immediately, before the continuation
	// runs, so the web/desktop transcript shows the Q&A even for hydrated
	// asks where the client's optimistic echo is a no-op.
	as.messages = working
	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "messages", Data: as.messages})

	// The continuation runs off the request goroutine so the endpoint can
	// acknowledge with 202 immediately. Step can run for minutes; holding the
	// connection (and the browser's await) for its whole duration is what made
	// the ask dialog's submit look hung with no result. The dialog already
	// dismisses on the question_resolved frame broadcast first; the local
	// answer echo no longer waits for the turn to finish either.
	h.dispatchAskContinuation(sessID, as, func() {
		h.continueAnsweredAsk(sessID, as, working, requestID)
	})
}

// continueAnsweredAsk re-runs the agent on an answered transcript. It runs on the
// continuation goroutine, which holds as.mu. The answer is already in working.
func (h *Handler) continueAnsweredAsk(sessID string, as *agentSession, working []agent.Message, requestID string) {
	h.wireHeadlessAgentCallbacks(sessID, as.agent)
	h.wireLivePersist(sessID, as, working)
	// Mirrors runTurn: turnActive true only while Step actually runs, so a
	// reload during this continuation's streaming can buffer/replay it too
	// (see appendLiveFrame) instead of only covering the turn's first Step.
	h.sessions.setTurnActive(sessID, true)
	// Step can run for minutes. Publish heartbeats for its duration or the
	// web client's stall watchdog marks the still-running continuation
	// "stalled" (see startTurnHeartbeat). The stop defer is declared last so it
	// runs first, keeping the existing drain/setTurnActive(false) order intact.
	defer h.sessions.setTurnActive(sessID, false)
	// A close that arrived while this continuation was running (turnActive
	// true) could not release the agent mid-Step; drain the marker once the
	// continuation unwinds, exactly like the permission-resolve path.
	defer h.drainPendingClose(sessID)
	stopHeartbeat := h.startTurnHeartbeat(sessID)
	defer stopHeartbeat()
	// Live agent-loop activity for the web/desktop status bar, same as runTurn
	// (a no-op when a TUI bridge owns the feed). Declared last so it runs first.
	stopActivity := h.startAgentActivityBroadcast(sessID, as.agent)
	defer stopActivity()
	// Emit turn_started for this continuation round, exactly like runTurn. The
	// client normally preserves its turnActive flag across the ask pause, but a
	// reload or a stale turn_done can clear it — and then the re-Step would be
	// invisible (no running indicator) until the terminal messages/turn_done
	// frames land. turn_started re-arms it.
	h.publishTurnStarted(sessID, as.model)

	// Tell every watcher the dialog can be dismissed NOW — before the
	// continuation round. The answer is already applied in `working`; a slow
	// model round-trip must not keep the web/desktop dialog on screen (same
	// ordering as HandleResolvePermission).
	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "question_resolved", Data: map[string]string{"request_id": requestID}})

	resp, err := as.agent.Step(working)
	if err != nil {
		log.Printf("serve error: question answer step: %v", err)
		// The answer is already in `working`; keep it (plus any rounds Step
		// completed) so a failed continuation does not discard the exchange.
		h.commitPartialTranscript(sessID, as, working, resp, true)
		h.broadcastEvent(SSEEvent{
			SessionID: sessID,
			Event:     "error",
			Data:      map[string]string{"error": err.Error()},
		})
		return
	}

	as.messages = append(append([]agent.Message(nil), working...), resp...)

	h.persistTurnTranscript(sessID, as, len(working), "question-continuation")

	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "messages", Data: as.messages})
	h.broadcastEvent(SSEEvent{SessionID: sessID, Event: "turn_done", Data: DoneEvent{SessionID: sessID, Model: as.model}})

	// Post-turn auto-compaction check (mirrors runTurn).
	as.agent.MaybeCompactAsync(as.messages)
	// Wake any queued-message drainer now that the session is idle again.
	h.scheduleQueueDrain(sessID)
}

// HandleAnswerQuestion resolves a pending question-family prompt raised by the
// agent and continues the turn. Body: {request_id, session_id?, answers}. A
// question's answers are a list of question answers; a ui ask's answers are an
// object of state values (see handler_ui_ask.go). The kind comes from the
// transcript row, never from the body, and a body of the wrong shape for its
// row is refused.
//
// A question mirrors the TUI answer path (submitQuestionAnswers): inject the
// selected answers as the question tool result, then re-run the agent. A
// dismissed prompt (tool.QuestionDismissedResult) is answerable too while it is
// the trailing tool round, so the transcript card can reopen it. A dismissed
// prompt has lost its kind, so it accepts only question-shaped answers.
//
// In /rc bridge mode the TUI owns the agent and its own question dialog, so the
// answers are forwarded over the bridge as RCResolution{Answers} and the TUI
// applies them to its dialog (it broadcasts question_resolved itself). Only
// question answers can be bridged: the TUI never runs ui tools. Headless serve
// mode, where the server owns the agent, resolves and continues inline.
func (h *Handler) HandleAnswerQuestion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		RequestID string          `json:"request_id"`
		SessionID string          `json:"session_id,omitempty"`
		Answers   json.RawMessage `json:"answers"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.RequestID == "" {
		writeError(w, http.StatusBadRequest, "request_id is required")
		return
	}
	if answersAbsent(req.Answers) {
		writeError(w, http.StatusBadRequest, "answers is required")
		return
	}

	// A question parked by a live agent turn (the Claude Code bridge) is
	// answered here WITHOUT as.mu: the turn holds that lock while it waits, so
	// the fall-through below would pin this request for the whole park.
	owner, parkedAs, parked, stale := h.parkedQuestionFor(req.SessionID, req.RequestID)
	if parked != nil {
		answers, ok := decodeQuestionAnswers(w, req.Answers)
		if !ok {
			return
		}
		h.resolveParkedQuestion(w, owner, parkedAs, req.RequestID, childQuestionOutcome{answers: questionAnswerSetsFromPayload(answers)})
		return
	}
	if stale {
		writeError(w, http.StatusNotFound, "no pending question found for request_id")
		return
	}

	if rc := h.RCBridge(); rc != nil {
		// A ui ask of a session this server runs is answered by the user in the web
		// app, never forwarded: the TUI has no such form and would apply the list
		// to nothing, so the web answer would be lost. The kind is read from the
		// transcript, never from the body. An empty session id scans every session
		// and refuses only a ui match; a busy session blocks the answer only when
		// it is named.
		isUI, busy := h.pendingAskIsUI(req.SessionID, req.RequestID)
		if isUI {
			writeError(w, http.StatusBadRequest, uiAskAnswerRefusal)
			return
		}
		if busy && req.SessionID != "" {
			writeSessionBusy(w)
			return
		}
		// TUI session bridged: forward the answers to the TUI's RC bridge, which
		// owns the agent and its question dialog. Preserve every selected answer
		// (multi-select questions) instead of collapsing to the first.
		answers, ok := decodeQuestionAnswers(w, req.Answers)
		if !ok {
			return
		}
		if !rc.SendResolution(RCResolution{RequestID: req.RequestID, Answers: questionAnswerSetsFromPayload(answers)}) {
			writeError(w, http.StatusServiceUnavailable, "resolve channel full; try again")
			return
		}
		// No server-side dismissal broadcast here — same reasoning as the
		// permission resolve bridge path: the bridged web client listens on
		// the TUI's bridge channel, and the TUI broadcasts question_resolved
		// itself when the answers are applied.
		writeJSON(w, http.StatusOK, ChatResponse{})
		return
	}

	// A dismissed question is a "come back later" state: it may be answered
	// after a server restart, when its session is no longer in h.agents. Its
	// tool result is plain prose, so the transcript survives a session load
	// (unlike a live sentinel), and loading it here lets findPendingSession see
	// it. This runs only on the answer path; dismissing never loads a session.
	if req.SessionID != "" {
		if _, err := h.getOrCreateAgentSession(req.SessionID); err != nil {
			log.Printf("serve: question answer: load session %s: %v", req.SessionID, err)
			writeError(w, http.StatusNotFound, "no pending question found for request_id")
			return
		}
	}

	// Locate the session whose pending question matches request_id. Prefer the
	// explicit session_id; otherwise scan (tool-call IDs are unique). The
	// session comes back with its lock held, so the tail cannot be answered out
	// from under us by a racing request. On success the lock is handed to the
	// background continuation (dispatchAskContinuation); every error path below
	// must therefore unlock as.mu explicitly.
	as, sessID, busy := h.findPendingSession(req.SessionID, req.RequestID, func(m agent.Message) bool {
		return m.Role == "tool" && (isQuestionAsk(m.Content) || tool.QuestionDismissed(m.Content))
	})
	if busy {
		writeSessionBusy(w)
		return
	}
	if as == nil {
		writeError(w, http.StatusNotFound, "no pending question found for request_id")
		return
	}
	if len(as.messages) == 0 || as.messages[len(as.messages)-1].ToolID != req.RequestID {
		as.mu.Unlock()
		writeError(w, http.StatusConflict, "question already answered or superseded")
		return
	}

	var answerJSON, answerDisplay string
	tail := as.messages[len(as.messages)-1]
	switch askKindOf(tail.Content) {
	case tool.AskKindUI:
		ui, _ := parseUIAsk(tail.Content)
		values, err := validateUIAnswers(ui.Spec, req.Answers)
		if err != nil {
			as.mu.Unlock()
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if ui.Hook != "" {
			// The hook runs outside as.mu and the lock is released here; the
			// stage re-locks and resumes the turn with the hook's result.
			model := as.model
			if err := h.startUIAskHook(sessID, as, req.RequestID, ui, values); err != nil {
				writeError(w, http.StatusConflict, err.Error())
				return
			}
			writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: sessID, Model: model})
			return
		}
		// No hook: the answer is vetted like a hook-path answer, minus the content
		// guard, which reads only hook output. Redaction and the tool-output budget
		// run here under as.mu, synchronously: both are local (no model or network
		// call; the budget may write one bounded file). The guard can call a model,
		// so it does not run on this path.
		recorded, display, err := recordUIAskResult(r.Context(), as.agent, req.RequestID, values, nil)
		if err != nil {
			log.Printf("serve error: ui answer %s: finalize result: %v", req.RequestID, err)
		}
		answerJSON, answerDisplay = recorded, display
	default:
		// A question, or a dismissed prompt that keeps its question shape.
		answers, ok := decodeQuestionAnswers(w, req.Answers)
		if !ok {
			as.mu.Unlock()
			return
		}
		encoded, err := json.Marshal(answers)
		if err != nil {
			as.mu.Unlock()
			writeError(w, http.StatusBadRequest, "answers are not serializable")
			return
		}
		answerJSON = string(encoded)
	}

	model := as.model
	if !h.resumeWithAnswer(sessID, as, req.RequestID, answerJSON, answerDisplay) {
		as.mu.Unlock()
		writeError(w, http.StatusConflict, "question already answered or superseded")
		return
	}
	writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: sessID, Model: model})
}
