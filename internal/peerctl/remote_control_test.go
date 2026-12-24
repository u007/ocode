package peerctl

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
)

// controlFakeHost is a host with the full remote op set. Each control call is
// recorded as "op|host|id|from". Sessions fails, so a test sees it if a remote op
// ever reaches the local owner() lookup.
type controlFakeHost struct {
	*fakeHost
	mu    sync.Mutex
	calls []string
}

func (h *controlFakeHost) Sessions() ([]SessionInfo, error) {
	return nil, errors.New("a remote op must not look up local sessions")
}

func (h *controlFakeHost) record(call string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, call)
}

func (h *controlFakeHost) RemoteSessions(context.Context) ([]RemoteSession, []RemoteNote, error) {
	return []RemoteSession{{Host: "dev@box", ID: "rs-1"}}, nil, nil
}

func (h *controlFakeHost) RemoteQueue(_ context.Context, host, id, markedText string) error {
	h.record("remote_queue|" + host + "|" + id + "|" + markedText)
	return nil
}

func (h *controlFakeHost) RemoteStop(_ context.Context, host, id, from string) error {
	h.record(OpRemoteStop + "|" + host + "|" + id + "|" + from)
	return nil
}

func (h *controlFakeHost) RemotePause(_ context.Context, host, id, from string) error {
	h.record(OpRemotePause + "|" + host + "|" + id + "|" + from)
	return nil
}

func (h *controlFakeHost) RemoteResume(_ context.Context, host, id, from string) error {
	h.record(OpRemoteResume + "|" + host + "|" + id + "|" + from)
	return nil
}

func (h *controlFakeHost) got() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.calls...)
}

// TestDispatchRemoteControlRoutesBeforeOwner: the three remote control ops reach
// the RemoteHost without a local session lookup, and they refuse a missing or
// invalid requester before any call.
func TestDispatchRemoteControlRoutesBeforeOwner(t *testing.T) {
	h := &controlFakeHost{fakeHost: &fakeHost{}}
	hosts := []Host{h}
	ctx := context.Background()

	for _, op := range []string{OpRemoteStop, OpRemotePause, OpRemoteResume} {
		req := Request{Op: op, Host: "dev@box", SessionID: "rs-1", From: "cc"}
		if err := dispatchErr(ctx, hosts, req); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	want := []string{
		"remote_stop|dev@box|rs-1|cc",
		"remote_pause|dev@box|rs-1|cc",
		"remote_resume|dev@box|rs-1|cc",
	}
	if got := h.got(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("control calls = %q, want %q", got, want)
	}

	refused := []struct {
		name string
		req  Request
		want string
	}{
		{"empty from", Request{Op: OpRemotePause, Host: "dev@box", SessionID: "rs-1"}, "invalid from"},
		{"bracketed from", Request{Op: OpRemoteStop, Host: "dev@box", SessionID: "rs-1", From: "[cc]"}, "invalid from"},
		{"no host", Request{Op: OpRemoteResume, SessionID: "rs-1", From: "cc"}, "host is required"},
		{"no session", Request{Op: OpRemoteStop, Host: "dev@box", From: "cc"}, "session_id is required"},
	}
	for _, tc := range refused {
		if err := dispatchErr(ctx, hosts, tc.req); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want it to contain %q", tc.name, err, tc.want)
		}
	}
	if n := len(h.got()); n != len(want) {
		t.Fatalf("a refused request reached the host: %d calls, want %d", n, len(want))
	}
}

// TestDispatchRemoteControlWithoutRemoteHostSaysSo: a socket whose host has no
// remote ops answers the no-remote-host reply, so the client can tell it apart.
func TestDispatchRemoteControlWithoutRemoteHostSaysSo(t *testing.T) {
	hosts := []Host{&fakeHost{}}
	err := dispatchErr(context.Background(), hosts, Request{Op: OpRemoteStop, Host: "dev@box", SessionID: "rs-1", From: "cc"})
	if !IsNoRemoteHost(err) {
		t.Fatalf("err = %v, want the no-remote-host reply", err)
	}
}

// TestControlRemoteSendsOnlyToTheListingSocket: the control op goes to the one
// socket that listed the session, and a failure there is not retried on the
// other socket, because the host may already have acted.
func TestControlRemoteSendsOnlyToTheListingSocket(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })

	rows := serveRaw(t, dir, "rows.sock", func(req Request) Response {
		switch req.Op {
		case OpList:
			return Response{}
		case OpRemoteList:
			return Response{RemoteSessions: []RemoteSession{{Host: "dev@box", ID: "rs-1", Status: "running", TurnActive: true}}}
		default:
			return Response{Error: "boom"}
		}
	})
	other := serveRaw(t, dir, "other.sock", func(req Request) Response {
		return Response{}
	})

	listing, err := ListRemote(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sock, err := listing.SocketFor("dev@box", "rs-1")
	if err != nil {
		t.Fatal(err)
	}
	if sock != rows.path {
		t.Fatalf("SocketFor = %s, want the listing socket %s", sock, rows.path)
	}

	err = ControlRemote(context.Background(), sock, OpRemoteStop, "dev@box", "rs-1", "cc")
	if err == nil || err.Error() != "boom" {
		t.Fatalf("ControlRemote err = %v, want the socket's own error returned as is", err)
	}
	if n := countControlOps(rows.requests()); n != 1 {
		t.Fatalf("listing socket got %d control ops, want exactly 1 (no retry)", n)
	}
	if n := countControlOps(other.requests()); n != 0 {
		t.Fatalf("control op reached the socket that did not list the session: %d", n)
	}

	before := len(rows.requests())
	if err := ControlRemote(context.Background(), sock, OpRemotePause, "dev@box", "rs-1", "bad name"); err == nil {
		t.Fatal("an invalid from must be refused before any socket is dialled")
	}
	if n := len(rows.requests()); n != before {
		t.Fatalf("an invalid from sent %d requests", n-before)
	}
	if err := ControlRemote(context.Background(), sock, OpRemoteQueue, "dev@box", "rs-1", "cc"); err == nil {
		t.Fatal("ControlRemote must refuse an op that is not a control op")
	}
}

// countControlOps counts the remote control ops in reqs.
func countControlOps(reqs []Request) int {
	n := 0
	for _, r := range reqs {
		switch r.Op {
		case OpRemoteStop, OpRemotePause, OpRemoteResume:
			n++
		}
	}
	return n
}

// The listing fake of remote_test.go also has to answer the control ops now that
// RemoteHost requires them. They are declared here, beside the control tests,
// and do nothing: remote_test.go checks only the listing and the queue.
func (h *remoteFakeHost) RemoteStop(context.Context, string, string, string) error   { return nil }
func (h *remoteFakeHost) RemotePause(context.Context, string, string, string) error  { return nil }
func (h *remoteFakeHost) RemoteResume(context.Context, string, string, string) error { return nil }
