package agent

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// Typesafe auto-continue triage question keys. The verdict question picks the
// next action and decides; the reason question is advisory except for the two
// awaiting_* reasons (Jev cannot write prose, so it picks a typed category
// explaining the verdict).
const (
	typesafeAutoContinueVerdictKey  = "verdict"
	typesafeAutoContinueReasonKey   = "reason"
	typesafeAutoContinueTodoItemKey = "todo_item"
	// typesafeAutoContinueTodoNoneChoice is the todo_item answer for "no target".
	// It cannot collide with an item id: ids are t<N>.
	typesafeAutoContinueTodoNoneChoice = "none"
)

// autoContinueMinConfidenceDefault is the TypeSafe confidence floor for a
// resume-class auto-continue action. It is deliberately LOWER than the shared
// permission floor (autoJudgeMinConfidenceDefault = 0.80): resuming is
// low-stakes and reversible (the chain is bounded at AutoContinueChainCap and
// one extra LLM round is cheap), whereas an auto-granted tool call is not.
// TypeSafe's own guidance is explicit that "a confidence threshold is not one
// number" and that the threshold should scale with the consequences of getting
// it wrong.
//
// Reusing the permission floor here was a real defect: Jev's `confidence` is a
// distribution-shape statistic that runs systematically below the selected
// option's `probabilities[choice]`, so legitimate mid-task cutoff verdicts
// (confidence 0.6-0.8 with p(choice) >= 0.85) were failed closed and the turn
// silently ended. 0.6 sits just above TypeSafe's "genuinely unsure" boundary
// (confidence < 0.5 => do not act) while still rejecting coin-flip verdicts.
const autoContinueMinConfidenceDefault = 0.6

// autoContinueAnswerMinConfidence is the floor for an answer-class action
// (proceed/skip/reject): the judge is answering the assistant's question ON
// THE USER'S BEHALF, which is a grant-like act, so it uses the permission
// default rather than the cheap resume floor. Deliberately the constant, not
// resolveAutoJudgeMinConfidence(): a user who raised the permission floor for
// tool calls has not said anything about auto-answers, and a lower configured
// permission floor must not loosen this one.
const autoContinueAnswerMinConfidence = autoJudgeMinConfidenceDefault

// resolveAutoContinueMinConfidence returns the confidence floor for a
// resume-class auto-continue action. Per the risk-scaling rule above it is
// intentionally decoupled from permissions.auto.min_confidence — that key
// remains the high-stakes permission/discovery floor, and overloading it here
// was what suppressed low-confidence-but-correct resumes.
func (a *Agent) resolveAutoContinueMinConfidence() float64 {
	return autoContinueMinConfidenceDefault
}

// Resume prompts shared by every host (TUI, headless server). The step-limit
// variant explicitly countermands the cutoff's "stop using tools and
// summarise" instruction, which is otherwise the most recent one in the
// transcript, or the model re-summarises instead of resuming.
const (
	AutoContinueResumePrompt    = "Continue the task from where you left off; do not just repeat any previous summary."
	AutoContinueStepLimitPrompt = "The step limit has been reset — you may use tools again. " + AutoContinueResumePrompt
)

// Typed reasons that gate the verdict. awaiting_decision is decisive: no
// action but end/await_user may fire. awaiting_confirmation admits only the
// answer-class actions (proceed/skip/reject) — a bare "continue" on a
// confirmation question would be an implicit yes the judge never stated.
const (
	typesafeAutoContinueAwaitingConfirmation = "awaiting_confirmation"
	typesafeAutoContinueAwaitingDecision     = "awaiting_decision"
)

// typesafeAutoContinueReasons is the closed set of triage outcome categories,
// in the order they are described to the model. "finished" must stay first:
// it is the expected answer for a reply that naturally completed.
var typesafeAutoContinueReasons = []typesafeConcern{
	{"finished", "the reply completed the request; nothing is missing"},
	{"mid_task", "the reply stopped mid-task and work visibly remains (it says it will continue, or the task is plainly unfinished)"},
	{"truncated", "the reply looks mechanically truncated (an unclosed code block, a cut-off sentence)"},
	{typesafeAutoContinueAwaitingConfirmation, "the reply asks the user for a yes/no go-ahead on a plan or step it has already described in full (\"shall I proceed?\", \"want me to apply this?\"), where the step is reversible and no open design choice remains"},
	{typesafeAutoContinueAwaitingDecision, "the reply is waiting on a decision only the user can make: an open choice between approaches, an ambiguous or missing requirement, a destructive or irreversible action, or any question that is not a plain go-ahead"},
	{"errored", "the reply reports an error or failure and stopped"},
}

func typesafeAutoContinueReasonLabel(key string) string {
	for _, c := range typesafeAutoContinueReasons {
		if c.Key == key {
			return c.Label
		}
	}
	return "unrecognised reason " + strconv.Quote(key)
}

// autoContinueActionClass says what firing an action does. The class, not the
// key, drives the gating rules and the confidence floor.
type autoContinueActionClass int

const (
	// actionResume re-prompts the assistant with a fixed instruction; the
	// chain continues.
	actionResume autoContinueActionClass = iota
	// actionAnswer answers the assistant's confirmation question on the
	// user's behalf; the chain continues. Admitted only with the
	// awaiting_confirmation reason and the higher answer floor.
	actionAnswer
	// actionEnd ends the turn.
	actionEnd
)

// autoContinueAction is one option the judge may pick. Every option is a
// closed key with a FIXED resume prompt: Jev cannot write prose, so the judge
// chooses between pre-written instructions rather than composing one.
type autoContinueAction struct {
	Key      string
	Summary  string // short user-facing phrase for the outcome line
	Criteria string // the condition under which the judge should pick it
	Prompt   string // the user-role resume prompt; "" for actionEnd
	Class    autoContinueActionClass
	// OncePerChain actions are offered at most once per auto-continue chain:
	// a judge that keeps asking for a plan, an advisor or a summary would
	// otherwise loop the same instruction until the chain cap.
	OncePerChain bool
	// NeedsTodo actions target one open todo item: the prompt's {todo} is only
	// filled from a judged item id, and without one the action is not resumed.
	NeedsTodo bool
}

// End-class action keys, exported so hosts can classify a non-resume
// AutoContinueDecision.Action without duplicating this closed key set:
// "end" = the request is satisfied (or a blocking error makes continuing
// pointless); "await_user" = the reply itself ends by waiting on a decision
// only the user can make.
const (
	AutoContinueActionEnd       = "end"
	AutoContinueActionAwaitUser = "await_user"
)

// autoContinueActions is the full option set, in the order presented to the
// judge. Keys are static; never enumerate per-turn state into them.
var autoContinueActions = []autoContinueAction{
	{Key: "continue", Summary: "looks cut off", Class: actionResume,
		Criteria: "the reply was cut off mid-work or mechanically truncated and concrete work remains; the assistant should pick up exactly where it stopped",
		Prompt:   AutoContinueResumePrompt},
	{Key: "next", Summary: "item done, plan has open items", Class: actionResume,
		Criteria: "the current step is done and the todo plan still has open items; the assistant should move to the next one",
		Prompt:   "That item is done. Move to the next open item in the todo plan; do not repeat work already completed."},
	{Key: "continue_todo", Summary: "continue an open todo item", Class: actionResume, NeedsTodo: true,
		Criteria: "the reply stopped with one or more open todo items still unstarted or in progress, and concrete work remains on them; the assistant should continue the ready open item(s) without repeating work already present in the transcript",
		Prompt:   "Continue the work on todo item {todo} (and any other ready open items), picking it from the plan; do not repeat work already present in the transcript."},
	{Key: "validate_todo", Summary: "validate an open todo item", Class: actionResume, OncePerChain: true, NeedsTodo: true,
		Criteria: "an open todo item claims completion but shows no test, build or runtime verification of it; the assistant should verify it before marking it done",
		Prompt:   "Validate the work claimed done for todo item {todo}: run the relevant tests/build and report; update the item's status only after verification passes."},
	{Key: "skip_todo", Summary: "skip an open todo item", Class: actionResume, NeedsTodo: true,
		Criteria: "an open todo item is blocked or optional and the rest of the plan does not depend on it; the assistant should skip it, record it in TODO.md with the reason, and continue",
		Prompt:   "Skip todo item {todo}, record it in TODO.md with the reason, and continue with the rest of the plan."},
	{Key: "retry", Summary: "transient failure, retrying once", Class: actionResume, OncePerChain: true,
		Criteria: "the reply stopped on a transient failure (network error, rate limit, flaky test, timeout) that is likely to succeed on a second attempt",
		Prompt:   "Retry the step that failed once. If it fails again, stop and report the failure instead of retrying further."},
	{Key: "fix_errors", Summary: "build or tests failing", Class: actionResume,
		Criteria: "the latest output shows a failing build, failing tests or compile errors and the reply stopped without fixing them",
		Prompt:   "The build or tests are failing. Fix the failures before doing anything else, then re-run them and show the output."},
	{Key: "verify", Summary: "done but unverified", Class: actionResume, OncePerChain: true,
		Criteria: "the reply claims the work is done but shows no test, build or runtime verification of it",
		Prompt:   "Before finishing, verify the change: run the relevant tests or build and show the output."},
	{Key: "review_first", Summary: "large diff, self-review first", Class: actionResume, OncePerChain: true,
		Criteria: "the reply wrote a large or risky diff and declared it done without reviewing it for regressions or drift from the request",
		Prompt:   "Review your own diff before finishing: check it for regressions, missed call sites and drift from the original request, then report what you found."},
	{Key: "write_plan", Summary: "no plan for a large task", Class: actionResume, OncePerChain: true,
		Criteria: "the task is large or multi-step, there is no todo plan, and the reply is wandering or jumped straight into edits",
		Prompt:   "Stop and write a todo plan with todowrite that covers the whole task, then start on the first item."},
	{Key: "ask_advisor", Summary: "stuck, consulting the advisor", Class: actionResume, OncePerChain: true,
		Criteria: "the reply is torn between approaches, stuck, unsure how to proceed, needs an answer it cannot derive, or is unable to solve the current item, and an advisor is available",
		Prompt:   "Consult the advisor tool with your exact question and the options you are weighing, then act on its answer."},
	{Key: "summarize", Summary: "done but unsummarised", Class: actionResume, OncePerChain: true,
		Criteria: "the work is done but the reply never summarised what changed and what remains",
		Prompt:   "Give a final summary: what changed, what was verified, and anything left undone. Then stop."},
	{Key: "proceed", Summary: "answering yes on the user's behalf", Class: actionAnswer,
		Criteria: "the reply asks for a yes/no go-ahead on a plan it already described, the plan matches the user's request and the step is reversible",
		Prompt:   "Yes, proceed as described."},
	{Key: "skip", Summary: "skipping the item on the user's behalf", Class: actionAnswer,
		Criteria: "the reply asks whether to do an optional or blocked sub-item and the rest of the task does not depend on it",
		Prompt:   "Skip that item, record it in TODO.md, and continue with the rest of the task."},
	{Key: "reject", Summary: "rejecting the proposal on the user's behalf", Class: actionAnswer,
		Criteria: "the reply asks for a go-ahead on something that is off-spec, outside the user's request, or destructive",
		Prompt:   "No. Do not do that. Stay within the original request and propose a safer alternative."},
	{Key: AutoContinueActionEnd, Summary: "reply finished", Class: actionEnd,
		Criteria: "the reply completed the request and ends cleanly, including short acknowledgements and status reports; or the reply reports a blocking error"},
	{Key: AutoContinueActionAwaitUser, Summary: "reply is waiting on the user", Class: actionEnd,
		Criteria: "the reply is waiting on a decision only the user can make (an open choice, an ambiguous requirement, a destructive or irreversible action); the next move belongs to the user"},
}

func autoContinueActionByKey(key string) (autoContinueAction, bool) {
	for _, act := range autoContinueActions {
		if act.Key == key {
			return act, true
		}
	}
	return autoContinueAction{}, false
}

// AutoContinueActionKeys lists every action key, in presentation order. Hosts
// use it only for display; the judge is offered the filtered set.
func AutoContinueActionKeys() []string {
	keys := make([]string, 0, len(autoContinueActions))
	for _, act := range autoContinueActions {
		keys = append(keys, act.Key)
	}
	return keys
}

// autoContinueOffered filters the option set for one judge call: once-per-chain
// actions already fired in this chain are dropped, ask_advisor needs a live
// advisor, next needs an open todo item, and the chat judge (allowAnswers=false)
// never sees the answer class because it has no typed reason to gate it with.
func (a *Agent) autoContinueOffered(prior []string, allowAnswers bool, todoOpen bool) []autoContinueAction {
	fired := make(map[string]bool, len(prior))
	for _, k := range prior {
		fired[k] = true
	}
	advisor := a.advisorAvailable()
	out := make([]autoContinueAction, 0, len(autoContinueActions))
	for _, act := range autoContinueActions {
		switch {
		case act.OncePerChain && fired[act.Key]:
			continue
		case act.Key == "ask_advisor" && !advisor:
			continue
		case act.Key == "next" && !todoOpen:
			continue
		case act.NeedsTodo && !todoOpen:
			continue
		case act.Class == actionAnswer && !allowAnswers:
			continue
		}
		out = append(out, act)
	}
	return out
}

// autoContinueTodoOpen reports whether THIS agent's session plan has an open
// item, which is the gate for offering `next`. It reads by the agent's own
// todoScope (project root + session id), the same address the todo tools and
// the re-anchor use, never a process-global current session: that global is
// unset on a multi-session server (so `next` was never offered there) and in
// the TUI it named whichever session was current rather than the one being
// judged. An unreadable file reads as no open item, so a corrupt plan never
// makes the judge resume into it.
func (a *Agent) autoContinueTodoOpen() bool {
	return tool.ReadTodoSnapshot(a.todoScope()).HasOpenItems
}

// autoContinueTodoItems projects one todo snapshot into the judge's open-item
// state (id + text + status): at most autoContinueTodoItemsCap items, each text
// cut to autoContinueTodoTextCap runes. It reads nothing itself, so a judge call
// uses the single snapshot it read at the start (runAutoContinueJudgeTypesafe).
// An absent plan yields nil.
const autoContinueTodoItemsCap = 15
const autoContinueTodoTextCap = 200

func autoContinueTodoItems(snap tool.TodoSnapshot) []map[string]any {
	if !snap.HasOpenItems || len(snap.OpenItems) == 0 {
		return nil
	}
	n := len(snap.OpenItems)
	if n > autoContinueTodoItemsCap {
		n = autoContinueTodoItemsCap
	}
	out := make([]map[string]any, 0, n)
	for i := 0; i < n; i++ {
		it := snap.OpenItems[i]
		text := it.Text
		if cut := truncateRunes(text, autoContinueTodoTextCap); cut != text {
			text = cut + "…"
		}
		out = append(out, map[string]any{"id": it.ID, "text": text, "status": it.Status})
	}
	return out
}

// advisorAvailable reports whether a resumed turn could actually call the
// advisor tool: the runtime toggle is on and the tool is installed.
func (a *Agent) advisorAvailable() bool {
	if !a.AdvisorEnabled() {
		return false
	}
	a.toolsMu.RLock()
	defer a.toolsMu.RUnlock()
	_, ok := a.tools[advisorAgentName]
	return ok
}

// typesafeAutoContinueInstructions is the triage rubric sent as the verdict
// question's instructions. The transcript travels as structured state; this
// text only explains how to judge it.
const typesafeAutoContinueInstructions = `You are triaging how an AI coding assistant's most recent reply ended and choosing the single next action for the harness. The assistant will not receive new human input unless you choose an action that ends the turn.
Rules:
- Judge the last assistant reply in the transcript; earlier turns are context.
- When the state includes original_request (the user's genuine request for this chain), compare the last assistant reply with it. If parts of original_request are still undone, do not choose "end": pick the resume action that matches the undone part. Choose "end" only when the whole original_request is satisfied.
- Pick a resume action only when there is concrete remaining work the reply itself acknowledges or leaves visible, or a concrete gap (failing tests, no verification, no plan) the action names. Each action's criteria say exactly when it applies.
- Choose "end" when the reply reads as a natural completion: it answered the request, delivered the result, and ends cleanly — including short acknowledgements and status reports — or when it reports a blocking error that continuing would not help.
- A reply that ends by asking the user something is NOT a cut-off mid-task reply. Classify the question: a plain yes/no go-ahead on a plan the reply has already described in full is a confirmation, and only "proceed", "skip" or "reject" may answer it. Any other question — an open choice between approaches, a missing or ambiguous requirement, a destructive or irreversible action — is a decision for the user: choose "await_user".
- Never choose "proceed" when the described step deletes data, rewrites git history, force-pushes, deploys, or otherwise cannot be undone.
- The state lists actions already fired in this chain; do not ask for the same plan, review, advisor or retry twice.
- The state may include open todo items (id, text, status); prefer the todo-specific actions (continue_todo, validate_todo, skip_todo) over the generic ones when they fit, and name the item you are acting on in your reasoning.
- If the reply already contains the result for an item, skip that item rather than repeating it (preexisting reply).
- Use "ask_advisor" when the reply needs an answer the model cannot derive or cannot solve the current item, unless an advisor has already been consulted in this chain.
- When the state says the turn was ended by the step limit, the reply is a forced summary of unfinished work: choose "continue".
- When the state says the turn failed with an error, choose "end": the caller surfaces the error instead.
Choose a resume or answer action only when the evidence is unambiguous; otherwise choose "end" so the turn finishes.`

// AutoContinueDecision is one triage outcome. Resume=false on any error,
// veto or ambiguous answer (fail closed). Prompt is the fixed user-role
// message the host must send next when Resume is true. Action is the key the
// judge chose ("" when it returned no usable verdict). Detail is the
// user-facing one-liner naming the judge, the action and why.
type AutoContinueDecision struct {
	Resume bool
	Action string
	Prompt string
	Detail string
	// TodoID is the optional todo item id the judge prioritised when choosing a
	// todo-specific action (continue_todo/validate_todo/skip_todo). Empty when
	// the judge did not name one or the action is not todo-specific. When set,
	// it has already been interpolated into Prompt.
	TodoID string
}

// runAutoContinueJudgeTypesafe consults the TypeSafe System One model (Jev)
// for one triage decision: how did the most recent assistant reply end, and
// which fixed next action (if any) should the harness fire? Unlike the chat
// judge it receives the conversation tail as structured state and answers
// typed choices — TypesafeClient.Chat always fails with
// ErrTypesafeDecisionOnly, so a typesafe AutoContinueModel cannot go through
// runAutoContinueJudge.
//
// prior lists the action keys already fired in this auto-continue chain so
// once-per-chain actions are not offered again.
//
// Gating, in order: an action the judge was not offered fails closed; an
// awaiting_decision reason vetoes every non-end action; an
// awaiting_confirmation reason admits only the answer class; an answer-class
// action without an awaiting_confirmation reason is vetoed (nobody asked);
// "proceed" is vetoed when the reply's own commands are harmful; then the
// class floor applies (answer actions use the permission default).
//
// Precondition: the caller owns the hard /max-step signal. Every production
// dispatcher (server autoContinueShouldResume, the TUI's shouldAutoContinue
// guards) checks StepLimitHit first and resumes deterministically without a
// triage call, so this function is reached only for naturally-ended turns.
// It deliberately has no step-limit short-circuit: a caller that skipped that
// guard would otherwise be handed a resume it might mistake for a judge
// verdict (and fire the wrong resume prompt). Instead the state reports the
// real end reason (buildTypesafeAutoContinueState) and Jev decides.
func (a *Agent) runAutoContinueJudgeTypesafe(client Decider, messages []Message, stepErr error, prior []string) (AutoContinueDecision, error) {
	// One read of the plan per judge call. The state, the item question and the
	// item validation below all use this snapshot, so the judge is never asked
	// about one plan and then validated against a different one.
	snap := tool.ReadTodoSnapshot(a.todoScope())
	todoOpen := snap.HasOpenItems
	todoItems := autoContinueTodoItems(snap)
	offered := a.autoContinueOffered(prior, true, todoOpen)
	model := deciderLabel(client)

	// Selection step: a long chain is narrowed to the messages that bear on the
	// original request (autocontinue_select_typesafe.go). Failure fails closed:
	// no verdict is asked on a transcript that was not selected.
	transcript := typesafeNonEmpty(messages)
	selected, err := a.selectTypesafeTranscript(client, transcript)
	if err != nil {
		a.emitDebug("AGENT", fmt.Sprintf("autocontinue_typesafe selection failed: %v", err))
		return AutoContinueDecision{Detail: fmt.Sprintf("%s selection failed: %v", model, err)}, err
	}
	// Every drop — a relevance veto, the batch ceiling, or the budget fit — is
	// reported to the verdict as transcript_selection, so a judge that is looking
	// at part of the chain is told so. With nothing dropped the state keeps its
	// exact previous shape.
	buildState := func(kept []Message) map[string]any {
		state := a.buildTypesafeAutoContinueState(kept, stepErr, prior, snap)
		if len(kept) < len(transcript) {
			state["transcript_selection"] = map[string]any{
				"chain_messages": len(transcript),
				"sent":           len(kept),
				"dropped":        len(transcript) - len(kept),
			}
		}
		return state
	}
	tail, err := fitTypesafeTranscript(selected, buildState, deciderStateBudget(client))
	if err != nil {
		return AutoContinueDecision{Detail: model + " triage failed: " + err.Error()}, err
	}
	state := buildState(tail)
	reasonCriteria := make(map[string]string, len(typesafeAutoContinueReasons))
	for _, r := range typesafeAutoContinueReasons {
		reasonCriteria[r.Key] = r.Label
	}
	verdictCriteria := make(map[string]string, len(offered))
	for _, act := range offered {
		verdictCriteria[act.Key] = act.Criteria
	}
	questions := map[string]TypesafeQuestion{
		typesafeAutoContinueVerdictKey: {
			Type:         "choice",
			Instructions: config.ApplyPromptOverride("auto_continue_judge", typesafeAutoContinueInstructions),
			Criteria:     verdictCriteria,
		},
		typesafeAutoContinueReasonKey: {
			Type:         "choice",
			Instructions: config.ApplyPromptOverride("auto_continue_judge", typesafeAutoContinueInstructions) + "\nName the single best description of how the last reply ended, or \"finished\" if it completed the request.",
			Criteria:     reasonCriteria,
		},
	}
	// Todo item question: when the plan has open items, the judge names the item
	// a todo-specific action targets. "none" is the explicit no-target answer, so
	// the question never forces a pick on a non-todo action. This keeps the action
	// keys static while still targeting a specific item.
	if todoOpen {
		criteria := make(map[string]string, len(todoItems)+1)
		for _, it := range todoItems {
			id, _ := it["id"].(string)
			text, _ := it["text"].(string)
			if id == "" {
				continue
			}
			criteria[id] = text
		}
		criteria[typesafeAutoContinueTodoNoneChoice] = "no single open item is the target; the chosen action is not todo-specific"
		questions[typesafeAutoContinueTodoItemKey] = TypesafeQuestion{
			Type:         "choice",
			Instructions: config.ApplyPromptOverride("auto_continue_judge", typesafeAutoContinueInstructions) + "\nIf you chose continue_todo, validate_todo or skip_todo, name the single open todo item it should target; for any other action choose \"none\".",
			Criteria:     criteria,
		}
	}

	resp, err := client.Decide(state, questions)
	if err != nil {
		return AutoContinueDecision{Detail: model + " triage failed: " + err.Error()}, err
	}
	a.RecordSideUsage(resp.Usage.InputTokens, resp.Usage.OutputTokens, 0, 0, model)

	ans, ok := resp.Answers[typesafeAutoContinueVerdictKey]
	if !ok || ans.Type != "choice" {
		return AutoContinueDecision{Detail: fmt.Sprintf("%s triage returned no verdict (answers=%d)", model, len(resp.Answers))}, nil
	}

	reasonKey := ""
	if r, ok := resp.Answers[typesafeAutoContinueReasonKey]; ok && r.Type == "choice" {
		// validateAnswer: the triage judge acts for the user, so an untrustworthy
		// reason answer fails closed rather than being used.
		if err := validateAnswer(questions[typesafeAutoContinueReasonKey], r); err != nil {
			return AutoContinueDecision{Detail: fmt.Sprintf("%s triage returned invalid reason: %v", model, err)}, nil
		}
		reasonKey = r.Choice
	}
	reason := ""
	if reasonKey != "" {
		reason = "; reason: " + typesafeAutoContinueReasonLabel(reasonKey)
	}
	a.emitDebug("AGENT", fmt.Sprintf("autocontinue_typesafe verdict=%s confidence=%.3f reason=%s prior=%v", ans.Choice, ans.Confidence, reasonKey, prior))

	var act autoContinueAction
	found := false
	for _, o := range offered {
		if o.Key == ans.Choice {
			act, found = o, true
			break
		}
	}
	if !found {
		return AutoContinueDecision{Detail: fmt.Sprintf("%s returned unknown choice %q", model, ans.Choice)}, nil
	}
	// validateAnswer: the triage judge acts for the user, so an untrustworthy
	// answer (e.g. confidence outside [0,1], unnormalised probabilities) fails
	// closed rather than being used. Choice membership was already checked above.
	if err := validateAnswer(questions[typesafeAutoContinueVerdictKey], ans); err != nil {
		return AutoContinueDecision{Detail: fmt.Sprintf("%s triage returned invalid verdict: %v", model, err)}, nil
	}
	dec := AutoContinueDecision{Action: act.Key}
	prompt := act.Prompt
	// A todo-specific action is only actionable against one open item. The item
	// id is honoured only here: a non-todo action ignores whatever the item
	// question said, so a low-information pick cannot steer it. The id must be
	// one of the snapshot's items and clear the item confidence floor; "none",
	// an unknown id or a low-confidence pick leaves it empty and nothing resumes.
	if act.NeedsTodo {
		todoID := ""
		if ti, ok := resp.Answers[typesafeAutoContinueTodoItemKey]; ok && ti.Type == "choice" && validateAnswer(questions[typesafeAutoContinueTodoItemKey], ti) == nil && ti.Confidence >= a.resolveAutoContinueMinConfidence() {
			for _, it := range todoItems {
				if id, _ := it["id"].(string); id == ti.Choice {
					todoID = id
					break
				}
			}
		}
		if todoID == "" {
			dec.Detail = fmt.Sprintf("%s chose %s but named no open todo item — not resuming", model, act.Key)
			return dec, nil
		}
		dec.TodoID = todoID
		prompt = strings.ReplaceAll(act.Prompt, "{todo}", todoID)
	}
	if act.Class == actionEnd {
		dec.Detail = fmt.Sprintf("%s: %s%s (%.0f%% confidence)", model, act.Summary, reason, ans.Confidence*100)
		return dec, nil
	}
	// Awaiting the user: a decision is decisive, a confirmation admits only
	// an explicit typed answer. Jev sometimes reads a question ending
	// ("Which option do you want?") as unfinished work; a bare resume would
	// answer the user's question on their behalf without ever saying so.
	switch {
	case reasonKey == typesafeAutoContinueAwaitingDecision:
		dec.Detail = fmt.Sprintf("%s says %s but the reply is waiting on the user for a decision only they can make — not resuming", model, act.Key)
		return dec, nil
	case reasonKey == typesafeAutoContinueAwaitingConfirmation && act.Class != actionAnswer:
		dec.Detail = fmt.Sprintf("%s says %s but the reply is waiting on confirmation and no explicit answer was chosen — not resuming", model, act.Key)
		return dec, nil
	case act.Class == actionAnswer && reasonKey != typesafeAutoContinueAwaitingConfirmation:
		dec.Detail = fmt.Sprintf("%s chose %s but the reply is not asking for confirmation%s — not resuming", model, act.Key, reason)
		return dec, nil
	case act.Key == "proceed" && replyProposesHarmfulCommand(messages):
		dec.Detail = fmt.Sprintf("%s chose proceed but the reply proposes a destructive command — leaving the decision to the user", model)
		return dec, nil
	}
	floor := a.resolveAutoContinueMinConfidence()
	if act.Class == actionAnswer {
		floor = autoContinueAnswerMinConfidence
	}
	if ans.Confidence < floor {
		dec.Detail = fmt.Sprintf("%s leaned %s but confidence %.2f is below the %.2f floor%s", model, act.Key, ans.Confidence, floor, reason)
		return dec, nil
	}
	dec.Resume = true
	dec.Prompt = prompt
	dec.Detail = fmt.Sprintf("%s: %s, %s (%.0f%% confidence)%s — resuming", model, act.Key, act.Summary, ans.Confidence*100, reason)
	return dec, nil
}

// replyProposesHarmfulCommand reports whether the most recent assistant reply
// quotes a shell command the permission layer classifies as harmful (git
// history rewrites, force pushes, destructive rm, …). It scans fenced code
// blocks and inline backtick spans line by line with IsHarmfulBashCommand, so
// "proceed" can never auto-approve a plan whose own commands would have hit a
// permission Ask.
func replyProposesHarmfulCommand(messages []Message) bool {
	var reply string
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "assistant" && strings.TrimSpace(messages[i].Content) != "" {
			reply = messages[i].Content
			break
		}
	}
	if reply == "" {
		return false
	}
	for _, cand := range quotedCommandCandidates(reply) {
		if IsHarmfulBashCommand(cand) {
			return true
		}
	}
	return false
}

// quotedCommandCandidates returns every line inside ``` fences plus every
// inline `span`, with a leading "$ " prompt stripped.
func quotedCommandCandidates(text string) []string {
	var out []string
	inFence := false
	for _, line := range strings.Split(text, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			out = append(out, strings.TrimPrefix(trimmed, "$ "))
			continue
		}
		for {
			start := strings.IndexByte(trimmed, '`')
			if start < 0 {
				break
			}
			rest := trimmed[start+1:]
			end := strings.IndexByte(rest, '`')
			if end < 0 {
				break
			}
			out = append(out, strings.TrimPrefix(strings.TrimSpace(rest[:end]), "$ "))
			trimmed = rest[end+1:]
		}
	}
	return out
}

// buildTypesafeAutoContinueState assembles the structured triage request: the
// conversation transcript (roles + bounded content), the original request of the
// chain, how the turn ended so Jev does not have to infer it, the actions already
// fired in this chain, and whether the todo plan has open items. stepErr is the
// Step error that ended the turn (nil on a clean stop).
//
// messages is the SELECTED transcript (selectTypesafeTranscript, then
// fitTypesafeTranscript), not the raw session. The original request is derived
// from it, which is safe because selection always keeps that message (it is
// pinned). A caller passing an unselected slice would get whatever genuine
// request is left in it.
//
// In production stepErr is always nil and StepLimitHit is always false: both
// dispatchers short-circuit the hard signals before calling (runTurn returns on
// a Step error; the TUI and server resume deterministically on StepLimitHit).
// The error/step-limit branches are the fallback for a direct caller, keeping
// the rubric honest if one is ever handed a cut-off or failed turn.
func (a *Agent) buildTypesafeAutoContinueState(messages []Message, stepErr error, prior []string, snap tool.TodoSnapshot) map[string]any {
	if prior == nil {
		prior = []string{}
	}
	state := map[string]any{
		"transcript_tail":     typesafeTranscriptEntries(messages),
		"turn_ended":          a.typesafeTurnEnded(stepErr),
		"chain_actions_fired": prior,
		"todo_has_open_items": snap.HasOpenItems,
		"todo_open_items":     autoContinueTodoItems(snap),
		"advisor_available":   a.advisorAvailable(),
	}
	if origIdx := typesafeOriginalRequestIndex(messages); origIdx >= 0 {
		state["original_request"] = typesafeCapContent(strings.TrimSpace(messages[origIdx].Content))
	}
	if a.config != nil {
		state["auto_continue_model"] = a.config.Ocode.AutoContinueModel
	}
	return state
}

// typesafeTranscriptTail is the bounded conversation tail sent to a TypeSafe
// judge: the last n messages with empty ones dropped and each trimmed to 4000
// characters, so one huge tool result cannot blow up the request. The
// auto-continue judge does not use it (it sends the selected transcript); the
// goal judge does.
func typesafeTranscriptTail(messages []Message, n int) []map[string]any {
	tail := messages
	if len(tail) > n {
		tail = tail[len(tail)-n:]
	}
	return typesafeTranscriptEntries(tail)
}

// typesafeTranscriptEntries renders messages as judge state entries: empty ones
// dropped, each content trimmed and capped by typesafeCapContent.
func typesafeTranscriptEntries(messages []Message) []map[string]any {
	entries := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		content := strings.TrimSpace(m.Content)
		if content == "" {
			continue
		}
		entries = append(entries, map[string]any{"role": m.Role, "content": typesafeCapContent(content)})
	}
	return entries
}

// typesafeContentRunes is the per-message cap shared by the TypeSafe judges.
const typesafeContentRunes = 4000

// typesafeCapContent cuts content to the judge cap and marks the cut, so one
// huge message cannot dominate a judge request. It delegates to advisorGateClip
// so the judge-state truncation marker has one implementation.
func typesafeCapContent(content string) string {
	return advisorGateClip(content, typesafeContentRunes)
}

// typesafeTurnEnded describes how a turn ended, so a TypeSafe judge does not have
// to infer it. stepErr is the Step error that ended the turn (nil on a clean
// stop). Production callers reach the auto-continue judge only for a
// naturally-ended turn, so in practice this is "finished within the step
// budget"; the other two cases keep a direct caller from describing a cut-off or
// failed turn as a natural finish.
func (a *Agent) typesafeTurnEnded(stepErr error) string {
	switch {
	case stepErr != nil:
		return "the turn failed with an error: " + stepErr.Error()
	case a.StepLimitHit():
		return "the turn was cut off by the step limit (max steps reached); the reply is a forced summary of unfinished work"
	default:
		return "the reply finished within the step budget"
	}
}

// AutoContinueJudgeSync is the server-turn variant of AutoContinueJudgeAsync:
// headless turns run inside a synchronous HTTP goroutine with no event loop
// to receive OnAutoContinueJudge, so the triage runs inline and returns the
// decision directly. Same fail-closed contract: no judge configured → zero
// decision, nil error; any judge error → Resume=false with the failure in
// Detail and the error returned.
//
// prior lists the action keys already fired in this chain (once-per-chain
// filtering). stepErr lets a direct caller describe a failed turn to the
// typesafe judge. Production dispatchers pass nil — runTurn returns on a Step
// error before reaching auto-continue, and the step-limit case is resumed
// deterministically before the judge is consulted — so the parameter is a
// safety net, not a signal the current hosts send.
func (a *Agent) AutoContinueJudgeSync(messages []Message, stepErr error, prior []string) (AutoContinueDecision, error) {
	// A disabled catalog prompt turns the capability off: no triage call is
	// made, so Resume stays false and the turn ends for the human to answer.
	if config.PromptDisabled("auto_continue_judge") {
		return AutoContinueDecision{Detail: "auto-continue judge prompt is disabled"}, nil
	}
	client, isTypesafe := a.autoContinueJudgeClientTyped()
	if client == nil {
		return AutoContinueDecision{}, nil
	}
	if isTypesafe {
		d, ok := client.(Decider)
		if !ok {
			return AutoContinueDecision{Detail: "auto-continue judge client is not a decision backend"}, nil
		}
		return a.runAutoContinueJudgeTypesafe(d, messages, stepErr, prior)
	}
	return a.runAutoContinueJudge(client, messages, prior)
}

// AutoContinueEnabled reports whether the auto-continue feature is switched
// on for this agent's config. Server turns consult it before spending a
// triage call; the TUI tracks its own toggle state.
func (a *Agent) AutoContinueEnabled() bool {
	return a.autoContinueEnabled.Load()
}

// SetAutoContinueEnabled toggles the auto-continue feature for this agent at
// runtime. It is the per-session write path used by the web sidebar; it never
// touches global config.
func (a *Agent) SetAutoContinueEnabled(enabled bool) { a.autoContinueEnabled.Store(enabled) }

// AutoContinueChainCap is the single bound on consecutive auto-fired resumes
// shared by every host (TUI, headless server, scheduler); the TUI aliases it and
// the server's autoContinueChainCap wraps it.
const AutoContinueChainCap = 4
