package mcpcli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/mcp"
	"github.com/u007/ocode/internal/mcplog"
	"github.com/u007/ocode/internal/peerctl"
	"github.com/u007/ocode/internal/version"
)

// `ocode mcp serve` is a stdio MCP server (newline-delimited JSON-RPC 2.0). It
// lets an outside AI tool drive live ocode sessions through the peer control
// sockets (internal/peerctl). It has no HTTP route: the only path to a session
// is the same-user Unix socket.
//
// stdout is the protocol. Nothing in this file, or anything it calls, may
// print to stdout; diagnostics go to stderr through the log package.

const (
	// serveProtocolDefault is answered when a client sends no protocolVersion.
	serveProtocolDefault = "2025-06-18"
	serveServerName      = "ocode"

	listDefaultLimit   = 50
	listMaxLimit       = 200
	searchDefaultLimit = 20
	searchMaxLimit     = 100
	openTabsDefault    = 50
	openTabsMax        = 200
	maxFromLen         = 40
)

// JSON-RPC error codes used by this server.
const (
	rpcParseError     = -32700
	rpcInvalidRequest = -32600
	rpcMethodNotFound = -32601
	rpcInvalidParams  = -32602
)

// toolSpec is one MCP tool. agentHidden marks the tools an agent started by
// ocode must not see: the ask resolvers (they would approve the agent's own
// asks) and the write tools (they would change the user's settings or projects).
// newMCPServer leaves them out when the server is guarded (see agentStarted).
type toolSpec struct {
	name        string
	description string
	schema      map[string]any
	agentHidden bool
	run         func(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error)
}

// mcpServer holds one stdio session. from is the requester name sent with every
// peer call; it is set once, by initialize.
type mcpServer struct {
	out     io.Writer
	guarded bool
	tools   map[string]toolSpec
	names   []string
	// transport and scopes label the MCP traffic log rows (internal/mcplog).
	// Both are set once by the constructor and read-only afterwards.
	transport string
	scopes    string

	outMu sync.Mutex // serializes writes to out
	mu    sync.Mutex // guards from
	from  string
}

// runServe is the `ocode mcp serve` entry point.
func runServe(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: ocode mcp serve (no arguments; reads JSON-RPC on stdin)")
	}
	return serveMCP(context.Background(), os.Stdin, os.Stdout, agentStarted())
}

// agentStarted reports whether this server was started by an ocode agent: the
// session id or the MCP child marker is set in its environment. Such a server
// does not list the agent-hidden tools, so an agent cannot approve its own asks
// or change the user's settings.
func agentStarted() bool {
	if _, ok := os.LookupEnv("OCODE_SESSION_ID"); ok {
		return true
	}
	_, ok := os.LookupEnv(mcp.ChildEnvVar)
	return ok
}

// serveMCP reads requests from in and writes replies to out until in reaches
// EOF. Requests run concurrently, so a long wait does not hold up a ping; the
// function returns once every reply has been written.
func serveMCP(ctx context.Context, in io.Reader, out io.Writer, guarded bool) error {
	s := newMCPServer(out, guarded)
	var wg sync.WaitGroup
	r := bufio.NewReader(in)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			raw := append([]byte(nil), line...)
			// initialize runs here, before the next line is read, so every later
			// call sees the client's name. The rest run concurrently.
			var peek struct {
				Method string `json:"method"`
			}
			_ = json.Unmarshal(raw, &peek)
			if peek.Method == "initialize" {
				s.handleLine(ctx, raw)
			} else {
				wg.Add(1)
				crashguard.Go(func() {
					defer wg.Done()
					s.handleLine(ctx, raw)
				})
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				wg.Wait()
				return nil
			}
			wg.Wait()
			return fmt.Errorf("read request: %w", err)
		}
	}
}

func newMCPServer(out io.Writer, guarded bool) *mcpServer {
	s := &mcpServer{out: out, guarded: guarded, from: "mcp", tools: map[string]toolSpec{}, transport: mcplog.TransportStdio}
	for _, t := range mcpToolSpecs() {
		if t.agentHidden && guarded {
			continue
		}
		s.tools[t.name] = t
		s.names = append(s.names, t.name)
	}
	sort.Strings(s.names)
	return s
}

// rpcRequest is one incoming JSON-RPC message. A message without an id is a
// notification and gets no reply.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// rpcReply carries either Result or Error. Result is raw JSON, not omitempty
// by value: an empty object such as a ping's {} is a result and must be sent.
type rpcReply struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func (s *mcpServer) handleLine(ctx context.Context, line []byte) {
	var req rpcRequest
	if err := json.Unmarshal(line, &req); err != nil {
		// A batch (JSON array) and a malformed line both land here.
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 && trimmed[0] == '[' {
			s.write(rpcReply{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: rpcInvalidRequest, Message: "batch requests are not supported"}})
			return
		}
		s.write(rpcReply{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{Code: rpcParseError, Message: "parse error: " + err.Error()}})
		return
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		if len(req.ID) > 0 {
			s.write(rpcReply{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: rpcInvalidRequest, Message: "not a JSON-RPC 2.0 request"}})
		}
		return
	}
	if len(req.ID) == 0 {
		// A notification (notifications/initialized, cancelled, ...): no reply.
		return
	}
	start := time.Now()
	result, rerr := s.dispatch(ctx, req)
	// Logged after the reply is written, so a slow log write never delays it.
	defer s.logInbound(req, start, result, rerr)
	if rerr != nil {
		s.write(rpcReply{JSONRPC: "2.0", ID: req.ID, Error: rerr})
		return
	}
	b, err := json.Marshal(result)
	if err != nil {
		s.write(rpcReply{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: "encode result: " + err.Error()}})
		return
	}
	s.write(rpcReply{JSONRPC: "2.0", ID: req.ID, Result: b})
}

func (s *mcpServer) write(r rpcReply) {
	b, err := json.Marshal(r)
	if err != nil {
		log.Printf("mcp serve: encode reply: %v", err)
		return
	}
	s.outMu.Lock()
	defer s.outMu.Unlock()
	if _, err := s.out.Write(append(b, '\n')); err != nil {
		log.Printf("mcp serve: write reply: %v", err)
	}
}

func (s *mcpServer) dispatch(ctx context.Context, req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return s.initialize(req.Params)
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return s.toolsList(), nil
	case "tools/call":
		return s.toolsCall(ctx, req.Params)
	default:
		return nil, &rpcError{Code: rpcMethodNotFound, Message: "method not found: " + req.Method}
	}
}

func (s *mcpServer) initialize(raw json.RawMessage) (any, *rpcError) {
	var p struct {
		ProtocolVersion string `json:"protocolVersion"`
		ClientInfo      struct {
			Name string `json:"name"`
		} `json:"clientInfo"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &rpcError{Code: rpcInvalidParams, Message: "initialize params: " + err.Error()}
		}
	}
	proto := p.ProtocolVersion
	if proto == "" {
		proto = serveProtocolDefault
	}
	s.mu.Lock()
	s.from = sanitizeFrom(p.ClientInfo.Name)
	s.mu.Unlock()
	return map[string]any{
		"protocolVersion": proto,
		"capabilities":    map[string]any{"tools": map[string]any{}},
		"serverInfo":      map[string]any{"name": serveServerName, "version": versionString()},
	}, nil
}

func (s *mcpServer) toolsList() map[string]any {
	tools := make([]map[string]any, 0, len(s.names))
	for _, name := range s.names {
		t := s.tools[name]
		tools = append(tools, map[string]any{
			"name":        t.name,
			"description": t.description,
			"inputSchema": t.schema,
		})
	}
	return map[string]any{"tools": tools}
}

// toolReply is a tools/call result. It marshals to the same JSON the protocol
// always used. refused marks an access-off refusal, which the traffic log
// records as "refused" rather than "error"; it never reaches the wire.
type toolReply struct {
	Content []map[string]any `json:"content"`
	IsError bool             `json:"isError"`
	refused bool
}

func textReply(text string, isError bool) toolReply {
	return toolReply{Content: []map[string]any{{"type": "text", "text": text}}, IsError: isError}
}

func (s *mcpServer) toolsCall(ctx context.Context, raw json.RawMessage) (any, *rpcError) {
	// Every tools/call is refused while the Settings toggle is off, before any
	// argument is read. initialize, ping and tools/list stay answerable.
	if err := mcpAccessError(); err != nil {
		r := textReply(err.Error(), true)
		r.refused = true
		return r, nil
	}
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Name == "" {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "tools/call needs a tool name"}
	}
	t, ok := s.tools[p.Name]
	if !ok {
		return nil, &rpcError{Code: rpcInvalidParams, Message: "unknown tool: " + p.Name}
	}
	text, err := t.run(s, ctx, p.Arguments)
	if err != nil {
		return textReply(err.Error(), true), nil
	}
	return textReply(text, false), nil
}

// logInbound records one answered request in the MCP traffic log. ping and
// notifications are never logged. Only metadata is stored: the tool name, the
// session_id argument, the status and the error text. Arguments and results are
// not. Status comes from the Go error and from the result's isError.
func (s *mcpServer) logInbound(req rpcRequest, start time.Time, result any, rerr *rpcError) {
	if req.Method == "ping" {
		return
	}
	e := mcplog.Entry{
		TS:         start,
		Direction:  mcplog.DirectionInbound,
		Transport:  s.transport,
		Peer:       s.fromName(),
		Method:     req.Method,
		Status:     mcplog.StatusOK,
		DurationMS: time.Since(start).Milliseconds(),
		Scopes:     s.scopes,
	}
	if req.Method == "tools/call" {
		e.Tool, e.SessionID = toolCallArgs(req.Params)
	}
	if req.Method == "tools/list" {
		e.Detail = fmt.Sprintf("%d tools", len(s.names))
	}
	switch tr, isTool := result.(toolReply); {
	case rerr != nil:
		e.Status = mcplog.StatusError
		e.Error = rerr.Message
	case isTool && tr.IsError:
		e.Status = mcplog.StatusError
		if tr.refused {
			e.Status = mcplog.StatusRefused
		}
		e.Error = toolReplyText(tr)
	}
	mcplog.Record(e)
}

// toolCallArgs reads the tool name and the session_id argument from a tools/call
// params object. Anything malformed yields empty fields; the log never fails a call.
func toolCallArgs(params json.RawMessage) (name, sessionID string) {
	var p struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil {
		return "", ""
	}
	var args struct {
		SessionID string `json:"session_id"`
	}
	_ = json.Unmarshal(p.Arguments, &args)
	return p.Name, args.SessionID
}

// toolReplyText returns the first text item of a tool reply.
func toolReplyText(tr toolReply) string {
	if len(tr.Content) == 0 {
		return ""
	}
	text, _ := tr.Content[0]["text"].(string)
	return text
}

// mcpAccessError is the `ocode mcp serve` side of the Settings toggle. It is
// read fresh on every call, so a toggle applies without a restart. A config
// that cannot be read refuses (fail closed) and is logged to stderr, because
// stdout is the protocol.
func mcpAccessError() error {
	enabled, err := config.MCPAccessEnabled()
	if err != nil {
		log.Printf("mcp serve: refusing tools/call, cannot read ocode config: %v", err)
		return fmt.Errorf("MCP access refused: cannot read ocode config: %v", err)
	}
	if !enabled {
		return errors.New(config.MCPAccessOffMessage)
	}
	return nil
}

// fromName returns the requester name for peer calls.
func (s *mcpServer) fromName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.from
}

// sanitizeFrom turns an MCP clientInfo name into a peerctl requester name: the
// characters peerctl allows are kept, the rest become "-", and the result is
// capped at 40 bytes. An empty or unusable name becomes "mcp".
func sanitizeFrom(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	out := b.String()
	if len(out) > maxFromLen {
		out = out[:maxFromLen]
	}
	if out == "" || peerctl.ValidateFrom(out) != nil {
		return "mcp"
	}
	return out
}

func versionString() string { return version.Version }

// decodeToolArgs strictly decodes one tool's arguments. An absent or null
// argument object is an empty one.
func decodeToolArgs(raw json.RawMessage, v any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// peerPage is the paging part of a list tool's arguments.
type peerPage struct {
	Limit  *int `json:"limit,omitempty"`
	Offset *int `json:"offset,omitempty"`
}

func (p peerPage) bounds(def, max int) (limit, offset int, err error) {
	limit = def
	if p.Limit != nil {
		limit = *p.Limit
	}
	if limit < 1 || limit > max {
		return 0, 0, fmt.Errorf("limit must be 1-%d, got %d", max, limit)
	}
	if p.Offset != nil {
		offset = *p.Offset
	}
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset must be 0 or more, got %d", offset)
	}
	return limit, offset, nil
}

// peerErrNoApp is the error when no ocode process answers on the peer
// directory at all.
var peerErrNoApp = errors.New("no ocode app is running on this machine: no peer socket answered. Start ocode, `ocode serve`, or the desktop app, then try again")

// peerErrNoTools is the error when sockets answer but none serves tools.
var peerErrNoTools = errors.New("no running ocode process exposes tools: the TUI serves sessions but not these tools. Start `ocode serve` or the desktop app")

// callTool runs one OpTool call. The socket that lists sessionID (when there
// is one) is tried first, then the others. Only a socket with no tool host
// moves the call on; any other reply is final.
func (s *mcpServer) callTool(ctx context.Context, sessionID string, requireLive bool, tool string, args any) (string, error) {
	peers, err := peerctl.Discover(ctx)
	if err != nil {
		return "", err
	}
	if len(peers) == 0 {
		return "", peerErrNoApp
	}
	order := make([]string, 0, len(peers))
	owner := ""
	if sessionID != "" {
		for _, p := range peers {
			for _, sess := range p.Sessions {
				if sess.ID == sessionID {
					owner = p.Socket
				}
			}
		}
		if owner == "" && requireLive {
			return "", fmt.Errorf("session %s is not live: it is not listed by any running ocode app", sessionID)
		}
		if owner != "" {
			order = append(order, owner)
		}
	}
	for _, p := range peers {
		if p.Socket != owner {
			order = append(order, p.Socket)
		}
	}
	var argBytes json.RawMessage
	if args != nil {
		b, err := json.Marshal(args)
		if err != nil {
			return "", fmt.Errorf("encode arguments: %w", err)
		}
		argBytes = b
	}
	from := s.fromName()
	for _, sock := range order {
		resp, err := peerctl.Call(ctx, sock, peerctl.Request{Op: peerctl.OpTool, From: from, Tool: tool, ToolArgs: argBytes})
		if err == nil {
			return resp.Result, nil
		}
		if peerctl.IsNoToolHost(err) {
			continue
		}
		return "", err
	}
	return "", peerErrNoTools
}

// liveSession resolves a session id prefix to the one live session it names,
// with the socket that hosts it.
func liveSession(ctx context.Context, id string) (string, peerctl.SessionInfo, error) {
	if strings.TrimSpace(id) == "" {
		return "", peerctl.SessionInfo{}, errors.New("session_id is required")
	}
	sock, info, err := peerctl.Resolve(ctx, id)
	if err != nil {
		if peers, derr := peerctl.Discover(ctx); derr == nil && len(peers) == 0 {
			return "", peerctl.SessionInfo{}, peerErrNoApp
		}
		return "", peerctl.SessionInfo{}, err
	}
	return sock, info, nil
}

// peerCall sends one request to the socket that hosts a live session.
func peerCall(ctx context.Context, id string, req peerctl.Request) (peerctl.Response, peerctl.SessionInfo, error) {
	sock, info, err := liveSession(ctx, id)
	if err != nil {
		return peerctl.Response{}, peerctl.SessionInfo{}, err
	}
	req.SessionID = info.ID
	resp, err := peerctl.Call(ctx, sock, req)
	return resp, info, err
}

// sessionIDArg is the session_id every session tool takes.
type sessionIDArg struct {
	SessionID string `json:"session_id"`
}

// jsonText renders v as the tool's text result.
func jsonText(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return string(b), nil
}

func mcpToolSpecs() []toolSpec {
	return append(append(sessionReadToolSpecs(), sessionWriteToolSpecs()...), []toolSpec{
		{
			name:        "list_sessions",
			description: "List the live ocode sessions on this machine (the TUI, `ocode serve` and the desktop app), sorted by id. Each has id, title, cwd, project, kind, turn_active, paused and pending_ask. Paginated.",
			schema: objectSchema(map[string]any{
				"limit":  intSchema("How many to return (1-200, default 50)"),
				"offset": intSchema("How many to skip, default 0"),
			}),
			run: runListSessions,
		},
		{
			name:        "search_sessions",
			description: "Search the stored sessions of every registered project by id or title (case-insensitive; an empty query lists all). Most recently updated first. Paginated.",
			schema: objectSchema(map[string]any{
				"query":  stringSchema("Text to match against the session id and title"),
				"limit":  intSchema("How many to return (1-100, default 20)"),
				"offset": intSchema("How many to skip, default 0"),
			}),
			run: runSearchSessions,
		},
		{
			name:        "read_session",
			description: "Read a session's transcript: the last N messages (default 30, max 200), each clipped. Use search to keep only matching messages. Works on stored sessions too.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Session id, from list_sessions or search_sessions"),
				"last":       intSchema("How many recent messages to return (1-200, default 30)"),
				"search":     stringSchema("Only messages containing this text (case-insensitive)"),
			}, "session_id"),
			run: runReadSession,
		},
		{
			name:        "session_info",
			description: "Detail of one live session: state, pending ask, todo, goal, last message, touched files and its browser tabs.",
			schema:      objectSchema(map[string]any{"session_id": stringSchema("Live session id or unique prefix")}, "session_id"),
			run:         runSessionInfo,
		},
		{
			name:        "send_message",
			description: "Queue a message to a live session as an external agent. It runs as the session's next user turn; it never starts a second concurrent turn.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Live session id or unique prefix"),
				"content":    stringSchema("The message text"),
			}, "session_id", "content"),
			run: runSendMessage,
		},
		{
			name:        "list_remote_sessions",
			description: "List the sessions of remote SSH/WSL hosts that are connected in the ocode app. They are read through the local server's existing tunnel; nothing is dialled. Each has id, host, status, project_path, title, pending_ask and turn_active. A host that is not connected is listed under notes, and so is a host whose list was cut short and an ocode app that failed to answer (no host). Sorted by host then id. Paginated.",
			schema: objectSchema(map[string]any{
				"limit":  intSchema("How many to return (1-200, default 50)"),
				"offset": intSchema("How many to skip, default 0"),
			}),
			run: runListRemoteSessions,
		},
		{
			name:        "send_remote_message",
			description: "Queue a message to a session on a connected remote host, as an external agent. Take host and session_id from list_remote_sessions. It runs as the session's next user turn; it never starts a second concurrent turn.",
			schema: objectSchema(map[string]any{
				"host":       stringSchema("Remote host from list_remote_sessions, e.g. user@box"),
				"session_id": stringSchema("Exact session id from list_remote_sessions (no prefix)"),
				"content":    stringSchema("The message text"),
			}, "host", "session_id", "content"),
			run: runSendRemoteMessage,
		},
		{
			name:        "control_remote_session",
			description: "Stop, pause or resume a session on a connected remote host, as an external agent. Take host and session_id from list_remote_sessions. stop cancels its running turn. pause holds its queued messages after the current turn until resume, and a human message on that session also resumes it. resume lifts a pause. Nothing is changed on a host that is not connected.",
			schema: objectSchema(map[string]any{
				"host":       stringSchema("Remote host from list_remote_sessions, e.g. user@box"),
				"session_id": stringSchema("Exact session id from list_remote_sessions (no prefix)"),
				"action":     map[string]any{"type": "string", "enum": []string{"stop", "pause", "resume"}, "description": "stop, pause or resume"},
			}, "host", "session_id", "action"),
			run: runControlRemoteSession,
		},
		{
			name:        "ask_session",
			description: "Ask a live session a read-only side question, answered from its context and the repository. Nothing is changed and nothing is saved to its transcript.",
			schema: objectSchema(map[string]any{
				"session_id":  stringSchema("Live session id or unique prefix"),
				"question":    stringSchema("The question"),
				"timeout_sec": intSchema("Seconds to wait for the answer (default 180)"),
			}, "session_id", "question"),
			run: runAskSession,
		},
		{
			name:        "wait_session",
			description: "Wait until a live session has no running turn, or is parked on a pending ask. Returns its state. Times out with an error that says the session is still busy.",
			schema: objectSchema(map[string]any{
				"session_id":  stringSchema("Live session id or unique prefix"),
				"timeout_sec": intSchema("Seconds to wait (default 180, max 1800)"),
			}, "session_id"),
			run: runWaitSession,
		},
		{
			name:        "stop_session",
			description: "Stop the session's running turn. Does not end the session.",
			schema:      objectSchema(map[string]any{"session_id": stringSchema("Live session id or unique prefix")}, "session_id"),
			run:         runStopSession,
		},
		{
			name:        "pending_asks",
			description: "The permission and question asks a session is paused on, with their request ids and options. Use before resolve_permission, answer_question or dismiss_question.",
			schema:      objectSchema(map[string]any{"session_id": stringSchema("Session id")}, "session_id"),
			run:         runPendingAsks,
		},
		{
			name:        "open_tabs",
			description: "What is open in the app: editor file tabs (which is active, which has unsaved edits), terminal tabs, embedded browser tabs, and the file preview beside each session (path, kind and location only). Registered projects only. Paginated.",
			schema: objectSchema(map[string]any{
				"project": stringSchema("Only this registered project root"),
				"limit":   intSchema("How many to return (1-200, default 50)"),
				"offset":  intSchema("How many to skip, default 0"),
			}),
			run: runOpenTabs,
		},
		readLogsToolSpec(),
		{
			name:        "resolve_permission",
			description: "Allow or deny a permission ask a live session is waiting on. The request_id is in pending_asks. Elevation, box start, escape hatch and login-state asks are refused: only the user can approve those, in the session.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Live session id"),
				"request_id": stringSchema("The ask's request id"),
				"decision":   map[string]any{"type": "string", "enum": []string{"allow", "deny"}, "description": "allow or deny"},
			}, "session_id", "request_id", "decision"),
			agentHidden: true,
			run:         runResolvePermission,
		},
		{
			name:        "answer_question",
			description: "Answer a question a live session is waiting on. answers is the same payload as POST /api/questions: a list of {header, question, answers: [{label, text, custom}]}.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Live session id"),
				"request_id": stringSchema("The question's request id"),
				"answers":    map[string]any{"type": "array", "description": "Answer sets, one per question", "items": map[string]any{"type": "object"}},
			}, "session_id", "request_id", "answers"),
			agentHidden: true,
			run:         runAnswerQuestion,
		},
		{
			name:        "dismiss_question",
			description: "Dismiss (cancel) a question a live session is waiting on, without answering it.",
			schema: objectSchema(map[string]any{
				"session_id": stringSchema("Live session id"),
				"request_id": stringSchema("The question's request id"),
			}, "session_id", "request_id"),
			agentHidden: true,
			run:         runDismissQuestion,
		},
	}...)
}

func objectSchema(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func stringSchema(desc string) map[string]any {
	return map[string]any{"type": "string", "description": desc}
}

func intSchema(desc string) map[string]any {
	return map[string]any{"type": "integer", "description": desc}
}

func runListSessions(_ *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a peerPage
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	limit, offset, err := a.bounds(listDefaultLimit, listMaxLimit)
	if err != nil {
		return "", err
	}
	peers, err := peerctl.Discover(ctx)
	if err != nil {
		return "", err
	}
	if len(peers) == 0 {
		return "", peerErrNoApp
	}
	seen := map[string]bool{}
	all := []peerctl.SessionInfo{}
	for _, p := range peers {
		for _, sess := range p.Sessions {
			if !seen[sess.ID] {
				seen[sess.ID] = true
				all = append(all, sess)
			}
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
	start, end := pageBounds(len(all), limit, offset)
	return jsonText(map[string]any{"sessions": all[start:end], "total": len(all)})
}

// pageBounds clamps [offset, offset+limit) to a list of length total.
func pageBounds(total, limit, offset int) (int, int) {
	if offset > total {
		offset = total
	}
	return offset, min(offset+limit, total)
}

func runSearchSessions(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		Query string `json:"query"`
		peerPage
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if _, _, err := a.bounds(searchDefaultLimit, searchMaxLimit); err != nil {
		return "", err
	}
	return s.callTool(ctx, "", false, "session_search", a)
}

func runReadSession(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID string `json:"session_id"`
		Last      *int   `json:"last,omitempty"`
		Search    string `json:"search,omitempty"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.SessionID) == "" {
		return "", errors.New("session_id is required")
	}
	return s.callTool(ctx, a.SessionID, false, "session_read", a)
}

func runSessionInfo(_ *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a sessionIDArg
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	resp, _, err := peerCall(ctx, a.SessionID, peerctl.Request{Op: peerctl.OpInfo})
	if err != nil {
		return "", err
	}
	return jsonText(resp.Session)
}

func runSendMessage(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID string `json:"session_id"`
		Content   string `json:"content"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Content) == "" {
		return "", errors.New("content is required")
	}
	_, info, err := peerCall(ctx, a.SessionID, peerctl.Request{Op: peerctl.OpQueue, From: s.fromName(), Content: a.Content})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("queued for session %s", info.ID), nil
}

// runListRemoteSessions lists the sessions of connected remote hosts through
// every live socket (peerctl.ListRemote). The notes are not paginated: one per
// host that is not connected or was cut short, and one per socket that failed in
// transport, so they stay small.
func runListRemoteSessions(_ *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a peerPage
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	limit, offset, err := a.bounds(listDefaultLimit, listMaxLimit)
	if err != nil {
		return "", err
	}
	listing, err := peerctl.ListRemote(ctx)
	if err != nil {
		return "", err
	}
	if listing.Peers == 0 {
		return "", peerErrNoApp
	}
	start, end := pageBounds(len(listing.Sessions), limit, offset)
	page := append([]peerctl.RemoteSession{}, listing.Sessions[start:end]...)
	notes := append([]peerctl.RemoteNote{}, listing.Notes...)
	return jsonText(map[string]any{"sessions": page, "notes": notes, "total": len(listing.Sessions)})
}

// runSendRemoteMessage queues a message on one remote session through the one
// socket that listed it. The send is never retried on another socket.
func runSendRemoteMessage(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		Host      string `json:"host"`
		SessionID string `json:"session_id"`
		Content   string `json:"content"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Host) == "" {
		return "", errors.New("host is required")
	}
	if strings.TrimSpace(a.SessionID) == "" {
		return "", errors.New("session_id is required")
	}
	if strings.TrimSpace(a.Content) == "" {
		return "", errors.New("content is required")
	}
	listing, err := peerctl.ListRemote(ctx)
	if err != nil {
		return "", err
	}
	if listing.Peers == 0 {
		return "", peerErrNoApp
	}
	sock, err := listing.SocketFor(a.Host, a.SessionID)
	if err != nil {
		return "", err
	}
	if err := peerctl.SendRemote(ctx, sock, a.Host, a.SessionID, s.fromName(), a.Content); err != nil {
		return "", err
	}
	return fmt.Sprintf("queued for remote session %s on %s", a.SessionID, a.Host), nil
}

// runControlRemoteSession stops, pauses or resumes one remote session through the
// one socket that listed it (peerctl.ControlRemote). The action is checked here,
// because the schema's enum is advisory to the client and not enforced by toolsCall.
func runControlRemoteSession(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		Host      string `json:"host"`
		SessionID string `json:"session_id"`
		Action    string `json:"action"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Host) == "" {
		return "", errors.New("host is required")
	}
	if strings.TrimSpace(a.SessionID) == "" {
		return "", errors.New("session_id is required")
	}
	op, ok := peerctl.RemoteControlOp(a.Action)
	if !ok {
		return "", errors.New("action must be stop, pause or resume")
	}
	listing, err := peerctl.ListRemote(ctx)
	if err != nil {
		return "", err
	}
	if listing.Peers == 0 {
		return "", peerErrNoApp
	}
	sock, err := listing.SocketFor(a.Host, a.SessionID)
	if err != nil {
		return "", err
	}
	if err := peerctl.ControlRemote(ctx, sock, op, a.Host, a.SessionID, s.fromName()); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s sent to remote session %s on %s", a.Action, a.SessionID, a.Host), nil
}

func runAskSession(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID  string `json:"session_id"`
		Question   string `json:"question"`
		TimeoutSec int    `json:"timeout_sec,omitempty"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.Question) == "" {
		return "", errors.New("question is required")
	}
	resp, _, err := peerCall(ctx, a.SessionID, peerctl.Request{Op: peerctl.OpAsk, From: s.fromName(), Content: a.Question, TimeoutSec: a.TimeoutSec})
	if err != nil {
		return "", err
	}
	return resp.Answer, nil
}

func runWaitSession(_ *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID  string `json:"session_id"`
		TimeoutSec int    `json:"timeout_sec,omitempty"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if a.TimeoutSec < 0 || a.TimeoutSec > int(peerctl.MaxTimeout.Seconds()) {
		return "", fmt.Errorf("timeout_sec must be 0-%d", int(peerctl.MaxTimeout.Seconds()))
	}
	resp, _, err := peerCall(ctx, a.SessionID, peerctl.Request{Op: peerctl.OpWait, TimeoutSec: a.TimeoutSec})
	if err != nil {
		return "", err
	}
	return jsonText(resp.Session)
}

func runStopSession(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a sessionIDArg
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	_, info, err := peerCall(ctx, a.SessionID, peerctl.Request{Op: peerctl.OpStop, From: s.fromName()})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("stop sent to session %s", info.ID), nil
}

func runPendingAsks(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a sessionIDArg
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if strings.TrimSpace(a.SessionID) == "" {
		return "", errors.New("session_id is required")
	}
	return s.callTool(ctx, a.SessionID, false, "session_ask", a)
}

func runOpenTabs(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		Project string `json:"project,omitempty"`
		peerPage
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if _, _, err := a.bounds(openTabsDefault, openTabsMax); err != nil {
		return "", err
	}
	return s.callTool(ctx, "", false, "open_tabs", a)
}

// resolverArgs is the target of a resolver tool, after the live check.
func resolverTarget(ctx context.Context, id string) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", errors.New("session_id is required")
	}
	_, info, err := liveSession(ctx, id)
	if err != nil {
		return "", err
	}
	return info.ID, nil
}

func runResolvePermission(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID string `json:"session_id"`
		RequestID string `json:"request_id"`
		Decision  string `json:"decision"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if a.Decision != "allow" && a.Decision != "deny" {
		return "", fmt.Errorf(`decision must be "allow" or "deny", got %q`, a.Decision)
	}
	id, err := resolverTarget(ctx, a.SessionID)
	if err != nil {
		return "", err
	}
	return s.callTool(ctx, id, true, "permission_resolve", map[string]any{"session_id": id, "request_id": a.RequestID, "decision": a.Decision})
}

func runAnswerQuestion(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID string          `json:"session_id"`
		RequestID string          `json:"request_id"`
		Answers   json.RawMessage `json:"answers"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	if t := bytes.TrimSpace(a.Answers); len(t) == 0 || t[0] != '[' {
		return "", errors.New("answers must be a JSON array")
	}
	id, err := resolverTarget(ctx, a.SessionID)
	if err != nil {
		return "", err
	}
	return s.callTool(ctx, id, true, "question_answer", map[string]any{"session_id": id, "request_id": a.RequestID, "answers": a.Answers})
}

func runDismissQuestion(s *mcpServer, ctx context.Context, args json.RawMessage) (string, error) {
	var a struct {
		SessionID string `json:"session_id"`
		RequestID string `json:"request_id"`
	}
	if err := decodeToolArgs(args, &a); err != nil {
		return "", err
	}
	id, err := resolverTarget(ctx, a.SessionID)
	if err != nil {
		return "", err
	}
	return s.callTool(ctx, id, true, "question_dismiss", map[string]any{"session_id": id, "request_id": a.RequestID})
}
