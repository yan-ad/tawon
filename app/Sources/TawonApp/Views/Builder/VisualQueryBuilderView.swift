import SwiftUI

/// Native macOS 26 Liquid Glass Visual SQL Query Builder with live dialect-accurate SQL preview,
/// FK-suggested JOINs, aggregates, WHERE filters, ORDER BY, and instant result execution.
public struct VisualQueryBuilderView: View {
    @Bindable public var state: AppState
    @Bindable public var tab: WorkspaceTab

    @LocalState private var baseTable: String
    @LocalState private var tableStructures: [String: TableStructure] = [:]
    @LocalState private var distinct: Bool = false
    @LocalState private var selectedColumns: [VisualQueryColumn] = []
    @LocalState private var joins: [VisualQueryJoin] = []
    @LocalState private var filters: [VisualQueryFilter] = []
    @LocalState private var orders: [VisualQueryOrder] = []
    @LocalState private var limitText: String = "100"

    @LocalState private var generatedSQL: String = ""
    @LocalState private var previewResult: QueryResult?
    @LocalState private var isRunning: Bool = false
    @LocalState private var errorMessage: String?

    public init(state: AppState, tab: WorkspaceTab) {
        self.state = state
        self.tab = tab
        _baseTable = State(initialValue: tab.table ?? "")
    }

    private var connection: ConnectionConfig? {
        state.connection(for: tab.connectionId)
    }

    private var dbName: String {
        tab.database ?? connection?.database ?? "main"
    }

    private var schemaName: String {
        tab.schema ?? ""
    }

    private var availableTables: [TableInfo] {
        guard let cid = tab.connectionId else { return [] }
        return state.tablesByKey["\(cid)|\(dbName)|\(schemaName)"] ?? []
    }

    private var activeTableNames: [String] {
        var names: [String] = []
        if !baseTable.isEmpty { names.append(baseTable) }
        for j in joins where !names.contains(j.rightTable) {
            names.append(j.rightTable)
        }
        return names
    }

    private var allActiveColumns: [(table: String, col: ColumnInfo)] {
        var out: [(String, ColumnInfo)] = []
        for tbl in activeTableNames {
            if let st = tableStructures[tbl] {
                for c in st.columns {
                    out.append((tbl, c))
                }
            }
        }
        return out
    }

    /// Foreign-key join suggestions derived from loaded table structures.
    private var suggestedJoins: [VisualQueryJoin] {
        var out: [VisualQueryJoin] = []
        for tbl in activeTableNames {
            guard let st = tableStructures[tbl] else { continue }
            for fk in st.foreignKeys {
                guard let lc = fk.columns?.first, let rc = fk.referencedColumns?.first else { continue }
                let candidate = VisualQueryJoin(
                    joinType: "LEFT",
                    leftTable: tbl,
                    leftColumn: lc,
                    rightTable: fk.referencedTable,
                    rightColumn: rc
                )
                if !joins.contains(where: { $0.rightTable == candidate.rightTable && $0.leftTable == candidate.leftTable }) {
                    out.append(candidate)
                }
            }
        }
        return out
    }

    public var body: some View {
        VStack(spacing: 8) {
            // Top Liquid Glass Builder Bar
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "square.grid.2x2")
                        .font(.system(size: 11.5))
                        .foregroundStyle(TawonTheme.explainCyan)
                    Text("Base Table:")
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(.secondary)
                    Menu {
                        ForEach(availableTables) { tbl in
                            Button(tbl.name) {
                                selectBaseTable(tbl.name)
                            }
                        }
                    } label: {
                        HStack(spacing: 4) {
                            Text(baseTable.isEmpty ? "Choose Table" : baseTable)
                                .font(.system(size: 11.5, weight: .semibold, design: .monospaced))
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
                }
                .padding(.horizontal, 12)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                Toggle("DISTINCT", isOn: $distinct)
                    .toggleStyle(.checkbox)
                    .font(.system(size: 11, weight: .medium))
                    .onChange(of: distinct) { _, _ in Task { await rebuildSQL() } }

                HStack(spacing: 4) {
                    Text("LIMIT")
                        .font(.system(size: 10.5, weight: .semibold))
                        .foregroundStyle(.secondary)
                    TextField("100", text: $limitText)
                        .textFieldStyle(.plain)
                        .font(.system(size: 11.5, design: .monospaced))
                        .frame(width: 48)
                        .onChange(of: limitText) { _, _ in Task { await rebuildSQL() } }
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                Spacer()

                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        Button {
                            Task { await runPreview() }
                        } label: {
                            Group {
                                if isRunning {
                                    ProgressView().controlSize(.mini)
                                } else {
                                    Label("Run Preview", systemImage: "play.fill")
                                        .font(.system(size: 11.5, weight: .semibold))
                                }
                            }
                            .foregroundStyle(TawonTheme.runGreen)
                            .padding(.horizontal, 11)
                            .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.tint(TawonTheme.runGreen.opacity(0.2)).interactive(), in: .capsule)
                        .disabled(generatedSQL.isEmpty || isRunning)

                        Button {
                            openInSQLConsole()
                        } label: {
                            Label("Open in Console", systemImage: "square.and.pencil")
                                .font(.system(size: 11.5, weight: .medium))
                                .padding(.horizontal, 11)
                                .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.interactive(), in: .capsule)
                        .disabled(generatedSQL.isEmpty)
                    }
                }
            }
            .frame(height: 30)

            if let err = errorMessage {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 6)
                .glassEffect(.regular.tint(TawonTheme.prodRed.opacity(0.2)), in: RoundedRectangle(cornerRadius: 10))
            }

            VSplitView {
                // Upper Visual Designer Area
                HSplitView {
                    // Left: Column Picker & Aggregates
                    VStack(alignment: .leading, spacing: 8) {
                        HStack {
                            Text("COLUMNS & AGGREGATES")
                                .font(.system(size: 10.5, weight: .semibold))
                                .foregroundStyle(.secondary)
                            Spacer()
                            if !selectedColumns.isEmpty {
                                Button("Clear") {
                                    selectedColumns.removeAll()
                                    Task { await rebuildSQL() }
                                }
                                .buttonStyle(.plain)
                                .font(.caption)
                                .foregroundStyle(TawonTheme.accentBlue)
                            }
                        }
                        .padding(.horizontal, 12)
                        .padding(.top, 10)

                        ScrollView {
                            LazyVStack(alignment: .leading, spacing: 6) {
                                ForEach(activeTableNames, id: \.self) { tbl in
                                    Text(tbl)
                                        .font(.system(size: 11, weight: .bold, design: .monospaced))
                                        .foregroundStyle(TawonTheme.explainCyan)
                                        .padding(.top, 4)
                                    if let st = tableStructures[tbl] {
                                        ForEach(st.columns) { col in
                                            let existingIdx = selectedColumns.firstIndex(where: { $0.table == tbl && $0.column == col.name })
                                            HStack(spacing: 6) {
                                                Toggle("", isOn: Binding(
                                                    get: { existingIdx != nil },
                                                    set: { checked in
                                                        if checked {
                                                            selectedColumns.append(VisualQueryColumn(table: tbl, column: col.name))
                                                        } else if let idx = existingIdx {
                                                            selectedColumns.remove(at: idx)
                                                        }
                                                        Task { await rebuildSQL() }
                                                    }
                                                ))
                                                .toggleStyle(.checkbox)
                                                .labelsHidden()

                                                Text(col.name)
                                                    .font(.system(size: 11.5, design: .monospaced))
                                                    .lineLimit(1)
                                                Spacer()
                                                if let idx = existingIdx {
                                                    Picker("", selection: Binding(
                                                        get: { selectedColumns[idx].aggregate ?? "" },
                                                        set: { val in
                                                            selectedColumns[idx].aggregate = val.isEmpty ? nil : val
                                                            Task { await rebuildSQL() }
                                                        }
                                                    )) {
                                                        Text("Raw").tag("")
                                                        Text("COUNT").tag("COUNT")
                                                        Text("SUM").tag("SUM")
                                                        Text("AVG").tag("AVG")
                                                        Text("MIN").tag("MIN")
                                                        Text("MAX").tag("MAX")
                                                    }
                                                    .labelsHidden()
                                                    .frame(width: 72)
                                                    .controlSize(.mini)
                                                } else {
                                                    Text(col.dataType)
                                                        .font(.system(size: 10, design: .monospaced))
                                                        .foregroundStyle(.tertiary)
                                                }
                                            }
                                        }
                                    }
                                }
                            }
                            .padding(.horizontal, 12)
                            .padding(.bottom, 10)
                        }
                    }
                    .frame(minWidth: 250, idealWidth: 290)

                    // Right: JOINs, WHERE Filters, ORDER BY & Live SQL
                    ScrollView {
                        VStack(alignment: .leading, spacing: 14) {
                            // JOINs Section
                            VStack(alignment: .leading, spacing: 6) {
                                HStack {
                                    Text("JOINS")
                                        .font(.system(size: 10.5, weight: .semibold))
                                        .foregroundStyle(.secondary)
                                    Spacer()
                                    if !suggestedJoins.isEmpty {
                                        Menu("Suggested FK Join") {
                                            ForEach(suggestedJoins) { sj in
                                                Button("\(sj.joinType) JOIN \(sj.rightTable) ON \(sj.leftTable).\(sj.leftColumn) = \(sj.rightTable).\(sj.rightColumn)") {
                                                    addJoin(sj)
                                                }
                                            }
                                        }
                                        .controlSize(.small)
                                    }
                                    Menu("+ Add Join") {
                                        ForEach(availableTables.filter { $0.name != baseTable }) { tbl in
                                            Button(tbl.name) {
                                                addManualJoin(rightTable: tbl.name)
                                            }
                                        }
                                    }
                                    .controlSize(.small)
                                }

                                ForEach(Array(joins.enumerated()), id: \.offset) { idx, j in
                                    HStack(spacing: 6) {
                                        Picker("", selection: Binding(
                                            get: { joins[idx].joinType },
                                            set: { joins[idx].joinType = $0; Task { await rebuildSQL() } }
                                        )) {
                                            Text("INNER").tag("INNER")
                                            Text("LEFT").tag("LEFT")
                                            Text("RIGHT").tag("RIGHT")
                                        }
                                        .labelsHidden()
                                        .frame(width: 76)
                                        .controlSize(.small)

                                        Text("\(j.rightTable) ON \(j.leftTable).\(j.leftColumn) = \(j.rightTable).\(j.rightColumn)")
                                            .font(.system(size: 11, design: .monospaced))
                                            .lineLimit(1)
                                        Spacer()
                                        Button {
                                            joins.remove(at: idx)
                                            Task { await rebuildSQL() }
                                        } label: {
                                            Image(systemName: "trash").foregroundStyle(TawonTheme.prodRed)
                                        }
                                        .buttonStyle(.plain)
                                    }
                                    .padding(6)
                                    .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
                                }
                            }

                            Divider()

                            // WHERE Filters Section
                            VStack(alignment: .leading, spacing: 6) {
                                HStack {
                                    Text("WHERE FILTERS")
                                        .font(.system(size: 10.5, weight: .semibold))
                                        .foregroundStyle(.secondary)
                                    Spacer()
                                    Button("+ Add Filter") {
                                        if let first = allActiveColumns.first {
                                            filters.append(VisualQueryFilter(table: first.table, column: first.col.name, operatorName: "=", value: ""))
                                            Task { await rebuildSQL() }
                                        }
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.mini)
                                    .disabled(allActiveColumns.isEmpty)
                                }

                                ForEach(Array(filters.enumerated()), id: \.offset) { idx, _ in
                                    HStack(spacing: 6) {
                                        if idx > 0 {
                                            Picker("", selection: Binding(
                                                get: { filters[idx].connector },
                                                set: { filters[idx].connector = $0; Task { await rebuildSQL() } }
                                            )) {
                                                Text("AND").tag("AND")
                                                Text("OR").tag("OR")
                                            }
                                            .labelsHidden()
                                            .frame(width: 58)
                                            .controlSize(.small)
                                        }

                                        Picker("", selection: Binding(
                                            get: { "\(filters[idx].table).\(filters[idx].column)" },
                                            set: { combined in
                                                let parts = combined.split(separator: ".", maxSplits: 1)
                                                if parts.count == 2 {
                                                    filters[idx].table = String(parts[0])
                                                    filters[idx].column = String(parts[1])
                                                    Task { await rebuildSQL() }
                                                }
                                            }
                                        )) {
                                            ForEach(allActiveColumns, id: \.col.name) { item in
                                                Text("\(item.table).\(item.col.name)").tag("\(item.table).\(item.col.name)")
                                            }
                                        }
                                        .labelsHidden()
                                        .frame(width: 145)
                                        .controlSize(.small)

                                        Picker("", selection: Binding(
                                            get: { filters[idx].operatorName },
                                            set: { filters[idx].operatorName = $0; Task { await rebuildSQL() } }
                                        )) {
                                            ForEach(["=", "!=", ">", ">=", "<", "<=", "LIKE", "IN", "IS NULL", "IS NOT NULL"], id: \.self) { op in
                                                Text(op).tag(op)
                                            }
                                        }
                                        .labelsHidden()
                                        .frame(width: 90)
                                        .controlSize(.small)

                                        if filters[idx].operatorName != "IS NULL" && filters[idx].operatorName != "IS NOT NULL" {
                                            TextField("Value", text: Binding(
                                                get: { filters[idx].value },
                                                set: { filters[idx].value = $0; Task { await rebuildSQL() } }
                                            ))
                                            .textFieldStyle(.roundedBorder)
                                            .controlSize(.small)
                                        }

                                        Button {
                                            filters.remove(at: idx)
                                            Task { await rebuildSQL() }
                                        } label: {
                                            Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                                        }
                                        .buttonStyle(.plain)
                                    }
                                }
                            }

                            Divider()

                            // ORDER BY Section
                            VStack(alignment: .leading, spacing: 6) {
                                HStack {
                                    Text("ORDER BY")
                                        .font(.system(size: 10.5, weight: .semibold))
                                        .foregroundStyle(.secondary)
                                    Spacer()
                                    Button("+ Add Sort") {
                                        if let first = allActiveColumns.first {
                                            orders.append(VisualQueryOrder(table: first.table, column: first.col.name, direction: "ASC"))
                                            Task { await rebuildSQL() }
                                        }
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.mini)
                                    .disabled(allActiveColumns.isEmpty)
                                }

                                ForEach(Array(orders.enumerated()), id: \.offset) { idx, _ in
                                    HStack(spacing: 6) {
                                        Picker("", selection: Binding(
                                            get: { "\(orders[idx].table).\(orders[idx].column)" },
                                            set: { combined in
                                                let parts = combined.split(separator: ".", maxSplits: 1)
                                                if parts.count == 2 {
                                                    orders[idx].table = String(parts[0])
                                                    orders[idx].column = String(parts[1])
                                                    Task { await rebuildSQL() }
                                                }
                                            }
                                        )) {
                                            ForEach(allActiveColumns, id: \.col.name) { item in
                                                Text("\(item.table).\(item.col.name)").tag("\(item.table).\(item.col.name)")
                                            }
                                        }
                                        .labelsHidden()
                                        .frame(width: 170)
                                        .controlSize(.small)

                                        Picker("", selection: Binding(
                                            get: { orders[idx].direction },
                                            set: { orders[idx].direction = $0; Task { await rebuildSQL() } }
                                        )) {
                                            Text("ASC").tag("ASC")
                                            Text("DESC").tag("DESC")
                                        }
                                        .pickerStyle(.segmented)
                                        .frame(width: 100)
                                        .controlSize(.small)

                                        Button {
                                            orders.remove(at: idx)
                                            Task { await rebuildSQL() }
                                        } label: {
                                            Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                                        }
                                        .buttonStyle(.plain)
                                    }
                                }
                            }

                            Divider()

                            // Live Generated SQL Preview
                            VStack(alignment: .leading, spacing: 6) {
                                Text("LIVE GENERATED SQL")
                                    .font(.system(size: 10.5, weight: .semibold))
                                    .foregroundStyle(.secondary)
                                Text(generatedSQL.isEmpty ? "-- Select a base table to build SQL" : generatedSQL)
                                    .font(.system(size: 12, design: .monospaced))
                                    .textSelection(.enabled)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .padding(10)
                                    .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                            }
                        }
                        .padding(12)
                    }
                    .frame(minWidth: 420)
                }
                .frame(minHeight: 260)

                // Lower Preview Grid
                if let res = previewResult {
                    VStack(spacing: 0) {
                        HStack {
                            Text("Preview: \(res.rowCount) row(s) in \(res.durationMs) ms")
                                .font(.system(size: 11, design: .monospaced))
                                .foregroundStyle(.secondary)
                            Spacer()
                        }
                        .padding(.horizontal, 10)
                        .frame(height: 24)
                        .background(.bar)
                        Divider()
                        NativeDataGridView(
                            result: res,
                            stagedEdits: [:],
                            onSelectCell: { _, _ in },
                            onEditCell: { _, _, _, _ in }
                        )
                    }
                    .frame(minHeight: 160)
                }
            }
            .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
            )
        }
        .task {
            guard let cid = tab.connectionId else { return }
            if availableTables.isEmpty {
                await state.loadTables(connectionId: cid, database: dbName, schema: schemaName)
            }
            if baseTable.isEmpty, let first = availableTables.first?.name {
                selectBaseTable(first)
            } else if !baseTable.isEmpty {
                await loadStructure(table: baseTable)
                await rebuildSQL()
            }
        }
    }

    private func selectBaseTable(_ name: String) {
        baseTable = name
        tab.table = name
        tab.title = "\(name) Builder"
        selectedColumns.removeAll()
        joins.removeAll()
        filters.removeAll()
        orders.removeAll()
        Task {
            await loadStructure(table: name)
            await rebuildSQL()
        }
    }

    private func addJoin(_ j: VisualQueryJoin) {
        joins.append(j)
        Task {
            await loadStructure(table: j.rightTable)
            await rebuildSQL()
        }
    }

    private func addManualJoin(rightTable: String) {
        Task {
            await loadStructure(table: rightTable)
            let leftCol = tableStructures[baseTable]?.columns.first?.name ?? "id"
            let rightCol = tableStructures[rightTable]?.columns.first?.name ?? "id"
            joins.append(VisualQueryJoin(joinType: "LEFT", leftTable: baseTable, leftColumn: leftCol, rightTable: rightTable, rightColumn: rightCol))
            await rebuildSQL()
        }
    }

    private func loadStructure(table: String) async {
        guard let cid = tab.connectionId, !table.isEmpty else { return }
        if tableStructures[table] != nil { return }
        if let st = await state.fetchTableStructure(connectionId: cid, database: dbName, schema: schemaName, table: table) {
            tableStructures[table] = st
        }
    }

    private func rebuildSQL() async {
        guard let cid = tab.connectionId, !baseTable.isEmpty else {
            generatedSQL = ""
            return
        }
        // Auto-infer GROUP BY when mixing raw columns with aggregates
        let hasAgg = selectedColumns.contains { $0.aggregate != nil && !($0.aggregate?.isEmpty ?? true) }
        var groupBy: [String] = []
        if hasAgg {
            for col in selectedColumns where col.aggregate == nil || col.aggregate?.isEmpty == true {
                groupBy.append("\(col.table).\(col.column)")
            }
        }
        let spec = VisualQuerySpec(
            connectionId: cid,
            database: dbName,
            schema: schemaName.isEmpty ? nil : schemaName,
            baseTable: baseTable,
            distinct: distinct,
            columns: selectedColumns,
            joins: joins,
            filters: filters,
            groupBy: groupBy,
            orders: orders,
            limit: Int(limitText) ?? 100
        )
        do {
            generatedSQL = try await state.buildVisualSQL(spec)
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runPreview() async {
        guard !generatedSQL.isEmpty else { return }
        isRunning = true
        errorMessage = nil
        defer { isRunning = false }
        let tempTab = WorkspaceTab(
            kind: .queryConsole,
            title: "Preview",
            connectionId: tab.connectionId,
            database: dbName,
            schema: tab.schema,
            sqlText: generatedSQL
        )
        await state.executeActiveStatement(in: tempTab, sqlOverride: generatedSQL, skipParamCheck: true)
        previewResult = tempTab.result
        errorMessage = tempTab.errorMessage
    }

    private func openInSQLConsole() {
        let console = state.openNewQueryTab(connection: connection, database: dbName)
        console.schema = tab.schema
        console.title = "\(baseTable) Query"
        console.sqlText = generatedSQL + "\n"
    }
}
