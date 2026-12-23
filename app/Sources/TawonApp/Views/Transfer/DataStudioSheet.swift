import AppKit
import SwiftUI

/// Unified Data Studio sheet covering CSV Import, Cross-DB Data Transfer, Row-Level Data Compare, and SQL File Runner.
public struct DataStudioSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    enum StudioMode: String, CaseIterable, Identifiable {
        case csvImport = "CSV / Excel Import"
        case dataTransfer = "Data Transfer"
        case dataCompare = "Data Compare"
        case sqlFile = "Run .sql File"
        case dbDump = "DB Dump"
        case mockData = "Mock Data"
        var id: String { rawValue }
    }

    @LocalState private var mode: StudioMode = .csvImport
    @LocalState private var srcConnID: String
    @LocalState private var srcDB: String
    @LocalState private var srcTable: String = ""
    @LocalState private var dstConnID: String
    @LocalState private var dstDB: String
    @LocalState private var dstTable: String = ""

    @LocalState private var csvPath: String = ""
    @LocalState private var csvHasHeader: Bool = true
    @LocalState private var csvCreateTable: Bool = true
    @LocalState private var xferCreateIfNeeded: Bool = true
    @LocalState private var xferTruncateTarget: Bool = false
    @LocalState private var sqlFilePath: String = ""
    @LocalState private var dumpOutputPath: String = ""
    @LocalState private var dumpIncludeDDL: Bool = true
    @LocalState private var dumpIncludeData: Bool = true
    @LocalState private var dumpGzip: Bool = false
    @LocalState private var mockRowCount: String = "25"
    @LocalState private var mockSeed: String = ""
    @LocalState private var mockPreviewSQL: [String] = []

    @LocalState private var isBusy: Bool = false
    @LocalState private var outputMessage: String?
    @LocalState private var errorMessage: String?
    @LocalState private var compareResult: DataCompareResult?

    public init(state: AppState) {
        self.state = state
        let first = state.connections.first
        let second = state.connections.dropFirst().first ?? first
        _srcConnID = State(initialValue: first?.id ?? "")
        _srcDB = State(initialValue: first?.database ?? "main")
        _dstConnID = State(initialValue: second?.id ?? "")
        _dstDB = State(initialValue: second?.database ?? "main")
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text("Data Studio")
                    .font(.headline)
                Spacer()
                Picker("", selection: $mode) {
                    ForEach(StudioMode.allCases) { m in
                        Text(m.rawValue).tag(m)
                    }
                }
                .pickerStyle(.segmented)
                .frame(width: 560)
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            Group {
                switch mode {
                case .csvImport: csvImportBody
                case .dataTransfer: dataTransferBody
                case .dataCompare: dataCompareBody
                case .sqlFile: sqlFileBody
                case .dbDump: dbDumpBody
                case .mockData: mockDataBody
                }
            }
            .frame(minHeight: 360)

            if let msg = outputMessage {
                HStack {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(TawonTheme.runGreen)
                    Text(msg).font(.caption)
                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(TawonTheme.runGreen.opacity(0.12))
            }
            if let err = errorMessage {
                HStack {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(TawonTheme.prodRed.opacity(0.12))
            }
        }
        .frame(width: 820)
    }

    private var csvImportBody: some View {
        Form {
            Section("CSV or Excel (.xlsx) Source") {
                HStack {
                    TextField("File Path", text: $csvPath, prompt: Text("/path/to/data.csv or .xlsx"))
                    Button("Browse…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            csvPath = url.path
                            if dstTable.isEmpty {
                                dstTable = url.deletingPathExtension().lastPathComponent
                            }
                        }
                    }
                }
                Toggle("First row contains column headers", isOn: $csvHasHeader)
            }
            Section("Target Table") {
                Picker("Connection", selection: $dstConnID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                TextField("Database", text: $dstDB)
                TextField("Table Name", text: $dstTable, prompt: Text("e.g. imported_users"))
                Toggle("Create table automatically if it doesn't exist", isOn: $csvCreateTable)
            }
            Section {
                HStack {
                    Spacer()
                    Button {
                        Task { await runCSVImport() }
                    } label: {
                        if isBusy { ProgressView().controlSize(.small) } else { Label("Import CSV / Excel", systemImage: "tray.and.arrow.down.fill") }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isBusy || csvPath.isEmpty || dstConnID.isEmpty || dstTable.isEmpty)
                }
            }
        }
        .formStyle(.grouped)
    }

    private var dataTransferBody: some View {
        Form {
            Section("Source Table") {
                Picker("Source Connection", selection: $srcConnID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                TextField("Source Database", text: $srcDB)
                TextField("Source Table", text: $srcTable, prompt: Text("e.g. customers"))
            }
            Section("Target Table") {
                Picker("Target Connection", selection: $dstConnID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                TextField("Target Database", text: $dstDB)
                TextField("Target Table (blank = same name)", text: $dstTable)
                Toggle("Create target table from source schema if missing", isOn: $xferCreateIfNeeded)
                Toggle("Clear existing rows in target table before transfer", isOn: $xferTruncateTarget)
            }
            Section {
                HStack {
                    Spacer()
                    Button {
                        Task { await runTransfer() }
                    } label: {
                        if isBusy { ProgressView().controlSize(.small) } else { Label("Start Data Transfer", systemImage: "arrow.right.circle.fill") }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isBusy || srcConnID.isEmpty || dstConnID.isEmpty || srcTable.isEmpty)
                }
            }
        }
        .formStyle(.grouped)
    }

    private var dataCompareBody: some View {
        VStack(spacing: 0) {
            HStack(spacing: 12) {
                VStack(alignment: .leading, spacing: 5) {
                    Text("SOURCE").font(.caption.bold()).foregroundStyle(.secondary)
                    Picker("Src", selection: $srcConnID) {
                        ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                    }.labelsHidden()
                    HStack {
                        TextField("DB", text: $srcDB).textFieldStyle(.roundedBorder)
                        TextField("Table", text: $srcTable).textFieldStyle(.roundedBorder)
                    }
                }
                Image(systemName: "arrow.left.arrow.right").foregroundStyle(.secondary)
                VStack(alignment: .leading, spacing: 5) {
                    Text("TARGET").font(.caption.bold()).foregroundStyle(.secondary)
                    Picker("Dst", selection: $dstConnID) {
                        ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                    }.labelsHidden()
                    HStack {
                        TextField("DB", text: $dstDB).textFieldStyle(.roundedBorder)
                        TextField("Table", text: $dstTable, prompt: Text("Same as source")).textFieldStyle(.roundedBorder)
                    }
                }
                Button {
                    Task { await runDataCompare() }
                } label: {
                    if isBusy { ProgressView().controlSize(.small) } else { Text("Compare") }
                }
                .buttonStyle(.borderedProminent)
                .disabled(isBusy || srcConnID.isEmpty || dstConnID.isEmpty || srcTable.isEmpty)
            }
            .padding(12)

            Divider()

            if let cmp = compareResult {
                HSplitView {
                    VStack(alignment: .leading, spacing: 0) {
                        Text(cmp.summary)
                            .font(.caption.bold())
                            .foregroundStyle(TawonTheme.explainCyan)
                            .padding(8)
                        Divider()
                        List(cmp.rows) { row in
                            VStack(alignment: .leading, spacing: 3) {
                                HStack {
                                    Text(row.change.uppercased())
                                        .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                        .foregroundStyle(row.change == "onlyInSource" ? TawonTheme.runGreen : (row.change == "modified" ? TawonTheme.warningAmber : TawonTheme.prodRed))
                                    Text(row.keyDisplay).font(.system(size: 11.5, design: .monospaced))
                                }
                                if let cols = row.changedColumns {
                                    ForEach(cols.sorted(by: { $0.key < $1.key }), id: \.key) { k, v in
                                        Text("  \(k): \(v)").font(.system(size: 10.5, design: .monospaced)).foregroundStyle(.secondary)
                                    }
                                }
                            }
                        }
                    }
                    VStack(alignment: .leading, spacing: 0) {
                        HStack {
                            Text("Sync SQL (\(cmp.syncSql.count))").font(.caption.bold()).foregroundStyle(.secondary)
                            Spacer()
                            Button("Open in Target Console") {
                                let tab = state.openNewQueryTab(connection: state.connection(for: dstConnID), database: dstDB)
                                tab.title = "Data Sync SQL"
                                tab.sqlText = cmp.syncSql.joined(separator: "\n") + "\n"
                                dismiss()
                            }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.small)
                            .disabled(cmp.syncSql.isEmpty)
                        }
                        .padding(8)
                        Divider()
                        ScrollView {
                            Text(cmp.syncSql.isEmpty ? "-- Tables are identical." : cmp.syncSql.joined(separator: "\n"))
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(10)
                        }
                    }
                }
                .frame(height: 280)
            } else {
                Text("Compare row data by primary key and generate target sync SQL.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, minHeight: 240)
            }
        }
    }

    private var sqlFileBody: some View {
        Form {
            Section("Execute .sql Script File") {
                Picker("Connection", selection: $srcConnID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                TextField("Database", text: $srcDB)
                HStack {
                    TextField("SQL File Path", text: $sqlFilePath, prompt: Text("/path/to/migration.sql"))
                    Button("Browse…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            sqlFilePath = url.path
                        }
                    }
                }
            }
            Section {
                HStack {
                    Spacer()
                    Button {
                        Task { await runSQLFile() }
                    } label: {
                        if isBusy { ProgressView().controlSize(.small) } else { Label("Execute SQL File", systemImage: "play.fill") }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isBusy || srcConnID.isEmpty || sqlFilePath.isEmpty)
                }
            }
        }
        .formStyle(.grouped)
    }

    private var dbDumpBody: some View {
        Form {
            Section("Source Database") {
                Picker("Connection", selection: $srcConnID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                TextField("Database", text: $srcDB)
                Toggle("Include Schema DDL (CREATE TABLE)", isOn: $dumpIncludeDDL)
                Toggle("Include Table Row Data (Batched INSERTs)", isOn: $dumpIncludeData)
                Toggle("Compress with Gzip (.sql.gz)", isOn: $dumpGzip)
            }
            Section("Output Backup File") {
                HStack {
                    TextField("Output Path", text: $dumpOutputPath, prompt: Text("/path/to/backup.sql"))
                    Button("Save As…") {
                        let panel = NSSavePanel()
                        let baseName = srcDB.isEmpty ? "tawon-backup" : srcDB
                        panel.nameFieldStringValue = dumpGzip ? "\(baseName).sql.gz" : "\(baseName).sql"
                        if panel.runModal() == .OK, let url = panel.url {
                            dumpOutputPath = url.path
                        }
                    }
                }
            }
            Section {
                HStack {
                    Spacer()
                    Button {
                        Task { await runDBDump() }
                    } label: {
                        if isBusy {
                            ProgressView().controlSize(.small)
                        } else {
                            Label("Export SQL Dump", systemImage: "externaldrive.badge.checkmark")
                        }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isBusy || srcConnID.isEmpty || dumpOutputPath.isEmpty)
                }
            }
        }
        .formStyle(.grouped)
    }

    private func runDBDump() async {
        isBusy = true; errorMessage = nil; outputMessage = nil
        defer { isBusy = false }
        do {
            let res = try await state.dumpDatabase(DumpDatabaseRequest(
                connectionId: srcConnID,
                database: srcDB,
                schema: nil,
                tables: nil,
                outputPath: dumpOutputPath,
                includeDdl: dumpIncludeDDL,
                includeData: dumpIncludeData,
                gzip: dumpGzip,
                maxRowsPerTable: 50000
            ))
            let kb = Double(res.bytesWritten) / 1024.0
            outputMessage = String(format: "Dumped %d table(s) and %lld rows (%.1f KB) in %lld ms to %@", res.tableCount, res.rowCount, kb, res.durationMs, res.outputPath)
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private var mockDataBody: some View {
        VStack(spacing: 0) {
            Form {
                Section("Synthetic Data Target (FK-Aware)") {
                    Picker("Connection", selection: $srcConnID) {
                        ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                    }
                    TextField("Database", text: $srcDB)
                    TextField("Table Name", text: $srcTable, prompt: Text("e.g. orders or customers"))
                    HStack {
                        TextField("Row Count (1–10,000)", text: $mockRowCount)
                        TextField("Optional Seed (deterministic)", text: $mockSeed, prompt: Text("e.g. 42"))
                    }
                }
                Section {
                    HStack(spacing: 8) {
                        Spacer()
                        Button("Preview SQL") {
                            Task { await runMockData(dryRun: true) }
                        }
                        .buttonStyle(.bordered)
                        .disabled(isBusy || srcConnID.isEmpty || srcTable.isEmpty)

                        Button {
                            Task { await runMockData(dryRun: false) }
                        } label: {
                            if isBusy {
                                ProgressView().controlSize(.small)
                            } else {
                                Label("Generate & Insert Rows", systemImage: "wand.and.stars")
                            }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(isBusy || srcConnID.isEmpty || srcTable.isEmpty)
                    }
                }
            }
            .formStyle(.grouped)

            if !mockPreviewSQL.isEmpty {
                Divider()
                ScrollView {
                    Text(mockPreviewSQL.joined(separator: "\n"))
                        .font(.system(size: 11.5, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(10)
                }
                .frame(height: 140)
                .background(TawonTheme.muted.opacity(0.4))
            }
        }
    }

    private func runMockData(dryRun: Bool) async {
        isBusy = true; errorMessage = nil; outputMessage = nil
        defer { isBusy = false }
        do {
            let count = Int(mockRowCount) ?? 25
            let seed = Int64(mockSeed)
            let res = try await state.generateMockData(MockDataRequest(
                connectionId: srcConnID,
                database: srcDB,
                schema: nil,
                table: srcTable,
                rowCount: count,
                seed: seed,
                dryRun: dryRun
            ))
            if dryRun {
                mockPreviewSQL = res.previewSql ?? []
                outputMessage = "Previewed \(mockPreviewSQL.count) generated INSERT(s) (\(res.referencedFks) FK relation(s) resolved)."
            } else {
                mockPreviewSQL = []
                outputMessage = "Inserted \(res.insertedRows) synthetic row(s) into \(res.table) in \(res.durationMs) ms (\(res.referencedFks) FK relation(s) respected)."
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runCSVImport() async {
        isBusy = true; errorMessage = nil; outputMessage = nil
        defer { isBusy = false }
        do {
            let res = try await state.importCSV(CSVImportRequest(
                connectionId: dstConnID,
                database: dstDB,
                schema: nil,
                table: dstTable,
                filePath: csvPath,
                hasHeader: csvHasHeader,
                createTable: csvCreateTable
            ))
            outputMessage = "Imported \(res.insertedRows) rows into \(res.table) in \(res.durationMs) ms."
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runTransfer() async {
        isBusy = true; errorMessage = nil; outputMessage = nil
        defer { isBusy = false }
        do {
            let res = try await state.transferTableData(DataTransferRequest(
                source: SchemaDiffTarget(connectionId: srcConnID, database: srcDB),
                sourceTable: srcTable,
                target: SchemaDiffTarget(connectionId: dstConnID, database: dstDB),
                targetTable: dstTable.isEmpty ? srcTable : dstTable,
                createIfNeeded: xferCreateIfNeeded,
                truncateTarget: xferTruncateTarget,
                limit: 5000
            ))
            outputMessage = "Transferred \(res.transferredRows) rows in \(res.durationMs) ms."
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runDataCompare() async {
        isBusy = true; errorMessage = nil; outputMessage = nil
        defer { isBusy = false }
        do {
            compareResult = try await state.compareTableData(DataCompareRequest(
                source: SchemaDiffTarget(connectionId: srcConnID, database: srcDB),
                sourceTable: srcTable,
                target: SchemaDiffTarget(connectionId: dstConnID, database: dstDB),
                targetTable: dstTable.isEmpty ? srcTable : dstTable,
                limit: 2000
            ))
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runSQLFile() async {
        isBusy = true; errorMessage = nil; outputMessage = nil
        defer { isBusy = false }
        do {
            let res = try await state.executeSQLFile(connectionId: srcConnID, database: srcDB, schema: "", filePath: sqlFilePath)
            if let failIdx = res.failedIndex {
                errorMessage = "Statement #\(failIdx + 1) failed: \(res.statements[failIdx].error ?? "Error")"
            } else {
                outputMessage = "Executed \(res.statements.count) statements in \(res.totalDurationMs) ms."
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
