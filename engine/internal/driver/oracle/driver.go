package oracle

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	go_ora "github.com/sijms/go-ora/v2"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for Oracle Database using pure-Go sijms/go-ora/v2 (zero OCI/CGO).
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineOracle }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 1521
	}
	serviceName := cfg.Database
	if serviceName == "" {
		serviceName = "XE"
	}

	urlOpts := map[string]string{
		"CONNECTION TIMEOUT": "8",
	}
	if cfg.TLS != nil && cfg.TLS.Enabled {
		urlOpts["SSL"] = "enable"
		if cfg.TLS.SkipVerify {
			urlOpts["SSL Verify"] = "false"
		}
	}
	for k, v := range cfg.Options {
		urlOpts[k] = v
	}

	dsn := cfg.URI
	if dsn == "" {
		dsn = go_ora.BuildUrl(host, port, serviceName, cfg.Username, cfg.Password, urlOpts)
	}

	db, err := sql.Open("oracle", dsn)
	if err != nil {
		return nil, fmt.Errorf("open oracle: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping oracle: %w", err)
	}
	return &session{db: db, defaultSchema: strings.ToUpper(cfg.Username)}, nil
}

type session struct {
	db            *sql.DB
	defaultSchema string
}

func (s *session) Ping(ctx context.Context) (string, error) {
	var banner string
	if err := s.db.QueryRowContext(ctx, `SELECT banner FROM v$version WHERE ROWNUM = 1`).Scan(&banner); err != nil {
		if err2 := s.db.PingContext(ctx); err2 != nil {
			return "", err2
		}
		return "Oracle", nil
	}
	return banner, nil
}

func (s *session) Close() error { return s.db.Close() }

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	var name string
	if err := s.db.QueryRowContext(ctx, `SELECT SYS_CONTEXT('USERENV', 'DB_NAME') FROM DUAL`).Scan(&name); err != nil {
		name = "ORCL"
	}
	return []types.DatabaseInfo{{Name: name}}, nil
}

func (s *session) ListSchemas(ctx context.Context, _ string) ([]types.SchemaInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT username FROM all_users ORDER BY username ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]types.SchemaInfo, 0)
	for rows.Next() {
		var sc types.SchemaInfo
		if err := rows.Scan(&sc.Name); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *session) ListTables(ctx context.Context, _, schema string) ([]types.TableInfo, error) {
	if schema == "" {
		schema = s.defaultSchema
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT table_name, owner, 'TABLE', num_rows FROM all_tables WHERE owner = :1
UNION ALL
SELECT view_name, owner, 'VIEW', NULL FROM all_views WHERE owner = :2
ORDER BY 3 ASC, 1 ASC`, strings.ToUpper(schema), strings.ToUpper(schema))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.TableInfo, 0)
	for rows.Next() {
		var (
			t   types.TableInfo
			est sql.NullInt64
		)
		if err := rows.Scan(&t.Name, &t.Schema, &t.TableType, &est); err != nil {
			return nil, err
		}
		if est.Valid {
			v := est.Int64
			t.EstimatedRows = &v
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *session) GetTableStructure(ctx context.Context, database, schema, table string) (*types.TableStructure, error) {
	if schema == "" {
		schema = s.defaultSchema
	}
	owner := strings.ToUpper(schema)
	tbl := strings.ToUpper(table)

	colRows, err := s.db.QueryContext(ctx, `
SELECT c.column_name,
       c.data_type || CASE WHEN c.data_length IS NOT NULL AND c.data_type LIKE '%CHAR%' THEN '(' || c.data_length || ')' ELSE '' END,
       c.nullable,
       c.column_id,
       CASE WHEN pk.column_name IS NOT NULL THEN 1 ELSE 0 END AS is_pk
FROM all_tab_columns c
LEFT JOIN (
    SELECT cols.column_name
    FROM all_constraints cons
    JOIN all_cons_columns cols ON cons.constraint_name = cols.constraint_name AND cons.owner = cols.owner
    WHERE cons.constraint_type = 'P' AND cons.owner = :1 AND cons.table_name = :2
) pk ON pk.column_name = c.column_name
WHERE c.owner = :3 AND c.table_name = :4
ORDER BY c.column_id ASC`, owner, tbl, owner, tbl)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	cols := make([]types.ColumnInfo, 0)
	for colRows.Next() {
		var (
			c           types.ColumnInfo
			nullableStr string
			isPK        int
		)
		if err := colRows.Scan(&c.Name, &c.DataType, &nullableStr, &c.OrdinalPosition, &isPK); err != nil {
			return nil, err
		}
		c.Nullable = strings.EqualFold(nullableStr, "Y")
		c.PrimaryKey = isPK == 1
		cols = append(cols, c)
	}
	return &types.TableStructure{
		Database:    database,
		Schema:      schema,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, colRows.Err()
}

func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	return driver.ExecSQLOrQuery(ctx, s.db, queryText, limit)
}

func (s *session) ExecBatch(ctx context.Context, _, _ string, statements []string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, stmt := range statements {
		res, err := tx.ExecContext(ctx, strings.TrimSuffix(strings.TrimSpace(stmt), ";"))
		if err != nil {
			_ = tx.Rollback()
			return 0, err
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return total, nil
}

func (s *session) BeginTx(ctx context.Context, _, _ string) (driver.TxHandle, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &driver.SQLTxHandle{Tx: tx}, nil
}
