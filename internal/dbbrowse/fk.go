package dbbrowse

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
)

// Foreign-key labels and the parent-row picker.
//
// A child cell holds a bare key, so the grid shows the parent row's label
// instead. The label column is the first of fkLabelNames the parent has, else
// its first text column, else none (the raw key is shown). Both the grid and
// the picker use parentLabelColumn, so they always agree on the label.

// fkLabelNames are the preferred label columns, in order, matched
// case-insensitively.
var fkLabelNames = []string{"name", "label", "code", "description"}

// likeEscaper escapes LIKE wildcards and the escape character itself.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// ErrNoForeignKey reports a column that has no foreign key on the table.
var ErrNoForeignKey = errors.New("column has no foreign key")

// ErrUnusableForeignKey reports a foreign key that cannot address a parent row
// by one value: a composite key, or a parent with no single key column.
var ErrUnusableForeignKey = errors.New("foreign key cannot address a parent row")

// fkTarget is the parent side of one single-column foreign key.
type fkTarget struct {
	table string
	key   string // parent column the child value references
	label string // parent column that labels a row; "" when none fits
}

// resolveFKTarget describes the parent of fk. It returns ErrNoSuchTable when
// the parent is missing and ErrUnusableForeignKey when no single key exists.
//
// Callers must pass a foreign key that findForeignKey accepted, so a composite
// or multi-constraint column never reaches DescribeTable.
func resolveFKTarget(ctx context.Context, path string, fk ForeignKey) (fkTarget, error) {
	parent, err := DescribeTable(ctx, path, fk.Table)
	if err != nil {
		return fkTarget{}, err
	}
	key, err := parentKeyColumn(parent, fk.To)
	if err != nil {
		return fkTarget{}, err
	}
	return fkTarget{table: parent.Name, key: key, label: parentLabelColumn(parent, key)}, nil
}

// parentKeyColumn returns the parent column a foreign key references. An empty
// `to` means the parent's declared primary key, which must be a single column.
// The rowid is never used: it is not a key a child row can store.
func parentKeyColumn(parent TableSchema, to string) (string, error) {
	if to != "" {
		for _, c := range parent.Columns {
			if strings.EqualFold(c.Name, to) {
				return c.Name, nil
			}
		}
		return "", fmt.Errorf("%w: %s has no column %s", ErrUnusableForeignKey, parent.Name, to)
	}
	var pk []string
	for _, c := range parent.Columns {
		if c.PK > 0 {
			pk = append(pk, c.Name)
		}
	}
	if len(pk) != 1 {
		return "", fmt.Errorf("%w: %s has %d primary key columns, want 1", ErrUnusableForeignKey, parent.Name, len(pk))
	}
	return pk[0], nil
}

// parentLabelColumn picks the label column of a parent row. The key and the
// primary key are never the label: a label equal to the key says nothing.
func parentLabelColumn(parent TableSchema, key string) string {
	var candidates []Column
	for _, c := range parent.Columns {
		if c.PK == 0 && !strings.EqualFold(c.Name, key) {
			candidates = append(candidates, c)
		}
	}
	for _, want := range fkLabelNames {
		for _, c := range candidates {
			if strings.EqualFold(c.Name, want) {
				return c.Name
			}
		}
	}
	for _, c := range candidates {
		if hasTextAffinity(c.DeclType) {
			return c.Name
		}
	}
	return ""
}

// hasTextAffinity applies SQLite's affinity rules in order: a declared type
// containing INT is INTEGER affinity even when it also contains CHAR, so INT is
// checked first. CHAR, CLOB and TEXT anywhere in the type give TEXT affinity,
// which makes VARCHAR(255) a text column.
func hasTextAffinity(declType string) bool {
	t := strings.ToUpper(declType)
	if strings.Contains(t, "INT") {
		return false
	}
	return strings.Contains(t, "CHAR") || strings.Contains(t, "CLOB") || strings.Contains(t, "TEXT")
}

// findForeignKey is the one rule for whether a column can label or pick parent
// rows. It returns the column's foreign key only when the column carries
// exactly one foreign-key constraint and that constraint is single-column. A
// picked key must satisfy every parent it references, so a column with several
// constraints, or one inside a composite key, gets ErrUnusableForeignKey and no
// labels or picker. A column with no constraint is ErrNoForeignKey.
func findForeignKey(schema TableSchema, column string) (ForeignKey, error) {
	var on []ForeignKey
	for _, fk := range schema.ForeignKeys {
		if strings.EqualFold(fk.From, column) {
			on = append(on, fk)
		}
	}
	switch {
	case len(on) == 0:
		return ForeignKey{}, fmt.Errorf("%w: %s.%s", ErrNoForeignKey, schema.Name, column)
	case len(on) > 1:
		return ForeignKey{}, fmt.Errorf("%w: %s.%s has %d foreign keys", ErrUnusableForeignKey, schema.Name, column, len(on))
	case on[0].Composite:
		return ForeignKey{}, fmt.Errorf("%w: %s.%s spans several columns", ErrUnusableForeignKey, schema.Name, column)
	}
	return on[0], nil
}

// skippedFKs records the foreign keys already logged as skipped, keyed by table,
// child column and parent, so a page load does not repeat the same line.
var skippedFKs sync.Map

// logSkippedFK logs why a foreign key gives no labels, once per process.
func logSkippedFK(table string, fk ForeignKey, err error) {
	key := table + "\x00" + fk.From + "\x00" + fk.Table
	if _, seen := skippedFKs.LoadOrStore(key, true); seen {
		return
	}
	log.Printf("dbbrowse: labels for %s.%s skipped: %v", table, fk.From, err)
}

// ForeignKeyLabels returns the parent label of each foreign-key cell in page,
// keyed by the child column name and index-aligned with page.Rows. An entry is
// nil for a NULL cell, a dangling reference, or a parent value with no label.
//
// A column is absent when its parent has no label column. A parent table or
// key that is missing is a legal SQLite state, so that foreign key is logged
// and skipped while the rest of the page still loads. Any other error fails.
func ForeignKeyLabels(ctx context.Context, path string, schema TableSchema, page ResultSet) (map[string][]*string, error) {
	out := map[string][]*string{}
	for _, fk := range schema.ForeignKeys {
		idx := resultColumnIndex(page, fk.From)
		if idx < 0 {
			continue
		}
		// The usability rule runs before any parent is described, so a skipped
		// composite or multi-constraint key costs no query.
		if _, err := findForeignKey(schema, fk.From); err != nil {
			logSkippedFK(schema.Name, fk, err)
			continue
		}
		target, err := resolveFKTarget(ctx, path, fk)
		if err != nil {
			if errors.Is(err, ErrNoSuchTable) || errors.Is(err, ErrUnusableForeignKey) {
				logSkippedFK(schema.Name, fk, err)
				continue
			}
			return nil, err
		}
		if target.label == "" {
			continue
		}
		labels, err := referencedLabels(ctx, path, target, page, idx)
		if err != nil {
			return nil, err
		}
		out[page.Columns[idx].Name] = labels
	}
	return out, nil
}

// referencedLabels runs one batched lookup for the distinct values of the
// page's foreign-key column. Bound values are the originals, not strings, so
// the parent's affinity applies to the comparison exactly as it does in a join.
func referencedLabels(ctx context.Context, path string, t fkTarget, page ResultSet, idx int) ([]*string, error) {
	var values []any
	seen := map[string]bool{}
	for _, row := range page.Rows {
		k := ExactValue(row[idx])
		if k == nil || seen[*k] {
			continue
		}
		seen[*k] = true
		values = append(values, row[idx])
	}
	labelOf := map[string]string{}
	if len(values) > 0 {
		q := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s IN (%s)",
			QuoteIdent(t.key), QuoteIdent(t.label), QuoteIdent(t.table), QuoteIdent(t.key),
			placeholders(len(values)))
		res, err := queryWithArgs(ctx, path, q, values, MaxLimit)
		if err != nil {
			return nil, err
		}
		for _, row := range res.Rows {
			k := ExactValue(row[0])
			l := ExactValue(row[1])
			if k != nil && l != nil {
				labelOf[*k] = *l
			}
		}
	}
	out := make([]*string, len(page.Rows))
	for i, row := range page.Rows {
		k := ExactValue(row[idx])
		if k == nil {
			continue
		}
		if label, ok := labelOf[*k]; ok {
			out[i] = &label
		}
	}
	return out, nil
}

// FKOption is one parent row offered by the foreign-key picker. Key is the
// exact value to store; Label is nil when the parent has no label column or
// the label is NULL.
type FKOption struct {
	Key   string  `json:"key"`
	Label *string `json:"label"`
}

// FKOptions is one page of the parent rows a foreign-key column can reference.
type FKOptions struct {
	KeyColumn   string     `json:"key_column"`
	LabelColumn string     `json:"label_column"`
	Rows        []FKOption `json:"rows"`
	Total       int64      `json:"total"`
}

// FKOptionsPage lists the parent rows that column can reference. Rows are
// sorted by label then key so pages are stable. query is a case-insensitive
// substring match against the label or the key; LIKE wildcards in it are
// literal.
func FKOptionsPage(ctx context.Context, path string, schema TableSchema, column, query string, limit, offset int) (FKOptions, error) {
	fk, err := findForeignKey(schema, column)
	if err != nil {
		return FKOptions{}, err
	}
	target, err := resolveFKTarget(ctx, path, fk)
	if err != nil {
		return FKOptions{}, err
	}
	if offset < 0 {
		offset = 0
	}
	key := QuoteIdent(target.key)
	table := QuoteIdent(target.table)
	where := fmt.Sprintf("WHERE %s IS NOT NULL AND typeof(%s) <> 'blob'", key, key)
	var args []any
	if query != "" {
		pattern := "%" + likeEscaper.Replace(query) + "%"
		conds := []string{fmt.Sprintf("CAST(%s AS TEXT) LIKE ? ESCAPE '\\'", key)}
		args = append(args, pattern)
		if target.label != "" {
			conds = append(conds, fmt.Sprintf("CAST(%s AS TEXT) LIKE ? ESCAPE '\\'", QuoteIdent(target.label)))
			args = append(args, pattern)
		}
		where += " AND (" + strings.Join(conds, " OR ") + ")"
	}

	countRes, err := queryWithArgs(ctx, path, fmt.Sprintf("SELECT COUNT(*) FROM %s %s", table, where), args, 1)
	if err != nil {
		return FKOptions{}, err
	}
	total, ok := countRes.Rows[0][0].(int64)
	if !ok {
		return FKOptions{}, fmt.Errorf("count of %s: unexpected type %T", target.table, countRes.Rows[0][0])
	}

	sel := key
	order := key
	if target.label != "" {
		label := QuoteIdent(target.label)
		sel += ", " + label
		order = label + ", " + key
	}
	q := fmt.Sprintf("SELECT %s FROM %s %s ORDER BY %s LIMIT ? OFFSET ?", sel, table, where, order)
	pageArgs := append(append([]any{}, args...), clampLimit(limit), offset)
	res, err := queryWithArgs(ctx, path, q, pageArgs, clampLimit(limit))
	if err != nil {
		return FKOptions{}, err
	}
	out := FKOptions{
		KeyColumn:   target.key,
		LabelColumn: target.label,
		Rows:        []FKOption{},
		Total:       total,
	}
	for _, row := range res.Rows {
		k := ExactValue(row[0])
		if k == nil {
			return FKOptions{}, fmt.Errorf("key of %s: value %v has no exact form", target.table, row[0])
		}
		opt := FKOption{Key: *k}
		if target.label != "" {
			opt.Label = ExactValue(row[1])
		}
		out.Rows = append(out.Rows, opt)
	}
	return out, nil
}

// resultColumnIndex finds a result column by name, case-insensitively as SQLite does.
func resultColumnIndex(page ResultSet, name string) int {
	for i, c := range page.Columns {
		if strings.EqualFold(c.Name, name) {
			return i
		}
	}
	return -1
}

// placeholders returns n comma-separated "?" bind markers.
func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}
