package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// writeGlobalOcodeConfig writes body to the global ocodeconfig.json under the
// isolated test HOME (setHomeTree), creating its directory first.
func writeGlobalOcodeConfig(t *testing.T, body string) {
	t.Helper()
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatalf("getGlobalOcodeConfigPath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMCPAccessEnabledDefaultsOnWithoutFile(t *testing.T) {
	setHomeTree(t, t.TempDir())
	got, err := MCPAccessEnabled()
	if err != nil {
		t.Fatalf("MCPAccessEnabled: %v", err)
	}
	if !got {
		t.Fatal("no config file: MCP access must default to enabled")
	}
}

func TestMCPAccessEnabledAbsentKeyMeansEnabled(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"auto_share_on_start": false}`)
	got, err := MCPAccessEnabled()
	if err != nil {
		t.Fatalf("MCPAccessEnabled: %v", err)
	}
	if !got {
		t.Fatal("absent mcp_access_enabled key must mean enabled")
	}
}

func TestMCPAccessExplicitFalseDisables(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"mcp_access_enabled": false}`)
	got, err := MCPAccessEnabled()
	if err != nil {
		t.Fatalf("MCPAccessEnabled: %v", err)
	}
	if got {
		t.Fatal("explicit mcp_access_enabled=false must disable MCP access")
	}
}

// A config that cannot be read must never read as enabled: the error is
// returned so the caller refuses.
func TestMCPAccessFailsClosedOnBadConfig(t *testing.T) {
	cases := map[string]string{
		"unparseable json":    `{"mcp_access_enabled": `,
		"non-boolean value":   `{"mcp_access_enabled": "no"}`,
		"non-boolean numeric": `{"mcp_access_enabled": 0}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			setHomeTree(t, t.TempDir())
			writeGlobalOcodeConfig(t, body)
			got, err := MCPAccessEnabled()
			if err == nil {
				t.Fatalf("expected an error for %s, got enabled=%v", name, got)
			}
			if got {
				t.Fatalf("on error MCPAccessEnabled must not report enabled")
			}
		})
	}
}

func TestSaveMCPAccessEnabledRoundTripPreservesOtherKeys(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"auto_share_on_start": true}`)

	if err := SaveMCPAccessEnabled(false); err != nil {
		t.Fatalf("SaveMCPAccessEnabled(false): %v", err)
	}
	if got, err := MCPAccessEnabled(); err != nil || got {
		t.Fatalf("after save(false): got enabled=%v err=%v, want disabled", got, err)
	}

	path, _ := getGlobalOcodeConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("saved config is not valid JSON: %v", err)
	}
	if _, ok := raw["auto_share_on_start"]; !ok {
		t.Fatal("targeted save dropped the unrelated auto_share_on_start key")
	}

	if err := SaveMCPAccessEnabled(true); err != nil {
		t.Fatalf("SaveMCPAccessEnabled(true): %v", err)
	}
	if got, err := MCPAccessEnabled(); err != nil || !got {
		t.Fatalf("after save(true): got enabled=%v err=%v, want enabled", got, err)
	}
}
