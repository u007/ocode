package sessioncli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/u007/ocode/internal/peerctl"
)

// Peer verbs talk to live ocode processes over their local control sockets
// (internal/peerctl), not to an HTTP server. They reach TUI sessions too.

type peerFlags struct {
	as      string
	yes     bool
	all     bool
	asJSON  bool
	dir     string
	timeout int
	// remote lists the sessions of connected remote hosts (ls --remote).
	remote bool
	// host names the remote host of a tell; hostGiven is set when --host was
	// passed at all, so an empty value is an error, not a local send.
	host      string
	hostGiven bool
}

func parsePeerFlags(name string, args []string) (peerFlags, []string, error) {
	var f peerFlags
	fs := flag.NewFlagSet("ocode session "+name, flag.ContinueOnError)
	switch name {
	case "ls":
		fs.BoolVar(&f.all, "all", false, "list sessions of every project")
		fs.BoolVar(&f.asJSON, "json", false, "print JSON")
		fs.StringVar(&f.dir, "dir", "", "project directory to match (default: current directory)")
		fs.BoolVar(&f.remote, "remote", false, "list sessions of connected remote hosts instead")
	case "info":
	case "wait":
		fs.IntVar(&f.timeout, "timeout", 0, "seconds to wait (default 180)")
	case "ask":
		fs.StringVar(&f.as, "as", "", "your agent name, shown to the session (required)")
		fs.IntVar(&f.timeout, "timeout", 0, "seconds to wait for the answer (default 180)")
	case "tell":
		fs.StringVar(&f.as, "as", "", "your agent name, shown to the session (required)")
		fs.BoolVar(&f.yes, "yes", false, "confirm the write")
		fs.StringVar(&f.host, "host", "", "send to a session on this connected remote host (ids from `ls --remote`)")
	default: // stop, pause, resume
		fs.StringVar(&f.as, "as", "", "your agent name, shown to the session (required)")
		fs.BoolVar(&f.yes, "yes", false, "confirm the write")
		fs.StringVar(&f.host, "host", "", "act on a session of this connected remote host (ids from `ls --remote`)")
	}
	if err := fs.Parse(args); err != nil {
		return f, nil, err
	}
	fs.Visit(func(fl *flag.Flag) {
		if fl.Name == "host" {
			f.hostGiven = true
		}
	})
	return f, fs.Args(), nil
}

func peerCmd(name string, args []string, out io.Writer) error {
	f, rest, err := parsePeerFlags(name, args)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if name == "ls" {
		if len(rest) != 0 {
			return errors.New("usage: ocode session ls [--all] [--json] [--dir <path>] [--remote]")
		}
		if f.remote {
			if f.all || f.asJSON || f.dir != "" {
				return errors.New("--remote lists every connected remote host and takes no --all, --json or --dir")
			}
			return remoteLsCmd(ctx, out)
		}
		return lsCmd(ctx, f, out)
	}
	op, needsContent, write := peerOpFor(name)
	if len(rest) < 1 || (needsContent && len(rest) < 2) || (!needsContent && len(rest) != 1) {
		return fmt.Errorf("usage: ocode session %s", peerUsage[name])
	}
	if write && !f.yes {
		return fmt.Errorf("refusing to %s another session without --yes", name)
	}
	if name != "info" && name != "wait" {
		if err := peerctl.ValidateFrom(f.as); err != nil {
			return fmt.Errorf("--as: %w", err)
		}
	}
	if f.hostGiven {
		if f.host == "" {
			return errors.New("--host needs a remote host name, as listed by `ocode session ls --remote`")
		}
		if name == "tell" {
			return remoteTellCmd(ctx, f, rest, out)
		}
		return remoteControlCmd(ctx, name, f, rest, out)
	}
	sock, s, err := peerctl.Resolve(ctx, rest[0])
	if err != nil {
		return err
	}
	req := peerctl.Request{Op: op, SessionID: s.ID, From: f.as, TimeoutSec: f.timeout}
	if needsContent {
		req.Content = strings.Join(rest[1:], " ")
	}
	resp, err := peerctl.Call(ctx, sock, req)
	if err != nil {
		return err
	}
	switch op {
	case peerctl.OpAsk:
		fmt.Fprintln(out, resp.Answer)
	case peerctl.OpInfo, peerctl.OpWait:
		b, err := json.MarshalIndent(resp.Session, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(b))
	default:
		fmt.Fprintf(out, "%s: %s\n", name, s.ID)
	}
	return nil
}

// browserUsage is the argument form of `ocode session browser`.
const browserUsage = "browser --as <name> --yes [--timeout <s>] <session_id> <tab_id> <action> [key=value ...]"

// browserCmd runs one allowlisted browser action on a tab of another session's
// project strip. The target's own permission prompt appears in that session and
// its human answers it; this verb never answers a prompt. The socket's host
// checks the action, the arguments, the tab and the target (peerctl.CheckBrowserTarget).
func browserCmd(args []string, out io.Writer) error {
	fs := flag.NewFlagSet("ocode session browser", flag.ContinueOnError)
	var f peerFlags
	fs.StringVar(&f.as, "as", "", "your agent name, shown to the session (required)")
	fs.BoolVar(&f.yes, "yes", false, "confirm: the action runs in that session's browser")
	fs.IntVar(&f.timeout, "timeout", 0, "seconds to wait for the action (default 180)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	rest := fs.Args()
	if len(rest) < 3 {
		return fmt.Errorf("usage: ocode session %s\nactions: %s", browserUsage, strings.Join(peerctl.BrowserActionNames(), ", "))
	}
	if !f.yes {
		return errors.New("refusing to act in another session's browser without --yes")
	}
	if err := peerctl.ValidateFrom(f.as); err != nil {
		return fmt.Errorf("--as: %w", err)
	}
	argMap, err := parseBrowserArgs(rest[3:])
	if err != nil {
		return err
	}
	ctx := context.Background()
	sock, s, err := peerctl.Resolve(ctx, rest[0])
	if err != nil {
		return err
	}
	resp, err := peerctl.Call(ctx, sock, peerctl.Request{
		Op: peerctl.OpBrowser, SessionID: s.ID, From: f.as, TimeoutSec: f.timeout,
		Tab: rest[1], Action: rest[2], Args: argMap,
	})
	if err != nil {
		return err
	}
	fmt.Fprintln(out, resp.Result)
	return nil
}

// parseBrowserArgs turns key=value words into a browser call's Args. A word
// without '=' or a repeated key is an error, so a typo is never dropped silently.
func parseBrowserArgs(words []string) (map[string]string, error) {
	out := make(map[string]string, len(words))
	for _, w := range words {
		k, v, ok := strings.Cut(w, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("browser argument %q must be key=value", w)
		}
		if _, dup := out[k]; dup {
			return nil, fmt.Errorf("browser argument %q given twice", k)
		}
		out[k] = v
	}
	return out, nil
}

var peerUsage = map[string]string{
	"info":   "info <session_id>",
	"wait":   "wait [--timeout <s>] <session_id>",
	"ask":    "ask --as <name> [--timeout <s>] <session_id> <question...>",
	"tell":   "tell [--host <host>] --as <name> --yes <session_id> <message...>",
	"stop":   "stop [--host <host>] --as <name> --yes <session_id>",
	"pause":  "pause [--host <host>] --as <name> --yes <session_id>",
	"resume": "resume [--host <host>] --as <name> --yes <session_id>",
}

// peerOpFor maps a verb to its op, whether it takes text, and whether it
// writes into the other session.
func peerOpFor(name string) (op string, needsContent, write bool) {
	switch name {
	case "info":
		return peerctl.OpInfo, false, false
	case "wait":
		return peerctl.OpWait, false, false
	case "ask":
		return peerctl.OpAsk, true, false
	case "tell":
		return peerctl.OpQueue, true, true
	case "stop":
		return peerctl.OpStop, false, true
	case "pause":
		return peerctl.OpPause, false, true
	default:
		return peerctl.OpResume, false, true
	}
}

// lsCmd lists live sessions, sorted by id. By default only sessions of the
// current project: same git common dir, so every linked worktree counts.
func lsCmd(ctx context.Context, f peerFlags, out io.Writer) error {
	var want string
	if !f.all {
		dir := f.dir
		if dir == "" {
			wd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("current directory: %w", err)
			}
			dir = wd
		}
		key, err := peerctl.ProjectKey(dir)
		if err != nil {
			return err
		}
		want = key
	}
	peers, err := peerctl.Discover(ctx)
	if err != nil {
		return err
	}
	var ss []peerctl.SessionInfo
	for _, p := range peers {
		for _, s := range p.Sessions {
			if want == "" || s.Project == want {
				ss = append(ss, s)
			}
		}
	}
	sort.Slice(ss, func(i, j int) bool { return ss[i].ID < ss[j].ID })
	if f.asJSON {
		if ss == nil {
			ss = []peerctl.SessionInfo{}
		}
		b, err := json.MarshalIndent(ss, "", "  ")
		if err != nil {
			return err
		}
		fmt.Fprintln(out, string(b))
		return nil
	}
	for _, s := range ss {
		fmt.Fprintln(out, formatSessionLine(s))
	}
	return nil
}

// formatSessionLine renders one session for ls: id, state, host, directory
// and title.
func formatSessionLine(s peerctl.SessionInfo) string {
	state := "idle"
	switch {
	case s.PendingAsk != "":
		state = "waiting on user (" + printable(s.PendingAsk) + ")"
	case s.TurnActive:
		state = "running"
	}
	if s.Paused {
		state += ", paused by " + s.PausedBy
	}
	line := fmt.Sprintf("%s  %s  %s pid=%d  %s", s.ID, state, s.Kind, s.PID, s.CWD)
	if s.Title != "" {
		line += "  " + fmt.Sprintf("%q", s.Title)
	}
	if isOwnSession(s.ID) {
		line += "  (you)"
	}
	return line
}

// isOwnSession reports whether id is the session the calling bash command runs
// on behalf of. The bash tool exports OCODE_SESSION_ID per command (see
// internal/tool/bash_build.go); outside an ocode agent it is unset, so nothing
// is marked.
func isOwnSession(id string) bool {
	self := os.Getenv("OCODE_SESSION_ID")
	return self != "" && id == self
}

// remoteLsCmd lists the sessions of connected remote hosts. The local server
// process reads them over its own workspace connection; this process never
// dials a host. A host that is not listed is printed as one line after the
// sessions, so a missing host is never silent.
func remoteLsCmd(ctx context.Context, out io.Writer) error {
	listing, err := peerctl.ListRemote(ctx)
	if err != nil {
		return err
	}
	for _, s := range listing.Sessions {
		fmt.Fprintln(out, formatRemoteSessionLine(s))
	}
	for _, n := range listing.Notes {
		fmt.Fprintln(out, formatRemoteNote(n))
	}
	return nil
}

// formatRemoteNote renders one listing note. A note with no host is about a
// socket that failed in transport, so it names the app, not a host.
func formatRemoteNote(n peerctl.RemoteNote) string {
	switch {
	case n.Host == "":
		return "ocode app failed to answer: " + printable(n.Reason)
	case n.Partial:
		return fmt.Sprintf("remote host %s: %s", printable(n.Host), printable(n.Reason))
	default:
		return fmt.Sprintf("remote host %s not listed: %s", printable(n.Host), printable(n.Reason))
	}
}

// printableMax caps a remote-supplied field shown in a terminal line.
const printableMax = 200

// printable makes a field from a remote host safe for a terminal: control
// characters (including escape sequences) become '?', and the field is capped.
func printable(s string) string {
	r := []rune(s)
	if len(r) > printableMax {
		r = append(r[:printableMax], []rune("…")...)
	}
	return strings.Map(func(c rune) rune {
		if c < 0x20 || (c >= 0x7f && c <= 0x9f) {
			return '?'
		}
		return c
	}, string(r))
}

// formatRemoteSessionLine renders one remote session in the ls style: id, state,
// host (where the local line shows the pid), project path and title. Every field
// comes from a remote host, so each one goes through printable.
func formatRemoteSessionLine(s peerctl.RemoteSession) string {
	state := printable(s.Status)
	if s.PendingAsk != "" {
		state = "waiting on user (" + printable(s.PendingAsk) + ")"
	}
	line := fmt.Sprintf("%s  %s  %s  %s", printable(s.ID), state, printable(s.Host), printable(s.ProjectPath))
	if s.Title != "" {
		line += "  " + fmt.Sprintf("%q", s.Title)
	}
	return line
}

// remoteControlCmd runs stop, pause or resume on a remote session, through the one
// socket that listed it, the same way remoteTellCmd sends. A send is never
// retried on another socket, and this process never dials a host.
func remoteControlCmd(ctx context.Context, name string, f peerFlags, rest []string, out io.Writer) error {
	op, ok := peerctl.RemoteControlOp(name)
	if !ok {
		return fmt.Errorf("%s does not take --host", name)
	}
	listing, err := peerctl.ListRemote(ctx)
	if err != nil {
		return err
	}
	sock, err := listing.SocketFor(f.host, rest[0])
	if err != nil {
		return err
	}
	if err := peerctl.ControlRemote(ctx, sock, op, f.host, rest[0], f.as); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s: %s\n", name, rest[0])
	return nil
}

// remoteTellCmd queues a message on a remote session. The session id must be
// exact: it is matched against the listed rows of that host, and a send is
// never retried on another socket, so the message is delivered at most once.
func remoteTellCmd(ctx context.Context, f peerFlags, rest []string, out io.Writer) error {
	listing, err := peerctl.ListRemote(ctx)
	if err != nil {
		return err
	}
	sock, err := listing.SocketFor(f.host, rest[0])
	if err != nil {
		return err
	}
	if err := peerctl.SendRemote(ctx, sock, f.host, rest[0], f.as, strings.Join(rest[1:], " ")); err != nil {
		return err
	}
	fmt.Fprintf(out, "tell: %s\n", rest[0])
	return nil
}
