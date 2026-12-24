package cdp

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"testing"
	"time"
)

// countTargetsByID reports how many registered tabs carry targetID.
func countTargetsByID(m *Manager, targetID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, t := range m.targets {
		if t.targetID == targetID {
			n++
		}
	}
	return n
}

// TestManagerAttach_EarlyAttachedEventRegistersOneTarget covers the window in
// Attach where Chrome announces a new page (Target.attachedToTarget) before the
// Target.attachToTarget reply. The reply is held until the early event has had
// its chance to act (or a bounded wait passes). Without the attachMu barrier in
// maybeRegisterNewTab the event adopts the same target as a second Target.
func TestManagerAttach_EarlyAttachedEventRegistersOneTarget(t *testing.T) {
	stub := newStubChrome()
	defer stub.Close()
	lg := log.New(&bytes.Buffer{}, "", 0)
	m := newTestManager(t, stub, nil, lg)
	defer m.Close(context.Background())

	const sess = "sess-early"
	stub.SetResponder(func(method, _ string, _ json.RawMessage) (any, string, bool) {
		if method != "Target.attachToTarget" {
			return nil, "", false
		}
		return map[string]string{"sessionId": sess}, "", true
	})
	stub.SetReplyGate(func(method string, params json.RawMessage) <-chan struct{} {
		if method != "Target.attachToTarget" {
			return nil
		}
		var p struct {
			TargetID string `json:"targetId"`
		}
		_ = json.Unmarshal(params, &p)
		held := make(chan struct{})
		go func() {
			stub.InjectEvent("", "Target.attachedToTarget", map[string]any{
				"sessionId":          sess,
				"waitingForDebugger": false,
				"targetInfo": map[string]any{
					"targetId": p.TargetID, "type": "page", "url": "about:blank", "browserContextId": "",
				},
			})
			// Bounded wait: with the fix the early event is parked behind the
			// attach, so this never sees a registration and times out.
			deadline := time.Now().Add(time.Second)
			for time.Now().Before(deadline) && countTargetsByID(m, p.TargetID) == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			close(held)
		}()
		return held
	})

	tab, err := m.Attach(context.Background(), "tab:race", nil)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	// Let the parked early event run its course after the attach returns.
	time.Sleep(100 * time.Millisecond)
	if n := countTargetsByID(m, tab.targetID); n != 1 {
		t.Fatalf("targets with targetID %s = %d, want exactly 1 (early attachedToTarget adopted a duplicate)", tab.targetID, n)
	}
	if got, ok := m.LookupTarget("tab:race"); !ok || got != tab {
		t.Fatalf("LookupTarget(tab:race) did not return the attached tab")
	}
}
