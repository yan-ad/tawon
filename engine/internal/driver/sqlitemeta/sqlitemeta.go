// Package sqlitemeta reads schema metadata from SQLite-compatible servers through plain queries.
package sqlitemeta

import (
	"context"
	"fmt"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// QueryFunc runs one statement and returns at most limit rows.
type QueryFunc func(ctx context.Context, sql string, limit int) (*types.QueryResult, error)

const maxRows = 10_000

// Tables lists tables and views, leaving out engine-internal ones.
func Tables(ctx context.Context, q QueryFunc) ([]types.TableInfo, error) {
	rows, err := records(ctx, q, `SELECT name, UPPER(type) AS table_type FROM sqlite_master
WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite\_%' ESCAPE '\' AND name NOT LIKE '\_cf\_%' ESCAPE '\'
ORDER BY type ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, types.TableInfo{Name: r.text("name"), TableType: r.text("table_type")})
	}
	return out, nil
}

// Structure reads the columns, indexes, foreign keys and DDL of one table.
func Structure(ctx context.Context, q QueryFunc, database, table string) (*types.TableStructure, error) {
	rows, err := records(ctx, q, "PRAGMA table_info("+quoteIdent(table)+")")
	if err != nil {
		return nil, err
	}
	st := &types.TableStructure{
		Database:    database,
		Table:       table,
		Columns:     make([]types.ColumnInfo, 0, len(rows)),
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}
	for i, r := range rows {
		col := types.ColumnInfo{
			Name:            r.text("name"),
			DataType:        r.text("type"),
			Nullable:        r.text("notnull") == "0",
			PrimaryKey:      r.text("pk") != "0",
			OrdinalPosition: i + 1,
		}
		if c, ok := r["dflt_value"]; ok && c.Kind != types.CellNull {
			v := c.Display
			col.DefaultValue = &v
		}
		st.Columns = append(st.Columns, col)
	}

	if rows, err = records(ctx, q, "PRAGMA index_list("+quoteIdent(table)+")"); err != nil {
		return nil, fmt.Errorf("list indexes: %w", err)
	}
	for _, r := range rows {
		idx := types.IndexInfo{Name: r.text("name"), Unique: r.text("unique") == "1", Primary: r.text("origin") == "pk"}
		cols, err := records(ctx, q, "PRAGMA index_info("+quoteIdent(idx.Name)+")")
		if err != nil {
			return nil, fmt.Errorf("read index %s: %w", idx.Name, err)
		}
		for _, c := range cols {
			if c["name"].Kind != types.CellNull {
				idx.Columns = append(idx.Columns, c.text("name"))
			}
		}
		st.Indexes = append(st.Indexes, idx)
	}

	if rows, err = records(ctx, q, "PRAGMA foreign_key_list("+quoteIdent(table)+")"); err != nil {
		return nil, fmt.Errorf("list foreign keys: %w", err)
	}
	byID := make(map[string]int)
	for _, r := range rows {
		id := r.text("id")
		at, ok := byID[id]
		if !ok {
			at = len(st.ForeignKeys)
			byID[id] = at
			st.ForeignKeys = append(st.ForeignKeys, types.ForeignKeyInfo{
				Name:            fmt.Sprintf("fk_%s_%s", table, id),
				ReferencedTable: r.text("table"),
				OnUpdate:        r.text("on_update"),
				OnDelete:        r.text("on_delete"),
			})
		}
		fk := &st.ForeignKeys[at]
		fk.Columns = append(fk.Columns, r.text("from"))
		// "to" is NULL when the key points at the parent's primary key.
		if r["to"].Kind != types.CellNull {
			fk.ReferencedCols = append(fk.ReferencedCols, r.text("to"))
		}
	}

	rows, err = records(ctx, q, "SELECT sql FROM sqlite_master WHERE type IN ('table', 'view') AND name = '"+strings.ReplaceAll(table, "'", "''")+"'")
	if err != nil {
		return nil, fmt.Errorf("read DDL: %w", err)
	}
	if len(rows) > 0 && rows[0]["sql"].Kind != types.CellNull {
		st.DDL = rows[0].text("sql")
	}
	return st, nil
}

type record map[string]types.CellValue

func (r record) text(key string) string { return r[key].Display }

func records(ctx context.Context, q QueryFunc, sql string) ([]record, error) {
	res, err := q(ctx, sql, maxRows)
	if err != nil {
		return nil, err
	}
	out := make([]record, 0, len(res.Rows))
	for _, row := range res.Rows {
		r := make(record, len(row))
		for i, cell := range row {
			if i < len(res.Columns) {
				r[res.Columns[i].Name] = cell
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
