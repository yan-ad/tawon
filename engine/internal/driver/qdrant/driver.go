// Package qdrant connects to the Qdrant vector database over its REST API.
package qdrant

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
	database = "collections"
	example  = `{"collection": "docs", "query": [0.1, 0.2], "limit": 10}`
)

// Driver implements driver.Driver for Qdrant 1.10 or newer. The password is the API key.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineQdrant }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	c, err := httpapi.New("qdrant", cfg, 6333)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		c.SetHeader("api-key", c.Token)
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

// Ping lists the collections first, because the version endpoint answers without a key.
func (s *session) Ping(ctx context.Context) (string, error) {
	if _, err := s.ListTables(ctx, "", ""); err != nil {
		return "", err
	}
	var info struct {
		Version string `json:"version"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/", nil, &info); err != nil {
		return "Qdrant", nil
	}
	return strings.TrimSpace("Qdrant " + info.Version), nil
}

func (s *session) ListDatabases(context.Context) ([]types.DatabaseInfo, error) {
	return []types.DatabaseInfo{{Name: database}}, nil
}

func (s *session) ListSchemas(context.Context, string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	var resp struct {
		Result struct {
			Collections []struct {
				Name string `json:"name"`
			} `json:"collections"`
		} `json:"result"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/collections", nil, &resp); err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(resp.Result.Collections))
	for _, c := range resp.Result.Collections {
		out = append(out, types.TableInfo{Name: c.Name, TableType: "COLLECTION"})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

func (s *session) GetTableStructure(ctx context.Context, _, _, table string) (*types.TableStructure, error) {
	var resp struct {
		Result struct {
			PayloadSchema map[string]struct {
				DataType string `json:"data_type"`
			} `json:"payload_schema"`
		} `json:"result"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/collections/"+url.PathEscape(table), nil, &resp); err != nil {
		return nil, err
	}
	cols := []types.ColumnInfo{
		{Name: "id", DataType: "point id", PrimaryKey: true, OrdinalPosition: 1},
		{Name: "payload", DataType: "json", Nullable: true, OrdinalPosition: 2},
	}
	names := make([]string, 0, len(resp.Result.PayloadSchema))
	for k := range resp.Result.PayloadSchema {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, n := range names {
		cols = append(cols, types.ColumnInfo{
			Name:            "payload." + n,
			DataType:        resp.Result.PayloadSchema[n].DataType,
			Nullable:        true,
			OrdinalPosition: len(cols) + 1,
		})
	}
	return &types.TableStructure{
		Database:    database,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

// BuildTableQuery browses a collection by point id. The filter is a Qdrant filter object.
func (s *session) BuildTableQuery(req types.TableDataRequest) (string, error) {
	q := map[string]any{"collection": req.Table, "limit": req.Limit, "offset": max(req.Offset, 0)}
	if req.Limit <= 0 {
		q["limit"] = driver.DefaultRowLimit
	}
	if w := strings.TrimSpace(req.WhereClause); w != "" {
		filter, err := httpapi.ParseObject("qdrant filter", w, `{"must": [{"key": "lang", "match": {"value": "id"}}]}`)
		if err != nil {
			return "", err
		}
		q["filter"] = filter
	}
	keys, err := httpapi.ParseOrderBy(req.OrderBy)
	if err != nil {
		return "", err
	}
	if len(keys) > 1 {
		return "", errors.New("qdrant: sort by one payload field at a time")
	}
	if len(keys) == 1 {
		dir := "asc"
		if keys[0].Desc {
			dir = "desc"
		}
		q["query"] = map[string]any{"order_by": map[string]string{"key": strings.TrimPrefix(keys[0].Column, "payload."), "direction": dir}}
	}
	return httpapi.Encode(q)
}

// Query sends the JSON to the collection's query endpoint. Without a "query" it lists points by id.
func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	q, err := httpapi.ParseObject("qdrant", queryText, example)
	if err != nil {
		return nil, err
	}
	collection, _ := q["collection"].(string)
	if collection == "" {
		return nil, fmt.Errorf("qdrant: the query needs a collection, for example %s", example)
	}
	delete(q, "collection")
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	if _, ok := q["limit"]; !ok {
		q["limit"] = limit
	}
	if _, ok := q["with_payload"]; !ok {
		q["with_payload"] = true
	}

	var resp struct {
		Result struct {
			Points []struct {
				ID      any            `json:"id"`
				Score   any            `json:"score"`
				Payload map[string]any `json:"payload"`
				Vector  any            `json:"vector"`
			} `json:"points"`
		} `json:"result"`
	}
	if err := s.client.JSON(ctx, http.MethodPost, "/collections/"+url.PathEscape(collection)+"/points/query", q, &resp); err != nil {
		return nil, err
	}

	_, scored := q["query"]
	_, vectors := q["with_vector"]
	res := &types.QueryResult{
		Columns: []types.ColumnMeta{{Name: "id", DataType: "point id", PrimaryKey: true}},
		HasMore: len(resp.Result.Points) > limit,
	}
	if scored {
		res.Columns = append(res.Columns, types.ColumnMeta{Name: "score", DataType: "float"})
	}
	res.Columns = append(res.Columns, types.ColumnMeta{Name: "payload", DataType: "json", Nullable: true})
	if vectors {
		res.Columns = append(res.Columns, types.ColumnMeta{Name: "vector", DataType: "json", Nullable: true})
	}
	points := resp.Result.Points[:min(limit, len(resp.Result.Points))]
	res.Rows = make([][]types.CellValue, len(points))
	for i, p := range points {
		row := []types.CellValue{httpapi.Cell(p.ID, "")}
		if scored {
			row = append(row, httpapi.Cell(p.Score, ""))
		}
		if p.Payload == nil {
			row = append(row, types.NullCell())
		} else {
			row = append(row, httpapi.JSONCell(p.Payload))
		}
		if vectors {
			row = append(row, httpapi.Cell(p.Vector, ""))
		}
		res.Rows[i] = row
	}
	res.RowCount = len(points)
	return res, nil
}

func (s *session) ExecBatch(context.Context, string, string, []string) (int64, error) {
	return 0, errors.New("qdrant: editing is not supported")
}
