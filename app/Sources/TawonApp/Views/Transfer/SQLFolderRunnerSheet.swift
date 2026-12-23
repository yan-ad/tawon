import AppKit
import SwiftUI

/// Native macOS 26 Liquid Glass Local .sql Project Folder Browser & Ordered Batch Executor.
public struct SQLFolderRunnerSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var connID: String
    @LocalState private var database: String
    @LocalState private var dirPath: String = ""
    @LocalState private var files: [SQLFileEntry] = []
    @LocalState private var selectedPaths: Set<String> = []
    @LocalState private var stopOnError: Bool = true
    @LocalState private var previewContent: String = ""
    @LocalState private var previewFileName: String = ""
    @LocalState private var batchResult: SQLFolderBatchResult?
    @LocalState private var isBusy: Bool = false
    @LocalState private var errorMessage: String?

    public init(state: AppState) {
        self.state = state
        let first = state.connections.first
        _connID = State(initialValue: first?.id ?? "")
        _database = State(initialValue: first?.database ?? "")
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Run Local .sql Folder Batch", systemImage: "folder.badge.gearshape")
                    .font(.headline)
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            HStack(spacing: 10) {
                Picker("Target", selection: $connID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                .frame(width: 210)
                TextField("Database", text: $database)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 110)
                TextField("Folder containing .sql scripts…", text: $dirPath)
                    .textFieldStyle(.roundedBorder)
                Button("Choose Folder…") {
                    let panel = NSOpenPanel()
                    panel.canChooseFiles = false
                    panel.canChooseDirectories = true
                    if panel.runModal() == .OK, let url = panel.url {
                        dirPath = url.path
                        Task { await scanFolder() }
                    }
                }
                .buttonStyle(.bordered)
                Button("Scan") {
                    Task { await scanFolder() }
                }
                .buttonStyle(.bordered)
                .disabled(dirPath.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(12)

            Divider()

            HSplitView {
                // Left: Ordered .sql File Checklist
                VStack(alignment: .leading, spacing: 0) {
                    HStack {
                        Text("SQL FILES (\(selectedPaths.count)/\(files.count))")
                            .font(.system(size: 10.5, weight: .bold))
                            .foregroundStyle(.secondary)
                        Spacer()
                        Button("All") { selectedPaths = Set(files.map(\.path)) }
                            .buttonStyle(.plain).font(.caption).foregroundStyle(TawonTheme.accentBlue)
                        Button("None") { selectedPaths.removeAll() }
                            .buttonStyle(.plain).font(.caption).foregroundStyle(.secondary)
                    }
                    .padding(8)
                    .background(.bar)
                    Divider()

                    if files.isEmpty {
                        Text("Choose a local directory to discover ordered .sql scripts.")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(16)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else {
                        List(files) { file in
                            HStack(spacing: 8) {
                                Toggle("", isOn: Binding(
                                    get: { selectedPaths.contains(file.path) },
                                    set: { on in
                                        if on { selectedPaths.insert(file.path) } else { selectedPaths.remove(file.path) }
                                    }
                                ))
                                .toggleStyle(.checkbox)
                                .labelsHidden()
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(file.relativePath)
                                        .font(.system(size: 11.5, design: .monospaced))
                                        .lineLimit(1)
                                    Text("\(file.sizeBytes) bytes")
                                        .font(.system(size: 9.5, design: .monospaced))
                                        .foregroundStyle(.tertiary)
                                }
                                Spacer()
                                if let res = batchResult?.files.first(where: { $0.filePath == file.path }) {
                                    Image(systemName: res.ok ? "checkmark.circle.fill" : "xmark.circle.fill")
                                        .foregroundStyle(res.ok ? TawonTheme.runGreen : TawonTheme.prodRed)
                                }
                            }
                            .contentShape(Rectangle())
                            .onTapGesture {
                                previewFileName = file.relativePath
                                previewContent = (try? String(contentsOfFile: file.path, encoding: .utf8)) ?? ""
                            }
                        }
                    }
                }
                .frame(minWidth: 320)

                // Right: Preview & Batch Execution Report
                VStack(alignment: .leading, spacing: 0) {
                    if let res = batchResult {
                        HStack {
                            Text("BATCH RESULT: \(res.succeededFiles)/\(res.totalFiles) OK • \(res.totalStatements) statements (\(res.durationMs) ms)")
                                .font(.system(size: 10.5, weight: .bold, design: .monospaced))
                                .foregroundStyle(res.failedFiles == 0 ? TawonTheme.runGreen : TawonTheme.prodRed)
                            Spacer()
                        }
                        .padding(8)
                        .background(.bar)
                        Divider()
                        List(res.files) { item in
                            VStack(alignment: .leading, spacing: 3) {
                                HStack {
                                    Image(systemName: item.ok ? "checkmark.circle.fill" : "xmark.octagon.fill")
                                        .foregroundStyle(item.ok ? TawonTheme.runGreen : TawonTheme.prodRed)
                                    Text(item.fileName).font(.system(size: 11.5, weight: .semibold, design: .monospaced))
                                    Spacer()
                                    Text("\(item.executedStatements) stmt(s) • \(item.durationMs) ms")
                                        .font(.system(size: 10, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                }
                                if let err = item.error, !err.isEmpty {
                                    Text(err).font(.caption.monospaced()).foregroundStyle(TawonTheme.prodRed)
                                }
                            }
                        }
                    } else {
                        HStack {
                            Text(previewFileName.isEmpty ? "SQL PREVIEW" : previewFileName)
                                .font(.system(size: 10.5, weight: .bold, design: .monospaced))
                                .foregroundStyle(.secondary)
                            Spacer()
                        }
                        .padding(8)
                        .background(.bar)
                        Divider()
                        ScrollView {
                            Text(previewContent.isEmpty ? "Click any .sql file on the left to preview its statements before running." : previewContent)
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(10)
                        }
                    }
                }
                .frame(minWidth: 380)
            }

            if let err = errorMessage {
                HStack {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 6)
                .background(TawonTheme.prodRed.opacity(0.12))
            }

            Divider()

            HStack {
                Toggle("Stop on first error", isOn: $stopOnError)
                Spacer()
                Button {
                    Task { await runBatch() }
                } label: {
                    if isBusy { ProgressView().controlSize(.small) } else { Label("Run \(selectedPaths.count) Selected File(s)", systemImage: "play.fill") }
                }
                .buttonStyle(.borderedProminent)
                .disabled(isBusy || connID.isEmpty || selectedPaths.isEmpty)
            }
            .padding(14)
        }
        .frame(width: 820, height: 560)
    }

    private func scanFolder() async {
        errorMessage = nil
        batchResult = nil
        do {
            files = try await state.listSQLFiles(dirPath: dirPath)
            selectedPaths = Set(files.map(\.path))
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runBatch() async {
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }
        do {
            if let conn = state.connection(for: connID), !state.connectedIDs.contains(conn.id) {
                await state.connect(conn)
            }
            let ordered = files.map(\.path).filter { selectedPaths.contains($0) }
            batchResult = try await state.runSQLFolderBatch(SQLFolderBatchRequest(
                connectionId: connID,
                database: database.trimmingCharacters(in: .whitespaces).isEmpty ? nil : database.trimmingCharacters(in: .whitespaces),
                schema: nil,
                filePaths: ordered,
                stopOnError: stopOnError
            ))
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
