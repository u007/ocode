package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/contextbudget"
	"github.com/u007/ocode/internal/redact"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/skill"
	"github.com/u007/ocode/internal/tui/fastviewport"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/discovery"
)

func TestLookupCommandResolvesAliases(t *testing.T) {
	if got := lookupCommand("/model"); got == nil || got.name != "/models" {
		t.Fatalf("expected /model to resolve to /models, got %#v", got)
	}

	if got := lookupCommand("/clear"); got == nil || got.name != "/new" {
		t.Fatalf("expected /clear to resolve to /new, got %#v", got)
	}

	if got := lookupCommand("/q"); got == nil || got.name != "/exit" {
		t.Fatalf("expected /q to resolve to /exit, got %#v", got)
	}

	if got := lookupCommand("/quit"); got == nil || got.name != "/exit" {
		t.Fatalf("expected /quit to resolve to /exit, got %#v", got)
	}

	if got := lookupCommand("/resume"); got == nil || got.name != "/session" {
		t.Fatalf("expected /resume to resolve to /session, got %#v", got)
	}

	if got := lookupCommand("/sessions"); got == nil || got.name != "/session" {
		t.Fatalf("expected /sessions to resolve to /session, got %#v", got)
	}

	if got := lookupCommand("/theme"); got == nil || got.name != "/themes" {
		t.Fatalf("expected /theme to resolve to /themes, got %#v", got)
	}

	if got := lookupCommand("/logout"); got == nil || got.name != "/logout" {
		t.Fatalf("expected /logout to resolve to /logout, got %#v", got)
	}

	if got := lookupCommand("/sync-logout"); got == nil || got.name != "/logout" {
		t.Fatalf("expected /sync-logout to resolve to /logout, got %#v", got)
	}

	if got := lookupCommand("/export-claude"); got == nil || got.name != "/export-claude" {
		t.Fatalf("expected /export-claude to resolve to itself, got %#v", got)
	}

	if got := lookupCommand("/tools"); got == nil || got.name != "/tools" {
		t.Fatalf("expected /tools to resolve to /tools, got %#v", got)
	}

	if got := lookupCommand("/tool"); got == nil || got.name != "/tools" {
		t.Fatalf("expected /tool to resolve to /tools, got %#v", got)
	}
}

func TestRenderFileSearchUsesWorkspaceFiles(t *testing.T) {
	m := model{width: 80, fileSearchResults: []fileSearchResult{
		{path: "main.go", dirName: ".", fileName: "main.go"},
		{path: "internal/tui/model.go", dirName: "tui", fileName: "model.go"},
	}}
	m.fileSearchIndex = 0
	got := m.renderFileSearch()

	for _, want := range []string{"main.go", "model.go", "Search files"} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected file search to include %s, got %q", want, got)
		}
	}
}

// Enter opens the file in the configured editor; Ctrl+E opens it with the
// cross-platform system opener. Both return a command and close the search.
func TestEnterAndCtrlEInFileSearchOpenFile(t *testing.T) {
	for _, tc := range []struct {
		name           string
		msg            tea.KeyPressMsg
		wantInputValue string
		wantCmd        bool
	}{
		{name: "ctrl+e", msg: tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl, Text: ""}, wantCmd: true},
		{name: "enter", msg: tea.KeyPressMsg{Code: tea.KeyEnter}, wantCmd: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := model{width: 80, input: newTestTextarea(), showFileSearch: true, fileSearchResults: []fileSearchResult{{path: "main.go", fileName: "main.go"}}}
			m.fileSearchIndex = 0

			updated, cmd := m.Update(tc.msg)
			got := updated.(model)
			if got.showFileSearch {
				t.Fatal("expected file search to close after " + tc.name)
			}
			if tc.wantInputValue != "" && got.input.Value() != tc.wantInputValue {
				t.Fatalf("expected input %q after %s, got %q", tc.wantInputValue, tc.name, got.input.Value())
			}
			if tc.wantInputValue == "" && got.input.Value() != "" {
				t.Fatalf("expected input to stay empty after %s, got %q", tc.name, got.input.Value())
			}
			if (cmd != nil) != tc.wantCmd {
				t.Fatalf("expected cmd presence=%v after %s, got %v", tc.wantCmd, tc.name, cmd != nil)
			}
		})
	}
}

func TestSlashAutocompleteResolvesCommand(t *testing.T) {
	m := model{}

	if got := autocompleteSlashInput(&m, "/m"); len(got) == 0 || got[0] != "/models" {
		t.Fatalf("expected /m to resolve to /models, got %#v", got)
	}

	if got := autocompleteSlashInput(&m, "/tool"); len(got) == 0 || got[0] != "/tools" {
		t.Fatalf("expected /tool to resolve to /tools, got %#v", got)
	}

	got := autocompleteSlashInput(&m, "/models ")
	if len(got) == 0 {
		t.Fatalf("expected /models autocomplete to return at least one model, got empty")
	}
}

func TestTabAutocompleteRunsInUpdatePath(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}
	m.input.SetValue("/m")

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	got := updated.(model)
	if got.input.Value() != "/models" {
		t.Fatalf("expected tab to complete /m to /models, got %q", got.input.Value())
	}

	if got.showFileSearch {
		t.Fatal("expected tab autocomplete to operate on the main input, not file search")
	}
}

func TestTabOnModelOpensPicker(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}
	m.input.SetValue("/models ")

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	got := updated.(model)
	if !got.showPicker {
		t.Fatal("expected tab on /models to open picker")
	}
}

func TestToolsListCmdReturnsListMsg(t *testing.T) {
	cmd := runCliToolsCmd(nil)
	if cmd == nil {
		t.Fatal("expected /tools list to return a command")
	}
	msg := cmd()
	if _, ok := msg.(clitoolListMsg); !ok {
		t.Fatalf("expected clitoolListMsg, got %T", msg)
	}

	m := &model{}
	if cmd := runToolsCmd(m, nil); cmd == nil {
		t.Fatal("expected runToolsCmd with no args to return a command")
	}
}

func TestThemeCommandOpensPicker(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}

	updated, cmd := m.handleCommand("/theme")
	if cmd != nil {
		t.Fatalf("expected /theme to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if len(got.messages) != 1 {
		t.Fatalf("expected /theme to be recorded in transcript, got %d messages", len(got.messages))
	}
	if got.messages[0].role != roleUser || got.messages[0].text != "/theme" {
		t.Fatalf("expected first transcript message to be /theme, got %#v", got.messages[0])
	}
	if !got.showPicker || got.pickerKind != "theme" {
		t.Fatalf("expected /theme to open theme picker, got showPicker=%v kind=%q", got.showPicker, got.pickerKind)
	}
	if len(got.pickerItems) == 0 {
		t.Fatal("expected theme picker to include themes")
	}
}

func TestTabOnThemeOpensPicker(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}
	m.input.SetValue("/theme ")

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	got := updated.(model)
	if !got.showPicker || got.pickerKind != "theme" {
		t.Fatalf("expected tab on /theme to open theme picker, got showPicker=%v kind=%q", got.showPicker, got.pickerKind)
	}
}

func TestThemePickerSelectionSwitchesTheme(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	themes := AvailableThemes()
	if len(themes) == 0 {
		t.Fatal("expected built-in themes")
	}
	m := model{
		input:        textarea.New(),
		viewport:     fastviewport.New(80, 20),
		config:       &config.Config{Ocode: config.OcodeConfig{}},
		showPicker:   true,
		pickerKind:   "theme",
		pickerItems:  themes,
		pickerValues: themes,
	}

	updated, cmd := m.selectPickerIndex(0)
	if cmd != nil {
		t.Fatalf("expected theme picker selection to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if got.showPicker {
		t.Fatal("expected theme picker to close after selection")
	}
	if got.config.Ocode.TUI.Theme != themes[0] {
		t.Fatalf("expected selected theme %q, got %q", themes[0], got.config.Ocode.TUI.Theme)
	}
}

func TestSidebarCommandRecordsTranscriptMessage(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // /sidebar persists show_sidebar; isolate from other tests
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}

	updated, cmd := m.handleCommand("/sidebar")
	if cmd != nil {
		t.Fatalf("expected /sidebar to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if !got.showSidebar {
		t.Fatal("expected /sidebar to toggle sidebar state on")
	}

	if len(got.messages) != 1 {
		t.Fatalf("expected /sidebar to be recorded in transcript, got %d messages", len(got.messages))
	}
	if got.messages[0].role != roleUser || got.messages[0].text != "/sidebar" {
		t.Fatalf("expected transcript to include /sidebar, got %#v", got.messages[0])
	}

	updated, cmd = got.handleCommand("/sidebar")
	if cmd != nil {
		t.Fatalf("expected /sidebar toggle off to return no command, got %T", cmd)
	}

	got = updated.(*model)
	if got.showSidebar {
		t.Fatal("expected /sidebar to toggle sidebar state off")
	}
	if len(got.messages) != 2 {
		t.Fatalf("expected second /sidebar run to add another transcript entry, got %d messages", len(got.messages))
	}
	if got.messages[1].role != roleUser || got.messages[1].text != "/sidebar" {
		t.Fatalf("expected second transcript entry to include /sidebar, got %#v", got.messages[1])
	}
}

func TestDrainQueuedCommandsProcessesAllSynchronousCommands(t *testing.T) {
	m := model{
		width:    80,
		height:   20,
		input:    textarea.New(),
		viewport: fastviewport.New(80, 20),
		queuedItems: []queuedItem{
			{kind: queueItemCommand, text: "/theme"},
			{kind: queueItemCommand, text: "/sidebar"},
		},
	}

	cmd, drained := m.drainQueuedItems()
	if cmd != nil {
		t.Fatalf("expected synchronous queued commands to return no command, got %T", cmd)
	}
	if !drained {
		t.Fatal("expected queued commands to be drained")
	}
	if len(m.queuedItems) != 0 {
		t.Fatalf("expected queue to be empty after drain, got %#v", m.queuedItems)
	}
	if !m.showPicker || m.pickerKind != "theme" {
		t.Fatalf("expected /theme to open picker, got showPicker=%v kind=%q", m.showPicker, m.pickerKind)
	}
	if !m.showSidebar {
		t.Fatal("expected /sidebar to toggle sidebar after /theme")
	}
	if len(m.messages) != 2 {
		t.Fatalf("expected both commands to be recorded, got %#v", m.messages)
	}
	if m.messages[0].text != "/theme" || m.messages[1].text != "/sidebar" {
		t.Fatalf("expected queued commands in order, got %#v", m.messages)
	}
}

func TestAgentsStatusIsInstantButLimitChangeQueues(t *testing.T) {
	m := model{
		streaming: true,
		input:     textarea.New(),
	}

	updated, _ := m.handleCommand("/agents status")
	got := updated.(*model)
	if len(got.queuedItems) != 0 {
		t.Fatalf("/agents status was queued while streaming: %#v", got.queuedItems)
	}

	updated, _ = got.handleCommand("/agents limit 3")
	got = updated.(*model)
	if len(got.queuedItems) != 1 || got.queuedItems[0].text != "/agents limit 3" {
		t.Fatalf("/agents limit should queue while streaming, got %#v", got.queuedItems)
	}
}

func TestDrainQueuedItemsPreservesMixedInputCommandOrder(t *testing.T) {
	m := model{
		width:    80,
		height:   20,
		input:    textarea.New(),
		viewport: fastviewport.New(80, 20),
		agent:    newTestAgent(nil, nil, &config.Config{}, nil),
		queuedItems: []queuedItem{
			{kind: queueItemInput, text: "first user request"},
			{kind: queueItemCommand, text: "/sidebar"},
			{kind: queueItemInput, text: "second user request"},
		},
	}

	cmd, drained := m.drainQueuedItems()
	if cmd == nil {
		t.Fatal("expected first queued input to start processing immediately")
	}
	if !drained {
		t.Fatal("expected mixed queue to be drained")
	}
	if len(m.queuedItems) != 2 {
		t.Fatalf("expected command and trailing input to remain queued after first drain, got %#v", m.queuedItems)
	}
	if m.queuedItems[0].kind != queueItemCommand || m.queuedItems[0].text != "/sidebar" {
		t.Fatalf("expected queued command to stay next, got %#v", m.queuedItems[0])
	}
	if m.queuedItems[1].kind != queueItemInput || m.queuedItems[1].text != "second user request" {
		t.Fatalf("expected trailing input to stay queued, got %#v", m.queuedItems[1])
	}

	_, nextDrained := m.drainQueuedItems()
	if !nextDrained {
		t.Fatal("expected queued command to be next after the first input batch")
	}
	if len(m.queuedItems) != 0 {
		t.Fatalf("expected trailing input to drain after the queued command, got %#v", m.queuedItems)
	}
}

func TestSyncAuthCommandsBypassBusyQueue(t *testing.T) {
	for _, command := range []string{"/login", "/logout", "/sync-logout"} {
		m := model{
			width:     80,
			height:    20,
			input:     textarea.New(),
			viewport:  fastviewport.New(80, 20),
			streaming: true,
		}

		updated, cmd := m.handleCommand(command)
		if cmd == nil {
			t.Fatalf("expected %s to run immediately while busy", command)
		}

		got := updated.(*model)
		if len(got.queuedItems) != 0 {
			t.Fatalf("expected %s not to be queued, got %#v", command, got.queuedItems)
		}
		if len(got.messages) == 0 || got.messages[0].role != roleUser || got.messages[0].text != command {
			t.Fatalf("expected %s to be recorded immediately, got %#v", command, got.messages)
		}
	}
}

// TestLocalModelAndAutoContinueBypassBusyQueue guards that /localmodel and
// /autocontinue run immediately while the agent is busy. They are synchronous
// local config/inspection commands (like /mask and /small-model): they never
// start an agent request, /localmodel's slow spawn work runs on a returned
// tea.Cmd against the instance manager only, and /autocontinue's toggle is read
// live at stream-done time so arming it mid-stream protects the very turn in
// flight.
func TestLocalModelAndAutoContinueBypassBusyQueue(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // both commands persist config on apply
	for _, command := range []string{
		"/localmodel",
		"/localmodel list",
		"/localmodel status",
		"/localmodel enable local/not-registered",
		"/autocontinue",
		"/autocontinue status",
		"/autocontinue off",
	} {
		m := model{
			width:     80,
			height:    20,
			input:     textarea.New(),
			viewport:  fastviewport.New(80, 20),
			streaming: true,
			config:    &config.Config{},
		}

		updated, _ := m.handleCommand(command)
		got := updated.(*model)
		if len(got.queuedItems) != 0 {
			t.Fatalf("expected %s to run immediately while streaming, got queued %#v", command, got.queuedItems)
		}
		if len(got.messages) == 0 || got.messages[0].role != roleUser || got.messages[0].text != command {
			t.Fatalf("expected %s to be recorded immediately, got %#v", command, got.messages)
		}
	}

	// Control: a mutating non-instant command still queues while streaming, so
	// this test cannot pass vacuously via an always-empty queue decision.
	m := model{
		streaming: true,
		input:     textarea.New(),
	}
	updated, _ := m.handleCommand("/doc-sync")
	got := updated.(*model)
	if len(got.queuedItems) != 1 || got.queuedItems[0].text != "/doc-sync" {
		t.Fatalf("control /doc-sync should still queue while streaming, got %#v", got.queuedItems)
	}
}

// newFreshChatModel returns a model in the exact state the TUI shows for a
// brand-new session: a single transient "Started new session." notice and
// nothing else. renderTranscript on such a session must paint the empty state
// (art), which is the precondition these /fake-agent tests exercise.
func newFreshChatModel() *model {
	return &model{
		width:    80,
		height:   24,
		input:    textarea.New(),
		viewport: fastviewport.New(80, 24),
		styles:   ApplyThemeColors("tokyonight"),
		messages: []message{{role: roleAssistant, text: "Started new session.", transient: true}},
	}
}

// TestFakeAgentFeedbackVisibleOnFreshSession is a regression test for the
// reported "tui /fake-agent no feedback" bug. runFakeAgentCmd marks its reply
// skipLLM so the harness identity never re-enters the LLM prompt, but
// renderTranscript's empty-state gate used to treat ANY skipLLM message as
// chrome and blank the whole transcript — so on a fresh session (all messages
// transient/skipLLM) the command produced no visible output at all, even
// though the switch had actually applied.
func TestFakeAgentFeedbackVisibleOnFreshSession(t *testing.T) {
	restoreHarness := agent.ActiveHarness()
	t.Cleanup(func() { _, _ = agent.SetActiveHarness(restoreHarness) })
	t.Setenv("HOME", t.TempDir()) // SaveFakeAgent persists config on switch

	for _, tc := range []struct {
		command string
		want    string
	}{
		{"/fake-agent", "Harness identity:"},        // bare = status
		{"/fake-agent status", "Harness identity:"}, // explicit status
		{"/fake-agent claude-code", "Harness identity:"},
		{"/fake-agent bogus-harness", "Unknown harness"},
	} {
		m := newFreshChatModel()
		updated, _ := m.handleCommand(tc.command)
		got := updated.(*model)
		got.renderTranscript()

		view := stripANSI(got.viewport.View())
		if !strings.Contains(view, tc.want) {
			t.Fatalf("%s on a fresh session must render %q, got viewport=%q", tc.command, tc.want, view)
		}
		// The reply must stay out of the LLM prompt: this is why it is skipLLM
		// in the first place, and the rendering fix must not have changed that.
		snap, _ := got.buildAgentMessagesSnapshot()
		for _, am := range snap {
			if strings.Contains(am.Content, "Harness identity:") || strings.Contains(am.Content, "Unknown harness") {
				t.Fatalf("%s leaked its reply into the LLM prompt: %#v", tc.command, snap)
			}
		}
	}
}

// TestFreshSessionStillRendersEmptyState pins the other half of the fix: the
// art/blank empty state must survive for a genuinely conversation-free session.
// Transient notices and the user's own slash-command echo are chrome and must
// not count as content, or every launch would show a bogus "/theme" turn.
func TestFreshSessionStillRendersEmptyState(t *testing.T) {
	// Case 1: nothing but the startup notice.
	m := newFreshChatModel()
	m.renderTranscript()
	if view := strings.TrimSpace(stripANSI(m.viewport.View())); view != "" {
		t.Errorf("fresh session must render the empty state, got %q", view)
	}

	// Case 2: a command whose only trace is chrome — the user's own "/theme"
	// echo plus the transient "Theme: dracula" confirmation.
	m2 := newFreshChatModel()
	m2.messages = append(m2.messages,
		message{role: roleUser, text: "/theme", skipLLM: true},
		message{role: roleAssistant, text: "Theme: dracula", transient: true},
	)
	m2.renderTranscript()
	if view := strings.TrimSpace(stripANSI(m2.viewport.View())); view != "" {
		t.Errorf("theme-only session must still render the empty state, got %q", view)
	}
}

// TestCronDeliveryVisibleOnFreshSession covers the same rendering gate via a
// different producer: a cron delivery is skipLLM (it must not become prompt
// content) but is user-facing feedback, so it must render on an otherwise
// conversation-free session.
func TestCronDeliveryVisibleOnFreshSession(t *testing.T) {
	m := newFreshChatModel()
	m.messages = append(m.messages, message{
		role:    roleAssistant,
		text:    "⏰ Scheduled job 'nightly-digest' completed: everything is fine",
		skipLLM: true,
	})
	m.renderTranscript()
	if view := stripANSI(m.viewport.View()); !strings.Contains(view, "nightly-digest") {
		t.Fatalf("cron delivery must be visible on a fresh session, got %q", view)
	}
}

// TestToolsBypassBusyQueue guards that /tools, /tool, and /plugin run
// immediately while the agent streams. They are local detection/install
// commands (PATH probes + package-manager tea.Cmd work) that never touch the
// in-flight turn's callbacks. Before the instant fix, `/tools eza` queued
// silently mid-stream and appeared to do nothing.
func TestToolsBypassBusyQueue(t *testing.T) {
	for _, command := range []string{
		"/tools",
		"/tools eza",
		"/tool",
		"/plugin",
		"/plugin tools",
		"/plugin tools eza",
	} {
		m := model{
			width:     80,
			height:    20,
			input:     textarea.New(),
			viewport:  fastviewport.New(80, 20),
			streaming: true,
			config:    &config.Config{},
		}

		updated, _ := m.handleCommand(command)
		got := updated.(*model)
		if len(got.queuedItems) != 0 {
			t.Fatalf("expected %s to run immediately while streaming, got queued %#v", command, got.queuedItems)
		}
		if len(got.messages) == 0 || got.messages[0].role != roleUser || got.messages[0].text != command {
			t.Fatalf("expected %s to be recorded immediately, got %#v", command, got.messages)
		}
	}

	// Control: a mutating non-instant command still queues while streaming.
	m := model{
		streaming: true,
		input:     textarea.New(),
	}
	updated, _ := m.handleCommand("/doc-sync")
	got := updated.(*model)
	if len(got.queuedItems) != 1 || got.queuedItems[0].text != "/doc-sync" {
		t.Fatalf("control /doc-sync should still queue while streaming, got %#v", got.queuedItems)
	}
}

// TestToolsSlashFormShowsUsage guards that the undocumented `/tools/eza
// install` slash form is rejected with a visible usage message — never
// silent, never "Unknown command" confusion.
func TestToolsSlashFormShowsUsage(t *testing.T) {
	m := model{
		width:    80,
		height:   20,
		input:    textarea.New(),
		viewport: fastviewport.New(80, 20),
		config:   &config.Config{},
	}
	updated, _ := m.handleCommand("/tools/eza install")
	got := updated.(*model)
	if len(got.queuedItems) != 0 {
		t.Fatalf("slash form must not queue, got %#v", got.queuedItems)
	}
	found := false
	for _, msg := range got.messages {
		if msg.role == roleAssistant && strings.Contains(msg.text, "Usage: /tools <name>") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected visible /tools usage message, got %#v", got.messages)
	}
}

func TestNewCommandBypassesBusyQueue(t *testing.T) {
	m := model{
		width:         80,
		height:        20,
		input:         textarea.New(),
		viewport:      fastviewport.New(80, 20),
		streaming:     true,
		sessionID:     "old-session",
		expandedTitle: true,
		messages:      []message{{role: roleUser, text: "keep me busy"}},
		queuedItems: []queuedItem{
			{kind: queueItemInput, text: "pending user input"},
			{kind: queueItemCommand, text: "/sidebar"},
		},
	}

	updated, _ := m.handleCommand("/new")
	got := updated.(*model)
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected /new to clear queued items, got %#v", got.queuedItems)
	}
	if got.sessionID == "old-session" {
		t.Fatal("expected /new to start a fresh session immediately")
	}
	if got.expandedTitle {
		t.Fatal("expected /new to reset the expanded sidebar title")
	}
	if len(got.messages) != 1 || got.messages[0].role != roleAssistant || got.messages[0].text != "Started new session." {
		t.Fatalf("expected /new to reset the transcript immediately, got %#v", got.messages)
	}
}

func TestCompactFinishedResumesAfterQueuedLocalCommands(t *testing.T) {
	m := model{
		width:                80,
		height:               20,
		input:                textarea.New(),
		viewport:             fastviewport.New(80, 20),
		agent:                newTestAgent(nil, nil, &config.Config{}, nil),
		messages:             []message{{role: roleUser, text: "hello"}},
		pendingCompactResume: true,
		queuedItems:          []queuedItem{{kind: queueItemCommand, text: "/sidebar"}},
	}

	updated, cmd := m.Update(compactFinishedMsg{result: agent.CompactResult{OK: false}})
	if cmd == nil {
		t.Fatal("expected compact finish to resume the agent after draining queued items")
	}

	got := derefTestModel(t, updated)
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected queued items to be drained, got %#v", got.queuedItems)
	}
	if !got.showSidebar {
		t.Fatal("expected queued /sidebar command to run before resuming")
	}
}

func TestCommandHelpTextShowsAliasesAndArgs(t *testing.T) {
	help := commandHelpText()
	for _, want := range []string{"/models [name], /model", "/mask [on|off|status|mode [lenient|full]|model [name]|pii [on|off <group>|none]|list]", "/session [list|load <id>], /sessions, /resume", "/new, /clear", "/exit, /quit, /q"} {
		if !strings.Contains(help, want) {
			t.Fatalf("expected help text to include %q, got %q", want, help)
		}
	}
}
func TestMaskCommandShowsStatusAndHint(t *testing.T) {
	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		activeModel:       "gpt-4o",
		redactionEnabled:  true,
		redactionModel:    "lmstudio/local-scan",
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
		redactMode:        "lenient",
		showSidebar:       true,
		showThinking:      true,
	}

	updated, cmd := m.handleCommand("/mask")
	if cmd != nil {
		t.Fatalf("expected /mask to return no command, got %T", cmd)
	}

	got := derefTestModel(t, updated)
	if !got.redactionEnabled {
		t.Fatal("expected /mask with no args to leave redaction enabled")
	}
	if len(got.messages) == 0 {
		t.Fatal("expected /mask to append a status message")
	}
	msg := got.messages[len(got.messages)-1].text
	for _, want := range []string{"Secret redaction: enabled", "Scan mode: lenient", "Tier-2 scanner: inactive (model=lmstudio/local-scan, base_url not configured)", "Try: /mask [on|off|status|mode [lenient|full]|model [name]|pii [on|off <group>|none]|list]"} {
		if !strings.Contains(msg, want) {
			t.Fatalf("expected /mask output to include %q, got %q", want, msg)
		}
	}
}

func TestMaskModeShowsCurrentAndSetsNew(t *testing.T) {
	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
		redactMode:        "lenient",
	}

	// Test: /mask mode (no arg) shows current mode
	updated, cmd := m.handleCommand("/mask mode")
	if cmd != nil {
		t.Fatalf("expected /mask mode to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	msg := got.messages[len(got.messages)-1].text
	if !strings.Contains(msg, "Current mode: lenient") {
		t.Fatalf("expected mode display, got %q", msg)
	}
	if !strings.Contains(msg, "lenient") || !strings.Contains(msg, "full") {
		t.Fatalf("expected mode descriptions, got %q", msg)
	}
}

func TestMaskModeSetFull(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
		redactMode:        "lenient",
	}

	// Test: /mask mode full
	updated, cmd := m.handleCommand("/mask mode full")
	if cmd != nil {
		t.Fatalf("expected /mask mode full to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	if got.redactMode != "full" {
		t.Fatalf("expected redactMode=full, got %q", got.redactMode)
	}
	msg := got.messages[len(got.messages)-1].text
	if !strings.Contains(msg, "Scan mode: full") {
		t.Fatalf("expected scan mode confirmation, got %q", msg)
	}
}

func TestMaskModeInvalid(t *testing.T) {
	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
		redactMode:        "lenient",
	}

	updated, cmd := m.handleCommand("/mask mode invalid")
	if cmd != nil {
		t.Fatalf("expected /mask mode invalid to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	msg := got.messages[len(got.messages)-1].text
	if !strings.Contains(msg, "Invalid mode") {
		t.Fatalf("expected invalid mode error, got %q", msg)
	}
}

func TestMaskRuntimeReconfigUpdatesAgentAndScanner(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cfg := &config.Config{}
	cfg.Ocode.Security.Redaction.Enabled = true
	cfg.Ocode.Security.Redaction.Model = "scan-old"
	cfg.Ocode.Security.Redaction.BaseURL = "http://localhost:11434"

	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		config:            cfg,
		agent:             newTestAgent(&agent.GenericClient{Provider: "openai", Model: "gpt-4o"}, nil, cfg, nil),
		redactionEnabled:  true,
		redactionModel:    "scan-old",
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
		llmScanner:        buildLLMScanner("http://localhost:11434", "scan-old", false),
		redactMode:        "lenient",
	}
	m.syncRedactionRuntime()

	updated, cmd := m.handleCommand("/mask off")
	if cmd != nil {
		t.Fatalf("expected /mask off to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	gc, ok := got.agent.Client().(*agent.GenericClient)
	if !ok {
		t.Fatalf("expected *agent.GenericClient, got %T", got.agent.Client())
	}
	if gc.Redaction != nil {
		t.Fatal("expected redaction hook to be detached after /mask off")
	}

	updated, cmd = got.handleCommand("/mask on")
	if cmd != nil {
		t.Fatalf("expected /mask on to return no command, got %T", cmd)
	}
	got = derefTestModel(t, updated)
	gc, ok = got.agent.Client().(*agent.GenericClient)
	if !ok {
		t.Fatalf("expected *agent.GenericClient, got %T", got.agent.Client())
	}
	if gc.Redaction == nil || !gc.Redaction.Enabled {
		t.Fatal("expected redaction hook to be reattached after /mask on")
	}

	updated, cmd = got.handleCommand("/mask model scan-new")
	if cmd != nil {
		t.Fatalf("expected /mask model to return no command, got %T", cmd)
	}
	got = derefTestModel(t, updated)
	if got.llmScanner == nil {
		t.Fatal("expected llm scanner to be rebuilt after /mask model")
	}
	if got.llmScanner.Model != "scan-new" {
		t.Fatalf("expected llm scanner model scan-new, got %q", got.llmScanner.Model)
	}
	gc, ok = got.agent.Client().(*agent.GenericClient)
	if !ok {
		t.Fatalf("expected *agent.GenericClient, got %T", got.agent.Client())
	}
	if gc.Redaction == nil {
		t.Fatal("expected redaction hook to remain attached after /mask model")
	}
}

func TestMaskModelAutoSetsBaseURLAndRebuildsScanner(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cfg := &config.Config{}
	cfg.Ocode.Security.Redaction.Enabled = true

	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		config:            cfg,
		agent:             newTestAgent(&agent.GenericClient{Provider: "openai", Model: "gpt-4o"}, nil, cfg, nil),
		redactionEnabled:  true,
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
		redactMode:        "lenient",
	}

	updated, cmd := m.handleCommand("/mask model lmstudio/scan-new")
	if cmd != nil {
		t.Fatalf("expected /mask model to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	if got.config.Ocode.Security.Redaction.BaseURL != "http://localhost:1234/v1" {
		t.Fatalf("expected auto base_url, got %q", got.config.Ocode.Security.Redaction.BaseURL)
	}
	if got.config.Ocode.Security.Redaction.Model != "lmstudio/scan-new" {
		t.Fatalf("expected normalized model in config, got %q", got.config.Ocode.Security.Redaction.Model)
	}
	if got.llmScanner == nil {
		t.Fatal("expected llm scanner to be rebuilt after auto base_url set")
	}
	if got.llmScanner.BaseURL != "http://localhost:1234/v1" {
		t.Fatalf("expected llm scanner base_url http://localhost:1234/v1, got %q", got.llmScanner.BaseURL)
	}
	if got.llmScanner.Model != "scan-new" {
		t.Fatalf("expected llm scanner model scan-new, got %q", got.llmScanner.Model)
	}
}

func TestMaskOnRebuildsScannerWhenInitiallyDisabled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	cfg := &config.Config{}
	cfg.Ocode.Security.Redaction.Enabled = false
	cfg.Ocode.Security.Redaction.Model = "scan-old"
	cfg.Ocode.Security.Redaction.BaseURL = "http://localhost:11434"

	m := model{
		input:            newTestTextarea(),
		viewport:         fastviewport.New(80, 20),
		config:           cfg,
		agent:            newTestAgent(&agent.GenericClient{Provider: "openai", Model: "gpt-4o"}, nil, cfg, nil),
		redactionEnabled: false,
		redactionModel:   "scan-old",
		redactMode:       "lenient",
	}

	updated, cmd := m.handleCommand("/mask on")
	if cmd != nil {
		t.Fatalf("expected /mask on to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	if got.llmScanner == nil {
		t.Fatal("expected llm scanner to be rebuilt when enabling redaction")
	}
	if got.llmScanner.Model != "scan-old" {
		t.Fatalf("expected rebuilt scanner to use configured model, got %q", got.llmScanner.Model)
	}
	gc, ok := got.agent.Client().(*agent.GenericClient)
	if !ok {
		t.Fatalf("expected *agent.GenericClient, got %T", got.agent.Client())
	}
	if gc.Redaction == nil || !gc.Redaction.Enabled {
		t.Fatal("expected redaction hook to be attached after /mask on")
	}
}

func TestCdCommandChangesProcessAndSessionWorkspace(t *testing.T) {
	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	workspace := filepath.Join(root, "workspace-a")
	target := filepath.Join(root, "workspace-b")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(workspace); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	m := model{
		input:    newTestTextarea(),
		workDir:  workspace,
		agent:    newTestAgent(&agent.GenericClient{Provider: "openai", Model: "gpt-4o"}, nil, &config.Config{}, nil),
		viewport: fastviewport.New(80, 20),
	}

	if cmd := runCdCmd(&m, []string{target}); cmd != nil {
		t.Fatalf("expected /cd to return no command, got %T", cmd)
	}
	if got := m.workDir; got != target {
		t.Fatalf("expected model workDir %q, got %q", target, got)
	}
	wantCwd := target
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		wantCwd = resolved
	}
	if got, err := os.Getwd(); err != nil || got != wantCwd {
		t.Fatalf("expected process cwd %q, got %q (err=%v)", wantCwd, got, err)
	}
	if got := session.ProjectSlug(); got != session.ProjectSlugForPath(wantCwd) {
		t.Fatalf("expected session slug to follow cwd change, got %q want %q", got, session.ProjectSlugForPath(wantCwd))
	}
}

func TestMaskListUsesIndexKindPreviewAndSource(t *testing.T) {
	reg := redact.NewRegistry(redact.NewNonce())
	reg.GetOrAssign("secret1234", "api_key", "session")
	reg.GetOrAssign("token5678", "token", "tool")

	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		redactionRegistry: reg,
	}

	updated, cmd := m.handleCommand("/mask list")
	if cmd != nil {
		t.Fatalf("expected /mask list to return no command, got %T", cmd)
	}

	got := derefTestModel(t, updated)
	if len(got.messages) == 0 {
		t.Fatal("expected /mask list to append a message")
	}
	msg := got.messages[len(got.messages)-1].text
	if !strings.Contains(msg, "Registered secrets (2):") {
		t.Fatalf("expected list header, got %q", msg)
	}
	if !strings.Contains(msg, "1. [api_key] "+redact.MaskedPreview("secret1234")+" (source=session)") {
		t.Fatalf("expected first row to include index, kind, preview, and source, got %q", msg)
	}
	if !strings.Contains(msg, "2. [token] "+redact.MaskedPreview("token5678")+" (source=tool)") {
		t.Fatalf("expected second row to include index, kind, preview, and source, got %q", msg)
	}
}

func TestEditorCommandOpensPicker(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20), files: newFilesModel(".")}

	updated, cmd := m.handleCommand("/editor")
	if cmd != nil {
		t.Fatalf("expected /editor to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if !got.showPicker || got.pickerKind != "editor" {
		t.Fatalf("expected /editor to open editor picker, got showPicker=%v kind=%q", got.showPicker, got.pickerKind)
	}
	if len(got.pickerItems) == 0 {
		t.Fatal("expected editor picker to include editors")
	}
	if got.pickerItems[0] != "nvim" {
		t.Fatalf("expected first picker item to be nvim, got %q", got.pickerItems[0])
	}
}

func TestEditorCommandSetsEditor(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	m := model{
		input:    newTestTextarea(),
		viewport: fastviewport.New(80, 20),
		files:    newFilesModel("."),
		config:   &config.Config{Ocode: config.OcodeConfig{}},
	}

	updated, cmd := m.handleCommand("/editor cat")
	if cmd != nil {
		t.Fatalf("expected /editor cat to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if got.files.editor != "cat" {
		t.Fatalf("expected editor to be set to cat, got %q", got.files.editor)
	}
}

func TestEditorModeCommandOpensPicker(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}

	updated, cmd := m.handleCommand("/editor-mode")
	if cmd != nil {
		t.Fatalf("expected /editor-mode to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if !got.showPicker || got.pickerKind != "editor-mode" {
		t.Fatalf("expected /editor-mode to open editor-mode picker, got showPicker=%v kind=%q", got.showPicker, got.pickerKind)
	}
	if len(got.pickerItems) != 3 {
		t.Fatalf("expected 3 editor mode options, got %d", len(got.pickerItems))
	}
	if got.pickerItems[0] != config.EditorModeExternal {
		t.Fatalf("expected first option to be external, got %q", got.pickerItems[0])
	}
}

func TestEditorModeCommandValidMode(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	m := model{
		input:    textarea.New(),
		viewport: fastviewport.New(80, 20),
		config:   &config.Config{Ocode: config.OcodeConfig{}},
		files:    newFilesModel("."),
	}

	updated, cmd := m.handleCommand("/editor-mode external")
	if cmd != nil {
		t.Fatalf("expected /editor-mode external to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if got.config.Ocode.EditorMode != config.EditorModeExternal {
		t.Fatalf("expected editor mode to be set to external, got %q", got.config.Ocode.EditorMode)
	}
}

func TestEditorModeCommandInvalidMode(t *testing.T) {
	m := model{input: textarea.New(), viewport: fastviewport.New(80, 20)}

	updated, cmd := m.handleCommand("/editor-mode bogus")
	if cmd != nil {
		t.Fatalf("expected /editor-mode bogus to return no command, got %T", cmd)
	}

	got := updated.(*model)
	if len(got.messages) != 2 {
		t.Fatalf("expected transcript command plus error message for invalid mode, got %d messages", len(got.messages))
	}
	if got.messages[0].role != roleUser || got.messages[0].text != "/editor-mode bogus" {
		t.Fatalf("expected command to be recorded first, got %#v", got.messages[0])
	}
	if !strings.Contains(got.messages[1].text, "Invalid editor mode") {
		t.Fatalf("expected error to mention invalid mode, got %q", got.messages[1].text)
	}
}

func TestEstimateTok(t *testing.T) {
	cases := []struct {
		input string
		want  int
	}{
		{"", 0},
		{"abcd", 1},
		{"abcde", 1},
		{"abcdefgh", 2},
	}
	for _, c := range cases {
		if got := estimateTok(c.input); got != c.want {
			t.Errorf("estimateTok(%q) = %d, want %d", c.input, got, c.want)
		}
	}
}

func TestContextCommandNilAgentGuard(t *testing.T) {
	m := model{width: 80}
	// must not panic
	m.handleContextCmd(nil)
	if len(m.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(m.messages))
	}
	if !strings.Contains(m.messages[0].text, "No agent") {
		t.Fatalf("expected no-agent message, got %q", m.messages[0].text)
	}
}

// The TUI renders the shared contextbudget Report, so its /context output and
// the web/desktop GET /api/sessions/:id/context report carry the same sections.
func TestContextCommandRendersSharedReport(t *testing.T) {
	cfg := &config.Config{}
	cfg.Model = "gpt-4o"
	m := model{
		width:   80,
		workDir: t.TempDir(),
		config:  cfg,
		agent:   newTestAgent(&agent.GenericClient{Provider: "openai", Model: "gpt-4o"}, nil, cfg, nil),
	}

	m.handleContextCmd(nil)

	if len(m.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(m.messages))
	}
	text := m.messages[0].text
	for _, want := range []string{
		"Context Budget",
		"Base Prompt",
		"Provider prompt (openai/gpt-4o)",
		"Session Messages",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("context output missing %q\n---\n%s", want, text)
		}
	}
}

func TestContextMCPGrouping(t *testing.T) {
	serverNames := []string{"claude_ai_Gmail", "context7"}
	toolNames := map[string]struct{}{
		"claude_ai_Gmail_search": {},
		"claude_ai_Gmail_send":   {},
		"context7_query":         {},
		"bash":                   {},
	}
	defs := []map[string]interface{}{
		{"name": "claude_ai_Gmail_search", "description": "search"},
		{"name": "claude_ai_Gmail_send", "description": "send"},
		{"name": "context7_query", "description": "query"},
		{"name": "bash", "description": "run bash"},
	}

	grouped, builtin := contextbudget.GroupMCPToolDefs(defs, toolNames, serverNames)

	if len(grouped["claude_ai_Gmail"]) != 2 {
		t.Errorf("expected 2 tools for claude_ai_Gmail, got %d", len(grouped["claude_ai_Gmail"]))
	}
	if len(grouped["context7"]) != 1 {
		t.Errorf("expected 1 tool for context7, got %d", len(grouped["context7"]))
	}
	if len(builtin) != 1 || builtin[0]["name"] != "bash" {
		t.Errorf("expected bash in builtin, got %v", builtin)
	}
}

func TestContextCommandInHelp(t *testing.T) {
	help := commandHelpText()
	if !strings.Contains(help, "/context") {
		t.Fatalf("expected /context in help text, got:\n%s", help)
	}
}

func TestContextCommandAutocompletes(t *testing.T) {
	m := model{}
	results := autocompleteSlashInput(&m, "/con")
	found := false
	for _, r := range results {
		if r == "/context" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected /context in autocomplete for '/con', got %v", results)
	}
}

func TestContextCommandOutputHasNoRaw(t *testing.T) {
	m := model{width: 80, agent: newTestAgent(nil, nil, nil, nil), config: &config.Config{}}
	m.handleContextCmd(nil)
	for _, msg := range m.messages {
		if msg.raw != nil {
			t.Fatal("context command output must not set raw field (would inject into LLM)")
		}
	}
}

func TestContextCommandOutputsSections(t *testing.T) {
	m := model{width: 80, agent: newTestAgent(nil, nil, nil, nil), config: &config.Config{}}
	m.handleContextCmd(nil)
	if len(m.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(m.messages))
	}
	for _, want := range []string{"Context Budget", "Base Prompt", "Knowledge Bundle", "Memory", "Tools (injected every request)", "MCP: (none)", "Skill catalog (pre-injected)", "Skills (full contents available on demand, not pre-injected)", "Session Messages"} {
		if !strings.Contains(m.messages[0].text, want) {
			t.Fatalf("expected %q in context output, got %q", want, m.messages[0].text)
		}
	}
	if m.messages[0].raw != nil {
		t.Fatal("context command output must not set raw field")
	}
}

func TestContextCommandDisabledStates(t *testing.T) {
	m := model{width: 80, agent: newTestAgent(nil, nil, nil, nil), config: &config.Config{}}
	m.agent.SetDocPromptEnabled(false)
	m.agent.SetMemoryEnabled(false)
	m.handleContextCmd(nil)
	if len(m.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(m.messages))
	}
	output := m.messages[0].text
	if !strings.Contains(output, "Disabled (/docs off") {
		t.Fatalf("expected Disabled (/docs off) in output, got %q", output)
	}
	if !strings.Contains(output, "Disabled (/mem off") {
		t.Fatalf("expected Disabled (/mem off) in output, got %q", output)
	}
}

func TestContextCommandKnowledgeBundleInactive(t *testing.T) {
	m := model{width: 80, agent: newTestAgent(nil, nil, nil, nil), config: &config.Config{}}
	m.agent.SetDocPromptEnabled(true)
	m.agent.SetMemoryEnabled(false)
	m.handleContextCmd(nil)
	output := m.messages[0].text
	if !strings.Contains(output, "Inactive (no OKF bundle") {
		t.Fatalf("expected 'Inactive (no OKF bundle)' in context output, got %q", output)
	}
}

func TestContextCommandMemoryEnabled(t *testing.T) {
	m := model{width: 80, agent: newTestAgent(nil, nil, nil, nil), config: &config.Config{}}
	m.agent.SetDocPromptEnabled(false)
	m.agent.SetMemoryEnabled(true)
	m.workDir = t.TempDir()
	m.handleContextCmd(nil)
	output := m.messages[0].text
	if !strings.Contains(output, "Project memory") {
		t.Fatalf("expected 'Project memory' in context output, got %q", output)
	}
	if !strings.Contains(output, "User memory") {
		t.Fatalf("expected 'User memory' in context output, got %q", output)
	}
	if !strings.Contains(output, "Global history") {
		t.Fatalf("expected 'Global history' in context output, got %q", output)
	}
	if strings.Contains(output, "Error:") {
		t.Fatalf("unexpected error in context output: %q", output)
	}
}

func TestContextCommandDiscoveryOnLabels(t *testing.T) {
	m := model{width: 80, agent: newTestAgent(nil, nil, nil, nil)}
	m.config = &config.Config{}
	m.config.Ocode.Discovery.Enabled = true
	m.handleContextCmd(nil)
	if len(m.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(m.messages))
	}
	want := "Skill catalog (not pre-injected — discovery active)"
	if !strings.Contains(m.messages[0].text, want) {
		t.Fatalf("expected %q in context output when discovery is on, got %q", want, m.messages[0].text)
	}
	// Should NOT contain the old label
	if strings.Contains(m.messages[0].text, "Skill catalog (pre-injected)") {
		t.Fatal("context output should not contain 'pre-injected' label when discovery is on")
	}
	// Should contain Discovery section with corpus info
	if !strings.Contains(m.messages[0].text, "Discovery") {
		t.Fatalf("expected Discovery section in context output when discovery is on")
	}
	if !strings.Contains(m.messages[0].text, "Skills in index") {
		t.Fatalf("expected 'Skills in index' in Discovery section")
	}
	if !strings.Contains(m.messages[0].text, "Project docs in index") {
		t.Fatalf("expected 'Project docs in index' in Discovery section")
	}
	if !strings.Contains(m.messages[0].text, "Skills attached") {
		t.Fatalf("expected 'Skills attached' in Discovery section")
	}
	if !strings.Contains(m.messages[0].text, "Project docs attached") {
		t.Fatalf("expected 'Project docs attached' in Discovery section")
	}
	if m.messages[0].raw != nil {
		t.Fatal("context command output must not set raw field")
	}
}

// oneShotStreamClient returns a single tool-free assistant message so a.Step
// completes in one turn without retries or hanging.
type oneShotStreamClient struct{}

func (oneShotStreamClient) Chat([]agent.Message, []map[string]interface{}) (*agent.Message, error) {
	return &agent.Message{Role: "assistant", Content: "done"}, nil
}
func (oneShotStreamClient) GetProvider() string { return "test" }
func (oneShotStreamClient) GetModel() string    { return "test-model" }

// TestCustomCommandUsesStreamingPath guards the fix for custom slash commands
// (e.g. /review-changes) freezing the chat: they must stream live via
// streamStartedMsg, not run synchronously and only deliver output at the end.
func TestCustomCommandUsesStreamingPath(t *testing.T) {
	a := newTestAgent(oneShotStreamClient{}, nil, &config.Config{}, nil)
	m := &model{agent: a, config: &config.Config{}}

	cmd := m.sendCustomCommandPrompt("review please")
	if cmd == nil {
		t.Fatal("sendCustomCommandPrompt returned nil command")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok {
		t.Fatalf("expected tea.BatchMsg from the streaming path, got %T", msg)
	}
	found := false
	for _, c := range batch {
		if c == nil {
			continue
		}
		if _, ok := c().(streamStartedMsg); ok {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("custom command did not emit streamStartedMsg — it is not using the streaming path")
	}
}

func TestFindSkillByName(t *testing.T) {
	skills := []skill.Skill{
		{Name: "webapp-qa"},
		{Name: "GWS-Gmail"},
	}
	if got := findSkillByName(skills, "webapp-qa"); got == nil || got.Name != "webapp-qa" {
		t.Fatalf("expected exact match for webapp-qa, got %#v", got)
	}
	if got := findSkillByName(skills, "WEBAPP-QA"); got == nil || got.Name != "webapp-qa" {
		t.Fatalf("expected case-insensitive match for WEBAPP-QA, got %#v", got)
	}
	if got := findSkillByName(skills, "gws-gmail"); got == nil || got.Name != "GWS-Gmail" {
		t.Fatalf("expected case-insensitive match for gws-gmail, got %#v", got)
	}
	if got := findSkillByName(skills, "nope"); got != nil {
		t.Fatalf("expected no match for unknown name, got %#v", got)
	}
}

func TestSkillAsCommandDispatch(t *testing.T) {
	// Set up a throwaway project root with one discoverable skill so the
	// /<skill-name> command-dispatch branch resolves it via LoadSkillsForRoot.
	root := t.TempDir()
	skillDir := filepath.Join(root, "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	skillMD := "---\nname: demo-skill\ndescription: a demo skill\n---\n# demo-skill\nDo the demo thing.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(skillMD), 0o644); err != nil {
		t.Fatal(err)
	}

	// Agent is intentionally nil: this makes the skill branch append a clear
	// message instead of spawning the streaming goroutine via
	// sendCustomCommandPrompt, keeping the test hermetic.
	m := model{input: newTestTextarea(), workDir: root, viewport: fastviewport.New(80, 20)}
	updated, cmd := m.handleCommand("/demo-skill")
	if cmd != nil {
		t.Fatalf("expected no command when agent is nil, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	matched := false
	for _, msg := range got.messages {
		if strings.Contains(msg.text, `Skill "demo-skill" was found, but no agent is configured to run it.`) {
			matched = true
		}
	}
	if !matched {
		t.Fatalf("expected 'skill found but no agent' message, got: %#v", got.messages)
	}

	// An unrecognized command must fall through to "Unknown command".
	m2 := model{input: newTestTextarea(), workDir: root, viewport: fastviewport.New(80, 20)}
	upd2, _ := m2.handleCommand("/no-such-skill")
	got2 := derefTestModel(t, upd2)
	found := false
	for _, msg := range got2.messages {
		if strings.Contains(msg.text, "Unknown command: /no-such-skill") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unknown command fallthrough, got: %#v", got2.messages)
	}
}

func TestSkillAsCommandDispatchWithAgentReturnsCommand(t *testing.T) {
	root := t.TempDir()
	skillDir := filepath.Join(root, "skills", "demo-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: demo-skill\n---\n# demo-skill\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := model{
		input:    newTestTextarea(),
		workDir:  root,
		viewport: fastviewport.New(80, 20),
		agent:    newTestAgent(&staticLLMClient{}, nil, &config.Config{}, nil),
	}

	updated, cmd := m.handleCommand("/demo-skill some context")
	if cmd == nil {
		t.Fatal("expected skill dispatch to return a command when an agent is configured")
	}
	got := derefTestModel(t, updated)
	if len(got.messages) == 0 || got.messages[len(got.messages)-1].role != roleUser {
		t.Fatalf("expected user command transcript entry, got %#v", got.messages)
	}
}

// staticLLMClient is a tiny LLMClient used by the skill-dispatch test so we
// can construct a real agent without reaching out to any provider.
type staticLLMClient struct{}

func (c *staticLLMClient) Chat(messages []agent.Message, tools []map[string]interface{}) (*agent.Message, error) {
	return &agent.Message{Role: "assistant", Content: "ok"}, nil
}

func (c *staticLLMClient) GetProvider() string { return "mock" }
func (c *staticLLMClient) GetModel() string    { return "mock-model" }

func TestLocalModelListEmptyShowsCatalogOnly(t *testing.T) {
	m := model{
		input:  newTestTextarea(),
		config: &config.Config{Ocode: config.OcodeConfig{}},
	}
	m.handleLocalModelCmd([]string{"list"})
	if len(m.messages) == 0 {
		t.Fatal("expected a message listing the catalog")
	}
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "bonsai-8b-1bit") {
		t.Fatalf("expected catalog entry bonsai-8b-1bit in output, got: %s", last)
	}
}

func TestLocalModelLimitRejectsInvalidValue(t *testing.T) {
	m := model{
		input:  newTestTextarea(),
		config: &config.Config{Ocode: config.OcodeConfig{}},
	}
	m.handleLocalModelCmd([]string{"limit", "local/bonsai-8b-1bit", "3"})
	last := m.messages[len(m.messages)-1].text
	if !strings.Contains(last, "1") || !strings.Contains(last, "2") {
		t.Fatalf("expected error mentioning valid values 1/2, got: %s", last)
	}
}

// TestWarmLocalModelIfNeededCmdSkipsNonLocalModel guards that the model-switch
// warm-up hook (restart-recovery for /localmodel) never engages for a normal
// hosted-provider model — it must return nil (proceed synchronously) so
// picking e.g. "anthropic/claude-..." is unaffected.
func TestWarmLocalModelIfNeededCmdSkipsNonLocalModel(t *testing.T) {
	m := model{
		input:  newTestTextarea(),
		config: &config.Config{Ocode: config.OcodeConfig{}},
	}
	if cmd := m.warmLocalModelIfNeededCmd("anthropic/claude-sonnet-5"); cmd != nil {
		t.Fatal("expected nil for a non-local model id")
	}
}

func TestWarmLocalModelIfNeededCmdSkipsUnregisteredLocalModel(t *testing.T) {
	m := model{
		input:  newTestTextarea(),
		config: &config.Config{Ocode: config.OcodeConfig{}},
	}
	if cmd := m.warmLocalModelIfNeededCmd("local/never-registered"); cmd != nil {
		t.Fatal("expected nil for a local model id with no /localmodel entry")
	}
}

func TestWarmLocalModelIfNeededCmdSkipsWhenNoAgent(t *testing.T) {
	m := model{
		input: newTestTextarea(),
		config: &config.Config{Ocode: config.OcodeConfig{LocalModels: map[string]config.LocalModelConfig{
			"local/bonsai-8b-1bit": {Enabled: true, MaxParallel: 1},
		}}},
	}
	// No m.agent set — nothing to spawn through, so this must fall through to
	// nil (finishModelSwitch's existing nil-agent handling then runs), not
	// panic on a nil agent dereference.
	if cmd := m.warmLocalModelIfNeededCmd("local/bonsai-8b-1bit"); cmd != nil {
		t.Fatal("expected nil when m.agent is nil")
	}
}

// TestLocalModelNeedsWarmRetriesAfterStaleStoppedRecord is a regression test
// for the retry deadlock: StartModelInstance persists an InstanceStopped record
// when the start-lock, spawn, or health-poll fails, and localModelNeedsWarm
// used to treat ANY in-process record as "already running" — so every retry
// skipped warm-up and the model stayed permanently unusable until the process
// was restarted.
func TestLocalModelNeedsWarmRetriesAfterStaleStoppedRecord(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	modelID := "local/bonsai-8b-1bit"
	if err := config.SaveLocalModelConfig(modelID, true, 1, 50000); err != nil {
		t.Fatalf("SaveLocalModelConfig: %v", err)
	}
	cfg := config.Config{}
	cfg.Ocode.LocalModels = map[string]config.LocalModelConfig{modelID: {Enabled: true, MaxParallel: 1}}
	m := model{
		config: &cfg,
		input:  newTestTextarea(),
		// Never see a live server on the assigned port — the scenario under
		// test is a record left over from a FAILED start, not a healthy server.
		probeLocalModelInstance: func(string, int) (discovery.InstanceInfo, bool) {
			return discovery.InstanceInfo{}, false
		},
	}

	discovery.SetModelInstanceStateForTest(modelID, discovery.InstanceStopped)
	if !m.localModelNeedsWarm(modelID) {
		t.Fatal("expected warm-up to be needed despite a stale InstanceStopped record")
	}
	// A start in flight or a ready instance must still suppress warm-up.
	discovery.SetModelInstanceStateForTest(modelID, discovery.InstanceStarting)
	if m.localModelNeedsWarm(modelID) {
		t.Fatal("expected no warm-up while an in-process start is in flight")
	}
	discovery.SetModelInstanceStateForTest(modelID, discovery.InstanceReady)
	if m.localModelNeedsWarm(modelID) {
		t.Fatal("expected no warm-up while an in-process instance is ready")
	}
	// Leave the shared in-process instance map in a neutral state so other
	// tests in this package don't observe the record.
	discovery.SetModelInstanceStateForTest(modelID, discovery.InstanceStopped)
}

// TestAddDirBypassesBusyQueue guards that /add-dir and /add-dirs run
// immediately while the agent is streaming or compacting. They are
// synchronous local scope mutations (runtime allowlist + persisted config)
// that never touch the in-flight turn's callbacks, so queuing them forces
// the user to wait for the turn to end before unblocking an out-of-scope
// path prompt.
func TestAddDirBypassesBusyQueue(t *testing.T) {
	for _, cmd := range []string{"/add-dir", "/add-dirs"} {
		extra := t.TempDir()
		workDir := t.TempDir()
		// Isolate HOME so upload/config writes do not touch real config.
		t.Setenv("HOME", t.TempDir())
		config.SetWorkDir(workDir)
		t.Cleanup(func() {
			config.SetWorkDir("")
		})

		m := model{
			width:     80,
			height:    20,
			input:     newTestTextarea(),
			viewport:  fastviewport.New(80, 20),
			workDir:   workDir,
			streaming: true,
			config:    &config.Config{},
		}
		updated, _ := m.handleCommand(cmd + " " + extra)
		got := derefTestModel(t, updated)
		if len(got.queuedItems) != 0 {
			t.Fatalf("expected %s to run immediately while streaming, got queued %#v", cmd, got.queuedItems)
		}
		saved, err := config.LoadProjectExtraAllowedPaths(workDir)
		if err != nil {
			t.Fatalf("load project extra paths: %v", err)
		}
		hasExtra := false
		for _, p := range saved {
			if p == extra {
				hasExtra = true
				break
			}
		}
		if !hasExtra {
			t.Fatalf("expected project settings to contain %q after %s, got %v", extra, cmd, saved)
		}
		if len(got.messages) == 0 || got.messages[0].role != roleUser {
			t.Fatalf("expected %s to be recorded immediately, got %#v", cmd, got.messages)
		}
		found := false
		for _, msg := range got.messages {
			if msg.role == roleAssistant && strings.Contains(msg.text, "extra allowed paths") {
				found = true
			}
		}
		if !found {
			t.Fatalf("expected %s confirmation message, got %#v", cmd, got.messages)
		}
	}

	// Control: a mutating non-instant command still queues while streaming.
	m := model{
		streaming: true,
		input:     newTestTextarea(),
	}
	updated, _ := m.handleCommand("/doc-sync")
	got := derefTestModel(t, updated)
	if len(got.queuedItems) != 1 || got.queuedItems[0].text != "/doc-sync" {
		t.Fatalf("control /doc-sync should still queue while streaming, got %#v", got.queuedItems)
	}
}

// TestAddDirBypassesCompactingQueue guards the same immediacy while the
// agent is compacting rather than streaming.
func TestAddDirBypassesCompactingQueue(t *testing.T) {
	extra := t.TempDir()
	workDir := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	config.SetWorkDir(workDir)
	t.Cleanup(func() {
		config.SetWorkDir("")
	})

	m := model{
		width:      80,
		height:     20,
		input:      newTestTextarea(),
		viewport:   fastviewport.New(80, 20),
		workDir:    workDir,
		compacting: true,
		config:     &config.Config{},
	}
	updated, _ := m.handleCommand("/add-dir " + extra)
	got := derefTestModel(t, updated)
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected /add-dir to run immediately while compacting, got queued %#v", got.queuedItems)
	}
}

// TestCommandsRegistered folds the per-command "is it in commandSpecs" checks
// into one table: a handler that exists but was never registered is
// unreachable from the palette.
func TestCommandsRegistered(t *testing.T) {
	cases := []struct {
		name  string
		alias string
	}{
		{name: "/autocontinue"},
		{name: "/auto-share"},
		{name: "/orchestrate"},
		{name: "/docs", alias: "/doc-mode"},
		{name: "/context"},
	}
	for _, tc := range cases {
		spec := lookupCommand(tc.name)
		if spec == nil {
			t.Errorf("%s not registered", tc.name)
			continue
		}
		if spec.handler == nil {
			t.Errorf("%s has no handler", tc.name)
		}
		if spec.help == "" {
			t.Errorf("%s has no help text", tc.name)
		}
		if tc.alias != "" && lookupCommand(tc.alias) != spec {
			t.Errorf("%s alias %s does not resolve to it", tc.name, tc.alias)
		}
	}
}

func TestOrchestrateAliasIsInstantAndRewrites(t *testing.T) {
	newExploreModel := func() *model {
		m := &model{
			agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
			ready:     true,
			width:     140,
			activeTab: tabChat,
			styles:    ApplyThemeColors("tokyonight"),
			input:     newTestTextarea(),
		}
		m.switchAgent("explore")
		return m
	}

	updated, cmd := newExploreModel().handleCommand("/orchestrate x")
	got := updated.(*model)
	if cmd == nil {
		t.Fatal("/orchestrate x returned a nil tea.Cmd; expected the orchestrator turn to start")
	}
	if spec := got.agent.Spec(); spec == nil || spec.Name != "orchestrator" {
		t.Fatalf("/orchestrate x should switch to the orchestrator agent, got %+v", spec)
	}

	updated, _ = newExploreModel().handleCommand("/goal x")
	got = updated.(*model)
	if spec := got.agent.Spec(); spec == nil || spec.Name != "explore" {
		t.Fatalf("/goal must no longer be the orchestrator alias, got agent %+v", spec)
	}
}

func newGoalCommandTestModel() *model {
	return &model{
		ready:     true,
		width:     80,
		height:    20,
		activeTab: tabChat,
		input:     newTestTextarea(),
		viewport:  fastviewport.New(80, 20),
		styles:    ApplyThemeColors("tokyonight"),
		agent:     newTestAgent(retryTestClient{}, nil, nil, nil),
		sessionID: "goal-command-session",
	}
}

func TestGoalCommandSetsGoalAndStartsTurn(t *testing.T) {
	m := newGoalCommandTestModel()

	updated, cmd := m.handleCommand("/goal all tests pass")
	got := updated.(*model)
	gs, ok := got.agent.Goal()
	if !ok || gs.Condition != "all tests pass" {
		t.Fatalf("expected goal %q to be set, got ok=%v state=%+v", "all tests pass", ok, gs)
	}
	kickoff := got.agent.GoalKickoffPrompt()
	found := false
	for _, msg := range got.messages {
		if msg.role == roleUser && msg.text == kickoff {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected kickoff prompt %q in transcript, got %#v", kickoff, got.messages)
	}
	if cmd == nil {
		t.Fatal("expected /goal <condition> to return a turn-start command")
	}
}

func TestGoalCommandStatusAndClearAreInstant(t *testing.T) {
	m := newGoalCommandTestModel()
	m.streaming = true
	if err := m.agent.SetGoal("all tests pass"); err != nil {
		t.Fatalf("SetGoal: %v", err)
	}

	updated, _ := m.handleCommand("/goal")
	got := updated.(*model)
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected /goal status to run immediately, queued %#v", got.queuedItems)
	}

	updated, _ = got.handleCommand("/goal clear")
	got = updated.(*model)
	if len(got.queuedItems) != 0 {
		t.Fatalf("expected /goal clear to run immediately, queued %#v", got.queuedItems)
	}
	if _, ok := got.agent.Goal(); ok {
		t.Fatal("expected /goal clear to remove the goal")
	}

	updated, _ = got.handleCommand("/goal fix it")
	got = updated.(*model)
	if len(got.queuedItems) != 1 {
		t.Fatalf("expected /goal fix it to be queued while streaming, got %#v", got.queuedItems)
	}
}

func TestGoalCommandRejectsOverlongCondition(t *testing.T) {
	m := newGoalCommandTestModel()

	updated, _ := m.handleCommand("/goal " + strings.Repeat("a", agent.GoalMaxConditionLen+1))
	got := updated.(*model)
	if _, ok := got.agent.Goal(); ok {
		t.Fatal("expected overlong condition not to set a goal")
	}
	found := false
	for _, msg := range got.messages {
		if msg.role == roleAssistant && strings.Contains(msg.text, "4000") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected assistant message naming the 4000 limit, got %#v", got.messages)
	}
}

func TestIsGoalClearVerbIsCaseInsensitive(t *testing.T) {
	for _, verb := range []string{"clear", "STOP", "Off", "reset", "none", "cancel"} {
		if !isGoalClearVerb(verb) {
			t.Fatalf("expected %q to be a clear verb", verb)
		}
	}
	for _, text := range []string{"all tests pass", "stop the flaky test"} {
		if isGoalClearVerb(text) {
			t.Fatalf("expected %q not to be a clear verb", text)
		}
	}
}

func TestNewSessionClearsGoal(t *testing.T) {
	m := newGoalCommandTestModel()
	ag := m.agent
	if err := ag.SetGoal("all tests pass"); err != nil {
		t.Fatalf("SetGoal: %v", err)
	}

	m.handleCommand("/new")
	if _, ok := ag.Goal(); ok {
		t.Fatal("expected /new to clear the goal")
	}
}

// TestMaskListSeparatesPII pins that PII entries (kind "pii:<TYPE>") are listed
// under their own heading instead of being mixed into the secrets list.
func TestMaskListSeparatesPII(t *testing.T) {
	reg := redact.NewRegistry(redact.NewNonce())
	reg.GetOrAssign("secret1234", "api_key", "session")
	reg.GetOrAssign("jane@example.com", "pii:EMAIL", "tool")

	m := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		redactionRegistry: reg,
	}

	updated, cmd := m.handleCommand("/mask list")
	if cmd != nil {
		t.Fatalf("expected /mask list to return no command, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	if len(got.messages) == 0 {
		t.Fatal("expected /mask list to append a message")
	}
	msg := got.messages[len(got.messages)-1].text

	secretsIdx := strings.Index(msg, "Registered secrets (1):")
	piiIdx := strings.Index(msg, "Registered PII (1):")
	if secretsIdx < 0 {
		t.Fatalf("expected a secrets header, got %q", msg)
	}
	if piiIdx < 0 {
		t.Fatalf("expected a PII header, got %q", msg)
	}
	piiRow := "1. [pii:EMAIL] " + redact.MaskedPreview("jane@example.com")
	rowIdx := strings.Index(msg, piiRow)
	if rowIdx < 0 {
		t.Fatalf("expected the PII row under the PII heading, got %q", msg)
	}
	if rowIdx < piiIdx {
		t.Fatalf("PII row appears before the PII heading, got %q", msg)
	}
	if strings.Contains(msg[secretsIdx:piiIdx], "pii:EMAIL") {
		t.Fatalf("PII entry listed under secrets, got %q", msg)
	}

	// A PII-only registry must not print an empty secrets section.
	piiOnly := model{
		input:             newTestTextarea(),
		viewport:          fastviewport.New(80, 20),
		redactionRegistry: redact.NewRegistry(redact.NewNonce()),
	}
	piiOnly.redactionRegistry.GetOrAssign("jane@example.com", "pii:EMAIL", "tool")
	updated, _ = piiOnly.handleCommand("/mask list")
	piiMsg := derefTestModel(t, updated).messages[len(derefTestModel(t, updated).messages)-1].text
	if strings.Contains(piiMsg, "Registered secrets") {
		t.Fatalf("PII-only list printed a secrets section, got %q", piiMsg)
	}
	if !strings.Contains(piiMsg, "Registered PII (1):") {
		t.Fatalf("expected a PII header for a PII-only registry, got %q", piiMsg)
	}
}

// setHomeTree points HOME and the XDG variables at one temp tree so every
// platform resolves the ocode config to the same place. It mirrors
// internal/config's setHomeTree (the tui package has none).
func setHomeTree(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

// TestMaskPIICommand covers the /mask pii subcommand: six groups listed off,
// on/off toggling that persists, `none` clearing everything, and a bad group
// name rejected without changing state.
func TestMaskPIICommand(t *testing.T) {
	setHomeTree(t, t.TempDir())

	m := model{input: newTestTextarea(), viewport: fastviewport.New(80, 20)}
	m.config = &config.Config{}

	updated, cmd := m.handleCommand("/mask pii")
	if cmd != nil {
		t.Fatalf("expected no command from /mask pii, got %T", cmd)
	}
	got := derefTestModel(t, updated)
	if len(got.messages) == 0 {
		t.Fatal("expected /mask pii to append a status message")
	}
	msg := got.messages[len(got.messages)-1].text
	for _, group := range []string{"contact", "financial", "identity", "legal", "network", "money"} {
		if !strings.Contains(msg, group+": off") {
			t.Fatalf("expected %q listed off, got %q", group, msg)
		}
	}
	if !strings.Contains(msg, "high-noise") {
		t.Fatalf("expected the high-noise warning, got %q", msg)
	}

	// on contact persists.
	updated, _ = got.handleCommand("/mask pii on contact")
	got = derefTestModel(t, updated)
	if len(got.redactionPII) != 1 || got.redactionPII[0] != redact.PIIContact {
		t.Fatalf("redactionPII = %v, want [contact]", got.redactionPII)
	}
	loaded, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if names := strings.Join(loaded.Security.Redaction.PIICategories, ","); names != "contact" {
		t.Fatalf("persisted PII categories = %q, want contact", names)
	}

	// off contact clears it.
	updated, _ = got.handleCommand("/mask pii off contact")
	got = derefTestModel(t, updated)
	if len(got.redactionPII) != 0 {
		t.Fatalf("redactionPII = %v, want none after off", got.redactionPII)
	}
	loaded, err = config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if len(loaded.Security.Redaction.PIICategories) != 0 {
		t.Fatalf("persisted PII categories = %v, want none", loaded.Security.Redaction.PIICategories)
	}

	// Two groups, then `none` clears all.
	updated, _ = got.handleCommand("/mask pii on financial")
	got = derefTestModel(t, updated)
	updated, _ = got.handleCommand("/mask pii on legal")
	got = derefTestModel(t, updated)
	if len(got.redactionPII) != 2 {
		t.Fatalf("redactionPII = %v, want two groups", got.redactionPII)
	}
	updated, _ = got.handleCommand("/mask pii none")
	got = derefTestModel(t, updated)
	if len(got.redactionPII) != 0 {
		t.Fatalf("redactionPII = %v, want none after none", got.redactionPII)
	}
	loaded, err = config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("reload config: %v", err)
	}
	if len(loaded.Security.Redaction.PIICategories) != 0 {
		t.Fatalf("persisted PII after none = %v, want none", loaded.Security.Redaction.PIICategories)
	}

	// A bad group is rejected with a visible error and no state change.
	updated, _ = got.handleCommand("/mask pii on bogus")
	got = derefTestModel(t, updated)
	last := got.messages[len(got.messages)-1].text
	if !strings.Contains(last, "unknown pii category") {
		t.Fatalf("expected an unknown-category error, got %q", last)
	}
	if len(got.redactionPII) != 0 {
		t.Fatalf("redactionPII = %v after a rejected group, want none", got.redactionPII)
	}
}

// TestMaskStatusShowsPIIGroups pins that the default status output names the
// enabled PII groups (and the /mask usage string advertises the subcommand).
func TestMaskStatusShowsPIIGroups(t *testing.T) {
	m := model{
		input:        newTestTextarea(),
		viewport:     fastviewport.New(80, 20),
		redactionPII: []redact.PIICategory{redact.PIIContact, redact.PIILegal},
	}
	msg := maskStatusText(&m, true)
	if !strings.Contains(msg, "PII categories: contact, legal") {
		t.Fatalf("expected enabled PII groups in status, got %q", msg)
	}
	if !strings.Contains(msg, "pii [on|off <group>|none]") {
		t.Fatalf("expected /mask usage to advertise pii, got %q", msg)
	}
}
