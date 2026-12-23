import AppKit
import SwiftUI

/// Native AppKit SQL editor with:
/// - Side-by-side clipped gutter NSView + NSScrollView (zero NSRulerView overlap bugs!)
/// - Full TextKit stack retained cleanly via SQLTextView(frame:)
/// - Adaptive Dark/Light SQL syntax highlighting
/// - Active statement teal/green bounding frame + clickable gutter play triangle
/// - Cmd+Enter statement-at-caret execution + schema-aware completion
public struct SQLCodeEditorView: NSViewRepresentable {
    @Binding public var text: String
    public var catalog: CompletionCatalog?
    public var fontSize: CGFloat
    public var onExecute: (String) -> Void

    public init(text: Binding<String>, catalog: CompletionCatalog?, fontSize: CGFloat = 13.5, onExecute: @escaping (String) -> Void) {
        self._text = text
        self.catalog = catalog
        self.fontSize = fontSize
        self.onExecute = onExecute
    }

    public func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    public func sizeThatFits(_ proposal: ProposedViewSize, nsView: SQLCodeEditorContainerView, context: Context) -> CGSize? {
        CGSize(
            width: max(proposal.width ?? 600, 100),
            height: max(proposal.height ?? 320, 80)
        )
    }

    public func makeNSView(context: Context) -> SQLCodeEditorContainerView {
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
        textView.onExecuteShortcut = { [weak coordinator = context.coordinator] sql in
            coordinator?.parent.onExecute(sql)
        }
        textView.completionProvider = { [weak coordinator = context.coordinator] in
            coordinator?.buildCompletionCandidates() ?? []
        }

        scrollView.documentView = textView

        container.gutterView.textView = textView
        container.gutterView.onClickRun = { [weak tv = textView] in
            guard let tv else { return }
            let sql = tv.extractStatementAtSelection()
            if !sql.isEmpty {
                tv.onExecuteShortcut?(sql)
            }
        }

        context.coordinator.observeScroll(clipView: scrollView.contentView, gutter: container.gutterView)
        context.coordinator.textView = textView
        context.coordinator.gutterView = container.gutterView

        textView.string = text
        SQLSyntaxHighlighter.highlight(textView: textView)
        textView.needsDisplay = true
        container.gutterView.needsDisplay = true

        return container
    }

    public func updateNSView(_ nsView: SQLCodeEditorContainerView, context: Context) {
        context.coordinator.parent = self
        guard let textView = nsView.scrollView.documentView as? SQLTextView else { return }
        if textView.font?.pointSize != fontSize {
            textView.font = NSFont.monospacedSystemFont(ofSize: fontSize, weight: .regular)
            SQLSyntaxHighlighter.highlight(textView: textView)
            textView.needsDisplay = true
            nsView.gutterView.needsDisplay = true
        }
        if textView.string != text {
            let selected = textView.selectedRange()
            textView.string = text
            SQLSyntaxHighlighter.highlight(textView: textView)
            let clamped = NSRange(location: min(selected.location, (text as NSString).length), length: 0)
            textView.setSelectedRange(clamped)
            textView.needsDisplay = true
            nsView.gutterView.needsDisplay = true
        }
    }

    @MainActor
    public final class Coordinator: NSObject, NSTextViewDelegate {
        public var parent: SQLCodeEditorView
        weak var textView: SQLTextView?
        weak var gutterView: LineNumberGutterView?
        private var boundsObserver: NSObjectProtocol?

        public init(_ parent: SQLCodeEditorView) {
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

        public func textDidChange(_ notification: Notification) {
            guard let tv = notification.object as? SQLTextView else { return }
            parent.text = tv.string
            SQLSyntaxHighlighter.highlight(textView: tv)
            tv.needsDisplay = true
            gutterView?.needsDisplay = true
        }

        public func textViewDidChangeSelection(_ notification: Notification) {
            guard let tv = notification.object as? SQLTextView else { return }
            tv.needsDisplay = true
            gutterView?.needsDisplay = true
        }

        public func textView(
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
public final class SQLCodeEditorContainerView: NSView {
    let gutterWidth: CGFloat = 58
    let gutterView: LineNumberGutterView
    let scrollView: NSScrollView

    override public init(frame frameRect: NSRect) {
        self.gutterView = LineNumberGutterView(frame: NSRect(x: 0, y: 0, width: 58, height: frameRect.height))
        self.scrollView = NSScrollView(frame: NSRect(x: 58, y: 0, width: max(frameRect.width - 58, 100), height: frameRect.height))
        super.init(frame: frameRect)
        self.wantsLayer = true
        self.clipsToBounds = true
        self.addSubview(gutterView)
        self.addSubview(scrollView)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) not supported") }

    override public func layout() {
        super.layout()
        gutterView.frame = NSRect(x: 0, y: 0, width: gutterWidth, height: bounds.height)
        scrollView.frame = NSRect(x: gutterWidth, y: 0, width: max(bounds.width - gutterWidth, 60), height: bounds.height)
        if let tv = scrollView.documentView as? NSTextView {
            let contentWidth = max(scrollView.contentSize.width, 100)
            let contentHeight = max(scrollView.contentSize.height, 100)
            if tv.frame.width != contentWidth || tv.frame.height < contentHeight {
                tv.minSize = NSSize(width: contentWidth, height: contentHeight)
                tv.frame = NSRect(x: 0, y: 0, width: contentWidth, height: max(tv.frame.height, contentHeight))
            }
        }
        gutterView.needsDisplay = true
    }

    override public func viewDidChangeEffectiveAppearance() {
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
    var onExecuteShortcut: ((String) -> Void)?
    var completionProvider: (() -> [String])?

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

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        let flags = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
        if flags == .command && (event.keyCode == 36 || event.keyCode == 76) {
            let sql = extractStatementAtSelection()
            if !sql.isEmpty {
                onExecuteShortcut?(sql)
            }
            return true
        }
        return super.performKeyEquivalent(with: event)
    }

    override func insertTab(_ sender: Any?) {
        insertText("    ", replacementRange: selectedRange())
    }

    func activeStatementNSRange() -> NSRange? {
        let text = string
        guard !text.isEmpty else { return nil }
        let sel = selectedRange()
        let utf16Offset = min(sel.location, text.utf16.count)
        let caretIdx = String.Index(utf16Offset: utf16Offset, in: text)

        var start = text.startIndex
        var end = text.endIndex

        if let prevSemi = text[..<caretIdx].lastIndex(of: ";") {
            start = text.index(after: prevSemi)
        }
        if let nextSemi = text[caretIdx...].firstIndex(of: ";") {
            end = text.index(after: nextSemi)
        }

        while start < end && text[start].isWhitespace {
            start = text.index(after: start)
        }
        while end > start {
            let prev = text.index(before: end)
            if text[prev].isWhitespace {
                end = prev
            } else {
                break
            }
        }
        guard start < end else { return nil }
        let loc = text.utf16.distance(from: text.startIndex, to: start)
        let len = text.utf16.distance(from: start, to: end)
        return NSRange(location: loc, length: len)
    }

    func extractStatementAtSelection() -> String {
        let full = string as NSString
        let sel = selectedRange()
        if sel.length > 0 {
            return full.substring(with: sel).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        if let range = activeStatementNSRange() {
            return full.substring(with: range).trimmingCharacters(in: .whitespacesAndNewlines)
        }
        return string.trimmingCharacters(in: .whitespacesAndNewlines)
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

        let baseFont = NSFont.monospacedSystemFont(ofSize: 13.5, weight: .regular)
        let keywordFont = NSFont.monospacedSystemFont(ofSize: 13.5, weight: .semibold)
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
