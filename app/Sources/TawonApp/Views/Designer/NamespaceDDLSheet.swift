import SwiftUI

/// Native modal sheet to Create or Drop a Database or Schema.
public struct NamespaceDDLSheet: View {
    @Bindable public var state: AppState
    public let action: String // "create_database" | "create_schema"
    public let connectionId: String
    public let database: String
    public let schema: String
    public let onDone: () -> Void

    @LocalState private var name: String = ""
    @LocalState private var isBusy: Bool = false
    @LocalState private var errorMessage: String?

    public init(
        state: AppState,
        action: String,
        connectionId: String,
        database: String,
        schema: String,
        onDone: @escaping () -> Void
    ) {
        self.state = state
        self.action = action
        self.connectionId = connectionId
        self.database = database
        self.schema = schema
        self.onDone = onDone
    }

    private var titleText: String {
        switch action {
        case "create_database": return "Create Database"
        case "create_schema": return "Create Schema"
        default: return "Namespace Action"
        }
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                Label(titleText, systemImage: "cylinder.badge.plus")
                    .font(.headline)
                Spacer()
                Button("Cancel") { onDone() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }

            Form {
                if !database.isEmpty && action == "create_schema" {
                    LabeledContent("Database") {
                        Text(database).font(.system(.body, design: .monospaced))
                    }
                }
                TextField(action == "create_database" ? "Database Name" : "Schema Name", text: $name)
                    .font(.system(.body, design: .monospaced))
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
                        Text(titleText)
                    }
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(isBusy || name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(16)
        .frame(width: 420)
    }

    private func submit() async {
        let trimmed = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return }
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }
        do {
            try await state.executeNamespaceDDL(NamespaceDDLRequest(
                connectionId: connectionId,
                database: database.isEmpty ? nil : database,
                schema: schema.isEmpty ? nil : schema,
                action: action,
                name: trimmed
            ))
            onDone()
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
