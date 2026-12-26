package mobile

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

// Device states reported by `adb devices -l`.
const (
	DeviceStateDevice        = "device"
	DeviceStateUnauthorized  = "unauthorized"
	DeviceStateOffline       = "offline"
	DeviceStateNoPermissions = "no permissions"
)

const (
	adbInstallHint = "install Android platform-tools (adb) and add it to PATH, or set ANDROID_HOME/ANDROID_SDK_ROOT to an Android SDK"

	adbDefaultTimeout = 10 * time.Second
	adbPairTimeout    = 20 * time.Second
	adbConnectTimeout = 15 * time.Second
	adbPushTimeout    = 60 * time.Second

	maxServerOutputBytes = 64 * 1024
)

// Sentinel errors returned by the adb wrapper and session manager. Callers
// surface them as explicit UI states instead of parsing message text.
var (
	ErrADBNotFound = errors.New("mobile: adb executable not found")

	ErrADBCommand = errors.New("mobile: adb command failed")

	ErrDeviceNotFound      = errors.New("mobile: device not found")
	ErrDeviceUnauthorized  = errors.New("mobile: device is unauthorized; accept the USB debugging prompt on the phone")
	ErrDeviceOffline       = errors.New("mobile: device is offline")
	ErrDeviceNoPermissions = errors.New("mobile: device has no permissions; fix udev permissions or reconnect the device")
	ErrDeviceUnavailable   = errors.New("mobile: device is not ready")

	ErrServerStart = errors.New("mobile: failed to start the scrcpy server on the device")
)

// Device is one entry parsed from `adb devices -l`.
type Device struct {
	Serial      string
	State       string
	Product     string
	Model       string
	Device      string
	TransportID string
	USB         bool
}

// ADB wraps the platform adb binary. Every command runs through
// exec.CommandContext with a timeout and captured stdout/stderr; the terminal
// is never inherited. It never calls `adb kill-server` or `adb tcpip`.
type ADB struct {
	// Binary optionally pins the adb executable path. Empty resolves through
	// LocateADB (PATH, ANDROID_HOME/ANDROID_SDK_ROOT, default SDK dirs).
	Binary string
}

// NewADB returns an ADB wrapper that resolves the adb binary on demand.
func NewADB() *ADB { return &ADB{} }

// NewADBWithBinary returns an ADB wrapper pinned to binary (used by tests and
// callers with a known platform-tools location).
func NewADBWithBinary(binary string) *ADB { return &ADB{Binary: binary} }

// LocateADB resolves the adb executable from PATH, then ANDROID_HOME and
// ANDROID_SDK_ROOT platform-tools, then the default SDK directories for the
// current platform.
func LocateADB() (string, error) {
	home, _ := os.UserHomeDir()
	return locateADB(exec.LookPath, os.Getenv, home, runtime.GOOS, isExecutableFile)
}

func locateADB(
	lookPath func(string) (string, error),
	getenv func(string) string,
	homeDir string,
	goos string,
	executable func(string) bool,
) (string, error) {
	binaryName := "adb"
	if goos == "windows" {
		binaryName = "adb.exe"
	}
	if path, err := lookPath(binaryName); err == nil && path != "" && executable(path) {
		return path, nil
	}

	var candidates []string
	for _, envName := range []string{"ANDROID_HOME", "ANDROID_SDK_ROOT"} {
		if sdk := strings.TrimSpace(getenv(envName)); sdk != "" {
			candidates = append(candidates, filepath.Join(sdk, "platform-tools", binaryName))
		}
	}
	switch goos {
	case "windows":
		if local := strings.TrimSpace(getenv("LOCALAPPDATA")); local != "" {
			candidates = append(candidates, filepath.Join(local, "Android", "Sdk", "platform-tools", binaryName))
		}
		if homeDir != "" {
			candidates = append(candidates, filepath.Join(homeDir, "AppData", "Local", "Android", "Sdk", "platform-tools", binaryName))
		}
	case "darwin":
		if homeDir != "" {
			candidates = append(candidates, filepath.Join(homeDir, "Library", "Android", "sdk", "platform-tools", binaryName))
		}
	default:
		if homeDir != "" {
			candidates = append(candidates, filepath.Join(homeDir, "Android", "Sdk", "platform-tools", binaryName))
		}
	}
	for _, candidate := range candidates {
		if executable(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrADBNotFound, adbInstallHint)
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0o111 != 0
}

func (a *ADB) binary() (string, error) {
	if a != nil && a.Binary != "" {
		if !isExecutableFile(a.Binary) {
			return "", fmt.Errorf("%w at %s: %s", ErrADBNotFound, a.Binary, adbInstallHint)
		}
		return a.Binary, nil
	}
	return LocateADB()
}

// runFull runs adb with args and returns trimmed stdout and stderr separately.
// stdout/stderr are always captured, never inherited from the terminal.
func (a *ADB) runFull(ctx context.Context, timeout time.Duration, args ...string) (string, string, error) {
	binary, err := a.binary()
	if err != nil {
		return "", "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	out := strings.TrimSpace(stdout.String())
	errOut := strings.TrimSpace(stderr.String())
	if err != nil {
		detail := combineOutput(out, errOut)
		if errors.Is(runCtx.Err(), context.DeadlineExceeded) && ctx.Err() == nil {
			if detail != "" {
				return out, errOut, fmt.Errorf("%w: timed out after %s: %s", ErrADBCommand, timeout, detail)
			}
			return out, errOut, fmt.Errorf("%w: timed out after %s", ErrADBCommand, timeout)
		}
		if detail != "" {
			return out, errOut, fmt.Errorf("%w: %v: %s", ErrADBCommand, err, detail)
		}
		return out, errOut, fmt.Errorf("%w: %v", ErrADBCommand, err)
	}
	return out, errOut, nil
}

func combineOutput(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			kept = append(kept, trimmed)
		}
	}
	return strings.Join(kept, "\n")
}

func validateHostPort(hostPort string) error {
	if hostPort == "" || strings.TrimSpace(hostPort) != hostPort || strings.ContainsAny(hostPort, " \t\r\n") {
		return fmt.Errorf("invalid host:port %q", hostPort)
	}
	host, port, err := net.SplitHostPort(hostPort)
	if err != nil {
		return fmt.Errorf("invalid host:port %q: %w", hostPort, err)
	}
	if host == "" {
		return fmt.Errorf("invalid host:port %q: empty host", hostPort)
	}
	num, err := strconv.Atoi(port)
	if err != nil || num < 1 || num > 65535 {
		return fmt.Errorf("invalid host:port %q: bad port", hostPort)
	}
	return nil
}

func validatePairCode(code string) error {
	if code == "" {
		return errors.New("invalid pairing code: empty")
	}
	for _, r := range code {
		if r < '0' || r > '9' {
			return errors.New("invalid pairing code: only digits are allowed")
		}
	}
	return nil
}

func validateSerial(serial string) error {
	if serial == "" || strings.TrimSpace(serial) != serial || strings.ContainsAny(serial, " \t\r\n") {
		return fmt.Errorf("invalid device serial %q", serial)
	}
	for _, r := range serial {
		if !isADBTokenRune(r) {
			return fmt.Errorf("invalid device serial %q", serial)
		}
	}
	if strings.HasPrefix(serial, "-") {
		return fmt.Errorf("invalid device serial %q", serial)
	}
	return nil
}

func isADBTokenRune(r rune) bool {
	switch {
	case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		return true
	case r == '.', r == '_', r == '-', r == ':', r == '[', r == ']':
		return true
	default:
		return false
	}
}

func validateADBToken(name, value string) error {
	if value == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("invalid %s %q", name, value)
	}
	if strings.HasPrefix(value, "-") {
		return fmt.Errorf("invalid %s %q", name, value)
	}
	for _, r := range value {
		if !isADBTokenRune(r) {
			return fmt.Errorf("invalid %s %q", name, value)
		}
	}
	return nil
}

func validateDevicePath(path string) error {
	if !strings.HasPrefix(path, "/data/local/tmp/") {
		return fmt.Errorf("invalid device path %q: must be under /data/local/tmp/", path)
	}
	if strings.Contains(path, "..") {
		return fmt.Errorf("invalid device path %q: parent traversal is not allowed", path)
	}
	rest := strings.TrimPrefix(path, "/data/local/tmp/")
	if rest == "" {
		return fmt.Errorf("invalid device path %q: empty file name", path)
	}
	for _, r := range path {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '/', r == '.', r == '_', r == '-':
		default:
			return fmt.Errorf("invalid device path %q", path)
		}
	}
	return nil
}

// ParseDevices parses `adb devices -l` output. Lines are returned sorted by
// serial for deterministic UI output. Malformed/header lines are ignored.
func ParseDevices(output string) []Device {
	var devices []Device
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "List of devices attached") ||
			strings.HasPrefix(line, "*") || strings.HasPrefix(line, "adb server") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		serial := fields[0]
		state := fields[1]
		if state == "no" && len(fields) >= 3 && fields[2] == "permissions" {
			state = DeviceStateNoPermissions
		}
		device := Device{Serial: serial, State: state}
		for _, token := range fields[2:] {
			if token == "no" || token == "permissions" {
				continue
			}
			if strings.HasPrefix(token, "usb:") {
				device.USB = true
				continue
			}
			key, value, ok := strings.Cut(token, ":")
			if !ok {
				continue
			}
			switch key {
			case "product":
				device.Product = value
			case "model":
				device.Model = value
			case "device":
				device.Device = value
			case "transport_id":
				device.TransportID = value
			case "usb":
				device.USB = true
			}
		}
		devices = append(devices, device)
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Serial < devices[j].Serial })
	return devices
}

// ListDevices runs `adb devices -l` and parses the attached devices.
func (a *ADB) ListDevices(ctx context.Context) ([]Device, error) {
	out, _, err := a.runFull(ctx, adbDefaultTimeout, "devices", "-l")
	if err != nil {
		return nil, fmt.Errorf("mobile: list adb devices: %w", err)
	}
	return ParseDevices(out), nil
}

// Pair pairs with an Android 11+ wireless-debugging host (adb pair).
func (a *ADB) Pair(ctx context.Context, hostPort, code string) (string, error) {
	if err := validateHostPort(hostPort); err != nil {
		return "", fmt.Errorf("mobile: adb pair: %w", err)
	}
	if err := validatePairCode(code); err != nil {
		return "", fmt.Errorf("mobile: adb pair: %w", err)
	}
	out, errOut, err := a.runFull(ctx, adbPairTimeout, "pair", hostPort, code)
	combined := combineOutput(out, errOut)
	if err != nil {
		return "", fmt.Errorf("mobile: adb pair %s: %w", hostPort, err)
	}
	if strings.Contains(strings.ToLower(combined), "successfully paired") {
		return combined, nil
	}
	if combined == "" {
		return "", fmt.Errorf("mobile: adb pair %s failed: empty response", hostPort)
	}
	return "", fmt.Errorf("mobile: adb pair %s failed: %s", hostPort, combined)
}

// Connect connects to an Android 11+ wireless-debugging host (adb connect).
func (a *ADB) Connect(ctx context.Context, hostPort string) (string, error) {
	if err := validateHostPort(hostPort); err != nil {
		return "", fmt.Errorf("mobile: adb connect: %w", err)
	}
	out, errOut, err := a.runFull(ctx, adbConnectTimeout, "connect", hostPort)
	combined := combineOutput(out, errOut)
	if err != nil {
		return "", fmt.Errorf("mobile: adb connect %s: %w", hostPort, err)
	}
	lower := strings.ToLower(combined)
	if strings.Contains(lower, "connected to") &&
		!strings.Contains(lower, "failed") &&
		!strings.Contains(lower, "cannot") &&
		!strings.Contains(lower, "unable") &&
		!strings.Contains(lower, "refused") {
		return combined, nil
	}
	if combined == "" {
		return "", fmt.Errorf("mobile: adb connect %s failed: empty response", hostPort)
	}
	return "", fmt.Errorf("mobile: adb connect %s failed: %s", hostPort, combined)
}

// Disconnect disconnects one host:port from adb. It always names the target
// (never the bare `adb disconnect` that clears every wireless device).
func (a *ADB) Disconnect(ctx context.Context, hostPort string) (string, error) {
	if err := validateHostPort(hostPort); err != nil {
		return "", fmt.Errorf("mobile: adb disconnect: %w", err)
	}
	out, errOut, err := a.runFull(ctx, adbConnectTimeout, "disconnect", hostPort)
	combined := combineOutput(out, errOut)
	if err != nil {
		return "", fmt.Errorf("mobile: adb disconnect %s: %w", hostPort, err)
	}
	lower := strings.ToLower(combined)
	if strings.HasPrefix(lower, "disconnected") {
		return combined, nil
	}
	if combined == "" {
		return "", fmt.Errorf("mobile: adb disconnect %s failed: empty response", hostPort)
	}
	return "", fmt.Errorf("mobile: adb disconnect %s failed: %s", hostPort, combined)
}

// ReverseAdd adds one `adb reverse` tunnel for serial.
func (a *ADB) ReverseAdd(ctx context.Context, serial, remote, local string) (string, error) {
	if err := validateSerial(serial); err != nil {
		return "", fmt.Errorf("mobile: adb reverse: %w", err)
	}
	if err := validateADBToken("reverse remote", remote); err != nil {
		return "", fmt.Errorf("mobile: adb reverse: %w", err)
	}
	if err := validateADBToken("reverse local", local); err != nil {
		return "", fmt.Errorf("mobile: adb reverse: %w", err)
	}
	out, errOut, err := a.runFull(ctx, adbDefaultTimeout, "-s", serial, "reverse", remote, local)
	if err != nil {
		return "", fmt.Errorf("mobile: adb reverse %s %s on %s: %w", remote, local, serial, err)
	}
	return combineOutput(out, errOut), nil
}

// ReverseRemove removes exactly the named reverse tunnel for serial.
func (a *ADB) ReverseRemove(ctx context.Context, serial, remote string) (string, error) {
	if err := validateSerial(serial); err != nil {
		return "", fmt.Errorf("mobile: adb reverse --remove: %w", err)
	}
	if err := validateADBToken("reverse remote", remote); err != nil {
		return "", fmt.Errorf("mobile: adb reverse --remove: %w", err)
	}
	out, errOut, err := a.runFull(ctx, adbDefaultTimeout, "-s", serial, "reverse", "--remove", remote)
	if err != nil {
		return "", fmt.Errorf("mobile: adb reverse --remove %s on %s: %w", remote, serial, err)
	}
	return combineOutput(out, errOut), nil
}

// Push copies localPath to remotePath on the device.
func (a *ADB) Push(ctx context.Context, serial, localPath, remotePath string) error {
	if err := validateSerial(serial); err != nil {
		return fmt.Errorf("mobile: adb push: %w", err)
	}
	if err := validateDevicePath(remotePath); err != nil {
		return fmt.Errorf("mobile: adb push: %w", err)
	}
	info, err := os.Stat(localPath)
	if err != nil {
		return fmt.Errorf("mobile: adb push local file %s: %w", localPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("mobile: adb push local path %s is a directory", localPath)
	}
	_, _, err = a.runFull(ctx, adbPushTimeout, "-s", serial, "push", localPath, remotePath)
	if err != nil {
		return fmt.Errorf("mobile: adb push %s -> %s: %w", localPath, remotePath, err)
	}
	return nil
}

// RemoveFile removes one validated remote file from the device.
func (a *ADB) RemoveFile(ctx context.Context, serial, remotePath string) error {
	if err := validateSerial(serial); err != nil {
		return fmt.Errorf("mobile: adb remove file: %w", err)
	}
	if err := validateDevicePath(remotePath); err != nil {
		return fmt.Errorf("mobile: adb remove file: %w", err)
	}
	_, _, err := a.runFull(ctx, adbDefaultTimeout, "-s", serial, "shell", "rm", "-f", remotePath)
	if err != nil {
		return fmt.Errorf("mobile: adb remove file %s on %s: %w", remotePath, serial, err)
	}
	return nil
}

// GenerateScid returns a random non-zero 31-bit scid formatted as 8 lowercase
// hex digits.
func GenerateScid() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("mobile: generate scid: %w", err)
	}
	value := binary.BigEndian.Uint32(b[:]) & 0x7fffffff
	if value == 0 {
		value = 1
	}
	return fmt.Sprintf("%08x", value), nil
}

func validateScid(scid string) error {
	if len(scid) != 8 {
		return fmt.Errorf("invalid scid %q: want 8 lowercase hex digits", scid)
	}
	for _, r := range scid {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return fmt.Errorf("invalid scid %q: want 8 lowercase hex digits", scid)
		}
	}
	return nil
}

// BuildServerArgs builds the exact adb argv that starts the scrcpy v5.2 server
// on the device:
//
//	-s <serial> shell CLASSPATH=<deviceJar> app_process / com.genymobile.scrcpy.Server 5.2 scid=<scid> log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264
//
// Audio is requested as raw PCM. With the reverse tunnel the device connects its
// sockets in the order video, audio, control (develop.md, "Connection") and the
// host accepts them in that order. Audio being disabled is reported on the audio
// socket through the sentinels in protocol.go. For the opus/aac/flac encoder
// path, upstream sends sentinel 1 with the comment "to make scrcpy exit"; the
// raw recorder path was not verified, so a device-side audio error may still
// end the server. The session then treats that as an ordinary server exit.
func BuildServerArgs(serial, deviceJar, scidHex string) ([]string, error) {
	if err := validateSerial(serial); err != nil {
		return nil, fmt.Errorf("mobile: server args: %w", err)
	}
	if err := validateDevicePath(deviceJar); err != nil {
		return nil, fmt.Errorf("mobile: server args: %w", err)
	}
	if err := validateScid(scidHex); err != nil {
		return nil, fmt.Errorf("mobile: server args: %w", err)
	}
	command := fmt.Sprintf(
		"CLASSPATH=%s app_process / com.genymobile.scrcpy.Server %s scid=%s log_level=info video=true audio=true audio_codec=raw control=true video_codec=h264",
		deviceJar, ServerVersion, scidHex,
	)
	return []string{"-s", serial, "shell", command}, nil
}

// ServerProcess is a running on-device scrcpy server launched through an adb
// shell client. Its stdout/stderr are captured into a bounded buffer (never
// inherited from the terminal).
type ServerProcess struct {
	cmd  *exec.Cmd
	done <-chan struct{}
	out  *syncBuffer

	errMu sync.Mutex
	err   error
}

type syncBuffer struct {
	mu    sync.Mutex
	buf   []byte
	limit int
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.limit > 0 && len(p) >= b.limit {
		b.buf = append(b.buf[:0], p[len(p)-b.limit:]...)
		return len(p), nil
	}
	b.buf = append(b.buf, p...)
	if b.limit > 0 && len(b.buf) > b.limit {
		trimmed := make([]byte, b.limit)
		copy(trimmed, b.buf[len(b.buf)-b.limit:])
		b.buf = trimmed
	}
	return len(p), nil
}

func (b *syncBuffer) String() string {
	if b == nil {
		return ""
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return string(b.buf)
}

// Done closes when the adb shell client process exits.
func (p *ServerProcess) Done() <-chan struct{} {
	if p == nil || p.done == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return p.done
}

// Err returns the process wait error once it has exited.
func (p *ServerProcess) Err() error {
	if p == nil {
		return nil
	}
	p.errMu.Lock()
	defer p.errMu.Unlock()
	return p.err
}

// Output returns the captured (tail-bounded) server output.
func (p *ServerProcess) Output() string {
	if p == nil {
		return ""
	}
	return p.out.String()
}

// Kill terminates the local adb shell client process. It is idempotent.
func (p *ServerProcess) Kill() error {
	if p == nil {
		return nil
	}
	if p.cmd != nil && p.cmd.Process != nil {
		if err := p.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
	}
	return nil
}

// StartServer launches the on-device scrcpy server. ctx owns the lifetime of
// the local adb shell client process; the caller cancels it during cleanup.
func (a *ADB) StartServer(ctx context.Context, serial, deviceJar, scidHex string) (*ServerProcess, error) {
	args, err := BuildServerArgs(serial, deviceJar, scidHex)
	if err != nil {
		return nil, err
	}
	binary, err := a.binary()
	if err != nil {
		return nil, err
	}
	out := &syncBuffer{limit: maxServerOutputBytes}
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdout = out
	cmd.Stderr = out
	cmd.Stdin = nil
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: adb shell start server: %w", ErrServerStart, err)
	}
	done := make(chan struct{})
	p := &ServerProcess{cmd: cmd, done: done, out: out}
	crashguard.Go(func() {
		waitErr := cmd.Wait()
		p.errMu.Lock()
		p.err = waitErr
		p.errMu.Unlock()
		close(done)
	})
	return p, nil
}

// KillOwnServer kills only this session's on-device scrcpy app_process, matched
// by its exact serial-scoped scid. It never touches adb server processes or
// other scids.
func (a *ADB) KillOwnServer(ctx context.Context, serial, scidHex string) error {
	if err := validateSerial(serial); err != nil {
		return fmt.Errorf("mobile: kill device server: %w", err)
	}
	if err := validateScid(scidHex); err != nil {
		return fmt.Errorf("mobile: kill device server: %w", err)
	}
	out, errOut, err := a.runFull(ctx, adbDefaultTimeout, "-s", serial, "shell", "ps -A -o PID,ARGS")
	if err != nil {
		return fmt.Errorf("mobile: list device processes on %s: %w", serial, err)
	}
	pids := ownServerPIDs(combineOutput(out, errOut), scidHex)
	var errs []error
	for _, pid := range pids {
		if _, _, kerr := a.runFull(ctx, adbDefaultTimeout, "-s", serial, "shell", "kill", strconv.Itoa(pid)); kerr != nil {
			errs = append(errs, fmt.Errorf("mobile: kill device server pid %d on %s: %w", pid, serial, kerr))
		}
	}
	return errors.Join(errs...)
}

func ownServerPIDs(psOutput, scidHex string) []int {
	var pids []int
	for _, raw := range strings.Split(psOutput, "\n") {
		fields := strings.Fields(raw)
		if len(fields) < 3 {
			continue
		}
		pid, err := strconv.Atoi(fields[0])
		if err != nil || pid <= 1 {
			continue
		}
		// Only app_process entries count; ps/grep/shell lines also contain the
		// pattern but must never be killed.
		if !strings.HasPrefix(fields[1], "app_process") {
			continue
		}
		hasServer, hasVersion, hasScid := false, false, false
		for _, token := range fields[2:] {
			switch token {
			case "com.genymobile.scrcpy.Server":
				hasServer = true
			case ServerVersion:
				hasVersion = true
			}
			if token == "scid="+scidHex {
				hasScid = true
			}
		}
		if hasServer && hasVersion && hasScid {
			pids = append(pids, pid)
		}
	}
	sort.Ints(pids)
	return pids
}
