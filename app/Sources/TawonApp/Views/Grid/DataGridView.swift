import AppKit
import SwiftUI

/// High-FPS virtualized AppKit NSTableView grid for large database result sets
/// with typed cell rendering, inline cell editing, row delete staging, and DataGrip-style
/// right-click copy/filter context menus.
public struct NativeDataGridView: NSViewRepresentable {
    public let result: QueryResult
    public let stagedEdits: [String: StagedCellEdit]
    public let stagedDeletes: Set<Int>
    public let relations: [TableRelationLink]
    public let hiddenColumns: Set<String>
    public let nullDisplayLabel: String
    public let onSelectCell: (Int, Int) -> Void
    public let onEditCell: (Int, Int, String, String?) -> Void
    public let onToggleDeleteRow: (Int) -> Void
    public let onQuickFilter: (String) -> Void
    public let onJumpRelation: (TableRelationLink, String) -> Void

    public init(
        result: QueryResult,
        stagedEdits: [String: StagedCellEdit],
        stagedDeletes: Set<Int> = [],
        relations: [TableRelationLink] = [],
        hiddenColumns: Set<String> = [],
        nullDisplayLabel: String = "NULL",
        onSelectCell: @escaping (Int, Int) -> Void,
        onEditCell: @escaping (Int, Int, String, String?) -> Void,
        onToggleDeleteRow: @escaping (Int) -> Void = { _ in },
        onQuickFilter: @escaping (String) -> Void = { _ in },
        onJumpRelation: @escaping (TableRelationLink, String) -> Void = { _, _ in }
    ) {
        self.result = result
        self.stagedEdits = stagedEdits
        self.stagedDeletes = stagedDeletes
        self.relations = relations
        self.hiddenColumns = hiddenColumns
        self.nullDisplayLabel = nullDisplayLabel
        self.onSelectCell = onSelectCell
        self.onEditCell = onEditCell
        self.onToggleDeleteRow = onToggleDeleteRow
        self.onQuickFilter = onQuickFilter
        self.onJumpRelation = onJumpRelation
    }

    public func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    public func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSScrollView, context: Context) -> CGSize? {
        CGSize(
            width: proposal.width ?? 600,
            height: proposal.height ?? 260
        )
    }

    public func makeNSView(context: Context) -> NSScrollView {
        let scrollView = NSScrollView()
        scrollView.hasVerticalScroller = true
        scrollView.hasHorizontalScroller = true
        scrollView.autohidesScrollers = true
        scrollView.borderType = .noBorder
        scrollView.drawsBackground = true
        scrollView.backgroundColor = TawonTheme.nsGridBg

        let tableView = NSTableView()
        tableView.style = .plain
        tableView.backgroundColor = TawonTheme.nsGridBg
        tableView.gridColor = TawonTheme.nsGridLine
        tableView.usesAlternatingRowBackgroundColors = true
        tableView.gridStyleMask = [.solidVerticalGridLineMask, .solidHorizontalGridLineMask]
        tableView.rowHeight = 24
        tableView.intercellSpacing = NSSize(width: 6, height: 1)
        tableView.columnAutoresizingStyle = .noColumnAutoresizing
        tableView.allowsColumnReordering = true
        tableView.allowsColumnResizing = true
        tableView.allowsMultipleSelection = false
        tableView.delegate = context.coordinator
        tableView.dataSource = context.coordinator
        tableView.target = context.coordinator
        tableView.action = #selector(Coordinator.handleClick(_:))
        tableView.menu = context.coordinator.buildContextMenu()

        scrollView.documentView = tableView
        context.coordinator.tableView = tableView
        context.coordinator.syncColumns(in: tableView)
        tableView.reloadData()
        return scrollView
    }

    public func updateNSView(_ nsView: NSScrollView, context: Context) {
        context.coordinator.parent = self
        guard let tableView = nsView.documentView as? NSTableView else { return }
        context.coordinator.syncColumns(in: tableView)
        tableView.reloadData()
    }

    @MainActor
    public final class Coordinator: NSObject, NSTableViewDataSource, NSTableViewDelegate, NSTextFieldDelegate, NSMenuDelegate {
        public var parent: NativeDataGridView
        weak var tableView: NSTableView?
        private var currentColumnSignature: [String] = []

        public init(_ parent: NativeDataGridView) {
            self.parent = parent
        }

        func buildContextMenu() -> NSMenu {
            let menu = NSMenu()
            menu.delegate = self
            return menu
        }

        public func menuNeedsUpdate(_ menu: NSMenu) {
            menu.removeAllItems()
            guard let tv = tableView else { return }
            let row = tv.clickedRow
            let col = resolvedColumnIndex(forTableColumnIndex: tv.clickedColumn)
            guard row >= 0, row < parent.result.rows.count else { return }

            if col >= 0, col < parent.result.columns.count {
                let colName = parent.result.columns[col].name
                let cell = parent.result.rows[row][col]

                let copyCell = NSMenuItem(title: "Copy Cell Value", action: #selector(ctxCopyCell), keyEquivalent: "")
                copyCell.target = self
                menu.addItem(copyCell)

                let filterEq = NSMenuItem(title: "Filter WHERE \(colName) = …", action: #selector(ctxFilterEquals), keyEquivalent: "")
                filterEq.target = self
                menu.addItem(filterEq)

                let filterNeq = NSMenuItem(title: "Exclude WHERE \(colName) != …", action: #selector(ctxFilterNotEquals), keyEquivalent: "")
                filterNeq.target = self
                menu.addItem(filterNeq)

                if cell.kind == .string {
                    let filterLike = NSMenuItem(title: "Filter WHERE \(colName) LIKE '%…%'", action: #selector(ctxFilterLike), keyEquivalent: "")
                    filterLike.target = self
                    menu.addItem(filterLike)

                    let filterNotLike = NSMenuItem(title: "Exclude WHERE \(colName) NOT LIKE '%…%'", action: #selector(ctxFilterNotLike), keyEquivalent: "")
                    filterNotLike.target = self
                    menu.addItem(filterNotLike)
                }

                let filterNull = NSMenuItem(title: "Filter WHERE \(colName) IS NULL", action: #selector(ctxFilterIsNull), keyEquivalent: "")
                filterNull.target = self
                menu.addItem(filterNull)

                let filterNotNull = NSMenuItem(title: "Filter WHERE \(colName) IS NOT NULL", action: #selector(ctxFilterIsNotNull), keyEquivalent: "")
                filterNotNull.target = self
                menu.addItem(filterNotNull)

                // Bidirectional Foreign-Key Row Jump items
                if cell.kind != .null {
                    let matchingLinks = parent.relations.filter { $0.localColumn.caseInsensitiveCompare(colName) == .orderedSame }
                    if !matchingLinks.isEmpty {
                        menu.addItem(.separator())
                        for link in matchingLinks {
                            let label = link.direction == "outgoing"
                                ? "Jump to \(link.targetTable).\(link.targetColumn) = \(cell.display)"
                                : "Find Referencing \(link.targetTable).\(link.targetColumn) = \(cell.display)"
                            let jumpItem = NSMenuItem(title: label, action: #selector(ctxJumpRelation(_:)), keyEquivalent: "")
                            jumpItem.target = self
                            jumpItem.representedObject = (link, sqlLiteral(cell))
                            menu.addItem(jumpItem)
                        }
                    }
                }
                menu.addItem(.separator())
            }

            let copyJSON = NSMenuItem(title: "Copy Row as JSON", action: #selector(ctxCopyRowJSON), keyEquivalent: "")
            copyJSON.target = self
            menu.addItem(copyJSON)

            let copySQL = NSMenuItem(title: "Copy Row as SQL INSERT", action: #selector(ctxCopyRowSQL), keyEquivalent: "")
            copySQL.target = self
            menu.addItem(copySQL)

            let copyMD = NSMenuItem(title: "Copy Row as Markdown", action: #selector(ctxCopyRowMarkdown), keyEquivalent: "")
            copyMD.target = self
            menu.addItem(copyMD)

            let autoFit = NSMenuItem(title: "Auto-Fit All Columns", action: #selector(ctxAutoFitColumns), keyEquivalent: "")
            autoFit.target = self
            menu.addItem(autoFit)

            if parent.result.editable {
                menu.addItem(.separator())
                let isDeleted = parent.stagedDeletes.contains(row)
                let delItem = NSMenuItem(
                    title: isDeleted ? "Undo Delete Row #\(row + 1)" : "Stage Delete Row #\(row + 1)",
                    action: #selector(ctxToggleDeleteRow),
                    keyEquivalent: ""
                )
                delItem.target = self
                menu.addItem(delItem)
            }
        }

        private func resolvedColumnIndex(forTableColumnIndex tableColIdx: Int) -> Int {
            guard let tv = tableView, tableColIdx >= 0, tableColIdx < tv.tableColumns.count else { return -1 }
            let id = tv.tableColumns[tableColIdx].identifier.rawValue
            guard id.hasPrefix("col_"), let idx = Int(id.dropFirst(4)) else { return -1 }
            return idx
        }

        private func clickedCoordinates() -> (row: Int, col: Int)? {
            guard let tv = tableView else { return nil }
            let r = tv.clickedRow
            let c = resolvedColumnIndex(forTableColumnIndex: tv.clickedColumn)
            guard r >= 0, r < parent.result.rows.count else { return nil }
            return (r, c)
        }

        @objc private func ctxCopyCell() {
            guard let (r, c) = clickedCoordinates(), c >= 0, c < parent.result.rows[r].count else { return }
            copyToPasteboard(parent.result.rows[r][c].display)
        }

        @objc private func ctxFilterEquals() {
            guard let (r, c) = clickedCoordinates(), c >= 0, c < parent.result.columns.count else { return }
            let colName = parent.result.columns[c].name
            let cell = parent.result.rows[r][c]
            let expr = cell.kind == .null ? "\(colName) IS NULL" : "\(colName) = \(sqlLiteral(cell))"
            parent.onQuickFilter(expr)
        }

        @objc private func ctxFilterNotEquals() {
            guard let (r, c) = clickedCoordinates(), c >= 0, c < parent.result.columns.count else { return }
            let colName = parent.result.columns[c].name
            let cell = parent.result.rows[r][c]
            let expr = cell.kind == .null ? "\(colName) IS NOT NULL" : "\(colName) != \(sqlLiteral(cell))"
            parent.onQuickFilter(expr)
        }

        @objc private func ctxFilterLike() {
            guard let (r, c) = clickedCoordinates(), c >= 0, c < parent.result.columns.count else { return }
            let colName = parent.result.columns[c].name
            let val = parent.result.rows[r][c].display.replacingOccurrences(of: "'", with: "''")
            parent.onQuickFilter("\(colName) LIKE '%\(val)%'")
        }

        @objc private func ctxFilterNotLike() {
            guard let (r, c) = clickedCoordinates(), c >= 0, c < parent.result.columns.count else { return }
            let colName = parent.result.columns[c].name
            let val = parent.result.rows[r][c].display.replacingOccurrences(of: "'", with: "''")
            parent.onQuickFilter("\(colName) NOT LIKE '%\(val)%'")
        }

        @objc private func ctxFilterIsNull() {
            guard let (_, c) = clickedCoordinates(), c >= 0, c < parent.result.columns.count else { return }
            parent.onQuickFilter("\(parent.result.columns[c].name) IS NULL")
        }

        @objc private func ctxFilterIsNotNull() {
            guard let (_, c) = clickedCoordinates(), c >= 0, c < parent.result.columns.count else { return }
            parent.onQuickFilter("\(parent.result.columns[c].name) IS NOT NULL")
        }

        @objc private func ctxAutoFitColumns() {
            guard let tv = tableView else { return }
            for col in tv.tableColumns {
                let raw = col.identifier.rawValue
                if raw.hasPrefix("col_"), let idx = Int(raw.dropFirst(4)) {
                    col.width = computeColumnWidth(index: idx, title: col.title)
                }
            }
        }

        @objc private func ctxJumpRelation(_ sender: NSMenuItem) {
            if let pair = sender.representedObject as? (TableRelationLink, String) {
                parent.onJumpRelation(pair.0, pair.1)
            }
        }

        @objc private func ctxCopyRowJSON() {
            guard let (r, _) = clickedCoordinates() else { return }
            let row = parent.result.rows[r]
            var dict: [String: Any] = [:]
            for (i, col) in parent.result.columns.enumerated() where i < row.count {
                let cell = row[i]
                dict[col.name] = cell.kind == .null ? NSNull() : cell.display
            }
            if let data = try? JSONSerialization.data(withJSONObject: dict, options: [.prettyPrinted, .sortedKeys]),
               let str = String(data: data, encoding: .utf8) {
                copyToPasteboard(str)
            }
        }

        @objc private func ctxCopyRowSQL() {
            guard let (r, _) = clickedCoordinates() else { return }
            let table = parent.result.editTarget?.table ?? parent.result.columns.first?.table ?? "table_name"
            let cols = parent.result.columns.map(\.name).joined(separator: ", ")
            let vals = parent.result.rows[r].map { sqlLiteral($0) }.joined(separator: ", ")
            copyToPasteboard("INSERT INTO \(table) (\(cols)) VALUES (\(vals));")
        }

        @objc private func ctxCopyRowMarkdown() {
            guard let (r, _) = clickedCoordinates() else { return }
            let headers = "| " + parent.result.columns.map(\.name).joined(separator: " | ") + " |"
            let sep = "| " + parent.result.columns.map { _ in "---" }.joined(separator: " | ") + " |"
            let vals = "| " + parent.result.rows[r].map(\.display).joined(separator: " | ") + " |"
            copyToPasteboard([headers, sep, vals].joined(separator: "\n"))
        }

        @objc private func ctxToggleDeleteRow() {
            guard let (r, _) = clickedCoordinates() else { return }
            parent.onToggleDeleteRow(r)
        }

        private func sqlLiteral(_ cell: CellValue) -> String {
            switch cell.kind {
            case .null: return "NULL"
            case .int, .float, .bool: return cell.display
            default:
                return "'" + cell.display.replacingOccurrences(of: "'", with: "''") + "'"
            }
        }

        private func copyToPasteboard(_ str: String) {
            NSPasteboard.general.clearContents()
            NSPasteboard.general.setString(str, forType: .string)
        }

        func syncColumns(in tableView: NSTableView) {
            let newSig = parent.result.columns.map { "\($0.name)|\($0.dataType)|\($0.primaryKey ?? false)|\(parent.hiddenColumns.contains($0.name))" }
            guard newSig != currentColumnSignature else { return }
            currentColumnSignature = newSig

            for col in tableView.tableColumns.reversed() {
                tableView.removeTableColumn(col)
            }

            let rowCol = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("__row_num__"))
            rowCol.title = "#"
            rowCol.width = 44
            rowCol.minWidth = 36
            rowCol.maxWidth = 80
            tableView.addTableColumn(rowCol)

            for (idx, meta) in parent.result.columns.enumerated() {
                if parent.hiddenColumns.contains(meta.name) { continue }
                let col = NSTableColumn(identifier: NSUserInterfaceItemIdentifier("col_\(idx)"))
                let pkBadge = (meta.primaryKey == true) ? "🔑 " : ""
                col.title = "\(pkBadge)\(meta.name)"
                col.headerToolTip = "\(meta.name) (\(meta.dataType))"
                col.width = computeColumnWidth(index: idx, title: col.title)
                col.minWidth = 60
                col.maxWidth = 600
                tableView.addTableColumn(col)
            }
        }

        private func computeColumnWidth(index: Int, title: String) -> CGFloat {
            var maxChars = title.count + 2
            let sampleCount = min(parent.result.rows.count, 50)
            for r in 0..<sampleCount {
                let row = parent.result.rows[r]
                if index < row.count {
                    maxChars = max(maxChars, min(row[index].display.count, 42))
                }
            }
            return CGFloat(min(max(maxChars * 8 + 20, 90), 340))
        }

        public func numberOfRows(in tableView: NSTableView) -> Int {
            parent.result.rows.count
        }

        public func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
            guard let tableColumn else { return nil }
            let identifier = tableColumn.identifier

            let cellView: NSTableCellView
            if let reused = tableView.makeView(withIdentifier: identifier, owner: self) as? NSTableCellView {
                cellView = reused
            } else {
                cellView = NSTableCellView()
                cellView.identifier = identifier
                let tf = NSTextField()
                tf.isBordered = false
                tf.drawsBackground = false
                tf.lineBreakMode = .byTruncatingTail
                tf.translatesAutoresizingMaskIntoConstraints = false
                cellView.addSubview(tf)
                cellView.textField = tf
                NSLayoutConstraint.activate([
                    tf.leadingAnchor.constraint(equalTo: cellView.leadingAnchor, constant: 4),
                    tf.trailingAnchor.constraint(equalTo: cellView.trailingAnchor, constant: -4),
                    tf.centerYAnchor.constraint(equalTo: cellView.centerYAnchor)
                ])
            }

            guard let tf = cellView.textField else { return cellView }
            let isRowDeleted = parent.stagedDeletes.contains(row)

            if identifier.rawValue == "__row_num__" {
                tf.isEditable = false
                tf.alignment = .right
                tf.font = NSFont.monospacedDigitSystemFont(ofSize: 11, weight: .regular)
                tf.textColor = isRowDeleted ? NSColor.systemRed : NSColor.tertiaryLabelColor
                tf.stringValue = isRowDeleted ? "−\(row + 1)" : "\(row + 1)"
                cellView.wantsLayer = isRowDeleted
                cellView.layer?.backgroundColor = isRowDeleted ? NSColor.systemRed.withAlphaComponent(0.18).cgColor : nil
                return cellView
            }

            guard let colIdx = Int(identifier.rawValue.replacingOccurrences(of: "col_", with: "")),
                  row < parent.result.rows.count,
                  colIdx < parent.result.rows[row].count else {
                return cellView
            }

            let cell = parent.result.rows[row][colIdx]
            let editKey = "\(row):\(colIdx)"
            let staged = parent.stagedEdits[editKey]

            tf.delegate = self
            tf.tag = row * 100_000 + colIdx
            tf.isEditable = parent.result.editable && !isRowDeleted && (parent.result.columns[colIdx].primaryKey != true)

            if isRowDeleted {
                let attrs: [NSAttributedString.Key: Any] = [
                    .strikethroughStyle: NSUnderlineStyle.single.rawValue,
                    .foregroundColor: NSColor.systemRed.withAlphaComponent(0.85),
                    .font: NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
                ]
                tf.attributedStringValue = NSAttributedString(string: cell.display, attributes: attrs)
                cellView.wantsLayer = true
                cellView.layer?.backgroundColor = NSColor.systemRed.withAlphaComponent(0.16).cgColor
                cellView.layer?.cornerRadius = 0
                return cellView
            }

            if let staged {
                tf.stringValue = staged.newValue ?? parent.nullDisplayLabel
                tf.font = NSFont.monospacedSystemFont(ofSize: 12, weight: .medium)
                tf.textColor = staged.newValue == nil ? NSColor.tertiaryLabelColor : NSColor.labelColor
                cellView.wantsLayer = true
                cellView.layer?.backgroundColor = NSColor.systemYellow.withAlphaComponent(0.22).cgColor
                cellView.layer?.cornerRadius = 3
            } else {
                cellView.wantsLayer = false
                tf.stringValue = cell.kind == .null ? parent.nullDisplayLabel : cell.display
                switch cell.kind {
                case .null:
                    tf.font = NSFontManager.shared.convert(NSFont.monospacedSystemFont(ofSize: 11.5, weight: .regular), toHaveTrait: .italicFontMask)
                    tf.textColor = NSColor.tertiaryLabelColor
                    tf.alignment = .left
                case .int, .float:
                    tf.font = NSFont.monospacedDigitSystemFont(ofSize: 12, weight: .regular)
                    tf.textColor = NSColor.labelColor
                    tf.alignment = .right
                case .bool:
                    tf.font = NSFont.monospacedSystemFont(ofSize: 12, weight: .medium)
                    tf.textColor = (cell.display == "true") ? NSColor.systemGreen : NSColor.systemOrange
                    tf.alignment = .center
                case .json:
                    tf.font = NSFont.monospacedSystemFont(ofSize: 11.5, weight: .regular)
                    tf.textColor = NSColor.systemTeal
                    tf.alignment = .left
                case .bytes:
                    tf.font = NSFont.monospacedSystemFont(ofSize: 11.5, weight: .regular)
                    tf.textColor = NSColor.systemPurple
                    tf.alignment = .left
                case .timestamp, .string:
                    tf.font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
                    tf.textColor = NSColor.labelColor
                    tf.alignment = .left
                }
            }
            return cellView
        }

        @objc func handleClick(_ sender: NSTableView) {
            let row = sender.clickedRow
            let col = resolvedColumnIndex(forTableColumnIndex: sender.clickedColumn)
            if row >= 0 && col >= 0 && col < parent.result.columns.count {
                parent.onSelectCell(row, col)
            }
        }

        public func controlTextDidEndEditing(_ obj: Notification) {
            guard let tf = obj.object as? NSTextField else { return }
            let row = tf.tag / 100_000
            let col = tf.tag % 100_000
            guard row < parent.result.rows.count, col < parent.result.columns.count else { return }

            let newText = tf.stringValue
            let original = parent.result.rows[row][col]
            if newText == original.display { return }

            let colName = parent.result.columns[col].name
            let val: String? = (newText.uppercased() == "NULL" && original.kind == .null) ? nil : newText
            parent.onEditCell(row, col, colName, val)
        }
    }
}
