import AppKit
import SwiftUI

/// Connection tree, laid straight on the window canvas.
struct ConnectionSidebarView: View {
    @Bindable var state: AppState
    @LocalState private var searchText = ""
    @LocalState private var useRegex = false
    @LocalState private var envFilter: EnvironmentTag?
    @LocalState private var connectedOnly = false
    @LocalState private var sortByType = false
    @LocalState private var showNewGroup = false
    @LocalState private var newGroupName = ""
    @FocusState private var searchFocused: Bool

    var body: some View {
        VStack(spacing: 0) {
            header
            searchRow
            tree
            if let endpointLabel { footer(endpointLabel) }
        }
        .alert("New Group", isPresented: $showNewGroup) {
            TextField("Name", text: $newGroupName)
            Button("Cancel", role: .cancel) {}
            Button("Create") {
                let name = newGroupName.trimmingCharacters(in: .whitespaces)
                if !name.isEmpty, !state.folderNames.contains(name) { state.emptyFolders.append(name) }
            }
        }
        .onChange(of: state.focusSidebarSearch) { _, requested in
            guard requested else { return }
            state.focusSidebarSearch = false
            searchFocused = true
        }
    }

    private var header: some View {
        HStack(spacing: 2) {
            WindowDragArea().frame(maxWidth: .infinity, maxHeight: .infinity)
            Menu {
                Button("New Connection…", systemImage: "externaldrive.badge.plus") { state.newConnection() }
                Button("New Query", systemImage: "terminal") { state.perform(.newQuery) }
                Button("New Group…", systemImage: "folder.badge.plus") {
                    newGroupName = ""
                    showNewGroup = true
                }
                Divider()
                Menu("Import", systemImage: "square.and.arrow.down") { ImportConnectionItems(state: state) }
                Menu("Export", systemImage: "square.and.arrow.up") {
                    Button("Export Connections…") { state.exportConnectionsToFile() }
                    Button("Export Encrypted Vault…") {
                        state.vaultSheetInitialVaultTab = true
                        state.showVaultImportSheet = true
                    }
                }
            } label: {
                ChromeGlyph(icon: "plus", size: 28, glyph: 14)
            }
            .chromeMenu()
            .help("New connection, query, or group")
            ChromeIconButton(icon: "sidebar.left", help: AppCommand.toggleSidebar.help("Hide sidebar"), size: 28, glyph: 14) { state.sidebarVisible = false }
        }
        .padding(.trailing, 2)
        .frame(height: WorkspaceView.topRowHeight)
    }

    private var searchRow: some View {
        SearchField(text: $searchText, prompt: "Search") {
            Menu {
                Picker("Environment", selection: $envFilter) {
                    Text("All Environments").tag(EnvironmentTag?.none)
                    ForEach(EnvironmentTag.allCases) { Text($0.label).tag(EnvironmentTag?.some($0)) }
                }
                Picker("Sort", selection: $sortByType) {
                    Text("Name").tag(false)
                    Text("Type").tag(true)
                }
                Toggle("Only Connected", isOn: $connectedOnly)
                Toggle("Search with Regular Expression", isOn: $useRegex)
                Divider()
                Button("Locate Active Tab") { state.locateActiveTab() }.disabled(state.activeTab?.connectionId == nil)
                Button("Collapse All") { state.collapseSidebar() }
                Button("Refresh") { state.refreshConnectedDatabases() }
            } label: {
                ChromeGlyph(icon: "line.3.horizontal.decrease", size: 20, glyph: 11, tint: hasFilter ? .accentColor : TawonTheme.mutedForeground)
            }
            .chromeMenu()
            .help("Sort and filter")
        }
        .focused($searchFocused)
        .padding(.leading, 10)
        .padding(.trailing, 2)
        .padding(.bottom, 8)
    }

    private var hasFilter: Bool { envFilter != nil || connectedOnly || sortByType || useRegex }

    private var tree: some View {
        ScrollViewReader { proxy in
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 0) {
                    if !state.pinnedItems.isEmpty { PinnedSidebarSection(state: state) }

                    let shown = filteredConnections
                    ForEach(state.folderNames, id: \.self) { folder in
                        let items = shown.filter { trimmedFolder($0) == folder }
                        if !items.isEmpty || !isFiltering {
                            folderRow(folder, count: items.count)
                            if !state.collapsedFolders.contains(folder) || isFiltering {
                                ForEach(items) { connection in
                                    row(connection).padding(.leading, 12).id(connection.id)
                                }
                            }
                        }
                    }
                    ForEach(shown.filter { trimmedFolder($0).isEmpty }) { connection in
                        row(connection).id(connection.id)
                    }

                    if shown.isEmpty {
                        Text(state.connections.isEmpty ? "No connections yet. Add one with the + button." : "No matching connections.")
                            .font(.system(size: 12))
                            .foregroundStyle(TawonTheme.mutedForeground)
                            .padding(12)
                    }
                }
                .padding(.leading, 6)
                .padding(.bottom, 8)
            }
            .onChange(of: state.sidebarScrollTarget) { _, target in
                guard let target else { return }
                state.sidebarScrollTarget = nil
                withAnimation(.easeOut(duration: 0.15)) { proxy.scrollTo(target, anchor: .center) }
            }
        }
        .frame(maxHeight: .infinity)
    }

    private func footer(_ endpoint: String) -> some View {
        HStack(spacing: 6) {
            Image(systemName: "server.rack").font(.system(size: 10))
            Text(endpoint)
                .font(.system(size: 11))
                .monospacedDigit()
                .lineLimit(1)
                .truncationMode(.middle)
                .textSelection(.enabled)
            Spacer(minLength: 0)
        }
        .foregroundStyle(.secondary)
        .padding(.leading, 14)
        .frame(height: 32)
    }

    private func row(_ connection: ConnectionConfig) -> some View {
        SidebarConnectionRow(state: state, conn: connection, searchFilter: searchText, useRegex: useRegex)
    }

    private func folderRow(_ folder: String, count: Int) -> some View {
        SidebarRow(depth: 0, isExpanded: !state.collapsedFolders.contains(folder), icon: "folder", tint: TawonTheme.mutedForeground, title: folder) {
            Text("\(count)").font(.system(size: 11)).monospacedDigit().foregroundStyle(TawonTheme.mutedForeground)
        } action: {
            if state.collapsedFolders.remove(folder) == nil { state.collapsedFolders.insert(folder) }
        }
        .contextMenu {
            Button("Remove Group") {
                for connection in state.connections where trimmedFolder(connection) == folder { state.move(connection, toFolder: nil) }
                state.emptyFolders.removeAll { $0 == folder }
            }
            .disabled(count > 0)
        }
        .dropDestination(for: String.self) { ids, _ in
            guard let connection = ids.first.flatMap({ state.connection(for: $0) }) else { return false }
            state.move(connection, toFolder: folder)
            return true
        }
    }

    private var endpointLabel: String? {
        guard let connection = state.connection(for: state.selectedConnectionID ?? state.activeTab?.connectionId) else { return nil }
        if connection.engine == .sqlite { return (connection.filePath as NSString?)?.lastPathComponent ?? "sqlite" }
        let host = connection.host ?? "127.0.0.1"
        let port = connection.port ?? state.engineSpec(for: connection.engine)?.defaultPort ?? 0
        return port > 0 ? "\(host):\(port)" : host
    }

    private var isFiltering: Bool { !searchText.isEmpty || envFilter != nil || connectedOnly }

    private func trimmedFolder(_ connection: ConnectionConfig) -> String {
        (connection.folder ?? "").trimmingCharacters(in: .whitespaces)
    }

    private var filteredConnections: [ConnectionConfig] {
        let needle = searchText.trimmingCharacters(in: .whitespaces)
        let shown = state.connections.filter { connection in
            if let envFilter, (connection.environment ?? .development) != envFilter { return false }
            if connectedOnly, !state.connectedIDs.contains(connection.id) { return false }
            guard !needle.isEmpty else { return true }
            if [connection.name, connection.engine.rawValue, connection.folder ?? ""].contains(where: { matches($0, needle) }) { return true }
            return state.tablesByKey.contains { key, tables in
                key.hasPrefix(connection.id + "|") && tables.contains { matches($0.name, needle) }
            }
        }
        return sortByType ? shown.sorted { ($0.engine.rawValue, $0.name) < ($1.engine.rawValue, $1.name) } : shown
    }

    private func matches(_ text: String, _ pattern: String) -> Bool {
        useRegex ? text.range(of: pattern, options: [.regularExpression, .caseInsensitive]) != nil : text.localizedCaseInsensitiveContains(pattern)
    }
}

/// 28pt tree row. `isExpanded` nil means a leaf.
private struct SidebarRow<Trailing: View>: View {
    let depth: Int
    var isExpanded: Bool?
    let icon: String
    var tint: Color = TawonTheme.mutedForeground
    let title: String
    var isSelected = false
    var isDimmed = false
    @ViewBuilder let trailing: Trailing
    let action: () -> Void
    @LocalState private var isHovered = false

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: isExpanded == true ? "chevron.down" : "chevron.right")
                .font(.system(size: 8.5, weight: .semibold))
                .foregroundStyle(TawonTheme.mutedForeground)
                .frame(width: 12)
                .opacity(isExpanded == nil ? 0 : 1)
            Image(systemName: icon)
                .font(.system(size: 12))
                .foregroundStyle(tint)
                .frame(width: 16)
            Text(title)
                .font(.system(size: 13))
                .foregroundStyle(TawonTheme.foreground.opacity(isDimmed ? 0.75 : 1))
                .lineLimit(1)
                .truncationMode(.tail)
            Spacer(minLength: 4)
            trailing
        }
        .padding(.leading, 4 + CGFloat(depth) * 14)
        .padding(.trailing, 8)
        .frame(height: 28)
        .background(RoundedRectangle(cornerRadius: 7, style: .continuous).fill(isSelected || isHovered ? TawonTheme.accentFill.opacity(isSelected ? 1 : 0.5) : .clear))
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
        .onTapGesture(perform: action)
        .accessibilityElement(children: .combine)
        .accessibilityAddTraits(isSelected ? [.isButton, .isSelected] : .isButton)
        .accessibilityAction { action() }
    }
}

extension AppState {
    /// Clicking the tree moves keyboard focus out of the editor, so shared shortcuts act on the sidebar.
    fileprivate func focusSidebar() {
        NSApp.keyWindow?.makeFirstResponder(nil)
        focusArea = .sidebar
    }

    fileprivate func toggleNode(_ id: String) -> Bool {
        if expandedNodes.remove(id) != nil { return false }
        expandedNodes.insert(id)
        return true
    }
}

private struct SidebarConnectionRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let searchFilter: String
    let useRegex: Bool

    private var isConnected: Bool { state.connectedIDs.contains(conn.id) }
    private var isSelected: Bool { state.selectedConnectionID == conn.id && state.selectedTable == nil }
    private var isExpanded: Bool { state.expandedNodes.contains(conn.id) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SidebarRow(
                depth: 0, isExpanded: isExpanded, icon: conn.engine.symbolName,
                tint: TawonTheme.engineTint(for: conn.engine).opacity(isConnected ? 1 : 0.55),
                title: conn.name, isSelected: isSelected, isDimmed: !isConnected
            ) {
                HStack(spacing: 6) {
                    if conn.readOnly == true {
                        Label("Read-only", systemImage: "lock")
                            .labelStyle(.titleAndIcon)
                            .font(.system(size: 11))
                            .foregroundStyle(TawonTheme.mutedForeground)
                            .fixedSize()
                    } else if conn.environment == .production {
                        Image(systemName: "exclamationmark.triangle")
                            .font(.system(size: 11))
                            .foregroundStyle(TawonTheme.warningAmber)
                            .help("Writable production connection")
                    }
                    if isConnected { Circle().fill(TawonTheme.runGreen).frame(width: 6, height: 6) }
                }
            } action: {
                state.focusSidebar()
                state.selectedConnectionID = conn.id
                state.selectedTable = nil
                toggleExpand()
            }
            .draggable(conn.id)
            .contextMenu {
                if conn.engine == .redis {
                    Button("Open Redis Key Browser") {
                        Task { await state.openRedisBrowserTab(connection: conn) }
                    }
                }
                if conn.engine == .mongodb {
                    Button("Open MongoDB Document Browser") {
                        Task { await state.openMongoBrowserTab(connection: conn) }
                    }
                }
                Button("Server Activity Monitor") {
                    Task { await state.openServerMonitorTab(connection: conn) }
                }
                Button("Dump Database to SQL…") {
                    let panel = NSSavePanel()
                    let dbName = conn.database ?? conn.name
                    panel.nameFieldStringValue = "\(dbName).sql"
                    if panel.runModal() == .OK, let url = panel.url {
                        Task {
                            _ = try? await state.dumpDatabase(DumpDatabaseRequest(
                                connectionId: conn.id,
                                database: conn.database,
                                schema: nil,
                                tables: nil,
                                outputPath: url.path,
                                includeDdl: true,
                                includeData: true,
                                gzip: url.path.lowercased().hasSuffix(".gz"),
                                maxRowsPerTable: 50000
                            ))
                        }
                    }
                }
                if conn.readOnly != true {
                    Button("Restore from .sql / .sql.gz Backup…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            Task {
                                _ = try? await state.restoreDatabase(RestoreDatabaseRequest(
                                    connectionId: conn.id,
                                    database: conn.database,
                                    schema: nil,
                                    filePath: url.path,
                                    stopOnError: false
                                ))
                            }
                        }
                    }
                }
                Button("Generate Schema Documentation…") {
                    state.selectedConnectionID = conn.id
                    state.showSchemaDocsSheet = true
                }
                Divider()
                if isConnected {
                    Button("New Query") { state.openNewQueryTab(connection: conn) }
                    Button("Refresh Databases") { Task { await state.loadDatabases(for: conn) } }
                    Button("Disconnect") { Task { await state.disconnect(conn) } }
                } else {
                    Button("Connect") {
                        state.expandedNodes.insert(conn.id)
                        Task { await state.connect(conn) }
                    }
                }
                if conn.readOnly != true && conn.engine != .sqlite {
                    Button("Create Database…") {
                        state.pendingNamespaceDDL = ("create_database", conn.id, "", "")
                    }
                }
                Divider()
                Menu("Move to Group") {
                    Button("No Group") { state.move(conn, toFolder: nil) }
                    Divider()
                    ForEach(state.folderNames, id: \.self) { folder in
                        Button(folder) { state.move(conn, toFolder: folder) }
                    }
                }
                Button("Edit Connection…") {
                    state.editingConnection = conn
                    state.showConnectionSheet = true
                }
                Button("Delete Connection", role: .destructive) {
                    Task { await state.deleteConnection(conn) }
                }
            }

            if isExpanded {
                let dbs = state.databasesByConn[conn.id] ?? []
                if !isConnected {
                    Text(state.connectingIDs.contains(conn.id) ? "Connecting…" : "Not connected")
                        .font(.system(size: 12))
                        .foregroundStyle(TawonTheme.mutedForeground)
                        .padding(.leading, 38)
                        .frame(height: 26)
                } else if dbs.isEmpty {
                    Text("No databases")
                        .font(.system(size: 12))
                        .foregroundStyle(TawonTheme.mutedForeground)
                        .padding(.leading, 38)
                        .frame(height: 26)
                } else {
                    ForEach(dbs) { db in
                        SidebarDatabaseRow(state: state, conn: conn, db: db, searchFilter: searchFilter, useRegex: useRegex)
                    }
                }
            }
        }
    }

    private func toggleExpand() {
        if state.toggleNode(conn.id), !isConnected {
            Task { await state.connect(conn) }
        }
    }
}

private struct SidebarDatabaseRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let db: DatabaseInfo
    let searchFilter: String
    let useRegex: Bool

    private var nodeID: String { "\(conn.id)|\(db.name)" }
    private var isExpanded: Bool { state.expandedNodes.contains(nodeID) }

    private var supportsSchemas: Bool {
        state.engineSpec(for: conn.engine)?.capabilities.schemas ?? false
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SidebarRow(depth: 1, isExpanded: isExpanded, icon: "cylinder", tint: TawonTheme.amber, title: db.name) {
            } action: {
                state.focusSidebar()
                state.selectedConnectionID = conn.id
                state.selectedTable = nil
                if state.toggleNode(nodeID) {
                    Task {
                        if supportsSchemas {
                            await state.loadSchemas(connectionId: conn.id, database: db.name)
                        } else {
                            await state.loadTables(connectionId: conn.id, database: db.name, schema: "")
                        }
                    }
                }
            }
            .contextMenu {
                Button("New Query") {
                    state.openNewQueryTab(connection: conn, database: db.name)
                }
                Button("Open ER Diagram") {
                    Task { await state.openERDiagramTab(connectionId: conn.id, database: db.name, schema: "") }
                }
                if conn.readOnly != true {
                    Button("Create New Table…") {
                        state.createTableTarget = (conn.id, db.name, "")
                    }
                    if supportsSchemas {
                        Button("Create Schema…") {
                            state.pendingNamespaceDDL = ("create_schema", conn.id, db.name, "")
                        }
                    }
                    Button("Restore .sql / .sql.gz Backup…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            Task {
                                _ = try? await state.restoreDatabase(RestoreDatabaseRequest(
                                    connectionId: conn.id,
                                    database: db.name,
                                    schema: nil,
                                    filePath: url.path,
                                    stopOnError: false
                                ))
                            }
                        }
                    }
                }
                Button("Generate Schema Documentation…") {
                    state.selectedConnectionID = conn.id
                    state.showSchemaDocsSheet = true
                }
                Button("Refresh") {
                    Task {
                        if supportsSchemas {
                            await state.loadSchemas(connectionId: conn.id, database: db.name)
                        } else {
                            await state.loadTables(connectionId: conn.id, database: db.name, schema: "")
                        }
                    }
                }
            }

            if isExpanded {
                if supportsSchemas {
                    let schemas = state.schemasByKey["\(conn.id)|\(db.name)"] ?? []
                    ForEach(schemas) { sc in
                        SidebarSchemaRow(state: state, conn: conn, dbName: db.name, schema: sc, searchFilter: searchFilter, useRegex: useRegex)
                    }
                } else {
                    let tables = filterTables(state.tablesByKey["\(conn.id)|\(db.name)|"] ?? [])
                    ForEach(tables) { tbl in
                        SidebarTableRow(state: state, conn: conn, dbName: db.name, schemaName: "", table: tbl, depth: 2)
                    }
                    let objs = state.objectsByKey["\(conn.id)|\(db.name)|"] ?? []
                    if !objs.isEmpty {
                        SidebarObjectsGroupRow(state: state, conn: conn, dbName: db.name, objects: objs, depth: 2)
                    }
                }
            }
        }
    }

    private func filterTables(_ tables: [TableInfo]) -> [TableInfo] {
        let needle = searchFilter.trimmingCharacters(in: .whitespaces)
        guard !needle.isEmpty else { return tables }
        return tables.filter { tbl in
            if useRegex {
                return tbl.name.range(of: needle, options: [.regularExpression, .caseInsensitive]) != nil
            }
            return tbl.name.localizedCaseInsensitiveContains(needle)
        }
    }
}

private struct SidebarSchemaRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let dbName: String
    let schema: SchemaInfo
    let searchFilter: String
    let useRegex: Bool

    private var nodeID: String { "\(conn.id)|\(dbName)|\(schema.name)" }
    private var isExpanded: Bool { state.expandedNodes.contains(nodeID) }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SidebarRow(depth: 2, isExpanded: isExpanded, icon: "square.stack.3d.up", title: schema.name) {
            } action: {
                state.focusSidebar()
                state.selectedConnectionID = conn.id
                state.selectedTable = nil
                if state.toggleNode(nodeID) {
                    Task { await state.loadTables(connectionId: conn.id, database: dbName, schema: schema.name) }
                }
            }
            .contextMenu {
                Button("New Query") {
                    let tab = state.openNewQueryTab(connection: conn, database: dbName)
                    tab.schema = schema.name
                }
                Button("Open ER Diagram for \(schema.name)") {
                    Task { await state.openERDiagramTab(connectionId: conn.id, database: dbName, schema: schema.name) }
                }
                Button("Refresh") {
                    Task { await state.loadTables(connectionId: conn.id, database: dbName, schema: schema.name) }
                }
            }

            if isExpanded {
                let raw = state.tablesByKey["\(conn.id)|\(dbName)|\(schema.name)"] ?? []
                let needle = searchFilter.trimmingCharacters(in: .whitespaces)
                let tables = needle.isEmpty ? raw : raw.filter {
                    useRegex
                        ? $0.name.range(of: needle, options: [.regularExpression, .caseInsensitive]) != nil
                        : $0.name.localizedCaseInsensitiveContains(needle)
                }
                ForEach(tables) { tbl in
                    SidebarTableRow(state: state, conn: conn, dbName: dbName, schemaName: schema.name, table: tbl, depth: 3)
                }
                let objects = state.objectsByKey[nodeID] ?? []
                if !objects.isEmpty {
                    SidebarObjectsGroupRow(state: state, conn: conn, dbName: dbName, objects: objects, depth: 3)
                }
            }
        }
    }
}

private struct SidebarTableRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let dbName: String
    let schemaName: String
    let table: TableInfo
    let depth: Int

    private var ref: TableRef { TableRef(connectionId: conn.id, database: dbName, schema: schemaName, table: table.name) }

    var body: some View {
        SidebarRow(depth: depth, icon: iconName, tint: TawonTheme.mutedForeground, title: table.name, isSelected: state.selectedTable == ref) {
            if let rows = table.estimatedRows, rows >= 0 {
                Text(rows, format: .number.notation(.compactName))
                    .font(.system(size: 11))
                    .monospacedDigit()
                    .foregroundStyle(TawonTheme.mutedForeground)
            }
        } action: {
            state.focusSidebar()
            state.selectedConnectionID = conn.id
            state.selectedTable = ref
            open()
        }
        .id("\(conn.id)|\(dbName)|\(schemaName)|\(table.name)")
        .contextMenu {
            Button("Open Data") { open() }
            Button("Open in Visual Query Builder") {
                Task {
                    await state.openQueryBuilderTab(
                        connection: conn,
                        database: dbName,
                        schema: schemaName.isEmpty ? nil : schemaName,
                        baseTable: table.name
                    )
                }
            }
            Button("Edit Structure") {
                Task {
                    await state.openTableStructureTab(
                        connectionId: conn.id,
                        database: dbName,
                        schema: schemaName,
                        table: table.name
                    )
                }
            }
            Button("New Query") {
                let tab = state.openNewQueryTab(connection: conn, database: dbName)
                tab.schema = schemaName.isEmpty ? nil : schemaName
                let qualified = schemaName.isEmpty ? table.name : "\(schemaName).\(table.name)"
                tab.sqlText = conn.engine.starterQuery(database: dbName, table: table.name)
                    ?? "SELECT *\nFROM \(qualified)\nLIMIT 100;\n"
            }
            let pinned = state.isPinned(connectionId: conn.id, database: dbName, schema: schemaName, name: table.name)
            Button(pinned ? "Unpin from Sidebar" : "Pin to Top of Sidebar") {
                Task {
                    await state.togglePin(
                        connectionId: conn.id,
                        database: dbName,
                        schema: schemaName,
                        name: table.name,
                        kind: table.tableType.lowercased()
                    )
                }
            }
            Divider()
            Button("Copy Qualified Name") {
                let qualified = schemaName.isEmpty ? table.name : "\(schemaName).\(table.name)"
                NSPasteboard.general.clearContents()
                NSPasteboard.general.setString(qualified, forType: .string)
                state.statusMessage = "Copied \(qualified)"
            }
            Button("Copy CREATE TABLE DDL") {
                Task {
                    if let st = await state.fetchTableStructure(connectionId: conn.id, database: dbName, schema: schemaName, table: table.name),
                       let ddl = st.ddl, !ddl.isEmpty {
                        NSPasteboard.general.clearContents()
                        NSPasteboard.general.setString(ddl, forType: .string)
                        state.statusMessage = "Copied DDL for \(table.name)"
                    }
                }
            }
            if conn.readOnly != true {
                Button("Generate 25 Mock Rows") {
                    Task {
                        _ = try? await state.generateMockData(MockDataRequest(
                            connectionId: conn.id,
                            database: dbName,
                            schema: schemaName.isEmpty ? nil : schemaName,
                            table: table.name,
                            rowCount: 25,
                            seed: nil,
                            dryRun: false
                        ))
                    }
                }
                Divider()
                Button("Duplicate Table…") {
                    state.pendingTableClone = ("duplicate", conn.id, dbName, schemaName, table.name)
                }
                Button("Rename Table…") {
                    state.pendingTableClone = ("rename", conn.id, dbName, schemaName, table.name)
                }
                Divider()
                Button("Truncate Table…", role: .destructive) {
                    state.pendingTableMaintenance = ("truncate", conn.id, dbName, schemaName, table.name)
                }
                Button("Drop Table…", role: .destructive) {
                    state.pendingTableMaintenance = ("drop", conn.id, dbName, schemaName, table.name)
                }
            }
        }
    }

    private func open() {
        Task {
            if conn.engine == .mongodb {
                await state.openMongoBrowserTab(connection: conn, database: dbName, collection: table.name)
            } else {
                await state.openTableDataTab(connectionId: conn.id, database: dbName, schema: schemaName, table: table.name)
            }
        }
    }

    private var iconName: String {
        switch table.tableType.uppercased() {
        case "VIEW", "MATERIALIZED VIEW": return "eye"
        case "COLLECTION": return "doc.on.doc"
        case "KEY": return "key"
        default: return "tablecells"
        }
    }
}

private struct SidebarObjectsGroupRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let dbName: String
    let objects: [DatabaseObject]
    let depth: Int
    @LocalState private var isExpanded: Bool = false
    @LocalState private var expandedGroups: Set<String> = ["VIEW", "TRIGGER", "FUNCTION", "PROCEDURE"]

    private var groupedObjects: [(type: String, items: [DatabaseObject])] {
        let grouped = Dictionary(grouping: objects) { $0.objectType.uppercased() }
        return grouped.keys.sorted().map { ($0, grouped[$0] ?? []) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SidebarRow(depth: depth, isExpanded: isExpanded, icon: "shippingbox", title: "Objects") {
                Text("\(objects.count)").font(.system(size: 11)).monospacedDigit().foregroundStyle(TawonTheme.mutedForeground)
            } action: {
                isExpanded.toggle()
            }

            if isExpanded {
                ForEach(groupedObjects, id: \.type) { group in
                    let open = expandedGroups.contains(group.type)
                    SidebarRow(depth: depth + 1, isExpanded: open, icon: objectIcon(group.type), title: "\(group.type.capitalized)s") {
                        Text("\(group.items.count)").font(.system(size: 11)).monospacedDigit().foregroundStyle(TawonTheme.mutedForeground)
                    } action: {
                        if open { expandedGroups.remove(group.type) } else { expandedGroups.insert(group.type) }
                    }

                    if open {
                        ForEach(group.items) { obj in
                            SidebarRow(depth: depth + 2, icon: objectIcon(obj.objectType), title: obj.name) {
                            } action: {
                                openObjectSource(obj)
                            }
                            .contextMenu {
                                Button("Open Source / DDL Editor") {
                                    openObjectSource(obj)
                                }
                                if let def = obj.definition, !def.isEmpty {
                                    Button("Copy DDL") {
                                        NSPasteboard.general.clearContents()
                                        NSPasteboard.general.setString(def, forType: .string)
                                        state.statusMessage = "Copied \(obj.name) DDL"
                                    }
                                    if obj.objectType.uppercased() == "VIEW" {
                                        Button("Analyze Column Lineage…") {
                                            state.openLineageAnalyzer(sql: def)
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }

    private func openObjectSource(_ obj: DatabaseObject) {
        let tab = state.openNewQueryTab(connection: conn, database: dbName)
        tab.title = "\(obj.name) (\(obj.objectType))"
        tab.sqlText = (obj.definition?.isEmpty == false ? obj.definition! : "-- No definition returned for \(obj.name)") + "\n"
    }

    private func objectIcon(_ type: String) -> String {
        switch type.uppercased() {
        case "VIEW", "MATERIALIZED VIEW": return "eye"
        case "TRIGGER": return "bolt"
        case "FUNCTION", "PROCEDURE": return "function"
        default: return "key.horizontal"
        }
    }
}

private struct PinnedSidebarSection: View {
    @Bindable var state: AppState
    @LocalState private var isExpanded: Bool = true

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            SidebarRow(depth: 0, isExpanded: isExpanded, icon: "pin", title: "Pinned") {
                Text("\(state.pinnedItems.count)").font(.system(size: 11)).monospacedDigit().foregroundStyle(TawonTheme.mutedForeground)
            } action: {
                isExpanded.toggle()
            }

            if isExpanded {
                ForEach(state.pinnedItems) { item in
                    let connName = state.connection(for: item.connectionId)?.name ?? "Connection"
                    SidebarRow(depth: 1, icon: item.kind.lowercased().contains("view") ? "eye" : "tablecells", title: item.name) {
                        Text(connName).font(.system(size: 11)).foregroundStyle(TawonTheme.mutedForeground).lineLimit(1)
                    } action: {
                        Task {
                            await state.openTableDataTab(
                                connectionId: item.connectionId,
                                database: item.database ?? "",
                                schema: item.schema ?? "",
                                table: item.name
                            )
                        }
                    }
                    .contextMenu {
                        Button("Open Table Data") {
                            Task {
                                await state.openTableDataTab(
                                    connectionId: item.connectionId,
                                    database: item.database ?? "",
                                    schema: item.schema ?? "",
                                    table: item.name
                                )
                            }
                        }
                        Button("Unpin", role: .destructive) {
                            Task {
                                await state.togglePin(
                                    connectionId: item.connectionId,
                                    database: item.database ?? "",
                                    schema: item.schema ?? "",
                                    name: item.name,
                                    kind: item.kind
                                )
                            }
                        }
                    }
                }
            }
            HairlineDivider().padding(.vertical, 4)
        }
    }
}
