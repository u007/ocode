//go:build !windows

package server

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"github.com/shirou/gopsutil/v4/process"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/profileenv"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/remote"
)

// terminalUpgrader upgrades /api/terminal/ws. The origin check is same-origin
// only: this endpoint hands out an interactive shell, so a permissive check
// would allow cross-site WebSocket hijacking (any page a logged-in user
// visits could drive the pty from their browser). Comparing against r.Host
// rather than a configured address keeps this correct behind the tailscale
// path prefix and in the desktop shell, both of which load the SPA from the
// server's own origin.
var terminalUpgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 4096,
	CheckOrigin:     terminalSameOrigin,
}

// terminalSameOrigin reports whether the request's Origin matches the host it
// was sent to. A missing Origin is allowed: only browsers send the header, and
// non-browser clients cannot be tricked into a cross-site request. This is the
// second line of defence — the route is also behind authMiddleware, which
// requires the bearer header or ?token= before the handler ever runs.
func terminalSameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		log.Printf("terminal: rejecting websocket with unparseable Origin %q: %v", origin, err)
		return false
	}
	if !strings.EqualFold(u.Host, r.Host) {
		log.Printf("terminal: rejecting cross-origin websocket from %q (host %q)", origin, r.Host)
		return false
	}
	return true
}

// resizePrefix is the cheap discriminator between a control frame and raw
// keystrokes. Everything the browser sends is a text frame, so a prefix check
// (rather than a separate message type or a framing byte) keeps the client
// side free of binary/text send juggling.
var resizePrefix = []byte(`{"type":"resize"`)

const terminalMaxMessageSize = 32 * 1024

type terminalResizeMsg struct {
	Type string `json:"type"`
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

// HandleTerminalWS bridges a websocket to a pty-backed login shell running in
// the project working directory, giving the web UI a real interactive terminal
// (as opposed to POST /api/shell, which is one-shot command exec).
//
// A `project_path` query parameter selects which project's root the shell
// starts in. It must be one of the roots the server serves (workdir or a
// saved project — the same trust boundary as session resolution); anything
// else is rejected, so this never becomes "spawn a shell in an arbitrary
// directory". Absent means the server workdir, preserving the old contract.
//
// Shells outlive sockets. Each pty is a terminalSession keyed by the
// frontend's terminal_id; when the socket drops (page reload, network blip)
// the shell is detached and kept for terminalDetachTTL, and the next socket
// with the same id reattaches and gets the recent output replayed. Explicit
// tab close goes through DELETE /api/terminal/{id} (HandleTerminalKill).
//
// The server sends WebSocket ping frames every terminalPingInterval (30s)
// to keep the browser socket alive through NATs/proxies and to detect a
// dead browser connection. A failed ping detaches the shell immediately.
// A ping cannot see through to the SSH/WSL tunnel: for remote projects the
// interactive ssh carries ServerAlive options (remote.ShellCommand) so a
// silently-dropped tunnel makes ssh exit within ~45s, the pty reaches EOF,
// and the session ends. The web client (TerminalPanel.tsx) auto-reconnects
// with exponential backoff on unexpected closes — network failures, server
// crashes, and dead-connection detection. The server closes the underlying
// TCP connection without a close frame (gorilla Conn.Close), so the browser
// observes code 1006 and takes the reconnect path; the clean-1000 branch is
// reserved for a future graceful close. Only a user-initiated tab close
// suppresses reconnection.
//
// Framing: client -> server frames are raw keystrokes unless they start with
// `{"type":"resize"`, in which case they are parsed as a resize control
// message. Server -> client: one text frame `{"type":"attach","resumed":bool}`
// first, then binary pty output only.
func (h *Handler) HandleTerminalWS(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	workDir := h.workDir
	available := h.terminalAccessAllowed()
	shellOverride := ""
	if h.cfg != nil {
		shellOverride = h.cfg.Ocode.TerminalShell
	}
	h.mu.Unlock()

	// Reject before upgrading so the browser sees a real HTTP status instead
	// of an opaque websocket failure.
	if !available {
		writeError(w, http.StatusForbidden, "terminal requires server authentication or a loopback bind address")
		return
	}
	// Reject a cross-origin upgrade before any pty work. The upgrader's
	// CheckOrigin would refuse this too, but only at Upgrade time — after the
	// shell is spawned (and, for a reattach, after the id is reserved), leaking
	// a live process for a request the browser will never use. Doing the same
	// check here keeps cross-site WebSocket hijacking out of the spawn path and
	// returns a real 403 instead of an opaque handshake failure.
	if !terminalSameOrigin(r) {
		writeError(w, http.StatusForbidden, "cross-origin terminal upgrade refused")
		return
	}
	// Fast-path refusal once shutdown has begun. This is best-effort only:
	// a request that passes this check can still race the seal below; the
	// table-level seal (reserve/put refusal + shutdown's two-phase snapshot)
	// is what deterministically closes the race. Mirrors the dispatchTurn
	// shutdownStarted admission check.
	h.shutdownMu.Lock()
	shuttingDown := h.shutdownStarted
	h.shutdownMu.Unlock()
	if shuttingDown {
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	// Remote (ocode Remote SSH/WSL) projects: the path lives on another
	// machine, so instead of a local shell the pty runs ssh/wsl.exe into it.
	// `host` must be registered together with `project_path` in the projects
	// store — the query string never gets to name an arbitrary ssh target.
	// The session's project key is host:path so it can never be reattached
	// from, or mistaken for, a same-path local project.
	requestedPath := r.URL.Query().Get("project_path")
	host := r.URL.Query().Get("host")
	requestedCwd := r.URL.Query().Get("cwd")
	// terminal_id (the frontend's TerminalPanel `id`) is the reattach key: a
	// reload or socket drop detaches the shell, and the next socket carrying
	// the same id resumes it. It also lets the terminal-processes emitter
	// correlate a pid with the tab the browser shows it under. An empty id
	// (old/other clients) gets a shell that dies with its socket, as before.
	terminalID := r.URL.Query().Get("terminal_id")
	port, err := remotePortQuery(r)
	var (
		project string
		cmd     *exec.Cmd
		muxName string
		target  remote.Target
	)
	remoteAdmissionLocked := false
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if host != "" {
		var err error
		target, err = remote.ParseTarget(host)
		if err != nil {
			log.Printf("terminal: rejected remote host %q: %v", host, err)
			writeError(w, http.StatusForbidden, "invalid remote host")
			return
		}
		target.Port = port
		if err := target.Validate(); err != nil {
			writeError(w, http.StatusForbidden, "invalid remote target")
			return
		}
		project = host + ":" + requestedPath
		// An anonymous socket (no terminal id) has nothing to reattach to, so it
		// gets no tmux session.
		if terminalID != "" {
			muxName = remote.TerminalMuxName(host, requestedPath, terminalID)
		}
		remoteShellPath := requestedPath
		if requestedCwd != "" {
			cleanCwd := filepath.Clean(requestedCwd)
			if cleanCwd != requestedCwd || strings.Contains(cleanCwd, "..") {
				writeError(w, http.StatusBadRequest, "invalid cwd")
				return
			}
			if cleanCwd != requestedPath {
				if !(len(cleanCwd) > len(requestedPath) && cleanCwd[:len(requestedPath)] == requestedPath && (cleanCwd[len(requestedPath)] == '/' || cleanCwd[len(requestedPath)] == '\\')) {
					writeError(w, http.StatusForbidden, "cwd is not within the registered project root")
					return
				}
			}
			remoteShellPath = cleanCwd
		}
		cmd = remote.ShellCommand(target, remoteShellPath, muxName)
		if cmd == nil {
			log.Printf("terminal: rejected remote %s:%s: empty host/path", host, requestedPath)
			writeError(w, http.StatusForbidden, "host/project_path is not a remote project registered with this server")
			return
		}
		h.remoteProjectMu.Lock()
		remoteAdmissionLocked = true
		if !h.remoteProjectRegistered(host, requestedPath, port) {
			h.remoteProjectMu.Unlock()
			remoteAdmissionLocked = false
			log.Printf("terminal: rejected remote %s:%s: not a registered remote project", host, requestedPath)
			writeError(w, http.StatusForbidden, "host/project_path is not a remote project registered with this server")
			return
		}
	} else {
		// The shell runs on THIS host, so a leading ~ is this host's home and
		// must be expanded before the registered-root check. A remote project
		// reached through the reverse proxy carries its saved path verbatim
		// (e.g. "~/www/app"), while the host's projects store holds the
		// expanded form (projects.Add expands local paths); without this the
		// root check never matches and the socket 403s. A host != "" request
		// names another machine's path and is left verbatim for that host.
		if expanded, expandErr := projects.ExpandHome(requestedPath); expandErr == nil {
			requestedPath = expanded
		}
		if requestedPath != "" && requestedPath != workDir {
			allowed := false
			for _, root := range h.allowedProjectRoots() {
				if requestedPath == root {
					allowed = true
					break
				}
			}
			if !allowed {
				log.Printf("terminal: rejected project_path %q: not a registered project root", requestedPath)
				writeError(w, http.StatusForbidden, "project_path is not a project registered with this server")
				return
			}
			workDir = requestedPath
		}

		if workDir == "" {
			workDir = "."
		}
		// Keep the logical project key stable even if the registered directory
		// disappears; only cmd.Dir may fall back to the user's home directory.
		project = workDir

		// A registered project root can vanish from disk (deleted, renamed,
		// unmounted). pty.Start would fail with an opaque 500, so fall back to the
		// user's home directory and still hand out a shell.
		if _, statErr := os.Stat(workDir); statErr != nil {
			log.Printf("terminal: working directory %q unavailable, falling back to home dir: %v", workDir, statErr)
			home, homeErr := os.UserHomeDir()
			if homeErr != nil {
				log.Printf("terminal: resolve home dir fallback failed: %v", homeErr)
				home = "/"
			}
			workDir = home
		}

		// ResolveTerminalShell validates the configured override before it
		// reaches exec: terminal_shell is persisted machine-local config, so a
		// value naming a shell this host does not have must fall back to an
		// available one instead of failing the pty with
		// `fork/exec <shell>: no such file or directory`.
		cmd = terminalShellCommand(config.ResolveTerminalShell(shellOverride))
		cmd.Dir = workDir
		if requestedCwd != "" {
			// A relative cwd is relative to the session's project root, never to
			// the process cwd: filepath.Abs would resolve it via os.Getwd, and a
			// desktop app launched from Finder runs with cwd "/".
			cwdPath := requestedCwd
			if !filepath.IsAbs(cwdPath) {
				if !filepath.IsAbs(project) {
					writeError(w, http.StatusBadRequest, "invalid cwd")
					return
				}
				cwdPath = filepath.Join(project, cwdPath)
			}
			absCwd := filepath.Clean(cwdPath)
			info, err := os.Stat(absCwd)
			if err != nil || !info.IsDir() {
				writeError(w, http.StatusBadRequest, "cwd is not an existing directory")
				return
			}
			resolvedCwd, err := filepath.EvalSymlinks(absCwd)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid cwd")
				return
			}
			allowed := false
			for _, root := range h.allowedProjectRoots() {
				rc := filepath.Clean(root)
				if r, err := filepath.EvalSymlinks(rc); err == nil {
					rc = r
				}
				if a, err := filepath.Abs(rc); err == nil {
					rc = a
				}
				if resolvedCwd == rc || strings.HasPrefix(resolvedCwd, rc+string(filepath.Separator)) {
					allowed = true
					break
				}
			}
			if !allowed {
				writeError(w, http.StatusForbidden, "cwd is not within a registered project root")
				return
			}
			cmd.Dir = resolvedCwd
		}
	}

	historyOffset, hasHistoryOffset, err := terminalHistoryCursor(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "history_offset must be a non-negative integer")
		return
	}

	// Anonymous sockets (no id) have nothing to reattach to: each spawns its
	// own shell that dies with its socket. They skip the reservation — the
	// shared empty key would serialize unrelated connections onto one fake
	// "create" — but still publish their session under the generated anon-N
	// key so the kill/shutdown paths can reach them.
	if terminalID == "" {
		anonSess, anonErr := h.startTerminalShell("", project, cmd)
		if anonErr != nil {
			log.Printf("terminal: failed to start pty shell %q for %q: %v", cmd.Path, project, anonErr)
			writeError(w, http.StatusInternalServerError, "failed to start terminal")
			return
		}
		// put refuses (false) when the table was sealed for shutdown between
		// the admission check and pty.Start: tear the just-spawned shell down
		// immediately so it cannot escape termination, and report 503 so the
		// client retries only if the server is still alive.
		if !h.terminalSessions.put(anonSess.id, anonSess) {
			anonSess.kill()
			writeError(w, http.StatusServiceUnavailable, "server is shutting down")
			return
		}
		h.serveFreshTerminal(w, r, anonSess)
		return
	}

	// reserve() decides, under the table lock, whether to reattach to a live
	// shell (it returns it) or hand this caller the exclusive right to spawn.
	// No pty is started before this decision, so reattach and project-mismatch
	// paths can never orphan a shell they didn't spawn, and N concurrent
	// sockets for the same brand-new id spawn exactly one shell: losers get
	// created=false and a done channel, then reattach to the winner.
	existing, created, done := h.terminalSessions.reserveForProject(terminalID, project)
	// remote= is what makes a phone report diagnosable: a client that never sent
	// keystrokes and one whose frames were dropped elsewhere look identical in
	// the log without knowing which socket (and address) was attached.
	log.Printf("terminal %s: websocket attach project=%q spawn=%t remote=%s", terminalID, project, created, r.RemoteAddr)
	if remoteAdmissionLocked {
		h.remoteProjectMu.Unlock()
		remoteAdmissionLocked = false
	}
	if !created {
		// Sealed for shutdown (reserve refuses with nil/nil) and spawn failure
		// share one retryable refusal. done==nil with existing==nil means the
		// seal; done!=nil means a racing winner failed.
		if existing == nil && done == nil {
			writeError(w, http.StatusServiceUnavailable, "server is shutting down")
			return
		}
		if existing == nil {
			// Another socket is spawning right now; wait for it to publish.
			// Bounded: a reservation whose owner never reaches completeCreate
			// (abandoned by its deferred safety net, or leaked outside the
			// handler) must surface a retryable error rather than hanging this
			// WebSocket handshake — and the browser with it — forever.
			select {
			case <-done:
			case <-time.After(terminalCreateWaitTimeout):
				log.Printf("terminal %s: timed out waiting for concurrent spawn to publish", terminalID)
				writeError(w, http.StatusServiceUnavailable, "terminal is still starting; retry")
				return
			}
			existing = h.terminalSessions.lookup(terminalID)
			if existing == nil {
				// The winner's pty.Start failed; the client will retry.
				writeError(w, http.StatusInternalServerError, "failed to start terminal")
				return
			}
		}
		if existing.project != project {
			log.Printf("terminal %s: rejected reattach from project %q (owned by %q)", terminalID, project, existing.project)
			writeError(w, http.StatusConflict, "terminal_id belongs to a different project")
			return
		}
		if hasHistoryOffset && historyOffset > existing.history.byteLen() {
			writeError(w, http.StatusRequestedRangeNotSatisfiable, "history_offset is past terminal history")
			return
		}
		ws, err := terminalUpgrader.Upgrade(w, r, terminalUpgradeRespHeader(r))
		if err != nil {
			log.Printf("terminal %s: websocket upgrade for reattach failed: %v", terminalID, err)
			return
		}
		ws.SetReadLimit(terminalMaxMessageSize)
		if hasHistoryOffset {
			if !existing.attach(ws, true, historyOffset) {
				// Shell exited between lookup and attach; the client will retry and
				// get a fresh shell.
				log.Printf("terminal %s: shell exited before reattach completed", terminalID)
				if err := ws.Close(); err != nil {
					log.Printf("terminal %s: failed to close websocket: %v", terminalID, err)
				}
				return
			}
		} else if !existing.attach(ws, true) {
			// Shell exited between lookup and attach; the client will retry and
			// get a fresh shell.
			log.Printf("terminal %s: shell exited before reattach completed", terminalID)
			if err := ws.Close(); err != nil {
				log.Printf("terminal %s: failed to close websocket: %v", terminalID, err)
			}
			return
		}
		log.Printf("terminal %s: reattached (pid %d) remote=%s", terminalID, existing.pid(), r.RemoteAddr)
		h.serveTerminalSocket(existing, ws)
		return
	}

	// This caller won the reservation: spawn exactly one shell for the id.
	// The deferred abandon guarantees the reservation is released even if the
	// spawn panics between reserve and completeCreate, so a leaked reservation
	// can never permanently hang every later socket for this id — waiters are
	// woken and get a retryable failure instead of blocking on done forever.
	completedCreate := false
	defer func() {
		if !completedCreate {
			h.terminalSessions.abandon(terminalID)
		}
	}()
	sess, err := h.startTerminalShell(terminalID, project, cmd)
	if err == nil && muxName != "" && target.Kind == remote.KindSSH {
		sess.onKill = func() { h.killRemoteMux(target, muxName) }
	}
	// Publish the session (or the failure) before doing anything else so
	// waiters unblock promptly; on failure they re-lookup, find nothing, and
	// return an error the client will retry.
	accepted := h.terminalSessions.completeCreate(terminalID, sess)
	completedCreate = true
	if err != nil {
		log.Printf("terminal: failed to start pty shell %q for %q: %v", cmd.Path, project, err)
		writeError(w, http.StatusInternalServerError, "failed to start terminal")
		return
	}
	// completeCreate refuses (false, storing nothing) when the table was
	// sealed for shutdown between reserve and pty.Start: terminate the
	// just-spawned shell immediately so it cannot escape termination, and
	// report 503 so the client retries only if the server is still alive.
	// The shell was never published, so shutdown's snapshot cannot reach it;
	// owner-side teardown is what guarantees it is reaped. Mirrors the
	// anonymous put-refusal path above.
	if !accepted {
		sess.kill()
		writeError(w, http.StatusServiceUnavailable, "server is shutting down")
		return
	}
	h.serveFreshTerminal(w, r, sess)
}

// killRemoteMux ends the remote tmux session behind a closed ssh terminal tab.
// It runs in the background of a kill: the tab is already gone, so a failure
// (host unreachable) can only leave an idle tmux session behind, which is logged.
func (h *Handler) killRemoteMux(target remote.Target, muxName string) {
	tr, err := remote.TransportForTarget(target)
	if err != nil {
		log.Printf("terminal: open transport to end remote tmux session %s on %s: %v", muxName, target.String(), err)
		return
	}
	if err := remote.KillTerminalMux(tr, muxName); err != nil {
		log.Printf("terminal: end remote tmux session %s on %s: %v", muxName, target.String(), err)
	}
}

func terminalHistoryCursor(r *http.Request) (int64, bool, error) {
	value := r.URL.Query().Get("history_offset")
	if value == "" {
		return 0, false, nil
	}
	offset, err := strconv.ParseInt(value, 10, 64)
	if err != nil || offset < 0 {
		return 0, false, errors.New("invalid history offset")
	}
	return offset, true, nil
}

// terminalEnv is the environment every ocode pty shell starts with. TERM is pinned to
// xterm-256color even though the web terminal is now libghostty-vt (ghostty-web): the
// emulator must never advertise itself as xterm-ghostty, because remote hosts reached over
// ssh rarely carry that terminfo entry and vim/ncurses programs then fail ("terminal not
// fully functional"), the known Ghostty-over-ssh problem. COLORTERM=truecolor tells programs
// the 24-bit colour libghostty renders is available. Any TERM, COLORTERM, TERM_PROGRAM,
// TERM_PROGRAM_VERSION or GHOSTTY_* inherited from a server launched inside a Ghostty window
// is dropped first, so the user's shell rc does not load Ghostty's shell integration (which
// rewrites TERM and wraps ssh) into an ocode pty. The same code runs on the host for remote
// projects (`ocode serve --remote`), so an ssh session gets the same TERM.
func terminalEnv(base []string) []string {
	env := make([]string, 0, len(base)+2)
	for _, kv := range base {
		name, _, _ := strings.Cut(kv, "=")
		switch {
		case name == "TERM", name == "COLORTERM", name == "TERM_PROGRAM", name == "TERM_PROGRAM_VERSION",
			strings.HasPrefix(name, "GHOSTTY_"):
			continue
		}
		env = append(env, kv)
	}
	return append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
}

// startTerminalShell pty-starts cmd (a local login shell with Dir set, or
// an ssh/wsl.exe command for a remote project) and returns the session
// fully wired: process registered and readLoop running. project is the
// session's reattach/ownership key (local: the workdir; remote: host:path).
// It does NOT publish the session to the reattach table — callers do that
// (completeCreate for named ids, or the anonymous path) so concurrent
// waiters only ever see a fully started shell. On failure the shell is
// torn down so no process, pty fd, or goroutine survives.
func (h *Handler) startTerminalShell(terminalID, project string, cmd *exec.Cmd) (*terminalSession, error) {
	cmd.Env = terminalEnv(os.Environ())
	profileenv.Apply(cmd) // remote ssh/wsl commands have no Dir, so this is a no-op for them

	ptmx, err := pty.Start(cmd)
	if err != nil {
		return nil, err
	}
	sess := newTerminalSession(terminalID, project, cmd, ptmx, h.terminalSessions.detachTTL, h.terminalExited)
	// Register under the session's table key, not the raw terminalID: anonymous
	// sockets get a generated anon-N id in newTerminalSession, and the exit
	// hook unregisters by s.id — so register and unregister must use the same
	// key or the Processes tab keeps a stale row for the exited shell.
	h.terminalProcs.register(sess.id, terminalProcEntry{Project: project, PID: int32(cmd.Process.Pid)})
	h.notifyTerminalProcsChanged()
	go sess.readLoop()
	return sess, nil
}

// serveFreshTerminal upgrades the websocket for a just-spawned shell, attaches
// it as a fresh (non-resumed) session, and serves it. It is the shared tail of
// both the anonymous path and the named-id reservation winner. On upgrade
// failure the shell is torn back down so a failed handshake doesn't leak a
// process until the detach TTL — unless a waiting socket already reattached
// and is actively using it, in which case that session must be left alone.
func (h *Handler) serveFreshTerminal(w http.ResponseWriter, r *http.Request, sess *terminalSession) {
	if sess == nil {
		writeError(w, http.StatusInternalServerError, "failed to start terminal")
		return
	}
	ws, err := terminalUpgrader.Upgrade(w, r, terminalUpgradeRespHeader(r))
	if err != nil {
		// Upgrade already wrote an error response; tear the shell back down so
		// a failed handshake doesn't leak a process until the detach TTL.
		log.Printf("terminal: websocket upgrade failed: %v", err)
		if !sess.attached() {
			sess.kill()
		}
		return
	}
	ws.SetReadLimit(terminalMaxMessageSize)
	if !sess.attach(ws, false) {
		if err := ws.Close(); err != nil {
			log.Printf("terminal %s: failed to close websocket: %v", sess.id, err)
		}
		return
	}
	h.serveTerminalSocket(sess, ws)
}

// serveTerminalSocket runs the websocket -> pty direction (raw keystrokes plus
// resize control frames) until the socket goes away, then detaches the shell.
// The pty -> websocket direction lives in the session's own read loop, which
// outlives any single socket.
//
// A ping goroutine sends periodic WebSocket ping frames to keep the
// connection alive through NATs/proxies and to detect dead connections
// (common with remote SSH/WSL tunnels that can silently drop). If a
// ping write fails, the shell is detached immediately — far faster
// than the detach TTL (terminalDetachTTL, or terminalDetachTTLRemote in remote mode).
func (h *Handler) serveTerminalSocket(sess *terminalSession, ws *websocket.Conn) {
	defer sess.detach(ws)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Ping loop: sends WebSocket ping frames periodically. A failed
	// ping means the connection is dead — detach so the shell's TTL
	// timer starts, and cancel the context so the ping loop exits.
	go func() {
		ticker := time.NewTicker(terminalPingInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				// WriteControl is safe to call concurrently with the session read
				// loop's WriteMessage (which holds sess.writeMu); WriteMessage here
				// would race it and panic with "concurrent write to websocket connection".
				if err := ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(terminalPingWriteTimeout)); err != nil {
					log.Printf("terminal %s: ping failed, detaching: %v", sess.id, err)
					sess.detach(ws)
					cancel()
					return
				}
			}
		}
	}()

	for {
		_, data, err := ws.ReadMessage()
		if err != nil {
			if !websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) {
				log.Printf("terminal %s: websocket read failed, detaching: %v", sess.id, err)
			}
			return
		}
		if bytes.HasPrefix(bytes.TrimSpace(data), resizePrefix) {
			var msg terminalResizeMsg
			if err := json.Unmarshal(bytes.TrimSpace(data), &msg); err != nil {
				log.Printf("terminal %s: failed to parse resize control frame: %v", sess.id, err)
				continue
			}
			if msg.Cols == 0 || msg.Rows == 0 {
				continue
			}
			if err := pty.Setsize(sess.ptmx, &pty.Winsize{Cols: msg.Cols, Rows: msg.Rows}); err != nil {
				log.Printf("terminal %s: failed to resize pty to %dx%d: %v", sess.id, msg.Cols, msg.Rows, err)
			} else {
				h.terminalProcs.setSize(sess.id, msg.Cols, msg.Rows)
			}
			continue
		}
		if _, err := sess.ptmx.Write(data); err != nil {
			log.Printf("terminal %s: failed to write to pty stdin: %v", sess.id, err)
			return
		}
	}
}

// terminalExited is the session exit hook: drop the shell from the reattach
// table and the processes registry once its pty read loop has reaped it.
// Anonymous sessions (resumable=false) are registered in terminalProcs too
// (under their anon-N table key) so the Processes tab can show them while
// alive — so they must be unregistered here as well, or the tab keeps a
// stale row for the exited shell.
func (h *Handler) terminalExited(s *terminalSession) {
	h.terminalSessions.remove(s.id, s)
	h.terminalProcs.unregister(s.id)
	h.notifyTerminalProcsChanged()
}

// HandleTerminalKill is the explicit close for a terminal tab. Because a
// dropped socket only detaches the shell, the frontend must call this when
// the user actually closes the tab; otherwise the shell would linger until
// the detach TTL.
func (h *Handler) HandleTerminalKill(w http.ResponseWriter, r *http.Request) {
	if !h.terminalAccessAllowed() {
		writeError(w, http.StatusForbidden, "terminal requires server authentication or a loopback bind address")
		return
	}
	id := r.PathValue("id")
	sess := h.terminalSessions.lookup(id)
	if sess == nil {
		writeError(w, http.StatusNotFound, "no such terminal")
		return
	}
	log.Printf("terminal %s: kill requested (pid %d)", id, sess.pid())
	// The user is permanently discarding this terminal (closing its tab), so
	// drop its append-only disk history along with the shell. Unlike the
	// detach/exit path this history is no longer needed — the tab is gone.
	sess.history.remove()
	// terminateProcessTree waits up to the grace period for the shell to
	// exit; don't hold the HTTP response for that.
	go sess.kill()
	w.WriteHeader(http.StatusNoContent)
}

type terminalHistoryResponse struct {
	ID          string `json:"id"`
	Offset      int64  `json:"offset"`
	NextOffset  int64  `json:"next_offset"`
	SnapshotEnd int64  `json:"snapshot_end"`
	EOF         bool   `json:"eof"`
	Data        string `json:"data"`
	State       string `json:"state"`
}

// HandleTerminalHistory serves bounded, project-scoped pages of raw pty
// output. The log is reopened for every request, so this remains available
// after the shell and the server that created it have exited. Raw pty bytes
// are base64 encoded because they are not guaranteed to be valid JSON text.
func (h *Handler) HandleTerminalHistory(w http.ResponseWriter, r *http.Request) {
	if !h.terminalAccessAllowed() {
		writeError(w, http.StatusForbidden, "terminal requires server authentication or a loopback bind address")
		return
	}
	id := r.PathValue("id")
	if id == "" || strings.HasPrefix(id, "anon-") {
		writeError(w, http.StatusNotFound, "no terminal history")
		return
	}
	project, status, message := h.resolveTerminalHistoryProject(r)
	if status != 0 {
		writeError(w, status, message)
		return
	}

	// An active terminal id is an ownership capability within the validated
	// project. Reject a mismatched active session before looking at the other
	// project's log; after a restart there is no live session to check.
	if sess := h.terminalSessions.lookup(id); sess != nil && sess.project != project {
		writeError(w, http.StatusConflict, "terminal_id belongs to a different project")
		return
	}

	offset, err := historyQueryInt64(r, "offset", 0)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "offset must be a non-negative integer")
		return
	}
	limit, err := historyQueryInt64(r, "limit", terminalHistoryDefaultPage)
	if err != nil || limit <= 0 || limit > terminalHistoryMaxPage {
		writeError(w, http.StatusBadRequest, "limit must be a positive integer not exceeding 262144")
		return
	}
	var requestedSnapshotEnd *int64
	if raw := r.URL.Query().Get("snapshot_end"); raw != "" {
		value, parseErr := strconv.ParseInt(raw, 10, 64)
		if parseErr != nil || value < 0 {
			writeError(w, http.StatusBadRequest, "snapshot_end must be a non-negative integer")
			return
		}
		requestedSnapshotEnd = &value
	}

	data, snapshotEnd, err := readTerminalHistoryRangeAt(project, id, offset, limit, requestedSnapshotEnd)
	if err != nil {
		switch {
		case errors.Is(err, errTerminalHistoryMissing), errors.Is(err, errTerminalHistoryDisabled):
			writeError(w, http.StatusNotFound, "no terminal history")
		case errors.Is(err, errTerminalHistoryPastEnd):
			writeError(w, http.StatusRequestedRangeNotSatisfiable, "offset is past the history snapshot")
		case errors.Is(err, errTerminalHistoryChanged):
			writeError(w, http.StatusConflict, "terminal history changed while reading snapshot")
		default:
			log.Printf("terminal %s: history read failed: %v", id, err)
			writeError(w, http.StatusInternalServerError, "failed to read terminal history")
		}
		return
	}

	nextOffset := offset + int64(len(data))
	state := "exited"
	if sess := h.terminalSessions.lookup(id); sess != nil && sess.project == project {
		state = "active"
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(terminalHistoryResponse{
		ID:          id,
		Offset:      offset,
		NextOffset:  nextOffset,
		SnapshotEnd: snapshotEnd,
		EOF:         nextOffset >= snapshotEnd,
		Data:        base64.StdEncoding.EncodeToString(data),
		State:       state,
	}); err != nil {
		log.Printf("terminal %s: failed to encode history response: %v", id, err)
	}
}

func historyQueryInt64(r *http.Request, name string, fallback int64) (int64, error) {
	value := r.URL.Query().Get(name)
	if value == "" {
		return fallback, nil
	}
	return strconv.ParseInt(value, 10, 64)
}

// resolveTerminalHistoryProject mirrors the terminal websocket trust boundary.
// Local projects must be registered roots; remote projects must be registered
// host/path pairs and use the same host:path key as live terminal sessions.
func (h *Handler) resolveTerminalHistoryProject(r *http.Request) (string, int, string) {
	host := r.URL.Query().Get("host")
	port, err := remotePortQuery(r)
	if err != nil {
		return "", http.StatusBadRequest, err.Error()
	}
	project := r.URL.Query().Get("project")
	if path := r.URL.Query().Get("project_path"); path != "" {
		project = path
	}
	if host != "" {
		if !h.remoteProjectRegistered(host, project, port) {
			return "", http.StatusForbidden, "host/project_path is not a registered remote project"
		}
		return host + ":" + project, 0, ""
	}
	// Local to this server: expand a leading ~ against THIS host's home so
	// the path matches the projects store's expanded roots. The terminal
	// endpoints are reached through the reverse proxy for a remote project,
	// whose saved path is stored verbatim as ~/...; without this the history
	// and list handlers 403. The host != "" branch above is another machine's
	// path and is deliberately left verbatim for that host to expand.
	if expanded, expandErr := projects.ExpandHome(project); expandErr == nil {
		project = expanded
	}
	if project == "" {
		project = h.workDir
	}
	if project == "" {
		project = "."
	}
	for _, root := range h.allowedProjectRoots() {
		if project == root {
			return project, 0, ""
		}
	}
	return "", http.StatusForbidden, "project is not a project registered with this server"
}

func (h *Handler) terminalAccessAllowed() bool {
	return h.terminalAuthConfigured || h.terminalLoopback
}

// terminalShellCommand starts the configured Unix shell as a login shell so
// startup files such as ~/.zprofile and ~/.bash_profile can initialize PATH.
// This is especially important for the desktop app, whose process is usually
// launched by Finder or the Dock rather than from an already-initialized shell.
func terminalShellCommand(shell string) *exec.Cmd {
	return exec.Command(shell, "-l")
}

// isProcessDone reports whether a Kill error is just "the shell already
// exited", which is the expected case when the user types `exit`.
func isProcessDone(err error) bool {
	return errors.Is(err, os.ErrProcessDone)
}

// HandleTerminalProcesses returns a live snapshot of per-terminal CPU and
// memory usage. It exists so the Processes tab can render immediately on
// mount instead of waiting up to one poll interval for the next
// terminal_processes SSE envelope. The snapshot is sampled inline without
// reusing the emitter's Percent cache, so CPU% is expected to be 0 on this
// call — callers should treat memory as the authoritative instant value and
// let the SSE stream correct CPU on the next tick.
func (h *Handler) HandleTerminalProcesses(w http.ResponseWriter, r *http.Request) {
	if !h.terminalAccessAllowed() {
		writeError(w, http.StatusForbidden, "terminal requires server authentication or a loopback bind address")
		return
	}
	entries := h.terminalProcs.snapshot()
	// Use a throwaway cache so this ad-hoc sample does not pollute the
	// emitter's long-lived Percent cache (Percent(0) needs consecutive calls
	// on the same Process handle to produce a meaningful delta).
	tmpCache := make(map[int32]*process.Process)
	touched := make(map[int32]bool)
	// Optional ?project= scoping so a per-project Processes panel does not
	// learn pids from other projects. Absent means global (backward compat for
	// callers that predate multi-project). Validation mirrors the terminal WS
	// project_path check.
	if proj := r.URL.Query().Get("project"); proj != "" {
		allowed := false
		for _, root := range h.allowedProjectRoots() {
			if proj == root {
				allowed = true
				break
			}
		}
		if !allowed {
			writeError(w, http.StatusForbidden, "project is not a project registered with this server")
			return
		}
		filtered := make(map[string]terminalProcEntry, len(entries))
		for id, e := range entries {
			if e.Project == proj {
				filtered[id] = e
			}
		}
		entries = filtered
	}
	stats := gatherProcessStats(entries, tmpCache, touched)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		log.Printf("terminal processes: failed to encode response: %v", err)
	}
}

type terminalListResponse struct {
	Terminals []terminalListEntry `json:"terminals"`
}

// HandleTerminalList returns the live, named terminal sessions for one project
// so the SPA can offer reattach when localStorage no longer knows the ids
// (cleared storage, a new machine, or a remote project whose tabs were never
// saved locally). Project resolution and the access gate mirror the history
// handler; anonymous sessions are excluded by the table.
func (h *Handler) HandleTerminalList(w http.ResponseWriter, r *http.Request) {
	if !h.terminalAccessAllowed() {
		writeError(w, http.StatusForbidden, "terminal requires server authentication or a loopback bind address")
		return
	}
	project, status, message := h.resolveTerminalHistoryProject(r)
	if status != 0 {
		writeError(w, status, message)
		return
	}
	// unpaginated: bounded by live pty count
	entries := h.terminalSessions.listForProject(project)
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(terminalListResponse{Terminals: entries}); err != nil {
		log.Printf("terminal list: failed to encode response: %v", err)
	}
}

// HandlePulseTerminals serves GET /api/pulse/terminals?limit=&offset=: the live
// terminals for the Pulse dashboard, running programs first. It has the same
// access gate as GET /api/terminal. limit defaults to 50 and is capped at 200.
func (h *Handler) HandlePulseTerminals(w http.ResponseWriter, r *http.Request) {
	if !h.terminalAccessAllowed() {
		writeError(w, http.StatusForbidden, "terminal requires server authentication or a loopback bind address")
		return
	}
	limit, offset, err := pulsePageParams(r, 50, 200)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	page, total := pulsePage(h.pulseTerminalRows(), limit, offset)
	writeJSON(w, http.StatusOK, map[string]any{
		"terminals": page,
		"total":     total,
		"limit":     limit,
		"offset":    offset,
	})
}

// remoteProjectRegistered reports whether (host, path) is a remote project
// entry in the projects store. Path is matched verbatim, as AddRemote
// stores it (no Clean — its conventions belong to the remote).
func (h *Handler) remoteProjectRegistered(host, path string, ports ...int) bool {
	if h.projects == nil || path == "" {
		return false
	}
	for _, p := range h.projects.List() {
		if p.Host != host || p.Path != path {
			continue
		}
		if len(ports) == 0 || p.RemotePort == ports[0] {
			return true
		}
	}
	return false
}

func remotePortQuery(r *http.Request) (int, error) {
	value := r.URL.Query().Get("port")
	if value == "" {
		return 0, nil
	}
	port, err := strconv.Atoi(value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("remote port must be between 1 and 65535")
	}
	return port, nil
}
