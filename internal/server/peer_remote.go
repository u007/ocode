package server

import (
	"context"
	"fmt"
	"sort"

	"github.com/u007/ocode/internal/crashguard"
	"github.com/u007/ocode/internal/peerctl"
)

// This file is the peerctl.RemoteHost side of peerHost: listing and messaging
// the sessions of remote hosts that are already connected to this server. It
// reuses the Pulse remote helpers, so it never dials, and a host that is not
// connected is reported as a note rather than omitted. peer_host.go handles the
// local ops and must stay free of these calls.

// peerRemoteScope is the board scope the remote listing reads. "all" is the
// widest: it keeps every row younger than pulseAllWindow (7 days), where "live"
// keeps only rows active or touched within pulseLiveWindow.
const peerRemoteScope = pulseScopeAll

// RemoteSessions lists the sessions of every connected remote host, one host
// at a time in parallel. Each host is read with pulseRemoteHostBoard, so a host
// that is slow or not connected costs at most its own bounded read. When ctx
// ends first, the hosts still pending are reported as notes and the rest are
// returned as they are.
func (p peerHost) RemoteSessions(ctx context.Context) ([]peerctl.RemoteSession, []peerctl.RemoteNote, error) {
	hosts := p.h.pulseRemoteHostList()
	if len(hosts) == 0 {
		return nil, nil, nil
	}
	type hostResult struct {
		idx       int
		rows      []PulseRow
		truncated bool
		err       error
	}
	// Buffered to len(hosts) so a host that finishes after ctx ended never blocks.
	results := make(chan hostResult, len(hosts))
	for i, host := range hosts {
		crashguard.Go(func() {
			rows, truncated, err := p.h.pulseRemoteHostBoard(host, peerRemoteScope)
			results <- hostResult{idx: i, rows: rows, truncated: truncated, err: err}
		})
	}

	var out []peerctl.RemoteSession
	var notes []peerctl.RemoteNote
	answered := make([]bool, len(hosts))
	for range hosts {
		select {
		case r := <-results:
			answered[r.idx] = true
			host := hosts[r.idx]
			if r.err != nil {
				notes = append(notes, peerctl.RemoteNote{Host: host, Reason: truncateRunes(r.err.Error(), 160)})
				continue
			}
			if r.truncated {
				notes = append(notes, peerctl.RemoteNote{
					Host:    host,
					Reason:  fmt.Sprintf("listing truncated: first %d rows shown; older or extra rows not listed", len(r.rows)),
					Partial: true,
				})
			}
			for _, row := range r.rows {
				out = append(out, remoteSessionFromRow(host, row))
			}
		case <-ctx.Done():
			for i, host := range hosts {
				if !answered[i] {
					notes = append(notes, peerctl.RemoteNote{Host: host, Reason: "remote listing timed out: " + ctx.Err().Error()})
				}
			}
			ss, ns := sortRemoteListing(out, notes)
			return ss, ns, nil
		}
	}
	ss, ns := sortRemoteListing(out, notes)
	return ss, ns, nil
}

// RemoteQueue queues markedText on a remote session through its host's own
// queue endpoint. The host must be the host of a saved project, the same
// admission the Pulse session tools use, and it must be connected now:
// pulseRemoteSessionSend refuses a host without a live connection and never dials.
func (p peerHost) RemoteQueue(ctx context.Context, host, id, markedText string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := p.h.pulseRemoteSessionHostOK(host); err != nil {
		return err
	}
	_, err := p.h.pulseRemoteSessionSend(host, id, markedText, true)
	return err
}

// remoteSessionFromRow maps one board row of a remote host to the peer shape.
// TurnActive is the running status only: a session parked on an ask is not
// running, but its PendingAsk says why it waits.
func remoteSessionFromRow(host string, r PulseRow) peerctl.RemoteSession {
	s := peerctl.RemoteSession{
		Host:        host,
		ID:          r.SessionID,
		Title:       r.Title,
		ProjectPath: r.ProjectPath,
		Status:      string(r.Status),
		TurnActive:  r.Status == PulseStatusRunning,
	}
	if a := r.PendingAsk; a != nil {
		s.PendingAsk = a.Summary
		if s.PendingAsk == "" {
			s.PendingAsk = a.Kind
		}
	}
	return s
}

// sortRemoteListing orders sessions by host then id, and notes by host.
func sortRemoteListing(ss []peerctl.RemoteSession, notes []peerctl.RemoteNote) ([]peerctl.RemoteSession, []peerctl.RemoteNote) {
	sort.Slice(ss, func(i, j int) bool {
		if ss[i].Host != ss[j].Host {
			return ss[i].Host < ss[j].Host
		}
		return ss[i].ID < ss[j].ID
	})
	sort.Slice(notes, func(i, j int) bool { return notes[i].Host < notes[j].Host })
	return ss, notes
}
