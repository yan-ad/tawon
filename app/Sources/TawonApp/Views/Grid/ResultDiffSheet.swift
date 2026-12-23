import SwiftUI

/// Native macOS 26 Liquid Glass side-by-side Result Set Diff viewer comparing a pinned Baseline result vs Current result.
public struct ResultDiffSheet: View {
    public let baseline: QueryResult
    public let current: QueryResult
    @Environment(\.dismiss) private var dismiss

    struct RowComparison: Identifiable {
        let id: Int
        let status: String // "same" | "added" | "removed" | "modified"
        let cellDiffs: [(column: String, before: String, after: String, changed: Bool)]
    }

    public init(baseline: QueryResult, current: QueryResult) {
        self.baseline = baseline
        self.current = current
    }

    private var comparisons: [RowComparison] {
        let maxRows = max(baseline.rows.count, current.rows.count)
        let colCount = max(baseline.columns.count, current.columns.count)
        var out: [RowComparison] = []

        for r in 0..<min(maxRows, 500) {
            let hasBase = r < baseline.rows.count
            let hasCurr = r < current.rows.count
            var diffs: [(String, String, String, Bool)] = []
            var anyChanged = false

            for c in 0..<colCount {
                let colName = c < current.columns.count ? current.columns[c].name : (c < baseline.columns.count ? baseline.columns[c].name : "col_\(c)")
                let bVal = (hasBase && c < baseline.rows[r].count) ? baseline.rows[r][c].display : "—"
                let cVal = (hasCurr && c < current.rows[r].count) ? current.rows[r][c].display : "—"
                let changed = bVal != cVal
                if changed { anyChanged = true }
                diffs.append((colName, bVal, cVal, changed))
            }

            let status: String
            if hasBase && !hasCurr {
                status = "removed"
            } else if !hasBase && hasCurr {
                status = "added"
            } else if anyChanged {
                status = "modified"
            } else {
                status = "same"
            }
            out.append(RowComparison(id: r, status: status, cellDiffs: diffs))
        }
        return out
    }

    @LocalState private var showOnlyChanges: Bool = true

    private var visibleRows: [RowComparison] {
        showOnlyChanges ? comparisons.filter { $0.status != "same" } : comparisons
    }

    public var body: some View {
        let addedCount = comparisons.filter { $0.status == "added" }.count
        let removedCount = comparisons.filter { $0.status == "removed" }.count
        let modCount = comparisons.filter { $0.status == "modified" }.count

        VStack(spacing: 0) {
            HStack(spacing: 12) {
                Image(systemName: "arrow.left.arrow.right.square")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(TawonTheme.explainCyan)
                VStack(alignment: .leading, spacing: 2) {
                    Text("Result Set Diff (Baseline vs Current)")
                        .font(.headline)
                    Text("+\(addedCount) added  •  -\(removedCount) removed  •  ~\(modCount) modified  (Baseline: \(baseline.rowCount) rows, Current: \(current.rowCount) rows)")
                        .font(.caption.monospaced())
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Toggle("Only changes", isOn: $showOnlyChanges)
                    .toggleStyle(.checkbox)
                    .font(.caption)
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            if visibleRows.isEmpty {
                VStack(spacing: 8) {
                    Image(systemName: "checkmark.circle.fill")
                        .font(.system(size: 32))
                        .foregroundStyle(TawonTheme.runGreen)
                    Text("Result sets are identical!")
                        .font(.headline)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(visibleRows) { row in
                    VStack(alignment: .leading, spacing: 4) {
                        HStack(spacing: 8) {
                            Text("Row #\(row.id + 1)")
                                .font(.system(size: 11, weight: .bold, design: .monospaced))
                            Text(row.status.uppercased())
                                .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                .padding(.horizontal, 6)
                                .padding(.vertical, 1.5)
                                .background(statusColor(row.status).opacity(0.2), in: Capsule())
                                .foregroundStyle(statusColor(row.status))
                        }

                        ForEach(Array(row.cellDiffs.enumerated()), id: \.offset) { _, cell in
                            if !showOnlyChanges || cell.changed || row.status == "added" || row.status == "removed" {
                                HStack(spacing: 6) {
                                    Text(cell.column)
                                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                        .foregroundStyle(.secondary)
                                        .frame(width: 130, alignment: .leading)
                                    if row.status == "modified" && cell.changed {
                                        Text(cell.before)
                                            .font(.system(size: 11, design: .monospaced))
                                            .foregroundStyle(TawonTheme.prodRed)
                                            .strikethrough()
                                        Text("→").foregroundStyle(.tertiary)
                                        Text(cell.after)
                                            .font(.system(size: 11, weight: .semibold, design: .monospaced))
                                            .foregroundStyle(TawonTheme.runGreen)
                                    } else {
                                        Text(row.status == "removed" ? cell.before : cell.after)
                                            .font(.system(size: 11, design: .monospaced))
                                            .foregroundStyle(row.status == "removed" ? TawonTheme.prodRed : (row.status == "added" ? TawonTheme.runGreen : .primary))
                                    }
                                    Spacer()
                                }
                            }
                        }
                    }
                    .padding(.vertical, 4)
                }
                .listStyle(.inset)
            }
        }
        .frame(width: 780, height: 540)
    }

    private func statusColor(_ status: String) -> Color {
        switch status {
        case "added": return TawonTheme.runGreen
        case "removed": return TawonTheme.prodRed
        case "modified": return TawonTheme.warningAmber
        default: return .secondary
        }
    }
}
