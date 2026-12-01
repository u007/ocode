package server

import (
	"bytes"
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/dbconnect"
)

// dbSecretURL and dbSecretPW carry a distinctive password, so a substring check
// on a response or an error proves the password itself did not leak.
const (
	dbSecretURL = "postgres://app:s3cret-pw-XYZ@127.0.0.1:1/app?sslmode=disable"
	dbSecretPW  = "s3cret-pw-XYZ"
)

// dbPingConnector backs a pool whose ping the test controls: a nil err connects,
// anything else makes every connect, and so the ping, fail with that error.
type dbPingConnector struct{ err error }

func (c dbPingConnector) Connect(context.Context) (driver.Conn, error) {
	if c.err != nil {
		return nil, c.err
	}
	return dbPingConn{}, nil
}

func (dbPingConnector) Driver() driver.Driver { return nil }

// dbPingConn is a connection that only exists so a ping can succeed.
type dbPingConn struct{}

func (dbPingConn) Prepare(string) (driver.Stmt, error) {
	return nil, errors.New("not used in this test")
}
func (dbPingConn) Close() error              { return nil }
func (dbPingConn) Begin() (driver.Tx, error) { return nil, errors.New("not used in this test") }

// dbPlantPool caches db as the pooled handle for one connection on one surface,
// so the handler uses it instead of dialing. The pool is closed at cleanup.
func dbPlantPool(t *testing.T, h *Handler, surface, name string, db *sql.DB) {
	t.Helper()
	t.Cleanup(func() { _ = db.Close() })
	h.dbMu.Lock()
	defer h.dbMu.Unlock()
	if h.dbPools == nil {
		h.dbPools = make(map[string]map[string]*sql.DB)
	}
	if h.dbPools[surface] == nil {
		h.dbPools[surface] = make(map[string]*sql.DB)
	}
	h.dbPools[surface][name] = db
}

func dbDecodeBody(t *testing.T, rec *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
		t.Fatalf("decode body %q: %v", rec.Body.String(), err)
	}
}

// dbPutVia sends one PUT through the real route, so the {name} path value is
// populated the way the server populates it.
func dbPutVia(t *testing.T, h *Handler, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("PUT /api/dbconnect/connections/{name}", h.HandleDBConnectUpdate)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, target, bytes.NewReader(raw)))
	return rec
}

// TestDBConnectOpenFailureReturnsScrubbedReason: a failed open answers 502 with
// the real reason, and the password from the URL never appears in the body.
func TestDBConnectOpenFailureReturnsScrubbedReason(t *testing.T) {
	h := &Handler{}
	h.dbSetGrant("s1", dbGrant{"prod": {url: dbSecretURL}})

	rec := httptest.NewRecorder()
	h.HandleDBConnectTables(rec, httptest.NewRequest(http.MethodGet,
		"/api/dbconnect/tables?surface=s1&connection=prod", nil))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("tables with an unreachable host = %d, want 502 (body=%s)", rec.Code, rec.Body.String())
	}
	var out struct {
		Error string `json:"error"`
	}
	dbDecodeBody(t, rec, &out)
	if out.Error == "" {
		t.Fatal("502 carries no reason")
	}
	if strings.Contains(rec.Body.String(), dbSecretPW) {
		t.Fatalf("502 body leaked the password: %s", rec.Body.String())
	}
}

// TestDBScrubErrorRemovesURLAndPassword: a driver error that echoes the URL, in
// its raw or its decoded password form, comes back without the password.
func TestDBScrubErrorRemovesURLAndPassword(t *testing.T) {
	got := dbScrubError(fmt.Errorf("parse %q: invalid port", dbSecretURL), dbSecretURL)
	if strings.Contains(got, dbSecretPW) {
		t.Fatalf("scrubbed url error still has the password: %q", got)
	}
	if !strings.Contains(got, "invalid port") || !strings.Contains(got, dbRedacted) {
		t.Fatalf("scrub dropped the reason or left no marker: %q", got)
	}

	const escaped = "postgres://app:s3cret%2Dpw%2DXYZ@127.0.0.1:1/app"
	got = dbScrubError(fmt.Errorf("auth failed for %s", dbSecretPW), escaped)
	if strings.Contains(got, dbSecretPW) {
		t.Fatalf("decoded password survived the scrub: %q", got)
	}
}

// TestDBConnectTestReportsOKAndFailure covers the connection test endpoint: a
// working pool is ok, and each failure is a 200 with ok=false and no secret.
func TestDBConnectTestReportsOKAndFailure(t *testing.T) {
	type result struct {
		OK        bool   `json:"ok"`
		Error     string `json:"error"`
		ElapsedMS *int64 `json:"elapsed_ms"`
	}
	post := func(t *testing.T, h *Handler, body map[string]string) (*httptest.ResponseRecorder, result) {
		t.Helper()
		rec := dbPostJSON(t, h.HandleDBConnectTest, "/api/dbconnect/test", body)
		var res result
		if rec.Code == http.StatusOK {
			dbDecodeBody(t, rec, &res)
		}
		return rec, res
	}
	surface := map[string]string{"surface": "s1", "connection": "prod"}

	t.Run("ok", func(t *testing.T) {
		h := &Handler{}
		h.dbSetGrant("s1", dbGrant{"prod": {url: dbSecretURL}})
		dbPlantPool(t, h, "s1", "prod", sql.OpenDB(dbPingConnector{}))
		rec, res := post(t, h, surface)
		if rec.Code != http.StatusOK || !res.OK || res.ElapsedMS == nil || res.Error != "" {
			t.Fatalf("ok test = %d %s, want 200 ok with elapsed_ms", rec.Code, rec.Body.String())
		}
	})

	t.Run("ping fails with an echoed url", func(t *testing.T) {
		h := &Handler{}
		h.dbSetGrant("s1", dbGrant{"prod": {url: dbSecretURL}})
		dbPlantPool(t, h, "s1", "prod", sql.OpenDB(dbPingConnector{
			err: fmt.Errorf("dial %s: refused", dbSecretURL),
		}))
		rec, res := post(t, h, surface)
		if rec.Code != http.StatusOK || res.OK || res.Error == "" || res.ElapsedMS == nil {
			t.Fatalf("failed ping = %d %s, want 200 ok=false with a reason", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), dbSecretPW) {
			t.Fatalf("failed-ping body leaked the password: %s", rec.Body.String())
		}
	})

	t.Run("open fails", func(t *testing.T) {
		h := &Handler{}
		h.dbSetGrant("s1", dbGrant{"prod": {url: dbSecretURL}})
		rec, res := post(t, h, surface)
		if rec.Code != http.StatusOK || res.OK || res.Error == "" {
			t.Fatalf("failed open = %d %s, want 200 ok=false with a reason", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), dbSecretPW) {
			t.Fatalf("failed-open body leaked the password: %s", rec.Body.String())
		}
	})

	t.Run("locked", func(t *testing.T) {
		h := &Handler{}
		rec, _ := post(t, h, surface)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("locked test = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("missing fields", func(t *testing.T) {
		h := &Handler{}
		rec, _ := post(t, h, map[string]string{"surface": "s1"})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("missing connection = %d, want 400", rec.Code)
		}
	})
}

// TestDBConnectListExposesTunnelWithoutPassword: a connection with a tunnel shows
// its non-secret tunnel fields and password_set, and the password never appears.
func TestDBConnectListExposesTunnelWithoutPassword(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}
	tunnel := map[string]any{"host": "bastion", "remote_host": "db.internal", "remote_port": 5432,
		"auth_method": "password", "password": "tunnel-pw-SECRET"}
	if rec := dbPostJSON(t, h.HandleDBConnectAdd, "/api/dbconnect/connections", map[string]any{
		"name": "prod", "url": dbTestURL, "password": "master-pw", "tunnel": tunnel,
	}); rec.Code != http.StatusCreated {
		t.Fatalf("add prod = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := dbPostJSON(t, h.HandleDBConnectAdd, "/api/dbconnect/connections",
		map[string]string{"name": "plain", "url": dbTestURL, "password": "master-pw"}); rec.Code != http.StatusCreated {
		t.Fatalf("add plain = %d body=%s", rec.Code, rec.Body.String())
	}

	rec := httptest.NewRecorder()
	h.HandleDBConnectList(rec, httptest.NewRequest(http.MethodGet, "/api/dbconnect/connections?surface=s1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "tunnel-pw-SECRET") {
		t.Fatalf("list leaked the tunnel password: %s", rec.Body.String())
	}
	var out struct {
		Connections []struct {
			Name   string `json:"name"`
			Tunnel *struct {
				Host        string `json:"host"`
				RemoteHost  string `json:"remote_host"`
				RemotePort  int    `json:"remote_port"`
				AuthMethod  string `json:"auth_method"`
				PasswordSet bool   `json:"password_set"`
			} `json:"tunnel"`
		} `json:"connections"`
	}
	dbDecodeBody(t, rec, &out)
	seen := map[string]bool{}
	for _, c := range out.Connections {
		seen[c.Name] = true
		switch c.Name {
		case "prod":
			if c.Tunnel == nil {
				t.Fatal("prod lost its tunnel in the list")
			}
			if c.Tunnel.Host != "bastion" || c.Tunnel.RemoteHost != "db.internal" || c.Tunnel.RemotePort != 5432 {
				t.Fatalf("prod tunnel = %+v, want the saved fields", *c.Tunnel)
			}
			if !c.Tunnel.PasswordSet {
				t.Fatal("prod tunnel reports no stored password")
			}
		case "plain":
			if c.Tunnel != nil {
				t.Fatalf("plain connection shows a tunnel: %+v", *c.Tunnel)
			}
		}
	}
	if !seen["prod"] || !seen["plain"] {
		t.Fatalf("list = %v, want prod and plain", seen)
	}
}

// TestDBConnectUpdateReplacesURLAndLocksConnection: an edit saves the new URL
// sealed, answers without echoing it, and drops the unlocked grant.
func TestDBConnectUpdateReplacesURLAndLocksConnection(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}
	if rec := dbPostJSON(t, h.HandleDBConnectAdd, "/api/dbconnect/connections",
		map[string]string{"name": "prod", "url": dbTestURL, "password": "master-pw"}); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d body=%s", rec.Code, rec.Body.String())
	}
	if rec := dbPostJSON(t, h.HandleDBConnectUnlock, "/api/dbconnect/unlock",
		map[string]string{"surface": "s1", "password": "master-pw"}); rec.Code != http.StatusOK {
		t.Fatalf("unlock = %d body=%s", rec.Code, rec.Body.String())
	}
	if !dbListNames(t, h, "s1")["prod"] {
		t.Fatal("prod not unlocked before the edit")
	}

	const newURL = "postgres://app:NEWSECRET-pw@127.0.0.1:2/app?sslmode=disable"
	rec := dbPutVia(t, h, "/api/dbconnect/connections/prod",
		map[string]string{"url": newURL, "password": "master-pw"})
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "NEWSECRET") {
		t.Fatalf("update response leaked the url: %s", rec.Body.String())
	}
	if names := dbListNames(t, h, "s1"); names["prod"] || len(names) != 1 {
		t.Fatalf("after edit list = %v, want prod present and locked", names)
	}

	cfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.DB.Connections) != 1 {
		t.Fatalf("stored connections = %+v, want one", cfg.DB.Connections)
	}
	stored := cfg.DB.Connections[0]
	if strings.Contains(stored.EncryptedURL, "NEWSECRET") {
		t.Fatal("stored envelope holds the plaintext url")
	}
	opened, err := dbconnect.OpenURL(stored.EncryptedURL, "master-pw")
	if err != nil || opened != newURL {
		t.Fatalf("sealed url opens to %q (err %v), want the new url", opened, err)
	}
	if stored.Driver != config.DBDriverPostgres {
		t.Fatalf("driver = %q, want postgres", stored.Driver)
	}
}

func TestDBConnectUpdateUnknownNameIsNotFound(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}
	rec := dbPutVia(t, h, "/api/dbconnect/connections/nope",
		map[string]string{"url": dbTestURL, "password": "master-pw"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("update unknown = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}
}

// TestDBConnectUpdateChangesEnvFile: a template connection may point at another
// env file on edit, and the new selection is what gets saved.
func TestDBConnectUpdateChangesEnvFile(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}
	if rec := dbPostJSON(t, h.HandleDBConnectAdd, "/api/dbconnect/connections",
		map[string]string{"name": "tmpl", "url": "${DATABASE_URL}", "env_file": ".env.staging"}); rec.Code != http.StatusCreated {
		t.Fatalf("add template = %d body=%s", rec.Code, rec.Body.String())
	}

	rec := dbPutVia(t, h, "/api/dbconnect/connections/tmpl",
		map[string]string{"url": "${DATABASE_URL}", "env_file": ".env.other"})
	if rec.Code != http.StatusOK {
		t.Fatalf("env file change = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if len(cfg.DB.Connections) != 1 || cfg.DB.Connections[0].EnvFile != ".env.other" {
		t.Fatalf("stored connections = %+v, want env_file .env.other", cfg.DB.Connections)
	}

	rec = dbPutVia(t, h, "/api/dbconnect/connections/tmpl",
		map[string]string{"url": "${STAGING_DB_URL}", "env_file": ".env.other"})
	if rec.Code != http.StatusOK {
		t.Fatalf("same env file edit = %d body=%s", rec.Code, rec.Body.String())
	}
	cfg, err = config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.DB.Connections) != 1 {
		t.Fatalf("stored connections = %+v, want one", cfg.DB.Connections)
	}
	got := cfg.DB.Connections[0]
	if got.EnvTemplate != "${STAGING_DB_URL}" || got.EnvFile != ".env.other" {
		t.Fatalf("stored template = %q env_file = %q, want the edited template under .env.other", got.EnvTemplate, got.EnvFile)
	}
}

// TestDBConnectUpdateSavesTunnelConnection: a connection with a tunnel can be
// edited. Its saved set is loaded twice (once to verify, once under the lock), so
// this also proves the optimistic save check accepts a tunnel entry.
func TestDBConnectUpdateSavesTunnelConnection(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}
	tunnel := map[string]any{"host": "bastion", "remote_host": "db.internal", "remote_port": 5432}
	if rec := dbPostJSON(t, h.HandleDBConnectAdd, "/api/dbconnect/connections", map[string]any{
		"name": "prod", "url": dbTestURL, "password": "master-pw", "tunnel": tunnel,
	}); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d body=%s", rec.Code, rec.Body.String())
	}
	rec := dbPutVia(t, h, "/api/dbconnect/connections/prod", map[string]any{
		"url": dbTestURL, "password": "master-pw",
		"tunnel": map[string]any{"host": "bastion2", "remote_host": "db.internal", "remote_port": 5432},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("update tunnel connection = %d body=%s, want 200", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.DB.Connections) != 1 || cfg.DB.Connections[0].Tunnel == nil ||
		cfg.DB.Connections[0].Tunnel.Host != "bastion2" {
		t.Fatalf("stored connections = %+v, want the edited tunnel", cfg.DB.Connections)
	}
}

// TestDBConnectUpdateWrongMasterPasswordIs401: a password that does not open the
// saved set refuses the edit and leaves the stored URL as it was.
func TestDBConnectUpdateWrongMasterPasswordIs401(t *testing.T) {
	setHomeTree(t, t.TempDir())
	h := &Handler{}
	if rec := dbPostJSON(t, h.HandleDBConnectAdd, "/api/dbconnect/connections",
		map[string]string{"name": "prod", "url": dbTestURL, "password": "master-pw"}); rec.Code != http.StatusCreated {
		t.Fatalf("add = %d body=%s", rec.Code, rec.Body.String())
	}

	rec := dbPutVia(t, h, "/api/dbconnect/connections/prod",
		map[string]string{"url": "postgres://app:OTHER-pw@127.0.0.1:2/app", "password": "wrong-pw"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("update with wrong master password = %d, want 401 (body=%s)", rec.Code, rec.Body.String())
	}
	cfg, err := config.LoadOcodeConfigCopy()
	if err != nil {
		t.Fatal(err)
	}
	opened, err := dbconnect.OpenURL(cfg.DB.Connections[0].EncryptedURL, "master-pw")
	if err != nil || opened != dbTestURL {
		t.Fatalf("stored url changed after a refused edit: %q (err %v)", opened, err)
	}
}
