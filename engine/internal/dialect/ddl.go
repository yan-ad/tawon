package dialect

import (
	"fmt"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// BuildExplainSQL wraps a query in the target engine's EXPLAIN syntax.
func (p Profile) BuildExplainSQL(queryText string) string {
	trimmed := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(queryText), ";"))
	if p.Engine.Family() == types.EngineSQLite {
		return "EXPLAIN QUERY PLAN " + trimmed
	}
	switch p.Engine {
	case types.EnginePostgres:
		return "EXPLAIN (FORMAT JSON) " + trimmed
	case types.EngineMySQL:
		return "EXPLAIN FORMAT=JSON " + trimmed
	case types.EngineClickHouse:
		return "EXPLAIN " + trimmed
	default:
		return "EXPLAIN " + trimmed
	}
}

// BuildCreateTableSQL generates a profile-driven CREATE TABLE statement from a TableStructure.
func (p Profile) BuildCreateTableSQL(database, schema string, st *types.TableStructure) string {
	if st == nil {
		return ""
	}
	target := p.QualifyTable(database, schema, st.Table)
	colDefs := make([]string, 0, len(st.Columns)+1)
	pkCols := make([]string, 0)

	for _, col := range st.Columns {
		var parts []string
		parts = append(parts, p.QuoteIdent(col.Name))
		parts = append(parts, mapColumnType(col.DataType, p.Engine))
		if !col.Nullable {
			parts = append(parts, "NOT NULL")
		}
		if col.DefaultValue != nil && strings.TrimSpace(*col.DefaultValue) != "" {
			parts = append(parts, "DEFAULT "+*col.DefaultValue)
		}
		colDefs = append(colDefs, "    "+strings.Join(parts, " "))
		if col.PrimaryKey {
			pkCols = append(pkCols, p.QuoteIdent(col.Name))
		}
	}
	if len(pkCols) > 0 {
		colDefs = append(colDefs, fmt.Sprintf("    PRIMARY KEY (%s)", strings.Join(pkCols, ", ")))
	}
	return fmt.Sprintf("CREATE TABLE %s (\n%s\n);", target, strings.Join(colDefs, ",\n"))
}

// BuildAddColumnSQL generates an ALTER TABLE ADD COLUMN statement.
func (p Profile) BuildAddColumnSQL(database, schema, table string, col types.ColumnInfo) string {
	target := p.QualifyTable(database, schema, table)
	colType := mapColumnType(col.DataType, p.Engine)
	nullClause := ""
	if !col.Nullable && col.DefaultValue != nil && *col.DefaultValue != "" {
		nullClause = " NOT NULL"
	}
	defaultClause := ""
	if col.DefaultValue != nil && strings.TrimSpace(*col.DefaultValue) != "" {
		defaultClause = " DEFAULT " + *col.DefaultValue
	}
	if p.Engine == types.EngineSQLServer {
		return fmt.Sprintf("ALTER TABLE %s ADD %s %s%s%s;", target, p.QuoteIdent(col.Name), colType, nullClause, defaultClause)
	}
	return fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s%s%s;", target, p.QuoteIdent(col.Name), colType, nullClause, defaultClause)
}

// BuildDropTableSQL generates a safe DROP TABLE statement.
func (p Profile) BuildDropTableSQL(database, schema, table string) string {
	target := p.QualifyTable(database, schema, table)
	return fmt.Sprintf("DROP TABLE IF EXISTS %s;", target)
}

// BuildTableDesignSQL turns a TableDesignRequest into profile-driven DDL statements.
func (p Profile) BuildTableDesignSQL(req types.TableDesignRequest) ([]string, error) {
	if req.CreateNew {
		if len(req.NewColumns) == 0 {
			return nil, fmt.Errorf("create table requires at least one column")
		}
		stmt := p.BuildCreateTableSQL(req.Database, req.Schema, &types.TableStructure{
			Database: req.Database,
			Schema:   req.Schema,
			Table:    req.Table,
			Columns:  req.NewColumns,
		})
		return []string{stmt}, nil
	}

	target := p.QualifyTable(req.Database, req.Schema, req.Table)
	stmts := make([]string, 0, len(req.Changes))
	for _, ch := range req.Changes {
		switch ch.Action {
		case "addColumn":
			if ch.Column == nil || strings.TrimSpace(ch.Column.Name) == "" {
				return nil, fmt.Errorf("addColumn requires column definition")
			}
			stmts = append(stmts, p.BuildAddColumnSQL(req.Database, req.Schema, req.Table, *ch.Column))
		case "dropColumn":
			if strings.TrimSpace(ch.ColumnName) == "" {
				return nil, fmt.Errorf("dropColumn requires columnName")
			}
			stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s DROP COLUMN %s;", target, p.QuoteIdent(ch.ColumnName)))
		case "renameColumn":
			if strings.TrimSpace(ch.ColumnName) == "" || strings.TrimSpace(ch.NewName) == "" {
				return nil, fmt.Errorf("renameColumn requires columnName and newName")
			}
			if p.Engine == types.EngineSQLServer {
				stmts = append(stmts, fmt.Sprintf("EXEC sp_rename '%s.%s', '%s', 'COLUMN';", req.Table, ch.ColumnName, ch.NewName))
			} else {
				stmts = append(stmts, fmt.Sprintf("ALTER TABLE %s RENAME COLUMN %s TO %s;", target, p.QuoteIdent(ch.ColumnName), p.QuoteIdent(ch.NewName)))
			}
		case "addIndex":
			if strings.TrimSpace(ch.IndexName) == "" || len(ch.IndexColumns) == 0 {
				return nil, fmt.Errorf("addIndex requires indexName and indexColumns")
			}
			qCols := make([]string, len(ch.IndexColumns))
			for i, c := range ch.IndexColumns {
				qCols[i] = p.QuoteIdent(c)
			}
			uniqueKw := ""
			if ch.Unique {
				uniqueKw = "UNIQUE "
			}
			stmts = append(stmts, fmt.Sprintf("CREATE %sINDEX %s ON %s (%s);", uniqueKw, p.QuoteIdent(ch.IndexName), target, strings.Join(qCols, ", ")))
		case "dropIndex":
			if strings.TrimSpace(ch.IndexName) == "" {
				return nil, fmt.Errorf("dropIndex requires indexName")
			}
			if p.Engine.Family() == types.EngineMySQL {
				stmts = append(stmts, fmt.Sprintf("DROP INDEX %s ON %s;", p.QuoteIdent(ch.IndexName), target))
			} else {
				stmts = append(stmts, fmt.Sprintf("DROP INDEX IF EXISTS %s;", p.QuoteIdent(ch.IndexName)))
			}
		default:
			return nil, fmt.Errorf("unsupported table design action %q", ch.Action)
		}
	}
	return stmts, nil
}

func mapColumnType(raw string, target types.EngineKind) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return "TEXT"
	}
	upper := strings.ToUpper(t)
	switch target.Family() {
	case types.EngineMySQL:
		if upper == "TEXT" || upper == "CHARACTER VARYING" {
			return "TEXT"
		}
		if strings.HasPrefix(upper, "TIMESTAMP") {
			return "DATETIME"
		}
		if upper == "JSONB" {
			return "JSON"
		}
	case types.EnginePostgres:
		if upper == "DATETIME" {
			return "TIMESTAMP"
		}
		if upper == "TINYINT(1)" {
			return "BOOLEAN"
		}
	case types.EngineSQLServer:
		if upper == "TEXT" {
			return "NVARCHAR(MAX)"
		}
		if upper == "BOOLEAN" || upper == "BOOL" {
			return "BIT"
		}
	}
	return t
}
