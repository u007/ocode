package mobile

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

var testJarBytes = []byte("fake-scrcpy-server-jar-v5.2")

type fakeConns struct {
	video   net.Conn // device-side video socket
	audio   net.Conn // device-side audio socket (dialled between video and control)
	control net.Conn // device-side control socket
}

type reverseCall struct {
	serial string
	remote string
	local  string
}

type reverseRemoveCall struct {
	serial string
	remote string
}

type pushCall struct {
	serial string
	local  string
	remote string
	body   []byte
}

type removeCall struct {
	serial string
	remote string
}

type killCall struct {
	serial string
	scid   string
}

type startCall struct {
	serial    string
	deviceJar string
	scid      string
}

type fakeOps struct {
	mu               sync.Mutex
	devices          []Device
	listErr          error
	pushErr          error
	reverseAddErr    error
	reverseRemoveErr error
	removeFileErr    error
	startErr         error
	killErr          error
	autoDial         bool
	exitBefore       string
	serverOutput     string
	serverExitErr    error
	calls            []string
	reverseAdds      []reverseCall
	reverseRemoves   []reverseRemoveCall
	pushes           []pushCall
	removes          []removeCall
	kills            []killCall
	starts           []startCall
	pendingPort      int
	connsCh          chan *fakeConns
	// audioMode selects what the fake device writes first on the audio socket:
	// "" or "raw" (raw codec id), "disabled" (0), "error" (1), "opus" (an
	// unsupported codec id), or "none" (nothing, socket left open).
	audioMode string
}

func newFakeOps(serial string) *fakeOps {
	return &fakeOps{
		devices:  []Device{{Serial: serial, State: DeviceStateDevice}},
		autoDial: true,
		connsCh:  make(chan *fakeConns, 4),
	}
}

func newTestManager(serial string) (*Manager, *fakeOps) {
	f := newFakeOps(serial)
	m := NewManager(nil)
	m.ops = f
	m.jar = func() ([]byte, error) { return testJarBytes, nil }
	m.listen = net.Listen
	m.newScid = GenerateScid
	return m, f
}

func (f *fakeOps) recordLocked(call string) {
	f.calls = append(f.calls, call)
}

func (f *fakeOps) ListDevices(ctx context.Context) ([]Device, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recordLocked("ListDevices")
	if f.listErr != nil {
		return nil, f.listErr
	}
	out := make([]Device, len(f.devices))
	copy(out, f.devices)
	return out, nil
}

func (f *fakeOps) Push(ctx context.Context, serial, localPath, remotePath string) error {
	body, readErr := os.ReadFile(localPath)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pushes = append(f.pushes, pushCall{serial: serial, local: localPath, remote: remotePath, body: body})
	f.recordLocked("Push " + serial + " " + remotePath)
	if readErr != nil {
		return fmt.Errorf("read pushed file %s: %w", localPath, readErr)
	}
	if f.pushErr != nil {
		return f.pushErr
	}
	return nil
}

func (f *fakeOps) ReverseAdd(ctx context.Context, serial, remote, local string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reverseAdds = append(f.reverseAdds, reverseCall{serial: serial, remote: remote, local: local})
	f.recordLocked("ReverseAdd " + serial + " " + remote)
	if f.reverseAddErr != nil {
		return "", f.reverseAddErr
	}
	if strings.HasPrefix(local, "tcp:") {
		port, err := strconv.Atoi(strings.TrimPrefix(local, "tcp:"))
		if err != nil {
			return "", fmt.Errorf("bad reverse local %q", local)
		}
		f.pendingPort = port
	}
	return "ok", nil
}

func (f *fakeOps) ReverseRemove(ctx context.Context, serial, remote string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reverseRemoves = append(f.reverseRemoves, reverseRemoveCall{serial: serial, remote: remote})
	f.recordLocked("ReverseRemove " + serial + " " + remote)
	if f.reverseRemoveErr != nil {
		return "", f.reverseRemoveErr
	}
	return "ok", nil
}

func (f *fakeOps) RemoveFile(ctx context.Context, serial, remotePath string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removes = append(f.removes, removeCall{serial: serial, remote: remotePath})
	f.recordLocked("RemoveFile " + serial + " " + remotePath)
	if f.removeFileErr != nil {
		return f.removeFileErr
	}
	return nil
}

func (f *fakeOps) KillOwnServer(ctx context.Context, serial, scid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kills = append(f.kills, killCall{serial: serial, scid: scid})
	f.recordLocked("KillOwnServer " + serial + " " + scid)
	if f.killErr != nil {
		return f.killErr
	}
	return nil
}

func (f *fakeOps) StartServer(ctx context.Context, serial, deviceJar, scid string) (*ServerProcess, error) {
	f.mu.Lock()
	f.starts = append(f.starts, startCall{serial: serial, deviceJar: deviceJar, scid: scid})
	f.recordLocked("StartServer " + serial + " " + scid)
	startErr := f.startErr
	autoDial := f.autoDial
	exitBefore := f.exitBefore
	serverOutput := f.serverOutput
	serverExitErr := f.serverExitErr
	port := f.pendingPort
	f.mu.Unlock()
	if startErr != nil {
		return nil, startErr
	}
	procDone := ctx.Done()
	var exitDone chan struct{}
	if exitBefore != "" {
		exitDone = make(chan struct{})
		procDone = exitDone
	}
	proc := &ServerProcess{done: procDone}
	if serverOutput != "" {
		out := &syncBuffer{limit: maxServerOutputBytes}
		_, _ = out.Write([]byte(serverOutput))
		proc.out = out
	}
	if serverExitErr != nil {
		proc.err = serverExitErr
	}
	if exitBefore == "video" {
		close(exitDone)
		return proc, nil
	}
	if autoDial {
		crashguard.Go(func() {
			addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
			dialer := &net.Dialer{}
			video, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				return
			}
			if exitBefore == "handshake" {
				audio, dialErr := dialer.DialContext(ctx, "tcp", addr)
				if dialErr != nil {
					_ = video.Close()
					return
				}
				control, dialErr := dialer.DialContext(ctx, "tcp", addr)
				if dialErr != nil {
					_ = video.Close()
					return
				}
				time.Sleep(100 * time.Millisecond)
				defer func() { _ = audio.Close() }()
				close(exitDone)
				<-ctx.Done()
				_ = video.Close()
				_ = control.Close()
				return
			}
			if err := writeHandshakeAndSession(video); err != nil {
				_ = video.Close()
				return
			}
			// Device order is video, audio, control (develop.md "Connection").
			audio, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				_ = video.Close()
				return
			}
			if err := writeAudioHandshake(audio, f.audioHandshakeMode()); err != nil {
				_ = video.Close()
				_ = audio.Close()
				return
			}
			if exitBefore == "control" {
				defer func() { _ = audio.Close() }()
				close(exitDone)
				<-ctx.Done()
				_ = video.Close()
				return
			}
			control, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				_ = video.Close()
				return
			}
			select {
			case f.connsCh <- &fakeConns{video: video, audio: audio, control: control}:
			case <-ctx.Done():
				_ = video.Close()
				_ = control.Close()
			}
		})
	}
	return proc, nil
}

func (f *fakeOps) audioHandshakeMode() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.audioMode
}

func (f *fakeOps) setAudioMode(mode string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.audioMode = mode
}

func (f *fakeOps) setAutoDial(enabled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.autoDial = enabled
}

func (f *fakeOps) setDevices(devices ...Device) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.devices = devices
}

func (f *fakeOps) callsSnapshot() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.calls))
	copy(out, f.calls)
	return out
}

func (f *fakeOps) reverseAddsSnapshot() []reverseCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]reverseCall(nil), f.reverseAdds...)
}

func (f *fakeOps) reverseRemovesSnapshot() []reverseRemoveCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]reverseRemoveCall(nil), f.reverseRemoves...)
}

func (f *fakeOps) pushesSnapshot() []pushCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]pushCall(nil), f.pushes...)
}

func (f *fakeOps) removesSnapshot() []removeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]removeCall(nil), f.removes...)
}

func (f *fakeOps) killsSnapshot() []killCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]killCall(nil), f.kills...)
}

func (f *fakeOps) startsSnapshot() []startCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]startCall(nil), f.starts...)
}

func writeHandshakeAndSession(w io.Writer) error {
	var name [DeviceNameFieldLength]byte
	copy(name[:], "Pixel Test Phone")
	if _, err := w.Write(name[:]); err != nil {
		return err
	}
	var codec [4]byte
	binary.BigEndian.PutUint32(codec[:], CodecIDH264)
	if _, err := w.Write(codec[:]); err != nil {
		return err
	}
	return writeSessionPacket(w, 1080, 2400)
}

// writeAudioHandshake writes the first u32 the device sends on the audio socket
// for one of the fake modes documented on fakeOps.audioMode.
func writeAudioHandshake(w io.Writer, mode string) error {
	var field [4]byte
	switch mode {
	case "", "raw":
		binary.BigEndian.PutUint32(field[:], CodecIDRaw)
	case "disabled":
		binary.BigEndian.PutUint32(field[:], AudioCodecDisabled)
	case "error":
		binary.BigEndian.PutUint32(field[:], AudioCodecConfigError)
	case "opus":
		binary.BigEndian.PutUint32(field[:], CodecIDOpus)
	case "none":
		return nil
	default:
		return fmt.Errorf("unknown fake audio mode %q", mode)
	}
	_, err := w.Write(field[:])
	return err
}

func writeSessionPacket(w io.Writer, width, height uint32) error {
	var hdr [PacketHeaderSize]byte
	binary.BigEndian.PutUint32(hdr[0:4], SessionFlag)
	binary.BigEndian.PutUint32(hdr[4:8], width)
	binary.BigEndian.PutUint32(hdr[8:12], height)
	_, err := w.Write(hdr[:])
	return err
}

func writeMediaPacketTo(w io.Writer, pts uint64, config, keyFrame bool, payload []byte) error {
	var hdr [PacketHeaderSize]byte
	flags := pts & PacketPTSMask
	if config {
		flags |= PacketFlagConfig
	}
	if keyFrame {
		flags |= PacketFlagKeyFrame
	}
	binary.BigEndian.PutUint64(hdr[0:8], flags)
	binary.BigEndian.PutUint32(hdr[8:12], uint32(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func writeMediaPacket(t *testing.T, conn net.Conn, config, keyFrame bool, payload []byte) {
	t.Helper()
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set video write deadline: %v", err)
	}
	if err := writeMediaPacketTo(conn, 1, config, keyFrame, payload); err != nil {
		t.Fatalf("write media packet: %v", err)
	}
}

func waitForConns(t *testing.T, f *fakeOps) *fakeConns {
	t.Helper()
	select {
	case conns := <-f.connsCh:
		return conns
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for fake device sockets")
		return nil
	}
}

func startTestSession(t *testing.T, serial string) (*Manager, *fakeOps, *Session, *fakeConns) {
	t.Helper()
	m, f := newTestManager(serial)
	s, err := m.Start(context.Background(), serial, StartOptions{})
	if err != nil {
		t.Fatalf("Start(%s): %v", serial, err)
	}
	conns := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s.Stop()
		_ = conns.video.Close()
		_ = conns.control.Close()
	})
	return m, f, s, conns
}

func readControlMessageRaw(conn net.Conn) ([]byte, error) {
	var typ [1]byte
	if _, err := io.ReadFull(conn, typ[:]); err != nil {
		return nil, err
	}
	var fixed int
	switch typ[0] {
	case ControlTypeResetVideo, ControlTypeRotateDevice, ControlTypeExpandNotificationPanel,
		ControlTypeExpandSettingsPanel, ControlTypeCollapsePanels:
		return []byte{typ[0]}, nil
	case ControlTypeBackOrScreenOn, ControlTypeSetDisplayPower, ControlTypeGetClipboard:
		fixed = 1
	case ControlTypeInjectKeycode:
		fixed = 13
	case ControlTypeInjectTouch:
		fixed = 31
	case ControlTypeInjectScroll:
		fixed = 20
	case ControlTypeInjectText:
		var lenBuf [4]byte
		if _, err := io.ReadFull(conn, lenBuf[:]); err != nil {
			return nil, err
		}
		size := binary.BigEndian.Uint32(lenBuf[:])
		payload := make([]byte, size)
		if _, err := io.ReadFull(conn, payload); err != nil {
			return nil, err
		}
		msg := make([]byte, 0, 5+len(payload))
		msg = append(msg, typ[0])
		msg = append(msg, lenBuf[:]...)
		msg = append(msg, payload...)
		return msg, nil
	default:
		return nil, fmt.Errorf("unexpected control message type %d", typ[0])
	}
	rest := make([]byte, fixed)
	if _, err := io.ReadFull(conn, rest); err != nil {
		return nil, err
	}
	return append([]byte{typ[0]}, rest...), nil
}

func readControlMessage(t *testing.T, conn net.Conn) []byte {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatalf("set control read deadline: %v", err)
	}
	msg, err := readControlMessageRaw(conn)
	if err != nil {
		t.Fatalf("read control message: %v", err)
	}
	return msg
}

func expectControlType(t *testing.T, conn net.Conn, want byte) []byte {
	t.Helper()
	msg := readControlMessage(t, conn)
	if len(msg) == 0 || msg[0] != want {
		t.Fatalf("control message = %v, want type %d", msg, want)
	}
	return msg
}

func isClosedConnErr(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "use of closed network connection") ||
		strings.Contains(msg, "connection reset by peer") ||
		strings.Contains(msg, "broken pipe")
}

func readRemainingControlMessages(t *testing.T, conn net.Conn) [][]byte {
	t.Helper()
	var messages [][]byte
	for {
		if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
			t.Fatalf("set control read deadline: %v", err)
		}
		msg, err := readControlMessageRaw(conn)
		if err != nil {
			if isClosedConnErr(err) {
				return messages
			}
			t.Fatalf("read remaining control messages after %d: %v", len(messages), err)
		}
		messages = append(messages, msg)
	}
}

func touchMessages(messages [][]byte) [][]byte {
	var touches [][]byte
	for _, msg := range messages {
		if len(msg) > 0 && msg[0] == ControlTypeInjectTouch {
			touches = append(touches, msg)
		}
	}
	return touches
}

type decodedTouch struct {
	action   byte
	id       int64
	x, y     int32
	width    uint16
	height   uint16
	pressure uint16
}

func decodeTouch(t *testing.T, msg []byte) decodedTouch {
	t.Helper()
	if len(msg) != 32 || msg[0] != ControlTypeInjectTouch {
		t.Fatalf("not a touch message: %v", msg)
	}
	return decodedTouch{
		action:   msg[1],
		id:       int64(binary.BigEndian.Uint64(msg[2:10])),
		x:        int32(binary.BigEndian.Uint32(msg[10:14])),
		y:        int32(binary.BigEndian.Uint32(msg[14:18])),
		width:    binary.BigEndian.Uint16(msg[18:20]),
		height:   binary.BigEndian.Uint16(msg[20:22]),
		pressure: binary.BigEndian.Uint16(msg[22:24]),
	}
}

func waitForCondition(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func readPacketWithTimeout(t *testing.T, ch <-chan Packet) Packet {
	t.Helper()
	select {
	case pkt, ok := <-ch:
		if !ok {
			t.Fatal("subscription channel closed")
		}
		return pkt
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for subscription packet")
		return Packet{}
	}
}

func expectSubscriptionClosed(t *testing.T, ch <-chan Packet) {
	t.Helper()
	select {
	case pkt, ok := <-ch:
		if ok {
			t.Fatalf("expected closed subscription, got packet %+v", pkt)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("subscription channel did not close")
	}
}

func indexOfCall(t *testing.T, calls []string, prefix string) int {
	t.Helper()
	index := -1
	for i, call := range calls {
		if strings.HasPrefix(call, prefix) {
			if index >= 0 {
				t.Fatalf("call prefix %q appeared more than once: %v", prefix, calls)
			}
			index = i
		}
	}
	if index < 0 {
		t.Fatalf("call prefix %q not found in %v", prefix, calls)
	}
	return index
}

func TestManagerLifecycleStartStopArgsAndCleanup(t *testing.T) {
	m, f, s, conns := startTestSession(t, "SER-LIFE")
	_ = conns

	if s.State() != SessionStateStreaming {
		t.Fatalf("state = %q, want streaming", s.State())
	}
	if m.Get("SER-LIFE") != s {
		t.Fatal("manager does not expose the active session")
	}
	if list := m.List(); len(list) != 1 || list[0] != s {
		t.Fatalf("manager List = %v", list)
	}
	hs := s.Handshake()
	if hs.DeviceName != "Pixel Test Phone" || hs.CodecID != CodecIDH264 {
		t.Fatalf("handshake = %+v", hs)
	}
	info, ok := s.SessionInfo()
	if !ok || info.Width != 1080 || info.Height != 2400 {
		t.Fatalf("session info = %+v, ok=%v", info, ok)
	}

	scid := s.Scid()
	if err := validateScid(scid); err != nil {
		t.Fatalf("session scid %q: %v", scid, err)
	}
	value, err := strconv.ParseUint(scid, 16, 32)
	if err != nil || value == 0 || value > 0x7fffffff {
		t.Fatalf("scid %q is not a non-zero 31-bit value", scid)
	}
	deviceJar := "/data/local/tmp/scrcpy-server-mobile-" + scid + ".jar"
	remoteSpec := "localabstract:scrcpy_" + scid

	starts := f.startsSnapshot()
	if len(starts) != 1 || starts[0].serial != "SER-LIFE" || starts[0].deviceJar != deviceJar || starts[0].scid != scid {
		t.Fatalf("StartServer calls = %+v", starts)
	}
	pushes := f.pushesSnapshot()
	if len(pushes) != 1 || pushes[0].serial != "SER-LIFE" || pushes[0].remote != deviceJar {
		t.Fatalf("Push calls = %+v", pushes)
	}
	if string(pushes[0].body) != string(testJarBytes) {
		t.Fatalf("pushed jar bytes = %q, want %q", pushes[0].body, testJarBytes)
	}
	if _, err := os.Stat(pushes[0].local); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("host temp jar %s still exists after push (stat err=%v)", pushes[0].local, err)
	}
	reverseAdds := f.reverseAddsSnapshot()
	if len(reverseAdds) != 1 || reverseAdds[0].serial != "SER-LIFE" || reverseAdds[0].remote != remoteSpec ||
		!strings.HasPrefix(reverseAdds[0].local, "tcp:") {
		t.Fatalf("ReverseAdd calls = %+v", reverseAdds)
	}
	reverseRemoves := f.reverseRemovesSnapshot()
	if len(reverseRemoves) != 1 || reverseRemoves[0].serial != "SER-LIFE" || reverseRemoves[0].remote != remoteSpec {
		t.Fatalf("ReverseRemove after accept = %+v, want only %s", reverseRemoves, remoteSpec)
	}

	calls := f.callsSnapshot()
	listIdx := indexOfCall(t, calls, "ListDevices")
	pushIdx := indexOfCall(t, calls, "Push ")
	addIdx := indexOfCall(t, calls, "ReverseAdd ")
	startIdx := indexOfCall(t, calls, "StartServer ")
	removeReverseIdx := indexOfCall(t, calls, "ReverseRemove ")
	if !(listIdx < pushIdx && pushIdx < addIdx && addIdx < startIdx && startIdx < removeReverseIdx) {
		t.Fatalf("start ordering wrong: %v", calls)
	}

	if err := s.Stop(); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if s.State() != SessionStateStopped {
		t.Fatalf("state after Stop = %q", s.State())
	}
	if s.Err() != nil {
		t.Fatalf("Err after clean Stop = %v", s.Err())
	}
	select {
	case <-s.Done():
	default:
		t.Fatal("Done not closed after Stop")
	}
	if m.Get("SER-LIFE") != nil {
		t.Fatal("session still registered after Stop")
	}

	kills := f.killsSnapshot()
	if len(kills) != 1 || kills[0].serial != "SER-LIFE" || kills[0].scid != scid {
		t.Fatalf("cleanup kills = %+v, want own scid %s", kills, scid)
	}
	removes := f.removesSnapshot()
	if len(removes) != 1 || removes[0].serial != "SER-LIFE" || removes[0].remote != deviceJar {
		t.Fatalf("cleanup removes = %+v, want %s", removes, deviceJar)
	}
	if got := f.reverseRemovesSnapshot(); len(got) != 1 {
		t.Fatalf("cleanup removed reverse again after accept: %+v", got)
	}
	callsAfterStop := f.callsSnapshot()
	killIdx := indexOfCall(t, callsAfterStop, "KillOwnServer ")
	fileRemoveIdx := indexOfCall(t, callsAfterStop, "RemoveFile ")
	if !(killIdx < fileRemoveIdx) {
		t.Fatalf("cleanup ordering wrong: %v", callsAfterStop)
	}
	for _, call := range callsAfterStop {
		if strings.Contains(call, "kill-server") {
			t.Fatalf("forbidden adb kill-server call: %q", call)
		}
	}

	// Starting the same serial again works after cleanup.
	s2, err := m.Start(context.Background(), "SER-LIFE", StartOptions{})
	if err != nil {
		t.Fatalf("restart after Stop: %v", err)
	}
	conns2 := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s2.Stop()
		_ = conns2.video.Close()
		_ = conns2.control.Close()
	})
	if s2.State() != SessionStateStreaming {
		t.Fatalf("second session state = %q", s2.State())
	}
}

func TestManagerViewerDropAndStopReleasePointers(t *testing.T) {
	for _, tc := range []string{"viewer-drop", "stop"} {
		t.Run(tc, func(t *testing.T) {
			m, f, s, conns := startTestSession(t, "SER-TOUCH")
			sub, err := s.Subscribe()
			if err != nil {
				t.Fatalf("Subscribe: %v", err)
			}
			expectControlType(t, conns.control, ControlTypeResetVideo)

			if err := s.SendTouch(TouchActionDown, 10, 100, 200, 1080, 2400, 1.0, 0, 0); err != nil {
				t.Fatalf("touch down 10: %v", err)
			}
			if err := s.SendTouch(TouchActionDown, 11, 300, 400, 1080, 2400, 0.5, 0, 0); err != nil {
				t.Fatalf("touch down 11: %v", err)
			}
			// Read the two DOWN frames so the control socket is drained before
			// teardown; the UP frames are observed after cleanup closes it.
			down1 := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
			down2 := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
			if down1.action != TouchActionDown || down1.id != 10 || down2.action != TouchActionDown || down2.id != 11 {
				t.Fatalf("down frames = %+v, %+v", down1, down2)
			}

			switch tc {
			case "viewer-drop":
				if err := sub.Close(); err != nil {
					t.Fatalf("sub.Close: %v", err)
				}
			case "stop":
				if err := s.Stop(); err != nil {
					t.Fatalf("Stop: %v", err)
				}
			}

			messages := readRemainingControlMessages(t, conns.control)
			touches := touchMessages(messages)
			if len(touches) != 2 {
				t.Fatalf("release touches = %d, want 2 (all messages: %v)", len(touches), messages)
			}
			up1 := decodeTouch(t, touches[0])
			up2 := decodeTouch(t, touches[1])
			if up1.action != TouchActionUp || up1.id != 10 || up2.action != TouchActionUp || up2.id != 11 {
				t.Fatalf("release order = %+v, %+v; want UP 10 then UP 11", up1, up2)
			}
			if up1.pressure != 0 || up2.pressure != 0 {
				t.Fatalf("UP pressure = %d/%d, want 0", up1.pressure, up2.pressure)
			}
			if up1.width != 1080 || up1.height != 2400 || up1.x != 100 || up1.y != 200 {
				t.Fatalf("UP 10 payload = %+v", up1)
			}
			if up2.width != 1080 || up2.height != 2400 || up2.x != 300 || up2.y != 400 {
				t.Fatalf("UP 11 payload = %+v", up2)
			}

			expectSubscriptionClosed(t, sub.Packets())
			if s.State() != SessionStateStopped {
				t.Fatalf("state = %q, want stopped", s.State())
			}
			if m.Get("SER-TOUCH") != nil {
				t.Fatal("session still registered after viewer drop")
			}
			if err := sub.Close(); err != nil {
				t.Fatalf("second sub.Close: %v", err)
			}
			kills := f.killsSnapshot()
			if len(kills) != 1 || kills[0].scid != s.Scid() {
				t.Fatalf("cleanup kills = %+v", kills)
			}
			removes := f.removesSnapshot()
			if len(removes) != 1 || removes[0].remote != "/data/local/tmp/scrcpy-server-mobile-"+s.Scid()+".jar" {
				t.Fatalf("cleanup removes = %+v", removes)
			}
		})
	}
}

func TestManagerViewerReplacementAndConfigCache(t *testing.T) {
	m, f, s, conns := startTestSession(t, "SER-CACHE")
	_ = m
	_ = f

	configPayload := []byte("SPS-PPS-CONFIG")
	writeMediaPacket(t, conns.video, true, false, configPayload)
	waitForCondition(t, "cached config", func() bool {
		return string(s.CachedConfig()) == string(configPayload)
	})

	sub1, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe 1: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeResetVideo)

	cfg1 := readPacketWithTimeout(t, sub1.Packets())
	if cfg1.Media == nil || !cfg1.Media.Config || string(cfg1.Media.Payload) != string(configPayload) {
		t.Fatalf("sub1 first packet = %+v, want cached config", cfg1)
	}

	keyPayload := []byte("keyframe-1")
	writeMediaPacket(t, conns.video, false, true, keyPayload)
	kf1 := readPacketWithTimeout(t, sub1.Packets())
	if kf1.Media == nil || !kf1.Media.KeyFrame || string(kf1.Media.Payload) != string(keyPayload) {
		t.Fatalf("sub1 keyframe = %+v", kf1)
	}

	sub2, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe 2: %v", err)
	}
	expectSubscriptionClosed(t, sub1.Packets())
	expectControlType(t, conns.control, ControlTypeResetVideo)

	cfg2 := readPacketWithTimeout(t, sub2.Packets())
	if cfg2.Media == nil || !cfg2.Media.Config || string(cfg2.Media.Payload) != string(configPayload) {
		t.Fatalf("sub2 first packet = %+v, want cached config", cfg2)
	}

	// Closing the replaced subscription must not tear down the session.
	if err := sub1.Close(); err != nil {
		t.Fatalf("old sub.Close: %v", err)
	}
	if s.State() != SessionStateStreaming {
		t.Fatalf("old sub.Close changed state to %q", s.State())
	}

	key2 := []byte("keyframe-2")
	writeMediaPacket(t, conns.video, false, true, key2)
	kf2 := readPacketWithTimeout(t, sub2.Packets())
	if kf2.Media == nil || !kf2.Media.KeyFrame || string(kf2.Media.Payload) != string(key2) {
		t.Fatalf("sub2 keyframe = %+v", kf2)
	}
}

func TestManagerOverflowResyncDropsToKeyframeAndRequestsReset(t *testing.T) {
	_, _, s, conns := startTestSession(t, "SER-OVF")
	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeResetVideo)

	configPayload := []byte("cfg-ovf")
	writeMediaPacket(t, conns.video, true, false, configPayload)
	writeMediaPacket(t, conns.video, false, true, []byte("k0"))
	for i := 0; i < 40; i++ {
		writeMediaPacket(t, conns.video, false, false, []byte(fmt.Sprintf("p%d", i)))
	}

	// The subscribe reset was consumed above; the overflow must request one reset.
	expectControlType(t, conns.control, ControlTypeResetVideo)
	info := readPacketWithTimeout(t, sub.Packets())
	if info.Session == nil || info.Session.Width != 1080 || info.Session.Height != 2400 {
		t.Fatalf("resync must re-queue the current session size, got %+v", info)
	}

	// Non-keyframes after the reset are dropped until the next keyframe.
	writeMediaPacket(t, conns.video, false, false, []byte("late-p"))
	writeMediaPacket(t, conns.video, false, true, []byte("k1"))

	resumed := readPacketWithTimeout(t, sub.Packets())
	if resumed.Media == nil || !resumed.Media.Config || string(resumed.Media.Payload) != string(configPayload) {
		t.Fatalf("resumed stream starts with %+v, want cached config", resumed)
	}
	key := readPacketWithTimeout(t, sub.Packets())
	if key.Media == nil || !key.Media.KeyFrame || string(key.Media.Payload) != "k1" {
		t.Fatalf("resumed stream keyframe = %+v, want k1", key)
	}

	// No arbitrary mid-GOP frames were left queued.
	writeMediaPacket(t, conns.video, false, true, []byte("k2"))
	next := readPacketWithTimeout(t, sub.Packets())
	if next.Media == nil || !next.Media.KeyFrame || string(next.Media.Payload) != "k2" {
		t.Fatalf("packet after resync = %+v, want k2 (no stale frames)", next)
	}
}

func TestManagerControlEncodingPointersAndErrors(t *testing.T) {
	_, _, s, conns := startTestSession(t, "SER-CTRL")
	sub, err := s.Subscribe()
	if err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeResetVideo)

	if err := s.SendTouch(9, 1, 1, 1, 1080, 2400, 0, 0, 0); err == nil {
		t.Fatal("SendTouch accepted invalid action")
	}
	if err := s.SendTouch(TouchActionUp, 99, 1, 1, 1080, 2400, 0, 0, 0); !errors.Is(err, ErrPointerNotActive) {
		t.Fatalf("UP unknown pointer error = %v", err)
	}
	if err := s.SendTouch(TouchActionDown, 7, 10, 20, 1080, 2400, 2.0, 0, 0); err == nil {
		t.Fatal("SendTouch accepted pressure > 1")
	}
	if err := s.SendTouch(TouchActionDown, 7, 10, 20, 1080, 2400, 1.0, 0, 0); err != nil {
		t.Fatalf("DOWN: %v", err)
	}
	if err := s.SendTouch(TouchActionDown, 7, 10, 20, 1080, 2400, 1.0, 0, 0); !errors.Is(err, ErrPointerAlreadyDown) {
		t.Fatalf("duplicate DOWN error = %v", err)
	}
	msg := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
	if msg.action != TouchActionDown || msg.id != 7 || msg.width != 1080 || msg.height != 2400 || msg.pressure != 0xffff {
		t.Fatalf("DOWN decoded = %+v", msg)
	}
	if err := s.SendTouch(TouchActionMove, 7, 30, 40, 1080, 2400, 0.5, 0, 0); err != nil {
		t.Fatalf("MOVE: %v", err)
	}
	move := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
	if move.action != TouchActionMove || move.id != 7 || move.x != 30 || move.y != 40 {
		t.Fatalf("MOVE decoded = %+v", move)
	}
	if err := s.SendTouch(TouchActionUp, 7, 30, 40, 1080, 2400, 0.0, 0, 0); err != nil {
		t.Fatalf("UP: %v", err)
	}
	up := decodeTouch(t, expectControlType(t, conns.control, ControlTypeInjectTouch))
	if up.action != TouchActionUp || up.id != 7 || up.pressure != 0 {
		t.Fatalf("UP decoded = %+v", up)
	}

	if err := s.SendKey(KeyActionDown, 4, 0, 0); err != nil {
		t.Fatalf("SendKey: %v", err)
	}
	key := expectControlType(t, conns.control, ControlTypeInjectKeycode)
	if len(key) != 14 || key[1] != KeyActionDown || binary.BigEndian.Uint32(key[2:6]) != 4 {
		t.Fatalf("key message = %v", key)
	}
	if err := s.SendText("hi"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	text := expectControlType(t, conns.control, ControlTypeInjectText)
	if string(text[5:]) != "hi" {
		t.Fatalf("text message = %v", text)
	}
	if err := s.SendScroll(100, 200, 1080, 2400, 16, -8, 0); err != nil {
		t.Fatalf("SendScroll: %v", err)
	}
	scroll := expectControlType(t, conns.control, ControlTypeInjectScroll)
	if len(scroll) != 21 || binary.BigEndian.Uint16(scroll[9:11]) != 1080 || binary.BigEndian.Uint16(scroll[11:13]) != 2400 {
		t.Fatalf("scroll message = %v", scroll)
	}
	if err := s.BackOrScreenOn(KeyActionUp); err != nil {
		t.Fatalf("BackOrScreenOn: %v", err)
	}
	back := expectControlType(t, conns.control, ControlTypeBackOrScreenOn)
	if len(back) != 2 || back[1] != KeyActionUp {
		t.Fatalf("back message = %v", back)
	}
	if err := s.ResetVideo(); err != nil {
		t.Fatalf("ResetVideo: %v", err)
	}
	expectControlType(t, conns.control, ControlTypeResetVideo)

	// ReleaseAllPointers with no active pointers writes nothing.
	if err := s.ReleaseAllPointers(); err != nil {
		t.Fatalf("ReleaseAllPointers empty: %v", err)
	}
	if err := sub.Close(); err != nil {
		t.Fatalf("sub.Close: %v", err)
	}
	if rest := readRemainingControlMessages(t, conns.control); len(touchMessages(rest)) != 0 {
		t.Fatalf("unexpected touch frames after all pointers released: %v", rest)
	}
}

func TestManagerStartFailuresCleanupAndOwnScidOnly(t *testing.T) {
	t.Run("server start failure cleans up only own resources", func(t *testing.T) {
		m, f := newTestManager("SER-FAIL")
		f.startErr = errors.New("adb shell couldn't start")
		s, err := m.Start(context.Background(), "SER-FAIL", StartOptions{})
		if err == nil || s != nil {
			t.Fatalf("Start = %v, %v; want error", s, err)
		}
		if !errors.Is(err, ErrServerStart) {
			t.Fatalf("error %v does not wrap ErrServerStart", err)
		}
		if m.Get("SER-FAIL") != nil {
			t.Fatal("failed start left a session in the manager")
		}
		reverseAdds := f.reverseAddsSnapshot()
		if len(reverseAdds) != 1 {
			t.Fatalf("reverse adds = %+v", reverseAdds)
		}
		ownSpec := reverseAdds[0].remote
		if !strings.HasPrefix(ownSpec, "localabstract:scrcpy_") {
			t.Fatalf("own spec = %q", ownSpec)
		}
		scid := strings.TrimPrefix(ownSpec, "localabstract:scrcpy_")
		deviceJar := "/data/local/tmp/scrcpy-server-mobile-" + scid + ".jar"
		removes := f.reverseRemovesSnapshot()
		if len(removes) != 1 || removes[0].serial != "SER-FAIL" || removes[0].remote != ownSpec {
			t.Fatalf("reverse removes = %+v, want only own spec %s", removes, ownSpec)
		}
		kills := f.killsSnapshot()
		if len(kills) != 1 || kills[0].serial != "SER-FAIL" || kills[0].scid != scid {
			t.Fatalf("kills = %+v, want own scid %s", kills, scid)
		}
		removedFiles := f.removesSnapshot()
		if len(removedFiles) != 1 || removedFiles[0].remote != deviceJar {
			t.Fatalf("removed files = %+v, want %s", removedFiles, deviceJar)
		}
		calls := f.callsSnapshot()
		killIdx := indexOfCall(t, calls, "KillOwnServer ")
		revIdx := indexOfCall(t, calls, "ReverseRemove ")
		rmIdx := indexOfCall(t, calls, "RemoveFile ")
		if !(killIdx < revIdx && revIdx < rmIdx) {
			t.Fatalf("cleanup ordering wrong: %v", calls)
		}
	})

	t.Run("accept timeout cleans up and frees serial", func(t *testing.T) {
		m, f := newTestManager("SER-TIMEOUT")
		f.setAutoDial(false)
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer cancel()
		s, err := m.Start(ctx, "SER-TIMEOUT", StartOptions{})
		if err == nil || s != nil {
			t.Fatalf("Start = %v, %v; want error", s, err)
		}
		if !errors.Is(err, ErrServerStart) {
			t.Fatalf("error %v does not wrap ErrServerStart", err)
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error %v does not wrap context deadline", err)
		}
		if m.Get("SER-TIMEOUT") != nil {
			t.Fatal("timed-out session still registered")
		}
		if len(f.killsSnapshot()) != 1 || len(f.reverseRemovesSnapshot()) != 1 || len(f.removesSnapshot()) != 1 {
			t.Fatalf("cleanup calls: kills=%v reverses=%v removes=%v",
				f.killsSnapshot(), f.reverseRemovesSnapshot(), f.removesSnapshot())
		}

		// The serial is free and a later start succeeds.
		f.setAutoDial(true)
		s2, err := m.Start(context.Background(), "SER-TIMEOUT", StartOptions{})
		if err != nil {
			t.Fatalf("restart after timeout: %v", err)
		}
		conns := waitForConns(t, f)
		t.Cleanup(func() {
			_ = s2.Stop()
			_ = conns.video.Close()
			if conns.audio != nil {
				_ = conns.audio.Close()
			}
			_ = conns.control.Close()
		})
		if s2.State() != SessionStateStreaming {
			t.Fatalf("restarted state = %q", s2.State())
		}
	})

	t.Run("reverse add failure removes jar but neither reverse nor server", func(t *testing.T) {
		m, f := newTestManager("SER-REVFAIL")
		f.reverseAddErr = errors.New("cannot bind reverse")
		s, err := m.Start(context.Background(), "SER-REVFAIL", StartOptions{})
		if err == nil || s != nil {
			t.Fatalf("Start = %v, %v; want error", s, err)
		}
		if len(f.killsSnapshot()) != 0 {
			t.Fatalf("unexpected kills: %+v", f.killsSnapshot())
		}
		if len(f.reverseRemovesSnapshot()) != 0 {
			t.Fatalf("unexpected reverse removes: %+v", f.reverseRemovesSnapshot())
		}
		removed := f.removesSnapshot()
		if len(removed) != 1 || removed[0].serial != "SER-REVFAIL" {
			t.Fatalf("removed files = %+v", removed)
		}
		if got := f.removesSnapshot(); !strings.HasPrefix(got[0].remote, "/data/local/tmp/scrcpy-server-mobile-") {
			t.Fatalf("removed file path = %q", got[0].remote)
		}
	})
}

func TestManagerDeviceStateAndJarErrors(t *testing.T) {
	cases := []struct {
		name    string
		devices []Device
		wantErr error
		wantMsg string
	}{
		{
			name:    "unauthorized",
			devices: []Device{{Serial: "SER", State: DeviceStateUnauthorized}},
			wantErr: ErrDeviceUnauthorized,
			wantMsg: "USB debugging prompt",
		},
		{
			name:    "offline",
			devices: []Device{{Serial: "SER", State: DeviceStateOffline}},
			wantErr: ErrDeviceOffline,
		},
		{
			name:    "no permissions",
			devices: []Device{{Serial: "SER", State: DeviceStateNoPermissions}},
			wantErr: ErrDeviceNoPermissions,
		},
		{
			name:    "not ready",
			devices: []Device{{Serial: "SER", State: "recovery"}},
			wantErr: ErrDeviceUnavailable,
		},
		{
			name:    "other serial only",
			devices: []Device{{Serial: "OTHER", State: DeviceStateDevice}},
			wantErr: ErrDeviceNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m, f := newTestManager("SER")
			f.setDevices(tc.devices...)
			s, err := m.Start(context.Background(), "SER", StartOptions{})
			if err == nil || s != nil {
				t.Fatalf("Start = %v, %v; want error", s, err)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("error %v does not wrap %v", err, tc.wantErr)
			}
			if tc.wantMsg != "" && !strings.Contains(err.Error(), tc.wantMsg) {
				t.Fatalf("error %q missing %q", err.Error(), tc.wantMsg)
			}
			if len(f.pushesSnapshot()) != 0 || len(f.reverseAddsSnapshot()) != 0 || len(f.startsSnapshot()) != 0 {
				t.Fatalf("device not ready but side effects occurred: %v", f.callsSnapshot())
			}
			if m.Get("SER") != nil {
				t.Fatal("failed start left session registered")
			}
		})
	}

	t.Run("missing jar stub surfaces prepare hint", func(t *testing.T) {
		m, f := newTestManager("SER")
		m.jar = func() ([]byte, error) {
			return nil, fmt.Errorf("%w: run `make prepare-mobile-assets` and build with `-tags mobile_assets`", ErrServerJarUnavailable)
		}
		s, err := m.Start(context.Background(), "SER", StartOptions{})
		if err == nil || s != nil {
			t.Fatalf("Start = %v, %v; want error", s, err)
		}
		if !errors.Is(err, ErrServerJarUnavailable) {
			t.Fatalf("error %v does not wrap ErrServerJarUnavailable", err)
		}
		for _, want := range []string{"make prepare-mobile-assets", "-tags mobile_assets"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("error %q missing %q", err.Error(), want)
			}
		}
		if calls := f.callsSnapshot(); len(calls) != 0 {
			t.Fatalf("missing jar touched device ops: %v", calls)
		}
	})

	t.Run("missing adb surfaces typed error", func(t *testing.T) {
		m := NewManager(NewADBWithBinary(t.TempDir() + "/missing-adb"))
		m.jar = func() ([]byte, error) { return testJarBytes, nil }
		s, err := m.Start(context.Background(), "SER", StartOptions{})
		if err == nil || s != nil {
			t.Fatalf("Start = %v, %v; want error", s, err)
		}
		if !errors.Is(err, ErrADBNotFound) {
			t.Fatalf("error %v does not wrap ErrADBNotFound", err)
		}
		if !strings.Contains(err.Error(), "platform-tools") {
			t.Fatalf("error %q missing install hint", err.Error())
		}
		if m.Get("SER") != nil {
			t.Fatal("failed start left session registered")
		}
	})
}

func TestManagerDeviceDisconnectAndRestart(t *testing.T) {
	m, f, s, conns := startTestSession(t, "SER-DISC")
	scid := s.Scid()

	_ = conns.video.Close()
	select {
	case <-s.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session did not stop after video socket closed")
	}
	if s.State() != SessionStateFailed {
		t.Fatalf("state = %q, want failed", s.State())
	}
	if !errors.Is(s.Err(), ErrDeviceDisconnected) {
		t.Fatalf("Err = %v, want ErrDeviceDisconnected", s.Err())
	}
	if m.Get("SER-DISC") != nil {
		t.Fatal("failed session still registered")
	}
	kills := f.killsSnapshot()
	if len(kills) != 1 || kills[0].scid != scid {
		t.Fatalf("cleanup kills = %+v", kills)
	}
	if len(f.removesSnapshot()) != 1 {
		t.Fatalf("cleanup removes = %+v", f.removesSnapshot())
	}

	s2, err := m.Start(context.Background(), "SER-DISC", StartOptions{})
	if err != nil {
		t.Fatalf("restart after disconnect: %v", err)
	}
	conns2 := waitForConns(t, f)
	t.Cleanup(func() {
		_ = s2.Stop()
		_ = conns2.video.Close()
		_ = conns2.control.Close()
	})
	if s2.State() != SessionStateStreaming {
		t.Fatalf("restarted state = %q", s2.State())
	}
	if s2.Scid() == scid {
		t.Fatalf("restarted session reused scid %s", scid)
	}
}

func TestManagerDuplicateStartAndUniqueScidRetry(t *testing.T) {
	t.Run("duplicate serial rejected", func(t *testing.T) {
		m, f, s, conns := startTestSession(t, "SER-DUP")
		_ = f
		_ = conns
		if _, err := m.Start(context.Background(), "SER-DUP", StartOptions{}); !errors.Is(err, ErrSessionExists) {
			t.Fatalf("duplicate Start error = %v, want ErrSessionExists", err)
		}
		if m.Get("SER-DUP") != s {
			t.Fatal("duplicate Start disturbed the active session")
		}
	})

	t.Run("active scid collision retries", func(t *testing.T) {
		m := NewManager(nil)
		f := newFakeOps("SER-A")
		f.setDevices(
			Device{Serial: "SER-A", State: DeviceStateDevice},
			Device{Serial: "SER-B", State: DeviceStateDevice},
		)
		m.ops = f
		m.jar = func() ([]byte, error) { return testJarBytes, nil }
		m.listen = net.Listen
		sequence := []string{"aaaaaaaa", "aaaaaaaa", "bbbbbbbb"}
		index := 0
		m.newScid = func() (string, error) {
			if index >= len(sequence) {
				return "", errors.New("scid sequence exhausted")
			}
			scid := sequence[index]
			index++
			return scid, nil
		}

		sa, err := m.Start(context.Background(), "SER-A", StartOptions{})
		if err != nil {
			t.Fatalf("Start A: %v", err)
		}
		ca := waitForConns(t, f)
		t.Cleanup(func() {
			_ = sa.Stop()
			_ = ca.video.Close()
			_ = ca.control.Close()
		})
		if sa.Scid() != "aaaaaaaa" {
			t.Fatalf("A scid = %s", sa.Scid())
		}

		sb, err := m.Start(context.Background(), "SER-B", StartOptions{})
		if err != nil {
			t.Fatalf("Start B: %v", err)
		}
		cb := waitForConns(t, f)
		t.Cleanup(func() {
			_ = sb.Stop()
			_ = cb.video.Close()
			_ = cb.control.Close()
		})
		if sb.Scid() != "bbbbbbbb" {
			t.Fatalf("B scid = %s, want bbbbbbbb after retry", sb.Scid())
		}
		if len(m.List()) != 2 {
			t.Fatalf("List = %d sessions, want 2", len(m.List()))
		}

		if err := m.Stop("SER-A"); err != nil {
			t.Fatalf("Stop A: %v", err)
		}
		kills := f.killsSnapshot()
		if len(kills) != 1 || kills[0].serial != "SER-A" || kills[0].scid != "aaaaaaaa" {
			t.Fatalf("Stop A kills = %+v", kills)
		}
		if sb.State() != SessionStateStreaming || m.Get("SER-B") != sb {
			t.Fatal("stopping A affected B")
		}
	})
}
