import Charts
import SwiftUI

/// Native macOS 26 Liquid Glass SQL Query Profiler & A/B Latency Benchmark sheet.
public struct QueryBenchmarkSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var connectionID: String
    @LocalState private var database: String
    @LocalState private var primarySQL: String
    @LocalState private var compareSQL: String = ""
    @LocalState private var enableCompare: Bool = false
    @LocalState private var iterations: Int = 10
    @LocalState private var warmup: Int = 1
    @LocalState private var isRunning: Bool = false
    @LocalState private var result: BenchmarkResult?
    @LocalState private var errorMessage: String?

    public init(state: AppState) {
        self.state = state
        let activeConnID = state.activeTab?.connectionId ?? state.selectedConnectionID ?? state.connections.first?.id ?? ""
        let conn = state.connection(for: activeConnID)
        _connectionID = State(initialValue: activeConnID)
        _database = State(initialValue: state.activeTab?.database ?? conn?.database ?? "main")
        _primarySQL = State(initialValue: state.activeTab?.sqlText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty == false
            ? (state.activeTab?.sqlText ?? "")
            : "SELECT 1;")
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Image(systemName: "speedometer")
                    .font(.system(size: 16, weight: .semibold))
                    .foregroundStyle(TawonTheme.explainCyan)
                Text("SQL Query Profiler & A/B Benchmark")
                    .font(.headline)
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.glass)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    // Controls Row
                    HStack(spacing: 10) {
                        Picker("Connection", selection: $connectionID) {
                            ForEach(state.connections) { c in
                                Text(c.name).tag(c.id)
                            }
                        }
                        .frame(width: 220)

                        TextField("Database", text: $database)
                            .textFieldStyle(.roundedBorder)
                            .frame(width: 130)

                        Picker("Runs", selection: $iterations) {
                            Text("3x").tag(3)
                            Text("5x").tag(5)
                            Text("10x").tag(10)
                            Text("25x").tag(25)
                        }
                        .frame(width: 110)

                        Picker("Warmup", selection: $warmup) {
                            Text("0").tag(0)
                            Text("1").tag(1)
                            Text("2").tag(2)
                        }
                        .frame(width: 110)

                        Toggle("A/B Compare", isOn: $enableCompare)
                            .toggleStyle(.checkbox)

                        Spacer()

                        Button {
                            Task { await runBenchmark() }
                        } label: {
                            if isRunning {
                                ProgressView().controlSize(.small)
                            } else {
                                Label("Run Benchmark", systemImage: "play.fill")
                            }
                        }
                        .buttonStyle(.glassProminent)
                        .disabled(isRunning || connectionID.isEmpty || primarySQL.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    }

                    // SQL Editors
                    HStack(spacing: 12) {
                        VStack(alignment: .leading, spacing: 4) {
                            Text("QUERY A (PRIMARY)")
                                .font(.caption.bold())
                                .foregroundStyle(TawonTheme.accentBlue)
                            TextEditor(text: $primarySQL)
                                .font(.system(size: 12, design: .monospaced))
                                .frame(height: 110)
                                .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(TawonTheme.cardStroke))
                        }

                        if enableCompare {
                            VStack(alignment: .leading, spacing: 4) {
                                Text("QUERY B (CANDIDATE)")
                                    .font(.caption.bold())
                                    .foregroundStyle(TawonTheme.runGreen)
                                TextEditor(text: $compareSQL)
                                    .font(.system(size: 12, design: .monospaced))
                                    .frame(height: 110)
                                    .overlay(RoundedRectangle(cornerRadius: 8).strokeBorder(TawonTheme.cardStroke))
                            }
                        }
                    }

                    if let err = errorMessage {
                        HStack {
                            Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                            Text(err).font(.caption.monospaced())
                            Spacer()
                        }
                        .padding(10)
                        .background(TawonTheme.prodRed.opacity(0.14), in: RoundedRectangle(cornerRadius: 8))
                    }

                    if let res = result {
                        if let pct = res.speedupPercent, let winner = res.winner {
                            HStack(spacing: 8) {
                                Image(systemName: "trophy.fill")
                                    .foregroundStyle(winner == "B" ? TawonTheme.runGreen : (winner == "A" ? TawonTheme.accentBlue : .secondary))
                                Text(speedupSummary(pct: pct, winner: winner))
                                    .font(.system(size: 12.5, weight: .semibold))
                                Spacer()
                            }
                            .padding(10)
                            .glassEffect(.regular.tint((winner == "B" ? TawonTheme.runGreen : TawonTheme.accentBlue).opacity(0.2)), in: RoundedRectangle(cornerRadius: 10))
                        }

                        // Latency Summary Cards
                        statsRow(label: "Query A", tint: TawonTheme.accentBlue, stats: res.primary)
                        if let comp = res.comparison {
                            statsRow(label: "Query B", tint: TawonTheme.runGreen, stats: comp)
                        }

                        // Native Swift Charts Per-Iteration Chart
                        VStack(alignment: .leading, spacing: 6) {
                            Text("PER-ITERATION LATENCY (ms)")
                                .font(.caption.bold())
                                .foregroundStyle(.secondary)
                            Chart {
                                ForEach(Array(res.primary.runsMs.enumerated()), id: \.offset) { idx, ms in
                                    BarMark(
                                        x: .value("Run", "#\(idx + 1)"),
                                        y: .value("ms", ms)
                                    )
                                    .foregroundStyle(by: .value("Series", "Query A"))
                                    .position(by: .value("Series", "Query A"))
                                }
                                if let comp = res.comparison {
                                    ForEach(Array(comp.runsMs.enumerated()), id: \.offset) { idx, ms in
                                        BarMark(
                                            x: .value("Run", "#\(idx + 1)"),
                                            y: .value("ms", ms)
                                        )
                                        .foregroundStyle(by: .value("Series", "Query B"))
                                        .position(by: .value("Series", "Query B"))
                                    }
                                }
                            }
                            .chartForegroundStyleScale([
                                "Query A": TawonTheme.accentBlue,
                                "Query B": TawonTheme.runGreen,
                            ])
                            .frame(height: 180)
                            .padding(10)
                            .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 10))
                        }
                    }
                }
                .padding(16)
            }
        }
        .frame(width: 840, height: 600)
    }

    private func statsRow(label: String, tint: Color, stats: BenchmarkStats) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack {
                Circle().fill(tint).frame(width: 8, height: 8)
                Text("\(label) • \(stats.rowCount) rows × \(stats.iterations) runs")
                    .font(.system(size: 11.5, weight: .semibold))
            }
            HStack(spacing: 8) {
                metricCard("MIN", String(format: "%.2f ms", stats.minMs))
                metricCard("AVG", String(format: "%.2f ms", stats.avgMs))
                metricCard("P50", String(format: "%.2f ms", stats.p50Ms))
                metricCard("P95", String(format: "%.2f ms", stats.p95Ms))
                metricCard("MAX", String(format: "%.2f ms", stats.maxMs))
                metricCard("TOTAL", String(format: "%.2f ms", stats.totalMs))
            }
        }
    }

    private func metricCard(_ title: String, _ value: String) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(title).font(.system(size: 9.5, weight: .semibold)).foregroundStyle(.secondary)
            Text(value).font(.system(size: 13.5, weight: .semibold, design: .monospaced))
        }
        .padding(.horizontal, 10)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .glassEffect(.regular, in: RoundedRectangle(cornerRadius: 10))
    }

    private func speedupSummary(pct: Double, winner: String) -> String {
        switch winner {
        case "B":
            return String(format: "Query B is %.1f%% faster than Query A on average.", pct)
        case "A":
            return String(format: "Query A is %.1f%% faster than Query B on average.", abs(pct))
        default:
            return String(format: "Query A and Query B performed within 2%% (%.1f%% delta).", pct)
        }
    }

    private func runBenchmark() async {
        isRunning = true
        errorMessage = nil
        defer { isRunning = false }
        do {
            result = try await state.benchmarkQuery(BenchmarkRequest(
                connectionId: connectionID,
                database: database,
                schema: nil,
                sql: primarySQL,
                compareSql: enableCompare ? compareSQL : nil,
                iterations: iterations,
                warmup: warmup,
                limit: 1000
            ))
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
