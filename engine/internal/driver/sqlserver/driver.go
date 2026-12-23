package sqlserver

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "github.com/microsoft/go-mssqldb"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for Microsoft SQL Server using microsoft/go-mssqldb.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineSQLServer }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	defaultDB := cfg.Database
	if defaultDB == "" {
		defaultDB = "master"
	}
	s := &session{
		cfg:       cfg,
		defaultDB: defaultDB,
		pools:     make(map[string]*sql.DB),
	}
	if _, err := s.poolFor(ctx, defaultDB); err != nil {
		return nil, err
	}
	return s, nil
}

type session struct {
	cfg       types.ConnectionConfig
	defaultDB string

	mu    sync.Mutex
	pools map[string]*sql.DB
}

func (s *session) buildDSN(database string) string {
	host := s.cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := s.cfg.Port
	if port == 0 {
		port = 1433
	}
	u := &url.URL{
		Scheme: "sqlserver",
		Host:   net.JoinHostPort(host, fmt.Sprintf("%d", port)),
	}
	if s.cfg.Username != "" {
		u.User = url.UserPassword(s.cfg.Username, s.cfg.Password)
	}
	q := u.Query()
	if database != "" {
		q.Set("database", database)
	}
	if s.cfg.TLS != nil && s.cfg.TLS.Enabled {
		q.Set("encrypt", "true")
		if s.cfg.TLS.SkipVerify {
			q.Set("TrustServerCertificate", "true")
		}
	} else {
		q.Set("encrypt", "disable")
	}
	q.Set("connection timeout", "8")
	u.RawQuery = q.Encode()
	return u.String()
}

func (s *session) poolFor(ctx context.Context, database string) (*sql.DB, error) {
	if database == "" {
		database = s.defaultDB
	}
	s.mu.Lock()
	if db, ok := s.pools[database]; ok {
		s.mu.Unlock()
		return db, nil
	}
	s.mu.Unlock()

	db, err := sql.Open("sqlserver", s.buildDSN(database))
	if err != nil {
		return nil, fmt.Errorf("open sqlserver (%s): %w", database, err)
	}
	db.SetMaxOpenConns(8)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlserver (%s): %w", database, err)
	}

	s.mu.Lock()
	if existing, ok := s.pools[database]; ok {
		s.mu.Unlock()
		_ = db.Close()
		return existing, nil
	}
	s.pools[database] = db
	s.mu.Unlock()
	return db, nil
}

func (s *session) Ping(ctx context.Context) (string, error) {
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return "", err
	}
	var version string
	if err := db.QueryRowContext(ctx, `SELECT @@VERSION`).Scan(&version); err != nil {
		return "", err
	}
	if idx := strings.IndexByte(version, '\n'); idx > 0 {
		version = strings.TrimSpace(version[:idx])
	}
	return version, nil
}

func (s *session) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var firstErr error
	for k, db := range s.pools {
		if err := db.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(s.pools, k)
	}
	return firstErr
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sys.databases ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.DatabaseInfo, 0)
	for rows.Next() {
		var d types.DatabaseInfo
		if err := rows.Scan(&d.Name); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *session) ListSchemas(ctx context.Context, database string) ([]types.SchemaInfo, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT name FROM sys.schemas ORDER BY CASE WHEN name = 'dbo' THEN 0 ELSE 1 END, name ASC`)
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

func (s *session) ListTables(ctx context.Context, database, schema string) ([]types.TableInfo, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		schema = "dbo"
	}
	rows, err := db.QueryContext(ctx, `
SELECT TABLE_NAME, TABLE_SCHEMA,
       CASE TABLE_TYPE WHEN 'BASE TABLE' THEN 'TABLE' ELSE TABLE_TYPE END
FROM INFORMATION_SCHEMA.TABLES
WHERE TABLE_SCHEMA = @p1
ORDER BY TABLE_TYPE ASC, TABLE_NAME ASC`, schema)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.TableInfo, 0)
	for rows.Next() {
		var t types.TableInfo
		if err := rows.Scan(&t.Name, &t.Schema, &t.TableType); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *session) GetTableStructure(ctx context.Context, database, schema, table string) (*types.TableStructure, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		schema = "dbo"
	}

	colRows, err := db.QueryContext(ctx, `
SELECT c.COLUMN_NAME, c.DATA_TYPE, c.IS_NULLABLE, c.COLUMN_DEFAULT, c.ORDINAL_POSITION,
       CASE WHEN kcu.COLUMN_NAME IS NOT NULL THEN 1 ELSE 0 END AS is_pk
FROM INFORMATION_SCHEMA.COLUMNS c
LEFT JOIN INFORMATION_SCHEMA.TABLE_CONSTRAINTS tc
    ON tc.TABLE_SCHEMA = c.TABLE_SCHEMA AND tc.TABLE_NAME = c.TABLE_NAME AND tc.CONSTRAINT_TYPE = 'PRIMARY KEY'
LEFT JOIN INFORMATION_SCHEMA.KEY_COLUMN_USAGE kcu
    ON kcu.CONSTRAINT_NAME = tc.CONSTRAINT_NAME AND kcu.TABLE_SCHEMA = c.TABLE_SCHEMA AND kcu.TABLE_NAME = c.TABLE_NAME AND kcu.COLUMN_NAME = c.COLUMN_NAME
WHERE c.TABLE_SCHEMA = @p1 AND c.TABLE_NAME = @p2
ORDER BY c.ORDINAL_POSITION ASC`, schema, table)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	cols := make([]types.ColumnInfo, 0)
	for colRows.Next() {
		var (
			c           types.ColumnInfo
			nullableStr string
			dflt        sql.NullString
			isPK        int
		)
		if err := colRows.Scan(&c.Name, &c.DataType, &nullableStr, &dflt, &c.OrdinalPosition, &isPK); err != nil {
			return nil, err
		}
		c.Nullable = strings.EqualFold(nullableStr, "YES")
		c.PrimaryKey = isPK == 1
		if dflt.Valid {
			v := dflt.String
			c.DefaultValue = &v
		}
		cols = append(cols, c)
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	return &types.TableStructure{
		Database:    database,
		Schema:      schema,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

func (s *session) Query(ctx context.Context, database, _, queryText string, limit int) (*types.QueryResult, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	return driver.ExecSQLOrQuery(ctx, db, queryText, limit)
}

func (s *session) ExecBatch(ctx context.Context, database, _ string, statements []string) (int64, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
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
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &driver.SQLTxHandle{Tx: tx}, nil
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return nil, err
	}
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	var totalSess, activeReq int64
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.dm_exec_sessions WHERE is_user_process = 1`).Scan(&totalSess)
	_ = db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.dm_exec_requests WHERE session_id > 50`).Scan(&activeReq)
	metrics["User Sessions"] = fmt.Sprintf("%d", totalSess)
	metrics["Active Requests"] = fmt.Sprintf("%d", activeReq)

	rows, err := db.QueryContext(ctx, `
SELECT CAST(s.session_id AS VARCHAR(20)),
       COALESCE(s.login_name, ''),
       COALESCE(s.host_name, ''),
       COALESCE(DB_NAME(s.database_id), ''),
       COALESCE(r.status, s.status, ''),
       COALESCE(r.total_elapsed_time, 0),
       COALESCE(LEFT(t.text, 500), '')
FROM sys.dm_exec_sessions s
LEFT JOIN sys.dm_exec_requests r ON s.session_id = r.session_id
OUTER APPLY sys.dm_exec_sql_text(r.sql_handle) t
WHERE s.is_user_process = 1
ORDER BY r.total_elapsed_time DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	procs := make([]types.ProcessInfo, 0)
	for rows.Next() {
		var p types.ProcessInfo
		if err := rows.Scan(&p.ID, &p.User, &p.Host, &p.Database, &p.State, &p.DurationMs, &p.Query); err == nil {
			procs = append(procs, p)
		}
	}

	return &types.ServerMonitorSnapshot{
		Engine:        types.EngineSQLServer,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(ctx context.Context, processID string) error {
	spid, err := strconv.Atoi(strings.TrimSpace(processID))
	if err != nil || spid <= 50 {
		return fmt.Errorf("invalid sqlserver user spid %q", processID)
	}
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, fmt.Sprintf("KILL %d", spid))
	return err
}
