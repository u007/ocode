package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"github.com/u007/ocode/internal/browse/cdp"
	"io"
	"io/fs"
	"log"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httputil"
	"net/http/pprof"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/browse"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/reminders"
	"github.com/u007/ocode/internal/remote"
	"github.com/u007/ocode/internal/scheduler"
	"github.com/u007/ocode/internal/secretfile"
	"github.com/u007/ocode/internal/snapshot"
	"github.com/u007/ocode/internal/sysperm"
	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/tts"
	"github.com/u007/ocode/internal/version"
)

type rlEntry struct {
	failures    int
	lockedUntil time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	entries map[string]*rlEntry
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{entries: make(map[string]*rlEntry)}
}

func (rl *rateLimiter) isBlocked(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	e := rl.entries[ip]
	return e != nil && time.Now().Before(e.lockedUntil)
}

func (rl *rateLimiter) recordFailure(ip string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	e := rl.entries[ip]
	if e == nil {
		e = &rlEntry{}
		rl.entries[ip] = e
	}
	e.failures++
	if e.failures >= 5 {
		e.lockedUntil = time.Now().Add(time.Minute)
		e.failures = 0
	}
}

func (rl *rateLimiter) reset(ip string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.entries, ip)
}

type Server struct {
	addr             string
	username         string
	password         string
	rl               *rateLimiter
	artifactRL       *rateLimiter
	removeSyncHooks  []func() // unregister the config/auth save hooks on Shutdown
	mux              *http.ServeMux
	handler          *Handler
	webFS            fs.FS
	workDir          string
	scheduler        any               // optional *scheduler.Service; set via SetScheduler
	schedulerOutbox  *scheduler.Outbox // optional; set via SetScheduler
	schedulerRuns    *scheduler.RunHistory
	schedulerTargets *scheduler.Targets // optional; set via SetScheduler
	reminders        *reminders.Service // optional; set via SetReminders
	// cronScopeMu guards the per-project cron registry (cron_scope.go). It is a
	// MAP lock, never held while an engine starts or while an agent turn runs.
	cronScopeMu sync.Mutex
	cron        *cronScope
	// cronHasReminders records that a reminders engine was attached, which is
	// what makes the per-project machinery eligible to start anything at all.
	cronHasReminders bool
	frontendStats    *frontendStatsRing
	startedAt        time.Time

	// shareTokenMu guards shareToken, an OPTIONAL second credential accepted
	// alongside password. The desktop shell installs one so the link it hands
	// to another device stays valid across restarts (see
	// internal/desktop.ShareTokenStore). It is never the webview's own
	// per-launch token, so rotating it revokes outstanding share links without
	// logging the local window out. Empty means "no share token configured",
	// which is every non-desktop server.
	shareTokenMu sync.RWMutex
	shareToken   string

	// remoteMode is true when the process was launched as `ocode serve
	// --remote` (see Run). It forces loopback-only binding, requires a
	// generated API token (never the OPENCODE_SERVER_* env vars), and
	// switches checkAuth into a stricter mode that rejects the ?token=
	// query-string path: query strings reach access logs and intermediary
	// proxies, which the remote token model treats as a leak.
	remoteMode bool

	// remoteStateSlot selects serve-<slot>.json instead of serve.json (see
	// the --state-slot flag); empty is the legacy per-host state file.
	remoteStateSlot string

	// browse is the isolated browse-origin server backing the embedded
	// browser panel; browseBase is its loopback base URL as advertised to
	// the SPA by /api/browse/config. Both are set exactly once, via
	// EnableBrowse, before the server starts serving.
	browse          *browse.Server
	browseBase      string
	browseProxy     *httputil.ReverseProxy
	browseProxyLn   net.Listener
	browseProxyPort int
	browseProxyHS   *http.Server
	// tabOrigins hands out the per-tab root-mounted origins (browse_tab_origin.go).
	// Nil until StartBrowse wires it; the tab-origin endpoint answers 503 before.
	tabOrigins *tabOrigins
	// htrNotice is written at boot and then, from background goroutines owned by
	// the shared HTR daemon, for the lifetime of the server. Guarded by
	// htrNoticeMu — see SetHTRNotice.
	htrNoticeMu sync.RWMutex
	htrNotice   string

	// procSup supervises long-lived child processes owned by the server (e.g.
	// the headless Chrome backing the browser panel). Created in New, shut
	// down in Shutdown before the browse server closes so a graceful
	// Browser.close (installed as a shutdown callback) can run over a live
	// CDP pipe. Exposed via ProcessSupervisor() for the browse subsystem.
	procSup *tool.ProcessSupervisor
	tts     *tts.Supervisor

	// localTLS, when set, makes Serve accept TLS (h2) and plain HTTP on the
	// same port. Set by the desktop shell only; see localtls.go.
	localTLS *LocalCert

	// ln and httpServer are populated by Serve so Shutdown can stop accepting
	// new connections and drain in-flight ones. Guarded by shutdownMu.
	shutdownMu             sync.Mutex
	ln                     net.Listener
	httpServer             *http.Server
	browseLn               net.Listener
	browseHTTPServer       *http.Server
	tsShare                *tailscaleShare
	artifactShare          *tailscaleShare
	artifactTailscaleShare *tailscaleShare
	tsArtifactShare        *tailscaleShare
	artifactsShare         *tailscaleShare

	// shutdown is set by Shutdown, under shutdownMu, and stops registerSyncHooks
	// from re-installing the process-global hooks after teardown.
	shutdown bool
}

func New(addr, username, password string, webFS fs.FS) *Server {
	mux := http.NewServeMux()
	h := NewHandler()
	go h.StartMessagingAccounts()
	s := &Server{
		addr:                   addr,
		username:               username,
		password:               password,
		rl:                     newRateLimiter(),
		artifactRL:             h.artifactRL, // shared with Handler: gate and middleware count the same keys
		mux:                    mux,
		handler:                h,
		frontendStats:          newFrontendStatsRing(),
		webFS:                  webFS,
		workDir:                ".",
		procSup:                tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 3 * time.Second}),
		startedAt:              time.Now(),
		tsShare:                &tailscaleShare{},
		artifactShare:          newArtifactTailscaleShare(),
		artifactTailscaleShare: newArtifactTailscaleShare(),
		tsArtifactShare:        newArtifactTailscaleShare(),
		artifactsShare:         newArtifactTailscaleShare(),
	}
	h.computerSup = s.procSup
	h.procSup = s.procSup
	h.portMaps = newPortMapRegistry(s.procSup)
	h.remoteHosts = newRemoteHostRegistry(s.procSup)
	// The process-global config/auth sync hooks are installed by
	// registerSyncHooks, which Serve calls — never here. They stay registered
	// until Shutdown, so constructing a Server that never serves (every test
	// that drives a Handler directly) would otherwise leave a callback pinning
	// the dead handler in the global hook lists.
	s.tts = tts.NewSupervisor(tts.DefaultConfig(), tts.Options{Root: ttsCacheRoot(), ProcSup: s.procSup})
	// Let the config handlers report exposure state without starting one.
	h.tailscaleShareSnapshot = s.tsShare.status
	h.artifactTailscaleShareSnapshot = s.artifactShare.status
	h.SetTerminalAccessPolicy(username != "" || password != "", isLoopbackBind(addr))
	h.SetMobileOriginsProvider(s.mobileOrigins)
	s.registerRoutes()
	// Sweep an earlier process's orphaned Upstash boxes now, when the journal has rows.
	h.resumeBoxSweepIfJournaled()
	// Delete boxes a crashed earlier process created but never journaled. Off the
	// serve path: it lists each account over the network.
	h.startBoxReconcile()
	return s
}

// registerSyncHooks installs the process-global callbacks that propagate local
// config/credential changes to already-connected remote hosts (SSH/WSL) without
// a reconnect. Best-effort, and installed exactly once per Server.
//
// It runs from Serve, NOT from New. The hooks are process-global and live until
// Shutdown, so registering them at construction left a callback pinning the
// handler in config.OnConfigSaved / auth.OnCredentialsSaved for every Server
// that was built and never served — which is what every test that drives a
// Handler directly does. Guarded by shutdownMu so a Serve racing a Shutdown
// cannot leave the slice half-written.
//
// After Shutdown has run, this is a no-op: Shutdown already removed the hooks,
// and a Serve that starts afterwards must not re-pin the dead handler with
// nothing left to remove it.
func (s *Server) registerSyncHooks() {
	s.shutdownMu.Lock()
	defer s.shutdownMu.Unlock()
	if s.shutdown || len(s.removeSyncHooks) > 0 {
		return
	}
	h := s.handler
	s.removeSyncHooks = []func(){
		config.OnConfigSaved.Add(func() { h.SyncConnectedRemoteHosts() }),
		auth.OnCredentialsSaved.Add(func() { h.SyncConnectedRemoteHosts() }),
	}
}

// ttsCacheRoot is the data dir that holds models/tts. An unresolvable data
// dir is logged and leaves local engines unavailable (Root == "").
func ttsCacheRoot() string {
	dir, err := paths.OcodeGlobalDataDir()
	if err != nil {
		log.Printf("tts: resolve data dir: %v (local speech engines unavailable)", err)
		return ""
	}
	return dir
}

// ProcessSupervisor returns the server's process supervisor, used by the browse
// subsystem to supervise long-lived child processes (e.g. headless Chrome).
func (s *Server) ProcessSupervisor() *tool.ProcessSupervisor {
	return s.procSup
}

// SetHTRNotice stores a startup failure for the browser UI. The notice is
// intentionally persistent for the lifetime of this server so a later browser
// panel mount cannot hide a best-effort HTR failure.
//
// It is now also written from a background goroutine — the shared daemon's
// readiness verifier, and its death watcher, both outlive the StartBrowse call
// that installed them (see cdp.SetStatusFunc) — so the field needs a lock. An
// empty notice CLEARS it: a dead daemon must leave the Settings row reading
// Stopped rather than a stale claim from boot, and nothing healthy-looking is
// written in its place.
func (s *Server) SetHTRNotice(notice string) {
	s.htrNoticeMu.Lock()
	s.htrNotice = notice
	s.htrNoticeMu.Unlock()
}

// HTRNotice reads the cached daemon notice. Callers are HTTP handlers, so this
// must not block on anything but this lock.
func (s *Server) HTRNotice() string {
	s.htrNoticeMu.RLock()
	defer s.htrNoticeMu.RUnlock()
	return s.htrNotice
}

func isLoopbackBind(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) registerRoutes() {
	// Unauthenticated only in --remote mode: lets a --remote server's reuse
	// check (internal/remote's serverHealthy) probe liveness, via a curl
	// command executed directly on the remote host, before any tunnel or
	// token has been established — that probe can't send an Authorization
	// header (see healthProbeCmd's doc). Every other server requires the
	// same auth as any other route.
	s.mux.HandleFunc("GET /api/health", s.healthMiddleware(s.handleHealth))

	// Messaging (WhatsApp/Telegram) connector management.
	s.mux.HandleFunc("/api/messaging/accounts", s.authMiddleware(s.handler.handleMessagingAccounts))
	s.mux.HandleFunc("/api/messaging/accounts/", s.authMiddleware(s.handler.handleMessagingAccountAction))
	s.mux.HandleFunc("GET /api/messaging/accounts/{id}/qr", s.authMiddleware(s.handler.handleMessagingAccountQR))
	s.mux.HandleFunc("POST /api/messaging/accounts/{id}/test", s.authMiddleware(s.handler.handleMessagingAccountTest))
	s.mux.HandleFunc("GET /api/messaging/chats", s.authMiddleware(s.handler.handleMessagingChats))
	s.mux.HandleFunc("GET /api/messaging/messages", s.authMiddleware(s.handler.handleMessagingMessages))
	s.mux.HandleFunc("GET /api/messaging/search", s.authMiddleware(s.handler.handleMessagingSearch))
	s.mux.HandleFunc("POST /api/messaging/send", s.authMiddleware(s.handler.handleMessagingSend))
	s.mux.HandleFunc("POST /api/messaging/sync", s.authMiddleware(s.handler.handleMessagingSync))
	// Facebook Messenger webhook (unauthenticated; verified via hub.verify_token).
	s.mux.HandleFunc("/api/messaging/messenger/webhook", s.handler.handleMessengerWebhook)
	// Cloud storage connectors (Phase 1: framework + Google Drive read-only).
	s.mux.HandleFunc("/api/cloud/connectors", s.authMiddleware(s.handler.handleCloudConnectors))
	s.mux.HandleFunc("GET /api/cloud/browse", s.authMiddleware(s.handler.handleCloudConnectBrowse))
	s.mux.HandleFunc("GET /api/cloud/read", s.authMiddleware(s.handler.handleCloudConnectRead))
	s.mux.HandleFunc("GET /api/cloud/metadata", s.authMiddleware(s.handler.handleCloudConnectMetadata))
	s.mux.HandleFunc("POST /api/cloud/write", s.authMiddleware(s.handler.handleCloudConnectWrite))
	s.mux.HandleFunc("POST /api/cloud/upload", s.authMiddleware(s.handler.handleCloudConnectUpload))
	s.mux.HandleFunc("DELETE /api/cloud/delete", s.authMiddleware(s.handler.handleCloudConnectDelete))
	s.mux.HandleFunc("POST /api/cloud/oauth/start", s.authMiddleware(s.handler.handleCloudConnectOAuthStart))
	s.mux.HandleFunc("GET /api/cloud/oauth/callback", s.authMiddleware(s.handler.handleCloudConnectOAuthCallback))
	// Central cloud connectors via kakiit. Every route takes a validated
	// ?project= root; ?host= binds remote projects to the owning host's server.
	s.mux.HandleFunc("PUT /api/cloud/oauth/kakiit/callback/register", s.authMiddleware(s.handler.handleKakiitCallbackRegister))
	s.mux.HandleFunc("POST /api/cloud/oauth/kakiit/start", s.authMiddleware(s.handler.handleKakiitStart))
	// The provider redirects here from kakiit's popup with a one-time code; the
	// handler validates client_state and its in-memory flow, so no interactive
	// credentials are available or needed.
	s.mux.HandleFunc("/api/cloud/oauth/kakiit/return", s.handler.handleKakiitReturn)
	s.mux.HandleFunc("GET /api/cloud/connections", s.authMiddleware(s.handler.handleKakiitConnections))
	s.mux.HandleFunc("POST /api/cloud/token/refresh", s.authMiddleware(s.handler.handleKakiitTokenRefresh))
	s.mux.HandleFunc("DELETE /api/cloud/oauth/kakiit/disconnect", s.authMiddleware(s.handler.handleKakiitDisconnect))
	s.mux.HandleFunc("POST /api/browse/tab-origin", s.authMiddleware(s.handleBrowseTabOrigin))
	s.mux.HandleFunc("POST /api/chat", s.authMiddleware(s.handleChat))
	s.mux.HandleFunc("GET /api/chat/stream", s.authMiddleware(s.handleChatStream))
	s.mux.HandleFunc("GET /api/chat/messages", s.authMiddleware(s.handleSessionMessages))
	// Unified tagged event bus (Part 02). The single SSE stream that replaces
	// the chat mirror, logs SSE, and per-session agent-runs SSE (those stay
	// functional until Part 06 removes them).
	s.mux.HandleFunc("GET /api/events", s.authMiddleware(s.handleEvents))
	s.mux.HandleFunc("GET /api/sessions", s.authMiddleware(s.handleListSessions))
	s.mux.HandleFunc("GET /api/sessions/{id}", s.authMiddleware(s.handleGetSession))
	s.mux.HandleFunc("GET /api/sessions/{id}/state", s.authMiddleware(s.handleSessionState))
	s.mux.HandleFunc("GET /api/sessions/{id}/status", s.authMiddleware(s.handleSessionStatus))
	s.mux.HandleFunc("GET /api/sessions/{id}/comm-status", s.authMiddleware(s.handleSessionCommStatus))
	s.mux.HandleFunc("POST /api/sessions/{id}/queue", s.authMiddleware(s.handleSessionQueue))
	s.mux.HandleFunc("GET /api/sessions/{id}/search", s.authMiddleware(s.handleSearchSession))
	// Backs the web/desktop alt+up/alt+down jump between the user's own
	// messages; see handler_session_user_messages.go.
	s.mux.HandleFunc("GET /api/sessions/{id}/user-messages", s.authMiddleware(s.handleListSessionUserMessages))
	// Pulse: the cross-project live-sessions dashboard. Lives next to the
	// session routes because every row is a session; it is a global view
	// (no project_path filter) by design, which is the whole point.
	s.mux.HandleFunc("GET /api/pulse", s.authMiddleware(s.handlePulse))
	// The Pulse assistant: one global chat session bound to the dashboard.
	// Messages and streaming use the ordinary /api/sessions/{id}/... routes.
	s.mux.HandleFunc("GET /api/pulse/assistant", s.authMiddleware(s.handlePulseAssistant))
	s.mux.HandleFunc("PUT /api/pulse/assistant", s.authMiddleware(s.handleSelectPulseChat))
	s.mux.HandleFunc("POST /api/pulse/assistant/new", s.authMiddleware(s.handleNewPulseChat))
	s.mux.HandleFunc("GET /api/pulse/assistant/chats", s.authMiddleware(s.handleListPulseChats))
	s.mux.HandleFunc("GET /api/config/pulse-model", s.authMiddleware(s.handleGetPulseModel))
	s.mux.HandleFunc("PUT /api/config/pulse-model", s.authMiddleware(s.handleSetPulseModel))
	s.mux.HandleFunc("GET /api/config/pulse-activation-model", s.authMiddleware(s.handler.HandleGetPulseActivationModel))
	s.mux.HandleFunc("PUT /api/config/pulse-activation-model", s.authMiddleware(s.handler.HandleSetPulseActivationModel))
	s.mux.HandleFunc("GET /api/config/pulse-system-prompt", s.authMiddleware(s.handleGetPulseSystemPrompt))
	s.mux.HandleFunc("PUT /api/config/pulse-system-prompt", s.authMiddleware(s.handleSetPulseSystemPrompt))
	s.mux.HandleFunc("GET /api/config/prompts", s.authMiddleware(s.handler.HandleListPromptOverrides))
	s.mux.HandleFunc("PUT /api/config/prompts/{key}", s.authMiddleware(s.handler.HandleSetPromptOverride))
	s.mux.HandleFunc("GET /api/config/pulse-auto-receive", s.authMiddleware(s.handler.HandleGetPulseAutoReceive))
	s.mux.HandleFunc("PUT /api/config/pulse-auto-receive", s.authMiddleware(s.handler.HandleSetPulseAutoReceive))
	s.mux.HandleFunc("GET /api/config/pulse-auto-gap-ms", s.authMiddleware(s.handler.HandleGetPulseAutoGapMs))
	s.mux.HandleFunc("PUT /api/config/pulse-auto-gap-ms", s.authMiddleware(s.handler.HandleSetPulseAutoGapMs))
	s.mux.HandleFunc("GET /api/config/pulse-auto-compact", s.authMiddleware(s.handler.HandleGetPulseAutoCompact))
	s.mux.HandleFunc("PUT /api/config/pulse-auto-compact", s.authMiddleware(s.handler.HandleSetPulseAutoCompact))
	s.mux.HandleFunc("GET /api/config/pulse-compact-thresholds", s.authMiddleware(s.handler.HandleGetPulseCompactThresholds))
	s.mux.HandleFunc("PUT /api/config/pulse-compact-thresholds", s.authMiddleware(s.handler.HandleSetPulseCompactThresholds))
	s.mux.HandleFunc("PUT /api/sessions/{id}/model", s.authMiddleware(s.handleSetSessionModel))
	s.mux.HandleFunc("DELETE /api/sessions/{id}/model", s.authMiddleware(s.handleClearSessionModel))
	s.mux.HandleFunc("PUT /api/sessions/{id}/cwd", s.authMiddleware(s.handleSetSessionCwd))
	s.mux.HandleFunc("PUT /api/sessions/{id}/viewer", s.authMiddleware(s.handlePutSessionViewer))
	s.mux.HandleFunc("DELETE /api/sessions/{id}/viewer", s.authMiddleware(s.handleDeleteSessionViewer))
	s.mux.HandleFunc("PUT /api/editor-tabs", s.authMiddleware(s.handler.HandlePutEditorTabs))
	s.mux.HandleFunc("PUT /api/sessions/{id}/thinking-budget", s.authMiddleware(s.handleSetSessionThinkingBudget))
	s.mux.HandleFunc("DELETE /api/sessions/{id}/thinking-budget", s.authMiddleware(s.handleClearSessionThinkingBudget))
	s.mux.HandleFunc("GET /api/sessions/{id}/todo", s.authMiddleware(s.handleGetSessionTodo))
	s.mux.HandleFunc("GET /api/sessions/{id}/goal", s.authMiddleware(s.handleGetSessionGoal))
	s.mux.HandleFunc("PUT /api/sessions/{id}/goal", s.authMiddleware(s.handleSetSessionGoal))
	s.mux.HandleFunc("DELETE /api/sessions/{id}/goal", s.authMiddleware(s.handleClearSessionGoal))
	s.mux.HandleFunc("POST /api/sessions/{id}/message", s.authMiddleware(s.handleSendMessage))
	s.mux.HandleFunc("POST /api/sessions/{id}/rewinds", s.authMiddleware(s.handler.HandlePreparePendingRewind))
	s.mux.HandleFunc("GET /api/sessions/{id}/rewinds/{token}", s.authMiddleware(s.handler.HandlePendingRewindStatus))
	s.mux.HandleFunc("DELETE /api/sessions/{id}/rewinds/{token}", s.authMiddleware(s.handler.HandleCancelPendingRewind))
	s.mux.HandleFunc("GET /api/models", s.authMiddleware(s.handleListModels))
	// Model favorites toggle (web/desktop parity with the TUI's ctrl+f). The
	// model id rides in the JSON body because "provider/model" ids contain "/".
	s.mux.HandleFunc("PUT /api/models/favorite", s.authMiddleware(s.handler.HandleAddFavoriteModel))
	s.mux.HandleFunc("DELETE /api/models/favorite", s.authMiddleware(s.handler.HandleRemoveFavoriteModel))
	// Remove a model from the Recently Used list (web/desktop context menu).
	s.mux.HandleFunc("DELETE /api/models/recent", s.authMiddleware(s.handler.HandleRemoveRecentModel))
	// Password vault. Unlock state is per client-supplied "surface" (granted on
	// init/unlock, dropped by a surface-scoped lock, or by handleBrowseRevoke
	// when a browse panel closes). Vault request bodies are never logged.
	s.mux.HandleFunc("GET /api/vault/status", s.authMiddleware(s.handler.HandleVaultStatus))
	s.mux.HandleFunc("POST /api/vault/init", s.authMiddleware(s.handler.HandleVaultInit))
	s.mux.HandleFunc("POST /api/vault/unlock", s.authMiddleware(s.handler.HandleVaultUnlock))
	s.mux.HandleFunc("POST /api/vault/lock", s.authMiddleware(s.handler.HandleVaultLock))
	s.mux.HandleFunc("GET /api/vault/items", s.authMiddleware(s.handler.HandleVaultList))
	s.mux.HandleFunc("GET /api/vault/items/{id}/reveal", s.authMiddleware(s.handler.HandleVaultReveal))
	s.mux.HandleFunc("POST /api/vault/items", s.authMiddleware(s.handler.HandleVaultCreate))
	s.mux.HandleFunc("PUT /api/vault/items/{id}", s.authMiddleware(s.handler.HandleVaultUpdate))
	s.mux.HandleFunc("DELETE /api/vault/items/{id}", s.authMiddleware(s.handler.HandleVaultDelete))
	s.mux.HandleFunc("POST /api/vault/match", s.authMiddleware(s.handler.HandleVaultMatch))
	s.mux.HandleFunc("POST /api/vault/change-master", s.authMiddleware(s.handler.HandleVaultChangeMaster))
	s.mux.HandleFunc("POST /api/vault/generate", s.authMiddleware(s.handler.HandleVaultGenerate))
	s.mux.HandleFunc("GET /api/agents/runs", s.authMiddleware(s.handleListRuns))
	s.mux.HandleFunc("GET /api/agents/runs/stream", s.authMiddleware(s.handleRunsStream))
	s.mux.HandleFunc("GET /api/changes", s.authMiddleware(s.handleListChanges))
	// UML tab AST index: 200 when fresh, 202 + poll otherwise (never parked).
	s.mux.HandleFunc("GET /api/uml", s.authMiddleware(s.handler.HandleUml))
	s.mux.HandleFunc("GET /api/uml/status", s.authMiddleware(s.handler.HandleUmlStatus))
	s.mux.HandleFunc("GET /api/changes/diff", s.authMiddleware(s.handleChangesDiff))
	s.mux.HandleFunc("POST /api/changes/undo-file", s.authMiddleware(s.handleUndoChangeFile))
	s.mux.HandleFunc("POST /api/changes/undo-block", s.authMiddleware(s.handleUndoChangeBlock))
	s.mux.HandleFunc("GET /api/git/status", s.authMiddleware(s.handleGitStatus))
	s.mux.HandleFunc("GET /api/git/diff", s.authMiddleware(s.handleGitDiff))
	s.mux.HandleFunc("GET /api/git/workspace", s.authMiddleware(s.handler.HandleGitWorkspace))
	s.mux.HandleFunc("GET /api/git/branches", s.authMiddleware(s.handler.HandleGitBranches))
	s.mux.HandleFunc("GET /api/git/log", s.authMiddleware(s.handler.HandleGitLog))
	s.mux.HandleFunc("GET /api/git/show", s.authMiddleware(s.handler.HandleGitShow))
	s.mux.HandleFunc("GET /api/git/turn-active", s.authMiddleware(s.handler.HandleGitTurnActive))
	s.mux.HandleFunc("POST /api/git/hunk", s.authMiddleware(s.handler.HandleGitHunk))
	s.mux.HandleFunc("POST /api/git/stage", s.authMiddleware(s.handler.HandleGitStage))
	s.mux.HandleFunc("POST /api/git/unstage", s.authMiddleware(s.handler.HandleGitUnstage))
	s.mux.HandleFunc("POST /api/git/discard", s.authMiddleware(s.handler.HandleGitDiscard))
	s.mux.HandleFunc("POST /api/git/ignore", s.authMiddleware(s.handler.HandleGitIgnore))
	s.mux.HandleFunc("POST /api/git/conflict/resolve", s.authMiddleware(s.handler.HandleGitResolveConflict))
	s.mux.HandleFunc("GET /api/git/conflict/chunks", s.authMiddleware(s.handler.HandleGitConflictChunks))
	s.mux.HandleFunc("POST /api/git/conflict/chunks", s.authMiddleware(s.handler.HandleGitResolveConflictChunk))
	s.mux.HandleFunc("POST /api/git/operation", s.authMiddleware(s.handler.HandleGitOperation))
	s.mux.HandleFunc("POST /api/git/ref-action", s.authMiddleware(s.handler.HandleGitRefAction))
	s.mux.HandleFunc("POST /api/git/squash", s.authMiddleware(s.handler.HandleGitSquash))
	s.mux.HandleFunc("POST /api/git/stash", s.authMiddleware(s.handler.HandleGitStash))
	s.mux.HandleFunc("GET /api/git/stash/list", s.authMiddleware(s.handler.HandleGitStashList))
	s.mux.HandleFunc("GET /api/git/stash/show", s.authMiddleware(s.handler.HandleGitStashShow))
	s.mux.HandleFunc("POST /api/git/stash/apply", s.authMiddleware(s.handler.HandleGitStashApply))
	s.mux.HandleFunc("POST /api/git/stash/drop", s.authMiddleware(s.handler.HandleGitStashDrop))
	s.mux.HandleFunc("GET /api/git/worktrees", s.authMiddleware(s.handler.HandleGitWorktreeList))
	s.mux.HandleFunc("POST /api/git/worktree", s.authMiddleware(s.handler.HandleGitWorktreeCreate))
	s.mux.HandleFunc("POST /api/git/worktree/remove", s.authMiddleware(s.handler.HandleGitWorktreeRemove))
	s.mux.HandleFunc("POST /api/git/commit", s.authMiddleware(s.handler.HandleGitCommit))
	s.mux.HandleFunc("POST /api/git/commit-message", s.authMiddleware(s.handler.HandleGitCommitMessage))
	s.mux.HandleFunc("POST /api/git/fetch", s.authMiddleware(s.handler.HandleGitFetch))
	s.mux.HandleFunc("POST /api/git/pull", s.authMiddleware(s.handler.HandleGitPull))
	s.mux.HandleFunc("POST /api/git/push", s.authMiddleware(s.handler.HandleGitPush))
	s.mux.HandleFunc("POST /api/git/reset-remote", s.authMiddleware(s.handler.HandleGitResetRemote))
	s.mux.HandleFunc("GET /api/theme", s.authMiddleware(s.handleGetTheme))
	s.mux.HandleFunc("GET /api/themes", s.authMiddleware(s.handleListThemes))
	// Appearance: VS Code colour/icon themes discovered in the local editor
	// installs. LOCAL ONLY — no ?host= and no remote-proxy entry, because
	// appearance is a property of the machine running this SPA (spec §12).
	s.mux.HandleFunc("GET /api/appearance/themes", s.authMiddleware(s.handler.HandleAppearanceThemes))
	s.mux.HandleFunc("GET /api/appearance/theme/{id...}", s.authMiddleware(s.handler.HandleAppearanceTheme))
	s.mux.HandleFunc("GET /api/appearance/settings", s.authMiddleware(s.handler.HandleGetAppearanceSettings))
	s.mux.HandleFunc("PUT /api/appearance/settings", s.authMiddleware(s.handler.HandleSetAppearanceSettings))

	// Models view (handler_localhub.go). App-wide: acts on this machine only,
	// with no project, session or ?host= scope.
	s.mux.HandleFunc("GET /api/local/catalog", s.authMiddleware(s.handler.handleLocalCatalog))
	s.mux.HandleFunc("GET /api/local/catalog/files", s.authMiddleware(s.handler.handleLocalCatalogFiles))
	s.mux.HandleFunc("GET /api/local/catalog/card", s.authMiddleware(s.handler.handleLocalCatalogCard))
	s.mux.HandleFunc("GET /api/local/catalog/arch", s.authMiddleware(s.handler.handleLocalCatalogArch))
	s.mux.HandleFunc("POST /api/local/downloads", s.authMiddleware(s.handler.handleLocalDownloadStart))
	s.mux.HandleFunc("GET /api/local/downloads", s.authMiddleware(s.handler.handleLocalDownloadList))
	s.mux.HandleFunc("DELETE /api/local/downloads/{id}", s.authMiddleware(s.handler.handleLocalDownloadCancel))
	s.mux.HandleFunc("GET /api/local/models", s.authMiddleware(s.handler.handleLocalModelsList))
	s.mux.HandleFunc("POST /api/local/models/start", s.authMiddleware(s.handler.handleLocalModelStart))
	s.mux.HandleFunc("POST /api/local/models/stop", s.authMiddleware(s.handler.handleLocalModelStop))
	s.mux.HandleFunc("POST /api/local/models/remove", s.authMiddleware(s.handler.handleLocalModelRemove))
	s.mux.HandleFunc("POST /api/local/models/reveal", s.authMiddleware(s.handler.handleLocalModelReveal))

	// Local compatible-API gateway settings (local_gateway.go). The gateway
	// itself is a separate loopback listener and is not on this mux.
	s.mux.HandleFunc("GET /api/local/server", s.authMiddleware(s.handler.handleLocalServerGet))
	s.mux.HandleFunc("PUT /api/local/server", s.authMiddleware(s.handler.handleLocalServerPut))
	s.mux.HandleFunc("POST /api/local/server/key", s.authMiddleware(s.handler.handleLocalServerKeyCreate))
	s.mux.HandleFunc("DELETE /api/local/server/key", s.authMiddleware(s.handler.handleLocalServerKeyDelete))
	// CLI-utility detection/install (the web/desktop `/tools` command). Install
	// is async: POST starts a job and the client polls its status.
	s.mux.HandleFunc("GET /api/cli-tools", s.authMiddleware(s.handler.HandleListCliTools))
	s.mux.HandleFunc("POST /api/cli-tools/install", s.authMiddleware(s.handler.HandleStartCliToolsInstall))
	s.mux.HandleFunc("GET /api/cli-tools/install/{id}", s.authMiddleware(s.handler.HandleGetCliToolsInstallStatus))
	s.mux.HandleFunc("GET /api/files/tree", s.authMiddleware(s.handleFileTree))
	s.mux.HandleFunc("GET /api/files/search", s.authMiddleware(s.handleFileSearch))
	s.mux.HandleFunc("GET /api/files/search/stream", s.authMiddleware(s.handleFileSearchStream))
	s.mux.HandleFunc("GET /api/files/content", s.authMiddleware(s.handleFileContent))
	s.mux.HandleFunc("GET /api/files/raw", s.mediaAuthMiddleware(s.handleFileRaw))
	s.mux.HandleFunc("GET /api/files/access", s.authMiddleware(s.handleFileAccess))
	s.mux.HandleFunc("GET /api/files/stat", s.authMiddleware(s.handler.HandleFileStat))
	s.mux.HandleFunc("POST /api/files/media-token", s.authMiddleware(s.handleMediaToken))
	s.mux.HandleFunc("PUT /api/files/content", s.authMiddleware(s.handleSaveFileContent))
	s.mux.HandleFunc("PUT /api/files/raw", s.authMiddleware(s.handleSaveFileRaw))
	// Editor grants: directories OUTSIDE any project root the user explicitly
	// opened the file editor/preview at. Editor-only — these never reach the
	// agent's permission scope (see internal/server/handler_file_grants.go).
	s.mux.HandleFunc("POST /api/files/grant", s.authMiddleware(s.handleGrantFilePath))
	s.mux.HandleFunc("DELETE /api/files/grant", s.authMiddleware(s.handleRevokeFilePath))
	s.mux.HandleFunc("GET /api/files/grants", s.authMiddleware(s.handleListFileGrants))
	// SQLite browser: browse, row CRUD, confirmed SQL writes and guided DDL.
	// User-initiated like file save, so authMiddleware — not the agent
	// permission gate. Remote projects reach these through the
	// /api/remote/{host}/ catch-all proxy.
	s.mux.HandleFunc("GET /api/db/info", s.authMiddleware(s.handler.HandleDBInfo))
	s.mux.HandleFunc("GET /api/db/table", s.authMiddleware(s.handler.HandleDBTable))
	s.mux.HandleFunc("POST /api/db/query", s.authMiddleware(s.handler.HandleDBQuery))
	s.mux.HandleFunc("POST /api/db/row", s.authMiddleware(s.handler.HandleDBRow))
	s.mux.HandleFunc("GET /api/db/fk-options", s.authMiddleware(s.handler.HandleDBFKOptions))
	s.mux.HandleFunc("POST /api/db/schema", s.authMiddleware(s.handler.HandleDBSchema))
	s.mux.HandleFunc("POST /api/db/maintenance", s.authMiddleware(s.handler.HandleDBMaintenance))
	// BLOB cell upload/download. GET streams a value the grid only previews;
	// POST replaces one cell from a raw body. Same auth wrapper as the rest of
	// the user-initiated DB surface.
	s.mux.HandleFunc("GET /api/db/blob", s.authMiddleware(s.handler.HandleDBBlob))
	s.mux.HandleFunc("POST /api/db/blob", s.authMiddleware(s.handler.HandleDBBlob))
	// Postgres connector: saved connections (encrypted in ocodeconfig.json),
	// master-password unlock per surface, then read-only tables and queries.
	s.mux.HandleFunc("GET /api/dbconnect/connections", s.authMiddleware(s.handler.HandleDBConnectList))
	s.mux.HandleFunc("POST /api/dbconnect/connections", s.authMiddleware(s.handler.HandleDBConnectAdd))
	s.mux.HandleFunc("GET /api/dbconnect/env-files", s.authMiddleware(s.handler.HandleDBConnectEnvFiles))
	s.mux.HandleFunc("DELETE /api/dbconnect/connections/{name}", s.authMiddleware(s.handler.HandleDBConnectRemove))
	s.mux.HandleFunc("PUT /api/dbconnect/connections/{name}", s.authMiddleware(s.handler.HandleDBConnectUpdate))
	s.mux.HandleFunc("POST /api/dbconnect/test", s.authMiddleware(s.handler.HandleDBConnectTest))
	s.mux.HandleFunc("POST /api/dbconnect/unlock", s.authMiddleware(s.handler.HandleDBConnectUnlock))
	s.mux.HandleFunc("POST /api/dbconnect/lock", s.authMiddleware(s.handler.HandleDBConnectLock))
	s.mux.HandleFunc("GET /api/dbconnect/tables", s.authMiddleware(s.handler.HandleDBConnectTables))
	s.mux.HandleFunc("POST /api/dbconnect/query", s.authMiddleware(s.handler.HandleDBConnectQuery))
	s.mux.HandleFunc("GET /api/dbconnect/rows", s.authMiddleware(s.handler.HandleDBConnectRows))
	s.mux.HandleFunc("POST /api/dbconnect/row", s.authMiddleware(s.handler.HandleDBConnectRow))
	s.mux.HandleFunc("POST /api/files/open", s.authMiddleware(s.handleOpenFile))
	s.mux.HandleFunc("POST /api/fs/copy", s.authMiddleware(s.handler.HandleFSCopy))
	s.mux.HandleFunc("POST /api/fs/move", s.authMiddleware(s.handler.HandleFSMove))
	s.mux.HandleFunc("POST /api/fs/delete", s.authMiddleware(s.handler.HandleFSDelete))
	s.mux.HandleFunc("POST /api/fs/rename", s.authMiddleware(s.handler.HandleFSRename))
	s.mux.HandleFunc("POST /api/fs/new-file", s.authMiddleware(s.handler.HandleFSNewFile))
	s.mux.HandleFunc("POST /api/fs/new-folder", s.authMiddleware(s.handler.HandleFSNewFolder))
	s.mux.HandleFunc("POST /api/fs/duplicate", s.authMiddleware(s.handler.HandleFSDuplicate))
	s.mux.HandleFunc("POST /api/fs/upload", s.authMiddleware(s.handler.HandleFSUpload))
	s.mux.HandleFunc("GET /api/fs/download", s.authMiddleware(s.handler.HandleFSDownload))
	s.mux.HandleFunc("GET /api/fs/archive", s.authMiddleware(s.handler.HandleFSArchive))
	s.mux.HandleFunc("POST /api/fs/compress", s.authMiddleware(s.handler.HandleFSCompress))
	s.mux.HandleFunc("POST /api/secret/init", s.authMiddleware(s.handleSecretInit))
	s.mux.HandleFunc("GET /api/secret/scan", s.authMiddleware(s.handleSecretScan))
	s.mux.HandleFunc("POST /api/secret/encrypt", s.authMiddleware(s.handleSecretEncrypt))
	s.mux.HandleFunc("POST /api/secret/decrypt", s.authMiddleware(s.handleSecretDecrypt))
	s.mux.HandleFunc("POST /api/secret/rekey", s.authMiddleware(s.handleSecretRekey))
	s.mux.HandleFunc("POST /api/secret/cancel", s.authMiddleware(s.handleSecretCancel))

	// TUI status (consolidated snapshot for the web UI status bar)
	s.mux.HandleFunc("GET /api/tui-status", s.authMiddleware(s.handleGetTUIStatus))
	s.mux.HandleFunc("GET /api/paths", s.authMiddleware(s.handleGetPathsInfo))
	s.mux.HandleFunc("GET /api/memory/status", s.authMiddleware(s.handleGetMemoryStatus))
	s.mux.HandleFunc("GET /api/docs/status", s.authMiddleware(s.handleDocsStatus))
	s.mux.HandleFunc("POST /api/docs/init", s.authMiddleware(s.handleDocsInit))
	s.mux.HandleFunc("POST /api/docs/update", s.authMiddleware(s.handleDocsUpdate))
	s.mux.HandleFunc("POST /api/docs/cleanup", s.authMiddleware(s.handleDocsCleanup))
	s.mux.HandleFunc("POST /api/auth/connect", s.authMiddleware(s.handleConnectProvider))
	s.mux.HandleFunc("GET /api/spending", s.authMiddleware(s.handleGetSpending))
	s.mux.HandleFunc("GET /api/lsp/statuses", s.authMiddleware(s.handleGetLSPStatuses))
	s.mux.HandleFunc("GET /api/files/modified", s.authMiddleware(s.handleGetModifiedFiles))
	s.mux.HandleFunc("POST /api/debug/frontend-stats", s.authMiddleware(s.handlePostFrontendStats))
	s.mux.HandleFunc("GET /api/debug/frontend-stats", s.authMiddleware(s.handleGetFrontendStats))
	s.mux.HandleFunc("POST /api/debug/frontend-stall", s.authMiddleware(s.handlePostFrontendStall))

	// Session operations
	s.mux.HandleFunc("POST /api/sessions/{id}/compact", s.authMiddleware(s.handleCompactSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/compact/cancel", s.authMiddleware(s.handleCancelCompaction))
	s.mux.HandleFunc("GET /api/sessions/{id}/recap", s.authMiddleware(s.handleRecapSession))
	s.mux.HandleFunc("GET /api/sessions/{id}/export", s.authMiddleware(s.handleExportSession))
	s.mux.HandleFunc("GET /api/sessions/{id}/export-claude", s.authMiddleware(s.handleExportClaudeSession))
	s.mux.HandleFunc("GET /api/sessions/{id}/share", s.authMiddleware(s.handleShareSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/btw", s.authMiddleware(s.handleBtw))
	s.mux.HandleFunc("DELETE /api/sessions/{id}/btw", s.authMiddleware(s.handleBtwCancel))
	s.mux.HandleFunc("PUT /api/sessions/{id}/title", s.authMiddleware(s.handleSetSessionTitle))
	s.mux.HandleFunc("POST /api/sessions/{id}/title/generate", s.authMiddleware(s.handleGenerateSessionTitle))
	s.mux.HandleFunc("POST /api/sessions/{id}/speech-summary", s.authMiddleware(s.handleSessionSpeechSummary))
	// Ask-dialog "Explain this tool call": a Markdown digest of a PENDING
	// tool call's parameters. Not a judge — it cannot approve or deny anything.
	s.mux.HandleFunc("POST /api/sessions/{id}/tool-call-digest", s.authMiddleware(s.handleToolCallDigest))
	// MCP Apps widgets: the view's HTML (read-only) and tool calls the view
	// makes on the same MCP server. See handler_mcp_app.go.
	s.mux.HandleFunc("GET /api/sessions/{id}/mcp-app/resource", s.authMiddleware(s.handleMCPAppResource))
	s.mux.HandleFunc("POST /api/sessions/{id}/mcp-app/tools/call", s.authMiddleware(s.handleMCPAppToolCall))
	s.mux.HandleFunc("GET /api/sessions/{id}/context", s.authMiddleware(s.handleSessionContext))
	s.mux.HandleFunc("GET /api/sessions/{id}/discovery", s.authMiddleware(s.handleSessionDiscovery))
	s.mux.HandleFunc("POST /api/sessions/{id}/truncate", s.authMiddleware(s.handler.HandleTruncateSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/reset-id", s.authMiddleware(s.handleResetSessionID))
	s.mux.HandleFunc("POST /api/sessions/{id}/cancel", s.authMiddleware(s.handleCancelSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/retry", s.authMiddleware(s.handleRetrySession))
	s.mux.HandleFunc("POST /api/sessions/{id}/close", s.authMiddleware(s.handleCloseSession))
	s.mux.HandleFunc("POST /api/sessions/{id}/peer-resume", s.authMiddleware(s.handleSessionPeerResume))
	s.mux.HandleFunc("POST /api/sessions/{id}/peer-pause", s.authMiddleware(s.handleSessionPeerPause))
	// Remote project proxy: /api/remote/{host}/api/{rest...} matches all
	// methods and proxies to the remote server. ServeMux matches this more
	// specific pattern ahead of the generic /api/ handlers by specificity,
	// not registration order.
	s.mux.HandleFunc("/api/remote/{host}/api/{rest...}", s.authMiddleware(s.handleRemoteAPI))
	// Remote host lifecycle (local server, never proxied): status reports what
	// the registry knows without connecting; connect brings the host up;
	// restart kills and restarts the host's server. Registered next to the
	// proxy; their literal {host}/status paths never collide with the
	// {host}/api/{rest...} catch-all.
	s.mux.HandleFunc("GET /api/remote/{host}/status", s.authMiddleware(s.handler.HandleRemoteStatus))
	s.mux.HandleFunc("POST /api/remote/{host}/connect", s.authMiddleware(s.handler.HandleRemoteConnect))
	s.mux.HandleFunc("POST /api/remote/{host}/restart", s.authMiddleware(s.handler.HandleRemoteRestart))
	s.mux.HandleFunc("POST /api/remote/{host}/sync", s.authMiddleware(s.handler.HandleRemoteSync))

	// Files
	s.mux.HandleFunc("POST /api/files/undo", s.authMiddleware(s.handleUndo))
	s.mux.HandleFunc("POST /api/files/redo", s.authMiddleware(s.handleRedo))

	// Shell execution
	s.mux.HandleFunc("POST /api/shell", s.authMiddleware(s.handleShellCommand))

	// Config
	s.mux.HandleFunc("GET /api/network-ip", s.authMiddleware(s.handleGetNetworkIP))
	s.mux.HandleFunc("GET /api/tailscale-share", s.authMiddleware(s.handleGetTailscaleShare))
	s.mux.HandleFunc("POST /api/tailscale-share/start", s.authMiddleware(s.handleStartTailscaleShare))
	s.mux.HandleFunc("POST /api/tailscale-share/stop", s.authMiddleware(s.handleStopTailscaleShare))
	s.mux.HandleFunc("GET /api/config/model", s.authMiddleware(s.handleGetModel))
	s.mux.HandleFunc("PUT /api/config/model", s.authMiddleware(s.handleSetModel))
	s.mux.HandleFunc("GET /api/config/thinking-budget", s.authMiddleware(s.handleGetThinkingBudget))
	s.mux.HandleFunc("PUT /api/config/thinking-budget", s.authMiddleware(s.handleSetThinkingBudget))
	s.mux.HandleFunc("GET /api/config/small-model", s.authMiddleware(s.handleGetSmallModel))
	s.mux.HandleFunc("PUT /api/config/small-model", s.authMiddleware(s.handleSetSmallModel))
	s.mux.HandleFunc("GET /api/config/explorer-model", s.authMiddleware(s.handleGetExplorerModel))
	s.mux.HandleFunc("PUT /api/config/explorer-model", s.authMiddleware(s.handleSetExplorerModel))
	s.mux.HandleFunc("GET /api/config/context-model", s.authMiddleware(s.handleGetContextModel))
	s.mux.HandleFunc("PUT /api/config/context-model", s.authMiddleware(s.handleSetContextModel))
	s.mux.HandleFunc("GET /api/config/permission-model", s.authMiddleware(s.handleGetPermissionModel))
	s.mux.HandleFunc("PUT /api/config/permission-model", s.authMiddleware(s.handleSetPermissionModel))
	s.mux.HandleFunc("GET /api/config/terminal", s.authMiddleware(s.handleGetTerminalConfig))
	s.mux.HandleFunc("PUT /api/config/terminal", s.authMiddleware(s.handleSetTerminalConfig))
	s.mux.HandleFunc("GET /api/config/ocode/recap", s.authMiddleware(s.handleGetRecapConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/recap", s.authMiddleware(s.handleSetRecapConfig))
	s.mux.HandleFunc("GET /api/config/ocode/speech-summary", s.authMiddleware(s.handleGetSpeechSummaryConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/speech-summary", s.authMiddleware(s.handleSetSpeechSummaryConfig))
	s.mux.HandleFunc("GET /api/config/ocode/commit-msg", s.authMiddleware(s.handleGetCommitMsgConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/commit-msg", s.authMiddleware(s.handleSetCommitMsgConfig))
	s.mux.HandleFunc("GET /api/config/ocode/git", s.authMiddleware(s.handleGetGitConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/git", s.authMiddleware(s.handleSetGitConfig))
	s.mux.HandleFunc("GET /api/config/ocode/compact", s.authMiddleware(s.handleGetCompactConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/compact", s.authMiddleware(s.handleSetCompactConfig))
	s.mux.HandleFunc("GET /api/config/ocode/permissions-auto", s.authMiddleware(s.handleGetAutoPermissionConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/permissions-auto", s.authMiddleware(s.handleSetAutoPermissionConfig))
	s.mux.HandleFunc("GET /api/config/ocode/permissions-hosts", s.authMiddleware(s.handleGetAllowedHostsConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/permissions-hosts", s.authMiddleware(s.handleSetAllowedHostsConfig))
	s.mux.HandleFunc("GET /api/config/ocode/permissions-content-guard", s.authMiddleware(s.handleGetContentGuardPermissionConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/permissions-content-guard", s.authMiddleware(s.handleSetContentGuardPermissionConfig))
	s.mux.HandleFunc("GET /api/config/ocode/permissions-concerns", s.authMiddleware(s.handleGetPermissionConcerns))
	s.mux.HandleFunc("GET /api/config/ocode/discovery", s.authMiddleware(s.handleGetDiscoveryConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/discovery", s.authMiddleware(s.handleSetDiscoveryConfig))
	s.mux.HandleFunc("GET /api/tts/engines", s.authMiddleware(s.handleTTSEngines))
	s.mux.HandleFunc("GET /api/tts/status", s.authMiddleware(s.handleTTSStatus))
	s.mux.HandleFunc("GET /api/tts/state", s.authMiddleware(s.handleTTSInstallStates))
	s.mux.HandleFunc("GET /api/config/ocode/tts", s.authMiddleware(s.handleGetTTSConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/tts", s.authMiddleware(s.handleSetTTSConfig))
	s.mux.HandleFunc("POST /api/tts/select", s.authMiddleware(s.handleTTSSelect))
	s.mux.HandleFunc("POST /api/tts/speak", s.authMiddleware(s.handleTTSSpeak))
	s.mux.HandleFunc("POST /api/tts/stop", s.authMiddleware(s.handleTTSStop))
	s.mux.HandleFunc("GET /api/tts/audio/{id}", s.authMiddleware(s.handleTTSAudio))
	s.mux.HandleFunc("POST /api/tts/license", s.authMiddleware(s.handleTTSAcceptLicense))
	s.mux.HandleFunc("POST /api/tts/pin", s.authMiddleware(s.handleTTSPin))
	s.mux.HandleFunc("POST /api/tts/download", s.authMiddleware(s.handleTTSDownload))
	s.mux.HandleFunc("POST /api/tts/install", s.authMiddleware(s.handleTTSInstall))
	s.mux.HandleFunc("POST /api/tts/enable", s.authMiddleware(s.handleTTSEnable))
	s.mux.HandleFunc("POST /api/tts/model-voice", s.authMiddleware(s.handleTTSModelVoice))
	s.mux.HandleFunc("POST /api/tts/sample", s.authMiddleware(s.handleTTSSample))
	s.mux.HandleFunc("GET /api/tts/sample-audio/{id}", s.authMiddleware(s.handleTTSSampleAudio))
	s.mux.HandleFunc("GET /api/stt", s.authMiddleware(s.handleGetSTT))
	s.mux.HandleFunc("PUT /api/stt", s.authMiddleware(s.handleSetSTT))
	s.mux.HandleFunc("POST /api/stt/transcribe", s.authMiddleware(s.handleTranscribeSTT))
	s.mux.HandleFunc("POST /api/stt/prewarm", s.authMiddleware(s.handlePrewarmSTT))
	s.mux.HandleFunc("POST /api/stt/prewarm/cancel", s.authMiddleware(s.handleCancelPrewarmSTT))
	s.mux.HandleFunc("GET /api/config/ocode/permissions-mode", s.authMiddleware(s.handleGetPermissionModeConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/permissions-mode", s.authMiddleware(s.handleSetPermissionModeConfig))
	s.mux.HandleFunc("GET /api/config/ocode/tui", s.authMiddleware(s.handleGetTUIConfigSection))
	s.mux.HandleFunc("PUT /api/config/ocode/tui", s.authMiddleware(s.handleSetTUIConfigSection))
	s.mux.HandleFunc("GET /api/config/ocode/editor", s.authMiddleware(s.handleGetEditorConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/editor", s.authMiddleware(s.handleSetEditorConfig))
	s.mux.HandleFunc("GET /api/config/ocode/imagegen", s.authMiddleware(s.handleGetImageGenConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/imagegen", s.authMiddleware(s.handleSetImageGenConfig))
	s.mux.HandleFunc("GET /api/config/ocode/videogen", s.authMiddleware(s.handleGetVideoGenConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/videogen", s.authMiddleware(s.handleSetVideoGenConfig))
	s.mux.HandleFunc("GET /api/config/ocode/audiogen", s.authMiddleware(s.handleGetAudioGenConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/audiogen", s.authMiddleware(s.handleSetAudioGenConfig))
	s.mux.HandleFunc("GET /api/config/ocode/paths", s.authMiddleware(s.handleGetPathsConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/paths", s.authMiddleware(s.handleSetPathsConfig))
	s.mux.HandleFunc("POST /api/config/ocode/paths/extra", s.authMiddleware(s.handleAddExtraDir))
	s.mux.HandleFunc("DELETE /api/config/ocode/paths/extra", s.authMiddleware(s.handleRemoveExtraDir))
	s.mux.HandleFunc("POST /api/config/ocode/paths/request", s.authMiddleware(s.handleRequestOfficeAddinAccess))
	s.mux.HandleFunc("GET /api/config/ocode/autocontinue", s.authMiddleware(s.handleGetAutoContinue))
	s.mux.HandleFunc("PUT /api/config/ocode/autocontinue", s.authMiddleware(s.handleSetAutoContinue))
	s.mux.HandleFunc("GET /api/config/ocode/limits", s.authMiddleware(s.handleGetLimitsConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/limits", s.authMiddleware(s.handleSetLimitsConfig))
	s.mux.HandleFunc("GET /api/config/ocode/browser", s.authMiddleware(s.handleGetBrowserConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/browser", s.authMiddleware(s.handleSetBrowserConfig))
	s.mux.HandleFunc("GET /api/config/ocode/htr", s.authMiddleware(s.handleGetHTRStatus))
	s.mux.HandleFunc("POST /api/config/ocode/htr/start", s.authMiddleware(s.handleStartHTR))
	s.mux.HandleFunc("POST /api/config/ocode/htr/stop", s.authMiddleware(s.handleStopHTR))
	s.mux.HandleFunc("GET /api/config/ocode/htr/tabs", s.authMiddleware(s.handleListHTRTabs))
	s.mux.HandleFunc("GET /api/config/ocode/auto-share", s.authMiddleware(s.handleGetAutoShareConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/auto-share", s.authMiddleware(s.handleSetAutoShareConfig))
	s.mux.HandleFunc("GET /api/config/ocode/features", s.authMiddleware(s.handleGetFeaturesConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/features", s.authMiddleware(s.handleSetFeaturesConfig))
	s.mux.HandleFunc("GET /api/config/ocode/mcp-access", s.authMiddleware(s.handler.HandleGetMCPAccessConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/mcp-access", s.authMiddleware(s.handler.HandleSetMCPAccessConfig))
	s.mux.HandleFunc("GET /api/config/ocode/mcp-clients", s.authMiddleware(s.handleListMCPClients))
	s.mux.HandleFunc("POST /api/config/ocode/mcp-clients/{client}/connect", s.authMiddleware(s.handleConnectMCPClient))
	s.mux.HandleFunc("GET /api/config/ocode/mcp-cloud", s.authMiddleware(s.handleGetMCPCloudConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/mcp-cloud", s.authMiddleware(s.handleSetMCPCloudConfig))
	s.mux.HandleFunc("POST /api/client-logs", s.authMiddleware(handleClientLogs))
	s.mux.HandleFunc("GET /api/config/ocode/chat-verbosity", s.authMiddleware(s.handler.HandleGetChatVerbosityConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/chat-verbosity", s.authMiddleware(s.handler.HandleSetChatVerbosityConfig))
	s.mux.HandleFunc("GET /api/config/ocode/quick-actions", s.authMiddleware(s.handler.HandleGetQuickActionsConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/quick-actions", s.authMiddleware(s.handler.HandleSetQuickActionsConfig))
	s.mux.HandleFunc("GET /api/config/ocode/profile-debug", s.authMiddleware(s.handleGetProfileDebugConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/profile-debug", s.authMiddleware(s.handleSetProfileDebugConfig))
	s.mux.HandleFunc("GET /api/config/ocode/plugins-enabled", s.authMiddleware(s.handleGetPluginsEnabledConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/plugins-enabled", s.authMiddleware(s.handleSetPluginsEnabledConfig))
	s.mux.HandleFunc("GET /api/config/ocode/local-models", s.authMiddleware(s.handleGetLocalModelsConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/local-models", s.authMiddleware(s.handleSetLocalModelsConfig))
	s.mux.HandleFunc("POST /api/config/ocode/local-models/enabled", s.authMiddleware(s.handleSetLocalModelEnabledConfig))
	s.mux.HandleFunc("GET /api/config/ocode/fake-agent", s.authMiddleware(s.handler.HandleGetFakeAgentConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/fake-agent", s.authMiddleware(s.handler.HandleSetFakeAgentConfig))
	// Mobile screen mirroring (local host only, v1). Behind authMiddleware like
	// the terminal; each handler also enforces the terminal access policy and
	// (for state-changing requests and WebSocket upgrades) an exact-Origin rule.
	s.mux.HandleFunc("GET /api/mobile/devices", s.authMiddleware(s.handler.HandleMobileDevices))
	s.mux.HandleFunc("POST /api/mobile/sessions", s.authMiddleware(s.handler.HandleMobileStartSession))
	s.mux.HandleFunc("DELETE /api/mobile/sessions/{id}", s.authMiddleware(s.handler.HandleMobileStopSession))
	s.mux.HandleFunc("GET /api/mobile/sessions/{id}/state", s.authMiddleware(s.handler.HandleMobileSessionState))
	s.mux.HandleFunc("GET /api/mobile/sessions/{id}/stream", s.authMiddleware(s.handler.HandleMobileStream))
	// Interactive pty terminal (always enabled). The browser cannot set an
	// Authorization header on a WebSocket, so this relies on
	// authMiddleware's ?token= support.
	s.mux.HandleFunc("GET /api/terminal/ws", s.authMiddleware(s.handleTerminalWS))
	s.mux.HandleFunc("GET /api/terminal/processes", s.authMiddleware(s.handleTerminalProcesses))
	s.mux.HandleFunc("GET /api/terminal", s.authMiddleware(s.handler.HandleTerminalList))
	s.mux.HandleFunc("GET /api/pulse/terminals", s.authMiddleware(s.handler.HandlePulseTerminals))
	s.mux.HandleFunc("DELETE /api/terminal/{id}", s.authMiddleware(s.handleTerminalKill))
	s.mux.HandleFunc("GET /api/terminal/{id}/history", s.authMiddleware(s.handleTerminalHistory))
	s.mux.HandleFunc("GET /api/config/advisor", s.authMiddleware(s.handleGetAdvisor))
	s.mux.HandleFunc("PUT /api/config/advisor", s.authMiddleware(s.handleSetAdvisor))
	s.mux.HandleFunc("GET /api/config/advisor-enabled", s.authMiddleware(s.handleGetAdvisorEnabled))
	s.mux.HandleFunc("PUT /api/config/advisor-enabled", s.authMiddleware(s.handleSetAdvisorEnabled))
	s.mux.HandleFunc("GET /api/config/ocr-enabled", s.authMiddleware(s.handleGetOcrEnabled))
	s.mux.HandleFunc("PUT /api/config/ocr-enabled", s.authMiddleware(s.handleSetOcrEnabled))
	s.mux.HandleFunc("PUT /api/config/ocr-model", s.authMiddleware(s.handleSetOcrModel))
	s.mux.HandleFunc("GET /api/config/ocr", s.authMiddleware(s.handleGetOcrConfig))
	s.mux.HandleFunc("PUT /api/config/ocr", s.authMiddleware(s.handleSetOcrConfig))
	s.mux.HandleFunc("GET /api/config/computer-use", s.authMiddleware(s.handleGetComputerUseConfig))
	s.mux.HandleFunc("PUT /api/config/computer-use", s.authMiddleware(s.handleSetComputerUseConfig))
	s.mux.HandleFunc("POST /api/config/computer-use/permissions", s.authMiddleware(s.handleRequestComputerUsePermissions))
	s.mux.HandleFunc("GET /api/config/system-permissions", s.authMiddleware(s.handleGetSystemPermissions))
	s.mux.HandleFunc("PUT /api/config/system-permissions", s.authMiddleware(s.handleSetSystemPermission))
	s.mux.HandleFunc("DELETE /api/config/system-permissions", s.authMiddleware(s.handleDeleteSystemPermission))
	s.mux.HandleFunc("POST /api/config/system-permissions/request", s.authMiddleware(s.handleRequestSystemPermissions))
	s.mux.HandleFunc("GET /api/ocr/models", s.authMiddleware(s.handleGetOcrModels))
	// Mask (secret redaction) config
	s.mux.HandleFunc("GET /api/config/mask", s.authMiddleware(s.handleGetMaskConfig))
	s.mux.HandleFunc("PUT /api/config/mask/enabled", s.authMiddleware(s.handleSetMaskEnabled))
	s.mux.HandleFunc("PUT /api/config/mask/mode", s.authMiddleware(s.handleSetMaskMode))
	s.mux.HandleFunc("PUT /api/config/mask/model", s.authMiddleware(s.handleSetMaskModel))
	s.mux.HandleFunc("PUT /api/config/mask/advanced", s.authMiddleware(s.handleSetMaskAdvanced))
	s.mux.HandleFunc("GET /api/config/agents", s.authMiddleware(s.handleListAgents))
	s.mux.HandleFunc("PUT /api/config/agent", s.authMiddleware(s.handleSetAgent))

	// Account sync (web/desktop equivalent of the TUI's /login, /logout)
	s.mux.HandleFunc("POST /api/sync/login/start", s.authMiddleware(s.handleSyncLoginStart))
	s.mux.HandleFunc("POST /api/sync/login/poll", s.authMiddleware(s.handleSyncLoginPoll))
	s.mux.HandleFunc("GET /api/sync/status", s.authMiddleware(s.handleSyncStatus))
	s.mux.HandleFunc("POST /api/sync/logout", s.authMiddleware(s.handleSyncLogout))
	s.mux.HandleFunc("POST /api/sync/sync", s.authMiddleware(s.handleSyncSync))
	s.mux.HandleFunc("PUT /api/sync/enabled", s.authMiddleware(s.handler.HandleSyncEnabledSetter))
	s.mux.HandleFunc("GET /api/config/ocode/sync-url", s.authMiddleware(s.handler.HandleGetSyncURLConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/sync-url", s.authMiddleware(s.handler.HandleSetSyncURLConfig))

	// Upstash Box accounts: non-secret fields in ocodeconfig.json, each API key
	// in auth.json (never returned; responses carry a masked form only).
	s.mux.HandleFunc("GET /api/upstash/accounts", s.authMiddleware(s.handler.HandleUpstashAccountsList))
	s.mux.HandleFunc("POST /api/upstash/accounts", s.authMiddleware(s.handler.HandleUpstashAccountCreate))
	s.mux.HandleFunc("PUT /api/upstash/accounts/{id}", s.authMiddleware(s.handler.HandleUpstashAccountUpdate))
	s.mux.HandleFunc("DELETE /api/upstash/accounts/{id}", s.authMiddleware(s.handler.HandleUpstashAccountDelete))
	s.mux.HandleFunc("PUT /api/upstash/settings", s.authMiddleware(s.handler.HandleUpstashSettingsUpdate))
	s.mux.HandleFunc("GET /api/upstash/boxes", s.authMiddleware(s.handler.HandleUpstashBoxesList))
	s.mux.HandleFunc("POST /api/upstash/boxes/{id}/pause", s.authMiddleware(s.handler.HandleUpstashBoxPause))
	s.mux.HandleFunc("POST /api/upstash/boxes/{id}/resume", s.authMiddleware(s.handler.HandleUpstashBoxResume))
	s.mux.HandleFunc("DELETE /api/upstash/boxes/{id}", s.authMiddleware(s.handler.HandleUpstashBoxDelete))
	// Login states (cookies and site storage of a box browser, kept on this
	// machine) and their per-project assignment. Only counts are listed.
	s.mux.HandleFunc("GET /api/upstash/login-states", s.authMiddleware(s.handler.HandleUpstashLoginStatesList))
	s.mux.HandleFunc("DELETE /api/upstash/login-states/{name}", s.authMiddleware(s.handler.HandleUpstashLoginStateDelete))
	s.mux.HandleFunc("GET /api/upstash/login-state", s.authMiddleware(s.handler.HandleUpstashLoginStateGet))
	s.mux.HandleFunc("PUT /api/upstash/login-state", s.authMiddleware(s.handler.HandleUpstashLoginStateSet))

	// Permissions
	s.mux.HandleFunc("GET /api/permissions", s.authMiddleware(s.handleGetPermissions))
	s.mux.HandleFunc("POST /api/permissions", s.authMiddleware(s.handleSetPermission))
	s.mux.HandleFunc("POST /api/permissions/bash-rule", s.authMiddleware(s.handleSetBashRule))
	// Batch delta write behind the Settings → Permissions rule editor. Same
	// authMiddleware as its sibling: these endpoints mutate the live permission
	// state of every agent, so they must never be reachable unauthenticated.
	s.mux.HandleFunc("PUT /api/permissions/bash-rules", s.authMiddleware(s.handleSetBashRules))
	s.mux.HandleFunc("POST /api/questions", s.authMiddleware(s.handleAnswerQuestion))
	s.mux.HandleFunc("POST /api/questions/cancel", s.authMiddleware(s.handleDismissQuestion))
	s.mux.HandleFunc("POST /api/permissions/resolve", s.authMiddleware(s.handleResolvePermission))
	s.mux.HandleFunc("GET /api/permissions/yolo", s.authMiddleware(s.handleGetYolo))
	s.mux.HandleFunc("PUT /api/permissions/yolo", s.authMiddleware(s.handleSetYolo))
	s.mux.HandleFunc("PUT /api/permissions/mode", s.authMiddleware(s.handleSetPermissionMode))
	// Whitelisted interpreter scripts (auto-permission grants).
	s.mux.HandleFunc("GET /api/permissions/grants", s.authMiddleware(s.handleListAutoGrants))
	s.mux.HandleFunc("DELETE /api/permissions/grants", s.authMiddleware(s.handleRevokeAutoGrant))
	// Remote-control (external client, e.g. Telegram) permission/question
	// resolution. These target the live TUI agent via the RC bridge.
	s.mux.HandleFunc("POST /api/rc/permission/resolve", s.authMiddleware(s.handler.handleRCPermissionResolve))
	s.mux.HandleFunc("POST /api/rc/question/answer", s.authMiddleware(s.handler.handleRCQuestionAnswer))

	// MCP
	s.mux.HandleFunc("GET /api/mcp", s.authMiddleware(s.handleListMCP))
	s.mux.HandleFunc("PUT /api/mcp/{name}/enable", s.authMiddleware(s.handleEnableMCP))
	s.mux.HandleFunc("PUT /api/mcp/{name}/disable", s.authMiddleware(s.handleDisableMCP))
	s.mux.HandleFunc("POST /api/mcp/reload", s.authMiddleware(s.handleReloadMCP))
	// Async reload status: POST answers 202 immediately and the caller polls
	// this. Same auth as the POST — it reports tool counts and per-server
	// enumeration errors.
	s.mux.HandleFunc("GET /api/mcp/reload", s.authMiddleware(s.handleGetMCPReload))
	// MCP OAuth (the `/mcp-auth <server>` command). The handler itself refuses
	// non-loopback callers — the browser callback only reaches a server running
	// on the caller's own machine (see handler_mcp_auth.go).
	s.mux.HandleFunc("POST /api/mcp/elevenlabs/connect", s.authMiddleware(s.handleConnectElevenLabs))
	s.mux.HandleFunc("POST /api/mcp/ocode/connect", s.authMiddleware(s.handleConnectOcodeMCP))
	s.mux.HandleFunc("POST /api/mcp/{name}/auth", s.authMiddleware(s.handleStartMCPAuth))
	s.mux.HandleFunc("GET /api/mcp/auth/{id}", s.authMiddleware(s.handleGetMCPAuthStatus))

	// Plugins
	s.mux.HandleFunc("GET /api/plugins", s.pluginAuthMiddleware(s.handleListPlugins))
	s.mux.HandleFunc("GET /api/plugins/{name}", s.pluginAuthMiddleware(s.handleGetPlugin))
	s.mux.HandleFunc("PUT /api/plugins/{name}/enable", s.pluginAuthMiddleware(s.handleEnablePlugin))
	s.mux.HandleFunc("PUT /api/plugins/{name}/disable", s.pluginAuthMiddleware(s.handleDisablePlugin))
	s.mux.HandleFunc("POST /api/plugins", s.pluginAuthMiddleware(s.handleInstallPlugin))
	s.mux.HandleFunc("DELETE /api/plugins/{name}", s.pluginAuthMiddleware(s.handleRemovePlugin))

	// Usage
	s.mux.HandleFunc("GET /api/usage", s.authMiddleware(s.handleGetUsage))

	// Logs
	s.mux.HandleFunc("GET /api/logs", s.authMiddleware(s.handleGetLogs))
	s.mux.HandleFunc("GET /api/logs/stream", s.authMiddleware(s.handleLogStream))
	s.mux.HandleFunc("DELETE /api/logs", s.authMiddleware(s.handleClearLogs))

	// Info
	s.mux.HandleFunc("GET /api/skills", s.authMiddleware(s.handleListSkills))
	s.mux.HandleFunc("GET /api/skills/manage", s.authMiddleware(s.handleListManageableSkills))
	s.mux.HandleFunc("PUT /api/skills/{name}/enable", s.authMiddleware(s.handleEnableSkill))
	s.mux.HandleFunc("PUT /api/skills/{name}/disable", s.authMiddleware(s.handleDisableSkill))
	s.mux.HandleFunc("GET /api/skills/tanstack-intent", s.pluginAuthMiddleware(s.handleListIntentSkills))
	s.mux.HandleFunc("POST /api/skills/tanstack-intent/install", s.pluginAuthMiddleware(s.handleInstallIntentSkills))

	// Velo per-project snapshots. The setting lives in <GlobalDataDir>/velo.json;
	// the remote server owns it for remote projects (the catch-all proxy above
	// forwards these paths unchanged).
	s.mux.HandleFunc("GET /api/velo/status", s.authMiddleware(s.handler.HandleVeloStatus))
	s.mux.HandleFunc("PUT /api/velo", s.authMiddleware(s.handler.HandleSetVelo))
	s.mux.HandleFunc("GET /api/velo/file-history", s.authMiddleware(s.handler.HandleVeloFileHistory))
	s.mux.HandleFunc("GET /api/velo/file-diff", s.authMiddleware(s.handler.HandleVeloFileDiff))
	s.mux.HandleFunc("POST /api/velo/restore", s.authMiddleware(s.handler.HandleVeloRestore))
	s.mux.HandleFunc("POST /api/velo/restore-chunk", s.authMiddleware(s.handler.HandleVeloRestoreChunk))

	s.mux.HandleFunc("GET /api/commands", s.authMiddleware(s.handleListCommands))
	s.mux.HandleFunc("GET /api/command-context/{name}", s.authMiddleware(s.handleCommandContext))
	s.mux.HandleFunc("GET /api/github/pr/{owner}/{repo}/{number}", s.authMiddleware(s.handleGitHubPR))
	s.mux.HandleFunc("GET /api/github/issues/{owner}/{repo}", s.authMiddleware(s.handleGitHubIssues))
	s.mux.HandleFunc("POST /api/init", s.authMiddleware(s.handleInit))

	// Projects (multi-project desktop UI)
	s.mux.HandleFunc("GET /api/projects", s.authMiddleware(s.handleListProjects))
	s.mux.HandleFunc("GET /api/projects/current", s.authMiddleware(s.handleGetCurrentProject))
	s.mux.HandleFunc("POST /api/projects", s.authMiddleware(s.handleAddProject))
	s.mux.HandleFunc("DELETE /api/projects/{path...}", s.authMiddleware(s.handleRemoveProject))
	s.mux.HandleFunc("GET /api/projects/sessions", s.authMiddleware(s.handleListProjectSessions))
	s.mux.HandleFunc("POST /api/projects/duplicate", s.authMiddleware(s.handleDuplicateProjectAsRemote))
	s.mux.HandleFunc("POST /api/projects/rename", s.authMiddleware(s.handleRenameProject))
	s.mux.HandleFunc("PATCH /api/projects/remote", s.authMiddleware(s.handleUpdateRemoteProject))
	s.mux.HandleFunc("POST /api/projects/reorder", s.authMiddleware(s.handleReorderProjects))
	s.mux.HandleFunc("POST /api/projects/group", s.authMiddleware(s.handleSetProjectGroup))
	s.mux.HandleFunc("POST /api/projects/profile", s.authMiddleware(s.handleSetProjectProfile))
	s.mux.HandleFunc("GET /api/projects/groups", s.authMiddleware(s.handleListGroups))
	s.mux.HandleFunc("POST /api/projects/groups", s.authMiddleware(s.handleCreateGroup))
	s.mux.HandleFunc("DELETE /api/projects/groups/{name}", s.authMiddleware(s.handleDeleteGroup))
	s.mux.HandleFunc("POST /api/projects/groups/rename", s.authMiddleware(s.handleRenameGroup))
	s.mux.HandleFunc("POST /api/projects/groups/reorder", s.authMiddleware(s.handleReorderGroups))
	s.mux.HandleFunc("POST /api/projects/groups/collapse", s.authMiddleware(s.handleSetGroupCollapsed))

	// Port forwards for remote SSH projects (the Port forwards panel). One
	// ssh -N -L child per forward, supervised by the server's process
	// supervisor; the panel is scoped to the active project via ?host=&project=.
	// WSL targets are rejected — WSL2 already shares the Windows loopback.
	s.mux.HandleFunc("GET /api/portmaps", s.authMiddleware(s.handler.HandleListPortMaps))
	s.mux.HandleFunc("POST /api/portmaps", s.authMiddleware(s.handler.HandleAddPortMap))
	s.mux.HandleFunc("GET /api/portmaps/htr", s.authMiddleware(s.handler.HandleHTRStatus))
	s.mux.HandleFunc("POST /api/portmaps/htr/start", s.authMiddleware(s.handler.HandleHTRStart))
	s.mux.HandleFunc("POST /api/portmaps/htr/autostart", s.authMiddleware(s.handler.HandleHTRAutoStart))
	s.mux.HandleFunc("POST /api/portmaps/htr/reclaim", s.authMiddleware(s.handler.HandleHTRReclaim))
	s.mux.HandleFunc("DELETE /api/portmaps/{port}", s.authMiddleware(s.handler.HandleRemovePortMap))
	s.mux.HandleFunc("POST /api/portmaps/{port}/enable", s.authMiddleware(s.handler.HandleEnablePortMap))
	s.mux.HandleFunc("POST /api/portmaps/{port}/disable", s.authMiddleware(s.handler.HandleDisablePortMap))
	s.mux.HandleFunc("POST /api/portmaps/{port}/reclaim", s.authMiddleware(s.handler.HandleReclaimPortMap))

	// Profiles — desktop per-window sparse overlays
	s.mux.HandleFunc("GET /api/profiles", s.authMiddleware(s.handler.handleListProfiles))
	s.mux.HandleFunc("POST /api/profiles", s.authMiddleware(s.handler.handleCreateProfile))
	s.mux.HandleFunc("GET /api/profiles/{name}", s.authMiddleware(s.handler.handleGetProfile))
	s.mux.HandleFunc("GET /api/profiles/{name}/effective", s.authMiddleware(s.handler.handleGetProfileEffective))
	s.mux.HandleFunc("DELETE /api/profiles/{name}", s.authMiddleware(s.handler.handleDeleteProfile))
	s.mux.HandleFunc("POST /api/profiles/{name}/rename", s.authMiddleware(s.handler.handleRenameProfile))
	s.mux.HandleFunc("GET /api/profiles/{name}/identity", s.authMiddleware(s.handler.handleGetProfileIdentity))
	s.mux.HandleFunc("PUT /api/profiles/{name}/identity", s.authMiddleware(s.handler.handleSetProfileIdentity))
	s.mux.HandleFunc("GET /api/profiles/{name}/auth", s.authMiddleware(s.handler.handleGetProfileAuth))
	s.mux.HandleFunc("PUT /api/profiles/{name}/auth/{provider}", s.authMiddleware(s.handler.handleSetProfileAuth))
	s.mux.HandleFunc("DELETE /api/profiles/{name}/auth/{provider}", s.authMiddleware(s.handler.handleDeleteProfileAuth))
	s.mux.HandleFunc("DELETE /api/profiles/{name}/overrides/{field}", s.authMiddleware(s.handler.handleResetProfileField))
	s.mux.HandleFunc("GET /api/window/{id}/activeProfile", s.authMiddleware(s.handler.handleGetWindowActiveProfile))
	s.mux.HandleFunc("PUT /api/window/{id}/activeProfile", s.authMiddleware(s.handler.handleSetWindowActiveProfile))

	// Connector settings (TUI /connect parity): base-store credential
	// management for the web/desktop settings. Per-profile credentials
	// stay under /api/profiles above.
	s.mux.HandleFunc("GET /api/auth/connect", s.authMiddleware(s.handler.handleConnectList))
	s.mux.HandleFunc("PUT /api/auth/connect/{provider}", s.authMiddleware(s.handler.handleConnectSet))
	s.mux.HandleFunc("DELETE /api/auth/connect/{provider}", s.authMiddleware(s.handler.handleConnectRemove))
	s.mux.HandleFunc("POST /api/auth/connect/{provider}/oauth/start", s.authMiddleware(s.handler.handleConnectOAuthStart))
	s.mux.HandleFunc("POST /api/auth/connect/{provider}/test", s.authMiddleware(s.handler.handleConnectTest))
	s.mux.HandleFunc("GET /api/auth/connect/flows/{flowId}", s.authMiddleware(s.handler.handleConnectFlowStatus))
	s.mux.HandleFunc("POST /api/auth/connect/flows/{flowId}/input", s.authMiddleware(s.handler.handleConnectFlowInput))
	s.mux.HandleFunc("DELETE /api/auth/connect/flows/{flowId}", s.authMiddleware(s.handler.handleConnectFlowCancel))

	// Open-session tab state (server-side persistence; survives desktop restarts)
	s.mux.HandleFunc("GET /api/tabs", s.authMiddleware(s.handleGetTabs))
	s.mux.HandleFunc("PUT /api/tabs", s.authMiddleware(s.handleSetTabs))

	// Open-terminal tab state. Same server-side rationale as /api/tabs: the
	// list must not live in per-origin localStorage, or a terminal started in
	// the desktop app is invisible to a second browser even though the shell
	// itself is shared.
	s.mux.HandleFunc("GET /api/terminal-tabs", s.authMiddleware(s.handler.HandleGetTerminalTabs))
	s.mux.HandleFunc("PUT /api/terminal-tabs", s.authMiddleware(s.handler.HandleSetTerminalTabs))
	s.mux.HandleFunc("GET /api/browser-tabs", s.authMiddleware(s.handler.HandleGetBrowserTabs))
	s.mux.HandleFunc("PUT /api/browser-tabs", s.authMiddleware(s.handler.HandleSetBrowserTabs))

	// Directory browser for the project sidebar folder picker.
	s.mux.HandleFunc("GET /api/browse", s.authMiddleware(s.handleBrowseDirectory))

	// Monaco editor settings and extensions
	s.mux.HandleFunc("GET /api/monaco/settings", s.authMiddleware(s.handleGetMonacoSettings))
	s.mux.HandleFunc("PUT /api/monaco/settings", s.authMiddleware(s.handleSetMonacoSettings))
	s.mux.HandleFunc("GET /api/monaco/extensions", s.authMiddleware(s.handleListMonacoExtensions))
	s.mux.HandleFunc("PUT /api/monaco/extensions/{name}/toggle", s.authMiddleware(s.handleToggleMonacoExtension))

	// Backend URL (hub/localhost switchable)
	s.mux.HandleFunc("GET /api/config/ocode/backend", s.authMiddleware(s.handler.HandleGetBackendConfig))
	s.mux.HandleFunc("PUT /api/config/ocode/backend", s.authMiddleware(s.handler.HandleSetBackendConfig))

	// Uploads (assets)
	s.mux.HandleFunc("/api/uploads", s.authMiddleware(s.handleUploads))
	s.mux.HandleFunc("/api/uploads/file", s.authMiddleware(s.handleUploadFile))

	// Runtime diagnostics: Go heap/goroutine stats and net/http/pprof profiles,
	// gated behind the same auth as everything else so it's never exposed
	// unauthenticated even on a non-loopback bind.
	s.mux.HandleFunc("GET /api/debug/runtime", s.authMiddleware(s.handleDebugRuntime))
	s.mux.HandleFunc("/debug/pprof/", s.authMiddleware(pprof.Index))
	s.mux.HandleFunc("/debug/pprof/cmdline", s.authMiddleware(pprof.Cmdline))
	s.mux.HandleFunc("/debug/pprof/profile", s.authMiddleware(pprof.Profile))
	s.mux.HandleFunc("/debug/pprof/symbol", s.authMiddleware(pprof.Symbol))
	s.mux.HandleFunc("/debug/pprof/trace", s.authMiddleware(pprof.Trace))

	// Artifacts (publish/share project)
	s.mux.HandleFunc("POST /api/artifacts", s.authMiddleware(s.handleCreateArtifact))
	s.mux.HandleFunc("GET /api/artifacts", s.authMiddleware(s.handleListArtifacts))
	s.mux.HandleFunc("GET /api/artifacts/{id}", s.authMiddleware(s.handleGetArtifact))
	s.mux.HandleFunc("POST /api/artifacts/{id}/publish", s.authMiddleware(s.handlePublishArtifact))
	s.mux.HandleFunc("POST /api/artifacts/{id}/unpublish", s.authMiddleware(s.handleUnpublishArtifact))
	s.mux.HandleFunc("DELETE /api/artifacts/{id}", s.authMiddleware(s.handleDeleteArtifact))
	s.mux.HandleFunc("POST /api/artifacts/{id}/tokens", s.authMiddleware(s.handleMintArtifactToken))
	s.mux.HandleFunc("DELETE /api/artifacts/{id}/tokens/{tid}", s.authMiddleware(s.handleRevokeArtifactToken))
	s.mux.HandleFunc("POST /api/artifacts/{id}/allowlist", s.authMiddleware(s.handleAllowlistAddArtifact))
	s.mux.HandleFunc("DELETE /api/artifacts/{id}/allowlist/{email}", s.authMiddleware(s.handleAllowlistRemoveArtifact))
	s.mux.HandleFunc("GET /api/artifacts/{id}/access-log", s.authMiddleware(s.handleAccessLogArtifact))

	// Mode A (self-hosted) public artifact serving under /p/* (dispatched by
	// artifact id inside the handlers). Auth via artifact capability tokens.
	s.mux.HandleFunc("/p/{id}/invite/{inviteToken}", s.artifactAuthMiddleware(s.handler.HandleInviteAccept))
	s.mux.HandleFunc("POST /p/{id}/gate", s.artifactAuthMiddleware(s.handler.HandlePasswordGate))
	s.mux.HandleFunc("/p/", s.artifactAuthMiddleware(s.handler.handleServeArtifact))

	// Mode A (self-hosted) tailscale exposure for published artifacts.
	// Single global /p/* mount, dispatched by artifact id inside the server.
	// Every exposure route is owner-only (s.authMiddleware): a public Funnel
	// must never be startable by an unauthenticated caller.
	s.mux.HandleFunc("GET /api/artifact-tailscale-share", s.authMiddleware(s.handleGetArtifactTailscaleShare))
	s.mux.HandleFunc("POST /api/artifact-tailscale-share/start", s.authMiddleware(s.handleStartArtifactTailscaleShare))
	s.mux.HandleFunc("POST /api/artifact-tailscale-share/stop", s.authMiddleware(s.handleStopArtifactTailscaleShare))
	s.mux.HandleFunc("GET /api/artifacts/tailscale-share", s.authMiddleware(s.handleGetArtifactTailscaleShare))
	s.mux.HandleFunc("POST /api/artifacts/tailscale-share/start", s.authMiddleware(s.handleStartArtifactTailscaleShare))
	s.mux.HandleFunc("POST /api/artifacts/tailscale-share/stop", s.authMiddleware(s.handleStopArtifactTailscaleShare))
	s.mux.HandleFunc("GET /api/artifacts/expose", s.authMiddleware(s.handleGetArtifactTailscaleShare))
	s.mux.HandleFunc("POST /api/artifacts/expose/start", s.authMiddleware(s.handleStartArtifactTailscaleShare))
	s.mux.HandleFunc("POST /api/artifacts/expose/stop", s.authMiddleware(s.handleStopArtifactTailscaleShare))

	// Serve embedded web UI for non-API routes
	s.mux.Handle("/", spaHandler(s.webFS))
}

func realIP(r *http.Request) string {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if host != "" {
		return host
	}
	if r.RemoteAddr != "" {
		return r.RemoteAddr
	}
	return "unknown"
}

// remoteWSProtocolPrefix namespaces the token carried in Sec-WebSocket-
// Protocol so it can't collide with a real subprotocol a future WS endpoint
// might negotiate.
const remoteWSProtocolPrefix = remote.WSProtocolPrefix

// remoteWSToken extracts the bearer token from a Sec-WebSocket-Protocol
// header value (which may list multiple comma-separated protocols, per
// RFC 6455 — the browser API takes an array), or "" if none match the
// ocode.bearer. prefix.
func remoteWSToken(header string) string {
	for _, p := range strings.Split(header, ",") {
		p = strings.TrimSpace(p)
		if tok, ok := strings.CutPrefix(p, remoteWSProtocolPrefix); ok {
			return tok
		}
	}
	return ""
}

// terminalUpgradeRespHeader echoes back the ocode.bearer. subprotocol the
// client offered, if any, so the browser's `new WebSocket(url, [protocol])`
// call completes — per the WebSocket spec, the client fails the connection
// if the server doesn't select one of the offered subprotocols. The token
// itself was already validated (or ignored outside remote mode) by
// checkAuth in authMiddleware before this handler ever runs; this just
// completes the handshake for the case that requires it.
//
// Lives here, not in handler_terminal.go, because handleBrowseCDP calls it on
// every platform and that file is excluded from Windows builds.
func terminalUpgradeRespHeader(r *http.Request) http.Header {
	proto := r.Header.Get("Sec-WebSocket-Protocol")
	if proto == "" {
		return nil
	}
	tok := remoteWSToken(proto)
	if tok == "" {
		return nil
	}
	respHeader := http.Header{}
	respHeader.Set("Sec-WebSocket-Protocol", remoteWSProtocolPrefix+tok)
	return respHeader
}

func (s *Server) checkAuth(r *http.Request) bool {
	// Bearer token header (used by frontend fetch calls)
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		return s.tokenMatches(auth[7:])
	}
	// ?token= query param (used by EventSource, which can't set headers).
	// Forbidden in --remote mode: query strings reach access logs and
	// intermediary proxies, which the remote token model treats as a leak.
	if !s.remoteMode {
		if tok := r.URL.Query().Get("token"); tok != "" {
			return s.tokenMatches(tok)
		}
	}
	// WebSocket subprotocol token (remote mode only — the browser WebSocket
	// API can't set Authorization or use ?token= safely under the remote
	// token model, but it can offer a Sec-WebSocket-Protocol list).
	//
	// Compared against the launch token ONLY: the remote token model is a
	// single per-launch credential, and a remote session never carries a
	// durable share token (sharing is refused there — see the SPA's
	// ShareDialog remote branch). Accepting the share token here would let a
	// share link outlive the launch model it was minted for.
	if s.remoteMode {
		if tok := remoteWSToken(r.Header.Get("Sec-WebSocket-Protocol")); tok != "" {
			return tok == s.password
		}
	}
	// HTTP Basic Auth. Forbidden in --remote mode: the remote token model
	// accepts the token only via the Authorization: Bearer header (or the
	// WS subprotocol above), and Basic Auth would let any username paired
	// with the token as password authenticate through a second path.
	if !s.remoteMode {
		user, pass, ok := r.BasicAuth()
		if ok {
			return (s.username == "" || user == s.username) && pass == s.password
		}
	}
	return false
}

func (s *Server) authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Checked per-request (not at wrap time): registerRoutes runs inside
		// New(), before Run's caller has a chance to call SetRemoteMode, so a
		// wrap-time check would permanently bake in remoteMode==false for
		// every route.
		if !s.authConfigured() {
			next(w, r)
			return
		}
		ip := realIP(r)
		if s.rl.isBlocked(ip) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if !s.checkAuth(r) {
			s.rl.recordFailure(ip)
			w.Header().Set("WWW-Authenticate", `Basic realm="ocode"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		s.rl.reset(ip)
		next(w, r)
	}
}

// mediaAuthMiddleware guards GET /api/files/raw. It behaves like
// authMiddleware (same credential paths, same rate-limit accounting) but also
// accepts a valid single-file media capability in `?media_token=` — the path a
// <video>/<audio> element must use, since it cannot send an Authorization
// header. See media_tokens.go for why a query-string capability is acceptable
// here where the master `?token=` form is forbidden in --remote mode.
//
// Rejection policy: a media-token attempt carrying NO Authorization header is
// not recorded as a credential failure. Otherwise an expired token (or a
// restart, which empties the in-memory store) would let the element's range
// retries trip the 5-failure IP lockout and block the whole SPA API for that
// IP — a self-inflicted DoS. A request that also presents a credential still
// goes through the normal path, so password guessing stays rate-limited; and
// the token is 256 bits, so it is not guessable.
func (s *Server) mediaAuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// No auth configured (default local desktop/TUI): unchanged bypass.
		if !s.authConfigured() {
			next(w, r)
			return
		}
		ip := realIP(r)
		// Same lockout precedence as authMiddleware: a blocked IP is answered
		// 429 before any credential (or capability) is considered, so a
		// successful guess can't sidestep the limiter.
		if s.rl.isBlocked(ip) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if s.checkAuth(r) {
			s.rl.reset(ip)
			next(w, r)
			return
		}
		q := r.URL.Query()
		tok := q.Get("media_token")
		if tok != "" && len(tok) <= mediaTokenMaxLen && previewExtIsMedia(filepath.Ext(q.Get("path"))) {
			if s.handler.mediaTokens.validate(tok, q.Get("path"), q.Get("project_root"), hostParam(r)) {
				next(w, r)
				return
			}
			if r.Header.Get("Authorization") == "" {
				writeError(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		s.authMiddleware(next)(w, r)
	}
}

// healthMiddleware gates /api/health: unauthenticated only when the server
// is running in --remote mode, since serverHealthy's exec-based probe
// (internal/remote/serve.go's healthProbeCmd) runs as a plain curl command
// on the remote host itself and deliberately never carries a token. Every
// other server (including one with no username/password configured, same
// as authMiddleware's own bypass) goes through the normal auth check —
// checked per-request for the same reason authMiddleware is: registerRoutes
// runs before Run's caller has a chance to call SetRemoteMode.
func (s *Server) healthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.remoteMode {
			next(w, r)
			return
		}
		s.authMiddleware(next)(w, r)
	}
}

// pluginAuthMiddleware never exposes plugin installation and lifecycle
// endpoints on a remotely reachable unauthenticated server. Loopback remains
// convenient for local desktop/TUI use.
func (s *Server) pluginAuthMiddleware(next http.HandlerFunc) http.HandlerFunc {
	if s.username == "" && s.password == "" && !isLoopbackBind(s.addr) {
		return func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "plugin management requires authentication on non-loopback servers", http.StatusForbidden)
		}
	}
	return s.authMiddleware(next)
}

// EnableBrowse records the browse-origin base URL and registers the SPA-facing
// config + grant endpoints. Called from the desktop/CLI boot after the browse
// listener is up (see StartBrowse). Must be called exactly once per Server,
// before Serve starts; a second call would panic on the duplicate mux entry,
// which is intentional — a double-boot is a wiring bug, not something to
// paper over.
func (s *Server) EnableBrowse(baseURL string, bs *browse.Server) {
	s.browseBase = baseURL
	s.browse = bs
	// The reverse proxy to the loopback browse origin. Used by the second
	// listener (browse proxy), not the main mux — see StartBrowse.
	s.browseProxy = newBrowseProxy(baseURL)
	if s.browseProxy == nil {
		panic("EnableBrowse: invalid browse base URL: " + baseURL)
	}
	s.mux.HandleFunc("GET /api/browse/config", s.authMiddleware(s.handleBrowseConfig))
	s.mux.HandleFunc("GET /api/browse/cdp/{stateKey}", s.authMiddleware(s.handleBrowseCDP))
	s.mux.HandleFunc("POST /api/browse/grant", s.authMiddleware(s.handleBrowseGrant))
	s.mux.HandleFunc("POST /api/browse/revoke", s.authMiddleware(s.handleBrowseRevoke))
	s.mux.HandleFunc("POST /api/browse/upload", s.authMiddleware(s.handleBrowseUpload))
	s.mux.HandleFunc("POST /api/browse/bypass", s.authMiddleware(s.handleBrowseBypass))
	s.mux.HandleFunc("GET /api/browse/processes", s.authMiddleware(s.handleBrowseProcesses))
	// Bridge server-authoritative nav events onto the SSE bus. The first
	// publisher arg (stateKey) is redundant with ev.StateKey — ignore it and
	// treat ev.StateKey as the single source of truth so the SPA and the bus
	// never disagree.
	bs.SetNavPublisher(func(_ string, ev browse.NavEvent) {
		s.publishBrowseNav(ev)
	})
	bs.SetTitlePublisher(func(_ string, ev browse.TitleEvent) {
		s.publishBrowseTitle(ev)
	})
	bs.SetNewTabPublisher(func(_ string, ev browse.NewTabEvent) {
		s.publishBrowseNewTab(ev)
	})
	// The browser agent tool drives the Chrome of the machine running the
	// session. On a remote-mode host that is the host's own Chrome: a remote
	// project's session runs there, and its tabs are reached headless. StartBrowse
	// replaces these with the client's browser (wireRemoteHTRSurfaces) when the
	// host has an htrcli token to reach it with.
	s.handler.browseSurfaces = browseAgentSurfaces{bs: bs}
}

// browseProxyGate wraps a browse-proxy handler with the two protections the
// proxy routes need because they sit OUTSIDE authMiddleware (iframes and
// WebSockets cannot send an Authorization header):
//
//  1. A cheap structural pre-filter. The browse origin accepts a request only
//     if it carries a one-time __grant (the first navigation) or the
//     ocode_browse session cookie (every later request and subresource).
//     Anything with neither is rejected here, so an unauthenticated flood
//     never costs a loopback round-trip. This mirrors browse.authStore.
//  2. Per-IP rate limiting, shared with the API auth path. A pre-filter
//     rejection counts as a failure, so repeated unauthenticated probes lock
//     the IP out (5 failures → 1 minute) exactly like bad credentials do.
//
// A request that passes the pre-filter still faces the browse origin's full
// auth (grant redemption, cookie session, origin check for CDP); a 401/403
// from there also counts as a rate-limit failure, so a forged __grant or
// cookie cannot be replayed without limit. The listener is separate from the
// SPA's, so a browsed page is cross-origin with /api/*.
func (s *Server) browseProxyGate(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ip := realIP(r)
		if s.rl.isBlocked(ip) {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if r.URL.Query().Get("__grant") == "" {
			if _, err := r.Cookie("ocode_browse"); err != nil {
				s.rl.recordFailure(ip)
				http.Error(w, "browse: unauthorized", http.StatusUnauthorized)
				return
			}
		}
		// A request that passed the pre-filter but is rejected downstream
		// (forged grant, stale cookie) still counts against the IP.
		rec := &statusRecorder{ResponseWriter: w}
		next(rec, r)
		if rec.status == http.StatusUnauthorized || rec.status == http.StatusForbidden {
			s.rl.recordFailure(ip)
		}
	}
}

// handleBrowseRootRelative is the browse-proxy listener's root: a dev-server
// module import that escaped the /b/ or /api/remote/{host}/browse mount is
// redirected onto the route its Referer came from (browse.RootRelativeRedirect).
// No upstream call, no cookie; a blocked IP is still refused.
func (s *Server) handleBrowseRootRelative(w http.ResponseWriter, r *http.Request) {
	if s.rl.isBlocked(realIP(r)) {
		http.Error(w, "too many requests", http.StatusTooManyRequests)
		return
	}
	loc, ok := browse.RootRelativeRedirect(r.Header.Get("Referer"), r.URL.EscapedPath(), r.URL.RawQuery)
	if !ok {
		browse.WriteRootRelativeNotFound(w, r, log.Default())
		return
	}
	http.Redirect(w, r, loc, http.StatusTemporaryRedirect)
}

// statusRecorder captures the status a handler writes. Unwrap lets
// http.ResponseController (used by httputil.ReverseProxy for Flush and for
// the websocket Hijack) reach the underlying writer.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// publishBrowseNav fans a browse NavEvent onto the unified bus as a
// project/global-scoped event. The stateKey rides inside ev.Data — it is NOT
// the bus session id, so "browse_nav" must never be added to
// sessionScopedEvents. The SPA's existing EventSource picks it up and routes
// by data.state_key (see web browserStore.applyNavEvent, Part 08).
// SSE payload shape: event "browse_nav", data {state_key, url, status, mode, error?}.
func (s *Server) publishBrowseNav(ev browse.NavEvent) {
	s.handler.bus.Publish("browse_nav", "", "", ev)
}

// publishBrowseTitle fans a browse TitleEvent onto the unified bus as a
// project/global-scoped event. Like browse_nav, the stateKey rides inside
// ev.Data - "browse_title" must never be added to sessionScopedEvents.
// SSE payload shape: event "browse_title", data {state_key, title, url?}.
func (s *Server) publishBrowseTitle(ev browse.TitleEvent) {
	s.handler.bus.Publish("browse_title", "", "", ev)
}

// publishBrowseNewTab fans a browse NewTabEvent onto the unified bus as a
// project/global-scoped event announcing a stateKey the SPA has never seen
// before (Cmd/Ctrl+click, target="_blank", window.open). Like browse_nav,
// "browse_newtab" must never be added to sessionScopedEvents.
// SSE payload shape: event "browse_newtab", data {state_key, url, project?}.
// `project` (owning project root) is omitempty — currently unset because the
// browse subsystem has no opener→project mapping, so the SPA files such tabs
// under the active project. A future backend may populate it; the SPA already
// routes by it when present, so populating it is wire-compatible.
func (s *Server) publishBrowseNewTab(ev browse.NewTabEvent) {
	s.handler.bus.Publish("browse_newtab", "", "", ev)
}

// BrowseOptions carries the headless-Chrome configuration for the browse
// origin. ChromePath overrides binary discovery; IdleTimeoutMinutes is how
// long the shared Chrome process idles before shutdown (0 → package default);
// ScreencastQuality is the CDP screencast JPEG quality 1-100 (0 → default 85);
// Supervisor is the server-owned process supervisor Chrome is launched
// through (srv.ProcessSupervisor()).
// HTR carries the HTR NControl companion (supervised `htrcli serve` daemon
// + extension preload); zero value disables it.
type BrowseOptions struct {
	ChromePath         string
	IdleTimeoutMinutes int
	ScreencastQuality  int
	HTREnabled         bool
	HTRExtensionPath   string
	HTRCliPath         string
	HTRPort            int
	HTRSocketPath      string
	HTRNativeHostName  string
	// HTRShared selects the shared htrcli daemon (true, the default); false
	// keeps the ocode-managed private daemon. HTRToken overrides the bearer
	// token ocode would otherwise read from htrcli's own config.
	//
	// Both fields exist here because StartBrowse re-materialises a
	// config.BrowserConfig from these options. Dropping either silently
	// resolves every session to the private daemon on 3846, so any change to
	// this struct must be mirrored in LoadBrowseOptions and StartBrowse.
	HTRShared bool
	HTRToken  string
	NoSandbox bool
	// RemoteDebugging exposes Chrome's loopback-only DevTools port (browser.remote_debugging).
	RemoteDebugging bool
	Supervisor      *tool.ProcessSupervisor
}

// LoadBrowseOptions loads the complete embedded-browser configuration while
// retaining canonical defaults when the on-disk config is unavailable or
// invalid. All startup paths use this helper so HTR overrides cannot diverge.
func LoadBrowseOptions(supervisor *tool.ProcessSupervisor) *BrowseOptions {
	browser := config.DefaultBrowserConfig()
	if ocfg, err := config.LoadOcodeConfigCopy(); err == nil && ocfg != nil {
		browser = ocfg.Browser
	} else if err != nil {
		log.Printf("server: load ocode config for browser options: %v (using defaults)", err)
	}
	return &BrowseOptions{
		ChromePath:         browser.ChromePath,
		IdleTimeoutMinutes: browser.IdleTimeoutMinutes,
		ScreencastQuality:  browser.ScreencastQuality,
		HTREnabled:         browser.HTREnabled,
		HTRExtensionPath:   browser.HTRExtensionPath,
		HTRCliPath:         browser.HTRCliPath,
		HTRPort:            browser.HTRPort,
		HTRSocketPath:      browser.HTRSocketPath,
		HTRNativeHostName:  browser.HTRNativeHostName,
		HTRShared:          browser.HTRShared,
		HTRToken:           browser.HTRToken,
		NoSandbox:          browser.NoSandbox,
		RemoteDebugging:    browser.RemoteDebugging,
		Supervisor:         supervisor,
	}
}

// browserConfigFromBrowseOptions re-materialises the config.StartBrowse needs
// from the flat options it is handed.
//
// It exists as a named function so the relay is testable and so it stays visibly
// paired with LoadBrowseOptions: both spell out every HTR field, and a field
// added to one and forgotten in the other silently downgrades the shared daemon
// to the private one rather than failing. Add new fields here and there
// together.
func browserConfigFromBrowseOptions(opts *BrowseOptions) config.BrowserConfig {
	return config.BrowserConfig{
		ChromePath:        opts.ChromePath,
		HTREnabled:        opts.HTREnabled,
		HTRExtensionPath:  opts.HTRExtensionPath,
		HTRCliPath:        opts.HTRCliPath,
		HTRPort:           opts.HTRPort,
		HTRSocketPath:     opts.HTRSocketPath,
		HTRNativeHostName: opts.HTRNativeHostName,
		HTRShared:         opts.HTRShared,
		HTRToken:          opts.HTRToken,
	}
}

// StartBrowse stands up the isolated browse origin: a second loopback
// listener serving local page content cross-origin from the SPA (external
// URLs are rendered by headless Chrome via CDP, not proxied). It binds
// 127.0.0.1:0, registers the SPA-facing endpoints on srv, and serves in a
// background goroutine. token is the main-origin API token, handed to the
// browse server for future grant-validation needs (never exposed on browse
// responses). spaOrigin is the main server's actual bound origin (e.g.
// "http://127.0.0.1:4096") — callers must pass the address from their bound
// listener, not srv.Addr(), which keeps the literal ":0" when the port was
// requested as random. opts carries the chrome-mode configuration; a nil
// opts uses defaults (chrome discovered from env/platform, supervisor
// omitted — chrome mode then reports "not configured" on first use).
// Callers: desktop boot, the CLI serve path, and the TUI /rc server.
func StartBrowse(srv *Server, token string, spaOrigin string, opts *BrowseOptions) error {
	var bOpts browse.Options
	if opts != nil {
		htr, htrNotice := resolveManagedHTROptions(browserConfigFromBrowseOptions(opts))
		if srv.remoteMode {
			// An SSH remote reaches the client's htrcli daemon through the
			// ephemeral `ssh -R <port>` forward (StartHTRReverseForward). A
			// daemon spawned here would claim that same loopback port first and
			// make the forward fail with "remote port forwarding failed".
			htr.Enabled = false
			htrNotice = ""
		}
		bOpts = browse.Options{
			ChromePath:        opts.ChromePath,
			IdleTimeout:       time.Duration(opts.IdleTimeoutMinutes) * time.Minute,
			ScreencastQuality: opts.ScreencastQuality,
			NoSandbox:         opts.NoSandbox,
			RemoteDebugging:   opts.RemoteDebugging,
			Supervisor:        opts.Supervisor,
			HTR:               htr,
			HTRNotice:         htrNotice,
		}
		srv.SetHTRNotice(htrNotice)
	}
	bOpts.RemoteMode = srv.remoteMode
	// Persistent Chrome profile so cookies/logins survive restarts. One
	// profile per data dir (Chrome is one process per ocode server, shared
	// across projects), like a normal browser profile.
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		return fmt.Errorf("browse profile dir: %w", err)
	}
	bOpts.ProfileDir = filepath.Join(dataDir, "browse", "chrome-profile")
	bs := browse.New(token, log.Default(), bOpts)
	bs.SetSPAOrigin(spaOrigin)
	bln, bBase, err := bs.Listen("127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("browse listen: %w", err)
	}
	// Register endpoints before serving so a startup wiring mistake surfaces
	// synchronously instead of as a 404 at first panel open.
	srv.EnableBrowse(bBase, bs)
	srv.enableTabOrigins(browseProxyBindHost(spaOrigin), newTabPortStoreAt(filepath.Join(dataDir, "browse", "tab-ports.json")))
	if srv.remoteMode {
		var htrToken string
		if opts != nil {
			htrToken = browserConfigFromBrowseOptions(opts).HTRToken
		}
		srv.wireRemoteHTRSurfaces(htrToken)
	}

	// Second listener: the browse proxy. This serves the browse-proxy routes
	// (/b/, /__ocode_capture.js, /api/remote/{host}/browse/...) on its OWN
	// port so browsed pages are cross-origin with the SPA (origin isolation).
	// It binds the same host as the main server so a direct LAN client can
	// reach it; over Tailscale the phone reaches it via the separate HTTPS
	// mount (tailscale serve --https=<proxyHTTPSPort>).
	proxyHost := browseProxyBindHost(spaOrigin)
	proxyLn, err := net.Listen("tcp", net.JoinHostPort(proxyHost, "0"))
	if err != nil {
		return fmt.Errorf("browse proxy listen: %w", err)
	}
	proxyPort := proxyLn.Addr().(*net.TCPAddr).Port
	proxyMux := http.NewServeMux()
	proxyMux.Handle("/b/", srv.browseProxyGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.browseProxy.ServeHTTP(w, r)
	})))
	proxyMux.Handle("/__ocode_capture.js", srv.browseProxyGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.browseProxy.ServeHTTP(w, r)
	})))
	proxyMux.Handle("/__ocode_capture_lib.js", srv.browseProxyGate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		srv.browseProxy.ServeHTTP(w, r)
	})))
	proxyMux.HandleFunc("/api/remote/{host}/browse/{rest...}", srv.browseProxyGate(func(w http.ResponseWriter, r *http.Request) {
		srv.handleRemoteBrowseProxy(w, r, r.PathValue("host"))
	}))
	// Root-relative dev-server imports escape the /b/ (or remote) mount and
	// land here; redirect them onto the route their Referer came from. Not
	// gated: a remote mount's browse cookie is path-scoped to the mount, so
	// these requests carry none, and the redirected request is gated anyway.
	proxyMux.HandleFunc("/", srv.handleBrowseRootRelative)
	proxyHS := &http.Server{Handler: proxyMux}
	// Wrap the browse proxy listener with TLS when the main server does,
	// so the browse origin scheme matches the SPA's scheme (https vs http)
	// and mixed content is not blocked.
	if srv.localTLS != nil {
		proxyLn = NewSniffTLSListener(proxyLn, srv.localTLS)
	}
	srv.shutdownMu.Lock()
	srv.browseProxyLn = proxyLn
	srv.browseProxyPort = proxyPort
	srv.browseProxyHS = proxyHS
	srv.shutdownMu.Unlock()
	if srv.tsShare != nil {
		srv.tsShare.setBrowseProxyPort(proxyPort)
	}
	crashguard.Go(func() {
		if err := proxyHS.Serve(proxyLn); err != nil && err != http.ErrServerClosed {
			log.Printf("browse proxy: serve on %d exited: %v", proxyPort, err)
		}
	})
	log.Printf("browse proxy: listening on %s:%d", proxyHost, proxyPort)

	bhs := &http.Server{Handler: bs.Handler()}
	srv.shutdownMu.Lock()
	srv.browseLn = bln
	srv.browseHTTPServer = bhs
	srv.shutdownMu.Unlock()
	go func() {
		if err := bhs.Serve(bln); err != nil {
			log.Printf("browse: serve on %s exited: %v", bBase, err)
		}
	}()
	log.Printf("browse: origin listening on %s", bBase)
	// HTR companion (non-fatal): supervised `htrcli serve` daemon. Enabled by
	// default for managed Chrome; shared leases keep it alive while another
	// ocode process is using it. A healthy existing daemon is reused.
	//
	// EnsureHTRServe confirms only that a daemon it spawned is alive and returns
	// immediately; health is verified on a background goroutine. That means a
	// daemon which never becomes healthy is reported AFTER this function has
	// returned, so the notice is wired through cdp.SetStatusFunc rather than
	// being decided here. The sink writes into srv.htrNotice under its own lock
	// and never takes srv's map lock or the handler's.
	if opts != nil && bOpts.HTR.Enabled {
		cdp.SetStatusFunc(srv.SetHTRNotice)
		if st, err := cdp.EnsureHTRServe(srv.ProcessSupervisor(), bOpts.HTR, log.Default()); err != nil {
			notice := "HTR automation is unavailable: " + err.Error() + ". Browsing continues without the HTR extension."
			srv.SetHTRNotice(notice)
			log.Printf("browse: %s", notice)
		} else {
			log.Printf("browse: htr daemon %s running=%v owned=%v", st.Addr, st.Running, st.Owned)
		}
	}
	return nil
}

// browsePort returns the port the browse origin listener bound, or 0 when
// StartBrowse did not succeed.
func (s *Server) browsePort() int {
	s.shutdownMu.Lock()
	ln := s.browseLn
	s.shutdownMu.Unlock()
	if ln == nil {
		return 0
	}
	if addr, ok := ln.Addr().(*net.TCPAddr); ok {
		return addr.Port
	}
	return 0
}

// browseProxyBaseURL is the browse-proxy listener's origin as THIS client must
// reach it; "" when the listener is not up. Shared by the local and the remote
// (`?host=`) browse config so a phone on the tailnet reaches a remote project's
// browser through the same shared HTTPS URL it already uses for a local one.
func (s *Server) browseProxyBaseURL(r *http.Request) string {
	base, _ := s.browseOriginFor(r)
	return base
}

// browseOriginFor resolves how this client reaches the browse origin.
//
// streamViaMain is true ONLY when the client is off-machine AND there is no
// shared origin to reach: the browse proxy listener exists, but neither the
// same-site loopback origin (this client is not local) nor a Tailscale share is
// available. In that case the SPA must stream through the main origin's
// /api/browse/cdp route. A tailnet client that CAN reach the shared HTTPS mount
// gets streamViaMain=false: it loads pages in the iframe as before, and forcing
// Chrome mode on it would replace a working page with "chrome not found" when
// Chrome is unconfigured.
func (s *Server) browseOriginFor(r *http.Request) (baseURL string, streamViaMain bool) {
	local := browseClientIsLocal(r)
	// A client that is not local cannot use the same-site origin at all. Whether
	// that means "stream over the main origin" depends on the shared URL below,
	// and on whether the browse proxy exists at all.
	streamViaMain = !local
	if s.browseProxyPort == 0 {
		return "", streamViaMain
	}
	reqHost := requestHostName(r)
	// Same-site: when the SPA is loaded directly from this machine (desktop
	// webview or a local browser), the browse origin MUST share that host
	// so the SameSite=Lax browse cookie is treated as first-party. A
	// cross-origin (tailnet) browse origin makes the cookie third-party,
	// which WKWebView/Safari ITP blocks, breaking local-mode navigation
	// with 401 "browse: unauthorized". Remote, phone and proxied clients
	// keep the Tailscale HTTPS URL so they can reach the proxy. The peer
	// address decides, never Host: a proxied tailnet request arrives from
	// 127.0.0.1 with a loopback Host, so Host alone would send it local.
	// Known limitation: a client tunnelled to this server over SSH -L or a
	// port forward also arrives from 127.0.0.1 with no proxy headers, so it
	// is indistinguishable from the local desktop webview here and gets the
	// local-origin base URL rather than the Tailscale one. No header or
	// listener distinguishes the two reliably, so the shortcut is kept.
	if !local && s.handler.tailscaleShareSnapshot != nil {
		if st := s.handler.tailscaleShareSnapshot(); st.Running && st.BrowseURL != "" {
			return st.BrowseURL, false
		}
	}
	scheme := s.browseProxyScheme(r)
	return scheme + "://" + net.JoinHostPort(reqHost, strconv.Itoa(s.browseProxyPort)), streamViaMain
}

// requestHostName returns the host part of r.Host with any port and IPv6
// brackets removed. One derivation for every browse-origin decision, so the
// locality predicate and the constructed fallback cannot disagree.
func requestHostName(r *http.Request) string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.Trim(host, "[]")
}

// browseClientIsLocal reports whether the SPA runs on this machine (desktop
// webview or a local browser) rather than behind a proxy or on another device.
// The peer address decides, never Host alone: a proxied tailnet request
// arrives from 127.0.0.1 with a loopback Host.
func browseClientIsLocal(r *http.Request) bool {
	return isLoopbackRequest(r) && !requestViaProxy(r) && isLoopbackName(requestHostName(r))
}

// handleBrowseCDP serves the Chrome-mode screencast socket on the main origin.
// A client that is not local cannot count on reaching the separate browse
// listener, so it streams from this machine's Chrome through here instead.
// The one-time grant and the SPA-origin check inside browse.ServeCDP still
// apply on top of authMiddleware. A ?host= request is a remote host's socket:
// it is proxied to that host and never served from this machine's Chrome.
func (s *Server) handleBrowseCDP(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		s.handleRemoteBrowseCDP(w, r, host)
		return
	}
	if s.browse == nil {
		writeError(w, http.StatusServiceUnavailable, "browse origin not available")
		return
	}
	s.browse.ServeCDP(w, r, terminalUpgradeRespHeader(r))
}

func (s *Server) handleBrowseConfig(w http.ResponseWriter, r *http.Request) {
	if host := hostParam(r); host != "" {
		s.handleRemoteBrowseConfig(w, r, host)
		return
	}
	// The browse proxy is served on a separate listener (browseProxyPort)
	// so browsed pages are cross-origin with the SPA. Build the base URL
	// from the request host so a remote client (phone) reaches the proxy
	// on the same host it already uses for the main server.
	// When the browse proxy listener is up (normal boot), point the SPA at
	// it so browsed pages are cross-origin. Prefer the shared HTTPS URL when
	// the instance is exposed via Tailscale (second mount on the browse port).
	baseURL, streamViaMain := s.browseOriginFor(r)
	if baseURL == "" {
		baseURL = sameSiteBrowseBase(s.browseBase, r.Host)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"base_url":        baseURL,
		"htr_notice":      s.HTRNotice(),
		"remote_mode":     s.remoteMode,
		"stream_via_main": streamViaMain,
	})
}

// proxyForwardingHeaders are set by a reverse proxy in front of this server:
// tailscale serve/funnel adds the X-Forwarded-* and Tailscale-User-* family.
var proxyForwardingHeaders = []string{
	"Forwarded",
	"X-Forwarded-For",
	"X-Forwarded-Host",
	"X-Forwarded-Proto",
	"Tailscale-User-Login",
	"Tailscale-User-Name",
	"Tailscale-Headers-Info",
}

// requestViaProxy reports whether a reverse proxy relayed the request. A
// request that carries any forwarding header came through a proxy, even when
// that proxy connects from loopback. Presence is what counts, so an empty
// header value still counts.
func requestViaProxy(r *http.Request) bool {
	for _, h := range proxyForwardingHeaders {
		if len(r.Header.Values(h)) > 0 {
			return true
		}
	}
	return false
}

// browseProxyScheme returns the scheme of the browse proxy base URL. The
// browse proxy listener speaks TLS only when localTLS is set: the sniff
// listener then serves TLS and plain HTTP on one port. The localTLS gate is
// the actual safety property, so https is never advertised to a plain
// listener. Given a TLS listener, https is chosen for a real TLS request
// (r.TLS) or for X-Forwarded-Proto: https.
// That header is a hint from the proxy, not a trust boundary: a spoofed header
// can at worst pick https for a listener that already serves it, which the
// sniff listener accepts. Known limitation: a TLS-terminating reverse proxy in
// front of a server without localTLS still gets http:// (mixed content),
// because that listener cannot serve TLS.
func (s *Server) browseProxyScheme(r *http.Request) string {
	if s.localTLS == nil {
		return "http"
	}
	if r.TLS != nil {
		return "https"
	}
	if r.Header.Get("X-Forwarded-Proto") == "https" {
		return "https"
	}
	return "http"
}

// sameSiteBrowseBase rewrites base's hostname to the loopback hostname the
// SPA was loaded from (reqHost). The browse session cookie is SameSite=Lax,
// and browsers treat localhost, 127.0.0.1 and ::1 as distinct sites, so an
// iframe on 127.0.0.1 under a SPA on localhost never receives the cookie and
// every local-mode navigation fails with 401. Non-loopback SPA hosts cannot
// reach the loopback listener at all, so base is returned unchanged.
func sameSiteBrowseBase(base, reqHost string) string {
	reqName := reqHost
	if h, _, err := net.SplitHostPort(reqHost); err == nil {
		reqName = h
	}
	if !isLoopbackName(reqName) {
		return base
	}
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	u.Host = net.JoinHostPort(reqName, u.Port())
	return u.String()
}

// newBrowseProxy creates a reverse proxy to the browse origin (loopback
// listener). It forwards all requests including WebSocket upgrades for CDP.
func newBrowseProxy(baseURL string) *httputil.ReverseProxy {
	target, err := url.Parse(baseURL)
	if err != nil {
		return nil
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	proxy.FlushInterval = -1 // immediate flush for streaming/screencast
	proxy.Director = func(req *http.Request) {
		req.URL.Scheme = target.Scheme
		req.URL.Host = target.Host
		req.Host = target.Host
	}
	proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		log.Printf("browse proxy: %v", err)
		http.Error(w, "browse proxy error", http.StatusBadGateway)
	}
	return proxy
}

// isLoopbackName: "localhost", "*.localhost", or a loopback IP literal
// (with or without IPv6 brackets).
func isLoopbackName(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(strings.Trim(h, "[]"), "."))
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.IsLoopback()
}

func (s *Server) handleBrowseGrant(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StateKey string `json:"state_key"`
		// ProjectPath joins the owning project's shared-login pool when
		// it validates against allowedProjectRoots (server-side). Forged
		// or unknown values degrade to a per-surface grant.
		ProjectPath string `json:"project_path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("browse grant: decode request body: %v", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if req.StateKey == "" {
		log.Printf("browse grant: missing state_key")
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	grant := s.mintBrowseGrantForProject(r, req.StateKey, req.ProjectPath)
	writeJSON(w, http.StatusOK, map[string]string{"grant": grant})
}

// requestOrigin returns the origin the SPA page was loaded from, as the
// browser reports it: the Origin header (always sent on POST fetches), else
// reconstructed from the request scheme + Host. This — not the server's
// bound listener address — is the only value the capture script's
// postMessage(targetOrigin) will match.
func requestOrigin(r *http.Request) string {
	if o := r.Header.Get("Origin"); o != "" && o != "null" {
		return o
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// handleBrowseRevoke tears down the browse session for a stateKey (panel
// close). Idempotent: revoking an unknown key is a no-op on the browse side.
func (s *Server) handleBrowseRevoke(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StateKey string `json:"state_key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("browse revoke: decode request body: %v", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if req.StateKey == "" {
		log.Printf("browse revoke: missing state_key")
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	s.browse.Revoke(req.StateKey)
	s.revokeTabOrigins(r, req.StateKey)
	// A closed browse panel must lose its vault access: the surface id is the
	// browse state key.
	if s.handler != nil {
		s.handler.VaultLockSurface(req.StateKey)
	}
	if err := os.RemoveAll(browseUploadDir(req.StateKey)); err != nil {
		log.Printf("browse revoke: remove upload dir for %s: %v", req.StateKey, err)
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleBrowseProcesses returns per-tab CPU/memory for live Chrome targets.
// Local-mode surfaces have no OS process and are never included. When Chrome
// is not running (or the manager is a test fake) the result is an empty
// list - never an error - so the Processes panel simply keeps estimate rows.
func (s *Server) handleBrowseProcesses(w http.ResponseWriter, r *http.Request) {
	var stats []browse.BrowserProcessStat
	if s.browse != nil {
		stats = s.browse.BrowserProcesses(r.Context())
	}
	if stats == nil {
		stats = []browse.BrowserProcessStat{}
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(stats); err != nil {
		log.Printf("browse processes: failed to encode response: %v", err)
	}
}

// maxBrowseUploadFiles bounds one Chrome-mode file-chooser answer.
const maxBrowseUploadFiles = 20

// browseUploadDir is where one stateKey's chooser files land so headless
// Chrome (same machine) can read them via DOM.setFileInputFiles. Replaced
// on every upload, removed on revoke.
func browseUploadDir(stateKey string) string {
	sum := sha256.Sum256([]byte(stateKey))
	return filepath.Join(os.TempDir(), "ocode-browse-uploads", hex.EncodeToString(sum[:8]))
}

// handleBrowseUpload answers a Chrome-mode file chooser: multipart form with
// state_key + one or more "files" parts. Files are written to a per-stateKey
// temp dir and handed to the pending chooser. 409 when no chooser is
// waiting (page moved on / picker answered twice).
func (s *Server) handleBrowseUpload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		log.Printf("browse upload: parse multipart: %v", err)
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	stateKey := r.FormValue("state_key")
	if stateKey == "" {
		log.Printf("browse upload: missing state_key")
		writeError(w, http.StatusBadRequest, "missing state_key")
		return
	}
	parts := r.MultipartForm.File["files"]
	if len(parts) == 0 {
		writeError(w, http.StatusBadRequest, "no files provided in 'files' field")
		return
	}
	if len(parts) > maxBrowseUploadFiles {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("too many files (max %d)", maxBrowseUploadFiles))
		return
	}
	dir := browseUploadDir(stateKey)
	if err := os.RemoveAll(dir); err != nil {
		log.Printf("browse upload: clear %s: %v", dir, err)
		writeError(w, http.StatusInternalServerError, "failed to prepare upload dir")
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("browse upload: mkdir %s: %v", dir, err)
		writeError(w, http.StatusInternalServerError, "failed to prepare upload dir")
		return
	}
	paths := make([]string, 0, len(parts))
	for i, fh := range parts {
		name := filepath.Base(fh.Filename)
		if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
			name = fmt.Sprintf("upload-%d", i)
		}
		dst := filepath.Join(dir, name)
		if err := copyMultipartFile(fh, dst); err != nil {
			log.Printf("browse upload: save %s: %v", fh.Filename, err)
			writeError(w, http.StatusInternalServerError, "failed to save upload")
			return
		}
		paths = append(paths, dst)
	}
	if err := s.browse.SetFiles(r.Context(), stateKey, paths); err != nil {
		log.Printf("browse upload: set files for %s: %v", stateKey, err)
		if errors.Is(err, cdp.ErrNoFileChooser) || errors.Is(err, cdp.ErrNoTarget) {
			writeError(w, http.StatusConflict, "no file chooser is waiting for files")
			return
		}
		writeError(w, http.StatusBadGateway, "chrome mode unavailable: "+err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func copyMultipartFile(fh *multipart.FileHeader, dst string) error {
	src, err := fh.Open()
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func (s *Server) handleBrowseBypass(w http.ResponseWriter, r *http.Request) {
	var req struct {
		StateKey string `json:"state_key"`
		Host     string `json:"host"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Printf("browse bypass: decode request body: %v", err)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if req.StateKey == "" || req.Host == "" {
		http.Error(w, "state_key and host required", http.StatusBadRequest)
		return
	}
	// Frontend is untrusted — canonicalize and validate that the host is
	// actually a private/loopback literal. Public hosts must never be
	// bypassable, even if the SPA is compromised.
	host := strings.TrimSpace(req.Host)
	if !browse.IsPrivateHost(host) {
		http.Error(w, "bypass only allowed for private hosts", http.StatusBadRequest)
		return
	}
	s.browse.AllowBypass(req.StateKey, host)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleChat(w, r)
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListSessions(w, r)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleGetSession(w, r, id)
}

func (s *Server) handleSessionState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSessionState(w, r, id)
}

func (s *Server) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSessionStatus(w, r, id)
}

func (s *Server) handleSessionCommStatus(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSessionCommStatus(w, r, id)
}

func (s *Server) handleSessionQueue(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSessionQueue(w, r, id)
}

func (s *Server) handleSearchSession(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSearchSession(w, r, id)
}

// handleListSessionUserMessages backs GET /api/sessions/{id}/user-messages —
// the authoritative list of the user's own message indices, used by the
// web/desktop alt+up/alt+down transcript jump.
func (s *Server) handleListSessionUserMessages(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleListSessionUserMessages(w, r, id)
}

func (s *Server) handlePulse(w http.ResponseWriter, r *http.Request) {
	s.handler.HandlePulse(w, r)
}

func (s *Server) handlePulseAssistant(w http.ResponseWriter, r *http.Request) {
	s.handler.HandlePulseAssistant(w, r)
}

func (s *Server) handleSelectPulseChat(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSelectPulseChat(w, r)
}

func (s *Server) handleNewPulseChat(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleNewPulseChat(w, r)
}

func (s *Server) handleListPulseChats(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListPulseChats(w, r)
}

func (s *Server) handleGetPulseModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPulseModel(w, r)
}

func (s *Server) handleSetPulseModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPulseModel(w, r)
}

func (s *Server) handleGetPulseSystemPrompt(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPulseSystemPrompt(w, r)
}

func (s *Server) handleSetPulseSystemPrompt(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPulseSystemPrompt(w, r)
}

func (s *Server) handleGetPulseAutoReceive(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPulseAutoReceive(w, r)
}

func (s *Server) handleSetPulseAutoReceive(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPulseAutoReceive(w, r)
}

func (s *Server) handleGetPulseAutoGapMs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPulseAutoGapMs(w, r)
}

func (s *Server) handleSetPulseAutoGapMs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPulseAutoGapMs(w, r)
}

func (s *Server) handleGetPulseAutoCompact(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPulseAutoCompact(w, r)
}

func (s *Server) handleSetPulseAutoCompact(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPulseAutoCompact(w, r)
}

func (s *Server) handleGetPulseCompactThresholds(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPulseCompactThresholds(w, r)
}

func (s *Server) handleSetPulseCompactThresholds(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPulseCompactThresholds(w, r)
}

func (s *Server) handleSetSessionModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSetSessionModel(w, r, id)
}

func (s *Server) handleSetSessionCwd(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSetSessionCwd(w, r, id)
}

func (s *Server) handleClearSessionModel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleClearSessionModel(w, r, id)
}

func (s *Server) handlePutSessionViewer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandlePutSessionViewer(w, r, id)
}

func (s *Server) handleDeleteSessionViewer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleDeleteSessionViewer(w, r, id)
}

func (s *Server) handleSetSessionThinkingBudget(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSetSessionThinkingBudget(w, r, id)
}

func (s *Server) handleClearSessionThinkingBudget(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleClearSessionThinkingBudget(w, r, id)
}

func (s *Server) handleGetSessionTodo(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetSessionTodo(w, r, r.PathValue("id"))
}

func (s *Server) handleGetSessionGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleGetSessionGoal(w, r, id)
}

func (s *Server) handleSetSessionGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSetSessionGoal(w, r, id)
}

func (s *Server) handleClearSessionGoal(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleClearSessionGoal(w, r, id)
}

func (s *Server) handleSendMessage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.handler.HandleSendMessage(w, r, id)
}

func (s *Server) handleChatStream(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleChatStream(w, r)
}

func (s *Server) handleSessionMessages(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSessionMessages(w, r)
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleEvents(w, r)
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListModels(w, r)
}

func (s *Server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGitStatus(w, r)
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGitDiff(w, r)
}

func (s *Server) handleGetTheme(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetTheme(w, r)
}

// debugRuntimeStats reports process-wide Go runtime memory/goroutine stats.
// This is process totals, not per-session — attributing heap usage to an
// individual session would require per-session profiling, which pprof (also
// wired at /debug/pprof/) provides instead.
type debugRuntimeStats struct {
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	HeapSysBytes   uint64 `json:"heap_sys_bytes"`
	SysBytes       uint64 `json:"sys_bytes"`
	NumGoroutine   int    `json:"num_goroutine"`
	NumGC          uint32 `json:"num_gc"`
	Uptime         string `json:"uptime"`
}

func (s *Server) handleDebugRuntime(w http.ResponseWriter, r *http.Request) {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	writeJSON(w, http.StatusOK, debugRuntimeStats{
		HeapAllocBytes: m.HeapAlloc,
		HeapSysBytes:   m.HeapSys,
		SysBytes:       m.Sys,
		NumGoroutine:   runtime.NumGoroutine(),
		NumGC:          m.NumGC,
		Uptime:         time.Since(s.startedAt).String(),
	})
}

func (s *Server) handleSyncLoginStart(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSyncLoginStart(w, r)
}

func (s *Server) handleSyncLoginPoll(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSyncLoginPoll(w, r)
}

func (s *Server) handleSyncStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSyncStatus(w, r)
}

func (s *Server) handleSyncLogout(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSyncLogout(w, r)
}

func (s *Server) handleSyncSync(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSyncNow(w, r)
}

func (s *Server) handleListThemes(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListThemes(w, r)
}

func (s *Server) handleFileTree(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleFileTree(w, r)
}

func (s *Server) handleFileSearch(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleFileSearch(w, r)
}

func (s *Server) handleFileSearchStream(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleFileSearchStream(w, r)
}

func (s *Server) handleFileContent(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleFileContent(w, r)
}

func (s *Server) handleFileRaw(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleFileRaw(w, r)
}

func (s *Server) handleFileAccess(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleFileAccess(w, r)
}

func (s *Server) handleMediaToken(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleMediaToken(w, r)
}

func (s *Server) handleSaveFileContent(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSaveFileContent(w, r)
}

func (s *Server) handleSaveFileRaw(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSaveFileRaw(w, r)
}

func (s *Server) handleGrantFilePath(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGrantFilePath(w, r)
}

func (s *Server) handleRevokeFilePath(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRevokeFilePath(w, r)
}

func (s *Server) handleListFileGrants(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListFileGrants(w, r)
}

func (s *Server) handleOpenFile(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleOpenFile(w, r)
}

func (s *Server) handleSecretInit(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSecretInit(w, r)
}

func (s *Server) handleSecretScan(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSecretScan(w, r)
}

func (s *Server) handleSecretEncrypt(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSecretEncrypt(w, r)
}

func (s *Server) handleSecretDecrypt(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSecretDecrypt(w, r)
}

func (s *Server) handleSecretRekey(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSecretRekey(w, r)
}

func (s *Server) handleSecretCancel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSecretCancel(w, r)
}

func (s *Server) handleUploads(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleUploads(w, r)
}

func (s *Server) handleUploadFile(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleUploadFile(w, r)
}

// Listen binds a TCP listener for the server. If the requested port is already
// in use it walks forward to the next free port (up to maxPortAttempts) and
// updates s.addr to the address actually bound, so callers can read the real
// port back from s.addr afterwards.
func (s *Server) Listen() (net.Listener, error) {
	const maxPortAttempts = 20

	host, portStr, err := net.SplitHostPort(s.addr)
	if err != nil {
		return nil, fmt.Errorf("invalid listen address %q: %w", s.addr, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("invalid port %q: %w", portStr, err)
	}

	for i := 0; i < maxPortAttempts; i++ {
		candidate := net.JoinHostPort(host, strconv.Itoa(port+i))
		ln, err := net.Listen("tcp", candidate)
		if err != nil {
			if errors.Is(err, syscall.EADDRINUSE) {
				log.Printf("serve: port %d in use, trying %d", port+i, port+i+1)
				continue
			}
			return nil, err
		}
		s.addr = candidate
		return ln, nil
	}
	return nil, fmt.Errorf("no free port found in range %d-%d", port, port+maxPortAttempts-1)
}

func (s *Server) Start() error {
	// Background-process spool files live in the tool-results cache, which only
	// the TUI cleaned before; a long-running server must prune it too.
	if err := agent.CleanupToolResults(48 * time.Hour); err != nil {
		log.Printf("serve: cleaning tool-results cache failed: %v", err)
	}
	ln, err := s.Listen()
	if err != nil {
		return err
	}
	return s.Serve(ln)
}

// sweepToolResultsLoop prunes the tool-results cache hourly until stop is
// closed, so a long-running server releases finished background-process
// spools without a restart.
func sweepToolResultsLoop(stop <-chan struct{}) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			if err := agent.CleanupToolResults(48 * time.Hour); err != nil {
				log.Printf("serve: cleaning tool-results cache failed: %v", err)
			}
		}
	}
}

// Addr returns the actual listen address after Listen succeeds.
func (s *Server) Addr() string {
	return s.addr
}

// SetWorkDir configures the working directory used to resolve relative paths
// (currently only the upload directory fallback under <workDir>/.ocode/uploads).
// The handler is updated too so its UploadDir helper sees the same root.
func (s *Server) SetWorkDir(dir string) {
	s.workDir = dir
	if s.handler != nil {
		s.handler.SetWorkDir(dir)
	}
	if cfg, err := config.LoadOcodeConfigCopy(); err == nil && cfg != nil {
		s.tts.Select(tts.Config{
			Engine:     tts.EngineID(cfg.TTS.Engine),
			Voice:      cfg.TTS.Voice,
			Mode:       tts.PlaybackMode(cfg.TTS.Mode),
			ModelVoice: cfg.TTS.ModelVoice,
		})
	}
}

// SetDesktopMode marks the server as hosted in-process by the desktop app.
// Detached terminal shells are then never reaped on a timer: the app's quit
// path sweeps every shell, and closing a tab kills its shell explicitly.
func (s *Server) SetDesktopMode() {
	s.handler.SetTerminalDetachTTL(terminalDetachTTLNever)
}

// SetRemoteMode marks the server as launched in `--remote` mode. Must be
// called before Serve; it only affects checkAuth and authMiddleware
// behavior (see the remoteMode field doc), not binding — the caller (Run)
// is responsible for forcing the loopback address and generating the token
// before constructing the listener.
func (s *Server) SetRemoteMode(v bool) {
	s.remoteMode = v
	if v {
		// The terminal pty is a child of the host's --remote process; a
		// detached shell must survive a laptop asleep overnight.
		s.handler.SetTerminalDetachTTL(terminalDetachTTLRemote)
	}
}

// remoteStateSlotPattern mirrors remote.safeServeSlot: the slot lands in a file name.
var remoteStateSlotPattern = regexp.MustCompile(`^[0-9a-f]{0,16}$`)

// validateStateSlot checks the --state-slot flag. The slot only selects the
// remote state file, so a non-empty slot without --remote would be silently
// ignored; reject that rather than run with the wrong state file.
func validateStateSlot(remote bool, slot string) error {
	if !remoteStateSlotPattern.MatchString(slot) {
		return fmt.Errorf("invalid --state-slot %q: want up to 16 lowercase hex characters", slot)
	}
	if slot != "" && !remote {
		return fmt.Errorf("--state-slot requires --remote")
	}
	return nil
}

// remoteServeState is the JSON shape written to ~/.ocode/remote/serve.json
// by a --remote launch, and read back by internal/remote's reconnect
// discovery (DiscoverServer). Field names are the wire contract with that
// package — do not rename without updating both sides.
type remoteServeState struct {
	PID  int `json:"pid"`
	Port int `json:"port"`
	// BrowsePort is the second loopback port the browse origin (embedded
	// browser panel proxy + CDP socket) bound; 0 when StartBrowse failed.
	// `ocode remote --web` tunnels it on the same port number so the SPA's
	// /api/browse/config base URL resolves unchanged on the client.
	BrowsePort int       `json:"browsePort"`
	Token      string    `json:"token"`
	Version    string    `json:"version"`
	StartedAt  time.Time `json:"startedAt"`
}

// writeRemoteStateFile persists this server's identity so a later
// `ocode remote --web` reconnect can discover and reuse it instead of
// launching a duplicate. Called once, after Listen and StartBrowse, only
// when remoteMode is set; browsePort is the bound browse-origin port (0 if
// the browse origin is unavailable). 0600 + temp-file-then-rename (secretfile's atomic
// writer) — never partially visible, never world-readable (it carries the
// bearer token).
func (s *Server) writeRemoteStateFile(ln net.Listener, browsePort int) error {
	file := "serve.json"
	if s.remoteStateSlot != "" {
		file = "serve-" + s.remoteStateSlot + ".json"
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("resolve home dir for remote state file: %w", err)
	}
	dir := filepath.Join(home, ".ocode", "remote")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	_, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		return fmt.Errorf("parse bound address %s: %w", ln.Addr().String(), err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return fmt.Errorf("parse bound port %q: %w", portStr, err)
	}
	state := remoteServeState{
		PID:        os.Getpid(),
		Port:       port,
		BrowsePort: browsePort,
		Token:      s.password,
		Version:    version.Version,
		StartedAt:  time.Now(),
	}
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("marshal remote state: %w", err)
	}
	return secretfile.WriteFileAtomic(filepath.Join(dir, file), data, 0600)
}

// Serve serves requests on an already-bound listener.
func (s *Server) Serve(ln net.Listener) error {
	// Record this process so a later `ocode serve` can name a sibling running a
	// DIFFERENT version: such a server keeps a remote host's workspace alive, and
	// its explicit restart retires the shared remote server, which kills in-flight
	// turns there. Registration lives here, not in Run, so the desktop shell and
	// the TUI's embedded server are visible too — they never call Run. The
	// record is advisory-locked for this process's lifetime, so a scanner can
	// tell a live owner from a recycled pid. Non-fatal by design.
	cleanupInstance := registerServeInstance(ln.Addr().String(), s.workDir)
	defer cleanupInstance()
	// Local peer control socket (internal/peerctl): lets another agent process
	// list, ask, queue into, stop and pause this server's live sessions.
	if s.handler != nil {
		defer s.handler.registerPeerHost()()
	}
	// A server that serves is the only one that needs the config/auth sync
	// hooks, so they are installed here and stay until Shutdown.
	s.registerSyncHooks()
	// Resume automatic background sync at boot when this machine is logged in
	// and auto-sync is on. Runs in the background so a slow sync server never
	// delays serving.
	if !testing.Testing() {
		crashguard.Go(func() { s.handler.startSyncWatcherIfEnabled() })
		crashguard.Go(func() { s.handler.syncMCPCloudRelay() })
	}
	// Startup access-log retention prune. Synchronous (one DELETE, no goroutine
	// to leak) and skipped under `go test`, so the suite never prunes the
	// developer's real artifact log; see pruneAccessLogAtStart.
	if !testing.Testing() && s.handler != nil {
		s.handler.artifactTokens.pruneAccessLogAtStart()
	}
	// Populate the live model caches (OpenRouter, Novita, Groq) in the background so
	// the model-list endpoint can enrich the embedded snapshot with live models
	// without ever blocking a request on a network fetch. The Preload* helpers
	// are idempotent and degrade gracefully when the network is unavailable.
	go agent.PreloadOpenRouterModels()
	go agent.PreloadNovitaModels()
	go agent.PreloadAIHubMixModels()
	go agent.PreloadGroqModels()
	go agent.PreloadKakiitModels()
	// Restore the velo watcher of every enabled local saved project, so a
	// restart brings back watchers the server owns rather than waiting for the
	// project to be opened. Backgrounded with a bounded budget: Ensure spawns a
	// `velo watch` process per project and must never delay serving. Skipped
	// under go test, like applyLocalGateway, so a developer's real saved
	// projects cannot spawn watchers from the suite; tests call
	// reconcileVeloOnStart directly.
	if !testing.Testing() {
		crashguard.Go(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			s.reconcileVeloOnStart(ctx)
		})
	}
	log.Printf("serving on %s", s.addr)
	// Periodically release idle built agents so agent/plugin processes do not
	// accumulate as projects accumulate. The registry entry and on-disk
	// session survive; the agent rebuilds on the next message.
	stop := make(chan struct{})
	defer close(stop)
	go s.handler.evictIdleLoop(stop)
	go sweepToolResultsLoop(stop)
	go s.handler.portMapWatchdogLoop(stop)
	// Open the persisted, enabled port forwards of every saved remote project.
	// Without this sweep a forward was only ever opened by the first list
	// request for its project, and the web UI issues that request for the
	// ACTIVE project only — so a saved project that was not active at launch
	// came up with its tunnels down until the user clicked it.
	s.handler.portMapAutoStartAll()
	// Start the local compatible-API gateway when its settings enable it. Skipped
	// under go test, so a developer's real settings cannot bind the port from the
	// suite; the gateway tests call applyLocalGateway themselves.
	if !testing.Testing() {
		s.handler.applyLocalGateway()
	}
	// Forward new debug-log entries onto the unified event bus exactly once,
	// process-wide (never per SSE connection).
	go s.handler.logBusForwardLoop(stop)

	// Track the listener + an *http.Server so Shutdown can stop accepting new
	// connections and drain in-flight ones (graceful shutdown for desktop quit
	// and any caller that wires it up).
	if s.localTLS != nil {
		ln = NewSniffTLSListener(ln, s.localTLS)
	}
	s.shutdownMu.Lock()
	s.ln = ln
	// Apply CORS at the serving boundary, after all routes (including
	// scheduler routes attached after New) have been registered. Wrapping a
	// ServeMux with a less-specific "/" route would let method-specific
	// routes bypass the middleware.
	s.httpServer = &http.Server{Handler: s.serveHandler()}
	s.shutdownMu.Unlock()

	return s.httpServer.Serve(ln)
}

// HandleDesktopRoute mounts a desktop-shell-owned route on the API mux. The
// handler does its own auth: it is also mounted on the remote-mode proxy mux,
// which has no authMiddleware.
func (s *Server) HandleDesktopRoute(pattern string, h http.Handler) {
	s.mux.Handle(pattern, h)
}

// SetLocalTLS makes Serve accept TLS with cert alongside plain HTTP on the same
// port. Must be called before Serve.
func (s *Server) SetLocalTLS(cert *LocalCert) {
	s.localTLS = cert
}

// serveHandler is the final HTTP boundary for the route registry. Keeping the
// CORS wrapper here ensures routes registered after New (for example, optional
// scheduler routes) cannot bypass it through a more-specific ServeMux pattern.
// gzip sits outermost so its Vary/Content-Encoding headers apply to every /api
// response, including ones whose routes are registered later.
func (s *Server) serveHandler() http.Handler {
	return gzipMiddleware(corsMiddleware(s.mux.ServeHTTP))
}

// Shutdown gracefully stops the server within ctx. It first tears down agent
// sessions and running terminals (so in-flight work and interactive shells get
// a chance to flush/exit), then stops accepting new HTTP connections and drains
// in-flight ones. It always returns by the time ctx expires — callers pass a
// TTL context so a desktop quit never hangs.
func (s *Server) Shutdown(ctx context.Context) error {
	// Mark shutdown and snapshot-and-clear in ONE locked section: a Serve
	// racing this call either registered before it (and its hooks are removed
	// here) or sees shutdown set and registers nothing. A second Shutdown must
	// not re-run the removers, so clearing keeps the state honest for the tests
	// that assert the slice is empty afterwards.
	s.shutdownMu.Lock()
	s.shutdown = true
	syncHooks := s.removeSyncHooks
	s.removeSyncHooks = nil
	s.shutdownMu.Unlock()
	for _, remove := range syncHooks {
		remove()
	}
	if s.handler != nil {
		// Stop the background sync watcher so no goroutine outlives the server.
		s.handler.stopSyncWatcher()
		s.handler.Shutdown(ctx)
	}
	if s.tts != nil {
		s.tts.Stop()
	}
	if s.tsShare != nil {
		s.tsShare.cleanup()
	}
	if s.artifactShare != nil {
		s.artifactShare.cleanup()
	}
	if s.artifactTailscaleShare != nil {
		s.artifactTailscaleShare.cleanup()
	}
	if s.tsArtifactShare != nil {
		s.tsArtifactShare.cleanup()
	}
	if s.artifactsShare != nil {
		s.artifactsShare.cleanup()
	}
	// Stop every per-project cron engine this server started. Before cron became
	// project-scoped there was a single scheduler that was never stopped at all;
	// now there is one engine pair per project, so leaving them running would
	// leak a run loop and a drainer goroutine per project the user ever opened.
	s.stopAllCronServices()
	s.shutdownMu.Lock()
	hs := s.httpServer
	ln := s.ln
	s.shutdownMu.Unlock()
	if hs != nil {
		// Stop accepting new connections and drain in-flight requests. An open
		// /api/events stream never ends on its own (the EventBus has no close
		// path), so the drain gets its own short bound; Close then ends what is
		// still connected, since it cancels each request context and the SSE
		// handler returns on that.
		drainCtx, cancelDrain := context.WithTimeout(ctx, httpShutdownDrain)
		if err := hs.Shutdown(drainCtx); err != nil {
			log.Printf("server: HTTP drain did not finish within %s (%v); closing open connections", httpShutdownDrain, err)
			if cerr := hs.Close(); cerr != nil {
				log.Printf("server: close HTTP connections: %v", cerr)
			}
		}
		cancelDrain()
	}
	if ln != nil {
		_ = ln.Close()
	}
	// Tear down the browse CDP manager (graceful Browser.close over the CDP
	// pipe) and then the supervised children (headless Chrome etc.) before
	// closing the browse HTTP server: both need the pipe/listener alive to
	// drain. Log the error, never abort shutdown.
	if s.browse != nil {
		if err := s.browse.Close(ctx); err != nil {
			log.Printf("server: shutdown browse cdp manager: %v", err)
		}
	}
	s.dropLiveTabOrigins()
	if s.procSup != nil {
		if err := s.procSup.Shutdown(ctx); err != nil {
			log.Printf("server: shutdown process supervisor: %v", err)
		}
	}
	s.shutdownMu.Lock()
	bhs := s.browseHTTPServer
	bln := s.browseLn
	bphs := s.browseProxyHS
	bpln := s.browseProxyLn
	s.shutdownMu.Unlock()
	if bhs != nil {
		if err := bhs.Shutdown(ctx); err != nil {
			_ = bhs.Close()
		}
	}
	if bln != nil {
		_ = bln.Close()
	}
	if bphs != nil {
		if err := bphs.Shutdown(ctx); err != nil {
			_ = bphs.Close()
		}
	}
	if bpln != nil {
		_ = bpln.Close()
	}
	snapshot.CloseAllJournals()
	return nil
}

// evictIdleLoop runs the session-registry idle-agent eviction pass on a
// fixed interval until stop is closed (Serve return). Eviction never touches
// sessions with an active turn.
func (h *Handler) evictIdleLoop(stop <-chan struct{}) {
	if h.sessions == nil {
		return
	}
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			h.sessions.EvictIdle()
		}
	}
}

// RegisterExternalSession registers an existing TUI session with the web server
// so the web UI can stream and interact with it. Instead of creating a new agent,
// the server forwards requests through the rcCh channel to the TUI's Update loop.
// Returns the bridge so the caller can push messages into it.
//
// Part 06: the bridged TUI session becomes a first-class SessionManager entry
// (bound to projectRoot — the TUI's own workdir, passed explicitly so the
// binding never depends on the handler's process-level workdir), so the
// per-session state/status endpoints and the uniform send path resolve it
// like any other session. The bridge also re-broadcasts every frame onto the
// unified event bus, tagged at source with the real session id and project.
// An empty projectRoot falls back to the handler workdir.
func (s *Server) RegisterExternalSession(sessionID, model, projectRoot string, rcCh chan RCRequest, resolveCh chan RCResolution, token string) *RCBridge {
	s.handler.mu.Lock()
	defer s.handler.mu.Unlock()

	bridge := &RCBridge{
		RcCh:      rcCh,
		ResolveCh: resolveCh,
		Token:     token,
		SessionID: sessionID,
		Model:     model,
		publish: func(ev SSEEvent) {
			project := ""
			if e := s.handler.sessions.Lookup(ev.SessionID); e != nil {
				project = e.ProjectRoot
			}
			s.handler.bus.Publish(ev.Event, project, ev.SessionID, ev.Data)
			s.handler.sessions.SetLastSeq(ev.SessionID, s.handler.bus.LastSeq())
		},
	}
	if projectRoot == "" {
		projectRoot = s.handler.workDir
	}
	// Never silently rebind an existing session to a different project: the
	// resident agent (if any) was built for the bound root. On mismatch keep
	// the existing binding so execution and persistence cannot diverge.
	if _, err := s.handler.sessions.BindNewOrVerify(sessionID, projectRoot, ""); err != nil {
		log.Printf("server: external session %s project mismatch kept at bound root: %v", sessionID, err)
	}
	s.handler.rc = bridge
	return bridge
}

// httpShutdownDrain bounds how long Shutdown waits for in-flight HTTP requests
// before it closes their connections. SSE streams are the requests that would
// otherwise hold the drain for the whole shutdown budget.
const httpShutdownDrain = 2 * time.Second

// serveShutdownGrace bounds the graceful shutdown a SIGTERM/SIGINT triggers in
// Run: Shutdown tears down agent sessions and terminals, so live work can take
// a while; past the bound the process exits regardless.
var serveShutdownGrace = 10 * time.Second

// Run is the entry point for the `serve`/`web` subcommands. It starts an HTTP
// server bound to addr (host:port) and blocks until the listener closes.
//
// setup is an optional hook invoked once, after the Server is constructed and
// the listener is bound, but before http.Serve begins. It receives the live
// *Server so the caller can attach extensions (e.g. a scheduler.Service).
// setup may be nil.
func Run(args []string, webFS fs.FS, setup func(srv *Server) error) error {
	// Check for help flag before parsing
	for _, arg := range args {
		if arg == "-h" || arg == "--help" {
			printServeUsage()
			return nil
		}
	}

	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	port := fs.Int("port", 4096, "Port to listen on")
	host := fs.String("host", "0.0.0.0", "Host to bind to")
	openBrowser := fs.Bool("open", false, "Open browser after starting")
	remoteFlag := fs.Bool("remote", false, "Remote mode: bind 127.0.0.1 only, require a generated API token, and write ~/.ocode/remote/serve.json for reconnect discovery")
	stateSlot := fs.String("state-slot", "", "With --remote: write serve-<slot>.json instead of serve.json so each project on a host gets its own server")
	fs.Parse(args)
	if err := validateStateSlot(*remoteFlag, *stateSlot); err != nil {
		return err
	}

	addr, username, password, err := resolveRemoteLaunchParams(
		*remoteFlag, *host, *port,
		os.Getenv("OPENCODE_SERVER_USERNAME"), os.Getenv("OPENCODE_SERVER_PASSWORD"),
	)
	if err != nil {
		return fmt.Errorf("generate remote API token: %w", err)
	}

	// `ocode serve` (including --remote on an SSH host) is a profile-aware
	// server; the TUI's embedded web server also calls New but must not be.
	auth.EnableWindowStateFallback()
	srv := New(addr, username, password, webFS)
	srv.SetRemoteMode(*remoteFlag)
	srv.remoteStateSlot = *stateSlot
	// Anchor the server to the process working directory so relative-path
	// endpoints (file tree, file content, git, uploads) resolve against the
	// project root regardless of where the process was launched from. The
	// desktop shell passes its own workDir explicitly before serving.
	if wd, err := os.Getwd(); err == nil {
		srv.SetWorkDir(wd)
	}

	// Report sibling servers of a DIFFERENT version before binding: a stale
	// server keeps its remote workspaces alive, and its explicit restart retires
	// the shared remote server, which kills in-flight turns there. Reporting
	// only — stopping another process is destructive (it can own terminals and
	// running turns), so that stays an explicit user action.
	warnServeSiblings()

	// Bind before opening the browser so the URL reflects the port actually
	// bound (Listen falls forward to a free port if the requested one is busy).
	ln, err := srv.Listen()
	if err != nil {
		return err
	}
	// Browse origin for the embedded browser panel. The panel is additive:
	// a bind failure is logged loudly but does not kill the main server.
	// password doubles as the main-origin API token here (empty when the
	// serve process runs unauthenticated). The SPA origin comes from the
	// bound listener — with -port 0 the requested addr is not the real one.
	// Chrome-mode options come from the ocode config; a load failure keeps
	// defaults rather than blocking serve.
	browseOpts := LoadBrowseOptions(srv.ProcessSupervisor())

	if err := StartBrowse(srv, password, "http://"+ln.Addr().String(), browseOpts); err != nil {
		log.Printf("server: browse origin unavailable, browser panel disabled: %v", err)
	}
	// Written after StartBrowse so the state file carries the browse port
	// for the client-side tunnel (see remoteServeState.BrowsePort).
	if *remoteFlag {
		if err := srv.writeRemoteStateFile(ln, srv.browsePort()); err != nil {
			return fmt.Errorf("write remote state file: %w", err)
		}
	}

	if setup != nil {
		if err := setup(srv); err != nil {
			return fmt.Errorf("server setup: %w", err)
		}
	}

	if *openBrowser {
		_, boundPort, _ := net.SplitHostPort(srv.addr)
		go func() {
			openURL(fmt.Sprintf("http://localhost:%s", boundPort))
		}()
	}

	// SIGTERM/SIGINT would otherwise kill the process before Serve's deferred
	// cleanup runs, leaving peers/<pid>.sock and servers/serve-<pid>.json
	// behind (TODO.md: peer control follow-ups, 2026-11-30). Route the signals
	// through the existing Shutdown so Serve returns and those defers run; the
	// listener close covers a signal that lands before Serve registers its
	// httpServer, when Shutdown has nothing of its own to close yet.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		signal.Stop(sigCh)
		ctx, cancel := context.WithTimeout(context.Background(), serveShutdownGrace)
		defer cancel()
		_ = srv.Shutdown(ctx)
		_ = ln.Close()
	}()

	log.Printf("serving on %s", srv.addr)
	err = srv.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) || errors.Is(err, net.ErrClosed) {
		// The signal handler (or another Shutdown caller) stopped the
		// listener; Serve's cleanup defers have run. Clean stop, not failure.
		return nil
	}
	return err
}

func openURL(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "linux":
		cmd = exec.Command("xdg-open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		return
	}
	cmd.Stdout = nil
	cmd.Stderr = nil
	_ = cmd.Start()
}

// resolveRemoteLaunchParams computes the effective bind address and
// username/password for `ocode serve`, forcing loopback binding and a
// freshly generated token when remote is true — the two properties
// --remote mode must always guarantee regardless of -host/env vars.
func resolveRemoteLaunchParams(remote bool, host string, port int, username, password string) (addr, effUsername, effPassword string, err error) {
	if remote {
		host = "127.0.0.1"
		token, terr := generateRemoteToken()
		if terr != nil {
			return "", "", "", terr
		}
		username = ""
		password = token
	}
	return fmt.Sprintf("%s:%d", host, port), username, password, nil
}

// generateRemoteToken returns a 256-bit random token, hex-encoded, for
// --remote mode. Generated fresh on every launch — never derived from or
// stored alongside a user-chosen password.
func generateRemoteToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	// Encode BEFORE the status line is committed. Encoding straight to the
	// ResponseWriter meant a NaN/Inf (or any unencodable value) produced a 200
	// whose body was empty or truncated, which reads as "no data" to the client
	// instead of an error.
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(v); err != nil {
		log.Printf("writeJSON: cannot encode %T response: %v", v, err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		if _, werr := w.Write([]byte(`{"error":"internal encoding error"}` + "\n")); werr != nil {
			log.Printf("writeJSON: writing encoding-error body: %v", werr)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := w.Write(body.Bytes()); err != nil {
		log.Printf("writeJSON: writing %T response: %v", v, err)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	log.Printf("serve error: %s", msg)
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeErrorCode is writeError with a machine-readable code so a client can
// branch on the condition (e.g. hub_not_connected) instead of matching text.
func writeErrorCode(w http.ResponseWriter, status int, code, msg string) {
	log.Printf("serve error: %s (%s)", msg, code)
	writeJSON(w, status, map[string]string{"error": msg, "code": code})
}

func readBodyJSON(r *http.Request, v interface{}) error {
	return json.NewDecoder(r.Body).Decode(v)
}

func corsMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			next(w, r)
			return
		}
		if isCrossSiteFormPost(r) {
			log.Printf("api: refused cross-site form submission: method=%s path=%q", r.Method, r.URL.Path)
			http.Error(w, "cross-site form submission refused", http.StatusForbidden)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && !allowedCORSOrigin(origin) {
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			next(w, r)
			return
		}
		if origin != "" {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Vary", "Origin")
		} else {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Type, X-File-Size, X-File-Version")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next(w, r)
	}
}

// isCrossSiteFormPost reports whether an /api/ request is a state-changing
// top-level navigation from another site: a cross-site HTML form post. The
// browser sets Sec-Fetch-Mode and Sec-Fetch-Site itself, so a page cannot
// forge them. No ocode client sends a form post to /api/ (the browse upload
// and the kakiit return are multipart or JSON from script, or a GET redirect),
// so the refusal costs nothing legitimate.
func isCrossSiteFormPost(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	}
	return r.Header.Get("Sec-Fetch-Mode") == "navigate" && r.Header.Get("Sec-Fetch-Site") == "cross-site"
}

// allowedCORSOrigin is deliberately narrower than a general CORS policy. The
// web UI only needs the local development origins and the production hub; an
// arbitrary Origin must not be reflected into Access-Control-Allow-Origin.
func allowedCORSOrigin(origin string) bool {
	if origin == "https://hub.mercstudio.com" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host != "localhost" && host != "127.0.0.1" {
		return false
	}
	if u.Port() == "" {
		return strings.EqualFold(u.Host, host)
	}
	port, err := strconv.Atoi(u.Port())
	return err == nil && port >= 1 && port <= 65535 && strings.HasPrefix(strings.ToLower(u.Host), host+":")
}

// Session shims
func (s *Server) handleCompactSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleCompactSession(w, r, r.PathValue("id"))
}
func (s *Server) handleRecapSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRecapSession(w, r, r.PathValue("id"))
}
func (s *Server) handleExportSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleExportSession(w, r, r.PathValue("id"))
}
func (s *Server) handleExportClaudeSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleExportClaudeSession(w, r, r.PathValue("id"))
}
func (s *Server) handleShareSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleShareSession(w, r, r.PathValue("id"))
}
func (s *Server) handleBtw(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleBtw(w, r, r.PathValue("id"))
}
func (s *Server) handleBtwCancel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleBtwCancel(w, r, r.PathValue("id"))
}
func (s *Server) handleSetSessionTitle(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetSessionTitle(w, r, r.PathValue("id"))
}
func (s *Server) handleGenerateSessionTitle(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGenerateSessionTitle(w, r, r.PathValue("id"))
}
func (s *Server) handleSessionSpeechSummary(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSessionSpeechSummary(w, r, r.PathValue("id"))
}
func (s *Server) handleToolCallDigest(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleToolCallDigest(w, r, r.PathValue("id"))
}
func (s *Server) handleSessionContext(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSessionContext(w, r, r.PathValue("id"))
}
func (s *Server) handleSessionDiscovery(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSessionDiscovery(w, r, r.PathValue("id"))
}
func (s *Server) handleCancelSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleCancelSession(w, r, r.PathValue("id"))
}

func (s *Server) handleCancelCompaction(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleCancelCompaction(w, r, r.PathValue("id"))
}

func (s *Server) handleRetrySession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRetrySession(w, r, r.PathValue("id"))
}

func (s *Server) handleCloseSession(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleCloseSession(w, r, r.PathValue("id"))
}

func (s *Server) handleSessionPeerResume(w http.ResponseWriter, r *http.Request) {
	s.handler.HandlePeerResume(w, r, r.PathValue("id"))
}

func (s *Server) handleSessionPeerPause(w http.ResponseWriter, r *http.Request) {
	s.handler.HandlePeerPause(w, r, r.PathValue("id"))
}

func (s *Server) handleResetSessionID(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleResetSessionID(w, r, r.PathValue("id"))
}

// File shims
func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) { s.handler.HandleUndo(w, r) }
func (s *Server) handleRedo(w http.ResponseWriter, r *http.Request) { s.handler.HandleRedo(w, r) }
func (s *Server) handleShellCommand(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleShellCommand(w, r)
}

// TUI status shims. These read from the live RCBridge (when the web is
// attached to a TUI session) or fall back to the local handler's config when
// the server is running headless.
func (s *Server) handleGetTUIStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetTUIStatus(w, r, s.rc())
}
func (s *Server) handleGetSpending(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetSpending(w, r)
}
func (s *Server) handleGetLSPStatuses(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetLSPStatuses(w, r, s.rc())
}
func (s *Server) handleGetModifiedFiles(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetModifiedFiles(w, r, s.rc())
}

// rc safely returns the handler's RCBridge (may be nil for headless /api/serve).
func (s *Server) rc() *RCBridge {
	if s.handler == nil {
		return nil
	}
	return s.handler.RCBridge()
}

// Config shims
func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetModel(w, r)
}
func (s *Server) handleGetNetworkIP(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetNetworkIP(w, r)
}
func (s *Server) handleSetModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetModel(w, r)
}
func (s *Server) handleGetThinkingBudget(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetThinkingBudget(w, r)
}
func (s *Server) handleSetThinkingBudget(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetThinkingBudget(w, r)
}
func (s *Server) handleGetSmallModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetSmallModel(w, r)
}
func (s *Server) handleSetSmallModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetSmallModel(w, r)
}
func (s *Server) handleGetExplorerModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetExplorerModel(w, r)
}
func (s *Server) handleSetExplorerModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetExplorerModel(w, r)
}
func (s *Server) handleGetContextModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetContextModel(w, r)
}
func (s *Server) handleSetContextModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetContextModel(w, r)
}
func (s *Server) handleGetPermissionModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPermissionModel(w, r)
}
func (s *Server) handleSetPermissionModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPermissionModel(w, r)
}
func (s *Server) handleGetTerminalConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetTerminalConfig(w, r)
}
func (s *Server) handleSetTerminalConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetTerminalConfig(w, r)
}
func (s *Server) handleGetRecapConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetRecapConfig(w, r)
}
func (s *Server) handleSetRecapConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetRecapConfig(w, r)
}
func (s *Server) handleGetCommitMsgConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetCommitMsgConfig(w, r)
}
func (s *Server) handleGetSpeechSummaryConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetSpeechSummaryConfig(w, r)
}
func (s *Server) handleSetSpeechSummaryConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetSpeechSummaryConfig(w, r)
}
func (s *Server) handleSetCommitMsgConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetCommitMsgConfig(w, r)
}
func (s *Server) handleGetGitConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetGitConfig(w, r)
}
func (s *Server) handleSetGitConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetGitConfig(w, r)
}
func (s *Server) handleGetCompactConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetCompactConfig(w, r)
}
func (s *Server) handleSetCompactConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetCompactConfig(w, r)
}
func (s *Server) handleGetAutoPermissionConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAutoPermissionConfig(w, r)
}
func (s *Server) handleSetAutoPermissionConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAutoPermissionConfig(w, r)
}
func (s *Server) handleGetAllowedHostsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAllowedHostsConfig(w, r)
}
func (s *Server) handleSetAllowedHostsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAllowedHostsConfig(w, r)
}
func (s *Server) handleGetContentGuardPermissionConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetContentGuardPermissionConfig(w, r)
}
func (s *Server) handleSetContentGuardPermissionConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetContentGuardPermissionConfig(w, r)
}
func (s *Server) handleGetPermissionConcerns(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPermissionConcerns(w, r)
}
func (s *Server) handleGetDiscoveryConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetDiscoveryConfig(w, r)
}
func (s *Server) handleSetDiscoveryConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetDiscoveryConfig(w, r)
}
func (s *Server) handleGetPermissionModeConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPermissionModeConfig(w, r)
}
func (s *Server) handleSetPermissionModeConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPermissionModeConfig(w, r)
}
func (s *Server) handleGetTUIConfigSection(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetTUIConfigSection(w, r)
}
func (s *Server) handleSetTUIConfigSection(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetTUIConfigSection(w, r)
}
func (s *Server) handleGetEditorConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetEditorConfig(w, r)
}
func (s *Server) handleSetEditorConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetEditorConfig(w, r)
}
func (s *Server) handleGetImageGenConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetImageGenConfig(w, r)
}
func (s *Server) handleSetImageGenConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetImageGenConfig(w, r)
}
func (s *Server) handleGetVideoGenConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetVideoGenConfig(w, r)
}
func (s *Server) handleSetVideoGenConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetVideoGenConfig(w, r)
}
func (s *Server) handleGetAudioGenConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAudioGenConfig(w, r)
}
func (s *Server) handleSetAudioGenConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAudioGenConfig(w, r)
}
func (s *Server) handleGetPathsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPathsConfig(w, r)
}
func (s *Server) handleSetPathsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPathsConfig(w, r)
}
func (s *Server) handleAddExtraDir(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleAddExtraDir(w, r)
}
func (s *Server) handleRemoveExtraDir(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRemoveExtraDir(w, r)
}
func (s *Server) handleRequestOfficeAddinAccess(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRequestOfficeAddinAccess(w, r)
}
func (s *Server) handleGetPathsInfo(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPathsInfo(w, r)
}
func (s *Server) handleGetMemoryStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetMemoryStatus(w, r)
}
func (s *Server) handleDocsStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDocsStatus(w, r)
}
func (s *Server) handleDocsInit(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDocsInit(w, r)
}
func (s *Server) handleDocsUpdate(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDocsUpdate(w, r)
}
func (s *Server) handleDocsCleanup(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDocsCleanup(w, r)
}
func (s *Server) handleConnectProvider(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleConnectProvider(w, r)
}
func (s *Server) handleGetAutoContinue(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAutoContinue(w, r)
}
func (s *Server) handleSetAutoContinue(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAutoContinue(w, r)
}
func (s *Server) handleSetBashRule(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetBashRule(w, r)
}
func (s *Server) handleSetBashRules(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetBashRules(w, r)
}
func (s *Server) handleGetLimitsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetLimitsConfig(w, r)
}
func (s *Server) handleSetLimitsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetLimitsConfig(w, r)
}
func (s *Server) handleGetBrowserConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetBrowserConfig(w, r)
}
func (s *Server) handleSetBrowserConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetBrowserConfig(w, r)
	// Live-apply the screencast quality: existing Chrome targets pick it up
	// on their next restartScreencast (resize, zoom, or re-attach). The
	// persisted value is re-read so a 0 ("keep existing") still resolves.
	if ocfg, err := config.LoadOcodeConfigCopy(); err == nil && ocfg != nil {
		if s.browse != nil {
			s.browse.SetScreencastQuality(config.NormalizeScreencastQuality(ocfg.Browser.ScreencastQuality))
		}
	}
}
func (s *Server) handleGetFeaturesConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetFeaturesConfig(w, r)
}

func (s *Server) handleGetAutoShareConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAutoShareConfig(w, r)
}

func (s *Server) handleSetAutoShareConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAutoShareConfig(w, r)
}
func (s *Server) handleSetFeaturesConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetFeaturesConfig(w, r)
}
func (s *Server) handleGetHTRStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetHTRStatus(w, r)
}
func (s *Server) handleStartHTR(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleStartHTR(w, r)
}
func (s *Server) handleStopHTR(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleStopHTR(w, r)
}
func (s *Server) handleListHTRTabs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListHTRTabs(w, r)
}
func (s *Server) handleGetProfileDebugConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetProfileDebugConfig(w, r)
}
func (s *Server) handleSetProfileDebugConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetProfileDebugConfig(w, r)
}
func (s *Server) handleGetPluginsEnabledConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPluginsEnabledConfig(w, r)
}
func (s *Server) handleSetPluginsEnabledConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPluginsEnabledConfig(w, r)
}
func (s *Server) handleGetLocalModelsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetLocalModelsConfig(w, r)
}
func (s *Server) handleSetLocalModelsConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetLocalModelsConfig(w, r)
}
func (s *Server) handleSetLocalModelEnabledConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetLocalModelEnabled(w, r)
}
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleTerminalWS(w, r)
}
func (s *Server) handleTerminalProcesses(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleTerminalProcesses(w, r)
}
func (s *Server) handleTerminalKill(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleTerminalKill(w, r)
}
func (s *Server) handleTerminalHistory(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleTerminalHistory(w, r)
}
func (s *Server) handleGetAdvisor(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAdvisor(w, r)
}
func (s *Server) handleSetAdvisor(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAdvisor(w, r)
}
func (s *Server) handleGetAdvisorEnabled(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetAdvisorEnabled(w, r)
}
func (s *Server) handleSetAdvisorEnabled(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAdvisorEnabled(w, r)
}
func (s *Server) handleGetOcrEnabled(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetOcrEnabled(w, r)
}
func (s *Server) handleSetOcrEnabled(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetOcrEnabled(w, r)
}
func (s *Server) handleSetOcrModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetOcrModel(w, r)
}
func (s *Server) handleGetOcrConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetOcrConfig(w, r)
}
func (s *Server) handleSetOcrConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetOcrConfig(w, r)
}
func (s *Server) handleGetComputerUseConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetComputerUseConfig(w, r)
}
func (s *Server) handleSetComputerUseConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetComputerUseConfig(w, r)
}
func (s *Server) handleRequestComputerUsePermissions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRequestComputerUsePermissions(w, r)
}
func (s *Server) handleGetSystemPermissions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetSystemPermissions(w, r)
}
func (s *Server) handleSetSystemPermission(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetSystemPermission(w, r)
}
func (s *Server) handleDeleteSystemPermission(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDeleteSystemPermission(w, r)
}
func (s *Server) handleRequestSystemPermissions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRequestSystemPermissions(w, r)
}

// ReconcileSystemPermissions re-requests the OS grants the user already enabled
// but that are no longer present (the desktop startup path after a rebuild
// invalidated macOS TCC grants).
func (s *Server) ReconcileSystemPermissions(ctx context.Context) []sysperm.RequestResult {
	if s.handler == nil {
		return nil
	}
	return s.handler.ReconcileSystemPermissions(ctx)
}
func (s *Server) handleGetOcrModels(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetOcrModels(w, r)
}

func (s *Server) handleGetMaskConfig(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetMaskConfig(w, r)
}
func (s *Server) handleSetMaskEnabled(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMaskEnabled(w, r)
}
func (s *Server) handleSetMaskMode(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMaskMode(w, r)
}
func (s *Server) handleSetMaskModel(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMaskModel(w, r)
}
func (s *Server) handleSetMaskAdvanced(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMaskAdvanced(w, r)
}
func (s *Server) handleListAgents(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListAgents(w, r)
}
func (s *Server) handleSetAgent(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetAgent(w, r)
}

// Permissions shims
func (s *Server) handleGetPermissions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPermissions(w, r)
}
func (s *Server) handleSetPermission(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPermission(w, r)
}
func (s *Server) handleListAutoGrants(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListAutoGrants(w, r)
}
func (s *Server) handleRevokeAutoGrant(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRevokeAutoGrant(w, r)
}
func (s *Server) handleGetYolo(w http.ResponseWriter, r *http.Request) { s.handler.HandleGetYolo(w, r) }
func (s *Server) handleSetYolo(w http.ResponseWriter, r *http.Request) { s.handler.HandleSetYolo(w, r) }
func (s *Server) handleSetPermissionMode(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPermissionMode(w, r)
}
func (s *Server) handleAnswerQuestion(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleAnswerQuestion(w, r)
}
func (s *Server) handleDismissQuestion(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDismissQuestion(w, r)
}
func (s *Server) handleResolvePermission(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleResolvePermission(w, r)
}

// MCP shims
func (s *Server) handleListMCP(w http.ResponseWriter, r *http.Request) { s.handler.HandleListMCP(w, r) }
func (s *Server) handleEnableMCP(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMCPEnabled(w, r, r.PathValue("name"), true)
}
func (s *Server) handleDisableMCP(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMCPEnabled(w, r, r.PathValue("name"), false)
}
func (s *Server) handleReloadMCP(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleReloadMCP(w, r)
}
func (s *Server) handleGetMCPReload(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetMCPReload(w, r)
}

func (s *Server) handleConnectElevenLabs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleConnectElevenLabs(w, r)
}

func (s *Server) handleConnectOcodeMCP(w http.ResponseWriter, r *http.Request) {
	if s.remoteMode {
		writeError(w, http.StatusConflict, "MCP self-connection must be configured on the machine running ocode, not a remote server")
		return
	}
	s.handler.HandleConnectOcodeMCP(w, r)
}

func (s *Server) handleStartMCPAuth(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleStartMCPAuth(w, r, r.PathValue("name"))
}

func (s *Server) handleGetMCPAuthStatus(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetMCPAuthStatus(w, r)
}

// Plugin shims
func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListPlugins(w, r)
}
func (s *Server) handleGetPlugin(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetPlugin(w, r, r.PathValue("name"))
}
func (s *Server) handleEnablePlugin(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPluginEnabled(w, r, r.PathValue("name"), true)
}
func (s *Server) handleDisablePlugin(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetPluginEnabled(w, r, r.PathValue("name"), false)
}
func (s *Server) handleInstallPlugin(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleInstallPlugin(w, r)
}
func (s *Server) handleRemovePlugin(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRemovePlugin(w, r, r.PathValue("name"))
}

// Usage shims
func (s *Server) handleGetUsage(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetUsage(w, r)
}

// Agent run shims
func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListRuns(w, r)
}
func (s *Server) handleRunsStream(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRunsStream(w, r)
}

// Changes tab shims
func (s *Server) handleListChanges(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListChanges(w, r)
}
func (s *Server) handleChangesDiff(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleChangesDiff(w, r)
}
func (s *Server) handleUndoChangeFile(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleUndoChangeFile(w, r)
}
func (s *Server) handleUndoChangeBlock(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleUndoChangeBlock(w, r)
}

// Log shims
func (s *Server) handleGetLogs(w http.ResponseWriter, r *http.Request) { s.handler.HandleGetLogs(w, r) }
func (s *Server) handleLogStream(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleLogStream(w, r)
}
func (s *Server) handleClearLogs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleClearLogs(w, r)
}

// Info shims
func (s *Server) handleListSkills(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListSkills(w, r)
}
func (s *Server) handleListManageableSkills(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListManageableSkills(w, r)
}
func (s *Server) handleListIntentSkills(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListIntentSkills(w, r)
}
func (s *Server) handleInstallIntentSkills(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleInstallIntentSkills(w, r)
}
func (s *Server) handleEnableSkill(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetSkillEnabled(w, r, r.PathValue("name"), true)
}
func (s *Server) handleDisableSkill(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetSkillEnabled(w, r, r.PathValue("name"), false)
}
func (s *Server) handleListCommands(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListCommands(w, r)
}
func (s *Server) handleCommandContext(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleCommandContext(w, r, r.PathValue("name"))
}
func (s *Server) handleGitHubPR(w http.ResponseWriter, r *http.Request) {
	owner, repo, number, ok := parseGitHubPRRoute(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid github PR path")
		return
	}
	s.handler.HandleGitHubPR(w, r, owner, repo, number)
}
func (s *Server) handleGitHubIssues(w http.ResponseWriter, r *http.Request) {
	owner := r.PathValue("owner")
	repo := r.PathValue("repo")
	if owner == "" || repo == "" {
		writeError(w, http.StatusBadRequest, "owner and repo are required")
		return
	}
	s.handler.HandleGitHubIssues(w, r, owner, repo)
}
func (s *Server) handleInit(w http.ResponseWriter, r *http.Request) { s.handler.HandleInit(w, r) }

func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListProjects(w, r)
}
func (s *Server) handleGetCurrentProject(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetCurrentProject(w, r)
}
func (s *Server) handleAddProject(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleAddProject(w, r)
}
func (s *Server) handleRemoveProject(w http.ResponseWriter, r *http.Request) {
	rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
	s.handler.HandleRemoveProject(rec, r)
	// A removed LOCAL project loses its shared browser login pool whole:
	// sessions, cookie jar and pooled Chrome context. Remote removals are
	// skipped here — that pool lives on the remote host's own server.
	if rec.status >= 200 && rec.status < 300 && s.browse != nil && r.URL.Query().Get("host") == "" {
		if p := r.PathValue("path"); p != "" {
			if part := s.browsePartitionForProject(p); part != "" {
				s.browse.RevokePartition(part)
			}
		}
	}
}
func (s *Server) handleListProjectSessions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListProjectSessions(w, r)
}
func (s *Server) handleDuplicateProjectAsRemote(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDuplicateProjectAsRemote(w, r)
}
func (s *Server) handleRenameProject(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRenameProject(w, r)
}
func (s *Server) handleUpdateRemoteProject(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleUpdateRemoteProject(w, r)
}
func (s *Server) handleReorderProjects(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleReorderProjects(w, r)
}
func (s *Server) handleSetProjectGroup(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetProjectGroup(w, r)
}
func (s *Server) handleSetProjectProfile(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetProjectProfile(w, r)
}
func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListGroups(w, r)
}
func (s *Server) handleCreateGroup(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleCreateGroup(w, r)
}
func (s *Server) handleDeleteGroup(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleDeleteGroup(w, r)
}
func (s *Server) handleRenameGroup(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleRenameGroup(w, r)
}
func (s *Server) handleReorderGroups(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleReorderGroups(w, r)
}
func (s *Server) handleSetGroupCollapsed(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetGroupCollapsed(w, r)
}
func (s *Server) handleGetTabs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetTabs(w, r)
}
func (s *Server) handleSetTabs(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetTabs(w, r)
}
func (s *Server) handleBrowseDirectory(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleBrowseDirectory(w, r)
}

func (s *Server) handleGetMonacoSettings(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleGetMonacoSettings(w, r)
}
func (s *Server) handleSetMonacoSettings(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleSetMonacoSettings(w, r)
}
func (s *Server) handleListMonacoExtensions(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleListMonacoExtensions(w, r)
}
func (s *Server) handleToggleMonacoExtension(w http.ResponseWriter, r *http.Request) {
	s.handler.HandleToggleMonacoExtension(w, r)
}

type ChatRequest struct {
	Content   string `json:"content"`
	SessionID string `json:"sessionId,omitempty"`
	Model     string `json:"model,omitempty"`
	RequestID string `json:"request_id,omitempty"`
	// ProjectPath binds the session to a project root (multi-project). Empty
	// falls back to the server's own workdir.
	ProjectPath string `json:"project_path,omitempty"`
	// WindowID binds the session to a desktop window for per-window profile
	// isolation. First value wins; later non-empty values update the binding.
	WindowID string `json:"windowId,omitempty"`
	// PermissionMode optionally seeds a brand-new session's per-session live
	// permission mode (normal|yolo|locked|sandbox). It exists so a draft
	// ("new-*") tab's mode pick survives the first message creating the
	// session: the web has no session id to PUT the override to yet. Ignored
	// for an existing session (use PUT /api/permissions/mode with its id).
	PermissionMode string `json:"permission_mode,omitempty"`
	// PinnedMCPServers names MCP servers whose tools stay attached for this
	// session, so discovery never gates them. Honoured only on the request that
	// creates the session; ignored for an existing session.
	PinnedMCPServers []string `json:"pinned_mcp_servers,omitempty"`
	// ActiveCwd is a folder inside the project to start the chat in (its
	// "Start chat here"). The project root is unchanged; the folder is the
	// agent's working directory. Honoured only on the request that creates the
	// session; ignored for an existing session (use PUT
	// /api/sessions/{id}/cwd to move a chat).
	ActiveCwd string `json:"active_cwd,omitempty"`
	// Async, when set, makes the endpoint acknowledge with 202 as soon as the
	// turn is dispatched instead of holding the HTTP connection open until the
	// agent finishes. The web UI sets it: a browser allows only six concurrent
	// connections per origin over HTTP/1.1, so a connection pinned for every
	// running turn starves the other sessions' requests and makes them look
	// stuck. All turn output reaches the browser over the SSE mirror.
	Async bool `json:"async,omitempty"`
}

type ChatResponse struct {
	Content   string `json:"content"`
	SessionID string `json:"sessionId"`
	Model     string `json:"model"`
}

type SessionInfo struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// ProjectPath is the checkout root a project session row was listed for
	// (the saved root, or a validated linked worktree). Empty on rows from
	// endpoints that are not project-scoped.
	ProjectPath string `json:"project_path,omitempty"`
}

type SessionListResponse struct {
	Sessions []SessionInfo `json:"sessions"`
	Total    int           `json:"total"`
}

type SessionDetail struct {
	SessionInfo
	Messages []agent.Message `json:"messages"`
	Total    int             `json:"total"`
	// Revision is the stored-transcript token (see session.StoredRevisionForDir).
	// Returned alongside the messages so a client can record the revision it
	// fetched at, then detect an out-of-process change later by polling
	// GET /api/sessions/:id/state. Omitted for bridged/in-memory sessions.
	Revision string `json:"revision,omitempty"`
}

type ModelInfo struct {
	Name     string `json:"name"`
	Model    string `json:"model"`
	Provider string `json:"provider"`
	// Active is omitted when false (absent reads as false), which drops one
	// key from every row of the full registry list.
	Active bool `json:"active,omitempty"`
	// DisplayName is the human-readable name from the models.dev registry
	// (e.g. "Ox Alpha Free" for the zen codename "opencode/x-preview-f-free").
	// Empty when the registry doesn't know the model — UIs fall back to the
	// raw id in that case.
	DisplayName string `json:"display_name,omitempty"`
	// Favorite and Recent mirror the TUI model picker's priority sections
	// (★ Favorites / Recently Used): the web and desktop selectors surface
	// these first, sorted exactly like the TUI. Both are raw membership
	// flags — a model can be both; consumers place it in Recently Used only
	// (matching the TUI's dedupe) while still showing it as favorited.
	Favorite bool `json:"favorite,omitempty"`
	Recent   bool `json:"recent,omitempty"`
	// HasModelPrompt flags models with an injectable model-specific custom
	// prompt ({model}.OCODE.md on disk or the embedded fallback) — the web
	// model picker badges them, mirroring the TUI's "◆ Model prompt" row.
	HasModelPrompt bool `json:"has_model_prompt,omitempty"`
	// HasKaizen flags models with at least one force-injected Kaizen tuning
	// directive (digest-bearing conduct skill) admitted for this project.
	HasKaizen bool `json:"has_kaizen,omitempty"`
}

func printServeUsage() {
	fmt.Println("Usage: ocode serve [options]")
	fmt.Println()
	fmt.Println("Start the HTTP server with web UI.")
	fmt.Println()
	fmt.Println("Options:")
	fmt.Println("  -port <port>    Port to listen on (default: 4096)")
	fmt.Println("  -host <host>    Host to bind to (default: 0.0.0.0)")
	fmt.Println("  -open           Open browser after starting")
	fmt.Println("  -remote         Remote mode: bind 127.0.0.1 only, require a generated API")
	fmt.Println("                  token, and write ~/.ocode/remote/serve.json for reconnect")
	fmt.Println("                  discovery (used by `ocode remote --web`, not run directly)")
	fmt.Println("  -h, --help      Show this help message")
	fmt.Println()
	fmt.Println("Environment Variables:")
	fmt.Println("  OPENCODE_SERVER_USERNAME    Basic auth username")
	fmt.Println("  OPENCODE_SERVER_PASSWORD    Basic auth password")
	fmt.Println()
	fmt.Println("Examples:")
	fmt.Println("  ocode serve")
	fmt.Println("  ocode serve -port 8080 -open")
	fmt.Println("  ocode serve -host 127.0.0.1 -port 3000")
}
