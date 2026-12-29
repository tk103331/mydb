# MyDB

[中文](README.zh-CN.md) · [MIT License](LICENSE)

A lightweight cross-platform database client built with [MyGo](https://github.com/egoist/mygo)'s native UI, inspired by the product shape and interaction design of [DBX](https://github.com/t8y2/dbx). It is a single pure-Go binary with no cgo and no WebView: the interface is drawn by MyGo directly on the GPU.

Supports **SQLite, MySQL, MariaDB, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, SQL Server, Oracle, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse, Redshift, YugabyteDB, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, SAP HANA, Databricks, Exasol, MonetDB, libSQL, Amazon Athena, Elasticsearch, MongoDB, FerretDB, DocumentDB, Valkey and Redis**, with optional **SSH tunnels** for every network engine.

![Query and results](docs/screenshots/query-results.png)

## Features

- **Quick Open** — Press `⌘P` or click the magnifying glass beside **Connections**. Search tabs, saved connections and SQL Library names, plus loaded SQL tables, views and columns, MongoDB collections and Redis keys. Try `main.orders` or a column name such as `quantity`. Typing searches a local snapshot. Refresh the sidebar and reopen the picker to include newly loaded objects. Choosing a connection opens it. Choosing saved SQL opens an editor without running it.
- **Organize tabs** — Right-click a tab to pin it at the front or rename an untitled query. **Close Other SQL Tabs** keeps pinned tabs, modified queries, queries running or saving, and MongoDB and Redis tabs. Deleting a connection leaves its SQL editors open and unbound.
- **Recover closed work** — Press `⌘⇧T` to reopen the last query or table, or choose an entry under **Recently Closed** in the title-bar tab list. Tables reopen with their page, sort and applied filters. The list holds up to 20 entries in memory and can be cleared. It expires on quit. Reopening an editor never runs its SQL.
- **Browse large tables** — Data appears as soon as the page arrives. MyDB reads one extra row to enable **Next** and counts matches in the background when needed. Enter a page number and press Return to jump. The last-page button becomes available once the total is known. Paging and sorting reuse the count. Refresh to see changes from other clients. If a page has disappeared, MyDB returns to the first page.
- **Workspace** — The custom title bar combines tabs, a sidebar toggle, new tab, history, commands and settings with native window controls. Drag the blank area to move the window. Use the tab list to switch between open tabs. The status bar identifies the active tab's connection. The **+** button uses the selected sidebar connection, or the active tab's connection when the sidebar is hidden.
- **Thirty-seven database engines** — SQLite, MySQL, MariaDB, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, SQL Server, Oracle, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse, Redshift, YugabyteDB, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, SAP HANA, Databricks, Exasol, MonetDB, libSQL, Amazon Athena, Elasticsearch, MongoDB, FerretDB, DocumentDB, Valkey and Redis.
  - **SQL Server** uses the pure-Go `go-mssqldb` driver: schemas, tables, views, columns with formatted types, identity and computed columns, primary keys, unique and filtered indexes, `OFFSET … FETCH` paging, row edits, `SHOWPLAN_XML` execution plans, the table designer and SQL dumps; TLS modes map to `encrypt`/`TrustServerCertificate`.
  - **Oracle** uses the pure-Go `go-ora` driver: owner schemas, tables, views, columns with length/precision, identity and virtual columns, primary keys, indexes, `OFFSET … FETCH` paging, row edits, `EXPLAIN PLAN` + `DBMS_XPLAN` plans, the table designer and SQL dumps; SSL modes map to `SSL`/`SSL VERIFY`.
  - **CockroachDB** connects over the PostgreSQL wire protocol with its own `information_schema`/`pg_indexes` inspection, identity/serial detection, secondary indexes, paging, edits, `EXPLAIN`, table designer and SQL dumps.
  - **TiDB** connects over the MySQL wire protocol and reuses the MySQL schema browser, editing, execution plans, table designer and SQL dumps.
  - **Redshift** connects over the PostgreSQL wire protocol (port 5439, default database `dev`) with a dedicated `information_schema` inspector, paging, edits, dumps, users, activity (`CANCEL`), diff/migration and a Redshift-specific table designer without unsupported secondary-index or type suggestions.
  - **YugabyteDB** connects over the PostgreSQL protocol (port 5433, default database `yugabyte`) and reuses PostgreSQL inspection, editing, execution plans, DDL helpers, dumps and users.
  - **OceanBase** (port 2881) and **SingleStore** (port 3306) connect over the MySQL protocol and reuse the MySQL schema browser, editing, execution plans, table designer and SQL dumps.
  - **TimescaleDB** connects over PostgreSQL (port 5432, default database `postgres`) and reuses PostgreSQL inspection, editing, plans, DDL, dumps, users and activity.
  - **Greenplum** connects over PostgreSQL (port 5432, default database `postgres`) with the `information_schema` inspector plus PostgreSQL-compatible browsing, paging, edits, dumps, users and table designer.
  - **CrateDB** (port 5432, database `doc`), **Materialize** (port 6875, database `materialize`) and **RisingWave** (port 4566, database `dev`) connect over PostgreSQL with the standard `information_schema` inspector, paging, edits, dumps, dashboards and execution plans.
  - **StarRocks** and **Doris** (port 9030) connect over the MySQL protocol and reuse MySQL schema browsing, paging, edits, execution plans and dumps; table-management DDL is left to the SQL editor.
  - **Snowflake** uses the pure-Go `gosnowflake` driver (port 443) with warehouse/role/schema options in Params, an `information_schema` browser, paging, edits, dumps and SQL execution plans.
  - **Firebird** uses the pure-Go `firebirdsql` driver (port 3050; Database is an alias or server-side path) with an `RDB$` catalog inspector for tables, views, columns, primary keys and DDL, plus paging and dumps.
  - **Trino** uses the pure-Go `trino-go-client` driver (port 8080; Database is `catalog` or `catalog/schema`, with HTTP/HTTPS and Basic auth mapped from SSL mode) with an `information_schema` browser, paging, dumps and plans.
  - **Presto** uses the pure-Go `prestodb/presto-go-client` driver (port 8080; Database is `catalog` or `catalog/schema`, HTTP/HTTPS mapped from SSL mode) with an `information_schema` browser, paging and dumps. The driver supports read-only queries (`SHOW`, `SELECT`, `DESCRIBE`); use another client for writes and DDL.
  - **Vertica** uses the pure-Go `vertica-sql-go` driver (port 5433) with a `v_catalog` inspector (falling back to `information_schema`), TLS mode mapping, paging and dumps.
  - **SAP HANA** uses the community pure-Go `go-hdb` driver (port 30015) with `SYS` catalog inspection, optional tenant database/default schema via Params, paging and dumps.
  - **Databricks SQL** uses the pure-Go `databricks-sql-go` Thrift backend (port 443) with token auth, HTTP warehouse path/catalog/schema options, an `information_schema` browser, paging, dumps and plans.
  - **Exasol** uses the pure-Go `exasol-driver-go` driver (port 8563, TLS by default; Database is an optional initial schema, and Params accepts driver options such as fetchsize and compression) with an `EXA_ALL_*` catalog browser, paging, dumps and plans.
  - **MonetDB** uses the pure-Go `MonetDB-Go/v2` driver (port 50000; Database is the MonetDB database name) with a `sys` catalog inspector, paging, dumps and plans.
  - **libSQL / Turso** uses the pure-Go `libsql-client-go` driver over HTTP/WebSocket (port 443; Password maps to the `jwt` token, or pass `authToken` in Params) with SQLite-compatible metadata, paging, dumps and plans.
  - **Amazon Athena** uses the pure-Go `athenadriver` driver (port 443; Host is the AWS region, Database is the Athena database, and Params requires `outputBucket=s3://bucket/prefix`). User/Password map to the AWS access key ID and secret access key, or credentials can come from the environment; it provides an `information_schema` browser, paging, dumps and plans.
  - **Elasticsearch / OpenSearch** connects over its HTTP REST API (port 9200; optional Basic auth or `apiKey` in Params; HTTP/HTTPS derived from SSL mode) with an index browser (health, document count, size), Query DSL search with pagination, an index mapping viewer, document add/edit/delete, and confirmed index create/delete; system indices starting with `.` are hidden.
  - **Valkey** (port 6379) reuses the Redis key browser, console and administration tools.
  - **FerretDB** and **Amazon DocumentDB** (port 27017) reuse the MongoDB document browser and collection management; DocumentDB defaults to required TLS.
  - MariaDB shares the MySQL protocol and metadata queries; MongoDB has a dedicated document browser (below); ClickHouse connects over its native protocol and has a dedicated schema browser that lists databases, tables, views and primary-key columns. Create, edit, duplicate and delete connections; test a connection and see the server version before saving. SQLite can open an existing file or create a new one from a path.
- **SSH tunnels** — Enable a tunnel for any network engine (MySQL, MariaDB, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, SQL Server, Oracle, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse, Redshift, YugabyteDB, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, SAP HANA, Databricks, Exasol, MonetDB, libSQL, Amazon Athena, Elasticsearch, MongoDB, FerretDB, DocumentDB, Valkey or Redis) in the connection dialog: enter the jump host, port and user with a password, pick a private key file (including encrypted OpenSSH keys with a passphrase), or use keys loaded in `ssh-agent` (`SSH_AUTH_SOCK`). Host keys are verified against `~/.ssh/known_hosts` and a per-app known-hosts file: a new host's key is pinned on first use and a changed key is rejected as a possible man-in-the-middle attack. Database traffic is forwarded through SSH to a local 127.0.0.1 listener and the tunnel closes with the session; **Test Connection** also runs through the tunnel. SSH passwords and key passphrases are kept in the system credential store beside the database password.
- **Secure credentials** — Connections, query history and layout live in `mydb.json`; passwords never do. They are kept in the system credential store through `mygo.Secrets` (macOS Keychain, Windows Credential Manager, Linux Secret Service), falling back to a `0600` `secrets.json` where no keychain is available.
- **Schema browser** — Namespaces (databases/schemas), tables, views, columns, primary keys and indexes load in the background. Filter by name, refresh, and use the context menu to open data, query in a new tab or copy a name.
- **SQL editor** — MyGo's code editor (`ui/editor`) with SQL highlighting, line numbers, multiple carets, undo/redo, find & replace and soft wrap. `⌘⏎` runs several statements at once (or only the selection when text is selected); SQL scripts are recognized as statement blocks (including MySQL `DELIMITER` and routine/trigger `BEGIN … END` bodies); hovering a block in a multi-block script floats an action bar above it with **Run**, **Explain**, **Format** and **Copy**, and selecting text floats the same bar above the selection with **Run Selection**, **Explain**, **Format** and **Copy**; clicking a line number runs its block, and the toolbar **Run Block** button or `⌘⇧⏎` runs the block under the caret. The dialect-aware lexer keeps semicolons inside strings, comments, quoted identifiers, dollar-quoted bodies and routine blocks from splitting a statement. Destructive statements still ask for confirmation when run this way. The editor offers schema-aware completion as you type (or with Ctrl+Space): columns of tables referenced in the statement, columns after `table.` or `alias.` (including aliases without `AS` and quoted names), tables and views from the connected database, common SQL functions (inserted as snippets with the caret inside the parentheses) and keywords, filtered as you keep typing. `Format` in the query toolbar, `⌥⇧F` or the command palette pretty-prints the selection or the whole editor (keywords uppercased, top-level clauses on their own lines, JOIN/ON and AND/OR indented, CREATE TABLE columns one per line) as a single undoable edit, leaving strings, quoted identifiers, comments and dollar-quoted bodies verbatim.
- **SQL file workflow** — `⌘O` opens a `.sql` file in a new tab, `⌘S` saves and `⌘⇧S` saves as; unsaved tabs show `•` and ask before closing. Drop `.sql` files on the window to open them, or drop `.sqlite`/`.db` files to prefill the new-connection dialog. Tab context menus save, copy all SQL or close.
- **Query results** — A virtualized grid for large result sets, right-aligned numeric columns, italic `NULL`s, switchable result sets for multi-statement scripts, raw database errors with the failing SQL, and a Cancel button for running queries. Click a column header to sort the result rows in memory by that column (numbers numerically, text case-insensitively, `NULL`s last ascending and first descending); click again to reverse, and running the query or switching result sets resets the order. When a later statement of a multi-statement script fails, the result sets that already ran stay available as tabs next to an **Error** tab (selected first), so partial results are never thrown away.
- **Safety guard** — `DROP`, `TRUNCATE` and `UPDATE`/`DELETE` without a `WHERE` clause ask for confirmation before running.
- **Filter results** — Search the loaded rows across all columns without running another query. **Copy** copies the selection or, when nothing is selected, all matching rows with column names as TSV. CSV and JSON exports use the matching rows in the displayed order. Running the query again or switching result sets clears the filter and sort order.
- **Query history** — Search the last 200 entries by SQL, connection name or error and filter by success or failure. Click an entry to open its SQL in a new tab without executing it. The context menu lets you copy or delete an entry. Clear all filters to enable **Clear History**. To show up to five SQL previews on the welcome screen, enable **Settings → Behavior → Recent queries on the welcome screen**. This is off by default.
- **SQL Library** — Bookmark selected SQL, a whole editor or an entry in query history. Use `⌘⇧L` or the title-bar bookmark to search by name, SQL or connection. Edit, copy, delete, open in a fresh tab or insert at the cursor in the current editor. Insert replaces selected text. Neither action executes SQL. Opening a snippet or history entry whose connection was removed leaves the tab unbound.
- **Query connections** — Select the connection in the SQL toolbar to change databases between runs. The editor keeps its contents, selection and file path, refreshes completion and clears old results. Right-click a query tab to duplicate its SQL in an independent untitled tab.
- **Filter Builder** — Open the funnel on a table or right-click a cell and choose **Filter by this value**. Combine comparisons, `LIKE`, `NOT LIKE`, `IS NULL` and `IS NOT NULL` with **Match all** or **Match any**. Values are bound as parameters. The group is joined with the applied raw `WHERE` using `AND`. Paging, counts and exports use the same filters. The clear button resets both filters.
- **Compare Results** — Compare the current result with another SQL tab or a second result set from the same script. Choose a unique non-null column (initially the first column) or match by row position. The two sides need the same distinct column names in any order. Filter by added, removed or changed rows, inspect each difference and copy the visible differences as TSV.
- **Inspect Row** — Right-click a cell to see the row vertically, search names or values, move through loaded rows and copy a value or row. Copying binary cells here gives the complete hex value. **Copy Row as JSON** keeps numeric and null values and encodes binary data as base64.
- **Copy and export** — Select cells and press `⌘C` to copy the block as TSV. Right-click to copy a cell or a whole row, or choose **Copy as INSERT** for an engine-specific statement. Result sets export to CSV, JSON or Excel `.xlsx`, preserving column order and numeric/boolean/time types. A table's **More** menu streams every matching row in the current sort order to CSV, JSON or Excel `.xlsx` (no 100,000-row cap) with primary-key tie-breaks where available.
- **SQL dump / export database** — **Export Database (SQL)…** (connection context menu or command palette) writes a schema-and-data `.sql` dump of a database/schema: `CREATE TABLE`/`CREATE VIEW` statements followed by batched `INSERT`s, streamed to disk so large tables do not fill memory. Choose a namespace and whether to include schema, data or both. Values are rendered with engine-specific literal syntax (MySQL backslash escapes, PostgreSQL standard-conforming quoting with `\x` bytea, ClickHouse escapes, SQLite hex blobs) and generated/computed columns are skipped so the dump restores cleanly. Schema dumps also include standalone indexes and triggers (SQLite), indexes, triggers, functions and sequences (PostgreSQL) and triggers (MySQL/MariaDB); the dialog shows which table is being written and how many rows have been exported, and Cancel stops the export. Works for SQLite, libSQL, MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, YugabyteDB, CrateDB, Materialize, RisingWave, Redshift, Snowflake, Firebird, Trino, Presto, Vertica, SAP HANA, Databricks, Exasol, MonetDB, Amazon Athena, SQL Server, Oracle and ClickHouse.
- **CSV / JSON / Excel import** — The table **More → Import CSV / Excel** menu (or the command palette) imports CSV, TSV, JSON/JSON Lines or an Excel workbook (`.xlsx` / `.xlsm`, first worksheet) into the active table: nested JSON values are stored as JSON text and missing/null fields become `NULL` by default; CSV delimiters (comma, tab, semicolon) are detected automatically; Excel shared strings, inline/rich strings, numbers and booleans are read and the sheet name is shown; you can choose whether the first row is a header and whether empty values become `NULL`, remap every source column to any table column (so mismatched headers, headerless files and Excel exports work too) and ignore extra columns. Import runs in one transaction: any failing row rolls the whole batch back and the error names the row.
- **Table data and editing** — Paged reads (50–1000 rows per page) with a raw `WHERE` filter and header-click sorting. Tables with a primary key support inline cell editing, adding rows, and deleting selected rows in a transaction keyed by the primary key. Tables without a primary key and views are read-only.
- **Table management** — The sidebar's table context menu offers **Rename Table…**, **Truncate Table…** and **Drop Table… / Drop View…**; the Structure view has **Add Column**, per-column **Rename Column… / Drop Column…** context actions, and **New Index…** (single, compound or unique, with an optional name that defaults to `idx_<table>_<columns>`) plus a delete button on each non-primary index. Destructive actions ask for confirmation, and every change reloads the schema, DDL and open table tabs. Engine-specific SQL is generated for SQLite, MySQL, MariaDB, TiDB, OceanBase, SingleStore, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, YugabyteDB, Redshift, SQL Server (`sp_rename`), Oracle and ClickHouse (`RENAME TABLE`); StarRocks, Doris, CrateDB, Materialize and RisingWave intentionally leave table DDL to the SQL editor.
- **Table designer** — **New Table…** in a namespace's context menu or the command palette builds a `CREATE TABLE` statement from a column list: name, engine-specific type suggestions, primary key, auto-increment, NOT NULL and default expressions. Composite primary keys become a table-level constraint, SQLite gets `INTEGER PRIMARY KEY AUTOINCREMENT`, PostgreSQL, CockroachDB, YugabyteDB, TimescaleDB and Greenplum get identity columns, Redshift and SQL Server use `IDENTITY(1,1)`, MySQL/MariaDB/TiDB/OceanBase/SingleStore use InnoDB, Oracle gets identity columns and ClickHouse uses `ENGINE = MergeTree ORDER BY (primary keys)`. Validation and server errors stay in the dialog; on success the schema reloads.
- **Structure view** — Column types, nullability, defaults, primary key and auto-increment badges; index names, uniqueness and definitions; CREATE TABLE/VIEW DDL (SQLite from `sqlite_master`, MySQL-family via `SHOW CREATE TABLE`, PostgreSQL/YugabyteDB generated from metadata or via `pg_get_viewdef`, Redshift and other `information_schema` engines from `information_schema`) with one-click copy.
- **Redis administration** — From a Redis connection menu, run **Memory Analysis…** to scan up to 200 keys matching a pattern with estimated memory usage, type and TTL (largest first); view the Redis **Slow Log** (up to 50 entries with duration and command); or **Delete Keys by Pattern…** with an explicit pattern, progress and destructive confirmation. Read-only connections block batch deletion.
- **MongoDB collection management** — From the MongoDB collection browser, create collections, rename them, drop them with confirmation, or view collection statistics (documents, data/storage/index size, average document size and index count). Renaming updates open collection tabs; read-only connections block create/rename/drop.
- **Elasticsearch browser** — Connect to Elasticsearch or OpenSearch clusters over HTTP/HTTPS with optional Basic authentication or API key. The sidebar lists non-system indices with health, document count and size; clicking an index opens a paged document grid with Query DSL JSON filtering, add/edit/delete document modals, and a read-only mapping viewer. Create indices with optional settings/mappings JSON and delete indices after confirmation; read-only connections block all mutations.
- **Redis browser** — Scans keys by glob pattern (such as `user:*`) and lists them with type badges and TTLs, with "Load More" paging. Clicking a key opens a dedicated tab:
  - `string`: view and edit the text (the TTL is kept); binary values are shown read-only;
  - `hash`: a field/value grid with add field, edit value and delete selected fields;
  - `list`: indexed view with push, edit by index and exact deletion of an index (duplicate values elsewhere are untouched);
  - `set`: member list with add and delete;
  - `zset`: members ordered by score, with add/update score and delete;
  - `stream`: entry IDs and fields, with **Add Entry** (one `field=value` per line) and delete selected entries after confirmation;
  - any key can be renamed (the value and its TTL move to the new name; an existing destination key is never overwritten and the dialog says so), get a new TTL in seconds or be made persistent, copy its name, or be deleted. Rename from the pencil button in the key tab or from the sidebar context menu; open key tabs and the sidebar list update in place. Key lists and collection grids support copy, search and context menus.
- **MongoDB document browser** — Pick a database in the sidebar (the default database or every visible one) and filter collections/views by name; click a collection to open a document tab:
  - documents are shown in a grid built from the union of their top-level fields (`_id` first, right-aligned numbers, italic missing/`NULL` values, nested objects and arrays as Extended JSON, ObjectIds as hex, dates as ISO time) with cell selection and `⌘C` copy;
  - filter with relaxed Extended JSON (such as `{"age": {"$gt": 30}}`, supporting `$oid`, `$date` and other operators), ordered by `_id` and paged (20/50/100/200 documents per page);
  - double-click any cell, or use **Edit / Add Document**, to add or replace a whole document in a JSON editor (leave `_id` out when adding to get an ObjectId); errors stay in the dialog;
  - delete selected documents in a batch after confirmation; the **Indexes** sub-view lists index names, uniqueness and key definitions, creates unique or compound indexes (**New Index…** with keys such as `{"active": 1, "age": -1}`) and drops existing indexes after confirmation (`_id_` stays); `⌘R` refreshes documents, indexes or reruns the pipeline;
  - the **Aggregate** sub-view runs an aggregation pipeline written as a relaxed Extended JSON array (for example `[{"$match": {"active": true}}, {"$group": {"_id": "$name", "n": {"$sum": 1}}}]`), shows the results in the same document grid and caps output at 500 documents.
- **SQL execution plans** — The **Explain** button in the query toolbar shows the plan of the first statement in the selection (or editor) without running it (SQLite `EXPLAIN QUERY PLAN`; PostgreSQL, CockroachDB, TimescaleDB, Greenplum, YugabyteDB, Redshift, CrateDB, Materialize, RisingWave, MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris and ClickHouse `EXPLAIN`; SQL Server `SHOWPLAN_XML`; Oracle `EXPLAIN PLAN` with `DBMS_XPLAN.DISPLAY`). It never triggers the destructive-statement confirmation, marks the result with an "Execution plan" badge, and a normal Run clears it.
- **Sort table data by clicking headers** — Click any column header in a table's Data grid to sort by that column (click again to reverse; the header shows an arrow). Sorting runs as a database `ORDER BY`, with the primary key as a tie-breaker so paging stays stable, and survives filtering.
- **Redis command console** — Open it from the sidebar terminal button, the connection context menu or `⌘T` on a Redis connection: one command per line (quoted arguments, backslash escapes and `#` comments are supported), run with `⌘⏎`, with redis-cli-style replies (numbered arrays/hashes, integers, errors in red). `FLUSHALL`, `FLUSHDB`, `SHUTDOWN` and `SWAPDB` ask for confirmation first; output can be cleared and input copied.
- **Session restore** — Closing the app remembers the open tabs: query tabs with SQL (unsaved SQL comes back still marked unsaved), SQL file tabs (compared with the file on disk, so unsaved changes keep prompting), table data/structure tabs, Redis key tabs and Redis console input, along with the active tab and new-tab numbering. On the next launch the remembered connection and the active tab's connection reconnect automatically; tabs on other connections load once their connection opens and show Retry instead of spinning while disconnected.
- **Settings panel** — Open with `⌘,`, the gear on the right of the title bar, MyDB → Settings… or the command palette. Choose the theme, language, default page size (50–1000 rows), SQL confirmation behavior and update preferences. You can also import or export configuration, copy the data directory path and check for updates manually. Changes apply immediately and are saved. Dangerous Redis commands always ask for confirmation.
- **Configuration import and export** — **Import Configuration…** and **Export Configuration…** are available in Settings, the File menu and the command palette (also `mydb config export [--out FILE] [--include-secrets]` and `mydb config import FILE` in the CLI). The portable JSON file contains saved connections and preferences (theme, language, editor and behavior settings) but omits passwords and SSH secrets unless explicitly requested. Import accepts MyDB exports, a full `mydb.json`, a plain connection array or a single connection, validates every connection before changing anything, asks for confirmation, preserves locally saved passwords when the file omits them, updates connections with matching IDs, and applies preferences such as theme and language immediately.
- **Software updates** — Released builds check the GitHub release feed for a newer version in the background at launch (at most once a day) and show an **Update X.Y.Z** pill in the status bar when one is available; automatic checks can be turned off in Settings. **MyDB → Check for Updates…** (also in Settings and the command palette) renders the Markdown release notes, links to the release page, can **Skip This Version** (automatic checks stay quiet until a newer one appears) and, in builds that can write to their install location, installs the signed update in place with download progress before offering **Restart Now**. Updates are Ed25519-signed and verified against the public key in `mygo.json`; development and package-manager builds fall back to a read-only GitHub releases check so they still show the latest version and notes, and can be toggled to include prereleases in Settings.
- **Release workflow (GitHub Actions)** — Pushing a `v*` tag that matches `version` in `mygo.json` creates a draft GitHub release, builds macOS, Windows and Linux packages on separate runners, uploads signed update archives, deltas and manifests when `MYGO_UPDATER_PRIVATE_KEY` is configured (or the plain installers when it is not), and publishes the release. Prerelease tags such as `v0.3.0-beta.1` are published as prereleases; release notes come from `CHANGELOG.md`.
- **Interface** — Follows the system light/dark appearance; resizable sidebar and result split with persisted sizes; remembered window bounds; English and Simplified Chinese (MyDB menu → Language, Settings → Language, or the status-bar **English / 简体中文** toggle; **Follow System** is available in Settings and the menu).
- **Command palette** — Click the magnifying glass in the title bar or press `⌘K` outside text fields. Search for an open tab by name or connection, toggle the sidebar, or find commands to run and format SQL, manage connections and tables, import or export data and configuration and check for updates.

- **SQL editor and execution settings** — Change font size (10–32), wrap long lines and set a row cap per result (1–100,000, default 10,000). The timeout applies to the whole script or execution plan in seconds (0 disables it). Earlier successful results remain available after a timeout. Turning off history recording stops new entries. Existing history, saved snippets and session tabs remain on disk.


### Transactions and safe editing

- Each SQL tab reserves its own database connection. Transactions and temporary tables do not leak into other tabs.
- The transaction menu supports Begin, Commit, Rollback, Savepoint and rollback to savepoint. A failed statement blocks commit until rollback.
- Single UPDATE/DELETE statements with a WHERE clause run in a transaction first and show the actual affected row count before commit. Cancelling rolls back.
- Connections can be marked **Production** (with a PROD badge and write confirmation) or **Read-only** (SQL writes, table edits, imports, database objects and Redis/MongoDB writes are blocked).
- Table edits are staged: update, insert, bulk-set selected cells, delete and paste TSV/Excel blocks remain local until **Preview & Apply**. Changes commit in one transaction; concurrent modifications cause the entire batch to roll back and remain available for review or discard. Rows show changed, inserted and deleted styles.
- DDL operations show the generated SQL preview.

### Drafts and external file changes

After about 1.2 seconds without edits, MyDB saves the SQL draft and cursor in the local session. Pinned and named empty queries also survive restarts. The original SQL file changes only when you save. **Save and Close** leaves the tab open if the write fails, you cancel, or you make further edits during the save.

Saving preserves line endings and checks the destination before replacing it. If another application changed the file, choose **Save As** to keep both copies, **Cancel** to keep editing, or **Overwrite** to replace the disk copy. On restart, a clean tab reads the current file and an unsaved draft keeps your edits.


### Schema management

- **Objects** (from a connection or schema context menu, or the command palette) opens views, functions, procedures, triggers and sequences for the selected schema. Open an existing definition in a SQL tab, edit it, or drop it with confirmation.
- Database/schema creation, rename and drop are available where the engine supports them (SQLite and Oracle schema ownership limitations are explained in the dialog).
- The Structure view shows columns, primary keys, unique indexes, foreign keys and CHECK constraints. Alter column type/default/not-null/comment where supported, manage primary keys, foreign keys and checks with SQL preview, and rename/drop columns or indexes as before. SQLite requires a table rebuild for type/constraint changes, so those actions direct you to the SQL editor instead of silently rebuilding.
- **Duplicate Table** copies a table structure and optionally its rows to the same or another namespace when supported by the engine. Generic copies do not duplicate foreign keys, triggers or CHECK constraints.
- **ER Diagram** lays out tables in a schema with relationship connectors from foreign keys.
- Right-click a foreign-key value in table data to **Open referenced row**, which opens the referenced table filtered to that value. For referenced (parent) values, **Open referencing rows in …** finds child tables whose foreign keys reference that table and opens them filtered. The structure view lists incoming references under **Referenced by**.

### Screenshots

Click a database icon on the welcome screen to start a connection with that engine's defaults. When tabs belong to different connections, each tab shows its engine icon. Hover over a tab to check its connection name.

| Database shortcuts | Dark theme in Simplified Chinese |
| --- | --- |
| ![Welcome screen with all 37 database types](docs/screenshots/welcome.png) | ![Database icons in dark mode](docs/screenshots/welcome-dark.png) |

| Quick Open | Jump to a table page |
| --- | --- |
| ![Search across loaded objects and tabs](docs/screenshots/quick-open.png) | ![Page 12 in a compact window](docs/screenshots/page-navigation.png) |

| Multiple connections | Filtering a result set in a narrow window |
| --- | --- |
| ![Tabs with engine icons](docs/screenshots/multi-connection.png) | ![Filtered query results](docs/screenshots/filtered-results.png) |

| ER Relationship Diagram |
| --- |
| ![ER relationship diagram](docs/screenshots/er-diagram.png) |

| SQL Library | Filter Builder |
| --- | --- |
| ![Saved SQL](docs/screenshots/sql-library.png) | ![Combined table conditions](docs/screenshots/filter-builder.png) |

| Compare Results | Inspect Row |
| --- | --- |
| ![Differences by key](docs/screenshots/compare-results.png) | ![Row details](docs/screenshots/row-inspector.png) |

| Table data and paging | Table structure |
| --- | --- |
| ![Table data](docs/screenshots/table-data.png) | ![Table structure](docs/screenshots/table-structure.png) |

| Cell editor | Add row |
| --- | --- |
| ![Cell editor](docs/screenshots/cell-edit.png) | ![Add row](docs/screenshots/add-row.png) |

| Connections | Query history |
| --- | --- |
| ![Connection dialog](docs/screenshots/connection-dialog.png) | ![Query history](docs/screenshots/history.png) |

| SQL file | CSV import and column mapping |
| --- | --- |
| ![SQL file](docs/screenshots/sql-file.png) | ![CSV import](docs/screenshots/import-csv.png) |

| Redis string and TTL | Redis hash |
| --- | --- |
| ![Redis string](docs/screenshots/redis-string.png) | ![Redis hash](docs/screenshots/redis-hash.png) |

| Redis sorted set | Redis TTL editor |
| --- | --- |
| ![Redis sorted set](docs/screenshots/redis-zset.png) | ![Redis TTL](docs/screenshots/redis-ttl.png) |

| SSH tunnel connection | Redis command console |
| --- | --- |
| ![SSH tunnel](docs/screenshots/ssh-connection.png) | ![Redis console](docs/screenshots/redis-console.png) |

| Session restore | SSH tunnel test passed |
| --- | --- |
| ![Session restore](docs/screenshots/session-restored.png) | ![SSH test](docs/screenshots/ssh-test.png) |

| Settings | Settings in dark theme |
| --- | --- |
| ![Settings](docs/screenshots/settings.png) | ![Dark settings](docs/screenshots/settings-dark.png) |

| Excel import and mapping | Execution plan |
| --- | --- |
| ![Excel import](docs/screenshots/import-xlsx.png) | ![Execution plan](docs/screenshots/explain-plan.png) |

| Header-click sorting | CSV import |
| --- | --- |
| ![Sorted table](docs/screenshots/table-sorted.png) | ![CSV import](docs/screenshots/import-csv.png) |

| MongoDB documents | MongoDB document editor |
| --- | --- |
| ![MongoDB documents](docs/screenshots/mongo-documents.png) | ![MongoDB editor](docs/screenshots/mongo-doc-editor.png) |

| MongoDB connection | MongoDB indexes |
| --- | --- |
| ![MongoDB connection](docs/screenshots/mongo-connection.png) | ![MongoDB indexes](docs/screenshots/mongo-indexes.png) |

| Dark theme | Chinese interface |
| --- | --- |
| ![Dark theme](docs/screenshots/dark-query.png) | ![Chinese interface](docs/screenshots/zh-table.png) |

| ClickHouse connection | ClickHouse schema browser |
| --- | --- |
| ![ClickHouse connection](docs/screenshots/clickhouse-connection.png) | ![ClickHouse sidebar](docs/screenshots/clickhouse-sidebar.png) |

| ClickHouse table (read-only) | SQL dump dialog |
| --- | --- |
| ![ClickHouse table](docs/screenshots/clickhouse-table.png) | ![SQL dump](docs/screenshots/dump-dialog.png) |

| Partial results with Error tab | Earlier result set after a later error |
| --- | --- |
| ![Partial results error tab](docs/screenshots/partial-error-tab.png) | ![Earlier result tab](docs/screenshots/partial-result-tab.png) |

| Redis rename key dialog | Redis key renamed |
| --- | --- |
| ![Redis rename](docs/screenshots/redis-rename.png) | ![Redis renamed](docs/screenshots/redis-renamed.png) |

| Software update available | Update installed, restart offered |
| --- | --- |
| ![Update available](docs/screenshots/update-available.png) | ![Update installed](docs/screenshots/update-installed.png) |

| Up to date | Update pill in the status bar |
| --- | --- |
| ![Up to date](docs/screenshots/update-up-to-date.png) | ![Update pill](docs/screenshots/update-status-pill.png) |

| New table designer | MongoDB aggregation pipeline |
| --- | --- |
| ![New table](docs/screenshots/new-table-dialog.png) | ![MongoDB aggregate](docs/screenshots/mongo-aggregate.png) |

| MongoDB new index | Redis stream entry editor |
| --- | --- |
| ![MongoDB new index](docs/screenshots/mongo-new-index.png) | ![Redis stream add](docs/screenshots/redis-stream-add.png) |

| SQL Server connection | New table designer |
| --- | --- |
| ![SQL Server connection](docs/screenshots/sqlserver-connection.png) | ![New table](docs/screenshots/new-table-dialog.png) |

| Rename table | Add column |
| --- | --- |
| ![Rename table](docs/screenshots/tableop-rename.png) | ![Add column](docs/screenshots/tableop-add-column.png) |

| New index | Structure view actions |
| --- | --- |
| ![New index](docs/screenshots/tableop-new-index.png) | ![Structure view](docs/screenshots/table-structure.png) |

> Screenshots are rendered headlessly by the test suite through MyGo's renderer at 1360×860, without opening a window.

## How it relates to DBX

DBX is a Tauri 2 + Rust + Vue 3 database tool supporting 100+ databases, with a built-in AI assistant, MCP server, CLI and plugin system. MyDB borrows the core workflow — connections, schema tree, SQL editor, result grid, SQL files, table editing, import/export, history and the Redis browser — and rewrites it entirely in Go with MyGo's native UI, aiming for:

- one pure-Go binary that starts quickly, uses little memory and cross-compiles to macOS, Windows and Linux;
- a native Go state model and GPU-drawn desktop UI without WebView, Node or a Rust toolchain.

The current scope covers thirty-seven engines — SQLite, MySQL, MariaDB, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, SQL Server, Oracle, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse, Redshift, YugabyteDB, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, SAP HANA, Databricks, Exasol, MonetDB, libSQL, Amazon Athena, Elasticsearch, MongoDB, FerretDB, DocumentDB, Valkey and Redis — with SSH tunnels, a Redis command console, a SQL dump tool, a headless CLI and an MCP server. AI, a plugin system and additional engines such as DuckDB and Cassandra remain future extensions.

## Requirements

- **Go 1.27.3 or newer** (as in `go.mod`)
- macOS 12+, Windows 10/11 or a Linux desktop with GTK 3
- No cgo, Node, Bun or Rust is needed to build or run it (`go tool mygo build` only uses the pinned Go tool dependency for packaging)

## Quick start

```sh
# Run directly
go run .

# Run the tests
go test ./...

# Optional live reload during development
go tool mygo dev
```

On first launch there are no connections; click **New Connection**:

- **SQLite**: click **Browse…** for an existing database file, or type a path — a missing file is created.
- **MySQL / MariaDB / PostgreSQL**: enter host, port, user, password and database. PostgreSQL defaults to the `postgres` database; MySQL and MariaDB may leave the database empty to browse every database the user can access. **Test Connection** validates before saving.
- **MongoDB**: enter host, port (27017 by default), optional user/password and default database; extra URI parameters such as `authSource=admin&replicaSet=rs0` go in **Extra parameters**, and TLS (SSL mode) is optional. After connecting, pick a database and click a collection in the sidebar.
- **ClickHouse**: enter host, native protocol port (9000 by default; use your server's `tcp_port`), user (`default` by default), password and database (`default` by default), with optional TLS (SSL mode). The browser is read-only for table data (no cell edit, add row or import); use the SQL editor or a query tab for `INSERT`/`ALTER`/`DROP`. SSH tunnels work for ClickHouse like other network engines; extra URI parameters are not shown.
- **Redis**: enter host, port (6379 by default), an optional ACL user and password, the database index (0 by default) and whether to use TLS (SSL mode). After connecting, filter keys by pattern in the sidebar and click one to browse it.
- **SQL Server**: enter host, port (1433 by default), user (often `sa`), password and database (`master` by default), with optional TLS (SSL mode). Schemas such as `dbo` appear as namespaces; the connection database scopes the browser.
- **Oracle**: enter host, port (1521 by default), user, password and the service name (for example `FREEPDB1`; shown as **Service name**), with optional TLS (SSL mode). Schemas you can see are listed as namespaces; your own user's objects are usually in the uppercase namespace matching the user name.
- **CockroachDB**: enter host, port (26257 by default), user (`root` in insecure single-node setups), password if any and database (`defaultdb` by default), with PostgreSQL-style SSL modes.
- **TiDB**: enter host, port (4000 by default), user (`root` by default with no password locally) and an optional database; MySQL-compatible. `METRICS_SCHEMA` is hidden like other system databases.

### Server information

Use **Server Information…** on a connection or from the command palette to view server metrics and storage usage without running manual catalog queries. SQL engines show version, current user/database, uptime, active connections and database sizes where the server exposes them; SQLite shows file/page/journal details; MongoDB shows host, uptime, connections, operation counters and database sizes; Redis shows memory, clients, command/expiry metrics and keyspace key counts. The summary can be copied to the clipboard.

### Table data sync

After **Compare Table Data**, MyDB builds a sync plan from the differences: extra destination rows become deletes, changed values become updates, and missing destination rows become inserts. Review/copy the generated SQL or choose **Apply Sync** to run the plan against the destination in a single transaction. Destructive/update plans require confirmation, read-only destinations are blocked, and truncated comparisons must be narrowed before sync SQL is generated.

### Table data comparison

Use **Compare Table Data…** from a SQL connection or the command palette to compare rows in two tables, including across connections and engines. Choose key columns (defaults to the source primary key), match rows by key, and review changed field values, rows missing in the destination and rows only present in the destination. Differences can be copied as a TSV report.

### Query parameters

Write `{{name}}` placeholders in SQL outside strings and comments, then press Run, Run Current or Explain. MyDB opens a parameter dialog with Text (quoted/escaped), Number (validated), Raw SQL and NULL types and a live substituted-SQL preview before execution. Placeholders inside quoted literals and comments are ignored.

### Table structure comparison

Use **Compare Table Structure…** on a SQL connection or from the command palette to compare a source table or an entire schema with a destination, including across connections. The report lists column type/nullability/default/comment changes, added or removed columns, primary key/index/foreign-key/CHECK differences, and the migration SQL for the destination engine. You can copy the SQL, open it in the SQL editor, or apply it to the destination after confirmation. Destructive statements and production destinations are highlighted; SQLite changes that require a table rebuild are reported as manual actions.

### Data transfer

Use **Transfer Data…** from a SQL connection's context menu or the command palette to copy rows from a source table to another table or saved connection. Choose source/destination namespaces, enable **Create destination table if missing**, optionally filter source rows, and review the mapped columns and generated CREATE TABLE SQL before starting. Rows are streamed from the source and inserted in batches into the destination. Read-only destinations are blocked and production destinations require confirmation. The source and destination may be the same connection/database or different SQL engines; cross-engine table creation omits dialect-specific defaults and auto-increment settings.

### CLI and MCP Server

The same binary can run headlessly against saved connections (including SSH tunnels):

```sh
mydb connections
mydb config export --out mydb-config.json
mydb config import mydb-config.json
mydb schema "Demo SQLite" --json
mydb query "Demo SQLite" --sql "SELECT * FROM users LIMIT 10" --format csv
echo "SELECT COUNT(*) FROM users" | mydb query "Demo SQLite"
mydb dump "Demo SQLite" --out backup.sql
mydb restore "Demo SQLite" --file backup.sql
mydb users "Demo SQLite"
mydb mcp --allow-write
```

`query` rejects non-read-only SQL unless `--write` is passed, and read-only connections always reject writes. `schema` and `query` support SQL engines; `schema` also lists MongoDB databases/collections and Redis keys. The MCP server uses stdio JSON-RPC (newline or `Content-Length` framing) and exposes `list_connections`, `list_objects`, `query`, `explain` and `sample_table`. Writes require both the server flag `--allow-write` and `allow_write=true` in the tool call.

### Packaging

```sh
go tool mygo build                                  # current platform
go tool mygo build -platform darwin/universal       # macOS universal
go tool mygo build -platform windows/amd64,windows/arm64
go tool mygo build -platform linux/amd64,linux/arm64
```

Artifacts go to `build/<os>-<arch>/` (`MyDB.app` and a `.dmg` on macOS). App metadata lives in `mygo.json`; the icon is `resources/icon.png`.

### Releasing a version

1. Bump `version` in `mygo.json` (and the fallback in `main.go`) and add the matching `## X.Y.Z` section to `CHANGELOG.md`; that section becomes the update's release notes.
2. Add the update signing key as the repository secret `MYGO_UPDATER_PRIVATE_KEY` (the private key printed by `go tool mygo keygen`; keep it out of the repository: `gh secret set MYGO_UPDATER_PRIVATE_KEY < mygo-update.key`). The matching public key is already in `mygo.json`.
3. Commit, tag `vX.Y.Z` and push the tag.

The workflow in `.github/workflows/release.yml` verifies that the tag matches `mygo.json`, creates a draft release, builds macOS, Windows and Linux on separate runners, points `updates.github` at the actual `owner/repo` and runs `go tool mygo build -platform … -upload`. For a local release build use `scripts/build-local.sh` (it patches `updates.github` from the origin remote or `MYDB_GITHUB_REPO`, runs `go tool mygo build`, and restores `mygo.json`); `scripts/check-version.sh` verifies `mygo.json`, `main.go` and `CHANGELOG.md` agree and runs in CI. With the secret set, signed update archives, deltas and `update-<target>.json` manifests are uploaded so installed apps can update in place. Without the secret it still builds and attaches the `.dmg`, Windows setup `.exe`, Linux `.tar.gz` / `.deb` / `.rpm` installers to the release. A final job publishes the release; prerelease tags such as `v0.3.0-beta.1` are published with `--prerelease --latest=false`.

## Shortcuts

Use `⌘` on macOS and `Ctrl` on Windows/Linux.

| Shortcut | Action |
| --- | --- |
| `⌘⏎` | Run the current query (only the selected SQL when there is a selection) |
| `⌘⇧⏎` | Run only the SQL statement under the caret |
| `⌘T` | Open a SQL query, a Redis console or the MongoDB collection browser |
| `⌘P` | Quick Open across tabs, connections, loaded objects and saved SQL |
| `⌘⇧T` | Reopen the most recently closed query or table |
| `⌘B` | Show or hide the sidebar. MyDB remembers your choice. |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | Next / previous tab on all platforms |
| `⌘O` | Open a SQL file in a new tab |
| `⌘S` / `⌘⇧S` | Save / Save SQL As |
| `⌘⇧N` | New connection |
| `⌘R` | Refresh the active table, Redis key/keys, or the selected connection's schema |
| `⌘⇧H` | Open query history |
| `⌘⇧L` | Open the SQL Library |
| `⌘K` | Command palette (when no text field has focus) |
| `⌘,` | Open Settings |
| `⌘W` | Close the active tab (asks first for unsaved SQL), or the window when no tab is open |
| `⌘C` | Copy the selected cell block as TSV while a result or Redis collection grid has focus |
| Right-click a grid row | Copy cell / row, or **Copy as INSERT** for a SQL result or table row |
| Double-click a cell / Enter | Edit a cell of a table with a primary key; edit Redis hash/list values or zset scores |

## Data and security

- Session drafts, file paths and cursor positions are stored locally even when query history is disabled. Treat the data directory as sensitive. Recently closed entries are kept in memory separately from open tabs.
- The default data directory is `os.UserConfigDir()/mydb`: `~/Library/Application Support/mydb` on macOS, usually `~/.config/mydb` on Linux and `%AppData%\mydb` on Windows. Set `MYDB_HOME` to override it for tests, portable installs or separate profiles.
- `mydb.json` (`0600`) stores connection details without connection passwords, preferences, history, snippets and session tabs. SQL text is stored in plain text. Avoid embedding secrets in SQL. A corrupt file is backed up as `mydb.json.bak`.
- Passwords live in the OS credential store via `mygo.Secrets`. They are read on a background goroutine when connecting or opening the edit dialog, so the UI never blocks.
- Packaged builds use the `dev.mydb.app` identifier; `mygo dev` builds keep their secrets under a separate development service name.

## Project layout

```
.
├── main.go                    Entry point: load config, set the menu, open the main window
├── mygo.json                  MyGo app configuration (name, identifier, version, updates)
├── CHANGELOG.md               Release notes; the current version's section ships with updates
├── .github/workflows/release.yml  Tag-driven GitHub release: verify version, build, upload, publish
├── .github/workflows/ci.yml       Formatting, version check, vet, unit tests, Linux/Windows builds
├── .github/workflows/live.yml     Weekly/manual live tests against ten server containers
├── scripts/                       check-version.sh and build-local.sh helpers
├── resources/icon.png         1024×1024 app icon
├── internal/
│   ├── sqlutil/               SQL lexer: statement splitting, comments/quotes/dollar quotes, destructive detection
│   ├── database/              Data access layer
│   │   ├── database.go        Kind/Config/DSN/Open/Inspect/Version for every engine
│   │   ├── clickhouse.go      ClickHouse open and schema inspection (system.tables/columns, primary keys)
│   │   ├── sqlserver.go       SQL Server catalog inspection, type formatting and DDL builder
│   │   ├── oracle.go          Oracle owner/table/column/index inspection and DDL builder
│   │   ├── cockroach.go       CockroachDB information_schema inspection, index parsing and DDL
│   │   ├── create.go          CREATE TABLE builder and column type suggestions for the table designer
│   │   ├── ddl.go             Rename/truncate/drop table, add/rename/drop column and index DDL helpers
│   │   ├── dump.go            Streaming SQL dump (tables, views, extras, batched INSERTs), progress and cancellation
│   │   ├── query.go           Execute, Value display formatting, result sets
│   │   ├── inspect.go         SQLite/MySQL/PostgreSQL/ClickHouse schema inspection, generated columns and DDL
│   │   ├── edit.go            Paged reads, full reads, cell/row edits, batched transactional inserts
│   │   ├── redis.go           Redis session: key scan, rename, types/TTL, per-type reads and writes, atomic list delete
│   │   ├── redis_command.go   Redis command parsing, Do execution and reply formatting
│   │   ├── mongo.go           MongoDB session: databases/collections/indexes, paged documents, insert/replace/delete
│   │   ├── explain.go         SQL execution-plan statement builder (EXPLAIN / EXPLAIN QUERY PLAN)
│   │   ├── clickhouse_live_test.go  Opt-in live ClickHouse integration test
│   │   ├── newengines_live_test.go  Opt-in live SQL Server, Oracle, CockroachDB and TiDB integration tests
│   │   └── live_test.go       Opt-in live PostgreSQL / MySQL / MariaDB / MongoDB / Redis integration tests
│   ├── tunnel/                SSH tunnel: password/key/passphrase auth, local forwarding listener, direct-tcpip
│   ├── xlsx/                  Pure-Go .xlsx reader: zip + XML, shared/inline strings, first worksheet
│   ├── store/                 Persistence: connections, history, settings, session tabs, keychain/file secrets, config.go portable config export/import
│   └── app/                   MyGo native UI
│       ├── app.go             State, root view, command palette, status bar, main pane
│       ├── workspace.go       Custom title bar, shared toolbars, dialogs and recent queries
│       ├── engines.go         Embedded database icons, picker and welcome shortcuts
│       ├── sidebar.go         Connection list and SQL schema outline
│       ├── tabs.go            Tab management, query and table tabs
│       ├── query.go           SQL toolbar, editor, results (incl. Error tab, header sorting), run/current-statement and cancel
│       ├── completion.go      Schema-aware SQL completions (tables, aliases, columns, functions, keywords)
│       ├── tableops.go        Table management dialogs and DDL execution (rename, truncate, drop, columns, indexes)
│       ├── dump.go            Export Database modal and streamed dump-to-file
│       ├── grid.go            Virtualized grid, selection, TSV copy, cell menu (incl. Copy as INSERT)
│       ├── tableview.go       Data toolbar, pagination, structure view, export/import menu
│       ├── files.go           SQL file open/save, dropped files, unsaved-close confirmation
│       ├── importcsv.go       CSV parsing, delimiter detection, column mapping and transactional import
│       ├── export.go          CSV / JSON export (query results and whole tables)
│       ├── redis_sidebar.go   Redis key search, paged scan and key list
│       ├── redis_ui.go        Redis key tabs, per-type viewers/editors, rename, TTL, stream entries and deletion
│       ├── redis_console.go   Redis command console tab and execution
│       ├── mongo_sidebar.go   MongoDB database chooser, collection filter and list
│       ├── mongo_ui.go        MongoDB document tab, JSON filter/paging, CRUD, aggregate pipelines and index management
│       ├── update.go          Software Update dialog, Markdown notes, skip/prerelease settings and install progress
│       ├── update_fetch.go    Read-only GitHub releases fallback and semantic version comparison
│       ├── designer.go        New Table dialog: columns, keys, types, validation and DDL execution
│       ├── settings.go        Settings dialog: theme, language, default page size, destructive SQL guard, configuration import/export, updates, data directory
│       ├── session.go         Session snapshot, restore and lazy-tab marking
│       ├── dialogs.go         Connection dialog (with SSH tunnel), cell editor, add row, confirms, history
│       ├── config_io.go       Portable JSON configuration import/export and preference application
│       ├── menu.go            Application menu and language switching
│       ├── i18n.go            English and Simplified Chinese strings
│       └── icons.go           SVG icons
└── docs/screenshots/          Headless-rendered screenshots used by the docs
```

### Design notes

- **Pure-Go drivers**: SQLite uses `modernc.org/sqlite`, MySQL/MariaDB use `go-sql-driver/mysql`, PostgreSQL uses `pgx/v5/stdlib`, ClickHouse uses `ClickHouse/clickhouse-go/v2` over its native protocol, SQL Server uses `microsoft/go-mssqldb`, Oracle uses `sijms/go-ora/v2`, CockroachDB uses pgx over the PostgreSQL protocol, TiDB uses `go-sql-driver/mysql`, MongoDB uses `mongo-go-driver` and Redis uses `redis/go-redis/v9`, so `GOOS=linux` and `GOOS=windows` cross-compile with no C toolchain.
- **Threading**: All UI state is owned by the UI thread. Connections, schema inspection, queries, Redis scans/writes, imports and exports run on background goroutines and publish their results through `Window.Update`. Tests inject a synchronous executor so flows are deterministic.
- **Limits** — SQL results default to 10,000 rows per statement and show a truncation indicator. Table reads use server-side paging. Whole-table export reads at most 100,000 rows and reports truncation. Redis collections show the first 1,000 items and mark truncation.
- **Parameterized writes and transactions**: Cell updates, inserts, deletes and batched CSV imports bind parameters rather than interpolating user input; imports and multi-row deletes run in transactions. Table filters and Redis glob patterns are passed as typed by the user, and errors are shown with a Retry button.
- **Redis details**: Single-node Redis is supported (no Cluster or Sentinel yet). String writes use `SET ... KEEPTTL` so existing expiry is preserved. Rename uses `RENAMENX`, so a destination key that already exists is reported to the user instead of being overwritten. Deleting a list element marks it with a unique token and removes that token inside a transaction, so equal values elsewhere in the list stay intact.
- **SQL dump details**: The dump streams through an `io.Writer`, inspects each table, and keeps only the columns the engine can insert (generated/computed columns are skipped). Inserts are batched in groups of 50. It covers tables, indexes inside `CREATE TABLE`, views and table data; stored procedures/functions, triggers, sequences, owners, grants and comments are not included. ClickHouse table data is dumped read-only in the same way, using its literal syntax (`unhex`, backslash escapes).
- **SQL formatting and DDL**: `sqlutil.Format` is a token-based layout pass sharing the dialect-aware lexer; it never rewrites literals, comments or dollar-quoted bodies. `database.CreateTableSQL` builds engine-specific DDL from the designer's columns and is shared by the UI and unit tests.
- **Updates**: `mygo.Updater` reads the release manifest published by `mygo build -upload`, compares semantic versions and verifies the archive's Ed25519 signature against `updates.publicKey` in `mygo.json` before replacing the app. The UI wraps it in an `UpdateBackend` interface so tests exercise checking, release notes, progress, install failures and restart without network access. A background check at launch only adds the status-bar pill and a toast; the full dialog opens on demand.
- **SSH tunnels**: Built on `golang.org/x/crypto/ssh`: a random loopback port forwards each connection to the database and closes with the session. Host keys are checked against `~/.ssh/known_hosts` and `<data dir>/known_hosts`; with trust on first use an unknown key is appended to the app's file (`0600`) and a key that differs from the recorded one is rejected with a `HostKeyMismatchError` naming both fingerprints. Authentication supports passwords, OpenSSH private keys (optionally encrypted) and keys exposed by `$SSH_AUTH_SOCK` through `ssh/agent`.

## Testing

```sh
go test ./...
go vet ./...
GOOS=linux go build ./...
GOOS=windows go build ./...
```

- `internal/sqlutil`: SQL splitting/`Spans`, statement-at-cursor lookup, and statement classification / destructive detection.
- `internal/database`: end-to-end SQLite tests, SQL dump round-trip (generated columns, blobs, quotes/newlines/unicode, schema-only/data-only, literal quoting and `FormatInsert`), DSN tests and Redis command parsing/formatting unit tests; opt-in live PostgreSQL, MySQL, MariaDB, ClickHouse, SQL Server, Oracle, CockroachDB, TiDB, MongoDB and Redis integration tests (metadata, DDL, paging/filtering, edits, batch rollback, execution plans, dumps, new-engine type/DDL/literal unit tests, Mongo document filter/paging/replace/delete/indexes/aggregation, key scan/rename, all Redis value types, TTL and more).
- `internal/tunnel`: an in-process SSH test server and TCP echo server verify password auth, unencrypted and encrypted key auth, concurrent forwarding, close cleanup, unreachable targets and error paths.
- `internal/xlsx`: `.xlsx` parser unit tests (shared strings, inline/rich text, booleans, sparse cells and empty-row trimming, relationship-based sheet lookup, corrupt-file errors).
- `internal/store`: JSON persistence, database/SSH passwords and key passphrases kept out of the data file, secret store interface, history trimming, session tab persistence, settings persistence, corrupt-file backup.
- `internal/app`: headless tests with MyGo's `ui.Tester` driving the real view — clicking Connect, opening a table from the outline, paging and filtering, header-click sorting, editing cells, adding/deleting rows, structure view and DDL, execution plans (without running the statement), history, command palette, `⌘⏎` run, `⌘C` copy, context menus, destructive confirmation, switching to Chinese, SQL file open/save/dirty close, CSV import and column mapping, Excel import and error display, the settings dialog (immediate theme switch, persistence, default page size, behavior when the destructive guard is off), Redis key browsing and editing, SQL session restore, SSH validation/error paths, a live SSH-tunnelled Redis connection (`MYDB_TEST_REDIS`), the Redis command console and key rename (`MYDB_TEST_REDIS`), MongoDB validation, session restore and the document browser against a live server (`MYDB_TEST_MONGO`), ClickHouse connection validation and browser UI (`MYDB_TEST_CLICKHOUSE`), running the statement at the cursor, Copy as INSERT, the SQL dump dialog and file restore, partial multi-statement results with an Error tab, and the update flow (available, up to date, errors, retry, download progress, failed install, non-installable builds, restart, automatic-check pill, skip version, prerelease setting, 24-hour throttle, persisted opt-out, Markdown notes, read-only GitHub fallback and semantic version comparison) through a fake update backend; SQL formatting from toolbar, palette and selection; schema-aware SQL completion (aliases, quoted identifiers, namespaces, snippets, popup rendering); table management (rename, truncate, drop table/view, add/rename/drop column, create/drop index with generated names and confirmations); query result header sorting; the table designer (validation, creation, duplicate table errors); dump progress and cancel; SSH host-key verification/TOFU/mismatch and ssh-agent in `internal/tunnel`; live Redis stream editing and MongoDB aggregation/index management; and live browser-UI tests for SQL Server, Oracle, CockroachDB and TiDB (`MYDB_TEST_SQLSERVER`, `MYDB_TEST_ORACLE`, `MYDB_TEST_COCKROACH`, `MYDB_TEST_TIDB`).

### Live integration tests (optional)

Live tests skip unless their environment variables are set. Start throwaway servers with Docker (or point them at your own test databases), then run:

```sh
docker run -d --rm --name mydb-pg-test -e POSTGRES_PASSWORD=password -e POSTGRES_USER=testuser -e POSTGRES_DB=testdb -p 55432:5432 postgres:16-alpine
docker run -d --rm --name mydb-mysql-test -e MYSQL_ROOT_PASSWORD=password -e MYSQL_DATABASE=testdb -p 53306:3306 mysql:8.4
docker run -d --rm --name mydb-mariadb-test -e MARIADB_ROOT_PASSWORD=password -e MARIADB_DATABASE=testdb -p 53307:3306 mariadb:11
docker run -d --rm --name mydb-mongo-test -p 57017:27017 mongo:7
docker run -d --rm --name mydb-clickhouse-test -e CLICKHOUSE_USER=testuser -e CLICKHOUSE_PASSWORD=chpw123 -e CLICKHOUSE_DB=default -p 59000:9000 -p 58123:8123 clickhouse/clickhouse-server:24.8
docker run -d --rm --name mydb-cockroach-test -p 26257:26257 -p 58089:8080 cockroachdb/cockroach:latest start-single-node --insecure --listen-addr=:26257 --http-addr=:8080
docker run -d --rm --name mydb-tidb-test -p 54000:4000 pingcap/tidb:v8.5.0 --store=unistore
docker run -d --rm --name mydb-mssql-test -e ACCEPT_EULA=Y -e 'MSSQL_SA_PASSWORD=testpw1!' -e MSSQL_PID=Developer -p 51433:1433 mcr.microsoft.com/mssql/server:2022-latest
docker run -d --rm --name mydb-oracle-test -e ORACLE_PASSWORD=testpw1 -e APP_USER=testuser -e APP_USER_PASSWORD=testpw1 -p 51521:1521 gvenzl/oracle-free:23-slim-faststart
docker run -d --rm --name mydb-redis-test -p 56379:6379 redis:7-alpine

MYDB_TEST_POSTGRES='postgres://testuser:password@127.0.0.1:55432/testdb?sslmode=disable' \
MYDB_TEST_MYSQL='mysql://root:password@127.0.0.1:53306/testdb' \
MYDB_TEST_MARIADB='mysql://root:password@127.0.0.1:53307/testdb' \
MYDB_TEST_MONGO='mongodb://127.0.0.1:57017/testdb' \
MYDB_TEST_CLICKHOUSE='clickhouse://testuser:chpw123@127.0.0.1:59000/default' \
MYDB_TEST_COCKROACH='postgres://root@127.0.0.1:26257/defaultdb?sslmode=disable' \
MYDB_TEST_TIDB='mysql://root@127.0.0.1:54000/?sslmode=disable' \
MYDB_TEST_SQLSERVER='sqlserver://sa:testpw1%21@127.0.0.1:51433/master?sslmode=disable' \
MYDB_TEST_ORACLE='oracle://testuser:testpw1@127.0.0.1:51521/FREEPDB1?sslmode=disable' \
MYDB_TEST_REDIS='redis://127.0.0.1:56379/9' \
go test -p 1 -count=1 ./...
```

> Live tests flush the Redis database named in the URL (DB 9 here), so point them only at dedicated test instances. `-p 1` runs packages one after another so both packages' Redis tests can reuse that database without clearing each other's keys.
>
> The live suites have been run against PostgreSQL 16, MySQL 8.4, MariaDB 11, ClickHouse 24.8, SQL Server 2022, Oracle Database 23ai Free, CockroachDB (latest), TiDB 8.5, MongoDB 7.0 and Redis 7.4 containers, including the new-engine inspection, paging, edits, execution plans, dumps and browser UI tests; all passed. The scheduled `live.yml` workflow runs the same suites against all ten server containers. All additional engines (protocol-compatible and dedicated-driver) are covered by unit tests rather than live containers.
>
> For a one-command local end-to-end run, `scripts/e2e-local.sh` starts all ten containers, waits for them, runs gofmt/vet/version checks and the full test suite with every live environment variable set, then removes the containers (`--shots` also regenerates screenshots; `MYDB_E2E_KEEP=1` keeps them).

Regenerate the documentation screenshots:

```sh
MYDB_SHOTS=1 MYDB_SHOT_DIR=/tmp/mydb-shots \
MYDB_TEST_REDIS='redis://127.0.0.1:56379/10' \
MYDB_TEST_CLICKHOUSE='clickhouse://testuser:chpw123@127.0.0.1:59000/default' \
go test -p 1 ./internal/app/ -count=1
```

## Known limitations and next steps

- SQLite, MySQL, MariaDB, PostgreSQL, CockroachDB, TimescaleDB, Greenplum, SQL Server, Oracle, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse, Redshift, YugabyteDB, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, SAP HANA, Databricks, Exasol, MonetDB, libSQL, Amazon Athena, Elasticsearch, MongoDB, FerretDB, DocumentDB, Valkey and Redis are supported; DuckDB (which needs cgo), Cassandra, SQLite encryption and other engines are not yet.
- **Elasticsearch / OpenSearch**: the document grid expands top-level `_source` fields; Query DSL is edited as JSON (there is no visual query builder or aggregation editor); the mapping viewer is read-only; index aliases, templates, reindex and cluster administration are not exposed in the UI; system indices starting with `.` are hidden, and CLI/MCP only list indices.
- **Protocol-compatible engines** — Redshift, YugabyteDB, OceanBase, SingleStore, StarRocks, Doris, Greenplum, TimescaleDB, CrateDB, Materialize, RisingWave, Valkey, FerretDB and Amazon DocumentDB connect through the existing pure-Go PostgreSQL, MySQL, Redis and MongoDB drivers. Redshift, Greenplum, CrateDB, Materialize and RisingWave read metadata through `information_schema` (so PostgreSQL-only catalog extras such as indexes, triggers, functions and sequences may be omitted); Redshift does not support secondary indexes, triggers or sequences. YugabyteDB and TimescaleDB follow PostgreSQL metadata; OceanBase, SingleStore, StarRocks and Doris follow MySQL metadata; StarRocks, Doris, CrateDB, Materialize and RisingWave omit table-management/designer DDL. Valkey reuses Redis; FerretDB and DocumentDB reuse MongoDB, with DocumentDB defaulting to TLS. The live container suite still targets the original ten server containers; the additional engines are covered by unit tests and are not part of `live.yml`.
- **Dedicated-driver engines** — Snowflake (`gosnowflake`), Firebird (`firebirdsql`), Trino (`trino-go-client`), Presto (`prestodb/presto-go-client`), Vertica (`vertica-sql-go`), SAP HANA (`SAP/go-hdb`), Databricks SQL (`databricks-sql-go`), Exasol (`exasol-driver-go`), MonetDB (`MonetDB-Go/v2`), libSQL/Turso (`libsql-client-go`) and Amazon Athena (`athenadriver`) use dedicated pure-Go drivers. Metadata comes from `information_schema` (Snowflake, Trino, Presto, Databricks SQL, Athena), `v_catalog` (Vertica), `SYS` (SAP HANA, Exasol), Firebird's `RDB$` system tables, MonetDB's `sys` catalog or SQLite's `sqlite_master`/PRAGMAs (libSQL). Table-management/table-designer DDL is intentionally left to the SQL editor, and server user/activity administration is not implemented for these engines; dumps cover inspected tables, views and data. libSQL/Turso connections target remote libSQL endpoints (local file URLs are not exposed through the connection dialog). The Presto client is read-only (SHOW/SELECT/DESCRIBE); Amazon Athena requires an S3 `outputBucket` in Params and AWS credentials (or environment credentials).
- **SQL Server**: SQL logins only (no Windows integrated auth / Azure AD / Entra), no T-SQL batch `GO` splitting or multiple result sets from stored procedures; dumps cover tables, views, indexes and data but not foreign keys, triggers, procedures or sequences in the DDL builder.
- **Oracle**: service-name connections via `go-ora` only (no TNS aliases, wallets or SYSDBA mode yet); identifiers follow Oracle's uppercase catalog names; dumps cover tables, views, indexes and data (not PL/SQL, triggers, sequences or grants); explain plans rely on `PLAN_TABLE` and `DBMS_XPLAN` privileges.
- **CockroachDB / TiDB**: CockroachDB dumps omit triggers/functions/sequences and owner info; TiDB uses the MySQL inspector and omits MySQL-only features it does not implement; TiDB system databases such as `METRICS_SCHEMA` are hidden.
- The ClickHouse browser is read-only for table data: cells cannot be edited, rows cannot be added and CSV/Excel import is disabled (Copy as INSERT is available); use the SQL editor for mutations. ClickHouse connections do not accept extra URI parameters.
- Table management covers create table, rename/truncate/drop table, add/rename/drop column and create/drop plain-column indexes; changing a column's type/nullability/default or primary keys, reordering columns, expression/partial indexes and foreign-key editing still need SQL. TiDB does not support renaming columns and ClickHouse data-skipping indexes are not managed from the dialog. SQL formatting is a layout pass for common statements, not a full dialect formatter; it does not reflow comments attached to clauses.
- SQL dump covers tables, views, data, standalone indexes and triggers (SQLite), indexes, functions, triggers and unowned sequences (PostgreSQL), and triggers (MySQL/MariaDB); MySQL/MariaDB routines and events, PostgreSQL procedures/aggregates/owned sequences, owners/grants, comments and cross-database references are not dumped. Large dumps stream from a single snapshot-less read, so concurrent writes during export are not isolated.
- The MongoDB browser targets everyday browsing and CRUD plus raw aggregation pipelines and single/compound index create/delete: the grid expands top-level fields only (nested values show as Extended JSON), documents are edited as a whole JSON document and pipelines are edited as JSON text; there is no visual pipeline builder, raw mongosh console, GridFS browser or sharded/replica-set topology management yet.
- Execution plans show the server's raw plan rows (`EXPLAIN QUERY PLAN` or `EXPLAIN`, SQL Server `SHOWPLAN_XML`, Oracle `DBMS_XPLAN` text); `EXPLAIN ANALYZE` and a visual plan tree/field lineage are not implemented yet.
- Redis is single-node only (no Cluster or Sentinel); stream entries can be added and deleted but not edited in place (fields are immutable in Redis) and capped at the first 1,000 entries; the key list scans in pages of up to 500 keys. Rename keeps the value and TTL and refuses to overwrite an existing key (`RENAMENX`).
- SSH tunnels support passwords, OpenSSH private keys, ssh-agent and host-key verification with trust on first use; ProxyJump/chained jump hosts, per-host key policies (strict-only mode in the UI), ssh-agent forwarding and database client certificates are not supported yet.
- Session restore does not keep query results, Redis console output, table filters/sorts or page numbers (tables and MongoDB documents reload from the first page, in default `_id` order).
- In-place updates require a signed release build that can write to its install location (`mygo.Updater.Enabled()`): development builds and package-manager installs (`/opt`, AppImage) fall back to a read-only release check and cannot self-update. Prereleases are only offered when enabled in Settings, there is no download cancel or delta progress beyond bytes, and skipping a version is remembered for automatic checks only.
- Result comparison uses only loaded rows after local filtering. It compares displayed text across drivers, distinguishes SQL `NULL` from text and checks binary cells byte for byte. It does not compare entire databases or synchronize changes. For position matching, use a deterministic sort order.
- Excel import reads the first worksheet only; formula cells use their cached value (empty without one), merged cells/styles and Excel date serial numbers are read as raw values; formatted dates, legacy `.xls` files and choosing among sheets are not supported yet.
- Keyboard shortcuts are fixed. Query timeouts request cancellation through the driver and do not undo completed writes.
- The filter builder supports one group. Use the raw SQL box for nested conditions or expressions.
- Binary cells are shown read-only in the grid (hex or byte count) and cannot be edited as SQL BLOBs in the UI yet.
- Query result grids are read-only; edit table data from a table's Data tab (requires a primary key).
- Natural next steps: visual explain plans, ER diagrams, table alter dialog, SQL dump import, more engines, multiple windows, AI/MCP integration.
