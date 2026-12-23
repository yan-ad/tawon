# Tawon Roadmap

Tawon is a pure-native macOS database IDE (macOS 26+, SwiftUI + AppKit/TextKit 2, zero WebViews) powered by a standalone Go database engine (`tawon-engine`) over private Unix Domain Sockets, alongside `tawon-cli` and `tawon-mcp`.

> **Priority**: Core database management, schema engineering, data operations, and developer tooling come first. Optional AI features are intentionally deferred to the final future milestone.

---

## Completed Milestones

### Phase 1 — Core Go Engine & Native macOS 26 Shell
- [x] Standalone `tawon-engine` Go sidecar over private `0600` Unix Domain Socket with ephemeral session token & NDJSON JSON-RPC 2.0
- [x] Native macOS 26 SwiftUI + AppKit shell with Liquid Glass design system and zero WebViews
- [x] Native macOS Keychain credential storage (`KeychainStore`) with redacted `workspace.sqlite` persistence
- [x] Core native Go drivers: PostgreSQL, MySQL/MariaDB, SQLite, SQL Server, ClickHouse, Redis, MongoDB
- [x] Pluggable out-of-process driver agent interface for external drivers
- [x] Dialect registry (`engine/internal/dialect`), engine capability manifests (`engine/internal/manifest`), SQL statement splitter, risk classifier, and SSH tunneling

### Phase 2 — SQL IDE, Data Grid & Schema Explorer
- [x] Native AppKit / TextKit 2 SQL editor with syntax highlighting, line numbers, statement-at-caret & selection execution (`⌘↩`), and schema-aware autocomplete
- [x] Virtualized AppKit `NSTableView` data grid with inline cell editing, staged DML SQL preview, sorting, filtering, pagination, and Cell Inspector
- [x] Full-height Connection Sidebar with database/schema/table/column/index/foreign-key tree, regex search, and connection editor

### Phase 3 — Schema Engineering, Visual Tools & Specialized Browsers
- [x] Interactive ER Diagram viewer with table relationships
- [x] Schema Diff & reviewable DDL synchronization
- [x] Visual Table Structure Designer (alter columns and indexes)
- [x] Visual Query Execution Plan (`EXPLAIN`) inspector
- [x] Global Schema Object Search, Saved SQL Snippets, Persistent Query History, and Command Palette (`⌘K`)
- [x] Dedicated MongoDB Document Browser (document CRUD & pagination)
- [x] Dedicated Redis Key Browser (pattern search, TTL editing, String/Hash/List/Set/ZSet/Stream)
- [x] Driver Manager plus native Elasticsearch and Oracle drivers

### Phase 4 — Data Operations, Local File Analytics & Automation
- [x] Visual SQL Query Builder
- [x] Foreign-key-aware Mock Data Generator
- [x] Named SQL parameter binding (`:param` and `{{param}}`)
- [x] Streaming Export Studio (CSV, TSV, JSON, Markdown, SQL `INSERT`)
- [x] CSV / JSON table import, Cross-Database Data Transfer, and Row-Level Data Compare with sync SQL generation
- [x] Drag-and-drop local file instant preview & SQL querying (CSV, JSON, SQLite)
- [x] Workspace session & open tab restore
- [x] Full database SQL dump (`.sql` and `.sql.gz`)
- [x] `tawon-cli` and `tawon-mcp` standalone binaries

### Phase 5 — Workspace Polish, Environments & Server Monitoring
- [x] Connection Folders, environment tagging (`Dev`, `Stg`, `Prod`), color-coded connections, and sidebar environment filter pills
- [x] Server Activity Monitor (live sessions & running queries)
- [x] Native macOS 26 unified Liquid Glass toolbar and full-height floating sidebar

### Phase 6 — Charts, Profiling, Safety & Maintenance
- [x] Native Apple `Charts` visualization inside result grids (Bar, Line, Area, Donut + PNG export)
- [x] SQL Query Profiler & A/B Latency Benchmark (`query.benchmark`)
- [x] Staging & Production Safe-Update Guard with persistent Audit Trail (`audit_log`)
- [x] Database Maintenance console (`VACUUM`, `ANALYZE`, integrity checks)

### Phase 7 — Parquet Analytics, SQL Tooling, Bastion SSH & RBAC
- [x] Pure-Go Apache Parquet (`.parquet` / `.pq`) instant file inspection & SQL querying
- [x] Tokenizer-based Go SQL Formatter (`query.format`) & Static SQL Linter (`query.lint`) with live editor diagnostics
- [x] Connection URI quick-paste parser (`postgres://`, `mysql://`, `mongodb+srv://`, `redis://`, etc.)
- [x] SSH Bastion / ProxyJump multi-hop tunnel chaining
- [x] Result-Set Baseline Pin & Side-by-Side Diff (`ResultDiffSheet`)
- [x] Database Users & Roles Inspector in Server Monitor

### Phase 8 — Documentation, Navigation, Restore & Productivity
- [x] Schema Documentation & Data Dictionary generator (Markdown + Mermaid `erDiagram` + standalone HTML)
- [x] Bidirectional Foreign-Key Row Jump from result grid cells (parent & referencing child rows)
- [x] `.sql` and `.sql.gz` Backup Restore with read-only protection & audit logging
- [x] Visual Create Table Wizard
- [x] Native AppKit Find & Replace (`⌘F`) in SQL editor
- [x] Live column summary statistics in Cell Inspector (Non-Null, Nulls, Distinct, Min, Max, Avg, Sum)
- [x] Built-in curated SQL templates library

---

### Phase 9 — Preferences, Excel (`.xlsx`), Table Clone/Rename & CLI Toolkit
- [x] **Workspace & Editor Preferences (`⌘,`)**: Persistent settings backed by `workspace.sqlite` (`settings.get` / `settings.save`) — editor font size (live-applied to SQL editor), indent width, default row limit, query timeout, NULL placeholder, auto-format toggle, safe-write policy (`read_only` / `safe_write` / `high_risk_write`), and destructive confirmation controls
- [x] **Pure-Go Excel (`.xlsx`) Export, Import & Instant Preview**: Spec-compliant pure-Go OOXML `.xlsx` writer and reader (`engine/internal/xlsx`, zero external deps) integrated into Export Studio, Data Studio Import, and drag-and-drop local file analytics
- [x] **Table Duplicate & Rename Actions**: Clone tables (schema only or schema + rows) and rename tables in place with dialect-accurate DDL (`ALTER TABLE`, `RENAME TABLE`, `sp_rename`), read-only protection, and audit logging
- [x] **Expanded `tawon-cli` Automation Toolkit**: Terminal & CI subcommands (`engines`, `connections`, `tables`, `query`, `export`, `dump`, `restore`, `diff`, `data-compare`, `docs`, `lint`, `format`, `benchmark`) with `--json` output and `--read-only` enforcement

### Phase 10 — Deep Schema, Object Management & Data Grid Pro
- [x] **Database Object Browser & Source Editor**: Grouped sidebar nodes by type (Views, Triggers, Functions/Procedures, Indexes) with DDL source editor, Copy DDL, and direct Column Lineage analysis on views
- [x] **Schema & Database Lifecycle Actions**: Create/Drop Database and Create/Drop Schema (`schema.namespaceDDL`) with dialect-aware DDL, read-only guard, and audit logging
- [x] **Column & Field Lineage Analyzer**: Go SQL parser (`dialect.AnalyzeLineage` + `query.lineage` + `tawon-cli lineage`) tracing `SELECT`, `WITH` CTEs, `JOIN`s, `INSERT … SELECT`, and `CREATE VIEW … AS` into an interactive native SwiftUI Field Lineage sheet
- [x] **Pinned Sidebar Objects**: Persistent pinned tables/views stored in `workspace.sqlite` (`pinned_items`) displayed in a collapsible **Pinned** section at the top of the sidebar
- [x] **Data Grid Pro Controls**: Live column visibility picker & column search popover, `NOT LIKE` / `IS NULL` / `IS NOT NULL` right-click cell context filters, Auto-Fit All Columns, custom NULL display placeholder, and multi-statement tabbed result grids

### Phase 11 — Connectivity, Migration, Vault Backups & NoSQL Power Consoles
- [x] **Connection Profile Importers**: Auto-detecting DBeaver (`data-sources.json`) and Navicat (`.ncx` XML) profile importer (`connection.importExternal`)
- [x] **SSH Config Discovery**: Parse `~/.ssh/config` hosts (`ssh.listConfigHosts`) with one-click auto-fill (Host, Port, User, IdentityFile, ProxyJump) inside the Connection Editor
- [x] **Encrypted Workspace Vault (`.tawonvault`)**: Password-protected AES-256-GCM + `scrypt` backup & restore (`vault.export` / `vault.import`) for connections, saved SQL snippets, and workspace preferences
- [x] **Deep-Link URI & Local File Handler**: `tawon://connect?...` deep-link parser and native macOS `.onOpenURL` handler for links and local `.csv`/`.xlsx`/`.parquet`/`.sqlite` files
- [x] **Redis & MongoDB Power Upgrades**: Interactive Redis Command Console (`redis.command` with read-only guard and quick-command chips) and MongoDB Aggregation Pipeline runner (`mongo.aggregate` with `$out`/`$merge` read-only guard)

### Phase 11b — Scheduled Backups, Task History, SQL Folder Batch & Redis Pub/Sub
- [x] **Scheduled Background Backups & Task History**: Recurring local backup scheduler (`backup_schedules`) with automatic retention pruning, persistent `task_history` drawer with "Reveal in Finder", and graceful scheduler lifecycle
- [x] **External `.sql` Project Folder Batch Runner**: Recursively scan local script directories (`sqlfolder.list`), preview SQL inline, and execute ordered multi-file batches (`sqlfolder.runBatch`) with per-file diagnostics
- [x] **Redis Pub/Sub Monitor**: Active channel discovery (`PUBSUB CHANNELS`), bounded live message capture (`SUBSCRIBE`), and guarded `PUBLISH` console inside the Redis Browser

---

## Upcoming Milestones (Database Management & Tooling)

### Phase 12 — Extended Database Engines (Native Go + Agent Drivers)
- [x] **SQL Engines, First Batch**: CockroachDB, TiDB, StarRocks / Apache Doris, Dolt, Amazon Redshift, QuestDB, Trino / Presto, Turso / libSQL, and Cloudflare D1
- [x] **Document, Search, Vector & Time-Series (read-only)**: CouchDB (Mango), Meilisearch, Qdrant, and InfluxDB 2 (Flux)
- [ ] **Analytics & Distributed SQL**: DuckDB, OceanBase, Snowflake, BigQuery, Databricks
- [ ] **Embedded, Edge & Versioned SQL**: RQLite, H2, Firebird, Dolt branch, commit log & diff browser
- [ ] **Search, Vector, Time-Series & Graph**: Milvus, Weaviate, Neo4j (Cypher editor & graph canvas), Cassandra / ScyllaDB, TDengine
- [ ] **Enterprise & Legacy Engines**: SAP HANA, IBM DB2, Informix, Teradata, Vertica, Exasol, Dameng, KingbaseES, openGauss, HighGo, and Custom JDBC bridge agent

### Phase 13 — Middleware, Message Queues & Infrastructure Consoles
- [ ] **Message Queue Consoles**: Apache Kafka, RabbitMQ, RocketMQ, Apache Pulsar, MQTT — topic/queue inspection, consumer group lag, message browsing/search/publish/trace, and broker monitoring
- [ ] **Config & Service Discovery Browsers**: etcd, ZooKeeper, Consul KV, and Nacos — hierarchical key tree, live watch, config version history, and diff
- [ ] **Object Storage Browser**: S3 / MinIO / R2 bucket explorer with instant Parquet/CSV/JSON preview

### Phase 14 — Extensibility, Debugging, Sync & Enterprise Tooling
- [ ] **Sandboxed Plugin Runtime**: Signed out-of-process driver & tool plugin system with Go SDK and local plugin manager
- [ ] **Stored Procedure / PL Debugger**: Breakpoints, stepping, and variable inspection for supported engines (PostgreSQL `pldbgapi`, Oracle)
- [ ] **Encrypted Cloud Workspace Sync**: Sync connections, folders, and snippets via WebDAV, S3, or Git
- [ ] **Diagnostics & Polish**: Connection latency/TLS/SSH troubleshooter, structured engine logs inspector, custom keyboard shortcuts, SQL Code Snapshot image export, and native auto-updater
- [ ] **MCP Policy & Desktop UI Bridge**: Per-connection/per-database access policies (`read_only`, `safe_write`, `high_risk_write`) and desktop UI bridge commands for `tawon-mcp`

---

## Deferred / Future

### Phase 15 — Optional AI SQL Assistant *(Deferred)*
- [ ] *Explicitly deferred until core database management and developer tooling milestones are complete.* Natural-language-to-SQL generation, query explanation, index/optimization suggestions, and safety-checked execution with user-configured local or remote model providers.
