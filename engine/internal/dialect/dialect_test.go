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
