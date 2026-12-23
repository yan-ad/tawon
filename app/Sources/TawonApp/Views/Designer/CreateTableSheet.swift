import SwiftUI

/// Native macOS 26 Liquid Glass Create New Table Wizard with live dialect-aware CREATE TABLE DDL preview.
public struct CreateTableSheet: View {
    @Bindable public var state: AppState
    public let connectionId: String
    public let database: String
    public let schema: String
    public let onDone: () -> Void

    struct DraftColumn: Identifiable {
        let id = UUID()
        var name: String
        var dataType: String
        var primaryKey: Bool
        var nullable: Bool
        var defaultValue: String
    }

    @LocalState private var tableName: String = ""
    @LocalState private var columns: [DraftColumn] = [
        DraftColumn(name: "id", dataType: "INTEGER", primaryKey: true, nullable: false, defaultValue: ""),
        DraftColumn(name: "name", dataType: "TEXT", primaryKey: false, nullable: false, defaultValue: ""),
        DraftColumn(name: "created_at", dataType: "TIMESTAMP", primaryKey: false, nullable: true, defaultValue: "CURRENT_TIMESTAMP"),
    ]
    @LocalState private var previewDDL: String = ""
    @LocalState private var errorMessage: String?
    @LocalState private var isBusy: Bool = false

    private let commonTypes = ["INTEGER", "BIGINT", "TEXT", "VARCHAR(255)", "REAL", "NUMERIC(10,2)", "BOOLEAN", "DATE", "TIMESTAMP", "JSON", "UUID"]

    public init(state: AppState, connectionId: String, database: String, schema: String, onDone: @escaping () -> Void) {
        self.state = state
        self.connectionId = connectionId
        self.database = database
        self.schema = schema
        self.onDone = onDone
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Image(systemName: "tablecells.badge.ellipsis")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(TawonTheme.runGreen)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Create New Table")
                        .font(.headline)
                    Text("\(state.connection(for: connectionId)?.name ?? "") • \(database)\(schema.isEmpty ? "" : ".\(schema)")")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button("Cancel") { onDone() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            VStack(alignment: .leading, spacing: 12) {
                HStack {
                    Text("Table Name:").font(.subheadline.weight(.medium))
                    TextField("e.g. invoices", text: $tableName)
                        .textFieldStyle(.roundedBorder)
                        .font(.system(size: 12.5, design: .monospaced))
                    Spacer()
                    Button("+ Add Column") {
                        columns.append(DraftColumn(name: "col_\(columns.count + 1)", dataType: "TEXT", primaryKey: false, nullable: true, defaultValue: ""))
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                }

                List {
                    ForEach($columns) { $col in
                        HStack(spacing: 8) {
                            TextField("Column Name", text: $col.name)
                                .textFieldStyle(.roundedBorder)
                                .font(.system(size: 12, design: .monospaced))
                                .frame(width: 150)

                            Picker("", selection: $col.dataType) {
                                ForEach(commonTypes, id: \.self) { t in Text(t).tag(t) }
                            }
                            .labelsHidden()
                            .frame(width: 135)

                            Toggle("PK", isOn: $col.primaryKey)
                                .toggleStyle(.checkbox)
                                .font(.caption)

                            Toggle("Nullable", isOn: $col.nullable)
                                .toggleStyle(.checkbox)
                                .font(.caption)

                            TextField("Default", text: $col.defaultValue)
                                .textFieldStyle(.roundedBorder)
                                .font(.system(size: 11.5, design: .monospaced))

                            Button {
                                columns.removeAll { $0.id == col.id }
                            } label: {
                                Image(systemName: "trash").foregroundStyle(TawonTheme.prodRed)
                            }
                            .buttonStyle(.plain)
                            .disabled(columns.count <= 1)
                        }
                        .padding(.vertical, 2)
                    }
                }
                .listStyle(.bordered)
                .frame(height: 220)

                if !previewDDL.isEmpty {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("GENERATED DDL PREVIEW")
                            .font(.caption.bold())
                            .foregroundStyle(.secondary)
                        ScrollView {
                            Text(previewDDL)
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(8)
                        }
                        .frame(height: 110)
                        .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                    }
                }

                if let err = errorMessage {
                    Text(err).font(.caption.monospaced()).foregroundStyle(TawonTheme.prodRed)
                }
            }
            .padding(14)

            Divider()

            HStack {
                Button("Preview DDL") {
                    Task { await submit(dryRun: true) }
                }
                .buttonStyle(.bordered)
                .disabled(isBusy || tableName.trimmingCharacters(in: .whitespaces).isEmpty)

                Spacer()

                Button {
                    Task { await submit(dryRun: false) }
                } label: {
                    if isBusy {
                        ProgressView().controlSize(.small)
                    } else {
                        Label("Create Table", systemImage: "checkmark.circle.fill")
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(isBusy || tableName.trimmingCharacters(in: .whitespaces).isEmpty || columns.isEmpty)
            }
            .padding(14)
        }
        .frame(width: 720)
    }

    private func submit(dryRun: Bool) async {
        let cleanTable = tableName.trimmingCharacters(in: .whitespaces)
        guard !cleanTable.isEmpty else { return }
        isBusy = true
        errorMessage = nil
        defer { isBusy = false }

        let colInfos: [ColumnInfo] = columns.enumerated().map { idx, c in
            ColumnInfo(
                name: c.name.trimmingCharacters(in: .whitespaces),
                dataType: c.dataType,
                nullable: c.primaryKey ? false : c.nullable,
                primaryKey: c.primaryKey,
                autoIncrement: nil,
                defaultValue: c.defaultValue.trimmingCharacters(in: .whitespaces).isEmpty ? nil : c.defaultValue.trimmingCharacters(in: .whitespaces),
                comment: nil,
                ordinalPosition: idx + 1
            )
        }

        do {
            let res = try await state.applyTableDesign(TableDesignRequest(
                connectionId: connectionId,
                database: database,
                schema: schema.isEmpty ? nil : schema,
                table: cleanTable,
                createNew: true,
                newColumns: colInfos,
                changes: nil,
                dryRun: dryRun
            ))
            if dryRun {
                previewDDL = res.statements.joined(separator: "\n")
            } else {
                await state.loadTables(connectionId: connectionId, database: database, schema: schema)
                state.statusMessage = "Created table \(cleanTable)"
                onDone()
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
