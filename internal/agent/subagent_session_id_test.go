package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/tool"
)

// envProbeTool stands in for bash inside a child. Bash exports
// OCODE_SESSION_ID from tool.ExplicitSessionIDFromContext on the tool context,
// so recording that value is what the child's bash would export.
type envProbeTool struct{ exported string }

func (p *envProbeTool) Name() string { return "env_probe" }
func (p *envProbeTool) Description() string {
	return "records the explicit session id on the tool context"
}
func (p *envProbeTool) Definition() map[string]interface{} {
	return map[string]interface{}{"name": "env_probe"}
}
func (p *envProbeTool) Parallel() bool                               { return false }
func (p *envProbeTool) Execute(args json.RawMessage) (string, error) { return "", nil }
func (p *envProbeTool) ExecuteCtx(ctx context.Context, args json.RawMessage) (string, error) {
	p.exported = tool.ExplicitSessionIDFromContext(ctx)
	return "ok", nil
}

// dispatchChild runs one synchronous task dispatch from a parent prepared by
// setup and returns the parent and the child agent it spawned.
func dispatchChild(t *testing.T, setup func(*Agent)) (*Agent, *Agent) {
	t.Helper()
	client := &contractScriptClient{childResponses: []string{"child result"}}
	parent, taskTool := newContractTaskTool(client)
	setup(parent)

	var mu sync.Mutex
	var child *Agent
	parent.OnSubAgentMessage = func(run *AgentRun, _ Message) {
		mu.Lock()
		defer mu.Unlock()
		if run != nil && run.Sub != nil {
			child = run.Sub
		}
	}
	if _, err := taskTool.Execute(json.RawMessage(`{"prompt": "do a thing", "agent": "general"}`)); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if child == nil {
		t.Fatal("no child agent observed from the dispatch")
	}
	return parent, child
}

// stampedSessionHeader is the X-Opencode-Session value a tool request from a
// is stamped with, the same helper every tool-side opencode request uses.
func stampedSessionHeader(t *testing.T, a *Agent) string {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, "https://example.test/v1/tool", nil)
	if err != nil {
		t.Fatal(err)
	}
	a.stampOpencodeSessionHeader(req)
	return req.Header.Get(opencodeSessionHeader)
}

// childBashExportedSessionID runs a probe through the child's own tool-call
// path and returns the session id its bash would export as OCODE_SESSION_ID.
func childBashExportedSessionID(t *testing.T, child *Agent) string {
	t.Helper()
	probe := &envProbeTool{}
	// The probe is not a spec tool, so drop the child's allowlist for this call.
	child.spec = nil
	child.tools["env_probe"] = probe
	if _, err := child.executeToolCallWithContext(context.Background(), "env_probe", json.RawMessage(`{}`), nil, "call-env-probe"); err != nil {
		t.Fatalf("probe call: %v", err)
	}
	return probe.exported
}

// A parent whose id is only the generated fallback hands the child the same
// X-Opencode-Session identity, but the child's bash must not export that
// never-real id as OCODE_SESSION_ID.
func TestSubAgentInheritsFallbackSessionIDWithoutExportingIt(t *testing.T) {
	parent, child := dispatchChild(t, func(*Agent) {})

	want := parent.OpenCodeSessionID()
	if want == "" {
		t.Fatal("parent has no fallback session id")
	}
	if got := stampedSessionHeader(t, child); got != want {
		t.Fatalf("child %s = %q, want the parent's fallback %q", opencodeSessionHeader, got, want)
	}
	if got := child.explicitSessionID(); got != "" {
		t.Fatalf("child explicitSessionID = %q; a parent fallback must stay non-explicit", got)
	}
	if got := childBashExportedSessionID(t, child); got != "" {
		t.Fatalf("child bash would export OCODE_SESSION_ID=%q, want none", got)
	}
}

// A parent with an explicit id hands it over as explicit, so the child's bash
// does export it.
func TestSubAgentExportsExplicitParentSessionID(t *testing.T) {
	_, child := dispatchChild(t, func(a *Agent) { a.SetOpenCodeSessionID("ses_tui") })

	if got := stampedSessionHeader(t, child); got != "ses_tui" {
		t.Fatalf("child %s = %q, want ses_tui", opencodeSessionHeader, got)
	}
	if got := childBashExportedSessionID(t, child); got != "ses_tui" {
		t.Fatalf("child bash exports OCODE_SESSION_ID=%q, want ses_tui", got)
	}
}
