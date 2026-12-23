import SwiftUI

struct QueryConsolePane: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab

    var body: some View {
        VStack(spacing: 0) {
            EditorToolbar(state: state, tab: tab)
            // One split view for both states, so opening the results never rebuilds the editor and its undo history.
            VSplitView {
                SQLCodeEditorView(
                    tab: tab,
                    catalog: tab.connectionId.flatMap { state.completionCatalogByConn[$0] },
                    fontSize: CGFloat(state.workspaceSettings.editorFontSize),
                    indentWidth: state.workspaceSettings.editorTabSize,
                    wrapsLines: state.wrapsEditorLines,
                    onCommand: { state.perform($0) },
                    onFocus: { state.focusArea = .editor }
                )
                .id(tab.id)
                .frame(minHeight: 90, maxHeight: .infinity)

                if tab.showResultsPane {
                    ResultAreaView(state: state, tab: tab)
                        .frame(minHeight: 120, idealHeight: 320, maxHeight: .infinity)
                }
            }
        }
        .task(id: LintKey(tab: tab.id, sql: tab.sqlText)) {
            try? await Task.sleep(for: .milliseconds(350))
            if !Task.isCancelled { await state.lintSQL(in: tab) }
        }
    }
}

private struct LintKey: Hashable {
    let tab: UUID
    let sql: String
}

/// Run controls on the left, context on the right. Text transforms live in one menu and on their shortcuts.
private struct EditorToolbar: View {
    @Bindable var state: AppState
    @Bindable var tab: WorkspaceTab
    @LocalState private var showDiagnostics = false
    @LocalState private var lineNumber = ""

    private var connection: ConnectionConfig? { state.connection(for: tab.connectionId) }

    var body: some View {
        let isProduction = connection?.environment == .production
        HStack(spacing: 2) {
            if tab.isRunning {
                ChromeIconButton(icon: "stop.fill", help: "Stop", tint: TawonTheme.prodRed) { state.stop(tab) }
                    .disabled(tab.activeRequestId == nil)
            } else {
                button("play.fill", .execute, isProduction ? "Execute on production" : nil, tint: isProduction ? TawonTheme.prodRed : TawonTheme.runGreen)
            }
            Group {
                button("forward.fill", .executeAll)
                button("arrow.triangle.branch", .explain)
            }
            .disabled(tab.isRunning)
            button("wand.and.stars", .formatSQL)
            Menu {
                Section {
                    commands(.toggleLineComment, .compressSQL, .expandStar, .uppercaseKeywords, .lowercaseKeywords, .pasteAsInCondition)
                }
                Section {
                    Button(AppCommand.save.help("Save to SQL Library")) { state.perform(.save) }
                    Button("Open SQL File…") { state.openSQLFile() }
                    Button("Save as SQL File…") { state.saveSQLFile(tab) }
                }
                Section {
                    Button("Column Lineage…") { state.openLineageAnalyzer(sql: tab.sqlText) }
                    Button("Query Profiler…") { state.showBenchmarkSheet = true }
                }
                Toggle("Word Wrap", isOn: $state.wrapsEditorLines)
                Toggle("Show Results", isOn: $tab.showResultsPane)
            } label: {
                ChromeGlyph(icon: "ellipsis")
            }
            .chromeMenu()
            .help("More")

            ToolbarSeparator()
            transactionControls
            Spacer(minLength: 8)

            if !tab.lintIssues.isEmpty { diagnosticsButton }
            ConnectionPickerButton(state: state, tab: tab)
            DatabasePickerButton(state: state, tab: tab)
            if supportsSchemas { SchemaPickerButton(state: state, tab: tab) }
        }
        .padding(.horizontal, 8)
        .frame(height: 36)
        .overlay(alignment: .bottom) { HairlineDivider() }
        .popover(isPresented: $tab.showGoToLine, arrowEdge: .bottom) {
            TextField("Line number", text: $lineNumber)
                .textFieldStyle(.roundedBorder)
                .frame(width: 140)
                .padding(10)
                .onSubmit {
                    tab.showGoToLine = false
                    if let number = Int(lineNumber.trimmingCharacters(in: .whitespaces)) { tab.editor?.goToLine(number) }
                    lineNumber = ""
                }
        }
    }

    private func commands(_ list: AppCommand...) -> some View {
        ForEach(list, id: \.self) { command in Button(command.help()) { state.perform(command) } }
    }

    private var supportsSchemas: Bool {
        connection.flatMap { state.engineSpec(for: $0.engine) }?.capabilities.schemas == true
    }

    private func button(_ icon: String, _ command: AppCommand, _ title: String? = nil, tint: Color = TawonTheme.foreground) -> some View {
        ChromeIconButton(icon: icon, help: command.help(title), tint: tint) { state.perform(command) }
    }

    private var diagnosticsButton: some View {
        let hasError = tab.lintIssues.contains { $0.severity == "error" }
        return ChromeIconButton(
            icon: "exclamationmark.triangle.fill",
            help: tab.lintIssues.count == 1 ? "1 problem" : "\(tab.lintIssues.count) problems",
            glyph: 12, tint: hasError ? TawonTheme.prodRed : TawonTheme.warningAmber
        ) {
            showDiagnostics.toggle()
        }
        .popover(isPresented: $showDiagnostics, arrowEdge: .bottom) {
            ScrollView {
                VStack(alignment: .leading, spacing: 2) {
                    ForEach(tab.lintIssues) { issue in
                        Button {
                            showDiagnostics = false
                            tab.editor?.goToLine(issue.line)
                        } label: {
                            HStack(alignment: .firstTextBaseline, spacing: 8) {
                                Image(systemName: issue.severity == "error" ? "xmark.octagon.fill" : (issue.severity == "warning" ? "exclamationmark.triangle.fill" : "info.circle.fill"))
                                    .foregroundStyle(issue.severity == "error" ? TawonTheme.prodRed : (issue.severity == "warning" ? TawonTheme.warningAmber : TawonTheme.sky))
                                Text(issue.message).multilineTextAlignment(.leading).fixedSize(horizontal: false, vertical: true)
                                Spacer(minLength: 8)
                                Text("Line \(issue.line)").foregroundStyle(TawonTheme.mutedForeground)
                            }
                            .font(.system(size: 12))
                            .padding(6)
                        }
                        .buttonStyle(ChromeButtonStyle())
                    }
                }
                .padding(8)
            }
            .frame(width: 380)
            .frame(maxHeight: 300)
        }
    }

    @ViewBuilder
    private var transactionControls: some View {
        Button {
            Task { await state.toggleTransactionMode(in: tab) }
        } label: {
            Text("Tx: \(tab.txAutoCommit ? "A" : "M")")
                .font(.system(size: 12))
                .foregroundStyle(tab.txAutoCommit ? TawonTheme.foreground : TawonTheme.orange)
                .padding(.horizontal, 6)
                .frame(height: 24)
        }
        .buttonStyle(ChromeButtonStyle(isActive: !tab.txAutoCommit))
        .help(tab.txAutoCommit ? "Auto commit. Click for a manual transaction." : "Manual transaction. Click to roll back and return to auto commit.")
        .disabled(tab.isRunning)
        if tab.txActive {
            Button {
                Task { await state.commitTransaction(in: tab) }
            } label: {
                ChromeLabel(icon: "checkmark", title: tab.txStatementCount > 0 ? "Commit (\(tab.txStatementCount))" : "Commit", height: 24, glyph: 11, tint: TawonTheme.runGreen)
            }
            .buttonStyle(ChromeButtonStyle())
            Button {
                Task { await state.rollbackTransaction(in: tab) }
            } label: {
                ChromeLabel(icon: "arrow.uturn.backward", title: "Rollback", height: 24, glyph: 11, tint: TawonTheme.prodRed)
            }
            .buttonStyle(ChromeButtonStyle())
        }
    }
}
