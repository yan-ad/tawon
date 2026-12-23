package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - Manual Transaction Sessions

// BeginTransaction starts a pinned manual transaction scoped to a workspace tab.
func (s *Service) BeginTransaction(ctx context.Context, tabID, connectionID, database, schema string) (*types.TxStatus, error) {
	if tabID == "" {
		return nil, fmt.Errorf("tabId is required")
	}
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	txSess, ok := ac.session.(driver.TransactionalSession)
	if !ok {
		return nil, fmt.Errorf("engine %q does not support manual transactions", ac.cfg.Engine)
	}

	s.txMu.Lock()
	if prev, exists := s.txs[tabID]; exists {
		_ = prev.handle.Rollback()
		delete(s.txs, tabID)
	}
	s.txMu.Unlock()

	handle, err := txSess.BeginTx(ctx, database, schema)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}

	s.txMu.Lock()
	s.txs[tabID] = &activeTx{connectionID: connectionID, handle: handle}
	s.txMu.Unlock()

	return &types.TxStatus{TabID: tabID, Active: true, StatementCount: 0}, nil
}

// CommitTransaction commits a tab's active manual transaction.
func (s *Service) CommitTransaction(tabID string) (*types.TxStatus, error) {
	s.txMu.Lock()
	tx, ok := s.txs[tabID]
	if ok {
		delete(s.txs, tabID)
	}
	s.txMu.Unlock()
	if !ok {
		return &types.TxStatus{TabID: tabID, Active: false}, nil
	}
	if err := tx.handle.Commit(); err != nil {
		return nil, fmt.Errorf("commit transaction: %w", err)
	}
	return &types.TxStatus{TabID: tabID, Active: false, StatementCount: tx.statementCount}, nil
}

// RollbackTransaction rolls back a tab's active manual transaction.
func (s *Service) RollbackTransaction(tabID string) (*types.TxStatus, error) {
	s.txMu.Lock()
	tx, ok := s.txs[tabID]
	if ok {
		delete(s.txs, tabID)
	}
	s.txMu.Unlock()
	if !ok {
		return &types.TxStatus{TabID: tabID, Active: false}, nil
	}
	if err := tx.handle.Rollback(); err != nil {
		return nil, fmt.Errorf("rollback transaction: %w", err)
	}
	return &types.TxStatus{TabID: tabID, Active: false, StatementCount: tx.statementCount}, nil
}

// MARK: - Multi-Statement Script Execution

// ExecuteScript splits a SQL script into statements and executes them sequentially,
// returning per-statement results and timings.
func (s *Service) ExecuteScript(ctx context.Context, req types.QueryRequest) (*types.ScriptResult, error) {
	spans := dialect.SplitStatements(req.SQL)
	if len(spans) == 0 {
		return &types.ScriptResult{Statements: []types.ScriptStatementResult{}}, nil
	}

	totalStart := time.Now()
	out := &types.ScriptResult{
		Statements: make([]types.ScriptStatementResult, 0, len(spans)),
	}

	for idx, span := range spans {
		stmtReq := req
		stmtReq.SQL = span.SQL
		start := time.Now()
		res, err := s.ExecuteQuery(ctx, stmtReq)
		dur := time.Since(start).Milliseconds()

		item := types.ScriptStatementResult{
			Index:      idx,
			SQL:        span.SQL,
			DurationMs: dur,
		}
		if err != nil {
			item.Error = err.Error()
			out.Statements = append(out.Statements, item)
			failIdx := idx
			out.FailedIndex = &failIdx
			break
		}
		item.Result = res
		out.Statements = append(out.Statements, item)
	}
	out.TotalDurationMs = time.Since(totalStart).Milliseconds()
	return out, nil
}

// MARK: - Visual Explain Query Plan

// ExplainQuery runs the dialect-specific EXPLAIN command and parses it into a structured plan tree.
func (s *Service) ExplainQuery(ctx context.Context, req types.QueryRequest) (*types.ExplainResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	prof := dialect.For(ac.cfg.Engine)
	explainSQL := prof.BuildExplainSQL(req.SQL)

	start := time.Now()
	res, err := ac.session.Query(ctx, req.Database, req.Schema, explainSQL, 500)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		return nil, err
	}

	nodes, rawText := parseExplainResult(ac.cfg.Engine, res)
	return &types.ExplainResult{
		Engine:     ac.cfg.Engine,
		SQL:        explainSQL,
		Nodes:      nodes,
		RawText:    rawText,
		DurationMs: dur,
	}, nil
}

func parseExplainResult(engine types.EngineKind, res *types.QueryResult) ([]types.ExplainNode, string) {
	var rawLines []string
	for _, row := range res.Rows {
		parts := make([]string, 0, len(row))
		for _, cell := range row {
			parts = append(parts, cell.Display)
		}
		rawLines = append(rawLines, strings.Join(parts, " | "))
	}
	rawText := strings.Join(rawLines, "\n")

	switch engine.Family() {
	case types.EnginePostgres:
		if len(res.Rows) > 0 && len(res.Rows[0]) > 0 {
			var plans []struct {
				Plan map[string]any `json:"Plan"`
			}
			if err := json.Unmarshal([]byte(res.Rows[0][0].Display), &plans); err == nil && len(plans) > 0 {
				return []types.ExplainNode{parsePGPlanNode(plans[0].Plan, "0")}, rawText
			}
		}

	case types.EngineSQLite:
		// SQLite EXPLAIN QUERY PLAN returns: id, parent, notused, detail
		nodesByID := make(map[string]*types.ExplainNode)
		parentOf := make(map[string]string)
		order := make([]string, 0, len(res.Rows))
		for i, row := range res.Rows {
			id := fmt.Sprintf("%d", i)
			parent := "0"
			detail := ""
			if len(row) >= 4 {
				id = row[0].Display
				parent = row[1].Display
				detail = row[3].Display
			} else if len(row) > 0 {
				detail = row[len(row)-1].Display
			}
			op, target := splitSQLiteExplainDetail(detail)
			nodesByID[id] = &types.ExplainNode{
				ID:        id,
				Operation: op,
				Target:    target,
				Detail:    detail,
			}
			parentOf[id] = parent
			order = append(order, id)
		}
		var roots []types.ExplainNode
		for _, id := range order {
			pID := parentOf[id]
			if pNode, ok := nodesByID[pID]; ok && pID != id {
				pNode.Children = append(pNode.Children, *nodesByID[id])
			} else {
				roots = append(roots, *nodesByID[id])
			}
		}
		if len(roots) > 0 {
			return roots, rawText
		}
	}

	// Generic fallback: one node per returned row
	nodes := make([]types.ExplainNode, 0, len(res.Rows))
	for i, line := range rawLines {
		nodes = append(nodes, types.ExplainNode{
			ID:        fmt.Sprintf("%d", i),
			Operation: "Step",
			Detail:    line,
		})
	}
	return nodes, rawText
}

func parsePGPlanNode(m map[string]any, id string) types.ExplainNode {
	node := types.ExplainNode{
		ID:        id,
		Operation: fmt.Sprintf("%v", m["Node Type"]),
	}
	if rel, ok := m["Relation Name"].(string); ok {
		node.Target = rel
	}
	if cond, ok := m["Filter"].(string); ok {
		node.Detail = cond
	} else if idx, ok := m["Index Name"].(string); ok {
		node.Detail = "Index: " + idx
	}
	if cost, ok := m["Total Cost"].(float64); ok {
		node.Cost = &cost
	}
	if rows, ok := m["Plan Rows"].(float64); ok {
		r := int64(rows)
		node.Rows = &r
	}
	if children, ok := m["Plans"].([]any); ok {
		for idx, ch := range children {
			if childMap, ok := ch.(map[string]any); ok {
				node.Children = append(node.Children, parsePGPlanNode(childMap, fmt.Sprintf("%s.%d", id, idx)))
			}
		}
	}
	return node
}

func splitSQLiteExplainDetail(detail string) (string, string) {
	upper := strings.ToUpper(detail)
	for _, prefix := range []string{"SEARCH ", "SCAN ", "USE TEMP B-TREE ", "COMPOUND ", "CO-ROUTINE "} {
		if strings.HasPrefix(upper, prefix) {
			return strings.TrimSpace(prefix), strings.TrimSpace(detail[len(prefix):])
		}
	}
	return "PLAN", detail
}

// MARK: - ER Diagram Graph Builder

// BuildERDiagram inspects tables, columns, and foreign keys in a database/schema and computes
// clean grid layout positions for the native ER Diagram canvas.
func (s *Service) BuildERDiagram(ctx context.Context, connectionID, database, schema string) (*types.ERDiagram, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	tables, err := ac.session.ListTables(ctx, database, schema)
	if err != nil {
		return nil, err
	}

	nodes := make([]types.ERTableNode, 0, len(tables))
	edges := make([]types.ERRelationEdge, 0)

	// Cap at 80 tables for snappy diagram layout
	maxTables := min(len(tables), 80)
	gridCols := max(int(math.Ceil(math.Sqrt(float64(max(maxTables, 1))))), 2)
	const cardSpacingX = 310.0
	const cardSpacingY = 270.0

	for i := 0; i < maxTables; i++ {
		tbl := tables[i]
		if strings.EqualFold(tbl.TableType, "VIEW") {
			continue
		}
		st, err := ac.session.GetTableStructure(ctx, database, tbl.Schema, tbl.Name)
		if err != nil || st == nil {
			continue
		}
		col := len(nodes) % gridCols
		row := len(nodes) / gridCols
		nodes = append(nodes, types.ERTableNode{
			Schema:  tbl.Schema,
			Table:   tbl.Name,
			Columns: st.Columns,
			X:       60 + float64(col)*cardSpacingX,
			Y:       60 + float64(row)*cardSpacingY,
		})
		for fkIdx, fk := range st.ForeignKeys {
			edges = append(edges, types.ERRelationEdge{
				ID:            fmt.Sprintf("%s_%s_%d", tbl.Name, fk.Name, fkIdx),
				Name:          fk.Name,
				SourceSchema:  tbl.Schema,
				SourceTable:   tbl.Name,
				SourceColumns: fk.Columns,
				TargetSchema:  fk.ReferencedSchema,
				TargetTable:   fk.ReferencedTable,
				TargetColumns: fk.ReferencedCols,
				OnDelete:      fk.OnDelete,
				OnUpdate:      fk.OnUpdate,
			})
		}
	}

	return &types.ERDiagram{
		Database: database,
		Schema:   schema,
		Nodes:    nodes,
		Edges:    edges,
	}, nil
}

// MARK: - Schema Diff & Target-Dialect Migration DDL

// DiffSchemas compares source vs target tables & columns and generates target-dialect DDL.
func (s *Service) DiffSchemas(ctx context.Context, req types.SchemaDiffRequest) (*types.SchemaDiffResult, error) {
	srcConn, err := s.getActive(req.Source.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("source connection: %w", err)
	}
	dstConn, err := s.getActive(req.Target.ConnectionID)
	if err != nil {
		return nil, fmt.Errorf("target connection: %w", err)
	}

	srcTables, err := srcConn.session.ListTables(ctx, req.Source.Database, req.Source.Schema)
	if err != nil {
		return nil, fmt.Errorf("list source tables: %w", err)
	}
	dstTables, err := dstConn.session.ListTables(ctx, req.Target.Database, req.Target.Schema)
	if err != nil {
		return nil, fmt.Errorf("list target tables: %w", err)
	}

	srcMap := make(map[string]types.TableInfo)
	for _, t := range srcTables {
		if strings.EqualFold(t.TableType, "TABLE") {
			srcMap[t.Name] = t
		}
	}
	dstMap := make(map[string]types.TableInfo)
	for _, t := range dstTables {
		if strings.EqualFold(t.TableType, "TABLE") {
			dstMap[t.Name] = t
		}
	}

	allNamesSet := make(map[string]struct{})
	for n := range srcMap {
		allNamesSet[n] = struct{}{}
	}
	for n := range dstMap {
		allNamesSet[n] = struct{}{}
	}
	allNames := make([]string, 0, len(allNamesSet))
	for n := range allNamesSet {
		allNames = append(allNames, n)
	}
	sort.Strings(allNames)

	dstProf := dialect.For(dstConn.cfg.Engine)
	diffTables := make([]types.TableDiffEntry, 0, len(allNames))
	allSQL := make([]string, 0)
	addedCount, modifiedCount, removedCount := 0, 0, 0

	for _, name := range allNames {
		srcT, inSrc := srcMap[name]
		dstT, inDst := dstMap[name]

		switch {
		case inSrc && !inDst:
			addedCount++
			st, _ := srcConn.session.GetTableStructure(ctx, req.Source.Database, srcT.Schema, name)
			stmt := dstProf.BuildCreateTableSQL(req.Target.Database, req.Target.Schema, st)
			var stmts []string
			if stmt != "" {
				stmts = append(stmts, stmt)
				allSQL = append(allSQL, stmt)
			}
			diffTables = append(diffTables, types.TableDiffEntry{
				TableName:    name,
				Change:       "added",
				MigrationSQL: stmts,
			})

		case !inSrc && inDst:
			removedCount++
			stmt := dstProf.BuildDropTableSQL(req.Target.Database, req.Target.Schema, name)
			diffTables = append(diffTables, types.TableDiffEntry{
				TableName:    name,
				Change:       "removed",
				MigrationSQL: []string{"-- Review before dropping:\n-- " + stmt},
			})

		default:
			srcSt, err1 := srcConn.session.GetTableStructure(ctx, req.Source.Database, srcT.Schema, name)
			dstSt, err2 := dstConn.session.GetTableStructure(ctx, req.Target.Database, dstT.Schema, name)
			if err1 != nil || err2 != nil || srcSt == nil || dstSt == nil {
				continue
			}
			colDiffs, stmts := diffTableColumns(dstProf, req.Target.Database, req.Target.Schema, name, srcSt.Columns, dstSt.Columns)
			if len(colDiffs) == 0 {
				diffTables = append(diffTables, types.TableDiffEntry{
					TableName: name,
					Change:    "unchanged",
				})
			} else {
				modifiedCount++
				allSQL = append(allSQL, stmts...)
				diffTables = append(diffTables, types.TableDiffEntry{
					TableName:    name,
					Change:       "modified",
					ColumnDiffs:  colDiffs,
					MigrationSQL: stmts,
				})
			}
		}
	}

	return &types.SchemaDiffResult{
		SourceEngine: srcConn.cfg.Engine,
		TargetEngine: dstConn.cfg.Engine,
		Tables:       diffTables,
		MigrationSQL: allSQL,
		Summary:      fmt.Sprintf("%d added, %d modified, %d removed", addedCount, modifiedCount, removedCount),
	}, nil
}

func diffTableColumns(dstProf dialect.Profile, db, schema, table string, srcCols, dstCols []types.ColumnInfo) ([]types.ColumnDiffEntry, []string) {
	srcMap := make(map[string]types.ColumnInfo, len(srcCols))
	for _, c := range srcCols {
		srcMap[strings.ToLower(c.Name)] = c
	}
	dstMap := make(map[string]types.ColumnInfo, len(dstCols))
	for _, c := range dstCols {
		dstMap[strings.ToLower(c.Name)] = c
	}

	var diffs []types.ColumnDiffEntry
	var stmts []string

	for _, sc := range srcCols {
		key := strings.ToLower(sc.Name)
		dc, exists := dstMap[key]
		if !exists {
			diffs = append(diffs, types.ColumnDiffEntry{
				ColumnName: sc.Name,
				Change:     "added",
				SourceType: sc.DataType,
				Detail:     "Missing in target",
			})
			stmts = append(stmts, dstProf.BuildAddColumnSQL(db, schema, table, sc))
			continue
		}
		if !strings.EqualFold(sc.DataType, dc.DataType) || sc.Nullable != dc.Nullable {
			diffs = append(diffs, types.ColumnDiffEntry{
				ColumnName: sc.Name,
				Change:     "modified",
				SourceType: sc.DataType,
				TargetType: dc.DataType,
				Detail:     fmt.Sprintf("type: %s → %s, nullable: %v → %v", dc.DataType, sc.DataType, dc.Nullable, sc.Nullable),
			})
		}
	}

	for _, dc := range dstCols {
		if _, exists := srcMap[strings.ToLower(dc.Name)]; !exists {
			diffs = append(diffs, types.ColumnDiffEntry{
				ColumnName: dc.Name,
				Change:     "removed",
				TargetType: dc.DataType,
				Detail:     "Extra column in target",
			})
		}
	}
	return diffs, stmts
}

// MARK: - Global Database Object Search

// SearchObjects finds tables, views, and columns matching query across all connected sessions.
func (s *Service) SearchObjects(ctx context.Context, query string, limit int) ([]types.ObjectSearchHit, error) {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return []types.ObjectSearchHit{}, nil
	}
	if limit <= 0 {
		limit = 50
	}

	s.mu.RLock()
	activeList := make([]*activeConnection, 0, len(s.connections))
	for _, ac := range s.connections {
		activeList = append(activeList, ac)
	}
	s.mu.RUnlock()

	hits := make([]types.ObjectSearchHit, 0)
	for _, ac := range activeList {
		dbs, err := ac.session.ListDatabases(ctx)
		if err != nil {
			continue
		}
		for _, db := range dbs {
			tables, err := ac.session.ListTables(ctx, db.Name, "")
			if err != nil {
				continue
			}
			for _, tbl := range tables {
				if strings.Contains(strings.ToLower(tbl.Name), needle) {
					hits = append(hits, types.ObjectSearchHit{
						ConnectionID:   ac.cfg.ID,
						ConnectionName: ac.cfg.Name,
						Database:       db.Name,
						Schema:         tbl.Schema,
						Table:          tbl.Name,
						Kind:           tbl.TableType,
					})
					if len(hits) >= limit {
						return hits, nil
					}
				}
			}
		}
	}
	return hits, nil
}

// MARK: - Connection Export / Import (Redacted Profiles)

// ExportConnectionsJSON exports all saved connection profiles without secrets.
func (s *Service) ExportConnectionsJSON(ctx context.Context) (string, error) {
	conns, err := s.store.ListConnections(ctx)
	if err != nil {
		return "", err
	}
	redacted := make([]types.ConnectionConfig, len(conns))
	for i, c := range conns {
		redacted[i] = c.Redacted()
	}
	b, err := json.MarshalIndent(redacted, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ImportConnectionsJSON imports connection profiles from a JSON array.
func (s *Service) ImportConnectionsJSON(ctx context.Context, payload string) (int, error) {
	var list []types.ConnectionConfig
	if err := json.Unmarshal([]byte(payload), &list); err != nil {
		return 0, fmt.Errorf("invalid connections JSON: %w", err)
	}
	count := 0
	for _, c := range list {
		c.ID = "" // assign fresh ID on import so existing profiles aren't clobbered
		if _, err := s.SaveConnection(ctx, c); err == nil {
			count++
		}
	}
	return count, nil
}
