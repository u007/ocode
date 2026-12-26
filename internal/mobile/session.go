package mobile

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

const (
	// subscriberQueueSize bounds the single viewer's frame queue. On overflow
	// the subscription is reset to the next keyframe instead of dropping an
	// arbitrary H.264 frame mid-GOP.
	subscriberQueueSize = 16

	defaultVideoAcceptTimeout   = 25 * time.Second
	defaultAudioAcceptTimeout   = 10 * time.Second
	defaultControlAcceptTimeout = 10 * time.Second
	viewerAttachTimeout         = 15 * time.Second
	handshakeTimeout            = 15 * time.Second
	controlWriteTimeout         = 2 * time.Second
	cleanupTimeout              = 10 * time.Second
)

// Session lifecycle states.
type SessionState string

const (
	SessionStateStarting  SessionState = "starting"
	SessionStateStreaming SessionState = "streaming"
	SessionStateStopped   SessionState = "stopped"
	SessionStateFailed    SessionState = "failed"
)

var (
	ErrSessionExists = errors.New("mobile: a session is already active for this device")

	ErrSessionStopped = errors.New("mobile: session is stopped")

	ErrUnexpectedCodec = errors.New("mobile: unexpected video codec")

	ErrExpectedSessionPacket = errors.New("mobile: expected a session packet first")

	ErrNoSessionInfo = errors.New("mobile: no video session size received yet")

	ErrControlNotReady = errors.New("mobile: control connection is not ready")

	ErrPointerAlreadyDown = errors.New("mobile: touch pointer is already down")

	ErrPointerNotActive = errors.New("mobile: touch pointer is not active")

	ErrDeviceDisconnected = errors.New("mobile: device disconnected")
)

// audioSubscriberQueueSize bounds the viewer's raw audio queue. A raw packet is
// about 21 ms of audio, so 32 entries is under a second. On overflow the oldest
// chunk is dropped; audio never shares the video queue's keyframe logic.
const audioSubscriberQueueSize = 32

// AudioStatus is the device audio state a viewer is told about. Available is
// true only for a raw PCM stream the device agreed to send; every other outcome
// is Available=false with a Message the UI can show.
type AudioStatus struct {
	Available  bool
	Codec      string
	SampleRate int
	Channels   int
	Format     string
	Message    string
}

// audioStatusForCodec maps the first u32 on the audio socket to an AudioStatus.
// Sentinel 0 is "disabled" (pre-Android-11, or capture refused), sentinel 1 is a
// configuration error, and any other value that is not raw is unsupported.
func audioStatusForCodec(codec uint32) AudioStatus {
	switch codec {
	case CodecIDRaw:
		return AudioStatus{
			Available:  true,
			Codec:      "raw",
			SampleRate: AudioSampleRate,
			Channels:   AudioChannels,
			Format:     "pcm_s16le",
		}
	case AudioCodecDisabled:
		return AudioStatus{Message: "audio is disabled on the device (scrcpy audio needs Android 11 or later)"}
	case AudioCodecConfigError:
		return AudioStatus{Message: "audio configuration error on the device"}
	default:
		return AudioStatus{Message: fmt.Sprintf("unsupported audio codec 0x%08x", codec)}
	}
}

// StartOptions is reserved for future per-session tuning. v1 always uses the
// fixed server arguments from BuildServerArgs.
type StartOptions struct{}

// deviceOps is the subset of the adb wrapper the session manager needs. Tests
// substitute a fake implementation with in-process sockets.
type deviceOps interface {
	ListDevices(ctx context.Context) ([]Device, error)
	Push(ctx context.Context, serial, localPath, remotePath string) error
	ReverseAdd(ctx context.Context, serial, remote, local string) (string, error)
	ReverseRemove(ctx context.Context, serial, remote string) (string, error)
	RemoveFile(ctx context.Context, serial, remotePath string) error
	StartServer(ctx context.Context, serial, deviceJar, scidHex string) (*ServerProcess, error)
	KillOwnServer(ctx context.Context, serial, scidHex string) error
}

// Manager owns at most one active Session per device serial. It keeps state in
// memory only, holds its mutex only for map/bookkeeping work (never across adb
// commands or network I/O), and drops the session entry once cleanup finishes
// so the same serial can be started again.
type Manager struct {
	mu       sync.Mutex
	ops      deviceOps
	jar      func() ([]byte, error)
	listen   func(network, addr string) (net.Listener, error)
	newScid  func() (string, error)
	sessions map[string]*Session
	starting map[string]string // serial -> reserved scid for an in-progress Start

	// viewerAttachTimeout overrides the no-viewer timeout when positive (tests).
	viewerAttachTimeout time.Duration
}

// NewManager builds a Manager backed by adb.
func NewManager(adb *ADB) *Manager {
	if adb == nil {
		adb = NewADB()
	}
	return &Manager{
		ops:      adb,
		jar:      ServerJar,
		listen:   net.Listen,
		newScid:  GenerateScid,
		sessions: make(map[string]*Session),
		starting: make(map[string]string),
	}
}

// Start resolves the server jar bytes, reserves the serial and a unique scid,
// and brings up one mirror session. On failure the device/host cleanup has
// already run and the serial is free again.
func (m *Manager) Start(ctx context.Context, serial string, opts StartOptions) (*Session, error) {
	if err := validateSerial(serial); err != nil {
		return nil, fmt.Errorf("mobile: start session: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	jarBytes, err := m.jar()
	if err != nil {
		return nil, err
	}

	scid, err := m.reserve(serial)
	if err != nil {
		return nil, err
	}
	viewerTimeout := m.viewerAttachTimeout
	if viewerTimeout <= 0 {
		viewerTimeout = viewerAttachTimeout
	}
	s := &Session{
		manager:        m,
		ops:            m.ops,
		listen:         m.listen,
		serial:         serial,
		scid:           scid,
		state:          SessionStateStarting,
		done:           make(chan struct{}),
		activePointers: make(map[int64]pointerState),
		viewerTimeout:  viewerTimeout,
	}
	if err := s.start(ctx, jarBytes); err != nil {
		s.shutdown(err)
		return nil, err
	}

	m.mu.Lock()
	if stopped, stopErr := s.isTerminal(); stopped {
		delete(m.starting, serial)
		m.mu.Unlock()
		if stopErr == nil {
			stopErr = ErrSessionStopped
		}
		return nil, stopErr
	}
	m.sessions[serial] = s
	delete(m.starting, serial)
	m.mu.Unlock()
	return s, nil
}

func (m *Manager) reserve(serial string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.sessions[serial]; exists {
		return "", fmt.Errorf("%w: %s", ErrSessionExists, serial)
	}
	if _, exists := m.starting[serial]; exists {
		return "", fmt.Errorf("%w: %s", ErrSessionExists, serial)
	}
	used := make(map[string]bool, len(m.sessions)+len(m.starting))
	for _, existing := range m.sessions {
		used[existing.scid] = true
	}
	for _, reserved := range m.starting {
		used[reserved] = true
	}
	for attempt := 0; attempt < 16; attempt++ {
		candidate, err := m.newScid()
		if err != nil {
			return "", fmt.Errorf("mobile: generate scid: %w", err)
		}
		if err := validateScid(candidate); err != nil {
			return "", fmt.Errorf("mobile: generate scid: %w", err)
		}
		if used[candidate] {
			continue
		}
		m.starting[serial] = candidate
		return candidate, nil
	}
	return "", errors.New("mobile: could not generate a unique scid")
}

func (m *Manager) sessionClosed(s *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if current := m.sessions[s.serial]; current == s {
		delete(m.sessions, s.serial)
	}
	if reserved, ok := m.starting[s.serial]; ok && reserved == s.scid {
		delete(m.starting, s.serial)
	}
}

// Get returns the active (started) session for serial, or nil.
func (m *Manager) Get(serial string) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sessions[serial]
}

// List returns the active sessions sorted by serial.
func (m *Manager) List() []*Session {
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.mu.Unlock()
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].serial < sessions[j].serial })
	return sessions
}

// Stop stops the active session for serial (if any) and waits for its cleanup.
func (m *Manager) Stop(serial string) error {
	s := m.Get(serial)
	if s == nil {
		return nil
	}
	return s.Stop()
}

type pointerState struct {
	x            int32
	y            int32
	actionButton int32
	buttons      int32
}

// Session is one mirror session for a single device serial: one video stream,
// one control channel, one active viewer subscription.
type Session struct {
	manager *Manager
	ops     deviceOps
	listen  func(network, addr string) (net.Listener, error)
	serial  string
	scid    string

	// Lifecycle resources are written only during start() (or cleanup) and
	// read by cleanup after the streaming goroutines start.
	deviceJarPath   string
	reverseSpec     string
	listener        net.Listener
	videoConn       net.Conn
	audioConn       net.Conn
	controlConn     net.Conn
	videoReader     *bufio.Reader
	serverProc      *ServerProcess
	serverCancel    context.CancelFunc
	jarPushed       bool
	reverseAdded    bool
	serverAttempted bool

	mu              sync.Mutex
	state           SessionState
	err             error
	stopping        bool
	handshake       Handshake
	sessionInfo     SessionInfo
	haveSessionInfo bool
	configPacket    []byte
	subscriber      *Subscription
	viewerTimer     *time.Timer
	viewerTimeout   time.Duration
	audioStatus     AudioStatus // guarded by mu; valid once audioKnown
	audioKnown      bool

	done     chan struct{}
	stopOnce sync.Once

	// controlWriteMu serializes control-socket writes and guards
	// activePointers. Lock order: controlWriteMu -> mu, never the reverse.
	controlWriteMu sync.Mutex
	activePointers map[int64]pointerState
}

func acceptConn(ctx context.Context, listener net.Listener, timeout time.Duration) (net.Conn, error) {
	if tcp, ok := listener.(*net.TCPListener); ok {
		_ = tcp.SetDeadline(time.Now().Add(timeout))
	}
	stop := context.AfterFunc(ctx, func() {
		_ = listener.Close()
	})
	conn, err := listener.Accept()
	stop()
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		return nil, err
	}
	if tcp, ok := listener.(*net.TCPListener); ok {
		_ = tcp.SetDeadline(time.Time{})
	}
	return conn, nil
}

func listenerPort(addr net.Addr) (int, bool) {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok || tcp.Port <= 0 {
		return 0, false
	}
	return tcp.Port, true
}

func requireDeviceReady(devices []Device, serial string) error {
	for _, device := range devices {
		if device.Serial != serial {
			continue
		}
		switch device.State {
		case DeviceStateDevice:
			return nil
		case DeviceStateUnauthorized:
			return ErrDeviceUnauthorized
		case DeviceStateOffline:
			return fmt.Errorf("%w: reconnect the cable or retry adb connect for %s", ErrDeviceOffline, serial)
		case DeviceStateNoPermissions:
			return ErrDeviceNoPermissions
		default:
			return fmt.Errorf("%w: device %s is in state %q", ErrDeviceUnavailable, serial, device.State)
		}
	}
	return fmt.Errorf("%w: %s (run `adb devices -l` and check the connection)", ErrDeviceNotFound, serial)
}

func (s *Session) start(ctx context.Context, jarBytes []byte) error {
	devices, err := s.ops.ListDevices(ctx)
	if err != nil {
		return fmt.Errorf("mobile: check device %s: %w", s.serial, err)
	}
	if err := requireDeviceReady(devices, s.serial); err != nil {
		return err
	}

	deviceJar := fmt.Sprintf("/data/local/tmp/scrcpy-server-mobile-%s.jar", s.scid)
	s.deviceJarPath = deviceJar
	tmp, err := os.CreateTemp("", "scrcpy-server-mobile-*.jar")
	if err != nil {
		return fmt.Errorf("mobile: create local server jar: %w", err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(jarBytes); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("mobile: write local server jar: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("mobile: close local server jar: %w", err)
	}
	pushErr := s.ops.Push(ctx, s.serial, tmpPath, deviceJar)
	_ = os.Remove(tmpPath)
	if pushErr != nil {
		return fmt.Errorf("mobile: push server jar: %w", pushErr)
	}
	s.jarPushed = true

	listener, err := s.listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("mobile: listen for device sockets: %w", err)
	}
	s.listener = listener
	port, ok := listenerPort(listener.Addr())
	if !ok {
		return fmt.Errorf("mobile: listener %s is not a TCP port", listener.Addr())
	}
	remoteSpec := "localabstract:scrcpy_" + s.scid
	localSpec := fmt.Sprintf("tcp:%d", port)
	s.reverseSpec = remoteSpec
	if _, err := s.ops.ReverseAdd(ctx, s.serial, remoteSpec, localSpec); err != nil {
		return fmt.Errorf("mobile: add reverse tunnel %s: %w", remoteSpec, err)
	}
	s.reverseAdded = true

	// The on-device server lives for the session, not for the Start call's ctx.
	serverCtx, serverCancel := context.WithCancel(context.Background())
	s.serverCancel = serverCancel
	s.serverAttempted = true
	proc, err := s.ops.StartServer(serverCtx, s.serial, deviceJar, s.scid)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrServerStart, err)
	}
	s.serverProc = proc

	videoConn, err := acceptConnOrProcExit(ctx, listener, defaultVideoAcceptTimeout, proc)
	if err != nil {
		return fmt.Errorf("%w: accept video socket: %w", ErrServerStart, err)
	}
	s.videoConn = videoConn
	// The device connects its sockets in the order video, audio, control and
	// writes its metadata only after all three are open (develop.md
	// "Connection"; DesktopConnection.open). It connects the audio socket even
	// when audio is disabled, so failing to accept it is a real startup failure.
	// What the device writes on that socket is handled by readAudioLoop and
	// never fails the session.
	audioConn, err := acceptConnOrProcExit(ctx, listener, defaultAudioAcceptTimeout, proc)
	if err != nil {
		return fmt.Errorf("%w: accept audio socket: %w", ErrServerStart, err)
	}
	s.audioConn = audioConn
	controlConn, err := acceptConnOrProcExit(ctx, listener, defaultControlAcceptTimeout, proc)
	if err != nil {
		return fmt.Errorf("%w: accept control socket: %w", ErrServerStart, err)
	}
	s.controlConn = controlConn

	reader := bufio.NewReaderSize(videoConn, 64*1024)
	stopReadWatch := watchProcReadInterrupt(proc, videoConn)
	_ = videoConn.SetReadDeadline(time.Now().Add(handshakeTimeout))
	handshake, err := ReadHandshake(reader)
	if err != nil {
		stopReadWatch()
		return serverStartupError(proc, "read handshake", err)
	}
	if handshake.CodecID != CodecIDH264 {
		stopReadWatch()
		return fmt.Errorf("%w: got codec 0x%08x, want h264 0x%08x", ErrUnexpectedCodec, handshake.CodecID, CodecIDH264)
	}
	first, err := ReadPacket(reader)
	if err != nil {
		stopReadWatch()
		return serverStartupError(proc, "read initial session packet", err)
	}
	if first.Session == nil {
		stopReadWatch()
		return ErrExpectedSessionPacket
	}
	stopReadWatch()
	_ = videoConn.SetReadDeadline(time.Time{})

	s.mu.Lock()
	s.handshake = handshake
	s.sessionInfo = *first.Session
	s.haveSessionInfo = true
	s.videoReader = reader
	s.mu.Unlock()

	// Both device sockets are connected; the tunnel is no longer needed.
	if _, err := s.ops.ReverseRemove(ctx, s.serial, remoteSpec); err != nil {
		return fmt.Errorf("mobile: remove reverse tunnel %s: %w", remoteSpec, err)
	}
	s.reverseAdded = false

	s.mu.Lock()
	s.state = SessionStateStreaming
	s.viewerTimer = time.AfterFunc(s.viewerTimeout, s.expireViewerAttach)
	s.mu.Unlock()

	crashguard.Go(s.readVideoLoop)
	crashguard.Go(s.readControlLoop)
	crashguard.Go(s.readAudioLoop)
	crashguard.Go(s.watchProcess)
	return nil
}

// expireViewerAttach tears down a session that never gets a viewer (for example
// after a browser reload between Start and the WebSocket attach), so it cannot
// pin the device forever and block later Starts with 409.
func (s *Session) expireViewerAttach() {
	s.mu.Lock()
	if s.stopping || s.state != SessionStateStreaming || s.subscriber != nil {
		s.mu.Unlock()
		return
	}
	s.stopping = true
	s.viewerTimer = nil
	s.mu.Unlock()
	_ = s.shutdown(fmt.Errorf("mobile: no viewer connected within %s", s.viewerTimeout))
}

func acceptConnOrProcExit(ctx context.Context, listener net.Listener, timeout time.Duration, proc *ServerProcess) (net.Conn, error) {
	type acceptResult struct {
		conn net.Conn
		err  error
	}
	acceptCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	ch := make(chan acceptResult, 1)
	crashguard.Go(func() {
		conn, err := acceptConn(acceptCtx, listener, timeout)
		ch <- acceptResult{conn: conn, err: err}
	})
	select {
	case r := <-ch:
		return r.conn, r.err
	case <-proc.Done():
		cancel()
		r := <-ch
		if r.conn != nil {
			_ = r.conn.Close()
		}
		baseErr := proc.Err()
		if baseErr == nil {
			baseErr = errors.New("server exited")
		}
		out := strings.TrimSpace(proc.Output())
		if out != "" {
			return nil, fmt.Errorf("server exited before accepting socket: %v; output: %s", baseErr, out)
		}
		return nil, fmt.Errorf("server exited before accepting socket: %w", baseErr)
	}
}

// watchProcReadInterrupt makes a blocking video-socket read return promptly when
// the device server process exits before completing the handshake.
func watchProcReadInterrupt(proc *ServerProcess, conn net.Conn) func() {
	stop := make(chan struct{})
	crashguard.Go(func() {
		select {
		case <-proc.Done():
			_ = conn.SetReadDeadline(time.Now())
		case <-stop:
		}
	})
	return sync.OnceFunc(func() { close(stop) })
}

func serverStartupError(proc *ServerProcess, op string, err error) error {
	select {
	case <-proc.Done():
		baseErr := proc.Err()
		if baseErr == nil {
			baseErr = errors.New("server exited")
		}
		out := strings.TrimSpace(proc.Output())
		if out != "" {
			return fmt.Errorf("%w: %s: %v; output: %s", ErrServerStart, op, baseErr, out)
		}
		return fmt.Errorf("%w: %s: %w", ErrServerStart, op, baseErr)
	default:
		return fmt.Errorf("%w: %s: %w", ErrServerStart, op, err)
	}
}

func (s *Session) isStopping() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stopping
}

func (s *Session) isTerminal() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state == SessionStateStopped || s.state == SessionStateFailed, s.err
}

func (s *Session) readVideoLoop() {
	reader := s.videoReader
	for {
		if s.isStopping() {
			return
		}
		packet, err := ReadPacket(reader)
		if err != nil {
			s.handleFailure(fmt.Errorf("%w: video stream ended: %w", ErrDeviceDisconnected, err))
			return
		}
		s.dispatchPacket(packet)
	}
}

func (s *Session) readControlLoop() {
	conn := s.controlConn
	for {
		if s.isStopping() {
			return
		}
		if _, err := ReadDeviceMessage(conn); err != nil {
			s.handleFailure(fmt.Errorf("%w: control connection ended: %w", ErrDeviceDisconnected, err))
			return
		}
	}
}

// readAudioLoop owns the audio socket for the session's lifetime. It never calls
// handleFailure: an audio problem only updates AudioStatus, so video and control
// keep running. The socket is drained to the end even with no viewer, so the
// device-side audio thread is never left blocked on a full socket buffer.
func (s *Session) readAudioLoop() {
	conn := s.audioConn
	_ = conn.SetReadDeadline(time.Now().Add(handshakeTimeout))
	codec, err := ReadAudioCodec(conn)
	_ = conn.SetReadDeadline(time.Time{})
	if err != nil {
		s.setAudioUnavailable("audio stream did not start: " + err.Error())
		_, _ = io.Copy(io.Discard, conn)
		return
	}
	status := audioStatusForCodec(codec)
	s.setAudioStatus(status)
	if !status.Available {
		_, _ = io.Copy(io.Discard, conn)
		return
	}
	for {
		pkt, err := ReadAudioPacket(conn)
		if err != nil {
			s.setAudioUnavailable("audio stream ended: " + err.Error())
			_, _ = io.Copy(io.Discard, conn)
			return
		}
		s.dispatchAudio(pkt)
	}
}

// setAudioUnavailable records a mid-session or startup audio failure. Once the
// session is stopping, cleanup closes the socket on purpose, so that read error
// is expected and must not be reported as an audio failure.
func (s *Session) setAudioUnavailable(message string) {
	if s.isStopping() {
		return
	}
	s.setAudioStatus(AudioStatus{Message: message})
}

// setAudioStatus stores the audio state and signals the current viewer, if any.
// Late viewers are signalled from Subscribe.
func (s *Session) setAudioStatus(status AudioStatus) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audioStatus = status
	s.audioKnown = true
	if sub := s.subscriber; sub != nil && !sub.closed {
		notifyAudioStatus(sub)
	}
}

// AudioStatus returns the device audio state. known is false until the first
// value on the audio socket has been read.
func (s *Session) AudioStatus() (status AudioStatus, known bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.audioStatus, s.audioKnown
}

// dispatchAudio hands one raw chunk to the viewer, or discards it when no viewer
// is attached. It never blocks, so a slow viewer cannot back up the audio
// socket or the video path.
func (s *Session) dispatchAudio(pkt AudioPacket) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sub := s.subscriber; sub != nil && !sub.closed {
		sub.enqueueAudio(pkt)
	}
}

func notifyAudioStatus(sub *Subscription) {
	select {
	case sub.statusCh <- struct{}{}:
	default:
	}
}

func (s *Session) watchProcess() {
	proc := s.serverProc
	if proc == nil {
		return
	}
	select {
	case <-proc.Done():
		if s.isStopping() {
			return
		}
		if err := proc.Err(); err != nil {
			s.handleFailure(fmt.Errorf("%w: scrcpy server exited: %w", ErrDeviceDisconnected, err))
		} else {
			s.handleFailure(fmt.Errorf("%w: scrcpy server exited", ErrDeviceDisconnected))
		}
	case <-s.done:
	}
}

func (s *Session) handleFailure(cause error) {
	if s.isStopping() {
		return
	}
	_ = s.shutdown(cause)
}

// dispatchPacket updates the cached session/config state and fans a packet out
// to the single viewer. Non-keyframe packets are never queued while the viewer
// is waiting for a keyframe; a full queue resets the viewer to the next
// keyframe boundary and asks the device for a fresh keyframe.
func (s *Session) dispatchPacket(packet Packet) {
	var requestReset bool
	s.mu.Lock()
	switch {
	case packet.Session != nil:
		s.sessionInfo = *packet.Session
		s.haveSessionInfo = true
		if sub := s.subscriber; sub != nil && !sub.closed {
			sub.needKeyframe = true
			sub.needsConfig = true
			if !sub.enqueue(packet) {
				sub.resetForResync()
				requestReset = true
			}
		}
	case packet.Media != nil:
		media := packet.Media
		if media.Config {
			s.configPacket = append([]byte(nil), media.Payload...)
			if sub := s.subscriber; sub != nil && !sub.closed {
				if sub.enqueue(packet) {
					sub.needsConfig = false
				} else {
					sub.resetForResync()
					requestReset = true
				}
			}
			break
		}
		sub := s.subscriber
		if sub == nil || sub.closed {
			break
		}
		if sub.needKeyframe {
			if !media.KeyFrame {
				break
			}
			if sub.needsConfig && len(s.configPacket) > 0 {
				configCopy := &MediaPacket{Config: true, Payload: append([]byte(nil), s.configPacket...)}
				if !sub.enqueue(Packet{Media: configCopy}) {
					sub.resetForResync()
					requestReset = true
					break
				}
				sub.needsConfig = false
			}
			if !sub.enqueue(packet) {
				sub.resetForResync()
				requestReset = true
				break
			}
			sub.needKeyframe = false
			sub.needsConfig = false
			break
		}
		if !sub.enqueue(packet) {
			sub.resetForResync()
			requestReset = true
		}
	}
	s.mu.Unlock()
	if requestReset {
		_ = s.writeControlMessage(EncodeResetVideo())
	}
}

// Subscription is the single viewer's packet stream. Closing it tears down the
// session (viewer drop).
type Subscription struct {
	s            *Session
	ch           chan Packet
	audioCh      chan AudioPacket // never closed; the viewer loop ends via ch or Done
	statusCh     chan struct{}    // capacity 1, latest-wins audio status signal
	needKeyframe bool
	needsConfig  bool
	closed       bool
	closeOnce    sync.Once
	closeErr     error
}

func (sub *Subscription) enqueue(packet Packet) bool {
	select {
	case sub.ch <- packet:
		return true
	default:
		return false
	}
}

func (sub *Subscription) resetForResync() {
	for {
		select {
		case <-sub.ch:
		default:
			sub.needKeyframe = true
			sub.needsConfig = true
			if sub.s.haveSessionInfo {
				info := sub.s.sessionInfo
				sub.enqueue(Packet{Session: &info})
			}
			return
		}
	}
}

// enqueueAudio appends one raw chunk without blocking. When the queue is full it
// drops the oldest chunk and retries; only the producer sends, so the loop ends.
// It never touches needKeyframe or needsConfig, which are video-only state.
// Callers hold Session.mu.
func (sub *Subscription) enqueueAudio(pkt AudioPacket) {
	if sub.audioCh == nil {
		return
	}
	for {
		select {
		case sub.audioCh <- pkt:
			return
		default:
		}
		select {
		case <-sub.audioCh:
		default:
		}
	}
}

// AudioPackets returns the viewer's raw audio queue. It is not closed when the
// viewer ends; the viewer loop exits through Packets or Done.
func (sub *Subscription) AudioPackets() <-chan AudioPacket { return sub.audioCh }

// AudioStatusChanged signals that AudioStatus changed since the last receive.
// Signals coalesce, so a receiver must read AudioStatus for the current value.
func (sub *Subscription) AudioStatusChanged() <-chan struct{} { return sub.statusCh }

// Packets returns the viewer's packet channel. It is closed when the
// subscription is replaced/closed or the session stops.
func (sub *Subscription) Packets() <-chan Packet { return sub.ch }

// Close closes the viewer subscription and tears down the session: active
// pointers are released, sockets/process/tunnel/jar are cleaned up, and the
// manager drops the session. Calling Close after a replacement is a no-op.
func (sub *Subscription) Close() error {
	if sub == nil || sub.s == nil {
		return nil
	}
	sub.closeOnce.Do(func() {
		sub.closeErr = sub.s.subscriptionClosed(sub)
	})
	return sub.closeErr
}

func (s *Session) subscriptionClosed(sub *Subscription) error {
	s.mu.Lock()
	if sub.closed {
		s.mu.Unlock()
		return nil
	}
	sub.closed = true
	if s.subscriber == sub {
		s.subscriber = nil
	}
	close(sub.ch)
	s.mu.Unlock()
	return s.shutdown(nil)
}

// Subscribe installs a new single viewer subscription, replacing any previous
// one. The cached SPS/PPS config packet is replayed to the new viewer, which
// then starts at the next keyframe; RESET_VIDEO asks the encoder for one.
func (s *Session) Subscribe() (*Subscription, error) {
	s.mu.Lock()
	if s.state != SessionStateStreaming || s.stopping {
		err := s.err
		s.mu.Unlock()
		if err == nil {
			err = ErrSessionStopped
		}
		return nil, err
	}
	if s.viewerTimer != nil {
		s.viewerTimer.Stop()
		s.viewerTimer = nil
	}
	if old := s.subscriber; old != nil && !old.closed {
		old.closed = true
		close(old.ch)
	}
	sub := &Subscription{
		s:            s,
		ch:           make(chan Packet, subscriberQueueSize),
		audioCh:      make(chan AudioPacket, audioSubscriberQueueSize),
		statusCh:     make(chan struct{}, 1),
		needKeyframe: true,
		needsConfig:  true,
	}
	if len(s.configPacket) > 0 {
		configCopy := &MediaPacket{Config: true, Payload: append([]byte(nil), s.configPacket...)}
		if sub.enqueue(Packet{Media: configCopy}) {
			sub.needsConfig = false
		}
	}
	s.subscriber = sub
	if s.audioKnown {
		notifyAudioStatus(sub)
	}
	s.mu.Unlock()

	_ = s.writeControlMessage(EncodeResetVideo())
	return sub, nil
}

// Stop tears down the session and waits for cleanup to finish.
func (s *Session) Stop() error {
	if s == nil {
		return nil
	}
	return s.shutdown(nil)
}

func (s *Session) shutdown(cause error) error {
	s.stopOnce.Do(func() {
		s.mu.Lock()
		s.stopping = true
		if s.viewerTimer != nil {
			s.viewerTimer.Stop()
			s.viewerTimer = nil
		}
		if cause != nil {
			s.err = cause
			s.state = SessionStateFailed
		} else {
			s.state = SessionStateStopped
		}
		s.mu.Unlock()

		s.cleanup()
		close(s.done)
		if s.manager != nil {
			s.manager.sessionClosed(s)
		}
	})
	<-s.done
	return s.Err()
}

func (s *Session) cleanup() {
	// Release every active pointer while the control socket is still open.
	_ = s.ReleaseAllPointers()

	s.mu.Lock()
	if sub := s.subscriber; sub != nil && !sub.closed {
		sub.closed = true
		close(sub.ch)
	}
	s.subscriber = nil
	s.mu.Unlock()

	if s.listener != nil {
		_ = s.listener.Close()
	}
	if s.videoConn != nil {
		_ = s.videoConn.Close()
	}
	if s.audioConn != nil {
		_ = s.audioConn.Close()
	}
	if s.controlConn != nil {
		_ = s.controlConn.Close()
	}

	if s.serverCancel != nil {
		s.serverCancel()
	}
	if s.serverProc != nil {
		_ = s.serverProc.Kill()
	}

	ctx, cancel := context.WithTimeout(context.Background(), cleanupTimeout)
	defer cancel()
	if s.serverAttempted {
		_ = s.ops.KillOwnServer(ctx, s.serial, s.scid)
	}
	if s.reverseAdded {
		if _, err := s.ops.ReverseRemove(ctx, s.serial, s.reverseSpec); err == nil {
			s.reverseAdded = false
		}
	}
	if s.jarPushed {
		_ = s.ops.RemoveFile(ctx, s.serial, s.deviceJarPath)
	}
}

// Serial returns the device serial this session belongs to.
func (s *Session) Serial() string { return s.serial }

// Scid returns the 8-hex session id used for the device jar and abstract socket.
func (s *Session) Scid() string { return s.scid }

// State returns the current lifecycle state.
func (s *Session) State() SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

// Err returns the terminal failure cause, if any.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Done closes after cleanup completes.
func (s *Session) Done() <-chan struct{} { return s.done }

// Handshake returns the device name and codec id reported on the video socket.
func (s *Session) Handshake() Handshake {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.handshake
}

// SessionInfo returns the latest video session size packet.
func (s *Session) SessionInfo() (SessionInfo, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionInfo, s.haveSessionInfo
}

// CachedConfig returns a copy of the latest SPS/PPS config payload, if seen.
func (s *Session) CachedConfig() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.configPacket) == 0 {
		return nil
	}
	return append([]byte(nil), s.configPacket...)
}

func checkScreenSize(info SessionInfo) error {
	if info.Width == 0 || info.Height == 0 {
		return errors.New("mobile: invalid video size")
	}
	if info.Width > 0xffff || info.Height > 0xffff {
		return fmt.Errorf("mobile: video size %dx%d exceeds the touch protocol limit", info.Width, info.Height)
	}
	return nil
}

func writeConn(conn net.Conn, raw []byte) error {
	if conn == nil {
		return ErrControlNotReady
	}
	_ = conn.SetWriteDeadline(time.Now().Add(controlWriteTimeout))
	n, err := conn.Write(raw)
	_ = conn.SetWriteDeadline(time.Time{})
	if err == nil && n != len(raw) {
		err = io.ErrShortWrite
	}
	if err != nil {
		return fmt.Errorf("mobile: write control message: %w", err)
	}
	return nil
}

func (s *Session) writeControlMessage(raw []byte) error {
	s.controlWriteMu.Lock()
	defer s.controlWriteMu.Unlock()
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return ErrSessionStopped
	}
	conn := s.controlConn
	s.mu.Unlock()
	return writeConn(conn, raw)
}

func (s *Session) sendWithSize(screenWidth, screenHeight int32, encode func(SessionInfo) ([]byte, error)) error {
	s.controlWriteMu.Lock()
	defer s.controlWriteMu.Unlock()
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return ErrSessionStopped
	}
	conn := s.controlConn
	info, haveInfo := s.sessionInfo, s.haveSessionInfo
	s.mu.Unlock()
	if conn == nil {
		return ErrControlNotReady
	}
	if !haveInfo {
		return ErrNoSessionInfo
	}
	if err := checkScreenSize(info); err != nil {
		return err
	}
	if int32(info.Width) != screenWidth || int32(info.Height) != screenHeight {
		return nil
	}
	raw, err := encode(info)
	if err != nil {
		return err
	}
	return writeConn(conn, raw)
}

// SendTouch injects one touch event. The client's screen size is validated
// against the current video size; stale DOWN/MOVE events are dropped like
// scrcpy's PositionMapper, while UP is always sent with the current size.
// Pointer ids are tracked here so ReleaseAllPointers can lift them on viewer
// drop or stop.
func (s *Session) SendTouch(action byte, pointerID int64, x, y, screenWidth, screenHeight int32, pressure float32, actionButton, buttons int32) error {
	s.controlWriteMu.Lock()
	defer s.controlWriteMu.Unlock()
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return ErrSessionStopped
	}
	conn := s.controlConn
	info, haveInfo := s.sessionInfo, s.haveSessionInfo
	state, active := s.activePointers[pointerID]
	s.mu.Unlock()
	if conn == nil {
		return ErrControlNotReady
	}
	if !haveInfo {
		return ErrNoSessionInfo
	}
	if err := checkScreenSize(info); err != nil {
		return err
	}
	stale := int32(info.Width) != screenWidth || int32(info.Height) != screenHeight
	if (action == TouchActionDown || action == TouchActionMove) && stale {
		return nil
	}
	switch action {
	case TouchActionDown:
		if active {
			return fmt.Errorf("%w: pointer %d", ErrPointerAlreadyDown, pointerID)
		}
	case TouchActionMove, TouchActionUp:
		if !active {
			return fmt.Errorf("%w: pointer %d", ErrPointerNotActive, pointerID)
		}
	}
	if action == TouchActionUp && stale {
		x, y = state.x, state.y
	}
	pos := Position{X: x, Y: y, ScreenWidth: uint16(info.Width), ScreenHeight: uint16(info.Height)}
	raw, err := EncodeInjectTouch(action, pointerID, pos, pressure, actionButton, buttons)
	if err != nil {
		return err
	}
	if err := writeConn(conn, raw); err != nil {
		return err
	}
	s.mu.Lock()
	switch action {
	case TouchActionDown, TouchActionMove:
		s.activePointers[pointerID] = pointerState{x: x, y: y, actionButton: actionButton, buttons: buttons}
	case TouchActionUp:
		delete(s.activePointers, pointerID)
	}
	s.mu.Unlock()
	return nil
}

// ReleaseAllPointers sends UP for every active touch pointer (sorted by id)
// using the latest video size. It is used on viewer drop and stop cleanup.
func (s *Session) ReleaseAllPointers() error {
	s.controlWriteMu.Lock()
	defer s.controlWriteMu.Unlock()
	s.mu.Lock()
	if len(s.activePointers) == 0 {
		s.mu.Unlock()
		return nil
	}
	conn := s.controlConn
	info, haveInfo := s.sessionInfo, s.haveSessionInfo
	ids := make([]int64, 0, len(s.activePointers))
	states := make(map[int64]pointerState, len(s.activePointers))
	for id, state := range s.activePointers {
		ids = append(ids, id)
		states[id] = state
	}
	s.activePointers = make(map[int64]pointerState)
	s.mu.Unlock()
	if conn == nil {
		return ErrControlNotReady
	}
	if !haveInfo {
		return ErrNoSessionInfo
	}
	if err := checkScreenSize(info); err != nil {
		return err
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	var errs []error
	for _, id := range ids {
		state := states[id]
		pos := Position{X: state.x, Y: state.y, ScreenWidth: uint16(info.Width), ScreenHeight: uint16(info.Height)}
		raw, err := EncodeInjectTouch(TouchActionUp, id, pos, 0, 0, 0)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if err := writeConn(conn, raw); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SendKey injects a keycode event.
func (s *Session) SendKey(action byte, keycode int32, repeat uint32, metaState uint32) error {
	return s.writeControlMessage(EncodeInjectKeycode(action, keycode, repeat, metaState))
}

// SendText injects text into the focused field.
func (s *Session) SendText(text string) error {
	raw, err := EncodeInjectText(text)
	if err != nil {
		return err
	}
	return s.writeControlMessage(raw)
}

// SendScroll injects a scroll event at screen coordinates using the current
// video session size. Scrolls carrying a stale screen size are dropped.
func (s *Session) SendScroll(x, y, screenWidth, screenHeight int32, hScroll, vScroll float32, buttons int32) error {
	return s.sendWithSize(screenWidth, screenHeight, func(info SessionInfo) ([]byte, error) {
		pos := Position{X: x, Y: y, ScreenWidth: uint16(info.Width), ScreenHeight: uint16(info.Height)}
		return EncodeInjectScroll(pos, hScroll, vScroll, buttons)
	})
}

// BackOrScreenOn sends a back/screen-on action (KeyActionDown or KeyActionUp).
func (s *Session) BackOrScreenOn(action byte) error {
	return s.writeControlMessage(EncodeBackOrScreenOn(action))
}

// ResetVideo asks the device encoder for a new keyframe/config.
func (s *Session) ResetVideo() error {
	return s.writeControlMessage(EncodeResetVideo())
}

// ExpandNotificationPanel opens the notification shade.
func (s *Session) ExpandNotificationPanel() error {
	return s.writeControlMessage(EncodeExpandNotificationPanel())
}

// ExpandSettingsPanel opens the quick settings shade.
func (s *Session) ExpandSettingsPanel() error {
	return s.writeControlMessage(EncodeExpandSettingsPanel())
}

// CollapsePanels closes any open notification/settings shade.
func (s *Session) CollapsePanels() error {
	return s.writeControlMessage(EncodeCollapsePanels())
}

// SetDisplayPower turns the device display on or off.
func (s *Session) SetDisplayPower(on bool) error {
	return s.writeControlMessage(EncodeSetDisplayPower(on))
}

// RotateDevice rotates the device by one step.
func (s *Session) RotateDevice() error {
	return s.writeControlMessage(EncodeRotateDevice())
}
