import Foundation

/// Pure text transforms behind the SQL editor's commands. Offsets are UTF-16, matching NSTextView.
enum SQLTextCommands {
    struct Edit: Equatable {
        var text: String
        var selection: NSRange
    }

    enum Region: UInt8 { case code, string, comment }

    // MARK: - Lexing

    /// Marks each UTF-16 unit as code, quoted text, or comment. Unterminated regions run to the end.
    static func regions(in text: String) -> [Region] {
        let u = Array(text.utf16)
        var out = [Region](repeating: .code, count: u.count)
        let quote = UInt16(UnicodeScalar("'").value), dquote = UInt16(UnicodeScalar("\"").value), tick = UInt16(UnicodeScalar("`").value)
        let dash = UInt16(UnicodeScalar("-").value), slash = UInt16(UnicodeScalar("/").value), star = UInt16(UnicodeScalar("*").value)
        let dollar = UInt16(UnicodeScalar("$").value), newline = UInt16(10)

        func fill(_ start: Int, _ end: Int, _ region: Region) {
            for k in start..<min(end, u.count) { out[k] = region }
        }

        var i = 0
        while i < u.count {
            let c = u[i]
            if c == quote || c == dquote || c == tick {
                var j = i + 1
                while j < u.count {
                    if u[j] == c {
                        if j + 1 < u.count, u[j + 1] == c { j += 2; continue }
                        break
                    }
                    j += 1
                }
                fill(i, j + 1, .string)
                i = j + 1
            } else if c == dash, i + 1 < u.count, u[i + 1] == dash {
                var j = i
                while j < u.count, u[j] != newline { j += 1 }
                fill(i, j, .comment)
                i = j
            } else if c == slash, i + 1 < u.count, u[i + 1] == star {
                var j = i + 2
                while j + 1 < u.count, !(u[j] == star && u[j + 1] == slash) { j += 1 }
                let end = j + 1 < u.count ? j + 2 : u.count
                fill(i, end, .comment)
                i = end
            } else if c == dollar, i == 0 || !isWord(u[i - 1]), let tagEnd = dollarTagEnd(u, from: i) {
                let tag = u[i..<tagEnd]
                var j = tagEnd
                while j + tag.count <= u.count, u[j..<(j + tag.count)] != tag { j += 1 }
                let end = j + tag.count <= u.count ? j + tag.count : u.count
                fill(i, end, .string)
                i = end
            } else {
                i += 1
            }
        }
        return out
    }

    /// End of a `$tag$` opener starting at `start`, or nil when it is not one (for example `$1`).
    private static func dollarTagEnd(_ u: [UInt16], from start: Int) -> Int? {
        var j = start + 1
        if j < u.count, (48...57).contains(u[j]) { return nil }
        while j < u.count, isWord(u[j]) { j += 1 }
        return j < u.count && u[j] == 36 ? j + 1 : nil
    }

    private static func isWord(_ c: UInt16) -> Bool {
        (48...57).contains(c) || (65...90).contains(c) || (97...122).contains(c) || c == 95 || c > 127
    }

    private static func isSpace(_ c: UInt16) -> Bool { c == 32 || (9...13).contains(c) }

    // MARK: - Statements

    /// Trimmed ranges of each statement, including its trailing semicolon.
    static func statements(in text: String) -> [NSRange] {
        let u = Array(text.utf16)
        let kinds = regions(in: text)
        var result: [NSRange] = []

        func add(_ from: Int, _ to: Int) {
            var s = from, e = to
            while s < e, isSpace(u[s]) { s += 1 }
            while e > s, isSpace(u[e - 1]) { e -= 1 }
            guard s < e else { return }
            // A stretch of only comments or a lone semicolon is not runnable.
            guard (s..<e).contains(where: { kinds[$0] != .comment && !isSpace(u[$0]) && u[$0] != 59 }) else { return }
            result.append(NSRange(location: s, length: e - s))
        }

        var start = 0
        for i in u.indices where u[i] == 59 && kinds[i] == .code {
            add(start, i + 1)
            start = i + 1
        }
        add(start, u.count)
        return result
    }

    /// The statement the caret is in. Between statements it is the one just ended on the same line, else the next one.
    static func statementIndex(at location: Int, in statements: [NSRange], text: String) -> Int? {
        guard !statements.isEmpty else { return nil }
        if let inside = statements.firstIndex(where: { location >= $0.location && location <= NSMaxRange($0) }) { return inside }
        let ns = text as NSString
        if let previous = statements.lastIndex(where: { NSMaxRange($0) < location }) {
            let gap = ns.substring(with: NSRange(location: NSMaxRange(statements[previous]), length: location - NSMaxRange(statements[previous])))
            if !gap.contains("\n") || previous == statements.count - 1 { return previous }
        }
        return statements.firstIndex { $0.location > location } ?? statements.count - 1
    }

    // MARK: - Lines

    private struct Lines {
        var items: [String]
        var first: Int
        var last: Int
        /// Selection start and end as offsets into the first and last line.
        var startColumn: Int
        var endColumn: Int

        func edit() -> Edit {
            let head = items[..<first].reduce(0) { $0 + $1.utf16.count + 1 }
            let toLast = items[..<last].reduce(0) { $0 + $1.utf16.count + 1 }
            let start = head + min(max(startColumn, 0), items[first].utf16.count)
            let end = toLast + min(max(endColumn, 0), items[last].utf16.count)
            return Edit(text: items.joined(separator: "\n"), selection: NSRange(location: start, length: max(0, end - start)))
        }
    }

    private static func lines(_ text: String, _ selection: NSRange) -> Lines {
        let items = text.components(separatedBy: "\n")
        var first = 0, last = 0, startColumn = 0, endColumn = 0, offset = 0
        for (index, line) in items.enumerated() {
            let end = offset + line.utf16.count
            if selection.location >= offset { first = index; startColumn = selection.location - offset }
            if NSMaxRange(selection) >= offset { last = index; endColumn = NSMaxRange(selection) - offset }
            offset = end + 1
        }
        // A selection ending at the start of a line does not include that line.
        if last > first, endColumn == 0 {
            last -= 1
            endColumn = items[last].utf16.count
        }
        return Lines(items: items, first: first, last: last, startColumn: startColumn, endColumn: endColumn)
    }

    static func toggleLineComment(_ text: String, _ selection: NSRange) -> Edit {
        var l = lines(text, selection)
        let block = l.items[l.first...l.last]
        let filled = block.filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
        let uncomment = !filled.isEmpty && filled.allSatisfy { $0.trimmingCharacters(in: .whitespaces).hasPrefix("--") }
        let skipBlank = !filled.isEmpty
        for i in l.first...l.last {
            let line = l.items[i]
            if skipBlank, line.trimmingCharacters(in: .whitespaces).isEmpty { continue }
            let indent = String(line.prefix { $0 == " " || $0 == "\t" })
            let body = String(line.dropFirst(indent.count))
            let updated: String
            if uncomment {
                updated = indent + String(body.dropFirst(body.hasPrefix("-- ") ? 3 : 2))
            } else {
                updated = indent + "-- " + body
            }
            let delta = updated.utf16.count - line.utf16.count
            if i == l.first, l.startColumn > indent.utf16.count || (selection.length == 0 && delta > 0) {
                l.startColumn = max(indent.utf16.count, l.startColumn + delta)
            }
            if i == l.last { l.endColumn = max(0, l.endColumn + delta) }
            l.items[i] = updated
        }
        return l.edit()
    }

    static func toggleBlockComment(_ text: String, _ selection: NSRange) -> Edit {
        let ns = text as NSString
        let picked = ns.substring(with: selection)
        let trimmed = picked.trimmingCharacters(in: .whitespacesAndNewlines)
        let updated: String
        if trimmed.hasPrefix("/*"), trimmed.hasSuffix("*/"), trimmed.count >= 4 {
            updated = String(trimmed.dropFirst(2).dropLast(2)).trimmingCharacters(in: .whitespaces)
        } else {
            updated = picked.isEmpty ? "/*  */" : "/* \(picked) */"
        }
        let result = ns.replacingCharacters(in: selection, with: updated)
        let caret = picked.isEmpty
            ? NSRange(location: selection.location + 3, length: 0)
            : NSRange(location: selection.location, length: updated.utf16.count)
        return Edit(text: result, selection: caret)
    }

    static func insertLineBelow(_ text: String, _ selection: NSRange) -> Edit {
        var l = lines(text, selection)
        let indent = String(l.items[l.last].prefix { $0 == " " || $0 == "\t" })
        l.items.insert(indent, at: l.last + 1)
        l.first = l.last + 1
        l.last = l.first
        l.startColumn = indent.utf16.count
        l.endColumn = l.startColumn
        return l.edit()
    }

    static func joinLines(_ text: String, _ selection: NSRange) -> Edit? {
        var l = lines(text, selection)
        let end = l.last == l.first ? l.first + 1 : l.last
        guard end < l.items.count else { return nil }
        let head = l.items[l.first].replacing(/\s+$/, with: "")
        let tail = l.items[(l.first + 1)...end].map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
        l.items.replaceSubrange(l.first...end, with: [([head] + tail).joined(separator: " ")])
        l.last = l.first
        l.startColumn = head.utf16.count
        l.endColumn = l.startColumn
        return l.edit()
    }

    static func copyLines(_ text: String, _ selection: NSRange, down: Bool) -> Edit {
        var l = lines(text, selection)
        let block = Array(l.items[l.first...l.last])
        l.items.insert(contentsOf: block, at: l.last + 1)
        if down {
            l.first += block.count
            l.last += block.count
        }
        return l.edit()
    }

    static func deleteLines(_ text: String, _ selection: NSRange) -> Edit {
        var l = lines(text, selection)
        l.items.removeSubrange(l.first...l.last)
        if l.items.isEmpty { l.items = [""] }
        l.first = min(l.first, l.items.count - 1)
        l.last = l.first
        l.endColumn = l.startColumn
        return l.edit()
    }

    static func moveLines(_ text: String, _ selection: NSRange, down: Bool) -> Edit? {
        var l = lines(text, selection)
        if down {
            guard l.last + 1 < l.items.count else { return nil }
            l.items.insert(l.items.remove(at: l.last + 1), at: l.first)
            l.first += 1
            l.last += 1
        } else {
            guard l.first > 0 else { return nil }
            l.items.insert(l.items.remove(at: l.first - 1), at: l.last)
            l.first -= 1
            l.last -= 1
        }
        return l.edit()
    }

    static func indent(_ text: String, _ selection: NSRange, width: Int) -> Edit {
        var l = lines(text, selection)
        for i in l.first...l.last where !l.items[i].isEmpty { l.items[i] = String(repeating: " ", count: width) + l.items[i] }
        l.startColumn += width
        l.endColumn += width
        return l.edit()
    }

    static func outdent(_ text: String, _ selection: NSRange, width: Int) -> Edit {
        var l = lines(text, selection)
        for i in l.first...l.last {
            let line = l.items[i]
            let removed = line.hasPrefix("\t") ? 1 : min(width, line.prefix { $0 == " " }.count)
            l.items[i] = String(line.dropFirst(removed))
            if i == l.first { l.startColumn -= removed }
            if i == l.last { l.endColumn -= removed }
        }
        return l.edit()
    }

    // MARK: - Case and naming

    /// Applies `transform` to the selection, or to the word at the caret when nothing is selected.
    static func transformSelection(_ text: String, _ selection: NSRange, _ transform: (String) -> String) -> Edit? {
        let ns = text as NSString
        var range = selection
        if range.length == 0 {
            let u = Array(text.utf16)
            var s = range.location, e = range.location
            while s > 0, isWord(u[s - 1]) { s -= 1 }
            while e < u.count, isWord(u[e]) { e += 1 }
            range = NSRange(location: s, length: e - s)
        }
        guard range.length > 0 else { return nil }
        let updated = transform(ns.substring(with: range))
        return Edit(
            text: ns.replacingCharacters(in: range, with: updated),
            selection: NSRange(location: range.location, length: updated.utf16.count)
        )
    }

    static func toggledCase(_ s: String) -> String {
        s == s.uppercased() ? s.lowercased() : s.uppercased()
    }

    /// snake_case → camelCase → PascalCase → SCREAMING_SNAKE → snake_case.
    static func nextNamingStyle(_ s: String) -> String {
        let words = s
            .replacing(/([a-z0-9])([A-Z])/) { "\($0.output.1)_\($0.output.2)" }
            .split(whereSeparator: { $0 == "_" || $0 == "-" || $0 == " " })
            .map { $0.lowercased() }
        guard let head = words.first else { return s }
        let snake = words.joined(separator: "_")
        let camel = head + words.dropFirst().map(\.capitalized).joined()
        let pascal = words.map(\.capitalized).joined()
        let styles = [snake, camel, pascal, snake.uppercased()]
        let current = styles.firstIndex(of: s) ?? styles.count - 1
        return (1...styles.count).map { styles[(current + $0) % styles.count] }.first { $0 != s } ?? s
    }

    static func setKeywordCase(_ text: String, keywords: Set<String>, upper: Bool) -> String {
        let kinds = regions(in: text)
        var u = Array(text.utf16)
        var i = 0
        while i < u.count {
            guard kinds[i] == .code, isWord(u[i]) else { i += 1; continue }
            var j = i
            while j < u.count, kinds[j] == .code, isWord(u[j]) { j += 1 }
            let word = String(decoding: u[i..<j], as: UTF16.self)
            if keywords.contains(word.uppercased()) {
                u.replaceSubrange(i..<j, with: Array((upper ? word.uppercased() : word.lowercased()).utf16))
            }
            i = j
        }
        return String(decoding: u, as: UTF16.self)
    }

    /// Drops comments and collapses whitespace, leaving quoted text and optimizer hints untouched.
    static func compress(_ text: String) -> String {
        let kinds = regions(in: text)
        let u = Array(text.utf16)
        var out: [UInt16] = []
        var pendingSpace = false
        var i = 0
        while i < u.count {
            if kinds[i] == .comment {
                var j = i
                while j < u.count, kinds[j] == .comment { j += 1 }
                let isHint = i + 2 < u.count && u[i] == 47 && (u[i + 2] == 43 || u[i + 2] == 33)
                if isHint {
                    if !out.isEmpty { out.append(32) }
                    out.append(contentsOf: u[i..<j])
                }
                pendingSpace = true
                i = j
            } else if kinds[i] == .code, isSpace(u[i]) {
                pendingSpace = true
                i += 1
            } else {
                if pendingSpace, !out.isEmpty { out.append(32) }
                pendingSpace = false
                out.append(u[i])
                i += 1
            }
        }
        return String(decoding: out, as: UTF16.self)
    }

    /// Turns pasted lines, tabs, or commas into `IN (…)`. Values stay unquoted only when all are numbers.
    static func inCondition(from pasted: String) -> String? {
        let values = pasted
            .split(whereSeparator: { $0.isNewline || $0 == "\t" || $0 == "," })
            .map { $0.trimmingCharacters(in: .whitespaces) }
            .filter { !$0.isEmpty }
        guard !values.isEmpty else { return nil }
        // Leading zeros mean an identifier such as a phone number or postal code, so those are quoted.
        let numeric = values.allSatisfy { $0.wholeMatch(of: /-?(0|[1-9]\d*)(\.\d+)?/) != nil }
        let list = numeric ? values : values.map { "'" + $0.replacingOccurrences(of: "'", with: "''") + "'" }
        return "IN (" + list.joined(separator: ", ") + ")"
    }

    /// Replaces the first `*` of the statement's select list with the columns of its first table.
    static func expandStar(_ text: String, statement: NSRange, columns: [String: [String]]) -> Edit? {
        let ns = text as NSString
        let body = ns.substring(with: statement)
        guard let star = body.firstMatch(of: /(?i)\bselect\s+(?:distinct\s+)?(\*)/),
              let from = body.firstMatch(of: /(?i)\bfrom\s+([\w."`\[\]]+)/) else { return nil }
        let table = from.output.1.split(separator: ".").last.map { $0.trimmingCharacters(in: CharacterSet(charactersIn: "\"`[]")) } ?? ""
        guard let names = columns.first(where: { $0.key.caseInsensitiveCompare(table) == .orderedSame })?.value, !names.isEmpty else { return nil }
        let starRange = NSRange(star.output.1.startIndex..<star.output.1.endIndex, in: body)
        let range = NSRange(location: statement.location + starRange.location, length: starRange.length)
        let list = names.joined(separator: ", ")
        return Edit(
            text: ns.replacingCharacters(in: range, with: list),
            selection: NSRange(location: range.location + list.utf16.count, length: 0)
        )
    }
}
