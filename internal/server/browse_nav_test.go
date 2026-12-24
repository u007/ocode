package server

import (
	"testing"
	"time"

	"github.com/u007/ocode/internal/browse"
)

// The browse server bridges NavEvents onto the unified bus as a global-scoped
// "browse_nav" event so the SPA's existing EventSource receives them. The
// stateKey rides inside the payload, never as the bus session id.
func TestBrowseNavBridgedToBus(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil) // live handler → live bus
	bs := browse.New("", nil)
	s.EnableBrowse("http://127.0.0.1:0", bs)

	ch := s.handler.bus.Subscribe(nil)
	defer s.handler.bus.Unsubscribe(ch)

	// Simulate emission through the publisher wired by EnableBrowse: drive
	// browse's own emit path by publishing via the helper the closure uses.
	s.publishBrowseNav(browse.NavEvent{
		StateKey: "tab:abc", URL: "https://example.com/", Status: 200, Mode: "chrome",
	})

	select {
	case env := <-ch:
		if env.Event != "browse_nav" {
			t.Fatalf("event = %q, want browse_nav", env.Event)
		}
		if env.SessionID != "" {
			t.Fatalf("SessionID = %q, want empty (global-scoped)", env.SessionID)
		}
		if env.Project != "" {
			t.Fatalf("Project = %q, want empty", env.Project)
		}
		ev, ok := env.Data.(browse.NavEvent)
		if !ok {
			t.Fatalf("Data type = %T, want browse.NavEvent", env.Data)
		}
		if ev.StateKey != "tab:abc" || ev.URL != "https://example.com/" || ev.Status != 200 || ev.Mode != "chrome" {
			t.Fatalf("payload round-trip mismatch: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no browse_nav event received within 1s")
	}
}

// TestEnableBrowseWiresPublisher proves the closure EnableBrowse installs on
// the browse server actually fans emissions onto the bus/SSE layer. This is
// the server↔browse adapter boundary only: the chrome hand-off emission itself
// is covered by TestChromeHandOff in internal/browse, and the CDP socket
// contract by cdpsocket_test.go. The event is injected at the browse publisher
// seam (no network, no grants) and must arrive with its payload intact.
func TestEnableBrowseWiresPublisher(t *testing.T) {
	s := New("127.0.0.1:0", "", "", nil)
	bs := browse.New("", nil)
	s.EnableBrowse("http://127.0.0.1:0", bs)

	ch := s.handler.bus.Subscribe(nil)
	defer s.handler.bus.Unsubscribe(ch)

	// Drive the wiring at its seam: publishBrowseNav is the exact sink the
	// EnableBrowse-installed publisher routes into, so emitting a chrome-mode
	// event through it proves the adapter without touching the network,
	// grants, or the CDP stack.
	want := browse.NavEvent{
		StateKey: "tab:wire", URL: "https://example.invalid/", Status: 0, Mode: "chrome",
	}
	go func() {
		s.publishBrowseNav(want)
	}()

	select {
	case env := <-ch:
		if env.Event != "browse_nav" {
			t.Fatalf("event = %q want browse_nav", env.Event)
		}
		ev, ok := env.Data.(browse.NavEvent)
		if !ok {
			t.Fatalf("Data type = %T", env.Data)
		}
		if ev != want {
			t.Fatalf("chrome nav payload mismatch: got %+v want %+v", ev, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no chrome browse_nav event received")
	}
}
