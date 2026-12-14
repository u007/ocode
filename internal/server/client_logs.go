package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// The web SPA reports its console output here (web/src/lib/clientLogCapture.ts)
// so the read_logs peer tool can show what a browser window logged. The ring is
// process-wide and bounded on every axis: entries, per-entry length, entries per
// POST, body bytes and the window id. Nothing here touches Handler.mu.
const (
	clientLogRingCap      = 1000
	clientLogBatchMax     = 100
	clientLogBodyMaxBytes = 1 << 20
	clientLogMessageMax   = 2000 // runes kept per entry
	clientLogWindowMax    = 64   // bytes kept of the window id
)

// clientLogLevels is the allowlist of console levels the SPA sends. Anything
// else is stored as "log".
var clientLogLevels = map[string]bool{"debug": true, "info": true, "log": true, "warn": true, "error": true}

// clientLogEntry is one captured console line. Time is the server's receive
// time, not the client's clock.
type clientLogEntry struct {
	Time    string `json:"time"`
	Window  string `json:"window"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

// clientLogRingStore holds the newest clientLogRingCap entries, oldest first.
type clientLogRingStore struct {
	mu      sync.Mutex
	entries []clientLogEntry
}

// clientLogs is the process-wide capture ring read by the read_logs tool.
var clientLogs = &clientLogRingStore{}

// add appends e and drops the oldest entry once the ring is full.
func (r *clientLogRingStore) add(e clientLogEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.entries) >= clientLogRingCap {
		copy(r.entries, r.entries[1:])
		r.entries = r.entries[:clientLogRingCap-1]
	}
	r.entries = append(r.entries, e)
}

// newestFirst returns a copy of the ring, newest entry first.
func (r *clientLogRingStore) newestFirst() []clientLogEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]clientLogEntry, len(r.entries))
	for i, e := range r.entries {
		out[len(r.entries)-1-i] = e
	}
	return out
}

// clipLogRunes keeps at most max runes of s, never splitting a rune.
func clipLogRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}

// clientLogBatch is one POST from a window: a batch of console entries.
type clientLogBatch struct {
	Window  string `json:"window"`
	Entries []struct {
		Level   string `json:"level"`
		Message string `json:"message"`
	} `json:"entries"`
}

// handleClientLogs serves POST /api/client-logs. It is behind authMiddleware
// like every other route. A malformed or oversized body is refused whole; an
// entry is stored with a clipped window id, an allowlisted level and a clipped
// message. An empty message is skipped.
func handleClientLogs(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, clientLogBodyMaxBytes)
	var batch clientLogBatch
	if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid or oversized client log batch")
		return
	}
	if len(batch.Entries) > clientLogBatchMax {
		writeError(w, http.StatusRequestEntityTooLarge, "too many entries in one client log batch")
		return
	}
	window := strings.TrimSpace(batch.Window)
	if len(window) > clientLogWindowMax {
		window = window[:clientLogWindowMax]
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, e := range batch.Entries {
		// Redact before clipping, so a cut never leaves part of a secret, and
		// before storing, so the ring never holds a raw secret. An entry that
		// fails redaction is dropped.
		redacted, err := redactLogText(e.Message)
		if err != nil {
			continue
		}
		msg := clipLogRunes(redacted, clientLogMessageMax)
		if strings.TrimSpace(msg) == "" {
			continue
		}
		level := strings.ToLower(strings.TrimSpace(e.Level))
		if !clientLogLevels[level] {
			level = "log"
		}
		clientLogs.add(clientLogEntry{Time: now, Window: window, Level: level, Message: msg})
	}
	w.WriteHeader(http.StatusNoContent)
}
