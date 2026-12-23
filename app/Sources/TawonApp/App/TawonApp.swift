import AppKit
import SwiftUI

@main
public struct TawonDesktopApp: App {
    @LocalState private var state = AppState()

    public init() {
        // Tabs live inside the workspace, so the system's window tabs (and their menu items) are off.
        NSWindow.allowsAutomaticWindowTabbing = false
    }

    public var body: some Scene {
        Window("Tawon", id: "main") {
            WorkspaceView(state: state)
                .preferredColorScheme(state.appearance.colorScheme)
                .frame(minWidth: 900, minHeight: 560)
                .task {
                    await state.bootstrap()
                }
                .onReceive(NotificationCenter.default.publisher(for: NSApplication.willTerminateNotification)) { _ in
                    Task { await state.shutdown() }
                }
                .onOpenURL { url in
                    Task { await state.handleDeepLink(url: url) }
                }
        }
        .windowStyle(.hiddenTitleBar)
        .defaultSize(width: 1280, height: 800)
        .commands { WorkspaceCommands(state: state) }
    }
}

private struct WorkspaceCommands: Commands {
    let state: AppState

    private var isQueryTab: Bool { state.activeTab?.kind == .queryConsole }

    var body: some Commands {
        CommandGroup(replacing: .appSettings) { item(.settings) }

        CommandGroup(replacing: .newItem) {
            item(.newQuery)
            Button("New Connection…") { state.newConnection() }
            item(.createDatabase)
            item(.createTable)
            Divider()
            Button("Open SQL File…") { state.openSQLFile() }
            Button("Open Data File…") { state.openDataFile() }
            item(.save)
            Divider()
            item(.closeTab)
            item(.closeOtherTabs)
            item(.reopenClosedTab).disabled(state.closedTabs.isEmpty)
        }
        CommandGroup(replacing: .saveItem) { item(.closeWindow) }

        CommandGroup(after: .pasteboard) {
            Divider()
            item(.find)
            item(.replace)
            item(.globalSearch)
        }

        CommandGroup(replacing: .sidebar) {
            item(.toggleSidebar)
            Button("SQL Library") { state.toggle(.sqlLibrary) }
            Button("SQL Files") { state.toggle(.sqlFiles) }
            Button("Query History") { state.toggle(.history) }
            Divider()
            item(.zoomIn)
            item(.zoomOut)
            item(.zoomReset)
            Divider()
        }

        CommandMenu("Query") {
            Group {
                item(.execute)
                item(.executeAll)
                item(.executeInNewResultTab)
                item(.explain)
                Divider()
                item(.pickConnection)
                item(.pickDatabase)
                item(.pickSchema)
            }
            .disabled(!isQueryTab)
            Divider()
            item(.refresh)
            item(.editTableStructure)
            item(.viewTableStructure)
        }

        CommandMenu("SQL") {
            Group {
                Section {
                    items(.formatSQL, .compressSQL, .expandStar, .uppercaseKeywords, .lowercaseKeywords, .pasteAsInCondition)
                }
                Section { items(.toggleLineComment, .toggleBlockComment) }
                Menu("Lines") {
                    items(.insertLineBelow, .joinLines, .duplicateLine, .deleteLine)
                    Divider()
                    items(.moveLineUp, .moveLineDown, .copyLineUp, .copyLineDown, .outdent)
                }
                Menu("Selection") {
                    items(.selectStatement)
                    Divider()
                    items(.uppercaseSelection, .lowercaseSelection, .toggleCase, .cycleNamingStyle)
                }
                Menu("Go") {
                    items(.goToLine, .lastEditLocation)
                    Divider()
                    items(.previousStatement, .nextStatement, .statementStart)
                    Divider()
                    items(.toggleBookmark, .nextBookmark, .previousBookmark)
                }
                item(.triggerCompletion)
            }
            .disabled(!isQueryTab && state.activeTab?.kind != .tableData)
        }

        CommandGroup(before: .windowList) {
            item(.quickOpen)
            Divider()
            items(.nextTab, .previousTab, .tabSwitcher, .tabSwitcherBack, .tabHistoryBack, .tabHistoryForward)
            Menu("Select Tab") {
                ForEach(1..<10) { number in
                    Button(number == 9 ? "Last Tab" : "Tab \(number)") { state.selectTab(number: number) }
                        .keyboardShortcut(KeyEquivalent(Character("\(number)")))
                }
            }
            Divider()
        }
    }

    private func item(_ command: AppCommand) -> some View {
        // ⇧⇥ or ⌥/ as menu keys would be swallowed in every text field, so those stay with the editor and are only named here.
        Button(command.isMenuKey ? command.title : "\(command.title) (\(command.keyLabel))") { state.perform(command) }
            .keyboardShortcut(command.isMenuKey ? command.shortcut : nil)
    }

    private func items(_ commands: AppCommand...) -> some View {
        ForEach(commands, id: \.self) { item($0) }
    }
}
