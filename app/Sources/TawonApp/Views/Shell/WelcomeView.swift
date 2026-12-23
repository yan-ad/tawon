import SwiftUI

/// Shown when no tab is open: how to begin on a fresh install, else a short jump list.
struct WelcomeView: View {
    @Bindable var state: AppState

    var body: some View {
        GeometryReader { geometry in
            ScrollView {
                Group {
                    if state.connections.isEmpty { intro } else { jumpList }
                }
                .frame(maxWidth: 520)
                .padding(32)
                .frame(maxWidth: .infinity, minHeight: geometry.size.height)
            }
        }
    }

    private var intro: some View {
        VStack(spacing: 14) {
            Image(systemName: "cylinder.split.1x2")
                .font(.system(size: 40, weight: .light))
                .foregroundStyle(.secondary)
            Text("Connect a database to begin").font(.system(size: 22, weight: .semibold))
            HStack(spacing: 8) {
                Button("New Connection…") { state.newConnection() }.buttonStyle(.glassProminent)
                Button("Open Sample Database") { Task { await state.createSamplePlayground() } }.buttonStyle(.glass)
            }
            .controlSize(.large)
            .padding(.top, 6)
            Menu("Import from another app") { ImportConnectionItems(state: state) }
                .menuStyle(.button)
                .buttonStyle(.plain)
                .foregroundStyle(.secondary)
                .fixedSize()
        }
    }

    private var jumpList: some View {
        VStack(alignment: .leading, spacing: 22) {
            HStack(spacing: 8) {
                Button("New Query  \(AppCommand.newQuery.keyLabel)") { state.perform(.newQuery) }
                Button("Quick Open  \(AppCommand.quickOpen.keyLabel)") { state.perform(.quickOpen) }
            }
            .buttonStyle(.glass)
            .controlSize(.large)

            section("Connections") {
                ForEach(quickConnections) { connection in
                    WelcomeRow(
                        icon: connection.engine.symbolName,
                        tint: TawonTheme.connectionTint(for: connection) ?? TawonTheme.foreground,
                        title: connection.name,
                        subtitle: subtitle(connection)
                    ) {
                        state.openNewQueryTab(connection: connection)
                    }
                }
            }
            if !state.history.isEmpty {
                section("Recent Queries") {
                    ForEach(recentQueries) { entry in
                        WelcomeRow(
                            icon: "clock",
                            tint: TawonTheme.mutedForeground,
                            title: entry.sql.split(whereSeparator: \.isWhitespace).joined(separator: " "),
                            subtitle: state.connection(for: entry.connectionId)?.name ?? ""
                        ) {
                            state.openSQL(entry.sql, title: nil, connectionId: entry.connectionId)
                        }
                    }
                }
            }
        }
    }

    private var recentQueries: [HistoryEntry] {
        var seen = Set<String>()
        return Array(state.history.filter { seen.insert($0.sql).inserted }.prefix(5))
    }

    /// Connections from recent history first, then the rest by name.
    private var quickConnections: [ConnectionConfig] {
        var seen = Set<String>()
        let recent = state.history.compactMap { state.connection(for: $0.connectionId) }
        return Array((recent + state.connections).filter { seen.insert($0.id).inserted }.prefix(6))
    }

    private func subtitle(_ connection: ConnectionConfig) -> String {
        if connection.engine == .sqlite { return (connection.filePath as NSString?)?.lastPathComponent ?? "SQLite" }
        return [connection.engine.rawValue, connection.host, connection.database].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func section<Content: View>(_ title: String, @ViewBuilder content: () -> Content) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title)
                .font(.system(size: 11, weight: .semibold))
                .foregroundStyle(.secondary)
                .padding(.leading, 10)
                .padding(.bottom, 2)
            content()
        }
    }
}

private struct WelcomeRow: View {
    let icon: String
    let tint: Color
    let title: String
    let subtitle: String
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            HStack(spacing: 10) {
                Image(systemName: icon).foregroundStyle(tint).frame(width: 18)
                Text(title).lineLimit(1)
                Spacer(minLength: 16)
                Text(subtitle).foregroundStyle(.secondary).lineLimit(1).layoutPriority(-1)
            }
            .font(.system(size: 13))
            .padding(.horizontal, 10)
            .frame(height: 32)
        }
        .buttonStyle(ChromeButtonStyle())
    }
}

/// Shared by the sidebar's Import / Export menu and the welcome screen.
struct ImportConnectionItems: View {
    let state: AppState

    var body: some View {
        Button("Import Tawon Config…") { state.importConnectionsFromFile() }
        Button("Import DBeaver or Navicat…") {
            state.vaultSheetInitialVaultTab = false
            state.showVaultImportSheet = true
        }
        Button("Import Encrypted Vault…") {
            state.vaultSheetInitialVaultTab = true
            state.showVaultImportSheet = true
        }
    }
}
