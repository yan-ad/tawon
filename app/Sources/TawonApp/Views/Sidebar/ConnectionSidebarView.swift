import AppKit
import SwiftUI

/// Native macOS 26 floating Liquid Glass connection & schema sidebar.
public struct ConnectionSidebarView: View {
    @Bindable public var state: AppState
    @LocalState private var searchText: String = ""
    @LocalState private var useRegex: Bool = false
    @LocalState private var envFilter: EnvironmentTag? = nil
    @LocalState private var collapsedFolders: Set<String> = []

    public init(state: AppState) {
        self.state = state
    }

    public var body: some View {
        VStack(spacing: 8) {
            // Reserved top header space matching the native macOS 26 unified toolbar (54pt - 8pt outer top padding = 46pt)
            Spacer()
                .frame(height: 38)

            // Search Bar Row (full width inside sidebar, aligned horizontally with the tab bar)
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                TextField("Search connections…", text: $searchText)
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))

                if !searchText.isEmpty {
                    Button {
                        searchText = ""
                    } label: {
                        Image(systemName: "xmark.circle.fill")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                    .buttonStyle(.plain)
                }

                Button {
                    useRegex.toggle()
                } label: {
                    Text(".*")
                        .font(.system(size: 10, weight: .semibold, design: .monospaced))
                        .padding(.horizontal, 5)
                        .padding(.vertical, 2)
                        .background(
                            Capsule().fill(useRegex ? Color.accentColor.opacity(0.28) : Color.primary.opacity(0.06))
                        )
                        .foregroundStyle(useRegex ? Color.accentColor : .secondary)
                }
                .buttonStyle(.plain)
                .help("Toggle Regular Expression Search")
            }
            .padding(.horizontal, 10)
            .frame(height: 28)
            .glassEffect(.regular, in: .capsule)
            .padding(.horizontal, 10)

            // Row 3: Quick Environment Filter Pills (All / Dev / Staging / Prod)
            if state.connections.count > 1 {
                HStack(spacing: 4) {
                    envFilterPill(label: "All", tag: nil)
                    envFilterPill(label: "Dev", tag: .development)
                    envFilterPill(label: "Stg", tag: .staging)
                    envFilterPill(label: "Prod", tag: .production)
                    Spacer()
                }
                .padding(.horizontal, 10)
            }

            // Connection & Schema Tree
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 2) {
                    if !state.pinnedItems.isEmpty {
                        PinnedSidebarSection(state: state)
                            .padding(.bottom, 6)
                    }
                    if state.connections.isEmpty {
                        VStack(alignment: .leading, spacing: 10) {
                            Text("No Connections")
                                .font(.system(size: 13, weight: .semibold))
                            Text("Connect to PostgreSQL, MySQL, SQLite, SQL Server, ClickHouse, Oracle, Elasticsearch, Redis, or MongoDB — or drag-and-drop a CSV/JSON/SQLite file.")
                                .font(.system(size: 11.5))
                                .foregroundStyle(.secondary)
                                .fixedSize(horizontal: false, vertical: true)

                            Button {
                                Task { await state.createSamplePlayground() }
                            } label: {
                                Label("Create SQLite Playground", systemImage: "sparkles")
                                    .frame(maxWidth: .infinity)
                            }
                            .buttonStyle(.glassProminent)
                            .controlSize(.small)
                        }
                        .padding(14)
                    } else {
                        let unfoldered = filteredConnections.filter { ($0.folder ?? "").trimmingCharacters(in: .whitespaces).isEmpty }
                        let folderNames = Array(Set(filteredConnections.compactMap {
                            let f = ($0.folder ?? "").trimmingCharacters(in: .whitespaces)
                            return f.isEmpty ? nil : f
                        })).sorted()

                        ForEach(folderNames, id: \.self) { folder in
                            let collapsed = collapsedFolders.contains(folder)
                            let items = filteredConnections.filter { ($0.folder ?? "").trimmingCharacters(in: .whitespaces) == folder }
                            HStack(spacing: 5) {
                                Image(systemName: collapsed ? "chevron.right" : "chevron.down")
                                    .font(.system(size: 8.5, weight: .semibold))
                                    .foregroundStyle(.tertiary)
                                Image(systemName: "folder.fill")
                                    .font(.system(size: 10.5))
                                    .foregroundStyle(TawonTheme.accentBlue.opacity(0.85))
                                Text(folder)
                                    .font(.system(size: 11, weight: .semibold))
                                    .foregroundStyle(.secondary)
                                Spacer()
                                Text("\(items.count)")
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundStyle(.tertiary)
                            }
                            .padding(.horizontal, 8)
                            .padding(.vertical, 4)
                            .contentShape(Rectangle())
                            .onTapGesture {
                                if collapsed {
                                    collapsedFolders.remove(folder)
                                } else {
                                    collapsedFolders.insert(folder)
                                }
                            }

                            if !collapsed {
                                ForEach(items) { conn in
                                    GlassConnectionRow(
                                        state: state,
                                        conn: conn,
                                        searchFilter: searchText,
                                        useRegex: useRegex
                                    )
                                    .padding(.leading, 8)
                                }
                            }
                        }

                        ForEach(unfoldered) { conn in
                            GlassConnectionRow(
                                state: state,
                                conn: conn,
                                searchFilter: searchText,
                                useRegex: useRegex
                            )
                        }
                    }
                }
                .padding(.horizontal, 8)
                .padding(.vertical, 2)
            }

            // Bottom Pinned Endpoint Capsule
            HStack(spacing: 6) {
                Image(systemName: "server.rack")
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
                Text(activeEndpointLabel)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Spacer()
            }
            .padding(.horizontal, 10)
            .frame(height: 26)
            .glassEffect(.clear, in: .capsule)
            .padding(.horizontal, 10)
            .padding(.bottom, 10)
        }
        .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .strokeBorder(Color.primary.opacity(0.1), lineWidth: 0.75)
        )
    }

    private var activeEndpointLabel: String {
        let conn = state.connection(for: state.selectedConnectionID ?? state.activeTab?.connectionId) ?? state.connections.first
        guard let conn else { return "Disconnected" }
        if conn.engine == .sqlite {
            return (conn.filePath as NSString?)?.lastPathComponent ?? "sqlite"
        }
        let host = conn.host ?? "127.0.0.1"
        let port = conn.port ?? state.engineSpec(for: conn.engine)?.defaultPort ?? 0
        return port > 0 ? "\(host):\(port)" : host
    }

    private func envFilterPill(label: String, tag: EnvironmentTag?) -> some View {
        let active = envFilter == tag
        return Button {
            envFilter = tag
        } label: {
            Text(label)
                .font(.system(size: 10, weight: active ? .semibold : .medium))
                .foregroundStyle(active ? .primary : .secondary)
                .padding(.horizontal, 8)
                .padding(.vertical, 3)
                .background(
                    Capsule().fill(active ? Color.accentColor.opacity(0.24) : Color.primary.opacity(0.05))
                )
        }
        .buttonStyle(.plain)
    }

    private var filteredConnections: [ConnectionConfig] {
        let base = envFilter == nil ? state.connections : state.connections.filter { ($0.environment ?? .development) == envFilter }
        let needle = searchText.trimmingCharacters(in: .whitespaces)
        guard !needle.isEmpty else { return base }
        return base.filter { conn in
            if matches(conn.name, pattern: needle)
                || matches(conn.engine.rawValue, pattern: needle)
                || matches(conn.folder ?? "", pattern: needle) {
                return true
            }
            for (key, tables) in state.tablesByKey where key.hasPrefix(conn.id + "|") {
                if tables.contains(where: { matches($0.name, pattern: needle) }) {
                    return true
                }
            }
            return false
        }
    }

    private func matches(_ text: String, pattern: String) -> Bool {
        if useRegex {
            return text.range(of: pattern, options: [.regularExpression, .caseInsensitive]) != nil
        }
        return text.localizedCaseInsensitiveContains(pattern)
    }
}

private struct GlassConnectionRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let searchFilter: String
    let useRegex: Bool
    @LocalState private var isExpanded: Bool = false
    @LocalState private var isHovered: Bool = false

    private var isConnected: Bool { state.connectedIDs.contains(conn.id) }
    private var isSelected: Bool { state.selectedConnectionID == conn.id }

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 6) {
                Button {
                    toggleExpand()
                } label: {
                    Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                        .font(.system(size: 9.5, weight: .semibold))
                        .foregroundStyle(.tertiary)
                        .frame(width: 14, height: 18)
                }
                .buttonStyle(.plain)

                ZStack(alignment: .bottomTrailing) {
                    Image(systemName: conn.engine.symbolName)
                        .font(.system(size: 12.5))
                        .foregroundStyle(TawonTheme.engineTint(for: conn.engine))
                        .frame(width: 16)
                    if isConnected {
                        Circle()
                            .fill(TawonTheme.runGreen)
                            .frame(width: 6, height: 6)
                            .offset(x: 2, y: 2)
                    }
                }

                Text(conn.name)
                    .font(.system(size: 12, weight: isSelected ? .semibold : .regular))
                    .foregroundStyle(.primary)
                    .lineLimit(1)
                    .truncationMode(.tail)

                Spacer(minLength: 4)

                if conn.readOnly == true {
                    HStack(spacing: 3) {
                        Image(systemName: "lock.fill")
                            .font(.system(size: 8.5))
                        Text("Read-only")
                            .font(.system(size: 9.5, weight: .medium))
                    }
                    .foregroundStyle(.secondary)
                    .padding(.horizontal, 6)
                    .padding(.vertical, 2)
                    .background(Capsule().fill(Color.primary.opacity(0.06)))
                } else if conn.environment == .production {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .font(.system(size: 11))
                        .foregroundStyle(TawonTheme.warningAmber)
                        .help("Writable Production Connection")
                }
            }
            .padding(.horizontal, 8)
            .frame(height: 28)
            .background(
                RoundedRectangle(cornerRadius: 8, style: .continuous)
                    .fill(isSelected ? Color.accentColor.opacity(0.22) : (isHovered ? Color.primary.opacity(0.06) : Color.clear))
            )
            .contentShape(Rectangle())
            .onHover { isHovered = $0 }
            .onTapGesture {
                state.selectedConnectionID = conn.id
            }
            .onTapGesture(count: 2) {
                state.selectedConnectionID = conn.id
                toggleExpand()
            }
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
                    Button("New Query Console") { state.openNewQueryTab(connection: conn) }
                    Button("Refresh Databases") { Task { await state.loadDatabases(for: conn) } }
                    Button("Disconnect") { Task { await state.disconnect(conn) } }
                } else {
                    Button("Connect") {
                        isExpanded = true
                        Task { await state.connect(conn) }
                    }
                }
                if conn.readOnly != true && conn.engine != .sqlite {
                    Button("Create Database…") {
                        state.pendingNamespaceDDL = ("create_database", conn.id, "", "")
                    }
                }
                Divider()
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
                    Text("Connecting…")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .padding(.leading, 32)
                        .padding(.vertical, 4)
                } else if dbs.isEmpty {
                    Text("No databases")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .padding(.leading, 32)
                        .padding(.vertical, 4)
                } else {
                    ForEach(dbs) { db in
                        GlassDatabaseRow(state: state, conn: conn, db: db, searchFilter: searchFilter, useRegex: useRegex)
                    }
                }
            }
        }
    }

    private func toggleExpand() {
        isExpanded.toggle()
        if isExpanded && !isConnected {
            Task { await state.connect(conn) }
        }
    }
}

private struct GlassDatabaseRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let db: DatabaseInfo
    let searchFilter: String
    let useRegex: Bool
    @LocalState private var isExpanded: Bool = false
    @LocalState private var isHovered: Bool = false

    private var supportsSchemas: Bool {
        state.engineSpec(for: conn.engine)?.capabilities.schemas ?? false
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 6) {
                Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 8.5, weight: .semibold))
                    .foregroundStyle(.tertiary)
                    .frame(width: 10)
                Image(systemName: "cylinder")
                    .font(.system(size: 11))
                    .foregroundStyle(TawonTheme.warningAmber)
                Text(db.name)
                    .font(.system(size: 11.5))
                    .foregroundStyle(.primary.opacity(0.88))
                    .lineLimit(1)
                Spacer()
            }
            .padding(.leading, 22)
            .padding(.trailing, 8)
            .frame(height: 24)
            .background(
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(isHovered ? Color.primary.opacity(0.06) : Color.clear)
            )
            .contentShape(Rectangle())
            .onHover { isHovered = $0 }
            .onTapGesture {
                isExpanded.toggle()
                if isExpanded {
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
                Button("New Console on \(db.name)") {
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
                        GlassSchemaRow(state: state, conn: conn, dbName: db.name, schema: sc, searchFilter: searchFilter, useRegex: useRegex)
                    }
                } else {
                    let tables = filterTables(state.tablesByKey["\(conn.id)|\(db.name)|"] ?? [])
                    ForEach(tables) { tbl in
                        GlassTableRow(state: state, conn: conn, dbName: db.name, schemaName: "", table: tbl, indent: 38)
                    }
                    let objs = state.objectsByKey["\(conn.id)|\(db.name)|"] ?? []
                    if !objs.isEmpty {
                        GlassObjectsGroupRow(state: state, conn: conn, dbName: db.name, objects: objs, indent: 38)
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

private struct GlassSchemaRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let dbName: String
    let schema: SchemaInfo
    let searchFilter: String
    let useRegex: Bool
    @LocalState private var isExpanded: Bool = false
    @LocalState private var isHovered: Bool = false

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 6) {
                Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 8.5, weight: .semibold))
                    .foregroundStyle(.tertiary)
                    .frame(width: 10)
                Image(systemName: "folder")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                Text(schema.name)
                    .font(.system(size: 11.5))
                    .foregroundStyle(.primary.opacity(0.85))
                    .lineLimit(1)
                Spacer()
            }
            .padding(.leading, 34)
            .padding(.trailing, 8)
            .frame(height: 23)
            .background(
                RoundedRectangle(cornerRadius: 6, style: .continuous)
                    .fill(isHovered ? Color.primary.opacity(0.06) : Color.clear)
            )
            .contentShape(Rectangle())
            .onHover { isHovered = $0 }
            .onTapGesture {
                isExpanded.toggle()
                if isExpanded {
                    Task { await state.loadTables(connectionId: conn.id, database: dbName, schema: schema.name) }
                }
            }
            .contextMenu {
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
                    GlassTableRow(state: state, conn: conn, dbName: dbName, schemaName: schema.name, table: tbl, indent: 50)
                }
            }
        }
    }
}

private struct GlassTableRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let dbName: String
    let schemaName: String
    let table: TableInfo
    let indent: CGFloat
    @LocalState private var isHovered: Bool = false

    var body: some View {
        HStack(spacing: 6) {
            Image(systemName: iconName)
                .font(.system(size: 10.5))
                .foregroundStyle(TawonTheme.runGreen)
            Text(table.name)
                .font(.system(size: 11.5))
                .foregroundStyle(.primary)
                .lineLimit(1)
            Spacer()
            if let est = table.estimatedRows, est >= 0 {
                Text("\(est)")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.tertiary)
            }
        }
        .padding(.leading, indent)
        .padding(.trailing, 10)
        .frame(height: 23)
        .background(
            RoundedRectangle(cornerRadius: 6, style: .continuous)
                .fill(isHovered ? Color.primary.opacity(0.08) : Color.clear)
        )
        .contentShape(Rectangle())
        .onHover { isHovered = $0 }
        .onTapGesture(count: 2) {
            Task {
                if conn.engine == .mongodb {
                    await state.openMongoBrowserTab(connection: conn, database: dbName, collection: table.name)
                } else {
                    await state.openTableDataTab(
                        connectionId: conn.id,
                        database: dbName,
                        schema: schemaName,
                        table: table.name
                    )
                }
            }
        }
        .contextMenu {
            Button("Open Table Data") {
                Task {
                    await state.openTableDataTab(
                        connectionId: conn.id,
                        database: dbName,
                        schema: schemaName,
                        table: table.name
                    )
                }
            }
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
            Button("Inspect Structure / DDL") {
                Task {
                    await state.openTableStructureTab(
                        connectionId: conn.id,
                        database: dbName,
                        schema: schemaName,
                        table: table.name
                    )
                }
            }
            Button("New SELECT Console") {
                let tab = state.openNewQueryTab(connection: conn, database: dbName)
                tab.schema = schemaName.isEmpty ? nil : schemaName
                let qualified = schemaName.isEmpty ? table.name : "\(schemaName).\(table.name)"
                tab.sqlText = "SELECT *\nFROM \(qualified)\nLIMIT 100;\n"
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

    private var iconName: String {
        switch table.tableType.uppercased() {
        case "VIEW", "MATERIALIZED VIEW": return "eye"
        case "COLLECTION": return "doc.on.doc"
        case "KEY": return "key"
        default: return "tablecells"
        }
    }
}

private struct GlassObjectsGroupRow: View {
    @Bindable var state: AppState
    let conn: ConnectionConfig
    let dbName: String
    let objects: [DatabaseObject]
    let indent: CGFloat
    @LocalState private var isExpanded: Bool = false
    @LocalState private var expandedGroups: Set<String> = ["VIEW", "TRIGGER", "FUNCTION", "PROCEDURE"]

    private var groupedObjects: [(type: String, items: [DatabaseObject])] {
        let grouped = Dictionary(grouping: objects) { $0.objectType.uppercased() }
        return grouped.keys.sorted().map { ($0, grouped[$0] ?? []) }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 1) {
            HStack(spacing: 5) {
                Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 8.5, weight: .semibold))
                    .foregroundStyle(.tertiary)
                    .frame(width: 10)
                Image(systemName: "square.stack.3d.up")
                    .font(.system(size: 10.5))
                    .foregroundStyle(TawonTheme.explainCyan)
                Text("Objects (\(objects.count))")
                    .font(.system(size: 11, weight: .medium))
                    .foregroundStyle(.secondary)
                Spacer()
            }
            .padding(.leading, indent)
            .frame(height: 22)
            .contentShape(Rectangle())
            .onTapGesture { isExpanded.toggle() }

            if isExpanded {
                ForEach(groupedObjects, id: \.type) { group in
                    let open = expandedGroups.contains(group.type)
                    HStack(spacing: 5) {
                        Image(systemName: open ? "chevron.down" : "chevron.right")
                            .font(.system(size: 8, weight: .semibold))
                            .foregroundStyle(.tertiary)
                            .frame(width: 9)
                        Image(systemName: objectIcon(group.type))
                            .font(.system(size: 10))
                            .foregroundStyle(TawonTheme.accentBlue.opacity(0.85))
                        Text("\(group.type.capitalized)s (\(group.items.count))")
                            .font(.system(size: 10.5, weight: .medium))
                            .foregroundStyle(.secondary)
                        Spacer()
                    }
                    .padding(.leading, indent + 12)
                    .frame(height: 20)
                    .contentShape(Rectangle())
                    .onTapGesture {
                        if open { expandedGroups.remove(group.type) } else { expandedGroups.insert(group.type) }
                    }

                    if open {
                        ForEach(group.items) { obj in
                            HStack(spacing: 5) {
                                Image(systemName: objectIcon(obj.objectType))
                                    .font(.system(size: 10))
                                    .foregroundStyle(.secondary)
                                Text(obj.name)
                                    .font(.system(size: 11))
                                    .lineLimit(1)
                                Spacer()
                            }
                            .padding(.leading, indent + 26)
                            .padding(.trailing, 10)
                            .frame(height: 21)
                            .contentShape(Rectangle())
                            .onTapGesture(count: 2) {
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
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 5) {
                Image(systemName: isExpanded ? "chevron.down" : "chevron.right")
                    .font(.system(size: 8.5, weight: .semibold))
                    .foregroundStyle(.tertiary)
                Image(systemName: "pin.fill")
                    .font(.system(size: 9.5))
                    .foregroundStyle(TawonTheme.warningAmber)
                Text("PINNED")
                    .font(.system(size: 10, weight: .bold))
                    .foregroundStyle(.secondary)
                Spacer()
                Text("\(state.pinnedItems.count)")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 3)
            .contentShape(Rectangle())
            .onTapGesture { isExpanded.toggle() }

            if isExpanded {
                ForEach(state.pinnedItems) { item in
                    let connName = state.connection(for: item.connectionId)?.name ?? "Connection"
                    HStack(spacing: 6) {
                        Image(systemName: item.kind.lowercased().contains("view") ? "eye" : "tablecells")
                            .font(.system(size: 10.5))
                            .foregroundStyle(TawonTheme.warningAmber)
                        Text(item.name)
                            .font(.system(size: 11.5, weight: .medium))
                            .lineLimit(1)
                        Spacer()
                        Text(connName)
                            .font(.system(size: 9.5))
                            .foregroundStyle(.tertiary)
                            .lineLimit(1)
                    }
                    .padding(.horizontal, 12)
                    .frame(height: 23)
                    .background(Color.primary.opacity(0.03), in: RoundedRectangle(cornerRadius: 6))
                    .contentShape(Rectangle())
                    .onTapGesture(count: 2) {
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
            Divider()
                .padding(.top, 4)
        }
    }
}
