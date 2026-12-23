package types

import "time"

// EngineKind identifies a supported database engine.
type EngineKind string

const (
	EngineSQLite        EngineKind = "sqlite"
	EnginePostgres      EngineKind = "postgres"
	EngineMySQL         EngineKind = "mysql"
	EngineSQLServer     EngineKind = "sqlserver"
	EngineClickHouse    EngineKind = "clickhouse"
	EngineOracle        EngineKind = "oracle"
	EngineElasticsearch EngineKind = "elasticsearch"
	EngineRedis         EngineKind = "redis"
	EngineMongoDB       EngineKind = "mongodb"
	EngineCockroachDB   EngineKind = "cockroachdb"
	EngineRedshift      EngineKind = "redshift"
	EngineQuestDB       EngineKind = "questdb"
	EngineTiDB          EngineKind = "tidb"
	EngineStarRocks     EngineKind = "starrocks"
	EngineDolt          EngineKind = "dolt"
	EngineTrino         EngineKind = "trino"
	EngineLibSQL        EngineKind = "libsql"
	EngineD1            EngineKind = "d1"
	EngineMeilisearch   EngineKind = "meilisearch"
	EngineQdrant        EngineKind = "qdrant"
	EngineInfluxDB      EngineKind = "influxdb"
	EngineCouchDB       EngineKind = "couchdb"
)

// Family returns the engine whose SQL dialect k follows, which is k itself for most engines.
func (k EngineKind) Family() EngineKind {
	switch k {
	case EngineCockroachDB, EngineRedshift:
		return EnginePostgres
	case EngineTiDB, EngineStarRocks, EngineDolt:
		return EngineMySQL
	case EngineLibSQL, EngineD1:
		return EngineSQLite
	default:
		return k
	}
}

// EnvironmentTag classifies a connection's operational risk tier.
type EnvironmentTag string

const (
	EnvDevelopment EnvironmentTag = "development"
	EnvStaging     EnvironmentTag = "staging"
	EnvProduction  EnvironmentTag = "production"
)

// SSHConfig configures optional SSH port-forwarding (with optional ProxyJump bastion) for a database connection.
type SSHConfig struct {
	Enabled        bool   `json:"enabled"`
	Host           string `json:"host,omitempty"`
	Port           int    `json:"port,omitempty"`
	Username       string `json:"username,omitempty"`
	AuthMethod     string `json:"authMethod,omitempty"` // "password" | "key"
	Password       string `json:"password,omitempty"`   // ephemeral, stored in Keychain by client
	PrivateKeyPath string `json:"privateKeyPath,omitempty"`
	Passphrase     string `json:"passphrase,omitempty"` // ephemeral, stored in Keychain by client
	JumpHost       string `json:"jumpHost,omitempty"`
	JumpPort       int    `json:"jumpPort,omitempty"`
	JumpUsername   string `json:"jumpUsername,omitempty"`
}

// TLSConfig configures TLS/mTLS transport options.
type TLSConfig struct {
	Enabled        bool   `json:"enabled"`
	Mode           string `json:"mode,omitempty"` // "disable" | "prefer" | "require" | "verify-ca" | "verify-full"
	CACertPath     string `json:"caCertPath,omitempty"`
	ClientCertPath string `json:"clientCertPath,omitempty"`
	ClientKeyPath  string `json:"clientKeyPath,omitempty"`
	SkipVerify     bool   `json:"skipVerify,omitempty"`
}

// ConnectionConfig describes a saved or ephemeral database connection.
type ConnectionConfig struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Engine      EngineKind        `json:"engine"`
	Host        string            `json:"host,omitempty"`
	Port        int               `json:"port,omitempty"`
	Database    string            `json:"database,omitempty"`
	Username    string            `json:"username,omitempty"`
	Password    string            `json:"password,omitempty"` // supplied at runtime from macOS Keychain
	FilePath    string            `json:"filePath,omitempty"` // SQLite local path
	URI         string            `json:"uri,omitempty"`      // Optional override URI (MongoDB, Postgres, etc.)
	ColorHex    string            `json:"colorHex,omitempty"`
	Folder      string            `json:"folder,omitempty"`
	Environment EnvironmentTag    `json:"environment,omitempty"`
	ReadOnly    bool              `json:"readOnly,omitempty"`
	Options     map[string]string `json:"options,omitempty"`
	SSH         *SSHConfig        `json:"ssh,omitempty"`
	TLS         *TLSConfig        `json:"tls,omitempty"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// Redacted returns a copy safe to persist in local metadata storage without secrets.
func (c ConnectionConfig) Redacted() ConnectionConfig {
	cp := c
	cp.Password = ""
	if c.SSH != nil {
		sshCopy := *c.SSH
		sshCopy.Password = ""
		sshCopy.Passphrase = ""
		cp.SSH = &sshCopy
	}
	return cp
}

// ConnectionTestResult reports the outcome of testing a connection.
type ConnectionTestResult struct {
	OK            bool   `json:"ok"`
	LatencyMs     int64  `json:"latencyMs"`
	ServerVersion string `json:"serverVersion,omitempty"`
	Message       string `json:"message,omitempty"`
}

// DatabaseInfo represents a top-level database/catalog.
type DatabaseInfo struct {
	Name      string `json:"name"`
	SizeBytes *int64 `json:"sizeBytes,omitempty"`
	Charset   string `json:"charset,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

// SchemaInfo represents a namespace/schema within a database.
type SchemaInfo struct {
	Name    string `json:"name"`
	Comment string `json:"comment,omitempty"`
}

// TableInfo represents a table, view, collection, or key namespace.
type TableInfo struct {
	Name          string `json:"name"`
	Schema        string `json:"schema,omitempty"`
	TableType     string `json:"tableType"` // "TABLE" | "VIEW" | "MATERIALIZED VIEW" | "COLLECTION" | "KEYSPACE"
	EstimatedRows *int64 `json:"estimatedRows,omitempty"`
	Comment       string `json:"comment,omitempty"`
}

// ColumnInfo describes a table column or document field.
type ColumnInfo struct {
	Name            string  `json:"name"`
	DataType        string  `json:"dataType"`
	Nullable        bool    `json:"nullable"`
	PrimaryKey      bool    `json:"primaryKey"`
	AutoIncrement   bool    `json:"autoIncrement,omitempty"`
	DefaultValue    *string `json:"defaultValue,omitempty"`
	Comment         string  `json:"comment,omitempty"`
	OrdinalPosition int     `json:"ordinalPosition"`
}

// IndexInfo describes an index on a table.
type IndexInfo struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
	Primary bool     `json:"primary"`
	Type    string   `json:"type,omitempty"`
}

// ForeignKeyInfo describes a foreign-key relationship.
type ForeignKeyInfo struct {
	Name             string   `json:"name"`
	Columns          []string `json:"columns"`
	ReferencedSchema string   `json:"referencedSchema,omitempty"`
	ReferencedTable  string   `json:"referencedTable"`
	ReferencedCols   []string `json:"referencedColumns"`
	OnUpdate         string   `json:"onUpdate,omitempty"`
	OnDelete         string   `json:"onDelete,omitempty"`
}

// TableStructure aggregates full metadata for a single table.
type TableStructure struct {
	Database    string           `json:"database,omitempty"`
	Schema      string           `json:"schema,omitempty"`
	Table       string           `json:"table"`
	Columns     []ColumnInfo     `json:"columns"`
	Indexes     []IndexInfo      `json:"indexes"`
	ForeignKeys []ForeignKeyInfo `json:"foreignKeys"`
	DDL         string           `json:"ddl,omitempty"`
}

// CellKind categorizes a result cell for rich native rendering.
type CellKind string

const (
	CellNull      CellKind = "null"
	CellBool      CellKind = "bool"
	CellInt       CellKind = "int"
	CellFloat     CellKind = "float"
	CellString    CellKind = "string"
	CellBytes     CellKind = "bytes"
	CellJSON      CellKind = "json"
	CellTimestamp CellKind = "timestamp"
)

// CellValue is a typed, JSON-friendly representation of a grid cell.
type CellValue struct {
	Kind    CellKind `json:"kind"`
	Display string   `json:"display"`
	Raw     any      `json:"raw,omitempty"`
}

// NullCell constructs a SQL NULL cell.
func NullCell() CellValue {
	return CellValue{Kind: CellNull, Display: "NULL"}
}

// ColumnMeta describes a column in a query result set.
type ColumnMeta struct {
	Name       string `json:"name"`
	DataType   string `json:"dataType"`
	Nullable   bool   `json:"nullable"`
	PrimaryKey bool   `json:"primaryKey,omitempty"`
	Table      string `json:"table,omitempty"`
	Schema     string `json:"schema,omitempty"`
}

// EditTarget identifies the backing table for inline grid editing.
type EditTarget struct {
	Database          string   `json:"database,omitempty"`
	Schema            string   `json:"schema,omitempty"`
	Table             string   `json:"table"`
	PrimaryKeyColumns []string `json:"primaryKeyColumns"`
}

// QueryRequest executes a SQL or engine-native command.
type QueryRequest struct {
	RequestID     string `json:"requestId,omitempty"`
	TabID         string `json:"tabId,omitempty"`
	ConnectionID  string `json:"connectionId"`
	Database      string `json:"database,omitempty"`
	Schema        string `json:"schema,omitempty"`
	SQL           string `json:"sql"`
	Limit         int    `json:"limit,omitempty"`
	Offset        int    `json:"offset,omitempty"`
	AllowWrite    bool   `json:"allowWrite,omitempty"`
	ConfirmDanger bool   `json:"confirmDanger,omitempty"`
}

// QueryResult holds tabular or command execution results.
type QueryResult struct {
	Columns       []ColumnMeta  `json:"columns"`
	Rows          [][]CellValue `json:"rows"`
	RowCount      int           `json:"rowCount"`
	AffectedRows  int64         `json:"affectedRows"`
	HasMore       bool          `json:"hasMore"`
	DurationMs    int64         `json:"durationMs"`
	ExecutedSQL   string        `json:"executedSql"`
	StatementRisk string        `json:"statementRisk"`
	Editable      bool          `json:"editable"`
	EditTarget    *EditTarget   `json:"editTarget,omitempty"`
	Warnings      []string      `json:"warnings,omitempty"`
}

// TableDataRequest fetches paginated, filtered, sorted rows for a table.
type TableDataRequest struct {
	RequestID    string `json:"requestId,omitempty"`
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Table        string `json:"table"`
	WhereClause  string `json:"whereClause,omitempty"`
	OrderBy      string `json:"orderBy,omitempty"`
	Limit        int    `json:"limit,omitempty"`
	Offset       int    `json:"offset,omitempty"`
}

// RowMutationKind enumerates staged grid edits.
type RowMutationKind string

const (
	MutationInsert RowMutationKind = "insert"
	MutationUpdate RowMutationKind = "update"
	MutationDelete RowMutationKind = "delete"
)

// RowMutation represents one staged row edit from the native data grid.
type RowMutation struct {
	Kind       RowMutationKind `json:"kind"`
	PrimaryKey map[string]any  `json:"primaryKey,omitempty"`
	Values     map[string]any  `json:"values,omitempty"`
}

// MutationBatchRequest previews or commits a batch of staged grid edits.
type MutationBatchRequest struct {
	ConnectionID string        `json:"connectionId"`
	Database     string        `json:"database,omitempty"`
	Schema       string        `json:"schema,omitempty"`
	Table        string        `json:"table"`
	Mutations    []RowMutation `json:"mutations"`
	DryRun       bool          `json:"dryRun,omitempty"`
}

// MutationBatchResult returns generated SQL previews and execution counts.
type MutationBatchResult struct {
	Statements   []string `json:"statements"`
	AppliedCount int      `json:"appliedCount"`
	AffectedRows int64    `json:"affectedRows"`
	DurationMs   int64    `json:"durationMs"`
}

// HistoryEntry records an executed query.
type HistoryEntry struct {
	ID           string    `json:"id"`
	ConnectionID string    `json:"connectionId"`
	Database     string    `json:"database,omitempty"`
	SQL          string    `json:"sql"`
	DurationMs   int64     `json:"durationMs"`
	RowCount     int       `json:"rowCount"`
	Error        string    `json:"error,omitempty"`
	ExecutedAt   time.Time `json:"executedAt"`
}

// SavedQuery represents a user-saved SQL snippet or console script.
type SavedQuery struct {
	ID           string    `json:"id"`
	ConnectionID string    `json:"connectionId,omitempty"`
	Name         string    `json:"name"`
	Folder       string    `json:"folder,omitempty"`
	SQL          string    `json:"sql"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// CompletionCatalog provides metadata to power SQL autocomplete in the editor.
type CompletionCatalog struct {
	Schemas []string            `json:"schemas"`
	Tables  []TableInfo         `json:"tables"`
	Columns map[string][]string `json:"columns"` // table -> column names
}

// ScriptStatementResult captures the outcome of one statement in a multi-statement script.
type ScriptStatementResult struct {
	Index      int          `json:"index"`
	SQL        string       `json:"sql"`
	Result     *QueryResult `json:"result,omitempty"`
	Error      string       `json:"error,omitempty"`
	DurationMs int64        `json:"durationMs"`
}

// ScriptResult aggregates results across a multi-statement script execution.
type ScriptResult struct {
	Statements      []ScriptStatementResult `json:"statements"`
	TotalDurationMs int64                   `json:"totalDurationMs"`
	FailedIndex     *int                    `json:"failedIndex,omitempty"`
}

// ExplainNode represents one step in a normalized query execution plan tree.
type ExplainNode struct {
	ID        string        `json:"id"`
	Operation string        `json:"operation"`
	Target    string        `json:"target,omitempty"`
	Detail    string        `json:"detail,omitempty"`
	Cost      *float64      `json:"cost,omitempty"`
	Rows      *int64        `json:"rows,omitempty"`
	Children  []ExplainNode `json:"children,omitempty"`
}

// ExplainResult returns both structured plan nodes and raw engine output.
type ExplainResult struct {
	Engine     EngineKind    `json:"engine"`
	SQL        string        `json:"sql"`
	Nodes      []ExplainNode `json:"nodes"`
	RawText    string        `json:"rawText"`
	DurationMs int64         `json:"durationMs"`
}

// ERTableNode is a table entity inside an ER diagram graph.
type ERTableNode struct {
	Schema  string       `json:"schema,omitempty"`
	Table   string       `json:"table"`
	Columns []ColumnInfo `json:"columns"`
	X       float64      `json:"x"`
	Y       float64      `json:"y"`
}

// ERRelationEdge is a directed foreign-key edge between two ER tables.
type ERRelationEdge struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	SourceSchema  string   `json:"sourceSchema,omitempty"`
	SourceTable   string   `json:"sourceTable"`
	SourceColumns []string `json:"sourceColumns"`
	TargetSchema  string   `json:"targetSchema,omitempty"`
	TargetTable   string   `json:"targetTable"`
	TargetColumns []string `json:"targetColumns"`
	OnDelete      string   `json:"onDelete,omitempty"`
	OnUpdate      string   `json:"onUpdate,omitempty"`
}

// ERDiagram holds the full entity-relationship graph for a database/schema.
type ERDiagram struct {
	Database string           `json:"database,omitempty"`
	Schema   string           `json:"schema,omitempty"`
	Nodes    []ERTableNode    `json:"nodes"`
	Edges    []ERRelationEdge `json:"edges"`
}

// SchemaDiffTarget identifies one side (source or target) of a schema comparison.
type SchemaDiffTarget struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
}

// SchemaDiffRequest requests a structural comparison between Source and Target.
type SchemaDiffRequest struct {
	Source SchemaDiffTarget `json:"source"`
	Target SchemaDiffTarget `json:"target"`
}

// ColumnDiffEntry describes one column-level structural difference.
type ColumnDiffEntry struct {
	ColumnName string `json:"columnName"`
	Change     string `json:"change"` // "added" | "removed" | "modified"
	SourceType string `json:"sourceType,omitempty"`
	TargetType string `json:"targetType,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// TableDiffEntry describes differences for one table across source and target.
type TableDiffEntry struct {
	TableName    string            `json:"tableName"`
	Change       string            `json:"change"` // "added" | "removed" | "modified" | "unchanged"
	ColumnDiffs  []ColumnDiffEntry `json:"columnDiffs,omitempty"`
	MigrationSQL []string          `json:"migrationSql,omitempty"`
}

// SchemaDiffResult summarizes all structural differences and target-dialect migration DDL.
type SchemaDiffResult struct {
	SourceEngine EngineKind       `json:"sourceEngine"`
	TargetEngine EngineKind       `json:"targetEngine"`
	Tables       []TableDiffEntry `json:"tables"`
	MigrationSQL []string         `json:"migrationSql"`
	Summary      string           `json:"summary"`
}

// ObjectSearchHit represents one global search match across connected schemas.
type ObjectSearchHit struct {
	ConnectionID   string `json:"connectionId"`
	ConnectionName string `json:"connectionName"`
	Database       string `json:"database,omitempty"`
	Schema         string `json:"schema,omitempty"`
	Table          string `json:"table"`
	Column         string `json:"column,omitempty"`
	Kind           string `json:"kind"` // "TABLE" | "VIEW" | "COLUMN" | "COLLECTION"
}

// TxStatus reports the state of a tab's manual transaction session.
type TxStatus struct {
	TabID          string `json:"tabId"`
	Active         bool   `json:"active"`
	StatementCount int    `json:"statementCount"`
}

// DatabaseObject represents a view, trigger, function, procedure, or sequence.
type DatabaseObject struct {
	Name       string `json:"name"`
	Schema     string `json:"schema,omitempty"`
	ObjectType string `json:"objectType"` // "VIEW" | "TRIGGER" | "FUNCTION" | "PROCEDURE" | "INDEX"
	TableName  string `json:"tableName,omitempty"`
	Definition string `json:"definition,omitempty"`
}

// TableDesignChange describes a single schema modification in the Table Structure Designer.
type TableDesignChange struct {
	Action       string      `json:"action"` // "addColumn" | "dropColumn" | "renameColumn" | "addIndex" | "dropIndex"
	Column       *ColumnInfo `json:"column,omitempty"`
	ColumnName   string      `json:"columnName,omitempty"`
	NewName      string      `json:"newName,omitempty"`
	IndexName    string      `json:"indexName,omitempty"`
	IndexColumns []string    `json:"indexColumns,omitempty"`
	Unique       bool        `json:"unique,omitempty"`
}

// TableDesignRequest previews or applies a list of TableDesignChanges (or creates a new table).
type TableDesignRequest struct {
	ConnectionID string              `json:"connectionId"`
	Database     string              `json:"database,omitempty"`
	Schema       string              `json:"schema,omitempty"`
	Table        string              `json:"table"`
	CreateNew    bool                `json:"createNew,omitempty"`
	NewColumns   []ColumnInfo        `json:"newColumns,omitempty"`
	Changes      []TableDesignChange `json:"changes,omitempty"`
	DryRun       bool                `json:"dryRun,omitempty"`
}

// TableDesignResult returns generated DDL statements and execution outcome.
type TableDesignResult struct {
	Statements []string `json:"statements"`
	Applied    bool     `json:"applied"`
	DurationMs int64    `json:"durationMs"`
}

// CSVImportRequest imports a CSV file into an existing or newly created table.
type CSVImportRequest struct {
	ConnectionID  string            `json:"connectionId"`
	Database      string            `json:"database,omitempty"`
	Schema        string            `json:"schema,omitempty"`
	Table         string            `json:"table"`
	FilePath      string            `json:"filePath"`
	HasHeader     bool              `json:"hasHeader"`
	CreateTable   bool              `json:"createTable,omitempty"`
	ColumnMapping map[string]string `json:"columnMapping,omitempty"` // csv header -> table column
	BatchSize     int               `json:"batchSize,omitempty"`
}

// CSVImportResult summarizes an import run.
type CSVImportResult struct {
	InsertedRows int64  `json:"insertedRows"`
	DurationMs   int64  `json:"durationMs"`
	CreatedTable bool   `json:"createdTable"`
	Table        string `json:"table"`
}

// DataTransferRequest copies rows from a source table into a target table across connections.
type DataTransferRequest struct {
	Source         SchemaDiffTarget `json:"source"`
	SourceTable    string           `json:"sourceTable"`
	Target         SchemaDiffTarget `json:"target"`
	TargetTable    string           `json:"targetTable"`
	CreateIfNeeded bool             `json:"createIfNeeded,omitempty"`
	TruncateTarget bool             `json:"truncateTarget,omitempty"`
	Limit          int              `json:"limit,omitempty"`
}

// DataTransferResult summarizes a table-to-table migration.
type DataTransferResult struct {
	TransferredRows int64    `json:"transferredRows"`
	DurationMs      int64    `json:"durationMs"`
	CreatedTable    bool     `json:"createdTable"`
	Warnings        []string `json:"warnings,omitempty"`
}

// DataCompareRequest compares rows between two tables by primary key.
type DataCompareRequest struct {
	Source      SchemaDiffTarget `json:"source"`
	SourceTable string           `json:"sourceTable"`
	Target      SchemaDiffTarget `json:"target"`
	TargetTable string           `json:"targetTable"`
	Limit       int              `json:"limit,omitempty"`
}

// RowDiffEntry captures one row-level difference between source and target.
type RowDiffEntry struct {
	KeyDisplay     string            `json:"keyDisplay"`
	Change         string            `json:"change"`                   // "onlyInSource" | "onlyInTarget" | "modified"
	ChangedColumns map[string]string `json:"changedColumns,omitempty"` // col -> "target -> source"
}

// DataCompareResult summarizes row-level differences and target sync SQL.
type DataCompareResult struct {
	OnlyInSource int            `json:"onlyInSource"`
	OnlyInTarget int            `json:"onlyInTarget"`
	Modified     int            `json:"modified"`
	Identical    int            `json:"identical"`
	Rows         []RowDiffEntry `json:"rows"`
	SyncSQL      []string       `json:"syncSql"`
	Summary      string         `json:"summary"`
}

// RedisKeyDetail holds full inspection data for a Redis key.
type RedisKeyDetail struct {
	Key        string            `json:"key"`
	KeyType    string            `json:"keyType"` // "string" | "hash" | "list" | "set" | "zset"
	TTLSeconds int64             `json:"ttlSeconds"`
	StringVal  string            `json:"stringVal,omitempty"`
	HashVal    map[string]string `json:"hashVal,omitempty"`
	ListVal    []string          `json:"listVal,omitempty"`
}

// RedisKeySummary is a lightweight row returned by Redis SCAN.
type RedisKeySummary struct {
	Key        string `json:"key"`
	KeyType    string `json:"keyType"`
	TTLSeconds int64  `json:"ttlSeconds"`
}

// SavedTabState persists an open workspace tab across app restarts.
type SavedTabState struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Title        string `json:"title"`
	ConnectionID string `json:"connectionId,omitempty"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Table        string `json:"table,omitempty"`
	SQLText      string `json:"sqlText,omitempty"`
	WhereClause  string `json:"whereClause,omitempty"`
	OrderBy      string `json:"orderBy,omitempty"`
	IsSelected   bool   `json:"isSelected,omitempty"`
	Position     int    `json:"position"`
}

// DumpDatabaseRequest exports schema DDL and/or row INSERTs for a database into a .sql or .sql.gz file.
type DumpDatabaseRequest struct {
	ConnectionID  string   `json:"connectionId"`
	Database      string   `json:"database,omitempty"`
	Schema        string   `json:"schema,omitempty"`
	Tables        []string `json:"tables,omitempty"` // empty = all tables
	OutputPath    string   `json:"outputPath"`
	IncludeDDL    bool     `json:"includeDdl"`
	IncludeData   bool     `json:"includeData"`
	Gzip          bool     `json:"gzip,omitempty"`
	MaxRowsPerTbl int      `json:"maxRowsPerTable,omitempty"`
}

// DumpDatabaseResult summarizes a database dump operation.
type DumpDatabaseResult struct {
	OutputPath   string `json:"outputPath"`
	TableCount   int    `json:"tableCount"`
	RowCount     int64  `json:"rowCount"`
	BytesWritten int64  `json:"bytesWritten"`
	DurationMs   int64  `json:"durationMs"`
}

// ProcessInfo represents an active database session or running query.
type ProcessInfo struct {
	ID         string `json:"id"`
	User       string `json:"user,omitempty"`
	Host       string `json:"host,omitempty"`
	Database   string `json:"database,omitempty"`
	State      string `json:"state,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Query      string `json:"query,omitempty"`
}

// ServerMonitorSnapshot holds live server metrics and active processes.
type ServerMonitorSnapshot struct {
	Engine        EngineKind        `json:"engine"`
	ServerVersion string            `json:"serverVersion,omitempty"`
	Metrics       map[string]string `json:"metrics"`
	Processes     []ProcessInfo     `json:"processes"`
	CapturedAt    string            `json:"capturedAt"`
}

// MongoDocument represents one JSON-encoded MongoDB document.
type MongoDocument struct {
	ID   string `json:"id"`
	JSON string `json:"json"`
}

// FilePreviewRequest loads a local CSV or JSON file into an ephemeral SQLite connection for instant SQL querying.
type FilePreviewRequest struct {
	FilePath string `json:"filePath"`
}

// FilePreviewResult describes the instant scratch connection created for a dropped file.
type FilePreviewResult struct {
	Connection ConnectionConfig `json:"connection"`
	TableName  string           `json:"tableName"`
	RowCount   int64            `json:"rowCount"`
	InitialSQL string           `json:"initialSql"`
}

// MockDataRequest generates realistic synthetic rows into a target table.
type MockDataRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Table        string `json:"table"`
	RowCount     int    `json:"rowCount"`
	Seed         int64  `json:"seed,omitempty"`
	DryRun       bool   `json:"dryRun,omitempty"`
}

// MockDataResult summarizes generated mock rows or dry-run SQL statements.
type MockDataResult struct {
	Table         string   `json:"table"`
	InsertedRows  int64    `json:"insertedRows"`
	PreviewSQL    []string `json:"previewSql,omitempty"`
	DurationMs    int64    `json:"durationMs"`
	ReferencedFKs int      `json:"referencedFks"`
}

// VisualQueryColumn selects one column (optionally aggregated/aliased) in the Visual Query Builder.
type VisualQueryColumn struct {
	Table     string `json:"table"`
	Column    string `json:"column"`
	Aggregate string `json:"aggregate,omitempty"` // "" | "COUNT" | "SUM" | "AVG" | "MIN" | "MAX"
	Alias     string `json:"alias,omitempty"`
}

// VisualQueryJoin defines a SQL JOIN edge between two tables.
type VisualQueryJoin struct {
	JoinType    string `json:"joinType"` // "INNER" | "LEFT" | "RIGHT" | "FULL"
	LeftTable   string `json:"leftTable"`
	LeftColumn  string `json:"leftColumn"`
	RightTable  string `json:"rightTable"`
	RightColumn string `json:"rightColumn"`
}

// VisualQueryFilter defines one WHERE predicate in the Visual Query Builder.
type VisualQueryFilter struct {
	Connector string `json:"connector,omitempty"` // "AND" | "OR"
	Table     string `json:"table"`
	Column    string `json:"column"`
	Operator  string `json:"operator"` // "=" | "!=" | ">" | ">=" | "<" | "<=" | "LIKE" | "IN" | "IS NULL" | "IS NOT NULL"
	Value     string `json:"value,omitempty"`
}

// VisualQueryOrder defines one ORDER BY clause in the Visual Query Builder.
type VisualQueryOrder struct {
	Table     string `json:"table"`
	Column    string `json:"column"`
	Direction string `json:"direction"` // "ASC" | "DESC"
}

// VisualQuerySpec is the structured AST for the Visual SQL Query Builder.
type VisualQuerySpec struct {
	ConnectionID string              `json:"connectionId"`
	Database     string              `json:"database,omitempty"`
	Schema       string              `json:"schema,omitempty"`
	BaseTable    string              `json:"baseTable"`
	Distinct     bool                `json:"distinct,omitempty"`
	Columns      []VisualQueryColumn `json:"columns"`
	Joins        []VisualQueryJoin   `json:"joins,omitempty"`
	Filters      []VisualQueryFilter `json:"filters,omitempty"`
	GroupBy      []string            `json:"groupBy,omitempty"` // "table.col" or "col"
	Orders       []VisualQueryOrder  `json:"orders,omitempty"`
	Limit        int                 `json:"limit,omitempty"`
}

// VisualQueryResult returns the dialect-accurate SQL generated from a VisualQuerySpec.
type VisualQueryResult struct {
	SQL string `json:"sql"`
}

// QueryParameter represents a detected named SQL parameter (:name or {{name}}).
type QueryParameter struct {
	Name   string `json:"name"`
	Syntax string `json:"syntax"` // ":name" | "{{name}}"
}

// SubstituteParamsRequest binds user-supplied values into a parameterized SQL statement.
type SubstituteParamsRequest struct {
	ConnectionID string            `json:"connectionId,omitempty"`
	SQL          string            `json:"sql"`
	Values       map[string]string `json:"values"`
}

// SubstituteParamsResult returns the bound executable SQL.
type SubstituteParamsResult struct {
	SQL string `json:"sql"`
}

// ExportQueryRequest streams query or table results directly to disk in CSV, JSON, NDJSON, SQL INSERT, or Markdown format.
type ExportQueryRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Table        string `json:"table,omitempty"`
	SQL          string `json:"sql"`
	Format       string `json:"format"` // "csv" | "json" | "ndjson" | "sql" | "markdown"
	OutputPath   string `json:"outputPath"`
	Limit        int    `json:"limit,omitempty"`
}

// ExportQueryResult summarizes a disk export run.
type ExportQueryResult struct {
	OutputPath   string `json:"outputPath"`
	Format       string `json:"format"`
	RowCount     int    `json:"rowCount"`
	BytesWritten int64  `json:"bytesWritten"`
	DurationMs   int64  `json:"durationMs"`
}

// TableStats reports quick maintenance metrics for a table.
type TableStats struct {
	Table       string `json:"table"`
	ExactRows   int64  `json:"exactRows"`
	ColumnCount int    `json:"columnCount"`
	IndexCount  int    `json:"indexCount"`
	FKCount     int    `json:"fkCount"`
}

// BenchmarkRequest runs one or two SQL queries repeatedly to measure execution latency percentiles.
type BenchmarkRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	SQL          string `json:"sql"`
	CompareSQL   string `json:"compareSql,omitempty"`
	Iterations   int    `json:"iterations"`
	Warmup       int    `json:"warmup,omitempty"`
	Limit        int    `json:"limit,omitempty"`
}

// BenchmarkStats summarizes latency statistics across multiple query runs.
type BenchmarkStats struct {
	SQL        string    `json:"sql"`
	Iterations int       `json:"iterations"`
	RowCount   int       `json:"rowCount"`
	MinMs      float64   `json:"minMs"`
	MaxMs      float64   `json:"maxMs"`
	AvgMs      float64   `json:"avgMs"`
	P50Ms      float64   `json:"p50Ms"`
	P95Ms      float64   `json:"p95Ms"`
	TotalMs    float64   `json:"totalMs"`
	RunsMs     []float64 `json:"runsMs"`
}

// BenchmarkResult returns timing stats for the primary query and an optional A/B comparison query.
type BenchmarkResult struct {
	Primary        BenchmarkStats  `json:"primary"`
	Comparison     *BenchmarkStats `json:"comparison,omitempty"`
	SpeedupPercent *float64        `json:"speedupPercent,omitempty"` // positive = B is faster than A
	Winner         string          `json:"winner,omitempty"`         // "A" | "B" | "tie"
}

// AuditEntry records a persisted write, DDL, or administrative operation in workspace.sqlite.
type AuditEntry struct {
	ID             string         `json:"id"`
	ConnectionID   string         `json:"connectionId"`
	ConnectionName string         `json:"connectionName"`
	Environment    EnvironmentTag `json:"environment,omitempty"`
	Action         string         `json:"action"` // "write" | "ddl" | "destructive" | "kill" | "truncate" | "drop" | "import" | "transfer" | "mock" | "maintenance"
	Database       string         `json:"database,omitempty"`
	Summary        string         `json:"summary"`
	AffectedRows   int64          `json:"affectedRows"`
	DurationMs     int64          `json:"durationMs"`
	Status         string         `json:"status"` // "ok" | "error" | "blocked"
	Error          string         `json:"error,omitempty"`
	CreatedAt      time.Time      `json:"createdAt"`
}

// MaintenanceRequest runs a database health/optimization command (vacuum, analyze, integrity).
type MaintenanceRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Table        string `json:"table,omitempty"`
	Action       string `json:"action"` // "vacuum" | "analyze" | "integrity"
}

// MaintenanceResult reports the outcome of a database maintenance operation.
type MaintenanceResult struct {
	Action      string `json:"action"`
	ExecutedSQL string `json:"executedSql"`
	Output      string `json:"output"`
	DurationMs  int64  `json:"durationMs"`
}

// LintIssue represents one static diagnostic reported by the SQL linter.
type LintIssue struct {
	Severity string `json:"severity"` // "error" | "warning" | "info"
	Code     string `json:"code"`
	Message  string `json:"message"`
	Line     int    `json:"line"`
}

// DatabaseUser describes a database user, login, or role returned by the security inspector.
type DatabaseUser struct {
	Name      string   `json:"name"`
	Roles     []string `json:"roles,omitempty"`
	Superuser bool     `json:"superuser"`
	CanLogin  bool     `json:"canLogin"`
	Detail    string   `json:"detail,omitempty"`
}

// SchemaDocRequest generates a Markdown or HTML data dictionary for a database/schema.
type SchemaDocRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Format       string `json:"format"` // "markdown" | "html"
	OutputPath   string `json:"outputPath,omitempty"`
}

// SchemaDocResult returns the generated documentation content and summary counts.
type SchemaDocResult struct {
	Format     string `json:"format"`
	Content    string `json:"content"`
	TableCount int    `json:"tableCount"`
	OutputPath string `json:"outputPath,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// TableRelationLink describes an outgoing or incoming foreign-key link for instant row jumping.
type TableRelationLink struct {
	Direction    string `json:"direction"` // "outgoing" | "incoming"
	LocalColumn  string `json:"localColumn"`
	TargetSchema string `json:"targetSchema,omitempty"`
	TargetTable  string `json:"targetTable"`
	TargetColumn string `json:"targetColumn"`
	Constraint   string `json:"constraint,omitempty"`
}

// RestoreDatabaseRequest restores a .sql or .sql.gz backup file into a target database.
type RestoreDatabaseRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	FilePath     string `json:"filePath"`
	StopOnError  bool   `json:"stopOnError,omitempty"`
}

// RestoreDatabaseResult summarizes a SQL backup restore run.
type RestoreDatabaseResult struct {
	FilePath           string   `json:"filePath"`
	ExecutedStatements int      `json:"executedStatements"`
	FailedStatements   int      `json:"failedStatements"`
	Errors             []string `json:"errors,omitempty"`
	DurationMs         int64    `json:"durationMs"`
}

// WorkspaceSettings persists non-secret editor, query, and safety preferences in workspace.sqlite.
type WorkspaceSettings struct {
	EditorFontSize       int    `json:"editorFontSize"`
	EditorTabSize        int    `json:"editorTabSize"`
	DefaultRowLimit      int    `json:"defaultRowLimit"`
	QueryTimeoutSeconds  int    `json:"queryTimeoutSeconds"`
	NullDisplayLabel     string `json:"nullDisplayLabel"`
	AutoFormatBeforeSave bool   `json:"autoFormatBeforeSave"`
	ConfirmDestructive   bool   `json:"confirmDestructive"`
	SafeWritePolicy      string `json:"safeWritePolicy"` // "read_only" | "safe_write" | "high_risk_write"
}

// DefaultWorkspaceSettings returns Tawon's default workspace preferences.
func DefaultWorkspaceSettings() WorkspaceSettings {
	return WorkspaceSettings{
		EditorFontSize:       13,
		EditorTabSize:        2,
		DefaultRowLimit:      500,
		QueryTimeoutSeconds:  30,
		NullDisplayLabel:     "NULL",
		AutoFormatBeforeSave: false,
		ConfirmDestructive:   true,
		SafeWritePolicy:      "safe_write",
	}
}

// DuplicateTableRequest clones an existing table's schema (and optionally rows) into a new table.
type DuplicateTableRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	SourceTable  string `json:"sourceTable"`
	TargetTable  string `json:"targetTable"`
	CopyData     bool   `json:"copyData"`
}

// DuplicateTableResult summarizes a table clone operation.
type DuplicateTableResult struct {
	SourceTable string `json:"sourceTable"`
	TargetTable string `json:"targetTable"`
	CopiedRows  int64  `json:"copiedRows"`
	DurationMs  int64  `json:"durationMs"`
}

// RenameTableRequest renames a table in place using dialect-specific DDL.
type RenameTableRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	OldName      string `json:"oldName"`
	NewName      string `json:"newName"`
}

// LineageNode represents a source table, CTE, view/target table, or query output in column lineage.
type LineageNode struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"` // "source_table" | "cte" | "target" | "output"
	Columns []string `json:"columns"`
}

// LineageEdge traces one column dependency from a source node to a downstream node.
type LineageEdge struct {
	SourceNode   string `json:"sourceNode"`
	SourceColumn string `json:"sourceColumn"`
	TargetNode   string `json:"targetNode"`
	TargetColumn string `json:"targetColumn"`
	Expression   string `json:"expression"`
	Transform    string `json:"transform"` // "direct" | "alias" | "expression" | "aggregate"
}

// LineageGraph captures the complete column-level lineage of a SQL query.
type LineageGraph struct {
	TargetObject string        `json:"targetObject,omitempty"`
	Nodes        []LineageNode `json:"nodes"`
	Edges        []LineageEdge `json:"edges"`
}

// PinnedItem stores a user-pinned table, view, or object in the sidebar.
type PinnedItem struct {
	ID           string    `json:"id"`
	ConnectionID string    `json:"connectionId"`
	Database     string    `json:"database,omitempty"`
	Schema       string    `json:"schema,omitempty"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"` // "table" | "view" | "object"
	PinnedAt     time.Time `json:"pinnedAt"`
}

// NamespaceDDLRequest creates or drops a database or schema.
type NamespaceDDLRequest struct {
	ConnectionID string `json:"connectionId"`
	Database     string `json:"database,omitempty"`
	Schema       string `json:"schema,omitempty"`
	Action       string `json:"action"` // "create_database" | "drop_database" | "create_schema" | "drop_schema"
	Name         string `json:"name"`
}

// SSHConfigHost represents one discovered Host entry parsed from ~/.ssh/config.
type SSHConfigHost struct {
	Alias        string `json:"alias"`
	HostName     string `json:"hostName"`
	Port         int    `json:"port"`
	User         string `json:"user,omitempty"`
	IdentityFile string `json:"identityFile,omitempty"`
	ProxyJump    string `json:"proxyJump,omitempty"`
}

// ExternalImportResult summarizes profiles imported from DBeaver or Navicat.
type ExternalImportResult struct {
	Format      string             `json:"format"` // "dbeaver" | "navicat"
	Imported    int                `json:"imported"`
	Connections []ConnectionConfig `json:"connections"`
	Warnings    []string           `json:"warnings,omitempty"`
}

// VaultImportResult summarizes items restored from an encrypted .tawonvault bundle.
type VaultImportResult struct {
	ConnectionsImported int  `json:"connectionsImported"`
	SnippetsImported    int  `json:"snippetsImported"`
	SettingsRestored    bool `json:"settingsRestored"`
}

// RedisCommandResult returns formatted output from an interactive Redis console command.
type RedisCommandResult struct {
	Command    string `json:"command"`
	Output     string `json:"output"`
	DurationMs int64  `json:"durationMs"`
}

// RedisPubSubMessage captures one message observed on a Redis Pub/Sub channel.
type RedisPubSubMessage struct {
	Channel    string `json:"channel"`
	Payload    string `json:"payload"`
	ReceivedAt string `json:"receivedAt"`
}

// TaskEntry records a background or batch data operation in persistent task_history.
type TaskEntry struct {
	ID           string    `json:"id"`
	Kind         string    `json:"kind"` // "backup_schedule" | "dump" | "restore" | "sql_folder" | "export" | "import"
	Title        string    `json:"title"`
	ConnectionID string    `json:"connectionId,omitempty"`
	Status       string    `json:"status"` // "running" | "completed" | "failed"
	Progress     int       `json:"progress"`
	Summary      string    `json:"summary,omitempty"`
	OutputPath   string    `json:"outputPath,omitempty"`
	Error        string    `json:"error,omitempty"`
	DurationMs   int64     `json:"durationMs"`
	StartedAt    time.Time `json:"startedAt"`
	CompletedAt  time.Time `json:"completedAt,omitempty"`
}

// BackupSchedule configures a local recurring database backup with automatic retention pruning.
type BackupSchedule struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	ConnectionID    string    `json:"connectionId"`
	Database        string    `json:"database,omitempty"`
	Schema          string    `json:"schema,omitempty"`
	OutputDir       string    `json:"outputDir"`
	IntervalMinutes int       `json:"intervalMinutes"`
	RetentionCount  int       `json:"retentionCount"`
	Gzip            bool      `json:"gzip"`
	IncludeDDL      bool      `json:"includeDdl"`
	IncludeData     bool      `json:"includeData"`
	Enabled         bool      `json:"enabled"`
	LastRunAt       time.Time `json:"lastRunAt,omitempty"`
	LastStatus      string    `json:"lastStatus,omitempty"`
	LastOutputPath  string    `json:"lastOutputPath,omitempty"`
	LastError       string    `json:"lastError,omitempty"`
}

// SQLFileEntry describes one .sql script discovered inside a local project directory.
type SQLFileEntry struct {
	Path         string `json:"path"`
	RelativePath string `json:"relativePath"`
	SizeBytes    int64  `json:"sizeBytes"`
	ModifiedAt   string `json:"modifiedAt"`
}

// SQLFolderBatchRequest executes an ordered list of local .sql files against a target database.
type SQLFolderBatchRequest struct {
	ConnectionID string   `json:"connectionId"`
	Database     string   `json:"database,omitempty"`
	Schema       string   `json:"schema,omitempty"`
	FilePaths    []string `json:"filePaths"`
	StopOnError  bool     `json:"stopOnError"`
}

// SQLFolderFileResult summarizes execution of one .sql file in a batch.
type SQLFolderFileResult struct {
	FilePath           string `json:"filePath"`
	FileName           string `json:"fileName"`
	OK                 bool   `json:"ok"`
	ExecutedStatements int    `json:"executedStatements"`
	DurationMs         int64  `json:"durationMs"`
	Error              string `json:"error,omitempty"`
}

// SQLFolderBatchResult summarizes a multi-file .sql folder execution run.
type SQLFolderBatchResult struct {
	TotalFiles      int                   `json:"totalFiles"`
	SucceededFiles  int                   `json:"succeededFiles"`
	FailedFiles     int                   `json:"failedFiles"`
	TotalStatements int                   `json:"totalStatements"`
	DurationMs      int64                 `json:"durationMs"`
	Files           []SQLFolderFileResult `json:"files"`
}
