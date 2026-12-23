# Tawon

A native macOS database IDE (macOS 26+) built with Swift (SwiftUI + AppKit/TextKit 2) and a Go database engine sidecar over Unix Domain Sockets.

## Architecture

- **`engine/` (Go)**: Standalone database engine binary (`tawon-engine`) exposing a JSON-RPC 2.0 API over a per-session Unix Domain Socket (with stdio support for CLI/MCP reuse).
  - Native drivers: PostgreSQL, MySQL/MariaDB, SQLite, SQL Server, ClickHouse, Redis, MongoDB.
  - Pluggable out-of-process driver agent interface for external/JDBC engines.
  - Dialect profiles, SQL statement splitter, query risk classifier, DML preview generator, SSH tunneling, and local SQLite workspace store.
- **`app/` (Swift, macOS 26+)**: Native macOS client.
  - SwiftUI workspace shell with macOS 26 Liquid Glass materials and native window chrome.
  - AppKit `NSTextView` / TextKit 2 SQL editor with syntax highlighting, line numbers, statement-at-caret execution (`Cmd+Enter`), and schema-aware completion.
  - AppKit `NSTableView` virtualized data grid with inline editing, staged change preview, sorting, filtering, cell inspector, and export.
  - Native macOS Keychain credential storage.

## Quick Start

See [ROADMAP.md](ROADMAP.md) for the full feature matrix and upcoming milestones.

```bash
# Build Go engine + Swift app and create build/Tawon.app
make bundle

# Launch Tawon.app
make run

# Run all Go engine tests
make test-engine

# Build Swift app only
make build-app
```
