package dialect

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/tawon-app/tawon/engine/internal/types"
)

var (
	reLineComment  = regexp.MustCompile(`--[^\n]*`)
	reBlockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reCreateView   = regexp.MustCompile(`(?is)^\s*CREATE\s+(?:OR\s+REPLACE\s+)?(?:MATERIALIZED\s+)?VIEW\s+(?:IF\s+NOT\s+EXISTS\s+)?([^\s(]+)(?:\s*\(([^)]+)\))?\s+AS\s+(.+)$`)
	reInsertSelect = regexp.MustCompile(`(?is)^\s*INSERT\s+(?:OR\s+\w+\s+)?INTO\s+([^\s(]+)(?:\s*\(([^)]+)\))?\s+((?:WITH|SELECT)\b.+)$`)
	reFromJoin     = regexp.MustCompile(`(?is)\b(?:FROM|JOIN)\s+([a-zA-Z0-9_."` + "`" + `\[\]]+)(?:\s+(?:AS\s+)?([a-zA-Z_][a-zA-Z0-9_]*))?`)
	reQualCol      = regexp.MustCompile(`\b([a-zA-Z_][a-zA-Z0-9_]*)\.([a-zA-Z_][a-zA-Z0-9_]*|\*)\b`)
	reAggFunc      = regexp.MustCompile(`(?i)\b(COUNT|SUM|AVG|MIN|MAX|GROUP_CONCAT|STRING_AGG|ARRAY_AGG|JSON_AGG|COALESCE|ROUND|CAST)\s*\(`)
	reBareIdent    = regexp.MustCompile(`\b[a-zA-Z_][a-zA-Z0-9_]*\b`)
)

var sqlClauseStopwords = map[string]struct{}{
	"WHERE": {}, "JOIN": {}, "LEFT": {}, "RIGHT": {}, "INNER": {}, "OUTER": {}, "FULL": {}, "CROSS": {},
	"ON": {}, "GROUP": {}, "ORDER": {}, "HAVING": {}, "LIMIT": {}, "OFFSET": {}, "UNION": {}, "EXCEPT": {},
	"INTERSECT": {}, "SET": {}, "VALUES": {}, "AS": {}, "AND": {}, "OR": {}, "NOT": {}, "IN": {}, "IS": {},
	"NULL": {}, "TRUE": {}, "FALSE": {}, "CASE": {}, "WHEN": {}, "THEN": {}, "ELSE": {}, "END": {},
	"DISTINCT": {}, "ALL": {}, "ASC": {}, "DESC": {}, "OVER": {}, "PARTITION": {}, "BY": {}, "WINDOW": {},
	"CAST": {}, "COALESCE": {}, "COUNT": {}, "SUM": {}, "AVG": {}, "MIN": {}, "MAX": {}, "ROUND": {},
	"LOWER": {}, "UPPER": {}, "TRIM": {}, "SUBSTR": {}, "SUBSTRING": {}, "CONCAT": {}, "NOW": {},
	"CURRENT_TIMESTAMP": {}, "CURRENT_DATE": {}, "EXTRACT": {}, "DATE_TRUNC": {}, "BETWEEN": {}, "LIKE": {},
	"ILIKE": {}, "EXISTS": {}, "USING": {}, "NATURAL": {}, "LATERAL": {}, "FETCH": {}, "FIRST": {}, "NEXT": {},
}

// AnalyzeLineage parses a SQL statement (SELECT, WITH CTEs, JOINs, INSERT..SELECT, CREATE VIEW..AS)
// and extracts table/CTE/output nodes and column-level lineage edges.
func AnalyzeLineage(sqlText string) *types.LineageGraph {
	cleaned := strings.TrimSpace(reBlockComment.ReplaceAllString(reLineComment.ReplaceAllString(sqlText, ""), " "))
	cleaned = strings.TrimRight(cleaned, "; \t\r\n")

	graph := &types.LineageGraph{
		Nodes: make([]types.LineageNode, 0),
		Edges: make([]types.LineageEdge, 0),
	}
	if cleaned == "" {
		return graph
	}

	targetNodeID := "output"
	targetLabel := "Query Output"
	targetKind := "output"
	var explicitTargetCols []string
	queryBody := cleaned

	if m := reCreateView.FindStringSubmatch(cleaned); m != nil {
		targetLabel = stripIdentQuotes(m[1])
		targetNodeID = "target:" + targetLabel
		targetKind = "target"
		graph.TargetObject = targetLabel
		if strings.TrimSpace(m[2]) != "" {
			for _, c := range splitTopLevelComma(m[2]) {
				explicitTargetCols = append(explicitTargetCols, stripIdentQuotes(strings.TrimSpace(c)))
			}
		}
		queryBody = strings.TrimSpace(m[3])
	} else if m := reInsertSelect.FindStringSubmatch(cleaned); m != nil {
		targetLabel = stripIdentQuotes(m[1])
		targetNodeID = "target:" + targetLabel
		targetKind = "target"
		graph.TargetObject = targetLabel
		if strings.TrimSpace(m[2]) != "" {
			for _, c := range splitTopLevelComma(m[2]) {
				explicitTargetCols = append(explicitTargetCols, stripIdentQuotes(strings.TrimSpace(c)))
			}
		}
		queryBody = strings.TrimSpace(m[3])
	}

	nodeCols := make(map[string]map[string]struct{})
	nodeMeta := make(map[string]types.LineageNode)
	ensureNode := func(id, label, kind string) {
		if _, exists := nodeMeta[id]; !exists {
			nodeMeta[id] = types.LineageNode{ID: id, Label: label, Kind: kind}
			nodeCols[id] = make(map[string]struct{})
		}
	}
	addNodeCol := func(id, col string) {
		if col == "" {
			return
		}
		if _, ok := nodeCols[id]; ok {
			nodeCols[id][col] = struct{}{}
		}
	}

	// 1. Parse WITH CTEs if present.
	ctes, mainSelect := extractCTEs(queryBody)
	cteIDs := make(map[string]string, len(ctes))
	for _, cte := range ctes {
		id := "cte:" + cte.name
		cteIDs[strings.ToLower(cte.name)] = id
		ensureNode(id, cte.name, "cte")
	}

	analyzeSelectBlock := func(selSQL, dstNodeID, dstLabel, dstKind string, dstColOverrides []string) {
		ensureNode(dstNodeID, dstLabel, dstKind)

		// Extract FROM / JOIN sources and aliases.
		aliasToNode := make(map[string]string)
		sourceNodes := make([]string, 0)
		fromPart := extractFromSection(selSQL)
		for _, m := range reFromJoin.FindAllStringSubmatch(fromPart, -1) {
			rawTbl := stripIdentQuotes(m[1])
			if rawTbl == "" || strings.HasPrefix(rawTbl, "(") {
				continue
			}
			upperTbl := strings.ToUpper(rawTbl)
			if _, isKW := sqlClauseStopwords[upperTbl]; isKW {
				continue
			}
			var srcID string
			if cid, isCTE := cteIDs[strings.ToLower(rawTbl)]; isCTE {
				srcID = cid
			} else {
				srcID = "table:" + rawTbl
				ensureNode(srcID, rawTbl, "source_table")
			}
			sourceNodes = append(sourceNodes, srcID)
			aliasToNode[strings.ToLower(rawTbl)] = srcID
			// Also register short table name if schema-qualified (e.g. public.users -> users)
			if dot := strings.LastIndex(rawTbl, "."); dot >= 0 {
				aliasToNode[strings.ToLower(rawTbl[dot+1:])] = srcID
			}
			if len(m) > 2 {
				alias := strings.TrimSpace(m[2])
				if alias != "" {
					if _, isKW := sqlClauseStopwords[strings.ToUpper(alias)]; !isKW {
						aliasToNode[strings.ToLower(alias)] = srcID
					}
				}
			}
		}

		// Extract SELECT projection list.
		projText := extractSelectProjection(selSQL)
		if projText == "" {
			return
		}
		items := splitTopLevelComma(projText)
		for idx, rawItem := range items {
			expr, outCol := parseSelectProjectionItem(rawItem, idx)
			if idx < len(dstColOverrides) && dstColOverrides[idx] != "" {
				outCol = dstColOverrides[idx]
			}
			addNodeCol(dstNodeID, outCol)

			// Handle SELECT * or alias.*
			trimmedExpr := strings.TrimSpace(expr)
			if trimmedExpr == "*" {
				for _, sID := range sourceNodes {
					addNodeCol(sID, "*")
					graph.Edges = append(graph.Edges, types.LineageEdge{
						SourceNode:   sID,
						SourceColumn: "*",
						TargetNode:   dstNodeID,
						TargetColumn: outCol,
						Expression:   "*",
						Transform:    "direct",
					})
				}
				continue
			}

			refs := extractColumnRefs(expr, aliasToNode, sourceNodes)
			transform := classifyTransform(expr, outCol, refs)
			if len(refs) == 0 && len(sourceNodes) == 1 {
				// Literal or unresolvable expression attributed to single source if no refs.
				continue
			}
			seenEdge := make(map[string]struct{})
			for _, ref := range refs {
				key := ref.nodeID + "|" + ref.col + "|" + dstNodeID + "|" + outCol
				if _, dup := seenEdge[key]; dup {
					continue
				}
				seenEdge[key] = struct{}{}
				addNodeCol(ref.nodeID, ref.col)
				graph.Edges = append(graph.Edges, types.LineageEdge{
					SourceNode:   ref.nodeID,
					SourceColumn: ref.col,
					TargetNode:   dstNodeID,
					TargetColumn: outCol,
					Expression:   trimmedExpr,
					Transform:    transform,
				})
			}
		}
	}

	for _, cte := range ctes {
		analyzeSelectBlock(cte.body, "cte:"+cte.name, cte.name, "cte", nil)
	}
	analyzeSelectBlock(mainSelect, targetNodeID, targetLabel, targetKind, explicitTargetCols)

	// Finalize deterministic node list ordered: source_table -> cte -> target/output
	kindRank := map[string]int{"source_table": 0, "cte": 1, "target": 2, "output": 3}
	for id, n := range nodeMeta {
		cols := make([]string, 0, len(nodeCols[id]))
		for c := range nodeCols[id] {
			cols = append(cols, c)
		}
		sort.Strings(cols)
		n.Columns = cols
		graph.Nodes = append(graph.Nodes, n)
	}
	sort.Slice(graph.Nodes, func(i, j int) bool {
		ri, rj := kindRank[graph.Nodes[i].Kind], kindRank[graph.Nodes[j].Kind]
		if ri != rj {
			return ri < rj
		}
		return graph.Nodes[i].Label < graph.Nodes[j].Label
	})
	return graph
}

type cteDef struct {
	name string
	body string
}

func extractCTEs(sqlText string) ([]cteDef, string) {
	trimmed := strings.TrimSpace(sqlText)
	upper := strings.ToUpper(trimmed)
	if !strings.HasPrefix(upper, "WITH ") && !strings.HasPrefix(upper, "WITH\n") && !strings.HasPrefix(upper, "WITH\t") {
		return nil, trimmed
	}

	pos := 4
	rest := strings.TrimSpace(trimmed[pos:])
	if strings.HasPrefix(strings.ToUpper(rest), "RECURSIVE ") {
		pos += len(trimmed[pos:]) - len(rest) + len("RECURSIVE")
	}

	var ctes []cteDef
	n := len(trimmed)
	for pos < n {
		// Skip whitespace and commas
		for pos < n && (trimmed[pos] == ' ' || trimmed[pos] == '\t' || trimmed[pos] == '\n' || trimmed[pos] == '\r' || trimmed[pos] == ',') {
			pos++
		}
		if pos >= n {
			break
		}
		// Check if we've reached the main SELECT
		remUpper := strings.ToUpper(trimmed[pos:])
		if strings.HasPrefix(remUpper, "SELECT ") || strings.HasPrefix(remUpper, "SELECT\n") || strings.HasPrefix(remUpper, "SELECT\t") {
			return ctes, strings.TrimSpace(trimmed[pos:])
		}
		// Read CTE name
		nameStart := pos
		for pos < n && !isSpaceOrDelim(trimmed[pos]) {
			pos++
		}
		cteName := stripIdentQuotes(trimmed[nameStart:pos])
		if cteName == "" {
			break
		}
		// Skip optional column list and AS
		openParen := strings.IndexByte(trimmed[pos:], '(')
		if openParen < 0 {
			break
		}
		// Ensure we skip optional column list before AS (...)
		beforeParen := strings.ToUpper(trimmed[pos : pos+openParen])
		if !strings.Contains(beforeParen, "AS") {
			// Skip column list (...)
			closeCol := findMatchingParen(trimmed, pos+openParen)
			if closeCol < 0 {
				break
			}
			pos = closeCol + 1
			openParen = strings.IndexByte(trimmed[pos:], '(')
			if openParen < 0 {
				break
			}
		}
		bodyStart := pos + openParen + 1
		bodyEnd := findMatchingParen(trimmed, pos+openParen)
		if bodyEnd < 0 {
			break
		}
		ctes = append(ctes, cteDef{
			name: cteName,
			body: strings.TrimSpace(trimmed[bodyStart:bodyEnd]),
		})
		pos = bodyEnd + 1
	}
	return ctes, trimmed
}

func isSpaceOrDelim(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '(' || ch == ','
}

func findMatchingParen(s string, openIdx int) int {
	depth := 0
	inSingle := false
	inDouble := false
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if inSingle || inDouble {
			continue
		}
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func extractSelectProjection(sqlText string) string {
	upper := strings.ToUpper(sqlText)
	selIdx := findTopLevelKeyword(upper, "SELECT", 0)
	if selIdx < 0 {
		return ""
	}
	start := selIdx + len("SELECT")
	rest := strings.TrimSpace(sqlText[start:])
	if strings.HasPrefix(strings.ToUpper(rest), "DISTINCT ") {
		start += (len(sqlText[start:]) - len(rest)) + len("DISTINCT ")
	}
	fromIdx := findTopLevelKeyword(upper, "FROM", start)
	if fromIdx < 0 {
		return strings.TrimSpace(sqlText[start:])
	}
	return strings.TrimSpace(sqlText[start:fromIdx])
}

func extractFromSection(sqlText string) string {
	upper := strings.ToUpper(sqlText)
	fromIdx := findTopLevelKeyword(upper, "FROM", 0)
	if fromIdx < 0 {
		return ""
	}
	end := len(sqlText)
	for _, kw := range []string{"WHERE", "GROUP", "HAVING", "ORDER", "LIMIT", "UNION"} {
		if idx := findTopLevelKeyword(upper, kw, fromIdx+4); idx >= 0 && idx < end {
			end = idx
		}
	}
	return sqlText[fromIdx:end]
}

func findTopLevelKeyword(upper, keyword string, start int) int {
	depth := 0
	inSingle := false
	inDouble := false
	kwLen := len(keyword)
	for i := start; i <= len(upper)-kwLen; i++ {
		ch := upper[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			continue
		}
		if inSingle || inDouble {
			continue
		}
		if ch == '(' {
			depth++
			continue
		}
		if ch == ')' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		if upper[i:i+kwLen] == keyword {
			beforeOK := i == 0 || !isLineageIdentByte(upper[i-1])
			afterOK := i+kwLen == len(upper) || !isLineageIdentByte(upper[i+kwLen])
			if beforeOK && afterOK {
				return i
			}
		}
	}
	return -1
}

func isLineageIdentByte(ch byte) bool {
	return (ch >= 'A' && ch <= 'Z') || (ch >= 'a' && ch <= 'z') || (ch >= '0' && ch <= '9') || ch == '_'
}

func splitTopLevelComma(s string) []string {
	var parts []string
	depth := 0
	inSingle := false
	inDouble := false
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if !inSingle && !inDouble {
			if ch == '(' {
				depth++
			} else if ch == ')' && depth > 0 {
				depth--
			} else if ch == ',' && depth == 0 {
				parts = append(parts, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		parts = append(parts, tail)
	}
	return parts
}

func parseSelectProjectionItem(item string, idx int) (expr, alias string) {
	trimmed := strings.TrimSpace(item)
	upper := strings.ToUpper(trimmed)

	// Check for top-level " AS alias"
	asIdx := -1
	depth := 0
	inSingle := false
	inDouble := false
	for i := 0; i <= len(upper)-4; i++ {
		ch := upper[i]
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
		} else if ch == '"' && !inSingle {
			inDouble = !inDouble
		} else if !inSingle && !inDouble {
			if ch == '(' {
				depth++
			} else if ch == ')' && depth > 0 {
				depth--
			} else if depth == 0 && (upper[i:i+4] == " AS " || upper[i:i+4] == "\tAS " || upper[i:i+4] == "\nAS ") {
				asIdx = i
			}
		}
	}
	if asIdx >= 0 {
		expr = strings.TrimSpace(trimmed[:asIdx])
		alias = stripIdentQuotes(strings.TrimSpace(trimmed[asIdx+4:]))
		return expr, alias
	}

	// Trailing bare alias without AS: e.g. `c.email customer_email`
	if !strings.ContainsAny(trimmed, "()") {
		fields := strings.Fields(trimmed)
		if len(fields) == 2 {
			if _, isKW := sqlClauseStopwords[strings.ToUpper(fields[1])]; !isKW {
				return fields[0], stripIdentQuotes(fields[1])
			}
		}
	}

	// Fallback: derive column name from expression tail
	if dot := strings.LastIndex(trimmed, "."); dot >= 0 && !strings.ContainsAny(trimmed[dot+1:], " ()+-*/") {
		return trimmed, stripIdentQuotes(trimmed[dot+1:])
	}
	if reBareIdent.MatchString(trimmed) && !strings.ContainsAny(trimmed, " ()+-*/") {
		return trimmed, stripIdentQuotes(trimmed)
	}
	return trimmed, fmt.Sprintf("expr_%d", idx+1)
}

type colRef struct {
	nodeID string
	col    string
}

func extractColumnRefs(expr string, aliasToNode map[string]string, sourceNodes []string) []colRef {
	// Strip string literals first so we don't parse words inside '...' as columns.
	noStr := stripSingleQuotedLiterals(expr)
	var refs []colRef

	// 1. Qualified refs: alias.col or table.col
	qualMatches := reQualCol.FindAllStringSubmatch(noStr, -1)
	if len(qualMatches) > 0 {
		for _, m := range qualMatches {
			qualifier := strings.ToLower(m[1])
			col := m[2]
			if nodeID, ok := aliasToNode[qualifier]; ok {
				refs = append(refs, colRef{nodeID: nodeID, col: col})
			} else {
				refs = append(refs, colRef{nodeID: "table:" + m[1], col: col})
			}
		}
		return refs
	}

	// 2. Unqualified refs: attribute to primary source when unambiguous (single source or best match)
	if len(sourceNodes) == 0 {
		return nil
	}
	primary := sourceNodes[0]
	for _, tok := range reBareIdent.FindAllString(noStr, -1) {
		if _, isKW := sqlClauseStopwords[strings.ToUpper(tok)]; isKW {
			continue
		}
		refs = append(refs, colRef{nodeID: primary, col: tok})
	}
	return refs
}

func classifyTransform(expr, outCol string, refs []colRef) string {
	if reAggFunc.MatchString(expr) {
		return "aggregate"
	}
	if len(refs) > 1 || strings.ContainsAny(expr, "+-*/|()") {
		return "expression"
	}
	if len(refs) == 1 && !strings.EqualFold(refs[0].col, outCol) {
		return "alias"
	}
	return "direct"
}

func stripIdentQuotes(s string) string {
	s = strings.TrimSpace(s)
	s = strings.Trim(s, "\"`[]")
	return s
}

func stripSingleQuotedLiterals(s string) string {
	var b strings.Builder
	inSingle := false
	for i := 0; i < len(s); i++ {
		if s[i] == '\'' {
			inSingle = !inSingle
			b.WriteByte(' ')
			continue
		}
		if inSingle {
			b.WriteByte(' ')
		} else {
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
