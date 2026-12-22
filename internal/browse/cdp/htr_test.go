package cdp

import (
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/u007/ocode/internal/tool"
)

func testPort(r *http.Request) int {
	_, port, _ := net.SplitHostPort(r.Host)
	n, _ := strconv.Atoi(port)
	return n
}

func newTestSupervisor(t *testing.T) *tool.ProcessSupervisor {
	t.Helper()
	return tool.NewProcessSupervisor(tool.ProcessSupervisorOptions{GracePeriod: time.Second})
}

func TestNormalizeHTRPort(t *testing.T) {
	if p, err := NormalizeHTRPort(0); err != nil || p != DefaultHTRPort {
		t.Fatalf("port 0 → (%d, %v), want (%d, nil)", p, err, DefaultHTRPort)
	}
	if p, err := NormalizeHTRPort(3845); err != nil || p != 3845 {
		t.Fatalf("port 3845 → (%d, %v)", p, err)
	}
	for _, bad := range []int{-1, 65536} {
		if _, err := NormalizeHTRPort(bad); err == nil {
			t.Fatalf("port %d must fail", bad)
		}
	}
}

func TestResolveHTRCliBinary(t *testing.T) {
	dir := t.TempDir()
	name := "htrcli-test-bin"
	if os.Getenv("OS") != "" {
		_ = name
	}
	p := filepath.Join(dir, "htrcli")
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Configured path wins.
	got, err := ResolveHTRCliBinary(p)
	if err != nil || got != p {
		t.Fatalf("configured → (%q, %v), want (%q, nil)", got, err, p)
	}
	// Env fallback.
	t.Setenv("OCODE_HTRCLI_PATH", p)
	got, err = ResolveHTRCliBinary("")
	if err != nil || got != p {
		t.Fatalf("env → (%q, %v), want (%q, nil)", got, err, p)
	}
	// Missing everywhere errors loudly (PATH isolated to an empty dir —
	// note the binary above lives in dir, not emptyDir, so LookPath fails).
	emptyDir := t.TempDir()
	t.Setenv("OCODE_HTRCLI_PATH", filepath.Join(dir, "missing"))
	t.Setenv("HTRCLI_PATH", filepath.Join(dir, "missing2"))
	t.Setenv("PATH", emptyDir)
	if _, err := ResolveHTRCliBinary(""); err == nil {
		t.Fatal("expected error when htrcli unresolvable")
	}
	_ = name
}

// serveHTRHealth mirrors the real htrcli daemon: every route (health included)
// requires the bearer token and the body is wrapped as {"ok":true,"data":{...}}.
// The managed daemon's token is its identity.
func serveHTRHealth(w http.ResponseWriter, r *http.Request, identity, socket string) {
	if r.Header.Get("Authorization") != "Bearer "+identity {
		w.WriteHeader(401)
		_, _ = fmt.Fprint(w, `{"error":"unauthorized","ok":false}`)
		return
	}
	w.WriteHeader(200)
	_, _ = fmt.Fprintf(w, `{"ok":true,"data":{"service":"htrcli","managed":true,"identity":%q,"port":%d,"socket":%q,"status":"running","connectedTabs":0,"uptime":0}}`, identity, testPort(r), socket)
}

func TestHTRHealthy(t *testing.T) {
	lg := log.Default()
	identity := "test-managed"
	socket := "test-socket"
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			serveHTRHealth(w, r, identity, socket)
			return
		}
		w.WriteHeader(404)
	}))
	defer ok.Close()
	u, _ := url.Parse(ok.URL)
	port, _ := strconv.Atoi(strings.Split(u.Host, ":")[1])
	if !htrHealthyForInstance(port, socket, identity) {
		t.Fatal("healthy server must probe true")
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	}))
	defer bad.Close()
	bu, _ := url.Parse(bad.URL)
	bport, _ := strconv.Atoi(strings.Split(bu.Host, ":")[1])
	if HTRHealthy(bport, lg) {
		t.Fatal("500 server must probe false")
	}
	if HTRHealthy(1, lg) {
		t.Fatal("closed port must probe false")
	}
}

func TestEnsureHTRServe_ReusesHealthy(t *testing.T) {
	identity := "reuse-managed"
	socket := "reuse-socket"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			serveHTRHealth(w, r, identity, socket)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(strings.Split(u.Host, ":")[1])
	// nil supervisor: reuse-only mode must succeed without spawning.
	t.Setenv("HOME", t.TempDir())
	if err := htrWriteOwner(identity, port, os.Getpid(), socket, os.Args[0], time.Now(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	st, err := EnsureHTRServe(nil, HTROptions{Enabled: true, Port: port, SocketPath: socket}, log.Default())
	if err != nil {
		t.Fatalf("reuse → %v", err)
	}
	if !st.Running || st.Owned {
		t.Fatalf("reuse must be running+unowned: %+v", st)
	}
}

func TestEnsureHTRServe_NoSupervisorMissing(t *testing.T) {
	if _, err := EnsureHTRServe(nil, HTROptions{Enabled: true, Port: 1}, log.Default()); err == nil {
		t.Fatal("missing daemon without supervisor must error")
	}
}

// TestEnsureHTRServe_VerifiesReadinessInBackground pins the split that
// TestEnsureHTRServe_MissingBinary used to depend on. That test asserted
// EnsureHTRServe returns an error when no daemon answers /api/health, which was
// true only while readiness was a SYNCHRONOUS 5s wait. The shared-daemon feature
// made it non-blocking on purpose (CHANGES.md: "Readiness never blocks boot"), so
// the old assertion became obsolete rather than the code becoming wrong.
//
// The invariant worth keeping is that verification is dispatched through
// launchSharedVerifyFn and is NOT awaited: EnsureHTRServe returns while the
// verifier is still running. The seam is used rather than a real spawn because a
// spawn on an unprivileged port dies immediately for reasons unrelated to
// readiness, which would let this test pass or fail on the wrong cause — it did
// exactly that in an earlier draft.
func TestEnsureHTRServe_VerifiesReadinessInBackground(t *testing.T) {
	requireEmbeddedHTRAssets(t)
	isolateHTROwnerState(t)
	withStubbedProbes(t, false, false)

	// Take over the verify launcher: record that it was called, then hold the
	// verifier open so the main goroutine can observe that EnsureHTRServe
	// returned before it finished.
	release := make(chan struct{})
	var finished atomic.Bool
	verifyStarted := make(chan struct{})
	origLaunch := launchSharedVerifyFn
	launchSharedVerifyFn = func(fn func()) {
		origLaunch(func() {
			verifyStarted <- struct{}{}
			<-release
			finished.Store(true)
		})
	}
	t.Cleanup(func() { launchSharedVerifyFn = origLaunch })

	sup := newTestSupervisor(t)
	// freePort yields a bindable port, and the socket path is kept SHORT on
	// purpose: isolateHTROwnerState nests a long t.TempDir(), and a sockaddr_un
	// path over ~104 bytes fails to bind with EINVAL, which would kill the
	// spawned daemon before this test's branch is ever reached.
	// Unique per invocation too: under -count the previous iteration's daemon
	// can still be accepting on a pid-only name when this one starts.
	sock := filepath.Join(os.TempDir(), fmt.Sprintf("htrverify%d-%d.sock", os.Getpid(), time.Now().UnixNano()%1_000_000))
	t.Cleanup(func() { _ = os.Remove(sock) })
	// The verifier stays held open until the assertions below have run. Releasing
	// it straight after EnsureHTRServe returned let it finish before the
	// finished.Load() check about one run in five, failing a correct build.
	releaseVerifier := sync.OnceFunc(func() { close(release) })
	t.Cleanup(releaseVerifier)
	st, err := EnsureHTRServe(sup, HTROptions{Enabled: true, Port: freePort(t), SocketPath: sock}, log.Default())

	if err != nil {
		t.Fatalf("EnsureHTRServe must not fail here: %v", err)
	}
	if !st.Running || !st.StartedByOcode {
		t.Fatalf("a freshly spawned daemon must report running+startedByOcode: %+v", st)
	}

	select {
	case <-verifyStarted:
	case <-time.After(5 * time.Second):
		t.Fatal("background readiness verification was never launched")
	}
	if finished.Load() {
		t.Fatal("the verifier completed before EnsureHTRServe returned; readiness is meant to be waited on only AFTER the boot path moves on")
	}
	releaseVerifier()

	// Let the background goroutine finish so it cannot race a later test's stubs.
	waitForVerify(t, &finished)
}

// waitForVerify bounds the wait for the background verifier to unwind.
func waitForVerify(t *testing.T, finished *atomic.Bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if finished.Load() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("background verifier never finished; it would race the next test's probe stubs")
}

// TestResolveHTRCliBinaryErrorsWhenNothingResolves keeps the other half of the
// old test's intent — a lookup that finds no candidate must fail loudly and say
// what to set. It exercises the resolver directly because EnsureHTRServe no
// longer reaches it in a normal checkout: ResolveHTRAssetsForHost runs first and
// extracts htrcli from the embedded htr-assets.zip, so assets.CliPath is always
// a real path and the erroring fallback is dead code unless the archive is absent.
func TestResolveHTRCliBinaryErrorsWhenNothingResolves(t *testing.T) {
	t.Setenv("OCODE_HTRCLI_PATH", filepath.Join(t.TempDir(), "missing-htrcli"))
	t.Setenv("HTRCLI_PATH", filepath.Join(t.TempDir(), "missing-htrcli-2"))
	t.Setenv("PATH", t.TempDir())

	_, err := ResolveHTRCliBinary("")
	if err == nil {
		t.Fatal("a lookup with no reachable candidate must error")
	}
	if !strings.Contains(err.Error(), "htrcli") {
		t.Fatalf("error %q must name the binary it could not find", err)
	}
}

func TestResolveHTRSocketPathIsNamespaced(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path, err := ResolveHTRSocketPath("")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(filepath.ToSlash(path), "/ocode/htr/daemon.sock") {
		t.Fatalf("socket path = %q, want ocode-managed path", path)
	}
	if strings.Contains(path, ".htrcli") {
		t.Fatalf("socket path must not reuse standalone htrcli namespace: %q", path)
	}
}

func TestNativeHostManifestDoesNotTouchStandaloneHost(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("OCODE_HTR_EXTENSION_ORIGIN", "chrome-extension://abcdefghijklmnop/")
	dir, err := nativeMessagingDir("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	standalone := filepath.Join(dir, "com.htrcontrol.host.json")
	if err := os.WriteFile(standalone, []byte("standalone"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureNativeHostManifest("com.ocode.htrcontrol", "/tmp/htrcli", "", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(standalone)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "standalone" {
		t.Fatalf("standalone native host was modified: %q", data)
	}
	if _, err := os.Stat(filepath.Join(dir, "com.ocode.htrcontrol.json")); err != nil {
		t.Fatalf("namespaced native host missing: %v", err)
	}
	if err := ensureNativeHostManifest("com.htrcontrol.host", "/tmp/htrcli", "", "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"); err == nil {
		t.Fatal("standalone native host name must be rejected")
	}
}

func TestNativeHostBrowserFamilies(t *testing.T) {
	if got := browserFamily("/Applications/Chromium.app/Contents/MacOS/Chromium"); got != "chromium" {
		t.Fatalf("browser family = %q, want chromium", got)
	}
	if got := browserFamily("/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"); got != "edge" {
		t.Fatalf("browser family = %q, want edge", got)
	}
	if got := nativeMessagingRegistryRoot("brave.exe"); got == "" {
		t.Fatal("Brave must have a native-host registry root")
	}
}

func TestHTRLeaseReleaseRemovesLease(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	lease, err := acquireHTRLease(45678, "test-socket", "test-identity", log.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(lease.path); err != nil {
		t.Fatalf("lease file missing: %v", err)
	}
	lease.release()
	if _, err := os.Stat(lease.path); !os.IsNotExist(err) {
		t.Fatalf("lease file still exists after release: %v", err)
	}
}

func TestHTRDaemonExitIsMarkedAndCanBeReplaced(t *testing.T) {
	sup := newTestSupervisor(t)
	cmd := exec.Command("sh", "-c", "exit 7")
	rec, err := tool.StartSupervised(sup, cmd, tool.ProcessRegistration{ID: htrServeID, Name: "htrcli serve", Kind: tool.ProcessKindHTR})
	if err != nil {
		t.Fatal(err)
	}
	go watchHTRExit(cmd, sup, rec, "test-identity", log.Default())
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got, ok := sup.Lookup(htrServeID); ok && got.Status != tool.ProcRunning {
			if got.ExitCode != 7 {
				t.Fatalf("exit code = %d, want 7", got.ExitCode)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("daemon exit was not marked")
}

func TestEmbeddedExtensionGetsStableNativeMessagingOrigin(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "manifest.json")
	if err := os.WriteFile(manifest, []byte(`{"manifest_version":3,"name":"test"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := pinExtensionKey(dir); err != nil {
		t.Fatal(err)
	}
	origins, err := nativeHostAllowedOrigins(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(origins) != 1 || !strings.HasPrefix(origins[0], "chrome-extension://") || !strings.HasSuffix(origins[0], "/") {
		t.Fatalf("origins = %#v", origins)
	}
}

// TestEmbeddedExtensionKeyIsRealPKIX pins the advisor's acceptance test:
// the committed constant must parse as a real RSA public key (a typed-
// looking filler string would decode but fail ParsePKIXPublicKey), and
// the ID derived from it the Chrome way (sha256 of the DER, first 16
// bytes nibble-mapped, as nativeHostAllowedOrigins does) must be the
// origin the pinned extract allows. Two extracts pinned the same way
// must agree, which is the cross-version stability the fix exists for.
func TestEmbeddedExtensionKeyIsRealPKIX(t *testing.T) {
	der, err := base64.StdEncoding.DecodeString(embeddedExtensionKey)
	if err != nil {
		t.Fatalf("decode embeddedExtensionKey: %v", err)
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		t.Fatalf("embeddedExtensionKey is not a valid PKIX public key: %v", err)
	}
	if _, ok := pub.(*rsa.PublicKey); !ok {
		t.Fatalf("embeddedExtensionKey parsed as %T, want *rsa.PublicKey", pub)
	}
	sum := sha256.Sum256(der)
	var id strings.Builder
	for _, b := range sum[:16] {
		id.WriteByte('a' + (b >> 4))
		id.WriteByte('a' + (b & 0x0f))
	}
	want := "chrome-extension://" + id.String() + "/"

	origins := make([]string, 0, 2)
	for i := 0; i < 2; i++ {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"manifest_version":3,"name":"test"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := pinExtensionKey(dir); err != nil {
			t.Fatal(err)
		}
		got, err := nativeHostAllowedOrigins(dir)
		if err != nil {
			t.Fatal(err)
		}
		origins = append(origins, got...)
	}
	if len(origins) != 2 || origins[0] != want || origins[1] != want {
		t.Fatalf("origins = %#v, want [%q %q]", origins, want, want)
	}
}

func TestEmbeddedExtensionNativeHostNameIsNamespaced(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "worker.js"), []byte(`connectNative("com.htrcontrol.host")`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := rewriteNativeHostName(dir, "com.test.htr"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "worker.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "com.htrcontrol.host") || !strings.Contains(string(data), "com.test.htr") {
		t.Fatalf("rewritten extension = %q", data)
	}
}

// freePort returns a currently-unused loopback TCP port so status/stop tests
// never collide with a real managed daemon in the developer environment.
func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().(*net.TCPAddr).Port
}

func TestHTRDaemonStatus(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	identity := "status-managed"
	socket := "status-socket"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			serveHTRHealth(w, r, identity, socket)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(strings.Split(u.Host, ":")[1])

	// No owner marker: reported stopped but still labeled with addr/port.
	info := HTRDaemonStatus(port, socket, "")
	if info.Running || info.Managed {
		t.Fatalf("no marker must report stopped: %+v", info)
	}
	if info.Port != port || info.Addr != htrAddr(port) {
		t.Fatalf("addr/port = %q/%d, want %q/%d", info.Addr, info.Port, htrAddr(port), port)
	}

	// Owner marker + healthy daemon: running, managed, binary from the marker.
	if err := htrWriteOwner(identity, port, os.Getpid(), socket, "/opt/htrcli", time.Now(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	info = HTRDaemonStatus(port, socket, "")
	if !info.Running || !info.Managed {
		t.Fatalf("healthy marker must report running: %+v", info)
	}
	if info.Binary != "/opt/htrcli" {
		t.Fatalf("binary = %q, want /opt/htrcli", info.Binary)
	}
}

func TestStopHTRServe_NoMarkerIsNoop(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	st, err := StopHTRServe(nil, freePort(t), log.Default())
	if err != nil {
		t.Fatalf("no-op stop → %v", err)
	}
	if st.Running {
		t.Fatalf("no marker must report not running: %+v", st)
	}
}

func TestStopHTRServe_RemovesStaleMarker(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	port := freePort(t)
	// PID 999999 is not alive; the marker is stale and must be cleaned up.
	if err := htrWriteOwner("stale", port, 999999, "stale-socket", os.Args[0], time.Now(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	st, err := StopHTRServe(nil, port, log.Default())
	if err != nil {
		t.Fatalf("stale stop → %v", err)
	}
	if st.Running {
		t.Fatalf("stale marker must report not running: %+v", st)
	}
	if _, err := readHTROwner(); err == nil {
		t.Fatal("stale owner marker must be removed")
	}
}

func TestStopHTRServe_RefusesUnverified(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	port := freePort(t)
	// Our own PID is alive, but neither the executable match nor a managed
	// health probe can attribute it to ocode, so the stop must refuse.
	if err := htrWriteOwner("unverified", port, os.Getpid(), "unverified-socket", filepath.Join(t.TempDir(), "not-a-real-binary"), time.Now(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	if _, err := StopHTRServe(nil, port, log.Default()); err == nil {
		t.Fatal("unverified daemon must not be stopped")
	}
	if _, err := readHTROwner(); err != nil {
		t.Fatal("a refused stop must keep the owner marker")
	}
}

func TestStopHTRServe_KillsVerifiedDaemon(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX sleep helper process")
	}
	t.Setenv("HOME", t.TempDir())
	identity := "stop-managed"
	socket := "stop-socket"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			serveHTRHealth(w, r, identity, socket)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(strings.Split(u.Host, ":")[1])

	helper := exec.Command("sleep", "30")
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = helper.Process.Kill() }()

	// The executable does not match the helper's comm, so verification comes
	// from the managed health probe.
	if err := htrWriteOwner(identity, port, helper.Process.Pid, socket, os.Args[0], time.Now(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	sup := newTestSupervisor(t)
	if _, err := StopHTRServe(sup, port, log.Default()); err != nil {
		t.Fatalf("stop verified daemon → %v", err)
	}
	if _, err := readHTROwner(); err == nil {
		t.Fatal("owner marker must be removed after stop")
	}
	// Wait reaps the killed child; a kill surfaces as a non-nil error.
	done := make(chan error, 1)
	go func() { done <- helper.Wait() }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("helper exited cleanly, expected it to be killed")
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("helper pid %d still alive after stop", helper.Process.Pid)
	}
}

func TestListHTRTabs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	identity := "tabs-managed"
	socket := "tabs-socket"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+identity {
			w.WriteHeader(401)
			_, _ = fmt.Fprint(w, `{"ok":false,"error":"unauthorized"}`)
			return
		}
		switch r.URL.Path {
		case "/api/health":
			serveHTRHealth(w, r, identity, socket)
		case "/api/tabs":
			w.WriteHeader(200)
			_, _ = fmt.Fprint(w, `{"ok":true,"data":[{"id":7,"url":"https://example.com","title":"Example","active":true,"browser":"chrome"}]}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(strings.Split(u.Host, ":")[1])

	// No marker: a standalone/absent daemon is never queried.
	if _, err := ListHTRTabs(port, ""); err == nil {
		t.Fatal("listing without an owner marker must error")
	}
	if err := htrWriteOwner(identity, port, os.Getpid(), socket, "/opt/htrcli", time.Now(), os.Getpid()); err != nil {
		t.Fatal(err)
	}
	tabs, err := ListHTRTabs(port, "")
	if err != nil {
		t.Fatalf("list tabs → %v", err)
	}
	if len(tabs) != 1 {
		t.Fatalf("tabs = %+v, want 1", tabs)
	}
	if tabs[0].ID != 7 || tabs[0].URL != "https://example.com" || !tabs[0].Active || tabs[0].Browser != "chrome" {
		t.Fatalf("tab = %+v", tabs[0])
	}
}
