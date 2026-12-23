package service_test

import (
	"context"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestAnalyzeLineageService(t *testing.T) {
	svc, _, _ := setupBatch5Service(t, false)
	g := svc.AnalyzeLineage(`
		SELECT m.id, m.email AS user_email, COUNT(o.id) AS order_count
		FROM members m
		LEFT JOIN orders o ON o.member_id = m.id
		GROUP BY m.id, m.email
	`)
	if len(g.Nodes) != 3 {
		t.Fatalf("expected 3 lineage nodes, got %d", len(g.Nodes))
	}
	if len(g.Edges) != 3 {
		t.Fatalf("expected 3 lineage edges, got %d", len(g.Edges))
	}
}

func TestPinnedItemsRoundTrip(t *testing.T) {
	svc, cfg, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	pinned, err := svc.PinItem(ctx, types.PinnedItem{
		ConnectionID: cfg.ID,
		Database:     "main",
		Name:         "members",
		Kind:         "table",
	})
	if err != nil {
		t.Fatalf("PinItem: %v", err)
	}

	list, err := svc.ListPinnedItems(ctx)
	if err != nil {
		t.Fatalf("ListPinnedItems: %v", err)
	}
	if len(list) != 1 || list[0].Name != "members" {
		t.Fatalf("unexpected pinned list: %+v", list)
	}

	if err := svc.UnpinItem(ctx, pinned.ID); err != nil {
		t.Fatalf("UnpinItem: %v", err)
	}
	listAfter, err := svc.ListPinnedItems(ctx)
	if err != nil {
		t.Fatalf("ListPinnedItems after unpin: %v", err)
	}
	if len(listAfter) != 0 {
		t.Fatalf("expected empty pinned list after unpin, got %d", len(listAfter))
	}
}

func TestNamespaceDDLGuardOnSQLite(t *testing.T) {
	svc, cfg, _ := setupBatch5Service(t, false)
	ctx := context.Background()

	if _, err := svc.ExecuteNamespaceDDL(ctx, types.NamespaceDDLRequest{
		ConnectionID: cfg.ID,
		Action:       "create_database",
		Name:         "analytics",
	}); err == nil {
		t.Fatalf("expected clean error for CREATE DATABASE on SQLite")
	}
}
