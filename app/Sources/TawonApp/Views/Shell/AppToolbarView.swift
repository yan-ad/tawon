import SwiftUI

/// The two window-level controls that sit right of the tabs: the side panel and everything that is not used every minute.
struct WindowActions: View {
    @Bindable var state: AppState

    var body: some View {
        HStack(spacing: 0) {
            ChromeIconButton(icon: "sidebar.right", help: "Library, files, and history", size: 28, glyph: 13, isActive: state.rightPanel != nil) {
                state.toggle(state.rightPanel ?? state.lastRightPanel)
            }
            Menu {
                Section("Data") {
                    Button("Data Transfer…", systemImage: "arrow.left.arrow.right") { state.showDataStudioSheet = true }
                    Button("Schema Diff…", systemImage: "plus.forwardslash.minus") { state.showSchemaDiffSheet = true }
                    Button("Database Backups…", systemImage: "externaldrive") { state.showBackupTasksSheet = true }
                    Button("Run SQL Files…", systemImage: "play.rectangle.on.rectangle") { state.showSQLFolderSheet = true }
                }
                Section("Explore") {
                    Button("ER Diagram", systemImage: "point.3.connected.trianglepath.dotted") {
                        state.withContextConnection { connection in
                            let tab = state.activeTab?.connectionId == connection.id ? state.activeTab : nil
                            await state.openERDiagramTab(connectionId: connection.id, database: tab?.database ?? connection.database ?? "", schema: tab?.schema ?? "")
                        }
                    }
                    Button("Visual Query Builder", systemImage: "square.grid.2x2") {
                        state.withContextConnection { connection in
                            let tab = state.activeTab?.connectionId == connection.id ? state.activeTab : nil
                            await state.openQueryBuilderTab(connection: connection, database: tab?.database ?? connection.database, schema: tab?.schema)
                        }
                    }
                    Button("Server Activity", systemImage: "waveform.path.ecg") {
                        state.withContextConnection { await state.openServerMonitorTab(connection: $0) }
                    }
                    Button("Query Profiler…", systemImage: "gauge.with.dots.needle.67percent") { state.showBenchmarkSheet = true }
                    Button("Column Lineage…", systemImage: "arrow.triangle.branch") { state.openLineageAnalyzer(sql: state.activeTab?.sqlText ?? "") }
                    Button("Schema Documentation…", systemImage: "doc.richtext") { state.showSchemaDocsSheet = true }
                    Button("Audit Trail…", systemImage: "list.bullet.clipboard") { state.showAuditLogSheet = true }
                }
                Section {
                    Picker("Appearance", systemImage: "circle.lefthalf.filled", selection: $state.appearance) {
                        ForEach(AppAppearance.allCases) { Text($0.label).tag($0) }
                    }
                    .pickerStyle(.menu)
                    Button("Driver Manager…", systemImage: "shippingbox") { state.showDriverManager = true }
                    Button("MCP Settings…", systemImage: "network") { state.showMCPSettingsSheet = true }
                    Button("Settings…", systemImage: "gearshape") { state.showSettingsSheet = true }
                }
            } label: {
                ChromeGlyph(icon: "ellipsis", size: 28, glyph: 13)
            }
            .chromeMenu()
            .help("Tools and settings")
        }
        .padding(.horizontal, 2)
        .frame(height: 30)
        .glassEffect(.regular, in: .capsule)
    }
}
