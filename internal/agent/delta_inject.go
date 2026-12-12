package agent

import (
	"fmt"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/notebus"
)

// ocLogMarker is the prefix we use on the injected block.
// The block is user-role: every system-role message is
// hoisted into the cached system block by the provider
// builders (collectAndRemoveSystemMessages in client.go),
// so a system-role delta that changes per loop would bust
// the cached system prompt. The marker tells the LLM this
// is a system-side signal, and lets callers grep for it.
const ocLogMarker = "[ocode:notes]"

// veloNoticeMarker prefixes the one-shot user-role velo toggle notice. Like
// every [ocode:...] marker it is synthetic, so it never triggers the
// UserPromptSubmit plugin hooks.
const veloNoticeMarker = "[ocode:velo]"

// injectVeloNotice is called only by Step, once per model request. Compaction
// and PrepareMessages must never call it: a consume there drops the notice
// before any real request sees it. It appends one user-role [ocode:velo]
// message when a toggle
// notice is pending, then clears it. The message exists only in the prepared
// list: it is never persisted to the transcript and never dispatches a turn.
// base is not mutated; the returned slice is a new one.
func injectVeloNotice(base []Message, a *Agent) []Message {
	if a == nil {
		return base
	}
	a.projectCtxMu.Lock()
	text := strings.TrimSpace(a.veloNotice)
	a.veloNotice = ""
	a.projectCtxMu.Unlock()
	if text == "" {
		return base
	}
	out := make([]Message, 0, len(base)+1)
	out = append(out, base...)
	out = append(out, Message{Role: "user", Content: veloNoticeMarker + "\n" + text})
	return out
}

// injectNotesTail returns base + (optionally) one user-role
// message at the very tail that contains a single
// <oc-log since="N">…</oc-log> block with the agent's
// per-loop delta. The block is appended ONLY when the delta
// is non-empty — the empty-delta case is the cache-stability
// invariant, and the function never alters base.
//
// The block is at the tail so:
//   - All stable content (system prompt, transcript, prior
//     <oc-log> blocks) precedes it.
//   - Cached prefix is byte-identical across loops with no
//     new entries.
//   - The LLM sees the latest deltas as "the most recent
//     thing the system said", which is the natural reading
//     order.
//
// The agent's own notes never appear in its own delta. The
// bus handles this at Delta() time (it skips entries where
// By == agent); this helper just renders the result.
//
// base is not mutated. The returned slice is a new slice
// (the agent loop's caller pattern).
func injectNotesTail(base []Message, a *Agent) []Message {
	if a == nil || a.noteBus == nil || a.noteAgentID == "" {
		return base
	}
	delta := a.noteBus.Delta(a.noteAgentID)
	if len(delta) == 0 {
		return base
	}
	// Render the block. We always render in seq order, which
	// is the order the bus handed the slice in. A separate
	// sort is defensive but should be a no-op.
	sort.SliceStable(delta, func(i, j int) bool { return delta[i].Seq < delta[j].Seq })
	// Compute the head seq to put in the "since" attribute.
	// This is informational; the bus's Delta() function uses
	// its own internal state to decide what to return.
	head := a.noteBus.HeadSeq()
	rendered := renderOcLog(delta, head)
	out := make([]Message, 0, len(base)+1)
	out = append(out, base...)
	out = append(out, Message{Role: "user", Content: ocLogMarker + "\n" + rendered})
	return out
}

// renderOcLog builds the wire-form <oc-log> block. The block
// is one line of attributes followed by one entry per line.
// The format matches the design spec's example:
//
//	<oc-log since="42">
//	<oc-note  seq="43" by="a2" at="auth/token.go:tokenFromHeader">token empty -> panic, no nil check</oc-note>
//	<oc-touch seq="44" by="a3" file="internal/tool/patch.go" act="edit"/>
//	<oc-resolve seq="45" by="a3" ref="43"/>
//	</oc-log>
//
// The body of each note is the entity-encoded form (the bus
// stored it that way on parse). Touches and resolves carry
// only their structural fields — no bodies, no anchors
// beyond the file/act or ref.
func renderOcLog(delta []notebus.Entry, head int64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<oc-log since=%q>\n", fmt.Sprintf("%d", head))
	for _, e := range delta {
		switch e.Kind {
		case notebus.KindNote:
			fmt.Fprintf(&b, `<oc-note  seq=%q by=%q at=%q>%s</oc-note>`+"\n",
				fmt.Sprintf("%d", e.Seq), e.By, e.At, e.Body)
		case notebus.KindTouch:
			fmt.Fprintf(&b, `<oc-touch seq=%q by=%q file=%q act=%q/>`+"\n",
				fmt.Sprintf("%d", e.Seq), e.By, e.File, e.Act)
		case notebus.KindResolve:
			fmt.Fprintf(&b, `<oc-resolve seq=%q by=%q ref=%q/>`+"\n",
				fmt.Sprintf("%d", e.Seq), e.By, fmt.Sprintf("%d", e.Ref))
		}
	}
	b.WriteString("</oc-log>")
	return b.String()
}
