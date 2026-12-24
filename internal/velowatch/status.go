package velowatch

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/u007/ocode/internal/config"
)

// State is one project's watcher state.
type State string

const (
	// StateDisabled: the per-user setting is off; no process.
	StateDisabled State = "disabled"
	// StateStarting: the process was launched but is not yet known alive.
	StateStarting State = "starting"
	// StateRunning: the watch process ocode started is alive.
	StateRunning State = "running"
	// StateExternal: another process (or a user) holds the store lock; ocode
	// did not start this watcher and will not duplicate it.
	StateExternal State = "external"
	// StateError: binary missing, spawn failed, or the process exited badly.
	StateError State = "error"
)

// Status is one project's observable watcher state. Store is the default
// `<root>/.velo` store path; LastSnapshot is the trimmed contents of its LAST
// file when present.
type Status struct {
	Enabled bool
	State   State
	// Initializing is true while the watcher is starting or still taking its
	// first snapshot (a launch has not written a snapshot yet).
	Initializing bool
	PID          int
	Binary       string
	Version      string
	Store        string
	LastSnapshot string
	Message      string
	// ConfiguredBinary is the user's configured override (empty when automatic),
	// never the resolved path. The UI must write this back, not Binary: Binary
	// is a resolved, version-specific path that would pin a disable to it.
	ConfiguredBinary string
}

// Status reports root's watcher. An unknown root (no in-memory run) reports the
// configured enabled flag plus `disabled`, or `error` when the setting is on but
// the watcher was never started. LastSnapshot is read from `<root>/.velo/LAST`
// only; a custom store destination leaves it empty by design.
func (m *Manager) Status(root string) Status {
	clean := config.CanonicalVeloRoot(root)
	entry := config.VeloProjectFor(clean)
	st := Status{
		Enabled:          entry.Enabled,
		ConfiguredBinary: entry.Binary,
		Store:            filepath.Join(clean, ".velo"),
	}
	if r := m.lookup(clean); r != nil {
		r.mu.Lock()
		st.State = r.state
		st.PID = r.pid
		st.Binary = r.binary
		st.Version = r.version
		st.Message = r.message
		if r.initializing && r.tail != nil && r.tail.sawSnapshot() {
			r.initializing = false
		}
		st.Initializing = r.state == StateStarting || (r.state == StateRunning && r.initializing)
		r.mu.Unlock()
	} else if entry.Enabled {
		st.State = StateError
		st.Message = "watcher not started"
	}
	if st.State == "" {
		st.State = StateDisabled
	}
	st.LastSnapshot = readLastSnapshot(clean)
	return st
}

// readLastSnapshot returns the trimmed `<root>/.velo/LAST` id, or "" when the
// file is absent (a custom destination, or no snapshot yet).
func readLastSnapshot(root string) string {
	data, err := os.ReadFile(filepath.Join(root, ".velo", "LAST"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}
