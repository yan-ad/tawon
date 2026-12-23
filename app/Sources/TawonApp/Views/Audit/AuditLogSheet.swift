import AppKit
import SwiftUI

/// Native macOS 26 Liquid Glass Audit Trail sheet inspecting persisted writes, DDL, and admin actions.
public struct AuditLogSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var searchText: String = ""
    @LocalState private var statusFilter: String = "all"

    public init(state: AppState) {
        self.state = state
    }

    private var filteredEntries: [AuditEntry] {
        state.auditEntries.filter { e in
            if statusFilter != "all" && e.status.lowercased() != statusFilter {
                return false
            }
            let q = searchText.trimmingCharacters(in: .whitespaces)
            guard !q.isEmpty else { return true }
            return e.summary.localizedCaseInsensitiveContains(q)
                || e.connectionName.localizedCaseInsensitiveContains(q)
                || e.action.localizedCaseInsensitiveContains(q)
                || (e.error?.localizedCaseInsensitiveContains(q) ?? false)
        }
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Image(systemName: "shield.lefthalf.filled")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(TawonTheme.warningAmber)
                Text("Database Audit Trail")
                    .font(.headline)

                Spacer()

                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass").font(.caption).foregroundStyle(.secondary)
                    TextField("Filter SQL, connection, action…", text: $searchText)
                        .textFieldStyle(.plain)
                        .font(.system(size: 12))
                }
                .padding(.horizontal, 10)
                .frame(width: 220, height: 26)
                .glassEffect(.regular, in: .capsule)

                Picker("", selection: $statusFilter) {
                    Text("All").tag("all")
                    Text("OK").tag("ok")
                    Text("Blocked").tag("blocked")
                    Text("Error").tag("error")
                }
                .pickerStyle(.segmented)
                .frame(width: 210)
                .controlSize(.small)

                Button("Export JSON…") { exportJSON() }
                    .buttonStyle(.glass)
                    .controlSize(.small)

                Button("Close") { dismiss() }
                    .buttonStyle(.glass)
                    .controlSize(.small)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            if filteredEntries.isEmpty {
                VStack(spacing: 10) {
                    Image(systemName: "checkmark.shield")
                        .font(.system(size: 32, weight: .light))
                        .foregroundStyle(.secondary)
                    Text("No audit entries match this filter.")
                        .font(.system(size: 13))
                        .foregroundStyle(.secondary)
                    Text("Writes, DDL, table maintenance, process kills, and blocked safety-guard statements are logged automatically.")
                        .font(.caption)
                        .foregroundStyle(.tertiary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(filteredEntries) { entry in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 8) {
                            Text(entry.status.uppercased())
                                .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                .padding(.horizontal, 6)
                                .padding(.vertical, 1.5)
                                .background(statusTint(entry.status).opacity(0.2), in: Capsule())
                                .foregroundStyle(statusTint(entry.status))

                            Text(entry.action.uppercased())
                                .font(.system(size: 9.5, weight: .semibold, design: .monospaced))
                                .padding(.horizontal, 6)
                                .padding(.vertical, 1.5)
                                .background(Color.primary.opacity(0.08), in: Capsule())

                            Text(entry.connectionName)
                                .font(.system(size: 11.5, weight: .semibold))

                            if let env = entry.environment {
                                Text(env.label)
                                    .font(.system(size: 9.5, weight: .medium))
                                    .foregroundStyle(env == .production ? TawonTheme.prodRed : (env == .staging ? TawonTheme.warningAmber : .secondary))
                            }

                            Spacer()

                            Text("\(entry.affectedRows) rows • \(entry.durationMs) ms")
                                .font(.system(size: 10.5, design: .monospaced))
                                .foregroundStyle(.secondary)

                            Text(entry.createdAt)
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundStyle(.tertiary)
                        }

                        Text(entry.summary)
                            .font(.system(size: 11.5, design: .monospaced))
                            .foregroundStyle(.primary.opacity(0.9))
                            .lineLimit(3)
                            .textSelection(.enabled)

                        if let err = entry.error, !err.isEmpty {
                            Text(err)
                                .font(.system(size: 10.5, design: .monospaced))
                                .foregroundStyle(TawonTheme.prodRed)
                        }
                    }
                    .padding(.vertical, 4)
                }
                .listStyle(.inset)
            }
        }
        .frame(width: 860, height: 540)
        .task {
            await state.refreshAuditLog()
        }
    }

    private func statusTint(_ status: String) -> Color {
        switch status.lowercased() {
        case "ok": return TawonTheme.runGreen
        case "blocked": return TawonTheme.warningAmber
        default: return TawonTheme.prodRed
        }
    }

    private func exportJSON() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "tawon-audit-log.json"
        guard panel.runModal() == .OK, let url = panel.url else { return }
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        if let data = try? encoder.encode(filteredEntries) {
            try? data.write(to: url)
            state.statusMessage = "Exported \(filteredEntries.count) audit entries to \(url.lastPathComponent)"
        }
    }
}
