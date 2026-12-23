package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/tawon-app/tawon/engine/internal/dialect"
	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/manifest"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/tunnel"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// ErrGuardBlocked indicates a read-only or destructive-statement guard rejected execution.
var ErrGuardBlocked = errors.New("execution blocked by safety guard")

type activeConnection struct {
	cfg     types.ConnectionConfig
	session driver.Session
	tun     *tunnel.Tunnel
}

// Service coordinates drivers, active sessions, SSH tunnels, cancellation, and workspace storage.
type Service struct {
	registry *driver.Registry
	store    *store.Store
	logger   *slog.Logger

	mu          sync.RWMutex
	connections map[string]*activeConnection

	cancelMu sync.Mutex
	inFlight map[string]context.CancelFunc

	txMu sync.Mutex
	txs  map[string]*activeTx

	bgCtx    context.Context
	bgCancel context.CancelFunc
	bgWg     sync.WaitGroup
}

type activeTx struct {
	connectionID   string
	handle         driver.TxHandle
	statementCount int
}

// New constructs a Service with explicit dependencies.
func New(registry *driver.Registry, st *store.Store, logger *slog.Logger) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	svc := &Service{
		registry:    registry,
		store:       st,
		logger:      logger,
		connections: make(map[string]*activeConnection),
		inFlight:    make(map[string]context.CancelFunc),
		txs:         make(map[string]*activeTx),
		bgCtx:       bgCtx,
		bgCancel:    bgCancel,
	}
	svc.startBackupScheduler()
	return svc
}

// Close terminates all open sessions, transactions, background schedulers, and SSH tunnels.
func (s *Service) Close() {
	if s.bgCancel != nil {
		s.bgCancel()
	}
	s.bgWg.Wait()

	s.txMu.Lock()
	for id, tx := range s.txs {
		_ = tx.handle.Rollback()
		delete(s.txs, id)
	}
	s.txMu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	for id, ac := range s.connections {
		_ = ac.session.Close()
		if ac.tun != nil {
			_ = ac.tun.Close()
		}
		delete(s.connections, id)
	}
}

// ListEngines returns metadata and capabilities for all registered database engines.
func (s *Service) ListEngines() []manifest.EngineSpec {
	return manifest.All()
}

// ListConnections returns saved connection profiles from the local workspace store.
func (s *Service) ListConnections(ctx context.Context) ([]types.ConnectionConfig, error) {
	return s.store.ListConnections(ctx)
}

// SaveConnection persists a connection profile (with secrets redacted).
func (s *Service) SaveConnection(ctx context.Context, cfg types.ConnectionConfig) (types.ConnectionConfig, error) {
	if strings.TrimSpace(cfg.Name) == "" {
		return types.ConnectionConfig{}, fmt.Errorf("connection name is required")
	}
	if _, ok := manifest.Lookup(cfg.Engine); !ok {
		return types.ConnectionConfig{}, fmt.Errorf("unsupported engine %q", cfg.Engine)
	}
	return s.store.SaveConnection(ctx, cfg)
}

// DeleteConnection removes a saved connection and closes any active session for it.
func (s *Service) DeleteConnection(ctx context.Context, id string) error {
	_ = s.Disconnect(id)
	return s.store.DeleteConnection(ctx, id)
}

// TestConnection opens a transient session, pings it, and returns latency and version info.
func (s *Service) TestConnection(ctx context.Context, cfg types.ConnectionConfig) (*types.ConnectionTestResult, error) {
	start := time.Now()
	effectiveCfg, tun, err := s.prepareTransport(ctx, cfg)
	if err != nil {
		return &types.ConnectionTestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Message:   err.Error(),
		}, nil
	}
	if tun != nil {
		defer tun.Close()
	}

	drv, err := s.registry.Get(effectiveCfg.Engine)
	if err != nil {
		return &types.ConnectionTestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Message:   err.Error(),
		}, nil
	}

	sess, err := drv.Open(ctx, effectiveCfg)
	if err != nil {
		return &types.ConnectionTestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Message:   err.Error(),
		}, nil
	}
	defer sess.Close()

	ver, err := sess.Ping(ctx)
	if err != nil {
		return &types.ConnectionTestResult{
			OK:        false,
			LatencyMs: time.Since(start).Milliseconds(),
			Message:   err.Error(),
		}, nil
	}
	return &types.ConnectionTestResult{
		OK:            true,
		LatencyMs:     time.Since(start).Milliseconds(),
		ServerVersion: ver,
		Message:       "Connected successfully",
	}, nil
}

// Connect opens and registers a live session for cfg.ID (carrying transient secrets in memory only).
func (s *Service) Connect(ctx context.Context, cfg types.ConnectionConfig) (*types.ConnectionTestResult, error) {
	if cfg.ID == "" {
		return nil, fmt.Errorf("connection id is required")
	}
	start := time.Now()
	effectiveCfg, tun, err := s.prepareTransport(ctx, cfg)
	if err != nil {
		return nil, err
	}

	drv, err := s.registry.Get(effectiveCfg.Engine)
	if err != nil {
		if tun != nil {
			_ = tun.Close()
		}
		return nil, err
	}

	sess, err := drv.Open(ctx, effectiveCfg)
	if err != nil {
		if tun != nil {
			_ = tun.Close()
		}
		return nil, err
	}

	ver, err := sess.Ping(ctx)
	if err != nil {
		_ = sess.Close()
		if tun != nil {
			_ = tun.Close()
		}
		return nil, err
	}

	s.mu.Lock()
	if prev, ok := s.connections[cfg.ID]; ok {
		_ = prev.session.Close()
		if prev.tun != nil {
			_ = prev.tun.Close()
		}
	}
	s.connections[cfg.ID] = &activeConnection{
		cfg:     cfg,
		session: sess,
		tun:     tun,
	}
	s.mu.Unlock()

	return &types.ConnectionTestResult{
		OK:            true,
		LatencyMs:     time.Since(start).Milliseconds(),
		ServerVersion: ver,
		Message:       "Connected",
	}, nil
}

// Disconnect closes an active connection session.
func (s *Service) Disconnect(connectionID string) error {
	s.mu.Lock()
	ac, ok := s.connections[connectionID]
	if ok {
		delete(s.connections, connectionID)
	}
	s.mu.Unlock()
	if !ok {
		return nil
	}
	err := ac.session.Close()
	if ac.tun != nil {
		_ = ac.tun.Close()
	}
	return err
}

func (s *Service) getActive(connectionID string) (*activeConnection, error) {
	s.mu.RLock()
	ac, ok := s.connections[connectionID]
	s.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("connection %q is not connected", connectionID)
	}
	return ac, nil
}

func (s *Service) prepareTransport(ctx context.Context, cfg types.ConnectionConfig) (types.ConnectionConfig, *tunnel.Tunnel, error) {
	if cfg.SSH == nil || !cfg.SSH.Enabled {
		return cfg, nil, nil
	}
	spec, ok := manifest.Lookup(cfg.Engine)
	if !ok {
		return cfg, nil, fmt.Errorf("unsupported engine %q", cfg.Engine)
	}
	remoteHost := cfg.Host
	if remoteHost == "" {
		remoteHost = "127.0.0.1"
	}
	remotePort := cfg.Port
	if remotePort == 0 {
		remotePort = spec.DefaultPort
	}
	tun, err := tunnel.Open(ctx, *cfg.SSH, remoteHost, remotePort)
	if err != nil {
		return cfg, nil, err
	}
	localHost, localPort := tun.LocalHostPort()
	forwarded := cfg
	forwarded.Host = localHost
	forwarded.Port = localPort
	return forwarded, tun, nil
}

// ListDatabases lists databases/catalogs for an active connection.
func (s *Service) ListDatabases(ctx context.Context, connectionID string) ([]types.DatabaseInfo, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	return ac.session.ListDatabases(ctx)
}

// ListSchemas lists schemas inside a database.
func (s *Service) ListSchemas(ctx context.Context, connectionID, database string) ([]types.SchemaInfo, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	return ac.session.ListSchemas(ctx, database)
}

// ListTables lists tables/views/collections inside a database/schema.
func (s *Service) ListTables(ctx context.Context, connectionID, database, schema string) ([]types.TableInfo, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	return ac.session.ListTables(ctx, database, schema)
}

// GetTableStructure returns columns, indexes, foreign keys, and DDL for a table.
func (s *Service) GetTableStructure(ctx context.Context, connectionID, database, schema, table string) (*types.TableStructure, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	return ac.session.GetTableStructure(ctx, database, schema, table)
}

// GetCompletionCatalog collects schemas, tables, and columns for SQL autocomplete.
func (s *Service) GetCompletionCatalog(ctx context.Context, connectionID, database, schema string) (*types.CompletionCatalog, error) {
	ac, err := s.getActive(connectionID)
	if err != nil {
		return nil, err
	}
	cat := &types.CompletionCatalog{
		Schemas: []string{},
		Tables:  []types.TableInfo{},
		Columns: make(map[string][]string),
	}
	if schemas, err := ac.session.ListSchemas(ctx, database); err == nil {
		for _, sc := range schemas {
			cat.Schemas = append(cat.Schemas, sc.Name)
		}
	}
	tables, err := ac.session.ListTables(ctx, database, schema)
	if err != nil {
		return cat, nil
	}
	cat.Tables = tables
	// Cap deep column fetch to first 60 tables to keep autocomplete refresh snappy.
	maxCols := min(len(tables), 60)
	for i := 0; i < maxCols; i++ {
		tbl := tables[i]
		if structure, err := ac.session.GetTableStructure(ctx, database, tbl.Schema, tbl.Name); err == nil && structure != nil {
			cols := make([]string, 0, len(structure.Columns))
			for _, c := range structure.Columns {
				cols = append(cols, c.Name)
			}
			cat.Columns[tbl.Name] = cols
		}
	}
	return cat, nil
}

// ExecuteQuery runs a query with safety checks, cancellation tracking, and history persistence.
func (s *Service) ExecuteQuery(ctx context.Context, req types.QueryRequest) (*types.QueryResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}

	risk := dialect.ClassifyRiskFor(ac.cfg.Engine, req.SQL)
	if ac.cfg.ReadOnly && risk != dialect.RiskRead {
		s.recordAudit(ac.cfg, string(risk), req.Database, req.SQL, 0, 0, "blocked", "read-only connection")
		return nil, fmt.Errorf("%w: connection %q is read-only (statement classified as %s)", ErrGuardBlocked, ac.cfg.Name, risk)
	}
	if (ac.cfg.Environment == types.EnvProduction || ac.cfg.Environment == types.EnvStaging) && risk == dialect.RiskDestructive && !req.ConfirmDanger {
		s.recordAudit(ac.cfg, string(risk), req.Database, req.SQL, 0, 0, "blocked", "destructive statement requires confirmation")
		return nil, fmt.Errorf("%w: destructive statement (or UPDATE/DELETE without WHERE) on %s connection %q requires confirmation", ErrGuardBlocked, ac.cfg.Environment, ac.cfg.Name)
	}

	qCtx, cancel := context.WithCancel(ctx)
	if req.RequestID != "" {
		s.cancelMu.Lock()
		s.inFlight[req.RequestID] = cancel
		s.cancelMu.Unlock()
		defer func() {
			s.cancelMu.Lock()
			delete(s.inFlight, req.RequestID)
			s.cancelMu.Unlock()
			cancel()
		}()
	} else {
		defer cancel()
	}

	start := time.Now()
	var (
		res  *types.QueryResult
		qErr error
	)
	if req.TabID != "" {
		s.txMu.Lock()
		tx := s.txs[req.TabID]
		s.txMu.Unlock()
		if tx != nil && tx.connectionID == req.ConnectionID {
			res, qErr = tx.handle.Query(qCtx, req.SQL, req.Limit)
			if qErr == nil {
				s.txMu.Lock()
				if cur, ok := s.txs[req.TabID]; ok {
					cur.statementCount++
				}
				s.txMu.Unlock()
			}
		} else {
			res, qErr = ac.session.Query(qCtx, req.Database, req.Schema, req.SQL, req.Limit)
		}
	} else {
		res, qErr = ac.session.Query(qCtx, req.Database, req.Schema, req.SQL, req.Limit)
	}
	dur := time.Since(start).Milliseconds()

	entry := types.HistoryEntry{
		ConnectionID: req.ConnectionID,
		Database:     req.Database,
		SQL:          req.SQL,
		DurationMs:   dur,
		ExecutedAt:   time.Now().UTC(),
	}
	if qErr != nil {
		entry.Error = qErr.Error()
		_ = s.store.RecordHistory(context.Background(), entry)
		if risk != dialect.RiskRead {
			s.recordAudit(ac.cfg, string(risk), req.Database, req.SQL, 0, dur, "error", qErr.Error())
		}
		return nil, qErr
	}

	res.DurationMs = dur
	res.ExecutedSQL = req.SQL
	res.StatementRisk = string(risk)
	entry.RowCount = res.RowCount
	if risk != dialect.RiskRead {
		s.recordAudit(ac.cfg, string(risk), req.Database, req.SQL, res.AffectedRows, dur, "ok", "")
	}
	_ = s.store.RecordHistory(context.Background(), entry)
	return res, nil
}

// CancelQuery cancels an active in-flight query by RequestID.
func (s *Service) CancelQuery(requestID string) bool {
	s.cancelMu.Lock()
	cancel, ok := s.inFlight[requestID]
	s.cancelMu.Unlock()
	if ok {
		cancel()
		return true
	}
	return false
}

// FetchTableData fetches paginated rows from a table and attaches primary-key EditTarget metadata.
func (s *Service) FetchTableData(ctx context.Context, req types.TableDataRequest) (*types.QueryResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}

	spec, _ := manifest.Lookup(ac.cfg.Engine)
	var queryText string
	switch ac.cfg.Engine {
	case types.EngineRedis:
		pattern := strings.TrimSpace(req.WhereClause)
		if pattern == "" {
			pattern = "*"
		}
		queryText = fmt.Sprintf("SCAN 0 MATCH %s COUNT %d", pattern, max(req.Limit, 200))
	case types.EngineMongoDB:
		filter := strings.TrimSpace(req.WhereClause)
		if filter == "" {
			filter = "{}"
		}
		queryText = fmt.Sprintf(`{"collection":%q,"action":"find","filter":%s,"limit":%d,"skip":%d}`, req.Table, filter, max(req.Limit, 200), max(req.Offset, 0))
	default:
		if native, ok := ac.session.(driver.TableQuerySession); ok {
			if queryText, err = native.BuildTableQuery(req); err != nil {
				return nil, err
			}
			break
		}
		prof := dialect.For(ac.cfg.Engine)
		queryText = prof.BuildSelectTable(req.Database, req.Schema, req.Table, req.WhereClause, req.OrderBy, req.Limit, req.Offset)
	}

	res, err := s.ExecuteQuery(ctx, types.QueryRequest{
		RequestID:    req.RequestID,
		ConnectionID: req.ConnectionID,
		Database:     req.Database,
		Schema:       req.Schema,
		SQL:          queryText,
		Limit:        req.Limit,
		Offset:       req.Offset,
	})
	if err != nil {
		return nil, err
	}

	if spec.Capabilities.InlineEdit && spec.Capabilities.SQL && !ac.cfg.ReadOnly {
		if structure, err := ac.session.GetTableStructure(ctx, req.Database, req.Schema, req.Table); err == nil && structure != nil {
			pkCols := make([]string, 0)
			pkSet := make(map[string]bool)
			for _, col := range structure.Columns {
				if col.PrimaryKey {
					pkCols = append(pkCols, col.Name)
					pkSet[col.Name] = true
				}
			}
			found := 0
			for i := range res.Columns {
				if pkSet[res.Columns[i].Name] {
					res.Columns[i].PrimaryKey = true
					found++
				}
				res.Columns[i].Table = req.Table
				res.Columns[i].Schema = req.Schema
			}
			// CockroachDB hides generated keys from SELECT *, and rows without their key cannot be edited.
			if len(pkCols) > 0 && found == len(pkCols) {
				res.Editable = true
				res.EditTarget = &types.EditTarget{
					Database:          req.Database,
					Schema:            req.Schema,
					Table:             req.Table,
					PrimaryKeyColumns: pkCols,
				}
			}
		}
	}
	return res, nil
}

// ApplyMutations previews (DryRun) or applies staged inline grid edits atomically.
func (s *Service) ApplyMutations(ctx context.Context, req types.MutationBatchRequest) (*types.MutationBatchResult, error) {
	ac, err := s.getActive(req.ConnectionID)
	if err != nil {
		return nil, err
	}
	if ac.cfg.ReadOnly && !req.DryRun {
		return nil, fmt.Errorf("%w: connection %q is read-only", ErrGuardBlocked, ac.cfg.Name)
	}

	prof := dialect.For(ac.cfg.Engine)
	stmts := make([]string, 0, len(req.Mutations))
	for _, m := range req.Mutations {
		sqlText, err := prof.BuildMutationSQL(req.Database, req.Schema, req.Table, m)
		if err != nil {
			return nil, err
		}
		stmts = append(stmts, sqlText)
	}

	if req.DryRun {
		return &types.MutationBatchResult{
			Statements: stmts,
		}, nil
	}

	start := time.Now()
	affected, err := ac.session.ExecBatch(ctx, req.Database, req.Schema, stmts)
	if err != nil {
		return nil, err
	}
	return &types.MutationBatchResult{
		Statements:   stmts,
		AppliedCount: len(stmts),
		AffectedRows: affected,
		DurationMs:   time.Since(start).Milliseconds(),
	}, nil
}

// SplitStatements exposes the lexer-aware SQL statement splitter.
func (s *Service) SplitStatements(script string) []dialect.StatementSpan {
	return dialect.SplitStatements(script)
}

// ListHistory returns recent query execution history.
func (s *Service) ListHistory(ctx context.Context, connectionID string, limit int) ([]types.HistoryEntry, error) {
	return s.store.ListHistory(ctx, connectionID, limit)
}

// SaveQuery saves a named SQL snippet.
func (s *Service) SaveQuery(ctx context.Context, q types.SavedQuery) (types.SavedQuery, error) {
	return s.store.SaveQuery(ctx, q)
}

// ListSavedQueries returns saved SQL snippets.
func (s *Service) ListSavedQueries(ctx context.Context) ([]types.SavedQuery, error) {
	return s.store.ListSavedQueries(ctx)
}
