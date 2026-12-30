# Changelog

All notable changes to MyDB are documented in this file. The section of the
current version is included in the release notes of updates built with
`go tool mygo build`.

## 0.7.1

### SQL editor

- **Floating statement-block actions**: hovering a statement block in a
  multi-block script now floats a compact elevated action bar above it with
  **Run**, **Explain**, **Format** and **Copy SQL**, instead of keeping a bar
  above every block. The bar stays while the pointer moves onto its buttons and
  hides after a short hover grace period when the pointer leaves the editor;
  the compact bar sits near the pointer above the hovered line, flush against
  it, and the grace period lets the pointer cross onto the bar without
  dismissing it; when the hovered line is at the top edge the bar drops below
  it so the first line is never covered; clicking a line number and the
  toolbar **Run Block** shortcut keep working.
- **Floating selection actions**: selecting SQL text shows the same action bar
  above the selection with **Run Selection**, **Explain**, **Format** and
  **Copy SQL**. Actions keep the selection and editor focus, the bar follows
  the selection while scrolling, and it flips below the selection when there is
  no room above so the first line stays visible.

## 0.7.0

### Connection tree and management

- **DBX-style connection tree**: connections now expand to databases/schemas
  with categorized folders for Tables, Views, Procedures, Functions, Triggers,
  Events, Sequences and Queries. Folders show object counts and color icons,
  empty categories stay hidden except where the engine supports creating those
  objects, search reveals matching folders, and a Users & Permissions leaf is
  shown for SQL engines. MySQL and MariaDB schema loading also lists events.
- **Management entry points**: connection context menus and the command palette
  now expose Users & Permissions, Server Activity, Server Information, Compare
  Table Structure, Compare Table Data, Transfer Data, Restore SQL, Database
  Objects and ER Diagram, with engine-aware enablement and read-only guards.

### SQL editor

- **SQL statement blocks**: scripts are recognized as executable blocks using
  a dialect-aware lexer that handles semicolons, strings, comments, PostgreSQL
  dollar quotes, MySQL `DELIMITER` and routine/trigger `BEGIN … END` bodies.
  Multi-block scripts show an inline **Run block** bar above each block,
  clicking a line number runs its block, and **Run Block** or `⌘⇧⏎` runs the
  block under the caret. Selecting text switches the toolbar to **Run
  Selection** and `⌘⏎` runs only the selection, while destructive statements
  still ask for confirmation.

### Test data and tooling

- **Expanded local test data**: seeded additional products (8 rows), views,
  audit tables, routines, triggers, events, sequences, indexes, MongoDB reviews
  and Redis keys for the baseline engines, plus dedicated seed files for
  MariaDB, ClickHouse, CockroachDB, TiDB, SQL Server and Oracle.
- **Local test script**: `scripts/local-test-db.sh` now manages SQLite plus all
  eleven Docker test instances with `start`, `seed`, `status`, `stop`, `down`
  and `reset`; `status` reports row/object counts and connection info for every
  engine, and live integration/UI tests cover MariaDB, ClickHouse, CockroachDB,
  TiDB, SQL Server and Oracle.

## 0.6.0

### Database engines

- **Twenty-six additional engines**: added protocol-compatible engines using
  the existing pure-Go PostgreSQL (`pgx`), MySQL, Redis and MongoDB drivers —
  Amazon Redshift, YugabyteDB, OceanBase, SingleStore, StarRocks, Doris,
  Greenplum, TimescaleDB, CrateDB, Materialize, RisingWave, Valkey, FerretDB
  and Amazon DocumentDB — plus dedicated pure-Go drivers for Snowflake
  (`gosnowflake`), Firebird (`firebirdsql`), Trino (`trino-go-client`), Presto
  (`prestodb/presto-go-client`), Vertica (`vertica-sql-go`), SAP HANA
  (`SAP/go-hdb`), Databricks SQL (`databricks-sql-go`), Exasol
  (`exasol-driver-go`), MonetDB (`MonetDB-Go/v2`), libSQL/Turso
  (`libsql-client-go`) and Amazon Athena (`athenadriver`), plus HTTP REST
  Elasticsearch/OpenSearch support (index browser, Query DSL search, mapping,
  document CRUD, index management), bringing MyDB to thirty-seven engines. Includes
  engine-picker defaults, ports, SSL modes and icons; Redshift
  `information_schema` inspection and `CANCEL` activity support; PostgreSQL/
  MySQL-compatible inspection, paging, editing, DDL helpers, dumps,
  users/permissions, diff and dashboard paths; engine-specific table-designer
  types and identity SQL; Redis-protocol Valkey support; MongoDB-protocol
  FerretDB/DocumentDB support with TLS by default for DocumentDB; and
  Firebird `RDB$`, Vertica `v_catalog`, SAP HANA/Exasol `SYS`, MonetDB `sys`,
  SQLite-compatible libSQL and `information_schema` inspectors for the
  dedicated-driver engines.

### Configuration and localization

- **Configuration import/export**: export saved connections and preferences as
  portable JSON (passwords and SSH secrets omitted by default; CLI supports
  `--include-secrets`) and import MyDB exports, `mydb.json` files, connection
  arrays or single connection objects from Settings, the File menu, the command
  palette or `mydb config import`. Import validates every connection first,
  asks for confirmation, updates matching IDs, preserves locally stored
  passwords when omitted, applies preferences such as theme/language/editor
  options, and reports counts/errors.
- **Settings layout**: reorganized the Settings dialog into a responsive
  two-column card layout — appearance, SQL editor/execution and behavior on
  the left; updates, data directory and configuration import/export on the
  right — with a compact header and a single Done action.
- **English / Simplified Chinese switching**: keep the language chooser in
  Settings and the application menu, add a one-click status-bar toggle, honor
  an explicit saved language over the system locale, and translate the
  MongoDB drop-collection menu label.
- **Connection dialog alignment**: host and port now share one aligned row in
  the connection dialog.

### CLI and MCP integrations

- **Headless CLI**: `mydb connections`, `schema`, `query`, `dump` and `mcp`.
  Supports text, CSV and JSON output, reads SQL from arguments or stdin, uses
  saved connections and SSH tunnels, requires `--write` for non-read-only SQL,
  and always enforces read-only connections.
- **MCP Server**: `mydb mcp` exposes stdio JSON-RPC tools for listing
  connections, inspecting schema/objects, read-only SQL queries, execution
  plans and paginated table samples. Writes require both `--allow-write` and
  per-call `allow_write=true`, and remain blocked on read-only connections.
- **SQL restore and server activity**: Restore SQL backups from the connection
  menu or CLI with statement progress, cancellation and stop-on-error; inspect
  active sessions and kill server sessions on supported engines after
  confirmation.
- **Users and permissions**: list database users/roles, create and drop users,
  and grant/revoke privileges with per-engine SQL previews (MySQL, MariaDB,
  TiDB, OceanBase, SingleStore, PostgreSQL, CockroachDB, YugabyteDB,
  TimescaleDB, Greenplum, Redshift, SQL Server, Oracle and ClickHouse).
- **Better object editing**: routine definitions now include full CREATE
  statements on PostgreSQL, MySQL/MariaDB/TiDB and Oracle; programmable objects
  are sent as single statements (including SQL Server CREATE OR ALTER and
  MySQL DELIMITER scripts); SQLite/SQL Server views and SQLite routines are
  replaced transactionally so a failed edit keeps the previous definition.
- **Cross-connection data transfer**: Transfer Data copies rows between saved
  SQL connections/namespaces (same or different engines), supports automatic
  target-table creation, case-insensitive column mapping, optional source
  WHERE filter, batch commits, progress, cancellation and production/read-only
  destination protection.
- **User grants viewer**: inspect explicit grants and role memberships per
  engine from Users & Permissions.
- **Table and schema diff/migration**: compare either a single source/target
  table or entire schemas (same or different connection), listing added,
  changed, and removed columns, primary keys, indexes, foreign keys, CHECK
  constraints, missing/extra tables and views. Preview migration SQL, open it
  in the SQL editor, copy it or apply it to the destination after
  confirmation. SQLite rebuild-required changes are flagged as manual instead
  of emitting unsafe SQL.
- **Bidirectional foreign-key navigation**: structure view lists tables that
  reference the current table, and right-clicking a referenced column value
  can open child tables filtered to rows referencing that value.
- **Excel XLSX export**: query results and streamed table exports can be saved
  as standard `.xlsx` workbooks with bold header row, inline strings and typed
  numeric/boolean cells; supports very large tables without loading all rows.
- **Redis administration tools**: memory analysis of matching keys with sizes
  and TTLs, slow log viewer, and confirmed batch deletion by key pattern with
  progress, cancellation-safe scanning, read-only guards and key list refresh.
- **MongoDB collection management**: create, rename and drop collections from
  the sidebar with confirmation/read-only guards, view collection statistics
  (documents, data/storage/index sizes, average document size, index count) and
  keep open collection tabs synchronized when renaming.
- **JSON import and password management**: import JSON arrays or JSON Lines
  into tables using the existing column mapping and transaction workflow, and
  change local user passwords from Users & Permissions where supported.
- **Server information dashboard**: inspect server version, current user and
  database, uptime, active connections, memory/operations metrics and
  database/tablespace/storage usage for SQL engines, MongoDB and Redis.
- **Table data sync**: after comparing table data, generate a sync plan
  containing DELETE/UPDATE/INSERT statements, copy the SQL, or apply it to the
  destination in one transaction after confirmation with read-only and
  production guards.
- **Table data comparison**: compare rows of two tables (same or different
  connection/namespace) by chosen key columns, reporting matched rows, changed
  values with before/after fields, rows missing in destination and extra rows
  in destination, with TSV report copy.
- **Query parameters**: SQL editors detect `{{name}}` placeholders outside
  strings and comments, show a parameter dialog before Run/Run Current/Explain,
  support Text (quoted and escaped), Number (validated), Raw SQL and NULL
  values, and preview the substituted SQL before execution.
- **Streaming table export**: CSV and JSON table exports now stream rows
  directly to disk without the previous 100,000-row cap or full-result memory
  buffering, with a longer background timeout.
### Verification

- Full no-cgo test suite including headless UI tests for configuration
  import/export, language switching, settings layout, connection dialog layout
  and all database browsers; `go vet`, `gofmt` and cross-builds for macOS,
  Windows and Linux.
- Live UI verification against SQLite, MySQL, PostgreSQL, Elasticsearch, Redis
  and MongoDB local instances, including read-only seed-data checks and
  temporary-resource CRUD cleanup.

## 0.5.0

### Transactions and data safety

- **Per-tab SQL sessions**: every SQL editor reserves its own physical
  connection so transactions and temporary tables never leak between tabs.
- **Managed transactions**: begin, commit, rollback, savepoints and rollback
  to savepoint from the transaction menu. Failed transactions must be rolled
  back before commit; interrupted sessions require an explicit reset.
- **Scoped write confirmation**: single UPDATE/DELETE statements with WHERE
  execute inside a transaction first, show the exact affected row count and
  commit only after confirmation. Cancelling rolls back.
- **Production and read-only connections**: PROD badges and additional write
  confirmation for production connections; read-only mode blocks SQL writes,
  table edits, imports, schema/object changes and Redis/MongoDB mutations.
- **Staged table edits**: cell updates, inserts, bulk cell updates, deletes
  and pasted TSV/Excel blocks stay local until **Preview & Apply**. The whole
  batch commits atomically, concurrent edits roll it back with conflict
  details, and modified/inserted/deleted rows are visually distinguished.
- **SQL file protection**: SHA-256 conflict detection before overwrite, staged
  atomic saves, original line-ending preservation, and Save and Close that
  keeps the tab open on failure or new edits.
- **Automatic drafts**: SQL drafts and cursor positions persist locally after
  1.2 seconds of inactivity without touching the original file; pinned and
  named empty queries survive restart.

### Workspace and editing usability

- **Quick Open** (`⌘P` / `Ctrl+P`) across open tabs, saved connections, loaded
  tables, views and columns, MongoDB collections, Redis keys and saved SQL.
- **Tab organization and recovery**: pin tabs at the front, rename untitled
  queries, Close Other SQL Tabs with draft/active-query protection, reopen with
  `⌘⇧T`, and a Recently Closed menu retaining up to 20 queries or tables with
  page, sort and filter state.
- **Asynchronous table paging**: rows render before total counts finish,
  counts run separately with stale-result protection, direct page jumping,
  first/last page controls, one-extra-row next detection and automatic return
  from empty pages.
- **SQL Library** (`⌘⇧L`): independent saved snippets with search, editing,
  copying, insertion into the current editor and rollback on persistence
  failure; opening saved SQL never executes it or silently binds a removed
  connection.
- **Visual Filter Builder**: bound comparisons, LIKE, NULL checks, AND/OR
  groups combined with raw WHERE, shared across paging, counting and export.
- **Result tools**: local result search with match counts, filtered copy and
  export, cross-tab/multi-result comparison with field details and TSV
  reports, row inspector with binary copy and Copy Row as JSON.
- **Editor controls**: connection switching without losing SQL, query
  duplication, execution limit, timeout and optional history settings, font
  size and soft wrapping.
- **Refreshed workspace UI**: database-specific icons for all eleven engines,
  custom title bar, persisted sidebar toggle, tab navigation, welcome page,
  responsive dialogs and bilingual labels.

### Schema management

- **Database Objects browser**: list and manage views, functions, procedures,
  triggers and sequences; open definitions in SQL tabs, edit with full-SQL
  validation or drop with confirmation.
- **Schema operations**: create, rename and drop databases/schemas where the
  engine supports them.
- **Structure enhancements**: foreign keys and CHECK constraints in metadata;
  alter column type, nullability, default and comment where supported; add or
  drop primary keys, foreign keys and CHECK constraints with SQL preview.
  SQLite operations requiring a table rebuild direct the user to the SQL
  editor instead of silently rebuilding.
- **Table duplication**: copy table structure and optional rows within or
  across namespaces.
- **ER Relationship Diagram** with foreign-key connectors, and right-click
  navigation from foreign-key values to filtered referenced rows.
- **Runtime application icon**: embedded icon applied to macOS Dock and
  Windows/Linux windows when running outside an app bundle.

### Verification

- Headless UI, SQLite and persistence tests for transactions, staged edits,
  conflicts, read-only guards, object management, table copy, ER layout, drafts,
  file conflicts, Quick Open and workspace workflows.
- Full end-to-end verification against all ten server engines plus SQLite,
  no-cgo builds for macOS/Windows/Linux and refreshed bilingual docs and
  screenshots.

## 0.4.0

### Core editor and data grid

- **Schema-aware SQL completion**: as you type (or with Ctrl+Space) the editor
  suggests columns of tables referenced in the statement, columns after
  `table.` / `alias.` (including aliases without `AS` and quoted identifiers),
  tables and views from the connected database, common SQL functions (with a
  snippet that places the caret inside the parentheses) and keywords for the
  dialect. The completion popup filters as you type.
- **Query result sorting**: click any column header in a query result grid to
  sort the rows in memory (numeric values numerically, text
  case-insensitively, NULLs last ascending and first descending). Clicking
  again reverses the order; running the query or switching result sets resets
  the sort.
- **Table management**: **Rename Table…**, **Truncate Table…** and **Drop
  Table… / Drop View…** in the sidebar context menu, plus **Add Column**,
  **Rename Column…**, **Drop Column…**, **New Index…** and drop index in the
  structure view with confirmation dialogs. Supported on SQLite, MySQL,
  MariaDB, TiDB, PostgreSQL, CockroachDB, SQL Server, Oracle and ClickHouse
  with engine-specific DDL (`sp_rename`, `RENAME TABLE`, identity/quoting
  rules, auto-generated index names). Open tabs and the schema refresh after
  every change and destructive actions ask first.

## 0.3.0

### New database engines

- **SQL Server** (pure-Go `go-mssqldb`): schemas, tables, views, columns with
  formatted types, identity and computed columns, primary keys, unique and
  filtered indexes, `OFFSET … FETCH` paging, row edits, `SHOWPLAN_XML`
  execution plans, table designer and SQL dumps.
- **Oracle** (pure-Go `go-ora`): owner schemas, tables, views, columns with
  length/precision, identity and virtual columns, primary keys, indexes,
  `OFFSET … FETCH` paging, row edits, `EXPLAIN PLAN` / `DBMS_XPLAN` execution
  plans, table designer and SQL dumps.
- **CockroachDB** (PostgreSQL wire protocol): schemas, tables, views,
  identity/serial columns, primary keys, secondary indexes, paging, row
  edits, `EXPLAIN`, table designer and SQL dumps.
- **TiDB** (MySQL wire protocol): full schema browser, editing, execution
  plans, table designer and SQL dumps through the MySQL driver.

All four engines support SSH tunnels, TLS/SSL modes, the SQL editor and
connection dialog alongside the existing engines.

### Release and tests

- New live integration tests for SQL Server, Oracle, CockroachDB and TiDB
  (database and browser UI), plus the scheduled/manual live workflow now
  starts containers for all ten server engines.
- Connection dialog defaults and validation for the new engines; namespaces
  auto-expand when only one contains tables (for example TiDB with its
  system databases).
- Version 0.3.0.

## 0.2.0

### New database engine

- **ClickHouse** support over the native protocol: connection dialog, schema
  browser (databases, tables, views, primary-key columns), DDL, paging,
  filtering, execution plans and SQL dumps. Table data is read-only in the UI.

### New features

- **SQL formatting**: `Format` in the query toolbar, `⌥⇧F`, or the command
  palette reformats the selected SQL or the whole editor as one undoable
  edit, leaving strings, quoted identifiers, comments and dollar-quoted
  bodies untouched.
- **Table designer**: **New Table…** in the sidebar's namespace menu or the
  command palette creates tables with columns, types, primary keys,
  auto-increment, NOT NULL and defaults for SQLite, MySQL, MariaDB,
  PostgreSQL and ClickHouse.
- **SQL dump / Export Database**: stream schema and data to a `.sql` file with
  engine-specific literals, skipping generated columns, for SQLite, MySQL,
  MariaDB, PostgreSQL and ClickHouse. Dumps now also include standalone
  indexes and triggers (SQLite), indexes, triggers, functions and sequences
  (PostgreSQL) and triggers (MySQL/MariaDB), show per-table progress and can
  be canceled while running.
- **Run Statement at Cursor** (`⌘⇧⏎`): run just the statement under the caret
  with a dialect-aware lexer that ignores semicolons in strings, comments and
  dollar-quoted bodies.
- **Copy as INSERT**: right-click any SQL result or table row to copy it as an
  `INSERT INTO … VALUES (…);` statement.
- **Partial multi-statement results**: when a later statement fails, earlier
  result sets stay available next to an Error tab instead of being discarded.
- **Redis key rename**: rename a key from the key tab or sidebar; the value and
  TTL move with it, and an existing destination key is never overwritten.
- **Redis stream editing**: add entries (`field=value` lines) and delete
  selected entries from the stream key tab.
- **MongoDB aggregation and indexes**: a third **Aggregate** sub-view runs
  JSON pipelines (up to 500 documents), and the indexes view can create
  unique or compound indexes and drop existing ones after confirmation.
- **SSH hardening**: host keys are verified against `~/.ssh/known_hosts` and
  an app-level pinned `known_hosts` file using trust on first use; a changed
  key is always rejected. Connections can also authenticate with keys from
  `ssh-agent` (`SSH_AUTH_SOCK`).
- **In-app software updates**: MyDB checks for a newer release at launch
  (throttled to once a day) and shows a status-bar pill when one is available.
  MyDB → Check for Updates… renders the Markdown release notes, can skip a
  version, links to the release page, installs signed updates in place and
  then offers to restart. Builds without the signed updater fall back to a
  read-only GitHub releases check. Automatic checks and prereleases can be
  configured in Settings.

### Documentation and release

- Bilingual README (English / 简体中文) and headless-rendered screenshots for
  every new view.
- GitHub Actions release workflow (`.github/workflows/release.yml`) builds
  macOS, Windows and Linux packages on `v*` tags, publishes signed update
  manifests and installers, and supports prerelease tags.
- CI workflow (`ci.yml`) checks formatting, version consistency, vet, unit
  tests and Linux/Windows cross-builds; a scheduled live workflow (`live.yml`)
  runs the integration suites against PostgreSQL, MySQL, MariaDB, MongoDB,
  Redis and ClickHouse containers. `scripts/build-local.sh` points local
  builds at the checkout's GitHub repository.

## 0.1.0

- Initial release: SQLite, MySQL, MariaDB, PostgreSQL, MongoDB and Redis;
  SSH tunnels; SQL editor, files, history, result grid, table editing, CSV /
  Excel import, CSV / JSON export, execution plans, settings, session restore,
  Redis command console and English / Simplified Chinese interface.
