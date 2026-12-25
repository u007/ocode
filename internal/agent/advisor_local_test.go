package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
)

// An explicitly picked local advisor model that cannot be started must fail
// with an error naming it. It must never fall back to the default model: the
// user would believe their local model reviewed the work when another one did.
func TestAdvisorToolExplicitLocalModelNeverFallsBack(t *testing.T) {
	prevNewClient := newClientFn
	t.Cleanup(func() { newClientFn = prevNewClient })
	prevWarm := advisorWarmLocalModel
	t.Cleanup(func() { advisorWarmLocalModel = prevWarm })
	// The model is treated as already up, so only the client path runs.
	advisorWarmLocalModel = func(*Agent, string) error { return nil }
	// Any model resolves to no client, so a fallback would be visible as a
	// second attempt (and as a different error text).
	var asked []string
	newClientFn = func(_ *config.Config, model string) LLMClient {
		asked = append(asked, model)
		return nil
	}

	tool := AdvisorTool{
		cfg: &config.Config{Ocode: config.OcodeConfig{Advisor: config.AdvisorConfig{
			Provider: "local",
			Model:    "never-started-model",
		}}},
	}
	_, err := tool.ExecuteCtx(context.Background(), json.RawMessage(`{"prompt":"review this"}`))
	if err == nil {
		t.Fatal("expected an error for an unstartable local advisor model")
	}
	if !strings.Contains(err.Error(), "local/never-started-model") {
		t.Fatalf("error = %v, want it to name the local model", err)
	}
	if len(asked) != 1 || asked[0] != "local/never-started-model" {
		t.Fatalf("clients requested = %v, want only the local model (no fallback)", asked)
	}
}

// A local advisor is warmed before the client is built, and the warm is bounded
// by the call's context so Stop cannot leave the advisor parked on a start.
func TestAdvisorToolLocalWarmHonoursContext(t *testing.T) {
	prevNewClient := newClientFn
	t.Cleanup(func() { newClientFn = prevNewClient })
	newClientFn = func(*config.Config, string) LLMClient { return nil }
	prevWarm := advisorWarmLocalModel
	t.Cleanup(func() { advisorWarmLocalModel = prevWarm })
	// Stand in for a slow start: it only returns once the caller gives up.
	advisorWarmLocalModel = func(*Agent, string) error {
		time.Sleep(5 * time.Second)
		return nil
	}

	tool := AdvisorTool{
		cfg: &config.Config{Ocode: config.OcodeConfig{Advisor: config.AdvisorConfig{
			Provider: "local",
			Model:    "never-started-model",
		}}},
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := tool.ExecuteCtx(ctx, json.RawMessage(`{"prompt":"review this"}`))
	if err == nil {
		t.Fatal("expected an error once the warm deadline passed")
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("ExecuteCtx took %s; the warm must be bounded by the call context", elapsed)
	}
}

// A disabled local advisor is refused up front: EnsureLocalModelRunning would
// be a no-op for it, so the client built afterwards would be dead.
func TestAdvisorToolDisabledLocalModelRefused(t *testing.T) {
	// SaveLocalModelConfig writes the global ocodeconfig.json, which every
	// PermissionManager in the package reads back. It must not land in the
	// package-wide test home, or its default `delete = ask` rule leaks into
	// later tests (see CLAUDE.md § Coding Standards, setHomeTree).
	setHomeTree(t, t.TempDir())
	prevNewClient := newClientFn
	t.Cleanup(func() { newClientFn = prevNewClient })
	newClientFn = func(*config.Config, string) LLMClient { return nil }
	if err := config.SaveLocalModelConfig("local/disabled-model", false, 1, 4096); err != nil {
		t.Fatalf("save local model config: %v", err)
	}

	cfg := &config.Config{Ocode: config.OcodeConfig{Advisor: config.AdvisorConfig{
		Provider: "local",
		Model:    "disabled-model",
	}}}
	tool := AdvisorTool{cfg: cfg, mainAgent: newTestAgent(nil, nil, cfg, nil)}
	_, err := tool.ExecuteCtx(context.Background(), json.RawMessage(`{"prompt":"review this"}`))
	if err == nil || !strings.Contains(err.Error(), "not enabled") {
		t.Fatalf("error = %v, want the not-enabled refusal", err)
	}
}

// A user Stop during the warm is reported as cancellation, not as a timeout.
func TestAdvisorToolLocalWarmStopReportsCancellation(t *testing.T) {
	setHomeTree(t, t.TempDir()) // see TestAdvisorToolDisabledLocalModelRefused
	prevNewClient := newClientFn
	t.Cleanup(func() { newClientFn = prevNewClient })
	newClientFn = func(*config.Config, string) LLMClient { return nil }
	prevWarm := advisorWarmLocalModel
	t.Cleanup(func() { advisorWarmLocalModel = prevWarm })
	advisorWarmLocalModel = func(*Agent, string) error {
		time.Sleep(5 * time.Second)
		return nil
	}
	if err := config.SaveLocalModelConfig("local/slow-model", true, 1, 4096); err != nil {
		t.Fatalf("save local model config: %v", err)
	}

	cfg := &config.Config{Ocode: config.OcodeConfig{Advisor: config.AdvisorConfig{
		Provider: "local",
		Model:    "slow-model",
	}}}
	tool := AdvisorTool{cfg: cfg, mainAgent: newTestAgent(nil, nil, cfg, nil)}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := tool.ExecuteCtx(ctx, json.RawMessage(`{"prompt":"review this"}`))
	if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Fatalf("error = %v, want it to report cancellation", err)
	}
}
