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
	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "engines":
		engines := svc.ListEngines()
		if *asJSON {
			printJSON(engines)
			return
		}
		for _, e := range engines {
			fmt.Printf("%-14s %-18s port=%-5d category=%s\n", e.Kind, e.Label, e.DefaultPort, e.Category)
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
			ro := ""
			if c.ReadOnly {
				ro = " [RO]"
			}
			fmt.Printf("%-36s %-10s %-6s %s%s\n", c.ID, c.Engine, c.Environment, c.Name, ro)
		}

	case "tables":
		if len(subArgs) < 1 {
			fatalf("usage: tawon-cli tables <connection> [database] [schema]")
		}
		cfg := resolveConnection(ctx, svc, subArgs[0])
		connectOrDie(ctx, svc, cfg)
		dbName := cfg.Database
		schemaName := ""
		if len(subArgs) >= 2 {
			dbName = subArgs[1]
		}
		if len(subArgs) >= 3 {
			schemaName = subArgs[2]
		}
		tables, err := svc.ListTables(ctx, cfg.ID, dbName, schemaName)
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
		fs := flag.NewFlagSet("query", flag.ExitOnError)
		dbFlag := fs.String("db", "", "Target database override")
		schemaFlag := fs.String("schema", "", "Target schema override")
		limitFlag := fs.Int("limit", 1000, "Maximum rows to return")
		readOnlyFlag := fs.Bool("read-only", false, "Force read-only guard for this invocation")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 2 {
			fatalf("usage: tawon-cli query [--db DB] [--limit N] [--read-only] <connection> <sql|@file.sql>")
		}
		cfg := resolveConnection(ctx, svc, rest[0])
		if *readOnlyFlag {
			cfg.ReadOnly = true
		}
		connectOrDie(ctx, svc, cfg)
		sqlText := loadSQLArg(strings.Join(rest[1:], " "))
		dbName := cfg.Database
		if *dbFlag != "" {
			dbName = *dbFlag
		}
		res, err := svc.ExecuteQuery(ctx, types.QueryRequest{
			ConnectionID: cfg.ID,
			Database:     dbName,
			Schema:       *schemaFlag,
			SQL:          sqlText,
			Limit:        *limitFlag,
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

	case "export":
		fs := flag.NewFlagSet("export", flag.ExitOnError)
		outPath := fs.String("out", "", "Output file path")
		format := fs.String("format", "csv", "Export format: csv|json|ndjson|sql|markdown|xlsx")
		table := fs.String("table", "", "Table name to export")
		sqlFlag := fs.String("sql", "", "SQL query to export (or @file.sql)")
		dbFlag := fs.String("db", "", "Database name")
		schemaFlag := fs.String("schema", "", "Schema name")
		limitFlag := fs.Int("limit", 50000, "Max rows")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 1 || *outPath == "" {
			fatalf("usage: tawon-cli export --out <file> [--format csv|json|ndjson|sql|markdown|xlsx] [--table T | --sql Q] <connection>")
		}
		cfg := resolveConnection(ctx, svc, rest[0])
		connectOrDie(ctx, svc, cfg)
		dbName := cfg.Database
		if *dbFlag != "" {
			dbName = *dbFlag
		}
		res, err := svc.ExportQuery(ctx, types.ExportQueryRequest{
			ConnectionID: cfg.ID,
			Database:     dbName,
			Schema:       *schemaFlag,
			Table:        *table,
			SQL:          loadSQLArg(*sqlFlag),
			Format:       *format,
			OutputPath:   *outPath,
			Limit:        *limitFlag,
		})
		if err != nil {
			fatalf("export: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		fmt.Printf("Exported %d rows (%d bytes) to %s in %dms\n", res.RowCount, res.BytesWritten, res.OutputPath, res.DurationMs)

	case "dump":
		fs := flag.NewFlagSet("dump", flag.ExitOnError)
		outPath := fs.String("out", "", "Output .sql or .sql.gz path")
		dbFlag := fs.String("db", "", "Database name")
		schemaFlag := fs.String("schema", "", "Schema name")
		gzipFlag := fs.Bool("gzip", false, "Compress dump with gzip")
		ddlOnly := fs.Bool("ddl-only", false, "Export DDL only")
		dataOnly := fs.Bool("data-only", false, "Export data INSERTs only")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 1 || *outPath == "" {
			fatalf("usage: tawon-cli dump --out <file.sql[.gz]> [--db DB] [--gzip] [--ddl-only|--data-only] <connection>")
		}
		cfg := resolveConnection(ctx, svc, rest[0])
		connectOrDie(ctx, svc, cfg)
		dbName := cfg.Database
		if *dbFlag != "" {
			dbName = *dbFlag
		}
		res, err := svc.DumpDatabase(ctx, types.DumpDatabaseRequest{
			ConnectionID: cfg.ID,
			Database:     dbName,
			Schema:       *schemaFlag,
			IncludeDDL:   !*dataOnly,
			IncludeData:  !*ddlOnly,
			Gzip:         *gzipFlag,
			OutputPath:   *outPath,
		})
		if err != nil {
			fatalf("dump: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		fmt.Printf("Dumped %d tables (%d rows, %d bytes) to %s in %dms\n", res.TableCount, res.RowCount, res.BytesWritten, res.OutputPath, res.DurationMs)

	case "restore":
		fs := flag.NewFlagSet("restore", flag.ExitOnError)
		inPath := fs.String("in", "", "Input .sql or .sql.gz file")
		dbFlag := fs.String("db", "", "Target database")
		schemaFlag := fs.String("schema", "", "Target schema")
		stopOnErr := fs.Bool("stop-on-error", true, "Abort on first statement error")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 1 || *inPath == "" {
			fatalf("usage: tawon-cli restore --in <file.sql[.gz]> [--db DB] [--stop-on-error] <connection>")
		}
		cfg := resolveConnection(ctx, svc, rest[0])
		connectOrDie(ctx, svc, cfg)
		dbName := cfg.Database
		if *dbFlag != "" {
			dbName = *dbFlag
		}
		res, err := svc.RestoreDatabase(ctx, types.RestoreDatabaseRequest{
			ConnectionID: cfg.ID,
			Database:     dbName,
			Schema:       *schemaFlag,
			FilePath:     *inPath,
			StopOnError:  *stopOnErr,
		})
		if err != nil {
			fatalf("restore: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		fmt.Printf("Restored %d statements (%d failed) from %s in %dms\n", res.ExecutedStatements, res.FailedStatements, res.FilePath, res.DurationMs)

	case "diff":
		fs := flag.NewFlagSet("diff", flag.ExitOnError)
		srcDB := fs.String("src-db", "", "Source database")
		srcSchema := fs.String("src-schema", "", "Source schema")
		dstDB := fs.String("dst-db", "", "Target database")
		dstSchema := fs.String("dst-schema", "", "Target schema")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 2 {
			fatalf("usage: tawon-cli diff [--src-db DB] [--dst-db DB] <src-connection> <dst-connection>")
		}
		srcCfg := resolveConnection(ctx, svc, rest[0])
		dstCfg := resolveConnection(ctx, svc, rest[1])
		connectOrDie(ctx, svc, srcCfg)
		if dstCfg.ID != srcCfg.ID {
			connectOrDie(ctx, svc, dstCfg)
		}
		sDB := srcCfg.Database
		if *srcDB != "" {
			sDB = *srcDB
		}
		dDB := dstCfg.Database
		if *dstDB != "" {
			dDB = *dstDB
		}
		res, err := svc.DiffSchemas(ctx, types.SchemaDiffRequest{
			Source: types.SchemaDiffTarget{ConnectionID: srcCfg.ID, Database: sDB, Schema: *srcSchema},
			Target: types.SchemaDiffTarget{ConnectionID: dstCfg.ID, Database: dDB, Schema: *dstSchema},
		})
		if err != nil {
			fatalf("schema diff: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		fmt.Println(res.Summary)
		for _, item := range res.Tables {
			fmt.Printf("[%s] %s\n", item.Change, item.TableName)
		}
		if len(res.MigrationSQL) > 0 {
			fmt.Println("\n-- Migration SQL:")
			for _, stmt := range res.MigrationSQL {
				fmt.Println(stmt)
			}
		}

	case "data-compare":
		fs := flag.NewFlagSet("data-compare", flag.ExitOnError)
		limitFlag := fs.Int("limit", 5000, "Max rows per table")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 4 {
			fatalf("usage: tawon-cli data-compare [--limit N] <src-conn> <src-table> <dst-conn> <dst-table>")
		}
		srcCfg := resolveConnection(ctx, svc, rest[0])
		dstCfg := resolveConnection(ctx, svc, rest[2])
		connectOrDie(ctx, svc, srcCfg)
		if dstCfg.ID != srcCfg.ID {
			connectOrDie(ctx, svc, dstCfg)
		}
		res, err := svc.CompareTableData(ctx, types.DataCompareRequest{
			Source:      types.SchemaDiffTarget{ConnectionID: srcCfg.ID, Database: srcCfg.Database},
			SourceTable: rest[1],
			Target:      types.SchemaDiffTarget{ConnectionID: dstCfg.ID, Database: dstCfg.Database},
			TargetTable: rest[3],
			Limit:       *limitFlag,
		})
		if err != nil {
			fatalf("data compare: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		fmt.Println(res.Summary)
		for _, stmt := range res.SyncSQL {
			fmt.Println(stmt)
		}

	case "docs":
		fs := flag.NewFlagSet("docs", flag.ExitOnError)
		format := fs.String("format", "markdown", "Output format: markdown|html")
		dbFlag := fs.String("db", "", "Database name")
		schemaFlag := fs.String("schema", "", "Schema name")
		outPath := fs.String("out", "", "Optional file path to save docs")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 1 {
			fatalf("usage: tawon-cli docs [--format markdown|html] [--db DB] [--out FILE] <connection>")
		}
		cfg := resolveConnection(ctx, svc, rest[0])
		connectOrDie(ctx, svc, cfg)
		dbName := cfg.Database
		if *dbFlag != "" {
			dbName = *dbFlag
		}
		res, err := svc.GenerateSchemaDocs(ctx, types.SchemaDocRequest{
			ConnectionID: cfg.ID,
			Database:     dbName,
			Schema:       *schemaFlag,
			Format:       *format,
			OutputPath:   *outPath,
		})
		if err != nil {
			fatalf("docs: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		if res.OutputPath != "" {
			fmt.Printf("Generated %s docs for %d tables at %s (%dms)\n", res.Format, res.TableCount, res.OutputPath, res.DurationMs)
		} else {
			fmt.Println(res.Content)
		}

	case "lint":
		if len(subArgs) < 1 {
			fatalf("usage: tawon-cli lint <sql|@file.sql>")
		}
		issues := svc.LintSQL(loadSQLArg(strings.Join(subArgs, " ")))
		if *asJSON {
			printJSON(issues)
			return
		}
		if len(issues) == 0 {
			fmt.Println("No lint issues found.")
			return
		}
		for _, iss := range issues {
			fmt.Printf("line %d [%s/%s] %s\n", iss.Line, iss.Severity, iss.Code, iss.Message)
		}

	case "format":
		if len(subArgs) < 1 {
			fatalf("usage: tawon-cli format <sql|@file.sql>")
		}
		formatted := svc.FormatSQL(loadSQLArg(strings.Join(subArgs, " ")))
		if *asJSON {
			printJSON(map[string]string{"sql": formatted})
			return
		}
		fmt.Println(formatted)

	case "lineage":
		if len(subArgs) < 1 {
			fatalf("usage: tawon-cli lineage <sql|@file.sql>")
		}
		graph := svc.AnalyzeLineage(loadSQLArg(strings.Join(subArgs, " ")))
		if *asJSON {
			printJSON(graph)
			return
		}
		for _, e := range graph.Edges {
			fmt.Printf("%s.%s -> %s.%s [%s]\n", e.SourceNode, e.SourceColumn, e.TargetNode, e.TargetColumn, e.Transform)
		}

	case "benchmark":
		fs := flag.NewFlagSet("benchmark", flag.ExitOnError)
		compareSQL := fs.String("compare", "", "Optional second SQL query for A/B comparison")
		iterations := fs.Int("iterations", 10, "Number of measured runs")
		warmup := fs.Int("warmup", 1, "Warmup runs")
		dbFlag := fs.String("db", "", "Database name")
		_ = fs.Parse(subArgs)
		rest := fs.Args()
		if len(rest) < 2 {
			fatalf("usage: tawon-cli benchmark [--compare SQL_B] [--iterations N] <connection> <sql|@file.sql>")
		}
		cfg := resolveConnection(ctx, svc, rest[0])
		connectOrDie(ctx, svc, cfg)
		dbName := cfg.Database
		if *dbFlag != "" {
			dbName = *dbFlag
		}
		res, err := svc.BenchmarkQuery(ctx, types.BenchmarkRequest{
			ConnectionID: cfg.ID,
			Database:     dbName,
			SQL:          loadSQLArg(strings.Join(rest[1:], " ")),
			CompareSQL:   loadSQLArg(*compareSQL),
			Iterations:   *iterations,
			Warmup:       *warmup,
		})
		if err != nil {
			fatalf("benchmark: %v", err)
		}
		if *asJSON {
			printJSON(res)
			return
		}
		fmt.Printf("Query A (%d runs): avg=%.2fms p50=%.2fms p95=%.2fms min=%.2fms max=%.2fms\n",
			res.Primary.Iterations, res.Primary.AvgMs, res.Primary.P50Ms, res.Primary.P95Ms, res.Primary.MinMs, res.Primary.MaxMs)
		if res.Comparison != nil {
			fmt.Printf("Query B (%d runs): avg=%.2fms p50=%.2fms p95=%.2fms min=%.2fms max=%.2fms (winner: %s)\n",
				res.Comparison.Iterations, res.Comparison.AvgMs, res.Comparison.P50Ms, res.Comparison.P95Ms, res.Comparison.MinMs, res.Comparison.MaxMs, res.Winner)
		}

	default:
		printUsage()
		os.Exit(1)
	}
}

func connectOrDie(ctx context.Context, svc *service.Service, cfg types.ConnectionConfig) {
	if _, err := svc.Connect(ctx, cfg); err != nil {
		fatalf("connect %q: %v", cfg.Name, err)
	}
}

func loadSQLArg(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.HasPrefix(trimmed, "@") && len(trimmed) > 1 {
		b, err := os.ReadFile(trimmed[1:])
		if err != nil {
			fatalf("read sql file %q: %v", trimmed[1:], err)
		}
		return string(b)
	}
	return trimmed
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
	fmt.Fprintln(os.Stderr, `Tawon CLI — Database Management & Automation Toolkit

Usage:
  tawon-cli [--json] [--data-dir DIR] <command> [flags] [args]

Commands:
  engines                                       List registered database engines
  connections                                   List saved workspace connections
  tables <conn> [db] [schema]                   List tables in a connection
  query [--db DB] [--limit N] [--read-only] <conn> <sql|@file>
  export --out FILE [--format csv|json|ndjson|sql|markdown|xlsx] [--table T|--sql Q] <conn>
  dump --out FILE [--db DB] [--gzip] [--ddl-only|--data-only] <conn>
  restore --in FILE [--db DB] [--stop-on-error] <conn>
  diff [--src-db DB] [--dst-db DB] <src-conn> <dst-conn>
  data-compare [--keys c1,c2] [--include-deletes] <src-conn> <src-table> <dst-conn> <dst-table>
  docs [--format markdown|html] [--db DB] [--out FILE] <conn>
  lint <sql|@file>                              Run static SQL linter
  format <sql|@file>                            Format SQL using Tawon tokenizer
  lineage <sql|@file>                           Analyze column-level SQL lineage
  benchmark [--compare SQL_B] [--iterations N] <conn> <sql|@file>`)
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
