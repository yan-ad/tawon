package service_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/types"
)

func setupBatch6Service(t *testing.T, env types.EnvironmentTag, readOnly bool) (*service.Service, types.ConnectionConfig) {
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
	dbPath := filepath.Join(tmpDir, "b6.sqlite")

	seedCfg, _ := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:     "Seed",
		Engine:   types.EngineSQLite,
		FilePath: dbPath,
	})
	_, _ = svc.Connect(ctx, seedCfg)
	_, _ = svc.ExecuteScript(ctx, types.QueryRequest{
		ConnectionID: seedCfg.ID,
		SQL: `
CREATE TABLE metrics (id INTEGER PRIMARY KEY, region TEXT, revenue REAL);
INSERT INTO metrics VALUES (1, 'APAC', 100.5), (2, 'EMEA', 210.0), (3, 'NA', 340.25);
`,
		AllowWrite: true,
	})
	_ = svc.Disconnect(seedCfg.ID)

	cfg, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:        "Batch6 SQLite",
		Engine:      types.EngineSQLite,
		FilePath:    dbPath,
		Environment: env,
		ReadOnly:    readOnly,
	})
	if err != nil {
		t.Fatalf("save conn: %v", err)
	}
	if _, err := svc.Connect(ctx, cfg); err != nil {
		t.Fatalf("connect: %v", err)
	}
	return svc, cfg
}

func TestBenchmarkQuerySingleAndAB(t *testing.T) {
	svc, cfg := setupBatch6Service(t, types.EnvDevelopment, false)
	ctx := context.Background()

	res, err := svc.BenchmarkQuery(ctx, types.BenchmarkRequest{
		ConnectionID: cfg.ID,
		SQL:          "SELECT region, SUM(revenue) FROM metrics GROUP BY region;",
		CompareSQL:   "SELECT * FROM metrics ORDER BY revenue DESC;",
		Iterations:   6,
		Warmup:       1,
	})
	if err != nil {
		t.Fatalf("BenchmarkQuery: %v", err)
	}
	if res.Primary.Iterations != 6 || len(res.Primary.RunsMs) != 6 || res.Primary.RowCount != 3 {
		t.Fatalf("unexpected primary benchmark stats: %+v", res.Primary)
	}
	if res.Comparison == nil || res.Comparison.Iterations != 6 || res.SpeedupPercent == nil {
		t.Fatalf("expected comparison stats and speedup: %+v", res)
	}

	// Non-SELECT write must be rejected by benchmark safety guard
	if _, err := svc.BenchmarkQuery(ctx, types.BenchmarkRequest{
		ConnectionID: cfg.ID,
		SQL:          "DELETE FROM metrics WHERE id = 1;",
		Iterations:   3,
	}); !errors.Is(err, service.ErrGuardBlocked) {
		t.Fatalf("expected ErrGuardBlocked for write benchmark, got %v", err)
	}
}

func TestSafeUpdateGuardAndAuditLog(t *testing.T) {
	svc, cfg := setupBatch6Service(t, types.EnvStaging, false)
	ctx := context.Background()

	// UPDATE without WHERE on staging must be blocked and logged
	if _, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL:          "UPDATE metrics SET revenue = 0;",
	}); !errors.Is(err, service.ErrGuardBlocked) {
		t.Fatalf("expected ErrGuardBlocked on staging UPDATE without WHERE, got %v", err)
	}

	// UPDATE with newline before WHERE must succeed and be logged as ok
	if _, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL:          "UPDATE metrics SET revenue = 999\nWHERE id = 1;",
	}); err != nil {
		t.Fatalf("expected newline WHERE UPDATE to succeed, got %v", err)
	}

	entries, err := svc.ListAuditLog(ctx, cfg.ID, 20)
	if err != nil {
		t.Fatalf("ListAuditLog: %v", err)
	}
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 audit entries (blocked + ok), got %d", len(entries))
	}
	hasBlocked := false
	hasOK := false
	for _, e := range entries {
		if e.Status == "blocked" {
			hasBlocked = true
		}
		if e.Status == "ok" && strings.Contains(e.Summary, "WHERE id = 1") {
			hasOK = true
		}
	}
	if !hasBlocked || !hasOK {
		t.Fatalf("audit entries missing expected blocked/ok records: %+v", entries)
	}
}

func TestSQLiteMaintenanceAndReadOnlyGuard(t *testing.T) {
	svc, cfg := setupBatch6Service(t, types.EnvDevelopment, false)
	ctx := context.Background()

	for _, action := range []string{"integrity", "analyze", "vacuum"} {
		res, err := svc.RunMaintenance(ctx, types.MaintenanceRequest{
			ConnectionID: cfg.ID,
			Action:       action,
		})
		if err != nil {
			t.Fatalf("RunMaintenance(%s): %v", action, err)
		}
		if res.ExecutedSQL == "" {
			t.Fatalf("expected executed SQL for %s", action)
		}
	}

	// Read-only allows integrity check, blocks vacuum
	roSvc, roCfg := setupBatch6Service(t, types.EnvProduction, true)
	if _, err := roSvc.RunMaintenance(ctx, types.MaintenanceRequest{
		ConnectionID: roCfg.ID,
		Action:       "integrity",
	}); err != nil {
		t.Fatalf("integrity check should be allowed on read-only: %v", err)
	}
	if _, err := roSvc.RunMaintenance(ctx, types.MaintenanceRequest{
		ConnectionID: roCfg.ID,
		Action:       "vacuum",
	}); !errors.Is(err, service.ErrGuardBlocked) {
		t.Fatalf("expected ErrGuardBlocked on read-only vacuum, got %v", err)
	}
}
