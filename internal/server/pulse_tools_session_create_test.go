package server

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/tabs"
)

// session_new must report the session the server actually bound. The async
// /api/chat reply names it under "sessionId" (ChatResponse), so an unbound or
// mis-keyed reply has to fail instead of echoing the id the tool generated.
func TestPulseCreatedSessionIDReadsServerField(t *testing.T) {
	id, err := pulseCreatedSessionID(json.RawMessage(`{"sessionId":"ses_bound","model":"m"}`))
	if err != nil {
		t.Fatalf("pulseCreatedSessionID: %v", err)
	}
	if id != "ses_bound" {
		t.Fatalf("pulseCreatedSessionID = %q, want ses_bound", id)
	}
}

func TestPulseCreatedSessionIDRefusesUnboundReply(t *testing.T) {
	for _, body := range []string{`{}`, `{"session_id":"ses_wrong_key"}`} {
		id, err := pulseCreatedSessionID(json.RawMessage(body))
		if err == nil || !strings.Contains(err.Error(), "no session id") {
			t.Fatalf("pulseCreatedSessionID(%s) err = %v, want no session id", body, err)
		}
		if id != "" {
			t.Fatalf("pulseCreatedSessionID(%s) id = %q, want empty on error", body, id)
		}
	}
}

// session_new registers the tab server-side so a viewer that was not open at
// creation still learns about the session. The tab must be keyed by the id the
// chat handler actually bound (not one the tool generated) and a tabs_changed
// event must fan the change out to every window.
func TestPulseSessionNewRegistersChatTabAndPublishesTabsChanged(t *testing.T) {
	h := pulseTestHandler(t)
	projectRoot := t.TempDir()
	h.workDir = projectRoot // the one registered local project root
	// session_new sends no session id, so HandleChat runs its creation path:
	// pinned model metadata and session_started are written before the 202. The
	// tool reads the server-bound id back. A model is needed only to pass the
	// creation guard: the LLM client is built by the background job AFTER the
	// 202, so no credentials/network are needed and that build failing is harmless.
	h.cfg = &config.Config{Model: "fake-model"}

	store, err := tabs.NewStoreAt(filepath.Join(t.TempDir(), "tabs.json"))
	if err != nil {
		t.Fatalf("tabs.NewStoreAt: %v", err)
	}
	h.tabsStore = store

	sub := h.bus.Subscribe(nil)
	defer h.bus.Unsubscribe(sub)

	args, err := json.Marshal(map[string]string{"project_path": projectRoot, "content": "hello from pulse"})
	if err != nil {
		t.Fatalf("marshal args: %v", err)
	}
	out, err := runPulseTool(t, h, "session_new", string(args))
	if err != nil {
		t.Fatalf("session_new: %v", err)
	}
	// The async turn's persist write is done before the 202; join the rest of
	// the job so no goroutine touches the temp dir after t.TempDir cleanup.
	h.turnJobsWG.Wait()

	var created struct {
		SessionID   string `json:"session_id"`
		ProjectPath string `json:"project_path"`
	}
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("decode session_new result %q: %v", out, err)
	}
	if created.SessionID == "" {
		t.Fatalf("session_new result has no session_id: %q", out)
	}
	if created.ProjectPath != projectRoot {
		t.Fatalf("project_path = %q, want %q", created.ProjectPath, projectRoot)
	}
	meta, err := session.ReadMetadataForDir(projectRoot, created.SessionID)
	if err != nil {
		t.Fatalf("read created session metadata: %v", err)
	}
	if model, _ := meta["model"].(string); model == "" {
		t.Fatalf("created session has no pinned model metadata: %v", meta)
	}

	pt, ok := store.All()[projectRoot]
	if !ok {
		t.Fatalf("no tabs stored for project %q: %v", projectRoot, store.All())
	}
	found := false
	for _, tab := range pt.Tabs {
		if tab.ID == created.SessionID {
			found = true
			if tab.Title != "hello from pulse" {
				t.Fatalf("tab title = %q, want the session content", tab.Title)
			}
			if tab.SubTab != "chat" {
				t.Fatalf("tab sub_tab = %q, want chat", tab.SubTab)
			}
		}
	}
	if !found {
		t.Fatalf("no chat tab for bound session %s under %q: %+v", created.SessionID, projectRoot, pt.Tabs)
	}

	deadline := time.After(2 * time.Second)
	for {
		select {
		case env := <-sub:
			if env.Event == "tabs_changed" {
				return
			}
		case <-deadline:
			t.Fatal("session_new published no tabs_changed event")
		}
	}
}
