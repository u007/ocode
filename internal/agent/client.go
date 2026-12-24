package agent

import (
	"bufio"
	"bytes"
	"context"
	cryptorand "crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/changes"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/discovery"
	providerplugin "github.com/u007/ocode/internal/plugin/provider"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/snapshot"
)

const (
	// llmRequestTimeout bounds only the PRE-STREAM phase of each LLM HTTP
	// request (connect + TLS + waiting for response headers). It deliberately
	// does NOT cap total streamed-body duration: reasoning models routinely
	// stream longer than any fixed cap, and a blanket http.Client.Timeout used
	// to kill such generations mid-flight with "net/http: request canceled
	// (Client.Timeout or context cancellation while reading body)" — after
	// deltas were already rendered, so the anti-duplication gate in Chat's
	// retry loop refused to re-run the turn. Stream stalls are instead caught
	// by the per-read idle watchdog in llm_stream_idle.go, which surfaces a
	// RETRYABLE streamStalledError. Whole-call bounds for headless runs remain
	// available separately via Agent.RequestTimeout.
	llmRequestTimeout = 5 * time.Minute
	llmMaxRetries     = 3
	llmMaxRetries429  = 5
)

// Context keys for per-call chat parameter overrides (set by hook pipeline).
// Using context avoids mutating shared *GenericClient fields, which would race
// when multiple goroutines call Chat concurrently.
type ctxChatParamKey int

const (
	ctxKeyTemperature ctxChatParamKey = iota
	ctxKeyTopP
	ctxKeyTopK
	ctxKeyMaxTokens
	ctxKeyDeltaCallback
)

// withDeltaCallback carries a stream callback for one ChatWithContext call.
// Keeping it in the context avoids replacing GenericClient.OnDelta, which is
// shared by callers such as chatWithDelta and can otherwise clear a running
// compaction's callback.
func withDeltaCallback(ctx context.Context, fn func(kind, text string)) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, ctxKeyDeltaCallback, fn)
}

func deltaCallbackFromContext(ctx context.Context) func(kind, text string) {
	if ctx == nil {
		return nil
	}
	fn, _ := ctx.Value(ctxKeyDeltaCallback).(func(kind, text string))
	return fn
}

// llmHTTPClient deliberately sets no Client.Timeout: a blanket deadline covers
// the streamed response body too, which is how long generations died mid-stream
// (see llmRequestTimeout). Pre-stream phases are bounded by llmHTTPBaseTransport,
// and a stalled stream is aborted by idleAbortTransport with a retryable
// streamStalledError instead of an unretryable mid-body timeout kill.
var llmHTTPClient = &http.Client{
	Transport: &idleAbortTransport{next: &localConcurrencyTransport{next: llmHTTPBaseTransport}},
}
var llmRetryBaseDelay = 500 * time.Millisecond

// llmRetryWait is the injectable wait used between retries. Overridden in tests
// to avoid real sleeps and to verify cancellation interrupts without waiting.
var llmRetryWait = func(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// ErrNoResponseFromOpenAIResponses is returned when the OpenAI Responses API
// returns an empty response (no text content and no tool calls).
var ErrNoResponseFromOpenAIResponses = errors.New("no response from openai responses api")

// ErrNoResponseFromProvider is returned when any provider's streaming API
// returns a 200-OK response whose SSE stream parsed to no message (no text
// content and no tool calls). This is a transient empty-stream that should
// be retried via the standard backoff loop, just like
// ErrNoResponseFromOpenAIResponses.
var ErrNoResponseFromProvider = errors.New("no response from provider")

type Message struct {
	Role             string  `json:"role"`
	Content          string  `json:"content"`
	Images           []Image `json:"images,omitempty"`
	ReasoningContent string  `json:"reasoning_content,omitempty"`
	// Signature carries the thought signature from Gemini Interactions API or
	// Anthropic extended-thinking signature_delta. The signature is an encrypted
	// representation of the model's internal reasoning state and MUST be
	// re-sent on subsequent turns to maintain reasoning continuity.
	Signature string     `json:"signature,omitempty"`
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ExecutedTools lists tool calls an external executor already ran (the
	// claude-code CLI). Display and counting only: ocode never executes them and
	// no model reads them. They must never be copied into ToolCalls.
	ExecutedTools       []ToolCall               `json:"-"`
	ToolID              string                   `json:"tool_call_id,omitempty"`
	OpenAIResponseItems []map[string]interface{} `json:"openai_response_items,omitempty"`
	// OpenAIResponseRoute identifies the provider/model/endpoint that produced
	// OpenAIResponseItems. Encrypted reasoning content is opaque state owned by
	// that route and must not be replayed after a model or provider switch.
	OpenAIResponseRoute string      `json:"openai_response_route,omitempty"`
	Model               string      `json:"-"`
	Usage               *TokenUsage `json:"-"`
	Spend               *float64    `json:"-"`
	// Notice carries a user-facing message that should be displayed in the
	// transcript but NOT sent to the LLM. Used by tools that encounter
	// recoverable problems worth surfacing (e.g. LSP server not installed).
	Notice string `json:"notice,omitempty"`
	// Suggestions carries the follow-up options the model proposed at the end
	// of this reply (see suggestions.go). The raw block is stripped from
	// Content before the message is persisted, so the transcript shows only the
	// human-readable reply and the model never sees its own suggestions echoed
	// back on the next turn.
	//
	// It is a UI-only field: the provider builders construct their payloads
	// from Role/Content/ToolCalls explicitly, so it never reaches a provider
	// request.
	Suggestions []string `json:"suggestions,omitempty"`
	// UserSeq is a durable, per-session, monotonic sequence assigned to each
	// user-role message at the moment it is appended to the transcript. It is
	// carried identically on the persisted message and the `user_message` SSE
	// frame, so the web frontend can dedupe a snapshot-before-SSE race by
	// (sessionId, UserSeq) without conflating two legitimate identical
	// consecutive user messages. 0 = legacy/no sequence; such messages are
	// never deduplicated.
	UserSeq int `json:"user_seq,omitempty"`
	// ToolDurationMs is the wall-clock time the tool call took, stamped on
	// the tool-result message when the call finishes. UI-only: provider
	// payloads are built from explicit fields, so it never reaches a model.
	// 0 = not timed (e.g. the call never ran).
	ToolDurationMs int64 `json:"tool_duration_ms,omitempty"`
	// DisplayContent, when set, carries the FULL (untruncated) tool result for
	// transcript/UI display. The LLM prompt always uses Content (which may be
	// truncated by TruncateToolResult to protect the context window). This lets
	// a large result render in full in the UI while the model still receives a
	// bounded prefix. It is runtime-only (json:"-") and never sent to the LLM.
	DisplayContent string `json:"-"`
	// MCPApp is set on a tool message whose tool declares an MCP Apps UI
	// resource. It is display state for the web UI (which renders the resource
	// next to the tool call) and is NEVER sent to the LLM: provider payload
	// builders construct their payloads from explicit fields.
	MCPApp *MCPAppRef `json:"mcp_app,omitempty"`
}

// MCPAppRef describes the MCP Apps widget of one tool call (see Message.MCPApp).
type MCPAppRef struct {
	Server      string          `json:"server"`
	Tool        string          `json:"tool"` // short tool name, without the server prefix
	ResourceURI string          `json:"resource_uri"`
	Result      json.RawMessage `json:"result,omitempty"` // raw MCP CallToolResult of this call
}

type Image struct {
	Path     string `json:"path,omitempty"`
	MIMEType string `json:"mime_type"`
	Data     string `json:"data"`
}

type ToolCall struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	// Signature carries the Gemini Interactions API function_call step signature.
	// Unlike thought signatures (stored on Message), each tool call has its own
	// encrypted signature that must be re-sent on subsequent turns.
	Signature string `json:"signature,omitempty"`
	Function  struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type LLMClient interface {
	Chat(messages []Message, tools []map[string]interface{}) (*Message, error)
	GetProvider() string
	GetModel() string
}

type GenericClient struct {
	APIKey   string
	Model    string
	BaseURL  string
	Provider string
	// LocalModelID is the full "local/<name>" id of a provider=local client.
	// Model holds the serve id by then, which is not the registry key.
	LocalModelID string
	MaxImageDim  int
	UseOAuth     bool   // when true, treat APIKey as a bearer OAuth token
	AccountID    string // cached chatgpt_account_id from OAuth credential
	// CookieAuthToken and CookieCt0 carry the x.com session cookies for the
	// Grok subscription flow (sent alongside the grok.com SSO bearer token).
	CookieAuthToken string
	CookieCt0       string
	ThinkingBudget  int // >0 enables extended thinking for Anthropic models that support it
	// Temperature, when non-nil, is added to the request payload for providers
	// that accept it. Pointer so we can distinguish "unset" from explicit zero.
	Temperature *float64
	// TopP, when non-nil, is added to the request payload for providers that
	// accept it. Pointer for the same reason as Temperature.
	TopP *float64
	// TopK, when non-nil, is added to the request payload for models that
	// support it (e.g. MiniMax M2.x). Pointer for the same reason.
	TopK *float64
	// OnDelta, when non-nil, is invoked from inside Chat for each streamed
	// reasoning or text token. kind is "reasoning" or "text". Callers MUST set
	// this only around their own Chat call (via SetOnDelta / chatWithDelta) and
	// clear it after; subagents share the same *GenericClient and a stale
	// callback would leak deltas across agent boundaries. Access is serialised
	// via deltaMu so concurrent Chat callers can swap the field without racing
	// the streaming reader goroutines that fire it.
	OnDelta func(kind, text string)

	// OnUsage, when non-nil, is invoked from inside Chat when the provider
	// streams token usage information (e.g. Anthropic message_delta). Follows
	// the same pattern as OnDelta — set per-call via SetOnUsage, cleared after.
	OnUsage func(inputTokens, outputTokens int64)

	// deltaMu protects reads and writes to OnDelta and OnUsage. Refactoring
	// the callback per-call would require changing the LLMClient interface and
	// every call site; mutex-guarding the field is the lighter alternative
	// noted as acceptable in the original review.
	deltaMu sync.Mutex

	// deltaWrapToken identifies which ChatWithContext attempt currently owns
	// the deltaEmitted-tracking wrapper installed over OnDelta. Funcs aren't
	// comparable in Go, so identity is tracked via this token (guarded by
	// deltaMu) rather than comparing OnDelta itself — lets a finishing attempt
	// restore OnDelta only if it still owns the wrapper, instead of clobbering
	// a different concurrent caller's override.
	deltaWrapToken *int

	// UseWebSocket enables WebSocket transport for OpenAI Responses API.
	UseWebSocket bool

	// RetryNotifier, if set, is invoked from ChatWithContext before each retry
	// sleep. Fires on the calling goroutine — keep handlers fast and
	// non-blocking (e.g. push to a buffered channel). Set per-call and cleared
	// after; subagents share the same *GenericClient and a stale callback would
	// leak across agent boundaries.
	RetryNotifier func(attempt, maxRetries int, delay time.Duration, err error)

	// Redaction is an optional hook for the chokepoint safety net.
	// When set, ChatWithContext scans all message contents for known-format
	// secrets and redacts them before sending to the provider.
	Redaction *redact.NetHook

	// PIICategories enables the opt-in PII groups in the egress safety net.
	// The zero value (nil) is secrets-only. Only Agent.applyPIIToClient writes
	// it, and only onto the main conversation client: every side client stays
	// secrets-only.
	PIICategories []redact.PIICategory

	// sessionID tags this client's debug-log entries with the owning agent's
	// session (set via Agent.SetSessionID). Empty means untagged
	// (process-global) — see emitDebug.
	sessionID string
	// opencodeSessionIDOverride is the logical conversation id used by the
	// OpenCode transport when the debug-log sessionID is intentionally empty
	// (for example, in the TUI).
	opencodeSessionIDOverride string
	// WorkDir is the project root claude-code runs in (set via Agent.SetWorkDir).
	WorkDir string
	// ActiveCwd is the chat folder (a subfolder of WorkDir) claude-code runs in
	// when set; empty means WorkDir. Set by bindClaudeCodeClientHooks and
	// Agent.SetActiveCwd (through setActiveCwd, which takes sessionMu).
	ActiveCwd string
	// PermissionModeFn, when set, reports the session's current permission
	// mode. Used by chatClaudeCode to refuse locked/sandbox sessions.
	PermissionModeFn func() PermissionMode
	// AutoPermissionEnabledFn reports whether ocode's auto-permission judge is
	// active. The antigravity transport uses it in normal mode to allow edits.
	AutoPermissionEnabledFn func() bool
	// ClaudeCodeApproveFn decides each tool call the Claude Code CLI asks about
	// through the approval bridge. chatClaudeCode requires it in normal mode;
	// it is bound per session by Agent.bindClaudeCodeClientHooks.
	ClaudeCodeApproveFn ClaudeCodeApproveFunc
	// ExternalToolFn shows a tool call the Claude Code CLI ran. Display only;
	// it is bound by Agent.bindClaudeCodeClientHooks and may be nil.
	ExternalToolFn func(ExternalToolEvent)
	// ProjectHost is the saved remote host this client's project lives on
	// (empty for local projects). chatClaudeCode refuses a remote project
	// because WorkDir names a path on the host, not this machine.
	ProjectHost string
	// Changes and SnapshotStore let the claude-code transport feed its
	// out-of-process writes back into ocode's change tracking.
	Changes       *changes.Registry
	SnapshotStore *snapshot.Store
	// ClaudeCodeInjectionPending reports whether a user message is queued for
	// this session. Set by Agent.bindClaudeCodeClientHooks; it lets a run
	// waiting on a background task notice a queued message.
	ClaudeCodeInjectionPending func() bool
	// ClaudeCodeInjectionSignal is pinged when a message is queued. Set by
	// Agent.bindClaudeCodeClientHooks alongside ClaudeCodeInjectionPending.
	ClaudeCodeInjectionSignal <-chan struct{}
	// claudeRunMu guards claudeRunParked.
	claudeRunMu sync.Mutex
	// claudeRunParked is a live CLI run that returned early so the Step loop
	// can splice in a queued message. The next chatClaudeCode call continues it.
	claudeRunParked *claudeCodeRun
	// claudeRunIdle is the CLI process a finished server turn left running for the
	// next turn. Guarded by claudeRunMu; kept apart from claudeRunParked, which
	// Step waits on.
	claudeRunIdle *claudeCodeRun
	// ClaudeCodeReuseFn reports whether a finished turn may keep its CLI process
	// for the next one. Set by Agent.bindClaudeCodeClientHooks; nil means off.
	ClaudeCodeReuseFn func() bool
	// claudeCLIPathOverride is a test seam for the installed CLI path. Empty
	// means resolve through claudeCLIPath() (login-shell PATH aware).
	claudeCLIPathOverride string
	// claudeSessionID is the claude CLI session id reused across turns when
	// this client is backed by the "claude-code" provider. Empty on the first
	// turn; chatClaudeCode populates it from the stream-json init event.
	// Guarded by sessionMu.
	claudeSessionID string
	// claudeRewindPending marks that a committed rewind must start a fresh CLI
	// conversation and seed it with the kept prefix. Guarded by sessionMu.
	claudeRewindPending bool
	// claudeSideQuery marks a /btw or peer-ask client. It forks the main CLI
	// session read-only in plan mode and never saves the id it gets back.
	claudeSideQuery bool
	// claudeConfigDir is the CLAUDE_CONFIG_DIR that was in effect when the
	// stored Claude session id was created. If the profile's claude_config_dir
	// changes, the stored id becomes stale because the session data lives under
	// the old config dir; chatClaudeCode clears it and starts fresh.
	// Guarded by sessionMu.
	claudeConfigDir    string
	sessionMu          sync.RWMutex
	opencodeFallbackMu sync.Mutex
	opencodeFallback   func() string
}

// emitDebug appends a debug-log entry tagged with the owning agent's
// session id, or falls back to the process-global sink when untagged (TUI,
// or a client built outside a session-scoped Agent, e.g. NewClient itself).
func (c *GenericClient) emitDebug(kind, msg string) {
	if c == nil {
		emitDebug(kind, msg)
		return
	}
	sessionID := c.sessionIDValue()
	if sessionID == "" {
		emitDebug(kind, msg)
		return
	}
	debuglog.Log.Append(debuglog.Entry{Kind: debuglog.EntryKind(kind), Message: msg, SessionID: sessionID})
}

func (c *GenericClient) sessionIDValue() string {
	c.sessionMu.RLock()
	defer c.sessionMu.RUnlock()
	return c.sessionID
}

// SetOnDelta installs (or clears, with nil) the streaming-token callback on
// the client. Safe to call concurrently with active Chat invocations on the
// same *GenericClient.
func (c *GenericClient) SetOnDelta(fn func(kind, text string)) {
	c.deltaMu.Lock()
	c.OnDelta = fn
	c.deltaMu.Unlock()
}

// onDelta returns the currently-installed delta callback (or nil) under the
// mutex. Streaming reader paths call this once per chunk to avoid racing with
// SetOnDelta in chatWithDelta.
func (c *GenericClient) onDelta() func(kind, text string) {
	c.deltaMu.Lock()
	defer c.deltaMu.Unlock()
	return c.OnDelta
}

// onDeltaContext prefers a callback carried by this call's context. The
// context-scoped callback is intentionally exclusive: a compaction summary
// must never be emitted through a concurrent chat's shared OnDelta callback.
func (c *GenericClient) onDeltaContext(ctx context.Context) func(kind, text string) {
	if fn := deltaCallbackFromContext(ctx); fn != nil {
		return fn
	}
	return c.onDelta()
}

// SetOnUsage installs (or clears, with nil) the streaming-usage callback on
// the client. Safe to call concurrently with active Chat invocations on the
// same *GenericClient.
func (c *GenericClient) SetOnUsage(fn func(inputTokens, outputTokens int64)) {
	c.deltaMu.Lock()
	c.OnUsage = fn
	c.deltaMu.Unlock()
}

// onUsage returns the currently-installed usage callback (or nil) under the
// mutex. Streaming reader paths call this once per chunk to avoid racing with
// SetOnUsage in chatWithDelta.
func (c *GenericClient) onUsage() func(inputTokens, outputTokens int64) {
	c.deltaMu.Lock()
	defer c.deltaMu.Unlock()
	return c.OnUsage
}

// opencodeSessionHeader is the per-conversation session header the opencode
// zen backend uses for metrics/rate-limit grouping. It mirrors upstream
// opencode's LLMRequestPrep.prepare, which sends "x-opencode-session":
// sessionID on every LLM request whose provider id starts with "opencode"
// (packages/opencode/src/session/llm/request.ts), consumed by the zen
// handler (packages/console/app/src/routes/zen/util/handler.ts).
// Go canonicalizes the spelling to X-Opencode-Session on the wire —
// header names are case-insensitive, so this is identical to upstream's
// lowercase form.
const opencodeSessionHeader = "X-Opencode-Session"

// isOpencodeProvider reports whether this client talks to an opencode zen
// backend (opencode, opencode-go, and any future opencode-* variant),
// matching upstream's providerID.startsWith("opencode") predicate.
func (c *GenericClient) isOpencodeProvider() bool {
	return strings.HasPrefix(c.Provider, "opencode")
}

// setOpenRouterAttributionHeaders stamps the active harness identity onto
// outbound OpenRouter requests via their documented attribution headers.
// OpenRouter gates some free-tier models to requests it recognizes as coming
// from a real agentic app (see openrouter.ai/apps); the harness selected by
// /fake-agent (default ocode) is what qualifies it. No-op for every other
// provider — generic harness headers go through applyHarnessHeaders.
//
// It also stamps x-session-id, OpenRouter's explicit sticky-routing key
// (guides/best-practices/prompt-caching, "Provider Sticky Routing"): with it
// every turn of a conversation routes to the provider that served the first
// turn, so prompt caching engages immediately instead of waiting for
// OpenRouter's implicit fingerprint to observe a cache hit. The value is the
// same stable per-conversation id used for X-Opencode-Session (≤256 chars).
func (c *GenericClient) setOpenRouterAttributionHeaders(req *http.Request) {
	if req == nil || c == nil || c.Provider != "openrouter" {
		return
	}
	preset := HarnessPresetFor(ActiveHarness())
	req.Header.Set("HTTP-Referer", preset.Referer)
	req.Header.Set("X-Title", preset.Title)
	req.Header.Set(openRouterSessionHeader, c.opencodeSessionID())
	// Upstream opencode's openrouter provider is a NON-zen provider, so its
	// prepared headers carry the affinity pair too — one conversation's
	// turns stick to the same upstream provider for caching. The harness
	// gate lives inside the helper.
	c.setSessionAffinityHeaders(req)
}

// openRouterSessionHeader is OpenRouter's sticky-routing / log-grouping key.
const openRouterSessionHeader = "x-session-id"

// setOpencodeSessionHeader stamps the stable per-conversation session id onto
// an outbound LLM request. It is a no-op for providers that are neither
// opencode zen backends nor the kakiit gateway (whose spec REQUIRES the same
// sticky header so session affinity survives the gateway), so every chat
// transport can call it unconditionally. The value is the agent's
// session id (wired via Agent.SetSessionID) or, when none is wired, a
// per-client id generated once — either way stable for the whole
// conversation, never a per-request UUID, so the backend groups all of one
// conversation's requests together.
func (c *GenericClient) setOpencodeSessionHeader(req *http.Request) {
	if req == nil || c == nil {
		return
	}
	if !c.isOpencodeProvider() && !c.isKakiitProvider() {
		return
	}
	setOpencodeSessionHeaderValue(req, c.opencodeSessionID())
}

// stampOpencodeSessionHeader stamps the agent's conversation id onto a request
// built outside the chat client, such as an image-generation call made by a
// tool. It resolves the id the same way the chat client does (Agent.OpenCodeSessionID
// follows SetSessionID / SetOpenCodeSessionID, then the main client's fallback)
// and writes it through the same helper. It stamps unconditionally: the caller
// decides that the request targets an opencode backend.
func (a *Agent) stampOpencodeSessionHeader(req *http.Request) {
	if req == nil {
		return
	}
	setOpencodeSessionHeaderValue(req, a.OpenCodeSessionID())
}

// setOpencodeSessionHeaderValue is the single write of X-Opencode-Session. Chat
// transports reach it through setOpencodeSessionHeader and tools through
// stampOpencodeSessionHeader, so the header name and value are set one way.
func setOpencodeSessionHeaderValue(req *http.Request, id string) {
	req.Header.Set(opencodeSessionHeader, id)
}

// setSessionAffinityHeaders mirrors real opencode's non-zen session headers
// (packages/opencode/src/session/llm/request.ts): on EVERY request to a
// provider whose id does NOT start with "opencode" it sends
// `x-session-affinity: <sessionID>` + `X-Session-Id: <sessionID>` so the
// backend groups one conversation's requests (cache/rate-limit stickiness).
// Under the ocode harness this stays off — it is an opencode-specific wire
// contract. Call it from chat transports that do not already route through
// setOpenRouterAttributionHeaders (google, grok, codex-style endpoints);
// openrouter paths get the same keys via their own helper.
func (c *GenericClient) setSessionAffinityHeaders(req *http.Request) {
	if req == nil || c == nil || ActiveHarness() != HarnessOpencode {
		return
	}
	if c.isOpencodeProvider() {
		// Zen providers carry x-opencode-session instead (already stamped by
		// setOpencodeSessionHeader); upstream does not add affinity there.
		return
	}
	id := c.opencodeSessionID()
	req.Header.Set("x-session-affinity", id)
	req.Header.Set("X-Session-Id", id)
}

func newOpencodeFallbackID() string {
	b := make([]byte, 16)
	if _, err := cryptorand.Read(b); err != nil {
		// crypto/rand failing is a broken runtime; surface loudly rather than
		// silently weakening the conversation identity.
		panic(fmt.Sprintf("opencode session id: crypto/rand failed: %v", err))
	}
	return hex.EncodeToString(b)
}

// opencodeSessionID returns the agent session id when wired, else a
// per-client random id generated once — the header must always be present
// and stable for the conversation, never a per-request value.
func (c *GenericClient) opencodeSessionID() string {
	c.sessionMu.RLock()
	sessionID := c.sessionID
	override := c.opencodeSessionIDOverride
	c.sessionMu.RUnlock()
	if sessionID != "" {
		return sessionID
	}
	if override != "" {
		return override
	}
	c.opencodeFallbackMu.Lock()
	if c.opencodeFallback == nil {
		c.opencodeFallback = sync.OnceValue(newOpencodeFallbackID)
	}
	fallback := c.opencodeFallback
	c.opencodeFallbackMu.Unlock()
	return fallback()
}

func (c *GenericClient) setOpencodeSessionID(sessionID string) {
	if c != nil {
		c.sessionMu.Lock()
		c.opencodeSessionIDOverride = sessionID
		c.sessionMu.Unlock()
	}
}

func (c *GenericClient) setSessionID(sessionID string) {
	if c != nil {
		c.sessionMu.Lock()
		c.sessionID = sessionID
		c.opencodeSessionIDOverride = sessionID
		c.sessionMu.Unlock()
	}
}

// applyGenerationParams adds temperature / top_p / top_k to a request payload
// if configured. When the struct fields are nil, model-ID-based defaults may
// apply. Centralised so every provider branch picks them up. Skipped when the
// active model is a reasoning family (o1/o3/o4/gpt-5/etc.) or when the
// Anthropic extended-thinking budget is set — both APIs reject the sampling
// tunables in those cases.
func (c *GenericClient) applyGenerationParams(ctx context.Context, payload map[string]interface{}) {
	if !c.samplingTunable() {
		return
	}
	// Model-ID-based defaults when struct fields are nil. These match the
	// conventions in opencode's provider/transform.ts.
	temp := c.Temperature
	if temp == nil {
		if v := defaultTemperature(c.Model); v != nil {
			temp = v
		}
	}
	topP := c.TopP
	if topP == nil {
		if v := defaultTopP(c.Model); v != nil {
			topP = v
		}
	}
	topK := c.TopK
	if topK == nil {
		if v := defaultTopK(c.Model); v != nil {
			topK = v
		}
	}
	// Per-call overrides from context (set by hook pipeline in chatWithDelta)
	// take priority over struct fields. This avoids mutating the shared
	// *GenericClient, which would race under concurrent Chat callers.
	if ctx != nil {
		if v := ctx.Value(ctxKeyTemperature); v != nil {
			if t, ok := v.(*float64); ok {
				temp = t
			}
		}
		if v := ctx.Value(ctxKeyTopP); v != nil {
			if t, ok := v.(*float64); ok {
				topP = t
			}
		}
		if v := ctx.Value(ctxKeyTopK); v != nil {
			if t, ok := v.(*float64); ok {
				topK = t
			}
		}
	}
	if temp != nil {
		payload["temperature"] = *temp
	}
	if topP != nil {
		payload["top_p"] = *topP
	}
	if topK != nil {
		payload["top_k"] = *topK
	}
}

// defaultTemperature returns a model-ID-specific temperature default, or nil
// when the model has no known preference. Matches opencode's transform.ts
// and models.dev entries for newer model families.
func defaultTemperature(modelID string) *float64 {
	m := strings.ToLower(modelID)
	if strings.Contains(m, "north-mini-code") {
		return floatPtr(1.0)
	}
	if strings.Contains(m, "qwen") {
		return floatPtr(0.55)
	}
	if strings.Contains(m, "claude") {
		return nil
	}
	if strings.Contains(m, "gemini") {
		return floatPtr(1.0)
	}
	if strings.Contains(m, "glm-4.5") || strings.Contains(m, "glm-4.6") || strings.Contains(m, "glm-4.7") ||
		strings.Contains(m, "glm-5") {
		return floatPtr(1.0)
	}
	if strings.Contains(m, "minimax-m2") {
		return floatPtr(1.0)
	}
	if strings.Contains(m, "deepseek-v4") {
		return floatPtr(0.6)
	}
	if strings.Contains(m, "grok") {
		// Grok reasoning variants (grok-4, grok-4.3, grok-4.20)
		if strings.Contains(m, "non-reasoning") {
			return floatPtr(0.7)
		}
		return nil // reasoning models use reasoning_effort
	}
	if strings.Contains(m, "gemma") {
		return floatPtr(0.8)
	}
	if strings.Contains(m, "mistral") || strings.Contains(m, "codestral") || strings.Contains(m, "devstral") {
		return floatPtr(0.7)
	}
	if strings.Contains(m, "cohere") || strings.Contains(m, "command") {
		return floatPtr(0.75)
	}
	if strings.Contains(m, "llama") {
		return floatPtr(0.7)
	}
	if strings.Contains(m, "nemotron") {
		return floatPtr(0.7)
	}
	if strings.Contains(m, "minimax-m3") {
		return floatPtr(1.0)
	}
	if strings.Contains(m, "mimo") {
		return floatPtr(0.6)
	}
	if strings.Contains(m, "kimi-k2") {
		// kimi-k2-thinking, kimi-k2.5, kimi-k2p5, kimi-k2-5,
		// kimi-k2.6, kimi-k2.7, kimi-k2.7-code
		if strings.Contains(m, "thinking") || strings.Contains(m, "k2.") ||
			strings.Contains(m, "k2p") || strings.Contains(m, "k2-5") ||
			strings.Contains(m, "k2.6") || strings.Contains(m, "k2.7") ||
			strings.Contains(m, "k2-6") || strings.Contains(m, "k2-7") {
			return floatPtr(1.0)
		}
		return floatPtr(0.6)
	}
	return nil
}

// defaultTopP returns a model-ID-specific top_p default, or nil when the model
// has no known preference. Matches opencode's transform.ts and models.dev
// entries for newer model families.
func defaultTopP(modelID string) *float64 {
	m := strings.ToLower(modelID)
	if strings.Contains(m, "qwen") {
		return floatPtr(1)
	}
	if strings.Contains(m, "minimax-m2") ||
		strings.Contains(m, "gemini") ||
		strings.Contains(m, "kimi-k2.5") ||
		strings.Contains(m, "kimi-k2p5") ||
		strings.Contains(m, "kimi-k2-5") ||
		strings.Contains(m, "kimi-k2.6") ||
		strings.Contains(m, "kimi-k2.7") ||
		strings.Contains(m, "kimi-k2-6") ||
		strings.Contains(m, "kimi-k2-7") {
		return floatPtr(0.95)
	}
	return nil
}

// defaultTopK returns a model-ID-specific top_k default, or nil when the model
// has no known preference. Matches opencode's transform.ts.
func defaultTopK(modelID string) *float64 {
	m := strings.ToLower(modelID)
	if strings.Contains(m, "minimax-m2") {
		if strings.Contains(m, "m2.") || strings.Contains(m, "m25") || strings.Contains(m, "m21") {
			return floatPtr(40)
		}
		return floatPtr(20)
	}
	if strings.Contains(m, "gemini") {
		return floatPtr(64)
	}
	return nil
}

// samplingTunable reports whether the active client/model accepts temperature
// and top_p. Reasoning-family OpenAI models (o1/o3/o4/gpt-5*) and any
// thinking-enabled session must omit these fields or the API hard-rejects.
func (c *GenericClient) samplingTunable() bool {
	if c.ThinkingBudget > 0 {
		return false
	}
	if isReasoningOnlyModel(c.Model) {
		return false
	}
	return true
}

// requestModel returns the model identifier expected by the provider API.
// OrcaRouter's named routers use the provider-qualified form (for example,
// "orcarouter/auto"), while upstream models routed through OrcaRouter already
// contain their own provider prefix (for example, "anthropic/claude-sonnet").
// Groq's compound models are similarly qualified as "groq/compound" – the picker
// stores them as "groq/groq/compound" so that after provider stripping the model
// remains qualified. Support the short form "groq/compound" typed by users.
func (c *GenericClient) requestModel() string {
	if c.Provider == "orcarouter" && !strings.Contains(c.Model, "/") {
		return "orcarouter/" + c.Model
	}
	if c.Provider == "groq" && (c.Model == "compound" || c.Model == "compound-mini") {
		return "groq/" + c.Model
	}
	return c.Model
}

// isReasoningOnlyModel returns true for models that reject temperature/top_p.
// Kept narrow on purpose: only the OpenAI o-series and gpt-5* families are
// known-bad today. Extend as new families surface the same constraint.
func isReasoningOnlyModel(modelID string) bool {
	m := strings.ToLower(strings.TrimSpace(modelID))
	if m == "" {
		return false
	}
	if i := strings.LastIndex(m, "/"); i >= 0 {
		m = m[i+1:]
	}
	if i := strings.LastIndex(m, ":"); i >= 0 {
		m = m[i+1:]
	}
	return strings.HasPrefix(m, "o1") ||
		strings.HasPrefix(m, "o3") ||
		strings.HasPrefix(m, "o4") ||
		strings.HasPrefix(m, "gpt-5") ||
		strings.Contains(m, "mimo")
}

// maybeStripMaxTokensForGateway removes max_tokens from an outgoing payload
// when the provider is cloudflare-gateway and the model is an o-series reasoning
// model. Cloudflare's gateway forwards to OpenAI, which rejects max_tokens for
// o-series; it accepts only max_completion_tokens (not yet supported here).
// floatPtr is a small helper that returns a pointer to a float64 value.
// Used to produce *float64 literals for model-ID-based defaults.
func floatPtr(v float64) *float64 { return &v }

// maxTokensFromContext reads a per-call max_tokens override set via
// ctxKeyMaxTokens (context.WithValue), mirroring applyGenerationParams'
// context-override pattern for temperature/top_p/top_k. Using context
// instead of a *GenericClient field avoids mutating shared client state that
// subsequent calls on the same client (e.g. the main coding loop reusing
// the same client as compaction) would inherit.
func maxTokensFromContext(ctx context.Context) (int, bool) {
	if ctx == nil {
		return 0, false
	}
	if v, ok := ctx.Value(ctxKeyMaxTokens).(int); ok && v > 0 {
		return v, true
	}
	return 0, false
}

func maybeStripMaxTokensForGateway(provider, model string, payload map[string]interface{}) {
	if provider != "cloudflare-gateway" {
		return
	}
	if isReasoningOnlyModel(model) {
		delete(payload, "max_tokens")
	}
}

func (c *GenericClient) GetProvider() string {
	return c.Provider
}

func (c *GenericClient) GetModel() string {
	return c.Model
}

func (c *GenericClient) isGoogleProvider() bool {
	return c.Provider == "google" || c.Provider == "google-vertex"
}

func (c *GenericClient) usesAnthropicMessagesAPI() bool {
	if c.Provider == "anthropic" {
		return true
	}
	// kakiit routes per-model on the gateway's declared x_kakiit_protocol
	// (same failure class as opencode-go: an Anthropic-protocol model posted
	// to /chat/completions 500s deterministically). Only the declared
	// anthropic-messages value routes here — the openai-* protocols stay on
	// the OpenAI path, and a missing/unknown protocol is refused by
	// kakiitProtocolGuard before any request is sent.
	if c.isKakiitProvider() {
		protocol, _ := kakiitModelProtocol(c.Model)
		return protocol == kakiitProtocolAnthropic
	}
	// opencode/opencode-go route per-model. models.dev declares each model's
	// protocol via `provider.npm`, and upstream OpenCode picks the transport
	// from it per model (packages/core/src/session/runner/model.ts). An
	// Anthropic-protocol model only answers at /v1/messages; sending it to
	// /v1/chat/completions fails — union-alpha returns HTTP 500 there.
	if c.Provider == "opencode-go" {
		if pkg, ok := ModelAPIPackageFromRegistry("opencode-go", c.Model); ok && pkg == modelsDevNpmAnthropic {
			return true
		}
	}
	if c.Provider == "opencode" || c.Provider == "opencode-go" {
		// Registry unavailable/stale (or an id models.dev hasn't annotated yet):
		// fall back to the known Anthropic-protocol ids. minimax-* is the
		// historical prefix rule; opencodeAnthropicMessagesModel covers the
		// newer exact-id cases.
		return strings.HasPrefix(c.Model, "minimax-") || opencodeAnthropicMessagesModel(c.Model)
	}
	baseURL := strings.ToLower(strings.TrimRight(c.BaseURL, "/"))
	return strings.HasSuffix(baseURL, "/anthropic") || strings.Contains(baseURL, "/anthropic/")
}

// opencodeAnthropicMessagesModel reports whether an opencode/opencode-go model
// id is served exclusively by the Anthropic Messages API when the models.dev
// `provider.npm` hint is unavailable (fresh install, stale/unreachable
// registry, or an id models.dev has not annotated yet). Keep in sync with
// models.dev; every entry must also work on /v1/messages, since routing a
// chat/completions-only id here would break it.
func opencodeAnthropicMessagesModel(model string) bool {
	switch model {
	case "union-alpha":
		return true
	}
	return false
}

func (c *GenericClient) Chat(messages []Message, tools []map[string]interface{}) (*Message, error) {
	return c.ChatWithContext(context.Background(), messages, tools)
}

// ChatWithContext is like Chat but honours ctx cancellation so that in-flight
// HTTP requests are interrupted when the caller's context is cancelled (e.g.
// when the user presses Escape).
func (c *GenericClient) ChatWithContext(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	// A local model is in use for as long as this request runs. The gateway's
	// idle sweeper reads that (discovery.BeginModelUse), so a model a chat is
	// talking to directly is never unloaded under it.
	if c.LocalModelID != "" {
		defer discovery.BeginModelUse(c.LocalModelID)()
	}

	// A user who submits the same input twice in a row, or a retried submit that
	// re-appends the tail, leaves identical user messages side by side at the end
	// of the transcript. Trim them here — the one place every transport (Anthropic,
	// chat/completions, Responses, Google, WebSocket) funnels through — so the
	// model sees the request once. The transcript keeps every message.
	//
	// This runs BEFORE redaction on purpose: redaction rewrites secrets to a
	// placeholder, so two genuinely different messages can become textually equal
	// after it, and collapsing those would silently drop a real user turn.
	messages = dedupeTrailingUserMessages(messages)
	messages = c.capImagesForWire(messages)

	// Chokepoint safety net: scan all messages for known-format secrets
	if c.Redaction != nil && c.Redaction.Enabled && c.Redaction.Registry != nil {
		var redactErr error
		messages, redactErr = c.applyRedactionSafetyNet(messages)
		if redactErr != nil {
			return nil, redactErr
		}
	}

	baseCtx := ctx
	perCallDelta := deltaCallbackFromContext(baseCtx)
	var lastErr error
	attempts := 0
	// kakiit: one X-Request-Id per turn, minted BEFORE the attempt loop so
	// every retry inside this turn reuses it. The gateway treats an id as
	// SINGLE-USE: a retry that reaches it after the first attempt was accepted
	// is refused with 409 duplicate_request_id (a replay cannot be answered
	// from cache, and re-executing would bill the upstream twice). That is the
	// intended fail-closed behaviour; kakiitUserFacingError explains it.
	if c.isKakiitProvider() {
		baseCtx = withKakiitRequestID(baseCtx, kakiitTurnRequestID())
	}
	for attempt := 0; ; attempt++ {
		if baseCtx.Err() != nil {
			return nil, contextCause(baseCtx)
		}
		attempts = attempt + 1
		// Track whether any delta was streamed to the UI during this attempt.
		// parseOpenAIChatCompletionsStream cannot return ErrNoResponseFromProvider
		// after emitting deltas (it only returns nil when content/toolCalls are
		// empty), but other retryable errors (e.g. mid-stream EOF) could occur
		// after partial deltas. Retrying after deltas would duplicate streamed
		// text in the transcript, so we gate retries on deltaEmitted.
		deltaEmitted := false
		callCtx := baseCtx
		if perCallDelta != nil {
			callCtx = withDeltaCallback(baseCtx, func(kind, text string) {
				deltaEmitted = true
				perCallDelta(kind, text)
			})
		}
		c.deltaMu.Lock()
		origDelta := c.OnDelta
		var myToken *int
		if perCallDelta == nil && origDelta != nil {
			myToken = new(int)
			c.OnDelta = func(kind, text string) {
				deltaEmitted = true
				origDelta(kind, text)
			}
			c.deltaWrapToken = myToken
		}
		c.deltaMu.Unlock()
		var (
			msg *Message
			err error
		)
		if c.usesAnthropicMessagesAPI() {
			msg, err = c.chatAnthropic(callCtx, messages, tools)
		} else if c.Provider == "copilot" {
			msg, err = c.chatCopilot(callCtx, messages, tools)
		} else if c.isGoogleProvider() {
			msg, err = c.chatGoogle(callCtx, messages, tools)
		} else if c.Provider == "claude-code" {
			msg, err = c.chatClaudeCode(callCtx, messages, tools)
		} else if c.Provider == "antigravity" {
			msg, err = c.chatAntigravity(callCtx, messages, tools)
		} else {
			msg, err = c.chatOpenAI(callCtx, messages, tools)
		}
		c.deltaMu.Lock()
		// Only restore if nothing else re-pointed OnDelta while we were
		// streaming (e.g. a concurrent ChatWithContext call on a shared
		// client) — otherwise this would clobber that caller's own wrapper.
		if myToken != nil && c.deltaWrapToken == myToken {
			c.OnDelta = origDelta
			c.deltaWrapToken = nil
		}
		c.deltaMu.Unlock()
		if err == nil {
			return msg, nil
		}
		lastErr = err

		if callCtx.Err() != nil {
			break
		}

		// Determine retry strategy for this error.
		is429 := isRateLimitError(err)
		isRetryable := isRetryableLLMError(err)
		if !isRetryable {
			break
		}
		// Do not retry if we already streamed partial content — retrying would
		// duplicate deltas already rendered in the UI. Most retryable errors
		// (timeouts, EOF) occur before any delta, so this gate is a safety net.
		// EXCEPTION: empty-response errors (ErrNoResponseFromOpenAIResponses /
		// ErrNoResponseFromProvider). Reasoning models on the Responses API
		// stream reasoning-summary deltas BEFORE any output text, so these
		// errors can arrive legitimately after deltas were emitted. The final
		// response contained no text and no tool calls, so only cosmetic
		// reasoning text can duplicate — worth retrying to avoid hard-failing
		// the turn. This is the documented invariant; do not "tighten" it
		// without also threading delta-kind through OnDelta call sites.
		if deltaEmitted && !is429 &&
			!errors.Is(err, ErrNoResponseFromProvider) && !errors.Is(err, ErrNoResponseFromOpenAIResponses) {
			break
		}

		maxRetries := llmMaxRetries
		if is429 {
			maxRetries = llmMaxRetries429
		}
		if attempt >= maxRetries {
			break
		}

		if is429 {
			delay := retryDelayFor429(lastErr, attempt)
			if c.RetryNotifier != nil {
				c.RetryNotifier(attempt, maxRetries, delay, lastErr)
			}
			if !llmRetryWait(callCtx, delay) {
				break
			}
		} else {
			delay := time.Duration(attempt+1) * llmRetryBaseDelay
			if c.RetryNotifier != nil {
				c.RetryNotifier(attempt, maxRetries, delay, lastErr)
			}
			if !llmRetryWait(callCtx, delay) {
				break
			}
		}
	}
	return nil, fmt.Errorf("llm request failed after %d attempt(s): %w", attempts, lastErr)
}

// providerStatusError carries the HTTP status from a provider chat response so
// retry classification can key on the status code instead of substring-matching
// the formatted message (whose body text previously influenced behavior).
type providerStatusError struct {
	Provider   string // exact literal used in today's message prefix
	Code       int
	Body       string
	RetryAfter time.Duration // parsed from Retry-After header, 0 if absent/invalid
}

func (e *providerStatusError) Error() string {
	return fmt.Sprintf("%s error (%d): %s", e.Provider, e.Code, e.Body)
}

// newProviderStatusError constructs a providerStatusError capturing Retry-After.
func newProviderStatusError(provider string, code int, body string, header http.Header) *providerStatusError {
	var ra time.Duration
	if header != nil {
		ra = parseRetryAfter(header.Get("Retry-After"))
	}
	return &providerStatusError{Provider: provider, Code: code, Body: body, RetryAfter: ra}
}

// parseRetryAfter parses a Retry-After header value. It supports both
// delta-seconds (integer seconds per RFC 7231, strict digits-only) and HTTP-date
// (e.g. "Fri, 31 Dec 1999 23:59:59 GMT").
// Returns 0 for empty, malformed, negative, past dates, or overflow.
func parseRetryAfter(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	// Strict digits-only per RFC 7231 Section 7.1.3: delta-seconds = 1*DIGIT
	isDigits := len(s) > 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			isDigits = false
			break
		}
	}
	if isDigits {
		secs, err := strconv.ParseInt(s, 10, 64)
		if err == nil {
			// Overflow guard: time.Duration is int64 nanoseconds; secs*1e9 must fit.
			const maxSecs = int64(1<<63-1) / int64(time.Second)
			if secs > maxSecs {
				return 60 * time.Second
			}
			if secs < 0 {
				return 0
			}
			d := time.Duration(secs) * time.Second
			return d
		}
		// Digits-only but ParseInt overflowed int64 -> cap to max useful backoff.
		return 60 * time.Second
	}
	if t, err := http.ParseTime(s); err == nil {
		d := time.Until(t)
		if d < 0 {
			return 0
		}
		return d
	}
	return 0
}

// isHostedSaturatedError reports whether err is the runinfra
// hosted_saturated_large_prompt concurrency deferral. The provider body
// contains "hosted_saturated_large_prompt" (or the shorter
// "hosted_saturated" prefix). Both typed and untyped errors are checked.
func isHostedSaturatedError(err error) bool {
	if err == nil {
		return false
	}
	var se *providerStatusError
	if errors.As(err, &se) {
		lower := strings.ToLower(se.Body)
		if strings.Contains(lower, "hosted_saturated_large_prompt") || strings.Contains(lower, "hosted_saturated") {
			return true
		}
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "hosted_saturated_large_prompt") || strings.Contains(lower, "hosted_saturated")
}

// retryDelayFor429 returns the backoff for a 429 error on the given attempt.
// Priority: Retry-After header > hosted_saturated exponential > normal linear.
// Hosted-saturated uses exponential doubling (3s * 2^attempt, capped 60s) to
// relieve the shared 64-concurrency saturation. Normal 429s keep the existing
// linear 3s→5s ramp.
func retryDelayFor429(err error, attempt int) time.Duration {
	var se *providerStatusError
	if errors.As(err, &se) && se.RetryAfter > 0 {
		d := se.RetryAfter
		if d > 60*time.Second {
			d = 60 * time.Second
		}
		return d
	}
	// Also check untyped errors that may carry a Retry-After-like hint in body
	// is not possible without header, so only hosted_saturated fallback here.
	if isHostedSaturatedError(err) {
		delay := 3 * time.Second * time.Duration(1<<attempt) // 3s,6s,12s,24s,48s
		if delay > 60*time.Second {
			delay = 60 * time.Second
		}
		return delay
	}
	delay := 3*time.Second + time.Duration(attempt)*400*time.Millisecond
	if delay > 5*time.Second {
		delay = 5 * time.Second
	}
	return delay
}

// isRateLimitError returns true when err is an HTTP 429 (Too Many Requests)
// error originating from any of the provider chat methods. Typed provider
// status errors (*providerStatusError) are classified by their Code; other
// errors fall back to detecting " (429)" in the formatted string, matching
// the historical "<provider> error (429): …" format.
func isRateLimitError(err error) bool {
	if err == nil {
		return false
	}
	var se *providerStatusError
	if errors.As(err, &se) {
		return se.Code == http.StatusTooManyRequests
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, " (429)")
}

// statusEndpointUnavailable is the non-standard HTTP 529 ("Endpoint is
// unavailable" / "overloaded") status. Go's net/http has no constant for it.
// Observed from the opencode-go gateway (2026-09-29):
//
//	opencode-go error (529): {"error":{"type":"server_error",
//	 "message":"Upstream request failed: Endpoint is unavailable."}}
//
// It is a capacity/availability signal of the same class as 503, so it belongs
// in isServerUnavailableError rather than in a body-text heuristic.
const statusEndpointUnavailable = 529

// isServerUnavailableError reports whether err is a typed provider status
// error with a transient server/gateway availability code that is safe to
// retry with short backoff: 500 (Internal Server Error), 502, 503, 504, and the
// non-standard 529 (Endpoint unavailable / overloaded).
//
// 500 is included deliberately (2026-09-18). Providers — opencode-go in
// particular — return a generic 500 "Internal server error" for transient
// upstream faults, and hard-failing the turn on the first one (`failed after
// 1 attempt(s)`) is worse than retrying. Some deterministic 500s do exist
// (e.g. the opencode-go per-model protocol-routing bug where an
// Anthropic-protocol model was posted to /v1/chat/completions); retrying
// those just spends the retry budget and surfaces the same error, which is
// acceptable — routing correctness is enforced separately in
// usesAnthropicMessagesAPI. The deltaEmitted gate in the retry loop still
// prevents duplicate streamed content, and empty-response errors keep their
// own retry semantics.
//
// 529 is included for the same reason (2026-09-29): it is emitted by the
// opencode-go gateway (and by Anthropic, as "overloaded_error") when the
// upstream endpoint is momentarily unavailable, and previously hard-failed
// the turn on the first attempt.
func isServerUnavailableError(err error) bool {
	var se *providerStatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout, statusEndpointUnavailable:
			return true
		}
	}
	return false
}

// isTransientTLSRecordError reports whether err is a TLS record-layer integrity
// failure that is worth retrying. The observed failure (2026-10-20) was:
//
//	llm request failed after 1 attempt(s): Post
//	"https://opencode.ai/zen/go/v1/messages": remote error: tls: bad record MAC
//
// It reached isRetryableLLMClientError as a *url.Error wrapping a
// *net.OpError{Op: "remote error"} whose Err is crypto/tls's unexported
// `alert` value. That type reports neither Timeout() nor Temporary(), and its
// text matches none of the generic arms below, so a single corrupted TLS record
// hard-failed the turn.
//
// "bad record MAC" means the AEAD tag did not verify: the bytes were corrupted
// in flight (a gateway or middlebox glitch, not a malformed request from us).
// The request is safe to re-send — the response is either delivered whole or
// not at all, and the deltaEmitted gate in the retry loop still refuses to
// re-send after partial streamed content, so retrying cannot duplicate output.
//
// Deliberately narrow: only this record-integrity alert. TLS *configuration*
// failures (certificate verification, "first record does not look like a TLS
// handshake", protocol-version or no-application-protocol mismatches) are
// permanent and fail identically on every attempt, so they must not match here.
func isTransientTLSRecordError(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "tls: bad record mac")
}

// isRetryableLLMClientError reports whether err represents a transient client /
// transport failure worth retrying. Typed provider status errors
// (*providerStatusError) are classified purely by their HTTP code via
// isRateLimitError / isServerUnavailableError in the callers, so they return
// false here regardless of body text — deliberate behavior change: a 5xx/4xx
// whose body text contains "timeout"/"eof" etc. no longer retries due to body
// text alone. The checks below apply only to non-typed errors.
func isRetryableLLMClientError(err error) bool {
	if err == nil {
		return false
	}
	var statusErr *providerStatusError
	if errors.As(err, &statusErr) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	if errors.Is(err, ErrNoResponseFromOpenAIResponses) || errors.Is(err, ErrNoResponseFromProvider) || errors.Is(err, errStreamStalled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) && (netErr.Timeout() || netErr.Temporary()) {
		return true
	}
	// DNS: a name-resolution failure is transient in practice — a resolver that
	// has not finished coming up, a VPN/Wi-Fi transition — but *net.DNSError for
	// NXDOMAIN reports neither Timeout() nor Temporary(), and "no such host"
	// matches none of the substrings below. It therefore classified as
	// permanent and skipped the retry budget entirely, turning a momentary
	// lookup failure into a hard-failed turn: agent-run-2 in
	// ses_2026-10-02-094643-b014b5ba lost eight minutes of sub-agent work to
	// `dial tcp: lookup opencode.ai: no such host` on a single attempt, while
	// `connection refused` — the same class of dial blip, caught by the text arm
	// — was retried llmMaxRetries times.
	//
	// Matched on the type, not the text, so an unrelated error that merely
	// mentions a hostname is unaffected. The cost when a hostname really is
	// wrong is llmMaxRetries wasted attempts (~1.5s at llmRetryBaseDelay); the
	// error still surfaces with its original cause. A mistyped host is not worth
	// optimising for at the price of a lost turn.
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return true
	}
	if isTransientTLSRecordError(err) {
		return true
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "timeout") || strings.Contains(lower, "timed out") || strings.Contains(lower, "connection reset") || strings.Contains(lower, "connection refused") || strings.Contains(lower, "eof") || strings.Contains(lower, "goaway") {
		return true
	}
	// HTTP/2 stream-level resets (golang.org/x/net/http2 StreamError, e.g.
	// "stream error: stream ID 3; INTERNAL_ERROR; received from peer") were
	// falling through as non-retryable because their text matches none of the
	// patterns above. Only the codes below are retried — they indicate a
	// server/transport-side condition (RFC 7540 §7). PROTOCOL_ERROR,
	// FRAME_SIZE_ERROR, and COMPRESSION_ERROR are deliberately excluded:
	// those indicate malformed data from this client, which would just fail
	// identically on retry.
	if strings.Contains(lower, "stream error: stream id") {
		return strings.Contains(lower, "internal_error") || strings.Contains(lower, "refused_stream") || strings.Contains(lower, "enhance_your_calm") || strings.Contains(lower, "connect_error")
	}
	return false
}

// isRetryableThinkingModeRequestError reports whether err is a typed provider
// status error rejecting a thinking-mode conversation because the assistant
// `reasoning_content` was not echoed back. The observed signature is an HTTP
// 400 from the opencode-go gateway whose body carries both the
// `reasoning_content` field name and the thinking-mode requirement:
//
//	{"error":{"type":"invalid_request_error","code":"invalid_request_error",
//	 "message":"Upstream request failed: [invalid_request_error] The
//	 `reasoning_content` in the thinking mode must be passed back to the API."}}
//
// A 400 is otherwise non-retryable (see TestStatusErrorBodyTextDoesNotCauseRetry),
// so this is a deliberately narrow exemption: the gateway re-validates
// conversation state on each attempt, so a retry can re-establish the reasoning
// continuity the first attempt missed. Budget/delay follow the non-429 path
// (llmMaxRetries attempts, llmRetryBaseDelay backoff). Requiring BOTH the field
// name and the thinking-mode phrasing keeps unrelated malformed-request 400s
// (including a body that merely names `reasoning_content`) failing fast.
func isRetryableThinkingModeRequestError(err error) bool {
	var se *providerStatusError
	if !errors.As(err, &se) || se.Code != http.StatusBadRequest {
		return false
	}
	lower := strings.ToLower(se.Body)
	if !strings.Contains(lower, "reasoning_content") {
		return false
	}
	return strings.Contains(lower, "passed back") || strings.Contains(lower, "thinking mode")
}

// isRetryablePromptRenderingError reports whether err is a typed provider
// status error where the opencode-go gateway failed to render the request into
// a prompt for the upstream model:
//
//	{"error":{"type":"invalid_request_error","message":"Upstream request failed:
//	 [prompt_rendering_failed] The request could not be rendered into a prompt
//	 for this model."}}
//
// A 400 is otherwise non-retryable, but this one comes from the upstream
// template step and is intermittent for an identical request, so it is a
// deliberately narrow exemption keyed on the `prompt_rendering_failed` code
// (same budget/delay as isRetryableThinkingModeRequestError).
func isRetryablePromptRenderingError(err error) bool {
	var se *providerStatusError
	if !errors.As(err, &se) || se.Code != http.StatusBadRequest {
		return false
	}
	return strings.Contains(strings.ToLower(se.Body), "prompt_rendering_failed")
}

// isRetryableLLMError is the single retryability policy shared by the main
// ChatWithContext retry loop and the auto-permission judge's outer retry loop.
// Keeping it in one place stops the two loops from drifting. Callers still
// consult isRateLimitError separately to pick the 429 budget/delay.
func isRetryableLLMError(err error) bool {
	return isRateLimitError(err) ||
		isServerUnavailableError(err) ||
		isRetryableLLMClientError(err) ||
		isRetryableThinkingModeRequestError(err) ||
		isRetryablePromptRenderingError(err)
}

// chatCopilot exchanges the stored GitHub OAuth token (held in APIKey) for a short-lived
// Copilot API token, then calls the Copilot chat completions endpoint with the headers
// the service requires.
func (c *GenericClient) chatCopilot(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	if c.APIKey == "" {
		return nil, fmt.Errorf("copilot: no github token configured (run /connect → GitHub Copilot)")
	}
	tokenCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	apiToken, err := auth.CopilotExchangeAPIToken(tokenCtx, c.APIKey)
	if err != nil {
		return nil, fmt.Errorf("copilot token exchange: %w", err)
	}

	url := c.BaseURL + "/chat/completions"
	openAIMessages, err := c.convertToOpenAIMessages(messages)
	if err != nil {
		return nil, err
	}
	payload := map[string]interface{}{
		"model":    c.Model,
		"messages": openAIMessages,
		"stream":   true,
	}
	c.applyGenerationParams(ctx, payload)
	if len(tools) > 0 {
		payload["tools"] = openAITools(tools)
	}
	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+apiToken)
	req.Header.Set("Editor-Version", "vscode/1.95.0")
	req.Header.Set("Editor-Plugin-Version", "copilot-chat/0.35.0")
	req.Header.Set("Copilot-Integration-Id", "vscode-chat")
	req.Header.Set("User-Agent", "GitHubCopilotChat/0.35.0")
	req.Header.Set("Openai-Intent", "conversation-panel")
	applyHarnessHeaders(req, "copilot")

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		msg := fmt.Sprintf("copilot error (%d): %s", resp.StatusCode, string(body))
		c.emitDebug("error", msg)
		return nil, newProviderStatusError("copilot", resp.StatusCode, string(body), resp.Header)
	}
	msg, usageRaw, err := parseOpenAIChatCompletionsStream(resp.Body, c.onDeltaContext(ctx), c.onUsage())
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("no response from copilot: %w", ErrNoResponseFromProvider)
	}
	if msg.Model == "" {
		msg.Model = c.Model
	}
	usage, err := usageForProvider("openai", usageRaw)
	if err != nil {
		return nil, err
	}
	msg.Usage = usage
	if usage != nil {
		msg.Spend = usage.Spend(msg.Model)
		usage.DebugLog(msg.Model, c.emitDebug)
	}
	return msg, nil
}

// chatGrokSubscription calls the grok.com OpenAI-compatible backend using a
// Grok subscription SSO token. The x.com session cookies are sent alongside the
// bearer token because grok.com requires them for subscription-backed access.
// The request/response shape is identical to the standard OpenAI chat
// completions API, so we reuse the same SSE parser as chatOpenAI.
func (c *GenericClient) chatGrokSubscription(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	url := c.BaseURL + "/chat/completions"

	openAIMessages, err := c.convertToOpenAIMessages(messages)
	if err != nil {
		return nil, err
	}

	payload := map[string]interface{}{
		"model":    c.Model,
		"messages": openAIMessages,
		"stream":   true,
	}
	c.applyGenerationParams(ctx, payload)
	if providerSupportsReasoningEffort(c.Provider) && c.ThinkingBudget > 0 {
		if c.Provider != "novita-ai" || ModelSupportsThinking(c.Model) {
			payload["reasoning_effort"] = reasoningEffortForBudget(c.ThinkingBudget)
		}
	}
	if len(tools) > 0 {
		payload["tools"] = openAITools(tools)
	}
	// Plugin params (e.g. subscription-specific overrides).
	if plugin, ok := providerplugin.Get("grok"); ok {
		for k, v := range plugin.RequestParams(providerplugin.RequestContext{}) {
			if v == nil {
				delete(payload, k)
			} else {
				payload[k] = v
			}
		}
	}
	applyHarnessPayload(payload, c.Provider)

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	if c.CookieAuthToken != "" && c.CookieCt0 != "" {
		req.Header.Set("Cookie", fmt.Sprintf("auth_token=%s; ct0=%s", c.CookieAuthToken, c.CookieCt0))
	}
	// Plugin headers (originator / User-Agent / session-id).
	if plugin, ok := providerplugin.Get("grok"); ok {
		for k, vs := range plugin.RequestHeaders(providerplugin.RequestContext{
			Provider:  c.Provider,
			Model:     c.Model,
			SessionID: os.Getenv("OPENCODE_SESSION_ID"),
		}) {
			req.Header[k] = vs
		}
	}
	applyHarnessHeaders(req, c.Provider)
	c.emitDebug("LLM", fmt.Sprintf("chatGrokSubscription: url=%s apiKey=%s model=%q", url, maskKey(c.APIKey), c.Model))

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, fmt.Errorf("Grok subscription session expired — run /connect to re-authenticate")
		}
		c.emitDebug("ERROR", fmt.Sprintf("chatGrokSubscription: status=%d apiKey=%s url=%s", resp.StatusCode, maskKey(c.APIKey), url))
		return nil, newProviderStatusError(c.Provider, resp.StatusCode, string(body), resp.Header)
	}

	msg, usageRaw, err := parseOpenAIChatCompletionsStream(resp.Body, c.onDeltaContext(ctx), c.onUsage())
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("no response from %s: %w", c.Provider, ErrNoResponseFromProvider)
	}
	if msg.Model == "" {
		msg.Model = c.Model
	}
	usage, err := usageForProvider(c.Provider, usageRaw)
	if err != nil {
		return nil, err
	}
	msg.Usage = usage
	if usage != nil {
		msg.Spend = usage.Spend(msg.Model)
		usage.DebugLog(msg.Model, c.emitDebug)
	}
	return msg, nil
}

func (c *GenericClient) chatOpenAI(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	if c.UseOAuth && c.Provider == "openai" {
		if plugin, ok := providerplugin.Get("openai"); ok && plugin.ModelAllowed(c.Model) {
			return c.chatOpenAIResponses(ctx, messages, tools)
		}
	}
	// kakiit routes per-model on the gateway's declared protocol. The guard
	// is FIRST: a model with no usable protocol must fail before any request
	// (never a silent default to chat/completions — the opencode-go lesson).
	if c.isKakiitProvider() {
		protocol, err := kakiitProtocolForModel(c.Model)
		if err != nil {
			return nil, err
		}
		if protocol == kakiitProtocolResponses {
			return c.chatOpenAIResponses(ctx, messages, tools)
		}
		// kakiitProtocolChat (and nothing else) falls through to the
		// chat/completions path below.
	}
	// opencode-go (and opencode) route Responses-only models through the OpenAI
	// Responses API, not chat/completions. These models only serve tool calls
	// correctly on the responses path; sending them to chat/completions is what
	// produced empty (GPT-5.6) or truncated/invalid (Muse Spark) tool-call
	// arguments.
	if (c.Provider == "opencode-go" || c.Provider == "opencode") && opencodeResponsesOnlyModel(c.Model) {
		return c.chatOpenAIResponses(ctx, messages, tools)
	}
	// Meta's Model API serves Muse models over the Responses API.
	if c.Provider == "meta" && isMuseModel(c.Model) {
		return c.chatOpenAIResponses(ctx, messages, tools)
	}
	if c.UseOAuth && c.Provider == "grok" {
		if plugin, ok := providerplugin.Get("grok"); ok && plugin.ModelAllowed(c.Model) {
			return c.chatGrokSubscription(ctx, messages, tools)
		}
	}
	// Use WebSocket transport if enabled for OpenAI
	if c.UseWebSocket && SupportsWebSocket(c.Provider) {
		return c.chatOpenAIWebSocket(ctx, messages, tools)
	}
	url := c.apiRoot() + "/chat/completions"

	openAIMessages, err := c.convertToOpenAIMessages(messages)
	if err != nil {
		return nil, err
	}

	payload := map[string]interface{}{
		"model":    c.requestModel(),
		"messages": openAIMessages,
		"stream":   true,
	}
	if maxTokens, ok := maxTokensFromContext(ctx); ok {
		payload["max_tokens"] = maxTokens
	}
	c.applyGenerationParams(ctx, payload)
	maybeStripMaxTokensForGateway(c.Provider, c.Model, payload)
	// Providers that hide the usage frame without an explicit opt-in: ask for
	// it so streamed calls still report tokens, prompt-cache hits
	// (usage.prompt_tokens_details.cached_tokens) and provider-reported cost.
	if providerNeedsStreamUsageOptIn(c.Provider) {
		payload["stream_options"] = map[string]interface{}{"include_usage": true}
	}
	if providerSupportsReasoningEffort(c.Provider) && c.ThinkingBudget > 0 {
		// Novita only accepts reasoning_effort on its reasoning-capable models
		// (e.g. tencent/hy3); gate on model detection so non-reasoning Novita
		// models never receive a param they would reject.
		if c.Provider != "novita-ai" || ModelSupportsThinking(c.Model) {
			payload["reasoning_effort"] = reasoningEffortForBudget(c.ThinkingBudget)
		}
	}
	if len(tools) > 0 {
		payload["tools"] = openAITools(tools)
	}
	applyHarnessPayload(payload, c.Provider)

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	c.setOpencodeSessionHeader(req)
	c.setOpenRouterAttributionHeaders(req)
	c.setKakiitHeaders(req)
	applyHarnessHeaders(req, c.Provider)
	c.emitDebug("LLM", fmt.Sprintf("chatOpenAI: url=%s apiKey=%s model=%q", url, maskKey(c.APIKey), c.Model))

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		c.emitDebug("ERROR", fmt.Sprintf("chatOpenAI: status=%d apiKey=%s url=%s", resp.StatusCode, maskKey(c.APIKey), url))
		return nil, newProviderStatusError(c.Provider, resp.StatusCode, string(body), resp.Header)
	}

	msg, usageRaw, err := parseOpenAIChatCompletionsStream(resp.Body, c.onDeltaContext(ctx), c.onUsage())
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("no response from %s: %w", c.Provider, ErrNoResponseFromProvider)
	}
	if msg.Model == "" {
		msg.Model = c.Model
	}
	usage, err := usageForProvider(c.Provider, usageRaw)
	if err != nil {
		return nil, err
	}
	msg.Usage = usage
	if usage != nil {
		msg.Spend = usage.Spend(msg.Model)
		usage.DebugLog(msg.Model, c.emitDebug)
	}
	return msg, nil
}

// chatGoogle speaks the Gemini Interactions API (v1beta/interactions).
// Unlike the OpenAI-compatible endpoint, this API uses an SSE format with
// explicit event types (interaction.created, step.start, step.delta,
// step.stop, interaction.completed) and requires thought signatures to be
// preserved across turns for reasoning continuity.
func (c *GenericClient) chatGoogle(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	url := c.BaseURL
	if url == "" {
		url = "https://generativelanguage.googleapis.com/v1beta/interactions"
	} else {
		// Allow user-supplied base URL; strip trailing /openai if present
		// (the OpenAI-compatible endpoint prefix) and ensure we reach the
		// Interactions API at /v1beta/interactions.
		url = strings.TrimRight(url, "/")
		url = strings.TrimSuffix(url, "/openai")
		if !strings.HasSuffix(url, "/interactions") {
			// Avoid duplicating /v1beta if the base URL already includes it
			// (e.g. "https://generativelanguage.googleapis.com/v1beta" after
			// stripping the default OpenAI-compat suffix).
			if strings.HasSuffix(url, "/v1beta") {
				url += "/interactions"
			} else {
				url += "/v1beta/interactions"
			}
		}
	}

	// Convert ocode messages to Interactions API input steps.
	inputSteps, err := c.convertToGoogleSteps(messages)
	if err != nil {
		return nil, fmt.Errorf("google: convert steps: %w", err)
	}

	payload := map[string]interface{}{
		"model":  c.Model,
		"input":  inputSteps,
		"stream": true,
	}

	if len(tools) > 0 {
		payload["tools"] = googleTools(tools)
	}

	// Build generation_config
	genConfig := map[string]interface{}{}
	c.applyGenerationParams(ctx, genConfig)
	if c.ThinkingBudget > 0 {
		genConfig["thinking_level"] = googleThinkingLevel(c.ThinkingBudget)
	}
	if len(genConfig) > 0 {
		payload["generation_config"] = genConfig
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("x-goog-api-key", c.APIKey)
	}
	c.setOpencodeSessionHeader(req)
	c.setSessionAffinityHeaders(req)
	applyHarnessHeaders(req, c.Provider)
	c.emitDebug("LLM", fmt.Sprintf("chatGoogle: url=%s model=%q", url, c.Model))

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		c.emitDebug("ERROR", fmt.Sprintf("chatGoogle: status=%d url=%s", resp.StatusCode, url))
		return nil, newProviderStatusError(c.Provider, resp.StatusCode, string(body), resp.Header)
	}

	msg, usageRaw, err := parseGoogleInteractionsStream(resp.Body, c.onDeltaContext(ctx), c.onUsage())
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("no response from %s: %w", c.Provider, ErrNoResponseFromProvider)
	}
	if msg.Model == "" {
		msg.Model = c.Model
	}
	usage, err := usageForProvider(c.Provider, usageRaw)
	if err != nil {
		return nil, err
	}
	msg.Usage = usage
	if usage != nil {
		msg.Spend = usage.Spend(msg.Model)
		usage.DebugLog(msg.Model, c.emitDebug)
	}
	return msg, nil
}

// convertToGoogleSteps converts ocode Message history into the Interactions API
// input Step array. Each ocode Message may map to one or more Steps:
//
//	assistant + ReasoningContent + Signature → thought step (with signature)
//	assistant + Content → model_output step
//	assistant + ToolCalls → function_call steps
//	user → user_input step(s)
//	tool → function_result step
func (c *GenericClient) convertToGoogleSteps(messages []Message) ([]map[string]interface{}, error) {
	messages = dropDuplicateAssistantToolCalls(messages)
	var steps []map[string]interface{}

	for _, m := range messages {
		switch m.Role {
		case "system":
			// System instructions are handled as system_instruction in the request,
			// not as input steps. Skip them here.
			continue

		case "user":
			content := buildGoogleContent(m)
			steps = append(steps, map[string]interface{}{
				"type":    "user_input",
				"content": content,
			})

		case "assistant":
			// Emit thought step first if we have reasoning content and a signature.
			if m.ReasoningContent != "" {
				thoughtContent := []map[string]interface{}{
					{"type": "text", "text": m.ReasoningContent},
				}
				step := map[string]interface{}{
					"type":    "thought",
					"summary": thoughtContent,
				}
				if m.Signature != "" {
					step["signature"] = m.Signature
				}
				steps = append(steps, step)
			}

			// Emit model_output step for text content.
			if m.Content != "" {
				steps = append(steps, map[string]interface{}{
					"type": "model_output",
					"content": []map[string]interface{}{
						{"type": "text", "text": m.Content},
					},
				})
			}

			// Emit function_call steps for tool calls.
			for _, tc := range m.ToolCalls {
				var args interface{}
				if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
					args = map[string]interface{}{}
				}
				step := map[string]interface{}{
					"type":      "function_call",
					"id":        tc.ID,
					"name":      tc.Function.Name,
					"arguments": args,
				}
				if tc.Signature != "" {
					step["signature"] = tc.Signature
				}
				steps = append(steps, step)
			}

		case "tool":
			// Gemini Interactions API expects result as content array.
			result := []map[string]interface{}{
				{"type": "text", "text": m.Content},
			}
			step := map[string]interface{}{
				"type":    "function_result",
				"call_id": m.ToolID,
				"result":  result,
			}
			// Include tool name if available (optional but helpful).
			for _, tc := range msgToolCalls(messages, m.ToolID) {
				step["name"] = tc.Function.Name
				break
			}
			steps = append(steps, step)
		}
	}

	return steps, nil
}

// msgToolCalls searches the messages slice for a tool call that matches the given
// tool ID, returning all matching tool calls (typically one). Used to look up
// the function name when constructing function_result steps.
func msgToolCalls(messages []Message, toolID string) []ToolCall {
	var calls []ToolCall
	for _, m := range messages {
		for _, tc := range m.ToolCalls {
			if tc.ID == toolID {
				calls = append(calls, tc)
			}
		}
	}
	return calls
}

// buildGoogleContent creates the content array for a user step, handling images.
func buildGoogleContent(m Message) []map[string]interface{} {
	var content []map[string]interface{}
	if m.Content != "" {
		content = append(content, map[string]interface{}{
			"type": "text",
			"text": m.Content,
		})
	}
	for _, img := range m.Images {
		content = append(content, map[string]interface{}{
			"type":     "image",
			"data":     img.Data,
			"mimeType": img.MIMEType,
		})
	}
	return content
}

// googleStreamEvent is a raw SSE frame from the Interactions API.
type googleStreamEvent struct {
	Event string
	Data  json.RawMessage
}

// parseGoogleSSE reads the Interactions API SSE stream and returns a channel
// of typed events.
func parseGoogleSSE(body io.Reader, out chan<- googleStreamEvent) {
	defer close(out)
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	var currentEvent string
	var dataBuf strings.Builder
	done := false

	flushData := func() {
		if dataBuf.Len() > 0 {
			out <- googleStreamEvent{
				Event: currentEvent,
				Data:  json.RawMessage(dataBuf.String()),
			}
			dataBuf.Reset()
		}
	}

	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			flushData()
			currentEvent = strings.TrimPrefix(line, "event: ")
		} else if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")
			if data == "[DONE]" {
				flushData()
				done = true
				break
			}
			dataBuf.WriteString(data)
		} else if line == "" {
			flushData()
			currentEvent = ""
		}
	}
	if err := scanner.Err(); err != nil {
		log.Printf("google SSE scanner error: %v", err)
	}
	flushData()
	_ = done
}

// stepAccum accumulates data for a single Interactions API step during streaming.
type stepAccum struct {
	typ         string
	text        strings.Builder
	thoughtText strings.Builder
	signature   string
	callID      string
	callName    string
	callArgs    strings.Builder
	isError     bool
}

// parseGoogleInteractionsStream parses the Gemini Interactions API SSE stream
// and assembles a single assistant Message from the steps.
func parseGoogleInteractionsStream(body io.Reader, onDelta func(kind, text string), onUsage func(inputTokens, outputTokens int64)) (*Message, json.RawMessage, error) {
	eventCh := make(chan googleStreamEvent, 64)
	crashguard.Go(func() { parseGoogleSSE(body, eventCh) })

	msg := &Message{Role: "assistant"}

	// Per-step accumulators
	var currentStep *stepAccum
	var usageRaw json.RawMessage

	for evt := range eventCh {
		switch evt.Event {
		case "interaction.created":
			// Extract model name from the interaction object.
			var created struct {
				Interaction struct {
					Model string `json:"model"`
				} `json:"interaction"`
			}
			if json.Unmarshal(evt.Data, &created) == nil && created.Interaction.Model != "" {
				msg.Model = created.Interaction.Model
			}

		case "step.start":
			if currentStep != nil {
				finalizeStep(msg, currentStep, onDelta)
			}
			var start struct {
				Index int                    `json:"index"`
				Step  map[string]interface{} `json:"step"`
			}
			if err := json.Unmarshal(evt.Data, &start); err != nil {
				continue
			}
			stepType, _ := start.Step["type"].(string)
			currentStep = &stepAccum{typ: stepType}

			// Extract signature from thought or function_call steps.
			// Gemini attaches signatures to these step types for reasoning
			// continuity across multi-turn tool-calling interactions.
			if stepType == "thought" || stepType == "function_call" {
				if sig, ok := start.Step["signature"].(string); ok {
					currentStep.signature = sig
				}
			}
			// function_call steps carry the tool name and call id in the
			// step.start frame; arguments stream later via arguments_delta.
			// Without capturing these here the finalized tool call has an
			// empty name and the agent rejects it ("tool \"\" is not allowed").
			if stepType == "function_call" {
				if name, ok := start.Step["name"].(string); ok {
					currentStep.callName = name
				}
				if id, ok := start.Step["id"].(string); ok {
					currentStep.callID = id
				}
			}
			// thought steps may have initial summary content embedded.
			if stepType == "thought" {
				_ = start.Step["summary"] // processed via deltas
			}

		case "step.delta":
			if currentStep == nil {
				continue
			}
			// The delta payload has a "type" discriminator in a nested structure.
			// We need to extract the delta object and dispatch by its type field.
			var deltaFrame struct {
				Index int             `json:"index"`
				Delta json.RawMessage `json:"delta"`
			}
			if err := json.Unmarshal(evt.Data, &deltaFrame); err != nil {
				continue
			}

			// Determine delta type from the raw delta object.
			var deltaType struct {
				Type string `json:"type"`
			}
			if err := json.Unmarshal(deltaFrame.Delta, &deltaType); err != nil {
				continue
			}

			switch deltaType.Type {
			case "text":
				var td struct {
					Text string `json:"text"`
				}
				if json.Unmarshal(deltaFrame.Delta, &td) == nil {
					currentStep.text.WriteString(td.Text)
					if onDelta != nil {
						onDelta("text", td.Text)
					}
				}

			case "thought_summary":
				var tsd struct {
					Content struct {
						Text string `json:"text"`
					} `json:"content"`
				}
				if json.Unmarshal(deltaFrame.Delta, &tsd) == nil {
					currentStep.thoughtText.WriteString(tsd.Content.Text)
					if onDelta != nil {
						onDelta("reasoning", tsd.Content.Text)
					}
				}

			case "thought_signature":
				var tsig struct {
					Signature string `json:"signature"`
				}
				if json.Unmarshal(deltaFrame.Delta, &tsig) == nil {
					currentStep.signature = tsig.Signature
				}

			case "arguments_delta":
				var ad struct {
					Arguments string `json:"arguments"`
				}
				if json.Unmarshal(deltaFrame.Delta, &ad) == nil {
					currentStep.callArgs.WriteString(ad.Arguments)
					if onDelta != nil {
						onDelta("text", ad.Arguments) // emit tool arguments as text
					}
				}
			}

		case "step.stop":
			if currentStep != nil {
				finalizeStep(msg, currentStep, onDelta)
				currentStep = nil
			}

		case "interaction.completed":
			// Extract usage from the interaction object.
			var completed struct {
				Interaction struct {
					Usage json.RawMessage `json:"usage"`
				} `json:"interaction"`
			}
			if json.Unmarshal(evt.Data, &completed) == nil && len(completed.Interaction.Usage) > 0 {
				usageRaw = completed.Interaction.Usage
				if onUsage != nil {
					var u struct {
						InputTokens  int64 `json:"total_input_tokens"`
						OutputTokens int64 `json:"total_output_tokens"`
					}
					if err := json.Unmarshal(usageRaw, &u); err == nil {
						if u.InputTokens > 0 || u.OutputTokens > 0 {
							onUsage(u.InputTokens, u.OutputTokens)
						}
					}
				}
			}

		case "error":
			var errEvt struct {
				Error struct {
					Code    int    `json:"code"`
					Message string `json:"message"`
					Status  string `json:"status"`
				} `json:"error"`
			}
			if json.Unmarshal(evt.Data, &errEvt) == nil {
				return nil, nil, fmt.Errorf("google api error: %s (code=%d, status=%s)", errEvt.Error.Message, errEvt.Error.Code, errEvt.Error.Status)
			}
		}
	}

	// If no content and no tool calls, this is an empty heartbeat.
	if msg.Content == "" && msg.ReasoningContent == "" && len(msg.ToolCalls) == 0 {
		return nil, nil, nil
	}
	return msg, usageRaw, nil
}

// finalizeStep accumulates a completed step's data into the result Message.
func finalizeStep(msg *Message, step *stepAccum, onDelta func(kind, text string)) {
	switch step.typ {
	case "thought":
		if step.thoughtText.Len() > 0 {
			if msg.ReasoningContent != "" {
				msg.ReasoningContent += "\n"
			}
			msg.ReasoningContent += step.thoughtText.String()
		}
		if step.signature != "" {
			msg.Signature = step.signature
		}

	case "model_output":
		msg.Content += step.text.String()

	case "function_call":
		args := step.callArgs.String()
		if args == "" {
			args = "{}"
		} else if !json.Valid([]byte(args)) {
			// Fragments didn't assemble; attempt to fix by wrapping.
			if !strings.HasPrefix(args, "{") {
				args = "{" + args
			}
			if !strings.HasSuffix(args, "}") {
				args += "}"
			}
			if !json.Valid([]byte(args)) {
				args = "{}"
			}
		}
		tc := ToolCall{
			ID:   step.callID,
			Type: "function",
			Function: struct {
				Name      string `json:"name"`
				Arguments string `json:"arguments"`
			}{
				Name:      step.callName,
				Arguments: args,
			},
		}
		if step.signature != "" {
			tc.Signature = step.signature
		}
		msg.ToolCalls = append(msg.ToolCalls, tc)
	}
}

// streamToolCall is a tool call under construction, tagged with the stream
// index it arrived on so the assembled calls can be restored to index order.
// Two calls may share an index; see the split in
// parseOpenAIChatCompletionsStream.
type streamToolCall struct {
	call  *ToolCall
	index int
}

// duplicateTopLevelKey reports the first repeated top-level object key in a
// JSON argument string together with the two conflicting values, or ("", "",
// "") if there is none. The values come back as raw JSON so the caller can
// quote them back to the model exactly as it wrote them.
//
// encoding/json treats duplicate keys as valid and resolves them last-wins, so
// nothing else in the pipeline notices: json.Valid passes, Unmarshal succeeds,
// and the tool runs against a value the model never settled on.
func duplicateTopLevelKey(args string) (key, first, second string) {
	dec := json.NewDecoder(strings.NewReader(args))
	tok, err := dec.Token()
	if err != nil {
		// Not decodable as a token stream, i.e. not valid JSON. Reporting that
		// belongs to the caller's own validity check, not here.
		return "", "", ""
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return "", "", "" // not an object; no top-level keys to repeat
	}
	seen := map[string]string{}
	// Decode consumes each value whole, nested objects and arrays included, so
	// every token read here is a top-level key (or the closing brace, which
	// ends More()). No depth tracking is needed.
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return "", "", ""
		}
		k, ok := tok.(string)
		if !ok {
			return "", "", ""
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return "", "", ""
		}
		if prev, dup := seen[k]; dup {
			return k, prev, string(value)
		}
		seen[k] = string(value)
	}
	return "", "", ""
}

// duplicateKeySkipError returns the skip-error for tool-call arguments that
// repeat a top-level JSON key, or nil when they are clean. Two call sites
// share it deliberately: handleToolCallWithContext (the funnel every
// dispatched call reaches) and the in-batch DAG dispatch closure, which must
// check BEFORE dagContextFrom re-marshals args through taskToolParams —
// encoding/json resolves duplicate keys last-wins during that round-trip, so
// an unchecked closure would hand the funnel clean JSON and run a value the
// model never settled on.
func duplicateKeySkipError(args json.RawMessage) error {
	if key, first, second := duplicateTopLevelKey(string(args)); key != "" {
		return fmt.Errorf("call skipped, nothing ran: arguments set %q twice, to %s and then to %s. Re-issue this call once, with a single value for %q", key, first, second, key)
	}
	return nil
}

// parseOpenAIChatCompletionsStream parses a Server-Sent Events stream in the
// OpenAI chat-completions format and returns the assembled assistant Message
// plus the raw usage payload (last `data:` line with non-empty usage). Used by
// both chatOpenAI and chatCopilot since Copilot speaks the same dialect.
//
// SSE chunk shape (abridged):
//
//	{"choices":[{"delta":{"role":"assistant","content":"hi","reasoning_content":"…",
//	  "tool_calls":[{"index":0,"id":"…","function":{"name":"…","arguments":"…"}}]}}],
//	 "model":"…","usage":{…}}
//
// Tool call arguments are streamed as partial JSON fragments, concatenated by
// the per-choice `tool_calls[i].index`.
func parseOpenAIChatCompletionsStream(body io.Reader, onDelta func(kind, text string), onUsage func(inputTokens, outputTokens int64)) (*Message, json.RawMessage, error) {
	msg := &Message{Role: "assistant"}
	// Accumulated in arrival order. A map keyed on index alone cannot represent
	// two calls that share an index, which providers do emit — see the split
	// below. curByIdx holds the call currently open at each index.
	var streamed []*streamToolCall
	curByIdx := map[int]*streamToolCall{}
	var usageRaw json.RawMessage
	thinkSplitter := inlineThinkingSplitter{}

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					Role             string `json:"role"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage json.RawMessage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Model != "" && msg.Model == "" {
			msg.Model = chunk.Model
		}
		if len(chunk.Usage) > 0 && string(chunk.Usage) != "null" {
			usageRaw = chunk.Usage
			if onUsage != nil {
				var usage struct {
					PromptTokens     *int64 `json:"prompt_tokens"`
					CompletionTokens *int64 `json:"completion_tokens"`
				}
				if err := json.Unmarshal(chunk.Usage, &usage); err == nil {
					in, out := int64(0), int64(0)
					if usage.PromptTokens != nil {
						in = *usage.PromptTokens
					}
					if usage.CompletionTokens != nil {
						out = *usage.CompletionTokens
					}
					if in > 0 || out > 0 {
						onUsage(in, out)
					}
				}
			}
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		ch := chunk.Choices[0]
		hasExplicitReasoning := ch.Delta.ReasoningContent != "" || ch.Delta.Reasoning != ""
		if ch.Delta.Content != "" {
			if hasExplicitReasoning {
				msg.Content += ch.Delta.Content
				if onDelta != nil {
					onDelta("text", ch.Delta.Content)
				}
			} else {
				for _, part := range thinkSplitter.Feed(ch.Delta.Content) {
					if part.text == "" {
						continue
					}
					if part.kind == "reasoning" {
						msg.ReasoningContent += part.text
					} else {
						msg.Content += part.text
					}
					if onDelta != nil {
						onDelta(part.kind, part.text)
					}
				}
			}
		}
		// Some providers stream reasoning under `reasoning_content` (DeepSeek,
		// official OpenAI for o-series via chat/completions). Others use
		// `reasoning` (Grok 4 family). Accept both.
		reasoning := ch.Delta.ReasoningContent
		if reasoning == "" {
			reasoning = ch.Delta.Reasoning
		}
		if reasoning != "" {
			msg.ReasoningContent += reasoning
			if onDelta != nil {
				onDelta("reasoning", reasoning)
			}
		}
		for _, tc := range ch.Delta.ToolCalls {
			open, ok := curByIdx[tc.Index]
			// A delta bearing a DIFFERENT non-empty id opens a new call even at
			// the same index. Some providers repeat or reset index across
			// parallel calls; keying on index alone concatenated two calls'
			// argument fragments into one string, which stayed valid JSON with
			// duplicate keys and executed last-wins — running a call the model
			// never made and silently dropping the other. The id is the one
			// field every provider must get right, since tool results are
			// correlated by it. Comparing against the id already seen (rather
			// than merely "an id is present") keeps providers that echo the
			// same id on every fragment as a single call.
			if ok && tc.ID != "" && open.call.ID != "" && tc.ID != open.call.ID {
				ok = false
			}
			if !ok {
				open = &streamToolCall{call: &ToolCall{Type: "function"}, index: tc.Index}
				curByIdx[tc.Index] = open
				streamed = append(streamed, open)
			}
			existing := open.call
			if tc.ID != "" {
				existing.ID = tc.ID
			}
			if tc.Type != "" {
				existing.Type = tc.Type
			}
			if tc.Function.Name != "" {
				existing.Function.Name = tc.Function.Name
			}
			if tc.Function.Arguments != "" {
				existing.Function.Arguments += tc.Function.Arguments
			}
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, nil, fmt.Errorf("openai stream error: SSE line exceeded 16MB buffer (likely huge reasoning block): %w", err)
		}
		return nil, nil, fmt.Errorf("openai stream error: %w", err)
	}
	for _, part := range thinkSplitter.Flush() {
		if part.text == "" {
			continue
		}
		if part.kind == "reasoning" {
			msg.ReasoningContent += part.text
		} else {
			msg.Content += part.text
		}
		if onDelta != nil {
			onDelta(part.kind, part.text)
		}
	}
	// Stable sort by index preserves the previous index ordering for
	// well-behaved providers while keeping arrival order among calls that share
	// one index, which a plain index sort cannot express.
	sort.SliceStable(streamed, func(i, j int) bool { return streamed[i].index < streamed[j].index })
	for _, s := range streamed {
		tc := *s.call
		// Malformed (non-empty but unparseable) arguments are fatal: executing
		// them would run a tool call the model did not actually express.
		//
		// An ABSENT/empty arguments field is not malformed — it is what
		// OpenAI-compatible providers emit for a zero-parameter tool
		// (`todoread`, `plan_exit` both declare `properties: {}`), and
		// providers differ on whether they send "{}" or omit the field. It is
		// normalized to "{}" here. Failing the whole response on it would end
		// the turn outright: this error matches nothing in
		// isRetryableLLMClientError, so Chat's retry loop breaks immediately
		// rather than retrying as the previous comment claimed. Empty-argument
		// hazards are caught where they matter — e.g. exec.go rejects an empty
		// bash command.
		if strings.TrimSpace(tc.Function.Arguments) == "" {
			tc.Function.Arguments = "{}"
		} else if !json.Valid([]byte(tc.Function.Arguments)) {
			return nil, nil, fmt.Errorf("openai: invalid tool call arguments for %s (id=%s, %d bytes)", tc.Function.Name, tc.ID, len(tc.Function.Arguments))
		}
		// Duplicate top-level keys are NOT rejected here. json.Valid accepts
		// them and encoding/json resolves them last-wins, so they do need
		// catching — but failing the response would end the turn outright (this
		// error matches nothing in isRetryableLLMClientError), leaving the model
		// no way to learn what was wrong. The check runs at the dispatch site
		// instead, where the call can be skipped and the conflict returned as a
		// tool result the model can act on. See handleToolCallWithContext.
		msg.ToolCalls = append(msg.ToolCalls, tc)
	}
	// Skip empty keep-alive / heartbeat chunks: some providers send a `data:`
	// frame with no content, reasoning, or tool calls just to keep the SSE
	// connection alive. Returning (nil, nil, nil) lets the caller treat this
	// as "no response" without surfacing it as an error.
	if msg.Content == "" && msg.ReasoningContent == "" && len(msg.ToolCalls) == 0 {
		return nil, nil, nil
	}
	return msg, usageRaw, nil
}

type inlineDeltaPart struct {
	kind string
	text string
}

type inlineThinkingSplitter struct {
	inThinking bool
	carry      string
}

var (
	inlineThinkOpenTags  = []string{"<thinking>", "<think>", "<thought>"}
	inlineThinkCloseTags = []string{"</thinking>", "</think>", "</thought>"}
)

func (s *inlineThinkingSplitter) Feed(fragment string) []inlineDeltaPart {
	data := s.carry + fragment
	s.carry = ""
	if data == "" {
		return nil
	}
	parts := make([]inlineDeltaPart, 0, 4)
	for len(data) > 0 {
		if s.inThinking {
			idx, tagLen := firstTagIndex(data, inlineThinkCloseTags)
			if idx >= 0 {
				if idx > 0 {
					parts = append(parts, inlineDeltaPart{kind: "reasoning", text: data[:idx]})
				}
				data = data[idx+tagLen:]
				s.inThinking = false
				continue
			}
			safeLen := len(data) - (len("</thinking>") - 1)
			if safeLen > 0 {
				parts = append(parts, inlineDeltaPart{kind: "reasoning", text: data[:safeLen]})
				s.carry = data[safeLen:]
				break
			}
			s.carry = data
			break
		}

		idx, tagLen := firstTagIndex(data, inlineThinkOpenTags)
		if idx >= 0 {
			if idx > 0 {
				parts = append(parts, inlineDeltaPart{kind: "text", text: data[:idx]})
			}
			data = data[idx+tagLen:]
			s.inThinking = true
			continue
		}
		safeLen := len(data) - (len("<thinking>") - 1)
		if safeLen > 0 {
			parts = append(parts, inlineDeltaPart{kind: "text", text: data[:safeLen]})
			s.carry = data[safeLen:]
			break
		}
		s.carry = data
		break
	}
	return parts
}

func (s *inlineThinkingSplitter) Flush() []inlineDeltaPart {
	if s.carry == "" {
		return nil
	}
	kind := "text"
	if s.inThinking {
		kind = "reasoning"
	}
	out := []inlineDeltaPart{{kind: kind, text: s.carry}}
	s.carry = ""
	return out
}

func firstTagIndex(s string, tags []string) (idx int, tagLen int) {
	best := -1
	bestLen := 0
	for _, tag := range tags {
		i := strings.Index(s, tag)
		if i < 0 {
			continue
		}
		if best == -1 || i < best || (i == best && len(tag) > bestLen) {
			best = i
			bestLen = len(tag)
		}
	}
	if best < 0 {
		return -1, 0
	}
	return best, bestLen
}

// hasToolResultBlock reports whether any block in the content slice is a tool_result.
// Used to prevent merging tool_result user messages with text user messages, which
// strict Anthropic-compatible providers (e.g. Minimax) reject.
func hasToolResultBlock(content []interface{}) bool {
	for _, b := range content {
		bm, ok := b.(map[string]interface{})
		if !ok {
			continue
		}
		if btype, _ := bm["type"].(string); btype == "tool_result" {
			return true
		}
	}
	return false
}

// googleTools converts the ocode generic tool descriptors into the Gemini
// Interactions API tool format. Each tool gets flattened: name/description/
// parameters (or input_schema) are hoisted from the nested function object.
func googleTools(tools []map[string]interface{}) []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(tools))
	for _, t := range tools {
		if t["type"] == "function" {
			// Flatten "function" wrapper: extract inner fields.
			if fn, ok := t["function"].(map[string]interface{}); ok {
				gt := map[string]interface{}{
					"type": "function",
					"name": fn["name"],
				}
				if desc, ok := fn["description"]; ok {
					gt["description"] = desc
				}
				if params, ok := fn["parameters"]; ok {
					gt["parameters"] = params
				} else if schema, ok := fn["input_schema"]; ok {
					gt["parameters"] = schema
				}
				out = append(out, gt)
				continue
			}
		}
		// Already flat (name/description at top level).
		gt := map[string]interface{}{
			"type": "function",
			"name": t["name"],
		}
		if desc, ok := t["description"]; ok {
			gt["description"] = desc
		}
		if params, ok := t["parameters"]; ok {
			gt["parameters"] = params
		} else if schema, ok := t["input_schema"]; ok {
			gt["parameters"] = schema
		}
		out = append(out, gt)
	}
	return out
}

func openAITools(tools []map[string]interface{}) []map[string]interface{} {
	openAITools := make([]map[string]interface{}, 0, len(tools))
	for _, t := range tools {
		if t["type"] == "function" {
			openAITools = append(openAITools, t)
			continue
		}
		openAITools = append(openAITools, map[string]interface{}{
			"type":     "function",
			"function": t,
		})
	}
	return openAITools
}

// requiresJSONObjectArguments returns true for providers whose OpenAI-compatible
// API rejects tool call arguments as a JSON-encoded string and requires them as
// a parsed JSON object instead (e.g. Alibaba DashScope).
func requiresJSONObjectArguments(provider string) bool {
	return provider == "alibaba" ||
		provider == "alibaba-coding"
}

// isGLMModel reports whether the model is a Zhipu/Z.AI GLM model. GLM's
// OpenAI-compatible endpoint is stricter than OpenAI: it emits reasoning_content
// in responses but rejects it as a request field, and it rejects an empty-string
// content on an assistant message that carries tool_calls (error 1214,
// "messages parameter is illegal"). Detected by model name since GLM is served
// through several providers (openrouter, z-ai, ...).
func isGLMModel(model string) bool {
	return strings.Contains(strings.ToLower(model), "glm")
}

// providerSupportsReasoningEffort returns true for providers that accept the
// OpenAI-style reasoning_effort parameter to enable/control chain-of-thought.
func providerSupportsReasoningEffort(provider string) bool {
	return provider == "openai" ||
		provider == "openrouter" ||
		provider == "google" ||
		provider == "novita-ai" ||
		provider == "grok" ||
		strings.HasPrefix(provider, "xiaomi")
}

// streamUsageOptInProviders lists OpenAI-compatible providers whose streamed
// /chat/completions endpoint forwards the usage frame only when the request
// opts in with stream_options.include_usage (standard OpenAI semantics).
// Without the opt-in these providers stream content fine but report no usage
// at all — no prompt/completion tokens, no
// usage.prompt_tokens_details.cached_tokens, no provider-reported cost — so
// prompt-cache hit visibility and spend tracking silently vanish for every
// streamed call, even though the provider's server-side prefix caching keeps
// working. runinfra is the verified member: its streaming docs state the
// usage frame "is forwarded to you only when your request carried
// stream_options.include_usage: true", and its cache cookbook relies on
// usage.prompt_tokens_details.cached_tokens to read hit rates. The list is an
// explicit allowlist on purpose: runinfra-style gateways reject unknown
// request parameters with 400 hosted_parameter_not_supported (they reject
// prompt_cache_key / prompt_cache_options / prompt_cache_retention this way),
// so stream_options must only be sent to providers verified to accept it.
// Extend only after verifying a provider accepts the field.
var streamUsageOptInProviders = map[string]bool{
	"runinfra": true,
	// ollama.com cloud (ollama-cloud) follows standard OpenAI semantics: the
	// streamed response hides the usage frame entirely without the opt-in
	// (verified 2026-09-15 with a live probe — with stream_options the final
	// empty-choices chunk carries prompt_tokens_details.cached_tokens; without
	// it, zero usage frames). Without the opt-in the TUI sidebar/status token
	// counters show n/a and usage records never persist for every
	// ollama-cloud model.
	"ollama-cloud": true,
}

// providerNeedsStreamUsageOptIn reports whether the provider's streamed
// chat/completions response hides the usage frame unless the request carries
// stream_options.include_usage.
func providerNeedsStreamUsageOptIn(provider string) bool {
	return streamUsageOptInProviders[provider]
}

// googleThinkingLevel maps ThinkingBudget to Gemini's thinking_level values.
// Maps to the same budget thresholds as reasoningEffortForBudget for consistency.
func googleThinkingLevel(budget int) string {
	switch {
	case budget >= 16000:
		return "high"
	case budget >= 8000:
		return "medium"
	default:
		return "low"
	}
}

func reasoningEffortForBudget(budget int) string {
	switch {
	case budget >= 16000:
		return "high"
	case budget >= 8000:
		return "medium"
	default:
		return "low"
	}
}

// reasoningEffortForBudgetOpenAI is like reasoningEffortForBudget but adds the
// "xhigh" tier, which OpenAI's Responses API (GPT-5.1/5.2) accepts but other
// reasoning_effort providers (openrouter, grok, novita-ai, google) are not
// confirmed to support — so only the OpenAI Responses request path uses this.
// "xhigh" is also the ceiling here: the /effort "max" tier (a larger token
// budget, meaningful for Anthropic's uncapped budget_tokens) still maps to
// "xhigh" for OpenAI since its reasoning_effort enum has no higher tier.
func reasoningEffortForBudgetOpenAI(budget int) string {
	if budget >= 32000 {
		return "xhigh"
	}
	return reasoningEffortForBudget(budget)
}

// hoistSystemMessages moves any system messages that appear after a non-system
// message to the front of the list, preserving their relative order. Some
// OpenAI-compatible providers (DeepSeek, chutes-routed DeepSeek) reject
// requests where a system message appears mid-conversation; the compaction
// summary is inserted as a system message after the first user turn, which
// trips that check. Leading system messages are left untouched.
func hoistSystemMessages(messages []Message) []Message {
	sawNonSystem := false
	needsHoist := false
	for _, m := range messages {
		if m.Role != "system" {
			sawNonSystem = true
			continue
		}
		if sawNonSystem {
			needsHoist = true
			break
		}
	}
	if !needsHoist {
		return messages
	}
	out := make([]Message, 0, len(messages))
	for _, m := range messages {
		if m.Role == "system" {
			out = append(out, m)
		}
	}
	for _, m := range messages {
		if m.Role != "system" {
			out = append(out, m)
		}
	}
	return out
}

// mergeLeadingSystemMessages merges consecutive system messages at the front
// of the messages slice into a single system message. Some OpenAI-compatible
// providers (Chutes-routed DeepSeek in particular) reject multiple system
// messages or require exactly one system message at position 0. Merging them
// eliminates that ambiguity.
func mergeLeadingSystemMessages(messages []Message) []Message {
	if len(messages) == 0 || messages[0].Role != "system" {
		return messages
	}
	// Count leading system messages.
	end := 0
	for end < len(messages) && messages[end].Role == "system" {
		end++
	}
	if end <= 1 {
		return messages // zero or one system message — nothing to merge
	}
	// Merge their content.
	var b strings.Builder
	for i := 0; i < end; i++ {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(messages[i].Content)
	}
	out := make([]Message, 0, len(messages)-end+1)
	out = append(out, Message{Role: "system", Content: b.String()})
	out = append(out, messages[end:]...)
	return out
}

// collectAndRemoveSystemMessages extracts all system-role messages from the
// slice, merges them into a single string (separated by blank lines), and
// returns the merged text plus the slice with all system messages removed.
// Useful for providers like Anthropic that pass system as a top-level field.
func collectAndRemoveSystemMessages(messages []Message) (string, []Message) {
	var parts []string
	var rest []Message
	for _, m := range messages {
		if m.Role == "system" {
			parts = append(parts, m.Content)
		} else {
			rest = append(rest, m)
		}
	}
	if len(parts) == 0 {
		return "", messages
	}
	return strings.Join(parts, "\n\n"), rest
}

// repairToolCallSequence rewrites message history into a provider-valid
// assistant(tool_calls) -> tool* sequence.
//
// OpenAI-compatible providers (DeepSeek in particular) are strict about two
// invariants:
//   - every assistant tool_call must receive a matching role=tool result
//   - every role=tool message must appear immediately after the assistant that
//     requested it
//
// Real sessions can violate that when a tool/sub-agent is interrupted, when an
// out-of-band system notification is injected between the assistant and the
// eventual tool result, or when a session is persisted mid-turn. Rather than
// sending invalid history, we pull matching tool results back next to their
// assistant, synthesise stubs for missing results, and downgrade any remaining
// stray tool messages into system notes.
func repairToolCallSequence(messages []Message) []Message {
	if len(messages) == 0 {
		return nil
	}

	messages = dropDuplicateAssistantToolCalls(messages)

	consumed := make([]bool, len(messages))
	out := make([]Message, 0, len(messages))

	for i := 0; i < len(messages); i++ {
		if consumed[i] {
			continue
		}
		m := messages[i]
		consumed[i] = true

		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			if m.Role == "tool" {
				emitDebug("AGENT", fmt.Sprintf("repair: downgrading stray tool result for tool_call_id=%s", m.ToolID))
				out = append(out, Message{
					Role:    "system",
					Content: fmt.Sprintf("[stray tool result for tool_call_id=%s was recorded out of sequence and downgraded to a note; the assistant turn referencing this call received a synthesised 'interrupted' stub — this note holds the real output]\n\n%s", m.ToolID, m.Content),
				})
				continue
			}
			out = append(out, m)
			continue
		}

		out = append(out, m)

		pending := make(map[string]ToolCall, len(m.ToolCalls))
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				pending[tc.ID] = tc
			}
		}

		var matched []Message
		for j := i + 1; j < len(messages); j++ {
			if consumed[j] {
				continue
			}
			next := messages[j]
			if next.Role == "assistant" || next.Role == "user" {
				break
			}
			if next.Role != "tool" {
				continue
			}
			if _, ok := pending[next.ToolID]; !ok {
				continue
			}
			matched = append(matched, next)
			consumed[j] = true
			delete(pending, next.ToolID)
		}

		out = append(out, matched...)

		for _, tc := range m.ToolCalls {
			if tc.ID == "" {
				continue
			}
			if _, ok := pending[tc.ID]; !ok {
				continue
			}
			emitDebug("AGENT", fmt.Sprintf("repair: synthesising missing tool result for tool_call_id=%s (%s)", tc.ID, tc.Function.Name))
			out = append(out, Message{
				Role:    "tool",
				ToolID:  tc.ID,
				Content: fmt.Sprintf("[tool execution interrupted: no result was recorded inline for tool_call_id=%s; treat this call as failed. If a later system note references this id, that note holds the real output captured out-of-sequence.]", tc.ID),
			})
		}
	}

	return out
}

// dropDuplicateAssistantToolCalls removes assistant tool calls that are an
// exact repeat of an earlier assistant call with the same ID, function name
// and arguments and with no tool result since, plus duplicate IDs inside one
// message. A duplicate persisted assistant row (the same response stored
// twice) otherwise makes the outgoing payload carry one tool_call ID twice,
// which providers reject with "duplicate tool call ID". A later real call that
// reuses an ID is re-keyed to a fresh unique ID (and its tool result follows)
// so both pairs survive without sending the same ID twice.
//
// shortcut: duplicate rows already persisted are only dropped at request time;
// the session-store root cause is tracked in TODO.md.
func dropDuplicateAssistantToolCalls(messages []Message) []Message {
	type seenCall struct {
		name, args string
		resultSeen bool
	}
	seen := make(map[string]seenCall)
	remap := make(map[string]string)
	used := make(map[string]struct{})
	for _, m := range messages {
		if m.Role == "tool" && m.ToolID != "" {
			used[m.ToolID] = struct{}{}
		}
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				used[tc.ID] = struct{}{}
			}
		}
	}
	next := 0
	freshID := func() string {
		for {
			next++
			id := fmt.Sprintf("call_reused_%d", next)
			if _, ok := used[id]; !ok {
				used[id] = struct{}{}
				return id
			}
		}
	}
	out := make([]Message, 0, len(messages))
	for _, m := range messages {
		if m.Role == "user" {
			remap = make(map[string]string)
		} else if m.Role == "tool" && m.ToolID != "" {
			orig := m.ToolID
			if newID, ok := remap[orig]; ok {
				m.ToolID = newID
				delete(remap, orig)
			}
			if prior, ok := seen[orig]; ok {
				prior.resultSeen = true
				seen[orig] = prior
			}
			out = append(out, m)
			continue
		}
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			out = append(out, m)
			continue
		}
		nextRemap := make(map[string]string)
		kept := make([]ToolCall, 0, len(m.ToolCalls))
		local := make(map[string]struct{}, len(m.ToolCalls))
		dupOfEarlier := 0
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				if _, dup := local[tc.ID]; dup {
					continue
				}
				if prior, dup := seen[tc.ID]; dup && !prior.resultSeen &&
					prior.name == tc.Function.Name &&
					prior.args == tc.Function.Arguments {
					dupOfEarlier++
					continue
				}
				if _, exists := seen[tc.ID]; exists {
					orig := tc.ID
					newID := freshID()
					nextRemap[orig] = newID
					local[orig] = struct{}{}
					tc.ID = newID
					kept = append(kept, tc)
					seen[orig] = seenCall{name: tc.Function.Name, args: tc.Function.Arguments}
					emitDebug("AGENT", fmt.Sprintf("repair: re-keyed reused tool call ID %s to %s", orig, newID))
					continue
				}
				local[tc.ID] = struct{}{}
			}
			kept = append(kept, tc)
		}
		if len(kept) == 0 && dupOfEarlier > 0 {
			emitDebug("AGENT", "repair: dropping duplicate assistant message with already-used tool call ID(s)")
			continue
		}
		remap = nextRemap
		for _, tc := range kept {
			if tc.ID == "" {
				continue
			}
			if _, already := seen[tc.ID]; already {
				continue
			}
			seen[tc.ID] = seenCall{name: tc.Function.Name, args: tc.Function.Arguments}
		}
		if len(kept) != len(m.ToolCalls) {
			emitDebug("AGENT", fmt.Sprintf("repair: removed %d duplicate tool call ID(s) from one assistant message", len(m.ToolCalls)-len(kept)))
		}
		m.ToolCalls = kept
		out = append(out, m)
	}
	return out
}

// sanitizeAPIText removes null bytes and control characters from text that
// some API JSON parsers reject even when Go's json.Marshal escapes them as
// \\uXXXX. Keeps tab (0x09), newline (0x0A), and carriage return (0x0D).
func sanitizeAPIText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == 0: // null byte
			continue
		case r < 0x20 && r != '\t' && r != '\n' && r != '\r': // control chars
			continue
		case r == '\uFEFF': // BOM
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func (c *GenericClient) convertToOpenAIMessages(messages []Message) ([]map[string]interface{}, error) {
	messages = repairToolCallSequence(messages)
	messages = hoistSystemMessages(messages)
	messages = mergeLeadingSystemMessages(messages)
	var result []map[string]interface{}
	// OpenAI tool-role messages are string-only and must stay contiguous under
	// the assistant that made the tool calls, so image bytes cannot ride a tool
	// result. Buffer any images returned by tool calls and flush them as a
	// single user message right before the next non-tool message (typically the
	// assistant turn) — a user message after a run of tool results is valid.
	var pendingImageBlocks []map[string]interface{}
	vision := c.supportsVision()
	flushPendingImages := func() {
		if len(pendingImageBlocks) == 0 {
			return
		}
		content := make([]map[string]interface{}, 0, len(pendingImageBlocks)+1)
		content = append(content, map[string]interface{}{
			"type": "text",
			"text": "Image(s) returned by the preceding read tool call(s):",
		})
		content = append(content, pendingImageBlocks...)
		result = append(result, map[string]interface{}{"role": "user", "content": content})
		pendingImageBlocks = nil
	}
	for _, m := range messages {
		if m.Role != "tool" {
			flushPendingImages()
		}
		if m.Role == "tool" {
			result = append(result, map[string]interface{}{
				"role":         "tool",
				"content":      sanitizeAPIText(m.Content),
				"tool_call_id": m.ToolID,
			})
			if vision {
				for _, img := range m.Images {
					pendingImageBlocks = append(pendingImageBlocks, map[string]interface{}{
						"type": "image_url",
						"image_url": map[string]interface{}{
							"url": "data:" + img.MIMEType + ";base64," + img.Data,
						},
					})
				}
			}
			continue
		}

		if m.Role == "user" && (len(m.Images) > 0 || strings.Contains(m.Content, "@")) {
			content, err := c.buildOpenAIContentWithImages(m)
			if err != nil {
				return nil, err
			}
			if content != nil {
				result = append(result, map[string]interface{}{
					"role":    m.Role,
					"content": content,
				})
				continue
			}
		}

		// UI-only transcript notices (Message.Notice) are assistant messages
		// with empty content and no tool calls. They carry nothing for the
		// model: Anthropic's builder drops zero-block messages, but this
		// converter would emit {"role":"assistant","content":""}, which strict
		// OpenAI-compatible servers reject. Skip them so a persisted
		// end-of-turn notice never reaches a provider request.
		if m.Role == "assistant" && m.Notice != "" && m.Content == "" && len(m.ToolCalls) == 0 {
			continue
		}

		glm := isGLMModel(c.Model)
		msg := map[string]interface{}{
			"role":    m.Role,
			"content": sanitizeAPIText(m.Content),
		}
		// GLM rejects an empty-string content alongside tool_calls; omit it so the
		// field defaults to null on its side (error 1214 otherwise).
		if glm && m.Role == "assistant" && m.Content == "" && len(m.ToolCalls) > 0 {
			delete(msg, "content")
		}
		// GLM emits reasoning_content but rejects it as a request field; only echo
		// it back to providers that accept it.
		if !glm && m.Role == "assistant" && m.ReasoningContent != "" {
			msg["reasoning_content"] = sanitizeAPIText(m.ReasoningContent)
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			calls := make([]map[string]interface{}, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				var argsVal interface{} = tc.Function.Arguments
				if requiresJSONObjectArguments(c.Provider) {
					var parsed interface{}
					if err := json.Unmarshal([]byte(tc.Function.Arguments), &parsed); err == nil {
						argsVal = parsed
					} else {
						argsVal = map[string]interface{}{}
					}
				}
				calls = append(calls, map[string]interface{}{
					"id":   tc.ID,
					"type": "function",
					"function": map[string]interface{}{
						"name":      tc.Function.Name,
						"arguments": argsVal,
					},
				})
			}
			msg["tool_calls"] = calls
		}
		result = append(result, msg)
	}
	// GLM rejects a request whose message sequence ends on an assistant message
	// (it has nothing to respond to → error 1214). This happens when the history
	// Flush images from a trailing run of tool results (conversation ends on the
	// tool turn — e.g. building the request right after a read).
	flushPendingImages()

	// ends on an assistant turn (resumed/interrupted session, or assistant text
	// with no tool calls). Append a synthetic user turn — the same thing a manual
	// "continue" does. Other providers tolerate a trailing assistant message.
	if isGLMModel(c.Model) && len(result) > 0 {
		if last, ok := result[len(result)-1]["role"].(string); ok && last == "assistant" {
			result = append(result, map[string]interface{}{
				"role":    "user",
				"content": "continue",
			})
		}
	}
	return result, nil
}

// imageStubForTextModel is the text placeholder substituted for an image when
// the active model has no vision support, mirroring the read tool's text-only
// degradation. A text-only provider (e.g. DeepSeek) 400s on an image_url block,
// so we never emit the base64 — the model instead learns an image was attached
// and how to view it.
func imageStubForTextModel(path string) string {
	if path != "" {
		return fmt.Sprintf("[image omitted: %s — active model has no vision support; switch to a vision-capable model or OCR the image first]", path)
	}
	return "[image omitted — active model has no vision support; switch to a vision-capable model or OCR the image first]"
}

func (c *GenericClient) buildOpenAIContentWithImages(m Message) ([]map[string]interface{}, error) {
	vision := c.supportsVision()
	var content []map[string]interface{}
	if len(m.Images) > 0 {
		if m.Content != "" {
			content = append(content, map[string]interface{}{
				"type": "text",
				"text": sanitizeAPIText(m.Content),
			})
		}
		for _, img := range m.Images {
			if !vision {
				content = append(content, map[string]interface{}{
					"type": "text",
					"text": imageStubForTextModel(img.Path),
				})
				continue
			}
			content = append(content, map[string]interface{}{
				"type": "image_url",
				"image_url": map[string]interface{}{
					"url": "data:" + img.MIMEType + ";base64," + img.Data,
				},
			})
		}
		return content, nil
	}

	text := m.Content
	parts := strings.Fields(text)
	hasImage := false
	var textParts []string

	for _, part := range parts {
		if strings.HasPrefix(part, "@") {
			filePath := strings.TrimPrefix(part, "@")
			if IsImageFile(filePath) {
				if !vision {
					// Text-only model: never load/embed base64. Replace the
					// @path token with a stub and force the rebuilt-content path
					// (hasImage) so the stub is emitted instead of falling
					// through to plain text that would send the raw @path.
					textParts = append(textParts, imageStubForTextModel(filePath))
					hasImage = true
					continue
				}
				img, err := NewImageWithMaxDim(filePath, c.MaxImageDim)
				if err != nil {
					textParts = append(textParts, part)
					continue
				}
				if !hasImage {
					if len(textParts) > 0 {
						content = append(content, map[string]interface{}{
							"type": "text",
							"text": strings.Join(textParts, " "),
						})
						textParts = nil
					}
					hasImage = true
				}
				content = append(content, map[string]interface{}{
					"type": "image_url",
					"image_url": map[string]interface{}{
						"url": "data:" + img.MIMEType + ";base64," + img.Data,
					},
				})
				continue
			}
		}
		textParts = append(textParts, part)
	}

	if len(textParts) > 0 {
		if hasImage {
			content = append(content, map[string]interface{}{
				"type": "text",
				"text": strings.Join(textParts, " "),
			})
		} else {
			return nil, nil
		}
	}

	if !hasImage {
		return nil, nil
	}

	return content, nil
}

// chatOpenAIResponses calls the OpenAI Responses API using a ChatGPT OAuth token.
// ChatGPT OAuth tokens use the Codex backend; API keys use api.openai.com.
// The chatgpt_account_id claim is extracted from the JWT and sent as ChatGPT-Account-ID.
func (c *GenericClient) chatOpenAIResponses(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	return c.chatOpenAIResponsesAttempt(ctx, messages, tools, true)
}

func (c *GenericClient) chatOpenAIResponsesAttempt(ctx context.Context, messages []Message, tools []map[string]interface{}, retryInvalidEncrypted bool) (*Message, error) {
	messages = dropDuplicateAssistantToolCalls(messages)
	accountID := c.AccountID
	// AccountID is a cached copy of the chatgpt_account_id JWT claim. When the
	// credential was imported from an external store (e.g. another CLI) the
	// cache can be empty; recover it from the bearer token so the codex backend
	// still receives ChatGPT-Account-ID. Matches the two-level lookup in
	// auth.extractOpenAIAccountID.
	if accountID == "" {
		if id := jwtClaim(c.APIKey, "https://api.openai.com/auth", "chatgpt_account_id"); id != "" {
			accountID = id
		} else if id := jwtClaim(c.APIKey, "chatgpt_account_id"); id != "" {
			accountID = id
		}
	}
	responseRoute := c.openAIResponseRoute()

	// Map messages → Responses API input items.
	instructions := make([]string, 0, 1)
	input := make([]map[string]interface{}, 0, len(messages))
	for _, m := range messages {
		if m.Role == "system" {
			instructions = append(instructions, m.Content)
			continue
		}
		if m.Role == "tool" {
			input = append(input, map[string]interface{}{
				"type":    "function_call_output",
				"call_id": m.ToolID,
				"output":  m.Content,
			})
			continue
		}
		content := interface{}(m.Content)
		if m.Role == "user" && len(m.Images) > 0 {
			parts := make([]map[string]interface{}, 0, len(m.Images)+1)
			if m.Content != "" {
				parts = append(parts, map[string]interface{}{
					"type": "input_text",
					"text": m.Content,
				})
			}
			vision := c.supportsVision()
			for _, img := range m.Images {
				if !vision {
					parts = append(parts, map[string]interface{}{
						"type": "input_text",
						"text": imageStubForTextModel(img.Path),
					})
					continue
				}
				parts = append(parts, map[string]interface{}{
					"type":      "input_image",
					"image_url": "data:" + img.MIMEType + ";base64," + img.Data,
				})
			}
			content = parts
		}
		// Skip role items with no content; assistant tool-call-only turns are
		// emitted below as stored Responses output items or function_call items.
		if m.Content != "" || (m.Role == "user" && len(m.Images) > 0) {
			input = append(input, map[string]interface{}{"type": "message", "role": m.Role, "content": content})
		}
		if m.Role == "assistant" {
			replayItems, _ := openAIResponseItemsForReplay(m.OpenAIResponseItems, m.OpenAIResponseRoute, responseRoute)
			for _, item := range replayItems {
				input = append(input, sanitizeOpenAIResponsesInputItem(item))
			}
			presentCallIDs := openAIResponseFunctionCallIDs(replayItems)
			for _, tc := range m.ToolCalls {
				if _, ok := presentCallIDs[tc.ID]; ok {
					continue
				}
				input = append(input, map[string]interface{}{
					"type":      "function_call",
					"call_id":   tc.ID,
					"name":      tc.Function.Name,
					"arguments": tc.Function.Arguments,
				})
			}
		}
	}
	input = dedupeOpenAIResponseInputItems(input)
	input = reconcileOpenAIResponsesToolPairs(input)

	model, effortOverride := normalizeOpenAICodexModel(c.Model)
	// Responses-lite treatment (developer-item tools, the
	// x-openai-internal-codex-responses-lite header, reasoning.context) applies
	// to GPT-5.6 models on the OpenAI OAuth codex backend AND on opencode-go /
	// opencode, which proxy the same responses-lite endpoint.
	liteMode := openAICodexResponsesLite(model) && (c.UseOAuth && c.Provider == "openai" || c.Provider == "opencode-go" || c.Provider == "opencode")
	// Muse Spark via Zen/Console is a plain Responses model. Console rejects
	// GPT/Codex-specific fields (include reasoning.encrypted_content,
	// text.verbosity) and encrypted reasoning items with generic
	// invalid_request_error (muse-only 400). Omit them for muse-spark only on
	// Zen providers; Meta's own API accepts the standard Responses payload
	// including include: ["reasoning.encrypted_content"].
	isMuseSpark := strings.HasPrefix(strings.ToLower(model), "muse-spark")
	if isZenProvider(c.Provider) && isMuseSpark && len(input) > 0 {
		kept := input[:0]
		for _, item := range input {
			if t, _ := item["type"].(string); t == "reasoning" {
				if _, enc := item["encrypted_content"]; enc {
					continue
				}
			}
			kept = append(kept, item)
		}
		input = kept
	}

	payload := map[string]interface{}{
		"model":        model,
		"instructions": strings.Join(instructions, "\n\n"),
		"input":        input,
		"store":        false,
		"stream":       true,
	}
	if !(isZenProvider(c.Provider) && isMuseSpark) {
		payload["include"] = []string{"reasoning.encrypted_content"}
		payload["text"] = map[string]interface{}{"verbosity": "medium"}
	}
	// The codex backend keys its prompt cache on this; mirror Codex CLI which
	// sends its thread id. Session id when available, else a process-stable
	// key so consecutive turns in one run still hit the cache.
	if c.UseOAuth && c.Provider == "openai" {
		if key := codexPromptCacheKey(); key != "" {
			payload["prompt_cache_key"] = key
		}
	}
	c.applyGenerationParams(ctx, payload)
	if effortOverride != "" && effortOverride != "none" {
		payload["reasoning"] = map[string]interface{}{
			"effort":  effortOverride,
			"summary": "auto",
		}
	} else if effortOverride == "" && c.ThinkingBudget > 0 {
		// Only derive from budget when no explicit model suffix override
		// is present. When effortOverride is "none" (model ID suffix
		// "-none"), the user explicitly opted out of reasoning — omit
		// the reasoning block entirely rather than falling through to
		// budget-derived reasoning.
		payload["reasoning"] = map[string]interface{}{
			"effort":  reasoningEffortForBudgetOpenAI(c.ThinkingBudget),
			"summary": "auto",
		}
	}
	if liteMode {
		// The lite header makes reasoning.context=all_turns mandatory,
		// with or without a reasoning effort.
		reasoning, ok := payload["reasoning"].(map[string]interface{})
		if !ok {
			reasoning = map[string]interface{}{}
			payload["reasoning"] = reasoning
		}
		reasoning["context"] = "all_turns"
	}

	respTools := make([]map[string]interface{}, 0, len(tools))
	for _, t := range tools {
		fn := t
		if t["type"] == "function" {
			if f, ok := t["function"].(map[string]interface{}); ok {
				fn = f
			}
		}
		respTools = append(respTools, map[string]interface{}{
			"type":        "function",
			"name":        fn["name"],
			"description": fn["description"],
			"parameters":  fn["parameters"],
		})
	}
	if liteMode {
		// Responses-lite models (GPT-5.6 family) take tools and system
		// instructions as developer items at the head of input, with the
		// top-level instructions/tools fields empty. Mirrors Codex CLI's
		// build_responses_request, which sends additional_tools even when
		// the tool list is empty.
		prefix := []map[string]interface{}{{
			"type":  "additional_tools",
			"role":  "developer",
			"tools": respTools,
		}}
		if instr, _ := payload["instructions"].(string); instr != "" {
			prefix = append(prefix, map[string]interface{}{
				"type": "message",
				"role": "developer",
				"content": []map[string]interface{}{
					{"type": "input_text", "text": instr},
				},
			})
		}
		payload["input"] = append(prefix, input...)
		payload["instructions"] = ""
		payload["parallel_tool_calls"] = false
	} else if len(respTools) > 0 {
		payload["tools"] = respTools
	}

	// Plugin params
	if plugin, ok := providerplugin.Get("openai"); ok && c.UseOAuth {
		for k, v := range plugin.RequestParams(providerplugin.RequestContext{}) {
			if v == nil {
				delete(payload, k)
			} else {
				payload[k] = v
			}
		}
	}
	// The ChatGPT codex backend rejects the metadata body field with
	// 400 "Unsupported parameter: metadata"; only stamp it for API-key
	// Responses endpoints.
	if !(c.UseOAuth && c.Provider == "openai") {
		applyHarnessPayload(payload, c.Provider)
	}

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	url := c.openAIResponsesURL()
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	c.setOpencodeSessionHeader(req)
	c.setSessionAffinityHeaders(req)
	c.setKakiitHeaders(req)
	if accountID != "" {
		req.Header.Set("ChatGPT-Account-ID", accountID)
	}
	if liteMode {
		// Required for GPT-5.6 models; without it the codex backend
		// reports "Model not found".
		req.Header.Set("x-openai-internal-codex-responses-lite", "true")
	}
	// Plugin headers
	if plugin, ok := providerplugin.Get("openai"); ok && c.UseOAuth {
		pluginHeaders := plugin.RequestHeaders(providerplugin.RequestContext{
			Provider:  c.Provider,
			Model:     c.Model,
			SessionID: os.Getenv("OPENCODE_SESSION_ID"),
		})
		for k, vs := range pluginHeaders {
			req.Header[k] = vs
		}
	}
	applyHarnessHeaders(req, c.Provider)

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusUnauthorized && c.UseOAuth {
			return nil, fmt.Errorf("ChatGPT session expired — run /connect to re-authenticate")
		}
		if retryInvalidEncrypted && resp.StatusCode == http.StatusBadRequest && isInvalidEncryptedContentResponse(body) {
			retryMessages, removed := withoutOpenAIEncryptedReasoning(messages)
			if removed {
				return c.chatOpenAIResponsesAttempt(ctx, retryMessages, tools, false)
			}
		}
		msg := fmt.Sprintf("openai responses error (%d): %s", resp.StatusCode, string(body))
		c.emitDebug("error", msg)
		return nil, newProviderStatusError(c.statusProviderLabel("openai responses"), resp.StatusCode, string(body), resp.Header)
	}

	// Parse SSE stream to accumulate the full response.
	var fullText string
	var reasoningText string
	var resultModel string
	var lastEvent string
	var toolCalls []ToolCall
	var responseItems []map[string]interface{}
	var responseUsage json.RawMessage
	// Accumulates response.function_call_arguments.delta per output item id.
	// Only a fallback: when response.output_item.done carries `arguments`,
	// that final value wins (the API repeats the completed arguments there,
	// so appending done onto deltas would double them).
	argDeltas := map[string]string{}
	onDelta := c.onDeltaContext(ctx)
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			lastEvent = strings.TrimPrefix(line, "event: ")
			continue
		}
		if !strings.HasPrefix(line, "data: ") {
			if line == "" {
				lastEvent = ""
			}
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		var payload struct {
			Type     string                 `json:"type"`
			Model    string                 `json:"model"`
			Delta    string                 `json:"delta"`
			Text     string                 `json:"text"`
			ItemID   string                 `json:"item_id"`
			Item     map[string]interface{} `json:"item"`
			Response map[string]interface{} `json:"response"`
		}
		if err := json.Unmarshal([]byte(data), &payload); err != nil {
			continue
		}
		eventType := payload.Type
		if eventType == "" {
			eventType = lastEvent
		}
		if payload.Model != "" {
			resultModel = payload.Model
		}
		switch eventType {
		case "response.output_text.delta":
			fullText += payload.Delta
			if onDelta != nil && payload.Delta != "" {
				onDelta("text", payload.Delta)
			}
		case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
			reasoningText += payload.Delta
			if onDelta != nil && payload.Delta != "" {
				onDelta("reasoning", payload.Delta)
			}
		case "response.reasoning_summary_text.done", "response.reasoning_text.done":
			if reasoningText == "" {
				reasoningText = payload.Text
			}
		case "response.output_text.done":
			// done carries the full part text; only use it when no deltas
			// streamed, otherwise the body would be appended twice.
			if fullText == "" {
				fullText = payload.Text
			}
		case "response.content_part.done":
			if fullText == "" {
				fullText = payload.Text
			}
		case "response.function_call_arguments.delta":
			if payload.ItemID != "" {
				argDeltas[payload.ItemID] += payload.Delta
			}
		case "response.output_item.done":
			itemType, _ := payload.Item["type"].(string)
			if itemText := openAIResponseItemText(payload.Item); itemText != "" && fullText == "" {
				fullText = itemText
			}
			if itemType == "reasoning" || itemType == "function_call" {
				responseItems = append(responseItems, sanitizeOpenAIResponsesInputItem(payload.Item))
			}
			if itemType == "function_call" {
				id, _ := payload.Item["call_id"].(string)
				if id == "" {
					id, _ = payload.Item["id"].(string)
				}
				name, _ := payload.Item["name"].(string)
				arguments, _ := payload.Item["arguments"].(string)
				if arguments == "" {
					if itemID, _ := payload.Item["id"].(string); itemID != "" {
						if acc := argDeltas[itemID]; acc != "" {
							arguments = acc
							// The stored item is replayed as next-turn input;
							// keep it consistent with the recovered arguments.
							payload.Item["arguments"] = acc
						}
					}
				}
				toolCalls = append(toolCalls, ToolCall{
					ID:   id,
					Type: "function",
					Function: struct {
						Name      string `json:"name"`
						Arguments string `json:"arguments"`
					}{
						Name:      name,
						Arguments: arguments,
					},
				})
			}
		case "response.completed", "response.done":
			if payload.Model != "" {
				resultModel = payload.Model
			}
			if payload.Response != nil {
				if model, _ := payload.Response["model"].(string); model != "" {
					resultModel = model
				}
				if text := openAIResponseText(payload.Response); text != "" && fullText == "" {
					fullText = text
				}
				if usageRaw, err := json.Marshal(payload.Response["usage"]); err == nil && string(usageRaw) != "null" {
					responseUsage = usageRaw
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, fmt.Errorf("openai responses stream error: SSE line exceeded 16MB buffer (likely huge reasoning block): %w", err)
		}
		return nil, fmt.Errorf("openai responses stream error: %w", err)
	}

	// Malformed (non-empty but unparseable) arguments are fatal. An absent or
	// empty arguments field is not: it is what providers emit for a
	// zero-parameter tool, and this error is not retryable — failing here ends
	// the turn instead of retrying it. See the same guard in the streaming
	// path for the full reasoning.
	for i := range toolCalls {
		if strings.TrimSpace(toolCalls[i].Function.Arguments) == "" {
			toolCalls[i].Function.Arguments = "{}"
		} else if !json.Valid([]byte(toolCalls[i].Function.Arguments)) {
			return nil, fmt.Errorf("openai responses: invalid tool call arguments for %s (id=%s, %d bytes)", toolCalls[i].Function.Name, toolCalls[i].ID, len(toolCalls[i].Function.Arguments))
		}
	}

	if fullText == "" && len(toolCalls) == 0 {
		return nil, ErrNoResponseFromOpenAIResponses
	}

	msg := &Message{
		Role:                "assistant",
		Content:             fullText,
		ReasoningContent:    reasoningText,
		Model:               resultModel,
		ToolCalls:           toolCalls,
		OpenAIResponseItems: responseItems,
		OpenAIResponseRoute: responseRoute,
	}
	if msg.Model == "" {
		msg.Model = c.Model
	}
	if len(responseUsage) > 0 {
		c.emitDebug("TOKENS", fmt.Sprintf("responses usage from provider=%s model=%s: %s", c.Provider, c.Model, string(responseUsage)))
		usage, err := parseOpenAIResponsesUsage(responseUsage)
		if err != nil {
			c.emitDebug("error", fmt.Sprintf("parse openai responses usage: %v", err))
		} else if usage != nil {
			msg.Usage = usage
			msg.Spend = usage.Spend(msg.Model)
			usage.DebugLog(msg.Model, c.emitDebug)
		}
	}
	return msg, nil
}

// openAIResponseRoute identifies the backend context that owns encrypted
// Responses reasoning state. It deliberately excludes credentials while
// distinguishing provider, backend endpoint, account, and model changes.
func (c *GenericClient) openAIResponseRoute() string {
	model, _ := normalizeOpenAICodexModel(c.Model)
	accountID := c.AccountID
	if accountID == "" {
		if id := jwtClaim(c.APIKey, "https://api.openai.com/auth", "chatgpt_account_id"); id != "" {
			accountID = id
		} else {
			accountID = jwtClaim(c.APIKey, "chatgpt_account_id")
		}
	}
	return strings.Join([]string{
		c.Provider,
		model,
		strconv.FormatBool(c.UseOAuth),
		normalizeOpenAIResponseEndpoint(c.openAIResponsesURL()),
		accountID,
	}, "\x00")
}

func normalizeOpenAIResponseEndpoint(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	parsed.User = nil
	return strings.TrimRight(parsed.String(), "/")
}

// openAIResponseItemsForReplay preserves ordinary Responses items while
// removing opaque encrypted reasoning when the producing route is unknown or
// differs from the current route. Function-call items remain available to
// preserve tool-call history and the ToolCalls fallback.
func openAIResponseItemsForReplay(items []map[string]interface{}, storedRoute, currentRoute string) ([]map[string]interface{}, bool) {
	compatible := storedRoute != "" && storedRoute == currentRoute
	filtered := make([]map[string]interface{}, 0, len(items))
	removed := false
	for _, item := range items {
		itemType, _ := item["type"].(string)
		if !compatible && itemType == "reasoning" {
			if _, encrypted := item["encrypted_content"]; encrypted {
				removed = true
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered, removed
}

func withoutOpenAIEncryptedReasoning(messages []Message) ([]Message, bool) {
	filteredMessages := messages
	removed := false
	for i, message := range messages {
		if message.Role != "assistant" || len(message.OpenAIResponseItems) == 0 {
			continue
		}
		items, messageRemoved := openAIResponseItemsForReplay(message.OpenAIResponseItems, "", "")
		if !messageRemoved {
			continue
		}
		if !removed {
			filteredMessages = slices.Clone(messages)
			removed = true
		}
		filteredMessages[i].OpenAIResponseItems = items
	}
	return filteredMessages, removed
}

func isInvalidEncryptedContentResponse(body []byte) bool {
	var envelope struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	return json.Unmarshal(body, &envelope) == nil && envelope.Error.Code == "invalid_encrypted_content"
}

// sanitizeOpenAIResponsesInputItem removes the output-only status field before
// a Responses item is stored for, or replayed as, a later input. It also
// drops an "id" that isn't valid for replay: the Responses API requires ids
// to contain only letters, numbers, underscores, or dashes, but some
// providers/proxies have been observed to hand back two reasoning item ids
// joined by ":" (e.g. "rs_aaa:rs_bbb"), which the real endpoint then rejects
// with a 400 on the next turn. Stripping the id lets the item still be
// replayed instead of failing the whole request. It copies the item so
// callers retain ownership of the original map.
func sanitizeOpenAIResponsesInputItem(item map[string]interface{}) map[string]interface{} {
	_, hasStatus := item["status"]
	id, hasID := item["id"].(string)
	badID := hasID && !isValidOpenAIResponsesID(id)
	if !hasStatus && !badID {
		return item
	}

	sanitized := make(map[string]interface{}, len(item))
	for key, value := range item {
		if key == "status" {
			continue
		}
		if key == "id" && badID {
			continue
		}
		sanitized[key] = value
	}
	if badID {
		emitDebug("API", fmt.Sprintf("dropping invalid responses input item id=%q type=%v", id, item["type"]))
	}
	return sanitized
}

// isValidOpenAIResponsesID reports whether id matches the charset the
// Responses API requires for item ids: letters, numbers, underscores, dashes.
func isValidOpenAIResponsesID(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func openAIResponseFunctionCallIDs(items []map[string]interface{}) map[string]struct{} {
	callIDs := make(map[string]struct{}, len(items))
	for _, item := range items {
		if itemType, _ := item["type"].(string); itemType != "function_call" {
			continue
		}
		if callID, _ := item["call_id"].(string); callID != "" {
			callIDs[callID] = struct{}{}
		}
	}
	return callIDs
}

// reconcileOpenAIResponsesToolPairs enforces a 1:1 pairing between
// function_call and function_call_output items. The Responses API returns a
// 400 for either half of the mismatch: a call with no output ("call_id has no
// output"), or an output whose call_id matches no call ("No tool call found
// for function call output with call_id ..."). The latter happens when a tool
// result outlives the assistant turn that requested it (e.g. history
// compaction or repair dropped the function_call but not its output).
func reconcileOpenAIResponsesToolPairs(input []map[string]interface{}) []map[string]interface{} {
	callIDs := make(map[string]bool)
	outputIDs := make(map[string]bool)
	for _, item := range input {
		switch item["type"] {
		case "function_call":
			if id, ok := item["call_id"].(string); ok {
				callIDs[id] = true
			}
		case "function_call_output":
			if id, ok := item["call_id"].(string); ok {
				outputIDs[id] = true
			}
		}
	}

	out := make([]map[string]interface{}, 0, len(input))
	for _, item := range input {
		if item["type"] == "function_call_output" {
			id, _ := item["call_id"].(string)
			if !callIDs[id] {
				emitDebug("API", fmt.Sprintf("dropping orphaned function_call_output with no matching function_call: call_id=%s", id))
				continue
			}
		}
		out = append(out, item)
	}

	for _, item := range input {
		if item["type"] != "function_call" {
			continue
		}
		id, ok := item["call_id"].(string)
		if !ok || outputIDs[id] {
			continue
		}
		toolName := ""
		if name, ok := item["name"].(string); ok {
			toolName = name
		}
		emitDebug("API", fmt.Sprintf("auto-filling missing output for call %s (%s)", id, toolName))
		out = append(out, map[string]interface{}{
			"type":    "function_call_output",
			"call_id": id,
			"output":  "error: tool result missing",
		})
		outputIDs[id] = true
	}

	return out
}

func dedupeOpenAIResponseInputItems(input []map[string]interface{}) []map[string]interface{} {
	seenIDs := make(map[string]struct{})
	seenCallIDs := make(map[string]struct{})
	out := make([]map[string]interface{}, 0, len(input))
	for _, item := range input {
		itemType, _ := item["type"].(string)
		if id, _ := item["id"].(string); id != "" {
			if _, ok := seenIDs[id]; ok {
				emitDebug("API", fmt.Sprintf("dropping duplicate responses input item id=%s type=%s", id, itemType))
				continue
			}
			seenIDs[id] = struct{}{}
		}
		if itemType == "function_call" || itemType == "function_call_output" {
			if callID, _ := item["call_id"].(string); callID != "" {
				key := itemType + ":" + callID
				if _, ok := seenCallIDs[key]; ok {
					emitDebug("API", fmt.Sprintf("dropping duplicate responses input %s call_id=%s", itemType, callID))
					continue
				}
				seenCallIDs[key] = struct{}{}
			}
		}
		out = append(out, item)
	}
	return out
}

func (c *GenericClient) openAIResponsesURL() string {
	if c.UseOAuth && c.Provider == "openai" {
		return "https://chatgpt.com/backend-api/codex/responses"
	}
	return strings.TrimRight(c.apiRoot(), "/") + "/responses"
}

// normalizeOpenAICodexModel mirrors the Codex/opencode OAuth bridge behavior for
// legacy model aliases while preserving unknown/new model IDs. The ChatGPT Codex
// backend currently expects newer canonical IDs for the old GPT-5 aliases, but
// users may still select future IDs from models.dev; those pass through.
//
// It also returns any reasoning-effort suffix (e.g. "-xhigh") encoded in the
// model ID, so the caller can request that exact tier — GPT-5.1/5.2 support
// "xhigh", a level reasoningEffortForBudget (driven by the generic /effort
// token budget) never produces on its own. Empty string means no override:
// the caller should fall back to the budget-derived effort.
func normalizeOpenAICodexModel(model string) (string, string) {
	switch model {
	case "gpt-5", "gpt-5-mini", "gpt-5-nano":
		return "gpt-5.1", ""
	case "gpt-5-codex":
		return "gpt-5.1-codex", ""
	case "codex-mini-latest", "gpt-5-codex-mini", "gpt-5-codex-mini-medium", "gpt-5-codex-mini-high":
		return "gpt-5.1-codex-mini", ""
	}
	for _, suffix := range []string{"-none", "-low", "-medium", "-high", "-xhigh"} {
		if (strings.HasPrefix(model, "gpt-5.1") || strings.HasPrefix(model, "gpt-5.2")) && strings.HasSuffix(model, suffix) {
			return strings.TrimSuffix(model, suffix), strings.TrimPrefix(suffix, "-")
		}
	}
	return model, ""
}

// codexPromptCacheKey returns the key the codex backend uses to scope its
// prompt cache. Prefers the session id env (set by external drivers), else a
// process-stable random key generated once at first use.
var codexPromptCacheKey = sync.OnceValue(func() string {
	if sid := os.Getenv("OPENCODE_SESSION_ID"); sid != "" {
		return sid
	}
	buf := make([]byte, 16)
	if _, err := cryptorand.Read(buf); err != nil {
		// intentionally not logged: crypto/rand failure is unrecoverable
		// noise here; an empty key just disables prompt caching.
		return ""
	}
	return hex.EncodeToString(buf)
})

// openAICodexResponsesLite reports whether the ChatGPT Codex backend serves
// this model on the "responses lite" path. Per Codex CLI's models.json, the
// GPT-5.6 family (sol/terra/luna) sets use_responses_lite; older models do not.
func openAICodexResponsesLite(model string) bool {
	return strings.HasPrefix(model, "gpt-5.6")
}

// opencodeResponsesOnlyModel reports whether the opencode zen proxy serves
// this model exclusively via the Responses API (models.dev registers these
// with npm @ai-sdk/openai and a .../responses endpoint). Their chat/completions
// route streams tool-call arguments that arrive empty or as invalid JSON.
// Muse Spark (Meta) is a plain Responses model — it must NOT get the codex
// responses-lite treatment (developer-item tools, lite header); only the
// GPT-5.6 family does, via openAICodexResponsesLite.
func opencodeResponsesOnlyModel(model string) bool {
	return openAICodexResponsesLite(model) || strings.HasPrefix(model, "muse-spark")
}

// isZenProvider reports whether the provider is the opencode Zen gateway
// (opencode-go or opencode). Zen-specific muse-spark workarounds (stripping
// encrypted_content reasoning items, omitting include/text.verbosity) apply
// only to Zen; Meta's own API accepts the standard Responses payload.
func isZenProvider(provider string) bool {
	return provider == "opencode-go" || provider == "opencode"
}

// isMuseModel reports whether the model is a Muse model served by Meta's Model
// API (muse-spark-*, muse-ember-*). Meta serves these over the Responses API.
func isMuseModel(model string) bool {
	lower := strings.ToLower(model)
	return strings.HasPrefix(lower, "muse-spark") || strings.HasPrefix(lower, "muse-ember")
}

func openAIResponseText(response map[string]interface{}) string {
	if text, _ := response["output_text"].(string); text != "" {
		return text
	}
	if output, ok := response["output"].([]interface{}); ok {
		var b strings.Builder
		for _, raw := range output {
			item, _ := raw.(map[string]interface{})
			if item == nil {
				continue
			}
			b.WriteString(openAIResponseItemText(item))
		}
		return b.String()
	}
	return ""
}

func openAIResponseItemText(item map[string]interface{}) string {
	if item == nil {
		return ""
	}
	if text, _ := item["text"].(string); text != "" {
		return text
	}
	if content, ok := item["content"].([]interface{}); ok {
		var b strings.Builder
		for _, raw := range content {
			part, _ := raw.(map[string]interface{})
			if part == nil {
				continue
			}
			partType, _ := part["type"].(string)
			if partType == "output_text" || partType == "text" || partType == "input_text" || partType == "" {
				if text, _ := part["text"].(string); text != "" {
					b.WriteString(text)
				}
			}
		}
		return b.String()
	}
	return ""
}

// jwtClaim extracts a nested string field from a JWT payload without verifying the signature.
// path is a chain of keys: jwtClaim(token, "https://api.openai.com/auth", "chatgpt_account_id")
func jwtClaim(token string, keys ...string) string {
	parts := strings.SplitN(token, ".", 3)
	if len(parts) < 2 {
		return ""
	}
	padded := parts[1]
	switch len(padded) % 4 {
	case 2:
		padded += "=="
	case 3:
		padded += "="
	}
	data, err := base64.URLEncoding.DecodeString(padded)
	if err != nil {
		return ""
	}
	var payload map[string]interface{}
	if err := json.Unmarshal(data, &payload); err != nil {
		return ""
	}
	var cur interface{} = payload
	for _, k := range keys {
		m, ok := cur.(map[string]interface{})
		if !ok {
			return ""
		}
		cur = m[k]
	}
	s, _ := cur.(string)
	return s
}

func (c *GenericClient) chatAnthropic(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	url := c.apiRoot() + "/messages"

	messages = repairToolCallSequence(messages)

	system, messages := collectAndRemoveSystemMessages(messages)

	anthropicMsgs, err := c.buildAnthropicMessages(messages)
	if err != nil {
		return nil, err
	}

	// Build system payload with cache_control for prompt caching
	var systemPayload interface{}
	if system != "" {
		systemPayload = []interface{}{
			map[string]interface{}{
				"type":          "text",
				"text":          system,
				"cache_control": map[string]interface{}{"type": "ephemeral"},
			},
		}
	}

	applyAnthropicConversationBreakpoints(anthropicMsgs)

	maxTokens := 4096
	if c.ThinkingBudget > 0 {
		// thinking budget counts against max_tokens; ensure room for response
		maxTokens = c.ThinkingBudget + 4096
	}

	payload := map[string]interface{}{
		"model":      c.Model,
		"system":     systemPayload,
		"messages":   anthropicMsgs,
		"max_tokens": maxTokens,
		"stream":     true,
	}
	// applyGenerationParams self-skips when ThinkingBudget>0 — Anthropic's
	// Messages API rejects temperature/top_p alongside extended thinking.
	c.applyGenerationParams(ctx, payload)

	if c.ThinkingBudget > 0 {
		payload["thinking"] = map[string]interface{}{
			"type":          "enabled",
			"budget_tokens": c.ThinkingBudget,
		}
	}

	if len(tools) > 0 {
		var anthropicTools []map[string]interface{}
		for _, t := range tools {
			anthropicTools = append(anthropicTools, map[string]interface{}{
				"name":         t["name"],
				"description":  t["description"],
				"input_schema": t["parameters"],
			})
		}
		// Add cache_control to last tool for prompt caching
		if len(anthropicTools) > 0 {
			anthropicTools[len(anthropicTools)-1]["cache_control"] = map[string]interface{}{"type": "ephemeral"}
		}
		payload["tools"] = anthropicTools
	}
	applyHarnessPayload(payload, c.Provider)

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	c.setOpencodeSessionHeader(req)
	c.setSessionAffinityHeaders(req)
	c.setKakiitHeaders(req)
	if c.UseOAuth {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
		if c.ThinkingBudget > 0 {
			req.Header.Set("anthropic-beta", "oauth-2025-04-20,interleaved-thinking-2025-05-14")
		} else {
			req.Header.Set("anthropic-beta", "oauth-2025-04-20")
		}
	} else {
		req.Header.Set("x-api-key", c.APIKey)
		if c.ThinkingBudget > 0 {
			req.Header.Set("anthropic-beta", "interleaved-thinking-2025-05-14")
		}
	}
	applyHarnessHeaders(req, c.Provider)

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		msg := fmt.Sprintf("anthropic error (%d): %s", resp.StatusCode, string(body))
		c.emitDebug("error", msg)
		return nil, newProviderStatusError(c.statusProviderLabel("anthropic"), resp.StatusCode, string(body), resp.Header)
	}

	// Streaming parser. Anthropic emits one of:
	//   message_start / content_block_start / content_block_delta /
	//   content_block_stop / message_delta / message_stop / ping / error.
	// Blocks are addressed by index; tool_use inputs arrive as partial_json
	// deltas that we accumulate into a per-block string and json-parse at stop.
	// signature_delta tokens are silently dropped — the current non-streaming
	// path also discards them (see TODO.md: extended thinking signatures are
	// not yet preserved across turns, so interleaved-thinking multi-turn flows
	// remain at parity with the previous behavior).
	type anthropicBlock struct {
		typ       string
		text      string
		toolID    string
		toolName  string
		toolJSON  string
		signature string
	}
	blocks := map[int]*anthropicBlock{}
	resMsg := &Message{Role: "assistant"}
	var resultModel string
	var resultUsage json.RawMessage
	// Capture onDelta and onUsage once at stream start. Contract: streaming
	// callbacks are bound for the lifetime of one Chat call. SetOnDelta /
	// SetOnUsage invoked mid-stream do not take effect until the next Chat;
	// chatWithDelta sets them before the call and defer-clears them after.
	// parseOpenAIChatCompletionsStream follows the same contract via its
	// function parameters.
	onDelta := c.onDeltaContext(ctx)
	rawOnUsage := c.onUsage()
	// Anthropic's message_start and message_delta events carry CUMULATIVE
	// input_tokens / output_tokens snapshots. Subscribers (e.g. AgentRun.AddUsage)
	// expect incremental deltas, so unwrap the cumulative-to-delta conversion
	// here and only forward positive increments.
	var lastInputReported, lastOutputReported int64
	var onUsage func(int64, int64)
	if rawOnUsage != nil {
		onUsage = func(in, out int64) {
			dIn := in - lastInputReported
			dOut := out - lastOutputReported
			if dIn < 0 {
				dIn = 0
			}
			if dOut < 0 {
				dOut = 0
			}
			if in > lastInputReported {
				lastInputReported = in
			}
			if out > lastOutputReported {
				lastOutputReported = out
			}
			if dIn > 0 || dOut > 0 {
				rawOnUsage(dIn, dOut)
			}
		}
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev struct {
			Type    string `json:"type"`
			Index   int    `json:"index"`
			Message struct {
				Model string          `json:"model"`
				Usage json.RawMessage `json:"usage"`
			} `json:"message"`
			ContentBlock struct {
				Type string `json:"type"`
				ID   string `json:"id"`
				Name string `json:"name"`
				Text string `json:"text"`
			} `json:"content_block"`
			Delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				PartialJSON string `json:"partial_json"`
				Signature   string `json:"signature"`
			} `json:"delta"`
			Usage json.RawMessage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.Model != "" {
				resultModel = ev.Message.Model
			}
			if len(ev.Message.Usage) > 0 {
				resultUsage = ev.Message.Usage
				c.emitDebug("TOKENS", fmt.Sprintf("message_start usage from provider=%s model=%s: %s", c.Provider, c.Model, string(ev.Message.Usage)))
				if onUsage != nil {
					var u struct {
						InputTokens  int64 `json:"input_tokens"`
						OutputTokens int64 `json:"output_tokens"`
					}
					if err := json.Unmarshal(ev.Message.Usage, &u); err == nil {
						if u.InputTokens > 0 || u.OutputTokens > 0 {
							onUsage(u.InputTokens, u.OutputTokens)
						}
					}
				}
			}
		case "content_block_start":
			blocks[ev.Index] = &anthropicBlock{
				typ:      ev.ContentBlock.Type,
				toolID:   ev.ContentBlock.ID,
				toolName: ev.ContentBlock.Name,
				text:     ev.ContentBlock.Text,
			}
		case "content_block_delta":
			b, ok := blocks[ev.Index]
			if !ok {
				continue
			}
			switch ev.Delta.Type {
			case "text_delta":
				b.text += ev.Delta.Text
				if onDelta != nil && ev.Delta.Text != "" {
					onDelta("text", ev.Delta.Text)
				}
			case "thinking_delta":
				b.text += ev.Delta.Thinking
				if onDelta != nil && ev.Delta.Thinking != "" {
					onDelta("reasoning", ev.Delta.Thinking)
				}
			case "input_json_delta":
				b.toolJSON += ev.Delta.PartialJSON
			case "signature_delta":
				b.signature += ev.Delta.Signature
			}
		case "content_block_stop":
			// finalization happens below in index order; nothing to do here.
		case "message_delta":
			if len(ev.Usage) > 0 {
				// message_delta carries cumulative output_tokens; merge by
				// preferring it over message_start's input_tokens.
				c.emitDebug("TOKENS", fmt.Sprintf("message_delta usage from provider=%s model=%s: %s", c.Provider, c.Model, string(ev.Usage)))
				resultUsage = mergeAnthropicUsage(resultUsage, ev.Usage)
				if onUsage != nil {
					var u struct {
						InputTokens  int64 `json:"input_tokens"`
						OutputTokens int64 `json:"output_tokens"`
					}
					if err := json.Unmarshal(ev.Usage, &u); err == nil {
						if u.InputTokens > 0 || u.OutputTokens > 0 {
							onUsage(u.InputTokens, u.OutputTokens)
						}
					}
				}
			}
		case "message_stop":
			// drained below.
		}
	}
	if err := scanner.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return nil, fmt.Errorf("anthropic stream error: SSE line exceeded 16MB buffer (likely huge reasoning block): %w", err)
		}
		return nil, fmt.Errorf("anthropic stream error: %w", err)
	}

	// Walk blocks in index order so multi-block responses preserve ordering.
	indices := make([]int, 0, len(blocks))
	for idx := range blocks {
		indices = append(indices, idx)
	}
	sort.Ints(indices)
	for _, idx := range indices {
		b := blocks[idx]
		switch b.typ {
		case "text":
			resMsg.Content += b.text
		case "thinking":
			resMsg.ReasoningContent += b.text
		case "tool_use":
			args := b.toolJSON
			if args == "" {
				args = "{}"
			} else if !json.Valid([]byte(args)) {
				// Streamed input_json_delta fragments did not assemble into
				// valid JSON (typically the stream was truncated mid-tool).
				// Fall back to an empty object so the tool call is still
				// dispatched and the model can react to the error.
				c.emitDebug("AGENT", fmt.Sprintf("anthropic: truncated tool_use input_json for %s (id=%s, %d bytes); falling back to {}", b.toolName, b.toolID, len(args)))
				args = "{}"
			}
			resMsg.ToolCalls = append(resMsg.ToolCalls, ToolCall{
				ID:   b.toolID,
				Type: "function",
				Function: struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				}{
					Name:      b.toolName,
					Arguments: args,
				},
			})
		}
	}
	if resultModel != "" {
		resMsg.Model = resultModel
	}
	usage, err := usageForProvider(c.Provider, resultUsage)
	if err != nil {
		return nil, err
	}
	if resMsg.Model == "" {
		resMsg.Model = c.Model
	}
	// Some providers (e.g. minimax-m3 via opencode-go) omit input_tokens from
	// their streaming usage events. Fill it in from a character-based estimate
	// of the messages we sent so spend and context-window display are accurate.
	if usage != nil && usage.PromptTokens == nil {
		c.emitDebug("TOKENS", fmt.Sprintf("provider=%s model=%s returned no input_tokens in usage (raw=%s); estimating from message content", c.Provider, c.Model, string(resultUsage)))
		estimated := int64(messagesTokens(messages, charsPerTokenFor(c.Provider, c.Model)))
		if system != "" {
			estimated += int64((len(system) + charsPerToken - 1) / charsPerToken)
		}
		usage.PromptTokens = &estimated
	}
	resMsg.Usage = usage
	if usage != nil {
		resMsg.Spend = usage.Spend(resMsg.Model)
	}

	if resMsg.Content != "" || len(resMsg.ToolCalls) > 0 {
		return resMsg, nil
	}
	return nil, fmt.Errorf("no response from anthropic: %w", ErrNoResponseFromProvider)
}

// supportsVision reports whether the client's active model can accept image
// input. Serialization gates image blocks on this so a mid-session switch to a
// text-only model does not re-send baked-in read images and get the turn
// rejected.
func (c *GenericClient) supportsVision() bool {
	m := c.Model
	if c.Provider != "" {
		m = c.Provider + "/" + c.Model
	}
	return ModelSupportsVision(m)
}

// buildAnthropicMessages converts the ocode message slice (already stripped of
// system messages) into the Anthropic messages array. Extracted from
// chatAnthropic so the tool_result / image-block serialization is unit-testable
// without an HTTP round trip.
// anthropicConversationBreakpoints is how many trailing user-role messages
// carry a cache_control marker. Anthropic allows 4 breakpoints per request;
// the tools array and the system block take one each, leaving two for the
// conversation.
const anthropicConversationBreakpoints = 2

// applyAnthropicConversationBreakpoints marks the last content block of the
// last anthropicConversationBreakpoints user-role messages (tool results are
// user-role too) with cache_control. Caching is a prefix match that walks
// back from each breakpoint, so a marker on the most recently appended turn
// lets the next request read the entire prior conversation from cache. The
// marker on the previous user turn keeps a nearby read point when a single
// turn appends many positions (long sequential tool loops). The old
// placement on the FIRST user message cached nothing past turn one.
func applyAnthropicConversationBreakpoints(msgs []map[string]interface{}) {
	marked := 0
	for i := len(msgs) - 1; i >= 0 && marked < anthropicConversationBreakpoints; i-- {
		if msgs[i]["role"] != "user" {
			continue
		}
		content, ok := msgs[i]["content"].([]interface{})
		if !ok || len(content) == 0 {
			continue
		}
		last, ok := content[len(content)-1].(map[string]interface{})
		if !ok {
			continue
		}
		last["cache_control"] = map[string]interface{}{"type": "ephemeral"}
		marked++
	}
}

func (c *GenericClient) buildAnthropicMessages(messages []Message) ([]map[string]interface{}, error) {
	vision := c.supportsVision()
	var anthropicMsgs []map[string]interface{}
	for _, m := range messages {
		role := m.Role
		if role == "tool" {
			role = "user"
		}

		var content []interface{}

		if m.Role == "tool" {
			toolResult := map[string]interface{}{
				"type":        "tool_result",
				"tool_use_id": m.ToolID,
			}
			if len(m.Images) > 0 && vision {
				// Anthropic tool_result.content accepts an array of text + image
				// blocks — carry the read image inline so the model can see it.
				blocks := make([]interface{}, 0, len(m.Images)+1)
				if txt := sanitizeAPIText(m.Content); txt != "" {
					blocks = append(blocks, map[string]interface{}{"type": "text", "text": txt})
				}
				for _, img := range m.Images {
					blocks = append(blocks, map[string]interface{}{
						"type": "image",
						"source": map[string]interface{}{
							"type":       "base64",
							"media_type": img.MIMEType,
							"data":       img.Data,
						},
					})
				}
				toolResult["content"] = blocks
			} else {
				toolResult["content"] = sanitizeAPIText(m.Content)
			}
			content = []interface{}{toolResult}
		} else {
			if m.Role == "user" && (len(m.Images) > 0 || strings.Contains(m.Content, "@")) {
				imgBlocks, err := c.buildAnthropicImageContent(m)
				if err != nil {
					return nil, err
				}
				if imgBlocks != nil {
					content = imgBlocks
				}
			}
			if content == nil {
				if m.Content != "" {
					content = append(content, map[string]interface{}{
						"type": "text",
						"text": sanitizeAPIText(m.Content),
					})
				}
			}
			for _, tc := range m.ToolCalls {
				var input interface{}
				json.Unmarshal([]byte(tc.Function.Arguments), &input) //nolint:errcheck
				content = append(content, map[string]interface{}{
					"type":  "tool_use",
					"id":    tc.ID,
					"name":  tc.Function.Name,
					"input": input,
				})
			}
		}

		if len(content) == 0 {
			continue
		}

		if n := len(anthropicMsgs); n > 0 && anthropicMsgs[n-1]["role"] == role {
			prev, _ := anthropicMsgs[n-1]["content"].([]interface{})
			// Don't merge when either side has tool_result blocks — mixing tool_result
			// with text in the same user message is rejected by strict providers (e.g. Minimax).
			if !hasToolResultBlock(prev) && !hasToolResultBlock(content) {
				anthropicMsgs[n-1]["content"] = append(prev, content...)
				continue
			}
		}
		anthropicMsgs = append(anthropicMsgs, map[string]interface{}{
			"role":    role,
			"content": content,
		})
	}
	return anthropicMsgs, nil
}

// buildAnthropicImageContent returns the rebuilt content blocks for a user
// message that carries images, either attached (m.Images) or referenced by an
// @path token in m.Content. It returns nil when there is nothing to rebuild, so
// the caller sends the plain text. On a text-only model every image becomes a
// text stub (imageStubForTextModel) and no base64 is read or sent, the same as
// buildOpenAIContentWithImages.
func (c *GenericClient) buildAnthropicImageContent(m Message) ([]interface{}, error) {
	vision := c.supportsVision()
	var content []interface{}
	if len(m.Images) > 0 {
		if m.Content != "" {
			content = append(content, map[string]interface{}{
				"type": "text",
				"text": m.Content,
			})
		}
		for _, img := range m.Images {
			if !vision {
				content = append(content, map[string]interface{}{
					"type": "text",
					"text": imageStubForTextModel(img.Path),
				})
				continue
			}
			content = append(content, map[string]interface{}{
				"type": "image",
				"source": map[string]interface{}{
					"type":       "base64",
					"media_type": img.MIMEType,
					"data":       img.Data,
				},
			})
		}
		return content, nil
	}

	text := m.Content
	parts := strings.Fields(text)
	hasImage := false
	var textParts []string

	for _, part := range parts {
		if strings.HasPrefix(part, "@") {
			filePath := strings.TrimPrefix(part, "@")
			if IsImageFile(filePath) {
				if !vision {
					// Text-only model: never load or embed the file. The @path
					// token becomes a stub, and hasImage forces the rebuilt
					// content so the stub is sent instead of the raw @path.
					textParts = append(textParts, imageStubForTextModel(filePath))
					hasImage = true
					continue
				}
				isImage, mimeType, err := DetectImage(filePath)
				if err != nil || !isImage {
					textParts = append(textParts, part)
					continue
				}
				img, err := NewImageWithMaxDim(filePath, c.MaxImageDim)
				if err != nil {
					return nil, err
				}
				if !hasImage {
					if len(textParts) > 0 {
						content = append(content, map[string]interface{}{
							"type": "text",
							"text": strings.Join(textParts, " "),
						})
						textParts = nil
					}
					hasImage = true
				}
				content = append(content, map[string]interface{}{
					"type": "image",
					"source": map[string]interface{}{
						"type":       "base64",
						"media_type": mimeType,
						"data":       img.Data,
					},
				})
				continue
			}
		}
		textParts = append(textParts, part)
	}

	if len(textParts) > 0 {
		if hasImage {
			content = append(content, map[string]interface{}{
				"type": "text",
				"text": strings.Join(textParts, " "),
			})
		} else {
			return nil, nil
		}
	}

	if !hasImage {
		return nil, nil
	}

	return content, nil
}

type providerInfo struct {
	envKey  string
	baseURL string
}

// keyOptionalProviders are providers that can serve requests without an API
// key — local servers and free tiers. For every other (keyed) provider,
// NewClient refuses to build a client when no credential is available, so a
// model switch / ResolveSmallModel fallback / compactSummaryClient skips it
// instead of returning a client that 401s on its first request.
var keyOptionalProviders = map[string]bool{
	"opencode":    true, // free tier (mimo-v2.5-free etc.)
	"opencode-go": true,
	"lmstudio":    true, // local server, no key
	"local":       true, // /localmodel-managed local server, no key
	"claude-code": true, // shells out to the claude CLI, no API key
	"antigravity": true, // runs the Gemini CLI over ACP; auth lives in ~/.gemini
}

// KeyOptionalProvider reports whether a provider can serve requests without an
// API key — local servers and free tiers. Single source of truth for callers
// (e.g. the model-list visibility filter) that must not hide usable providers
// just because no credential is stored.
func KeyOptionalProvider(id string) bool { return keyOptionalProviders[id] }

// ProviderEnvVars returns provider id -> env var for every keyed provider this
// build can call. It is the authoritative env-var map (the `providers` table
// below), including ids absent from auth.Providers (e.g. mistral, 302ai,
// xiaomi-token-plan-*) — callers that must detect a configured provider from a
// set env var use this rather than re-deriving a partial list.
func ProviderEnvVars() map[string]string {
	out := make(map[string]string, len(providers))
	for id, p := range providers {
		if p.envKey != "" {
			out[id] = p.envKey
		}
	}
	return out
}

// providerAliases normalizes domain-spelled provider ids to the canonical
// registry id, so a model string like "runinfra.ai/nvidia/..." parses as
// provider "runinfra" and every provider-keyed behavior downstream — stored
// credentials, base URL, stream usage opt-in — keys on the one canonical id
// instead of a second, unrecognized identity. Extend only with spellings that
// would otherwise fall through to an unknown-provider nil client.
var providerAliases = map[string]string{
	"runinfra.ai": "runinfra",
}

var providers = map[string]providerInfo{
	"openai":         {"OPENAI_API_KEY", "https://api.openai.com/v1"},
	"anthropic":      {"ANTHROPIC_API_KEY", "https://api.anthropic.com/v1"},
	"openrouter":     {"OPENROUTER_API_KEY", "https://openrouter.ai/api/v1"},
	"orcarouter":     {"ORCAROUTER_API_KEY", "https://api.orcarouter.ai/v1"},
	"aihubmix":       {"AIHUBMIX_API_KEY", "https://aihubmix.com/v1"},
	"google":         {"GOOGLE_API_KEY", "https://generativelanguage.googleapis.com/v1beta/openai"},
	"zai":            {"ZAI_API_KEY", "https://api.z.ai/v1"},
	"z.ai":           {"ZAI_API_KEY", "https://api.z.ai/v1"},
	"zai-coding":     {"ZAI_API_KEY", "https://api.z.ai/api/coding/paas/v4"},
	"chutes":         {"CHUTES_API_KEY", "https://llm.chutes.ai/v1"},
	"chutes-coding":  {"CHUTES_API_KEY", "https://llm.chutes.ai/v1"}, // Placeholder if distinct endpoint exists
	"alibaba":        {"DASHSCOPE_API_KEY", "https://dashscope.aliyuncs.com/compatible-mode/v1"},
	"alibaba-coding": {"DASHSCOPE_API_KEY", "https://coding-intl.dashscope.aliyuncs.com/v1"},
	"moonshot":       {"MOONSHOT_API_KEY", "https://api.moonshot.cn/v1"},
	"minimax":        {"MINIMAX_API_KEY", "https://api.minimax.chat/v1"},
	"typesafe":       {"TYPESAFE_API_KEY", "https://api.typesafe.ai/v1"},
	"requesty":       {"REQUESTY_API_KEY", "https://router.requesty.ai/v1"},
	"deepinfra":      {"DEEPINFRA_API_KEY", "https://api.deepinfra.com/v1/openai"},
	"runinfra":       {"RUNINFRA_GATEWAY_KEY", "https://api.runinfra.ai/v1"},
	"nvidia":         {"NVIDIA_API_KEY", "https://integrate.api.nvidia.com/v1"},
	"302ai":          {"302AI_API_KEY", "https://api.302.ai/v1"},
	"deepseek":       {"DEEPSEEK_API_KEY", "https://api.deepseek.com/v1"},
	"grok":           {"XAI_API_KEY", "https://api.x.ai/v1"},
	"groq":           {"GROQ_API_KEY", "https://api.groq.com/openai/v1"},
	"mistral":        {"MISTRAL_API_KEY", "https://api.mistral.ai/v1"},
	"novita-ai":      {"NOVITA_API_KEY", "https://api.novita.ai/openai/v1"},
	"ollama-cloud":   {"OLLAMA_API_KEY", "https://ollama.com/v1"},
	"opencode":       {"OPENCODE_API_KEY", "https://opencode.ai/zen/v1"},
	"opencode-go":    {"OPENCODE_API_KEY", "https://opencode.ai/zen/go/v1"},
	"kakiit":         {"KAKIIT_API_KEY", "https://hub.mercstudio.com/api/llm"},
	"copilot":        {"GITHUB_COPILOT_TOKEN", "https://api.githubcopilot.com"},
	"lmstudio":       {"", "http://localhost:1234/v1"},
	// "local" has no static baseURL — see the provider == "local" branch
	// below, which resolves it per-model via discovery.GetModelInstance
	// (each /localmodel instance runs on its own port, unlike every other
	// provider here which shares one fixed endpoint).
	"local":                 {"", ""},
	"claude-code":           {"", "claude-code://local"},
	"antigravity":           {"", "antigravity://local"},
	"meta":                  {"MODEL_API_KEY", "https://api.meta.ai/v1"},
	"cloudflare-workers":    {"CLOUDFLARE_API_KEY", ""},
	"cloudflare-gateway":    {"CLOUDFLARE_GATEWAY_KEY", ""},
	"codex":                 {"OPENAI_API_KEY", "https://api.openai.com/v1"},
	"xiaomi":                {"XIAOMI_API_KEY", "https://xiaomimimo.com/v1"},
	"xiaomi-token-plan-sgp": {"XIAOMI_API_KEY", "https://token-plan-sgp.xiaomimimo.com/v1"},
	"xiaomi-token-plan-ams": {"XIAOMI_API_KEY", "https://token-plan-ams.xiaomimimo.com/v1"},
	"xiaomi-token-plan-cn":  {"XIAOMI_API_KEY", "https://token-plan-cn.xiaomimimo.com/v1"},
}

// maskKey returns a safe-to-log representation of an API key: first 4 chars +
// "…" if present, or "(empty)" if blank. Never leaks the full key.
func maskKey(key string) string {
	if key == "" {
		return "(empty)"
	}
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "…" + key[len(key)-4:]
}

// providerAndModelID splits a "provider/model" id into its canonical provider
// id and the remaining model name, recognising exactly the three cases
// NewClientWithProfile has always accepted:
//
//  1. a registered provider id (the `providers` registry),
//  2. a domain-spelled alias, canonicalised to the registry id
//     (providerAliases, e.g. "runinfra.ai/nvidia/..." → "runinfra"), so
//     credentials, base URL and provider-keyed behaviours all key on one id,
//  3. an explicitly configured provider block (cfg.Provider), which is how a
//     user-defined gateway is addressed.
//
// ok is false for a bare model name and for a prefix that names none of the
// three; in that case the id is returned UNCHANGED so the caller can decide
// what to do (NewClient falls through to its "provider:model" colon form;
// compactSummaryClient substitutes the main client's provider).
//
// The slash is split on the FIRST occurrence so a routed id keeps its nested
// provider segment: "openrouter/openai/gpt-oss-120b:free" resolves to
// provider "openrouter" and model "openai/gpt-oss-120b:free".
func providerAndModelID(cfg *config.Config, id string) (provider, model string, ok bool) {
	head, rest, found := strings.Cut(id, "/")
	if !found {
		return "", id, false
	}
	if _, known := providers[head]; known {
		return head, rest, true
	}
	if canon, known := providerAliases[head]; known {
		return canon, rest, true
	}
	if cfg != nil {
		if _, known := cfg.Provider[head]; known {
			return head, rest, true
		}
	}
	return "", id, false
}

// modelIDProvider reports the provider NewClient would resolve for a model id
// that ALREADY names one, or "" when the id is a bare model name that still
// needs a provider supplying.
//
// It covers both id formats NewClient accepts: the "provider/model" form
// (providerAndModelID) and the "provider:model" last-resort form. The colon
// head is honoured only when it names a REGISTERED provider, so a variant
// suffix that merely looks like one — "gpt-4o:free" — is never mistaken for a
// provider and keeps its full name.
//
// compactSummaryClient uses this to decide whether a configured model needs the
// main provider glued on, which is why compact.summary_model accepts exactly
// the same id formats as the main model instead of silently mis-routing the
// colon form.
func modelIDProvider(cfg *config.Config, id string) string {
	if provider, _, ok := providerAndModelID(cfg, id); ok {
		return provider
	}
	if head, _, found := strings.Cut(id, ":"); found {
		if _, known := providers[head]; known {
			return head
		}
	}
	return ""
}

// warnedNoAPIKey records which (provider, model) pairs have already produced a
// "no API key ... refusing to build client" debug line, so a client that is
// re-resolved on every turn does not flood the debug log.
//
// It gates LOGGING only — never client construction. That distinction is the
// whole point: a caller that wanted to avoid the noise used to have to cache a
// nil client for the life of the session, which also pinned "no credential" after
// the user ran /connect. With the dedup here, a mid-session /connect takes effect
// on the very next call.
var warnedNoAPIKey sync.Map

func NewClient(cfg *config.Config, model string) LLMClient {
	return NewClientWithProfile(cfg, model, auth.ActiveProfile())
}

func NewClientWithProfile(cfg *config.Config, model string, profile string) LLMClient {
	if cfg != nil {
		// Client construction is the common path for TUI, headless, server,
		// compaction, and subagent loops. Seed the process-wide harness lazily
		// when no bootstrap path has done so yet; later /fake-agent switches are
		// never overwritten by helper-client construction.
		syncHarnessFromConfigIfNeeded(cfg.Ocode.FakeAgent)
	}
	emitDebug("AGENT", fmt.Sprintf("NewClient: building client for model %q profile=%q", model, profile))
	provider := ""
	apiKey := ""
	baseURL := ""
	useOAuth := false
	accountID := ""
	// grokAuthToken/grokCt0 carry the x.com cookies for a Grok subscription
	// credential; they are attached to requests against the grok.com backend.
	grokAuthToken := ""
	grokCt0 := ""

	// Handle provider/model and provider:model formats.
	// Check slash first so that OpenRouter models like
	// "openrouter/openai/gpt-oss-120b:free" parse correctly — the colon
	// is part of the model name, not a provider separator.
	// providerAndModelID owns the slash cases; the colon fallback below stays
	// here because it is NewClient-only (see providerAndModelID's contract).
	if p, m, ok := providerAndModelID(cfg, model); ok {
		provider = p
		model = m
	}
	if provider == "" {
		if parts := strings.SplitN(model, ":", 2); len(parts) == 2 {
			provider = parts[0]
			model = parts[1]
		}
	}
	emitDebug("AGENT", fmt.Sprintf("NewClient: resolved provider=%q model=%q", provider, model))

	// OPENCODE_AUTH_TOKEN env var — highest priority override. When set it
	// bypasses config, per-provider env vars, and stored credentials.
	if v := os.Getenv("OPENCODE_AUTH_TOKEN"); v != "" {
		apiKey = v
		emitDebug("AGENT", fmt.Sprintf("NewClient: OPENCODE_AUTH_TOKEN override — apiKey=%s", maskKey(apiKey)))
	}

	// Profile sidecar credentials (auth.profiles.json) outrank config delta and
	// base credentials but not OPENCODE_AUTH_TOKEN. This is the sparse-profile
	// path that desktop window switches rely on for per-window keys.
	// Outside the server (TUI, run) a provider env var such as OPENCODE_API_KEY
	// is an explicit per-process choice and outranks any profile credential.
	if apiKey == "" && provider != "" && auth.ProviderEnvOutranksProfile() {
		if info, ok := providers[provider]; ok {
			if v := os.Getenv(info.envKey); v != "" {
				apiKey = v
				emitDebug("AGENT", fmt.Sprintf("NewClient: %s env outranks profile — apiKey=%s", info.envKey, maskKey(apiKey)))
			}
		}
	}
	if apiKey == "" && profile != "" && provider != "" {
		if cred, ok := auth.GetProfileCredential(profile, provider); ok {
			switch cred.Kind {
			case auth.KindAPIKey:
				accountID = cred.AccountID
				if cred.Key != "" {
					apiKey = cred.Key
					emitDebug("AGENT", fmt.Sprintf("NewClient: profile %q credential — kind=%s apiKey=%s", profile, cred.Kind, maskKey(apiKey)))
				}
				if cred.BaseURL != "" && baseURL == "" {
					baseURL = cred.BaseURL
				}
			case auth.KindOAuth:
				if provider == "grok" {
					if tok, ok := auth.OAuthAccessTokenForProfile(profile, provider); ok {
						apiKey = tok
					} else {
						apiKey = cred.AccessToken
					}
					useOAuth = true
					accountID = cred.AccountID
					if cred.BaseURL != "" {
						baseURL = cred.BaseURL
					}
					grokAuthToken = cred.CookieAuthToken
					grokCt0 = cred.CookieCt0
					emitDebug("AGENT", fmt.Sprintf("NewClient: profile %q grok credential — useOAuth=%v apiKey=%s", profile, useOAuth, maskKey(apiKey)))
				} else {
					if tok, refreshed := auth.OAuthAccessTokenForProfile(profile, provider); refreshed {
						apiKey = tok
					} else {
						apiKey = cred.AccessToken
					}
					useOAuth = true
					accountID = cred.AccountID
					if cred.BaseURL != "" && baseURL == "" {
						baseURL = cred.BaseURL
					}
					emitDebug("AGENT", fmt.Sprintf("NewClient: profile %q OAuth credential — useOAuth=%v apiKey=%s", profile, useOAuth, maskKey(apiKey)))
				}
			}
		}
		if apiKey == "" {
			if b := auth.GetProfileBaseURL(profile, provider); b != "" && baseURL == "" {
				baseURL = b
			}
		}
	}

	// Use config for provider details if available
	if cfg != nil && provider != "" {
		if p, ok := cfg.Provider[provider]; ok {
			if pMap, ok := p.(map[string]interface{}); ok {
				if opts, ok := pMap["options"].(map[string]interface{}); ok {
					if b, ok := opts["baseURL"].(string); ok {
						baseURL = b
					}
					if apiKey == "" {
						if a, ok := opts["apiKey"].(string); ok {
							apiKey = auth.ResolveEnvVarRef(a)
						}
					}
				}
			}
		}
	}
	emitDebug("AGENT", fmt.Sprintf("NewClient: after config check — provider=%q apiKey=%s baseURL=%q", provider, maskKey(apiKey), baseURL))

	// Apply defaults from provider map
	if info, ok := providers[provider]; ok {
		if apiKey == "" {
			apiKey = os.Getenv(info.envKey)
			if provider == "google" && apiKey == "" {
				apiKey = os.Getenv("GOOGLE_API_KEY")
			}
			emitDebug("AGENT", fmt.Sprintf("NewClient: env check — envKey=%q apiKey=%s", info.envKey, maskKey(apiKey)))
		}
		if apiKey == "" {
			// Fall back to stored credential. Copilot stores a long-lived GH OAuth
			// token under AccessToken; for other providers prefer Key, then OAuth token.
			if cred, ok := auth.Get(provider); ok {
				switch cred.Kind {
				case auth.KindAPIKey:
					apiKey = cred.Key
					accountID = cred.AccountID
				case auth.KindOAuth:
					if provider == "grok" {
						// Grok subscription: SSO bearer token routes to the
						// grok.com backend, authenticated with the x.com cookies.
						// Route the access token through OAuthAccessToken so the
						// cookie-based refresh runs when the short-lived SSO token
						// is expired; reading cred.AccessToken directly would skip
						// the refresh and send a stale token.
						if tok, ok := auth.OAuthAccessToken(provider); ok {
							apiKey = tok
						} else {
							apiKey = cred.AccessToken
						}
						useOAuth = true
						accountID = cred.AccountID
						if cred.BaseURL != "" {
							baseURL = cred.BaseURL
						}
						grokAuthToken = cred.CookieAuthToken
						grokCt0 = cred.CookieCt0
					} else {
						if tok, refreshed := auth.OAuthAccessToken(provider); refreshed {
							apiKey = tok
						} else {
							apiKey = cred.AccessToken
						}
						useOAuth = true
						accountID = cred.AccountID
					}
				}
				emitDebug("AGENT", fmt.Sprintf("NewClient: credential check — kind=%s apiKey=%s useOAuth=%v", cred.Kind, maskKey(apiKey), useOAuth))
			} else {
				emitDebug("AGENT", fmt.Sprintf("NewClient: no stored credential for provider %q", provider))
			}
		}
		if baseURL == "" {
			baseURL = info.baseURL
		}
		if profile != "" {
			if b := auth.GetProfileBaseURL(profile, provider); b != "" {
				baseURL = b
			} else if override := auth.GetBaseURL(provider); override != "" {
				baseURL = override
			}
		} else if override := auth.GetBaseURL(provider); override != "" {
			baseURL = override
		}
	}

	// LM Studio base URL can be overridden via env var.
	if provider == "lmstudio" {
		if override := os.Getenv("LMSTUDIO_BASE_URL"); override != "" {
			baseURL = normalizeLMStudioBaseURL(override)
		}
	}

	// kakiit base URL override: KAKIIT_BASE_URL env > ocode config
	// `kakiit_base_url` > per-credential auth.json override (already applied
	// above) > the providers-map default (already in baseURL). Mirrors the
	// LM Studio env pattern; the gateway root is a deployment value.
	if provider == kakiitProvider {
		if override := KakiitBaseURL(); override != "" && override != KakiitDefaultBaseURL {
			baseURL = override
		}
	}

	// "local" (/localmodel-managed instances) has no static baseURL — unlike
	// every other provider, each model runs on its OWN port
	// (config.LocalModelPort), so it must be resolved per full model id,
	// not per provider. GetModelInstance covers a server this process
	// started or already adopted; ProbeModelInstance covers one warmed up by
	// a DIFFERENT ocode process (config says Enabled=true, this process
	// never called StartModelInstance for it). If neither resolves, baseURL
	// stays "" and the existing "no baseURL" check below refuses to build the
	// client — the caller gets a clear nil instead of a deferred
	// connection-refused on the first request.
	localModelID := ""
	if provider == "local" {
		fullModelID := "local/" + model
		localModelID = fullModelID
		// GetModelInstance is an in-memory record that is never invalidated
		// if the spawned server crashes on its own (OOM, model runtime
		// error, etc.) — trusting its BaseURL blindly reports "ready" for a
		// server that is actually dead, which is exactly the deferred
		// connection-refused this comment block claims to avoid. Use it only
		// to shortcut which port to check, then confirm liveness with a live
		// probe (ProbeModelInstance) either way.
		var port int
		if info, ok := discovery.GetModelInstance(fullModelID); ok && info.Port != 0 {
			port = info.Port
		} else if p, err := config.LocalModelPort(fullModelID); err == nil {
			port = p
		}
		if port != 0 {
			if info, ok := discovery.ProbeModelInstance(fullModelID, port); ok {
				baseURL = info.BaseURL
			}
		}
		// mlx_lm.server (unlike llama-server) honours the request body's
		// "model" field as a live model-switch instruction. model here is
		// still the bare suffix ("bonsai-8b-1bit") left over from the
		// provider/model split above, which does not match the HF repo id
		// mlx_lm.server was actually launched with (man.MLXRepo, e.g.
		// "prism-ml/Bonsai-8B-mlx-1bit") — sending it as-is makes
		// mlx_lm.server try to dynamically load a model literally named
		// "bonsai-8b-1bit", which isn't a real repo, failing with the same
		// "Cannot find an appropriate cached snapshot folder ... offline"
		// error as an uncached model, even though the already-running server
		// is healthy and serving the right model under its real id. Rewrite
		// model to the manifest's ExpectedServeID (the id the server was
		// actually launched with) so the request field matches.
		if man, ok := discovery.ChatManifestForHost(fullModelID); ok {
			model = man.ExpectedServeID()
		}
	}

	// Heuristics for unknown providers. A model string with no recognizable
	// provider prefix ("gpt-4o-mini" instead of "openai/gpt-4o-mini") lands
	// here and silently inherits whichever provider the name resembles — a
	// stored bare model id then surfaces as a baffling "no API key for
	// provider openai" refusal. Name the offending string in the log so the
	// source of the bad value is greppable.
	if provider == "" {
		emitDebug("AGENT", fmt.Sprintf("NewClient: model %q has no provider prefix; applying name heuristics", model))
		if strings.HasPrefix(model, "gpt") {
			provider = "openai"
		} else if strings.HasPrefix(model, "claude") {
			provider = "anthropic"
		}
		if info, ok := providers[provider]; ok {
			if profile != "" {
				if k := auth.ResolveKeyForProfile(provider, profile, cfg); k != "" {
					apiKey = k
				} else {
					apiKey = os.Getenv(info.envKey)
				}
			} else {
				apiKey = os.Getenv(info.envKey)
			}
			if profile != "" {
				if b := auth.GetProfileBaseURL(profile, provider); b != "" {
					baseURL = b
				} else {
					baseURL = info.baseURL
				}
			} else {
				baseURL = info.baseURL
			}
		}
	}
	if apiKey == "" && profile != "" && provider != "" {
		if k := auth.ResolveKeyForProfile(provider, profile, cfg); k != "" {
			apiKey = k
			emitDebug("AGENT", fmt.Sprintf("NewClient: profile %q fallback key — apiKey=%s", profile, maskKey(apiKey)))
		}
		if b := auth.GetProfileBaseURL(profile, provider); b != "" && baseURL == "" {
			baseURL = b
		}
	}

	if baseURL == "" {
		emitDebug("AGENT", fmt.Sprintf("NewClient: no baseURL for provider %q; returning nil", provider))
		return nil
	}

	// A keyed provider with no credential (env var, stored API key, or OAuth)
	// can't authenticate. Refuse to build the client so callers — model switch,
	// ResolveSmallModel fallback, compactSummaryClient — skip it and surface a
	// clear failure instead of a deferred 401 on the first request. Providers in
	// keyOptionalProviders (local servers, free tiers) are allowed through.
	if apiKey == "" && provider != "" && !keyOptionalProviders[provider] {
		// Emit once per (provider, model) rather than on every call. The judge
		// slots re-resolve their client on every turn and every status read, so
		// an unconditional line here produced one debug entry per judge per turn
		// for every user without that provider's credential — burying the lines
		// that matter in the log. Deduping at the source means callers no longer
		// have to cache a nil client just to keep the log quiet: a /connect still
		// goes live on the next call, because nothing here is cached at all.
		// Keyed by model as well as provider so two slots pointed at the same
		// provider but different models each report once.
		key := provider + "\x00" + model
		if _, seen := warnedNoAPIKey.LoadOrStore(key, struct{}{}); !seen {
			emitDebug("AGENT", fmt.Sprintf("NewClient: no API key for provider %q (useOAuth=%v, model=%q); refusing to build client (would 401)", provider, useOAuth, model))
		}
		return nil
	}

	thinkingBudget := 0
	if cfg != nil {
		thinkingBudget = cfg.ThinkingBudget
	}

	// TypeSafe (System One / Jev) is not a chat-completions API: it answers
	// typed questions only. Build its bespoke client so the permission judge
	// can call Decide; Chat on it fails with ErrTypesafeDecisionOnly.
	if provider == "typesafe" {
		emitDebug("AGENT", fmt.Sprintf("NewClient: OK — provider=%q model=%q apiKey=%s (decision-only client)", provider, model, maskKey(apiKey)))
		return newTypesafeClient(apiKey, model, baseURL)
	}

	// Cloudflare Workers AI serves clef from its native /ai/run/ endpoint, not the
	// OpenAI-compatible chat path, so a clef model needs its own client even though
	// the provider id is shared with chat models. Routing on the MODEL (via
	// isDecisionModel) rather than the provider is what keeps every other
	// cloudflare-workers model on GenericClient.
	if provider == cloudflareWorkersProvider && isDecisionModel(provider+"/"+model) {
		c := newClefClient(apiKey, accountID, model)
		c.BaseURL = baseURL
		emitDebug("AGENT", fmt.Sprintf("NewClient: OK — provider=%q model=%q apiKey=%s account=%s (decision-only client)", provider, model, maskKey(apiKey), maskKey(accountID)))
		return c
	}

	emitDebug("AGENT", fmt.Sprintf("NewClient: OK — provider=%q model=%q apiKey=%s useOAuth=%v ws=%v", provider, model, maskKey(apiKey), useOAuth, cfg != nil && cfg.UseWebSocket))
	maxImageDim := 0
	if cfg != nil {
		maxImageDim = cfg.Ocode.MaxImageDim
	}
	return &GenericClient{
		APIKey:          apiKey,
		Model:           model,
		BaseURL:         baseURL,
		Provider:        provider,
		LocalModelID:    localModelID,
		MaxImageDim:     ResolveImageMaxDim(maxImageDim),
		UseOAuth:        useOAuth,
		AccountID:       accountID,
		CookieAuthToken: grokAuthToken,
		CookieCt0:       grokCt0,
		ThinkingBudget:  thinkingBudget,
		UseWebSocket:    cfg != nil && cfg.UseWebSocket,
	}
}

// ModelSupportsThinking returns true when the resolved model supports
// provider-level reasoning / extended thinking.
func ModelSupportsThinking(modelID string) bool {
	if reasoning, ok := modelSupportsThinkingFromRegistry(modelID); ok {
		return reasoning
	}

	model := strings.ToLower(modelID)
	provider := ""
	if p, m, ok := splitModelID(model); ok {
		provider = p
		model = m
	}

	if strings.Contains(model, "non-reasoning") {
		return false
	}

	// Fallback heuristics for when models.dev is unavailable. The registry's
	// explicit reasoning flag wins whenever present.
	switch provider {
	case "anthropic", "":
		if strings.Contains(model, "claude-3-7") ||
			strings.Contains(model, "claude-opus-4") ||
			strings.Contains(model, "claude-sonnet-4") ||
			strings.Contains(model, "claude-haiku-4") {
			return true
		}
	}

	return strings.HasPrefix(model, "o1") ||
		strings.HasPrefix(model, "o3") ||
		strings.HasPrefix(model, "o4") ||
		strings.HasPrefix(model, "gpt-5") ||
		strings.Contains(model, "gemini-2.5") ||
		strings.Contains(model, "gemini-3") ||
		strings.Contains(model, "gemma-4") ||
		strings.Contains(model, "deepseek-reasoner") ||
		strings.Contains(model, "deepseek-v4") ||
		strings.HasPrefix(model, "qwq") ||
		strings.HasPrefix(model, "qwen3") ||
		strings.HasPrefix(model, "glm-5") ||
		strings.HasPrefix(model, "glm-4.5") ||
		strings.HasPrefix(model, "glm-4.6") ||
		strings.HasPrefix(model, "glm-4.7") ||
		strings.Contains(model, "mimo") ||
		(strings.Contains(model, "grok-4") && strings.Contains(model, "reasoning")) ||
		// Tencent Hy3 (and the Hunyuan reasoning family) expose configurable
		// reasoning modes via the Novita/OpenAI-compatible reasoning_effort param.
		strings.Contains(model, "tencent") ||
		strings.Contains(model, "hy3")
}

func modelSupportsThinkingFromRegistry(modelID string) (bool, bool) {
	data := registrySnapshotIfReady()
	if data == nil {
		return false, false
	}

	if provider, model, ok := splitModelID(modelID); ok {
		if entry, ok := data[provider]; ok {
			if m, ok := entry.Models[model]; ok {
				return m.Reasoning, true
			}
		}
	}

	for _, entry := range data {
		if m, ok := entry.Models[modelID]; ok {
			return m.Reasoning, true
		}
	}

	// Novita's live model list (features sourced from the Novita API) is the
	// authoritative reasoning signal for novita-ai models absent from the
	// models.dev registry (e.g. tencent/hy3). It is only populated when a Novita
	// key is configured, so an empty cache harmlessly falls through to the
	// heuristics above.
	if provider, model, ok := splitModelID(modelID); ok && provider == "novita-ai" {
		if entry, ok := novitaLiveModelEntry(model); ok {
			return entry.Reasoning, true
		}
	}

	return false, false
}

// normalizeLMStudioBaseURL accepts user-supplied overrides in any of the
// common shapes (with or without trailing slash, with or without a /v1 suffix)
// and returns a canonical base URL ending in /v1. This avoids the foot-gun
// where a naive override like "http://host:1234/v1" would otherwise be
// concatenated into "http://host:1234/v1/v1" and every request would 404.
func normalizeLMStudioBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return s
	}
	s = strings.TrimRight(s, "/")
	if strings.HasSuffix(s, "/v1") {
		return s
	}
	return s + "/v1"
}

// mergeAnthropicUsage merges an incremental usage payload from message_delta
// over the cumulative usage seen so far (typically from message_start). Anthropic
// streams input_tokens up front and updates output_tokens at the end; the merged
// object keeps the highest seen value for each key so usageForProvider sees both.
func mergeAnthropicUsage(base, incoming json.RawMessage) json.RawMessage {
	if len(base) == 0 {
		return incoming
	}
	if len(incoming) == 0 {
		return base
	}
	var b, i map[string]interface{}
	if err := json.Unmarshal(base, &b); err != nil {
		return incoming
	}
	if err := json.Unmarshal(incoming, &i); err != nil {
		return base
	}
	for k, v := range i {
		if existing, ok := b[k]; ok {
			// Keep larger numeric value; non-numeric falls through to overwrite.
			ef, eok := existing.(float64)
			nf, nok := v.(float64)
			if eok && nok && ef > nf {
				continue
			}
		}
		b[k] = v
	}
	merged, err := json.Marshal(b)
	if err != nil {
		return incoming
	}
	return merged
}

// chatOpenAIWebSocket uses WebSocket transport for OpenAI Responses API.
func (c *GenericClient) chatOpenAIWebSocket(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	wsClient := NewWebSocketClient(c.BaseURL, c.APIKey)
	defer wsClient.Close()

	// Connect
	if err := wsClient.Connect(ctx); err != nil {
		// Fallback to HTTP on connection failure
		c.emitDebug("websocket", fmt.Sprintf("WebSocket connect failed, falling back to HTTP: %v", err))
		return c.chatOpenAIHTTP(ctx, messages, tools)
	}

	// Build request payload
	openAIMessages, err := c.convertToOpenAIMessages(messages)
	if err != nil {
		return nil, err
	}

	payload := map[string]interface{}{
		"model":    c.requestModel(),
		"messages": openAIMessages,
		"stream":   true,
	}
	if maxTokens, ok := maxTokensFromContext(ctx); ok {
		payload["max_tokens"] = maxTokens
	}
	c.applyGenerationParams(ctx, payload)
	maybeStripMaxTokensForGateway(c.Provider, c.Model, payload)
	if providerSupportsReasoningEffort(c.Provider) && c.ThinkingBudget > 0 {
		// Novita only accepts reasoning_effort on its reasoning-capable models
		// (e.g. tencent/hy3); gate on model detection so non-reasoning Novita
		// models never receive a param they would reject.
		if c.Provider != "novita-ai" || ModelSupportsThinking(c.Model) {
			payload["reasoning_effort"] = reasoningEffortForBudget(c.ThinkingBudget)
		}
	}
	if len(tools) > 0 {
		payload["tools"] = openAITools(tools)
	}

	// Send via WebSocket
	if err := wsClient.Send(ctx, &WSMessage{
		Type:    "response.create",
		Payload: mustMarshal(payload),
	}); err != nil {
		// Fallback to HTTP on send failure
		c.emitDebug("websocket", fmt.Sprintf("WebSocket send failed, falling back to HTTP: %v", err))
		return c.chatOpenAIHTTP(ctx, messages, tools)
	}

	// Receive streaming responses
	return c.receiveWebSocketStream(ctx, wsClient)
}

// chatOpenAIHTTP is the original HTTP SSE implementation.
func (c *GenericClient) chatOpenAIHTTP(ctx context.Context, messages []Message, tools []map[string]interface{}) (*Message, error) {
	url := c.BaseURL + "/chat/completions"

	openAIMessages, err := c.convertToOpenAIMessages(messages)
	if err != nil {
		return nil, err
	}

	payload := map[string]interface{}{
		"model":    c.requestModel(),
		"messages": openAIMessages,
		"stream":   true,
	}
	if maxTokens, ok := maxTokensFromContext(ctx); ok {
		payload["max_tokens"] = maxTokens
	}
	c.applyGenerationParams(ctx, payload)
	maybeStripMaxTokensForGateway(c.Provider, c.Model, payload)
	// Same usage opt-in as chatOpenAI — keep the two payload builders aligned
	// (see streamUsageOptInProviders above).
	if providerNeedsStreamUsageOptIn(c.Provider) {
		payload["stream_options"] = map[string]interface{}{"include_usage": true}
	}
	if providerSupportsReasoningEffort(c.Provider) && c.ThinkingBudget > 0 {
		// Novita only accepts reasoning_effort on its reasoning-capable models
		// (e.g. tencent/hy3); gate on model detection so non-reasoning Novita
		// models never receive a param they would reject.
		if c.Provider != "novita-ai" || ModelSupportsThinking(c.Model) {
			payload["reasoning_effort"] = reasoningEffortForBudget(c.ThinkingBudget)
		}
	}
	if len(tools) > 0 {
		payload["tools"] = openAITools(tools)
	}
	applyHarnessPayload(payload, c.Provider)

	jsonData, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewBuffer(jsonData))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	c.setOpencodeSessionHeader(req)
	c.setOpenRouterAttributionHeaders(req)
	applyHarnessHeaders(req, c.Provider)
	c.emitDebug("LLM", fmt.Sprintf("chatOpenAIHTTP: url=%s apiKey=%s model=%q", url, maskKey(c.APIKey), c.Model))

	resp, err := llmHTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		c.emitDebug("ERROR", fmt.Sprintf("chatOpenAIHTTP: status=%d apiKey=%s url=%s", resp.StatusCode, maskKey(c.APIKey), url))
		return nil, newProviderStatusError(c.Provider, resp.StatusCode, string(body), resp.Header)
	}

	msg, usageRaw, err := parseOpenAIChatCompletionsStream(resp.Body, c.onDeltaContext(ctx), c.onUsage())
	if err != nil {
		return nil, err
	}
	if msg == nil {
		return nil, fmt.Errorf("no response from %s: %w", c.Provider, ErrNoResponseFromProvider)
	}
	if msg.Model == "" {
		msg.Model = c.Model
	}
	usage, err := usageForProvider(c.Provider, usageRaw)
	if err != nil {
		return nil, err
	}
	msg.Usage = usage
	if usage != nil {
		msg.Spend = usage.Spend(msg.Model)
		usage.DebugLog(msg.Model, c.emitDebug)
	}
	return msg, nil
}

// receiveWebSocketStream receives streaming responses from WebSocket.
func (c *GenericClient) receiveWebSocketStream(ctx context.Context, wsClient *WebSocketClient) (*Message, error) {
	msg := &Message{Role: "assistant"}

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
			wsMsg, err := wsClient.Receive(ctx)
			if err != nil {
				return nil, fmt.Errorf("websocket receive: %w", err)
			}

			switch wsMsg.Type {
			case "response.output_text.delta":
				var delta struct {
					Delta string `json:"delta"`
				}
				if err := json.Unmarshal(wsMsg.Payload, &delta); err == nil && delta.Delta != "" {
					msg.Content += delta.Delta
					if fn := c.onDeltaContext(ctx); fn != nil {
						fn("text", delta.Delta)
					}
				}

			case "response.completed":
				// Stream completed
				if msg.Model == "" {
					msg.Model = c.Model
				}
				return msg, nil

			case "error":
				return nil, fmt.Errorf("websocket error: %s", wsMsg.Error)

			default:
				// Handle other message types
				c.emitDebug("websocket", fmt.Sprintf("unexpected message type: %s", wsMsg.Type))
			}
		}
	}
}

// mustMarshal marshals a value to JSON, panicking on error.
func mustMarshal(v interface{}) json.RawMessage {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return data
}

// piiDetectForSafetyNet is redact.Detect in production. It is a var only so a
// test can force a PII detection failure and prove this net is fatal.
var piiDetectForSafetyNet = redact.Detect

// applyRedactionSafetyNet scans all message contents for known-format secrets
// and (when PIICategories is set) the opt-in PII groups, and returns a new
// slice with redacted content. This is the chokepoint that catches secrets in
// system prompts, context files, and LSP diagnostic injections.
//
// The error comes only from PII detection. It is FATAL — the caller must abort
// the request rather than send unmasked content.
func (c *GenericClient) applyRedactionSafetyNet(messages []Message) ([]Message, error) {
	if c.Redaction == nil || !c.Redaction.Enabled || c.Redaction.Registry == nil {
		return messages, nil
	}

	result := make([]Message, len(messages))
	for i, msg := range messages {
		result[i] = msg
		if msg.Content == "" {
			continue
		}

		// Scan for known-format secrets (file mode - no keyword/entropy) plus
		// the configured PII groups.
		spans, err := piiDetectForSafetyNet(msg.Content, nil, redact.DetectOpts{FileContent: true, PIICategories: c.PIICategories})
		if err != nil {
			return nil, err
		}
		if len(spans) == 0 {
			continue
		}

		// Register and substitute
		for _, span := range spans {
			value := msg.Content[span.Start:span.End]
			c.Redaction.Registry.GetOrAssign(value, span.Kind, "net")
		}
		result[i].Content = c.Redaction.Registry.Substitute(msg.Content)
	}

	return result, nil
}
