package dbbrowse

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

// parentLabelFor describes a parent table built from ddl and returns the
// label column the heuristic picks for it, keyed on its primary key.
func parentLabelFor(t *testing.T, name, ddl string) string {
	t.Helper()
	path := makeDB(t, name, ddl)
	schema, err := DescribeTable(context.Background(), path, "p")
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	key, err := parentKeyColumn(schema, "")
	if err != nil {
		t.Fatalf("parentKeyColumn: %v", err)
	}
	return parentLabelColumn(schema, key)
}

func TestParentLabelColumnHeuristic(t *testing.T) {
	cases := []struct {
		name string
		ddl  string
		want string
	}{
		{"hardcoded name wins over later columns", `CREATE TABLE p(id INTEGER PRIMARY KEY, description TEXT, code TEXT, label TEXT, name TEXT)`, "name"},
		{"label is second in the preference order", `CREATE TABLE p(id INTEGER PRIMARY KEY, description TEXT, code TEXT, label TEXT)`, "label"},
		{"name is first in the preference order", `CREATE TABLE p(id INTEGER PRIMARY KEY, description TEXT, code TEXT, name TEXT)`, "name"},
		{"code beats description", `CREATE TABLE p(id INTEGER PRIMARY KEY, description TEXT, code TEXT)`, "code"},
		{"match is case-insensitive", `CREATE TABLE p(id INTEGER PRIMARY KEY, Name TEXT)`, "Name"},
		{"falls back to first text column", `CREATE TABLE p(id INTEGER PRIMARY KEY, amount INTEGER, note TEXT, memo TEXT)`, "note"},
		{"VARCHAR counts as text", `CREATE TABLE p(id INTEGER PRIMARY KEY, amount INTEGER, note VARCHAR(255))`, "note"},
		{"INT beats CHAR in affinity order", `CREATE TABLE p(id INTEGER PRIMARY KEY, pointcode INTEGER)`, ""},
		{"no text column gives no label", `CREATE TABLE p(id INTEGER PRIMARY KEY, amount INTEGER)`, ""},
		{"primary key is never the label", `CREATE TABLE p(code TEXT PRIMARY KEY, amount INTEGER)`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parentLabelFor(t, "label.db", tc.ddl); got != tc.want {
				t.Fatalf("label = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestSQLiteLikeWithEscapeIsReadOnly pins that the picker's ESCAPE clause
// passes the same read-only gate as every other statement.
func TestSQLiteLikeWithEscapeIsReadOnly(t *testing.T) {
	if err := validateReadOnlyStatement(`SELECT id FROM p WHERE CAST(name AS TEXT) LIKE ? ESCAPE '\' ORDER BY name`); err != nil {
		t.Fatalf("validateReadOnlyStatement rejected an ESCAPE clause: %v", err)
	}
}

// labelDB is a parent with an exact >2^53 integer key and a child that
// references it with a NULL and a dangling value in the same page.
const labelDB = `
CREATE TABLE p(id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO p VALUES (9007199254740993, 'big'), (2, 'two'), (3, NULL);
CREATE TABLE c(id INTEGER PRIMARY KEY, p_id INTEGER REFERENCES p(id));
INSERT INTO c VALUES (1, 9007199254740993), (2, NULL), (3, 999), (4, 2), (5, 3), (6, 2);
`

func TestForeignKeyLabelsAlignWithRows(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "labels.db", labelDB)
	schema, err := DescribeTable(ctx, path, "c")
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	page, err := TablePage(ctx, path, "c", 100, 0)
	if err != nil {
		t.Fatalf("TablePage: %v", err)
	}
	labels, err := ForeignKeyLabels(ctx, path, schema, page)
	if err != nil {
		t.Fatalf("ForeignKeyLabels: %v", err)
	}
	big, two := "big", "two"
	want := []*string{&big, nil, nil, &two, nil, &two}
	got := labels["p_id"]
	if len(got) != len(page.Rows) {
		t.Fatalf("labels length = %d, want %d (index-aligned with rows)", len(got), len(page.Rows))
	}
	for i := range want {
		if (got[i] == nil) != (want[i] == nil) || (want[i] != nil && *got[i] != *want[i]) {
			t.Errorf("row %d label = %v, want %v", i, ptrText(got[i]), ptrText(want[i]))
		}
	}
}

func ptrText(p *string) string {
	if p == nil {
		return "<nil>"
	}
	return *p
}

func TestForeignKeyLabelsSkipCompositeAndEmptyTargets(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "skips.db", `
CREATE TABLE pc(a INTEGER, b INTEGER, name TEXT, PRIMARY KEY(a, b));
INSERT INTO pc VALUES (1, 1, 'x');
CREATE TABLE cc(x INTEGER, y INTEGER, FOREIGN KEY(x, y) REFERENCES pc(a, b));
INSERT INTO cc VALUES (1, 1);
CREATE TABLE noname(id INTEGER PRIMARY KEY, amount INTEGER);
INSERT INTO noname VALUES (1, 10);
CREATE TABLE nopk(a TEXT, name TEXT);
INSERT INTO nopk VALUES ('k', 'n');
CREATE TABLE cn(r INTEGER REFERENCES noname);
INSERT INTO cn VALUES (1);
CREATE TABLE cp(r INTEGER REFERENCES nopk);
INSERT INTO cp VALUES ('k');
CREATE TABLE ghost_child(g INTEGER REFERENCES ghost(id));
INSERT INTO ghost_child VALUES (1);
`)
	cases := map[string]string{"cc": "x", "cn": "r", "cp": "r", "ghost_child": "g"}
	for table, col := range cases {
		t.Run(table, func(t *testing.T) {
			schema, err := DescribeTable(ctx, path, table)
			if err != nil {
				t.Fatalf("DescribeTable: %v", err)
			}
			page, err := TablePage(ctx, path, table, 100, 0)
			if err != nil {
				t.Fatalf("TablePage: %v", err)
			}
			labels, err := ForeignKeyLabels(ctx, path, schema, page)
			if err != nil {
				t.Fatalf("ForeignKeyLabels returned %v; a skipped foreign key must not fail the page", err)
			}
			if _, present := labels[col]; present {
				t.Fatalf("labels[%s] present, want skipped", col)
			}
		})
	}

	t.Run("composite key is marked and refused by the picker", func(t *testing.T) {
		schema, err := DescribeTable(ctx, path, "cc")
		if err != nil {
			t.Fatalf("DescribeTable: %v", err)
		}
		if len(schema.ForeignKeys) != 2 || !schema.ForeignKeys[0].Composite || !schema.ForeignKeys[1].Composite {
			t.Fatalf("foreign keys = %+v, want two composite entries", schema.ForeignKeys)
		}
		_, err = FKOptionsPage(ctx, path, schema, "x", "", 10, 0)
		if !errors.Is(err, ErrUnusableForeignKey) {
			t.Fatalf("FKOptionsPage err = %v, want ErrUnusableForeignKey", err)
		}
	})

	t.Run("parent without a primary key is refused by the picker", func(t *testing.T) {
		schema, err := DescribeTable(ctx, path, "cp")
		if err != nil {
			t.Fatalf("DescribeTable: %v", err)
		}
		_, err = FKOptionsPage(ctx, path, schema, "r", "", 10, 0)
		if !errors.Is(err, ErrUnusableForeignKey) {
			t.Fatalf("FKOptionsPage err = %v, want ErrUnusableForeignKey", err)
		}
	})
}

func TestForeignKeyLabelsEmptyToUsesParentPrimaryKey(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "emptyto.db", `
CREATE TABLE p(id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO p VALUES (7, 'seven');
CREATE TABLE c(id INTEGER PRIMARY KEY, p_id INTEGER REFERENCES p);
INSERT INTO c VALUES (1, 7);
`)
	schema, err := DescribeTable(ctx, path, "c")
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	page, err := TablePage(ctx, path, "c", 100, 0)
	if err != nil {
		t.Fatalf("TablePage: %v", err)
	}
	labels, err := ForeignKeyLabels(ctx, path, schema, page)
	if err != nil {
		t.Fatalf("ForeignKeyLabels: %v", err)
	}
	if got := ptrText(labels["p_id"][0]); got != "seven" {
		t.Fatalf("label = %q, want seven", got)
	}
}

func TestFKOptionsPageSearchEscapesWildcardsAndPaginates(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "options.db", `
CREATE TABLE p(code TEXT PRIMARY KEY, label TEXT);
INSERT INTO p VALUES ('a', '100% pure'), ('b', '100 pure'), ('c', 'a_b'), ('d', 'axb'), ('e', 'delta');
CREATE TABLE c(id INTEGER PRIMARY KEY, p_code TEXT REFERENCES p(code));
`)
	schema, err := DescribeTable(ctx, path, "c")
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}

	t.Run("percent and underscore are literal", func(t *testing.T) {
		pct, err := FKOptionsPage(ctx, path, schema, "p_code", "%", 10, 0)
		if err != nil {
			t.Fatalf("FKOptionsPage %%: %v", err)
		}
		if pct.Total != 1 || pct.Rows[0].Key != "a" {
			t.Fatalf("search %% = %+v, want only key a", pct)
		}
		under, err := FKOptionsPage(ctx, path, schema, "p_code", "_", 10, 0)
		if err != nil {
			t.Fatalf("FKOptionsPage _: %v", err)
		}
		if under.Total != 1 || under.Rows[0].Key != "c" {
			t.Fatalf("search _ = %+v, want only key c", under)
		}
	})

	t.Run("paginates sorted by label then key with a total", func(t *testing.T) {
		page, err := FKOptionsPage(ctx, path, schema, "p_code", "", 2, 2)
		if err != nil {
			t.Fatalf("FKOptionsPage: %v", err)
		}
		if page.Total != 5 || page.KeyColumn != "code" || page.LabelColumn != "label" {
			t.Fatalf("page = %+v, want total 5, key code, label label", page)
		}
		// Sorted by label: "100 pure", "100% pure", "a_b", "axb", "delta".
		// Offset 2 with limit 2 is "a_b" and "axb".
		var keys []string
		for _, r := range page.Rows {
			keys = append(keys, r.Key)
		}
		if !reflect.DeepEqual(keys, []string{"c", "d"}) {
			t.Fatalf("keys = %v, want [c d]", keys)
		}
	})

	t.Run("empty result is an empty array with a zero total", func(t *testing.T) {
		none, err := FKOptionsPage(ctx, path, schema, "p_code", "nothing-matches", 10, 0)
		if err != nil {
			t.Fatalf("FKOptionsPage: %v", err)
		}
		if none.Rows == nil || len(none.Rows) != 0 || none.Total != 0 {
			t.Fatalf("empty page = %+v, want Rows [] and Total 0", none)
		}
	})

	t.Run("unknown column is refused", func(t *testing.T) {
		_, err := FKOptionsPage(ctx, path, schema, "id", "", 10, 0)
		if !errors.Is(err, ErrNoForeignKey) {
			t.Fatalf("err = %v, want ErrNoForeignKey", err)
		}
	})
}

func TestFKOptionsKeyAboveTwoToThe53IsExact(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "bigkey.db", labelDB)
	schema, err := DescribeTable(ctx, path, "c")
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	opts, err := FKOptionsPage(ctx, path, schema, "p_id", "big", 10, 0)
	if err != nil {
		t.Fatalf("FKOptionsPage: %v", err)
	}
	if len(opts.Rows) != 1 || opts.Rows[0].Key != "9007199254740993" {
		t.Fatalf("rows = %+v, want the exact key 9007199254740993", opts.Rows)
	}
}

// multiFKDB is a child whose p_id references two different parents. A key
// picked for one parent can violate the other, so the column gets no labels
// and no picker.
const multiFKDB = `
CREATE TABLE p1(id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO p1 VALUES (1, 'one');
CREATE TABLE p2(id INTEGER PRIMARY KEY, name TEXT);
INSERT INTO p2 VALUES (1, 'uno');
CREATE TABLE multi_child(id INTEGER PRIMARY KEY, p_id INTEGER, FOREIGN KEY(p_id) REFERENCES p1(id), FOREIGN KEY(p_id) REFERENCES p2(id));
INSERT INTO multi_child VALUES (1, 1);
`

func TestMultiForeignKeyColumnGetsNoLabelsOrPicker(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "multifk.db", multiFKDB)
	schema, err := DescribeTable(ctx, path, "multi_child")
	if err != nil {
		t.Fatalf("DescribeTable: %v", err)
	}
	page, err := TablePage(ctx, path, "multi_child", 100, 0)
	if err != nil {
		t.Fatalf("TablePage: %v", err)
	}
	labels, err := ForeignKeyLabels(ctx, path, schema, page)
	if err != nil {
		t.Fatalf("ForeignKeyLabels: %v", err)
	}
	if _, present := labels["p_id"]; present {
		t.Fatalf("labels[p_id] present, want none for a column with two foreign keys")
	}
	_, err = FKOptionsPage(ctx, path, schema, "p_id", "", 10, 0)
	if !errors.Is(err, ErrUnusableForeignKey) {
		t.Fatalf("FKOptionsPage err = %v, want ErrUnusableForeignKey", err)
	}
}

// TestSkippedForeignKeysRunNoParentQuery pins that a composite or multi-key
// column is skipped before its parent is described. A cancelled context makes
// any DescribeTable fail, so a nil error with no label proves no query ran.
func TestSkippedForeignKeysRunNoParentQuery(t *testing.T) {
	ctx := context.Background()
	path := makeDB(t, "noquery.db", `
CREATE TABLE nq_pc(a INTEGER, b INTEGER, name TEXT, PRIMARY KEY(a, b));
INSERT INTO nq_pc VALUES (1, 1, 'x');
CREATE TABLE nq_comp(x INTEGER, y INTEGER, FOREIGN KEY(x, y) REFERENCES nq_pc(a, b));
INSERT INTO nq_comp VALUES (1, 1);
CREATE TABLE nq_p1(id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE nq_p2(id INTEGER PRIMARY KEY, name TEXT);
CREATE TABLE nq_multi(id INTEGER PRIMARY KEY, p_id INTEGER, FOREIGN KEY(p_id) REFERENCES nq_p1(id), FOREIGN KEY(p_id) REFERENCES nq_p2(id));
INSERT INTO nq_multi VALUES (1, 1);
`)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	cases := []struct{ table, column string }{{"nq_comp", "x"}, {"nq_multi", "p_id"}}
	for _, tc := range cases {
		t.Run(tc.table, func(t *testing.T) {
			schema, err := DescribeTable(ctx, path, tc.table)
			if err != nil {
				t.Fatalf("DescribeTable: %v", err)
			}
			page, err := TablePage(ctx, path, tc.table, 100, 0)
			if err != nil {
				t.Fatalf("TablePage: %v", err)
			}
			labels, err := ForeignKeyLabels(cancelled, path, schema, page)
			if err != nil {
				t.Fatalf("ForeignKeyLabels with a cancelled context returned %v; a skipped key ran a parent query", err)
			}
			if _, present := labels[tc.column]; present {
				t.Fatalf("labels[%s] present, want skipped", tc.column)
			}
		})
	}
}
