package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/types"
)

func (s *Service) recordAudit(
	cfg types.ConnectionConfig,
	action, database, summary string,
	affectedRows, durationMs int64,
	status, errText string,
) {
	if s.store == nil {
		return
	}
	trimmed := strings.TrimSpace(summary)
	if len(trimmed) > 1000 {
		trimmed = trimmed[:1000] + "…"
	}
	_ = s.store.RecordAudit(context.Background(), types.AuditEntry{
		ConnectionID:   cfg.ID,
		ConnectionName: cfg.Name,
		Environment:    cfg.Environment,
		Action:         action,
		Database:       database,
		Summary:        trimmed,
		AffectedRows:   affectedRows,
		DurationMs:     durationMs,
		Status:         status,
		Error:          errText,
		CreatedAt:      time.Now().UTC(),
	})
}

// MARK: - SQL Query Profiler & Multi-Run A/B Benchmark

// BenchmarkQuery executes a read-only SQL query (and optional comparison query) across N iterations
// and returns min/avg/p50/p95/max latency statistics.
func (s *Service) BenchmarkQuery(ctx context.Context, req types.BenchmarkRequest) (*types.BenchmarkResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	primarySQL := strings.TrimSpace(req.SQL)
	if primarySQL == "" {
		return nil, fmt.Errorf("primary SQL query is required")
	}
	if dialect.ClassifyRiskFor(ac.cfg.Engine, primarySQL) != dialect.RiskRead {
		return nil, fmt.Errorf("%w: query benchmark only allows read-only SELECT/EXPLAIN/SHOW statements", ErrGuardBlocked)
	}
	compareSQL := strings.TrimSpace(req.CompareSQL)
	if compareSQL != "" && dialect.ClassifyRiskFor(ac.cfg.Engine, compareSQL) != dialect.RiskRead {
		return nil, fmt.Errorf("%w: comparison query must also be a read-only statement", ErrGuardBlocked)
	}

	iters := req.Iterations
	if iters <= 0 {
		iters = 5
	}
	if iters > 100 {
		iters = 100
	}
	warmup := req.Warmup
	if warmup < 0 {
		warmup = 0
	}
	if warmup > 5 {
		warmup = 5
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 1000
	}

	runOne := func(sqlText string) (types.BenchmarkStats, error) {
		for w := 0; w < warmup; w++ {
			if ctx.Err() != nil {
				return types.BenchmarkStats{}, ctx.Err()
			}
			if _, err := ac.session.Query(ctx, req.Database, req.Schema, sqlText, limit); err != nil {
				return types.BenchmarkStats{}, fmt.Errorf("warmup run failed: %w", err)
			}
		}

		runs := make([]float64, 0, iters)
		var totalMs float64
		rowCount := 0
		for i := 0; i < iters; i++ {
			if ctx.Err() != nil {
				return types.BenchmarkStats{}, ctx.Err()
			}
			t0 := time.Now()
			res, err := ac.session.Query(ctx, req.Database, req.Schema, sqlText, limit)
			elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
			if err != nil {
				return types.BenchmarkStats{}, fmt.Errorf("iteration %d failed: %w", i+1, err)
			}
			rowCount = res.RowCount
			runs = append(runs, round2(elapsedMs))
			totalMs += elapsedMs
		}

		sorted := append([]float64(nil), runs...)
		sort.Float64s(sorted)
		return types.BenchmarkStats{
			SQL:        sqlText,
			Iterations: iters,
			RowCount:   rowCount,
			MinMs:      round2(sorted[0]),
			MaxMs:      round2(sorted[len(sorted)-1]),
			AvgMs:      round2(totalMs / float64(len(runs))),
			P50Ms:      round2(percentile(sorted, 0.50)),
			P95Ms:      round2(percentile(sorted, 0.95)),
			TotalMs:    round2(totalMs),
			RunsMs:     runs,
		}, nil
	}

	primaryStats, err := runOne(primarySQL)
	if err != nil {
		return nil, err
	}

	out := &types.BenchmarkResult{
		Primary: primaryStats,
	}

	if compareSQL != "" {
		compStats, err := runOne(compareSQL)
		if err != nil {
			return nil, err
		}
		out.Comparison = &compStats
		if primaryStats.AvgMs > 0 {
			pct := round2(((primaryStats.AvgMs - compStats.AvgMs) / primaryStats.AvgMs) * 100.0)
			out.SpeedupPercent = &pct
			switch {
			case pct > 2.0:
				out.Winner = "B"
			case pct < -2.0:
				out.Winner = "A"
			default:
				out.Winner = "tie"
			}
		}
	}

	return out, nil
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	idx := p * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return sorted[lo]
	}
	frac := idx - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// MARK: - Persistent Audit Log

func (s *Service) ListAuditLog(ctx context.Context, connectionID string, limit int) ([]types.AuditEntry, error) {
	return s.store.ListAudit(ctx, connectionID, limit)
}

// MARK: - Database Maintenance & Health Checks (VACUUM / ANALYZE / Integrity Check)

func (s *Service) RunMaintenance(ctx context.Context, req types.MaintenanceRequest) (*types.MaintenanceResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action == "" {
		action = "analyze"
	}
	if ac.cfg.ReadOnly && action != "integrity" {
		s.recordAudit(ac.cfg, "maintenance", req.Database, action, 0, 0, "blocked", "read-only connection")
		return nil, fmt.Errorf("%w: connection %q is read-only; %s is disabled", ErrGuardBlocked, ac.cfg.Name, action)
	}

	prof := dialect.For(ac.cfg.Engine)
	var sqlStmt string
	switch ac.cfg.Engine {
	case types.EngineSQLite:
		switch action {
		case "vacuum":
			sqlStmt = "VACUUM;"
		case "analyze":
			sqlStmt = "ANALYZE;"
		case "integrity":
			sqlStmt = "PRAGMA integrity_check;"
		default:
			return nil, fmt.Errorf("unsupported maintenance action %q", action)
		}
	case types.EnginePostgres:
		switch action {
		case "vacuum":
			if req.Table != "" {
				sqlStmt = "VACUUM ANALYZE " + prof.QualifyTable(req.Database, req.Schema, req.Table) + ";"
			} else {
				sqlStmt = "VACUUM ANALYZE;"
			}
		case "analyze":
			if req.Table != "" {
				sqlStmt = "ANALYZE " + prof.QualifyTable(req.Database, req.Schema, req.Table) + ";"
			} else {
				sqlStmt = "ANALYZE;"
			}
		case "integrity":
			sqlStmt = "SELECT current_database() AS database, pg_size_pretty(pg_database_size(current_database())) AS size, version() AS server;"
		default:
			return nil, fmt.Errorf("unsupported maintenance action %q", action)
		}
	case types.EngineMySQL:
		if req.Table == "" {
			if action == "integrity" {
				sqlStmt = "SHOW STATUS LIKE 'Innodb_buffer_pool_pages_misc';"
			} else {
				return nil, fmt.Errorf("MySQL %s requires a target table name", action)
			}
		} else {
			target := prof.QualifyTable(req.Database, req.Schema, req.Table)
			switch action {
			case "vacuum":
				sqlStmt = "OPTIMIZE TABLE " + target + ";"
			case "analyze":
				sqlStmt = "ANALYZE TABLE " + target + ";"
			case "integrity":
				sqlStmt = "CHECK TABLE " + target + ";"
			default:
				return nil, fmt.Errorf("unsupported maintenance action %q", action)
			}
		}
	case types.EngineClickHouse:
		if req.Table == "" {
			return nil, fmt.Errorf("ClickHouse %s requires a target table name", action)
		}
		target := prof.QualifyTable(req.Database, req.Schema, req.Table)
		sqlStmt = "OPTIMIZE TABLE " + target + ";"
	default:
		return nil, fmt.Errorf("maintenance action %q is not supported for engine %q", action, ac.cfg.Engine)
	}

	start := time.Now()
	res, err := ac.session.Query(ctx, req.Database, req.Schema, sqlStmt, 100)
	dur := time.Since(start).Milliseconds()
	if err != nil {
		s.recordAudit(ac.cfg, "maintenance", req.Database, sqlStmt, 0, dur, "error", err.Error())
		return nil, err
	}

	var lines []string
	for _, row := range res.Rows {
		parts := make([]string, len(row))
		for i, c := range row {
			parts[i] = c.Display
		}
		lines = append(lines, strings.Join(parts, " | "))
	}
	output := strings.Join(lines, "\n")
	if output == "" {
		output = "Completed successfully"
	}

	s.recordAudit(ac.cfg, "maintenance", req.Database, sqlStmt, res.AffectedRows, dur, "ok", "")
	return &types.MaintenanceResult{
		Action:      action,
		ExecutedSQL: sqlStmt,
		Output:      output,
		DurationMs:  dur,
	}, nil
}
