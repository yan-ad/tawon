package rpc

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"sync"

	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Request is a JSON-RPC 2.0 request envelope.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	Token   string          `json:"token,omitempty"`
}

// Response is a JSON-RPC 2.0 response envelope.
type Response struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}

// RPCError follows JSON-RPC 2.0 error object conventions.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	CodeParseError     = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeEngineError    = -32000
	CodeUnauthorized   = -32001
	CodeGuardBlocked   = -32002
)

// Server serves JSON-RPC 2.0 requests over Unix Domain Socket or stdio.
type Server struct {
	svc    *service.Service
	token  string
	logger *slog.Logger
}

// NewServer constructs an RPC Server bound to svc.
func NewServer(svc *service.Service, token string, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		svc:    svc,
		token:  token,
		logger: logger,
	}
}

// ServeUnix listens on a private Unix Domain Socket until ctx is canceled.
func (s *Server) ServeUnix(ctx context.Context, socketPath string) error {
	_ = os.Remove(socketPath)
	ln, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("listen unix %q: %w", socketPath, err)
	}
	if err := os.Chmod(socketPath, 0o600); err != nil {
		_ = ln.Close()
		return fmt.Errorf("chmod unix socket %q: %w", socketPath, err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(socketPath)
	}()

	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()

	s.logger.Info("tawon-engine listening", "socket", socketPath)

	var wg sync.WaitGroup
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			s.logger.Warn("accept failed", "err", err)
			continue
		}
		wg.Add(1)
		go func(c net.Conn) {
			defer wg.Done()
			defer c.Close()
			s.serveStream(ctx, c, c)
		}(conn)
	}
	wg.Wait()
	return nil
}

// ServeStdio serves NDJSON JSON-RPC 2.0 over stdin/stdout (for CLI/MCP integration).
func (s *Server) ServeStdio(ctx context.Context, r io.Reader, w io.Writer) {
	s.serveStream(ctx, r, w)
}

func (s *Server) serveStream(ctx context.Context, r io.Reader, w io.Writer) {
	scanner := bufio.NewScanner(r)
	// Allow large query results / SQL payloads (up to 32 MB per frame).
	scanner.Buffer(make([]byte, 64*1024), 32*1024*1024)

	var writeMu sync.Mutex
	send := func(resp Response) {
		raw, err := json.Marshal(resp)
		if err != nil {
			return
		}
		raw = append(raw, '\n')
		writeMu.Lock()
		_, _ = w.Write(raw)
		writeMu.Unlock()
	}

	var wg sync.WaitGroup
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var req Request
		if err := json.Unmarshal(line, &req); err != nil {
			send(Response{
				JSONRPC: "2.0",
				Error:   &RPCError{Code: CodeParseError, Message: "invalid JSON request"},
			})
			continue
		}
		if s.token != "" && subtle.ConstantTimeCompare([]byte(req.Token), []byte(s.token)) != 1 {
			send(Response{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &RPCError{Code: CodeUnauthorized, Message: "invalid session token"},
			})
			continue
		}

		wg.Add(1)
		go func(rq Request) {
			defer wg.Done()
			resp := s.dispatch(ctx, rq)
			if rq.ID != nil {
				send(resp)
			}
		}(req)
	}
	wg.Wait()
}

func (s *Server) dispatch(ctx context.Context, req Request) Response {
	ok := func(result any) Response {
		return Response{JSONRPC: "2.0", ID: req.ID, Result: result}
	}
	fail := func(code int, err error) Response {
		return Response{JSONRPC: "2.0", ID: req.ID, Error: &RPCError{Code: code, Message: err.Error()}}
	}
	mapErr := func(err error) Response {
		if errors.Is(err, service.ErrGuardBlocked) {
			return fail(CodeGuardBlocked, err)
		}
		return fail(CodeEngineError, err)
	}

	switch req.Method {
	case "engine.ping":
		return ok(map[string]any{"status": "ok", "version": "0.1.0"})

	case "engine.list":
		return ok(s.svc.ListEngines())

	case "connection.list":
		list, err := s.svc.ListConnections(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(list)

	case "connection.save":
		var cfg types.ConnectionConfig
		if err := json.Unmarshal(req.Params, &cfg); err != nil {
			return fail(CodeInvalidParams, err)
		}
		saved, err := s.svc.SaveConnection(ctx, cfg)
		if err != nil {
			return mapErr(err)
		}
		return ok(saved)

	case "connection.delete":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.DeleteConnection(ctx, p.ID); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"deleted": true})

	case "connection.test":
		var cfg types.ConnectionConfig
		if err := json.Unmarshal(req.Params, &cfg); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.TestConnection(ctx, cfg)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "connection.connect":
		var cfg types.ConnectionConfig
		if err := json.Unmarshal(req.Params, &cfg); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.Connect(ctx, cfg)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "connection.disconnect":
		var p struct {
			ConnectionID string `json:"connectionId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.Disconnect(p.ConnectionID); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"disconnected": true})

	case "schema.databases":
		var p struct {
			ConnectionID string `json:"connectionId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListDatabases(ctx, p.ConnectionID)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.schemas":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListSchemas(ctx, p.ConnectionID, p.Database)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.tables":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListTables(ctx, p.ConnectionID, p.Database, p.Schema)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.tableStructure":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
			Table        string `json:"table"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GetTableStructure(ctx, p.ConnectionID, p.Database, p.Schema, p.Table)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.completionCatalog":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GetCompletionCatalog(ctx, p.ConnectionID, p.Database, p.Schema)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.execute":
		var qReq types.QueryRequest
		if err := json.Unmarshal(req.Params, &qReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ExecuteQuery(ctx, qReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.cancel":
		var p struct {
			RequestID string `json:"requestId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		return ok(map[string]bool{"canceled": s.svc.CancelQuery(p.RequestID)})

	case "query.split":
		var p struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		return ok(s.svc.SplitStatements(p.SQL))

	case "table.data":
		var tReq types.TableDataRequest
		if err := json.Unmarshal(req.Params, &tReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.FetchTableData(ctx, tReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "table.applyMutations":
		var mReq types.MutationBatchRequest
		if err := json.Unmarshal(req.Params, &mReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ApplyMutations(ctx, mReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "history.list":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Limit        int    `json:"limit"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListHistory(ctx, p.ConnectionID, p.Limit)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "savedQuery.save":
		var q types.SavedQuery
		if err := json.Unmarshal(req.Params, &q); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.SaveQuery(ctx, q)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "savedQuery.list":
		res, err := s.svc.ListSavedQueries(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "tx.begin":
		var p struct {
			TabID        string `json:"tabId"`
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.BeginTransaction(ctx, p.TabID, p.ConnectionID, p.Database, p.Schema)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "tx.commit":
		var p struct {
			TabID string `json:"tabId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.CommitTransaction(p.TabID)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "tx.rollback":
		var p struct {
			TabID string `json:"tabId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RollbackTransaction(p.TabID)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.executeScript":
		var qReq types.QueryRequest
		if err := json.Unmarshal(req.Params, &qReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ExecuteScript(ctx, qReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.explain":
		var qReq types.QueryRequest
		if err := json.Unmarshal(req.Params, &qReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ExplainQuery(ctx, qReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.erDiagram":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.BuildERDiagram(ctx, p.ConnectionID, p.Database, p.Schema)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.diff":
		var dReq types.SchemaDiffRequest
		if err := json.Unmarshal(req.Params, &dReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.DiffSchemas(ctx, dReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.search":
		var p struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.SearchObjects(ctx, p.Query, p.Limit)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "connection.export":
		payload, err := s.svc.ExportConnectionsJSON(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(map[string]string{"json": payload})

	case "connection.import":
		var p struct {
			JSON string `json:"json"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		n, err := s.svc.ImportConnectionsJSON(ctx, p.JSON)
		if err != nil {
			return mapErr(err)
		}
		return ok(map[string]int{"imported": n})

	case "schema.objects":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListObjects(ctx, p.ConnectionID, p.Database, p.Schema)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.applyTableDesign":
		var dReq types.TableDesignRequest
		if err := json.Unmarshal(req.Params, &dReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ApplyTableDesign(ctx, dReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "data.importCSV":
		var cReq types.CSVImportRequest
		if err := json.Unmarshal(req.Params, &cReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ImportCSV(ctx, cReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "data.transferTable":
		var tReq types.DataTransferRequest
		if err := json.Unmarshal(req.Params, &tReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.TransferTableData(ctx, tReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "data.compare":
		var cmpReq types.DataCompareRequest
		if err := json.Unmarshal(req.Params, &cmpReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.CompareTableData(ctx, cmpReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.executeSQLFile":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
			FilePath     string `json:"filePath"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ExecuteSQLFile(ctx, p.ConnectionID, p.Database, p.Schema, p.FilePath)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "redis.scanKeys":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Pattern      string `json:"pattern"`
			Limit        int    `json:"limit"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RedisScanKeys(ctx, p.ConnectionID, p.Pattern, p.Limit)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "redis.getKey":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Key          string `json:"key"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RedisGetKey(ctx, p.ConnectionID, p.Key)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "redis.setKey":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Key          string `json:"key"`
			Value        string `json:"value"`
			TTLSeconds   int64  `json:"ttlSeconds"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.RedisSetKey(ctx, p.ConnectionID, p.Key, p.Value, p.TTLSeconds); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"ok": true})

	case "redis.setTTL":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Key          string `json:"key"`
			TTLSeconds   int64  `json:"ttlSeconds"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.RedisSetTTL(ctx, p.ConnectionID, p.Key, p.TTLSeconds); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"ok": true})

	case "redis.deleteKey":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Key          string `json:"key"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.RedisDeleteKey(ctx, p.ConnectionID, p.Key); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"deleted": true})

	case "backup.dumpDatabase":
		var dReq types.DumpDatabaseRequest
		if err := json.Unmarshal(req.Params, &dReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.DumpDatabase(ctx, dReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "admin.monitor":
		var p struct {
			ConnectionID string `json:"connectionId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GetMonitorSnapshot(ctx, p.ConnectionID)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "admin.killProcess":
		var p struct {
			ConnectionID string `json:"connectionId"`
			ProcessID    string `json:"processId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.KillProcess(ctx, p.ConnectionID, p.ProcessID); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"killed": true})

	case "mongo.findDocs":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Collection   string `json:"collection"`
			FilterJSON   string `json:"filterJson"`
			SortJSON     string `json:"sortJson"`
			Limit        int64  `json:"limit"`
			Skip         int64  `json:"skip"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.MongoFindDocs(ctx, p.ConnectionID, p.Database, p.Collection, p.FilterJSON, p.SortJSON, p.Limit, p.Skip)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "mongo.insertDoc":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Collection   string `json:"collection"`
			DocJSON      string `json:"docJson"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		id, err := s.svc.MongoInsertDoc(ctx, p.ConnectionID, p.Database, p.Collection, p.DocJSON)
		if err != nil {
			return mapErr(err)
		}
		return ok(map[string]string{"id": id})

	case "mongo.updateDoc":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Collection   string `json:"collection"`
			ID           string `json:"id"`
			DocJSON      string `json:"docJson"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.MongoUpdateDoc(ctx, p.ConnectionID, p.Database, p.Collection, p.ID, p.DocJSON); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"updated": true})

	case "mongo.deleteDoc":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Collection   string `json:"collection"`
			ID           string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.MongoDeleteDoc(ctx, p.ConnectionID, p.Database, p.Collection, p.ID); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"deleted": true})

	case "file.inspectLocal":
		var p types.FilePreviewRequest
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.InspectLocalFile(ctx, p.FilePath)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "workspace.saveTabs":
		var p struct {
			Tabs []types.SavedTabState `json:"tabs"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.SaveWorkspaceTabs(ctx, p.Tabs); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"saved": true})

	case "workspace.loadTabs":
		res, err := s.svc.LoadWorkspaceTabs(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "data.generateMock":
		var mReq types.MockDataRequest
		if err := json.Unmarshal(req.Params, &mReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GenerateMockData(ctx, mReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.buildVisualSQL":
		var spec types.VisualQuerySpec
		if err := json.Unmarshal(req.Params, &spec); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.BuildVisualSQL(ctx, spec)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.extractParams":
		var p struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		return ok(s.svc.ExtractQueryParams(p.SQL))

	case "query.substituteParams":
		var p types.SubstituteParamsRequest
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.SubstituteQueryParams(p)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "data.exportQuery":
		var eReq types.ExportQueryRequest
		if err := json.Unmarshal(req.Params, &eReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ExportQuery(ctx, eReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.tableStats":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
			Table        string `json:"table"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GetTableStats(ctx, p.ConnectionID, p.Database, p.Schema, p.Table)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.truncateTable":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
			Table        string `json:"table"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.TruncateTable(ctx, p.ConnectionID, p.Database, p.Schema, p.Table); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"truncated": true})

	case "schema.dropTable":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
			Table        string `json:"table"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.DropTable(ctx, p.ConnectionID, p.Database, p.Schema, p.Table); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"dropped": true})

	case "query.benchmark":
		var bReq types.BenchmarkRequest
		if err := json.Unmarshal(req.Params, &bReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.BenchmarkQuery(ctx, bReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "audit.list":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Limit        int    `json:"limit"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListAuditLog(ctx, p.ConnectionID, p.Limit)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "admin.maintenance":
		var mReq types.MaintenanceRequest
		if err := json.Unmarshal(req.Params, &mReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RunMaintenance(ctx, mReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "connection.parseURI":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ParseConnectionURI(p.URI)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "query.format":
		var p struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		return ok(map[string]string{"sql": s.svc.FormatSQL(p.SQL)})

	case "query.lint":
		var p struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		return ok(s.svc.LintSQL(p.SQL))

	case "admin.users":
		var p struct {
			ConnectionID string `json:"connectionId"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListDatabaseUsers(ctx, p.ConnectionID)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "docs.generate":
		var dReq types.SchemaDocRequest
		if err := json.Unmarshal(req.Params, &dReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GenerateSchemaDocs(ctx, dReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.tableRelations":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Schema       string `json:"schema"`
			Table        string `json:"table"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.GetTableRelations(ctx, p.ConnectionID, p.Database, p.Schema, p.Table)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "backup.restoreDatabase":
		var rReq types.RestoreDatabaseRequest
		if err := json.Unmarshal(req.Params, &rReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RestoreDatabase(ctx, rReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "settings.get":
		res, err := s.svc.GetWorkspaceSettings(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "settings.save":
		var cfg types.WorkspaceSettings
		if err := json.Unmarshal(req.Params, &cfg); err != nil {
			return fail(CodeInvalidParams, err)
		}
		saved, err := s.svc.SaveWorkspaceSettings(ctx, cfg)
		if err != nil {
			return mapErr(err)
		}
		return ok(saved)

	case "schema.duplicateTable":
		var dReq types.DuplicateTableRequest
		if err := json.Unmarshal(req.Params, &dReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.DuplicateTable(ctx, dReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "schema.renameTable":
		var rReq types.RenameTableRequest
		if err := json.Unmarshal(req.Params, &rReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.RenameTable(ctx, rReq); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"renamed": true})

	case "query.lineage":
		var p struct {
			SQL string `json:"sql"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		return ok(s.svc.AnalyzeLineage(p.SQL))

	case "pinned.list":
		res, err := s.svc.ListPinnedItems(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "pinned.pin":
		var item types.PinnedItem
		if err := json.Unmarshal(req.Params, &item); err != nil {
			return fail(CodeInvalidParams, err)
		}
		saved, err := s.svc.PinItem(ctx, item)
		if err != nil {
			return mapErr(err)
		}
		return ok(saved)

	case "pinned.unpin":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.UnpinItem(ctx, p.ID); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"unpinned": true})

	case "schema.namespaceDDL":
		var nReq types.NamespaceDDLRequest
		if err := json.Unmarshal(req.Params, &nReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		ddl, err := s.svc.ExecuteNamespaceDDL(ctx, nReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(map[string]string{"ddl": ddl})

	case "ssh.listConfigHosts":
		var p struct {
			Path string `json:"path,omitempty"`
		}
		_ = json.Unmarshal(req.Params, &p)
		hosts, err := s.svc.DiscoverSSHConfigHosts(p.Path)
		if err != nil {
			return mapErr(err)
		}
		return ok(hosts)

	case "connection.importExternal":
		var p struct {
			Content string `json:"content"`
			Format  string `json:"format,omitempty"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ImportExternalProfiles(ctx, p.Content, p.Format)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "vault.export":
		var p struct {
			Passphrase string `json:"passphrase"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		bundle, err := s.svc.ExportEncryptedVault(ctx, p.Passphrase)
		if err != nil {
			return mapErr(err)
		}
		return ok(map[string]string{"vault": bundle})

	case "vault.import":
		var p struct {
			Vault      string `json:"vault"`
			Passphrase string `json:"passphrase"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ImportEncryptedVault(ctx, p.Vault, p.Passphrase)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "redis.command":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Command      string `json:"command"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RedisRunCommand(ctx, p.ConnectionID, p.Command)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "mongo.aggregate":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Database     string `json:"database"`
			Collection   string `json:"collection"`
			PipelineJSON string `json:"pipelineJson"`
			Limit        int64  `json:"limit"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.MongoAggregate(ctx, p.ConnectionID, p.Database, p.Collection, p.PipelineJSON, p.Limit)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "tasks.list":
		var p struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(req.Params, &p)
		res, err := s.svc.ListTaskHistory(ctx, p.Limit)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "tasks.clear":
		if err := s.svc.ClearTaskHistory(ctx); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"cleared": true})

	case "backup.listSchedules":
		res, err := s.svc.ListBackupSchedules(ctx)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "backup.saveSchedule":
		var sched types.BackupSchedule
		if err := json.Unmarshal(req.Params, &sched); err != nil {
			return fail(CodeInvalidParams, err)
		}
		saved, err := s.svc.SaveBackupSchedule(ctx, sched)
		if err != nil {
			return mapErr(err)
		}
		return ok(saved)

	case "backup.deleteSchedule":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		if err := s.svc.DeleteBackupSchedule(ctx, p.ID); err != nil {
			return mapErr(err)
		}
		return ok(map[string]bool{"deleted": true})

	case "backup.runScheduleNow":
		var p struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RunBackupScheduleNow(ctx, p.ID)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "sqlfolder.list":
		var p struct {
			DirPath string `json:"dirPath"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.ListSQLFiles(p.DirPath)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "sqlfolder.runBatch":
		var bReq types.SQLFolderBatchRequest
		if err := json.Unmarshal(req.Params, &bReq); err != nil {
			return fail(CodeInvalidParams, err)
		}
		res, err := s.svc.RunSQLFolderBatch(ctx, bReq)
		if err != nil {
			return mapErr(err)
		}
		return ok(res)

	case "redis.publish":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Channel      string `json:"channel"`
			Payload      string `json:"payload"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		receivers, err := s.svc.RedisPublish(ctx, p.ConnectionID, p.Channel, p.Payload)
		if err != nil {
			return mapErr(err)
		}
		return ok(map[string]int64{"receivers": receivers})

	case "redis.channels":
		var p struct {
			ConnectionID string `json:"connectionId"`
			Pattern      string `json:"pattern"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		chans, err := s.svc.RedisListChannels(ctx, p.ConnectionID, p.Pattern)
		if err != nil {
			return mapErr(err)
		}
		return ok(chans)

	case "redis.pollPubSub":
		var p struct {
			ConnectionID string   `json:"connectionId"`
			Channels     []string `json:"channels"`
			DurationMs   int      `json:"durationMs"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return fail(CodeInvalidParams, err)
		}
		msgs, err := s.svc.RedisPollPubSub(ctx, p.ConnectionID, p.Channels, p.DurationMs)
		if err != nil {
			return mapErr(err)
		}
		return ok(msgs)

	default:
		return fail(CodeMethodNotFound, fmt.Errorf("method %q not found", req.Method))
	}
}
