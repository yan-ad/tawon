import AppKit
import SwiftUI

/// Results of a query tab, or the contents of a table tab: toolbar, grid, and footer.
struct ResultAreaView: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab
    @LocalState private var showAddRow = false
    @LocalState private var showDiff = false

    private var isTable: Bool { tab.kind == .tableData }
    private var showsGrid: Bool { isTable || tab.resultView == .grid }

    var body: some View {
        VStack(spacing: 0) {
            if tab.scriptResults.count > 1 { resultTabs }
            topBar
            if let error = tab.errorMessage { errorBanner(error) }
            content
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .overlay(alignment: .bottom) {
                    if tab.totalStagedChanges > 0, showsGrid { pendingChanges.transition(.move(edge: .bottom).combined(with: .opacity)) }
                }
                .animation(.snappy(duration: 0.22), value: tab.totalStagedChanges > 0)
            if let result = tab.result, showsGrid { footer(result) }
        }
        .sheet(isPresented: $tab.showSQLPreviewSheet) { sqlPreview }
        .sheet(isPresented: $showAddRow) {
            if let result = tab.result {
                InsertRowSheet(columns: result.columns) { tab.stagedInserts.append($0) }
            }
        }
        .sheet(isPresented: $showDiff) {
            if let baseline = tab.pinnedBaselineResult, let current = tab.result {
                ResultDiffSheet(baseline: baseline, current: current)
            }
        }
        .task(id: "\(tab.id)|\(tab.autoRefreshSeconds)") {
            guard tab.autoRefreshSeconds > 0 else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(tab.autoRefreshSeconds))
                guard !Task.isCancelled else { return }
                if !tab.isRunning, tab.totalStagedChanges == 0 { await state.reloadTableData(for: tab) }
            }
        }
    }

    // MARK: - Bars

    private var resultTabs: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 0) {
                ForEach(tab.scriptResults) { statement in
                    let selected = tab.selectedScriptIndex == statement.index
                    Button {
                        tab.selectedScriptIndex = statement.index
                        tab.result = statement.result
                        tab.errorMessage = statement.error
                        tab.clearStagedEdits()
                        tab.selectedCell = nil
                        tab.resultView = .grid
                    } label: {
                        HStack(spacing: 5) {
                            if statement.error != nil {
                                Image(systemName: "xmark.octagon.fill").font(.system(size: 9)).foregroundStyle(TawonTheme.prodRed)
                            }
                            Text("Result \(statement.index + 1)")
                        }
                        .font(.system(size: 12))
                        .foregroundStyle(selected ? TawonTheme.foreground : TawonTheme.mutedForeground)
                        .padding(.horizontal, 12)
                        .frame(height: 28)
                        .overlay(alignment: .bottom) { if selected { Rectangle().fill(Color.accentColor).frame(height: 2) } }
                    }
                    .buttonStyle(ChromeButtonStyle())
                    .help(statement.sql)
                }
            }
        }
        .frame(height: 28)
        .overlay(alignment: .bottom) { HairlineDivider() }
    }

    private var topBar: some View {
        HStack(spacing: 0) {
            if isTable { filterFields } else { viewSwitcher }
            Spacer(minLength: 4)
            HStack(spacing: 1) {
                if showsGrid, let result = tab.result, !result.columns.isEmpty { gridToolbar(result) }
                if !isTable {
                    ChromeIconButton(icon: "chevron.down", help: "Hide results", glyph: 11, tint: TawonTheme.mutedForeground) {
                        tab.showResultsPane = false
                    }
                }
            }
            .padding(.trailing, 6)
        }
        .frame(height: 36)
        .overlay(alignment: .bottom) { HairlineDivider() }
    }

    private var viewSwitcher: some View {
        Picker("Result view", selection: $tab.resultView) {
            Text("Data").tag(ResultViewMode.grid)
            Text("Summary").tag(ResultViewMode.summary)
            if let result = tab.result, !ResultChartView.numericColumnIndices(in: result).isEmpty {
                Text("Chart").tag(ResultViewMode.chart)
            }
            Text("Messages").tag(ResultViewMode.messages)
            if tab.explainResult != nil { Text("Plan").tag(ResultViewMode.explain) }
        }
        .pickerStyle(.segmented)
        .labelsHidden()
        .controlSize(.small)
        .fixedSize()
        .padding(.leading, 8)
    }

    private var filterFields: some View {
        HStack(spacing: 0) {
            filterField("line.3.horizontal.decrease", "WHERE", "Filter condition", $tab.whereClause)
            HairlineDivider(vertical: true)
            filterField("arrow.up.arrow.down", "ORDER BY", "id DESC", $tab.orderBy)
                .frame(maxWidth: 260)
            HairlineDivider(vertical: true)
        }
    }

    private func filterField(_ icon: String, _ label: String, _ prompt: String, _ text: Binding<String>) -> some View {
        HStack(spacing: 6) {
            Image(systemName: icon).font(.system(size: 11)).foregroundStyle(TawonTheme.mutedForeground)
            Text(label).font(.system(size: 11, weight: .medium)).foregroundStyle(TawonTheme.mutedForeground).fixedSize()
            TextField(prompt, text: text)
                .textFieldStyle(.plain)
                .font(.system(size: 12, design: .monospaced))
                .onSubmit { load(page: 0) }
            if !text.wrappedValue.isEmpty {
                ChromeIconButton(icon: "xmark", help: "Clear \(label)", size: 18, glyph: 9, tint: TawonTheme.mutedForeground) {
                    text.wrappedValue = ""
                    load(page: 0)
                }
            }
        }
        .padding(.horizontal, 10)
    }

    @ViewBuilder
    private func gridToolbar(_ result: QueryResult) -> some View {
        if isTable {
            ChromeIconButton(icon: "arrow.clockwise", help: AppCommand.refresh.help("Refresh"), glyph: 12, isActive: tab.autoRefreshSeconds > 0) { state.refreshActiveData() }
                .disabled(tab.isRunning)
        }
        if result.editable {
            ChromeIconButton(icon: "plus", help: "Add row", glyph: 12) { showAddRow = true }
            ChromeIconButton(icon: "minus", help: "Delete row (⌫)", glyph: 12) {
                if let row = tab.selectedCell?.row { toggleDelete(row) }
            }
            .disabled(tab.selectedCell == nil)
        }
        ColumnPickerButton(columns: result.columns, hidden: $tab.hiddenColumns)
        ChromeIconButton(icon: "info.circle", help: "Cell details", glyph: 12, isActive: tab.showCellInspector) { tab.showCellInspector.toggle() }
        Menu {
            Menu("Copy as", systemImage: "doc.on.doc") {
                Button("CSV") { copy(result, .csv) }
                Button("JSON") { copy(result, .json) }
                Button("SQL INSERT") { copy(result, .sql) }
                Button("Markdown") { copy(result, .markdown) }
                Divider()
                Button("Executed SQL") { copyExecutedSQL(result) }
            }
            Menu("Export", systemImage: "square.and.arrow.up") {
                Section("Up to 50,000 rows") {
                    Button("CSV…") { export(result, "csv", "csv") }
                    Button("Excel…") { export(result, "xlsx", "xlsx") }
                    Button("JSON…") { export(result, "json", "json") }
                    Button("NDJSON…") { export(result, "ndjson", "jsonl") }
                    Button("SQL INSERT…") { export(result, "sql", "sql") }
                    Button("Markdown…") { export(result, "markdown", "md") }
                }
            }
            Divider()
            Toggle("Transpose", isOn: $tab.showTransposed)
            if isTable {
                Picker("Auto Refresh", selection: $tab.autoRefreshSeconds) {
                    Text("Off").tag(0)
                    ForEach([5, 10, 30, 60], id: \.self) { Text("Every \($0) Seconds").tag($0) }
                }
                Button(AppCommand.editTableStructure.help("Edit Structure"), systemImage: "pencil.and.ruler") { state.perform(.editTableStructure) }
            } else {
                Divider()
                Button(tab.pinnedBaselineResult == nil ? "Pin as Baseline" : "Replace Baseline") {
                    tab.pinnedBaselineResult = result
                    state.statusMessage = "Pinned \(result.rowCount) rows as baseline"
                }
                Button("Compare with Baseline…") { showDiff = true }.disabled(tab.pinnedBaselineResult == nil)
            }
        } label: {
            ChromeGlyph(icon: "ellipsis", glyph: 12)
        }
        .chromeMenu()
        .help("Copy, export, and view options")
    }

    /// Floats over the grid only while there is something to save, so the toolbar never shifts under the pointer.
    private var pendingChanges: some View {
        let changes = tab.totalStagedChanges
        return HStack(spacing: 10) {
            Text(changes == 1 ? "1 change" : "\(changes) changes")
                .font(.system(size: 12, weight: .medium))
                .monospacedDigit()
                .padding(.leading, 6)
            Button("Discard") { tab.clearStagedEdits() }
                .buttonStyle(.glass)
            Button("Review SQL") { Task { await state.previewStagedMutations(for: tab) } }
                .buttonStyle(.glass)
                .help(AppCommand.save.help("Review SQL"))
            Button("Save") { Task { await state.commitStagedMutations(for: tab) } }
                .buttonStyle(.glassProminent)
        }
        .disabled(tab.isRunning)
        .padding(8)
        .glassEffect(.regular, in: .capsule)
        .padding(.bottom, 14)
    }

    private func errorBanner(_ message: String) -> some View {
        HStack(alignment: .top, spacing: 8) {
            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
            ScrollView {
                Text(message)
                    .font(.system(size: 12, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .frame(maxHeight: 90)
            .fixedSize(horizontal: false, vertical: true)
            ChromeIconButton(icon: "xmark", help: "Dismiss", size: 18, glyph: 9) { tab.errorMessage = nil }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(TawonTheme.prodRed.opacity(0.1))
        .overlay(alignment: .bottom) { HairlineDivider() }
    }

    // MARK: - Content

    @ViewBuilder
    private var content: some View {
        if tab.isRunning, tab.result == nil {
            ProgressView().controlSize(.small)
        } else if tab.resultView == .explain, !isTable, let plan = tab.explainResult {
            ExplainPlanView(plan: plan)
        } else if tab.resultView == .messages, !isTable {
            messages
        } else if let result = tab.result {
            Group {
                if tab.resultView == .summary, !isTable {
                    summary(result)
                } else if result.columns.isEmpty {
                    Text("\(result.affectedRows) row(s) affected in \(result.durationMs) ms")
                        .font(.system(size: 12))
                        .foregroundStyle(TawonTheme.mutedForeground)
                } else if tab.resultView == .chart, !isTable {
                    ResultChartView(result: result, title: tab.title)
                } else {
                    gridWithInspector(result)
                }
            }
            .opacity(tab.isRunning ? 0.5 : 1)
            .allowsHitTesting(!tab.isRunning)
        } else {
            Text(isTable ? "Press \(AppCommand.refresh.keyLabel) to load this table" : "Press \(AppCommand.execute.keyLabel) to run the statement at the caret")
                .font(.system(size: 12))
                .foregroundStyle(TawonTheme.mutedForeground)
        }
    }

    private func gridWithInspector(_ result: QueryResult) -> some View {
        HStack(spacing: 0) {
            Group {
                if tab.showTransposed {
                    NativeDataGridView(result: result.transposed(around: tab.selectedCell?.row ?? 0), stagedEdits: [:], onSelectCell: { _, _ in }, onEditCell: { _, _, _, _ in })
                } else {
                    NativeDataGridView(
                        result: result,
                        stagedEdits: tab.stagedEdits,
                        stagedDeletes: tab.stagedDeletes,
                        stagedInserts: tab.stagedInserts,
                        relations: tab.tableRelations,
                        hiddenColumns: tab.hiddenColumns,
                        rowNumberOffset: isTable ? tab.pageOffset : 0,
                        nullDisplayLabel: state.workspaceSettings.nullDisplayLabel,
                        onSelectCell: { row, column in tab.selectedCell = (row, column) },
                        onEditCell: { row, column, name, value in tab.stageEdit(row: row, col: column, columnName: name, newValue: value) },
                        onToggleDeleteRow: toggleDelete,
                        onRemoveInsert: { index in if tab.stagedInserts.indices.contains(index) { tab.stagedInserts.remove(at: index) } },
                        onFocus: { state.focusArea = .grid },
                        onQuickFilter: { expression in
                            guard isTable else { return }
                            tab.whereClause = expression
                            load(page: 0)
                        },
                        onJumpRelation: { link, literal in Task { await state.jumpToRelatedRows(from: tab, link: link, valueLiteral: literal) } }
                    )
                }
            }
            .id(tab.id)
            if tab.showCellInspector {
                PaneResizeHandle(width: $state.inspectorWidth, range: 200...520, growsRightward: false)
                Group {
                    if let cell = tab.selectedCell, result.rows.indices.contains(cell.row), result.columns.indices.contains(cell.col), cell.col < result.rows[cell.row].count {
                        CellInspectorView(
                            column: result.columns[cell.col],
                            cell: result.rows[cell.row][cell.col],
                            columnCells: result.rows.compactMap { cell.col < $0.count ? $0[cell.col] : nil },
                            onClose: { tab.showCellInspector = false }
                        )
                    } else {
                        Text("Select a cell").font(.system(size: 12)).foregroundStyle(TawonTheme.mutedForeground)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
                .frame(width: state.inspectorWidth)
            }
        }
    }

    private func summary(_ result: QueryResult) -> some View {
        ScrollView {
            Grid(alignment: .topLeading, horizontalSpacing: 20, verticalSpacing: 8) {
                summaryRow("Rows", "\(result.rowCount)\(result.hasMore ? " (truncated)" : "")")
                summaryRow("Affected rows", "\(result.affectedRows)")
                summaryRow("Columns", "\(result.columns.count)")
                summaryRow("Duration", "\(result.durationMs) ms")
                summaryRow("Connection", state.connection(for: tab.connectionId)?.name ?? "")
                summaryRow("Database", tab.database ?? "")
                summaryRow("SQL", result.executedSql, isCode: true)
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func summaryRow(_ label: String, _ value: String, isCode: Bool = false) -> some View {
        GridRow {
            Text(label).foregroundStyle(TawonTheme.mutedForeground)
            Text(value).textSelection(.enabled).font(isCode ? .system(size: 12, design: .monospaced) : .system(size: 12))
        }
        .font(.system(size: 12))
    }

    private var messages: some View {
        ScrollView {
            VStack(alignment: .leading, spacing: 6) {
                if let error = tab.errorMessage { message(error, tint: TawonTheme.prodRed) }
                ForEach(tab.result?.warnings ?? [], id: \.self) { message($0, tint: TawonTheme.warningAmber) }
                ForEach(tab.scriptResults) { statement in
                    message(
                        statement.error.map { "#\(statement.index + 1) failed: \($0)" } ?? "#\(statement.index + 1) finished in \(statement.durationMs) ms",
                        tint: statement.error == nil ? TawonTheme.foreground : TawonTheme.prodRed
                    )
                }
                if tab.scriptResults.isEmpty, let result = tab.result {
                    message("Finished in \(result.durationMs) ms. \(result.rowCount) rows returned, \(result.affectedRows) affected.", tint: TawonTheme.foreground)
                }
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    private func message(_ text: String, tint: Color) -> some View {
        Text(text).font(.system(size: 12, design: .monospaced)).foregroundStyle(tint).textSelection(.enabled)
    }

    // MARK: - Footer

    private func footer(_ result: QueryResult) -> some View {
        HStack(spacing: 10) {
            HStack(spacing: 6) {
                Text("\(result.rowCount) rows")
                if isTable, tab.whereClause.isEmpty, state.connection(for: tab.connectionId)?.engine.usesSQL != false {
                    if let total = tab.totalRows {
                        Text("of \(total)")
                    } else if tab.isCountingRows {
                        Text("Counting…")
                    } else if result.hasMore || result.rowCount >= tab.pageLimit {
                        Button("Count all") { Task { await state.countRows(for: tab) } }
                            .buttonStyle(.plain)
                            .underline()
                            .help("Count every row in the table")
                    }
                }
                if !isTable, result.hasMore { Text("(truncated)").foregroundStyle(TawonTheme.amber) }
            }
            Text("\(result.columns.count) columns")
            Text("\(result.durationMs) ms")
            Spacer(minLength: 8)
            // Same-named tables exist on several servers, so the footer always says which one this is.
            if isTable {
                Text([state.connection(for: tab.connectionId)?.name, tab.database, tab.schema].compactMap { $0 }.filter { !$0.isEmpty }.joined(separator: " › "))
                    .lineLimit(1)
                    .truncationMode(.middle)
            }
            if isTable { pagination(result) }
        }
        .font(.system(size: 12))
        .monospacedDigit()
        .foregroundStyle(TawonTheme.mutedForeground)
        .padding(.horizontal, 12)
        .frame(height: 28)
        .overlay(alignment: .top) { HairlineDivider() }
    }

    private func pagination(_ result: QueryResult) -> some View {
        let page = tab.pageOffset / max(tab.pageLimit, 1)
        let lastPage = tab.whereClause.isEmpty ? tab.totalRows.map { max(0, Int(($0 - 1) / Int64(tab.pageLimit))) } : nil
        let hasNext = lastPage.map { page < $0 } ?? (result.hasMore || result.rowCount >= tab.pageLimit)
        return HStack(spacing: 1) {
            if let lastPage { Text("\(lastPage + 1) pages").padding(.trailing, 6) }
            Menu {
                Picker("Rows per page", selection: Binding(get: { tab.pageLimit }, set: { tab.pageLimit = $0; load(page: 0) })) {
                    ForEach([50, 100, 200, 500, 1000], id: \.self) { Text("\($0)").tag($0) }
                }
                .pickerStyle(.inline)
            } label: {
                HStack(spacing: 4) {
                    Text("\(tab.pageLimit)")
                    Image(systemName: "chevron.down").font(.system(size: 8, weight: .semibold))
                }
                .padding(.horizontal, 6)
                .frame(height: 22)
            }
            .chromeMenu()
            .help("Rows per page")
            pageButton("chevron.left.2", "First page", page > 0) { load(page: 0) }
            pageButton("chevron.left", "Previous page", page > 0) { load(page: page - 1) }
            PageField(page: page + 1) { load(page: min(max($0 - 1, 0), lastPage ?? .max / 10_000)) }
            pageButton("chevron.right", "Next page", hasNext) { load(page: page + 1) }
            pageButton("chevron.right.2", lastPage == nil ? "Last page (count rows first)" : "Last page", lastPage.map { page < $0 } ?? false) { load(page: lastPage ?? page) }
        }
    }

    private func pageButton(_ icon: String, _ help: String, _ enabled: Bool, action: @escaping () -> Void) -> some View {
        ChromeIconButton(icon: icon, help: help, size: 22, glyph: 10, tint: TawonTheme.mutedForeground, action: action)
            .disabled(!enabled || tab.isRunning)
    }

    // MARK: - Actions

    private func load(page: Int) {
        guard tab.totalStagedChanges == 0 else {
            state.statusMessage = "Save or discard the pending changes first"
            return
        }
        tab.pageOffset = page * tab.pageLimit
        Task { await state.reloadTableData(for: tab) }
    }

    private func copyExecutedSQL(_ result: QueryResult) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(result.executedSql, forType: .string)
        state.statusMessage = "Copied SQL"
    }

    private func toggleDelete(_ row: Int) {
        guard tab.result?.editable == true else { return }
        if tab.stagedDeletes.remove(row) == nil { tab.stagedDeletes.insert(row) }
    }

    private func copy(_ result: QueryResult, _ format: ResultTextFormat) {
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(result.text(as: format, table: tab.table), forType: .string)
        state.statusMessage = "Copied \(result.rowCount) rows"
    }

    private func export(_ result: QueryResult, _ format: String, _ fileExtension: String) {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(tab.title).\(fileExtension)"
        guard panel.runModal() == .OK, let url = panel.url, let connectionId = tab.connectionId else { return }
        Task {
            do {
                _ = try await state.exportQuery(ExportQueryRequest(
                    connectionId: connectionId,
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
    }

    private var sqlPreview: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("Review Changes").font(.headline)
            ScrollView {
                Text(tab.previewStatements.joined(separator: "\n"))
                    .font(.system(size: 12, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
            }
            .background(TawonTheme.muted.opacity(0.4), in: RoundedRectangle(cornerRadius: 6))
            .frame(height: 260)
            HStack {
                Spacer()
                Button("Cancel") { tab.showSQLPreviewSheet = false }.keyboardShortcut(.cancelAction)
                Button("Run \(tab.previewStatements.count) Statement(s)") { Task { await state.commitStagedMutations(for: tab) } }
                    .keyboardShortcut(.defaultAction)
            }
        }
        .padding(16)
        .frame(width: 600)
    }
}

private struct PageField: View {
    let page: Int
    let onSubmit: (Int) -> Void
    @LocalState private var text = ""

    var body: some View {
        TextField("", text: $text)
            .textFieldStyle(.plain)
            .multilineTextAlignment(.center)
            .foregroundStyle(TawonTheme.foreground)
            .frame(width: 40, height: 20)
            .background(TawonTheme.background, in: RoundedRectangle(cornerRadius: 4))
            .overlay(RoundedRectangle(cornerRadius: 4).strokeBorder(TawonTheme.border))
            .accessibilityLabel("Page")
            .onChange(of: page, initial: true) { text = "\(page)" }
            .onSubmit {
                if let number = Int(text), number > 0, number != page { onSubmit(number) } else { text = "\(page)" }
            }
    }
}

private struct InsertRowSheet: View {
    let columns: [ColumnMeta]
    let onStage: ([String: String]) -> Void
    @Environment(\.dismiss) private var dismiss
    @LocalState private var values: [String: String] = [:]

    var body: some View {
        VStack(spacing: 0) {
            Form {
                Section("Add Row") {
                    ForEach(columns, id: \.name) { column in
                        TextField(
                            "\(column.name) (\(column.dataType))",
                            text: Binding(get: { values[column.name] ?? "" }, set: { values[column.name] = $0 }),
                            prompt: Text(column.primaryKey == true ? "Auto" : (column.nullable ? "NULL" : "Required"))
                        )
                    }
                }
            }
            .formStyle(.grouped)
            .frame(height: 360)
            HairlineDivider()
            HStack {
                Spacer()
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Add Row") {
                    onStage(values)
                    dismiss()
                }
                .keyboardShortcut(.defaultAction)
                .disabled(values.values.allSatisfy { $0.trimmingCharacters(in: .whitespaces).isEmpty })
            }
            .padding(12)
        }
        .frame(width: 480)
    }
}

// MARK: - Result text and transpose

enum ResultTextFormat { case csv, json, sql, markdown }

extension QueryResult {
    func text(as format: ResultTextFormat, table: String?) -> String {
        switch format {
        case .csv:
            func escape(_ s: String) -> String {
                s.contains(where: { ",\"\n\r".contains($0) }) ? "\"" + s.replacingOccurrences(of: "\"", with: "\"\"") + "\"" : s
            }
            let lines = rows.map { $0.map { $0.kind == .null ? "" : escape($0.display) }.joined(separator: ",") }
            return ([columns.map { escape($0.name) }.joined(separator: ",")] + lines).joined(separator: "\n")
        case .json:
            let objects = rows.map { row in
                Dictionary(zip(columns, row).map { ($0.name, $1.kind == .null ? NSNull() : $1.display as Any) }, uniquingKeysWith: { $1 })
            }
            let data = try? JSONSerialization.data(withJSONObject: objects, options: [.prettyPrinted, .sortedKeys])
            return data.flatMap { String(data: $0, encoding: .utf8) } ?? "[]"
        case .sql:
            let names = columns.map(\.name).joined(separator: ", ")
            let target = editTarget?.table ?? table ?? "table_name"
            return rows.map { row in
                let values = row.map { cell in
                    switch cell.kind {
                    case .null: "NULL"
                    case .int, .float, .bool: cell.display
                    default: "'" + cell.display.replacingOccurrences(of: "'", with: "''") + "'"
                    }
                }
                return "INSERT INTO \(target) (\(names)) VALUES (\(values.joined(separator: ", ")));"
            }.joined(separator: "\n")
        case .markdown:
            func line(_ cells: [String]) -> String {
                "| " + cells.map { $0.replacingOccurrences(of: "|", with: "\\|").replacingOccurrences(of: "\n", with: " ") }.joined(separator: " | ") + " |"
            }
            return ([line(columns.map(\.name)), line(columns.map { _ in "---" })] + rows.map { line($0.map(\.display)) }).joined(separator: "\n")
        }
    }

    /// Columns become rows. Shows up to 50 records starting at `row`.
    func transposed(around row: Int) -> QueryResult {
        let start = rows.indices.contains(row) ? row : 0
        let records = Array(rows.enumerated().dropFirst(start).prefix(50))
        func meta(_ name: String) -> ColumnMeta {
            ColumnMeta(name: name, dataType: "", nullable: true, primaryKey: nil, table: nil, schema: nil)
        }
        let flipped = columns.enumerated().map { index, column in
            [CellValue(kind: .string, display: column.name)] + records.map { index < $0.element.count ? $0.element[index] : CellValue(kind: .null, display: "") }
        }
        return QueryResult(
            columns: [meta("Column")] + records.map { meta("Row \($0.offset + 1)") },
            rows: flipped, rowCount: flipped.count, affectedRows: 0, hasMore: false, durationMs: durationMs,
            executedSql: executedSql, statementRisk: statementRisk, editable: false, editTarget: nil, warnings: nil
        )
    }
}
