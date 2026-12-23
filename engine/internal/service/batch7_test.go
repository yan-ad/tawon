package service_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/parquet-go/parquet-go"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestSQLFormatterAndLinter(t *testing.T) {
	svc, _ := setupBatch6Service(t, types.EnvDevelopment, false)

	formatted := svc.FormatSQL("select id, region, revenue from metrics where region = 'from where' and revenue > 100 order by revenue desc limit 10;")
	if !strings.Contains(formatted, "SELECT id,") || !strings.Contains(formatted, "\nFROM metrics") || !strings.Contains(formatted, "'from where'") {
		t.Fatalf("unexpected formatted SQL:\n%s", formatted)
	}

	issues := svc.LintSQL("UPDATE metrics SET revenue = 0; SELECT * FROM metrics; SELECT (1 + 2")
	codes := make(map[string]bool)
	for _, iss := range issues {
		codes[iss.Code] = true
	}
	if !codes["WARN_NO_WHERE"] || !codes["INFO_SELECT_STAR_NO_LIMIT"] || !codes["ERR_UNBALANCED_PARENS"] {
		t.Fatalf("missing expected lint issues: %+v", issues)
	}
}

func TestParseConnectionURIs(t *testing.T) {
	svc, _ := setupBatch6Service(t, types.EnvDevelopment, false)

	cases := []struct {
		uri    string
		engine types.EngineKind
		host   string
		port   int
		tls    bool
	}{
		{"postgres://alice:secret@db.internal:5433/analytics?sslmode=require", types.EnginePostgres, "db.internal", 5433, true},
		{"mysql://root:pass@127.0.0.1:3306/shop", types.EngineMySQL, "127.0.0.1", 3306, false},
		{"rediss://:tok@cache.prod:6380/0", types.EngineRedis, "cache.prod", 6380, true},
		{"mongodb+srv://user:pw@cluster0.example.net/orders", types.EngineMongoDB, "cluster0.example.net", 27017, true},
		{"https://elastic:pw@search.prod:9243", types.EngineElasticsearch, "search.prod", 9243, true},
		{"cockroachdb://root@crdb.local:26257/defaultdb", types.EngineCockroachDB, "crdb.local", 26257, false},
		{"postgresql://u:p@free.aws.cockroachlabs.cloud:26257/defaultdb?sslmode=verify-full", types.EngineCockroachDB, "free.aws.cockroachlabs.cloud", 26257, true},
		{"libsql://shop-me.turso.io?authToken=tok", types.EngineLibSQL, "shop-me.turso.io", 443, true},
		{"libsql://127.0.0.1:8080?tls=0", types.EngineLibSQL, "127.0.0.1", 8080, false},
		{"https://abc.eu.cloud.qdrant.io:6333", types.EngineQdrant, "abc.eu.cloud.qdrant.io", 6333, true},
		{"presto://etl@coordinator/hive", types.EngineTrino, "coordinator", 8080, false},
		{"sqlite:///tmp/local.sqlite", types.EngineSQLite, "", 0, false},
	}

	for _, tc := range cases {
		cfg, err := svc.ParseConnectionURI(tc.uri)
		if err != nil {
			t.Fatalf("ParseConnectionURI(%q): %v", tc.uri, err)
		}
		if cfg.Engine != tc.engine {
			t.Fatalf("URI %q: expected engine %s, got %s", tc.uri, tc.engine, cfg.Engine)
		}
		if tc.host != "" && cfg.Host != tc.host {
			t.Fatalf("URI %q: expected host %s, got %s", tc.uri, tc.host, cfg.Host)
		}
		if tc.port != 0 && cfg.Port != tc.port {
			t.Fatalf("URI %q: expected port %d, got %d", tc.uri, tc.port, cfg.Port)
		}
		gotTLS := cfg.TLS != nil && cfg.TLS.Enabled
		if gotTLS != tc.tls {
			t.Fatalf("URI %q: expected tls=%v, got %v", tc.uri, tc.tls, gotTLS)
		}
	}
}

func TestInspectLocalParquetAndDatabaseUsers(t *testing.T) {
	svc, cfg := setupBatch6Service(t, types.EnvDevelopment, false)
	ctx := context.Background()

	// Users inspector on SQLite
	users, err := svc.ListDatabaseUsers(ctx, cfg.ID)
	if err != nil || len(users) != 1 {
		t.Fatalf("ListDatabaseUsers sqlite: err=%v users=%+v", err, users)
	}

	// Write a real Parquet file and ingest it via InspectLocalFile
	type saleRow struct {
		Region  string  `parquet:"region"`
		Units   int64   `parquet:"units"`
		Revenue float64 `parquet:"revenue"`
	}
	pqPath := filepath.Join(t.TempDir(), "q4_sales.parquet")
	if err := parquet.WriteFile(pqPath, []saleRow{
		{Region: "APAC", Units: 42, Revenue: 1299.50},
		{Region: "EMEA", Units: 19, Revenue: 780.00},
	}); err != nil {
		t.Fatalf("write parquet fixture: %v", err)
	}

	preview, err := svc.InspectLocalFile(ctx, pqPath)
	if err != nil {
		t.Fatalf("InspectLocalFile(.parquet): %v", err)
	}
	if preview.RowCount != 2 || preview.TableName != "q4_sales" {
		t.Fatalf("unexpected parquet preview: %+v", preview)
	}
	qRes, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: preview.Connection.ID,
		SQL:          "SELECT region, SUM(units) AS total_units FROM q4_sales GROUP BY region ORDER BY total_units DESC;",
	})
	if err != nil || qRes.RowCount != 2 {
		t.Fatalf("query parquet scratch table failed: err=%v res=%+v", err, qRes)
	}
}
