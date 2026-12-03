package tui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/browsertabs"
	"github.com/u007/ocode/internal/peerctl"
)

// peerUpdate runs one peer op through Update and returns the new model, the
// reply and the Update command.
func peerUpdate(t *testing.T, m *model, op, id, text string) (model, peerReply, func() any) {
	t.Helper()
	reply := make(chan peerReply, 1)
	updated, cmd := m.Update(peerRequestMsg{op: op, id: id, from: "cc", text: text, reply: reply})
	got := derefTestModel(t, updated)
	r := <-reply
	if cmd == nil {
		return got, r, nil
	}
	return got, r, func() any { return cmd() }
}

func peerTestModel(t *testing.T) *model {
	t.Helper()
	m := newGoalCommandTestModel()
	m.workDir = t.TempDir()
	return m
}

func TestPeerQueueWhileStreamingQueuesWithoutNewTurn(t *testing.T) {
	m := peerTestModel(t)
	m.streaming = true
	got, r, cmd := peerUpdate(t, m, peerctl.OpQueue, m.sessionID, "[external-agent:cc]\ndo x")
	if r.err != nil {
		t.Fatal(r.err)
	}
	if cmd != nil {
		t.Fatal("queue during a running turn returned a command; it must not start a second turn")
	}
	if len(got.queuedItems) != 1 || got.queuedItems[0].text != "[external-agent:cc]\ndo x" {
		t.Fatalf("queued = %#v", got.queuedItems)
	}
}

func TestPeerQueueWhilePausedIdleHolds(t *testing.T) {
	m := peerTestModel(t)
	m.peerPausedBy = "cc"
	got, r, cmd := peerUpdate(t, m, peerctl.OpQueue, m.sessionID, "later")
	if r.err != nil || cmd != nil || len(got.queuedItems) != 1 {
		t.Fatalf("paused idle queue: err=%v cmd=%v queued=%d", r.err, cmd != nil, len(got.queuedItems))
	}
}

func TestPeerQueueIdleStartsTurn(t *testing.T) {
	m := peerTestModel(t)
	got, r, cmd := peerUpdate(t, m, peerctl.OpQueue, m.sessionID, "go")
	if r.err != nil || cmd == nil || len(got.queuedItems) != 0 {
		t.Fatalf("idle queue: err=%v cmd=%v queued=%d", r.err, cmd != nil, len(got.queuedItems))
	}
}

func TestPeerPauseGatesAndHumanTurnResumes(t *testing.T) {
	m := peerTestModel(t)
	m.autoContinueEnabled = true
	got, r, _ := peerUpdate(t, m, peerctl.OpPause, m.sessionID, "")
	if r.err != nil || got.peerPausedBy != "cc" {
		t.Fatalf("pause: err=%v by=%q", r.err, got.peerPausedBy)
	}
	if !got.queueDrainBlocked() || got.autoContinueLive() || got.maybeDispatchGoalJudge(false) {
		t.Fatal("pause does not gate queue drain, auto-continue and the goal judge")
	}
	if !strings.Contains(got.renderStatus(), "paused by cc") {
		t.Fatal("status line does not show the pause")
	}
	got.markHumanTurn()
	if got.peerPausedBy != "" {
		t.Fatal("a human turn did not clear the pause")
	}
}

func TestPeerResume(t *testing.T) {
	m := peerTestModel(t)
	if _, r, _ := peerUpdate(t, m, peerctl.OpResume, m.sessionID, ""); r.err == nil {
		t.Fatal("resume of an unpaused session succeeded")
	}
	m.peerPausedBy = "cc"
	m.queuedItems = []queuedItem{{kind: queueItemInput, text: "held"}}
	got, r, cmd := peerUpdate(t, m, peerctl.OpResume, m.sessionID, "")
	if r.err != nil || got.peerPausedBy != "" {
		t.Fatalf("resume: err=%v by=%q", r.err, got.peerPausedBy)
	}
	if cmd == nil || len(got.queuedItems) != 0 {
		t.Fatalf("resume did not drain the held item: cmd=%v queued=%d", cmd != nil, len(got.queuedItems))
	}
}

func TestPeerStopCancelsStream(t *testing.T) {
	m := peerTestModel(t)
	m.streaming = true
	m.cancelStream = make(chan struct{})
	_, r, cmd := peerUpdate(t, m, peerctl.OpStop, m.sessionID, "")
	if r.err != nil || cmd == nil {
		t.Fatalf("stop: err=%v cmd=%v", r.err, cmd != nil)
	}
	done, ok := cmd().(streamDoneMsg)
	if !ok || !errors.Is(done.err, context.Canceled) {
		t.Fatalf("stop cmd = %#v", cmd())
	}
}

func TestPeerListAndWrongSession(t *testing.T) {
	m := peerTestModel(t)
	_, r, _ := peerUpdate(t, m, peerctl.OpList, "", "")
	if r.err != nil || len(r.info) != 1 || r.info[0].ID != m.sessionID || r.info[0].Kind != peerctl.KindTUI || r.info[0].Project == "" {
		t.Fatalf("list = %+v, %v", r.info, r.err)
	}
	if _, r, _ := peerUpdate(t, m, peerctl.OpStop, "other", ""); r.err == nil {
		t.Fatal("op on another session id succeeded")
	}
}

func TestPeerAskReturnsSnapshotWithQuestion(t *testing.T) {
	m := peerTestModel(t)
	_, r, _ := peerUpdate(t, m, peerctl.OpAsk, m.sessionID, "why?")
	if r.err != nil || r.ag == nil || len(r.msgs) == 0 {
		t.Fatalf("ask: err=%v ag=%v msgs=%d", r.err, r.ag != nil, len(r.msgs))
	}
	last := r.msgs[len(r.msgs)-1]
	if last.Role != "user" || !strings.Contains(last.Content, "[external-agent:cc asks]\nwhy?") {
		t.Fatalf("last message = %+v", last)
	}
}

// drainDispatchedText drains one batch and returns the text it sends to the
// agent. processFileReferences returns a closure that reports the text as a
// fileSearchFinishedMsg; with no @-references in it, the closure does not scan
// the filesystem.
func drainDispatchedText(t *testing.T, m *model) string {
	t.Helper()
	cmd, drained := m.drainQueuedItems()
	if !drained || cmd == nil {
		t.Fatalf("expected a dispatched batch, drained=%v cmd=%v", drained, cmd)
	}
	msg := cmd()
	got, ok := msg.(fileSearchFinishedMsg)
	if !ok {
		t.Fatalf("expected fileSearchFinishedMsg from dispatch, got %T", msg)
	}
	return got.processedText
}

func TestPeerQueuedItemIsDispatchedAlone(t *testing.T) {
	m := peerTestModel(t)
	peer := peerctl.ExternalMessage("cc", "do x")
	m.queuedItems = []queuedItem{
		{kind: queueItemInput, text: peer},
		{kind: queueItemInput, text: "human question"},
	}
	if got := drainDispatchedText(t, m); got != peer {
		t.Fatalf("peer batch = %q, want the peer text alone as its own turn %q", got, peer)
	}
	if len(m.queuedItems) != 1 || m.queuedItems[0].text != "human question" {
		t.Fatalf("human item must stay queued for its own turn, got %#v", m.queuedItems)
	}
	if got := drainDispatchedText(t, m); got != "human question" {
		t.Fatalf("human batch = %q, want %q with no peer marker", got, "human question")
	}
}

func TestPeerQueuedItemIsNotMergedIntoHumanBatch(t *testing.T) {
	m := peerTestModel(t)
	peer := peerctl.ExternalMessage("cc", "do x")
	m.queuedItems = []queuedItem{
		{kind: queueItemInput, text: "first human"},
		{kind: queueItemInput, text: peer},
		{kind: queueItemInput, text: "second human"},
	}
	if got := drainDispatchedText(t, m); got != "first human" {
		t.Fatalf("first batch = %q, want %q; a peer item must not be merged behind a human item", got, "first human")
	}
	if got := drainDispatchedText(t, m); got != peer {
		t.Fatalf("peer batch = %q, want %q alone", got, peer)
	}
	if got := drainDispatchedText(t, m); got != "second human" {
		t.Fatalf("last batch = %q, want %q", got, "second human")
	}
}

func TestDrainPlainHumanInputsStillCoalesce(t *testing.T) {
	m := peerTestModel(t)
	m.queuedItems = []queuedItem{
		{kind: queueItemInput, text: "alpha"},
		{kind: queueItemInput, text: "beta"},
	}
	if got, want := drainDispatchedText(t, m), "alpha\n---\nbeta"; got != want {
		t.Fatalf("plain human batch = %q, want coalesced %q", got, want)
	}
	if len(m.queuedItems) != 0 {
		t.Fatalf("expected both plain items coalesced into one turn, got %#v", m.queuedItems)
	}
}

func TestPeerQueuedPrefixMatchesPeerctl(t *testing.T) {
	if !isPeerQueuedText(peerctl.ExternalMessage("cc", "hi")) {
		t.Fatal("isPeerQueuedText does not recognise peerctl.ExternalMessage output; peerQueuedPrefix is out of sync")
	}
	if isPeerQueuedText("please check [external-agent:cc] in the log") {
		t.Fatal("a marker that is not the first line must not count as a peer message")
	}
}

func TestBrowserTabsForRootMapsProjectStrip(t *testing.T) {
	store, err := browsertabs.NewStoreAt(filepath.Join(t.TempDir(), "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := store.ApplyBulk(map[string]browsertabs.ProjectBrowsers{root: {
		Tabs:     []browsertabs.Tab{{ID: "t1", Title: "Docs"}},
		ActiveID: "t1",
		Surfaces: map[string]browsertabs.Surface{"t1": {URL: "https://a.dev/", History: []string{"https://a.dev/"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	tabs, note := browserTabsForRoot(store, nil, root)
	if note != "" || len(tabs) != 1 || tabs[0].URL != "https://a.dev/" || !tabs[0].Active {
		t.Fatalf("tabs = %+v, note = %q", tabs, note)
	}
}

func TestBrowserTabsForRootNotesUnknownSource(t *testing.T) {
	store, err := browsertabs.NewStoreAt(filepath.Join(t.TempDir(), "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		store *browsertabs.Store
		err   error
		root  string
	}{
		"open error":   {store: nil, err: errors.New("no data dir"), root: "/x"},
		"nil store":    {store: nil, root: "/x"},
		"unknown root": {store: store, root: ""},
	}
	for name, c := range cases {
		tabs, note := browserTabsForRoot(c.store, c.err, c.root)
		if len(tabs) != 0 || !strings.HasPrefix(note, "browser_unavailable:") {
			t.Fatalf("%s: tabs = %+v, note = %q", name, tabs, note)
		}
	}
}
