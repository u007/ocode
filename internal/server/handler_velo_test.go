package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/session"
)

type veloSetCall struct {
	root  string
	entry config.VeloProject
}

type fakeVeloService struct {
	statusCalls []string
	setCalls    []veloSetCall
	err         error
	// status, when set, is returned by Status instead of the running default.
	// It lets a test model a start that is still in flight or has failed.
	status           *VeloStatus
	historyRes       VeloFileHistory
	historyErr       error
	diffRes          VeloFileDiff
	diffErr          error
	restoreFileErr   error
	restoreChunkErr  error
	historyCall      *veloHistoryCall
	diffCall         *veloDiffCall
	restoreCall      *veloRestoreCall
	restoreChunkCall *veloRestoreChunkCall
}

func (f *fakeVeloService) Status(root string) VeloStatus {
	f.statusCalls = append(f.statusCalls, root)
	if f.status != nil {
		return *f.status
	}
	return VeloStatus{Enabled: true, State: "running", PID: 42, Binary: "/opt/velo", Version: "1.2.3"}
}

// veloCaptureClient records the messages of the last provider request, so a
// test can see exactly what a Step sends to the model.
type veloCaptureClient struct {
	msgs []agent.Message
}

func (c *veloCaptureClient) Chat(messages []agent.Message, _ []map[string]interface{}) (*agent.Message, error) {
	c.msgs = append([]agent.Message(nil), messages...)
	return &agent.Message{Role: "assistant", Content: "ok"}, nil
}
func (c *veloCaptureClient) GetProvider() string { return "fake" }
func (c *veloCaptureClient) GetModel() string    { return "fake-model" }

// stepVeloNotices runs one real Step on a and returns the [ocode:velo] user
// messages in the request the model received.
func stepVeloNotices(t *testing.T, a *agent.Agent, cl *veloCaptureClient) []string {
	t.Helper()
	if _, err := a.Step([]agent.Message{{Role: "user", Content: "hello"}}); err != nil {
		t.Fatalf("Step: %v", err)
	}
	var out []string
	for _, m := range cl.msgs {
		if m.Role == "user" && strings.HasPrefix(m.Content, "[ocode:velo]") {
			out = append(out, m.Content)
		}
	}
	return out
}

func (f *fakeVeloService) SetEnabled(_ context.Context, root string, entry config.VeloProject) error {
	f.setCalls = append(f.setCalls, veloSetCall{root: root, entry: entry})
	return f.err
}

func veloTestHandler(t *testing.T) (*Handler, string) {
	t.Helper()
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	h.workDir = t.TempDir()
	return h, h.workDir
}

func veloBody(t *testing.T, project string, enabled bool, binary string) string {
	t.Helper()
	data, err := json.Marshal(veloStatusRequest{Project: project, Enabled: enabled, Binary: binary})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestHandleVeloStatus_DefaultDisabled(t *testing.T) {
	h, root := veloTestHandler(t)

	req := httptest.NewRequest(http.MethodGet, "/api/velo/status?project="+url.QueryEscape(root), nil)
	rec := httptest.NewRecorder()
	h.HandleVeloStatus(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	var st VeloStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal %s: %v", rec.Body.String(), err)
	}
	if st.Enabled || st.State != "disabled" {
		t.Fatalf("default status = %+v, want enabled:false state:disabled", st)
	}
}

func TestHandleVeloStatus_RejectsEmptyAndUnregisteredProject(t *testing.T) {
	h, _ := veloTestHandler(t)
	for name, project := range map[string]string{
		"empty":        "",
		"unregistered": t.TempDir(),
	} {
		req := httptest.NewRequest(http.MethodGet, "/api/velo/status?project="+url.QueryEscape(project), nil)
		rec := httptest.NewRecorder()
		h.HandleVeloStatus(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s project: status = %d, body = %s", name, rec.Code, rec.Body.String())
		}
	}
}

func TestHandleSetVelo_PersistsThroughService(t *testing.T) {
	h, root := veloTestHandler(t)
	fake := &fakeVeloService{}
	h.SetVeloService(fake)

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, root, true, "/opt/velo")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(fake.setCalls) != 1 {
		t.Fatalf("service SetEnabled calls = %d, want 1", len(fake.setCalls))
	}
	if got, want := fake.setCalls[0].root, root; got != want {
		t.Fatalf("SetEnabled root = %q, want %q", got, want)
	}
	if got, want := fake.setCalls[0].entry, (config.VeloProject{Enabled: true, Binary: "/opt/velo"}); got != want {
		t.Fatalf("SetEnabled entry = %+v, want %+v", got, want)
	}
	var st VeloStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal %s: %v", rec.Body.String(), err)
	}
	if !st.Enabled || st.State != "running" {
		t.Fatalf("response status = %+v, want the service's fresh status", st)
	}
}

func TestHandleSetVelo_ExpandsHomeProject(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	root := filepath.Join(home, "proj")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	h := NewHandler()
	h.workDir = root
	fake := &fakeVeloService{}
	h.SetVeloService(fake)

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, "~/proj", true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(fake.setCalls) != 1 || fake.setCalls[0].root != root {
		t.Fatalf("SetEnabled calls = %+v, want root %q", fake.setCalls, root)
	}
}

func TestHandleSetVelo_RejectsMalformedJSON(t *testing.T) {
	h, _ := veloTestHandler(t)
	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader("{"))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// TestHandleSetVelo_UnavailableServiceIs500 pins the error mapping: a SetEnabled
// error (here the default noVeloService) is a server fault, so 500, not 503.
func TestHandleSetVelo_UnavailableServiceIs500(t *testing.T) {
	h, root := veloTestHandler(t)
	h.SetVeloService(nil) // restores noVeloService

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, root, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// TestHandleSetVelo_SetEnabledErrorIs500AndSkipsNotice: a failed save never
// reaches the sessions, since nothing changed for them to learn.
func TestHandleSetVelo_SetEnabledErrorIs500AndSkipsNotice(t *testing.T) {
	h, root := veloTestHandler(t)
	h.SetVeloService(&fakeVeloService{err: errors.New("save velo.json: disk full")})

	id := session.NewSessionID()
	cl := &veloCaptureClient{}
	as := newTestSession(h, id, cl)
	h.sessions.Register(id, root)

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, root, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500; body = %s", rec.Code, rec.Body.String())
	}
	if got := stepVeloNotices(t, as.agent, cl); len(got) != 0 {
		t.Fatalf("failed save notified the session: %q", got)
	}
}

// TestHandleSetVelo_ReturnsFreshStartingStatus: enable returns as soon as the
// start is claimed, so the response must carry the manager's state at that
// moment (starting), not a cached or pre-toggle value.
func TestHandleSetVelo_ReturnsFreshStartingStatus(t *testing.T) {
	h, root := veloTestHandler(t)
	h.SetVeloService(&fakeVeloService{status: &VeloStatus{Enabled: true, State: "starting"}})

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, root, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var st VeloStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal %s: %v", rec.Body.String(), err)
	}
	if st.State != "starting" || !st.Enabled {
		t.Fatalf("response status = %+v, want enabled state starting", st)
	}
}

// TestHandleSetVelo_StartFailureStillNotifies: the save succeeded, so the
// toggle is real even though the spawn failed later. The handler must still
// notify the live session, and report the error state it reads from Status
// with a 200 (the failure is not a save error).
func TestHandleSetVelo_StartFailureStillNotifies(t *testing.T) {
	h, root := veloTestHandler(t)
	h.SetVeloService(&fakeVeloService{status: &VeloStatus{
		Enabled: true,
		State:   "error",
		Message: "velo binary not found",
	}})

	id := session.NewSessionID()
	cl := &veloCaptureClient{}
	as := newTestSession(h, id, cl)
	h.sessions.Register(id, root)

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, root, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body = %s", rec.Code, rec.Body.String())
	}
	var st VeloStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("unmarshal %s: %v", rec.Body.String(), err)
	}
	if st.State != "error" || st.Message != "velo binary not found" {
		t.Fatalf("response status = %+v, want the error state from Status", st)
	}
	if got := stepVeloNotices(t, as.agent, cl); len(got) != 1 || !strings.Contains(got[0], "ENABLED") {
		t.Fatalf("session notices after a start failure = %q, want one ENABLED notice", got)
	}
}

// TestHandleSetVelo_NotifiesLiveSessionViaCanonicalRoot proves a toggle reaches
// the next model request of a live session even when the request names a
// symlink alias of the project: the notice path must compare canonical roots,
// not the literal strings (a lexical compare left the session unreachable).
func TestHandleSetVelo_NotifiesLiveSessionViaCanonicalRoot(t *testing.T) {
	setHomeTree(t, t.TempDir())
	realRoot := t.TempDir()
	alias := filepath.Join(t.TempDir(), "proj-alias")
	if err := os.Symlink(realRoot, alias); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}

	h := NewHandler()
	// The alias is the registered project the HTTP request names; the session is
	// bound to the real root, as a resolved chat would be.
	h.projects = newTestProjectStore(t, alias)
	h.SetVeloService(&fakeVeloService{})

	id := session.NewSessionID()
	cl := &veloCaptureClient{}
	as := newTestSession(h, id, cl)
	h.sessions.Register(id, realRoot)

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, alias, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	got := stepVeloNotices(t, as.agent, cl)
	if len(got) != 1 || !strings.Contains(got[0], "ENABLED") {
		t.Fatalf("model request velo notices = %q, want one ENABLED notice", got)
	}
}
