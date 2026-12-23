package trino

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// newServer speaks the statement protocol with the given header prefix.
func newServer(t *testing.T, product string, cancelled *[]string) *httptest.Server {
	t.Helper()
	busy := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			_, _ = io.WriteString(w, `{"nodeVersion":{"version":"476"}}`)
			return
		}
		if r.Header.Get("X-"+product+"-User") == "" {
			http.Error(w, "User must be set", http.StatusUnauthorized)
			return
		}
		if _, pw, ok := r.BasicAuth(); ok && pw != "pw" {
			http.Error(w, "Access Denied", http.StatusUnauthorized)
			return
		}
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodDelete:
			*cancelled = append(*cancelled, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && strings.HasPrefix(string(body), "DELETE"):
			_, _ = io.WriteString(w, `{"updateType":"DELETE","updateCount":4}`)
		case r.Method == http.MethodPost && strings.HasPrefix(string(body), "BROKEN"):
			_, _ = io.WriteString(w, `{"error":{"message":"line 1:1: mismatched input"}}`)
		case r.Method == http.MethodPost:
			// The advertised host is unreachable, as it is behind a proxy or tunnel.
			_, _ = io.WriteString(w, `{"nextUri":"http://internal.invalid:8080/v1/statement/q/1"}`)
		case r.URL.Path == "/v1/statement/q/1" && busy:
			busy = false
			w.WriteHeader(http.StatusServiceUnavailable)
		case r.URL.Path == "/v1/statement/q/1":
			_, _ = io.WriteString(w, `{"columns":[{"name":"id","type":"bigint"}],"data":[[9007199254740993],[2]],"nextUri":"http://internal.invalid:8080/v1/statement/q/2"}`)
		case r.URL.Path == "/v1/statement/q/2":
			_, _ = io.WriteString(w, `{"columns":[{"name":"id","type":"bigint"}],"data":[[3]]}`)
		default:
			http.Error(w, fmt.Sprintf("unexpected %s %s", r.Method, r.URL), http.StatusTeapot)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestQueryPagesAndCancels(t *testing.T) {
	var cancelled []string
	s, err := New().Open(t.Context(), types.ConnectionConfig{URI: newServer(t, "Trino", &cancelled).URL, Password: "pw"})
	if err != nil {
		t.Fatal(err)
	}
	cancelled = nil

	res, err := s.Query(t.Context(), "hive", "web", "SELECT id FROM t;", 10)
	if err != nil {
		t.Fatal(err)
	}
	if res.RowCount != 3 || res.HasMore || res.Rows[0][0].Display != "9007199254740993" {
		t.Errorf("result = %+v", res)
	}
	if len(cancelled) != 0 {
		t.Errorf("a finished query was cancelled: %v", cancelled)
	}

	if res, err = s.Query(t.Context(), "hive", "web", "SELECT id FROM t", 1); err != nil || !res.HasMore || res.RowCount != 1 {
		t.Fatalf("limited result = %+v, %v", res, err)
	}
	if len(cancelled) != 1 || cancelled[0] != "/v1/statement/q/2" {
		t.Errorf("cancelled = %v", cancelled)
	}

	if n, err := s.ExecBatch(t.Context(), "hive", "web", []string{"DELETE FROM t"}); err != nil || n != 4 {
		t.Errorf("affected = %d, %v", n, err)
	}
	if _, err := s.Query(t.Context(), "", "", "BROKEN", 1); err == nil || !strings.Contains(err.Error(), "mismatched input") {
		t.Errorf("error = %v", err)
	}
}

func TestOpen(t *testing.T) {
	var cancelled []string
	presto, err := New().Open(t.Context(), types.ConnectionConfig{URI: newServer(t, "Presto", &cancelled).URL})
	if err != nil {
		t.Fatalf("presto: %v", err)
	}
	if v, err := presto.Ping(t.Context()); err != nil || v != "Presto 476" {
		t.Errorf("version = %q, %v", v, err)
	}
	if _, err := New().Open(t.Context(), types.ConnectionConfig{URI: newServer(t, "Trino", &cancelled).URL, Password: "wrong"}); err == nil {
		t.Error("a wrong password was accepted")
	}
}
