package service_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/types"
)

func setupBatch5Service(t *testing.T, readOnly bool) (*service.Service, types.ConnectionConfig, string) {
	t.Helper()
	tmpDir := t.TempDir()
	st, err := store.Open(filepath.Join(tmpDir, "workspace"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	reg := driver.NewRegistry()
	reg.Register(sqlite.New())
	svc := service.New(reg, st, nil)
	t.Cleanup(svc.Close)

	ctx := context.Background()
	dbPath := filepath.Join(tmpDir, "b5.sqlite")

	// Seed with writable connection first
	seedCfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Batch5 Seed",
		Engine:   types.EngineSQLite,
		FilePath: dbPath,
	})
	if err != nil {
		t.Fatalf("save seed conn: %v", err)
	}
	if _, err := svc.Connect(ctx, seedCfg); err != nil {
		t.Fatalf("connect seed: %v", err)
	}
	seedSQL := `
CREATE TABLE orgs (id INTEGER PRIMARY KEY, name TEXT NOT NULL, country TEXT);
CREATE TABLE members (
    id INTEGER PRIMARY KEY,
    org_id INTEGER NOT NULL REFERENCES orgs(id),
    full_name TEXT NOT NULL,
    email TEXT NOT NULL,
    status TEXT NOT NULL,
    balance REAL
);
INSERT INTO orgs (id, name, country) VALUES (10, 'Acme Corp', 'US'), (20, 'Nusantara Labs', 'ID');
`
	if _, err := svc.ExecuteScript(ctx, types.QueryRequest{
		ConnectionID: seedCfg.ID,
		SQL:          seedSQL,
		AllowWrite:   true,
	}); err != nil {
		t.Fatalf("seed script: %v", err)
	}
	_ = svc.Disconnect(seedCfg.ID)

	cfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Batch5 SQLite",
		Engine:   types.EngineSQLite,
		FilePath: dbPath,
		Folder:   "Analytics",
		ReadOnly: readOnly,
	})
	if err != nil {
		t.Fatalf("save conn: %v", err)
	}
	if _, err := svc.Connect(ctx, cfg); err != nil {
		t.Fatalf("connect: %v", err)
	}
	return svc, cfg, tmpDir
}

func TestGenerateMockDataWithForeignKeys(t *testing.T) {
	svc, cfg, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	// Dry-run preview
	dry, err := svc.GenerateMockData(ctx, types.MockDataRequest{
		ConnectionID: cfg.ID,
		Table:        "members",
		RowCount:     5,
		Seed:         42,
		DryRun:       true,
	})
	if err != nil {
		t.Fatalf("dry-run mock: %v", err)
	}
	if len(dry.PreviewSQL) != 5 || dry.ReferencedFKs != 1 {
		t.Fatalf("unexpected dry-run result: %+v", dry)
	}

	// Real insert
	res, err := svc.GenerateMockData(ctx, types.MockDataRequest{
		ConnectionID: cfg.ID,
		Table:        "members",
		RowCount:     15,
		Seed:         42,
	})
	if err != nil {
		t.Fatalf("GenerateMockData: %v", err)
	}
	if res.InsertedRows != 15 || res.ReferencedFKs != 1 {
		t.Fatalf("unexpected insert summary: %+v", res)
	}

	stats, err := svc.GetTableStats(ctx, cfg.ID, "main", "", "members")
	if err != nil {
		t.Fatalf("GetTableStats: %v", err)
	}
	if stats.ExactRows != 15 || stats.FKCount != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestVisualSQLBuilderAndParameters(t *testing.T) {
	svc, cfg, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	built, err := svc.BuildVisualSQL(ctx, types.VisualQuerySpec{
		ConnectionID: cfg.ID,
		BaseTable:    "orgs",
		Columns: []types.VisualQueryColumn{
			{Table: "orgs", Column: "name", Alias: "org_name"},
			{Table: "members", Column: "id", Aggregate: "COUNT", Alias: "member_count"},
		},
		Joins: []types.VisualQueryJoin{
			{JoinType: "LEFT", LeftTable: "orgs", LeftColumn: "id", RightTable: "members", RightColumn: "org_id"},
		},
		Filters: []types.VisualQueryFilter{
			{Table: "orgs", Column: "country", Operator: "=", Value: "US"},
		},
		GroupBy: []string{"orgs.name"},
		Orders: []types.VisualQueryOrder{
			{Table: "orgs", Column: "name", Direction: "ASC"},
		},
		Limit: 50,
	})
	if err != nil {
		t.Fatalf("BuildVisualSQL: %v", err)
	}
	// Execute generated SQL directly against SQLite to prove it is valid!
	qRes, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL:          built.SQL,
	})
	if err != nil {
		t.Fatalf("execute visual SQL failed (%s): %v", built.SQL, err)
	}
	if qRes.RowCount != 1 {
		t.Fatalf("expected 1 US org row, got %d (SQL: %s)", qRes.RowCount, built.SQL)
	}

	// Parameter extraction & substitution (must ignore string literals, comments, and ::casts)
	rawSQL := `
-- ignore :commented_param
SELECT id::text, name FROM orgs
WHERE country = :country AND id >= {{min_id}} AND name != 'literal :not_a_param'
`
	params := svc.ExtractQueryParams(rawSQL)
	if len(params) != 2 || params[0].Name != "country" || params[1].Name != "min_id" {
		t.Fatalf("unexpected extracted params: %+v", params)
	}
	sub, err := svc.SubstituteQueryParams(types.SubstituteParamsRequest{
		ConnectionID: cfg.ID,
		SQL:          rawSQL,
		Values:       map[string]string{"country": "ID", "min_id": "10"},
	})
	if err != nil {
		t.Fatalf("SubstituteQueryParams: %v", err)
	}
	if !strings.Contains(sub.SQL, "id::text") || !strings.Contains(sub.SQL, `'ID'`) || !strings.Contains(sub.SQL, "id >= 10") || !strings.Contains(sub.SQL, `'literal :not_a_param'`) {
		t.Fatalf("unexpected substituted SQL:\n%s", sub.SQL)
	}
}

func TestExportQueryAllFormatsAndTableMaintenance(t *testing.T) {
	svc, cfg, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	formats := []string{"csv", "json", "ndjson", "sql", "markdown"}
	for _, fm := range formats {
		outPath := filepath.Join(tmpDir, "orgs."+fm)
		res, err := svc.ExportQuery(ctx, types.ExportQueryRequest{
			ConnectionID: cfg.ID,
			Table:        "orgs",
			SQL:          "SELECT id, name, country FROM orgs ORDER BY id;",
			Format:       fm,
			OutputPath:   outPath,
		})
		if err != nil {
			t.Fatalf("ExportQuery(%s): %v", fm, err)
		}
		if res.RowCount != 2 || res.BytesWritten == 0 {
			t.Fatalf("ExportQuery(%s) unexpected summary: %+v", fm, res)
		}
		raw, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read %s: %v", fm, err)
		}
		if fm == "json" {
			var decoded []map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil || len(decoded) != 2 {
				t.Fatalf("invalid json export: %v / %s", err, string(raw))
			}
		}
		if !strings.Contains(string(raw), "Acme Corp") {
			t.Fatalf("export %s missing expected data", fm)
		}
	}

	// Truncate & Drop
	if err := svc.TruncateTable(ctx, cfg.ID, "main", "", "members"); err != nil {
		t.Fatalf("TruncateTable: %v", err)
	}
	if err := svc.DropTable(ctx, cfg.ID, "main", "", "members"); err != nil {
		t.Fatalf("DropTable: %v", err)
	}

	// Read-only guard check
	roSvc, roCfg, _ := setupBatch5Service(t, true)
	if err := roSvc.TruncateTable(ctx, roCfg.ID, "main", "", "members"); !errors.Is(err, service.ErrGuardBlocked) {
		t.Fatalf("expected ErrGuardBlocked on read-only TruncateTable, got %v", err)
	}
	if err := roSvc.DropTable(ctx, roCfg.ID, "main", "", "members"); !errors.Is(err, service.ErrGuardBlocked) {
		t.Fatalf("expected ErrGuardBlocked on read-only DropTable, got %v", err)
	}
}
