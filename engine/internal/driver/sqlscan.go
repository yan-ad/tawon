package driver

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// DefaultRowLimit caps unbounded SELECT results to keep grid rendering responsive.
const DefaultRowLimit = 1000

// ScanSQLRows reads a *sql.Rows cursor into a typed types.QueryResult up to limit rows.
func ScanSQLRows(ctx context.Context, rows *sql.Rows, limit int) (*types.QueryResult, error) {
	defer rows.Close()
	if limit <= 0 {
		limit = DefaultRowLimit
	}

	colTypes, err := rows.ColumnTypes()
	if err != nil {
		return nil, fmt.Errorf("read column metadata: %w", err)
	}

	cols := make([]types.ColumnMeta, len(colTypes))
	for i, ct := range colTypes {
		nullable, ok := ct.Nullable()
		if !ok {
			nullable = true
		}
		cols[i] = types.ColumnMeta{
			Name:     ct.Name(),
			DataType: ct.DatabaseTypeName(),
			Nullable: nullable,
		}
	}

	outRows := make([][]types.CellValue, 0, min(limit, 256))
	rawDest := make([]any, len(cols))
	scanArgs := make([]any, len(cols))
	for i := range scanArgs {
		scanArgs[i] = &rawDest[i]
	}

	hasMore := false
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if len(outRows) >= limit {
			hasMore = true
			break
		}
		if err := rows.Scan(scanArgs...); err != nil {
			return nil, fmt.Errorf("scan row: %w", err)
		}
		row := make([]types.CellValue, len(cols))
		for i, v := range rawDest {
			row[i] = ToCellValue(v, cols[i].DataType)
		}
		outRows = append(outRows, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate rows: %w", err)
	}

	return &types.QueryResult{
		Columns:  cols,
		Rows:     outRows,
		RowCount: len(outRows),
		HasMore:  hasMore,
	}, nil
}

// ToCellValue normalizes any scanned database value into a typed CellValue.
func ToCellValue(v any, dbType string) types.CellValue {
	if v == nil {
		return types.NullCell()
	}

	upperType := strings.ToUpper(dbType)

	switch val := v.(type) {
	case bool:
		if val {
			return types.CellValue{Kind: types.CellBool, Display: "true", Raw: true}
		}
		return types.CellValue{Kind: types.CellBool, Display: "false", Raw: false}
	case int:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: val}
	case int8:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: int64(val)}
	case int16:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: int64(val)}
	case int32:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: int64(val)}
	case int64:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: val}
	case uint:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: val}
	case uint8:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: uint64(val)}
	case uint16:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: uint64(val)}
	case uint32:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: uint64(val)}
	case uint64:
		return types.CellValue{Kind: types.CellInt, Display: fmt.Sprintf("%d", val), Raw: val}
	case float32:
		if math.IsNaN(float64(val)) || math.IsInf(float64(val), 0) {
			return types.CellValue{Kind: types.CellFloat, Display: fmt.Sprintf("%v", val), Raw: fmt.Sprintf("%v", val)}
		}
		return types.CellValue{Kind: types.CellFloat, Display: fmt.Sprintf("%g", val), Raw: float64(val)}
	case float64:
		if math.IsNaN(val) || math.IsInf(val, 0) {
			return types.CellValue{Kind: types.CellFloat, Display: fmt.Sprintf("%v", val), Raw: fmt.Sprintf("%v", val)}
		}
		return types.CellValue{Kind: types.CellFloat, Display: fmt.Sprintf("%g", val), Raw: val}
	case time.Time:
		s := val.Format(time.RFC3339Nano)
		return types.CellValue{Kind: types.CellTimestamp, Display: s, Raw: s}
	case []byte:
		if strings.Contains(upperType, "BLOB") || strings.Contains(upperType, "BINARY") || strings.Contains(upperType, "BYTEA") || !utf8.Valid(val) {
			b64 := base64.StdEncoding.EncodeToString(val)
			return types.CellValue{
				Kind:    types.CellBytes,
				Display: fmt.Sprintf("<%d bytes>", len(val)),
				Raw:     b64,
			}
		}
		s := string(val)
		if looksLikeJSON(s, upperType) {
			return types.CellValue{Kind: types.CellJSON, Display: s, Raw: s}
		}
		return types.CellValue{Kind: types.CellString, Display: s, Raw: s}
	case string:
		if looksLikeJSON(val, upperType) {
			return types.CellValue{Kind: types.CellJSON, Display: val, Raw: val}
		}
		return types.CellValue{Kind: types.CellString, Display: val, Raw: val}
	default:
		if b, err := json.Marshal(val); err == nil {
			s := string(b)
			if len(s) > 0 && (s[0] == '{' || s[0] == '[') {
				return types.CellValue{Kind: types.CellJSON, Display: s, Raw: s}
			}
		}
		s := fmt.Sprintf("%v", val)
		return types.CellValue{Kind: types.CellString, Display: s, Raw: s}
	}
}

func looksLikeJSON(s, upperType string) bool {
	if strings.Contains(upperType, "JSON") {
		return true
	}
	trimmed := strings.TrimSpace(s)
	if len(trimmed) < 2 {
		return false
	}
	if (trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}') || (trimmed[0] == '[' && trimmed[len(trimmed)-1] == ']') {
		return json.Valid([]byte(trimmed))
	}
	return false
}

// ExecSQLOrQuery automatically chooses QueryContext vs ExecContext based on whether
// the SQL returns rows.
func ExecSQLOrQuery(ctx context.Context, db *sql.DB, queryText string, limit int) (*types.QueryResult, error) {
	trimmed := strings.TrimSpace(queryText)
	upper := strings.ToUpper(trimmed)
	isRowReturning := hasRowReturningPrefix(upper)

	if isRowReturning {
		rows, err := db.QueryContext(ctx, queryText)
		if err != nil {
			return nil, err
		}
		return ScanSQLRows(ctx, rows, limit)
	}

	res, err := db.ExecContext(ctx, queryText)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	return &types.QueryResult{
		Columns:      []types.ColumnMeta{},
		Rows:         [][]types.CellValue{},
		RowCount:     0,
		AffectedRows: affected,
	}, nil
}

// SQLTxHandle wraps a standard *sql.Tx (and optional *sql.Conn) as a driver.TxHandle.
type SQLTxHandle struct {
	Tx   *sql.Tx
	Conn *sql.Conn
}

func (h *SQLTxHandle) Query(ctx context.Context, queryText string, limit int) (*types.QueryResult, error) {
	trimmed := strings.TrimSpace(queryText)
	upper := strings.ToUpper(trimmed)
	if hasRowReturningPrefix(upper) {
		rows, err := h.Tx.QueryContext(ctx, queryText)
		if err != nil {
			return nil, err
		}
		return ScanSQLRows(ctx, rows, limit)
	}
	res, err := h.Tx.ExecContext(ctx, queryText)
	if err != nil {
		return nil, err
	}
	affected, _ := res.RowsAffected()
	return &types.QueryResult{
		Columns:      []types.ColumnMeta{},
		Rows:         [][]types.CellValue{},
		RowCount:     0,
		AffectedRows: affected,
	}, nil
}

func (h *SQLTxHandle) Commit() error {
	err := h.Tx.Commit()
	if h.Conn != nil {
		_ = h.Conn.Close()
	}
	return err
}

func (h *SQLTxHandle) Rollback() error {
	err := h.Tx.Rollback()
	if h.Conn != nil {
		_ = h.Conn.Close()
	}
	return err
}

func hasRowReturningPrefix(upper string) bool {
	for {
		upper = strings.TrimSpace(upper)
		if strings.HasPrefix(upper, "--") {
			if idx := strings.IndexByte(upper, '\n'); idx >= 0 {
				upper = upper[idx+1:]
				continue
			}
			return false
		}
		if strings.HasPrefix(upper, "/*") {
			if idx := strings.Index(upper, "*/"); idx >= 0 {
				upper = upper[idx+2:]
				continue
			}
			return false
		}
		break
	}
	prefixes := []string{"SELECT", "WITH", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "PRAGMA", "VALUES", "TABLE"}
	for _, p := range prefixes {
		if strings.HasPrefix(upper, p) {
			if len(upper) == len(p) || isSpaceOrPunct(upper[len(p)]) {
				return true
			}
		}
	}
	return strings.Contains(upper, " RETURNING ")
}

func isSpaceOrPunct(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '(' || b == ';'
}
