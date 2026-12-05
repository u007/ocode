package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalAPIConfigDefaultsWhenAbsent(t *testing.T) {
	setHomeTree(t, t.TempDir())

	cfg, err := LoadLocalAPIConfig()
	if err != nil {
		t.Fatalf("LoadLocalAPIConfig: %v", err)
	}
	if cfg.Enabled || cfg.Port != 11456 || cfg.MaxLoaded != 3 {
		t.Fatalf("defaults = %+v, want disabled, port 11456, max_loaded 3", cfg)
	}
}

func TestLocalAPIConfigPartialBlockKeepsDefaults(t *testing.T) {
	setHomeTree(t, t.TempDir())
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"local_api":{"enabled":true}}`), 0600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadLocalAPIConfig()
	if err != nil {
		t.Fatalf("LoadLocalAPIConfig: %v", err)
	}
	if !cfg.Enabled || cfg.Port != 11456 || cfg.MaxLoaded != 3 {
		t.Fatalf("partial block = %+v, want enabled with default port 11456 and max_loaded 3", cfg)
	}
}

func TestSaveLocalAPIConfigRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name string
		cfg  LocalAPIConfig
	}{
		{"port below range", LocalAPIConfig{Port: 1023, MaxLoaded: 3}},
		{"port above range", LocalAPIConfig{Port: 65536, MaxLoaded: 3}},
		{"port zero", LocalAPIConfig{Port: 0, MaxLoaded: 3}},
		{"port is the embedder port", LocalAPIConfig{Port: LocalEmbedderPort, MaxLoaded: 3}},
		{"port is the first model port", LocalAPIConfig{Port: LocalModelPortRangeStart, MaxLoaded: 3}},
		{"port is the last model port", LocalAPIConfig{Port: LocalModelPortRangeStart + LocalModelPortRangeSize - 1, MaxLoaded: 3}},
		{"max_loaded zero", LocalAPIConfig{Port: 11456, MaxLoaded: 0}},
		{"max_loaded above range", LocalAPIConfig{Port: 11456, MaxLoaded: 17}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setHomeTree(t, t.TempDir())
			err := SaveLocalAPIConfig(tc.cfg)
			if !errors.Is(err, ErrLocalAPIInvalid) {
				t.Fatalf("SaveLocalAPIConfig(%+v) = %v, want ErrLocalAPIInvalid", tc.cfg, err)
			}
			got, loadErr := LoadLocalAPIConfig()
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			if got.Port != 11456 || got.MaxLoaded != 3 || got.Enabled {
				t.Fatalf("rejected save changed the file: %+v", got)
			}
		})
	}
}

// Ports next to the reserved block stay valid: the gateway default, the port
// just below the embedder, and the first port after the model range.
func TestLocalAPIConfigAcceptsPortsOutsideReservedBlock(t *testing.T) {
	for _, port := range []int{LocalAPIDefaultPort, LocalEmbedderPort - 1, LocalModelPortRangeStart + LocalModelPortRangeSize} {
		cfg := LocalAPIConfig{Port: port, MaxLoaded: 3}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("Validate(port %d) = %v, want nil", port, err)
		}
	}
}

func TestLocalAPIConfigRoundTrip(t *testing.T) {
	setHomeTree(t, t.TempDir())
	want := LocalAPIConfig{Enabled: true, Port: 12000, MaxLoaded: 5}
	if err := SaveLocalAPIConfig(want); err != nil {
		t.Fatalf("SaveLocalAPIConfig: %v", err)
	}
	got, err := LoadLocalAPIConfig()
	if err != nil {
		t.Fatalf("LoadLocalAPIConfig: %v", err)
	}
	if got != want {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
}

func TestLocalAPIConfigUntouchedDefaultsWriteNoKey(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if err := SaveLocalAPIConfig(LocalAPIConfig{Enabled: false, Port: 11456, MaxLoaded: 3}); err != nil {
		t.Fatalf("SaveLocalAPIConfig: %v", err)
	}
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "local_api") {
		t.Fatalf("default settings wrote a local_api key:\n%s", data)
	}
}

func TestLocalAPIConfigFileHoldsNoKey(t *testing.T) {
	setHomeTree(t, t.TempDir())
	if err := SaveLocalAPIConfig(LocalAPIConfig{Enabled: true, Port: 11456, MaxLoaded: 3}); err != nil {
		t.Fatalf("SaveLocalAPIConfig: %v", err)
	}
	path, err := getGlobalOcodeConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"local_api"`) {
		t.Fatalf("enabled settings were not written:\n%s", data)
	}
	if strings.Contains(string(data), "ocl_") || strings.Contains(string(data), "api_key") {
		t.Fatalf("ocodeconfig.json must not carry a key:\n%s", data)
	}
}
