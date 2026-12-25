package tui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/u007/ocode/internal/sync"
)

func TestRunSyncLogoutCmdCancelsPendingLoginWithoutSavedToken(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())

	m := &model{
		syncClient:     sync.NewClient("http://127.0.0.1:65535"),
		syncDeviceCode: "pending-device-code",
	}
	stopped := false
	m.syncStop = func() { stopped = true }

	cmd := runSyncLogoutCmd(m, nil)
	if cmd == nil {
		t.Fatal("expected logout command")
	}

	msg := cmd()
	status, ok := msg.(statusMsg)
	if !ok {
		t.Fatalf("expected statusMsg, got %T", msg)
	}
	if !strings.Contains(status.text, "Logged out of sync") {
		t.Fatalf("expected logout status, got %q", status.text)
	}
	if !stopped {
		t.Fatal("expected pending watcher to be stopped")
	}
	if m.syncStop != nil {
		t.Fatal("expected syncStop to be cleared")
	}
	if m.syncClient != nil || m.syncDeviceCode != "" {
		t.Fatalf("expected pending login state to be cleared, got client=%v deviceCode=%q", m.syncClient, m.syncDeviceCode)
	}
}

func TestSyncLoginContinuesWhenAuthProfilesPullFails(t *testing.T) {
	setHomeTree(t, t.TempDir())
	counts := stubSyncWatcher(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ocode/sync/ocodeconfig", "/api/ocode/sync/authsecrets":
			if r.Method == http.MethodGet {
				json.NewEncoder(w).Encode(map[string]interface{}{"version": 1, "blob": "{}"})
				return
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"ok": true, "version": 2})
		case "/api/ocode/sync/authprofiles":
			http.Error(w, "unknown blob type", http.StatusBadRequest)
		default:
			http.Error(w, "unexpected path", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	m := newTestModel()
	m.syncClient = sync.NewClient(srv.URL)
	m.syncDeviceCode = "dc-1"

	updated, _ := m.Update(syncLoginPollMsg{status: "approved", token: "tok-1"})
	got := updated.(model)
	if atomic.LoadInt32(&counts.starts) != 1 {
		t.Fatalf("expected the watcher to start after a failed authprofiles pull, starts=%d", atomic.LoadInt32(&counts.starts))
	}
	if got.syncStop == nil {
		t.Fatal("expected the login flow to own the started watcher")
	}
	var texts []string
	for _, msg := range got.messages {
		texts = append(texts, msg.text)
	}
	joined := strings.Join(texts, "\n")
	if !strings.Contains(joined, "pull auth profiles failed") {
		t.Errorf("expected the authprofiles pull failure to be reported, got %q", joined)
	}
	if !strings.Contains(joined, "encrypted config sync active") {
		t.Errorf("expected login to complete, got %q", joined)
	}
}
