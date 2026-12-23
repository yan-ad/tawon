// Package couchdb connects to Apache CouchDB over its HTTP API.
package couchdb

import (
	"context"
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
	allDocs = "_all_docs"
	example = `{"selector": {"type": "order"}, "limit": 50}`
)

// Driver implements driver.Driver for CouchDB. Queries are Mango JSON sent to _find.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineCouchDB }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	c, err := httpapi.New("couchdb", cfg, 5984)
	if err != nil {
		return nil, err
	}
	c.UseBasicAuth()
	s := &session{client: c, defaultDB: strings.TrimSpace(cfg.Database)}
	if _, err := s.Ping(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return s, nil
}

type session struct {
	client    *httpapi.Client
	defaultDB string
}

func (s *session) Close() error { return s.client.Close() }

func (s *session) Ping(ctx context.Context) (string, error) {
	var info struct {
		CouchDB string `json:"couchdb"`
		Version string `json:"version"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/", nil, &info); err != nil {
		return "", err
	}
	if info.CouchDB == "" {
		return "", errors.New("couchdb: the server did not answer like CouchDB")
	}
	return "CouchDB " + info.Version, nil
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	var names []string
	err := s.client.JSON(ctx, http.MethodGet, "/_all_dbs", nil, &names)
	if s.defaultDB != "" && httpapi.HasStatus(err, http.StatusUnauthorized, http.StatusForbidden) {
		// Listing needs an admin; everyone else still gets the configured database.
		return []types.DatabaseInfo{{Name: s.defaultDB}}, nil
	}
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := make([]types.DatabaseInfo, 0, len(names))
	for _, n := range names {
		if strings.HasPrefix(n, "_") {
			continue
		}
		if n == s.defaultDB { // the app opens the first one
			out = append([]types.DatabaseInfo{{Name: n}}, out...)
		} else {
			out = append(out, types.DatabaseInfo{Name: n})
		}
	}
	return out, nil
}

func (s *session) ListSchemas(context.Context, string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(context.Context, string, string) ([]types.TableInfo, error) {
	return []types.TableInfo{{Name: allDocs, TableType: "COLLECTION"}}, nil
}

func (s *session) GetTableStructure(_ context.Context, database, _, table string) (*types.TableStructure, error) {
	return &types.TableStructure{
		Database: database,
		Table:    table,
		Columns: []types.ColumnInfo{
			{Name: "_id", DataType: "string", PrimaryKey: true, OrdinalPosition: 1},
			{Name: "_rev", DataType: "string", OrdinalPosition: 2},
			{Name: "doc", DataType: "json", OrdinalPosition: 3},
		},
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

// BuildTableQuery browses a database. The filter is a Mango selector.
func (s *session) BuildTableQuery(req types.TableDataRequest) (string, error) {
	q := map[string]any{"selector": map[string]any{}, "limit": req.Limit, "skip": max(req.Offset, 0)}
	if req.Limit <= 0 {
		q["limit"] = driver.DefaultRowLimit
	}
	if w := strings.TrimSpace(req.WhereClause); w != "" {
		selector, err := httpapi.ParseObject("couchdb filter", w, `{"type": "order"}`)
		if err != nil {
			return "", err
		}
		q["selector"] = selector
	}
	keys, err := httpapi.ParseOrderBy(req.OrderBy)
	if err != nil {
		return "", err
	}
	if len(keys) > 0 {
		sorts := make([]map[string]string, len(keys))
		for i, k := range keys {
			dir := "asc"
			if k.Desc {
				dir = "desc"
			}
			sorts[i] = map[string]string{k.Column: dir}
		}
		q["sort"] = sorts
	}
	return httpapi.Encode(q)
}

func (s *session) Query(ctx context.Context, database, _, queryText string, limit int) (*types.QueryResult, error) {
	if database == "" {
		database = s.defaultDB
	}
	if database == "" {
		return nil, errors.New("couchdb: choose a database first")
	}
	q, err := httpapi.ParseObject("couchdb", queryText, example)
	if err != nil {
		return nil, err
	}
	if _, ok := q["selector"]; !ok {
		return nil, fmt.Errorf("couchdb: the query needs a selector, for example %s", example)
	}
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	if _, ok := q["limit"]; !ok {
		q["limit"] = limit
	}
	var resp struct {
		Docs    []map[string]any `json:"docs"`
		Warning string           `json:"warning"`
	}
	if err := s.client.JSON(ctx, http.MethodPost, "/"+url.PathEscape(database)+"/_find", q, &resp); err != nil {
		return nil, err
	}
	res := &types.QueryResult{
		Columns: []types.ColumnMeta{
			{Name: "_id", DataType: "string", PrimaryKey: true},
			{Name: "_rev", DataType: "string"},
			{Name: "doc", DataType: "json"},
		},
		HasMore: len(resp.Docs) > limit,
	}
	docs := resp.Docs[:min(limit, len(resp.Docs))]
	res.Rows = make([][]types.CellValue, len(docs))
	for i, d := range docs {
		res.Rows[i] = []types.CellValue{httpapi.Cell(d["_id"], ""), httpapi.Cell(d["_rev"], ""), httpapi.JSONCell(d)}
	}
	res.RowCount = len(res.Rows)
	if resp.Warning != "" {
		res.Warnings = []string{resp.Warning}
	}
	return res, nil
}

func (s *session) ExecBatch(context.Context, string, string, []string) (int64, error) {
	return 0, errors.New("couchdb: editing is not supported")
}
