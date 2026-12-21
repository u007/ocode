package agent

import (
	"fmt"
	"strings"

	"github.com/u007/ocode/internal/config"
)

// SmallModelPriority is the ordered list of cheap/fast models tried when
// auto-selecting a small model for lightweight tasks (title generation, etc.).
// First candidate whose provider has a usable API key wins.
// "opencode/mimo-v2-flash-free" is keyless and serves as a reliable fallback.
var SmallModelPriority = []string{
	"opencode-go/qwen3.5-plus",
	"opencode/mimo-v2-flash-free",
	"deepseek/deepseek-chat",
	"xiaomi-token-plan-sgp/MiMo-V2.5",
}

// DefaultPermissionModel is the auto-permission judge model used when
// permissions.auto.model is unset: config.DefaultJudgeModel() (Jev) when
// TypeSafe has a usable credential, otherwise the resolved small model (see
// ResolveSmallModel), which is "" when none is available. It uses the same
// client construction as the judge itself, so a stored credential from /connect
// counts, and the result is not cached: a /connect takes effect on the next call.
func DefaultPermissionModel(cfg *config.Config) string {
	model, _ := defaultPermissionModel(cfg, "")
	return model
}

// defaultPermissionModel implements DefaultPermissionModel for one credential
// profile ("" = the process-wide active profile, as NewClient resolves it). It
// also reports whether the answer is the Jev default, because the display label
// for the Jev default and for the small model differ.
func defaultPermissionModel(cfg *config.Config, profile string) (string, bool) {
	jev := config.DefaultJudgeModel()
	if typesafeCredentialUsable(cfg, jev, profile) {
		return jev, true
	}
	return ResolveSmallModel(cfg), false
}

// typesafeCredentialUsable reports whether the judge model's provider yields a
// client, i.e. the TypeSafe key resolves (env, profile or stored /connect
// credential). NewClient refuses to build a keyed provider without a credential
// and returns nil, which is exactly the "TypeSafe is connected" signal needed.
//
// This deliberately does not go through the newClientFn test seam: that seam
// returns fakes for every model, which would make TypeSafe look connected.
func typesafeCredentialUsable(cfg *config.Config, model, profile string) bool {
	var client LLMClient
	if profile == "" {
		client = NewClient(cfg, model)
	} else {
		client = NewClientWithProfile(cfg, model, profile)
	}
	return client != nil
}

// newClientFn is the production factory; tests override it.
var newClientFn = func(cfg *config.Config, model string) LLMClient {
	return NewClient(cfg, model)
}

// newClientWithProfileFn is the profile-aware factory; tests override it.
var newClientWithProfileFn = NewClientWithProfile

// newClient builds a side client for model under this agent's credential
// profile. Without a profile (TUI) it uses newClientFn, which falls back to the
// process-global profile.
func (a *Agent) newClient(cfg *config.Config, model string) LLMClient {
	if a.profile != "" {
		return newClientWithProfileFn(cfg, model, a.profile)
	}
	return newClientFn(cfg, model)
}

// ResolveSmallModel returns the first candidate in SmallModelPriority for which
// a client can be constructed (i.e. its provider key is available). Returns the
// already-configured value unchanged if cfg.Ocode.SmallModel is non-empty.
func ResolveSmallModel(cfg *config.Config) string {
	if cfg != nil && cfg.Ocode.SmallModel != "" {
		return cfg.Ocode.SmallModel
	}
	for _, candidate := range SmallModelPriority {
		if c := newClientFn(cfg, candidate); c != nil {
			return candidate
		}
	}
	return ""
}

// smallModelEligibleNames is the set of agent names that may use the small
// model. Primary coding agents (build, plan) are excluded to avoid downgrading
// the main coding loop, and the general-purpose sub-agent is excluded so it
// inherits the main model (its work is open-ended and benefits from the
// stronger model). Explore/context remain eligible as purpose-scoped,
// retrieval-heavy helpers.
var smallModelEligibleNames = map[string]bool{
	"explore":    true,
	"context":    true,
	"compaction": true,
	// orchestrator-planner intentionally excluded: requires reliable JSON output
	"orchestrator-explorer": true,
	"doc-sync":              true,
	"context-writer":        true,
	"okf:context":           true,
	"okf:context-writer":    true,
	"scout":                 true,
}

// smallModelEligible reports whether the named agent is a candidate for the
// small model. Empty name returns false.
// agentBaseName returns the name without a plugin namespace prefix
// (e.g. "okf:context" -> "context"). Plugin agents are namespaced as
// "<plugin>:<name>"; the eligibility maps are keyed by the base name so a
// plugin agent inherits the same small/context model treatment as the
// built-in agent of the same kind.
func agentBaseName(name string) string {
	if i := strings.LastIndex(name, ":"); i >= 0 {
		return strings.TrimSpace(name[i+1:])
	}
	return name
}

func smallModelEligible(name string) bool {
	if name == "" {
		return false
	}
	if smallModelEligibleNames[name] {
		return true
	}
	return smallModelEligibleNames[agentBaseName(name)]
}

// injectSmallModelIfEligible sets spec.Model to the configured small model
// when the spec has no explicit model and the agent name is eligible.
// No-op if cfg is nil, cfg.Ocode.SmallModel is empty, cfg.Ocode.SmallModelEnabled
// is false, or spec already has a Model set (explicit registry override takes precedence).
func injectSmallModelIfEligible(a *Agent, spec *AgentSpec, cfg *config.Config) {
	if cfg == nil || cfg.Ocode.SmallModel == "" || !cfg.Ocode.SmallModelEnabled {
		return
	}
	if spec == nil || !smallModelEligible(spec.Name) {
		return
	}
	if strings.TrimSpace(spec.Model) != "" {
		return // explicit override in agent definition wins
	}
	spec.Model = cfg.Ocode.SmallModel
	a.emitDebug("AGENT", fmt.Sprintf("spec %q: injecting small model %s", spec.Name, spec.Model))
}

// agentPurpose maps an agent name to the purpose-specific model slot it draws
// from before falling back to the small model: an explorer-family agent
// (explore, scout) may use the configured explorer model, and a
// context-family agent (context, doc-sync) may use the configured context
// model.
var agentPurpose = map[string]string{
	"explore":            "explorer",
	"scout":              "explorer",
	"context":            "context",
	"doc-sync":           "context",
	"context-writer":     "context",
	"okf:context":        "context",
	"okf:context-writer": "context",
}

// injectPurposeModelIfEligible sets spec.Model following the fallback chain:
// explicit model (unchanged) > purpose-specific model (explorer/context, if
// enabled and configured) > small model (via injectSmallModelIfEligible) >
// main model (left unset). No-op if spec already has an explicit model —
// an explicit registry/markdown override always wins.
func injectPurposeModelIfEligible(a *Agent, spec *AgentSpec, cfg *config.Config) {
	if cfg == nil || spec == nil || strings.TrimSpace(spec.Model) != "" {
		injectSmallModelIfEligible(a, spec, cfg)
		return
	}
	purposeName := spec.Name
	if _, ok := agentPurpose[purposeName]; !ok {
		purposeName = agentBaseName(purposeName)
	}
	switch agentPurpose[purposeName] {
	case "explorer":
		if cfg.Ocode.ExplorerModelEnabled && cfg.Ocode.ExplorerModel != "" {
			spec.Model = cfg.Ocode.ExplorerModel
			a.emitDebug("AGENT", fmt.Sprintf("spec %q: injecting explorer model %s", spec.Name, spec.Model))
			return
		}
	case "context":
		if cfg.Ocode.ContextModelEnabled && cfg.Ocode.ContextModel != "" {
			spec.Model = cfg.Ocode.ContextModel
			a.emitDebug("AGENT", fmt.Sprintf("spec %q: injecting context model %s", spec.Name, spec.Model))
			return
		}
	}
	injectSmallModelIfEligible(a, spec, cfg)
}
