package service_test

import (
	"compress/gzip"
	"context"
	"io"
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

func setupBatch4Service(t *testing.T) (*service.Service, types.ConnectionConfig, string) {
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
	dbPath := filepath.Join(tmpDir, "app.sqlite")
	cfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Batch4 SQLite",
		Engine:   types.EngineSQLite,
		FilePath: dbPath,
	})
	if err != nil {
		t.Fatalf("save conn: %v", err)
	}
	if _, err := svc.Connect(ctx, cfg); err != nil {
		t.Fatalf("connect: %v", err)
	}

	seed := `
CREATE TABLE accounts (id INTEGER PRIMARY KEY, email TEXT NOT NULL, balance REAL);
INSERT INTO accounts (id, email, balance) VALUES (1, 'alice@tawon.dev', 120.50);
INSERT INTO accounts (id, email, balance) VALUES (2, 'bob@tawon.dev', 45.00);
`
	if _, err := svc.ExecuteScript(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL:          seed,
		AllowWrite:   true,
	}); err != nil {
		t.Fatalf("seed script: %v", err)
	}
	return svc, cfg, tmpDir
}

func TestDumpDatabasePlainAndGzip(t *testing.T) {
	svc, cfg, tmpDir := setupBatch4Service(t)
	ctx := context.Background()

	sqlOut := filepath.Join(tmpDir, "backup.sql")
	res, err := svc.DumpDatabase(ctx, types.DumpDatabaseRequest{
		ConnectionID: cfg.ID,
		OutputPath:   sqlOut,
		IncludeDDL:   true,
		IncludeData:  true,
	})
	if err != nil {
		t.Fatalf("DumpDatabase plain: %v", err)
	}
	if res.TableCount != 1 || res.RowCount != 2 || res.BytesWritten == 0 {
		t.Fatalf("unexpected dump summary: %+v", res)
	}
	raw, err := os.ReadFile(sqlOut)
	if err != nil {
		t.Fatalf("read dump: %v", err)
	}
	content := string(raw)
	if !strings.Contains(content, "CREATE TABLE accounts") || !strings.Contains(content, "alice@tawon.dev") {
		t.Fatalf("dump missing expected DDL or data:\n%s", content)
	}

	gzOut := filepath.Join(tmpDir, "backup.sql.gz")
	gzRes, err := svc.DumpDatabase(ctx, types.DumpDatabaseRequest{
		ConnectionID: cfg.ID,
		OutputPath:   gzOut,
		IncludeDDL:   true,
		IncludeData:  true,
		Gzip:         true,
	})
	if err != nil {
		t.Fatalf("DumpDatabase gzip: %v", err)
	}
	if gzRes.RowCount != 2 {
		t.Fatalf("expected 2 rows in gzip dump, got %d", gzRes.RowCount)
	}
	f, err := os.Open(gzOut)
	if err != nil {
		t.Fatalf("open gz: %v", err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	defer gr.Close()
	unzipped, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("read gz: %v", err)
	}
	if !strings.Contains(string(unzipped), "bob@tawon.dev") {
		t.Fatalf("gzip dump missing row data")
	}
}

func TestServerMonitorSQLite(t *testing.T) {
	svc, cfg, _ := setupBatch4Service(t)
	snap, err := svc.GetMonitorSnapshot(context.Background(), cfg.ID)
	if err != nil {
		t.Fatalf("GetMonitorSnapshot: %v", err)
	}
	if snap.Engine != types.EngineSQLite {
		t.Fatalf("expected sqlite engine, got %s", snap.Engine)
	}
	if snap.Metrics["Tables"] != "1" {
		t.Fatalf("expected Tables=1 metric, got %+v", snap.Metrics)
	}
	if len(snap.Processes) != 1 {
		t.Fatalf("expected 1 local process entry, got %d", len(snap.Processes))
	}
}

func TestWorkspaceTabsPersistence(t *testing.T) {
	svc, cfg, _ := setupBatch4Service(t)
	ctx := context.Background()

	tabs := []types.SavedTabState{
		{
			ID:           "tab-1",
			Kind:         "query",
			Title:        "Console 1",
			ConnectionID: cfg.ID,
			SQLText:      "SELECT * FROM accounts;",
			IsSelected:   false,
			Position:     0,
		},
		{
			ID:           "tab-2",
			Kind:         "table",
			Title:        "accounts",
			ConnectionID: cfg.ID,
			Table:        "accounts",
			WhereClause:  "balance > 50",
			IsSelected:   true,
			Position:     1,
		},
	}
	if err := svc.SaveWorkspaceTabs(ctx, tabs); err != nil {
		t.Fatalf("SaveWorkspaceTabs: %v", err)
	}

	loaded, err := svc.LoadWorkspaceTabs(ctx)
	if err != nil {
		t.Fatalf("LoadWorkspaceTabs: %v", err)
	}
	if len(loaded) != 2 {
		t.Fatalf("expected 2 tabs, got %d", len(loaded))
	}
	if loaded[0].SQLText != "SELECT * FROM accounts;" || !loaded[1].IsSelected || loaded[1].WhereClause != "balance > 50" {
		t.Fatalf("unexpected loaded tabs: %+v", loaded)
	}
}

func TestInspectLocalCSVAndJSONFiles(t *testing.T) {
	svc, _, tmpDir := setupBatch4Service(t)
	ctx := context.Background()

	csvPath := filepath.Join(tmpDir, "sales_2026.csv")
	if err := os.WriteFile(csvPath, []byte("region,amount\nAPAC,420\nEMEA,310\n"), 0o600); err != nil {
		t.Fatalf("write csv: %v", err)
	}
	csvPreview, err := svc.InspectLocalFile(ctx, csvPath)
	if err != nil {
		t.Fatalf("InspectLocalFile csv: %v", err)
	}
	if csvPreview.RowCount != 2 || csvPreview.TableName != "sales_2026" {
		t.Fatalf("unexpected csv preview: %+v", csvPreview)
	}
	qRes, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: csvPreview.Connection.ID,
		SQL:          csvPreview.InitialSQL,
	})
	if err != nil || qRes.RowCount != 2 {
		t.Fatalf("query csv scratch db failed: err=%v rows=%v", err, qRes)
	}

	jsonPath := filepath.Join(tmpDir, "events.json")
	if err := os.WriteFile(jsonPath, []byte(`[{"event":"login","user":"alice"},{"event":"export","user":"bob","meta":{"rows":12}}]`), 0o600); err != nil {
		t.Fatalf("write json: %v", err)
	}
	jsonPreview, err := svc.InspectLocalFile(ctx, jsonPath)
	if err != nil {
		t.Fatalf("InspectLocalFile json: %v", err)
	}
	if jsonPreview.RowCount != 2 || jsonPreview.TableName != "events" {
		t.Fatalf("unexpected json preview: %+v", jsonPreview)
	}
	jqRes, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: jsonPreview.Connection.ID,
		SQL:          jsonPreview.InitialSQL,
	})
	if err != nil || jqRes.RowCount != 2 {
		t.Fatalf("query json scratch db failed: err=%v rows=%v", err, jqRes)
	}
}
