package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPreferenceMemoryEnabledDefaultsOff pins the opt-in contract: a config that
// never mentions the setting has preference memory OFF.
func TestPreferenceMemoryEnabledDefaultsOff(t *testing.T) {
	if defaultOcodeConfig().PreferenceMemoryEnabled {
		t.Fatal("defaultOcodeConfig().PreferenceMemoryEnabled = true, want false")
	}
}

// TestPreferenceMemoryEnabledRoundTripsThroughDisk pins that the setting survives
// a save/load cycle under its own JSON key, in both directions.
func TestPreferenceMemoryEnabledRoundTripsThroughDisk(t *testing.T) {
	tmp := t.TempDir()
	setHomeTree(t, tmp)
	if err := os.MkdirAll(filepath.Join(tmp, ".config", "opencode"), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}

	if _, err := SaveOcodeFeatures(OcodeFeaturesUpdate{PreferenceMemoryEnabled: boolp(true)}); err != nil {
		t.Fatalf("SaveOcodeFeatures(true) failed: %v", err)
	}
	var on Config
	if err := LoadOcodeConfig(&on); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}
	if !on.Ocode.PreferenceMemoryEnabled {
		t.Fatal("preference memory should persist as enabled after saving true")
	}
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatalf("getGlobalOcodeConfigPath: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if !strings.Contains(string(raw), "preference_memory_enabled") {
		t.Fatalf("config file has no preference_memory_enabled key:\n%s", raw)
	}

	if _, err := SaveOcodeFeatures(OcodeFeaturesUpdate{PreferenceMemoryEnabled: boolp(false)}); err != nil {
		t.Fatalf("SaveOcodeFeatures(false) failed: %v", err)
	}
	var off Config
	if err := LoadOcodeConfig(&off); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}
	if off.Ocode.PreferenceMemoryEnabled {
		t.Fatal("preference memory should persist as disabled after saving false")
	}
}

// TestPreferenceMemoryEnabledOffForConfigWithoutTheKey pins the upgrade path: an
// existing ocodeconfig.json written before this setting existed loads with it
// OFF, and a partial update that omits the key keeps the stored value.
func TestPreferenceMemoryEnabledOffForConfigWithoutTheKey(t *testing.T) {
	tmp := t.TempDir()
	setHomeTree(t, tmp)
	dir := filepath.Join(tmp, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatalf("getGlobalOcodeConfigPath: %v", err)
	}
	if err := os.WriteFile(path, []byte(`{"memory_enabled":true,"communication_style_enabled":true}`), 0o644); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	var cfg Config
	if err := LoadOcodeConfig(&cfg); err != nil {
		t.Fatalf("LoadOcodeConfig failed: %v", err)
	}
	if cfg.Ocode.PreferenceMemoryEnabled {
		t.Fatal("a legacy config without preference_memory_enabled must load with it OFF")
	}

	if _, err := SaveOcodeFeatures(OcodeFeaturesUpdate{PreferenceMemoryEnabled: boolp(true)}); err != nil {
		t.Fatalf("SaveOcodeFeatures(true) failed: %v", err)
	}
	got, err := SaveOcodeFeatures(OcodeFeaturesUpdate{MemoryEnabled: boolp(true)})
	if err != nil {
		t.Fatalf("SaveOcodeFeatures (partial) failed: %v", err)
	}
	if !got.PreferenceMemory {
		t.Fatal("a partial update that omits preference_memory_enabled must keep the stored true")
	}
}
