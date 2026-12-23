import AppKit
import SwiftUI

/// Interactive Table Structure Designer allowing column/index additions, drops, renames,
/// DDL preview, and direct execution.
public struct TableDesignerView: View {
    @Bindable public var state: AppState
    @Bindable public var tab: WorkspaceTab

    @LocalState private var pendingChanges: [TableDesignChange] = []
    @LocalState private var newColName: String = ""
    @LocalState private var newColType: String = "TEXT"
    @LocalState private var newColNullable: Bool = true
    @LocalState private var newColDefault: String = ""
    @LocalState private var newIdxName: String = ""
    @LocalState private var newIdxCols: String = ""
    @LocalState private var newIdxUnique: Bool = false

    @LocalState private var previewSQL: [String] = []
    @LocalState private var showPreviewSheet: Bool = false
    @LocalState private var designerError: String?
    @LocalState private var stats: TableStats?

    public init(state: AppState, tab: WorkspaceTab) {
        self.state = state
        self.tab = tab
    }

    public var body: some View {
        VStack(spacing: 8) {
            // Top Designer Action Bar
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "list.bullet.rectangle")
                        .foregroundStyle(TawonTheme.warningAmber)
                    Text("Table Designer: \(tab.table ?? "")")
                        .font(.system(size: 12, weight: .semibold))
                    if let s = stats {
                        Text("• \(s.exactRows) rows • \(s.columnCount) cols • \(s.indexCount) idx • \(s.fkCount) FK")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                    }
                    if !pendingChanges.isEmpty {
                        Text("• \(pendingChanges.count) staged")
                            .font(.system(size: 11, weight: .medium))
                            .foregroundStyle(TawonTheme.warningAmber)
                    }
                }
                .padding(.horizontal, 12)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                Spacer()

                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        Button {
                            Task {
                                await state.reloadTableStructure(for: tab)
                                await loadStats()
                            }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                                .font(.system(size: 11.5))
                                .frame(width: 28, height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.interactive(), in: .circle)
                        .help("Reload Table Structure")

                        if !pendingChanges.isEmpty {
                            Button("Discard") {
                                pendingChanges.removeAll()
                                designerError = nil
                            }
                            .buttonStyle(.glass)
                            .controlSize(.small)

                            Button("Preview DDL") {
                                Task { await previewOrApply(dryRun: true) }
                            }
                            .buttonStyle(.glass)
                            .controlSize(.small)

                            Button("Apply DDL") {
                                Task { await previewOrApply(dryRun: false) }
                            }
                            .buttonStyle(.glassProminent)
                            .controlSize(.small)
                        }
                    }
                }
            }
            .frame(height: 30)

            if let err = designerError {
                HStack {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(8)
                .background(TawonTheme.prodRed.opacity(0.14), in: RoundedRectangle(cornerRadius: 8))
            }

            Group {
                if let st = tab.structure {
                    ScrollView {
                        VStack(alignment: .leading, spacing: 18) {
                            // Columns Section
                            Text("Columns (\(st.columns.count))")
                                .font(.system(size: 13.5, weight: .semibold))

                            Grid(alignment: .leading, horizontalSpacing: 14, verticalSpacing: 6) {
                                GridRow {
                                    Text("#").bold()
                                    Text("Column").bold()
                                    Text("Data Type").bold()
                                    Text("Nullable").bold()
                                    Text("Default").bold()
                                    Text("").bold()
                                }
                                .font(.caption)
                                .foregroundStyle(.secondary)
                                Divider()
                                ForEach(st.columns) { col in
                                    let isDropped = pendingChanges.contains(where: { $0.action == "dropColumn" && $0.columnName == col.name })
                                    GridRow {
                                        Text("\(col.ordinalPosition)").monospacedDigit().foregroundStyle(.secondary)
                                        HStack(spacing: 4) {
                                            if col.primaryKey {
                                                Image(systemName: "key.fill").foregroundStyle(TawonTheme.warningAmber).font(.caption2)
                                            }
                                            Text(col.name)
                                                .font(.system(size: 12.5, design: .monospaced))
                                                .strikethrough(isDropped)
                                                .foregroundStyle(isDropped ? TawonTheme.prodRed : .primary)
                                        }
                                        Text(col.dataType)
                                            .font(.system(size: 12, design: .monospaced))
                                            .foregroundStyle(TawonTheme.accentBlue)
                                        Text(col.nullable ? "YES" : "NO")
                                            .font(.caption)
                                            .foregroundStyle(.secondary)
                                        Text(col.defaultValue ?? "—")
                                            .font(.system(size: 11.5, design: .monospaced))
                                            .foregroundStyle(.secondary)
                                        Button {
                                            if isDropped {
                                                pendingChanges.removeAll { $0.action == "dropColumn" && $0.columnName == col.name }
                                            } else {
                                                pendingChanges.append(TableDesignChange(action: "dropColumn", columnName: col.name))
                                            }
                                        } label: {
                                            Image(systemName: isDropped ? "arrow.uturn.backward" : "trash")
                                                .font(.caption)
                                                .foregroundStyle(isDropped ? .secondary : TawonTheme.prodRed)
                                        }
                                        .buttonStyle(.plain)
                                        .disabled(col.primaryKey)
                                    }
                                }
                            }

                            // Add Column Bar
                            HStack(spacing: 8) {
                                TextField("New column name", text: $newColName)
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: 160)
                                TextField("Type (e.g. TEXT, INT)", text: $newColType)
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: 150)
                                TextField("Default (optional)", text: $newColDefault)
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: 130)
                                Toggle("Nullable", isOn: $newColNullable)
                                    .toggleStyle(.checkbox)
                                Button {
                                    let name = newColName.trimmingCharacters(in: .whitespaces)
                                    guard !name.isEmpty else { return }
                                    let col = ColumnInfo(
                                        name: name,
                                        dataType: newColType.isEmpty ? "TEXT" : newColType,
                                        nullable: newColNullable,
                                        primaryKey: false,
                                        autoIncrement: nil,
                                        defaultValue: newColDefault.isEmpty ? nil : newColDefault,
                                        comment: nil,
                                        ordinalPosition: st.columns.count + 1
                                    )
                                    pendingChanges.append(TableDesignChange(action: "addColumn", column: col))
                                    newColName = ""
                                    newColDefault = ""
                                } label: {
                                    Label("Add Column", systemImage: "plus")
                                }
                                .buttonStyle(.glass)
                                .controlSize(.small)
                            }

                            Divider()

                            // Indexes Section
                            Text("Indexes (\(st.indexes.count))")
                                .font(.system(size: 13.5, weight: .semibold))

                            ForEach(st.indexes) { idx in
                                HStack {
                                    Image(systemName: idx.unique ? "bolt.shield.fill" : "bolt.fill")
                                        .font(.caption)
                                        .foregroundStyle(idx.primary ? TawonTheme.warningAmber : TawonTheme.explainCyan)
                                    Text(idx.name)
                                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                                    Text("(\((idx.columns ?? []).joined(separator: ", ")))")
                                        .font(.system(size: 11.5, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                    Spacer()
                                    if !idx.primary {
                                        Button {
                                            pendingChanges.append(TableDesignChange(action: "dropIndex", indexName: idx.name))
                                        } label: {
                                            Image(systemName: "trash").font(.caption).foregroundStyle(TawonTheme.prodRed)
                                        }
                                        .buttonStyle(.plain)
                                    }
                                }
                            }

                            HStack(spacing: 8) {
                                TextField("Index name (e.g. idx_users_email)", text: $newIdxName)
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: 210)
                                TextField("Columns (comma-separated)", text: $newIdxCols)
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: 190)
                                Toggle("Unique", isOn: $newIdxUnique)
                                    .toggleStyle(.checkbox)
                                Button {
                                    let name = newIdxName.trimmingCharacters(in: .whitespaces)
                                    let cols = newIdxCols.split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                                    guard !name.isEmpty && !cols.isEmpty else { return }
                                    pendingChanges.append(TableDesignChange(action: "addIndex", indexName: name, indexColumns: cols, unique: newIdxUnique))
                                    newIdxName = ""
                                    newIdxCols = ""
                                } label: {
                                    Label("Add Index", systemImage: "plus")
                                }
                                .buttonStyle(.glass)
                                .controlSize(.small)
                            }

                            if !pendingChanges.isEmpty {
                                VStack(alignment: .leading, spacing: 4) {
                                    Text("Staged Changes (\(pendingChanges.count))")
                                        .font(.caption.bold())
                                        .foregroundStyle(TawonTheme.warningAmber)
                                    ForEach(Array(pendingChanges.enumerated()), id: \.offset) { idx, ch in
                                        HStack {
                                            Text("• \(describeChange(ch))")
                                                .font(.system(size: 11.5, design: .monospaced))
                                            Spacer()
                                            Button {
                                                pendingChanges.remove(at: idx)
                                            } label: {
                                                Image(systemName: "xmark").font(.caption2)
                                            }
                                            .buttonStyle(.plain)
                                        }
                                    }
                                }
                                .padding(10)
                                .background(TawonTheme.warningAmber.opacity(0.1), in: RoundedRectangle(cornerRadius: 8))
                            }

                            if !st.foreignKeys.isEmpty {
                                Divider()
                                Text("Foreign Keys")
                                    .font(.system(size: 13.5, weight: .semibold))
                                ForEach(st.foreignKeys) { fk in
                                    Text("\(fk.name): (\((fk.columns ?? []).joined(separator: ", "))) → \(fk.referencedTable)(\((fk.referencedColumns ?? []).joined(separator: ", ")))")
                                        .font(.system(size: 12, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                }
                            }

                            if let ddl = st.ddl, !ddl.isEmpty {
                                Divider()
                                Text("Current DDL")
                                    .font(.system(size: 13.5, weight: .semibold))
                                Text(ddl)
                                    .font(.system(size: 12, design: .monospaced))
                                    .textSelection(.enabled)
                                    .padding(12)
                                    .frame(maxWidth: .infinity, alignment: .leading)
                                    .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 10))
                            }
                        }
                        .padding(16)
                    }
                } else if let err = tab.errorMessage {
                    Text(err).foregroundStyle(TawonTheme.prodRed).padding()
                } else {
                    ProgressView("Loading table structure…")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
            )
        }
        .task { await loadStats() }
        .sheet(isPresented: $showPreviewSheet) {
            VStack(alignment: .leading, spacing: 12) {
                Text("Review ALTER TABLE DDL")
                    .font(.headline)
                ScrollView {
                    Text(previewSQL.joined(separator: "\n"))
                        .font(.system(size: 12.5, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(10)
                }
                .background(.ultraThinMaterial, in: RoundedRectangle(cornerRadius: 8))
                .frame(height: 220)
                HStack {
                    Spacer()
                    Button("Cancel") { showPreviewSheet = false }
                        .buttonStyle(.glass)
                    Button("Apply DDL") {
                        showPreviewSheet = false
                        Task { await previewOrApply(dryRun: false) }
                    }
                    .buttonStyle(.glassProminent)
                }
            }
            .padding(16)
            .frame(width: 560)
        }
    }

    private func loadStats() async {
        guard let cid = tab.connectionId, let tbl = tab.table else { return }
        stats = await state.getTableStats(connectionId: cid, database: tab.database ?? "", schema: tab.schema ?? "", table: tbl)
    }

    private func previewOrApply(dryRun: Bool) async {
        guard let cid = tab.connectionId, let table = tab.table else { return }
        designerError = nil
        do {
            let res = try await state.applyTableDesign(TableDesignRequest(
                connectionId: cid,
                database: tab.database,
                schema: tab.schema,
                table: table,
                createNew: false,
                newColumns: nil,
                changes: pendingChanges,
                dryRun: dryRun
            ))
            if dryRun {
                previewSQL = res.statements
                showPreviewSheet = true
            } else {
                pendingChanges.removeAll()
                state.statusMessage = "Applied \(res.statements.count) DDL change(s) to \(table)"
                await state.reloadTableStructure(for: tab)
            }
        } catch {
            designerError = error.localizedDescription
        }
    }

    private func describeChange(_ ch: TableDesignChange) -> String {
        switch ch.action {
        case "addColumn": return "ADD COLUMN \(ch.column?.name ?? "") \(ch.column?.dataType ?? "")"
        case "dropColumn": return "DROP COLUMN \(ch.columnName ?? "")"
        case "renameColumn": return "RENAME COLUMN \(ch.columnName ?? "") → \(ch.newName ?? "")"
        case "addIndex": return "CREATE \(ch.unique == true ? "UNIQUE " : "")INDEX \(ch.indexName ?? "")"
        case "dropIndex": return "DROP INDEX \(ch.indexName ?? "")"
        default: return ch.action
        }
    }
}
