// Package trino connects to Trino and Presto over the HTTP statement protocol.
package trino

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/httpapi"
	"github.com/tawon-app/tawon/engine/internal/types"
)

const (
	maxMetadataRows = 10_000
	maxRetries      = 5
)

// Driver implements driver.Driver for Trino and Presto. Database is the default catalog.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineTrino }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	c, err := httpapi.New("trino", cfg, 8080)
	if err != nil {
		return nil, err
	}
	if c.User == "" {
		c.User = "trino"
	}
	if c.Password != "" {
		c.UseBasicAuth()
	}
	s := &session{client: c, catalog: strings.TrimSpace(cfg.Database), product: "Trino"}
	_, err = s.Ping(ctx)
	if httpapi.HasStatus(err, http.StatusBadRequest, http.StatusUnauthorized) {
		// Presto wants its own header names and reports the Trino ones as a missing user.
		presto := *s
		presto.product = "Presto"
		if _, prestoErr := presto.Ping(ctx); prestoErr == nil {
			return &presto, nil
		}
	}
	if err != nil {
		_ = c.Close()
		return nil, err
	}
	return s, nil
}

type session struct {
	client  *httpapi.Client
	catalog string
	product string // "Trino" or "Presto", also the X-<product>-* header prefix
}

func (s *session) Close() error { return s.client.Close() }

// Ping runs a statement, because /v1/info answers without checking credentials.
func (s *session) Ping(ctx context.Context) (string, error) {
	if _, err := s.run(ctx, "", "", "SELECT 1", 1); err != nil {
		return "", err
	}
	var info struct {
		NodeVersion struct {
			Version string `json:"version"`
		} `json:"nodeVersion"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/v1/info", nil, &info); err != nil || info.NodeVersion.Version == "" {
		return s.product, nil // the version is only a label
	}
	return s.product + " " + info.NodeVersion.Version, nil
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	names, err := s.names(ctx, "", "SHOW CATALOGS")
	if err != nil {
		return nil, err
	}
	out := make([]types.DatabaseInfo, 0, len(names))
	for _, n := range names {
		info := types.DatabaseInfo{Name: n}
		if n == s.catalog { // the app opens the first one
			out = append([]types.DatabaseInfo{info}, out...)
		} else {
			out = append(out, info)
		}
	}
	return out, nil
}

func (s *session) ListSchemas(ctx context.Context, database string) ([]types.SchemaInfo, error) {
	catalog, err := s.pickCatalog(database)
	if err != nil {
		return nil, err
	}
	names, err := s.names(ctx, catalog, "SHOW SCHEMAS FROM "+ident(catalog))
	if err != nil {
		return nil, err
	}
	out := make([]types.SchemaInfo, 0, len(names))
	for _, n := range names {
		out = append(out, types.SchemaInfo{Name: n})
	}
	return out, nil
}

func (s *session) ListTables(ctx context.Context, database, schema string) ([]types.TableInfo, error) {
	catalog, err := s.pickCatalog(database)
	if err != nil {
		return nil, err
	}
	where := ""
	if schema != "" {
		where = " WHERE table_schema = " + literal(schema)
	}
	res, err := s.run(ctx, catalog, "", "SELECT table_schema, table_name, table_type FROM "+ident(catalog)+".information_schema.tables"+where+" ORDER BY 1, 2", maxMetadataRows)
	if err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(res.Rows))
	for _, r := range res.Rows {
		kind := r[2].Display
		if kind == "BASE TABLE" {
			kind = "TABLE"
		}
		out = append(out, types.TableInfo{Schema: r[0].Display, Name: r[1].Display, TableType: kind})
	}
	return out, nil
}

func (s *session) GetTableStructure(ctx context.Context, database, schema, table string) (*types.TableStructure, error) {
	catalog, err := s.pickCatalog(database)
	if err != nil {
		return nil, err
	}
	if schema == "" {
		schema = "default"
	}
	res, err := s.run(ctx, catalog, schema, "SELECT column_name, data_type, is_nullable FROM "+ident(catalog)+
		".information_schema.columns WHERE table_schema = "+literal(schema)+" AND table_name = "+literal(table)+" ORDER BY ordinal_position", maxMetadataRows)
	if err != nil {
		return nil, err
	}
	cols := make([]types.ColumnInfo, 0, len(res.Rows))
	for i, r := range res.Rows {
		cols = append(cols, types.ColumnInfo{
			Name:            r[0].Display,
			DataType:        r[1].Display,
			Nullable:        !strings.EqualFold(r[2].Display, "NO"),
			OrdinalPosition: i + 1,
		})
	}
	return &types.TableStructure{
		Database:    catalog,
		Schema:      schema,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

func (s *session) Query(ctx context.Context, database, schema, queryText string, limit int) (*types.QueryResult, error) {
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	if database == "" {
		database = s.catalog
	}
	return s.run(ctx, database, schema, queryText, limit)
}

// ExecBatch runs the statements in order. Trino commits each one by itself.
func (s *session) ExecBatch(ctx context.Context, database, schema string, statements []string) (int64, error) {
	var total int64
	for i, text := range statements {
		if strings.TrimSpace(text) == "" {
			continue
		}
		res, err := s.Query(ctx, database, schema, text, 1)
		if err != nil {
			return total, fmt.Errorf("statement %d of %d failed, earlier ones are already applied: %w", i+1, len(statements), err)
		}
		total += res.AffectedRows
	}
	return total, nil
}

type page struct {
	NextURI string `json:"nextUri"`
	Columns []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	} `json:"columns"`
	Data        [][]any `json:"data"`
	UpdateCount int64   `json:"updateCount"`
	Error       *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// run submits a statement and follows its result pages until the limit or the end.
func (s *session) run(ctx context.Context, catalog, schema, sql string, limit int) (*types.QueryResult, error) {
	prefix := "X-" + s.product + "-"
	header := http.Header{}
	header.Set(prefix+"User", s.client.User)
	header.Set(prefix+"Source", "tawon")
	if catalog != "" {
		header.Set(prefix+"Catalog", catalog)
		if schema != "" {
			header.Set(prefix+"Schema", schema)
		}
	}

	res := &types.QueryResult{Columns: []types.ColumnMeta{}, Rows: [][]types.CellValue{}}
	method, path := http.MethodPost, "/v1/statement"
	body := []byte(strings.TrimRight(strings.TrimSpace(sql), "; \n\t"))
	next := ""
	// Leaving early keeps the query running on the cluster unless it is cancelled.
	defer func() {
		if next != "" {
			s.cancel(ctx, next, header)
		}
	}()
	for {
		raw, err := s.fetch(ctx, method, path, header, body)
		if err != nil {
			return nil, err
		}
		var p page
		if err := httpapi.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("trino: decode response: %w", err)
		}
		next = ""
		if p.NextURI != "" {
			if next, err = samePath(p.NextURI); err != nil {
				return nil, err
			}
		}
		if p.Error != nil {
			return nil, fmt.Errorf("trino: %s", p.Error.Message)
		}
		if len(res.Columns) == 0 {
			for _, c := range p.Columns {
				res.Columns = append(res.Columns, types.ColumnMeta{Name: c.Name, DataType: c.Type, Nullable: true})
			}
		}
		res.AffectedRows = max(res.AffectedRows, p.UpdateCount)
		for _, row := range p.Data {
			if len(res.Rows) == limit {
				res.HasMore = true
				break
			}
			cells := make([]types.CellValue, len(row))
			for i, v := range row {
				dt := ""
				if i < len(res.Columns) {
					dt = res.Columns[i].DataType
				}
				cells[i] = httpapi.Cell(v, dt)
			}
			res.Rows = append(res.Rows, cells)
		}
		if next == "" || res.HasMore {
			res.RowCount = len(res.Rows)
			return res, nil
		}
		method, path, body = http.MethodGet, next, nil
	}
}

// fetch retries the gateway errors the protocol defines as temporary.
func (s *session) fetch(ctx context.Context, method, path string, header http.Header, body []byte) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		raw, err := s.client.Do(ctx, method, path, header, body)
		if attempt == maxRetries || !httpapi.HasStatus(err, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout) {
			return raw, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(attempt) * 100 * time.Millisecond):
		}
	}
}

func (s *session) cancel(ctx context.Context, path string, header http.Header) {
	ctx, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer stop()
	// Best effort: the server also abandons queries that nobody polls.
	_, _ = s.client.Do(ctx, http.MethodDelete, path, header, nil)
}

// samePath keeps only the path of a nextUri. The request then goes to the configured server,
// so credentials never reach a host named in a response and tunnels and proxies keep working.
func samePath(next string) (string, error) {
	u, err := url.Parse(next)
	if err != nil || !strings.HasPrefix(u.Path, "/") {
		return "", errors.New("trino: the server sent an invalid nextUri")
	}
	return u.RequestURI(), nil
}

func (s *session) pickCatalog(database string) (string, error) {
	if database != "" {
		return database, nil
	}
	if s.catalog != "" {
		return s.catalog, nil
	}
	return "", errors.New("trino: choose a catalog first")
}

func (s *session) names(ctx context.Context, catalog, sql string) ([]string, error) {
	res, err := s.run(ctx, catalog, "", sql, maxMetadataRows)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(res.Rows))
	for _, r := range res.Rows {
		if len(r) > 0 {
			out = append(out, r[0].Display)
		}
	}
	return out, nil
}

func ident(s string) string   { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }
func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
