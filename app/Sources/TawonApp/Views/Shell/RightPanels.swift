import SwiftUI

struct RightPanelView: View {
    @Bindable var state: AppState
    let panel: RightPanel

    var body: some View {
        switch panel {
        case .sqlLibrary: SQLLibraryPanel(state: state)
        case .sqlFiles: SQLFilesPanel(state: state)
        case .history: HistoryPanel(state: state)
        }
    }
}

private struct PanelScaffold<Actions: View, Content: View>: View {
    let title: String
    let state: AppState
    @Binding var search: String
    @ViewBuilder let actions: Actions
    @ViewBuilder let content: Content

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 2) {
                Picker("Panel", selection: Binding(get: { state.rightPanel ?? .sqlLibrary }, set: { panel in
                    if state.rightPanel != panel { state.toggle(panel) }
                })) {
                    Text("Library").tag(RightPanel.sqlLibrary)
                    Text("Files").tag(RightPanel.sqlFiles)
                    Text("History").tag(RightPanel.history)
                }
                .pickerStyle(.segmented)
                .labelsHidden()
                .controlSize(.small)
                .help(title)
                Spacer(minLength: 4)
                actions
            }
            .padding(.horizontal, 8)
            .frame(height: 38)

            SearchField(text: $search, prompt: "Search…").padding([.horizontal, .bottom], 8)
            content.frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

/// Recessed capsule search field.
struct SearchField<Accessory: View>: View {
    @Binding var text: String
    let prompt: String
    @ViewBuilder var accessory: Accessory

    var body: some View {
        HStack(spacing: 5) {
            Image(systemName: "magnifyingglass")
                .font(.system(size: 10.5))
                .foregroundStyle(TawonTheme.mutedForeground)
            TextField(prompt, text: $text)
                .textFieldStyle(.plain)
                .font(.system(size: 12))
            if !text.isEmpty {
                Button { text = "" } label: {
                    Image(systemName: "xmark.circle.fill").font(.system(size: 10.5)).foregroundStyle(TawonTheme.mutedForeground)
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Clear search")
            }
            accessory
        }
        .padding(.horizontal, 9)
        .frame(height: 28)
        .background(TawonTheme.trough, in: Capsule())
    }
}

extension SearchField where Accessory == EmptyView {
    init(text: Binding<String>, prompt: String) {
        self.init(text: text, prompt: prompt) { EmptyView() }
    }
}

private struct PanelRow: View {
    let title: String
    let detail: String
    var isError = false
    var isCode = false
    let action: () -> Void

    var body: some View {
        Button(action: action) {
            VStack(alignment: .leading, spacing: 3) {
                Text(title)
                    .font(isCode ? .system(size: 11.5, design: .monospaced) : .system(size: 12))
                    .lineLimit(isCode ? 3 : 1)
                    .multilineTextAlignment(.leading)
                Text(detail)
                    .font(.system(size: 11))
                    .foregroundStyle(isError ? TawonTheme.prodRed : TawonTheme.mutedForeground)
                    .lineLimit(1)
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
        .buttonStyle(ChromeButtonStyle())
    }
}

private struct PanelMessage: View {
    let text: String

    var body: some View {
        Text(text)
            .font(.system(size: 12))
            .foregroundStyle(TawonTheme.mutedForeground)
            .multilineTextAlignment(.center)
            .padding(24)
            .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

// MARK: - Query history

private struct HistoryPanel: View {
    @Bindable var state: AppState
    @LocalState private var search = ""

    var body: some View {
        PanelScaffold(title: "Query History", state: state, search: $search) {
            ChromeIconButton(icon: "arrow.clockwise", help: "Refresh", glyph: 12) { Task { await state.refreshHistory() } }
        } content: {
            let entries = search.isEmpty ? state.history : state.history.filter { $0.sql.localizedCaseInsensitiveContains(search) }
            if entries.isEmpty {
                PanelMessage(text: search.isEmpty ? "Queries you run appear here." : "No matching queries.")
            } else {
                ScrollView {
                    LazyVStack(spacing: 1) {
                        ForEach(entries) { entry in
                            let failed = entry.error?.isEmpty == false
                            let name = state.connection(for: entry.connectionId)?.name
                            PanelRow(
                                title: entry.sql.trimmingCharacters(in: .whitespacesAndNewlines),
                                detail: [name, failed ? "Failed" : "\(entry.rowCount) rows · \(entry.durationMs) ms"].compactMap { $0 }.joined(separator: " · "),
                                isError: failed,
                                isCode: true
                            ) {
                                state.openSQL(entry.sql, title: nil, connectionId: entry.connectionId)
                            }
                            .help(entry.error ?? entry.executedAt)
                        }
                    }
                    .padding(.horizontal, 6)
                }
            }
        }
    }
}

// MARK: - SQL library

private struct SQLLibraryPanel: View {
    @Bindable var state: AppState
    @LocalState private var search = ""

    var body: some View {
        PanelScaffold(title: "SQL Library", state: state, search: $search) {
            ChromeIconButton(icon: "square.and.arrow.down", help: AppCommand.save.help("Save current query"), glyph: 12) {
                if let tab = state.activeTab, tab.kind == .queryConsole { state.saveToLibrary(tab) }
            }
            .disabled(state.activeTab?.kind != .queryConsole)
        } content: {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 1) {
                    let saved = state.savedQueries.filter { matches($0.name, $0.sql) }
                    if saved.isEmpty {
                        Text(search.isEmpty ? "No saved queries yet. Press \(AppCommand.save.keyLabel) in a query tab to save one." : "No matching saved queries.")
                            .font(.system(size: 12))
                            .foregroundStyle(TawonTheme.mutedForeground)
                            .padding(8)
                    }
                    ForEach(saved) { query in
                        PanelRow(title: query.name, detail: state.connection(for: query.connectionId)?.name ?? oneLine(query.sql)) {
                            state.openSQL(query.sql, title: query.name, connectionId: query.connectionId)
                        }
                        .help(query.sql)
                    }
                    header("Templates")
                    ForEach(Self.templates.filter { matches($0.name, $0.sql) }, id: \.name) { template in
                        PanelRow(title: template.name, detail: oneLine(template.sql)) {
                            state.openSQL(template.sql + "\n", title: template.name, connectionId: nil)
                        }
                        .help(template.sql)
                    }
                }
                .padding(.horizontal, 6)
            }
        }
    }

    private func header(_ text: String) -> some View {
        Text(text)
            .font(.system(size: 11, weight: .medium))
            .foregroundStyle(TawonTheme.mutedForeground)
            .padding(.horizontal, 8)
            .padding(.top, 12)
            .padding(.bottom, 4)
    }

    private func matches(_ name: String, _ sql: String) -> Bool {
        search.isEmpty || name.localizedCaseInsensitiveContains(search) || sql.localizedCaseInsensitiveContains(search)
    }

    private func oneLine(_ sql: String) -> String { sql.split(whereSeparator: \.isWhitespace).joined(separator: " ") }

    private static let templates: [(name: String, sql: String)] = [
        ("Top-N Per Group (Window ROW_NUMBER)", "WITH ranked AS (\n  SELECT *, ROW_NUMBER() OVER (PARTITION BY group_col ORDER BY metric_col DESC) AS rn\n  FROM my_table\n)\nSELECT * FROM ranked WHERE rn <= 3;"),
        ("Find Duplicate Rows", "SELECT col_name, COUNT(*) AS dup_count\nFROM my_table\nGROUP BY col_name\nHAVING COUNT(*) > 1\nORDER BY dup_count DESC;"),
        ("Parameterized Lookup (:id)", "SELECT *\nFROM my_table\nWHERE id = :id\nLIMIT 50;"),
        ("Conditional Pivot / Summary", "SELECT status,\n  COUNT(*) AS total,\n  SUM(CASE WHEN amount > 0 THEN amount ELSE 0 END) AS positive_sum\nFROM orders\nGROUP BY status;"),
        ("PostgreSQL Largest Tables", "SELECT relname AS table_name, pg_size_pretty(pg_total_relation_size(relid)) AS total_size\nFROM pg_catalog.pg_statio_user_tables\nORDER BY pg_total_relation_size(relid) DESC\nLIMIT 25;"),
        ("SQLite Schema Overview", "SELECT type, name, tbl_name, sql\nFROM sqlite_master\nWHERE name NOT LIKE 'sqlite_%'\nORDER BY type, name;"),
    ]
}

// MARK: - SQL files on disk

private struct SQLFilesPanel: View {
    @Bindable var state: AppState
    @LocalState private var search = ""
    @LocalState private var files: [SQLFileEntry] = []
    @LocalState private var loadError: String?

    var body: some View {
        PanelScaffold(title: state.sqlFolderPath.map { ($0 as NSString).lastPathComponent } ?? "SQL Files", state: state, search: $search) {
            ChromeIconButton(icon: "folder.badge.gearshape", help: "Choose folder", glyph: 12) { chooseFolder() }
            ChromeIconButton(icon: "arrow.clockwise", help: "Refresh", glyph: 12) { Task { await load() } }
                .disabled(state.sqlFolderPath == nil)
        } content: {
            let shown = search.isEmpty ? files : files.filter { $0.relativePath.localizedCaseInsensitiveContains(search) }
            if state.sqlFolderPath == nil {
                VStack(spacing: 10) {
                    Text("Open a folder of .sql files.")
                        .font(.system(size: 12))
                        .foregroundStyle(TawonTheme.mutedForeground)
                    Button("Choose Folder…") { chooseFolder() }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let loadError {
                PanelMessage(text: loadError)
            } else if shown.isEmpty {
                PanelMessage(text: search.isEmpty ? "No .sql files in this folder." : "No matching files.")
            } else {
                ScrollView {
                    LazyVStack(spacing: 1) {
                        ForEach(shown) { file in
                            PanelRow(
                                title: (file.relativePath as NSString).lastPathComponent,
                                detail: [(file.relativePath as NSString).deletingLastPathComponent, ByteCountFormatter.string(fromByteCount: file.sizeBytes, countStyle: .file)]
                                    .filter { !$0.isEmpty }.joined(separator: " · ")
                            ) {
                                state.openSQLFile(at: URL(fileURLWithPath: file.path))
                            }
                        }
                    }
                    .padding(.horizontal, 6)
                }
            }
        }
        .task(id: state.sqlFolderPath) { await load() }
    }

    private func chooseFolder() {
        let panel = NSOpenPanel()
        panel.canChooseDirectories = true
        panel.canChooseFiles = false
        if panel.runModal() == .OK, let url = panel.url { state.sqlFolderPath = url.path }
    }

    private func load() async {
        guard let path = state.sqlFolderPath else { return }
        do {
            files = try await state.listSQLFiles(dirPath: path)
            loadError = nil
        } catch {
            loadError = error.localizedDescription
        }
    }
}
