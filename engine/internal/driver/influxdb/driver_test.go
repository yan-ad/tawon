package influxdb

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

const twoTables = `#datatype,string,long,dateTime:RFC3339,double,string
#default,_result,,,,web
,result,table,_time,cpu,host
,,0,2026-12-23T00:00:00Z,98.6,
,,0,2026-12-23T00:01:00Z,,db

#datatype,string,long,dateTime:RFC3339,long
#default,_result,,,
,result,table,_time,requests
,,1,2026-12-23T00:02:00Z,9007199254740993
`

func TestParseCSVMergesTables(t *testing.T) {
	res, err := parseCSV([]byte(twoTables), 10)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range res.Columns {
		names = append(names, c.Name)
	}
	if got := strings.Join(names, ","); got != "_time,cpu,host,requests" {
		t.Fatalf("columns = %s", got)
	}
	want := [][]string{
		{"2026-12-23T00:00:00Z", "98.6", "web", "NULL"},
		{"2026-12-23T00:01:00Z", "NULL", "db", "NULL"},
		{"2026-12-23T00:02:00Z", "NULL", "NULL", "9007199254740993"},
	}
	for i, row := range want {
		for j, text := range row {
			if got := res.Rows[i][j].Display; got != text {
				t.Errorf("row %d column %d = %q, want %q", i, j, got, text)
			}
		}
	}
	if res, err = parseCSV([]byte(twoTables), 2); err != nil || !res.HasMore || res.RowCount != 2 {
		t.Errorf("limited = %+v, %v", res, err)
	}
}

func TestParseCSVReportsLateError(t *testing.T) {
	_, err := parseCSV([]byte("#datatype,string,string\n#default,,\n,error,reference\n,out of memory,897\n"), 10)
	if err == nil || !strings.Contains(err.Error(), "out of memory") {
		t.Fatalf("err = %v", err)
	}
}

func TestBuildTableQuery(t *testing.T) {
	s := &session{bucket: "b"}
	q, err := s.BuildTableQuery(types.TableDataRequest{Table: `x") |> to(bucket: "${r}`, WhereClause: "r.cpu > 5", Limit: 50, Offset: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`r._measurement == "x\") |> to(bucket: \"\${r}")`, "(r) => r.cpu > 5", "limit(n: 50, offset: 100)"} {
		if !strings.Contains(q, want) {
			t.Errorf("missing %s in\n%s", want, q)
		}
	}
	if _, err := s.BuildTableQuery(types.TableDataRequest{Table: "x", OrderBy: "a DESC, b ASC"}); err == nil {
		t.Error("mixed sort directions were accepted")
	}
}

func TestOpenChecksToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/health":
			_, _ = w.Write([]byte(`{"version":"2.7.10"}`))
		case r.Header.Get("Authorization") != "Token tok":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			_, _ = w.Write([]byte(`{"buckets":[{"name":"_tasks"},{"name":"a"},{"name":"metrics"}]}`))
		}
	}))
	defer srv.Close()
	if _, err := New().Open(t.Context(), types.ConnectionConfig{URI: srv.URL, Password: "nope"}); err == nil {
		t.Error("a wrong token was accepted")
	}
	s, err := New().Open(t.Context(), types.ConnectionConfig{URI: srv.URL, Password: "tok", Database: "metrics"})
	if err != nil {
		t.Fatal(err)
	}
	dbs, err := s.ListDatabases(t.Context())
	if err != nil || len(dbs) != 2 || dbs[0].Name != "metrics" {
		t.Errorf("databases = %+v, %v", dbs, err)
	}
}
