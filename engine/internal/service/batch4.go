package service

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/parquet-go/parquet-go"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - Full Database SQL Dump / Backup

// DumpDatabase exports schema DDL and/or batched INSERT statements for selected (or all) tables to .sql or .sql.gz.
func (s *Service) DumpDatabase(ctx context.Context, req types.DumpDatabaseRequest) (*types.DumpDatabaseResult, error) {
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
	useGzip := req.Gzip || strings.HasSuffix(strings.ToLower(outPath), ".gz")
	if useGzip && !strings.HasSuffix(strings.ToLower(outPath), ".gz") {
		outPath += ".gz"
	}
	if !req.IncludeDDL && !req.IncludeData {
		req.IncludeDDL = true
		req.IncludeData = true
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return nil, fmt.Errorf("create output directory: %w", err)
	}

	tables := req.Tables
	if len(tables) == 0 {
		listed, err := ac.session.ListTables(ctx, req.Database, req.Schema)
		if err != nil {
			return nil, fmt.Errorf("list tables for dump: %w", err)
		}
		for _, t := range listed {
			if strings.EqualFold(t.TableType, "TABLE") || strings.EqualFold(t.TableType, "BASE TABLE") || t.TableType == "" {
				tables = append(tables, t.Name)
			}
		}
	}

	start := time.Now()
	f, err := os.Create(outPath)
	if err != nil {
		return nil, fmt.Errorf("create dump file %q: %w", outPath, err)
	}

	var (
		gzWriter *gzip.Writer
		bufW     *bufio.Writer
	)
	if useGzip {
		gzWriter = gzip.NewWriter(f)
		bufW = bufio.NewWriterSize(gzWriter, 64*1024)
	} else {
		bufW = bufio.NewWriterSize(f, 64*1024)
	}

	cleanupOnErr := func() {
		if gzWriter != nil {
			_ = gzWriter.Close()
		}
		_ = f.Close()
		_ = os.Remove(outPath)
	}

	prof := dialect.For(ac.cfg.Engine)
	maxRows := req.MaxRowsPerTbl
	if maxRows <= 0 {
		maxRows = 50000
	}

	fmt.Fprintf(bufW, "-- Tawon SQL Dump\n")
	fmt.Fprintf(bufW, "-- Engine: %s\n", ac.cfg.Engine)
	if req.Database != "" {
		fmt.Fprintf(bufW, "-- Database: %s\n", req.Database)
	}
	if req.Schema != "" {
		fmt.Fprintf(bufW, "-- Schema: %s\n", req.Schema)
	}
	fmt.Fprintf(bufW, "-- Generated: %s\n\n", time.Now().UTC().Format(time.RFC3339))

	var totalRows int64
	for _, tbl := range tables {
		if ctx.Err() != nil {
			cleanupOnErr()
			return nil, ctx.Err()
		}
		fmt.Fprintf(bufW, "-- ------------------------------------------------------------\n")
		fmt.Fprintf(bufW, "-- Table: %s\n", tbl)
		fmt.Fprintf(bufW, "-- ------------------------------------------------------------\n\n")

		if req.IncludeDDL {
			st, err := ac.session.GetTableStructure(ctx, req.Database, req.Schema, tbl)
			if err != nil {
				cleanupOnErr()
				return nil, fmt.Errorf("inspect table %q: %w", tbl, err)
			}
			ddl := strings.TrimSpace(st.DDL)
			if ddl == "" {
				ddl = prof.BuildCreateTableSQL(req.Database, req.Schema, st)
			} else if !strings.HasSuffix(ddl, ";") {
				ddl += ";"
			}
			fmt.Fprintf(bufW, "%s\n\n", ddl)
		}

		if req.IncludeData {
			selectSQL := prof.BuildSelectTable(req.Database, req.Schema, tbl, "", "", maxRows, 0)
			res, err := ac.session.Query(ctx, req.Database, req.Schema, selectSQL, maxRows)
			if err != nil {
				cleanupOnErr()
				return nil, fmt.Errorf("read rows from %q: %w", tbl, err)
			}
			if len(res.Columns) > 0 && len(res.Rows) > 0 {
				target := prof.QualifyTable(req.Database, req.Schema, tbl)
				qCols := make([]string, len(res.Columns))
				for i, c := range res.Columns {
					qCols[i] = prof.QuoteIdent(c.Name)
				}
				colList := strings.Join(qCols, ", ")

				const batchSize = 50
				for i := 0; i < len(res.Rows); i += batchSize {
					end := i + batchSize
					if end > len(res.Rows) {
						end = len(res.Rows)
					}
					tuples := make([]string, 0, end-i)
					for _, row := range res.Rows[i:end] {
						vals := make([]string, len(res.Columns))
						for ci := range res.Columns {
							if ci >= len(row) || row[ci].Kind == types.CellNull {
								vals[ci] = "NULL"
							} else {
								vals[ci] = cellToSQLLiteral(prof, row[ci])
							}
						}
						tuples = append(tuples, "("+strings.Join(vals, ", ")+")")
					}
					fmt.Fprintf(bufW, "INSERT INTO %s (%s) VALUES\n  %s;\n", target, colList, strings.Join(tuples, ",\n  "))
					totalRows += int64(end - i)
				}
				fmt.Fprintln(bufW)
			}
		}
	}

	if err := bufW.Flush(); err != nil {
		cleanupOnErr()
		return nil, fmt.Errorf("flush dump buffer: %w", err)
	}
	if gzWriter != nil {
		if err := gzWriter.Close(); err != nil {
			_ = f.Close()
			_ = os.Remove(outPath)
			return nil, fmt.Errorf("close gzip stream: %w", err)
		}
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("close dump file: %w", err)
	}

	var bytesWritten int64
	if fi, err := os.Stat(outPath); err == nil {
		bytesWritten = fi.Size()
	}

	return &types.DumpDatabaseResult{
		OutputPath:   outPath,
		TableCount:   len(tables),
		RowCount:     totalRows,
		BytesWritten: bytesWritten,
		DurationMs:   time.Since(start).Milliseconds(),
	}, nil
}

func cellToSQLLiteral(prof dialect.Profile, c types.CellValue) string {
	switch c.Kind {
	case types.CellNull:
		return "NULL"
	case types.CellBool:
		if b, ok := c.Raw.(bool); ok {
			return prof.FormatLiteral(b)
		}
		if strings.EqualFold(c.Display, "true") || c.Display == "1" {
			return prof.FormatLiteral(true)
		}
		return prof.FormatLiteral(false)
	case types.CellInt, types.CellFloat:
		if c.Raw != nil {
			return prof.FormatLiteral(c.Raw)
		}
		return c.Display
	default:
		if c.Raw != nil {
			return prof.FormatLiteral(c.Raw)
		}
		return prof.FormatLiteral(c.Display)
	}
}

// MARK: - Live Server Activity Monitor & Kill Process

// GetMonitorSnapshot returns live server metrics and active queries/processes for a connected session.
func (s *Service) GetMonitorSnapshot(ctx context.Context, connectionID string) (*types.ServerMonitorSnapshot, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	if mon, ok := ac.session.(driver.MonitorSession); ok {
		return mon.GetMonitorSnapshot(ctx)
	}
	ver, err := ac.session.Ping(ctx)
	if err != nil {
		return nil, err
	}
	return &types.ServerMonitorSnapshot{
		Engine:        ac.cfg.Engine,
		ServerVersion: ver,
		Metrics:       map[string]string{"Status": "Connected"},
		Processes:     []types.ProcessInfo{},
		CapturedAt:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// KillProcess terminates a running query/process on the target database server.
func (s *Service) KillProcess(ctx context.Context, connectionID, processID string) error {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		s.recordAudit(ac.cfg, "kill", "", "Kill process "+processID, 0, 0, "blocked", "read-only connection")
		return fmt.Errorf("%w: connection %q is read-only; killing processes is disabled", ErrGuardBlocked, ac.cfg.Name)
	}
	mon, ok := ac.session.(driver.MonitorSession)
	if !ok {
		return fmt.Errorf("engine %q does not support killing server processes", ac.cfg.Engine)
	}
	if err := mon.KillProcess(ctx, processID); err != nil {
		s.recordAudit(ac.cfg, "kill", "", "Kill process "+processID, 0, 0, "error", err.Error())
		return err
	}
	s.recordAudit(ac.cfg, "kill", "", "Killed process "+processID, 0, 0, "ok", "")
	return nil
}

// MARK: - MongoDB Document Browser & CRUD

func (s *Service) getMongoSession(connectionID string) (*activeConnection, driver.MongoSession, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, nil, err
	}
	ms, ok := ac.session.(driver.MongoSession)
	if !ok {
		return nil, nil, fmt.Errorf("connection %q (%s) is not a MongoDB session", ac.cfg.Name, ac.cfg.Engine)
	}
	return ac, ms, nil
}

func (s *Service) MongoFindDocs(ctx context.Context, connectionID, database, collection, filterJSON, sortJSON string, limit, skip int64) ([]types.MongoDocument, error) {
	_, ms, err := s.getMongoSession(connectionID)
	if err != nil {
		return nil, err
	}
	return ms.FindDocuments(ctx, database, collection, filterJSON, sortJSON, limit, skip)
}

func (s *Service) MongoInsertDoc(ctx context.Context, connectionID, database, collection, docJSON string) (string, error) {
	ac, ms, err := s.getMongoSession(connectionID)
	if err != nil {
		return "", err
	}
	if ac.cfg.ReadOnly {
		return "", fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	return ms.InsertDocument(ctx, database, collection, docJSON)
}

func (s *Service) MongoUpdateDoc(ctx context.Context, connectionID, database, collection, id, docJSON string) error {
	ac, ms, err := s.getMongoSession(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	return ms.UpdateDocument(ctx, database, collection, id, docJSON)
}

func (s *Service) MongoDeleteDoc(ctx context.Context, connectionID, database, collection, id string) error {
	ac, ms, err := s.getMongoSession(connectionID)
	if err != nil {
		return err
	}
	if ac.cfg.ReadOnly {
		return fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	return ms.DeleteDocument(ctx, database, collection, id)
}

// MARK: - Instant Local File Inspection (Drag-and-Drop CSV / JSON / SQLite)

var nonIdentChars = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

func sanitizeTableName(name string) string {
	base := strings.TrimSuffix(filepath.Base(name), filepath.Ext(name))
	clean := nonIdentChars.ReplaceAllString(base, "_")
	clean = strings.Trim(clean, "_")
	if clean == "" {
		return "imported_data"
	}
	if clean[0] >= '0' && clean[0] <= '9' {
		clean = "t_" + clean
	}
	return strings.ToLower(clean)
}

// InspectLocalFile opens a dropped .sqlite/.db directly or ingests a .csv/.tsv/.json/.jsonl file
// into an ephemeral scratch SQLite database and returns a ready-to-query connection + initial SQL.
func (s *Service) InspectLocalFile(ctx context.Context, filePath string) (*types.FilePreviewResult, error) {
	cleanPath := strings.TrimSpace(filePath)
	if cleanPath == "" {
		return nil, fmt.Errorf("file path is required")
	}
	if strings.HasPrefix(cleanPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			cleanPath = filepath.Join(home, cleanPath[2:])
		}
	}
	if _, err := os.Stat(cleanPath); err != nil {
		return nil, fmt.Errorf("access file %q: %w", cleanPath, err)
	}

	ext := strings.ToLower(filepath.Ext(cleanPath))
	baseName := filepath.Base(cleanPath)

	switch ext {
	case ".sqlite", ".sqlite3", ".db", ".db3":
		cfg, err := s.SaveConnection(ctx, types.ConnectionConfig{
			Name:        baseName,
			Engine:      types.EngineSQLite,
			FilePath:    cleanPath,
			Environment: types.EnvDevelopment,
		})
		if err != nil {
			return nil, err
		}
		if _, err := s.Connect(ctx, cfg); err != nil {
			return nil, err
		}
		tables, err := s.ListTables(ctx, cfg.ID, "main", "")
		if err != nil {
			return nil, err
		}
		tblName := ""
		initialSQL := "SELECT name, type FROM sqlite_master WHERE type IN ('table', 'view') ORDER BY name;"
		if len(tables) > 0 {
			tblName = tables[0].Name
			initialSQL = fmt.Sprintf(`SELECT * FROM "%s" LIMIT 200;`, strings.ReplaceAll(tblName, `"`, `""`))
		}
		return &types.FilePreviewResult{
			Connection: cfg,
			TableName:  tblName,
			RowCount:   0,
			InitialSQL: initialSQL,
		}, nil

	case ".csv", ".tsv":
		tableName := sanitizeTableName(baseName)
		scratchDir := filepath.Join(os.TempDir(), "tawon-files")
		if err := os.MkdirAll(scratchDir, 0o700); err != nil {
			return nil, fmt.Errorf("create scratch dir: %w", err)
		}
		dbPath := filepath.Join(scratchDir, fmt.Sprintf("%s-%s.sqlite", tableName, uuid.NewString()[:8]))
		cfg, err := s.SaveConnection(ctx, types.ConnectionConfig{
			Name:        "File: " + baseName,
			Engine:      types.EngineSQLite,
			FilePath:    dbPath,
			Environment: types.EnvDevelopment,
		})
		if err != nil {
			return nil, err
		}
		if _, err := s.Connect(ctx, cfg); err != nil {
			return nil, err
		}
		inserted, err := s.ingestDelimitedFile(ctx, cfg.ID, tableName, cleanPath, ext == ".tsv")
		if err != nil {
			return nil, err
		}
		return &types.FilePreviewResult{
			Connection: cfg,
			TableName:  tableName,
			RowCount:   inserted,
			InitialSQL: fmt.Sprintf(`SELECT * FROM "%s" LIMIT 200;`, tableName),
		}, nil

	case ".json", ".jsonl", ".ndjson":
		tableName := sanitizeTableName(baseName)
		scratchDir := filepath.Join(os.TempDir(), "tawon-files")
		if err := os.MkdirAll(scratchDir, 0o700); err != nil {
			return nil, fmt.Errorf("create scratch dir: %w", err)
		}
		dbPath := filepath.Join(scratchDir, fmt.Sprintf("%s-%s.sqlite", tableName, uuid.NewString()[:8]))
		cfg, err := s.SaveConnection(ctx, types.ConnectionConfig{
			Name:        "File: " + baseName,
			Engine:      types.EngineSQLite,
			FilePath:    dbPath,
			Environment: types.EnvDevelopment,
		})
		if err != nil {
			return nil, err
		}
		if _, err := s.Connect(ctx, cfg); err != nil {
			return nil, err
		}
		inserted, err := s.ingestJSONFile(ctx, cfg.ID, tableName, cleanPath)
		if err != nil {
			return nil, err
		}
		return &types.FilePreviewResult{
			Connection: cfg,
			TableName:  tableName,
			RowCount:   inserted,
			InitialSQL: fmt.Sprintf(`SELECT * FROM "%s" LIMIT 200;`, tableName),
		}, nil

	case ".parquet", ".pq":
		tableName := sanitizeTableName(baseName)
		scratchDir := filepath.Join(os.TempDir(), "tawon-files")
		if err := os.MkdirAll(scratchDir, 0o700); err != nil {
			return nil, fmt.Errorf("create scratch dir: %w", err)
		}
		dbPath := filepath.Join(scratchDir, fmt.Sprintf("%s-%s.sqlite", tableName, uuid.NewString()[:8]))
		cfg, err := s.SaveConnection(ctx, types.ConnectionConfig{
			Name:        "Parquet: " + baseName,
			Engine:      types.EngineSQLite,
			FilePath:    dbPath,
			Environment: types.EnvDevelopment,
		})
		if err != nil {
			return nil, err
		}
		if _, err := s.Connect(ctx, cfg); err != nil {
			return nil, err
		}
		inserted, err := s.ingestParquetFile(ctx, cfg.ID, tableName, cleanPath)
		if err != nil {
			return nil, err
		}
		return &types.FilePreviewResult{
			Connection: cfg,
			TableName:  tableName,
			RowCount:   inserted,
			InitialSQL: fmt.Sprintf(`SELECT * FROM "%s" LIMIT 200;`, tableName),
		}, nil

	case ".xlsx":
		tableName := sanitizeTableName(baseName)
		scratchDir := filepath.Join(os.TempDir(), "tawon-files")
		if err := os.MkdirAll(scratchDir, 0o700); err != nil {
			return nil, fmt.Errorf("create scratch dir: %w", err)
		}
		dbPath := filepath.Join(scratchDir, fmt.Sprintf("%s-%s.sqlite", tableName, uuid.NewString()[:8]))
		cfg, err := s.SaveConnection(ctx, types.ConnectionConfig{
			Name:        "Excel: " + baseName,
			Engine:      types.EngineSQLite,
			FilePath:    dbPath,
			Environment: types.EnvDevelopment,
		})
		if err != nil {
			return nil, err
		}
		if _, err := s.Connect(ctx, cfg); err != nil {
			return nil, err
		}
		inserted, err := s.ingestXLSXFile(ctx, cfg.ID, tableName, cleanPath)
		if err != nil {
			return nil, err
		}
		return &types.FilePreviewResult{
			Connection: cfg,
			TableName:  tableName,
			RowCount:   inserted,
			InitialSQL: fmt.Sprintf(`SELECT * FROM "%s" LIMIT 200;`, tableName),
		}, nil

	default:
		return nil, fmt.Errorf("unsupported file type %q (supported: .csv, .tsv, .json, .jsonl, .parquet, .xlsx, .sqlite, .db)", ext)
	}
}

func (s *Service) ingestDelimitedFile(ctx context.Context, connectionID, tableName, filePath string, isTSV bool) (int64, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return 0, err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	reader := csv.NewReader(f)
	reader.FieldsPerRecord = -1
	if isTSV {
		reader.Comma = '\t'
	}

	headers, err := reader.Read()
	if err != nil {
		return 0, fmt.Errorf("read header row: %w", err)
	}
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

	for {
		rec, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return inserted, fmt.Errorf("read row: %w", err)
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

func (s *Service) ingestJSONFile(ctx context.Context, connectionID, tableName, filePath string) (int64, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return 0, err
	}
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return 0, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return 0, fmt.Errorf("json file is empty")
	}

	var records []map[string]any
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal([]byte(trimmed), &records); err != nil {
			return 0, fmt.Errorf("parse JSON array: %w", err)
		}
	} else {
		// Try single JSON object first; if that fails or multiple lines exist, parse NDJSON/JSONL.
		var single map[string]any
		if err := json.Unmarshal([]byte(trimmed), &single); err == nil {
			records = []map[string]any{single}
		} else {
			scanner := bufio.NewScanner(strings.NewReader(trimmed))
			scanner.Buffer(make([]byte, 64*1024), 8*1024*1024)
			for scanner.Scan() {
				line := strings.TrimSpace(scanner.Text())
				if line == "" {
					continue
				}
				var obj map[string]any
				if err := json.Unmarshal([]byte(line), &obj); err != nil {
					return 0, fmt.Errorf("parse JSONL line: %w", err)
				}
				records = append(records, obj)
			}
		}
	}
	if len(records) == 0 {
		return 0, fmt.Errorf("no JSON object records found in %q", filepath.Base(filePath))
	}

	keySet := make(map[string]struct{})
	for _, r := range records {
		for k := range r {
			keySet[k] = struct{}{}
		}
	}
	colNames := make([]string, 0, len(keySet))
	for k := range keySet {
		colNames = append(colNames, k)
	}
	sort.Strings(colNames)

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

	for _, rec := range records {
		vals := make(map[string]any, len(colNames))
		for _, col := range colNames {
			v, ok := rec[col]
			if !ok || v == nil {
				vals[col] = nil
				continue
			}
			switch tv := v.(type) {
			case map[string]any, []any:
				b, _ := json.Marshal(tv)
				vals[col] = string(b)
			default:
				vals[col] = tv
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

func (s *Service) ingestParquetFile(ctx context.Context, connectionID, tableName, filePath string) (int64, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return 0, err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return 0, fmt.Errorf("open parquet %q: %w", filePath, err)
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	pf, err := parquet.OpenFile(f, fi.Size())
	if err != nil {
		return 0, fmt.Errorf("read parquet metadata: %w", err)
	}

	fields := pf.Schema().Fields()
	if len(fields) == 0 {
		return 0, fmt.Errorf("parquet file %q has no columns", filepath.Base(filePath))
	}
	colNames := make([]string, len(fields))
	cols := make([]types.ColumnInfo, len(fields))
	for i, field := range fields {
		colNames[i] = field.Name()
		sqlType := "TEXT"
		if t := field.Type(); t != nil {
			switch t.Kind() {
			case parquet.Boolean, parquet.Int32, parquet.Int64:
				sqlType = "INTEGER"
			case parquet.Float, parquet.Double:
				sqlType = "REAL"
			}
		}
		cols[i] = types.ColumnInfo{
			Name:            field.Name(),
			DataType:        sqlType,
			Nullable:        true,
			OrdinalPosition: i + 1,
		}
	}

	prof := dialect.For(types.EngineSQLite)
	createSQL := prof.BuildCreateTableSQL("", "", &types.TableStructure{Table: tableName, Columns: cols})
	if _, err := ac.session.ExecBatch(ctx, "", "", []string{createSQL}); err != nil {
		return 0, err
	}

	reader := parquet.NewReader(pf)
	defer reader.Close()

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

	rowBuf := make([]parquet.Row, 128)
	const maxRows = 100000
	for inserted < maxRows {
		n, rErr := reader.ReadRows(rowBuf)
		for i := 0; i < n; i++ {
			row := rowBuf[i]
			vals := make(map[string]any, len(colNames))
			for _, v := range row {
				colIdx := v.Column()
				if colIdx < 0 || colIdx >= len(colNames) {
					continue
				}
				colName := colNames[colIdx]
				if v.IsNull() {
					vals[colName] = nil
					continue
				}
				switch v.Kind() {
				case parquet.Boolean:
					vals[colName] = v.Boolean()
				case parquet.Int32:
					vals[colName] = int64(v.Int32())
				case parquet.Int64:
					vals[colName] = v.Int64()
				case parquet.Float:
					vals[colName] = float64(v.Float())
				case parquet.Double:
					vals[colName] = v.Double()
				default:
					vals[colName] = v.String()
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
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return inserted, fmt.Errorf("read parquet rows: %w", rErr)
		}
	}
	if err := flush(); err != nil {
		return inserted, err
	}
	return inserted, nil
}

// MARK: - Workspace Session Restore

func (s *Service) SaveWorkspaceTabs(ctx context.Context, tabs []types.SavedTabState) error {
	return s.store.SaveTabs(ctx, tabs)
}

func (s *Service) LoadWorkspaceTabs(ctx context.Context) ([]types.SavedTabState, error) {
	return s.store.LoadTabs(ctx)
}
