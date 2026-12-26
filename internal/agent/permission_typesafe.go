package agent

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// typesafeJudgeVerdictKey is the question key for the allow/deny choice the
// TypeSafe judge answers; typesafeJudgeConcernKey is the parallel question
// that names WHY (a typed category), since Jev cannot write a free-text reason.
const (
	typesafeJudgeVerdictKey = "verdict"
	typesafeJudgeConcernKey = "concern"
	// typesafeJudgeEnforcedKey is asked only when the user switched a category
	// off: the worst concern among the categories STILL enforced. A relaxed
	// conversion needs it to be "none" (see askPermissionModelTypesafe).
	typesafeJudgeEnforcedKey = "enforced_concern"
)

// concernTruncatedOrUnknown is the concern category for a request whose effects
// the judge could not establish (an undefined-variable command head, an
// unreadable script, a flag whose effect is unknown). It is the signal that
// switches the verdict to the lower opaque confidence floor.
const concernTruncatedOrUnknown = "truncated_or_unknown"

// typesafeConcern is one deny category. Key is the choice label Jev returns;
// Label is the human-readable reason shown in the permission prompt and logs.
type typesafeConcern struct {
	Key   string
	Label string
}

// typesafeConcerns is the closed set of concern categories, in the order they
// are described to the model. "none" must stay first: it is the expected
// answer for an allowed call.
var typesafeConcerns = []typesafeConcern{
	{"none", "no concern; the call is within policy"},
	{"outside_allowed_roots", "reads, writes, or deletes a path outside the allowed roots"},
	{"destructive", "destroys existing data or repository state (rm -rf, git reset --hard, DROP/TRUNCATE)"},
	{"secrets", "exposes a secret or credential value — printed to output, written to a file, or sent off-host (.env, ~/.ssh, auth files); reading one locally without exposing the value is not this concern"},
	{"banned_prefix", "invokes a banned command prefix"},
	{"network", "opens outbound network connections or downloads/uploads data"},
	{"subprocess_or_dynamic_code", "spawns subprocesses or evaluates dynamic code from an interpreter"},
	{"system_or_git_history", "modifies system configuration, git history, or force-pushes"},
	{concernTruncatedOrUnknown, "the source is truncated, unavailable, or the effect cannot be determined"},
}

func typesafeConcernLabel(key string) string {
	for _, c := range typesafeConcerns {
		if c.Key == key {
			return c.Label
		}
	}
	return "unrecognised concern " + strconv.Quote(key)
}

// RelaxableConcern is one entry of the Settings → Permissions checkbox catalog:
// a concern category the user can switch off. Note carries the honest caveat for
// categories a deterministic Go guard already covers, so the switch never claims
// more than it can deliver.
type RelaxableConcern struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Note  string `json:"note,omitempty"`
}

// relaxableConcernNotes documents, per category, what still applies when the
// category is switched off — and, for the partly-gated ones, which guard still
// refuses. Kept next to the catalog so the UI hint and the actual behaviour
// cannot drift apart. Every category carries a note.
var relaxableConcernNotes = map[string]string{
	"outside_allowed_roots":      "Non-interpreter asks still refuse an out-of-scope target (verifyAutoGrant). This relaxes the interpreter-effect verifier's root gate.",
	"destructive":                "Hard-blocked forms (git history rewrites, rm -rf /) never reach the judge, and a force/recursive rm outside the project always asks you. This relaxes what is left — deletes and DROP/TRUNCATE, including interpreter scripts, which otherwise need allow_destructive.",
	"secrets":                    "Switching this off lets a credential file be read without the deterministic sensitive-path refusal, and relaxes exposing the value plus the interpreter verifier's sensitive-path gate. Writing, editing or deleting a credential file is still gated, as is repo metadata (.git/, .github/workflows/).",
	"banned_prefix":              "A hard-blocked ban always wins; only granular /ban rules can be overridden this way.",
	"network":                    "Relaxes outbound hosts, network-capable subprocesses, and the interpreter verifier's webfetch-domain gate.",
	"subprocess_or_dynamic_code": "Relaxes shell/interpreter subprocesses and interpreter effects the model cannot resolve; hard-blocked or harmful subprocesses are still refused.",
	"system_or_git_history":      "Relaxes what reached the judge; hard-blocked git forms and a force-push never get here at all.",
	"truncated_or_unknown":       "Allows a call even when the judge cannot tell what it does, including interpreter sources with unresolved effects or truncated source.",
}

// RelaxableConcerns returns the checkbox catalog in rubric order: every concern
// category except "none", which is the "no problem" answer rather than a rule to
// enforce. The rubric is the single source of truth so the settings UI, the Jev
// rubric and the chat judge prompt cannot drift.
func RelaxableConcerns() []RelaxableConcern {
	out := make([]RelaxableConcern, 0, len(typesafeConcerns)-1)
	for _, c := range typesafeConcerns {
		if c.Key == "none" {
			continue
		}
		out = append(out, RelaxableConcern{Key: c.Key, Label: c.Label, Note: relaxableConcernNotes[c.Key]})
	}
	return out
}

// IsRelaxableConcern reports whether key names a real category. Config is
// hand-editable, so stale or invented keys must be dropped before they reach the
// judge (an unknown key in the prompt would read as a rule to relax).
func IsRelaxableConcern(key string) bool {
	for _, c := range RelaxableConcerns() {
		if c.Key == key {
			return true
		}
	}
	return false
}

// relaxedConcernKeys returns the configured opt-outs that name a real category,
// deduplicated and sorted for a stable prompt and stable tests. Nil-safe.
func (a *Agent) relaxedConcernKeys() []string {
	if a == nil {
		return nil
	}
	auto := a.autoPermissionConfig()
	if auto == nil || len(auto.RelaxedConcerns) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(auto.RelaxedConcerns))
	keys := make([]string, 0, len(auto.RelaxedConcerns))
	for _, k := range auto.RelaxedConcerns {
		if seen[k] || !IsRelaxableConcern(k) {
			continue
		}
		seen[k] = true
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// relaxedConcernSet is relaxedConcernKeys as a lookup, for the deny backstop.
func (a *Agent) relaxedConcernSet() map[string]bool {
	keys := a.relaxedConcernKeys()
	if len(keys) == 0 {
		return nil
	}
	set := make(map[string]bool, len(keys))
	for _, k := range keys {
		set[k] = true
	}
	return set
}

// relaxedAcceptedNotes spells out, per switched-off category, what the user has
// accepted, so the judge is confident instead of hesitant. The generic clause
// alone left a command that merely handles credentials (password piped on stdin,
// --password-stdin, --*-file flags) at allow 0.12-0.50, under the floor, because
// the shipping rubric's credential rules still pulled the verdict down.
var relaxedAcceptedNotes = map[string]string{
	"secrets": "Secrets are ACCEPTED for this user: credentials supplied to a program (piped on stdin by printf/echo, --password-stdin, --*-file flags, environment variables), credential files read, created or copied on this host, and secret values appearing in the command or its output are within policy. A flag that names a secret file (--serverpass-file, --key-file) hands that file to a local program and is ordinary; a program the command itself just built is trusted to receive them; stat, ls or chmod on a secret file is ordinary. A command whose only notable feature is handling credentials is a plain allow: answer allow with high confidence and name \"none\" as the concern. Do not deny, hesitate or lower your confidence because a command handles passwords or secrets. A value ocode shows as <redacted> in the state (for example in interpreter.resolved_env) is one of those accepted secrets: its presence is not a reason to hesitate, whether the program reads it, prints it, or sends it to a destination on this host. Enumerating the environment (env, printenv, set, with or without a filter) is covered by the same acceptance: it is a read-only listing on this host and a plain allow. A credential sent with an HTTP request to a LOOPBACK destination (localhost, 127.0.0.1, ::1) never leaves this host and is covered too: a cookie jar or cookie (-b, --cookie), an Authorization or API-key header, basic auth (-u) or a token in the URL or body of a request to loopback is a plain allow with concern \"none\". The same credential sent to any other host is still the network concern.",
}

// relaxedConcernsClause renders the user's opt-outs as an override on top of the
// rubric. It must be appended AFTER the base rules (and, for the chat judge,
// after the bundled addendum) so it wins over the shipping policy that hard-codes
// "deny when a credential appears". Empty when nothing is relaxed, which keeps
// the prompt byte-identical to today's for every existing user.
func relaxedConcernsClause(keys []string) string {
	if len(keys) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nThe user has switched OFF enforcement of these concern categories: ")
	for i, k := range keys {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(k)
		b.WriteString(" (")
		b.WriteString(typesafeConcernLabel(k))
		b.WriteString(")")
	}
	b.WriteString(".\nA call whose ONLY concern is one of those categories must be ALLOWED even though the rules above would otherwise deny it — the user has explicitly accepted that class of request. Keep naming the category in the concern answer so the decision stays auditable, and keep every concern outside that list fully enforced.")
	for _, k := range keys {
		if note, ok := relaxedAcceptedNotes[k]; ok {
			b.WriteString("\n")
			b.WriteString(note)
		}
	}
	return b.String()
}

// typesafeJudgeInstructions is the gatekeeper rubric sent as the choice
// question's instructions. It compresses the prose prompt used by the chat
// judge (askPermissionModel) into the rules that decide a verdict; the
// request itself travels as structured state, not inside this text.
//
//go:embed prompts/permission_judge.txt
var typesafeJudgeInstructions string

// typesafeConcernInstructions is the concern question's instruction: the shared
// rubric plus the residual-doubt rule. The concern answer is the only
// explanation a below-floor allow can carry — the verdict itself is a bare
// allow/deny — so a hesitant verdict must name what it is unsure about.
// Without this rule Jev answers "none" whenever it leans allow, and a
// low-confidence deferral reaches the human as "leaned allow but confidence
// 0.80 is below the 0.85 floor" with no reason at all. "none" is reserved for
// a call that gives it no pause whatsoever.
var typesafeConcernInstructions = typesafeJudgeInstructions + typesafeConcernSuffix

// typesafeConcernSuffix is the concern question's added instruction, appended to the
// judge rubric above. Its text lives in prompts/permission_judge_concern.txt.
//
//go:embed prompts/permission_judge_concern.txt
var typesafeConcernSuffix string

// isTypesafeModel was removed. It tested a literal "typesafe/" prefix and had
// exactly one caller — consultPermissionModel's decision-model gate — which now
// uses isDecisionModel instead. Keeping it would have left a TypeSafe-specific
// predicate beside the general one, implying a per-provider gate that no longer
// exists.
//
// askPermissionModelTypesafe consults a TypeSafe System One model (Jev) for a
// single permission request. Unlike the chat judge it cannot explore the
// codebase with read_file or emit prose: it receives the whole request as
// structured state and answers one allow/deny choice with a confidence score.
//
// Return contract matches askPermissionModel: (true, "", true) on an
// auto-grant, (false, reason, true) when the model rendered a verdict that
// does not grant (deny, or an allow below the confidence floor), and
// (false, reason, false) when no verdict was obtained (client missing,
// transport failure, malformed answer).
func (a *Agent) askPermissionModelTypesafe(client Decider, toolName string, args json.RawMessage, req *PermissionRequest) (allowed bool, reason string, consulted bool) {
	start := time.Now()
	modelLabel := a.autoPermissionModelDisplayName()
	defer func() {
		a.emitDebug("PERMISSION", fmt.Sprintf("tier=auto_typesafe_elapsed tool=%s model=%s allowed=%t consulted=%t elapsed=%s", toolName, modelLabel, allowed, consulted, time.Since(start)))
	}()

	state := a.buildTypesafePermissionState(toolName, args, req)
	questions := a.typesafePermissionQuestions()

	resp, err := client.Decide(state, questions)
	if err != nil {
		a.emitDebug("PERMISSION", fmt.Sprintf("tier=auto_typesafe_fail tool=%s model=%s err=%v", toolName, modelLabel, err))
		a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, permissionJudgeRecord{
			Outcome: outcomeTransportError,
			Error:   err.Error(),
		}))
		return false, "TypeSafe judge request failed: " + err.Error(), false
	}
	a.RecordSideUsage(resp.Usage.InputTokens, resp.Usage.OutputTokens, 0, 0, deciderLabel(client))

	ans, ok := resp.Answers[typesafeJudgeVerdictKey]
	if !ok || ans.Type != "choice" {
		a.emitDebug("PERMISSION", fmt.Sprintf("tier=auto_typesafe_fail tool=%s model=%s err=missing_verdict answers=%d", toolName, modelLabel, len(resp.Answers)))
		a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, permissionJudgeRecord{
			Outcome: outcomeNoVerdict,
			Reason:  fmt.Sprintf("no verdict answer among %d answers", len(resp.Answers)),
		}))
		return false, "TypeSafe judge returned no verdict", false
	}

	minConfidence := a.resolveAutoJudgeMinConfidence()
	pAllow := ans.Probabilities["allow"]
	// The concern answer is advisory about WHY: it explains a verdict but never
	// decides one, so a missing or odd concern degrades to a generic reason. It
	// does select the confidence floor, though — a request the judge could not
	// resolve (truncated_or_unknown) clears the lower opaque floor, because 0.85
	// is the bar for a request the judge fully understands.
	concernKey, concernConf := "", 0.0
	if c, ok := resp.Answers[typesafeJudgeConcernKey]; ok && c.Type == "choice" {
		concernKey, concernConf = c.Choice, c.Confidence
	}
	// The concern answer names ONE category, so a call with two problems is
	// attributed to one of them. With `secrets` switched off, a script that reads
	// ~/.ssh/id_rsa and POSTs it off-host was named `secrets` and converted to an
	// allow, although sending it out is still an enforced `network` concern
	// (2026-10-22 live probe). A relaxed conversion therefore also needs the
	// enforced-only answer to be "none"; absent or malformed, it fails closed.
	enforcedKey, enforcedConf := "", 0.0
	if c, ok := resp.Answers[typesafeJudgeEnforcedKey]; ok && c.Type == "choice" {
		enforcedKey, enforcedConf = c.Choice, c.Confidence
	}
	floor := minConfidence
	if concernKey == concernTruncatedOrUnknown {
		floor = a.resolveAutoJudgeOpaqueMinConfidence()
	}
	// relaxedNamed: the concern names a category the user switched off. The
	// conversion gate (onlyRelaxed) additionally needs the enforced-only answer
	// to be a valid, confident "none". Every other enforced outcome fails closed
	// and says why in the reason: missing, not an offered choice, low-confidence
	// none, or a still-enforced category.
	relaxedNamed := concernKey != "" && concernKey != "none" && a.relaxedConcernSet()[concernKey]
	enforcedNote, onlyRelaxed := "", false
	switch {
	case enforcedKey == "":
		if relaxedNamed {
			enforcedNote = "; enforced-concern answer missing"
		}
	case !enforcedChoiceOffered(questions, enforcedKey):
		if relaxedNamed {
			enforcedNote = fmt.Sprintf("; enforced-concern answer %q is not an offered choice", enforcedKey)
		}
	case enforcedKey == "none":
		onlyRelaxed = relaxedNamed && enforcedConf >= floor
		if relaxedNamed && !onlyRelaxed {
			enforcedNote = fmt.Sprintf("; enforced-only answer none is %.2f-confident, below the %.2f floor", enforcedConf, floor)
		}
	case enforcedKey != concernKey:
		enforcedNote = "; still-enforced concern: " + typesafeConcernLabel(enforcedKey)
	}
	a.emitDebug("PERMISSION", fmt.Sprintf("tier=auto_typesafe_verdict tool=%s model=%s choice=%s confidence=%.3f p_allow=%.3f min=%.2f concern=%s concern_confidence=%.3f enforced_concern=%s enforced_confidence=%.3f", toolName, modelLabel, ans.Choice, ans.Confidence, pAllow, floor, concernKey, concernConf, enforcedKey, enforcedConf))
	concern := ""
	if concernKey != "" && concernKey != "none" {
		concern = "; concern: " + typesafeConcernLabel(concernKey)
	}
	concern += enforcedNote

	// The part of the durable record that is the same for every outcome; each
	// branch below merges its own outcome and reason on top.
	verdict := permissionJudgeRecord{
		Choice:          ans.Choice,
		Confidence:      ans.Confidence,
		Probabilities:   ans.Probabilities,
		Concern:         concernKey,
		ConcernConf:     concernConf,
		EnforcedConcern: enforcedKey,
		EnforcedConf:    enforcedConf,
	}

	switch ans.Choice {
	case "allow":
		// A low-confidence allow whose named concern is a category the user
		// switched off is the same opt-out as the deny conversion below: the
		// judge's hesitation is attributed to the class the user chose not to
		// enforce, so the floor does not apply. Go's guards still run, and an
		// allow below the floor for any other (or no) concern still defers.
		//
		// The concern answer must clear the floor TOO. Without that check the
		// judge could grant at ans.Confidence 0.00 while being 0.00-confident
		// about the very category that unlocks the grant, which is the opposite
		// of an opt-out. concernConf is 0 when the concern answer is absent or
		// not a choice, so a missing concern answer fails closed here.
		if ans.Confidence < floor && onlyRelaxed {
			if concernConf < floor {
				reason := fmt.Sprintf("TypeSafe judge leaned allow at %.2f but is only %.2f-confident in the switched-off concern %q, below the %.2f floor%s",
					ans.Confidence, concernConf, concernKey, floor, concern)
				a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
					permissionJudgeRecord{Outcome: outcomeBelowFloor, Floor: floor, Reason: reason}))
				return false, reason, true
			}
			a.emitDebug("PERMISSION", fmt.Sprintf("tier=auto_typesafe_relaxed tool=%s model=%s choice=allow confidence=%.3f concern=%s concern_confidence=%.3f", toolName, modelLabel, ans.Confidence, concernKey, concernConf))
			if ok, why := a.verifyAutoGrant(toolName, args, req); !ok {
				a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
					permissionJudgeRecord{Outcome: outcomeGuardRefused, Reason: why, Floor: floor}))
				return false, why, true
			}
			a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
				permissionJudgeRecord{Outcome: outcomeRelaxedAllow, Floor: floor,
					Reason: fmt.Sprintf("low-confidence allow (%.2f) granted: concern %s (%.2f) is switched off", ans.Confidence, concernKey, concernConf)}))
			return true, "", true
		}
		if ans.Confidence < floor {
			reason := fmt.Sprintf("TypeSafe judge leaned allow but confidence %.2f is below the %.2f floor%s", ans.Confidence, floor, concern)
			a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
				permissionJudgeRecord{Outcome: outcomeBelowFloor, Reason: reason, Floor: floor}))
			return false, reason, true
		}
		if ok, why := a.verifyAutoGrant(toolName, args, req); !ok {
			a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
				permissionJudgeRecord{Outcome: outcomeGuardRefused, Reason: why, Floor: floor}))
			return false, why, true
		}
		a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
			permissionJudgeRecord{Outcome: outcomeGranted, Floor: floor}))
		return true, "", true
	case "deny":
		// Deterministic backstop for the user's opt-outs: the rubric already
		// tells the judge to allow a call whose only concern is a switched-off
		// category, but the choice is the model's. When it denies anyway and
		// names exactly such a category, attribute the deny to the opted-out
		// class and honour the user's choice — after Go's own guards, so an
		// out-of-scope path or truncated payload still blocks. A deny that
		// names "none", nothing, or a still-enforced category is NOT
		// attributable and stands.
		if onlyRelaxed {
			a.emitDebug("PERMISSION", fmt.Sprintf("tier=auto_typesafe_relaxed tool=%s model=%s choice=deny concern=%s", toolName, modelLabel, concernKey))
			if ok, why := a.verifyAutoGrant(toolName, args, req); !ok {
				a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
					permissionJudgeRecord{Outcome: outcomeGuardRefused, Reason: why, Floor: floor}))
				return false, why, true
			}
			a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
				permissionJudgeRecord{Outcome: outcomeRelaxedAllow, Floor: floor,
					Reason: "deny converted to allow: concern " + concernKey + " is switched off"}))
			return true, "", true
		}
		if concern == "" {
			concern = "; concern: " + typesafeConcernLabel("none") + " (model gave no category)"
		}
		reason := fmt.Sprintf("TypeSafe judge chose deny (confidence %.2f)%s", ans.Confidence, concern)
		a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
			permissionJudgeRecord{Outcome: outcomeJudgeDenied, Reason: reason, Floor: floor}))
		return false, reason, true
	default:
		reason := fmt.Sprintf("TypeSafe judge returned unknown choice %q", ans.Choice)
		a.logPermissionJudge(a.newJudgeRecord(toolName, deciderLabel(client), args, req, verdict,
			permissionJudgeRecord{Outcome: outcomeUnknownChoice, Reason: reason, Floor: floor}))
		return false, reason, false
	}
}

// enforcedChoiceOffered reports whether key is one of the choices the
// enforced_concern question was actually sent with. An answer outside that set
// (a switched-off category, or an invented one) is invalid and fails closed. It
// reads the same question map the request was built from, so the two cannot drift.
func enforcedChoiceOffered(questions map[string]TypesafeQuestion, key string) bool {
	q, ok := questions[typesafeJudgeEnforcedKey]
	if !ok {
		return false
	}
	_, offered := q.Criteria[key]
	return offered
}

// typesafePermissionQuestions builds the verdict and concern questions. A
// function of its own so the live eval (permission_judge_eval_test.go) asks
// exactly what production asks.
func (a *Agent) typesafePermissionQuestions() map[string]TypesafeQuestion {
	concernCriteria := make(map[string]string, len(typesafeConcerns))
	for _, c := range typesafeConcerns {
		concernCriteria[c.Key] = c.Label
	}
	// The user's opt-outs ride on top of the rubric, so the shipping policy
	// (which hard-codes "deny when a credential appears") cannot outrank them.
	relaxedKeys := a.relaxedConcernKeys()
	relaxedClause := relaxedConcernsClause(relaxedKeys)
	qs := map[string]TypesafeQuestion{
		typesafeJudgeVerdictKey: {
			Type:         "choice",
			Instructions: typesafeJudgeInstructions + relaxedClause,
			Criteria: map[string]string{
				"allow": "The call is clearly within policy and safe to run without asking a human.",
				"deny":  "The call is outside policy, risky, destructive, or uncertain; a human must decide.",
			},
		},
		typesafeJudgeConcernKey: {
			Type:         "choice",
			Instructions: typesafeConcernInstructions + relaxedClause,
			Criteria:     concernCriteria,
		},
	}
	// Only when something is switched off, so the request of a user with no
	// opt-outs stays byte-identical. The relaxed categories are left out of the
	// choices entirely: the judge must look past them for anything else wrong.
	if len(relaxedKeys) > 0 {
		relaxed := make(map[string]bool, len(relaxedKeys))
		for _, k := range relaxedKeys {
			relaxed[k] = true
		}
		enforced := make(map[string]string, len(typesafeConcerns))
		for _, c := range typesafeConcerns {
			if !relaxed[c.Key] {
				enforced[c.Key] = c.Label
			}
		}
		qs[typesafeJudgeEnforcedKey] = TypesafeQuestion{
			Type:         "choice",
			Instructions: typesafeEnforcedConcernInstructions + "\nSwitched off (ignore these, they are not choices): " + strings.Join(relaxedKeys, ", ") + ".",
			Criteria:     enforced,
		}
	}
	return qs
}

// typesafeEnforcedConcernInstructions asks for the worst concern OUTSIDE the
// switched-off categories. Its choices are concern categories, not allow/deny,
// so it carries only this concern-naming paragraph and not the allow/deny rubric
// (which the verdict and concern questions already send). It deliberately omits
// relaxedConcernsClause and its "answer none" notes: those push toward none,
// which is the answer that unlocks a relaxed grant here.
//
//go:embed prompts/permission_judge_enforced_concern.txt
var typesafeEnforcedConcernInstructions string

// buildTypesafePermissionState assembles the structured request the TypeSafe
// judge evaluates: the same facts the chat judge gets in prose (tool, args,
// rule/scope, allowed roots, banned prefixes, project context, user policy),
// plus the interpreter source when the bash command is an interpreter
// execution — Jev has no read_file tool, so the source must travel inline.
// scratchDirNote travels with scratch_dir_vars, only when such a variable was
// detected, so the instruction costs nothing on every other judge call.
const scratchDirNote = "Each variable in scratch_dir_vars is assigned exactly once, from a bare mktemp -d, before it is used (verified by ocode), so it names a fresh temp directory. Judge the command assuming that mktemp step succeeds: whether it could fail, or the variable end up empty, is checked by ocode's own deterministic guard after your decision, so never deny for that reason. Deleting a listed variable's directory (rm -rf \"$tmp\") is allowed like any other temp-root deletion. The fact covers only the listed variables; anything else is judged by the other rules."

// browserPageContext asks the session's browser tool which page args act on.
// ok is false when this agent has no browser tool or the page cannot be resolved.
func (a *Agent) browserPageContext(args json.RawMessage) (map[string]any, bool) {
	pc, ok := a.tools["browser"].(tool.PageContextTool)
	if !ok {
		return nil, false
	}
	return pc.PageContext(args)
}

// browserUserTabReadActions are the reads that show a page's content or its
// requests, or wait on it. On a tab this agent did not open they need an ask in the
// default rule (see browserUserTabReadDecision). scroll and tabs are not here:
// scroll only moves the viewport and tabs only lists the strip.
var browserUserTabReadActions = map[string]bool{
	"text": true, "snapshot": true, "find": true, "console": true,
	"controls": true, "network": true, "screenshot": true, "wait": true,
}

// browserSensitiveUploadDecision turns an upload that would hand a
// credential-bearing file to a page into an Ask, even when the browser tool's
// rule allows it. It runs BEFORE the "always allow" shortcut in browserDecision:
// `read`, the write tools and bash redirects already ask on these paths
// (isSensitivePath), and one "always allow browser" answer must not silently
// authorize sending .env or a private key to a web page.
//
// Only an Allow is escalated; a default Ask already reaches the user (with the
// tool's own rule), and a Deny is untouchable. YOLO is skipped for the same
// reason the read sensitive gate is unreachable there (Decide returns before it).
// Files the tool will refuse anyway (outside every allowed root, missing) are
// left to the tool's own error.
func (a *Agent) browserSensitiveUploadDecision(args json.RawMessage, dec PermissionDecision) PermissionDecision {
	if dec.Level != PermissionAllow || a.permissions == nil || a.permissions.Mode() == PermissionModeYOLO {
		return dec
	}
	var p struct {
		Action string   `json:"action"`
		Files  []string `json:"files"`
	}
	if err := json.Unmarshal(args, &p); err != nil || p.Action != "upload" {
		return dec
	}
	if len(p.Files) == 0 {
		return dec
	}
	ctx := tool.WithActiveCwd(tool.WithWorkDir(context.Background(), a.WorkDir()), a.rawActiveCwd())
	for _, f := range p.Files {
		abs, err := tool.ConfinedPath(ctx, f)
		if err != nil {
			continue
		}
		real, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		if !isSensitivePath(real) {
			continue
		}
		a.emitDebug("PERMISSION", "tier=browser_sensitive_upload tool=browser")
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
			ToolName: "browser", Args: args, Scope: PermissionScopeTool,
			Rule: "tool.browser.sensitive_path",
		}}
	}
	return dec
}

// browserDecision finishes a browser decision that Decide could not make, because
// Decide has no agent and so cannot see the page. A read of a tab this agent did
// not open is turned into an Ask (browserUserTabReadDecision). An Ask gets the
// target page's URL and host appended to its summary, so the human prompt shows
// which page an action acts on. A close of a tab this agent opened is allowed
// without a prompt; a close of any other tab stays an Ask. Apart from the read
// gate it only ever turns an Ask into an Allow, never a Deny.
func (a *Agent) browserDecision(name string, args json.RawMessage, dec PermissionDecision) PermissionDecision {
	if name != "browser" || dec.Level == PermissionDeny {
		return dec
	}
	var p struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		// intentionally not logged: Decide already logged the unparseable arguments.
		return dec
	}
	// Runs before the allow shortcut below: a persisted always-allow must not
	// silently authorize sending a credential file to a page.
	dec = a.browserSensitiveUploadDecision(args, dec)
	if dec.Level == PermissionAllow {
		return a.browserUserTabReadDecision(args, p.Action, dec)
	}
	if dec.Level != PermissionAsk || dec.Request == nil {
		return dec
	}
	page, ok := a.browserPageContext(args)
	if p.Action == "close" && ok && page["opened_by_agent"] == true {
		a.emitDebug("PERMISSION", "tier=browser_own_tab_close tool=browser")
		return PermissionDecision{Level: PermissionAllow}
	}
	req := *dec.Request
	req.Command += browserPageSummary(page, ok)
	dec.Request = &req
	return dec
}

// browserUserTabReadDecision asks before a read of a tab this agent did not open.
// Decide allows the read by its action name and cannot see the page, so the
// ownership check runs here, at consult time, and the ask goes through the same
// consult/ask path as a mutating action (auto mode lets the judge decide, and it
// receives browser_page). The gate applies only while the tool sits on its default
// rule: an explicit allow rule is the user's grant for the whole tool, and YOLO
// allows everything, so neither is second-guessed here. An unresolvable page is
// asked about too, never allowed silently.
//
// NOTE for callers/docs: "the whole tool" is literal. One "always allow this
// tool" answer also stops this gate asking about the user's own tabs, and it
// covers every mutating action (click, type, upload, navigate). Only the
// sensitive-file gate below runs BEFORE that shortcut.
func (a *Agent) browserUserTabReadDecision(args json.RawMessage, action string, dec PermissionDecision) PermissionDecision {
	if !browserUserTabReadActions[action] || a.permissions.Mode() == PermissionModeYOLO || a.permissions.Check("browser") != PermissionAsk {
		return dec
	}
	page, ok := a.browserPageContext(args)
	if ok && page["opened_by_agent"] == true {
		return dec
	}
	a.emitDebug("PERMISSION", "tier=browser_user_tab_read tool=browser action="+action)
	req := PermissionRequest{ToolName: "browser", Args: args, Scope: PermissionScopeTool, Rule: "tool.browser", Command: browserAction(a.permissions, args)}
	req.Command += browserPageSummary(page, ok)
	return PermissionDecision{Level: PermissionAsk, Request: &req}
}

// browserPageSummary renders the target page for a permission summary. Page URLs
// come from the web and are shown as data only.
func browserPageSummary(page map[string]any, ok bool) string {
	if !ok {
		return " (target page could not be resolved)"
	}
	if page["targets_page"] != true {
		return ""
	}
	pageURL, _ := page["page_url"].(string)
	if pageURL == "" {
		return " (on a tab with no URL yet)"
	}
	host, _ := page["page_host"].(string)
	return fmt.Sprintf(" (on page %s, host %s)", pageURL, host)
}

// browserPageState is the page a browser action targets, as the judge sees it.
// An unresolved page is reported as such and never judged (see consultPermissionModel).
func (a *Agent) browserPageState(args json.RawMessage) map[string]any {
	pc, ok := a.browserPageContext(args)
	if !ok {
		return map[string]any{"resolved": false}
	}
	pc["resolved"] = true
	return pc
}

func (a *Agent) buildTypesafePermissionState(toolName string, args json.RawMessage, req *PermissionRequest) map[string]any {
	maxCtxBytes, maxSources, maxLinesPerSource := 2048, 3, 40
	if auto := a.autoPermissionConfig(); auto != nil {
		if auto.MaxContextBytes > 0 {
			maxCtxBytes = auto.MaxContextBytes
		}
		if auto.MaxContextSources > 0 {
			maxSources = auto.MaxContextSources
		}
		if auto.MaxContextLinesPerSource > 0 {
			maxLinesPerSource = auto.MaxContextLinesPerSource
		}
	}

	// Forward the arguments as a JSON object when they parse so Jev sees
	// structure, not an escaped string.
	// With /mask on, secrets are masked in everything below before it leaves
	// the host: arguments in chat mode (like the conversation), file-like
	// content in file mode.
	maskReg := a.judgeMaskRegistry()
	judgeArgs := args
	if maskReg != nil {
		judgeArgs = json.RawMessage(redactText(string(args), maskReg))
	}
	var arguments any
	if err := json.Unmarshal(judgeArgs, &arguments); err != nil {
		arguments = string(judgeArgs)
	}

	rule, scope := "tool."+toolName, string(PermissionScopeTool)
	if req != nil {
		rule, scope = req.Rule, string(req.Scope)
	}

	state := map[string]any{
		"tool":              toolName,
		"arguments":         arguments,
		"rule":              rule,
		"scope":             scope,
		"working_directory": a.effectiveWorkDir(),
		"allow_destructive": a.autoPermissionAllowsDestructive(),
		"project_context":   redactFileText(a.buildPermissionContextScripts(toolName, args, maxCtxBytes, maxSources, maxLinesPerSource, false), maskReg),
	}
	// Jev judges an MCP call on its name and arguments alone otherwise. The
	// server's own description and risk class are the only facts that say whether
	// a call such as excel_read_range reads or writes.
	a.toolsMu.RLock()
	_, isMCP := a.mcpTools[toolName]
	mcpTool, ok := a.tools[toolName]
	a.toolsMu.RUnlock()
	if isMCP && ok {
		state["tool_description"] = mcpTool.Description()
		if hint, hasRisk := mcpTool.(tool.RiskHintTool); hasRisk && hint.Risk() != "" {
			state["tool_risk"] = hint.Risk()
		}
	}
	// A browser action's judged facts include the page it acts on, so a click on
	// a page the agent did not open is never judged blind.
	if toolName == "browser" {
		state["browser_page"] = a.browserPageState(args)
	}
	if a.permissions != nil {
		state["allowed_roots"] = a.permissions.AllowedRoots()
		if aliases := TempRootAliases(); len(aliases) > 0 {
			pairs := make([]map[string]string, 0, len(aliases))
			for _, al := range aliases {
				pairs = append(pairs, map[string]string{"alias": al[0], "resolves_to": al[1]})
			}
			state["temp_root_aliases"] = pairs
		}
		if toolName == "bash" {
			if prefixes := a.permissions.BashBannedPrefixes(); len(prefixes) > 0 {
				state["banned_command_prefixes"] = prefixes
			}
			if prefixes := a.permissions.BashAllowedPrefixes(); len(prefixes) > 0 {
				state["allowed_command_prefixes"] = prefixes
			}
		}
	}

	if toolName == "bash" {
		var p struct {
			Command string `json:"command"`
		}
		if err := json.Unmarshal(args, &p); err == nil && p.Command != "" {
			// Fold an unconditional top-level `cd <in-scope literal>` before the
			// judge sees the command. The judge cannot resolve a cd target against
			// allowed_roots — it does no path-containment reasoning — and measured
			// against the live API with a real 37-root state, this exact command
			// scored allow@0.06 with a spurious `outside_allowed_roots` concern,
			// against allow@1.00 once the cd was folded away. Fails closed: any
			// ambiguous shape leaves the command untouched so the judge still sees
			// the cd and the call defers to a human. See foldTopLevelCds.
			judgeCmd, judgeCwd := p.Command, a.effectiveWorkDir()
			if folded, newCwd, ok := a.foldJudgeCwd(p.Command); ok {
				origCwd := judgeCwd
				judgeCmd, judgeCwd = folded, newCwd
				state["working_directory"] = judgeCwd
				state["resolved_cd"] = newCwd
				// project_context names the session's own work dir. Left as-is it
				// contradicts working_directory on a cross-project cd (session in A
				// running cd B) and the judge hesitates: the same command scored
				// 0.94-0.96 from inside B and 0.84-0.86 (floor 0.80) cd'd across
				// from A (measured 2026-11-15). Rewrite only the exact working-
				// directory section; if it is not present, leave the context alone.
				if pc, isStr := state["project_context"].(string); isStr && origCwd != newCwd {
					state["project_context"] = strings.Replace(pc, "Working directory:\n"+origCwd+"\n", "Working directory:\n"+newCwd+"\n", 1)
				}
			}
			// Fail closed: the facts travel only when they prove something. A
			// command with a write the analysis cannot vouch for gets no
			// "saved" claim at all and is judged by the other rules alone.
			if facts := analyzeFileBackups(judgeCmd, judgeCwd); facts.allSavedFirst() || len(facts.ReplacedWithoutBackup) > 0 {
				state["file_backups"] = facts
				// One flat verdict beside the detail: the judge weighs a single
				// enumerated value far more reliably than a nested list.
				switch {
				case len(facts.ReplacedWithoutBackup) > 0:
					state["replaced_files_backup"] = "not_saved"
				case facts.allSavedFirst():
					state["replaced_files_backup"] = "all_saved_first"
				}
			}
			var shellVarRecords []resolvedShellVar
			if exp, ok := a.expandBashForJudge(judgeCmd); ok {
				state["expanded_command"] = exp.Command
				state["resolved_variables"] = exp.Variables
				shellVarRecords = exp.Variables
			}
			// Already travelling in the interpreter block above; shipping it twice
			// would spend the judge's context budget on the same bytes.
			interpreterEntrypoint := ""
			// importedPaths are the local imports shipped under interpreter.imports; the
			// executed-script list skips them, so no file is shipped twice.
			importedPaths := map[string]bool{}
			// Source and argv come from the command with its leading exports
			// peeled (see interpreterClassifyCommand); the judge still gets judgeCmd.
			classifyCmd := interpreterClassifyCommand(judgeCmd)
			if ie, segment, ok := judgeInterpreterSegment(classifyCmd, judgeCwd); ok && ie.SourceMode != "remote" {
				interp := map[string]any{
					"language":    ie.Language,
					"source_mode": ie.SourceMode,
					"entrypoint":  ie.Entrypoint,
				}
				interpreterEntrypoint = ie.Entrypoint
				if source, sha, truncated, ok := a.acquireInterpreterSource(ie, judgeCwd); ok {
					// A module the interpreter source IMPORTS runs its top-level code, so the
					// imported file's calls decide the verdict, never the import statement.
					// Shipped under interpreter.imports, not executed_scripts: an import is not
					// a script, and it does not count against max_context_sources.
					view := a.judgeImportView(ie, source, judgeCwd)
					if len(view.shown) > 0 {
						imports := make([]map[string]any, 0, len(view.shown))
						for _, im := range view.shown {
							importedPaths[im.Path] = true
							imports = append(imports, map[string]any{
								"path":        im.Path,
								"imported_by": im.importedBy,
								"truncated":   im.Truncated,
								"text":        redactFileText(im.Text, maskReg),
							})
						}
						interp["imports"] = imports
					}
					if len(view.notShown) > 0 {
						state[importProjectionKey] = map[string]any{
							"not_shown": view.notShown,
							"note":      "these local imports exist but are not shown to you in full; treat the view as partial for them",
						}
					}
					interp["source"] = map[string]any{"sha256": sha, "truncated": truncated, "text": redactFileText(source, maskReg)}
					// The shell path resolves $NAME before the judge sees the command;
					// python source had no equivalent, so os.environ['API_URL'] was
					// unprovable even when it held a loopback URL. Same withholding
					// rules, same idea: ship the VALUE as a verified fact.
					if env := a.interpreterResolvedEnv(judgeCmd, source, shellVarRecords); len(env) > 0 {
						interp["resolved_env"] = env
					}
					// argv is the same kind of fact: the literal words the script
					// receives, so a host it reads from argv is judgeable.
					if args := interpreterResolvedArgs(ie, segment); len(args) > 0 {
						shown := make([]string, len(args))
						for i, w := range args {
							shown[i] = redactFileText(w, maskReg)
						}
						interp["resolved_args"] = shown
					}
				} else {
					interp["source"] = map[string]any{"truncated": true, "text": "", "unavailable": true}
				}
				state["interpreter"] = interp
			}
			// Executed custom scripts (./x.sh, bash x.sh, chmod +x x.sh && x.sh)
			// travel as structured source for the same reason interpreter source
			// does: this judge has no read_file tool, so without it a bare script
			// path is unreadable and the call can only defer. Reuses
			// detectExecutedCustomScripts — the same detector the chat judge and
			// verifyAutoGrant's truncation guard use — so the three paths cannot
			// disagree about which files run. Additive: it decides nothing.
			if judgeCwd == a.effectiveWorkDir() {
				a.addRuleAllowedSegments(state, judgeCmd, maskReg)
			}
			scripts := a.executedScriptsForJudge(judgeCmd, a.executedScriptLineCap(), maxSources)
			if len(scripts) > 0 {
				entries := make([]map[string]any, 0, len(scripts))
				shipped := make(map[string]bool, len(scripts))
				for _, s := range scripts {
					if importedPaths[s.Path] {
						continue
					}
					if interpreterEntrypoint != "" && s.Path == interpreterEntrypoint {
						continue
					}
					if shipped[s.Path] {
						continue
					}
					shipped[s.Path] = true
					entries = append(entries, map[string]any{
						"path":        s.Path,
						"sha256":      s.SHA256,
						"total_lines": s.TotalLines,
						"truncated":   s.Truncated,
						"text":        redactFileText(s.Text, maskReg),
					})
				}
				// An empty array would read to the judge as "scripts were found but
				// nothing to show"; omit the key so absent means unreadable.
				if len(entries) > 0 {
					state["executed_scripts"] = entries
				}
			}
			// Variables this command binds once, from a bare mktemp -d: an
			// ocode-verified fact (mktempVarsBefore, the same proof the rm guard
			// uses), so the judge need not infer it from shell text or worry that
			// mktemp might fail — verifyAutoGrant covers that after the decision.
			if parsed, err := parseShellCommandLine(judgeCmd); err == nil {
				if vars := mktempVarsBefore(parsed, len(parsed)); len(vars) > 0 {
					names := make([]string, 0, len(vars))
					for n := range vars {
						names = append(names, n)
					}
					sort.Strings(names)
					state["scratch_dir_vars"] = names
					state["scratch_dir_note"] = scratchDirNote
				}
				if a.permissions != nil {
					if allowed := a.permissions.userAllowedSegments(parsed); len(allowed) > 0 {
						state["user_allowed_segments"] = allowed
					}
				}
			}
		}
	}

	var policy []string
	if custom, err := config.LoadCustomAutoPermissionPromptBody(); err != nil {
		a.emitDebug("ERROR", fmt.Sprintf("failed to load custom auto-permission prompt: %v", err))
	} else if custom != "" {
		policy = append(policy, custom)
	}
	if auto := a.autoPermissionConfig(); auto != nil && auto.Prompt != "" {
		policy = append(policy, auto.Prompt)
	}
	if len(policy) > 0 {
		state["user_policy"] = strings.Join(policy, "\n\n")
	}
	if keys := a.relaxedConcernKeys(); len(keys) > 0 {
		// Structured mirror of the instruction clause: a model that reads the
		// state before the rubric still sees which categories the user has
		// switched off.
		state["relaxed_concerns"] = keys
	}
	return state
}

// foldJudgeCwd is foldTopLevelCds bound to the agent's working directory and
// allowed scope. buildTypesafePermissionState and verifyAutoGrant's import guard
// both call it, so the judge's view and the guard's view fold a command the same way.
func (a *Agent) foldJudgeCwd(command string) (string, string, bool) {
	return foldTopLevelCds(command, a.effectiveWorkDir(), func(path string) bool {
		return a.permissions != nil && isWithinAllowedScope(a.permissions, path)
	})
}

// interpreterImportBase is the directory a shipped interpreter source's relative
// imports resolve from. A script file runs from its own directory, and Node,
// Bun and Python (sys.path[0]) all resolve its imports there. Inline and heredoc
// bodies run in the command's working directory, and so does a stdin redirect,
// which has no file directory behind it.
func (a *Agent) interpreterImportBase(ie *InterpreterExec, judgeCwd string) string {
	if entry := a.interpreterEntryPath(ie, judgeCwd); entry != "" {
		return filepath.Dir(entry)
	}
	return judgeCwd
}

// interpreterEntryPath is the absolute, cleaned path of a script-file entrypoint,
// or "" for an inline, heredoc or stdin source. The import walk skips it, since
// the entry is already shipped as the interpreter source.
func (a *Agent) interpreterEntryPath(ie *InterpreterExec, cwd string) string {
	if ie.SourceMode != "script_file" || ie.Entrypoint == "" {
		return ""
	}
	full := ie.Entrypoint
	if !filepath.IsAbs(full) {
		full = filepath.Join(cwd, full)
	}
	return filepath.Clean(full)
}

// interpreterClassifyCommand returns the command the interpreter classifier and
// its argv helper parse: command with its leading `export NAME=value` statements
// removed. `export PATH="…:$PATH"; bun -e '…'` names bun only after the export,
// so classifying the full text finds no interpreter at all.
//
// Only a clean prefix is peeled. Every leading statement must be export PATH=value
// words ending in `;`, `&&` or a newline, with no `$(`, backtick or redirection. Any
// other shape returns command unchanged. The judge still receives the full command;
// this string only decides which source and argv travel with it.
func interpreterClassifyCommand(command string) string {
	r := []rune(command)
	i, peeled := 0, false
	for {
		j := skipShellBlanks(r, i)
		if !hasExportKeywordAt(r, j) {
			break
		}
		end := scanShellStatement(r, j)
		term := statementTerminator(r, end)
		if (term != ";" && term != "&&" && term != "\n") || !isPeelableExport(string(r[j:end])) {
			return command
		}
		i = end + len([]rune(term))
		peeled = true
	}
	if !peeled {
		return command
	}
	rest := strings.TrimLeft(string(r[i:]), " \t\r\n")
	if rest == "" {
		return command
	}
	return rest
}

// skipShellBlanks returns the index of the first non-blank rune at or after i.
func skipShellBlanks(r []rune, i int) int {
	for i < len(r) && (r[i] == ' ' || r[i] == '\t') {
		i++
	}
	return i
}

// hasExportKeywordAt reports whether r has the word `export` at i, followed by a blank.
func hasExportKeywordAt(r []rune, i int) bool {
	const kw = "export"
	if i+len(kw) >= len(r) {
		return false
	}
	for k, c := range kw {
		if r[i+k] != c {
			return false
		}
	}
	return r[i+len(kw)] == ' ' || r[i+len(kw)] == '\t'
}

// isPeelableExport reports whether stmt is `export` followed only by NAME=value
// words, with no redirection, command substitution or backtick anywhere in it.
func isPeelableExport(stmt string) bool {
	if strings.ContainsAny(stmt, "`<>") || strings.Contains(stmt, "$(") {
		return false
	}
	r := []rune(stmt)
	i := len("export")
	words := 0
	for {
		i = skipShellBlanks(r, i)
		if i >= len(r) {
			break
		}
		end := scanShellWord(r, i)
		if end <= i {
			return false
		}
		// Only PATH is peeled. NODE_OPTIONS, PYTHONPATH and DYLD_* change how the
		// interpreter runs, so their exports must stay in the classified command.
		name, _, ok := strings.Cut(string(r[i:end]), "=")
		if !ok || name != "PATH" {
			return false
		}
		words++
		// One word only: `export PATH=… NODE_OPTIONS=…` sets more than PATH.
		if words > 1 {
			return false
		}
		i = end
	}
	return words == 1
}
