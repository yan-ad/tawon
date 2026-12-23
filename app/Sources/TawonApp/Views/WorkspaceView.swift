import AppKit
import SwiftUI
import UniformTypeIdentifiers

public struct WorkspaceView: View {
    @Bindable public var state: AppState
    @LocalState private var isDropTargeted = false
    @LocalState private var isFullScreen = false

    public init(state: AppState) {
        self.state = state
    }

    public var body: some View {
        HStack(spacing: 0) {
            if state.sidebarVisible {
                ConnectionSidebarView(state: state)
                    .frame(width: state.sidebarWidth)
                    .transition(.move(edge: .leading).combined(with: .opacity))
                PaneResizeHandle(width: $state.sidebarWidth, range: 200...440, isGap: true)
            }
            VStack(spacing: 0) {
                topRow
                HStack(spacing: 0) {
                    workspace
                        .frame(minWidth: 0, maxWidth: .infinity, maxHeight: .infinity)
                        .island()
                    if let panel = state.rightPanel {
                        PaneResizeHandle(width: $state.rightPanelWidth, range: 240...520, growsRightward: false, isGap: true)
                        RightPanelView(state: state, panel: panel)
                            .frame(width: state.rightPanelWidth)
                            .island()
                    }
                }
                .padding(.leading, state.sidebarVisible ? 0 : TawonTheme.islandGap)
                .padding([.trailing, .bottom], TawonTheme.islandGap)
            }
        }
        .animation(.snappy(duration: 0.22), value: state.sidebarVisible)
        .background { WindowCanvas(tint: canvasTint) }
        .background(TrafficLightAligner(barHeight: Self.topRowHeight))
        .foregroundStyle(TawonTheme.foreground)
        .overlay(alignment: .bottomTrailing) { StatusToast(message: state.statusMessage) }
        .overlay { if isDropTargeted { dropHint } }
        .ignoresSafeArea(.all, edges: .top)
        .onReceive(NotificationCenter.default.publisher(for: NSWindow.willEnterFullScreenNotification)) { _ in isFullScreen = true }
        .onReceive(NotificationCenter.default.publisher(for: NSWindow.willExitFullScreenNotification)) { _ in isFullScreen = false }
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

    static let topRowHeight: CGFloat = 46

    private var topRow: some View {
        HStack(spacing: 6) {
            if !state.sidebarVisible {
                ChromeIconButton(icon: "sidebar.left", help: AppCommand.toggleSidebar.help("Show sidebar"), size: 28, glyph: 14) { state.sidebarVisible = true }
            }
            if state.tabs.isEmpty {
                Spacer()
            } else {
                EditorTabBar(state: state)
            }
            WindowActions(state: state)
        }
        .padding(.leading, state.sidebarVisible ? 0 : (isFullScreen ? TawonTheme.islandGap : 88))
        .padding(.trailing, TawonTheme.islandGap)
        .frame(height: Self.topRowHeight)
        .background(WindowDragArea())
    }

    private var canvasTint: Color? {
        let connection = state.connection(for: state.activeTab?.connectionId ?? state.selectedConnectionID)
        return connection?.environment == .production ? TawonTheme.prodRed : TawonTheme.connectionTint(for: connection)
    }

    private var workspace: some View {
        VStack(spacing: 0) {
            if let error = state.engineError {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.octagon.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(error).font(.system(size: 12)).textSelection(.enabled)
                    Spacer()
                    Button("Retry") { Task { await state.bootstrap() } }.controlSize(.small)
                }
                .padding(.horizontal, 12)
                .frame(minHeight: 36)
                .background(TawonTheme.prodRed.opacity(0.1))
                .overlay(alignment: .bottom) { HairlineDivider() }
            }
            if let active = state.activeTab {
                TabContentView(state: state, tab: active)
                    .frame(minWidth: 0, maxWidth: .infinity, minHeight: 0, maxHeight: .infinity)
            } else if state.engineReady || state.engineError != nil {
                WelcomeView(state: state)
            } else {
                Color.clear
            }
        }
    }

    private var dropHint: some View {
        VStack(spacing: 8) {
            Image(systemName: "arrow.down.doc").font(.system(size: 28))
            Text("Drop to open").font(.system(size: 14, weight: .medium))
            Text("CSV, TSV, JSON, Parquet, Excel, or SQLite")
                .font(.system(size: 12))
                .foregroundStyle(TawonTheme.mutedForeground)
        }
        .padding(28)
        .glassEffect(.regular.tint(.accentColor.opacity(0.25)), in: .rect(cornerRadius: 20))
        .allowsHitTesting(false)
    }
}

// MARK: - Tab Content Router

/// Query and table panes keep their toolbars when the tab changes and only swap the editor and grid. The rest hold per-tab view state, so they are rebuilt.
private struct TabContentView: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab

    var body: some View {
        switch tab.kind {
        case .queryConsole:
            QueryConsolePane(state: state, tab: tab)
        case .tableData:
            ResultAreaView(state: state, tab: tab)
        case .tableStructure:
            TableDesignerView(state: state, tab: tab).padding(8).id(tab.id)
        case .erDiagram:
            ERDiagramView(state: state, tab: tab).padding(8).id(tab.id)
        case .redisBrowser:
            RedisBrowserView(state: state, tab: tab).padding(8).id(tab.id)
        case .serverMonitor:
            ServerMonitorView(state: state, tab: tab).padding(8).id(tab.id)
        case .mongoBrowser:
            MongoBrowserView(state: state, tab: tab).padding(8).id(tab.id)
        case .queryBuilder:
            VisualQueryBuilderView(state: state, tab: tab).padding(8).id(tab.id)
        }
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
                    .buttonStyle(.bordered)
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
