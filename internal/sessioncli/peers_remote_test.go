package sessioncli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// These cases stop before any socket is dialled: each is refused by flag or
// argument checks that run first.
func TestRemoteTellFlagChecksRunBeforeAnySocket(t *testing.T) {
	var out bytes.Buffer
	if err := peerCmd("tell", []string{"--host", "", "--as", "cc", "--yes", "ses_1", "hi"}, &out); err == nil || !strings.Contains(err.Error(), "--host needs a remote host name") {
		t.Fatalf("an empty --host must be an error, not a local send: %v", err)
	}
	if err := peerCmd("tell", []string{"--host", "dev@box", "--as", "cc", "ses_1", "hi"}, &out); err == nil || !strings.Contains(err.Error(), "refusing to tell") {
		t.Fatalf("a remote tell without --yes must be refused: %v", err)
	}
	if err := peerCmd("stop", []string{"--host", "dev@box", "--as", "cc", "ses_1"}, &out); err == nil || !strings.Contains(err.Error(), "refusing to stop") {
		t.Fatalf("a remote stop without --yes must be refused before any socket: %v", err)
	}
}

func TestRemoteLsRejectsLocalOnlyFlags(t *testing.T) {
	var out bytes.Buffer
	for _, args := range [][]string{{"--remote", "--json"}, {"--remote", "--all"}, {"--remote", "--dir", "/tmp"}} {
		if err := peerCmd("ls", args, &out); err == nil || !strings.Contains(err.Error(), "--remote lists") {
			t.Fatalf("ls %v must be refused, got %v", args, err)
		}
	}
}

func TestFormatRemoteSessionLine(t *testing.T) {
	got := formatRemoteSessionLine(peerctl.RemoteSession{
		ID: "ses_9", Host: "dev@box", ProjectPath: "/srv/app", Status: "needs_permission",
		PendingAsk: "permission: rm -rf build", Title: "fix ci",
	})
	want := `ses_9  waiting on user (permission: rm -rf build)  dev@box  /srv/app  "fix ci"`
	if got != want {
		t.Fatalf("line = %q\nwant   %q", got, want)
	}
}

// cliRemoteHost is the cliFakeHost of setupPeers with the remote ops added. It
// shares the socket with the local fake, the way a server host shares a process.
type cliRemoteHost struct {
	*cliFakeHost
	remoteQueued []string // "host|id|marked text"
}

func (h *cliRemoteHost) RemoteSessions(context.Context) ([]peerctl.RemoteSession, []peerctl.RemoteNote, error) {
	return []peerctl.RemoteSession{{Host: "dev@box", ID: "rs-1", Status: "idle", ProjectPath: "/srv/app", Title: "ci"}},
		[]peerctl.RemoteNote{{Host: "solo@box", Reason: "not connected"}}, nil
}

func (h *cliRemoteHost) RemoteQueue(_ context.Context, host, id, marked string) error {
	h.remoteQueued = append(h.remoteQueued, host+"|"+id+"|"+marked)
	return nil
}

// TestRemoteLsAndTellRoundTrip runs ls --remote and tell --host through the real
// socket path. The remote text is marked, and the local queue stays empty.
func TestRemoteLsAndTellRoundTrip(t *testing.T) {
	local, _, _ := setupPeers(t)
	remote := &cliRemoteHost{cliFakeHost: &cliFakeHost{}}
	unregister, err := peerctl.Register(remote)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)

	var out bytes.Buffer
	if err := peerCmd("ls", []string{"--remote"}, &out); err != nil {
		t.Fatal(err)
	}
	want := "rs-1  idle  dev@box  /srv/app  \"ci\"\nremote host solo@box not listed: not connected\n"
	if out.String() != want {
		t.Fatalf("ls --remote printed\n%q\nwant\n%q", out.String(), want)
	}

	out.Reset()
	if err := peerCmd("tell", []string{"--host", "dev@box", "--as", "cc", "--yes", "rs-1", "run", "tests"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(remote.remoteQueued) != 1 || remote.remoteQueued[0] != "dev@box|rs-1|[external-agent:cc]\nrun tests" {
		t.Fatalf("remote queued = %q", remote.remoteQueued)
	}
	if len(local.queued) != 0 {
		t.Fatalf("a remote tell must not queue locally: %q", local.queued)
	}
	if out.String() != "tell: rs-1\n" {
		t.Fatalf("tell printed %q", out.String())
	}
}

func TestFormatRemoteNote(t *testing.T) {
	for _, tc := range []struct {
		note peerctl.RemoteNote
		want string
	}{
		{peerctl.RemoteNote{Reason: "read from /tmp/a.sock: EOF"}, "ocode app failed to answer: read from /tmp/a.sock: EOF"},
		{peerctl.RemoteNote{Host: "dev@box", Reason: "listing truncated: first 3 rows shown; older or extra rows not listed", Partial: true},
			"remote host dev@box: listing truncated: first 3 rows shown; older or extra rows not listed"},
		{peerctl.RemoteNote{Host: "solo@box", Reason: "not connected"}, "remote host solo@box not listed: not connected"},
	} {
		if got := formatRemoteNote(tc.note); got != tc.want {
			t.Fatalf("formatRemoteNote(%+v) = %q, want %q", tc.note, got, tc.want)
		}
	}
}

// serveDroppingSocket listens on path and answers only the discovery probe, so
// the socket passes Discover and then fails every other op in transport.
func serveDroppingSocket(t *testing.T, path string) {
	t.Helper()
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
				var req peerctl.Request
				if json.Unmarshal(line, &req) != nil || req.Op != peerctl.OpList {
					return
				}
				b, _ := json.Marshal(peerctl.Response{})
				_, _ = conn.Write(append(b, '\n'))
			}()
		}
	}()
}

// TestRemoteLsPrintsASocketThatFailedInTransport: a live local socket with no
// remote ops answers silently, while a socket that fails in transport prints one
// app line that names the socket path.
func TestRemoteLsPrintsASocketThatFailedInTransport(t *testing.T) {
	setupPeers(t)
	dir, err := peerctl.Dir()
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, "dropped.sock")
	serveDroppingSocket(t, sock)

	var out bytes.Buffer
	if err := peerCmd("ls", []string{"--remote"}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "ocode app failed to answer: ") || !strings.Contains(out.String(), sock) {
		t.Fatalf("ls --remote printed %q, want an app line naming %s", out.String(), sock)
	}
	if strings.Contains(out.String(), "remote host") {
		t.Fatalf("a transport failure has no host, printed %q", out.String())
	}
}
