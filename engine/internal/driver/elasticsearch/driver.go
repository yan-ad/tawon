package elasticsearch

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Driver implements driver.Driver for Elasticsearch and OpenSearch over HTTP/JSON (zero deps).
type Driver struct{}

func New() *Driver { return &Driver{} }

func (d *Driver) Kind() types.EngineKind { return types.EngineElasticsearch }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.URI), "/")
	if baseURL == "" {
		scheme := "http"
		if cfg.TLS != nil && cfg.TLS.Enabled {
			scheme = "https"
		}
		host := cfg.Host
		if host == "" {
			host = "127.0.0.1"
		}
		port := cfg.Port
		if port == 0 {
			port = 9200
		}
		baseURL = fmt.Sprintf("%s://%s:%d", scheme, host, port)
	}

	transport := &http.Transport{}
	if cfg.TLS != nil && cfg.TLS.SkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	s := &session{
		baseURL:  baseURL,
		username: cfg.Username,
		password: cfg.Password,
		client:   &http.Client{Timeout: 15 * time.Second, Transport: transport},
	}
	if _, err := s.Ping(ctx); err != nil {
		return nil, fmt.Errorf("ping elasticsearch: %w", err)
	}
	return s, nil
}

type session struct {
	baseURL  string
	username string
	password string
	client   *http.Client
}

func (s *session) doRequest(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if s.username != "" {
		req.SetBasicAuth(s.username, s.password)
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("elasticsearch HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (s *session) Ping(ctx context.Context) (string, error) {
	raw, err := s.doRequest(ctx, http.MethodGet, "/", nil)
	if err != nil {
		return "", err
	}
	var info struct {
		ClusterName string `json:"cluster_name"`
		Version     struct {
			Number string `json:"number"`
		} `json:"version"`
	}
	if err := json.Unmarshal(raw, &info); err != nil {
		return "Elasticsearch", nil
	}
	return fmt.Sprintf("Elasticsearch %s (%s)", info.Version.Number, info.ClusterName), nil
}

func (s *session) Close() error {
	s.client.CloseIdleConnections()
	return nil
}

func (s *session) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	return []types.DatabaseInfo{{Name: "indices"}}, nil
}

func (s *session) ListSchemas(_ context.Context, _ string) ([]types.SchemaInfo, error) {
	return []types.SchemaInfo{}, nil
}

func (s *session) ListTables(ctx context.Context, _, _ string) ([]types.TableInfo, error) {
	raw, err := s.doRequest(ctx, http.MethodGet, "/_cat/indices?format=json&s=index", nil)
	if err != nil {
		return nil, err
	}
	var indices []struct {
		Index     string `json:"index"`
		DocsCount string `json:"docs.count"`
		Health    string `json:"health"`
	}
	if err := json.Unmarshal(raw, &indices); err != nil {
		return nil, err
	}
	out := make([]types.TableInfo, 0, len(indices))
	for _, idx := range indices {
		if strings.HasPrefix(idx.Index, ".") {
			continue
		}
		out = append(out, types.TableInfo{
			Name:      idx.Index,
			TableType: "INDEX",
			Comment:   idx.Health,
		})
	}
	return out, nil
}

func (s *session) GetTableStructure(ctx context.Context, database, _, index string) (*types.TableStructure, error) {
	raw, err := s.doRequest(ctx, http.MethodGet, "/"+index+"/_mapping", nil)
	if err != nil {
		return nil, err
	}
	var parsed map[string]struct {
		Mappings struct {
			Properties map[string]struct {
				Type string `json:"type"`
			} `json:"properties"`
		} `json:"mappings"`
	}
	_ = json.Unmarshal(raw, &parsed)

	cols := []types.ColumnInfo{
		{Name: "_id", DataType: "keyword", PrimaryKey: true, OrdinalPosition: 1},
	}
	for _, entry := range parsed {
		keys := make([]string, 0, len(entry.Mappings.Properties))
		for k := range entry.Mappings.Properties {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			cols = append(cols, types.ColumnInfo{
				Name:            k,
				DataType:        entry.Mappings.Properties[k].Type,
				Nullable:        true,
				OrdinalPosition: i + 2,
			})
		}
		break
	}
	return &types.TableStructure{
		Database:    database,
		Table:       index,
		Columns:     cols,
		Indexes:     []types.IndexInfo{},
		ForeignKeys: []types.ForeignKeyInfo{},
		DDL:         string(raw),
	}, nil
}

func (s *session) Query(ctx context.Context, _, _, queryText string, limit int) (*types.QueryResult, error) {
	trimmed := strings.TrimSpace(queryText)
	if limit <= 0 {
		limit = 200
	}
	// Accept either "METHOD /path\n{json}" or a bare JSON search DSL against _search
	method := http.MethodPost
	path := fmt.Sprintf("/_search?size=%d", limit)
	var body []byte

	lines := strings.SplitN(trimmed, "\n", 2)
	firstFields := strings.Fields(lines[0])
	if len(firstFields) == 2 && isHTTPMethod(firstFields[0]) && strings.HasPrefix(firstFields[1], "/") {
		method = strings.ToUpper(firstFields[0])
		path = firstFields[1]
		if len(lines) == 2 {
			body = []byte(strings.TrimSpace(lines[1]))
		}
	} else if strings.HasPrefix(trimmed, "{") {
		body = []byte(trimmed)
	} else {
		// Treat as query_string search
		payload, _ := json.Marshal(map[string]any{
			"size":  limit,
			"query": map[string]any{"query_string": map[string]any{"query": trimmed}},
		})
		body = payload
	}

	raw, err := s.doRequest(ctx, method, path, body)
	if err != nil {
		return nil, err
	}

	// If response looks like a standard _search hits envelope, flatten hits into tabular rows
	var searchResp struct {
		Hits struct {
			Hits []struct {
				Index  string         `json:"_index"`
				ID     string         `json:"_id"`
				Score  *float64       `json:"_score"`
				Source map[string]any `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(raw, &searchResp); err == nil && len(searchResp.Hits.Hits) > 0 {
		rows := make([][]types.CellValue, 0, len(searchResp.Hits.Hits))
		for _, h := range searchResp.Hits.Hits {
			srcBytes, _ := json.Marshal(h.Source)
			rows = append(rows, []types.CellValue{
				driver.ToCellValue(h.Index, "string"),
				driver.ToCellValue(h.ID, "string"),
				driver.ToCellValue(string(srcBytes), "json"),
			})
		}
		return &types.QueryResult{
			Columns: []types.ColumnMeta{
				{Name: "_index", DataType: "keyword"},
				{Name: "_id", DataType: "keyword", PrimaryKey: true},
				{Name: "_source", DataType: "json"},
			},
			Rows:     rows,
			RowCount: len(rows),
		}, nil
	}

	return &types.QueryResult{
		Columns:  []types.ColumnMeta{{Name: "response", DataType: "json"}},
		Rows:     [][]types.CellValue{{driver.ToCellValue(string(raw), "json")}},
		RowCount: 1,
	}, nil
}

func (s *session) ExecBatch(_ context.Context, _, _ string, _ []string) (int64, error) {
	return 0, fmt.Errorf("batch SQL mutations are not supported for Elasticsearch")
}

func (s *session) GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error) {
	ver, _ := s.Ping(ctx)
	metrics := make(map[string]string)

	if raw, err := s.doRequest(ctx, http.MethodGet, "/_cluster/health", nil); err == nil {
		var h struct {
			ClusterName      string `json:"cluster_name"`
			Status           string `json:"status"`
			NumberOfNodes    int    `json:"number_of_nodes"`
			ActiveShards     int    `json:"active_shards"`
			UnassignedShards int    `json:"unassigned_shards"`
		}
		if err := json.Unmarshal(raw, &h); err == nil {
			metrics["Cluster"] = h.ClusterName
			metrics["Status"] = strings.ToUpper(h.Status)
			metrics["Nodes"] = fmt.Sprintf("%d", h.NumberOfNodes)
			metrics["Active Shards"] = fmt.Sprintf("%d", h.ActiveShards)
			metrics["Unassigned Shards"] = fmt.Sprintf("%d", h.UnassignedShards)
		}
	}

	procs := make([]types.ProcessInfo, 0)
	if raw, err := s.doRequest(ctx, http.MethodGet, "/_tasks?detailed=true", nil); err == nil {
		var tResp struct {
			Nodes map[string]struct {
				Name  string `json:"name"`
				Tasks map[string]struct {
					Action             string `json:"action"`
					RunningTimeInNanos int64  `json:"running_time_in_nanos"`
					Description        string `json:"description"`
				} `json:"tasks"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(raw, &tResp); err == nil {
			for _, node := range tResp.Nodes {
				for tid, task := range node.Tasks {
					procs = append(procs, types.ProcessInfo{
						ID:         tid,
						Host:       node.Name,
						State:      task.Action,
						DurationMs: task.RunningTimeInNanos / 1_000_000,
						Query:      task.Description,
					})
				}
			}
		}
	}

	return &types.ServerMonitorSnapshot{
		Engine:        types.EngineElasticsearch,
		ServerVersion: ver,
		Metrics:       metrics,
		Processes:     procs,
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

func (s *session) KillProcess(ctx context.Context, processID string) error {
	tid := strings.TrimSpace(processID)
	if tid == "" {
		return fmt.Errorf("task id is required")
	}
	_, err := s.doRequest(ctx, http.MethodPost, fmt.Sprintf("/_tasks/%s/_cancel", url.PathEscape(tid)), nil)
	return err
}

func isHTTPMethod(m string) bool {
	switch strings.ToUpper(m) {
	case "GET", "POST", "PUT", "DELETE", "HEAD":
		return true
	}
	return false
}
