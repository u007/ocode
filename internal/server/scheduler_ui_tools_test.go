package server

import (
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/tool"
)

// TestCronAgentToolsExcludeUITools: a scheduled firing has no web session to
// render a form, so the ui tools must not reach its agent. The read tool stays,
// which proves the builder still loads the normal toolset.
func TestCronAgentToolsExcludeUITools(t *testing.T) {
	tools, lspMgr := cronAgentTools(&config.Config{})
	if lspMgr != nil {
		defer lspMgr.Close()
	}
	var sawRead bool
	for _, tl := range tools {
		if tool.IsUIToolName(tl.Name()) {
			t.Fatalf("cron agent received ui tool %q", tl.Name())
		}
		if tl.Name() == "read" {
			sawRead = true
		}
	}
	if !sawRead {
		t.Fatalf("cron agent lost the normal toolset: no read tool in %d tools", len(tools))
	}
}
