package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// antigravityProtocolVersion is the ACP protocol version ocode speaks. The
// captured agent answers 1; any other value is refused at the handshake.
const antigravityProtocolVersion = 1

// antigravityCancelGrace bounds how long a cancelled turn waits for the agent
// to answer session/prompt with stopReason "cancelled" before the process is
// killed. A variable so tests can shorten it.
var antigravityCancelGrace = 5 * time.Second

// geminiBinary is the Gemini CLI executable, resolved through the login-shell
// PATH the same way claude is.
var geminiBinary = "gemini"

// The ACP wire structs below are defined here, not imported from internal/acp:
// internal/acp imports internal/agent, so importing it back would be a cycle.

// acpFrame is one inbound JSON-RPC frame: a response, a notification, or an
// agent-initiated request, distinguished by which of id/method is present.
type acpFrame struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *acpRPCError    `json:"error,omitempty"`
}

type acpRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// acpUpdate is the payload of a session/update notification. Content is raw
// because tool_call carries an array while message chunks carry one object.
type acpUpdate struct {
	SessionUpdate string          `json:"sessionUpdate"`
	Content       json.RawMessage `json:"content,omitempty"`
	ToolCallID    string          `json:"toolCallId,omitempty"`
	Title         string          `json:"title,omitempty"`
	Kind          string          `json:"kind,omitempty"`
	Status        string          `json:"status,omitempty"`
}

type acpUpdateParams struct {
	SessionID string    `json:"sessionId"`
	Update    acpUpdate `json:"update"`
}

type acpPermissionOption struct {
	OptionID string `json:"optionId"`
	Kind     string `json:"kind"`
}

type acpPermissionParams struct {
	Options  []acpPermissionOption `json:"options"`
	ToolCall struct {
		ToolCallID string `json:"toolCallId"`
		Kind       string `json:"kind"`
		Title      string `json:"title"`
	} `json:"toolCall"`
}

// antigravityPolicy holds the live permission callbacks of the client that
// started the current turn. Permission decisions read them per request, so a
// mode change takes effect on the next request, not at spawn.
type antigravityPolicy struct {
	mode func() PermissionMode
	auto func() bool
}

// antigravityProc is one running agent process with its JSON-RPC reader.
type antigravityProc struct {
	conn     *antigravityConn
	done     chan struct{} // closed when the reader exits
	killOnce sync.Once

	writeMu sync.Mutex

	mu           sync.Mutex
	nextID       int
	pending      map[string]chan acpFrame
	active       *antigravityTurn
	policy       antigravityPolicy
	acpSessionID string
}

func newAntigravityProc(conn *antigravityConn) *antigravityProc {
	p := &antigravityProc{
		conn:    conn,
		done:    make(chan struct{}),
		pending: map[string]chan acpFrame{},
	}
	crashguard.Go(p.readLoop)
	return p
}

// readLoop routes every inbound frame. It never blocks on an agent request:
// permission requests are answered inline and everything else gets an error.
func (p *antigravityProc) readLoop() {
	defer close(p.done)
	scanner := bufio.NewScanner(p.conn.stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var f acpFrame
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			emitDebug("ANTIGRAVITY", fmt.Sprintf("json parse error: %v (line=%s)", err, truncateCC(line, 200)))
			continue
		}
		switch {
		case f.Method != "" && len(f.ID) > 0:
			p.handleAgentRequest(f)
		case f.Method == "session/update":
			p.handleUpdate(f.Params)
		case f.Method != "":
			emitDebug("ANTIGRAVITY", "ignored notification "+f.Method)
		case len(f.ID) > 0:
			p.deliver(f)
		}
	}
	if err := scanner.Err(); err != nil {
		emitDebug("ANTIGRAVITY", fmt.Sprintf("scanner error: %v", err))
	}
	if p.conn.wait != nil {
		if err := p.conn.wait(); err != nil {
			emitDebug("ANTIGRAVITY", fmt.Sprintf("gemini exited: %v; stderr: %s", err, truncateCC(p.conn.stderr.String(), 800)))
		}
	}
}

// deliver hands a response to the request waiting on its id. The load
// response also ends the replay window, so frames after it are live again.
func (p *antigravityProc) deliver(f acpFrame) {
	key := string(f.ID)
	p.mu.Lock()
	ch := p.pending[key]
	delete(p.pending, key)
	p.mu.Unlock()
	if ch == nil {
		emitDebug("ANTIGRAVITY", "response with no pending request id="+key)
		return
	}
	ch <- f
}

// handleUpdate routes a session/update to the active turn. Updates outside a
// turn are logged and dropped.
func (p *antigravityProc) handleUpdate(raw json.RawMessage) {
	var params acpUpdateParams
	if err := json.Unmarshal(raw, &params); err != nil {
		emitDebug("ANTIGRAVITY", "bad session/update: "+err.Error())
		return
	}
	p.mu.Lock()
	turn := p.active
	p.mu.Unlock()
	if turn == nil {
		emitDebug("ANTIGRAVITY", "session/update outside a turn: "+params.Update.SessionUpdate)
		return
	}
	turn.apply(params.Update)
}

// handleAgentRequest answers requests the agent initiates. Only the permission
// request is understood; ocode advertises no fs or terminal capability, so any
// other request is refused with -32601.
func (p *antigravityProc) handleAgentRequest(f acpFrame) {
	if f.Method != "session/request_permission" {
		_ = p.replyError(f.ID, -32601, "method not found: "+f.Method)
		return
	}
	var req acpPermissionParams
	if err := json.Unmarshal(f.Params, &req); err != nil {
		_ = p.replyError(f.ID, -32602, "invalid params: "+err.Error())
		return
	}
	p.mu.Lock()
	policy := p.policy
	p.mu.Unlock()
	optionID := antigravityPermissionOption(policy, req.ToolCall.Kind, req.Options)
	var result map[string]any
	if optionID == "" {
		result = map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	} else {
		result = map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optionID}}
	}
	emitDebug("ANTIGRAVITY", fmt.Sprintf("permission %s (kind=%s) -> %q", req.ToolCall.Title, req.ToolCall.Kind, optionID))
	_ = p.reply(f.ID, result)
}

// antigravityPermissionOption picks the option id to answer a permission
// request with, decided from the live mode at the moment the request arrives.
// locked, sandbox and an unknown mode reject (sandbox because the Gemini shell
// is not wrapped). yolo allows. normal has no interactive ask in this transport,
// so it allows only edits when auto-permission is on, which is what claude's
// acceptEdits does. An empty return means no matching option: the request is
// answered with the cancelled outcome.
func antigravityPermissionOption(policy antigravityPolicy, toolKind string, options []acpPermissionOption) string {
	want := "reject_once"
	if policy.mode != nil {
		switch policy.mode() {
		case PermissionModeYOLO:
			want = "allow_once"
		case PermissionModeNormal:
			if policy.auto != nil && policy.auto() && toolKind == "edit" {
				want = "allow_once"
			}
		}
	}
	for _, opt := range options {
		if opt.Kind == want {
			return opt.OptionID
		}
	}
	return ""
}

// write serialises one frame onto the agent's stdin.
func (p *antigravityProc) write(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("antigravity: encode frame: %w", err)
	}
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	if _, err := p.conn.stdin.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("antigravity: write to gemini: %w", err)
	}
	return nil
}

func (p *antigravityProc) reply(id json.RawMessage, result any) error {
	return p.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (p *antigravityProc) replyError(id json.RawMessage, code int, message string) error {
	return p.write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

func (p *antigravityProc) notify(method string, params any) error {
	return p.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

// request sends a call and returns the channel its response lands on. onID runs
// under the proc lock once the id is allocated, before the frame is written, so
// the reader can never see the response before the state it depends on.
func (p *antigravityProc) request(method string, params any, onID func(key string)) (chan acpFrame, error) {
	p.mu.Lock()
	p.nextID++
	key := strconv.Itoa(p.nextID)
	ch := make(chan acpFrame, 1)
	p.pending[key] = ch
	if onID != nil {
		onID(key)
	}
	p.mu.Unlock()
	id, _ := strconv.Atoi(key)
	if err := p.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
		p.mu.Lock()
		delete(p.pending, key)
		p.mu.Unlock()
		return nil, err
	}
	return ch, nil
}

// exitError describes a dead process, with the tail of its stderr.
func (p *antigravityProc) exitError() error {
	if tail := p.conn.stderr.String(); tail != "" {
		return fmt.Errorf("antigravity: gemini process exited: %s", truncateCC(tail, 800))
	}
	return errors.New("antigravity: gemini process exited")
}

// await waits for one response. A response that lands at the same moment the
// process exits is still returned, not lost to select's random choice.
func (p *antigravityProc) await(ctx context.Context, ch chan acpFrame) (acpFrame, error) {
	select {
	case f := <-ch:
		return f, nil
	case <-p.done:
		select {
		case f := <-ch:
			return f, nil
		default:
		}
		return acpFrame{}, p.exitError()
	case <-ctx.Done():
		return acpFrame{}, ctx.Err()
	}
}

// alive reports whether the reader is still running.
func (p *antigravityProc) alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

// kill closes stdin and kills the process group. Stdin closing is the orphan
// guard when ocode itself dies: the agent sees EOF.
func (p *antigravityProc) kill() {
	p.killOnce.Do(func() {
		_ = p.conn.stdin.Close()
		p.conn.kill()
	})
}

// handshake runs initialize, then session/new. It never calls session/load:
// the captured agent replays the previous turn's answer after the load response,
// and no fixed rule can tell that replay from the new turn. A restart therefore
// starts a fresh ACP session, and the caller resends the transcript.
func (p *antigravityProc) handshake(ctx context.Context, workDir string) error {
	ch, err := p.request("initialize", map[string]any{"protocolVersion": antigravityProtocolVersion, "clientCapabilities": map[string]any{}}, nil)
	if err != nil {
		return err
	}
	f, err := p.await(ctx, ch)
	if err != nil {
		return err
	}
	if f.Error != nil {
		return fmt.Errorf("antigravity: initialize failed: %s", f.Error.Message)
	}
	var initRes struct {
		ProtocolVersion int `json:"protocolVersion"`
	}
	if err := json.Unmarshal(f.Result, &initRes); err != nil {
		return fmt.Errorf("antigravity: initialize result: %w", err)
	}
	if initRes.ProtocolVersion != antigravityProtocolVersion {
		return fmt.Errorf("antigravity: agent speaks ACP protocol %d, ocode speaks %d", initRes.ProtocolVersion, antigravityProtocolVersion)
	}

	ch, err = p.request("session/new", map[string]any{"cwd": workDir, "mcpServers": []any{}}, nil)
	if err != nil {
		return err
	}
	f, err = p.await(ctx, ch)
	if err != nil {
		return err
	}
	if f.Error != nil {
		return fmt.Errorf("antigravity: session/new failed: %s", f.Error.Message)
	}
	var newRes struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(f.Result, &newRes); err != nil || newRes.SessionID == "" {
		return fmt.Errorf("antigravity: session/new returned no sessionId")
	}
	p.mu.Lock()
	p.acpSessionID = newRes.SessionID
	p.mu.Unlock()
	return nil
}
