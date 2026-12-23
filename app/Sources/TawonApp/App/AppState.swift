import Foundation
import Observation
import SwiftUI

public enum WorkspaceTabKind: String, Sendable {
    case queryConsole
    case tableData
    case tableStructure
    case erDiagram
    case redisBrowser
    case serverMonitor
    case mongoBrowser
    case queryBuilder
}

/// What the lower pane of a query tab shows.
enum ResultViewMode: String, CaseIterable {
    case grid, summary, chart, messages, explain
}

enum RightPanel: String, CaseIterable {
    case sqlLibrary, sqlFiles, history
}

enum ContextPicker {
    case connection, database, schema
}

/// Which part of the window last took focus. Decides what shared shortcuts such as ⌘D and ⌘E act on.
enum FocusArea {
    case sidebar, editor, grid
}

struct TableRef: Equatable {
    let connectionId: String
    let database: String
    let schema: String
    let table: String
}

public struct StagedCellEdit: Hashable, Sendable {
    public let rowIndex: Int
    public let columnIndex: Int
    public let columnName: String
    public let newValue: String? // nil = NULL
}

@MainActor
@Observable
public final class WorkspaceTab: Identifiable {
    public let id: UUID
    public var kind: WorkspaceTabKind
    public var title: String
    public var connectionId: String?
    public var database: String?
    public var schema: String?
    public var table: String?

    public var sqlText: String
    public var whereClause: String = ""
    public var orderBy: String = ""
    public var pageOffset: Int = 0
    public var pageLimit: Int = 100
    var totalRows: Int64?
    var isCountingRows = false
    public var txAutoCommit: Bool = true
    public var txActive: Bool = false
    public var txStatementCount: Int = 0
    public var isModified: Bool = false
    public var showResultsPane: Bool = false

    public var isRunning: Bool = false
    public var activeRequestId: String?
    public var result: QueryResult?
    public var scriptResults: [ScriptStatementResult] = []
    public var selectedScriptIndex: Int = 0
    public var explainResult: ExplainResult?
    var resultView: ResultViewMode = .grid
    public var showExplainView: Bool {
        get { resultView == .explain }
        set {
            if newValue { resultView = .explain } else if resultView == .explain { resultView = .grid }
        }
    }
    public var structure: TableStructure?
    public var erDiagram: ERDiagram?
    public var lintIssues: [LintIssue] = []
    public var pinnedBaselineResult: QueryResult?
    public var tableRelations: [TableRelationLink] = []
    public var errorMessage: String?

    public var stagedEdits: [String: StagedCellEdit] = [:] // "\(row):\(col)" -> edit
    public var stagedDeletes: Set<Int> = []
    public var stagedInserts: [[String: String]] = []
    public var previewStatements: [String] = []
    public var showSQLPreviewSheet: Bool = false
    public var selectedCell: (row: Int, col: Int)?
    var showCellInspector = false
    var showTransposed = false
    var autoRefreshSeconds = 0
    var hiddenColumns: Set<String> = []
    var openPicker: ContextPicker?
    var showGoToLine = false
    @ObservationIgnored weak var editor: SQLTextView?
    @ObservationIgnored var editorSelection: NSRange?

    /// The selection or the statement at the caret. Falls back to the whole text when no editor is on screen.
    var statementToRun: String {
        editor?.extractStatementAtSelection() ?? sqlText
    }

    public var totalStagedChanges: Int {
        stagedEdits.count + stagedDeletes.count + stagedInserts.count
    }

    public init(
        id: UUID = UUID(),
        kind: WorkspaceTabKind,
        title: String,
        connectionId: String? = nil,
        database: String? = nil,
        schema: String? = nil,
        table: String? = nil,
        sqlText: String = ""
    ) {
        self.id = id
        self.kind = kind
        self.title = title
        self.connectionId = connectionId
        self.database = database
        self.schema = schema
        self.table = table
        self.sqlText = sqlText
    }

    public func stageEdit(row: Int, col: Int, columnName: String, newValue: String?) {
        stagedEdits["\(row):\(col)"] = StagedCellEdit(
            rowIndex: row,
            columnIndex: col,
            columnName: columnName,
            newValue: newValue
        )
    }

    public func clearStagedEdits() {
        stagedEdits.removeAll()
        stagedDeletes.removeAll()
        stagedInserts.removeAll()
        previewStatements.removeAll()
    }
}

@MainActor
@Observable
public final class AppState {
    private let processManager = EngineProcessManager()
    private var rpc: RPCClient?

    public var engineReady: Bool = false
    public var engineError: String?

    public var engines: [EngineSpec] = []
    public var connections: [ConnectionConfig] = []
    public var connectedIDs: Set<String> = []
    var connectingIDs: Set<String> = []
    public var serverVersions: [String: String] = [:]

    public var databasesByConn: [String: [DatabaseInfo]] = [:]
    public var schemasByKey: [String: [SchemaInfo]] = [:]
    public var tablesByKey: [String: [TableInfo]] = [:]
    public var objectsByKey: [String: [DatabaseObject]] = [:]
    public var completionCatalogByConn: [String: CompletionCatalog] = [:]

    public var tabs: [WorkspaceTab] = []
    public var selectedTabID: UUID? {
        didSet {
            guard !isTravelingTabHistory, let selectedTabID, selectedTabID != oldValue else { return }
            if tabHistory.indices.contains(tabHistoryIndex + 1) { tabHistory.removeSubrange((tabHistoryIndex + 1)...) }
            tabHistory.append(selectedTabID)
            tabHistoryIndex = tabHistory.count - 1
        }
    }
    @ObservationIgnored private var tabHistory: [UUID] = []
    @ObservationIgnored private var tabHistoryIndex = -1
    @ObservationIgnored private var isTravelingTabHistory = false
    var closedTabs: [WorkspaceTab] = []

    var rightPanel: RightPanel? {
        didSet { if let rightPanel { lastRightPanel = rightPanel } }
    }
    private(set) var lastRightPanel = RightPanel.sqlLibrary
    var rightPanelWidth: CGFloat = 300
    var inspectorWidth: CGFloat = 280
    var focusArea: FocusArea = .editor
    var expandedNodes: Set<String> = []
    var collapsedFolders: Set<String> = []
    var emptyFolders: [String] = UserDefaults.standard.stringArray(forKey: "sidebar.emptyFolders") ?? [] {
        didSet { UserDefaults.standard.set(emptyFolders, forKey: "sidebar.emptyFolders") }
    }
    var selectedTable: TableRef?
    var sidebarScrollTarget: String?
    var focusSidebarSearch = false
    var sqlFolderPath: String? = UserDefaults.standard.string(forKey: "sqlFiles.folder") {
        didSet { UserDefaults.standard.set(sqlFolderPath, forKey: "sqlFiles.folder") }
    }
    var wrapsEditorLines: Bool = UserDefaults.standard.object(forKey: "editor.wrap") as? Bool ?? true {
        didSet { UserDefaults.standard.set(wrapsEditorLines, forKey: "editor.wrap") }
    }

    public var history: [HistoryEntry] = []
    public var savedQueries: [SavedQuery] = []
    public var showConnectionSheet: Bool = false
    public var editingConnection: ConnectionConfig?
    public var showCommandPalette: Bool = false
    public var showDriverManager: Bool = false
    public var showSchemaDiffSheet: Bool = false
    public var showDataStudioSheet: Bool = false
    public var showMCPSettingsSheet: Bool = false
    public var showAuditLogSheet: Bool = false
    public var showBenchmarkSheet: Bool = false
    public var showSchemaDocsSheet: Bool = false
    public var showSettingsSheet: Bool = false
    public var showLineageSheet: Bool = false
    public var showVaultImportSheet: Bool = false
    public var vaultSheetInitialVaultTab: Bool = false
    public var showBackupTasksSheet: Bool = false
    public var showSQLFolderSheet: Bool = false
    public var lineageSQL: String = ""
    public var workspaceSettings: WorkspaceSettings = .default
    public var pinnedItems: [PinnedItem] = []
    public var sshConfigHosts: [SSHConfigHost] = []
    public var taskEntries: [TaskEntry] = []
    public var backupSchedules: [BackupSchedule] = []
    public var createTableTarget: (connectionId: String, database: String, schema: String)?
    public var pendingTableClone: (action: String, connectionId: String, database: String, schema: String, table: String)?
    public var pendingNamespaceDDL: (action: String, connectionId: String, database: String, schema: String)?
    public var auditEntries: [AuditEntry] = []
    public var sidebarVisible: Bool = true
    public var sidebarWidth: CGFloat = 256
    public var selectedConnectionID: String?
    public var appearance: AppAppearance = AppAppearance(rawValue: UserDefaults.standard.string(forKey: "appearance") ?? "") ?? .system {
        didSet { UserDefaults.standard.set(appearance.rawValue, forKey: "appearance") }
    }
    /// Shown as a toast.
    public var statusMessage: String = ""

    // Production guard confirmation state
    public var pendingDangerConfirmation: (tab: WorkspaceTab, sql: String, message: String)?
    // Named SQL parameter prompt state (:param / {{param}})
    public var pendingQueryParams: (tab: WorkspaceTab, rawSQL: String, params: [QueryParameter])?
    // Guarded table maintenance confirmation (Truncate / Drop)
    public var pendingTableMaintenance: (action: String, connectionId: String, database: String, schema: String, table: String)?

    public var activeTab: WorkspaceTab? {
        tabs.first(where: { $0.id == selectedTabID })
    }

    public init() {}

    public func bootstrap() async {
        do {
            let client = try await processManager.start()
            self.rpc = client
            // Skips engines this build of the app has no case for, so a newer engine binary still starts.
            let listed: [Lenient<EngineSpec>] = try await client.callVoidParams(method: "engine.list")
            self.engines = listed.compactMap(\.value)
            self.connections = try await client.callVoidParams(method: "connection.list")
            self.history = try await client.call(
                method: "history.list",
                params: HistoryListParams(connectionId: "", limit: 100)
            )
            self.savedQueries = (try? await client.callVoidParams(method: "savedQuery.list")) ?? []
            if let loadedSettings: WorkspaceSettings = try? await client.callVoidParams(method: "settings.get") {
                self.workspaceSettings = loadedSettings
            }
            self.pinnedItems = (try? await client.callVoidParams(method: "pinned.list")) ?? []
            self.engineReady = true
            self.engineError = nil

            await restoreWorkspaceTabs()
            if let restored = activeTab, restored.kind == .tableData, restored.connectionId.map(isSafeToAutoConnect) == true {
                await reloadTableData(for: restored)
            }
        } catch {
            self.engineError = error.localizedDescription
            self.statusMessage = "Engine failed to start"
        }
    }

    /// Restoring a tab at launch may open a local file, never a network server the user has not asked for.
    private func isSafeToAutoConnect(_ connectionId: String) -> Bool {
        connection(for: connectionId)?.engine == .sqlite
    }

    public func shutdown() async {
        await saveWorkspaceTabsNow()
        await processManager.stop()
    }

    public func engineSpec(for kind: EngineKind) -> EngineSpec? {
        engines.first(where: { $0.kind == kind })
    }

    public func connection(for id: String?) -> ConnectionConfig? {
        guard let id else { return nil }
        return connections.first(where: { $0.id == id })
    }

    // MARK: - Connections

    public func saveConnection(_ config: ConnectionConfig) async {
        guard let rpc else { return }
        do {
            KeychainStore.persistSecrets(from: config)
            let saved: ConnectionConfig = try await rpc.call(method: "connection.save", params: config)
            if let idx = connections.firstIndex(where: { $0.id == saved.id }) {
                connections[idx] = saved
            } else {
                connections.append(saved)
                connections.sort { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
            }
            statusMessage = "Saved connection \(saved.name)"
        } catch {
            statusMessage = "Save failed: \(error.localizedDescription)"
        }
    }

    public func deleteConnection(_ config: ConnectionConfig) async {
        guard let rpc else { return }
        do {
            let _: DeleteResponse = try await rpc.call(method: "connection.delete", params: IDParam(id: config.id))
            KeychainStore.deleteAllSecrets(for: config.id)
            connections.removeAll { $0.id == config.id }
            connectedIDs.remove(config.id)
            databasesByConn.removeValue(forKey: config.id)
            statusMessage = "Deleted \(config.name)"
        } catch {
            statusMessage = "Delete failed: \(error.localizedDescription)"
        }
    }

    public func testConnection(_ config: ConnectionConfig) async -> ConnectionTestResult {
        guard let rpc else {
            return ConnectionTestResult(ok: false, latencyMs: 0, serverVersion: nil, message: "Engine not running")
        }
        let hydrated = KeychainStore.hydrateSecrets(into: config)
        do {
            return try await rpc.call(method: "connection.test", params: hydrated)
        } catch {
            return ConnectionTestResult(ok: false, latencyMs: 0, serverVersion: nil, message: error.localizedDescription)
        }
    }

    public func connect(_ config: ConnectionConfig) async {
        guard let rpc else { return }
        guard !connectingIDs.contains(config.id) else { return }
        connectingIDs.insert(config.id)
        defer { connectingIDs.remove(config.id) }
        let hydrated = KeychainStore.hydrateSecrets(into: config)
        do {
            let res: ConnectionTestResult = try await rpc.call(method: "connection.connect", params: hydrated)
            connectedIDs.insert(config.id)
            if let ver = res.serverVersion {
                serverVersions[config.id] = ver
            }
            await loadDatabases(for: config)
            await refreshCompletionCatalog(connectionId: config.id, database: config.database ?? "", schema: "")
        } catch {
            expandedNodes.remove(config.id)
            statusMessage = "Connecting to \(config.name) failed: \(error.localizedDescription)"
        }
    }

    public func disconnect(_ config: ConnectionConfig) async {
        guard let rpc else { return }
        _ = try? await rpc.call(
            method: "connection.disconnect",
            params: ConnectionIDParam(connectionId: config.id)
        ) as DisconnectResponse
        connectedIDs.remove(config.id)
        databasesByConn.removeValue(forKey: config.id)
        statusMessage = "Disconnected \(config.name)"
    }

    /// Creates a rich local SQLite sample database so users can test every IDE feature immediately.
    public func createSamplePlayground() async {
        let supportDir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask).first!
            .appendingPathComponent("Tawon", isDirectory: true)
        try? FileManager.default.createDirectory(at: supportDir, withIntermediateDirectories: true)
        let dbPath = supportDir.appendingPathComponent("playground.sqlite").path

        let existing = connections.first(where: { $0.filePath == dbPath })
        let cfg = existing ?? ConnectionConfig(
            name: "Tawon Playground (SQLite)",
            engine: .sqlite,
            host: nil,
            port: nil,
            database: "main",
            filePath: dbPath,
            colorHex: "#5AC8FA",
            environment: .development
        )
        if existing == nil {
            await saveConnection(cfg)
        }
        guard let saved = connections.first(where: { $0.filePath == dbPath }) else { return }
        await connect(saved)

        let seedStatements = [
            """
            CREATE TABLE IF NOT EXISTS customers (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                full_name TEXT NOT NULL,
                email TEXT UNIQUE NOT NULL,
                tier TEXT NOT NULL DEFAULT 'standard',
                metadata JSON,
                created_at TEXT DEFAULT CURRENT_TIMESTAMP
            )
            """,
            """
            CREATE TABLE IF NOT EXISTS orders (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                customer_id INTEGER NOT NULL REFERENCES customers(id),
                total_cents INTEGER NOT NULL,
                status TEXT NOT NULL,
                notes TEXT,
                created_at TEXT DEFAULT CURRENT_TIMESTAMP
            )
            """,
            """
            INSERT OR IGNORE INTO customers (id, full_name, email, tier, metadata) VALUES
                (1, 'Ada Lovelace', 'ada@analytical.io', 'enterprise', '{"region":"eu-west","beta":true}'),
                (2, 'Grace Hopper', 'grace@compiler.dev', 'pro', '{"region":"us-east","awards":["COBOL"]}'),
                (3, 'Linus Torvalds', 'linus@kernel.org', 'enterprise', '{"region":"us-west","vcs":"git"}'),
                (4, 'Barbara Liskov', 'barbara@mit.edu', 'standard', NULL)
            """,
            """
            INSERT OR IGNORE INTO orders (id, customer_id, total_cents, status, notes) VALUES
                (101, 1, 24900, 'paid', 'Annual workspace license'),
                (102, 2, 12900, 'paid', 'Team seat expansion'),
                (103, 1, 4900, 'pending', NULL),
                (104, 3, 99900, 'paid', 'Enterprise cluster support')
            """
        ]

        if let rpc {
            for stmt in seedStatements {
                _ = try? await rpc.call(
                    method: "query.execute",
                    params: QueryRequest(connectionId: saved.id, database: "main", sql: stmt)
                ) as QueryResult
            }
        }

        await loadDatabases(for: saved)
        await loadTables(connectionId: saved.id, database: "main", schema: "")
        await refreshCompletionCatalog(connectionId: saved.id, database: "main", schema: "")

        let tab = openNewQueryTab(connection: saved)
        tab.database = "main"
        tab.sqlText = """
        -- Press Cmd+Enter to run the statement at caret
        SELECT c.id, c.full_name, c.tier, c.metadata, COUNT(o.id) AS order_count, SUM(o.total_cents) / 100.0 AS total_usd
        FROM customers c
        LEFT JOIN orders o ON o.customer_id = c.id
        GROUP BY c.id
        ORDER BY total_usd DESC;
        """
        await executeActiveStatement(in: tab, sqlOverride: nil)
    }

    // MARK: - Schema Exploration

    public func loadDatabases(for config: ConnectionConfig) async {
        guard let rpc else { return }
        do {
            let dbs: [DatabaseInfo] = try await rpc.call(
                method: "schema.databases",
                params: ConnectionIDParam(connectionId: config.id)
            )
            databasesByConn[config.id] = dbs
            if let first = dbs.first {
                let spec = engineSpec(for: config.engine)
                if spec?.capabilities.schemas == true {
                    await loadSchemas(connectionId: config.id, database: first.name)
                } else {
                    await loadTables(connectionId: config.id, database: first.name, schema: "")
                }
            }
        } catch {
            statusMessage = "Failed to load databases: \(error.localizedDescription)"
        }
    }

    public func loadSchemas(connectionId: String, database: String) async {
        guard let rpc else { return }
        do {
            let schemas: [SchemaInfo] = try await rpc.call(
                method: "schema.schemas",
                params: SchemaListParams(connectionId: connectionId, database: database)
            )
            schemasByKey["\(connectionId)|\(database)"] = schemas
        } catch {
            statusMessage = "Failed to load schemas: \(error.localizedDescription)"
        }
    }

    public func loadTables(connectionId: String, database: String, schema: String) async {
        guard let rpc else { return }
        do {
            let tables: [TableInfo] = try await rpc.call(
                method: "schema.tables",
                params: TableListParams(connectionId: connectionId, database: database, schema: schema)
            )
            tablesByKey["\(connectionId)|\(database)|\(schema)"] = tables
            if let objs: [DatabaseObject] = try? await rpc.call(
                method: "schema.objects",
                params: TableListParams(connectionId: connectionId, database: database, schema: schema)
            ) {
                objectsByKey["\(connectionId)|\(database)|\(schema)"] = objs
            }
        } catch {
            statusMessage = "Failed to load tables: \(error.localizedDescription)"
        }
    }

    public func refreshCompletionCatalog(connectionId: String, database: String, schema: String) async {
        guard let rpc else { return }
        if let cat: CompletionCatalog = try? await rpc.call(
            method: "schema.completionCatalog",
            params: TableListParams(connectionId: connectionId, database: database, schema: schema)
        ) {
            completionCatalogByConn[connectionId] = cat
        }
    }

    // MARK: - Tabs

    @discardableResult
    public func openNewQueryTab(connection: ConnectionConfig? = nil, database: String? = nil) -> WorkspaceTab {
        // Same context as the tab in front, then the sidebar selection, then a sole live connection.
        // Otherwise the tab opens without one and the user picks it in the editor toolbar.
        let live = connections.filter { connectedIDs.contains($0.id) }
        let targetConn = connection
            ?? self.connection(for: activeTab?.connectionId)
            ?? self.connection(for: selectedConnectionID)
            ?? (live.count == 1 ? live.first : nil)
        let inheritsContext = connection == nil && activeTab?.connectionId == targetConn?.id
        let number = tabs.filter { $0.kind == .queryConsole }.count + 1
        let tab = WorkspaceTab(
            kind: .queryConsole,
            title: "Query \(number)",
            connectionId: targetConn?.id,
            database: database ?? (inheritsContext ? activeTab?.database : nil) ?? targetConn?.database,
            schema: inheritsContext && database == nil ? activeTab?.schema : nil
        )
        tabs.append(tab)
        selectedTabID = tab.id
        scheduleSaveWorkspaceTabs()
        return tab
    }

    public func openTableDataTab(connectionId: String, database: String, schema: String, table: String) async {
        if let existing = tabs.first(where: {
            $0.kind == .tableData && $0.connectionId == connectionId && $0.database == database && ($0.schema ?? "") == schema && $0.table == table
        }) {
            selectedTabID = existing.id
            await reloadTableData(for: existing)
            return
        }
        let tab = WorkspaceTab(
            kind: .tableData,
            title: table,
            connectionId: connectionId,
            database: database,
            schema: schema.isEmpty ? nil : schema,
            table: table
        )
        tabs.append(tab)
        selectedTabID = tab.id
        await reloadTableData(for: tab)
        tab.tableRelations = await fetchTableRelations(connectionId: connectionId, database: database, schema: schema, table: table)
    }

    public func openTableStructureTab(connectionId: String, database: String, schema: String, table: String) async {
        guard let rpc else { return }
        let tab = WorkspaceTab(
            kind: .tableStructure,
            title: "\(table) (DDL)",
            connectionId: connectionId,
            database: database,
            schema: schema.isEmpty ? nil : schema,
            table: table
        )
        tabs.append(tab)
        selectedTabID = tab.id
        tab.isRunning = true
        defer { tab.isRunning = false }
        do {
            tab.structure = try await rpc.call(
                method: "schema.tableStructure",
                params: TableStructureParams(connectionId: connectionId, database: database, schema: schema, table: table)
            )
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func openERDiagramTab(connectionId: String, database: String, schema: String) async {
        guard let rpc else { return }
        let label = schema.isEmpty ? (database.isEmpty ? "ER Diagram" : "\(database) ER") : "\(schema) ER"
        let tab = WorkspaceTab(
            kind: .erDiagram,
            title: label,
            connectionId: connectionId,
            database: database,
            schema: schema.isEmpty ? nil : schema
        )
        tabs.append(tab)
        selectedTabID = tab.id
        tab.isRunning = true
        defer { tab.isRunning = false }
        do {
            tab.erDiagram = try await rpc.call(
                method: "schema.erDiagram",
                params: TableListParams(connectionId: connectionId, database: database, schema: schema)
            )
            let count = tab.erDiagram?.nodes.count ?? 0
            let edges = tab.erDiagram?.edges.count ?? 0
            statusMessage = "ER Diagram loaded • \(count) tables, \(edges) relationships"
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func openRedisBrowserTab(connection: ConnectionConfig) async {
        if !connectedIDs.contains(connection.id) {
            await connect(connection)
        }
        let tab = WorkspaceTab(
            kind: .redisBrowser,
            title: "\(connection.name) Keys",
            connectionId: connection.id,
            database: connection.database
        )
        tabs.append(tab)
        selectedTabID = tab.id
        scheduleSaveWorkspaceTabs()
    }

    public func openServerMonitorTab(connection: ConnectionConfig) async {
        if !connectedIDs.contains(connection.id) {
            await connect(connection)
        }
        if let existing = tabs.first(where: { $0.kind == .serverMonitor && $0.connectionId == connection.id }) {
            selectedTabID = existing.id
            scheduleSaveWorkspaceTabs()
            return
        }
        let tab = WorkspaceTab(
            kind: .serverMonitor,
            title: "\(connection.name) Monitor",
            connectionId: connection.id,
            database: connection.database
        )
        tabs.append(tab)
        selectedTabID = tab.id
        scheduleSaveWorkspaceTabs()
    }

    public func openMongoBrowserTab(connection: ConnectionConfig, database: String? = nil, collection: String? = nil) async {
        if !connectedIDs.contains(connection.id) {
            await connect(connection)
        }
        let dbName = database ?? connection.database ?? databasesByConn[connection.id]?.first?.name ?? "admin"
        let title = collection.map { "\($0) (Docs)" } ?? "\(connection.name) Docs"
        let tab = WorkspaceTab(
            kind: .mongoBrowser,
            title: title,
            connectionId: connection.id,
            database: dbName,
            table: collection
        )
        tabs.append(tab)
        selectedTabID = tab.id
        scheduleSaveWorkspaceTabs()
    }

    public func openQueryBuilderTab(connection: ConnectionConfig? = nil, database: String? = nil, schema: String? = nil, baseTable: String? = nil) async {
        let targetConn = connection ?? connections.first(where: { connectedIDs.contains($0.id) }) ?? connections.first
        if let targetConn, !connectedIDs.contains(targetConn.id) {
            await connect(targetConn)
        }
        let db = database ?? targetConn?.database ?? databasesByConn[targetConn?.id ?? ""]?.first?.name
        let tab = WorkspaceTab(
            kind: .queryBuilder,
            title: baseTable.map { "\($0) Builder" } ?? "Visual Query Builder",
            connectionId: targetConn?.id,
            database: db,
            schema: schema,
            table: baseTable
        )
        tabs.append(tab)
        selectedTabID = tab.id
        scheduleSaveWorkspaceTabs()
    }

    // MARK: - Batch 5: Mock Data, Visual SQL Builder, Params, Streaming Export, Table Maintenance

    public func fetchTableStructure(connectionId: String, database: String, schema: String, table: String) async -> TableStructure? {
        guard let rpc else { return nil }
        return try? await rpc.call(
            method: "schema.tableStructure",
            params: TableStructureParams(connectionId: connectionId, database: database, schema: schema, table: table)
        )
    }

    public func buildVisualSQL(_ spec: VisualQuerySpec) async throws -> String {
        guard let rpc else { throw RPCClientError.notConnected }
        let res: VisualQueryResult = try await rpc.call(method: "query.buildVisualSQL", params: spec)
        return res.sql
    }

    public func generateMockData(_ req: MockDataRequest) async throws -> MockDataResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: MockDataResult = try await rpc.call(method: "data.generateMock", params: req)
        if !req.dryRun {
            statusMessage = "Generated \(res.insertedRows) synthetic rows into \(res.table) (\(res.durationMs) ms)"
        }
        return res
    }

    public func exportQuery(_ req: ExportQueryRequest) async throws -> ExportQueryResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: ExportQueryResult = try await rpc.call(method: "data.exportQuery", params: req)
        statusMessage = "Exported \(res.rowCount) rows as \(res.format.uppercased()) to \(URL(fileURLWithPath: res.outputPath).lastPathComponent)"
        return res
    }

    public func getTableStats(connectionId: String, database: String, schema: String, table: String) async -> TableStats? {
        guard let rpc else { return nil }
        return try? await rpc.call(
            method: "schema.tableStats",
            params: TableStructureParams(connectionId: connectionId, database: database, schema: schema, table: table)
        )
    }

    public func truncateTable(connectionId: String, database: String, schema: String, table: String) async {
        guard let rpc else { return }
        do {
            let _: TruncateResponse = try await rpc.call(
                method: "schema.truncateTable",
                params: TableStructureParams(connectionId: connectionId, database: database, schema: schema, table: table)
            )
            statusMessage = "Truncated table \(table)"
        } catch {
            statusMessage = "Truncate failed: \(error.localizedDescription)"
        }
    }

    public func dropTable(connectionId: String, database: String, schema: String, table: String) async {
        guard let rpc else { return }
        do {
            let _: DropResponse = try await rpc.call(
                method: "schema.dropTable",
                params: TableStructureParams(connectionId: connectionId, database: database, schema: schema, table: table)
            )
            await loadTables(connectionId: connectionId, database: database, schema: schema)
            statusMessage = "Dropped table \(table)"
        } catch {
            statusMessage = "Drop failed: \(error.localizedDescription)"
        }
    }

    public func executeWithParameters(tab: WorkspaceTab, rawSQL: String, values: [String: String]) async {
        guard let rpc else { return }
        do {
            let sub: SubstituteParamsResult = try await rpc.call(
                method: "query.substituteParams",
                params: SubstituteParamsRequest(connectionId: tab.connectionId, sql: rawSQL, values: values)
            )
            await executeActiveStatement(in: tab, sqlOverride: sub.sql, confirmDanger: false, skipParamCheck: true)
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    // MARK: - Phase 6: Query Profiler/Benchmark, Audit Log, Maintenance

    public func benchmarkQuery(_ req: BenchmarkRequest) async throws -> BenchmarkResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: BenchmarkResult = try await rpc.call(method: "query.benchmark", params: req)
        statusMessage = String(format: "Benchmark done • Avg %.2f ms (P95 %.2f ms) over %d runs", res.primary.avgMs, res.primary.p95Ms, res.primary.iterations)
        return res
    }

    public func refreshAuditLog(connectionId: String = "", limit: Int = 250) async {
        guard let rpc else { return }
        if let list: [AuditEntry] = try? await rpc.call(
            method: "audit.list",
            params: HistoryListParams(connectionId: connectionId, limit: limit)
        ) {
            self.auditEntries = list
        }
    }

    public func runMaintenance(_ req: MaintenanceRequest) async throws -> MaintenanceResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: MaintenanceResult = try await rpc.call(method: "admin.maintenance", params: req)
        statusMessage = "\(req.action.capitalized) completed in \(res.durationMs) ms: \(res.output)"
        return res
    }

    // MARK: - Batch 7: URI Parser, Go SQL Formatter & Linter, Database Users Inspector

    public func parseConnectionURI(_ uri: String) async throws -> ConnectionConfig {
        guard let rpc else { throw RPCClientError.notConnected }
        return try await rpc.call(method: "connection.parseURI", params: URIParam(uri: uri))
    }

    public func listDatabaseUsers(connectionId: String) async throws -> [DatabaseUser] {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(connectionId), let c = connection(for: connectionId) {
            await connect(c)
        }
        return try await rpc.call(method: "admin.users", params: ConnectionIDParam(connectionId: connectionId))
    }

    public func lintSQL(in tab: WorkspaceTab) async {
        guard let rpc else { return }
        if let issues: [LintIssue] = try? await rpc.call(method: "query.lint", params: SQLTextParam(sql: tab.sqlText)) {
            tab.lintIssues = issues
        }
    }

    // MARK: - Phase 8: Schema Docs, Bidirectional FK Jump, SQL Backup Restore

    public func generateSchemaDocs(_ req: SchemaDocRequest) async throws -> SchemaDocResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: SchemaDocResult = try await rpc.call(method: "docs.generate", params: req)
        statusMessage = "Generated \(res.format.uppercased()) documentation for \(res.tableCount) table(s)"
        return res
    }

    public func fetchTableRelations(connectionId: String, database: String, schema: String, table: String) async -> [TableRelationLink] {
        guard let rpc else { return [] }
        return (try? await rpc.call(
            method: "schema.tableRelations",
            params: TableStructureParams(connectionId: connectionId, database: database, schema: schema, table: table)
        )) ?? []
    }

    public func jumpToRelatedRows(from tab: WorkspaceTab, link: TableRelationLink, valueLiteral: String) async {
        guard let cid = tab.connectionId else { return }
        let db = tab.database ?? ""
        let targetSchema = link.targetSchema ?? tab.schema ?? ""
        let newTab = WorkspaceTab(
            kind: .tableData,
            title: "\(link.targetTable) (\(link.targetColumn)=\(valueLiteral))",
            connectionId: cid,
            database: db,
            schema: targetSchema.isEmpty ? nil : targetSchema,
            table: link.targetTable
        )
        newTab.whereClause = "\(link.targetColumn) = \(valueLiteral)"
        tabs.append(newTab)
        selectedTabID = newTab.id
        scheduleSaveWorkspaceTabs()
        await reloadTableData(for: newTab)
        newTab.tableRelations = await fetchTableRelations(connectionId: cid, database: db, schema: targetSchema, table: link.targetTable)
    }

    public func restoreDatabase(_ req: RestoreDatabaseRequest) async throws -> RestoreDatabaseResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: RestoreDatabaseResult = try await rpc.call(method: "backup.restoreDatabase", params: req)
        await loadTables(connectionId: req.connectionId, database: req.database ?? "", schema: req.schema ?? "")
        statusMessage = "Restored \(res.executedStatements) statement(s) (\(res.failedStatements) failed) in \(res.durationMs) ms"
        return res
    }

    // MARK: - Batch 4: Dump, Monitor, MongoDB CRUD, Instant File Drop, Session Restore

    public func dumpDatabase(_ req: DumpDatabaseRequest) async throws -> DumpDatabaseResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: DumpDatabaseResult = try await rpc.call(method: "backup.dumpDatabase", params: req)
        statusMessage = "Dumped \(res.tableCount) table(s) (\(res.rowCount) rows) to \(URL(fileURLWithPath: res.outputPath).lastPathComponent)"
        return res
    }

    public func getMonitorSnapshot(connectionId: String) async throws -> ServerMonitorSnapshot {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(connectionId), let c = connection(for: connectionId) {
            await connect(c)
        }
        return try await rpc.call(method: "admin.monitor", params: ConnectionIDParam(connectionId: connectionId))
    }

    public func killProcess(connectionId: String, processId: String) async throws {
        guard let rpc else { throw RPCClientError.notConnected }
        let _: KillProcessResponse = try await rpc.call(
            method: "admin.killProcess",
            params: KillProcessParams(connectionId: connectionId, processId: processId)
        )
        statusMessage = "Terminated process \(processId)"
    }

    public func mongoFindDocs(
        connectionId: String,
        database: String,
        collection: String,
        filterJson: String = "{}",
        sortJson: String = "",
        limit: Int64 = 50,
        skip: Int64 = 0
    ) async throws -> [MongoDocument] {
        guard let rpc else { throw RPCClientError.notConnected }
        return try await rpc.call(
            method: "mongo.findDocs",
            params: MongoFindParams(
                connectionId: connectionId,
                database: database,
                collection: collection,
                filterJson: filterJson,
                sortJson: sortJson,
                limit: limit,
                skip: skip
            )
        )
    }

    public func mongoInsertDoc(connectionId: String, database: String, collection: String, docJson: String) async throws -> String {
        guard let rpc else { throw RPCClientError.notConnected }
        let res: MongoInsertResponse = try await rpc.call(
            method: "mongo.insertDoc",
            params: MongoInsertParams(connectionId: connectionId, database: database, collection: collection, docJson: docJson)
        )
        return res.id
    }

    public func mongoUpdateDoc(connectionId: String, database: String, collection: String, id: String, docJson: String) async throws {
        guard let rpc else { throw RPCClientError.notConnected }
        let _: UpdatedResponse = try await rpc.call(
            method: "mongo.updateDoc",
            params: MongoUpdateParams(connectionId: connectionId, database: database, collection: collection, id: id, docJson: docJson)
        )
    }

    public func mongoDeleteDoc(connectionId: String, database: String, collection: String, id: String) async throws {
        guard let rpc else { throw RPCClientError.notConnected }
        let _: DeleteResponse = try await rpc.call(
            method: "mongo.deleteDoc",
            params: MongoDeleteParams(connectionId: connectionId, database: database, collection: collection, id: id)
        )
    }

    public func handleDroppedFile(url: URL) async {
        guard let rpc else { return }
        statusMessage = "Opening \(url.lastPathComponent)…"
        do {
            let preview: FilePreviewResult = try await rpc.call(
                method: "file.inspectLocal",
                params: FilePreviewRequest(filePath: url.path)
            )
            if let idx = connections.firstIndex(where: { $0.id == preview.connection.id }) {
                connections[idx] = preview.connection
            } else {
                connections.append(preview.connection)
                connections.sort { $0.name.localizedCaseInsensitiveCompare($1.name) == .orderedAscending }
            }
            connectedIDs.insert(preview.connection.id)
            await loadDatabases(for: preview.connection)
            await loadTables(connectionId: preview.connection.id, database: "main", schema: "")
            await refreshCompletionCatalog(connectionId: preview.connection.id, database: "main", schema: "")

            let tab = openNewQueryTab(connection: preview.connection, database: "main")
            tab.title = url.lastPathComponent
            tab.sqlText = preview.initialSql
            scheduleSaveWorkspaceTabs()
            await executeActiveStatement(in: tab, sqlOverride: nil)
            if preview.rowCount > 0 {
                statusMessage = "Loaded \(preview.rowCount) rows from \(url.lastPathComponent) into scratch SQLite table \"\(preview.tableName)\""
            } else {
                statusMessage = "Opened SQLite database \(url.lastPathComponent)"
            }
        } catch {
            statusMessage = "Could not open \(url.lastPathComponent): \(error.localizedDescription)"
        }
    }

    public func scheduleSaveWorkspaceTabs() {
        Task { await saveWorkspaceTabsNow() }
    }

    public func saveWorkspaceTabsNow() async {
        guard let rpc else { return }
        let snapshot: [SavedTabState] = tabs.enumerated().map { idx, t in
            SavedTabState(
                id: t.id.uuidString,
                kind: t.kind.rawValue,
                title: t.title,
                connectionId: t.connectionId,
                database: t.database,
                schema: t.schema,
                table: t.table,
                sqlText: t.sqlText,
                whereClause: t.whereClause,
                orderBy: t.orderBy,
                isSelected: t.id == selectedTabID,
                position: idx
            )
        }
        _ = try? await rpc.call(method: "workspace.saveTabs", params: SaveTabsParams(tabs: snapshot)) as SavedResponse
    }

    private func restoreWorkspaceTabs() async {
        guard let rpc else { return }
        guard let saved: [SavedTabState] = try? await rpc.callVoidParams(method: "workspace.loadTabs"),
              !saved.isEmpty else {
            return
        }
        var restored: [WorkspaceTab] = []
        var chosenID: UUID?
        for item in saved {
            guard let kind = WorkspaceTabKind(rawValue: item.kind) else { continue }
            let uuid = UUID(uuidString: item.id) ?? UUID()
            let tab = WorkspaceTab(
                id: uuid,
                kind: kind,
                title: item.title,
                connectionId: item.connectionId,
                database: item.database,
                schema: item.schema,
                table: item.table,
                sqlText: item.sqlText ?? ""
            )
            tab.whereClause = item.whereClause ?? ""
            tab.orderBy = item.orderBy ?? ""
            restored.append(tab)
            if item.isSelected == true {
                chosenID = uuid
            }
        }
        if !restored.isEmpty {
            self.tabs = restored
            self.selectedTabID = chosenID ?? restored.first?.id
        }
    }

    public func reloadTableStructure(for tab: WorkspaceTab) async {
        guard let rpc, let connId = tab.connectionId, let table = tab.table else { return }
        tab.isRunning = true
        defer { tab.isRunning = false }
        do {
            tab.structure = try await rpc.call(
                method: "schema.tableStructure",
                params: TableStructureParams(connectionId: connId, database: tab.database ?? "", schema: tab.schema ?? "", table: table)
            )
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func applyTableDesign(_ req: TableDesignRequest) async throws -> TableDesignResult {
        guard let rpc else { throw RPCClientError.notConnected }
        return try await rpc.call(method: "schema.applyTableDesign", params: req)
    }

    public func importCSV(_ req: CSVImportRequest) async throws -> CSVImportResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.connectionId), let c = connection(for: req.connectionId) {
            await connect(c)
        }
        let res: CSVImportResult = try await rpc.call(method: "data.importCSV", params: req)
        await loadTables(connectionId: req.connectionId, database: req.database ?? "", schema: req.schema ?? "")
        statusMessage = "Imported \(res.insertedRows) rows into \(res.table)"
        return res
    }

    public func transferTableData(_ req: DataTransferRequest) async throws -> DataTransferResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.source.connectionId), let c = connection(for: req.source.connectionId) {
            await connect(c)
        }
        if !connectedIDs.contains(req.target.connectionId), let c = connection(for: req.target.connectionId) {
            await connect(c)
        }
        let res: DataTransferResult = try await rpc.call(method: "data.transferTable", params: req)
        await loadTables(connectionId: req.target.connectionId, database: req.target.database ?? "", schema: req.target.schema ?? "")
        statusMessage = "Transferred \(res.transferredRows) rows in \(res.durationMs) ms"
        return res
    }

    public func compareTableData(_ req: DataCompareRequest) async throws -> DataCompareResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(req.source.connectionId), let c = connection(for: req.source.connectionId) {
            await connect(c)
        }
        if !connectedIDs.contains(req.target.connectionId), let c = connection(for: req.target.connectionId) {
            await connect(c)
        }
        return try await rpc.call(method: "data.compare", params: req)
    }

    public func executeSQLFile(connectionId: String, database: String, schema: String, filePath: String) async throws -> ScriptResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(connectionId), let c = connection(for: connectionId) {
            await connect(c)
        }
        let res: ScriptResult = try await rpc.call(
            method: "query.executeSQLFile",
            params: ExecuteSQLFileParams(connectionId: connectionId, database: database, schema: schema, filePath: filePath)
        )
        statusMessage = "Executed \(res.statements.count) statements from file in \(res.totalDurationMs) ms"
        await refreshHistory()
        return res
    }

    public func redisScanKeys(connectionId: String, pattern: String, limit: Int = 200) async throws -> [RedisKeySummary] {
        guard let rpc else { throw RPCClientError.notConnected }
        return try await rpc.call(
            method: "redis.scanKeys",
            params: RedisScanParams(connectionId: connectionId, pattern: pattern, limit: limit)
        )
    }

    public func redisGetKey(connectionId: String, key: String) async throws -> RedisKeyDetail {
        guard let rpc else { throw RPCClientError.notConnected }
        return try await rpc.call(method: "redis.getKey", params: RedisKeyParam(connectionId: connectionId, key: key))
    }

    public func redisSetKey(connectionId: String, key: String, value: String, ttlSeconds: Int64) async throws {
        guard let rpc else { throw RPCClientError.notConnected }
        let _: OKResponse = try await rpc.call(
            method: "redis.setKey",
            params: RedisSetParams(connectionId: connectionId, key: key, value: value, ttlSeconds: ttlSeconds)
        )
    }

    public func redisSetTTL(connectionId: String, key: String, ttlSeconds: Int64) async throws {
        guard let rpc else { throw RPCClientError.notConnected }
        let _: OKResponse = try await rpc.call(
            method: "redis.setTTL",
            params: RedisTTLParams(connectionId: connectionId, key: key, ttlSeconds: ttlSeconds)
        )
    }

    public func redisDeleteKey(connectionId: String, key: String) async throws {
        guard let rpc else { throw RPCClientError.notConnected }
        let _: DeleteResponse = try await rpc.call(method: "redis.deleteKey", params: RedisKeyParam(connectionId: connectionId, key: key))
    }

    public func closeTab(_ tab: WorkspaceTab) {
        if tab.txActive {
            // Auto-commit first, so the rollback does not open a new transaction for a tab that is gone.
            tab.txAutoCommit = true
            Task { await rollbackTransaction(in: tab) }
        }
        if let reqId = tab.activeRequestId {
            Task { await cancelQuery(requestId: reqId) }
        }
        guard let index = tabs.firstIndex(where: { $0.id == tab.id }) else { return }
        tabs.remove(at: index)
        closedTabs.removeAll { $0.id == tab.id }
        closedTabs.insert(tab, at: 0)
        if closedTabs.count > 20 { closedTabs.removeLast() }
        if selectedTabID == tab.id {
            selectedTabID = tabs.isEmpty ? nil : tabs[min(index, tabs.count - 1)].id
        }
        scheduleSaveWorkspaceTabs()
    }

    func reopenClosedTab(_ tab: WorkspaceTab? = nil) {
        guard let target = tab ?? closedTabs.first else { return }
        closedTabs.removeAll { $0.id == target.id }
        tabs.append(target)
        select(target)
    }

    func closeOtherTabs(than tab: WorkspaceTab) {
        for other in tabs where other.id != tab.id && !other.txActive && other.totalStagedChanges == 0 { closeTab(other) }
        select(tab)
        if tabs.count > 1 { statusMessage = "Kept tabs with uncommitted changes open" }
    }

    func select(_ tab: WorkspaceTab) {
        selectedTabID = tab.id
        if let connectionId = tab.connectionId { selectedConnectionID = connectionId }
        scheduleSaveWorkspaceTabs()
    }

    func selectTab(offset: Int) {
        guard !tabs.isEmpty else { return }
        let current = tabs.firstIndex { $0.id == selectedTabID } ?? 0
        select(tabs[(current + offset + tabs.count) % tabs.count])
    }

    func selectTab(number: Int) {
        guard let tab = number == 9 ? tabs.last : (tabs.indices.contains(number - 1) ? tabs[number - 1] : nil) else { return }
        select(tab)
    }

    func travelTabHistory(by step: Int) {
        var index = tabHistoryIndex + step
        while tabHistory.indices.contains(index) {
            if let tab = tabs.first(where: { $0.id == tabHistory[index] }), tab.id != selectedTabID {
                isTravelingTabHistory = true
                select(tab)
                isTravelingTabHistory = false
                tabHistoryIndex = index
                return
            }
            index += step
        }
    }

    // MARK: - Query & Data Grid Execution

    public func executeActiveStatement(in tab: WorkspaceTab, sqlOverride: String?, confirmDanger: Bool = false, skipParamCheck: Bool = false, inNewResultTab: Bool = false) async {
        guard !tab.isRunning else { return }
        guard let rpc, let connId = tab.connectionId else {
            tab.errorMessage = "Select and connect to a database first."
            return
        }
        if !connectedIDs.contains(connId), let cfg = connection(for: connId) {
            await connect(cfg)
        }

        let sqlToRun = (sqlOverride ?? tab.sqlText).trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sqlToRun.isEmpty else { return }

        if !skipParamCheck,
           let detected: [QueryParameter] = try? await rpc.call(method: "query.extractParams", params: SQLTextParam(sql: sqlToRun)),
           !detected.isEmpty {
            pendingQueryParams = (tab, sqlToRun, detected)
            return
        }

        let reqID = UUID().uuidString
        tab.activeRequestId = reqID
        tab.isRunning = true
        tab.showResultsPane = true
        tab.errorMessage = nil
        tab.clearStagedEdits()

        defer {
            tab.isRunning = false
            tab.activeRequestId = nil
        }

        do {
            let res: QueryResult = try await rpc.call(
                method: "query.execute",
                params: QueryRequest(
                    requestId: reqID,
                    tabId: tab.txActive ? tab.id.uuidString : nil,
                    connectionId: connId,
                    database: tab.database,
                    schema: tab.schema,
                    sql: sqlToRun,
                    limit: workspaceSettings.defaultRowLimit,
                    confirmDanger: confirmDanger
                )
            )
            if inNewResultTab {
                var kept = tab.scriptResults
                if kept.isEmpty, let current = tab.result {
                    kept = [ScriptStatementResult(index: 0, sql: current.executedSql, result: current, error: nil, durationMs: current.durationMs)]
                }
                let index = kept.count
                kept.append(ScriptStatementResult(index: index, sql: sqlToRun, result: res, error: nil, durationMs: res.durationMs))
                tab.scriptResults = kept
                tab.selectedScriptIndex = index
            } else {
                tab.scriptResults = []
            }
            tab.result = res
            tab.selectedCell = nil
            tab.resultView = .grid
            if tab.txActive { tab.txStatementCount += 1 }
            scheduleSaveWorkspaceTabs()
            await refreshHistory()
        } catch let err as RPCClientError where err.isGuardBlocked && !confirmDanger {
            let env = connection(for: connId)?.environment
            if (env == .production || env == .staging) && (connection(for: connId)?.readOnly != true) {
                pendingDangerConfirmation = (tab, sqlToRun, err.localizedDescription)
            } else {
                tab.errorMessage = err.localizedDescription
            }
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func cancelQuery(requestId: String) async {
        guard let rpc else { return }
        _ = try? await rpc.call(method: "query.cancel", params: CancelParam(requestId: requestId)) as CancelResponse
        statusMessage = "Query cancellation requested"
    }

    public func reloadTableData(for tab: WorkspaceTab) async {
        guard let rpc, let connId = tab.connectionId, let table = tab.table else { return }
        if !connectedIDs.contains(connId), let cfg = connection(for: connId) {
            await connect(cfg)
        }
        let reqID = UUID().uuidString
        tab.activeRequestId = reqID
        tab.isRunning = true
        tab.showResultsPane = true
        tab.errorMessage = nil
        tab.clearStagedEdits()

        defer {
            tab.isRunning = false
            tab.activeRequestId = nil
        }

        do {
            let res: QueryResult = try await rpc.call(
                method: "table.data",
                params: TableDataRequest(
                    requestId: reqID,
                    connectionId: connId,
                    database: tab.database,
                    schema: tab.schema,
                    table: table,
                    whereClause: tab.whereClause,
                    orderBy: tab.orderBy,
                    limit: tab.pageLimit,
                    offset: tab.pageOffset
                )
            )
            tab.result = res
            tab.selectedCell = nil
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    /// Exact row count of the whole table. Runs only when asked for, since it can be slow on large tables.
    func countRows(for tab: WorkspaceTab) async {
        guard let connectionId = tab.connectionId, let table = tab.table, !tab.isCountingRows else { return }
        tab.isCountingRows = true
        defer { tab.isCountingRows = false }
        let stats = await getTableStats(connectionId: connectionId, database: tab.database ?? "", schema: tab.schema ?? "", table: table)
        if let stats { tab.totalRows = stats.exactRows } else { statusMessage = "Counting rows failed" }
    }

    public func previewStagedMutations(for tab: WorkspaceTab) async {
        guard let rpc, let batch = buildMutationBatch(for: tab, dryRun: true) else { return }
        do {
            let res: MutationBatchResult = try await rpc.call(method: "table.applyMutations", params: batch)
            tab.previewStatements = res.statements
            tab.showSQLPreviewSheet = true
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func commitStagedMutations(for tab: WorkspaceTab) async {
        guard let rpc, let batch = buildMutationBatch(for: tab, dryRun: false) else { return }
        do {
            let res: MutationBatchResult = try await rpc.call(method: "table.applyMutations", params: batch)
            tab.showSQLPreviewSheet = false
            statusMessage = "Committed \(res.appliedCount) change(s) (\(res.affectedRows) row(s) affected)"
            tab.totalRows = nil
            await reloadTableData(for: tab)
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    private func buildMutationBatch(for tab: WorkspaceTab, dryRun: Bool) -> MutationBatchRequest? {
        guard let connId = tab.connectionId,
              let result = tab.result,
              let target = result.editTarget,
              tab.totalStagedChanges > 0 else {
            return nil
        }

        var mutations: [RowMutation] = []

        // 1. Staged INSERT rows
        for draft in tab.stagedInserts {
            var values: [String: JSONValue] = [:]
            for (colName, rawStr) in draft where !rawStr.trimmingCharacters(in: .whitespaces).isEmpty {
                let type = result.columns.first { $0.name == colName }?.dataType.lowercased() ?? ""
                if rawStr.uppercased() == "NULL" {
                    values[colName] = .null
                } else if ["char", "text", "string", "clob"].contains(where: type.contains) {
                    // Digits in a text column (phone numbers, postal codes) must keep their leading zeros.
                    values[colName] = .string(rawStr)
                } else if let i = Int64(rawStr) {
                    values[colName] = .int(i)
                } else if let d = Double(rawStr) {
                    values[colName] = .double(d)
                } else {
                    values[colName] = .string(rawStr)
                }
            }
            if !values.isEmpty {
                mutations.append(RowMutation(kind: "insert", primaryKey: nil, values: values))
            }
        }

        // 2. Staged UPDATE cells grouped by rowIndex (skipping rows marked for delete)
        var editsByRow: [Int: [StagedCellEdit]] = [:]
        for edit in tab.stagedEdits.values where !tab.stagedDeletes.contains(edit.rowIndex) {
            editsByRow[edit.rowIndex, default: []].append(edit)
        }
        for (rowIdx, rowEdits) in editsByRow.sorted(by: { $0.key < $1.key }) {
            guard rowIdx < result.rows.count else { continue }
            let row = result.rows[rowIdx]
            var pk: [String: JSONValue] = [:]
            for pkCol in target.primaryKeyColumns {
                if let colIdx = result.columns.firstIndex(where: { $0.name == pkCol }), colIdx < row.count {
                    pk[pkCol] = row[colIdx].raw ?? .string(row[colIdx].display)
                }
            }
            var values: [String: JSONValue] = [:]
            for e in rowEdits {
                if let newVal = e.newValue {
                    values[e.columnName] = parseEditedValue(newVal, original: row[e.columnIndex])
                } else {
                    values[e.columnName] = .null
                }
            }
            mutations.append(RowMutation(kind: "update", primaryKey: pk, values: values))
        }

        // 3. Staged DELETE rows
        for rowIdx in tab.stagedDeletes.sorted() {
            guard rowIdx < result.rows.count else { continue }
            let row = result.rows[rowIdx]
            var pk: [String: JSONValue] = [:]
            for pkCol in target.primaryKeyColumns {
                if let colIdx = result.columns.firstIndex(where: { $0.name == pkCol }), colIdx < row.count {
                    pk[pkCol] = row[colIdx].raw ?? .string(row[colIdx].display)
                }
            }
            if !pk.isEmpty {
                mutations.append(RowMutation(kind: "delete", primaryKey: pk, values: nil))
            }
        }

        guard !mutations.isEmpty else { return nil }

        return MutationBatchRequest(
            connectionId: connId,
            database: target.database,
            schema: target.schema,
            table: target.table,
            mutations: mutations,
            dryRun: dryRun
        )
    }

    private func parseEditedValue(_ text: String, original: CellValue) -> JSONValue {
        if text.uppercased() == "NULL" && original.kind != .string {
            return .null
        }
        switch original.kind {
        case .int:
            if let i = Int64(text) { return .int(i) }
        case .float:
            if let d = Double(text) { return .double(d) }
        case .bool:
            if text.lowercased() == "true" || text == "1" { return .bool(true) }
            if text.lowercased() == "false" || text == "0" { return .bool(false) }
        default:
            break
        }
        return .string(text)
    }

    public func executeScript(in tab: WorkspaceTab) async {
        guard let rpc, let connId = tab.connectionId else {
            tab.errorMessage = "Select and connect to a database first."
            return
        }
        if !connectedIDs.contains(connId), let cfg = connection(for: connId) {
            await connect(cfg)
        }
        let sqlToRun = tab.sqlText.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !sqlToRun.isEmpty else { return }

        let reqID = UUID().uuidString
        tab.activeRequestId = reqID
        tab.isRunning = true
        tab.showResultsPane = true
        tab.showExplainView = false
        tab.errorMessage = nil
        defer {
            tab.isRunning = false
            tab.activeRequestId = nil
        }

        do {
            let scriptRes: ScriptResult = try await rpc.call(
                method: "query.executeScript",
                params: QueryRequest(
                    requestId: reqID,
                    tabId: tab.txActive ? tab.id.uuidString : nil,
                    connectionId: connId,
                    database: tab.database,
                    schema: tab.schema,
                    sql: sqlToRun,
                    limit: 1000
                )
            )
            tab.scriptResults = scriptRes.statements
            if let lastTabular = scriptRes.statements.lastIndex(where: { $0.result != nil }) {
                tab.selectedScriptIndex = lastTabular
                tab.result = scriptRes.statements[lastTabular].result
            } else {
                tab.selectedScriptIndex = 0
                tab.result = scriptRes.statements.first?.result
            }
            if let failIdx = scriptRes.failedIndex, failIdx < scriptRes.statements.count {
                tab.errorMessage = "Statement #\(failIdx + 1) failed: \(scriptRes.statements[failIdx].error ?? "Unknown error")"
            }
            statusMessage = "Script finished • \(scriptRes.statements.count) statement(s) in \(scriptRes.totalDurationMs) ms"
            await refreshHistory()
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func toggleTransactionMode(in tab: WorkspaceTab) async {
        if tab.txAutoCommit {
            // Switch to manual Tx -> begin pinned transaction
            guard let rpc, let connId = tab.connectionId else {
                tab.errorMessage = "Select a connection before starting a manual transaction."
                return
            }
            if !connectedIDs.contains(connId), let cfg = connection(for: connId) {
                await connect(cfg)
            }
            do {
                let st: TxStatus = try await rpc.call(
                    method: "tx.begin",
                    params: TxBeginParams(
                        tabId: tab.id.uuidString,
                        connectionId: connId,
                        database: tab.database ?? "",
                        schema: tab.schema ?? ""
                    )
                )
                tab.txAutoCommit = false
                tab.txActive = st.active
                tab.txStatementCount = st.statementCount
                statusMessage = "Manual transaction started (BEGIN)"
            } catch {
                tab.errorMessage = error.localizedDescription
            }
        } else {
            // Returning to Auto-commit -> rollback any uncommitted work safely
            await rollbackTransaction(in: tab)
            tab.txAutoCommit = true
            statusMessage = "Switched to Auto-commit mode"
        }
    }

    public func commitTransaction(in tab: WorkspaceTab) async {
        guard let rpc, tab.txActive else { return }
        do {
            let st: TxStatus = try await rpc.call(method: "tx.commit", params: TxTabParam(tabId: tab.id.uuidString))
            tab.txActive = st.active
            tab.txStatementCount = 0
            statusMessage = "Transaction committed (\(st.statementCount) statements)"
            // Re-open fresh manual transaction if tab stays in Manual mode
            if !tab.txAutoCommit, let connId = tab.connectionId {
                let reopened: TxStatus? = try? await rpc.call(
                    method: "tx.begin",
                    params: TxBeginParams(tabId: tab.id.uuidString, connectionId: connId, database: tab.database ?? "", schema: tab.schema ?? "")
                )
                tab.txActive = reopened?.active ?? false
            }
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func rollbackTransaction(in tab: WorkspaceTab) async {
        guard let rpc, tab.txActive else { return }
        do {
            let st: TxStatus = try await rpc.call(method: "tx.rollback", params: TxTabParam(tabId: tab.id.uuidString))
            tab.txActive = st.active
            tab.txStatementCount = 0
            statusMessage = "Transaction rolled back"
            if !tab.txAutoCommit, let connId = tab.connectionId {
                let reopened: TxStatus? = try? await rpc.call(
                    method: "tx.begin",
                    params: TxBeginParams(tabId: tab.id.uuidString, connectionId: connId, database: tab.database ?? "", schema: tab.schema ?? "")
                )
                tab.txActive = reopened?.active ?? false
            }
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func explainActiveStatement(in tab: WorkspaceTab) async {
        guard !tab.isRunning else { return }
        guard let rpc, let connId = tab.connectionId else {
            tab.errorMessage = "Select a connection first."
            return
        }
        if !connectedIDs.contains(connId), let cfg = connection(for: connId) {
            await connect(cfg)
        }
        let base = tab.statementToRun.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !base.isEmpty else { return }

        tab.isRunning = true
        tab.showResultsPane = true
        tab.errorMessage = nil
        defer { tab.isRunning = false }

        do {
            let plan: ExplainResult = try await rpc.call(
                method: "query.explain",
                params: QueryRequest(connectionId: connId, database: tab.database, schema: tab.schema, sql: base)
            )
            tab.explainResult = plan
            tab.showExplainView = true
            statusMessage = "Explain plan generated in \(plan.durationMs) ms"
        } catch {
            tab.errorMessage = error.localizedDescription
        }
    }

    public func runSchemaDiff(source: SchemaDiffTarget, target: SchemaDiffTarget) async throws -> SchemaDiffResult {
        guard let rpc else { throw RPCClientError.notConnected }
        if !connectedIDs.contains(source.connectionId), let c = connection(for: source.connectionId) {
            await connect(c)
        }
        if !connectedIDs.contains(target.connectionId), let c = connection(for: target.connectionId) {
            await connect(c)
        }
        return try await rpc.call(method: "schema.diff", params: SchemaDiffRequest(source: source, target: target))
    }

    public func saveSnippet(name: String, sql: String, connectionId: String?) async {
        guard let rpc else { return }
        if let saved: SavedQuery = try? await rpc.call(
            method: "savedQuery.save",
            params: SavedQuery(connectionId: connectionId, name: name, sql: sql)
        ) {
            savedQueries.removeAll { $0.id == saved.id }
            savedQueries.insert(saved, at: 0)
            statusMessage = "Saved snippet \"\(saved.name)\""
        }
    }

    public func exportConnectionsJSON() async -> String? {
        guard let rpc else { return nil }
        let res: ExportJSONResponse? = try? await rpc.callVoidParams(method: "connection.export")
        return res?.json
    }

    public func importConnectionsJSON(_ json: String) async {
        guard let rpc else { return }
        do {
            let res: ImportJSONResponse = try await rpc.call(method: "connection.import", params: ImportJSONParam(json: json))
            self.connections = try await rpc.callVoidParams(method: "connection.list")
            statusMessage = "Imported \(res.imported) connection profile(s)"
        } catch {
            statusMessage = "Import failed: \(error.localizedDescription)"
        }
    }

    public func searchRemoteObjects(query: String) async -> [ObjectSearchHit] {
        guard let rpc, !query.trimmingCharacters(in: .whitespaces).isEmpty else { return [] }
        return (try? await rpc.call(method: "schema.search", params: SearchParam(query: query, limit: 40))) ?? []
    }

    public func formatSQL(in tab: WorkspaceTab) {
        guard let rpc else { return }
        let raw = tab.sqlText
        Task {
            if let res: FormatSQLResponse = try? await rpc.call(method: "query.format", params: SQLTextParam(sql: raw)),
               !res.sql.isEmpty {
                tab.sqlText = res.sql + "\n"
                tab.isModified = true
                await lintSQL(in: tab)
                statusMessage = "Formatted SQL"
            }
        }
    }

    public func refreshHistory() async {
        guard let rpc else { return }
        if let list: [HistoryEntry] = try? await rpc.call(
            method: "history.list",
            params: HistoryListParams(connectionId: "", limit: 100)
        ) {
            self.history = list
        }
    }

    // MARK: - Workspace Preferences & Table Management (Phase 9)

    public func saveWorkspaceSettings(_ settings: WorkspaceSettings) async throws -> WorkspaceSettings {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let saved: WorkspaceSettings = try await rpc.call(method: "settings.save", params: settings)
        self.workspaceSettings = saved
        statusMessage = "Saved workspace preferences"
        return saved
    }

    public func duplicateTable(_ req: DuplicateTableRequest) async throws -> DuplicateTableResult {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: DuplicateTableResult = try await rpc.call(method: "schema.duplicateTable", params: req)
        await loadTables(connectionId: req.connectionId, database: req.database ?? "", schema: req.schema ?? "")
        statusMessage = "Duplicated \(res.sourceTable) → \(res.targetTable) (\(res.copiedRows) rows in \(res.durationMs) ms)"
        return res
    }

    public func renameTable(_ req: RenameTableRequest) async throws {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let _: RenamedResponse = try await rpc.call(method: "schema.renameTable", params: req)
        await loadTables(connectionId: req.connectionId, database: req.database ?? "", schema: req.schema ?? "")
        statusMessage = "Renamed table \(req.oldName) → \(req.newName)"
    }

    // MARK: - Column Lineage, Pinned Objects & Namespace DDL (Phase 10)

    public func analyzeLineage(sql: String) async throws -> LineageGraph {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        return try await rpc.call(method: "query.lineage", params: SQLTextParam(sql: sql))
    }

    public func openLineageAnalyzer(sql: String) {
        self.lineageSQL = sql
        self.showLineageSheet = true
    }

    public func pinnedItemID(connectionId: String, database: String, schema: String, name: String) -> String {
        "\(connectionId)|\(database)|\(schema)|\(name)"
    }

    public func isPinned(connectionId: String, database: String, schema: String, name: String) -> Bool {
        let id = pinnedItemID(connectionId: connectionId, database: database, schema: schema, name: name)
        return pinnedItems.contains(where: { $0.id == id })
    }

    public func togglePin(connectionId: String, database: String, schema: String, name: String, kind: String = "table") async {
        guard let rpc else { return }
        let id = pinnedItemID(connectionId: connectionId, database: database, schema: schema, name: name)
        if pinnedItems.contains(where: { $0.id == id }) {
            let _: UnpinnedResponse? = try? await rpc.call(method: "pinned.unpin", params: IDParam(id: id))
            pinnedItems.removeAll { $0.id == id }
            statusMessage = "Unpinned \(name)"
        } else {
            let req = PinnedItem(
                id: id,
                connectionId: connectionId,
                database: database.isEmpty ? nil : database,
                schema: schema.isEmpty ? nil : schema,
                name: name,
                kind: kind,
                pinnedAt: nil
            )
            if let saved: PinnedItem = try? await rpc.call(method: "pinned.pin", params: req) {
                pinnedItems.insert(saved, at: 0)
                statusMessage = "Pinned \(name)"
            }
        }
    }

    public func executeNamespaceDDL(_ req: NamespaceDDLRequest) async throws {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: DDLResponse = try await rpc.call(method: "schema.namespaceDDL", params: req)
        if let conn = connection(for: req.connectionId) {
            await loadDatabases(for: conn)
            if let db = req.database, !db.isEmpty {
                await loadSchemas(connectionId: req.connectionId, database: db)
            }
        }
        statusMessage = "Executed: \(res.ddl)"
    }

    // MARK: - SSH Discovery, DBeaver/Navicat Importer, Encrypted Vault & NoSQL Consoles (Phase 11)

    public func loadSSHConfigHosts() async {
        guard let rpc else { return }
        if let hosts: [SSHConfigHost] = try? await rpc.call(method: "ssh.listConfigHosts", params: EmptySSHParams()) {
            self.sshConfigHosts = hosts
        }
    }

    public func importExternalProfiles(content: String, format: String = "auto") async throws -> ExternalImportResult {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: ExternalImportResult = try await rpc.call(
            method: "connection.importExternal",
            params: ExternalImportParams(content: content, format: format)
        )
        self.connections = try await rpc.callVoidParams(method: "connection.list")
        statusMessage = "Imported \(res.imported) connection(s) from \(res.format.uppercased())"
        return res
    }

    public func exportEncryptedVault(passphrase: String) async throws -> String {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: VaultExportResponse = try await rpc.call(method: "vault.export", params: VaultPassphraseParams(passphrase: passphrase))
        return res.vault
    }

    public func importEncryptedVault(vaultJSON: String, passphrase: String) async throws -> VaultImportResult {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: VaultImportResult = try await rpc.call(
            method: "vault.import",
            params: VaultImportParams(vault: vaultJSON, passphrase: passphrase)
        )
        self.connections = try await rpc.callVoidParams(method: "connection.list")
        self.savedQueries = (try? await rpc.callVoidParams(method: "savedQuery.list")) ?? []
        if let loaded: WorkspaceSettings = try? await rpc.callVoidParams(method: "settings.get") {
            self.workspaceSettings = loaded
        }
        statusMessage = "Restored \(res.connectionsImported) connection(s) from encrypted vault"
        return res
    }

    public func redisRunCommand(connectionId: String, command: String) async throws -> RedisCommandResult {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        return try await rpc.call(method: "redis.command", params: RedisCommandParams(connectionId: connectionId, command: command))
    }

    public func mongoAggregate(connectionId: String, database: String, collection: String, pipelineJson: String, limit: Int64 = 100) async throws -> [MongoDocument] {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        return try await rpc.call(
            method: "mongo.aggregate",
            params: MongoAggregateParams(connectionId: connectionId, database: database, collection: collection, pipelineJson: pipelineJson, limit: limit)
        )
    }

    public func handleDeepLink(url: URL) async {
        if url.isFileURL {
            await handleDroppedFile(url: url)
            return
        }
        guard url.scheme?.lowercased() == "tawon" else { return }
        do {
            let parsed = try await parseConnectionURI(url.absoluteString)
            editingConnection = parsed
            showConnectionSheet = true
            statusMessage = "Loaded connection from tawon:// deep link"
        } catch {
            statusMessage = "Invalid tawon:// link: \(error.localizedDescription)"
        }
    }

    // MARK: - Scheduled Backups, Task History, SQL Folder Batch & Redis Pub/Sub (Phase 11b)

    public func refreshTaskHistory(limit: Int = 100) async {
        guard let rpc else { return }
        if let list: [TaskEntry] = try? await rpc.call(method: "tasks.list", params: LimitOnlyParams(limit: limit)) {
            self.taskEntries = list
        }
    }

    public func clearTaskHistory() async {
        guard let rpc else { return }
        let _: ClearedResponse? = try? await rpc.callVoidParams(method: "tasks.clear")
        await refreshTaskHistory()
    }

    public func refreshBackupSchedules() async {
        guard let rpc else { return }
        if let list: [BackupSchedule] = try? await rpc.callVoidParams(method: "backup.listSchedules") {
            self.backupSchedules = list
        }
    }

    public func saveBackupSchedule(_ sched: BackupSchedule) async throws -> BackupSchedule {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let saved: BackupSchedule = try await rpc.call(method: "backup.saveSchedule", params: sched)
        await refreshBackupSchedules()
        return saved
    }

    public func deleteBackupSchedule(id: String) async {
        guard let rpc else { return }
        let _: DeleteResponse? = try? await rpc.call(method: "backup.deleteSchedule", params: IDParam(id: id))
        await refreshBackupSchedules()
    }

    public func runBackupScheduleNow(id: String) async throws -> DumpDatabaseResult {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: DumpDatabaseResult = try await rpc.call(method: "backup.runScheduleNow", params: IDParam(id: id))
        await refreshBackupSchedules()
        await refreshTaskHistory()
        statusMessage = "Backup completed: \(res.tableCount) tables (\(res.rowCount) rows)"
        return res
    }

    public func listSQLFiles(dirPath: String) async throws -> [SQLFileEntry] {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        return try await rpc.call(method: "sqlfolder.list", params: DirPathParams(dirPath: dirPath))
    }

    public func runSQLFolderBatch(_ req: SQLFolderBatchRequest) async throws -> SQLFolderBatchResult {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: SQLFolderBatchResult = try await rpc.call(method: "sqlfolder.runBatch", params: req)
        await refreshTaskHistory()
        statusMessage = "SQL folder batch: \(res.succeededFiles)/\(res.totalFiles) files succeeded"
        return res
    }

    public func redisPublish(connectionId: String, channel: String, payload: String) async throws -> Int64 {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        let res: RedisPublishResponse = try await rpc.call(
            method: "redis.publish",
            params: RedisPublishParams(connectionId: connectionId, channel: channel, payload: payload)
        )
        return res.receivers
    }

    public func redisListChannels(connectionId: String, pattern: String = "*") async throws -> [String] {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        return try await rpc.call(method: "redis.channels", params: RedisChannelsParams(connectionId: connectionId, pattern: pattern))
    }

    public func redisPollPubSub(connectionId: String, channels: [String], durationMs: Int = 2000) async throws -> [RedisPubSubMessage] {
        guard let rpc else { throw NSError(domain: "Tawon", code: 1, userInfo: [NSLocalizedDescriptionKey: "Engine not running"]) }
        return try await rpc.call(
            method: "redis.pollPubSub",
            params: RedisPollPubSubParams(connectionId: connectionId, channels: channels, durationMs: durationMs)
        )
    }
}

// MARK: - Internal RPC Param/Response Helpers

private struct IDParam: Encodable, Sendable { let id: String }
private struct ConnectionIDParam: Encodable, Sendable { let connectionId: String }
private struct CancelParam: Encodable, Sendable { let requestId: String }
private struct SchemaListParams: Encodable, Sendable { let connectionId: String; let database: String }
private struct TableListParams: Encodable, Sendable { let connectionId: String; let database: String; let schema: String }
private struct TableStructureParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let schema: String
    let table: String
}
private struct HistoryListParams: Encodable, Sendable { let connectionId: String; let limit: Int }
private struct TxBeginParams: Encodable, Sendable {
    let tabId: String
    let connectionId: String
    let database: String
    let schema: String
}
private struct TxTabParam: Encodable, Sendable { let tabId: String }
private struct SearchParam: Encodable, Sendable { let query: String; let limit: Int }
private struct ImportJSONParam: Encodable, Sendable { let json: String }
private struct ExportJSONResponse: Decodable, Sendable { let json: String }
private struct ImportJSONResponse: Decodable, Sendable { let imported: Int }
private struct ExecuteSQLFileParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let schema: String
    let filePath: String
}
private struct RedisScanParams: Encodable, Sendable { let connectionId: String; let pattern: String; let limit: Int }
private struct RedisKeyParam: Encodable, Sendable { let connectionId: String; let key: String }
private struct RedisSetParams: Encodable, Sendable { let connectionId: String; let key: String; let value: String; let ttlSeconds: Int64 }
private struct RedisTTLParams: Encodable, Sendable { let connectionId: String; let key: String; let ttlSeconds: Int64 }
private struct OKResponse: Decodable, Sendable { let ok: Bool }
private struct DeleteResponse: Decodable, Sendable { let deleted: Bool }
private struct DisconnectResponse: Decodable, Sendable { let disconnected: Bool }
private struct CancelResponse: Decodable, Sendable { let canceled: Bool }
private struct KillProcessParams: Encodable, Sendable { let connectionId: String; let processId: String }
private struct KillProcessResponse: Decodable, Sendable { let killed: Bool }
private struct MongoFindParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let collection: String
    let filterJson: String
    let sortJson: String
    let limit: Int64
    let skip: Int64
}
private struct MongoInsertParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let collection: String
    let docJson: String
}
private struct MongoInsertResponse: Decodable, Sendable { let id: String }
private struct MongoUpdateParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let collection: String
    let id: String
    let docJson: String
}
private struct MongoDeleteParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let collection: String
    let id: String
}
private struct UpdatedResponse: Decodable, Sendable { let updated: Bool }
private struct SaveTabsParams: Encodable, Sendable { let tabs: [SavedTabState] }
private struct SavedResponse: Decodable, Sendable { let saved: Bool }
private struct SQLTextParam: Encodable, Sendable { let sql: String }
private struct URIParam: Encodable, Sendable { let uri: String }
private struct FormatSQLResponse: Decodable, Sendable { let sql: String }
private struct TruncateResponse: Decodable, Sendable { let truncated: Bool }
private struct DropResponse: Decodable, Sendable { let dropped: Bool }
private struct RenamedResponse: Decodable, Sendable { let renamed: Bool }
private struct UnpinnedResponse: Decodable, Sendable { let unpinned: Bool }
private struct DDLResponse: Decodable, Sendable { let ddl: String }
private struct EmptySSHParams: Encodable, Sendable {}
private struct ExternalImportParams: Encodable, Sendable { let content: String; let format: String }
private struct VaultPassphraseParams: Encodable, Sendable { let passphrase: String }
private struct VaultExportResponse: Decodable, Sendable { let vault: String }
private struct VaultImportParams: Encodable, Sendable { let vault: String; let passphrase: String }
private struct RedisCommandParams: Encodable, Sendable { let connectionId: String; let command: String }
private struct MongoAggregateParams: Encodable, Sendable {
    let connectionId: String
    let database: String
    let collection: String
    let pipelineJson: String
    let limit: Int64
}
private struct LimitOnlyParams: Encodable, Sendable { let limit: Int }
private struct ClearedResponse: Decodable, Sendable { let cleared: Bool }
private struct DirPathParams: Encodable, Sendable { let dirPath: String }
private struct RedisPublishParams: Encodable, Sendable { let connectionId: String; let channel: String; let payload: String }
private struct RedisPublishResponse: Decodable, Sendable { let receivers: Int64 }
private struct RedisChannelsParams: Encodable, Sendable { let connectionId: String; let pattern: String }
private struct RedisPollPubSubParams: Encodable, Sendable { let connectionId: String; let channels: [String]; let durationMs: Int }
