package mcpcli

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points HOME and every XDG/AppData variable at one package-wide temp
// tree. The MCP access gate reads ocodeconfig.json on every tools/call, so
// without this the serve tests would read the developer's real config (a
// switched-off toggle would refuse them). Per-test isolation is setHomeTree in
// serve_mcp_access_test.go.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "mcpcli-home-")
	if err != nil {
		panic(err)
	}
	env := map[string]string{
		"HOME":            home,
		"USERPROFILE":     home,
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_STATE_HOME":  filepath.Join(home, ".local", "state"),
		"APPDATA":         filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
	}
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}
