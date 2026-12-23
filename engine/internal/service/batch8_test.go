package service_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestGenerateSchemaDocsMarkdownAndHTML(t *testing.T) {
	svc, cfg, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	mdOut := filepath.Join(tmpDir, "dictionary.md")
	mdRes, err := svc.GenerateSchemaDocs(ctx, types.SchemaDocRequest{
		ConnectionID: cfg.ID,
		Format:       "markdown",
		OutputPath:   mdOut,
	})
	if err != nil {
		t.Fatalf("GenerateSchemaDocs markdown: %v", err)
	}
	if mdRes.TableCount != 2 || !strings.Contains(mdRes.Content, "erDiagram") || !strings.Contains(mdRes.Content, "## members") {
		t.Fatalf("unexpected markdown docs: tables=%d\n%s", mdRes.TableCount, mdRes.Content)
	}

	htmlRes, err := svc.GenerateSchemaDocs(ctx, types.SchemaDocRequest{
		ConnectionID: cfg.ID,
		Format:       "html",
	})
	if err != nil {
		t.Fatalf("GenerateSchemaDocs html: %v", err)
	}
	if !strings.Contains(htmlRes.Content, "<!DOCTYPE html>") || !strings.Contains(htmlRes.Content, "Foreign Keys") {
		t.Fatalf("unexpected html docs")
	}
}

func TestBidirectionalTableRelations(t *testing.T) {
	svc, cfg, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	// Outgoing from members -> orgs
	mLinks, err := svc.GetTableRelations(ctx, cfg.ID, "main", "", "members")
	if err != nil {
		t.Fatalf("GetTableRelations(members): %v", err)
	}
	if len(mLinks) != 1 || mLinks[0].Direction != "outgoing" || mLinks[0].TargetTable != "orgs" {
		t.Fatalf("expected outgoing FK members -> orgs, got %+v", mLinks)
	}

	// Incoming to orgs <- members
	oLinks, err := svc.GetTableRelations(ctx, cfg.ID, "main", "", "orgs")
	if err != nil {
		t.Fatalf("GetTableRelations(orgs): %v", err)
	}
	if len(oLinks) != 1 || oLinks[0].Direction != "incoming" || oLinks[0].TargetTable != "members" {
		t.Fatalf("expected incoming FK orgs <- members, got %+v", oLinks)
	}
}

func TestDumpAndRestoreGzipRoundTrip(t *testing.T) {
	svc, srcCfg, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	gzBackup := filepath.Join(tmpDir, "full-backup.sql.gz")
	if _, err := svc.DumpDatabase(ctx, types.DumpDatabaseRequest{
		ConnectionID: srcCfg.ID,
		OutputPath:   gzBackup,
		IncludeDDL:   true,
		IncludeData:  true,
		Gzip:         true,
	}); err != nil {
		t.Fatalf("DumpDatabase gzip: %v", err)
	}

	// Create a brand new empty SQLite DB and restore the .sql.gz into it!
	dstCfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Restored Target",
		Engine:   types.EngineSQLite,
		FilePath: filepath.Join(tmpDir, "restored.sqlite"),
	})
	if err != nil {
		t.Fatalf("save dst: %v", err)
	}
	if _, err := svc.Connect(ctx, dstCfg); err != nil {
		t.Fatalf("connect dst: %v", err)
	}

	restoreRes, err := svc.RestoreDatabase(ctx, types.RestoreDatabaseRequest{
		ConnectionID: dstCfg.ID,
		FilePath:     gzBackup,
		StopOnError:  true,
	})
	if err != nil {
		t.Fatalf("RestoreDatabase: %v", err)
	}
	if restoreRes.ExecutedStatements < 3 || restoreRes.FailedStatements != 0 {
		t.Fatalf("unexpected restore result: %+v", restoreRes)
	}

	stats, err := svc.GetTableStats(ctx, dstCfg.ID, "main", "", "orgs")
	if err != nil || stats.ExactRows != 2 {
		t.Fatalf("expected 2 restored org rows, err=%v stats=%+v", err, stats)
	}
}
