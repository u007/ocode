package snapshot

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Sentinel errors returned (wrapped via %w) by UndoByToolCallID so callers
// can distinguish "nothing to undo" from "there is something to undo, but
// a conflicting change blocks it right now" — the two categories need
// different handling upstream (e.g. HTTP status code, UI copy).
var (
	// ErrNotFound means no snapshot exists for the given tool_call_id.
	ErrNotFound = errors.New("snapshot: no snapshot for tool_call_id")
	// ErrExpired means the snapshot exists but is outside maxAgeDelta.
	ErrExpired = errors.New("snapshot: undo window expired")
	// ErrConflict means a newer write (same-agent or cross-agent) to the
	// same file must be undone first.
	ErrConflict = errors.New("snapshot: a newer change blocks this undo")
)

// Snapshot records one file's state before a write-tool modified it.
type Snapshot struct {
	OriginalPath string
	BackupPath   string // empty = file was new; undo = delete
	Timestamp    time.Time
	ToolCallID   string // LLM tool call that triggered this backup; "" for non-agent callers
	AgentStep    int    // agent loop iteration at backup time
	WriteSeq     uint64 // monotonic sequence number assigned by RegisterWrite after the write
	BaseDir      string // snapshot store base dir at backup time (provenance for undo/redo)
	// PostWriteHash is a sha256 hex digest of the content produced by the write
	// (fingerprintAbsent when the write removed the file). UndoByToolCallID
	// refuses to restore when the current on-disk content no longer matches it,
	// which catches edits made outside ocode's tracked write tools. Empty means
	// no fingerprint was recorded (legacy or journal-rehydrated snapshot); such
	// snapshots skip the integrity check for backward compatibility.
	PostWriteHash string
}

// Store is a per-agent snapshot store. Each agent creates one via NewStore.
// It is safe for concurrent use.
type Store struct {
	mu             sync.Mutex
	snapshots      []Snapshot
	redoStack      []Snapshot
	externalWrites []externalWrite
	step           int
	agentID        string
	baseDir        string // where backup files are written; empty => legacy ".opencode/snapshots"
	sessionID      string // "" => backups are not journaled (e.g. global store)
	// version is a monotonic mutation counter bumped on every change that
	// affects the snapshot membership (Backup append, Undo/UndoByToolCallID
	// removal, DiscardRecent, Reset, Rehydrate load). The changes registry
	// uses it (instead of Len) to detect staleness: a Len-based sum can
	// collide when one store gains a snapshot while another loses one
	// between two List() calls, permanently hiding the new file.
	version uint64
	// retired marks the store as permanently discarded by Store.Retire.
	// Once set, RegisterWrite is a no-op so a straggler write from a
	// retiring agent (an orphan-recovery goroutine that outlived
	// Shutdown's bounded wait) cannot re-seed the process-global
	// fileWrites registry under a dead agent id — which would permanently
	// block other agents' undos on those paths. Distinct from Reset,
	// which is also called on live, reused stores (SwitchSession
	// rebinding, the process-global store).
	retired bool
}

// NewStore creates a Store for one agent. agentID must be unique across all
// concurrent agents in the process (use NewAgentID).
func NewStore(agentID, baseDir string) *Store {
	return &Store{agentID: agentID, baseDir: baseDir}
}

// SetBaseDir points the store at the directory where backup files are written.
// An empty dir falls back to the legacy relative ".opencode/snapshots" path.
func (s *Store) SetBaseDir(dir string) {
	s.mu.Lock()
	s.baseDir = dir
	s.mu.Unlock()
}

// SetSessionID tags the store with the owning session so every Backup is
// journaled to <baseDir>/snapshots.sqlite under that session, and
// Rehydrate can replay them after an agent rebuild. An empty id disables
// journaling (the global store and tests stay unjournaled).
func (s *Store) SetSessionID(sessionID string) {
	s.mu.Lock()
	s.sessionID = sessionID
	s.mu.Unlock()
}

// SessionID returns the session the store is currently bound to ("" when
// unjournaled).
func (s *Store) SessionID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionID
}

// SwitchSession binds the store to sessionID and makes its in-memory
// history reflect that session: a store already bound to a DIFFERENT
// session drops its live snapshots first (they stay journaled under their
// own session and come back when that session is loaded again), then
// Rehydrate replays sessionID's journaled rows. Re-binding the current
// session leaves live history untouched. This is the one entry point
// agent rebuilds and session loads should use; SetSessionID+Rehydrate on
// a non-empty store silently kept the previous session's files.
func (s *Store) SwitchSession(sessionID string) {
	s.mu.Lock()
	prev := s.sessionID
	s.sessionID = sessionID
	s.mu.Unlock()
	if prev != "" && prev != sessionID {
		s.Reset()
	}
	s.Rehydrate()
}

// RekeySession rebinds this store from oldID to newID for a session rekey
// (/reset-id): it migrates this session's journaled rows to newID and updates
// the bound session id. Unlike SwitchSession it does NOT Reset the live
// snapshot history — the conversation (and therefore its in-flight undo
// history) is the same session under a new id, so the Changes tab must keep
// working. A no-op when the store is unbound or already bound to newID.
func (s *Store) RekeySession(oldID, newID string) {
	if s == nil || newID == "" {
		return
	}
	s.mu.Lock()
	cur := s.sessionID
	baseDir := s.baseDir
	if cur == newID {
		s.mu.Unlock()
		return
	}
	s.sessionID = newID
	s.version++
	s.mu.Unlock()
	if baseDir != "" && oldID != "" && oldID != newID {
		if j := journalFor(baseDir); j != nil {
			if err := j.rekeySession(oldID, newID); err != nil {
				log.Printf("snapshot: rekey journal %s -> %s: %v", oldID, newID, err)
			}
		}
	}
}

// Rehydrate loads this store's session's journaled snapshots from the
// journal in baseDir. It only fills an EMPTY store (a rebuilt agent);
// a store that already holds in-process snapshots is left untouched so
// live history is never reordered. Rehydrated snapshots have WriteSeq 0 —
// the cross-agent write registry is process-local and gone with the old
// process, so cross-agent conflict checks don't apply to them.
func (s *Store) Rehydrate() {
	s.mu.Lock()
	sessionID, baseDir, empty := s.sessionID, s.baseDir, len(s.snapshots) == 0
	s.mu.Unlock()
	if sessionID == "" || baseDir == "" || !empty {
		return
	}
	j := journalFor(baseDir)
	if j == nil {
		return
	}
	snaps, err := j.loadSession(sessionID)
	if err != nil {
		log.Printf("snapshot: rehydrate session %s: %v", sessionID, err)
		return
	}
	// Drop rows whose backup file has since been GC'd or hand-deleted —
	// an undo through them could not restore anything.
	kept := snaps[:0]
	for _, snap := range snaps {
		if snap.BackupPath != "" {
			if _, err := os.Stat(snap.BackupPath); err != nil {
				continue // intentionally not logged: expected after GC
			}
		}
		kept = append(kept, snap)
	}
	s.mu.Lock()
	if len(s.snapshots) == 0 { // re-check under lock
		s.snapshots = append(s.snapshots, kept...)
		s.version++
	}
	s.mu.Unlock()
}

// NewAgentID returns a random hex string suitable as a unique Store identifier.
func NewAgentID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// AdvanceStep increments the per-agent loop counter. Call at the top of each
// LLM iteration inside the agent Step loop so expiry uses agent steps, not time.
func (s *Store) AdvanceStep() {
	s.mu.Lock()
	s.step++
	s.mu.Unlock()
}

// -------- context keys --------

type storeKey struct{}
type toolCallIDKey struct{}

// WithStore returns a context carrying s.
func WithStore(ctx context.Context, s *Store) context.Context {
	return context.WithValue(ctx, storeKey{}, s)
}

// WithToolCallID returns a context carrying id.
func WithToolCallID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, toolCallIDKey{}, id)
}

// FromContext returns the Store in ctx, falling back to the global store for
// non-agent callers (e.g. ocodeconfig.go). Never returns nil.
func FromContext(ctx context.Context) *Store {
	if s, ok := ctx.Value(storeKey{}).(*Store); ok && s != nil {
		return s
	}
	return globalStore
}

// ToolCallIDFromContext returns the tool call ID stored in ctx, or "".
func ToolCallIDFromContext(ctx context.Context) string {
	id, _ := ctx.Value(toolCallIDKey{}).(string)
	return id
}

// -------- global cross-agent write registry --------

var (
	globalWriteSeq atomic.Uint64
	fileWriteMu    sync.RWMutex
	fileWrites     = make(map[string][]fileWrite) // path → ordered writes across all agents
)

type fileWrite struct {
	AgentID    string
	Seq        uint64
	ToolCallID string
}

// externalWrite records a write made outside ocode's file tools (e.g. by the
// Claude Code CLI). It advances the advisor write watermark and blocks
// cross-agent undo, but it creates no snapshot: there is no pre-image, so the
// Changes tab must not offer undo for it.
type externalWrite struct {
	Path string
	Seq  uint64
}

// UnregisterAgent removes all registry entries owned by agentID. Call when an
// agent's session ends so stale entries do not permanently block other agents.
func UnregisterAgent(agentID string) {
	fileWriteMu.Lock()
	defer fileWriteMu.Unlock()
	for path, writes := range fileWrites {
		kept := writes[:0]
		for _, w := range writes {
			if w.AgentID != agentID {
				kept = append(kept, w)
			}
		}
		if len(kept) == 0 {
			delete(fileWrites, path)
		} else {
			fileWrites[path] = kept
		}
	}
}

// unregisterWrite removes one active write record for the given path.
// It is called after a successful undo so reverted writes stop blocking
// older undos in other agents.
func unregisterWrite(path, agentID, toolCallID string) {
	fileWriteMu.Lock()
	defer fileWriteMu.Unlock()
	writes := fileWrites[path]
	if len(writes) == 0 {
		return
	}
	kept := writes[:0]
	for _, w := range writes {
		if w.AgentID == agentID && w.ToolCallID == toolCallID {
			continue
		}
		kept = append(kept, w)
	}
	if len(kept) == 0 {
		delete(fileWrites, path)
		return
	}
	fileWrites[path] = kept
}

// crossAgentWriteAfterSeq returns the first write to path by any agent other
// than myAgentID whose Seq is strictly greater than afterSeq. Uses a monotonic
// sequence counter (not wall-clock time) so concurrent goroutine ordering is
// well-defined.
func crossAgentWriteAfterSeq(path, myAgentID string, afterSeq uint64) *fileWrite {
	fileWriteMu.RLock()
	defer fileWriteMu.RUnlock()
	for i := range fileWrites[path] {
		w := &fileWrites[path][i]
		if w.AgentID != myAgentID && w.Seq > afterSeq {
			return w
		}
	}
	return nil
}

// -------- global store (backward compat for TUI undo/redo and ocodeconfig) --------

var globalStore = NewStore("global", "")

// Package-level functions delegate to the global store so existing call sites
// (TUI undo/redo, config backup) continue to work unchanged.
// SetGlobalBaseDir points the package-level global store (used by Backup) at
// an explicit directory. Without this it falls back to a cwd-relative
// ".opencode/snapshots", which fails when cwd is read-only (e.g. desktop/web
// server processes launched from a read-only app bundle or project mount).
func SetGlobalBaseDir(dir string) { globalStore.SetBaseDir(dir) }

func Backup(path string) error      { return globalStore.Backup(path, "") }
func ChangedFiles() []string        { return globalStore.ChangedFiles() }
func Reset()                        { globalStore.Reset() }
func Undo() (string, error)         { return globalStore.Undo() }
func Redo() (string, error)         { return globalStore.Redo() }
func DiscardRecent(count int) error { return globalStore.DiscardRecent(count) }
func Restore(path string) error     { return globalStore.Restore(path) }

// -------- Store methods --------

// Backup saves a copy of path before a write. toolCallID may be "" for
// non-agent callers. The backup content is written to disk (.opencode/snapshots/)
// so large files are safe — only metadata lives in RAM.
func (s *Store) Backup(path, toolCallID string) error {
	s.mu.Lock()
	baseDir := s.baseDir
	s.mu.Unlock()
	return s.backupAtDir(path, toolCallID, baseDir)
}

// backupAtDir is the implementation behind Backup. Passing an explicit baseDir
// lets callers such as Redo keep the snapshot history pinned to the project
// that originally owned the file, even if the store's active base dir changes.
func (s *Store) backupAtDir(path, toolCallID, baseDir string) error {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return s.recordPreImage(path, toolCallID, baseDir, data, os.IsNotExist(err))
}

// BackupPreImage records a snapshot of path from a pre-image the caller already
// holds. It serves a write made outside ocode's tools, whose tool result carries
// the file's original content (a Claude Code Edit or Write). newFile marks a file
// the write created: its undo deletes the file and preImage is ignored.
//
// Call RegisterWrite after the write so the snapshot gets its sequence number and
// post-write fingerprint (RegisterVerifiedWrite when the caller holds the verified
// post-write bytes). A retired store is a no-op, so a straggler result
// cannot leave a backup file behind.
func (s *Store) BackupPreImage(path, toolCallID string, preImage []byte, newFile bool) error {
	s.mu.Lock()
	retired := s.retired
	baseDir := s.baseDir
	s.mu.Unlock()
	if retired {
		return nil
	}
	if newFile {
		preImage = nil
	}
	return s.recordPreImage(path, toolCallID, baseDir, preImage, newFile)
}

// recordPreImage writes the pre-image of path to the backup directory (unless the
// file is new), appends its snapshot and journals it. It is the write+journal half
// shared by Backup and BackupPreImage.
func (s *Store) recordPreImage(path, toolCallID, baseDir string, data []byte, newFile bool) error {
	var backupPath string
	dir := baseDir
	if dir == "" {
		dir = filepath.Join(".opencode", "snapshots") // legacy fallback
	}
	if !newFile {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		// Include agentID so concurrent agents editing same-basename files in
		// the same project at the same nanosecond cannot collide on disk.
		backupName := fmt.Sprintf("%d_%s_%s", time.Now().UnixNano(), s.agentID, filepath.Base(path))
		backupPath = filepath.Join(dir, backupName)
		if err := os.WriteFile(backupPath, data, 0644); err != nil {
			return err
		}
	}

	snap := Snapshot{
		OriginalPath: path,
		BackupPath:   backupPath,
		BaseDir:      dir,
		Timestamp:    time.Now(),
		ToolCallID:   toolCallID,
	}
	s.mu.Lock()
	snap.AgentStep = s.step
	s.snapshots = append(s.snapshots, snap)
	s.version++
	sessionID := s.sessionID
	s.mu.Unlock()

	// Journal the snapshot so a rebuilt agent (resume, idle eviction,
	// restart) can Rehydrate the changes tab. Best-effort: an index
	// failure must never fail the write that triggered the backup.
	if sessionID != "" {
		if j := journalFor(dir); j != nil {
			if err := j.append(sessionID, s.agentID, snap); err != nil {
				log.Printf("snapshot: journal append for %s: %v", path, err)
			}
		}
	}
	return nil
}

// RegisterWrite records a successful file write in the global cross-agent
// registry and back-fills the WriteSeq on the matching snapshot. Must be
// called after every successful write that was preceded by Backup.
//
// A retired store (see Retire) is a no-op: the owning agent has been shut
// down, and re-appending here would leave a phantom entry in the
// process-global registry that no later UnregisterAgent would ever clear,
// permanently blocking other agents' undos on that path.
//
// s.mu is held across the registry append so the retired check and the
// append are atomic against Retire (which unregisters under the same lock).
// Lock order is s.mu -> fileWriteMu, matching UndoByToolCallID's use of
// crossAgentWriteAfterSeq; no path nests the reverse.
func (s *Store) RegisterWrite(path, toolCallID string) {
	// Fingerprint the file as it exists now. RegisterWrite is defined as the
	// post-write hook, so this is the state an undo must find before restoring.
	// It is computed before taking s.mu because it is a filesystem read and the
	// store lock should not be held across it.
	var fingerprint string
	if toolCallID != "" {
		fingerprint = postWriteFingerprint(path)
	}
	s.registerWrite(path, toolCallID, fingerprint)
}

// RegisterVerifiedWrite is RegisterWrite for a write whose post-write content the
// caller has already read and checked against what the write should produce (a
// Claude Code edit, whose result reports that content). The fingerprint is taken
// from post, not from the disk at call time: the disk may have changed since the
// check, and the undo must verify against the bytes that were checked.
func (s *Store) RegisterVerifiedWrite(path, toolCallID string, post []byte) {
	var fingerprint string
	if toolCallID != "" {
		fingerprint = fingerprintBytes(post)
	}
	s.registerWrite(path, toolCallID, fingerprint)
}

// registerWrite is the body shared by RegisterWrite and RegisterVerifiedWrite.
// fingerprint is the post-write state to record; "" records none.
func (s *Store) registerWrite(path, toolCallID, fingerprint string) {
	seq := globalWriteSeq.Add(1)

	s.mu.Lock()
	if s.retired {
		s.mu.Unlock()
		return
	}
	fileWriteMu.Lock()
	fileWrites[path] = append(fileWrites[path], fileWrite{
		AgentID:    s.agentID,
		Seq:        seq,
		ToolCallID: toolCallID,
	})
	fileWriteMu.Unlock()

	// Back-fill the WriteSeq on the most recent snapshot for this path + toolCallID
	// so UndoByToolCallID can compare against other agents' write seqs.
	if toolCallID != "" {
		for i := len(s.snapshots) - 1; i >= 0; i-- {
			snap := &s.snapshots[i]
			if snap.OriginalPath == path && snap.ToolCallID == toolCallID && snap.WriteSeq == 0 {
				snap.WriteSeq = seq
				break
			}
		}
		// Record the post-write fingerprint on the most recent snapshot for this
		// path + toolCallID. A later formatter rewrite registers too, so this
		// overwrites the intermediate hash — intended: the last write in the
		// group is the state the undo must verify against.
		if fingerprint != "" {
			for i := len(s.snapshots) - 1; i >= 0; i-- {
				snap := &s.snapshots[i]
				if snap.OriginalPath == path && snap.ToolCallID == toolCallID {
					snap.PostWriteHash = fingerprint
					break
				}
			}
		}
	}
	s.mu.Unlock()
}

// RecordExternalWrite records a write made outside ocode's write tools. It
// advances LastWriteSeq/ChangedSince (the advisor watermark and the changes
// view) and adds a cross-agent conflict entry, but deliberately appends no
// Snapshot: without a pre-image the change is not undoable.
func (s *Store) RecordExternalWrite(path string) {
	if s == nil || path == "" {
		return
	}
	// The echo of a write this store already tracked is not a new change. A
	// stat recorder that runs after the tracked write sees it, and recording it
	// would block that write's own undo (UndoByToolCallID refuses any external
	// write newer than the snapshot).
	if s.TrackedWriteCurrent(path) {
		return
	}
	seq := globalWriteSeq.Add(1)
	s.mu.Lock()
	if s.retired {
		s.mu.Unlock()
		return
	}
	s.externalWrites = append(s.externalWrites, externalWrite{Path: path, Seq: seq})
	// Bounded like the other per-store histories. Older external entries only
	// matter to the advisor watermark, which is already far behind by then.
	const maxExternalWrites = 4096
	if len(s.externalWrites) > maxExternalWrites {
		s.externalWrites = s.externalWrites[len(s.externalWrites)-maxExternalWrites:]
	}
	fileWriteMu.Lock()
	fileWrites[path] = append(fileWrites[path], fileWrite{
		AgentID:    s.agentID,
		Seq:        seq,
		ToolCallID: "claude-code",
	})
	fileWriteMu.Unlock()
	s.mu.Unlock()
}

// fingerprintAbsent marks a recorded post-write state where the file did not
// exist (the write deleted it). A sha256 hex digest is always 64 hex chars, so
// it can never collide with this sentinel.
const fingerprintAbsent = "absent"

// postWriteFingerprint returns a stable fingerprint of path's current content:
// a sha256 hex digest, fingerprintAbsent when the file does not exist, or ""
// when the content could not be read. Callers treat "" as "unknown — skip the
// integrity check" rather than blocking an undo.
func postWriteFingerprint(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return fingerprintAbsent
		}
		return ""
	}
	return fingerprintBytes(data)
}

// fingerprintBytes is the sha256 hex digest postWriteFingerprint records for a
// file holding data.
func fingerprintBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// UndoByToolCallID restores all files changed by toolCallID to their pre-edit
// state. maxAgeDelta is the maximum number of agent step increments since the
// backup was taken. Returns the list of restored file paths.
//
// Refuses if:
//   - the snapshots are older than maxAgeDelta agent steps (expired)
//   - another agent wrote any affected file after this agent's write (cross-agent conflict)
//   - this agent itself made a newer active write to the same file (same-agent conflict,
//     only blocked when that newer write is also still within the undo window)
func (s *Store) UndoByToolCallID(toolCallID string, maxAgeDelta int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Collect all snapshot indices for this toolCallID.
	var indices []int
	for i, snap := range s.snapshots {
		if snap.ToolCallID == toolCallID {
			indices = append(indices, i)
		}
	}
	if len(indices) == 0 {
		return nil, fmt.Errorf("%w: no snapshot found for tool_call_id %q", ErrNotFound, toolCallID)
	}

	// Expiry: measured from the oldest snapshot for this call.
	firstSnap := s.snapshots[indices[0]]
	age := s.step - firstSnap.AgentStep
	if age > maxAgeDelta {
		return nil, fmt.Errorf("%w: %d agent steps old (max %d)", ErrExpired, age, maxAgeDelta)
	}

	// Per-file conflict checks.
	for _, idx := range indices {
		snap := s.snapshots[idx]

		// Cross-agent: did another agent write this file after our write?
		if snap.WriteSeq > 0 {
			if conflict := crossAgentWriteAfterSeq(snap.OriginalPath, s.agentID, snap.WriteSeq); conflict != nil {
				return nil, fmt.Errorf("%w: cannot undo %s: modified by another agent (tool_call_id=%s) after this change",
					ErrConflict, snap.OriginalPath, conflict.ToolCallID)
			}
		}
		for _, ext := range s.externalWrites {
			if ext.Path == snap.OriginalPath && ext.Seq > snap.WriteSeq {
				return nil, fmt.Errorf("%w: cannot undo %s: modified outside ocode after this change",
					ErrConflict, snap.OriginalPath)
			}
		}

		// Same-agent: is there a newer snapshot for the same file that is
		// still within the undo window? If so, refuse — the newer change
		// depends on this one.
		for i := idx + 1; i < len(s.snapshots); i++ {
			other := s.snapshots[i]
			if other.OriginalPath != snap.OriginalPath || other.ToolCallID == toolCallID {
				continue
			}
			if s.step-other.AgentStep <= maxAgeDelta {
				return nil, fmt.Errorf("%w: cannot undo %s: a newer active change (tool_call_id=%s) still exists",
					ErrConflict, snap.OriginalPath, other.ToolCallID)
			}
		}
	}

	// Content-integrity check: refuse to undo when a file changed since the
	// group's last tracked write — e.g. the user edited it in another editor or
	// an untracked process rewrote it. Tracked writes are already covered by the
	// conflict checks above; this closes the gap for everything else.
	if err := s.verifyUndoContentLocked(indices); err != nil {
		return nil, err
	}

	// Out-of-order removal invalidates the redo chain — clear it explicitly.
	s.clearRedoLocked()

	// Restore files and remove snapshots in reverse index order so earlier
	// indices stay valid as we shrink the slice.
	var restored []string
	for i := len(indices) - 1; i >= 0; i-- {
		idx := indices[i]
		snap := s.snapshots[idx]
		if err := restoreSnapshot(snap); err != nil {
			s.version++
			return restored, fmt.Errorf("restore %s: %w", snap.OriginalPath, err)
		}
		if snap.ToolCallID != "" {
			unregisterWrite(snap.OriginalPath, s.agentID, snap.ToolCallID)
		}
		restored = append([]string{snap.OriginalPath}, restored...) // prepend to keep natural order
		s.snapshots = append(s.snapshots[:idx], s.snapshots[idx+1:]...)
		s.version++
	}
	return restored, nil
}

// verifyUndoContentLocked refuses an undo when the current on-disk content of a
// path no longer matches the fingerprint recorded when the group's last write to
// that path completed. Snapshots without a fingerprint (legacy or rehydrated)
// are skipped, preserving pre-existing behavior. Assumes s.mu is held.
func (s *Store) verifyUndoContentLocked(indices []int) error {
	type pathState struct {
		latestHash string
		newFile    bool // earliest snapshot for the path predates the file (undo = delete)
	}
	states := make(map[string]*pathState, len(indices))
	order := make([]string, 0, len(indices))
	// indices is in ascending snapshot order, so the first time a path is seen
	// is its earliest snapshot and the last non-empty hash is its newest write.
	for _, idx := range indices {
		snap := s.snapshots[idx]
		st, ok := states[snap.OriginalPath]
		if !ok {
			st = &pathState{newFile: snap.BackupPath == ""}
			states[snap.OriginalPath] = st
			order = append(order, snap.OriginalPath)
		}
		if snap.PostWriteHash != "" {
			st.latestHash = snap.PostWriteHash
		}
	}

	for _, path := range order {
		st := states[path]
		if st.latestHash == "" {
			continue // legacy / journal-rehydrated snapshot: unchanged behavior
		}
		current := postWriteFingerprint(path)
		if current == "" {
			continue // current state unreadable; do not block the undo
		}
		switch {
		case st.latestHash == fingerprintAbsent:
			if current != fingerprintAbsent {
				return fmt.Errorf("%w: %s was recreated after this change", ErrConflict, path)
			}
		case current == fingerprintAbsent:
			if !st.newFile {
				return fmt.Errorf("%w: %s was deleted after this change", ErrConflict, path)
			}
			// The write created this file and it is already absent, so the
			// restore is a harmless no-op delete.
		case current != st.latestHash:
			return fmt.Errorf("%w: %s was modified after this change", ErrConflict, path)
		}
	}
	return nil
}

func (s *Store) clearRedoLocked() {
	for _, snap := range s.redoStack {
		if snap.BackupPath != "" {
			os.Remove(snap.BackupPath) //nolint:errcheck
		}
	}
	s.redoStack = nil
}

func restoreSnapshot(snap Snapshot) error {
	if snap.BackupPath == "" {
		// File was newly created by the write — undo = delete.
		if err := os.Remove(snap.OriginalPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	data, err := os.ReadFile(snap.BackupPath)
	if err != nil {
		return err
	}
	if err := os.WriteFile(snap.OriginalPath, data, 0644); err != nil {
		return err
	}
	os.Remove(snap.BackupPath) //nolint:errcheck
	return nil
}

// Len returns the number of snapshots currently stored. Unlike Snapshots,
// it does not copy the slice, so it is cheap to call as a change-detection
// signal (e.g. the changes registry uses it to decide whether its cached
// file list is stale without re-walking every snapshot).
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.snapshots)
}

// Version returns the store's monotonic mutation counter, bumped on every
// change to the snapshot membership (Backup, Undo, UndoByToolCallID,
// DiscardRecent, Reset, Rehydrate). Unlike Len, the sum of versions across
// stores can never collide when one store gains a snapshot while another
// loses one, so it is safe to use as a cache-invalidation signal.
func (s *Store) Version() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version
}

// Snapshots returns a copy of this store's snapshot slice in chronological
// order. Used by the changes package (and any other read-only consumer that
// needs the full per-write metadata: timestamp, tool call id, backup path).
// Returning a copy keeps the slice header from racing with concurrent
// appends and matches the rest of this package's read API.
func (s *Store) Snapshots() []Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.snapshots) == 0 {
		return nil
	}
	out := make([]Snapshot, len(s.snapshots))
	copy(out, s.snapshots)
	return out
}

// TrackedWriteCurrent reports whether path still holds the content its newest
// snapshot recorded right after the write (RegisterWrite). It tells the echo of
// a tracked write apart from a real change made since. A path with no tracked
// post-write fingerprint reports false, as does an unreadable file.
func (s *Store) TrackedWriteCurrent(path string) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	want := ""
	for i := len(s.snapshots) - 1; i >= 0; i-- {
		if s.snapshots[i].OriginalPath == path {
			want = s.snapshots[i].PostWriteHash
			break
		}
	}
	s.mu.Unlock()
	if want == "" {
		return false
	}
	return postWriteFingerprint(path) == want
}

// ChangedFiles returns a deduplicated sorted list of every path this store has
// backed up or seen written from outside ocode's tools (RecordExternalWrite).
func (s *Store) ChangedFiles() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[string]struct{})
	files := make([]string, 0, len(s.snapshots)+len(s.externalWrites))
	add := func(path string) {
		if _, ok := seen[path]; ok {
			return
		}
		seen[path] = struct{}{}
		files = append(files, path)
	}
	for _, snap := range s.snapshots {
		add(snap.OriginalPath)
	}
	for _, ext := range s.externalWrites {
		add(ext.Path)
	}
	sort.Strings(files)
	return files
}

// LastWriteSeq returns the highest write sequence recorded by this store, or 0
// when it has none. It is the watermark callers compare against to ask what has
// been written since a point in time.
func (s *Store) LastWriteSeq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var max uint64
	for _, snap := range s.snapshots {
		if snap.WriteSeq > max {
			max = snap.WriteSeq
		}
	}
	for _, ext := range s.externalWrites {
		if ext.Seq > max {
			max = ext.Seq
		}
	}
	return max
}

// ChangedSince returns the deduplicated sorted paths whose recorded write is
// newer than seq. A snapshot with no assigned sequence (a backup taken by a
// caller that never registered the write) is always reported: it cannot be
// dated, so a caller must never treat it as reviewed.
func (s *Store) ChangedSince(seq uint64) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	seen := make(map[string]struct{}, len(s.snapshots))
	files := make([]string, 0, len(s.snapshots))
	for _, snap := range s.snapshots {
		if snap.WriteSeq != 0 && snap.WriteSeq <= seq {
			continue
		}
		if _, ok := seen[snap.OriginalPath]; ok {
			continue
		}
		seen[snap.OriginalPath] = struct{}{}
		files = append(files, snap.OriginalPath)
	}
	for _, ext := range s.externalWrites {
		if ext.Seq <= seq {
			continue
		}
		if _, ok := seen[ext.Path]; ok {
			continue
		}
		seen[ext.Path] = struct{}{}
		files = append(files, ext.Path)
	}
	sort.Strings(files)
	return files
}

// Reset clears all snapshot and redo state and removes this agent's entries
// from the global file-write registry.
func (s *Store) Reset() {
	s.mu.Lock()
	s.snapshots = nil
	s.clearRedoLocked()
	s.externalWrites = nil
	s.step = 0
	s.version++
	s.mu.Unlock()
	if s.agentID != "global" {
		UnregisterAgent(s.agentID)
	}
}

// Retire permanently discards this store: it clears live state, unregisters
// the agent from the global file-write registry, and marks the store so that
// any later RegisterWrite is a no-op.
//
// This is the terminal teardown for an agent that is going away (Agent.Shutdown).
// It differs from Reset in exactly one way that matters: Reset leaves the store
// writable, because Reset is also called on live, reused stores — SwitchSession
// rebinds a rebuilt agent's store to a new session, and the process-global store
// is long-lived. Retiring those would silently stop all future change tracking.
// A retired store therefore can never be revived; only call this when the agent
// owning it is discarded.
//
// The reason the flag exists at all: Shutdown must bound its wait on abandoned
// orphan-recovery goroutines (they can outlive their 30s ctx if the underlying
// tool blocks). Without this, such a straggler's RegisterWrite could land after
// the store was unregistered and re-seed the registry under a dead agent id, with
// nothing left to ever unregister it — permanently blocking other agents' undos
// on that path via the cross-agent conflict check.
func (s *Store) Retire() {
	s.mu.Lock()
	s.retired = true
	s.snapshots = nil
	s.externalWrites = nil
	s.clearRedoLocked()
	s.step = 0
	s.version++
	s.mu.Unlock()
	if s.agentID != "global" {
		UnregisterAgent(s.agentID)
	}
}

// Retired reports whether Retire has permanently discarded this store.
func (s *Store) Retired() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retired
}

// Undo pops the most recent snapshot and restores the file. The current state
// is saved to the redo stack.
func (s *Store) Undo() (string, error) {
	s.mu.Lock()
	if len(s.snapshots) == 0 {
		s.mu.Unlock()
		return "", fmt.Errorf("no snapshots available to undo")
	}
	last := s.snapshots[len(s.snapshots)-1]
	s.snapshots = s.snapshots[:len(s.snapshots)-1]
	s.version++
	s.mu.Unlock()

	// Save current state for redo before restoring.
	redoDir := last.BaseDir
	if redoDir == "" {
		redoDir = filepath.Join(".opencode", "snapshots") // legacy fallback
	}
	redoBase := last.BackupPath
	if redoBase == "" {
		redoBase = filepath.Join(redoDir,
			fmt.Sprintf("%d_%s", time.Now().UnixNano(), filepath.Base(last.OriginalPath)))
	}
	redoBackupPath := redoBase + ".redo"
	currentData, err := os.ReadFile(last.OriginalPath)
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("failed to read current file for redo backup %s: %w", last.OriginalPath, err)
	}
	if err := os.WriteFile(redoBackupPath, currentData, 0644); err != nil {
		return "", fmt.Errorf("failed to save redo backup for %s: %w", last.OriginalPath, err)
	}
	s.mu.Lock()
	s.redoStack = append(s.redoStack, Snapshot{
		OriginalPath: last.OriginalPath,
		BackupPath:   redoBackupPath,
		BaseDir:      redoDir,
		Timestamp:    time.Now(),
	})
	s.mu.Unlock()

	if last.BackupPath == "" {
		if err := os.Remove(last.OriginalPath); err != nil && !os.IsNotExist(err) {
			return "", fmt.Errorf("failed to remove new file %s: %w", last.OriginalPath, err)
		}
		return last.OriginalPath, nil
	}

	data, err := os.ReadFile(last.BackupPath)
	if err != nil {
		return "", fmt.Errorf("failed to read backup file %s: %w", last.BackupPath, err)
	}
	if err := os.WriteFile(last.OriginalPath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to restore file %s: %w", last.OriginalPath, err)
	}
	os.Remove(last.BackupPath) //nolint:errcheck
	return last.OriginalPath, nil
}

// Redo re-applies the most recently undone change.
func (s *Store) Redo() (string, error) {
	s.mu.Lock()
	if len(s.redoStack) == 0 {
		s.mu.Unlock()
		return "", fmt.Errorf("nothing to redo")
	}
	last := s.redoStack[len(s.redoStack)-1]
	s.redoStack = s.redoStack[:len(s.redoStack)-1]
	s.mu.Unlock()

	data, err := os.ReadFile(last.BackupPath)
	if err != nil {
		return "", fmt.Errorf("failed to read redo file %s: %w", last.BackupPath, err)
	}
	if err := s.backupAtDir(last.OriginalPath, "", last.BaseDir); err != nil {
		return "", fmt.Errorf("failed to backup before redo: %w", err)
	}
	if err := os.WriteFile(last.OriginalPath, data, 0644); err != nil {
		return "", fmt.Errorf("failed to restore file %s: %w", last.OriginalPath, err)
	}
	os.Remove(last.BackupPath) //nolint:errcheck
	return last.OriginalPath, nil
}

// DiscardRecent removes the most recent count snapshots and deletes their
// backup files. Used by PatchTool for atomic rollback.
func (s *Store) DiscardRecent(count int) error {
	if count < 0 {
		return fmt.Errorf("invalid discard count %d", count)
	}
	if count == 0 {
		return nil
	}
	s.mu.Lock()
	if count > len(s.snapshots) {
		s.mu.Unlock()
		return fmt.Errorf("cannot discard %d snapshots; only %d available", count, len(s.snapshots))
	}
	removed := append([]Snapshot(nil), s.snapshots[len(s.snapshots)-count:]...)
	s.snapshots = s.snapshots[:len(s.snapshots)-count]
	s.version++
	s.mu.Unlock()

	var firstErr error
	for _, snap := range removed {
		if snap.BackupPath == "" {
			continue
		}
		if err := os.Remove(snap.BackupPath); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = fmt.Errorf("failed to remove snapshot %s: %w", snap.BackupPath, err)
		}
	}
	return firstErr
}

// Restore reverts a specific file to its most recent backup state without
// modifying the snapshot list. Used for atomic rollback only (e.g. PatchTool).
func (s *Store) Restore(path string) error {
	s.mu.Lock()
	var last *Snapshot
	for i := len(s.snapshots) - 1; i >= 0; i-- {
		if s.snapshots[i].OriginalPath == path {
			snap := s.snapshots[i]
			last = &snap
			break
		}
	}
	s.mu.Unlock()

	if last == nil {
		return nil
	}
	if last.BackupPath == "" {
		return os.Remove(last.OriginalPath)
	}
	data, err := os.ReadFile(last.BackupPath)
	if err != nil {
		return fmt.Errorf("failed to read backup for %s: %w", path, err)
	}
	return os.WriteFile(last.OriginalPath, data, 0644)
}
