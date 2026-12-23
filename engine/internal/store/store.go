package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// Store persists workspace metadata (connections without secrets, query history, saved queries)
// in a local SQLite database.
type Store struct {
	db *sql.DB
}

// Open initializes the local workspace metadata SQLite database inside dataDir.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir %q: %w", dataDir, err)
	}
	dbPath := filepath.Join(dataDir, "workspace.sqlite")
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open workspace store: %w", err)
	}
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the workspace database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS connections (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    engine TEXT NOT NULL,
    payload_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS query_history (
    id TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL,
    database_name TEXT NOT NULL DEFAULT '',
    sql_text TEXT NOT NULL,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    row_count INTEGER NOT NULL DEFAULT 0,
    error_text TEXT NOT NULL DEFAULT '',
    executed_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_query_history_executed_at ON query_history(executed_at DESC);

CREATE TABLE IF NOT EXISTS saved_queries (
    id TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    folder TEXT NOT NULL DEFAULT '',
    sql_text TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS workspace_tabs (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    title TEXT NOT NULL,
    connection_id TEXT NOT NULL DEFAULT '',
    database_name TEXT NOT NULL DEFAULT '',
    schema_name TEXT NOT NULL DEFAULT '',
    table_name TEXT NOT NULL DEFAULT '',
    sql_text TEXT NOT NULL DEFAULT '',
    where_clause TEXT NOT NULL DEFAULT '',
    order_by TEXT NOT NULL DEFAULT '',
    is_selected INTEGER NOT NULL DEFAULT 0,
    position INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS audit_log (
    id TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL DEFAULT '',
    connection_name TEXT NOT NULL DEFAULT '',
    environment TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    database_name TEXT NOT NULL DEFAULT '',
    summary TEXT NOT NULL,
    affected_rows INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'ok',
    error_text TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_audit_log_created_at ON audit_log(created_at DESC);

CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pinned_items (
    id TEXT PRIMARY KEY,
    connection_id TEXT NOT NULL,
    database_name TEXT NOT NULL DEFAULT '',
    schema_name TEXT NOT NULL DEFAULT '',
    object_name TEXT NOT NULL,
    object_kind TEXT NOT NULL DEFAULT 'table',
    pinned_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS task_history (
    id TEXT PRIMARY KEY,
    kind TEXT NOT NULL,
    title TEXT NOT NULL,
    connection_id TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL,
    progress INTEGER NOT NULL DEFAULT 0,
    summary TEXT NOT NULL DEFAULT '',
    output_path TEXT NOT NULL DEFAULT '',
    error_text TEXT NOT NULL DEFAULT '',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    started_at TEXT NOT NULL,
    completed_at TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_task_history_started_at ON task_history(started_at DESC);

CREATE TABLE IF NOT EXISTS backup_schedules (
    id TEXT PRIMARY KEY,
    payload_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate workspace schema: %w", err)
	}
	return nil
}

// ListConnections returns all saved connections (without secrets).
func (s *Store) ListConnections(ctx context.Context) ([]types.ConnectionConfig, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload_json FROM connections ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	defer rows.Close()

	out := make([]types.ConnectionConfig, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("scan connection: %w", err)
		}
		var cfg types.ConnectionConfig
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return nil, fmt.Errorf("unmarshal connection: %w", err)
		}
		out = append(out, cfg)
	}
	return out, rows.Err()
}

// GetConnection fetches one saved connection by ID.
func (s *Store) GetConnection(ctx context.Context, id string) (*types.ConnectionConfig, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT payload_json FROM connections WHERE id = ?`, id).Scan(&raw)
	if err != nil {
		return nil, fmt.Errorf("get connection %q: %w", id, err)
	}
	var cfg types.ConnectionConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal connection %q: %w", id, err)
	}
	return &cfg, nil
}

// SaveConnection upserts a redacted ConnectionConfig into local storage.
func (s *Store) SaveConnection(ctx context.Context, cfg types.ConnectionConfig) (types.ConnectionConfig, error) {
	now := time.Now().UTC()
	if cfg.ID == "" {
		cfg.ID = uuid.NewString()
	}
	if cfg.CreatedAt.IsZero() {
		cfg.CreatedAt = now
	}
	cfg.UpdatedAt = now

	redacted := cfg.Redacted()
	raw, err := json.Marshal(redacted)
	if err != nil {
		return types.ConnectionConfig{}, fmt.Errorf("marshal connection: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
INSERT INTO connections (id, name, engine, payload_json, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    name = excluded.name,
    engine = excluded.engine,
    payload_json = excluded.payload_json,
    updated_at = excluded.updated_at
`, redacted.ID, redacted.Name, string(redacted.Engine), string(raw), redacted.CreatedAt.Format(time.RFC3339Nano), redacted.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return types.ConnectionConfig{}, fmt.Errorf("upsert connection: %w", err)
	}
	return redacted, nil
}

// DeleteConnection removes a saved connection.
func (s *Store) DeleteConnection(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM connections WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete connection %q: %w", id, err)
	}
	return nil
}

// RecordHistory inserts a query execution record.
func (s *Store) RecordHistory(ctx context.Context, entry types.HistoryEntry) error {
	if entry.ID == "" {
		entry.ID = uuid.NewString()
	}
	if entry.ExecutedAt.IsZero() {
		entry.ExecutedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO query_history (id, connection_id, database_name, sql_text, duration_ms, row_count, error_text, executed_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
`, entry.ID, entry.ConnectionID, entry.Database, entry.SQL, entry.DurationMs, entry.RowCount, entry.Error, entry.ExecutedAt.Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("record history: %w", err)
	}
	return nil
}

// ListHistory returns recent query history entries, optionally filtered by connectionID.
func (s *Store) ListHistory(ctx context.Context, connectionID string, limit int) ([]types.HistoryEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	var (
		rows *sql.Rows
		err  error
	)
	if connectionID != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, connection_id, database_name, sql_text, duration_ms, row_count, error_text, executed_at
FROM query_history WHERE connection_id = ? ORDER BY executed_at DESC LIMIT ?`, connectionID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, connection_id, database_name, sql_text, duration_ms, row_count, error_text, executed_at
FROM query_history ORDER BY executed_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list history: %w", err)
	}
	defer rows.Close()

	out := make([]types.HistoryEntry, 0)
	for rows.Next() {
		var (
			e  types.HistoryEntry
			ts string
		)
		if err := rows.Scan(&e.ID, &e.ConnectionID, &e.Database, &e.SQL, &e.DurationMs, &e.RowCount, &e.Error, &ts); err != nil {
			return nil, fmt.Errorf("scan history: %w", err)
		}
		e.ExecutedAt, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveQuery upserts a saved SQL snippet.
func (s *Store) SaveQuery(ctx context.Context, q types.SavedQuery) (types.SavedQuery, error) {
	if q.ID == "" {
		q.ID = uuid.NewString()
	}
	q.UpdatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
INSERT INTO saved_queries (id, connection_id, name, folder, sql_text, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    connection_id = excluded.connection_id,
    name = excluded.name,
    folder = excluded.folder,
    sql_text = excluded.sql_text,
    updated_at = excluded.updated_at
`, q.ID, q.ConnectionID, q.Name, q.Folder, q.SQL, q.UpdatedAt.Format(time.RFC3339Nano))
	if err != nil {
		return types.SavedQuery{}, fmt.Errorf("save query: %w", err)
	}
	return q, nil
}

// ListSavedQueries returns saved SQL snippets.
func (s *Store) ListSavedQueries(ctx context.Context) ([]types.SavedQuery, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, connection_id, name, folder, sql_text, updated_at FROM saved_queries ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list saved queries: %w", err)
	}
	defer rows.Close()

	out := make([]types.SavedQuery, 0)
	for rows.Next() {
		var (
			q  types.SavedQuery
			ts string
		)
		if err := rows.Scan(&q.ID, &q.ConnectionID, &q.Name, &q.Folder, &q.SQL, &ts); err != nil {
			return nil, fmt.Errorf("scan saved query: %w", err)
		}
		q.UpdatedAt, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, q)
	}
	return out, rows.Err()
}

// SaveTabs atomically replaces the persisted open workspace tabs.
func (s *Store) SaveTabs(ctx context.Context, tabs []types.SavedTabState) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin save tabs: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM workspace_tabs`); err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("clear workspace tabs: %w", err)
	}
	stmt, err := tx.PrepareContext(ctx, `
INSERT INTO workspace_tabs (
    id, kind, title, connection_id, database_name, schema_name, table_name,
    sql_text, where_clause, order_by, is_selected, position
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("prepare save tabs: %w", err)
	}
	defer stmt.Close()

	for i, t := range tabs {
		sel := 0
		if t.IsSelected {
			sel = 1
		}
		pos := t.Position
		if pos == 0 {
			pos = i
		}
		if _, err := stmt.ExecContext(ctx,
			t.ID, t.Kind, t.Title, t.ConnectionID, t.Database, t.Schema, t.Table,
			t.SQLText, t.WhereClause, t.OrderBy, sel, pos,
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("insert workspace tab %q: %w", t.ID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit save tabs: %w", err)
	}
	return nil
}

// LoadTabs loads previously persisted workspace tabs ordered by position.
func (s *Store) LoadTabs(ctx context.Context) ([]types.SavedTabState, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, kind, title, connection_id, database_name, schema_name, table_name,
       sql_text, where_clause, order_by, is_selected, position
FROM workspace_tabs
ORDER BY position ASC`)
	if err != nil {
		return nil, fmt.Errorf("load workspace tabs: %w", err)
	}
	defer rows.Close()

	out := make([]types.SavedTabState, 0)
	for rows.Next() {
		var (
			t   types.SavedTabState
			sel int
		)
		if err := rows.Scan(
			&t.ID, &t.Kind, &t.Title, &t.ConnectionID, &t.Database, &t.Schema, &t.Table,
			&t.SQLText, &t.WhereClause, &t.OrderBy, &sel, &t.Position,
		); err != nil {
			return nil, fmt.Errorf("scan workspace tab: %w", err)
		}
		t.IsSelected = sel != 0
		out = append(out, t)
	}
	return out, rows.Err()
}

// RecordAudit persists an audit log entry for write/DDL/admin operations.
func (s *Store) RecordAudit(ctx context.Context, e types.AuditEntry) error {
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	if e.Status == "" {
		e.Status = "ok"
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO audit_log (
    id, connection_id, connection_name, environment, action, database_name,
    summary, affected_rows, duration_ms, status, error_text, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, e.ConnectionID, e.ConnectionName, string(e.Environment), e.Action, e.Database,
		e.Summary, e.AffectedRows, e.DurationMs, e.Status, e.Error, e.CreatedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("record audit: %w", err)
	}
	return nil
}

// ListAudit returns recent audit entries ordered newest-first.
func (s *Store) ListAudit(ctx context.Context, connectionID string, limit int) ([]types.AuditEntry, error) {
	if limit <= 0 {
		limit = 200
	}
	var (
		rows *sql.Rows
		err  error
	)
	if connectionID != "" {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, connection_id, connection_name, environment, action, database_name,
       summary, affected_rows, duration_ms, status, error_text, created_at
FROM audit_log WHERE connection_id = ? ORDER BY created_at DESC LIMIT ?`, connectionID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
SELECT id, connection_id, connection_name, environment, action, database_name,
       summary, affected_rows, duration_ms, status, error_text, created_at
FROM audit_log ORDER BY created_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, fmt.Errorf("list audit: %w", err)
	}
	defer rows.Close()

	out := make([]types.AuditEntry, 0)
	for rows.Next() {
		var (
			e   types.AuditEntry
			env string
			ts  string
		)
		if err := rows.Scan(
			&e.ID, &e.ConnectionID, &e.ConnectionName, &env, &e.Action, &e.Database,
			&e.Summary, &e.AffectedRows, &e.DurationMs, &e.Status, &e.Error, &ts,
		); err != nil {
			return nil, fmt.Errorf("scan audit: %w", err)
		}
		e.Environment = types.EnvironmentTag(env)
		e.CreatedAt, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, e)
	}
	return out, rows.Err()
}

// SaveSetting stores a JSON-encoded non-secret setting under key.
func (s *Store) SaveSetting(ctx context.Context, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("marshal setting %q: %w", key, err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO app_settings (key, value_json, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET
    value_json = excluded.value_json,
    updated_at = excluded.updated_at`,
		key, string(raw), time.Now().UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("save setting %q: %w", key, err)
	}
	return nil
}

// LoadSetting loads a JSON-encoded setting into dst. Returns false if not set.
func (s *Store) LoadSetting(ctx context.Context, key string, dst any) (bool, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT value_json FROM app_settings WHERE key = ?`, key).Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load setting %q: %w", key, err)
	}
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return false, fmt.Errorf("unmarshal setting %q: %w", key, err)
	}
	return true, nil
}

// ListPinnedItems returns all sidebar pinned tables/objects ordered by most recently pinned.
func (s *Store) ListPinnedItems(ctx context.Context) ([]types.PinnedItem, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT id, connection_id, database_name, schema_name, object_name, object_kind, pinned_at
FROM pinned_items
ORDER BY pinned_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list pinned items: %w", err)
	}
	defer rows.Close()

	out := make([]types.PinnedItem, 0)
	for rows.Next() {
		var (
			p  types.PinnedItem
			ts string
		)
		if err := rows.Scan(&p.ID, &p.ConnectionID, &p.Database, &p.Schema, &p.Name, &p.Kind, &ts); err != nil {
			return nil, fmt.Errorf("scan pinned item: %w", err)
		}
		p.PinnedAt, _ = time.Parse(time.RFC3339Nano, ts)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SavePinnedItem inserts or updates a pinned sidebar item.
func (s *Store) SavePinnedItem(ctx context.Context, item types.PinnedItem) (types.PinnedItem, error) {
	if item.ID == "" {
		item.ID = fmt.Sprintf("%s|%s|%s|%s", item.ConnectionID, item.Database, item.Schema, item.Name)
	}
	if item.Kind == "" {
		item.Kind = "table"
	}
	if item.PinnedAt.IsZero() {
		item.PinnedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO pinned_items (id, connection_id, database_name, schema_name, object_name, object_kind, pinned_at)
VALUES (?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    object_kind = excluded.object_kind,
    pinned_at = excluded.pinned_at`,
		item.ID, item.ConnectionID, item.Database, item.Schema, item.Name, item.Kind, item.PinnedAt.Format(time.RFC3339Nano),
	)
	if err != nil {
		return item, fmt.Errorf("save pinned item: %w", err)
	}
	return item, nil
}

// DeletePinnedItem removes a pinned sidebar item by id.
func (s *Store) DeletePinnedItem(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM pinned_items WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete pinned item: %w", err)
	}
	return nil
}

// SaveTaskEntry inserts or updates a persistent background task entry.
func (s *Store) SaveTaskEntry(ctx context.Context, t types.TaskEntry) (types.TaskEntry, error) {
	if t.ID == "" {
		t.ID = uuid.NewString()
	}
	if t.StartedAt.IsZero() {
		t.StartedAt = time.Now().UTC()
	}
	completedStr := ""
	if !t.CompletedAt.IsZero() {
		completedStr = t.CompletedAt.Format(time.RFC3339Nano)
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO task_history (
    id, kind, title, connection_id, status, progress, summary, output_path, error_text, duration_ms, started_at, completed_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    status = excluded.status,
    progress = excluded.progress,
    summary = excluded.summary,
    output_path = excluded.output_path,
    error_text = excluded.error_text,
    duration_ms = excluded.duration_ms,
    completed_at = excluded.completed_at`,
		t.ID, t.Kind, t.Title, t.ConnectionID, t.Status, t.Progress,
		t.Summary, t.OutputPath, t.Error, t.DurationMs,
		t.StartedAt.Format(time.RFC3339Nano), completedStr,
	)
	if err != nil {
		return t, fmt.Errorf("save task entry: %w", err)
	}
	return t, nil
}

// ListTaskEntries returns recent task history entries ordered newest first.
func (s *Store) ListTaskEntries(ctx context.Context, limit int) ([]types.TaskEntry, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT id, kind, title, connection_id, status, progress, summary, output_path, error_text, duration_ms, started_at, completed_at
FROM task_history
ORDER BY started_at DESC
LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("list task entries: %w", err)
	}
	defer rows.Close()

	out := make([]types.TaskEntry, 0)
	for rows.Next() {
		var (
			e            types.TaskEntry
			startedStr   string
			completedStr string
		)
		if err := rows.Scan(
			&e.ID, &e.Kind, &e.Title, &e.ConnectionID, &e.Status, &e.Progress,
			&e.Summary, &e.OutputPath, &e.Error, &e.DurationMs, &startedStr, &completedStr,
		); err != nil {
			return nil, fmt.Errorf("scan task entry: %w", err)
		}
		e.StartedAt, _ = time.Parse(time.RFC3339Nano, startedStr)
		if completedStr != "" {
			e.CompletedAt, _ = time.Parse(time.RFC3339Nano, completedStr)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ClearTaskEntries deletes all completed/failed task history records.
func (s *Store) ClearTaskEntries(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM task_history WHERE status != 'running'`)
	if err != nil {
		return fmt.Errorf("clear task entries: %w", err)
	}
	return nil
}

// ListBackupSchedules returns all configured recurring backup schedules.
func (s *Store) ListBackupSchedules(ctx context.Context) ([]types.BackupSchedule, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload_json FROM backup_schedules ORDER BY updated_at DESC`)
	if err != nil {
		return nil, fmt.Errorf("list backup schedules: %w", err)
	}
	defer rows.Close()

	out := make([]types.BackupSchedule, 0)
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var b types.BackupSchedule
		if err := json.Unmarshal([]byte(raw), &b); err == nil {
			out = append(out, b)
		}
	}
	return out, rows.Err()
}

// SaveBackupSchedule inserts or updates a recurring backup schedule.
func (s *Store) SaveBackupSchedule(ctx context.Context, sched types.BackupSchedule) (types.BackupSchedule, error) {
	if sched.ID == "" {
		sched.ID = uuid.NewString()
	}
	raw, err := json.Marshal(sched)
	if err != nil {
		return sched, fmt.Errorf("marshal backup schedule: %w", err)
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO backup_schedules (id, payload_json, updated_at)
VALUES (?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    payload_json = excluded.payload_json,
    updated_at = excluded.updated_at`,
		sched.ID, string(raw), time.Now().UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return sched, fmt.Errorf("save backup schedule: %w", err)
	}
	return sched, nil
}

// DeleteBackupSchedule removes a recurring backup schedule by id.
func (s *Store) DeleteBackupSchedule(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM backup_schedules WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete backup schedule: %w", err)
	}
	return nil
}
