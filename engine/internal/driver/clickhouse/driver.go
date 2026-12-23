package clickhouse

import (
	"context"
	"crypto/tls"
	"database/sql"
	"fmt"
	"net"
	"strings"
	"time"

	ch "github.com/ClickHouse/clickhouse-go/v2"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for ClickHouse using clickhouse-go/v2.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineClickHouse }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 9000
	}
	database := cfg.Database
	if database == "" {
		database = "default"
	}
	username := cfg.Username
	if username == "" {
		username = "default"
	}

	opts := &ch.Options{
		Addr: []string{net.JoinHostPort(host, fmt.Sprintf("%d", port))},
		Auth: ch.Auth{
			Database: database,
			Username: username,
			Password: cfg.Password,
		},
		DialTimeout: 8 * time.Second,
	}
	if cfg.TLS != nil && cfg.TLS.Enabled {
		opts.TLS = &tls.Config{InsecureSkipVerify: cfg.TLS.SkipVerify}
	}

	db := ch.OpenDB(opts)
	db.SetMaxOpenConns(8)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping clickhouse: %w", err)
	}
	return &session{db: db, defaultDB: database}, nil
}

type session struct {
	db        *sql.DB
	defaultDB string
}

func (s *session) Ping(ctx context.Context) (string, error) {
	var version string
	if err := s.db.QueryRowContext(ctx, `SELECT version()`).Scan(&version); err != nil {
		return "", err
	}
	return "ClickHouse " + version, nil
}

func (s *session) Close() error { return s.db.Close() }

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name, comment FROM system.databases ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.DatabaseInfo, 0)
	for rows.Next() {
		var d types.DatabaseInfo
		if err := rows.Scan(&d.Name, &d.Comment); err != nil {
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
SELECT name, engine, total_rows, comment
FROM system.tables
WHERE database = ?
ORDER BY name ASC`, database)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.TableInfo, 0)
	for rows.Next() {
		var (
			t      types.TableInfo
			engine string
			est    sql.NullInt64
		)
		if err := rows.Scan(&t.Name, &engine, &est, &t.Comment); err != nil {
			return nil, err
		}
		if strings.Contains(strings.ToUpper(engine), "VIEW") {
			t.TableType = "VIEW"
		} else {
			t.TableType = "TABLE"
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
	rows, err := s.db.QueryContext(ctx, `
SELECT name, type, default_expression, comment, is_in_primary_key, position
FROM system.columns
WHERE database = ? AND table = ?
ORDER BY position ASC`, database, table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cols := make([]types.ColumnInfo, 0)
	for rows.Next() {
		var (
			c    types.ColumnInfo
			dflt string
			inPK uint8
		)
		if err := rows.Scan(&c.Name, &c.DataType, &dflt, &c.Comment, &inPK, &c.OrdinalPosition); err != nil {
			return nil, err
		}
		c.Nullable = strings.HasPrefix(c.DataType, "Nullable(")
		c.PrimaryKey = inPK == 1
		if dflt != "" {
			v := dflt
			c.DefaultValue = &v
		}
		cols = append(cols, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var ddl string
	_ = s.db.QueryRowContext(ctx, fmt.Sprintf(`SHOW CREATE TABLE "%s"."%s"`, strings.ReplaceAll(database, `"`, `""`), strings.ReplaceAll(table, `"`, `""`))).Scan(&ddl)

	return &types.TableStructure{
		Database:    database,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
		DDL:         ddl,
	}, nil
}

func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	return driver.ExecSQLOrQuery(ctx, s.db, queryText, limit)
}

func (s *session) ExecBatch(ctx context.Context, _, _ string, statements []string) (int64, error) {
	var total int64
	for _, stmt := range statements {
		res, err := s.db.ExecContext(ctx, stmt)
		if err != nil {
			return total, err
		}
		if n, err := res.RowsAffected(); err == nil {
			total += n
		}
	}
	return total, nil
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	if mRows, err := s.db.QueryContext(ctx, `
SELECT metric, toString(value)
FROM system.metrics
WHERE metric IN ('Query', 'Merge', 'TCPConnection', 'HTTPConnection', 'MemoryTracking')`); err == nil {
		defer mRows.Close()
		for mRows.Next() {
			var k, v string
			if err := mRows.Scan(&k, &v); err == nil {
				metrics[k] = v
			}
		}
	}

	rows, err := s.db.QueryContext(ctx, `
SELECT query_id, user, toString(address), current_database,
       toInt64(elapsed * 1000), substring(query, 1, 500)
FROM system.processes
ORDER BY elapsed DESC
LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	procs := make([]types.ProcessInfo, 0)
	for rows.Next() {
		var p types.ProcessInfo
		p.State = "running"
		if err := rows.Scan(&p.ID, &p.User, &p.Host, &p.Database, &p.DurationMs, &p.Query); err == nil {
			procs = append(procs, p)
		}
	}

	return &types.ServerMonitorSnapshot{
		Engine:        types.EngineClickHouse,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(ctx context.Context, processID string) error {
	cleanID := strings.ReplaceAll(strings.TrimSpace(processID), `'`, `''`)
	if cleanID == "" {
		return fmt.Errorf("clickhouse query_id is required")
	}
	_, err := s.db.ExecContext(ctx, fmt.Sprintf("KILL QUERY WHERE query_id = '%s' SYNC", cleanID))
	return err
}
