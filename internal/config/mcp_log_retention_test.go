package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMCPLogRetentionDefaultsToFiveWithoutKey(t *testing.T) {
	setHomeTree(t, t.TempDir())
	got, err := MCPLogRetentionDays()
	if err != nil || got != 5 {
		t.Fatalf("MCPLogRetentionDays = %d, %v; want 5", got, err)
	}
}

// A hand-edited value below 1 never reads back as a window that would prune
// everything: it reads as the default.
func TestMCPLogRetentionFileValueBelowOneReadsAsDefault(t *testing.T) {
	for name, body := range map[string]string{
		"zero":     `{"mcp_log_retention_days": 0}`,
		"negative": `{"mcp_log_retention_days": -3}`,
	} {
		t.Run(name, func(t *testing.T) {
			setHomeTree(t, t.TempDir())
			writeGlobalOcodeConfig(t, body)
			got, err := MCPLogRetentionDays()
			if err != nil || got != DefaultMCPLogRetentionDays {
				t.Fatalf("MCPLogRetentionDays = %d, %v; want the default %d", got, err, DefaultMCPLogRetentionDays)
			}
		})
	}
}

func TestSaveMCPLogRetentionDaysRejectsBelowOne(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if err := SaveMCPLogRetentionDays(0); err == nil || !strings.Contains(err.Error(), "at least 1") {
		t.Fatalf("SaveMCPLogRetentionDays(0) = %v, want a rejection", err)
	}
	if got, err := MCPLogRetentionDays(); err != nil || got != 5 {
		t.Fatalf("after rejected save = %d, %v; want the default 5", got, err)
	}
}

// The targeted saver persists the value and leaves unrelated keys alone, and the
// saved key is written to the file under its wire name.
func TestSaveMCPLogRetentionDaysRoundTripPreservesOtherKeys(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeGlobalOcodeConfig(t, `{"mcp_access_enabled": false}`)
	if err := SaveMCPLogRetentionDays(7); err != nil {
		t.Fatalf("SaveMCPLogRetentionDays(7): %v", err)
	}
	if got, err := MCPLogRetentionDays(); err != nil || got != 7 {
		t.Fatalf("MCPLogRetentionDays = %d, %v; want 7", got, err)
	}
	if enabled, err := MCPAccessEnabled(); err != nil || enabled {
		t.Fatalf("MCPAccessEnabled = %v, %v; want the unrelated false preserved", enabled, err)
	}
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"mcp_log_retention_days": 7`) {
		t.Fatalf("config file = %s, want mcp_log_retention_days 7 written", raw)
	}
}
