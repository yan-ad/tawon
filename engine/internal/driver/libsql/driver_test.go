package libsql

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	_ "modernc.org/sqlite"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

type condition struct {
	Type string     `json:"type"`
	Step int        `json:"step"`
	Cond *condition `json:"cond"`
}

// newServer answers the Hrana pipeline API from a real in-memory SQLite database.
func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	exec := func(text string) (map[string]any, error) {
		rows, err := db.Query(text)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		names, _ := rows.Columns()
		cols := make([]map[string]any, len(names))
		for i, n := range names {
			cols[i] = map[string]any{"name": n, "decltype": nil}
		}
		out := make([][]map[string]any, 0)
		for rows.Next() {
			vals := make([]any, len(names))
			ptrs := make([]any, len(names))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return nil, err
			}
			row := make([]map[string]any, len(vals))
			for i, v := range vals {
				switch v := v.(type) {
				case nil:
					row[i] = map[string]any{"type": "null"}
				case int64:
					row[i] = map[string]any{"type": "integer", "value": strconv.FormatInt(v, 10)}
				case []byte:
					row[i] = map[string]any{"type": "blob", "base64": base64.RawStdEncoding.EncodeToString(v)}
				default:
					row[i] = map[string]any{"type": "text", "value": v}
				}
			}
			out = append(out, row)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		var changes int64
		if len(names) == 0 {
			_ = db.QueryRow("SELECT changes()").Scan(&changes)
		}
		return map[string]any{"cols": cols, "rows": out, "affected_row_count": changes}, nil
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var in struct {
			Requests []struct {
				Type  string `json:"type"`
				Stmt  stmt   `json:"stmt"`
				Batch struct {
					Steps []struct {
						Condition *condition `json:"condition"`
						Stmt      stmt       `json:"stmt"`
					} `json:"steps"`
				} `json:"batch"`
			} `json:"requests"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		req := in.Requests[0]
		reply := map[string]any{"type": "ok"}
		if req.Type == "execute" {
			res, err := exec(req.Stmt.SQL)
			if err != nil {
				reply = map[string]any{"type": "error", "error": map[string]any{"message": err.Error()}}
			} else {
				reply["response"] = map[string]any{"type": "execute", "result": res}
			}
		} else {
			results := make([]any, len(req.Batch.Steps))
			errs := make([]any, len(req.Batch.Steps))
			var holds func(c *condition) bool
			holds = func(c *condition) bool {
				if c == nil {
					return true
				}
				if c.Type == "not" {
					return !holds(c.Cond)
				}
				return results[c.Step] != nil
			}
			for i, st := range req.Batch.Steps {
				if !holds(st.Condition) {
					continue
				}
				if res, err := exec(st.Stmt.SQL); err != nil {
					errs[i] = map[string]any{"message": err.Error()}
				} else {
					results[i] = res
				}
			}
			reply["response"] = map[string]any{"type": "batch", "result": map[string]any{"step_results": results, "step_errors": errs}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{reply, map[string]any{"type": "ok"}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func open(t *testing.T) driver.Session {
	t.Helper()
	s, err := New().Open(t.Context(), types.ConnectionConfig{URI: newServer(t).URL, Password: "tok"})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func mustExec(t *testing.T, s driver.Session, stmts ...string) {
	t.Helper()
	if _, err := s.ExecBatch(t.Context(), "", "", stmts); err != nil {
		t.Fatalf("exec: %v", err)
	}
}

func TestOpenRejectsBadToken(t *testing.T) {
	_, err := New().Open(context.Background(), types.ConnectionConfig{URI: newServer(t).URL, Password: "nope"})
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("want a 401 error, got %v", err)
	}
}

func TestQueryDecodesValues(t *testing.T) {
	s := open(t)
	res, err := s.Query(t.Context(), "", "", "SELECT 9007199254740993 AS big, x'00ff' AS raw, NULL AS empty, 'hi' AS word", 10)
	if err != nil {
		t.Fatal(err)
	}
	row := res.Rows[0]
	if row[0].Kind != types.CellInt || row[0].Display != "9007199254740993" {
		t.Errorf("big integer: %+v", row[0])
	}
	if row[1].Kind != types.CellBytes || row[1].Raw != "AP8=" {
		t.Errorf("blob: %+v", row[1])
	}
	if row[2].Kind != types.CellNull || row[3].Display != "hi" {
		t.Errorf("null and text: %+v %+v", row[2], row[3])
	}
}

func TestExecBatchRollsBack(t *testing.T) {
	s := open(t)
	mustExec(t, s, "CREATE TABLE t (id INTEGER PRIMARY KEY)")

	if _, err := s.ExecBatch(t.Context(), "", "", []string{"INSERT INTO t VALUES (1)", "INSERT INTO t VALUES (1)", "INSERT INTO t VALUES (2)"}); err == nil {
		t.Fatal("want a constraint error")
	}
	res, err := s.Query(t.Context(), "", "", "SELECT count(*) FROM t", 1)
	if err != nil || res.Rows[0][0].Display != "0" {
		t.Fatalf("the failed batch left rows behind: %+v %v", res, err)
	}

	n, err := s.ExecBatch(t.Context(), "", "", []string{"INSERT INTO t VALUES (1)", "INSERT INTO t VALUES (2)"})
	if err != nil || n != 2 {
		t.Fatalf("affected = %d, err = %v", n, err)
	}
}

func TestStructure(t *testing.T) {
	s := open(t)
	mustExec(t, s,
		"CREATE TABLE parent (id INTEGER PRIMARY KEY)",
		"CREATE TABLE sqliteish (id INTEGER PRIMARY KEY, p INTEGER NOT NULL DEFAULT 7 REFERENCES parent(id) ON DELETE CASCADE)",
		"CREATE UNIQUE INDEX by_p ON sqliteish(p)")

	tables, err := s.ListTables(t.Context(), "", "")
	if err != nil || len(tables) != 2 || tables[1].Name != "sqliteish" {
		t.Fatalf("tables = %+v, err = %v", tables, err)
	}
	st, err := s.GetTableStructure(t.Context(), "", "", "sqliteish")
	if err != nil {
		t.Fatal(err)
	}
	p := st.Columns[1]
	if !st.Columns[0].PrimaryKey || p.PrimaryKey || p.Nullable || p.DefaultValue == nil || *p.DefaultValue != "7" {
		t.Errorf("columns = %+v", st.Columns)
	}
	if len(st.Indexes) != 1 || !st.Indexes[0].Unique || st.Indexes[0].Columns[0] != "p" {
		t.Errorf("indexes = %+v", st.Indexes)
	}
	if len(st.ForeignKeys) != 1 || st.ForeignKeys[0].ReferencedTable != "parent" || st.ForeignKeys[0].OnDelete != "CASCADE" {
		t.Errorf("foreign keys = %+v", st.ForeignKeys)
	}
	if !strings.HasPrefix(st.DDL, "CREATE TABLE sqliteish") {
		t.Errorf("ddl = %q", st.DDL)
	}
}

func TestHTTPURI(t *testing.T) {
	for in, want := range map[string]string{
		"libsql://db.turso.io?authToken=x": "https://db.turso.io?authToken=x",
		"libsql://127.0.0.1:8080?tls=0":    "http://127.0.0.1:8080?tls=0",
		"http://localhost:8080":            "http://localhost:8080",
	} {
		if got, err := httpURI(in); err != nil || got != want {
			t.Errorf("httpURI(%q) = %q, %v", in, got, err)
		}
	}
}
