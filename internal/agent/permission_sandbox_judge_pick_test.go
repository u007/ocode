package agent

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// sandboxJudgePickSetup builds a sandbox-mode agent with auto on and the given
// persisted permissions.auto.model. The judge is reached only through a local
// httptest TypeSafe stand-in that counts requests and approves, so no live API
// is called. The returned func reports how many judge requests it received.
func sandboxJudgePickSetup(t *testing.T, persisted string) (*Agent, func() int) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	t.Setenv("TYPESAFE_API_KEY", "test-typesafe-key")

	var mu sync.Mutex
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(typesafeChoiceReply("allow", 0.95)))
	}))
	t.Cleanup(srv.Close)

	cfg := &config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true, Model: persisted}
	a := newTestAgent(nil, nil, cfg, nil)
	a.Permissions().SetWorkDir(t.TempDir())
	a.Permissions().SetMode(PermissionModeSandbox)
	a.Permissions().SetAutoPermissionEnabled(true)

	prev := newClientFn
	t.Cleanup(func() { newClientFn = prev })
	newClientFn = func(_ *config.Config, _ string) LLMClient {
		return newTypesafeClient("k", "jev-latest", srv.URL)
	}
	a.OnPermissionAsk = func(req PermissionRequest) PermissionResponse {
		t.Fatalf("unexpected human prompt for %q (auto is on)", req.Command)
		return PermissionResponse{Level: PermissionDeny}
	}
	return a, func() int {
		mu.Lock()
		defer mu.Unlock()
		return hits
	}
}

// sandboxJudgePickEcho runs an allowed bash call and fails if it was denied.
func sandboxJudgePickEcho(t *testing.T, a *Agent) {
	t.Helper()
	res, err := a.HandleToolCall("bash", json.RawMessage(`{"command":"echo sandbox-gate"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.HasPrefix(res, "denied:") {
		t.Fatalf("allowed bash call was denied: %q", res)
	}
}

// (a) Unset model, TypeSafe key present: the default Jev is not a user pick, so
// sandbox keeps its own Allow and the judge is never consulted.
func TestSandboxJudgeGateIgnoresUnsetDefaultModel(t *testing.T) {
	a, judged := sandboxJudgePickSetup(t, "")
	sandboxJudgePickEcho(t, a)
	if n := judged(); n != 0 {
		t.Fatalf("unset default model consulted the judge %d times; sandbox Allow must stand", n)
	}
}

// (b) Persisted auto.model set to a TypeSafe model: the user picked it, so the
// gate applies and the judge is consulted.
func TestSandboxJudgeGateAppliesToPersistedPickedModel(t *testing.T) {
	a, judged := sandboxJudgePickSetup(t, "typesafe/jev-1.16.0")
	sandboxJudgePickEcho(t, a)
	if n := judged(); n == 0 {
		t.Fatal("persisted auto.model=typesafe/jev-1.16.0 was picked by the user, but the judge was never consulted")
	}
}

// (c) Session override to a TypeSafe model: a user pick, so the judge is consulted.
func TestSandboxJudgeGateAppliesToSessionPickedModel(t *testing.T) {
	a, judged := sandboxJudgePickSetup(t, "")
	a.SetAutoPermissionModel("typesafe/jev-1.16.0")
	sandboxJudgePickEcho(t, a)
	if n := judged(); n == 0 {
		t.Fatal("session override typesafe/jev-1.16.0 was picked by the user, but the judge was never consulted")
	}
}

// (d) Session override "" (cleared) beats a persisted TypeSafe model: nothing is
// picked, so the judge is not consulted.
func TestSandboxJudgeGateClearedSessionOverrideIgnoresPersistedModel(t *testing.T) {
	a, judged := sandboxJudgePickSetup(t, "typesafe/jev-1.16.0")
	a.SetAutoPermissionModel("")
	sandboxJudgePickEcho(t, a)
	if n := judged(); n != 0 {
		t.Fatalf("cleared session override consulted the judge %d times; the persisted model must not count as picked", n)
	}
}

// sandboxJudgeChatSetup is sandboxJudgePickSetup for an ordinary chat model:
// the persisted judge is a non-TypeSafe model, and newClientFn returns a fake
// chat client that replies with reply. judged counts judge clients built and
// asked counts human permission prompts.
func sandboxJudgeChatSetup(t *testing.T, reply string) (a *Agent, judged, asked *int) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	t.Setenv("TYPESAFE_API_KEY", "")

	cfg := &config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true, Model: "anthropic/claude-sonnet-4-6"}
	a = newTestAgent(nil, nil, cfg, nil)
	a.Permissions().SetWorkDir(t.TempDir())
	a.Permissions().SetMode(PermissionModeSandbox)
	a.Permissions().SetAutoPermissionEnabled(true)

	judged, asked = new(int), new(int)
	prev := newClientFn
	t.Cleanup(func() { newClientFn = prev })
	newClientFn = func(_ *config.Config, _ string) LLMClient {
		*judged++
		return &MockClient{Response: &Message{Role: "assistant", Content: reply}}
	}
	a.OnPermissionAsk = func(req PermissionRequest) PermissionResponse {
		*asked++
		return PermissionResponse{Level: PermissionDeny}
	}
	return a, judged, asked
}

// Picked chat model, fake allow: the judge is consulted and its Allow stands,
// with no human prompt.
func TestSandboxJudgeGateChatModelAllow(t *testing.T) {
	a, judged, asked := sandboxJudgeChatSetup(t, "ALLOW: read-only echo")
	sandboxJudgePickEcho(t, a)
	if *judged == 0 {
		t.Fatal("picked chat model was never consulted for a sandbox bash call")
	}
	if *asked != 0 {
		t.Fatalf("judge allowed the call but the human was asked %d time(s)", *asked)
	}
}

// Picked chat model, fake deny: the judge is consulted and its denial falls
// through to the human ask.
func TestSandboxJudgeGateChatModelDenyFallsToHumanAsk(t *testing.T) {
	a, judged, asked := sandboxJudgeChatSetup(t, "DENY: not allowed")
	_, _ = a.HandleToolCall("bash", json.RawMessage(`{"command":"echo sandbox-gate"}`))
	if *judged == 0 {
		t.Fatal("picked chat model was never consulted for a sandbox bash call")
	}
	if *asked != 1 {
		t.Fatalf("judge denied, so the human must be asked once; asked %d time(s)", *asked)
	}
}
