package browse

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/u007/ocode/internal/browse/cdp"
	"github.com/u007/ocode/internal/crashguard"
)

// clientMsg is the inbound JSON from the browser panel.
type clientMsg struct {
	T             string  `json:"t"`
	RequestID     string  `json:"requestId,omitempty"`
	URL           string  `json:"url,omitempty"`
	W             int     `json:"w,omitempty"`
	H             int     `json:"h,omitempty"`
	DPR           float64 `json:"dpr,omitempty"`
	Kind          string  `json:"kind,omitempty"`
	X             float64 `json:"x,omitempty"`
	Y             float64 `json:"y,omitempty"`
	Button        string  `json:"button,omitempty"`
	Buttons       int     `json:"buttons,omitempty"`
	ClickCount    int     `json:"clickCount,omitempty"`
	DeltaX        float64 `json:"deltaX,omitempty"`
	DeltaY        float64 `json:"deltaY,omitempty"`
	Modifiers     int     `json:"modifiers,omitempty"`
	Key           string  `json:"key,omitempty"`
	Code          string  `json:"code,omitempty"`
	Text          string  `json:"text,omitempty"`
	Expression    string  `json:"expression,omitempty"`
	AutoRepeat    bool    `json:"autoRepeat,omitempty"`
	Factor        float64 `json:"factor,omitempty"`
	Query         string  `json:"query,omitempty"`
	Backwards     bool    `json:"backwards,omitempty"`
	CaseSensitive bool    `json:"caseSensitive,omitempty"`
	Points        []struct {
		ID int     `json:"id"`
		X  float64 `json:"x"`
		Y  float64 `json:"y"`
	} `json:"points,omitempty"`
	// Device is a mobile device preset (t:"device"); absent clears it back to
	// responsive mode where the panel size is the viewport.
	Device *struct {
		W           int     `json:"w"`
		H           int     `json:"h"`
		DPR         float64 `json:"dpr"`
		Mobile      bool    `json:"mobile"`
		ScreenW     int     `json:"screenW,omitempty"`
		ScreenH     int     `json:"screenH,omitempty"`
		Orientation string  `json:"orientation,omitempty"`
		UserAgent   string  `json:"userAgent,omitempty"`
		Platform    string  `json:"platform,omitempty"`
	} `json:"device,omitempty"`
	// Network is a throttling preset (t:"network"); absent clears it back to
	// the unthrottled network.
	Network *struct {
		Latency            float64 `json:"latency"`
		DownloadThroughput float64 `json:"downloadThroughput"`
		UploadThroughput   float64 `json:"uploadThroughput"`
	} `json:"network,omitempty"`
	// CDP request fields (DOM.getNodeForLocation / DOM.describeNode).
	Method string                 `json:"method,omitempty"`
	Params map[string]interface{} `json:"params,omitempty"`
	// Vault autofill (vaultFill). The password is a secret: these fields are
	// never logged, and no log line may carry a whole clientMsg.
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	// Origin is scheme://host[:port] of the URL the picker was opened for. The
	// fill is refused unless the page is still that origin.
	Origin string `json:"origin,omitempty"`
}

// vaultSocketTimeout bounds one vaultFill or vaultCollect evaluation.
const vaultSocketTimeout = 5 * time.Second

// consoleEvalTimeout bounds how long the socket waits for one DevConsole
// evaluation, including an awaited page promise. A synchronous script keeps
// running in the page after this; a promise that never settles is abandoned.
const consoleEvalTimeout = 30 * time.Second

// evalRequest is one queued DevConsole evaluation, correlated by requestId and
// stamped with the main-frame navigation generation at enqueue time.
type evalRequest struct {
	requestID  string
	expression string
	generation uint64
}

// marshalEvalResult builds the correlated reply to a DevConsole eval.
func marshalEvalResult(requestID, level, text string, ts int64) []byte {
	b, _ := json.Marshal(map[string]any{
		"t": "evalResult", "requestId": requestID, "level": level, "text": text, "ts": ts,
	})
	return b
}

// Optional interface: vault autofill in Chrome mode (vault_observer.go). Kept
// out of chromeTarget so test fakes need not implement it.
type vaultTarget interface {
	VaultFill(ctx context.Context, username, password, origin string) error
	VaultCollect(ctx context.Context) (username, password string, err error)
}

// cdpSink implements cdp.FrameSink by forwarding to the single writer channel,
// via entry's closed-guard so a send never races entry.closeDone().
type cdpSink struct {
	entry *cdpSocketEntry
}

func (s *cdpSink) Frame(width, height uint32, jpeg []byte) {
	buf := make([]byte, 8+len(jpeg))
	binary.BigEndian.PutUint32(buf[0:4], width)
	binary.BigEndian.PutUint32(buf[4:8], height)
	copy(buf[8:], jpeg)
	s.entry.trySend(wsOut{isBinary: true, data: buf})
}

func (s *cdpSink) Console(ev cdp.ConsoleEvent) {
	m := map[string]any{"t": "console", "level": ev.Level, "args": ev.Args, "ts": ev.TS}
	b, _ := json.Marshal(m)
	s.entry.trySend(wsOut{data: b})
}

func (s *cdpSink) Network(ev cdp.NetworkEvent) {
	m := map[string]any{
		"t":          "network",
		"requestId":  ev.RequestID,
		"method":     ev.Method,
		"url":        ev.URL,
		"status":     ev.Status,
		"durationMs": ev.DurationMs,
		"ts":         ev.TS,
		"size":       ev.Size,
	}
	if ev.Blocked != "" {
		m["blocked"] = ev.Blocked
	}
	if ev.ContentType != "" {
		m["contentType"] = ev.ContentType
	}
	if len(ev.RequestHeaders) > 0 {
		m["requestHeaders"] = ev.RequestHeaders
	}
	if len(ev.ResponseHeaders) > 0 {
		m["responseHeaders"] = ev.ResponseHeaders
	}
	if ev.PostData != "" {
		m["postData"] = ev.PostData
	}
	b, _ := json.Marshal(m)
	s.entry.trySend(wsOut{data: b})
}

// FileChooser asks the SPA to open a native file picker for the page's
// intercepted <input type=file>; the picked files come back through
// POST /api/browse/upload → Server.SetFiles.
func (s *cdpSink) FileChooser(multiple bool) {
	b, _ := json.Marshal(map[string]any{"t": "fileChooser", "multiple": multiple})
	s.entry.trySend(wsOut{data: b})
}

// VaultCaptured hands a submitted login to the SPA, which shows the save
// prompt. The page URL is not sent: the SPA uses its own known URL.
func (s *cdpSink) VaultCaptured(username, password string) {
	b, _ := json.Marshal(map[string]any{"t": "vaultCaptured", "username": username, "password": password})
	s.entry.trySend(wsOut{data: b})
}

// VaultRequestFill tells the SPA the in-field icon was clicked, so it opens
// the picker. The fill follows only from the SPA's own vaultFill reply.
func (s *cdpSink) VaultRequestFill() {
	b, _ := json.Marshal(map[string]any{"t": "vaultRequestFill"})
	s.entry.trySend(wsOut{data: b})
}

func (s *cdpSink) Performance(metrics map[string]float64) {
	m := map[string]any{"t": "performance", "metrics": metrics}
	b, _ := json.Marshal(m)
	s.entry.trySend(wsOut{data: b})
}

func (s *cdpSink) Error(msg string) {
	m := map[string]any{"t": "error", "message": msg}
	b, _ := json.Marshal(m)
	s.entry.trySend(wsOut{data: b})
	s.entry.trySend(wsOut{isClose: true, closeCode: 1011, closeText: msg})
}

func marshalError(msg string) []byte {
	m := map[string]any{"t": "error", "message": msg}
	b, _ := json.Marshal(m)
	return b
}

// domNodeIDParam reads the "nodeId" param a client sent. JSON numbers decode
// as float64; a string form is accepted too so a caller that kept the id as a
// string still resolves.
func domNodeIDParam(params map[string]interface{}) int {
	v, ok := params["nodeId"]
	if !ok {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case string:
		if parsed, err := strconv.Atoi(n); err == nil {
			return parsed
		}
	}
	return 0
}

// Optional interface: DOM.pushNodesByBackendIdsToFrontend (the context menu and
// picker map a stable backendNodeId to the current document's nodeId). Kept
// out of chromeTarget so test fakes need not implement it.
type pushNodesTarget interface {
	PushNodesByBackendIdsToFrontend(ctx context.Context, backendNodeIds []int) (map[string]any, error)
}

// Optional interface: canvas CSS px -> layout CSS px for forwarded input,
// declared like the other capability interfaces below so a fake target that
// never receives input need not implement it.
type inputScaleTarget interface {
	InputScale() float64
}

// domPositiveInt decodes a JSON number that must be a positive integer id.
// Anything else (missing, fractional, zero, negative, a string) reports false,
// so a malformed id never reaches Chrome as a 0.
func domPositiveInt(v interface{}) (int, bool) {
	n, ok := v.(float64)
	if !ok || n < 1 || n != math.Trunc(n) || n > math.MaxInt32 {
		return 0, false
	}
	return int(n), true
}

// domBackendNodeIDsParam reads the "backendNodeIds" array a client sent. It
// must be non-empty and every entry a positive integer id.
func domBackendNodeIDsParam(params map[string]interface{}) ([]int, error) {
	raw, ok := params["backendNodeIds"].([]interface{})
	if !ok || len(raw) == 0 {
		return nil, errors.New("invalid_backend_node_ids")
	}
	ids := make([]int, 0, len(raw))
	for _, v := range raw {
		id, ok := domPositiveInt(v)
		if !ok {
			return nil, errors.New("invalid_backend_node_ids")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// marshalDetached tells an older viewer that another client took the shared
// tab's screencast. Distinct from marshalError on purpose: the client treats
// "error" as fatal (Chrome missing/unsupported) and stops reconnecting, but a
// detached viewer keeps the panel and offers an explicit "Take over" action.
func marshalDetached(reason string) []byte {
	m := map[string]any{"t": "detached", "reason": reason}
	b, _ := json.Marshal(m)
	return b
}

// socketInputScale converts the canvas CSS pixels the SPA sends into the
// layout CSS pixels Chrome accepts for input (the page is laid out at
// viewport/zoom). A target that exposes no zoom reports 1.
func socketInputScale(target chromeTarget) float64 {
	if st, ok := target.(inputScaleTarget); ok {
		return st.InputScale()
	}
	return 1
}

// handleCDP upgrades the per-stateKey WebSocket that carries screencast frames,
// telemetry, and input. The wire format is defined in the plan's § Interfaces
// produced.
func (s *Server) handleCDP(w http.ResponseWriter, r *http.Request) {
	s.ServeCDP(w, r, nil)
}

// ServeCDP is handleCDP with a caller-supplied upgrade response header. The
// main server mounts it at /api/browse/cdp/{stateKey} so a client that cannot
// reach the separate browse listener (a phone over Tailscale) still gets the
// Chrome screencast through the main origin; respHeader carries the echoed
// ocode.bearer. subprotocol the main server's auth may have required.
func (s *Server) ServeCDP(w http.ResponseWriter, r *http.Request, respHeader http.Header) {
	// Extract stateKey from /b/{stateKey}/__cdp (Go 1.22 pattern).
	stateKey := r.PathValue("stateKey")
	if stateKey == "" {
		// Fallback for httptest direct calls without pattern.
		p := strings.TrimPrefix(r.URL.Path, "/b/")
		if parts := strings.SplitN(p, "/", 2); len(parts) == 2 && parts[1] == "__cdp" {
			stateKey = parts[0]
		}
	}
	if stateKey == "" {
		http.Error(w, "browse: missing state key", http.StatusBadRequest)
		return
	}
	grant := r.URL.Query().Get("__grant")
	if grant == "" {
		http.Error(w, "browse: missing grant", http.StatusUnauthorized)
		return
	}
	cookieVal, sk, ok := s.auth.redeem(grant)
	if !ok {
		http.Error(w, "browse: invalid grant", http.StatusUnauthorized)
		return
	}
	if sk != stateKey {
		http.Error(w, "browse: state key mismatch", http.StatusForbidden)
		return
	}
	// The grant's project pool (if any) decides which pooled Chrome
	// context this panel's target joins, so its login matches its
	// sibling surfaces of the same project.
	partition := s.auth.sessionPartition(cookieVal)
	expectedOrigin := s.spaOriginFor(stateKey)
	origin := r.Header.Get("Origin")
	if origin != expectedOrigin {
		http.Error(w, "browse: origin mismatch", http.StatusForbidden)
		return
	}

	// Upgrade. CheckOrigin re-validates after redeem (grant already consumed).
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin: func(r *http.Request) bool {
			return r.Header.Get("Origin") == s.spaOriginFor(stateKey)
		},
	}
	conn, err := upgrader.Upgrade(w, r, respHeader)
	if err != nil {
		s.log.Printf("browse cdp: upgrade failed: %v", err)
		return
	}

	// If no manager (e.g. in tests without init, or chrome not configured), fail gracefully.
	if s.cdp == nil {
		b, _ := json.Marshal(map[string]any{"t": "error", "message": "chrome not found — set browser.chrome_path"})
		_ = conn.WriteMessage(websocket.TextMessage, b)
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(1011, "chrome not found"))
		_ = conn.Close()
		return
	}

	send := make(chan wsOut, 32)
	entry := &cdpSocketEntry{
		send:   send,
		done:   make(chan struct{}),
		wsConn: conn,
		closeFn: func(code int, text string) error {
			// Used by Revoke to close this connection. WriteControl (unlike
			// WriteMessage) is safe to call concurrently with the writer
			// goroutine's WriteMessage calls per gorilla/websocket's
			// concurrency contract, so this doesn't race the single writer.
			_ = conn.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, text), time.Now().Add(time.Second))
			return conn.Close()
		},
	}
	sink := &cdpSink{entry: entry}

	// Handle replacement: a second socket for the same key (a shared browser tab
	// opened on another device) takes over. The manager keeps ONE sink per
	// target, so the old viewer cannot keep streaming. Tell it DETACHED, not
	// "error": an error is fatal in the client (chrome missing / unsupported),
	// while detached asks the user to take the view back. The close code is
	// still 1011 because the socket is going away; the frame is what the client
	// acts on.
	s.cdpMu.Lock()
	if old, ok := s.cdpSocks[stateKey]; ok {
		old.trySend(wsOut{data: marshalDetached("superseded")})
		old.trySend(wsOut{isClose: true, closeCode: 1011, closeText: "superseded"})
		// Do not delete old yet; its writer will clean up, but we replace map entry now.
	}
	s.cdpSocks[stateKey] = entry
	s.cdpMu.Unlock()

	// Attach to Chrome (or fake). Handle known errors with JSON error+1011.
	attachCtx := cdp.WithPartition(r.Context(), partition)
	target, err := s.cdp.AttachPartition(attachCtx, partition, stateKey, sink)
	if err != nil {
		msg := err.Error()
		if errors.Is(err, cdp.ErrUnsupportedPlatform) {
			msg = "Chrome mode is not supported on Windows yet"
		}
		// For ErrChromeNotFound keep its message as is (matches spec text).
		b, _ := json.Marshal(map[string]any{"t": "error", "message": msg})
		_ = conn.WriteMessage(websocket.TextMessage, b)
		_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(1011, msg))
		_ = conn.Close()
		s.cdpMu.Lock()
		if cur, ok := s.cdpSocks[stateKey]; ok && cur == entry {
			delete(s.cdpSocks, stateKey)
		}
		s.cdpMu.Unlock()
		return
	}

	// Writer goroutine: single writer for this conn (gorilla concurrency rule).
	type consoleEvalTarget interface {
		ConsoleEval(context.Context, string) (string, bool, error)
	}
	type navigationGenTarget interface {
		NavigationGen() uint64
	}
	evalTarget, hasEval := target.(consoleEvalTarget)
	navGenTarget, hasNavGen := target.(navigationGenTarget)
	evalQueue := make(chan evalRequest, 64)
	// evalCtx is cancelled when the writer exits or the connection tears down,
	// so an in-flight evaluation stops waiting along with the socket.
	evalCtx, evalCancel := context.WithCancel(context.Background())
	evalDone := make(chan struct{})

	doneWriter := make(chan struct{})
	writeOut := func(msg wsOut) bool {
		if msg.isClose {
			_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(msg.closeCode, msg.closeText))
			return false
		}
		if msg.isBinary {
			_ = conn.WriteMessage(websocket.BinaryMessage, msg.data)
		} else {
			_ = conn.WriteMessage(websocket.TextMessage, msg.data)
		}
		return true
	}
	go func() {
		defer func() {
			evalCancel()
			entry.closeDone()
			close(doneWriter)
		}()
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case msg := <-send:
				if !writeOut(msg) {
					return
				}
			case <-entry.done:
				// Final flush: messages already queued when teardown asked
				// the writer to stop still go out before it exits.
				for {
					select {
					case msg := <-send:
						if !writeOut(msg) {
							return
						}
					default:
						return
					}
				}
			case <-ticker.C:
				_ = conn.WriteControl(websocket.PingMessage, []byte{}, time.Now().Add(10*time.Second))
			}
		}
	}()

	// Sync the authoritative recording state so the performance tab never
	// claims "recording" while the CDP domain is disabled (or vice versa).
	// Re-sent on every attach, including reconnects.
	if b, merr := json.Marshal(map[string]any{"t": "perfState", "recording": target.PerfRecording()}); merr == nil {
		entry.trySend(wsOut{data: b})
	}

	// DevConsole evals run one at a time in submission order on this socket:
	// a later script sees the state an earlier one set, and eval results match
	// the order the user ran them. Results use the blocking FIFO send so frame
	// bursts cannot drop them. Page console rows are a separate best-effort
	// stream (a lossy CDP subscription and trySend): they may be dropped and
	// are not ordered relative to the result (the CDP console handler runs in
	// its own goroutine).
	crashguard.Go(func() {
		defer close(evalDone)
		for {
			select {
			case <-entry.done:
				return
			default:
			}
			select {
			case <-entry.done:
				return
			case req := <-evalQueue:
				level, text := "log", ""
				switch {
				case hasNavGen && navGenTarget.NavigationGen() != req.generation:
					// The page changed while this eval waited in the queue:
					// never run it against the new document.
					level, text = "error", "Page navigated — script not run"
				case !hasEval:
					level, text = "error", "Script execution is not available on this tab"
				default:
					ctx, cancel := context.WithTimeout(evalCtx, consoleEvalTimeout)
					out, isError, err := evalTarget.ConsoleEval(ctx, req.expression)
					cancel()
					if err != nil {
						out, isError = err.Error(), true
					}
					text = out
					if isError {
						level = "error"
					}
				}
				if !entry.sendBlocking(wsOut{data: marshalEvalResult(req.requestID, level, text, time.Now().UnixMilli())}) {
					return
				}
			}
		}
	})

	// User input runs on its own ordered queue so a slow renderer ack never
	// blocks the reader (and every later click) behind a wheel burst.
	input := newInputQueue(func(what string, err error) {
		s.log.Printf("browse cdp: %s for %s: %v", what, stateKey, err)
	})
	defer input.close()

	// Reader loop (this goroutine).
	// Ensure Detach on exit, not Revoke.
	defer func() {
		// Signal writer to exit if still running.
		target.DetachSink(sink)
		s.cdpMu.Lock()
		if cur, ok := s.cdpSocks[stateKey]; ok && cur == entry {
			delete(s.cdpSocks, stateKey)
		}
		s.cdpMu.Unlock()
		// Wake the eval worker and writer (never closes send, so a racing
		// trySend cannot panic), then let both finish (with timeout).
		evalCancel()
		entry.closeDone()
		select {
		case <-evalDone:
		case <-time.After(time.Second):
		}
		select {
		case <-doneWriter:
		case <-time.After(time.Second):
		}
		_ = conn.Close()
	}()

	// Configure read deadlines/pong handler.
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			// Client closed or error.
			break
		}
		if mt != websocket.TextMessage {
			continue
		}
		var cm clientMsg
		if err := json.Unmarshal(data, &cm); err != nil {
			// A vault message carries a password, and a SyntaxError quotes the byte
			// it failed on, so only the position and field name are logged.
			var syn *json.SyntaxError
			var typ *json.UnmarshalTypeError
			switch {
			case errors.As(err, &syn):
				s.log.Printf("browse cdp: malformed client JSON at byte %d", syn.Offset)
			case errors.As(err, &typ):
				s.log.Printf("browse cdp: client JSON field %q has the wrong type", typ.Field)
			default:
				s.log.Printf("browse cdp: malformed client JSON")
			}
			continue
		}
		// Dispatch.
		switch cm.T {
		case "nav":
			_ = target.Navigate(context.Background(), cm.URL)
		case "back":
			_ = target.Back(context.Background())
		case "forward":
			_ = target.Forward(context.Background())
		case "reload":
			_ = target.Reload(context.Background())
		case "fileChooserCancel":
			// User dismissed the picker: drop the pending chooser so a stale
			// upload cannot land in a later input.
			if err := target.SetFiles(context.Background(), nil); err != nil && !errors.Is(err, cdp.ErrNoFileChooser) {
				s.log.Printf("browse cdp: cancel file chooser for %s: %v", stateKey, err)
			}
		case "resize":
			dpr := cm.DPR
			if dpr == 0 {
				dpr = 1
			}
			_ = target.Resize(context.Background(), cm.W, cm.H, dpr)
		case "device":
			// Optional method, like zoom/touch: the chromeTarget interface stays
			// narrow so test fakes need not implement it.
			if dt, ok := target.(interface {
				SetDevice(context.Context, *cdp.DeviceViewport) error
			}); ok {
				var dev *cdp.DeviceViewport
				if cm.Device != nil {
					dev = &cdp.DeviceViewport{
						W: cm.Device.W, H: cm.Device.H, DPR: cm.Device.DPR,
						Mobile:  cm.Device.Mobile,
						ScreenW: cm.Device.ScreenW, ScreenH: cm.Device.ScreenH,
						Orientation: cm.Device.Orientation,
						UserAgent:   cm.Device.UserAgent, Platform: cm.Device.Platform,
					}
				}
				if err := dt.SetDevice(context.Background(), dev); err != nil {
					s.log.Printf("browse cdp: device for %s: %v", stateKey, err)
				}
			}
		case "network":
			// Optional method, like device/zoom/touch: the chromeTarget interface
			// stays narrow so test fakes need not implement it.
			if nt, ok := target.(interface {
				SetNetworkConditions(context.Context, *cdp.NetworkConditions) error
			}); ok {
				var nc *cdp.NetworkConditions
				if cm.Network != nil {
					nc = &cdp.NetworkConditions{
						Latency:            cm.Network.Latency,
						DownloadThroughput: cm.Network.DownloadThroughput,
						UploadThroughput:   cm.Network.UploadThroughput,
					}
				}
				if err := nt.SetNetworkConditions(context.Background(), nc); err != nil {
					s.log.Printf("browse cdp: network for %s: %v", stateKey, err)
				}
			}
		case "mouse":
			scale := socketInputScale(target)
			input.pushMouse(target, cdp.MouseEvent{
				Kind:       cm.Kind,
				X:          cm.X * scale,
				Y:          cm.Y * scale,
				Button:     cm.Button,
				Buttons:    cm.Buttons,
				ClickCount: cm.ClickCount,
				DeltaX:     cm.DeltaX * scale,
				DeltaY:     cm.DeltaY * scale,
				Modifiers:  cm.Modifiers,
			})
		case "key":
			ev := cdp.KeyEvent{
				Kind:       cm.Kind,
				Key:        cm.Key,
				Code:       cm.Code,
				Text:       cm.Text,
				Modifiers:  cm.Modifiers,
				AutoRepeat: cm.AutoRepeat,
			}
			input.push("key "+cm.Kind, func(ctx context.Context) error { return target.Key(ctx, ev) })
		case "zoom":
			if zt, ok := target.(interface {
				SetZoom(context.Context, float64) error
			}); ok {
				if err := zt.SetZoom(context.Background(), cm.Factor); err != nil {
					s.log.Printf("browse cdp: zoom for %s: %v", stateKey, err)
				}
			}
		case "touch":
			if tt, ok := target.(interface {
				Touch(context.Context, cdp.TouchEvent) error
			}); ok {
				ev := cdp.TouchEvent{Kind: cm.Kind, Modifiers: cm.Modifiers}
				scale := socketInputScale(target)
				for _, p := range cm.Points {
					ev.Points = append(ev.Points, cdp.TouchPoint{ID: p.ID, X: p.X * scale, Y: p.Y * scale})
				}
				input.push("touch "+cm.Kind, func(ctx context.Context) error { return tt.Touch(ctx, ev) })
			}
		case "insertText":
			// Host clipboard paste / IME commit → caret insertion. Optional
			// method: the chromeTarget interface is intentionally not extended.
			if it, ok := target.(interface {
				InsertText(context.Context, string) error
			}); ok {
				text := cm.Text
				input.push("insertText", func(ctx context.Context) error { return it.InsertText(ctx, text) })
			}
		case "eval":
			// DevConsole prompt: queue in submission order for the single eval
			// worker. The reader never blocks; a full queue gets its own error
			// reply instead of silently dropping the request.
			req := evalRequest{requestID: cm.RequestID, expression: cm.Expression}
			if hasNavGen {
				req.generation = navGenTarget.NavigationGen()
			}
			select {
			case evalQueue <- req:
			default:
				reqID := req.requestID
				crashguard.Go(func() {
					entry.sendBlocking(wsOut{data: marshalEvalResult(reqID, "error", "Console eval queue is full — script not run", time.Now().UnixMilli())})
				})
			}
		case "vaultFill":
			// Fill the top frame's login from the SPA's picker choice. It runs on the
			// ordered input queue, so it lands between the input around it. The
			// closure logs fixed lines and returns nil: the queue's own failure log
			// would print the error, and an error can carry page content. The
			// deadline is the vault budget, not the queue's per-call one.
			if vt, ok := target.(vaultTarget); ok {
				username, password, origin := cm.Username, cm.Password, cm.Origin
				input.push("vaultFill", func(_ context.Context) error {
					ctx, cancel := context.WithTimeout(context.Background(), vaultSocketTimeout)
					defer cancel()
					switch err := vt.VaultFill(ctx, username, password, origin); {
					case errors.Is(err, cdp.ErrVaultOriginMismatch):
						s.log.Printf("browse cdp: vault fill refused for %s: the page origin does not match", stateKey)
					case err != nil:
						s.log.Printf("browse cdp: vault fill failed for %s", stateKey)
					}
					return nil
				})
			}
		case "vaultCollect":
			// Read the page's current login; a password goes back as vaultCaptured.
			// Queued like vaultFill, so the reply cannot overtake the input before it.
			if vt, ok := target.(vaultTarget); ok {
				input.push("vaultCollect", func(_ context.Context) error {
					ctx, cancel := context.WithTimeout(context.Background(), vaultSocketTimeout)
					defer cancel()
					user, pass, err := vt.VaultCollect(ctx)
					if err != nil {
						s.log.Printf("browse cdp: vault collect failed for %s", stateKey)
						return nil
					}
					if pass != "" {
						if b, merr := json.Marshal(map[string]any{"t": "vaultCaptured", "username": user, "password": pass}); merr == nil {
							entry.trySend(wsOut{data: b})
						}
					}
					return nil
				})
			}
		case "getSelection":
			// Copy bridge: report the page's selected text so the SPA can
			// write it to the host clipboard.
			if st, ok := target.(interface {
				SelectionText(context.Context) (string, error)
			}); ok {
				text, err := st.SelectionText(context.Background())
				if err != nil {
					s.log.Printf("browse cdp: getSelection for %s: %v", stateKey, err)
					break
				}
				if b, merr := json.Marshal(map[string]any{"t": "selection", "text": text}); merr == nil {
					select {
					case send <- wsOut{data: b}:
					default:
					}
				}
			}
		case "getResponseBody":
			body, isBase64, truncated, err := target.GetResponseBody(context.Background(), cm.RequestID)
			resp := map[string]any{"t": "responseBody", "requestId": cm.RequestID}
			if err != nil {
				resp["error"] = err.Error()
			} else {
				resp["body"] = body
				resp["base64Encoded"] = isBase64
				resp["truncated"] = truncated
			}
			b, _ := json.Marshal(resp)
			select {
			case send <- wsOut{data: b}:
			default:
			}
		case "scrollTo":
			// Restore a persisted scroll offset (CSS px in cm.Y). Best-effort:
			// the page may still be rendering; the SPA retries a few times.
			// The concrete *cdp.Target offers ScrollTo/ScrollY but the
			// chromeTarget interface is intentionally NOT extended (test
			// fakes must not grow new required methods) - assert optionally.
			if st, ok := target.(interface {
				ScrollTo(context.Context, float64, float64) error
			}); ok {
				_ = st.ScrollTo(context.Background(), 0, cm.Y)
			}
		case "getScroll":
			// Report the live scroll offset so the SPA can persist it.
			if st, ok := target.(interface {
				ScrollY(context.Context) (float64, error)
			}); ok {
				if y, err := st.ScrollY(context.Background()); err == nil {
					if b, merr := json.Marshal(map[string]any{"t": "scroll", "y": y}); merr == nil {
						select {
						case send <- wsOut{data: b}:
						default:
						}
					}
				}
			}
		case "cdp_request":
			// DOM.* requests used by the inspector and context-menu lookup.
			// Reuse string requestId correlation from the client. A whole-page
			// getDocument is much slower than a node lookup, so it gets its own
			// bound rather than widening every request's timeout.
			timeout := 5 * time.Second
			if cm.Method == "DOM.getDocument" {
				timeout = 15 * time.Second
			}
			reqCtx, reqCancel := context.WithTimeout(context.Background(), timeout)
			crashguard.Go(func() {
				defer reqCancel()
				resp := map[string]any{"t": "cdp_response", "requestId": cm.RequestID}
				switch cm.Method {
				case "DOM.getNodeForLocation":
					if nl, ok := target.(nodeLocationTarget); ok {
						loc, err := nl.GetNodeForLocation(reqCtx, int(cm.X), int(cm.Y))
						if err != nil {
							resp["error"] = err.Error()
						} else {
							resp["result"] = loc
						}
					} else {
						resp["error"] = cdp.ErrDisconnected
					}
				case "DOM.describeNode":
					if dn, ok := target.(describeNodeTarget); ok {
						opts := map[string]any{"depth": 0, "pierce": false}
						// backendNodeId is the stable form; the context menu sends it
						// because a fresh getNodeForLocation may carry no nodeId.
						if v, has := cm.Params["backendNodeId"]; has {
							bid, ok := domPositiveInt(v)
							if !ok {
								resp["error"] = "invalid_backend_node_id"
								break
							}
							opts["backendNodeId"] = bid
						}
						result, err := dn.DescribeNode(reqCtx, domNodeIDParam(cm.Params), opts)
						if err != nil {
							resp["error"] = err.Error()
						} else {
							resp["result"] = result
						}
					} else {
						resp["error"] = cdp.ErrDisconnected
					}
				case "DOM.getDocument":
					if gd, ok := target.(getDocumentTarget); ok {
						result, err := gd.GetDocument(reqCtx, -1)
						if err != nil {
							resp["error"] = err.Error()
						} else {
							resp["result"] = result
						}
					} else {
						resp["error"] = cdp.ErrDisconnected
					}
				case "DOM.getBoxModel":
					if gb, ok := target.(getBoxModelTarget); ok {
						result, err := gb.GetBoxModel(reqCtx, domNodeIDParam(cm.Params))
						if err != nil {
							resp["error"] = err.Error()
						} else {
							resp["result"] = result
						}
					} else {
						resp["error"] = cdp.ErrDisconnected
					}
				case "DOM.pushNodesByBackendIdsToFrontend":
					if pn, ok := target.(pushNodesTarget); ok {
						ids, err := domBackendNodeIDsParam(cm.Params)
						if err != nil {
							resp["error"] = err.Error()
						} else if result, err := pn.PushNodesByBackendIdsToFrontend(reqCtx, ids); err != nil {
							resp["error"] = err.Error()
						} else {
							resp["result"] = result
						}
					} else {
						resp["error"] = cdp.ErrDisconnected
					}
				default:
					resp["error"] = "unknown_method: " + cm.Method
				}
				if b, merr := json.Marshal(resp); merr == nil {
					entry.trySend(wsOut{data: b})
				}
			})
		case "perfStart", "perfStop":
			// Toggle metrics collection. Errors are reported back in the
			// perfState ack (not discarded) so the tab stays in sync with
			// the authoritative backend state.
			var perr error
			if cm.T == "perfStart" {
				perr = target.PerfStart(context.Background())
			} else {
				perr = target.PerfStop(context.Background())
			}
			presp := map[string]any{"t": "perfState", "recording": target.PerfRecording()}
			if perr != nil {
				presp["error"] = perr.Error()
				s.log.Printf("browse cdp: %s for %s: %v", cm.T, stateKey, perr)
			}
			if pb, merr := json.Marshal(presp); merr == nil {
				select {
				case send <- wsOut{data: pb}:
				default:
				}
			}
		default:
			s.log.Printf("browse cdp: unknown client t=%q", cm.T)
		}
	}
}
