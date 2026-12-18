package mcpcli

import (
	"bytes"
	"context"
	"io"
	"sort"
	"sync"
)

// cloudRelayToolNames is the explicit allowlist served over the public cloud
// connector relay (`internal/mcpcloud`). Ask resolvers are never in it: an
// external cloud caller must not be able to answer a session's pending
// permission or question ask (self-escalation rule). Keep this an allowlist,
// never an exclusion list — a new tool is added here on purpose.
var cloudRelayToolNames = []string{
	"list_sessions",
	"search_sessions",
	"read_session",
	"session_info",
	"send_message",
	"ask_session",
	"wait_session",
	"stop_session",
	"pending_asks",
	"open_tabs",
	"read_logs",
}

func newCloudRelayServer(out io.Writer) *mcpServer {
	allowed := make(map[string]bool, len(cloudRelayToolNames))
	for _, name := range cloudRelayToolNames {
		allowed[name] = true
	}
	s := &mcpServer{out: out, from: "mcp", tools: map[string]toolSpec{}}
	for _, spec := range mcpToolSpecs() {
		if !allowed[spec.name] {
			continue
		}
		if spec.resolver {
			// The allowlist above already omits resolvers; this guard means a
			// future resolver-tagged tool cannot slip in through a typo.
			continue
		}
		s.tools[spec.name] = spec
		s.names = append(s.names, spec.name)
	}
	sort.Strings(s.names)
	return s
}

// CloudRelay answers JSON-RPC messages for the hub relay in-process. One
// message at a time (the hub delivers one request per poll), so the shared
// output buffer is serialized.
type CloudRelay struct {
	mu  sync.Mutex
	out bytes.Buffer
	s   *mcpServer
}

func NewCloudRelay() *CloudRelay {
	r := &CloudRelay{}
	r.s = newCloudRelayServer(&r.out)
	return r
}

// Handle answers one raw JSON-RPC message. It returns the encoded reply and
// true when the message needs one; notifications return nil, false.
func (r *CloudRelay) Handle(ctx context.Context, raw []byte) ([]byte, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out.Reset()
	r.s.handleLine(ctx, raw)
	reply := bytes.TrimSpace(append([]byte(nil), r.out.Bytes()...))
	if len(reply) == 0 {
		return nil, false
	}
	return reply, true
}

// ToolNames returns a sorted copy of the tool names this relay serves.
func (r *CloudRelay) ToolNames() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]string(nil), r.s.names...)
	return out
}
