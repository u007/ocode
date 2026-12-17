package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/auth"
	"github.com/u007/ocode/internal/session"
)

// cwdFixture is a handler whose project store holds one saved project root,
// with an existing subfolder "sub" inside it.
type cwdFixture struct {
	h    *Handler
	proj string
	sub  string
}

func newCwdFixture(t *testing.T) cwdFixture {
	t.Helper()
	h := NewHandler()
	proj := t.TempDir()
	h.projects = newTestProjectStore(t, proj)
	h.SetWorkDir(proj)
	session.SetWorkDir(proj)
	t.Cleanup(func() { session.SetWorkDir("") })
	sub := filepath.Join(proj, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	return cwdFixture{h: h, proj: proj, sub: sub}
}

// saveChat registers and saves a chat under the fixture project. model is
// stored as the chat's own model override; md adds further metadata keys.
func (f cwdFixture) saveChat(t *testing.T, model string, md map[string]any) string {
	t.Helper()
	sid := session.NewSessionID()
	f.h.sessions.Register(sid, f.proj)
	meta := map[string]any{"model": model}
	for k, v := range md {
		meta[k] = v
	}
	if err := f.h.saveSession(sid, "", nil, meta); err != nil {
		t.Fatalf("save chat: %v", err)
	}
	return sid
}

func (f cwdFixture) storedCwd(t *testing.T, sid string) string {
	t.Helper()
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatalf("read metadata: %v", err)
	}
	v, _ := md[activeCwdMetadataKey].(string)
	return v
}

// buildTestModel is a provider-qualified model whose client builds from a
// stored API key, so buildAgentSession can run without a network.
const buildTestModel = "opencode-go/deepseek-v4-flash"

func setBuildTestCredential(t *testing.T) {
	t.Helper()
	prev, hadPrev := auth.Get("opencode-go")
	t.Cleanup(func() {
		if hadPrev {
			_ = auth.Set("opencode-go", prev)
		} else {
			_ = auth.Remove("opencode-go")
		}
	})
	if err := auth.Set("opencode-go", auth.Credential{Kind: auth.KindAPIKey, Key: "cwd-test-key"}); err != nil {
		t.Fatalf("set credential: %v", err)
	}
}

func postChatRequest(t *testing.T, h *Handler, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.HandleChat(rec, httptest.NewRequest("POST", "/api/chat", bytes.NewReader(raw)))
	return rec
}

func putCwdRequest(t *testing.T, h *Handler, sid, path string) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(map[string]string{"path": path})
	rec := httptest.NewRecorder()
	h.HandleSetSessionCwd(rec, httptest.NewRequest("PUT", "/api/sessions/"+sid+"/cwd", bytes.NewReader(raw)), sid)
	return rec
}

// TestHandleChatActiveCwdPersistsAndRestores: a chat created with active_cwd
// keeps the folder in the entry and in metadata, and a restart (a fresh
// handler with no registry entry and no agent) restores the same folder.
func TestHandleChatActiveCwdPersistsAndRestores(t *testing.T) {
	f := newCwdFixture(t)
	rec := postChatRequest(t, f.h, map[string]any{
		"content": "hello", "model": "openai/gpt-test", "project_path": f.proj,
		"active_cwd": f.sub, "async": true,
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("chat status %d, want 202 (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.SessionID == "" {
		t.Fatalf("decode chat response: %v (%s)", err, rec.Body.String())
	}
	sid := resp.SessionID

	if e := f.h.sessions.Lookup(sid); e == nil || e.ActiveCwd != f.sub || e.ProjectRoot != f.proj {
		t.Fatalf("entry = %+v, want project %q and active cwd %q", e, f.proj, f.sub)
	}
	if got := f.storedCwd(t, sid); got != f.sub {
		t.Fatalf("stored active_cwd = %q, want %q", got, f.sub)
	}

	// Restart: a fresh handler knows nothing but the disk.
	h2 := NewHandler()
	h2.projects = newTestProjectStore(t, f.proj)
	h2.SetWorkDir(f.proj)
	if _, err := h2.sessions.Resolve(sid); err != nil {
		t.Fatalf("resolve after restart: %v", err)
	}
	if e := h2.sessions.Lookup(sid); e == nil || e.ActiveCwd != "" {
		t.Fatalf("restarted entry carries %q, want an empty registry value", e.ActiveCwd)
	}
	if got := h2.sessionActiveCwd(sid); got != f.sub {
		t.Fatalf("status active_cwd after restart = %q, want %q", got, f.sub)
	}
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatal(err)
	}
	if cwd, dropped := h2.storedActiveCwd(sid, f.proj, md); cwd != f.sub || dropped != "" {
		t.Fatalf("storedActiveCwd after restart = (%q, %q), want (%q, \"\")", cwd, dropped, f.sub)
	}
	if e := h2.sessions.Lookup(sid); e == nil || e.ActiveCwd != f.sub {
		t.Fatalf("restore did not re-seed the entry: %+v", e)
	}
}

// TestHandleChatRejectsBadActiveCwdBeforeCreating: each invalid folder answers
// 400 and registers no session.
func TestHandleChatRejectsBadActiveCwdBeforeCreating(t *testing.T) {
	f := newCwdFixture(t)
	outside := t.TempDir()
	file := filepath.Join(f.proj, "note.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	escape := filepath.Join(f.proj, "escape")
	if err := os.Symlink(outside, escape); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"outside project": outside,
		"missing":         filepath.Join(f.proj, "nope"),
		"regular file":    file,
		"symlink escape":  escape,
		"relative":        "sub",
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			before := len(f.h.sessions.Snapshot())
			rec := postChatRequest(t, f.h, map[string]any{
				"content": "hello", "model": "openai/gpt-test", "project_path": f.proj,
				"active_cwd": path, "async": true,
			})
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status %d, want 400 (%s)", rec.Code, rec.Body.String())
			}
			if after := len(f.h.sessions.Snapshot()); after != before {
				t.Fatalf("registry grew from %d to %d on a rejected request", before, after)
			}
		})
	}
}

// TestValidateActiveCwd pins the shared rule: the project root and "" mean the
// root, a subfolder is kept in the caller's spelling, and a symlinked project
// keeps its own spelling.
func TestValidateActiveCwd(t *testing.T) {
	f := newCwdFixture(t)
	real := f.proj
	link := filepath.Join(t.TempDir(), "proj-link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}

	if got, err := validateActiveCwd(real, ""); err != nil || got != "" {
		t.Fatalf("empty path = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := validateActiveCwd(real, real); err != nil || got != "" {
		t.Fatalf("root path = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := validateActiveCwd(link, link); err != nil || got != "" {
		t.Fatalf("symlinked root = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := validateActiveCwd(link, filepath.Join(link, "sub")); err != nil || got != filepath.Join(link, "sub") {
		t.Fatalf("subfolder via symlinked root = (%q, %v), want caller spelling %q", got, err, filepath.Join(link, "sub"))
	}
	if got, err := validateActiveCwd(real, filepath.Join(real, "sub", "..", "sub")); err != nil || got != f.sub {
		t.Fatalf("unclean path = (%q, %v), want cleaned %q", got, err, f.sub)
	}
	if _, err := validateActiveCwd(real, "relative/dir"); err == nil {
		t.Fatal("relative path accepted")
	}
}

// TestHandleChatNestedCloneKeepsItsOwnRoot: a nested clone with its own .git
// directory, named as project_path, is its own project root. Regression guard
// for the removed workspace rebind.
func TestHandleChatNestedCloneKeepsItsOwnRoot(t *testing.T) {
	f := newCwdFixture(t)
	clone := filepath.Join(f.proj, "vendor", "clone")
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec := postChatRequest(t, f.h, map[string]any{
		"content": "hello", "model": "openai/gpt-test", "project_path": clone, "async": true,
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("chat status %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if e := f.h.sessions.Lookup(resp.SessionID); e == nil || e.ProjectRoot != clone {
		t.Fatalf("project root = %+v, want exactly %q", e, clone)
	}
}

// TestHandleChatWorktreeSubfolderKept: a folder inside a linked worktree
// (its .git is a file) is kept as the active cwd under that worktree root.
func TestHandleChatWorktreeSubfolderKept(t *testing.T) {
	f := newCwdFixture(t)
	worktree := filepath.Join(t.TempDir(), "wt")
	inner := filepath.Join(worktree, "pkg")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: /elsewhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rec := postChatRequest(t, f.h, map[string]any{
		"content": "hello", "model": "openai/gpt-test", "project_path": worktree,
		"active_cwd": inner, "async": true,
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("chat status %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	e := f.h.sessions.Lookup(resp.SessionID)
	if e == nil || e.ProjectRoot != worktree || e.ActiveCwd != inner {
		t.Fatalf("entry = %+v, want root %q and active cwd %q", e, worktree, inner)
	}
}

// TestSessionManagerSetActiveCwdCanonicalId: the "claude:" ref form and the
// canonical "claude-" id address one entry.
func TestSessionManagerSetActiveCwdCanonicalId(t *testing.T) {
	f := newCwdFixture(t)
	f.h.sessions.Register("claude-abc", f.proj)
	f.h.sessions.SetActiveCwd("claude:abc", f.sub)
	if e := f.h.sessions.Lookup("claude-abc"); e == nil || e.ActiveCwd != f.sub {
		t.Fatalf("canonical entry = %+v, want active cwd %q", e, f.sub)
	}
}

// TestResetIDKeepsActiveCwd: /reset-id moves the entry and the metadata to
// the new id, and the folder comes with them.
func TestResetIDKeepsActiveCwd(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "openai/gpt-test", map[string]any{activeCwdMetadataKey: f.sub})
	f.h.sessions.SetActiveCwd(sid, f.sub)

	rec := httptest.NewRecorder()
	h := f.h
	h.HandleResetSessionID(rec, httptest.NewRequest("POST", "/api/sessions/"+sid+"/reset-id", nil), sid)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset-id status %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		NewID string `json:"new_id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.NewID == "" {
		t.Fatalf("decode reset-id: %v (%s)", err, rec.Body.String())
	}
	if e := h.sessions.Lookup(resp.NewID); e == nil || e.ActiveCwd != f.sub {
		t.Fatalf("rekeyed entry = %+v, want active cwd %q", e, f.sub)
	}
	if got := f.storedCwd(t, resp.NewID); got != f.sub {
		t.Fatalf("rekeyed metadata active_cwd = %q, want %q", got, f.sub)
	}
}

// TestStatusReportsActiveCwd: the status snapshot keeps CWD at the project
// root and adds active_cwd only for a chat in a subfolder.
func TestStatusReportsActiveCwd(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "openai/gpt-test", map[string]any{activeCwdMetadataKey: f.sub})
	f.h.sessions.SetActiveCwd(sid, f.sub)

	rec := httptest.NewRecorder()
	f.h.HandleSessionStatus(rec, httptest.NewRequest("GET", "/api/sessions/"+sid+"/status", nil), sid)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", rec.Code, rec.Body.String())
	}
	var snap map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	if snap["cwd"] != f.proj || snap["active_cwd"] != f.sub {
		t.Fatalf("cwd=%v active_cwd=%v, want %q and %q", snap["cwd"], snap["active_cwd"], f.proj, f.sub)
	}

	root := f.saveChat(t, "openai/gpt-test", nil)
	rec = httptest.NewRecorder()
	f.h.HandleSessionStatus(rec, httptest.NewRequest("GET", "/api/sessions/"+root+"/status", nil), root)
	if strings.Contains(rec.Body.String(), `"active_cwd"`) {
		t.Fatalf("root chat reports active_cwd: %s", rec.Body.String())
	}
}

// TestBuildDropsMissingActiveCwd: a stored folder that vanished is cleared from
// the entry and metadata at build, and the built agent runs in the root.
func TestBuildDropsMissingActiveCwd(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "fake-model", map[string]any{activeCwdMetadataKey: f.sub})
	f.h.sessions.SetActiveCwd(sid, f.sub)
	if err := os.Remove(f.sub); err != nil {
		t.Fatal(err)
	}
	_, dropped := f.h.storedActiveCwd(sid, f.proj, map[string]any{activeCwdMetadataKey: f.sub})
	if dropped != f.sub {
		t.Fatalf("dropped = %q, want %q", dropped, f.sub)
	}
	if e := f.h.sessions.Lookup(sid); e == nil || e.ActiveCwd != "" {
		t.Fatalf("entry still carries %+v after the folder vanished", e)
	}
	if got := f.storedCwd(t, sid); got != "" {
		t.Fatalf("metadata still holds active_cwd %q", got)
	}
}

// TestRunTurnNoticesDroppedFolder: a folder deleted between turns falls back
// to the project root, the turn still runs, and the user is told after the
// user row.
func TestRunTurnNoticesDroppedFolder(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "fake-model", map[string]any{activeCwdMetadataKey: f.sub})
	f.h.sessions.SetActiveCwd(sid, f.sub)

	cl := &scriptedAutoContinueClient{handler: func(int) string { return "done" }}
	a := agent.NewAgent(cl, nil, nil, nil)
	a.SetWorkDir(f.proj)
	a.SetActiveCwd(f.sub)
	as := &agentSession{agent: a, model: "fake-model"}
	f.h.mu.Lock()
	f.h.agents[sid] = as
	f.h.mu.Unlock()

	if err := os.Remove(f.sub); err != nil {
		t.Fatal(err)
	}
	if _, err := f.h.runTurn(sid, as, "hello", turnOptions{}); err != nil {
		t.Fatalf("runTurn: %v", err)
	}
	if got := a.ActiveCwd(); got != f.proj {
		t.Fatalf("agent cwd = %q, want project root %q", got, f.proj)
	}
	if e := f.h.sessions.Lookup(sid); e == nil || e.ActiveCwd != "" {
		t.Fatalf("entry still carries %+v", e)
	}
	if got := f.storedCwd(t, sid); got != "" {
		t.Fatalf("metadata still holds active_cwd %q", got)
	}
	userAt, noticeAt := -1, -1
	for i, m := range as.messages {
		if m.Role == "user" && m.Content == "hello" {
			userAt = i
		}
		if strings.Contains(m.Notice, "moved back to the project root") {
			noticeAt = i
		}
	}
	if noticeAt < 0 {
		t.Fatalf("no notice row in transcript: %+v", as.messages)
	}
	if noticeAt < userAt {
		t.Fatalf("notice at %d precedes the user row at %d", noticeAt, userAt)
	}
}

// TestPutSessionCwdHappyPathAndClear: PUT sets a subfolder, then "" returns
// the chat to the root; both persist and report the effective directory.
func TestPutSessionCwdHappyPathAndClear(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "openai/gpt-test", nil)

	rec := putCwdRequest(t, f.h, sid, f.sub)
	if rec.Code != http.StatusOK {
		t.Fatalf("set status %d (%s)", rec.Code, rec.Body.String())
	}
	var got struct {
		Cwd       string `json:"cwd"`
		ActiveCwd string `json:"active_cwd"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Cwd != f.sub || got.ActiveCwd != f.sub {
		t.Fatalf("set response = %+v, want %q", got, f.sub)
	}
	if s := f.storedCwd(t, sid); s != f.sub {
		t.Fatalf("stored = %q, want %q", s, f.sub)
	}

	rec = putCwdRequest(t, f.h, sid, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("clear status %d (%s)", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"active_cwd":""`) || !strings.Contains(rec.Body.String(), `"cwd":"`+f.proj+`"`) {
		t.Fatalf("clear response = %s, want the root", rec.Body.String())
	}
	if s := f.storedCwd(t, sid); s != "" {
		t.Fatalf("stored after clear = %q, want none", s)
	}
	if e := f.h.sessions.Lookup(sid); e == nil || e.ActiveCwd != "" {
		t.Fatalf("entry after clear = %+v", e)
	}
}

// TestPutSessionCwdResidentAgent: a built agent takes the folder too.
func TestPutSessionCwdResidentAgent(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "openai/gpt-test", nil)
	as := newTestSession(f.h, sid, instantClient{})
	as.agent.SetWorkDir(f.proj)

	if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusOK {
		t.Fatalf("status %d (%s)", rec.Code, rec.Body.String())
	}
	if got := as.agent.ActiveCwd(); got != f.sub {
		t.Fatalf("agent cwd = %q, want %q", got, f.sub)
	}
}

// TestPutSessionCwdErrors covers the 404, 400 and each 409 refusal.
func TestPutSessionCwdErrors(t *testing.T) {
	f := newCwdFixture(t)

	t.Run("unknown session is 404", func(t *testing.T) {
		if rec := putCwdRequest(t, f.h, "ses_does_not_exist", f.sub); rec.Code != http.StatusNotFound {
			t.Fatalf("status %d, want 404", rec.Code)
		}
	})

	t.Run("outside the project is 400", func(t *testing.T) {
		sid := f.saveChat(t, "openai/gpt-test", nil)
		if rec := putCwdRequest(t, f.h, sid, t.TempDir()); rec.Code != http.StatusBadRequest {
			t.Fatalf("status %d, want 400", rec.Code)
		}
	})

	t.Run("bridged to the TUI is 409", func(t *testing.T) {
		sid := f.saveChat(t, "openai/gpt-test", nil)
		f.h.rc = &RCBridge{SessionID: sid, ResolveCh: make(chan RCResolution, 1)}
		defer func() { f.h.rc = nil }()
		if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409", rec.Code)
		}
	})

	t.Run("turn active is 409", func(t *testing.T) {
		sid := f.saveChat(t, "openai/gpt-test", nil)
		f.h.sessions.setTurnActive(sid, true)
		defer f.h.sessions.setTurnActive(sid, false)
		if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409", rec.Code)
		}
	})

	t.Run("pending permission ask is 409", func(t *testing.T) {
		sid := f.saveChat(t, "openai/gpt-test", nil)
		as := newTestSession(f.h, sid, instantClient{})
		as.agent.SetWorkDir(f.proj)
		as.messages = append(as.messages, agent.Message{Role: "tool", ToolID: "t1", Content: toolSentinelPermissionAsk()})
		if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409", rec.Code)
		}
		if got := as.agent.ActiveCwd(); got == f.sub {
			t.Fatalf("refused request still moved the agent to %q", got)
		}
	})

	t.Run("running sub-agent is 409", func(t *testing.T) {
		sid := f.saveChat(t, "openai/gpt-test", nil)
		as := newTestSession(f.h, sid, instantClient{})
		as.agent.SetWorkDir(f.proj)
		as.agent.Runs().New("worker")
		if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409", rec.Code)
		}
	})

	t.Run("claude code model is 409", func(t *testing.T) {
		sid := f.saveChat(t, "claude-code/sonnet", nil)
		if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusConflict {
			t.Fatalf("status %d, want 409 (%s)", rec.Code, rec.Body.String())
		}
	})
}

// TestBuildAgentSessionRestoresActiveCwd: the restart path end to end. A fresh
// handler builds the agent for a chat whose folder lives only in metadata, and
// the built agent runs in that folder.
func TestBuildAgentSessionRestoresActiveCwd(t *testing.T) {
	f := newCwdFixture(t)
	setBuildTestCredential(t)
	sid := f.saveChat(t, buildTestModel, map[string]any{activeCwdMetadataKey: f.sub})

	h2 := NewHandler()
	h2.projects = newTestProjectStore(t, f.proj)
	h2.SetWorkDir(f.proj)
	if _, err := h2.sessions.Resolve(sid); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	as, stage, err := h2.buildAgentSession(sid, buildTestModel, nil, f.proj)
	if err != nil {
		t.Fatalf("build (stage %q): %v", stage, err)
	}
	if got := as.agent.ActiveCwd(); got != f.sub {
		t.Fatalf("built agent cwd = %q, want %q", got, f.sub)
	}
	if as.droppedActiveCwd != "" {
		t.Fatalf("dropped = %q for an existing folder", as.droppedActiveCwd)
	}
}

// TestBuildAgentSessionDropsGoneFolder: the build path for a folder deleted
// while the chat was idle. The agent runs in the root and the dropped folder is
// reported to the first turn.
func TestBuildAgentSessionDropsGoneFolder(t *testing.T) {
	f := newCwdFixture(t)
	setBuildTestCredential(t)
	sid := f.saveChat(t, buildTestModel, map[string]any{activeCwdMetadataKey: f.sub})
	if err := os.Remove(f.sub); err != nil {
		t.Fatal(err)
	}

	as, stage, err := f.h.buildAgentSession(sid, buildTestModel, nil, f.proj)
	if err != nil {
		t.Fatalf("build (stage %q): %v", stage, err)
	}
	if got := as.agent.ActiveCwd(); got != f.proj {
		t.Fatalf("built agent cwd = %q, want project root %q", got, f.proj)
	}
	if as.droppedActiveCwd != f.sub {
		t.Fatalf("dropped = %q, want %q", as.droppedActiveCwd, f.sub)
	}
	if got := f.storedCwd(t, sid); got != "" {
		t.Fatalf("metadata still holds active_cwd %q", got)
	}
}

// TestHandleChatSymlinkedProjectKeepsStoredSpelling: a project opened through a
// symlink is stored under the spelling the client sent, not the resolved path.
func TestHandleChatSymlinkedProjectKeepsStoredSpelling(t *testing.T) {
	f := newCwdFixture(t)
	link := filepath.Join(t.TempDir(), "proj-link")
	if err := os.Symlink(f.proj, link); err != nil {
		t.Fatal(err)
	}
	rec := postChatRequest(t, f.h, map[string]any{
		"content": "hello", "model": "openai/gpt-test", "project_path": link,
		"active_cwd": filepath.Join(link, "sub"), "async": true,
	})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("chat status %d (%s)", rec.Code, rec.Body.String())
	}
	var resp struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	e := f.h.sessions.Lookup(resp.SessionID)
	if e == nil || e.ProjectRoot != link || e.ActiveCwd != filepath.Join(link, "sub") {
		t.Fatalf("entry = %+v, want root %q and active cwd %q", e, link, filepath.Join(link, "sub"))
	}
}

// claudeCodeAsForTest builds a resident agent on the Claude Code client. Its
// client is never called: the tests exercise only the registry, the metadata
// and the reset, so the CLI is never launched.
func claudeCodeAsForTest(t *testing.T, f cwdFixture, sid, cliID string) *agentSession {
	t.Helper()
	gc := &agent.GenericClient{Provider: "claude-code", Model: "sonnet"}
	a := agent.NewAgent(gc, nil, nil, nil)
	a.SetWorkDir(f.proj)
	a.SetClaudeCodeSessionID(cliID)
	as := &agentSession{agent: a, model: "claude-code/sonnet"}
	f.h.mu.Lock()
	f.h.agents[sid] = as
	f.h.mu.Unlock()
	return as
}

// TestMovedFolderResetsClaudeCodeConversation: a Claude Code chat whose folder
// vanished drops its CLI session id in memory and on disk, and arms the rewind
// marker, so the next turn does not resume a conversation from the old folder.
func TestMovedFolderResetsClaudeCodeConversation(t *testing.T) {
	t.Run("resident agent", func(t *testing.T) {
		f := newCwdFixture(t)
		sid := f.saveChat(t, "claude-code/sonnet", map[string]any{
			activeCwdMetadataKey:               f.sub,
			agent.ClaudeCodeSessionMetadataKey: "cli-old",
		})
		f.h.sessions.SetActiveCwd(sid, f.sub)
		as := claudeCodeAsForTest(t, f, sid, "cli-old")
		as.agent.SetActiveCwd(f.sub)
		if err := os.Remove(f.sub); err != nil {
			t.Fatal(err)
		}

		if got := f.h.checkActiveCwdAtTurnStart(sid, as); got != f.sub {
			t.Fatalf("dropped = %q, want %q", got, f.sub)
		}
		assertClaudeCodeReset(t, f, sid, as)
	})

	t.Run("built agent", func(t *testing.T) {
		f := newCwdFixture(t)
		setBuildTestCredential(t)
		sid := f.saveChat(t, "claude-code/sonnet", map[string]any{
			activeCwdMetadataKey:               f.sub,
			agent.ClaudeCodeSessionMetadataKey: "cli-old",
		})
		if err := os.Remove(f.sub); err != nil {
			t.Fatal(err)
		}
		as, stage, err := f.h.buildAgentSession(sid, "claude-code/sonnet", nil, f.proj)
		if err != nil {
			t.Fatalf("build (stage %q): %v", stage, err)
		}
		if as.droppedActiveCwd != f.sub {
			t.Fatalf("build dropped = %q, want %q", as.droppedActiveCwd, f.sub)
		}
		if got := f.h.checkActiveCwdAtTurnStart(sid, as); got != f.sub {
			t.Fatalf("turn-start dropped = %q, want %q", got, f.sub)
		}
		assertClaudeCodeReset(t, f, sid, as)
	})

	t.Run("other provider is untouched", func(t *testing.T) {
		f := newCwdFixture(t)
		sid := f.saveChat(t, "openai/gpt-test", map[string]any{activeCwdMetadataKey: f.sub})
		f.h.sessions.SetActiveCwd(sid, f.sub)
		a := agent.NewAgent(&scriptedAutoContinueClient{}, nil, nil, nil)
		a.SetWorkDir(f.proj)
		a.SetActiveCwd(f.sub)
		as := &agentSession{agent: a, model: "openai/gpt-test"}
		if err := os.Remove(f.sub); err != nil {
			t.Fatal(err)
		}
		if got := f.h.checkActiveCwdAtTurnStart(sid, as); got != f.sub {
			t.Fatalf("dropped = %q, want %q", got, f.sub)
		}
		md, err := session.ReadMetadataForDir(f.proj, sid)
		if err != nil {
			t.Fatal(err)
		}
		if _, armed := md[agent.ClaudeCodeRewindMetadataKey]; armed {
			t.Fatalf("rewind marker armed for a non-Claude Code provider: %v", md)
		}
	})
}

func assertClaudeCodeReset(t *testing.T, f cwdFixture, sid string, as *agentSession) {
	t.Helper()
	if id := as.agent.ClaudeCodeSessionID(); id != "" {
		t.Fatalf("live CLI session id = %q, want cleared", id)
	}
	md, err := session.ReadMetadataForDir(f.proj, sid)
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := md[agent.ClaudeCodeSessionMetadataKey]; ok {
		t.Fatalf("stored CLI session id %v kept", id)
	}
	if armed, _ := md[agent.ClaudeCodeRewindMetadataKey].(bool); !armed {
		t.Fatalf("rewind marker not persisted: %v", md)
	}
}

// TestPutSessionCwdPendingAskOnDiskIs409: a chat with no resident agent whose
// stored transcript ends on an unanswered permission ask refuses the move.
func TestPutSessionCwdPendingAskOnDiskIs409(t *testing.T) {
	f := newCwdFixture(t)
	sid := session.NewSessionID()
	f.h.sessions.Register(sid, f.proj)
	msgs := []agent.Message{
		{Role: "user", Content: "hi"},
		{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "t1"}}},
		{Role: "tool", ToolID: "t1", Content: toolSentinelPermissionAsk()},
	}
	if err := f.h.saveSession(sid, "", msgs, map[string]any{"model": "openai/gpt-test"}); err != nil {
		t.Fatalf("save chat: %v", err)
	}
	if f.h.lookupAgentSession(sid) != nil {
		t.Fatal("test precondition: a resident agent must not exist")
	}
	if rec := putCwdRequest(t, f.h, sid, f.sub); rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409 (%s)", rec.Code, rec.Body.String())
	}
	if got := f.storedCwd(t, sid); got != "" {
		t.Fatalf("refused request stored active_cwd %q", got)
	}
}

// TestPutSessionCwdUnreadableTranscriptIs500: when the stored transcript cannot
// be read, the move is refused with 500 and nothing changes. A read error is
// never taken as "no ask".
func TestPutSessionCwdUnreadableTranscriptIs500(t *testing.T) {
	f := newCwdFixture(t)
	sid := f.saveChat(t, "openai/gpt-test", nil)
	dir, err := session.GetStorageDirForPath(f.proj)
	if err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "*"+sid+"*"))
	if len(matches) == 0 {
		t.Fatalf("no stored files for %s under %s", sid, dir)
	}
	for _, m := range matches {
		if err := os.WriteFile(m, []byte("not a transcript"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rec := putCwdRequest(t, f.h, sid, f.sub)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500 (%s)", rec.Code, rec.Body.String())
	}
	if e := f.h.sessions.Lookup(sid); e == nil || e.ActiveCwd != "" {
		t.Fatalf("registry changed on a refused move: %+v", e)
	}
}

// TestPutSessionCwdStoredRoundAsks covers a stored round with two asks, scanned
// by ToolID across the whole trailing round, not just its last row.
func TestPutSessionCwdStoredRoundAsks(t *testing.T) {
	answer := "approved"
	cases := []struct {
		name string
		rows []agent.Message
		want int
	}{
		{"first open, last answered", []agent.Message{
			{Role: "tool", ToolID: "t1", Content: toolSentinelPermissionAsk()},
			{Role: "tool", ToolID: "t2", Content: answer},
		}, http.StatusConflict},
		{"first answered, last open", []agent.Message{
			{Role: "tool", ToolID: "t1", Content: answer},
			{Role: "tool", ToolID: "t2", Content: toolSentinelPermissionAsk()},
		}, http.StatusConflict},
		{"both answered", []agent.Message{
			{Role: "tool", ToolID: "t1", Content: answer},
			{Role: "tool", ToolID: "t2", Content: answer},
		}, http.StatusOK},
		{"ask answered by a later row with the same id", []agent.Message{
			{Role: "tool", ToolID: "t1", Content: toolSentinelPermissionAsk()},
			{Role: "tool", ToolID: "t1", Content: answer},
		}, http.StatusOK},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newCwdFixture(t)
			sid := session.NewSessionID()
			f.h.sessions.Register(sid, f.proj)
			msgs := append([]agent.Message{
				{Role: "user", Content: "hi"},
				{Role: "assistant", ToolCalls: []agent.ToolCall{{ID: "t1"}, {ID: "t2"}}},
			}, tc.rows...)
			if err := f.h.saveSession(sid, "", msgs, map[string]any{"model": "openai/gpt-test"}); err != nil {
				t.Fatalf("save chat: %v", err)
			}
			rec := putCwdRequest(t, f.h, sid, f.sub)
			if rec.Code != tc.want {
				t.Fatalf("status %d, want %d (%s)", rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}
