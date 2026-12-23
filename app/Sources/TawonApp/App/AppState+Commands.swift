import AppKit
import SwiftUI

extension AppState {
    /// Single entry point for menus, toolbar buttons, and editor shortcuts.
    func perform(_ command: AppCommand) {
        // Menu keys still fire while a sheet is up. They must not act on the workspace behind it.
        guard NSApp.keyWindow?.sheetParent == nil else { return }
        let tab = activeTab
        let query = tab?.kind == .queryConsole ? tab : nil

        switch command {
        // Run
        case .execute:
            if let query { run(query) }
        case .executeAll:
            if let query { Task { await executeScript(in: query) } }
        case .executeInNewResultTab:
            if let query { Task { await executeActiveStatement(in: query, sqlOverride: query.statementToRun, inNewResultTab: true) } }
        case .explain:
            if focusArea == .sidebar, let connection = connection(for: selectedConnectionID) {
                editingConnection = connection
                showConnectionSheet = true
            } else if let query {
                Task { await explainActiveStatement(in: query) }
            }
        case .formatSQL:
            if let query { formatSQL(in: query) }

        // Shared keys whose target depends on where the focus is
        case .selectStatement:
            if focusArea == .sidebar, let connection = connection(for: selectedConnectionID) {
                Task { await disconnect(connection) }
            } else {
                query?.editor?.perform(.selectStatement)
            }
        case .duplicateLine:
            if let tab, tab.kind == .tableData || focusArea == .grid { duplicateSelectedRow(in: tab) } else { query?.editor?.perform(command) }
        case .save:
            if let tab, tab.totalStagedChanges > 0 {
                Task { await previewStagedMutations(for: tab) }
            } else if let query {
                saveToLibrary(query)
            }
        case .find:
            if focusArea == .sidebar || query == nil {
                sidebarVisible = true
                focusSidebarSearch = true
            } else {
                query?.editor?.perform(.find)
            }
        case .replace:
            if let query, focusArea == .editor { query.editor?.perform(.replace) } else { refreshActiveData() }
        case .refresh:
            refreshActiveData()
        case .goToLine:
            query?.showGoToLine = true
        case .expandStar:
            query?.editor?.perform(command, columns: query?.connectionId.flatMap { completionCatalogByConn[$0]?.columns } ?? [:])

        // Workspace
        case .newQuery: openNewQueryTab()
        case .quickOpen, .globalSearch: showCommandPalette = true
        case .settings: showSettingsSheet = true
        case .toggleSidebar: sidebarVisible.toggle()
        case .closeTab:
            if let tab { closeTab(tab) } else { NSApp.keyWindow?.performClose(nil) }
        case .closeOtherTabs:
            if let tab { closeOtherTabs(than: tab) }
        case .reopenClosedTab: reopenClosedTab()
        case .closeWindow: NSApp.keyWindow?.performClose(nil)
        case .nextTab, .tabSwitcher: selectTab(offset: 1)
        case .previousTab, .tabSwitcherBack: selectTab(offset: -1)
        case .tabHistoryBack: travelTabHistory(by: -1)
        case .tabHistoryForward: travelTabHistory(by: 1)
        case .pickConnection: query?.openPicker = .connection
        case .pickDatabase: query?.openPicker = .database
        case .pickSchema: query?.openPicker = .schema
        case .zoomIn: setEditorFontSize(workspaceSettings.editorFontSize + 1)
        case .zoomOut: setEditorFontSize(workspaceSettings.editorFontSize - 1)
        case .zoomReset: setEditorFontSize(WorkspaceSettings.default.editorFontSize)

        // Tables
        case .editTableStructure, .viewTableStructure:
            let front = tab.flatMap { t in t.table.map { TableRef(connectionId: t.connectionId ?? "", database: t.database ?? "", schema: t.schema ?? "", table: $0) } }
            let target = command == .viewTableStructure || focusArea == .sidebar ? (selectedTable ?? front) : (front ?? selectedTable)
            if let target { openStructure(target) }
        case .createTable:
            if let target = selectedTable {
                createTableTarget = (target.connectionId, target.database, target.schema)
            } else if let connection = connection(for: selectedConnectionID) {
                createTableTarget = (connection.id, connection.database ?? databasesByConn[connection.id]?.first?.name ?? "", "")
            }
        case .createDatabase:
            if let connection = connection(for: selectedConnectionID), connection.readOnly != true {
                pendingNamespaceDDL = ("create_database", connection.id, "", "")
            }

        // Everything else edits text or moves the caret
        default:
            query?.editor?.perform(command)
        }
    }

    func run(_ tab: WorkspaceTab) {
        let sql = tab.statementToRun
        Task { await executeActiveStatement(in: tab, sqlOverride: sql) }
    }

    func stop(_ tab: WorkspaceTab) {
        guard let requestId = tab.activeRequestId else { return }
        Task { await cancelQuery(requestId: requestId) }
    }

    func refreshActiveData() {
        guard let tab = activeTab else { return }
        switch tab.kind {
        case .tableData:
            guard tab.totalStagedChanges == 0 else {
                statusMessage = "Save or roll back the pending changes before refreshing"
                return
            }
            Task { await reloadTableData(for: tab) }
        case .tableStructure:
            Task { await reloadTableStructure(for: tab) }
        default:
            break
        }
    }

    func saveToLibrary(_ tab: WorkspaceTab) {
        Task {
            await saveSnippet(name: tab.title, sql: tab.sqlText, connectionId: tab.connectionId)
            tab.isModified = false
        }
    }

    func openStructure(_ ref: TableRef) {
        Task { await openTableStructureTab(connectionId: ref.connectionId, database: ref.database, schema: ref.schema, table: ref.table) }
    }

    /// Stages a copy of the selected row as an INSERT. Primary keys are left out so the database assigns new ones.
    func duplicateSelectedRow(in tab: WorkspaceTab) {
        guard let result = tab.result, result.editable, let row = tab.selectedCell?.row, result.rows.indices.contains(row) else { return }
        var draft: [String: String] = [:]
        for (column, cell) in zip(result.columns, result.rows[row]) where column.primaryKey != true && cell.kind != .null {
            draft[column.name] = cell.display
        }
        guard !draft.isEmpty else { return }
        tab.stagedInserts.append(draft)
    }

    /// Expands the tree down to the active tab's table and scrolls to it.
    func locateActiveTab() {
        guard let tab = activeTab, let connection = connection(for: tab.connectionId) else { return }
        sidebarVisible = true
        selectedConnectionID = connection.id
        if let folder = connection.folder { collapsedFolders.remove(folder) }
        guard connectedIDs.contains(connection.id) else {
            sidebarScrollTarget = connection.id
            return
        }
        expandedNodes.insert(connection.id)
        guard let table = tab.table, let database = tab.database else {
            sidebarScrollTarget = connection.id
            return
        }
        let schema = tab.schema ?? ""
        expandedNodes.insert("\(connection.id)|\(database)")
        if !schema.isEmpty { expandedNodes.insert("\(connection.id)|\(database)|\(schema)") }
        selectedTable = TableRef(connectionId: connection.id, database: database, schema: schema, table: table)
        Task {
            if !schema.isEmpty { await loadSchemas(connectionId: connection.id, database: database) }
            await loadTables(connectionId: connection.id, database: database, schema: schema)
            sidebarScrollTarget = "\(connection.id)|\(database)|\(schema)|\(table)"
        }
    }

    func collapseSidebar() {
        expandedNodes.removeAll()
        collapsedFolders = Set(folderNames)
    }

    var folderNames: [String] {
        Set(connections.compactMap { $0.folder?.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty } + emptyFolders)
            .sorted { $0.localizedCaseInsensitiveCompare($1) == .orderedAscending }
    }

    func move(_ connection: ConnectionConfig, toFolder folder: String?) {
        var updated = connection
        updated.folder = folder
        if let previous = connection.folder, !previous.isEmpty,
           !connections.contains(where: { $0.id != connection.id && $0.folder == previous }), !emptyFolders.contains(previous) {
            emptyFolders.append(previous)
        }
        emptyFolders.removeAll { $0 == folder }
        Task { await saveConnection(updated) }
    }

    func refreshConnectedDatabases() {
        Task {
            for connection in connections where connectedIDs.contains(connection.id) {
                await loadDatabases(for: connection)
            }
        }
    }

    func toggle(_ panel: RightPanel) {
        rightPanel = rightPanel == panel ? nil : panel
        if rightPanel == .history { Task { await refreshHistory() } }
    }

    /// Loads SQL into the active editor when it is empty, else into a new tab.
    @discardableResult
    func openSQL(_ sql: String, title: String?, connectionId: String?) -> WorkspaceTab {
        let tab: WorkspaceTab
        if let active = activeTab, active.kind == .queryConsole, active.sqlText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
            tab = active
            if let connectionId { tab.connectionId = connectionId }
        } else {
            tab = openNewQueryTab(connection: connection(for: connectionId))
        }
        tab.sqlText = sql
        if let title { tab.title = title }
        tab.isModified = false
        scheduleSaveWorkspaceTabs()
        return tab
    }

    func openSQLFile() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.init(filenameExtension: "sql") ?? .plainText, .plainText]
        guard panel.runModal() == .OK, let url = panel.url else { return }
        openSQLFile(at: url)
    }

    func openSQLFile(at url: URL) {
        do {
            openSQL(try String(contentsOf: url, encoding: .utf8), title: url.lastPathComponent, connectionId: nil)
        } catch {
            statusMessage = "Opening \(url.lastPathComponent) failed: \(error.localizedDescription)"
        }
    }

    func saveSQLFile(_ tab: WorkspaceTab) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = tab.title.hasSuffix(".sql") ? tab.title : "\(tab.title).sql"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        do {
            try tab.sqlText.write(to: url, atomically: true, encoding: .utf8)
            tab.isModified = false
        } catch {
            statusMessage = "Saving failed: \(error.localizedDescription)"
        }
    }

    func openDataFile() {
        let panel = NSOpenPanel()
        guard panel.runModal() == .OK, let url = panel.url else { return }
        Task { await handleDroppedFile(url: url) }
    }

    func importConnectionsFromFile() {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.json]
        guard panel.runModal() == .OK, let url = panel.url, let content = try? String(contentsOf: url, encoding: .utf8) else { return }
        Task { await importConnectionsJSON(content) }
    }

    func exportConnectionsToFile() {
        Task {
            guard let json = await exportConnectionsJSON() else { return }
            let panel = NSSavePanel()
            panel.nameFieldStringValue = "tawon-connections.json"
            guard panel.runModal() == .OK, let url = panel.url else { return }
            do {
                try json.write(to: url, atomically: true, encoding: .utf8)
                statusMessage = "Exported connections to \(url.lastPathComponent)"
            } catch {
                statusMessage = "Export failed: \(error.localizedDescription)"
            }
        }
    }

    func newConnection() {
        editingConnection = nil
        showConnectionSheet = true
    }

    /// The connection that tools such as the ER diagram or server monitor should open on.
    var contextConnection: ConnectionConfig? {
        connection(for: activeTab?.connectionId) ?? connection(for: selectedConnectionID)
    }

    func withContextConnection(_ action: @escaping @MainActor (ConnectionConfig) async -> Void) {
        guard let connection = contextConnection else {
            statusMessage = "Select a connection first"
            return
        }
        Task { await action(connection) }
    }

    func setConnection(_ connection: ConnectionConfig, for tab: WorkspaceTab) {
        guard !tab.txActive else {
            statusMessage = "Commit or roll back the transaction before switching connection"
            return
        }
        tab.connectionId = connection.id
        tab.database = connection.database
        tab.schema = nil
        selectedConnectionID = connection.id
        scheduleSaveWorkspaceTabs()
        if !connectedIDs.contains(connection.id) { Task { await connect(connection) } }
    }

    func setDatabase(_ database: String?, schema: String? = nil, for tab: WorkspaceTab) {
        guard !tab.txActive else {
            statusMessage = "Commit or roll back the transaction before switching database"
            return
        }
        tab.database = database
        tab.schema = schema
        scheduleSaveWorkspaceTabs()
        guard let connectionId = tab.connectionId, let database else { return }
        Task {
            if engineSpec(for: connection(for: connectionId)?.engine ?? .sqlite)?.capabilities.schemas == true {
                await loadSchemas(connectionId: connectionId, database: database)
            }
            await refreshCompletionCatalog(connectionId: connectionId, database: database, schema: schema ?? "")
        }
    }

    private func setEditorFontSize(_ size: Int) {
        var updated = workspaceSettings
        updated.editorFontSize = min(max(size, 10), 24)
        workspaceSettings = updated
        Task { _ = try? await saveWorkspaceSettings(updated) }
    }
}
