package mcpcli

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// controlPeer is a fakePeer that answers the remote listing and the remote
// control ops, recording each control call as "op|host|id|from".
type controlPeer struct {
	*fakePeer
	mu       sync.Mutex
	controls []string
}

func (p *controlPeer) RemoteSessions(context.Context) ([]peerctl.RemoteSession, []peerctl.RemoteNote, error) {
	return []peerctl.RemoteSession{{Host: "dev@box", ID: "rs-1", Status: "running", TurnActive: true, ProjectPath: "/srv/a"}}, nil, nil
}

func (p *controlPeer) RemoteQueue(context.Context, string, string, string) error { return nil }

func (p *controlPeer) record(op, host, id, from string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.controls = append(p.controls, op+"|"+host+"|"+id+"|"+from)
	return nil
}

func (p *controlPeer) RemoteStop(_ context.Context, host, id, from string) error {
	return p.record(peerctl.OpRemoteStop, host, id, from)
}

func (p *controlPeer) RemotePause(_ context.Context, host, id, from string) error {
	return p.record(peerctl.OpRemotePause, host, id, from)
}

func (p *controlPeer) RemoteResume(_ context.Context, host, id, from string) error {
	return p.record(peerctl.OpRemoteResume, host, id, from)
}

// TestServeControlRemoteSessionRoundTrip runs control_remote_session through
// toolsCall over a real socket. A listed session gets its op once. An unknown
// action and an unlisted session are refused, and nothing is sent for them.
func TestServeControlRemoteSessionRoundTrip(t *testing.T) {
	shortPeerDir(t)
	host := &controlPeer{fakePeer: &fakePeer{}}
	unregister, err := peerctl.Register(host)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	replies := serveLines(t, false,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"Cursor IDE"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"control_remote_session","arguments":{"host":"dev@box","session_id":"rs-1","action":"pause"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"control_remote_session","arguments":{"host":"dev@box","session_id":"rs-1","action":"kill"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"control_remote_session","arguments":{"host":"dev@box","session_id":"rs-404","action":"stop"}}}`,
	)

	text, isErr := toolText(t, resultOf(t, replies, "2"))
	if isErr || text != "pause sent to remote session rs-1 on dev@box" {
		t.Fatalf("pause: isErr=%v text=%q", isErr, text)
	}
	text, isErr = toolText(t, resultOf(t, replies, "3"))
	if !isErr || !strings.Contains(text, "action must be stop, pause or resume") {
		t.Fatalf("an unknown action must be refused: isErr=%v text=%q", isErr, text)
	}
	text, isErr = toolText(t, resultOf(t, replies, "4"))
	if !isErr || !strings.Contains(text, "no connected remote session") {
		t.Fatalf("an unlisted session must be refused: isErr=%v text=%q", isErr, text)
	}

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.controls) != 1 || !strings.HasPrefix(host.controls[0], "remote_pause|dev@box|rs-1|") || strings.HasSuffix(host.controls[0], "|") {
		t.Fatalf("controls = %q, want exactly one remote_pause to dev@box rs-1 with a requester name", host.controls)
	}
}

// remotePeer (serve_remote_test.go) is the RemoteHost of the list and send tests.
// It answers the control ops here, as a no-op, because RemoteHost now requires them.
func (p *remotePeer) RemoteStop(context.Context, string, string, string) error   { return nil }
func (p *remotePeer) RemotePause(context.Context, string, string, string) error  { return nil }
func (p *remotePeer) RemoteResume(context.Context, string, string, string) error { return nil }
