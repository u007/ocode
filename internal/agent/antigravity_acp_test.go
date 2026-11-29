package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// The fake peer below replays the frames captured from the real Gemini CLI
// (testdata/antigravity). It runs over in-process pipes, so no gemini binary
// is needed. The live test lives in antigravity_client_test.go.

type fixtureLine struct {
	dir   string // ">" ocode to agent, "<" agent to ocode
	frame acpFrame
}

func loadAntigravityFixture(t *testing.T, name string) []fixtureLine {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "antigravity", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var lines []fixtureLine
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] != '>' && line[0] != '<' {
			t.Fatalf("fixture %s: line does not start with > or <: %q", name, truncateCC(line, 60))
		}
		var f acpFrame
		if err := json.Unmarshal([]byte(strings.TrimSpace(line[1:])), &f); err != nil {
			t.Fatalf("fixture %s: bad frame: %v", name, err)
		}
		lines = append(lines, fixtureLine{dir: line[:1], frame: f})
	}
	return lines
}

// splitAntigravityFixture cuts a multi-process capture at each initialize. Each
// process starts its own request-id counter, so the segments are replayed
// against separate fake processes.
func splitAntigravityFixture(lines []fixtureLine) [][]fixtureLine {
	var segments [][]fixtureLine
	for _, ln := range lines {
		if ln.dir == ">" && ln.frame.Method == "initialize" && len(segments) > 0 {
			segments = append(segments, nil)
		}
		if len(segments) == 0 {
			segments = append(segments, nil)
		}
		segments[len(segments)-1] = append(segments[len(segments)-1], ln)
	}
	return segments
}

// fakePeer is the agent end of one pipe pair.
type fakePeer struct {
	t   *testing.T
	in  *bufio.Scanner
	out *io.PipeWriter
	log *peerLog // optional: records every frame ocode sends
}

// recv reads the next frame ocode wrote. ok is false once the pipe is closed.
func (p *fakePeer) recv() (acpFrame, bool) {
	if !p.in.Scan() {
		return acpFrame{}, false
	}
	var f acpFrame
	if err := json.Unmarshal(p.in.Bytes(), &f); err != nil {
		p.t.Errorf("peer: bad frame from ocode: %v", err)
		return acpFrame{}, false
	}
	if p.log != nil {
		p.log.record(f)
	}
	return f, true
}

// expect reads the next frame and checks its method.
func (p *fakePeer) expect(method string) (acpFrame, bool) {
	f, ok := p.recv()
	if !ok {
		return acpFrame{}, false
	}
	if f.Method != method {
		p.t.Errorf("peer: want method %s, got method=%q id=%s", method, f.Method, f.ID)
		return f, false
	}
	return f, true
}

func (p *fakePeer) send(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		p.t.Errorf("peer: encode: %v", err)
		return
	}
	_, _ = p.out.Write(append(b, '\n'))
}

func (p *fakePeer) respond(req acpFrame, result any) {
	p.send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
}

func (p *fakePeer) update(sessionID string, update map[string]any) {
	p.send(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": sessionID, "update": update}})
}

// exit ends the agent's stdout, which the reader sees as a crashed process.
func (p *fakePeer) exit() { _ = p.out.Close() }

func chunk(kind, text string) map[string]any {
	return map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text}}
}

func initResult(loadSession bool) map[string]any {
	return map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{"loadSession": loadSession}}
}

func paramString(f acpFrame, key string) string {
	var m map[string]any
	if json.Unmarshal(f.Params, &m) != nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

// peerLog records what ocode sent across every fake process of a test: the
// method of each request or notification, and the text of each session/prompt.
type peerLog struct {
	mu      sync.Mutex
	methods []string
	prompts []string
}

func (l *peerLog) record(f acpFrame) {
	if f.Method == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.methods = append(l.methods, f.Method)
	if f.Method == "session/prompt" {
		var p struct {
			Prompt []struct {
				Text string `json:"text"`
			} `json:"prompt"`
		}
		text := ""
		if json.Unmarshal(f.Params, &p) == nil && len(p.Prompt) > 0 {
			text = p.Prompt[0].Text
		}
		l.prompts = append(l.prompts, text)
	}
}

func (l *peerLog) snapshot() ([]string, []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.methods...), append([]string(nil), l.prompts...)
}

// scriptAgent is a well-behaved agent: initialize, session/new, then one
// session/prompt per answer. exitAfter ends the process once the last answer is
// sent, which the next turn sees as a crash.
func scriptAgent(log *peerLog, sid string, answers []string, exitAfter bool) func(*fakePeer) {
	return func(p *fakePeer) {
		p.log = log
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": sid})
		for _, answer := range answers {
			prompt, ok := p.expect("session/prompt")
			if !ok {
				return
			}
			p.update(sid, chunk("agent_message_chunk", answer))
			p.respond(prompt, map[string]any{"stopReason": "end_turn"})
		}
		if exitAfter {
			p.exit()
		}
	}
}

func fixtureSendsMethod(segment []fixtureLine, method string) bool {
	for _, ln := range segment {
		if ln.dir == ">" && ln.frame.Method == method {
			return true
		}
	}
	return false
}

// fakeGemini hands out one scripted peer per launch and counts kills.
type fakeGemini struct {
	t       *testing.T
	mu      sync.Mutex
	scripts []func(*fakePeer)
	models  []string
	kills   int
}

// installFakeGemini replaces antigravityLaunch. Each launch consumes the next script.
func installFakeGemini(t *testing.T, scripts ...func(*fakePeer)) *fakeGemini {
	t.Helper()
	fg := &fakeGemini{t: t, scripts: scripts}
	prev := antigravityLaunch
	antigravityLaunch = fg.launch
	t.Cleanup(func() {
		antigravityLaunch = prev
		resetAntigravityRegistry()
	})
	return fg
}

func (fg *fakeGemini) launch(model, workDir string) (*antigravityConn, error) {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	if len(fg.scripts) == 0 {
		return nil, errors.New("fake gemini: no script left for this launch")
	}
	script := fg.scripts[0]
	fg.scripts = fg.scripts[1:]
	fg.models = append(fg.models, model)
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	peer := &fakePeer{t: fg.t, in: bufio.NewScanner(inR), out: outW}
	conn := &antigravityConn{
		stdin:  inW,
		stdout: outR,
		stderr: &antigravityStderr{},
		wait:   func() error { return nil },
	}
	conn.kill = func() {
		fg.mu.Lock()
		fg.kills++
		fg.mu.Unlock()
		_ = outW.Close()
		_ = inR.Close()
	}
	crashguard.Go(func() { script(peer) })
	return conn, nil
}

func (fg *fakeGemini) launchCount() int {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	return len(fg.models)
}

func (fg *fakeGemini) killCount() int {
	fg.mu.Lock()
	defer fg.mu.Unlock()
	return fg.kills
}

// resetAntigravityRegistry kills every process still registered, so one test's
// process never leaks into the next.
func resetAntigravityRegistry() {
	antigravityRegistryMu.Lock()
	keys := make([]string, 0, len(antigravityRegistry))
	for k := range antigravityRegistry {
		keys = append(keys, k)
	}
	antigravityRegistryMu.Unlock()
	sort.Strings(keys)
	for _, k := range keys {
		closeAntigravitySession(k)
	}
}

func newAntigravityTestClient(t *testing.T, sid, model string, mode PermissionMode) *GenericClient {
	t.Helper()
	c := &GenericClient{Provider: "antigravity", Model: model, WorkDir: t.TempDir()}
	c.setSessionID(sid)
	c.PermissionModeFn = func() PermissionMode { return mode }
	return c
}

// deltaLog records OnDelta text in arrival order.
type deltaLog struct {
	mu    sync.Mutex
	parts []string
}

func (d *deltaLog) add(kind, text string) {
	if kind != "text" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.parts = append(d.parts, text)
}

func (d *deltaLog) got() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.parts...)
}

func chatTurn(t *testing.T, c *GenericClient, msgs []Message) (*Message, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return c.ChatWithContext(ctx, msgs, nil)
}

// replayFixtureSegment answers a captured segment. Each ocode frame is checked
// against the capture by method (and response id). Agent frames are sent in
// capture order, with request ids remapped to the ids ocode actually sent.
func replayFixtureSegment(t *testing.T, segment []fixtureLine, got *[]acpFrame) func(*fakePeer) {
	return func(p *fakePeer) {
		idmap := map[string]json.RawMessage{}
		for _, ln := range segment {
			if ln.dir == ">" {
				f, ok := p.recv()
				if !ok {
					return
				}
				*got = append(*got, f)
				if ln.frame.Method != "" {
					if f.Method != ln.frame.Method {
						t.Errorf("replay: want method %s, got %q", ln.frame.Method, f.Method)
					}
					idmap[string(ln.frame.ID)] = f.ID
					continue
				}
				// A response from ocode (the permission answer): the id must match the
				// agent's request, and the result must equal the captured one.
				if string(f.ID) != string(ln.frame.ID) {
					t.Errorf("replay: response id %s, want %s", f.ID, ln.frame.ID)
				}
				var want, have any
				_ = json.Unmarshal(ln.frame.Result, &want)
				_ = json.Unmarshal(f.Result, &have)
				if !reflect.DeepEqual(want, have) {
					t.Errorf("replay: response result %s, want %s", f.Result, ln.frame.Result)
				}
				continue
			}
			fr := ln.frame
			if fr.Method == "" && len(fr.ID) > 0 {
				if mapped, ok := idmap[string(fr.ID)]; ok {
					fr.ID = mapped
				}
			}
			p.send(fr)
		}
	}
}

func TestAntigravityFixtureTurnHandshakeAndStreamsText(t *testing.T) {
	segments := splitAntigravityFixture(loadAntigravityFixture(t, "turn_ok.ndjson"))
	var got []acpFrame
	fg := installFakeGemini(t, replayFixtureSegment(t, segments[0], &got))
	c := newAntigravityTestClient(t, "ses-ok", "gemini-2.5-flash", PermissionModeNormal)
	var deltas deltaLog
	c.OnDelta = deltas.add

	msg, err := chatTurn(t, c, []Message{{Role: "user", Content: "Reply with exactly the word OK and nothing else."}})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if msg.Content != "OK" {
		t.Fatalf("content = %q, want OK", msg.Content)
	}
	if !reflect.DeepEqual(deltas.got(), []string{"OK"}) {
		t.Fatalf("OnDelta = %v, want [OK]; thought chunks must not stream", deltas.got())
	}
	if len(msg.ToolCalls) != 0 || msg.Notice != "" {
		t.Fatalf("no tool activity expected, got ToolCalls=%d Notice=%q", len(msg.ToolCalls), msg.Notice)
	}
	if msg.Model != "antigravity/gemini-2.5-flash" {
		t.Fatalf("model = %q", msg.Model)
	}
	// Handshake order: initialize, then session/new, then the prompt. Never session/load.
	if methods := methodsOf(got); !reflect.DeepEqual(methods, []string{"initialize", "session/new", "session/prompt"}) {
		t.Fatalf("frame order = %v", methods)
	}
	if fg.launchCount() != 1 {
		t.Fatalf("launches = %d, want 1", fg.launchCount())
	}
}

func methodsOf(frames []acpFrame) []string {
	out := make([]string, 0, len(frames))
	for _, f := range frames {
		out = append(out, f.Method)
	}
	return out
}

// The captured permission answer under normal mode with no ask callback must be
// reject_once ("cancel"), and the reply has to match the capture exactly.
func TestAntigravityFixturePermissionRejectedInNormalMode(t *testing.T) {
	segments := splitAntigravityFixture(loadAntigravityFixture(t, "permission_and_load.ndjson"))
	var got []acpFrame
	installFakeGemini(t, replayFixtureSegment(t, segments[0], &got))
	c := newAntigravityTestClient(t, "ses-perm", "gemini-2.5-flash", PermissionModeNormal)

	msg, err := chatTurn(t, c, []Message{{Role: "user", Content: "Run the shell command `ls -la` in the current directory and tell me how many entries you saw."}})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if !strings.Contains(msg.Content, "I see that you cancelled the request") {
		t.Fatalf("content = %q", msg.Content)
	}
	if len(msg.ToolCalls) != 0 {
		t.Fatalf("gemini tool activity must not become ToolCalls, got %d", len(msg.ToolCalls))
	}
}

// The capture shows the second process resuming with session/load, after which
// the agent replays the previous answer. ocode must never send session/load, so
// a restart starts a fresh session and resends the transcript. This test keeps
// the capture as evidence and checks that the restart path never calls load and
// never shows the old answer as new output.
func TestAntigravityRestartNeverLoadsSession(t *testing.T) {
	segments := splitAntigravityFixture(loadAntigravityFixture(t, "permission_and_load.ndjson"))
	if len(segments) != 2 {
		t.Fatalf("fixture segments = %d, want 2", len(segments))
	}
	if !fixtureSendsMethod(segments[1], "session/load") {
		t.Fatal("capture no longer shows session/load; the regression evidence needs review")
	}
	var got []acpFrame
	log := &peerLog{}
	installFakeGemini(t, replayFixtureSegment(t, segments[0], &got), scriptAgent(log, "restart-sid", []string{"fresh answer"}, false))
	c := newAntigravityTestClient(t, "ses-restart", "gemini-2.5-flash", PermissionModeNormal)

	turn1 := Message{Role: "user", Content: "Run the shell command `ls -la` in the current directory and tell me how many entries you saw."}
	first, err := chatTurn(t, c, []Message{turn1})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	// Simulate the process dying between turns.
	closeAntigravitySession(c.claudeConversationID())

	second, err := chatTurn(t, c, []Message{
		turn1,
		{Role: "assistant", Content: first.Content},
		{Role: "user", Content: "What was my previous request? Answer in one short sentence."},
	})
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	methods, prompts := log.snapshot()
	for _, m := range append(methodsOf(got), methods...) {
		if m == "session/load" {
			t.Fatal("ocode sent session/load; the restart path must start a fresh session")
		}
	}
	if !reflect.DeepEqual(methods, []string{"initialize", "session/new", "session/prompt"}) {
		t.Fatalf("restarted process frames = %v, want initialize, session/new, session/prompt", methods)
	}
	if strings.Contains(second.Content, "I see that you cancelled") {
		t.Fatalf("old answer leaked into the new turn: %q", second.Content)
	}
	if second.Content != "fresh answer" {
		t.Fatalf("content = %q", second.Content)
	}
	if len(prompts) != 1 {
		t.Fatalf("prompts = %d", len(prompts))
	}
	for _, want := range []string{"The agent process restarted", "User: " + turn1.Content, "Assistant: " + first.Content, "Current request:\nWhat was my previous request?"} {
		if !strings.Contains(prompts[0], want) {
			t.Fatalf("resent prompt missing %q:\n%s", want, prompts[0])
		}
	}
	if !strings.Contains(second.Notice, antigravityRestartNotice) {
		t.Fatalf("notice = %q, want the restart notice", second.Notice)
	}
}

// permissionOptionsFixture is the option set the captured agent sends.
func permissionOptionsFixture() []map[string]any {
	return []map[string]any{
		{"optionId": "proceed_always", "name": "Always Allow", "kind": "allow_always"},
		{"optionId": "proceed_once", "name": "Allow", "kind": "allow_once"},
		{"optionId": "cancel", "name": "Reject", "kind": "reject_once"},
	}
}

func TestAntigravityPermissionDecisionTable(t *testing.T) {
	options := []acpPermissionOption{
		{OptionID: "proceed_always", Kind: "allow_always"},
		{OptionID: "proceed_once", Kind: "allow_once"},
		{OptionID: "cancel", Kind: "reject_once"},
	}
	autoOn := func() bool { return true }
	autoOff := func() bool { return false }
	cases := []struct {
		name   string
		policy antigravityPolicy
		kind   string
		want   string
	}{
		{"nil callback rejects", antigravityPolicy{}, "execute", "cancel"},
		{"locked rejects", antigravityPolicy{mode: fixedMode(PermissionModeLocked), auto: autoOn}, "edit", "cancel"},
		{"sandbox rejects", antigravityPolicy{mode: fixedMode(PermissionModeSandbox), auto: autoOn}, "edit", "cancel"},
		{"yolo allows once", antigravityPolicy{mode: fixedMode(PermissionModeYOLO), auto: autoOff}, "execute", "proceed_once"},
		{"normal without auto rejects", antigravityPolicy{mode: fixedMode(PermissionModeNormal), auto: autoOff}, "edit", "cancel"},
		{"normal auto allows edits", antigravityPolicy{mode: fixedMode(PermissionModeNormal), auto: autoOn}, "edit", "proceed_once"},
		{"normal auto still rejects execute", antigravityPolicy{mode: fixedMode(PermissionModeNormal), auto: autoOn}, "execute", "cancel"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := antigravityPermissionOption(tc.policy, tc.kind, options); got != tc.want {
				t.Fatalf("option = %q, want %q", got, tc.want)
			}
		})
	}
	// No matching kind yields the cancelled outcome, never a guessed option.
	if got := antigravityPermissionOption(antigravityPolicy{mode: fixedMode(PermissionModeYOLO)}, "execute", []acpPermissionOption{{OptionID: "x", Kind: "reject_once"}}); got != "" {
		t.Fatalf("no allow option must give empty, got %q", got)
	}
}

func fixedMode(m PermissionMode) func() PermissionMode {
	return func() PermissionMode { return m }
}

// permissionScript asks for permission once and records the answer.
func permissionScript(sid, kind string, answer *map[string]any) func(*fakePeer) {
	return func(p *fakePeer) {
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": sid})
		prompt, ok := p.expect("session/prompt")
		if !ok {
			return
		}
		p.send(map[string]any{"jsonrpc": "2.0", "id": 0, "method": "session/request_permission", "params": map[string]any{
			"sessionId": sid,
			"options":   permissionOptionsFixture(),
			"toolCall":  map[string]any{"toolCallId": "t1", "title": "ls -la", "kind": kind, "status": "pending"},
		}})
		reply, ok := p.recv()
		if !ok {
			return
		}
		var m map[string]any
		_ = json.Unmarshal(reply.Result, &m)
		*answer = m
		p.update(sid, chunk("agent_message_chunk", "done"))
		p.respond(prompt, map[string]any{"stopReason": "end_turn"})
	}
}

func selectedOption(answer map[string]any) string {
	outcome, _ := answer["outcome"].(map[string]any)
	if asString(outcome["outcome"]) != "selected" {
		return "not-selected:" + asString(outcome["outcome"])
	}
	return asString(outcome["optionId"])
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

// The permission answer must follow the live mode on the wire, not just in the
// unit table: locked, sandbox and nil reject; yolo allows.
func TestAntigravityPermissionAnswerOnTheWire(t *testing.T) {
	cases := []struct {
		name string
		mode PermissionMode
		auto bool
		kind string
		want string
	}{
		{"normal rejects without a callback", PermissionModeNormal, false, "execute", "cancel"},
		{"locked rejects", PermissionModeLocked, false, "execute", "cancel"},
		{"sandbox rejects", PermissionModeSandbox, false, "execute", "cancel"},
		{"yolo allows", PermissionModeYOLO, false, "execute", "proceed_once"},
		{"normal auto allows edit", PermissionModeNormal, true, "edit", "proceed_once"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var answer map[string]any
			installFakeGemini(t, permissionScript("ses-wire", tc.kind, &answer))
			c := newAntigravityTestClient(t, "ses-wire", "gemini-2.5-flash", tc.mode)
			if tc.auto {
				c.AutoPermissionEnabledFn = func() bool { return true }
			}
			if _, err := chatTurn(t, c, []Message{{Role: "user", Content: "run it"}}); err != nil {
				t.Fatalf("turn: %v", err)
			}
			if got := selectedOption(answer); got != tc.want {
				t.Fatalf("answer = %q, want %q (full %v)", got, tc.want, answer)
			}
		})
	}
}

// An agent request ocode does not implement gets -32601 and the read loop keeps
// going, so the turn still completes.
func TestAntigravityUnknownAgentRequestGetsMethodNotFound(t *testing.T) {
	var reply acpFrame
	script := func(p *fakePeer) {
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": "ses-unknown"})
		prompt, ok := p.expect("session/prompt")
		if !ok {
			return
		}
		p.send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "fs/read_text_file", "params": map[string]any{"sessionId": "ses-unknown", "path": "/etc/hosts"}})
		r, ok := p.recv()
		if !ok {
			return
		}
		reply = r
		p.update("ses-unknown", chunk("agent_message_chunk", "after"))
		p.respond(prompt, map[string]any{"stopReason": "end_turn"})
	}
	installFakeGemini(t, script)
	c := newAntigravityTestClient(t, "ses-unknown", "gemini-2.5-flash", PermissionModeYOLO)
	msg, err := chatTurn(t, c, []Message{{Role: "user", Content: "go"}})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if reply.Error == nil || reply.Error.Code != -32601 {
		t.Fatalf("unknown request reply = %+v, want error -32601", reply)
	}
	if string(reply.ID) != "7" {
		t.Fatalf("error reply id = %s, want 7", reply.ID)
	}
	if msg.Content != "after" {
		t.Fatalf("reader stopped after the unknown request: content = %q", msg.Content)
	}
}

// Tool events are display notices only: a tool_call must never become a
// ToolCall, or Step would execute it again.
func TestAntigravityToolEventsGoToNoticeNotToolCalls(t *testing.T) {
	script := func(p *fakePeer) {
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": "ses-tools"})
		prompt, ok := p.expect("session/prompt")
		if !ok {
			return
		}
		p.update("ses-tools", map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "ls -la", "kind": "execute", "status": "pending", "content": []any{}, "locations": []any{}})
		p.update("ses-tools", map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "completed"})
		p.update("ses-tools", chunk("agent_message_chunk", "done"))
		p.respond(prompt, map[string]any{"stopReason": "end_turn"})
	}
	installFakeGemini(t, script)
	c := newAntigravityTestClient(t, "ses-tools", "gemini-2.5-flash", PermissionModeYOLO)
	msg, err := chatTurn(t, c, []Message{{Role: "user", Content: "list"}})
	if err != nil {
		t.Fatalf("turn: %v", err)
	}
	if len(msg.ToolCalls) != 0 {
		t.Fatalf("tool events became ToolCalls: %d", len(msg.ToolCalls))
	}
	if !strings.Contains(msg.Notice, "→ ls -la") || !strings.Contains(msg.Notice, "← ls -la completed") {
		t.Fatalf("notice = %q", msg.Notice)
	}
}

// Cancel: ctx ends, session/cancel is sent, the agent answers cancelled, and the
// turn returns the partial text with no error.
func TestAntigravityCancelSendsSessionCancelAndReturnsCleanly(t *testing.T) {
	cancelSeen := make(chan string, 1)
	script := func(p *fakePeer) {
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": "ses-cancel"})
		prompt, ok := p.expect("session/prompt")
		if !ok {
			return
		}
		p.update("ses-cancel", chunk("agent_message_chunk", "partial"))
		cancel, ok := p.expect("session/cancel")
		if !ok {
			return
		}
		cancelSeen <- paramString(cancel, "sessionId")
		p.respond(prompt, map[string]any{"stopReason": "cancelled"})
	}
	installFakeGemini(t, script)
	c := newAntigravityTestClient(t, "ses-cancel", "gemini-2.5-flash", PermissionModeYOLO)
	partial := make(chan struct{})
	var once sync.Once
	c.OnDelta = func(kind, text string) {
		if text == "partial" {
			once.Do(func() { close(partial) })
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		msg *Message
		err error
	}
	done := make(chan result, 1)
	crashguard.Go(func() {
		msg, err := c.ChatWithContext(ctx, []Message{{Role: "user", Content: "long task"}}, nil)
		done <- result{msg, err}
	})
	select {
	case <-partial:
	case <-time.After(10 * time.Second):
		t.Fatal("partial text never streamed")
	}
	cancel()
	select {
	case got := <-cancelSeen:
		if got != "ses-cancel" {
			t.Fatalf("session/cancel sessionId = %q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("session/cancel never reached the agent")
	}
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("cancelled turn returned error: %v", r.err)
		}
		if r.msg == nil || r.msg.Content != "partial" {
			t.Fatalf("cancelled turn message = %+v, want the partial text", r.msg)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled turn did not return")
	}
}

// A silent agent is killed after the grace period. The turn still returns
// cleanly and the process is dropped from the registry.
func TestAntigravityCancelTimeoutKillsProcess(t *testing.T) {
	prevGrace := antigravityCancelGrace
	antigravityCancelGrace = 150 * time.Millisecond
	t.Cleanup(func() { antigravityCancelGrace = prevGrace })
	script := func(p *fakePeer) {
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": "ses-silent"})
		if _, ok := p.expect("session/prompt"); !ok {
			return
		}
		p.update("ses-silent", chunk("agent_message_chunk", "partial"))
		// Never answers the prompt or the cancel.
		_, _ = p.recv()
		_, _ = p.recv()
	}
	fg := installFakeGemini(t, script)
	c := newAntigravityTestClient(t, "ses-silent", "gemini-2.5-flash", PermissionModeYOLO)
	partial := make(chan struct{})
	var once sync.Once
	c.OnDelta = func(kind, text string) {
		if text == "partial" {
			once.Do(func() { close(partial) })
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		msg *Message
		err error
	}
	done := make(chan result, 1)
	crashguard.Go(func() {
		msg, err := c.ChatWithContext(ctx, []Message{{Role: "user", Content: "long task"}}, nil)
		done <- result{msg, err}
	})
	<-partial
	cancel()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatalf("timed-out cancel returned error: %v", r.err)
		}
		if r.msg == nil || r.msg.Content != "partial" {
			t.Fatalf("message = %+v", r.msg)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("turn did not return after the cancel grace")
	}
	if fg.killCount() != 1 {
		t.Fatalf("kills = %d, want 1", fg.killCount())
	}
	antigravityRegistryMu.Lock()
	_, present := antigravityRegistry[c.claudeConversationID()]
	antigravityRegistryMu.Unlock()
	if present {
		t.Fatal("killed process must be dropped from the registry")
	}
}

// A process that exits between turns is replaced on the next turn. The new
// process gets initialize and session/new, and the transcript is resent with a
// visible restart Notice.
func TestAntigravityRestartResendsHistory(t *testing.T) {
	log := &peerLog{}
	fg := installFakeGemini(t, scriptAgent(log, "sid-a", []string{"one"}, true), scriptAgent(log, "sid-b", []string{"two"}, false))
	c := newAntigravityTestClient(t, "ses-crash", "gemini-2.5-flash", PermissionModeYOLO)
	msg1, err := chatTurn(t, c, []Message{{Role: "user", Content: "first question"}})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	waitAntigravityProcExit(t, "ses-crash")
	msg2, err := chatTurn(t, c, []Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: msg1.Content},
		{Role: "user", Content: "second question"},
	})
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	if msg2.Content != "two" {
		t.Fatalf("turn 2 content = %q", msg2.Content)
	}
	methods, prompts := log.snapshot()
	want := []string{"initialize", "session/new", "session/prompt", "initialize", "session/new", "session/prompt"}
	if !reflect.DeepEqual(methods, want) {
		t.Fatalf("frames = %v, want %v", methods, want)
	}
	if fg.launchCount() != 2 {
		t.Fatalf("launches = %d, want 2", fg.launchCount())
	}
	if prompts[0] != "first question" {
		t.Fatalf("first turn prompt = %q, want the bare request", prompts[0])
	}
	for _, w := range []string{"User: first question", "Assistant: one", "Current request:\nsecond question"} {
		if !strings.Contains(prompts[1], w) {
			t.Fatalf("restart prompt missing %q:\n%s", w, prompts[1])
		}
	}
	if msg2.Notice != antigravityRestartNotice {
		t.Fatalf("restart notice = %q", msg2.Notice)
	}
	if msg1.Notice != "" {
		t.Fatalf("first turn must have no restart notice, got %q", msg1.Notice)
	}
}

// Within one live process the transcript is not resent: the agent already has
// the conversation, so the prompt is just the new request.
func TestAntigravitySameProcessDoesNotResend(t *testing.T) {
	log := &peerLog{}
	installFakeGemini(t, scriptAgent(log, "sid-same", []string{"one", "two"}, false))
	c := newAntigravityTestClient(t, "ses-same", "gemini-2.5-flash", PermissionModeYOLO)
	msg1, err := chatTurn(t, c, []Message{{Role: "user", Content: "first question"}})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	msg2, err := chatTurn(t, c, []Message{
		{Role: "user", Content: "first question"},
		{Role: "assistant", Content: msg1.Content},
		{Role: "user", Content: "second question"},
	})
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	methods, prompts := log.snapshot()
	if !reflect.DeepEqual(methods, []string{"initialize", "session/new", "session/prompt", "session/prompt"}) {
		t.Fatalf("frames = %v, want a single handshake", methods)
	}
	if prompts[1] != "second question" {
		t.Fatalf("same-process prompt = %q, want only the new request", prompts[1])
	}
	if msg2.Notice != "" {
		t.Fatalf("same-process turn must have no restart notice, got %q", msg2.Notice)
	}
}

func waitAntigravityProcExit(t *testing.T, key string) {
	t.Helper()
	antigravityRegistryMu.Lock()
	s := antigravityRegistry[key]
	antigravityRegistryMu.Unlock()
	if s == nil {
		t.Fatalf("no session registered for %s", key)
	}
	s.mu.Lock()
	p := s.proc
	s.mu.Unlock()
	if p == nil {
		t.Fatal("no live process to wait on")
	}
	select {
	case <-p.done:
	case <-time.After(5 * time.Second):
		t.Fatal("process reader did not see EOF")
	}
}

func TestAntigravityRefusals(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(c *GenericClient)
		msgs    []Message
		wantErr string
	}{
		{
			name:    "remote project",
			mutate:  func(c *GenericClient) { c.ProjectHost = "devbox" },
			wantErr: "remote project",
		},
		{
			name:    "nil permission callback is a side client",
			mutate:  func(c *GenericClient) { c.PermissionModeFn = nil },
			wantErr: "permission mode is unavailable",
		},
		{
			name:    "no project directory",
			mutate:  func(c *GenericClient) { c.WorkDir = "" },
			wantErr: "no project directory",
		},
		{
			name:    "no session id",
			mutate:  func(c *GenericClient) { c.setSessionID("") },
			wantErr: "no session id",
		},
		{
			name:    "empty user message",
			msgs:    []Message{{Role: "user", Content: ""}},
			wantErr: "no user message to send",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fg := installFakeGemini(t)
			c := newAntigravityTestClient(t, "ses-refuse", "gemini-2.5-flash", PermissionModeYOLO)
			if tc.mutate != nil {
				tc.mutate(c)
			}
			msgs := tc.msgs
			if msgs == nil {
				msgs = []Message{{Role: "user", Content: "hello"}}
			}
			_, err := chatTurn(t, c, msgs)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tc.wantErr)
			}
			if fg.launchCount() != 0 {
				t.Fatalf("refused turn still launched %d process(es)", fg.launchCount())
			}
		})
	}
}

// A model change replaces the process. The new one starts a fresh session and
// the transcript is resent under the restart Notice.
func TestAntigravityModelChangeRestartsProcess(t *testing.T) {
	log := &peerLog{}
	fg := installFakeGemini(t, scriptAgent(log, "sid-m1", []string{"a"}, false), scriptAgent(log, "sid-m2", []string{"b"}, false))
	c := newAntigravityTestClient(t, "ses-model", "gemini-2.5-flash", PermissionModeYOLO)
	msg1, err := chatTurn(t, c, []Message{{Role: "user", Content: "one"}})
	if err != nil {
		t.Fatalf("turn 1: %v", err)
	}
	c2 := newAntigravityTestClient(t, "ses-model", "gemini-2.5-pro", PermissionModeYOLO)
	c2.WorkDir = c.WorkDir
	msg2, err := chatTurn(t, c2, []Message{
		{Role: "user", Content: "one"},
		{Role: "assistant", Content: msg1.Content},
		{Role: "user", Content: "two"},
	})
	if err != nil {
		t.Fatalf("turn 2: %v", err)
	}
	if msg2.Content != "b" {
		t.Fatalf("content = %q", msg2.Content)
	}
	if fg.launchCount() != 2 || fg.killCount() != 1 {
		t.Fatalf("launches=%d kills=%d, want 2 and 1", fg.launchCount(), fg.killCount())
	}
	if !reflect.DeepEqual(fg.models, []string{"gemini-2.5-flash", "gemini-2.5-pro"}) {
		t.Fatalf("models = %v", fg.models)
	}
	methods, prompts := log.snapshot()
	if !reflect.DeepEqual(methods, []string{"initialize", "session/new", "session/prompt", "initialize", "session/new", "session/prompt"}) {
		t.Fatalf("frames = %v", methods)
	}
	if !strings.Contains(prompts[1], "Current request:\ntwo") || !strings.Contains(prompts[1], "User: one") {
		t.Fatalf("model switch did not resend the transcript:\n%s", prompts[1])
	}
	if msg2.Notice != antigravityRestartNotice {
		t.Fatalf("notice = %q", msg2.Notice)
	}
}

// Closing the session kills its process and clears the registry entry.
func TestAntigravityCloseSessionKillsProcess(t *testing.T) {
	script := func(p *fakePeer) {
		req, ok := p.expect("initialize")
		if !ok {
			return
		}
		p.respond(req, initResult(true))
		req, ok = p.expect("session/new")
		if !ok {
			return
		}
		p.respond(req, map[string]any{"sessionId": "acp-close"})
		prompt, ok := p.expect("session/prompt")
		if !ok {
			return
		}
		p.update("acp-close", chunk("agent_message_chunk", "hi"))
		p.respond(prompt, map[string]any{"stopReason": "end_turn"})
		_, _ = p.recv()
	}
	fg := installFakeGemini(t, script)
	c := newAntigravityTestClient(t, "ses-close", "gemini-2.5-flash", PermissionModeYOLO)
	if _, err := chatTurn(t, c, []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("turn: %v", err)
	}
	closeAntigravitySession("ses-close")
	if fg.killCount() != 1 {
		t.Fatalf("kills = %d, want 1", fg.killCount())
	}
	antigravityRegistryMu.Lock()
	_, present := antigravityRegistry["ses-close"]
	antigravityRegistryMu.Unlock()
	if present {
		t.Fatal("closed session still registered")
	}
	// Closing a key with no process is a no-op.
	closeAntigravitySession("never-started")
}

func TestAntigravityModelAliasesAreSortedAndExact(t *testing.T) {
	want := []string{
		"auto-gemini-2.5", "auto-gemini-3", "gemini-2.5-flash", "gemini-2.5-flash-lite",
		"gemini-2.5-pro", "gemini-3-flash-preview", "gemini-3-pro-preview",
	}
	if !reflect.DeepEqual(AntigravityModelAliases, want) {
		t.Fatalf("AntigravityModelAliases = %v, want %v", AntigravityModelAliases, want)
	}
	if !sort.StringsAreSorted(AntigravityModelAliases) {
		t.Fatal("model list must be sorted")
	}
}

// /reset-id (RekeySession) and /new (SetSessionID) move the conversation to a new
// id. The gemini process registered under the old id must be killed, so the
// old agent memory cannot be reached through the new id. The transcript is kept
// in ocode, so the next turn under the new id starts a fresh process and resends it.
func TestAntigravityShutdownKillsProcess(t *testing.T) {
	log := &peerLog{}
	fg := installFakeGemini(t, scriptAgent(log, "ses-shutdown", []string{"hi"}, false))
	c := newAntigravityTestClient(t, "ses-shutdown", "gemini-2.5-flash", PermissionModeYOLO)
	a := &Agent{client: c, stopCh: make(chan struct{})}
	if _, err := chatTurn(t, c, []Message{{Role: "user", Content: "hi"}}); err != nil {
		t.Fatalf("turn: %v", err)
	}
	a.Shutdown()
	if fg.killCount() != 1 {
		t.Fatalf("kills after Shutdown = %d, want 1", fg.killCount())
	}
	antigravityRegistryMu.Lock()
	_, present := antigravityRegistry["ses-shutdown"]
	antigravityRegistryMu.Unlock()
	if present {
		t.Fatal("process still registered after Shutdown")
	}
}

func TestAntigravityRekeyAndSetSessionKillProcess(t *testing.T) {
	cases := []struct {
		name  string
		apply func(a *Agent, oldID, newID string)
	}{
		{"reset-id", func(a *Agent, oldID, newID string) { a.RekeySession(oldID, newID) }},
		{"new-session", func(a *Agent, _, newID string) { a.SetSessionID(newID) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			oldID := "ses-old-" + tc.name
			newID := "ses-new-" + tc.name
			log := &peerLog{}
			fg := installFakeGemini(t, scriptAgent(log, "sid-old", []string{"one"}, false), scriptAgent(log, "sid-new", []string{"two"}, false))
			c := newAntigravityTestClient(t, oldID, "gemini-2.5-flash", PermissionModeYOLO)
			a := &Agent{client: c}

			first, err := chatTurn(t, c, []Message{{Role: "user", Content: "first question"}})
			if err != nil {
				t.Fatalf("turn 1: %v", err)
			}
			tc.apply(a, oldID, newID)
			if fg.killCount() != 1 {
				t.Fatalf("kills after %s = %d, want 1", tc.name, fg.killCount())
			}
			antigravityRegistryMu.Lock()
			_, oldPresent := antigravityRegistry[oldID]
			antigravityRegistryMu.Unlock()
			if oldPresent {
				t.Fatalf("process still registered under the old id after %s", tc.name)
			}

			msg2, err := chatTurn(t, c, []Message{
				{Role: "user", Content: "first question"},
				{Role: "assistant", Content: first.Content},
				{Role: "user", Content: "second question"},
			})
			if err != nil {
				t.Fatalf("turn 2 after %s: %v", tc.name, err)
			}
			if msg2.Content != "two" {
				t.Fatalf("turn 2 content = %q", msg2.Content)
			}
			methods, prompts := log.snapshot()
			if !reflect.DeepEqual(methods, []string{"initialize", "session/new", "session/prompt", "initialize", "session/new", "session/prompt"}) {
				t.Fatalf("frames = %v, want a fresh handshake after %s", methods, tc.name)
			}
			if !strings.Contains(prompts[1], "User: first question") || !strings.Contains(prompts[1], "Current request:\nsecond question") {
				t.Fatalf("transcript not resent after %s:\n%s", tc.name, prompts[1])
			}
			if msg2.Notice != antigravityRestartNotice {
				t.Fatalf("notice after %s = %q", tc.name, msg2.Notice)
			}
		})
	}
}
