// Package libsql connects to Turso and libSQL servers over the Hrana HTTP pipeline API.
package libsql

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/httpapi"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlitemeta"
	"github.com/tawon-app/tawon/engine/internal/types"
)

const database = "main"

// Driver implements driver.Driver for Turso / libSQL. The password is the auth token.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineLibSQL }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	uri, err := httpURI(cfg.URI)
	if err != nil {
		return nil, err
	}
	cfg.URI = uri
	c, err := httpapi.New("libsql", cfg, 8080)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		c.SetHeader("Authorization", "Bearer "+c.Token)
	}
	s := &session{client: c}
	if _, err := s.Ping(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return s, nil
}

// httpURI maps libsql:// to https://, or to http:// when it carries tls=0.
func httpURI(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(strings.ToLower(raw), "libsql://") {
		return raw, nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("libsql: invalid connection URI")
	}
	u.Scheme = "https"
	if u.Query().Get("tls") == "0" {
		u.Scheme = "http"
	}
	return u.String(), nil
}

type session struct {
	client *httpapi.Client
}

func (s *session) Close() error { return s.client.Close() }

func (s *session) Ping(ctx context.Context) (string, error) {
	res, err := s.query(ctx, "SELECT sqlite_version()", 1)
	if err != nil {
		return "", err
	}
	if len(res.Rows) == 0 || len(res.Rows[0]) == 0 {
		return "libSQL", nil
	}
	return "libSQL (SQLite " + res.Rows[0][0].Display + ")", nil
}

func (s *session) ListDatabases(context.Context) ([]types.DatabaseInfo, error) {
	return []types.DatabaseInfo{{Name: database}}, nil
}

func (s *session) ListSchemas(context.Context, string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	return sqlitemeta.Tables(ctx, s.query)
}

func (s *session) GetTableStructure(ctx context.Context, _, _, table string) (*types.TableStructure, error) {
	return sqlitemeta.Structure(ctx, s.query, database, table)
}

func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	return s.query(ctx, queryText, limit)
}

type stmt struct {
	SQL      string `json:"sql"`
	WantRows bool   `json:"want_rows"`
}

type hranaError struct {
	Message string `json:"message"`
}

type hranaValue struct {
	Type   string `json:"type"`
	Value  any    `json:"value"`
	Base64 string `json:"base64"`
}

type stmtResult struct {
	Cols []struct {
		Name     string `json:"name"`
		Decltype string `json:"decltype"`
	} `json:"cols"`
	Rows             [][]hranaValue `json:"rows"`
	AffectedRowCount int64          `json:"affected_row_count"`
}

// pipeline runs one stream request and decodes its result into out.
func (s *session) pipeline(ctx context.Context, request map[string]any, out any) error {
	in := map[string]any{"requests": []map[string]any{request, {"type": "close"}}}
	var resp struct {
		Results []struct {
			Error    *hranaError `json:"error"`
			Response struct {
				Result json.RawMessage `json:"result"`
			} `json:"response"`
		} `json:"results"`
	}
	if err := s.client.JSON(ctx, http.MethodPost, "/v2/pipeline", in, &resp); err != nil {
		return err
	}
	if len(resp.Results) == 0 {
		return errors.New("libsql: empty response")
	}
	first := resp.Results[0]
	if first.Error != nil {
		return fmt.Errorf("libsql: %s", first.Error.Message)
	}
	if err := httpapi.Unmarshal(first.Response.Result, out); err != nil {
		return fmt.Errorf("libsql: decode result: %w", err)
	}
	return nil
}

func (s *session) query(ctx context.Context, sql string, limit int) (*types.QueryResult, error) {
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	var r stmtResult
	if err := s.pipeline(ctx, map[string]any{"type": "execute", "stmt": stmt{SQL: strings.TrimSpace(sql), WantRows: true}}, &r); err != nil {
		return nil, err
	}

	res := &types.QueryResult{
		Columns:      make([]types.ColumnMeta, len(r.Cols)),
		HasMore:      len(r.Rows) > limit,
		AffectedRows: r.AffectedRowCount,
	}
	for i, c := range r.Cols {
		res.Columns[i] = types.ColumnMeta{Name: c.Name, DataType: c.Decltype, Nullable: true}
	}
	rows := r.Rows[:min(limit, len(r.Rows))]
	res.Rows = make([][]types.CellValue, len(rows))
	for i, row := range rows {
		cells := make([]types.CellValue, len(row))
		for j, v := range row {
			dt := ""
			if j < len(r.Cols) {
				dt = r.Cols[j].Decltype
			}
			cells[j] = cell(v, dt)
		}
		res.Rows[i] = cells
	}
	res.RowCount = len(res.Rows)
	return res, nil
}

// cell decodes a Hrana value. Integers travel as strings and blobs as unpadded base64.
func cell(v hranaValue, declType string) types.CellValue {
	switch v.Type {
	case "null":
		return types.NullCell()
	case "integer":
		if text, ok := v.Value.(string); ok {
			if i, err := strconv.ParseInt(text, 10, 64); err == nil {
				return driver.ToCellValue(i, declType)
			}
		}
	case "blob":
		if b, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(v.Base64, "=")); err == nil {
			return driver.ToCellValue(b, "BLOB")
		}
	}
	return httpapi.Cell(v.Value, declType)
}

// ExecBatch runs the statements in one transaction: each step needs the previous one to succeed,
// and anything short of a commit rolls back.
func (s *session) ExecBatch(ctx context.Context, _, _ string, statements []string) (int64, error) {
	type step struct {
		Condition map[string]any `json:"condition,omitempty"`
		Stmt      stmt           `json:"stmt"`
	}
	ok := func(i int) map[string]any { return map[string]any{"type": "ok", "step": i} }

	steps := []step{{Stmt: stmt{SQL: "BEGIN IMMEDIATE"}}}
	for _, text := range statements {
		if text = strings.TrimSpace(text); text != "" {
			steps = append(steps, step{Condition: ok(len(steps) - 1), Stmt: stmt{SQL: text}})
		}
	}
	if len(steps) == 1 {
		return 0, nil
	}
	commit := len(steps)
	steps = append(steps,
		step{Condition: ok(commit - 1), Stmt: stmt{SQL: "COMMIT"}},
		step{Condition: map[string]any{"type": "not", "cond": ok(commit)}, Stmt: stmt{SQL: "ROLLBACK"}},
	)

	var r struct {
		Results []*stmtResult `json:"step_results"`
		Errors  []*hranaError `json:"step_errors"`
	}
	if err := s.pipeline(ctx, map[string]any{"type": "batch", "batch": map[string]any{"steps": steps}}, &r); err != nil {
		return 0, err
	}
	for _, e := range r.Errors {
		if e != nil {
			return 0, fmt.Errorf("libsql: %s", e.Message)
		}
	}
	if len(r.Results) <= commit || r.Results[commit] == nil {
		return 0, errors.New("libsql: the server did not confirm the commit")
	}
	var total int64
	for _, step := range r.Results[1:commit] {
		if step != nil {
			total += step.AffectedRowCount
		}
	}
	return total, nil
}
