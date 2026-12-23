import SwiftUI

/// Interactive native macOS 26 Column & Field Lineage Analyzer sheet.
public struct FieldLineageSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var sqlInput: String
    @LocalState private var graph: LineageGraph?
    @LocalState private var selectedKey: String? = nil // "nodeID|col"
    @LocalState private var isAnalyzing: Bool = false
    @LocalState private var errorMessage: String?

    public init(state: AppState, initialSQL: String) {
        self.state = state
        _sqlInput = State(initialValue: initialSQL)
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Column & Field Lineage", systemImage: "arrow.triangle.branch")
                    .font(.headline)
                if let target = graph?.targetObject, !target.isEmpty {
                    Text("Target: \(target)")
                        .font(.system(size: 11, weight: .semibold, design: .monospaced))
                        .padding(.horizontal, 8)
                        .padding(.vertical, 3)
                        .background(TawonTheme.accentBlue.opacity(0.18), in: Capsule())
                        .foregroundStyle(TawonTheme.accentBlue)
                }
                Spacer()
                if selectedKey != nil {
                    Button("Clear Selection") { selectedKey = nil }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                }
                Button {
                    Task { await runAnalysis() }
                } label: {
                    if isAnalyzing {
                        ProgressView().controlSize(.small)
                    } else {
                        Label("Analyze SQL", systemImage: "play.fill")
                    }
                }
                .buttonStyle(.borderedProminent)
                .controlSize(.small)
                .disabled(isAnalyzing || sqlInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)

                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            VStack(spacing: 0) {
                // Compact editable SQL box
                TextEditor(text: $sqlInput)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(height: 92)
                    .padding(6)
                    .background(TawonTheme.canvasBg)

                Divider()

                if let err = errorMessage {
                    HStack {
                        Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                        Text(err).font(.caption.monospaced())
                        Spacer()
                    }
                    .padding(10)
                    .background(TawonTheme.prodRed.opacity(0.1))
                }

                if let g = graph, !g.nodes.isEmpty {
                    VSplitView {
                        stageFlowView(graph: g)
                            .frame(minHeight: 240)

                        edgeTableView(graph: g)
                            .frame(minHeight: 150)
                    }
                } else {
                    VStack(spacing: 8) {
                        Image(systemName: "arrow.triangle.branch")
                            .font(.system(size: 28, weight: .light))
                            .foregroundStyle(.secondary)
                        Text("Enter a SELECT, WITH CTE, INSERT…SELECT, or CREATE VIEW query to trace column lineage.")
                            .font(.system(size: 12.5))
                            .foregroundStyle(.secondary)
                    }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
        }
        .frame(width: 920, height: 640)
        .task {
            if !sqlInput.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                await runAnalysis()
            }
        }
    }

    private func stageFlowView(graph: LineageGraph) -> some View {
        let sources = graph.nodes.filter { $0.kind == "source_table" }
        let ctes = graph.nodes.filter { $0.kind == "cte" }
        let outputs = graph.nodes.filter { $0.kind == "target" || $0.kind == "output" }

        return ScrollView([.horizontal, .vertical]) {
            HStack(alignment: .top, spacing: 36) {
                if !sources.isEmpty {
                    stageColumn(title: "SOURCE TABLES", tint: TawonTheme.accentBlue, nodes: sources, graph: graph)
                }
                if !ctes.isEmpty {
                    Image(systemName: "arrow.right")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(.tertiary)
                        .padding(.top, 42)
                    stageColumn(title: "CTEs", tint: TawonTheme.warningAmber, nodes: ctes, graph: graph)
                }
                if !outputs.isEmpty {
                    Image(systemName: "arrow.right")
                        .font(.system(size: 16, weight: .semibold))
                        .foregroundStyle(.tertiary)
                        .padding(.top, 42)
                    stageColumn(title: "OUTPUT / TARGET", tint: TawonTheme.runGreen, nodes: outputs, graph: graph)
                }
            }
            .padding(18)
        }
        .background(TawonTheme.canvasBg)
    }

    private func stageColumn(title: String, tint: Color, nodes: [LineageNode], graph: LineageGraph) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(title)
                .font(.system(size: 10, weight: .bold))
                .foregroundStyle(.secondary)
                .padding(.leading, 4)

            ForEach(nodes) { node in
                VStack(alignment: .leading, spacing: 0) {
                    HStack(spacing: 6) {
                        Image(systemName: iconForKind(node.kind))
                            .font(.system(size: 11))
                            .foregroundStyle(tint)
                        Text(node.label)
                            .font(.system(size: 12.5, weight: .semibold, design: .monospaced))
                        Spacer()
                        Text("\(node.columns.count)")
                            .font(.system(size: 10, design: .monospaced))
                            .foregroundStyle(.tertiary)
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 7)
                    .background(tint.opacity(0.12))

                    Divider()

                    VStack(alignment: .leading, spacing: 2) {
                        ForEach(node.columns, id: \.self) { col in
                            let key = "\(node.id)|\(col)"
                            let highlighted = isHighlighted(nodeID: node.id, col: col, graph: graph)
                            let isExact = selectedKey == key
                            HStack(spacing: 6) {
                                Circle()
                                    .fill(highlighted ? tint : Color.secondary.opacity(0.35))
                                    .frame(width: 6, height: 6)
                                Text(col)
                                    .font(.system(size: 11.5, weight: isExact ? .semibold : .regular, design: .monospaced))
                                    .foregroundStyle(highlighted ? .primary : .secondary)
                                Spacer()
                            }
                            .padding(.horizontal, 10)
                            .padding(.vertical, 4)
                            .background(isExact ? tint.opacity(0.22) : (highlighted && selectedKey != nil ? tint.opacity(0.1) : Color.clear))
                            .contentShape(Rectangle())
                            .onTapGesture {
                                selectedKey = (selectedKey == key) ? nil : key
                            }
                        }
                    }
                    .padding(.vertical, 4)
                }
                .frame(width: 235)
                .background(TawonTheme.muted.opacity(0.4), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                .overlay(
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .strokeBorder(tint.opacity(0.35), lineWidth: 1)
                )
            }
        }
    }

    private func edgeTableView(graph: LineageGraph) -> some View {
        let edges = filteredEdges(graph: graph)
        return VStack(alignment: .leading, spacing: 0) {
            HStack {
                Text("COLUMN DEPENDENCIES (\(edges.count))")
                    .font(.system(size: 10.5, weight: .bold))
                    .foregroundStyle(.secondary)
                Spacer()
                Text("Click any column card above to trace upstream & downstream flow")
                    .font(.caption)
                    .foregroundStyle(.tertiary)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 7)
            .background(.bar)

            Divider()

            List(edges) { edge in
                HStack(spacing: 10) {
                    Text("\(shortLabel(edge.sourceNode, in: graph)).\(edge.sourceColumn)")
                        .font(.system(size: 11.5, design: .monospaced))
                        .foregroundStyle(TawonTheme.accentBlue)
                    Image(systemName: "arrow.right")
                        .font(.system(size: 10))
                        .foregroundStyle(.secondary)
                    Text("\(shortLabel(edge.targetNode, in: graph)).\(edge.targetColumn)")
                        .font(.system(size: 11.5, weight: .semibold, design: .monospaced))
                        .foregroundStyle(TawonTheme.runGreen)
                    Spacer()
                    Text(edge.transform.uppercased())
                        .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                        .padding(.horizontal, 6)
                        .padding(.vertical, 2)
                        .background(transformColor(edge.transform).opacity(0.18), in: Capsule())
                        .foregroundStyle(transformColor(edge.transform))
                    Text(edge.expression)
                        .font(.system(size: 11, design: .monospaced))
                        .foregroundStyle(.secondary)
                        .lineLimit(1)
                        .frame(maxWidth: 260, alignment: .trailing)
                }
            }
        }
    }

    private func isHighlighted(nodeID: String, col: String, graph: LineageGraph) -> Bool {
        guard let selectedKey else { return true }
        let key = "\(nodeID)|\(col)"
        if key == selectedKey { return true }
        let parts = selectedKey.split(separator: "|", maxSplits: 1).map(String.init)
        guard parts.count == 2 else { return false }
        let selNode = parts[0], selCol = parts[1]
        return graph.edges.contains { e in
            (e.sourceNode == selNode && e.sourceColumn == selCol && e.targetNode == nodeID && e.targetColumn == col)
                || (e.targetNode == selNode && e.targetColumn == selCol && e.sourceNode == nodeID && e.sourceColumn == col)
        }
    }

    private func filteredEdges(graph: LineageGraph) -> [LineageEdge] {
        guard let selectedKey else { return graph.edges }
        let parts = selectedKey.split(separator: "|", maxSplits: 1).map(String.init)
        guard parts.count == 2 else { return graph.edges }
        let selNode = parts[0], selCol = parts[1]
        return graph.edges.filter {
            ($0.sourceNode == selNode && $0.sourceColumn == selCol)
                || ($0.targetNode == selNode && $0.targetColumn == selCol)
        }
    }

    private func shortLabel(_ nodeID: String, in graph: LineageGraph) -> String {
        graph.nodes.first(where: { $0.id == nodeID })?.label ?? nodeID
    }

    private func iconForKind(_ kind: String) -> String {
        switch kind {
        case "source_table": return "tablecells"
        case "cte": return "square.stack.3d.up"
        case "target": return "cylinder.split.1x2"
        default: return "list.bullet.rectangle"
        }
    }

    private func transformColor(_ transform: String) -> Color {
        switch transform {
        case "aggregate": return TawonTheme.warningAmber
        case "expression": return TawonTheme.explainCyan
        case "alias": return TawonTheme.accentBlue
        default: return TawonTheme.runGreen
        }
    }

    private func runAnalysis() async {
        isAnalyzing = true
        errorMessage = nil
        selectedKey = nil
        defer { isAnalyzing = false }
        do {
            graph = try await state.analyzeLineage(sql: sqlInput)
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
