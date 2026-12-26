package mcpcloud

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain points HOME and every XDG/AppData variable at one package-wide temp
// tree. Relay connection errors are written to the MCP traffic log under
// paths.GlobalDataDir(), which on darwin reads HOME, so without this the tests
// would write the developer's real log.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "mcpcloud-home-")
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
