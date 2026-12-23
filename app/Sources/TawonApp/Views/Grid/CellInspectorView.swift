import AppKit
import SwiftUI

public struct CellInspectorView: View {
    public let column: ColumnMeta
    public let cell: CellValue
    public let columnCells: [CellValue]
    public let onClose: () -> Void

    public init(column: ColumnMeta, cell: CellValue, columnCells: [CellValue] = [], onClose: @escaping () -> Void) {
        self.column = column
        self.cell = cell
        self.columnCells = columnCells
        self.onClose = onClose
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text(column.name)
                        .font(.headline)
                    Text("\(column.dataType) • \(cell.kind.rawValue.uppercased())")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(formattedContent, forType: .string)
                } label: {
                    Label("Copy", systemImage: "doc.on.doc")
                }
                .buttonStyle(.borderless)
                .controlSize(.small)

                Button(action: onClose) {
                    Image(systemName: "xmark")
                }
                .buttonStyle(.borderless)
                .controlSize(.small)
            }
            .padding(10)

            Divider()

            ScrollView {
                Text(formattedContent)
                    .font(.system(size: 12.5, design: .monospaced))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(10)
            }

            if !columnCells.isEmpty {
                Divider()
                columnStatsSection
            }
        }
        .background(.background)
    }

    private var columnStatsSection: some View {
        let nonNull = columnCells.filter { $0.kind != .null }
        let nullCount = columnCells.count - nonNull.count
        let distinctCount = Set(nonNull.map(\.display)).count
        let nums = nonNull.compactMap { Double($0.display.trimmingCharacters(in: .whitespaces)) }

        return VStack(alignment: .leading, spacing: 5) {
            Text("COLUMN STATS (\(columnCells.count) ROWS)")
                .font(.system(size: 9.5, weight: .bold))
                .foregroundStyle(.secondary)
            HStack {
                statPill("Non-Null", "\(nonNull.count)")
                statPill("Nulls", "\(nullCount)")
                statPill("Distinct", "\(distinctCount)")
            }
            if !nums.isEmpty, let lo = nums.min(), let hi = nums.max() {
                let sum = nums.reduce(0, +)
                let avg = sum / Double(nums.count)
                HStack {
                    statPill("Min", formatStatNum(lo))
                    statPill("Max", formatStatNum(hi))
                }
                HStack {
                    statPill("Avg", formatStatNum(avg))
                    statPill("Sum", formatStatNum(sum))
                }
            }
        }
        .padding(10)
        .background(.bar)
    }

    private func statPill(_ label: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 1) {
            Text(label).font(.system(size: 9, weight: .medium)).foregroundStyle(.secondary)
            Text(value).font(.system(size: 11, weight: .semibold, design: .monospaced))
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func formatStatNum(_ v: Double) -> String {
        if v.rounded() == v && abs(v) < 1e12 {
            return String(format: "%.0f", v)
        }
        return String(format: "%.2f", v)
    }

    private var formattedContent: String {
        if cell.kind == .json,
           let data = cell.display.data(using: .utf8),
           let obj = try? JSONSerialization.jsonObject(with: data),
           let pretty = try? JSONSerialization.data(withJSONObject: obj, options: [.prettyPrinted, .sortedKeys]),
           let str = String(data: pretty, encoding: .utf8) {
            return str
        }
        return cell.display
    }
}
