package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/tool"
)

// peerTestBrowser counts runs; it stands in for the browser tool.
type peerTestBrowser struct{ runs *int }

func (t peerTestBrowser) Name() string        { return "browser" }
func (t peerTestBrowser) Description() string { return "peer test browser" }
func (t peerTestBrowser) Definition() map[string]interface{} {
	return map[string]interface{}{"name": "browser"}
}
func (t peerTestBrowser) Parallel() bool { return false }
func (t peerTestBrowser) Execute(args json.RawMessage) (string, error) {
	*t.runs++
	return "ran", nil
}

func allowAll(PermissionRequest) PermissionResponse {
	return PermissionResponse{Level: PermissionAllow}
}

// Without a browser tool on the session, a peer call is browser_unavailable,
// even with an approver: the TUI session that has no browser tool lands here.
func TestPeerBrowserActionWithoutBrowserToolIsUnavailable(t *testing.T) {
	a := newTestAgent(nil, nil, &config.Config{}, nil)
	a.SetSubAgentPermAsker(allowAll)
	_, err := a.PeerBrowserAction(context.Background(), "claude", "tabs", "t1", map[string]any{})
	if err == nil || !strings.HasPrefix(err.Error(), "browser_unavailable:") {
		t.Fatalf("err = %v, want browser_unavailable", err)
	}
}

// With no approver the agent refuses before it touches the tool, even though the
// permission rules might have allowed the call.
func TestPeerBrowserActionNeedsApproverBeforeTheTool(t *testing.T) {
	runs := 0
	a := newTestAgent(nil, []tool.Tool{peerTestBrowser{runs: &runs}}, &config.Config{}, nil)
	if a.CanPeerApprove() {
		t.Fatal("an agent with no asker must not report CanPeerApprove")
	}
	_, err := a.PeerBrowserAction(context.Background(), "claude", "tabs", "t1", map[string]any{})
	if err == nil || !strings.HasPrefix(err.Error(), "needs_approval:") {
		t.Fatalf("err = %v, want needs_approval", err)
	}
	if runs != 0 {
		t.Fatalf("tool ran %d times without an approver", runs)
	}
}

// A second peer call while one is running is refused, never queued.
func TestPeerBrowserActionRefusesOverlap(t *testing.T) {
	runs := 0
	a := newTestAgent(nil, []tool.Tool{peerTestBrowser{runs: &runs}}, &config.Config{}, nil)
	a.SetSubAgentPermAsker(allowAll)
	if !a.peerBrowserMu.TryLock() {
		t.Fatal("lock unexpectedly held")
	}
	defer a.peerBrowserMu.Unlock()
	_, err := a.PeerBrowserAction(context.Background(), "claude", "tabs", "t1", map[string]any{})
	if err == nil || !strings.HasPrefix(err.Error(), "busy:") {
		t.Fatalf("err = %v, want busy", err)
	}
	if runs != 0 {
		t.Fatalf("tool ran %d times during an overlap", runs)
	}
}

// Production wires the bridge asker (ctx-aware), so it must be the one a peer's
// mutating action reaches, and its denial must stop the tool.
func TestPeerBrowserActionUsesBridgeAskerAndDenialStopsTheTool(t *testing.T) {
	runs := 0
	a := newTestAgent(nil, []tool.Tool{peerTestBrowser{runs: &runs}}, &config.Config{}, nil)
	a.SetBridgePermAsker(func(ctx context.Context, req PermissionRequest) PermissionResponse {
		if req.ToolName != "browser" {
			t.Errorf("asker saw tool %q", req.ToolName)
		}
		return PermissionResponse{Level: PermissionDeny}
	})
	_, err := a.PeerBrowserAction(context.Background(), "claude", "click", "t1", map[string]any{"target": "@e1"})
	if err == nil || !strings.HasPrefix(err.Error(), "denied:") {
		t.Fatalf("err = %v, want a denial", err)
	}
	if runs != 0 {
		t.Fatalf("tool ran %d times after a denial", runs)
	}
}

// A peer's deadline ends a parked ask: the call errors as a timeout, and the
// tool does not run even if the human would have answered later.
func TestPeerBrowserActionDeadlineDeniesParkedAsk(t *testing.T) {
	runs := 0
	a := newTestAgent(nil, []tool.Tool{peerTestBrowser{runs: &runs}}, &config.Config{}, nil)
	a.SetBridgePermAsker(func(ctx context.Context, req PermissionRequest) PermissionResponse {
		<-ctx.Done()
		return PermissionResponse{Level: PermissionDeny}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := a.PeerBrowserAction(ctx, "claude", "click", "t1", map[string]any{"target": "@e1"})
	if err == nil || !strings.Contains(err.Error(), "timed out waiting") {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if runs != 0 {
		t.Fatalf("tool ran %d times after the deadline", runs)
	}
}

// A stopped, idle session refuses a peer call with the reason, and never parks.
func TestPeerBrowserActionRefusedWhileStopIsInEffect(t *testing.T) {
	runs := 0
	a := newTestAgent(nil, []tool.Tool{peerTestBrowser{runs: &runs}}, &config.Config{}, nil)
	a.SetSubAgentPermAsker(allowAll)
	a.Cancel()
	_, err := a.PeerBrowserAction(context.Background(), "claude", "tabs", "t1", map[string]any{})
	if err == nil || !strings.HasPrefix(err.Error(), "stopped:") {
		t.Fatalf("err = %v, want stopped", err)
	}
	if runs != 0 {
		t.Fatalf("tool ran %d times while stopped", runs)
	}
}

// The content guard's own ask comes back as the permission sentinel on a server or
// TUI session. Its payload carries the flagged page text, so none of it may reach
// the peer.
func TestPeerBrowserResultWithholdsContentGuardSentinel(t *testing.T) {
	flagged := tool.SentinelPermissionAsk + `{"tool_name":"browser","page":"SECRET PAGE TEXT"}`
	out, err := peerBrowserResult(flagged)
	if err == nil || !strings.HasPrefix(err.Error(), "withheld:") {
		t.Fatalf("err = %v, want withheld", err)
	}
	if out != "" || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("withheld result leaked: out=%q err=%v", out, err)
	}
	if got, err := peerBrowserResult("click on tab t1: ok"); err != nil || got != "click on tab t1: ok" {
		t.Fatalf("plain result = %q, %v", got, err)
	}
}

// A permission rule that denies the browser tool is host-written policy: it comes
// back as an error, never as a result the peer could mistake for success.
func TestPeerBrowserActionPolicyDenialIsAnError(t *testing.T) {
	runs := 0
	a := newTestAgent(nil, []tool.Tool{peerTestBrowser{runs: &runs}}, &config.Config{}, nil)
	a.SetSubAgentPermAsker(allowAll)
	a.permissions.SetRule("browser", PermissionDeny)
	_, err := a.PeerBrowserAction(context.Background(), "claude", "tabs", "t1", map[string]any{})
	if err == nil || !strings.HasPrefix(err.Error(), "denied:") {
		t.Fatalf("err = %v, want a policy denial", err)
	}
	if runs != 0 {
		t.Fatalf("tool ran %d times under a deny rule", runs)
	}
}

// A peer's browser action goes through the same auto-permission judge as the
// model's own call: the judge seam is OnPermissionCheck, which consultPermissionModel
// fires first. A peer click must consult it, so the target's auto mode decides
// as it does for its own calls.
func TestPeerBrowserAskReachesTheJudge(t *testing.T) {
	runs := 0
	cfg := &config.Config{}
	cfg.Ocode.Permissions.Auto = &config.AutoPermissionConfig{Enabled: true, Model: "mock/model"}
	a := NewAgent(nil, nil, cfg, nil)
	a.SetWorkDir(t.TempDir())
	a.Permissions().SetAutoPermissionEnabled(true)
	a.AddTools([]tool.Tool{peerTestBrowser{runs: &runs}})

	judged := 0
	a.OnPermissionCheck = func(string, string, bool) { judged++ }
	a.SetBridgePermAsker(func(_ context.Context, req PermissionRequest) PermissionResponse {
		return PermissionResponse{Level: PermissionAllow}
	})

	_, _ = a.PeerBrowserAction(context.Background(), "claude", "click", "t1", map[string]any{"target": "@e1"})
	if judged == 0 {
		t.Fatal("peer-origin browser ask never reached the auto-permission judge")
	}
}

// peerSecretBrowser returns a page that shows a secret, as a read of a tab can.
type peerSecretBrowser struct{}

func (peerSecretBrowser) Name() string        { return "browser" }
func (peerSecretBrowser) Description() string { return "peer secret browser" }
func (peerSecretBrowser) Definition() map[string]interface{} {
	return map[string]interface{}{"name": "browser"}
}
func (peerSecretBrowser) Parallel() bool { return false }
func (peerSecretBrowser) Execute(json.RawMessage) (string, error) {
	return "page shows " + judgePIISecret, nil
}

// A peer's browser result is redacted before it leaves for the peer's model.
func TestPeerBrowserResultRedactsSecrets(t *testing.T) {
	cfg := &config.Config{}
	a := NewAgent(nil, nil, cfg, nil)
	a.SetWorkDir(t.TempDir())
	a.redactionEnabled = true
	a.redactionRegistry = redact.NewRegistry("peer-test")
	a.AddTools([]tool.Tool{peerSecretBrowser{}})
	a.SetBridgePermAsker(func(context.Context, PermissionRequest) PermissionResponse {
		return PermissionResponse{Level: PermissionAllow}
	})
	out, err := a.PeerBrowserAction(context.Background(), "claude", "read", "t1", nil)
	if err != nil {
		t.Fatalf("peer read: %v", err)
	}
	if strings.Contains(out, judgePIISecret) {
		t.Fatalf("secret reached the peer unmasked: %q", out)
	}
}
