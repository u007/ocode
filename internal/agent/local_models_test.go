package agent

import (
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
)

// TestStartLocalModelInstanceNilAgentErrors pins the nil-agent behaviour of
// StartLocalModelInstance: the port lookup runs first (an unregistered model
// fails there), and a registered model with no agent fails on the registry
// check. The wrapper split in local_models.go must keep both orders.
func TestStartLocalModelInstanceNilAgentErrors(t *testing.T) {
	setHomeTree(t, t.TempDir())

	err := StartLocalModelInstance(nil, "local/not-registered-pin", 1, 1)
	if err == nil || !strings.Contains(err.Error(), "is not registered") {
		t.Fatalf("unregistered model with nil agent: err = %v, want a 'is not registered' error", err)
	}

	const id = "local/registered-pin"
	if err := config.SaveLocalModelConfig(id, true, 1, 1); err != nil {
		t.Fatalf("SaveLocalModelConfig: %v", err)
	}
	err = StartLocalModelInstance(nil, id, 1, 1)
	if err == nil || err.Error() != "agent process registry unavailable" {
		t.Fatalf("registered model with nil agent: err = %v, want %q", err, "agent process registry unavailable")
	}
}
