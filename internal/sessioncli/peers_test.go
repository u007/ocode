package sessioncli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/peerctl"
)

type cliFakeHost struct {
	sessions []peerctl.SessionInfo
	queued   []string
}

func (h *cliFakeHost) Sessions() ([]peerctl.SessionInfo, error) { return h.sessions, nil }
func (h *cliFakeHost) Info(id string) (peerctl.SessionInfo, error) {
	for _, s := range h.sessions {
		if s.ID == id {
			return s, nil
		}
	}
	return peerctl.SessionInfo{}, errors.New("no such session")
}
func (h *cliFakeHost) Ask(_ context.Context, id, from, q string) (string, error) {
	return from + " asked " + id + ": " + q, nil
}
func (h *cliFakeHost) Queue(id, from, text string) error {
	h.queued = append(h.queued, id+"|"+text)
	return nil
}
func (h *cliFakeHost) Stop(id, from string) error   { return nil }
func (h *cliFakeHost) Pause(id, from string) error  { return nil }
func (h *cliFakeHost) Resume(id, from string) error { return nil }
func (h *cliFakeHost) Browser(_ context.Context, id string, call peerctl.BrowserCall) (string, error) {
	return call.Action + " " + call.Tab + " from " + call.Peer, nil
}

// repoWithWorktree lays out a main checkout and one linked worktree without
// spawning git.
func repoWithWorktree(t *testing.T) (main, wt, other string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write := func(p, body string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	main = filepath.Join(root, "repo")
	write(filepath.Join(main, ".git", "HEAD"), "ref: refs/heads/main\n")
	wt = filepath.Join(root, "repo-wt")
	write(filepath.Join(wt, ".git"), "gitdir: "+filepath.Join(main, ".git", "worktrees", "wt")+"\n")
	write(filepath.Join(main, ".git", "worktrees", "wt", "commondir"), "../..\n")
	other = filepath.Join(root, "other")
	write(filepath.Join(other, ".git", "HEAD"), "ref: refs/heads/main\n")
	return main, wt, other
}

func setupPeers(t *testing.T) (*cliFakeHost, string, string) {
	t.Helper()
	main, wt, other := repoWithWorktree(t)
	key := func(d string) string {
		k, err := peerctl.ProjectKey(d)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	sockDir, err := os.MkdirTemp("", "pc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	peerctl.SetDirForTest(sockDir)
	t.Cleanup(func() { peerctl.SetDirForTest("") })
	h := &cliFakeHost{sessions: []peerctl.SessionInfo{
		{ID: "ses_main1", CWD: main, Project: key(main), Kind: "tui"},
		{ID: "ses_wt22", CWD: wt, Project: key(wt), Kind: "serve", TurnActive: true},
		{ID: "ses_other", CWD: other, Project: key(other), Kind: "tui"},
	}}
	unregister, err := peerctl.Register(h)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unregister)
	return h, main, wt
}

func TestLsFiltersToProjectIncludingWorktrees(t *testing.T) {
	_, main, wt := setupPeers(t)
	for _, dir := range []string{main, wt} {
		var out bytes.Buffer
		if err := peerCmd("ls", []string{"--json", "--dir", dir}, &out); err != nil {
			t.Fatal(err)
		}
		var ss []peerctl.SessionInfo
		if err := json.Unmarshal(out.Bytes(), &ss); err != nil {
			t.Fatal(err)
		}
		if len(ss) != 2 || ss[0].ID != "ses_main1" || ss[1].ID != "ses_wt22" {
			t.Fatalf("ls --dir %s = %+v", dir, ss)
		}
	}
	var out bytes.Buffer
	if err := peerCmd("ls", []string{"--all"}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "\n") != 3 || !strings.Contains(out.String(), "ses_wt22  running  serve") {
		t.Fatalf("ls --all = %q", out.String())
	}
}

func TestLsEmptyPrintsNothing(t *testing.T) {
	setupPeers(t)
	var out bytes.Buffer
	if err := peerCmd("ls", []string{"--dir", t.TempDir()}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("ls with no match printed %q", out.String())
	}
}

func TestTellNeedsYesAndAsThenQueuesMarked(t *testing.T) {
	h, _, _ := setupPeers(t)
	var out bytes.Buffer
	if err := peerCmd("tell", []string{"--as", "cc", "ses_wt", "hi"}, &out); err == nil {
		t.Fatal("tell without --yes succeeded")
	}
	if err := peerCmd("tell", []string{"--yes", "ses_wt", "hi"}, &out); err == nil {
		t.Fatal("tell without --as succeeded")
	}
	if err := peerCmd("tell", []string{"--as", "cc", "--yes", "ses_wt", "run", "tests"}, &out); err != nil {
		t.Fatal(err)
	}
	if len(h.queued) != 1 || h.queued[0] != "ses_wt22|[external-agent:cc]\nrun tests" {
		t.Fatalf("queued = %v", h.queued)
	}
}

func TestAskPrintsAnswer(t *testing.T) {
	setupPeers(t)
	var out bytes.Buffer
	if err := peerCmd("ask", []string{"--as", "cc", "ses_main", "what", "changed?"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "cc asked ses_main1: what changed?\n" {
		t.Fatalf("ask output = %q", out.String())
	}
}

func TestAmbiguousPrefixRefused(t *testing.T) {
	setupPeers(t)
	if err := peerCmd("info", []string{"ses_"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "matches 3") {
		t.Fatalf("err = %v", err)
	}
}

// TestLsMarksOwnSessionFromEnv: a bash command run by ocode session ses_wt22
// sees OCODE_SESSION_ID=ses_wt22; its own line gets the "(you)" suffix and no
// other line does.
func TestLsMarksOwnSessionFromEnv(t *testing.T) {
	setupPeers(t)
	t.Setenv("OCODE_SESSION_ID", "ses_wt22")
	var out bytes.Buffer
	if err := peerCmd("ls", []string{"--all"}, &out); err != nil {
		t.Fatal(err)
	}
	var marked []string
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.HasSuffix(line, "  (you)") {
			marked = append(marked, line)
		}
	}
	if len(marked) != 1 || !strings.HasPrefix(marked[0], "ses_wt22  ") {
		t.Fatalf("marked lines = %q, want exactly the ses_wt22 line; full output:\n%s", marked, out.String())
	}
}

// TestLsJSONUnchangedByOwnSessionEnv: --json keeps the same shape and keeps
// the caller's own entry; the env var adds no field and no text.
func TestLsJSONUnchangedByOwnSessionEnv(t *testing.T) {
	_, main, _ := setupPeers(t)
	t.Setenv("OCODE_SESSION_ID", "ses_main1")
	var out bytes.Buffer
	if err := peerCmd("ls", []string{"--json", "--dir", main}, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "(you)") {
		t.Fatalf("json output carries the text marker: %s", out.String())
	}
	var raw []map[string]any
	if err := json.Unmarshal(out.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw) != 2 || raw[0]["id"] != "ses_main1" {
		t.Fatalf("json entries = %v, want ses_main1 kept", raw)
	}
	for k := range raw[0] {
		switch k {
		case "id", "title", "cwd", "project", "kind", "pid", "model", "turn_active", "paused", "paused_by", "pending_ask":
		default:
			t.Fatalf("unexpected json key %q added", k)
		}
	}
}

// TestFormatSessionLineMarkOnlyMatchingID: the suffix follows the id match
// exactly, and an unset or empty OCODE_SESSION_ID marks nothing.
func TestFormatSessionLineMarkOnlyMatchingID(t *testing.T) {
	s := peerctl.SessionInfo{ID: "ses_abc", Kind: "tui", CWD: "/p"}

	t.Setenv("OCODE_SESSION_ID", "ses_abc")
	if got := formatSessionLine(s); !strings.HasSuffix(got, "  (you)") {
		t.Fatalf("matching id: %q lacks (you)", got)
	}
	other := s
	other.ID = "ses_abcd"
	if got := formatSessionLine(other); strings.Contains(got, "(you)") {
		t.Fatalf("non-matching id marked: %q", got)
	}

	t.Setenv("OCODE_SESSION_ID", "")
	if got := formatSessionLine(s); strings.Contains(got, "(you)") {
		t.Fatalf("empty env marked a session: %q", got)
	}
}
