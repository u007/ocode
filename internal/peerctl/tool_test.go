package peerctl

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// toolHost is a fakeHost that also serves OpTool. It records each call and
// answers with a fixed reply.
type toolHost struct {
	fakeHost
	reply string
	err   error
	mu2   sync.Mutex
	tools []string
}

func (h *toolHost) CallTool(_ context.Context, from, tool string, args json.RawMessage) (string, error) {
	h.mu2.Lock()
	h.tools = append(h.tools, from+" "+tool+" "+string(args))
	h.mu2.Unlock()
	if h.err != nil {
		return "", h.err
	}
	return h.reply, nil
}

func (h *toolHost) toolCalls() []string {
	h.mu2.Lock()
	defer h.mu2.Unlock()
	return append([]string(nil), h.tools...)
}

// TestDispatchTool pins how an OpTool request is routed. The session lookup is
// skipped, so a session that is not live still reaches the tool host, and
// only the first ToolHost answers.
func TestDispatchTool(t *testing.T) {
	ctx := context.Background()
	req := func(from, tool string) Request {
		return Request{Op: OpTool, From: from, Tool: tool, ToolArgs: json.RawMessage(`{"x":1}`)}
	}
	plain := &fakeHost{}
	first := &toolHost{reply: "first"}
	second := &toolHost{reply: "second"}

	cases := []struct {
		name    string
		hosts   []Host
		req     Request
		want    string
		wantErr string
		noTool  bool
	}{
		{name: "no tool host", hosts: []Host{plain}, req: req("cc", "session_read"), noTool: true},
		{name: "first tool host answers", hosts: []Host{plain, first, second}, req: req("cc", "session_read"), want: "first"},
		{name: "missing tool name", hosts: []Host{first}, req: req("cc", ""), wantErr: "tool is required"},
		{name: "invalid from stays validated", hosts: []Host{first}, req: req("bad name", "session_read"), wantErr: "invalid from"},
		{name: "tool error is final, not no-tool-host", hosts: []Host{&toolHost{err: errors.New("not allowed")}}, req: req("cc", "stop"), wantErr: "not allowed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp := dispatch(ctx, c.hosts, c.req)
			if c.noTool {
				if resp.Error != NoToolHostError || !IsNoToolHost(errors.New(resp.Error)) {
					t.Fatalf("resp = %+v, want the no-tool-host reply", resp)
				}
				return
			}
			if c.wantErr != "" {
				if resp.Error == "" || !strings.Contains(resp.Error, c.wantErr) || IsNoToolHost(errors.New(resp.Error)) {
					t.Fatalf("resp = %+v, want error containing %q", resp, c.wantErr)
				}
				return
			}
			if resp.Error != "" || resp.Result != c.want {
				t.Fatalf("resp = %+v, want result %q", resp, c.want)
			}
		})
	}
	if got := second.toolCalls(); len(got) != 0 {
		t.Fatalf("second tool host was called: %v", got)
	}
}

// TestToolRoundTripOverSocket sends OpTool over the real socket. The session id
// is absent, the error from a tool host is returned as text, and a socket with
// no tool host reports the matchable no-tool-host error.
func TestToolRoundTripOverSocket(t *testing.T) {
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })
	ctx := context.Background()

	host := &toolHost{reply: `{"sessions":[]}`}
	unregister, err := Register(host)
	if err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(dir, strconv.Itoa(os.Getpid())+".sock")

	resp, err := Call(ctx, sock, Request{Op: OpTool, From: "cc", Tool: "session_search", ToolArgs: json.RawMessage(`{"query":"x"}`)})
	if err != nil || resp.Result != `{"sessions":[]}` {
		t.Fatalf("tool call = %+v, %v", resp, err)
	}
	if got := host.toolCalls(); len(got) != 1 || got[0] != `cc session_search {"query":"x"}` {
		t.Fatalf("host saw %v", got)
	}
	unregister()

	plain := &fakeHost{}
	unregister, err = Register(plain)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()
	_, err = Call(ctx, sock, Request{Op: OpTool, From: "cc", Tool: "session_search"})
	if !IsNoToolHost(err) {
		t.Fatalf("socket without a tool host: err = %v, want the no-tool-host error", err)
	}
}
