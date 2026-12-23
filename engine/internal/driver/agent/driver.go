package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"sync/atomic"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/types"
)

// Spec defines an external out-of-process driver agent (native executable or JVM/JDBC launcher)
// communicating over stdin/stdout NDJSON JSON-RPC 2.0.
type Spec struct {
	Engine  types.EngineKind
	Command string
	Args    []string
}

// Driver implements driver.Driver by spawning and managing an out-of-process JSON-RPC 2.0 agent.
type Driver struct {
	spec Spec
}

func New(spec Spec) *Driver {
	return &Driver{spec: spec}
}

func (d *Driver) Kind() types.EngineKind { return d.spec.Engine }

func (d *Driver) Open(ctx context.Context, cfg types.ConnectionConfig) (driver.Session, error) {
	cmd := exec.Command(d.spec.Command, d.spec.Args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("agent stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("agent stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start agent %q: %w", d.spec.Command, err)
	}

	s := &agentSession{
		cmd:     cmd,
		stdin:   stdin,
		pending: make(map[int64]chan rpcResp),
	}
	go s.readLoop(stdout)

	var connectRes map[string]any
	if err := s.call(ctx, "connect", cfg, &connectRes); err != nil {
		_ = s.Close()
		return nil, fmt.Errorf("agent connect: %w", err)
	}
	return s, nil
}

type rpcReq struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcResp struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error,omitempty"`
}

type agentSession struct {
	cmd   *exec.Cmd
	stdin io.WriteCloser

	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[int64]chan rpcResp
	nextID  atomic.Int64
}

func (s *agentSession) readLoop(r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 32*1024*1024)
	for sc.Scan() {
		var resp rpcResp
		if err := json.Unmarshal(sc.Bytes(), &resp); err != nil {
			continue
		}
		s.mu.Lock()
		ch, ok := s.pending[resp.ID]
		if ok {
			delete(s.pending, resp.ID)
		}
		s.mu.Unlock()
		if ok {
			ch <- resp
		}
	}
	// Fail remaining pending calls on EOF
	s.mu.Lock()
	for id, ch := range s.pending {
		close(ch)
		delete(s.pending, id)
	}
	s.mu.Unlock()
}

func (s *agentSession) call(ctx context.Context, method string, params any, out any) error {
	id := s.nextID.Add(1)
	ch := make(chan rpcResp, 1)
	s.mu.Lock()
	s.pending[id] = ch
	s.mu.Unlock()

	raw, err := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	})
	if err != nil {
		return err
	}
	raw = append(raw, '\n')

	s.writeMu.Lock()
	_, wErr := s.stdin.Write(raw)
	s.writeMu.Unlock()
	if wErr != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return wErr
	}

	select {
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return ctx.Err()
	case resp, ok := <-ch:
		if !ok {
			return fmt.Errorf("agent process exited unexpectedly")
		}
		if resp.Error != nil {
			return fmt.Errorf("agent error (%d): %s", resp.Error.Code, resp.Error.Message)
		}
		if out != nil && len(resp.Result) > 0 {
			return json.Unmarshal(resp.Result, out)
		}
		return nil
	}
}

func (s *agentSession) Ping(ctx context.Context) (string, error) {
	var res struct {
		Version string `json:"version"`
	}
	if err := s.call(ctx, "ping", nil, &res); err != nil {
		return "", err
	}
	return res.Version, nil
}

func (s *agentSession) Close() error {
	_ = s.stdin.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
	return nil
}

func (s *agentSession) ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error) {
	var out []types.DatabaseInfo
	err := s.call(ctx, "listDatabases", nil, &out)
	return out, err
}

func (s *agentSession) ListSchemas(ctx context.Context, database string) ([]types.SchemaInfo, error) {
	var out []types.SchemaInfo
	err := s.call(ctx, "listSchemas", map[string]string{"database": database}, &out)
	return out, err
}

func (s *agentSession) ListTables(ctx context.Context, database, schema string) ([]types.TableInfo, error) {
	var out []types.TableInfo
	err := s.call(ctx, "listTables", map[string]string{"database": database, "schema": schema}, &out)
	return out, err
}

func (s *agentSession) GetTableStructure(ctx context.Context, database, schema, table string) (*types.TableStructure, error) {
	var out types.TableStructure
	err := s.call(ctx, "getTableStructure", map[string]string{"database": database, "schema": schema, "table": table}, &out)
	return &out, err
}

func (s *agentSession) Query(ctx context.Context, database, schema, queryText string, limit int) (*types.QueryResult, error) {
	var out types.QueryResult
	err := s.call(ctx, "query", map[string]any{"database": database, "schema": schema, "sql": queryText, "limit": limit}, &out)
	return &out, err
}

func (s *agentSession) ExecBatch(ctx context.Context, database, schema string, statements []string) (int64, error) {
	var res struct {
		AffectedRows int64 `json:"affectedRows"`
	}
	err := s.call(ctx, "execBatch", map[string]any{"database": database, "schema": schema, "statements": statements}, &res)
	return res.AffectedRows, err
}
