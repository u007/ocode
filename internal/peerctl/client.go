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

// remoteListTimeout bounds one socket's answer to OpRemoteList. The server
// bounds each remote host's board read itself (3 s), so this only has to cover
// that plus the local hop.
const remoteListTimeout = 10 * time.Second

// RemoteListing is the merged answer of every live socket to OpRemoteList.
type RemoteListing struct {
	// Sessions is sorted by host, then id. Each (host, id) appears once.
	Sessions []RemoteSession
	// Notes is sorted by host, then reason. A failure note for a host that some
	// socket returned rows for is dropped; a Partial note is kept beside its rows.
	// A note with Host "" names a socket that failed in transport.
	Notes []RemoteNote
	// Peers is how many live sockets answered the discovery probe. Zero means no
	// ocode process is running, which the caller reports differently from an
	// empty listing.
	Peers int

	// sockets maps remoteKey(host, id) to the socket whose rows named it, so a
	// send goes back to the process that actually lists the session.
	sockets map[string]string
}

func remoteKey(host, id string) string { return host + "\x00" + id }

// SocketFor returns the socket that listed session id on host. It is an error
// when no socket did: the caller must not guess another one, because a retried
// send could deliver the message twice.
func (l RemoteListing) SocketFor(host, id string) (string, error) {
	sock, ok := l.sockets[remoteKey(host, id)]
	if !ok {
		return "", fmt.Errorf("no connected remote session %s on host %s: check the id with `ocode session ls --remote`, and that the host is connected in the app", id, host)
	}
	return sock, nil
}

// oldRemoteReplies are the error replies an ocode without remote ops gives to
// OpRemoteList: its dispatch refuses the empty From, or wants a session_id, or
// does not know the op. They cross the socket as text, so they are matched by
// prefix.
var oldRemoteReplies = []string{"unknown op", "invalid from ", "session_id is required"}

// isNoRemoteSupport reports whether an error reply to OpRemoteList means that
// the socket has no remote listing, as opposed to a failure worth a log line.
func isNoRemoteSupport(reply string) bool {
	if IsNoRemoteHost(errors.New(reply)) {
		return true
	}
	for _, p := range oldRemoteReplies {
		if strings.HasPrefix(reply, p) {
			return true
		}
	}
	return false
}

// ListRemote asks every live socket for its remote sessions, in parallel, each
// bounded by remoteListTimeout. A socket that has no remote listing (the new
// no-remote reply, or an older ocode's reply; see isNoRemoteSupport) is skipped
// silently. A transport error (dial, send, read, decode) is logged and gives one
// note with an empty Host, naming the socket. Any other reply error is logged and
// skipped. Where a host has rows on one socket and a failure note on another,
// the rows win; a Partial note is kept beside the rows.
func ListRemote(ctx context.Context) (RemoteListing, error) {
	peers, err := Discover(ctx)
	if err != nil {
		return RemoteListing{}, err
	}
	type answer struct {
		sock string
		resp Response
		err  error
	}
	answers := make([]answer, len(peers))
	var wg sync.WaitGroup
	for i, p := range peers {
		wg.Add(1)
		crashguard.Go(func() {
			defer wg.Done()
			lctx, cancel := context.WithTimeout(ctx, remoteListTimeout)
			defer cancel()
			resp, err := Call(lctx, p.Socket, Request{Op: OpRemoteList})
			answers[i] = answer{sock: p.Socket, resp: resp, err: err}
		})
	}
	wg.Wait()

	out := RemoteListing{Peers: len(peers), sockets: map[string]string{}}
	rowHosts := map[string]bool{}
	notes := map[string]RemoteNote{}
	partial := map[string]RemoteNote{}
	for _, a := range answers {
		if a.err != nil {
			// An empty resp.Error means no reply came back: a transport failure.
			// A reply error is the old-server or no-remote-host case, or another
			// reply the socket meant as an answer, and it gets no note.
			if a.resp.Error == "" {
				log.Printf("peerctl: remote list skips %s: %v", a.sock, a.err)
				out.Notes = append(out.Notes, RemoteNote{Reason: transportNoteReason(a.sock, a.err)})
			} else if !isNoRemoteSupport(a.resp.Error) {
				log.Printf("peerctl: remote list skips %s: %v", a.sock, a.err)
			}
			continue
		}
		for _, s := range a.resp.RemoteSessions {
			k := remoteKey(s.Host, s.ID)
			if _, dup := out.sockets[k]; dup {
				continue
			}
			out.sockets[k] = a.sock
			rowHosts[s.Host] = true
			out.Sessions = append(out.Sessions, s)
		}
		for _, n := range a.resp.RemoteNotes {
			m := notes
			if n.Partial {
				m = partial
			}
			if _, ok := m[n.Host]; !ok {
				m[n.Host] = n
			}
		}
	}
	for host, n := range notes {
		if !rowHosts[host] {
			out.Notes = append(out.Notes, n)
		}
	}
	for _, n := range partial {
		out.Notes = append(out.Notes, n)
	}
	sort.Slice(out.Sessions, func(i, j int) bool {
		if out.Sessions[i].Host != out.Sessions[j].Host {
			return out.Sessions[i].Host < out.Sessions[j].Host
		}
		return out.Sessions[i].ID < out.Sessions[j].ID
	})
	sort.Slice(out.Notes, func(i, j int) bool {
		if out.Notes[i].Host != out.Notes[j].Host {
			return out.Notes[i].Host < out.Notes[j].Host
		}
		return out.Notes[i].Reason < out.Notes[j].Reason
	})
	return out, nil
}

// remoteNoteRunes bounds the reason text of a transport note, like the server's
// notes (peer_remote.go truncates its reasons to 160 runes).
const remoteNoteRunes = 160

// transportNoteReason is the Reason of the note for a socket that failed in
// transport. It names the socket: Call's errors already do, and any other error
// gets the path in front.
func transportNoteReason(sock string, err error) string {
	msg := err.Error()
	if !strings.Contains(msg, sock) {
		msg = sock + ": " + msg
	}
	if r := []rune(msg); len(r) > remoteNoteRunes {
		msg = string(r[:remoteNoteRunes]) + "…"
	}
	return msg
}

// SendRemote queues one message on a remote session through exactly one socket,
// sock. The server frames the text with ExternalMessage. A failure is returned
// as is: the caller must not try another socket, because the message may
// already have been delivered.
func SendRemote(ctx context.Context, sock, host, sessionID, from, content string) error {
	if err := ValidateFrom(from); err != nil {
		return err
	}
	if strings.TrimSpace(content) == "" {
		return errors.New("content is required")
	}
	_, err := Call(ctx, sock, Request{Op: OpRemoteQueue, Host: host, SessionID: sessionID, From: from, Content: content})
	return err
}

// ControlRemote runs one remote control op (OpRemoteStop, OpRemotePause or
// OpRemoteResume) on one remote session through exactly one socket, sock. As with
// SendRemote, a failure is returned as is and is never retried on another socket,
// because the host may already have acted.
func ControlRemote(ctx context.Context, sock, op, host, sessionID, from string) error {
	switch op {
	case OpRemoteStop, OpRemotePause, OpRemoteResume:
	default:
		return fmt.Errorf("unknown remote control op %q", op)
	}
	if err := ValidateFrom(from); err != nil {
		return err
	}
	_, err := Call(ctx, sock, Request{Op: op, Host: host, SessionID: sessionID, From: from})
	return err
}
