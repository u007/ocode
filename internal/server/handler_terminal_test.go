//go:build !windows

package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/projects"
)

// requirePTY skips a test when the host cannot allocate a pseudo-terminal. The
// terminal bridge is entirely pty-backed, so a host that denies /dev/ptmx
// (notably a process already confined by ocode's own sandbox) turns every dial
// into an opaque handshake failure instead of an intentional skip.
func requirePTY(t *testing.T) {
	t.Helper()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Skipf("pty unavailable on this host: %v", err)
	}
	_ = ptmx.Close()
	_ = tty.Close()
}

// terminalTestServer returns an httptest server serving only the terminal ws
// endpoint, plus its ws:// URL. The direct handler is explicitly configured as
// loopback-safe so these tests exercise the pty bridge without a Server route.
func terminalTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)

	srv := httptest.NewServer(http.HandlerFunc(h.HandleTerminalWS))
	t.Cleanup(srv.Close)
	return srv, "ws" + strings.TrimPrefix(srv.URL, "http")
}

// terminalUpgradeRespHeader must echo back the ocode.bearer. subprotocol the
// client offered so the browser's WebSocket handshake completes (per spec,
// the client fails the connection if the server doesn't select one of the
// offered subprotocols).
func TestTerminalUpgradeRespHeaderEchoesMatchingSubprotocol(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/terminal/ws", nil)
	r.Header.Set("Sec-WebSocket-Protocol", "ocode.bearer.tok123")
	got := terminalUpgradeRespHeader(r)
	if got == nil {
		t.Fatal("expected a response header echoing the subprotocol")
	}
	if want := "ocode.bearer.tok123"; got.Get("Sec-WebSocket-Protocol") != want {
		t.Errorf("Sec-WebSocket-Protocol = %q, want %q", got.Get("Sec-WebSocket-Protocol"), want)
	}
}

func TestTerminalUpgradeRespHeaderNilWhenNoSubprotocolOffered(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/terminal/ws", nil)
	got := terminalUpgradeRespHeader(r)
	if got != nil {
		t.Errorf("expected nil response header when no Sec-WebSocket-Protocol was offered, got %v", got)
	}
}

func TestTerminalUpgradeRespHeaderNilWhenSubprotocolDoesNotMatchPrefix(t *testing.T) {
	r := httptest.NewRequest("GET", "/api/terminal/ws", nil)
	r.Header.Set("Sec-WebSocket-Protocol", "some-other-protocol")
	got := terminalUpgradeRespHeader(r)
	if got != nil {
		t.Errorf("expected nil response header for a non-ocode.bearer. subprotocol, got %v", got)
	}
}

func TestTerminalShellCommandUsesLoginMode(t *testing.T) {
	cmd := terminalShellCommand("/bin/zsh")
	want := []string{"/bin/zsh", "-l"}
	if len(cmd.Args) != len(want) {
		t.Fatalf("command args = %v, want %v", cmd.Args, want)
	}
	for i := range want {
		if cmd.Args[i] != want[i] {
			t.Fatalf("command args = %v, want %v", cmd.Args, want)
		}
	}
}

// project_path must be one of the server's registered roots — anything else
// would let a client spawn a shell in an arbitrary directory.
func TestTerminalWSRejectsUnregisteredProjectPath(t *testing.T) {
	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/terminal/ws?project_path=/somewhere/else", nil)
	h.HandleTerminalWS(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusForbidden)
	}
}

// A project_path matching a registered project root starts the shell in that
// directory instead of the server workdir.
func TestTerminalWSSpawnsShellInRequestedProject(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	requirePTY(t)
	otherRoot := t.TempDir()

	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)
	// Swap in a temp-backed store so the test never writes the user's real
	// projects.json.
	store, err := projects.NewStoreAt(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatalf("projects.NewStoreAt: %v", err)
	}
	if err := store.Add(otherRoot); err != nil {
		t.Fatalf("register project: %v", err)
	}
	h.projects = store

	srv := httptest.NewServer(http.HandlerFunc(h.HandleTerminalWS))
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "?project_path=" + url.QueryEscape(otherRoot)

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("pwd\n")); err != nil {
		t.Fatalf("command write failed: %v", err)
	}
	deadline := time.Now().Add(10 * time.Second)
	var seen strings.Builder
	// macOS tempdirs resolve through /private symlinks, so match on the
	// unique dir suffix rather than the full path. The typed line echo is
	// just "pwd", so a single occurrence is the shell's actual output.
	want := "/" + filepath.Base(otherRoot)
	for {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline failed: %v", err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read failed before seeing pwd output (got %q): %v", seen.String(), err)
		}
		seen.Write(data)
		if strings.Contains(seen.String(), want) {
			return
		}
	}
}

// A web terminal tab of a project bound to a config profile runs with that
// profile's git identity and SSH key. The tab is opened the way the web client
// opens it: project_path is the project root and cwd is a folder inside it, here
// a linked worktree, so the shell's Dir is the worktree and profileenv.Apply has
// to resolve the binding from there.
func TestTerminalWSAppliesBoundProfileIdentityInWorktree(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("OCODE_PROFILE", "")
	// git log on a tty starts a pager that swallows the next typed line.
	t.Setenv("GIT_PAGER", "cat")
	requirePTY(t)
	home := t.TempDir()
	setHomeTree(t, home)

	if err := config.SaveProfile("work", config.ProfileDelta{
		GitName:   "Ada Work",
		GitEmail:  "ada@work.example",
		GitSSHKey: "~/.ssh/id_work",
	}); err != nil {
		t.Fatalf("save profile: %v", err)
	}
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatalf("resolve data dir: %v", err)
	}
	// profileenv reads <GlobalDataDir>/projects.json directly, so the handler's
	// store must live at that path for the binding to be seen.
	store, err := projects.NewStoreAt(filepath.Join(dataDir, "projects.json"))
	if err != nil {
		t.Fatalf("projects.NewStoreAt: %v", err)
	}

	root := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git(root, "init", "-q")
	git(root, "-c", "user.name=Seed", "-c", "user.email=seed@example.com", "commit", "-q", "--allow-empty", "-m", "root")
	worktree := filepath.Join(root, ".worktrees", "feat")
	git(root, "worktree", "add", "-q", "-b", "feat", worktree)

	if err := store.Add(root); err != nil {
		t.Fatalf("register project: %v", err)
	}
	projectPath := store.List()[0].Path
	if err := store.SetProfileRef(projects.ProjectRef{Path: projectPath}, "work"); err != nil {
		t.Fatalf("bind profile: %v", err)
	}

	h, _, wsURL := terminalTestHandler(t)
	h.projects = store
	conn, _ := dialTerminalWithQuery(t, wsURL, "term-profile-worktree",
		"project_path="+url.QueryEscape(projectPath)+"&cwd="+url.QueryEscape(worktree))

	for _, line := range []string{
		"git commit -q --allow-empty -m profile-check",
		"git log -1 --format=%an/%ae/%cn/%ce",
		`printf 'SSHCMD=%s\n' "$GIT_SSH_COMMAND"`,
		`printf 'PWD=%s\n' "$(pwd -P)"`,
	} {
		if err := conn.WriteMessage(websocket.BinaryMessage, []byte(line+"\n")); err != nil {
			t.Fatalf("write %q: %v", line, err)
		}
	}
	realWorktree, err := filepath.EvalSymlinks(worktree)
	if err != nil {
		t.Fatalf("resolve worktree: %v", err)
	}
	wants := []string{
		"PWD=" + realWorktree + "\r\n",
		"Ada Work/ada@work.example/Ada Work/ada@work.example\r\n",
		"SSHCMD=ssh -i '" + filepath.Join(home, ".ssh", "id_work") + "' -o IdentitiesOnly=yes\r\n",
	}
	allSeen := func(got string) bool {
		for _, w := range wants {
			if !strings.Contains(got, w) {
				return false
			}
		}
		return true
	}
	deadline := time.Now().Add(20 * time.Second)
	var seen strings.Builder
	for !allSeen(seen.String()) {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline failed: %v", err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read failed before seeing all markers (got %q): %v", seen.String(), err)
		}
		seen.Write(data)
	}
}

func TestTerminalWSReadLimit(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	requirePTY(t)
	_, wsURL := terminalTestServer(t)
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	defer conn.Close()
	if err := conn.WriteMessage(websocket.TextMessage, []byte(strings.Repeat("x", terminalMaxMessageSize+1))); err != nil {
		t.Fatalf("write oversized frame: %v", err)
	}
	conn.SetReadDeadline(time.Now().Add(2 * time.Second))
	// The first frame is always the attach control message; the oversized
	// client frame must then close the socket.
	if _, _, err := conn.ReadMessage(); err != nil {
		t.Fatalf("expected attach frame before close: %v", err)
	}
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatal("expected oversized websocket frame to close the terminal")
	}
}

// The pty bridge must refuse cross-origin upgrades (CSWSH): a page on another
// site must not be able to drive a shell from a logged-in user's browser.
func TestTerminalWSRejectsCrossOrigin(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	_, wsURL := terminalTestServer(t)

	hdr := http.Header{}
	hdr.Set("Origin", "http://evil.example.com")
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err == nil {
		conn.Close()
		t.Fatal("expected dial to fail for a cross-origin request")
	}
	if resp == nil {
		t.Fatalf("expected an HTTP response, got dial error: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusForbidden)
	}
}

// A cross-origin upgrade must be refused before any pty is spawned. The
// upgrader's own CheckOrigin would refuse it too, but only after the shell had
// already leaked; driving the handler with a plain (non-upgrade) request pins
// the earlier gate without needing a working pty.
func TestTerminalWSCrossOriginRefusedBeforeSpawn(t *testing.T) {
	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)

	r := httptest.NewRequest(http.MethodGet, "/api/terminal/ws", nil)
	r.Header.Set("Origin", "http://evil.example.com")
	w := httptest.NewRecorder()
	h.HandleTerminalWS(w, r)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want %d (cross-origin must be refused before spawn)", w.Code, http.StatusForbidden)
	}
}

// A same-origin Origin header (what the SPA actually sends) is accepted.
func TestTerminalWSAcceptsSameOrigin(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	requirePTY(t)
	srv, wsURL := terminalTestServer(t)

	hdr := http.Header{}
	hdr.Set("Origin", srv.URL)
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, hdr)
	if err != nil {
		t.Fatalf("same-origin dial failed: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	conn.Close()
}

func TestTerminalWSEchoesShellOutput(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	requirePTY(t)
	_, wsURL := terminalTestServer(t)

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if resp != nil {
		defer resp.Body.Close()
	}
	defer conn.Close()

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":80,"rows":24}`)); err != nil {
		t.Fatalf("resize write failed: %v", err)
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("echo ocode-terminal-ok\n")); err != nil {
		t.Fatalf("command write failed: %v", err)
	}

	// Hard deadline so a broken bridge is a test failure, not a hang. The pty
	// echoes the typed line back too, so scan frames until the command's
	// output appears on a line of its own.
	deadline := time.Now().Add(10 * time.Second)
	var seen strings.Builder
	for {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline failed: %v", err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read failed before seeing command output (got %q): %v", seen.String(), err)
		}
		seen.Write(data)
		if strings.Count(seen.String(), "ocode-terminal-ok") >= 2 {
			// First occurrence is the pty echo of the typed line, second is
			// the shell's actual output.
			return
		}
	}
}

// Closing the client connection must tear down the pty and return the handler
// promptly rather than leaving the read loop blocked forever.
func TestTerminalWSClientCloseDoesNotHang(t *testing.T) {
	t.Setenv("SHELL", "/bin/sh")
	requirePTY(t)
	srv, wsURL := terminalTestServer(t)

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	if err := conn.Close(); err != nil {
		t.Fatalf("close failed: %v", err)
	}

	// srv.Close() blocks until all outstanding handlers return.
	done := make(chan struct{})
	go func() {
		srv.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("handler did not return after client closed the connection")
	}
}

// A host that is not registered together with the path is rejected: the
// projects store, not the query string, decides which remotes a shell may
// be opened on.
func TestTerminalWSRejectsUnregisteredRemoteHost(t *testing.T) {
	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)
	store, err := projects.NewStoreAt(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatalf("projects.NewStoreAt: %v", err)
	}
	if err := store.AddRemote("dev@box", "/srv/app"); err != nil {
		t.Fatalf("register remote project: %v", err)
	}
	h.projects = store

	for _, q := range []string{
		"host=other@box&project_path=/srv/app", // wrong host
		"host=dev@box&project_path=/srv/other", // wrong path
		"host=dev@box",                         // no path
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/api/terminal/ws?"+q, nil)
		h.HandleTerminalWS(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, want %d", q, w.Code, http.StatusForbidden)
		}
	}
}

// A registered remote project gets an ssh-backed shell rather than a local
// one: the pty runs `ssh -t <host> ...`, so an unresolvable host surfaces
// ssh's own error in the terminal output instead of a local prompt.
func TestTerminalWSSpawnsSSHShellForRemoteProject(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("ssh not installed")
	}
	requirePTY(t)
	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)
	store, err := projects.NewStoreAt(filepath.Join(t.TempDir(), "projects.json"))
	if err != nil {
		t.Fatalf("projects.NewStoreAt: %v", err)
	}
	const host = "dev@ocode-terminal-test.invalid"
	if err := store.AddRemote(host, "~/app"); err != nil {
		t.Fatalf("register remote project: %v", err)
	}
	h.projects = store

	srv := httptest.NewServer(http.HandlerFunc(h.HandleTerminalWS))
	t.Cleanup(srv.Close)
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") +
		"?terminal_id=t1&host=" + url.QueryEscape(host) + "&project_path=" + url.QueryEscape("~/app")

	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial failed: %v", err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	defer conn.Close()

	deadline := time.Now().Add(15 * time.Second)
	var seen strings.Builder
	for {
		if err := conn.SetReadDeadline(deadline); err != nil {
			t.Fatalf("SetReadDeadline failed: %v", err)
		}
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Fatalf("read failed before seeing ssh output (got %q): %v", seen.String(), err)
		}
		seen.Write(data)
		if strings.Contains(strings.ToLower(seen.String()), "resolve hostname") {
			break
		}
	}
	// The session is keyed to the remote identity, never the bare path, so
	// a same-path local project can never reattach to it.
	sess := h.terminalSessions.lookup("t1")
	if sess == nil {
		t.Fatal("session t1 not published")
	}
	if sess.project != host+":~/app" {
		t.Fatalf("session project = %q, want %q", sess.project, host+":~/app")
	}
}

// A socket that arrives while another socket holds the create reservation must
// not hang the websocket handshake forever if that reservation is never
// published (the deferred abandon safety net covers in-handler leaks, but a
// reservation can also be observed after an owner died with the process still
// serving). The waiter is bounded and answers a retryable 503.
func TestTerminalWSWaiterTimesOutOnLeakedReservation(t *testing.T) {
	orig := terminalCreateWaitTimeout
	terminalCreateWaitTimeout = 50 * time.Millisecond
	t.Cleanup(func() { terminalCreateWaitTimeout = orig })

	h := NewHandler()
	h.workDir = t.TempDir()
	h.SetTerminalAccessPolicy(false, true)

	const id = "term-leaked-reservation"
	// Simulate an owner that reserved and vanished without publishing.
	if _, created, _ := h.terminalSessions.reserveForProject(id, h.workDir); !created {
		t.Fatal("failed to seed a leaked reservation")
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/api/terminal/ws?terminal_id="+id+"&project_path="+url.QueryEscape(h.workDir), nil)
	done := make(chan struct{})
	go func() {
		h.HandleTerminalWS(w, r)
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("HandleTerminalWS hung on a leaked reservation instead of timing out")
	}
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusServiceUnavailable)
	}
}
