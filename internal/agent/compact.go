package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
)

// Token estimation constants. The base heuristic is ~4 chars per token for regular
// (non-CJK) text. Extended thinking / reasoning content is billed separately and costs
// ~2-3x more per character due to different tokenization and special handling by the LLM
// provider. Message framing overhead (role markers, JSON structure) adds ~50-100 tokens
// per message.
//
// The active chars-per-token ratio is resolved per provider/model by charsPerTokenFor so
// the estimate tracks each family's tokenizer. When the provider/model is unknown we fall
// back to defaultCharsPerToken (a conservative 4) rather than fail — see charsPerTokenFor.
const (
	charsPerToken = 4 // used only for the summary-prompt *budget* (summary model window); kept conservative

	// defaultCharsPerToken is the ratio used when provider/model is unknown.
	// Conservative (slightly over-counts English) so the compaction threshold
	// check stays safe — compacting a little early beats risking an overflow.
	defaultCharsPerToken = 4.0
	// cjkCharsPerToken: CJK scripts pack ~2 chars per token. Mixed content is
	// split and each part estimated with its own ratio.
	cjkCharsPerToken = 2.0

	framingOverheadPerMessage    = 75  // ~75 tokens for role, content key, JSON overhead
	messageStructureCharOverhead = 300 // ~300 chars worth of overhead per message for structure
)

// charsPerTokenFor returns a chars-per-token ratio appropriate for the given
// provider and model. Tokenizers differ by family; an exact match is unnecessary
// for a threshold estimate, but using a family-appropriate ratio keeps the result
// within ~10-15% of the true count for all major SOTA models.
//
// Matching is deliberately prefix/substring-based so it tolerates common suffixes
// and qualifiers that providers append to model ids (e.g. "-free", "-preview",
// "-latest", snapshot/build tags) — "gpt-4o-free", "claude-3-5-sonnet-free", and
// "deepseek-chat-free" all still resolve to their family. Unknown providers/models
// fall back to defaultCharsPerToken (4), which is safe for the compaction decision.
func charsPerTokenFor(provider, model string) float64 {
	p := strings.ToLower(provider)
	m := strings.ToLower(model)
	// Model-name brand matches first (provider may be a generic router).
	switch {
	case strings.Contains(m, "claude"):
		return 3.4 // Anthropic tokenizes English code efficiently
	case strings.Contains(m, "gpt") || strings.HasPrefix(m, "o1") ||
		strings.HasPrefix(m, "o3") || strings.HasPrefix(m, "o4"):
		return 4.0 // OpenAI
	case strings.Contains(m, "gemini") || strings.Contains(m, "gemma"):
		return 4.0 // Google
	case strings.Contains(m, "deepseek"):
		return 3.8
	case strings.Contains(m, "minimax") || strings.Contains(m, "abab"):
		return 3.5
	case strings.Contains(m, "glm") || strings.Contains(m, "z.ai") || strings.Contains(m, "zai"):
		return 3.6 // Z.AI / ChatGLM
	case strings.Contains(m, "qwen") || strings.Contains(m, "tongyi"):
		return 3.6 // Alibaba
	case strings.Contains(m, "kimi"):
		return 3.6 // Moonshot Kimi
	case strings.Contains(m, "hunyuan") || strings.Contains(m, "hy3"):
		return 3.6 // Tencent Hunyuan
	case strings.Contains(m, "mimo"):
		return 3.8 // Xiaomi Mimo
	case strings.Contains(m, "llama") || strings.Contains(m, "mistral") ||
		strings.Contains(m, "mixtral") || strings.Contains(m, "grok"):
		return 3.8
	case strings.Contains(m, "yi-") || strings.Contains(m, "yi1"):
		return 3.8 // 01.AI
	case strings.Contains(m, "phi"):
		return 3.8 // Microsoft Phi
	}
	// Fall back to provider for routers that expose it (e.g. "opencode-go"
	// routes to DeepSeek; "copilot" is OpenAI-backed).
	switch {
	case strings.Contains(p, "anthropic"):
		return 3.4
	case strings.Contains(p, "openai"), strings.Contains(p, "copilot"):
		return 4.0
	case strings.Contains(p, "google"), strings.Contains(p, "gemini"):
		return 4.0
	case strings.Contains(p, "deepseek"), strings.Contains(p, "opencode"):
		return 3.8
	case strings.Contains(p, "minimax"):
		return 3.5
	case strings.Contains(p, "z.ai"), strings.Contains(p, "zai"):
		return 3.6
	case strings.Contains(p, "alibaba"), strings.Contains(p, "qwen"):
		return 3.6
	case strings.Contains(p, "moonshot"):
		return 3.6 // Moonshot Kimi
	case strings.Contains(p, "tencent"):
		return 3.6 // Tencent Hunyuan
	case strings.Contains(p, "xiaomi"):
		return 3.8 // Xiaomi Mimo
	case strings.Contains(p, "meta"), strings.Contains(p, "llama"):
		return 3.8
	case strings.Contains(p, "x-ai"), strings.Contains(p, "grok"):
		return 3.8
	}
	// Unknown model AND unknown provider (local LM Studio, custom endpoints,
	// future SOTA models we haven't enumerated): conservative default.
	return defaultCharsPerToken
}

// isCJK reports whether r is a CJK/Hangul/Kana rune. Used to split mixed text so
// each script is estimated with its own chars-per-token ratio.
func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// splitCJK counts CJK vs non-CJK runes in s. Rune-based (not byte-based) so the
// estimate is correct for multi-byte scripts.
func splitCJK(s string) (cjk, non int) {
	for _, r := range s {
		if isCJK(r) {
			cjk++
		} else {
			non++
		}
	}
	return
}

// CompactResult describes the outcome of a compaction pass.
//
// When OK is true, the caller should splice its message list by replacing
// messages[ReplaceFrom:ReplaceTo] with the single Summary message. When OK
// is false, Err carries the reason (or it is nil if compaction was skipped
// because the threshold was not reached).
type CompactResult struct {
	OK          bool
	ReplaceFrom int
	ReplaceTo   int
	Summary     Message
	OriginalLen int
	// Note carries user-visible details about how the pass ran (e.g. batch
	// count, messages dropped for size) for display next to the banner.
	Note string
	Err  error
}

// ErrCompactionTimeout identifies a timeout owned by compaction itself. A
// different context cancellation (for example a request shutdown) must not be
// classified as a provider timeout by callers.
var ErrCompactionTimeout = errors.New("compaction timed out")

// ErrCompactionCanceled identifies a pass the user (or the session Stop)
// explicitly cancelled via CancelCompaction. It is deliberately distinct from
// a bare provider context.Canceled: the latter, observed while the HTTP
// request is still alive, remains a real failure (see HandleCompactSession).
var ErrCompactionCanceled = errors.New("compaction cancelled by user")

// beginCompactPass creates the operation context for one compaction pass and
// registers its cancel func so CancelCompaction can interrupt it. The returned
// release func unregisters the pass and releases the context; callers must
// defer it around the whole pass.
func (a *Agent) beginCompactPass() (context.Context, func()) {
	ctx, cancel := newCompactOperationContext()
	id := a.registerCompactPass(cancel)
	return ctx, func() {
		a.unregisterCompactPass(id)
		cancel(ErrCompactionCanceled)
	}
}

func (a *Agent) registerCompactPass(cancel context.CancelCauseFunc) uint64 {
	a.compactPassMu.Lock()
	defer a.compactPassMu.Unlock()
	if a.compactPassCancels == nil {
		a.compactPassCancels = make(map[uint64]context.CancelCauseFunc)
	}
	a.compactPassSeq++
	id := a.compactPassSeq
	a.compactPassCancels[id] = cancel
	return id
}

func (a *Agent) unregisterCompactPass(id uint64) {
	a.compactPassMu.Lock()
	defer a.compactPassMu.Unlock()
	delete(a.compactPassCancels, id)
}

// CancelCompaction interrupts every in-flight compaction pass for this agent
// (manual or automatic) with cause ErrCompactionCanceled. Returns true when at
// least one pass was cancelled. Safe to call when nothing is compacting.
func (a *Agent) CancelCompaction() bool {
	a.compactPassMu.Lock()
	cancels := make([]context.CancelCauseFunc, 0, len(a.compactPassCancels))
	for _, c := range a.compactPassCancels {
		cancels = append(cancels, c)
	}
	a.compactPassMu.Unlock()
	for _, c := range cancels {
		c(ErrCompactionCanceled)
	}
	return len(cancels) > 0
}

// compactOverallCap bounds one complete manual or automatic compaction pass.
// It is a variable so tests can exercise the cap without waiting 30 minutes;
// production callers never override it.
var compactOverallCap = 30 * time.Minute

// contextCause returns the cancellation cause when available, falling back to
// the standard context error for older/custom contexts.
func contextCause(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	return ctx.Err()
}

// newCompactOperationContext creates the hard upper bound for one complete
// compaction pass. Per-batch inactivity contexts are children of this context,
// so the cap also interrupts a batch that is still receiving tokens.
func newCompactOperationContext() (context.Context, context.CancelCauseFunc) {
	limit := compactOverallCap
	// The parent carries the caller's cancel cause (ErrCompactionCanceled for a
	// user cancel); the child owns the overall deadline so it still fires
	// ErrCompactionTimeout. Cancelling the parent propagates its cause to the
	// child, so context.Cause(child) reports which one ended the pass. The
	// parent is cancelled BEFORE the child's timeout cancel: doing it the other
	// way would set the child's cause to context.Canceled and lose the reason.
	parent, cancelParent := context.WithCancelCause(context.Background())
	ctx, cancelTimeout := context.WithTimeoutCause(parent, limit, ErrCompactionTimeout)
	return ctx, func(cause error) {
		cancelParent(cause)
		cancelTimeout()
	}
}

// tokenEstimate is a coarse heuristic used when real Usage data is unavailable.
// It splits text by script (CJK vs non-CJK), applies the provider/model ratio
// (cpt) to non-CJK and cjkCharsPerToken to CJK, and bills extended-thinking
// reasoning content at ~2x density. Includes per-message framing overhead.
// WARNING: off by ~10-15%; prefer real Usage data from the API when available.
func tokenEstimate(m Message, cpt float64) int {
	if cpt <= 0 {
		cpt = defaultCharsPerToken
	}
	cjk, non := splitCJK(m.Content)
	rcjk, rnon := splitCJK(m.ReasoningContent)
	for _, tc := range m.ToolCalls {
		c, n := splitCJK(tc.Function.Name + tc.Function.Arguments)
		cjk += c
		non += n
	}
	// Non-CJK uses the family ratio; CJK packs ~2 chars/token. Reasoning content
	// is more token-dense, so halve the divisor for each script.
	nonTokens := int(float64(non) / cpt)
	cjkTokens := int(float64(cjk) / cjkCharsPerToken)
	reasoningTokens := int(float64(rnon)/(cpt/2.0)) + int(float64(rcjk)/(cjkCharsPerToken/2.0))
	return nonTokens + cjkTokens + reasoningTokens + framingOverheadPerMessage
}

func messagesTokens(msgs []Message, cpt float64) int {
	if cpt <= 0 {
		cpt = defaultCharsPerToken
	}
	n := 0
	for _, m := range msgs {
		n += tokenEstimate(m, cpt)
	}
	// Add aggregate overhead for message structure and separators.
	n += len(msgs) * int(float64(messageStructureCharOverhead)/cpt)
	return n
}

// findTurnBoundary walks backward through messages and returns the index of
// the start of the Nth-most-recent user turn (a turn starts at role=user).
// Returns 0 if fewer than N user turns exist.
func findTurnBoundary(msgs []Message, recentTurns int) int {
	if recentTurns <= 0 {
		return len(msgs)
	}
	seen := 0
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			seen++
			if seen >= recentTurns {
				return i
			}
		}
	}
	return 0
}

// findTokenTail walks backward from the end of msgs accumulating a token
// estimate, and returns the index of the first message such that the suffix
// msgs[idx:] stays within maxTokens. This bounds the retained "recent" context
// by size rather than by user-turn count — necessary for long single-user-turn
// agentic runs, where KeepRecentTurns resolves to the whole conversation and
// would otherwise never compact. The caller must still run safeCut so tool-call
// pairs stay intact. Returns start when maxTokens <= 0 (budget disabled) or
// when the entire tail already fits within the budget.
func findTokenTail(msgs []Message, start, maxTokens int, cpt float64) int {
	if maxTokens <= 0 {
		return start
	}
	if start < 0 {
		start = 0
	}
	i := len(msgs) - 1
	acc := 0
	for i >= start {
		acc += tokenEstimate(msgs[i], cpt)
		if acc > maxTokens {
			break
		}
		i--
	}
	if i < start {
		i = start
	}
	return i
}

// safeCut walks `cut` backward until messages[cut:] is a self-contained API
// request: every role=tool in the suffix has its matching assistant{ToolCalls}
// also in the suffix, AND every assistant{ToolCalls} in the suffix has a
// matching role=tool result. Returns the adjusted cut index (>= 0, <= cut).
func safeCut(msgs []Message, cut int) int {
	if cut <= 0 {
		return 0
	}
	if cut >= len(msgs) {
		cut = len(msgs)
	}
	for cut > 0 {
		// Build sets of assistant tool_call IDs and tool result IDs in the suffix [cut:].
		suffixCallIDs := map[string]struct{}{}
		suffixResultIDs := map[string]struct{}{}
		for i := cut; i < len(msgs); i++ {
			if msgs[i].Role == "assistant" {
				for _, tc := range msgs[i].ToolCalls {
					if tc.ID != "" {
						suffixCallIDs[tc.ID] = struct{}{}
					}
				}
			}
			if msgs[i].Role == "tool" && msgs[i].ToolID != "" {
				suffixResultIDs[msgs[i].ToolID] = struct{}{}
			}
		}
		safe := true
		// Every tool result must have a matching assistant tool_call.
		for i := cut; i < len(msgs); i++ {
			if msgs[i].Role == "tool" && msgs[i].ToolID != "" {
				if _, ok := suffixCallIDs[msgs[i].ToolID]; !ok {
					safe = false
					break
				}
			}
		}
		if safe {
			// Every assistant tool_call must have a matching tool result.
			for id := range suffixCallIDs {
				if _, ok := suffixResultIDs[id]; !ok {
					safe = false
					break
				}
			}
		}
		if safe {
			return cut
		}
		cut--
	}
	return 0
}

// findPrefixEnd determines how much of the front of `msgs` to keep verbatim:
// the leading run of role=system messages (typically one), plus the first user
// message if one immediately follows. This anchors the conversation with the
// original ask so the model never loses sight of why it was invoked.
func findPrefixEnd(msgs []Message) int {
	i := 0
	for i < len(msgs) && msgs[i].Role == "system" {
		// Stop before a compaction summary — it's conversation history,
		// not part of the base prompt prefix.
		if strings.HasPrefix(msgs[i].Content, compactionSummaryMarker) {
			break
		}
		i++
	}
	if i < len(msgs) && msgs[i].Role == "user" {
		i++
	}
	return i
}

// compactionSummaryMarker prefixes the Content of any synthetic system
// message produced by compaction. It lets later compactions locate the
// previous anchored summary so they can update it in place instead of
// re-summarising blended history.
const compactionSummaryMarker = "[ocode:compaction-summary]"

// findPreviousSummary scans messages for the most recent compaction summary
// (a role=system message whose Content begins with compactionSummaryMarker).
// Returns the summary body (marker stripped) and the index in msgs, or
// ("", -1) when no prior summary exists.
func findPreviousSummary(msgs []Message) (string, int) {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "system" {
			continue
		}
		if !strings.HasPrefix(msgs[i].Content, compactionSummaryMarker) {
			continue
		}
		body := strings.TrimSpace(strings.TrimPrefix(msgs[i].Content, compactionSummaryMarker))
		return body, i
	}
	return "", -1
}

// pruneToolResults returns a copy of middle with each role=tool Content
// shrunk to maxChars + a "<N chars pruned>" suffix when it exceeds the cap.
// Other messages pass through untouched. This runs before summarisation so
// the summary model spends its budget on signal, not on cargo log output.
// In-memory only — the original messages on the agent are unmodified, since
// the splice replaces the middle wholesale with the new summary.
// compactPruneToolMaxChars mirrors opencode's TOOL_OUTPUT_MAX_CHARS (2000).
const compactPruneToolMaxChars = 2000

// Keep enough budget to preserve the prune suffix after a tool result has been
// capped to compactPruneToolMaxChars.
const compactRenderedToolMaxChars = compactPruneToolMaxChars + 128

// compactSummaryMaxOutputTokensFallback is used only when the summary
// client's model is absent from the models.dev registry (ModelMaxOutputTokens
// returns 0) and its real completion-token cap can't be looked up. The
// registry value is preferred (see runSummary) so the cap always matches
// what the model can actually produce, rather than an arbitrary guess.
const compactSummaryMaxOutputTokensFallback = 8192

func pruneToolResults(middle []Message, maxChars int) []Message {
	if maxChars <= 0 {
		return middle
	}
	out := make([]Message, len(middle))
	for i, m := range middle {
		if m.Role == "tool" && len(m.Content) > maxChars {
			pruned := len(m.Content) - maxChars
			m.Content = m.Content[:maxChars] + fmt.Sprintf("\n... [pruned %d chars from tool output before summarisation]", pruned)
		}
		out[i] = m
	}
	return out
}

// compactionSystemPrompt is the instruction prepended to every compaction
// summary call. Also exposed as the SystemPrompt of the hidden "compaction"
// registry agent so users can override it via .opencode/agents/compaction.md.
const compactionSystemPrompt = `You are an anchored context summariser for an ongoing coding-assistant conversation. ` +
	`Produce a single durable summary that the assistant can rely on after older turns are dropped from the context window. ` +
	`If a <previous-summary> block is supplied, update it: merge in new facts from the conversation segment and keep it current. ` +
	`Entries under "User Directives (verbatim)", "Key Decisions", and "Constraints & Preferences" are append-only: never remove, weaken, or paraphrase them away unless the conversation segment shows the user explicitly reversing them — mark such entries "(superseded: <why>)" instead of deleting. ` +
	`If no previous summary is supplied, create a fresh summary from the conversation segment. ` +
	`Do not narrate that you are summarising. Do not include filler. Preserve exact file paths, function names, command strings, identifiers, and error text. ` +
	`Keep the ENTIRE summary compact: target under roughly 1500 tokens (~6000 characters). When updating a previous summary, COMPRESS rather than append — merge related bullets, drop or shorten obsolete and low-signal entries, and never let the summary grow unbounded across repeated compactions. You decide what to shorten; preserve the headers, the user's verbatim directives, and the most recent, still-relevant signal.`

// summaryTemplate is the fixed Markdown structure every summary must follow.
// Every section must appear, even if its content is "(none)". Keeping the
// structure stable lets later compactions reliably update prior summaries.
const summaryTemplate = `Output exactly this Markdown structure and keep the section order unchanged:
---
## Original Request
- [the user's initial ask, in their words]

## Current Scope
- [what is being worked on now; note each scope change since the original request, or "(same as original request)"]

## User Directives (verbatim)
- [standing instructions, conditions, and corrections quoted exactly as the user stated them, or "(none)"]

## Constraints & Preferences
- [user constraints, preferences, specs, or "(none)"]

## Progress
### Done
- [completed work or "(none)"]

### In Progress
- [current work or "(none)"]

### Blocked
- [blockers or "(none)"]

## Current Work
- [precisely what was happening in the most recent messages of the segment, or "(none)"]

## Key Decisions
- [decision and why; mark reversed decisions "(superseded: <why>)" instead of deleting, or "(none)"]

## Errors & Fixes
- [what failed, root cause, what fixed it, and any user corrections, or "(none)"]

## Next Steps
- [ordered next actions or "(none)"]

## Critical Context
- [important technical facts, open questions, or "(none)"]

## Relevant Files
- [file or directory path: why it matters, or "(none)"]
---

Rules:
- Keep every section, even when empty.
- Use terse bullets, not prose paragraphs.
- Preserve exact file paths, commands, error strings, and identifiers when known.
- Keep the whole summary under ~6000 characters / ~1500 tokens. When extending a previous summary, compress old bullets instead of appending — you choose what to shorten.
- Do not mention the summary process or that context was compacted.`

// requiredSummarySections lists the headers a well-formed summary must
// contain; used to validate model output before it becomes the anchor for
// all future compactions.
var requiredSummarySections = []string{
	"## Original Request",
	"## Current Scope",
	"## User Directives (verbatim)",
	"## Constraints & Preferences",
	"## Progress",
	"## Current Work",
	"## Key Decisions",
	"## Errors & Fixes",
	"## Next Steps",
	"## Critical Context",
	"## Relevant Files",
}

// validateSummary returns an error naming the missing sections when the
// summary text does not contain every required header.
func validateSummary(text string) error {
	var missing []string
	for _, h := range requiredSummarySections {
		if !strings.Contains(text, h) {
			missing = append(missing, h)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("summary missing sections: %s", strings.Join(missing, ", "))
	}
	return nil
}

// compactUserMsgMaxChars caps user-message fragments in the summary input.
// User messages are the highest-signal content (directives, corrections,
// scope changes) so they get a much larger budget than tool noise.
const compactUserMsgMaxChars = 12000

// renderMiddleFragments pre-renders each middle message as a transcript
// fragment. Tool results are labelled with the tool's name (resolved from the
// matching assistant tool_call) rather than the opaque call ID. Non-marker
// system messages are rendered as [context] so injected context (hooks,
// skills, reminders) survives summarisation.
func renderMiddleFragments(middle []Message) []string {
	toolNames := map[string]string{}
	for _, m := range middle {
		if m.Role != "assistant" {
			continue
		}
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				toolNames[tc.ID] = tc.Function.Name
			}
		}
	}

	fragments := make([]string, 0, len(middle))
	for _, m := range middle {
		var b strings.Builder
		switch m.Role {
		case "user":
			fmt.Fprintf(&b, "[user]: %s", truncateForSummary(m.Content, compactUserMsgMaxChars))
		case "assistant":
			if m.ReasoningContent != "" {
				fmt.Fprintf(&b, "[assistant reasoning]: %s\n", truncateForSummary(m.ReasoningContent, 1500))
			}
			if m.Content != "" {
				fmt.Fprintf(&b, "[assistant]: %s", truncateForSummary(m.Content, 4000))
			}
			for _, tc := range m.ToolCalls {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				fmt.Fprintf(&b, "[tool_call %s]: %s", tc.Function.Name, truncateForSummary(tc.Function.Arguments, 800))
			}
		case "tool":
			toolName := toolNames[m.ToolID]
			if toolName == "" {
				toolName = m.ToolID
			}
			fmt.Fprintf(&b, "[tool_result %s]: %s", toolName, truncateForSummary(m.Content, compactRenderedToolMaxChars))
		case "system":
			// System messages carry injected context worth preserving. A prior
			// compaction summary normally sits before the middle (it is the
			// anchor), but the manual re-compact path feeds it through here —
			// render its body so the model has something to re-summarise.
			content := m.Content
			if strings.HasPrefix(content, compactionSummaryMarker) {
				content = strings.TrimSpace(strings.TrimPrefix(content, compactionSummaryMarker))
				fmt.Fprintf(&b, "[previous summary to re-summarise]: %s", truncateForSummary(content, compactUserMsgMaxChars))
				break
			}
			fmt.Fprintf(&b, "[context]: %s", truncateForSummary(content, 4000))
		}
		if b.Len() > 0 {
			fragments = append(fragments, b.String())
		}
	}
	return fragments
}

// summaryChunkReservedChars is the share of the prompt budget reserved for
// the fixed instructions, the anchored previous summary, and the focus note
// when slicing the middle into batches.
const summaryChunkReservedFraction = 0.35

// chunkMiddleByBudget splits the middle messages into consecutive batches
// whose rendered fragments each fit the per-call prompt budget, so the whole
// middle can be summarised in sequential anchored passes instead of dropping
// the oldest messages outright. A single oversized message still forms its
// own batch; buildSummaryPrompt's last-resort trimming handles it.
func chunkMiddleByBudget(middle []Message, maxInputTokens int) [][]Message {
	if maxInputTokens <= 0 {
		maxInputTokens = 50000
	}
	budget := int(float64(maxInputTokens*charsPerToken) * (1 - summaryChunkReservedFraction))
	var chunks [][]Message
	var cur []Message
	curChars := 0
	for i, m := range middle {
		frags := renderMiddleFragments(middle[i : i+1])
		size := 0
		for _, f := range frags {
			size += len(f) + 2 // separator
		}
		if len(cur) > 0 && curChars+size > budget {
			chunks = append(chunks, cur)
			cur = nil
			curChars = 0
		}
		cur = append(cur, m)
		curChars += size
	}
	if len(cur) > 0 {
		chunks = append(chunks, cur)
	}
	return chunks
}

// buildSummaryPrompt assembles the prompt sent to the summary model. It walks
// the middle slice and emits a structured transcript that preserves tool
// calls, tool results, reasoning content, and injected context.
// If previousSummary is non-empty it is included as an anchor the model must
// update in place rather than re-synthesize from scratch. focus is optional
// user guidance (from "/compact <focus>") appended to the instructions.
// If the assembled prompt would exceed maxInputTokens, the oldest middle
// messages are dropped until it fits — callers should pre-chunk via
// chunkMiddleByBudget so this is a last resort, not the normal path.
func buildSummaryPrompt(middle []Message, maxInputTokens int, previousSummary, focus string) (string, int) {
	if maxInputTokens <= 0 {
		maxInputTokens = 50000
	}
	maxChars := maxInputTokens * charsPerToken

	fragments := renderMiddleFragments(middle)

	prev := strings.TrimSpace(previousSummary)

	// Drop oldest fragments until the full rendered prompt fits. Returns count
	// of dropped middle messages.
	dropped := 0
	joined := strings.Join(fragments, "\n\n")
	prompt := renderSummaryPrompt(prev, joined, dropped, focus)
	for len(prompt) > maxChars && len(fragments) > 1 {
		fragments = fragments[1:]
		dropped++
		joined = strings.Join(fragments, "\n\n")
		prompt = renderSummaryPrompt(prev, joined, dropped, focus)
	}

	// If an anchored previous summary still pushes us over the cap, shrink the
	// anchor section-by-section before sacrificing the most recent
	// conversation fragment. Headers always survive; tail sections (Next
	// Steps, Critical Context, Relevant Files) are never silently cut off.
	if len(prompt) > maxChars && prev != "" {
		prev = shrinkSummarySections(prev, maxChars, func(candidate string) string {
			return renderSummaryPrompt(candidate, joined, dropped, focus)
		})
		prompt = renderSummaryPrompt(prev, joined, dropped, focus)
	}

	// Last resort: trim the conversation segment itself while keeping the final
	// prompt under the configured cap.
	if len(prompt) > maxChars && joined != "" {
		joined = fitSummaryPromptSection(maxChars, joined, func(candidate string) string {
			return renderSummaryPrompt(prev, candidate, dropped, focus)
		})
		prompt = renderSummaryPrompt(prev, joined, dropped, focus)
	}

	return prompt, dropped
}

func renderSummaryPrompt(previousSummary, joined string, dropped int, focus string) string {
	var b strings.Builder
	if text, ok := config.ResolvePrompt("compaction", compactionSystemPrompt); ok {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	b.WriteString(summaryTemplate)
	b.WriteString("\n\n")
	if f := strings.TrimSpace(focus); f != "" {
		fmt.Fprintf(&b, "The user asked this compaction to pay particular attention to: %s\n\n", f)
	}
	if prev := strings.TrimSpace(previousSummary); prev != "" {
		b.WriteString("<previous-summary>\n")
		b.WriteString(prev)
		b.WriteString("\n</previous-summary>\n\n")
		b.WriteString("Update the summary above using the conversation segment below.\n\n")
	} else {
		b.WriteString("Create a new summary from the conversation segment below.\n\n")
	}
	if dropped > 0 {
		fmt.Fprintf(&b, "[NOTE: %d earlier messages omitted from this batch due to size.]\n\n", dropped)
	}
	b.WriteString("Conversation segment:\n\n")
	b.WriteString(joined)
	// Restate the task after the (possibly huge) transcript: with the
	// instructions only at the top, a long segment drowns them and the model
	// answers the conversation instead of emitting the template.
	b.WriteString("\n\n---\nEnd of conversation segment. Do not continue or answer it. ")
	b.WriteString("Respond now with ONLY the summary, starting with the \"## Original Request\" header and containing every template section in order.")
	return b.String()
}

// shrinkSummarySections fits an anchored previous summary into the prompt
// budget by trimming the longest section bodies first, keeping every "## "
// header intact. This replaces blind tail-truncation, which used to cut off
// whichever sections happened to sit at the end of the template.
func shrinkSummarySections(prev string, maxChars int, render func(string) string) string {
	if len(render(prev)) <= maxChars {
		return prev
	}
	lines := strings.Split(prev, "\n")
	// Group into sections: index 0 is any preamble before the first header.
	type section struct {
		header string // "" for preamble
		body   []string
	}
	sections := []section{{}}
	for _, ln := range lines {
		if strings.HasPrefix(ln, "## ") {
			sections = append(sections, section{header: ln})
			continue
		}
		sections[len(sections)-1].body = append(sections[len(sections)-1].body, ln)
	}
	rebuild := func() string {
		var b strings.Builder
		for i, s := range sections {
			if s.header != "" {
				if i > 0 {
					b.WriteString("\n")
				}
				b.WriteString(s.header)
				b.WriteString("\n")
			}
			b.WriteString(strings.Join(s.body, "\n"))
		}
		return b.String()
	}
	const minSectionChars = 200
	for {
		candidate := rebuild()
		if len(render(candidate)) <= maxChars {
			return candidate
		}
		// Halve the longest still-shrinkable section body.
		longest, longestLen := -1, minSectionChars
		for i, s := range sections {
			n := len(strings.Join(s.body, "\n"))
			if n > longestLen {
				longest, longestLen = i, n
			}
		}
		if longest < 0 {
			// Every section is already minimal; fall back to whole-string
			// binary-search truncation as the absolute last resort.
			return fitSummaryPromptSection(maxChars, candidate, render)
		}
		body := strings.Join(sections[longest].body, "\n")
		sections[longest].body = []string{truncatePromptSection(body, longestLen/2)}
	}
}

func fitSummaryPromptSection(maxChars int, value string, render func(string) string) string {
	if value == "" || len(render(value)) <= maxChars {
		return value
	}
	lo, hi := 0, len(value)
	best := ""
	for lo <= hi {
		mid := (lo + hi) / 2
		candidate := truncatePromptSection(value, mid)
		if len(render(candidate)) <= maxChars {
			best = candidate
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return best
}

func truncatePromptSection(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if len(s) <= max {
		return s
	}
	return s[:max] + fmt.Sprintf("... [+%d chars truncated]", len(s)-max)
}

func truncateForSummary(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + fmt.Sprintf("... [+%d chars truncated]", len(s)-max)
}

// runSummary invokes the summary client with a context deadline and retry
// loop. A response missing required template sections is treated as
// retryable; if retries are exhausted the best malformed response is still
// returned (with a debug warning) rather than failing the whole compaction.
// It is intentionally synchronous; callers run it from a goroutine.
func runSummary(ctx context.Context, client LLMClient, prompt string, maxRetries int, recordUsage func(*Message)) (string, error) {
	if client == nil {
		return "", errors.New("compact: no summary client")
	}
	// Capping max_tokens explicitly (rather than leaving it unset) matters
	// specifically for large-context summarisation: some OpenAI-compatible
	// routers (e.g. opencode-go) default an omitted max_tokens to the
	// model's remaining context window rather than its real completion cap,
	// and reject the request once that computed default exceeds the cap —
	// which is exactly what happens compacting a near-context-limit
	// conversation. Use the summary model's own registry-reported completion
	// cap (not an arbitrary constant) so the request always matches what the
	// model can actually produce; fall back to a conservative constant only
	// when the model is unknown to the registry. Passed via context (not a
	// client field) so it applies only to this call, not to any other
	// request sharing the client.
	maxOutputTokens := ModelMaxOutputTokens(client.GetProvider() + "/" + client.GetModel())
	if maxOutputTokens <= 0 {
		maxOutputTokens = compactSummaryMaxOutputTokensFallback
	}
	summaryCtx := context.WithValue(ctx, ctxKeyMaxTokens, int(maxOutputTokens))
	return runSummaryCall(ctx, maxRetries, recordUsage, func() (*Message, error) {
		if gc, ok := client.(*GenericClient); ok {
			return gc.ChatWithContext(summaryCtx, []Message{{Role: "user", Content: prompt}}, nil)
		}
		return client.Chat([]Message{{Role: "user", Content: prompt}}, nil)
	})
}

// runSummaryCall owns the retry, validation and cancellation handling shared by
// the batched summary (runSummary) and the inline summary (runInlineSummary);
// call performs one summary request.
func runSummaryCall(ctx context.Context, maxRetries int, recordUsage func(*Message), call func() (*Message, error)) (string, error) {
	var lastErr error
	malformed := ""
	// +1 grants one dedicated retry when the only failure is a malformed
	// (template-violating) summary, even with maxRetries=0.
	maxAttempts := maxRetries + 1
	for attempt := 0; attempt <= maxAttempts; attempt++ {
		if attempt > 0 {
			if attempt > maxRetries && malformed == "" {
				break // extra attempt is reserved for malformed output only
			}
			select {
			case <-ctx.Done():
				return "", summaryContextErr(ctx)
			case <-time.After(time.Duration(attempt) * 500 * time.Millisecond):
			}
		}
		done := make(chan summaryResult, 1)
		crashguard.Go(func() {
			resp, err := call()
			if err != nil {
				done <- summaryResult{"", err}
				return
			}
			if recordUsage != nil {
				recordUsage(resp)
			}
			done <- summaryResult{resp.Content, nil}
		})
		select {
		case <-ctx.Done():
			return drainBufferedSummary(done, ctx)
		case r := <-done:
			if r.err == nil && strings.TrimSpace(r.content) != "" {
				// A summary that completed before a racing cancel is still a
				// good summary; only failures consult the cancellation cause.
				if verr := validateSummary(r.content); verr != nil {
					emitDebug("COMPACT", fmt.Sprintf("attempt %d: %v; retrying (response %d chars, starts: %q)", attempt+1, verr, len(r.content), truncateForSummary(strings.TrimSpace(r.content), 200)))
					malformed = r.content
					lastErr = verr
					continue
				}
				return r.content, nil
			}
			if err := summaryContextErr(ctx); err != nil {
				return "", err
			}
			if r.err != nil {
				lastErr = r.err
			} else {
				lastErr = errors.New("compact: empty summary response")
			}
		}
	}
	if err := summaryContextErr(ctx); err != nil {
		return "", err
	}
	if malformed != "" {
		// A summary that misses sections still beats failing the compaction
		// outright; the next compaction pass re-imposes the template.
		emitDebug("COMPACT", fmt.Sprintf("using malformed summary after retries: %v", lastErr))
		return malformed, nil
	}
	return "", lastErr
}

// summaryResult is one attempt's outcome, delivered on runSummary's buffered
// channel so the producing goroutine never blocks.
type summaryResult struct {
	content string
	err     error
}

// usableSummary reports whether a delivered result is a summary worth keeping.
// It is deliberately conservative — a template-invalid summary is not usable
// here, because returning it from the cancellation drain would bypass the
// retry that the normal path would have performed for a malformed summary.
func usableSummary(r summaryResult) (string, bool) {
	if r.err != nil {
		return "", false
	}
	if validateSummary(r.content) != nil {
		return "", false
	}
	return r.content, true
}

// drainBufferedSummary rescues a summary that was already delivered when the
// compaction context ended. runSummary parks on the result channel and on
// ctx.Done() in one select, and Go picks uniformly at random when both cases
// are ready, so a summary that lands in the same instant the deadline fires
// would otherwise be discarded roughly half the time.
//
// A summary that has not landed yet is genuinely unavailable, and a buffered
// transport error loses to the cancellation cause, which explains more. Either
// way the caller gets summaryContextErr(ctx), so every cause in runSummary is
// labelled by exactly one rule.
//
// Call this only once ctx.Done() has already fired, which is the only place
// runSummary uses it. With a still-live context and an empty channel it returns
// ("", nil) — summaryContextErr reports nothing to cancel — so a caller that
// reached it on a live context would mistake "no summary yet" for "no
// cancellation", and would treat an empty string as a successful summary.
func drainBufferedSummary(done <-chan summaryResult, ctx context.Context) (string, error) {
	select {
	case r := <-done:
		if s, ok := usableSummary(r); ok {
			return s, nil
		}
	default:
	}
	return "", summaryContextErr(ctx)
}

// summaryContextErr classifies a failed compaction context by cause and
// returns nil while the context is still live. A deadline owned by compaction
// reports as a timeout; any other cancellation reports as a cancellation.
// The distinction is load-bearing: the remedies differ (raise the deadline vs
// find whatever cancelled the pass), and labelling every cancellation
// "timed out" is what produced the self-contradicting
// "compact: summary timed out: context canceled" that sent a real session's
// failure down the wrong diagnostic path.
func summaryContextErr(ctx context.Context) error {
	cause := contextCause(ctx)
	if cause == nil {
		return nil
	}
	if errors.Is(cause, ErrCompactionTimeout) {
		return fmt.Errorf("compact: summary timed out: %w", cause)
	}
	return fmt.Errorf("compact: summary cancelled: %w", cause)
}

// latestCompactionSummaryIndex returns the index of the most recent synthetic
// compaction summary message, or -1 if none exists.
func latestCompactionSummaryIndex(msgs []Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if strings.HasPrefix(msgs[i].Content, compactionSummaryMarker) {
			return i
		}
	}
	return -1
}

// CurrentContextEstimate returns the best estimate for the token count that
// will be sent on the next LLM request (excluding any new user prompt).
// It prefers real Usage data from the most recent API response and adds a
// heuristic estimate for any messages appended after that response.
func CurrentContextEstimate(msgs []Message, cpt float64) (tokens int, source string) {
	summaryIdx := latestCompactionSummaryIndex(msgs)
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Usage == nil {
			continue
		}

		hasTotalTokens := msgs[i].Usage.TotalTokens != nil && *msgs[i].Usage.TotalTokens > 0
		hasPromptTokens := msgs[i].Usage.PromptTokens != nil

		var base int64
		if hasTotalTokens {
			// TotalTokens is always cumulative (OpenAI-style). Trust it as-is.
			base = *msgs[i].Usage.TotalTokens
		} else if hasPromptTokens {
			// PromptTokens may be non-cumulative (e.g. opencode-go/minimax-m3
			// returns per-turn input_tokens, not the total context). Include
			// CompletionTokens for completeness.
			base = *msgs[i].Usage.PromptTokens
			if msgs[i].Usage.CompletionTokens != nil {
				base += *msgs[i].Usage.CompletionTokens
			}
		}

		if base > 0 {
			// Usage prior to the most recent compaction summary reflects the old
			// pre-compaction transcript shape. Ignore it and fall back to the
			// heuristic estimate so we don't show stale large-context usage.
			// Usage on messages AFTER the summary can also predate the compaction:
			// a splice keeps the retained tail's in-memory Usage (the same
			// Message values). Splice sites therefore clear Usage on the kept
			// tail (runCompact, spliceCompactResultLocked), so it is not trusted here.
			if summaryIdx >= 0 && i <= summaryIdx {
				break
			}

			tail := messagesTokens(msgs[i+1:], cpt)
			usageTokens := int(base)
			if tail > 0 {
				usageTokens += tail
			}

			// When TotalTokens is absent, the PromptTokens value may come from
			// a provider that reports per-turn (non-cumulative) counts —
			// floor against the full message heuristic so the context gauge
			// never shows a value below what the on-disk messages must cost.
			if !hasTotalTokens && hasPromptTokens {
				if fullHeuristic := messagesTokens(msgs, cpt); usageTokens < fullHeuristic {
					return fullHeuristic, "estimated"
				}
			}

			if tail > 0 {
				return usageTokens, "actual+tail"
			}
			return int(base), "actual"
		}
	}
	return messagesTokens(msgs, cpt), "estimated"
}

// shouldCompact decides whether the current message list warrants compaction.
// It uses CurrentContextEstimate so that messages appended after the latest
// Usage-bearing response (tool results, new user prompts, etc.) are counted.
// Falls back to a character heuristic with a 15% safety margin only when no
// Usage data exists at all.
func shouldCompact(msgs []Message, cfg compactRuntime) (bool, int) {
	if !cfg.Enabled {
		return false, 0
	}
	if len(msgs) < cfg.MinMessages {
		return false, 0
	}

	usedTokens, source := CurrentContextEstimate(msgs, charsPerTokenFor(cfg.Provider, cfg.Model))
	if source == "estimated" {
		// Apply 15% safety margin to account for reasoning content and message
		// framing overhead that may be underestimated in the heuristic
		usedTokens = int(float64(usedTokens) * 1.15)
	}

	limit := compactTriggerLimit(cfg)
	return usedTokens >= limit, usedTokens
}

// compactTriggerLimit is the effective auto-compaction ceiling: the smaller of
// TokenThreshold * model window (100k fallback when the window is unknown) and
// the absolute MaxInputTokens cap when set. Whichever is reached first fires.
func compactTriggerLimit(cfg compactRuntime) int {
	window := cfg.WindowTokens
	if window <= 0 {
		// No model window known: fall back to a conservative default so we compact
		// before hitting real limits. Allows compaction to trigger sooner when window
		// is unknown.
		window = 100_000
	}
	limit := int(float64(window) * cfg.TokenThreshold)
	if cfg.MaxInputTokens > 0 && cfg.MaxInputTokens < limit {
		limit = cfg.MaxInputTokens
	}
	return limit
}

// contextWithTimeout returns a context that fires after `seconds` seconds.
// A zero/negative value yields context.Background with a no-op cancel.
func contextWithTimeout(seconds int) (context.Context, context.CancelFunc) {
	if seconds <= 0 {
		return context.Background(), func() {}
	}
	return context.WithTimeout(context.Background(), time.Duration(seconds)*time.Second)
}

// inactivityContextWithParent creates a context that starts with an initial
// first-token allowance, then uses idle as the inactivity window after the
// first reset. The parent is the overall compaction operation context, so its
// hard cap also cancels an otherwise-active batch.
func inactivityContextWithParent(parent context.Context, idle, initial time.Duration) (context.Context, context.CancelFunc, func()) {
	if parent == nil {
		parent = context.Background()
	}
	if idle <= 0 {
		ctx, cancel := context.WithCancel(parent)
		return ctx, cancel, func() {}
	}
	if initial <= 0 {
		initial = idle
	}
	ctx, cancel := context.WithCancelCause(parent)
	deadline := time.Now().Add(initial)
	wake := make(chan struct{}, 1)
	var mu sync.Mutex
	reset := func() {
		mu.Lock()
		deadline = time.Now().Add(idle)
		mu.Unlock()
		select {
		case wake <- struct{}{}:
		default:
		}
	}
	crashguard.Go(func() {
		timer := time.NewTimer(time.Hour)
		defer timer.Stop()
		for {
			mu.Lock()
			remaining := time.Until(deadline)
			mu.Unlock()
			if remaining <= 0 {
				cancel(ErrCompactionTimeout)
				return
			}
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(remaining)
			select {
			case <-ctx.Done():
				return
			case <-wake:
				continue
			case <-timer.C:
				mu.Lock()
				remaining = time.Until(deadline)
				mu.Unlock()
				if remaining <= 0 {
					cancel(ErrCompactionTimeout)
					return
				}
			}
		}
	})
	return ctx, func() { cancel(context.Canceled) }, reset
}

// inactivityContext preserves the original seconds-based helper for callers
// that do not need a separate first-token window.
func inactivityContext(seconds int) (context.Context, context.CancelFunc, func()) {
	if seconds <= 0 {
		return context.Background(), func() {}, func() {}
	}
	d := time.Duration(seconds) * time.Second
	return inactivityContextWithParent(context.Background(), d, d)
}

// compactRuntime is the resolved set of knobs the compaction pass needs at
// runtime, derived from CompactConfig + the active model's window size.
type compactRuntime struct {
	Enabled         bool
	TokenThreshold  float64
	KeepRecentTurns int
	// KeepRecentTokens bounds the retained "recent" suffix by token estimate
	// rather than by user-turn count. 0 means "unbounded by tokens" (turn-based
	// tail only). The tail is the later (smaller) of the turn-based boundary and
	// the token boundary, so the recent context is bounded by whichever is
	// stricter — this is what lets long single-user-turn agentic runs compact.
	KeepRecentTokens                int
	MinMessages                     int
	SummaryTimeoutSeconds           int
	SummaryFirstTokenTimeoutSeconds int
	SummaryMaxRetries               int
	MaxSummaryInputTokens           int
	MaxInputTokens                  int
	WindowTokens                    int
	// Provider/Model identify the active model so the token estimate can use a
	// family-appropriate chars-per-token ratio. Empty means "unknown" -> a
	// conservative default ratio (see charsPerTokenFor).
	Provider string
	Model    string
}

// summaryTimeouts resolves the idle and first-token windows of one summary
// request.
func summaryTimeouts(rt compactRuntime) (idle, firstToken time.Duration) {
	idle = time.Duration(rt.SummaryTimeoutSeconds) * time.Second
	firstToken = time.Duration(rt.SummaryFirstTokenTimeoutSeconds) * time.Second
	if firstToken <= 0 {
		firstToken = idle
	}
	return idle, firstToken
}

// summaryWindowContext derives the per-request context of one summary call: a
// fresh first-token/idle inactivity window under the operation context, reset
// by stream deltas when the client can deliver them per call.
func summaryWindowContext(parent context.Context, rt compactRuntime, perCallDeltas bool) (context.Context, context.CancelFunc) {
	if rt.SummaryTimeoutSeconds <= 0 {
		return context.WithCancel(parent)
	}
	idle, firstToken := summaryTimeouts(rt)
	ctx, cancel, reset := inactivityContextWithParent(parent, idle, firstToken)
	if perCallDeltas {
		ctx = withDeltaCallback(ctx, func(string, string) { reset() })
	}
	return ctx, cancel
}

// inlineSummaryReserveTokens is the window headroom the inline summary needs
// on top of the conversation and the main model's thinking budget. The summary
// itself targets ~1500 tokens; the rest absorbs the instruction, a retry's
// drift and the gap between the last provider reading and the current
// transcript.
const inlineSummaryReserveTokens = 16384

// inlineSummaryInstruction is the user-role turn appended to the live
// conversation. It follows compactionSystemPrompt and summaryTemplate.
const inlineSummaryInstruction = "Stop working on the task and do not call any tools. " +
	"The conversation segment is the ENTIRE conversation above this message. " +
	"If it contains an earlier compaction summary, treat that as the <previous-summary> and update it. " +
	"Respond now with ONLY the summary, starting with the \"## Original Request\" header and containing every template section in order."

// runInlineSummary asks the main model for the compaction summary as the next
// message of the conversation it is already holding: the request is the same
// system prompt, tools and transcript a normal turn sends, plus one user-role
// instruction, so the provider serves the whole prefix from its prompt cache
// and the summary costs one call instead of one per batch.
//
// It always runs on the session's own model (a clone of the main client with
// the same thinking budget, never compact.summary_model or the small model): a
// different model or thinking setting cannot reuse the cached prefix, and a
// summary model may not have the window for the whole conversation.
//
// ran is false, with a nil error, when the inline request is not possible:
// the main client is not a *GenericClient, the registry does not know the
// model's window or output cap, or the conversation leaves too little headroom.
func (a *Agent) runInlineSummary(ctx context.Context, messages []Message, rt compactRuntime, focus string) (summary string, ran bool, err error) {
	main, ok := a.client.(*GenericClient)
	if !ok {
		return "", false, nil
	}
	modelID := main.Provider + "/" + main.Model
	maxOutput := int(ModelMaxOutputTokens(modelID))
	if rt.WindowTokens <= 0 || maxOutput <= 0 {
		a.emitDebug("COMPACT", fmt.Sprintf("inline summary skipped: %s window=%d max_output=%d unknown to the registry", modelID, rt.WindowTokens, maxOutput))
		return "", false, nil
	}
	// PrepareMessages leaves the one-shot [ocode:velo] notice pending; only Step's
	// real request consumes it (injectVeloNotice), so this summary never does.
	request := a.PrepareMessages(messages, "")
	used := int(a.LastInputTokens())
	if used <= 0 {
		used = messagesTokens(request, charsPerTokenFor(rt.Provider, rt.Model))
	}
	headroom := rt.WindowTokens - used
	if headroom < inlineSummaryReserveTokens+main.ThinkingBudget {
		a.emitDebug("COMPACT", fmt.Sprintf("inline summary skipped: ~%d tokens used of window=%d leaves %d headroom", used, rt.WindowTokens, headroom))
		return "", false, nil
	}
	if maxOutput > headroom {
		maxOutput = headroom
	}

	var instruction strings.Builder
	if text, ok := config.ResolvePrompt("compaction", compactionSystemPrompt); ok {
		instruction.WriteString(text)
		instruction.WriteString("\n\n")
	}
	instruction.WriteString(summaryTemplate)
	instruction.WriteString("\n\n")
	if f := strings.TrimSpace(focus); f != "" {
		fmt.Fprintf(&instruction, "The user asked this compaction to pay particular attention to: %s\n\n", f)
	}
	instruction.WriteString(inlineSummaryInstruction)
	request = append(request[:len(request):len(request)], Message{Role: "user", Content: instruction.String()})
	toolDefs := a.GetToolDefinitions()

	client, ok := a.mainClientClone(main.ThinkingBudget).(*GenericClient)
	if !ok {
		return "", false, errors.New("compact: main client clone is not a GenericClient")
	}
	callCtx, cancel := summaryWindowContext(ctx, rt, true)
	defer cancel()
	callCtx = context.WithValue(callCtx, ctxKeyMaxTokens, maxOutput)
	a.emitDebug("COMPACT", fmt.Sprintf("inline summary on %s: %d msgs, ~%d tokens used of window=%d, max_tokens=%d", modelID, len(request), used, rt.WindowTokens, maxOutput))
	started := time.Now()
	usage := "usage not reported"
	summary, err = runSummaryCall(callCtx, rt.SummaryMaxRetries, func(resp *Message) {
		a.RecordSideUsageFromMessage(resp)
		if u := resp.Usage; u != nil && u.PromptTokens != nil && u.CompletionTokens != nil {
			cached := int64(0)
			if u.CacheReadTokens != nil {
				cached = *u.CacheReadTokens
			}
			usage = fmt.Sprintf("prompt=%d cached=%d completion=%d", *u.PromptTokens, cached, *u.CompletionTokens)
		}
	}, func() (*Message, error) {
		return client.ChatWithContext(callCtx, request, toolDefs)
	})
	if err != nil {
		return "", true, err
	}
	// runSummaryCall hands back a template-violating response once its retries
	// are spent, which suits the batched loop (it has nothing better). Here the
	// main model was interrupted mid-task with its tools attached, so such a
	// response is usually it carrying on with the task, not a thin summary:
	// report it as a failure so the caller runs the batched loop instead of
	// replacing the history with it.
	if verr := validateSummary(summary); verr != nil {
		return "", true, fmt.Errorf("compact: inline summary rejected: %w", verr)
	}
	a.emitDebug("COMPACT", fmt.Sprintf("inline summary done in %s: %d chars, %s", time.Since(started).Round(time.Millisecond), len(summary), usage))
	return summary, true, nil
}
