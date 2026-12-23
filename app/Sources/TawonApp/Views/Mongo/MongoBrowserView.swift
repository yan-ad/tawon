import SwiftUI

/// Specialized native macOS 26 Liquid Glass MongoDB Document Browser & CRUD Editor.
public struct MongoBrowserView: View {
    @Bindable public var state: AppState
    @Bindable public var tab: WorkspaceTab

    @LocalState private var database: String
    @LocalState private var collection: String
    @LocalState private var filterJSON: String = "{}"
    @LocalState private var sortJSON: String = ""
    @LocalState private var documents: [MongoDocument] = []
    @LocalState private var selectedDocID: String?
    @LocalState private var editorJSON: String = ""
    @LocalState private var isLoading: Bool = false
    @LocalState private var errorMessage: String?
    @LocalState private var showInsertSheet: Bool = false
    @LocalState private var newDocJSON: String = "{\n  \"name\": \"example\",\n  \"active\": true\n}"
    @LocalState private var aggregateMode: Bool = false
    @LocalState private var pipelineJSON: String = "[\n  { \"$match\": {} },\n  { \"$limit\": 50 }\n]"

    public init(state: AppState, tab: WorkspaceTab) {
        self.state = state
        self.tab = tab
        _database = State(initialValue: tab.database ?? "admin")
        _collection = State(initialValue: tab.table ?? "")
    }

    private var connection: ConnectionConfig? {
        state.connection(for: tab.connectionId)
    }

    private var availableCollections: [TableInfo] {
        guard let cid = tab.connectionId else { return [] }
        return state.tablesByKey["\(cid)|\(database)|"] ?? []
    }

    public var body: some View {
        VStack(spacing: 8) {
            // Top MongoDB Query Bar
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "leaf.fill")
                        .font(.system(size: 11))
                        .foregroundStyle(TawonTheme.runGreen)
                    TextField("Database", text: $database)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .frame(width: 90)
                        .onSubmit { Task { await refreshCollections() } }

                    Text("/").foregroundStyle(.tertiary)

                    if !availableCollections.isEmpty {
                        Menu {
                            ForEach(availableCollections) { coll in
                                Button(coll.name) {
                                    collection = coll.name
                                    tab.table = coll.name
                                    tab.title = "\(coll.name) (Docs)"
                                    Task { await loadDocuments() }
                                }
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Text(collection.isEmpty ? "Collection" : collection)
                                    .font(.system(size: 11.5, weight: .medium, design: .monospaced))
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 8.5, weight: .semibold))
                                    .foregroundStyle(.secondary)
                            }
                            .frame(height: 24)
                            .contentShape(Rectangle())
                        }
                        .menuStyle(.button)
                        .buttonStyle(.plain)
                        .menuIndicator(.hidden)
                        .fixedSize()
                    } else {
                        TextField("Collection", text: $collection)
                            .textFieldStyle(.plain)
                            .font(.system(size: 11.5, design: .monospaced))
                            .frame(width: 110)
                            .onSubmit { Task { await loadDocuments() } }
                    }
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                HStack(spacing: 6) {
                    Text("Filter")
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundStyle(.secondary)
                    TextField("{\"status\": \"active\"}", text: $filterJSON)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .onSubmit { Task { await loadDocuments() } }
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                HStack(spacing: 6) {
                    Text("Sort")
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundStyle(.secondary)
                    TextField("{\"_id\": -1}", text: $sortJSON)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .frame(width: 110)
                        .onSubmit { Task { await loadDocuments() } }
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        Button {
                            aggregateMode.toggle()
                        } label: {
                            Label(aggregateMode ? "Find" : "Aggregate", systemImage: aggregateMode ? "doc.text.magnifyingglass" : "point.3.connected.trianglepath.dotted")
                                .font(.system(size: 11.5, weight: .medium))
                                .padding(.horizontal, 10)
                                .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.tint(aggregateMode ? TawonTheme.explainCyan.opacity(0.25) : Color.clear).interactive(), in: .capsule)

                        Button {
                            Task {
                                if aggregateMode {
                                    await runAggregation()
                                } else {
                                    await loadDocuments()
                                }
                            }
                        } label: {
                            Group {
                                if isLoading {
                                    ProgressView().controlSize(.mini)
                                } else {
                                    Label(aggregateMode ? "Run Pipeline" : "Find", systemImage: "play.fill")
                                        .font(.system(size: 11.5, weight: .semibold))
                                }
                            }
                            .padding(.horizontal, 10)
                            .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.tint(TawonTheme.runGreen.opacity(0.28)).interactive(), in: .capsule)

                        if connection?.readOnly != true {
                            Button {
                                showInsertSheet = true
                            } label: {
                                Label("Insert", systemImage: "plus")
                                    .font(.system(size: 11.5, weight: .medium))
                                    .padding(.horizontal, 10)
                                    .frame(height: 28)
                            }
                            .buttonStyle(.plain)
                            .glassEffect(.regular.interactive(), in: .capsule)
                        }
                    }
                }
            }
            .frame(height: 30)

            if let err = errorMessage {
                HStack {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .glassEffect(.regular.tint(TawonTheme.prodRed.opacity(0.22)), in: RoundedRectangle(cornerRadius: 10))
            }

            if aggregateMode {
                VStack(alignment: .leading, spacing: 4) {
                    HStack {
                        Text("AGGREGATION PIPELINE (JSON ARRAY)")
                            .font(.system(size: 10, weight: .bold))
                            .foregroundStyle(.secondary)
                        Spacer()
                        Button("Group Count Template") {
                            pipelineJSON = "[\n  { \"$group\": { \"_id\": \"$status\", \"count\": { \"$sum\": 1 } } },\n  { \"$sort\": { \"count\": -1 } }\n]"
                        }
                        .buttonStyle(.plain)
                        .font(.caption)
                        .foregroundStyle(TawonTheme.accentBlue)
                    }
                    TextEditor(text: $pipelineJSON)
                        .font(.system(size: 12, design: .monospaced))
                        .frame(height: 84)
                        .padding(4)
                        .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 8))
                        .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75))
                }
            }

            HSplitView {
                // Left: Document IDs & snippets
                List(documents, selection: $selectedDocID) { doc in
                    VStack(alignment: .leading, spacing: 3) {
                        Text(doc.id.isEmpty ? "(no _id)" : doc.id)
                            .font(.system(size: 11.5, weight: .semibold, design: .monospaced))
                            .foregroundStyle(TawonTheme.runGreen)
                            .lineLimit(1)
                        Text(doc.json.replacingOccurrences(of: "\n", with: " "))
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .lineLimit(2)
                    }
                    .padding(.vertical, 3)
                    .tag(doc.id)
                }
                .frame(minWidth: 240, idealWidth: 300)
                .onChange(of: selectedDocID) { _, newID in
                    if let doc = documents.first(where: { $0.id == newID }) {
                        editorJSON = doc.json
                    }
                }

                // Right: Pretty JSON Editor & CRUD Actions
                VStack(alignment: .leading, spacing: 10) {
                    if let id = selectedDocID {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text("_id: \(id)")
                                    .font(.system(size: 13, weight: .semibold, design: .monospaced))
                                Text("\(database).\(collection)")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            if connection?.readOnly != true {
                                Button("Delete", role: .destructive) {
                                    Task { await deleteSelected(id: id) }
                                }
                                .buttonStyle(.glass)
                                .controlSize(.small)

                                Button("Save Document") {
                                    Task { await saveSelected(id: id) }
                                }
                                .buttonStyle(.glassProminent)
                                .controlSize(.small)
                            }
                        }

                        Divider()

                        TextEditor(text: $editorJSON)
                            .font(.system(size: 12.5, design: .monospaced))
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else {
                        Text(collection.isEmpty ? "Enter or choose a MongoDB collection and click Find." : "Select a document to inspect or edit JSON.")
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
                .padding(14)
                .frame(minWidth: 360)
            }
            .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
            )
        }
        .task {
            await refreshCollections()
            if !collection.isEmpty {
                await loadDocuments()
            }
        }
        .sheet(isPresented: $showInsertSheet) {
            VStack(spacing: 12) {
                Text("Insert Document into \(database).\(collection)")
                    .font(.headline)
                TextEditor(text: $newDocJSON)
                    .font(.system(size: 12.5, design: .monospaced))
                    .frame(minHeight: 220)
                    .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(TawonTheme.cardStroke))
                HStack {
                    Spacer()
                    Button("Cancel") { showInsertSheet = false }
                        .buttonStyle(.glass)
                    Button("Insert Document") {
                        Task { await insertDocument() }
                    }
                    .buttonStyle(.glassProminent)
                    .disabled(collection.isEmpty || newDocJSON.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
            .padding(16)
            .frame(width: 480)
        }
    }

    private func refreshCollections() async {
        guard let cid = tab.connectionId else { return }
        await state.loadTables(connectionId: cid, database: database, schema: "")
        if collection.isEmpty, let first = state.tablesByKey["\(cid)|\(database)|"]?.first?.name {
            collection = first
        }
    }

    private func runAggregation() async {
        guard let cid = tab.connectionId, !collection.isEmpty else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            documents = try await state.mongoAggregate(
                connectionId: cid,
                database: database,
                collection: collection,
                pipelineJson: pipelineJSON,
                limit: 100
            )
            errorMessage = nil
            selectedDocID = documents.first?.id
            editorJSON = documents.first?.json ?? ""
            state.statusMessage = "Pipeline returned \(documents.count) document(s)"
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func loadDocuments() async {
        guard let cid = tab.connectionId, !collection.isEmpty else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            documents = try await state.mongoFindDocs(
                connectionId: cid,
                database: database,
                collection: collection,
                filterJson: filterJSON,
                sortJson: sortJSON,
                limit: 100,
                skip: 0
            )
            errorMessage = nil
            if let first = documents.first, selectedDocID == nil {
                selectedDocID = first.id
                editorJSON = first.json
            }
            state.statusMessage = "Loaded \(documents.count) document(s) from \(database).\(collection)"
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func insertDocument() async {
        guard let cid = tab.connectionId else { return }
        do {
            let newID = try await state.mongoInsertDoc(connectionId: cid, database: database, collection: collection, docJson: newDocJSON)
            showInsertSheet = false
            state.statusMessage = "Inserted document _id: \(newID)"
            await loadDocuments()
            selectedDocID = newID
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func saveSelected(id: String) async {
        guard let cid = tab.connectionId else { return }
        do {
            try await state.mongoUpdateDoc(connectionId: cid, database: database, collection: collection, id: id, docJson: editorJSON)
            state.statusMessage = "Updated document \(id)"
            await loadDocuments()
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func deleteSelected(id: String) async {
        guard let cid = tab.connectionId else { return }
        do {
            try await state.mongoDeleteDoc(connectionId: cid, database: database, collection: collection, id: id)
            selectedDocID = nil
            editorJSON = ""
            state.statusMessage = "Deleted document \(id)"
            await loadDocuments()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
