package cdp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// TestLaunchLoadsHTRExtensionIntoCreatedContexts is the real-Chrome proof
// for the registration fix: launch through the production path
// (launchChromeWithOptions with the embedded extension dir), attach a tab
// (which lands in a CDP-created off-the-record context), navigate it, and
// confirm the tab registers with the shared htrcli daemon — twice against
// the same persistent profile, matching the two-launch requirement.
// Gated on OCODE_CHROME_PATH + OCODE_HTR_TEST_EXTDIR (extracted embedded
// extension with the pinned key) + HTR daemon token in ~/.htrcli/config.json.
func TestLaunchLoadsHTRExtensionIntoCreatedContexts(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome integration test")
	}
	extDir := os.Getenv("OCODE_HTR_TEST_EXTDIR")
	if extDir == "" || !hasExtensionDir(extDir) {
		t.Skip("OCODE_HTR_TEST_EXTDIR unset or invalid; skipping")
	}
	tags := htrDaemonTabsForTest(t)
	if len(tags) == 0 && os.Getenv("OCODE_HTR_TEST_TOKEN") == "" {
		t.Skip("no HTR daemon tabs readable; skipping")
	}

	profile := t.TempDir()
	for run := 1; run <= 2; run++ {
		run := run
		t.Run(fmt.Sprintf("launch%d", run), func(t *testing.T) {
			sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			hcfg := htrLaunchConfig{
				ExtensionDir:   extDir,
				NativeHostName: DefaultHTRNativeHostName,
				SharedMode:     htrSharedModeShared,
			}
			conn, exited, cleanup, _, err := launchChromeWithOptions(ctx, chromePath, sup, nil, hcfg, profile, true, true)
			if err != nil {
				t.Fatalf("launch: %v", err)
			}
			defer cleanup()
			_ = exited

			// Created (off-the-record) context, like every Attach tab.
			var bcRes struct {
				BrowserContextID string `json:"browserContextId"`
			}
			if err := conn.Call(ctx, "", "Target.createBrowserContext", map[string]any{}, &bcRes); err != nil {
				t.Fatalf("createBrowserContext: %v", err)
			}
			var tgRes struct {
				TargetID string `json:"targetId"`
			}
			if err := conn.Call(ctx, "", "Target.createTarget", map[string]any{
				"url": "about:blank", "browserContextId": bcRes.BrowserContextID,
			}, &tgRes); err != nil {
				t.Fatalf("createTarget: %v", err)
			}
			var atRes struct {
				SessionID string `json:"sessionId"`
			}
			if err := conn.Call(ctx, "", "Target.attachToTarget", map[string]any{
				"targetId": tgRes.TargetID, "flatten": true,
			}, &atRes); err != nil {
				t.Fatalf("attachToTarget: %v", err)
			}
			sid := atRes.SessionID
			if err := conn.Call(ctx, sid, "Page.enable", nil, nil); err != nil {
				t.Fatalf("Page.enable: %v", err)
			}
			url := fmt.Sprintf("https://example.com/?gated-launch=%d-%d", run, time.Now().Unix())
			before := htrDaemonTabIDs(t)
			if err := conn.Call(ctx, sid, "Page.navigate", map[string]any{"url": url}, nil); err != nil {
				t.Fatalf("Page.navigate: %v", err)
			}
			deadline := time.Now().Add(25 * time.Second)
			var found map[string]any
			for time.Now().Before(deadline) {
				for _, tab := range htrDaemonTabsForTest(t) {
					u, _ := tab["url"].(string)
					if u == url {
						if idf, ok := tab["id"].(float64); ok {
							if _, seen := before[int64(idf)]; !seen {
								found = tab
							}
						}
					}
				}
				if found != nil {
					break
				}
				time.Sleep(time.Second)
			}
			if found == nil {
				t.Fatalf("created-context tab %q never registered with the daemon (launch %d)", url, run)
			}
			if origin, _ := found["origin"].(string); origin != "ocode" {
				t.Fatalf("registered tab origin = %q, want ocode (found=%v)", origin, found)
			}
			_ = conn.Call(ctx, "", "Target.disposeBrowserContext", map[string]any{"browserContextId": bcRes.BrowserContextID}, nil)
		})
	}
}

func htrDaemonTabsForTest(t *testing.T) []map[string]any {
	t.Helper()
	cfgPath := filepath.Join(os.Getenv("HOME"), ".htrcli", "config.json")
	var cfg struct {
		Server string `json:"server"`
		Token  string `json:"token"`
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	if err := json.Unmarshal(data, &cfg); err != nil || cfg.Server == "" {
		return nil
	}
	if tok := os.Getenv("OCODE_HTR_TEST_TOKEN"); tok != "" {
		cfg.Token = tok
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, strings.TrimSuffix(cfg.Server, "/")+"/api/tabs", nil)
	if err != nil {
		return nil
	}
	if cfg.Token != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.Token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var env struct {
		Data []map[string]any `json:"data"`
		Tabs []map[string]any `json:"tabs"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return nil
	}
	if env.Data != nil {
		return env.Data
	}
	return env.Tabs
}

func htrDaemonTabIDs(t *testing.T) map[int64]bool {
	t.Helper()
	ids := map[int64]bool{}
	for _, tab := range htrDaemonTabsForTest(t) {
		if idf, ok := tab["id"].(float64); ok {
			ids[int64(idf)] = true
		}
	}
	return ids
}
