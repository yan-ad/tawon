import AppKit
import SwiftUI
import UniformTypeIdentifiers

public struct WorkspaceView: View {
    @Bindable public var state: AppState
    @LocalState private var isDropTargeted: Bool = false

    public init(state: AppState) {
        self.state = state
    }

    public var body: some View {
        ZStack {
            // Native macOS translucent window vibrancy behind Liquid Glass chrome
            VisualEffectBackdrop(material: .underWindowBackground, blendingMode: .behindWindow)
                .ignoresSafeArea()

            // Full-Height Floating Liquid Glass Sidebar + Right Workspace Column
            HStack(spacing: 0) {
                if state.sidebarVisible {
                    ConnectionSidebarView(state: state)
                        .frame(width: state.sidebarWidth)
                        .frame(maxHeight: .infinity)
                        .padding(.leading, 8)
                        .padding(.top, 8)
                        .padding(.bottom, 10)

                    SidebarResizeHandle(width: $state.sidebarWidth)
                }

                VStack(spacing: 8) {
                    if let err = state.engineError {
                        HStack(spacing: 8) {
                            Image(systemName: "exclamationmark.octagon.fill").foregroundStyle(TawonTheme.prodRed)
                            Text(err).font(.system(size: 12))
                            Spacer()
                            Button("Retry") { Task { await state.bootstrap() } }
                                .buttonStyle(.glass)
                                .controlSize(.small)
                        }
                        .padding(.horizontal, 12)
                        .padding(.vertical, 8)
                        .glassEffect(.regular.tint(TawonTheme.prodRed), in: RoundedRectangle(cornerRadius: 10))
                    }

                    HStack(spacing: 0) {
                        VStack(spacing: 8) {
                            LiquidGlassTabBar(state: state)
                                .layoutPriority(1)

                            if let active = state.activeTab {
                                TabContentView(state: state, tab: active)
                                    .id(active.id)
                                    .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
                            } else {
                                VStack(spacing: 14) {
                                    Image(systemName: "cylinder.split.1x2")
                                        .font(.system(size: 34, weight: .light))
                                        .foregroundStyle(.secondary)
                                    Text("Tawon Database IDE")
                                        .font(.system(size: 16, weight: .semibold))
                                    Text("Press ⌘N for a SQL console, ⌘K to jump anywhere, or double-click a table.")
                                        .font(.system(size: 12.5))
                                        .foregroundStyle(.secondary)
                                    GlassEffectContainer(spacing: 10) {
                                        HStack(spacing: 10) {
                                            Button("New Query") { state.openNewQueryTab() }
                                                .buttonStyle(.glassProminent)
                                            Button("Create SQLite Playground") {
                                                Task { await state.createSamplePlayground() }
                                            }
                                            .buttonStyle(.glass)
                                        }
                                    }
                                }
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                                .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                                        .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
                                )
                            }
                        }
                        .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)

                        if state.showHistoryDrawer {
                            HistoryInspectorView(state: state)
                                .frame(width: 290)
                                .frame(maxHeight: .infinity)
                                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
                                .overlay(
                                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                                        .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
                                )
                                .padding(.leading, 8)
                        }
                    }
                    .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
                }
                .padding(.top, 54)
                .padding(.leading, state.sidebarVisible ? 2 : 10)
                .padding(.trailing, 10)
                .padding(.bottom, 10)
                .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)

            if isDropTargeted {
                VStack(spacing: 12) {
                    Image(systemName: "arrow.down.doc.fill")
                        .font(.system(size: 36, weight: .light))
                        .foregroundStyle(TawonTheme.accentBlue)
                    Text("Drop File to Query Instantly")
                        .font(.system(size: 16, weight: .semibold))
                    Text("Supports .csv, .tsv, .json, .jsonl, .parquet, .xlsx, .sqlite, and .db")
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
                .padding(32)
                .glassEffect(.regular.tint(TawonTheme.accentBlue.opacity(0.2)), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
                .allowsHitTesting(false)
            }
        }
        .ignoresSafeArea(.all, edges: .top)
        .toolbarBackgroundVisibility(.hidden, for: .windowToolbar)
        .toolbar {
            // 1. Fixed Left Sidebar Toggle & Refresh — stays inside the sidebar header beside traffic lights
            ToolbarItemGroup(placement: .navigation) {
                Button {
                    withAnimation(.snappy(duration: 0.2)) {
                        state.sidebarVisible.toggle()
                    }
                } label: {
                    Image(systemName: "sidebar.left")
                }
                .help(state.sidebarVisible ? "Hide Sidebar (⌘B)" : "Show Sidebar (⌘B)")

                Button {
                    Task {
                        for conn in state.connections where state.connectedIDs.contains(conn.id) {
                            await state.loadDatabases(for: conn)
                        }
                    }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .help("Refresh Connected Databases")
            }

            // 2. Invisible sidebar-width tracking spacer — keeps [◧ ↻] inside the sidebar and aligns [+ ✎ ...] with the right workspace pane
            ToolbarItem(placement: .automatic) {
                Color.clear
                    .frame(
                        width: state.sidebarVisible ? max(4, state.sidebarWidth - 156) : 4,
                        height: 1
                    )
                    .allowsHitTesting(false)
            }
            .sharedBackgroundVisibility(.hidden)

            // 3. Primary Icon-Only Action Group (aligned above the workspace tab bar, with Import/Export inside + menu)
            ToolbarItemGroup(placement: .automatic) {
                Menu {
                    Button("New Connection…") {
                        state.editingConnection = nil
                        state.showConnectionSheet = true
                    }
                    Button("Create Sample SQLite Playground") {
                        Task { await state.createSamplePlayground() }
                    }
                    Divider()
                    Button("Import Connections (JSON)…") {
                        importConnectionsFromFile()
                    }
                    Button("Import from DBeaver / Navicat…") {
                        state.vaultSheetInitialVaultTab = false
                        state.showVaultImportSheet = true
                    }
                    Button("Export Connections (JSON)…") {
                        Task { await exportConnectionsToFile() }
                    }
                    Button("Encrypted Vault Backup / Restore…") {
                        state.vaultSheetInitialVaultTab = true
                        state.showVaultImportSheet = true
                    }
                    Divider()
                    Button("Open Local CSV / Excel / Parquet / JSON / SQLite File…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            Task { await state.handleDroppedFile(url: url) }
                        }
                    }
                } label: {
                    Image(systemName: "plus")
                }
                .menuIndicator(.hidden)
                .help("New Connection / Import & Export (⌘⇧N)")

                Button {
                    state.openNewQueryTab()
                } label: {
                    Image(systemName: "square.and.pencil")
                }
                .help("New Query Console (⌘N)")

                Button {
                    state.showSchemaDiffSheet = true
                } label: {
                    Image(systemName: "arrow.left.arrow.right")
                }
                .help("Schema Diff & Sync")

                Button {
                    state.showDataStudioSheet = true
                } label: {
                    Image(systemName: "tray.2")
                }
                .help("Data Studio (Import, Transfer, Compare, Dump, Mock)")

                Button {
                    state.showDriverManager = true
                } label: {
                    Image(systemName: "shippingbox")
                }
                .help("Driver Manager")

                Button {
                    let cid = state.activeTab?.connectionId ?? state.selectedConnectionID ?? state.connections.first?.id
                    if let cid {
                        let db = state.activeTab?.database ?? state.connection(for: cid)?.database ?? "main"
                        Task { await state.openERDiagramTab(connectionId: cid, database: db, schema: state.activeTab?.schema ?? "") }
                    } else {
                        state.statusMessage = "Connect to a database first to generate an ER diagram"
                    }
                } label: {
                    Image(systemName: "point.3.connected.trianglepath.dotted")
                }
                .help("ER Diagram")
            }

            ToolbarSpacer(.fixed)

            // 4. Separate More Actions circle button
            ToolbarItem(placement: .automatic) {
                Menu {
                    Button("Visual SQL Query Builder") {
                        let cid = state.activeTab?.connectionId ?? state.selectedConnectionID ?? state.connections.first?.id
                        let conn = state.connection(for: cid)
                        Task {
                            await state.openQueryBuilderTab(
                                connection: conn,
                                database: state.activeTab?.database ?? conn?.database,
                                schema: state.activeTab?.schema
                            )
                        }
                    }
                    Button("Data Studio (Import / Transfer / Compare / Dump / Mock)…") {
                        state.showDataStudioSheet = true
                    }
                    Button("Server Activity Monitor") {
                        let cid = state.activeTab?.connectionId ?? state.selectedConnectionID ?? state.connections.first?.id
                        if let cid, let conn = state.connection(for: cid) {
                            Task { await state.openServerMonitorTab(connection: conn) }
                        } else {
                            state.statusMessage = "Select or connect to a database first"
                        }
                    }
                    Button("Query Profiler & A/B Benchmark…") {
                        state.showBenchmarkSheet = true
                    }
                    Button("Schema Documentation (Markdown / HTML)…") {
                        state.showSchemaDocsSheet = true
                    }
                    Button("Column & Field Lineage Analyzer…") {
                        state.openLineageAnalyzer(sql: state.activeTab?.sqlText ?? "")
                    }
                    Button("Database Audit Trail…") {
                        state.showAuditLogSheet = true
                    }
                    Button("MCP Server & CLI Setup…") {
                        state.showMCPSettingsSheet = true
                    }
                    Button("Workspace Preferences (⌘,)…") {
                        state.showSettingsSheet = true
                    }
                    Button("Encrypted Vault & Profile Importer…") {
                        state.vaultSheetInitialVaultTab = true
                        state.showVaultImportSheet = true
                    }
                    Button("Scheduled Backups & Task History…") {
                        state.showBackupTasksSheet = true
                    }
                    Button("Run Local .sql Folder Batch…") {
                        state.showSQLFolderSheet = true
                    }
                    Button("Command Palette (⌘K)") {
                        state.showCommandPalette = true
                    }
                    Divider()
                    Button(state.sidebarVisible ? "Hide Sidebar" : "Show Sidebar") {
                        state.sidebarVisible.toggle()
                    }
                    Button(state.showHistoryDrawer ? "Hide Query History" : "Show Query History") {
                        state.showHistoryDrawer.toggle()
                    }
                } label: {
                    Image(systemName: "ellipsis")
                }
                .menuIndicator(.hidden)
                .help("More Actions")
            }

            // 5. Flexible spacer pushes right utilities flush to the trailing window edge
            ToolbarSpacer(.flexible)

            // 6. Right Utility Icons pinned to trailing edge
            ToolbarItemGroup(placement: .primaryAction) {
                Button {
                    state.showCommandPalette = true
                } label: {
                    Image(systemName: "magnifyingglass")
                }
                .help("Command Palette (⌘K)")

                Button {
                    state.showSnippetsDrawer = true
                } label: {
                    Image(systemName: "bookmark")
                }
                .help("Saved SQL Snippets")

                Button {
                    state.showHistoryDrawer.toggle()
                } label: {
                    Image(systemName: "clock.arrow.circlepath")
                }
                .help("Query History")

                Button {
                    state.showMCPSettingsSheet = true
                } label: {
                    Image(systemName: "cpu")
                }
                .help("MCP Server & CLI Setup")

                Button {
                    switch state.appearance {
                    case .system: state.appearance = .dark
                    case .dark: state.appearance = .light
                    case .light: state.appearance = .system
                    }
                } label: {
                    Image(systemName: state.appearance.icon)
                }
                .help("Appearance: \(state.appearance.label)")
            }
        }
        .onDrop(of: [.fileURL], isTargeted: $isDropTargeted) { providers in
            guard let provider = providers.first else { return false }
            provider.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { item, _ in
                let resolvedURL: URL?
                if let data = item as? Data {
                    resolvedURL = URL(dataRepresentation: data, relativeTo: nil)
                } else if let url = item as? URL {
                    resolvedURL = url
                } else {
                    resolvedURL = nil
                }
                if let url = resolvedURL {
                    Task { @MainActor in
                        await state.handleDroppedFile(url: url)
                    }
                }
            }
            return true
        }
        .sheet(isPresented: $state.showConnectionSheet) {
            ConnectionEditorSheet(state: state, existing: state.editingConnection)
        }
        .sheet(isPresented: $state.showCommandPalette) {
            CommandPaletteView(state: state)
        }
        .sheet(isPresented: $state.showDriverManager) {
            DriverManagerSheet(state: state)
        }
        .sheet(isPresented: $state.showSchemaDiffSheet) {
            SchemaDiffSheet(state: state)
        }
        .sheet(isPresented: $state.showDataStudioSheet) {
            DataStudioSheet(state: state)
        }
        .sheet(isPresented: $state.showMCPSettingsSheet) {
            MCPSettingsSheet()
        }
        .sheet(isPresented: $state.showSnippetsDrawer) {
            SnippetsSheet(state: state)
        }
        .sheet(isPresented: $state.showBenchmarkSheet) {
            QueryBenchmarkSheet(state: state)
        }
        .sheet(isPresented: $state.showAuditLogSheet) {
            AuditLogSheet(state: state)
        }
        .sheet(isPresented: $state.showSchemaDocsSheet) {
            SchemaDocsSheet(state: state)
        }
        .sheet(isPresented: $state.showSettingsSheet) {
            WorkspaceSettingsSheet(state: state)
        }
        .sheet(isPresented: $state.showLineageSheet) {
            FieldLineageSheet(state: state, initialSQL: state.lineageSQL)
        }
        .sheet(isPresented: $state.showVaultImportSheet) {
            VaultAndImportSheet(state: state, initialVaultTab: state.vaultSheetInitialVaultTab)
        }
        .sheet(isPresented: $state.showBackupTasksSheet) {
            BackupAndTasksSheet(state: state)
        }
        .sheet(isPresented: $state.showSQLFolderSheet) {
            SQLFolderRunnerSheet(state: state)
        }
        .sheet(isPresented: Binding(
            get: { state.pendingNamespaceDDL != nil },
            set: { if !$0 { state.pendingNamespaceDDL = nil } }
        )) {
            if let ns = state.pendingNamespaceDDL {
                NamespaceDDLSheet(
                    state: state,
                    action: ns.action,
                    connectionId: ns.connectionId,
                    database: ns.database,
                    schema: ns.schema,
                    onDone: { state.pendingNamespaceDDL = nil }
                )
            }
        }
        .sheet(isPresented: Binding(
            get: { state.pendingTableClone != nil },
            set: { if !$0 { state.pendingTableClone = nil } }
        )) {
            if let op = state.pendingTableClone {
                TableCloneRenameSheet(
                    state: state,
                    action: op.action,
                    connectionId: op.connectionId,
                    database: op.database,
                    schema: op.schema,
                    sourceTable: op.table,
                    onDone: { state.pendingTableClone = nil }
                )
            }
        }
        .sheet(isPresented: Binding(
            get: { state.createTableTarget != nil },
            set: { if !$0 { state.createTableTarget = nil } }
        )) {
            if let target = state.createTableTarget {
                CreateTableSheet(
                    state: state,
                    connectionId: target.connectionId,
                    database: target.database,
                    schema: target.schema,
                    onDone: { state.createTableTarget = nil }
                )
            }
        }
        .sheet(isPresented: Binding(
            get: { state.pendingQueryParams != nil },
            set: { if !$0 { state.pendingQueryParams = nil } }
        )) {
            if let pending = state.pendingQueryParams {
                QueryParamsSheet(
                    state: state,
                    tab: pending.tab,
                    rawSQL: pending.rawSQL,
                    params: pending.params,
                    onCancel: { state.pendingQueryParams = nil }
                )
            }
        }
        .alert(
            state.pendingTableMaintenance?.action == "drop" ? "Drop Table?" : "Truncate Table?",
            isPresented: Binding(
                get: { state.pendingTableMaintenance != nil },
                set: { if !$0 { state.pendingTableMaintenance = nil } }
            )
        ) {
            Button("Cancel", role: .cancel) { state.pendingTableMaintenance = nil }
            Button(state.pendingTableMaintenance?.action == "drop" ? "Drop Table" : "Truncate Table", role: .destructive) {
                if let m = state.pendingTableMaintenance {
                    state.pendingTableMaintenance = nil
                    Task {
                        if m.action == "drop" {
                            await state.dropTable(connectionId: m.connectionId, database: m.database, schema: m.schema, table: m.table)
                        } else {
                            await state.truncateTable(connectionId: m.connectionId, database: m.database, schema: m.schema, table: m.table)
                        }
                    }
                }
            }
        } message: {
            if let m = state.pendingTableMaintenance {
                Text(m.action == "drop"
                     ? "Permanently drop table \"\(m.table)\" and all its data? This cannot be undone."
                     : "Delete all rows from table \"\(m.table)\"? This cannot be undone.")
            }
        }
        .alert(
            "Confirm Production Statement",
            isPresented: Binding(
                get: { state.pendingDangerConfirmation != nil },
                set: { if !$0 { state.pendingDangerConfirmation = nil } }
            )
        ) {
            Button("Cancel", role: .cancel) { state.pendingDangerConfirmation = nil }
            Button("Execute Anyway", role: .destructive) {
                if let pending = state.pendingDangerConfirmation {
                    state.pendingDangerConfirmation = nil
                    Task {
                        await state.executeActiveStatement(in: pending.tab, sqlOverride: pending.sql, confirmDanger: true)
                    }
                }
            }
        } message: {
            Text(state.pendingDangerConfirmation?.message ?? "This statement modifies or drops production data.")
        }
    }

    private func exportConnectionsToFile() async {
        guard let json = await state.exportConnectionsJSON() else { return }
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "tawon-connections.json"
        if panel.runModal() == .OK, let url = panel.url {
            try? json.write(to: url, atomically: true, encoding: .utf8)
            state.statusMessage = "Exported connections to \(url.lastPathComponent)"
        }
    }

    private func importConnectionsFromFile() {
        let panel = NSOpenPanel()
        panel.canChooseFiles = true
        panel.canChooseDirectories = false
        panel.allowsMultipleSelection = false
        if panel.runModal() == .OK, let url = panel.url, let content = try? String(contentsOf: url, encoding: .utf8) {
            Task { await state.importConnectionsJSON(content) }
        }
    }
}

// MARK: - Subtle Draggable Sidebar Divider

private struct SidebarResizeHandle: View {
    @Binding var width: CGFloat
    @LocalState private var isHovering = false

    var body: some View {
        ZStack {
            Capsule()
                .fill(isHovering ? Color.accentColor.opacity(0.6) : Color.primary.opacity(0.14))
                .frame(width: isHovering ? 3 : 2, height: 34)
        }
        .frame(width: 8)
        .contentShape(Rectangle())
        .onHover { hovering in
            isHovering = hovering
            if hovering {
                NSCursor.resizeLeftRight.push()
            } else {
                NSCursor.pop()
            }
        }
        .gesture(
            DragGesture(minimumDistance: 1)
                .onChanged { value in
                    let next = width + value.translation.width
                    width = min(max(next, 205), 420)
                }
        )
    }
}

// MARK: - macOS 26 Liquid Glass Pill Tab Strip

private struct LiquidGlassTabBar: View {
    @Bindable var state: AppState

    var body: some View {
        HStack(spacing: 6) {
            Menu {
                ForEach(state.tabs) { tab in
                    Button(tab.title) { state.selectedTabID = tab.id }
                }
                if !state.tabs.isEmpty { Divider() }
                Button("New Query Console") { state.openNewQueryTab() }
            } label: {
                Image(systemName: "line.3.horizontal")
                    .font(.system(size: 12, weight: .medium))
                    .frame(width: 28, height: 28)
                    .contentShape(Circle())
            }
            .menuStyle(.button)
            .buttonStyle(.plain)
            .menuIndicator(.hidden)
            .frame(width: 28, height: 28)
            .glassEffect(.regular.interactive(), in: .circle)
            .help("Switch Open Tab")

            ScrollView(.horizontal, showsIndicators: false) {
                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        ForEach(state.tabs) { tab in
                            LiquidTabPill(
                                state: state,
                                tab: tab,
                                isSelected: tab.id == state.selectedTabID
                            )
                        }
                    }
                    .padding(.vertical, 1)
                }
            }

            Button {
                state.openNewQueryTab()
            } label: {
                Image(systemName: "plus")
                    .font(.system(size: 12, weight: .semibold))
                    .frame(width: 28, height: 28)
            }
            .buttonStyle(.plain)
            .glassEffect(.regular.interactive(), in: .circle)
            .help("New Query Console (⌘N)")
        }
        .frame(height: 30)
    }
}

private struct LiquidTabPill: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab
    let isSelected: Bool
    @LocalState private var isHovered = false

    private var conn: ConnectionConfig? { state.connection(for: tab.connectionId) }

    var body: some View {
        let tint = TawonTheme.tabGlassTint(for: conn)
        HStack(spacing: 6) {
            Image(systemName: iconName)
                .font(.system(size: 11, weight: .medium))
                .foregroundStyle(iconColor)

            if tab.isModified || tab.totalStagedChanges > 0 {
                Circle()
                    .fill(tab.totalStagedChanges > 0 ? TawonTheme.warningAmber : TawonTheme.accentBlue)
                    .frame(width: 5.5, height: 5.5)
            }

            Text(tab.title)
                .font(.system(size: 11.5, weight: isSelected ? .semibold : .regular))
                .italic(tab.isModified)
                .foregroundStyle(isSelected ? .primary : .secondary)
                .lineLimit(1)

            if conn?.readOnly == true {
                Image(systemName: "lock.fill")
                    .font(.system(size: 9))
                    .foregroundStyle(.secondary)
            }

            Button {
                state.closeTab(tab)
            } label: {
                Image(systemName: "xmark")
                    .font(.system(size: 8.5, weight: .semibold))
                    .foregroundStyle(isHovered || isSelected ? .primary : .tertiary)
                    .frame(width: 14, height: 14)
            }
            .buttonStyle(.plain)
        }
        .padding(.horizontal, 11)
        .frame(height: 28)
        .glassEffect(
            isSelected ? .regular.tint(tint.opacity(0.32)).interactive() : .clear.interactive(),
            in: .capsule
        )
        .contentShape(Capsule())
        .onHover { isHovered = $0 }
        .onTapGesture {
            state.selectedTabID = tab.id
            if let cid = tab.connectionId {
                state.selectedConnectionID = cid
            }
            state.scheduleSaveWorkspaceTabs()
        }
    }

    private var iconName: String {
        switch tab.kind {
        case .queryConsole: return "doc.text"
        case .tableData: return "tablecells"
        case .tableStructure: return "list.bullet.rectangle"
        case .erDiagram: return "point.3.connected.trianglepath.dotted"
        case .redisBrowser: return "memorychip"
        case .serverMonitor: return "waveform.path.ecg"
        case .mongoBrowser: return "leaf.fill"
        case .queryBuilder: return "square.grid.2x2"
        }
    }

    private var iconColor: Color {
        switch tab.kind {
        case .queryConsole: return TawonTheme.accentBlue
        case .tableData: return TawonTheme.runGreen
        case .tableStructure: return TawonTheme.warningAmber
        case .erDiagram: return TawonTheme.explainCyan
        case .redisBrowser: return TawonTheme.prodRed
        case .serverMonitor: return TawonTheme.explainCyan
        case .mongoBrowser: return TawonTheme.runGreen
        case .queryBuilder: return TawonTheme.explainCyan
        }
    }
}

// MARK: - Tab Content Router

private struct TabContentView: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab

    var body: some View {
        switch tab.kind {
        case .queryConsole:
            QueryConsolePane(state: state, tab: tab)
        case .tableData:
            TableDataPane(state: state, tab: tab)
        case .tableStructure:
            TableDesignerView(state: state, tab: tab)
        case .erDiagram:
            ERDiagramView(state: state, tab: tab)
        case .redisBrowser:
            RedisBrowserView(state: state, tab: tab)
        case .serverMonitor:
            ServerMonitorView(state: state, tab: tab)
        case .mongoBrowser:
            MongoBrowserView(state: state, tab: tab)
        case .queryBuilder:
            VisualQueryBuilderView(state: state, tab: tab)
        }
    }
}

// MARK: - Query Console Pane (Liquid Glass Toolbar Clusters + Rounded Editor Canvas)

private struct QueryConsolePane: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab
    @LocalState private var showLintPopover: Bool = false

    var body: some View {
        VStack(spacing: 8) {
            // Liquid Glass Query Action Toolbar
            HStack(spacing: 8) {
                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        // Execution glass cluster
                        if tab.isRunning {
                            Button {
                                if let reqId = tab.activeRequestId {
                                    Task { await state.cancelQuery(requestId: reqId) }
                                }
                            } label: {
                                Label("Stop", systemImage: "stop.fill")
                                    .font(.system(size: 11.5, weight: .semibold))
                                    .padding(.horizontal, 10)
                                    .frame(height: 28)
                            }
                            .buttonStyle(.plain)
                            .glassEffect(.regular.tint(TawonTheme.prodRed).interactive(), in: .capsule)
                        } else {
                            HStack(spacing: 2) {
                                Button {
                                    Task { await state.executeActiveStatement(in: tab, sqlOverride: nil) }
                                } label: {
                                    HStack(spacing: 4) {
                                        Image(systemName: "play.fill")
                                            .font(.system(size: 10.5))
                                        Text("Run")
                                            .font(.system(size: 11.5, weight: .semibold))
                                    }
                                    .foregroundStyle(TawonTheme.runGreen)
                                    .padding(.horizontal, 9)
                                    .frame(height: 24)
                                }
                                .buttonStyle(.plain)
                                .help("Run Statement at Caret (⌘↩)")

                                Divider().frame(height: 12)

                                GlassQueryIcon(icon: "forward.end.fill", tint: TawonTheme.runGreen, help: "Run All Statements (Script)") {
                                    Task { await state.executeScript(in: tab) }
                                }
                                GlassQueryIcon(icon: "point.3.connected.trianglepath.dotted", tint: TawonTheme.explainCyan, help: "Explain Query Plan") {
                                    Task { await state.explainActiveStatement(in: tab) }
                                }
                                GlassQueryIcon(icon: "arrow.triangle.branch", tint: TawonTheme.accentBlue, help: "Analyze Column & Field Lineage") {
                                    state.openLineageAnalyzer(sql: tab.sqlText)
                                }
                            }
                            .padding(.horizontal, 3)
                            .frame(height: 28)
                            .glassEffect(.regular, in: .capsule)
                        }

                        // SQL Editor tools glass cluster
                        HStack(spacing: 1) {
                            GlassQueryIcon(icon: "text.alignleft", tint: .primary, help: "Format SQL") {
                                state.formatSQL(in: tab)
                            }
                            GlassQueryIcon(icon: "text.quote", tint: .primary, help: "Toggle Line Comments") {
                                state.toggleComment(in: tab)
                            }
                            GlassQueryIcon(icon: "bookmark", tint: TawonTheme.warningAmber, help: "Save Query as Snippet") {
                                Task {
                                    await state.saveSnippet(name: tab.title, sql: tab.sqlText, connectionId: tab.connectionId)
                                }
                            }
                            GlassQueryIcon(icon: "folder", tint: TawonTheme.accentBlue, help: "Open .sql File") {
                                openSQLFile(into: tab)
                            }
                            GlassQueryIcon(icon: "square.and.arrow.down", tint: TawonTheme.accentBlue, help: "Save .sql File") {
                                saveSQLFile(from: tab)
                            }
                            GlassQueryIcon(
                                icon: "rectangle.bottomthird.inset.filled",
                                tint: tab.showResultsPane ? TawonTheme.explainCyan : .secondary,
                                help: "Toggle Results Pane"
                            ) {
                                tab.showResultsPane.toggle()
                            }
                        }
                        .padding(.horizontal, 4)
                        .frame(height: 28)
                        .glassEffect(.regular, in: .capsule)

                        // Transaction Mode Liquid Glass capsule (Tx: A / Tx: M + Commit/Rollback)
                        HStack(spacing: 4) {
                            Button {
                                Task { await state.toggleTransactionMode(in: tab) }
                            } label: {
                                HStack(spacing: 4) {
                                    Text("Tx:")
                                        .font(.system(size: 11, weight: .medium))
                                        .foregroundStyle(tab.txActive ? TawonTheme.explainCyan : TawonTheme.warningAmber)
                                    Text(tab.txAutoCommit ? "A" : "M")
                                        .font(.system(size: 10.5, weight: .bold, design: .monospaced))
                                        .foregroundStyle(tab.txActive ? TawonTheme.explainCyan : TawonTheme.warningAmber)
                                }
                                .padding(.horizontal, 9)
                                .frame(height: 28)
                            }
                            .buttonStyle(.plain)
                            .glassEffect(
                                .regular.tint((tab.txActive ? TawonTheme.explainCyan : TawonTheme.warningAmber).opacity(0.22)).interactive(),
                                in: .capsule
                            )
                            .help("Toggle Auto-Commit (A) vs Manual Transaction (M)")

                            if tab.txActive {
                                Button {
                                    Task { await state.commitTransaction(in: tab) }
                                } label: {
                                    Label("Commit\(tab.txStatementCount > 0 ? " (\(tab.txStatementCount))" : "")", systemImage: "checkmark")
                                        .font(.system(size: 11, weight: .semibold))
                                        .foregroundStyle(TawonTheme.runGreen)
                                        .padding(.horizontal, 9)
                                        .frame(height: 28)
                                }
                                .buttonStyle(.plain)
                                .glassEffect(.regular.tint(TawonTheme.runGreen.opacity(0.2)).interactive(), in: .capsule)

                                Button {
                                    Task { await state.rollbackTransaction(in: tab) }
                                } label: {
                                    Label("Rollback", systemImage: "arrow.uturn.backward")
                                        .font(.system(size: 11, weight: .medium))
                                        .foregroundStyle(TawonTheme.prodRed)
                                        .padding(.horizontal, 9)
                                        .frame(height: 28)
                                }
                                .buttonStyle(.plain)
                                .glassEffect(.regular.tint(TawonTheme.prodRed.opacity(0.2)).interactive(), in: .capsule)
                            }
                        }

                        // Live SQL Linter pill
                        if !tab.lintIssues.isEmpty {
                            let hasErr = tab.lintIssues.contains { $0.severity == "error" }
                            let pillTint = hasErr ? TawonTheme.prodRed : TawonTheme.warningAmber
                            Button {
                                showLintPopover.toggle()
                            } label: {
                                HStack(spacing: 4) {
                                    Image(systemName: hasErr ? "xmark.octagon.fill" : "exclamationmark.triangle.fill")
                                        .font(.system(size: 10))
                                    Text("\(tab.lintIssues.count)")
                                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                }
                                .foregroundStyle(pillTint)
                                .padding(.horizontal, 8)
                                .frame(height: 28)
                            }
                            .buttonStyle(.plain)
                            .glassEffect(.regular.tint(pillTint.opacity(0.2)).interactive(), in: .capsule)
                            .help("SQL Linter Diagnostics")
                            .popover(isPresented: $showLintPopover) {
                                VStack(alignment: .leading, spacing: 8) {
                                    Text("SQL Linter (\(tab.lintIssues.count))")
                                        .font(.headline)
                                    ForEach(tab.lintIssues) { issue in
                                        HStack(alignment: .top, spacing: 6) {
                                            Image(systemName: issue.severity == "error" ? "xmark.octagon.fill" : (issue.severity == "warning" ? "exclamationmark.triangle.fill" : "info.circle.fill"))
                                                .foregroundStyle(issue.severity == "error" ? TawonTheme.prodRed : (issue.severity == "warning" ? TawonTheme.warningAmber : TawonTheme.explainCyan))
                                            VStack(alignment: .leading, spacing: 2) {
                                                Text("Line \(issue.line) • \(issue.code)")
                                                    .font(.system(size: 10.5, weight: .semibold, design: .monospaced))
                                                    .foregroundStyle(.secondary)
                                                Text(issue.message)
                                                    .font(.system(size: 12))
                                            }
                                        }
                                    }
                                }
                                .padding(12)
                                .frame(width: 340)
                            }
                        }
                    }
                }

                Spacer(minLength: 8)

                // Right Context Selectors inside Liquid Glass capsule
                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        Menu {
                            ForEach(state.connections) { conn in
                                Button {
                                    tab.connectionId = conn.id
                                    tab.database = conn.database
                                    state.selectedConnectionID = conn.id
                                    if !state.connectedIDs.contains(conn.id) {
                                        Task { await state.connect(conn) }
                                    }
                                } label: {
                                    Label(conn.name, systemImage: conn.engine.symbolName)
                                }
                            }
                        } label: {
                            HStack(spacing: 6) {
                                if let conn = state.connection(for: tab.connectionId) {
                                    Image(systemName: conn.engine.symbolName)
                                        .font(.system(size: 11.5))
                                        .foregroundStyle(TawonTheme.engineTint(for: conn.engine))
                                    Text(conn.name)
                                        .font(.system(size: 11.5, weight: .medium))
                                } else {
                                    Text("Select Connection")
                                        .font(.system(size: 11.5))
                                        .foregroundStyle(.secondary)
                                }
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 8.5, weight: .semibold))
                                    .foregroundStyle(.secondary)
                            }
                            .padding(.horizontal, 12)
                            .frame(height: 28)
                            .contentShape(Capsule())
                        }
                        .menuStyle(.button)
                        .buttonStyle(.plain)
                        .menuIndicator(.hidden)
                        .fixedSize()
                        .glassEffect(.regular.interactive(), in: .capsule)

                        if let connId = tab.connectionId, let dbs = state.databasesByConn[connId], !dbs.isEmpty {
                            Menu {
                                ForEach(dbs) { db in
                                    Button(db.name) {
                                        tab.database = db.name
                                        Task {
                                            await state.refreshCompletionCatalog(connectionId: connId, database: db.name, schema: tab.schema ?? "")
                                        }
                                    }
                                }
                            } label: {
                                HStack(spacing: 6) {
                                    Image(systemName: "cylinder")
                                        .font(.system(size: 11))
                                        .foregroundStyle(TawonTheme.warningAmber)
                                    Text(tab.database ?? dbs.first?.name ?? "default")
                                        .font(.system(size: 11.5, weight: .medium))
                                    Image(systemName: "chevron.down")
                                        .font(.system(size: 8.5, weight: .semibold))
                                        .foregroundStyle(.secondary)
                                }
                                .padding(.horizontal, 12)
                                .frame(height: 28)
                                .contentShape(Capsule())
                            }
                            .menuStyle(.button)
                            .buttonStyle(.plain)
                            .menuIndicator(.hidden)
                            .fixedSize()
                            .glassEffect(.regular.interactive(), in: .capsule)
                        }
                    }
                }
            }
            .frame(height: 30)

            // Main Editor + Optional Results inside a crisp macOS 26 rounded card
            Group {
                if tab.showResultsPane {
                    VSplitView {
                        SQLCodeEditorView(
                            text: Binding(
                                get: { tab.sqlText },
                                set: {
                                    if tab.sqlText != $0 {
                                        tab.sqlText = $0
                                        tab.isModified = true
                                    }
                                }
                            ),
                            catalog: tab.connectionId.flatMap { state.completionCatalogByConn[$0] },
                            fontSize: CGFloat(state.workspaceSettings.editorFontSize),
                            onExecute: { sql in
                                Task { await state.executeActiveStatement(in: tab, sqlOverride: sql) }
                            }
                        )
                        .frame(minHeight: 130)

                        ResultAreaView(state: state, tab: tab, showCloseResultButton: true)
                            .frame(minHeight: 160)
                    }
                } else {
                    SQLCodeEditorView(
                        text: Binding(
                            get: { tab.sqlText },
                            set: {
                                if tab.sqlText != $0 {
                                    tab.sqlText = $0
                                    tab.isModified = true
                                }
                            }
                        ),
                        catalog: tab.connectionId.flatMap { state.completionCatalogByConn[$0] },
                        fontSize: CGFloat(state.workspaceSettings.editorFontSize),
                        onExecute: { sql in
                            Task { await state.executeActiveStatement(in: tab, sqlOverride: sql) }
                        }
                    )
                    .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
                }
            }
            .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
            )
        }
        .task(id: tab.sqlText) {
            try? await Task.sleep(for: .milliseconds(350))
            if !Task.isCancelled {
                await state.lintSQL(in: tab)
            }
        }
    }

    private func openSQLFile(into tab: WorkspaceTab) {
        let panel = NSOpenPanel()
        panel.allowedContentTypes = [.plainText]
        panel.allowsMultipleSelection = false
        if panel.runModal() == .OK, let url = panel.url, let content = try? String(contentsOf: url, encoding: .utf8) {
            tab.sqlText = content
            tab.title = url.lastPathComponent
            tab.isModified = false
        }
    }

    private func saveSQLFile(from tab: WorkspaceTab) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = tab.title.hasSuffix(".sql") ? tab.title : "\(tab.title).sql"
        if panel.runModal() == .OK, let url = panel.url {
            try? tab.sqlText.write(to: url, atomically: true, encoding: .utf8)
            tab.isModified = false
        }
    }
}

private struct GlassQueryIcon: View {
    let icon: String
    let tint: Color
    let help: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: icon)
                .font(.system(size: 11.5, weight: .medium))
                .foregroundStyle(tint)
                .frame(width: 26, height: 22)
        }
        .buttonStyle(.plain)
        .help(help)
    }
}

// MARK: - Table Data Pane

private struct TableDataPane: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab

    var body: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Text("WHERE")
                        .font(.system(size: 10.5, weight: .bold, design: .monospaced))
                        .foregroundStyle(TawonTheme.accentBlue)
                    TextField("filter condition…", text: $tab.whereClause)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .onSubmit {
                            tab.pageOffset = 0
                            Task { await state.reloadTableData(for: tab) }
                        }
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                HStack(spacing: 6) {
                    Text("ORDER BY")
                        .font(.system(size: 10.5, weight: .bold, design: .monospaced))
                        .foregroundStyle(TawonTheme.accentBlue)
                    TextField("id DESC", text: $tab.orderBy)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .onSubmit {
                            tab.pageOffset = 0
                            Task { await state.reloadTableData(for: tab) }
                        }
                }
                .padding(.horizontal, 10)
                .frame(width: 195, height: 28)
                .glassEffect(.regular, in: .capsule)

                GlassEffectContainer(spacing: 4) {
                    HStack(spacing: 4) {
                        Button {
                            Task { await state.reloadTableData(for: tab) }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 11.5, weight: .medium))
                                .foregroundStyle(TawonTheme.runGreen)
                                .frame(width: 28, height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.interactive(), in: .circle)

                        HStack(spacing: 4) {
                            Button {
                                guard tab.pageOffset > 0 else { return }
                                tab.pageOffset = max(0, tab.pageOffset - tab.pageLimit)
                                Task { await state.reloadTableData(for: tab) }
                            } label: {
                                Image(systemName: "chevron.left")
                                    .font(.system(size: 10.5, weight: .semibold))
                                    .frame(width: 22, height: 24)
                            }
                            .buttonStyle(.plain)
                            .disabled(tab.pageOffset == 0)

                            Text("\(tab.pageOffset + 1)–\(tab.pageOffset + (tab.result?.rowCount ?? 0))")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)

                            Button {
                                guard (tab.result?.rowCount ?? 0) >= tab.pageLimit else { return }
                                tab.pageOffset += tab.pageLimit
                                Task { await state.reloadTableData(for: tab) }
                            } label: {
                                Image(systemName: "chevron.right")
                                    .font(.system(size: 10.5, weight: .semibold))
                                    .frame(width: 22, height: 24)
                            }
                            .buttonStyle(.plain)
                            .disabled((tab.result?.rowCount ?? 0) < tab.pageLimit)
                        }
                        .padding(.horizontal, 6)
                        .frame(height: 28)
                        .glassEffect(.regular, in: .capsule)
                    }
                }
            }
            .frame(height: 30)

            ResultAreaView(state: state, tab: tab, showCloseResultButton: false)
                .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 14, style: .continuous)
                        .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
                )
        }
    }
}

// MARK: - Result Area & Inline Edit Commit Bar

private struct ResultAreaView: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab
    let showCloseResultButton: Bool
    @LocalState private var showAddRowSheet: Bool = false
    @LocalState private var showChartMode: Bool = false
    @LocalState private var showResultDiffSheet: Bool = false
    @LocalState private var hiddenColumns: Set<String> = []
    @LocalState private var showColumnPicker: Bool = false
    @LocalState private var columnSearchText: String = ""

    var body: some View {
        VStack(spacing: 0) {
            if let err = tab.errorMessage {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err)
                        .font(.system(size: 12, design: .monospaced))
                        .textSelection(.enabled)
                    Spacer()
                    if showCloseResultButton {
                        Button { tab.showResultsPane = false } label: {
                            Image(systemName: "xmark").font(.system(size: 10))
                        }
                        .buttonStyle(.plain)
                        .foregroundStyle(.secondary)
                    }
                }
                .padding(10)
                .background(TawonTheme.prodRed.opacity(0.14))
            }

            if tab.totalStagedChanges > 0 {
                HStack(spacing: 10) {
                    Image(systemName: "pencil.circle.fill").foregroundStyle(TawonTheme.warningAmber)
                    Text("\(tab.totalStagedChanges) staged change(s) (\(tab.stagedInserts.count) ins, \(tab.stagedEdits.count) upd, \(tab.stagedDeletes.count) del)")
                        .font(.system(size: 11.5, weight: .medium))
                    Spacer()
                    Button("Revert") { tab.clearStagedEdits() }
                        .buttonStyle(.glass)
                        .controlSize(.small)
                    Button("Preview SQL") {
                        Task { await state.previewStagedMutations(for: tab) }
                    }
                    .buttonStyle(.glass)
                    .controlSize(.small)
                    Button("Commit") {
                        Task { await state.commitStagedMutations(for: tab) }
                    }
                    .buttonStyle(.glassProminent)
                    .controlSize(.small)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .background(TawonTheme.warningAmber.opacity(0.12))
                Divider()
            }

            // Sub-tab bar for multi-statement scripts & Visual Explain Plan
            if tab.scriptResults.count > 1 || tab.explainResult != nil {
                HStack(spacing: 6) {
                    if tab.scriptResults.count > 1 {
                        ForEach(tab.scriptResults) { stmt in
                            let selected = !tab.showExplainView && tab.selectedScriptIndex == stmt.index
                            Button {
                                tab.showExplainView = false
                                tab.selectedScriptIndex = stmt.index
                                tab.result = stmt.result
                                tab.errorMessage = stmt.error
                            } label: {
                                HStack(spacing: 4) {
                                    Circle()
                                        .fill(stmt.error == nil ? TawonTheme.runGreen : TawonTheme.prodRed)
                                        .frame(width: 5, height: 5)
                                    Text("Result \(stmt.index + 1)")
                                        .font(.system(size: 11, weight: selected ? .semibold : .regular))
                                }
                                .padding(.horizontal, 8)
                                .padding(.vertical, 3)
                                .background(selected ? Color.accentColor.opacity(0.18) : Color.clear, in: Capsule())
                            }
                            .buttonStyle(.plain)
                        }
                    } else if tab.result != nil {
                        Button {
                            tab.showExplainView = false
                        } label: {
                            Text("Result Grid")
                                .font(.system(size: 11, weight: !tab.showExplainView ? .semibold : .regular))
                                .padding(.horizontal, 8)
                                .padding(.vertical, 3)
                                .background(!tab.showExplainView ? Color.accentColor.opacity(0.18) : Color.clear, in: Capsule())
                        }
                        .buttonStyle(.plain)
                    }

                    if tab.explainResult != nil {
                        Button {
                            tab.showExplainView = true
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "point.3.connected.trianglepath.dotted").font(.system(size: 10))
                                Text("Explain Plan")
                                    .font(.system(size: 11, weight: tab.showExplainView ? .semibold : .regular))
                            }
                            .padding(.horizontal, 8)
                            .padding(.vertical, 3)
                            .background(tab.showExplainView ? TawonTheme.explainCyan.opacity(0.2) : Color.clear, in: Capsule())
                            .foregroundStyle(tab.showExplainView ? TawonTheme.explainCyan : .secondary)
                        }
                        .buttonStyle(.plain)
                    }
                    Spacer()
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .background(.bar)
                Divider()
            }

            if tab.isRunning {
                ProgressView("Executing…")
                    .controlSize(.small)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(TawonTheme.canvasBg)
            } else if tab.showExplainView, let plan = tab.explainResult {
                ExplainPlanView(plan: plan)
            } else if let res = tab.result {
                if res.columns.isEmpty {
                    VStack(spacing: 8) {
                        Image(systemName: "checkmark.circle.fill")
                            .font(.system(size: 26))
                            .foregroundStyle(TawonTheme.runGreen)
                        Text("Query OK • \(res.affectedRows) row(s) affected in \(res.durationMs) ms")
                            .font(.system(size: 12.5, design: .monospaced))
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(TawonTheme.canvasBg)
                } else {
                    let canChart = !ResultChartView.numericColumnIndices(in: res).isEmpty
                    HSplitView {
                        VStack(spacing: 0) {
                            if showChartMode && canChart {
                                ResultChartView(result: res, title: tab.title)
                            } else {
                                NativeDataGridView(
                                    result: res,
                                    stagedEdits: tab.stagedEdits,
                                    stagedDeletes: tab.stagedDeletes,
                                    relations: tab.tableRelations,
                                    hiddenColumns: hiddenColumns,
                                    nullDisplayLabel: state.workspaceSettings.nullDisplayLabel,
                                    onSelectCell: { r, c in tab.selectedCell = (r, c) },
                                    onEditCell: { r, c, colName, newVal in
                                        tab.stageEdit(row: r, col: c, columnName: colName, newValue: newVal)
                                    },
                                    onToggleDeleteRow: { r in
                                        if tab.stagedDeletes.contains(r) {
                                            tab.stagedDeletes.remove(r)
                                        } else {
                                            tab.stagedDeletes.insert(r)
                                        }
                                    },
                                    onQuickFilter: { expr in
                                        if tab.kind == .tableData {
                                            tab.whereClause = expr
                                            tab.pageOffset = 0
                                            Task { await state.reloadTableData(for: tab) }
                                        }
                                    },
                                    onJumpRelation: { link, valLiteral in
                                        Task { await state.jumpToRelatedRows(from: tab, link: link, valueLiteral: valLiteral) }
                                    }
                                )
                            }
                            Divider()
                            HStack(spacing: 10) {
                                Text("\(res.rowCount) rows\(res.hasMore ? "+" : "")")
                                    .font(.system(size: 11, design: .monospaced))
                                Text("\(res.durationMs) ms")
                                    .font(.system(size: 11, design: .monospaced))
                                    .foregroundStyle(.secondary)
                                if canChart {
                                    Button {
                                        showChartMode.toggle()
                                    } label: {
                                        Label(showChartMode ? "Grid" : "Chart", systemImage: showChartMode ? "tablecells" : "chart.bar.xaxis")
                                            .font(.system(size: 11, weight: .medium))
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.mini)
                                }
                                if res.editable && !showChartMode {
                                    Button {
                                        showAddRowSheet = true
                                    } label: {
                                        Label("Insert Row", systemImage: "plus")
                                            .font(.system(size: 11, weight: .medium))
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.mini)
                                }
                                if !showChartMode {
                                    let visibleCount = max(0, res.columns.count - hiddenColumns.intersection(Set(res.columns.map(\.name))).count)
                                    Button {
                                        showColumnPicker.toggle()
                                    } label: {
                                        Label(
                                            visibleCount < res.columns.count ? "Cols \(visibleCount)/\(res.columns.count)" : "Columns",
                                            systemImage: "line.3.horizontal.decrease.circle"
                                        )
                                        .font(.system(size: 11, weight: .medium))
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.mini)
                                    .popover(isPresented: $showColumnPicker, arrowEdge: .top) {
                                        VStack(alignment: .leading, spacing: 8) {
                                            HStack {
                                                Text("Visible Columns (\(visibleCount)/\(res.columns.count))")
                                                    .font(.caption.bold())
                                                Spacer()
                                                Button("Show All") { hiddenColumns.removeAll() }
                                                    .buttonStyle(.plain)
                                                    .font(.caption)
                                                    .foregroundStyle(TawonTheme.accentBlue)
                                            }
                                            TextField("Filter columns…", text: $columnSearchText)
                                                .textFieldStyle(.roundedBorder)
                                                .controlSize(.small)
                                            ScrollView {
                                                VStack(alignment: .leading, spacing: 4) {
                                                    let needle = columnSearchText.trimmingCharacters(in: .whitespaces).lowercased()
                                                    ForEach(res.columns.filter { needle.isEmpty || $0.name.lowercased().contains(needle) }, id: \.name) { col in
                                                        Toggle(isOn: Binding(
                                                            get: { !hiddenColumns.contains(col.name) },
                                                            set: { visible in
                                                                if visible { hiddenColumns.remove(col.name) } else { hiddenColumns.insert(col.name) }
                                                            }
                                                        )) {
                                                            HStack {
                                                                Text(col.name)
                                                                    .font(.system(size: 11.5, design: .monospaced))
                                                                Spacer()
                                                                Text(col.dataType)
                                                                    .font(.system(size: 9.5, design: .monospaced))
                                                                    .foregroundStyle(.tertiary)
                                                            }
                                                        }
                                                        .toggleStyle(.checkbox)
                                                    }
                                                }
                                            }
                                            .frame(maxHeight: 220)
                                        }
                                        .padding(10)
                                        .frame(width: 260)
                                    }
                                }
                                Button {
                                    tab.pinnedBaselineResult = res
                                    state.statusMessage = "Pinned baseline (\(res.rowCount) rows) for Result Diff"
                                } label: {
                                    Label(tab.pinnedBaselineResult == nil ? "Pin Baseline" : "Re-Pin", systemImage: "pin")
                                        .font(.system(size: 11, weight: .medium))
                                }
                                .buttonStyle(.glass)
                                .controlSize(.mini)
                                if tab.pinnedBaselineResult != nil {
                                    Button {
                                        showResultDiffSheet = true
                                    } label: {
                                        Label("Diff vs Baseline", systemImage: "arrow.left.arrow.right.square")
                                            .font(.system(size: 11, weight: .medium))
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.mini)
                                }
                                Spacer()
                                Menu {
                                    Section("Copy Current Grid to Clipboard") {
                                        Button("Copy All as CSV") { copyResultToClipboard(res, format: "csv") }
                                        Button("Copy All as JSON") { copyResultToClipboard(res, format: "json") }
                                        Button("Copy All as SQL INSERT") { copyResultToClipboard(res, format: "sql") }
                                        Button("Copy All as Markdown Table") { copyResultToClipboard(res, format: "md") }
                                    }
                                    Divider()
                                    Section("Export Full Result to File (up to 50k rows)") {
                                        Button("Export CSV (.csv)…") { exportStreaming(res, format: "csv", ext: "csv") }
                                        Button("Export Excel (.xlsx)…") { exportStreaming(res, format: "xlsx", ext: "xlsx") }
                                        Button("Export JSON (.json)…") { exportStreaming(res, format: "json", ext: "json") }
                                        Button("Export NDJSON (.jsonl)…") { exportStreaming(res, format: "ndjson", ext: "jsonl") }
                                        Button("Export SQL INSERT (.sql)…") { exportStreaming(res, format: "sql", ext: "sql") }
                                        Button("Export Markdown (.md)…") { exportStreaming(res, format: "markdown", ext: "md") }
                                    }
                                } label: {
                                    HStack(spacing: 4) {
                                        Image(systemName: "square.and.arrow.up")
                                            .font(.system(size: 10.5))
                                        Text("Export / Copy")
                                            .font(.system(size: 11, weight: .medium))
                                        Image(systemName: "chevron.down")
                                            .font(.system(size: 8, weight: .semibold))
                                            .foregroundStyle(.secondary)
                                    }
                                    .padding(.horizontal, 9)
                                    .frame(height: 22)
                                    .contentShape(Capsule())
                                }
                                .menuStyle(.button)
                                .buttonStyle(.plain)
                                .menuIndicator(.hidden)
                                .fixedSize()
                                .glassEffect(.regular.interactive(), in: .capsule)

                                if showCloseResultButton {
                                    Button { tab.showResultsPane = false } label: {
                                        Image(systemName: "xmark")
                                            .font(.system(size: 10))
                                            .foregroundStyle(.secondary)
                                    }
                                    .buttonStyle(.plain)
                                    .help("Hide Results Pane")
                                }
                            }
                            .padding(.horizontal, 10)
                            .frame(height: 28)
                            .background(.bar)
                        }

                        if let sel = tab.selectedCell,
                           sel.row < res.rows.count,
                           sel.col < res.columns.count {
                            let colCells = res.rows.compactMap { row in sel.col < row.count ? row[sel.col] : nil }
                            CellInspectorView(
                                column: res.columns[sel.col],
                                cell: res.rows[sel.row][sel.col],
                                columnCells: colCells,
                                onClose: { tab.selectedCell = nil }
                            )
                            .frame(minWidth: 220, idealWidth: 290, maxWidth: 460)
                        }
                    }
                }
            } else {
                Text("Press ⌘↩ to execute statement")
                    .font(.system(size: 12))
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(TawonTheme.canvasBg)
            }
        }
        .sheet(isPresented: $tab.showSQLPreviewSheet) {
            VStack(alignment: .leading, spacing: 12) {
                Text("Review SQL Changes Before Commit")
                    .font(.headline)
                ScrollView {
                    Text(tab.previewStatements.joined(separator: "\n"))
                        .font(.system(size: 12.5, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(10)
                }
                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 8))
                .frame(height: 240)

                HStack {
                    Spacer()
                    Button("Cancel") { tab.showSQLPreviewSheet = false }
                        .buttonStyle(.glass)
                    Button("Commit \(tab.previewStatements.count) Statement(s)") {
                        Task { await state.commitStagedMutations(for: tab) }
                    }
                    .buttonStyle(.glassProminent)
                }
            }
            .padding(16)
            .frame(width: 560)
        }
        .sheet(isPresented: $showAddRowSheet) {
            if let res = tab.result {
                InsertRowSheet(columns: res.columns) { draft in
                    tab.stagedInserts.append(draft)
                }
            }
        }
        .sheet(isPresented: $showResultDiffSheet) {
            if let base = tab.pinnedBaselineResult, let curr = tab.result {
                ResultDiffSheet(baseline: base, current: curr)
            }
        }
    }

    private func copyResultToClipboard(_ result: QueryResult, format: String) {
        let content = formatResultText(result, format: format)
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(content, forType: .string)
        state.statusMessage = "Copied \(result.rowCount) row(s) as \(format.uppercased()) to clipboard"
    }

    private func exportStreaming(_ result: QueryResult, format: String, ext: String) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(tab.title).\(ext)"
        guard panel.runModal() == .OK, let url = panel.url else { return }

        if let cid = tab.connectionId, !result.executedSql.isEmpty {
            Task {
                do {
                    _ = try await state.exportQuery(ExportQueryRequest(
                        connectionId: cid,
                        database: tab.database,
                        schema: tab.schema,
                        table: result.editTarget?.table ?? tab.table,
                        sql: result.executedSql,
                        format: format,
                        outputPath: url.path,
                        limit: 50000
                    ))
                } catch {
                    state.statusMessage = "Export failed: \(error.localizedDescription)"
                }
            }
        } else {
            let content = formatResultText(result, format: ext == "md" ? "md" : format)
            try? content.write(to: url, atomically: true, encoding: .utf8)
            state.statusMessage = "Exported \(result.rowCount) rows as \(format.uppercased())"
        }
    }

    private func formatResultText(_ result: QueryResult, format: String) -> String {
        switch format {
        case "json":
            let rowsArray: [[String: Any]] = result.rows.map { row in
                var dict: [String: Any] = [:]
                for (i, col) in result.columns.enumerated() where i < row.count {
                    dict[col.name] = row[i].kind == .null ? NSNull() : row[i].display
                }
                return dict
            }
            if let data = try? JSONSerialization.data(withJSONObject: rowsArray, options: [.prettyPrinted, .sortedKeys]),
               let str = String(data: data, encoding: .utf8) {
                return str
            }
            return "[]"
        case "sql":
            let tbl = result.editTarget?.table ?? tab.table ?? "exported_table"
            let cols = result.columns.map(\.name).joined(separator: ", ")
            return result.rows.map { row in
                let vals = row.map { cell -> String in
                    switch cell.kind {
                    case .null: return "NULL"
                    case .int, .float, .bool: return cell.display
                    default: return "'" + cell.display.replacingOccurrences(of: "'", with: "''") + "'"
                    }
                }.joined(separator: ", ")
                return "INSERT INTO \(tbl) (\(cols)) VALUES (\(vals));"
            }.joined(separator: "\n")
        case "md":
            var lines: [String] = []
            lines.append("| " + result.columns.map(\.name).joined(separator: " | ") + " |")
            lines.append("| " + result.columns.map { _ in "---" }.joined(separator: " | ") + " |")
            for row in result.rows {
                lines.append("| " + row.map(\.display).joined(separator: " | ") + " |")
            }
            return lines.joined(separator: "\n")
        default:
            var lines: [String] = []
            lines.append(result.columns.map { csvEscape($0.name) }.joined(separator: ","))
            for row in result.rows {
                lines.append(row.map { $0.kind == .null ? "" : csvEscape($0.display) }.joined(separator: ","))
            }
            return lines.joined(separator: "\n")
        }
    }

    private func csvEscape(_ s: String) -> String {
        if s.contains(",") || s.contains("\"") || s.contains("\n") {
            return "\"" + s.replacingOccurrences(of: "\"", with: "\"\"") + "\""
        }
        return s
    }
}

// MARK: - Table Structure / DDL Pane

private struct TableStructurePane: View {
    let tab: WorkspaceTab

    var body: some View {
        Group {
            if let st = tab.structure {
                ScrollView {
                    VStack(alignment: .leading, spacing: 18) {
                        Text("\(st.table) — Columns (\(st.columns.count))")
                            .font(.system(size: 14, weight: .semibold))

                        Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 6) {
                            GridRow {
                                Text("#").bold()
                                Text("Column").bold()
                                Text("Type").bold()
                                Text("Nullable").bold()
                                Text("Default").bold()
                            }
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            Divider()
                            ForEach(st.columns) { col in
                                GridRow {
                                    Text("\(col.ordinalPosition)").monospacedDigit().foregroundStyle(.secondary)
                                    HStack(spacing: 4) {
                                        if col.primaryKey {
                                            Image(systemName: "key.fill").foregroundStyle(TawonTheme.warningAmber).font(.caption2)
                                        }
                                        Text(col.name)
                                            .font(.system(size: 12.5, design: .monospaced))
                                    }
                                    Text(col.dataType)
                                        .font(.system(size: 12, design: .monospaced))
                                        .foregroundStyle(TawonTheme.accentBlue)
                                    Text(col.nullable ? "YES" : "NO")
                                        .font(.caption)
                                        .foregroundStyle(.secondary)
                                    Text(col.defaultValue ?? "—")
                                        .font(.system(size: 11.5, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                }
                            }
                        }

                        if !st.foreignKeys.isEmpty {
                            Text("Foreign Keys")
                                .font(.system(size: 14, weight: .semibold))
                            ForEach(st.foreignKeys) { fk in
                                Text("\(fk.name): (\((fk.columns ?? []).joined(separator: ", "))) → \(fk.referencedTable)(\((fk.referencedColumns ?? []).joined(separator: ", ")))")
                                    .font(.system(size: 12, design: .monospaced))
                                    .foregroundStyle(.secondary)
                            }
                        }

                        if let ddl = st.ddl, !ddl.isEmpty {
                            Text("DDL")
                                .font(.system(size: 14, weight: .semibold))
                            Text(ddl)
                                .font(.system(size: 12.5, design: .monospaced))
                                .textSelection(.enabled)
                                .padding(12)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 10))
                        }
                    }
                    .padding(16)
                }
            } else if let err = tab.errorMessage {
                Text(err).foregroundStyle(TawonTheme.prodRed).padding()
            } else {
                ProgressView("Loading structure…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(
            RoundedRectangle(cornerRadius: 14, style: .continuous)
                .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
        )
    }
}

// MARK: - Driver Manager Sheet

private struct DriverManagerSheet: View {
    @Bindable var state: AppState
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Native Go Driver Manager")
                        .font(.headline)
                    Text("All drivers are bundled directly in tawon-engine with zero JVM runtime.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button("Done") { dismiss() }
                    .buttonStyle(.glass)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            List(state.engines) { spec in
                HStack(spacing: 12) {
                    Image(systemName: spec.kind.symbolName)
                        .font(.title3)
                        .foregroundStyle(TawonTheme.engineTint(for: spec.kind))
                        .frame(width: 24)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack(spacing: 6) {
                            Text(spec.label).font(.body.weight(.medium))
                            Text(spec.category.uppercased())
                                .font(.system(size: 9, weight: .semibold))
                                .padding(.horizontal, 6)
                                .padding(.vertical, 1)
                                .background(Color.primary.opacity(0.08), in: Capsule())
                                .foregroundStyle(.secondary)
                        }
                        Text(capabilitySummary(spec))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    }
                    Spacer()
                    Label("Bundled", systemImage: "checkmark.circle.fill")
                        .font(.caption)
                        .foregroundStyle(TawonTheme.runGreen)
                }
                .padding(.vertical, 4)
            }
            .frame(height: 360)
        }
        .frame(width: 560)
    }

    private func capabilitySummary(_ spec: EngineSpec) -> String {
        var tags: [String] = []
        if spec.defaultPort > 0 { tags.append("Port \(spec.defaultPort)") }
        if spec.capabilities.sql { tags.append("SQL") }
        if spec.capabilities.inlineEdit { tags.append("Inline Edit") }
        if spec.capabilities.supportsSshTunnel { tags.append("SSH Tunnel") }
        if spec.capabilities.supportsTls { tags.append("TLS") }
        return tags.joined(separator: " • ")
    }
}

private struct InsertRowSheet: View {
    let columns: [ColumnMeta]
    let onStageInsert: ([String: String]) -> Void
    @Environment(\.dismiss) private var dismiss
    @LocalState private var values: [String: String] = [:]

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Stage New Row (INSERT)")
                    .font(.headline)
                Spacer()
                Button("Cancel") { dismiss() }
                    .buttonStyle(.glass)
            }
            .padding(14)
            Divider()

            Form {
                ForEach(columns, id: \.name) { col in
                    TextField(
                        "\(col.name) (\(col.dataType))",
                        text: Binding(
                            get: { values[col.name] ?? "" },
                            set: { values[col.name] = $0 }
                        ),
                        prompt: Text(col.primaryKey == true ? "Auto / optional" : (col.nullable ? "NULL" : "Required"))
                    )
                }
            }
            .formStyle(.grouped)
            .frame(height: 320)

            Divider()
            HStack {
                Spacer()
                Button("Stage Row") {
                    onStageInsert(values)
                    dismiss()
                }
                .buttonStyle(.glassProminent)
                .keyboardShortcut(.defaultAction)
            }
            .padding(12)
        }
        .frame(width: 460)
    }
}

private struct SnippetsSheet: View {
    @Bindable var state: AppState
    @Environment(\.dismiss) private var dismiss
    @LocalState private var newName: String = ""
    @LocalState private var newSQL: String = ""

    var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Saved SQL Snippets")
                    .font(.headline)
                Spacer()
                Button("Done") { dismiss() }
                    .buttonStyle(.glass)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)
            Divider()

            HStack(spacing: 8) {
                TextField("Snippet name", text: $newName)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 170)
                TextField("SQL text…", text: $newSQL)
                    .textFieldStyle(.roundedBorder)
                Button("Save") {
                    guard !newName.isEmpty && !newSQL.isEmpty else { return }
                    Task {
                        await state.saveSnippet(name: newName, sql: newSQL, connectionId: state.activeTab?.connectionId)
                        newName = ""
                        newSQL = ""
                    }
                }
                .buttonStyle(.glassProminent)
                .controlSize(.small)
            }
            .padding(12)

            Divider()

            if state.savedQueries.isEmpty {
                Text("No saved snippets yet. Use Built-in Templates below or click the bookmark button in any SQL console.")
                    .foregroundStyle(.secondary)
                    .font(.caption)
                    .padding(10)
            }

            List {
                if !state.savedQueries.isEmpty {
                    Section("Your Saved Snippets") {
                        ForEach(state.savedQueries) { q in
                            snippetRow(name: q.name, sql: q.sql, connectionId: q.connectionId)
                        }
                    }
                }
                Section("Built-in SQL Templates") {
                    ForEach(builtInTemplates, id: \.name) { tmpl in
                        snippetRow(name: tmpl.name, sql: tmpl.sql, connectionId: state.activeTab?.connectionId)
                    }
                }
            }
            .frame(height: 340)
        }
        .frame(width: 640)
    }

    private func snippetRow(name: String, sql: String, connectionId: String?) -> some View {
        HStack {
            VStack(alignment: .leading, spacing: 3) {
                Text(name).font(.body.weight(.medium))
                Text(sql)
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(2)
            }
            Spacer()
            Button("Insert") {
                if let active = state.activeTab, active.kind == .queryConsole {
                    active.sqlText += (active.sqlText.hasSuffix("\n") || active.sqlText.isEmpty ? "" : "\n") + sql + "\n"
                    active.isModified = true
                } else {
                    let tab = state.openNewQueryTab(connection: state.connection(for: connectionId))
                    tab.title = name
                    tab.sqlText = sql + "\n"
                }
                dismiss()
            }
            .buttonStyle(.glass)
            .controlSize(.small)

            Button("New Tab") {
                let tab = state.openNewQueryTab(connection: state.connection(for: connectionId))
                tab.title = name
                tab.sqlText = sql + "\n"
                dismiss()
            }
            .buttonStyle(.glass)
            .controlSize(.small)
        }
        .padding(.vertical, 3)
    }

    private var builtInTemplates: [(name: String, sql: String)] {
        [
            ("Top-N Per Group (Window ROW_NUMBER)", "WITH ranked AS (\n  SELECT *, ROW_NUMBER() OVER (PARTITION BY group_col ORDER BY metric_col DESC) AS rn\n  FROM my_table\n)\nSELECT * FROM ranked WHERE rn <= 3;"),
            ("Find Duplicate Rows", "SELECT col_name, COUNT(*) AS dup_count\nFROM my_table\nGROUP BY col_name\nHAVING COUNT(*) > 1\nORDER BY dup_count DESC;"),
            ("Parameterized Lookup (:id)", "SELECT *\nFROM my_table\nWHERE id = :id\nLIMIT 50;"),
            ("Conditional Pivot / Summary", "SELECT status,\n  COUNT(*) AS total,\n  SUM(CASE WHEN amount > 0 THEN amount ELSE 0 END) AS positive_sum\nFROM orders\nGROUP BY status;"),
            ("PostgreSQL Largest Tables", "SELECT relname AS table_name, pg_size_pretty(pg_total_relation_size(relid)) AS total_size\nFROM pg_catalog.pg_statio_user_tables\nORDER BY pg_total_relation_size(relid) DESC\nLIMIT 25;"),
            ("SQLite Schema Overview", "SELECT type, name, tbl_name, sql\nFROM sqlite_master\nWHERE name NOT LIKE 'sqlite_%'\nORDER BY type, name;"),
        ]
    }
}

// MARK: - Query History Drawer

private struct HistoryInspectorView: View {
    @Bindable var state: AppState

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("Query History")
                    .font(.system(size: 12.5, weight: .semibold))
                Spacer()
                Button {
                    Task { await state.refreshHistory() }
                } label: {
                    Image(systemName: "arrow.clockwise")
                }
                .buttonStyle(.plain)
            }
            .padding(12)
            Divider()
            List(state.history) { entry in
                VStack(alignment: .leading, spacing: 4) {
                    Text(entry.sql)
                        .font(.system(size: 11.5, design: .monospaced))
                        .lineLimit(3)
                    HStack {
                        if let err = entry.error, !err.isEmpty {
                            Text("Error").foregroundStyle(TawonTheme.prodRed)
                        } else {
                            Text("\(entry.rowCount) rows • \(entry.durationMs) ms").foregroundStyle(.secondary)
                        }
                        Spacer()
                        Button("Load") {
                            if let active = state.activeTab, active.kind == .queryConsole {
                                active.sqlText = entry.sql
                            } else {
                                let t = state.openNewQueryTab(connection: state.connection(for: entry.connectionId))
                                t.sqlText = entry.sql
                            }
                        }
                        .buttonStyle(.glass)
                        .controlSize(.mini)
                    }
                    .font(.caption2)
                }
                .padding(.vertical, 3)
            }
            .scrollContentBackground(.hidden)
        }
    }
}
