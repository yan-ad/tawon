package service_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestWorkspaceSettingsPersistence(t *testing.T) {
	svc, _, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	def, err := svc.GetWorkspaceSettings(ctx)
	if err != nil {
		t.Fatalf("GetWorkspaceSettings default: %v", err)
	}
	if def.EditorFontSize != 13 || def.DefaultRowLimit != 500 || def.SafeWritePolicy != "safe_write" {
		t.Fatalf("unexpected defaults: %+v", def)
	}

	saved, err := svc.SaveWorkspaceSettings(ctx, types.WorkspaceSettings{
		EditorFontSize:       99, // clamped to 24
		EditorTabSize:        4,
		DefaultRowLimit:      2000,
		QueryTimeoutSeconds:  60,
		NullDisplayLabel:     "∅",
		AutoFormatBeforeSave: true,
		ConfirmDestructive:   false,
		SafeWritePolicy:      "read_only",
	})
	if err != nil {
		t.Fatalf("SaveWorkspaceSettings: %v", err)
	}
	if saved.EditorFontSize != 24 || saved.NullDisplayLabel != "∅" || saved.SafeWritePolicy != "read_only" {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}

	loaded, err := svc.GetWorkspaceSettings(ctx)
	if err != nil {
		t.Fatalf("GetWorkspaceSettings reload: %v", err)
	}
	if loaded != saved {
		t.Fatalf("reloaded %+v != saved %+v", loaded, saved)
	}
}

func TestXLSXExportImportAndLocalPreview(t *testing.T) {
	svc, _, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	dbPath := filepath.Join(tmpDir, "xlsx_src.sqlite")
	cfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "xlsx-src",
		Engine:   types.EngineSQLite,
		FilePath: dbPath,
	})
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if _, err := svc.Connect(ctx, cfg); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if _, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL: `CREATE TABLE items (id INTEGER PRIMARY KEY, name TEXT, price REAL);
		      INSERT INTO items VALUES (1, 'Espresso', 4.5), (2, 'Matcha', 5.25);`,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	xlsxPath := filepath.Join(t.TempDir(), "items.xlsx")
	expRes, err := svc.ExportQuery(ctx, types.ExportQueryRequest{
		ConnectionID: cfg.ID,
		Table:        "items",
		Format:       "xlsx",
		OutputPath:   xlsxPath,
	})
	if err != nil {
		t.Fatalf("ExportQuery xlsx: %v", err)
	}
	if expRes.RowCount != 2 || expRes.BytesWritten == 0 {
		t.Fatalf("unexpected ExportQuery result: %+v", expRes)
	}

	// Import exported .xlsx into a brand new table via ImportCSV (unified file import).
	impRes, err := svc.ImportCSV(ctx, types.CSVImportRequest{
		ConnectionID: cfg.ID,
		Table:        "items_imported",
		FilePath:     xlsxPath,
		HasHeader:    true,
		CreateTable:  true,
	})
	if err != nil {
		t.Fatalf("ImportCSV xlsx: %v", err)
	}
	if impRes.InsertedRows != 2 || !impRes.CreatedTable {
		t.Fatalf("unexpected import result: %+v", impRes)
	}

	// Drag-and-drop local .xlsx instant analytics preview.
	preview, err := svc.InspectLocalFile(ctx, xlsxPath)
	if err != nil {
		t.Fatalf("InspectLocalFile xlsx: %v", err)
	}
	if preview.RowCount != 2 || !strings.Contains(preview.InitialSQL, "SELECT * FROM") {
		t.Fatalf("unexpected xlsx preview: %+v", preview)
	}
}

func TestDuplicateAndRenameTable(t *testing.T) {
	svc, _, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	dbPath := filepath.Join(tmpDir, "tbl_ops.sqlite")
	cfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "tbl-ops",
		Engine:   types.EngineSQLite,
		FilePath: dbPath,
	})
	if err != nil {
		t.Fatalf("SaveConnection: %v", err)
	}
	if _, err := svc.Connect(ctx, cfg); err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if _, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL: `CREATE TABLE orders (id INTEGER PRIMARY KEY, total REAL);
		      INSERT INTO orders VALUES (1, 10.5), (2, 22.0);`,
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	dup, err := svc.DuplicateTable(ctx, types.DuplicateTableRequest{
		ConnectionID: cfg.ID,
		SourceTable:  "orders",
		TargetTable:  "orders_copy",
		CopyData:     true,
	})
	if err != nil {
		t.Fatalf("DuplicateTable: %v", err)
	}
	if dup.CopiedRows != 2 {
		t.Fatalf("expected 2 copied rows, got %d", dup.CopiedRows)
	}

	if err := svc.RenameTable(ctx, types.RenameTableRequest{
		ConnectionID: cfg.ID,
		OldName:      "orders_copy",
		NewName:      "orders_archive",
	}); err != nil {
		t.Fatalf("RenameTable: %v", err)
	}

	res, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL:          "SELECT COUNT(*) FROM orders_archive;",
	})
	if err != nil {
		t.Fatalf("query renamed table: %v", err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0].Display != "2" {
		t.Fatalf("expected 2 rows in orders_archive, got %+v", res.Rows)
	}
}
