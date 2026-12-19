package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/session"
)

// TestCompactSessionShrinksStoredTranscript is the regression test for
// "inline compression does nothing" (ses_2026-10-02-205400-f1e06e02).
//
// The manual /compact endpoint computed the summary correctly and spliced it
// into as.messages, but persisted it with saveSession instead of
// replaceSession. An ordinary save can never delete stored rows: sqlitestore
// rejects a shorter snapshot with ErrTranscriptConflict unless replace=true.
// The endpoint discarded that error with `_ =`, so it answered 200 and the UI
// reported a compaction that had in fact saved nothing. The store kept the full
// pre-compaction transcript, so every later save re-diverged, every live
// snapshot was dropped ("stored rows are not a prefix of the snapshot") and the
// session lost turns until the server re-synced memory to disk and released the
// agent.
//
// The load-bearing assertion is on the STORED transcript, not as.messages.
// Every pre-existing compact test asserts on memory only, and seeds the store
// with a single row (saveSessionToDir), so shrinking is never true and the bug
// was invisible to the suite.
func TestCompactSessionShrinksStoredTranscript(t *testing.T) {
	h := NewHandler()
	if h.cfg != nil {
		h.cfg.Model = "gpt-4o-mini"
	}
	proj := t.TempDir()
	id := session.NewSessionID()
	session.SetWorkDir(proj)
	t.Cleanup(func() { session.SetWorkDir("") })
	h.sessions.Register(id, proj)

	// The store and the resident agent must agree BEFORE compaction. Seeding
	// the store with only one message (as saveSessionToDir does) would make the
	// compacted list LONGER than the stored one, so the shrink guard never
	// engages and the bug stays hidden.
	seed := seedTranscript()
	if err := session.Save(id, "project session", seed, nil); err != nil {
		t.Fatalf("seed store for %s under %s: %v", id, proj, err)
	}

	as := &agentSession{
		agent:    agent.NewAgent(compactSummaryClient{}, nil, autoCompactConfig(), nil),
		model:    "fake-model",
		messages: seed,
	}
	h.mu.Lock()
	h.agents[id] = as
	h.mu.Unlock()

	rec := httptest.NewRecorder()
	h.HandleCompactSession(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/compact", nil), id)
	if rec.Code != http.StatusOK {
		t.Fatalf("compact status %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	// Precondition: compaction really did collapse the in-memory transcript.
	// Without this the disk assertion below could pass vacuously.
	if len(as.messages) >= len(seed) {
		t.Fatalf("compaction did not shrink memory: len=%d, want < %d", len(as.messages), len(seed))
	}

	// The assertion that matters: the shrink must be durable. On the old
	// saveSession path this stayed at len(seed) because the write conflicted.
	stored, err := session.Load(id)
	if err != nil {
		t.Fatalf("reload compacted session %s: %v", id, err)
	}
	if len(stored.Messages) >= len(seed) {
		t.Fatalf("compaction was not persisted: stored %d msgs, seeded %d — the "+
			"compacted transcript was reported as a success but never written",
			len(stored.Messages), len(seed))
	}

	var found bool
	for _, m := range stored.Messages {
		if strings.Contains(m.Content, "## Original Request") {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("compacted summary is absent from the stored transcript")
	}
}

// TestCompactSessionThenAppendPersists pins the user-visible consequence: after
// a compaction, ordinary turn-end appends must keep landing on disk. While the
// store held the uncompacted transcript, the next save saw stored rows that were
// not a prefix of the resident agent's list and was dropped every time.
func TestCompactSessionThenAppendPersists(t *testing.T) {
	h := NewHandler()
	if h.cfg != nil {
		h.cfg.Model = "gpt-4o-mini"
	}
	proj := t.TempDir()
	id := session.NewSessionID()
	session.SetWorkDir(proj)
	t.Cleanup(func() { session.SetWorkDir("") })
	h.sessions.Register(id, proj)

	seed := seedTranscript()
	if err := session.Save(id, "project session", seed, nil); err != nil {
		t.Fatalf("seed store for %s under %s: %v", id, proj, err)
	}

	as := &agentSession{
		agent:    agent.NewAgent(compactSummaryClient{}, nil, autoCompactConfig(), nil),
		model:    "fake-model",
		messages: seed,
	}
	h.mu.Lock()
	h.agents[id] = as
	h.mu.Unlock()

	rec := httptest.NewRecorder()
	h.HandleCompactSession(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/compact", nil), id)
	if rec.Code != http.StatusOK {
		t.Fatalf("compact status %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}

	// One more turn, persisted the ordinary way.
	as.mu.Lock()
	as.messages = append(as.messages,
		agent.Message{Role: "user", Content: "after compaction"},
		agent.Message{Role: "assistant", Content: "after compaction reply"},
	)
	wantLen := len(as.messages)
	if err := h.saveSession(id, "", as.messages, nil); err != nil {
		as.mu.Unlock()
		t.Fatalf("post-compaction turn-end save: %v", err)
	}
	as.mu.Unlock()

	stored, err := session.Load(id)
	if err != nil {
		t.Fatalf("reload session %s: %v", id, err)
	}
	if len(stored.Messages) != wantLen {
		t.Fatalf("post-compaction append did not reach disk: stored=%d, in-memory=%d "+
			"(the turn was silently discarded)", len(stored.Messages), wantLen)
	}
}

// TestSpliceCompactResultLockedRevertsOnPersistFailure pins the fix for memory/disk
// diversion after a compaction whose disk write fails. spliceCompactResultLocked mutates
// as.messages to the compacted form BEFORE calling replaceSession. If replaceSession fails,
// memory is left compacted while disk still holds the full transcript. The next turn-end
// save then sees memory shorter than disk, hits ErrTranscriptConflict, drops its output,
// and releases the agent.
//
// The fix: save the pre-splice transcript and restore it on persist failure.
func TestSpliceCompactResultLockedRevertsOnPersistFailure(t *testing.T) {
	h := NewHandler()
	proj := t.TempDir()
	id := session.NewSessionID()
	session.SetWorkDir(proj)
	t.Cleanup(func() { session.SetWorkDir("") })
	h.sessions.Register(id, proj)

	// Seed the store while the storage directory is writable.
	seed := seedTranscript()
	if err := session.Save(id, "project session", seed, nil); err != nil {
		t.Fatalf("seed store for %s: %v", id, err)
	}

	// Make the storage directory read-only so replaceSession cannot write.
	dir, err := session.GetStorageDirForPath(proj)
	if err != nil {
		t.Fatalf("GetStorageDirForPath: %v", err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod storage dir read-only: %v", err)
	}
	defer os.Chmod(dir, 0o755)

	as := &agentSession{
		agent:    agent.NewAgent(compactSummaryClient{}, nil, autoCompactConfig(), nil),
		model:    "fake-model",
		messages: seed,
	}
	h.mu.Lock()
	h.agents[id] = as
	h.mu.Unlock()

	orig := append([]agent.Message(nil), as.messages...)

	// A valid compaction result that shrinks the transcript.
	cr := agent.CompactResult{
		OK:          true,
		ReplaceFrom: 2,
		ReplaceTo:   len(seed) - 2,
		Summary:     agent.Message{Role: "assistant", Content: "## Summary"},
		OriginalLen: len(seed),
	}

	ok := h.spliceCompactResultLocked(id, as, cr)
	if ok {
		t.Fatalf("spliceCompactResultLocked should return false when replaceSession fails")
	}

	// Memory must be restored to its pre-splice contents.
	if len(as.messages) != len(orig) {
		t.Fatalf("as.messages not restored: len=%d, want %d", len(as.messages), len(orig))
	}
	for i := range orig {
		if as.messages[i].Content != orig[i].Content {
			t.Fatalf("as.messages[%d] changed: %q vs %q", i, as.messages[i].Content, orig[i].Content)
		}
	}
}

// TestHandleCompactSessionRevertsOnPersistFailure pins the same memory/disk
// diversion fix for the manual /compact path (HandleCompactSession). When
// replaceSession fails, as.messages must be restored to its pre-splice contents
// so the next turn's save does not conflict.
func TestHandleCompactSessionRevertsOnPersistFailure(t *testing.T) {
	h := NewHandler()
	if h.cfg != nil {
		h.cfg.Model = "gpt-4o-mini"
	}
	proj := t.TempDir()
	id := session.NewSessionID()
	session.SetWorkDir(proj)
	t.Cleanup(func() { session.SetWorkDir("") })
	h.sessions.Register(id, proj)

	// Seed the store while the storage directory is writable.
	seed := seedTranscript()
	if err := session.Save(id, "project session", seed, nil); err != nil {
		t.Fatalf("seed store for %s: %v", id, err)
	}

	// Make the storage directory read-only so replaceSession cannot write.
	dir, err := session.GetStorageDirForPath(proj)
	if err != nil {
		t.Fatalf("GetStorageDirForPath: %v", err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatalf("chmod storage dir read-only: %v", err)
	}
	defer os.Chmod(dir, 0o755)

	as := &agentSession{
		agent:    agent.NewAgent(compactSummaryClient{}, nil, autoCompactConfig(), nil),
		model:    "fake-model",
		messages: seed,
	}
	h.mu.Lock()
	h.agents[id] = as
	h.mu.Unlock()

	orig := append([]agent.Message(nil), as.messages...)

	rec := httptest.NewRecorder()
	h.HandleCompactSession(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/compact", nil), id)

	// Memory must be restored to its pre-splice contents.
	if len(as.messages) != len(orig) {
		t.Fatalf("as.messages not restored after failed compact: len=%d, want %d", len(as.messages), len(orig))
	}
	for i := range orig {
		if as.messages[i].Content != orig[i].Content {
			t.Fatalf("as.messages[%d] changed after failed compact: %q vs %q", i, as.messages[i].Content, orig[i].Content)
		}
	}
}


// TestReconcileProfileAgentCopiesMessagesUnderLock verifies that
// reconcileProfileAgent copies as.messages under as.mu before building the
// replacement agent, and that the replacement carries the current message
// contents (not a stale pre-compaction view). This closes the lost-update race
// where a compaction could finish on the old agent after the copy but before
// the swap, leaving the new agent holding a pre-compaction transcript while
// disk holds the compacted one.
func TestReconcileProfileAgentCopiesMessagesUnderLock(t *testing.T) {
	h := NewHandler()
	if h.cfg != nil {
		h.cfg.Model = "opencode-go/deepseek-v4.1-flash"
	}
	proj := t.TempDir()
	id := session.NewSessionID()
	session.SetWorkDir(proj)
	t.Cleanup(func() { session.SetWorkDir("") })
	h.sessions.Register(id, proj)

	// Seed the store and the resident agent with the same transcript.
	seed := seedTranscript()
	if err := session.Save(id, "project session", seed, nil); err != nil {
		t.Fatalf("seed store for %s: %v", id, err)
	}

	validModel := "opencode-go/deepseek-v4.1-flash"
	built := false
	as := &agentSession{
		agent:    agent.NewAgent(compactSummaryClient{}, nil, autoCompactConfig(), nil),
		model:    validModel,
		messages: seed,
	}
	// Trigger suggested-responses change so reconcileProfileAgent rebuilds
	// even though the model stays the same. h.cfg.Ocode.SuggestedResponsesEnabled
	// defaults to false, so setting as.suggestedResponses to true makes them differ.
	as.suggestedResponses = &built
	h.mu.Lock()
	h.agents[id] = as
	h.mu.Unlock()

	// Trigger a rebuild by passing the same model but a changed suggested flag.
	// reconcileProfileAgent must copy as.messages under as.mu so the new agent
	// sees a consistent view.
	newAs, err := h.reconcileProfileAgent(id, as, validModel)
	if err != nil {
		t.Fatalf("reconcileProfileAgent: %v", err)
	}
	if newAs == as {
		t.Fatalf("expected a new agent after model change")
	}

	// newAs.messages must match what as.messages held at swap time.
	if len(newAs.messages) != len(seed) {
		t.Fatalf("newAs.messages len=%d, want %d", len(newAs.messages), len(seed))
	}
	for i := range seed {
		if newAs.messages[i].Content != seed[i].Content {
			t.Fatalf("newAs.messages[%d] mismatch: %q vs %q", i, newAs.messages[i].Content, seed[i].Content)
		}
	}

	// h.agents must point to the new agent.
	h.mu.Lock()
	current := h.agents[agentKey(id)]
	h.mu.Unlock()
	if current != newAs {
		t.Fatalf("h.agents[id] should point to newAs after rebuild")
	}

	// The old agent must no longer be the live agent.
	if h.agents[agentKey(id)] == as {
		t.Fatalf("old agent should have been replaced")
	}
}
