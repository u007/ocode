package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectDBConfig_LoadSaveMerge(t *testing.T) {
	tmp := t.TempDir()
	conns := []DBConnection{
		{Name: "proj", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}"},
	}
	if err := SaveProjectDBConnections(tmp, conns); err != nil {
		t.Fatal(err)
	}
	got, err := LoadProjectDBConnections(tmp)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "proj" {
		t.Fatalf("load mismatch: %+v", got)
	}
	// missing file -> nil
	empty := t.TempDir()
	got2, err := LoadProjectDBConnections(empty)
	if err != nil {
		t.Fatal(err)
	}
	if got2 != nil {
		t.Fatalf("expected nil for missing file, got %+v", got2)
	}
	// merge: project wins on name collision
	global := []DBConnection{{Name: "x", Driver: DBDriverPostgres, EnvTemplate: "global"}}
	proj := []DBConnection{{Name: "x", Driver: DBDriverPostgres, EnvTemplate: "project"}}
	merged := MergeDBConnections(global, proj)
	if len(merged) != 1 || merged[0].EnvTemplate != "project" {
		t.Fatalf("merge wrong: %+v", merged)
	}
	// missing file path exists
	if _, err := os.Stat(ProjectDBConfigPath(tmp)); err != nil {
		t.Fatal(err)
	}
	_ = filepath.Join
}

// A sidecar write failure happens after db.json is committed. The save must
// report success (db.json is authoritative) and the connection, including its
// EnvFile, must load back from db.json.
func TestProjectSidecarWriteFailureStillSavesDBJSON(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".ocode"), 0o700); err != nil {
		t.Fatal(err)
	}
	blockPathWithDir(t, ProjectDBEnvFilesPath(root))

	conns := []DBConnection{{
		Name: "staging", Driver: DBDriverPostgres,
		EnvTemplate: "${DATABASE_URL}", EnvFile: ".env.staging",
	}}
	if err := SaveProjectDBConnections(root, conns); err != nil {
		t.Fatalf("save must succeed when only the sidecar fails: %v", err)
	}
	if fi, err := os.Stat(ProjectDBEnvFilesPath(root)); err != nil || !fi.IsDir() {
		t.Fatalf("sidecar blocker was replaced; no write failed: %v", err)
	}
	got, err := LoadProjectDBConnections(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Name != "staging" || got[0].EnvFile != ".env.staging" {
		t.Fatalf("connection with its EnvFile not loadable from db.json: %+v", got)
	}
}

// A failed sidecar write leaves the previous sidecar in place after db.json has
// already been committed with the cleared selection. The committed db.json
// carries EnvFilesCurrent, so load must trust it and not let the stale sidecar
// restore the file the user just cleared.
func TestFailedSidecarWriteCannotResurrectClearedEnvFile(t *testing.T) {
	root := t.TempDir()
	if err := SaveProjectDBConnections(root, []DBConnection{{
		Name: "prod", Driver: DBDriverPostgres,
		EnvTemplate: "${DATABASE_URL}", EnvFile: ".env.production",
	}}); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	// The failed save: db.json is committed with EnvFile empty and the marker
	// set; the sidecar still names .env.production.
	cleared := dbProjectConfig{
		Connections: []DBConnection{{
			Name: "prod", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}",
		}},
		EnvFilesCurrent: true,
	}
	raw, err := json.MarshalIndent(cleared, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeDBFileAtomic(ProjectDBConfigPath(root), raw); err != nil {
		t.Fatalf("commit cleared db.json: %v", err)
	}

	got, err := LoadProjectDBConnections(root)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(got) != 1 || got[0].EnvFile != "" {
		t.Fatalf("stale sidecar resurrected EnvFile: %+v", got)
	}
}

func TestProjectDBConfig_FileMode(t *testing.T) {
	tmp := t.TempDir()
	conns := []DBConnection{{Name: "x", Driver: DBDriverPostgres, EnvTemplate: "${X}"}}
	if err := SaveProjectDBConnections(tmp, conns); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(ProjectDBConfigPath(tmp))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("file mode = %o, want 0600", info.Mode().Perm())
	}
	dirInfo, err := os.Stat(filepath.Join(tmp, ".ocode"))
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode = %o, want 0700", dirInfo.Mode().Perm())
	}
}
