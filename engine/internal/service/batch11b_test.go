package service_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestBackupScheduleRunNowRetentionAndTaskHistory(t *testing.T) {
	svc, cfg, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	outDir := filepath.Join(tmpDir, "scheduled-backups")
	sched, err := svc.SaveBackupSchedule(ctx, types.BackupSchedule{
		Name:            "Nightly Core",
		ConnectionID:    cfg.ID,
		OutputDir:       outDir,
		IntervalMinutes: 60,
		RetentionCount:  2,
		Gzip:            true,
		IncludeDDL:      true,
		IncludeData:     true,
		Enabled:         true,
	})
	if err != nil {
		t.Fatalf("SaveBackupSchedule: %v", err)
	}

	// Run 3 backups sequentially -> RetentionCount=2 must keep only the newest 2 files!
	for i := 0; i < 3; i++ {
		if _, err := svc.RunBackupScheduleNow(ctx, sched.ID); err != nil {
			t.Fatalf("RunBackupScheduleNow run %d: %v", i+1, err)
		}
		time.Sleep(10 * time.Millisecond)
	}

	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 retained backup files, got %d", len(entries))
	}

	tasks, err := svc.ListTaskHistory(ctx, 20)
	if err != nil {
		t.Fatalf("ListTaskHistory: %v", err)
	}
	if len(tasks) < 3 || tasks[0].Status != "completed" {
		t.Fatalf("unexpected task history: %+v", tasks)
	}

	if err := svc.ClearTaskHistory(ctx); err != nil {
		t.Fatalf("ClearTaskHistory: %v", err)
	}
	afterClear, _ := svc.ListTaskHistory(ctx, 20)
	if len(afterClear) != 0 {
		t.Fatalf("expected 0 tasks after clear, got %d", len(afterClear))
	}
}

func TestSQLFolderListAndBatchRun(t *testing.T) {
	svc, cfg, tmpDir := setupBatch5Service(t, false)
	ctx := context.Background()

	sqlDir := filepath.Join(tmpDir, "migrations")
	if err := os.MkdirAll(sqlDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	f1 := filepath.Join(sqlDir, "001_create_tags.sql")
	f2 := filepath.Join(sqlDir, "002_seed_tags.sql")
	_ = os.WriteFile(f1, []byte("CREATE TABLE tags (id INTEGER PRIMARY KEY, label TEXT);"), 0o644)
	_ = os.WriteFile(f2, []byte("INSERT INTO tags VALUES (1, 'core'), (2, 'analytics');"), 0o644)

	files, err := svc.ListSQLFiles(sqlDir)
	if err != nil {
		t.Fatalf("ListSQLFiles: %v", err)
	}
	if len(files) != 2 || files[0].RelativePath != "001_create_tags.sql" {
		t.Fatalf("unexpected sql files: %+v", files)
	}

	res, err := svc.RunSQLFolderBatch(ctx, types.SQLFolderBatchRequest{
		ConnectionID: cfg.ID,
		FilePaths:    []string{files[0].Path, files[1].Path},
		StopOnError:  true,
	})
	if err != nil {
		t.Fatalf("RunSQLFolderBatch: %v", err)
	}
	if res.SucceededFiles != 2 || res.FailedFiles != 0 {
		t.Fatalf("unexpected batch result: %+v", res)
	}

	qRes, err := svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: cfg.ID,
		SQL:          "SELECT COUNT(*) FROM tags;",
	})
	if err != nil || len(qRes.Rows) != 1 || qRes.Rows[0][0].Display != "2" {
		t.Fatalf("expected 2 seeded tags, got res=%+v err=%v", qRes, err)
	}
}
