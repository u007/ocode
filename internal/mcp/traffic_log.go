package mcp

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/u007/ocode/internal/mcplog"
)

// logOutbound records one request ocode sent to a third-party MCP server in the
// MCP traffic log (internal/mcplog). Only metadata is stored: the method, the
// tool's short name, the status, a tool count for tools/list, and error text.
// Tool arguments and tool results are never stored.
func (c *MCPClient) logOutbound(method string, params any, start time.Time, raw json.RawMessage, err error) {
	e := mcplog.Entry{
		TS:         start,
		Direction:  mcplog.DirectionOutbound,
		Transport:  mcplog.TransportOutboundHTTP,
		Peer:       c.name,
		Method:     method,
		Status:     mcplog.StatusOK,
		DurationMS: time.Since(start).Milliseconds(),
	}
	if c.isLocal {
		e.Transport = mcplog.TransportOutboundStdio
	}
	switch method {
	case "tools/call":
		e.Tool = toolCallShortName(params)
		// A tool failure is a result with isError set and a nil Go error, so
		// the status must be read from the result too. Its text is a tool
		// result and is not stored.
		if err == nil && rawResultIsError(raw) {
			e.Status = mcplog.StatusError
			e.Detail = "tool reported an error"
		}
	case "tools/list":
		e.Detail = toolListDetail(raw)
	}
	if err != nil {
		e.Status = mcplog.StatusError
		e.Error = err.Error()
	}
	mcplog.Record(e)
}

// toolCallShortName reads the "name" of a tools/call params object.
func toolCallShortName(params any) string {
	m, ok := params.(map[string]interface{})
	if !ok {
		return ""
	}
	name, _ := m["name"].(string)
	return name
}

// rawResultIsError reports whether a tools/call result object sets isError.
func rawResultIsError(raw json.RawMessage) bool {
	var r struct {
		IsError bool `json:"isError"`
	}
	return json.Unmarshal(raw, &r) == nil && r.IsError
}

// toolListDetail is the "N tools" detail for a tools/list result, or empty when
// the result does not parse.
func toolListDetail(raw json.RawMessage) string {
	var r struct {
		Tools []json.RawMessage `json:"tools"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return ""
	}
	return fmt.Sprintf("%d tools", len(r.Tools))
}
