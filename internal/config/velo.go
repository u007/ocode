package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/paths"
)

// Velo per-project watcher settings.
//
// The toggle and the optional binary override live in ocode's per-user data dir
// (<GlobalDataDir>/velo.json), never in the project tree: a value committed to a
// cloned repo must not be able to enable a watcher or point the binary at a
// checked-in executable. Keys are canonical project roots as resolved by the
// server that owns the project.
const veloConfigFileName = "velo.json"

// veloProjectsKey is the sole top-level member ocode writes. Unknown top-level
// keys are preserved verbatim when the file is spliced.
const veloProjectsKey = "projects"

// VeloProject is one project's velo entry. The zero value means disabled with
// automatic binary resolution.
type VeloProject struct {
	Enabled bool   `json:"enabled"`
	Binary  string `json:"binary"`
}

// VeloConfig is the on-disk shape of velo.json.
type VeloConfig struct {
	Projects map[string]VeloProject `json:"projects"`
}

// VeloConfigPath returns <GlobalDataDir>/velo.json.
func VeloConfigPath() (string, error) {
	dir, err := paths.GlobalDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, veloConfigFileName), nil
}

// LoadVeloConfig reads the velo setting. A missing (or empty) file is an empty
// config. A malformed file is an error and is never treated as empty, so a
// caller cannot silently reset the setting.
func LoadVeloConfig() (VeloConfig, error) {
	cfg := VeloConfig{Projects: map[string]VeloProject{}}
	path, err := VeloConfigPath()
	if err != nil {
		return cfg, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, fmt.Errorf("read velo config: %w", err)
	}
	if err := decodeVeloConfig(data, &cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// VeloProjectFor returns root's entry. An absent entry (or an unreadable file)
// is the zero value, which means disabled.
func VeloProjectFor(root string) VeloProject {
	key := CanonicalVeloRoot(root)
	if key == "" {
		return VeloProject{}
	}
	cfg, err := LoadVeloConfig()
	if err != nil {
		log.Printf("config: load velo settings: %v (treating %q as disabled)", err, key)
		return VeloProject{}
	}
	return cfg.Projects[key]
}

// SetVeloProject stores root's entry as a load-modify-write under
// velo.json.lock, the same cross-process primitive as the project skill
// preferences, so the TUI, web server and desktop app cannot clobber each
// other. The file is re-read inside the lock: a stale in-memory copy is never
// written. An entry that is disabled with no binary override is DELETED rather
// than written as {}, so a project the user turned off leaves no trace.
func SetVeloProject(root string, entry VeloProject) error {
	key := CanonicalVeloRoot(root)
	if key == "" {
		return fmt.Errorf("empty project root")
	}
	path, err := VeloConfigPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	unlock, err := lockFilePath(path + ".lock")
	if err != nil {
		return err
	}
	defer unlock()

	existing, readErr := os.ReadFile(path)
	exists := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		return fmt.Errorf("read velo config: %w", readErr)
	}
	cfg := VeloConfig{Projects: map[string]VeloProject{}}
	if exists {
		if err := decodeVeloConfig(existing, &cfg); err != nil {
			return err
		}
	}

	entry.Binary = strings.TrimSpace(entry.Binary)
	if entry.Enabled || entry.Binary != "" {
		cfg.Projects[key] = entry
	} else {
		delete(cfg.Projects, key)
	}

	remove := len(cfg.Projects) == 0
	if remove && !exists {
		return nil
	}
	out, err := spliceTopLevelKey(existing, veloProjectsKey, cfg.Projects, remove)
	if err != nil {
		return fmt.Errorf("parse existing velo config: %w", err)
	}
	if exists && bytes.Equal(out, existing) {
		return nil
	}
	if !exists || len(bytes.TrimSpace(existing)) == 0 {
		out = append(out, '\n') // a file we just created ends with a newline
	}
	return writeFileAtomic(path, out, 0o644)
}

// decodeVeloConfig parses velo.json into cfg, resetting Projects first. Only the
// "projects" member is decoded; everything else is left to the caller's bytes.
func decodeVeloConfig(data []byte, cfg *VeloConfig) error {
	cfg.Projects = map[string]VeloProject{}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("parse velo config: %w", err)
	}
	block, ok := raw[veloProjectsKey]
	if !ok {
		return nil
	}
	if err := json.Unmarshal(block, &cfg.Projects); err != nil {
		return fmt.Errorf("parse velo projects: %w", err)
	}
	if cfg.Projects == nil {
		cfg.Projects = map[string]VeloProject{}
	}
	return nil
}

// CanonicalVeloRoot is the key form of a project root: trimmed, cleaned, and
// symlink-resolved when it exists. Resolving the symlink means an entry stored
// through one alias of a project is found through another (and through the
// manager's per-root keys), so the watcher is never duplicated for the same
// directory. Empty (including whitespace-only) is not a project.
func CanonicalVeloRoot(root string) string {
	root = strings.TrimSpace(root)
	if root == "" {
		return ""
	}
	root = filepath.Clean(root)
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	return root
}
