package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// MARK: - SQL Column & Field Lineage Analyzer

// AnalyzeLineage extracts source tables, CTEs, target/output columns, and column-level edges from SQL.
func (s *Service) AnalyzeLineage(sqlText string) *types.LineageGraph {
	return dialect.AnalyzeLineage(sqlText)
}

// MARK: - Pinned Sidebar Objects

func (s *Service) ListPinnedItems(ctx context.Context) ([]types.PinnedItem, error) {
	if s.store == nil {
		return []types.PinnedItem{}, nil
	}
	return s.store.ListPinnedItems(ctx)
}

func (s *Service) PinItem(ctx context.Context, item types.PinnedItem) (types.PinnedItem, error) {
	if s.store == nil {
		return item, nil
	}
	if strings.TrimSpace(item.ConnectionID) == "" || strings.TrimSpace(item.Name) == "" {
		return item, fmt.Errorf("connectionId and name are required to pin an object")
	}
	return s.store.SavePinnedItem(ctx, item)
}

func (s *Service) UnpinItem(ctx context.Context, id string) error {
	if s.store == nil {
		return nil
	}
	return s.store.DeletePinnedItem(ctx, id)
}

// MARK: - Database & Schema Lifecycle (CREATE / DROP DATABASE & SCHEMA)

func (s *Service) ExecuteNamespaceDDL(ctx context.Context, req types.NamespaceDDLRequest) (string, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return "", err
	}
	if ac.cfg.ReadOnly {
		return "", fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", fmt.Errorf("name is required")
	}
	prof := dialect.For(ac.cfg.Engine)
	quoted := prof.QuoteIdent(name)

	var ddl string
	switch req.Action {
	case "create_database":
		if ac.cfg.Engine.Family() == types.EngineSQLite {
			return "", fmt.Errorf("SQLite databases are individual files; create a new SQLite connection instead")
		}
		ddl = fmt.Sprintf("CREATE DATABASE %s;", quoted)
	case "drop_database":
		if ac.cfg.Engine.Family() == types.EngineSQLite {
			return "", fmt.Errorf("SQLite does not support DROP DATABASE")
		}
		ddl = fmt.Sprintf("DROP DATABASE %s;", quoted)
	case "create_schema":
		if ac.cfg.Engine.Family() == types.EngineSQLite {
			return "", fmt.Errorf("SQLite does not support CREATE SCHEMA")
		}
		ddl = fmt.Sprintf("CREATE SCHEMA %s;", quoted)
	case "drop_schema":
		if ac.cfg.Engine.Family() == types.EngineSQLite {
			return "", fmt.Errorf("SQLite does not support DROP SCHEMA")
		}
		if ac.cfg.Engine.Family() == types.EnginePostgres {
			ddl = fmt.Sprintf("DROP SCHEMA %s CASCADE;", quoted)
		} else {
			ddl = fmt.Sprintf("DROP SCHEMA %s;", quoted)
		}
	default:
		return "", fmt.Errorf("unsupported namespace action %q", req.Action)
	}

	start := time.Now()
	if _, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, []string{ddl}); err != nil {
		s.recordAudit(ac.cfg, "ddl", req.Database, ddl, 0, time.Since(start).Milliseconds(), "error", err.Error())
		return ddl, fmt.Errorf("execute %s: %w", req.Action, err)
	}
	s.recordAudit(ac.cfg, "ddl", req.Database, ddl, 0, time.Since(start).Milliseconds(), "ok", "")
	return ddl, nil
}
