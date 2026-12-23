package service

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/types"
	"github.com/tawon-app/tawon/engine/internal/xlsx"
)

const workspaceSettingsKey = "workspace_settings"

// MARK: - Workspace & Editor Settings

// GetWorkspaceSettings loads persisted workspace preferences or returns defaults.
func (s *Service) GetWorkspaceSettings(ctx context.Context) (types.WorkspaceSettings, error) {
	cfg := types.DefaultWorkspaceSettings()
	if s.store == nil {
		return cfg, nil
	}
	found, err := s.store.LoadSetting(ctx, workspaceSettingsKey, &cfg)
	if err != nil {
		return types.DefaultWorkspaceSettings(), err
	}
	if !found {
		return types.DefaultWorkspaceSettings(), nil
	}
	return normalizeWorkspaceSettings(cfg), nil
}

// SaveWorkspaceSettings validates and persists workspace preferences in workspace.sqlite.
func (s *Service) SaveWorkspaceSettings(ctx context.Context, cfg types.WorkspaceSettings) (types.WorkspaceSettings, error) {
	cfg = normalizeWorkspaceSettings(cfg)
	if s.store == nil {
		return cfg, nil
	}
	if err := s.store.SaveSetting(ctx, workspaceSettingsKey, cfg); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func normalizeWorkspaceSettings(cfg types.WorkspaceSettings) types.WorkspaceSettings {
	def := types.DefaultWorkspaceSettings()
	if cfg.EditorFontSize <= 0 {
		cfg.EditorFontSize = def.EditorFontSize
	}
	if cfg.EditorFontSize < 10 {
		cfg.EditorFontSize = 10
	}
	if cfg.EditorFontSize > 24 {
		cfg.EditorFontSize = 24
	}
	if cfg.EditorTabSize <= 0 {
		cfg.EditorTabSize = def.EditorTabSize
	}
	if cfg.EditorTabSize < 2 {
		cfg.EditorTabSize = 2
	}
	if cfg.EditorTabSize > 8 {
		cfg.EditorTabSize = 8
	}
	if cfg.DefaultRowLimit <= 0 {
		cfg.DefaultRowLimit = def.DefaultRowLimit
	}
	if cfg.DefaultRowLimit < 50 {
		cfg.DefaultRowLimit = 50
	}
	if cfg.DefaultRowLimit > 100000 {
		cfg.DefaultRowLimit = 100000
	}
	if cfg.QueryTimeoutSeconds <= 0 {
		cfg.QueryTimeoutSeconds = def.QueryTimeoutSeconds
	}
	if cfg.QueryTimeoutSeconds < 5 {
		cfg.QueryTimeoutSeconds = 5
	}
	if cfg.QueryTimeoutSeconds > 3600 {
		cfg.QueryTimeoutSeconds = 3600
	}
	cfg.NullDisplayLabel = strings.TrimSpace(cfg.NullDisplayLabel)
	if cfg.NullDisplayLabel == "" {
		cfg.NullDisplayLabel = def.NullDisplayLabel
	}
	switch cfg.SafeWritePolicy {
	case "read_only", "safe_write", "high_risk_write":
	default:
		cfg.SafeWritePolicy = def.SafeWritePolicy
	}
	return cfg
}

// MARK: - Table Management: Duplicate & Rename Table

// DuplicateTable clones a table's DDL (and optionally copies all rows) into a new table in the same database/schema.
func (s *Service) DuplicateTable(ctx context.Context, req types.DuplicateTableRequest) (*types.DuplicateTableResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly {
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	srcName := strings.TrimSpace(req.SourceTable)
	dstName := strings.TrimSpace(req.TargetTable)
	if srcName == "" || dstName == "" {
		return nil, fmt.Errorf("both sourceTable and targetTable are required")
	}
	if strings.EqualFold(srcName, dstName) {
		return nil, fmt.Errorf("targetTable must differ from sourceTable")
	}

	start := time.Now()
	st, err := ac.session.GetTableStructure(ctx, req.Database, req.Schema, srcName)
	if err != nil {
		return nil, fmt.Errorf("inspect source table %q: %w", srcName, err)
	}
	prof := dialect.For(ac.cfg.Engine)
	cloned := *st
	cloned.Table = dstName
	createSQL := prof.BuildCreateTableSQL(req.Database, req.Schema, &cloned)

	if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, []string{createSQL}); err != nil {
		s.recordAudit(ac.cfg, "ddl", req.Database, fmt.Sprintf("DUPLICATE TABLE %s -> %s", srcName, dstName), 0, time.Since(start).Milliseconds(), "error", err.Error())
		return nil, fmt.Errorf("duplicate table %q -> %q: %w", srcName, dstName, err)
	}
	var copiedRows int64
	if req.CopyData {
		srcQual := prof.QualifyTable(req.Database, req.Schema, srcName)
		dstQual := prof.QualifyTable(req.Database, req.Schema, dstName)
		copySQL := fmt.Sprintf("INSERT INTO %s SELECT * FROM %s;", dstQual, srcQual)
		affected, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, []string{copySQL})
		if err != nil {
			s.recordAudit(ac.cfg, "ddl", req.Database, fmt.Sprintf("DUPLICATE TABLE %s -> %s (copy data)", srcName, dstName), 0, time.Since(start).Milliseconds(), "error", err.Error())
			return nil, fmt.Errorf("copy rows %q -> %q: %w", srcName, dstName, err)
		}
		copiedRows = affected
	}
	dur := time.Since(start).Milliseconds()
	s.recordAudit(ac.cfg, "ddl", req.Database, fmt.Sprintf("DUPLICATE TABLE %s -> %s (copyData=%v)", srcName, dstName, req.CopyData), copiedRows, dur, "ok", "")

	return &types.DuplicateTableResult{
		SourceTable: srcName,
		TargetTable: dstName,
		CopiedRows:  copiedRows,
		DurationMs:  dur,
	}, nil
}

// RenameTable renames an existing table using dialect-specific DDL.
func (s *Service) RenameTable(ctx context.Context, req types.RenameTableRequest) error {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	oldName := strings.TrimSpace(req.OldName)
	newName := strings.TrimSpace(req.NewName)
	if oldName == "" || newName == "" {
		return fmt.Errorf("both oldName and newName are required")
	}
	if strings.EqualFold(oldName, newName) {
		return nil
	}

	start := time.Now()
	prof := dialect.For(ac.cfg.Engine)
	oldQual := prof.QualifyTable(req.Database, req.Schema, oldName)
	var renameSQL string
	switch ac.cfg.Engine {
	case types.EngineSQLServer:
		fullOld := oldName
		if req.Schema != "" {
			fullOld = req.Schema + "." + oldName
		}
		renameSQL = fmt.Sprintf("EXEC sp_rename %s, %s;", prof.FormatLiteral(fullOld), prof.FormatLiteral(newName))
	case types.EngineStarRocks:
		renameSQL = fmt.Sprintf("ALTER TABLE %s RENAME %s;", oldQual, prof.QuoteIdent(newName))
	case types.EngineMySQL, types.EngineTiDB, types.EngineDolt:
		newQual := prof.QualifyTable(req.Database, req.Schema, newName)
		renameSQL = fmt.Sprintf("RENAME TABLE %s TO %s;", oldQual, newQual)
	default:
		renameSQL = fmt.Sprintf("ALTER TABLE %s RENAME TO %s;", oldQual, prof.QuoteIdent(newName))
	}

	if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, []string{renameSQL}); err != nil {
		s.recordAudit(ac.cfg, "ddl", req.Database, fmt.Sprintf("RENAME TABLE %s -> %s", oldName, newName), 0, time.Since(start).Milliseconds(), "error", err.Error())
		return fmt.Errorf("rename table %q -> %q: %w", oldName, newName, err)
	}
	s.recordAudit(ac.cfg, "ddl", req.Database, fmt.Sprintf("RENAME TABLE %s -> %s", oldName, newName), 0, time.Since(start).Milliseconds(), "ok", "")
	return nil
}

// MARK: - Excel (.xlsx) Local Analytics & Table Import Helpers

func (s *Service) ingestXLSXFile(ctx context.Context, connectionID, tableName, filePath string) (int64, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return 0, err
	}
	allRows, _, err := xlsx.ReadSheet(filePath, 0)
	if err != nil {
		return 0, err
	}
	if len(allRows) == 0 {
		return 0, fmt.Errorf("excel workbook %q has no rows", filepath.Base(filePath))
	}

	headers := allRows[0]
	colNames := make([]string, len(headers))
	used := make(map[string]int, len(headers))
	for i, h := range headers {
		name := strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF"))
		if name == "" {
			name = fmt.Sprintf("col_%d", i+1)
		}
		if cnt := used[name]; cnt > 0 {
			name = fmt.Sprintf("%s_%d", name, cnt+1)
		}
		used[name]++
		colNames[i] = name
	}

	prof := dialect.For(types.EngineSQLite)
	cols := make([]types.ColumnInfo, len(colNames))
	for i, c := range colNames {
		cols[i] = types.ColumnInfo{Name: c, DataType: "TEXT", Nullable: true, OrdinalPosition: i + 1}
	}
	createSQL := prof.BuildCreateTableSQL("", "", &types.TableStructure{Table: tableName, Columns: cols})
	if _, err := ac.session.ExecBatch(ctx, "", "", []string{createSQL}); err != nil {
		return 0, err
	}

	var (
		batch    []string
		inserted int64
	)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if _, err := ac.session.ExecBatch(ctx, "", "", batch); err != nil {
			return err
		}
		inserted += int64(len(batch))
		batch = batch[:0]
		return nil
	}

	for _, rec := range allRows[1:] {
		if ctx.Err() != nil {
			return inserted, ctx.Err()
		}
		vals := make(map[string]any, len(colNames))
		for i, col := range colNames {
			if i < len(rec) && rec[i] != "" {
				vals[col] = rec[i]
			} else {
				vals[col] = nil
			}
		}
		stmt, err := prof.BuildMutationSQL("", "", tableName, types.RowMutation{
			Kind:   types.MutationInsert,
			Values: vals,
		})
		if err != nil {
			return inserted, err
		}
		batch = append(batch, stmt)
		if len(batch) >= 200 {
			if err := flush(); err != nil {
				return inserted, err
			}
		}
	}
	if err := flush(); err != nil {
		return inserted, err
	}
	return inserted, nil
}

func (s *Service) importXLSXIntoTable(ctx context.Context, ac *activeConnection, req types.CSVImportRequest) (*types.CSVImportResult, error) {
	allRows, _, err := xlsx.ReadSheet(req.FilePath, 0)
	if err != nil {
		return nil, err
	}
	if len(allRows) == 0 {
		return nil, fmt.Errorf("excel file %q is empty", req.FilePath)
	}

	var (
		headers  []string
		dataRows [][]string
	)
	if req.HasHeader {
		headers = make([]string, len(allRows[0]))
		for i, h := range allRows[0] {
			h = strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF"))
			if h == "" {
				h = fmt.Sprintf("col_%d", i+1)
			}
			headers[i] = h
		}
		dataRows = allRows[1:]
	} else {
		headers = make([]string, len(allRows[0]))
		for i := range allRows[0] {
			headers[i] = fmt.Sprintf("col_%d", i+1)
		}
		dataRows = allRows
	}

	targetCols := make([]string, len(headers))
	for i, h := range headers {
		if mapped, ok := req.ColumnMapping[h]; ok && strings.TrimSpace(mapped) != "" {
			targetCols[i] = mapped
		} else {
			targetCols[i] = h
		}
	}

	start := time.Now()
	prof := dialect.For(ac.cfg.Engine)
	createdTable := false
	if req.CreateTable {
		cols := make([]types.ColumnInfo, len(targetCols))
		for i, name := range targetCols {
			cols[i] = types.ColumnInfo{Name: name, DataType: "TEXT", Nullable: true, OrdinalPosition: i + 1}
		}
		createSQL := prof.BuildCreateTableSQL(req.Database, req.Schema, &types.TableStructure{
			Table:   req.Table,
			Columns: cols,
		})
		if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, []string{createSQL}); err != nil {
			return nil, fmt.Errorf("create table %q: %w", req.Table, err)
		}
		createdTable = true
	}

	batchSize := req.BatchSize
	if batchSize <= 0 {
		batchSize = 200
	}
	var (
		batch        []string
		insertedRows int64
	)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, batch); err != nil {
			return err
		}
		insertedRows += int64(len(batch))
		batch = batch[:0]
		return nil
	}

	for _, rec := range dataRows {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		vals := make(map[string]any, len(targetCols))
		for i, colName := range targetCols {
			if i < len(rec) && rec[i] != "" {
				vals[colName] = rec[i]
			} else {
				vals[colName] = nil
			}
		}
		stmt, err := prof.BuildMutationSQL(req.Database, req.Schema, req.Table, types.RowMutation{
			Kind:   types.MutationInsert,
			Values: vals,
		})
		if err != nil {
			return nil, err
		}
		batch = append(batch, stmt)
		if len(batch) >= batchSize {
			if err := flush(); err != nil {
				return nil, err
			}
		}
	}
	if err := flush(); err != nil {
		return nil, err
	}

	return &types.CSVImportResult{
		InsertedRows: insertedRows,
		DurationMs:   time.Since(start).Milliseconds(),
		CreatedTable: createdTable,
		Table:        req.Table,
	}, nil
}
