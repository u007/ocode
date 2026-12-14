package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

func identityRequest(t *testing.T, h *Handler, method, name, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, "/api/profiles/"+name+"/identity", strings.NewReader(body))
	r.SetPathValue("name", name)
	if method == http.MethodPut {
		h.handleSetProfileIdentity(w, r)
	} else {
		h.handleGetProfileIdentity(w, r)
	}
	return w
}

func TestProfileIdentityEndpoints(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := NewHandler()

	// Unknown profile is 404 for both verbs.
	if w := identityRequest(t, h, http.MethodPut, "ghost", `{"git_name":"x"}`); w.Code != http.StatusNotFound {
		t.Fatalf("PUT unknown profile: status %d, want 404", w.Code)
	}
	if w := identityRequest(t, h, http.MethodGet, "ghost", ""); w.Code != http.StatusNotFound {
		t.Fatalf("GET unknown profile: status %d, want 404", w.Code)
	}

	// A profile with an unrelated override must keep it after an identity save.
	display := "Work"
	if err := config.SaveProfile("work", config.ProfileDelta{DisplayName: &display}); err != nil {
		t.Fatal(err)
	}

	// Newline, carriage return and NUL are refused and nothing is saved.
	for _, bad := range []string{`{"git_name":"Ada\nEvil"}`, `{"git_email":"a\rb"}`, `{"claude_config_dir":"x\u0000y"}`} {
		if w := identityRequest(t, h, http.MethodPut, "work", bad); w.Code != http.StatusBadRequest {
			t.Fatalf("PUT %s: status %d, want 400", bad, w.Code)
		}
	}
	if d, _ := config.GetProfile("work"); d.GitName != "" || d.GitEmail != "" {
		t.Fatalf("refused PUT still saved identity: %+v", d)
	}

	body := `{"git_name":"Ada Work","git_email":"ada@work.example","git_ssh_key":"~/.ssh/id_work","claude_config_dir":"~/.claude-work"}`
	if w := identityRequest(t, h, http.MethodPut, "work", body); w.Code != http.StatusOK {
		t.Fatalf("PUT: status %d, body %s", w.Code, w.Body.String())
	}
	w := identityRequest(t, h, http.MethodGet, "work", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET: status %d", w.Code)
	}
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"git_name": "Ada Work", "git_email": "ada@work.example",
		"git_ssh_key": "~/.ssh/id_work", "claude_config_dir": "~/.claude-work",
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("GET %s = %q, want %q (body %s)", k, got[k], v, w.Body.String())
		}
	}
	if d, _ := config.GetProfile("work"); d.DisplayName == nil || *d.DisplayName != "Work" {
		t.Fatalf("identity save dropped DisplayName: %+v", d)
	}

	// An empty string clears one field; the others stay.
	if w := identityRequest(t, h, http.MethodPut, "work", `{"git_name":"Ada Work","git_email":""}`); w.Code != http.StatusOK {
		t.Fatalf("PUT clear: status %d", w.Code)
	}
	if d, _ := config.GetProfile("work"); d.GitEmail != "" || d.GitName != "Ada Work" || d.GitSSHKey != "" {
		t.Fatalf("after clearing: %+v", d)
	}

	// Resetting one identity field through the override endpoint clears it.
	rw := httptest.NewRecorder()
	rr := httptest.NewRequest(http.MethodDelete, "/api/profiles/work/overrides/git_name", nil)
	rr.SetPathValue("name", "work")
	rr.SetPathValue("field", "git_name")
	h.handleResetProfileField(rw, rr)
	if rw.Code != http.StatusOK {
		t.Fatalf("reset git_name: status %d, body %s", rw.Code, rw.Body.String())
	}
	if d, _ := config.GetProfile("work"); d.GitName != "" {
		t.Fatalf("reset left git_name = %q", d.GitName)
	}
}
