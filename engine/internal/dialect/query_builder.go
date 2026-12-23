package dialect

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// BuildTruncateTableSQL returns a dialect-safe statement to delete all rows from a table.
func (p Profile) BuildTruncateTableSQL(database, schema, table string) string {
	target := p.QualifyTable(database, schema, table)
	if p.Engine.Family() == types.EngineSQLite {
		return fmt.Sprintf("DELETE FROM %s;", target)
	}
	return fmt.Sprintf("TRUNCATE TABLE %s;", target)
}

// BuildVisualSQL generates dialect-accurate SQL from a VisualQuerySpec.
func (p Profile) BuildVisualSQL(spec types.VisualQuerySpec) (string, error) {
	base := strings.TrimSpace(spec.BaseTable)
	if base == "" {
		return "", fmt.Errorf("base table is required")
	}

	var b strings.Builder
	b.WriteString("SELECT ")
	if spec.Distinct {
		b.WriteString("DISTINCT ")
	}

	if len(spec.Columns) == 0 {
		b.WriteString("*")
	} else {
		colExprs := make([]string, 0, len(spec.Columns))
		for _, c := range spec.Columns {
			expr := p.quoteTableCol(c.Table, c.Column, len(spec.Joins) > 0)
			agg := strings.ToUpper(strings.TrimSpace(c.Aggregate))
			if agg != "" {
				switch agg {
				case "COUNT", "SUM", "AVG", "MIN", "MAX":
					expr = fmt.Sprintf("%s(%s)", agg, expr)
				}
			}
			if alias := strings.TrimSpace(c.Alias); alias != "" {
				expr = fmt.Sprintf("%s AS %s", expr, p.QuoteIdent(alias))
			}
			colExprs = append(colExprs, expr)
		}
		b.WriteString(strings.Join(colExprs, ",\n       "))
	}

	b.WriteString("\nFROM ")
	b.WriteString(p.QualifyTable(spec.Database, spec.Schema, base))

	for _, j := range spec.Joins {
		jt := strings.ToUpper(strings.TrimSpace(j.JoinType))
		switch jt {
		case "INNER", "LEFT", "RIGHT", "FULL":
		default:
			jt = "INNER"
		}
		rightQualified := p.QualifyTable(spec.Database, spec.Schema, j.RightTable)
		leftRef := p.quoteTableCol(j.LeftTable, j.LeftColumn, true)
		rightRef := p.quoteTableCol(j.RightTable, j.RightColumn, true)
		fmt.Fprintf(&b, "\n%s JOIN %s ON %s = %s", jt, rightQualified, leftRef, rightRef)
	}

	if len(spec.Filters) > 0 {
		b.WriteString("\nWHERE ")
		for i, f := range spec.Filters {
			if i > 0 {
				conn := strings.ToUpper(strings.TrimSpace(f.Connector))
				if conn != "OR" {
					conn = "AND"
				}
				fmt.Fprintf(&b, "\n  %s ", conn)
			}
			colRef := p.quoteTableCol(f.Table, f.Column, len(spec.Joins) > 0)
			op := strings.ToUpper(strings.TrimSpace(f.Operator))
			switch op {
			case "IS NULL", "IS NOT NULL":
				fmt.Fprintf(&b, "%s %s", colRef, op)
			case "IN":
				parts := strings.Split(f.Value, ",")
				lits := make([]string, 0, len(parts))
				for _, part := range parts {
					trimmed := strings.TrimSpace(part)
					if trimmed != "" {
						lits = append(lits, p.formatSmartScalar(trimmed))
					}
				}
				if len(lits) == 0 {
					lits = append(lits, "NULL")
				}
				fmt.Fprintf(&b, "%s IN (%s)", colRef, strings.Join(lits, ", "))
			case "=", "!=", "<>", ">", ">=", "<", "<=", "LIKE", "ILIKE":
				fmt.Fprintf(&b, "%s %s %s", colRef, op, p.formatSmartScalar(f.Value))
			default:
				fmt.Fprintf(&b, "%s = %s", colRef, p.formatSmartScalar(f.Value))
			}
		}
	}

	if len(spec.GroupBy) > 0 {
		gb := make([]string, 0, len(spec.GroupBy))
		for _, g := range spec.GroupBy {
			g = strings.TrimSpace(g)
			if g == "" {
				continue
			}
			if tbl, col, ok := strings.Cut(g, "."); ok {
				gb = append(gb, p.quoteTableCol(tbl, col, len(spec.Joins) > 0))
			} else {
				gb = append(gb, p.QuoteIdent(g))
			}
		}
		if len(gb) > 0 {
			b.WriteString("\nGROUP BY ")
			b.WriteString(strings.Join(gb, ", "))
		}
	}

	if len(spec.Orders) > 0 {
		ords := make([]string, 0, len(spec.Orders))
		for _, o := range spec.Orders {
			dir := "ASC"
			if strings.EqualFold(strings.TrimSpace(o.Direction), "DESC") {
				dir = "DESC"
			}
			colRef := p.quoteTableCol(o.Table, o.Column, len(spec.Joins) > 0)
			ords = append(ords, colRef+" "+dir)
		}
		if len(ords) > 0 {
			b.WriteString("\nORDER BY ")
			b.WriteString(strings.Join(ords, ", "))
		}
	}

	if spec.Limit > 0 {
		if p.UsesTopOrOffsetFetch {
			if len(spec.Orders) == 0 {
				b.WriteString("\nORDER BY (SELECT NULL)")
			}
			fmt.Fprintf(&b, "\nOFFSET 0 ROWS FETCH NEXT %d ROWS ONLY", spec.Limit)
		} else {
			fmt.Fprintf(&b, "\nLIMIT %d", spec.Limit)
		}
	}

	b.WriteString(";")
	return b.String(), nil
}

func (p Profile) quoteTableCol(table, column string, qualifyWithTable bool) string {
	col := strings.TrimSpace(column)
	if col == "*" {
		if qualifyWithTable && strings.TrimSpace(table) != "" {
			return p.QuoteIdent(table) + ".*"
		}
		return "*"
	}
	if qualifyWithTable && strings.TrimSpace(table) != "" {
		return p.QuoteIdent(table) + "." + p.QuoteIdent(col)
	}
	return p.QuoteIdent(col)
}

func (p Profile) formatSmartScalar(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if strings.EqualFold(trimmed, "NULL") {
		return "NULL"
	}
	if strings.EqualFold(trimmed, "TRUE") {
		return p.FormatLiteral(true)
	}
	if strings.EqualFold(trimmed, "FALSE") {
		return p.FormatLiteral(false)
	}
	if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return p.FormatLiteral(i)
	}
	if f, err := strconv.ParseFloat(trimmed, 64); err == nil {
		return p.FormatLiteral(f)
	}
	return p.FormatLiteral(raw)
}

// ExtractParameters scans SQL for named parameters (:param or {{param}}), ignoring
// string literals, quoted identifiers, comments, and PostgreSQL ::type casts.
func ExtractParameters(sqlText string) []types.QueryParameter {
	seen := make(map[string]struct{})
	out := make([]types.QueryParameter, 0)
	scanSQLTokens(sqlText, func(name, syntax string) string {
		if _, exists := seen[name]; !exists {
			seen[name] = struct{}{}
			out = append(out, types.QueryParameter{Name: name, Syntax: syntax})
		}
		return syntax
	})
	return out
}

// SubstituteParameters replaces named parameters (:param or {{param}}) outside strings/comments
// with properly dialect-escaped SQL literals.
func (p Profile) SubstituteParameters(sqlText string, values map[string]string) string {
	return scanSQLTokens(sqlText, func(name, syntax string) string {
		val, ok := values[name]
		if !ok {
			return syntax
		}
		return p.formatSmartScalar(val)
	})
}

func scanSQLTokens(sqlText string, onParam func(name, rawSyntax string) string) string {
	var out strings.Builder
	out.Grow(len(sqlText))

	n := len(sqlText)
	i := 0
	for i < n {
		ch := sqlText[i]

		// Line comment --
		if ch == '-' && i+1 < n && sqlText[i+1] == '-' {
			start := i
			i += 2
			for i < n && sqlText[i] != '\n' {
				i++
			}
			out.WriteString(sqlText[start:i])
			continue
		}

		// Block comment /* ... */
		if ch == '/' && i+1 < n && sqlText[i+1] == '*' {
			start := i
			i += 2
			for i+1 < n && !(sqlText[i] == '*' && sqlText[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			out.WriteString(sqlText[start:i])
			continue
		}

		// Single-quoted string literal
		if ch == '\'' {
			start := i
			i++
			for i < n {
				if sqlText[i] == '\'' {
					if i+1 < n && sqlText[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			out.WriteString(sqlText[start:i])
			continue
		}

		// Double-quoted or backtick identifier
		if ch == '"' || ch == '`' {
			quote := ch
			start := i
			i++
			for i < n {
				if sqlText[i] == quote {
					if i+1 < n && sqlText[i+1] == quote {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			out.WriteString(sqlText[start:i])
			continue
		}

		// Mustache parameter {{param}}
		if ch == '{' && i+1 < n && sqlText[i+1] == '{' {
			end := strings.Index(sqlText[i+2:], "}}")
			if end > 0 {
				rawName := strings.TrimSpace(sqlText[i+2 : i+2+end])
				if isValidParamIdent(rawName) {
					rawSyntax := sqlText[i : i+2+end+2]
					out.WriteString(onParam(rawName, rawSyntax))
					i += 2 + end + 2
					continue
				}
			}
		}

		// Colon parameter :param (skip PostgreSQL ::type casts and := assignment)
		if ch == ':' {
			if i+1 < n && sqlText[i+1] == ':' {
				out.WriteString("::")
				i += 2
				continue
			}
			if i > 0 && isIdentChar(rune(sqlText[i-1])) {
				out.WriteByte(ch)
				i++
				continue
			}
			if i+1 < n && isParamStart(rune(sqlText[i+1])) {
				start := i
				j := i + 1
				for j < n && isIdentChar(rune(sqlText[j])) {
					j++
				}
				name := sqlText[i+1 : j]
				rawSyntax := sqlText[start:j]
				out.WriteString(onParam(name, rawSyntax))
				i = j
				continue
			}
		}

		out.WriteByte(ch)
		i++
	}
	return out.String()
}

func isParamStart(r rune) bool {
	return unicode.IsLetter(r) || r == '_'
}

func isIdentChar(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func isValidParamIdent(s string) bool {
	if s == "" {
		return false
	}
	for idx, r := range s {
		if idx == 0 && !isParamStart(r) {
			return false
		}
		if !isIdentChar(r) {
			return false
		}
	}
	return true
}
