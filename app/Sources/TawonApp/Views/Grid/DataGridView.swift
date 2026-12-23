import AppKit
import SwiftUI

/// High-FPS virtualized AppKit NSTableView grid for large database result sets
/// with typed cell rendering, inline cell editing, row delete staging, and DataGrip-style
/// right-click copy/filter context menus.
struct NativeDataGridView: NSViewRepresentable {
    let result: QueryResult
    let stagedEdits: [String: StagedCellEdit]
    var stagedDeletes: Set<Int> = []
    /// New rows shown below the loaded ones until they are saved.
    var stagedInserts: [[String: String]] = []
    var relations: [TableRelationLink] = []
    var hiddenColumns: Set<String> = []
    var rowNumberOffset = 0
    var nullDisplayLabel = "NULL"
    let onSelectCell: (Int, Int) -> Void
    let onEditCell: (Int, Int, String, String?) -> Void
    var onToggleDeleteRow: (Int) -> Void = { _ in }
    var onRemoveInsert: (Int) -> Void = { _ in }
    var onFocus: () -> Void = {}
    var onQuickFilter: (String) -> Void = { _ in }
    var onJumpRelation: (TableRelationLink, String) -> Void = { _, _ in }

    func makeCoordinator() -> Coordinator {
        Coordinator(self)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: NSScrollView, context: Context) -> CGSize? {
        CGSize(
            width: proposal.width ?? 600,
            height: proposal.height ?? 260
        )
    }

    func makeNSView(context: Context) -> NSScrollView {
        let scrollView = NSScrollView()
        scrollView.hasVerticalScroller = true
        scrollView.hasHorizontalScroller = true
        scrollView.autohidesScrollers = true
        scrollView.borderType = .noBorder
        scrollView.drawsBackground = true
        scrollView.backgroundColor = TawonTheme.nsGridBg

        let tableView = GridTableView()
        tableView.style = .plain
        tableView.backgroundColor = TawonTheme.nsGridBg
        tableView.gridColor = TawonTheme.nsGridLine
        tableView.usesAlternatingRowBackgroundColors = false
        tableView.gridStyleMask = .solidHorizontalGridLineMask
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
        tableView.onFocus = { [weak coordinator = context.coordinator] in coordinator?.parent.onFocus() }
        tableView.onDelete = { [weak coordinator = context.coordinator] in coordinator?.deleteSelectedRow() }
        tableView.onEdit = { [weak coordinator = context.coordinator] in coordinator?.editSelectedCell() }

        scrollView.documentView = tableView
        context.coordinator.tableView = tableView
        context.coordinator.syncColumns(in: tableView)
        tableView.reloadData()
        return scrollView
    }

    func updateNSView(_ nsView: NSScrollView, context: Context) {
        let old = context.coordinator.parent
        context.coordinator.parent = self
        guard let tableView = nsView.documentView as? NSTableView else { return }
        // Selecting a cell also lands here. Reloading only on real changes keeps scrolling and typing smooth.
        guard old.result != result || old.stagedEdits != stagedEdits || old.stagedDeletes != stagedDeletes
            || old.stagedInserts != stagedInserts || old.hiddenColumns != hiddenColumns
            || old.nullDisplayLabel != nullDisplayLabel || old.rowNumberOffset != rowNumberOffset else { return }
        // Reloading drops the highlight while the selected cell stays set, so Delete would hit a row nobody sees selected.
        let selection = old.result == result ? tableView.selectedRowIndexes : []
        context.coordinator.syncColumns(in: tableView)
        tableView.reloadData()
        if let last = selection.last, last < tableView.numberOfRows {
            tableView.selectRowIndexes(selection, byExtendingSelection: false)
        }
    }

    @MainActor
    final class Coordinator: NSObject, NSTableViewDataSource, NSTableViewDelegate, NSTextFieldDelegate, NSMenuDelegate {
        var parent: NativeDataGridView
        weak var tableView: NSTableView?
        private var currentColumnSignature: [String] = []
        private var selectedColumn = 0

        init(_ parent: NativeDataGridView) {
            self.parent = parent
        }

        func buildContextMenu() -> NSMenu {
            let menu = NSMenu()
            menu.delegate = self
            return menu
        }

        func menuNeedsUpdate(_ menu: NSMenu) {
            menu.removeAllItems()
            guard let tv = tableView else { return }
            let row = tv.clickedRow
            let col = resolvedColumnIndex(forTableColumnIndex: tv.clickedColumn)
            if row >= parent.result.rows.count {
                let discard = NSMenuItem(title: "Discard New Row", action: #selector(ctxToggleDeleteRow), keyEquivalent: "")
                discard.target = self
                menu.addItem(discard)
                return
            }
            guard row >= 0 else { return }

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
            if let row = tableView?.clickedRow { delete(row) }
        }

        private func delete(_ row: Int) {
            if row >= parent.result.rows.count {
                parent.onRemoveInsert(row - parent.result.rows.count)
            } else if row >= 0, parent.result.editable {
                parent.onToggleDeleteRow(row)
            }
        }

        func deleteSelectedRow() {
            if let row = tableView?.selectedRow { delete(row) }
        }

        func editSelectedCell() {
            guard let tableView, tableView.selectedRow >= 0,
                  let column = tableView.tableColumns.firstIndex(where: { $0.identifier.rawValue == "col_\(selectedColumn)" }) else { return }
            tableView.editColumn(column, row: tableView.selectedRow, with: nil, select: true)
        }

        func tableViewSelectionDidChange(_ notification: Notification) {
            guard let row = tableView?.selectedRow, row >= 0, row < parent.result.rows.count else { return }
            parent.onSelectCell(row, selectedColumn)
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
                col.title = meta.name
                col.headerToolTip = "\(meta.name) (\(meta.dataType))"
                col.width = computeColumnWidth(index: idx, title: col.title)
                if meta.primaryKey == true, let key = NSImage(systemSymbolName: "key.fill", accessibilityDescription: "Primary key")?
                    .withSymbolConfiguration(.init(pointSize: 9, weight: .regular).applying(.init(paletteColors: [.tertiaryLabelColor]))) {
                    let badge = NSTextAttachment()
                    badge.image = key
                    let title = NSMutableAttributedString(string: meta.name + "  ", attributes: [.font: col.headerCell.font ?? .systemFont(ofSize: 11), .foregroundColor: NSColor.headerTextColor])
                    title.append(NSAttributedString(attachment: badge))
                    col.headerCell.attributedStringValue = title
                    col.width += 16
                }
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

        func numberOfRows(in tableView: NSTableView) -> Int {
            parent.result.rows.count + parent.stagedInserts.count
        }

        func tableView(_ tableView: NSTableView, viewFor tableColumn: NSTableColumn?, row: Int) -> NSView? {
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

            if row >= parent.result.rows.count {
                let draft = parent.stagedInserts[row - parent.result.rows.count]
                let columnIndex = Int(identifier.rawValue.dropFirst(4))
                let value = columnIndex.flatMap { draft[parent.result.columns[$0].name] }
                tf.isEditable = false
                tf.alignment = .left
                tf.font = NSFont.monospacedSystemFont(ofSize: 12, weight: .regular)
                tf.textColor = value == nil ? .tertiaryLabelColor : .labelColor
                tf.stringValue = identifier.rawValue == "__row_num__" ? "+" : (value ?? "default")
                cellView.wantsLayer = true
                cellView.layer?.backgroundColor = NSColor.systemGreen.withAlphaComponent(0.14).cgColor
                return cellView
            }

            if identifier.rawValue == "__row_num__" {
                tf.isEditable = false
                tf.alignment = .right
                tf.font = NSFont.monospacedDigitSystemFont(ofSize: 11, weight: .regular)
                tf.textColor = isRowDeleted ? NSColor.systemRed : NSColor.tertiaryLabelColor
                tf.stringValue = isRowDeleted ? "−\(row + 1 + parent.rowNumberOffset)" : "\(row + 1 + parent.rowNumberOffset)"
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
                cellView.layer?.backgroundColor = nil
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
            if row >= 0 && row < parent.result.rows.count && col >= 0 && col < parent.result.columns.count {
                selectedColumn = col
                parent.onSelectCell(row, col)
            }
        }

        func controlTextDidEndEditing(_ obj: Notification) {
            guard let tf = obj.object as? NSTextField else { return }
            let row = tf.tag / 100_000
            let col = tf.tag % 100_000
            guard row < parent.result.rows.count, col < parent.result.columns.count else { return }

            let newText = tf.stringValue
            let original = parent.result.rows[row][col]
            if let staged = parent.stagedEdits["\(row):\(col)"] {
                if newText == (staged.newValue ?? parent.nullDisplayLabel) { return }
            } else if newText == (original.kind == .null ? parent.nullDisplayLabel : original.display) {
                // Leaving a cell untouched must not stage an edit, least of all the word NULL as text.
                return
            }

            let colName = parent.result.columns[col].name
            let val: String? = newText == "NULL" ? nil : newText
            parent.onEditCell(row, col, colName, val)
        }
    }
}

/// Adds the grid's own keys: Delete stages a row delete, F2 or Return edits the selected cell.
final class GridTableView: NSTableView {
    var onFocus: (() -> Void)?
    var onDelete: (() -> Void)?
    var onEdit: (() -> Void)?

    /// Lines stop at the last row, so the space below stays empty.
    override func drawGrid(inClipRect clipRect: NSRect) {
        guard numberOfRows > 0 else { return }
        let rows = NSRect(x: clipRect.minX, y: clipRect.minY, width: clipRect.width, height: rect(ofRow: numberOfRows - 1).maxY - clipRect.minY)
        if rows.height > 0 { super.drawGrid(inClipRect: rows) }
    }

    override func becomeFirstResponder() -> Bool {
        let accepted = super.becomeFirstResponder()
        if accepted { onFocus?() }
        return accepted
    }

    override func mouseDown(with event: NSEvent) {
        onFocus?()
        super.mouseDown(with: event)
    }

    override func keyDown(with event: NSEvent) {
        switch event.keyCode {
        case 51, 117: onDelete?()
        case 120, 36: onEdit?()
        default: super.keyDown(with: event)
        }
    }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        // F2 is a menu key (next bookmark) unless the grid has focus.
        if window?.firstResponder === self, event.keyCode == 120, event.modifierFlags.isDisjoint(with: [.command, .shift, .option, .control]) {
            onEdit?()
            return true
        }
        return super.performKeyEquivalent(with: event)
    }
}
