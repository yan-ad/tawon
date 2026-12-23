// Package influxdb connects to InfluxDB 2 over its HTTP API. Queries are Flux.
package influxdb

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/httpapi"
	"github.com/tawon-app/tawon/engine/internal/types"
)

const (
	bucketPage = 100
	maxNames   = 10_000
	// browseRange matches the default window of Flux's schema functions, which list the measurements.
	browseRange = "-30d"
)

// Driver implements driver.Driver for InfluxDB 2.
// Username is the organization, Password an API token and Database the default bucket.
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineInfluxDB }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	c, err := httpapi.New("influxdb", cfg, 8086)
	if err != nil {
		return nil, err
	}
	if c.Token != "" {
		c.SetHeader("Authorization", "Token "+c.Token)
	}
	s := &session{client: c, org: c.User, bucket: strings.TrimSpace(cfg.Database)}
	if _, err := s.Ping(ctx); err != nil {
		_ = c.Close()
		return nil, err
	}
	return s, nil
}

type session struct {
	client *httpapi.Client
	org    string
	bucket string
}

func (s *session) Close() error { return s.client.Close() }

// Ping lists buckets to check the token, because /health answers without one.
func (s *session) Ping(ctx context.Context) (string, error) {
	if _, err := s.buckets(ctx, 1, 0); err != nil {
		return "", err
	}
	var h struct {
		Version string `json:"version"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/health", nil, &h); err != nil {
		return "InfluxDB", nil // InfluxDB Cloud has no version to report
	}
	return strings.TrimSpace("InfluxDB " + h.Version), nil
}

func (s *session) buckets(ctx context.Context, limit, offset int) ([]string, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}, "offset": {strconv.Itoa(offset)}}
	if s.org != "" {
		q.Set("org", s.org)
	}
	var resp struct {
		Buckets []struct {
			Name string `json:"name"`
		} `json:"buckets"`
	}
	if err := s.client.JSON(ctx, http.MethodGet, "/api/v2/buckets?"+q.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	names := make([]string, len(resp.Buckets))
	for i, b := range resp.Buckets {
		names[i] = b.Name
	}
	return names, nil
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	out := make([]types.DatabaseInfo, 0)
	for offset := 0; offset < maxNames; offset += bucketPage {
		names, err := s.buckets(ctx, bucketPage, offset)
		if err != nil {
			return nil, err
		}
		for _, n := range names {
			switch {
			case strings.HasPrefix(n, "_"):
			case n == s.bucket: // the app opens the first one
				out = append([]types.DatabaseInfo{{Name: n}}, out...)
			default:
				out = append(out, types.DatabaseInfo{Name: n})
			}
		}
		if len(names) < bucketPage {
			break
		}
	}
	return out, nil
}

func (s *session) ListSchemas(context.Context, string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, database, _ string) ([]types.TableInfo, error) {
	bucket, err := s.pickBucket(database)
	if err != nil {
		return nil, err
	}
	names, err := s.schemaValues(ctx, "measurements(bucket: "+fluxString(bucket)+")")
	if err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(names))
	for _, n := range names {
		out = append(out, types.TableInfo{Name: n, TableType: "MEASUREMENT"})
	}
	return out, nil
}

func (s *session) GetTableStructure(ctx context.Context, database, _, table string) (*types.TableStructure, error) {
	bucket, err := s.pickBucket(database)
	if err != nil {
		return nil, err
	}
	args := "(bucket: " + fluxString(bucket) + ", measurement: " + fluxString(table) + ")"
	tags, err := s.schemaValues(ctx, "measurementTagKeys"+args)
	if err != nil {
		return nil, err
	}
	fields, err := s.schemaValues(ctx, "measurementFieldKeys"+args)
	if err != nil {
		return nil, err
	}
	cols := []types.ColumnInfo{{Name: "_time", DataType: "time", OrdinalPosition: 1}}
	add := func(name, kind string) {
		cols = append(cols, types.ColumnInfo{Name: name, DataType: kind, Nullable: true, OrdinalPosition: len(cols) + 1})
	}
	for _, t := range tags {
		if !strings.HasPrefix(t, "_") {
			add(t, "tag")
		}
	}
	for _, f := range fields {
		add(f, "field")
	}
	return &types.TableStructure{
		Database:    bucket,
		Table:       table,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
	}, nil
}

// BuildTableQuery shows a measurement with one column per field, newest first.
// The filter is a Flux predicate such as r.host == "web-1".
func (s *session) BuildTableQuery(req types.TableDataRequest) (string, error) {
	bucket, err := s.pickBucket(req.Database)
	if err != nil {
		return "", err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	keys, err := httpapi.ParseOrderBy(req.OrderBy)
	if err != nil {
		return "", err
	}
	columns, desc := []string{fluxString("_time")}, true
	if len(keys) > 0 {
		columns, desc = nil, keys[0].Desc
		for _, k := range keys {
			if k.Desc != desc {
				return "", errors.New("influxdb: sort every column in the same direction")
			}
			columns = append(columns, fluxString(k.Column))
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "from(bucket: %s)\n", fluxString(bucket))
	fmt.Fprintf(&b, "  |> range(start: %s)\n", browseRange)
	fmt.Fprintf(&b, "  |> filter(fn: (r) => r._measurement == %s)\n", fluxString(req.Table))
	b.WriteString("  |> pivot(rowKey: [\"_time\"], columnKey: [\"_field\"], valueColumn: \"_value\")\n")
	b.WriteString("  |> drop(columns: [\"_start\", \"_stop\", \"_measurement\"])\n")
	b.WriteString("  |> group()\n")
	if w := strings.TrimSpace(req.WhereClause); w != "" {
		fmt.Fprintf(&b, "  |> filter(fn: (r) => %s)\n", w)
	}
	fmt.Fprintf(&b, "  |> sort(columns: [%s], desc: %t)\n", strings.Join(columns, ", "), desc)
	fmt.Fprintf(&b, "  |> limit(n: %d, offset: %d)", limit, max(req.Offset, 0))
	return b.String(), nil
}

func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	if limit <= 0 {
		limit = driver.DefaultRowLimit
	}
	body, err := json.Marshal(map[string]any{
		"type":  "flux",
		"query": queryText,
		"dialect": map[string]any{
			"header":      true,
			"annotations": []string{"datatype", "default"},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("influxdb: encode query: %w", err)
	}
	path := "/api/v2/query"
	if s.org != "" {
		path += "?" + url.Values{"org": {s.org}}.Encode()
	}
	raw, err := s.client.Do(ctx, http.MethodPost, path, http.Header{"Content-Type": {"application/json"}, "Accept": {"application/csv"}}, body)
	if err != nil {
		return nil, err
	}
	return parseCSV(raw, limit)
}

func (s *session) ExecBatch(context.Context, string, string, []string) (int64, error) {
	return 0, errors.New("influxdb: editing is not supported")
}

func (s *session) pickBucket(database string) (string, error) {
	if database != "" {
		return database, nil
	}
	if s.bucket != "" {
		return s.bucket, nil
	}
	return "", errors.New("influxdb: choose a bucket first")
}

func (s *session) schemaValues(ctx context.Context, call string) ([]string, error) {
	res, err := s.Query(ctx, "", "", "import \"influxdata/influxdb/schema\"\n\nschema."+call, maxNames)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(res.Rows))
	for i, c := range res.Columns {
		if c.Name == "_value" {
			for _, r := range res.Rows {
				out = append(out, r[i].Display)
			}
		}
	}
	return out, nil
}

// fluxString quotes s as a Flux string, including the ${ that would start an interpolation.
func fluxString(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "${", `\${`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s) + `"`
}

// parseCSV reads Flux's annotated CSV. A response holds several tables, and each block that
// starts with a #datatype row has its own columns, so they are merged by name.
func parseCSV(raw []byte, limit int) (*types.QueryResult, error) {
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1

	res := &types.QueryResult{Columns: []types.ColumnMeta{}, Rows: [][]types.CellValue{}}
	index := make(map[string]int)
	var (
		kinds, defaults []string
		target          []int // result column for each CSV column, -1 to skip
		needHeader      = true
		isError         bool
	)
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("influxdb: read result: %w", err)
		}
		switch rec[0] {
		case "#datatype":
			kinds, defaults, needHeader = rec, nil, true
			continue
		case "#default":
			defaults = rec
			continue
		case "#group":
			continue
		}
		if needHeader {
			needHeader = false
			isError = len(rec) > 1 && rec[1] == "error"
			target = make([]int, len(rec))
			for i, name := range rec {
				target[i] = -1
				if i == 0 || name == "result" || name == "table" {
					continue
				}
				at, ok := index[name]
				if !ok {
					at = len(res.Columns)
					index[name] = at
					res.Columns = append(res.Columns, types.ColumnMeta{Name: name, DataType: field(kinds, i), Nullable: true})
				}
				target[i] = at
			}
			continue
		}
		if isError { // the query failed after the response had started
			return nil, fmt.Errorf("influxdb: %s", field(rec, 1))
		}
		if len(res.Rows) == limit {
			res.HasMore = true
			break
		}
		row := make([]types.CellValue, len(res.Columns))
		for i := range row {
			row[i] = types.NullCell()
		}
		for i, at := range target {
			if at < 0 {
				continue
			}
			text := field(rec, i)
			if text == "" {
				text = field(defaults, i)
			}
			if text != "" {
				row[at] = cell(text, field(kinds, i))
			}
		}
		res.Rows = append(res.Rows, row)
	}
	// Later blocks can add columns that earlier rows do not have.
	for i, row := range res.Rows {
		for len(row) < len(res.Columns) {
			row = append(row, types.NullCell())
		}
		res.Rows[i] = row
	}
	res.RowCount = len(res.Rows)
	return res, nil
}

func field(rec []string, i int) string {
	if i < len(rec) {
		return rec[i]
	}
	return ""
}

func cell(text, kind string) types.CellValue {
	switch {
	case kind == "long" || kind == "unsignedLong":
		return httpapi.Cell(json.Number(text), kind)
	case kind == "double":
		if f, err := strconv.ParseFloat(text, 64); err == nil {
			return driver.ToCellValue(f, kind)
		}
	case kind == "boolean":
		return driver.ToCellValue(text == "true", kind)
	case strings.HasPrefix(kind, "dateTime"):
		return types.CellValue{Kind: types.CellTimestamp, Display: text, Raw: text}
	}
	return driver.ToCellValue(text, kind)
}
