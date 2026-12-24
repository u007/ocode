package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/u007/ocode/internal/peerctl"
)

// This file is the remote control half of peerHost.RemoteHost: stop, pause and
// resume on a session of a connected remote host. Each call goes through the
// host's own server with the Pulse write helper (pulseRemotePostJSON), so it never
// dials, and a host that is not connected is refused. The peer socket is local
// only, so pause needs its own route on the host (POST peer-pause), and a host
// running an older ocode lacks it.

var _ peerctl.RemoteHost = peerHost{}

// errRemotePauseOlder is the answer when the remote host has no peer-pause route,
// which is an ocode that predates it.
var errRemotePauseOlder = errors.New("remote host runs an older ocode; restart its serve to pause sessions")

// remoteSessionRoute is one per-session route on a remote host's server. The id
// is path-escaped as the other remote session calls do.
func remoteSessionRoute(id, action string) string {
	return "/api/sessions/" + url.PathEscape(id) + "/" + action
}

// RemoteStop cancels a remote session's running turn. It is the host's own cancel
// route (handleCancelSession), which does what peerHost.Stop does locally: it
// calls interruptSessionWork. The route takes no body and ignores from.
func (p peerHost) RemoteStop(ctx context.Context, host, id, from string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.h.pulseRemoteSessionHostOK(host); err != nil {
		return err
	}
	return p.h.pulseRemotePostJSON(host, remoteSessionRoute(id, "cancel"), struct{}{}, nil)
}

// RemotePause holds a remote session's queue after its current turn, on behalf of
// from. A 404 whose message is not "session not found" means the host has no
// peer-pause route at all (the catch-all answers an unknown /api path that way),
// so it is reported as an older ocode, not as a missing session.
func (p peerHost) RemotePause(ctx context.Context, host, id, from string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.h.pulseRemoteSessionHostOK(host); err != nil {
		return err
	}
	var resp struct {
		Paused bool `json:"paused"`
	}
	err := p.h.pulseRemotePostJSON(host, remoteSessionRoute(id, "peer-pause"), map[string]string{"from": from}, &resp)
	var se *pulseRemoteStatusError
	if errors.As(err, &se) && se.Status == http.StatusNotFound && se.Msg != "session not found" {
		return errRemotePauseOlder
	}
	if err != nil {
		return err
	}
	if !resp.Paused {
		return fmt.Errorf("session %s on %s did not confirm the pause", id, host)
	}
	return nil
}

// RemoteResume lifts a remote session's pause. The host's peer-resume route
// answers 200 with resumed false for a session that is not paused. Local Resume
// refuses that, so this does too, and the two verbs read the same.
func (p peerHost) RemoteResume(ctx context.Context, host, id, from string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.h.pulseRemoteSessionHostOK(host); err != nil {
		return err
	}
	var resp struct {
		Resumed bool `json:"resumed"`
	}
	if err := p.h.pulseRemotePostJSON(host, remoteSessionRoute(id, "peer-resume"), struct{}{}, &resp); err != nil {
		return err
	}
	if !resp.Resumed {
		return fmt.Errorf("session %s on %s is not paused", id, host)
	}
	return nil
}
