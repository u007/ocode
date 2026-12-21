package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
)

// Shared pre-flight budget on the `state` sent to a decision backend.
//
// Sizing: TypeSafe documents Jev as "64k tokens per request; 32k tokens for
// `state` plus the longest question". This budget is set from the STRICTER of
// the two — the 32k `state` limit — and not from clef's flatter 65,536.
//
// The bytes-per-token factor is 2, not the usual 4, and 3 before 2026-12-10.
// Source code and JSON tokenise densely, so a chars/4 estimate UNDER-estimates
// the token count. A 3-bytes/token budget was too loose for markup-heavy state:
// a 92 KB auto-continue verdict (JSON-escaped chat transcript) came back from
// Jev as `400 max_tokens_exceeded` on 2026-12-10. Measured ratio on a plain
// 200 KB `write` body is about 3.6 bytes/token; escaped markup is denser.
//
// This is the DEFAULT budget: what jev-1.14.0 and the jev-latest alias get
// (measured 2026-12-21: both accept 28.7k tokens and reject ~35k: 120 KB of Go
// source, fewer bytes for denser JSON). jev-1.16.0 accepts the opt-in
// TypeSafe-Danger-Zone-Long-Context header, which lifts the per-request limit to
// 262k tokens. supportsLongContext names the one model that gets it, and
// decisionBudgetFor derives the budget from the same answer, so the header and
// the budget cannot disagree.
//
// HONEST LIMITATION: this is an estimate, not a tokenizer. A state just under
// 64 KB can still exceed 32k real tokens if the content is denser than 2
// bytes/token. TestSharedStateBudget_WorstCaseProductionPayloads is the
// safety net: it measures each judge at its worst realistic size.
const decisionStateBudgetBytes = 64_000

// decisionStateLongContextBudgetBytes is the state budget for jev-1.16.0 in
// long-context mode: 256 KB, with a buffer under the 262k per-request limit.
// Measured 2026-12-21 bytes per token: digit lists 1.02, random hex 1.09, base64
// 1.41, punctuation 1.59, Go source 3.4. So even the densest sample is about 251k
// tokens at 256 KB and still fits with the questions; 384 KB of hex was refused.
const decisionStateLongContextBudgetBytes = 256_000

// jevLongContextModel is the one TypeSafe model id that accepts long-context mode.
// It is an EXACT match on the pinned versioned id. The movable "jev-latest" alias
// and jev-1.14.0 keep the default limit: TypeSafe offers the header on older
// versions too, but only 1.16 was asked for.
const jevLongContextModel = "jev-1.16.0"

// supportsLongContext reports whether a TypeSafe model id accepts the
// TypeSafe-Danger-Zone-Long-Context header. It is the single source for both the
// header and the state budget.
func supportsLongContext(model string) bool {
	return model == jevLongContextModel
}

// TypeSafe's default limits are two: state plus the LONGEST question <= 32k
// tokens, and state plus ALL questions <= 64k tokens. A token is never under
// about 1 byte, so a request whose bytes are under these numbers cannot exceed
// the limit. Images are excluded because their base64 bytes are not tokens.
//
// longContextStateQuestionBytes bounds the state plus the largest question.
// longContextBodyBytes bounds the whole text body (model, state, questions).
const (
	longContextStateQuestionBytes = 28_000
	longContextBodyBytes          = 56_000
)

// decisionBudgetFor returns the state budget, in marshalled bytes, for a TypeSafe
// model id.
func decisionBudgetFor(model string) int {
	if supportsLongContext(model) {
		return decisionStateLongContextBudgetBytes
	}
	return decisionStateBudgetBytes
}

// deciderStateBudget returns the state budget of a decision backend. Only a
// *TypesafeClient has a model that changes it; clef and anything else keep the
// default. It is a package function rather than a Decider method, so the Decider
// interface stays four methods wide.
func deciderStateBudget(d Decider) int {
	if ts, ok := d.(*TypesafeClient); ok && ts != nil {
		return decisionBudgetFor(ts.Model)
	}
	return decisionStateBudgetBytes
}

// imageStateAllowanceBytes is what a request that carries an image takes from its
// own state budget. The image is not measured by the byte budget: it costs input
// tokens, not state bytes. A 1280x800 PNG costs about 3,000 tokens, which at about
// 3 bytes per token is the 9,000 bytes reserved here, so an image-carrying caller
// subtracts this from its budget and keeps the rest for the state.
const imageStateAllowanceBytes = 9_000

// statePreviewBytes is the per-field preview size projection aims for.
//
// Projection retries at progressively smaller previews (see prepareDecisionState)
// rather than committing to one number, so a state carrying many bulky fields
// still converges instead of being refused when a single fixed preview would
// have fitted.
const statePreviewBytes = 4096

// stateProjectedPreviews is the ladder of preview sizes tried, in order.
var stateProjectedPreviews = []int{statePreviewBytes, 1024, 256, 64}

// stateProjectionKey is the top-level state field that records that projection
// ran and which fields it clipped.
//
// It is STRUCTURED and TOP-LEVEL on purpose. The permission judge already has a
// truncation protocol — interpreter.source.truncated, executed_scripts[].truncated,
// "do not approve on a partial view", and the truncated_or_unknown concern that
// drops the confidence floor. Projection would otherwise be a second, UNSIGNALLED
// truncation: a marker buried inside a preview string, invisible to a judge that
// was explicitly taught to distrust partial views. Reusing the existing protocol
// means the auto-allow path cannot silently grade a clipped `write`.
const stateProjectionKey = "_projection"

// bulkyStateKeys are the field names whose VALUES are file contents, diff bodies
// or similar bulky payloads. Only these are projected.
//
// This is an allowlist on purpose. Projecting every oversized string would make
// refusal effectively unreachable — almost any state could be shrunk to fit —
// and an unreachable refusal is an untested branch. Keeping the list explicit
// means "this state is too big and we will not silently mangle it" stays a real,
// exercised outcome.
var bulkyStateKeys = map[string]bool{
	"arguments_raw": true,
	"body":          true,
	"code":          true,
	"content":       true,
	"diff":          true,
	"file_content":  true,
	"new_string":    true,
	"new_str":       true,
	"old_string":    true,
	"old_str":       true,
	"output":        true,
	"output_text":   true,
	"patch":         true,
	"result":        true,
	"source":        true,
	"source_code":   true,
	"stderr":        true,
	"stdout":        true,
	"text":          true,
}

// prepareDecisionState measures a judge state and, when it is over budget,
// projects its bulky fields down to a bounded preview.
//
// budget is the caller's marshalled-byte limit: decisionBudgetFor(model) for a
// TypeSafe request, decisionStateBudgetBytes for clef and for fixed pre-checks.
// It is a parameter so a long-context model is measured against its own budget
// while clef keeps the default.
//
// It returns (prepared, projected, err):
//
//   - projected == false: the state was within budget and is returned untouched.
//     The common case must stay byte-identical, or every judge's prompt changes
//     for no reason.
//   - projected == true: bulky fields were truncated. A truncation marker is
//     always embedded, so the judge can tell a preview from a whole file and
//     does not grade an invisible tail as if it were the real thing.
//   - err != nil: the state cannot be brought under budget and must NOT be sent.
//
// On refusal it returns nil and an error. It deliberately does NOT fall back to
// the other backend, and it does NOT silently send an over-budget state: a
// silent provider switch on the permission path would make "which model decided
// this?" unanswerable, and silently truncating the command a judge is being
// asked about is a safety problem rather than a UX one. Both backends surface the
// error to their caller, which already defers to the human.
func prepareDecisionState(state any, budget int) (any, bool, error) {
	size, err := marshalledDecisionStateSize(state)
	if err != nil {
		return nil, false, err
	}
	if size <= budget {
		return state, false, nil
	}

	fields, ok := state.(map[string]any)
	if ok {
		for _, preview := range stateProjectedPreviews {
			collector := &truncationRecorder{}
			projected := projectDecisionState(fields, preview, collector)
			psize, perr := marshalledDecisionStateSize(projected)
			if perr != nil {
				return nil, false, perr
			}
			if psize <= budget {
				projected[stateProjectionKey] = map[string]any{
					"applied": true,
					"fields":  collector.names(),
				}
				return projected, true, nil
			}
		}
	}
	return nil, false, fmt.Errorf("decision state is %d bytes, over the %d byte budget, and no projection of its bulky fields brings it under: refusing rather than sending a mangled or over-budget state", size, budget)
}

// marshalledDecisionStateSize measures the JSON the backend will actually
// receive, which is the payload PLUS framing. Sizing a test or a guard against
// the payload alone is the mistake this function exists to prevent: a 100-byte
// payload marshals to 116 bytes.
func marshalledDecisionStateSize(state any) (int, error) {
	raw, err := json.Marshal(state)
	if err != nil {
		return 0, fmt.Errorf("measure decision state: %w", err)
	}
	return len(raw), nil
}

// projectDecisionState returns a copy of fields with every bulky value replaced
// by a bounded preview. It never mutates the caller's map, because the same
// state may be reused by a second judge or re-read for debug output.
//
// It recurses into nested maps and slices, since the permission judge nests the
// offending payload as arguments.content rather than a top-level field.
func projectDecisionState(fields map[string]any, preview int, rec *truncationRecorder) map[string]any {
	out := make(map[string]any, len(fields))
	for k, v := range fields {
		if bulkyStateKeys[k] {
			out[k] = projectDecisionValue(k, v, preview, rec)
			continue
		}
		out[k] = projectNested(k, v, preview, rec)
	}
	return out
}

// truncationRecorder collects the dotted paths projection actually clipped, so
// the state can tell the judge which content it is NOT seeing.
type truncationRecorder struct{ seen map[string]bool }

func (r *truncationRecorder) note(path string) {
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	r.seen[path] = true
}

func (r *truncationRecorder) names() []string {
	out := make([]string, 0, len(r.seen))
	for k := range r.seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// projectDecisionValue truncates a single bulky value, whatever shape it has.
func projectDecisionValue(path string, v any, preview int, rec *truncationRecorder) any {
	switch t := v.(type) {
	case string:
		return truncateStateValue(path, t, preview, rec)
	case map[string]any:
		return projectDecisionState(t, preview, rec)
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = projectDecisionValue(fmt.Sprintf("%s[%d]", path, i), e, preview, rec)
		}
		return out
	case []map[string]any:
		return projectMapSlice(path, t, preview, rec)
	default:
		return v
	}
}

// projectMapSlice handles the typed []map[string]any that judge states use for
// their lists (the goal judge's transcript_tail, the discovery candidates). A
// type switch on []any alone misses it, which left those lists unprojected: an
// over-budget state was then refused instead of previewed.
func projectMapSlice(path string, t []map[string]any, preview int, rec *truncationRecorder) []map[string]any {
	out := make([]map[string]any, len(t))
	for i, e := range t {
		out[i] = projectNested(fmt.Sprintf("%s[%d]", path, i), e, preview, rec).(map[string]any)
	}
	return out
}

// projectNested walks a non-bulky value looking for bulky keys further down.
func projectNested(path string, v any, preview int, rec *truncationRecorder) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			child := path + "." + k
			if bulkyStateKeys[k] {
				out[k] = projectDecisionValue(child, e, preview, rec)
			} else {
				out[k] = projectNested(child, e, preview, rec)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = projectNested(fmt.Sprintf("%s[%d]", path, i), e, preview, rec)
		}
		return out
	case []map[string]any:
		return projectMapSlice(path, t, preview, rec)
	default:
		return v
	}
}

// truncateStateValue clips s to preview bytes and appends an explicit marker.
//
// The marker is not decoration. Without it the judge cannot distinguish a
// preview from a complete file and may treat the clipped tail as the whole
// input, which is precisely the invisible-truncation failure the projection
// exists to avoid.
func truncateStateValue(path, s string, preview int, rec *truncationRecorder) any {
	if len(s) <= preview {
		return s
	}
	rec.note(path)
	return s[:preview] + fmt.Sprintf("\n... [truncated for the judge: %d of %d bytes shown]", preview, len(s))
}

// probabilitySumTolerance is how far a returned probability set may miss 1.
//
// It suits values rounded to a few decimal places. A one-part-in-a-million
// tolerance would reject ordinary backend output and turn a real verdict into
// "no verdict". Erring TIGHT is the safe direction, because rejection is
// fail-open: an over-tight tolerance merely makes the judge less effective,
// while an over-loose one lets a malformed distribution gate on a decision.
const probabilitySumTolerance = 1e-3

// validateAnswer reports whether an answer may be trusted to gate on.
//
// A rejected answer must cause the caller to KEEP the candidate. This is the most
// important property in the file: the zero value of Noul is 0, which every
// relevance judge reads as "definitely irrelevant" and therefore vetoes. A
// fail-closed bug would otherwise be hiding inside a system whose contract is
// fail-open.
func validateAnswer(q TypesafeQuestion, ans TypesafeAnswer) error {
	if ans.Type != q.Type {
		return fmt.Errorf("answer type %q disagrees with question type %q", ans.Type, q.Type)
	}
	switch ans.Type {
	case "choice":
		if ans.Choice == "" {
			return fmt.Errorf("choice answer selected no option")
		}
		if len(q.Criteria) > 0 {
			if _, ok := q.Criteria[ans.Choice]; !ok {
				return fmt.Errorf("choice %q is not one of the %d offered options", ans.Choice, len(q.Criteria))
			}
		}
		if err := validateProbabilities(ans.Probabilities); err != nil {
			return err
		}
	case "noul":
		if err := validateUnitInterval("noul", ans.Noul); err != nil {
			return err
		}
	case "score":
		// Score has no documented range, so only finiteness is meaningful here.
		if math.IsNaN(ans.Score) || math.IsInf(ans.Score, 0) {
			return fmt.Errorf("score is not finite: %v", ans.Score)
		}
	default:
		return fmt.Errorf("unknown answer type %q", ans.Type)
	}
	if err := validateUnitInterval("confidence", ans.Confidence); err != nil {
		return err
	}
	return nil
}

// validateProbabilities checks each probability is a real probability and that
// the set is normalised.
func validateProbabilities(p map[string]float64) error {
	if len(p) == 0 {
		return nil
	}
	sum := 0.0
	for k, v := range p {
		if err := validateUnitInterval("probability "+k, v); err != nil {
			return err
		}
		sum += v
	}
	if math.Abs(sum-1) > probabilitySumTolerance {
		return fmt.Errorf("probabilities sum to %v, want 1 within %v", sum, probabilitySumTolerance)
	}
	return nil
}

// validateUnitInterval rejects anything outside [0,1], including NaN and the
// infinities. Go's comparison operators make every one of these false against
// NaN, so a naive `v < 0 || v > 1` would ACCEPT NaN — hence the explicit check.
func validateUnitInterval(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s is not finite: %v", name, v)
	}
	if v < 0 || v > 1 {
		return fmt.Errorf("%s is %v, outside the unit interval [0,1]", name, v)
	}
	return nil
}
