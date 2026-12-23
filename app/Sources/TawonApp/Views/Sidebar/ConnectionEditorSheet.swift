import AppKit
import SwiftUI

public struct ConnectionEditorSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var id: String
    @LocalState private var name: String
    @LocalState private var engine: EngineKind
    @LocalState private var host: String
    @LocalState private var port: String
    @LocalState private var database: String
    @LocalState private var username: String
    @LocalState private var password: String
    @LocalState private var filePath: String
    @LocalState private var uri: String
    @LocalState private var folder: String
    @LocalState private var environment: EnvironmentTag
    @LocalState private var readOnly: Bool

    @LocalState private var sshEnabled: Bool
    @LocalState private var sshHost: String
    @LocalState private var sshPort: String
    @LocalState private var sshUser: String
    @LocalState private var sshKeyPath: String
    @LocalState private var sshPassword: String
    @LocalState private var sshJumpHost: String
    @LocalState private var sshJumpPort: String
    @LocalState private var sshJumpUser: String

    @LocalState private var tlsEnabled: Bool
    @LocalState private var tlsSkipVerify: Bool

    @LocalState private var quickURI: String = ""
    @LocalState private var quickURIError: String?
    @LocalState private var testResult: ConnectionTestResult?
    @LocalState private var isTesting: Bool = false
    @LocalState private var isApplyingURI = false

    public init(state: AppState, existing: ConnectionConfig?) {
        self.state = state
        let c = existing.map { KeychainStore.hydrateSecrets(into: $0) }
        let eng = c?.engine ?? .postgres
        let defaultSpec = state.engineSpec(for: eng)

        _id = State(initialValue: c?.id ?? UUID().uuidString)
        _name = State(initialValue: c?.name ?? "")
        _engine = State(initialValue: eng)
        _host = State(initialValue: c?.host ?? "127.0.0.1")
        _port = State(initialValue: c?.port.map(String.init) ?? (defaultSpec?.defaultPort ?? 5432 > 0 ? "\(defaultSpec?.defaultPort ?? 5432)" : ""))
        _database = State(initialValue: c?.database ?? defaultSpec?.defaultDatabase ?? "")
        _username = State(initialValue: c?.username ?? defaultSpec?.defaultUser ?? "")
        _password = State(initialValue: c?.password ?? "")
        _filePath = State(initialValue: c?.filePath ?? "")
        _uri = State(initialValue: c?.uri ?? "")
        _folder = State(initialValue: c?.folder ?? "")
        _environment = State(initialValue: c?.environment ?? .development)
        _readOnly = State(initialValue: c?.readOnly ?? false)

        _sshEnabled = State(initialValue: c?.ssh?.enabled ?? false)
        _sshHost = State(initialValue: c?.ssh?.host ?? "")
        _sshPort = State(initialValue: String(c?.ssh?.port ?? 22))
        _sshUser = State(initialValue: c?.ssh?.username ?? "")
        _sshKeyPath = State(initialValue: c?.ssh?.privateKeyPath ?? "~/.ssh/id_ed25519")
        _sshPassword = State(initialValue: c?.ssh?.password ?? "")
        _sshJumpHost = State(initialValue: c?.ssh?.jumpHost ?? "")
        _sshJumpPort = State(initialValue: c?.ssh?.jumpPort.map(String.init) ?? "22")
        _sshJumpUser = State(initialValue: c?.ssh?.jumpUsername ?? "")

        _tlsEnabled = State(initialValue: c?.tls?.enabled ?? false)
        _tlsSkipVerify = State(initialValue: c?.tls?.skipVerify ?? false)
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Text(state.editingConnection == nil ? "New Database Connection" : "Edit Connection")
                    .font(.title3.weight(.semibold))
                Spacer()
                Picker("Engine", selection: $engine) {
                    ForEach(Self.engineGroups, id: \.title) { group in
                        Section(group.title) {
                            ForEach(group.kinds) { kind in
                                Label(labelFor(kind), systemImage: kind.symbolName).tag(kind)
                            }
                        }
                    }
                }
                .labelsHidden()
                .frame(width: 190)
                .onChange(of: engine) { oldEngine, newEngine in
                    // Quick import sets the engine together with its own values.
                    guard !isApplyingURI else {
                        isApplyingURI = false
                        return
                    }
                    if let spec = state.engineSpec(for: newEngine) {
                        let old = state.engineSpec(for: oldEngine)
                        port = spec.defaultPort > 0 ? "\(spec.defaultPort)" : ""
                        if username.isEmpty || username == old?.defaultUser { username = spec.defaultUser ?? "" }
                        if database.isEmpty || database == old?.defaultDatabase { database = spec.defaultDatabase ?? "" }
                    }
                }
            }
            .padding(16)

            Divider()

            Form {
                Section("Quick Import from Connection URI") {
                    HStack(spacing: 8) {
                        TextField("Paste postgres://, mysql://, mongodb+srv://, libsql://, trino://…", text: $quickURI)
                            .font(.system(size: 11.5, design: .monospaced))
                        Button("Parse") {
                            Task { await applyQuickURI() }
                        }
                        .buttonStyle(.bordered)
                        .controlSize(.small)
                        .disabled(quickURI.trimmingCharacters(in: .whitespaces).isEmpty)
                    }
                    if let err = quickURIError {
                        Text(err).font(.caption).foregroundStyle(TawonTheme.prodRed)
                    }
                }

                Section("General") {
                    TextField("Connection Name", text: $name, prompt: Text("e.g. Analytics Prod"))
                    TextField("Folder (optional)", text: $folder, prompt: Text("e.g. Production, Analytics, Local"))
                    Picker("Environment", selection: $environment) {
                        ForEach(EnvironmentTag.allCases) { tag in
                            Text(tag.label).tag(tag)
                        }
                    }
                    .pickerStyle(.segmented)
                    Toggle("Read-Only Mode (block writes & DDL)", isOn: $readOnly)
                }

                if engine == .sqlite {
                    Section("SQLite File") {
                        HStack {
                            TextField("Database Path", text: $filePath, prompt: Text("/path/to/database.sqlite"))
                            Button("Browse…") {
                                let panel = NSOpenPanel()
                                panel.canChooseFiles = true
                                panel.canChooseDirectories = false
                                panel.allowsMultipleSelection = false
                                if panel.runModal() == .OK, let url = panel.url {
                                    filePath = url.path
                                    if name.isEmpty { name = url.lastPathComponent }
                                }
                            }
                        }
                    }
                } else {
                    Section("Server") {
                        if engine != .d1 {
                            HStack {
                                TextField("Host", text: $host)
                                TextField("Port", text: $port)
                                    .frame(width: 90)
                            }
                        }
                        if let label = databaseLabel { TextField(label, text: $database) }
                        if let label = usernameLabel { TextField(label, text: $username) }
                        SecureField("\(secretLabel) (stored in macOS Keychain)", text: $password)
                        if acceptsURI {
                            TextField("Connection URI (optional override)", text: $uri)
                        }
                    }
                }

                if engine != .sqlite && engine != .d1 {
                    Section("Security & Tunneling") {
                        Toggle("Enable TLS / SSL", isOn: $tlsEnabled)
                        if tlsEnabled {
                            Toggle("Skip Certificate Verification", isOn: $tlsSkipVerify)
                        }
                        Toggle("Connect via SSH Tunnel", isOn: $sshEnabled)
                        if sshEnabled {
                            if !state.sshConfigHosts.isEmpty {
                                Menu {
                                    ForEach(state.sshConfigHosts) { h in
                                        Button("\(h.alias) (\(h.hostName):\(h.port))") {
                                            sshHost = h.hostName
                                            sshPort = "\(h.port)"
                                            if let u = h.user, !u.isEmpty { sshUser = u }
                                            if let idf = h.identityFile, !idf.isEmpty { sshKeyPath = idf }
                                            if let pj = h.proxyJump, !pj.isEmpty { sshJumpHost = pj }
                                        }
                                    }
                                } label: {
                                    Label("Fill from ~/.ssh/config (\(state.sshConfigHosts.count) hosts)", systemImage: "terminal")
                                        .font(.caption)
                                }
                            }
                            HStack {
                                TextField("SSH Host", text: $sshHost)
                                TextField("Port", text: $sshPort).frame(width: 80)
                            }
                            TextField("SSH Username", text: $sshUser)
                            TextField("Private Key Path", text: $sshKeyPath)
                            SecureField("SSH Password / Passphrase", text: $sshPassword)
                            HStack {
                                TextField("Bastion / Jump Host (optional)", text: $sshJumpHost)
                                TextField("Jump Port", text: $sshJumpPort).frame(width: 80)
                            }
                            if !sshJumpHost.trimmingCharacters(in: .whitespaces).isEmpty {
                                TextField("Jump Username (defaults to SSH User)", text: $sshJumpUser)
                            }
                        }
                    }
                }
            }
            .formStyle(.grouped)
            .frame(minHeight: 380)

            if let res = testResult {
                HStack(spacing: 8) {
                    Image(systemName: res.ok ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                        .foregroundStyle(res.ok ? .green : .red)
                    Text(res.ok ? "\(res.serverVersion ?? "Connected") (\(res.latencyMs) ms)" : (res.message ?? "Connection failed"))
                        .font(.caption)
                        .lineLimit(2)
                    Spacer()
                }
                .padding(.horizontal, 16)
                .padding(.vertical, 8)
                .background(res.ok ? Color.green.opacity(0.1) : Color.red.opacity(0.1))
            }

            Divider()

            HStack {
                Button {
                    Task {
                        isTesting = true
                        testResult = await state.testConnection(buildConfig())
                        isTesting = false
                    }
                } label: {
                    if isTesting {
                        ProgressView().controlSize(.small)
                    } else {
                        Text("Test Connection")
                    }
                }
                .disabled(isTesting)

                Spacer()

                Button("Cancel") { dismiss() }
                    .keyboardShortcut(.cancelAction)

                Button("Save & Connect") {
                    let cfg = buildConfig()
                    Task {
                        await state.saveConnection(cfg)
                        await state.connect(cfg)
                        dismiss()
                    }
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(14)
        }
        .frame(width: 540)
        .task {
            await state.loadSSHConfigHosts()
        }
    }

    private static let engineGroups: [(title: String, kinds: [EngineKind])] = [
        ("Relational", [.postgres, .mysql, .sqlite, .sqlserver, .oracle, .cockroachdb, .tidb, .dolt, .libsql, .d1]),
        ("Analytics & Time Series", [.clickhouse, .redshift, .starrocks, .trino, .questdb, .influxdb]),
        ("Document, Search & Key-Value", [.mongodb, .couchdb, .redis, .elasticsearch, .meilisearch, .qdrant]),
    ]

    /// A URI left over from another engine must not be sent, or it would receive this one's credentials.
    private var acceptsURI: Bool {
        switch engine {
        case .postgres, .mongodb, .oracle: return true
        default: return engine.usesHTTP && engine != .d1
        }
    }

    private var databaseLabel: String? {
        switch engine {
        case .oracle: return "Service Name (e.g. XEPDB1)"
        case .d1: return "Database ID (UUID)"
        case .trino: return "Default Catalog (optional)"
        case .influxdb: return "Default Bucket (optional)"
        case .libsql, .meilisearch, .qdrant: return nil
        default: return "Database"
        }
    }

    private var usernameLabel: String? {
        switch engine {
        case .d1: return "Cloudflare Account ID"
        case .influxdb: return "Organization"
        case .libsql, .meilisearch, .qdrant: return nil
        default: return "Username"
        }
    }

    private var secretLabel: String {
        switch engine {
        case .libsql: return "Auth Token"
        case .d1, .influxdb: return "API Token"
        case .meilisearch, .qdrant: return "API Key"
        default: return "Password"
        }
    }

    private func labelFor(_ kind: EngineKind) -> String {
        state.engineSpec(for: kind)?.label ?? kind.rawValue.capitalized
    }

    private func buildConfig() -> ConnectionConfig {
        let trimmedName = name.trimmingCharacters(in: .whitespaces)
        return ConnectionConfig(
            id: id,
            name: trimmedName.isEmpty ? "\(labelFor(engine)) Local" : trimmedName,
            engine: engine,
            host: engine == .sqlite ? nil : host,
            port: engine == .sqlite ? nil : Int(port),
            database: database.isEmpty ? nil : database,
            username: username.isEmpty ? nil : username,
            password: password.isEmpty ? nil : password,
            filePath: engine == .sqlite ? filePath : nil,
            uri: uri.isEmpty || !acceptsURI ? nil : uri,
            folder: folder.trimmingCharacters(in: .whitespaces).isEmpty ? nil : folder.trimmingCharacters(in: .whitespaces),
            environment: environment,
            readOnly: readOnly,
            ssh: sshEnabled && engine != .d1 ? SSHConfig(
                enabled: true,
                host: sshHost,
                port: Int(sshPort) ?? 22,
                username: sshUser,
                authMethod: sshKeyPath.isEmpty ? "password" : "key",
                password: sshPassword.isEmpty ? nil : sshPassword,
                privateKeyPath: sshKeyPath,
                jumpHost: sshJumpHost.trimmingCharacters(in: .whitespaces).isEmpty ? nil : sshJumpHost.trimmingCharacters(in: .whitespaces),
                jumpPort: Int(sshJumpPort),
                jumpUsername: sshJumpUser.trimmingCharacters(in: .whitespaces).isEmpty ? nil : sshJumpUser.trimmingCharacters(in: .whitespaces)
            ) : nil,
            tls: tlsEnabled && engine != .d1 ? TLSConfig(enabled: true, mode: "require", skipVerify: tlsSkipVerify) : nil
        )
    }

    private func applyQuickURI() async {
        quickURIError = nil
        do {
            let parsed = try await state.parseConnectionURI(quickURI)
            isApplyingURI = parsed.engine != engine
            engine = parsed.engine
            if name.isEmpty { name = parsed.name }
            host = parsed.host ?? "127.0.0.1"
            port = parsed.port.map(String.init) ?? ""
            database = parsed.database ?? ""
            username = parsed.username ?? ""
            password = parsed.password ?? ""
            filePath = parsed.filePath ?? ""
            uri = parsed.uri ?? ""
            tlsEnabled = parsed.tls?.enabled ?? false
        } catch {
            quickURIError = error.localizedDescription
        }
    }
}
