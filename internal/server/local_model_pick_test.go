package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/session"
)

// registerStoppedLocalModel registers a local model on a port nothing listens
// on, so the running probe fails. The port is assigned by the config saver.
func registerStoppedLocalModel(t *testing.T, id string) {
	t.Helper()
	if err := config.SaveLocalModelConfig(id, true, 1, 4096); err != nil {
		t.Fatalf("save local model config: %v", err)
	}
}

// A web pick of a local model that is not running is refused before anything is
// written: the web has no warm step, so the rebuilt agent would have no client.
func TestHandleSetSessionModelRefusesStoppedLocalModel(t *testing.T) {
	h := NewHandler()
	proj := t.TempDir()
	h.projects = newTestProjectStore(t, proj)
	h.SetWorkDir(proj)
	id := session.NewSessionID()
	saveSessionToDir(t, proj, id)

	const localID = "local/stopped-test-model"
	registerStoppedLocalModel(t, localID)

	rec := setSessionModel(t, h, id, localID)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body=%s", rec.Code, rec.Body.String())
	}
	// The refusal names the model and the way out.
	body := rec.Body.String()
	if !bytes.Contains([]byte(body), []byte(localID)) || !bytes.Contains([]byte(body), []byte("Models view")) {
		t.Fatalf("body = %s, want the model id and the Models view hint", body)
	}
	// Nothing was persisted: the session still has no override.
	if got := h.effectiveSessionModel(id); got == localID {
		t.Fatalf("session model = %q; a refused pick must not be stored", got)
	}
}

func TestHandleSetModelRefusesStoppedLocalModel(t *testing.T) {
	h := testConfigHandler(t)
	const localID = "local/stopped-test-model"
	registerStoppedLocalModel(t, localID)

	raw, _ := json.Marshal(map[string]string{"model": localID})
	rec := httptest.NewRecorder()
	h.HandleSetModel(rec, httptest.NewRequest("PUT", "/api/config/model", bytes.NewReader(raw)))
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409, body=%s", rec.Code, rec.Body.String())
	}
	if h.cfg.Model == localID {
		t.Fatal("the refused pick was written to cfg.Model")
	}
}

// A non-local model is never probed or refused.
func TestRefusedModelNotRunningIgnoresOtherProviders(t *testing.T) {
	rec := httptest.NewRecorder()
	if refusedModelNotRunning(rec, "openai/gpt-4o-mini") {
		t.Fatal("a non-local model must not be refused")
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("unexpected write: status %d", rec.Code)
	}
}

// A registered model with no port has never served, so it is refused too.
func TestRefusedModelNotRunningRefusesPortlessModel(t *testing.T) {
	setHomeTree(t, t.TempDir())
	const localID = "local/portless-model"
	// Write the entry directly: the savers always assign a port.
	path, err := config.ActiveOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"local_models":{"`+localID+`":{"enabled":true,"max_parallel":1}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	if !refusedModelNotRunning(rec, localID) {
		t.Fatal("a port-less local model must be refused")
	}
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", rec.Code)
	}
}
