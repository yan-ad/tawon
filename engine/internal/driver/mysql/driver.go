package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	mysqldrv "github.com/go-sql-driver/mysql"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/manifest"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for MySQL, MariaDB and the engines that speak its wire protocol.
type Driver struct {
	kind types.EngineKind
}

func New() *Driver { return NewForKind(types.EngineMySQL) }

// NewForKind returns the driver for a wire-compatible engine: TiDB, StarRocks or Dolt.
func NewForKind(kind types.EngineKind) *Driver { return &Driver{kind: kind} }

func (d *Driver) Kind() types.EngineKind { return d.kind }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	spec, _ := manifest.Lookup(d.kind)
	if port == 0 {
		port = spec.DefaultPort
	}
	mc := mysqldrv.NewConfig()
	mc.User = cfg.Username
	mc.Passwd = cfg.Password
	mc.Net = "tcp"
	mc.Addr = net.JoinHostPort(host, fmt.Sprintf("%d", port))
	mc.DBName = cfg.Database
	mc.ParseTime = true
	mc.Timeout = 8 * time.Second
	mc.ReadTimeout = 60 * time.Second
	mc.WriteTimeout = 60 * time.Second
	mc.MultiStatements = false
	// StarRocks and Doris only prepare some statements, so send arguments inline.
	mc.InterpolateParams = d.kind == types.EngineStarRocks
	if cfg.TLS != nil && cfg.TLS.Enabled {
		if cfg.TLS.SkipVerify {
			mc.TLSConfig = "skip-verify"
		} else {
			mc.TLSConfig = "true"
		}
	}

	db, err := sql.Open("mysql", mc.FormatDSN())
	if err != nil {
		return nil, fmt.Errorf("open mysql: %w", err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping mysql: %w", err)
	}
	label := "MySQL"
	if d.kind != types.EngineMySQL {
		label = spec.Label
	}
	return &session{db: db, kind: d.kind, label: label, defaultDB: cfg.Database}, nil
}

type session struct {
	db        *sql.DB
	kind      types.EngineKind
	label     string
	defaultDB string
}

func (s *session) Ping(ctx context.Context) (string, error) {
	var version string
	if err := s.db.QueryRowContext(ctx, `SELECT VERSION()`).Scan(&version); err != nil {
		return "", err
	}
	return s.label + " " + version, nil
}

func (s *session) Close() error { return s.db.Close() }

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT SCHEMA_NAME, DEFAULT_CHARACTER_SET_NAME
FROM information_schema.SCHEMATA
ORDER BY SCHEMA_NAME ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.DatabaseInfo, 0)
	for rows.Next() {
		var d types.DatabaseInfo
		if err := rows.Scan(&d.Name, &d.Charset); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *session) ListSchemas(_ context.Context, _ string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, database, _ string) ([]types.TableInfo, error) {
	if database == "" {
		database = s.defaultDB
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT TABLE_NAME,
       CASE TABLE_TYPE WHEN 'BASE TABLE' THEN 'TABLE' ELSE TABLE_TYPE END,
       TABLE_ROWS,
       COALESCE(TABLE_COMMENT, '')
FROM information_schema.TABLES
WHERE TABLE_SCHEMA = ?
ORDER BY TABLE_TYPE ASC, TABLE_NAME ASC`, database)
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
		if err := rows.Scan(&t.Name, &t.TableType, &est, &t.Comment); err != nil {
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

func (s *session) GetTableStructure(ctx context.Context, database, _, table string) (*types.TableStructure, error) {
	if database == "" {
		database = s.defaultDB
	}
	colRows, err := s.db.QueryContext(ctx, `
SELECT COLUMN_NAME, COLUMN_TYPE, IS_NULLABLE, COLUMN_KEY, EXTRA, COLUMN_DEFAULT, COALESCE(COLUMN_COMMENT, ''), ORDINAL_POSITION
FROM information_schema.COLUMNS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY ORDINAL_POSITION ASC`, database, table)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	cols := make([]types.ColumnInfo, 0)
	for colRows.Next() {
		var (
			c                      types.ColumnInfo
			nullableStr, key, xtra string
			dflt                   sql.NullString
		)
		if err := colRows.Scan(&c.Name, &c.DataType, &nullableStr, &key, &xtra, &dflt, &c.Comment, &c.OrdinalPosition); err != nil {
			return nil, err
		}
		c.Nullable = strings.EqualFold(nullableStr, "YES")
		c.PrimaryKey = key == "PRI"
		c.AutoIncrement = strings.Contains(strings.ToLower(xtra), "auto_increment")
		if dflt.Valid {
			v := dflt.String
			c.DefaultValue = &v
		}
		cols = append(cols, c)
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	idxMap := make(map[string]*types.IndexInfo)
	idxOrder := make([]string, 0)
	if idxRows, err := s.db.QueryContext(ctx, `
SELECT INDEX_NAME, NON_UNIQUE, COLUMN_NAME, INDEX_TYPE
FROM information_schema.STATISTICS
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ?
ORDER BY INDEX_NAME ASC, SEQ_IN_INDEX ASC`, database, table); err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var (
				name, colName, idxType string
				nonUnique              int
			)
			if err := idxRows.Scan(&name, &nonUnique, &colName, &idxType); err != nil {
				continue
			}
			idx, ok := idxMap[name]
			if !ok {
				idx = &types.IndexInfo{
					Name:    name,
					Unique:  nonUnique == 0,
					Primary: name == "PRIMARY",
					Type:    idxType,
				}
				idxMap[name] = idx
				idxOrder = append(idxOrder, name)
			}
			idx.Columns = append(idx.Columns, colName)
		}
	}
	indexes := make([]types.IndexInfo, 0, len(idxOrder))
	for _, name := range idxOrder {
		indexes = append(indexes, *idxMap[name])
	}

	fkMap := make(map[string]*types.ForeignKeyInfo)
	fkOrder := make([]string, 0)
	if fkRows, err := s.db.QueryContext(ctx, `
SELECT CONSTRAINT_NAME, COLUMN_NAME, REFERENCED_TABLE_SCHEMA, REFERENCED_TABLE_NAME, REFERENCED_COLUMN_NAME
FROM information_schema.KEY_COLUMN_USAGE
WHERE TABLE_SCHEMA = ? AND TABLE_NAME = ? AND REFERENCED_TABLE_NAME IS NOT NULL
ORDER BY CONSTRAINT_NAME ASC, ORDINAL_POSITION ASC`, database, table); err == nil {
		defer fkRows.Close()
		for fkRows.Next() {
			var name, colName, refSchema, refTable, refCol string
			if err := fkRows.Scan(&name, &colName, &refSchema, &refTable, &refCol); err != nil {
				continue
			}
			fk, ok := fkMap[name]
			if !ok {
				fk = &types.ForeignKeyInfo{
					Name:             name,
					ReferencedSchema: refSchema,
					ReferencedTable:  refTable,
				}
				fkMap[name] = fk
				fkOrder = append(fkOrder, name)
			}
			fk.Columns = append(fk.Columns, colName)
			fk.ReferencedCols = append(fk.ReferencedCols, refCol)
		}
	}
	fks := make([]types.ForeignKeyInfo, 0, len(fkOrder))
	for _, name := range fkOrder {
		fks = append(fks, *fkMap[name])
	}

	var ddl string
	if database != "" {
		var tblName, createSQL string
		q := fmt.Sprintf("SHOW CREATE TABLE `%s`.`%s`", strings.ReplaceAll(database, "`", "``"), strings.ReplaceAll(table, "`", "``"))
		if err := s.db.QueryRowContext(ctx, q).Scan(&tblName, &createSQL); err == nil {
			ddl = createSQL
		}
	}

	return &types.TableStructure{
		Database:    database,
		Table:       table,
		Columns:     cols,
		Indexes:     indexes,
		ForeignKeys: fks,
		DDL:         ddl,
	}, nil
}

func (s *session) Query(ctx context.Context, database, _, queryText string, limit int) (*types.QueryResult, error) {
	if database == "" {
		return driver.ExecSQLOrQuery(ctx, s.db, queryText, limit)
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("USE `%s`", strings.ReplaceAll(database, "`", "``"))); err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, queryText)
	if err != nil {
		return nil, err
	}
	return driver.ScanSQLRows(ctx, rows, limit)
}

func (s *session) ExecBatch(ctx context.Context, database, _ string, statements []string) (int64, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	if database != "" {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("USE `%s`", strings.ReplaceAll(database, "`", "``"))); err != nil {
			return 0, err
		}
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, stmt := range statements {
		res, err := tx.ExecContext(ctx, stmt)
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

func (s *session) BeginTx(ctx context.Context, database, _ string) (driver.TxHandle, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	if database != "" {
		if _, err := conn.ExecContext(ctx, fmt.Sprintf("USE `%s`", strings.ReplaceAll(database, "`", "``"))); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return &driver.SQLTxHandle{Tx: tx, Conn: conn}, nil
}

func (s *session) ListObjects(ctx context.Context, database, _ string) ([]types.DatabaseObject, error) {
	if database == "" {
		database = s.defaultDB
	}
	out := make([]types.DatabaseObject, 0)

	if vRows, err := s.db.QueryContext(ctx, `
SELECT TABLE_NAME, COALESCE(VIEW_DEFINITION, '')
FROM information_schema.VIEWS WHERE TABLE_SCHEMA = ? ORDER BY TABLE_NAME ASC`, database); err == nil {
		defer vRows.Close()
		for vRows.Next() {
			var o types.DatabaseObject
			o.ObjectType = "VIEW"
			if err := vRows.Scan(&o.Name, &o.Definition); err == nil {
				out = append(out, o)
			}
		}
	}

	if rRows, err := s.db.QueryContext(ctx, `
SELECT ROUTINE_NAME, ROUTINE_TYPE, COALESCE(ROUTINE_DEFINITION, '')
FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA = ? ORDER BY ROUTINE_NAME ASC`, database); err == nil {
		defer rRows.Close()
		for rRows.Next() {
			var o types.DatabaseObject
			if err := rRows.Scan(&o.Name, &o.ObjectType, &o.Definition); err == nil {
				out = append(out, o)
			}
		}
	}

	if tRows, err := s.db.QueryContext(ctx, `
SELECT TRIGGER_NAME, EVENT_OBJECT_TABLE, COALESCE(ACTION_STATEMENT, '')
FROM information_schema.TRIGGERS WHERE TRIGGER_SCHEMA = ? ORDER BY TRIGGER_NAME ASC`, database); err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var o types.DatabaseObject
			o.ObjectType = "TRIGGER"
			if err := tRows.Scan(&o.Name, &o.TableName, &o.Definition); err == nil {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	if sRows, err := s.db.QueryContext(ctx, `
SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected', 'Threads_running', 'Uptime', 'Questions', 'Slow_queries')`); err == nil {
		defer sRows.Close()
		for sRows.Next() {
			var k, v string
			if err := sRows.Scan(&k, &v); err == nil {
				metrics[k] = v
			}
		}
	}

	rows, err := s.db.QueryContext(ctx, `SHOW FULL PROCESSLIST`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols, _ := rows.Columns()
	procs := make([]types.ProcessInfo, 0)
	for rows.Next() {
		raw := make([]sql.NullString, len(cols))
		ptrs := make([]any, len(cols))
		for i := range raw {
			ptrs[i] = &raw[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			continue
		}
		colMap := make(map[string]string, len(cols))
		for i, c := range cols {
			colMap[strings.ToLower(c)] = raw[i].String
		}
		sec, _ := strconv.ParseInt(colMap["time"], 10, 64)
		state := colMap["state"]
		if state == "" {
			state = colMap["command"]
		}
		procs = append(procs, types.ProcessInfo{
			ID:         colMap["id"],
			User:       colMap["user"],
			Host:       colMap["host"],
			Database:   colMap["db"],
			State:      state,
			DurationMs: sec * 1000,
			Query:      colMap["info"],
		})
	}

	return &types.ServerMonitorSnapshot{
		Engine:        s.kind,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(ctx context.Context, processID string) error {
	id, err := strconv.ParseInt(strings.TrimSpace(processID), 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("invalid mysql process id %q", processID)
	}
	_, err = s.db.ExecContext(ctx, fmt.Sprintf("KILL %d", id))
	return err
}
