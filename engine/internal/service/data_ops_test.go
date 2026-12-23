package service_test

import (
	"context"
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

func TestTableDesignerCSVTransferCompareAndObjects(t *testing.T) {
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

	srcCfg, _ := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Source",
		Engine:   types.EngineSQLite,
		FilePath: filepath.Join(tmpDir, "src.sqlite"),
	})
	dstCfg, _ := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Target",
		Engine:   types.EngineSQLite,
		FilePath: filepath.Join(tmpDir, "dst.sqlite"),
	})
	if _, err := svc.Connect(ctx, srcCfg); err != nil {
		t.Fatalf("connect src: %v", err)
	}
	if _, err := svc.Connect(ctx, dstCfg); err != nil {
		t.Fatalf("connect dst: %v", err)
	}

	// 1. Table Structure Designer: CREATE TABLE + ADD COLUMN + ADD INDEX
	createRes, err := svc.ApplyTableDesign(ctx, types.TableDesignRequest{
		ConnectionID: srcCfg.ID,
		Table:        "products",
		CreateNew:    true,
		NewColumns: []types.ColumnInfo{
			{Name: "id", DataType: "INTEGER", PrimaryKey: true},
			{Name: "sku", DataType: "TEXT", Nullable: false},
			{Name: "price", DataType: "INTEGER", Nullable: false},
		},
	})
	if err != nil || !createRes.Applied {
		t.Fatalf("create table via designer failed: %+v err=%v", createRes, err)
	}

	alterRes, err := svc.ApplyTableDesign(ctx, types.TableDesignRequest{
		ConnectionID: srcCfg.ID,
		Table:        "products",
		Changes: []types.TableDesignChange{
			{Action: "addColumn", Column: &types.ColumnInfo{Name: "category", DataType: "TEXT", Nullable: true}},
			{Action: "addIndex", IndexName: "idx_products_sku", IndexColumns: []string{"sku"}, Unique: true},
		},
	})
	if err != nil || !alterRes.Applied || len(alterRes.Statements) != 2 {
		t.Fatalf("alter table via designer failed: %+v err=%v", alterRes, err)
	}

	// 2. Database Object Browser (VIEW + INDEX)
	_, err = svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: srcCfg.ID,
		SQL:          `CREATE VIEW expensive_products AS SELECT * FROM products WHERE price > 100`,
	})
	if err != nil {
		t.Fatalf("create view: %v", err)
	}
	objs, err := svc.ListObjects(ctx, srcCfg.ID, "main", "")
	if err != nil || len(objs) < 2 {
		t.Fatalf("expected >= 2 objects (view + index), got %+v err=%v", objs, err)
	}

	// 3. CSV Import into existing table
	csvPath := filepath.Join(tmpDir, "products.csv")
	csvContent := "id,sku,price,category\n1,SKU-A,150,pro\n2,SKU-B,80,basic\n3,SKU-C,320,enterprise\n"
	if err := os.WriteFile(csvPath, []byte(csvContent), 0o600); err != nil {
		t.Fatalf("write csv: %v", err)
	}
	impRes, err := svc.ImportCSV(ctx, types.CSVImportRequest{
		ConnectionID: srcCfg.ID,
		Table:        "products",
		FilePath:     csvPath,
		HasHeader:    true,
	})
	if err != nil || impRes.InsertedRows != 3 {
		t.Fatalf("csv import failed: %+v err=%v", impRes, err)
	}

	// 4. Cross-database Table Data Transfer (with auto-create table)
	xferRes, err := svc.TransferTableData(ctx, types.DataTransferRequest{
		Source:         types.SchemaDiffTarget{ConnectionID: srcCfg.ID, Database: "main"},
		SourceTable:    "products",
		Target:         types.SchemaDiffTarget{ConnectionID: dstCfg.ID, Database: "main"},
		TargetTable:    "products",
		CreateIfNeeded: true,
	})
	if err != nil || xferRes.TransferredRows != 3 || !xferRes.CreatedTable {
		t.Fatalf("data transfer failed: %+v err=%v", xferRes, err)
	}

	// 5. Mutate target slightly and run Row-Level Data Compare
	_, _ = svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: dstCfg.ID,
		SQL:          `UPDATE products SET price = 999 WHERE id = 2; DELETE FROM products WHERE id = 3;`,
	})
	_, _ = svc.ExecuteScript(ctx, types.QueryRequest{
		ConnectionID: dstCfg.ID,
		SQL:          `UPDATE products SET price = 999 WHERE id = 2; DELETE FROM products WHERE id = 3; INSERT INTO products (id, sku, price, category) VALUES (4, 'EXTRA', 10, 'legacy');`,
	})

	cmpRes, err := svc.CompareTableData(ctx, types.DataCompareRequest{
		Source:      types.SchemaDiffTarget{ConnectionID: srcCfg.ID, Database: "main"},
		SourceTable: "products",
		Target:      types.SchemaDiffTarget{ConnectionID: dstCfg.ID, Database: "main"},
		TargetTable: "products",
	})
	if err != nil {
		t.Fatalf("data compare failed: %v", err)
	}
	if cmpRes.OnlyInSource != 1 || cmpRes.Modified != 1 || cmpRes.OnlyInTarget != 1 || cmpRes.Identical != 1 {
		t.Fatalf("unexpected data compare counts: %+v", cmpRes)
	}
	joinedSync := strings.Join(cmpRes.SyncSQL, "\n")
	if !strings.Contains(joinedSync, "INSERT INTO") || !strings.Contains(joinedSync, "UPDATE") || !strings.Contains(joinedSync, "DELETE FROM") {
		t.Fatalf("expected INSERT/UPDATE/DELETE in sync SQL, got:\n%s", joinedSync)
	}

	// 6. SQL File Execution
	sqlPath := filepath.Join(tmpDir, "seed.sql")
	if err := os.WriteFile(sqlPath, []byte("SELECT COUNT(*) FROM products;\nSELECT MAX(price) FROM products;\n"), 0o600); err != nil {
		t.Fatalf("write sql file: %v", err)
	}
	fileRes, err := svc.ExecuteSQLFile(ctx, srcCfg.ID, "main", "", sqlPath)
	if err != nil || len(fileRes.Statements) != 2 || fileRes.FailedIndex != nil {
		t.Fatalf("execute sql file failed: %+v err=%v", fileRes, err)
	}
}
