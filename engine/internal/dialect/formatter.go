package dialect

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/tawon-app/tawon/engine/internal/types"
)

type sqlTokenKind int

const (
	tokWord sqlTokenKind = iota
	tokString
	tokIdent
	tokComment
	tokPunct
	tokNumber
)

type sqlToken struct {
	kind sqlTokenKind
	text string
	line int
}

var uppercaseKeywords = map[string]bool{
	"SELECT": true, "DISTINCT": true, "FROM": true, "WHERE": true, "AND": true, "OR": true, "NOT": true,
	"IN": true, "IS": true, "NULL": true, "AS": true, "ON": true, "USING": true,
	"JOIN": true, "INNER": true, "LEFT": true, "RIGHT": true, "FULL": true, "OUTER": true, "CROSS": true,
	"GROUP": true, "BY": true, "ORDER": true, "HAVING": true, "LIMIT": true, "OFFSET": true, "FETCH": true, "NEXT": true, "ROWS": true, "ONLY": true,
	"ASC": true, "DESC": true, "NULLS": true, "FIRST": true, "LAST": true,
	"INSERT": true, "INTO": true, "VALUES": true, "UPDATE": true, "SET": true, "DELETE": true,
	"CREATE": true, "ALTER": true, "DROP": true, "TRUNCATE": true, "TABLE": true, "INDEX": true, "VIEW": true,
	"IF": true, "EXISTS": true, "PRIMARY": true, "KEY": true, "FOREIGN": true, "REFERENCES": true,
	"UNION": true, "ALL": true, "INTERSECT": true, "EXCEPT": true, "WITH": true, "RECURSIVE": true,
	"CASE": true, "WHEN": true, "THEN": true, "ELSE": true, "END": true,
	"LIKE": true, "ILIKE": true, "BETWEEN": true, "CAST": true, "RETURNING": true,
	"COUNT": true, "SUM": true, "AVG": true, "MIN": true, "MAX": true, "COALESCE": true,
	"TRUE": true, "FALSE": true, "BEGIN": true, "COMMIT": true, "ROLLBACK": true, "EXPLAIN": true, "ANALYZE": true,
}

func tokenizeSQL(input string) ([]sqlToken, []types.LintIssue) {
	var tokens []sqlToken
	var issues []types.LintIssue
	n := len(input)
	i := 0
	line := 1

	for i < n {
		ch := input[i]
		if ch == '\n' {
			line++
			i++
			continue
		}
		if unicode.IsSpace(rune(ch)) {
			i++
			continue
		}

		// Line comment
		if ch == '-' && i+1 < n && input[i+1] == '-' {
			start := i
			startLine := line
			i += 2
			for i < n && input[i] != '\n' {
				i++
			}
			tokens = append(tokens, sqlToken{kind: tokComment, text: input[start:i], line: startLine})
			continue
		}

		// Block comment
		if ch == '/' && i+1 < n && input[i+1] == '*' {
			start := i
			startLine := line
			i += 2
			closed := false
			for i+1 < n {
				if input[i] == '\n' {
					line++
				}
				if input[i] == '*' && input[i+1] == '/' {
					i += 2
					closed = true
					break
				}
				i++
			}
			if !closed {
				i = n
				issues = append(issues, types.LintIssue{
					Severity: "error",
					Code:     "ERR_UNCLOSED_COMMENT",
					Message:  "Unclosed block comment /* ... */",
					Line:     startLine,
				})
			}
			tokens = append(tokens, sqlToken{kind: tokComment, text: input[start:i], line: startLine})
			continue
		}

		// Single-quoted string literal
		if ch == '\'' {
			start := i
			startLine := line
			i++
			closed := false
			for i < n {
				if input[i] == '\n' {
					line++
				}
				if input[i] == '\'' {
					if i+1 < n && input[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				issues = append(issues, types.LintIssue{
					Severity: "error",
					Code:     "ERR_UNCLOSED_STRING",
					Message:  "Unclosed string literal starting with '",
					Line:     startLine,
				})
			}
			tokens = append(tokens, sqlToken{kind: tokString, text: input[start:i], line: startLine})
			continue
		}

		// Quoted identifier
		if ch == '"' || ch == '`' {
			quote := ch
			start := i
			startLine := line
			i++
			closed := false
			for i < n {
				if input[i] == quote {
					if i+1 < n && input[i+1] == quote {
						i += 2
						continue
					}
					i++
					closed = true
					break
				}
				i++
			}
			if !closed {
				issues = append(issues, types.LintIssue{
					Severity: "error",
					Code:     "ERR_UNCLOSED_IDENT",
					Message:  fmt.Sprintf("Unclosed quoted identifier %c", quote),
					Line:     startLine,
				})
			}
			tokens = append(tokens, sqlToken{kind: tokIdent, text: input[start:i], line: startLine})
			continue
		}

		// Number
		if unicode.IsDigit(rune(ch)) {
			start := i
			for i < n && (unicode.IsDigit(rune(input[i])) || input[i] == '.') {
				i++
			}
			tokens = append(tokens, sqlToken{kind: tokNumber, text: input[start:i], line: line})
			continue
		}

		// Word / keyword / identifier
		if unicode.IsLetter(rune(ch)) || ch == '_' || ch == ':' {
			start := i
			i++
			for i < n && (unicode.IsLetter(rune(input[i])) || unicode.IsDigit(rune(input[i])) || input[i] == '_' || input[i] == '$') {
				i++
			}
			tokens = append(tokens, sqlToken{kind: tokWord, text: input[start:i], line: line})
			continue
		}

		// Multi-char operators
		if i+1 < n {
			two := input[i : i+2]
			if two == "::" || two == "!=" || two == "<>" || two == "<=" || two == ">=" || two == "||" || two == "->" || two == "->>" {
				tokens = append(tokens, sqlToken{kind: tokPunct, text: two, line: line})
				i += 2
				continue
			}
		}

		tokens = append(tokens, sqlToken{kind: tokPunct, text: string(ch), line: line})
		i++
	}
	return tokens, issues
}

// FormatSQL pretty-prints SQL while preserving string literals, comments, quoted identifiers, and subqueries.
func FormatSQL(sqlText string) string {
	trimmed := strings.TrimSpace(sqlText)
	if trimmed == "" {
		return ""
	}
	tokens, _ := tokenizeSQL(trimmed)
	if len(tokens) == 0 {
		return trimmed
	}

	var b strings.Builder
	indent := 0
	writeIndent := func(extra int) {
		n := indent + extra
		if n < 0 {
			n = 0
		}
		for k := 0; k < n; k++ {
			b.WriteString("  ")
		}
	}

	atLineStart := true
	prevText := ""

	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		text := tok.text
		upper := ""
		if tok.kind == tokWord {
			upper = strings.ToUpper(text)
			if uppercaseKeywords[upper] {
				text = upper
			}
		}

		// Combine multi-word clause headers cleanly
		nextUpper := ""
		if i+1 < len(tokens) && tokens[i+1].kind == tokWord {
			nextUpper = strings.ToUpper(tokens[i+1].text)
		}

		if tok.kind == tokComment {
			if !atLineStart {
				b.WriteByte('\n')
				writeIndent(0)
			}
			b.WriteString(text)
			b.WriteByte('\n')
			writeIndent(0)
			atLineStart = true
			prevText = ""
			continue
		}

		if text == ";" {
			b.WriteString(";\n")
			if i+1 < len(tokens) {
				b.WriteByte('\n')
				writeIndent(0)
			}
			atLineStart = true
			prevText = ";"
			continue
		}

		if text == "," {
			b.WriteString(",\n")
			writeIndent(1)
			atLineStart = true
			prevText = ","
			continue
		}

		if text == "(" {
			if !atLineStart && prevText != "(" && prevText != "." && !isFunctionCall(prevText) {
				b.WriteByte(' ')
			}
			b.WriteByte('(')
			indent++
			atLineStart = false
			prevText = "("
			continue
		}

		if text == ")" {
			if indent > 0 {
				indent--
			}
			b.WriteByte(')')
			atLineStart = false
			prevText = ")"
			continue
		}

		if text == "." || text == "::" {
			b.WriteString(text)
			atLineStart = false
			prevText = text
			continue
		}

		// Major clause line breaks
		isMajorClause := false
		isSubClause := false
		if tok.kind == tokWord {
			switch upper {
			case "SELECT", "FROM", "WHERE", "HAVING", "LIMIT", "OFFSET", "UNION", "INTERSECT", "EXCEPT", "VALUES", "SET", "RETURNING":
				isMajorClause = true
			case "GROUP", "ORDER":
				if nextUpper == "BY" {
					isMajorClause = true
				}
			case "LEFT", "RIGHT", "INNER", "FULL", "CROSS":
				if nextUpper == "JOIN" || nextUpper == "OUTER" {
					isMajorClause = true
				}
			case "JOIN":
				if prevText != "LEFT" && prevText != "RIGHT" && prevText != "INNER" && prevText != "FULL" && prevText != "CROSS" && prevText != "OUTER" {
					isMajorClause = true
				}
			case "AND", "OR":
				isSubClause = true
			}
		}

		if isMajorClause && !atLineStart {
			b.WriteByte('\n')
			writeIndent(0)
			atLineStart = true
		} else if isSubClause && !atLineStart {
			b.WriteByte('\n')
			writeIndent(1)
			atLineStart = true
		}

		if !atLineStart && prevText != "(" && prevText != "." && prevText != "::" {
			b.WriteByte(' ')
		}
		b.WriteString(text)
		atLineStart = false
		prevText = text
	}

	return strings.TrimSpace(b.String())
}

func isFunctionCall(prev string) bool {
	u := strings.ToUpper(prev)
	switch u {
	case "COUNT", "SUM", "AVG", "MIN", "MAX", "COALESCE", "CAST", "LOWER", "UPPER", "TRIM", "SUBSTR", "SUBSTRING", "DATE", "NOW", "LENGTH", "JSON_EXTRACT":
		return true
	}
	return false
}

// LintSQL performs fast static checks on a SQL script before execution.
func LintSQL(sqlText string) []types.LintIssue {
	tokens, issues := tokenizeSQL(sqlText)

	// Check balanced parentheses
	depth := 0
	lastOpenLine := 1
	for _, t := range tokens {
		if t.kind == tokPunct && t.text == "(" {
			if depth == 0 {
				lastOpenLine = t.line
			}
			depth++
		} else if t.kind == tokPunct && t.text == ")" {
			depth--
			if depth < 0 {
				issues = append(issues, types.LintIssue{
					Severity: "error",
					Code:     "ERR_UNBALANCED_PARENS",
					Message:  "Unexpected closing parenthesis ')'",
					Line:     t.line,
				})
				depth = 0
			}
		}
	}
	if depth > 0 {
		issues = append(issues, types.LintIssue{
			Severity: "error",
			Code:     "ERR_UNBALANCED_PARENS",
			Message:  fmt.Sprintf("%d unclosed parenthesis '('", depth),
			Line:     lastOpenLine,
		})
	}

	// Statement-level static checks
	spans := SplitStatements(sqlText)
	for _, sp := range spans {
		stTokens, _ := tokenizeSQL(sp.SQL)
		var words []sqlToken
		hasStar := false
		for _, t := range stTokens {
			if t.kind == tokWord {
				words = append(words, t)
			}
			if t.kind == tokPunct && t.text == "*" {
				hasStar = true
			}
		}
		if len(words) == 0 {
			continue
		}
		first := strings.ToUpper(words[0].text)
		hasWord := func(target string) bool {
			for _, w := range words[1:] {
				if strings.EqualFold(w.text, target) {
					return true
				}
			}
			return false
		}

		switch first {
		case "UPDATE", "DELETE":
			if !hasWord("WHERE") {
				issues = append(issues, types.LintIssue{
					Severity: "warning",
					Code:     "WARN_NO_WHERE",
					Message:  fmt.Sprintf("%s without a WHERE clause affects every row in the table", first),
					Line:     words[0].line,
				})
			}
		case "DROP", "TRUNCATE":
			issues = append(issues, types.LintIssue{
				Severity: "warning",
				Code:     "WARN_DESTRUCTIVE",
				Message:  fmt.Sprintf("Destructive %s statement detected", first),
				Line:     words[0].line,
			})
		case "SELECT":
			if hasStar && hasWord("FROM") && !hasWord("LIMIT") && !hasWord("TOP") && !hasWord("FETCH") && !hasWord("COUNT") {
				issues = append(issues, types.LintIssue{
					Severity: "info",
					Code:     "INFO_SELECT_STAR_NO_LIMIT",
					Message:  "SELECT * without LIMIT may scan a large table",
					Line:     words[0].line,
				})
			}
		}
	}

	return issues
}
