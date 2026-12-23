import AppKit
import SwiftUI

/// Native Settings & MCP Server / CLI Integration sheet.
public struct MCPSettingsSheet: View {
    @Environment(\.dismiss) private var dismiss
    @LocalState private var allowWrite: Bool = false
    @LocalState private var copied: Bool = false

    private var mcpBinaryPath: String {
        if let res = Bundle.main.resourceURL?.appendingPathComponent("tawon-mcp").path,
           FileManager.default.fileExists(atPath: res) {
            return res
        }
        return "/path/to/tawon/build/tawon-mcp"
    }

    private var mcpJSON: String {
        let args = allowWrite ? "[\"--allow-write\"]" : "[]"
        return """
        {
          "mcpServers": {
            "tawon": {
              "command": "\(mcpBinaryPath)",
              "args": \(args)
            }
          }
        }
        """
    }

    public init() {}

    public var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            HStack {
                VStack(alignment: .leading, spacing: 2) {
                    Text("MCP Server & CLI Integration")
                        .font(.headline)
                    Text("Expose your saved Tawon connections safely to AI coding agents and terminal scripts.")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer()
                Button("Done") { dismiss() }
                    .buttonStyle(.bordered)
                    .keyboardShortcut(.cancelAction)
            }

            Divider()

            Toggle("Allow write SQL statements in MCP (default: Read-Only)", isOn: $allowWrite)

            Text("Add to .mcp.json / agent MCP settings:")
                .font(.caption.bold())
                .foregroundStyle(.secondary)

            Text(mcpJSON)
                .font(.system(size: 12, design: .monospaced))
                .textSelection(.enabled)
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(TawonTheme.muted.opacity(0.4), in: RoundedRectangle(cornerRadius: 10))

            HStack {
                Button {
                    NSPasteboard.general.clearContents()
                    NSPasteboard.general.setString(mcpJSON, forType: .string)
                    copied = true
                } label: {
                    Label(copied ? "Copied!" : "Copy MCP JSON", systemImage: copied ? "checkmark" : "doc.on.doc")
                }
                .buttonStyle(.borderedProminent)

                Spacer()
            }

            Divider()

            Text("CLI Examples (tawon-cli)")
                .font(.caption.bold())
                .foregroundStyle(.secondary)
            Text("""
            tawon-cli connections --json
            tawon-cli tables "Tawon Playground (SQLite)"
            tawon-cli query "Tawon Playground (SQLite)" "SELECT * FROM customers" --json
            """)
            .font(.system(size: 11.5, design: .monospaced))
            .textSelection(.enabled)
            .padding(10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(TawonTheme.muted.opacity(0.4), in: RoundedRectangle(cornerRadius: 10))
        }
        .padding(18)
        .frame(width: 580)
    }
}
