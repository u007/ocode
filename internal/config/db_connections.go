package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/u007/ocode/internal/envfile"
)

// ErrDBConnectionsChanged means the saved set changed between the caller's
// verification and the locked write. The caller must re-verify and retry.
var ErrDBConnectionsChanged = errors.New("saved db connections changed; retry")

// DBDriverPostgres and DBDriverMySQL are the drivers a saved DB connection may use.
// SQLite browsing takes a local file path and is not stored here.
const DBDriverPostgres = "postgres"
const DBDriverMySQL = "mysql"

// DBTunnel describes an optional SSH tunnel. Stored in project config only.
// String fields may hold "${VAR}" templates. Ports are ints for backward
// compatibility with older binaries, so a templated port uses the companion
// *_env field instead: an older binary sees 0 and rejects the descriptor
// instead of failing to parse the whole file.
type DBTunnel struct {
	Host          string `json:"host"`
	Port          int    `json:"port,omitempty"`
	PortEnv       string `json:"port_env,omitempty"`
	LocalPort     int    `json:"local_port,omitempty"`
	LocalPortEnv  string `json:"local_port_env,omitempty"`
	RemoteHost    string `json:"remote_host"`
	RemotePort    int    `json:"remote_port"`
	RemotePortEnv string `json:"remote_port_env,omitempty"`
	IdentityFile  string `json:"identity_file,omitempty"`
	AuthMethod    string `json:"auth_method,omitempty"`
	Password      string `json:"password,omitempty"`
}

// DBEnvTemplatesKey is the ocodeconfig.json top-level key that holds the
// environment templates of saved database connections, as a name -> template
// map.
//
// It exists as a SEPARATE key, not just as a field inside the "db" section,
// because the config file is shared between ocode binaries of different
// versions. A binary that predates the env_template field re-marshals the
// "db" section from its own struct when it saves, and would silently drop
// the field — destroying the user's connection.
//
// A top-level key the old binary does not recognise lands in its Extra map
// and is written back verbatim, so the template survives. This is the same
// mechanism that preserves "last_model" (see lastModelKey).
//
// The "db" section ALSO carries an env_template field, so the file is
// readable by a new binary that never learned about this key. The two are
// reconciled on load: the separate key wins, because it is the one that
// survives.
const DBEnvTemplatesKey = "db_env_templates"

// DBEnvFilesKey is the ocodeconfig.json top-level key holding the dotenv file
// selected by each connection, as a name -> dbEnvFileEntry map. Like
// DBEnvTemplatesKey, it exists because an older binary re-marshals the "db"
// section from its own struct and would otherwise drop env_file, silently
// pointing the connection at a different database. The project equivalent is
// the db-env-files.json sidecar (see db_project.go).
const DBEnvFilesKey = "db_env_files"

// dbEnvFileFingerprintLen is how many hex characters of the SHA-256 are kept.
// The fingerprint is only compared against the entry stored under the same
// connection name, so 64 bits is far more than it needs.
const dbEnvFileFingerprintLen = 16

// dbEnvFileEntry is one stored env-file selection. Fingerprint binds the
// selection to the database identity it was chosen for, so a connection that
// was deleted and re-created under the same name does not inherit it.
type dbEnvFileEntry struct {
	File        string `json:"file"`
	Fingerprint string `json:"fingerprint"`
}

// dbEnvTemplateEntry is one stored environment template. Fingerprint binds the
// template to the database identity it was chosen for, so a connection that
// was deleted and re-created under the same name does not inherit it (and
// therefore not the old database).
type dbEnvTemplateEntry struct {
	Template    string `json:"template"`
	Fingerprint string `json:"fingerprint"`
}

// dbConnectionFingerprint identifies the database a connection points at: its
// driver plus its identity field, the env template or the sealed URL envelope
// (the plaintext URL never reaches this struct).
//
// Deliberately excluded:
//   - Tunnel fields. They are not what selects the database, and the *_env
//     companions are dropped by older binaries, which would break the match.
//   - Tunnel.Password. A short hash of a plaintext password is a guessing oracle.
//
// It hashes only fields an older binary that predates env_file keeps. An
// env_template stripped by an even older binary is the one case where the
// selection is lost; the connection is unusable then anyway.
func dbConnectionFingerprint(c DBConnection) string {
	sum := sha256.Sum256([]byte("driver\x00" + c.Driver +
		"\x00template\x00" + c.EnvTemplate +
		"\x00url\x00" + c.EncryptedURL))
	return hex.EncodeToString(sum[:])[:dbEnvFileFingerprintLen]
}

// DBConnection is one saved database connection.
//
// Exactly one of EncryptedURL and EnvTemplate is set.
//
// EncryptedURL is an envelope from internal/dbconnect.SealURL; the plaintext
// URL never reaches this struct.
//
// EnvTemplate holds an UNRESOLVED template such as "${DATABASE_URL}". It is
// not a secret — it names environment variables — so it is stored in the
// clear, and it is resolved per project when the connection is unlocked.
// A connection has no EncryptedURL when it has an EnvTemplate, and vice
// versa.
//
// EnvTemplate is the in-section mirror of the entry under
// DBEnvTemplatesKey. Read the template from the map, not from here: the map
// is the copy that survives a save from an older binary.
type DBConnection struct {
	Name         string `json:"name"`
	Driver       string `json:"driver"`
	EncryptedURL string `json:"url,omitempty"`
	// EnvTemplate is a template resolved against the environment at unlock
	// time. It is omitted from the JSON when empty, so a literal connection's
	// on-disk shape is unchanged.
	EnvTemplate string `json:"env_template,omitempty"`
	// EnvFile names one dotenv file for this connection (for example
	// ".env.staging"). Empty means the default .env + .env.local lookup.
	EnvFile string    `json:"env_file,omitempty"`
	Tunnel  *DBTunnel `json:"tunnel,omitempty"`
}

// DBConfig is the ocodeconfig.json "db" section.
type DBConfig struct {
	Connections []DBConnection `json:"connections,omitempty"`
}

// dbEnvTemplateLegacy is the Fingerprint of an entry read from the
// pre-fingerprint shape, a bare template string. No connection fingerprint is
// this value (fingerprints are hex), so it cannot collide with a real match.
// reconcileDBEnvTemplates applies a legacy entry only to a connection that has
// neither a URL nor a template, and the next save rewrites it fingerprinted.
const dbEnvTemplateLegacy = "legacy"

// dbEnvTemplates returns the templates stored under DBEnvTemplatesKey, or an
// empty map when the key is absent. A malformed value is an error: the caller
// decides how to surface it, and the raw value stays in Extra untouched.
//
// Values written before fingerprints existed are bare template strings. They
// are returned with the dbEnvTemplateLegacy fingerprint (see reconcileDBEnvTemplates).
func dbEnvTemplates(extra map[string]json.RawMessage) (map[string]dbEnvTemplateEntry, error) {
	out := map[string]dbEnvTemplateEntry{}
	if extra == nil {
		return out, nil
	}
	raw, ok := extra[DBEnvTemplatesKey]
	if !ok || len(raw) == 0 {
		return out, nil
	}
	var raws map[string]json.RawMessage
	if err := json.Unmarshal(raw, &raws); err != nil {
		return nil, fmt.Errorf("parse %s: %w", DBEnvTemplatesKey, err)
	}
	for name, v := range raws {
		var entry dbEnvTemplateEntry
		if err := json.Unmarshal(v, &entry); err == nil {
			out[name] = entry
			continue
		}
		var legacy string
		if err := json.Unmarshal(v, &legacy); err == nil {
			out[name] = dbEnvTemplateEntry{Template: legacy, Fingerprint: dbEnvTemplateLegacy}
			continue
		}
		return nil, fmt.Errorf("parse %s: value for %q is neither an object nor a string", DBEnvTemplatesKey, name)
	}
	return out, nil
}

// dbEnvFiles returns the selected env files stored under DBEnvFilesKey.
func dbEnvFiles(extra map[string]json.RawMessage) (map[string]dbEnvFileEntry, error) {
	out := map[string]dbEnvFileEntry{}
	if extra == nil {
		return out, nil
	}
	raw, ok := extra[DBEnvFilesKey]
	if !ok || len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]dbEnvFileEntry{}, fmt.Errorf("parse %s: %w", DBEnvFilesKey, err)
	}
	return out, nil
}

// reconcileDBEnvFiles fills env_file values that an older binary stripped from
// a connection, from a stored name -> entry map.
//
// The connection's own EnvFile is authoritative and is never overwritten. A
// stored entry applies only when its fingerprint matches the connection as it
// is now, so a connection re-created under the same name (different driver,
// template or URL) does not inherit the old file and therefore the old
// database. An entry whose file name fails validation is ignored too.
//
// An env file is meaningful for literal connections as well: a sealed URL can
// still have a tunnel whose fields come from that file.
func reconcileDBEnvFiles(conns []DBConnection, files map[string]dbEnvFileEntry) {
	for i := range conns {
		if conns[i].EnvFile != "" {
			continue
		}
		entry, ok := files[conns[i].Name]
		if !ok || entry.File == "" || entry.Fingerprint != dbConnectionFingerprint(conns[i]) {
			continue
		}
		file, err := normalizeDBEnvFile(entry.File)
		if err != nil {
			continue
		}
		conns[i].EnvFile = file
	}
}

// dbConnectionEnvFiles collects the selected env files, keyed by connection
// name, each with the fingerprint of the connection it was selected for.
func dbConnectionEnvFiles(conns []DBConnection) map[string]dbEnvFileEntry {
	out := map[string]dbEnvFileEntry{}
	for _, c := range conns {
		if c.EnvFile != "" {
			out[c.Name] = dbEnvFileEntry{File: c.EnvFile, Fingerprint: dbConnectionFingerprint(c)}
		}
	}
	return out
}

// reconcileDBEnvTemplates fills env_template values that an older binary
// stripped from a connection, from the stored name -> entry map.
//
// The connection's own EnvTemplate is authoritative and is never overwritten.
// A stored entry applies only when its fingerprint matches the connection as
// it is now, so a connection re-created under the same name (different driver,
// template or URL) does not inherit the old template and therefore the old
// database.
//
// Only a connection with no EncryptedURL takes a template. A map entry whose
// connection was deleted is stale: applying it to a literal connection that
// later reused the name would give that connection both a URL and a template.
//
// The fingerprint covers driver + template + URL, but the connection being
// repaired has lost its template — that is what this restores. The comparison
// therefore re-derives the fingerprint from the connection's driver and the
// entry's own template; a match means the connection is the database the
// entry was written for. EncryptedURL is empty here (guarded above), which is
// what a template entry's fingerprint was written with.
//
// A legacy entry (dbEnvTemplateLegacy, a pre-fingerprint bare string) cannot be
// matched, so it applies on the no-URL, no-template guards alone. Those guards
// are what keep a stale legacy entry from overriding newer data.
func reconcileDBEnvTemplates(conns []DBConnection, templates map[string]dbEnvTemplateEntry) {
	for i := range conns {
		if conns[i].EncryptedURL != "" {
			continue
		}
		if conns[i].EnvTemplate != "" {
			continue
		}
		entry, ok := templates[conns[i].Name]
		if !ok || entry.Template == "" {
			continue
		}
		if entry.Fingerprint != dbEnvTemplateLegacy && entry.Fingerprint != dbConnectionFingerprint(DBConnection{
			Driver:      conns[i].Driver,
			EnvTemplate: entry.Template,
		}) {
			continue
		}
		conns[i].EnvTemplate = entry.Template
	}
}

// AddDBConnection appends a saved connection under the ocodeconfig lock, so a
// concurrent session's other settings are kept. Names are unique.
//
// verified is the saved set the caller checked the master password against,
// before taking the lock (Argon2id is too slow to run under it). If the saved
// set no longer matches verified, nothing is written and ErrDBConnectionsChanged
// is returned.
func AddDBConnection(conn DBConnection, verified []DBConnection) error {
	conn, err := validateDBConnection(conn)
	if err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if !sameDBConnections(cfg.DB.Connections, verified) {
			return ErrDBConnectionsChanged
		}
		for _, existing := range cfg.DB.Connections {
			if existing.Name == conn.Name {
				return fmt.Errorf("db connection %q already exists", conn.Name)
			}
		}
		cfg.DB.Connections = append(cfg.DB.Connections, conn)
		return nil
	})
}

// ReplaceDBConnection overwrites the saved connection that shares conn's name,
// under the ocodeconfig lock. It is the edit counterpart of AddDBConnection and
// uses the same optimistic check: verified is the saved set the caller checked
// the master password against, and a set that changed since then is refused
// with ErrDBConnectionsChanged.
//
// The env-template and env-file side maps are not written here. They are
// derived from cfg.DB.Connections on every save (see writeOcodeConfigFile), so
// replacing the entry in the list keeps them in step.
func ReplaceDBConnection(conn DBConnection, verified []DBConnection) error {
	conn, err := validateDBConnection(conn)
	if err != nil {
		return err
	}
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		if !sameDBConnections(cfg.DB.Connections, verified) {
			return ErrDBConnectionsChanged
		}
		for i := range cfg.DB.Connections {
			if cfg.DB.Connections[i].Name == conn.Name {
				cfg.DB.Connections[i] = conn
				return nil
			}
		}
		return fmt.Errorf("db connection %q not found", conn.Name)
	})
}

// validateDBConnection checks a connection before it is saved and returns it
// with its env file normalized. Both AddDBConnection and ReplaceDBConnection
// apply it, so the rules cannot drift between them.
func validateDBConnection(conn DBConnection) (DBConnection, error) {
	if conn.Name == "" {
		return conn, fmt.Errorf("db connection name is required")
	}
	normalized, err := normalizeDBEnvFile(conn.EnvFile)
	if err != nil {
		return conn, err
	}
	conn.EnvFile = normalized
	if conn.Driver != DBDriverPostgres && conn.Driver != DBDriverMySQL {
		return conn, fmt.Errorf("unsupported db driver %q", conn.Driver)
	}
	// Exactly one of the two URL forms must be present. A connection with
	// neither has nothing to open; one with both is ambiguous about which
	// one wins at unlock time.
	switch {
	case conn.EncryptedURL == "" && conn.EnvTemplate == "":
		return conn, fmt.Errorf("db connection %q has no url", conn.Name)
	case conn.EncryptedURL != "" && conn.EnvTemplate != "":
		return conn, fmt.Errorf("db connection %q has both a url and an env template", conn.Name)
	}
	return conn, nil
}

// normalizeDBEnvFile validates a selected env file before it is saved, so a
// traversal or a malformed name never reaches disk or a later lookup.
func normalizeDBEnvFile(name string) (string, error) {
	normalized, err := envfile.NormalizeName(name)
	if err != nil {
		return "", fmt.Errorf("invalid env_file %q: %w", name, err)
	}
	return normalized, nil
}

// sameDBConnections reports whether two saved sets hold the same entries in the same order.
func sameDBConnections(a, b []DBConnection) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameDBConnection(a[i], b[i]) {
			return false
		}
	}
	return true
}

// sameDBConnection compares two entries by value. DBConnection.Tunnel is a
// pointer, so a plain == would compare addresses: two loads of the same file
// never match, and every save of a set holding a tunnel would be refused as changed.
func sameDBConnection(a, b DBConnection) bool {
	if (a.Tunnel == nil) != (b.Tunnel == nil) {
		return false
	}
	if a.Tunnel != nil && *a.Tunnel != *b.Tunnel {
		return false
	}
	a.Tunnel, b.Tunnel = nil, nil
	return a == b
}

// RemoveDBConnection deletes a saved connection by name under the ocodeconfig lock.
func RemoveDBConnection(name string) error {
	return withOcodeConfigLock(func(cfg *OcodeConfig) error {
		kept := cfg.DB.Connections[:0:0]
		for _, existing := range cfg.DB.Connections {
			if existing.Name != name {
				kept = append(kept, existing)
			}
		}
		if len(kept) == len(cfg.DB.Connections) {
			return fmt.Errorf("db connection %q not found", name)
		}
		cfg.DB.Connections = kept
		return nil
	})
}

// dbConnectionTemplates collects the environment templates of the given
// connections, as a name -> entry map. Each entry carries the fingerprint of
// the connection it was collected for, keeping the map bound to the database
// identities it was written for (see reconcileDBEnvTemplates).
func dbConnectionTemplates(conns []DBConnection) map[string]dbEnvTemplateEntry {
	out := map[string]dbEnvTemplateEntry{}
	for _, c := range conns {
		if c.EnvTemplate != "" {
			out[c.Name] = dbEnvTemplateEntry{
				Template:    c.EnvTemplate,
				Fingerprint: dbConnectionFingerprint(c),
			}
		}
	}
	return out
}
