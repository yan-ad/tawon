package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

func main() {
	dataDir := flag.String("data-dir", defaultDataDir(), "Tawon workspace data directory")
	asJSON := flag.Bool("json", false, "Emit structured JSON output")
	flag.Parse()

	args := flag.Args()
	if len(args) == 0 {
		printUsage()
		os.Exit(1)
	}

	st, err := store.Open(*dataDir)
	if err != nil {
		fatalf("open store: %v", err)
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
	switch args[0] {
	case "engines":
		engines := svc.ListEngines()
		if *asJSON {
			printJSON(engines)
			return
		}
		for _, e := range engines {
			fmt.Printf("%-12s %-18s port=%-5d category=%s\n", e.Kind, e.Label, e.DefaultPort, e.Category)
		}

	case "connections":
		conns, err := svc.ListConnections(ctx)
		if err != nil {
			fatalf("list connections: %v", err)
		}
		if *asJSON {
			printJSON(conns)
			return
		}
		for _, c := range conns {
			fmt.Printf("%-36s %-10s %s\n", c.ID, c.Engine, c.Name)
		}

	case "tables":
		if len(args) < 2 {
			fatalf("usage: tawon-cli tables <connection-name-or-id> [database]")
		}
		cfg := resolveConnection(ctx, svc, args[1])
		if _, err := svc.Connect(ctx, cfg); err != nil {
			fatalf("connect: %v", err)
		}
		dbName := cfg.Database
		if len(args) >= 3 {
			dbName = args[2]
		}
		tables, err := svc.ListTables(ctx, cfg.ID, dbName, "")
		if err != nil {
			fatalf("list tables: %v", err)
		}
		if *asJSON {
			printJSON(tables)
			return
		}
		for _, t := range tables {
			fmt.Printf("%-10s %s\n", t.TableType, t.Name)
		}

	case "query":
		if len(args) < 3 {
			fatalf("usage: tawon-cli query <connection-name-or-id> <sql>")
		}
		cfg := resolveConnection(ctx, svc, args[1])
		if _, err := svc.Connect(ctx, cfg); err != nil {
			fatalf("connect: %v", err)
		}
		res, err := svc.ExecuteQuery(ctx, types.QueryRequest{
			ConnectionID: cfg.ID,
			Database:     cfg.Database,
			SQL:          strings.Join(args[2:], " "),
			Limit:        1000,
		})
		if err != nil {
			fatalf("query error: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		headers := make([]string, len(res.Columns))
		for i, col := range res.Columns {
			headers[i] = col.Name
		}
		fmt.Println(strings.Join(headers, "\t"))
		for _, row := range res.Rows {
			vals := make([]string, len(row))
			for i, cell := range row {
				vals[i] = cell.Display
			}
			fmt.Println(strings.Join(vals, "\t"))
		}

	default:
		printUsage()
		os.Exit(1)
	}
}

func resolveConnection(ctx context.Context, svc *service.Service, query string) types.ConnectionConfig {
	conns, err := svc.ListConnections(ctx)
	if err != nil {
		fatalf("list connections: %v", err)
	}
	for _, c := range conns {
		if c.ID == query || strings.EqualFold(c.Name, query) {
			return c
		}
	}
	fatalf("connection %q not found", query)
	return types.ConnectionConfig{}
}

func printJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `Tawon CLI

Usage:
  tawon-cli [--json] engines
  tawon-cli [--json] connections
  tawon-cli [--json] tables <connection> [database]
  tawon-cli [--json] query <connection> "<sql>"`)
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "error: "+format+"\n", args...)
	os.Exit(1)
}

func defaultDataDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, "Library", "Application Support", "Tawon")
	}
	return filepath.Join(os.TempDir(), "tawon-data")
}
