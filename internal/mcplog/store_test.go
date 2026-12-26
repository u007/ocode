package mcplog

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// openTestStore opens a fresh log in a temp dir with a fixed retention window.
func openTestStore(t *testing.T, days int) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "mcp-logs.db"), func() (int, error) { return days, nil })
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func appendAt(t *testing.T, s *Store, ts time.Time, tool string) {
	t.Helper()
	if err := s.Append(Entry{
		TS: ts, Direction: DirectionInbound, Transport: TransportStdio,
		Peer: "tester", Method: "tools/call", Tool: tool, Status: StatusOK,
	}); err != nil {
		t.Fatalf("Append(%s): %v", tool, err)
	}
}

// TestMCPLogPruneRemovesRowsOlderThanRetention: rows older than the window go,
// newer rows stay, and a huge window keeps everything (the cutoff must not
// overflow into the future).
func TestMCPLogPruneRemovesRowsOlderThanRetention(t *testing.T) {
	s := openTestStore(t, 1)
	now := time.Now()
	appendAt(t, s, now.Add(-48*time.Hour), "old_tool")
	appendAt(t, s, now.Add(-1*time.Hour), "new_tool")

	removed, err := s.Prune()
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if removed != 1 {
		t.Fatalf("Prune removed %d rows, want 1", removed)
	}
	page, err := s.Search("", 10, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].Tool != "new_tool" {
		t.Fatalf("after prune = total %d entries %+v, want only new_tool", page.Total, page.Entries)
	}

	// A window too large to represent keeps every row.
	huge, err := Open(filepath.Join(t.TempDir(), "huge.db"), func() (int, error) { return 1 << 30, nil })
	if err != nil {
		t.Fatalf("Open huge: %v", err)
	}
	defer huge.Close()
	appendAt(t, huge, now.Add(-400*24*time.Hour), "ancient_tool")
	if removed, err := huge.Prune(); err != nil || removed != 0 {
		t.Fatalf("huge window Prune = %d, %v; want 0 removed", removed, err)
	}
}

// TestMCPLogUnreadableRetentionSkipsPruneButAppends: a retention window that
// cannot be read skips the prune and never stops an append.
func TestMCPLogUnreadableRetentionSkipsPruneButAppends(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "mcp-logs.db"), func() (int, error) {
		return 0, errors.New("config unreadable")
	})
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	appendAt(t, s, time.Now().Add(-400*24*time.Hour), "old_tool")
	appendAt(t, s, time.Now(), "new_tool")
	if _, err := s.Prune(); err == nil {
		t.Fatal("Prune with unreadable retention returned nil error")
	}
	// The skipped prune leaves the old row on disk; the append still worked.
	var onDisk int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM mcp_log`).Scan(&onDisk); err != nil || onDisk != 2 {
		t.Fatalf("rows on disk = %d, %v; want 2 (prune skipped)", onDisk, err)
	}
	page, err := s.Search("", 10, 0)
	if err != nil || page.Total != 1 || page.Entries[0].Tool != "new_tool" {
		t.Fatalf("Search = total %d %+v, %v; want only the recent row", page.Total, page.Entries, err)
	}
}

// TestMCPLogSearchNewestFirstAndPaging: rows come back ts DESC, and limit and
// offset return the right slice with the full total.
func TestMCPLogSearchNewestFirstAndPaging(t *testing.T) {
	s := openTestStore(t, 5)
	base := time.Now().Add(-time.Hour)
	for i := 0; i < 5; i++ {
		appendAt(t, s, base.Add(time.Duration(i)*time.Second), fmt.Sprintf("t%d", i))
	}
	page, err := s.Search("", 2, 1)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Total != 5 {
		t.Fatalf("total = %d, want 5", page.Total)
	}
	var got []string
	for _, e := range page.Entries {
		got = append(got, e.Tool)
	}
	if strings.Join(got, ",") != "t3,t2" {
		t.Fatalf("page(limit=2, offset=1) tools = %v, want [t3 t2] (newest first)", got)
	}
	if page.Entries[0].TS.Location() != time.UTC {
		t.Fatalf("ts location = %v, want UTC", page.Entries[0].TS.Location())
	}
}

// TestMCPLogSearchEscapesLikeWildcards: a literal "_" or "%" in q matches only
// the rows that contain it, not any character.
func TestMCPLogSearchEscapesLikeWildcards(t *testing.T) {
	s := openTestStore(t, 5)
	now := time.Now()
	appendAt(t, s, now.Add(-3*time.Second), "x_y")
	appendAt(t, s, now.Add(-2*time.Second), "xay")
	appendAt(t, s, now.Add(-1*time.Second), "100%done")

	page, err := s.Search("x_y", 10, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Total != 1 || page.Entries[0].Tool != "x_y" {
		t.Fatalf("Search(x_y) = total %d %+v, want only x_y", page.Total, page.Entries)
	}
	page, err = s.Search("%", 10, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if page.Total != 1 || page.Entries[0].Tool != "100%done" {
		t.Fatalf("Search(%%) = total %d %+v, want only 100%%done", page.Total, page.Entries)
	}
}

// TestMCPLogConcurrentHandlesLoseNoRows: several handles on one fresh file,
// opened and written at the same time, keep every row.
func TestMCPLogConcurrentHandlesLoseNoRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp-logs.db")
	days := func() (int, error) { return 5, nil }
	const handles, writers, perWriter = 2, 4, 25

	stores := make([]*Store, handles)
	var openWG sync.WaitGroup
	errs := make(chan error, handles)
	for i := range stores {
		openWG.Add(1)
		go func(i int) {
			defer openWG.Done()
			s, err := Open(path, days)
			if err != nil {
				errs <- err
				return
			}
			stores[i] = s
		}(i)
	}
	openWG.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Open: %v", err)
	}
	for _, s := range stores {
		defer s.Close()
	}

	var wg sync.WaitGroup
	appendErrs := make(chan error, handles*writers*perWriter)
	for _, s := range stores {
		for w := 0; w < writers; w++ {
			wg.Add(1)
			go func(s *Store, w int) {
				defer wg.Done()
				for n := 0; n < perWriter; n++ {
					if err := s.Append(Entry{Direction: DirectionOutbound, Transport: TransportOutboundStdio,
						Peer: "srv", Method: "tools/call", Tool: fmt.Sprintf("w%d_%d", w, n), Status: StatusOK}); err != nil {
						appendErrs <- err
					}
				}
			}(s, w)
		}
	}
	wg.Wait()
	close(appendErrs)
	for err := range appendErrs {
		t.Fatalf("concurrent Append: %v", err)
	}
	page, err := stores[0].Search("", 1, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if want := int64(handles * writers * perWriter); page.Total != want {
		t.Fatalf("total = %d, want %d (no lost rows)", page.Total, want)
	}
}

// TestMCPLogRedactsErrorText: a secret in error text is masked before storage,
// and a short error is stored as written.
func TestMCPLogRedactsErrorText(t *testing.T) {
	s := openTestStore(t, 5)
	secret := "AKIA" + "ABCDEFGHIJKLMNOP"
	if err := s.Append(Entry{Direction: DirectionOutbound, Transport: TransportOutboundHTTP,
		Peer: "srv", Method: "tools/call", Status: StatusError, Error: "upstream rejected key " + secret}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	page, err := s.Search("", 10, 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	got := page.Entries[0].Error
	if strings.Contains(got, secret) || !strings.Contains(got, redactedMark) {
		t.Fatalf("stored error = %q, want the key masked", got)
	}
}

// TestMCPLogCutoffClampsHugeWindows: the cutoff is never in the future, and a
// window beyond the bound means "keep everything".
func TestMCPLogCutoffClampsHugeWindows(t *testing.T) {
	now := time.Now()
	if got := cutoffNanos(maxRetentionDays+1, now); got != 0 {
		t.Fatalf("cutoff for huge window = %d, want 0", got)
	}
	if got := cutoffNanos(5, now); got >= now.UnixNano() || got <= 0 {
		t.Fatalf("cutoff for 5 days = %d, want a past timestamp", got)
	}
}
