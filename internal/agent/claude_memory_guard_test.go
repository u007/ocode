package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"
)

// TestDecide_ClaudeCodeMemoryWriteAsks: a write-capable tool must not edit
// Claude Code's per-project auto-memory without an ask. ocode injects its
// MEMORY.md index into the prompt, so a silent rewrite would also steer
// future turns. The guard sits above the YOLO auto-allow (mode-independent),
// scoped to <claudeConfigDir>/projects/<enc>/memory/...
func TestDecide_ClaudeCodeMemoryWriteAsks(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude-cfg"))

	target := filepath.Join(home, "claude-cfg", "projects", "-tmp-proj", "memory", "MEMORY.md")
	args, err := json.Marshal(map[string]string{"path": target})
	if err != nil {
		t.Fatal(err)
	}

	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO, PermissionModeSandbox} {
		pm := NewPermissionManager()
		pm.SetWorkDir(t.TempDir())
		pm.SetMode(mode)
		if dec := pm.Decide("write", args); dec.Level != PermissionAsk {
			t.Errorf("mode=%s write CC MEMORY.md = %s, want Ask", mode, dec.Level)
		}
		if dec := pm.Decide("edit", args); dec.Level != PermissionAsk {
			t.Errorf("mode=%s edit CC MEMORY.md = %s, want Ask", mode, dec.Level)
		}
	}

	// The bash route is covered by isPermissionConfigTarget via
	// escalationWriteTarget, which Decide consults above every auto-allow.
	for _, mode := range []PermissionMode{PermissionModeNormal, PermissionModeYOLO, PermissionModeSandbox} {
		pm := NewPermissionManager()
		pm.SetWorkDir(t.TempDir())
		pm.SetMode(mode)
		bashArgs, err := json.Marshal(map[string]string{"command": "echo x > " + target})
		if err != nil {
			t.Fatal(err)
		}
		if dec := pm.Decide("bash", bashArgs); dec.Level != PermissionAsk {
			t.Errorf("mode=%s bash redirect into memory tree = %s, want Ask", mode, dec.Level)
		}
	}

	// A sibling outside the memory tree is not guarded by this rule.
	outside := filepath.Join(home, "claude-cfg", "projects", "-tmp-proj", "other.txt")
	outArgs, err := json.Marshal(map[string]string{"path": outside})
	if err != nil {
		t.Fatal(err)
	}
	pm := NewPermissionManager()
	pm.SetWorkDir(t.TempDir())
	pm.SetMode(PermissionModeYOLO)
	if dec := pm.Decide("write", outArgs); dec.Level != PermissionAllow {
		t.Errorf("write outside memory tree = %s, want Allow", dec.Level)
	}
}
