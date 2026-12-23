package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/clickhouse"
	"github.com/tawon-app/tawon/engine/internal/driver/elasticsearch"
	"github.com/tawon-app/tawon/engine/internal/driver/mongodb"
	"github.com/tawon-app/tawon/engine/internal/driver/mysql"
	"github.com/tawon-app/tawon/engine/internal/driver/oracle"
	"github.com/tawon-app/tawon/engine/internal/driver/postgres"
	"github.com/tawon-app/tawon/engine/internal/driver/redis"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlserver"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/types"
)

type mcpRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type mcpResponse struct {
	JSONRPC string `json:"jsonrpc"`
	ID      any    `json:"id,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

func main() {
	dataDir := flag.String("data-dir", defaultDataDir(), "Tawon workspace data directory")
	allowWrite := flag.Bool("allow-write", false, "Allow write SQL statements (default: read-only)")
	flag.Parse()

	st, err := store.Open(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tawon-mcp: open store: %v\n", err)
		os.Exit(1)
	}
	defer st.Close()

	reg := driver.NewRegistry()
	reg.Register(sqlite.New())
	reg.Register(postgres.New())
	reg.Register(mysql.New())
	reg.Register(sqlserver.New())
	reg.Register(clickhouse.New())
	reg.Register(oracle.New())
	reg.Register(elasticsearch.New())
	reg.Register(redis.New())
	reg.Register(mongodb.New())

	svc := service.New(reg, st, nil)
	defer svc.Close()

	ctx := context.Background()
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 16*1024*1024)
	enc := json.NewEncoder(os.Stdout)

	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var req mcpRequest
		if err := json.Unmarshal([]byte(line), &req); err != nil {
			continue
		}
		if req.ID == nil {
			continue // notifications require no response
		}
		resp := handleMCP(ctx, svc, req, *allowWrite)
		_ = enc.Encode(resp)
	}
}

func handleMCP(ctx context.Context, svc *service.Service, req mcpRequest, allowWrite bool) mcpResponse {
	ok := func(res any) mcpResponse {
		return mcpResponse{JSONRPC: "2.0", ID: req.ID, Result: res}
	}
	fail := func(code int, msg string) mcpResponse {
		return mcpResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error: &struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}{Code: code, Message: msg},
		}
	}

	switch req.Method {
	case "initialize":
		return ok(map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]string{"name": "tawon-mcp", "version": "0.1.0"},
		})

	case "tools/list":
		return ok(map[string]any{
			"tools": []map[string]any{
				{
					"name":        "list_connections",
					"description": "List saved Tawon database connections.",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
				},
				{
					"name":        "list_tables",
					"description": "List tables in a Tawon connection.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"connection": map[string]any{"type": "string", "description": "Connection name or ID"},
							"database":   map[string]any{"type": "string"},
							"schema":     map[string]any{"type": "string"},
						},
						"required": []string{"connection"},
					},
				},
				{
					"name":        "describe_table",
					"description": "Describe columns, primary keys, indexes, and foreign keys of a table.",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"connection": map[string]any{"type": "string"},
							"database":   map[string]any{"type": "string"},
							"schema":     map[string]any{"type": "string"},
							"table":      map[string]any{"type": "string"},
						},
						"required": []string{"connection", "table"},
					},
				},
				{
					"name":        "execute_query",
					"description": "Execute a SQL query against a Tawon connection (read-only by default).",
					"inputSchema": map[string]any{
						"type": "object",
						"properties": map[string]any{
							"connection": map[string]any{"type": "string"},
							"database":   map[string]any{"type": "string"},
							"sql":        map[string]any{"type": "string"},
							"limit":      map[string]any{"type": "integer"},
						},
						"required": []string{"connection", "sql"},
					},
				},
			},
		})

	case "tools/call":
		var call struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &call); err != nil {
			return fail(-32602, err.Error())
		}
		text, isErr := dispatchTool(ctx, svc, call.Name, call.Arguments, allowWrite)
		return ok(map[string]any{
			"content": []map[string]string{{"type": "text", "text": text}},
			"isError": isErr,
		})

	default:
		return fail(-32601, fmt.Sprintf("unknown method %q", req.Method))
	}
}

func dispatchTool(ctx context.Context, svc *service.Service, name string, args map[string]any, allowWrite bool) (string, bool) {
	strArg := func(k string) string {
		if v, ok := args[k].(string); ok {
			return v
		}
		return ""
	}
	resolveAndConnect := func(q string) (types.ConnectionConfig, error) {
		conns, err := svc.ListConnections(ctx)
		if err != nil {
			return types.ConnectionConfig{}, err
		}
		for _, c := range conns {
			if c.ID == q || strings.EqualFold(c.Name, q) {
				if _, err := svc.Connect(ctx, c); err != nil {
					return types.ConnectionConfig{}, err
				}
				return c, nil
			}
		}
		return types.ConnectionConfig{}, fmt.Errorf("connection %q not found", q)
	}

	switch name {
	case "list_connections":
		conns, err := svc.ListConnections(ctx)
		if err != nil {
			return err.Error(), true
		}
		b, _ := json.MarshalIndent(conns, "", "  ")
		return string(b), false

	case "list_tables":
		cfg, err := resolveAndConnect(strArg("connection"))
		if err != nil {
			return err.Error(), true
		}
		db := strArg("database")
		if db == "" {
			db = cfg.Database
		}
		tables, err := svc.ListTables(ctx, cfg.ID, db, strArg("schema"))
		if err != nil {
			return err.Error(), true
		}
		b, _ := json.MarshalIndent(tables, "", "  ")
		return string(b), false

	case "describe_table":
		cfg, err := resolveAndConnect(strArg("connection"))
		if err != nil {
			return err.Error(), true
		}
		db := strArg("database")
		if db == "" {
			db = cfg.Database
		}
		st, err := svc.GetTableStructure(ctx, cfg.ID, db, strArg("schema"), strArg("table"))
		if err != nil {
			return err.Error(), true
		}
		b, _ := json.MarshalIndent(st, "", "  ")
		return string(b), false

	case "execute_query":
		sqlText := strArg("sql")
		if !allowWrite && dialect.ClassifyRisk(sqlText) != dialect.RiskRead {
			return "Blocked: tawon-mcp is running in read-only mode. Start with --allow-write to permit write statements.", true
		}
		cfg, err := resolveAndConnect(strArg("connection"))
		if err != nil {
			return err.Error(), true
		}
		db := strArg("database")
		if db == "" {
			db = cfg.Database
		}
		lim := 200
		if f, ok := args["limit"].(float64); ok && f > 0 {
			lim = int(f)
		}
		res, err := svc.ExecuteQuery(ctx, types.QueryRequest{
			ConnectionID: cfg.ID,
			Database:     db,
			SQL:          sqlText,
			Limit:        lim,
		})
		if err != nil {
			return err.Error(), true
		}
		b, _ := json.MarshalIndent(res, "", "  ")
		return string(b), false

	default:
		return fmt.Sprintf("unknown tool %q", name), true
	}
}

func defaultDataDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "Tawon")
	}
	return filepath.Join(os.TempDir(), "tawon-data")
}
