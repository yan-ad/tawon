import AppKit
import SwiftUI

@main
public struct TawonDesktopApp: App {
    @LocalState private var state = AppState()

    public init() {}

    public var body: some Scene {
        WindowGroup("Tawon") {
            WorkspaceView(state: state)
                .navigationTitle("")
                .preferredColorScheme(state.appearance.colorScheme)
                .frame(minWidth: 1080, minHeight: 660)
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
        .windowToolbarStyle(.unified(showsTitle: false))
        .defaultSize(width: 1280, height: 800)
        .commands {
            CommandGroup(replacing: .appSettings) {
                Button("Settings…") {
                    state.showSettingsSheet = true
                }
                .keyboardShortcut(",", modifiers: .command)
            }

            CommandGroup(replacing: .newItem) {
                Button("New Query Console") {
                    state.openNewQueryTab()
                }
                .keyboardShortcut("n", modifiers: .command)

                Button("New Connection…") {
                    state.editingConnection = nil
                    state.showConnectionSheet = true
                }
                .keyboardShortcut("n", modifiers: [.command, .shift])

                Divider()

                Button("Close Tab") {
                    if let active = state.activeTab {
                        state.closeTab(active)
                    }
                }
                .keyboardShortcut("w", modifiers: .command)
            }

            CommandMenu("Query") {
                Button("Run Statement") {
                    if let active = state.activeTab, active.kind == .queryConsole {
                        Task { await state.executeActiveStatement(in: active, sqlOverride: nil) }
                    }
                }
                .keyboardShortcut(.return, modifiers: .command)

                Button("Explain Query Plan") {
                    if let active = state.activeTab, active.kind == .queryConsole {
                        Task { await state.explainActiveStatement(in: active) }
                    }
                }
                .keyboardShortcut("e", modifiers: [.command, .shift])

                Button("Format SQL") {
                    if let active = state.activeTab, active.kind == .queryConsole {
                        state.formatSQL(in: active)
                    }
                }
                .keyboardShortcut("l", modifiers: [.command, .option])

                Divider()

                Button("Command Palette…") {
                    state.showCommandPalette = true
                }
                .keyboardShortcut("k", modifiers: .command)

                Button("Query Profiler & Benchmark…") {
                    state.showBenchmarkSheet = true
                }
                .keyboardShortcut("b", modifiers: [.command, .shift])

                Button("Database Audit Trail…") {
                    state.showAuditLogSheet = true
                }
                .keyboardShortcut("l", modifiers: [.command, .shift])

                Button("Toggle Sidebar") {
                    state.sidebarVisible.toggle()
                }
                .keyboardShortcut("b", modifiers: .command)

                Button("Toggle History") {
                    state.showHistoryDrawer.toggle()
                }
                .keyboardShortcut("h", modifiers: [.command, .option])
            }
        }
    }
}
