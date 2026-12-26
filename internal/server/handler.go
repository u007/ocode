package server

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/appearance"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/boxsession"
	"github.com/u007/ocode/internal/browsertabs"
	"github.com/u007/ocode/internal/cloudconnect"
	"github.com/u007/ocode/internal/computer"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/contextbudget"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/mcpcloud"
	"github.com/u007/ocode/internal/messaging"
	"github.com/u007/ocode/internal/mobile"
	"github.com/u007/ocode/internal/monaco"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/plugins"
	"github.com/u007/ocode/internal/projects"
	"github.com/u007/ocode/internal/scheduler"
	"github.com/u007/ocode/internal/secretjob"
	"github.com/u007/ocode/internal/session"
	shellpkg "github.com/u007/ocode/internal/shell"
	"github.com/u007/ocode/internal/skill"
	ocodesync "github.com/u007/ocode/internal/sync"
	"github.com/u007/ocode/internal/sysperm"
	"github.com/u007/ocode/internal/tabs"
	"github.com/u007/ocode/internal/termtabs"
	"github.com/u007/ocode/internal/tool"
	"github.com/u007/ocode/internal/umlinfo"
	"github.com/u007/ocode/internal/vault"
	"github.com/u007/ocode/internal/velowatch"
)

type Handler struct {
	mu            sync.Mutex
	computerUseMu sync.Mutex
	computerSup   *tool.ProcessSupervisor
	// requestComputerPermissions triggers the OS permission prompts for
	// computer use. Overridable in tests so the suite never fires a real
	// consent dialog; nil falls back to computer.RequestPermissions.
	requestComputerPermissions func(context.Context) computer.PermissionReport
	// tailscaleShareSnapshot reports the server's CURRENTLY cached tailscale
	// exposure without starting one. Injected rather than held as a *Server
	// reference so the Handler stays decoupled, and so the config handlers can
	// read exposure state without taking h.mu across any tailscale work
	// (Handler.mu is a map lock, never a work lock). nil = no exposure
	// subsystem, which the handlers treat as "nothing shared".
	tailscaleShareSnapshot func() tailscaleShareStatus
	// artifactTailscaleShareSnapshot reports the Mode A artifact exposure state
	// without starting one.
	artifactTailscaleShareSnapshot func() tailscaleShareStatus
	// sysPermMu serializes read-modify-write of the system-permissions
	// sub-tree (persisted + the in-memory h.cfg copy).
	sysPermMu sync.Mutex
	// requestSystemPermission triggers one OS permission request for the
	// System Permissions settings section. Overridable in tests so the suite
	// never fires a real consent dialog; nil falls back to sysperm.Request.
	requestSystemPermission func(context.Context, sysperm.Entry) sysperm.RequestResult
	// systemPermissionCatalog builds the catalog for the System Permissions
	// section. Overridable in tests so no OS probe runs; nil falls back to
	// sysperm.Catalog over the persisted config + allowed project roots.
	systemPermissionCatalog func(context.Context) []sysperm.Entry
	// procSup is the server's process supervisor (the same one computerSup
	// aliases), used for server-owned long-lived children that are not
	// computer-use — today the per-project `ssh -N -L` port forwards
	// (handler_portmaps.go). nil for a bare NewHandler().
	procSup *tool.ProcessSupervisor
	// officeAddinPaths lists the Office add-in permission presets. A FIELD, not
	// a package var: a test pins the list without mutating process-global state
	// (which a parallel test would race), and the handler copies the result
	// before marking entries, so a shared stub slice is never mutated.
	// nil falls back to paths.OfficeAddinPaths.
	officeAddinPaths func() []paths.OfficeAddinPath
	// officeAddinRequest probes one Office add-in folder for OS access after a
	// save: on macOS the folder read is what raises the "access data from other
	// apps" consent dialog. Overridable in tests so the suite never fires a real
	// consent dialog; nil falls back to probeOfficeAddinAccess.
	officeAddinRequest func(context.Context, paths.OfficeAddinPath) officeAddinAccessResult
	// portMaps owns one remote.ForwardManager per remote project for the
	// project-scoped /api/portmaps panel. nil for a bare NewHandler(); wired
	// by server.New from procSup.
	portMaps *portMapRegistry
	// velo is the per-project velo watcher supervisor. The noVeloService
	// default keeps the API answering (disabled read, 503 write) until the
	// velowatch adapter is installed via SetVeloService. Never nil.
	velo VeloService
	// veloMgr owns one `velo watch` per enabled local project root. It is built
	// once in NewHandler with its own process supervisor; nil only for a
	// hand-built Handler that never wired one.
	veloMgr *velowatch.Manager
	// umlIndexer caches the AST symbol index for the UML session sub-tab.
	umlIndexer *umlinfo.Indexer
	// remoteHosts owns one remote.RemoteWorkspace per remote host, created
	// lazily on first use. nil for a bare NewHandler(); wired by server.New.
	remoteHosts *remoteHostRegistry
	agents      map[string]*agentSession
	cfg         *config.Config
	// configLoadErr is config.Load's error string from process boot ("" when the
	// config loaded cleanly). It is a plain message, never file contents, and is
	// surfaced by GET /api/config/mask as config_load_error so Settings can warn
	// that defaults are in use.
	configLoadErr string
	// pluginMCP maps each MCP server merged into cfg from an enabled plugin to
	// that plugin's name (plugins.MergeMCPServers). Guarded by mu, like cfg.
	pluginMCP    map[string]string
	messaging    *messaging.Manager
	cloudconnect *cloudconnect.Manager
	// cloudManagers caches one legacy local connector manager per resolved
	// project root; cloudManagersMu guards the map. The boot-default manager
	// above stays the fallback for callers that carry no project.
	cloudManagers   map[string]*cloudconnect.Manager
	cloudManagersMu sync.Mutex
	rc              *RCBridge          // set when proxying to a TUI session
	scheduler       *scheduler.Service // when set, the `cron` tool is wired into agent sessions
	// cronServices resolves the cron engine for a project root, per call. It is
	// installed by the Server (see Server.cronServiceResolver) so the LLM `cron`
	// tool operates on the SESSION's project instead of the server's boot project.
	// nil on a host that never installed a per-project scope, in which case the
	// tool falls back to the single `scheduler` service above.
	cronServices func(root string) (*scheduler.Service, error)
	// sessions is the single authority for session ID → project root + agent
	// lifecycle. Every session-scoped handler resolves through it, so sessions
	// from any registered project load and run (no more cross-project 404s).
	sessions *SessionManager
	// secretJobs runs cancellable, progress-reporting directory-wide
	// encrypt/decrypt jobs (see handler_secret.go), streaming progress as
	// secret_progress/secret_done/secret_error/secret_cancelled events on bus.
	secretJobs *secretjob.Manager
	// cliToolJobs tracks background CLI-utility installs started by the
	// web/desktop `/tools` command (see handler_clitools.go). Install shells
	// out to the platform package manager and can block for minutes, so it is
	// job-id + poll rather than a long-held request.
	cliToolJobs *cliToolJobManager
	// mcpAuthJobs tracks background MCP OAuth flows started by the web/desktop
	// `/mcp-auth` command (see handler_mcp_auth.go). The flow blocks up to 2
	// minutes waiting for the browser callback, so it is job-id + poll.
	mcpAuthJobs *mcpAuthJobManager

	// btwMu guards btwRuns. Held only for map reads/writes, never across the
	// side-query loop (which runs on its own goroutine).
	btwMu sync.Mutex
	// btwRuns holds the in-flight /btw side query per session id. A second
	// /btw replaces (cancels) the first; DELETE cancels by id. The entry is
	// kept after a run completes (cancel cleared) and dropped on /reset-id or
	// session close/eviction. btwSeq is process-wide, so a generation is never
	// reused even after its entry is deleted: the client's staleness guard
	// (a generation lower than the one it holds is dropped) cannot wedge.
	btwRuns map[string]*btwRun
	btwSeq  uint64

	// bus is the unified tagged event bus (Part 02). Every emitters publishes
	// envelopes here; /api/events streams them to web clients.
	bus *EventBus
	// localHub is the app-wide Models view state (handler_localhub.go): download
	// jobs, in-flight model starts and the test seams. Its zero value is ready
	// to use, so NewHandler does not need to build it.
	localHub localHubState
	// localGW is the local compatible-API gateway (local_gateway.go).
	localGW localGateway
	// runsEmitterOn and watchEmittersOn are the once-per-handler start guards
	// for the server-push emitters (runs / git / spending / logs), so repeated
	// /api/events connections only launch each loop once.
	runsEmitterOn          atomic.Bool
	watchEmittersOn        atomic.Bool
	logsEmitterOn          atomic.Bool
	terminalProcsEmitterOn atomic.Bool
	// mcpCache holds the process-wide MCP tool enumeration. MCP server config
	// (h.cfg.MCP) is identical for every session, so connecting to each
	// server is done once per process instead of once per session - see
	// newMCPCache.
	mcpCache *mcpCache
	// mcpSessionOverrides holds per-session MCP enable/disable overrides keyed
	// sessionID -> serverName -> enabled. The sidebar's MCP toggle persists the
	// process-global config (matching /mcp) but ALSO records the choice here so
	// only the toggling chat's agent picks it up on rebuild; other live chats
	// keep their existing tool set until their own next rebuild. Empty/nil means
	// "follow the process-wide config". Guarded by mcpSessionOverridesMu.
	mcpSessionOverrides   map[string]map[string]bool
	mcpSessionOverridesMu sync.RWMutex
	// mcpReload is the async reload state reported by GET /api/mcp/reload.
	// Guarded by mcpReloadMu alone (never h.mu): a status read must not queue
	// behind a reload's config swap. mcpReloadFn is the loader seam tests use
	// to fake enumeration; nil means the real config.Load + warm path.
	mcpReload   mcpReloadStatus
	mcpReloadMu sync.Mutex
	mcpReloadFn func() mcpReloadOutcome
	// advisorEnabled is the process-wide runtime gate for the advisor tool,
	// used by sessions with no per-session override and by the pre-session
	// sidebar/Settings fallback. Seeded from config, flipped from the web
	// Settings form, never persisted back to config. A chat that toggles the
	// advisor persists its own override in transcript metadata
	// (advisorEnabledMetadataKey) and never touches this field, so one chat's
	// toggle cannot leak into another. See advisor_session.go.
	advisorEnabled bool
	// windowProfiles caches windowId -> activeProfile (empty = Default).
	// Hydrated from window-state.json once at startup; mutated only via
	// handleSetWindowActiveProfile which also persists to disk. Avoids file I/O
	// on every auth resolution.
	windowProfiles   map[string]string
	windowProfilesMu sync.RWMutex
	workDir          string // server project root; overridden by the boot path
	projects         *projects.Store
	projectGroups    *projects.GroupStore
	tabsStore        *tabs.Store

	// pulseMu serialises minting/reading the Pulse assistant's state.json so two
	// concurrent first requests cannot create two assistants. Held only around
	// that small file read/write, never across agent construction.
	pulseMu sync.Mutex

	// pulseRemoteBoard caches each connected remote host's board rows for the
	// Pulse assistant (pulse_remote.go). Its own mutex; never held across a request.
	pulseRemoteBoard pulseRemoteBoardCache

	// pulseRemoteConnect remembers the Pulse assistant's last host_connect attempt
	// per host (pulse_remote.go) so a looping model cannot start a connect per call.
	pulseRemoteConnect pulseRemoteConnectState

	// pulseStopIndicators holds recent stop indicators (turn-done, terminal-stop,
	// permission-ask, question-ask) for the Pulse assistant's auto-receive
	// feature. Appended to by runTurn and the terminal polling path; read by
	// pulseBoardSnapshot when pulse_auto_receive is on. Guarded by pulseMu.
	pulseStopIndicators []pulseStopIndicator

	// pulsePreviousTurnActive records the last-known turnActive state per
	// session, used to detect turn-done transitions. Guarded by pulseMu.
	pulsePreviousTurnActive map[string]bool

	// pulsePreviousTerminalRunning records the last-known running state per
	// terminal, used to detect terminal-stop transitions. Guarded by pulseMu.
	pulsePreviousTerminalRunning map[string]bool

	// pulsePreviousAsk records the last-seen pending-ask indicator kind per
	// session ("" when none), used to detect a session newly pausing on a
	// permission or question ask. Guarded by pulseMu.
	pulsePreviousAsk map[string]pulseAskMark

	// pulseDetectMu serialises each "snapshot live state, then apply the
	// transition to pulsePrevious*" pass (gatherLivePulseInputs,
	// detectPulseTerminalStops). Two concurrent passes would otherwise apply
	// snapshots out of order: the older snapshot overwrites the newer one's
	// previous-state and the same stop is recorded twice. Lock order:
	// pulseDetectMu -> pulseMu -> pulseAct.mu.
	pulseDetectMu sync.Mutex

	// pulseStopSeq numbers stop indicators so the activation gate can resume
	// after the last one it judged without relying on timestamps. Guarded by pulseMu.
	pulseStopSeq uint64

	// pulseAct is the Pulse activation gate's bookkeeping
	// (pulse_activation.go). It has its own lock and is never held across a
	// judge call or an assistant turn.
	pulseAct pulseActivationState

	// termTabsStore persists which terminal tabs are open, so a terminal
	// started in one client is visible in another (the session-tab store above
	// does the same for session tabs). Nil when the data dir could not be
	// resolved; its handlers then 500 rather than silently losing the list.
	termTabsStore *termtabs.Store

	// browserTabsStore persists the embedded browser's tab strip and each tab's
	// navigation state, so every client on this server shows the same browser
	// tabs and URLs. Nil when the data dir could not be resolved; its handlers
	// then 500 rather than silently losing the state.
	browserTabsStore *browsertabs.Store
	// browseSurfaces gives the browser agent tool this server's Chrome. Set once
	// by EnableBrowse, before Serve. Nil means no browser tool is registered.
	browseSurfaces browserSurfaces
	// boxMu guards the Upstash box fields below. It is never held across box IO
	// that a request waits on beyond the one-time manager build, and never with h.mu.
	boxMu sync.Mutex
	// boxAccountMu excludes an account delete from box starts for the same
	// installation. handlerBoxes.Start holds it for read, so starts run in
	// parallel; HandleUpstashAccountDelete holds it for write across its box
	// cleanup AND the key/config removal, which is what closes the window where a
	// Start could create a box after the cleanup and lose its key. Lock order:
	// boxAccountMu before boxMu and before any session gate; never the reverse.
	boxAccountMu sync.RWMutex
	// boxes is the Upstash box manager. Nil until a box is first needed (see boxManager).
	boxes *boxsession.Manager
	// boxStop cancels the manager's reaper loop; shutdownBoxes calls it.
	boxStop context.CancelFunc
	// boxLabelCached is the installation label, read once from the data directory.
	boxLabelCached string
	// boxCloses counts the background box teardowns a session close started
	// (terminateSessionBox). A test waits on it so the teardown's journal write
	// finishes before the test's temp home is removed.
	boxCloses sync.WaitGroup
	// newUpstashBoxClient builds the Upstash Box API client for the boxes endpoints.
	// Nil means the production client; tests replace it with a fake server.
	newUpstashBoxClient func(apiKey string) (upstashBoxAPI, error)
	monaco              *monaco.Store
	// appearance discovers VS Code colour themes in installed editor extensions
	// and converts them on demand (handler_appearance.go). It is local to this
	// machine by design: the endpoints take no ?host= and are never proxied.
	// Nil only if a caller replaced it; the handlers then answer 503.
	appearance *appearance.Service
	// appearanceWriteMu serialises the appearance settings write path: the
	// config save, the read-back that reports the stored block, and the push of
	// those roots into the live service. The config file has its own lock, but
	// that only covers the write; without this, two PUTs can interleave between
	// save and apply so the service ends up scanning roots that are not on disk.
	appearanceWriteMu sync.Mutex
	// vault is the password vault backed by <GlobalDataDir>/browse/vault.json;
	// nil when the data dir could not be resolved (its handlers then 500).
	// vaultGrants records which client surfaces have unlocked it; guarded by
	// vaultMu. A surface is client-supplied UX state, not a security boundary —
	// the auth token is the boundary.
	vault       *vault.Vault
	vaultMu     sync.Mutex
	vaultGrants map[string]bool
	// dbGrants holds the plaintext URLs of unlocked DB connections, keyed by
	// client surface then connection name; guarded by dbMu. Never serialized.
	// dbPools holds the open handle for each granted connection, opened on
	// first use and closed when its grant is replaced, locked or removed.
	// dbLastUsed bounds the other two: a surface is retired after
	// dbSurfaceIdleTTL without a request, because the key is per panel mount and
	// a client that never calls lock must not leak a credential forever.
	dbMu       sync.Mutex
	dbGrants   map[string]dbGrant
	dbPools    map[string]map[string]*sql.DB
	dbLastUsed map[string]time.Time
	// terminalAuthConfigured and terminalLoopback are set by Server.New. A
	// terminal is only exposed without credentials when the server is bound to
	// a loopback address.
	terminalAuthConfigured bool
	terminalLoopback       bool
	// mobileManager and mobileListDevices back /api/mobile/*. The manager owns
	// its own mutex; Handler.mu is never held across adb or session I/O.
	mobileManager     mobileManager
	mobileListDevices func(context.Context) ([]mobile.Device, error)
	// mobileOrigins returns ocode's own allowed origins (local listen origin and
	// configured HTTPS origins). Set by Server.New; nil fails closed. Never
	// derived from the request Host header.
	mobileOrigins func() []string
	// terminalProcs tracks the pid of every open terminal pty, read by the
	// terminal-processes emitter to report per-terminal CPU/mem.
	terminalProcs *terminalRegistry
	// terminalSessions owns the live pty shells so a reconnecting socket can
	// reattach to its shell after a page reload instead of respawning it.
	terminalSessions *terminalSessionTable
	// shellSessions owns the persistent interactive shell a `!` command runs
	// in, keyed by frontend tab id. Lazy-created on first use; closed on tab
	// close, moved on /reset-id, reaped when idle.
	shellSessions *shellSessionRegistry
	// viewerStates holds, per session id, the last file-preview snapshot the
	// web SPA pushed (the viewer_state agent tool reads it). Guarded by
	// viewerMu, never h.mu. Lazily initialised by HandlePutSessionViewer.
	viewerMu     sync.Mutex
	viewerStates map[string]viewerSnapshot
	// editorTabs holds, per browser window, the file tabs that window has open
	// (PUT /api/editor-tabs). Memory only; the zero value is ready to use.
	editorTabs editorTabsStore
	// remoteProjectMu serializes remote terminal admission with edits to the
	// saved remote-project identity. This closes the check-then-reserve race
	// where an old terminal could be published after an edit commits.
	remoteProjectMu sync.Mutex
	// remoteShellCache memoizes per-host shell probes (canonical
	// remote.Target.String() → remote.RemoteShellInfo) so the Settings UI and
	// terminal-config reads do not ssh on every request. Guarded by its own
	// mutex: probes run outside h.mu (an ssh round-trip must never hold the
	// handler lock).
	remoteShellCacheMu sync.Mutex
	remoteShellCache   map[string]remoteShellCacheEntry
	// terminalProcsWake is a one-slot wake signal for the
	// terminal-processes emitter so a newly opened terminal pushes its
	// memory footprint immediately instead of waiting for the next ticker
	// interval. Capacity 1 + non-blocking send keeps it edge-triggered.
	terminalProcsWake chan struct{}

	// headlessSubs is the subscriber list for broadcasting live SSE events
	// in headless/serve mode (when no RC bridge is active). The SSE mirror
	// endpoint subscribes here and chat endpoints broadcast deltas through
	// this list, so the browser receives streaming tokens even without a TUI.
	headlessSubs map[chan SSEEvent]struct{}
	headlessMu   sync.Mutex

	// fileGrantStore holds the EDITOR-ONLY grants: directories OUTSIDE any
	// project root that the user explicitly opened the file editor/preview at.
	// It is deliberately NOT `extra_allowed_paths` — that list is shared with
	// the AGENT's permission scope (tool.ExtraAllowedRoots →
	// PermissionManager.AllowedRoots), so granting a path there would
	// silently widen what the agent may read/write without asking. A grant
	// here is consulted only by the file read/write/open surfaces.
	//
	// Lazily created by fileGrants(); nil until the first grant request.
	fileGrantStore *fileGrantStore

	// toolOutput batches incremental tool output into tool_output events.
	// Keyed by session+call so concurrent tool calls stay independent; entries
	// are released when their tool_result arrives.
	toolOutput *toolOutputCoalescer

	// turnMu guards turnLocks, the per-session turn serialization mutexes
	// (Part 03 persist-then-202 / async bootstrap). Turns on different
	// sessions run in parallel; turns on one session are strictly ordered.
	turnMu    sync.Mutex
	turnLocks map[string]*sync.Mutex
	// cancelMu guards pendingCancel, the per-session cancellation flags for
	// HandleCancelSession. A cancel that arrives before the agent is registered
	// (e.g. during bootstrap) is held here so executeTurnJob can observe it.
	cancelMu      sync.Mutex
	pendingCancel map[string]bool
	// askHooks holds the answer hook running for a session's ui ask, keyed by
	// session id. Guarded by cancelMu. See handler_ui_ask.go.
	askHooks map[string]*askHookRun
	// peerPause holds sessions an external agent paused (peer_host.go).
	peerPause peerPauses
	// turnInFlight counts dispatched turn jobs that have not finished yet
	// (registered by dispatchTurn before the job goroutine starts, released
	// by the job's deferred completion). A cancel arriving between dispatch
	// and the job's first pendingCancel check must still be honored, so
	// HandleCancelSession treats a session with an in-flight job as active.
	// A counter (not a bool) is required: multiple async sends can dispatch
	// concurrently, and one job clearing a bool would hide a still-queued job
	// from cancellation.
	turnInFlight map[string]int
	// shutdownMu guards shutdownStarted. Once Shutdown begins, dispatchTurn
	// refuses new turn jobs so shutdown can join a bounded set; turnJobsWG
	// tracks every dispatched job (including jobs still bootstrapping an
	// agent, which own no resident agent yet) so shutdown waits for them
	// instead of missing them.
	shutdownMu      sync.Mutex
	shutdownStarted bool
	turnJobsWG      sync.WaitGroup

	// drainMu guards queueDrainers: one drainer goroutine per session with a
	// persisted pending queue (scheduleQueueDrain). The entry is removed under
	// drainMu after a re-check of the queue, so a push cannot be left behind by
	// an exiting drainer.
	drainMu       sync.Mutex
	queueDrainers map[string]*queueDrainState

	// closePending marks sessions whose HandleCloseSession release could not
	// run immediately (an active turn held the agent). executeTurnJob drains
	// the marker after the turn (or bootstrap) finishes and releases the
	// agent then, so closing a session while it is running still tears the
	// backend down promptly instead of waiting for the idle eviction loop.
	// Guarded by cancelMu.
	closePending map[string]bool
	// saveMu guards saveLocks, the per-path file-save serialization mutexes.
	// Concurrent PUT /api/files/content for the same realTarget are
	// serialized so the compare-and-write 409 check is not TOCTOU-racy
	// against other ocode saves (external editors remain uncooperative).
	saveMu    sync.Mutex
	saveLocks map[string]*sync.Mutex
	// turnHeartbeatInterval is the turn_heartbeat period (10s default; tests
	// shorten it). It must be set before any turn starts for that handler.
	turnHeartbeatInterval time.Duration
	// sseKeepaliveInterval is the /api/events idle-comment period (20s
	// default; tests shorten it). Set before the first events connection.
	sseKeepaliveInterval time.Duration
	// mcpBootstrapTimeout bounds the MCP wait during agent bootstrap (30s
	// default; tests shorten it). Set before any bootstrap for that handler.
	mcpBootstrapTimeout time.Duration

	// titleGen guards one-shot session-title generation for headless turns
	// (web/desktop, no TUI). See title_gen.go.
	titleGen *titleGenState

	// syncMu guards syncClientInst/syncStop, which back the /api/sync/* routes
	// (web/desktop equivalent of the TUI's /login, /logout). The lock is
	// owned internally by syncClient() and detachSyncClientForLogout() —
	// callers must NOT hold syncMu. This centralizes the lock contract so
	// a future caller cannot race on the shared *sync.Client.
	syncMu         sync.Mutex
	syncClientInst *ocodesync.Client
	syncStop       func()
	// syncConfiguredURL is the cfg.Ocode.SyncURL value last used to build
	// syncClientInst, so syncClient() only rebuilds it when that setting
	// actually changes at runtime — never on every call, which would clobber
	// a client pointed at a test server or otherwise built out-of-band.
	syncConfiguredURL string
	// syncNowInFlight guards the manual/auto sync-now pull so concurrent
	// clicks (or a poll and a click) don't launch overlapping network pulls.
	// Guarded by syncMu; the actual Pull runs outside the lock.
	syncNowInFlight bool
	// syncEnabled is this machine's automatic-sync intent. Guarded by syncMu.
	// Default true (auto-sync on); persisted beside the token by internal/sync.
	syncEnabled bool

	// mcpCloudMu guards the outbound cloud-connector relay pointer. Never let
	// a Handler.mu-style lock wrap relay Stop (it waits for the poller).
	mcpCloudMu sync.Mutex
	mcpCloud   *mcpcloud.Relay

	// lspMgrs holds one LSP manager per project root. Sessions bound to the
	// same project share a manager (multiple tabs on one repo don't spawn
	// redundant gopls processes), while sessions on different registered
	// projects each get language servers rooted at their own repo — see
	// lspManagerFor.
	lspMu   sync.Mutex
	lspMgrs map[string]*lsp.Manager

	// mediaTokens holds in-memory capability tokens for the local audio/video
	// streaming path (see media_tokens.go). A <video>/<audio> element can't
	// send the Authorization header, so the SPA exchanges its bearer for a
	// single-file, short-lived token it can put in the URL.
	mediaTokens *mediaTokenStore

	// artifactTokens holds durable per-artifact capability tokens (hashed on
	// disk) and is consulted by artifactAuthMiddleware.
	artifactTokens *artifactTokenStore
	// mailer hooks for artifact publish/invite notifications (tests inject mocks)
	Mailer         any
	ArtifactMailer any
	EmailSender    any
	EmailFunc      any
	SendMailFunc   any
	SendEmailFunc  any
	NotifyMailer   any
	MailerFunc     any
	// artifactRL is the separate rate limiter for anonymous artifact visitors,
	// distinct from the owner API limiter (s.rl).
	artifactRL *rateLimiter

	// remoteSyncMu guards the single-flight state of SyncConnectedRemoteHosts.
	remoteSyncMu      sync.Mutex
	remoteSyncRunning bool
	// remoteSyncLastLazy is the unix-nano time of the last lazy remote re-sync
	// kick (see maybeSyncRemoteHostsLazily).
	remoteSyncLastLazy atomic.Int64
	remoteSyncPending  bool
}

// SetTerminalAccessPolicy configures the security boundary for the terminal
// endpoints. It is kept on Handler so direct handler tests exercise the same
// policy as the server routes.
func (h *Handler) SetTerminalAccessPolicy(authConfigured, loopback bool) {
	h.mu.Lock()
	h.terminalAuthConfigured = authConfigured
	h.terminalLoopback = loopback
	h.mu.Unlock()
}

// SetTerminalDetachTTL sets how long a detached shell is kept alive awaiting
// reattach. Called by Server.SetRemoteMode(true) to extend it to 24 h on the
// host and by Server.SetDesktopMode to disable it (terminalDetachTTLNever); a
// fresh handler defaults to terminalDetachTTL.
func (h *Handler) SetTerminalDetachTTL(d time.Duration) {
	h.terminalSessions.mu.Lock()
	h.terminalSessions.detachTTL = d
	h.terminalSessions.mu.Unlock()
}

// canonicalLSPProjectRoot normalizes roots before they become LSP manager
// keys or status identities. Project entries may arrive as "~", relative
// paths, or symlink aliases; all of those should resolve to one manager and
// one sidebar row rather than creating duplicate language-server processes.
func canonicalLSPProjectRoot(root string) string {
	if root == "" {
		root = "."
	}
	if expanded, err := projects.ExpandHome(root); err != nil {
		log.Printf("server: expand LSP project root %q: %v", root, err)
	} else {
		root = expanded
	}
	if absolute, err := filepath.Abs(root); err != nil {
		log.Printf("server: make LSP project root absolute %q: %v", root, err)
	} else {
		root = absolute
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	} // intentionally not logged: a project root may not exist yet during setup.
	return filepath.Clean(root)
}

func lspProjectRootKey(root string) string {
	root = canonicalLSPProjectRoot(root)
	if os.PathSeparator == '\\' {
		return strings.ToLower(root)
	}
	return root
}

// lspManagerFor returns the LSP manager rooted at the given project root,
// creating it on first use. Sessions on the same canonical project share a
// manager so multiple tabs don't spawn redundant language-server processes;
// sessions on different registered projects get managers rooted at their own
// repo. An empty root falls back to the server's workdir and then to ".".
func (h *Handler) lspManagerFor(root string) *lsp.Manager {
	if root == "" {
		root = h.workDir
	}
	if root == "" {
		root = "."
	}
	root = canonicalLSPProjectRoot(root)
	h.lspMu.Lock()
	defer h.lspMu.Unlock()
	if h.lspMgrs == nil {
		h.lspMgrs = make(map[string]*lsp.Manager)
	}
	mgr, ok := h.lspMgrs[root]
	if !ok {
		shared := false
		if h.cfg != nil {
			shared = h.cfg.LSPShared
		}
		mgr = lsp.NewManagerWithShared(root, shared)
		h.lspMgrs[root] = mgr
		// Mirror the TUI's eager warmup (tui/model.go) so the web/desktop
		// sidebar shows language servers immediately instead of staying empty
		// until the agent happens to invoke an LSP tool. Skipped under `go
		// test` for the same reason the TUI skips it: WarmUp spawns external
		// servers that race temp-dir cleanup.
		if !testing.Testing() {
			go mgr.WarmUp(root)
		}
	}
	return mgr
}

// collectLSPStatuses reports the servers discovered across every per-project
// LSP manager, in the same shape the TUI's collectLSPStatuses builds from its
// own manager, plus headless lifecycle states for starting/failed servers — used
// for the web/desktop status path.
func (h *Handler) collectLSPStatuses() []LSPStatus {
	h.lspMu.Lock()
	mgrs := make([]*lsp.Manager, 0, len(h.lspMgrs))
	for _, m := range h.lspMgrs {
		mgrs = append(mgrs, m)
	}
	h.lspMu.Unlock()

	out := []LSPStatus{}
	for _, mgr := range mgrs {
		statuses := mgr.Statuses()
		if len(statuses) == 0 {
			continue
		}

		var errByCmd, warnByCmd map[string]int
		if ds := mgr.Diagnostics(); ds != nil {
			errByCmd = make(map[string]int)
			warnByCmd = make(map[string]int)
			for _, d := range ds.All() {
				switch d.Severity {
				case lsp.SeverityError:
					errByCmd[d.ServerCmd]++
				case lsp.SeverityWarning:
					warnByCmd[d.ServerCmd]++
				}
			}
		}

		for _, s := range statuses {
			state := s.State
			if state == "" {
				state = "running"
			}
			out = append(out, LSPStatus{
				Cmd:                 s.Cmd,
				LangID:              s.LangID,
				Root:                mgr.Root(),
				State:               state,
				Detail:              s.Detail,
				DiagnosticsErrors:   errByCmd[s.Cmd],
				DiagnosticsWarnings: warnByCmd[s.Cmd],
			})
		}
	}
	// Keep the multi-project inventory deterministic; map iteration order must
	// not make the sidebar flicker between projects or server rows.
	sort.Slice(out, func(i, j int) bool {
		if out[i].Root != out[j].Root {
			return out[i].Root < out[j].Root
		}
		return out[i].Cmd < out[j].Cmd
	})
	return out
}

// lspStatusesForRoot limits the process-wide status list to one canonical
// project. Session status is consumed by the per-chat CoworkSidebar; returning
// rows from other projects there makes the root filter look like a false
// "No LSP servers" result and can mix diagnostics across tabs. The returned
// Root is rewritten to the caller's display spelling (for example "~" or a
// symlink path) so existing status consumers keep their established CWD
// contract while comparison itself remains canonical.
func (h *Handler) lspStatusesForRoot(root string) []LSPStatus {
	return filterLSPStatusesByRoot(h.collectLSPStatuses(), root)
}

func filterLSPStatusesByRoot(servers []LSPStatus, root string) []LSPStatus {
	want := lspProjectRootKey(root)
	out := make([]LSPStatus, 0, len(servers))
	for _, status := range servers {
		if lspProjectRootKey(status.Root) == want {
			status.Root = root
			out = append(out, status)
		}
	}
	return out
}

type agentSession struct {
	agent    *agent.Agent
	messages []agent.Message
	model    string
	// droppedActiveCwd is the stored working folder buildAgentSession found
	// missing and cleared. runTurn consumes it once and tells the user the chat
	// moved back to the project root. Written before the session is published
	// and read under as.mu.
	droppedActiveCwd string
	// thinkingBudget is the extended-thinking budget the client was built
	// with (per-session override or global default); compared in
	// reconcileProfileAgent so a reasoning-level change rebuilds the client.
	thinkingBudget int
	// profile is the effective profile name the agent was built with ("" = base).
	// Compared against the window's current active profile on each turn so a
	// profile switch takes effect on the next turn without an app restart.
	profile string
	// credVersion snapshots auth.CredentialVersion() at build time, so an
	// in-place credential edit triggers a rebuild even when nothing else
	// changed — not just a switch to a different profile, and not just a
	// profile-overlay edit. It covers the BASE store too (TUI /connect, the
	// web/desktop Connectors settings write auth.json). See
	// reconcileProfileAgent.
	credVersion int64
	// disabledSkills snapshots the effective disabled-skill set this agent was
	// built with. The base-prompt skill catalog, the discovery corpus and the
	// Kaizen digest block are all baked in at construction, so a sidebar toggle
	// must rebuild the agent to take effect. reconcileProfileAgent compares this
	// against the CURRENT set on the next turn, which is how a toggle made while
	// a turn was running still lands (the mid-turn rebuild is deferred, exactly
	// like an MCP toggle). Nil/empty means "nothing disabled".
	disabledSkills map[string]bool
	// mcpCache is the process-wide MCP cache this agent's tool set was
	// enumerated from. A reload installs a NEW cache pointer rather than
	// mutating the old one, so reconcileProfileAgent detects a rebuild that was
	// deferred mid-turn by comparing this pointer against the live h.mcpCache.
	// Nil means "not recorded" (a session not built by buildAgentSession), which
	// reconcile treats as "no change" — the same rule as suggestedResponses.
	mcpCache *mcpCache
	// suggestedResponses snapshots the suggested-responses setting this agent
	// was BUILT WITH. The prompt fragment is baked into the cached system
	// prompt at construction, so a toggle must rebuild the agent to take
	// effect.
	//
	// It is a POINTER so "not recorded" is distinguishable from "recorded as
	// false". A session built by buildAgentSession always records it. A
	// session assembled by hand (a test, or a helper that injects its own
	// agent) records nothing, and for such a session the flag is UNKNOWN — the
	// agent was not built from the server's config, so comparing it against
	// the config is meaningless and would report "changed" on every turn,
	// forcing a rebuild that can fail (a 500 on a chat that had nothing to do
	// with suggestions). reconcileProfileAgent treats an unset snapshot as "no
	// change".
	suggestedResponses *bool
	// communicationStyle snapshots the communication-style setting this agent
	// was BUILT WITH, with the same pointer semantics as suggestedResponses: nil
	// means "not recorded" and reconcileProfileAgent treats it as "no change".
	communicationStyle *bool
	// preferenceMemory snapshots the preference-memory setting this agent was
	// BUILT WITH, with the same pointer semantics as communicationStyle: nil
	// means "not recorded" and reconcileProfileAgent treats it as "no change".
	preferenceMemory *bool
	// liveAppend mirrors a mid-turn transcript row into the in-flight
	// live-persist view (set by wireLivePersist for headless turns). Without it,
	// rows appended directly to messages — the auto-continue notice and resume
	// prompt — never reach disk, and a concurrent-writer reconcile at turn end
	// sees a non-prefix suffix and duplicates/reorders rows. Nil for bridged
	// turns, where the TUI persists its own transcript.
	liveAppend func(agent.Message)
	// liveReset replaces the live-persist view after a between-step compaction
	// rewrote the transcript (set alongside liveAppend).
	liveReset func([]agent.Message)
	// liveResetHook is a test-only seam: when non-nil it is invoked with the
	// same messages as liveReset, so a test can observe the live-persist view
	// being restarted without instrumenting production code.
	liveResetHook func([]agent.Message)
	mu            sync.Mutex
	// childAsks is the registry of sub-agent permission asks parked on this
	// session. It deliberately lives OUTSIDE as.mu (own mutex, never takes
	// as.mu): runTurn holds as.mu for the whole turn and a synchronous sub-agent
	// dispatch is parked inside that turn, so the ask could not otherwise be
	// reported to — or answered by — an HTTP caller. nil is a valid empty
	// registry (see childPermAsks).
	childAsks *childPermAsks
	// childQuestions is the registry of agent questions parked on this session
	// (the Claude Code AskUserQuestion bridge). Same locking contract as
	// childAsks: its own mutex, never as.mu. nil is a valid empty registry.
	childQuestions *childQuestionAsks
	// spentMicros is this session's accumulated LLM spend in USD micros
	// (1e-6 USD), summed from each turn's Step messages' Spend plus side-path
	// calls (advisor/compact) via OnSideUsage. Atomic: written by the turn
	// goroutine and read by HTTP status handlers without taking as.mu.
	spentMicros atomic.Int64
	// inTokens/outTokens/cachedTokens/totalTokens are this session's accumulated
	// LLM token counts, the headless counterpart of the TUI's sidebarTelemetry.
	// Summed from each turn's Step messages' Usage plus side-path calls
	// (advisor/compact) via OnSideUsage, and seeded from the persisted session
	// metadata the TUI also reads/writes. Atomic for the same reason as
	// spentMicros: written by the turn goroutine, read lock-free by HTTP status
	// handlers (applySessionUsage must stay lock-free — see its doc).
	inTokens     atomic.Int64
	outTokens    atomic.Int64
	cachedTokens atomic.Int64
	totalTokens  atomic.Int64
	// liveCounted holds the Usage pointers of messages already added to the
	// token/spend totals as they streamed (countMessageLive), so the turn-end
	// addUsageFromMessages/addSpendFromMessages skip them instead of counting
	// them twice. Keyed by pointer: a Message copy shares its *TokenUsage.
	liveCounted sync.Map
	// memoryMaintMu guards memoryMaintDeferred. Own mutex, never as.mu: a job
	// that completes while a turn holds as.mu records its memory maintenance
	// pass here instead of running it (see queueJobMemoryMaintenance).
	memoryMaintMu       sync.Mutex
	memoryMaintDeferred *deferredMemoryMaint
}

func NewHandler() *Handler {
	cfg, err := config.Load()
	configLoadErr := ""
	if err != nil {
		// A malformed ocodeconfig (e.g. the reserved browser.extensions key)
		// must not be silently ignored; surface it on the desktop/web boot path
		// that browser-mode consumers ride on. Other load sites (TUI, auth)
		// may still swallow; this is the one serving path that must not.
		configLoadErr = err.Error()
		log.Printf("config: load ocode config: %v", err)
	}
	agent.ApplyAgentConfig(cfg)
	advisorEnabled := cfg == nil || cfg.Ocode.Advisor.Enabled
	if cfg != nil {
		agent.SyncHarnessFromConfig(cfg.Ocode.FakeAgent)
	}
	// Direct Handler users (including tests) still need a useful project root.
	// The desktop/server boot path replaces this with its explicit project root
	// through SetWorkDir before serving requests.
	defaultWorkDir, _ := os.Getwd()
	// Plugin-declared MCP servers of the default project join the in-memory
	// config before the process-wide MCP cache warms from it. Project-local
	// plugins are left out: the shared config serves every project, and each
	// session merges its own project's plugins (see buildAgentSession).
	pluginMCP := plugins.MergeSharedMCPServers(cfg, defaultWorkDir)

	projStore, projGroupStore, err := projects.NewStore()
	if err != nil {
		log.Printf("handler: init project store: %v (multi-project UI disabled)", err)
	}

	tabsStore, err := tabs.NewStore()
	if err != nil {
		log.Printf("handler: init tab store: %v (open-tab persistence disabled)", err)
	}

	termTabsStore, err := termtabs.NewStore()
	if err != nil {
		log.Printf("handler: init terminal tab store: %v (shared terminal-tab persistence disabled)", err)
	}

	browserTabsStore, err := browsertabs.NewStore()
	if err != nil {
		log.Printf("handler: init browser tab store: %v (shared browser-tab persistence disabled)", err)
	}

	gd, _ := paths.GlobalDataDir()
	msgStore, err := messaging.NewStore(filepath.Join(gd, "messaging.sqlite"))
	var msgMgr *messaging.Manager
	if err != nil {
		log.Printf("handler: init messaging store: %v", err)
	} else {
		msgMgr = messaging.NewManager(msgStore, gd)
		messaging.DefaultManager = msgMgr
	}

	// Cloud storage connectors. The legacy boot-default manager is no longer
	// bound to os.Getwd(): per-project managers are resolved lazily from the
	// validated project param (cloudManager), so one process never shares a
	// single keychain blob across projects.
	var ccMgr *cloudconnect.Manager
	ccMgr = cloudconnect.NewManager(gd, "", os.Getenv("OCODE_CLOUD_MASTER_PASSWORD"))
	cloudconnect.DefaultManager = ccMgr

	monacoStore, err := monaco.NewStore()
	if err != nil {
		log.Printf("handler: init monaco store: %v (editor config disabled)", err)
	}

	// The appearance scan is rooted at the real user home: installed editor
	// extensions are a property of the machine, not of any project. Extra roots
	// come from config so a user can add a portable install.
	appearanceHome, err := os.UserHomeDir()
	if err != nil {
		log.Printf("handler: resolve home for appearance discovery: %v (editor themes unavailable)", err)
	}
	var appearanceExtra []string
	if cfg != nil {
		appearanceExtra = cfg.Ocode.Appearance.ExtraExtensionDirs
	}
	appearanceService := appearance.NewService(appearanceHome, appearanceExtra)

	veloMgr := newVeloManager()
	mobileADB := mobile.NewADB()

	h := &Handler{
		agents:              make(map[string]*agentSession),
		cfg:                 cfg,
		configLoadErr:       configLoadErr,
		pluginMCP:           pluginMCP,
		officeAddinPaths:    paths.OfficeAddinPaths,
		advisorEnabled:      advisorEnabled,
		workDir:             defaultWorkDir,
		projects:            projStore,
		projectGroups:       projGroupStore,
		tabsStore:           tabsStore,
		termTabsStore:       termTabsStore,
		browserTabsStore:    browserTabsStore,
		messaging:           msgMgr,
		cloudconnect:        ccMgr,
		monaco:              monacoStore,
		umlIndexer:          umlinfo.NewIndexer(),
		appearance:          appearanceService,
		vaultGrants:         make(map[string]bool),
		headlessSubs:        make(map[chan SSEEvent]struct{}),
		toolOutput:          newToolOutputCoalescer(),
		mcpCache:            newMCPCache(),
		mcpSessionOverrides: make(map[string]map[string]bool),
		mcpReload:           mcpReloadStatus{phase: mcpReloadIdle},
		velo:                noVeloService{},
		veloMgr:             veloMgr,
		titleGen:            newTitleGenState(),
		bus:                 NewEventBus(),
		terminalProcs:       newTerminalRegistry(),
		terminalSessions:    newTerminalSessionTable(),
		mobileManager:       newMobileManagerAdapter(mobile.NewManager(mobileADB)),
		mobileListDevices:   mobileADB.ListDevices,
		shellSessions: newShellSessionRegistry(func(opts shellpkg.SessionOptions) (shellSession, error) {
			return shellpkg.NewSession(opts)
		}, defaultSessionIdleTimeout, time.Now),
		mediaTokens: newMediaTokenStore(),
		artifactTokens: func() *artifactTokenStore {
			st, err := newArtifactTokenStore(artifactStoreDir())
			if err != nil {
				log.Printf("artifact token store init failed: %v", err)
				return nil
			}
			return st
		}(),
		artifactRL:                   newRateLimiter(),
		terminalProcsWake:            make(chan struct{}, 1),
		secretJobs:                   secretjob.NewManager(),
		cliToolJobs:                  newCLIToolJobManager(),
		mcpAuthJobs:                  newMCPAuthJobManager(),
		saveLocks:                    make(map[string]*sync.Mutex),
		pendingCancel:                make(map[string]bool),
		turnInFlight:                 make(map[string]int),
		closePending:                 make(map[string]bool),
		pulsePreviousTurnActive:      make(map[string]bool),
		pulsePreviousTerminalRunning: make(map[string]bool),
		pulsePreviousAsk:             make(map[string]pulseAskMark),
	}
	// The HTTP handlers talk to the watcher supervisor only through VeloService;
	// the adapter maps velowatch.Status into the server's own VeloStatus.
	h.SetVeloService(veloManagerAdapter{mgr: veloMgr})

	if msgMgr != nil {
		msgMgr.OnInbound = func(m messaging.Message) {
			if h.bus != nil {
				h.bus.Publish("messaging_message", "", "", m)
			}
		}
	}

	// The session registry is the single authority for session → project root
	// + agent lifecycle. Its resolution search space is the handler's own
	// workdir first (backward compat with single-project servers) plus every
	// saved project root; the onEvict hook keeps the legacy h.agents mirror in
	// sync when idle agents are released.
	h.sessions = NewSessionManager(defaultSessionIdleTimeout, h.sessionSearchRoots, func(sessionID string) {
		h.mu.Lock()
		as := h.agents[agentKey(sessionID)]
		delete(h.agents, agentKey(sessionID))
		h.mu.Unlock()
		// An evicted session's explanations go with it (in flight and cached).
		invalidateToolDigests(as)
		// Drop the per-session turn lock too — otherwise one mutex leaks per
		// session id the process has ever served (the map is keyed by id and
		// nothing else removed entries).
		h.turnMu.Lock()
		delete(h.turnLocks, sessionID)
		h.turnMu.Unlock()
		// Stop and forget any in-flight /btw side query before shutting
		// down the agent (mirrors HandleCloseSession ordering). The entry is
		// removed so evicted sessions do not accumulate in btwRuns; generations
		// come from the process-wide btwSeq, so a later run still supersedes
		// any frame the browser holds from this one.
		h.cancelBtwRun(sessionID, true)

		// Drop any per-session MCP overrides so the map doesn't grow one entry
		// per session id the process has ever served.
		h.clearMCPSessionOverrides(sessionID)

		// Shut down the released agent so plugin/LSP/background workers
		// don't linger past eviction (mirrors the register-dedup path).
		if as != nil {
			// Deny every parked sub-agent permission ask first, so no child
			// goroutine is left waiting on a channel whose session is gone.
			// Agent.Shutdown closes the stop channel too, which the asker also
			// watches — but it does so asynchronously behind a bounded wait, and
			// the asker's own auto-deny is what guarantees the registry empties.
			as.childAsks.denyAll()
			as.childQuestions.denyAll()
			if as.agent != nil {
				as.agent.Shutdown()
			}
		}
	})

	// Reap persistent `!` shells that have been idle past the session idle
	// timeout, so a tab that is never explicitly closed does not pin a shell
	// (and its rc environment) for the life of the process.
	h.shellSessions.startReaper(defaultSessionIdleTimeout / 4)

	h.mcpCache.warm(cfg)
	h.windowProfiles = make(map[string]string)
	if m, err := config.WindowStateForTest(); err == nil {
		for k, v := range m {
			h.windowProfiles[k] = v
		}
	}

	// Wire the agent's debug log sink so the Log tab (backed by debuglog.Log,
	// see handler_logs.go) receives entries in headless/desktop mode. The TUI
	// wires the same sink before starting its alt-screen; guard so a server
	// started from within an RC-bridged TUI session doesn't clobber it.
	if agent.DebugAppend == nil {
		agent.DebugAppend = func(kind, msg string) {
			debuglog.Log.Append(debuglog.Entry{Kind: debuglog.EntryKind(kind), Message: msg})
		}
	}

	// The password vault is a single encrypted file beside the browse state. If
	// the data dir cannot be resolved the vault stays nil and its handlers
	// report 500 rather than silently writing somewhere unexpected.
	if dataDir, err := paths.GlobalDataDir(); err != nil {
		log.Printf("handler: resolve password vault path: %v (vault disabled)", err)
	} else {
		h.vault = vault.New(filepath.Join(dataDir, "browse", "vault.json"))
	}
	// Every plan write (todowrite, todo_update, the task link write-back)
	// pushes the plan. The hook runs on the writer's goroutine, so hand the
	// file read and bus publish to another one.
	tool.OnTodoWritten(func(scope tool.TodoScope) {
		crashguard.Go(func() { h.publishTodoUpdated(scope.SessionID) })
	})
	// Load this machine's automatic-sync intent. Single-threaded at construction,
	// so no lock is needed here. A corrupt intent file is logged and left off so
	// it never silently overrides an explicit opt-out.
	if enabled, err := ocodesync.LoadSyncEnabled(); err == nil {
		h.syncEnabled = enabled
	} else if err != nil {
		log.Printf("sync: load auto-sync intent: %v (leaving auto-sync off)", err)
	}
	return h
}

// SetVeloService installs the velo watcher supervisor. nil restores the
// noVeloService default, so clearing the service never leaves a nil deref.
func (h *Handler) SetVeloService(svc VeloService) {
	if svc == nil {
		svc = noVeloService{}
	}
	h.velo = svc
}

// allowedProjectRoots returns the set of project roots this server serves
// LOCALLY: its own workdir first (backward compat with single-project
// servers) plus every saved LOCAL project root. It is the shared trust
// boundary for anything that binds work to a project directory on this
// machine — session resolution (SessionManager), the interactive terminal's
// per-project cwd, the file tree/content/secret/sysperm handlers and /init.
//
// Remote (SSH/WSL) entries are deliberately EXCLUDED: their Path is
// interpreted on the other machine, and a remote record is registered as a
// local project on ITS server (where projects.Add expands it), never here.
// Including it would let a local request name a remote record's path and have
// this server serve/browse/run on THIS filesystem at that path — a saved
// {host, path:"/"} would expose the whole local disk. See
// docs/gotchas/remote-project-path-trust-boundary.md.
func (h *Handler) allowedProjectRoots() []string {
	roots := make([]string, 0, 4)
	if h.workDir != "" {
		roots = append(roots, h.workDir)
	}
	if h.projects != nil {
		for _, p := range h.projects.List() {
			if p.Host != "" || p.Path == "" {
				continue
			}
			roots = append(roots, p.Path)
		}
	}
	return roots
}

// notifyTerminalProcsChanged wakes the terminal-processes emitter so a
// freshly registered terminal publishes its memory footprint without waiting
// for the next ticker tick. Non-blocking and edge-triggered.
func (h *Handler) notifyTerminalProcsChanged() {
	select {
	case h.terminalProcsWake <- struct{}{}:
	default:
	}
}

// SetWorkDir sets the working directory for git commands (used in tests) and
// reloads h.cfg from that directory's opencode.json. Without the reload, a
// server booted from a different cwd than the project it ends up serving
// (desktop shell, web server launched via a wrapper) would keep using
// provider overrides (API keys, base URLs) from the wrong project, or none at
// all — see internal/desktop/boot.go, which calls this before Serve starts.
func (h *Handler) SetWorkDir(dir string) {
	h.workDir = dir
	config.SetWorkDir(dir)

	cfg, err := config.Load()
	if err != nil {
		log.Printf("handler: reload config for workdir %q: %v", dir, err)
		return
	}
	agent.ApplyAgentConfig(cfg)
	pluginMCP := plugins.MergeSharedMCPServers(cfg, dir)

	mcpCache := newMCPCache()
	mcpCache.warm(cfg)

	h.applyLoadedConfig(cfg, pluginMCP, mcpCache)
}

// RCBridge returns the bridge to a TUI session, or nil if the handler is
// running headless. Used by the TUI status endpoints to read the live
// snapshot the TUI pushes via the bridge.
func (h *Handler) RCBridge() *RCBridge {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rc
}

// subscribeHeadless registers a new channel for live SSE events in headless
// mode and returns it. The caller must call unsubscribeHeadless when done.
func (h *Handler) subscribeHeadless() chan SSEEvent {
	ch := make(chan SSEEvent, 256)
	h.headlessMu.Lock()
	if h.headlessSubs == nil {
		h.headlessSubs = make(map[chan SSEEvent]struct{})
	}
	h.headlessSubs[ch] = struct{}{}
	h.headlessMu.Unlock()
	return ch
}

// unsubscribeHeadless removes a previously registered subscriber channel.
func (h *Handler) unsubscribeHeadless(ch chan SSEEvent) {
	h.headlessMu.Lock()
	delete(h.headlessSubs, ch)
	h.headlessMu.Unlock()
}

// broadcastEvent delivers a live event to all subscribers. In headless mode
// it goes to headlessSubs; when an RC bridge is active it goes through the
// bridge instead (which the TUI uses to push events). Sends are non-blocking:
// a slow consumer drops the event rather than stalling the caller.
//
// Every headless event is also published on the unified event bus (Part 02) —
// the single multiplexed stream /api/events carries the same payloads the
// legacy mirror did, tagged with the session's owning project. The legacy
// headlessSubs fan-out stays until Part 06 deletes the old endpoints.
func (h *Handler) broadcastEvent(ev SSEEvent) {
	// When an RC bridge is active, the TUI pushes events through the bridge.
	// Our local streaming callbacks should not also push directly — the TUI
	// already handles broadcasting. Only broadcast locally in headless mode.
	h.headlessMu.Lock()
	defer h.headlessMu.Unlock()
	for ch := range h.headlessSubs {
		select {
		case ch <- ev:
		default:
		}
	}
	// Publish to the unified bus too. Session-scoped events carry the
	// session's project root from the registry (cheap map lookup, no disk —
	// every turn runs on a registered session). Project/session stay empty for
	// process-global events like status. The session's reconcile watermark
	// (GET /api/sessions/:id/state last_seq) follows the bus sequence.
	project := ""
	if ev.SessionID != "" {
		if e := h.sessions.Lookup(ev.SessionID); e != nil {
			project = e.ProjectRoot
		}
	}
	h.bus.Publish(ev.Event, project, ev.SessionID, ev.Data)
	if ev.SessionID != "" {
		seq := h.bus.LastSeq()
		h.sessions.SetLastSeq(ev.SessionID, seq)
		// Buffer streaming frames for mid-turn reload replay (session_manager.go
		// appendLiveFrame) — a no-op for any event type outside liveFrameEvents
		// or a session with no active turn.
		h.sessions.appendLiveFrame(ev.SessionID, ev.Event, ev.Data, seq)
	}
}

// wireHeadlessAgentCallbacks installs the OnDelta/OnMessage hooks that stream
// live agent activity to the SSE mirror subscribers in headless mode. Shared by
// the chat, send-message, and question-answer handlers so all three broadcast
// identically. When a `question` tool prompt pauses the turn, the OnMessage tool
// branch also emits a `question` frame so a connected browser can render the
// prompt. The per-call `user_message` broadcast stays at each call site — a
// question-answer re-Step has no user message to echo. Likewise, when a tool
// call pauses on a PERMISSION_ASK sentinel (no OnPermissionAsk callback is wired
// in headless mode), the tool branch emits a `permission` frame so a connected
// browser can render the approve/deny dialog.
func (h *Handler) wireHeadlessAgentCallbacks(sessionID string, ag *agent.Agent) {
	if ag == nil {
		return
	}
	// Map OnDelta kinds to SSE event names matching the TUI RC bridge pattern:
	// "reasoning" → "thinking", "text" → "text".
	ag.OnDelta = func(kind, text string) {
		event := kind
		if kind == "reasoning" {
			event = "thinking"
		}
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     event,
			Data:      TextDelta{Delta: text},
		})
	}
	// Stream incremental tool output (e.g. live bash stdout/stderr) so a long
	// command shows progress instead of a bubble stuck on "running…".
	//
	// Unlike the TUI — which backpressures its single in-process consumer
	// rather than lose transcript text — this must never block: the producer is
	// the tool's own output pump, and a slow or vanished browser must not be
	// able to stall a running command. Chunks are coalesced, capped per call,
	// and dropped on bus backpressure; the authoritative content still arrives
	// via tool_result.
	ag.OnToolOutput = func(toolCallID, chunk string) {
		payload, flush := h.toolOutput.add(sessionID+"\x00"+toolCallID, chunk, time.Now())
		if !flush {
			return
		}
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "tool_output",
			Data:      ToolOutputEvent{CallID: toolCallID, Chunk: payload},
		})
	}
	ag.OnPermissionCheck = func(toolName, modelLabel string, active bool) {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "permission_check",
			Data:      PermissionCheckEvent{Tool: toolName, Model: modelLabel, Active: active},
		})
	}
	ag.OnAdvisorCheckpoint = func(kind string, running bool) {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "advisor_checkpoint",
			Data:      AdvisorCheckpointEvent{Kind: kind, Active: running},
		})
	}
	// Claude Code tool calls run in the CLI, so they reach the client only through
	// this live hook; the transcript carries them as a display notice.
	ag.OnExternalTool = func(ev agent.ExternalToolEvent) {
		if ev.Done {
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "tool_result",
				Data:      ToolResultEvent{Tool: ev.Tool, CallID: ev.CallID, Output: ev.Output},
			})
			return
		}
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "tool_start",
			Data:      ToolStartEvent{Tool: ev.Tool, CallID: ev.CallID, Command: ev.Args},
		})
	}
	// Discovery notices: the TUI renders these as transient "~ Discovered: …" /
	// "~ Indexing: …" transcript lines (see appendDiscoveryNotice in
	// internal/tui/model.go). The headless web had no equivalent surface, so
	// mirror them onto the bus with the same payload shape as the token deltas
	// (TextDelta). OnDiscovery fires when turn ranking attaches new
	// skills/MCP/docs; OnMDIndexing fires while a project doc's summary is being
	// generated. Both are cosmetic/transient — a dropped frame is harmless.
	ag.OnDiscovery = func(names string) {
		if names == "" {
			return
		}
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "discovery",
			Data:      TextDelta{Delta: names},
		})
	}
	ag.OnMDIndexing = func(rel string) {
		h.broadcastEvent(SSEEvent{
			SessionID: sessionID,
			Event:     "md_indexing",
			Data:      TextDelta{Delta: rel},
		})
	}
	ag.OnMessage = func(m agent.Message) {
		if m.Role == "user" {
			// A message injected mid-turn from the session's live queue (see
			// tryEnqueueInjection) — the normal user_message broadcast in
			// runTurn only covers the turn's own opening message, so an
			// injected one needs its own frame to show up in a connected
			// browser as soon as the agent picks it up.
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "user_message",
				Data:      map[string]string{"content": m.Content},
			})
			return
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			for _, tc := range m.ToolCalls {
				h.broadcastEvent(SSEEvent{
					SessionID: sessionID,
					Event:     "tool_start",
					Data: ToolStartEvent{
						Tool:    tc.Function.Name,
						CallID:  tc.ID,
						Command: tc.Function.Arguments,
					},
				})
			}
		}
		// Suggested responses: the follow-up options the agent proposed at the
		// end of its reply. The agent already stripped the raw block from the
		// message content (see agent.ExtractSuggestions), so this carries the
		// parsed options only. Published only when there ARE options: an empty
		// list would clear the row the client is already showing.
		if m.Role == "assistant" && len(m.Suggestions) > 0 {
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "suggestions",
				Data:      SuggestionsEvent{Suggestions: m.Suggestions},
			})
		}
		if m.Role == "tool" {
			// Flush whatever the call buffered below the thresholds and release
			// its state, so a short command's tail is not stranded and no
			// per-call buffer outlives the call.
			if tail, ok := h.toolOutput.finish(sessionID + "\x00" + m.ToolID); ok {
				h.broadcastEvent(SSEEvent{
					SessionID: sessionID,
					Event:     "tool_output",
					Data:      ToolOutputEvent{CallID: m.ToolID, Chunk: tail},
				})
			}
			h.broadcastEvent(SSEEvent{
				SessionID: sessionID,
				Event:     "tool_result",
				Data:      ToolResultEvent{Tool: "tool", CallID: m.ToolID, Output: m.Content, DurationMs: m.ToolDurationMs, MCPApp: m.MCPApp},
			})
			if ev, ok := parseAskEvent(m.ToolID, m.Content); ok {
				h.broadcastEvent(SSEEvent{
					SessionID: sessionID,
					Event:     "question",
					Data:      ev,
				})
			}
			if req, ok := parsePermissionAsk(m.Content); ok {
				h.broadcastEvent(SSEEvent{
					SessionID: sessionID,
					Event:     "permission",
					Data:      newPermissionEvent(m.ToolID, req, ag.Permissions()),
				})
			}
		}
	}
}

// publishTodoUpdated reads the session's todo plan off disk and publishes it as
// a todo_updated event. Called from the tool.OnTodoWritten hook after every
// successful plan write, so the file is the post-write state and no separate
// revision tracking is needed.
func (h *Handler) publishTodoUpdated(sessionID string) {
	entry, ok := h.sessions.SnapshotEntry(sessionID)
	if !ok || entry.ProjectRoot == "" {
		// The session left the registry (it can be released between the tool
		// result and this callback) or was never bound, so there is no project
		// root to resolve the plan against. Skipping is correct: the plan is
		// still on disk, and the dashboard's next fetch reads it directly.
		return
	}
	ev, found, err := readTodoUpdatedEvent(entry.ProjectRoot, sessionID)
	if err != nil {
		// A corrupt plan must not fail the turn, but it must be reported —
		// a silently missing event is indistinguishable on the dashboard from
		// "this session has no plan", which hides a real defect.
		log.Printf("serve: read todo plan for %s in %s: %v", sessionID, entry.ProjectRoot, err)
		return
	}
	if !found {
		return
	}
	h.publishBusEvent("todo_updated", sessionID, ev)
}

// readTodoUpdatedEvent builds the todo_updated payload from the plan on disk.
// The SSE publisher and GET /api/sessions/{id}/todo both call it so the two
// shapes cannot drift. found is false when the session has no plan.
func readTodoUpdatedEvent(projectRoot, sessionID string) (TodoUpdatedEvent, bool, error) {
	sum, found, err := tool.ReadTodoSummary(projectRoot, sessionID)
	if err != nil || !found {
		return TodoUpdatedEvent{}, false, err
	}
	return TodoUpdatedEvent{
		SessionID: sessionID,
		Revision:  sum.Revision,
		Done:      sum.Done,
		Total:     sum.Total,
		Current:   sum.Current,
		Items:     pulseTodoItems(sum),
	}, true, nil
}

// validatePinnedMCPServers rejects pinned MCP server names that cannot be
// honoured: an empty name, a duplicate, or a name not configured under the MCP
// map. It runs before a session is created so a rejected request leaves no
// session behind.
func (h *Handler) validatePinnedMCPServers(names []string) (int, error) {
	if len(names) == 0 {
		return 0, nil
	}
	h.mu.Lock()
	cfg := h.cfg
	h.mu.Unlock()
	if cfg == nil {
		return http.StatusInternalServerError, fmt.Errorf("config not loaded")
	}
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if name == "" {
			return http.StatusBadRequest, fmt.Errorf("pinned MCP server name is empty")
		}
		if seen[name] {
			return http.StatusBadRequest, fmt.Errorf("pinned MCP server %q is listed more than once", name)
		}
		seen[name] = true
		if _, ok := cfg.MCP[name]; !ok {
			return http.StatusBadRequest, fmt.Errorf("pinned MCP server %q is not configured", name)
		}
	}
	return 0, nil
}

func (h *Handler) HandleChat(w http.ResponseWriter, r *http.Request) {
	var req ChatRequest
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, http.StatusBadRequest, "content is required")
		return
	}

	windowID := req.WindowID
	if windowID == "" {
		windowID = r.Header.Get("X-Window-Id")
	}
	if windowID == "" {
		windowID = r.URL.Query().Get("windowId")
	}
	if windowID == "" {
		windowID = r.URL.Query().Get("window_id")
	}
	// Normalize windowID: trim spaces, allow empty = no binding
	if windowID != "" {
		windowID = strings.TrimSpace(windowID)
	}
	// A proxied remote request carries the originating desktop window's active
	// profile; apply it so buildAgentSession uses the same profile/keys the
	// user selected locally (the remote has no window-state.json).
	h.applyProxiedActiveProfile(r, windowID)

	model := req.Model
	if model == "" {
		model = h.effectiveSessionModel(req.SessionID)
	}

	sid := req.SessionID
	projectRoot := req.ProjectPath
	if projectRoot == "" {
		projectRoot = h.workDir
	}
	// Expand ~ in project paths so ~/x resolves to the server's own home.
	// Only a local project is expanded: a path registered as a remote project
	// on this server is stored verbatim and is expanded by the host that owns
	// $HOME (remote chat traffic is proxied there and never reaches this
	// handler). Expanding it here would rebind the turn to the wrong machine's
	// directory of the same name.
	if h.projectHostFor(projectRoot) == "" {
		expanded, err := projects.ExpandHome(projectRoot)
		if err != nil {
			log.Printf("chat: expand project path %q: %v", projectRoot, err)
			writeError(w, http.StatusBadRequest, fmt.Sprintf("expand project path: %v", err))
			return
		}
		projectRoot = expanded
	}

	// A session must be bound to a real project root. An empty root would make
	// the agent fall back to the server process's cwd (for the desktop app,
	// typically $HOME), and markdown discovery would then sweep the whole home
	// directory — blocking the first turn for minutes. Fail fast instead.
	if projectRoot == "" {
		writeError(w, http.StatusBadRequest, "project_path is required (no server workdir to fall back to)")
		return
	}

	createdSession := false
	var entry *sessionEntry
	if sid != "" {
		// Bind the session to its project root. An explicit project_path that
		// disagrees with the session's bound project is rejected (409): a
		// resident agent stays built for the old project while persistence
		// would move to the new one, so the next turn could execute in
		// project A but save into project B. An empty project_path keeps
		// the bound root (or the default root for unknown sessions).
		if req.ProjectPath != "" {
			snap, verr := h.sessions.BindNewOrVerify(sid, projectRoot, windowID)
			if verr != nil {
				writeError(w, http.StatusConflict, verr.Error())
				return
			}
			entry = h.sessions.Lookup(sid)
			if entry == nil {
				// Evicted between verify and lookup; re-register to the
				// verified snapshot root and continue.
				entry = h.sessions.RegisterWithWindow(sid, snap.ProjectRoot, windowID)
			}
		} else if entry = h.sessions.Lookup(sid); entry != nil {
			if windowID != "" {
				h.sessions.SetWindowID(sid, windowID)
				entry = h.sessions.Lookup(sid)
			}
		} else {
			var rerr error
			entry, rerr = h.sessions.Resolve(sid)
			if rerr != nil {
				// Session exists in no registered project. Today this
				// call site is lenient (a missing session silently starts
				// with empty history); preserve that by binding to the
				// default root and continuing.
				entry = h.sessions.RegisterWithWindow(sid, projectRoot, windowID)
			} else if windowID != "" {
				h.sessions.SetWindowID(sid, windowID)
				entry = h.sessions.Lookup(sid)
			}
		}
		// Resolve is read-only, so a Claude Code transcript is cloned here, on
		// the chat open, in the project the session is bound to.
		if err := session.OpenClaudeCloneForDir(entry.ProjectRoot, sid); err != nil {
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("open session: %v", err))
			return
		}
	} else {
		// A model is only required to create a new session.
		if model == "" {
			writeError(w, http.StatusBadRequest, "no model configured")
			return
		}
		if status, err := h.validatePinnedMCPServers(req.PinnedMCPServers); err != nil {
			writeError(w, status, err.Error())
			return
		}
		// Validated before the session is registered, so a rejected folder
		// leaves no half-created session behind. Honoured only on creation.
		activeCwd, cwdErr := validateActiveCwd(projectRoot, req.ActiveCwd)
		if cwdErr != nil {
			writeError(w, http.StatusBadRequest, cwdErr.Error())
			return
		}
		// Decided before the session is registered, so a failed read leaves no
		// half-created session behind.
		upstashBrowser, ubErr := upstashBrowserAtCreation()
		if ubErr != nil {
			writeError(w, http.StatusInternalServerError, ubErr.Error())
			return
		}
		sid = session.NewSessionID()
		createdSession = true
		entry = h.sessions.RegisterWithWindow(sid, projectRoot, windowID)
		if activeCwd != "" {
			h.sessions.SetActiveCwd(sid, activeCwd)
			entry = h.sessions.Lookup(sid)
		}
		// Persist the model and/or permission mode as this session's overrides at
		// creation time (before any turn), so a "new chat with model X / yolo"
		// pick survives resume/restart instead of silently falling back to the
		// global defaults. Later saves pass nil metadata and the sqlite append
		// preserves this row.
		//
		// The model is pinned even when the request did not name one: `model` is
		// then the process-wide default in effect at creation, and every chat
		// must keep the model it started on. Without the pin the chat followed
		// the config default forever, so picking a new model (for a later chat)
		// retroactively changed every existing chat — the "switch chat and it
		// uses the last switched model" report.
		meta := map[string]any{}
		meta["model"] = model
		if activeCwd != "" {
			meta[activeCwdMetadataKey] = activeCwd
		}
		if req.PermissionMode != "" {
			if mode, ok := normalizePermissionMode(req.PermissionMode); ok {
				meta[permissionModeMetadataKey] = string(mode)
			}
		}
		if len(req.PinnedMCPServers) > 0 {
			meta[pinnedMCPServersMetadataKey] = req.PinnedMCPServers
		}
		// Only this creation branch sets the upstash_browser flag. A session created
		// with a preset id (the sid != "" branch above) or by any other registration
		// path never gets the upstash backend, even when Upstash Box accounts exist:
		// the flag is decided here, once, and a session without it keeps the
		// local-only browser.
		if upstashBrowser {
			meta[upstashBrowserMetadataKey] = true
		}
		if err := h.saveSession(sid, "", nil, meta); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	if !createdSession {
		// A chat created before every session was pinned has no override: freeze
		// the model this turn actually runs (recovered from the usage ledger when
		// possible) so it stops tracking the process-wide default.
		h.pinSessionModel(sid, model)
	}

	opts := turnOptions{sessionStarted: createdSession, requestID: req.RequestID}

	// Async (web/desktop): persist-then-202 — the user message is written to
	// the session's on-disk transcript before the 202 returns, and the agent
	// bootstrap (if needed) runs on a per-session goroutine with observable
	// stage events. A bootstrap failure after 202 never loses the message.
	if req.Async {
		if createdSession {
			// The session_started marker survives a bootstrap failure: the
			// first turn that actually runs emits the frame correlated back
			// to the tab that created the session.
			h.sessions.SetSessionStart(sid, req.RequestID)
		}
		job, err := h.dispatchTurn(sid, model, req.Content, opts)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		select {
		case <-job.persistAck:
			if job.err != nil {
				writeError(w, http.StatusInternalServerError, job.err.Error())
				return
			}
		case <-r.Context().Done():
			return
		}
		writeJSON(w, http.StatusAccepted, ChatResponse{
			SessionID: sid,
			Model:     model,
		})
		return
	}

	// Sync (scheduler, Telegram, external API clients): build inline and wait
	// for the result.
	as := h.lookupAgentSession(sid)
	if as == nil {
		var messages []agent.Message
		if req.SessionID != "" && entry != nil {
			if s, err := session.LoadForDir(entry.ProjectRoot, req.SessionID); err == nil {
				messages = s.Messages
			}
		}
		// Built with no handler lock held — see agent_session.go.
		var err error
		var stage string
		as, stage, err = h.ensureAgentSession(sid, model, messages, entry.ProjectRoot)
		if err != nil {
			h.publishTurnError(sid, err, stage)
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		// Existing session on the sync path: reconcile a model/profile change
		// before stepping. HandleSendMessage does this for async web turns;
		// this covers the non-async existing-session path which previously
		// skipped reconcile entirely and kept the stale model.
		if reb, err := h.reconcileProfileAgent(sid, as, model); err != nil {
			h.publishTurnError(sid, err, "profile")
			writeError(w, http.StatusInternalServerError, fmt.Sprintf("agent error: %v", err))
			return
		} else {
			as = reb
		}
	}

	content, err := h.runSyncTurn(sid, as, req.Content, opts)
	// A close that arrived while this synchronous turn was running could not
	// release the agent mid-turn; drain the close-pending marker now that the
	// turn has unwound (runTurn set turnActive=false before returning).
	h.drainPendingClose(sid)
	if errors.Is(err, ErrPermissionPending) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("agent error: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, ChatResponse{
		Content:   content,
		SessionID: sid,
		Model:     as.model,
	})
}

func (h *Handler) HandleListSessions(w http.ResponseWriter, r *http.Request) {
	limit := 0 // 0 means return all
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}

	refs, total, err := session.ListRefsPaginatedWithClaudeForDir(h.workDir, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("failed to list sessions: %v", err))
		return
	}

	result := make([]SessionInfo, 0, len(refs))
	for _, ref := range refs {
		result = append(result, SessionInfo{
			ID:        ref.ID,
			Title:     ref.Title,
			CreatedAt: ref.CreatedAt.Format(time.RFC3339),
			UpdatedAt: ref.UpdatedAt.Format(time.RFC3339),
		})
	}

	writeJSON(w, http.StatusOK, SessionListResponse{Sessions: result, Total: total})
}

func (h *Handler) HandleGetSession(w http.ResponseWriter, r *http.Request, id string) {
	h.mu.Lock()
	rc := h.rc
	h.mu.Unlock()

	// Parse optional pagination params: limit (max messages from end) and
	// offset (skip this many from the end, for loading older messages).
	limit := 0 // 0 means return all
	offset := 0
	if v := r.URL.Query().Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			limit = n
		}
	}
	if v := r.URL.Query().Get("offset"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			offset = n
		}
	}

	paginate := func(all []agent.Message) []agent.Message {
		total := len(all)
		if limit == 0 || limit >= total-offset {
			// Return everything up to the offset point.
			end := total - offset
			if end < 0 {
				end = 0
			}
			return all[:end]
		}
		start := total - offset - limit
		if start < 0 {
			start = 0
		}
		return all[start : total-offset]
	}

	// If this is the RC session, return in-memory messages from the bridge.
	if rc != nil && rc.SessionID == id {
		all := rc.GetMessages()
		msgs := paginate(all)
		writeJSON(w, http.StatusOK, SessionDetail{
			SessionInfo: SessionInfo{
				ID:        rc.SessionID,
				Title:     "",
				CreatedAt: time.Now().Format(time.RFC3339),
				UpdatedAt: time.Now().Format(time.RFC3339),
			},
			Messages: msgs,
			Total:    len(all),
		})
		return
	}

	// Resolve the session's owning project through the registry so sessions
	// from any registered project load, not just the server's own workdir.
	entry, err := h.sessions.Resolve(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	// Resolve canonicalizes a "claude:<id>" to its on-disk "claude-<id>". Read
	// the file under that canonical id, but echo the id the client asked for:
	// the web client keys its tab, prefetch and revision baseline on the id it
	// requested, so a canonical echo would update the wrong entry.
	storedID := entry.SessionID

	// Resolve is read-only; this GET is an open, so clone a Claude Code
	// transcript into the owning project before the load.
	if err := session.OpenClaudeCloneForDir(entry.ProjectRoot, storedID); err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("open session: %v", err))
		return
	}

	msgs, total, err := session.PaginatedLoad(entry.ProjectRoot, storedID, limit, offset)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	s, _ := session.LoadForDir(entry.ProjectRoot, storedID)
	// s may be nil if file vanished between PaginatedLoad and LoadForDir; fall back to msgs metadata.
	title := ""
	created := time.Now()
	updated := time.Now()
	if s != nil {
		title = s.Title
		created = s.CreatedAt
		updated = s.UpdatedAt
	}
	// Cross-process change signal: the client records this token against the
	// transcript it just fetched, so a later out-of-process write is detected
	// by comparing it with the revision reported by /state.
	// Computed only for a stored session — a bridged/in-memory session has no
	// file to watch and reports nothing (mirrors HandleSessionState).
	revision := ""
	if entry.ProjectRoot != "" {
		if rev, rerr := session.StoredRevisionForDir(entry.ProjectRoot, storedID); rerr != nil {
			log.Printf("serve: session %s revision: %v", storedID, rerr)
		} else {
			revision = rev
		}
	}
	writeJSON(w, http.StatusOK, SessionDetail{
		SessionInfo: SessionInfo{
			ID:        id,
			Title:     title,
			CreatedAt: created.Format(time.RFC3339),
			UpdatedAt: updated.Format(time.RFC3339),
		},
		Messages: msgs,
		Total:    total,
		Revision: revision,
	})
}

func (h *Handler) HandleSendMessage(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		Content     string `json:"content"`
		WindowID    string `json:"windowId,omitempty"`
		RewindToken string `json:"rewindToken,omitempty"`
		// Async: see ChatRequest.Async.
		Async bool `json:"async,omitempty"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Content == "" {
		writeError(w, http.StatusBadRequest, "content is required")
		return
	}

	// Part 06: uniform send path. Resolve the session first, then route by
	// its registry entry — no more "any message goes to the TUI when a
	// bridge is attached" global forwarding. A bridged TUI session (id ==
	// the bridge's session) is forwarded through the bridge; every other
	// session runs on the server's own agent.
	entry, err := h.sessions.Resolve(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	// Per-window profile binding: capture windowId from body/header/query for
	// later turns (buildAgentSession uses entry.WindowID).
	windowID := req.WindowID
	if windowID == "" {
		windowID = r.Header.Get("X-Window-Id")
	}
	if windowID == "" {
		windowID = r.URL.Query().Get("windowId")
	}
	if windowID != "" {
		windowID = strings.TrimSpace(windowID)
		if windowID != "" {
			h.sessions.SetWindowID(id, windowID)
			entry = h.sessions.Lookup(id)
		}
	}
	// A proxied remote request carries the originating desktop window's active
	// profile; apply it before the reconcile below rebuilds the resident agent
	// so this turn (and later ones) use the desktop's selected profile.
	h.applyProxiedActiveProfile(r, windowID)

	// A tokenized rewind is a separate durable transaction, not a normal send.
	// Branch before resident-agent lookup, profile reconciliation, or mid-turn
	// injection so no rewind error can fall back to the ordinary append path.
	if req.RewindToken != "" {
		if !validPendingRewindToken(req.RewindToken) {
			writeError(w, http.StatusBadRequest, "invalid pending rewind token")
			return
		}
		if !req.Async {
			writeError(w, http.StatusBadRequest, "rewindToken requires async send")
			return
		}
		if rc := h.RCBridge(); rc != nil && id == rc.SessionID {
			// The TUI owns the in-memory transcript for a bridged session, so it
			// commits the same durable transaction before it renders or starts the
			// turn. Wait for its ack so an invalid/expired token never looks
			// accepted and never falls back to a normal append.
			ack := make(chan error, 1)
			select {
			case rc.RcCh <- RCRequest{Content: req.Content, RewindToken: req.RewindToken, AckCh: ack, ResultCh: make(chan RCResult, 1)}:
			default:
				writeError(w, http.StatusServiceUnavailable, "TUI is busy, try again")
				return
			}
			select {
			case err := <-ack:
				if err != nil {
					writePendingRewindError(w, "send", id, err)
					return
				}
			case <-time.After(10 * time.Second):
				writeError(w, http.StatusGatewayTimeout, "TUI did not commit the pending rewind in time")
				return
			case <-r.Context().Done():
				return
			}
			writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: id, Model: rc.ModelForDispatch()})
			return
		}
		model := h.effectiveSessionModel(id)
		h.pinSessionModel(id, model)
		job, err := h.dispatchTurnWithRewind(id, model, req.Content, turnOptions{}, req.RewindToken)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		select {
		case <-job.persistAck:
			if job.err != nil {
				writePendingRewindError(w, "send", id, job.err)
				return
			}
		case <-r.Context().Done():
			return
		}
		// `model` is the value handed to the queued rewind job and therefore
		// the model the backend will reconcile/use. Do not replace it with a
		// stale resident agent model here: the 202 must identify the dispatch
		// the client just accepted, not whichever model that agent held before
		// the rewind rebuild.
		writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: id, Model: model})
		return
	}

	if rc := h.RCBridge(); rc != nil && id == rc.SessionID {
		if req.Async {
			// Acknowledge immediately; the TUI streams the turn to the mirror
			// via its own broadcast channel (the bridge re-broadcasts to the
			// unified bus, Part 06).
			select {
			case rc.RcCh <- RCRequest{Content: req.Content, ResultCh: make(chan RCResult, 1)}:
			default:
				writeError(w, http.StatusServiceUnavailable, "TUI is busy, try again")
				return
			}
			writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: id, Model: rc.ModelForDispatch()})
			return
		}

		resultCh := make(chan RCResult, 1)
		select {
		case rc.RcCh <- RCRequest{Content: req.Content, ResultCh: resultCh}:
		case <-time.After(5 * time.Second):
			writeError(w, http.StatusServiceUnavailable, "TUI is busy, try again")
			return
		}

		select {
		case result := <-resultCh:
			if result.Error != nil {
				writeError(w, http.StatusInternalServerError, fmt.Sprintf("agent error: %v", result.Error))
				return
			}
			var content strings.Builder
			for _, m := range result.Messages {
				if m.Role == "assistant" && m.Content != "" {
					content.WriteString(m.Content)
				}
			}
			writeJSON(w, http.StatusOK, ChatResponse{
				Content:   content.String(),
				SessionID: id,
				Model:     rc.ModelForDispatch(),
			})
		case <-time.After(5 * time.Minute):
			writeError(w, http.StatusGatewayTimeout, "agent response timed out")
		}
		return
	}

	as := h.lookupAgentSession(id)
	if as == nil {
		s, err := session.LoadForDir(entry.ProjectRoot, id)
		if err != nil {
			writeError(w, http.StatusNotFound, "session not found")
			return
		}

		model := h.effectiveSessionModel(id)
		if model == "" {
			writeError(w, http.StatusBadRequest, "no model configured")
			return
		}

		// Built with no handler lock held — see agent_session.go.
		var stage string
		as, stage, err = h.ensureAgentSession(id, model, s.Messages, entry.ProjectRoot)
		if err != nil {
			h.publishTurnError(id, err, stage)
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	// A profile switch takes effect on the next turn: if the window's active
	// A profile or model switch takes effect on the next turn: if the
	// window's active profile or the configured model changed since this
	// agent was built, rebuild it before the next turn.
	desiredModel := h.effectiveSessionModel(id)
	// Freeze a legacy chat's model on its first turn (see pinSessionModel).
	h.pinSessionModel(id, desiredModel)
	if reb, err := h.reconcileProfileAgent(id, as, desiredModel); err != nil {
		h.publishTurnError(id, err, "profile")
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("agent error: %v", err))
		return
	} else {
		as = reb
	}

	// A pulse write never queues: it neither slots into a running turn nor
	// starts a turn behind one. Its refusal is decided in dispatchTurn, under
	// the lock that registers the turn.
	pulse := isPulseOrigin(r)
	if pulse && !req.Async {
		writeError(w, http.StatusBadRequest, "pulse writes must be async")
		return
	}

	// A turn already running on this session slots the message into the live
	// Step loop at the next tool-call boundary instead of waiting for the
	// whole turn to finish and queuing a brand new one behind it.
	if !pulse {
		// A mid-turn send never reaches dispatchTurn, so resume a peer pause here.
		h.humanSendResumes(id, req.Content)
	}
	if !pulse && h.tryEnqueueInjection(id, req.Content) {
		writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: id, Model: as.model})
		return
	}

	// Async: persist-then-202 — the message is durable on disk before the 202
	// returns; bootstrap (if needed) and the turn run on a per-session
	// goroutine with events streamed over the unified bus.
	if req.Async {
		if pulse && h.sessions.IsTurnActive(id) {
			// Synchronous turns are counted in turnInFlight (runSyncTurn), so
			// dispatch refuses them under its lock. This read also refuses a turn
			// that was started without that count, and it is not the guarantee.
			writeError(w, http.StatusConflict, errTurnInFlight.Error())
			return
		}
		job, err := h.dispatchTurn(id, desiredModel, req.Content, turnOptions{refuseIfBusy: pulse})
		if errors.Is(err, errTurnInFlight) {
			writeError(w, http.StatusConflict, err.Error())
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		select {
		case <-job.persistAck:
			if job.err != nil {
				writeError(w, http.StatusInternalServerError, job.err.Error())
				return
			}
		case <-r.Context().Done():
			return
		}
		writeJSON(w, http.StatusAccepted, ChatResponse{SessionID: id, Model: as.model})
		return
	}

	content, err := h.runSyncTurn(id, as, req.Content, turnOptions{})
	// A close that arrived while this synchronous turn was running could not
	// release the agent mid-turn; drain the close-pending marker now that the
	// turn has unwound (runTurn set turnActive=false before returning).
	h.drainPendingClose(id)
	if errors.Is(err, ErrPermissionPending) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("agent error: %v", err))
		return
	}

	writeJSON(w, http.StatusOK, ChatResponse{
		Content:   content,
		SessionID: id,
		Model:     as.model,
	})
}

func (h *Handler) HandleListModels(w http.ResponseWriter, r *http.Request) {
	// Mark the currently configured model as active.
	currentModel := ""
	if h.cfg != nil {
		currentModel = h.cfg.Model
	}

	// Query params for direct model list retrieval (used by opencode-compatible clients
	// and for provider-specific live refresh):
	//   ?provider=groq   — filter to a single provider (provider/model ids)
	//   ?refresh=true    — force live fetch from provider APIs (may block on network)
	providerFilter := strings.TrimSpace(r.URL.Query().Get("provider"))
	refreshParam := strings.TrimSpace(r.URL.Query().Get("refresh"))
	refresh := refreshParam == "1" || strings.EqualFold(refreshParam, "true")
	// configured=true trims the registry to providers this server actually has
	// credentials/config for (see configuredProviderIDs). Opt-in so direct API
	// consumers can still enumerate the full registry.
	configuredParam := strings.TrimSpace(r.URL.Query().Get("configured"))
	configuredOnly := configuredParam == "1" || strings.EqualFold(configuredParam, "true")

	// Mirror the TUI model picker ordering (openModelPicker in
	// internal/tui/picker.go): Recently Used first, then ★ Favorites, then the
	// remaining registry models grouped alphabetically by provider/model.
	// Favorites / recents that are not in the registry are still listed, just
	// like the TUI shows them regardless of registry membership.
	favorites := config.LoadFavorites()
	recents := config.LoadRecentModels()
	var registry []string
	var favSet map[string]bool
	// Provider-filtered retrieval: return only that provider's models (with live refresh
	// when requested). This is the direct API for clients that need a provider's live
	// model list (e.g. GET /api/models?provider=groq&refresh=true).
	if providerFilter != "" {
		if providerFilter == "claude-code" {
			registry = agent.ClaudeCodeMainModelIDs()
		} else if providerFilter == "antigravity" {
			registry = agent.AntigravityMainModelIDs()
		} else if refresh {
			registry = agent.ProviderModels(providerFilter)
		} else {
			registry = agent.ProviderModelsCached(providerFilter)
			if len(registry) == 0 {
				registry = agent.ProviderModels(providerFilter)
			}
		}
		sort.Strings(registry)
		favorites = nil
		favSet = make(map[string]bool)
		// Return filtered list directly without global favorites ordering.
		modelsFiltered := make([]ModelInfo, 0, len(registry))
		seen := make(map[string]bool, len(registry))
		for _, id := range registry {
			if seen[id] {
				continue
			}
			seen[id] = true
			provider, modelName, ok := splitModelID(id)
			if !ok {
				provider = providerFilter
				modelName = id
			}
			modelsFiltered = append(modelsFiltered, ModelInfo{
				Name:        id,
				Model:       modelName,
				Provider:    provider,
				Active:      id == currentModel,
				DisplayName: agent.ModelDisplayName(id),
			})
		}
		if len(modelsFiltered) == 0 && h.cfg != nil {
			for name := range h.cfg.Provider {
				if name == providerFilter {
					modelsFiltered = append(modelsFiltered, ModelInfo{
						Name:     name,
						Model:    name,
						Provider: name,
					})
				}
			}
		}
		h.annotateModelFlags(h.workDir, modelsFiltered)
		writeJSON(w, http.StatusOK, modelsFiltered)
		return
	}
	if refresh {
		registry = agent.AllProviderModels()
	} else {
		registry = agent.AllProviderModelsCached()
	}

	shown := make(map[string]bool)
	var ordered []string
	addModel := func(id string) {
		if id == "" || shown[id] {
			return
		}
		shown[id] = true
		ordered = append(ordered, id)
	}

	// 1. Recently used (in saved order), 2. Favorites (in saved order).
	recentSet := make(map[string]bool)
	for _, r := range recents {
		recentSet[r] = true
		addModel(r)
	}
	favSet = make(map[string]bool)
	for _, f := range favorites {
		favSet[f] = true
		addModel(f)
	}

	// The installed Claude Code CLI is an external harness, not a registry
	// provider. Offer its rows only when the binary resolves.
	for _, id := range agent.ClaudeCodeMainModelIDs() {
		addModel(id)
	}

	// The installed Gemini CLI is an external ACP harness. Offer its rows only
	// when the binary resolves.
	for _, id := range agent.AntigravityMainModelIDs() {
		addModel(id)
	}

	// 3. Remaining registry models, alphabetically by provider then model
	// (equivalent to sorting the "provider/model" ids). With configured=true,
	// providers without credentials/config are dropped here — recents and
	// favorites above are always kept so a user's own picks never vanish.
	var configured map[string]bool
	if configuredOnly {
		configured = h.configuredProviderIDs()
		// Keep the currently configured model visible even if its provider has
		// no resolvable credential, so the active row is never missing.
		if currentModel != "" {
			if p, _, ok := splitModelID(currentModel); ok {
				configured[p] = true
			}
		}
	}
	rest := make([]string, 0, len(registry))
	for _, id := range registry {
		if shown[id] {
			continue
		}
		if configuredOnly {
			provider := providerOfModelID(id)
			if !configured[provider] && !agent.KeyOptionalProvider(provider) {
				continue
			}
		}
		rest = append(rest, id)
	}
	sort.Strings(rest)
	for _, id := range rest {
		addModel(id)
	}

	models := make([]ModelInfo, 0, len(ordered))
	for _, id := range ordered {
		provider, modelName, ok := splitModelID(id)
		if !ok {
			provider = "other"
			modelName = id
		}
		models = append(models, ModelInfo{
			Name:        id,
			Model:       modelName,
			Provider:    provider,
			Active:      id == currentModel,
			DisplayName: agent.ModelDisplayName(id),
			// Raw membership flags: a model that is both favorite and recent is
			// placed in the Recently Used section by the consumer (the TUI's
			// dedupe), but Favorite stays true so the UI's favorite toggle
			// reflects IsFavorite, mirroring ctrl+f in the TUI.
			Recent:   recentSet[id],
			Favorite: favSet[id],
		})
	}

	// If registry is empty, fall back to configured model + provider keys.
	if len(models) == 0 && h.cfg != nil {
		if currentModel != "" {
			models = append(models, ModelInfo{
				Name:     currentModel,
				Model:    currentModel,
				Provider: "configured",
				Active:   true,
			})
		}
		for name := range h.cfg.Provider {
			models = append(models, ModelInfo{
				Name:     name,
				Model:    name,
				Provider: name,
			})
		}
	}

	h.annotateModelFlags(h.workDir, models)
	writeJSON(w, http.StatusOK, models)
}

// annotateModelFlags computes, for every listed model, whether an injectable
// model-specific custom prompt exists ({model}.OCODE.md via the root-anchored
// loader) and whether a force-injected Kaizen tuning directive is admitted for
// it in this project. Both checks are batched: the Kaizen stack is detected
// once and the *.OCODE.md search dirs are scanned once for the whole list, so
// annotating thousands of picker models does not perform a per-model directory
// scan. Root is the server's anchored workdir — never the process cwd (desktop
// boots with cwd "/").
func (h *Handler) annotateModelFlags(root string, models []ModelInfo) {
	if len(models) == 0 {
		return
	}
	ids := make([]string, 0, len(models))
	for _, m := range models {
		ids = append(ids, m.Name)
	}
	kaizen := skill.KaizenDigestAdmittedForModels(root, ids)
	promptKinds := agent.ModelContextKindsAt(root, ids)
	for i := range models {
		if kaizen[models[i].Name] {
			models[i].HasKaizen = true
		}
		if promptKinds[models[i].Name] != "" {
			models[i].HasModelPrompt = true
		}
	}
}
func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// splitModelID splits "provider/model" into provider and model parts.
func splitModelID(id string) (provider, model string, ok bool) {
	for i := 0; i < len(id); i++ {
		if id[i] == '/' {
			return id[:i], id[i+1:], true
		}
	}
	return "", "", false
}

// providerOfModelID returns the provider prefix of a "provider/model" id, or
// "other" for an id without a slash (matching the ModelInfo.Provider fallback).
func providerOfModelID(id string) string {
	if provider, _, ok := splitModelID(id); ok {
		return provider
	}
	return "other"
}

// configuredProviderIDs returns the provider ids this server can actually call:
// any stored credential or OAuth token, a set provider env var, an explicit
// config `provider` block, or a keyless local provider. Used by
// HandleListModels?configured=true to drop the hundreds of registry providers
// the user has no account with. It deliberately does NOT resolve/refresh OAuth
// tokens (see auth.Get/auth.List) so a list request never triggers a network
// refresh.
func (h *Handler) configuredProviderIDs() map[string]bool {
	out := make(map[string]bool)
	h.mu.Lock()
	cfg := h.cfg
	h.mu.Unlock()
	if cfg != nil {
		for id := range cfg.Provider {
			if id != "" {
				out[id] = true
			}
		}
	}
	// Every stored credential counts, including provider ids that are not in
	// the auth registry (custom/gateway providers such as xiaomi-token-plan-sgp).
	for id := range auth.List() {
		// Upstash Box keys share this store but are not LLM providers; listing
		// one here would add a phantom provider to the model picker.
		if id != "" && !auth.IsUpstashBoxCredentialID(id) {
			out[id] = true
		}
	}
	for _, p := range auth.Providers {
		// A set env var (from the curated auth registry) counts as configured.
		if p.EnvVar != "" && os.Getenv(p.EnvVar) != "" {
			out[p.ID] = true
			continue
		}
		// Keyless/local provider (lmstudio) — usable without credentials.
		if p.EnvVar == "" && p.OAuthFlow == "" {
			out[p.ID] = true
		}
	}
	// The agent package's provider table is the authoritative env-var source and
	// covers keyed providers absent from auth.Providers (mistral, 302ai,
	// xiaomi-token-plan-*, chutes-coding, z.ai, …). Without this a user whose key
	// is env-only (no stored credential) would lose those providers from the
	// configured picker.
	for id, env := range agent.ProviderEnvVars() {
		if env != "" && os.Getenv(env) != "" {
			out[id] = true
		}
	}
	return out
}

func (h *Handler) HandleCompactSession(w http.ResponseWriter, r *http.Request, id string) {
	as, err := h.getOrCreateAgentSession(id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	// Optional focus steering the summary (the TUI's `/compact [focus]`). A
	// body is optional so the existing no-focus callers are unaffected.
	var body struct {
		Focus string `json:"focus"`
	}
	if r.Body != nil {
		_ = readBodyJSON(r, &body)
	}

	// Compaction is an LLM call. It runs under the per-session lock only —
	// holding h.mu across it would freeze every other session's turn for its
	// whole duration.
	as.mu.Lock()
	// Guard against compaction on a retired session: if the agent has been
	// swapped out since this request started, drop the compact. Lock order:
	// as.mu -> h.mu (allowed).
	h.mu.Lock()
	if h.agents[agentKey(id)] != as {
		h.mu.Unlock()
		as.mu.Unlock()
		log.Printf("serve: manual compact for session %s dropped: agent was swapped", id)
		writeError(w, http.StatusConflict, "session agent was swapped; retry the compact")
		return
	}
	h.mu.Unlock()
	if !h.beginCompaction(id) {
		as.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "unable to track compaction state")
		return
	}
	finished := false
	finish := func(compactionErr string) {
		if finished {
			return
		}
		finished = true
		as.mu.Unlock()
		// compaction_done is critical and may wait briefly for a slow bus
		// subscriber, so never publish it while holding as.mu.
		h.finishCompaction(id, compactionErr)
	}
	// Keep the lifecycle balanced if a future early return or panic path is
	// added to this handler. The named cleanup does not swallow the panic.
	defer func() {
		if !finished {
			finish("compaction ended unexpectedly")
		}
	}()

	result, enabled := as.agent.CompactWithFocus(as.messages, body.Focus)
	if !enabled {
		finish("")
		writeError(w, http.StatusUnprocessableEntity, "compaction disabled in config")
		return
	}
	if !result.OK {
		if result.Err != nil {
			if errors.Is(result.Err, agent.ErrCompactionTimeout) {
				log.Printf("serve: compaction timed out for session %s: %v", id, result.Err)
				compactionErr := result.Err.Error()
				if r.Context().Err() != nil {
					// Client cancellation is not a summarization failure;
					// clear the shared indicator without an error banner.
					compactionErr = ""
				}
				finish(compactionErr)
				if r.Context().Err() != nil {
					return
				}
				writeError(w, http.StatusGatewayTimeout, "compaction timed out; transcript unchanged; retry the command")
				return
			}
			if r.Context().Err() != nil {
				log.Printf("serve: compaction request cancelled for session %s: %v", id, result.Err)
				finish("")
				return
			}
			if errors.Is(result.Err, agent.ErrCompactionCanceled) {
				// The user (the compaction bar's Cancel button, or Stop)
				// interrupted the pass. That is not a summarization failure:
				// clear the shared indicator with no error banner and report a
				// clean cancellation to the client. A bare provider
				// context.Canceled deliberately does NOT land here and stays a
				// 500 (see TestCompactSessionBareCancellationRemains500).
				log.Printf("serve: compaction cancelled for session %s", id)
				finish("")
				writeJSON(w, http.StatusOK, map[string]any{
					"cancelled":     true,
					"original_len":  result.OriginalLen,
					"compacted_len": len(as.messages),
				})
				return
			}
			log.Printf("serve: compaction failed for session %s: %v", id, result.Err)
			finish(result.Err.Error())
			writeError(w, http.StatusInternalServerError, result.Err.Error())
			return
		}
		finish("")
		writeError(w, http.StatusUnprocessableEntity, "nothing to compact")
		return
	}

	before := as.messages[:result.ReplaceFrom]
	after := as.messages[result.ReplaceTo:]
	compacted := make([]agent.Message, 0, len(before)+1+len(after))
	compacted = append(compacted, before...)
	compacted = append(compacted, result.Summary)
	compacted = append(compacted, after...)
	// Same as spliceCompactResultLocked: the kept tail still carries its
	// pre-compaction Usage, so clear it on these copies.
	for i := result.ReplaceFrom + 1; i < len(compacted); i++ {
		compacted[i].Usage = nil
	}
	orig := append([]agent.Message(nil), as.messages...)
	as.messages = compacted

	// Compaction SHRINKS the transcript, so it must persist through the
	// replace path. An ordinary save can never delete stored rows: with
	// replace=false, sqlitestore.go refuses a shorter snapshot with
	// ErrTranscriptConflict. Using it here left memory compacted while disk
	// stayed whole, so every later save conflicted and the session silently
	// lost turns (ses_2026-10-02-205400-f1e06e02). Same contract as
	// applyCompactResult, which already used replaceSession.
	if err := h.replaceSession(id, "", as.messages, nil); err != nil {
		// Disk write failed after memory was compacted: restore memory to
		// its pre-splice contents so the next turn's save does not see a
		// shorter in-memory transcript than disk and hit
		// ErrTranscriptConflict.
		log.Printf("serve: persisting compacted transcript for session %s: %v", id, err)
		as.messages = orig
	} else if as.liveReset != nil {
		// Restart the live-persist view from the compacted transcript. Without
		// this, `live` still holds the pre-compaction rows and every subsequent
		// saveSessionAsync write fails the prefix check (stored is now compacted
		// and differs from the stale snapshot), so all live writes are dropped,
		// memory diverges from disk, and the turn-end save conflicts.
		as.liveReset(as.messages)
		if as.liveResetHook != nil {
			as.liveResetHook(as.messages)
		}
	}

	// Broadcast the compacted snapshot so the SSE mirror (and every connected
	// browser) replaces its stale message list — otherwise the web transcript
	// keeps showing the pre-compaction messages and its context size never
	// drops. Matches the chat handler's post-turn broadcast.
	if h.RCBridge() == nil {
		h.broadcastEvent(SSEEvent{
			SessionID: id,
			Event:     "messages",
			Data:      as.messages,
		})
	}
	finish("")

	// Refresh the per-session status snapshot so the web/desktop sidebar's
	// Context gauge reflects the compacted transcript immediately. Without
	// this the gauge kept the stale pre-compaction reading until the next turn.
	// Runs after the unlock: publishTurnStatusSnapshot resolves sessions and
	// broadcasts, and keeping it outside the as.mu region preserves the
	// as.mu → h.mu lock order. No-op when an RC bridge owns the status feed.
	h.publishTurnStatusSnapshot(id)

	writeJSON(w, http.StatusOK, map[string]any{
		"original_len":  result.OriginalLen,
		"compacted_len": len(as.messages),
	})
}

func (h *Handler) HandleRecapSession(w http.ResponseWriter, r *http.Request, id string) {
	text, err := h.recapSession(id)
	switch {
	case errors.Is(err, errRecapEmpty):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case err != nil:
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]string{"recap": text})
	}
}

// errRecapEmpty marks a session that exists but has nothing to recap.
var errRecapEmpty = errors.New("no messages to recap")

// recapInputs snapshots what a recap needs: the session's agent and a copy of
// its transcript.
func (h *Handler) recapInputs(id string) (*agent.Agent, []agent.Message, error) {
	as, err := h.getOrCreateAgentSession(id)
	if err != nil {
		return nil, nil, err
	}

	// Snapshot the transcript under the session lock, then release it: Recap is
	// an LLM call and must not block the session's next turn (nor, via h.mu,
	// every other session).
	as.mu.Lock()
	if len(as.messages) == 0 {
		as.mu.Unlock()
		return nil, nil, errRecapEmpty
	}
	msgs := make([]agent.Message, len(as.messages))
	copy(msgs, as.messages)
	ag := as.agent
	as.mu.Unlock()
	return ag, msgs, nil
}

// recapSession produces the recap text for a session (GET
// /api/sessions/{id}/recap). Failures inside the recap model call come back as
// human-readable text, as they always did.
func (h *Handler) recapSession(id string) (string, error) {
	ag, msgs, err := h.recapInputs(id)
	if err != nil {
		return "", err
	}
	return ag.Recap(msgs, ""), nil
}

// recapSessionCtx is recapSession bounded by ctx, reporting failure as an
// error. Used by the Pulse assistant, which must not mistake "Recap timed out."
// text for a recap.
func (h *Handler) recapSessionCtx(ctx context.Context, id string) (string, error) {
	ag, msgs, err := h.recapInputs(id)
	if err != nil {
		return "", err
	}
	return ag.RecapCtx(ctx, msgs, "")
}

func (h *Handler) HandleExportSession(w http.ResponseWriter, r *http.Request, id string) {
	s, err := h.loadSession(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if len(s.Messages) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "session is empty")
		return
	}

	var b strings.Builder
	for _, msg := range s.Messages {
		if msg.Role == "user" || msg.Role == "assistant" {
			role := strings.ToUpper(msg.Role[:1]) + msg.Role[1:]
			b.WriteString(fmt.Sprintf("## %s\n\n%s\n\n", role, msg.Content))
		}
	}

	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="ocode_export_%s.md"`, id))
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, b.String())
}

func (h *Handler) HandleExportClaudeSession(w http.ResponseWriter, r *http.Request, id string) {
	s, err := h.loadSession(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	if len(s.Messages) == 0 {
		writeError(w, http.StatusUnprocessableEntity, "session is empty")
		return
	}

	path, err := session.AppendClaudeSession(id, s.Messages)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}

func (h *Handler) HandleShareSession(w http.ResponseWriter, r *http.Request, id string) {
	s, err := h.loadSession(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	var b strings.Builder
	title := s.Title
	if title == "" {
		title = "ocode session " + id
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "Session ID: `%s`  \nCreated: %s\n\n---\n\n", id, s.CreatedAt.Format(time.RFC3339))

	for _, msg := range s.Messages {
		if msg.Role != "user" && msg.Role != "assistant" {
			continue
		}
		if msg.Content == "" {
			continue
		}
		role := strings.ToUpper(msg.Role[:1]) + msg.Role[1:]
		fmt.Fprintf(&b, "**%s:** %s\n\n", role, msg.Content)
	}

	writeJSON(w, http.StatusOK, map[string]string{"markdown": b.String()})
}

func (h *Handler) HandleSetSessionTitle(w http.ResponseWriter, r *http.Request, id string) {
	var req struct {
		Title string `json:"title"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Title == "" {
		writeError(w, http.StatusBadRequest, "title cannot be empty")
		return
	}

	s, err := h.loadSession(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	if err := h.saveSession(id, req.Title, s.Messages, nil); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"title": req.Title})
}

func (h *Handler) HandleSessionContext(w http.ResponseWriter, r *http.Request, id string) {
	entry, err := h.sessions.Resolve(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}
	s, err := session.LoadForDir(entry.ProjectRoot, id)
	if err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	// Context occupancy prefers the backend's provider-reported value: the
	// bridged TUI's live value for its session, else the session's live agent
	// LastInputTokens, then the agent's post-compaction estimate (LastInputTokens
	// is cleared by a /compact). Only when no live agent exists in this process
	// (restored/idle-evicted session) does it fall back to a chars/4 estimate
	// over the persisted transcript. This is the SAME chain applySessionContext
	// uses — the two entry points must agree (see the CLAUDE.md rule).
	model := ""
	maxTokens := 0
	var current int64
	// currentSource records where the value came from so the token-budget
	// report does not label a chars/4 estimate "actual" (provider readings are
	// "actual"/"actual+tail"; the compacted heuristic is "estimated").
	currentSource := ""
	if rc := h.RCBridge(); rc != nil && rc.SessionID == id {
		if live := rc.TUIStatus(); live.ContextModel != "" {
			model = live.ContextModel
			maxTokens = live.ContextMaxTokens
			current = int64(live.ContextCurrentTokens)
			currentSource = "actual"
		}
	}
	if current == 0 {
		if as := h.lookupAgentSession(id); as != nil && as.agent != nil {
			current = as.agent.LastInputTokens()
			if current > 0 {
				currentSource = "actual"
			} else if current = as.agent.CompactedContextTokens(); current > 0 {
				currentSource = "estimated"
			}
		}
	}
	if current == 0 {
		current = estimateContextFromMessages(s.Messages)
		if current > 0 {
			currentSource = "estimated"
		}
	}
	if model == "" {
		model = h.effectiveSessionModel(id)
	}
	maxTokens = h.contextWindowMaxTokens(id, model, maxTokens)

	// Full token-budget breakdown: the same Report the TUI renders locally, so
	// the web/desktop `/context` shows identical sections and numbers. Only
	// available when a live agent exists and is not mid-turn (see
	// contextReportSource); otherwise the summary fields above are all we can
	// honestly report.
	resp := map[string]any{
		"session_id":     id,
		"message_count":  len(s.Messages),
		"current_tokens": current,
		"max_tokens":     maxTokens,
		"model":          model,
	}
	if ag, msgs, ok := h.contextReportSource(id); ok {
		h.mu.Lock()
		cfg := h.cfg
		h.mu.Unlock()
		in := contextbudget.Input{
			Agent:    ag,
			Messages: msgs,
			WorkDir:  entry.ProjectRoot,
			Config:   cfg,
		}
		// Override the report's derived context estimate with the same value
		// the summary carries, so the report's Context row and the summary
		// agree instead of the report re-deriving an estimate from message
		// text. The source follows the value: a provider reading is "actual",
		// a post-compaction / transcript chars/4 fallback is "estimated".
		if current > 0 {
			in.ContextTokens = current
			if currentSource != "" {
				in.ContextSource = currentSource
			} else {
				in.ContextSource = "actual"
			}
		}
		resp["report"] = contextbudget.Build(in)
	}
	writeJSON(w, http.StatusOK, resp)
}

// contextReportSource returns the live agent and a copy of its transcript for
// the /context breakdown, or ok=false when none is available.
//
// The read is deliberately conservative. The agent's tool maps are unsynchronised
// (discovery attaches tools mid-turn with no lock), so reading them from this
// HTTP goroutine while a turn runs can race the turn goroutine — and Go crashes
// outright on a concurrent map iteration + write. We therefore only read:
//   - a server-owned session while its per-session turn lock is free (TryLock,
//     so a running turn is never blocked — /context is user-initiated and can
//     simply fall back to the summary), and
//   - a bridged TUI session while the TUI is not mid-turn (the TUI owns its
//     agent; rc.GetMessages returns a safe copy).
func (h *Handler) contextReportSource(id string) (ag *agent.Agent, msgs []agent.Message, ok bool) {
	h.mu.Lock()
	rc := h.rc
	h.mu.Unlock()

	if rc != nil && rc.SessionID == id {
		if h.sessions.IsTurnActive(id) {
			return nil, nil, false
		}
		a := rc.Agent()
		if a == nil {
			return nil, nil, false
		}
		return a, rc.GetMessages(), true
	}

	as := h.lookupAgentSession(id)
	if as == nil || as.agent == nil {
		return nil, nil, false
	}
	if !as.mu.TryLock() {
		return nil, nil, false
	}
	defer as.mu.Unlock()
	return as.agent, append([]agent.Message(nil), as.messages...), true
}

// discoveryStatusDTO carries discovery configuration plus, when a live agent is
// reachable, the same runtime status the TUI's /discover status shows. The
// config fields mirror discoveryConfigDTO so /discover status can render both
// halves from one response; the runtime block is meaningful only when Live is
// true.
type discoveryStatusDTO struct {
	// Config (identical wire keys to discoveryConfigDTO).
	Enabled          bool     `json:"enabled"`
	EmbeddingModel   string   `json:"embedding_model"`
	EmbeddingBackend string   `json:"embedding_backend"`
	LocalModelStatus string   `json:"local_model_status"`
	LocalServerURL   string   `json:"local_server_url"`
	PinnedSkills     []string `json:"pinned_skills"`
	IgnorePaths      []string `json:"ignore_paths"`

	// Runtime status (agent.DiscoveryStatus). Live is false when no live agent
	// was reachable (idle/evicted session, or a turn is mid-flight and the
	// unsafe read was skipped) — every field below is then zero-valued.
	Live           bool     `json:"live"`
	Active         bool     `json:"active"`
	InitError      string   `json:"init_error,omitempty"`
	Judge          string   `json:"judge,omitempty"`
	JudgeVetoed    int      `json:"judge_vetoed"`
	MCPTotal       int      `json:"mcp_total"`
	SkillTotal     int      `json:"skill_total"`
	AttachedSkills []string `json:"attached_skills"`
	AttachedMCP    []string `json:"attached_mcp"`
	AttachedMD     []string `json:"attached_md"`
	AllSkills      []string `json:"all_skills"`
	AllMCP         []string `json:"all_mcp"`
	AllMD          []string `json:"all_md"`
	MDPending      int      `json:"md_pending"`
}

// HandleSessionDiscovery reports the discovery settings for a session plus its
// live runtime status (corpus sizes, attached skills/MCP/docs, judge vetoes)
// when an agent is reachable. It is the web counterpart to the TUI's
// `/discover status` (internal/tui/model.go:showDiscoverStatus) — the config
// half alone cannot tell a user whether discovery is actually working.
//
// The runtime read goes through contextReportSource on purpose: DiscoveryStatus
// touches the agent's unsynchronised tool maps, so reading it while a turn
// mutates those maps can race (and Go crashes on a concurrent map iteration +
// write). contextReportSource yields the agent only when that read is safe;
// otherwise the response carries config only with live=false, exactly like the
// /context breakdown degrading to its summary.
func (h *Handler) HandleSessionDiscovery(w http.ResponseWriter, r *http.Request, id string) {
	if _, err := h.sessions.Resolve(id); err != nil {
		writeError(w, http.StatusNotFound, "session not found")
		return
	}

	h.mu.Lock()
	d := config.DiscoveryConfig{}
	if h.cfg != nil {
		d = h.cfg.Ocode.Discovery
	}
	h.mu.Unlock()

	resp := discoveryStatusDTO{
		Enabled: d.Enabled, EmbeddingModel: d.EmbeddingModel, EmbeddingBackend: d.EmbeddingBackend,
		LocalModelStatus: d.LocalModelStatus, LocalServerURL: d.LocalServerURL,
		PinnedSkills: d.PinnedSkills, IgnorePaths: d.IgnorePaths,
	}

	if ag, _, ok := h.contextReportSource(id); ok && ag != nil {
		st := ag.DiscoveryStatus()
		resp.Live = true
		resp.Active = st.Active
		resp.InitError = st.InitErr
		resp.Judge = st.Judge
		resp.JudgeVetoed = st.JudgeVetoed
		resp.MCPTotal = st.MCPTotal
		resp.SkillTotal = st.SkillTotal
		resp.AttachedSkills = nonNilStrings(st.AttachedSkills)
		resp.AttachedMCP = nonNilStrings(st.AttachedMCP)
		resp.AttachedMD = nonNilStrings(st.AttachedMD)
		resp.AllSkills = nonNilStrings(st.AllSkills)
		resp.AllMCP = nonNilStrings(st.AllMCP)
		resp.AllMD = nonNilStrings(st.AllMD)
		resp.MDPending = st.MDPending
	}
	writeJSON(w, http.StatusOK, resp)
}

// nonNilStrings returns s, or an empty slice when s is nil, so a JSON response
// serializes an absent list as [] rather than null. The web client reads
// `.length` on these arrays and would throw on null.
func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// HandleShellCommand executes a shell command and returns the output.
// This provides cross-platform shell execution for the web UI (! prefix commands).
//
// The actual spawn-and-capture work is delegated to internal/shell so the
// TUI agent loop and the server share one implementation (timeout,
// Setpgid, exit-code extraction, error-string policy). The handler is
// responsible for the HTTP-level concerns: input validation, response
// shape, and the workDir defaulting chain (request → server workDir → ".").
//
// A request may name a `host` (an ocode Remote project). The command then runs
// on that host instead of locally, through the host's own login shell — the
// same rule the interactive terminal follows in HandleTerminalWS. Running it
// locally would execute against the wrong filesystem, and using this machine's
// shell resolution to do it is what produced
// `fork/exec /bin/zsh: no such file or directory` on a Linux remote.
func (h *Handler) HandleShellCommand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Command string `json:"command"`
		WorkDir string `json:"workDir,omitempty"`
		Host    string `json:"host,omitempty"`
		// Session is the opaque frontend tab key the persistent shell is
		// scoped to. Empty keeps the historical one-shot path (back-compat for
		// a client that has not been updated).
		Session string `json:"session,omitempty"`
		// Reset closes any existing shell for Session before running. Server
		// side only in v1: no client sends it yet.
		Reset bool `json:"reset,omitempty"`
	}
	if err := readBodyJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Command == "" {
		writeError(w, http.StatusBadRequest, "command is required")
		return
	}

	if req.Host != "" {
		h.handleRemoteShellCommand(w, r, req.Host, req.WorkDir, req.Command)
		return
	}

	// Use configured work directory if not specified
	workDir := req.WorkDir
	if workDir == "" {
		workDir = h.workDir
	}
	if workDir == "" {
		workDir = "."
	}

	// Local `!` commands run in the session's persistent shell so the user's
	// env/aliases/functions are present and state persists. Any failure to
	// provide one (no pty, Windows, a racing close) degrades to the one-shot
	// run rather than failing the command.
	if req.Session != "" && h.shellSessions != nil {
		res, cwd, err := h.shellSessions.run(r.Context(), req.Session, workDir, req.Command, req.Reset)
		if err == nil {
			writeShellCommandResponse(w, res, cwd)
			return
		}
		log.Printf("server: persistent shell for session %q unavailable (%v); running one-shot", req.Session, err)
	}

	res := shellpkg.Run(req.Command, workDir)
	writeShellCommandResponse(w, res, workDir)
}

// writeShellCommandResponse is the single response shape for POST /api/shell:
// combined output, exit code, an error string, and the directory the command
// ran in. cwd is present on every path (persistent shell, one-shot fallback,
// remote) so the client never has to default a missing field.
func writeShellCommandResponse(w http.ResponseWriter, res shellpkg.Result, cwd string) {
	errMsg := ""
	if res.Err != nil {
		errMsg = res.Err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"output":   res.Output,
		"exitCode": res.ExitCode,
		"error":    errMsg,
		"cwd":      cwd,
	})
}

// handleRemoteShellCommand runs a `!` shell command on a registered remote
// project. The host/path pair must resolve through remoteWorkFor, which is the
// same admission check every other remote endpoint applies, so the request can
// never name an unregistered ssh target. The shell itself is resolved on the
// remote (remote.LoginShellScript), never from local config.
func (h *Handler) handleRemoteShellCommand(w http.ResponseWriter, r *http.Request, host, path, command string) {
	rw, err := h.remoteWorkFor(host, path)
	if err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	res := remoteShellRun(r.Context(), rw, command, shellpkg.DefaultTimeout)
	errMsg := ""
	if res.Err != nil {
		errMsg = res.Err.Error()
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"output":   res.Output,
		"exitCode": res.ExitCode,
		"error":    errMsg,
		// The remote command runs in `path` (resolved by remoteWorkFor); report
		// it so the response shape matches the local paths.
		"cwd": path,
	})
}
