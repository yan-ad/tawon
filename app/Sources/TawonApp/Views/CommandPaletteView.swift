import SwiftUI

public struct CommandPaletteView: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss
    @LocalState private var query: String = ""
    @LocalState private var remoteHits: [ObjectSearchHit] = []

    private struct PaletteItem: Identifiable {
        let id: String
        let title: String
        let subtitle: String
        let icon: String
        let action: () -> Void
    }

    public init(state: AppState) {
        self.state = state
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 8) {
                Image(systemName: "magnifyingglass")
                    .foregroundStyle(.secondary)
                TextField("Jump to connection, table, ER diagram, or action…", text: $query)
                    .textFieldStyle(.plain)
                    .font(.title3)
                    .onChange(of: query) { _, newValue in
                        Task {
                            remoteHits = await state.searchRemoteObjects(query: newValue)
                        }
                    }
            }
            .padding(14)

            Divider()

            List(filteredItems) { item in
                Button {
                    item.action()
                    dismiss()
                } label: {
                    HStack(spacing: 10) {
                        Image(systemName: item.icon)
                            .frame(width: 18)
                            .foregroundStyle(.tint)
                        VStack(alignment: .leading, spacing: 1) {
                            Text(item.title)
                                .font(.body)
                            Text(item.subtitle)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                        Spacer()
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
            }
            .listStyle(.inset)
            .frame(height: 340)
        }
        .frame(width: 540)
    }

    private var filteredItems: [PaletteItem] {
        var all: [PaletteItem] = [
            PaletteItem(id: "act.newConsole", title: "New Query Console", subtitle: "Open a new SQL tab (⌘N)", icon: "terminal") {
                state.openNewQueryTab()
            },
            PaletteItem(id: "act.newConn", title: "New Database Connection", subtitle: "PostgreSQL, MySQL, SQLite, SQL Server, ClickHouse, Redis, MongoDB", icon: "plus.circle") {
                state.editingConnection = nil
                state.showConnectionSheet = true
            },
            PaletteItem(id: "act.diff", title: "Schema Diff & Sync", subtitle: "Compare two databases and generate target migration DDL", icon: "arrow.left.arrow.right") {
                state.showSchemaDiffSheet = true
            },
            PaletteItem(id: "act.snippets", title: "Saved SQL Snippets", subtitle: "Browse and insert saved queries", icon: "bookmark") {
                state.showSnippetsDrawer = true
            },
            PaletteItem(id: "act.playground", title: "Create SQLite Playground", subtitle: "Spin up a seeded local SQLite sample database", icon: "sparkles") {
                Task { await state.createSamplePlayground() }
            }
        ]

        if let cid = state.activeTab?.connectionId ?? state.selectedConnectionID ?? state.connections.first?.id,
           let conn = state.connection(for: cid) {
            all.append(PaletteItem(
                id: "act.er",
                title: "Open ER Diagram: \(conn.name)",
                subtitle: "Visualize tables and foreign-key relationships",
                icon: "point.3.connected.trianglepath.dotted"
            ) {
                Task {
                    await state.openERDiagramTab(connectionId: conn.id, database: conn.database ?? "main", schema: "")
                }
            })
        }

        for conn in state.connections {
            all.append(PaletteItem(
                id: "conn.\(conn.id)",
                title: "Connect: \(conn.name)",
                subtitle: conn.engine.rawValue.uppercased(),
                icon: conn.engine.symbolName
            ) {
                Task { await state.connect(conn) }
            })
        }

        var seenTableKeys = Set<String>()
        for hit in remoteHits {
            let key = "\(hit.connectionId)|\(hit.database ?? "")|\(hit.schema ?? "")|\(hit.table)"
            seenTableKeys.insert(key)
            all.append(PaletteItem(
                id: "hit.\(hit.id)",
                title: hit.table,
                subtitle: "\(hit.connectionName) • \(hit.database ?? "") (\(hit.kind))",
                icon: "tablecells"
            ) {
                Task {
                    await state.openTableDataTab(
                        connectionId: hit.connectionId,
                        database: hit.database ?? "",
                        schema: hit.schema ?? "",
                        table: hit.table
                    )
                }
            })
        }

        for (key, tables) in state.tablesByKey {
            let parts = key.split(separator: "|", omittingEmptySubsequences: false).map(String.init)
            guard parts.count == 3 else { continue }
            let connName = state.connection(for: parts[0])?.name ?? ""
            for tbl in tables {
                let dedup = "\(parts[0])|\(parts[1])|\(parts[2])|\(tbl.name)"
                if seenTableKeys.contains(dedup) { continue }
                all.append(PaletteItem(
                    id: "tbl.\(dedup)",
                    title: tbl.name,
                    subtitle: "\(connName) • \(parts[1])\(parts[2].isEmpty ? "" : ".\(parts[2])")",
                    icon: "tablecells"
                ) {
                    Task {
                        await state.openTableDataTab(
                            connectionId: parts[0],
                            database: parts[1],
                            schema: parts[2],
                            table: tbl.name
                        )
                    }
                })
            }
        }

        let needle = query.trimmingCharacters(in: .whitespaces).lowercased()
        guard !needle.isEmpty else { return all }
        return all.filter {
            $0.title.lowercased().contains(needle) || $0.subtitle.lowercased().contains(needle)
        }
    }
}
