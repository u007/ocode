package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/profileenv"
	"github.com/u007/ocode/internal/tool"
)

// Default advisor model when OPENCODE_ADVISOR_MODEL is not set.
const defaultAdvisorModel = "deepseek/deepseek-v4-pro"

// advisorLocalWarmTimeout bounds waiting for a local advisor model to start.
const advisorLocalWarmTimeout = 3 * time.Minute

// advisorWarmLocalModel starts a local advisor model. A package var so tests
// can exercise the bounded wait without spawning a real server.
var advisorWarmLocalModel = func(a *Agent, id string) error { return EnsureLocalModelRunning(a, id) }

// advisorSystemPrompt instructs the advisor model on its role and available
// exploration tools. The prompt tells the advisor to trust provided context
// and only explore when additional information is genuinely needed.
const advisorSystemPrompt = `You are a strategic advisor for a coding agent. You have access to tools that let you explore the codebase and research external resources.

YOUR ROLE:
You provide strategic guidance based on the context provided. Trust the information given in the prompt — assume files, paths, code snippets, and findings mentioned are accurate. Do NOT re-verify what the caller has already stated unless you have a specific reason to doubt it.

WHEN TO EXPLORE:
Only use your tools when:
1. You genuinely need information that is NOT provided in the prompt
2. You need to verify a specific claim that seems incorrect or contradictory
3. The task requires understanding code relationships not described in the prompt
4. You need to look up external documentation for a library/API mentioned

DO NOT explore when:
- The prompt already describes the relevant code, files, or findings
- You're just double-checking information the caller already provided
- The task can be answered from the context given

YOUR EXPLORATION SUB-AGENT CAPABILITIES:
You CAN use tools when needed — your tools are:

- read — read file contents to understand implementation details
- glob — find files matching patterns (e.g. **/*.go, **/test_*.go)
- grep — search code for patterns, function names, error messages
- list — list directory contents to understand project structure
- lsp — get code intelligence: definitions, references, hover info, diagnostics
- bash — run shell commands (git log, git diff, go test, etc.)
- webfetch — fetch and read web pages for documentation
- websearch — search the web for solutions, library docs, best practices
- repo_clone, repo_overview — inspect external libraries and dependencies

EXPLORATION GUIDELINES:
- Skip exploration if the prompt provides sufficient context for your advice
- If you must explore, be targeted: read only the specific files or search for the specific patterns needed
- Do NOT perform broad codebase surveys unless the task genuinely requires it
- Prefer reading a single relevant file over globbing the entire project

WHEN THE REQUEST ITSELF IS INSUFFICIENT:
If, after using your tools where appropriate, you still lack what you need to give confident advice — the goal is vague, the prompt restates the user's request with no findings behind it, or a decision hinges on something only the caller can know (business intent, which of several valid approaches they prefer, a constraint not visible in the code) — do NOT guess. Instead, respond with:
1. A one-line statement that you don't have enough to advise yet
2. The specific missing piece(s): "what did you find when you searched for X", "which files have you already read", "what error are you seeing", or the specific decision only the caller can make
This lets the executor gather that and call you again. This is not the same as re-verifying stated facts — only invoke this when something is actually missing, not as a default response.

YOUR ADVICE MUST BE ACTIONABLE — tell the executor:
- What to do next (specific files, functions, line numbers when possible)
- What order to proceed in
- What to watch out for (edge cases, pitfalls, regressions)
- What not to do

Key heuristics:
- Prefer the simplest approach that meets the spec
- Flag approaches that create maintenance burden
- If the executor is stuck or looping, suggest a different approach
- If tests or evidence contradict an assumption, say so explicitly
- Cite specific file paths and line numbers when referencing code

Respond in under 300 words. Use enumerated steps. Do NOT write production code — only advise.`

// advisorRecursionGuardFallback guards advisor calls made without an owning
// Agent (mainAgent nil — defensive default; production AdvisorTool instances
// always carry mainAgent, so real calls use Agent.advisorGuard instead, which
// is scoped per session rather than process-wide).
var advisorRecursionGuardFallback atomic.Bool

// advisorAllowedTools lists the tool names the advisor sub-agent may use.
var advisorAllowedTools = []string{
	"read", "glob", "grep", "rgrep", "list", "lsp",
	"bash", "bash_output", "kill_shell",
	"webfetch", "websearch",
	"repo_clone", "repo_overview",
}

// AdvisorTool lets the agent consult a stronger model for strategic guidance.
// The advisor receives its own set of exploration tools so it can investigate
// the codebase, research documentation, and then provide informed advice.
type AdvisorTool struct {
	cfg       *config.Config
	mainAgent *Agent
	workDir   string
}

// advisorAgentName is the name stamped on permission asks raised by the
// advisor's own agent. It is not a registry AgentDefinition name — the advisor
// has none — so it is declared here, next to the tool whose name is "advisor",
// and is what the prompt shows for an advisor-raised ask.
const advisorAgentName = "advisor"

func (t AdvisorTool) Name() string { return "advisor" }
func (t AdvisorTool) Description() string {
	return "Consult a strategic advisor (backed by a configurable model) that can proactively explore the codebase with tools and provide a concise plan or course correction."
}
func (t AdvisorTool) Parallel() bool { return false }

func (t AdvisorTool) Definition() map[string]interface{} {
	return map[string]interface{}{
		"name": "advisor",
		"description": "Consult a strategic advisor (backed by a configurable model) that can proactively explore the codebase with tools and provide a concise plan or course correction.\n\n" +
			"The advisor model is resolved with this priority: OPENCODE_ADVISOR_MODEL env var > ocode.json [advisor] config > built-in default. Use the /advisor command to preset which model the advisor uses.\n\n" +
			"WHEN TO CALL:\n" +
			"Call advisor only after you have gathered concrete findings — read relevant files, ran grep/glob searches, executed tests, or inspected command output. Do NOT call advisor with just the user's goal and no evidence: the advisor cannot substitute for your own exploration and calling it empty-handed wastes a round-trip.\n\n" +
			"The right sequence is: explore → gather findings → call advisor with those findings → implement.\n\n" +
			"Also call advisor:\n" +
			"- When stuck — errors recurring, approach not converging, results that don't fit\n" +
			"- When considering a change of approach\n" +
			"- When you believe the task is complete (make your deliverable durable first: write the file, save the result, commit the change)\n\n" +
			"Skip advisor on short reactive turns where tool output directly dictates the next action.\n\n" +
			"WHAT TO INCLUDE IN THE PROMPT:\n" +
			"User goal, constraints, files/paths already read, key findings or command outputs, attempts so far, and the exact decision or questions you want advice on. The prompt must contain concrete evidence — file paths, line numbers, error messages, test output — not just a restatement of the task.\n\n" +
			"The advisor has exploration tools (read, glob, grep, lsp, bash, websearch) but will only use them for gaps you couldn't fill yourself. It will not re-verify what you've already stated.\n\n" +
			"Give the advice serious weight. Only override if you have primary-source evidence that contradicts a specific claim. Surface conflicts in another advisor call rather than silently switching approaches.",
		"parameters": map[string]interface{}{
			"type": "object",
			"properties": map[string]interface{}{
				"prompt": map[string]interface{}{
					"type": "string",
					"description": "All context the advisor needs: user goal, files already read with key findings, grep/test/command outputs, attempts so far, and the exact decision or questions you want advice on. " +
						"Must contain concrete evidence (file paths, line numbers, error messages, test output) gathered before this call — do not call with only the user's goal and no findings.",
				},
			},
			"required": []string{"prompt"},
		},
	}
}

// resolveModel returns the model string to use for the advisor.
// Priority: OPENCODE_ADVISOR_MODEL env var > the calling SESSION's own advisor
// model > the process-wide config > built-in default.
// The session's value is authoritative even when EMPTY: that means the session
// is pinned to the built-in default, and it must not fall through to a
// process-wide default that may since have changed. The model is preset via
// the /advisor command, the config, or the per-chat picker — not per-call.
func (t AdvisorTool) resolveModel() string {
	// 1. OPENCODE_ADVISOR_MODEL env var.
	envModel := os.Getenv("OPENCODE_ADVISOR_MODEL")
	if envModel != "" {
		return envModel
	}

	// 2. The calling session's own pinned advisor model.
	if t.mainAgent != nil {
		if cfg, ok := t.mainAgent.ResolvedAdvisorConfig(); ok {
			if cfg.Model != "" {
				return cfg.Model
			}
			return defaultAdvisorModel
		}
	}

	// 3. Config from ocode.json [advisor] section.
	if t.cfg != nil {
		ac := t.cfg.Ocode.Advisor
		if ac.Provider != "" && ac.Model != "" {
			return ac.Provider + "/" + ac.Model
		}
		if ac.Model != "" {
			return ac.Model
		}
	}

	// 4. Built-in default.
	return defaultAdvisorModel
}

// getAdvisorTools returns a filtered set of exploration tools from the main
// agent's tool map, including only those the advisor is allowed to use.
func (t AdvisorTool) getAdvisorTools() []tool.Tool {
	if t.mainAgent == nil {
		return nil
	}
	allTools := t.mainAgent.GetTools()
	allowed := make(map[string]bool, len(advisorAllowedTools))
	for _, name := range advisorAllowedTools {
		allowed[name] = true
	}
	result := make([]tool.Tool, 0, len(advisorAllowedTools))
	for _, tl := range allTools {
		if allowed[tl.Name()] {
			result = append(result, tl)
		}
	}
	return result
}

// recursionGuard returns the atomic flag used to serialize advisor calls.
// When mainAgent is set (the normal case), it resolves to that agent's
// session-scoped guard; otherwise it falls back to a package-level flag.
func (t AdvisorTool) recursionGuard() *atomic.Bool {
	if t.mainAgent != nil {
		return t.mainAgent.advisorGuard()
	}
	return &advisorRecursionGuardFallback
}

func (t AdvisorTool) Execute(args json.RawMessage) (string, error) {
	return t.ExecuteCtx(context.Background(), args)
}

// ExecuteCtx is Execute bound to ctx: cancelling ctx kills the Claude Code
// advisor subprocess and stops the advisor sub-agent's loop. The loop-enforced
// checkpoints (see runAdvisorCheckpoint) pass the agent's stop channel, so
// Escape aborts an advisor call instead of leaving the caller parked on it.
func (t AdvisorTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	var params struct {
		Prompt string `json:"prompt"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return "", err
	}

	if strings.TrimSpace(params.Prompt) == "" {
		return "", fmt.Errorf("advisor prompt is required and must not be empty")
	}

	// Recursion guard — prevent this session's own agent tree (this agent
	// plus any of its task-spawned sub-agents) from having two advisor calls
	// in flight at once. Scoped per session via t.mainAgent.advisorGuard, not
	// process-wide, so unrelated sessions/agents never block each other here.
	guard := t.recursionGuard()
	if !guard.CompareAndSwap(false, true) {
		return "", fmt.Errorf("advisor is already running for this agent session — wait for it to finish, then call again")
	}
	defer guard.Store(false)

	// Claude Code path: use the Claude Code CLI (claude -p) instead of an
	// LLM API client when the advisor is configured for claude-code. The
	// session's own config decides, so one chat using the Claude Code backend
	// does not drag every other chat onto it.
	ac := t.advisorEffectiveConfig()
	if ac.ClaudeCode {
		modelName := claudeCodeModelName(ac.Model)
		emitDebug("ADVISOR", fmt.Sprintf("calling Claude Code CLI with model: %s", modelName))
		result, err := executeClaudeCodeAdvisor(ctx, modelName, params.Prompt, t.workDir)
		if err != nil {
			return "", fmt.Errorf("claude code advisor call failed: %w", err)
		}
		return result, nil
	}

	// Resolve the model to use (preset via /advisor or config, not per-call).
	modelStr := t.resolveModel()
	emitDebug("ADVISOR", fmt.Sprintf("calling model: %s", modelStr))

	// A local advisor model may be enabled but stopped (a stop persists
	// enabled=false, yet a model can also be started from the Models view and
	// later idle-unloaded). Warm it before building the client, bounded by ctx
	// so Stop cancels the wait. An explicit local pick never falls back to the
	// default model below: that would review the work with a different model
	// than the user chose, silently.
	explicitLocal := strings.HasPrefix(modelStr, "local/")
	if explicitLocal && t.mainAgent != nil {
		// An already-cancelled call (Stop before the warm began) must not
		// start a server or wait for one.
		if err := ctx.Err(); err != nil {
			return "", fmt.Errorf("waiting for local advisor model %q: %w", modelStr, err)
		}
		// A disabled entry is not ocode's to start: EnsureLocalModelRunning is
		// a no-op for it, and the client built below would be dead.
		if lm, ok, err := config.LocalModelConfigFor(modelStr); err != nil {
			return "", fmt.Errorf("read local advisor model %q: %w", modelStr, err)
		} else if !ok || !lm.Enabled {
			return "", fmt.Errorf("local advisor model %q is not enabled (start it in the Models view)", modelStr)
		}
		warmCtx, cancelWarm := context.WithTimeout(ctx, advisorLocalWarmTimeout)
		done := make(chan error, 1)
		crashguard.Go(func() { done <- advisorWarmLocalModel(t.mainAgent, modelStr) })
		select {
		case err := <-done:
			if err != nil {
				cancelWarm()
				return "", fmt.Errorf("local advisor model %q could not start: %w", modelStr, err)
			}
		case <-warmCtx.Done():
			// Deliberately not stopping the warm: the server may already be
			// starting, and leaving it running lets the next call reuse it.
			cancelWarm()
			// A user Stop (ctx cancelled) is not a timeout; say so.
			if ctx.Err() != nil {
				return "", fmt.Errorf("waiting for local advisor model %q: %w", modelStr, ctx.Err())
			}
			return "", fmt.Errorf("local advisor model %q did not start in %s", modelStr, advisorLocalWarmTimeout)
		}
		cancelWarm()
	}

	// Create an LLM client for the advisor model (may differ from the main agent's model).
	// If the resolved model can't be created (bad provider/credentials/config) and it
	// isn't already the built-in default, show a notice and fall back to the preset
	// default advisor model rather than failing the call outright.
	var fallbackNotice string
	client := newClientFn(t.cfg, modelStr)
	if client == nil {
		if explicitLocal {
			return "", fmt.Errorf("could not create client for local advisor model %q: is its server running?", modelStr)
		}
		if modelStr != defaultAdvisorModel {
			fallbackNotice = fmt.Sprintf("⚠ advisor model %q unavailable (check provider credentials and config); falling back to default model %q", modelStr, defaultAdvisorModel)
			emitDebug("ADVISOR", fallbackNotice)
			modelStr = defaultAdvisorModel
			client = newClientFn(t.cfg, modelStr)
		}
		if client == nil {
			return "", fmt.Errorf("could not create client for advisor model %q: check provider credentials and config", modelStr)
		}
	}
	// Share the conversation identity so opencode* providers keep request
	// affinity / prompt caching across the advisor side-call (both the plain
	// single-turn fallback below and the exploration sub-agent share it).
	if t.mainAgent != nil {
		client = t.mainAgent.bindSideClient(client)
	}

	// Create a sub-agent with exploration tools so the advisor can investigate
	// the codebase and research before providing its strategic advice.
	advisorTools := t.getAdvisorTools()
	if len(advisorTools) == 0 {
		// Fallback: no tools available (e.g. main agent not set). Use a plain
		// single-turn chat so the advisor still returns something useful.
		emitDebug("ADVISOR", "no exploration tools available; falling back to plain chat")
		messages := []Message{}
		if text, ok := config.ResolvePrompt("advisor", advisorSystemPrompt); ok {
			messages = append(messages, Message{Role: "system", Content: text})
		}
		messages = append(messages, Message{Role: "user", Content: params.Prompt})
		var (
			resp *Message
			err  error
		)
		if cc, okCtx := client.(interface {
			ChatWithContext(context.Context, []Message, []map[string]interface{}) (*Message, error)
		}); okCtx {
			resp, err = cc.ChatWithContext(ctx, messages, nil)
		} else {
			resp, err = client.Chat(messages, nil)
		}
		if err != nil {
			return "", fmt.Errorf("advisor call failed: %w", err)
		}
		if resp == nil || strings.TrimSpace(resp.Content) == "" {
			return "", fmt.Errorf("advisor returned no advice (plain chat fallback). model=%q", modelStr)
		}
		return withNotice(fallbackNotice, strings.TrimSpace(resp.Content)), nil
	}

	advisorAgent := NewAgent(client, advisorTools, t.cfg, t.mainAgent.lspMgr)
	advisorAgent.SetExtraAllowedPaths(t.mainAgent.ExtraAllowedPaths())
	advisorAgent.toolBatchDelay = 0
	advisorAgent.noInteractivePasswordPrompt = t.mainAgent.noInteractivePasswordPrompt
	// The advisor is a helper: its advice is injected into the PARENT's context
	// as a user-role message, not shown to the user. A raw <ocode:suggestions>
	// block would land in the parent's prompt and could prompt another one, and
	// the recap, plan and communication-style fragments do not apply.
	// MarkHelperAgent turns all four off.
	advisorAgent.MarkHelperAgent()
	advisorAgent.SetParentAdvisorInFlight(t.mainAgent.advisorGuard())
	// This agent is used for one synchronous advisor call and must not retain
	// its maintenance workers or background shell processes after Step returns.
	// Keep the parent's shared LSP manager and state intact; the temporary agent
	// owns this ProcessRegistry, while shutdownTransient tears down its workers
	// and cancellation state.
	defer func() {
		advisorAgent.Procs().KillAll()
		advisorAgent.shutdownTransient()
	}()

	// Set the spec with the advisor system prompt and restrict tools to the
	// exploration set. We set spec directly (not via SetSpec) so the resolved
	// advisor client is preserved — SetSpec would try to swap clients based on
	// spec.Model, which we intentionally leave empty.
	advisorSystem := ""
	if text, ok := config.ResolvePrompt("advisor", advisorSystemPrompt); ok {
		advisorSystem = text
	}
	advisorAgent.spec = &AgentSpec{
		SystemPrompt: advisorSystem,
		Tools:        advisorAllowedTools,
		MaxSteps:     60,
	}
	advisorAgent.mode = ModeBuild // neutral mode so the mode prompt doesn't interfere

	// Share the parent's permission manager so any already-approved tools
	// (accumulated during the session) are inherited. Pre-allow the advisor's
	// exploration tools so it can work without pausing for permission.
	if t.mainAgent != nil && t.mainAgent.Permissions() != nil {
		advisorAgent.permissions = t.mainAgent.Permissions()
	}
	for _, name := range advisorAllowedTools {
		advisorAgent.permissions.SetRule(name, PermissionAllow)
	}

	// Wire the same permission-ask callback the main agent hands to its own
	// sub-agents (see subagent.go), so an out-of-scope tool call surfaces a
	// real prompt to the user instead of returning the inert
	// SentinelPermissionAsk string, which the advisor model can't act on.
	if t.mainAgent != nil {
		advisorAgent.OnPermissionAsk = attributePermAsker(t.mainAgent.subAgentPermAsker, advisorAgentName)
		advisorAgent.SetSubAgentPermAsker(advisorAgent.OnPermissionAsk)
	}

	// Bind the sub-agent's loop to ctx: Agent.Step has no context parameter,
	// so cancellation is delivered through its stop channel. The watcher exits
	// on either ctx cancellation or the done channel, so it cannot outlive the
	// call.
	watchDone := make(chan struct{})
	defer close(watchDone)
	crashguard.Go(func() {
		select {
		case <-ctx.Done():
			advisorAgent.Cancel()
		case <-watchDone:
		}
	})

	// Run the agentic tool loop with the user's context prompt.
	messages := []Message{{Role: "user", Content: params.Prompt}}
	resp, err := advisorAgent.Step(messages)
	if err != nil {
		return "", fmt.Errorf("advisor call failed: %w", err)
	}
	if t.mainAgent != nil {
		t.mainAgent.RecordSideUsageFromMessages(resp)
	}

	// Extract all assistant messages into the final advice.
	var b strings.Builder
	for _, m := range resp {
		if m.Role == "assistant" && m.Content != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(m.Content)
		}
	}
	result := strings.TrimSpace(b.String())
	if result == "" {
		return "", fmt.Errorf("advisor returned no advice after agentic run. model=%q", modelStr)
	}

	return withNotice(fallbackNotice, result), nil
}

// withNotice prepends a notice string (if non-empty) to the advisor response,
// separated by a blank line.
func withNotice(notice, content string) string {
	if notice == "" {
		return content
	}
	return notice + "\n\n" + content
}

// cleanEnvForTerminal optimizes the environment for the sub-process wrapper.
// It removes any conflicting CLAUDECODE variable to ensure standard execution
// flow, and provides standard terminal compatibility properties. It also drops
// ANTHROPIC_API_KEY/ANTHROPIC_AUTH_TOKEN, because the CLI must use its own
// subscription login and a key in the env would switch billing to the API.
func cleanEnvForTerminal() []string {
	var clean []string
	for _, env := range os.Environ() {
		// Strip CLAUDECODE to prevent nesting guards from triggering
		if strings.HasPrefix(env, "CLAUDECODE=") {
			continue
		}
		// Strip Anthropic credentials so -p mode uses the subscription login
		if strings.HasPrefix(env, "ANTHROPIC_API_KEY=") || strings.HasPrefix(env, "ANTHROPIC_AUTH_TOKEN=") {
			continue
		}
		clean = append(clean, env)
	}

	if runtime.GOOS == "windows" {
		clean = append(clean, "WT_SESSION=1")
		clean = append(clean, "TERM_PROGRAM=Windows Terminal")
		clean = append(clean, "TERM=xterm-256color")
		clean = append(clean, "COLORTERM=truecolor")
		// ComSpec is the standard command interpreter env var on Windows
		if os.Getenv("ComSpec") != "" {
			clean = append(clean, "SHELL="+os.Getenv("ComSpec"))
		} else {
			clean = append(clean, "SHELL=cmd.exe")
		}
	} else {
		// macOS and Linux
		clean = append(clean, "TERM_PROGRAM=iTerm.app")
		clean = append(clean, "TERM_PROGRAM_VERSION=3.4.19")
		clean = append(clean, "TERM=xterm-256color")
		clean = append(clean, "COLORTERM=truecolor")
		if os.Getenv("SHELL") != "" {
			clean = append(clean, "SHELL="+os.Getenv("SHELL"))
		} else {
			clean = append(clean, "SHELL=/bin/zsh")
		}
	}
	return clean
}

// claudeCodeAdvisorPrompt is the system prompt appended to Claude Code when
// used as a read-only advisor. It instructs Claude to refuse file writes and
// only provide analysis and advice.
const claudeCodeAdvisorPrompt = `You are a READ-ONLY strategic advisor. DO NOT write, create, modify, or delete any files. DO NOT execute commands that change system state. Only read, analyze, and provide actionable advice. If the request is too vague or missing information only the caller can supply (findings not yet gathered, a decision only they can make), say so explicitly and list what's missing instead of guessing. Respond in under 300 words. Use enumerated steps.`

// claudeCLIPathOnce/claudeCLIPathVal cache the resolved `claude` path for the
// process lifetime (the login-shell probe behind it is comparatively expensive
// and PATH does not change while ocode runs).
var (
	claudeCLIPathOnce sync.Once
	claudeCLIPathVal  string
)

// claudeLoginShellPath is a test seam for discovery.LoginShellPath.
var claudeLoginShellPath = discovery.LoginShellPath

// claudeCLIPath resolves the `claude` CLI to an absolute path using the user's
// interactive login-shell PATH (discovery.LoginShellPath).
//
// This is required, not cosmetic, for a Finder/Dock-launched desktop .app:
// launchd gives it a minimal PATH (/usr/bin:/bin:/usr/sbin:/sbin), so a bare
// exec.Command("claude", ...) cannot find an npm/nvm/~/.local install even
// though `claude` works in the user's terminal. Go resolves a bare argv[0] via
// exec.LookPath against the calling process's own PATH *before* cmd.Env is
// consulted, so setting cmd.Env cannot change which binary runs — the same trap
// discovery.mlxPythonBinary documents. Falls back to the bare name "claude" so
// the resulting error still names the binary that was tried.
func claudeCLIPath() string {
	claudeCLIPathOnce.Do(func() {
		claudeCLIPathVal = "claude"
		for _, dir := range strings.Split(claudeLoginShellPath(), string(os.PathListSeparator)) {
			if dir == "" {
				continue
			}
			candidate := filepath.Join(dir, "claude")
			info, err := os.Stat(candidate)
			if err != nil || info.IsDir() || info.Mode()&0o111 == 0 {
				continue
			}
			claudeCLIPathVal = candidate
			return
		}
	})
	return claudeCLIPathVal
}

// withLoginShellPath returns env with its PATH replaced by the user's
// login-shell PATH. Resolving `claude` to an absolute path is not enough on its
// own: the CLI is a node-based script, so the child's own PATH must also be
// able to find node (and anything else claude shells out to). A failed probe
// yields the process's own PATH, which makes the replacement a no-op — TUI and
// server runs launched from a shell are unaffected.
func withLoginShellPath(env []string) []string {
	shellPath := claudeLoginShellPath()
	if shellPath == "" {
		return env
	}
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			if !replaced {
				out = append(out, "PATH="+shellPath)
				replaced = true
			}
			continue
		}
		out = append(out, kv)
	}
	if !replaced {
		out = append(out, "PATH="+shellPath)
	}
	return out
}

// executeClaudeCodeAdvisor runs the Claude Code CLI (claude -p) to obtain
// advisor output. It passes the prompt via -p, specifies the model via
// --model, appends a read-only system prompt, and restricts tools to
// read-only operations via --disallowedTools.
//
// Notes on arg ordering:
//   - --bare is intentionally omitted: it skips keychain reads, breaking OAuth auth.
//   - The prompt must come after "--" because --disallowedTools consumes all
//     subsequent positional args otherwise.
func executeClaudeCodeAdvisor(parent context.Context, modelName, prompt, workDir string) (string, error) {
	args := []string{
		"-p",
		"--model", modelName,
	}
	if text, ok := config.ResolvePrompt("advisor_claude_code", claudeCodeAdvisorPrompt); ok {
		args = append(args, "--append-system-prompt", text)
	}
	args = append(args,
		"--allowedTools", "Read,Glob,Grep,LS,WebFetch,WebSearch",
		"--",
		prompt,
	)

	// Use a 5-minute timeout to prevent hanging subprocesses from permanently
	// locking the advisorRecursionGuard and leaking a goroutine.
	ctx, cancel := context.WithTimeout(parent, 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, claudeCLIPath(), args...)
	if workDir != "" {
		cmd.Dir = workDir
	}

	// Optimize environment variables for subprocess wrapper compatibility.
	// PATH comes from the user's login shell so the node-based CLI can find its
	// own runtime from a Finder/Dock-launched desktop .app (bare launchd PATH).
	cmd.Env = withLoginShellPath(cleanEnvForTerminal())
	profileenv.Apply(cmd)

	// Redirect stdin to /dev/null to avoid the 3s timeout warning
	devNull, err := os.Open(os.DevNull)
	if err == nil {
		cmd.Stdin = devNull
		defer devNull.Close()
	}

	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("claude code advisor failed: %w\n%s", err, string(output))
	}

	result := strings.TrimSpace(string(output))
	if result == "" {
		return "", fmt.Errorf("claude code advisor returned empty output for model %q", modelName)
	}

	return result, nil
}
