import AppKit
import SwiftUI

/// Side-by-side Schema Diff & Migration DDL Generator sheet.
public struct SchemaDiffSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var sourceConnID: String
    @LocalState private var sourceDB: String
    @LocalState private var targetConnID: String
    @LocalState private var targetDB: String
    @LocalState private var diffResult: SchemaDiffResult?
    @LocalState private var errorMessage: String?
    @LocalState private var isComparing: Bool = false

    public init(state: AppState) {
        self.state = state
        let first = state.connections.first
        let second = state.connections.dropFirst().first ?? first
        _sourceConnID = State(initialValue: first?.id ?? "")
        _sourceDB = State(initialValue: first?.database ?? "main")
        _targetConnID = State(initialValue: second?.id ?? "")
        _targetDB = State(initialValue: second?.database ?? "main")
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("Schema Diff & Sync")
                        .font(.headline)
                    Text("Compare tables and columns across connections and generate target-dialect migration DDL.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            HStack(spacing: 14) {
                VStack(alignment: .leading, spacing: 6) {
                    Text("SOURCE (Desired)").font(.caption.bold()).foregroundStyle(.secondary)
                    Picker("Source", selection: $sourceConnID) {
                        ForEach(state.connections) { c in
                            Text(c.name).tag(c.id)
                        }
                    }
                    .labelsHidden()
                    TextField("Database", text: $sourceDB)
                        .textFieldStyle(.roundedBorder)
                }

                Image(systemName: "arrow.right")
                    .font(.title3)
                    .foregroundStyle(.secondary)

                VStack(alignment: .leading, spacing: 6) {
                    Text("TARGET (To Update)").font(.caption.bold()).foregroundStyle(.secondary)
                    Picker("Target", selection: $targetConnID) {
                        ForEach(state.connections) { c in
                            Text(c.name).tag(c.id)
                        }
                    }
                    .labelsHidden()
                    TextField("Database", text: $targetDB)
                        .textFieldStyle(.roundedBorder)
                }

                Button {
                    Task { await compare() }
                } label: {
                    if isComparing {
                        ProgressView().controlSize(.small)
                    } else {
                        Label("Compare", systemImage: "arrow.left.arrow.right")
                    }
                }
                .buttonStyle(.borderedProminent)
                .disabled(isComparing || sourceConnID.isEmpty || targetConnID.isEmpty)
            }
            .padding(14)

            Divider()

            if let err = errorMessage {
                Text(err)
                    .font(.caption.monospaced())
                    .foregroundStyle(TawonTheme.prodRed)
                    .padding(10)
            }

            if let res = diffResult {
                HSplitView {
                    // Left: Table & Column Diff List
                    VStack(alignment: .leading, spacing: 0) {
                        HStack {
                            Text("Differences").font(.caption.bold()).foregroundStyle(.secondary)
                            Spacer()
                            Text(res.summary).font(.caption).foregroundStyle(TawonTheme.explainCyan)
                        }
                        .padding(10)
                        Divider()

                        List(res.tables) { entry in
                            VStack(alignment: .leading, spacing: 4) {
                                HStack {
                                    Text(badgeLabel(entry.change))
                                        .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                        .padding(.horizontal, 5)
                                        .padding(.vertical, 1)
                                        .background(badgeColor(entry.change).opacity(0.2), in: RoundedRectangle(cornerRadius: 3))
                                        .foregroundStyle(badgeColor(entry.change))
                                    Text(entry.tableName)
                                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                                    Spacer()
                                }
                                if let colDiffs = entry.columnDiffs, !colDiffs.isEmpty {
                                    ForEach(colDiffs) { cd in
                                        Text("  \(cd.change.uppercased()): \(cd.columnName) — \(cd.detail ?? cd.sourceType ?? "")")
                                            .font(.system(size: 11, design: .monospaced))
                                            .foregroundStyle(.secondary)
                                    }
                                }
                            }
                            .padding(.vertical, 3)
                        }
                    }
                    .frame(minWidth: 280)

                    // Right: Generated Migration DDL
                    VStack(alignment: .leading, spacing: 0) {
                        HStack {
                            Text("Generated Migration DDL (\(res.targetEngine.rawValue.uppercased()))")
                                .font(.caption.bold())
                                .foregroundStyle(.secondary)
                            Spacer()
                            Button("Copy SQL") {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(res.migrationSql.joined(separator: "\n\n"), forType: .string)
                            }
                            .controlSize(.small)

                            Button("Open in Target Console") {
                                let tab = state.openNewQueryTab(connection: state.connection(for: targetConnID), database: targetDB)
                                tab.title = "Migration DDL"
                                tab.sqlText = res.migrationSql.isEmpty
                                    ? "-- Schemas are identical.\n"
                                    : res.migrationSql.joined(separator: "\n\n") + "\n"
                                dismiss()
                            }
                            .buttonStyle(.borderedProminent)
                            .controlSize(.small)
                            .disabled(res.migrationSql.isEmpty)
                        }
                        .padding(10)
                        Divider()

                        ScrollView {
                            Text(res.migrationSql.isEmpty ? "-- No migration statements required." : res.migrationSql.joined(separator: "\n\n"))
                                .font(.system(size: 12, design: .monospaced))
                                .textSelection(.enabled)
                                .frame(maxWidth: .infinity, alignment: .leading)
                                .padding(12)
                        }
                        .background(TawonTheme.muted.opacity(0.4))
                    }
                    .frame(minWidth: 340)
                }
                .frame(height: 360)
            } else {
                Text("Select source and target databases and click Compare.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, minHeight: 280)
            }
        }
        .frame(width: 780)
    }

    private func compare() async {
        isComparing = true
        errorMessage = nil
        defer { isComparing = false }
        do {
            diffResult = try await state.runSchemaDiff(
                source: SchemaDiffTarget(connectionId: sourceConnID, database: sourceDB),
                target: SchemaDiffTarget(connectionId: targetConnID, database: targetDB)
            )
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func badgeLabel(_ change: String) -> String {
        switch change {
        case "added": return "+ ADD"
        case "modified": return "~ MOD"
        case "removed": return "- DEL"
        default: return "= OK"
        }
    }

    private func badgeColor(_ change: String) -> Color {
        switch change {
        case "added": return TawonTheme.runGreen
        case "modified": return TawonTheme.warningAmber
        case "removed": return TawonTheme.prodRed
        default: return .secondary
        }
    }
}
