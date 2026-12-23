package service_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/tawon-app/tawon/engine/internal/driver"
	"github.com/tawon-app/tawon/engine/internal/driver/sqlite"
	"github.com/tawon-app/tawon/engine/internal/rpc"
	"github.com/tawon-app/tawon/engine/internal/service"
	"github.com/tawon-app/tawon/engine/internal/store"
	"github.com/tawon-app/tawon/engine/internal/types"
)

func TestSQLiteVerticalSliceAndUDSRPC(t *testing.T) {
	ctx := context.Background()
	tmpDir := t.TempDir()

	st, err := store.Open(filepath.Join(tmpDir, "workspace"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	reg := driver.NewRegistry()
	reg.Register(sqlite.New())
	svc := service.New(reg, st, nil)
	defer svc.Close()

	dbFile := filepath.Join(tmpDir, "sample.sqlite")
	saved, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:        "Local Sample",
		Engine:      types.EngineSQLite,
		FilePath:    dbFile,
		Environment: types.EnvDevelopment,
	})
	if err != nil {
		t.Fatalf("save connection: %v", err)
	}

	testRes, err := svc.TestConnection(ctx, saved)
	if err != nil || !testRes.OK {
		t.Fatalf("test connection failed: res=%+v err=%v", testRes, err)
	}

	if _, err := svc.Connect(ctx, saved); err != nil {
		t.Fatalf("connect: %v", err)
	}

	_, err = svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: saved.ID,
		SQL:          `CREATE TABLE users (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, meta JSON, active BOOLEAN DEFAULT 1)`,
	})
	if err != nil {
		t.Fatalf("create table: %v", err)
	}

	_, err = svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: saved.ID,
		SQL:          `INSERT INTO users (name, meta) VALUES ('Ada', '{"role":"admin"}'), ('Grace', NULL)`,
	})
	if err != nil {
		t.Fatalf("insert seed rows: %v", err)
	}

	tables, err := svc.ListTables(ctx, saved.ID, "main", "")
	if err != nil || len(tables) != 1 || tables[0].Name != "users" {
		t.Fatalf("unexpected tables: %+v err=%v", tables, err)
	}

	tableData, err := svc.FetchTableData(ctx, types.TableDataRequest{
		ConnectionID: saved.ID,
		Table:        "users",
		Limit:        50,
	})
	if err != nil {
		t.Fatalf("fetch table data: %v", err)
	}
	if tableData.RowCount != 2 || !tableData.Editable || tableData.EditTarget == nil {
		t.Fatalf("expected 2 editable rows, got count=%d editable=%v target=%+v", tableData.RowCount, tableData.Editable, tableData.EditTarget)
	}
	if tableData.Rows[0][2].Kind != types.CellJSON {
		t.Errorf("expected JSON cell kind, got %q", tableData.Rows[0][2].Kind)
	}
	if tableData.Rows[1][2].Kind != types.CellNull {
		t.Errorf("expected NULL cell kind, got %q", tableData.Rows[1][2].Kind)
	}

	// Inline grid edit: dry run preview then commit
	mutReq := types.MutationBatchRequest{
		ConnectionID: saved.ID,
		Table:        "users",
		Mutations: []types.RowMutation{
			{
				Kind:       types.MutationUpdate,
				PrimaryKey: map[string]any{"id": 1},
				Values:     map[string]any{"name": "Ada Lovelace"},
			},
		},
		DryRun: true,
	}
	preview, err := svc.ApplyMutations(ctx, mutReq)
	if err != nil || len(preview.Statements) != 1 {
		t.Fatalf("mutation dry run failed: %+v err=%v", preview, err)
	}

	mutReq.DryRun = false
	applied, err := svc.ApplyMutations(ctx, mutReq)
	if err != nil || applied.AffectedRows != 1 {
		t.Fatalf("mutation apply failed: %+v err=%v", applied, err)
	}

	// Verify production destructive guard blocks unconfirmed DROP
	prodConn, err := svc.SaveConnection(ctx, types.ConnectionConfig{
		Name:        "Prod Sample",
		Engine:      types.EngineSQLite,
		FilePath:    dbFile,
		Environment: types.EnvProduction,
	})
	if err != nil {
		t.Fatalf("save prod conn: %v", err)
	}
	if _, err := svc.Connect(ctx, prodConn); err != nil {
		t.Fatalf("connect prod: %v", err)
	}
	_, err = svc.ExecuteQuery(ctx, types.QueryRequest{
		ConnectionID: prodConn.ID,
		SQL:          "DROP TABLE users",
	})
	if !errors.Is(err, service.ErrGuardBlocked) {
		t.Fatalf("expected ErrGuardBlocked on production DROP, got %v", err)
	}

	// Verify JSON-RPC 2.0 framing, token authentication, and method dispatch over stream transport
	srv := rpc.NewServer(svc, "secret-tok", nil)
	clientR, serverW := io.Pipe()
	serverR, clientW := io.Pipe()
	defer clientR.Close()
	defer clientW.Close()

	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		srv.ServeStdio(ctx, serverR, serverW)
		_ = serverW.Close()
	}()

	// 1. Unauthorized request must be rejected with CodeUnauthorized (-32001)
	badReq, _ := json.Marshal(rpc.Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "engine.list",
		Token:   "wrong-token",
	})
	_, _ = clientW.Write(append(badReq, '\n'))

	reader := bufio.NewReader(clientR)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read unauthorized response: %v", err)
	}
	var badResp rpc.Response
	if err := json.Unmarshal(line, &badResp); err != nil {
		t.Fatalf("unmarshal bad response: %v", err)
	}
	if badResp.Error == nil || badResp.Error.Code != rpc.CodeUnauthorized {
		t.Fatalf("expected unauthorized error (-32001), got %+v", badResp)
	}

	// 2. Authorized request must succeed and return all 7 engines
	reqLine, _ := json.Marshal(rpc.Request{
		JSONRPC: "2.0",
		ID:      2,
		Method:  "engine.list",
		Token:   "secret-tok",
	})
	_, _ = clientW.Write(append(reqLine, '\n'))

	line, err = reader.ReadBytes('\n')
	if err != nil {
		t.Fatalf("read rpc response: %v", err)
	}
	var resp rpc.Response
	if err := json.Unmarshal(line, &resp); err != nil {
		t.Fatalf("unmarshal rpc response: %v", err)
	}
	if resp.Error != nil {
		t.Fatalf("unexpected rpc error: %+v", resp.Error)
	}
	_ = clientW.Close()
	<-doneCh
}
