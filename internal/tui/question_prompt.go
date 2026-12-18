package tui

import (
	"encoding/json"
	"fmt"
	"log"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/tool"
)

const questionOtherLabel = "Something else"

func parseQuestionPrompt(content string) ([]tool.QuestionPrompt, bool) {
	_, payload, found := strings.Cut(content, tool.SentinelQuestionPrompt)
	if !found {
		return nil, false
	}
	payload = strings.TrimSpace(payload)
	// Cut at the LAST marker, as server askPayloadBody does: a question or header
	// that quotes the marker text must not truncate its own JSON.
	if wait := strings.LastIndex(payload, tool.SentinelWaitingForUser); wait >= 0 {
		payload = strings.TrimSpace(payload[:wait])
	}
	if payload == "" {
		return nil, false
	}
	var prompts []tool.QuestionPrompt
	if err := json.Unmarshal([]byte(payload), &prompts); err != nil || len(prompts) == 0 {
		return nil, false
	}
	// A kind "ui" element is a model-composed form (ui_ask). The TUI has no
	// renderer for it, so it is not a question and must never open an empty dialog.
	for _, p := range prompts {
		if p.Kind != "" && p.Kind != tool.AskKindQuestion {
			return nil, false
		}
	}
	return prompts, true
}

func renderQuestionTranscriptNotice(prompts []tool.QuestionPrompt) string {
	if len(prompts) == 1 {
		return "❔ " + prompts[0].Header + " — waiting for your answer"
	}
	return fmt.Sprintf("❔ %d questions — waiting for your answers", len(prompts))
}

func (m *model) startQuestionPrompt(toolCallID string, prompts []tool.QuestionPrompt) {
	m.input.Blur()
	m.showQuestionDialog = true
	m.activeTab = tabChat
	m.chatUnread = false
	m.questionToolCallID = toolCallID
	m.questionPrompts = prompts
	m.questionTab = 0
	m.questionCursor = make([]int, len(prompts))
	m.questionSelected = make([]map[int]bool, len(prompts))
	m.questionCustom = make([]string, len(prompts))
	m.questionTextActive = false
	for i := range prompts {
		m.questionSelected[i] = map[int]bool{}
	}
	m.questionInput.Reset()
	// A question dialog is now on screen: the agent must stand its advisor
	// checkpoints down for as long as it stays up.
	m.syncPendingAskFlag()
	m.layout() // shrink the transcript viewport to make room for the dialog
}

// ── question-ask queue ────────────────────────────────────────────────────────
//
// Deliberately the same shape as the permission-ask queue in model.go
// (permAskQueue / queuedPermAsk): one slice on the model, an enqueue-or-show
// helper, and a single promotion site. It is not folded into a shared generic
// type because the two slots carry different payloads (a sub-agent response
// channel vs an /rc bridge slot) and, more importantly, drain differently: a
// permission answer hands its replacement command back to the caller, whereas a
// question answer resumes the agent from inside submitQuestionAnswers. Sharing
// the container would hide that asymmetry rather than remove code.
//
// A question prompt and a permission ask are two independent FIFOs. They do NOT
// block each other: whichever arrives first takes the dialog, and the other
// queues in its own queue. Round order within one batch is preserved because the
// agent hands results to OnMessage in tool-call order.

// questionAskSlotBusy reports whether the question dialog can take the screen.
// rcPendingQuestion is included because an /rc-owned prompt occupies the same
// slot, and showPermDialog because a permission ask shares that single screen
// slot (see permAskSlotBusy) — two simultaneously-open modal dialogs is a TUI
// layout corruption, not a cosmetic overlap.
func (m *model) questionAskSlotBusy() bool {
	return m.showQuestionDialog || m.rcPendingQuestion != nil || m.showPermDialog
}

// showQuestionAsk loads one prompt into the dialog slot and opens the dialog.
func (m *model) showQuestionAsk(q queuedQuestionAsk) {
	m.startQuestionPrompt(q.toolCallID, q.prompts)
	m.parkedQuestion = q.parked
	if q.rc != nil {
		m.rcPendingQuestion = q.rc
	}
}

// enqueueQuestionAsk records a newly arrived prompt. When the dialog slot is free
// the prompt is shown immediately; otherwise it joins the back of
// questionAskQueue and is promoted once the current prompt is answered or
// dismissed. Callers append their own transcript line either way.
func (m *model) enqueueQuestionAsk(q queuedQuestionAsk) {
	if !m.questionAskSlotBusy() {
		m.showQuestionAsk(q)
		return
	}
	log.Printf("[question] prompt dialog busy; queued tool_call_id=%s headers=%d (depth=%d)",
		q.toolCallID, len(q.prompts), len(m.questionAskQueue)+1)
	m.questionAskQueue = append(m.questionAskQueue, q)
	// A queued prompt is still a question the user owes an answer: the agent
	// must stand its advisor checkpoints down for it too.
	m.syncPendingAskFlag()
}

// promoteNextQuestionAsk moves the oldest queued prompt into the dialog slot,
// which the caller must have just freed. Returns false when nothing was waiting.
func (m *model) promoteNextQuestionAsk() bool {
	if len(m.questionAskQueue) == 0 {
		return false
	}
	q := m.questionAskQueue[0]
	m.questionAskQueue = m.questionAskQueue[1:]
	log.Printf("[question] promoting queued prompt tool_call_id=%s (remaining=%d)", q.toolCallID, len(m.questionAskQueue))
	m.showQuestionAsk(q)
	m.renderTranscript()
	m.rerenderTranscriptAndMaybeScroll()
	return true
}

// clearQuestionAskState drops the dialog and every queued prompt. Called wherever
// the transcript is rebuilt from a different session (session load, /new, an /rc
// rewind), and on turn cancel: a prompt names a tool call in the round that
// produced it, so keeping it would collect an answer against a transcript that no
// longer holds that call.
//
// The teardown is conditional on a prompt actually being open. clearQuestionPrompt
// reaches into the question textarea, whose viewport bubbles only allocates once
// startQuestionPrompt has run; tearing down a slot that was never opened nil-derefs
// on a model that never started one (`/new` on a fresh session).
func (m *model) clearQuestionAskState() {
	for _, q := range m.questionAskQueue {
		if q.parked != nil {
			q.parked.deliver(parkedQuestionResult{dismissed: true})
		}
	}
	m.questionAskQueue = nil
	m.rcPendingQuestion = nil
	if m.showQuestionDialog || len(m.questionPrompts) > 0 || m.questionToolCallID != "" {
		m.clearQuestionPrompt()
	}
}

// renderQuestionTabRow renders the question tab strip on exactly one line no wider
// than width. Tabs share the row equally and each header is cut with an ellipsis
// to its share, so a long header or many questions never wraps the row: a wrapped
// row adds height the dialog never budgeted and overflows its box.
func (m *model) renderQuestionTabRow(width int) string {
	const tabChrome = 4 // Padding(0,1) on each side plus the " ✓" answered marker
	share := max(1, width/len(m.questionPrompts)-tabChrome)
	tabs := make([]string, 0, len(m.questionPrompts))
	for i, prompt := range m.questionPrompts {
		label := truncateToWidth(prompt.Header, share)
		if label == "" {
			label = truncateToWidth(fmt.Sprintf("Question %d", i+1), share)
		}
		if m.questionAnswered(i) {
			label += " ✓"
		}
		style := hintStyle.Padding(0, 1)
		if i == m.questionTab {
			style = selectedStyle.Padding(0, 1)
		}
		tabs = append(tabs, style.Render(label))
	}
	return lipgloss.NewStyle().MaxWidth(max(1, width)).MaxHeight(1).Render(lipgloss.JoinHorizontal(lipgloss.Top, tabs...))
}

func (m *model) renderQuestionDialog(width int) string {
	contentWidth := max(1, width-2)
	if len(m.questionPrompts) == 0 {
		return ""
	}
	if m.questionTab < 0 || m.questionTab >= len(m.questionPrompts) {
		m.questionTab = 0
	}
	q := m.questionPrompts[m.questionTab]
	m.clampQuestionCursor()

	var body strings.Builder
	header := m.styles.Header.Render("Question")
	body.WriteString(header)
	body.WriteString("  ")
	body.WriteString(m.renderQuestionTabRow(contentWidth - lipgloss.Width(header) - 2))
	body.WriteString("\n\n")
	body.WriteString(wrapView(q.Question, contentWidth))
	body.WriteString("\n\n")

	if m.questionTextActive {
		body.WriteString(m.styles.Hint.Render("Custom answer"))
		body.WriteString("\n")
		m.questionInput.MaxWidth = max(1, contentWidth-2)
		body.WriteString(m.questionInput.View())
		body.WriteString("\n")
		body.WriteString(m.styles.Hint.Render("Enter submit · Shift+Enter newline · Esc back to options"))
		return lipgloss.NewStyle().Width(contentWidth).MaxWidth(contentWidth).Render(body.String())
	}

	for i := 0; i < questionOptionCount(q); i++ {
		label, desc, custom := questionOption(q, i)
		cursor := "  "
		if i == m.questionCursor[m.questionTab] {
			cursor = "› "
		}
		marker := "○"
		if q.Multiple {
			marker = "[ ]"
			if m.questionSelected[m.questionTab][i] {
				marker = "[x]"
			}
		} else if m.questionSelected[m.questionTab][i] {
			marker = "◉"
		}
		line := fmt.Sprintf("%s%s %s", cursor, marker, label)
		if custom && m.questionCustom[m.questionTab] != "" {
			line += ": " + m.questionCustom[m.questionTab]
		}
		body.WriteString(line)
		if desc != "" {
			body.WriteString(" — ")
			body.WriteString(desc)
		}
		body.WriteString("\n")
	}
	body.WriteString("\n")
	hint := "↑/↓ move · Enter choose · ←/→ question · Esc cancel"
	if q.Multiple {
		hint = "↑/↓ move · Space/Enter toggle · →/Tab confirm · Esc cancel"
	}
	body.WriteString(m.styles.Hint.Render(hint))

	// Submit button
	body.WriteString("\n\n")
	submitCursor := "  "
	if m.questionCursor[m.questionTab] == questionSubmitIndex(q) {
		submitCursor = "› "
	}
	submitStyle := m.styles.Hint
	if m.questionCursor[m.questionTab] == questionSubmitIndex(q) {
		submitStyle = m.styles.Selected
	}
	body.WriteString(submitStyle.Render(submitCursor + "[Submit]"))

	return lipgloss.NewStyle().Width(contentWidth).MaxWidth(contentWidth).Render(body.String())
}

func (m model) handleQuestionKeys(msg tea.KeyPressMsg, tiCmd, vpCmd tea.Cmd) (tea.Model, tea.Cmd) {
	if len(m.questionPrompts) == 0 {
		m.clearQuestionPrompt()
		return m, tea.Batch(tiCmd, vpCmd)
	}

	keyStr := msg.String()
	if m.questionTextActive {
		switch keyStr {
		case "esc":
			m.questionTextActive = false
			m.questionInput.Reset()
			m.renderTranscript()
			return m, nil
		case "enter":
			answer := strings.TrimSpace(m.questionInput.Value())
			if answer == "" {
				return m, nil
			}
			m.questionCustom[m.questionTab] = answer
			m.selectQuestionOption(m.questionTab, questionOtherIndex(m.questionPrompts[m.questionTab]))
			m.questionTextActive = false
			m.questionInput.Reset()
			return m.advanceOrSubmitQuestion()
		}
		var cmd tea.Cmd
		m.questionInput, cmd = m.questionInput.Update(msg)
		return m, cmd
	}

	switch keyStr {
	case "esc":
		m.clearQuestionPrompt()
		m.promoteNextQueuedAsk()
		return m, nil
	case "left", "h":
		m.questionTab = (m.questionTab - 1 + len(m.questionPrompts)) % len(m.questionPrompts)
		m.clampQuestionCursor()
		m.renderTranscript()
		return m, nil
	case "right", "l", "tab":
		m.questionTab = (m.questionTab + 1) % len(m.questionPrompts)
		m.clampQuestionCursor()
		m.renderTranscript()
		return m, nil
	case "up", "k":
		if m.questionCursor[m.questionTab] > 0 {
			m.questionCursor[m.questionTab]--
		}
		return m, nil
	case "down", "j":
		submitIdx := questionSubmitIndex(m.questionPrompts[m.questionTab])
		if m.questionCursor[m.questionTab] < submitIdx {
			m.questionCursor[m.questionTab]++
		}
		return m, nil
	case " ":
		if m.questionCursorIsOther() {
			m.activateQuestionTextInput()
			return m, nil
		}
		m.toggleQuestionSelection(m.questionTab, m.questionCursor[m.questionTab])
		return m, nil
	case "enter":
		if m.questionCursorIsSubmit() {
			return m.submitQuestionAnswers()
		}
		if m.questionCursorIsOther() {
			m.activateQuestionTextInput()
			return m, nil
		}
		q := m.questionPrompts[m.questionTab]
		if q.Multiple {
			m.toggleQuestionSelection(m.questionTab, m.questionCursor[m.questionTab])
			return m, nil
		}
		m.selectQuestionOption(m.questionTab, m.questionCursor[m.questionTab])
		return m.advanceOrSubmitQuestion()
	}

	return m, tea.Batch(tiCmd, vpCmd)
}

func (m *model) activateQuestionTextInput() {
	m.questionTextActive = true
	m.questionInput.SetValue(m.questionCustom[m.questionTab])
	m.questionInput.Focus()
}

func (m *model) clampQuestionCursor() {
	if len(m.questionPrompts) == 0 || m.questionTab < 0 || m.questionTab >= len(m.questionPrompts) {
		return
	}
	// Dialog slice state is allocated by startQuestionPrompt; a direct
	// showQuestionDialog + questionPrompts setup (tests, or any path that
	// skips startQuestionPrompt) must not panic on the next render.
	if len(m.questionCursor) != len(m.questionPrompts) {
		m.questionCursor = make([]int, len(m.questionPrompts))
	}
	if len(m.questionSelected) != len(m.questionPrompts) {
		m.questionSelected = make([]map[int]bool, len(m.questionPrompts))
		for i := range m.questionPrompts {
			m.questionSelected[i] = map[int]bool{}
		}
	}
	if len(m.questionCustom) != len(m.questionPrompts) {
		m.questionCustom = make([]string, len(m.questionPrompts))
	}
	count := questionOptionCount(m.questionPrompts[m.questionTab])
	if count <= 0 {
		m.questionCursor[m.questionTab] = 0
		return
	}
	if m.questionCursor[m.questionTab] < 0 {
		m.questionCursor[m.questionTab] = 0
	}
	submitIdx := questionSubmitIndex(m.questionPrompts[m.questionTab])
	if m.questionCursor[m.questionTab] > submitIdx {
		m.questionCursor[m.questionTab] = submitIdx
	}
}

func (m model) questionCursorIsOther() bool {
	if len(m.questionPrompts) == 0 || m.questionTab < 0 || m.questionTab >= len(m.questionPrompts) {
		return false
	}
	return m.questionCursor[m.questionTab] == questionOtherIndex(m.questionPrompts[m.questionTab])
}

func (m model) questionCursorIsSubmit() bool {
	if len(m.questionPrompts) == 0 || m.questionTab < 0 || m.questionTab >= len(m.questionPrompts) {
		return false
	}
	return m.questionCursor[m.questionTab] == questionSubmitIndex(m.questionPrompts[m.questionTab])
}

func (m *model) selectQuestionOption(qIdx, optionIdx int) {
	if qIdx < 0 || qIdx >= len(m.questionPrompts) {
		return
	}
	if m.questionSelected[qIdx] == nil {
		m.questionSelected[qIdx] = map[int]bool{}
	}
	if m.questionPrompts[qIdx].Multiple {
		m.questionSelected[qIdx][optionIdx] = true
		return
	}
	m.questionSelected[qIdx] = map[int]bool{optionIdx: true}
}

func (m *model) toggleQuestionSelection(qIdx, optionIdx int) {
	if qIdx < 0 || qIdx >= len(m.questionPrompts) {
		return
	}
	if m.questionSelected[qIdx] == nil {
		m.questionSelected[qIdx] = map[int]bool{}
	}
	if !m.questionPrompts[qIdx].Multiple {
		m.selectQuestionOption(qIdx, optionIdx)
		return
	}
	if m.questionSelected[qIdx][optionIdx] {
		delete(m.questionSelected[qIdx], optionIdx)
	} else {
		m.questionSelected[qIdx][optionIdx] = true
	}
}

func (m model) advanceOrSubmitQuestion() (tea.Model, tea.Cmd) {
	if next := m.nextUnansweredQuestion(); next >= 0 {
		m.questionTab = next
		m.renderTranscript()
		return m, nil
	}
	return m.submitQuestionAnswers()
}

func (m model) nextUnansweredQuestion() int {
	for offset := 1; offset <= len(m.questionPrompts); offset++ {
		idx := (m.questionTab + offset) % len(m.questionPrompts)
		if !m.questionAnswered(idx) {
			return idx
		}
	}
	return -1
}

func (m model) questionAnswered(idx int) bool {
	if idx < 0 || idx >= len(m.questionPrompts) || idx >= len(m.questionSelected) {
		return false
	}
	otherIdx := questionOtherIndex(m.questionPrompts[idx])
	for selected := range m.questionSelected[idx] {
		if selected == otherIdx {
			if strings.TrimSpace(m.questionCustom[idx]) != "" {
				return true
			}
			continue
		}
		return true
	}
	return false
}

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

func (m model) submitQuestionAnswers() (tea.Model, tea.Cmd) {
	if p := m.parkedQuestion; p != nil {
		return m.submitParkedQuestion(p)
	}
	payload, _ := json.Marshal(m.buildQuestionAnswerPayload())
	toolMsg := agent.Message{Role: "tool", ToolID: m.questionToolCallID, Content: string(payload)}
	m.messages = append(m.messages, message{
		role: roleAssistant,
		text: "✓ answered question prompt",
		raw:  &toolMsg,
	})
	m.clearQuestionPrompt()
	m.input.Reset()
	m.renderTranscript()
	m.viewport.GotoBottom()
	m.saveSession()
	if m.promoteNextQueuedAsk() {
		// Another ask from the same round still needs an answer. Hold the turn:
		// resuming now would strip the remaining sentinels in
		// buildAgentMessagesSnapshot and turn them into orphan re-executions.
		return m, nil
	}
	if m.agent == nil {
		return m, nil
	}
	return m, m.askAgent()
}

func (m model) buildQuestionAnswerPayload() []questionAnswerPayload {
	out := make([]questionAnswerPayload, 0, len(m.questionPrompts))
	for i, q := range m.questionPrompts {
		out = append(out, questionAnswerPayload{Header: q.Header, Question: q.Question, Answers: m.questionAnswerValues(i)})
	}
	return out
}

// questionAnswerValues lists the picked options of prompt i in option order. A
// picked custom option carries its typed text. Shared by the model-question
// payload and the parked-question answer sets so both read the dialog one way.
func (m model) questionAnswerValues(i int) []questionAnswerValue {
	q := m.questionPrompts[i]
	answers := []questionAnswerValue{}
	for optionIdx := 0; optionIdx < questionOptionCount(q); optionIdx++ {
		if !m.questionSelected[i][optionIdx] {
			continue
		}
		label, _, custom := questionOption(q, optionIdx)
		value := questionAnswerValue{Label: label}
		if custom {
			value.Text = strings.TrimSpace(m.questionCustom[i])
			value.Custom = true
		}
		answers = append(answers, value)
	}
	return answers
}

// buildQuestionAnswerSets is the parked-question twin of buildQuestionAnswerPayload:
// one tool.QuestionAnswerSet per prompt, in prompt order.
func (m model) buildQuestionAnswerSets() []tool.QuestionAnswerSet {
	out := make([]tool.QuestionAnswerSet, 0, len(m.questionPrompts))
	for i, q := range m.questionPrompts {
		values := m.questionAnswerValues(i)
		answers := make([]tool.QuestionAnswer, 0, len(values))
		for _, v := range values {
			answers = append(answers, tool.QuestionAnswer{Label: v.Label, Text: v.Text, Custom: v.Custom})
		}
		out = append(out, tool.QuestionAnswerSet{Header: q.Header, Question: q.Question, Answers: answers})
	}
	return out
}

// submitParkedQuestion answers a parked ask. The answers go straight to the
// waiting asker. No transcript row is written and the agent is not re-stepped:
// the host (the Claude Code turn) owns the continuation.
func (m model) submitParkedQuestion(p *parkedQuestion) (tea.Model, tea.Cmd) {
	answers := m.buildQuestionAnswerSets()
	m.parkedQuestion = nil
	p.deliver(parkedQuestionResult{answers: answers})
	m.clearQuestionPrompt()
	m.promoteNextQueuedAsk()
	return m, nil
}

func (m *model) clearQuestionPrompt() {
	// Closing a parked dialog without an answer (Esc, a turn cancel, a session
	// switch) releases the waiting asker as dismissed. Submit clears parkedQuestion
	// first, so an answered ask is never delivered twice.
	if p := m.parkedQuestion; p != nil {
		m.parkedQuestion = nil
		p.deliver(parkedQuestionResult{dismissed: true})
	}
	m.showQuestionDialog = false
	m.questionToolCallID = ""
	m.questionPrompts = nil
	m.questionTab = 0
	m.questionCursor = nil
	m.questionSelected = nil
	m.questionCustom = nil
	m.questionTextActive = false
	m.questionInput.Reset()
	m.input.Focus()
	// The dialog is closed, but the round may still have queued prompts —
	// re-sync rather than clearing blindly.
	m.syncPendingAskFlag()
	m.layout() // restore viewport height shrunk while the dialog was open
}

func questionOptionCount(q tool.QuestionPrompt) int {
	if questionExistingOtherIndex(q) >= 0 {
		return len(q.Options)
	}
	return len(q.Options) + 1
}

func questionOtherIndex(q tool.QuestionPrompt) int {
	if idx := questionExistingOtherIndex(q); idx >= 0 {
		return idx
	}
	return len(q.Options)
}

func questionOption(q tool.QuestionPrompt, idx int) (label, desc string, custom bool) {
	if idx >= 0 && idx < len(q.Options) {
		opt := q.Options[idx]
		return opt.Label, opt.Description, tool.QuestionOptionIsCustom(opt.Label)
	}
	return questionOtherLabel, "Type your own answer", true
}

func questionExistingOtherIndex(q tool.QuestionPrompt) int {
	for i, opt := range q.Options {
		if tool.QuestionOptionIsCustom(opt.Label) {
			return i
		}
	}
	return -1
}

func questionSubmitIndex(q tool.QuestionPrompt) int {
	return questionOptionCount(q)
}

// maybeDispatchQuestionJudge asks the question judge to answer the open dialog on
// the user's behalf. Callers invoke it only when a turn ended without error. RC
// prompts are excluded because the remote client owns that dialog. Returns false
// when no call was made, including when a judge call is already in flight.
func (m *model) maybeDispatchQuestionJudge() bool {
	if !m.questionJudgeEligible() {
		return false
	}
	agentMsgs, _ := m.buildAgentMessagesSnapshot()
	return m.agent.AutoContinueQuestionJudgeAsync(agentMsgs, m.questionToolCallID, m.questionPrompts, m.autoContinueActions)
}

// questionJudgeEligible reports whether the open question dialog may be judged.
// It is the dispatch gate. A verdict re-checks it when it lands, so a dialog the
// user has touched, a chain at its cap, or a second ask waiting never gets an
// answer on the user's behalf.
func (m *model) questionJudgeEligible() bool {
	return m.agent != nil && m.showQuestionDialog && m.questionToolCallID != "" && len(m.questionPrompts) > 0 &&
		m.rcPendingQuestion == nil && !m.showPermDialog && (m.autoContinueEnabled || m.goalEvaluable()) &&
		m.autoContinueCount < autoContinueMaxChain && len(m.questionAskQueue) == 0 && len(m.permAskQueue) == 0 &&
		m.questionDialogUntouched()
}

// questionJudgeStillApplies is the verdict-time gate. A verdict may act only on
// the dialog it judged, while the session is idle and still eligible.
func (m *model) questionJudgeStillApplies(toolCallID string) bool {
	return m.questionToolCallID == toolCallID && !m.streaming && !m.questionTextActive &&
		len(m.pendingCompactUIIdx) == 0 && m.questionJudgeEligible()
}

// questionDialogUntouched reports whether the user has made no selection and
// typed no custom answer in the open dialog.
func (m *model) questionDialogUntouched() bool {
	for _, picked := range m.questionSelected {
		for _, on := range picked {
			if on {
				return false
			}
		}
	}
	for _, text := range m.questionCustom {
		if strings.TrimSpace(text) != "" {
			return false
		}
	}
	return true
}

// questionJudgeSelections maps the judge's answers onto the open dialog's option
// indexes without changing model state. It fails closed: every prompt needs an
// answer set, a single-select prompt takes exactly one option, and one label that
// matches no non-custom option rejects the whole verdict. No prompt is left
// partly answered.
func (m *model) questionJudgeSelections(answers []tool.QuestionAnswerSet) ([]map[int]bool, bool) {
	if len(answers) != len(m.questionPrompts) {
		return nil, false
	}
	selections := make([]map[int]bool, len(m.questionPrompts))
	for i, q := range m.questionPrompts {
		set := answers[i]
		if len(set.Answers) == 0 || (!q.Multiple && len(set.Answers) != 1) {
			return nil, false
		}
		picked := make(map[int]bool, len(set.Answers))
		for _, ans := range set.Answers {
			idx, found := questionOptionIndexByLabel(q, ans.Label)
			if !found {
				return nil, false
			}
			picked[idx] = true
		}
		selections[i] = picked
	}
	return selections, true
}

// questionOptionIndexByLabel finds the non-custom option of q whose label matches
// label, ignoring case and surrounding space. It reports false for an empty label,
// a label matching no option, and a custom option.
func questionOptionIndexByLabel(q tool.QuestionPrompt, label string) (int, bool) {
	want := strings.TrimSpace(label)
	if want == "" {
		return 0, false
	}
	for idx := 0; idx < questionOptionCount(q); idx++ {
		optLabel, _, custom := questionOption(q, idx)
		if custom {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(optLabel), want) {
			return idx, true
		}
	}
	return 0, false
}
