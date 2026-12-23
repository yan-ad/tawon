// Package meilisearch connects to Meilisearch over its REST API.
package meilisearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/httpapi"
	"github.com/tawon-app/tawon/engine/internal/types"
)

const (
	database = "indexes"
	example  = `{"index": "movies", "q": "dune", "filter": "year > 1980"}`
)

// Driver implements driver.Driver for Meilisearch. The password is the API key.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineMeilisearch }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	c, err := httpapi.New("meilisearch", cfg, 7700)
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

type session struct {
	client *httpapi.Client
}

func (s *session) Close() error { return s.client.Close() }

// Ping lists one index to check the key. Reading the version takes a separate permission.
func (s *session) Ping(ctx context.Context) (string, error) {
	if err := s.client.JSON(ctx, http.MethodGet, "/indexes?limit=1", nil, nil); err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"pkgVersion"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/version", nil, &v); err != nil {
		return "Meilisearch", nil
	}
	return "Meilisearch " + v.Version, nil
}

func (s *session) ListDatabases(context.Context) ([]types.DatabaseInfo, error) {
	return []types.DatabaseInfo{{Name: database}}, nil
}

func (s *session) ListSchemas(context.Context, string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	var resp struct {
		Results []struct {
			UID string `json:"uid"`
		} `json:"results"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/indexes?limit=1000", nil, &resp); err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(resp.Results))
	for _, idx := range resp.Results {
		out = append(out, types.TableInfo{Name: idx.UID, TableType: "INDEX"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// GetTableStructure infers the fields from a sample, since indexes have no schema.
func (s *session) GetTableStructure(ctx context.Context, _, _, table string) (*types.TableStructure, error) {
	pk, err := s.primaryKey(ctx, table)
	if err != nil {
		return nil, err
	}
	var sample struct {
		Results []map[string]any `json:"results"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, indexPath(table)+"/documents?limit=50", nil, &sample); err != nil {
		return nil, err
	}
	names := fieldNames(sample.Results, pk)
	cols := make([]types.ColumnInfo, len(names))
	for i, n := range names {
		cols[i] = types.ColumnInfo{Name: n, DataType: jsonType(sample.Results, n), Nullable: n != pk, PrimaryKey: n == pk, OrdinalPosition: i + 1}
	}
	return &types.TableStructure{
		Database:    database,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

func (s *session) primaryKey(ctx context.Context, index string) (string, error) {
	var idx struct {
		PrimaryKey string `json:"primaryKey"`
	}
	err := s.client.JSON(ctx, http.MethodGet, indexPath(index), nil, &idx)
	return idx.PrimaryKey, err
}

// BuildTableQuery browses an index. The filter is a Meilisearch filter expression.
func (s *session) BuildTableQuery(req types.TableDataRequest) (string, error) {
	q := map[string]any{"index": req.Table, "limit": req.Limit, "offset": max(req.Offset, 0)}
	if req.Limit <= 0 {
		q["limit"] = driver.DefaultRowLimit
	}
	if w := strings.TrimSpace(req.WhereClause); w != "" {
		q["filter"] = w
	}
	keys, err := httpapi.ParseOrderBy(req.OrderBy)
	if err != nil {
		return "", err
	}
	if len(keys) > 0 {
		sorts := make([]string, len(keys))
		for i, k := range keys {
			sorts[i] = k.Column + ":asc"
			if k.Desc {
				sorts[i] = k.Column + ":desc"
			}
		}
		q["sort"] = sorts
	}
	return httpapi.Encode(q)
}

// Query sends the JSON to the index's search endpoint. Without search options it reads the
// documents directly, because search never goes past maxTotalHits.
func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	q, err := httpapi.ParseObject("meilisearch", queryText, example)
	if err != nil {
		return nil, err
	}
	index, _ := q["index"].(string)
	if index == "" {
		return nil, fmt.Errorf("meilisearch: the query needs an index, for example %s", example)
	}
	delete(q, "index")
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	if _, ok := q["limit"]; !ok {
		q["limit"] = limit
	}

	path := "/documents/fetch"
	for k := range q {
		if k != "limit" && k != "offset" && k != "filter" && k != "fields" {
			path = "/search"
		}
	}
	var resp struct {
		Hits    []map[string]any `json:"hits"`
		Results []map[string]any `json:"results"`
	}
	if err := s.client.JSON(ctx, http.MethodPost, indexPath(index)+path, q, &resp); err != nil {
		return nil, err
	}
	docs := append(resp.Hits, resp.Results...)
	pk, err := s.primaryKey(ctx, index)
	if err != nil && !httpapi.HasStatus(err, http.StatusForbidden) { // search-only keys cannot read it
		return nil, err
	}
	return toResult(docs, pk, limit), nil
}

func (s *session) ExecBatch(context.Context, string, string, []string) (int64, error) {
	return 0, errors.New("meilisearch: editing is not supported")
}

func indexPath(uid string) string { return "/indexes/" + url.PathEscape(uid) }

// fieldNames returns every field in docs, the primary key first and the rest by name.
func fieldNames(docs []map[string]any, pk string) []string {
	seen := make(map[string]bool)
	names := make([]string, 0)
	for _, d := range docs {
		for k := range d {
			if !seen[k] {
				seen[k] = true
				names = append(names, k)
			}
		}
	}
	sort.Slice(names, func(i, j int) bool {
		if (names[i] == pk) != (names[j] == pk) {
			return names[i] == pk
		}
		return names[i] < names[j]
	})
	return names
}

func jsonType(docs []map[string]any, field string) string {
	for _, d := range docs {
		switch d[field].(type) {
		case string:
			return "string"
		case bool:
			return "boolean"
		case json.Number:
			return "number"
		case []any:
			return "array"
		case map[string]any:
			return "object"
		}
	}
	return "null"
}

func toResult(docs []map[string]any, pk string, limit int) *types.QueryResult {
	res := &types.QueryResult{HasMore: len(docs) > limit}
	docs = docs[:min(limit, len(docs))]
	names := fieldNames(docs, pk)
	res.Columns = make([]types.ColumnMeta, len(names))
	for i, n := range names {
		res.Columns[i] = types.ColumnMeta{Name: n, DataType: jsonType(docs, n), Nullable: n != pk, PrimaryKey: n == pk}
	}
	res.Rows = make([][]types.CellValue, len(docs))
	for i, d := range docs {
		cells := make([]types.CellValue, len(names))
		for j, n := range names {
			cells[j] = httpapi.Cell(d[n], "")
		}
		res.Rows[i] = cells
	}
	res.RowCount = len(docs)
	return res
}
