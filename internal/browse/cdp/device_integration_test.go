package cdp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

// TestDeviceEmulationRealChrome proves a device preset reaches the live page:
// the mobile viewport, the mobile flag, touch points, the user agent and the
// orientation all change, and clearing it restores the desktop viewport.
// Gated on OCODE_CHROME_PATH like TestInteractRealChrome.
func TestDeviceEmulationRealChrome(t *testing.T) {
	chromePath := os.Getenv("OCODE_CHROME_PATH")
	if chromePath == "" {
		t.Skip("OCODE_CHROME_PATH not set; skipping real-Chrome device test")
	}
	const page = `<!doctype html><html><head><meta name="viewport" content="width=device-width,initial-scale=1"><title>Device</title></head>
<body><p id="out">ready</p></body></html>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(page))
	}))
	defer srv.Close()
	hostPort := strings.TrimPrefix(srv.URL, "http://")

	sup := tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: 2 * time.Second})
	m := NewManager(ManagerOptions{
		ChromePath: chromePath,
		Supervisor: sup,
		Dialer:     newTestGuardedDialer(hostPort),
	})
	defer func() {
		cctx, ccancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer ccancel()
		_ = m.Close(cctx)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	tgt, err := m.Attach(ctx, "tab:device", &recordingSink{})
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := tgt.Navigate(ctx, srv.URL+"/"); err != nil {
		t.Fatalf("Navigate: %v", err)
	}
	if err := tgt.Wait(ctx, "", WaitSpec{Selector: "#out", Timeout: 20 * time.Second}); err != nil {
		t.Fatalf("Wait for #out: %v", err)
	}
	if err := tgt.Resize(ctx, 1000, 600, 1); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	read := func() string {
		t.Helper()
		// Read the live values directly: writing the long JSON into the DOM
		// would overflow a phone viewport and feed back into innerWidth.
		res, err := tgt.evaluateIn(ctx, 0, `JSON.stringify({
			w: innerWidth, h: innerHeight, dpr: devicePixelRatio,
			touch: navigator.maxTouchPoints, ua: navigator.userAgent,
			platform: navigator.platform,
			mobile: navigator.userAgentData ? navigator.userAgentData.mobile : null,
			orientation: screen.orientation ? screen.orientation.type : "",
		})`, true)
		if err != nil {
			t.Fatalf("evaluate: %v", err)
		}
		raw := strings.Trim(string(res.Result.Value), `"`)
		raw = strings.ReplaceAll(raw, `\"`, `"`)
		return raw
	}
	want := func(field, value string) {
		t.Helper()
		if got := read(); !strings.Contains(got, `"`+field+`":`+value) {
			t.Fatalf("%s = %s, want %s (page reported %s)", field, got, value, got)
		}
	}

	dev := &DeviceViewport{
		W: 393, H: 852, DPR: 3, Mobile: true,
		ScreenW: 393, ScreenH: 852, Orientation: "portrait",
		UserAgent: "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) Mobile/15E148 Safari/604.1",
		Platform:  "iPhone",
	}
	if err := tgt.SetDevice(ctx, dev); err != nil {
		t.Fatalf("SetDevice: %v", err)
	}
	want("w", "393")
	want("dpr", "3")
	// Touch emulation makes the page see touch points.
	if got := read(); strings.Contains(got, `"touch":0`) {
		t.Fatalf("touch points stayed 0: %s", got)
	}
	// The mobile user agent, navigator.platform and the client-hint mobile
	// flag are all in force.
	if got := read(); !strings.Contains(got, "iPhone") || !strings.Contains(got, `"platform":"iPhone"`) || !strings.Contains(got, `"mobile":true`) {
		t.Fatalf("mobile identity not in force: %s", got)
	}
	// A resize keeps the preset.
	if err := tgt.Resize(ctx, 1200, 700, 2); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	want("w", "393")

	// Landscape swaps the viewport.
	land := *dev
	land.W, land.H = dev.H, dev.W
	land.Orientation = "landscape"
	if err := tgt.SetDevice(ctx, &land); err != nil {
		t.Fatalf("SetDevice landscape: %v", err)
	}
	want("w", "852")

	// Clearing goes back to the panel size and disables touch.
	if err := tgt.SetDevice(ctx, nil); err != nil {
		t.Fatalf("clear device: %v", err)
	}
	want("w", "1200")
	if got := read(); strings.Contains(got, `"touch":5`) || strings.Contains(got, `"mobile":true`) || strings.Contains(got, "iPhone") {
		t.Fatalf("device emulation stayed on after clear: %s", got)
	}
}
