import AppKit
import SwiftUI

/// Native AppKit SQL editor with:
/// - Side-by-side clipped gutter NSView + NSScrollView (zero NSRulerView overlap bugs!)
/// - Full TextKit stack retained cleanly via SQLTextView(frame:)
/// - Adaptive Dark/Light SQL syntax highlighting
/// - Active statement teal/green bounding frame + clickable gutter play triangle
/// - Cmd+Enter statement-at-caret execution + schema-aware completion
struct SQLCodeEditorView: NSViewRepresentable {
    let tab: WorkspaceTab
    var catalog: CompletionCatalog?
    var fontSize: CGFloat
    var indentWidth: Int
    var wrapsLines: Bool
    var onCommand: (AppCommand) -> Void
    var onFocus: () -> Void

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: SQLCodeEditorContainerView, context: Context) -> CGSize? {
        CGSize(
            width: max(proposal.width ?? 600, 100),
            height: max(proposal.height ?? 320, 80)
        )
    }

    func makeNSView(context: Context) -> SQLCodeEditorContainerView {
        let initialRect = NSRect(x: 0, y: 0, width: 640, height: 360)
        let container = SQLCodeEditorContainerView(frame: initialRect)
        let scrollView = container.scrollView

        scrollView.hasVerticalScroller = true
        scrollView.hasHorizontalScroller = true
        scrollView.autohidesScrollers = true
        scrollView.borderType = .noBorder
        scrollView.drawsBackground = true
        scrollView.backgroundColor = TawonTheme.nsEditorBg
        scrollView.automaticallyAdjustsContentInsets = false
        scrollView.contentInsets = NSEdgeInsetsZero
        scrollView.contentView.postsBoundsChangedNotifications = true

        let textView = SQLTextView(frame: NSRect(x: 0, y: 0, width: 580, height: 360))
        // Statement frames and the gutter need NSLayoutManager. Asking for it here moves the view to TextKit 1
        // up front; the first ask used to come mid-draw, which left the text blank until the next redraw.
        _ = textView.layoutManager
        textView.textContainer?.widthTracksTextView = true
        textView.textContainer?.containerSize = NSSize(width: 580, height: CGFloat.greatestFiniteMagnitude)
        textView.minSize = NSSize(width: 0, height: 360)
        textView.maxSize = NSSize(width: CGFloat.greatestFiniteMagnitude, height: CGFloat.greatestFiniteMagnitude)
        textView.isVerticallyResizable = true
        textView.isHorizontallyResizable = false
        textView.autoresizingMask = [.width]

        let paragraph = NSMutableParagraphStyle()
        paragraph.lineSpacing = 3
        textView.defaultParagraphStyle = paragraph
        textView.font = NSFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
        textView.textColor = TawonTheme.nsSyntaxPunctuation
        textView.insertionPointColor = TawonTheme.nsCaret
        textView.selectedTextAttributes = [
            .backgroundColor: NSColor.selectedTextBackgroundColor
        ]

        textView.isRichText = false
        textView.allowsUndo = true
        textView.usesFindBar = true
        textView.isIncrementalSearchingEnabled = true
        textView.isAutomaticQuoteSubstitutionEnabled = false
        textView.isAutomaticDashSubstitutionEnabled = false
        textView.isAutomaticSpellingCorrectionEnabled = false
        textView.isAutomaticTextReplacementEnabled = false
        textView.smartInsertDeleteEnabled = false
        textView.textContainerInset = NSSize(width: 10, height: 10)
        textView.drawsBackground = true
        textView.backgroundColor = TawonTheme.nsEditorBg
        textView.delegate = context.coordinator
        textView.onCommand = { [weak coordinator = context.coordinator] command in
            coordinator?.parent.onCommand(command)
        }
        textView.onFocus = { [weak coordinator = context.coordinator] in
            coordinator?.parent.onFocus()
        }
        textView.indentWidth = indentWidth
        textView.completionProvider = { [weak coordinator = context.coordinator] in
            coordinator?.buildCompletionCandidates() ?? []
        }

        scrollView.documentView = textView

        container.gutterView.textView = textView
        container.gutterView.onClickRun = { [weak tv = textView] in
            tv?.onCommand?(.execute)
        }

        context.coordinator.observeScroll(clipView: scrollView.contentView, gutter: container.gutterView)
        context.coordinator.textView = textView
        context.coordinator.gutterView = container.gutterView

        textView.string = tab.sqlText
        SQLSyntaxHighlighter.highlight(textView: textView)
        textView.setWrapsLines(wrapsLines)
        let length = (tab.sqlText as NSString).length
        let saved = tab.editorSelection ?? NSRange(location: length, length: 0)
        if NSMaxRange(saved) <= length { textView.setSelectedRange(saved) }
        tab.editor = textView
        DispatchQueue.main.async { [weak textView] in
            guard let textView, let window = textView.window, window.attachedSheet == nil else { return }
            window.makeFirstResponder(textView)
            textView.scrollRangeToVisible(textView.selectedRange())
        }

        return container
    }

    func updateNSView(_ nsView: SQLCodeEditorContainerView, context: Context) {
        context.coordinator.parent = self
        guard let textView = nsView.scrollView.documentView as? SQLTextView else { return }
        if textView.font?.pointSize != fontSize {
            textView.font = NSFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
            SQLSyntaxHighlighter.highlight(textView: textView)
            textView.needsDisplay = true
            nsView.gutterView.needsDisplay = true
        }
        textView.indentWidth = indentWidth
        if textView.wrapsLines != wrapsLines {
            textView.setWrapsLines(wrapsLines)
            nsView.needsLayout = true
        }
        let text = tab.sqlText
        if textView.string != text {
            // Goes through the undo stack, so formatting or loading a snippet can be undone.
            let caret = min(textView.selectedRange().location, (text as NSString).length)
            textView.apply(SQLTextCommands.Edit(text: text, selection: NSRange(location: caret, length: 0)))
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTextViewDelegate {
        var parent: SQLCodeEditorView
        weak var textView: SQLTextView?
        weak var gutterView: LineNumberGutterView?
        private var boundsObserver: NSObjectProtocol?

        init(_ parent: SQLCodeEditorView) {
            self.parent = parent
        }

        isolated deinit {
            if let obs = boundsObserver {
                NotificationCenter.default.removeObserver(obs)
            }
        }

        func observeScroll(clipView: NSClipView, gutter: LineNumberGutterView) {
            boundsObserver = NotificationCenter.default.addObserver(
                forName: NSView.boundsDidChangeNotification,
                object: clipView,
                queue: .main
            ) { [weak gutter] _ in
                MainActor.assumeIsolated {
                    gutter?.needsDisplay = true
                }
            }
        }

        func textDidChange(_ notification: Notification) {
            guard let tv = notification.object as? SQLTextView else { return }
            if parent.tab.sqlText != tv.string {
                parent.tab.sqlText = tv.string
                parent.tab.isModified = true
            }
            SQLSyntaxHighlighter.highlight(textView: tv)
            tv.needsDisplay = true
            gutterView?.needsDisplay = true
        }

        func textViewDidChangeSelection(_ notification: Notification) {
            guard let tv = notification.object as? SQLTextView else { return }
            parent.tab.editorSelection = tv.selectedRange()
            tv.needsDisplay = true
            gutterView?.needsDisplay = true
        }

        func textView(
            _ textView: NSTextView,
            completions words: [String],
            forPartialWordRange charRange: NSRange,
            indexOfSelectedItem index: UnsafeMutablePointer<Int>?
        ) -> [String] {
            let nsText = textView.string as NSString
            let prefix = nsText.substring(with: charRange).lowercased()
            let all = buildCompletionCandidates()
            let matches = all.filter { $0.lowercased().hasPrefix(prefix) }
            return Array(matches.prefix(40))
        }

        func buildCompletionCandidates() -> [String] {
            var set = Set(SQLSyntaxHighlighter.keywords)
            if let cat = parent.catalog {
                for s in cat.schemas { set.insert(s) }
                for t in cat.tables { set.insert(t.name) }
                for (_, cols) in cat.columns {
                    for c in cols { set.insert(c) }
                }
            }
            return set.sorted()
        }
    }
}

/// Hard-clipped host NSView placing LineNumberGutterView and NSScrollView side-by-side.
final class SQLCodeEditorContainerView: NSView {
    let gutterWidth: CGFloat = 58
    let gutterView: LineNumberGutterView
    let scrollView: NSScrollView

    override init(frame frameRect: NSRect) {
        self.gutterView = LineNumberGutterView(frame: NSRect(x: 0, y: 0, width: 58, height: frameRect.height))
        self.scrollView = NSScrollView(frame: NSRect(x: 58, y: 0, width: max(frameRect.width - 58, 100), height: frameRect.height))
        super.init(frame: frameRect)
        self.wantsLayer = true
        self.clipsToBounds = true
        self.addSubview(gutterView)
        self.addSubview(scrollView)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) not supported") }

    override func layout() {
        super.layout()
        gutterView.frame = NSRect(x: 0, y: 0, width: gutterWidth, height: bounds.height)
        scrollView.frame = NSRect(x: gutterWidth, y: 0, width: max(bounds.width - gutterWidth, 60), height: bounds.height)
        if let tv = scrollView.documentView as? SQLTextView {
            let contentWidth = max(scrollView.contentSize.width, 100)
            let contentHeight = max(scrollView.contentSize.height, 100)
            tv.minSize = NSSize(width: contentWidth, height: contentHeight)
            let width = tv.wrapsLines ? contentWidth : max(tv.frame.width, contentWidth)
            if tv.frame.width != width || tv.frame.height < contentHeight {
                tv.frame = NSRect(x: 0, y: 0, width: width, height: max(tv.frame.height, contentHeight))
            }
        }
        gutterView.needsDisplay = true
    }

    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        if let tv = scrollView.documentView as? NSTextView {
            SQLSyntaxHighlighter.highlight(textView: tv)
            tv.needsDisplay = true
        }
        gutterView.needsDisplay = true
    }
}

/// Custom NSTextView that draws current-line tint and active SQL statement bounding frame.
final class SQLTextView: NSTextView {
    var onCommand: ((AppCommand) -> Void)?
    var onFocus: (() -> Void)?
    var completionProvider: (() -> [String])?
    var indentWidth = 4
    private(set) var wrapsLines = true
    /// Character offsets of bookmarked lines.
    private(set) var bookmarks: [Int] = []
    private var lastEditLocation: Int?
    private var cachedStatements: [NSRange]?

    override var string: String {
        didSet { cachedStatements = nil }
    }

    override func shouldChangeText(in affectedCharRange: NSRange, replacementString: String?) -> Bool {
        let allowed = super.shouldChangeText(in: affectedCharRange, replacementString: replacementString)
        if allowed, let replacementString {
            let delta = replacementString.utf16.count - affectedCharRange.length
            bookmarks = bookmarks.map { $0 >= NSMaxRange(affectedCharRange) ? $0 + delta : min($0, affectedCharRange.location) }
            lastEditLocation = affectedCharRange.location + replacementString.utf16.count
        }
        return allowed
    }

    override func didChangeText() {
        cachedStatements = nil
        super.didChangeText()
    }

    override func becomeFirstResponder() -> Bool {
        let accepted = super.becomeFirstResponder()
        if accepted { onFocus?() }
        return accepted
    }

    func setWrapsLines(_ wraps: Bool) {
        wrapsLines = wraps
        guard let textContainer else { return }
        textContainer.widthTracksTextView = wraps
        isHorizontallyResizable = !wraps
        autoresizingMask = wraps ? [.width] : []
        textContainer.size = NSSize(
            width: wraps ? max(bounds.width - 2 * textContainerInset.width, 40) : .greatestFiniteMagnitude,
            height: .greatestFiniteMagnitude
        )
        needsDisplay = true
    }

    private var statements: [NSRange] {
        if let cachedStatements { return cachedStatements }
        let computed = SQLTextCommands.statements(in: string)
        cachedStatements = computed
        return computed
    }

    override func drawBackground(in rect: NSRect) {
        super.drawBackground(in: rect)

        guard let layoutManager = self.layoutManager,
              let textContainer = self.textContainer else { return }

        let nsText = string as NSString
        guard nsText.length > 0 else { return }

        let origin = textContainerOrigin

        let sel = selectedRange()
        let clampedLoc = min(sel.location, nsText.length)
        let lineRange = nsText.lineRange(for: NSRange(location: clampedLoc, length: 0))
        let lineGlyphRange = layoutManager.glyphRange(forCharacterRange: lineRange, actualCharacterRange: nil)
        if lineGlyphRange.length > 0 {
            var lineRect = layoutManager.boundingRect(forGlyphRange: lineGlyphRange, in: textContainer)
            lineRect.origin.x = 0
            lineRect.origin.y += origin.y
            lineRect.size.width = max(bounds.width, frame.width)
            TawonTheme.nsActiveLineBg.setFill()
            lineRect.fill()
        }

        if let stmtRange = activeStatementNSRange(), stmtRange.length > 0 {
            let glyphRange = layoutManager.glyphRange(forCharacterRange: stmtRange, actualCharacterRange: nil)
            if glyphRange.length > 0 {
                var minY = CGFloat.greatestFiniteMagnitude
                var maxY = CGFloat.leastNormalMagnitude
                var maxX: CGFloat = 0

                layoutManager.enumerateLineFragments(forGlyphRange: glyphRange) { _, usedRect, _, _, _ in
                    minY = min(minY, usedRect.minY)
                    maxY = max(maxY, usedRect.maxY)
                    maxX = max(maxX, usedRect.maxX)
                }

                if minY < maxY {
                    let boxRect = NSRect(
                        x: origin.x + 1,
                        y: origin.y + minY - 1,
                        width: max(maxX + 10, 64),
                        height: (maxY - minY) + 2
                    )
                    let path = NSBezierPath(roundedRect: boxRect, xRadius: 3, yRadius: 3)
                    path.lineWidth = 1.0
                    TawonTheme.nsStatementBorder.setStroke()
                    path.stroke()
                }
            }
        }
    }

    // MARK: - Keyboard

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if window?.firstResponder === self, let command = AppCommand.editorCommand(for: event) {
            onCommand?(command)
            return true
        }
        return super.performKeyEquivalent(with: event)
    }

    override func keyDown(with event: NSEvent) {
        // Option-only and function-key shortcuts arrive here rather than as key equivalents.
        if !hasMarkedText(), let command = AppCommand.editorCommand(for: event) {
            onCommand?(command)
            return
        }
        super.keyDown(with: event)
    }

    override func insertTab(_ sender: Any?) {
        let selection = selectedRange()
        if (string as NSString).substring(with: selection).contains("\n") {
            apply(SQLTextCommands.indent(string, selection, width: indentWidth))
        } else {
            insertText(String(repeating: " ", count: indentWidth), replacementRange: selection)
        }
    }

    override func insertNewline(_ sender: Any?) {
        let ns = string as NSString
        let location = selectedRange().location
        let line = ns.substring(with: NSRange(location: ns.lineRange(for: NSRange(location: location, length: 0)).location, length: location - ns.lineRange(for: NSRange(location: location, length: 0)).location))
        insertText("\n" + line.prefix { $0 == " " || $0 == "\t" }, replacementRange: selectedRange())
    }

    // MARK: - Commands

    /// Runs a text command. Returns false when the command is not one the editor owns.
    @discardableResult
    func perform(_ command: AppCommand, keywords: Set<String> = Set(SQLSyntaxHighlighter.keywords), columns: [String: [String]] = [:]) -> Bool {
        let selection = selectedRange()
        switch command {
        case .toggleLineComment: apply(SQLTextCommands.toggleLineComment(string, selection))
        case .toggleBlockComment: apply(SQLTextCommands.toggleBlockComment(string, selection))
        case .insertLineBelow: apply(SQLTextCommands.insertLineBelow(string, selection))
        case .joinLines: apply(SQLTextCommands.joinLines(string, selection))
        case .duplicateLine, .copyLineDown: apply(SQLTextCommands.copyLines(string, selection, down: true))
        case .copyLineUp: apply(SQLTextCommands.copyLines(string, selection, down: false))
        case .deleteLine: apply(SQLTextCommands.deleteLines(string, selection))
        case .moveLineUp: apply(SQLTextCommands.moveLines(string, selection, down: false))
        case .moveLineDown: apply(SQLTextCommands.moveLines(string, selection, down: true))
        case .outdent: apply(SQLTextCommands.outdent(string, selection, width: indentWidth))
        case .uppercaseSelection: apply(SQLTextCommands.transformSelection(string, selection) { $0.uppercased() })
        case .lowercaseSelection: apply(SQLTextCommands.transformSelection(string, selection) { $0.lowercased() })
        case .toggleCase: apply(SQLTextCommands.transformSelection(string, selection, SQLTextCommands.toggledCase))
        case .cycleNamingStyle: apply(SQLTextCommands.transformSelection(string, selection, SQLTextCommands.nextNamingStyle))
        case .uppercaseKeywords, .lowercaseKeywords:
            let updated = SQLTextCommands.setKeywordCase(string, keywords: keywords, upper: command == .uppercaseKeywords)
            apply(SQLTextCommands.Edit(text: updated, selection: selection))
        case .compressSQL:
            let updated = SQLTextCommands.compress(string)
            apply(SQLTextCommands.Edit(text: updated, selection: NSRange(location: updated.utf16.count, length: 0)))
        case .pasteAsInCondition:
            guard let pasted = NSPasteboard.general.string(forType: .string),
                  let condition = SQLTextCommands.inCondition(from: pasted) else { NSSound.beep(); return true }
            insertText(condition, replacementRange: selection)
        case .expandStar:
            guard let range = activeStatementNSRange() else { NSSound.beep(); return true }
            apply(SQLTextCommands.expandStar(string, statement: range, columns: columns))
        case .selectStatement:
            if let range = activeStatementNSRange() { reveal(range) }
        case .statementStart:
            if let range = activeStatementNSRange() { reveal(NSRange(location: range.location, length: 0)) }
        case .previousStatement, .nextStatement:
            guard let index = SQLTextCommands.statementIndex(at: selection.location, in: statements, text: string) else { return true }
            let target = index + (command == .nextStatement ? 1 : -1)
            if statements.indices.contains(target) { reveal(NSRange(location: statements[target].location, length: 0)) }
        case .lastEditLocation:
            if let lastEditLocation { reveal(NSRange(location: min(lastEditLocation, (string as NSString).length), length: 0)) }
        case .toggleBookmark:
            let line = (string as NSString).lineRange(for: NSRange(location: selection.location, length: 0)).location
            if let index = bookmarks.firstIndex(of: line) { bookmarks.remove(at: index) } else { bookmarks.append(line) }
            bookmarks.sort()
            enclosingScrollView?.superview?.subviews.forEach { $0.needsDisplay = true }
        case .nextBookmark:
            if let next = bookmarks.first(where: { $0 > selection.location }) ?? bookmarks.first { reveal(NSRange(location: next, length: 0)) }
        case .previousBookmark:
            let line = (string as NSString).lineRange(for: NSRange(location: selection.location, length: 0)).location
            if let previous = bookmarks.last(where: { $0 < line }) ?? bookmarks.last { reveal(NSRange(location: previous, length: 0)) }
        case .triggerCompletion: complete(nil)
        case .find, .replace:
            let item = NSMenuItem()
            item.tag = (command == .find ? NSTextFinder.Action.showFindInterface : .showReplaceInterface).rawValue
            window?.makeFirstResponder(self)
            performTextFinderAction(item)
        default: return false
        }
        return true
    }

    func goToLine(_ number: Int) {
        let ns = string as NSString
        var location = 0
        for _ in 1..<max(1, number) {
            let next = NSMaxRange(ns.lineRange(for: NSRange(location: location, length: 0)))
            if next >= ns.length { location = ns.length; break }
            location = next
        }
        window?.makeFirstResponder(self)
        reveal(NSRange(location: location, length: 0))
    }

    private func reveal(_ range: NSRange) {
        setSelectedRange(range)
        scrollRangeToVisible(range)
    }

    /// Applies an edit as one undoable change, touching only the part of the text that differs.
    func apply(_ edit: SQLTextCommands.Edit?) {
        guard let edit else { NSSound.beep(); return }
        let old = Array(string.utf16), new = Array(edit.text.utf16)
        if old != new {
            var prefix = 0
            while prefix < min(old.count, new.count), old[prefix] == new[prefix] { prefix += 1 }
            var suffix = 0
            while suffix < min(old.count, new.count) - prefix, old[old.count - 1 - suffix] == new[new.count - 1 - suffix] { suffix += 1 }
            // Never cut a surrogate pair in half.
            if prefix > 0, UTF16.isLeadSurrogate(old[prefix - 1]) { prefix -= 1 }
            if suffix > 0, UTF16.isTrailSurrogate(old[old.count - suffix]) { suffix -= 1 }
            let range = NSRange(location: prefix, length: old.count - prefix - suffix)
            let replacement = String(decoding: new[prefix..<(new.count - suffix)], as: UTF16.self)
            guard shouldChangeText(in: range, replacementString: replacement) else { return }
            textStorage?.replaceCharacters(in: range, with: replacement)
            didChangeText()
        }
        reveal(edit.selection)
    }

    // MARK: - Statements

    func activeStatementNSRange() -> NSRange? {
        let all = statements
        return SQLTextCommands.statementIndex(at: selectedRange().location, in: all, text: string).map { all[$0] }
    }

    /// The selection when there is one, else the statement at the caret.
    func extractStatementAtSelection() -> String {
        let selection = selectedRange()
        let range = selection.length > 0 ? selection : activeStatementNSRange()
        guard let range else { return "" }
        return (string as NSString).substring(with: range).trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// Adaptive SQL syntax highlighter.
enum SQLSyntaxHighlighter {
    static let keywords: [String] = [
        "SELECT", "FROM", "WHERE", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "OUTER", "CROSS", "ON",
        "GROUP", "BY", "ORDER", "ASC", "DESC", "HAVING", "LIMIT", "OFFSET", "FETCH", "NEXT", "ROWS",
        "INSERT", "INTO", "VALUES", "UPDATE", "SET", "DELETE", "CREATE", "ALTER", "DROP", "TABLE",
        "VIEW", "INDEX", "TRIGGER", "FUNCTION", "PROCEDURE", "DATABASE", "SCHEMA", "IF", "NOT",
        "EXISTS", "PRIMARY", "KEY", "FOREIGN", "REFERENCES", "UNIQUE", "NULL", "DEFAULT", "CHECK",
        "CONSTRAINT", "AND", "OR", "IN", "IS", "LIKE", "ILIKE", "REGEXP", "RLIKE", "BETWEEN",
        "CASE", "WHEN", "THEN", "ELSE", "END", "AS", "DISTINCT", "UNION", "ALL", "EXCEPT",
        "INTERSECT", "WITH", "RECURSIVE", "EXPLAIN", "ANALYZE", "BEGIN", "COMMIT", "ROLLBACK",
        "TRANSACTION", "PRAGMA", "SHOW", "DESCRIBE", "RETURNING", "TRUE", "FALSE", "COUNT", "SUM",
        "AVG", "MIN", "MAX", "COALESCE", "CAST", "OVER", "PARTITION", "AUTOINCREMENT", "INTEGER",
        "TEXT", "VARCHAR", "BOOLEAN", "TIMESTAMP", "JSON", "JSONB", "BIGINT", "NUMERIC", "DECIMAL",
        "FLOAT", "DOUBLE", "BLOB"
    ]

    private static let identRegex = try! NSRegularExpression(pattern: "\\b[A-Za-z_][A-Za-z0-9_]*\\b", options: [])
    private static let keywordRegex = try! NSRegularExpression(
        pattern: "\\b(" + keywords.joined(separator: "|") + ")\\b",
        options: [.caseInsensitive]
    )
    private static let stringRegex = try! NSRegularExpression(pattern: "'(?:''|[^'])*'", options: [])
    private static let numberRegex = try! NSRegularExpression(pattern: "\\b\\d+(?:\\.\\d+)?\\b", options: [])
    private static let lineCommentRegex = try! NSRegularExpression(pattern: "--[^\\n]*", options: [])
    private static let blockCommentRegex = try! NSRegularExpression(pattern: "/\\*[\\s\\S]*?\\*/", options: [])

    @MainActor
    static func highlight(textView: NSTextView) {
        guard let storage = textView.textStorage else { return }
        let fullText = storage.string
        let fullRange = NSRange(location: 0, length: (fullText as NSString).length)
        guard fullRange.length > 0 else { return }

        let size = textView.font?.pointSize ?? 13
        let baseFont = NSFont.monospacedSystemFont(ofSize: size, weight: .regular)
        let keywordFont = NSFont.monospacedSystemFont(ofSize: size, weight: .semibold)
        let paragraph = NSMutableParagraphStyle()
        paragraph.lineSpacing = 3

        storage.beginEditing()
        storage.setAttributes([
            .font: baseFont,
            .foregroundColor: TawonTheme.nsSyntaxPunctuation,
            .paragraphStyle: paragraph
        ], range: fullRange)

        for match in identRegex.matches(in: fullText, range: fullRange) {
            storage.addAttribute(.foregroundColor, value: TawonTheme.nsSyntaxIdentifier, range: match.range)
        }
        for match in keywordRegex.matches(in: fullText, range: fullRange) {
            storage.addAttributes([
                .foregroundColor: TawonTheme.nsSyntaxKeyword,
                .font: keywordFont
            ], range: match.range)
        }
        for match in numberRegex.matches(in: fullText, range: fullRange) {
            storage.addAttribute(.foregroundColor, value: TawonTheme.nsSyntaxNumber, range: match.range)
        }
        for match in stringRegex.matches(in: fullText, range: fullRange) {
            storage.addAttributes([
                .foregroundColor: TawonTheme.nsSyntaxString,
                .font: baseFont
            ], range: match.range)
        }
        for match in lineCommentRegex.matches(in: fullText, range: fullRange) {
            storage.addAttributes([
                .foregroundColor: TawonTheme.nsSyntaxComment,
                .font: baseFont
            ], range: match.range)
        }
        for match in blockCommentRegex.matches(in: fullText, range: fullRange) {
            storage.addAttributes([
                .foregroundColor: TawonTheme.nsSyntaxComment,
                .font: baseFont
            ], range: match.range)
        }
        storage.endEditing()
    }
}

/// Flipped side-by-side gutter NSView drawing line numbers, active play triangle, and hairline border.
final class LineNumberGutterView: NSView {
    weak var textView: SQLTextView?
    var onClickRun: (() -> Void)?
    private var runButtonRect: NSRect = .zero

    override var isFlipped: Bool { true }

    override func mouseDown(with event: NSEvent) {
        let pt = convert(event.locationInWindow, from: nil)
        if runButtonRect.insetBy(dx: -5, dy: -5).contains(pt) {
            onClickRun?()
            return
        }
        super.mouseDown(with: event)
    }

    override func draw(_ dirtyRect: NSRect) {
        TawonTheme.nsGutterBg.setFill()
        dirtyRect.fill()

        TawonTheme.nsGutterBorder.setFill()
        NSRect(x: bounds.width - 1, y: dirtyRect.minY, width: 1, height: dirtyRect.height).fill()

        guard let textView,
              let layoutManager = textView.layoutManager else { return }

        let nsText = textView.string as NSString
        let visibleRect = textView.visibleRect
        let originY = textView.textContainerOrigin.y
        let activeStmtRange = textView.activeStatementNSRange()

        let numAttrs: [NSAttributedString.Key: Any] = [
            .font: NSFont.monospacedDigitSystemFont(ofSize: 11.5, weight: .regular),
            .foregroundColor: NSColor.tertiaryLabelColor
        ]

        var lineNumber = 1
        var index = 0
        let totalLen = nsText.length
        runButtonRect = .zero

        if totalLen == 0 {
            let label = "1" as NSString
            let sz = label.size(withAttributes: numAttrs)
            label.draw(at: NSPoint(x: bounds.width - 14 - sz.width, y: originY + 1), withAttributes: numAttrs)
            return
        }

        while index < totalLen {
            let lineRange = nsText.lineRange(for: NSRange(location: index, length: 0))
            let glyphIndex = layoutManager.glyphIndexForCharacter(at: index)
            let lineFrag = layoutManager.lineFragmentRect(forGlyphAt: glyphIndex, effectiveRange: nil)
            let y = originY + lineFrag.minY - visibleRect.origin.y

            if y >= -lineFrag.height && y <= bounds.height + lineFrag.height {
                if let stmt = activeStmtRange,
                   NSLocationInRange(stmt.location, lineRange) {
                    let triRect = NSRect(x: 9, y: y + (lineFrag.height - 9) / 2, width: 8, height: 9)
                    runButtonRect = triRect
                    let tri = NSBezierPath()
                    tri.move(to: NSPoint(x: triRect.minX, y: triRect.minY))
                    tri.line(to: NSPoint(x: triRect.maxX, y: triRect.midY))
                    tri.line(to: NSPoint(x: triRect.minX, y: triRect.maxY))
                    tri.close()
                    NSColor.systemGreen.withAlphaComponent(0.85).setStroke()
                    tri.lineWidth = 1.3
                    tri.stroke()
                }

                if textView.bookmarks.contains(where: { NSLocationInRange($0, lineRange) }) {
                    NSColor.controlAccentColor.setFill()
                    NSBezierPath(roundedRect: NSRect(x: 2, y: y + 3, width: 3, height: lineFrag.height - 6), xRadius: 1.5, yRadius: 1.5).fill()
                }

                let label = "\(lineNumber)" as NSString
                let sz = label.size(withAttributes: numAttrs)
                label.draw(
                    at: NSPoint(x: bounds.width - 14 - sz.width, y: y + (lineFrag.height - sz.height) / 2),
                    withAttributes: numAttrs
                )
            }

            index = NSMaxRange(lineRange)
            lineNumber += 1
        }
    }
}
