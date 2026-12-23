import SwiftUI

/// Specialized native macOS 26 Liquid Glass Redis Key Browser & Value/TTL Editor.
public struct RedisBrowserView: View {
    @Bindable public var state: AppState
    @Bindable public var tab: WorkspaceTab

    @LocalState private var pattern: String = "*"
    @LocalState private var keys: [RedisKeySummary] = []
    @LocalState private var selectedKey: String?
    @LocalState private var detail: RedisKeyDetail?
    @LocalState private var editValue: String = ""
    @LocalState private var editTTL: String = "-1"
    @LocalState private var showNewKeySheet: Bool = false
    @LocalState private var newKeyName: String = ""
    @LocalState private var newKeyValue: String = ""
    @LocalState private var newKeyTTL: String = "-1"
    @LocalState private var errorMessage: String?
    @LocalState private var consoleMode: Bool = false
    @LocalState private var pubSubMode: Bool = false
    @LocalState private var consoleCommand: String = ""
    @LocalState private var consoleHistory: [(cmd: String, output: String, durationMs: Int64, isError: Bool)] = []
    @LocalState private var pubSubChannels: [String] = []
    @LocalState private var pubSubChannelInput: String = "events"
    @LocalState private var pubSubPayloadInput: String = "{\"event\":\"ping\"}"
    @LocalState private var pubSubMessages: [RedisPubSubMessage] = []
    @LocalState private var isPollingPubSub: Bool = false

    public init(state: AppState, tab: WorkspaceTab) {
        self.state = state
        self.tab = tab
    }

    public var body: some View {
        VStack(spacing: 8) {
            HStack(spacing: 8) {
                HStack(spacing: 6) {
                    Image(systemName: "magnifyingglass").foregroundStyle(.secondary)
                    TextField("Key pattern (e.g. session:*)", text: $pattern)
                        .textFieldStyle(.plain)
                        .font(.system(size: 12, design: .monospaced))
                        .onSubmit { Task { await scan() } }
                }
                .padding(.horizontal, 10)
                .frame(height: 28)
                .glassEffect(.regular, in: .capsule)

                GlassEffectContainer(spacing: 6) {
                    HStack(spacing: 6) {
                        Button {
                            consoleMode.toggle()
                            if consoleMode { pubSubMode = false }
                        } label: {
                            Label(consoleMode ? "Key Browser" : "Console", systemImage: consoleMode ? "key" : "terminal")
                                .font(.system(size: 11.5, weight: .medium))
                                .padding(.horizontal, 10)
                                .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.tint(consoleMode ? TawonTheme.accentBlue.opacity(0.25) : Color.clear).interactive(), in: .capsule)

                        Button {
                            pubSubMode.toggle()
                            if pubSubMode {
                                consoleMode = false
                                Task { await refreshPubSubChannels() }
                            }
                        } label: {
                            Label("Pub/Sub", systemImage: "antenna.radiowaves.left.and.right")
                                .font(.system(size: 11.5, weight: .medium))
                                .padding(.horizontal, 10)
                                .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.tint(pubSubMode ? TawonTheme.explainCyan.opacity(0.25) : Color.clear).interactive(), in: .capsule)

                        Button {
                            Task { await scan() }
                        } label: {
                            Image(systemName: "arrow.clockwise")
                                .frame(width: 28, height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.interactive(), in: .circle)

                        Button {
                            showNewKeySheet = true
                        } label: {
                            Label("New Key", systemImage: "plus")
                                .font(.system(size: 11.5, weight: .medium))
                                .padding(.horizontal, 10)
                                .frame(height: 28)
                        }
                        .buttonStyle(.plain)
                        .glassEffect(.regular.tint(TawonTheme.runGreen.opacity(0.25)).interactive(), in: .capsule)
                    }
                }
            }
            .frame(height: 30)

            if let err = errorMessage {
                Text(err).font(.caption.monospaced()).foregroundStyle(TawonTheme.prodRed)
            }

            if consoleMode {
                redisConsoleView
            } else if pubSubMode {
                redisPubSubView
            } else {
            HSplitView {
                // Left: Key list
                List(keys, selection: $selectedKey) { item in
                    HStack(spacing: 6) {
                        Text(item.keyType.uppercased())
                            .font(.system(size: 9, weight: .bold, design: .monospaced))
                            .padding(.horizontal, 5)
                            .padding(.vertical, 1)
                            .background(typeColor(item.keyType).opacity(0.2), in: Capsule())
                            .foregroundStyle(typeColor(item.keyType))
                        Text(item.key)
                            .font(.system(size: 12, design: .monospaced))
                            .lineLimit(1)
                        Spacer()
                        if item.ttlSeconds >= 0 {
                            Text("\(item.ttlSeconds)s")
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundStyle(.secondary)
                        }
                    }
                    .tag(item.key)
                }
                .frame(minWidth: 240, idealWidth: 300)
                .onChange(of: selectedKey) { _, newKey in
                    if let newKey {
                        Task { await loadDetail(key: newKey) }
                    }
                }

                // Right: Key Inspector & Editor
                VStack(alignment: .leading, spacing: 12) {
                    if let d = detail {
                        HStack {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(d.key).font(.system(size: 14, weight: .semibold, design: .monospaced))
                                Text("Type: \(d.keyType.uppercased()) • TTL: \(d.ttlSeconds < 0 ? "No expiry" : "\(d.ttlSeconds)s")")
                                    .font(.caption)
                                    .foregroundStyle(.secondary)
                            }
                            Spacer()
                            HStack(spacing: 6) {
                                TextField("TTL (s)", text: $editTTL)
                                    .textFieldStyle(.roundedBorder)
                                    .frame(width: 75)
                                Button("Set TTL") {
                                    Task {
                                        if let cid = tab.connectionId {
                                            try? await state.redisSetTTL(connectionId: cid, key: d.key, ttlSeconds: Int64(editTTL) ?? -1)
                                            await loadDetail(key: d.key)
                                        }
                                    }
                                }
                                .buttonStyle(.glass)
                                .controlSize(.small)

                                Button("Delete", role: .destructive) {
                                    Task {
                                        if let cid = tab.connectionId {
                                            try? await state.redisDeleteKey(connectionId: cid, key: d.key)
                                            detail = nil
                                            selectedKey = nil
                                            await scan()
                                        }
                                    }
                                }
                                .buttonStyle(.glass)
                                .controlSize(.small)
                            }
                        }

                        Divider()

                        if d.keyType == "string" {
                            TextEditor(text: $editValue)
                                .font(.system(size: 12.5, design: .monospaced))
                                .frame(maxWidth: .infinity, maxHeight: .infinity)
                            HStack {
                                Spacer()
                                Button("Save Value") {
                                    Task {
                                        if let cid = tab.connectionId {
                                            try? await state.redisSetKey(connectionId: cid, key: d.key, value: editValue, ttlSeconds: Int64(editTTL) ?? -1)
                                            state.statusMessage = "Saved Redis key \(d.key)"
                                        }
                                    }
                                }
                                .buttonStyle(.glassProminent)
                            }
                        } else if let hash = d.hashVal {
                            List(hash.sorted(by: { $0.key < $1.key }), id: \.key) { k, v in
                                HStack {
                                    Text(k).font(.system(size: 12, weight: .semibold, design: .monospaced))
                                    Spacer()
                                    Text(v).font(.system(size: 12, design: .monospaced)).foregroundStyle(.secondary)
                                }
                            }
                        } else if let items = d.listVal {
                            List(Array(items.enumerated()), id: \.offset) { idx, val in
                                HStack {
                                    Text("#\(idx)").font(.caption.monospaced()).foregroundStyle(.secondary)
                                    Text(val).font(.system(size: 12, design: .monospaced))
                                }
                            }
                        }
                    } else {
                        Text("Select a Redis key to inspect or edit its value and TTL.")
                            .foregroundStyle(.secondary)
                            .frame(maxWidth: .infinity, maxHeight: .infinity)
                    }
                }
                .padding(14)
                .frame(minWidth: 340)
            }
            .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75))
            }
        }
        .task { await scan() }
        .sheet(isPresented: $showNewKeySheet) {
            VStack(spacing: 12) {
                Text("New Redis String Key").font(.headline)
                Form {
                    TextField("Key", text: $newKeyName)
                    TextField("Value", text: $newKeyValue)
                    TextField("TTL seconds (-1 = none)", text: $newKeyTTL)
                }
                .formStyle(.grouped)
                HStack {
                    Spacer()
                    Button("Cancel") { showNewKeySheet = false }.buttonStyle(.glass)
                    Button("Create") {
                        Task {
                            if let cid = tab.connectionId, !newKeyName.isEmpty {
                                try? await state.redisSetKey(connectionId: cid, key: newKeyName, value: newKeyValue, ttlSeconds: Int64(newKeyTTL) ?? -1)
                                showNewKeySheet = false
                                newKeyName = ""
                                newKeyValue = ""
                                await scan()
                            }
                        }
                    }
                    .buttonStyle(.glassProminent)
                }
            }
            .padding(16)
            .frame(width: 420, height: 260)
        }
    }

    private var redisPubSubView: some View {
        HSplitView {
            // Left: Active Channels & Publish Box
            VStack(alignment: .leading, spacing: 10) {
                HStack {
                    Text("ACTIVE CHANNELS (\(pubSubChannels.count))")
                        .font(.system(size: 10.5, weight: .bold))
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button {
                        Task { await refreshPubSubChannels() }
                    } label: {
                        Image(systemName: "arrow.clockwise").font(.caption)
                    }
                    .buttonStyle(.plain)
                }

                List(pubSubChannels, id: \.self) { ch in
                    HStack {
                        Image(systemName: "dot.radiowaves.left.and.right")
                            .font(.caption)
                            .foregroundStyle(TawonTheme.explainCyan)
                        Text(ch).font(.system(size: 12, design: .monospaced))
                    }
                    .contentShape(Rectangle())
                    .onTapGesture { pubSubChannelInput = ch }
                }
                .frame(minHeight: 120)

                Divider()

                Text("PUBLISH MESSAGE")
                    .font(.system(size: 10.5, weight: .bold))
                    .foregroundStyle(.secondary)
                TextField("Channel", text: $pubSubChannelInput)
                    .textFieldStyle(.roundedBorder)
                    .font(.system(size: 12, design: .monospaced))
                TextEditor(text: $pubSubPayloadInput)
                    .font(.system(size: 12, design: .monospaced))
                    .frame(height: 76)
                    .overlay(RoundedRectangle(cornerRadius: 6).strokeBorder(TawonTheme.cardStroke))
                HStack {
                    Button {
                        Task { await pollPubSubChannel() }
                    } label: {
                        if isPollingPubSub {
                            ProgressView().controlSize(.mini)
                        } else {
                            Label("Listen (2s)", systemImage: "ear")
                        }
                    }
                    .buttonStyle(.glass)
                    .disabled(isPollingPubSub || pubSubChannelInput.trimmingCharacters(in: .whitespaces).isEmpty)

                    Spacer()

                    Button("Publish") {
                        Task { await publishMessage() }
                    }
                    .buttonStyle(.glassProminent)
                    .disabled(pubSubChannelInput.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
            .padding(12)
            .frame(minWidth: 260, idealWidth: 300)

            // Right: Captured Messages
            VStack(alignment: .leading, spacing: 0) {
                HStack {
                    Text("CAPTURED MESSAGES (\(pubSubMessages.count))")
                        .font(.system(size: 10.5, weight: .bold))
                        .foregroundStyle(.secondary)
                    Spacer()
                    if !pubSubMessages.isEmpty {
                        Button("Clear") { pubSubMessages.removeAll() }
                            .buttonStyle(.plain).font(.caption).foregroundStyle(.secondary)
                    }
                }
                .padding(10)
                .background(.bar)
                Divider()

                if pubSubMessages.isEmpty {
                    Text("Click \"Listen (2s)\" to capture live messages published to \"\(pubSubChannelInput)\".")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                } else {
                    List(pubSubMessages) { msg in
                        VStack(alignment: .leading, spacing: 3) {
                            HStack {
                                Text(msg.channel)
                                    .font(.system(size: 11.5, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(TawonTheme.explainCyan)
                                Spacer()
                                Text(msg.receivedAt)
                                    .font(.system(size: 9.5, design: .monospaced))
                                    .foregroundStyle(.tertiary)
                            }
                            Text(msg.payload)
                                .font(.system(size: 11.5, design: .monospaced))
                                .textSelection(.enabled)
                        }
                        .padding(.vertical, 3)
                    }
                }
            }
            .frame(minWidth: 340)
        }
        .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75))
    }

    private func refreshPubSubChannels() async {
        guard let cid = tab.connectionId else { return }
        do {
            pubSubChannels = try await state.redisListChannels(connectionId: cid, pattern: "*")
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func pollPubSubChannel() async {
        guard let cid = tab.connectionId else { return }
        let ch = pubSubChannelInput.trimmingCharacters(in: .whitespaces)
        guard !ch.isEmpty else { return }
        isPollingPubSub = true
        defer { isPollingPubSub = false }
        do {
            let received = try await state.redisPollPubSub(connectionId: cid, channels: [ch], durationMs: 2000)
            pubSubMessages.insert(contentsOf: received, at: 0)
            state.statusMessage = "Captured \(received.count) message(s) on \(ch)"
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func publishMessage() async {
        guard let cid = tab.connectionId else { return }
        let ch = pubSubChannelInput.trimmingCharacters(in: .whitespaces)
        guard !ch.isEmpty else { return }
        do {
            let receivers = try await state.redisPublish(connectionId: cid, channel: ch, payload: pubSubPayloadInput)
            state.statusMessage = "Published to \(ch) (\(receivers) subscriber(s))"
            errorMessage = nil
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private var redisConsoleView: some View {
        VStack(spacing: 0) {
            HStack(spacing: 6) {
                ForEach(["PING", "DBSIZE", "INFO server", "CLIENT LIST"], id: \.self) { quick in
                    Button(quick) {
                        consoleCommand = quick
                        Task { await runConsoleCommand() }
                    }
                    .buttonStyle(.glass)
                    .controlSize(.mini)
                }
                Spacer()
                if !consoleHistory.isEmpty {
                    Button("Clear") { consoleHistory.removeAll() }
                        .buttonStyle(.plain)
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.bar)

            Divider()

            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    if consoleHistory.isEmpty {
                        Text("Run any Redis command (e.g. GET key, HGETALL user:1, INFO memory, DBSIZE). Write commands are blocked on read-only connections.")
                            .font(.system(size: 12))
                            .foregroundStyle(.secondary)
                            .padding(12)
                    }
                    ForEach(Array(consoleHistory.enumerated()), id: \.offset) { _, entry in
                        VStack(alignment: .leading, spacing: 4) {
                            HStack {
                                Text("> \(entry.cmd)")
                                    .font(.system(size: 12, weight: .semibold, design: .monospaced))
                                    .foregroundStyle(TawonTheme.accentBlue)
                                Spacer()
                                Text("\(entry.durationMs) ms")
                                    .font(.system(size: 10, design: .monospaced))
                                    .foregroundStyle(.tertiary)
                            }
                            Text(entry.output)
                                .font(.system(size: 11.5, design: .monospaced))
                                .foregroundStyle(entry.isError ? TawonTheme.prodRed : .primary)
                                .textSelection(.enabled)
                        }
                        .padding(10)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .background(Color.primary.opacity(0.04), in: RoundedRectangle(cornerRadius: 8))
                    }
                }
                .padding(12)
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)

            Divider()

            HStack(spacing: 8) {
                Text(">")
                    .font(.system(size: 13, weight: .bold, design: .monospaced))
                    .foregroundStyle(TawonTheme.runGreen)
                TextField("Redis command (e.g. GET mykey)", text: $consoleCommand)
                    .textFieldStyle(.plain)
                    .font(.system(size: 12.5, design: .monospaced))
                    .onSubmit { Task { await runConsoleCommand() } }
                Button("Run") {
                    Task { await runConsoleCommand() }
                }
                .buttonStyle(.glassProminent)
                .controlSize(.small)
                .disabled(consoleCommand.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 8)
            .background(.bar)
        }
        .background(TawonTheme.canvasBg, in: RoundedRectangle(cornerRadius: 14, style: .continuous))
        .overlay(RoundedRectangle(cornerRadius: 14, style: .continuous).strokeBorder(TawonTheme.cardStroke, lineWidth: 0.75))
    }

    private func runConsoleCommand() async {
        guard let cid = tab.connectionId else { return }
        let cmd = consoleCommand.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !cmd.isEmpty else { return }
        consoleCommand = ""
        do {
            let res = try await state.redisRunCommand(connectionId: cid, command: cmd)
            consoleHistory.append((cmd: res.command, output: res.output, durationMs: res.durationMs, isError: false))
        } catch {
            consoleHistory.append((cmd: cmd, output: error.localizedDescription, durationMs: 0, isError: true))
        }
    }

    private func scan() async {
        guard let cid = tab.connectionId else { return }
        errorMessage = nil
        do {
            keys = try await state.redisScanKeys(connectionId: cid, pattern: pattern)
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func loadDetail(key: String) async {
        guard let cid = tab.connectionId else { return }
        do {
            let d = try await state.redisGetKey(connectionId: cid, key: key)
            detail = d
            editValue = d.stringVal ?? ""
            editTTL = "\(d.ttlSeconds)"
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func typeColor(_ t: String) -> Color {
        switch t.lowercased() {
        case "string": return TawonTheme.runGreen
        case "hash": return TawonTheme.explainCyan
        case "list": return TawonTheme.warningAmber
        case "set", "zset": return Color(hex: 0xBF5AF2)
        default: return .secondary
        }
    }
}
