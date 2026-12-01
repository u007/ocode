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
}

func parsePeerFlags(name string, args []string) (peerFlags, []string, error) {
	var f peerFlags
	fs := flag.NewFlagSet("ocode session "+name, flag.ContinueOnError)
	switch name {
	case "ls":
		fs.BoolVar(&f.all, "all", false, "list sessions of every project")
		fs.BoolVar(&f.asJSON, "json", false, "print JSON")
		fs.StringVar(&f.dir, "dir", "", "project directory to match (default: current directory)")
	case "info":
	case "wait":
		fs.IntVar(&f.timeout, "timeout", 0, "seconds to wait (default 180)")
	case "ask":
		fs.StringVar(&f.as, "as", "", "your agent name, shown to the session (required)")
		fs.IntVar(&f.timeout, "timeout", 0, "seconds to wait for the answer (default 180)")
	default: // tell, stop, pause, resume
		fs.StringVar(&f.as, "as", "", "your agent name, shown to the session (required)")
		fs.BoolVar(&f.yes, "yes", false, "confirm the write")
	}
	if err := fs.Parse(args); err != nil {
		return f, nil, err
	}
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
			return errors.New("usage: ocode session ls [--all] [--json] [--dir <path>]")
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

var peerUsage = map[string]string{
	"info":   "info <session_id>",
	"wait":   "wait [--timeout <s>] <session_id>",
	"ask":    "ask --as <name> [--timeout <s>] <session_id> <question...>",
	"tell":   "tell --as <name> --yes <session_id> <message...>",
	"stop":   "stop --as <name> --yes <session_id>",
	"pause":  "pause --as <name> --yes <session_id>",
	"resume": "resume --as <name> --yes <session_id>",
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
		state = "waiting on user (" + s.PendingAsk + ")"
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
