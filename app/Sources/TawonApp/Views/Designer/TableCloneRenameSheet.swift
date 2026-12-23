import SwiftUI

/// Native modal sheet for Duplicating (schema or schema + data) or Renaming a table.
public struct TableCloneRenameSheet: View {
    @Bindable public var state: AppState
    public let action: String // "duplicate" | "rename"
    public let connectionId: String
    public let database: String
    public let schema: String
    public let sourceTable: String
    public let onDone: () -> Void

    @LocalState private var targetName: String
    @LocalState private var copyData: Bool = true
    @LocalState private var isBusy: Bool = false
    @LocalState private var errorMessage: String?

    public init(
        state: AppState,
        action: String,
        connectionId: String,
        database: String,
        schema: String,
        sourceTable: String,
        onDone: @escaping () -> Void
    ) {
        self.state = state
        self.action = action
        self.connectionId = connectionId
        self.database = database
        self.schema = schema
        self.sourceTable = sourceTable
        self.onDone = onDone
        _targetName = State(initialValue: action == "duplicate" ? "\(sourceTable)_copy" : sourceTable)
    }

    private var isDuplicate: Bool { action == "duplicate" }

    public var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Label(
                    isDuplicate ? "Duplicate Table" : "Rename Table",
                    systemImage: isDuplicate ? "doc.on.doc" : "pencil"
                )
                .font(.headline)
                Spacer()
                Button("Cancel") { onDone() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }

            Form {
                LabeledContent("Source Table") {
                    Text(schema.isEmpty ? sourceTable : "\(schema).\(sourceTable)")
                        .font(.system(.body, design: .monospaced))
                }
                TextField(isDuplicate ? "New Table Name" : "Rename To", text: $targetName)
                    .font(.system(.body, design: .monospaced))
                if isDuplicate {
                    Toggle("Copy existing rows into new table", isOn: $copyData)
                }
            }
            .formStyle(.grouped)

            if let err = errorMessage {
                Text(err)
                    .font(.caption.monospaced())
                    .foregroundStyle(TawonTheme.prodRed)
            }

            HStack {
                Spacer()
                Button {
                    Task { await submit() }
                } label: {
                    if isBusy {
                        ProgressView().controlSize(.small)
                    } else {
                        Text(isDuplicate ? "Duplicate Table" : "Rename Table")
                    }
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(isBusy || targetName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(16)
        .frame(width: 440)
    }

    private func submit() async {
        let trimmed = targetName.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }
        do {
            if isDuplicate {
                _ = try await state.duplicateTable(DuplicateTableRequest(
                    connectionId: connectionId,
                    database: database.isEmpty ? nil : database,
                    schema: schema.isEmpty ? nil : schema,
                    sourceTable: sourceTable,
                    targetTable: trimmed,
                    copyData: copyData
                ))
            } else {
                try await state.renameTable(RenameTableRequest(
                    connectionId: connectionId,
                    database: database.isEmpty ? nil : database,
                    schema: schema.isEmpty ? nil : schema,
                    oldName: sourceTable,
                    newName: trimmed
                ))
            }
            onDone()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
