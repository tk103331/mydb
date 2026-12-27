# Changelog

All notable changes to MyDB are documented in this file. The section of the
current version is included in the release notes of updates built with
`go tool mygo build`.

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
