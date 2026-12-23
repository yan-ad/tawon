package service

import (
	"compress/gzip"
	"context"
	"fmt"
	"html"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - Schema Documentation & Data Dictionary Generator (Markdown / HTML + Mermaid ER)

func (s *Service) GenerateSchemaDocs(ctx context.Context, req types.SchemaDocRequest) (*types.SchemaDocResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	tables, err := ac.session.ListTables(ctx, req.Database, req.Schema)
	if err != nil {
		return nil, fmt.Errorf("list tables: %w", err)
	}

	structures := make([]*types.TableStructure, 0, len(tables))
	for _, t := range tables {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if st, err := ac.session.GetTableStructure(ctx, req.Database, req.Schema, t.Name); err == nil && st != nil {
			structures = append(structures, st)
		}
	}
	sort.Slice(structures, func(i, j int) bool { return structures[i].Table < structures[j].Table })

	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "markdown"
	}

	title := ac.cfg.Name
	if req.Database != "" {
		title += " / " + req.Database
	}
	if req.Schema != "" {
		title += "." + req.Schema
	}

	var content string
	switch format {
	case "html":
		content = renderSchemaDocsHTML(title, ac.cfg.Engine, structures)
	default:
		format = "markdown"
		content = renderSchemaDocsMarkdown(title, ac.cfg.Engine, structures)
	}

	outPath := strings.TrimSpace(req.OutputPath)
	if outPath != "" {
		if strings.HasPrefix(outPath, "~/") {
			if home, err := os.UserHomeDir(); err == nil {
				outPath = filepath.Join(home, outPath[2:])
			}
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return nil, fmt.Errorf("create docs directory: %w", err)
		}
		if err := os.WriteFile(outPath, []byte(content), 0o644); err != nil {
			return nil, fmt.Errorf("write schema docs %q: %w", outPath, err)
		}
	}

	return &types.SchemaDocResult{
		Format:     format,
		Content:    content,
		TableCount: len(structures),
		OutputPath: outPath,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

func renderSchemaDocsMarkdown(title string, engine types.EngineKind, tables []*types.TableStructure) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Data Dictionary — %s\n\n", title)
	fmt.Fprintf(&b, "- **Engine**: `%s`\n", engine)
	fmt.Fprintf(&b, "- **Tables Documented**: %d\n", len(tables))
	fmt.Fprintf(&b, "- **Generated**: %s\n\n", time.Now().UTC().Format(time.RFC3339))

	if len(tables) > 0 {
		b.WriteString("## Table of Contents\n\n")
		for _, st := range tables {
			anchor := strings.ToLower(strings.ReplaceAll(st.Table, " ", "-"))
			fmt.Fprintf(&b, "- [%s](#%s) (%d columns)\n", st.Table, anchor, len(st.Columns))
		}
		b.WriteString("\n")
	}

	// Mermaid ER Overview
	var relLines []string
	for _, st := range tables {
		for _, fk := range st.ForeignKeys {
			relLines = append(relLines, fmt.Sprintf("    %s }o--|| %s : \"%s\"", sanitizeMermaidID(st.Table), sanitizeMermaidID(fk.ReferencedTable), strings.Join(fk.Columns, ",")))
		}
	}
	if len(relLines) > 0 {
		b.WriteString("## Entity Relationships\n\n```mermaid\nerDiagram\n")
		for _, line := range relLines {
			b.WriteString(line + "\n")
		}
		b.WriteString("```\n\n")
	}

	for _, st := range tables {
		fmt.Fprintf(&b, "## %s\n\n", st.Table)
		b.WriteString("| Column | Type | Nullable | Key | Default | Comment |\n")
		b.WriteString("| --- | --- | --- | --- | --- | --- |\n")
		for _, col := range st.Columns {
			key := ""
			if col.PrimaryKey {
				key = "PK"
			}
			dflt := ""
			if col.DefaultValue != nil {
				dflt = "`" + *col.DefaultValue + "`"
			}
			nullStr := "NO"
			if col.Nullable {
				nullStr = "YES"
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | %s | %s |\n",
				col.Name, col.DataType, nullStr, key, dflt, escapeMDCell(col.Comment))
		}
		b.WriteString("\n")

		if len(st.Indexes) > 0 {
			b.WriteString("### Indexes\n\n")
			for _, idx := range st.Indexes {
				u := ""
				if idx.Unique {
					u = " *(UNIQUE)*"
				}
				fmt.Fprintf(&b, "- `%s` on (`%s`)%s\n", idx.Name, strings.Join(idx.Columns, "`, `"), u)
			}
			b.WriteString("\n")
		}

		if len(st.ForeignKeys) > 0 {
			b.WriteString("### Foreign Keys\n\n")
			for _, fk := range st.ForeignKeys {
				fmt.Fprintf(&b, "- `%s`: (`%s`) → `%s`(`%s`)\n",
					fk.Name, strings.Join(fk.Columns, ", "), fk.ReferencedTable, strings.Join(fk.ReferencedCols, ", "))
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

func renderSchemaDocsHTML(title string, engine types.EngineKind, tables []*types.TableStructure) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8">`)
	fmt.Fprintf(&b, `<title>Data Dictionary — %s</title>`, html.EscapeString(title))
	b.WriteString(`<style>
body{font-family:-apple-system,BlinkMacSystemFont,"SF Pro Text",sans-serif;max-width:1040px;margin:32px auto;padding:0 20px;color:#1d1d1f;background:#fafafa;line-height:1.5}
h1,h2,h3{letter-spacing:-0.015em}
.meta{color:#6e6e73;font-size:13px;margin-bottom:24px}
table{width:100%;border-collapse:collapse;background:#fff;border:1px solid #e5e5ea;border-radius:10px;overflow:hidden;margin-bottom:18px;font-size:13px}
th,td{text-align:left;padding:8px 12px;border-bottom:1px solid #f0f0f5}
th{background:#f5f5f7;font-weight:600;color:#424245}
code{font-family:ui-monospace,"SF Mono",monospace;font-size:12px;background:#f2f2f7;padding:2px 5px;border-radius:4px}
.badge{display:inline-block;padding:2px 6px;border-radius:99px;font-size:11px;font-weight:600;background:#e8f2ff;color:#0a84ff}
</style></head><body>`)
	fmt.Fprintf(&b, `<h1>Data Dictionary — %s</h1>`, html.EscapeString(title))
	fmt.Fprintf(&b, `<div class="meta">Engine: <code>%s</code> &bull; %d tables &bull; Generated %s</div>`,
		html.EscapeString(string(engine)), len(tables), time.Now().UTC().Format(time.RFC3339))

	for _, st := range tables {
		fmt.Fprintf(&b, `<h2>%s</h2><table><thead><tr><th>Column</th><th>Type</th><th>Nullable</th><th>Key</th><th>Default</th></tr></thead><tbody>`,
			html.EscapeString(st.Table))
		for _, col := range st.Columns {
			keyBadge := ""
			if col.PrimaryKey {
				keyBadge = `<span class="badge">PK</span>`
			}
			dflt := ""
			if col.DefaultValue != nil {
				dflt = `<code>` + html.EscapeString(*col.DefaultValue) + `</code>`
			}
			nullText := "NOT NULL"
			if col.Nullable {
				nullText = "NULL"
			}
			fmt.Fprintf(&b, `<tr><td><code>%s</code></td><td><code>%s</code></td><td>%s</td><td>%s</td><td>%s</td></tr>`,
				html.EscapeString(col.Name), html.EscapeString(col.DataType), nullText, keyBadge, dflt)
		}
		b.WriteString(`</tbody></table>`)
		if len(st.ForeignKeys) > 0 {
			b.WriteString(`<p><strong>Foreign Keys:</strong> `)
			parts := make([]string, 0, len(st.ForeignKeys))
			for _, fk := range st.ForeignKeys {
				parts = append(parts, fmt.Sprintf("<code>%s</code> &rarr; <code>%s.%s</code>",
					html.EscapeString(strings.Join(fk.Columns, ",")),
					html.EscapeString(fk.ReferencedTable),
					html.EscapeString(strings.Join(fk.ReferencedCols, ","))))
			}
			b.WriteString(strings.Join(parts, "; "))
			b.WriteString(`</p>`)
		}
	}
	b.WriteString(`</body></html>`)
	return b.String()
}

func sanitizeMermaidID(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "table_entity"
	}
	return b.String()
}

// MARK: - Bidirectional Foreign-Key Relations (Row Jumping)

func (s *Service) GetTableRelations(ctx context.Context, connectionID, database, schema, table string) ([]types.TableRelationLink, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(table) == "" {
		return []types.TableRelationLink{}, nil
	}

	links := make([]types.TableRelationLink, 0)

	// 1. Outgoing FKs from this table -> parent tables
	if st, err := ac.session.GetTableStructure(ctx, database, schema, table); err == nil && st != nil {
		for _, fk := range st.ForeignKeys {
			if len(fk.Columns) == 0 || len(fk.ReferencedCols) == 0 {
				continue
			}
			links = append(links, types.TableRelationLink{
				Direction:    "outgoing",
				LocalColumn:  fk.Columns[0],
				TargetSchema: fk.ReferencedSchema,
				TargetTable:  fk.ReferencedTable,
				TargetColumn: fk.ReferencedCols[0],
				Constraint:   fk.Name,
			})
		}
	}

	// 2. Incoming FKs from sibling tables -> this table (cap scan to first 80 tables for snappiness)
	if tables, err := ac.session.ListTables(ctx, database, schema); err == nil {
		limit := len(tables)
		if limit > 80 {
			limit = 80
		}
		for i := 0; i < limit; i++ {
			other := tables[i]
			if strings.EqualFold(other.Name, table) {
				continue
			}
			if ost, err := ac.session.GetTableStructure(ctx, database, schema, other.Name); err == nil && ost != nil {
				for _, fk := range ost.ForeignKeys {
					if strings.EqualFold(fk.ReferencedTable, table) && len(fk.Columns) > 0 && len(fk.ReferencedCols) > 0 {
						links = append(links, types.TableRelationLink{
							Direction:    "incoming",
							LocalColumn:  fk.ReferencedCols[0],
							TargetSchema: other.Schema,
							TargetTable:  other.Name,
							TargetColumn: fk.Columns[0],
							Constraint:   fk.Name,
						})
					}
				}
			}
		}
	}

	return links, nil
}

// MARK: - SQL Backup Restore (.sql & .sql.gz)

func (s *Service) RestoreDatabase(ctx context.Context, req types.RestoreDatabaseRequest) (*types.RestoreDatabaseResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly {
		s.recordAudit(ac.cfg, "restore", req.Database, "Restore "+filepath.Base(req.FilePath), 0, 0, "blocked", "read-only connection")
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}

	filePath := strings.TrimSpace(req.FilePath)
	if filePath == "" {
		return nil, fmt.Errorf("backup file path is required")
	}
	if strings.HasPrefix(filePath, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			filePath = filepath.Join(home, filePath[2:])
		}
	}

	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("open backup %q: %w", filePath, err)
	}
	defer f.Close()

	var reader io.Reader = f
	if strings.HasSuffix(strings.ToLower(filePath), ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, fmt.Errorf("open gzip stream: %w", err)
		}
		defer gz.Close()
		reader = gz
	}

	rawBytes, err := io.ReadAll(io.LimitReader(reader, 128*1024*1024))
	if err != nil {
		return nil, fmt.Errorf("read backup file: %w", err)
	}

	spans := dialect.SplitStatements(string(rawBytes))
	start := time.Now()
	res := &types.RestoreDatabaseResult{
		FilePath: filePath,
	}

	for idx, sp := range spans {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, []string{sp.SQL}); err != nil {
			res.FailedStatements++
			if len(res.Errors) < 20 {
				res.Errors = append(res.Errors, fmt.Sprintf("stmt #%d: %v", idx+1, err))
			}
			if req.StopOnError {
				res.DurationMs = time.Since(start).Milliseconds()
				s.recordAudit(ac.cfg, "restore", req.Database, fmt.Sprintf("Restore %s failed at stmt #%d", filepath.Base(filePath), idx+1), int64(res.ExecutedStatements), res.DurationMs, "error", err.Error())
				return res, err
			}
			continue
		}
		res.ExecutedStatements++
	}

	res.DurationMs = time.Since(start).Milliseconds()
	status := "ok"
	errMsg := ""
	if res.FailedStatements > 0 {
		status = "error"
		errMsg = strings.Join(res.Errors, "; ")
	}
	s.recordAudit(ac.cfg, "restore", req.Database, fmt.Sprintf("Restored %s (%d ok, %d failed)", filepath.Base(filePath), res.ExecutedStatements, res.FailedStatements), int64(res.ExecutedStatements), res.DurationMs, status, errMsg)
	return res, nil
}
