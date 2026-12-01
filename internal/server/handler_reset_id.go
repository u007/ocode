package server

import (
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// HandleResetSessionID handles POST /api/sessions/{id}/reset-id: it re-keys a
// session to a brand-new `ses_…` id, preserving the transcript, title,
// metadata and undo journal, then deletes the old id. This exists because the
// `X-Opencode-Session` (opencode / opencode-go) and `x-session-id`
// (OpenRouter) provider headers are derived from the session id itself
// (Agent.OpenCodeSessionID). Provider-side prompt caching, rate-limit buckets
// and sticky routing group by that value, so a chat whose provider grouping
// has gone stale (bad cache affinity, exhausted rate bucket, wedged sticky
// route) can get a fresh identity without losing the conversation.
//
// Lifecycle mirrors HandleTruncateSession/HandleCloseSession:
//
//  1. Resolve the session and refuse while a turn is in flight (a mid-turn
//     transcript copy would race the running step, and a queued live write
//     could resurrect the deleted old id).
//  2. Drain queued live writes for the old id, then release the resident
//     agent so no straggler write can recreate it.
//  3. Re-key on disk (session.RekeyForDir) and move the registry entry to the
//     new id. The agent itself is released (rebuilt from the rekeyed
//     transcript on the next turn) because releasing is what guarantees no
//     writer still targets the deleted id.
//  4. Publish `session_rekeyed` so every open web/desktop tab (and other
//     windows) rebinds the session id it is tracking.
func (h *Handler) HandleResetSessionID(w http.ResponseWriter, r *http.Request, id string) {
	if id == "" {
		writeError(w, http.StatusBadRequest, "missing session id")
		return
	}
	entry, err := h.sessions.Resolve(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if h.sessions.IsTurnActive(id) {
		writeError(w, http.StatusConflict, "cannot reset session id while a turn is active")
		return
	}
	if rc := h.RCBridge(); rc != nil && rc.SessionID == id {
		// The bridged TUI owns its session id; mutating it from the server
		// side would desync the bridge (SessionID is read unlocked in ~20
		// places). Run /reset-id in the terminal instead.
		writeError(w, http.StatusConflict, "cannot reset the session id of the remote-controlled TUI session; run /reset-id in the terminal")
		return
	}

	// Stop any in-flight /btw side query and drop its registry entry: the
	// registry is session-id-keyed, so leaving it behind would strand state
	// under the deleted id.
	h.cancelBtwRun(id, true)

	projectRoot := entry.ProjectRoot

	// Quiesce: drain queued live snapshots, then release the resident agent so
	// no queued live write can land on the old id after the delete. A failed
	// drain is not fatal (we still hold the transcript), but log-and-continue
	// would risk the resurrection race, so refuse instead.
	if err := session.FlushForDir(projectRoot, id, 10*time.Second); err != nil {
		writeError(w, http.StatusInternalServerError, "could not drain pending writes: "+err.Error())
		return
	}
	as := h.lookupAgentSession(id)
	if as != nil && !h.sessions.ReleaseAgent(id) {
		// A resolve (permission/question) can pin the agent; refuse rather
		// than copy a transcript with an unresolved ask round.
		writeError(w, http.StatusConflict, "cannot reset session id while an ask is pending")
		return
	}
	// ReleaseAgent's onEvict hook already dropped h.agents[id], deleted
	// h.turnLocks[id], and shut the agent down, so only the registry entry
	// still needs moving.

	// Capture the released agent's token registry AFTER ReleaseAgent returns: a
	// turn still in flight can keep registering values until it quiesces.
	// The carry lets the rebuilt agent resolve [[OCSEC:…]] tokens already in
	// the rekeyed transcript under the same nonce. It lives on the session
	// entry, never a Handler map, and is consumed only when redaction is
	// enabled.
	var carriedReg *redact.Registry
	if as != nil && as.agent != nil {
		carriedReg = as.agent.RedactionRegistry()
	}
	if carriedReg != nil {
		h.sessions.SetCarriedRedactionRegistry(id, carriedReg)
	}

	newID, err := session.RekeyForDir(projectRoot, id)
	if err != nil {
		h.sessions.ClearCarriedRedactionRegistry(id)
		if errors.Is(err, session.ErrNoStoredSession) {
			writeError(w, http.StatusNotFound, "session has no stored transcript to re-key")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to reset session id: "+err.Error())
		return
	}

	// Move the registry entry to the new id so every session-scoped lookup
	// (status, transcript, next turn) resolves under it.
	if h.sessions.Rekey(id, newID, projectRoot) == nil {
		h.sessions.ClearCarriedRedactionRegistry(id)
		writeError(w, http.StatusInternalServerError, "failed to rekey session registry entry")
		return
	}

	// Move the persistent `!` shell too, so a `!cd`/`!export` made under the
	// old id survives the rekey instead of paying a fresh rc load. Best-effort:
	// a missing shell is normal (the tab may never have run a `!` command).
	if h.shellSessions != nil {
		h.shellSessions.rekey(id, newID)
	}

	// Move the preview snapshot too: the rebuilt agent's viewer_state tool reads
	// it by the new id, and the SPA pushes only on change, so a record left under
	// the old id would read "no preview open" until the user next scrolls.
	h.rekeyViewerState(id, newID)
	h.rekeyPeerPause(id, newID)

	// Move the session's Upstash box. The box manager is keyed by session id, so a
	// box left under the old id could not be reached and would idle-reap. Best
	// effort, like the moves above: a failure is logged and the reset still succeeds.
	h.rekeyBoxSession(id, newID)

	// Move the session's redaction vault so OCSEC tokens already in the rekeyed
	// transcript keep resolving under the new id. Best-effort, like the moves
	// above: most sessions never wrote a vault, so a missing file is normal.
	if vaultBase, verr := redact.DefaultVaultBase(); verr != nil {
		log.Printf("server: reset session id %s: redaction vault base: %v", id, verr)
	} else if verr := redact.RekeyVault(vaultBase, session.ProjectSlugForPath(projectRoot), id, newID); verr != nil {
		log.Printf("server: reset session id %s: move its redaction vault: %v", id, verr)
	}

	// Move the session's todo plan (<root>/.ocode/todo/<id>.md): the todo tools
	// address it by session id, so a plan left under the deleted id would read
	// as "No todo list found" on the next turn. No-op when none exists.
	tool.RekeyTodoSession(tool.TodoProjectRootFor(projectRoot), id, newID)

	h.publishBusEvent("session_rekeyed", newID, map[string]string{
		"session_id": newID,
		"old_id":     id,
	})

	writeJSON(w, http.StatusOK, map[string]string{
		"old_id": id,
		"new_id": newID,
	})
}
