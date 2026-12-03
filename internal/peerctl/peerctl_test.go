package peerctl

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/browsertabs"
)

func mustWrite(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// layout builds, without spawning git, the files git writes for a main
// checkout, a linked worktree and a submodule.
func layout(t *testing.T) (main, wt, sub, common string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main = filepath.Join(root, "repo")
	common = filepath.Join(main, ".git")
	mustWrite(t, filepath.Join(common, "HEAD"), "ref: refs/heads/main\n")
	// Linked worktree: .git file -> .git/worktrees/wt, which holds commondir.
	wt = filepath.Join(main, ".worktrees", "wt")
	wtGit := filepath.Join(common, "worktrees", "wt")
	mustWrite(t, filepath.Join(wt, ".git"), "gitdir: "+wtGit+"\n")
	mustWrite(t, filepath.Join(wtGit, "commondir"), "../..\n")
	// Submodule: relative gitdir, no commondir.
	sub = filepath.Join(main, "vendor", "lib")
	mustWrite(t, filepath.Join(sub, ".git"), "gitdir: ../../.git/modules/lib\n")
	mustWrite(t, filepath.Join(common, "modules", "lib", "HEAD"), "ref: refs/heads/main\n")
	return main, wt, sub, common
}

func TestCommonDir(t *testing.T) {
	main, wt, sub, common := layout(t)
	nested := filepath.Join(wt, "a", "b")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		main:   common,
		wt:     common,
		nested: common,
		sub:    filepath.Join(common, "modules", "lib"),
	}
	for dir, want := range cases {
		got, err := CommonDir(dir)
		if err != nil {
			t.Fatalf("CommonDir(%s): %v", dir, err)
		}
		if got != want {
			t.Errorf("CommonDir(%s) = %s, want %s", dir, got, want)
		}
	}
}

func TestProjectKeyWorktreeMatchesMain(t *testing.T) {
	main, wt, _, _ := layout(t)
	a, err := ProjectKey(main)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ProjectKey(wt)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("worktree key %s != main key %s", b, a)
	}
}

func TestProjectKeyNoRepoIsDir(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := CommonDir(dir); !errors.Is(err, ErrNoRepo) {
		t.Fatalf("CommonDir: want ErrNoRepo, got %v", err)
	}
	got, err := ProjectKey(dir)
	if err != nil || got != dir {
		t.Fatalf("ProjectKey = %q, %v; want %q", got, err, dir)
	}
}

func TestValidateFromAndMarker(t *testing.T) {
	for _, bad := range []string{"", "a b", "x]", "a\nb", strings.Repeat("a", 41)} {
		if ValidateFrom(bad) == nil {
			t.Errorf("ValidateFrom(%q) accepted", bad)
		}
	}
	if err := ValidateFrom("claude-code"); err != nil {
		t.Fatal(err)
	}
	if got := ExternalMessage("cc", "hi"); got != "[external-agent:cc]\nhi" {
		t.Fatalf("marker = %q", got)
	}
}

type fakeHost struct {
	mu     sync.Mutex
	calls  []string
	ids    []string // sessions listed; nil means ses_a and ses_b
	busy   int      // Info reports TurnActive for this many more calls
	queued string
}

func (f *fakeHost) record(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeHost) Sessions() ([]SessionInfo, error) {
	ids := f.ids
	if ids == nil {
		ids = []string{"ses_b", "ses_a"}
	}
	out := make([]SessionInfo, len(ids))
	for i, id := range ids {
		out[i] = SessionInfo{ID: id}
	}
	return out, nil
}

func (f *fakeHost) Info(id string) (SessionInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	active := f.busy > 0
	if active {
		f.busy--
	}
	return SessionInfo{ID: id, TurnActive: active}, nil
}

func (f *fakeHost) Ask(ctx context.Context, id, from, q string) (string, error) {
	return "answer to " + q + " from " + from, nil
}

func (f *fakeHost) Queue(id, from, text string) error {
	f.mu.Lock()
	f.queued = text
	f.mu.Unlock()
	f.record("queue " + from)
	return nil
}
func (f *fakeHost) Stop(id, from string) error   { f.record("stop " + from); return nil }
func (f *fakeHost) Pause(id, from string) error  { f.record("pause " + from); return nil }
func (f *fakeHost) Resume(id, from string) error { f.record("resume " + from); return nil }
func (f *fakeHost) Browser(ctx context.Context, id string, call BrowserCall) (string, error) {
	f.record("browser " + call.Action + " " + call.Tab)
	return "ok " + call.Action, nil
}

// shortDir returns a temp dir short enough for a Unix socket path (macOS
// limits it to 104 bytes; t.TempDir can exceed that).
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "pc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func serveFake(t *testing.T) (*fakeHost, string) {
	t.Helper()
	dir := shortDir(t)
	SetDirForTest(dir)
	t.Cleanup(func() { SetDirForTest("") })
	h := &fakeHost{}
	unregister, err := Register(h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)
	return h, filepath.Join(dir, strconv.Itoa(os.Getpid())+".sock")
}

func TestRoundTrip(t *testing.T) {
	h, sock := serveFake(t)
	ctx := context.Background()

	fi, err := os.Stat(sock)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("socket mode %v, want 0600", fi.Mode().Perm())
	}

	resp, err := Call(ctx, sock, Request{Op: OpList})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Sessions) != 2 || resp.Sessions[0].ID != "ses_a" {
		t.Fatalf("list not sorted: %+v", resp.Sessions)
	}

	resp, err = Call(ctx, sock, Request{Op: OpAsk, SessionID: "ses_a", From: "cc", Content: "why?"})
	if err != nil || resp.Answer != "answer to why? from cc" {
		t.Fatalf("ask = %+v, %v", resp, err)
	}

	if _, err := Call(ctx, sock, Request{Op: OpQueue, SessionID: "ses_a", From: "cc", Content: "do x"}); err != nil {
		t.Fatal(err)
	}
	if h.queued != "[external-agent:cc]\ndo x" {
		t.Fatalf("queued %q", h.queued)
	}
	for _, op := range []string{OpStop, OpPause, OpResume} {
		if _, err := Call(ctx, sock, Request{Op: op, SessionID: "ses_a", From: "cc"}); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
	}
	want := []string{"queue cc", "stop cc", "pause cc", "resume cc"}
	if strings.Join(h.calls, ",") != strings.Join(want, ",") {
		t.Fatalf("calls %v, want %v", h.calls, want)
	}

	if _, err := Call(ctx, sock, Request{Op: OpStop, SessionID: "ses_a", From: "bad name"}); err == nil {
		t.Fatal("stop with invalid from accepted")
	}
	if _, err := Call(ctx, sock, Request{Op: OpInfo, SessionID: "nope"}); err == nil {
		t.Fatal("info on unknown session succeeded")
	}
}

func TestTwoHostsOneSocket(t *testing.T) {
	first, sock := serveFake(t)
	first.ids = []string{"ses_tui"}
	second := &fakeHost{ids: []string{"ses_srv"}}
	unregister, err := Register(second)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	resp, err := Call(ctx, sock, Request{Op: OpList})
	if err != nil || len(resp.Sessions) != 2 || resp.Sessions[0].ID != "ses_srv" {
		t.Fatalf("list = %+v, %v", resp.Sessions, err)
	}
	if _, err := Call(ctx, sock, Request{Op: OpStop, SessionID: "ses_srv", From: "cc"}); err != nil {
		t.Fatal(err)
	}
	if len(first.calls) != 0 || len(second.calls) != 1 {
		t.Fatalf("stop routed wrong: first %v second %v", first.calls, second.calls)
	}
	unregister()
	// The first host keeps the socket alive.
	if _, err := Call(ctx, sock, Request{Op: OpList}); err != nil {
		t.Fatalf("socket closed after one of two hosts left: %v", err)
	}
}

func TestWaitReturnsWhenIdle(t *testing.T) {
	h, sock := serveFake(t)
	h.busy = 2
	start := time.Now()
	resp, err := Call(context.Background(), sock, Request{Op: OpWait, SessionID: "ses_a", TimeoutSec: 10})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Session.TurnActive {
		t.Fatal("wait returned an active session")
	}
	if time.Since(start) < waitPoll {
		t.Fatal("wait returned before the session went idle")
	}
}

func TestWaitTimesOut(t *testing.T) {
	h, sock := serveFake(t)
	h.busy = 1 << 30
	_, err := Call(context.Background(), sock, Request{Op: OpWait, SessionID: "ses_a", TimeoutSec: 1})
	if err == nil || !strings.Contains(err.Error(), "still busy") {
		t.Fatalf("want timeout error, got %v", err)
	}
}

func TestDiscoverPrunesDeadSocketAndResolves(t *testing.T) {
	_, live := serveFake(t)
	dir := filepath.Dir(live)
	// A dead socket: bind, then close without removing the file.
	dead := filepath.Join(dir, "999999.sock")
	ln, err := net.Listen("unix", dead)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()

	peers, err := Discover(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(peers) != 1 || peers[0].Socket != live {
		t.Fatalf("peers = %+v", peers)
	}
	if _, err := os.Stat(dead); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dead socket not removed: %v", err)
	}

	sock, s, err := Resolve(context.Background(), "ses_a")
	if err != nil || sock != live || s.ID != "ses_a" {
		t.Fatalf("Resolve exact = %s %+v %v", sock, s, err)
	}
	if _, _, err := Resolve(context.Background(), "ses_"); err == nil || !strings.Contains(err.Error(), "matches 2") {
		t.Fatalf("ambiguous prefix: %v", err)
	}
	if _, _, err := Resolve(context.Background(), "zzz"); err == nil {
		t.Fatal("missing prefix resolved")
	}
}

func TestBrowserTabJSONNames(t *testing.T) {
	s := SessionInfo{ID: "ses_a", Browser: []BrowserTab{{ID: "t1", Title: "Docs", URL: "https://a.dev/", Active: true}}}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"browser":[{"id":"t1","title":"Docs","url":"https://a.dev/","active":true}]`) {
		t.Fatalf("browser json = %s", b)
	}
	s = SessionInfo{ID: "ses_a", BrowserNote: BrowserUnavailable("why")}
	b, err = json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"browser_note":"browser_unavailable: why"`) {
		t.Fatalf("browser_note json = %s", b)
	}
	b, err = json.Marshal(SessionInfo{ID: "ses_a"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "browser") {
		t.Fatalf("empty browser fields serialized: %s", b)
	}
}

func TestStripTabsMapsURLActiveAndManualTitle(t *testing.T) {
	pb := browsertabs.ProjectBrowsers{
		Tabs: []browsertabs.Tab{
			{ID: "t1", Title: "Docs"},
			{ID: "t2", Title: "Page", ManualTitle: "Mine"},
		},
		ActiveID: "t2",
		Surfaces: map[string]browsertabs.Surface{
			"t1": {URL: "https://a.dev/"},
			"t2": {URL: "https://b.dev/x"},
		},
	}
	tabs, note := StripTabs(pb)
	if note != "" {
		t.Fatalf("note = %q, want empty", note)
	}
	want := []BrowserTab{
		{ID: "t1", Title: "Docs", URL: "https://a.dev/", Active: false},
		{ID: "t2", Title: "Mine", URL: "https://b.dev/x", Active: true},
	}
	if len(tabs) != len(want) {
		t.Fatalf("tabs = %+v", tabs)
	}
	for i := range want {
		if tabs[i] != want[i] {
			t.Fatalf("tab %d = %+v, want %+v", i, tabs[i], want[i])
		}
	}
}

func TestStripTabsEmptyStripIsNoted(t *testing.T) {
	tabs, note := StripTabs(browsertabs.ProjectBrowsers{})
	if len(tabs) != 0 || !strings.HasPrefix(note, "no_tabs:") {
		t.Fatalf("tabs = %+v, note = %q", tabs, note)
	}
}

// noteHost reports a browser_note instead of tabs, as a host does when its
// strip cannot be read.
type noteHost struct{ *fakeHost }

func (noteHost) Sessions() ([]SessionInfo, error) { return []SessionInfo{{ID: "ses_n"}}, nil }

func (noteHost) Info(id string) (SessionInfo, error) {
	return SessionInfo{ID: id, BrowserNote: BrowserUnavailable("browser tab store not available")}, nil
}

func TestBrowserNoteReachesInfoCaller(t *testing.T) {
	_, sock := serveFake(t)
	unregister, err := Register(noteHost{&fakeHost{}})
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	resp, err := Call(context.Background(), sock, Request{Op: OpInfo, SessionID: "ses_n"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Session == nil || resp.Session.BrowserNote != "browser_unavailable: browser tab store not available" || len(resp.Session.Browser) != 0 {
		t.Fatalf("info = %+v", resp.Session)
	}
}
