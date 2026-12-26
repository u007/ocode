package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/u007/ocode/internal/tool"
)

// peerBrowserToolName is the browser tool's registered name.
const peerBrowserToolName = "browser"

// peerBrowserSeq numbers peer tool calls (browser and git), so each one has its
// own tool-call id for the executed-mark and the content guard.
var peerBrowserSeq atomic.Uint64

// CanPeerApprove reports whether this agent has a blocking permission asker, so
// the permission prompt a peer's browser action raises can reach a human. A
// session with none refuses a peer browser call rather than running it.
func (a *Agent) CanPeerApprove() bool {
	return a.bridgePermAsker != nil || a.subAgentPermAsker != nil || a.OnPermissionAsk != nil
}

// PeerBrowserAction runs one browser action for a peer on this agent. The action
// is the browser tool's own action name (the peerctl allowlist has already
// mapped it); params are its JSON parameters; tab is the strip tab id.
//
// The call goes through handleToolCallWithContext, the same path a model's own
// call takes: the refusal, the permission rules and any permission ask all run
// there. The auto-permission judge may allow the call, as it does a model's own;
// otherwise this session's human answers. The peer never answers. The result is text only, and it
// is returned to the peer, not appended to this session's transcript (no
// Message is built, so no row exists to orphan).
func (a *Agent) PeerBrowserAction(ctx context.Context, peer, action, tab string, params map[string]any) (string, error) {
	args := make(map[string]any, len(params)+2)
	for k, v := range params {
		args[k] = v
	}
	args["action"] = action
	args["tab"] = tab
	return a.runPeerTool(ctx, peer, peerBrowserToolName, "browser", args)
}

// runPeerTool is the shared body of the peer-driven tool calls (PeerBrowserAction,
// PeerGitAction). toolName is the registered tool the call goes through; kind names
// it in the messages a peer reads; args is the complete JSON argument object.
func (a *Agent) runPeerTool(ctx context.Context, peer, toolName, kind string, args map[string]any) (string, error) {
	if !a.CanPeerApprove() {
		return "", errors.New("needs_approval: no interactive approver for this session")
	}
	a.toolsMu.RLock()
	_, has := a.tools[toolName]
	a.toolsMu.RUnlock()
	if !has {
		return "", fmt.Errorf("%s_unavailable: this session has no %s tool", toolName, toolName)
	}
	// A session stopped and left idle keeps its stop channel closed until the next
	// turn re-arms it. A park on that channel denies at once, so the peer gets the
	// reason here instead of a dialog that flashes and clears.
	select {
	case <-a.StopCh():
		return "", errors.New("stopped: the session's last stop is still in effect; a new turn clears it")
	default:
	}
	if !a.peerBrowserMu.TryLock() {
		return "", fmt.Errorf("busy: another peer %s action is running on this session", kind)
	}
	defer a.peerBrowserMu.Unlock()

	// The bridge asker takes ctx, so the parked dialog closes when the peer's
	// deadline ends. The sub-agent asker ignores ctx, so it is the fallback only.
	var base func(PermissionRequest) PermissionResponse
	switch {
	case a.bridgePermAsker != nil:
		base = a.bridgeAsker(ctx)
	case a.subAgentPermAsker != nil:
		base = a.subAgentPermAsker
	default:
		base = a.OnPermissionAsk
	}
	var denied bool
	inner := attributePermAsker(base, "peer:"+peer)
	ctx = withPermissionAsker(ctx, func(req PermissionRequest) PermissionResponse {
		resp := inner(req)
		if resp.Level != PermissionAllow {
			denied = true
		}
		return resp
	})
	raw, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("encode %s call: %w", kind, err)
	}
	id := fmt.Sprintf("peer-%s-%d", kind, peerBrowserSeq.Add(1))
	text, err := a.handleToolCallWithContext(ctx, toolName, raw, nil, id)
	if err != nil {
		a.guardExecuted.Delete(id)
		return "", err
	}
	if denied {
		a.guardExecuted.Delete(id)
		if ctx.Err() != nil {
			return "", fmt.Errorf("timed out waiting for the session's human to answer the %s action: %w", kind, ctx.Err())
		}
		return "", fmt.Errorf("denied: the session's human declined this %s action", kind)
	}
	if strings.HasPrefix(text, tool.SentinelPermissionAsk) {
		// No asker answered, so the call did not run.
		return "", fmt.Errorf("needs_approval: the %s action was not answered", kind)
	}
	// A host-written denial (a permission rule, the LLM permission model, a locked
	// session) returns as text with no asker involved. Each one starts "denied:", so it
	// is an error here, not a result. Page text that begins "denied:" is refused too:
	// that fails closed and returns nothing the peer did not already get refused.
	if strings.HasPrefix(text, "denied:") {
		return "", errors.New(text)
	}
	// Secrets are redacted before anything leaves for a model, as on the Step path
	// (scanToolResult runs before guardExecutedToolResult there too).
	masked, rerr := a.scanToolResult(toolName, string(raw), text)
	if rerr != nil {
		return "", rerr
	}
	// The content guard vets what the browser returned, as it does for browser_run's
	// sub-steps: this path is not the Step dispatch site that runs it otherwise.
	return peerBrowserResult(a.guardExecutedToolResult(ctx, id, toolName, string(raw), masked))
}

// peerBrowserResult is the peer's view of a guarded browser text. The content guard
// asks through OnPermissionAsk, which server and TUI sessions leave nil, so a flagged
// result comes back as the permission sentinel. Its payload carries the flagged page
// text: it is withheld here, never returned, and no transcript row is made for it.
func peerBrowserResult(out string) (string, error) {
	if strings.HasPrefix(out, tool.SentinelPermissionAsk) {
		return "", errors.New("withheld: the content guard flagged this result, and the flag was not resolved in this peer call; nothing was returned")
	}
	return out, nil
}
