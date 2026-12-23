package driver

import (
	"context"
	"fmt"
	"sync"

	"github.com/tawon-app/tawon/engine/internal/types"
)

// Session is an active, pooled connection handle to a specific database engine.
type Session interface {
	Ping(ctx context.Context) (serverVersion string, err error)
	Close() error

	ListDatabases(ctx context.Context) ([]types.DatabaseInfo, error)
	ListSchemas(ctx context.Context, database string) ([]types.SchemaInfo, error)
	ListTables(ctx context.Context, database, schema string) ([]types.TableInfo, error)
	GetTableStructure(ctx context.Context, database, schema, table string) (*types.TableStructure, error)

	Query(ctx context.Context, database, schema, queryText string, limit int) (*types.QueryResult, error)
	ExecBatch(ctx context.Context, database, schema string, statements []string) (int64, error)
}

// TxHandle represents a pinned open database transaction for manual Tx mode.
type TxHandle interface {
	Query(ctx context.Context, queryText string, limit int) (*types.QueryResult, error)
	Commit() error
	Rollback() error
}

// TransactionalSession is an optional interface implemented by SQL sessions that support
// pinned manual transactions across multiple editor statements.
type TransactionalSession interface {
	BeginTx(ctx context.Context, database, schema string) (TxHandle, error)
}

// ObjectListingSession is an optional interface for drivers that expose views, triggers,
// functions, procedures, and their source definitions.
type ObjectListingSession interface {
	ListObjects(ctx context.Context, database, schema string) ([]types.DatabaseObject, error)
}

// RedisSession is an optional interface for rich Redis key browsing & editing.
type RedisSession interface {
	ScanKeys(ctx context.Context, pattern string, limit int) ([]types.RedisKeySummary, error)
	GetKeyDetail(ctx context.Context, key string) (*types.RedisKeyDetail, error)
	SetStringKey(ctx context.Context, key, value string, ttlSeconds int64) error
	SetKeyTTL(ctx context.Context, key string, ttlSeconds int64) error
	DeleteKey(ctx context.Context, key string) error
	RunCommand(ctx context.Context, commandLine string) (*types.RedisCommandResult, error)
	PublishMessage(ctx context.Context, channel, payload string) (int64, error)
	ListPubSubChannels(ctx context.Context, pattern string) ([]string, error)
	PollPubSub(ctx context.Context, channels []string, durationMs int) ([]types.RedisPubSubMessage, error)
}

// MonitorSession is an optional interface for live server metrics and active process inspection/kill.
type MonitorSession interface {
	GetMonitorSnapshot(ctx context.Context) (*types.ServerMonitorSnapshot, error)
	KillProcess(ctx context.Context, processID string) error
}

// MongoSession is an optional interface for structured MongoDB document browsing & CRUD.
type MongoSession interface {
	FindDocuments(ctx context.Context, database, collection, filterJSON, sortJSON string, limit, skip int64) ([]types.MongoDocument, error)
	InsertDocument(ctx context.Context, database, collection, docJSON string) (string, error)
	UpdateDocument(ctx context.Context, database, collection, id, docJSON string) error
	DeleteDocument(ctx context.Context, database, collection, id string) error
	AggregateDocuments(ctx context.Context, database, collection, pipelineJSON string, limit int64) ([]types.MongoDocument, error)
}

// TableQuerySession is an optional interface for engines whose table browser cannot use SQL.
// The returned text is run through Session.Query, so it also shows up in the query history.
type TableQuerySession interface {
	BuildTableQuery(req types.TableDataRequest) (string, error)
}

// Driver opens Sessions for a specific EngineKind.
type Driver interface {
	Kind() types.EngineKind
	Open(ctx context.Context, cfg types.ConnectionConfig) (Session, error)
}

// AgentBridge defines the extension seam for out-of-process driver agents (e.g. JDBC bridge)
// so future external database engines plug into the exact same Session contract.
type AgentBridge interface {
	SupportsEngine(kind string) bool
	OpenAgentSession(ctx context.Context, cfg types.ConnectionConfig) (Session, error)
}

// Registry maps EngineKind values to concrete Driver implementations.
type Registry struct {
	mu      sync.RWMutex
	drivers map[types.EngineKind]Driver
}

// NewRegistry creates an empty driver registry.
func NewRegistry() *Registry {
	return &Registry{
		drivers: make(map[types.EngineKind]Driver),
	}
}

// Register registers a Driver for its Kind.
func (r *Registry) Register(d Driver) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.drivers[d.Kind()] = d
}

// Get retrieves a registered Driver.
func (r *Registry) Get(kind types.EngineKind) (Driver, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	d, ok := r.drivers[kind]
	if !ok {
		return nil, fmt.Errorf("no driver registered for engine %q", kind)
	}
	return d, nil
}
