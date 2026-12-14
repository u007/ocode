package mcp

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// TestLocalServerEnvMarkerWins runs `env` with the environment a local MCP
// server gets. The configured value and the child marker share a name, and the
// marker must be the one the child sees, so the config cannot turn the marker off.
func TestLocalServerEnvMarkerWins(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses the env binary")
	}
	cmd := exec.Command("env")
	cmd.Env = localServerEnv(map[string]string{ChildEnvVar: "0", "OCODE_TEST_CONFIG": "yes"})
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	if !strings.Contains(got, "\n"+ChildEnvVar+"=1\n") && !strings.HasPrefix(got, ChildEnvVar+"=1\n") {
		t.Fatalf("child sees no %s=1 line:\n%s", ChildEnvVar, got)
	}
	if strings.Contains(got, ChildEnvVar+"=0") {
		t.Fatalf("config value survived the marker:\n%s", got)
	}
	if !strings.Contains(got, "OCODE_TEST_CONFIG=yes") {
		t.Fatalf("configured variable missing:\n%s", got)
	}
}
