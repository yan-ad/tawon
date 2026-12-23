package dialect

import (
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestSplitStatements(t *testing.T) {
	script := `
-- header comment
SELECT 'a;b' AS semi, 1;
CREATE FUNCTION foo() RETURNS void AS $$
BEGIN
  PERFORM 1;
  PERFORM 2;
END;
$$ LANGUAGE plpgsql;
/* trailing comment */
SELECT 42
`
	spans := SplitStatements(script)
	if len(spans) != 3 {
		t.Fatalf("expected 3 statements, got %d: %#v", len(spans), spans)
	}
	if spans[0].SQL != "-- header comment\nSELECT 'a;b' AS semi, 1" {
		t.Errorf("unexpected first statement: %q", spans[0].SQL)
	}
	if spans[2].SQL != "/* trailing comment */\nSELECT 42" {
		t.Errorf("unexpected third statement: %q", spans[2].SQL)
	}
}

func TestClassifyRisk(t *testing.T) {
	cases := []struct {
		sql  string
		want RiskLevel
	}{
		{"SELECT * FROM users", RiskRead},
		{"-- note\nEXPLAIN SELECT 1", RiskRead},
		{"INSERT INTO users (name) VALUES ('a')", RiskWrite},
		{"UPDATE users SET active = 0 WHERE id = 1", RiskWrite},
		{"UPDATE users SET active = 0", RiskDestructive},
		{"DELETE FROM users", RiskDestructive},
		{"DELETE FROM users WHERE id = 10", RiskWrite},
		{"DROP TABLE users", RiskDestructive},
		{"ALTER TABLE users ADD COLUMN bio TEXT", RiskDDL},
	}
	for _, tc := range cases {
		if got := ClassifyRisk(tc.sql); got != tc.want {
			t.Errorf("ClassifyRisk(%q) = %q, want %q", tc.sql, got, tc.want)
		}
	}
}

func TestBuildMutationSQL(t *testing.T) {
	p := For(types.EnginePostgres)
	sql, err := p.BuildMutationSQL("", "public", "users", types.RowMutation{
		Kind:       types.MutationUpdate,
		PrimaryKey: map[string]any{"id": 42},
		Values:     map[string]any{"name": "O'Reilly", "bio": nil},
	})
	if err != nil {
		t.Fatalf("BuildMutationSQL error: %v", err)
	}
	want := `UPDATE "public"."users" SET "bio" = NULL, "name" = 'O''Reilly' WHERE "id" = 42;`
	if sql != want {
		t.Errorf("got %q, want %q", sql, want)
	}
}

func TestCompatibleEnginesFollowTheirFamily(t *testing.T) {
	cases := []struct {
		engine        types.EngineKind
		page, explain string
	}{
		{types.EngineCockroachDB, `SELECT * FROM "s"."t" LIMIT 10 OFFSET 20`, "EXPLAIN SELECT 1"},
		{types.EngineRedshift, `SELECT * FROM "s"."t" LIMIT 10 OFFSET 20`, "EXPLAIN SELECT 1"},
		{types.EngineTiDB, "SELECT * FROM `d`.`t` LIMIT 10 OFFSET 20", "EXPLAIN SELECT 1"},
		{types.EngineStarRocks, "SELECT * FROM `d`.`t` LIMIT 10 OFFSET 20", "EXPLAIN SELECT 1"},
		{types.EngineTrino, `SELECT * FROM "s"."t" OFFSET 20 LIMIT 10`, "EXPLAIN SELECT 1"},
		{types.EngineQuestDB, `SELECT * FROM "t" LIMIT 20, 30`, "EXPLAIN SELECT 1"},
		{types.EngineLibSQL, `SELECT * FROM "t" LIMIT 10 OFFSET 20`, "EXPLAIN QUERY PLAN SELECT 1"},
		{types.EngineD1, `SELECT * FROM "t" LIMIT 10 OFFSET 20`, "EXPLAIN QUERY PLAN SELECT 1"},
	}
	for _, tc := range cases {
		p := For(tc.engine)
		if got := p.BuildSelectTable("d", "s", "t", "", "", 10, 20); got != tc.page {
			t.Errorf("%s page = %s, want %s", tc.engine, got, tc.page)
		}
		if got := p.BuildExplainSQL("SELECT 1;"); got != tc.explain {
			t.Errorf("%s explain = %s, want %s", tc.engine, got, tc.explain)
		}
	}
}

func TestClassifyRiskForFlux(t *testing.T) {
	for text, want := range map[string]RiskLevel{
		`from(bucket: "a") |> range(start: -1h)`:         RiskRead,
		`from(bucket: "a") |> to(bucket: "b")`:           RiskWrite,
		`import "http" http.post(url: "https://x.test")`: RiskWrite,
	} {
		if got := ClassifyRiskFor(types.EngineInfluxDB, text); got != want {
			t.Errorf("%s = %s, want %s", text, got, want)
		}
	}
}
