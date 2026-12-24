//go:build !windows

package server

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/peerctl"
)

// A hung remote host must not hide the others: RemoteSessions returns within the
// per-host board bound, and the connected host's rows still come back.
func TestRemoteSessionsHungHostDoesNotHideOthers(t *testing.T) {
	hung := newPulseRemoteFake(t, "", 80, 24)
	hung.pulseDelay = 30 * time.Second
	h := pulseRemoteTestHandler(t, hung)

	other := newPulseRemoteFake(t, "", 80, 24)
	other.boardRows = []PulseRow{{
		SessionID: "rs-2", ProjectPath: "/srv/x", Title: "other work", Status: PulseStatusRunning, UpdatedAt: time.Now(),
	}}
	if err := h.projects.AddRemote("other@box", "/srv/x"); err != nil {
		t.Fatal(err)
	}
	injectProxy(t, h.remoteHosts, "other@box", other.ws)

	start := time.Now()
	ss, notes, err := peerHost{h: h}.RemoteSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Fatalf("RemoteSessions took %v with one hung host; it must answer within the board bound", elapsed)
	}
	if len(ss) != 1 || ss[0].ID != "rs-2" || ss[0].Host != "other@box" || ss[0].Status != string(PulseStatusRunning) || !ss[0].TurnActive {
		t.Fatalf("sessions = %+v, want the other host's running row", ss)
	}
	if len(notes) != 1 || notes[0].Host != pulseRemoteTestHost {
		t.Fatalf("notes = %+v, want one note for the hung host", notes)
	}
}

// A saved host that is not connected is a note, never an omission.
func TestRemoteSessionsNamesAnUnconnectedHost(t *testing.T) {
	h := pulseRemoteTestHandler(t, nil)
	if err := h.projects.AddRemote("other@host", "/srv/x"); err != nil {
		t.Fatal(err)
	}
	ss, notes, err := peerHost{h: h}.RemoteSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(ss) != 0 {
		t.Fatalf("no host is connected, sessions = %+v", ss)
	}
	if len(notes) != 2 || notes[0].Host != pulseRemoteTestHost || notes[1].Host != "other@host" {
		t.Fatalf("notes = %+v, want both saved hosts named", notes)
	}
	for _, n := range notes {
		if !strings.Contains(n.Reason, "not connected") {
			t.Fatalf("note %s reason = %q, want it to say not connected", n.Host, n.Reason)
		}
	}
}

// A remote queue to a host that is not a saved project is refused before any
// request reaches a host.
func TestRemoteQueueRefusesAHostThatIsNotSaved(t *testing.T) {
	f := newPulseRemoteFake(t, "", 80, 24)
	h := pulseRemoteTestHandler(t, f)
	err := peerHost{h: h}.RemoteQueue(context.Background(), "nobody@elsewhere", "rs-1", peerctl.ExternalMessage("cc", "hi"))
	if err == nil || !strings.Contains(err.Error(), "not the host of a saved project") {
		t.Fatalf("an unsaved host must be refused, got %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.sent) != 0 || len(f.queued) != 0 {
		t.Fatalf("a refused host must not be contacted: sent=%q queued=%q", f.sent, f.queued)
	}
}

// A busy remote session gets the message on its queue endpoint, and the body
// carries the external-agent marker the peer socket framed.
func TestRemoteQueueSendsTheExternalAgentMarker(t *testing.T) {
	f := newPulseRemoteFake(t, "", 80, 24)
	f.turnActive = true
	h := pulseRemoteTestHandler(t, f)

	marked := peerctl.ExternalMessage("cc", "please check the build")
	if err := (peerHost{h: h}).RemoteQueue(context.Background(), pulseRemoteTestHost, "rs-1", marked); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.queued) != 1 || f.queued[0] != marked {
		t.Fatalf("queued = %q, want exactly the marked text %q", f.queued, marked)
	}
	if !strings.HasPrefix(f.queued[0], "[external-agent:cc]\n") {
		t.Fatalf("queued text lost the external-agent marker: %q", f.queued[0])
	}
	if len(f.sent) != 0 {
		t.Fatalf("a busy session must go to /queue, not /message: sent=%q", f.sent)
	}
}

// A host with more rows than pulseRemoteBoardPages pages hold is listed partially,
// and the listing says so. A host that fits inside the cap gets no note.
func TestRemoteSessionsNotesATruncatedHost(t *testing.T) {
	const wantReason = "listing truncated: first 3 rows shown; older or extra rows not listed"
	for _, tc := range []struct {
		name  string
		pages int
		want  bool
	}{
		{"one page, no cursor", 0, false},
		{"last allowed page has no cursor", pulseRemoteBoardPages, false},
		{"a page beyond the cap still names a cursor", pulseRemoteBoardPages + 1, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPulseRemoteFake(t, "", 80, 24)
			f.boardRows = []PulseRow{{SessionID: "rs-1", ProjectPath: pulseRemoteTestPath, Status: PulseStatusIdle, UpdatedAt: time.Now()}}
			f.pulsePages = tc.pages
			h := pulseRemoteTestHandler(t, f)
			ss, notes, err := peerHost{h: h}.RemoteSessions(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if !tc.want {
				if len(notes) != 0 {
					t.Fatalf("notes = %+v, want none for a host within the cap", notes)
				}
				return
			}
			if len(notes) != 1 || notes[0].Host != pulseRemoteTestHost || !notes[0].Partial || notes[0].Reason != wantReason {
				t.Fatalf("notes = %+v, want one partial truncation note for %s", notes, pulseRemoteTestHost)
			}
			if len(ss) != pulseRemoteBoardPages {
				t.Fatalf("sessions = %d, want the %d rows of the allowed pages", len(ss), pulseRemoteBoardPages)
			}
		})
	}
}

// The truncation bit is cached with the rows: a second listing inside the TTL
// still says the host was cut, and costs no new page requests.
func TestRemoteSessionsTruncationSurvivesTheCache(t *testing.T) {
	f := newPulseRemoteFake(t, "", 80, 24)
	f.boardRows = []PulseRow{{SessionID: "rs-1", ProjectPath: pulseRemoteTestPath, Status: PulseStatusIdle, UpdatedAt: time.Now()}}
	f.pulsePages = pulseRemoteBoardPages + 1
	h := pulseRemoteTestHandler(t, f)
	for read := 1; read <= 2; read++ {
		_, notes, err := peerHost{h: h}.RemoteSessions(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(notes) != 1 || !notes[0].Partial {
			t.Fatalf("read %d: notes = %+v, want the truncation note", read, notes)
		}
	}
	f.mu.Lock()
	hits := f.pulseHits
	f.mu.Unlock()
	if hits != pulseRemoteBoardPages {
		t.Fatalf("two listings inside the TTL must cost one fetch of %d pages, got %d requests", pulseRemoteBoardPages, hits)
	}
}

// The Pulse board reads the same paged host and is unchanged by the truncation
// bit: it shows the first pulseRemoteBoardPages pages and adds no host note.
func TestPulseBoardOutputIsUnchangedByTruncation(t *testing.T) {
	f := newPulseRemoteFake(t, "", 80, 24)
	f.boardRows = []PulseRow{{SessionID: "rs-1", ProjectPath: pulseRemoteTestPath, Status: PulseStatusIdle, UpdatedAt: time.Now()}}
	f.pulsePages = pulseRemoteBoardPages + 1
	h := pulseRemoteTestHandler(t, f)
	out := mustPulseTool(t, h, "pulse_board", `{}`)
	var got struct {
		Items []PulseRow      `json:"items"`
		Hosts []pulseHostNote `json:"hosts_unavailable"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != pulseRemoteBoardPages {
		t.Fatalf("board items = %d, want the first %d pages' rows", len(got.Items), pulseRemoteBoardPages)
	}
	if len(got.Hosts) != 0 || strings.Contains(out, "truncat") {
		t.Fatalf("the board must not report the cut: hosts=%+v output=%s", got.Hosts, out)
	}
}
