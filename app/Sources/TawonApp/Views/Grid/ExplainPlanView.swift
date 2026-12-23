import SwiftUI

/// Adaptive Visual Explain Query Plan tree view.
public struct ExplainPlanView: View {
    public let plan: ExplainResult
    @LocalState private var showRaw: Bool = false

    public init(plan: ExplainResult) {
        self.plan = plan
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: 10) {
                Image(systemName: "point.3.connected.trianglepath.dotted")
                    .foregroundStyle(TawonTheme.explainCyan)
                Text("Execution Plan (\(plan.engine.rawValue.uppercased()))")
                    .font(.system(size: 11.5, weight: .semibold))
                Text("\(plan.durationMs) ms")
                    .font(.system(size: 11, design: .monospaced))
                    .foregroundStyle(.secondary)
                Spacer()
                Picker("", selection: $showRaw) {
                    Text("Visual Tree").tag(false)
                    Text("Raw Output").tag(true)
                }
                .pickerStyle(.segmented)
                .frame(width: 180)
                .controlSize(.small)
            }
            .padding(.horizontal, 10)
            .frame(height: 32)
            .background(.bar)

            Divider()

            if showRaw {
                ScrollView {
                    Text(plan.rawText)
                        .font(.system(size: 12, design: .monospaced))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .padding(12)
                }
                .background(TawonTheme.canvasBg)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 8) {
                        ForEach(plan.nodes) { node in
                            ExplainNodeRow(node: node, depth: 0)
                        }
                    }
                    .padding(12)
                }
                .background(TawonTheme.canvasBg)
            }
        }
    }
}

private struct ExplainNodeRow: View {
    let node: ExplainNode
    let depth: Int

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 8) {
                Text(node.operation)
                    .font(.system(size: 11, weight: .bold, design: .monospaced))
                    .padding(.horizontal, 7)
                    .padding(.vertical, 2)
                    .background(opColor.opacity(0.18), in: Capsule())
                    .foregroundStyle(opColor)

                if let target = node.target, !target.isEmpty {
                    Text(target)
                        .font(.system(size: 12, weight: .medium, design: .monospaced))
                }

                if let detail = node.detail, !detail.isEmpty, detail != node.target {
                    Text(detail)
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                }

                Spacer()

                if let rows = node.rows {
                    Text("rows: \(rows)")
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundStyle(.secondary)
                }
                if let cost = node.cost {
                    Text(String(format: "cost: %.1f", cost))
                        .font(.system(size: 10.5, design: .monospaced))
                        .foregroundStyle(TawonTheme.warningAmber)
                }
            }
            .padding(.horizontal, 10)
            .padding(.vertical, 7)
            .glassEffect(.regular, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
            .padding(.leading, CGFloat(depth * 22))

            if let children = node.children {
                ForEach(children) { child in
                    ExplainNodeRow(node: child, depth: depth + 1)
                }
            }
        }
    }

    private var opColor: Color {
        let u = node.operation.uppercased()
        if u.contains("SCAN") && !u.contains("INDEX") { return TawonTheme.warningAmber }
        if u.contains("INDEX") || u.contains("SEARCH") { return TawonTheme.runGreen }
        if u.contains("JOIN") { return TawonTheme.explainCyan }
        return TawonTheme.accentBlue
    }
}
