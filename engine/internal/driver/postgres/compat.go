package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// The queries here cover wire-compatible engines whose catalogs lack what the PostgreSQL ones rely on.

// compatDatabases lists databases without size, encoding or comments. The configured one comes
// first, because the app opens the first database.
func (s *session) compatDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	out := []types.DatabaseInfo{{Name: s.defaultDB}}
	if s.kind == types.EngineQuestDB { // a server has exactly one database
		return out, nil
	}
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return nil, err
	}
	query := `SELECT datname FROM pg_database ORDER BY datname`
	if s.kind == types.EngineRedshift {
		query = `SELECT datname FROM pg_database WHERE datallowconn AND NOT datistemplate AND datname NOT IN ('padb_harvest') ORDER BY datname`
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		if name != s.defaultDB {
			out = append(out, types.DatabaseInfo{Name: name})
		}
	}
	return out, rows.Err()
}

// redshiftStructure reads information_schema, because Redshift cannot search pg_index.indkey.
// Its primary keys are planner hints that the server never enforces.
func redshiftStructure(ctx context.Context, db *sql.DB, database, schema, table string) (*types.TableStructure, error) {
	keys := make(map[string]bool)
	keyRows, err := db.QueryContext(ctx, `
SELECT k.column_name
FROM information_schema.table_constraints t
JOIN information_schema.key_column_usage k
  ON k.constraint_name = t.constraint_name AND k.table_schema = t.table_schema AND k.table_name = t.table_name
WHERE t.constraint_type = 'PRIMARY KEY' AND t.table_schema = $1 AND t.table_name = $2`, schema, table)
	if err != nil {
		return nil, fmt.Errorf("read primary key: %w", err)
	}
	defer keyRows.Close()
	for keyRows.Next() {
		var name string
		if err := keyRows.Scan(&name); err != nil {
			return nil, err
		}
		keys[name] = true
	}
	if err := keyRows.Err(); err != nil {
		return nil, err
	}

	rows, err := db.QueryContext(ctx, `
SELECT column_name, data_type, is_nullable, column_default, ordinal_position
FROM information_schema.columns
WHERE table_schema = $1 AND table_name = $2
ORDER BY ordinal_position`, schema, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	st := newStructure(database, schema, table)
	for rows.Next() {
		var (
			c        types.ColumnInfo
			nullable string
			dflt     sql.NullString
		)
		if err := rows.Scan(&c.Name, &c.DataType, &nullable, &dflt, &c.OrdinalPosition); err != nil {
			return nil, err
		}
		c.Nullable = nullable == "YES"
		c.PrimaryKey = keys[c.Name]
		if dflt.Valid {
			c.DefaultValue = &dflt.String
		}
		st.Columns = append(st.Columns, c)
	}
	return st, rows.Err()
}

func questTables(ctx context.Context, db *sql.DB) ([]types.TableInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT table_name FROM tables() ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]types.TableInfo, 0)
	for rows.Next() {
		t := types.TableInfo{TableType: "TABLE"}
		if err := rows.Scan(&t.Name); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func questStructure(ctx context.Context, db *sql.DB, database, table string) (*types.TableStructure, error) {
	rows, err := db.QueryContext(ctx, `SELECT "column", "type" FROM table_columns('`+strings.ReplaceAll(table, "'", "''")+`')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	st := newStructure(database, "", table)
	for rows.Next() {
		c := types.ColumnInfo{Nullable: true, OrdinalPosition: len(st.Columns) + 1}
		if err := rows.Scan(&c.Name, &c.DataType); err != nil {
			return nil, err
		}
		st.Columns = append(st.Columns, c)
	}
	return st, rows.Err()
}

func newStructure(database, schema, table string) *types.TableStructure {
	return &types.TableStructure{
		Database:    database,
		Schema:      schema,
		Table:       table,
		Columns:     []types.ColumnInfo{},
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}
}
