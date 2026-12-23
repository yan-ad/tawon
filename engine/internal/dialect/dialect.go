package dialect

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// RiskLevel classifies the potential impact of a SQL statement.
type RiskLevel string

const (
	RiskRead        RiskLevel = "read"
	RiskWrite       RiskLevel = "write"
	RiskDDL         RiskLevel = "ddl"
	RiskDestructive RiskLevel = "destructive"
)

// StatementSpan represents a single SQL statement sliced from a script.
type StatementSpan struct {
	SQL         string `json:"sql"`
	StartOffset int    `json:"startOffset"`
	EndOffset   int    `json:"endOffset"`
}

// Profile encapsulates engine-specific SQL quoting, pagination, and DML rules.
type Profile struct {
	Engine               types.EngineKind
	QuoteOpen            string
	QuoteClose           string
	SupportsLimitOffset  bool
	UsesTopOrOffsetFetch bool
}

// For returns the SQL dialect profile for an engine.
func For(engine types.EngineKind) Profile {
	switch engine.Family() {
	case types.EngineMySQL:
		return Profile{
			Engine:              engine,
			QuoteOpen:           "`",
			QuoteClose:          "`",
			SupportsLimitOffset: true,
		}
	case types.EngineSQLServer:
		return Profile{
			Engine:               engine,
			QuoteOpen:            "[",
			QuoteClose:           "]",
			UsesTopOrOffsetFetch: true,
		}
	case types.EngineOracle:
		return Profile{
			Engine:               engine,
			QuoteOpen:            `"`,
			QuoteClose:           `"`,
			UsesTopOrOffsetFetch: true,
		}
	default:
		return Profile{
			Engine:              engine,
			QuoteOpen:           `"`,
			QuoteClose:          `"`,
			SupportsLimitOffset: true,
		}
	}
}

// QuoteIdent quotes a SQL identifier safely for the dialect.
func (p Profile) QuoteIdent(ident string) string {
	if ident == "" {
		return p.QuoteOpen + p.QuoteClose
	}
	if p.QuoteClose == "]" {
		return "[" + strings.ReplaceAll(ident, "]", "]]") + "]"
	}
	escaped := strings.ReplaceAll(ident, p.QuoteClose, p.QuoteClose+p.QuoteClose)
	return p.QuoteOpen + escaped + p.QuoteClose
}

// QualifyTable builds a qualified table reference (e.g. "public"."users").
func (p Profile) QualifyTable(database, schema, table string) string {
	parts := make([]string, 0, 3)
	switch p.Engine.Family() {
	case types.EngineMySQL, types.EngineClickHouse:
		if database != "" {
			parts = append(parts, p.QuoteIdent(database))
		}
	case types.EngineSQLServer:
		if database != "" {
			parts = append(parts, p.QuoteIdent(database))
		}
		if schema != "" {
			parts = append(parts, p.QuoteIdent(schema))
		} else if database != "" {
			parts = append(parts, p.QuoteIdent("dbo"))
		}
	case types.EnginePostgres, types.EngineTrino:
		if schema != "" {
			parts = append(parts, p.QuoteIdent(schema))
		}
	}
	parts = append(parts, p.QuoteIdent(table))
	return strings.Join(parts, ".")
}

// BuildSelectTable constructs a paginated SELECT query for browsing table data.
func (p Profile) BuildSelectTable(database, schema, table, whereClause, orderBy string, limit, offset int) string {
	if limit <= 0 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	var b strings.Builder
	b.WriteString("SELECT * FROM ")
	b.WriteString(p.QualifyTable(database, schema, table))
	if w := strings.TrimSpace(whereClause); w != "" {
		b.WriteString(" WHERE ")
		b.WriteString(w)
	}
	ord := strings.TrimSpace(orderBy)
	if p.UsesTopOrOffsetFetch {
		if ord == "" {
			b.WriteString(" ORDER BY (SELECT NULL)")
		} else {
			b.WriteString(" ORDER BY ")
			b.WriteString(ord)
		}
		fmt.Fprintf(&b, " OFFSET %d ROWS FETCH NEXT %d ROWS ONLY", offset, limit)
		return b.String()
	}
	if ord != "" {
		b.WriteString(" ORDER BY ")
		b.WriteString(ord)
	}
	switch p.Engine {
	case types.EngineTrino: // the grammar puts OFFSET first
		fmt.Fprintf(&b, " OFFSET %d LIMIT %d", offset, limit)
	case types.EngineQuestDB: // LIMIT takes a row range
		fmt.Fprintf(&b, " LIMIT %d, %d", offset, offset+limit)
	default:
		fmt.Fprintf(&b, " LIMIT %d OFFSET %d", limit, offset)
	}
	return b.String()
}

// FormatLiteral formats a Go value as a SQL literal for preview/execution.
func (p Profile) FormatLiteral(v any) string {
	if v == nil {
		return "NULL"
	}
	switch val := v.(type) {
	case bool:
		if p.Engine == types.EngineSQLServer {
			if val {
				return "1"
			}
			return "0"
		}
		if val {
			return "TRUE"
		}
		return "FALSE"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return fmt.Sprintf("%v", val)
	case []byte:
		if p.Engine.Family() == types.EnginePostgres {
			return fmt.Sprintf(`'\x%s'::bytea`, hex.EncodeToString(val))
		}
		return fmt.Sprintf("X'%s'", hex.EncodeToString(val))
	case string:
		return "'" + strings.ReplaceAll(val, "'", "''") + "'"
	default:
		s := fmt.Sprintf("%v", val)
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
}

// BuildMutationSQL converts a staged RowMutation into an executable/preview SQL statement.
func (p Profile) BuildMutationSQL(database, schema, table string, m types.RowMutation) (string, error) {
	target := p.QualifyTable(database, schema, table)

	switch m.Kind {
	case types.MutationInsert:
		if len(m.Values) == 0 {
			return "", fmt.Errorf("insert mutation requires at least one column value")
		}
		cols := sortedKeys(m.Values)
		qCols := make([]string, len(cols))
		qVals := make([]string, len(cols))
		for i, c := range cols {
			qCols[i] = p.QuoteIdent(c)
			qVals[i] = p.FormatLiteral(m.Values[c])
		}
		return fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s);", target, strings.Join(qCols, ", "), strings.Join(qVals, ", ")), nil

	case types.MutationUpdate:
		if len(m.PrimaryKey) == 0 {
			return "", fmt.Errorf("update mutation requires primary key values")
		}
		if len(m.Values) == 0 {
			return "", fmt.Errorf("update mutation requires changed column values")
		}
		setCols := sortedKeys(m.Values)
		sets := make([]string, len(setCols))
		for i, c := range setCols {
			sets[i] = fmt.Sprintf("%s = %s", p.QuoteIdent(c), p.FormatLiteral(m.Values[c]))
		}
		where := p.buildWherePK(m.PrimaryKey)
		return fmt.Sprintf("UPDATE %s SET %s WHERE %s;", target, strings.Join(sets, ", "), where), nil

	case types.MutationDelete:
		if len(m.PrimaryKey) == 0 {
			return "", fmt.Errorf("delete mutation requires primary key values")
		}
		where := p.buildWherePK(m.PrimaryKey)
		return fmt.Sprintf("DELETE FROM %s WHERE %s;", target, where), nil

	default:
		return "", fmt.Errorf("unsupported mutation kind: %q", m.Kind)
	}
}

func (p Profile) buildWherePK(pk map[string]any) string {
	keys := sortedKeys(pk)
	conds := make([]string, len(keys))
	for i, k := range keys {
		if pk[k] == nil {
			conds[i] = fmt.Sprintf("%s IS NULL", p.QuoteIdent(k))
		} else {
			conds[i] = fmt.Sprintf("%s = %s", p.QuoteIdent(k), p.FormatLiteral(pk[k]))
		}
	}
	return strings.Join(conds, " AND ")
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SplitStatements splits a SQL script into individual statements while respecting
// string literals, quoted identifiers, dollar-quoted blocks, and comments.
func SplitStatements(script string) []StatementSpan {
	var spans []StatementSpan
	n := len(script)
	start := 0
	inSingle := false
	inDouble := false
	inBacktick := false
	inLineComment := false
	inBlockComment := false
	dollarTag := ""

	flush := func(end int) {
		raw := script[start:end]
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" && !isOnlyComments(trimmed) {
			leadTrim := len(raw) - len(strings.TrimLeft(raw, " \t\r\n"))
			trailTrim := len(raw) - len(strings.TrimRight(raw, " \t\r\n"))
			spans = append(spans, StatementSpan{
				SQL:         trimmed,
				StartOffset: start + leadTrim,
				EndOffset:   end - trailTrim,
			})
		}
		start = end + 1
	}

	for i := 0; i < n; i++ {
		ch := script[i]
		next := byte(0)
		if i+1 < n {
			next = script[i+1]
		}

		if inLineComment {
			if ch == '\n' {
				inLineComment = false
			}
			continue
		}
		if inBlockComment {
			if ch == '*' && next == '/' {
				inBlockComment = false
				i++
			}
			continue
		}
		if dollarTag != "" {
			if ch == '$' && strings.HasPrefix(script[i:], dollarTag) {
				i += len(dollarTag) - 1
				dollarTag = ""
			}
			continue
		}
		if inSingle {
			if ch == '\'' {
				if next == '\'' {
					i++
				} else {
					inSingle = false
				}
			}
			continue
		}
		if inDouble {
			if ch == '"' {
				if next == '"' {
					i++
				} else {
					inDouble = false
				}
			}
			continue
		}
		if inBacktick {
			if ch == '`' {
				if next == '`' {
					i++
				} else {
					inBacktick = false
				}
			}
			continue
		}

		if ch == '-' && next == '-' {
			inLineComment = true
			i++
			continue
		}
		if ch == '/' && next == '*' {
			inBlockComment = true
			i++
			continue
		}
		if ch == '\'' {
			inSingle = true
			continue
		}
		if ch == '"' {
			inDouble = true
			continue
		}
		if ch == '`' {
			inBacktick = true
			continue
		}
		if ch == '$' {
			if tag, ok := parseDollarTag(script[i:]); ok {
				dollarTag = tag
				i += len(tag) - 1
				continue
			}
		}
		if ch == ';' {
			flush(i)
		}
	}
	if start < n {
		flush(n)
	}
	return spans
}

func parseDollarTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == '$' {
			return s[:i+1], true
		}
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
			return "", false
		}
	}
	return "", false
}

func isOnlyComments(s string) bool {
	stripped := stripLeadingComments(s)
	return strings.TrimSpace(stripped) == ""
}

func stripLeadingComments(s string) string {
	for {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "--") {
			idx := strings.IndexByte(s, '\n')
			if idx < 0 {
				return ""
			}
			s = s[idx+1:]
			continue
		}
		if strings.HasPrefix(s, "/*") {
			idx := strings.Index(s, "*/")
			if idx < 0 {
				return ""
			}
			s = s[idx+2:]
			continue
		}
		return s
	}
}

// fluxWrites matches the Flux functions that store or send data somewhere.
var fluxWrites = regexp.MustCompile(`(?i)\b(to|wideTo|post)\s*\(`)

// ClassifyRiskFor categorizes a statement written in the engine's own query language.
func ClassifyRiskFor(engine types.EngineKind, text string) RiskLevel {
	switch engine {
	case types.EngineCouchDB, types.EngineMeilisearch, types.EngineQdrant:
		return RiskRead // these drivers only send searches
	case types.EngineInfluxDB:
		if fluxWrites.MatchString(text) {
			return RiskWrite
		}
		return RiskRead
	default:
		return ClassifyRisk(text)
	}
}

// ClassifyRisk categorizes a SQL statement for read-only and production safety guards.
func ClassifyRisk(sql string) RiskLevel {
	cleaned := strings.ToUpper(stripLeadingComments(sql))
	fields := strings.Fields(cleaned)
	if len(fields) == 0 {
		return RiskRead
	}
	first := fields[0]
	switch first {
	case "SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "PRAGMA", "VALUES":
		return RiskRead
	case "WITH":
		// CTE could wrap DELETE/UPDATE/INSERT.
		for _, tok := range fields[1:] {
			switch tok {
			case "DELETE", "TRUNCATE", "DROP":
				return RiskDestructive
			case "INSERT", "UPDATE", "MERGE":
				return RiskWrite
			}
		}
		return RiskRead
	case "DROP", "TRUNCATE":
		return RiskDestructive
	case "DELETE", "UPDATE":
		hasWhere := false
		for _, tok := range fields[1:] {
			if tok == "WHERE" {
				hasWhere = true
				break
			}
		}
		if !hasWhere {
			return RiskDestructive
		}
		return RiskWrite
	case "ALTER", "CREATE", "RENAME", "GRANT", "REVOKE":
		return RiskDDL
	case "INSERT", "REPLACE", "MERGE", "UPSERT":
		return RiskWrite
	default:
		return RiskWrite
	}
}
