import SwiftUI

/// Native macOS 26 Liquid Glass interactive ER Diagram canvas.
public struct ERDiagramView: View {
    @Bindable public var state: AppState
    @Bindable public var tab: WorkspaceTab

    @LocalState private var nodePositions: [String: CGPoint] = [:]
    @LocalState private var dragOffsets: [String: CGSize] = [:]
    @LocalState private var zoom: CGFloat = 1.0

    private let cardWidth: CGFloat = 230

    public init(state: AppState, tab: WorkspaceTab) {
        self.state = state
        self.tab = tab
    }

    public var body: some View {
        VStack(spacing: 8) {
            // Floating Liquid Glass ER toolbar
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "point.3.connected.trianglepath.dotted")
                        .foregroundStyle(TawonTheme.explainCyan)
                    Text("ER Diagram")
                        .font(.system(size: 12, weight: .semibold))
                    if let er = tab.erDiagram {
                        Text("• \(er.nodes.count) tables • \(er.edges.count) FKs")
                            .font(.system(size: 11.5))
                            .foregroundStyle(.secondary)
                    }
                }
                .padding(.horizontal, 12)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                Spacer()

                GlassEffectContainer(spacing: 4) {
                    HStack(spacing: 4) {
                        Button {
                            zoom = max(0.45, zoom - 0.15)
                        } label: {
                            Image(systemName: "minus.magnifyingglass")
                                .frame(width: 26, height: 24)
                        }
                        .buttonStyle(.plain)

                        Text("\(Int(zoom * 100))%")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                            .frame(width: 40)

                        Button {
                            zoom = min(1.8, zoom + 0.15)
                        } label: {
                            Image(systemName: "plus.magnifyingglass")
                                .frame(width: 26, height: 24)
                        }
                        .buttonStyle(.plain)

                        Divider().frame(height: 12)

                        Button("Reset") {
                            zoom = 1.0
                            nodePositions.removeAll()
                        }
                        .buttonStyle(.plain)
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(TawonTheme.accentBlue)
                        .padding(.horizontal, 6)
                    }
                    .padding(.horizontal, 6)
                    .frame(height: 28)
                    .glassEffect(.regular, in: .capsule)
                }
            }
            .frame(height: 30)

            Group {
                if tab.isRunning {
                    ProgressView("Generating ER diagram…")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else if let er = tab.erDiagram {
                    if er.nodes.isEmpty {
                        Text("No tables found in this database.")
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else {
                        ScrollView([.horizontal, .vertical]) {
                            ZStack(alignment: .topLeading) {
                                DotGridBackground()

                                Canvas { context, _ in
                                    for edge in er.edges {
                                        guard let srcNode = er.nodes.first(where: { $0.table == edge.sourceTable }),
                                              let dstNode = er.nodes.first(where: { $0.table == edge.targetTable }) else {
                                            continue
                                        }
                                        let p1 = centerOf(srcNode)
                                        let p2 = centerOf(dstNode)

                                        var path = Path()
                                        let midX = (p1.x + p2.x) / 2
                                        path.move(to: p1)
                                        path.addCurve(
                                            to: p2,
                                            control1: CGPoint(x: midX, y: p1.y),
                                            control2: CGPoint(x: midX, y: p2.y)
                                        )
                                        context.stroke(path, with: .color(TawonTheme.explainCyan.opacity(0.7)), lineWidth: 1.8)

                                        let targetDot = Path(ellipseIn: CGRect(x: p2.x - 4, y: p2.y - 4, width: 8, height: 8))
                                        context.fill(targetDot, with: .color(TawonTheme.warningAmber))

                                        let srcDot = Path(ellipseIn: CGRect(x: p1.x - 3.5, y: p1.y - 3.5, width: 7, height: 7))
                                        context.fill(srcDot, with: .color(TawonTheme.explainCyan))
                                    }
                                }
                                .allowsHitTesting(false)

                                ForEach(er.nodes) { node in
                                    let pos = positionFor(node)
                                    let fkCols = Set(er.edges.filter { $0.sourceTable == node.table }.flatMap { $0.sourceColumns ?? [] })
                                    ERTableCard(node: node, fkColumns: fkCols, width: cardWidth) {
                                        if let cid = tab.connectionId {
                                            Task {
                                                await state.openTableDataTab(
                                                    connectionId: cid,
                                                    database: tab.database ?? "",
                                                    schema: node.schema ?? "",
                                                    table: node.table
                                                )
                                            }
                                        }
                                    }
                                    .position(x: pos.x + cardWidth / 2, y: pos.y + estimatedHeight(node) / 2)
                                    .gesture(
                                        DragGesture()
                                            .onChanged { value in
                                                dragOffsets[node.id] = CGSize(
                                                    width: value.translation.width / zoom,
                                                    height: value.translation.height / zoom
                                                )
                                            }
                                            .onEnded { value in
                                                let base = nodePositions[node.id] ?? CGPoint(x: node.x, y: node.y)
                                                nodePositions[node.id] = CGPoint(
                                                    x: max(20, base.x + value.translation.width / zoom),
                                                    y: max(20, base.y + value.translation.height / zoom)
                                                )
                                                dragOffsets[node.id] = .zero
                                            }
                                    )
                                }
                            }
                            .frame(width: canvasSize(er).width, height: canvasSize(er).height, alignment: .topLeading)
                            .scaleEffect(zoom, anchor: .topLeading)
                        }
                    }
                } else if let err = tab.errorMessage {
                    Text(err).foregroundStyle(TawonTheme.prodRed).padding()
                }
            }
            .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
            )
        }
    }

    private func positionFor(_ node: ERTableNode) -> CGPoint {
        let base = nodePositions[node.id] ?? CGPoint(x: node.x, y: node.y)
        let delta = dragOffsets[node.id] ?? .zero
        return CGPoint(x: base.x + delta.width, y: base.y + delta.height)
    }

    private func estimatedHeight(_ node: ERTableNode) -> CGFloat {
        32 + CGFloat(min(node.columns.count, 16)) * 20 + 10
    }

    private func centerOf(_ node: ERTableNode) -> CGPoint {
        let pos = positionFor(node)
        return CGPoint(x: pos.x + cardWidth / 2, y: pos.y + estimatedHeight(node) / 2)
    }

    private func canvasSize(_ er: ERDiagram) -> CGSize {
        var maxX: CGFloat = 1100
        var maxY: CGFloat = 760
        for node in er.nodes {
            let p = positionFor(node)
            maxX = max(maxX, p.x + cardWidth + 140)
            maxY = max(maxY, p.y + estimatedHeight(node) + 140)
        }
        return CGSize(width: maxX, height: maxY)
    }
}

private struct ERTableCard: View {
    let node: ERTableNode
    let fkColumns: Set<String>
    let width: CGFloat
    let onDoubleClick: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 6) {
                Image(systemName: "tablecells")
                    .font(.system(size: 11))
                    .foregroundStyle(TawonTheme.runGreen)
                Text(node.table)
                    .font(.system(size: 12, weight: .semibold))
                    .lineLimit(1)
                Spacer()
                Text("\(node.columns.count)")
                    .font(.system(size: 10, design: .monospaced))
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 10)
            .frame(height: 28)
            .background(Color.primary.opacity(0.05))

            Divider()

            VStack(alignment: .leading, spacing: 2) {
                ForEach(node.columns.prefix(16)) { col in
                    HStack(spacing: 5) {
                        if col.primaryKey {
                            Image(systemName: "key.fill")
                                .font(.system(size: 9))
                                .foregroundStyle(TawonTheme.warningAmber)
                                .frame(width: 12)
                        } else if fkColumns.contains(col.name) {
                            Image(systemName: "link")
                                .font(.system(size: 9))
                                .foregroundStyle(TawonTheme.explainCyan)
                                .frame(width: 12)
                        } else {
                            Color.clear.frame(width: 12, height: 1)
                        }
                        Text(col.name)
                            .font(.system(size: 11, design: .monospaced))
                            .lineLimit(1)
                        Spacer()
                        Text(col.dataType)
                            .font(.system(size: 10, design: .monospaced))
                            .foregroundStyle(TawonTheme.accentBlue)
                            .lineLimit(1)
                    }
                    .frame(height: 18)
                }
            }
            .padding(.horizontal, 8)
            .padding(.vertical, 6)
        }
        .frame(width: width)
        .glassEffect(.regular.interactive(), in: RoundedRectangle(cornerRadius: 12, style: .continuous))
        .onTapGesture(count: 2, perform: onDoubleClick)
    }
}

private struct DotGridBackground: View {
    var body: some View {
        Canvas { context, size in
            let step: CGFloat = 24
            var x: CGFloat = 12
            while x < size.width {
                var y: CGFloat = 12
                while y < size.height {
                    let dot = Path(ellipseIn: CGRect(x: x, y: y, width: 1.4, height: 1.4))
                    context.fill(dot, with: .color(Color.primary.opacity(0.08)))
                    y += step
                }
                x += step
            }
        }
    }
}
