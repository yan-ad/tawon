import AppKit
import SwiftUI

/// Every keyboard-driven action. Menus, the SQL editor, and the grid all read their shortcuts from here.
enum AppCommand: String, CaseIterable {
    // Run
    case execute, executeAll, executeInNewResultTab, explain
    // SQL text
    case formatSQL, compressSQL, expandStar, toggleLineComment, toggleBlockComment
    case uppercaseKeywords, lowercaseKeywords, pasteAsInCondition
    // Lines
    case insertLineBelow, joinLines, duplicateLine, deleteLine
    case moveLineUp, moveLineDown, copyLineUp, copyLineDown, outdent
    // Selection
    case selectStatement, previousStatement, nextStatement, statementStart
    case uppercaseSelection, lowercaseSelection, toggleCase, cycleNamingStyle
    // Navigation in the editor
    case goToLine, lastEditLocation, toggleBookmark, nextBookmark, previousBookmark, triggerCompletion
    // Shared
    case save, find, replace, refresh
    // Workspace
    case newQuery, quickOpen, globalSearch, settings, toggleSidebar
    case closeTab, closeOtherTabs, reopenClosedTab, closeWindow
    case nextTab, previousTab, tabHistoryBack, tabHistoryForward, tabSwitcher, tabSwitcherBack
    case pickConnection, pickDatabase, pickSchema
    case zoomIn, zoomOut, zoomReset
    // Sidebar and tables
    case editTableStructure, viewTableStructure, createTable, createDatabase

    var title: String {
        switch self {
        case .execute: "Execute SQL"
        case .executeAll: "Execute All SQL"
        case .executeInNewResultTab: "Execute SQL in New Result Tab"
        case .explain: "Explain Plan"
        case .formatSQL: "Format SQL"
        case .compressSQL: "Compress SQL"
        case .expandStar: "Expand * to Columns"
        case .toggleLineComment: "Toggle Line Comment"
        case .toggleBlockComment: "Toggle Block Comment"
        case .uppercaseKeywords: "Use Upper-Case SQL Keywords"
        case .lowercaseKeywords: "Use Lower-Case SQL Keywords"
        case .pasteAsInCondition: "Paste as IN Condition"
        case .insertLineBelow: "Insert Line Below"
        case .joinLines: "Join Lines"
        case .duplicateLine: "Duplicate Current Line or Row"
        case .deleteLine: "Delete Current Line"
        case .moveLineUp: "Move Line Up"
        case .moveLineDown: "Move Line Down"
        case .copyLineUp: "Copy Line Up"
        case .copyLineDown: "Copy Line Down"
        case .outdent: "Indent Less"
        case .selectStatement: "Select Current Statement"
        case .previousStatement: "Previous Statement"
        case .nextStatement: "Next Statement"
        case .statementStart: "Go to Statement Start"
        case .uppercaseSelection: "Uppercase Selection"
        case .lowercaseSelection: "Lowercase Selection"
        case .toggleCase: "Toggle Case"
        case .cycleNamingStyle: "Cycle Naming Style"
        case .goToLine: "Go to Line…"
        case .lastEditLocation: "Go to Last Edit Location"
        case .toggleBookmark: "Toggle Bookmark"
        case .nextBookmark: "Next Bookmark"
        case .previousBookmark: "Previous Bookmark"
        case .triggerCompletion: "Trigger Completion"
        case .save: "Save"
        case .find: "Find"
        case .replace: "Replace or Reload"
        case .refresh: "Refresh Data"
        case .newQuery: "New Query"
        case .quickOpen: "Quick Open…"
        case .globalSearch: "Global Search…"
        case .settings: "Settings…"
        case .toggleSidebar: "Toggle Sidebar"
        case .closeTab: "Close Tab"
        case .closeOtherTabs: "Close Other Tabs"
        case .reopenClosedTab: "Reopen Closed Tab"
        case .closeWindow: "Close Window"
        case .nextTab: "Next Tab"
        case .previousTab: "Previous Tab"
        case .tabHistoryBack: "Back in Tab History"
        case .tabHistoryForward: "Forward in Tab History"
        case .tabSwitcher: "Switch Tab"
        case .tabSwitcherBack: "Switch Tab Backward"
        case .pickConnection: "Choose Connection…"
        case .pickDatabase: "Choose Database…"
        case .pickSchema: "Choose Schema…"
        case .zoomIn: "Increase Editor Text Size"
        case .zoomOut: "Decrease Editor Text Size"
        case .zoomReset: "Reset Editor Text Size"
        case .editTableStructure: "Edit Table Structure"
        case .viewTableStructure: "Edit Structure of Selected Table"
        case .createTable: "New Table…"
        case .createDatabase: "New Database…"
        }
    }

    /// Defaults follow DBX's macOS key map.
    var shortcut: KeyboardShortcut? {
        switch self {
        case .execute: .init(.return)
        case .executeAll: .init("x", modifiers: .option)
        case .executeInNewResultTab: .init("\\")
        case .explain: .init("e")
        case .formatSQL: .init("f", modifiers: [.command, .shift])
        case .compressSQL, .uppercaseKeywords, .lowercaseKeywords, .pasteAsInCondition: nil
        case .expandStar: .init("x", modifiers: [.command, .shift])
        case .toggleLineComment: .init("/")
        case .toggleBlockComment: .init("a", modifiers: [.shift, .option])
        case .insertLineBelow: .init(.return, modifiers: .shift)
        case .joinLines: .init("j")
        case .duplicateLine: .init("d")
        case .deleteLine: .init("k", modifiers: [.command, .shift])
        case .moveLineUp: .init(.upArrow, modifiers: .option)
        case .moveLineDown: .init(.downArrow, modifiers: .option)
        case .copyLineUp: .init(.upArrow, modifiers: [.shift, .option])
        case .copyLineDown: .init(.downArrow, modifiers: [.shift, .option])
        case .outdent: .init(.tab, modifiers: .shift)
        case .selectStatement: .init("e", modifiers: [.command, .shift])
        case .previousStatement: .init(.upArrow, modifiers: [.control, .shift])
        case .nextStatement: .init(.downArrow, modifiers: [.control, .shift])
        case .statementStart: .init(.home, modifiers: .option)
        case .uppercaseSelection: .init("u", modifiers: [.shift, .option])
        case .lowercaseSelection: .init("l", modifiers: [.shift, .option])
        case .toggleCase: .init("u", modifiers: [.command, .shift])
        case .cycleNamingStyle: .init("c", modifiers: [.shift, .option])
        case .goToLine: .init("g", modifiers: [.command, .option])
        case .lastEditLocation: .init(.delete, modifiers: [.command, .shift])
        case .toggleBookmark: .init(Self.functionKey(NSF2FunctionKey))
        case .nextBookmark: .init(Self.functionKey(NSF2FunctionKey), modifiers: [])
        case .previousBookmark: .init(Self.functionKey(NSF2FunctionKey), modifiers: .shift)
        case .triggerCompletion: .init("/", modifiers: .option)
        case .save: .init("s")
        case .find: .init("f")
        case .replace: .init("r")
        case .refresh: .init(Self.functionKey(NSF5FunctionKey), modifiers: [])
        case .newQuery: .init("t")
        case .quickOpen: .init("p")
        case .globalSearch: .init("f", modifiers: [.command, .option])
        case .settings: .init(",")
        case .toggleSidebar: .init("b")
        case .closeTab: .init("w")
        case .closeOtherTabs: .init("w", modifiers: [.command, .option])
        case .reopenClosedTab: .init("t", modifiers: [.command, .shift])
        case .closeWindow: .init("w", modifiers: [.command, .shift])
        case .nextTab: .init("]", modifiers: [.command, .shift])
        case .previousTab: .init("[", modifiers: [.command, .shift])
        case .tabHistoryBack: .init(.leftArrow, modifiers: [.control, .option])
        case .tabHistoryForward: .init(.rightArrow, modifiers: [.control, .option])
        case .tabSwitcher: .init(.tab, modifiers: .control)
        case .tabSwitcherBack: .init(.tab, modifiers: [.control, .shift])
        case .pickConnection: .init("c", modifiers: [.command, .option])
        case .pickDatabase: .init("d", modifiers: [.command, .option])
        case .pickSchema: .init("s", modifiers: [.command, .option])
        case .zoomIn: .init("=")
        case .zoomOut: .init("-")
        case .zoomReset: .init("0")
        case .editTableStructure: .init("d", modifiers: [.command, .shift])
        case .viewTableStructure: .init(Self.functionKey(NSF4FunctionKey), modifiers: [])
        case .createTable: .init("n", modifiers: [.command, .option])
        case .createDatabase: .init(Self.functionKey(NSF4FunctionKey), modifiers: .shift)
        }
    }

    /// Commands the SQL editor claims while it has keyboard focus, before the menu bar sees the key.
    static let editorScope: [AppCommand] = [
        .execute, .executeAll, .executeInNewResultTab, .explain, .formatSQL, .expandStar,
        .toggleLineComment, .toggleBlockComment, .insertLineBelow, .joinLines, .duplicateLine, .deleteLine,
        .moveLineUp, .moveLineDown, .copyLineUp, .copyLineDown, .outdent,
        .selectStatement, .previousStatement, .nextStatement, .statementStart,
        .uppercaseSelection, .lowercaseSelection, .toggleCase, .cycleNamingStyle,
        .goToLine, .lastEditLocation, .toggleBookmark, .nextBookmark, .previousBookmark, .triggerCompletion
    ]

    static func editorCommand(for event: NSEvent) -> AppCommand? {
        editorScope.first { $0.matches(event) }
    }

    func matches(_ event: NSEvent) -> Bool {
        guard let shortcut else { return false }
        // Arrow, Home, and F keys only keep their function-key character here; the modifier-free lookup
        // below returns a control code for them.
        let raw = event.charactersIgnoringModifiers ?? ""
        let isFunctionKey = raw.unicodeScalars.first.map { (0xF700...0xF8FF).contains($0.value) } ?? false
        guard let pressed = isFunctionKey ? raw : event.characters(byApplyingModifiers: [])?.lowercased() else { return false }
        let flags = event.modifierFlags
        guard shortcut.modifiers.contains(.command) == flags.contains(.command),
              shortcut.modifiers.contains(.shift) == flags.contains(.shift),
              shortcut.modifiers.contains(.option) == flags.contains(.option),
              shortcut.modifiers.contains(.control) == flags.contains(.control) else { return false }
        let normalized = pressed == "\u{7F}" ? "\u{8}" : (pressed == "\u{3}" ? "\r" : pressed)
        return normalized == String(shortcut.key.character)
    }

    /// False for keys that would also type or navigate in ordinary text fields.
    var isMenuKey: Bool {
        guard let shortcut else { return true }
        let scalar = Int(shortcut.key.character.unicodeScalars.first?.value ?? 0)
        return shortcut.modifiers.contains(.command) || shortcut.modifiers.contains(.control)
            || (NSF1FunctionKey...NSF12FunctionKey).contains(scalar)
    }

    /// "⇧⌘F"-style text for tooltips.
    var keyLabel: String {
        guard let shortcut else { return "" }
        var label = ""
        if shortcut.modifiers.contains(.control) { label += "⌃" }
        if shortcut.modifiers.contains(.option) { label += "⌥" }
        if shortcut.modifiers.contains(.shift) { label += "⇧" }
        if shortcut.modifiers.contains(.command) { label += "⌘" }
        switch shortcut.key {
        case .return: label += "↩"
        case .tab: label += "⇥"
        case .delete: label += "⌫"
        case .upArrow: label += "↑"
        case .downArrow: label += "↓"
        case .leftArrow: label += "←"
        case .rightArrow: label += "→"
        case .home: label += "↖"
        default:
            let scalar = Int(shortcut.key.character.unicodeScalars.first?.value ?? 0)
            label += (NSF1FunctionKey...NSF12FunctionKey).contains(scalar)
                ? "F\(scalar - NSF1FunctionKey + 1)"
                : String(shortcut.key.character).uppercased()
        }
        return label
    }

    func help(_ text: String? = nil) -> String {
        keyLabel.isEmpty ? (text ?? title) : "\(text ?? title) (\(keyLabel))"
    }

    private static func functionKey(_ code: Int) -> KeyEquivalent {
        KeyEquivalent(Character(UnicodeScalar(UInt32(code))!))
    }
}
