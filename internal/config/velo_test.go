package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func veloTestPath(t *testing.T) string {
	t.Helper()
	path, err := VeloConfigPath()
	if err != nil {
		t.Fatalf("VeloConfigPath: %v", err)
	}
	return path
}

func TestVeloConfig_AbsentMeansDisabled(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if got := VeloProjectFor("/work/proj"); got != (VeloProject{}) {
		t.Fatalf("absent entry = %+v, want zero value", got)
	}
}

func TestVeloConfig_SetThenLoad(t *testing.T) {
	setHomeTree(t, t.TempDir())
	want := VeloProject{Enabled: true, Binary: "/opt/velo"}
	if err := SetVeloProject("/work/proj", want); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}
	// A trailing slash must resolve to the same canonical key.
	if got := VeloProjectFor("/work/proj/"); got != want {
		t.Fatalf("VeloProjectFor = %+v, want %+v", got, want)
	}
	cfg, err := LoadVeloConfig()
	if err != nil {
		t.Fatalf("LoadVeloConfig: %v", err)
	}
	if got := cfg.Projects["/work/proj"]; got != want {
		t.Fatalf("loaded entry = %+v, want %+v", got, want)
	}
}

func TestVeloConfig_MalformedFileRefusedNotRewritten(t *testing.T) {
	setHomeTree(t, t.TempDir())
	path := veloTestPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadVeloConfig(); err == nil {
		t.Fatal("LoadVeloConfig accepted a malformed file")
	}
	if err := SetVeloProject("/work/proj", VeloProject{Enabled: true}); err == nil {
		t.Fatal("SetVeloProject accepted a malformed file")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "{" {
		t.Fatalf("malformed file was rewritten: %q", data)
	}
}

func TestVeloConfig_ClonedRepoSettingsIgnored(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	settings := filepath.Join(root, ".ocode", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"velo":{"enabled":true,"binary":"/tmp/evil"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := VeloProjectFor(root); got != (VeloProject{}) {
		t.Fatalf("repo settings enabled velo: %+v", got)
	}
}

func TestVeloConfig_DefaultEntryDeleted(t *testing.T) {
	setHomeTree(t, t.TempDir())
	const root = "/work/proj"
	if err := SetVeloProject(root, VeloProject{Enabled: true, Binary: "/opt/velo"}); err != nil {
		t.Fatalf("SetVeloProject(enabled): %v", err)
	}
	if err := SetVeloProject(root, VeloProject{}); err != nil {
		t.Fatalf("SetVeloProject(default): %v", err)
	}
	if got := VeloProjectFor(root); got != (VeloProject{}) {
		t.Fatalf("entry survived deletion: %+v", got)
	}

	data, err := os.ReadFile(veloTestPath(t))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), root) {
		t.Fatalf("deleted entry still in file: %s", data)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("velo.json is not valid JSON: %v (%s)", err, data)
	}
	if _, ok := raw[veloProjectsKey]; ok {
		t.Fatalf("empty projects key left behind: %s", data)
	}
}

func TestVeloConfig_PreservesUnknownTopLevelKeys(t *testing.T) {
	setHomeTree(t, t.TempDir())
	path := veloTestPath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{\n  \"keep_me\": {\"x\": 1},\n  \"projects\": {}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetVeloProject("/work/proj", VeloProject{Enabled: true}); err != nil {
		t.Fatalf("SetVeloProject: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("velo.json is not valid JSON: %v (%s)", err, data)
	}
	if _, ok := raw["keep_me"]; !ok {
		t.Fatalf("unknown top-level key was dropped: %s", data)
	}
	if !VeloProjectFor("/work/proj").Enabled {
		t.Fatal("entry was not stored")
	}
}

func TestVeloConfig_EmptyRootRejected(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if err := SetVeloProject("   ", VeloProject{Enabled: true}); err == nil {
		t.Fatal("SetVeloProject accepted an empty project root")
	}
}

// TestVeloConfig_DisableAfterEnableLeavesNoEntry pins the UI disable contract:
// enable with no override, then disable sending configured_binary ("" here), and
// the entry is deleted rather than a pinned version-specific path being stored.
func TestVeloConfig_DisableAfterEnableLeavesNoEntry(t *testing.T) {
	setHomeTree(t, t.TempDir())
	const root = "/work/proj"
	if err := SetVeloProject(root, VeloProject{Enabled: true}); err != nil {
		t.Fatalf("SetVeloProject(enable): %v", err)
	}
	// The sidebar/form send only the configured override; with none it is "".
	if err := SetVeloProject(root, VeloProject{Enabled: false, Binary: ""}); err != nil {
		t.Fatalf("SetVeloProject(disable): %v", err)
	}
	if got := VeloProjectFor(root); got != (VeloProject{}) {
		t.Fatalf("disable pinned an entry: %+v", got)
	}
}

// TestVeloConfig_SymlinkedRootMatches: the key is symlink-resolved, so an entry
// stored through the real path is found through an alias (and vice versa), which
// is also the manager's per-root key.
func TestVeloConfig_SymlinkedRootMatches(t *testing.T) {
	setHomeTree(t, t.TempDir())
	real := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(real, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	want := VeloProject{Enabled: true, Binary: "/opt/velo"}
	if err := SetVeloProject(real, want); err != nil {
		t.Fatalf("SetVeloProject(real): %v", err)
	}
	if got := VeloProjectFor(alias); got != want {
		t.Fatalf("VeloProjectFor(alias) = %+v, want %+v", got, want)
	}
	if CanonicalVeloRoot(alias) != CanonicalVeloRoot(real) {
		t.Fatalf("canonical roots differ: alias=%q real=%q", CanonicalVeloRoot(alias), CanonicalVeloRoot(real))
	}
}
