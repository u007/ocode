package agent

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/tool"
)

// localOCRResolveTimeout bounds waiting for a local OCR model to come up. A
// model that is already running answers in one probe; a cold start is given
// this long, never the chat server's full multi-minute health budget.
const localOCRResolveTimeout = 3 * time.Minute

// resolveLocalOCR returns the live OpenAI-compatible endpoint of a registered
// local OCR model, starting it only when it is enabled and not already up. A
// stopped model is never resurrected: every stop path persists enabled=false
// first, so the enabled check is the guard. It backs
// tool.OcrTool.LocalOCRResolve (wired in NewAgent).
func (a *Agent) resolveLocalOCR(id string) (tool.LocalOCRModel, error) {
	lm, ok, err := config.LocalModelConfigFor(id)
	if err != nil {
		return tool.LocalOCRModel{}, err
	}
	if !ok {
		return tool.LocalOCRModel{}, fmt.Errorf("not a registered local model")
	}
	if !lm.Enabled {
		return tool.LocalOCRModel{}, fmt.Errorf("not enabled (start it in the Models view or with /localmodel enable)")
	}
	man, ok := discovery.ChatManifestForHost(id)
	if !ok {
		return tool.LocalOCRModel{}, fmt.Errorf("no chat manifest for this host")
	}
	if man.MMProjPath == "" {
		return tool.LocalOCRModel{}, fmt.Errorf("has no vision projector, so it cannot read images")
	}
	base := discovery.LocalModelBaseURL(id)
	if base == "" {
		done := make(chan error, 1)
		crashguard.Go(func() { done <- EnsureLocalModelRunning(a, id) })
		select {
		case err := <-done:
			if err != nil {
				return tool.LocalOCRModel{}, err
			}
		case <-time.After(localOCRResolveTimeout):
			return tool.LocalOCRModel{}, fmt.Errorf("timed out after %s waiting for it to start", localOCRResolveTimeout)
		}
		if base = discovery.LocalModelBaseURL(id); base == "" {
			return tool.LocalOCRModel{}, fmt.Errorf("started but no server answered on its port")
		}
	}
	return tool.LocalOCRModel{ID: id, BaseURL: base, ServeID: man.ExpectedServeID()}, nil
}

// RunningOCRLocalModels lists the running local models that can OCR: registered
// to an actually-listening port and carrying a vision projector, sorted by id.
// It backs tool.OcrTool.RunningOCRLocalModels.
func RunningOCRLocalModels() []tool.LocalOCRModel {
	regs, err := config.LocalModelConfigs()
	if err != nil {
		// Not "no models": the read failed, so say so instead of returning an
		// empty list that reads as "nothing is running".
		emitDebug("LOCALMODEL", fmt.Sprintf("list local OCR models: read config: %v", err))
		return nil
	}
	type candidate struct {
		id   string
		man  discovery.ServerManifest
		port int
	}
	cands := make([]candidate, 0, len(regs))
	for id, lm := range regs {
		man, ok := discovery.ChatManifestForHost(id)
		if !ok || man.MMProjPath == "" {
			continue
		}
		cands = append(cands, candidate{id: id, man: man, port: lm.Port})
	}
	// Probe in parallel: each probe is bounded by its own HTTP timeout, and a
	// sequential scan would stall an unconfigured OCR call on every model.
	var wg sync.WaitGroup
	var mu sync.Mutex
	out := make([]tool.LocalOCRModel, 0, len(cands))
	for _, c := range cands {
		c := c
		wg.Add(1)
		crashguard.Go(func() {
			defer wg.Done()
			if c.port <= 0 {
				return
			}
			info, ok := discovery.ProbeModelInstance(c.id, c.port)
			if !ok {
				return
			}
			mu.Lock()
			out = append(out, tool.LocalOCRModel{ID: c.id, BaseURL: info.BaseURL + "/v1", ServeID: c.man.ExpectedServeID()})
			mu.Unlock()
		})
	}
	wg.Wait()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// IsLocalOCRModelID reports whether id is a registered local model that can
// OCR (its manifest carries a vision projector), so the OCR pickers offer only
// models that could actually read an image.
func IsLocalOCRModelID(id string) bool {
	if !strings.HasPrefix(id, "local/") {
		return false
	}
	man, ok := discovery.ChatManifestForHost(id)
	return ok && man.MMProjPath != ""
}
