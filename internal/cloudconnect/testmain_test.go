package cloudconnect

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/u007/ocode/internal/keychain"
)

// TestMain isolates every global path the cloudconnect tests touch. The
// connectors and secrets files live under the GLOBAL data dir (config's
// cloud-connectors directory), so HOME and the XDG/Windows variables point at
// one temp tree for the whole package. Config and data dirs are different
// subtrees, as in internal/config/testmain_test.go, so the per-platform paths
// never collide. The original environment is restored before exit.
func TestMain(m *testing.M) {
	tmp, err := os.MkdirTemp("", "ocode-cloudconnect-test-")
	if err != nil {
		panic(err)
	}

	// Under the temp HOME there is no macOS keychain, so the native store would
	// pop a "Keychain Not Found" dialog. Use the encrypted-file store instead.
	keychain.DisableNative()

	keys := []string{
		"HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH",
		"XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME",
		"APPDATA", "LOCALAPPDATA",
	}
	orig := make(map[string]*string, len(keys))
	for _, k := range keys {
		if v, ok := os.LookupEnv(k); ok {
			orig[k] = &v
		} else {
			orig[k] = nil
		}
	}

	dirs := map[string]string{
		"config":       filepath.Join(tmp, ".config"),
		"data":         filepath.Join(tmp, ".local", "share"),
		"state":        filepath.Join(tmp, ".local", "state"),
		"appdata":      filepath.Join(tmp, "AppData", "Roaming"),
		"localappdata": filepath.Join(tmp, "AppData", "Local"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			panic(err)
		}
	}
	env := map[string]string{
		"HOME":            tmp,
		"USERPROFILE":     tmp,
		"HOMEDRIVE":       tmp,
		"HOMEPATH":        tmp,
		"XDG_CONFIG_HOME": dirs["config"],
		"XDG_DATA_HOME":   dirs["data"],
		"XDG_STATE_HOME":  dirs["state"],
		"APPDATA":         dirs["appdata"],
		"LOCALAPPDATA":    dirs["localappdata"],
	}
	for k, v := range env {
		if err := os.Setenv(k, v); err != nil {
			panic(err)
		}
	}

	code := m.Run()

	for k, v := range orig {
		if v == nil {
			_ = os.Unsetenv(k)
		} else {
			_ = os.Setenv(k, *v)
		}
	}
	// os.Exit skips deferred funcs, so remove the temp tree explicitly.
	_ = os.RemoveAll(tmp)
	os.Exit(code)
}
