package mcplog

import (
	"database/sql"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// pruneInterval is how often Append prunes. Open always prunes once.
const pruneInterval = time.Hour

// maxRetentionDays bounds the cutoff arithmetic. A larger window keeps every
// row, so no day count can move the cutoff into the future and delete all.
const maxRetentionDays = 20000

// defaultRetentionDays is used when a caller passes a window below one day.
const defaultRetentionDays = 5

// searchColumns are the columns q matches, case-insensitively (SQLite LIKE is
// ASCII case-insensitive). session_id is deliberately not searched.
var searchColumns = []string{
	"peer", "method", "tool", "status", "scopes", "detail", "error", "transport", "direction",
}

// Store is one handle on the MCP log database. Several handles, in one process
// or several, may share a file: writes take the SQLite write lock with
// busy_timeout, and the schema is created idempotently.
type Store struct {
	db        *sql.DB
	retention func() (int, error)

	mu        sync.Mutex
	lastPrune time.Time
}

// Page is one search result: the requested slice plus the total that matches.
type Page struct {
	Entries []Entry
	Total   int64
}

// Open opens (creating if needed) the log at path, ensures the schema, and
// prunes once. retention returns the window in days; an error skips pruning
// and never stops appends.
func Open(path string, retention func() (int, error)) (*Store, error) {
	if retention == nil {
		retention = func() (int, error) { return defaultRetentionDays, nil }
	}
	db, err := openDB(path)
	if err != nil {
		return nil, fmt.Errorf("mcplog: open: %w", err)
	}
	// One connection per handle: writes serialize in this process, and the
	// per-statement busy handler covers other processes.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, retention: retention}
	if err := retryBusy(s.migrate); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("mcplog: schema: %w", err)
	}
	if _, err := s.Prune(); err != nil {
		log.Printf("mcp log: prune at open: %v", err)
	}
	s.mu.Lock()
	s.lastPrune = time.Now()
	s.mu.Unlock()
	return s, nil
}

func openDB(path string) (*sql.DB, error) {
	escaped := strings.ReplaceAll(path, "%", "%25")
	escaped = strings.ReplaceAll(escaped, "?", "%3F")
	escaped = strings.ReplaceAll(escaped, "#", "%23")
	dsn := fmt.Sprintf("file:%s?_txlock=immediate&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", escaped)
	return sql.Open("sqlite", dsn)
}

// Close releases the handle.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS mcp_log (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			ts INTEGER NOT NULL,
			direction TEXT NOT NULL DEFAULT '',
			transport TEXT NOT NULL DEFAULT '',
			peer TEXT NOT NULL DEFAULT '',
			method TEXT NOT NULL DEFAULT '',
			tool TEXT NOT NULL DEFAULT '',
			session_id TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			duration_ms INTEGER NOT NULL DEFAULT 0,
			scopes TEXT NOT NULL DEFAULT '',
			detail TEXT NOT NULL DEFAULT '',
			error TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE INDEX IF NOT EXISTS mcp_log_ts ON mcp_log(ts)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Append stores one entry, then prunes if the last prune is over an hour old.
// The write is one IMMEDIATE transaction, so a busy writer waits up to
// busy_timeout instead of failing mid-transaction.
func (s *Store) Append(e Entry) error {
	e = sanitize(e, time.Now())
	err := retryBusy(func() error {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		_, err = tx.Exec(`INSERT INTO mcp_log
			(ts, direction, transport, peer, method, tool, session_id, status, duration_ms, scopes, detail, error)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.TS.UnixNano(), e.Direction, e.Transport, e.Peer, e.Method, e.Tool,
			e.SessionID, e.Status, e.DurationMS, e.Scopes, e.Detail, e.Error)
		if err != nil {
			_ = tx.Rollback()
			return err
		}
		return tx.Commit()
	})
	if err != nil {
		return fmt.Errorf("mcplog: append: %w", err)
	}
	// The window is stamped when a prune is due, not when it succeeds, so an
	// unreadable config costs at most one read an hour, not one per append.
	s.mu.Lock()
	due := time.Since(s.lastPrune) >= pruneInterval
	if due {
		s.lastPrune = time.Now()
	}
	s.mu.Unlock()
	if due {
		if _, err := s.Prune(); err != nil {
			log.Printf("mcp log: prune: %v", err)
		}
	}
	return nil
}

// Prune deletes rows older than the retention window and returns how many went.
// If the window cannot be read, nothing is deleted and the error is returned.
func (s *Store) Prune() (int64, error) {
	days, err := s.retentionDays()
	if err != nil {
		return 0, err
	}
	cutoff := cutoffNanos(days, time.Now())
	var removed int64
	err = retryBusy(func() error {
		res, err := s.db.Exec(`DELETE FROM mcp_log WHERE ts < ?`, cutoff)
		if err != nil {
			return err
		}
		removed, _ = res.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("mcplog: prune: %w", err)
	}
	return removed, nil
}

// retentionDays returns the configured window, or an error when it cannot be read.
func (s *Store) retentionDays() (int, error) {
	days, err := s.retention()
	if err != nil {
		return 0, err
	}
	if days < 1 {
		return defaultRetentionDays, nil
	}
	return days, nil
}

// cutoffNanos is the oldest timestamp a row may have and still be kept.
func cutoffNanos(days int, now time.Time) int64 {
	if days > maxRetentionDays {
		return 0
	}
	return now.AddDate(0, 0, -days).UnixNano()
}

// Search returns one page of rows inside the retention window, newest first
// (ts DESC, id DESC), and the total that matches. q, when non-empty, must
// appear (case-insensitively) in one of searchColumns. limit must be positive;
// offset must not be negative. The caller clamps both.
func (s *Store) Search(q string, limit, offset int) (Page, error) {
	days, err := s.retentionDays()
	if err != nil {
		// An unreadable config must not hide the log; read with the default window.
		log.Printf("mcp log: read retention for search: %v", err)
		days = defaultRetentionDays
	}
	where := "ts >= ?"
	args := []any{cutoffNanos(days, time.Now())}
	if q != "" {
		pattern := "%" + likeEscape(q) + "%"
		parts := make([]string, 0, len(searchColumns))
		for _, col := range searchColumns {
			parts = append(parts, col+" LIKE ? ESCAPE '\\'")
			args = append(args, pattern)
		}
		where += " AND (" + strings.Join(parts, " OR ") + ")"
	}

	var total int64
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM mcp_log WHERE `+where, args...).Scan(&total); err != nil {
		return Page{}, fmt.Errorf("mcplog: count: %w", err)
	}

	rowArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(`SELECT id, ts, direction, transport, peer, method, tool, session_id,
		status, duration_ms, scopes, detail, error
		FROM mcp_log WHERE `+where+` ORDER BY ts DESC, id DESC LIMIT ? OFFSET ?`, rowArgs...)
	if err != nil {
		return Page{}, fmt.Errorf("mcplog: query: %w", err)
	}
	defer rows.Close()
	entries := make([]Entry, 0)
	for rows.Next() {
		var e Entry
		var ts int64
		if err := rows.Scan(&e.ID, &ts, &e.Direction, &e.Transport, &e.Peer, &e.Method, &e.Tool,
			&e.SessionID, &e.Status, &e.DurationMS, &e.Scopes, &e.Detail, &e.Error); err != nil {
			return Page{}, fmt.Errorf("mcplog: scan: %w", err)
		}
		e.TS = time.Unix(0, ts).UTC()
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("mcplog: rows: %w", err)
	}
	return Page{Entries: entries, Total: total}, nil
}

// likeEscape escapes LIKE wildcards with a backslash (ESCAPE '\'). The
// backslash itself is escaped first, so a literal "\" in q stays literal.
func likeEscape(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(q)
}

// retryBusy runs fn, retrying a bounded number of times when SQLite reports the
// database locked. Every fn here is idempotent: a busy error means the statement
// did not commit.
func retryBusy(fn func() error) error {
	var err error
	for attempt := 0; attempt < 8; attempt++ {
		err = fn()
		if err == nil || !isBusyErr(err) {
			return err
		}
		time.Sleep(time.Duration(5*(attempt+1)) * time.Millisecond)
	}
	return err
}

// isBusyErr matches the locked-database text the modernc driver reports for
// SQLITE_BUSY, the same test internal/session uses.
func isBusyErr(err error) bool {
	msg := err.Error()
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "database table is locked")
}
