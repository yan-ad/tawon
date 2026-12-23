import AppKit
import Charts
import SwiftUI

/// Pure native Swift Charts visualization of any SQL QueryResult with numeric columns.
public struct ResultChartView: View {
    public let result: QueryResult
    public let title: String

    enum ChartStyleKind: String, CaseIterable, Identifiable {
        case bar = "Bar"
        case line = "Line"
        case area = "Area"
        case donut = "Donut"
        var id: String { rawValue }
    }

    struct DataPoint: Identifiable {
        let id: Int
        let label: String
        let value: Double
    }

    @LocalState private var style: ChartStyleKind = .bar
    @LocalState private var xColumnIndex: Int
    @LocalState private var yColumnIndex: Int

    public init(result: QueryResult, title: String) {
        self.result = result
        self.title = title

        let numericIndices = Self.numericColumnIndices(in: result)
        let firstNumeric = numericIndices.first ?? 0
        let firstLabel = result.columns.indices.first(where: { $0 != firstNumeric }) ?? 0
        _xColumnIndex = State(initialValue: firstLabel)
        _yColumnIndex = State(initialValue: firstNumeric)
    }

    public static func numericColumnIndices(in result: QueryResult) -> [Int] {
        guard !result.rows.isEmpty else { return [] }
        return result.columns.indices.filter { colIdx in
            result.rows.prefix(50).contains { row in
                guard colIdx < row.count else { return false }
                let cell = row[colIdx]
                if cell.kind == .int || cell.kind == .float { return true }
                return Double(cell.display.trimmingCharacters(in: .whitespaces)) != nil
            }
        }
    }

    private var numericColumns: [Int] {
        Self.numericColumnIndices(in: result)
    }

    private var points: [DataPoint] {
        guard !result.columns.isEmpty,
              xColumnIndex < result.columns.count,
              yColumnIndex < result.columns.count else { return [] }
        var out: [DataPoint] = []
        for (idx, row) in result.rows.prefix(50).enumerated() {
            guard xColumnIndex < row.count, yColumnIndex < row.count else { continue }
            let rawY = row[yColumnIndex].display.trimmingCharacters(in: .whitespaces)
            guard let yVal = Double(rawY) else { continue }
            let xRaw = row[xColumnIndex].display
            let label = xRaw.isEmpty ? "#\(idx + 1)" : xRaw
            out.append(DataPoint(id: idx, label: label, value: yVal))
        }
        return out
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Picker("", selection: $style) {
                    ForEach(ChartStyleKind.allCases) { s in
                        Text(s.rawValue).tag(s)
                    }
                }
                .pickerStyle(.segmented)
                .frame(width: 240)
                .controlSize(.small)

                if !result.columns.isEmpty {
                    HStack(spacing: 4) {
                        Text("X:").font(.caption.bold()).foregroundStyle(.secondary)
                        Picker("", selection: $xColumnIndex) {
                            ForEach(Array(result.columns.enumerated()), id: \.offset) { idx, col in
                                Text(col.name).tag(idx)
                            }
                        }
                        .labelsHidden()
                        .frame(width: 120)
                        .controlSize(.small)
                    }

                    HStack(spacing: 4) {
                        Text("Y:").font(.caption.bold()).foregroundStyle(.secondary)
                        Picker("", selection: $yColumnIndex) {
                            ForEach(numericColumns, id: \.self) { idx in
                                Text(result.columns[idx].name).tag(idx)
                            }
                        }
                        .labelsHidden()
                        .frame(width: 120)
                        .controlSize(.small)
                    }
                }

                Spacer()

                if result.rows.count > 50 {
                    Text("Showing top 50 of \(result.rows.count) rows")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }

                Button {
                    exportChartPNG()
                } label: {
                    Label("Save PNG", systemImage: "photo")
                        .font(.system(size: 11, weight: .medium))
                }
                .buttonStyle(.bordered)
                .controlSize(.mini)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.bar)

            Divider()

            if points.isEmpty {
                VStack(spacing: 8) {
                    Image(systemName: "chart.bar.xaxis")
                        .font(.system(size: 28, weight: .light))
                        .foregroundStyle(.secondary)
                    Text("No numeric data points available for the selected Y column.")
                        .font(.system(size: 12))
                        .foregroundStyle(.secondary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(TawonTheme.canvasBg)
            } else {
                chartCanvas
                    .padding(16)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(TawonTheme.canvasBg)
            }
        }
    }

    @ViewBuilder
    private var chartCanvas: some View {
        let yName = yColumnIndex < result.columns.count ? result.columns[yColumnIndex].name : "Value"
        switch style {
        case .bar:
            Chart(points) { pt in
                BarMark(
                    x: .value("Category", pt.label),
                    y: .value(yName, pt.value)
                )
                .foregroundStyle(TawonTheme.accentBlue.gradient)
                .cornerRadius(4)
            }
        case .line:
            Chart(points) { pt in
                LineMark(
                    x: .value("Category", pt.label),
                    y: .value(yName, pt.value)
                )
                .foregroundStyle(TawonTheme.explainCyan)
                .interpolationMethod(.catmullRom)
                PointMark(
                    x: .value("Category", pt.label),
                    y: .value(yName, pt.value)
                )
                .foregroundStyle(TawonTheme.accentBlue)
            }
        case .area:
            Chart(points) { pt in
                AreaMark(
                    x: .value("Category", pt.label),
                    y: .value(yName, pt.value)
                )
                .foregroundStyle(TawonTheme.runGreen.opacity(0.35).gradient)
                .interpolationMethod(.catmullRom)
                LineMark(
                    x: .value("Category", pt.label),
                    y: .value(yName, pt.value)
                )
                .foregroundStyle(TawonTheme.runGreen)
                .interpolationMethod(.catmullRom)
            }
        case .donut:
            Chart(points) { pt in
                SectorMark(
                    angle: .value(yName, max(0, pt.value)),
                    innerRadius: .ratio(0.55),
                    angularInset: 1.5
                )
                .cornerRadius(4)
                .foregroundStyle(by: .value("Category", pt.label))
            }
        }
    }

    private func exportChartPNG() {
        let panel = NSSavePanel()
        panel.nameFieldStringValue = "\(title)-chart.png"
        guard panel.runModal() == .OK, let url = panel.url else { return }

        let renderedView = VStack(alignment: .leading, spacing: 8) {
            Text(title).font(.headline)
            chartCanvas
        }
        .padding(20)
        .frame(width: 900, height: 500)
        .background(Color(nsColor: .windowBackgroundColor))

        let renderer = ImageRenderer(content: renderedView)
        renderer.scale = 2.0
        if let nsImage = renderer.nsImage,
           let tiff = nsImage.tiffRepresentation,
           let rep = NSBitmapImageRep(data: tiff),
           let png = rep.representation(using: .png, properties: [:]) {
            try? png.write(to: url)
        }
    }
}
