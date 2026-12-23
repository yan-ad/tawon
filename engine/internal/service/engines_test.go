package service_test

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/builtin"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// The table browser has to page and filter natively, also on read-only connections.
func TestBrowseDocumentEngines(t *testing.T) {
	cases := []struct {
		engine       types.EngineKind
		table, where string
		order        string
		path         string
		replies      map[string]string
		want         map[string]any
		firstCell    string
	}{
		{
			engine: types.EngineCouchDB, table: "_all_docs", where: `{"n":{"$gt":1}}`, order: "_id DESC",
			path:      "/shop/_find",
			replies:   map[string]string{"/": `{"couchdb":"Welcome","version":"3.4.1"}`, "/shop/_find": `{"docs":[{"_id":"a","_rev":"1-x","n":2}]}`},
			want:      map[string]any{"selector": map[string]any{"n": map[string]any{"$gt": 1.0}}, "limit": 50.0, "skip": 100.0, "sort": []any{map[string]any{"_id": "desc"}}},
			firstCell: "a",
		},
		{
			engine: types.EngineMeilisearch, table: "movies", where: "year > 1980",
			path: "/indexes/movies/documents/fetch",
			replies: map[string]string{"/indexes": `{"results":[]}`, "/version": `{"pkgVersion":"1.10.0"}`, "/indexes/movies": `{"primaryKey":"uid"}`,
				"/indexes/movies/documents/fetch": `{"results":[{"title":"Dune","uid":9007199254740993}]}`},
			want:      map[string]any{"filter": "year > 1980", "limit": 50.0, "offset": 100.0},
			firstCell: "9007199254740993",
		},
		{
			engine: types.EngineQdrant, table: "docs", where: `{"must":[]}`,
			path:      "/collections/docs/points/query",
			replies:   map[string]string{"/": `{"version":"1.12.0"}`, "/collections": `{"result":{"collections":[]}}`, "/collections/docs/points/query": `{"result":{"points":[{"id":42,"score":0,"payload":{"a":1}}]}}`},
			want:      map[string]any{"filter": map[string]any{"must": []any{}}, "limit": 50.0, "offset": 100.0, "with_payload": true},
			firstCell: "42",
		},
	}
	for _, tc := range cases {
		t.Run(string(tc.engine), func(t *testing.T) {
			var sent map[string]any
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				reply, ok := tc.replies[r.URL.Path]
				if !ok {
					http.NotFound(w, r)
					return
				}
				if r.URL.Path == tc.path {
					_ = json.NewDecoder(r.Body).Decode(&sent)
				}
				_, _ = io.WriteString(w, reply)
			}))
			defer srv.Close()
			svc := newService(t)
			cfg := types.ConnectionConfig{ID: "c", Engine: tc.engine, URI: srv.URL, ReadOnly: true}
			if _, err := svc.Connect(t.Context(), cfg); err != nil {
				t.Fatal(err)
			}
			res, err := svc.FetchTableData(t.Context(), types.TableDataRequest{
				ConnectionID: "c", Database: "shop", Table: tc.table, WhereClause: tc.where, OrderBy: tc.order, Limit: 50, Offset: 100,
			})
			if err != nil {
				t.Fatal(err)
			}
			got, _ := json.Marshal(sent)
			want, _ := json.Marshal(tc.want)
			if string(got) != string(want) {
				t.Errorf("sent %s\nwant %s", got, want)
			}
			if res.Rows[0][0].Display != tc.firstCell {
				t.Errorf("first cell = %+v", res.Rows[0][0])
			}
			if res.Editable {
				t.Error("rows of a read-only driver are editable")
			}
		})
	}
}

func TestInfluxWritesAreGuarded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) }))
	defer srv.Close()
	svc := newService(t)
	if _, err := svc.Connect(t.Context(), types.ConnectionConfig{ID: "c", Engine: types.EngineInfluxDB, URI: srv.URL, ReadOnly: true}); err != nil {
		t.Fatal(err)
	}
	_, err := svc.ExecuteQuery(t.Context(), types.QueryRequest{ConnectionID: "c", SQL: `from(bucket: "a") |> range(start: -1h) |> to(bucket: "b")`})
	if !errors.Is(err, service.ErrGuardBlocked) {
		t.Errorf("err = %v", err)
	}
}

func newService(t *testing.T) *service.Service {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	reg := driver.NewRegistry()
	builtin.RegisterAll(reg)
	svc := service.New(reg, st, nil)
	t.Cleanup(func() {
		svc.Close()
		_ = st.Close()
	})
	return svc
}
