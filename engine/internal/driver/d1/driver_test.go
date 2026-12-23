package d1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestSession(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const path = "/client/v4/accounts/acct/d1/database/uuid"
		switch {
		case r.Header.Get("Authorization") != "Bearer tok":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`))
		case r.Method == http.MethodGet && r.URL.Path == path:
			_, _ = w.Write([]byte(`{"success":true,"result":{"uuid":"uuid","name":"shop","file_size":4096}}`))
		case r.Method == http.MethodPost && r.URL.Path == path+"/raw":
			var in struct{ SQL string }
			_ = json.NewDecoder(r.Body).Decode(&in)
			sent = append(sent, in.SQL)
			_, _ = w.Write([]byte(`{"success":true,"result":[
				{"results":{"columns":["zeta","id","id"],"rows":[["a",1000000,9007199254740993],["b",2,3]]},"meta":{"changes":2}},
				{"results":{"columns":[],"rows":[]},"meta":{"changes":3}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cfg := types.ConnectionConfig{URI: srv.URL, Username: "acct", Database: "uuid", Password: "tok"}

	bad := cfg
	bad.Password = "nope"
	if _, err := New().Open(t.Context(), bad); err == nil || err.Error() != "d1: Authentication error" {
		t.Fatalf("bad token: %v", err)
	}
	s, err := New().Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if dbs, err := s.ListDatabases(t.Context()); err != nil || dbs[0].Name != "shop" {
		t.Fatalf("databases = %+v, %v", dbs, err)
	}

	res, err := s.Query(t.Context(), "", "", "SELECT * FROM t", 1)
	if err != nil {
		t.Fatal(err)
	}
	if res.Columns[0].Name != "zeta" || len(res.Columns) != 3 || !res.HasMore || res.RowCount != 1 {
		t.Errorf("result = %+v", res)
	}
	if res.Rows[0][1].Display != "1000000" || res.Rows[0][2].Display != "9007199254740993" {
		t.Errorf("numbers lost precision: %+v", res.Rows[0])
	}

	// A second statement would slip past the read-only guard.
	if _, err := s.Query(t.Context(), "", "", "SELECT 1; DROP TABLE t", 1); err == nil {
		t.Error("a script was sent as one query")
	}

	sent = nil
	n, err := s.ExecBatch(t.Context(), "", "", []string{"UPDATE t SET a = 1;", "DELETE FROM t WHERE id = 2 -- note"})
	if err != nil || n != 5 {
		t.Fatalf("affected = %d, %v", n, err)
	}
	if len(sent) != 1 || strings.Count(sent[0], ";") != 2 {
		t.Errorf("batch was not one request: %q", sent)
	}
}
