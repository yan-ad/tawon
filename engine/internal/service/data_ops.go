package service

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - Database Object Browser (Views, Triggers, Functions, Procedures, Indexes)

func (s *Service) ListObjects(ctx context.Context, connectionID, database, schema string) ([]types.DatabaseObject, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	objSess, ok := ac.session.(driver.ObjectListingSession)
	if !ok {
		return []types.DatabaseObject{}, nil
	}
	return objSess.ListObjects(ctx, database, schema)
}

// MARK: - Table Structure Designer (CREATE / ALTER TABLE with Dry-Run Preview)

func (s *Service) ApplyTableDesign(ctx context.Context, req types.TableDesignRequest) (*types.TableDesignResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly && !req.DryRun {
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	prof := dialect.For(ac.cfg.Engine)
	stmts, err := prof.BuildTableDesignSQL(req)
	if err != nil {
		return nil, err
	}
	if req.DryRun {
		return &types.TableDesignResult{
			Statements: stmts,
			Applied:    false,
		}, nil
	}

	start := time.Now()
	if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, stmts); err != nil {
		return nil, err
	}
	return &types.TableDesignResult{
		Statements: stmts,
		Applied:    true,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

// MARK: - CSV File Import into Table

func (s *Service) ImportCSV(ctx context.Context, req types.CSVImportRequest) (*types.CSVImportResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly {
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(req.FilePath)), ".xlsx") {
		return s.importXLSXIntoTable(ctx, ac, req)
	}
	f, err := os.Open(req.FilePath)
	if err != nil {
		return nil, fmt.Errorf("open csv %q: %w", req.FilePath, err)
	}
	defer f.Close()

	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1

	firstRow, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read csv header: %w", err)
	}

	var headers []string
	var pendingFirstDataRow []string
	if req.HasHeader {
		headers = make([]string, len(firstRow))
		for i, h := range firstRow {
			h = strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF"))
			if h == "" {
				h = fmt.Sprintf("col_%d", i+1)
			}
			headers[i] = h
		}
	} else {
		headers = make([]string, len(firstRow))
		for i := range firstRow {
			headers[i] = fmt.Sprintf("col_%d", i+1)
		}
		pendingFirstDataRow = firstRow
	}

	// Map CSV headers -> target columns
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
			cols[i] = types.ColumnInfo{
				Name:            name,
				DataType:        "TEXT",
				Nullable:        true,
				OrdinalPosition: i + 1,
			}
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

	enqueueRow := func(rec []string) error {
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
			return err
		}
		batch = append(batch, stmt)
		if len(batch) >= batchSize {
			return flush()
		}
		return nil
	}

	if pendingFirstDataRow != nil {
		if err := enqueueRow(pendingFirstDataRow); err != nil {
			return nil, err
		}
	}

	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read csv row: %w", err)
		}
		if err := enqueueRow(rec); err != nil {
			return nil, err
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

// MARK: - Cross-Database Table Data Transfer

func (s *Service) TransferTableData(ctx context.Context, req types.DataTransferRequest) (*types.DataTransferResult, error) {
	srcConn, err := s.getActive(req.Source.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("source connection: %w", err)
	}
	dstConn, err := s.getActive(req.Target.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("target connection: %w", err)
	}
	if dstConn.cfg.ReadOnly {
		return nil, fmt.Errorf("%w: target connection %q is read-only", ErrGuardBlocked, dstConn.cfg.Name)
	}

	start := time.Now()
	targetTable := req.TargetTable
	if targetTable == "" {
		targetTable = req.SourceTable
	}
	dstProf := dialect.For(dstConn.cfg.Engine)
	createdTable := false

	if req.CreateIfNeeded {
		srcSt, err := srcConn.session.GetTableStructure(ctx, req.Source.Database, req.Source.Schema, req.SourceTable)
		if err == nil && srcSt != nil {
			cloned := *srcSt
			cloned.Table = targetTable
			createSQL := dstProf.BuildCreateTableSQL(req.Target.Database, req.Target.Schema, &cloned)
			if _, createErr := dstConn.session.ExecBatch(ctx, req.Target.Database, req.Target.Schema, []string{createSQL}); createErr == nil {
				createdTable = true
			}
		}
	}

	if req.TruncateTarget {
		delSQL := fmt.Sprintf("DELETE FROM %s;", dstProf.QualifyTable(req.Target.Database, req.Target.Schema, targetTable))
		if _, err := dstConn.session.ExecBatch(ctx, req.Target.Database, req.Target.Schema, []string{delSQL}); err != nil {
			return nil, fmt.Errorf("clear target table: %w", err)
		}
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 5000
	}
	srcProf := dialect.For(srcConn.cfg.Engine)
	selectSQL := srcProf.BuildSelectTable(req.Source.Database, req.Source.Schema, req.SourceTable, "", "", limit, 0)
	dataRes, err := srcConn.session.Query(ctx, req.Source.Database, req.Source.Schema, selectSQL, limit)
	if err != nil {
		return nil, fmt.Errorf("read source rows: %w", err)
	}

	stmts := make([]string, 0, len(dataRes.Rows))
	for _, row := range dataRes.Rows {
		vals := make(map[string]any, len(dataRes.Columns))
		for i, col := range dataRes.Columns {
			if i < len(row) {
				vals[col.Name] = cellToRawValue(row[i])
			}
		}
		stmt, err := dstProf.BuildMutationSQL(req.Target.Database, req.Target.Schema, targetTable, types.RowMutation{
			Kind:   types.MutationInsert,
			Values: vals,
		})
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, stmt)
	}

	var transferred int64
	const chunkSize = 200
	for i := 0; i < len(stmts); i += chunkSize {
		end := min(i+chunkSize, len(stmts))
		if _, err := dstConn.session.ExecBatch(ctx, req.Target.Database, req.Target.Schema, stmts[i:end]); err != nil {
			return nil, fmt.Errorf("write target batch: %w", err)
		}
		transferred += int64(end - i)
	}

	return &types.DataTransferResult{
		TransferredRows: transferred,
		DurationMs:      time.Since(start).Milliseconds(),
		CreatedTable:    createdTable,
	}, nil
}

// MARK: - Row-Level Data Compare & Sync SQL

func (s *Service) CompareTableData(ctx context.Context, req types.DataCompareRequest) (*types.DataCompareResult, error) {
	srcConn, err := s.getActive(req.Source.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("source connection: %w", err)
	}
	dstConn, err := s.getActive(req.Target.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("target connection: %w", err)
	}

	targetTable := req.TargetTable
	if targetTable == "" {
		targetTable = req.SourceTable
	}
	srcSt, err := srcConn.session.GetTableStructure(ctx, req.Source.Database, req.Source.Schema, req.SourceTable)
	if err != nil {
		return nil, fmt.Errorf("inspect source table: %w", err)
	}
	pkCols := make([]string, 0)
	for _, c := range srcSt.Columns {
		if c.PrimaryKey {
			pkCols = append(pkCols, c.Name)
		}
	}
	if len(pkCols) == 0 && len(srcSt.Columns) > 0 {
		pkCols = append(pkCols, srcSt.Columns[0].Name)
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 2000
	}
	srcProf := dialect.For(srcConn.cfg.Engine)
	dstProf := dialect.For(dstConn.cfg.Engine)

	srcRes, err := srcConn.session.Query(ctx, req.Source.Database, req.Source.Schema,
		srcProf.BuildSelectTable(req.Source.Database, req.Source.Schema, req.SourceTable, "", "", limit, 0), limit)
	if err != nil {
		return nil, fmt.Errorf("read source rows: %w", err)
	}
	dstRes, err := dstConn.session.Query(ctx, req.Target.Database, req.Target.Schema,
		dstProf.BuildSelectTable(req.Target.Database, req.Target.Schema, targetTable, "", "", limit, 0), limit)
	if err != nil {
		return nil, fmt.Errorf("read target rows: %w", err)
	}

	srcRows := indexRowsByPK(srcRes, pkCols)
	dstRows := indexRowsByPK(dstRes, pkCols)

	allKeysSet := make(map[string]struct{})
	for k := range srcRows {
		allKeysSet[k] = struct{}{}
	}
	for k := range dstRows {
		allKeysSet[k] = struct{}{}
	}
	allKeys := make([]string, 0, len(allKeysSet))
	for k := range allKeysSet {
		allKeys = append(allKeys, k)
	}
	sort.Strings(allKeys)

	out := &types.DataCompareResult{
		Rows:    make([]types.RowDiffEntry, 0),
		SyncSQL: make([]string, 0),
	}

	for _, key := range allKeys {
		srcRow, inSrc := srcRows[key]
		dstRow, inDst := dstRows[key]

		switch {
		case inSrc && !inDst:
			out.OnlyInSource++
			out.Rows = append(out.Rows, types.RowDiffEntry{KeyDisplay: key, Change: "onlyInSource"})
			if sql, err := dstProf.BuildMutationSQL(req.Target.Database, req.Target.Schema, targetTable, types.RowMutation{
				Kind:   types.MutationInsert,
				Values: srcRow.rawMap,
			}); err == nil {
				out.SyncSQL = append(out.SyncSQL, sql)
			}

		case !inSrc && inDst:
			out.OnlyInTarget++
			out.Rows = append(out.Rows, types.RowDiffEntry{KeyDisplay: key, Change: "onlyInTarget"})
			if sql, err := dstProf.BuildMutationSQL(req.Target.Database, req.Target.Schema, targetTable, types.RowMutation{
				Kind:       types.MutationDelete,
				PrimaryKey: dstRow.pkMap,
			}); err == nil {
				out.SyncSQL = append(out.SyncSQL, sql)
			}

		default:
			diffs := make(map[string]string)
			changedVals := make(map[string]any)
			for col, srcDisp := range srcRow.dispMap {
				dstDisp := dstRow.dispMap[col]
				if srcDisp != dstDisp {
					diffs[col] = fmt.Sprintf("%s → %s", dstDisp, srcDisp)
					changedVals[col] = srcRow.rawMap[col]
				}
			}
			if len(diffs) == 0 {
				out.Identical++
			} else {
				out.Modified++
				out.Rows = append(out.Rows, types.RowDiffEntry{
					KeyDisplay:     key,
					Change:         "modified",
					ChangedColumns: diffs,
				})
				if sql, err := dstProf.BuildMutationSQL(req.Target.Database, req.Target.Schema, targetTable, types.RowMutation{
					Kind:       types.MutationUpdate,
					PrimaryKey: srcRow.pkMap,
					Values:     changedVals,
				}); err == nil {
					out.SyncSQL = append(out.SyncSQL, sql)
				}
			}
		}
	}

	out.Summary = fmt.Sprintf("%d to insert, %d modified, %d to delete (%d identical)",
		out.OnlyInSource, out.Modified, out.OnlyInTarget, out.Identical)
	return out, nil
}

type indexedRow struct {
	pkMap   map[string]any
	rawMap  map[string]any
	dispMap map[string]string
}

func indexRowsByPK(res *types.QueryResult, pkCols []string) map[string]indexedRow {
	out := make(map[string]indexedRow, len(res.Rows))
	for _, row := range res.Rows {
		rawMap := make(map[string]any, len(res.Columns))
		dispMap := make(map[string]string, len(res.Columns))
		for i, col := range res.Columns {
			if i < len(row) {
				rawMap[col.Name] = cellToRawValue(row[i])
				dispMap[col.Name] = row[i].Display
			}
		}
		pkMap := make(map[string]any, len(pkCols))
		pkParts := make([]string, len(pkCols))
		for i, pk := range pkCols {
			pkMap[pk] = rawMap[pk]
			pkParts[i] = fmt.Sprintf("%s=%s", pk, dispMap[pk])
		}
		out[strings.Join(pkParts, ", ")] = indexedRow{pkMap: pkMap, rawMap: rawMap, dispMap: dispMap}
	}
	return out
}

func cellToRawValue(c types.CellValue) any {
	if c.Kind == types.CellNull {
		return nil
	}
	if c.Raw != nil {
		return c.Raw
	}
	return c.Display
}

// MARK: - SQL File Runner

func (s *Service) ExecuteSQLFile(ctx context.Context, connectionID, database, schema, filePath string) (*types.ScriptResult, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read sql file %q: %w", filePath, err)
	}
	return s.ExecuteScript(ctx, types.QueryRequest{
		ConnectionID: connectionID,
		Database:     database,
		Schema:       schema,
		SQL:          string(raw),
	})
}

// MARK: - Specialized Redis Browser Operations

func (s *Service) RedisScanKeys(ctx context.Context, connectionID, pattern string, limit int) ([]types.RedisKeySummary, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return nil, fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.ScanKeys(ctx, pattern, limit)
}

func (s *Service) RedisGetKey(ctx context.Context, connectionID, key string) (*types.RedisKeyDetail, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return nil, fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.GetKeyDetail(ctx, key)
}

func (s *Service) RedisSetKey(ctx context.Context, connectionID, key, value string, ttlSeconds int64) error {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.SetStringKey(ctx, key, value, ttlSeconds)
}

func (s *Service) RedisSetTTL(ctx context.Context, connectionID, key string, ttlSeconds int64) error {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.SetKeyTTL(ctx, key, ttlSeconds)
}

func (s *Service) RedisDeleteKey(ctx context.Context, connectionID, key string) error {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	rs, ok := ac.session.(driver.RedisSession)
	if !ok {
		return fmt.Errorf("connection %q is not a Redis session", ac.cfg.Name)
	}
	return rs.DeleteKey(ctx, key)
}
