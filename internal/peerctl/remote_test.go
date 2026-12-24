package peerctl

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// remoteFakeHost is fakeHost with the remote ops added. It embeds fakeHost, so
// the existing fake is untouched.
type remoteFakeHost struct {
	*fakeHost
	mu        sync.Mutex
	listCalls int
	queued    []string // "host|id|marked text"
}

func (h *remoteFakeHost) RemoteSessions(ctx context.Context) ([]RemoteSession, []RemoteNote, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.listCalls++
	return []RemoteSession{{Host: "dev@box", ID: "rs-1"}}, nil, nil
}

func (h *remoteFakeHost) RemoteQueue(ctx context.Context, host, id, markedText string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.queued = append(h.queued, host+"|"+id+"|"+markedText)
	return nil
}

// TestDispatchLocalOpsNeverCallRemoteHost pins the separation the remote ops
// rely on: a local list or send never asks a RemoteHost, so a slow remote host
// cannot delay or hide local sessions.
func TestDispatchLocalOpsNeverCallRemoteHost(t *testing.T) {
	h := &remoteFakeHost{fakeHost: &fakeHost{}}
	hosts := []Host{h}

	resp := dispatch(context.Background(), hosts, Request{Op: OpList})
	if resp.Error != "" || len(resp.Sessions) != 2 {
		t.Fatalf("list = %+v, want the two local sessions", resp)
	}
	if err := dispatchErr(context.Background(), hosts, Request{Op: OpQueue, SessionID: "ses_a", From: "cc", Content: "hi"}); err != nil {
		t.Fatalf("local queue: %v", err)
	}
	if h.listCalls != 0 {
		t.Fatalf("local ops called RemoteSessions %d times, want 0", h.listCalls)
	}
}

// dispatchErr returns the error of one dispatch, or nil.
func dispatchErr(ctx context.Context, hosts []Host, req Request) error {
	if resp := dispatch(ctx, hosts, req); resp.Error != "" {
		return errors.New(resp.Error)
	}
	return nil
}

func TestDispatchRemoteQueueMarksAndValidates(t *testing.T) {
	h := &remoteFakeHost{fakeHost: &fakeHost{}}
	hosts := []Host{h}
	ctx := context.Background()

	ok := Request{Op: OpRemoteQueue, Host: "dev@box", SessionID: "rs-1", From: "cc", Content: "please check"}
	if err := dispatchErr(ctx, hosts, ok); err != nil {
		t.Fatalf("remote queue: %v", err)
	}
	want := "dev@box|rs-1|" + ExternalMessage("cc", "please check")
	if len(h.queued) != 1 || h.queued[0] != want {
		t.Fatalf("queued = %q, want the external-agent marked text %q", h.queued, want)
	}

	for name, req := range map[string]Request{
		"no host":    {Op: OpRemoteQueue, SessionID: "rs-1", From: "cc", Content: "x"},
		"no session": {Op: OpRemoteQueue, Host: "dev@box", From: "cc", Content: "x"},
		"no content": {Op: OpRemoteQueue, Host: "dev@box", SessionID: "rs-1", From: "cc", Content: "  "},
		"bad from":   {Op: OpRemoteQueue, Host: "dev@box", SessionID: "rs-1", From: "a b", Content: "x"},
	} {
		if err := dispatchErr(ctx, hosts, req); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	if len(h.queued) != 1 {
		t.Fatalf("a refused request must not queue, queued = %q", h.queued)
	}
}

func TestDispatchRemoteListWithoutRemoteHostSaysSo(t *testing.T) {
	// A host that is not a RemoteHost (the TUI's) answers the no-remote error,
	// which a client reads as "no remote support" on that socket.
	resp := dispatch(context.Background(), []Host{&fakeHost{}}, Request{Op: OpRemoteList})
	if resp.Error != NoRemoteHostError || !IsNoRemoteHost(errors.New(resp.Error)) {
		t.Fatalf("remote list on a non-remote socket = %+v", resp)
	}
}

// rawSocket is a fake socket that answers by op. It records the requests it
// receives, so a test can see which socket a send went to.
type rawSocket struct {
	path  string
	mu    sync.Mutex
	sent  []Request
	reply func(Request) Response
}

func (s *rawSocket) requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.sent...)
}

// serveRaw listens on dir/name and answers each request with reply.
func serveRaw(t *testing.T, dir, name string, reply func(Request) Response) *rawSocket {
	t.Helper()
	s := &rawSocket{path: filepath.Join(dir, name), reply: reply}
	ln, err := net.Listen("unix", s.path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				line, err := bufio.NewReader(conn).ReadBytes('\n')
				if err != nil {
					return
				}
				var req Request
				if err := json.Unmarshal(line, &req); err != nil {
					return
				}
				s.mu.Lock()
				s.sent = append(s.sent, req)
				s.mu.Unlock()
				b, _ := json.Marshal(s.reply(req))
				_, _ = conn.Write(append(b, '\n'))
			}()
		}
	}()
	return s
}

// TestListRemoteRowsWinAndSendGoesToTheRowSocket: one socket has a not-connected
// note for dev@box, another has the rows. The rows win, and the send goes to the
// socket that listed the session. A socket that answers with an older ocode's
// error is skipped.
func TestListRemoteRowsWinAndSendGoesToTheRowSocket(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })

	list := func(resp Response) func(Request) Response {
		return func(req Request) Response {
			if req.Op == OpList {
				return Response{}
			}
			return resp
		}
	}
	noted := serveRaw(t, dir, "a.sock", list(Response{
		RemoteNotes: []RemoteNote{{Host: "dev@box", Reason: "not connected"}, {Host: "solo@box", Reason: "not connected"}},
	}))
	rows := serveRaw(t, dir, "b.sock", list(Response{
		RemoteSessions: []RemoteSession{{Host: "dev@box", ID: "rs-1", Status: "running", TurnActive: true}},
	}))
	// An older ocode refuses the empty From before it knows the op.
	old := serveRaw(t, dir, "c.sock", list(Response{Error: `invalid from "": use 1-40 of A-Z a-z 0-9 . _ -`}))

	listing, err := ListRemote(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listing.Peers != 3 {
		t.Fatalf("Peers = %d, want 3", listing.Peers)
	}
	if len(listing.Sessions) != 1 || listing.Sessions[0].ID != "rs-1" {
		t.Fatalf("sessions = %+v, want the one row", listing.Sessions)
	}
	if len(listing.Notes) != 1 || listing.Notes[0].Host != "solo@box" {
		t.Fatalf("notes = %+v: dev@box has rows and must not keep its note", listing.Notes)
	}

	sock, err := listing.SocketFor("dev@box", "rs-1")
	if err != nil {
		t.Fatal(err)
	}
	if sock != rows.path {
		t.Fatalf("SocketFor = %s, want the rows socket %s", sock, rows.path)
	}
	if err := SendRemote(context.Background(), sock, "dev@box", "rs-1", "cc", "hi"); err != nil {
		t.Fatal(err)
	}
	// Discover's own list probe comes first; the send is the last request.
	if got := rows.requests(); len(got) == 0 || got[len(got)-1].Op != OpRemoteQueue || got[len(got)-1].Host != "dev@box" || got[len(got)-1].Content != "hi" {
		t.Fatalf("rows socket requests = %+v, want the queue op with host and content last", got)
	}
	for _, s := range []*rawSocket{noted, old} {
		for _, r := range s.requests() {
			if r.Op == OpRemoteQueue {
				t.Fatalf("send reached %s, which did not list the session", s.path)
			}
		}
	}

	if _, err := listing.SocketFor("dev@box", "rs-missing"); err == nil || !strings.Contains(err.Error(), "no connected remote session") {
		t.Fatalf("an unlisted session must fail, got %v", err)
	}
}

// serveDropping listens on dir/name and answers the discovery probe, OpList, so
// Discover keeps the socket. Every other op gets its connection closed with no
// reply: a socket that is live and then fails in transport.
func serveDropping(t *testing.T, dir, name string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				line, err := bufio.NewReader(conn).ReadBytes('\n')
				if err != nil {
					return
				}
				var req Request
				if json.Unmarshal(line, &req) != nil || req.Op != OpList {
					return
				}
				b, _ := json.Marshal(Response{})
				_, _ = conn.Write(append(b, '\n'))
			}()
		}
	}()
	return path
}

// TestListRemoteTransportFailureGivesOneNamedNote: a socket that fails in
// transport gets one note with an empty host that names the socket, and it is
// kept through the sort next to the other host's note. The working socket's rows
// still come back. A stale socket file is removed by Discover and adds no note.
func TestListRemoteTransportFailureGivesOneNamedNote(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })

	good := serveRaw(t, dir, "b.sock", func(req Request) Response {
		if req.Op == OpList {
			return Response{}
		}
		return Response{
			RemoteSessions: []RemoteSession{{Host: "dev@box", ID: "rs-1"}},
			RemoteNotes:    []RemoteNote{{Host: "solo@box", Reason: "not connected"}},
		}
	})
	dropped := serveDropping(t, dir, "a.sock")
	// A stale socket file: nothing listens, so Discover must remove it.
	stalePath := filepath.Join(dir, "stale.sock")
	stale, err := net.Listen("unix", stalePath)
	if err != nil {
		t.Fatal(err)
	}
	stale.(*net.UnixListener).SetUnlinkOnClose(false)
	stale.Close()

	listing, err := ListRemote(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listing.Peers != 2 {
		t.Fatalf("Peers = %d, want 2: the stale socket must not be listed", listing.Peers)
	}
	if _, err := os.Stat(stalePath); !os.IsNotExist(err) {
		t.Fatalf("stale socket file still present (stat err %v): Discover must remove it", err)
	}
	if len(listing.Sessions) != 1 || listing.Sessions[0].ID != "rs-1" {
		t.Fatalf("sessions = %+v, want the working socket's row", listing.Sessions)
	}
	if sock, err := listing.SocketFor("dev@box", "rs-1"); err != nil || sock != good.path {
		t.Fatalf("SocketFor = %q, %v; want the working socket", sock, err)
	}
	if len(listing.Notes) != 2 {
		t.Fatalf("notes = %+v, want the transport note and solo@box", listing.Notes)
	}
	if n := listing.Notes[0]; n.Host != "" || !strings.Contains(n.Reason, dropped) || n.Partial {
		t.Fatalf("transport note = %+v, want an empty host whose reason names %s", n, dropped)
	}
	if n := listing.Notes[1]; n.Host != "solo@box" {
		t.Fatalf("second note = %+v, want solo@box", n)
	}
}

// TestListRemoteOldServerRepliesStaySilent: the reply errors of an older ocode
// and the no-remote-host reply are skipped with no note, as before.
func TestListRemoteOldServerRepliesStaySilent(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })

	replies := []string{
		"unknown op: remote_list",
		`invalid from "": use 1-40 of A-Z a-z 0-9 . _ -`,
		"session_id is required",
		NoRemoteHostError,
	}
	for i, reply := range replies {
		serveRaw(t, dir, fmt.Sprintf("old%d.sock", i), func(req Request) Response {
			if req.Op == OpList {
				return Response{}
			}
			return Response{Error: reply}
		})
	}
	listing, err := ListRemote(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if listing.Peers != len(replies) {
		t.Fatalf("Peers = %d, want %d", listing.Peers, len(replies))
	}
	if len(listing.Notes) != 0 || len(listing.Sessions) != 0 {
		t.Fatalf("old-server replies must add nothing, got notes=%+v sessions=%+v", listing.Notes, listing.Sessions)
	}
}

// TestListRemotePartialNoteSurvivesRowsAndFailureNoteDoesNot: a host's Partial
// note is kept when another socket lists its rows, while that socket's failure
// note for the same host is dropped, as before.
func TestListRemotePartialNoteSurvivesRowsAndFailureNoteDoesNot(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })

	serveRaw(t, dir, "a.sock", func(req Request) Response {
		if req.Op == OpList {
			return Response{}
		}
		return Response{RemoteNotes: []RemoteNote{
			{Host: "dev@box", Reason: "not connected"},
			{Host: "dev@box", Reason: "listing truncated: first 3 rows shown; older or extra rows not listed", Partial: true},
		}}
	})
	serveRaw(t, dir, "b.sock", func(req Request) Response {
		if req.Op == OpList {
			return Response{}
		}
		return Response{RemoteSessions: []RemoteSession{{Host: "dev@box", ID: "rs-1"}}}
	})
	listing, err := ListRemote(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(listing.Notes) != 1 || !listing.Notes[0].Partial || listing.Notes[0].Host != "dev@box" {
		t.Fatalf("notes = %+v, want only the Partial note for dev@box", listing.Notes)
	}
}

// TestTransportNoteReasonNamesTheSocketAndIsBounded: the reason keeps the socket
// path even when the error does not carry it, and is cut to remoteNoteRunes.
func TestTransportNoteReasonNamesTheSocketAndIsBounded(t *testing.T) {
	if got := transportNoteReason("/tmp/x.sock", errors.New("set deadline: boom")); got != "/tmp/x.sock: set deadline: boom" {
		t.Fatalf("reason = %q, want the socket path in front", got)
	}
	long := transportNoteReason("/tmp/x.sock", errors.New("dial /tmp/x.sock: "+strings.Repeat("e", 400)))
	if n := len([]rune(long)); n != remoteNoteRunes+1 || !strings.HasSuffix(long, "…") {
		t.Fatalf("long reason has %d runes, want %d ending in an ellipsis", n, remoteNoteRunes+1)
	}
}
