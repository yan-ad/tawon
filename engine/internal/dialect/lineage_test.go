package dialect

import (
	"testing"
)

func TestAnalyzeLineageJoinAndAggregate(t *testing.T) {
	sqlText := `
SELECT
  c.id AS customer_id,
  c.email,
  SUM(o.total_cents) AS lifetime_value
FROM customers c
JOIN orders o ON o.customer_id = c.id
GROUP BY c.id, c.email;
`
	g := AnalyzeLineage(sqlText)
	if len(g.Nodes) != 3 {
		t.Fatalf("expected 3 nodes (customers, orders, output), got %d: %+v", len(g.Nodes), g.Nodes)
	}
	if len(g.Edges) != 3 {
		t.Fatalf("expected 3 edges, got %d: %+v", len(g.Edges), g.Edges)
	}

	foundAgg := false
	foundAlias := false
	for _, e := range g.Edges {
		if e.SourceNode == "table:orders" && e.SourceColumn == "total_cents" && e.TargetColumn == "lifetime_value" && e.Transform == "aggregate" {
			foundAgg = true
		}
		if e.SourceNode == "table:customers" && e.SourceColumn == "id" && e.TargetColumn == "customer_id" && e.Transform == "alias" {
			foundAlias = true
		}
	}
	if !foundAgg || !foundAlias {
		t.Fatalf("missing expected edges (agg=%v alias=%v): %+v", foundAgg, foundAlias, g.Edges)
	}
}

func TestAnalyzeLineageCTEAndCreateView(t *testing.T) {
	sqlText := `
CREATE OR REPLACE VIEW monthly_revenue AS
WITH paid_orders AS (
  SELECT customer_id, amount
  FROM orders
  WHERE status = 'paid'
)
SELECT
  p.customer_id,
  SUM(p.amount) AS total_amount
FROM paid_orders p
GROUP BY p.customer_id;
`
	g := AnalyzeLineage(sqlText)
	if g.TargetObject != "monthly_revenue" {
		t.Fatalf("expected TargetObject monthly_revenue, got %q", g.TargetObject)
	}
	hasCTE := false
	hasTarget := false
	for _, n := range g.Nodes {
		if n.Kind == "cte" && n.Label == "paid_orders" {
			hasCTE = true
		}
		if n.Kind == "target" && n.Label == "monthly_revenue" {
			hasTarget = true
		}
	}
	if !hasCTE || !hasTarget {
		t.Fatalf("expected CTE + target nodes, got %+v", g.Nodes)
	}
	if len(g.Edges) < 4 {
		t.Fatalf("expected >= 4 lineage edges across CTE hop, got %d: %+v", len(g.Edges), g.Edges)
	}
}
