package server

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/browsertabs"
	"github.com/u007/ocode/internal/peerctl"
	"github.com/u007/ocode/internal/tool"
)

// peerFakeBrowserTool stands in for the browser tool. It counts its runs, so a
// test can show whether a peer call reached the tool at all.
type peerFakeBrowserTool struct{ runs *int }

func (t peerFakeBrowserTool) Name() string        { return "browser" }
func (t peerFakeBrowserTool) Description() string { return "fake browser for peer tests" }
func (t peerFakeBrowserTool) Definition() map[string]interface{} {
	return map[string]interface{}{"name": "browser"}
}
func (t peerFakeBrowserTool) Parallel() bool { return false }
func (t peerFakeBrowserTool) Execute(args json.RawMessage) (string, error) {
	*t.runs++
	var p struct {
		Action string `json:"action"`
		Tab    string `json:"tab"`
	}
	if err := json.Unmarshal(args, &p); err != nil {
		return "", err
	}
	return "fake-browser ran " + p.Action + " " + p.Tab, nil
}

// peerBrowserSession registers a resident session on a project with tab t1 on its
// strip, a fake browser tool, and msgs as its transcript. It returns the runs
// counter of the fake tool.
func peerBrowserSession(t *testing.T, h *Handler, id string, msgs []agent.Message) *int {
	t.Helper()
	root := t.TempDir()
	store, err := browsertabs.NewStoreAt(filepath.Join(t.TempDir(), "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	h.browserTabsStore = store
	if err := store.ApplyBulk(map[string]browsertabs.ProjectBrowsers{root: {
		Tabs:     []browsertabs.Tab{{ID: "t1", Title: "Docs"}},
		ActiveID: "t1",
		Surfaces: map[string]browsertabs.Surface{"t1": {URL: "https://a.dev/", History: []string{"https://a.dev/"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	registerResidentSession(t, h, id, root, false, msgs)
	runs := new(int)
	h.lookupAgentSession(id).agent.AddTools([]tool.Tool{peerFakeBrowserTool{runs: runs}})
	return runs
}

// A peer's browser action runs through the target's tool path, answered by the
// target's asker, and leaves the target's transcript and callbacks untouched.
func TestPeerBrowserRunsThroughTargetWithoutTouchingTranscript(t *testing.T) {
	h := pulseTestHandler(t)
	msgs := []agent.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}}
	runs := peerBrowserSession(t, h, "ses_pb", msgs)
	as := h.lookupAgentSession("ses_pb")

	asked := 0
	as.agent.SetSubAgentPermAsker(func(agent.PermissionRequest) agent.PermissionResponse {
		asked++
		return agent.PermissionResponse{Level: agent.PermissionAllow}
	})
	emitted := 0
	as.agent.OnMessage = func(agent.Message) { emitted++ }
	as.agent.OnDelta = func(kind, text string) { emitted++ }

	p := peerHost{h: h}
	info, err := p.Info("ses_pb")
	if err != nil {
		t.Fatal(err)
	}
	if !info.CanApprove {
		t.Fatal("a session with an asker must report can_approve")
	}
	// A mutating action always asks the human (the permission manager's browser
	// rule), so this is the path where the target's asker must answer.
	text, err := p.Browser(context.Background(), "ses_pb", peerctl.BrowserCall{
		Peer: "claude", Action: "click", Tab: "t1", Params: map[string]any{"target": "@e1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if text != "fake-browser ran click t1" {
		t.Fatalf("text = %q", text)
	}
	if *runs != 1 {
		t.Fatalf("browser tool ran %d times, want 1", *runs)
	}
	if asked != 1 {
		t.Fatalf("target's asker was consulted %d times, want 1", asked)
	}
	if len(as.messages) != len(msgs) {
		t.Fatalf("transcript grew from %d to %d rows", len(msgs), len(as.messages))
	}
	if emitted != 0 {
		t.Fatalf("peer call emitted %d transcript callbacks", emitted)
	}
}

// A session with no blocking asker refuses the call, and the tool never runs.
func TestPeerBrowserRefusedWithoutApproverRunsNothing(t *testing.T) {
	h := pulseTestHandler(t)
	runs := peerBrowserSession(t, h, "ses_na", nil)
	p := peerHost{h: h}

	info, err := p.Info("ses_na")
	if err != nil {
		t.Fatal(err)
	}
	if info.CanApprove {
		t.Fatal("a session without an asker must not report can_approve")
	}
	_, err = p.Browser(context.Background(), "ses_na", peerctl.BrowserCall{
		Peer: "claude", Action: "snapshot", Tab: "t1", Params: map[string]any{},
	})
	if err == nil || err.Error() != "needs_approval: ses_na has no interactive approver" {
		t.Fatalf("err = %v", err)
	}
	if *runs != 0 {
		t.Fatalf("browser tool ran %d times without an approver", *runs)
	}
}

// The target's human denies: the call errors, and the tool never runs.
func TestPeerBrowserDeniedByTargetHumanRunsNothing(t *testing.T) {
	h := pulseTestHandler(t)
	runs := peerBrowserSession(t, h, "ses_dn", nil)
	as := h.lookupAgentSession("ses_dn")
	as.agent.SetSubAgentPermAsker(func(agent.PermissionRequest) agent.PermissionResponse {
		return agent.PermissionResponse{Level: agent.PermissionDeny}
	})

	_, err := peerHost{h: h}.Browser(context.Background(), "ses_dn", peerctl.BrowserCall{
		Peer: "claude", Action: "click", Tab: "t1", Params: map[string]any{"target": "@e1"},
	})
	if err == nil || !strings.HasPrefix(err.Error(), "denied:") {
		t.Fatalf("err = %v, want a denial", err)
	}
	if *runs != 0 {
		t.Fatalf("browser tool ran %d times after a denial", *runs)
	}
}

// A project served by a remote host keeps its browser there: this server refuses
// the call and drives no local browser for it.
func TestPeerBrowserRefusesRemoteHostedProject(t *testing.T) {
	h := pulseTestHandler(t)
	root := t.TempDir()
	store, err := browsertabs.NewStoreAt(filepath.Join(t.TempDir(), "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	h.browserTabsStore = store
	if err := store.ApplyBulk(map[string]browsertabs.ProjectBrowsers{root: {
		Tabs:     []browsertabs.Tab{{ID: "t1", Title: "Docs"}},
		ActiveID: "t1",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := h.projects.AddRemote("user@devbox", root); err != nil {
		t.Fatal(err)
	}
	registerResidentSession(t, h, "ses_rm", root, false, nil)
	runs := 0
	h.lookupAgentSession("ses_rm").agent.AddTools([]tool.Tool{peerFakeBrowserTool{runs: &runs}})
	h.lookupAgentSession("ses_rm").agent.SetSubAgentPermAsker(func(agent.PermissionRequest) agent.PermissionResponse {
		return agent.PermissionResponse{Level: agent.PermissionAllow}
	})

	_, err = peerHost{h: h}.Browser(context.Background(), "ses_rm", peerctl.BrowserCall{
		Peer: "claude", Action: "click", Tab: "t1", Params: map[string]any{"target": "@e1"},
	})
	if err == nil || !strings.HasPrefix(err.Error(), "browser_unavailable:") || !strings.Contains(err.Error(), "remote host user@devbox") {
		t.Fatalf("err = %v, want a remote-host refusal", err)
	}
	if runs != 0 {
		t.Fatalf("browser tool ran %d times for a remote project", runs)
	}
}
