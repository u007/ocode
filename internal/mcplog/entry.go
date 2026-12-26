// Package mcplog is the persistent, searchable log of MCP traffic: requests
// from outside clients to ocode's MCP servers (inbound) and calls ocode makes
// to third-party MCP servers (outbound). Rows hold metadata only. Tool
// arguments, tool results and payloads are never stored; error text is stored
// after secrets redaction.
//
// The log is one SQLite file under paths.GlobalDataDir(), shared by every ocode
// process (mcp serve, the web server, the TUI). Keep this package a leaf: it
// must not import the packages that call Record.
package mcplog

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/u007/ocode/internal/redact"
)

// Directions.
const (
	DirectionInbound  = "inbound"
	DirectionOutbound = "outbound"
)

// Transports. inbound: stdio is `ocode mcp serve` on stdin/stdout, cloud is
// the hub relay (internal/mcpcloud). outbound: stdio is a local MCP child
// process, http is a remote (HTTP or streamable HTTP) server.
const (
	TransportStdio         = "stdio"
	TransportCloud         = "cloud"
	TransportOutboundStdio = "outbound-stdio"
	TransportOutboundHTTP  = "outbound-http"
)

// Statuses. refused is an access-off or missing-scope refusal; error is any
// other failure; ok is everything else.
const (
	StatusOK      = "ok"
	StatusError   = "error"
	StatusRefused = "refused"
)

// Field caps. Error text is the longest free text kept.
const (
	maxNameLen    = 200
	maxSessionLen = 100
	maxDetailLen  = 200
	maxErrorLen   = 500
)

// Entry is one logged event. JSON tags are the wire contract of GET
// /api/mcp-logs. TS is UTC with nanoseconds on read.
type Entry struct {
	ID         int64     `json:"id"`
	TS         time.Time `json:"ts"`
	Direction  string    `json:"direction"`
	Transport  string    `json:"transport"`
	Peer       string    `json:"peer"`
	Method     string    `json:"method"`
	Tool       string    `json:"tool"`
	SessionID  string    `json:"session_id"`
	Status     string    `json:"status"`
	DurationMS int64     `json:"duration_ms"`
	Scopes     string    `json:"scopes"`
	Detail     string    `json:"detail"`
	Error      string    `json:"error"`
}

// redactedMark replaces every detected secret span.
const redactedMark = "[REDACTED]"

// Redact masks secrets in text with the secrets-only detector. PII is never
// consulted: the log is a diagnostic record, not a PII store.
func Redact(text string) string {
	spans := redact.DetectSecrets(text, nil, redact.DetectOpts{})
	if len(spans) == 0 {
		return text
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].Start < spans[j].Start })
	var b strings.Builder
	pos := 0
	for _, sp := range spans {
		if sp.Start < 0 || sp.End > len(text) || sp.Start >= sp.End || sp.End <= pos {
			continue
		}
		if sp.Start < pos {
			// Overlaps the run already masked: extend it, write no second mark.
			pos = sp.End
			continue
		}
		b.WriteString(text[pos:sp.Start])
		b.WriteString(redactedMark)
		pos = sp.End
	}
	b.WriteString(text[pos:])
	return b.String()
}

// clean trims text, caps it at max bytes on a rune boundary, and marks the cut.
// Redaction is applied by the caller before this, so a secret cannot be split
// by the cut and escape the detector.
func clean(text string, max int) string {
	s := strings.TrimSpace(text)
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}

// sanitize prepares an entry for storage: free text is redacted, every field is
// capped, and an unset timestamp becomes now.
func sanitize(e Entry, now time.Time) Entry {
	if e.TS.IsZero() {
		e.TS = now
	}
	e.TS = e.TS.UTC()
	e.Direction = clean(e.Direction, maxNameLen)
	e.Transport = clean(e.Transport, maxNameLen)
	e.Peer = clean(e.Peer, maxNameLen)
	e.Method = clean(e.Method, maxNameLen)
	e.Tool = clean(e.Tool, maxNameLen)
	e.SessionID = clean(e.SessionID, maxSessionLen)
	e.Status = clean(e.Status, maxNameLen)
	e.Scopes = clean(e.Scopes, maxNameLen)
	e.Detail = clean(Redact(e.Detail), maxDetailLen)
	e.Error = clean(Redact(e.Error), maxErrorLen)
	if e.DurationMS < 0 {
		e.DurationMS = 0
	}
	return e
}
