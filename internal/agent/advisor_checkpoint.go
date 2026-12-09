package agent

import (
	"encoding/json"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/u007/ocode/internal/skill"
	"github.com/u007/ocode/internal/tool"
)

// Advisor checkpoint names, matching cfg.Ocode.Advisor.Checkpoints values.
const (
	checkpointPlan = "plan"
	checkpointDone = "done"
)

// advisorReviewEntry is one completed advisor review in the in-memory ledger.
type advisorReviewEntry struct {
	Moment string
	// Files is every file the session had changed when the review ran. It backs
	// the state shown to the judge and the "not covered by a review" rule.
	Files   []string
	Verdict string
	// Seq is the snapshot store's write watermark at review time. A file whose
	// recorded write is newer than Seq is unreviewed, whatever tool wrote it.
	Seq uint64
}

// advisorLedgerMax bounds the review ledger. Only the newest entries are read.
const advisorLedgerMax = 20

// doneCheckpointMinToolCalls sets the threshold for the "done" checkpoint: a
// turn must have at least this many total tool calls OR at least one write-class
// tool call to be considered non-trivial. Trivial turns (e.g. a single read +
// "here's the answer") skip the completion review to avoid noise.
//
// It applies only when the advisor gate gives no usable answer; a decided gate
// answer (review_now or a skip) overrides it in both directions.
//
// This is a deliberate policy default chosen to balance thoroughness (catching
// incomplete work) against annoyance (blocking on trivial queries). It is not
// currently configurable; change it here to adjust the project-wide behavior.
const doneCheckpointMinToolCalls = 5

// advisorCheckpointState tracks per-Step checkpoint bookkeeping. Each Step
// invocation gets a fresh state, so every checkpoint fires at most once per
// Step. A turn may span several Steps (a permission or question ask pauses the
// loop and the answer continues it), so a continuation can consult a checkpoint
// again; that is intended, because the continuation starts from new state.
type advisorCheckpointState struct {
	userGoal    string
	planChecked bool
	doneChecked bool
	toolCalls   int
	writeCalls  int
	// toolCallsByName, filesWritten and bashCommands feed the advisor gate's
	// turn summary. They cover every batch of this Step.
	toolCallsByName map[string]int
	filesWritten    []string
	bashCommands    []string
	// commitAsked is set once the before-commit gate has been consulted in this
	// Step, so a batch's commit is considered at most once per Step.
	commitAsked bool
	// commitReviewed is set when a before-commit review ran this turn.
	commitReviewed bool

	// pendingAsk records that this Step began while the client was showing an
	// unanswered permission or question dialog. Both checkpoints stand down
	// while it is set — see blockedByPendingAsk.
	//
	// It is the OR of two sources: the transcript scan (the sentinel is still
	// in the slice the agent was handed) and the host-declared flag (the host
	// strips the sentinel before Step — see SetPendingAsk).
	pendingAsk bool
	// skillSuppressed is true when a skill loaded during this turn opts out of
	// the advisor checkpoints (Skill.SkipAdvisor).
	skillSuppressed bool
	// skipAdvisorByName memoizes the SkipAdvisor verdict per skill name for this
	// Step, so each name is resolved from disk at most once. Allocated lazily by
	// skillDisablesAdvisor; see there.
	skipAdvisorByName map[string]bool
}

// newAdvisorCheckpointState builds the per-Step checkpoint bookkeeping.
//
// pendingAsk is the host-declared flag (Agent.PendingAsk) and scanPendingAsk
// is the result of the transcript scan. Either one blocks the checkpoints;
// see advisorBlockedByPendingAsk.
func (a *Agent) newAdvisorCheckpointState(userGoal string, pendingAsk, scanPendingAsk bool) *advisorCheckpointState {
	return &advisorCheckpointState{
		userGoal:   userGoal,
		pendingAsk: pendingAsk || scanPendingAsk,
	}
}

// blockedByPendingAsk reports whether this Step must not consult the advisor
// because the user is being asked something right now. It returns false
// WITHOUT consuming the checkpoint: the state is rebuilt per Step, so a skipped
// checkpoint is retried by the next continuation — the one that runs after the
// remaining dialogs are answered — instead of being lost for the turn.
//
// Suppressing rather than waiting is deliberate. The advisor runs synchronously
// on the loop goroutine and can take minutes (a Claude Code CLI advisor runs up
// to 5), so blocking here would park the agent loop on a human — the same hang
// class as pinning an HTTP connection for a turn. Skipping also leaves the turn
// itself untouched: only the second-model review is deferred.
//
// The live host flag is checked HERE, not only at Step start, so a dialog
// raised by THIS Step's own tool batch also stands the checkpoint down.
func (a *Agent) blockedByPendingAsk(st *advisorCheckpointState, kind string) bool {
	if !st.pendingAsk && !a.pendingAskSignal.pending.Load() {
		return false
	}
	a.emitDebug("ADVISOR", fmt.Sprintf("%s checkpoint skipped: a permission/question dialog is still unanswered, so the advisor waits for the user", kind))
	return true
}

// lastHumanUserContent returns the most recent message a person typed. Synthetic
// user-role messages ([ocode:*] notices, an auto-continue resume, the
// step-limit notice) are skipped: a turn started by a background-job notice has
// no human message at all, and the advisor gate must never read background
// output as a user request it can treat as declining a review.
func lastHumanUserContent(messages []Message) string {
	for i := len(messages) - 1; i >= 0; i-- {
		if isHumanPromptMessage(messages[i]) {
			return messages[i].Content
		}
	}
	return ""
}

// countBatch records an executed tool batch toward the "done" checkpoint's
// non-triviality threshold and the advisor gate's turn summary.
func (st *advisorCheckpointState) countBatch(calls []ToolCall) {
	st.toolCalls += len(calls)
	for _, tc := range calls {
		name := tc.Function.Name
		if st.toolCallsByName == nil {
			st.toolCallsByName = map[string]int{}
		}
		st.toolCallsByName[name]++
		if isWriteTool(name) {
			st.writeCalls++
			if p := extractTouchFilePath(name, tc.Function.Arguments); p != "" {
				st.filesWritten = append(st.filesWritten, p)
			}
		}
		if name == "bash" {
			st.bashCommands = append(st.bashCommands, bashCommand(json.RawMessage(tc.Function.Arguments)))
		}
	}
}

// advisorCheckpointEnabled reports whether the named checkpoint should fire:
// the agent must be the top-level agent (sub-agents never checkpoint —
// parallel sub-agents would contend on the advisor recursion guard), the
// advisor must be enabled (runtime gate, reactive to mid-run toggles),
// and the checkpoint must be in the SESSION's own trigger set
// (a.advisorCheckpoints, seeded from the session's pinned AdvisorConfig — not
// the process-wide config, so changing the global triggers never changes an
// existing chat's).
// The advisor model is resolved by AdvisorTool.resolveModel() with a
// built-in default fallback, so absence of an explicit model is not a
// gate — the advisor call itself handles client creation failure gracefully.
func (a *Agent) advisorCheckpointEnabled(name string) bool {
	if a.spec != nil {
		return false
	}
	enabled := a.advisorEnabled.Load()
	if a.parentAdvisorEnabled != nil {
		enabled = a.parentAdvisorEnabled.Load()
	}
	if !enabled {
		return false
	}
	for _, c := range a.AdvisorCheckpoints() {
		if strings.EqualFold(strings.TrimSpace(c), name) {
			return true
		}
	}
	return false
}

// runAdvisorCheckpoint executes the advisor tool with the given prompt.
// Advisor failure must never block the agent loop, so errors are logged and
// reported as ok=false — the caller proceeds without advice.
//
// The call is bound to the agent's stop channel, so Escape aborts an in-flight
// advisor instead of leaving the loop parked on it (a Claude Code advisor
// subprocess runs up to 5 minutes). OnAdvisorCheckpoint brackets the call so
// the UI can show that the loop is waiting on a second model.
func (a *Agent) runAdvisorCheckpoint(kind, prompt string) (string, bool) {
	t, ok := a.tools["advisor"]
	if !ok {
		return "", false
	}
	args, err := json.Marshal(map[string]string{"prompt": prompt})
	if err != nil {
		a.emitDebug("ADVISOR", fmt.Sprintf("%s checkpoint: marshal failed: %v", kind, err))
		return "", false
	}
	a.emitDebug("ADVISOR", fmt.Sprintf("%s checkpoint firing", kind))
	a.activity.toolStarted("advisor")
	if a.OnAdvisorCheckpoint != nil {
		a.OnAdvisorCheckpoint(kind, true)
	}
	ctx, cancel := stopChContext(a.StopCh())
	var advice string
	if ct, isCtx := t.(tool.ContextualTool); isCtx {
		advice, err = ct.ExecuteCtx(ctx, args)
	} else {
		advice, err = t.Execute(args)
	}
	cancel()
	if a.OnAdvisorCheckpoint != nil {
		a.OnAdvisorCheckpoint(kind, false)
	}
	a.activity.toolDone("advisor")
	if err != nil {
		a.emitDebug("ADVISOR", fmt.Sprintf("%s checkpoint failed (continuing without advice): %v", kind, err))
		return "", false
	}
	advice = strings.TrimSpace(advice)
	// Mask secrets and the opt-in PII groups before the advice reaches a
	// transcript: the advisor reads repo files, and both callers persist what it
	// returns. A detection error is fatal (no unredacted advice). PII stays
	// dormant unless redaction is enabled (mirrors group_bus.go).
	cats := a.redactionPII
	if !a.redactionEnabled {
		cats = nil
	}
	advice, err = redactWithPII(advice, a.redactionRegistry, cats)
	if err != nil {
		a.emitDebug("ADVISOR", fmt.Sprintf("%s checkpoint redaction failed: %v", kind, err))
		return "", false
	}
	if advice == "" {
		a.emitDebug("ADVISOR", fmt.Sprintf("%s checkpoint returned empty advice (continuing)", kind))
		return "", false
	}
	return advice, true
}

// summarizeToolArgs renders a compact one-line description of a tool call's
// arguments for the plan prompt: the target file path when extractable,
// otherwise the raw args whitespace-collapsed and truncated.
func summarizeToolArgs(toolName, args string) string {
	if p := extractTouchFilePath(toolName, args); p != "" {
		return p
	}
	const max = 160
	s := strings.Join(strings.Fields(args), " ")
	if len(s) > max {
		s = s[:max] + "…"
	}
	return s
}

// advisorPlanCheckpoint fires once per Step, immediately after the first
// executed tool batch that contained a write-class call. The batch is NOT
// deferred: the writes are already applied, so the model never regenerates
// them. The review comes back as a user message injected into the loop, which
// the model acts on next iteration (correcting the applied change if the
// advisor found a problem). Returns nil when the checkpoint does not apply, or
// when the advisor is unavailable, in which case the loop continues unchanged.
func (a *Agent) advisorPlanCheckpoint(st *advisorCheckpointState, resp *Message) *Message {
	if st.planChecked || len(resp.ToolCalls) == 0 || !a.advisorCheckpointEnabled(checkpointPlan) {
		return nil
	}
	if a.blockedByPendingAsk(st, checkpointPlan) {
		return nil
	}
	if st.skillSuppressed {
		return nil
	}
	hasWrite := false
	for _, tc := range resp.ToolCalls {
		if isWriteTool(tc.Function.Name) {
			hasWrite = true
			break
		}
	}
	if !hasWrite {
		return nil
	}
	st.planChecked = true

	var plan strings.Builder
	for _, tc := range resp.ToolCalls {
		fmt.Fprintf(&plan, "- %s %s\n", tc.Function.Name, summarizeToolArgs(tc.Function.Name, tc.Function.Arguments))
	}
	prompt := fmt.Sprintf(`PLAN CHECKPOINT: the executor has just made its first code changes for this task. Review the approach now, while it is still cheap to correct.

User goal:
%s

Executor's reasoning:
%s

Tool calls just applied:
%s

Advise: is this the right approach? Wrong files, missing prior exploration, simpler alternative, risks? Answer with either "proceed" plus cautions, or a corrected approach. This is an automated checkpoint — the executor cannot answer follow-up questions; if context is thin, give your best read with explicit caveats rather than requesting more information.`,
		st.userGoal, resp.Content, plan.String())

	advice, ok := a.runAdvisorCheckpoint(checkpointPlan, prompt)
	if !ok {
		return nil
	}
	return &Message{
		Role: "user",
		Content: "[advisor plan checkpoint] An advisor reviewed the changes you just made:\n\n" + advice +
			"\n\nIf the review confirms your approach, carry on. Otherwise correct the changes now — they are already applied, so fix them in place rather than re-issuing the same calls. This checkpoint fires only once per step.",
	}
}

// advisorDoneCheckpoint fires once per Step when the model produces a final
// message (no tool calls). The advisor_gate judge decides whether a review is
// worth running — including on a turn that wrote no files: a substantive
// review-only deliverable (e.g. a code-review report) may earn review_now
// (2026-12-08 decision). If the judge gives no usable answer, the threshold
// rule applies: at least one write-class call or doneCheckpointMinToolCalls
// total tool calls this turn. It returns a user message carrying the advisor's
// completion review, or nil to let the turn end.
func (a *Agent) advisorDoneCheckpoint(st *advisorCheckpointState, resp *Message) *Message {
	if st.doneChecked || !a.advisorCheckpointEnabled(checkpointDone) {
		return nil
	}
	if a.blockedByPendingAsk(st, checkpointDone) {
		return nil
	}
	if st.skillSuppressed {
		return nil
	}
	// No zero-write short-circuit here (2026-12-08 decision): a substantive
	// review-only output — e.g. a code-review report — may earn review_now.
	v := a.advisorGateDecide(st, advisorMomentEndOfTurn, resp.Content)
	if v.Decided {
		if !v.Review {
			st.doneChecked = true
			return nil
		}
	} else {
		if st.writeCalls == 0 && st.toolCalls < doneCheckpointMinToolCalls {
			return nil
		}
		if st.commitReviewed && len(a.advisorChangedSinceLastReview()) == 0 {
			return nil
		}
	}
	st.doneChecked = true

	prompt := fmt.Sprintf(`COMPLETION CHECKPOINT: the executor believes this task is complete. Verify before it reports done.

User goal:
%s

Files changed this session:
%s

Executor's final report:
%s

Check: does the report satisfy the full goal? Any unvalidated claims (tests not run, build not checked), missed requirements, or loose ends? Answer "complete" if satisfied, otherwise enumerate the specific gaps to fix. This is an automated checkpoint — the executor cannot answer follow-up questions; if context is thin, give your best read with explicit caveats rather than requesting more information.`,
		st.userGoal, formatChangedFiles(a.ChangedFiles()), resp.Content)

	advice, ok := a.runAdvisorCheckpoint(checkpointDone, prompt)
	if !ok {
		return nil
	}
	a.recordAdvisorReview(advisorMomentEndOfTurn, advice)
	return &Message{
		Role: "user",
		Content: "[advisor completion checkpoint] Before finishing, an advisor reviewed your final report:\n\n" + advice +
			"\n\nIf gaps were identified, address them now. If the review confirms completion, restate your final answer. This checkpoint fires only once per step.",
	}
}

// advisorNoSessionChanges reports whether there is nothing for an advisor review
// to look at: a snapshot store is attached, it tracks no changed file, and this
// Step wrote nothing. Without a snapshot store the answer is always false.
//
// Only the commit hold consults it. The end-of-turn checkpoint deliberately
// judges zero-write turns too (2026-12-08 decision), so it no longer
// short-circuits there.
func (a *Agent) advisorNoSessionChanges(st *advisorCheckpointState) bool {
	return a.snapshotStore != nil && st.writeCalls == 0 && len(a.ChangedFiles()) == 0
}

// advisorCommitHold is consulted before any tool in a batch is dispatched. When
// the batch contains a git commit and the advisor_gate judge confidently asks
// for a review, it runs the review and returns a tool message for each commit
// call, so that call is withheld and not executed. It returns nil in every other
// case, and the batch runs untouched. Calls the duplicate check rejected are
// skipped, because they already carry their own rejection message.
func (a *Agent) advisorCommitHold(st *advisorCheckpointState, resp *Message, rejected map[int]int) map[int]Message {
	if st.commitAsked || !a.advisorCheckpointEnabled(checkpointDone) || st.skillSuppressed {
		return nil
	}
	if a.advisorNoSessionChanges(st) {
		return nil
	}
	var commits []int
	for j, tc := range resp.ToolCalls {
		if _, bad := rejected[j]; bad || tc.Function.Name != "bash" {
			continue
		}
		if bashRunsGitCommit(bashCommand(json.RawMessage(tc.Function.Arguments))) {
			commits = append(commits, j)
		}
	}
	if len(commits) == 0 {
		return nil
	}
	if a.blockedByPendingAsk(st, "commit") {
		return nil
	}
	st.commitAsked = true

	command := bashCommand(json.RawMessage(resp.ToolCalls[commits[0]].Function.Arguments))
	v := a.advisorGateDecide(st, advisorMomentBeforeCommit, command)
	if !v.Decided || !v.Review {
		return nil
	}

	prompt := fmt.Sprintf(`PRE-COMMIT CHECKPOINT: the executor is about to commit. Review the work before it is committed.

User goal:
%s

Files changed this session:
%s

Commit command:
%s

Executor's reasoning:
%s

Check: does the work satisfy the user goal, and are there gaps, unvalidated claims or missed requirements that the commit would lock in? Answer "complete" if the work is ready to commit, otherwise enumerate the specific gaps to fix before committing. This is an automated checkpoint — the executor cannot answer follow-up questions; if context is thin, give your best read with explicit caveats rather than requesting more information.`,
		st.userGoal, formatChangedFiles(a.ChangedFiles()), command, resp.Content)

	advice, ok := a.runAdvisorCheckpoint("commit", prompt)
	if !ok {
		return nil
	}
	a.recordAdvisorReview(advisorMomentBeforeCommit, advice)
	st.commitReviewed = true

	text := "Commit not run yet: an advisor reviewed the work before the commit:\n\n" + advice +
		"\n\nIf the review found gaps, fix them first. If it confirms the work, re-issue the commit command. This review happens at most once per step."
	held := make(map[int]Message, len(commits))
	for _, j := range commits {
		held[j] = Message{Role: "tool", ToolID: resp.ToolCalls[j].ID, Content: text}
	}
	return held
}

// bashRunsGitCommit reports whether any simple command in a shell line runs
// `git commit`, after launcher wrappers are stripped. Global git options such as
// `-C dir` and `-c key=val` are skipped before the subcommand.
func bashRunsGitCommit(command string) bool {
	for _, seg := range splitCommandSegments(splitShellFields(spaceOutOperators(command))) {
		for _, words := range effectiveCommandWords(seg) {
			if gitWordsRunCommit(words) {
				return true
			}
		}
	}
	return false
}

// gitWordsRunCommit reports whether one simple command is `git ... commit`.
func gitWordsRunCommit(words []string) bool {
	if len(words) == 0 || path.Base(words[0]) != "git" {
		return false
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch w {
		case "-c", "-C", "--git-dir", "--work-tree", "--namespace", "--super-prefix", "--exec-path":
			i++ // the option's value is the next word
			continue
		}
		if strings.HasPrefix(w, "-") {
			continue
		}
		return w == "commit"
	}
	return false
}

// recordAdvisorReview stores a completed review with the session's changed files
// and the store's write watermark at that moment.
func (a *Agent) recordAdvisorReview(moment, verdict string) {
	files := slices.Clone(a.ChangedFiles())
	var seq uint64
	if a.snapshotStore != nil {
		seq = a.snapshotStore.LastWriteSeq()
	}
	a.advisorLedgerMu.Lock()
	defer a.advisorLedgerMu.Unlock()
	a.advisorReviews = append(a.advisorReviews, advisorReviewEntry{
		Moment:  moment,
		Files:   files,
		Verdict: truncateRunes(verdict, advisorGateVerdictRunes),
		Seq:     seq,
	})
	if n := len(a.advisorReviews); n > advisorLedgerMax {
		a.advisorReviews = slices.Clone(a.advisorReviews[n-advisorLedgerMax:])
	}
}

// advisorChangedSinceLastReview returns the changed files no review has covered.
// It unions two sources, because neither alone is complete:
//
//   - the store's writes newer than the last review's watermark, which catches
//     every tracked write whatever tool made it (apply_patch, a formatter, a
//     bash edit) and a rewrite of a file an earlier review already covered;
//   - the session's changed files absent from the last review's list, which
//     covers a backup the store never sequenced.
//
// With no review yet, that is every changed file.
func (a *Agent) advisorChangedSinceLastReview() []string {
	if a.snapshotStore == nil {
		return nil
	}
	a.advisorLedgerMu.Lock()
	var seq uint64
	var prev []string
	if n := len(a.advisorReviews); n > 0 {
		seq = a.advisorReviews[n-1].Seq
		prev = a.advisorReviews[n-1].Files
	}
	a.advisorLedgerMu.Unlock()
	out := a.snapshotStore.ChangedSince(seq)
	for _, f := range a.ChangedFiles() {
		if !slices.Contains(prev, f) && !slices.Contains(out, f) {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

func formatChangedFiles(files []string) string {
	if len(files) == 0 {
		return "(none tracked)"
	}
	return strings.Join(files, "\n")
}

// turnDisablesAdvisor reports whether any skill loaded during this turn opts out
// of the advisor checkpoints (Skill.SkipAdvisor). It scans the transcript for
// skill names carried by skill/load_skill tool calls, auto-inject markers and
// "Run the **name** skill" slash-command prompts, resolving each against the
// session root. st memoizes the verdicts for this Step (see skillDisablesAdvisor).
//
// Pass the transcript as it stood BEFORE the tail injectors ran. They append
// user-role messages, which would move the "current turn" boundary below and
// hide the human's skill prompt.
func (a *Agent) turnDisablesAdvisor(st *advisorCheckpointState, messages []Message) bool {
	// Limit the scan to the current user turn: only messages after the last
	// human message can carry a skill loaded for this request. Scanning the
	// whole transcript would make a one-off commit skill suppress advisor
	// checkpoints for every later, unrelated turn in the session.
	start := 0
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" {
			start = i
			break
		}
	}
	messages = messages[start:]
	for _, m := range messages {
		if a.toolCallsDisableAdvisor(st, m.ToolCalls) {
			return true
		}
		if strings.Contains(m.Content, autoInjectMarker) {
			idx := strings.Index(m.Content, autoInjectMarker)
			if idx >= 0 {
				rest := strings.TrimLeft(m.Content[idx+len(autoInjectMarker):], " ")
				if strings.HasPrefix(rest, "\"") {
					end := strings.Index(rest[1:], "\"")
					if end >= 0 {
						if a.skillDisablesAdvisor(st, rest[1:1+end]) {
							return true
						}
					}
				}
			}
		}
		// Slash-command prompt: "Run the **name** skill."
		i := 0
		for {
			start := strings.Index(m.Content[i:], "Run the **")
			if start < 0 {
				break
			}
			start += i
			rest := m.Content[start+len("Run the **"):]
			end := strings.Index(rest, "** skill")
			if end >= 0 {
				name := strings.TrimSpace(rest[:end])
				if a.skillDisablesAdvisor(st, name) {
					return true
				}
				i = start + len("Run the **") + end + len("** skill")
				continue
			}
			break
		}
	}
	return false
}

// toolCallsDisableAdvisor reports whether any skill/load_skill call in calls names
// a skill that opts out of the advisor checkpoints. It is the per-response half
// of turnDisablesAdvisor: a skill the response itself loads is not yet in the
// transcript that the pre-loop scan read.
func (a *Agent) toolCallsDisableAdvisor(st *advisorCheckpointState, calls []ToolCall) bool {
	for _, tc := range calls {
		if tc.Function.Name != "skill" && tc.Function.Name != "load_skill" {
			continue
		}
		var p struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal([]byte(tc.Function.Arguments), &p); err != nil {
			continue
		}
		if a.skillDisablesAdvisor(st, p.Name) {
			return true
		}
	}
	return false
}

// skillDisablesAdvisor reports whether the named skill opts out of the advisor
// checkpoints (Skill.SkipAdvisor), resolved against the session root. The verdict
// is memoized on st, so a name mentioned by several tool calls or prompts in one
// Step costs one skill-directory scan. A name that does not resolve is false:
// the advisor is never suppressed on a guess, and the load error is logged.
func (a *Agent) skillDisablesAdvisor(st *advisorCheckpointState, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	if v, ok := st.skipAdvisorByName[name]; ok {
		return v
	}
	if st.skipAdvisorByName == nil {
		st.skipAdvisorByName = map[string]bool{}
	}
	s, err := skill.LoadSkillForRoot(name, a.WorkDir())
	if err != nil {
		a.emitDebug("ADVISOR", fmt.Sprintf("skill %q did not resolve for the advisor opt-out check: %v", name, err))
	}
	v := err == nil && s != nil && s.SkipAdvisor
	st.skipAdvisorByName[name] = v
	return v
}
