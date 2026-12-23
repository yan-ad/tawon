package service_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestAdvancedFeaturesEndToEnd(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	st, err := store.Open(filepath.Join(tmpDir, "workspace"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	reg := driver.NewRegistry()
	reg.Register(sqlite.New())
	svc := service.New(reg, st, nil)
	defer svc.Close()

	// Create two SQLite databases (source & target) for Schema Diff + ER Diagram + Tx + Script + Explain
	srcCfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Source DB",
		Engine:   types.EngineSQLite,
		FilePath: filepath.Join(tmpDir, "src.sqlite"),
	})
	if err != nil {
		t.Fatalf("save src: %v", err)
	}
	dstCfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Target DB",
		Engine:   types.EngineSQLite,
		FilePath: filepath.Join(tmpDir, "dst.sqlite"),
	})
	if err != nil {
		t.Fatalf("save dst: %v", err)
	}
	if _, err := svc.Connect(ctx, srcCfg); err != nil {
		t.Fatalf("connect src: %v", err)
	}
	if _, err := svc.Connect(ctx, dstCfg); err != nil {
		t.Fatalf("connect dst: %v", err)
	}

	// 1. Multi-statement script execution
	scriptRes, err := svc.ExecuteScript(ctx, types.QueryRequest{
		ConnectionID: srcCfg.ID,
		SQL: `
CREATE TABLE accounts (id INTEGER PRIMARY KEY, email TEXT NOT NULL, tier TEXT);
CREATE TABLE invoices (id INTEGER PRIMARY KEY, account_id INTEGER NOT NULL REFERENCES accounts(id), amount INTEGER NOT NULL);
INSERT INTO accounts (id, email, tier) VALUES (1, 'ada@dev.io', 'pro');
SELECT * FROM accounts;
`,
	})
	if err != nil || scriptRes.FailedIndex != nil || len(scriptRes.Statements) != 4 {
		t.Fatalf("execute script failed: %+v err=%v", scriptRes, err)
	}
	if scriptRes.Statements[3].Result == nil || scriptRes.Statements[3].Result.RowCount != 1 {
		t.Fatalf("expected 1 row from final script SELECT, got %+v", scriptRes.Statements[3])
	}

	// 2. Manual transaction begin -> insert -> rollback -> verify NOT persisted
	if _, err := svc.BeginTransaction(ctx, "tab-1", srcCfg.ID, "main", ""); err != nil {
		t.Fatalf("begin tx: %v", err)
	}
	if _, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		TabID:        "tab-1",
		ConnectionID: srcCfg.ID,
		SQL:          `INSERT INTO accounts (id, email, tier) VALUES (2, 'temp@dev.io', 'free')`,
	}); err != nil {
		t.Fatalf("tx insert: %v", err)
	}
	if _, err := svc.RollbackTransaction("tab-1"); err != nil {
		t.Fatalf("rollback tx: %v", err)
	}
	afterRB, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: srcCfg.ID,
		SQL:          `SELECT COUNT(*) FROM accounts`,
	})
	if err != nil || afterRB.Rows[0][0].Display != "1" {
		t.Fatalf("expected 1 row after rollback, got %+v err=%v", afterRB, err)
	}

	// 3. Visual Explain plan
	explain, err := svc.ExplainQuery(ctx, types.QueryRequest{
		ConnectionID: srcCfg.ID,
		SQL:          `SELECT a.email, i.amount FROM accounts a JOIN invoices i ON i.account_id = a.id`,
	})
	if err != nil || len(explain.Nodes) == 0 {
		t.Fatalf("explain failed: %+v err=%v", explain, err)
	}

	// 4. ER Diagram graph (2 tables + 1 foreign key edge)
	er, err := svc.BuildERDiagram(ctx, srcCfg.ID, "main", "")
	if err != nil {
		t.Fatalf("build er diagram: %v", err)
	}
	if len(er.Nodes) != 2 || len(er.Edges) != 1 {
		t.Fatalf("expected 2 ER nodes and 1 FK edge, got nodes=%d edges=%d", len(er.Nodes), len(er.Edges))
	}
	if er.Edges[0].SourceTable != "invoices" || er.Edges[0].TargetTable != "accounts" {
		t.Errorf("unexpected ER edge: %+v", er.Edges[0])
	}

	// 5. Schema Diff (target has accounts without tier column, and is missing invoices)
	_, err = svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: dstCfg.ID,
		SQL:          `CREATE TABLE accounts (id INTEGER PRIMARY KEY, email TEXT NOT NULL)`,
	})
	if err != nil {
		t.Fatalf("seed dst: %v", err)
	}
	diff, err := svc.DiffSchemas(ctx, types.SchemaDiffRequest{
		Source: types.SchemaDiffTarget{ConnectionID: srcCfg.ID, Database: "main"},
		Target: types.SchemaDiffTarget{ConnectionID: dstCfg.ID, Database: "main"},
	})
	if err != nil {
		t.Fatalf("schema diff: %v", err)
	}
	joinedDDL := strings.Join(diff.MigrationSQL, "\n")
	if !strings.Contains(joinedDDL, "ALTER TABLE") || !strings.Contains(joinedDDL, "CREATE TABLE") {
		t.Fatalf("expected ALTER TABLE and CREATE TABLE in migration DDL, got:\n%s", joinedDDL)
	}

	// 6. Global Object Search
	hits, err := svc.SearchObjects(ctx, "invoic", 20)
	if err != nil || len(hits) != 1 || hits[0].Table != "invoices" {
		t.Fatalf("unexpected search hits: %+v err=%v", hits, err)
	}

	// 7. Connection Export / Import
	exported, err := svc.ExportConnectionsJSON(ctx)
	if err != nil || !strings.Contains(exported, "Source DB") {
		t.Fatalf("export connections failed: %v", err)
	}
	imported, err := svc.ImportConnectionsJSON(ctx, exported)
	if err != nil || imported != 2 {
		t.Fatalf("import connections failed: imported=%d err=%v", imported, err)
	}
}
