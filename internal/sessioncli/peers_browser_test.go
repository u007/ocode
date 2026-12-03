package sessioncli

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// browserCLIHost is a live session that can take a browser call: it has an
// approver, is idle and has tab t1 on its strip. It records each call it gets.
type browserCLIHost struct{ calls []peerctl.BrowserCall }

func (h *browserCLIHost) Sessions() ([]peerctl.SessionInfo, error) {
	return []peerctl.SessionInfo{{ID: "ses_cb", Kind: "serve", PID: os.Getpid(), CWD: "/x"}}, nil
}
func (h *browserCLIHost) Info(id string) (peerctl.SessionInfo, error) {
	return peerctl.SessionInfo{ID: id, CanApprove: true, Browser: []peerctl.BrowserTab{{ID: "t1"}}}, nil
}
func (h *browserCLIHost) Ask(context.Context, string, string, string) (string, error) {
	return "", nil
}
func (h *browserCLIHost) Queue(string, string, string) error { return nil }
func (h *browserCLIHost) Stop(string, string) error          { return nil }
func (h *browserCLIHost) Pause(string, string) error         { return nil }
func (h *browserCLIHost) Resume(string, string) error        { return nil }
func (h *browserCLIHost) Browser(_ context.Context, id string, call peerctl.BrowserCall) (string, error) {
	h.calls = append(h.calls, call)
	return "ran " + call.Action + " on " + call.Tab + " for " + call.Peer, nil
}

// setupBrowserPeer registers browserCLIHost on a fresh socket directory.
func setupBrowserPeer(t *testing.T) *browserCLIHost {
	t.Helper()
	sockDir, err := os.MkdirTemp("", "pb")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	peerctl.SetDirForTest(sockDir)
	t.Cleanup(func() { peerctl.SetDirForTest("") })
	h := &browserCLIHost{}
	unregister, err := peerctl.Register(h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)
	return h
}

func TestBrowserVerbRunsActionAndPrintsResultText(t *testing.T) {
	h := setupBrowserPeer(t)
	var out bytes.Buffer
	err := browserCmd([]string{"--as", "claude", "--yes", "ses_cb", "t1", "click", "target=@e7", "x=10"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != "ran click on t1 for claude" {
		t.Fatalf("output = %q", got)
	}
	if len(h.calls) != 1 || h.calls[0].Params["target"] != "@e7" || h.calls[0].Params["x"] != 10 {
		t.Fatalf("calls = %+v", h.calls)
	}
}

func TestBrowserVerbNeedsYesAndAs(t *testing.T) {
	h := setupBrowserPeer(t)
	var out bytes.Buffer
	if err := browserCmd([]string{"--as", "claude", "ses_cb", "t1", "snapshot"}, &out); err == nil || !strings.Contains(err.Error(), "without --yes") {
		t.Fatalf("no --yes: err = %v", err)
	}
	if err := browserCmd([]string{"--yes", "ses_cb", "t1", "snapshot"}, &out); err == nil || !strings.Contains(err.Error(), "--as") {
		t.Fatalf("no --as: err = %v", err)
	}
	if len(h.calls) != 0 {
		t.Fatalf("refused calls reached the session: %+v", h.calls)
	}
}

func TestBrowserVerbRejectsMalformedArgsAndShortUsage(t *testing.T) {
	setupBrowserPeer(t)
	var out bytes.Buffer
	if err := browserCmd([]string{"--as", "claude", "--yes", "ses_cb", "t1"}, &out); err == nil || !strings.Contains(err.Error(), "usage: ocode session browser") {
		t.Fatalf("short usage: err = %v", err)
	}
	if err := browserCmd([]string{"--as", "claude", "--yes", "ses_cb", "t1", "fill", "target"}, &out); err == nil || !strings.Contains(err.Error(), "must be key=value") {
		t.Fatalf("bare word: err = %v", err)
	}
	if err := browserCmd([]string{"--as", "claude", "--yes", "ses_cb", "t1", "fill", "value=a", "value=b"}, &out); err == nil || !strings.Contains(err.Error(), "given twice") {
		t.Fatalf("repeated key: err = %v", err)
	}
}

// The allowlist is enforced by the socket's host path, not by the CLI: an
// refused action comes back as the host's error and never reaches the session.
func TestBrowserVerbRefusedActionComesBackFromTheSocket(t *testing.T) {
	h := setupBrowserPeer(t)
	var out bytes.Buffer
	err := browserCmd([]string{"--as", "claude", "--yes", "ses_cb", "t1", "eval", "expression=document.cookie"}, &out)
	if err == nil || !strings.Contains(err.Error(), "browser_refused") {
		t.Fatalf("eval: err = %v", err)
	}
	if len(h.calls) != 0 {
		t.Fatalf("eval reached the session: %+v", h.calls)
	}
}
