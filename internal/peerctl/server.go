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
	"sort"
	"strconv"
	"strings"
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

// Serve listens on this process's socket and dispatches each request to host.
// The returned stop closes the listener and removes the socket file.
func Serve(host Host) (stop func(), err error) {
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
	if err := os.Chmod(sock, 0o600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("chmod %s: %w", sock, err)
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
			crashguard.Go(func() { handleConn(ctx, host, conn) })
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

func handleConn(ctx context.Context, host Host, conn net.Conn) {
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
		resp = dispatch(ctx, host, req)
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

// dispatch runs one request. Exported behaviour is defined here, not in each
// host, so every host validates and times out the same way.
func dispatch(ctx context.Context, host Host, req Request) Response {
	fail := func(err error) Response { return Response{Error: err.Error()} }
	if req.Op != OpList && req.Op != OpInfo && req.Op != OpWait {
		if err := ValidateFrom(req.From); err != nil {
			return fail(err)
		}
	}
	if req.Op != OpList && req.SessionID == "" {
		return fail(errors.New("session_id is required"))
	}
	switch req.Op {
	case OpList:
		ss, err := host.Sessions()
		if err != nil {
			return fail(err)
		}
		sort.Slice(ss, func(i, j int) bool { return ss[i].ID < ss[j].ID })
		return Response{Sessions: ss}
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
