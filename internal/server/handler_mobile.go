package server

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/mobile"
)

const (
	mobileJSONBodyLimit    = 4 * 1024
	mobileDevicesTimeout   = 15 * time.Second
	mobileWSMaxMessageSize = 64 * 1024
	mobileWSWriteTimeout   = 10 * time.Second
	mobileWSPingInterval   = 30 * time.Second
	mobileWSPongWait       = 60 * time.Second
	mobileMaxSerialLength  = 256
)

// mobileManager is the narrow Manager surface the routes need. The adapter
// below wraps *mobile.Manager so tests can substitute an in-memory manager.
type mobileManager interface {
	Start(ctx context.Context, serial string, opts mobile.StartOptions) (mobileSession, error)
	Get(serial string) mobileSession
	Stop(serial string) error
}

// mobileSession is the per-device session surface the routes need; the
// production adapter delegates to *mobile.Session.
type mobileSession interface {
	Serial() string
	State() mobile.SessionState
	Err() error
	Done() <-chan struct{}
	Handshake() mobile.Handshake
	SessionInfo() (mobile.SessionInfo, bool)
	AudioStatus() (mobile.AudioStatus, bool)
	Subscribe() (mobileSubscription, error)

	SendTouch(action byte, pointerID int64, x, y, screenWidth, screenHeight int32, pressure float32, actionButton, buttons int32) error
	SendKey(action byte, keycode int32, repeat uint32, metaState uint32) error
	SendText(text string) error
	SendScroll(x, y, screenWidth, screenHeight int32, hScroll, vScroll float32, buttons int32) error
	BackOrScreenOn(action byte) error
	ResetVideo() error
	ExpandNotificationPanel() error
	ExpandSettingsPanel() error
	CollapsePanels() error
	SetDisplayPower(on bool) error
	RotateDevice() error
}

// mobileSubscription is the single viewer stream returned by Subscribe.
type mobileSubscription interface {
	Packets() <-chan mobile.Packet
	AudioPackets() <-chan mobile.AudioPacket
	AudioStatusChanged() <-chan struct{}
	Close() error
}

type realMobileManager struct {
	m *mobile.Manager
}

func newMobileManagerAdapter(m *mobile.Manager) *realMobileManager {
	return &realMobileManager{m: m}
}

func (r *realMobileManager) Start(ctx context.Context, serial string, opts mobile.StartOptions) (mobileSession, error) {
	s, err := r.m.Start(ctx, serial, opts)
	if err != nil {
		return nil, err
	}
	return &realMobileSession{s: s}, nil
}

func (r *realMobileManager) Get(serial string) mobileSession {
	s := r.m.Get(serial)
	if s == nil {
		return nil
	}
	return &realMobileSession{s: s}
}

func (r *realMobileManager) Stop(serial string) error {
	return r.m.Stop(serial)
}

type realMobileSession struct {
	s *mobile.Session
}

func (r *realMobileSession) Serial() string                          { return r.s.Serial() }
func (r *realMobileSession) State() mobile.SessionState              { return r.s.State() }
func (r *realMobileSession) Err() error                              { return r.s.Err() }
func (r *realMobileSession) Done() <-chan struct{}                   { return r.s.Done() }
func (r *realMobileSession) Handshake() mobile.Handshake             { return r.s.Handshake() }
func (r *realMobileSession) SessionInfo() (mobile.SessionInfo, bool) { return r.s.SessionInfo() }
func (r *realMobileSession) AudioStatus() (mobile.AudioStatus, bool) { return r.s.AudioStatus() }
func (r *realMobileSession) SendTouch(action byte, pointerID int64, x, y, screenWidth, screenHeight int32, pressure float32, actionButton, buttons int32) error {
	return r.s.SendTouch(action, pointerID, x, y, screenWidth, screenHeight, pressure, actionButton, buttons)
}
func (r *realMobileSession) SendKey(action byte, keycode int32, repeat uint32, metaState uint32) error {
	return r.s.SendKey(action, keycode, repeat, metaState)
}
func (r *realMobileSession) SendText(text string) error { return r.s.SendText(text) }
func (r *realMobileSession) SendScroll(x, y, screenWidth, screenHeight int32, hScroll, vScroll float32, buttons int32) error {
	return r.s.SendScroll(x, y, screenWidth, screenHeight, hScroll, vScroll, buttons)
}
func (r *realMobileSession) BackOrScreenOn(action byte) error { return r.s.BackOrScreenOn(action) }
func (r *realMobileSession) ResetVideo() error                { return r.s.ResetVideo() }

func (r *realMobileSession) ExpandNotificationPanel() error {
	return r.s.ExpandNotificationPanel()
}

func (r *realMobileSession) ExpandSettingsPanel() error {
	return r.s.ExpandSettingsPanel()
}

func (r *realMobileSession) CollapsePanels() error {
	return r.s.CollapsePanels()
}

func (r *realMobileSession) SetDisplayPower(on bool) error {
	return r.s.SetDisplayPower(on)
}

func (r *realMobileSession) RotateDevice() error {
	return r.s.RotateDevice()
}

func (r *realMobileSession) Subscribe() (mobileSubscription, error) {
	sub, err := r.s.Subscribe()
	if err != nil {
		return nil, err
	}
	return &realMobileSubscription{sub: sub}, nil
}

type realMobileSubscription struct {
	sub *mobile.Subscription
}

func (r *realMobileSubscription) Packets() <-chan mobile.Packet { return r.sub.Packets() }

func (r *realMobileSubscription) AudioPackets() <-chan mobile.AudioPacket {
	return r.sub.AudioPackets()
}

func (r *realMobileSubscription) AudioStatusChanged() <-chan struct{} {
	return r.sub.AudioStatusChanged()
}
func (r *realMobileSubscription) Close() error { return r.sub.Close() }

// SetMobileOriginsProvider installs the allowlist of ocode's own origins used
// for mobile state-changing requests and WebSocket upgrades. Server.New sets
// it; call before serving. Nil fails closed.
func (h *Handler) SetMobileOriginsProvider(fn func() []string) {
	h.mobileOrigins = fn
}

// allowMobileRequest is the shared access gate for every mobile route: the
// terminal access policy (auth configured or loopback bind), no proxy-fronted
// request when authentication is off, and for state-changing calls/WS an exact
// match against ocode's configured origins.
func (h *Handler) allowMobileRequest(w http.ResponseWriter, r *http.Request, requireOrigin bool) bool {
	if !h.mobileAccessAllowed() {
		writeError(w, http.StatusForbidden, "mobile mirror requires server authentication or a loopback bind address")
		return false
	}
	if !h.terminalAuthConfigured && requestViaProxy(r) {
		writeError(w, http.StatusForbidden, "mobile mirror is not available through a proxy without authentication")
		return false
	}
	if requireOrigin && !h.mobileOriginAllowed(r) {
		writeError(w, http.StatusForbidden, "mobile mirror request origin not allowed")
		return false
	}
	return true
}

// canonicalOrigin normalizes an origin to scheme://host[:port] (lowercase host,
// explicit non-default port, IPv6 bracketed). It rejects empty, "null",
// userinfo, paths, queries and fragments.
func canonicalOrigin(raw string) (string, bool) {
	if raw == "" || raw == "null" {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return "", false
	}
	port := u.Port()
	if port == "" {
		if scheme == "http" {
			port = "80"
		} else {
			port = "443"
		}
	} else {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", false
		}
		port = strconv.Itoa(n)
	}
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		return scheme + "://" + hostForOrigin(host), true
	}
	return scheme + "://" + net.JoinHostPort(host, port), true
}

func hostForOrigin(host string) string {
	if strings.Contains(host, ":") {
		return "[" + host + "]"
	}
	return host
}

func (h *Handler) mobileOriginAllowed(r *http.Request) bool {
	origin, ok := canonicalOrigin(r.Header.Get("Origin"))
	if !ok || h.mobileOrigins == nil {
		return false
	}
	for _, allowed := range h.mobileOrigins() {
		if canonical, ok := canonicalOrigin(allowed); ok && canonical == origin {
			return true
		}
	}
	return false
}

// mobileOrigins returns ocode's own origins for the mobile gate: the local
// listen origin (loopback aliases for wildcard/loopback binds, plus https when
// local TLS is enabled) and the configured Tailscale HTTPS share origin.
// mobileAccessAllowed is separate from terminalAccessAllowed: the interactive
// terminal is Unix-only, but the mirror only needs adb and is available on
// every platform.
func (h *Handler) mobileAccessAllowed() bool {
	return h.terminalAuthConfigured || h.terminalLoopback
}

func (s *Server) mobileOrigins() []string {
	var origins []string
	if host, port, err := net.SplitHostPort(s.addr); err == nil && port != "" {
		trimmed := strings.Trim(host, "[]")
		loopback := trimmed == "" || trimmed == "0.0.0.0" || trimmed == "::" ||
			strings.EqualFold(trimmed, "localhost")
		if ip := net.ParseIP(trimmed); ip != nil && ip.IsLoopback() {
			loopback = true
		}
		hosts := []string{trimmed}
		if loopback {
			hosts = []string{"localhost", "127.0.0.1", "::1"}
		}
		schemes := []string{"http"}
		if s.localTLS != nil {
			schemes = append(schemes, "https")
		}
		for _, scheme := range schemes {
			for _, name := range hosts {
				origins = append(origins, scheme+"://"+net.JoinHostPort(name, port))
			}
		}
	}
	if s.tsShare != nil {
		if st := s.tsShare.status(); st.Running && st.URL != "" {
			// The share status reports the mount URL (e.g. .../desktop/); the
			// browser Origin is only scheme://host[:port].
			if u, err := url.Parse(st.URL); err == nil && u.Scheme != "" && u.Host != "" {
				origins = append(origins, u.Scheme+"://"+u.Host)
			}
		}
	}
	return origins
}

func validMobileSerial(serial string) bool {
	if serial == "" || len(serial) > mobileMaxSerialLength || strings.TrimSpace(serial) != serial || strings.HasPrefix(serial, "-") {
		return false
	}
	for _, r := range serial {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == ':', r == '[', r == ']':
		default:
			return false
		}
	}
	return true
}

func mobilePublicError(err error) string {
	switch {
	case errors.Is(err, mobile.ErrDeviceDisconnected):
		return "device disconnected"
	case errors.Is(err, mobile.ErrDeviceUnauthorized):
		return "device is unauthorized; accept the USB debugging prompt on the phone"
	case errors.Is(err, mobile.ErrDeviceOffline):
		return "device is offline"
	case errors.Is(err, mobile.ErrDeviceNoPermissions):
		return "device has no permissions; check udev permissions or reconnect the device"
	case errors.Is(err, mobile.ErrDeviceUnavailable):
		return "device is not ready"
	case errors.Is(err, mobile.ErrDeviceNotFound):
		return "device not found"
	case errors.Is(err, mobile.ErrADBNotFound):
		return "adb executable not found; install Android platform-tools and add adb to PATH (or set ANDROID_HOME/ANDROID_SDK_ROOT)"
	case errors.Is(err, mobile.ErrServerJarUnavailable):
		return "scrcpy server jar is not available in this build; run make prepare-mobile-assets and rebuild with -tags mobile_assets"
	case errors.Is(err, mobile.ErrServerStart):
		return "failed to start the mirror server on the device"
	case errors.Is(err, mobile.ErrADBCommand):
		return "adb command failed"
	case errors.Is(err, mobile.ErrUnexpectedCodec):
		return "device reported an unsupported video codec"
	case errors.Is(err, mobile.ErrExpectedSessionPacket):
		return "unexpected response from the device"
	case errors.Is(err, mobile.ErrSessionStopped):
		return "session stopped"
	case errors.Is(err, mobile.ErrPointerAlreadyDown):
		return "touch pointer is already down"
	case errors.Is(err, mobile.ErrPointerNotActive):
		return "touch pointer is not active"
	case errors.Is(err, mobile.ErrNoSessionInfo):
		return "video size is not available yet"
	case errors.Is(err, mobile.ErrControlNotReady):
		return "control channel is not ready"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "mobile session cancelled"
	default:
		return "mobile session failed"
	}
}

func mobileStartErrorStatus(err error) (int, string) {
	switch {
	case errors.Is(err, mobile.ErrSessionExists):
		return http.StatusConflict, "a mobile session is already active for this device"
	case errors.Is(err, mobile.ErrDeviceNotFound):
		return http.StatusNotFound, mobilePublicError(err)
	case errors.Is(err, mobile.ErrDeviceUnauthorized),
		errors.Is(err, mobile.ErrDeviceOffline),
		errors.Is(err, mobile.ErrDeviceNoPermissions),
		errors.Is(err, mobile.ErrDeviceUnavailable):
		return http.StatusConflict, mobilePublicError(err)
	case errors.Is(err, mobile.ErrADBNotFound),
		errors.Is(err, mobile.ErrServerJarUnavailable),
		errors.Is(err, mobile.ErrServerStart),
		errors.Is(err, mobile.ErrADBCommand),
		errors.Is(err, mobile.ErrUnexpectedCodec),
		errors.Is(err, mobile.ErrExpectedSessionPacket):
		return http.StatusServiceUnavailable, mobilePublicError(err)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return http.StatusServiceUnavailable, "mobile session start was cancelled"
	default:
		return http.StatusInternalServerError, "failed to start mobile session"
	}
}

func decodeStrictJSON(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func decodeMobileJSONBody(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, mobileJSONBodyLimit)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		return err
	}
	return decodeStrictJSON(data, v)
}

type mobileDeviceDTO struct {
	Serial  string `json:"serial"`
	State   string `json:"state"`
	Model   string `json:"model,omitempty"`
	Product string `json:"product,omitempty"`
	Device  string `json:"device,omitempty"`
	USB     bool   `json:"usb,omitempty"`
}

type mobileDevicesResponse struct {
	Devices []mobileDeviceDTO `json:"devices"`
}

// HandleMobileDevices lists devices attached to this machine.
func (h *Handler) HandleMobileDevices(w http.ResponseWriter, r *http.Request) {
	if !h.allowMobileRequest(w, r, false) {
		return
	}
	if h.mobileListDevices == nil {
		writeError(w, http.StatusServiceUnavailable, "mobile mirroring is not available")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), mobileDevicesTimeout)
	defer cancel()
	devices, err := h.mobileListDevices(ctx)
	if err != nil {
		log.Printf("mobile: list devices: %v", err)
		status := http.StatusInternalServerError
		if errors.Is(err, mobile.ErrADBNotFound) || errors.Is(err, mobile.ErrADBCommand) {
			status = http.StatusServiceUnavailable
		}
		writeError(w, status, mobilePublicError(err))
		return
	}
	sort.Slice(devices, func(i, j int) bool { return devices[i].Serial < devices[j].Serial })
	out := mobileDevicesResponse{Devices: make([]mobileDeviceDTO, 0, len(devices))}
	for _, d := range devices {
		out.Devices = append(out.Devices, mobileDeviceDTO{
			Serial:  d.Serial,
			State:   d.State,
			Model:   d.Model,
			Product: d.Product,
			Device:  d.Device,
			USB:     d.USB,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

type mobileStartSessionRequest struct {
	Serial *string `json:"serial"`
}

type mobileStartSessionResponse struct {
	SessionID string `json:"session_id"`
}

// HandleMobileStartSession starts a mirror session for one device serial.
func (h *Handler) HandleMobileStartSession(w http.ResponseWriter, r *http.Request) {
	if !h.allowMobileRequest(w, r, true) {
		return
	}
	var req mobileStartSessionRequest
	if err := decodeMobileJSONBody(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Serial == nil || !validMobileSerial(*req.Serial) {
		writeError(w, http.StatusBadRequest, "invalid device serial")
		return
	}
	if h.mobileManager == nil {
		writeError(w, http.StatusServiceUnavailable, "mobile mirroring is not available")
		return
	}
	serial := *req.Serial
	// No Handler.mu here: Start performs adb and device I/O and may take seconds.
	if _, err := h.mobileManager.Start(r.Context(), serial, mobile.StartOptions{}); err != nil {
		status, msg := mobileStartErrorStatus(err)
		if status >= http.StatusInternalServerError {
			log.Printf("mobile: start session %q: %v", serial, err)
		} else {
			log.Printf("mobile: start session %q rejected: %s", serial, msg)
		}
		writeError(w, status, msg)
		return
	}
	writeJSON(w, http.StatusOK, mobileStartSessionResponse{SessionID: serial})
}

// HandleMobileStopSession stops the session for the serial in the path.
// Unknown sessions return 404; a repeated delete after cleanup also returns 404.
func (h *Handler) HandleMobileStopSession(w http.ResponseWriter, r *http.Request) {
	if !h.allowMobileRequest(w, r, true) {
		return
	}
	serial := r.PathValue("id")
	if h.mobileManager == nil || !validMobileSerial(serial) || h.mobileManager.Get(serial) == nil {
		writeError(w, http.StatusNotFound, "mobile session not found")
		return
	}
	if err := h.mobileManager.Stop(serial); err != nil && h.mobileManager.Get(serial) != nil {
		log.Printf("mobile: stop session %q: %v", serial, err)
		writeError(w, http.StatusServiceUnavailable, "failed to stop mobile session")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}

type mobileSessionStateDTO struct {
	SessionID string `json:"session_id"`
	Serial    string `json:"serial"`
	Width     uint32 `json:"width"`
	Height    uint32 `json:"height"`
	Codec     string `json:"codec"`
	Active    bool   `json:"active"`
	Error     string `json:"error,omitempty"`
}

// HandleMobileSessionState reports the live session metadata for a serial.
func (h *Handler) HandleMobileSessionState(w http.ResponseWriter, r *http.Request) {
	if !h.allowMobileRequest(w, r, false) {
		return
	}
	serial := r.PathValue("id")
	if h.mobileManager == nil || !validMobileSerial(serial) {
		writeError(w, http.StatusNotFound, "mobile session not found")
		return
	}
	sess := h.mobileManager.Get(serial)
	if sess == nil {
		writeError(w, http.StatusNotFound, "mobile session not found")
		return
	}
	state := mobileSessionStateDTO{
		SessionID: serial,
		Serial:    sess.Serial(),
		Codec:     mobileCodecName(sess.Handshake()),
		Active:    sess.State() == mobile.SessionStateStreaming,
	}
	if info, ok := sess.SessionInfo(); ok {
		state.Width = info.Width
		state.Height = info.Height
	}
	if err := sess.Err(); err != nil {
		state.Error = mobilePublicError(err)
	}
	writeJSON(w, http.StatusOK, state)
}

func mobileCodecName(h mobile.Handshake) string {
	switch h.CodecID {
	case mobile.CodecIDH265:
		return "h265"
	case mobile.CodecIDAV1:
		return "av1"
	case mobile.CodecIDVP8:
		return "vp8"
	case mobile.CodecIDVP9:
		return "vp9"
	default:
		return "h264"
	}
}

type mobileVideoMetaMessage struct {
	Type          string `json:"type"`
	Codec         string `json:"codec"`
	Width         uint32 `json:"width"`
	Height        uint32 `json:"height"`
	SessionCount  int    `json:"sessionCount"`
	ClientResized bool   `json:"clientResized"`
}

type mobileErrorServerMessage struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type mobileClosedServerMessage struct {
	Type   string `json:"type"`
	Reason string `json:"reason"`
}

// HandleMobileStream relays the scrcpy video packets (binary) and JSON control
// messages for one session. Exactly one viewer is active per session: a newer
// upgrade replaces the old one, whose socket receives a closed frame.
func (h *Handler) HandleMobileStream(w http.ResponseWriter, r *http.Request) {
	if !h.allowMobileRequest(w, r, true) {
		return
	}
	serial := r.PathValue("id")
	if h.mobileManager == nil || !validMobileSerial(serial) {
		writeError(w, http.StatusNotFound, "mobile session not found")
		return
	}
	sess := h.mobileManager.Get(serial)
	if sess == nil {
		writeError(w, http.StatusNotFound, "mobile session not found")
		return
	}
	if sess.State() != mobile.SessionStateStreaming {
		writeError(w, http.StatusConflict, "mobile session is not streaming")
		return
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize:  4096,
		WriteBufferSize: 4096,
		CheckOrigin:     func(r *http.Request) bool { return h.mobileOriginAllowed(r) },
	}
	conn, err := upgrader.Upgrade(w, r, terminalUpgradeRespHeader(r))
	if err != nil {
		log.Printf("mobile: websocket upgrade for %q failed: %v", serial, err)
		return
	}
	h.serveMobileStream(conn, sess)
}

type mobileWSIO struct {
	conn     *websocket.Conn
	sess     mobileSession
	sub      mobileSubscription
	errCh    chan string
	readDone chan struct{}
}

// mobileAudioStatusMessage is a JSON text frame: {"type":"audio_status", ...}.
// Available is true only for raw PCM; then sampleRate, channels and format
// describe the binary audio frames that follow. Otherwise message says why.
type mobileAudioStatusMessage struct {
	Type       string `json:"type"`
	Available  bool   `json:"available"`
	Codec      string `json:"codec,omitempty"`
	SampleRate int    `json:"sampleRate,omitempty"`
	Channels   int    `json:"channels,omitempty"`
	Format     string `json:"format,omitempty"`
	Message    string `json:"message,omitempty"`
}

func buildMobileAudioStatus(st mobile.AudioStatus) mobileAudioStatusMessage {
	return mobileAudioStatusMessage{
		Type:       "audio_status",
		Available:  st.Available,
		Codec:      st.Codec,
		SampleRate: st.SampleRate,
		Channels:   st.Channels,
		Format:     st.Format,
		Message:    st.Message,
	}
}

// encodeMobileAudioPacket builds one binary audio frame: the 12-byte media
// header shape with bit 63 (mobile.AudioFrameFlag) set, then the big-endian
// u32 payload size, then the raw PCM payload (s16le, see AudioStatus). Video
// frames never set bit 63, so a first byte >= 0x80 means audio.
func encodeMobileAudioPacket(pkt mobile.AudioPacket) []byte {
	out := make([]byte, mobile.PacketHeaderSize+len(pkt.Payload))
	flags := mobile.AudioFrameFlag | (uint64(pkt.PTS) & mobile.PacketPTSMask)
	binary.BigEndian.PutUint64(out[0:8], flags)
	binary.BigEndian.PutUint32(out[8:12], uint32(len(pkt.Payload)))
	copy(out[mobile.PacketHeaderSize:], pkt.Payload)
	return out
}

func buildMobileVideoMeta(sess mobileSession, info mobile.SessionInfo) mobileVideoMetaMessage {
	return mobileVideoMetaMessage{
		Type:          "video_meta",
		Codec:         mobileCodecName(sess.Handshake()),
		Width:         info.Width,
		Height:        info.Height,
		SessionCount:  1,
		ClientResized: info.ClientResized,
	}
}

func encodeMobileMediaPacket(media *mobile.MediaPacket) []byte {
	flags := uint64(media.PTS) & mobile.PacketPTSMask
	if media.Config {
		flags |= mobile.PacketFlagConfig
	}
	if media.KeyFrame {
		flags |= mobile.PacketFlagKeyFrame
	}
	out := make([]byte, mobile.PacketHeaderSize+len(media.Payload))
	binary.BigEndian.PutUint64(out[0:8], flags)
	binary.BigEndian.PutUint32(out[8:12], uint32(len(media.Payload)))
	copy(out[mobile.PacketHeaderSize:], media.Payload)
	return out
}

func mobileClosedReason(sess mobileSession) string {
	if sess.State() == mobile.SessionStateStreaming {
		return "replaced by another viewer"
	}
	if err := sess.Err(); err != nil {
		return mobilePublicError(err)
	}
	if sess.State() == mobile.SessionStateFailed {
		return "session failed"
	}
	return "session stopped"
}

func (ws *mobileWSIO) writeMessage(messageType int, data []byte) error {
	if err := ws.conn.SetWriteDeadline(time.Now().Add(mobileWSWriteTimeout)); err != nil {
		return err
	}
	return ws.conn.WriteMessage(messageType, data)
}

func (ws *mobileWSIO) writeJSON(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return ws.writeMessage(websocket.TextMessage, data)
}

func (ws *mobileWSIO) pushError(msg string) {
	select {
	case ws.errCh <- msg:
	default:
	}
}

func (ws *mobileWSIO) readLoop() {
	defer close(ws.readDone)
	for {
		messageType, data, err := ws.conn.ReadMessage()
		if err != nil {
			return
		}
		if messageType != websocket.TextMessage {
			ws.pushError("only JSON text control messages are accepted")
			continue
		}
		if err := dispatchMobileControl(ws.sess, data); err != nil {
			ws.pushError(err.Error())
		}
	}
}

func (h *Handler) serveMobileStream(conn *websocket.Conn, sess mobileSession) {
	sub, err := sess.Subscribe()
	if err != nil {
		b, _ := json.Marshal(mobileErrorServerMessage{Type: "error", Message: mobilePublicError(err)})
		_ = conn.SetWriteDeadline(time.Now().Add(mobileWSWriteTimeout))
		_ = conn.WriteMessage(websocket.TextMessage, b)
		_ = conn.Close()
		return
	}

	ws := &mobileWSIO{
		conn:     conn,
		sess:     sess,
		sub:      sub,
		errCh:    make(chan string, 32),
		readDone: make(chan struct{}),
	}
	defer func() {
		_ = conn.Close()
		<-ws.readDone
		// Subscription.Close is the single teardown owner: for the active
		// viewer it releases active pointers and shuts the session down; after
		// a replacement it is a no-op, so an old viewer cannot release the new
		// viewer's pointers.
		_ = sub.Close()
	}()

	conn.SetReadLimit(mobileWSMaxMessageSize)
	_ = conn.SetReadDeadline(time.Now().Add(mobileWSPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(mobileWSPongWait))
	})
	crashguard.Go(ws.readLoop)

	if info, ok := sess.SessionInfo(); ok {
		if err := ws.writeJSON(buildMobileVideoMeta(sess, info)); err != nil {
			return
		}
	}

	// The audio status is written once per distinct value, and always before an
	// audio frame that follows it. Only this loop writes to the socket.
	var lastAudio mobile.AudioStatus
	audioSent := false
	sendAudioStatus := func() error {
		st, known := sess.AudioStatus()
		if !known || (audioSent && st == lastAudio) {
			return nil
		}
		if err := ws.writeJSON(buildMobileAudioStatus(st)); err != nil {
			return err
		}
		lastAudio, audioSent = st, true
		return nil
	}
	if err := sendAudioStatus(); err != nil {
		return
	}

	ticker := time.NewTicker(mobileWSPingInterval)
	defer ticker.Stop()
	for {
		select {
		case pkt, ok := <-sub.Packets():
			if !ok {
				_ = ws.writeJSON(mobileClosedServerMessage{Type: "closed", Reason: mobileClosedReason(sess)})
				return
			}
			switch {
			case pkt.Session != nil:
				if err := ws.writeJSON(buildMobileVideoMeta(sess, *pkt.Session)); err != nil {
					return
				}
			case pkt.Media != nil:
				if err := ws.writeMessage(websocket.BinaryMessage, encodeMobileMediaPacket(pkt.Media)); err != nil {
					return
				}
			}
		case <-sess.Done():
			_ = ws.writeJSON(mobileClosedServerMessage{Type: "closed", Reason: mobileClosedReason(sess)})
			return
		case pkt := <-sub.AudioPackets():
			if err := sendAudioStatus(); err != nil {
				return
			}
			// After available:false the client must not receive more audio, even
			// for chunks still queued when the stream ended.
			if !audioSent || !lastAudio.Available {
				continue
			}
			if err := ws.writeMessage(websocket.BinaryMessage, encodeMobileAudioPacket(pkt)); err != nil {
				return
			}
		case <-sub.AudioStatusChanged():
			if err := sendAudioStatus(); err != nil {
				return
			}
		case msg := <-ws.errCh:
			if err := ws.writeJSON(mobileErrorServerMessage{Type: "error", Message: msg}); err != nil {
				return
			}
		case <-ws.readDone:
			return
		case <-ticker.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(mobileWSWriteTimeout)); err != nil {
				return
			}
		}
	}
}

func decodeOptionalJSONInt(raw json.RawMessage, name string, min, max int64) (int64, bool, error) {
	if len(raw) == 0 {
		return 0, false, nil
	}
	if string(bytes.TrimSpace(raw)) == "null" {
		return 0, false, fmt.Errorf("%s must be an integer", name)
	}
	var v int64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, false, fmt.Errorf("%s must be an integer", name)
	}
	if v < min || v > max {
		return 0, false, fmt.Errorf("%s is out of range", name)
	}
	return v, true, nil
}

func decodeOptionalJSONFloat(raw json.RawMessage, name string) (float64, bool, error) {
	if len(raw) == 0 {
		return 0, false, nil
	}
	if string(bytes.TrimSpace(raw)) == "null" {
		return 0, false, fmt.Errorf("%s must be a number", name)
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, false, fmt.Errorf("%s must be a number", name)
	}
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false, fmt.Errorf("%s must be finite", name)
	}
	return v, true, nil
}

func dispatchMobileControl(sess mobileSession, data []byte) error {
	var head struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return errors.New("invalid control message: malformed JSON")
	}
	switch head.Type {
	case "touch":
		return handleMobileTouch(sess, data)
	case "scroll":
		return handleMobileScroll(sess, data)
	case "keycode":
		return handleMobileKeycode(sess, data)
	case "text":
		return handleMobileText(sess, data)
	case "back_or_screen_on":
		return handleMobileBackOrScreenOn(sess, data)
	case "panel":
		return handleMobilePanel(sess, data)
	case "collapse_panels":
		return handleMobileNoArgs(sess, data, "collapse_panels", sess.CollapsePanels)
	case "set_power":
		return handleMobileSetPower(sess, data)
	case "rotate":
		return handleMobileNoArgs(sess, data, "rotate", sess.RotateDevice)
	case "reset_video":
		return handleMobileNoArgs(sess, data, "reset_video", sess.ResetVideo)
	case "":
		return errors.New("invalid control message: missing type")
	default:
		return errors.New("unsupported control message type")
	}
}

func mobileControlResult(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(mobilePublicError(err))
}

type mobileTouchMessage struct {
	Type         string          `json:"type"`
	Action       *int            `json:"action"`
	PointerID    *int64          `json:"pointerId"`
	X            *int32          `json:"x"`
	Y            *int32          `json:"y"`
	ScreenWidth  *int            `json:"screenWidth"`
	ScreenHeight *int            `json:"screenHeight"`
	Pressure     json.RawMessage `json:"pressure"`
}

func handleMobileTouch(sess mobileSession, data []byte) error {
	var msg mobileTouchMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid touch message: %v", err)
	}
	if msg.Action == nil || msg.PointerID == nil || msg.X == nil || msg.Y == nil ||
		msg.ScreenWidth == nil || msg.ScreenHeight == nil {
		return errors.New("invalid touch message: missing required field")
	}
	action := *msg.Action
	if action != int(mobile.TouchActionDown) && action != int(mobile.TouchActionUp) && action != int(mobile.TouchActionMove) {
		return errors.New("invalid touch message: action must be 0, 1 or 2")
	}
	if *msg.PointerID < 0 {
		return errors.New("invalid touch message: pointerId must be non-negative")
	}
	if *msg.X < 0 || *msg.Y < 0 {
		return errors.New("invalid touch message: coordinates must be non-negative")
	}
	if *msg.ScreenWidth <= 0 || *msg.ScreenWidth > math.MaxUint16 || *msg.ScreenHeight <= 0 || *msg.ScreenHeight > math.MaxUint16 {
		return errors.New("invalid touch message: screen size must be between 1 and 65535")
	}
	var pressure float64
	if action == int(mobile.TouchActionUp) {
		pressure = 0
	} else {
		pressure = 1
	}
	if v, present, err := decodeOptionalJSONFloat(msg.Pressure, "pressure"); err != nil {
		return fmt.Errorf("invalid touch message: %v", err)
	} else if present {
		if v < 0 || v > 1 {
			return errors.New("invalid touch message: pressure must be between 0 and 1")
		}
		if action == int(mobile.TouchActionUp) && v != 0 {
			return errors.New("invalid touch message: pressure must be 0 on touch up")
		}
		pressure = v
	}
	if err := sess.SendTouch(byte(action), *msg.PointerID, *msg.X, *msg.Y, int32(*msg.ScreenWidth), int32(*msg.ScreenHeight), float32(pressure), 0, 0); err != nil {
		return mobileControlResult(err)
	}
	return nil
}

type mobileScrollMessage struct {
	Type         string          `json:"type"`
	X            *int32          `json:"x"`
	Y            *int32          `json:"y"`
	ScreenWidth  *int            `json:"screenWidth"`
	ScreenHeight *int            `json:"screenHeight"`
	HScroll      *float64        `json:"hScroll"`
	VScroll      *float64        `json:"vScroll"`
	Buttons      json.RawMessage `json:"buttons"`
}

func handleMobileScroll(sess mobileSession, data []byte) error {
	var msg mobileScrollMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid scroll message: %v", err)
	}
	if msg.X == nil || msg.Y == nil || msg.ScreenWidth == nil || msg.ScreenHeight == nil || msg.HScroll == nil || msg.VScroll == nil {
		return errors.New("invalid scroll message: missing required field")
	}
	if *msg.X < 0 || *msg.Y < 0 {
		return errors.New("invalid scroll message: coordinates must be non-negative")
	}
	if *msg.ScreenWidth <= 0 || *msg.ScreenWidth > math.MaxUint16 || *msg.ScreenHeight <= 0 || *msg.ScreenHeight > math.MaxUint16 {
		return errors.New("invalid scroll message: screen size must be between 1 and 65535")
	}
	if math.IsNaN(*msg.HScroll) || math.IsInf(*msg.HScroll, 0) || math.IsNaN(*msg.VScroll) || math.IsInf(*msg.VScroll, 0) {
		return errors.New("invalid scroll message: scroll values must be finite")
	}
	if math.Abs(*msg.HScroll) > math.MaxFloat32 || math.Abs(*msg.VScroll) > math.MaxFloat32 {
		return errors.New("invalid scroll message: scroll values are out of range")
	}
	buttons, _, err := decodeOptionalJSONInt(msg.Buttons, "buttons", 0, math.MaxInt32)
	if err != nil {
		return fmt.Errorf("invalid scroll message: %v", err)
	}
	if err := sess.SendScroll(*msg.X, *msg.Y, int32(*msg.ScreenWidth), int32(*msg.ScreenHeight), float32(*msg.HScroll), float32(*msg.VScroll), int32(buttons)); err != nil {
		return mobileControlResult(err)
	}
	return nil
}

type mobileKeycodeMessage struct {
	Type      string          `json:"type"`
	Action    *int            `json:"action"`
	Keycode   *int32          `json:"keycode"`
	Repeat    json.RawMessage `json:"repeat"`
	MetaState json.RawMessage `json:"metaState"`
}

func handleMobileKeycode(sess mobileSession, data []byte) error {
	var msg mobileKeycodeMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid keycode message: %v", err)
	}
	if msg.Action == nil || msg.Keycode == nil {
		return errors.New("invalid keycode message: missing required field")
	}
	action := *msg.Action
	if action != int(mobile.KeyActionDown) && action != int(mobile.KeyActionUp) {
		return errors.New("invalid keycode message: action must be 0 or 1")
	}
	if *msg.Keycode < 0 {
		return errors.New("invalid keycode message: keycode must be non-negative")
	}
	repeat, _, err := decodeOptionalJSONInt(msg.Repeat, "repeat", 0, math.MaxUint32)
	if err != nil {
		return fmt.Errorf("invalid keycode message: %v", err)
	}
	metaState, _, err := decodeOptionalJSONInt(msg.MetaState, "metaState", 0, math.MaxUint32)
	if err != nil {
		return fmt.Errorf("invalid keycode message: %v", err)
	}
	if err := sess.SendKey(byte(action), *msg.Keycode, uint32(repeat), uint32(metaState)); err != nil {
		return mobileControlResult(err)
	}
	return nil
}

type mobileTextMessage struct {
	Type string  `json:"type"`
	Text *string `json:"text"`
}

func handleMobileText(sess mobileSession, data []byte) error {
	var msg mobileTextMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid text message: %v", err)
	}
	if msg.Text == nil {
		return errors.New("invalid text message: missing text")
	}
	if len(*msg.Text) > mobile.InjectTextMaxLength {
		return fmt.Errorf("invalid text message: text exceeds %d bytes", mobile.InjectTextMaxLength)
	}
	if err := sess.SendText(*msg.Text); err != nil {
		return mobileControlResult(err)
	}
	return nil
}

type mobileActionMessage struct {
	Type   string `json:"type"`
	Action *int   `json:"action"`
}

func handleMobileBackOrScreenOn(sess mobileSession, data []byte) error {
	var msg mobileActionMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid back_or_screen_on message: %v", err)
	}
	if msg.Action == nil {
		return errors.New("invalid back_or_screen_on message: missing action")
	}
	action := *msg.Action
	if action != int(mobile.KeyActionDown) && action != int(mobile.KeyActionUp) {
		return errors.New("invalid back_or_screen_on message: action must be 0 or 1")
	}
	if err := sess.BackOrScreenOn(byte(action)); err != nil {
		return mobileControlResult(err)
	}
	return nil
}

type mobilePanelMessage struct {
	Type  string  `json:"type"`
	Panel *string `json:"panel"`
}

func handleMobilePanel(sess mobileSession, data []byte) error {
	var msg mobilePanelMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid panel message: %v", err)
	}
	if msg.Panel == nil {
		return errors.New("invalid panel message: missing panel")
	}
	var err error
	switch *msg.Panel {
	case "notifications":
		err = sess.ExpandNotificationPanel()
	case "settings":
		err = sess.ExpandSettingsPanel()
	default:
		return errors.New("invalid panel message: panel must be notifications or settings")
	}
	if err != nil {
		return mobileControlResult(err)
	}
	return nil
}

type mobileSetPowerMessage struct {
	Type string `json:"type"`
	On   *bool  `json:"on"`
}

func handleMobileSetPower(sess mobileSession, data []byte) error {
	var msg mobileSetPowerMessage
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid set_power message: %v", err)
	}
	if msg.On == nil {
		return errors.New("invalid set_power message: missing on")
	}
	if err := sess.SetDisplayPower(*msg.On); err != nil {
		return mobileControlResult(err)
	}
	return nil
}

func handleMobileNoArgs(sess mobileSession, data []byte, msgType string, call func() error) error {
	var msg struct {
		Type string `json:"type"`
	}
	if err := decodeStrictJSON(data, &msg); err != nil {
		return fmt.Errorf("invalid %s message: %v", msgType, err)
	}
	if msg.Type != msgType {
		return fmt.Errorf("invalid %s message", msgType)
	}
	if err := call(); err != nil {
		return mobileControlResult(err)
	}
	return nil
}
