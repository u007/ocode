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
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/u007/ocode/internal/crashguard"
)

const (
	dialTimeout = time.Second
	// listTimeout bounds one peer's answer during Discover. A hook runs
	// Discover at every session start, so one wedged peer must not stall it.
	listTimeout = 2 * time.Second
)

// Peer is one live ocode process and the sessions it hosts.
type Peer struct {
	Socket   string
	Sessions []SessionInfo
}

// Discover lists every live peer, sorted by socket path. Peers are probed in
// parallel, each bounded by listTimeout. A socket that refuses connections
// belongs to a dead process and is removed. A peer that fails for any other
// reason is skipped and logged, never removed: it may only be slow.
func Discover(ctx context.Context) ([]Peer, error) {
	dir, err := Dir()
	if err != nil {
		return nil, err
	}
	socks, err := filepath.Glob(filepath.Join(dir, "*.sock"))
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", dir, err)
	}
	sort.Strings(socks)
	found := make([]*Peer, len(socks))
	var wg sync.WaitGroup
	for i, sock := range socks {
		wg.Add(1)
		crashguard.Go(func() {
			defer wg.Done()
			lctx, cancel := context.WithTimeout(ctx, listTimeout)
			defer cancel()
			resp, err := Call(lctx, sock, Request{Op: OpList})
			if err != nil {
				if errors.Is(err, syscall.ECONNREFUSED) {
					if rerr := os.Remove(sock); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
						log.Printf("peerctl: remove dead socket %s: %v", sock, rerr)
					}
					return
				}
				log.Printf("peerctl: skip %s: %v", sock, err)
				return
			}
			found[i] = &Peer{Socket: sock, Sessions: resp.Sessions}
		})
	}
	wg.Wait()
	var out []Peer
	for _, p := range found {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out, nil
}

// Call sends one request to sock and returns its response. A response that
// carries an error is returned as a Go error.
func Call(ctx context.Context, sock string, req Request) (Response, error) {
	d := net.Dialer{Timeout: dialTimeout}
	conn, err := d.DialContext(ctx, "unix", sock)
	if err != nil {
		return Response{}, fmt.Errorf("dial %s: %w", sock, err)
	}
	defer conn.Close()
	// The server bounds ask, wait and tool calls itself; allow its timeout plus
	// slack. A tool call can run a side query, so it gets the same budget as ask.
	deadline := time.Now().Add(timeoutOf(req) + 10*time.Second)
	if req.Op != OpAsk && req.Op != OpWait && req.Op != OpTool {
		deadline = time.Now().Add(30 * time.Second)
	}
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	if err := conn.SetDeadline(deadline); err != nil {
		return Response{}, fmt.Errorf("set deadline: %w", err)
	}
	b, err := json.Marshal(req)
	if err != nil {
		return Response{}, fmt.Errorf("encode request: %w", err)
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		return Response{}, fmt.Errorf("send to %s: %w", sock, err)
	}
	line, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return Response{}, fmt.Errorf("read from %s: %w", sock, err)
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("decode response from %s: %w", sock, err)
	}
	if resp.Error != "" {
		return resp, errors.New(resp.Error)
	}
	return resp, nil
}

// Resolve finds the one live session whose id equals or starts with idPrefix,
// and the socket that hosts it. Ambiguous or missing prefixes are errors.
func Resolve(ctx context.Context, idPrefix string) (string, SessionInfo, error) {
	peers, err := Discover(ctx)
	if err != nil {
		return "", SessionInfo{}, err
	}
	var sock string
	var match []SessionInfo
	for _, p := range peers {
		for _, s := range p.Sessions {
			if s.ID == idPrefix {
				return p.Socket, s, nil
			}
			if strings.HasPrefix(s.ID, idPrefix) {
				sock = p.Socket
				match = append(match, s)
			}
		}
	}
	switch len(match) {
	case 0:
		return "", SessionInfo{}, fmt.Errorf("no live ocode session matches %q", idPrefix)
	case 1:
		return sock, match[0], nil
	default:
		ids := make([]string, len(match))
		for i, s := range match {
			ids[i] = s.ID
		}
		return "", SessionInfo{}, fmt.Errorf("%q matches %d sessions: %s", idPrefix, len(match), strings.Join(ids, ", "))
	}
}
