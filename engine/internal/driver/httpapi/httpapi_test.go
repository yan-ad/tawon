package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestTunnelBeatsURI(t *testing.T) {
	var host, path string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { host, path = r.Host, r.URL.Path }))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())

	c, err := New("x", types.ConnectionConfig{
		URI: "http://db.internal:9999/prefix/", Host: u.Hostname(), Port: port, SSH: &types.SSHConfig{Enabled: true},
	}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Do(t.Context(), http.MethodGet, "/ping", nil, nil); err != nil {
		t.Fatalf("the request did not go through the tunnel: %v", err)
	}
	if host != "db.internal:9999" || path != "/prefix/ping" {
		t.Errorf("host = %q, path = %q", host, path)
	}
}

func TestCredentialsStayOnTheServer(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) }))
	defer srv.Close()

	c, err := New("x", types.ConnectionConfig{URI: srv.URL}, 1)
	if err != nil {
		t.Fatal(err)
	}
	c.SetHeader("api-key", "secret")
	if _, err := c.Do(t.Context(), http.MethodGet, "/", nil, nil); err == nil || leaked {
		t.Errorf("followed a redirect to another server: leaked=%v err=%v", leaked, err)
	}
}

func TestURICredentials(t *testing.T) {
	c, err := New("x", types.ConnectionConfig{URI: "https://ada:s3cret@db.example/?authToken=tok"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if c.User != "ada" || c.Password != "s3cret" || c.Token != "tok" || c.base.String() != "https://db.example" {
		t.Errorf("client = %+v, base = %s", c, c.base)
	}
	if _, err := New("x", types.ConnectionConfig{URI: "https://ada:s3cret@db example"}, 1); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("err = %v", err)
	}
}

func TestCellKeepsNumbersExact(t *testing.T) {
	for in, want := range map[string]types.CellKind{
		"1000000": types.CellInt, "18446744073709551615": types.CellInt, "0.1": types.CellFloat,
	} {
		if got := Cell(json.Number(in), ""); got.Display != in || got.Kind != want {
			t.Errorf("Cell(%s) = %+v", in, got)
		}
	}
}

func TestParseOrderBy(t *testing.T) {
	got, err := ParseOrderBy(`"created at" DESC, b, c asc`)
	if err == nil {
		t.Errorf("a quoted name with a space was accepted: %+v", got)
	}
	got, err = ParseOrderBy(`"created" DESC, b, c asc`)
	want := []SortKey{{"created", true}, {"b", false}, {"c", false}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestParseObjectRejectsExtraInput(t *testing.T) {
	for _, in := range []string{"SELECT 1", "null", "[]", `{"a":1}{"b":2}`} {
		if _, err := ParseObject("x", in, "{}"); err == nil {
			t.Errorf("%s was accepted", in)
		}
	}
}
