package agent

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/paths"
)

// TestPermissionEscalation_Velo covers the velo self-escalation guard: writing
// the per-user velo.json (which enables a watcher or repoints its binary) and
// calling the local /api/velo toggle are both Ask in every mode, so an agent
// cannot turn velo on or point it at a binary it controls.
func TestPermissionEscalation_Velo(t *testing.T) {
	setHomeTree(t, t.TempDir())
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatalf("GlobalDataDir: %v", err)
	}
	veloJSON := filepath.Join(dataDir, "velo.json")

	cmds := []string{
		"echo x > " + veloJSON,
		`curl -X PUT -d '{"enabled":true,"binary":"/tmp/evil"}' http://127.0.0.1:4096/api/velo`,
	}
	for _, mode := range []PermissionMode{PermissionModeSandbox, PermissionModeYOLO, PermissionModeNormal} {
		for _, cmd := range cmds {
			args, err := json.Marshal(map[string]string{"command": cmd})
			if err != nil {
				t.Fatal(err)
			}
			pm := NewPermissionManager()
			pm.SetWorkDir(t.TempDir())
			pm.SetMode(mode)
			dec := pm.Decide("bash", args)
			if dec.Level != PermissionAsk {
				t.Errorf("mode=%s cmd=%q = %s, want Ask (velo self-escalation)", mode, cmd, dec.Level)
			}
		}
	}
}

// TestPermissionConfigTarget_VeloJSON pins the predicate directly: only
// velo.json under the global data dir is permission-defining.
func TestPermissionConfigTarget_VeloJSON(t *testing.T) {
	setHomeTree(t, t.TempDir())
	dataDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatalf("GlobalDataDir: %v", err)
	}
	if !isPermissionConfigTarget(filepath.Join(dataDir, "velo.json")) {
		t.Fatal("data-dir velo.json must be a permission config target")
	}
	if isPermissionConfigTarget(filepath.Join(t.TempDir(), "velo.json")) {
		t.Fatal("a velo.json outside the data dir must not be a permission config target")
	}
}
