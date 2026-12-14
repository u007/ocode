package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	// The existence validation requires the paths to exist.
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".ssh", "id_work"), []byte("fake-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".claude-work"), 0o700); err != nil {
		t.Fatal(err)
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
}

// A non-existent git_ssh_key or claude_config_dir is rejected with 400.
func TestProfileIdentityPathValidation(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := NewHandler()
	if err := config.SaveProfile("work", config.ProfileDelta{DisplayName: nil}); err != nil {
		t.Fatal(err)
	}

	// Non-existent ssh key is refused.
	if w := identityRequest(t, h, http.MethodPut, "work", `{"git_ssh_key":"~/.ssh/nonexistent"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("PUT nonexistent ssh key: status %d, want 400", w.Code)
	}
	// Non-existent claude config dir is refused.
	if w := identityRequest(t, h, http.MethodPut, "work", `{"claude_config_dir":"~/.claude-nonexistent"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("PUT nonexistent claude dir: status %d, want 400", w.Code)
	}
	// A claude_config_dir that is a file, not a directory, is refused.
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude-file"), []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	if w := identityRequest(t, h, http.MethodPut, "work", `{"claude_config_dir":"~/.claude-file"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("PUT claude_config_dir pointing to a file: status %d, want 400", w.Code)
	}
	// An ssh key that is a directory is refused.
	if err := os.MkdirAll(filepath.Join(home, ".ssh-dir"), 0o700); err != nil {
		t.Fatal(err)
	}
	if w := identityRequest(t, h, http.MethodPut, "work", `{"git_ssh_key":"~/.ssh-dir"}`); w.Code != http.StatusBadRequest {
		t.Fatalf("PUT git_ssh_key pointing to a dir: status %d, want 400", w.Code)
	}
	// Empty strings still clear fields without validation.
	if w := identityRequest(t, h, http.MethodPut, "work", `{"git_ssh_key":"","claude_config_dir":""}`); w.Code != http.StatusOK {
		t.Fatalf("PUT clear paths: status %d, want 200", w.Code)
	}
	if d, _ := config.GetProfile("work"); d.GitSSHKey != "" || d.ClaudeConfigDir != "" {
		t.Fatalf("paths not cleared: %+v", d)
	}
}

