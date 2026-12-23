// Package d1 connects to Cloudflare D1 through the Cloudflare REST API.
package d1

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/httpapi"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlitemeta"
	"github.com/tawon-app/tawon/engine/internal/types"
)

const defaultAPI = "https://api.cloudflare.com"

// Driver implements driver.Driver for Cloudflare D1.
// Username is the account ID, Database the database UUID and Password an API token.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineD1 }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	account, db := strings.TrimSpace(cfg.Username), strings.TrimSpace(cfg.Database)
	if account == "" || db == "" {
		return nil, errors.New("d1: set the username to your Cloudflare account ID and the database to the D1 database UUID")
	}
	if strings.TrimSpace(cfg.URI) == "" {
		cfg.URI = defaultAPI
	}
	c, err := httpapi.New("d1", cfg, 443)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		c.SetHeader("Authorization", "Bearer "+c.Token)
	}
	s := &session{
		client: c,
		path:   "/client/v4/accounts/" + url.PathEscape(account) + "/d1/database/" + url.PathEscape(db),
		name:   db,
	}
	if _, err := s.Ping(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return s, nil
}

type session struct {
	client *httpapi.Client
	path   string
	name   string // UUID as configured
}

type envelope[T any] struct {
	Success bool       `json:"success"`
	Errors  []apiError `json:"errors"`
	Result  T          `json:"result"`
}

type apiError struct {
	Message string `json:"message"`
}

type info struct {
	Name     string `json:"name"`
	FileSize int64  `json:"file_size"`
}

// call sends a request and unwraps Cloudflare's response envelope.
func call[T any](ctx context.Context, s *session, method, path string, in any) (T, error) {
	var env envelope[T]
	err := s.client.JSON(ctx, method, s.path+path, in, &env)
	var se *httpapi.StatusError
	if errors.As(err, &se) {
		var failed envelope[json.RawMessage]
		if json.Unmarshal([]byte(se.Body), &failed) == nil && len(failed.Errors) > 0 {
			return env.Result, fmt.Errorf("d1: %s", failed.Errors[0].Message)
		}
	}
	if err != nil {
		return env.Result, err
	}
	if !env.Success {
		if len(env.Errors) > 0 {
			return env.Result, fmt.Errorf("d1: %s", env.Errors[0].Message)
		}
		return env.Result, errors.New("d1: request failed")
	}
	return env.Result, nil
}

func (s *session) Close() error { return s.client.Close() }

// Ping reads the database record, because D1 does not allow sqlite_version().
func (s *session) Ping(ctx context.Context) (string, error) {
	db, err := call[info](ctx, s, http.MethodGet, "", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace("Cloudflare D1 " + db.Name), nil
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	db, err := call[info](ctx, s, http.MethodGet, "", nil)
	if err != nil {
		return nil, err
	}
	out := types.DatabaseInfo{Name: db.Name, Comment: s.name}
	if out.Name == "" {
		out.Name = s.name
	}
	if db.FileSize > 0 {
		out.SizeBytes = &db.FileSize
	}
	return []types.DatabaseInfo{out}, nil
}

func (s *session) ListSchemas(context.Context, string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	return sqlitemeta.Tables(ctx, s.query)
}

func (s *session) GetTableStructure(ctx context.Context, database, _, table string) (*types.TableStructure, error) {
	return sqlitemeta.Structure(ctx, s.query, database, table)
}

// Query runs one statement. D1 would run every statement in the text, but the read-only and
// production guards classify only the first, so scripts have to arrive already split.
func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	if len(dialect.SplitStatements(queryText)) > 1 {
		return nil, errors.New("d1: run one statement at a time, or use Run All")
	}
	return s.query(ctx, queryText, limit)
}

type statementResult struct {
	Results struct {
		Columns []string `json:"columns"`
		Rows    [][]any  `json:"rows"`
	} `json:"results"`
	Meta struct {
		Changes int64 `json:"changes"`
	} `json:"meta"`
}

// raw uses the endpoint that returns rows as arrays, which keeps column order and duplicate names.
func (s *session) raw(ctx context.Context, sql string) ([]statementResult, error) {
	return call[[]statementResult](ctx, s, http.MethodPost, "/raw", map[string]string{"sql": sql})
}

func (s *session) query(ctx context.Context, sql string, limit int) (*types.QueryResult, error) {
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	results, err := s.raw(ctx, strings.TrimSpace(sql))
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return &types.QueryResult{Columns: []types.ColumnMeta{}, Rows: [][]types.CellValue{}}, nil
	}
	r := results[0]
	res := &types.QueryResult{
		Columns:      make([]types.ColumnMeta, len(r.Results.Columns)),
		HasMore:      len(r.Results.Rows) > limit,
		AffectedRows: r.Meta.Changes,
	}
	for i, name := range r.Results.Columns {
		res.Columns[i] = types.ColumnMeta{Name: name, Nullable: true}
	}
	rows := r.Results.Rows[:min(limit, len(r.Results.Rows))]
	res.Rows = make([][]types.CellValue, len(rows))
	for i, row := range rows {
		cells := make([]types.CellValue, len(row))
		for j, v := range row {
			cells[j] = httpapi.Cell(v, "")
		}
		res.Rows[i] = cells
	}
	res.RowCount = len(res.Rows)
	return res, nil
}

// ExecBatch joins the statements into one request, which D1 runs as a single batch.
func (s *session) ExecBatch(ctx context.Context, _, _ string, statements []string) (int64, error) {
	var script strings.Builder
	for _, text := range statements {
		if text = strings.TrimRight(strings.TrimSpace(text), "; \n\t"); text != "" {
			script.WriteString(text)
			script.WriteString("\n;\n") // the line break keeps a trailing -- comment from hiding the separator
		}
	}
	if script.Len() == 0 {
		return 0, nil
	}
	results, err := s.raw(ctx, script.String())
	if err != nil {
		return 0, err
	}
	var total int64
	for _, r := range results {
		total += r.Meta.Changes
	}
	return total, nil
}
