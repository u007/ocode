package server

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

const (
	controlRemoteHost = "dev@box"
	controlRemotePath = "/srv/app"
	controlRemoteTok  = "tok-control"
)

// controlRemoteFake is a remote host's own server for the remote control ops. It
// records each request as "METHOD escaped-path body", and answers the three
// session routes the way the real host does.
type controlRemoteFake struct {
	srv *httptest.Server
	ws  *fakeTestWorkspace

	mu   sync.Mutex
	hits []string
	// noPauseRoute answers peer-pause the way an older ocode does: the catch-all
	// 404 for an unknown /api path, with no session message.
	noPauseRoute bool
	// pauseMissing answers peer-pause 404 "session not found", as the new route does.
	pauseMissing bool
	// resumed is what peer-resume reports.
	resumed bool
}

func newControlRemoteFake(t *testing.T) *controlRemoteFake {
	t.Helper()
	f := &controlRemoteFake{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		p := r.URL.EscapedPath()
		f.mu.Lock()
		f.hits = append(f.hits, r.Method+" "+p+" "+string(body))
		noPause, pauseMissing, resumed := f.noPauseRoute, f.pauseMissing, f.resumed
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer "+controlRemoteTok {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(p, "/cancel"):
			_, _ = io.WriteString(w, `{"cancelled":true}`)
		case strings.HasSuffix(p, "/peer-pause") && noPause:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		case strings.HasSuffix(p, "/peer-pause") && pauseMissing:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"session not found"}`)
		case strings.HasSuffix(p, "/peer-pause"):
			_, _ = io.WriteString(w, `{"paused":true}`)
		case strings.HasSuffix(p, "/peer-resume"):
			_, _ = io.WriteString(w, fmt.Sprintf(`{"resumed":%t}`, resumed))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		}
	}))
	t.Cleanup(f.srv.Close)
	f.ws = &fakeTestWorkspace{apiURL: f.srv.URL, token: controlRemoteTok}
	return f
}

func (f *controlRemoteFake) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.hits...)
}

// controlRemoteHandler is a handler with one saved remote project on
// controlRemoteHost, connected to f.
func controlRemoteHandler(t *testing.T, f *controlRemoteFake) *Handler {
	t.Helper()
	h := newTestProxyHandler(t, controlRemoteHost, controlRemotePath, f.ws)
	injectProxy(t, h.remoteHosts, controlRemoteHost, f.ws)
	return h
}

// TestRemoteStopPostsCancelOnTheRightHost: stop goes to the host's cancel route
// with the session id path-escaped, so a slash in the id cannot split the path.
func TestRemoteStopPostsCancelOnTheRightHost(t *testing.T) {
	f := newControlRemoteFake(t)
	h := controlRemoteHandler(t, f)
	if err := (peerHost{h: h}).RemoteStop(context.Background(), controlRemoteHost, "rs/1", "cc"); err != nil {
		t.Fatal(err)
	}
	got := f.requests()
	if len(got) != 1 {
		t.Fatalf("requests = %q, want exactly one", got)
	}
	segs := strings.Split(strings.Fields(got[0])[1], "/")
	if len(segs) != 5 || segs[1] != "api" || segs[2] != "sessions" || segs[4] != "cancel" {
		t.Fatalf("request %q: the id must stay one path segment", got[0])
	}
	if !strings.HasPrefix(got[0], "POST ") {
		t.Fatalf("request %q, want POST", got[0])
	}
}

// TestRemotePausePostsFromToPeerPause: pause posts the requester name to the new
// peer-pause route on the host.
func TestRemotePausePostsFromToPeerPause(t *testing.T) {
	f := newControlRemoteFake(t)
	h := controlRemoteHandler(t, f)
	if err := (peerHost{h: h}).RemotePause(context.Background(), controlRemoteHost, "rs-1", "cc"); err != nil {
		t.Fatal(err)
	}
	got := f.requests()
	want := `POST /api/sessions/rs-1/peer-pause {"from":"cc"}`
	if len(got) != 1 || got[0] != want {
		t.Fatalf("requests = %q, want %q", got, want)
	}
}

// TestRemotePauseErrorsOnAnOlderHost: a 404 that is not "session not found" means
// the host has no peer-pause route, so the error says to restart its serve. A
// 404 for a missing session keeps its own message.
func TestRemotePauseErrorsOnAnOlderHost(t *testing.T) {
	f := newControlRemoteFake(t)
	f.noPauseRoute = true
	h := controlRemoteHandler(t, f)
	err := (peerHost{h: h}).RemotePause(context.Background(), controlRemoteHost, "rs-1", "cc")
	const want = "remote host runs an older ocode; restart its serve to pause sessions"
	if err == nil || err.Error() != want {
		t.Fatalf("older host: err = %v, want %q", err, want)
	}

	f.mu.Lock()
	f.noPauseRoute, f.pauseMissing = false, true
	f.mu.Unlock()
	err = (peerHost{h: h}).RemotePause(context.Background(), controlRemoteHost, "rs-1", "cc")
	if err == nil || strings.Contains(err.Error(), "older") || !strings.Contains(err.Error(), "session not found") {
		t.Fatalf("missing session: err = %v, want the session-not-found text, not the older-host text", err)
	}
}

// TestRemoteControlRefusesAnUnsavedHostBeforeAnyRequest: a host that is not the
// host of a saved project is refused by all three ops, and it is never contacted.
func TestRemoteControlRefusesAnUnsavedHostBeforeAnyRequest(t *testing.T) {
	f := newControlRemoteFake(t)
	h := controlRemoteHandler(t, f)
	p := peerHost{h: h}
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"stop":   func() error { return p.RemoteStop(ctx, "nobody@elsewhere", "rs-1", "cc") },
		"pause":  func() error { return p.RemotePause(ctx, "nobody@elsewhere", "rs-1", "cc") },
		"resume": func() error { return p.RemoteResume(ctx, "nobody@elsewhere", "rs-1", "cc") },
	} {
		if err := call(); err == nil || !strings.Contains(err.Error(), "not the host of a saved project") {
			t.Fatalf("%s: err = %v, want the saved-project refusal", name, err)
		}
	}
	if got := f.requests(); len(got) != 0 {
		t.Fatalf("an unsaved host must not be contacted: %q", got)
	}
}

// TestRemoteResumePostsToPeerResume: resume posts to the host's peer-resume route,
// and a session that is not paused is an error, as the local verb reports it.
func TestRemoteResumePostsToPeerResume(t *testing.T) {
	f := newControlRemoteFake(t)
	h := controlRemoteHandler(t, f)
	p := peerHost{h: h}
	ctx := context.Background()

	f.mu.Lock()
	f.resumed = true
	f.mu.Unlock()
	if err := p.RemoteResume(ctx, controlRemoteHost, "rs-1", "cc"); err != nil {
		t.Fatal(err)
	}
	if got := f.requests(); len(got) != 1 || !strings.HasPrefix(got[0], "POST /api/sessions/rs-1/peer-resume") {
		t.Fatalf("requests = %q, want one POST to peer-resume", got)
	}

	f.mu.Lock()
	f.resumed = false
	f.mu.Unlock()
	if err := p.RemoteResume(ctx, controlRemoteHost, "rs-1", "cc"); err == nil || !strings.Contains(err.Error(), "is not paused") {
		t.Fatalf("resume of an unpaused session: err = %v, want \"is not paused\"", err)
	}
}

// pauseRouteHandler is a handler with one resident session, served through the
// real route table so the route and its auth wrapper are both exercised.
func pauseRouteHandler(t *testing.T, id string) (*Handler, *Server) {
	t.Helper()
	h := pulseTestHandler(t)
	registerResidentSession(t, h, id, t.TempDir(), false, nil)
	srv := &Server{mux: http.NewServeMux(), handler: h}
	srv.registerRoutes()
	return h, srv
}

// TestPeerPauseRouteRejectsBadFromAndUnknownSession: an empty or invalid from is
// a 400, and a session that is not resident is a 404. Neither sets a pause.
func TestPeerPauseRouteRejectsBadFromAndUnknownSession(t *testing.T) {
	h, srv := pauseRouteHandler(t, "ses_pp")
	post := func(id, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		srv.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessions/"+id+"/peer-pause", strings.NewReader(body)))
		return rec
	}
	for _, body := range []string{`{"from":""}`, `{"from":"a b"}`, `{"from":"[cc]"}`, ``} {
		if rec := post("ses_pp", body); rec.Code != http.StatusBadRequest {
			t.Fatalf("body %q = %d %s, want 400", body, rec.Code, rec.Body.String())
		}
	}
	if h.peerPausedBy("ses_pp") != "" {
		t.Fatal("a refused request set a pause")
	}
	if rec := post("nope", `{"from":"cc"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown session = %d %s, want 404", rec.Code, rec.Body.String())
	}
}

// TestPeerPauseRouteSetsThePause: a valid request pauses the session for that
// name, through the same path as the local socket's Pause, and says so in the
// body.
func TestPeerPauseRouteSetsThePause(t *testing.T) {
	h, srv := pauseRouteHandler(t, "ses_pa")
	rec := httptest.NewRecorder()
	srv.mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/sessions/ses_pa/peer-pause", strings.NewReader(`{"from":"cc"}`)))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"paused":true`) {
		t.Fatalf("pause = %d %s", rec.Code, rec.Body.String())
	}
	if got := h.peerPausedBy("ses_pa"); got != "cc" {
		t.Fatalf("paused by %q, want cc", got)
	}
	if !sessionScopedEvents["peer_pause"] {
		t.Fatal(`sessionScopedEvents is missing "peer_pause"`)
	}
}

// TestLocalPauseUnknownSessionKeepsItsMessage: the socket's Pause still names the
// session in its error, now that both paths share pausePeerSession.
func TestLocalPauseUnknownSessionKeepsItsMessage(t *testing.T) {
	h := pulseTestHandler(t)
	err := peerHost{h: h}.Pause("ses_missing", "cc")
	if err == nil || err.Error() != "session ses_missing not found" {
		t.Fatalf("Pause err = %v, want \"session ses_missing not found\"", err)
	}
}
