package artifacts

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/u007/ocode/internal/filelock"

	sqlite "modernc.org/sqlite"
)

// ErrNotFound is returned when a requested row does not exist.
var ErrNotFound = errors.New("artifacts: not found")

// ErrInviteExpired is returned when an invitation is past its TTL.
var ErrInviteExpired = errors.New("artifacts: invite expired")

// ErrInviteAlreadyAccepted is returned when an invitation was already accepted.
var ErrInviteAlreadyAccepted = errors.New("artifacts: invite already accepted")

// InviteTTL is the default lifetime of an invitation from invited_at.
const InviteTTL = 7 * 24 * time.Hour

// inviteTTL returns the effective invitation lifetime. OCODE_ARTIFACT_INVITE_TTL_DAYS
// overrides the default; a missing, non-numeric, or non-positive value falls
// back to InviteTTL so a bad env var can never make invites permanent.
func inviteTTL() time.Duration {
	v := strings.TrimSpace(os.Getenv("OCODE_ARTIFACT_INVITE_TTL_DAYS"))
	if v == "" {
		return InviteTTL
	}
	days, err := strconv.Atoi(v)
	if err != nil || days <= 0 {
		return InviteTTL
	}
	return time.Duration(days) * 24 * time.Hour
}

// ErrAlreadyRevoked is returned when revoking a token that is already revoked.
var ErrAlreadyRevoked = errors.New("artifacts: token already revoked")

// ErrLocked is returned when the store cannot acquire its cross-process
// advisory lock (a peer holds it) and the operation is skipped rather than
// run unlocked.
var ErrLocked = errors.New("artifacts: store locked by another process")

type Store struct {
	mu    sync.Mutex
	dir   string
	db    *sql.DB
	blobs *BlobStore

	// lastAccessPrune is the unix-nano timestamp of the last access-log prune
	// ATTEMPT (success or failure). Atomic so the serve path can throttle
	// without taking a lock; a failing prune retries after the interval, not
	// on every request.
	lastAccessPrune atomic.Int64
}

func openDB(path string) (*sql.DB, error) {
	escaped := strings.ReplaceAll(path, "%", "%25")
	escaped = strings.ReplaceAll(escaped, "?", "%3F")
	escaped = strings.ReplaceAll(escaped, "#", "%23")
	dsn := fmt.Sprintf("file:%s?_txlock=immediate&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", escaped)
	return sql.Open("sqlite", dsn)
}

// NewStore opens (or creates) an artifact store rooted at dir.
func NewStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("artifacts: create dir: %w", err)
	}
	db, err := openDB(filepath.Join(dir, "artifacts.db"))
	if err != nil {
		return nil, fmt.Errorf("artifacts: open db: %w", err)
	}
	bs, err := NewBlobStore(dir)
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{dir: dir, db: db, blobs: bs}, nil
}

func (s *Store) Close() error {
	return s.withLock(func() error {
		if s.db != nil {
			return s.db.Close()
		}
		return nil
	})
}

// Migrate creates the schema if needed.
func (s *Store) Migrate() error {
	return s.withLock(func() error {
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("artifacts: begin migrate: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		stmts := []string{
			`CREATE TABLE IF NOT EXISTS artifacts (
			id TEXT PRIMARY KEY,
			project_host TEXT NOT NULL DEFAULT '',
			project_path TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			created_by TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			hosting_mode TEXT NOT NULL DEFAULT '',
			hub_token TEXT NOT NULL DEFAULT ''
		)`,
			`CREATE TABLE IF NOT EXISTS artifact_versions (
			id TEXT PRIMARY KEY,
			artifact_id TEXT NOT NULL,
			version TEXT NOT NULL DEFAULT '',
			entrypoint TEXT NOT NULL DEFAULT '',
			blob_manifest_hash TEXT NOT NULL DEFAULT '',
			size_bytes INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			build_cmd TEXT NOT NULL DEFAULT '',
			build_log_path TEXT NOT NULL DEFAULT '',
			schema_version INTEGER NOT NULL DEFAULT 0,
			FOREIGN KEY (artifact_id) REFERENCES artifacts(id)
		)`,
			`CREATE TABLE IF NOT EXISTS artifact_files (
			version_id TEXT NOT NULL,
			path TEXT NOT NULL,
			blob_hash TEXT NOT NULL,
			size INTEGER NOT NULL DEFAULT 0,
			mode TEXT NOT NULL DEFAULT '',
			mime TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (version_id) REFERENCES artifact_versions(id),
			PRIMARY KEY (version_id, path)
		)`,
			`CREATE TABLE IF NOT EXISTS access_tokens (
			id TEXT PRIMARY KEY,
			artifact_id TEXT NOT NULL,
			token_hash TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT '',
			expires_at TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			revoked_at TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL DEFAULT '',
			label TEXT NOT NULL DEFAULT '',
			FOREIGN KEY (artifact_id) REFERENCES artifacts(id)
		)`,
			`CREATE TABLE IF NOT EXISTS allowlist (
			artifact_id TEXT NOT NULL,
			email TEXT NOT NULL,
			invited_at TEXT NOT NULL,
			accepted_at TEXT NOT NULL DEFAULT '',
			invite_token_hash TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (artifact_id, email),
			FOREIGN KEY (artifact_id) REFERENCES artifacts(id)
		)`,
			`CREATE TABLE IF NOT EXISTS access_log (
			artifact_id TEXT NOT NULL,
			token_id TEXT NOT NULL DEFAULT '',
			ip TEXT NOT NULL DEFAULT '',
			ua TEXT NOT NULL DEFAULT '',
			path TEXT NOT NULL DEFAULT '',
			status INTEGER NOT NULL DEFAULT 0,
			ts TEXT NOT NULL
		)`,
		}
		for _, st := range stmts {
			if _, err := tx.Exec(st); err != nil {
				return fmt.Errorf("artifacts: migrate exec: %w", err)
			}
		}
		// Additive column for stores created before hub publishing existed.
		// SQLite has no ADD COLUMN IF NOT EXISTS, so probe first.
		var hasHubToken int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('artifacts') WHERE name = 'hub_token'`).Scan(&hasHubToken); err != nil {
			return fmt.Errorf("artifacts: migrate probe hub_token: %w", err)
		}
		if hasHubToken == 0 {
			if _, err := tx.Exec(`ALTER TABLE artifacts ADD COLUMN hub_token TEXT NOT NULL DEFAULT ''`); err != nil {
				return fmt.Errorf("artifacts: migrate add hub_token: %w", err)
			}
		}
		return tx.Commit()
	})
}

func newID(prefix string) (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("artifacts: rand read: %w", err)
	}
	return prefix + hex.EncodeToString(b[:]), nil
}

func parseTime(s string) time.Time {
	if s == "" {
		return time.Time{}
	}
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t2, err2 := time.Parse(time.RFC3339, s)
		if err2 != nil {
			return time.Time{}
		}
		return t2
	}
	return t
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// withLock acquires the cross-process advisory lock (and the in-process mutex)
// for the duration of fn. Contention is reported as ErrLocked.
func (s *Store) withLock(fn func() error) error {
	if err := os.MkdirAll(s.dir, 0755); err != nil {
		return fmt.Errorf("artifacts: mkdir: %w", err)
	}
	err := filelock.WithFileLockTimeout(filepath.Join(s.dir, "artifacts.lock"), 5*time.Second, func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		return fn()
	})
	if err != nil && isLockTimeout(err) {
		return fmt.Errorf("%w: %v", ErrLocked, err)
	}
	return err
}

func isLockTimeout(err error) bool {
	return err != nil && strings.Contains(err.Error(), "timeout waiting for lock")
}

// CreateArtifact inserts a new artifact. ID generated if empty.
func (s *Store) CreateArtifact(a Artifact) (Artifact, error) {
	err := s.withLock(func() error {
		if a.ID == "" {
			id, err := newID("art_")
			if err != nil {
				return err
			}
			a.ID = id
		}
		if a.CreatedAt.IsZero() {
			a.CreatedAt = time.Now().UTC()
		}
		_, err := s.db.Exec(
			`INSERT INTO artifacts (id, project_host, project_path, name, created_at, created_by, status, hosting_mode) VALUES (?,?,?,?,?,?,?,?)`,
			a.ID, a.ProjectHost, a.ProjectPath, a.Name, fmtTime(a.CreatedAt), a.CreatedBy, a.Status, a.HostingMode,
		)
		if err != nil {
			if isConstraintErr(err) {
				return fmt.Errorf("artifacts: create artifact duplicate id: %w", err)
			}
			return fmt.Errorf("artifacts: create artifact: %w", err)
		}
		return nil
	})
	if err != nil {
		return Artifact{}, err
	}
	return a, nil
}

func isConstraintErr(err error) bool {
	var e *sqlite.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code()&0xff == 19
}

// GetArtifact fetches an artifact by id.
func (s *Store) GetArtifact(id string) (Artifact, error) {
	var a Artifact
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT id, project_host, project_path, name, created_at, created_by, status, hosting_mode FROM artifacts WHERE id = ?`, id)
		var created string
		err := row.Scan(&a.ID, &a.ProjectHost, &a.ProjectPath, &a.Name, &created, &a.CreatedBy, &a.Status, &a.HostingMode)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: get artifact: %w", err)
		}
		a.CreatedAt = parseTime(created)
		return nil
	})
	if err != nil {
		return Artifact{}, err
	}
	return a, nil
}

// ListArtifacts returns artifacts paginated and sorted (newest first).
func (s *Store) ListArtifacts(limit, offset int) ([]Artifact, error) {
	var out []Artifact
	err := s.withLock(func() error {
		if limit <= 0 {
			limit = 50
		}
		if offset < 0 {
			offset = 0
		}
		rows, err := s.db.Query(`SELECT id, project_host, project_path, name, created_at, created_by, status, hosting_mode FROM artifacts ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, limit, offset)
		if err != nil {
			return fmt.Errorf("artifacts: list artifacts: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var a Artifact
			var created string
			if err := rows.Scan(&a.ID, &a.ProjectHost, &a.ProjectPath, &a.Name, &created, &a.CreatedBy, &a.Status, &a.HostingMode); err != nil {
				return err
			}
			a.CreatedAt = parseTime(created)
			out = append(out, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if out == nil {
			out = []Artifact{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PublishVersion inserts a version and its files in one transaction.
func (s *Store) PublishVersion(v Version, files []File) (Version, error) {
	err := s.withLock(func() error {
		if v.ID == "" {
			id, err := newID("ver_")
			if err != nil {
				return err
			}
			v.ID = id
		}
		if v.CreatedAt.IsZero() {
			v.CreatedAt = time.Now().UTC()
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("artifacts: begin publish: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM artifacts WHERE id = ?`, v.ArtifactID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		_, err = tx.Exec(
			`INSERT INTO artifact_versions (id, artifact_id, version, entrypoint, blob_manifest_hash, size_bytes, created_at, build_cmd, build_log_path, schema_version) VALUES (?,?,?,?,?,?,?,?,?,?)`,
			v.ID, v.ArtifactID, v.Version, v.Entrypoint, v.BlobManifestHash, v.SizeBytes, fmtTime(v.CreatedAt), v.BuildCmd, v.BuildLogPath, v.SchemaVersion,
		)
		if err != nil {
			return fmt.Errorf("artifacts: insert version: %w", err)
		}
		for i := range files {
			files[i].VersionID = v.ID
			_, err = tx.Exec(
				`INSERT INTO artifact_files (version_id, path, blob_hash, size, mode, mime) VALUES (?,?,?,?,?,?)`,
				files[i].VersionID, files[i].Path, files[i].BlobHash, files[i].Size, files[i].Mode, files[i].Mime,
			)
			if err != nil {
				return fmt.Errorf("artifacts: insert file: %w", err)
			}
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return Version{}, err
	}
	return v, nil
}

// GetVersion fetches a version by id.
func (s *Store) GetVersion(id string) (Version, error) {
	var v Version
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT id, artifact_id, version, entrypoint, blob_manifest_hash, size_bytes, created_at, build_cmd, build_log_path, schema_version FROM artifact_versions WHERE id = ?`, id)
		var created string
		err := row.Scan(&v.ID, &v.ArtifactID, &v.Version, &v.Entrypoint, &v.BlobManifestHash, &v.SizeBytes, &created, &v.BuildCmd, &v.BuildLogPath, &v.SchemaVersion)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: get version: %w", err)
		}
		v.CreatedAt = parseTime(created)
		return nil
	})
	if err != nil {
		return Version{}, err
	}
	return v, nil
}

// ListVersions returns versions for an artifact sorted oldest first.
func (s *Store) ListVersions(artifactID string) ([]Version, error) {
	var out []Version
	err := s.withLock(func() error {
		rows, err := s.db.Query(`SELECT id, artifact_id, version, entrypoint, blob_manifest_hash, size_bytes, created_at, build_cmd, build_log_path, schema_version FROM artifact_versions WHERE artifact_id = ? ORDER BY created_at ASC, id ASC`, artifactID)
		if err != nil {
			return fmt.Errorf("artifacts: list versions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var v Version
			var created string
			if err := rows.Scan(&v.ID, &v.ArtifactID, &v.Version, &v.Entrypoint, &v.BlobManifestHash, &v.SizeBytes, &created, &v.BuildCmd, &v.BuildLogPath, &v.SchemaVersion); err != nil {
				return err
			}
			v.CreatedAt = parseTime(created)
			out = append(out, v)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if out == nil {
			out = []Version{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// artifactExists reports whether an artifact with the given id exists.
func (s *Store) artifactExists(id string) (bool, error) {
	var c int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM artifacts WHERE id = ?`, id).Scan(&c); err != nil {
		return false, err
	}
	return c > 0, nil
}

// MintToken inserts a new access token.
func (s *Store) MintToken(t AccessToken) (AccessToken, error) {
	err := s.withLock(func() error {
		ok, err := s.artifactExists(t.ArtifactID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if t.ID == "" {
			id, err := newID("tok_")
			if err != nil {
				return err
			}
			t.ID = id
		}
		if t.CreatedAt.IsZero() {
			t.CreatedAt = time.Now().UTC()
		}
		_, err = s.db.Exec(
			`INSERT INTO access_tokens (id, artifact_id, token_hash, kind, expires_at, created_at, revoked_at, password_hash, label) VALUES (?,?,?,?,?,?,?,?,?)`,
			t.ID, t.ArtifactID, t.TokenHash, t.Kind, fmtTime(t.ExpiresAt), fmtTime(t.CreatedAt), fmtTime(t.RevokedAt), t.PasswordHash, t.Label,
		)
		if err != nil {
			return fmt.Errorf("artifacts: mint token: %w", err)
		}
		return nil
	})
	if err != nil {
		return AccessToken{}, err
	}
	return t, nil
}

// GetTokenByHash fetches a token by its hash.
func (s *Store) GetTokenByHash(hash string) (AccessToken, error) {
	var t AccessToken
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT id, artifact_id, token_hash, kind, expires_at, created_at, revoked_at, password_hash, label FROM access_tokens WHERE token_hash = ?`, hash)
		var expires, created, revoked string
		err := row.Scan(&t.ID, &t.ArtifactID, &t.TokenHash, &t.Kind, &expires, &created, &revoked, &t.PasswordHash, &t.Label)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: get token: %w", err)
		}
		t.ExpiresAt = parseTime(expires)
		t.CreatedAt = parseTime(created)
		t.RevokedAt = parseTime(revoked)
		return nil
	})
	if err != nil {
		return AccessToken{}, err
	}
	return t, nil
}

// RevokeToken sets revoked_at for a token. Already-revoked returns ErrAlreadyRevoked.
func (s *Store) RevokeToken(id string) error {
	return s.withLock(func() error {
		var revoked string
		err := s.db.QueryRow(`SELECT revoked_at FROM access_tokens WHERE id = ?`, id).Scan(&revoked)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("artifacts: revoke token lookup: %w", err)
		}
		if revoked != "" {
			return ErrAlreadyRevoked
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err = s.db.Exec(`UPDATE access_tokens SET revoked_at = ? WHERE id = ?`, now, id)
		if err != nil {
			return fmt.Errorf("artifacts: revoke token: %w", err)
		}
		return nil
	})
}

// AddAllowEntry inserts an allow-list entry.
func (s *Store) AddAllowEntry(e AllowEntry) error {
	return s.withLock(func() error {
		ok, err := s.artifactExists(e.ArtifactID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if e.InvitedAt.IsZero() {
			e.InvitedAt = time.Now().UTC()
		}
		_, err = s.db.Exec(
			`INSERT INTO allowlist (artifact_id, email, invited_at, accepted_at, invite_token_hash) VALUES (?,?,?,?,?)`,
			e.ArtifactID, e.Email, fmtTime(e.InvitedAt), fmtTime(e.AcceptedAt), e.InviteTokenHash,
		)
		if err != nil {
			return fmt.Errorf("artifacts: add allow entry: %w", err)
		}
		return nil
	})
}

// GetAllowEntry fetches an allow-list entry.
func (s *Store) GetAllowEntry(artifactID, email string) (AllowEntry, error) {
	var e AllowEntry
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT artifact_id, email, invited_at, accepted_at, invite_token_hash FROM allowlist WHERE artifact_id = ? AND email = ?`, artifactID, email)
		var invited, accepted string
		err := row.Scan(&e.ArtifactID, &e.Email, &invited, &accepted, &e.InviteTokenHash)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: get allow entry: %w", err)
		}
		e.InvitedAt = parseTime(invited)
		e.AcceptedAt = parseTime(accepted)
		return nil
	})
	if err != nil {
		return AllowEntry{}, err
	}
	return e, nil
}

// AcceptInvite accepts an invitation by invite token hash.
func (s *Store) AcceptInvite(inviteTokenHash string) (AllowEntry, error) {
	var e AllowEntry
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT artifact_id, email, invited_at, accepted_at, invite_token_hash FROM allowlist WHERE invite_token_hash = ? LIMIT 1`, inviteTokenHash)
		var invited, accepted string
		err := row.Scan(&e.ArtifactID, &e.Email, &invited, &accepted, &e.InviteTokenHash)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: accept invite lookup: %w", err)
		}
		if !parseTime(accepted).IsZero() {
			return ErrInviteAlreadyAccepted
		}
		e.InvitedAt = parseTime(invited)
		if !e.InvitedAt.IsZero() && time.Since(e.InvitedAt) > inviteTTL() {
			return ErrInviteExpired
		}
		now := time.Now().UTC()
		_, err = s.db.Exec(`UPDATE allowlist SET accepted_at = ?, invite_token_hash = '' WHERE artifact_id = ? AND email = ?`, fmtTime(now), e.ArtifactID, e.Email)
		if err != nil {
			return fmt.Errorf("artifacts: accept invite update: %w", err)
		}
		e.AcceptedAt = now
		e.InviteTokenHash = ""
		return nil
	})
	if err != nil {
		return AllowEntry{}, err
	}
	return e, nil
}

// LogAccess inserts an access log entry.
func (s *Store) LogAccess(e AccessLogEntry) error {
	return s.withLock(func() error {
		ok, err := s.artifactExists(e.ArtifactID)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		if e.TS.IsZero() {
			e.TS = time.Now().UTC()
		}
		_, err = s.db.Exec(
			`INSERT INTO access_log (artifact_id, token_id, ip, ua, path, status, ts) VALUES (?,?,?,?,?,?,?)`,
			e.ArtifactID, e.TokenID, e.IP, e.UA, e.Path, e.Status, fmtTime(e.TS),
		)
		if err != nil {
			return fmt.Errorf("artifacts: log access: %w", err)
		}
		return nil
	})
}

// accessLogPruneInterval bounds how often the serve path triggers a retention
// prune. The timestamp is the last ATTEMPT (success or failure), so a failing
// prune retries after this interval rather than on every request.
const accessLogPruneInterval = time.Hour

// PruneAccessLogOlderThan deletes access-log rows older than maxAge and returns
// the number removed. maxAge <= 0 keeps rows forever and is a no-op.
func (s *Store) PruneAccessLogOlderThan(maxAge time.Duration) (int64, error) {
	if maxAge <= 0 {
		return 0, nil
	}
	cutoff := fmtTime(time.Now().UTC().Add(-maxAge))
	var n int64
	err := s.withLock(func() error {
		res, err := s.db.Exec(`DELETE FROM access_log WHERE ts < ?`, cutoff)
		if err != nil {
			return fmt.Errorf("artifacts: prune access log: %w", err)
		}
		n, _ = res.RowsAffected()
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// MaybePruneAccessLog runs PruneAccessLogOlderThan at most once per
// accessLogPruneInterval. It records the attempt BEFORE running so concurrent
// callers do not stampede; a failed prune is retried on the next interval. A
// prune failure is logged and never fails the caller (it is best-effort).
func (s *Store) MaybePruneAccessLog(maxAge time.Duration) {
	if maxAge <= 0 {
		return
	}
	now := time.Now().UTC()
	prev := s.lastAccessPrune.Load()
	if prev != 0 && now.Sub(time.Unix(0, prev)) < accessLogPruneInterval {
		return
	}
	if !s.lastAccessPrune.CompareAndSwap(prev, now.UnixNano()) {
		return
	}
	if _, err := s.PruneAccessLogOlderThan(maxAge); err != nil {
		log.Printf("artifacts: access-log prune: %v", err)
	}
}

// GC removes unreferenced blobs.
func (s *Store) GC() error {
	return s.withLock(func() error {
		rows, err := s.db.Query(`SELECT blob_hash FROM artifact_files`)
		if err != nil {
			return fmt.Errorf("artifacts: gc query: %w", err)
		}
		defer rows.Close()
		ref := map[string]bool{}
		for rows.Next() {
			var h string
			if err := rows.Scan(&h); err != nil {
				return err
			}
			ref[h] = true
		}
		if err := rows.Err(); err != nil {
			return err
		}
		return s.blobs.GCUnreferenced(ref)
	})
}

// PruneExpiredTokens deletes access tokens whose expires_at is in the past.
func (s *Store) PruneExpiredTokens() error {
	return s.withLock(func() error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		_, err := s.db.Exec(`DELETE FROM access_tokens WHERE expires_at != '' AND expires_at < ?`, now)
		if err != nil {
			return fmt.Errorf("artifacts: prune expired tokens: %w", err)
		}
		return nil
	})
}

// DeleteArtifact removes an artifact and all its versions/files/tokens/allowlist/logs.
func (s *Store) DeleteArtifact(id string) error {
	return s.withLock(func() error {
		ok, err := s.artifactExists(id)
		if err != nil {
			return err
		}
		if !ok {
			return ErrNotFound
		}
		tx, err := s.db.Begin()
		if err != nil {
			return fmt.Errorf("artifacts: begin delete: %w", err)
		}
		defer func() { _ = tx.Rollback() }()
		for _, q := range []string{
			`DELETE FROM access_log WHERE artifact_id = ?`,
			`DELETE FROM allowlist WHERE artifact_id = ?`,
			`DELETE FROM access_tokens WHERE artifact_id = ?`,
		} {
			if _, err := tx.Exec(q, id); err != nil {
				return fmt.Errorf("artifacts: delete child rows: %w", err)
			}
		}
		// delete files for versions of this artifact
		rows, err := tx.Query(`SELECT id FROM artifact_versions WHERE artifact_id = ?`, id)
		if err != nil {
			return err
		}
		var vids []string
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return err
			}
			vids = append(vids, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, v := range vids {
			if _, err := tx.Exec(`DELETE FROM artifact_files WHERE version_id = ?`, v); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM artifact_versions WHERE artifact_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM artifacts WHERE id = ?`, id); err != nil {
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
		return nil
	})
}

// RevokeAllTokens marks every token for an artifact as revoked.
func (s *Store) RevokeAllTokens(artifactID string) error {
	return s.withLock(func() error {
		_, err := s.db.Exec(`UPDATE access_tokens SET revoked_at = ? WHERE artifact_id = ? AND (revoked_at IS NULL OR revoked_at = '')`, fmtTime(time.Now().UTC()), artifactID)
		if err != nil {
			return fmt.Errorf("artifacts: revoke all tokens: %w", err)
		}
		return nil
	})
}

// GetVersionFiles returns files for a version.
func (s *Store) GetVersionFiles(versionID string) ([]File, error) {
	var out []File
	err := s.withLock(func() error {
		rows, err := s.db.Query(`SELECT version_id, path, blob_hash, size, mode, mime FROM artifact_files WHERE version_id = ?`, versionID)
		if err != nil {
			return fmt.Errorf("artifacts: get version files: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var f File
			if err := rows.Scan(&f.VersionID, &f.Path, &f.BlobHash, &f.Size, &f.Mode, &f.Mime); err != nil {
				return err
			}
			out = append(out, f)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if out == nil {
			out = []File{}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// PutBlob stores data in the blob store and returns its hash.
func (s *Store) PutBlob(data []byte) (string, error) {
	return s.blobs.Put(data)
}

// GetBlob reads a blob by hash.
func (s *Store) GetBlob(hash string) ([]byte, error) {
	return s.blobs.Get(hash)
}

// DB exposes the underlying *sql.DB for handler-level queries.
func (s *Store) DB() *sql.DB { return s.db }

// SetArtifactStatus sets an artifact's lifecycle status ("active" = live,
// "unpublished" = not served). Returns ErrNotFound for an unknown id.
func (s *Store) SetArtifactStatus(id, status string) error {
	return s.withLock(func() error {
		res, err := s.db.Exec(`UPDATE artifacts SET status = ? WHERE id = ?`, status, id)
		if err != nil {
			return fmt.Errorf("artifacts: set status: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// SetArtifactHubToken stores the public token the hub was given for this
// artifact, so a re-publish reuses the same link. The hub stores only its
// sha256; this local copy is the client's only way to rebuild the URL.
func (s *Store) SetArtifactHubToken(id, token string) error {
	return s.withLock(func() error {
		res, err := s.db.Exec(`UPDATE artifacts SET hub_token = ? WHERE id = ?`, token, id)
		if err != nil {
			return fmt.Errorf("artifacts: set hub token: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// GetArtifactHubToken returns the stored hub public token (empty if none).
func (s *Store) GetArtifactHubToken(id string) (string, error) {
	var token string
	err := s.withLock(func() error {
		return s.db.QueryRow(`SELECT hub_token FROM artifacts WHERE id = ?`, id).Scan(&token)
	})
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", fmt.Errorf("artifacts: get hub token: %w", err)
	}
	return token, nil
}

// artifactHubTokenChunk bounds the IN (...) list of GetArtifactHubTokens so a
// large page of artifacts stays under SQLite's bound-parameter limit.
const artifactHubTokenChunk = 500

// GetArtifactHubTokens returns the stored hub public token for each id that
// has one, using one query per chunk of ids. Ids with no token (or no row)
// are absent from the map, so a missing key means "no share link".
func (s *Store) GetArtifactHubTokens(ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	err := s.withLock(func() error {
		for start := 0; start < len(ids); start += artifactHubTokenChunk {
			end := start + artifactHubTokenChunk
			if end > len(ids) {
				end = len(ids)
			}
			chunk := ids[start:end]
			placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
			args := make([]any, len(chunk))
			for i, id := range chunk {
				args[i] = id
			}
			rows, err := s.db.Query(`SELECT id, hub_token FROM artifacts WHERE hub_token <> '' AND id IN (`+placeholders+`)`, args...)
			if err != nil {
				return fmt.Errorf("artifacts: get hub tokens: %w", err)
			}
			for rows.Next() {
				var id, token string
				if err := rows.Scan(&id, &token); err != nil {
					rows.Close()
					return fmt.Errorf("artifacts: scan hub token: %w", err)
				}
				out[id] = token
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return fmt.Errorf("artifacts: iterate hub tokens: %w", err)
			}
			rows.Close()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// HasAllowlist reports whether the artifact has any allow-list entry. An
// artifact with entries is email-gated; one without is not.
func (s *Store) HasAllowlist(artifactID string) (bool, error) {
	var n int
	err := s.withLock(func() error {
		return s.db.QueryRow(`SELECT COUNT(*) FROM allowlist WHERE artifact_id = ?`, artifactID).Scan(&n)
	})
	if err != nil {
		return false, fmt.Errorf("artifacts: allowlist count: %w", err)
	}
	return n > 0, nil
}

// AcceptArtifactInvite accepts the single-use invite identified by its hash,
// scoped to one artifact: an invite minted for artifact A never accepts on B.
// The invite hash is KEPT after acceptance so GetAcceptedAllowEntryByInviteHash
// can later verify the access cookie; removing the allow-list row revokes it.
func (s *Store) AcceptArtifactInvite(artifactID, inviteTokenHash string) (AllowEntry, error) {
	var e AllowEntry
	if inviteTokenHash == "" {
		return AllowEntry{}, ErrNotFound
	}
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT artifact_id, email, invited_at, accepted_at, invite_token_hash FROM allowlist WHERE artifact_id = ? AND invite_token_hash = ? LIMIT 1`, artifactID, inviteTokenHash)
		var invited, accepted string
		if err := row.Scan(&e.ArtifactID, &e.Email, &invited, &accepted, &e.InviteTokenHash); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: accept artifact invite lookup: %w", err)
		}
		if !parseTime(accepted).IsZero() {
			return errors.New("artifacts: invite already accepted")
		}
		e.InvitedAt = parseTime(invited)
		now := time.Now().UTC()
		if !e.InvitedAt.IsZero() && now.Sub(e.InvitedAt) > inviteTTL() {
			return ErrInviteExpired
		}
		if _, err := s.db.Exec(`UPDATE allowlist SET accepted_at = ? WHERE artifact_id = ? AND email = ?`, fmtTime(now), e.ArtifactID, e.Email); err != nil {
			return fmt.Errorf("artifacts: accept artifact invite update: %w", err)
		}
		e.AcceptedAt = now
		return nil
	})
	if err != nil {
		return AllowEntry{}, err
	}
	return e, nil
}

// GetAcceptedAllowEntryByInviteHash returns the accepted allow-list entry that
// was invited with this hash for this artifact, or ErrNotFound. A pending
// (never accepted) invite does not verify.
func (s *Store) GetAcceptedAllowEntryByInviteHash(artifactID, inviteTokenHash string) (AllowEntry, error) {
	var e AllowEntry
	if inviteTokenHash == "" {
		return AllowEntry{}, ErrNotFound
	}
	err := s.withLock(func() error {
		row := s.db.QueryRow(`SELECT artifact_id, email, invited_at, accepted_at, invite_token_hash FROM allowlist WHERE artifact_id = ? AND invite_token_hash = ? AND accepted_at <> '' LIMIT 1`, artifactID, inviteTokenHash)
		var invited, accepted string
		if err := row.Scan(&e.ArtifactID, &e.Email, &invited, &accepted, &e.InviteTokenHash); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("artifacts: accepted invite lookup: %w", err)
		}
		e.InvitedAt = parseTime(invited)
		e.AcceptedAt = parseTime(accepted)
		return nil
	})
	if err != nil {
		return AllowEntry{}, err
	}
	return e, nil
}

// ListTokensByArtifact returns all tokens for an artifact.
func (s *Store) ListTokensByArtifact(artifactID string) ([]AccessToken, error) {
	return s.ListTokens(artifactID)
}

// ListTokens returns all tokens for an artifact.
func (s *Store) ListTokens(artifactID string) ([]AccessToken, error) {
	var out []AccessToken
	err := s.withLock(func() error {
		rows, err := s.db.Query(`SELECT id, artifact_id, token_hash, kind, expires_at, created_at, revoked_at, password_hash, label FROM access_tokens WHERE artifact_id = ? ORDER BY created_at ASC, id ASC`, artifactID)
		if err != nil {
			return fmt.Errorf("artifacts: list tokens: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var t AccessToken
			var expires, created, revoked string
			if err := rows.Scan(&t.ID, &t.ArtifactID, &t.TokenHash, &t.Kind, &expires, &created, &revoked, &t.PasswordHash, &t.Label); err != nil {
				return fmt.Errorf("artifacts: scan token: %w", err)
			}
			t.ExpiresAt = parseTime(expires)
			t.CreatedAt = parseTime(created)
			t.RevokedAt = parseTime(revoked)
			out = append(out, t)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("artifacts: list tokens rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []AccessToken{}
	}
	return out, nil
}

// GetTokensByArtifact is an alias.
func (s *Store) GetTokensByArtifact(artifactID string) ([]AccessToken, error) {
	return s.ListTokens(artifactID)
}

// RemoveAllowEntry deletes an allow-list entry.
func (s *Store) RemoveAllowEntry(artifactID, email string) error {
	return s.DeleteAllowEntry(artifactID, email)
}

// DeleteAllowEntry deletes an allow-list entry.
func (s *Store) DeleteAllowEntry(artifactID, email string) error {
	return s.withLock(func() error {
		_, err := s.db.Exec(`DELETE FROM allowlist WHERE artifact_id = ? AND email = ?`, artifactID, email)
		if err != nil {
			return fmt.Errorf("artifacts: delete allow entry: %w", err)
		}
		return nil
	})
}

// ListAllowEntries returns all allow-list entries for an artifact.
func (s *Store) ListAllowEntries(artifactID string) ([]AllowEntry, error) {
	return s.ListAllowlist(artifactID)
}

// ListAllowlist returns all allow-list entries for an artifact.
func (s *Store) ListAllowlist(artifactID string) ([]AllowEntry, error) {
	var out []AllowEntry
	err := s.withLock(func() error {
		rows, err := s.db.Query(`SELECT artifact_id, email, invited_at, accepted_at, invite_token_hash FROM allowlist WHERE artifact_id = ? ORDER BY invited_at ASC, email ASC`, artifactID)
		if err != nil {
			return fmt.Errorf("artifacts: list allow entries: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e AllowEntry
			var invited, accepted string
			if err := rows.Scan(&e.ArtifactID, &e.Email, &invited, &accepted, &e.InviteTokenHash); err != nil {
				return fmt.Errorf("artifacts: scan allow entry: %w", err)
			}
			e.InvitedAt = parseTime(invited)
			e.AcceptedAt = parseTime(accepted)
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("artifacts: list allow entries rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []AllowEntry{}
	}
	return out, nil
}

// ListAccessLog returns access log entries for an artifact.
func (s *Store) ListAccessLog(artifactID string, limit, offset int) ([]AccessLogEntry, error) {
	return s.GetAccessLog(artifactID, limit, offset)
}

// GetAccessLog returns access log entries for an artifact.
func (s *Store) GetAccessLog(artifactID string, limit, offset int) ([]AccessLogEntry, error) {
	var out []AccessLogEntry
	err := s.withLock(func() error {
		rows, err := s.db.Query(`SELECT artifact_id, token_id, ip, ua, path, status, ts FROM access_log WHERE artifact_id = ? ORDER BY ts DESC LIMIT ? OFFSET ?`, artifactID, limit, offset)
		if err != nil {
			return fmt.Errorf("artifacts: list access log: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var e AccessLogEntry
			var ts string
			if err := rows.Scan(&e.ArtifactID, &e.TokenID, &e.IP, &e.UA, &e.Path, &e.Status, &ts); err != nil {
				return fmt.Errorf("artifacts: scan access log: %w", err)
			}
			e.TS = parseTime(ts)
			out = append(out, e)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("artifacts: list access log rows: %w", err)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []AccessLogEntry{}
	}
	return out, nil
}
