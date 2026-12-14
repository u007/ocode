package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

// A bash line that reaches the peer control plane is an escalation ask in every
// mode: `ocode mcp serve` hands a live session to an outside agent, and a peer
// socket path is the same reach by hand. Wrappers are peeled, so each form is
// checked both bare and behind env, sudo and cd &&.
func TestPeerControlReachIsEscalation(t *testing.T) {
	pm := &PermissionManager{workDir: t.TempDir()}
	reach := []string{
		"ocode mcp serve",
		"/usr/local/bin/ocode mcp serve",
		"env OCODE_X=1 ocode mcp serve",
		"sudo ocode mcp serve",
		"cd /tmp && ocode mcp serve",
		"true; ocode mcp serve < /dev/null",
		"cat notes | ocode mcp serve",
		"nc -U ~/.local/share/opencode/peers/4242.sock",
		"python3 -c 'import socket' /home/u/.local/share/opencode/peers/9.sock",
		// A line that does not parse still asks.
		`ocode mcp serve "unterminated`,
	}
	for _, cmd := range reach {
		if !pm.isPermissionEscalation(cmd) {
			t.Errorf("isPermissionEscalation(%q) = false, want true", cmd)
		}
	}
	plain := []string{
		"ocode session ls",
		"ocode session info ses_x",
		"ocode mcp list",
		"git commit -m 'ocode mcp serve notes'",
		"ls /home/u/.local/share/opencode/peers",
	}
	for _, cmd := range plain {
		if pm.isPermissionEscalation(cmd) {
			t.Errorf("isPermissionEscalation(%q) = true, want false", cmd)
		}
	}
}

// The ask is the escalation ask, not a separate path: even in yolo, where an
// ordinary command is allowed, the line asks.
func TestPeerControlReachAsksInYolo(t *testing.T) {
	pm := NewPermissionManager()
	pm.SetMode(PermissionModeYOLO)
	for _, cmd := range []string{"ocode mcp serve", "cd /tmp && env A=1 ocode mcp serve"} {
		d := pm.Decide("bash", json.RawMessage(`{"command":"`+cmd+`"}`))
		if d.Level != PermissionAsk {
			t.Errorf("yolo %q = %v, want ask", cmd, d.Level)
		}
		if !strings.HasSuffix(d.Request.Rule, "permission.escalation") {
			t.Errorf("yolo %q rule = %q, want the escalation rule", cmd, d.Request.Rule)
		}
	}
	for _, cmd := range []string{"ocode session ls", "ocode mcp list"} {
		if d := pm.Decide("bash", json.RawMessage(`{"command":"`+cmd+`"}`)); d.Level != PermissionAllow {
			t.Errorf("yolo %q = %v, want allow", cmd, d.Level)
		}
	}
}
