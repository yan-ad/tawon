import SwiftUI

/// Native macOS 26 Liquid Glass Workspace & Editor Preferences sheet (⌘,).
public struct WorkspaceSettingsSheet: View {
    @Bindable public var state: AppState
    @Environment(\.dismiss) private var dismiss

    @LocalState private var draft: WorkspaceSettings
    @LocalState private var isSaving: Bool = false
    @LocalState private var savedBanner: String?
    @LocalState private var errorMessage: String?

    public init(state: AppState) {
        self.state = state
        _draft = State(initialValue: state.workspaceSettings)
    }

    public var body: some View {
        VStack(spacing: 0) {
            HStack {
                Label("Workspace Preferences", systemImage: "slider.horizontal.3")
                    .font(.headline)
                Spacer()
                Button("Reset Defaults") {
                    draft = .default
                }
                .buttonStyle(.bordered)
                .controlSize(.small)
                Button("Close") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }
            .padding(14)

            Divider()

            Form {
                Section("SQL Editor") {
                    HStack {
                        Text("Font Size")
                        Spacer()
                        Stepper("\(draft.editorFontSize) pt", value: $draft.editorFontSize, in: 10...24)
                    }
                    HStack {
                        Text("Indent Width")
                        Spacer()
                        Stepper("\(draft.editorTabSize) spaces", value: $draft.editorTabSize, in: 2...8)
                    }
                    Toggle("Auto-format SQL before saving snippets", isOn: $draft.autoFormatBeforeSave)
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Live Preview")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                        Text("SELECT id, email, tier FROM customers WHERE active = true ORDER BY id DESC;")
                            .font(.system(size: CGFloat(draft.editorFontSize), design: .monospaced))
                            .padding(8)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(Color.primary.opacity(0.05), in: RoundedRectangle(cornerRadius: 8))
                    }
                }

                Section("Query Execution & Data Grid") {
                    HStack {
                        Text("Default Row Limit")
                        Spacer()
                        Picker("", selection: $draft.defaultRowLimit) {
                            Text("100").tag(100)
                            Text("250").tag(250)
                            Text("500").tag(500)
                            Text("1,000").tag(1000)
                            Text("5,000").tag(5000)
                            Text("10,000").tag(10000)
                        }
                        .labelsHidden()
                        .frame(width: 120)
                    }
                    HStack {
                        Text("Query Timeout (seconds)")
                        Spacer()
                        Stepper("\(draft.queryTimeoutSeconds)s", value: $draft.queryTimeoutSeconds, in: 5...600, step: 5)
                    }
                    TextField("NULL Display Label", text: $draft.nullDisplayLabel, prompt: Text("NULL"))
                }

                Section("Safety & Write Guard") {
                    Picker("Default Write Policy", selection: $draft.safeWritePolicy) {
                        Text("Read Only (Block Writes)").tag("read_only")
                        Text("Safe Write (Guard Staging/Prod)").tag("safe_write")
                        Text("Full Access (High-Risk Allowed)").tag("high_risk_write")
                    }
                    Toggle("Require confirmation before destructive statements on Staging/Prod", isOn: $draft.confirmDestructive)
                }
            }
            .formStyle(.grouped)

            Divider()

            HStack {
                if let banner = savedBanner {
                    Label(banner, systemImage: "checkmark.circle.fill")
                        .font(.caption)
                        .foregroundStyle(TawonTheme.runGreen)
                } else if let err = errorMessage {
                    Label(err, systemImage: "exclamationmark.triangle.fill")
                        .font(.caption)
                        .foregroundStyle(TawonTheme.prodRed)
                }
                Spacer()
                Button {
                    Task { await save() }
                } label: {
                    if isSaving {
                        ProgressView().controlSize(.small)
                    } else {
                        Text("Save Preferences")
                    }
                }
                .buttonStyle(.borderedProminent)
                .keyboardShortcut(.defaultAction)
                .disabled(isSaving)
            }
            .padding(14)
        }
        .frame(width: 560, height: 540)
    }

    private func save() async {
        isSaving = true
        savedBanner = nil
        errorMessage = nil
        defer { isSaving = false }
        do {
            let saved = try await state.saveWorkspaceSettings(draft)
            draft = saved
            savedBanner = "Preferences saved"
        } catch {
            errorMessage = error.localizedDescription
        }
    }
}
