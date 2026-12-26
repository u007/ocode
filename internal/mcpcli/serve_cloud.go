package mcpcli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/u007/ocode/internal/mcplog"
)

// cloudRelayScopes is the explicit allowlist served over the public cloud
// connector relay (`internal/mcpcloud`), each tool mapped to the OAuth scope the
// hub grants on the poll request. A tool is listed and callable only while its
// scope is granted. Keep this an allowlist, never an exclusion list: a new tool
// is added here on purpose. The remote-session tools are local-only and never
// appear.
var cloudRelayScopes = map[string]string{
	"list_sessions":   "ocode:read",
	"search_sessions": "ocode:read",
	"read_session":    "ocode:read",
	"session_info":    "ocode:read",
	"ask_session":     "ocode:read",
	"wait_session":    "ocode:read",
	"pending_asks":    "ocode:read",
	"open_tabs":       "ocode:read",
	"read_logs":       "ocode:read",
	"send_message":    "ocode:control",
	"stop_session":    "ocode:control",
	// The ask resolvers still refuse elevation, box start, escape hatch and
	// login-state asks on the server side (their run functions are unchanged).
	"resolve_permission": "ocode:approve",
	"answer_question":    "ocode:approve",
	"dismiss_question":   "ocode:approve",
}

// newCloudRelayServer builds a server for one relayed call, listing and
// accepting only the allowlisted tools whose scope is in scopes. A nil or empty
// scopes list serves no tools.
func newCloudRelayServer(out io.Writer, scopes []string, from string) *mcpServer {
	granted := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		granted[scope] = true
	}
	s := &mcpServer{out: out, from: from, tools: map[string]toolSpec{},
		transport: mcplog.TransportCloud, scopes: strings.Join(scopes, " ")}
	for _, spec := range mcpToolSpecs() {
		scope, ok := cloudRelayScopes[spec.name]
		if !ok || !granted[scope] {
			continue
		}
		s.tools[spec.name] = spec
		s.names = append(s.names, spec.name)
	}
	sort.Strings(s.names)
	return s
}

// CloudRelay answers JSON-RPC messages for the hub relay in-process. Calls run
// concurrently: each gets its own server and output buffer. The client name
// learned from initialize is kept for later calls.
type CloudRelay struct {
	mu   sync.Mutex
	from string
}

func NewCloudRelay() *CloudRelay {
	return &CloudRelay{from: "mcp"}
}

// Handle answers one raw JSON-RPC message the hub relayed with the given OAuth
// scopes. It returns the encoded reply and true when the message needs one;
// notifications return nil, false.
func (r *CloudRelay) Handle(ctx context.Context, raw []byte, scopes []string) ([]byte, bool) {
	var req struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	_ = json.Unmarshal(raw, &req)
	toolName, sessionID := toolCallArgs(req.Params)
	r.mu.Lock()
	from := r.from
	r.mu.Unlock()
	if req.Method == "tools/call" {
		if need, ok := cloudRelayScopes[toolName]; ok && !containsString(scopes, need) {
			message := fmt.Sprintf("tool %s needs the %s permission, which this connector was not granted. "+
				"Reconnect the ocode connector and tick %s.", toolName, need, need)
			// A missing-scope refusal never reaches handleLine, so it is logged here.
			mcplog.Record(mcplog.Entry{
				Direction: mcplog.DirectionInbound,
				Transport: mcplog.TransportCloud,
				Peer:      from,
				Method:    req.Method,
				Tool:      toolName,
				SessionID: sessionID,
				Status:    mcplog.StatusRefused,
				Scopes:    strings.Join(scopes, " "),
				Error:     message,
			})
			if len(req.ID) == 0 {
				return nil, false
			}
			reply, err := json.Marshal(rpcReply{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{
				Code:    rpcInvalidParams,
				Message: message,
			}})
			if err != nil {
				return nil, false
			}
			return reply, true
		}
	}

	var out bytes.Buffer
	s := newCloudRelayServer(&out, scopes, from)
	s.handleLine(ctx, raw)
	if req.Method == "initialize" {
		r.mu.Lock()
		r.from = s.fromName()
		r.mu.Unlock()
	}
	reply := bytes.TrimSpace(out.Bytes())
	if len(reply) == 0 {
		return nil, false
	}
	return append([]byte(nil), reply...), true
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
