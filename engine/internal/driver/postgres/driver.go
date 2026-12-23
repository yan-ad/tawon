package postgres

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

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/manifest"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for PostgreSQL and the engines that speak its wire protocol, using jackc/pgx/v5.
type Driver struct {
	kind types.EngineKind
}

func New() *Driver { return NewForKind(types.EnginePostgres) }

// NewForKind returns the driver for a wire-compatible engine: CockroachDB, Redshift or QuestDB.
func NewForKind(kind types.EngineKind) *Driver { return &Driver{kind: kind} }

func (d *Driver) Kind() types.EngineKind { return d.kind }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	spec, _ := manifest.Lookup(d.kind)
	defaultDB := cfg.Database
	if defaultDB == "" {
		defaultDB = spec.DefaultDB
	}
	if defaultDB == "" {
		defaultDB = "postgres"
	}
	if cfg.Port == 0 {
		cfg.Port = spec.DefaultPort
	}
	s := &session{
		kind:      d.kind,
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
	kind      types.EngineKind
	cfg       types.ConnectionConfig
	defaultDB string

	mu    sync.Mutex
	pools map[string]*sql.DB
}

func (s *session) buildDSN(database string) string {
	if s.cfg.URI != "" {
		u, err := url.Parse(s.cfg.URI)
		if err == nil && database != "" {
			u.Path = "/" + database
			return u.String()
		}
		return s.cfg.URI
	}

	host := s.cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := s.cfg.Port
	if port == 0 {
		port = 5432
	}
	u := &url.URL{
		Scheme: "postgres",
		Host:   net.JoinHostPort(host, fmt.Sprintf("%d", port)),
		Path:   "/" + database,
	}
	if s.cfg.Username != "" {
		if s.cfg.Password != "" {
			u.User = url.UserPassword(s.cfg.Username, s.cfg.Password)
		} else {
			u.User = url.User(s.cfg.Username)
		}
	}
	q := u.Query()
	sslMode := "prefer"
	if s.cfg.TLS != nil && s.cfg.TLS.Enabled {
		if s.cfg.TLS.Mode != "" {
			sslMode = s.cfg.TLS.Mode
		} else {
			sslMode = "require"
		}
		if s.cfg.TLS.CACertPath != "" {
			q.Set("sslrootcert", s.cfg.TLS.CACertPath)
		}
		if s.cfg.TLS.ClientCertPath != "" {
			q.Set("sslcert", s.cfg.TLS.ClientCertPath)
		}
		if s.cfg.TLS.ClientKeyPath != "" {
			q.Set("sslkey", s.cfg.TLS.ClientKeyPath)
		}
	}
	q.Set("sslmode", sslMode)
	q.Set("connect_timeout", "8")
	for k, v := range s.cfg.Options {
		q.Set(k, v)
	}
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

	db, err := sql.Open("pgx", s.buildDSN(database))
	if err != nil {
		return nil, fmt.Errorf("open postgres (%s): %w", database, err)
	}
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping postgres (%s): %w", database, err)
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
	if err := db.QueryRowContext(ctx, `SELECT version()`).Scan(&version); err != nil {
		return "", err
	}
	if idx := strings.Index(version, " on "); idx > 0 {
		version = version[:idx]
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
	if s.kind != types.EnginePostgres {
		return s.compatDatabases(ctx)
	}
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
SELECT d.datname, pg_database_size(d.datname), pg_encoding_to_char(d.encoding), COALESCE(shobj_description(d.oid, 'pg_database'), '')
FROM pg_database d
WHERE d.datistemplate = false
ORDER BY d.datname ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.DatabaseInfo, 0)
	for rows.Next() {
		var (
			info types.DatabaseInfo
			size sql.NullInt64
		)
		if err := rows.Scan(&info.Name, &size, &info.Charset, &info.Comment); err != nil {
			return nil, err
		}
		if size.Valid {
			v := size.Int64
			info.SizeBytes = &v
		}
		out = append(out, info)
	}
	return out, rows.Err()
}

func (s *session) ListSchemas(ctx context.Context, database string) ([]types.SchemaInfo, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
SELECT nspname, COALESCE(obj_description(oid, 'pg_namespace'), '')
FROM pg_namespace
WHERE nspname NOT LIKE 'pg_toast%' AND nspname NOT LIKE 'pg_temp%'
ORDER BY CASE WHEN nspname = 'public' THEN 0 ELSE 1 END, nspname ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.SchemaInfo, 0)
	for rows.Next() {
		var sc types.SchemaInfo
		if err := rows.Scan(&sc.Name, &sc.Comment); err != nil {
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
	if s.kind == types.EngineQuestDB {
		return questTables(ctx, db)
	}
	if schema == "" {
		schema = "public"
	}
	rows, err := db.QueryContext(ctx, `
SELECT c.relname,
       n.nspname,
       CASE c.relkind
           WHEN 'r' THEN 'TABLE'
           WHEN 'p' THEN 'TABLE'
           WHEN 'v' THEN 'VIEW'
           WHEN 'm' THEN 'MATERIALIZED VIEW'
           WHEN 'f' THEN 'FOREIGN TABLE'
           ELSE 'TABLE'
       END AS table_type,
       CASE WHEN c.reltuples >= 0 THEN c.reltuples::bigint ELSE NULL END AS est_rows,
       COALESCE(obj_description(c.oid, 'pg_class'), '')
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND c.relkind IN ('r', 'p', 'v', 'm', 'f')
ORDER BY table_type ASC, c.relname ASC`, schema)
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
		if err := rows.Scan(&t.Name, &t.Schema, &t.TableType, &est, &t.Comment); err != nil {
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
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	if s.kind == types.EngineQuestDB {
		return questStructure(ctx, db, database, table)
	}
	if schema == "" {
		schema = "public"
	}
	if s.kind == types.EngineRedshift {
		return redshiftStructure(ctx, db, database, schema, table)
	}

	colRows, err := db.QueryContext(ctx, `
SELECT a.attname,
       pg_catalog.format_type(a.atttypid, a.atttypmod),
       NOT a.attnotnull AS nullable,
       COALESCE(i.indisprimary, false) AS is_pk,
       pg_get_expr(ad.adbin, ad.adrelid) AS default_val,
       COALESCE(col_description(c.oid, a.attnum), ''),
       a.attnum
FROM pg_attribute a
JOIN pg_class c ON c.oid = a.attrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
LEFT JOIN pg_index i ON i.indrelid = c.oid AND i.indisprimary AND a.attnum = ANY(i.indkey)
WHERE n.nspname = $1 AND c.relname = $2 AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attnum ASC`, schema, table)
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	cols := make([]types.ColumnInfo, 0)
	for colRows.Next() {
		var (
			c    types.ColumnInfo
			dflt sql.NullString
		)
		if err := colRows.Scan(&c.Name, &c.DataType, &c.Nullable, &c.PrimaryKey, &dflt, &c.Comment, &c.OrdinalPosition); err != nil {
			return nil, err
		}
		if dflt.Valid {
			v := dflt.String
			c.DefaultValue = &v
			if strings.Contains(strings.ToLower(v), "nextval(") {
				c.AutoIncrement = true
			}
		}
		cols = append(cols, c)
	}
	if err := colRows.Err(); err != nil {
		return nil, err
	}

	indexes := make([]types.IndexInfo, 0)
	if idxRows, err := db.QueryContext(ctx, `
SELECT ic.relname, i.indisunique, i.indisprimary, am.amname,
       ARRAY(
           SELECT a.attname
           FROM unnest(i.indkey) WITH ORDINALITY AS k(attnum, ord)
           JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.attnum
           ORDER BY k.ord
       )
FROM pg_index i
JOIN pg_class c ON c.oid = i.indrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_class ic ON ic.oid = i.indexrelid
JOIN pg_am am ON am.oid = ic.relam
WHERE n.nspname = $1 AND c.relname = $2
ORDER BY i.indisprimary DESC, ic.relname ASC`, schema, table); err == nil {
		defer idxRows.Close()
		for idxRows.Next() {
			var (
				idx      types.IndexInfo
				colArray string
			)
			if err := idxRows.Scan(&idx.Name, &idx.Unique, &idx.Primary, &idx.Type, &colArray); err == nil {
				idx.Columns = parsePGTextArray(colArray)
				indexes = append(indexes, idx)
			}
		}
	}

	fks := make([]types.ForeignKeyInfo, 0)
	if fkRows, err := db.QueryContext(ctx, `
SELECT con.conname,
       rn.nspname,
       rc.relname,
       ARRAY(SELECT a.attname FROM unnest(con.conkey) WITH ORDINALITY k(num, ord) JOIN pg_attribute a ON a.attrelid = c.oid AND a.attnum = k.num ORDER BY k.ord),
       ARRAY(SELECT a.attname FROM unnest(con.confkey) WITH ORDINALITY k(num, ord) JOIN pg_attribute a ON a.attrelid = rc.oid AND a.attnum = k.num ORDER BY k.ord)
FROM pg_constraint con
JOIN pg_class c ON c.oid = con.conrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_class rc ON rc.oid = con.confrelid
JOIN pg_namespace rn ON rn.oid = rc.relnamespace
WHERE con.contype = 'f' AND n.nspname = $1 AND c.relname = $2
ORDER BY con.conname ASC`, schema, table); err == nil {
		defer fkRows.Close()
		for fkRows.Next() {
			var (
				fk           types.ForeignKeyInfo
				srcArr, rArr string
			)
			if err := fkRows.Scan(&fk.Name, &fk.ReferencedSchema, &fk.ReferencedTable, &srcArr, &rArr); err == nil {
				fk.Columns = parsePGTextArray(srcArr)
				fk.ReferencedCols = parsePGTextArray(rArr)
				fks = append(fks, fk)
			}
		}
	}

	return &types.TableStructure{
		Database:    database,
		Schema:      schema,
		Table:       table,
		Columns:     cols,
		Indexes:     indexes,
		ForeignKeys: fks,
	}, nil
}

func parsePGTextArray(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "{")
	s = strings.TrimSuffix(s, "}")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	for i := range parts {
		parts[i] = strings.Trim(parts[i], `"`)
	}
	return parts
}

func (s *session) Query(ctx context.Context, database, schema, queryText string, limit int) (*types.QueryResult, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		return driver.ExecSQLOrQuery(ctx, db, queryText, limit)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	escapedSchema := strings.ReplaceAll(schema, `"`, `""`)
	if _, err := conn.ExecContext(ctx, fmt.Sprintf(`SET search_path TO "%s", public`, escapedSchema)); err != nil {
		return nil, err
	}
	rows, err := conn.QueryContext(ctx, queryText)
	if err != nil {
		return nil, err
	}
	return driver.ScanSQLRows(ctx, rows, limit)
}

func (s *session) ExecBatch(ctx context.Context, database, schema string, statements []string) (int64, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	if schema != "" {
		escapedSchema := strings.ReplaceAll(schema, `"`, `""`)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL search_path TO "%s", public`, escapedSchema)); err != nil {
			_ = tx.Rollback()
			return 0, err
		}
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

func (s *session) BeginTx(ctx context.Context, database, schema string) (driver.TxHandle, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if schema != "" {
		escapedSchema := strings.ReplaceAll(schema, `"`, `""`)
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`SET LOCAL search_path TO "%s", public`, escapedSchema)); err != nil {
			_ = tx.Rollback()
			return nil, err
		}
	}
	return &driver.SQLTxHandle{Tx: tx}, nil
}

func (s *session) ListObjects(ctx context.Context, database, schema string) ([]types.DatabaseObject, error) {
	db, err := s.poolFor(ctx, database)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		schema = "public"
	}
	out := make([]types.DatabaseObject, 0)

	if vRows, err := db.QueryContext(ctx, `
SELECT viewname, schemaname, COALESCE(definition, '')
FROM pg_views WHERE schemaname = $1 ORDER BY viewname ASC`, schema); err == nil {
		defer vRows.Close()
		for vRows.Next() {
			var o types.DatabaseObject
			o.ObjectType = "VIEW"
			if err := vRows.Scan(&o.Name, &o.Schema, &o.Definition); err == nil {
				out = append(out, o)
			}
		}
	}

	if fRows, err := db.QueryContext(ctx, `
SELECT p.proname, n.nspname, COALESCE(pg_get_functiondef(p.oid), '')
FROM pg_proc p
JOIN pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = $1 AND p.prokind IN ('f', 'p')
ORDER BY p.proname ASC LIMIT 200`, schema); err == nil {
		defer fRows.Close()
		for fRows.Next() {
			var o types.DatabaseObject
			o.ObjectType = "FUNCTION"
			if err := fRows.Scan(&o.Name, &o.Schema, &o.Definition); err == nil {
				out = append(out, o)
			}
		}
	}

	if tRows, err := db.QueryContext(ctx, `
SELECT t.tgname, n.nspname, c.relname, COALESCE(pg_get_triggerdef(t.oid), '')
FROM pg_trigger t
JOIN pg_class c ON c.oid = t.tgrelid
JOIN pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = $1 AND NOT t.tgisinternal
ORDER BY t.tgname ASC LIMIT 200`, schema); err == nil {
		defer tRows.Close()
		for tRows.Next() {
			var o types.DatabaseObject
			o.ObjectType = "TRIGGER"
			if err := tRows.Scan(&o.Name, &o.Schema, &o.TableName, &o.Definition); err == nil {
				out = append(out, o)
			}
		}
	}
	return out, nil
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return nil, err
	}
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	var activeConns, totalConns int64
	_ = db.QueryRowContext(ctx, `
SELECT COUNT(*) FILTER (WHERE state = 'active'), COUNT(*)
FROM pg_stat_activity`).Scan(&activeConns, &totalConns)
	metrics["Active Queries"] = fmt.Sprintf("%d", activeConns)
	metrics["Total Connections"] = fmt.Sprintf("%d", totalConns)

	var maxConns string
	if err := db.QueryRowContext(ctx, `SHOW max_connections`).Scan(&maxConns); err == nil {
		metrics["Max Connections"] = maxConns
	}
	var dbSize string
	if err := db.QueryRowContext(ctx, `SELECT pg_size_pretty(pg_database_size(current_database()))`).Scan(&dbSize); err == nil {
		metrics["Database Size"] = dbSize
	}

	rows, err := db.QueryContext(ctx, `
SELECT pid::text,
       COALESCE(usename, ''),
       COALESCE(client_addr::text, 'local'),
       COALESCE(datname, ''),
       COALESCE(state, ''),
       COALESCE(EXTRACT(EPOCH FROM (now() - query_start)) * 1000, 0)::bigint,
       COALESCE(LEFT(query, 500), '')
FROM pg_stat_activity
WHERE pid <> pg_backend_pid()
ORDER BY query_start DESC NULLS LAST
LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	procs := make([]types.ProcessInfo, 0)
	for rows.Next() {
		var p types.ProcessInfo
		if err := rows.Scan(&p.ID, &p.User, &p.Host, &p.Database, &p.State, &p.DurationMs, &p.Query); err == nil {
			if p.DurationMs < 0 {
				p.DurationMs = 0
			}
			procs = append(procs, p)
		}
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
	pid, err := strconv.Atoi(strings.TrimSpace(processID))
	if err != nil || pid <= 0 {
		return fmt.Errorf("invalid postgres backend pid %q", processID)
	}
	db, err := s.poolFor(ctx, s.defaultDB)
	if err != nil {
		return err
	}
	var terminated bool
	if err := db.QueryRowContext(ctx, `SELECT pg_terminate_backend($1)`, pid).Scan(&terminated); err != nil {
		return err
	}
	if !terminated {
		return fmt.Errorf("could not terminate backend pid %d", pid)
	}
	return nil
}
