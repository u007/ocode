package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"

	"github.com/u007/ocode/internal/paths"
)

// legacyConnectorsFixture is a v1 file with one connection for provider.
func legacyConnectorsFixture(provider string) *StorageConnectorsFile {
	return &StorageConnectorsFile{
		Version:       connectorsVersion,
		Settings:      map[string]ConnectorSettings{provider: {Provider: provider, RootPath: "/docs"}},
		MaxCacheBytes: 1024,
	}
}

// seedLegacyConnectors writes cfg to the pre-migration project-local path,
// creating <root>/.ocode itself, and returns that path.
func seedLegacyConnectors(t *testing.T, root string, cfg *StorageConnectorsFile) string {
	t.Helper()
	legacy := LegacyStorageConnectorsPath(root)
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return legacy
}

// backupFiles lists the legacy-backup copies kept beside the live connectors file.
func backupFiles(t *testing.T, root string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(StorageConnectorsPath(root)), "storage-connectors.legacy-*.json"))
	if err != nil {
		t.Fatal(err)
	}
	return matches
}

func TestLegacyConnectorsMovedOnFirstRead(t *testing.T) {
	root := t.TempDir()
	legacy := seedLegacyConnectors(t, root, legacyConnectorsFixture("dropbox"))

	cfg, err := LoadStorageConnectors(root)
	if err != nil {
		t.Fatalf("LoadStorageConnectors: %v", err)
	}
	if _, ok := cfg.Settings["dropbox"]; !ok {
		t.Fatalf("migrated settings missing dropbox: %+v", cfg.Settings)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy file still present after migration: %v", err)
	}
	if _, err := os.Stat(StorageConnectorsPath(root)); err != nil {
		t.Fatalf("live file missing after migration: %v", err)
	}
}

func TestLegacyConnectorsMovedOnSaveWithoutPriorRead(t *testing.T) {
	root := t.TempDir()
	legacy := seedLegacyConnectors(t, root, legacyConnectorsFixture("dropbox"))

	if err := SaveStorageConnectors(root, legacyConnectorsFixture("s3")); err != nil {
		t.Fatalf("SaveStorageConnectors: %v", err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy file still present after save: %v", err)
	}
	cfg, err := LoadStorageConnectors(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Settings["s3"]; !ok {
		t.Fatalf("saved settings not on disk: %+v", cfg.Settings)
	}
}

// A live file and a legacy file that differ: the live file wins, the legacy
// bytes are kept in a backup beside it, and the read never changes the live file.
func TestLegacyConnectorsDifferingKeepsBackup(t *testing.T) {
	root := t.TempDir()
	if err := SaveStorageConnectors(root, legacyConnectorsFixture("gdrive")); err != nil {
		t.Fatal(err)
	}
	liveBefore, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	legacy := seedLegacyConnectors(t, root, legacyConnectorsFixture("dropbox"))
	legacyBytes, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadStorageConnectors(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg.Settings["gdrive"]; !ok {
		t.Fatalf("read did not return the live copy: %+v", cfg.Settings)
	}
	liveAfter, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if string(liveAfter) != string(liveBefore) {
		t.Fatal("a read changed the live connectors file")
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy file still present: %v", err)
	}
	sum := sha256.Sum256(legacyBytes)
	wantBackup := filepath.Join(filepath.Dir(StorageConnectorsPath(root)),
		fmt.Sprintf("storage-connectors.legacy-%x.json", sum[:6]))
	backups := backupFiles(t, root)
	if len(backups) != 1 || backups[0] != wantBackup {
		t.Fatalf("backups = %v, want exactly %s", backups, wantBackup)
	}
	got, err := os.ReadFile(wantBackup)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(legacyBytes) {
		t.Fatal("backup does not hold the legacy bytes")
	}
}

// Identical bytes need no backup: the legacy copy is simply removed.
func TestLegacyConnectorsIdenticalRemovedWithoutBackup(t *testing.T) {
	root := t.TempDir()
	if err := SaveStorageConnectors(root, legacyConnectorsFixture("gdrive")); err != nil {
		t.Fatal(err)
	}
	same, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	legacy := LegacyStorageConnectorsPath(root)
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, same, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadStorageConnectors(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("identical legacy file not removed: %v", err)
	}
	if backups := backupFiles(t, root); len(backups) != 0 {
		t.Fatalf("identical files produced a backup: %v", backups)
	}
}

// A legacy copy that is a symlink is never adopted, for either legacy name. A
// read returns the live path and creates nothing there, the link and its target
// stay untouched, and a later save still succeeds.
func TestLegacySymlinkedFilesNotAdopted(t *testing.T) {
	for _, name := range []string{connectorsFileName, cloudSecretsFileName} {
		t.Run(name, func(t *testing.T) {
			setHomeTree(t, t.TempDir())
			root := t.TempDir()
			target := filepath.Join(t.TempDir(), "target.bin")
			targetBytes := []byte("opaque secrets")
			if name == connectorsFileName {
				// Valid v1 JSON, so an adopted copy would be visible in the settings.
				var err error
				if targetBytes, err = json.MarshalIndent(legacyConnectorsFixture("dropbox"), "", "  "); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(target, targetBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			legacy := legacyCloudFilePath(root, name)
			if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, legacy); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			live := liveCloudFilePath(root, name)

			if got := cloudReadPath(root, name); got != live {
				t.Fatalf("cloudReadPath = %s, want the live path %s", got, live)
			}
			if name == connectorsFileName {
				cfg, err := LoadStorageConnectors(root)
				if err != nil {
					t.Fatalf("LoadStorageConnectors: %v", err)
				}
				if _, ok := cfg.Settings["dropbox"]; ok {
					t.Fatal("a symlinked legacy connectors file was adopted on read")
				}
			}
			if _, err := os.Lstat(live); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a read created the live file: %v", err)
			}
			assertSymlinkUntouched(t, legacy, target, targetBytes)

			var err error
			if name == connectorsFileName {
				err = SaveStorageConnectors(root, legacyConnectorsFixture("s3"))
			} else {
				err = SaveCloudSecrets(root, []byte("new secrets"))
			}
			if err != nil {
				t.Fatalf("save after a symlinked legacy file: %v", err)
			}
			if _, err := os.Stat(live); err != nil {
				t.Fatalf("save did not write the live file: %v", err)
			}
			assertSymlinkUntouched(t, legacy, target, targetBytes)
		})
	}
}

// assertSymlinkUntouched checks that legacy is still a symlink to target and
// that target still holds want.
func assertSymlinkUntouched(t *testing.T, legacy, target string, want []byte) {
	t.Helper()
	info, err := os.Lstat(legacy)
	if err != nil {
		t.Fatalf("legacy symlink removed: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("legacy %s is no longer a symlink", legacy)
	}
	if dest, err := os.Readlink(legacy); err != nil || dest != target {
		t.Fatalf("legacy symlink points to %q (err %v), want %s", dest, err, target)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("the symlink target was modified")
	}
}

// The v1-to-v2 write must never replace a file that is already v2.
func TestSaveV2IfNotV2KeepsExistingV2(t *testing.T) {
	root := t.TempDir()
	hub := &StorageConnectorsFileV2{
		Version: connectorsVersionV2,
		Central: CentralConnector{
			ConnectorID: "kakiit",
			Mode:        "hub",
			Connections: map[string]ConnectionMeta{"dropbox": {Provider: "dropbox", ConnectionID: "hub-conn"}},
		},
	}
	if err := SaveV2(root, hub); err != nil {
		t.Fatal(err)
	}
	local := &StorageConnectorsFileV2{Central: CentralConnector{ConnectorID: "kakiit", Mode: "local"}}
	written, err := SaveV2IfNotV2(root, local)
	if err != nil {
		t.Fatalf("SaveV2IfNotV2: %v", err)
	}
	if written {
		t.Fatal("SaveV2IfNotV2 wrote over an existing v2 file")
	}
	got, err := LoadV2(root)
	if err != nil {
		t.Fatal(err)
	}
	if got.Central.Mode != "hub" || got.Central.Connections["dropbox"].ConnectionID != "hub-conn" {
		t.Fatalf("live hub state overwritten: %+v", got.Central)
	}

	// A v1 file is still migrated.
	v1Root := t.TempDir()
	if err := SaveStorageConnectors(v1Root, legacyConnectorsFixture("dropbox")); err != nil {
		t.Fatal(err)
	}
	written, err = SaveV2IfNotV2(v1Root, local)
	if err != nil || !written {
		t.Fatalf("SaveV2IfNotV2 over v1 = (%v, %v), want (true, nil)", written, err)
	}
}

// Many goroutines reading a legacy file for the first time must all see the
// migrated data, never an empty config. Run with -race.
func TestConcurrentFirstReadsSeeMigratedData(t *testing.T) {
	root := t.TempDir()
	seedLegacyConnectors(t, root, legacyConnectorsFixture("dropbox"))

	const readers = 16
	var wg sync.WaitGroup
	failures := make(chan string, readers)
	for i := 0; i < readers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cfg, err := LoadStorageConnectors(root)
			if err != nil {
				failures <- err.Error()
				return
			}
			if _, ok := cfg.Settings["dropbox"]; !ok {
				failures <- fmt.Sprintf("read returned an empty config: %+v", cfg.Settings)
			}
		}()
	}
	wg.Wait()
	close(failures)
	for msg := range failures {
		t.Error(msg)
	}
}

// When the migration cannot run, a save must fail and write nothing, and the
// legacy file must stay where it is. A directory at the live path makes the
// migration's read of the live file fail, without depending on file modes (root
// bypasses chmod).
func TestSaveFailsWhenMigrationFailsAndLegacyStaysIntact(t *testing.T) {
	root := t.TempDir()
	legacy := seedLegacyConnectors(t, root, legacyConnectorsFixture("dropbox"))
	legacyBefore, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(StorageConnectorsPath(root), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := SaveStorageConnectors(root, legacyConnectorsFixture("s3")); err == nil {
		t.Fatal("SaveStorageConnectors succeeded although the migration failed")
	}
	legacyAfter, err := os.ReadFile(legacy)
	if err != nil {
		t.Fatalf("legacy file gone after a failed migration: %v", err)
	}
	if string(legacyAfter) != string(legacyBefore) {
		t.Fatal("legacy file changed after a failed migration")
	}
	if info, err := os.Stat(StorageConnectorsPath(root)); err != nil || !info.IsDir() {
		t.Fatalf("live path was replaced by a failed save: info=%v err=%v", info, err)
	}
}

func TestLoadSaveStorageConnectors(t *testing.T) {
	dir := t.TempDir()
	cfg := &StorageConnectorsFile{
		Version:       connectorsVersion,
		Settings:      map[string]ConnectorSettings{"gdrive": {Provider: "google-drive", RootPath: "/docs", MaxCacheBytes: 100}},
		MaxCacheBytes: 500 * 1024 * 1024,
	}
	if err := SaveStorageConnectors(dir, cfg); err != nil {
		t.Fatalf("save failed: %v", err)
	}
	loaded, err := LoadStorageConnectors(dir)
	if err != nil {
		t.Fatalf("load failed: %v", err)
	}
	if loaded.MaxCacheBytes != cfg.MaxCacheBytes {
		t.Errorf("max cache bytes mismatch: got %d, want %d", loaded.MaxCacheBytes, cfg.MaxCacheBytes)
	}
	if len(loaded.Settings) != 1 {
		t.Errorf("expected 1 setting, got %d", len(loaded.Settings))
	}
}

func TestLoadStorageConnectorsDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := LoadStorageConnectors(dir)
	if err != nil {
		t.Fatalf("load default failed: %v", err)
	}
	if cfg.MaxCacheBytes != 500*1024*1024 {
		t.Errorf("default max cache bytes unexpected: %d", cfg.MaxCacheBytes)
	}
	if cfg.Version != connectorsVersion {
		t.Errorf("expected version %s, got %s", connectorsVersion, cfg.Version)
	}
}

func TestV2FileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	want := &StorageConnectorsFileV2{
		Version: connectorsVersionV2,
		Central: CentralConnector{
			ConnectorID: "kakiit",
			Mode:        "hub",
			Connections: map[string]ConnectionMeta{
				"dropbox": {
					Provider:      "dropbox",
					ConnectionID:  "conn-1",
					ExpiresAt:     "2026-11-18T10:00:00Z",
					RootPath:      "/Apps/ocode",
					MaxCacheBytes: 12345,
					Status:        "connected",
				},
			},
		},
		CredentialsEnvelope: "ENCv2:raw:AAAA:BBBB",
	}
	if err := SaveV2(dir, want); err != nil {
		t.Fatalf("SaveV2: %v", err)
	}
	got, err := LoadV2(dir)
	if err != nil {
		t.Fatalf("LoadV2: %v", err)
	}
	if got.Version != connectorsVersionV2 {
		t.Errorf("version = %q, want %q", got.Version, connectorsVersionV2)
	}
	if got.Central.ConnectorID != "kakiit" || got.Central.Mode != "hub" {
		t.Errorf("central = %+v", got.Central)
	}
	conn, ok := got.Central.Connections["dropbox"]
	if !ok {
		t.Fatal("dropbox connection missing")
	}
	if conn.ConnectionID != "conn-1" || conn.ExpiresAt != "2026-11-18T10:00:00Z" ||
		conn.RootPath != "/Apps/ocode" || conn.MaxCacheBytes != 12345 || conn.Status != "connected" {
		t.Errorf("connection = %+v", conn)
	}
	if got.CredentialsEnvelope != want.CredentialsEnvelope {
		t.Errorf("envelope = %q, want %q", got.CredentialsEnvelope, want.CredentialsEnvelope)
	}
	info, err := os.Stat(StorageConnectorsPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Errorf("file mode = %o, want 0600", perm)
	}
}

func TestLoadV2Defaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := LoadV2(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Version != connectorsVersionV2 {
		t.Errorf("version = %q, want %q", cfg.Version, connectorsVersionV2)
	}
	if cfg.Central.ConnectorID != "kakiit" || cfg.Central.Mode != "hub" {
		t.Errorf("central = %+v", cfg.Central)
	}
	if cfg.Central.Connections == nil {
		t.Error("connections map must be initialized")
	}
}

func TestLoadV2RefusesV1File(t *testing.T) {
	dir := t.TempDir()
	v1 := &StorageConnectorsFile{
		Version:       connectorsVersion,
		Settings:      map[string]ConnectorSettings{"dropbox": {Provider: "dropbox", RootPath: "/docs"}},
		MaxCacheBytes: 1234,
	}
	if err := SaveStorageConnectors(dir, v1); err != nil {
		t.Fatalf("save v1: %v", err)
	}
	cfg, err := LoadV2(dir)
	if !errors.Is(err, ErrV2MigrationRequired) {
		t.Fatalf("LoadV2 error = %v, want ErrV2MigrationRequired", err)
	}
	if cfg != nil {
		t.Fatalf("LoadV2 returned %+v on a v1 file, want nil", cfg)
	}
}

// Two projects inside one git repository must not share a connectors file:
// paths.ProjectSlug hashes the toplevel, so it would map both to one file.
func TestConnectorsSiblingProjectsInOneRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	a := filepath.Join(repo, "apps", "a")
	b := filepath.Join(repo, "apps", "b")
	for _, dir := range []string{a, b} {
		if err := os.MkdirAll(dir, 0750); err != nil {
			t.Fatal(err)
		}
	}

	if StorageConnectorsPath(a) == StorageConnectorsPath(b) {
		t.Fatalf("sibling projects share one connectors file: %s", StorageConnectorsPath(a))
	}
	// The repo toplevel keeps the paths.ProjectSlug layout.
	globalDir, err := paths.GlobalDataDir()
	if err != nil {
		t.Fatal(err)
	}
	wantTop := filepath.Join(globalDir, cloudConnectorsDirName, paths.ProjectSlug(repo), "storage-connectors.json")
	if got := StorageConnectorsPath(repo); got != wantTop {
		t.Errorf("repo toplevel path = %s, want %s", got, wantTop)
	}

	saveConn := func(root, connID string) {
		t.Helper()
		f := &StorageConnectorsFileV2{
			Central: CentralConnector{
				ConnectorID: "kakiit",
				Mode:        "hub",
				Connections: map[string]ConnectionMeta{"dropbox": {Provider: "dropbox", ConnectionID: connID}},
			},
		}
		if err := SaveV2(root, f); err != nil {
			t.Fatalf("SaveV2(%s): %v", root, err)
		}
	}
	saveConn(a, "conn-a")
	saveConn(b, "conn-b")

	for _, tc := range []struct{ root, want string }{{a, "conn-a"}, {b, "conn-b"}} {
		got, err := LoadV2(tc.root)
		if err != nil {
			t.Fatalf("LoadV2(%s): %v", tc.root, err)
		}
		if id := got.Central.Connections["dropbox"].ConnectionID; id != tc.want {
			t.Errorf("LoadV2(%s) dropbox connection = %q, want %q", tc.root, id, tc.want)
		}
	}
}

func TestConnectorsSymlinkAliasResolvesToRealFolder(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "project")
	if err := os.Mkdir(target, 0750); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(target, alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if got, want := StorageConnectorsPath(alias), StorageConnectorsPath(target); got != want {
		t.Errorf("symlink alias path = %s, want %s", got, want)
	}
}

// Many writers, each adding a different provider through UpdateV2, must all
// survive. A load-then-SaveV2 pair would lose most of them: each SaveV2 writes
// the view it loaded before the other writers' saves.
func TestUpdateV2ConcurrentAddsAllSurvive(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	const writers = 16
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			provider := fmt.Sprintf("provider-%02d", i)
			errs <- UpdateV2(root, func(f *StorageConnectorsFileV2) error {
				f.Central.Connections[provider] = ConnectionMeta{
					Provider:     provider,
					ConnectionID: "conn-" + provider,
					Status:       "active",
				}
				return nil
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("UpdateV2: %v", err)
		}
	}
	got, err := LoadV2(root)
	if err != nil {
		t.Fatalf("LoadV2: %v", err)
	}
	if len(got.Central.Connections) != writers {
		t.Fatalf("connections = %d, want %d: a concurrent add was lost", len(got.Central.Connections), writers)
	}
	for i := 0; i < writers; i++ {
		provider := fmt.Sprintf("provider-%02d", i)
		if got.Central.Connections[provider].ConnectionID != "conn-"+provider {
			t.Errorf("%s missing or wrong after concurrent updates", provider)
		}
	}
}

// A mutate error writes nothing: the file stays byte-identical, and a file that
// did not exist is not created.
func TestUpdateV2MutateErrorWritesNothing(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	errMutate := errors.New("mutate refused")

	if err := UpdateV2(root, func(f *StorageConnectorsFileV2) error {
		return errMutate
	}); !errors.Is(err, errMutate) {
		t.Fatalf("UpdateV2 error = %v, want the mutate error", err)
	}
	if _, err := os.Stat(StorageConnectorsPath(root)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed mutate created the file: stat err = %v", err)
	}

	seed := &StorageConnectorsFileV2{Central: CentralConnector{
		ConnectorID: "kakiit",
		Mode:        "hub",
		Connections: map[string]ConnectionMeta{"dropbox": {Provider: "dropbox", ConnectionID: "conn-1"}},
	}}
	if err := SaveV2(root, seed); err != nil {
		t.Fatalf("SaveV2: %v", err)
	}
	before, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if err := UpdateV2(root, func(f *StorageConnectorsFileV2) error {
		f.Central.Connections["google-drive"] = ConnectionMeta{Provider: "google-drive", ConnectionID: "conn-2"}
		return errMutate
	}); !errors.Is(err, errMutate) {
		t.Fatalf("UpdateV2 error = %v, want the mutate error", err)
	}
	after, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("a failed mutate changed the file:\nbefore=%s\nafter=%s", before, after)
	}
}

// A v1 file is not decoded as an empty v2 file: UpdateV2 returns
// ErrV2MigrationRequired without calling mutate, and the bytes do not change.
func TestUpdateV2RefusesV1FileUnchanged(t *testing.T) {
	setHomeTree(t, t.TempDir())
	root := t.TempDir()
	v1 := &StorageConnectorsFile{
		Version:       connectorsVersion,
		Settings:      map[string]ConnectorSettings{"dropbox": {Provider: "dropbox", RootPath: "/docs"}},
		MaxCacheBytes: 1234,
	}
	if err := SaveStorageConnectors(root, v1); err != nil {
		t.Fatalf("save v1: %v", err)
	}
	before, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	err = UpdateV2(root, func(f *StorageConnectorsFileV2) error {
		t.Error("mutate ran on a v1 file")
		return nil
	})
	if !errors.Is(err, ErrV2MigrationRequired) {
		t.Fatalf("UpdateV2 error = %v, want ErrV2MigrationRequired", err)
	}
	after, err := os.ReadFile(StorageConnectorsPath(root))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("UpdateV2 changed a v1 file:\nbefore=%s\nafter=%s", before, after)
	}
}
