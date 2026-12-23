import AppKit
import SwiftUI

/// Native macOS 26 Liquid Glass sheet managing Recurring Database Backups & Persistent Task History.
public struct BackupAndTasksSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    enum TabMode: String, CaseIterable, Identifiable {
        case schedules = "Backup Schedules"
        case tasks = "Task History"
        var id: String { rawValue }
    }

    @LocalState private var mode: TabMode = .schedules
    @LocalState private var newName: String = ""
    @LocalState private var newConnID: String
    @LocalState private var newDB: String = ""
    @LocalState private var newOutputDir: String = "~/Documents/Tawon Backups"
    @LocalState private var newIntervalMin: Int = 1440
    @LocalState private var newRetention: Int = 7
    @LocalState private var newGzip: Bool = true
    @LocalState private var isBusy: Bool = false
    @LocalState private var bannerMessage: String?
    @LocalState private var errorMessage: String?

    public init(state: AppState) {
        self.state = state
        let first = state.connections.first
        _newConnID = State(initialValue: first?.id ?? "")
        _newDB = State(initialValue: first?.database ?? "")
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Scheduled Backups & Tasks", systemImage: "clock.badge.checkmark")
                    .font(.headline)
                Spacer()
                Picker("", selection: $mode) {
                    ForEach(TabMode.allCases) { t in Text(t.rawValue).tag(t) }
                }
                .pickerStyle(.segmented)
                .frame(width: 320)
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            Group {
                switch mode {
                case .schedules: schedulesView
                case .tasks: tasksView
                }
            }

            if let msg = bannerMessage {
                HStack {
                    Image(systemName: "checkmark.circle.fill").foregroundStyle(TawonTheme.runGreen)
                    Text(msg).font(.caption)
                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(TawonTheme.runGreen.opacity(0.12))
            }
            if let err = errorMessage {
                HStack {
                    Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(TawonTheme.prodRed)
                    Text(err).font(.caption.monospaced())
                    Spacer()
                }
                .padding(.horizontal, 14)
                .padding(.vertical, 8)
                .background(TawonTheme.prodRed.opacity(0.12))
            }
        }
        .frame(width: 820, height: 560)
        .task {
            await state.refreshBackupSchedules()
            await state.refreshTaskHistory()
        }
    }

    private var schedulesView: some View {
        HSplitView {
            // Left: Existing Schedules
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    Text("CONFIGURED SCHEDULES (\(state.backupSchedules.count))")
                        .font(.system(size: 10.5, weight: .bold))
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button {
                        Task { await state.refreshBackupSchedules() }
                    } label: {
                        Image(systemName: "arrow.clockwise").font(.caption)
                    }
                    .buttonStyle(.plain)
                }
                .padding(10)
                .background(.bar)
                Divider()

                if state.backupSchedules.isEmpty {
                    Text("No backup schedules yet. Create one on the right to automate gzip SQL dumps with retention pruning.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .padding(16)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    List(state.backupSchedules) { sched in
                        VStack(alignment: .leading, spacing: 5) {
                            HStack {
                                Circle()
                                    .fill(sched.enabled ? TawonTheme.runGreen : Color.secondary.opacity(0.4))
                                    .frame(width: 7, height: 7)
                                Text(sched.name)
                                    .font(.system(size: 12.5, weight: .semibold))
                                Spacer()
                                Text("Every \(intervalLabel(sched.intervalMinutes)) • Keep \(sched.retentionCount)")
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundStyle(.secondary)
                            }
                            Text("\(state.connection(for: sched.connectionId)?.name ?? sched.connectionId) → \(sched.outputDir)")
                                .font(.system(size: 10.5, design: .monospaced))
                                .foregroundStyle(.secondary)
                                .lineLimit(1)
                            if let status = sched.lastStatus, !status.isEmpty {
                                Text("Last run: \(status)\(sched.lastError.map { " (\($0))" } ?? "")")
                                    .font(.caption2)
                                    .foregroundStyle(status == "completed" ? TawonTheme.runGreen : TawonTheme.prodRed)
                            }
                            HStack(spacing: 8) {
                                Button("Run Now") {
                                    Task { await triggerNow(sched) }
                                }
                                .buttonStyle(.borderedProminent)
                                .controlSize(.mini)
                                .disabled(isBusy)

                                Button(sched.enabled ? "Pause" : "Resume") {
                                    var updated = sched
                                    updated.enabled.toggle()
                                    Task {
                                        _ = try? await state.saveBackupSchedule(updated)
                                    }
                                }
                                .buttonStyle(.bordered)
                                .controlSize(.mini)

                                if let outPath = sched.lastOutputPath, !outPath.isEmpty {
                                    Button("Reveal File") {
                                        NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: outPath)])
                                    }
                                    .buttonStyle(.bordered)
                                    .controlSize(.mini)
                                }

                                Spacer()
                                Button(role: .destructive) {
                                    Task { await state.deleteBackupSchedule(id: sched.id) }
                                } label: {
                                    Image(systemName: "trash").font(.caption)
                                }
                                .buttonStyle(.plain)
                                .foregroundStyle(TawonTheme.prodRed)
                            }
                        }
                        .padding(.vertical, 4)
                    }
                }
            }
            .frame(minWidth: 420)

            // Right: New Schedule Form
            Form {
                Section("New Recurring Backup") {
                    TextField("Schedule Name", text: $newName, prompt: Text("e.g. Daily Production Backup"))
                    Picker("Connection", selection: $newConnID) {
                        ForEach(state.connections) { c in Text(c.name).tag(c.id) }
                    }
                    TextField("Database (optional)", text: $newDB)
                    HStack {
                        TextField("Output Directory", text: $newOutputDir)
                        Button("Browse…") {
                            let panel = NSOpenPanel()
                            panel.canChooseFiles = false
                            panel.canChooseDirectories = true
                            panel.canCreateDirectories = true
                            if panel.runModal() == .OK, let url = panel.url {
                                newOutputDir = url.path
                            }
                        }
                    }
                    Picker("Frequency", selection: $newIntervalMin) {
                        Text("Every 15 Minutes").tag(15)
                        Text("Hourly").tag(60)
                        Text("Every 6 Hours").tag(360)
                        Text("Daily").tag(1440)
                        Text("Weekly").tag(10080)
                    }
                    Stepper("Retain Latest: \(newRetention) backups", value: $newRetention, in: 1...90)
                    Toggle("Compress with gzip (.sql.gz)", isOn: $newGzip)
                }
                Section {
                    HStack {
                        Spacer()
                        Button("Create Schedule") {
                            Task { await createSchedule() }
                        }
                        .buttonStyle(.borderedProminent)
                        .disabled(isBusy || newName.trimmingCharacters(in: .whitespaces).isEmpty || newConnID.isEmpty)
                    }
                }
            }
            .formStyle(.grouped)
            .frame(minWidth: 340)
        }
    }

    private var tasksView: some View {
        VStack(spacing: 0) {
            HStack {
                Text("RECENT OPERATIONS (\(state.taskEntries.count))")
                    .font(.system(size: 10.5, weight: .bold))
                    .foregroundStyle(.secondary)
                Spacer()
                Button("Refresh") {
                    Task { await state.refreshTaskHistory() }
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                Button("Clear Completed") {
                    Task { await state.clearTaskHistory() }
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                .disabled(state.taskEntries.isEmpty)
            }
            .padding(10)
            .background(.bar)
            Divider()

            if state.taskEntries.isEmpty {
                Text("No background tasks recorded yet.")
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else {
                List(state.taskEntries) { entry in
                    HStack(spacing: 10) {
                        Image(systemName: statusIcon(entry.status))
                            .foregroundStyle(statusColor(entry.status))
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 8) {
                                Text(entry.title).font(.system(size: 12.5, weight: .semibold))
                                Text(entry.kind.uppercased())
                                    .font(.system(size: 9.5, weight: .bold, design: .monospaced))
                                    .padding(.horizontal, 6)
                                    .padding(.vertical, 1)
                                    .background(Color.primary.opacity(0.08), in: Capsule())
                            }
                            if let summary = entry.summary, !summary.isEmpty {
                                Text(summary).font(.caption).foregroundStyle(.secondary)
                            }
                            if let err = entry.error, !err.isEmpty {
                                Text(err).font(.caption.monospaced()).foregroundStyle(TawonTheme.prodRed)
                            }
                        }
                        Spacer()
                        Text("\(entry.durationMs) ms")
                            .font(.system(size: 11, design: .monospaced))
                            .foregroundStyle(.secondary)
                        if let out = entry.outputPath, !out.isEmpty {
                            Button("Reveal") {
                                NSWorkspace.shared.activateFileViewerSelecting([URL(fileURLWithPath: out)])
                            }
                            .buttonStyle(.bordered)
                            .controlSize(.mini)
                        }
                    }
                    .padding(.vertical, 3)
                }
            }
        }
    }

    private func createSchedule() async {
        isBusy = true
        bannerMessage = nil
        errorMessage = nil
        defer { isBusy = false }
        do {
            let sched = BackupSchedule(
                id: "",
                name: newName.trimmingCharacters(in: .whitespaces),
                connectionId: newConnID,
                database: newDB.trimmingCharacters(in: .whitespaces).isEmpty ? nil : newDB.trimmingCharacters(in: .whitespaces),
                schema: nil,
                outputDir: newOutputDir,
                intervalMinutes: newIntervalMin,
                retentionCount: newRetention,
                gzip: newGzip,
                includeDdl: true,
                includeData: true,
                enabled: true
            )
            let saved = try await state.saveBackupSchedule(sched)
            newName = ""
            bannerMessage = "Created backup schedule \"\(saved.name)\""
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func triggerNow(_ sched: BackupSchedule) async {
        isBusy = true
        bannerMessage = nil
        errorMessage = nil
        defer { isBusy = false }
        do {
            if let conn = state.connection(for: sched.connectionId), !state.connectedIDs.contains(conn.id) {
                await state.connect(conn)
            }
            let res = try await state.runBackupScheduleNow(id: sched.id)
            bannerMessage = "Backed up \(res.tableCount) table(s) (\(res.rowCount) rows) to \(res.outputPath)"
            await state.refreshTaskHistory()
        } catch {
            errorMessage = error.localizedDescription
            await state.refreshTaskHistory()
        }
    }

    private func intervalLabel(_ mins: Int) -> String {
        if mins >= 10080 { return "\(mins / 10080)w" }
        if mins >= 1440 { return "\(mins / 1440)d" }
        if mins >= 60 { return "\(mins / 60)h" }
        return "\(mins)m"
    }

    private func statusIcon(_ s: String) -> String {
        switch s {
        case "completed": return "checkmark.circle.fill"
        case "failed": return "xmark.octagon.fill"
        default: return "clock.fill"
        }
    }

    private func statusColor(_ s: String) -> Color {
        switch s {
        case "completed": return TawonTheme.runGreen
        case "failed": return TawonTheme.prodRed
        default: return TawonTheme.warningAmber
        }
    }
}
