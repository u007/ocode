package main

// quickpanel.go is the Quick Panel: a separate native FluidUI window, opened from
// the tray, that lists live sessions from the running local server. It is a
// client only. Closing it closes this window and nothing else; the main window's
// close handler is not reused here.
//
// Threading: HTTP runs on crashguard goroutines. Every widget or Ref write runs
// on the UI goroutine through ui.Post, because Ref.Set notifies bindings on the
// calling goroutine.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	fluidwin "github.com/wailsapp/wails/v3/pkg/fluidui/window"

	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/desktop"
	"github.com/u007/ocode/internal/server"
)

const (
	quickPanelWindowName = "quick-panel"
	quickPollInterval    = 2 * time.Second
	quickPollTimeout     = 8 * time.Second
	// quickSendTimeout is longer than a poll: the server may build the agent
	// before it answers the send.
	quickSendTimeout = 60 * time.Second
	// quickDetailCostLimit bounds the wrapped height of a permission detail (see
	// quickDetailCost). ApprovalRequest caps its detail at 160px and scrolls the
	// rest, so an Allow button is offered only when every line fits in that cap
	// without scrolling. The panel is narrowest at its MinWidth (360), where greedy
	// wrapping fits about 18 columns per visual row, and a 7-row detail stays well
	// inside 160px.
	quickDetailCostLimit = 7
	// quickDecisionDelay ignores an Allow or Deny click this soon after its card was
	// built. A poll can swap a new card under the pointer, and the click would
	// otherwise answer a request the user has not read.
	quickDecisionDelay = 700 * time.Millisecond
)

// quickAsk says what a row offers beyond the session itself.
type quickAsk string

const (
	quickAskNone     quickAsk = ""
	quickAskQuestion quickAsk = "question"
	// quickAskOpen is a permission ask shown with only "Open in ocode".
	quickAskOpen quickAsk = "open"
	// quickAskAllow is a plain permission ask with the full detail shown:
	// Allow once and Deny.
	quickAskAllow quickAsk = "allow"
)

// quickRow is one session as the panel shows it. It holds only strings and
// bools, so two polls of an unchanged session compare equal and the list does not
// rebuild the row.
type quickRow struct {
	ID        string
	Title     string
	Project   string
	Task      string
	Status    string
	Tone      fluidui.Tone
	Pulse     bool
	Ask       quickAsk
	RequestID string
	Tool      string
	Reason    string
	Detail    string
}

// key identifies a row in the list. It includes the ask's request id, so a new
// ask on the same session is a different row. The list then builds a new row
// rather than reusing the old card, which holds its own busy and decided state
// and the OnDecide closure of the request it was built for.
func (r quickRow) key() string { return r.ID + "\x00" + r.RequestID }

// quickPanel is the state of one open panel. A panel exists from the tray click
// until its window closes.
type quickPanel struct {
	client *quickClient
	main   *application.WebviewWindow
	ctx    context.Context
	cancel context.CancelFunc
	// ui is set by attach on the render thread, before the poller starts.
	ui   *fluidui.UI
	kick chan struct{}

	rows     *fluidui.Property[[]quickRow]
	selected *fluidui.Property[quickRow]
	connErr  *fluidui.Property[string]
	notice   *fluidui.Property[string]
	// errs is used only by the poll goroutine.
	errs quickErrLog
	// prompt is set by Into while content builds; read on the UI goroutine only.
	prompt *fluidui.PromptInput
}

// quickErrLog logs a poll error once: a key that fails again with the same text
// stays silent until it succeeds or fails differently. Only the poll goroutine uses it.
type quickErrLog map[string]string

// fail records err under key and reports whether it is new and should be logged.
func (l quickErrLog) fail(key string, err error) bool {
	if l[key] == err.Error() {
		return false
	}
	l[key] = err.Error()
	return true
}

// ok forgets key's last failure, so its next failure is logged again.
func (l quickErrLog) ok(key string) { delete(l, key) }

// quickPanelMu guards quickPanelCur. Only one panel is open at a time.
var (
	quickPanelMu  sync.Mutex
	quickPanelCur *quickPanel
)

// openQuickPanel shows the panel, creating it on the first call. A second call
// while it is open brings it forward. It runs on the tray click, after app.Run.
func openQuickPanel(app *application.App, main *application.WebviewWindow, handle *desktop.Handle) {
	quickPanelMu.Lock()
	if quickPanelCur != nil {
		quickPanelMu.Unlock()
		focusQuickPanel(app)
		return
	}
	if handle == nil || handle.HTTPURL == "" {
		quickPanelMu.Unlock()
		log.Printf("ocode-desktop: quick panel: no local HTTP address for the server")
		return
	}
	ctx, cancel := context.WithCancel(app.Context())
	p := &quickPanel{
		client:   newQuickClient(handle.HTTPURL, handle.Token),
		main:     main,
		ctx:      ctx,
		cancel:   cancel,
		kick:     make(chan struct{}, 1),
		rows:     fluidui.NewProperty([]quickRow(nil)),
		selected: fluidui.NewProperty(quickRow{}),
		connErr:  fluidui.NewProperty(""),
		notice:   fluidui.NewProperty(""),
		errs:     quickErrLog{},
	}
	quickPanelCur = p
	quickPanelMu.Unlock()

	win := app.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Name:      quickPanelWindowName,
		Title:     "Quick Panel",
		Width:     440,
		Height:    620,
		MinWidth:  360,
		MinHeight: 360,
		Content:   fluidwin.Content(p.content, fluidwin.WithView(p.attach)),
	})
	// A window that failed to open is never registered, so the next click must
	// not find this panel as open.
	if _, ok := app.Window.GetByName(quickPanelWindowName); !ok {
		log.Printf("ocode-desktop: quick panel: window did not open")
		p.close()
		return
	}
	win.OnWindowEvent(events.Common.WindowClosing, func(*application.WindowEvent) {
		p.close()
	})
}

// focusQuickPanel shows and focuses the open panel's window.
func focusQuickPanel(app *application.App) {
	w, ok := app.Window.GetByName(quickPanelWindowName)
	if !ok {
		return
	}
	w.Show()
	w.Focus()
}

// close stops polling and forgets the panel. It is safe to call twice.
func (p *quickPanel) close() {
	p.cancel()
	quickPanelMu.Lock()
	if quickPanelCur == p {
		quickPanelCur = nil
	}
	quickPanelMu.Unlock()
}

// attach runs once the UI exists, on the render thread. It starts the poller.
func (p *quickPanel) attach(v *fluidwin.View) {
	p.ui = v.UI
	crashguard.Go(p.poll)
}

// poll refreshes now, then every quickPollInterval, until the panel closes. A
// kick (after an action) refreshes early.
func (p *quickPanel) poll() {
	ticker := time.NewTicker(quickPollInterval)
	defer ticker.Stop()
	for {
		if !p.refresh() {
			p.close()
			return
		}
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
		case <-p.kick:
		}
	}
}

// post runs fn on the UI goroutine. It returns false once the UI is closed.
func (p *quickPanel) post(fn func()) bool {
	return p.ui.Post(fn)
}

// kickPoll asks the poller to refresh soon. It never blocks.
func (p *quickPanel) kickPoll() {
	select {
	case p.kick <- struct{}{}:
	default:
	}
}

// refresh fetches the session list and the pending permission details, then
// publishes them. It returns false when the UI is gone.
func (p *quickPanel) refresh() bool {
	ctx, cancel := context.WithTimeout(p.ctx, quickPollTimeout)
	defer cancel()
	pulse, err := p.client.listPulse(ctx)
	if p.ctx.Err() != nil {
		return true
	}
	if err != nil {
		if p.errs.fail("list", err) {
			log.Printf("ocode-desktop: quick panel: list sessions: %v", err)
		}
		return p.post(func() { p.connErr.Set("Cannot reach ocode: " + err.Error()) })
	}
	p.errs.ok("list")
	rows := make([]quickRow, 0, len(pulse))
	for _, pr := range pulse {
		rows = append(rows, p.rowFor(ctx, pr))
	}
	return p.post(func() {
		p.connErr.Set("")
		p.publishRows(rows)
	})
}

// publishRows sets the rows on the UI goroutine. The selection moves first: when
// the selected key is no longer in the rows, the list clears the selection, so a
// key change must be followed before the list sees the new rows.
func (p *quickPanel) publishRows(rows []quickRow) {
	p.followSelection(rows)
	p.rows.Set(rows)
}

// followSelection moves the selection to a session's new row when its key has
// changed (a new ask). The list picks the row by key, so without this the
// highlight would drop, and the send target would stay on the old copy.
func (p *quickPanel) followSelection(rows []quickRow) {
	sel := p.selected.Get()
	if sel.ID == "" {
		return
	}
	if row, ok := quickRowByID(rows, sel.ID); ok && row.key() != sel.key() {
		p.selected.Set(row)
	}
}

// rowFor maps one pulse row, and for a permission ask fetches the session's
// pending permission to decide between Allow/Deny and Open in ocode. ctx is the
// poll's deadline, shared by every row, so one poll is bounded as a whole.
func (p *quickPanel) rowFor(ctx context.Context, pr server.PulseRow) quickRow {
	row := quickRow{
		ID:      pr.SessionID,
		Title:   pr.Title,
		Project: filepath.Base(pr.ProjectPath),
		Status:  string(pr.Status),
	}
	if row.Title == "" {
		row.Title = pr.SessionID
	}
	row.Tone, row.Pulse = quickTone(pr.Status)
	if pr.CurrentTask != nil {
		row.Task = pr.CurrentTask.Text
	}
	if pr.PendingAsk == nil {
		return row
	}
	row.Task = pr.PendingAsk.Summary
	switch pr.PendingAsk.Kind {
	case server.PulseAskKindQuestion:
		row.Ask = quickAskQuestion
		return row
	case server.PulseAskKindPermission:
		row.Ask = quickAskOpen
	default:
		return row
	}
	perms, complete, err := p.client.sessionPendingPermissions(ctx, pr.SessionID)
	key := "perms:" + pr.SessionID
	if err != nil {
		if p.errs.fail(key, err) {
			log.Printf("ocode-desktop: quick panel: pending asks for %s: %v", pr.SessionID, err)
		}
		return row
	}
	p.errs.ok(key)
	// An incomplete list cannot prove there is only one ask, so it gets no buttons.
	if !complete || len(perms) != 1 {
		return row
	}
	detail, ok := quickPermissionDetail(perms[0])
	if !ok {
		return row
	}
	row.Ask = quickAskAllow
	row.RequestID = perms[0].RequestID
	row.Tool = perms[0].Tool
	row.Reason = perms[0].DenyReason
	row.Detail = detail
	return row
}

// quickTone maps a pulse status to the dot's colour and whether it pulses.
func quickTone(s server.PulseStatus) (fluidui.Tone, bool) {
	switch s {
	case server.PulseStatusNeedsPermission, server.PulseStatusNeedsQuestion:
		return fluidui.ToneInfo, false
	case server.PulseStatusRunning:
		return fluidui.ToneWarning, true
	case server.PulseStatusError:
		return fluidui.ToneDestructive, false
	case server.PulseStatusIdle:
		return fluidui.ToneSuccess, false
	}
	return fluidui.ToneMuted, false
}

// quickPermissionDetail returns the full text of a plain permission ask, and
// whether it may carry Allow and Deny. Only tool and bash_prefix asks qualify,
// and every special kind is refused: elevation, content guard, browser box
// start, escape hatch, login state, and sub-agent asks.
func quickPermissionDetail(ev server.PermissionEvent) (string, bool) {
	if ev.RequestID == "" || ev.Tool == "" {
		return "", false
	}
	switch ev.Scope {
	case string(agent.PermissionScopeTool), string(agent.PermissionScopeBashPrefix):
	default:
		return "", false
	}
	if ev.NeedsPassword || ev.ElevationCommand != "" || ev.AgentName != "" {
		return "", false
	}
	if ev.UntrustedContent != "" || ev.UntrustedSource != "" || ev.UntrustedSummary != "" ||
		ev.UntrustedFailure != "" || len(ev.UntrustedScores) > 0 {
		return "", false
	}
	req := agent.PermissionRequest{
		ToolName:         ev.Tool,
		Rule:             ev.Rule,
		Scope:            agent.PermissionScope(ev.Scope),
		ElevationCommand: ev.ElevationCommand,
	}
	if agent.IsBrowserBoxStartRequest(req) || agent.IsBrowserEscapeHatchRequest(req) ||
		agent.IsLoginStateRequest(req) || agent.IsElevationRequest(req) {
		return "", false
	}
	detail, ok := quickFullArgs(ev.Args)
	if !ok || detail == "" {
		return "", false
	}
	if quickDetailCost(detail) > quickDetailCostLimit {
		return "", false
	}
	if !quickPrintable(detail) {
		return "", false
	}
	return detail, true
}

// quickDetailCost estimates the visual rows a detail takes once wrapped at the
// panel's narrowest width. Each logical line costs one row, plus one row per 18
// columns it fills. A non-ASCII rune counts as 2 columns and a tab as 8, which
// over-counts for most text, so a detail that passes is safe to show whole.
func quickDetailCost(s string) int {
	total := 0
	for _, line := range strings.Split(s, "\n") {
		width := 0
		for _, r := range line {
			switch {
			case r == '\t':
				width += 8
			case r < utf8.RuneSelf:
				width++
			default:
				width += 2
			}
		}
		total += 1 + width/18
	}
	return total
}

// quickFullArgs renders the complete tool arguments. An object with a string
// "command" (bash) shows the command first, verbatim. Every other key follows, one
// per line as "key: <JSON value>", sorted, with the value whole and compact. A
// description or timeout therefore does not cost the Allow button. Anything that
// is not an object is the full arguments as indented JSON. It reports false when
// the arguments are missing or are not one JSON value.
func quickFullArgs(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 {
		return "", false
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF {
		return "", false
	}
	obj, ok := v.(map[string]any)
	if !ok {
		text, err := quickIndentJSON(v)
		if err != nil {
			return "", false
		}
		return text, true
	}
	var lines []string
	if cmd, ok := obj["command"].(string); ok && cmd != "" {
		delete(obj, "command")
		lines = append(lines, cmd)
	}
	for _, key := range slices.Sorted(maps.Keys(obj)) {
		value, err := quickCompactJSON(obj[key])
		if err != nil {
			return "", false
		}
		lines = append(lines, key+": "+value)
	}
	return strings.Join(lines, "\n"), true
}

// quickCompactJSON is one-line JSON with HTML escaping off, so a value's <, > and &
// read as sent.
func quickCompactJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

// quickIndentJSON is indented JSON with HTML escaping off, so a command's <, > and
// & read as typed.
func quickIndentJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}

// quickPrintable reports text the user can read exactly as sent: valid UTF-8 with
// no control characters other than newline and tab, and no bidirectional
// overrides that could make a command look different from what runs.
func quickPrintable(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if r == '\n' || r == '\t' {
			continue
		}
		// The cost bound counts only newlines as line breaks, so a line separator would
		// wrap or break a line the bound did not count.
		if r == '\u2028' || r == '\u2029' || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return false
		}
	}
	return true
}

// quickTextScaleFits reports whether a card's detail fits its 160px cap at this
// text size. Above 100% it does not, so no card is offered.
func quickTextScaleFits(scale float64) bool { return scale <= 1 }

// quickTooSoonAfterBuild reports whether a click at now lands within
// quickDecisionDelay of the card's build.
func quickTooSoonAfterBuild(builtAt, now time.Time) bool {
	return now.Sub(builtAt) < quickDecisionDelay
}

// quickSendFailure is the notice for a send that got no 2xx answer. A timeout does
// not mean the server refused the message: it may have taken it, so the notice says
// so and the text goes back into the composer for the user to decide.
func quickSendFailure(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "No answer in time. The message may not have been sent; check the session before you resend."
	}
	return "Not sent: " + err.Error()
}

// content builds the widget tree. It runs on the render thread, once per window.
func (p *quickPanel) content() fluidui.Element {
	list := fluidui.List[quickRow](p.rows, p.rowElement).
		Key(quickRow.key).
		Select(p.selected).
		Grow(1)
	// Rows are keyed by ID and request id; see quickRow.key.
	header := fluidui.FlexRow(
		fluidui.Text("Quick Panel").FontSize(16).Weight(600),
		fluidui.Text("").BindText(p.connErr).Muted(),
	).Gap(8)
	prompt := fluidui.NewPromptInput(fluidui.PromptInputProps{
		Placeholder: "Message the selected session",
		MinRows:     1,
		MaxRows:     6,
		OnSubmit:    p.send,
	}).Into(&p.prompt).Fluid()
	return fluidui.FlexColumn(
		header,
		list,
		fluidui.Text("").BindText(p.notice).Muted(),
		prompt,
	).Padding(12).Gap(8)
}

// rowElement builds one session row. It runs on the UI goroutine.
func (p *quickPanel) rowElement(r quickRow) fluidui.Element {
	subtitle := r.Project
	if r.Task != "" {
		if subtitle != "" {
			subtitle += " · "
		}
		subtitle += r.Task
	}
	head := fluidui.FlexRow(
		fluidui.NewStatusDot(fluidui.StatusDotProps{Tone: r.Tone, Pulse: r.Pulse, Label: r.Status}),
		fluidui.FlexColumn(
			fluidui.Text(r.Title).Weight(600),
			fluidui.Text(subtitle).Muted(),
		).Grow(1).Gap(2),
	).Gap(8)
	parts := []fluidui.Element{head}
	// The card caps its detail at 160px. At a text size above 100% that cap cuts the
	// command off, so no card (and no Allow) is offered.
	if r.Ask == quickAskAllow && quickTextScaleFits(p.ui.TextScale()) {
		builtAt := time.Now()
		var card *fluidui.ApprovalRequest
		kind := fluidui.ApprovalPermission
		if r.Tool == "bash" {
			kind = fluidui.ApprovalCommand
		}
		parts = append(parts, fluidui.NewApprovalRequest(fluidui.ApprovalRequestProps{
			Kind:   kind,
			Detail: r.Detail,
			App:    r.Tool,
			Reason: r.Reason,
			Options: []fluidui.ApprovalOption{
				{Value: "deny", Label: "Deny"},
				{Value: "allow", Label: "Allow once", Primary: true},
			},
			OnDecide: func(value string) { p.decide(r, card, value, builtAt) },
		}).Into(&card))
	}
	if r.Ask != quickAskNone {
		parts = append(parts, fluidui.Button("Open in ocode").OnClick(p.openInOcode))
	}
	return fluidui.FlexColumn(parts...).Gap(6).Padding(8)
}

// decide answers a plain permission ask. It runs on the UI goroutine; the HTTP
// call runs on a crashguard goroutine, and the card is updated back on the UI.
// builtAt is when the card was built: a click within quickDecisionDelay of it is
// ignored, because a poll may have just swapped the card under the pointer.
// The request is not derived from p.ctx, so closing the panel does not abort it.
func (p *quickPanel) decide(r quickRow, card *fluidui.ApprovalRequest, value string, builtAt time.Time) {
	if value != "allow" && value != "deny" {
		card.SetBusy(false)
		return
	}
	if !quickTextScaleFits(p.ui.TextScale()) {
		card.SetBusy(false)
		p.notice.Set("Text size is above 100%. Open in ocode to answer.")
		return
	}
	if quickTooSoonAfterBuild(builtAt, time.Now()) {
		card.SetBusy(false)
		p.notice.Set("The request just refreshed. Check it, then answer again.")
		return
	}
	label := "Allowed once"
	if value == "deny" {
		label = "Denied"
	}
	crashguard.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), quickPollTimeout)
		defer cancel()
		err := p.client.resolvePermission(ctx, r.RequestID, r.ID, value)
		if err != nil {
			log.Printf("ocode-desktop: quick panel: resolve permission for %s: %v", r.ID, err)
		} else {
			log.Printf("ocode-desktop: quick panel: %s permission %s for %s", value, r.RequestID, r.ID)
		}
		p.post(func() {
			if err != nil {
				p.notice.Set("Not answered: " + err.Error())
				card.SetBusy(false)
			} else {
				card.SetDecision(value, label)
				p.notice.Set(label + ": " + r.Title)
			}
			p.kickPoll()
		})
	})
}

// openInOcode shows the main window on the Pulse dashboard. It runs on a
// crashguard goroutine, so a window call cannot block the panel's UI goroutine.
func (p *quickPanel) openInOcode() {
	crashguard.Go(func() {
		if p.main == nil {
			log.Printf("ocode-desktop: quick panel: no main window to open")
			return
		}
		p.main.Show()
		p.main.Focus()
		openPulseInPage(p.main)
	})
}

// send posts the prompt text to the selected session. It runs on the UI goroutine
// from PromptInput.Submit, which has already cleared the field, so a failure puts
// the text back. The request is not derived from p.ctx: closing the panel must not
// abort a send the server may already have taken.
func (p *quickPanel) send(text string) {
	sel := p.selected.Get()
	row, ok := quickRowByID(p.rows.Get(), sel.ID)
	if sel.ID == "" || !ok {
		p.restoreDraft(text)
		p.notice.Set("Select a session to send to.")
		return
	}
	if row.Status == string(server.PulseStatusNeedsPermission) || row.Status == string(server.PulseStatusNeedsQuestion) {
		p.restoreDraft(text)
		p.notice.Set(row.Title + " is waiting on a permission or question. Open it in ocode to answer.")
		return
	}
	id, title := row.ID, row.Title
	p.prompt.SetBusy(true)
	crashguard.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), quickSendTimeout)
		defer cancel()
		err := p.client.sendMessage(ctx, id, text)
		if err != nil {
			log.Printf("ocode-desktop: quick panel: send to %s: %v", id, err)
		} else {
			log.Printf("ocode-desktop: quick panel: sent to %s", id)
		}
		p.post(func() {
			p.prompt.SetBusy(false)
			if err != nil {
				p.restoreDraft(text)
				p.notice.Set(quickSendFailure(err))
				return
			}
			// 202 means the server persisted the message and accepted it. It does
			// not mean the agent has run it yet.
			p.notice.Set("Accepted by " + title)
		})
	})
}

// restoreDraft puts text back in the composer. If the user has typed since, the
// restored text goes first, so nothing is overwritten.
func (p *quickPanel) restoreDraft(text string) {
	if cur := p.prompt.Value(); cur != "" {
		text = text + "\n" + cur
	}
	p.prompt.SetValue(text)
}

// quickRowByID finds the current row for a session id.
func quickRowByID(rows []quickRow, id string) (quickRow, bool) {
	if id == "" {
		return quickRow{}, false
	}
	for _, r := range rows {
		if r.ID == id {
			return r, true
		}
	}
	return quickRow{}, false
}
