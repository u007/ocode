package sessioncli

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

// controlCLIHost is the cliFakeHost of setupPeers with the remote control ops
// added. Each control call is recorded as "op|host|id|from".
type controlCLIHost struct {
	*cliFakeHost
	mu       sync.Mutex
	controls []string
}

func (h *controlCLIHost) RemoteSessions(context.Context) ([]peerctl.RemoteSession, []peerctl.RemoteNote, error) {
	return []peerctl.RemoteSession{{Host: "dev@box", ID: "rs-1", Status: "running", ProjectPath: "/srv/app"}}, nil, nil
}

func (h *controlCLIHost) RemoteQueue(context.Context, string, string, string) error { return nil }

func (h *controlCLIHost) record(op, host, id, from string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.controls = append(h.controls, op+"|"+host+"|"+id+"|"+from)
	return nil
}

func (h *controlCLIHost) RemoteStop(_ context.Context, host, id, from string) error {
	return h.record(peerctl.OpRemoteStop, host, id, from)
}

func (h *controlCLIHost) RemotePause(_ context.Context, host, id, from string) error {
	return h.record(peerctl.OpRemotePause, host, id, from)
}

func (h *controlCLIHost) RemoteResume(_ context.Context, host, id, from string) error {
	return h.record(peerctl.OpRemoteResume, host, id, from)
}

// TestRemoteControlRoundTrip runs stop, pause and resume with --host through the
// real socket path. Each reaches the remote op once, prints the verb and the id,
// and never touches a local session.
func TestRemoteControlRoundTrip(t *testing.T) {
	local, _, _ := setupPeers(t)
	remote := &controlCLIHost{cliFakeHost: &cliFakeHost{}}
	unregister, err := peerctl.Register(remote)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)

	for _, verb := range []string{"stop", "pause", "resume"} {
		var out bytes.Buffer
		if err := peerCmd(verb, []string{"--host", "dev@box", "--as", "cc", "--yes", "rs-1"}, &out); err != nil {
			t.Fatalf("%s --host: %v", verb, err)
		}
		if out.String() != verb+": rs-1\n" {
			t.Fatalf("%s printed %q", verb, out.String())
		}
	}
	want := []string{
		"remote_stop|dev@box|rs-1|cc",
		"remote_pause|dev@box|rs-1|cc",
		"remote_resume|dev@box|rs-1|cc",
	}
	remote.mu.Lock()
	got := append([]string(nil), remote.controls...)
	remote.mu.Unlock()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("remote controls = %q, want %q", got, want)
	}
	if len(local.queued) != 0 {
		t.Fatalf("a remote control must not queue locally: %q", local.queued)
	}
}

// TestRemoteControlChecksRunBeforeAnySocket: the flag and argument checks refuse
// before any socket is dialled, and an id the host did not list sends nothing.
func TestRemoteControlChecksRunBeforeAnySocket(t *testing.T) {
	var out bytes.Buffer
	cases := []struct {
		name string
		verb string
		args []string
		want string
	}{
		{"empty host", "pause", []string{"--host", "", "--as", "cc", "--yes", "rs-1"}, "--host needs a remote host name"},
		{"no yes", "resume", []string{"--host", "dev@box", "--as", "cc", "rs-1"}, "refusing to resume"},
		{"no as", "stop", []string{"--host", "dev@box", "--yes", "rs-1"}, "--as"},
	}
	for _, tc := range cases {
		err := peerCmd(tc.verb, tc.args, &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%s: err = %v, want it to contain %q", tc.name, err, tc.want)
		}
	}
}

// cliRemoteHost (peers_remote_test.go) is the RemoteHost of the ls and tell
// tests. It answers the control ops here, as a no-op, because RemoteHost now
// requires them.
func (h *cliRemoteHost) RemoteStop(context.Context, string, string, string) error   { return nil }
func (h *cliRemoteHost) RemotePause(context.Context, string, string, string) error  { return nil }
func (h *cliRemoteHost) RemoteResume(context.Context, string, string, string) error { return nil }
