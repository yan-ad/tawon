import Foundation

public enum EngineKind: String, Codable, Sendable, CaseIterable, Identifiable {
    case postgres
    case mysql
    case sqlite
    case sqlserver
    case clickhouse
    case oracle
    case elasticsearch
    case redis
    case mongodb
    case cockroachdb
    case redshift
    case questdb
    case tidb
    case starrocks
    case dolt
    case trino
    case libsql
    case d1
    case meilisearch
    case qdrant
    case influxdb
    case couchdb

    public var id: String { rawValue }

    public var symbolName: String {
        switch self {
        case .postgres: return "cylinder.split.1x2.fill"
        case .mysql: return "cylinder.fill"
        case .sqlite: return "doc.text.fill"
        case .sqlserver: return "server.rack"
        case .clickhouse: return "bolt.horizontal.fill"
        case .oracle: return "cylinder.split.1x2"
        case .elasticsearch: return "magnifyingglass.circle.fill"
        case .redis: return "memorychip.fill"
        case .mongodb: return "leaf.fill"
        case .cockroachdb, .tidb: return "circle.hexagongrid.fill"
        case .redshift, .starrocks, .trino: return "chart.bar.fill"
        case .questdb, .influxdb: return "waveform.path.ecg"
        case .dolt: return "arrow.triangle.branch"
        case .libsql: return "doc.text.fill"
        case .d1: return "cloud.fill"
        case .meilisearch: return "magnifyingglass.circle.fill"
        case .qdrant: return "point.3.connected.trianglepath.dotted"
        case .couchdb: return "doc.on.doc.fill"
        }
    }

    public var usesSQL: Bool {
        switch self {
        case .redis, .mongodb, .elasticsearch, .couchdb, .meilisearch, .qdrant, .influxdb: return false
        default: return true
        }
    }

    /// A first query for `table` in the language of the new non-SQL engines, or nil to use SELECT.
    public func starterQuery(database: String, table: String) -> String? {
        func quoted(_ text: String) -> String {
            let escaped = text.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"")
            return "\"\(escaped)\""
        }
        switch self {
        case .couchdb: return "{\"selector\": {}, \"limit\": 100}\n"
        case .meilisearch: return "{\"index\": \(quoted(table)), \"q\": \"\", \"limit\": 100}\n"
        case .qdrant: return "{\"collection\": \(quoted(table)), \"limit\": 100}\n"
        case .influxdb:
            return "from(bucket: \(quoted(database)))\n  |> range(start: -1h)\n  |> filter(fn: (r) => r._measurement == \(quoted(table)))\n"
        default: return nil
        }
    }

    /// Engines reached over HTTP, where a base URL can replace host and port.
    public var usesHTTP: Bool {
        switch self {
        case .elasticsearch, .trino, .libsql, .d1, .meilisearch, .qdrant, .influxdb, .couchdb: return true
        default: return false
        }
    }
}

public enum EnvironmentTag: String, Codable, Sendable, CaseIterable, Identifiable {
    case development
    case staging
    case production

    public var id: String { rawValue }

    public var label: String {
        switch self {
        case .development: return "Dev"
        case .staging: return "Staging"
        case .production: return "Prod"
        }
    }
}

public struct Capabilities: Codable, Sendable, Hashable {
    public let sql: Bool
    public let schemas: Bool
    public let transactions: Bool
    public let inlineEdit: Bool
    public let explainPlan: Bool
    public let ddl: Bool
    public let fileBased: Bool
    public let keyValueBrowser: Bool
    public let documentBrowser: Bool
    public let transactionalDdl: Bool
    public let supportsSshTunnel: Bool
    public let supportsTls: Bool
    public let requiresDatabaseName: Bool
}

public struct EngineSpec: Codable, Sendable, Identifiable, Hashable {
    public let kind: EngineKind
    public let label: String
    public let category: String
    public let defaultPort: Int
    public let defaultUser: String?
    public let defaultDatabase: String?
    public let queryLanguage: String
    public let accentHex: String
    public let capabilities: Capabilities

    public var id: EngineKind { kind }
}

/// Decodes to nil instead of failing the whole list when one element is not understood.
struct Lenient<Value: Decodable & Sendable>: Decodable, Sendable {
    let value: Value?

    init(from decoder: any Decoder) throws {
        value = try? Value(from: decoder)
    }
}

public struct SSHConfig: Codable, Sendable, Hashable {
    public var enabled: Bool = false
    public var host: String = ""
    public var port: Int = 22
    public var username: String = ""
    public var authMethod: String = "key"
    public var password: String?
    public var privateKeyPath: String = "~/.ssh/id_ed25519"
    public var passphrase: String?
    public var jumpHost: String?
    public var jumpPort: Int?
    public var jumpUsername: String?
}

public struct TLSConfig: Codable, Sendable, Hashable {
    public var enabled: Bool = false
    public var mode: String = "prefer"
    public var caCertPath: String?
    public var clientCertPath: String?
    public var clientKeyPath: String?
    public var skipVerify: Bool = false
}

public struct ConnectionConfig: Codable, Sendable, Identifiable, Hashable {
    public var id: String
    public var name: String
    public var engine: EngineKind
    public var host: String?
    public var port: Int?
    public var database: String?
    public var username: String?
    public var password: String?
    public var filePath: String?
    public var uri: String?
    public var colorHex: String?
    public var folder: String?
    public var environment: EnvironmentTag?
    public var readOnly: Bool?
    public var options: [String: String]?
    public var ssh: SSHConfig?
    public var tls: TLSConfig?

    public init(
        id: String = UUID().uuidString,
        name: String,
        engine: EngineKind,
        host: String? = "127.0.0.1",
        port: Int? = nil,
        database: String? = nil,
        username: String? = nil,
        password: String? = nil,
        filePath: String? = nil,
        uri: String? = nil,
        colorHex: String? = nil,
        folder: String? = nil,
        environment: EnvironmentTag? = .development,
        readOnly: Bool? = false,
        options: [String: String]? = nil,
        ssh: SSHConfig? = nil,
        tls: TLSConfig? = nil
    ) {
        self.id = id
        self.name = name
        self.engine = engine
        self.host = host
        self.port = port
        self.database = database
        self.username = username
        self.password = password
        self.filePath = filePath
        self.uri = uri
        self.colorHex = colorHex
        self.folder = folder
        self.environment = environment
        self.readOnly = readOnly
        self.options = options
        self.ssh = ssh
        self.tls = tls
    }
}

public struct ConnectionTestResult: Codable, Sendable {
    public let ok: Bool
    public let latencyMs: Int64
    public let serverVersion: String?
    public let message: String?
}

public struct DatabaseInfo: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let sizeBytes: Int64?
    public let charset: String?
    public let comment: String?
    public var id: String { name }
}

public struct SchemaInfo: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let comment: String?
    public var id: String { name }
}

public struct TableInfo: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let schema: String?
    public let tableType: String
    public let estimatedRows: Int64?
    public let comment: String?
    public var id: String { "\(schema ?? "").\(name)" }
}

public struct ColumnInfo: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let dataType: String
    public let nullable: Bool
    public let primaryKey: Bool
    public let autoIncrement: Bool?
    public let defaultValue: String?
    public let comment: String?
    public let ordinalPosition: Int
    public var id: String { name }
}

public struct IndexInfo: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let columns: [String]?
    public let unique: Bool
    public let primary: Bool
    public let type: String?
    public var id: String { name }
}

public struct ForeignKeyInfo: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let columns: [String]?
    public let referencedSchema: String?
    public let referencedTable: String
    public let referencedColumns: [String]?
    public let onUpdate: String?
    public let onDelete: String?
    public var id: String { name }
}

public struct TableStructure: Codable, Sendable, Hashable {
    public let database: String?
    public let schema: String?
    public let table: String
    public let columns: [ColumnInfo]
    public let indexes: [IndexInfo]
    public let foreignKeys: [ForeignKeyInfo]
    public let ddl: String?
}

public enum CellKind: String, Codable, Sendable, Hashable {
    case null
    case bool
    case int
    case float
    case string
    case bytes
    case json
    case timestamp
}

public enum JSONValue: Codable, Sendable, Hashable {
    case null
    case bool(Bool)
    case int(Int64)
    case double(Double)
    case string(String)
    case array([JSONValue])
    case object([String: JSONValue])

    public init(from decoder: Decoder) throws {
        let container = try decoder.singleValueContainer()
        if container.decodeNil() {
            self = .null
        } else if let b = try? container.decode(Bool.self) {
            self = .bool(b)
        } else if let i = try? container.decode(Int64.self) {
            self = .int(i)
        } else if let d = try? container.decode(Double.self) {
            self = .double(d)
        } else if let s = try? container.decode(String.self) {
            self = .string(s)
        } else if let a = try? container.decode([JSONValue].self) {
            self = .array(a)
        } else if let o = try? container.decode([String: JSONValue].self) {
            self = .object(o)
        } else {
            self = .null
        }
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.singleValueContainer()
        switch self {
        case .null: try container.encodeNil()
        case .bool(let b): try container.encode(b)
        case .int(let i): try container.encode(i)
        case .double(let d): try container.encode(d)
        case .string(let s): try container.encode(s)
        case .array(let a): try container.encode(a)
        case .object(let o): try container.encode(o)
        }
    }
}

public struct CellValue: Codable, Sendable, Hashable {
    public let kind: CellKind
    public let display: String
    public let raw: JSONValue?

    public init(kind: CellKind, display: String, raw: JSONValue? = nil) {
        self.kind = kind
        self.display = display
        self.raw = raw
    }
}

public struct ColumnMeta: Codable, Sendable, Hashable {
    public let name: String
    public let dataType: String
    public let nullable: Bool
    public let primaryKey: Bool?
    public let table: String?
    public let schema: String?
}

public struct EditTarget: Codable, Sendable, Hashable {
    public let database: String?
    public let schema: String?
    public let table: String
    public let primaryKeyColumns: [String]
}

public struct QueryRequest: Codable, Sendable {
    public var requestId: String?
    public var tabId: String?
    public var connectionId: String
    public var database: String?
    public var schema: String?
    public var sql: String
    public var limit: Int?
    public var offset: Int?
    public var confirmDanger: Bool?
}

public struct QueryResult: Codable, Sendable, Hashable {
    public let columns: [ColumnMeta]
    public let rows: [[CellValue]]
    public let rowCount: Int
    public let affectedRows: Int64
    public let hasMore: Bool
    public let durationMs: Int64
    public let executedSql: String
    public let statementRisk: String
    public let editable: Bool
    public let editTarget: EditTarget?
    public let warnings: [String]?
}

public struct TableDataRequest: Codable, Sendable {
    public var requestId: String?
    public var connectionId: String
    public var database: String?
    public var schema: String?
    public var table: String
    public var whereClause: String?
    public var orderBy: String?
    public var limit: Int?
    public var offset: Int?
}

public struct RowMutation: Codable, Sendable, Hashable {
    public let kind: String // "insert" | "update" | "delete"
    public let primaryKey: [String: JSONValue]?
    public let values: [String: JSONValue]?
}

public struct MutationBatchRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let table: String
    public let mutations: [RowMutation]
    public let dryRun: Bool
}

public struct MutationBatchResult: Codable, Sendable {
    public let statements: [String]
    public let appliedCount: Int
    public let affectedRows: Int64
    public let durationMs: Int64
}

public struct StatementSpan: Codable, Sendable {
    public let sql: String
    public let startOffset: Int
    public let endOffset: Int
}

public struct HistoryEntry: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let connectionId: String
    public let database: String?
    public let sql: String
    public let durationMs: Int64
    public let rowCount: Int
    public let error: String?
    public let executedAt: String
}

public struct CompletionCatalog: Codable, Sendable, Hashable {
    public let schemas: [String]
    public let tables: [TableInfo]
    public let columns: [String: [String]]
}

public struct SavedQuery: Codable, Sendable, Identifiable, Hashable {
    public var id: String
    public var connectionId: String?
    public var name: String
    public var folder: String?
    public var sql: String
    public var updatedAt: String?

    public init(id: String = "", connectionId: String? = nil, name: String, folder: String? = nil, sql: String) {
        self.id = id
        self.connectionId = connectionId
        self.name = name
        self.folder = folder
        self.sql = sql
        self.updatedAt = nil
    }
}

public struct TxStatus: Codable, Sendable, Hashable {
    public let tabId: String
    public let active: Bool
    public let statementCount: Int
}

public struct ScriptStatementResult: Codable, Sendable, Identifiable, Hashable {
    public let index: Int
    public let sql: String
    public let result: QueryResult?
    public let error: String?
    public let durationMs: Int64
    public var id: Int { index }
}

public struct ScriptResult: Codable, Sendable, Hashable {
    public let statements: [ScriptStatementResult]
    public let totalDurationMs: Int64
    public let failedIndex: Int?
}

public struct ExplainNode: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let operation: String
    public let target: String?
    public let detail: String?
    public let cost: Double?
    public let rows: Int64?
    public let children: [ExplainNode]?
}

public struct ExplainResult: Codable, Sendable, Hashable {
    public let engine: EngineKind
    public let sql: String
    public let nodes: [ExplainNode]
    public let rawText: String
    public let durationMs: Int64
}

public struct ERTableNode: Codable, Sendable, Identifiable, Hashable {
    public let schema: String?
    public let table: String
    public let columns: [ColumnInfo]
    public var x: Double
    public var y: Double
    public var id: String { "\(schema ?? "").\(table)" }
}

public struct ERRelationEdge: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let name: String
    public let sourceSchema: String?
    public let sourceTable: String
    public let sourceColumns: [String]?
    public let targetSchema: String?
    public let targetTable: String
    public let targetColumns: [String]?
    public let onDelete: String?
    public let onUpdate: String?
}

public struct ERDiagram: Codable, Sendable, Hashable {
    public let database: String?
    public let schema: String?
    public var nodes: [ERTableNode]
    public let edges: [ERRelationEdge]
}

public struct SchemaDiffTarget: Codable, Sendable, Hashable {
    public var connectionId: String
    public var database: String?
    public var schema: String?
}

public struct SchemaDiffRequest: Codable, Sendable {
    public let source: SchemaDiffTarget
    public let target: SchemaDiffTarget
}

public struct ColumnDiffEntry: Codable, Sendable, Identifiable, Hashable {
    public let columnName: String
    public let change: String
    public let sourceType: String?
    public let targetType: String?
    public let detail: String?
    public var id: String { "\(columnName)-\(change)" }
}

public struct TableDiffEntry: Codable, Sendable, Identifiable, Hashable {
    public let tableName: String
    public let change: String
    public let columnDiffs: [ColumnDiffEntry]?
    public let migrationSql: [String]?
    public var id: String { tableName }
}

public struct SchemaDiffResult: Codable, Sendable, Hashable {
    public let sourceEngine: EngineKind
    public let targetEngine: EngineKind
    public let tables: [TableDiffEntry]
    public let migrationSql: [String]
    public let summary: String
}

public struct ObjectSearchHit: Codable, Sendable, Identifiable, Hashable {
    public let connectionId: String
    public let connectionName: String
    public let database: String?
    public let schema: String?
    public let table: String
    public let column: String?
    public let kind: String
    public var id: String { "\(connectionId)|\(database ?? "")|\(schema ?? "")|\(table)|\(column ?? "")" }
}

public struct DatabaseObject: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let schema: String?
    public let objectType: String
    public let tableName: String?
    public let definition: String?
    public var id: String { "\(objectType)|\(schema ?? "")|\(name)" }
}

public struct TableDesignChange: Codable, Sendable, Hashable {
    public var action: String
    public var column: ColumnInfo?
    public var columnName: String?
    public var newName: String?
    public var indexName: String?
    public var indexColumns: [String]?
    public var unique: Bool?
}

public struct TableDesignRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let table: String
    public let createNew: Bool
    public let newColumns: [ColumnInfo]?
    public let changes: [TableDesignChange]?
    public let dryRun: Bool
}

public struct TableDesignResult: Codable, Sendable {
    public let statements: [String]
    public let applied: Bool
    public let durationMs: Int64
}

public struct CSVImportRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let table: String
    public let filePath: String
    public let hasHeader: Bool
    public let createTable: Bool
}

public struct CSVImportResult: Codable, Sendable {
    public let insertedRows: Int64
    public let durationMs: Int64
    public let createdTable: Bool
    public let table: String
}

public struct DataTransferRequest: Codable, Sendable {
    public let source: SchemaDiffTarget
    public let sourceTable: String
    public let target: SchemaDiffTarget
    public let targetTable: String
    public let createIfNeeded: Bool
    public let truncateTarget: Bool
    public let limit: Int
}

public struct DataTransferResult: Codable, Sendable {
    public let transferredRows: Int64
    public let durationMs: Int64
    public let createdTable: Bool
}

public struct DataCompareRequest: Codable, Sendable {
    public let source: SchemaDiffTarget
    public let sourceTable: String
    public let target: SchemaDiffTarget
    public let targetTable: String
    public let limit: Int
}

public struct RowDiffEntry: Codable, Sendable, Identifiable, Hashable {
    public let keyDisplay: String
    public let change: String
    public let changedColumns: [String: String]?
    public var id: String { "\(change)|\(keyDisplay)" }
}

public struct DataCompareResult: Codable, Sendable {
    public let onlyInSource: Int
    public let onlyInTarget: Int
    public let modified: Int
    public let identical: Int
    public let rows: [RowDiffEntry]
    public let syncSql: [String]
    public let summary: String
}

public struct RedisKeySummary: Codable, Sendable, Identifiable, Hashable {
    public let key: String
    public let keyType: String
    public let ttlSeconds: Int64
    public var id: String { key }
}

public struct RedisKeyDetail: Codable, Sendable, Hashable {
    public let key: String
    public let keyType: String
    public let ttlSeconds: Int64
    public let stringVal: String?
    public let hashVal: [String: String]?
    public let listVal: [String]?
}

public struct SavedTabState: Codable, Sendable, Hashable {
    public let id: String
    public let kind: String
    public let title: String
    public let connectionId: String?
    public let database: String?
    public let schema: String?
    public let table: String?
    public let sqlText: String?
    public let whereClause: String?
    public let orderBy: String?
    public let isSelected: Bool?
    public let position: Int
}

public struct DumpDatabaseRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let tables: [String]?
    public let outputPath: String
    public let includeDdl: Bool
    public let includeData: Bool
    public let gzip: Bool
    public let maxRowsPerTable: Int?
}

public struct DumpDatabaseResult: Codable, Sendable {
    public let outputPath: String
    public let tableCount: Int
    public let rowCount: Int64
    public let bytesWritten: Int64
    public let durationMs: Int64
}

public struct ServerProcessInfo: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let user: String?
    public let host: String?
    public let database: String?
    public let state: String?
    public let durationMs: Int64?
    public let query: String?
}

public struct ServerMonitorSnapshot: Codable, Sendable, Hashable {
    public let engine: EngineKind
    public let serverVersion: String?
    public let metrics: [String: String]
    public let processes: [ServerProcessInfo]
    public let capturedAt: String
}

public struct MongoDocument: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let json: String
}

public struct FilePreviewRequest: Codable, Sendable {
    public let filePath: String
}

public struct FilePreviewResult: Codable, Sendable {
    public let connection: ConnectionConfig
    public let tableName: String
    public let rowCount: Int64
    public let initialSql: String
}

public struct MockDataRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let table: String
    public let rowCount: Int
    public let seed: Int64?
    public let dryRun: Bool
}

public struct MockDataResult: Codable, Sendable {
    public let table: String
    public let insertedRows: Int64
    public let previewSql: [String]?
    public let durationMs: Int64
    public let referencedFks: Int
}

public struct VisualQueryColumn: Codable, Sendable, Identifiable, Hashable {
    public var table: String
    public var column: String
    public var aggregate: String?
    public var alias: String?
    public var id: String { "\(table).\(column).\(aggregate ?? "").\(alias ?? "")" }

    public init(table: String, column: String, aggregate: String? = nil, alias: String? = nil) {
        self.table = table
        self.column = column
        self.aggregate = aggregate
        self.alias = alias
    }
}

public struct VisualQueryJoin: Codable, Sendable, Identifiable, Hashable {
    public var joinType: String
    public var leftTable: String
    public var leftColumn: String
    public var rightTable: String
    public var rightColumn: String
    public var id: String { "\(joinType)|\(leftTable).\(leftColumn)=\(rightTable).\(rightColumn)" }

    public init(joinType: String = "LEFT", leftTable: String, leftColumn: String, rightTable: String, rightColumn: String) {
        self.joinType = joinType
        self.leftTable = leftTable
        self.leftColumn = leftColumn
        self.rightTable = rightTable
        self.rightColumn = rightColumn
    }
}

public struct VisualQueryFilter: Codable, Sendable, Identifiable, Hashable {
    public var connector: String
    public var table: String
    public var column: String
    public var operatorName: String
    public var value: String
    public var id: String { "\(connector)|\(table).\(column)|\(operatorName)|\(value)" }

    enum CodingKeys: String, CodingKey {
        case connector, table, column
        case operatorName = "operator"
        case value
    }

    public init(connector: String = "AND", table: String, column: String, operatorName: String = "=", value: String = "") {
        self.connector = connector
        self.table = table
        self.column = column
        self.operatorName = operatorName
        self.value = value
    }
}

public struct VisualQueryOrder: Codable, Sendable, Identifiable, Hashable {
    public var table: String
    public var column: String
    public var direction: String
    public var id: String { "\(table).\(column).\(direction)" }

    public init(table: String, column: String, direction: String = "ASC") {
        self.table = table
        self.column = column
        self.direction = direction
    }
}

public struct VisualQuerySpec: Codable, Sendable {
    public var connectionId: String
    public var database: String?
    public var schema: String?
    public var baseTable: String
    public var distinct: Bool
    public var columns: [VisualQueryColumn]
    public var joins: [VisualQueryJoin]
    public var filters: [VisualQueryFilter]
    public var groupBy: [String]
    public var orders: [VisualQueryOrder]
    public var limit: Int
}

public struct VisualQueryResult: Codable, Sendable {
    public let sql: String
}

public struct QueryParameter: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let syntax: String
    public var id: String { name }
}

public struct SubstituteParamsRequest: Codable, Sendable {
    public let connectionId: String?
    public let sql: String
    public let values: [String: String]
}

public struct SubstituteParamsResult: Codable, Sendable {
    public let sql: String
}

public struct ExportQueryRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let table: String?
    public let sql: String
    public let format: String
    public let outputPath: String
    public let limit: Int?
}

public struct ExportQueryResult: Codable, Sendable {
    public let outputPath: String
    public let format: String
    public let rowCount: Int
    public let bytesWritten: Int64
    public let durationMs: Int64
}

public struct TableStats: Codable, Sendable, Hashable {
    public let table: String
    public let exactRows: Int64
    public let columnCount: Int
    public let indexCount: Int
    public let fkCount: Int
}

public struct BenchmarkRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let sql: String
    public let compareSql: String?
    public let iterations: Int
    public let warmup: Int
    public let limit: Int?
}

public struct BenchmarkStats: Codable, Sendable, Hashable {
    public let sql: String
    public let iterations: Int
    public let rowCount: Int
    public let minMs: Double
    public let maxMs: Double
    public let avgMs: Double
    public let p50Ms: Double
    public let p95Ms: Double
    public let totalMs: Double
    public let runsMs: [Double]
}

public struct BenchmarkResult: Codable, Sendable, Hashable {
    public let primary: BenchmarkStats
    public let comparison: BenchmarkStats?
    public let speedupPercent: Double?
    public let winner: String?
}

public struct AuditEntry: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let connectionId: String
    public let connectionName: String
    public let environment: EnvironmentTag?
    public let action: String
    public let database: String?
    public let summary: String
    public let affectedRows: Int64
    public let durationMs: Int64
    public let status: String
    public let error: String?
    public let createdAt: String
}

public struct MaintenanceRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let table: String?
    public let action: String
}

public struct MaintenanceResult: Codable, Sendable, Hashable {
    public let action: String
    public let executedSql: String
    public let output: String
    public let durationMs: Int64
}

public struct LintIssue: Codable, Sendable, Identifiable, Hashable {
    public let severity: String // "error" | "warning" | "info"
    public let code: String
    public let message: String
    public let line: Int
    public var id: String { "\(line)|\(code)|\(message)" }
}

public struct DatabaseUser: Codable, Sendable, Identifiable, Hashable {
    public let name: String
    public let roles: [String]?
    public let superuser: Bool
    public let canLogin: Bool
    public let detail: String?
    public var id: String { name }
}

public struct SchemaDocRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let format: String
    public let outputPath: String?
}

public struct SchemaDocResult: Codable, Sendable {
    public let format: String
    public let content: String
    public let tableCount: Int
    public let outputPath: String?
    public let durationMs: Int64
}

public struct TableRelationLink: Codable, Sendable, Identifiable, Hashable {
    public let direction: String // "outgoing" | "incoming"
    public let localColumn: String
    public let targetSchema: String?
    public let targetTable: String
    public let targetColumn: String
    public let constraint: String?
    public var id: String { "\(direction)|\(localColumn)|\(targetTable).\(targetColumn)" }
}

public struct RestoreDatabaseRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let filePath: String
    public let stopOnError: Bool
}

public struct RestoreDatabaseResult: Codable, Sendable {
    public let filePath: String
    public let executedStatements: Int
    public let failedStatements: Int
    public let errors: [String]?
    public let durationMs: Int64
}

public struct WorkspaceSettings: Codable, Sendable, Hashable {
    public var editorFontSize: Int
    public var editorTabSize: Int
    public var defaultRowLimit: Int
    public var queryTimeoutSeconds: Int
    public var nullDisplayLabel: String
    public var autoFormatBeforeSave: Bool
    public var confirmDestructive: Bool
    public var safeWritePolicy: String // "read_only" | "safe_write" | "high_risk_write"

    public static let `default` = WorkspaceSettings(
        editorFontSize: 13,
        editorTabSize: 2,
        defaultRowLimit: 500,
        queryTimeoutSeconds: 30,
        nullDisplayLabel: "NULL",
        autoFormatBeforeSave: false,
        confirmDestructive: true,
        safeWritePolicy: "safe_write"
    )
}

public struct DuplicateTableRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let sourceTable: String
    public let targetTable: String
    public let copyData: Bool
}

public struct DuplicateTableResult: Codable, Sendable {
    public let sourceTable: String
    public let targetTable: String
    public let copiedRows: Int64
    public let durationMs: Int64
}

public struct RenameTableRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let oldName: String
    public let newName: String
}

public struct LineageNode: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let label: String
    public let kind: String // "source_table" | "cte" | "target" | "output"
    public let columns: [String]
}

public struct LineageEdge: Codable, Sendable, Identifiable, Hashable {
    public let sourceNode: String
    public let sourceColumn: String
    public let targetNode: String
    public let targetColumn: String
    public let expression: String
    public let transform: String // "direct" | "alias" | "expression" | "aggregate"
    public var id: String { "\(sourceNode).\(sourceColumn)->\(targetNode).\(targetColumn)" }
}

public struct LineageGraph: Codable, Sendable, Hashable {
    public let targetObject: String?
    public let nodes: [LineageNode]
    public let edges: [LineageEdge]
}

public struct PinnedItem: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let name: String
    public let kind: String
    public let pinnedAt: String?
}

public struct NamespaceDDLRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let action: String // "create_database" | "drop_database" | "create_schema" | "drop_schema"
    public let name: String
}

public struct SSHConfigHost: Codable, Sendable, Identifiable, Hashable {
    public let alias: String
    public let hostName: String
    public let port: Int
    public let user: String?
    public let identityFile: String?
    public let proxyJump: String?
    public var id: String { alias }
}

public struct ExternalImportResult: Codable, Sendable {
    public let format: String
    public let imported: Int
    public let connections: [ConnectionConfig]
    public let warnings: [String]?
}

public struct VaultImportResult: Codable, Sendable {
    public let connectionsImported: Int
    public let snippetsImported: Int
    public let settingsRestored: Bool
}

public struct RedisCommandResult: Codable, Sendable {
    public let command: String
    public let output: String
    public let durationMs: Int64
}

public struct RedisPubSubMessage: Codable, Sendable, Identifiable, Hashable {
    public let channel: String
    public let payload: String
    public let receivedAt: String
    public var id: String { "\(receivedAt)|\(channel)|\(payload)" }
}

public struct TaskEntry: Codable, Sendable, Identifiable, Hashable {
    public let id: String
    public let kind: String
    public let title: String
    public let connectionId: String?
    public let status: String
    public let progress: Int
    public let summary: String?
    public let outputPath: String?
    public let error: String?
    public let durationMs: Int64
    public let startedAt: String
    public let completedAt: String?
}

public struct BackupSchedule: Codable, Sendable, Identifiable, Hashable {
    public var id: String
    public var name: String
    public var connectionId: String
    public var database: String?
    public var schema: String?
    public var outputDir: String
    public var intervalMinutes: Int
    public var retentionCount: Int
    public var gzip: Bool
    public var includeDdl: Bool
    public var includeData: Bool
    public var enabled: Bool
    public var lastRunAt: String?
    public var lastStatus: String?
    public var lastOutputPath: String?
    public var lastError: String?
}

public struct SQLFileEntry: Codable, Sendable, Identifiable, Hashable {
    public let path: String
    public let relativePath: String
    public let sizeBytes: Int64
    public let modifiedAt: String
    public var id: String { path }
}

public struct SQLFolderBatchRequest: Codable, Sendable {
    public let connectionId: String
    public let database: String?
    public let schema: String?
    public let filePaths: [String]
    public let stopOnError: Bool
}

public struct SQLFolderFileResult: Codable, Sendable, Identifiable, Hashable {
    public let filePath: String
    public let fileName: String
    public let ok: Bool
    public let executedStatements: Int
    public let durationMs: Int64
    public let error: String?
    public var id: String { filePath }
}

public struct SQLFolderBatchResult: Codable, Sendable {
    public let totalFiles: Int
    public let succeededFiles: Int
    public let failedFiles: Int
    public let totalStatements: Int
    public let durationMs: Int64
    public let files: [SQLFolderFileResult]
}
