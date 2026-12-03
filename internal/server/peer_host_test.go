package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/browsertabs"
)

func TestPeerHostListsResidentSessionsWithoutBridged(t *testing.T) {
	h := pulseTestHandler(t)
	root := t.TempDir()
	registerResidentSession(t, h, "ses_live", root, false, nil)
	registerResidentSession(t, h, "ses_rc", root, false, nil)
	h.mu.Lock()
	h.rc = &RCBridge{SessionID: "ses_rc"}
	h.mu.Unlock()
	t.Cleanup(func() { h.mu.Lock(); h.rc = nil; h.mu.Unlock() })

	ss, err := peerHost{h: h}.Sessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 1 || ss[0].ID != "ses_live" || ss[0].Kind != "serve" || ss[0].Project == "" {
		t.Fatalf("sessions = %+v", ss)
	}
}

func TestPeerHostQueueMarksExternalAgent(t *testing.T) {
	h := pulseTestHandler(t)
	registerResidentSession(t, h, "ses_q", t.TempDir(), true, []agent.Message{{Role: "user", Content: "hi"}})
	if err := (peerHost{h: h}).Queue("ses_q", "cc", "[external-agent:cc]\ndo x"); err != nil {
		t.Fatal(err)
	}
	got, ok := h.sessions.PendingFront("ses_q")
	if !ok || got != "[external-agent:cc]\ndo x" {
		t.Fatalf("pending front = %q, %v", got, ok)
	}
}

func TestPeerPauseHoldsQueueDrainUntilResume(t *testing.T) {
	h := pulseTestHandler(t)
	registerResidentSession(t, h, "ses_p", t.TempDir(), true, nil)
	p := peerHost{h: h}
	if err := p.Resume("ses_p", "cc"); err == nil {
		t.Fatal("resume of an unpaused session succeeded")
	}
	if err := p.Pause("ses_p", "cc"); err != nil {
		t.Fatal(err)
	}
	if !h.sessions.TryPushPending("ses_p", "queued", maxQueuedMessages) {
		t.Fatal("push pending")
	}
	if h.queueWorkRemains("ses_p") {
		t.Fatal("paused session still reports queue work")
	}
	info, err := p.Info("ses_p")
	if err != nil || !info.Paused || info.PausedBy != "cc" {
		t.Fatalf("info = %+v, %v", info, err)
	}
	// Keep the drainer that resume schedules from dispatching a real turn.
	h.sessions.ShiftPending("ses_p")
	if err := p.Resume("ses_p", "cc"); err != nil {
		t.Fatal(err)
	}
	if h.peerPausedBy("ses_p") != "" {
		t.Fatal("still paused after resume")
	}
}

func TestHumanSendResumesButSyntheticRowDoesNot(t *testing.T) {
	h := pulseTestHandler(t)
	h.setPeerPause("ses_h", "cc")
	h.humanSendResumes("ses_h", "[ocode:event]\njob done")
	if h.peerPausedBy("ses_h") != "cc" {
		t.Fatal("synthetic row cleared the pause")
	}
	h.humanSendResumes("ses_h", "carry on")
	if h.peerPausedBy("ses_h") != "" {
		t.Fatal("human send did not clear the pause")
	}
}

func TestRekeyPeerPause(t *testing.T) {
	h := pulseTestHandler(t)
	h.setPeerPause("ses_old", "cc")
	h.rekeyPeerPause("ses_old", "ses_new")
	if h.peerPausedBy("ses_old") != "" || h.peerPausedBy("ses_new") != "cc" {
		t.Fatal("pause not moved to the new id")
	}
}

func TestPeerAskUnknownSession(t *testing.T) {
	h := pulseTestHandler(t)
	if _, err := (peerHost{h: h}).Ask(context.Background(), "nope", "cc", "q"); err == nil || !strings.Contains(err.Error(), "not live") {
		t.Fatalf("err = %v", err)
	}
}

func TestPendingAskSummary(t *testing.T) {
	if pendingAskSummary(nil) != "" {
		t.Fatal("nil asks not empty")
	}
	got := pendingAskSummary(&PendingAsks{Permissions: make([]PermissionEvent, 2), Questions: make([]QuestionEvent, 1)})
	if got != "2 permission, 1 question" {
		t.Fatalf("summary = %q", got)
	}
}

func TestSessionStateReportsPeerPause(t *testing.T) {
	h := pulseTestHandler(t)
	registerResidentSession(t, h, "ses_st", t.TempDir(), false, nil)
	h.setPeerPause("ses_st", "cc")
	rec := httptest.NewRecorder()
	h.HandleSessionState(rec, httptest.NewRequest("GET", "/api/sessions/ses_st/state", nil), "ses_st")
	if !strings.Contains(rec.Body.String(), `"peer_paused_by":"cc"`) {
		t.Fatalf("state body = %s", rec.Body.String())
	}
}

func TestPeerResumeRouteClearsPause(t *testing.T) {
	h := pulseTestHandler(t)
	registerResidentSession(t, h, "ses_pr", t.TempDir(), false, nil)
	h.setPeerPause("ses_pr", "cc")
	srv := &Server{mux: http.NewServeMux(), handler: h}
	srv.registerRoutes()

	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessions/ses_pr/peer-resume", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"resumed":true`) {
		t.Fatalf("resume = %d %s", rec.Code, rec.Body.String())
	}
	if h.peerPausedBy("ses_pr") != "" {
		t.Fatal("route did not clear the pause")
	}

	rec = httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessions/nope/peer-resume", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session = %d %s", rec.Code, rec.Body.String())
	}

	if !sessionScopedEvents["peer_pause"] {
		t.Fatal(`sessionScopedEvents is missing "peer_pause"`)
	}
	if liveFrameEvents["peer_pause"] {
		t.Fatal(`"peer_pause" must NOT be in liveFrameEvents: a pause can be set on an idle session, so a turn-scoped replay buffer cannot carry it`)
	}
}

func TestPeerInfoReportsProjectBrowserTabs(t *testing.T) {
	h := pulseTestHandler(t)
	root := t.TempDir()
	store, err := browsertabs.NewStoreAt(filepath.Join(t.TempDir(), "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	h.browserTabsStore = store
	if err := store.ApplyBulk(map[string]browsertabs.ProjectBrowsers{root: {
		Tabs:     []browsertabs.Tab{{ID: "t1", Title: "Docs"}, {ID: "t2", Title: "Page"}},
		ActiveID: "t2",
		Surfaces: map[string]browsertabs.Surface{
			"t1": {URL: "https://a.dev/", History: []string{"https://a.dev/"}},
			"t2": {URL: "https://b.dev/", History: []string{"https://b.dev/"}},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	registerResidentSession(t, h, "ses_b", root, false, nil)
	p := peerHost{h: h}

	info, err := p.Info("ses_b")
	if err != nil {
		t.Fatal(err)
	}
	if info.BrowserNote != "" || len(info.Browser) != 2 {
		t.Fatalf("info browser = %+v, note = %q", info.Browser, info.BrowserNote)
	}
	if info.Browser[0].ID != "t1" || info.Browser[0].URL != "https://a.dev/" || info.Browser[0].Active {
		t.Fatalf("tab 0 = %+v", info.Browser[0])
	}
	if info.Browser[1].ID != "t2" || info.Browser[1].URL != "https://b.dev/" || !info.Browser[1].Active {
		t.Fatalf("tab 1 = %+v", info.Browser[1])
	}

	list, err := p.Sessions()
	if err != nil || len(list) != 1 {
		t.Fatalf("sessions = %+v, %v", list, err)
	}
	if len(list[0].Browser) != 0 || list[0].BrowserNote != "" {
		t.Fatalf("list must stay small, got browser = %+v note = %q", list[0].Browser, list[0].BrowserNote)
	}
}

func TestPeerInfoNotesMissingBrowserStore(t *testing.T) {
	h := pulseTestHandler(t)
	h.browserTabsStore = nil
	registerResidentSession(t, h, "ses_nb", t.TempDir(), false, nil)
	info, err := peerHost{h: h}.Info("ses_nb")
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Browser) != 0 || !strings.HasPrefix(info.BrowserNote, "browser_unavailable:") {
		t.Fatalf("info browser = %+v, note = %q", info.Browser, info.BrowserNote)
	}
}
