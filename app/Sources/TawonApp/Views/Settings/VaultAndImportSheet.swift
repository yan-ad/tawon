import AppKit
import SwiftUI

/// Native macOS 26 Liquid Glass sheet for:
/// 1) Importing connection profiles from DBeaver (data-sources.json) or Navicat (.ncx)
/// 2) Exporting & Restoring AES-256-GCM Encrypted Workspace Vaults (.tawonvault)
public struct VaultAndImportSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    enum Mode: String, CaseIterable, Identifiable {
        case externalImport = "DBeaver / Navicat Import"
        case encryptedVault = "Encrypted Vault (AES-256)"
        var id: String { rawValue }
    }

    @LocalState private var mode: Mode
    @LocalState private var importFormat: String = "auto"
    @LocalState private var importPath: String = ""
    @LocalState private var importResult: ExternalImportResult?

    @LocalState private var exportPassphrase: String = ""
    @LocalState private var exportPassphraseConfirm: String = ""
    @LocalState private var restoreVaultPath: String = ""
    @LocalState private var restorePassphrase: String = ""

    @LocalState private var isBusy: Bool = false
    @LocalState private var statusBanner: String?
    @LocalState private var errorMessage: String?

    public init(state: AppState, initialVaultTab: Bool = false) {
        self.state = state
        _mode = State(initialValue: initialVaultTab ? .encryptedVault : .externalImport)
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Migrate & Encrypted Vault", systemImage: "lock.shield")
                    .font(.headline)
                Spacer()
                Picker("", selection: $mode) {
                    ForEach(Mode.allCases) { m in
                        Text(m.rawValue).tag(m)
                    }
                }
                .pickerStyle(.segmented)
                .frame(width: 360)
                Spacer()
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            Group {
                switch mode {
                case .externalImport: externalImportBody
                case .encryptedVault: encryptedVaultBody
                }
            }

            if let msg = statusBanner {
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
        .frame(width: 640, height: 470)
    }

    private var externalImportBody: some View {
        Form {
            Section("Source Profile Export") {
                Picker("Format", selection: $importFormat) {
                    Text("Auto-Detect (.json / .ncx)").tag("auto")
                    Text("DBeaver (data-sources.json)").tag("dbeaver")
                    Text("Navicat (.ncx XML)").tag("navicat")
                }
                HStack {
                    TextField("File Path", text: $importPath, prompt: Text("/path/to/data-sources.json or connections.ncx"))
                    Button("Browse…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            importPath = url.path
                        }
                    }
                }
            }

            Section {
                HStack {
                    Text("Passwords are never imported in plaintext; re-enter secrets in Connection Editor to store safely in macOS Keychain.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button {
                        Task { await runExternalImport() }
                    } label: {
                        if isBusy { ProgressView().controlSize(.small) } else { Label("Import Profiles", systemImage: "tray.and.arrow.down.fill") }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isBusy || importPath.trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }

            if let res = importResult {
                Section("Imported (\(res.imported))") {
                    ForEach(res.connections) { c in
                        HStack {
                            Text(c.name).font(.system(size: 12, weight: .medium))
                            Spacer()
                            Text(c.engine.rawValue.uppercased())
                                .font(.system(size: 10, design: .monospaced))
                                .foregroundStyle(.secondary)
                        }
                    }
                    if let warns = res.warnings, !warns.isEmpty {
                        ForEach(warns, id: \.self) { w in
                            Text("⚠︎ \(w)").font(.caption).foregroundStyle(TawonTheme.warningAmber)
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
    }

    private var encryptedVaultBody: some View {
        Form {
            Section("Export Encrypted Vault (.tawonvault)") {
                SecureField("Passphrase (min 6 characters)", text: $exportPassphrase)
                SecureField("Confirm Passphrase", text: $exportPassphraseConfirm)
                HStack {
                    Text("Encrypts connections, saved SQL snippets, and preferences with AES-256-GCM + scrypt.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                    Spacer()
                    Button {
                        Task { await runVaultExport() }
                    } label: {
                        Label("Export Vault…", systemImage: "lock.doc.fill")
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(isBusy || exportPassphrase.count < 6 || exportPassphrase != exportPassphraseConfirm)
                }
            }

            Section("Restore Encrypted Vault (.tawonvault)") {
                HStack {
                    TextField("Vault File", text: $restoreVaultPath, prompt: Text("/path/to/backup.tawonvault"))
                    Button("Browse…") {
                        let panel = NSOpenPanel()
                        panel.canChooseFiles = true
                        panel.allowsMultipleSelection = false
                        if panel.runModal() == .OK, let url = panel.url {
                            restoreVaultPath = url.path
                        }
                    }
                }
                SecureField("Vault Passphrase", text: $restorePassphrase)
                HStack {
                    Spacer()
                    Button {
                        Task { await runVaultImport() }
                    } label: {
                        Label("Decrypt & Restore", systemImage: "lock.open.fill")
                    }
                    .buttonStyle(.bordered)
                    .disabled(isBusy || restoreVaultPath.isEmpty || restorePassphrase.isEmpty)
                }
            }
        }
        .formStyle(.grouped)
    }

    private func runExternalImport() async {
        isBusy = true
        statusBanner = nil
        errorMessage = nil
        defer { isBusy = false }
        do {
            let content = try String(contentsOfFile: importPath, encoding: .utf8)
            let res = try await state.importExternalProfiles(content: content, format: importFormat)
            importResult = res
            statusBanner = "Imported \(res.imported) connection(s) from \(res.format.uppercased())"
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runVaultExport() async {
        isBusy = true
        statusBanner = nil
        errorMessage = nil
        defer { isBusy = false }
        do {
            let vault = try await state.exportEncryptedVault(passphrase: exportPassphrase)
            let panel = NSSavePanel()
            panel.nameFieldStringValue = "tawon-workspace.tawonvault"
            if panel.runModal() == .OK, let url = panel.url {
                try vault.write(to: url, atomically: true, encoding: .utf8)
                statusBanner = "Saved encrypted vault to \(url.lastPathComponent)"
                exportPassphrase = ""
                exportPassphraseConfirm = ""
            }
        } catch {
            errorMessage = error.localizedDescription
        }
    }

    private func runVaultImport() async {
        isBusy = true
        statusBanner = nil
        errorMessage = nil
        defer { isBusy = false }
        do {
            let content = try String(contentsOfFile: restoreVaultPath, encoding: .utf8)
            let res = try await state.importEncryptedVault(vaultJSON: content, passphrase: restorePassphrase)
            statusBanner = "Restored \(res.connectionsImported) connection(s) and \(res.snippetsImported) snippet(s)"
            restorePassphrase = ""
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
