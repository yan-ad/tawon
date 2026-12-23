import SwiftUI

/// Native macOS 26 Liquid Glass Server Activity & Process Monitor with live auto-refresh and Kill Query.
public struct ServerMonitorView: View {
    @Bindable public var state: AppState
    @Bindable public var tab: WorkspaceTab

    enum RefreshInterval: Int, CaseIterable, Identifiable {
        case off = 0
        case twoSeconds = 2
        case fiveSeconds = 5

        var id: Int { rawValue }
        var label: String {
            switch self {
            case .off: return "Manual"
            case .twoSeconds: return "2s"
            case .fiveSeconds: return "5s"
            }
        }
    }

    enum MonitorTab: String, CaseIterable, Identifiable {
        case processes = "Active Processes"
        case users = "Users & Roles"
        var id: String { rawValue }
    }

    @LocalState private var snapshot: ServerMonitorSnapshot?
    @LocalState private var users: [DatabaseUser] = []
    @LocalState private var activeTab: MonitorTab = .processes
    @LocalState private var refreshInterval: RefreshInterval = .fiveSeconds
    @LocalState private var searchText: String = ""
    @LocalState private var isLoading: Bool = false
    @LocalState private var errorMessage: String?
    @LocalState private var maintenanceBanner: String?
    @LocalState private var pendingKillProcess: ServerProcessInfo?

    public init(state: AppState, tab: WorkspaceTab) {
        self.state = state
        self.tab = tab
    }

    private var connection: ConnectionConfig? {
        state.connection(for: tab.connectionId)
    }

    private var filteredProcesses: [ServerProcessInfo] {
        guard let procs = snapshot?.processes else { return [] }
        let q = searchText.trimmingCharacters(in: .whitespaces)
        guard !q.isEmpty else { return procs }
        return procs.filter { p in
            p.id.localizedCaseInsensitiveContains(q)
                || (p.user?.localizedCaseInsensitiveContains(q) ?? false)
                || (p.database?.localizedCaseInsensitiveContains(q) ?? false)
                || (p.state?.localizedCaseInsensitiveContains(q) ?? false)
                || (p.query?.localizedCaseInsensitiveContains(q) ?? false)
        }
    }

    public var body: some View {
        VStack(spacing: 8) {
            // Liquid Glass Monitor Control Bar
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "waveform.path.ecg")
                        .font(.system(size: 11.5, weight: .semibold))
                        .foregroundStyle(TawonTheme.explainCyan)
                    Text(connection?.name ?? tab.title)
                        .font(.system(size: 12, weight: .semibold))
                    if let ver = snapshot?.serverVersion, !ver.isEmpty {
                        Text("• \(ver)")
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                .padding(.horizontal, 12)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass")
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                    TextField("Filter processes or SQL…", text: $searchText)
                        .textFieldStyle(.plain)
                        .font(.system(size: 12))
                }
                .padding(.horizontal, 10)
                .frame(maxWidth: 260)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                Spacer()

                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        Menu {
                            Button("Integrity / Health Check") {
                                Task { await runMaintenance(action: "integrity") }
                            }
                            if connection?.readOnly != true {
                                Divider()
                                Button("Run ANALYZE (Update Planner Stats)") {
                                    Task { await runMaintenance(action: "analyze") }
                                }
                                Button("Run VACUUM / Optimize") {
                                    Task { await runMaintenance(action: "vacuum") }
                                }
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "wrench.and.screwdriver")
                                    .font(.system(size: 10.5))
                                Text("Maintenance")
                                    .font(.system(size: 11.5, weight: .medium))
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 8.5, weight: .semibold))
                                    .foregroundStyle(.secondary)
                            }
                            .padding(.horizontal, 10)
                            .frame(height: 28)
                            .contentShape(Capsule())
                        }
                        .menuStyle(.button)
                        .buttonStyle(.plain)
                        .menuIndicator(.hidden)
                        .fixedSize()
                        .glassEffect(.regular.interactive(), in: .capsule)

                        Menu {
                            ForEach(RefreshInterval.allCases) { interval in
                                Button {
                                    refreshInterval = interval
                                } label: {
                                    if refreshInterval == interval {
                                        Label(interval.label, systemImage: "checkmark")
                                    } else {
                                        Text(interval.label)
                                    }
                                }
                            }
                        } label: {
                            HStack(spacing: 4) {
                                Image(systemName: "timer")
                                    .font(.system(size: 10.5))
                                Text("Refresh: \(refreshInterval.label)")
                                    .font(.system(size: 11.5, weight: .medium))
                                Image(systemName: "chevron.down")
                                    .font(.system(size: 8.5, weight: .semibold))
                                    .foregroundStyle(.secondary)
                            }
                            .padding(.horizontal, 10)
                            .frame(height: 28)
                            .contentShape(Capsule())
                        }
                        .menuStyle(.button)
                        .buttonStyle(.plain)
                        .menuIndicator(.hidden)
                        .fixedSize()
                        .glassEffect(.regular.interactive(), in: .capsule)

                        Button {
                            Task { await refresh() }
                        } label: {
                            Group {
                                if isLoading {
                                    ProgressView().controlSize(.mini)
                                } else {
                                    Image(systemName: "arrow.clockwise")
                                        .font(.system(size: 11.5, weight: .medium))
                                }
                            }
                            .frame(width: 28, height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.interactive(), in: .circle)
                        .help("Refresh Now")
                    }
                }
            }
            .frame(height: 30)

            if let banner = maintenanceBanner {
                HStack(spacing: 8) {
                    Image(systemName: "checkmark.circle.fill")
                        .foregroundStyle(TawonTheme.runGreen)
                    Text(banner)
                        .font(.system(size: 11.5, design: .monospaced))
                    Spacer()
                    Button { maintenanceBanner = nil } label: {
                        Image(systemName: "xmark").font(.caption)
                    }
                    .buttonStyle(.plain)
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .glassEffect(.regular.tint(TawonTheme.runGreen.opacity(0.2)), in: RoundedRectangle(cornerRadius: 10))
            }

            if let err = errorMessage {
                HStack(spacing: 8) {
                    Image(systemName: "exclamationmark.triangle.fill")
                        .foregroundStyle(TawonTheme.prodRed)
                    Text(err)
                        .font(.system(size: 11.5, design: .monospaced))
                    Spacer()
                }
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                .glassEffect(.regular.tint(TawonTheme.prodRed.opacity(0.25)), in: RoundedRectangle(cornerRadius: 10))
            }

            // Metrics Grid + Active Processes Canvas
            VStack(spacing: 12) {
                if let snap = snapshot {
                    if !snap.metrics.isEmpty {
                        ScrollView(.horizontal, showsIndicators: false) {
                            GlassEffectContainer(spacing: 8) {
                                HStack(spacing: 8) {
                                    ForEach(snap.metrics.sorted(by: { $0.key < $1.key }), id: \.key) { key, value in
                                        VStack(alignment: .leading, spacing: 3) {
                                            Text(key.uppercased())
                                                .font(.system(size: 9.5, weight: .semibold))
                                                .foregroundStyle(.secondary)
                                            Text(value)
                                                .font(.system(size: 16, weight: .semibold, design: .monospaced))
                                                .foregroundStyle(.primary)
                                        }
                                        .padding(.horizontal, 14)
                                        .padding(.vertical, 10)
                                        .frame(minWidth: 130, alignment: .leading)
                                        .glassEffect(.regular, in: RoundedRectangle(cornerRadius: 12, style: .continuous))
                                    }
                                }
                                .padding(.horizontal, 12)
                                .padding(.top, 12)
                            }
                        }
                    }

                    // Active Processes / Users & Roles Header
                    HStack {
                        Picker("", selection: $activeTab) {
                            ForEach(MonitorTab.allCases) { mt in
                                Text(mt == .processes ? "Active Processes (\(filteredProcesses.count))" : "Users & Roles (\(users.count))").tag(mt)
                            }
                        }
                        .pickerStyle(.segmented)
                        .frame(width: 340)
                        .controlSize(.small)

                        Spacer()
                        Text("Captured \(snap.capturedAt)")
                            .font(.system(size: 10.5, design: .monospaced))
                            .foregroundStyle(.tertiary)
                    }
                    .padding(.horizontal, 14)

                    Divider()

                    if activeTab == .users {
                        if users.isEmpty {
                            Text("No users or roles reported for this engine.")
                                .font(.system(size: 12.5))
                                .foregroundStyle(.secondary)
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                        } else {
                            List(users) { u in
                                HStack(spacing: 10) {
                                    Image(systemName: u.superuser ? "crown.fill" : "person.fill")
                                        .foregroundStyle(u.superuser ? TawonTheme.warningAmber : TawonTheme.accentBlue)
                                        .frame(width: 18)
                                    VStack(alignment: .leading, spacing: 2) {
                                        HStack(spacing: 6) {
                                            Text(u.name)
                                                .font(.system(size: 12, weight: .semibold, design: .monospaced))
                                            if u.superuser {
                                                Text("SUPERUSER")
                                                    .font(.system(size: 9, weight: .bold, design: .monospaced))
                                                    .padding(.horizontal, 5)
                                                    .padding(.vertical, 1)
                                                    .background(TawonTheme.warningAmber.opacity(0.2), in: Capsule())
                                                    .foregroundStyle(TawonTheme.warningAmber)
                                            }
                                            Text(u.canLogin ? "LOGIN" : "NO LOGIN")
                                                .font(.system(size: 9, weight: .semibold, design: .monospaced))
                                                .padding(.horizontal, 5)
                                                .padding(.vertical, 1)
                                                .background((u.canLogin ? TawonTheme.runGreen : Color.secondary).opacity(0.18), in: Capsule())
                                                .foregroundStyle(u.canLogin ? TawonTheme.runGreen : .secondary)
                                        }
                                        if let roles = u.roles, !roles.isEmpty {
                                            Text(roles.joined(separator: ", "))
                                                .font(.system(size: 11, design: .monospaced))
                                                .foregroundStyle(.secondary)
                                        }
                                        if let det = u.detail, !det.isEmpty {
                                            Text(det)
                                                .font(.system(size: 10.5, design: .monospaced))
                                                .foregroundStyle(.tertiary)
                                                .lineLimit(1)
                                        }
                                    }
                                    Spacer()
                                }
                                .padding(.vertical, 3)
                            }
                            .listStyle(.inset)
                        }
                    } else if filteredProcesses.isEmpty {
                        VStack(spacing: 8) {
                            Image(systemName: "checkmark.seal")
                                .font(.system(size: 26, weight: .light))
                                .foregroundStyle(.secondary)
                            Text("No active processes match your filter.")
                                .font(.system(size: 12.5))
                                .foregroundStyle(.secondary)
                        }
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    } else {
                        List(filteredProcesses) { proc in
                            HStack(alignment: .top, spacing: 10) {
                                VStack(alignment: .leading, spacing: 3) {
                                    HStack(spacing: 8) {
                                        Text("#\(proc.id)")
                                            .font(.system(size: 11.5, weight: .bold, design: .monospaced))
                                            .foregroundStyle(TawonTheme.accentBlue)
                                        if let st = proc.state, !st.isEmpty {
                                            Text(st)
                                                .font(.system(size: 10, weight: .semibold))
                                                .padding(.horizontal, 6)
                                                .padding(.vertical, 1.5)
                                                .background(stateTint(st).opacity(0.2), in: Capsule())
                                                .foregroundStyle(stateTint(st))
                                        }
                                        if let u = proc.user, !u.isEmpty {
                                            Text(u)
                                                .font(.system(size: 11))
                                                .foregroundStyle(.secondary)
                                        }
                                        if let db = proc.database, !db.isEmpty {
                                            Label(db, systemImage: "cylinder")
                                                .font(.system(size: 11))
                                                .foregroundStyle(.secondary)
                                        }
                                        if let ms = proc.durationMs, ms > 0 {
                                            Text(formatDuration(ms))
                                                .font(.system(size: 10.5, design: .monospaced))
                                                .foregroundStyle(ms > 5000 ? TawonTheme.warningAmber : .secondary)
                                        }
                                    }

                                    if let q = proc.query, !q.isEmpty {
                                        Text(q)
                                            .font(.system(size: 11.5, design: .monospaced))
                                            .foregroundStyle(.primary.opacity(0.9))
                                            .lineLimit(3)
                                            .textSelection(.enabled)
                                    }
                                }

                                Spacer()

                                if connection?.readOnly != true && snapshot?.engine != .sqlite {
                                    Button("Kill") {
                                        pendingKillProcess = proc
                                    }
                                    .buttonStyle(.glass)
                                    .controlSize(.small)
                                    .tint(TawonTheme.prodRed)
                                }
                            }
                            .padding(.vertical, 4)
                        }
                        .listStyle(.inset)
                    }
                } else {
                    ProgressView("Loading server telemetry…")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(
                RoundedRectangle(cornerRadius: 14, style: .continuous)
                    .strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75)
            )
        }
        .task(id: refreshInterval) {
            await refresh()
            guard refreshInterval != .off else { return }
            while !Task.isCancelled {
                try? await Task.sleep(for: .seconds(refreshInterval.rawValue))
                if Task.isCancelled { break }
                await refresh()
            }
        }
        .alert(
            "Terminate Server Process?",
            isPresented: Binding(
                get: { pendingKillProcess != nil },
                set: { if !$0 { pendingKillProcess = nil } }
            )
        ) {
            Button("Cancel", role: .cancel) { pendingKillProcess = nil }
            Button("Kill Process", role: .destructive) {
                if let proc = pendingKillProcess, let cid = tab.connectionId {
                    pendingKillProcess = nil
                    Task {
                        do {
                            try await state.killProcess(connectionId: cid, processId: proc.id)
                            await refresh()
                        } catch {
                            errorMessage = error.localizedDescription
                        }
                    }
                }
            }
        } message: {
            Text("Terminate process #\(pendingKillProcess?.id ?? "") on \(connection?.name ?? "server")?")
        }
    }

    private func refresh() async {
        guard let cid = tab.connectionId else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            snapshot = try await state.getMonitorSnapshot(connectionId: cid)
            if let u = try? await state.listDatabaseUsers(connectionId: cid) {
                users = u
            }
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runMaintenance(action: String) async {
        guard let cid = tab.connectionId else { return }
        isLoading = true
        defer { isLoading = false }
        do {
            let res = try await state.runMaintenance(MaintenanceRequest(
                connectionId: cid,
                database: tab.database,
                schema: tab.schema,
                table: nil,
                action: action
            ))
            maintenanceBanner = "\(res.executedSql) → \(res.output) (\(res.durationMs) ms)"
            errorMessage = nil
            await refresh()
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func stateTint(_ s: String) -> Color {
        let lower = s.lowercased()
        if lower.contains("active") || lower.contains("running") || lower.contains("query") {
            return TawonTheme.runGreen
        }
        if lower.contains("lock") || lower.contains("wait") || lower.contains("block") {
            return TawonTheme.warningAmber
        }
        return .secondary
    }

    private func formatDuration(_ ms: Int64) -> String {
        if ms >= 60_000 {
            return String(format: "%.1fm", Double(ms) / 60_000.0)
        }
        if ms >= 1000 {
            return String(format: "%.2fs", Double(ms) / 1000.0)
        }
        return "\(ms)ms"
    }
}
