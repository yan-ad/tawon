package service

import (
	"bufio"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/types"
	"github.com/tawon-app/tawon/engine/internal/xlsx"
)

// MARK: - Synthetic / Mock Data Generator (FK-Aware + Semantic)

var (
	mockFirstNames = []string{"Ada", "Grace", "Linus", "Barbara", "Ken", "Margaret", "Alan", "Donald", "Leslie", "Radia", "Bjarne", "Guido", "Yukihiro", "Brendan", "Anders", "Hedy", "Katherine", "Tim"}
	mockLastNames  = []string{"Lovelace", "Hopper", "Torvalds", "Liskov", "Thompson", "Hamilton", "Turing", "Knuth", "Lamport", "Perlman", "Stroustrup", "Rossum", "Matsumoto", "Eich", "Hejlsberg", "Lamarr", "Johnson", "Berners-Lee"}
	mockDomains    = []string{"tawon.dev", "acme.io", "cloudops.net", "northwind.org", "datastudio.app", "example.com"}
	mockCities     = []string{"San Francisco", "Jakarta", "Tokyo", "London", "Berlin", "Singapore", "New York", "Zurich", "Amsterdam", "Sydney", "Toronto", "Seoul"}
	mockCountries  = []string{"US", "ID", "JP", "GB", "DE", "SG", "CH", "NL", "AU", "CA", "KR"}
	mockStatuses   = []string{"active", "pending", "paid", "completed", "archived", "processing"}
	mockTiers      = []string{"free", "standard", "pro", "enterprise"}
	mockNotes      = []string{"Annual workspace plan", "Auto-renewed subscription", "Imported via batch job", "Verified customer record", "Priority support tier", "Quarterly invoice settled"}
)

// GenerateMockData synthesizes realistic, FK-respecting rows for a table.
func (s *Service) GenerateMockData(ctx context.Context, req types.MockDataRequest) (*types.MockDataResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly && !req.DryRun {
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	if strings.TrimSpace(req.Table) == "" {
		return nil, fmt.Errorf("table name is required")
	}

	rowCount := req.RowCount
	if rowCount <= 0 {
		rowCount = 25
	}
	if rowCount > 10000 {
		rowCount = 10000
	}

	st, err := ac.session.GetTableStructure(ctx, req.Database, req.Schema, req.Table)
	if err != nil {
		return nil, fmt.Errorf("inspect table %q: %w", req.Table, err)
	}
	if len(st.Columns) == 0 {
		return nil, fmt.Errorf("table %q has no columns", req.Table)
	}

	prof := dialect.For(ac.cfg.Engine)

	// Sample existing parent values for foreign keys so child inserts satisfy referential integrity.
	fkPool := make(map[string][]any)
	referencedFKs := 0
	for _, fk := range st.ForeignKeys {
		if len(fk.Columns) == 0 || len(fk.ReferencedCols) == 0 {
			continue
		}
		localCol := fk.Columns[0]
		refCol := fk.ReferencedCols[0]
		refTarget := prof.QualifyTable(req.Database, fk.ReferencedSchema, fk.ReferencedTable)
		sampleSQL := fmt.Sprintf("SELECT DISTINCT %s FROM %s WHERE %s IS NOT NULL LIMIT 500",
			prof.QuoteIdent(refCol), refTarget, prof.QuoteIdent(refCol))
		if prof.UsesTopOrOffsetFetch {
			sampleSQL = fmt.Sprintf("SELECT DISTINCT %s FROM %s WHERE %s IS NOT NULL ORDER BY %s OFFSET 0 ROWS FETCH NEXT 500 ROWS ONLY",
				prof.QuoteIdent(refCol), refTarget, prof.QuoteIdent(refCol), prof.QuoteIdent(refCol))
		}
		if res, err := ac.session.Query(ctx, req.Database, req.Schema, sampleSQL, 500); err == nil && len(res.Rows) > 0 {
			pool := make([]any, 0, len(res.Rows))
			for _, row := range res.Rows {
				if len(row) > 0 && row[0].Kind != types.CellNull {
					if row[0].Raw != nil {
						pool = append(pool, row[0].Raw)
					} else {
						pool = append(pool, row[0].Display)
					}
				}
			}
			if len(pool) > 0 {
				fkPool[strings.ToLower(localCol)] = pool
				referencedFKs++
			}
		}
	}

	// Determine starting offset for integer PKs so we don't collide with existing rows.
	pkStart := make(map[string]int64)
	targetTable := prof.QualifyTable(req.Database, req.Schema, req.Table)
	for _, col := range st.Columns {
		if col.PrimaryKey && isIntegerSQLType(col.DataType) {
			var startVal int64 = 1
			q := fmt.Sprintf("SELECT MAX(%s) FROM %s", prof.QuoteIdent(col.Name), targetTable)
			if res, err := ac.session.Query(ctx, req.Database, req.Schema, q, 1); err == nil && len(res.Rows) > 0 && len(res.Rows[0]) > 0 {
				if res.Rows[0][0].Kind != types.CellNull {
					if parsed, err := strconv.ParseInt(strings.TrimSpace(res.Rows[0][0].Display), 10, 64); err == nil {
						startVal = parsed + 1
					}
				}
			}
			pkStart[col.Name] = startVal
		}
	}

	seed := req.Seed
	if seed == 0 {
		seed = time.Now().UnixNano()
	}
	rng := rand.New(rand.NewPCG(uint64(seed), uint64(seed)^0x9e3779b97f4a7c15))

	start := time.Now()
	statements := make([]string, 0, rowCount)

	for i := 0; i < rowCount; i++ {
		vals := make(map[string]any, len(st.Columns))
		for _, col := range st.Columns {
			// Skip explicit autoincrement PKs when other columns exist
			if col.AutoIncrement && len(st.Columns) > 1 {
				continue
			}
			if pool, ok := fkPool[strings.ToLower(col.Name)]; ok && len(pool) > 0 {
				vals[col.Name] = pool[rng.IntN(len(pool))]
				continue
			}
			if col.PrimaryKey {
				if base, ok := pkStart[col.Name]; ok {
					vals[col.Name] = base + int64(i)
					continue
				}
				vals[col.Name] = uuid.NewString()
				continue
			}
			// Inject occasional NULLs for nullable non-key columns (~10%)
			if col.Nullable && rng.IntN(10) == 0 {
				vals[col.Name] = nil
				continue
			}
			vals[col.Name] = synthesizeColumnValue(rng, col, i)
		}
		stmt, err := prof.BuildMutationSQL(req.Database, req.Schema, req.Table, types.RowMutation{
			Kind:   types.MutationInsert,
			Values: vals,
		})
		if err != nil {
			return nil, fmt.Errorf("build mock insert #%d: %w", i+1, err)
		}
		statements = append(statements, stmt)
	}

	if req.DryRun {
		previewLimit := 50
		if len(statements) < previewLimit {
			previewLimit = len(statements)
		}
		return &types.MockDataResult{
			Table:         req.Table,
			InsertedRows:  0,
			PreviewSQL:    statements[:previewLimit],
			DurationMs:    time.Since(start).Milliseconds(),
			ReferencedFKs: referencedFKs,
		}, nil
	}

	const batchSize = 200
	var inserted int64
	for i := 0; i < len(statements); i += batchSize {
		end := i + batchSize
		if end > len(statements) {
			end = len(statements)
		}
		if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, statements[i:end]); err != nil {
			return nil, fmt.Errorf("insert mock batch at row %d: %w", i+1, err)
		}
		inserted += int64(end - i)
	}

	dur := time.Since(start).Milliseconds()
	s.recordAudit(ac.cfg, "mock", req.Database, fmt.Sprintf("Generated %d mock rows into %s", inserted, req.Table), inserted, dur, "ok", "")
	return &types.MockDataResult{
		Table:         req.Table,
		InsertedRows:  inserted,
		DurationMs:    dur,
		ReferencedFKs: referencedFKs,
	}, nil
}

func isIntegerSQLType(dataType string) bool {
	u := strings.ToUpper(dataType)
	return strings.Contains(u, "INT") || strings.Contains(u, "SERIAL") || u == "NUMBER"
}

func synthesizeColumnValue(rng *rand.Rand, col types.ColumnInfo, rowIdx int) any {
	name := strings.ToLower(col.Name)
	dt := strings.ToUpper(col.DataType)

	// Semantic name matching first
	switch {
	case strings.Contains(name, "email"):
		fn := strings.ToLower(mockFirstNames[rng.IntN(len(mockFirstNames))])
		ln := strings.ToLower(mockLastNames[rng.IntN(len(mockLastNames))])
		dom := mockDomains[rng.IntN(len(mockDomains))]
		return fmt.Sprintf("%s.%s.%d@%s", fn, ln, rowIdx+1000+rng.IntN(9000), dom)
	case strings.Contains(name, "first_name") || name == "firstname":
		return mockFirstNames[rng.IntN(len(mockFirstNames))]
	case strings.Contains(name, "last_name") || name == "lastname":
		return mockLastNames[rng.IntN(len(mockLastNames))]
	case strings.Contains(name, "full_name") || name == "name" || strings.HasSuffix(name, "_name"):
		return mockFirstNames[rng.IntN(len(mockFirstNames))] + " " + mockLastNames[rng.IntN(len(mockLastNames))]
	case strings.Contains(name, "phone") || strings.Contains(name, "tel"):
		return fmt.Sprintf("+1-%03d-%03d-%04d", 200+rng.IntN(799), 200+rng.IntN(799), rng.IntN(10000))
	case strings.Contains(name, "city"):
		return mockCities[rng.IntN(len(mockCities))]
	case strings.Contains(name, "country"):
		return mockCountries[rng.IntN(len(mockCountries))]
	case strings.Contains(name, "url") || strings.Contains(name, "website"):
		return fmt.Sprintf("https://%s/item/%d", mockDomains[rng.IntN(len(mockDomains))], rng.IntN(9999))
	case strings.Contains(name, "uuid") || strings.Contains(name, "guid"):
		return uuid.NewString()
	case strings.Contains(name, "status") || strings.Contains(name, "state"):
		return mockStatuses[rng.IntN(len(mockStatuses))]
	case strings.Contains(name, "tier") || strings.Contains(name, "plan") || strings.Contains(name, "role"):
		return mockTiers[rng.IntN(len(mockTiers))]
	case strings.Contains(name, "note") || strings.Contains(name, "desc") || strings.Contains(name, "comment"):
		return mockNotes[rng.IntN(len(mockNotes))]
	case strings.Contains(name, "json") || strings.Contains(name, "meta") || strings.Contains(dt, "JSON"):
		payload, _ := json.Marshal(map[string]any{
			"region": strings.ToLower(mockCountries[rng.IntN(len(mockCountries))]),
			"score":  rng.IntN(100),
			"mock":   true,
		})
		return string(payload)
	case strings.Contains(name, "cents"):
		return int64((rng.IntN(499) + 1) * 100)
	case strings.Contains(name, "price") || strings.Contains(name, "amount") || strings.Contains(name, "total") || strings.Contains(name, "balance"):
		if isIntegerSQLType(dt) {
			return int64(rng.IntN(50000) + 100)
		}
		return math.Round((rng.Float64()*999+1)*100) / 100
	case strings.Contains(name, "created") || strings.Contains(name, "updated") || strings.Contains(name, "_at") || strings.Contains(dt, "TIMESTAMP") || strings.Contains(dt, "DATETIME"):
		offset := time.Duration(rng.IntN(365*24)) * time.Hour
		return time.Now().UTC().Add(-offset).Format("2006-01-02 15:04:05")
	case strings.Contains(dt, "DATE") || strings.HasSuffix(name, "_date"):
		offset := time.Duration(rng.IntN(365*24)) * time.Hour
		return time.Now().UTC().Add(-offset).Format("2006-01-02")
	}

	// Fallback by SQL column data type
	switch {
	case strings.Contains(dt, "BOOL") || dt == "BIT" || strings.HasPrefix(name, "is_") || strings.HasPrefix(name, "has_"):
		return rng.IntN(2) == 1
	case isIntegerSQLType(dt):
		return int64(rng.IntN(10000) + 1)
	case strings.Contains(dt, "REAL") || strings.Contains(dt, "FLOAT") || strings.Contains(dt, "DOUBLE") || strings.Contains(dt, "DEC") || strings.Contains(dt, "NUM"):
		return math.Round(rng.Float64()*10000) / 100
	default:
		return fmt.Sprintf("%s_%d", col.Name, rowIdx+1)
	}
}

// MARK: - Visual SQL Query Builder

func (s *Service) BuildVisualSQL(_ context.Context, spec types.VisualQuerySpec) (*types.VisualQueryResult, error) {
	eng := types.EnginePostgres
	if spec.ConnectionID != "" {
		if ac, err := s.getActive(spec.ConnectionID); err == nil {
			eng = ac.cfg.Engine
		} else if cfg, err := s.store.GetConnection(context.Background(), spec.ConnectionID); err == nil {
			eng = cfg.Engine
		}
	}
	sqlText, err := dialect.For(eng).BuildVisualSQL(spec)
	if err != nil {
		return nil, err
	}
	return &types.VisualQueryResult{SQL: sqlText}, nil
}

// MARK: - Named SQL Parameters

func (s *Service) ExtractQueryParams(sqlText string) []types.QueryParameter {
	return dialect.ExtractParameters(sqlText)
}

func (s *Service) SubstituteQueryParams(req types.SubstituteParamsRequest) (*types.SubstituteParamsResult, error) {
	eng := types.EnginePostgres
	if req.ConnectionID != "" {
		if ac, err := s.getActive(req.ConnectionID); err == nil {
			eng = ac.cfg.Engine
		}
	}
	bound := dialect.For(eng).SubstituteParameters(req.SQL, req.Values)
	return &types.SubstituteParamsResult{SQL: bound}, nil
}

// MARK: - Streaming Result Export Studio (CSV / JSON / NDJSON / SQL INSERT / Markdown)

func (s *Service) ExportQuery(ctx context.Context, req types.ExportQueryRequest) (*types.ExportQueryResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	outPath := strings.TrimSpace(req.OutputPath)
	if outPath == "" {
		return nil, fmt.Errorf("output path is required")
	}
	if strings.HasPrefix(outPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			outPath = filepath.Join(home, outPath[2:])
		}
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, fmt.Errorf("create export directory: %w", err)
	}

	prof := dialect.For(ac.cfg.Engine)
	limit := req.Limit
	if limit <= 0 {
		limit = 50000
	}
	querySQL := strings.TrimSpace(req.SQL)
	if querySQL == "" {
		if strings.TrimSpace(req.Table) == "" {
			return nil, fmt.Errorf("either sql or table is required for export")
		}
		querySQL = prof.BuildSelectTable(req.Database, req.Schema, req.Table, "", "", limit, 0)
	}

	start := time.Now()
	res, err := ac.session.Query(ctx, req.Database, req.Schema, querySQL, limit)
	if err != nil {
		return nil, fmt.Errorf("query for export: %w", err)
	}

	f, err := os.Create(outPath)
	if err != nil {
		return nil, fmt.Errorf("create export file %q: %w", outPath, err)
	}
	bufW := bufio.NewWriterSize(f, 64*1024)
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "csv"
	}

	var writeErr error
	switch format {
	case "csv":
		cw := csv.NewWriter(bufW)
		headers := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			headers[i] = c.Name
		}
		writeErr = cw.Write(headers)
		for _, row := range res.Rows {
			if writeErr != nil {
				break
			}
			rec := make([]string, len(res.Columns))
			for i := range res.Columns {
				if i < len(row) && row[i].Kind != types.CellNull {
					rec[i] = row[i].Display
				}
			}
			writeErr = cw.Write(rec)
		}
		cw.Flush()
		if writeErr == nil {
			writeErr = cw.Error()
		}

	case "json":
		records := make([]map[string]any, 0, len(res.Rows))
		for _, row := range res.Rows {
			obj := make(map[string]any, len(res.Columns))
			for i, col := range res.Columns {
				if i >= len(row) || row[i].Kind == types.CellNull {
					obj[col.Name] = nil
				} else if row[i].Raw != nil {
					obj[col.Name] = row[i].Raw
				} else {
					obj[col.Name] = row[i].Display
				}
			}
			records = append(records, obj)
		}
		enc := json.NewEncoder(bufW)
		enc.SetIndent("", "  ")
		writeErr = enc.Encode(records)

	case "ndjson", "jsonl":
		enc := json.NewEncoder(bufW)
		for _, row := range res.Rows {
			obj := make(map[string]any, len(res.Columns))
			for i, col := range res.Columns {
				if i >= len(row) || row[i].Kind == types.CellNull {
					obj[col.Name] = nil
				} else if row[i].Raw != nil {
					obj[col.Name] = row[i].Raw
				} else {
					obj[col.Name] = row[i].Display
				}
			}
			if writeErr = enc.Encode(obj); writeErr != nil {
				break
			}
		}

	case "sql":
		tblName := strings.TrimSpace(req.Table)
		if tblName == "" {
			tblName = "exported_rows"
		}
		target := prof.QualifyTable(req.Database, req.Schema, tblName)
		qCols := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			qCols[i] = prof.QuoteIdent(c.Name)
		}
		colList := strings.Join(qCols, ", ")
		for _, row := range res.Rows {
			vals := make([]string, len(res.Columns))
			for i := range res.Columns {
				if i >= len(row) || row[i].Kind == types.CellNull {
					vals[i] = "NULL"
				} else {
					vals[i] = cellToSQLLiteral(prof, row[i])
				}
			}
			if _, writeErr = fmt.Fprintf(bufW, "INSERT INTO %s (%s) VALUES (%s);\n", target, colList, strings.Join(vals, ", ")); writeErr != nil {
				break
			}
		}

	case "markdown", "md":
		if len(res.Columns) > 0 {
			headers := make([]string, len(res.Columns))
			seps := make([]string, len(res.Columns))
			for i, c := range res.Columns {
				headers[i] = escapeMDCell(c.Name)
				seps[i] = "---"
			}
			_, _ = fmt.Fprintf(bufW, "| %s |\n", strings.Join(headers, " | "))
			_, _ = fmt.Fprintf(bufW, "| %s |\n", strings.Join(seps, " | "))
			for _, row := range res.Rows {
				cells := make([]string, len(res.Columns))
				for i := range res.Columns {
					if i >= len(row) || row[i].Kind == types.CellNull {
						cells[i] = "_NULL_"
					} else {
						cells[i] = escapeMDCell(row[i].Display)
					}
				}
				if _, writeErr = fmt.Fprintf(bufW, "| %s |\n", strings.Join(cells, " | ")); writeErr != nil {
					break
				}
			}
		}

	case "xlsx", "excel":
		headers := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			headers[i] = c.Name
		}
		sheetRows := make([][]any, len(res.Rows))
		for ri, row := range res.Rows {
			vals := make([]any, len(res.Columns))
			for ci := range res.Columns {
				if ci >= len(row) || row[ci].Kind == types.CellNull {
					vals[ci] = nil
				} else if row[ci].Raw != nil {
					vals[ci] = row[ci].Raw
				} else {
					vals[ci] = row[ci].Display
				}
			}
			sheetRows[ri] = vals
		}
		sheetName := strings.TrimSpace(req.Table)
		if sheetName == "" {
			sheetName = "QueryResult"
		}
		writeErr = xlsx.WriteSheet(bufW, sheetName, headers, sheetRows)

	default:
		_ = f.Close()
		_ = os.Remove(outPath)
		return nil, fmt.Errorf("unsupported export format %q (supported: csv, json, ndjson, sql, markdown, xlsx)", format)
	}

	if writeErr != nil {
		_ = f.Close()
		_ = os.Remove(outPath)
		return nil, fmt.Errorf("write export: %w", writeErr)
	}
	if err := bufW.Flush(); err != nil {
		_ = f.Close()
		_ = os.Remove(outPath)
		return nil, fmt.Errorf("flush export: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("close export file: %w", err)
	}

	var bytesWritten int64
	if fi, err := os.Stat(outPath); err == nil {
		bytesWritten = fi.Size()
	}

	return &types.ExportQueryResult{
		OutputPath:   outPath,
		Format:       format,
		RowCount:     len(res.Rows),
		BytesWritten: bytesWritten,
		DurationMs:   time.Since(start).Milliseconds(),
	}, nil
}

func escapeMDCell(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", "")
	return s
}

// MARK: - Table Maintenance & Quick Stats

func (s *Service) GetTableStats(ctx context.Context, connectionID, database, schema, table string) (*types.TableStats, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	st, err := ac.session.GetTableStructure(ctx, database, schema, table)
	if err != nil {
		return nil, err
	}
	prof := dialect.For(ac.cfg.Engine)
	countSQL := fmt.Sprintf("SELECT COUNT(*) FROM %s", prof.QualifyTable(database, schema, table))
	var exact int64
	if res, err := ac.session.Query(ctx, database, schema, countSQL, 1); err == nil && len(res.Rows) > 0 && len(res.Rows[0]) > 0 {
		exact, _ = strconv.ParseInt(strings.TrimSpace(res.Rows[0][0].Display), 10, 64)
	}
	return &types.TableStats{
		Table:       table,
		ExactRows:   exact,
		ColumnCount: len(st.Columns),
		IndexCount:  len(st.Indexes),
		FKCount:     len(st.ForeignKeys),
	}, nil
}

func (s *Service) TruncateTable(ctx context.Context, connectionID, database, schema, table string) error {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		s.recordAudit(ac.cfg, "truncate", database, "TRUNCATE "+table, 0, 0, "blocked", "read-only connection")
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	stmt := dialect.For(ac.cfg.Engine).BuildTruncateTableSQL(database, schema, table)
	start := time.Now()
	n, err := ac.session.ExecBatch(ctx, database, schema, []string{stmt})
	dur := time.Since(start).Milliseconds()
	if err != nil {
		s.recordAudit(ac.cfg, "truncate", database, stmt, 0, dur, "error", err.Error())
		return err
	}
	s.recordAudit(ac.cfg, "truncate", database, stmt, n, dur, "ok", "")
	return nil
}

func (s *Service) DropTable(ctx context.Context, connectionID, database, schema, table string) error {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		s.recordAudit(ac.cfg, "drop", database, "DROP TABLE "+table, 0, 0, "blocked", "read-only connection")
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	stmt := dialect.For(ac.cfg.Engine).BuildDropTableSQL(database, schema, table)
	start := time.Now()
	_, err = ac.session.ExecBatch(ctx, database, schema, []string{stmt})
	dur := time.Since(start).Milliseconds()
	if err != nil {
		s.recordAudit(ac.cfg, "drop", database, stmt, 0, dur, "error", err.Error())
		return err
	}
	s.recordAudit(ac.cfg, "drop", database, stmt, 0, dur, "ok", "")
	return nil
}
