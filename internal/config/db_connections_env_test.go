package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// legacyDBConnection mirrors the DBConnection shape of an ocode binary that
// predates the env_template field. It is used to simulate an OLD binary
// re-saving the shared config file.
//
// The old shape has no env_template field AND no omitempty on url, which is
// why an old binary's save turns a template connection into
// {"name":"env","driver":"postgres","url":""}.
type legacyDBConnection struct {
	Name         string `json:"name"`
	Driver       string `json:"driver"`
	EncryptedURL string `json:"url"`
}

type legacyDBConfig struct {
	Connections []legacyDBConnection `json:"connections,omitempty"`
}

// saveConfigLikeALegacyBinary rewrites the config file the way an ocode
// binary that predates the env_template field would: it re-marshals the "db"
// section from its own (narrower) struct and writes every other top-level
// key back verbatim.
func saveConfigLikeALegacyBinary(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("parse config: %v", err)
	}
	var legacy legacyDBConfig
	if rawDB, ok := raw["db"]; ok {
		if err := json.Unmarshal(rawDB, &legacy); err != nil {
			t.Fatalf("parse db section: %v", err)
		}
	}
	out := map[string]json.RawMessage{}
	for k, v := range raw {
		if k == "db" {
			continue
		}
		out[k] = v
	}
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal db section: %v", err)
	}
	out["db"] = encoded
	final, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatalf("marshal config: %v", err)
	}
	if err := os.WriteFile(path, final, 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// TestDBEnvTemplateSurvivesALegacyBinarySave pins the forward-compatibility
// property that motivated the separate DBEnvTemplatesKey.
//
// The config file is shared between ocode binaries of different versions. A
// binary that predates the env_template field re-marshals the "db" section
// from its own struct on every save, which would silently DESTROY an
// environment-backed connection the first time the user changed an unrelated
// setting in that older binary.
//
// The template therefore lives under its own top-level key, which an old
// binary does not recognise and writes back verbatim, and the new binary
// REPAIRS the "db" section from that key on load.
func TestDBEnvTemplateSurvivesALegacyBinarySave(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ocodeconfig.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cur, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddDBConnection(DBConnection{
		Name: "env", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}",
	}, cur.DB.Connections); err != nil {
		t.Fatalf("AddDBConnection: %v", err)
	}

	// An old binary saves the config for an unrelated reason.
	saveConfigLikeALegacyBinary(t, path)

	// The "db" section lost the field (that is the whole problem) ...
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var legacy legacyDBConfig
	if err := json.Unmarshal(raw["db"], &legacy); err != nil {
		t.Fatal(err)
	}
	if len(legacy.Connections) != 1 {
		t.Fatalf("legacy db section = %+v", legacy.Connections)
	}
	if legacy.Connections[0].EncryptedURL != "" {
		t.Fatalf("the legacy save did not strip the url as expected: %+v", legacy.Connections[0])
	}
	// ... but the separate template map survived.
	if _, ok := raw[DBEnvTemplatesKey]; !ok {
		t.Fatalf("the legacy save dropped the %q key: %s", DBEnvTemplatesKey, string(raw["db"]))
	}

	// The new binary reads it back and REPAIRS the connection.
	cfg, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if len(cfg.DB.Connections) != 1 {
		t.Fatalf("reloaded connections = %+v", cfg.DB.Connections)
	}
	got := cfg.DB.Connections[0]
	if got.Name != "env" {
		t.Fatalf("reloaded connection = %+v", got)
	}
	if got.EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("EnvTemplate = %q, want ${DATABASE_URL} (the template must survive a legacy save)", got.EnvTemplate)
	}
}

// TestDBEnvTemplateMapIsWrittenAlongsideTheSection pins that the separate
// map is written when a template connection exists, and is REMOVED when the
// last template connection is deleted (a stale map would resurrect one).
func TestDBEnvTemplateMapIsWrittenAlongsideTheSection(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ocodeconfig.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cur, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddDBConnection(DBConnection{
		Name: "env", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}",
	}, cur.DB.Connections); err != nil {
		t.Fatalf("AddDBConnection: %v", err)
	}
	cur, err = LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddDBConnection(DBConnection{
		Name: "prod", Driver: DBDriverPostgres, EncryptedURL: "ENCv1:argon2:a:b:c",
	}, cur.DB.Connections); err != nil {
		t.Fatalf("AddDBConnection prod: %v", err)
	}

	readMap := func() map[string]dbEnvTemplateEntry {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var raw map[string]json.RawMessage
		if err := json.Unmarshal(data, &raw); err != nil {
			t.Fatal(err)
		}
		blob, ok := raw[DBEnvTemplatesKey]
		if !ok {
			return nil
		}
		var out map[string]dbEnvTemplateEntry
		if err := json.Unmarshal(blob, &out); err != nil {
			t.Fatalf("parse %s: %v", DBEnvTemplatesKey, err)
		}
		return out
	}

	got := readMap()
	if got["env"].Template != "${DATABASE_URL}" {
		t.Fatalf("%s = %v, want env -> ${DATABASE_URL}", DBEnvTemplatesKey, got)
	}
	if got["env"].Fingerprint == "" {
		t.Fatalf("%s entry for env carries no fingerprint: %v", DBEnvTemplatesKey, got)
	}
	if _, ok := got["prod"]; ok {
		t.Fatalf("%s has a literal connection: %v", DBEnvTemplatesKey, got)
	}

	// Removing the template connection removes the map entry.
	if err := RemoveDBConnection("env"); err != nil {
		t.Fatalf("RemoveDBConnection: %v", err)
	}
	if got := readMap(); len(got) != 0 {
		t.Fatalf("%s = %v after removing the only template connection, want empty", DBEnvTemplatesKey, got)
	}
}

// A template left in the map by a connection an older binary deleted must not
// reach a literal connection that later took the same name.
func TestReconcileSkipsStaleTemplateForLiteralConnection(t *testing.T) {
	lit := DBConnection{Name: "lit", Driver: DBDriverPostgres, EncryptedURL: "sealed-envelope"}
	env := DBConnection{Name: "env", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}"}
	conns := []DBConnection{
		{Name: "lit", Driver: DBDriverPostgres, EncryptedURL: "sealed-envelope"},
		{Name: "env", Driver: DBDriverPostgres},
	}
	reconcileDBEnvTemplates(conns, map[string]dbEnvTemplateEntry{
		"lit": {Template: "${STALE}", Fingerprint: dbConnectionFingerprint(lit)},
		"env": {Template: "${DATABASE_URL}", Fingerprint: dbConnectionFingerprint(env)},
	})
	if conns[0].EnvTemplate != "" {
		t.Fatalf("literal connection took a stale template: %+v", conns[0])
	}
	if conns[0].EncryptedURL != "sealed-envelope" {
		t.Fatalf("literal connection URL changed: %+v", conns[0])
	}
	if conns[1].EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("env connection EnvTemplate = %q, want ${DATABASE_URL}", conns[1].EnvTemplate)
	}
}

// A malformed db_env_templates value must not stop the config from loading, and
// a save must keep the unreadable value rather than delete it.
func TestMalformedDBEnvTemplatesSurviveLoadAndSave(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ocodeconfig.json")
	if err := os.WriteFile(path, []byte(`{"db_env_templates": "not-a-map"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("load with a malformed %s: %v", DBEnvTemplatesKey, err)
	}
	if len(cfg.DB.Connections) != 0 {
		t.Fatalf("connections from a malformed map = %+v", cfg.DB.Connections)
	}

	if err := SaveOcodeSTTConfig(STTConfig{Model: "some-model"}); err != nil {
		t.Fatalf("SaveOcodeSTTConfig: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if string(raw[DBEnvTemplatesKey]) != `"not-a-map"` {
		t.Fatalf("save changed the unreadable %s: got %s", DBEnvTemplatesKey, string(raw[DBEnvTemplatesKey]))
	}
}

// An entry whose fingerprint does not match the connecting connection's
// driver/template is NOT applied.
func TestReconcileDBEnvTemplatesFingerprintMismatchNotApplied(t *testing.T) {
	// The entry was written for a postgres connection; the connection now at
	// that name is mysql — a different database.
	conns := []DBConnection{{Name: "prod", Driver: DBDriverMySQL}}
	reconcileDBEnvTemplates(conns, map[string]dbEnvTemplateEntry{
		"prod": {
			Template:    "${DATABASE_URL}",
			Fingerprint: dbConnectionFingerprint(DBConnection{Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}"}),
		},
	})
	if conns[0].EnvTemplate != "" {
		t.Fatalf("entry with a mismatched fingerprint applied: EnvTemplate = %q", conns[0].EnvTemplate)
	}
}

// A matching entry is applied only when the connection's own EnvTemplate is
// empty; a connection that carries its own template is never overridden.
func TestReconcileDBEnvTemplatesAppliesOnlyWhenOwnTemplateEmpty(t *testing.T) {
	orig := DBConnection{Name: "prod", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}"}
	fp := dbConnectionFingerprint(orig)

	// The connection lost its template (the repair case): the entry applies.
	stripped := []DBConnection{{Name: "prod", Driver: DBDriverPostgres}}
	reconcileDBEnvTemplates(stripped, map[string]dbEnvTemplateEntry{
		"prod": {Template: "${DATABASE_URL}", Fingerprint: fp},
	})
	if stripped[0].EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("EnvTemplate = %q, want ${DATABASE_URL}", stripped[0].EnvTemplate)
	}

	// The connection carries its own template: the entry must not override it.
	own := []DBConnection{{Name: "prod", Driver: DBDriverPostgres, EnvTemplate: "${REPORTS_DATABASE_URL}"}}
	reconcileDBEnvTemplates(own, map[string]dbEnvTemplateEntry{
		"prod": {Template: "${DATABASE_URL}", Fingerprint: fp},
	})
	if own[0].EnvTemplate != "${REPORTS_DATABASE_URL}" {
		t.Fatalf("EnvTemplate = %q, want the connection's own ${REPORTS_DATABASE_URL}", own[0].EnvTemplate)
	}
}

// A name-only collision — the same name re-created with a different
// driver/template — does not cross-apply the stored entry, while the same
// entry IS applied to the connection identity it was written for.
func TestGlobalDBEnvTemplateNotReusedByRecreatedConnection(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ocodeconfig.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cur, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddDBConnection(DBConnection{
		Name: "staging", Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}",
	}, cur.DB.Connections); err != nil {
		t.Fatal(err)
	}

	// The stored entry is fingerprinted for the connection it was chosen for.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var entries map[string]dbEnvTemplateEntry
	if err := json.Unmarshal(raw[DBEnvTemplatesKey], &entries); err != nil {
		t.Fatalf("parse %s: %v", DBEnvTemplatesKey, err)
	}
	if entries["staging"].Template != "${DATABASE_URL}" || entries["staging"].Fingerprint == "" {
		t.Fatalf("%s = %v, want staging -> ${DATABASE_URL} with a fingerprint", DBEnvTemplatesKey, entries)
	}

	// The connection is deleted and re-created under the same name as MySQL —
	// a different database — with the template stripped the way an older
	// binary leaves it. The stale entry must NOT be inherited.
	writeGlobalDBSection(t, path, []DBConnection{{Name: "staging", Driver: DBDriverMySQL}})
	cfg, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.DB.Connections) != 1 {
		t.Fatalf("connections = %+v, want one", cfg.DB.Connections)
	}
	if cfg.DB.Connections[0].EnvTemplate != "" {
		t.Fatalf("re-created connection inherited EnvTemplate %q, want none", cfg.DB.Connections[0].EnvTemplate)
	}

	// Positive control: the same name with the ORIGINAL identity (postgres,
	// template stripped) IS repaired from the same stored entry.
	writeGlobalDBSection(t, path, []DBConnection{{Name: "staging", Driver: DBDriverPostgres}})
	cfg, err = LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.DB.Connections) != 1 {
		t.Fatalf("connections = %+v, want one", cfg.DB.Connections)
	}
	if cfg.DB.Connections[0].EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("EnvTemplate = %q, want ${DATABASE_URL} (the repair the map exists for)", cfg.DB.Connections[0].EnvTemplate)
	}
}

// writeGlobalDBSection replaces ONLY the "db" section of ocodeconfig.json,
// leaving every other top-level key (including the template map) untouched —
// the divergence a section-only rewrite leaves behind.
func writeGlobalDBSection(t *testing.T, path string, conns []DBConnection) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	db, err := json.Marshal(DBConfig{Connections: conns})
	if err != nil {
		t.Fatal(err)
	}
	raw["db"] = db
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A map written before fingerprints existed holds bare template strings. Such
// a value is read with the legacy marker, which no connection fingerprint can
// equal, so reconcileDBEnvTemplates applies it only to an unrepaired
// connection. New-shape values parse in full.
func TestDBEnvTemplatesReaderReadsLegacyStringValues(t *testing.T) {
	extra := map[string]json.RawMessage{
		DBEnvTemplatesKey: json.RawMessage(`{"legacy": "${DATABASE_URL}", "fresh": {"template": "${REPORTS_DATABASE_URL}", "fingerprint": "abc123"}}`),
	}
	got, err := dbEnvTemplates(extra)
	if err != nil {
		t.Fatalf("dbEnvTemplates: %v", err)
	}
	if got["legacy"].Template != "${DATABASE_URL}" || got["legacy"].Fingerprint != dbEnvTemplateLegacy {
		t.Fatalf("legacy entry = %+v, want the template with the legacy marker", got["legacy"])
	}
	if got["fresh"].Template != "${REPORTS_DATABASE_URL}" || got["fresh"].Fingerprint != "abc123" {
		t.Fatalf("fresh entry = %+v", got["fresh"])
	}

	// A value that is neither an object nor a string makes the map malformed,
	// so the save path keeps the raw value instead of deleting it.
	bad := map[string]json.RawMessage{
		DBEnvTemplatesKey: json.RawMessage(`{"prod": 42}`),
	}
	if _, err := dbEnvTemplates(bad); err == nil {
		t.Fatal("want an error for a value that is neither an object nor a string")
	}
}

// A pre-fingerprint db_env_templates string repairs a connection that has
// neither a URL nor a template, and the next save rewrites it fingerprinted, so
// the template survives a second load.
func TestLegacyDBEnvTemplateRepairsAndIsRewrittenOnSave(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ocodeconfig.json")
	if err := os.WriteFile(path, []byte(`{
  "db": {"connections": [{"name": "prod", "driver": "postgres"}]},
  "db_env_templates": {"prod": "${DATABASE_URL}"}
}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.DB.Connections) != 1 || cfg.DB.Connections[0].EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("legacy template not applied on load: %+v", cfg.DB.Connections)
	}

	// Any save rewrites the map from the repaired connection.
	if err := SaveOcodeSTTConfig(STTConfig{Model: "some-model"}); err != nil {
		t.Fatalf("SaveOcodeSTTConfig: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	var entries map[string]dbEnvTemplateEntry
	if err := json.Unmarshal(raw[DBEnvTemplatesKey], &entries); err != nil {
		t.Fatalf("after save %s = %s, want the object shape: %v", DBEnvTemplatesKey, raw[DBEnvTemplatesKey], err)
	}
	want := dbConnectionFingerprint(DBConnection{Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}"})
	if entries["prod"].Template != "${DATABASE_URL}" || entries["prod"].Fingerprint != want {
		t.Fatalf("after save %s = %v, want prod -> ${DATABASE_URL} fingerprinted %s", DBEnvTemplatesKey, entries, want)
	}

	cfg, err = LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	if len(cfg.DB.Connections) != 1 || cfg.DB.Connections[0].EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("template lost on second load: %+v", cfg.DB.Connections)
	}
}

// A legacy db_env_templates string must not override a connection that already
// has a sealed URL. The URL is the newer data, so the template is ignored.
func TestLegacyDBEnvTemplateIgnoredForConnectionWithURL(t *testing.T) {
	home := t.TempDir()
	setHomeTree(t, home)
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "ocodeconfig.json")
	if err := os.WriteFile(path, []byte(`{
  "db": {"connections": [{"name": "prod", "driver": "postgres", "url": "ENCv1:argon2:a:b:c"}]},
  "db_env_templates": {"prod": "${DATABASE_URL}"}
}`), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cfg.DB.Connections) != 1 {
		t.Fatalf("connections = %+v, want one", cfg.DB.Connections)
	}
	c := cfg.DB.Connections[0]
	if c.EnvTemplate != "" {
		t.Fatalf("legacy template applied to a connection with a URL: EnvTemplate = %q", c.EnvTemplate)
	}
	if c.EncryptedURL != "ENCv1:argon2:a:b:c" {
		t.Fatalf("EncryptedURL = %q, want the stored envelope untouched", c.EncryptedURL)
	}
}

// A legacy entry carries no driver, so it repairs a connection with neither a
// URL nor a template whatever its driver — the pre-fingerprint behaviour. A
// fingerprinted entry still needs an exact match, so a postgres fingerprint
// never repairs a mysql connection.
func TestLegacyDBEnvTemplateAppliesRegardlessOfDriver(t *testing.T) {
	legacy := []DBConnection{{Name: "prod", Driver: DBDriverMySQL}}
	reconcileDBEnvTemplates(legacy, map[string]dbEnvTemplateEntry{
		"prod": {Template: "${DATABASE_URL}", Fingerprint: dbEnvTemplateLegacy},
	})
	if legacy[0].EnvTemplate != "${DATABASE_URL}" {
		t.Fatalf("legacy template not applied to a mysql connection: %+v", legacy[0])
	}

	fresh := []DBConnection{{Name: "prod", Driver: DBDriverMySQL}}
	reconcileDBEnvTemplates(fresh, map[string]dbEnvTemplateEntry{
		"prod": {
			Template:    "${DATABASE_URL}",
			Fingerprint: dbConnectionFingerprint(DBConnection{Driver: DBDriverPostgres, EnvTemplate: "${DATABASE_URL}"}),
		},
	})
	if fresh[0].EnvTemplate != "" {
		t.Fatalf("a postgres fingerprint must not repair a mysql connection: %+v", fresh[0])
	}
}
