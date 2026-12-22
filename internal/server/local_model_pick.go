package server

import (
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/discovery"
)

// refusedModelNotRunning refuses a "local/<id>" pick whose server is not
// running, writing the 409 itself and reporting true. The web pick has no warm
// step (the TUI's handleModelCmd starts a stopped local model on pick), so a
// stopped pick would rebuild the agent into a client with no base URL.
//
// It probes the one model's persisted port with the same short probe the
// Models view uses. Any other id is left alone, and so is an unregistered
// local one (the turn then fails with its own message). Both callers run it
// before writing any metadata, so a refused pick changes nothing.
func refusedModelNotRunning(w http.ResponseWriter, model string) bool {
	if !strings.HasPrefix(model, "local/") {
		return false
	}
	lm, ok, err := config.LocalModelConfigFor(model)
	if err != nil {
		// A failed read cannot prove the model is up: refuse rather than save a
		// pick that may not resolve, and say why in the log.
		log.Printf("model pick %s: read local model config: %v", model, err)
		writeError(w, http.StatusInternalServerError, "could not check the local model's state: "+err.Error())
		return true
	}
	if !ok {
		// Not registered here: nothing to probe. The turn fails later with
		// the client's own "unknown local model" message, which is more
		// accurate than this check guessing (it may be registered on a
		// remote host).
		return false
	}
	// No port means it was registered but never started (or its port was
	// stripped by an older binary): nothing serves it, so it is not running.
	if lm.Port <= 0 {
		writeError(w, http.StatusConflict, fmt.Sprintf("%s has no server port yet; start it in the Models view first", model))
		return true
	}
	if _, live := discovery.ProbeModelInstance(model, lm.Port); live {
		return false
	}
	writeError(w, http.StatusConflict, fmt.Sprintf("%s is not running; start it in the Models view first", model))
	return true
}
