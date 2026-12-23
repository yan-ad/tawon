package service

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - Persistent Task History

func (s *Service) ListTaskHistory(ctx context.Context, limit int) ([]types.TaskEntry, error) {
	if s.store == nil {
		return []types.TaskEntry{}, nil
	}
	return s.store.ListTaskEntries(ctx, limit)
}

func (s *Service) ClearTaskHistory(ctx context.Context) error {
	if s.store == nil {
		return nil
	}
	return s.store.ClearTaskEntries(ctx)
}

func (s *Service) recordTask(ctx context.Context, entry types.TaskEntry) {
	if s.store == nil {
		return
	}
	_, _ = s.store.SaveTaskEntry(ctx, entry)
}

// MARK: - Scheduled Background Database Backups with Retention Pruning

func (s *Service) startBackupScheduler() {
	if s.store == nil {
		return
	}
	s.bgWg.Add(1)
	go func() {
		defer s.bgWg.Done()
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-s.bgCtx.Done():
				return
			case <-ticker.C:
				s.runDueBackupSchedules(s.bgCtx)
			}
		}
	}()
}

func (s *Service) runDueBackupSchedules(ctx context.Context) {
	schedules, err := s.ListBackupSchedules(ctx)
	if err != nil {
		return
	}
	now := time.Now().UTC()
	for _, sched := range schedules {
		if ctx.Err() != nil {
			return
		}
		if !sched.Enabled || sched.IntervalMinutes <= 0 {
			continue
		}
		if !sched.LastRunAt.IsZero() && now.Sub(sched.LastRunAt) < time.Duration(sched.IntervalMinutes)*time.Minute {
			continue
		}
		// Only auto-run schedules whose connection is currently connected (or file-based SQLite).
		if _, err := s.getActive(sched.ConnectionID); err != nil {
			continue
		}
		_, _ = s.RunBackupScheduleNow(ctx, sched.ID)
	}
}

func (s *Service) ListBackupSchedules(ctx context.Context) ([]types.BackupSchedule, error) {
	if s.store == nil {
		return []types.BackupSchedule{}, nil
	}
	return s.store.ListBackupSchedules(ctx)
}

func (s *Service) SaveBackupSchedule(ctx context.Context, sched types.BackupSchedule) (types.BackupSchedule, error) {
	if strings.TrimSpace(sched.Name) == "" {
		return sched, fmt.Errorf("schedule name is required")
	}
	if strings.TrimSpace(sched.ConnectionID) == "" {
		return sched, fmt.Errorf("connectionId is required")
	}
	if strings.TrimSpace(sched.OutputDir) == "" {
		if home, err := os.UserHomeDir(); err == nil {
			sched.OutputDir = filepath.Join(home, "Documents", "Tawon Backups")
		} else {
			sched.OutputDir = filepath.Join(os.TempDir(), "tawon-backups")
		}
	}
	if sched.IntervalMinutes < 5 {
		sched.IntervalMinutes = 60
	}
	if sched.RetentionCount <= 0 {
		sched.RetentionCount = 7
	}
	if !sched.IncludeDDL && !sched.IncludeData {
		sched.IncludeDDL = true
		sched.IncludeData = true
	}
	if s.store == nil {
		if sched.ID == "" {
			sched.ID = uuid.NewString()
		}
		return sched, nil
	}
	return s.store.SaveBackupSchedule(ctx, sched)
}

func (s *Service) DeleteBackupSchedule(ctx context.Context, id string) error {
	if s.store == nil {
		return nil
	}
	return s.store.DeleteBackupSchedule(ctx, id)
}

// RunBackupScheduleNow triggers a scheduled backup immediately, logs task history, and prunes older backups beyond RetentionCount.
func (s *Service) RunBackupScheduleNow(ctx context.Context, scheduleID string) (*types.DumpDatabaseResult, error) {
	schedules, err := s.ListBackupSchedules(ctx)
	if err != nil {
		return nil, err
	}
	var target *types.BackupSchedule
	for i := range schedules {
		if schedules[i].ID == scheduleID {
			target = &schedules[i]
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("backup schedule %q not found", scheduleID)
	}

	outDir := strings.TrimSpace(target.OutputDir)
	if strings.HasPrefix(outDir, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			outDir = filepath.Join(home, outDir[2:])
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create backup directory %q: %w", outDir, err)
	}

	prefix := sanitizeTableName(target.Name)
	ext := ".sql"
	if target.Gzip {
		ext = ".sql.gz"
	}
	stamp := time.Now().UTC().Format("20060102-150405.000")
	outPath := filepath.Join(outDir, fmt.Sprintf("%s-%s%s", prefix, stamp, ext))

	taskID := uuid.NewString()
	started := time.Now().UTC()
	s.recordTask(ctx, types.TaskEntry{
		ID:           taskID,
		Kind:         "backup_schedule",
		Title:        "Backup: " + target.Name,
		ConnectionID: target.ConnectionID,
		Status:       "running",
		Progress:     15,
		StartedAt:    started,
	})

	dumpRes, dumpErr := s.DumpDatabase(ctx, types.DumpDatabaseRequest{
		ConnectionID: target.ConnectionID,
		Database:     target.Database,
		Schema:       target.Schema,
		IncludeDDL:   target.IncludeDDL,
		IncludeData:  target.IncludeData,
		Gzip:         target.Gzip,
		OutputPath:   outPath,
	})

	durMs := time.Since(started).Milliseconds()
	target.LastRunAt = time.Now().UTC()

	if dumpErr != nil {
		target.LastStatus = "failed"
		target.LastError = dumpErr.Error()
		_, _ = s.SaveBackupSchedule(ctx, *target)
		s.recordTask(ctx, types.TaskEntry{
			ID:           taskID,
			Kind:         "backup_schedule",
			Title:        "Backup: " + target.Name,
			ConnectionID: target.ConnectionID,
			Status:       "failed",
			Progress:     100,
			Error:        dumpErr.Error(),
			DurationMs:   durMs,
			StartedAt:    started,
			CompletedAt:  time.Now().UTC(),
		})
		return nil, dumpErr
	}

	pruned := pruneOldBackups(outDir, prefix+"-", ext, target.RetentionCount)
	summary := fmt.Sprintf("%d tables, %d rows (%d bytes)", dumpRes.TableCount, dumpRes.RowCount, dumpRes.BytesWritten)
	if pruned > 0 {
		summary += fmt.Sprintf(" • pruned %d old", pruned)
	}

	target.LastStatus = "completed"
	target.LastOutputPath = dumpRes.OutputPath
	target.LastError = ""
	_, _ = s.SaveBackupSchedule(ctx, *target)

	s.recordTask(ctx, types.TaskEntry{
		ID:           taskID,
		Kind:         "backup_schedule",
		Title:        "Backup: " + target.Name,
		ConnectionID: target.ConnectionID,
		Status:       "completed",
		Progress:     100,
		Summary:      summary,
		OutputPath:   dumpRes.OutputPath,
		DurationMs:   durMs,
		StartedAt:    started,
		CompletedAt:  time.Now().UTC(),
	})
	return dumpRes, nil
}

func pruneOldBackups(dir, prefix, suffix string, retention int) int {
	if retention <= 0 {
		return 0
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0
	}
	var matching []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			matching = append(matching, name)
		}
	}
	if len(matching) <= retention {
		return 0
	}
	sort.Strings(matching) // timestamped names sort oldest -> newest
	toRemove := matching[:len(matching)-retention]
	removed := 0
	for _, name := range toRemove {
		if os.Remove(filepath.Join(dir, name)) == nil {
			removed++
		}
	}
	return removed
}

// MARK: - Local .sql Project Folder Browser & Multi-File Batch Runner

// ListSQLFiles scans a local directory recursively (skipping hidden folders) for .sql files.
func (s *Service) ListSQLFiles(dirPath string) ([]types.SQLFileEntry, error) {
	root := strings.TrimSpace(dirPath)
	if root == "" {
		return nil, fmt.Errorf("directory path is required")
	}
	if strings.HasPrefix(root, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			root = filepath.Join(home, root[2:])
		}
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("stat %q: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q is not a directory", root)
	}

	out := make([]types.SQLFileEntry, 0)
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".sql") {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fi, _ := d.Info()
		var sz int64
		var mod string
		if fi != nil {
			sz = fi.Size()
			mod = fi.ModTime().UTC().Format(time.RFC3339)
		}
		out = append(out, types.SQLFileEntry{
			Path:         p,
			RelativePath: rel,
			SizeBytes:    sz,
			ModifiedAt:   mod,
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].RelativePath < out[j].RelativePath
	})
	return out, nil
}

// RunSQLFolderBatch executes an ordered sequence of .sql files against a target database and records Task History.
func (s *Service) RunSQLFolderBatch(ctx context.Context, req types.SQLFolderBatchRequest) (*types.SQLFolderBatchResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly {
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	if len(req.FilePaths) == 0 {
		return nil, fmt.Errorf("at least one .sql file is required")
	}

	started := time.Now().UTC()
	taskID := uuid.NewString()
	s.recordTask(ctx, types.TaskEntry{
		ID:           taskID,
		Kind:         "sql_folder",
		Title:        fmt.Sprintf("SQL Folder Batch (%d files)", len(req.FilePaths)),
		ConnectionID: req.ConnectionID,
		Status:       "running",
		Progress:     5,
		StartedAt:    started,
	})

	batchRes := &types.SQLFolderBatchResult{
		TotalFiles: len(req.FilePaths),
		Files:      make([]types.SQLFolderFileResult, 0, len(req.FilePaths)),
	}

	for _, fp := range req.FilePaths {
		if ctx.Err() != nil {
			break
		}
		fStart := time.Now()
		scriptRes, runErr := s.ExecuteSQLFile(ctx, req.ConnectionID, req.Database, req.Schema, fp)
		fDur := time.Since(fStart).Milliseconds()

		item := types.SQLFolderFileResult{
			FilePath:   fp,
			FileName:   filepath.Base(fp),
			DurationMs: fDur,
		}
		if runErr != nil {
			item.OK = false
			item.Error = runErr.Error()
			batchRes.FailedFiles++
		} else {
			var failedMsg string
			for _, st := range scriptRes.Statements {
				item.ExecutedStatements++
				batchRes.TotalStatements++
				if st.Error != "" && failedMsg == "" {
					failedMsg = st.Error
				}
			}
			if failedMsg != "" {
				item.OK = false
				item.Error = failedMsg
				batchRes.FailedFiles++
			} else {
				item.OK = true
				batchRes.SucceededFiles++
			}
		}
		batchRes.Files = append(batchRes.Files, item)
		if !item.OK && req.StopOnError {
			break
		}
	}

	batchRes.DurationMs = time.Since(started).Milliseconds()
	status := "completed"
	errMsg := ""
	if batchRes.FailedFiles > 0 {
		status = "failed"
		errMsg = fmt.Sprintf("%d of %d files failed", batchRes.FailedFiles, batchRes.TotalFiles)
	}
	s.recordTask(ctx, types.TaskEntry{
		ID:           taskID,
		Kind:         "sql_folder",
		Title:        fmt.Sprintf("SQL Folder Batch (%d files)", len(req.FilePaths)),
		ConnectionID: req.ConnectionID,
		Status:       status,
		Progress:     100,
		Summary:      fmt.Sprintf("%d/%d files succeeded (%d statements)", batchRes.SucceededFiles, batchRes.TotalFiles, batchRes.TotalStatements),
		Error:        errMsg,
		DurationMs:   batchRes.DurationMs,
		StartedAt:    started,
		CompletedAt:  time.Now().UTC(),
	})
	return batchRes, nil
}

// MARK: - Redis Pub/Sub Monitor

func (s *Service) RedisPublish(ctx context.Context, connectionID, channel, payload string) (int64, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return 0, err
	}
	if ac.cfg.ReadOnly {
		return 0, fmt.Errorf("%w: Redis PUBLISH is blocked on read-only connection %q", ErrGuardBlocked, ac.cfg.Name)
	}
	if strings.TrimSpace(channel) == "" {
		return 0, fmt.Errorf("channel is required")
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return 0, fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.PublishMessage(ctx, channel, payload)
}

func (s *Service) RedisListChannels(ctx context.Context, connectionID, pattern string) ([]string, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return nil, fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.ListPubSubChannels(ctx, pattern)
}

func (s *Service) RedisPollPubSub(ctx context.Context, connectionID string, channels []string, durationMs int) ([]types.RedisPubSubMessage, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return nil, fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.PollPubSub(ctx, channels, durationMs)
}
