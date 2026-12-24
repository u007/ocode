package mcpcli

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// remotePeer is a fakePeer that also answers the remote ops, recording sends.
type remotePeer struct {
	*fakePeer
	mu           sync.Mutex
	remoteQueued []string // "host|id|marked text"
}

func (p *remotePeer) RemoteSessions(context.Context) ([]peerctl.RemoteSession, []peerctl.RemoteNote, error) {
	return []peerctl.RemoteSession{
			{Host: "dev@box", ID: "rs-3", Status: "idle", ProjectPath: "/srv/c"},
			{Host: "dev@box", ID: "rs-1", Status: "running", TurnActive: true, ProjectPath: "/srv/a"},
			{Host: "dev@box", ID: "rs-2", Status: "idle", ProjectPath: "/srv/b"},
		},
		[]peerctl.RemoteNote{{Host: "solo@box", Reason: "not connected"}}, nil
}

func (p *remotePeer) RemoteQueue(_ context.Context, host, id, marked string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.remoteQueued = append(p.remoteQueued, host+"|"+id+"|"+marked)
	return nil
}

// TestServeRemoteToolsRoundTrip runs list_remote_sessions (paged) and
// send_remote_message through toolsCall over a real socket. A session the
// socket did not list is refused, and nothing is sent for it.
func TestServeRemoteToolsRoundTrip(t *testing.T) {
	shortPeerDir(t)
	host := &remotePeer{fakePeer: &fakePeer{}}
	unregister, err := peerctl.Register(host)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	replies := serveLines(t, false,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"Cursor IDE"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_remote_sessions","arguments":{"limit":1,"offset":1}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"send_remote_message","arguments":{"host":"dev@box","session_id":"rs-2","content":"hello"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send_remote_message","arguments":{"host":"dev@box","session_id":"rs-404","content":"x"}}}`,
	)

	text, isErr := toolText(t, resultOf(t, replies, "2"))
	if isErr {
		t.Fatalf("list_remote_sessions: %s", text)
	}
	var page struct {
		Sessions []peerctl.RemoteSession `json:"sessions"`
		Notes    []peerctl.RemoteNote    `json:"notes"`
		Total    int                     `json:"total"`
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil {
		t.Fatalf("decode %q: %v", text, err)
	}
	// Sorted by id, so offset 1 of three is rs-2; the note is never paginated.
	if page.Total != 3 || len(page.Sessions) != 1 || page.Sessions[0].ID != "rs-2" || page.Sessions[0].Host != "dev@box" {
		t.Fatalf("page = %+v", page)
	}
	if len(page.Notes) != 1 || page.Notes[0].Host != "solo@box" {
		t.Fatalf("notes = %+v", page.Notes)
	}

	text, isErr = toolText(t, resultOf(t, replies, "3"))
	if isErr || !strings.Contains(text, "queued for remote session rs-2 on dev@box") {
		t.Fatalf("send_remote_message = %q (error=%v)", text, isErr)
	}
	text, isErr = toolText(t, resultOf(t, replies, "4"))
	if !isErr || !strings.Contains(text, "no connected remote session rs-404") {
		t.Fatalf("an unlisted session must be refused, got %q (error=%v)", text, isErr)
	}

	host.mu.Lock()
	defer host.mu.Unlock()
	if len(host.remoteQueued) != 1 || !strings.HasPrefix(host.remoteQueued[0], "dev@box|rs-2|[external-agent:") || !strings.HasSuffix(host.remoteQueued[0], "\nhello") {
		t.Fatalf("remote queued = %q, want one marked send to rs-2", host.remoteQueued)
	}
}
