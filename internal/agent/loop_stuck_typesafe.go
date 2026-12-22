package agent

import (
	"fmt"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
)

// The stuck-loop detector watches long-running turns. Once the CURRENT turn's
// lapsed time passes the configured threshold (default 30 minutes), the agent
// loop asks the loop_stuck decision judge every loopStuckCheckEveryLoops
// iterations whether the turn is stuck repeating itself. A confident "stuck"
// verdict stops the turn from the loop tail — after the round's tool results
// are published, so no tool_call is left orphaned — and records a notice for
// the hosts, which suppress auto-continue/goal resumes for that turn.
//
// The detector fails open in every direction: no judge configured, a judge
// error, a rejected answer, or a verdict below the floor all mean "keep
// running". Stopping a working turn on a guessed verdict is worse than
// letting a looping turn run until its next check.

const (
	// loopStuckCheckEveryLoops is the fixed cadence: once the threshold is
	// crossed, the judge is consulted on every 10th completed loop iteration
	// (loop indices 9, 19, 29, …). Deliberately NOT configurable — the user
	// asked for the threshold to be tunable, not the cadence.
	loopStuckCheckEveryLoops = 10
	// loopStuckTailN is how many trailing messages the judge sees.
	loopStuckTailN = 24
	// loopStuckMinConfidence is this slot's own floor for a "stuck" verdict.
	// A wrong stop kills real work mid-turn, so the floor sits at the top of
	// the judge range — above the permission floor's 0.80, never reusing it.
	loopStuckMinConfidence = 0.85
	// loopStuckChoiceFloor is the chosen-option probability a "stuck" answer
	// must also clear. Jev's confidence is a distribution-shape statistic
	// that runs below probabilities[choice], so both are required, as the
	// advisor gate does.
	loopStuckChoiceFloor = 0.85
)

const (
	loopStuckVerdictKey = "verdict"
	loopStuckReasonKey  = "reason"
	// loopStuckPromptKey overrides the rubric via the prompt catalog, like
	// goal_judge: a user can retune what counts as stuck without a rebuild.
	loopStuckPromptKey = "loop_stuck_judge"
)

// loopStuckVerdict is one detector evaluation. Stuck is true only for a valid
// "stuck" answer at or above both floors. Detail is always user-facing.
type loopStuckVerdict struct {
	Stuck  bool
	Detail string
}

// loopStuckReasons is the closed set of reasons, in the order described to
// the judge. The verdict decides; the reason only explains it.
var loopStuckReasons = []typesafeConcern{
	{"repeating_tool_calls", "the same tool calls with the same arguments recur without new results or progress"},
	{"same_error_no_change", "the same error keeps recurring and nothing in the transcript shows a changed approach"},
	{"no_new_information", "recent loops add no new information: the assistant re-reads or restates what it already has"},
	{"progressing", "each recent loop changes state, fixes an error, or answers part of the request"},
	{"awaiting_external", "the turn is waiting on something outside itself: a long-running command, a pending permission, or the user"},
}

const loopStuckJudgeInstructions = `You are judging whether an AI coding assistant is stuck in a loop during one long-running turn. The state holds the user's request, how long the turn has been running, how many loop iterations have completed, and the recent transcript tail. Decide whether the assistant is repeating itself without progress.

Rules:
- Answer "stuck" only when the tail shows repetition without progress: the same tool calls recurring, the same error answered the same way, or no new information across recent loops.
- Answer "progressing" when recent loops change files or state, fix errors, gather genuinely new information, or work through distinct sub-tasks — even if the turn is long. Length alone is not stuck.
- Answer "progressing" when the turn is waiting on something outside itself: a long-running command or test suite still executing, a pending permission or question, or the user. Waiting is not looping.
- Judge only what the transcript shows. Do not assume work happened that the transcript does not show, and do not invent specifics the tail does not support.
- A "_projection" field in the transcript state means the view is partial; do not answer "stuck" on it.
Choose "progressing" when the evidence is incomplete or unclear.`

func loopStuckQuestions() map[string]TypesafeQuestion {
	reasonCriteria := make(map[string]string, len(loopStuckReasons))
	for _, r := range loopStuckReasons {
		reasonCriteria[r.Key] = r.Label
	}
	return map[string]TypesafeQuestion{
		loopStuckVerdictKey: {
			Type:         "choice",
			Instructions: config.ApplyPromptOverride(loopStuckPromptKey, loopStuckJudgeInstructions),
			Criteria: map[string]string{
				"stuck":       "the assistant is repeating itself without progress: same calls, same error, or no new information across recent loops",
				"progressing": "the assistant is making progress, or is waiting on something outside itself; length alone does not count as stuck",
			},
		},
		loopStuckReasonKey: {
			Type:         "choice",
			Instructions: config.ApplyPromptOverride(loopStuckPromptKey, loopStuckJudgeInstructions) + "\nName the single best reason for the verdict.",
			Criteria:     reasonCriteria,
		},
	}
}

func loopStuckReasonLabel(key string) string {
	for _, r := range loopStuckReasons {
		if r.Key == key {
			return r.Label
		}
	}
	return ""
}

// SetLoopStuckThresholdMinutes sets the per-turn lapsed-time threshold for the
// stuck-loop detector. 0 disables the detector. atomic, so a Settings save
// can change it while a turn is running, like SetMaxSteps.
func (a *Agent) SetLoopStuckThresholdMinutes(minutes int) {
	a.loopStuckThresholdMinutes.Store(int64(minutes))
}

// GetLoopStuckThresholdMinutes returns the current threshold in minutes.
// 0 means the detector is disabled.
func (a *Agent) GetLoopStuckThresholdMinutes() int {
	return int(a.loopStuckThresholdMinutes.Load())
}

// loopStuckThreshold returns the effective threshold duration, or 0 when the
// detector is off. A zero stored value with a config present resolves to the
// config default, so an agent built before the field existed (or by a test)
// still gets the documented 30 minutes instead of a silent off.
func (a *Agent) loopStuckThreshold() time.Duration {
	minutes := int(a.loopStuckThresholdMinutes.Load())
	if minutes == 0 && a.config != nil {
		minutes = a.config.Ocode.LoopStuckThresholdMinutes
	}
	if minutes <= 0 {
		if minutes < 0 {
			minutes = config.DefaultLoopStuckThresholdMinutes
		} else {
			return 0
		}
	}
	return time.Duration(minutes) * time.Minute
}

// loopStuckCheckDue reports whether iteration i (0-based) of the current Step
// should consult the judge: the turn's lapsed time is at or past the
// threshold, and i is a cadence boundary (every 10th completed loop).
func (a *Agent) loopStuckCheckDue(i int, now time.Time) bool {
	threshold := a.loopStuckThreshold()
	if threshold <= 0 {
		return false
	}
	if (i+1)%loopStuckCheckEveryLoops != 0 {
		return false
	}
	started := a.turnStartedAtUnixNano.Load()
	if started == 0 {
		return false
	}
	return now.Sub(time.Unix(0, started)) >= threshold
}

// judgeLoopStuck asks the loop_stuck slot whether this turn is stuck. Every
// failure mode — no decider, a disabled rubric, a judge error, an invalid or
// unconfirmed answer — returns Stuck=false: the detector fails open and the
// turn keeps running. There is deliberately no fallback to another backend.
func (a *Agent) judgeLoopStuck(messages []Message, now time.Time) loopStuckVerdict {
	keepGoing := func(detail string) loopStuckVerdict {
		return loopStuckVerdict{Stuck: false, Detail: detail}
	}
	if config.PromptDisabled(loopStuckPromptKey) {
		return keepGoing("stuck-loop detector: judge prompt is disabled")
	}
	d := a.resolveDecider(slotLoopStuck)
	if d == nil {
		return keepGoing(fmt.Sprintf("stuck-loop detector: judge model %s is unconfigured or has no API key", a.slotModel(slotLoopStuck)))
	}
	label := deciderLabel(d)

	elapsed := now.Sub(time.Unix(0, a.turnStartedAtUnixNano.Load())).Round(time.Second)
	state := map[string]any{
		"original_request": typesafeCapContent(strings.TrimSpace(lastHumanUserContent(messages))),
		"elapsed_minutes":  int(elapsed.Minutes()),
		"transcript_tail":  typesafeTranscriptTail(messages, loopStuckTailN),
	}
	questions := loopStuckQuestions()
	resp, err := d.Decide(state, questions)
	if err != nil {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s judge failed: %v", label, err))
	}
	if resp == nil {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s judge returned no response", label))
	}
	a.RecordSideUsage(resp.Usage.InputTokens, resp.Usage.OutputTokens, 0, 0, label)

	ans, ok := resp.Answers[loopStuckVerdictKey]
	if !ok {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s judge returned no verdict", label))
	}
	q := questions[loopStuckVerdictKey]
	if err := validateAnswer(q, ans); err != nil {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s judge answer rejected: %v", label, err))
	}
	if ans.Choice != "stuck" {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s judged this turn progressing (%.0f%% confidence)", label, ans.Confidence*100))
	}
	if !(ans.Confidence >= loopStuckMinConfidence && ans.Confidence <= 1) {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s said stuck at %.0f%% confidence, below the %.2f floor; turn continues", label, ans.Confidence*100, loopStuckMinConfidence))
	}
	prob, hasProb := ans.Probabilities[ans.Choice]
	if !hasProb || !(prob >= loopStuckChoiceFloor) {
		return keepGoing(fmt.Sprintf("stuck-loop detector: %s said stuck but its chosen-option probability is missing or below the %.2f floor; turn continues", label, loopStuckChoiceFloor))
	}

	detail := fmt.Sprintf("stopped — the stuck-loop detector judged this turn stuck in a loop after %s (%s, %.0f%% confidence)", elapsed, label, ans.Confidence*100)
	if r, ok := resp.Answers[loopStuckReasonKey]; ok && r.Type == "choice" {
		if err := validateAnswer(questions[loopStuckReasonKey], r); err == nil {
			if reason := loopStuckReasonLabel(r.Choice); reason != "" {
				detail += "; " + reason
			}
		}
	}
	return loopStuckVerdict{Stuck: true, Detail: detail}
}
