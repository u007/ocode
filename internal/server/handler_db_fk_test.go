package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"testing"
)

const dbFKFixture = `CREATE TABLE owners(id INTEGER PRIMARY KEY, name TEXT);
	INSERT INTO owners VALUES (9007199254740993,'Ann'),(2,'Bob');
	CREATE TABLE pets(id INTEGER PRIMARY KEY, owner_id INTEGER REFERENCES owners(id));
	INSERT INTO pets VALUES (1,9007199254740993),(2,NULL),(3,2);`

func TestDBTableCarriesFKLabelsAlignedWithRows(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	dbPath := filepath.Join(tmpDir, "app.db")
	seedDB(t, dbPath, dbFKFixture)

	rec := httptest.NewRecorder()
	h.HandleDBTable(rec, httptest.NewRequest(http.MethodGet, "/api/db/table?path="+url.QueryEscape(dbPath)+"&table=pets", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		FKLabels map[string][]*string `json:"fk_labels"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	labels := body.FKLabels["owner_id"]
	if len(labels) != 3 {
		t.Fatalf("owner_id labels = %v, want 3 index-aligned entries", labels)
	}
	if labels[0] == nil || *labels[0] != "Ann" || labels[1] != nil || labels[2] == nil || *labels[2] != "Bob" {
		t.Fatalf("owner_id labels = [%v %v %v], want [Ann <nil> Bob]", ptrOrNil(labels[0]), ptrOrNil(labels[1]), ptrOrNil(labels[2]))
	}
}

func ptrOrNil(p *string) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestDBFKOptionsListsParentRowsWithExactKeys(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	dbPath := filepath.Join(tmpDir, "app.db")
	seedDB(t, dbPath, dbFKFixture)

	q := url.Values{"path": {dbPath}, "table": {"pets"}, "column": {"owner_id"}, "q": {"ann"}}
	rec := httptest.NewRecorder()
	h.HandleDBFKOptions(rec, httptest.NewRequest(http.MethodGet, "/api/db/fk-options?"+q.Encode(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		KeyColumn   string `json:"key_column"`
		LabelColumn string `json:"label_column"`
		Rows        []struct {
			Key   string  `json:"key"`
			Label *string `json:"label"`
		} `json:"rows"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.KeyColumn != "id" || body.LabelColumn != "name" || body.Total != 1 || len(body.Rows) != 1 {
		t.Fatalf("body = %+v, want one match on owners.name", body)
	}
	if body.Rows[0].Key != "9007199254740993" || body.Rows[0].Label == nil || *body.Rows[0].Label != "Ann" {
		t.Fatalf("row = %+v, want exact key 9007199254740993 labelled Ann", body.Rows[0])
	}
}

func TestDBFKOptionsRefusesANonForeignKeyColumn(t *testing.T) {
	h, tmpDir := newFilesHandler(t)
	dbPath := filepath.Join(tmpDir, "app.db")
	seedDB(t, dbPath, dbFKFixture)

	q := url.Values{"path": {dbPath}, "table": {"pets"}, "column": {"id"}}
	rec := httptest.NewRecorder()
	h.HandleDBFKOptions(rec, httptest.NewRequest(http.MethodGet, "/api/db/fk-options?"+q.Encode(), nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for a column with no foreign key; body = %s", rec.Code, rec.Body.String())
	}
}
