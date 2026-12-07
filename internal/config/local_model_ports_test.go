package config

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLegacyLocalModelFile writes an ocodeconfig.json whose local_models
// entries carry no port, the shape every config written before ports were
// persisted has.
func writeLegacyLocalModelFile(t *testing.T, ids ...string) {
	t.Helper()
	path, err := ActiveOcodeConfigPath()
	if err != nil {
		t.Fatalf("ActiveOcodeConfigPath: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	entries := make([]string, 0, len(ids))
	for _, id := range ids {
		entries = append(entries, fmt.Sprintf(`%q:{"enabled":false,"max_parallel":1,"context_size":0}`, id))
	}
	body := `{"local_models":{` + strings.Join(entries, ",") + `}}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// diskLocalModelPorts returns each registered local model's persisted port.
func diskLocalModelPorts(t *testing.T) map[string]int {
	t.Helper()
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		t.Fatalf("loadFullOcodeConfig: %v", err)
	}
	out := make(map[string]int, len(cfg.LocalModels))
	for id, lm := range cfg.LocalModels {
		out[id] = lm.Port
	}
	return out
}

func wantPort(t *testing.T, ports map[string]int, id string, want int) {
	t.Helper()
	if got := ports[id]; got != want {
		t.Fatalf("port(%s) = %d, want %d (all ports: %v)", id, got, want, ports)
	}
}

// (a) A model's port must not move when an alphabetically earlier id is
// registered afterwards. The old sorted-index scheme moved it.
func TestLocalModelPortStableWhenEarlierIDRegistered(t *testing.T) {
	setHomeTree(t, t.TempDir())

	if err := SaveLocalModelConfig("local/zeta", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig zeta: %v", err)
	}
	if err := SaveLocalModelConfig("local/alpha", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig alpha: %v", err)
	}
	wantPort(t, diskLocalModelPorts(t), "local/zeta", LocalModelPortRangeStart)
	wantPort(t, diskLocalModelPorts(t), "local/alpha", LocalModelPortRangeStart+1)

	got, err := LocalModelPort("local/zeta")
	if err != nil || got != LocalModelPortRangeStart {
		t.Fatalf("LocalModelPort(zeta) = %d, %v; want %d", got, err, LocalModelPortRangeStart)
	}
}

// (b) The ninth model registers and gets a port inside the range. The old
// cap of eight rejected it.
func TestLocalModelNinthModelRegisters(t *testing.T) {
	setHomeTree(t, t.TempDir())

	seen := map[int]string{}
	for i := 0; i < 9; i++ {
		id := fmt.Sprintf("local/model-%d", i)
		if err := SaveLocalModelConfig(id, false, 1, 0); err != nil {
			t.Fatalf("SaveLocalModelConfig %s: %v", id, err)
		}
	}
	for id, port := range diskLocalModelPorts(t) {
		if port < LocalModelPortRangeStart || port >= LocalModelPortRangeStart+LocalModelPortRangeSize {
			t.Fatalf("%s port %d outside the range", id, port)
		}
		if other, dup := seen[port]; dup {
			t.Fatalf("port %d assigned to both %s and %s", port, other, id)
		}
		seen[port] = id
	}
	if len(seen) != 9 {
		t.Fatalf("got %d distinct ports, want 9", len(seen))
	}
	got, err := LocalModelPort("local/model-8")
	if err != nil || got == 0 {
		t.Fatalf("LocalModelPort(model-8) = %d, %v; want a port", got, err)
	}
}

// (c) A legacy file with three port-less entries migrates to
// RangeStart + sorted index, and the ports are written to disk.
func TestLocalModelLegacyFileMigratesToSortedIndex(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeLegacyLocalModelFile(t, "local/zeta", "local/alpha", "local/mid")

	got, err := LocalModelPort("local/mid")
	if err != nil {
		t.Fatalf("LocalModelPort(mid): %v", err)
	}
	if want := LocalModelPortRangeStart + 1; got != want {
		t.Fatalf("LocalModelPort(mid) = %d, want %d", got, want)
	}
	ports := diskLocalModelPorts(t)
	wantPort(t, ports, "local/alpha", LocalModelPortRangeStart)
	wantPort(t, ports, "local/mid", LocalModelPortRangeStart+1)
	wantPort(t, ports, "local/zeta", LocalModelPortRangeStart+2)
}

// (d) Updating an existing entry through SaveLocalModelConfig keeps its port.
func TestSaveLocalModelConfigKeepsExistingPort(t *testing.T) {
	setHomeTree(t, t.TempDir())

	if err := SaveLocalModelConfig("local/alpha", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig alpha: %v", err)
	}
	if err := SaveLocalModelConfig("local/beta", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig beta: %v", err)
	}
	if err := SaveLocalModelConfig("local/alpha", false, 2, 4096); err != nil {
		t.Fatalf("SaveLocalModelConfig alpha update: %v", err)
	}
	ports := diskLocalModelPorts(t)
	wantPort(t, ports, "local/alpha", LocalModelPortRangeStart)
	wantPort(t, ports, "local/beta", LocalModelPortRangeStart+1)
	cfg, err := loadFullOcodeConfig()
	if err != nil {
		t.Fatalf("loadFullOcodeConfig: %v", err)
	}
	if got := cfg.LocalModels["local/alpha"]; got.Enabled || got.MaxParallel != 2 || got.ContextSize != 4096 {
		t.Fatalf("alpha = %+v, want Enabled=false MaxParallel=2 ContextSize=4096", got)
	}
}

// (e) The whole-map save ignores caller-supplied ports: an id already on disk
// keeps its persisted port, and a new id is assigned one.
func TestSaveOcodeLocalModelsIgnoresCallerPorts(t *testing.T) {
	setHomeTree(t, t.TempDir())

	if err := SaveLocalModelConfig("local/alpha", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig alpha: %v", err)
	}
	if err := SaveLocalModelConfig("local/beta", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig beta: %v", err)
	}
	saved, err := SaveOcodeLocalModels(map[string]LocalModelConfig{
		"local/alpha": {Enabled: true, MaxParallel: 1, Port: 11470},
		"local/gamma": {Enabled: true, MaxParallel: 1, Port: LocalModelPortRangeStart},
	})
	if err != nil {
		t.Fatalf("SaveOcodeLocalModels: %v", err)
	}
	// alpha keeps 11458 despite the caller's 11470. beta was dropped, so its
	// port is free and the new gamma takes it. The caller's 11458 is ignored.
	if got := saved["local/alpha"].Port; got != LocalModelPortRangeStart {
		t.Fatalf("returned alpha port = %d, want %d", got, LocalModelPortRangeStart)
	}
	if got := saved["local/gamma"].Port; got != LocalModelPortRangeStart+1 {
		t.Fatalf("returned gamma port = %d, want %d", got, LocalModelPortRangeStart+1)
	}
	if _, ok := saved["local/beta"]; ok {
		t.Fatal("beta still present after a whole-map save without it")
	}
	ports := diskLocalModelPorts(t)
	wantPort(t, ports, "local/alpha", LocalModelPortRangeStart)
	wantPort(t, ports, "local/gamma", LocalModelPortRangeStart+1)
	if _, ok := ports["local/beta"]; ok {
		t.Fatal("beta still on disk after a whole-map save without it")
	}
}

// (e2) A whole-map save does not drop a registered model whose port still
// accepts connections. The save fails with ErrLocalModelPortInUse and the entry
// stays on disk. Once the port is free, the same save goes through.
func TestSaveOcodeLocalModelsRefusesToDropLivePort(t *testing.T) {
	setHomeTree(t, t.TempDir())

	if err := SaveLocalModelConfig("local/alpha", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig alpha: %v", err)
	}
	if err := SaveLocalModelConfig("local/beta", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig beta: %v", err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	livePort := ln.Addr().(*net.TCPAddr).Port
	// beta's server is up on its persisted port.
	if err := withOcodeConfigLock(func(c *OcodeConfig) error {
		lm := c.LocalModels["local/beta"]
		lm.Port = livePort
		c.LocalModels["local/beta"] = lm
		return nil
	}); err != nil {
		t.Fatalf("set beta port: %v", err)
	}

	keepAlpha := map[string]LocalModelConfig{"local/alpha": {Enabled: true, MaxParallel: 1}}
	if _, err := SaveOcodeLocalModels(keepAlpha); !errors.Is(err, ErrLocalModelPortInUse) {
		t.Fatalf("drop of a live model: err = %v, want ErrLocalModelPortInUse", err)
	}
	if _, ok := diskLocalModelPorts(t)["local/beta"]; !ok {
		t.Fatal("beta was dropped although its port still accepts connections")
	}

	if err := ln.Close(); err != nil {
		t.Fatalf("close listener: %v", err)
	}
	if _, err := SaveOcodeLocalModels(keepAlpha); err != nil {
		t.Fatalf("drop after the port is free: %v", err)
	}
	if _, ok := diskLocalModelPorts(t)["local/beta"]; ok {
		t.Fatal("beta still on disk after its port was freed and the save dropped it")
	}
}

// (f) A deleted model's port is reused by the next new model, and deleting
// from a legacy file does not renumber the survivors.
func TestDeletedLocalModelPortIsReused(t *testing.T) {
	setHomeTree(t, t.TempDir())

	for _, id := range []string{"local/a", "local/b", "local/c"} {
		if err := SaveLocalModelConfig(id, false, 1, 0); err != nil {
			t.Fatalf("SaveLocalModelConfig %s: %v", id, err)
		}
	}
	if err := DeleteLocalModelConfig("local/a"); err != nil {
		t.Fatalf("DeleteLocalModelConfig: %v", err)
	}
	if err := SaveLocalModelConfig("local/d", false, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig d: %v", err)
	}
	ports := diskLocalModelPorts(t)
	wantPort(t, ports, "local/d", LocalModelPortRangeStart)
	wantPort(t, ports, "local/b", LocalModelPortRangeStart+1)
	wantPort(t, ports, "local/c", LocalModelPortRangeStart+2)
}

func TestDeleteFromLegacyFileKeepsSurvivorPorts(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeLegacyLocalModelFile(t, "local/alpha", "local/mid", "local/zeta")

	if err := DeleteLocalModelConfig("local/alpha"); err != nil {
		t.Fatalf("DeleteLocalModelConfig: %v", err)
	}
	ports := diskLocalModelPorts(t)
	// Before the delete mid was 11459 and zeta 11460; they must not move.
	wantPort(t, ports, "local/mid", LocalModelPortRangeStart+1)
	wantPort(t, ports, "local/zeta", LocalModelPortRangeStart+2)
}

// (g) Range exhaustion is an error that names the range; nothing is written
// past it.
func TestLocalModelPortRangeExhausted(t *testing.T) {
	setHomeTree(t, t.TempDir())

	for i := 0; i < LocalModelPortRangeSize; i++ {
		if err := SaveLocalModelConfig(fmt.Sprintf("local/m%03d", i), false, 1, 0); err != nil {
			t.Fatalf("SaveLocalModelConfig #%d: %v", i, err)
		}
	}
	if err := SaveLocalModelConfig("local/one-too-many", false, 1, 0); err == nil {
		t.Fatal("expected an exhaustion error for the 257th model")
	} else if !strings.Contains(err.Error(), "no free local-model port") {
		t.Fatalf("error = %v, want the exhaustion message", err)
	}
	if _, ok := diskLocalModelPorts(t)["local/one-too-many"]; ok {
		t.Fatal("257th model was persisted despite the exhausted range")
	}
}

func TestAssignLocalModelPortsHelperExhaustion(t *testing.T) {
	// Pure legacy with more ids than the range holds.
	legacy := make(map[string]LocalModelConfig, LocalModelPortRangeSize+1)
	for i := 0; i <= LocalModelPortRangeSize; i++ {
		legacy[fmt.Sprintf("local/x%03d", i)] = LocalModelConfig{}
	}
	if err := assignLocalModelPorts(legacy); err == nil {
		t.Fatal("pure legacy map of 257 ids: expected error")
	}

	// Full range already assigned, plus one port-less entry.
	full := make(map[string]LocalModelConfig, LocalModelPortRangeSize+1)
	for i := 0; i < LocalModelPortRangeSize; i++ {
		full[fmt.Sprintf("local/y%03d", i)] = LocalModelConfig{Port: LocalModelPortRangeStart + i}
	}
	full["local/extra"] = LocalModelConfig{}
	if err := assignLocalModelPorts(full); err == nil {
		t.Fatal("full range plus one unassigned entry: expected error")
	}

	// Exactly 256 pure-legacy ids fit and get the full range, no duplicates.
	fit := make(map[string]LocalModelConfig, LocalModelPortRangeSize)
	for i := 0; i < LocalModelPortRangeSize; i++ {
		fit[fmt.Sprintf("local/z%03d", i)] = LocalModelConfig{}
	}
	if err := assignLocalModelPorts(fit); err != nil {
		t.Fatalf("256 legacy ids: %v", err)
	}
	seen := map[int]bool{}
	for id, lm := range fit {
		if lm.Port < LocalModelPortRangeStart || lm.Port >= LocalModelPortRangeStart+LocalModelPortRangeSize || seen[lm.Port] {
			t.Fatalf("%s got bad or duplicate port %d", id, lm.Port)
		}
		seen[lm.Port] = true
	}
}

// (h) LocalModelForPort round-trips with LocalModelPort, including a legacy
// file, and an unregistered id errors without writing.
func TestLocalModelForPortRoundTrip(t *testing.T) {
	setHomeTree(t, t.TempDir())

	if err := SaveLocalModelConfig("local/alpha", true, 1, 0); err != nil {
		t.Fatalf("SaveLocalModelConfig alpha: %v", err)
	}
	if err := SaveLocalModelConfig("local/beta", true, 3, 9000); err != nil {
		t.Fatalf("SaveLocalModelConfig beta: %v", err)
	}
	port, err := LocalModelPort("local/beta")
	if err != nil {
		t.Fatalf("LocalModelPort(beta): %v", err)
	}
	id, lm, ok, err := LocalModelForPort(port)
	if err != nil || !ok || id != "local/beta" || lm.MaxParallel != 3 || lm.ContextSize != 9000 {
		t.Fatalf("LocalModelForPort(%d) = %q, %+v, %v, %v; want local/beta with MaxParallel=3", port, id, lm, ok, err)
	}
	if _, _, ok, err := LocalModelForPort(LocalModelPortRangeStart + LocalModelPortRangeSize - 1); err != nil || ok {
		t.Fatalf("unused port reported ok=%v err=%v", ok, err)
	}
	if _, _, ok, err := LocalModelForPort(0); err != nil || ok {
		t.Fatalf("port 0 reported ok=%v err=%v", ok, err)
	}
	if _, err := LocalModelPort("local/not-registered"); err == nil {
		t.Fatal("LocalModelPort on an unregistered id: expected error")
	}
}

func TestLocalModelForPortLegacyFilePersistsFirst(t *testing.T) {
	setHomeTree(t, t.TempDir())
	writeLegacyLocalModelFile(t, "local/zeta", "local/alpha", "local/mid")

	id, _, ok, err := LocalModelForPort(LocalModelPortRangeStart + 1)
	if err != nil || !ok || id != "local/mid" {
		t.Fatalf("LocalModelForPort(sorted index 1) = %q, %v, %v; want local/mid", id, ok, err)
	}
	wantPort(t, diskLocalModelPorts(t), "local/zeta", LocalModelPortRangeStart+2)
}

// The enabled-only saver flips one model's flag and touches nothing else: a
// model added after the caller's snapshot survives, and every other field of
// the flipped model stays. An unknown id is refused without writing.
func TestSetLocalModelEnabledFlipsOnlyThatFlag(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if err := SaveLocalModelConfig("local/a", true, 2, 4096); err != nil {
		t.Fatal(err)
	}
	if err := SaveLocalModelConfig("local/b", false, 3, 8192); err != nil {
		t.Fatal(err)
	}
	before, err := LocalModelConfigs()
	if err != nil {
		t.Fatal(err)
	}
	// A model registered after the caller took its snapshot.
	if err := SaveLocalModelConfig("local/added-later", true, 1, 2048); err != nil {
		t.Fatal(err)
	}

	saved, err := SetLocalModelEnabled("local/a", false)
	if err != nil {
		t.Fatalf("SetLocalModelEnabled: %v", err)
	}
	disk, err := LocalModelConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(disk) != 3 {
		t.Fatalf("disk has %d models, want 3 (the later-added one must survive): %v", len(disk), disk)
	}
	want := before["local/a"]
	want.Enabled = false
	if got := disk["local/a"]; got != want {
		t.Fatalf("local/a = %+v, want %+v", got, want)
	}
	if got := disk["local/b"]; got != before["local/b"] {
		t.Fatalf("local/b changed: %+v, was %+v", got, before["local/b"])
	}
	if got := disk["local/added-later"]; got.MaxParallel != 1 || got.ContextSize != 2048 || !got.Enabled {
		t.Fatalf("local/added-later changed: %+v", got)
	}
	if len(saved) != len(disk) || saved["local/a"] != disk["local/a"] {
		t.Fatalf("returned map %v does not match disk %v", saved, disk)
	}

	if _, err := SetLocalModelEnabled("local/unknown", true); !errors.Is(err, ErrLocalModelNotRegistered) {
		t.Fatalf("unknown id err = %v, want ErrLocalModelNotRegistered", err)
	}
	after, err := LocalModelConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != 3 || after["local/a"].Enabled {
		t.Fatalf("unknown id changed the disk: %v", after)
	}
}
