package cdp

import (
	"bytes"
	"encoding/json"
	"io"
	"sync"
)

// stubCall records a CDP call received by the stub server.
type stubCall struct {
	Method    string
	SessionID string
	Params    json.RawMessage
}

// stubChrome is a fake CDP server over io.Pipe speaking \0 framing.
// It replies with canned results and lets tests inject events.
type stubChrome struct {
	rCh     *io.PipeReader // server reads commands from here
	wCh     *io.PipeWriter // server writes responses/events here
	conn    *Conn
	callsMu sync.Mutex
	calls   []stubCall
	seq     int
	// beforeReply, when set, runs after a command is recorded and before its
	// reply is written — lets a test inject events that race the reply.
	beforeReply func(method, sessionID string)
	// overrides replaces the canned reply for a method (see SetResult).
	overrides map[string]any
	// failures makes a method reply with a CDP error (see SetFailure).
	failures map[string]string
	// replyGate, when it returns a channel, holds that command's reply until
	// the channel is closed. The reply is written from its own goroutine, so
	// the stub keeps reading later commands meanwhile (see SetReplyGate).
	replyGate func(method string, params json.RawMessage) <-chan struct{}
	// responder, when set, answers a command by method and session (see
	// SetResponder). handled=false falls through to the usual replies.
	responder func(method, sessionID string, params json.RawMessage) (result any, errMsg string, handled bool)
}

// newStubChrome creates a pipe pair and a Conn. The returned conn is what
// the Manager should use; the stubChrome owns the server side.
func newStubChrome() *stubChrome {
	wR, wW := io.Pipe()
	rR, rW := io.Pipe()
	c := NewConn(rR, wW)
	sc := &stubChrome{rCh: wR, wCh: rW, conn: c}
	go sc.serve()
	return sc
}

func (s *stubChrome) Conn() *Conn { return s.conn }

func (s *stubChrome) Close() {
	_ = s.conn.Close()
	_ = s.rCh.Close()
	_ = s.wCh.Close()
}

// SetResult makes every later reply to method carry result instead of the
// canned default. Methods without an override keep their existing replies.
func (s *stubChrome) SetResult(method string, result any) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	if s.overrides == nil {
		s.overrides = map[string]any{}
	}
	s.overrides[method] = result
}

// SetFailure makes every later call to method reply with a CDP error.
func (s *stubChrome) SetFailure(method, message string) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	if s.failures == nil {
		s.failures = map[string]string{}
	}
	s.failures[method] = message
}

// ClearFailure lets later calls to method succeed again (see SetFailure).
func (s *stubChrome) ClearFailure(method string) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	delete(s.failures, method)
}

// SetReplyGate installs a gate consulted for every command reply.
func (s *stubChrome) SetReplyGate(gate func(method string, params json.RawMessage) <-chan struct{}) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	s.replyGate = gate
}

// SetResponder installs a per-command responder. Unlike SetResult it can give
// two sessions different replies to the same method.
func (s *stubChrome) SetResponder(fn func(method, sessionID string, params json.RawMessage) (result any, errMsg string, handled bool)) {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	s.responder = fn
}

func (s *stubChrome) Calls() []stubCall {
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	cp := make([]stubCall, len(s.calls))
	copy(cp, s.calls)
	return cp
}

func (s *stubChrome) CallsFor(method string) []stubCall {
	var out []stubCall
	for _, c := range s.Calls() {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

func (s *stubChrome) serve() {
	// Read \0-terminated frames from rCh, reply.
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := s.rCh.Read(tmp)
		if n > 0 {
			buf = append(buf, tmp[:n]...)
			for {
				idx := bytes.IndexByte(buf, 0)
				if idx < 0 {
					break
				}
				frame := buf[:idx]
				buf = buf[idx+1:]
				s.handleFrame(frame)
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *stubChrome) handleFrame(frame []byte) {
	var msg struct {
		ID        *int64          `json:"id"`
		Method    string          `json:"method"`
		Params    json.RawMessage `json:"params"`
		SessionID string          `json:"sessionId"`
	}
	if err := json.Unmarshal(frame, &msg); err != nil {
		return
	}
	if msg.ID != nil {
		s.callsMu.Lock()
		s.calls = append(s.calls, stubCall{Method: msg.Method, SessionID: msg.SessionID, Params: msg.Params})
		s.seq++
		seq := s.seq
		s.callsMu.Unlock()

		// Build canned result
		var result any
		s.callsMu.Lock()
		override, hasOverride := s.overrides[msg.Method]
		s.callsMu.Unlock()
		switch msg.Method {
		case "Target.createBrowserContext":
			result = map[string]string{"browserContextId": jsonBrowserContextID(seq)}
		case "Target.createTarget":
			result = map[string]string{"targetId": jsonTargetID(seq)}
		case "Target.attachToTarget":
			result = map[string]string{"sessionId": jsonSessionID(seq)}
		case "Target.getBrowserContexts":
			result = map[string]any{"browserContextIds": []string{}}
		default:
			result = map[string]any{}
		}
		if hasOverride {
			result = override
		}
		if s.beforeReply != nil {
			s.beforeReply(msg.Method, msg.SessionID)
		}
		raw, _ := json.Marshal(result)
		reply := map[string]any{"id": *msg.ID, "result": json.RawMessage(raw)}
		s.callsMu.Lock()
		failMsg, failing := s.failures[msg.Method]
		gate := s.replyGate
		responder := s.responder
		s.callsMu.Unlock()
		if responder != nil {
			if res, errMsg, handled := responder(msg.Method, msg.SessionID, msg.Params); handled {
				failing, failMsg = errMsg != "", errMsg
				if !failing {
					raw, _ := json.Marshal(res)
					reply = map[string]any{"id": *msg.ID, "result": json.RawMessage(raw)}
				}
			}
		}
		if failing {
			reply = map[string]any{"id": *msg.ID, "error": map[string]any{"code": -32000, "message": failMsg}}
		}
		if msg.SessionID != "" {
			reply["sessionId"] = msg.SessionID
		}
		b, _ := json.Marshal(reply)
		b = append(b, 0)
		if gate != nil {
			if ch := gate(msg.Method, msg.Params); ch != nil {
				go func() {
					<-ch
					_, _ = s.wCh.Write(b)
				}()
				return
			}
		}
		_, _ = s.wCh.Write(b)
	} else {
		// Event from client — ignore
	}
}

func jsonBrowserContextID(n int) string { return "ctx-" + itoa(n) }
func jsonTargetID(n int) string         { return "target-" + itoa(n) }
func jsonSessionID(n int) string        { return "sess-" + itoa(n) }

func itoa(n int) string { return jsonNumber(n) }
func jsonNumber(n int) string {
	// avoid strconv import for tiny helper
	if n == 0 {
		return "0"
	}
	b := make([]byte, 0, 10)
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

// InjectEvent sends an event to the client Conn (Manager).
func (s *stubChrome) InjectEvent(sessionID, method string, params any) {
	b, _ := json.Marshal(params)
	msg := map[string]any{"method": method, "params": json.RawMessage(b)}
	if sessionID != "" {
		msg["sessionId"] = sessionID
	}
	j, _ := json.Marshal(msg)
	j = append(j, 0)
	_, _ = s.wCh.Write(j)
}

// InjectEventRaw sends a pre-marshaled params RawMessage.
func (s *stubChrome) InjectEventRaw(sessionID, method string, raw json.RawMessage) {
	msg := map[string]any{"method": method, "params": raw}
	if sessionID != "" {
		msg["sessionId"] = sessionID
	}
	j, _ := json.Marshal(msg)
	j = append(j, 0)
	_, _ = s.wCh.Write(j)
}
