import AppKit
import SwiftUI

/// Native macOS 26 Liquid Glass Schema Documentation & Data Dictionary Generator (Markdown / HTML + Mermaid ER).
public struct SchemaDocsSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var connectionID: String
    @LocalState private var database: String
    @LocalState private var schema: String = ""
    @LocalState private var format: String = "markdown"
    @LocalState private var isGenerating: Bool = false
    @LocalState private var docResult: SchemaDocResult?
    @LocalState private var errorMessage: String?

    public init(state: AppState) {
        self.state = state
        let cid = state.activeTab?.connectionId ?? state.selectedConnectionID ?? state.connections.first?.id ?? ""
        let conn = state.connection(for: cid)
        _connectionID = State(initialValue: cid)
        _database = State(initialValue: state.activeTab?.database ?? conn?.database ?? "main")
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Image(systemName: "doc.richtext")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(TawonTheme.accentBlue)
                Text("Schema Documentation & Data Dictionary")
                    .font(.headline)
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            HStack(spacing: 10) {
                Picker("Connection", selection: $connectionID) {
                    ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                }
                .frame(width: 220)

                TextField("Database", text: $database)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 130)

                TextField("Schema (optional)", text: $schema)
                    .textFieldStyle(.roundedBorder)
                    .frame(width: 120)

                Picker("", selection: $format) {
                    Text("Markdown").tag("markdown")
                    Text("HTML").tag("html")
                }
                .pickerStyle(.segmented)
                .frame(width: 170)

                Spacer()

                Button {
                    Task { await generate() }
                } label: {
                    if isGenerating {
                        ProgressView().controlSize(.small)
                    } else {
                        Label("Generate", systemImage: "sparkles")
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(isGenerating || connectionID.isEmpty)
            }
            .padding(12)

            if let err = errorMessage {
                HStack {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(TawonTheme.prodRed.opacity(0.14))
            }

            Divider()

            if let res = docResult {
                VStack(spacing: 0) {
                    HStack {
                        Text("\(res.tableCount) table(s) documented in \(res.durationMs) ms • \(res.format.uppercased())")
                            .font(.caption.monospaced())
                            .foregroundStyle(.secondary)
                        Spacer()
                        Button("Copy All") {
                            NSPasteboard.general.clearContents()
                            NSPasteboard.general.setString(res.content, forType: .string)
                            state.statusMessage = "Copied \(res.format.uppercased()) data dictionary to clipboard"
                        }
                        .buttonStyle(.bordered)
                        .controlSize(.small)

                        Button("Save File…") {
                            saveToFile(res)
                        }
                        .buttonStyle(.borderedProminent)
                        .controlSize(.small)
                    }
                    .padding(.horizontal, 14)
                    .padding(.vertical, 8)
                    .background(.bar)

                    Divider()

                    ScrollView {
                        Text(res.content)
                            .font(.system(size: 12, design: .monospaced))
                            .textSelection(.enabled)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(14)
                    }
                    .background(TawonTheme.canvasBg)
                }
            } else {
                VStack(spacing: 10) {
                    Image(systemName: "book.pages")
                        .font(.system(size: 32, weight: .light))
                        .foregroundStyle(.secondary)
                    Text("Generate a complete Markdown or standalone HTML Data Dictionary with tables, indexes, foreign keys, and a Mermaid ER diagram.")
                        .font(.callout)
                        .foregroundStyle(.secondary)
                        .multilineTextAlignment(.center)
                        .frame(maxWidth: 460)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            }
        }
        .frame(width: 840, height: 580)
    }

    private func generate() async {
        isGenerating = true
        errorMessage = nil
        defer { isGenerating = false }
        do {
            docResult = try await state.generateSchemaDocs(SchemaDocRequest(
                connectionId: connectionID,
                database: database,
                schema: schema.isEmpty ? nil : schema,
                format: format,
                outputPath: nil
            ))
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func saveToFile(_ res: SchemaDocResult) {
        let panel = NSSavePanel()
        let ext = res.format == "html" ? "html" : "md"
        panel.nameFieldStringValue = "\(database.isEmpty ? "schema" : database)-docs.\(ext)"
        if panel.runModal() == .OK, let url = panel.url {
            try? res.content.write(to: url, atomically: true, encoding: .utf8)
            state.statusMessage = "Saved schema documentation to \(url.lastPathComponent)"
        }
    }
}
