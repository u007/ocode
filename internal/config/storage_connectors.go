// Package config provides settings persistence for connector framework.
// It operates independently of ocodeconfig.json (separate atomic writer,
// no concurrent-write conflict with the main settings file).
//
// The connectors file holds OAuth tokens (v2 credentials envelope) and
// static storage keys, so it lives under the GLOBAL data dir, in one dedicated
// directory keyed by a hash of the exact project root
// (<GlobalDataDir>/cloud-connectors/<id>/storage-connectors.json), never in a
// project's working tree. The directory is deliberately not paths.ProjectSlug,
// which hashes the git toplevel and would share one file across every project
// in a repository. The cloudconnect secrets file lives beside it. Files written
// by older builds to <project>/.ocode/ are migrated on first read or save: the
// legacy bytes are moved, never rewritten, and a conflicting legacy copy is
// kept in a backup beside the live file.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/u007/ocode/internal/filelock"
	"github.com/u007/ocode/internal/paths"
	"github.com/u007/ocode/internal/secretfile"
)

// ConnectorSettings holds non-secret connector metadata (per-project override).
// Real secrets (OAuth tokens, S3 keys) live in OS keychain, never here.
type ConnectorSettings struct {
	Provider      string `json:"provider"`        // e.g. google-drive, s3, onedrive, gcs
	RootPath      string `json:"root_path"`       // cloud root / bucket / folder
	ProjectSlug   string `json:"project_slug"`    // optional link to project
	MaxCacheBytes int64  `json:"max_cache_bytes"` // cache size limit (0 = unlimited)
}

// StorageConnectorsFile is the persistent settings file format.
// It is saved as plaintext JSON. Encryption is planned but not implemented, so
// nothing secret may be stored in this file.
type StorageConnectorsFile struct {
	Version       string                       `json:"version"`
	Settings      map[string]ConnectorSettings `json:"settings"` // key = provider id
	MaxCacheBytes int64                        `json:"max_cache_bytes"`
}

const connectorsVersion = "v1"

// projectRootKey is the directory id for one project: the first 12 hex chars
// of the sha256 of its canonical root. It hashes the exact root, not the git
// toplevel, so sibling projects in one repository get separate files. A
// project that is its own toplevel gets the same id as paths.ProjectSlug.
func projectRootKey(projectRoot string) string {
	root := CanonicalVeloRoot(projectRoot)
	if runtime.GOOS == "windows" {
		root = strings.ToLower(root)
	}
	sum := sha256.Sum256([]byte(root))
	return hex.EncodeToString(sum[:])[:12]
}

// cloudConnectorsDirName is the one directory under the global data dir that
// holds every per-project cloud connector file. One dedicated directory lets the
// sandbox and the permission guard protect a single path.
const cloudConnectorsDirName = "cloud-connectors"

// File base names of the per-project cloud connector files. The v1 and v2
// connectors file share one name, discriminated by "version".
const (
	connectorsFileName   = "storage-connectors.json"
	cloudSecretsFileName = "cloudconnect-secrets.enc"
)

// liveCloudFilePath is where a per-project cloud connector file lives:
// <GlobalDataDir>/cloud-connectors/<projectRootKey>/<name>. The key is keyed on
// the exact project root, so one project's connections never surface in
// another, even within one git repository. An empty root keeps the unscoped
// <GlobalDataDir>/<name>.
func liveCloudFilePath(projectRoot, name string) string {
	globalDir, err := paths.GlobalDataDir()
	if err != nil {
		// Degraded fallback: keep working against the legacy project path
		// rather than failing every connectors read and save.
		return legacyCloudFilePath(projectRoot, name)
	}
	if projectRoot == "" {
		return filepath.Join(globalDir, name)
	}
	return filepath.Join(globalDir, cloudConnectorsDirName, projectRootKey(projectRoot), name)
}

// legacyCloudFilePath is where older builds wrote a cloud connector file: the
// project's working tree (<root>/.ocode/<name>), or the unscoped global file
// for an empty root.
func legacyCloudFilePath(projectRoot, name string) string {
	if projectRoot != "" {
		return filepath.Join(projectRoot, ".ocode", name)
	}
	globalDir, _ := paths.GlobalDataDir()
	return filepath.Join(globalDir, name)
}

// CloudConnectorsDir returns <GlobalDataDir>/cloud-connectors, the directory
// holding every per-project cloud connector file. The permission guard and the
// sandbox writable-roots spec both name it through this helper.
func CloudConnectorsDir() (string, error) {
	globalDir, err := paths.GlobalDataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(globalDir, cloudConnectorsDirName), nil
}

// StorageConnectorsPath returns the live (global) connectors file path for
// a project root. Exported so the v1-to-v2 migration can stat the live file
// instead of duplicating the layout.
func StorageConnectorsPath(projectRoot string) string {
	return liveCloudFilePath(projectRoot, connectorsFileName)
}

// LegacyStorageConnectorsPath returns the pre-migration connectors file path.
func LegacyStorageConnectorsPath(projectRoot string) string {
	return legacyCloudFilePath(projectRoot, connectorsFileName)
}

// CloudSecretsPath returns the live (global) cloudconnect-secrets.enc path for
// a project root. An empty root gives <GlobalDataDir>/cloudconnect-secrets.enc.
func CloudSecretsPath(projectRoot string) string {
	return liveCloudFilePath(projectRoot, cloudSecretsFileName)
}

// syncDir makes completed renames in dir durable. Windows cannot open a
// directory for fsync, so it is skipped there, where the rename is as durable
// as the OS offers. Elsewhere a failure is returned, because the caller must
// not remove a legacy copy of bytes that are not yet durable.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("open %s to sync it: %w", dir, err)
	}
	defer func() {
		if cerr := d.Close(); cerr != nil {
			log.Printf("config: close %s after sync: %v", dir, cerr)
		}
	}()
	if err := d.Sync(); err != nil {
		return fmt.Errorf("sync %s: %w", dir, err)
	}
	return nil
}

// writeDurable atomically replaces path with data (mode 0600) and fsyncs its
// directory, so the bytes survive a crash before any legacy copy is removed.
func writeDurable(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create connectors dir: %w", err)
	}
	if err := secretfile.WriteFileAtomic(path, data, 0o600); err != nil {
		return err
	}
	return syncDir(dir)
}

// legacyBackupPath names the copy kept when a legacy file and its live file
// differ: the same directory and base name plus the first 12 hex chars of the
// legacy bytes' sha256, so the same bytes always map to the same backup.
func legacyBackupPath(global string, legacyData []byte) string {
	sum := sha256.Sum256(legacyData)
	ext := filepath.Ext(global)
	stem := strings.TrimSuffix(filepath.Base(global), ext)
	return filepath.Join(filepath.Dir(global), stem+".legacy-"+hex.EncodeToString(sum[:])[:12]+ext)
}

// migrateLegacyLocked moves a legacy file to its live location. The caller
// holds the lock for global and must not take it again (flock is not
// reentrant). Cases:
//   - no legacy file: nothing to do
//   - no live file: write the legacy bytes to the live path durably, then remove the legacy file
//   - identical bytes: the live file already holds them, so remove the legacy file
//   - different bytes: keep the live file, write the legacy bytes to a durable backup beside it, then remove the legacy file
//
// The legacy file is removed only after its bytes are durably stored elsewhere.
func migrateLegacyLocked(legacy, global string) error {
	if legacy == global {
		return nil
	}
	// Lstat, so a symlink is judged as itself. A non-regular legacy entry is never
	// read or removed: it stays in place and the save that called us still runs.
	info, err := os.Lstat(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read legacy file %s: %w", legacy, err)
	}
	if !info.Mode().IsRegular() {
		log.Printf("config: not migrating legacy %s: not a regular file", legacy)
		return nil
	}
	legacyData, err := os.ReadFile(legacy)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read legacy file %s: %w", legacy, err)
	}
	globalData, err := os.ReadFile(global)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := writeDurable(global, legacyData); err != nil {
			return fmt.Errorf("write migrated file %s: %w", global, err)
		}
		log.Printf("config: moved legacy file %s to %s", legacy, global)
	case err != nil:
		return fmt.Errorf("read %s: %w", global, err)
	case bytes.Equal(globalData, legacyData):
		// The live file already holds these bytes.
	default:
		backup := legacyBackupPath(global, legacyData)
		if err := writeDurable(backup, legacyData); err != nil {
			return fmt.Errorf("write legacy backup %s: %w", backup, err)
		}
		log.Printf("config: %s and %s differ; kept the live copy and saved the legacy bytes to %s", legacy, global, backup)
	}
	if err := os.Remove(legacy); err != nil && !errors.Is(err, os.ErrNotExist) {
		// The bytes are durable elsewhere; the leftover copy is removed by the next migration.
		log.Printf("config: could not remove migrated legacy file %s: %v", legacy, err)
	}
	return nil
}

// withCloudLock runs fn under the cross-process lock for one cloud connector
// file. The lock file (<live path>.lock) sits beside the target, and the
// directory is created first. fn must not call a locked entry point, because
// flock is not reentrant.
func withCloudLock(global string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(global), 0o700); err != nil {
		return fmt.Errorf("create connectors dir: %w", err)
	}
	return filelock.WithFileLock(global+".lock", fn)
}

// cloudReadPath resolves where to read a cloud connector file from. When the
// legacy copy exists it is migrated under the lock first. A failed migration
// is logged, and the read returns the live path if it exists, else the legacy
// path, so data is read in place rather than lost. A missing legacy file
// returns the live path without locking: a migration writes the live file
// before it removes the legacy one, so the live file is complete by then.
// A legacy entry that is not a regular file (a symlink, say) is never read or
// migrated: the live path is returned, on every branch.
func cloudReadPath(projectRoot, name string) string {
	global := liveCloudFilePath(projectRoot, name)
	legacy := legacyCloudFilePath(projectRoot, name)
	if legacy == global {
		return global
	}
	info, err := os.Lstat(legacy)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("config: stat legacy file %s: %v", legacy, err)
		}
		return global
	}
	if !info.Mode().IsRegular() {
		log.Printf("config: not reading legacy %s: not a regular file", legacy)
		return global
	}
	err = withCloudLock(global, func() error { return migrateLegacyLocked(legacy, global) })
	if err == nil {
		return global
	}
	log.Printf("config: migrating legacy file %s: %v", legacy, err)
	if _, serr := os.Stat(global); serr == nil {
		return global
	}
	// The legacy entry may have changed since the first Lstat, so judge it again
	// before it is ever returned as the read path.
	if li, serr := os.Lstat(legacy); serr != nil || !li.Mode().IsRegular() {
		return global
	}
	return legacy
}

// CloudSecretsReadPath resolves the cloudconnect-secrets.enc path to read: the
// live path, after a legacy <root>/.ocode copy is moved into place under the
// same rules as the connectors file. The file's bytes are relocated, never
// rewritten.
func CloudSecretsReadPath(projectRoot string) string {
	return cloudReadPath(projectRoot, cloudSecretsFileName)
}

// saveCloudFile durably writes data to the live path of one cloud connector
// file. Under ONE lock it migrates the legacy copy and then writes the live
// file. A failed migration returns its error and writes nothing.
func saveCloudFile(projectRoot, name string, data []byte) error {
	global := liveCloudFilePath(projectRoot, name)
	legacy := legacyCloudFilePath(projectRoot, name)
	return withCloudLock(global, func() error {
		if err := migrateLegacyLocked(legacy, global); err != nil {
			return fmt.Errorf("migrate legacy file %s: %w", legacy, err)
		}
		return writeDurable(global, data)
	})
}

// SaveCloudSecrets durably writes the encrypted cloudconnect-secrets.enc bytes
// for a project root, under the same lock and legacy migration as the
// connectors file.
func SaveCloudSecrets(projectRoot string, data []byte) error {
	return saveCloudFile(projectRoot, cloudSecretsFileName, data)
}

func LoadStorageConnectors(projectRoot string) (*StorageConnectorsFile, error) {
	path := cloudReadPath(projectRoot, connectorsFileName)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &StorageConnectorsFile{
			Version:       connectorsVersion,
			Settings:      make(map[string]ConnectorSettings),
			MaxCacheBytes: 500 * 1024 * 1024, // 500 MB default
		}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read connectors settings: %w", err)
	}
	// Decryption is handled by the caller (encryption package);
	// this loader works on plaintext JSON (pre-save) or encrypted envelope.
	var cfg StorageConnectorsFile
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse connectors settings: %w", err)
	}
	if cfg.Settings == nil {
		cfg.Settings = make(map[string]ConnectorSettings)
	}
	if cfg.MaxCacheBytes == 0 {
		cfg.MaxCacheBytes = 500 * 1024 * 1024
	}
	return &cfg, nil
}

func SaveStorageConnectors(projectRoot string, cfg *StorageConnectorsFile) error {
	if cfg == nil {
		return fmt.Errorf("connectors config is nil")
	}
	cfg.Version = connectorsVersion
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal connectors settings: %w", err)
	}
	return saveCloudFile(projectRoot, connectorsFileName, data)
}

// v2 format: one central connector (kakiit) holds metadata in plaintext; all
// token material lives in a raw-key ENCv2 envelope. The v1 reader above stays
// exported so the cloudconnect v1-to-v2 migration can read legacy files. The
// v1-to-v2 write goes through SaveV2IfNotV2; no v1 data is rewritten here.
const connectorsVersionV2 = "v2"

type StorageConnectorsFileV2 struct {
	Version             string           `json:"version"`
	Central             CentralConnector `json:"central"`
	CredentialsEnvelope string           `json:"credentials_envelope"`
}

type CentralConnector struct {
	ConnectorID string                    `json:"connector_id"` // "kakiit"
	Mode        string                    `json:"mode"`         // "hub" | "local"
	Connections map[string]ConnectionMeta `json:"connections"`  // key = provider
}

type ConnectionMeta struct {
	Provider      string `json:"provider"`
	ConnectionID  string `json:"connection_id"`
	ExpiresAt     string `json:"expires_at"` // RFC3339
	RootPath      string `json:"root_path"`
	MaxCacheBytes int64  `json:"max_cache_bytes"`
	Status        string `json:"status"`
}

// ErrV2MigrationRequired means the on-disk connectors file is v1. Hub
// handlers must migrate before writing, or they would overwrite v1 metadata.
var ErrV2MigrationRequired = errors.New("connectors file requires v1 to v2 migration")

// defaultV2 is the v2 file a project with no connectors file starts from.
func defaultV2() *StorageConnectorsFileV2 {
	return &StorageConnectorsFileV2{
		Version: connectorsVersionV2,
		Central: CentralConnector{
			ConnectorID: "kakiit",
			Mode:        "hub",
			Connections: make(map[string]ConnectionMeta),
		},
	}
}

// decodeV2 parses the bytes of a connectors file that must already be v2. It is
// shared by LoadV2 and UpdateV2, so both apply the same defaults and the same
// ErrV2MigrationRequired rule.
func decodeV2(data []byte) (*StorageConnectorsFileV2, error) {
	var f StorageConnectorsFileV2
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("parse v2 connectors settings: %w", err)
	}
	if f.Version != connectorsVersionV2 {
		return nil, ErrV2MigrationRequired
	}
	if f.Central.Connections == nil {
		f.Central.Connections = make(map[string]ConnectionMeta)
	}
	return &f, nil
}

// marshalV2 stamps the v2 version, makes the connections map non-nil, and
// encodes the file. SaveV2, SaveV2IfNotV2 and UpdateV2 all write through it, so
// the on-disk form cannot drift between them.
func marshalV2(f *StorageConnectorsFileV2) ([]byte, error) {
	f.Version = connectorsVersionV2
	if f.Central.Connections == nil {
		f.Central.Connections = make(map[string]ConnectionMeta)
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal v2 connectors settings: %w", err)
	}
	return data, nil
}

func LoadV2(projectRoot string) (*StorageConnectorsFileV2, error) {
	path := cloudReadPath(projectRoot, connectorsFileName)
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return defaultV2(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("read v2 connectors settings: %w", err)
	}
	return decodeV2(data)
}

func SaveV2(projectRoot string, f *StorageConnectorsFileV2) error {
	if f == nil {
		return fmt.Errorf("v2 connectors config is nil")
	}
	data, err := marshalV2(f)
	if err != nil {
		return err
	}
	return saveCloudFile(projectRoot, connectorsFileName, data)
}

// UpdateV2 is a read-modify-write of the v2 connectors file. Under ONE lock it
// migrates a legacy copy, reads the live file fresh, runs mutate on it, and
// writes the result. Use it instead of LoadV2 followed by SaveV2 whenever the
// new contents depend on the old ones: two such pairs in one project overwrite
// each other, because the lock in SaveV2 does not cover the load.
//
// mutate runs under the lock, so it must not call a locked entry point
// (LoadV2, SaveV2, UpdateV2, ...) or do slow work such as a network call. A
// mutate error is returned as is and nothing is written. A v1 file returns
// ErrV2MigrationRequired and is left unchanged.
func UpdateV2(projectRoot string, mutate func(*StorageConnectorsFileV2) error) error {
	if mutate == nil {
		return fmt.Errorf("v2 connectors update has no mutate function")
	}
	global := liveCloudFilePath(projectRoot, connectorsFileName)
	legacy := legacyCloudFilePath(projectRoot, connectorsFileName)
	return withCloudLock(global, func() error {
		if err := migrateLegacyLocked(legacy, global); err != nil {
			return fmt.Errorf("migrate legacy connectors file %s: %w", legacy, err)
		}
		// Read the raw file: LoadV2 takes the same lock and must not nest here.
		var f *StorageConnectorsFileV2
		data, err := os.ReadFile(global)
		switch {
		case errors.Is(err, os.ErrNotExist):
			f = defaultV2()
		case err != nil:
			return fmt.Errorf("read v2 connectors settings: %w", err)
		default:
			if f, err = decodeV2(data); err != nil {
				return err
			}
		}
		if err := mutate(f); err != nil {
			return err
		}
		out, err := marshalV2(f)
		if err != nil {
			return err
		}
		if err := writeDurable(global, out); err != nil {
			return fmt.Errorf("write v2 connectors settings: %w", err)
		}
		return nil
	})
}

// SaveV2IfNotV2 is the write of the v1-to-v2 migration. Under the connectors
// lock it re-reads the live file and writes f only while that file is not yet
// v2. A slow migration that started before another process finished therefore
// cannot overwrite a live hub-mode file. It returns false, with no write, when
// the file is already v2. A file it cannot parse is an error and is never
// overwritten.
func SaveV2IfNotV2(projectRoot string, f *StorageConnectorsFileV2) (bool, error) {
	if f == nil {
		return false, fmt.Errorf("v2 connectors config is nil")
	}
	data, err := marshalV2(f)
	if err != nil {
		return false, err
	}
	global := liveCloudFilePath(projectRoot, connectorsFileName)
	legacy := legacyCloudFilePath(projectRoot, connectorsFileName)
	written := false
	err = withCloudLock(global, func() error {
		if err := migrateLegacyLocked(legacy, global); err != nil {
			return fmt.Errorf("migrate legacy connectors file %s: %w", legacy, err)
		}
		// Read the raw file: LoadV2 takes the same lock and must not nest here.
		onDisk, err := os.ReadFile(global)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return fmt.Errorf("read connectors file before v2 write: %w", err)
		default:
			var head struct {
				Version string `json:"version"`
			}
			if err := json.Unmarshal(onDisk, &head); err != nil {
				return fmt.Errorf("parse connectors file before v2 write: %w", err)
			}
			if head.Version == connectorsVersionV2 {
				return nil
			}
		}
		if err := writeDurable(global, data); err != nil {
			return fmt.Errorf("write v2 connectors settings: %w", err)
		}
		written = true
		return nil
	})
	return written, err
}
