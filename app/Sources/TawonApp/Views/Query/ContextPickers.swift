import SwiftUI

private struct PickerItem: Identifiable {
    let id: String
    let title: String
    var detail = ""
    var icon: String?
    var tint: Color = TawonTheme.mutedForeground
}

/// Searchable dropdown opened by click or shortcut. Arrow keys move, Return picks.
private struct SearchablePicker: View {
    let prompt: String
    let items: [PickerItem]
    let selectedID: String?
    let onPick: (String) -> Void
    @LocalState private var search = ""
    @LocalState private var highlighted: String?
    @FocusState private var searchFocused: Bool

    private var shown: [PickerItem] {
        search.isEmpty ? items : items.filter { $0.title.localizedCaseInsensitiveContains(search) || $0.detail.localizedCaseInsensitiveContains(search) }
    }

    var body: some View {
        VStack(spacing: 0) {
            TextField(prompt, text: $search)
                .textFieldStyle(.plain)
                .font(.system(size: 13))
                .padding(10)
                .focused($searchFocused)
                .onSubmit { if let id = highlighted ?? shown.first?.id { onPick(id) } }
                .onKeyPress(.downArrow) { move(1); return .handled }
                .onKeyPress(.upArrow) { move(-1); return .handled }
            HairlineDivider()
            ScrollViewReader { proxy in
                ScrollView {
                    LazyVStack(spacing: 1) {
                        ForEach(shown) { item in
                            Button { onPick(item.id) } label: {
                                HStack(spacing: 8) {
                                    if let icon = item.icon { Image(systemName: icon).foregroundStyle(item.tint).frame(width: 16) }
                                    Text(item.title).lineLimit(1)
                                    Spacer(minLength: 8)
                                    Text(item.detail).font(.system(size: 11)).foregroundStyle(TawonTheme.mutedForeground).lineLimit(1)
                                    if item.id == selectedID { Image(systemName: "checkmark").font(.system(size: 10, weight: .semibold)) }
                                }
                                .font(.system(size: 12))
                                .padding(.horizontal, 8)
                                .frame(height: 28)
                            }
                            .buttonStyle(ChromeButtonStyle(isActive: item.id == highlighted))
                            .id(item.id)
                        }
                        if shown.isEmpty {
                            Text("No matches").font(.system(size: 12)).foregroundStyle(TawonTheme.mutedForeground).padding(12)
                        }
                    }
                    .padding(4)
                }
                .frame(height: min(CGFloat(max(shown.count, 1)) * 29 + 10, 320))
                .onChange(of: highlighted) { _, id in if let id { proxy.scrollTo(id) } }
            }
        }
        .frame(width: 280)
        .onAppear {
            highlighted = selectedID
            searchFocused = true
        }
        .onChange(of: search) { highlighted = shown.first?.id }
    }

    private func move(_ step: Int) {
        guard !shown.isEmpty else { return }
        let current = shown.firstIndex { $0.id == highlighted } ?? (step > 0 ? -1 : shown.count)
        highlighted = shown[min(max(current + step, 0), shown.count - 1)].id
    }
}

private struct PickerTrigger<Popup: View>: View {
    let tab: WorkspaceTab
    let kind: ContextPicker
    let icon: String
    let tint: Color
    let title: String?
    let placeholder: String
    let help: String
    @ViewBuilder let popup: Popup

    /// Cut by hand: a capped frame would stretch every picker to the cap.
    private var shortTitle: String {
        let text = title ?? placeholder
        return text.count > 28 ? "\(text.prefix(14))…\(text.suffix(12))" : text
    }

    var body: some View {
        Button { tab.openPicker = kind } label: {
            HStack(spacing: 5) {
                Image(systemName: icon).font(.system(size: 11)).foregroundStyle(tint)
                Text(shortTitle)
                    .font(.system(size: 12))
                    .foregroundStyle(title == nil ? TawonTheme.mutedForeground : TawonTheme.foreground)
                    .lineLimit(1)
                    .truncationMode(.middle)
                Image(systemName: "chevron.down").font(.system(size: 8, weight: .semibold)).foregroundStyle(TawonTheme.mutedForeground)
            }
            .padding(.horizontal, 7)
            .frame(height: 24)
            .fixedSize()
        }
        .buttonStyle(ChromeButtonStyle())
        .help(help)
        .popover(isPresented: Binding(
            get: { tab.openPicker == kind },
            set: { if !$0, tab.openPicker == kind { tab.openPicker = nil } }
        ), arrowEdge: .bottom) { popup }
    }
}

struct ConnectionPickerButton: View {
    let state: AppState
    let tab: WorkspaceTab

    var body: some View {
        let connection = state.connection(for: tab.connectionId)
        PickerTrigger(
            tab: tab, kind: .connection,
            icon: connection?.engine.symbolName ?? "cylinder",
            tint: TawonTheme.connectionTint(for: connection) ?? TawonTheme.mutedForeground,
            title: connection?.name, placeholder: "Select connection",
            help: AppCommand.pickConnection.help("Connection")
        ) {
            SearchablePicker(
                prompt: "Search connections…",
                items: state.connections.map {
                    PickerItem(id: $0.id, title: $0.name, detail: $0.folder ?? "", icon: $0.engine.symbolName, tint: TawonTheme.connectionTint(for: $0) ?? .primary)
                },
                selectedID: tab.connectionId
            ) { id in
                tab.openPicker = nil
                if let picked = state.connection(for: id) { state.setConnection(picked, for: tab) }
            }
        }
    }
}

struct DatabasePickerButton: View {
    let state: AppState
    let tab: WorkspaceTab

    var body: some View {
        let databases = tab.connectionId.flatMap { state.databasesByConn[$0] } ?? []
        PickerTrigger(
            tab: tab, kind: .database, icon: "cylinder", tint: TawonTheme.mutedForeground,
            title: tab.database.flatMap { $0.isEmpty ? nil : $0 }, placeholder: "Select database",
            help: AppCommand.pickDatabase.help("Database")
        ) {
            SearchablePicker(prompt: "Search databases…", items: databases.map { PickerItem(id: $0.name, title: $0.name) }, selectedID: tab.database) { name in
                tab.openPicker = nil
                state.setDatabase(name, for: tab)
            }
            .task(id: tab.connectionId) {
                // Opening the picker on an idle connection is a request to see its databases.
                if let connection = state.connection(for: tab.connectionId), !state.connectedIDs.contains(connection.id) {
                    await state.connect(connection)
                }
            }
        }
        .disabled(tab.connectionId == nil)
        .contextMenu {
            Button("Clear Database") { state.setDatabase(nil, for: tab) }.disabled(tab.database?.isEmpty != false)
        }
    }
}

struct SchemaPickerButton: View {
    let state: AppState
    let tab: WorkspaceTab

    var body: some View {
        let schemas = state.schemasByKey["\(tab.connectionId ?? "")|\(tab.database ?? "")"] ?? []
        PickerTrigger(
            tab: tab, kind: .schema, icon: "square.stack.3d.up", tint: TawonTheme.mutedForeground,
            title: tab.schema, placeholder: "Schema",
            help: AppCommand.pickSchema.help("Schema")
        ) {
            SearchablePicker(prompt: "Search schemas…", items: schemas.map { PickerItem(id: $0.name, title: $0.name) }, selectedID: tab.schema) { name in
                tab.openPicker = nil
                state.setDatabase(tab.database, schema: name, for: tab)
            }
            .task {
                if schemas.isEmpty, let connectionId = tab.connectionId, state.connectedIDs.contains(connectionId) {
                    await state.loadSchemas(connectionId: connectionId, database: tab.database ?? "")
                }
            }
        }
        .disabled(tab.connectionId == nil)
    }
}
