package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for SQLite using pure-Go modernc.org/sqlite.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineSQLite }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	path := strings.TrimSpace(cfg.FilePath)
	if path == "" {
		path = strings.TrimSpace(cfg.Database)
	}
	if path == "" {
		return nil, fmt.Errorf("sqlite file path is required")
	}
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}

	dsn := path
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		dsn = fmt.Sprintf("file:%s?_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)", path)
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite %q: %w", path, err)
	}
	db.SetMaxOpenConns(1)
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite %q: %w", path, err)
	}
	return &session{db: db, path: path}, nil
}

type session struct {
	db   *sql.DB
	path string
}

func (s *session) Ping(ctx context.Context) (string, error) {
	var version string
	if err := s.db.QueryRowContext(ctx, `SELECT sqlite_version()`).Scan(&version); err != nil {
		return "", err
	}
	return "SQLite " + version, nil
}

func (s *session) Close() error {
	return s.db.Close()
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	rows, err := s.db.QueryContext(ctx, `PRAGMA database_list`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.DatabaseInfo, 0, 2)
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return nil, err
		}
		var szPtr *int64
		if file != "" {
			if fi, err := os.Stat(file); err == nil {
				sz := fi.Size()
				szPtr = &sz
			}
		}
		out = append(out, types.DatabaseInfo{
			Name:      name,
			SizeBytes: szPtr,
			Comment:   file,
		})
	}
	return out, rows.Err()
}

func (s *session) ListSchemas(_ context.Context, _ string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT name, UPPER(type)
FROM sqlite_master
WHERE type IN ('table', 'view') AND name NOT LIKE 'sqlite_%'
ORDER BY type ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.TableInfo, 0)
	for rows.Next() {
		var t types.TableInfo
		if err := rows.Scan(&t.Name, &t.TableType); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *session) GetTableStructure(ctx context.Context, database, schema, table string) (*types.TableStructure, error) {
	escaped := strings.ReplaceAll(table, `"`, `""`)
	colRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, escaped))
	if err != nil {
		return nil, err
	}
	defer colRows.Close()

	cols := make([]types.ColumnInfo, 0)
	for colRows.Next() {
		var (
			cid      int
			name     string
			dataType string
			notNull  int
			dflt     sql.NullString
			pk       int
		)
		if err := colRows.Scan(&cid, &name, &dataType, &notNull, &dflt, &pk); err != nil {
			return nil, err
		}
		var dfltPtr *string
		if dflt.Valid {
			v := dflt.String
			dfltPtr = &v
		}
		cols = append(cols, types.ColumnInfo{
			Name:            name,
			DataType:        dataType,
			Nullable:        notNull == 0,
			PrimaryKey:      pk > 0,
			DefaultValue:    dfltPtr,
			OrdinalPosition: cid + 1,
		})
	}
	if err := colRows.Err(); err != nil {
		colRows.Close()
		return nil, err
	}
	colRows.Close()

	indexes := make([]types.IndexInfo, 0)
	if idxRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`PRAGMA index_list("%s")`, escaped)); err == nil {
		for idxRows.Next() {
			var (
				seq     int
				name    string
				unique  int
				origin  string
				partial int
			)
			if err := idxRows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
				continue
			}
			indexes = append(indexes, types.IndexInfo{
				Name:    name,
				Unique:  unique == 1,
				Primary: origin == "pk",
			})
		}
		idxRows.Close()
	}
	for i := range indexes {
		indexes[i].Columns = s.indexColumns(ctx, indexes[i].Name)
	}

	fks := make([]types.ForeignKeyInfo, 0)
	if fkRows, err := s.db.QueryContext(ctx, fmt.Sprintf(`PRAGMA foreign_key_list("%s")`, escaped)); err == nil {
		fkMap := make(map[int]*types.ForeignKeyInfo)
		for fkRows.Next() {
			var (
				id, seq                                   int
				refTable, fromCol, toCol, onUpd, onDel, m string
			)
			if err := fkRows.Scan(&id, &seq, &refTable, &fromCol, &toCol, &onUpd, &onDel, &m); err != nil {
				continue
			}
			fk, ok := fkMap[id]
			if !ok {
				fk = &types.ForeignKeyInfo{
					Name:            fmt.Sprintf("fk_%s_%d", table, id),
					ReferencedTable: refTable,
					OnUpdate:        onUpd,
					OnDelete:        onDel,
				}
				fkMap[id] = fk
			}
			fk.Columns = append(fk.Columns, fromCol)
			fk.ReferencedCols = append(fk.ReferencedCols, toCol)
		}
		fkRows.Close()
		for _, fk := range fkMap {
			fks = append(fks, *fk)
		}
	}

	var ddl sql.NullString
	_ = s.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_master WHERE name = ?`, table).Scan(&ddl)

	return &types.TableStructure{
		Database:    database,
		Schema:      schema,
		Table:       table,
		Columns:     cols,
		Indexes:     indexes,
		ForeignKeys: fks,
		DDL:         ddl.String,
	}, nil
}

func (s *session) indexColumns(ctx context.Context, indexName string) []string {
	escaped := strings.ReplaceAll(indexName, `"`, `""`)
	rows, err := s.db.QueryContext(ctx, fmt.Sprintf(`PRAGMA index_info("%s")`, escaped))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var cols []string
	for rows.Next() {
		var seqno, cid int
		var name sql.NullString
		if err := rows.Scan(&seqno, &cid, &name); err == nil && name.Valid {
			cols = append(cols, name.String)
		}
	}
	return cols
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

func (s *session) BeginTx(ctx context.Context, _, _ string) (driver.TxHandle, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &driver.SQLTxHandle{Tx: tx}, nil
}

func (s *session) ListObjects(ctx context.Context, _, _ string) ([]types.DatabaseObject, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT name, UPPER(type), COALESCE(tbl_name, ''), COALESCE(sql, '')
FROM sqlite_master
WHERE type IN ('view', 'trigger', 'index') AND name NOT LIKE 'sqlite_%'
ORDER BY type ASC, name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]types.DatabaseObject, 0)
	for rows.Next() {
		var obj types.DatabaseObject
		if err := rows.Scan(&obj.Name, &obj.ObjectType, &obj.TableName, &obj.Definition); err != nil {
			return nil, err
		}
		out = append(out, obj)
	}
	return out, rows.Err()
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	var journalMode string
	if err := s.db.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&journalMode); err == nil {
		metrics["Journal Mode"] = strings.ToUpper(journalMode)
	}
	var pageSize int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_size`).Scan(&pageSize); err == nil {
		metrics["Page Size"] = fmt.Sprintf("%d B", pageSize)
	}
	var pageCount int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA page_count`).Scan(&pageCount); err == nil {
		metrics["Pages"] = fmt.Sprintf("%d", pageCount)
		if pageSize > 0 {
			metrics["Estimated Size"] = formatBytes(pageCount * pageSize)
		}
	}
	var tableCount int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`).Scan(&tableCount); err == nil {
		metrics["Tables"] = fmt.Sprintf("%d", tableCount)
	}
	if s.path != "" && s.path != ":memory:" {
		if fi, err := os.Stat(s.path); err == nil {
			metrics["File Size"] = formatBytes(fi.Size())
		}
	}

	procs := []types.ProcessInfo{
		{
			ID:       fmt.Sprintf("pid-%d", os.Getpid()),
			User:     "local",
			Host:     "embedded",
			Database: filepath.Base(s.path),
			State:    "connected",
			Query:    "Local embedded SQLite session",
		},
	}

	return &types.ServerMonitorSnapshot{
		Engine:        types.EngineSQLite,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(_ context.Context, _ string) error {
	return fmt.Errorf("killing individual processes is not applicable to embedded SQLite")
}

func formatBytes(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(b)/float64(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(b)/float64(1<<20))
	case b >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(b)/float64(1<<10))
	default:
		return fmt.Sprintf("%d B", b)
	}
}
