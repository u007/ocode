package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/peerctl"
	"github.com/u007/ocode/internal/session"
)

// peerMCPAccessError is the gate on every tool served to an outside agent. The
// Settings toggle is read from disk on each call, so it applies without a
// restart and no cached copy can go stale. A config that cannot be read
// refuses (fail closed) and is logged; it never reads as enabled. It gates only
// OpTool, so `ocode session` (OpInfo, OpAsk, OpQueue, ...) is not affected.
func peerMCPAccessError() error {
	enabled, err := config.MCPAccessEnabled()
	if err != nil {
		log.Printf("peer tools: refusing MCP tool call, cannot read ocode config: %v", err)
		return fmt.Errorf("MCP access refused: cannot read ocode config: %v", err)
	}
	if !enabled {
		return errors.New(config.MCPAccessOffMessage)
	}
	return nil
}

// The peer control socket serves a fixed set of tools to an outside agent
// (`ocode mcp serve`, see internal/mcpcli). Every name here is an explicit
// choice: a tool is added to this list on purpose, never because it exists.
//
// session_search and open_tabs are server-owned. The other tools run the
// existing Pulse tool of the same name, found by name in h.pulseTools(), so
// its human-only guards (elevation, box start, escape hatch, login state) apply
// exactly as they do to the assistant. Nothing is copied.
const (
	peerToolSessionSearch = "session_search"
	peerToolOpenTabs      = "open_tabs"
)

// peerPulseToolNames is the Pulse-tool subset the socket serves. Resolvers are
// included here; the self-escalation guard that hides them from an agent
// started by ocode is in internal/mcpcli, not here.
var peerPulseToolNames = []string{
	"session_ask",
	"session_read",
	"permission_resolve",
	"question_answer",
	"question_dismiss",
}

// peerResolverToolNames are the Pulse tools that resolve a session's pending
// ask. They need a live session, not just a stored one.
var peerResolverToolNames = map[string]bool{
	"permission_resolve": true,
	"question_answer":    true,
	"question_dismiss":   true,
}

// CallTool implements peerctl.ToolHost. The receiver is a value, because
// peerctl.Register stores peerHost by value and the type assertion must see it.
func (p peerHost) CallTool(ctx context.Context, from, tool string, args json.RawMessage) (string, error) {
	if err := peerMCPAccessError(); err != nil {
		return "", err
	}
	switch tool {
	case peerToolSessionSearch:
		return p.h.peerSessionSearch(args)
	case peerToolOpenTabs:
		return p.h.peerOpenTabs(args)
	case peerToolReadLogs:
		return peerReadLogs(args)
	}
	// The read-only project and session tools (peer_tools_read.go) check their
	// own scope: a session_id or a registered project, never both or neither.
	if _, ok := peerReadTools[tool]; ok {
		return p.h.peerReadTool(tool, args)
	}
	// The write tools (peer_tools_write.go) check their own scope too. They are
	// not in peerPulseToolNames: each takes a session_id or a project, and
	// session_new takes neither, so the generic path below would refuse it.
	if _, ok := peerWriteTools[tool]; ok {
		log.Printf("serve: peer write %s from %s", tool, from)
		return p.h.peerWriteTool(ctx, from, tool, args)
	}
	if !peerToolAllowed(tool) {
		return "", fmt.Errorf("tool %q is not served on the peer socket", tool)
	}

	// The fields are read leniently here so the guard sees host and session_id.
	// The Pulse tool then decodes its own arguments strictly.
	var target struct {
		SessionID string `json:"session_id"`
		Host      string `json:"host"`
	}
	if trimmed := strings.TrimSpace(string(args)); trimmed != "" {
		if err := json.Unmarshal([]byte(trimmed), &target); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	if target.Host != "" {
		return "", errors.New("host is not accepted: the peer socket acts only on this server's own sessions")
	}
	id := strings.TrimSpace(target.SessionID)
	if id == "" {
		return "", errors.New("session_id is required")
	}
	if err := p.h.sessionCommTargetAllowed("", id); err != nil {
		return "", err
	}
	if peerResolverToolNames[tool] {
		if as := p.h.lookupAgentSession(id); as == nil || as.agent == nil {
			return "", fmt.Errorf("session %s is not live here: only a live session has a pending ask", id)
		}
		log.Printf("serve: peer %s from %s on session %s", tool, from, id)
	}
	t := p.h.peerPulseTool(tool)
	if t == nil {
		return "", fmt.Errorf("tool %q is not available on this server", tool)
	}
	return t.Execute(args)
}

// peerToolAllowed reports whether the socket serves tool.
func peerToolAllowed(tool string) bool {
	if tool == peerToolSessionSearch || tool == peerToolOpenTabs {
		return true
	}
	if _, ok := peerReadTools[tool]; ok {
		return true
	}
	if _, ok := peerWriteTools[tool]; ok {
		return true
	}
	for _, name := range peerPulseToolNames {
		if name == tool {
			return true
		}
	}
	return false
}

// peerPulseTool returns the Pulse tool named tool, built for this handler.
func (h *Handler) peerPulseTool(name string) *pulseTool {
	for _, t := range h.pulseTools() {
		if t.Name() == name {
			return t
		}
	}
	return nil
}

// peerRegisteredRoots returns the project roots a peer tool may read, each
// once. allowedProjectRoots can list one root twice (the server's workDir is
// also a registered project), so the set is built here.
func (h *Handler) peerRegisteredRoots() []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range h.allowedProjectRoots() {
		if r == "" || seen[r] {
			continue
		}
		seen[r] = true
		out = append(out, r)
	}
	return out
}

// peerPage is the paging part of a peer list tool's arguments. Each tool embeds
// it in its own argument struct, so one strict decode sees every field.
type peerPage struct {
	Limit  *int `json:"limit"`
	Offset *int `json:"offset"`
}

// resolve returns the limit (def when unset, which must be 1..max) and offset.
func (p peerPage) resolve(def, max int) (limit, offset int, err error) {
	limit = def
	if p.Limit != nil {
		limit = *p.Limit
	}
	if limit < 1 || limit > max {
		return 0, 0, fmt.Errorf("limit must be 1-%d, got %d", max, limit)
	}
	if p.Offset != nil {
		offset = *p.Offset
	}
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset must be 0 or more, got %d", offset)
	}
	return limit, offset, nil
}

// peerPageBounds clamps [offset, offset+limit) to a list of length total.
func peerPageBounds(total, limit, offset int) (int, int) {
	if offset > total {
		offset = total
	}
	end := min(offset+limit, total)
	return offset, end
}

const (
	peerSearchDefaultLimit = 20
	peerSearchMaxLimit     = 100
)

// peerSessionSearchArgs are the arguments of session_search.
type peerSessionSearchArgs struct {
	Query string `json:"query"`
	peerPage
}

type peerSearchHit struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Project string `json:"project"`
	Updated string `json:"updated"`
}

// peerSessionSearch lists the stored sessions of every registered project whose
// id or title contains the query, most recently updated first. Sessions with a
// pulse_ or _child_ id are left out, and each id appears once.
//
// shortcut: matches id and title only, add content search when needed
func (h *Handler) peerSessionSearch(raw json.RawMessage) (string, error) {
	var args peerSessionSearchArgs
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	limit, offset, err := args.resolve(peerSearchDefaultLimit, peerSearchMaxLimit)
	if err != nil {
		return "", err
	}
	needle := strings.ToLower(strings.TrimSpace(args.Query))

	type found struct {
		ref  session.Ref
		root string
	}
	seen := map[string]bool{}
	var hits []found
	for _, root := range h.peerRegisteredRoots() {
		refs, err := session.ListRefsForDir(root)
		if err != nil {
			return "", fmt.Errorf("list sessions in %s: %w", root, err)
		}
		for _, ref := range refs {
			if isPulseSession(ref.ID) || strings.Contains(ref.ID, childSessionInfix) || seen[ref.ID] {
				continue
			}
			if needle != "" && !strings.Contains(strings.ToLower(ref.ID), needle) &&
				!strings.Contains(strings.ToLower(ref.Title), needle) {
				continue
			}
			seen[ref.ID] = true
			hits = append(hits, found{ref: ref, root: root})
		}
	}
	// The output carries whole seconds, so the sort uses the same truncated
	// time: two rows that print the same timestamp are ordered by id.
	sort.Slice(hits, func(i, j int) bool {
		ti := hits[i].ref.UpdatedAt.Truncate(time.Second)
		tj := hits[j].ref.UpdatedAt.Truncate(time.Second)
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return hits[i].ref.ID < hits[j].ref.ID
	})

	start, end := peerPageBounds(len(hits), limit, offset)
	out := struct {
		Sessions []peerSearchHit `json:"sessions"`
		Total    int             `json:"total"`
	}{Sessions: []peerSearchHit{}, Total: len(hits)}
	for _, f := range hits[start:end] {
		out.Sessions = append(out.Sessions, peerSearchHit{
			ID:      f.ref.ID,
			Title:   f.ref.Title,
			Project: f.root,
			Updated: f.ref.UpdatedAt.UTC().Format(time.RFC3339),
		})
	}
	b, err := marshalPulse(out)
	if err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return string(b), nil
}

const (
	openTabsDefaultLimit = 50
	openTabsMaxLimit     = 200
)

// peerOpenTab is one open tab or preview, in the flat, sorted list open_tabs
// returns. Only the fields for its kind are set.
type peerOpenTab struct {
	Kind      string          `json:"kind"`
	Project   string          `json:"project"`
	ID        string          `json:"id,omitempty"`
	Title     string          `json:"title,omitempty"`
	URL       string          `json:"url,omitempty"`
	Path      string          `json:"path,omitempty"`
	Active    bool            `json:"active,omitempty"`
	Dirty     bool            `json:"dirty,omitempty"`
	Window    string          `json:"window,omitempty"`
	SessionID string          `json:"session_id,omitempty"`
	FileKind  string          `json:"file_kind,omitempty"`
	Location  *viewerLocation `json:"location,omitempty"`
}

// peerOpenTabs lists what is open in the app: editor tabs from the windows
// that pushed them, terminal tabs, embedded browser tabs, and the file preview
// beside each session. Only registered projects appear. A preview carries its
// path, kind and location, never the selection or the visible text.
func (h *Handler) peerOpenTabs(raw json.RawMessage) (string, error) {
	var args struct {
		Project string `json:"project"`
		peerPage
	}
	if err := decodePulseArgs(raw, &args); err != nil {
		return "", err
	}
	limit, offset, err := args.resolve(openTabsDefaultLimit, openTabsMaxLimit)
	if err != nil {
		return "", err
	}
	allowed := map[string]bool{}
	for _, r := range h.peerRegisteredRoots() {
		allowed[r] = true
	}
	if args.Project != "" && !allowed[args.Project] {
		return "", fmt.Errorf("project %q is not a registered project root", args.Project)
	}
	keep := func(project string) bool {
		return allowed[project] && (args.Project == "" || args.Project == project)
	}

	var tabs []peerOpenTab
	for window, st := range h.editorTabs.live(time.Now()) {
		for _, t := range st.Tabs {
			if t.Host != "" || !keep(t.Project) {
				continue
			}
			tabs = append(tabs, peerOpenTab{Kind: "editor", Project: t.Project, Path: t.Path, Active: t.Active, Dirty: t.Dirty, Window: window})
		}
	}
	if h.termTabsStore != nil {
		for key, pt := range h.termTabsStore.All() {
			if !keep(key) {
				continue
			}
			for _, t := range pt.Terminals {
				tabs = append(tabs, peerOpenTab{Kind: "terminal", Project: key, ID: t.ID, Title: t.Title})
			}
		}
	}
	if h.browserTabsStore != nil {
		for key, pb := range h.browserTabsStore.All() {
			if !keep(key) {
				continue
			}
			strip, _ := peerctl.StripTabs(pb)
			for _, t := range strip {
				tabs = append(tabs, peerOpenTab{Kind: "browser", Project: key, ID: t.ID, Title: t.Title, URL: t.URL, Active: t.Active})
			}
		}
	}
	previews, err := h.peerPreviews(keep)
	if err != nil {
		return "", err
	}
	tabs = append(tabs, previews...)

	sort.Slice(tabs, func(i, j int) bool {
		a, b := tabs[i], tabs[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return peerTabSortKey(a) < peerTabSortKey(b)
	})
	start, end := peerPageBounds(len(tabs), limit, offset)
	out := struct {
		Tabs  []peerOpenTab `json:"tabs"`
		Total int           `json:"total"`
	}{Tabs: []peerOpenTab{}, Total: len(tabs)}
	out.Tabs = append(out.Tabs, tabs[start:end]...)
	b, err := marshalPulse(out)
	if err != nil {
		return "", fmt.Errorf("encode result: %w", err)
	}
	return string(b), nil
}

// peerTabSortKey orders the tabs of one kind within a project.
func peerTabSortKey(t peerOpenTab) string {
	switch t.Kind {
	case "editor":
		return t.Window + "\x00" + t.Path
	case "preview":
		return t.SessionID
	default:
		return t.ID
	}
}

// peerPreviews returns the file-preview record of each live session in a kept
// project. The record is reduced to path, kind and location.
func (h *Handler) peerPreviews(keep func(project string) bool) ([]peerOpenTab, error) {
	h.viewerMu.Lock()
	snaps := make(map[string]viewerSnapshot, len(h.viewerStates))
	for id, snap := range h.viewerStates {
		snaps[id] = snap
	}
	h.viewerMu.Unlock()

	var out []peerOpenTab
	for id, snap := range snaps {
		if isPulseSession(id) {
			continue
		}
		entry, err := h.sessions.Resolve(id)
		if err != nil || entry == nil {
			continue
		}
		root := entry.ProjectRoot
		if root == "" {
			root = h.workDir
		}
		if !keep(root) {
			continue
		}
		var rec viewerStateRecord
		if err := json.Unmarshal(snap.Raw, &rec); err != nil {
			return nil, fmt.Errorf("preview of session %s: %w", id, err)
		}
		out = append(out, peerOpenTab{
			Kind: "preview", Project: root, SessionID: id,
			Path: rec.Path, FileKind: rec.Kind, Location: rec.Location,
		})
	}
	return out, nil
}
