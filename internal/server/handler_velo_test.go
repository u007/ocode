package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
}

func (f *fakeVeloService) Status(root string) VeloStatus {
	f.statusCalls = append(f.statusCalls, root)
	return VeloStatus{Enabled: true, State: "running", PID: 42, Binary: "/opt/velo", Version: "1.2.3"}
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

func TestHandleSetVelo_UnavailableServiceIs503(t *testing.T) {
	h, root := veloTestHandler(t)
	h.SetVeloService(nil) // restores noVeloService

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, root, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// TestHandleSetVelo_NotifiesLiveSessionViaCanonicalRoot proves a toggle reaches
// the next prepared prompt of a live session even when the request names a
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
	as := newTestSession(h, id, instantClient{})
	h.sessions.Register(id, realRoot)

	req := httptest.NewRequest(http.MethodPut, "/api/velo", strings.NewReader(veloBody(t, alias, true, "")))
	rec := httptest.NewRecorder()
	h.HandleSetVelo(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	prepared := as.agent.PrepareMessages(nil, "")
	for _, m := range prepared {
		if m.Role == "user" && strings.Contains(m.Content, "[ocode:velo]") && strings.Contains(m.Content, "ENABLED") {
			return
		}
	}
	t.Fatalf("next prepared prompt has no velo ENABLED notice; prepared %d messages", len(prepared))
}
