package peerctl

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/paths"
)

// Host is what one ocode process exposes. Implementations must be safe to call
// from the socket's goroutines. Queue receives text already marked with
// ExternalMessage, and from for the host's own notice.
type Host interface {
	Sessions() ([]SessionInfo, error)
	Info(id string) (SessionInfo, error)
	Ask(ctx context.Context, id, from, question string) (string, error)
	Queue(id, from, markedText string) error
	Stop(id, from string) error
	Pause(id, from string) error
	Resume(id, from string) error
	// Browser runs one allowlisted browser action through the session's own
	// tool path and permission asker. Dispatch has already checked the target.
	Browser(ctx context.Context, id string, call BrowserCall) (string, error)
}

// ToolHost is implemented by a Host that serves OpTool calls. The first
// registered host that implements it answers; a socket with none replies
// NoToolHostError. The implementation owns the tool allowlist and every
// argument check, because dispatch does not look at the session.
type ToolHost interface {
	CallTool(ctx context.Context, from, tool string, args json.RawMessage) (string, error)
}

// RemoteHost is implemented by a Host that lists and messages the sessions of
// remote hosts it already has connected. Only the server host implements it.
// The remote ops are separate from the local ones (Sessions, owner) so a slow
// remote host can never hide or delay a local session.
//
// RemoteSessions returns one row per remote session and a note per remote host
// that has no listing. RemoteQueue delivers markedText (already framed by
// ExternalMessage) to one remote session, and never dials a host that is not
// connected.
//
// RemoteStop, RemotePause and RemoteResume act on one remote session, as the
// host's own server does (cancel, peer-pause, peer-resume). from is the
// requester's validated name. Like RemoteQueue, none of them dials a host.
type RemoteHost interface {
	RemoteSessions(ctx context.Context) ([]RemoteSession, []RemoteNote, error)
	RemoteQueue(ctx context.Context, host, id, markedText string) error
	RemoteStop(ctx context.Context, host, id, from string) error
	RemotePause(ctx context.Context, host, id, from string) error
	RemoteResume(ctx context.Context, host, id, from string) error
}

const (
	readDeadline  = 5 * time.Second
	writeDeadline = 5 * time.Second
	waitPoll      = 500 * time.Millisecond
	maxRequest    = 256 * 1024
)

// socketDirOverride replaces paths.PeersDir in tests.
var socketDirOverride string

// SetDirForTest points the socket directory at dir (test only).
func SetDirForTest(dir string) { socketDirOverride = dir }

// Dir returns the socket directory.
func Dir() (string, error) {
	if socketDirOverride != "" {
		return socketDirOverride, nil
	}
	return paths.PeersDir()
}

// registry is the process-wide set of hosts behind this process's one socket.
// A TUI that also runs the embedded /rc server registers two hosts; each owns
// its own sessions.
var registry struct {
	mu    sync.Mutex
	next  int
	hosts map[int]Host
	stop  func()
}

// Register adds host to this process's socket, starting the listener on the
// first registration. The returned func unregisters it; the last one stops the
// listener and removes the socket file.
func Register(host Host) (unregister func(), err error) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if registry.hosts == nil {
		stop, err := listen()
		if err != nil {
			return nil, err
		}
		registry.hosts = map[int]Host{}
		registry.stop = stop
	}
	registry.next++
	key := registry.next
	registry.hosts[key] = host
	var once sync.Once
	return func() {
		once.Do(func() {
			registry.mu.Lock()
			defer registry.mu.Unlock()
			delete(registry.hosts, key)
			if len(registry.hosts) == 0 {
				registry.stop()
				registry.hosts = nil
				registry.stop = nil
			}
		})
	}, nil
}

// hostsSnapshot returns the registered hosts in registration order.
func hostsSnapshot() []Host {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	keys := make([]int, 0, len(registry.hosts))
	for k := range registry.hosts {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	out := make([]Host, len(keys))
	for i, k := range keys {
		out[i] = registry.hosts[k]
	}
	return out
}

// listen opens this process's socket and serves it until stop.
func listen() (stop func(), err error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	sock := filepath.Join(dir, strconv.Itoa(os.Getpid())+".sock")
	// A file with our pid is a dead process's leftover (pids are recycled).
	if err := os.Remove(sock); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("remove stale socket %s: %w", sock, err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return nil, fmt.Errorf("listen %s: %w", sock, err)
	}
	// Windows has no Unix modes (Chmod only flips read-only) and the data dir
	// is already under the user's profile, so the mode applies elsewhere only.
	if runtime.GOOS != "windows" {
		if err := os.Chmod(sock, 0o600); err != nil {
			_ = ln.Close()
			return nil, fmt.Errorf("chmod %s: %w", sock, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	crashguard.Go(func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				if ctx.Err() == nil {
					log.Printf("peerctl: accept on %s: %v", sock, err)
				}
				return
			}
			crashguard.Go(func() { handleConn(ctx, conn) })
		}
	})
	return func() {
		cancel()
		if err := ln.Close(); err != nil {
			log.Printf("peerctl: close %s: %v", sock, err)
		}
		if err := os.Remove(sock); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("peerctl: remove %s: %v", sock, err)
		}
	}, nil
}

func handleConn(ctx context.Context, conn net.Conn) {
	defer conn.Close()
	if err := conn.SetReadDeadline(time.Now().Add(readDeadline)); err != nil {
		log.Printf("peerctl: set read deadline: %v", err)
		return
	}
	line, err := bufio.NewReader(&limitedReader{r: conn, n: maxRequest}).ReadBytes('\n')
	if err != nil {
		log.Printf("peerctl: read request: %v", err)
		return
	}
	var req Request
	var resp Response
	if err := json.Unmarshal(line, &req); err != nil {
		resp.Error = "bad request: " + err.Error()
	} else {
		resp = dispatch(ctx, hostsSnapshot(), req)
	}
	if err := conn.SetWriteDeadline(time.Now().Add(writeDeadline)); err != nil {
		log.Printf("peerctl: set write deadline: %v", err)
		return
	}
	b, err := json.Marshal(resp)
	if err != nil {
		log.Printf("peerctl: encode response: %v", err)
		return
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		log.Printf("peerctl: write response for %s: %v", req.Op, err)
	}
}

// dispatch runs one request. Validation and timeouts live here, not in each
// host, so every host behaves the same way.
func dispatch(ctx context.Context, hosts []Host, req Request) Response {
	fail := func(err error) Response { return Response{Error: err.Error()} }
	// A remote listing is a read like list, so it needs no --as name.
	if req.Op != OpList && req.Op != OpInfo && req.Op != OpWait && req.Op != OpRemoteList {
		if err := ValidateFrom(req.From); err != nil {
			return fail(err)
		}
	}
	// A tool call names no session, and its target may not be live, so it is
	// handled before the session lookup. Only the first ToolHost answers.
	if req.Op == OpTool {
		return dispatchTool(ctx, hosts, req)
	}
	// Remote ops name no local session either, so they are handled before the
	// session lookup and never call Sessions() on any host.
	if isRemoteOp(req.Op) {
		return dispatchRemote(ctx, hosts, req)
	}
	if req.Op != OpList && req.SessionID == "" {
		return fail(errors.New("session_id is required"))
	}
	if req.Op == OpList {
		var all []SessionInfo
		for _, h := range hosts {
			ss, err := h.Sessions()
			if err != nil {
				return fail(err)
			}
			all = append(all, ss...)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].ID < all[j].ID })
		return Response{Sessions: all}
	}
	// A browser call is refused on its shape before any host is consulted, so
	// the allowlist holds even with no live session behind it.
	var bcall BrowserCall
	if req.Op == OpBrowser {
		c, err := BrowserCallFor(req)
		if err != nil {
			return fail(err)
		}
		bcall = c
	}
	host, err := owner(hosts, req.SessionID)
	if err != nil {
		return fail(err)
	}
	switch req.Op {
	case OpBrowser:
		s, err := host.Info(req.SessionID)
		if err != nil {
			return fail(err)
		}
		if err := CheckBrowserTarget(s, bcall.Tab); err != nil {
			return fail(err)
		}
		tctx, cancel := context.WithTimeout(ctx, timeoutOf(req))
		defer cancel()
		text, err := host.Browser(tctx, req.SessionID, bcall)
		if err != nil {
			return fail(err)
		}
		return Response{Result: CapBrowserResult(text)}
	case OpInfo:
		s, err := host.Info(req.SessionID)
		if err != nil {
			return fail(err)
		}
		return Response{Session: &s}
	case OpAsk:
		if strings.TrimSpace(req.Content) == "" {
			return fail(errors.New("content is required"))
		}
		tctx, cancel := context.WithTimeout(ctx, timeoutOf(req))
		defer cancel()
		ans, err := host.Ask(tctx, req.SessionID, req.From, req.Content)
		if err != nil {
			return fail(err)
		}
		return Response{Answer: ans}
	case OpQueue:
		if strings.TrimSpace(req.Content) == "" {
			return fail(errors.New("content is required"))
		}
		if err := host.Queue(req.SessionID, req.From, ExternalMessage(req.From, req.Content)); err != nil {
			return fail(err)
		}
		return Response{}
	case OpStop:
		return errOnly(host.Stop(req.SessionID, req.From))
	case OpPause:
		return errOnly(host.Pause(req.SessionID, req.From))
	case OpResume:
		return errOnly(host.Resume(req.SessionID, req.From))
	case OpWait:
		tctx, cancel := context.WithTimeout(ctx, timeoutOf(req))
		defer cancel()
		s, err := waitIdle(tctx, host, req.SessionID)
		if err != nil {
			return fail(err)
		}
		return Response{Session: &s}
	default:
		return fail(fmt.Errorf("unknown op %q", req.Op))
	}
}

// dispatchTool runs an OpTool call on the first host that implements ToolHost.
func dispatchTool(ctx context.Context, hosts []Host, req Request) Response {
	if req.Tool == "" {
		return Response{Error: "tool is required"}
	}
	for _, h := range hosts {
		th, ok := h.(ToolHost)
		if !ok {
			continue
		}
		tctx, cancel := context.WithTimeout(ctx, timeoutOf(req))
		defer cancel()
		text, err := th.CallTool(tctx, req.From, req.Tool, req.ToolArgs)
		if err != nil {
			return Response{Error: err.Error()}
		}
		return Response{Result: text}
	}
	return Response{Error: NoToolHostError}
}

// dispatchRemote runs one remote op on the first host that implements
// RemoteHost. A socket with none replies NoRemoteHostError. The From check has
// already run in dispatch, so every write op here carries a valid requester.
func dispatchRemote(ctx context.Context, hosts []Host, req Request) Response {
	var rh RemoteHost
	for _, h := range hosts {
		if r, ok := h.(RemoteHost); ok {
			rh = r
			break
		}
	}
	if rh == nil {
		return Response{Error: NoRemoteHostError}
	}
	if req.Op == OpRemoteList {
		ss, notes, err := rh.RemoteSessions(ctx)
		if err != nil {
			return Response{Error: err.Error()}
		}
		return Response{RemoteSessions: ss, RemoteNotes: notes}
	}
	if req.Host == "" {
		return Response{Error: "host is required"}
	}
	if req.SessionID == "" {
		return Response{Error: "session_id is required"}
	}
	var err error
	switch req.Op {
	case OpRemoteQueue:
		if strings.TrimSpace(req.Content) == "" {
			return Response{Error: "content is required"}
		}
		err = rh.RemoteQueue(ctx, req.Host, req.SessionID, ExternalMessage(req.From, req.Content))
	case OpRemoteStop:
		err = rh.RemoteStop(ctx, req.Host, req.SessionID, req.From)
	case OpRemotePause:
		err = rh.RemotePause(ctx, req.Host, req.SessionID, req.From)
	case OpRemoteResume:
		err = rh.RemoteResume(ctx, req.Host, req.SessionID, req.From)
	default:
		return Response{Error: fmt.Sprintf("unknown op %q", req.Op)}
	}
	if err != nil {
		return Response{Error: err.Error()}
	}
	return Response{}
}

// owner returns the host that lists session id.
func owner(hosts []Host, id string) (Host, error) {
	for _, h := range hosts {
		ss, err := h.Sessions()
		if err != nil {
			return nil, err
		}
		for _, s := range ss {
			if s.ID == id {
				return h, nil
			}
		}
	}
	return nil, fmt.Errorf("session %s is not live in this process", id)
}

func errOnly(err error) Response {
	if err != nil {
		return Response{Error: err.Error()}
	}
	return Response{}
}

func timeoutOf(req Request) time.Duration {
	if req.TimeoutSec <= 0 {
		return DefaultTimeout
	}
	return min(time.Duration(req.TimeoutSec)*time.Second, MaxTimeout)
}

// waitIdle polls until the session has no running turn. A turn parked on an
// ask also counts as idle: it makes no progress until the human answers.
func waitIdle(ctx context.Context, host Host, id string) (SessionInfo, error) {
	t := time.NewTicker(waitPoll)
	defer t.Stop()
	for {
		s, err := host.Info(id)
		if err != nil {
			return SessionInfo{}, err
		}
		if !s.TurnActive || s.PendingAsk != "" {
			return s, nil
		}
		select {
		case <-ctx.Done():
			return s, fmt.Errorf("session %s still busy: %w", id, ctx.Err())
		case <-t.C:
		}
	}
}

// limitedReader fails, rather than truncating, past n bytes.
type limitedReader struct {
	r interface{ Read([]byte) (int, error) }
	n int
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, fmt.Errorf("request exceeds %d bytes", maxRequest)
	}
	if len(p) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= n
	return n, err
}
