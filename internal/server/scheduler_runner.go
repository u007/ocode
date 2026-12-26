package server

import (
	"context"
	"fmt"
	"strings"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/lsp"
	"github.com/u007/ocode/internal/scheduler"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tool"
)

// schedulerRunner implements scheduler.AgentRunner for the server host. It
// builds a fresh agent for each job (so the per-job permission mode is bound
// cleanly), loads/seeds the persistent cron:<id> session, runs one Step, and
// persists the transcript with a retention cap.
type schedulerRunner struct {
	cfg         *config.Config
	projectRoot string
	// MaxContextTokens is the per-job session cap. The persisted transcript
	// is trimmed so the seeded context + recent turns fit within this budget
	// (heuristic: 1 token ≈ 4 chars, industry standard for English). Default
	// 60_000 when zero — large enough to cover 2-3 hours of dense
	// conversation at most model context windows (200K).
	MaxContextTokens int
}

// cronAgentTools loads the builtin tools for one scheduled firing. A cron run has
// no web session to render a form, so the ui tools are left out: a ui_ask would
// pause the run on a form nothing can answer.
func cronAgentTools(cfg *config.Config) ([]tool.Tool, *lsp.Manager) {
	tools, lspMgr := tool.LoadBuiltins(cfg, nil)
	return tool.DropUITools(tools), lspMgr
}

// RunScheduledJob satisfies scheduler.AgentRunner.
func (r *schedulerRunner) RunScheduledJob(ctx context.Context, job *scheduler.Job) (string, error) {
	cfg := r.cfg
	if cfg == nil {
		return "", fmt.Errorf("scheduler runner: no config")
	}
	model := cfg.Model
	if model == "" {
		return "", fmt.Errorf("no model configured")
	}
	client := agent.NewClient(cfg, model)
	if client == nil {
		return "", fmt.Errorf("failed to create LLM client")
	}
	tools, lspMgr := cronAgentTools(cfg)
	// This agent and its LSP manager are built fresh per firing and used for
	// exactly one Step call — unlike buildAgentSession's resident, long-lived
	// agents, nothing else ever reuses or evicts them. Without this cleanup
	// every firing (success or failure) permanently leaks the agent's doc/
	// memory maintenance worker goroutines plus the LSP manager's file
	// watcher goroutine — confirmed live via /debug/pprof/goroutine on a job
	// that fires every 10s: one full leaked bundle per firing, unbounded.
	defer lspMgr.Close()
	ag := agent.NewAgent(client, tools, cfg, lspMgr)
	if r.projectRoot != "" && ag.Permissions() != nil {
		ag.Permissions().ReloadProjectExtraAllowedPaths(r.projectRoot)
	}
	defer ag.Shutdown()
	ag.LoadExternalToolsWithMCP(cfg)
	ag.SetAdvisorEnabled(false)
	// Bind the job's permission mode. Blank/whitespace perm_mode resolves to
	// normal — a cron agent must NEVER inherit a session-scoped sandbox/yolo
	// toggle (Decision 2/6). The bind is authoritative: even though today's
	// runner builds a fresh agent per firing (default normal), an explicit
	// "blank => normal" resolves the mode so the invariant is immune to any
	// future agent reuse or lifecycle change. Invalid values are silently
	// ignored by SetMode (preserved global constraint).
	ag.Permissions().SetMode(resolveCronPermissionMode(job.Payload.PermMode))
	sessionID := "cron:" + job.ID
	ag.SetSessionID(sessionID)
	prefix := scheduler.ContextPrefix(job)
	msgs, err := loadOrSeedCronSession(sessionID, prefix, job.Payload.Message)
	if err != nil {
		return "", err
	}
	result, err := ag.Step(msgs)
	if err != nil {
		return "", err
	}
	budget := r.MaxContextTokens
	if budget <= 0 {
		budget = 60_000
	}
	result = capCronTokens(result, budget)
	if err := session.Save(sessionID, job.Name, result, map[string]any{
		"scheduled": true,
		"job_id":    job.ID,
	}); err != nil {
		return "", err
	}
	return lastCronAssistantContent(result), nil
}

// loadOrSeedCronSession loads the per-job session or seeds a new one with
// the context prefix + prompt as the first user message.
func loadOrSeedCronSession(id, prefix, prompt string) ([]agent.Message, error) {
	s, err := session.Load(id)
	if err == nil && len(s.Messages) > 0 {
		return append(s.Messages, agent.Message{Role: "user", Content: prefix + "\n" + prompt}), nil
	}
	return []agent.Message{{Role: "user", Content: prefix + "\n" + prompt}}, nil
}

// capCronTokens trims a transcript to fit within the given token budget,
// always keeping the seeded first message (which carries the schedule
// context) and the most recent turns. Token estimation uses the
// chars/4 heuristic — cheap, no tokenizer dependency, accurate enough for
// retention decisions (we'd rather over-trim by ~10% than under-trim and
// risk blowing the context window on the next firing).
func capCronTokens(msgs []agent.Message, tokenBudget int) []agent.Message {
	if len(msgs) == 0 || tokenBudget <= 0 {
		return msgs
	}
	// Quick path: total already fits.
	if estimateCronTokens(msgs) <= tokenBudget {
		return msgs
	}
	head := msgs[0]
	tail := make([]agent.Message, 0, len(msgs))
	budgetChars := tokenBudget * 4
	used := len(head.Content) + 1 // +1 for joining newline
	for i := len(msgs) - 1; i >= 1; i-- {
		c := len(msgs[i].Content) + 1
		if used+c > budgetChars {
			break
		}
		tail = append([]agent.Message{msgs[i]}, tail...)
		used += c
	}
	out := make([]agent.Message, 0, 1+len(tail))
	out = append(out, head)
	out = append(out, tail...)
	return out
}

// estimateCronTokens returns the rough token count of msgs using the
// chars/4 heuristic.
func estimateCronTokens(msgs []agent.Message) int {
	total := 0
	for _, m := range msgs {
		total += len(m.Content) + 1
	}
	return total / 4
}

// lastCronAssistantContent returns the content of the most recent assistant message.
func lastCronAssistantContent(msgs []agent.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			return msgs[i].Content
		}
	}
	return ""
}

// RunScheduledJob is the public entry point used by main.go's
// serverSchedulerRunner shim. It builds a fresh schedulerRunner with cfg and
// runs the job. Exposed so main.go (which depends on this package) does not
// need to know about the unexported schedulerRunner struct.
func RunScheduledJob(ctx context.Context, cfg *config.Config, projectRoot string, job *scheduler.Job) (string, error) {
	return (&schedulerRunner{cfg: cfg, projectRoot: projectRoot}).RunScheduledJob(ctx, job)
}

// resolveCronPermissionMode maps a job's perm_mode to the agent permission mode
// for the fired run. The contract (Decision 2/6):
//
//   - blank or whitespace -> normal (never sandbox; a cron job must not inherit
//     a session-scoped toggle)
//   - explicit normal/yolo/locked/sandbox -> the same value (SetMode accepts
//     sandbox post Part 01; the web cron UI now offers it in the job dialog)
//   - any other value -> passed through to SetMode, which silently ignores
//     invalid modes (preserved global constraint)
//
// Resolving here (rather than "skip SetMode when blank") makes the invariant
// explicit and immune to future agent reuse: even if the runner ever reuses an
// agent whose mode was changed by a session, blank always re-binds normal.
func resolveCronPermissionMode(m scheduler.PermissionMode) agent.PermissionMode {
	if strings.TrimSpace(string(m)) == "" {
		return agent.PermissionModeNormal
	}
	return agent.PermissionMode(m)
}
