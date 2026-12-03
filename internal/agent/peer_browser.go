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

// peerBrowserSeq numbers peer browser calls, so each one has its own tool-call
// id for the executed-mark and the content guard.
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
	if !a.CanPeerApprove() {
		return "", errors.New("needs_approval: no interactive approver for this session")
	}
	a.toolsMu.RLock()
	_, has := a.tools[peerBrowserToolName]
	a.toolsMu.RUnlock()
	if !has {
		return "", errors.New("browser_unavailable: this session has no browser tool")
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
		return "", errors.New("busy: another peer browser action is running on this session")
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
	args := make(map[string]any, len(params)+2)
	for k, v := range params {
		args[k] = v
	}
	args["action"] = action
	args["tab"] = tab
	raw, err := json.Marshal(args)
	if err != nil {
		return "", fmt.Errorf("encode browser call: %w", err)
	}
	id := fmt.Sprintf("peer-browser-%d", peerBrowserSeq.Add(1))
	text, err := a.handleToolCallWithContext(ctx, peerBrowserToolName, raw, nil, id)
	if err != nil {
		a.guardExecuted.Delete(id)
		return "", err
	}
	if denied {
		a.guardExecuted.Delete(id)
		if ctx.Err() != nil {
			return "", fmt.Errorf("timed out waiting for the session's human to answer the browser action: %w", ctx.Err())
		}
		return "", errors.New("denied: the session's human declined this browser action")
	}
	if strings.HasPrefix(text, tool.SentinelPermissionAsk) {
		// No asker answered, so the call did not run.
		return "", errors.New("needs_approval: the browser action was not answered")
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
	masked, rerr := a.scanToolResult(peerBrowserToolName, string(raw), text)
	if rerr != nil {
		return "", rerr
	}
	// The content guard vets what the browser returned, as it does for browser_run's
	// sub-steps: this path is not the Step dispatch site that runs it otherwise.
	return peerBrowserResult(a.guardExecutedToolResult(ctx, id, peerBrowserToolName, string(raw), masked))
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
