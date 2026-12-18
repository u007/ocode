package config

import (
	"os"
	"strings"
	"testing"
)

func TestMCPCloudEnabledDefaultsOff(t *testing.T) {
	setHomeTree(t, t.TempDir())
	got, err := MCPCloudEnabled()
	if err != nil {
		t.Fatalf("MCPCloudEnabled: %v", err)
	}
	if got {
		t.Fatal("no config file: MCP cloud connector must default to disabled")
	}
}

func TestMCPCloudEnabledAbsentKeyMeansOff(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"mcp_access_enabled": false}`)
	got, err := MCPCloudEnabled()
	if err != nil {
		t.Fatalf("MCPCloudEnabled: %v", err)
	}
	if got {
		t.Fatal("absent mcp_cloud_enabled key must mean disabled")
	}
}

func TestMCPCloudEnabledExplicitTrue(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"mcp_cloud_enabled": true}`)
	got, err := MCPCloudEnabled()
	if err != nil {
		t.Fatalf("MCPCloudEnabled: %v", err)
	}
	if !got {
		t.Fatal("explicit mcp_cloud_enabled=true must enable the cloud connector")
	}
}

func TestMCPCloudEnabledFailsClosedOnBadConfig(t *testing.T) {
	for name, body := range map[string]string{
		"unparseable json":  `{"mcp_cloud_enabled": `,
		"non-boolean value": `{"mcp_cloud_enabled": "yes"}`,
	} {
		t.Run(name, func(t *testing.T) {
			setHomeTree(t, t.TempDir())
			writeGlobalOcodeConfig(t, body)
			got, err := MCPCloudEnabled()
			if err == nil {
				t.Fatalf("MCPCloudEnabled on %s must return an error", name)
			}
			if got {
				t.Fatal("MCPCloudEnabled must not report enabled on error")
			}
		})
	}
}

func TestSaveMCPCloudEnabledRoundTripPreservesOtherKeys(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"sync_url":"https://hub.example.test","mcp_access_enabled":false}`)
	if err := SaveMCPCloudEnabled(true); err != nil {
		t.Fatalf("SaveMCPCloudEnabled(true): %v", err)
	}
	if got, err := MCPCloudEnabled(); err != nil || !got {
		t.Fatalf("MCPCloudEnabled after save = %v, %v; want true", got, err)
	}
	// Existing keys survive the targeted save.
	if got, err := MCPAccessEnabled(); err != nil || got {
		t.Fatalf("MCPAccessEnabled after cloud save = %v, %v; want preserved false", got, err)
	}
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw := string(data)
	if !strings.Contains(raw, "https://hub.example.test") {
		t.Fatalf("sync_url lost after save: %s", raw)
	}
	if err := SaveMCPCloudEnabled(false); err != nil {
		t.Fatalf("SaveMCPCloudEnabled(false): %v", err)
	}
	if got, err := MCPCloudEnabled(); err != nil || got {
		t.Fatalf("MCPCloudEnabled after disable = %v, %v; want false", got, err)
	}
}
