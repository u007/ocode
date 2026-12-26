package mcplog

import (
	"log"
	"sync"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/paths"
)

var (
	defaultMu    sync.Mutex
	defaultStore *Store
)

// configRetention reads the retention window from ocodeconfig.json, fresh on
// every call. It is consulted only when a prune is due, never per append.
func configRetention() (int, error) {
	return config.MCPLogRetentionDays()
}

// Default returns the process's handle on the log under paths.GlobalDataDir().
// The path is resolved once per process, on first use, so a late write from a
// background MCP call always lands in the same file. An open failure is not
// cached: the next call tries again.
func Default() (*Store, error) {
	defaultMu.Lock()
	defer defaultMu.Unlock()
	if defaultStore != nil {
		return defaultStore, nil
	}
	path, err := paths.MCPLogDBPath()
	if err != nil {
		return nil, err
	}
	s, err := Open(path, configRetention)
	if err != nil {
		return nil, err
	}
	defaultStore = s
	return s, nil
}

// UseStoreForTest makes s the process default until the returned restore func
// runs, so a test can read and count its own rows. The caller owns s and closes
// it. Production code never calls this.
func UseStoreForTest(s *Store) (restore func()) {
	defaultMu.Lock()
	prev := defaultStore
	defaultStore = s
	defaultMu.Unlock()
	return func() {
		defaultMu.Lock()
		defaultStore = prev
		defaultMu.Unlock()
	}
}

// Record appends one entry to the default store. It never fails the caller: a
// failed open or write logs one line through the log package and returns.
// Nothing is written to stdout, which is the MCP protocol in serve mode.
func Record(e Entry) {
	s, err := Default()
	if err != nil {
		log.Printf("mcp log: open: %v", err)
		return
	}
	if err := s.Append(e); err != nil {
		log.Printf("mcp log: append: %v", err)
	}
}
