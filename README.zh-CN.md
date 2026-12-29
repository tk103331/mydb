# MyDB

[English](README.md) · [MIT License](LICENSE)

基于 [MyGo](https://github.com/egoist/mygo) 原生 UI 开发的轻量级跨平台数据库客户端，参考 [DBX](https://github.com/t8y2/dbx) 的产品形态与交互设计。单个纯 Go 二进制，无 cgo、无 WebView，界面由 MyGo 直接绘制在 GPU 上。

支持 **SQLite、MySQL、MariaDB、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、SQL Server、Oracle、TiDB、OceanBase、SingleStore、StarRocks、Doris、ClickHouse、Redshift、YugabyteDB、CrateDB、Materialize、RisingWave、Snowflake、Firebird、Trino、Presto、Vertica、SAP HANA、Databricks、Exasol、MonetDB、libSQL、Amazon Athena、Elasticsearch、MongoDB、FerretDB、DocumentDB、Valkey 与 Redis**，并可为所有网络数据库启用 **SSH 隧道**。

![查询与结果](docs/screenshots/query-results.png)

## 功能

- **快速打开** — 按 `⌘P` 或点击「连接」旁的放大镜，可搜索标签页、已保存的连接、SQL 收藏名称，以及已加载的 SQL 表、视图、列、MongoDB 集合和 Redis 键。试试输入 `main.orders` 或列名 `quantity`。输入时只搜索本地快照。刷新侧边栏后重新打开搜索框，即可查找新加载的对象。选择连接会连接数据库，选择收藏的 SQL 只打开编辑器，不会执行语句。
- **整理标签页** — 右键可将标签页固定在最前面，也可以重命名尚未关联文件的查询。「关闭其他 SQL 标签页」会保留固定标签页、有修改的查询、运行或保存中的查询，以及 MongoDB 和 Redis 标签页。删除连接后，相关 SQL 编辑器会保留并解除连接。
- **恢复已关闭的工作** — 按 `⌘⇧T` 恢复上一个关闭的查询或表，也可从标题栏标签列表的「最近关闭」中选择。重新打开表时会恢复页码、排序和已应用的筛选条件。列表在内存中最多保留 20 条，可手动清空，退出应用后失效。重新打开查询不会执行 SQL。
- **大表浏览** — 当前页加载完成后立即显示数据。MyDB 多取一行判断是否有下一页，必要时在后台统计总行数。输入页码后按回车跳转，统计完成后可直达末页。翻页和排序会复用总数，其他客户端修改数据后可手动刷新。若目标页已没有数据，会自动返回首页。
- **工作区** — 自绘标题栏保留系统窗口按钮，集成标签页、侧边栏开关、新建标签、历史、命令面板和设置。拖动空白区域可移动窗口，点击标签列表可直接切换标签。状态栏显示当前标签的连接。标题栏的 **+** 默认使用侧边栏选中的连接，隐藏侧边栏后则使用当前标签的连接。
- **三十七种数据库引擎** — SQLite、MySQL、MariaDB、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、SQL Server、Oracle、TiDB、OceanBase、SingleStore、StarRocks、Doris、ClickHouse、Redshift、YugabyteDB、CrateDB、Materialize、RisingWave、Snowflake、Firebird、Trino、Presto、Vertica、SAP HANA、Databricks、Exasol、MonetDB、libSQL、Amazon Athena、Elasticsearch、MongoDB、FerretDB、DocumentDB、Valkey 与 Redis。
  - **SQL Server** 使用纯 Go 的 `go-mssqldb` 驱动：支持 Schema、表、视图、带格式化类型的列、identity 与计算列、主键、唯一/过滤索引、`OFFSET … FETCH` 分页、行编辑、`SHOWPLAN_XML` 执行计划、表设计器与 SQL 导出；SSL 模式映射到 `encrypt` / `TrustServerCertificate`。
  - **Oracle** 使用纯 Go 的 `go-ora` 驱动：支持按 owner 划分的 Schema、表、视图、带长度/精度的列、identity 与虚拟列、主键、索引、`OFFSET … FETCH` 分页、行编辑、`EXPLAIN PLAN` + `DBMS_XPLAN` 执行计划、表设计器与 SQL 导出；SSL 模式映射到 `SSL` / `SSL VERIFY`。
  - **CockroachDB** 通过 PostgreSQL 协议连接，使用独立的 `information_schema` / `pg_indexes` 结构读取，支持 identity/serial 识别、二级索引、分页、编辑、`EXPLAIN`、表设计器与 SQL 导出。
  - **TiDB** 通过 MySQL 协议连接，复用 MySQL 结构浏览、数据编辑、执行计划、表设计器与 SQL 导出。
  - **Redshift** 通过 PostgreSQL 协议连接（端口 5439，默认数据库 `dev`），使用独立的 `information_schema` 结构读取，支持分页、编辑、导出、用户、服务器活动（`CANCEL`）、结构对比/迁移，以及不含不支持二级索引与类型建议的 Redshift 表设计器。
  - **YugabyteDB** 通过 PostgreSQL 协议连接（端口 5433，默认数据库 `yugabyte`），复用 PostgreSQL 结构读取、编辑、执行计划、DDL 辅助、导出与用户管理。
  - **OceanBase**（端口 2881）与 **SingleStore**（端口 3306）通过 MySQL 协议连接，复用 MySQL 结构浏览、数据编辑、执行计划、表设计器与 SQL 导出。
  - **TimescaleDB** 通过 PostgreSQL 协议连接（端口 5432，默认数据库 `postgres`），复用 PostgreSQL 结构读取、编辑、执行计划、DDL、导出、用户与活动管理。
  - **Greenplum** 通过 PostgreSQL 协议连接（端口 5432，默认数据库 `postgres`），使用 `information_schema` 结构读取，并复用 PostgreSQL 兼容的浏览、分页、编辑、导出、用户与表设计器。
  - **CrateDB**（端口 5432，数据库 `doc`）、**Materialize**（端口 6875，数据库 `materialize`）与 **RisingWave**（端口 4566，数据库 `dev`）通过 PostgreSQL 协议连接，使用标准 `information_schema` 结构读取，支持分页、编辑、导出、仪表盘与执行计划。
  - **StarRocks** 与 **Doris**（端口 9030）通过 MySQL 协议连接，复用 MySQL 结构浏览、分页、编辑、执行计划与导出；表管理 DDL 仍通过 SQL 编辑器完成。
  - **Snowflake** 使用纯 Go 的 `gosnowflake` 驱动（端口 443），在 Params 中支持 warehouse / role / schema，提供 `information_schema` 浏览器、分页、编辑、导出与执行计划。
  - **Firebird** 使用纯 Go 的 `firebirdsql` 驱动（端口 3050；Database 为别名或服务端路径），通过 `RDB$` 系统表读取表、视图、列、主键与 DDL，并支持分页与导出。
  - **Trino** 使用纯 Go 的 `trino-go-client` 驱动（端口 8080；Database 为 `catalog` 或 `catalog/schema`，SSL 模式映射 HTTP/HTTPS 与 Basic 认证），提供 `information_schema` 浏览器、分页、导出与执行计划。
  - **Presto** 使用纯 Go 的 `prestodb/presto-go-client` 驱动（端口 8080；Database 为 `catalog` 或 `catalog/schema`，SSL 模式映射 HTTP/HTTPS），提供 `information_schema` 浏览器、分页与导出；该客户端仅支持只读查询（`SHOW`、`SELECT`、`DESCRIBE`），写入和 DDL 需使用其他客户端。
  - **Vertica** 使用纯 Go 的 `vertica-sql-go` 驱动（端口 5433），通过 `v_catalog` 读取元数据（失败时回退 `information_schema`），支持 TLS 模式映射、分页与导出。
  - **SAP HANA** 使用社区纯 Go 的 `go-hdb` 驱动（端口 30015），通过 `SYS` 系统视图读取元数据，可通过 Params 指定租户数据库与默认 Schema，并支持分页与导出。
  - **Databricks SQL** 使用纯 Go 的 `databricks-sql-go` Thrift 后端（端口 443），支持 Token 认证、HTTP warehouse 路径 / catalog / schema 参数、`information_schema` 浏览器、分页、导出与执行计划。
  - **Exasol** 使用纯 Go 的 `exasol-driver-go` 驱动（端口 8563，默认启用 TLS；Database 为可选初始 Schema，Params 支持 fetchsize、compression 等驱动参数），通过 `EXA_ALL_*` 系统视图读取元数据，支持分页、导出与执行计划。
  - **MonetDB** 使用纯 Go 的 `MonetDB-Go/v2` 驱动（端口 50000；Database 为 MonetDB 数据库名），通过 `sys` 系统目录读取元数据，支持分页、导出与执行计划。
  - **libSQL / Turso** 使用纯 Go 的 `libsql-client-go` 驱动，通过 HTTP/WebSocket 连接（端口 443；密码映射为 `jwt` Token，也可在 Params 中传入 `authToken`），复用 SQLite 兼容元数据读取，支持分页、导出与执行计划。
  - **Amazon Athena** 使用纯 Go 的 `athenadriver` 驱动（端口 443；Host 填写 AWS Region，Database 填写 Athena 数据库，Params 必须提供 `outputBucket=s3://bucket/prefix`）。用户名/密码映射为 AWS Access Key ID 与 Secret Access Key，也可使用环境凭证；提供 `information_schema` 浏览器、分页、导出与执行计划。
  - **Elasticsearch / OpenSearch** 通过 HTTP REST API 连接（端口 9200；可选 Basic 认证或在 Params 中配置 `apiKey`，SSL 模式决定 HTTP/HTTPS），提供索引浏览器（健康状态、文档数、大小）、Query DSL 分页搜索、只读 Mapping 查看、文档新增/编辑/删除，以及经确认的索引创建/删除；以 `.` 开头的系统索引默认隐藏。
  - **Valkey**（端口 6379）复用 Redis 键浏览器、控制台与管理工具。
  - **FerretDB** 与 **Amazon DocumentDB**（端口 27017）复用 MongoDB 文档浏览器与集合管理；DocumentDB 默认要求 TLS。
  - MariaDB 复用 MySQL 协议与元数据查询；MongoDB 提供文档浏览器（见下）；ClickHouse 通过原生协议连接，并有专门的结构浏览器，列出数据库、表、视图与主键列。新建、编辑、复制、删除连接，保存前可测试连接并显示服务器版本；SQLite 可直接选择已有文件或输入新路径自动创建。
- **SSH 隧道** — 可在连接对话框中为任意网络数据库（MySQL、MariaDB、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、SQL Server、Oracle、TiDB、OceanBase、SingleStore、StarRocks、Doris、ClickHouse、Redshift、YugabyteDB、CrateDB、Materialize、RisingWave、Snowflake、Firebird、Trino、Presto、Vertica、SAP HANA、Databricks、Exasol、MonetDB、libSQL、Amazon Athena、Elasticsearch、MongoDB、FerretDB、DocumentDB、Valkey、Redis）启用 SSH 隧道：填写跳板机地址/端口、用户名、密码，选择私钥文件（支持带口令的加密 OpenSSH 私钥），或使用 `ssh-agent`（`SSH_AUTH_SOCK`）中已加载的密钥。主机密钥会与 `~/.ssh/known_hosts` 及应用级 known_hosts 文件校验：首次连接会固定新主机密钥（TOFU），之后密钥变化会被当作中间人攻击拒绝。数据库流量经本地 127.0.0.1 监听端口通过 SSH 转发，断开连接时隧道随之关闭；「测试连接」也会经过隧道验证。SSH password与私钥口令和数据库 password 一样只保存在系统凭据存储中。
- **安全的凭据存储** — 连接信息保存在 `mydb.json`，密码不写入该文件，而是通过 `mygo.Secrets` 存入系统钥匙串（macOS Keychain / Windows Credential Manager / Linux Secret Service）；系统钥匙串不可用时回退到权限为 `0600` 的 `secrets.json`。
- **数据库对象浏览** — 连接树按 DBX 风格组织：连接下显示数据库/Schema，再分组为 **表、视图、存储过程、函数、触发器、事件、序列、查询** 文件夹（带彩色图标与对象数量）以及 **用户与权限** 入口；支持展开/折叠、按对象名称搜索、右键新建/编辑/删除对象，表与视图仍可点击打开数据或查询。连接成功后后台加载数据库/Schema、表、视图、例程、触发器、事件、列、主键与索引。
- **SQL 编辑器** — 基于 MyGo 的代码编辑器（`ui/editor`），带 SQL 语法高亮、行号、多光标、撤销重做、查找替换与软换行；`⌘⏎` 一次执行多条语句（选中文本时只运行选中的 SQL，工具栏按钮也会切换为「运行选中」）；编辑器会把脚本识别为 SQL 语句块（支持 MySQL `DELIMITER` 以及存储过程/触发器 `BEGIN … END` 体），多块脚本中鼠标移入语句块会在其上方悬浮展示 **运行、执行计划、格式化和复制** 操作栏，选中文本时也会在选区上方悬浮同样形式的 **运行选中、执行计划、格式化和复制** 操作栏；点击行号也可运行所在块，工具栏 **运行块** 或 `⌘⇧⏎` 运行光标所在块；使用区分数据库方言的词法分析器切分，字符串、注释、带引号的标识符、PostgreSQL 美元引用体和例程块中的分号不会被误拆；破坏性语句同样会先确认。编辑器在输入时（或按 Ctrl+Space）提供基于 Schema 的自动补全：语句中引用表的列、`table.` 或 `alias.` 之后的列（支持省略 `AS` 的别名与带引号的标识符）、当前数据库的表和视图、常用 SQL 函数（以代码片段插入并把光标放在括号内）以及关键字，并随继续输入实时过滤。查询工具栏的 **格式化 / Format**、`⌥⇧F` 或命令面板可格式化选中内容或整个编辑器（关键字大写、顶层子句各占一行、JOIN/ON 与 AND/OR 缩进、CREATE TABLE 每列一行），作为一次可撤销编辑，字符串、带引号标识符、注释与美元引用体保持原样。
- **SQL 文件工作流** — `⌘O` 打开 `.sql` 文件到新标签，`⌘S` 保存、`⌘⇧S` 另存为；未保存的标签显示 `•`，关闭时会确认是否放弃修改；支持把 `.sql` 文件拖进窗口直接打开，把 `.sqlite` / `.db` 文件拖进窗口会预填新建连接对话框；标签右键菜单可保存、复制全部 SQL 或关闭。
- **查询结果** — 虚拟化表格展示大量行，数字列自动右对齐，`NULL` 斜体显示；多结果集可切换；失败语句显示数据库原始错误和出错 SQL；正在执行的查询可以取消。点击列头可在内存中对结果行排序（数字按数值、文本忽略大小写，升序时 `NULL` 在后、降序时在前），再次点击反向，重新运行或切换结果集后重置。多条语句中后面的语句出错时，前面已经执行成功的结果集会保留为标签，并与一个 **Error / 错误** 标签并列（默认选中错误标签），不会丢失部分结果。
- **安全保护** — 对 `DROP`、`TRUNCATE` 以及没有 `WHERE` 的 `UPDATE`/`DELETE` 弹出确认对话框后再执行。
- **筛选结果** — 在已加载的行中跨列搜索，无需重新查询数据库。点击 **复制** 可复制选区，未选中时复制全部匹配行和列名，格式为 TSV。CSV 和 JSON 导出按当前顺序保存匹配行。重新执行或切换结果集会清除筛选和排序。
- **查询历史** — 最多保留 200 条记录，支持按 SQL、连接名、错误信息搜索，并按成功或失败筛选。点击记录会在新标签中打开 SQL，不会自动执行。右键可复制或删除单条记录。清除筛选条件后才可清空历史。**设置 → 行为 → 在欢迎页显示最近查询** 可显示最近五条 SQL 预览，默认关闭。
- **SQL 收藏库** — 从编辑器收藏选区或全文，也可以右键收藏历史记录。按 `⌘⇧L` 或点击标题栏书签，按名称、SQL 或连接搜索。支持编辑、复制、确认删除、在新标签中打开，或插入当前编辑器的光标处。插入时会替换选区。打开和插入都不会自动执行。原连接已删除时，打开收藏或历史记录会保留未绑定状态，等待手动选择连接。
- **切换查询连接** — 在查询工具栏选择其他 SQL 连接，保留文本、选区和文件路径，同时更新自动补全并清除旧结果。执行期间禁止切换。右键查询标签可复制到独立的未命名标签，副本不会覆盖原文件。
- **可视化筛选** — 点击表工具栏的漏斗，或右键单元格选择 **按此值筛选**。可组合比较、`LIKE`、`NOT LIKE`、`IS NULL`、`IS NOT NULL`，选择全部满足或任一满足。值通过参数绑定。整组条件与已应用的手写 `WHERE` 用 `AND` 连接，分页、计数和导出都会使用。清除按钮可同时重置两种筛选。
- **对比结果** — 将当前结果与另一查询标签或同一脚本的其他结果集对比。选择唯一且非空的列（默认第一列）或按行号匹配。两侧列名需一致且不能重复，列顺序可以不同。支持按新增、移除、修改分类查看，逐行检查变更并复制当前分类的 TSV 差异。
- **查看行详情** — 右键单元格，纵向查看整行，按列名或值搜索，在已加载的行之间切换。可复制单个值或整行，二进制单元格可复制完整十六进制值。复制为 JSON 时保留数字和空值，二进制数据按 Base64 编码。
- **复制与导出** — `⌘C` 复制选中区域（TSV），右键可复制单元格、整行或按当前数据库方言生成的 `INSERT`。查询结果可导出为 CSV、JSON 或 Excel `.xlsx`。表数据工具栏的 **更多** 菜单可跨页流式导出为 CSV、JSON 或 Excel `.xlsx`（无 10 万行上限），保留当前筛选和排序，有主键时用主键稳定同值行的顺序。
- **SQL 导出 / 数据库转储** — 连接右键菜单或命令面板中的 **Export Database (SQL)… / 导出数据库 (SQL)…** 可将数据库/Schema 导出为包含结构与数据的 `.sql` 文件：依次写入 `CREATE TABLE`/`CREATE VIEW` 语句和分批的 `INSERT` 语句，流式写入磁盘，大表也不会占满内存；可选择要导出的库/Schema，以及包含结构、数据或两者。值按各引擎的字面量语法输出（MySQL 反斜杠转义、PostgreSQL 标准引号与 `\x` bytea、ClickHouse 转义、SQLite 十六进制 BLOB），并跳过生成列/计算列，保证可以重新导入。结构导出还包含独立索引与触发器（SQLite）、索引/触发器/函数/序列（PostgreSQL）以及触发器（MySQL/MariaDB）；导出对话框会显示当前正在写入的表和已导出行数，可随时取消。支持 SQLite、libSQL、MySQL、MariaDB、TiDB、OceanBase、SingleStore、StarRocks、Doris、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、YugabyteDB、CrateDB、Materialize、RisingWave、Redshift、Snowflake、Firebird、Trino、Presto、Vertica、SAP HANA、Databricks、Exasol、MonetDB、Amazon Athena、SQL Server、Oracle 与 ClickHouse。
- **CSV / JSON / Excel 导入** — 表数据工具栏 **More → Import CSV / Excel**（或命令面板）把 CSV、TSV、JSON / JSON Lines 或 Excel 工作簿（`.xlsx` / `.xlsm`，读取第一个工作表）导入当前表：嵌套 JSON 会保存为 JSON 文本，缺失/null 字段默认作为 `NULL`；CSV 自动识别逗号、制表符、分号分隔；Excel 支持共享字符串、内联字符串、数字与布尔值，显示工作表名；支持是否有表头、空值作为 `NULL`；每一列都可以在对话框中重新映射到目标列（表头不同、没有表头或 Excel 列名不一致时也能导入），忽略无关列；导入在单个事务中执行，任意一行失败会整体回滚并指出出错行号。
- **表数据浏览与编辑** — 分页读取表数据（每页 50–1000 行），支持 `WHERE` 条件筛选与点击列头排序；对带主键的表可双击单元格编辑、新增行、批量删除选中行（按主键在事务中执行）。无主键的表与视图自动只读。
- **表管理** — 侧边栏表右键菜单提供 **重命名表…**、**清空表…** 与 **删除表… / 删除视图…**；结构视图提供 **添加列**、列右键 **重命名列… / 删除列…**，以及 **新建索引…**（单列、复合或唯一索引，名称可留空自动生成 `idx_<表>_<列>`）和每个非主键索引的删除按钮。破坏性操作都会先确认，每次变更后自动刷新结构、DDL 与已打开的表标签。针对 SQLite、MySQL、MariaDB、TiDB、OceanBase、SingleStore、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、YugabyteDB、Redshift、SQL Server（`sp_rename`）、Oracle 与 ClickHouse（`RENAME TABLE`）生成对应方言的 SQL；StarRocks、Doris、CrateDB、Materialize 与 RisingWave 的表 DDL 保留给 SQL 编辑器。
- **表设计器** — 命名空间右键菜单或命令面板中的 **新建表…** 通过列清单生成 `CREATE TABLE` 语句：列名、各引擎常用类型建议、主键、自增、NOT NULL 与默认表达式。复合主键生成表级约束；SQLite 生成 `INTEGER PRIMARY KEY AUTOINCREMENT`，PostgreSQL / CockroachDB / YugabyteDB / TimescaleDB / Greenplum 使用 identity 列，Redshift 与 SQL Server 使用 `IDENTITY(1,1)`，MySQL / MariaDB / TiDB / OceanBase / SingleStore 使用 InnoDB，Oracle 使用 identity 列，ClickHouse 使用 `ENGINE = MergeTree ORDER BY (主键列)`。校验错误或服务端错误留在对话框中，创建成功后自动刷新结构。
- **表结构视图** — 列类型、可空、默认值、主键与自增标记；索引名称、唯一性与定义；建表/视图 DDL（SQLite 来自 `sqlite_master`，MySQL 系列使用 `SHOW CREATE TABLE`，PostgreSQL / YugabyteDB 由元数据生成或使用 `pg_get_viewdef`，Redshift 等 `information_schema` 引擎来自 `information_schema`），可一键复制。
- **Elasticsearch 浏览器** — 支持通过 HTTP/HTTPS 连接 Elasticsearch 或 OpenSearch，可使用 Basic 认证或 API Key。侧边栏列出非系统索引的健康状态、文档数和大小；点击索引打开分页文档表格，支持 Query DSL JSON 筛选、新增/编辑/删除文档弹窗，以及只读 Mapping 查看。可填写可选 settings/mappings JSON 创建索引，并在确认后删除索引；只读连接禁止所有修改操作。
- **Redis 键浏览器** — 连接后按通配符模式（如 `user:*`）扫描键，列出类型徽标与 TTL，支持分页「加载更多」。点击键打开专属标签页：
  - `string`：文本查看与编辑（保留原 TTL），二进制值只读显示；
  - `hash`：字段/值表格，可添加字段、编辑值、删除选中字段；
  - `list`：按索引查看，可追加、按索引修改、精确删除指定索引（重复值也不会误删）；
  - `set`：成员列表，可添加或删除成员；
  - `zset`：按分值排序，可添加/更新成员分值、删除成员；
  - `stream`：查看条目 ID 与字段，可 **添加条目**（每行一个 `field=value`）或选中条目后确认删除；
  - 任意键都可以重命名（值与 TTL 一起迁移到新键名；目标键已存在时绝不覆盖，并在对话框中给出提示）、修改 TTL（秒）或设为永不过期、复制键名或删除键。可在键标签页的铅笔按钮或侧边栏右键菜单中重命名，已打开的键标签和侧边栏列表会同步更新。键列表与集合表格支持复制、搜索和右键菜单。
- **MongoDB 文档浏览器** — 连接后在侧边栏选择数据库（默认数据库或全部可见库）并按名称筛选集合/视图；点击集合打开文档标签：
  - 文档以顶部字段并集动态生成表格展示（`_id` 固定首列，数字右对齐，缺失/`NULL` 斜体，嵌套对象与数组显示为扩展 JSON，ObjectId 显示十六进制，日期显示为 ISO 时间），支持单元格选择与 `⌘C` 复制；
  - 使用宽松扩展 JSON 过滤（例如 `{"age": {"$gt": 30}}`，支持 `$oid`、`$date` 等），按 `_id` 稳定排序并分页（每页 20/50/100/200 条）；
  - 双击任意单元格或点击 **Edit / Add Document** 打开 JSON 编辑器新增或替换整份文档（新增时省略 `_id` 自动生成 ObjectId）；失败时错误留在对话框中；
  - 选中行后可批量删除（确认对话框）；**Indexes** 子视图列出索引名称、唯一性与键定义，可 **新建索引…**（如 `{"active": 1, "age": -1}` 创建唯一/复合索引）并确认后删除已有索引（`_id_` 不可删除）；`⌘R` 刷新文档、索引或重新运行管道；
  - **Aggregate / 聚合** 子视图以扩展 JSON 数组形式运行聚合管道（例如 `[{"$match": {"active": true}}, {"$group": {"_id": "$name", "n": {"$sum": 1}}}]`），用同一文档表格展示结果，最多返回 500 条文档。
- **SQL 执行计划** — 查询工具栏的 **Explain / 执行计划** 按钮显示选区或编辑器中第一条语句的执行计划（SQLite 使用 `EXPLAIN QUERY PLAN`；PostgreSQL / CockroachDB / TimescaleDB / Greenplum / YugabyteDB / Redshift / CrateDB / Materialize / RisingWave / MySQL / MariaDB / TiDB / OceanBase / SingleStore / StarRocks / Doris / ClickHouse 使用 `EXPLAIN`；SQL Server 使用 `SHOWPLAN_XML`；Oracle 使用 `EXPLAIN PLAN` 与 `DBMS_XPLAN.DISPLAY`），不会真正执行该语句，也不触发破坏性确认；结果以网格展示并带有「Execution plan」标记，普通运行后自动清除。
- **表数据点击列头排序** — 数据工具栏下方表格点击任意列头按该列排序（再次点击切换升/降序，列头显示箭头）；排序由数据库 `ORDER BY` 执行，并以主键作为次级排序保证分页稳定，筛选后保持当前排序。
- **Redis 命令控制台** — 侧边栏终端按钮、连接右键菜单或 `⌘T` 打开 Redis 命令标签：每行一条命令（支持引号参数、反斜杠转义与 `#` 注释），按 `⌘⏎` 批量执行并按 redis-cli 风格显示结果（数组/哈希编号、整数、错误标红）；`FLUSHALL` / `FLUSHDB` / `SHUTDOWN` / `SWAPDB` 等危险命令会先确认；可清空输出、复制输入。
- **会话恢复** — 关闭应用时记住打开的标签：带内容的查询标签（未保存的 SQL 会恢复并继续标为未保存）、SQL 文件标签（与磁盘内容比较，有改动仍提示未保存）、表数据/结构标签、Redis 键标签以及 Redis 命令控制台输入，并恢复当前活动标签与新建标签编号；下次启动自动重连所选连接和活动标签所属连接，其余连接上的标签在连接打开后自动加载，未连接时显示「重试」而不是一直转圈。
- **界面与体验** — 跟随系统浅色/深色主题；侧边栏与结果区可拖动调整并记住布局；窗口位置与大小自动恢复；支持 English / 简体中文，可在状态栏按钮、MyDB 菜单 → Language 或设置中切换。
- **设置面板** — 点击标题栏右侧齿轮，按 `⌘,`，或从 MyDB 菜单和命令面板打开设置。可选择主题、界面语言、默认每页行数（50–1000）、破坏性 SQL 确认方式和更新偏好，也可复制数据目录路径、手动检查更新。设置立即生效并保存。Redis 危险命令始终需要确认。
- **配置导入/导出** — 设置面板、文件菜单和命令面板均提供 **导入配置… / 导出配置…**（CLI 对应 `mydb config export [--out FILE] [--include-secrets]` 与 `mydb config import FILE`）。便携 JSON 文件包含已保存的连接与偏好设置（主题、语言、编辑器与行为），除非显式要求否则不包含密码与 SSH 密钥口令。导入支持 MyDB 导出文件、完整的 `mydb.json`、连接数组或单个连接对象，会在修改前校验全部连接并请求确认；文件中缺少密码时保留本地已保存的密码，相同 ID 的连接会被更新，主题与语言等偏好设置会立即生效。
- **中英文切换** — 支持 English 与简体中文：可在状态栏右侧的 **English / 简体中文** 按钮一键切换，也可在 **设置 → 语言** 或 **MyDB → Language** 中选择 English、简体中文或跟随系统；选择会立即生效并持久保存。
- **软件更新** — 正式发布版本会在启动时于后台读取 GitHub 发布源检查新版本（每天最多一次），有更新时在状态栏显示 **可更新 X.Y.Z** 标签（可在设置中关闭自动检查）。**MyDB → 检查更新…**（设置面板与命令面板中也有）会渲染 Markdown 更新说明、提供发布页面链接、支持 **跳过此版本**（自动检查在出现更新版本前不再提示）；在可写入安装目录的版本中会原地安装已签名更新并显示下载进度，完成后提供 **立即重启**。更新使用 Ed25519 签名，并按 `mygo.json` 中的公钥校验；开发版本或包管理器安装的版本会回退到只读的 GitHub Releases 检查，同样能显示最新版本与说明，并可在设置中开关是否包含预发布版本。
- **版本发布工作流（GitHub Actions）** — 推送与 `mygo.json` 中 `version` 一致的 `v*` 标签后，工作流会创建草稿 GitHub Release，在独立 runner 上构建 macOS、Windows 与 Linux 安装包；配置了 `MYGO_UPDATER_PRIVATE_KEY` 时上传签名的更新归档、增量更新与清单（未配置时也会把普通安装包上传到 Release），最后发布正式版本。`v0.3.0-beta.1` 这类标签会发布为预发布版本；更新说明取自 `CHANGELOG.md`。
- **命令面板** — 点击标题栏放大镜，或在文本输入框外按 `⌘K`。可按标签名或连接名切换标签，显示或隐藏侧边栏，也可查找运行与格式化 SQL、管理连接和表、导入导出数据与配置、检查更新等命令。

- **SQL 编辑与执行设置** — 可设置字号（10–32）、长行自动换行、每个结果集的行数上限（1–100,000，默认 10,000）。查询超时按秒计算，作用于整段脚本或执行计划，设为 0 不限时。超时后仍可查看前面成功返回的结果。关闭历史记录后停止新增记录，已有历史、收藏和会话标签仍会保留。


### 事务与安全编辑

- 每个 SQL 标签独占一条数据库连接，事务和临时表不会串到其他标签。
- 事务菜单支持开始、提交、回滚、保存点和回滚到保存点；语句失败后必须先回滚才能提交。
- 带 WHERE 的单条 UPDATE/DELETE 会先在事务中执行并显示实际影响行数，确认后才提交，取消会回滚。
- 连接可标记为 **生产环境**（显示 PROD 标识并确认写入）或 **只读**（拦截 SQL 写入、表格编辑、导入、对象修改及 Redis/MongoDB 写入）。
- 表格修改先暂存：单元格修改、新增行、统一设置选中单元格、删除行以及粘贴 TSV/Excel 数据都不会立即写库，可在 **预览并提交** 中查看差异并统一提交；并发冲突会回滚整批修改并保留草稿供处理或放弃。表格会区分显示修改、新增和待删除的行。
- 结构变更会先显示生成的 SQL 预览。

### 草稿与外部文件修改

停止输入约 1.2 秒后，MyDB 会将 SQL 草稿和光标位置保存到本地会话。固定或命名的空查询也会在重启后恢复。只有手动保存才会写入原 SQL 文件。选择「保存并关闭」后，如果保存失败、取消保存或保存期间又有新修改，标签页会保持打开。

保存时会保留换行格式，并在替换目标文件前检查内容。若其他程序改过文件，可选择「另存为」保留两个版本、「取消」继续编辑，或「覆盖文件」替换磁盘版本。重启后，未修改的标签读取磁盘最新内容，有未保存修改的标签保留本地草稿。


### 结构管理

- **数据库对象**：在连接或 Schema 右键菜单选择 **数据库对象…**（或命令面板搜索 Database Objects），查看当前 Schema 的视图、函数、存储过程、触发器和序列；可新建视图、函数、存储过程、触发器或序列，在编辑器中填写完整 CREATE/ALTER 语句，或打开定义到 SQL 标签、修改、确认后删除。
- 在引擎支持时，可创建、重命名和删除数据库/Schema；SQLite 的限制和 Oracle 用户拥有 Schema 的特点会在对话框中说明。
- 结构视图显示列、主键、唯一索引、外键和 CHECK 约束。可修改列类型、默认值、非空属性和注释，管理主键、外键与 CHECK 约束并预览 SQL；原有的重命名/删除列和索引继续可用。SQLite 修改类型或约束需要重建表，因此会提示改用 SQL 编辑器，不会静默重建。
- **复制表**可按引擎支持情况将结构和可选数据复制到同一或另一个命名空间；通用复制不会复制外键、触发器或 CHECK 约束。
- **用户与权限**：在连接右键菜单选择 **用户与权限…**（或命令面板搜索 Users & Permissions）打开；列出用户/角色，创建和删除用户并预览 SQL；按表、Schema 或数据库授予/撤销 SELECT、INSERT、UPDATE、DELETE、ALL 等权限。SQL Server 创建不带登录名的包含用户；MySQL/MariaDB/TiDB、PostgreSQL/CockroachDB、Oracle 和 ClickHouse 支持修改本地用户密码；Oracle 使用大写的账号名；SQLite 没有服务器用户管理并会给出明确提示。
- **SQL 恢复与服务器活动**：连接右键菜单或命令面板提供 **恢复 SQL 备份…** 与 **服务器活动…**；恢复 `.sql` 备份（支持 MySQL `DELIMITER` 触发器块），显示语句进度、支持取消并在失败时明确停止位置；查看服务器当前会话/查询，并在支持的服务端确认后终止会话。
- **ER 关系图**按 Schema 布局数据表，并根据外键绘制关系连线。
- 在表数据中右键外键值可选择 **打开关联数据**，在新标签中按该值筛选并打开关联表。

### 截图

点击欢迎页的数据库图标即可新建连接，表单会自动填入该类型的默认配置。打开来自不同连接的标签页时，每个标签会显示对应的数据库图标，悬停可查看连接名。

| 数据库快捷入口 | 简体中文深色主题 |
| --- | --- |
| ![欢迎页的 37 种数据库类型](docs/screenshots/welcome.png) | ![深色主题下的数据库图标](docs/screenshots/welcome-dark.png) |

| 快速打开 | 跳转到指定页 |
| --- | --- |
| ![跨标签页和数据库对象搜索](docs/screenshots/quick-open.png) | ![窄窗口下跳转到第 12 页](docs/screenshots/page-navigation.png) |

| 多连接标签 | 窄窗口下筛选查询结果 |
| --- | --- |
| ![带数据库类型图标的标签页](docs/screenshots/multi-connection.png) | ![筛选查询结果](docs/screenshots/filtered-results.png) |

| ER 关系图 |
| --- |
| ![ER 关系图](docs/screenshots/er-diagram.png) |

| SQL 收藏库 | 可视化筛选 |
| --- | --- |
| ![收藏的 SQL](docs/screenshots/sql-library.png) | ![组合表筛选条件](docs/screenshots/filter-builder.png) |

| 对比结果 | 查看行详情 |
| --- | --- |
| ![按唯一列对比查询结果](docs/screenshots/compare-results.png) | ![行详情](docs/screenshots/row-inspector.png) |

| 表数据与分页 | 表结构 |
| --- | --- |
| ![表数据](docs/screenshots/table-data.png) | ![表结构](docs/screenshots/table-structure.png) |

| 单元格编辑 | 新增行 |
| --- | --- |
| ![单元格编辑](docs/screenshots/cell-edit.png) | ![新增行](docs/screenshots/add-row.png) |

| 连接管理 | 查询历史 |
| --- | --- |
| ![连接对话框](docs/screenshots/connection-dialog.png) | ![查询历史](docs/screenshots/history.png) |

| 打开 SQL 文件 | 导入 CSV 与列映射 |
| --- | --- |
| ![SQL 文件](docs/screenshots/sql-file.png) | ![导入 CSV](docs/screenshots/import-csv.png) |

| Redis 字符串与 TTL | Redis Hash |
| --- | --- |
| ![Redis 字符串](docs/screenshots/redis-string.png) | ![Redis Hash](docs/screenshots/redis-hash.png) |

| Redis ZSet | Redis TTL 编辑 |
| --- | --- |
| ![Redis ZSet](docs/screenshots/redis-zset.png) | ![Redis TTL](docs/screenshots/redis-ttl.png) |

| SSH 隧道连接 | Redis 命令控制台 |
| --- | --- |
| ![SSH 隧道](docs/screenshots/ssh-connection.png) | ![Redis 控制台](docs/screenshots/redis-console.png) |

| 会话恢复 | SSH 隧道测试通过 |
| --- | --- |
| ![会话恢复](docs/screenshots/session-restored.png) | ![SSH 测试](docs/screenshots/ssh-test.png) |

| 设置面板 | 深色主题设置 |
| --- | --- |
| ![设置](docs/screenshots/settings.png) | ![深色设置](docs/screenshots/settings-dark.png) |

| Excel 导入与列映射 | 执行计划 |
| --- | --- |
| ![Excel 导入](docs/screenshots/import-xlsx.png) | ![执行计划](docs/screenshots/explain-plan.png) |

| 列头排序 | CSV 导入 |
| --- | --- |
| ![列头排序](docs/screenshots/table-sorted.png) | ![CSV 导入](docs/screenshots/import-csv.png) |

| MongoDB 文档浏览器 | MongoDB 文档编辑器 |
| --- | --- |
| ![MongoDB 文档](docs/screenshots/mongo-documents.png) | ![MongoDB 编辑器](docs/screenshots/mongo-doc-editor.png) |

| MongoDB 连接 | MongoDB 索引 |
| --- | --- |
| ![MongoDB 连接](docs/screenshots/mongo-connection.png) | ![MongoDB 索引](docs/screenshots/mongo-indexes.png) |

| 深色主题 | 中文界面 |
| --- | --- |
| ![深色主题](docs/screenshots/dark-query.png) | ![中文界面](docs/screenshots/zh-table.png) |

| ClickHouse 连接 | ClickHouse 结构浏览 |
| --- | --- |
| ![ClickHouse 连接](docs/screenshots/clickhouse-connection.png) | ![ClickHouse 侧边栏](docs/screenshots/clickhouse-sidebar.png) |

| ClickHouse 表数据（只读） | SQL 导出对话框 |
| --- | --- |
| ![ClickHouse 表数据](docs/screenshots/clickhouse-table.png) | ![SQL 导出](docs/screenshots/dump-dialog.png) |

| 部分结果与错误标签 | 出错后切换到之前的结果集 |
| --- | --- |
| ![部分结果错误标签](docs/screenshots/partial-error-tab.png) | ![之前的结果集](docs/screenshots/partial-result-tab.png) |

| Redis 重命名对话框 | Redis 键重命名后 |
| --- | --- |
| ![Redis 重命名](docs/screenshots/redis-rename.png) | ![Redis 重命名完成](docs/screenshots/redis-renamed.png) |

| 发现新版本 | 更新已安装，可立即重启 |
| --- | --- |
| ![发现新版本](docs/screenshots/update-available.png) | ![更新已安装](docs/screenshots/update-installed.png) |

| 已是最新版本 | 状态栏更新提示 |
| --- | --- |
| ![已是最新版本](docs/screenshots/update-up-to-date.png) | ![状态栏更新提示](docs/screenshots/update-status-pill.png) |

| 新建表设计器 | MongoDB 聚合管道 |
| --- | --- |
| ![新建表](docs/screenshots/new-table-dialog.png) | ![MongoDB 聚合](docs/screenshots/mongo-aggregate.png) |

| MongoDB 新建索引 | Redis Stream 条目编辑 |
| --- | --- |
| ![MongoDB 新建索引](docs/screenshots/mongo-new-index.png) | ![Redis Stream 添加条目](docs/screenshots/redis-stream-add.png) |

| SQL Server 连接对话框 | 新建表设计器 |
| --- | --- |
| ![SQL Server 连接](docs/screenshots/sqlserver-connection.png) | ![新建表](docs/screenshots/new-table-dialog.png) |

| 重命名表 | 添加列 |
| --- | --- |
| ![重命名表](docs/screenshots/tableop-rename.png) | ![添加列](docs/screenshots/tableop-add-column.png) |

| 新建索引 | 结构视图操作 |
| --- | --- |
| ![新建索引](docs/screenshots/tableop-new-index.png) | ![结构视图](docs/screenshots/table-structure.png) |

> 截图由测试通过 MyGo 的无头渲染器生成（1360×860，未启动窗口）。

## 与 DBX 的关系

DBX 是 Tauri 2 + Rust + Vue 3 的跨平台数据库工具，支持 100+ 数据库并内置 AI 助手、MCP Server、CLI 与插件系统。MyDB 复用了它的核心产品思路——连接管理、结构树、SQL 编辑器、结果网格、SQL 文件、表数据编辑、导入导出、历史以及 Redis 浏览器——但完全使用 Go 与 MyGo 原生 UI 重写，目标是：

- 单个纯 Go 二进制、启动快、内存占用低、可交叉编译到 macOS / Windows / Linux；
- 原生 Go 状态模型与 GPU 绘制的桌面界面，不需要 WebView、Node 或 Rust 工具链。

当前范围覆盖三十七种引擎——SQLite、MySQL、MariaDB、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、SQL Server、Oracle、TiDB、OceanBase、SingleStore、StarRocks、Doris、ClickHouse、Redshift、YugabyteDB、CrateDB、Materialize、RisingWave、Snowflake、Firebird、Trino、Presto、Vertica、SAP HANA、Databricks、Exasol、MonetDB、libSQL、Amazon Athena、Elasticsearch、MongoDB、FerretDB、DocumentDB、Valkey 与 Redis——并提供 SSH 隧道、Redis 命令控制台、SQL 导出、无界面 CLI 与 MCP Server。AI 助手、插件系统以及 DuckDB、Cassandra 等更多引擎仍是后续扩展方向。

## 环境要求

- **Go 1.27.3 或更新版本**（与 `go.mod` 一致）
- 运行环境：macOS 12+、Windows 10/11 或带 GTK 3 的 Linux 桌面
- 构建与运行都不需要 cgo、Node、Bun 或 Rust（`go tool mygo build` 仅打包时使用已固定的 Go 工具依赖）

## 快速开始

```sh
# 直接运行
go run .

# 运行测试
go test ./...

# 开发热重载（可选）
go tool mygo dev
```

首次启动时左侧没有连接，点击 **New Connection / 新建连接**：

- **SQLite**：点击 **Browse…** 选择已有数据库文件，或直接输入路径（文件不存在时会自动创建）。
- **MySQL / MariaDB / PostgreSQL**：填写主机、端口、用户名、password与数据库名；PostgreSQL 默认数据库为 `postgres`，MySQL / MariaDB 的数据库可留空以浏览所有有权限的库。点击 **Test Connection** 可先验证连接。
- **MongoDB**：填写主机、端口（默认 27017）、可选的用户名/password与默认数据库；可在「附加参数」中填写 `authSource=admin&replicaSet=rs0` 等 URI 参数，并按需选择 TLS（SSL mode）。连接后在左侧选择数据库并点击集合浏览文档。
- **ClickHouse**：填写主机、原生协议端口（默认 9000，对应服务器的 `tcp_port`）、用户名（默认 `default`）、密码与数据库名（默认 `default`），并按需选择 TLS（SSL mode）。表数据浏览器为只读（不能编辑单元格、新增行或导入 CSV），增删改请使用 SQL 编辑器或查询标签；ClickHouse 连接同样支持 SSH 隧道，但不显示额外 URI 参数。
- **Redis**：填写主机、端口（默认 6379）、可选的 ACL 用户名与密码、数据库编号（默认 `0`）以及是否使用 TLS（SSL mode）。连接后在左侧按模式筛选并点击键即可浏览。
- **SQL Server**：填写主机、端口（默认 1433）、用户名（常见为 `sa`）、密码与数据库名（默认 `master`），并按需选择 TLS（SSL mode）。`dbo` 等 Schema 会作为命名空间显示，连接所选数据库决定浏览范围。
- **Oracle**：填写主机、端口（默认 1521）、用户名、密码与服务名（例如 `FREEPDB1`，界面显示为「服务名」），并按需选择 TLS（SSL mode）。可访问的 Schema 会作为命名空间列出；当前用户自己的对象通常在用户名对应的大写命名空间下。
- **CockroachDB**：填写主机、端口（默认 26257）、用户名（单机 insecure 模式为 `root`）、可选密码与数据库名（默认 `defaultdb`），SSL 模式与 PostgreSQL 风格一致。
- **TiDB**：填写主机、端口（默认 4000）、用户名（本地默认 `root`，通常无密码）与可选数据库名；兼容 MySQL，`METRICS_SCHEMA` 等系统库会像其他系统库一样隐藏。

### 服务器信息

在连接菜单或命令面板选择 **服务器信息**，无需手动查询系统表即可查看服务指标与存储占用。SQL 引擎在权限允许时显示版本、当前用户/数据库、运行时间、活动连接和数据库大小；SQLite 显示文件、页面与日志模式；MongoDB 显示主机、运行时间、连接数、操作计数及数据库大小；Redis 显示内存、客户端、命令/过期统计和各数据库键数量。摘要可一键复制。

### 表数据同步

完成 **数据对比** 后，MyDB 会根据差异生成同步计划：目标表多出的行生成删除、字段变化生成更新、目标缺少的行生成插入。可查看/复制同步 SQL，或点击 **应用同步** 在一个事务中写入目标表。包含删除或更新的计划需要确认，只读目标会被拦截，差异结果被截断时需要缩小范围后再生成同步 SQL。

### 表数据对比

在 SQL 连接菜单或命令面板选择 **数据对比**，可比较同一或不同连接/引擎中的两张表数据。可指定匹配列（默认使用源表主键），按匹配列对齐后查看字段前后值变化、目标表缺少的行以及目标表多出的行，并可将差异复制为 TSV 报告。

### 查询参数

在 SQL 中字符串和注释之外使用 `{{name}}` 占位符，点击运行、运行当前语句或执行计划时会弹出参数窗口。支持文本（自动加引号并转义）、数字（校验）、原始 SQL 和 NULL 四种类型，并实时预览替换后的 SQL。字符串与注释中的 `{{...}}` 不会被当作参数。

### 表结构对比与迁移

在 SQL 连接菜单或命令面板选择 **结构对比**，可将源表或整个 Schema 与目标（可跨连接）进行比较。报告会列出列类型、可空性、默认值/注释、新增或删除列、主键、索引、外键和 CHECK 约束的差异，并生成目标引擎的迁移 SQL。可复制 SQL、在 SQL 编辑器中打开，或在确认后直接应用到目标表。破坏性语句与生产环境目标会醒目标记；SQLite 需要重建表的变更会标记为需手动处理。

### 数据传输

在 SQL 连接的右键菜单或命令面板选择 **数据传输**，可将源表数据复制到另一张表或另一个已保存的 SQL 连接。可选择源/目标命名空间、目标不存在时自动建表、设置源表 WHERE 条件，并在开始前查看列映射和生成的 CREATE TABLE SQL。数据从源表流式读取，并分批写入目标表；只读目标会被拦截，生产环境目标需要确认。源和目标可以是同一连接/数据库，也可以是不同 SQL 引擎；跨引擎自动建表时会省略特定方言的默认值和自增设置。

### CLI 与 MCP Server

同一个二进制可直接使用已保存的连接（包括 SSH 隧道）执行无界面操作：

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

`query` 对非只读 SQL 要求显式传入 `--write`，只读连接始终拒绝写入。`schema` 与 `query` 支持 SQL 引擎；`schema` 也可列出 MongoDB 数据库/集合与 Redis 键。MCP Server 使用 stdio JSON-RPC（换行或 `Content-Length` 分帧），提供 `list_connections`、`list_objects`、`query`、`explain` 和 `sample_table`。写入需同时启用服务端的 `--allow-write` 并在工具调用中设置 `allow_write=true`。

### 构建安装包

```sh
go tool mygo build                                  # 当前平台
go tool mygo build -platform darwin/universal       # macOS 通用二进制
go tool mygo build -platform windows/amd64,windows/arm64
go tool mygo build -platform linux/amd64,linux/arm64
```

产物位于 `build/<os>-<arch>/`（macOS 包含 `MyDB.app` 与 `.dmg`）。应用信息、标识符与版本号在 `mygo.json` 中，图标在 `resources/icon.png`。

### 发布新版本

1. 修改 `mygo.json` 中的 `version`（以及 `main.go` 中的默认值），并在 `CHANGELOG.md` 中添加对应的 `## X.Y.Z` 小节；该小节会作为更新的发布说明。
2. 将更新签名私钥（`go tool mygo keygen` 生成的 `mygo-update.key`，不要提交到仓库）配置为仓库 Secret `MYGO_UPDATER_PRIVATE_KEY`（`gh secret set MYGO_UPDATER_PRIVATE_KEY < mygo-update.key`）；对应公钥已写入 `mygo.json`。
3. 提交改动，打标签 `vX.Y.Z` 并推送该标签。

`.github/workflows/release.yml` 会先校验标签与 `mygo.json` 版本一致，创建草稿 Release，在独立 runner 上构建 macOS / Windows / Linux，把 `updates.github` 改成实际的 `owner/repo`，再运行 `go tool mygo build -platform … -upload`。本地发布可用 `scripts/build-local.sh`（从 origin 或 `MYDB_GITHUB_REPO` 读取仓库并临时改写 `updates.github`，构建后恢复 `mygo.json`）；`scripts/check-version.sh` 检查 `mygo.json`、`main.go` 与 `CHANGELOG.md` 版本一致，CI 中也会运行。配置了 Secret 时会同时上传签名的更新归档、增量包与 `update-<target>.json` 清单，已安装的应用可原地更新；未配置 Secret 时仍会构建并把 `.dmg`、Windows 安装程序、Linux `.tar.gz` / `.deb` / `.rpm` 上传到 Release。最后一个 job 负责发布；`v0.3.0-beta.1` 这类标签会以 `--prerelease --latest=false` 发布。

## 快捷键

在 macOS 上使用 `⌘`，Windows / Linux 上对应 `Ctrl`。

| 快捷键 | 操作 |
| --- | --- |
| `⌘⏎` | 运行当前查询（有选中文本时只运行选中部分） |
| `⌘⇧⏎` | 只运行光标所在的那条 SQL 语句 |
| `⌘T` | 新建 SQL 查询、打开 Redis 命令标签或浏览 MongoDB 集合 |
| `⌘P` | 快速查找标签页、连接、已加载的数据库对象和 SQL 收藏 |
| `⌘⇧T` | 重新打开最近关闭的查询或表 |
| `⌘B` | 显示或隐藏侧边栏，重启后保留选择 |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | 切换到下一个 / 上一个标签，所有平台均使用 Ctrl |
| `⌘O` | 打开 SQL 文件到新标签 |
| `⌘S` / `⌘⇧S` | 保存 / SQL 另存为 |
| `⌘⇧N` | 新建连接 |
| `⌘R` | 刷新当前表数据、Redis 键/键值，或选中连接的数据库结构 |
| `⌘⇧H` | 打开查询历史 |
| `⌘⇧L` | 打开 SQL 收藏库 |
| `⌘K` | 打开命令面板（不在文本输入框中时） |
| `⌘,` | 打开设置 |
| `⌘W` | 关闭当前标签（未保存的 SQL 会先确认）；没有标签时关闭窗口 |
| `⌘C` | 结果表格或 Redis 集合表格获得焦点时复制选中区域（TSV） |
| 右键表格行 | 复制单元格 / 整行，或对 SQL 结果和表数据行使用 **Copy as INSERT / 复制为 INSERT** |
| 双击单元格 / 选中后回车 | 编辑带主键表的单元格；Redis Hash/List/ZSet 可编辑对应的值或分值 |

## 数据与安全

- 即使关闭查询历史，也会在本地保存会话草稿、文件路径和光标位置，请妥善保护配置目录。「最近关闭」列表与打开的标签分开管理，仅保留在内存中。
- 配置目录默认是 `os.UserConfigDir()/mydb`：macOS 为 `~/Library/Application Support/mydb`，Linux 通常为 `~/.config/mydb`，Windows 为 `%AppData%\mydb`。设置环境变量 `MYDB_HOME` 可重定向（便于测试、便携使用或多套配置）。
- `mydb.json`（权限 `0600`）保存连接配置（不含连接密码）、偏好设置、查询历史、收藏和会话标签。SQL 文本以明文保存，请避免在语句中写入密钥或密码。文件损坏时会备份为 `mydb.json.bak` 并继续启动。
- 密码通过 `mygo.Secrets` 存入系统凭据存储。首次连接或编辑已有连接时，密码在后台线程读取，不会阻塞界面。
- 生成打包版本时会使用 `dev.mydb.app` 标识符；`mygo dev` 开发版本与正式版本使用不同的钥匙串服务名。

## 项目结构

```
.
├── main.go                    应用入口：加载配置、设置菜单、创建主窗口
├── mygo.json                  MyGo 应用配置（名称、标识符、版本、更新公钥与发布源）
├── CHANGELOG.md               更新日志；当前版本小节随更新清单一同发布
├── .github/workflows/release.yml  标签驱动的 GitHub 发布：校验版本、构建、上传、发布
├── .github/workflows/ci.yml       格式检查、版本一致性、vet、单元测试、Linux/Windows 交叉编译
├── .github/workflows/live.yml     每周/手动触发的十种服务端数据库容器实机测试
├── scripts/                       check-version.sh 与 build-local.sh 辅助脚本
├── resources/icon.png         应用图标（1024×1024）
├── internal/
│   ├── sqlutil/               SQL 词法拆分与分析：多语句拆分、注释/引号/美元引用、破坏性语句检测
│   ├── database/              数据库访问层
│   │   ├── database.go        Kind/Config/DSN/Open/Inspect/Version，注册所有引擎
│   │   ├── clickhouse.go      ClickHouse 打开连接与结构读取（system.tables/columns、主键）
│   │   ├── sqlserver.go       SQL Server 系统目录读取、类型格式化与 DDL 生成
│   │   ├── oracle.go          Oracle owner/表/列/索引读取与 DDL 生成
│   │   ├── cockroach.go       CockroachDB information_schema 读取、索引解析与 DDL
│   │   ├── create.go          表设计器的 CREATE TABLE 生成与列类型建议
│   │   ├── ddl.go             重命名/清空/删除表、添加/重命名/删除列与索引 DDL 生成
│   │   ├── dump.go            流式 SQL 导出（表、视图、额外对象、分批 INSERT）、进度与取消
│   │   ├── query.go           Execute、Value 显示格式化、多结果集
│   │   ├── inspect.go         SQLite/MySQL/PostgreSQL/ClickHouse 结构读取、生成列与 DDL
│   │   ├── edit.go            分页查询、全量读取、单元格/行编辑、批量事务插入
│   │   ├── redis.go           Redis 会话：键扫描、重命名、类型/TTL、各类型读写、事务式列表删除
│   │   ├── redis_command.go   Redis 命令解析、Do 执行与回复格式化
│   │   ├── mongo.go           MongoDB 会话：库/集合/索引、文档查询分页、插入/替换/删除
│   │   ├── explain.go         SQL 执行计划语句生成（EXPLAIN / EXPLAIN QUERY PLAN）
│   │   ├── clickhouse_live_test.go  需显式启用的 ClickHouse 实机集成测试
│   │   ├── newengines_live_test.go  需显式启用的 SQL Server、Oracle、CockroachDB、TiDB 实机集成测试
│   │   └── live_test.go       需显式启用的 PostgreSQL / MySQL / MariaDB / MongoDB / Redis 实机集成测试
│   ├── tunnel/                SSH 隧道：password/私钥/口令认证、本地转发监听、direct-tcpip
│   ├── xlsx/                  纯 Go 的 .xlsx 读取：zip + XML、共享/内联字符串、首工作表
│   ├── store/                 持久化：连接、历史、设置、会话标签、钥匙串/文件密码存储、config.go 便携配置导入/导出
│   └── app/                   MyGo 原生界面
│       ├── app.go             状态、根视图、命令面板、状态栏、主区域
│       ├── workspace.go       自绘标题栏、共用工具栏、对话框、最近查询
│       ├── engines.go         内嵌数据库图标、类型选择器、欢迎页快捷入口
│       ├── sidebar.go         连接列表与 SQL 数据库结构树
│       ├── tabs.go            标签管理、查询标签与表数据标签
│       ├── query.go           SQL 工具栏、编辑器、结果视图（含 Error 标签、列头排序）、执行/当前语句与取消
│       ├── completion.go      基于 Schema 的 SQL 自动补全（表、别名、列、函数、关键字）
│       ├── tableops.go        表管理对话框与 DDL 执行（重命名、清空、删除、列与索引）
│       ├── dump.go            导出数据库对话框与流式写文件
│       ├── grid.go            虚拟化结果网格、选择、TSV 复制、右键菜单（含 Copy as INSERT）
│       ├── tableview.go       数据工具栏、分页、结构视图、导出/导入菜单
│       ├── files.go           SQL 文件打开、保存、拖放处理、未保存关闭确认
│       ├── importcsv.go       CSV 解析、分隔符识别、列映射与事务导入
│       ├── export.go          CSV / JSON 导出（查询结果与整表）
│       ├── redis_sidebar.go   Redis 键搜索、分页扫描与键列表
│       ├── redis_ui.go        Redis 键标签页、各类型查看/编辑、重命名、TTL、Stream 条目与删除
│       ├── redis_console.go   Redis 命令控制台标签与执行
│       ├── mongo_sidebar.go   MongoDB 数据库选择、集合筛选与列表
│       ├── mongo_ui.go        MongoDB 文档标签、JSON 过滤/分页、增删改、聚合管道与索引管理
│       ├── update.go          软件更新对话框、Markdown 说明、跳过/预发布设置与安装进度
│       ├── update_fetch.go    只读 GitHub Releases 回退检查与语义化版本比较
│       ├── designer.go        新建表对话框：列、主键、类型、校验与执行 DDL
│       ├── settings.go        设置对话框：主题、语言、默认分页、破坏性 SQL 确认、配置导入/导出、更新、数据目录
│       ├── session.go         会话快照、恢复与延迟加载标记
│       ├── dialogs.go         连接对话框（含 SSH 隧道）、单元格编辑、新增行、确认框、历史
│       ├── config_io.go       便携 JSON 配置导入/导出与偏好应用
│       ├── menu.go            应用菜单与语言切换
│       ├── i18n.go            中英文文案
│       └── icons.go           SVG 图标
└── docs/screenshots/          README 与文档使用的无头渲染截图
```

### 设计要点

- **纯 Go 驱动**：SQLite 使用 `modernc.org/sqlite`，MySQL/MariaDB/TiDB 使用 `go-sql-driver/mysql`，PostgreSQL 使用 `pgx/v5/stdlib`，CockroachDB 通过 PostgreSQL 协议使用 `pgx`，SQL Server 使用 `microsoft/go-mssqldb`，Oracle 使用 `sijms/go-ora/v2`，ClickHouse 通过原生协议使用 `ClickHouse/clickhouse-go/v2`，MongoDB 使用 `mongo-go-driver`，Redis 使用 `redis/go-redis/v9`，因此 `GOOS=linux`、`GOOS=windows` 均可直接交叉编译。
- **线程模型**：所有界面状态只在 UI 线程读写；连接、元数据读取、查询、Redis 扫描与写入、导入导出等耗时操作在后台 goroutine 中执行，完成后通过 `Window.Update` 回到 UI 线程更新状态并重绘。测试中可注入同步执行器，使流程确定可复现。
- **结果集保护**：单条 SQL 语句默认最多保留 10,000 行并在界面标记截断；表数据使用 `LIMIT/OFFSET` 分页并有稳定主键排序；整表导出最多读取 100,000 行并提示截断；Redis 集合默认展示前 1,000 项并标记截断。
- **参数化写入与事务**：单元格更新、插入、删除、CSV 批量导入均通过绑定参数执行，不拼接用户输入到 SQL 中；批量导入与删除在事务中完成。表筛选条件与 Redis 键匹配模式按用户输入作为原始条件执行，错误会显示并可重试。
- **Redis 细节**：默认连接单机 Redis（暂不支持 Cluster / Sentinel）；`string` 写入使用 `SET ... KEEPTTL` 保留原有过期时间；重命名使用 `RENAMENX`，目标键已存在时向用户报错而不是覆盖；列表按索引删除时使用事务先标记再 `LREM`，不会误删相同值的其他元素。
- **SQL 导出细节**：通过 `io.Writer` 流式写出，逐表读取结构，只保留可插入的列（跳过生成列/计算列），每 50 行合并为一条 `INSERT`。覆盖表、建表语句内的索引、视图与表数据；不包含存储过程/函数、触发器、序列、属主、授权与注释。ClickHouse 表数据也以它的字面量语法（`unhex`、反斜杠转义）导出。
- **SQL 格式化与建表 DDL**：`sqlutil.Format` 是基于词法分析的排版过程，不会改写字符串、注释或美元引用体；`database.CreateTableSQL` 按引擎生成建表语句，界面与单元测试共用。
- **更新机制**：`mygo.Updater` 读取 `mygo build -upload` 发布的更新清单，按语义化版本比较，并用 `mygo.json` 中的 `updates.publicKey` 校验归档的 Ed25519 签名后再替换应用。界面通过 `UpdateBackend` 接口封装，测试用假后端覆盖检查、更新说明、下载进度、安装失败与重启流程，无需联网。启动时的后台检查只添加状态栏标签和提示，完整对话框按需打开。
- **SSH 隧道**：使用 `golang.org/x/crypto/ssh`，本地随机空闲端口监听并逐连接转发到目标数据库；隧道随数据库会话一起关闭。主机密钥会与 `~/.ssh/known_hosts` 及 `<数据目录>/known_hosts` 校验：首次连接把未知密钥以 `0600` 权限写入应用文件（TOFU），之后密钥不一致会返回 `HostKeyMismatchError` 并列出双方指纹。认证支持密码、OpenSSH 私钥（可加密）以及 `$SSH_AUTH_SOCK` 中 `ssh/agent` 提供的密钥。

## 测试

```sh
go test ./...
go vet ./...
GOOS=linux go build ./...
GOOS=windows go build ./...
```

- `internal/sqlutil`：SQL 拆分/`Spans`、光标所在语句定位（`StatementAt`）与语句分类/破坏性检测。
- `internal/database`：SQLite 端到端集成测试、SQL 导出往返测试（生成列、BLOB、引号/换行/Unicode、只导出结构/只导出数据、索引/触发器、进度与取消、字面量与 `FormatInsert`）、建表 SQL 生成测试、DSN 构造测试、Redis 命令解析/Stream 字段解析单元测试；通过环境变量启用的 PostgreSQL、MySQL、MariaDB、ClickHouse、SQL Server、Oracle、CockroachDB、TiDB、MongoDB、Redis 实机集成测试（覆盖元数据检查、DDL、分页筛选、增删改、批量事务回滚、执行计划、导出（含 PG/MySQL 额外对象）、Mongo 文档过滤/分页/替换/删除/索引/聚合/索引增删、键扫描/重命名、各 Redis 类型读写/Stream 增删、TTL 等）。
- `internal/tunnel`：使用进程内 SSH 测试服务器与 TCP 回显服务验证 password认证、未加密/加密私钥认证、并发转发、关闭清理、目标不可达与各类错误路径。
- `internal/xlsx`：`.xlsx` 解析单元测试（共享字符串、内联/富文本、布尔值、稀疏单元格与空行裁剪、工作表关系定位、损坏文件错误）。
- `internal/store`：配置文件持久化、数据库/SSH 密码与私钥口令不落盘、钥匙串接口、历史裁剪、会话标签持久化、设置持久化、损坏文件备份。
- `internal/app`：使用 MyGo `ui.Tester` 无头驱动真实视图，覆盖连接点击、结构树点击打开表、分页与筛选、列头排序、单元格编辑、新增/删除行、结构视图与 DDL、执行计划（且不实际执行语句）、历史、命令面板、`⌘⏎` 运行、`⌘C` 复制、右键菜单、破坏性语句确认、中英文切换、SQL 文件打开/保存/脏关闭确认、CSV 导入与列映射、Excel 导入与错误提示、设置对话框（主题即时切换、设置持久化、默认分页、关闭破坏性确认后的行为）、Redis 键浏览与各类型编辑、SQL 会话恢复、SSH 校验与错误路径、SSH 隧道实机连接（需 `MYDB_TEST_REDIS`）、Redis 命令控制台（需 `MYDB_TEST_REDIS`）、MongoDB 校验、会话恢复与文档浏览器实机流程（需 `MYDB_TEST_MONGO`）、ClickHouse 连接校验与浏览器界面（需 `MYDB_TEST_CLICKHOUSE`）、运行光标所在语句、复制为 INSERT、SQL 导出对话框/进度/取消及导出文件恢复、多语句部分结果与 Error 标签、更新流程（发现新版本、已是最新、错误与重试、下载进度、安装失败、不可自动安装的版本、重启、自动检查状态栏提示、跳过版本、预发布开关、24 小时节流、持久化关闭、Markdown 说明、只读 GitHub 回退与语义化版本比较）、SQL 格式化（工具栏/快捷键/选区/撤销）、基于 Schema 的 SQL 自动补全（别名、带引号标识符、命名空间、代码片段、弹窗渲染）、表管理（重命名、清空、删除表/视图、添加/重命名/删除列、创建/删除索引及名称自动生成与确认）、查询结果列头排序、表设计器、SSH 主机密钥校验/TOFU/指纹不匹配与 `ssh-agent`、以及 Redis 键重命名与 Stream 编辑、MongoDB 聚合与索引管理实机流程（需 `MYDB_TEST_REDIS` / `MYDB_TEST_MONGO`）、以及 SQL Server / Oracle / CockroachDB / TiDB 连接参数校验与浏览器界面实机流程（分别需 `MYDB_TEST_SQLSERVER`、`MYDB_TEST_ORACLE`、`MYDB_TEST_COCKROACH`、`MYDB_TEST_TIDB`）。

### 实机集成测试（可选）

默认情况下实机测试会被跳过。可用 Docker 启动临时服务（或连接你自己的测试库），再运行：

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

> 实机测试会清空所连接 Redis URL 中指定的数据库（示例为 DB 9），请只指向专用测试实例。`-p 1` 让不同包的测试依次使用同一个 Redis 库，避免互相清空数据。
>
> 上述实机测试已在 PostgreSQL 16、MySQL 8.4、MariaDB 11、ClickHouse 24.8、SQL Server 2022、Oracle Database 23ai Free、CockroachDB（latest）、TiDB 8.5、MongoDB 7.0 与 Redis 7.4 容器实例上运行过（含新引擎的元数据读取、分页、编辑、执行计划、导出与浏览器界面测试）。`.github/workflows/live.yml` 会每周及手动运行同一套十种服务端容器的实机测试；所有新增引擎（协议兼容与专用驱动）由单元测试覆盖，不在实机容器套件中。
>
> 本地一键端到端验证可运行 `scripts/e2e-local.sh`：自动启动并等待全部十种数据库容器，执行 gofmt/vet/版本一致性检查与带全部实机环境变量的完整测试套件，结束后清理容器（`--shots` 同时重新生成截图；`MYDB_E2E_KEEP=1` 可保留容器）。

生成文档截图：

```sh
MYDB_SHOTS=1 MYDB_SHOT_DIR=/tmp/mydb-shots \
MYDB_TEST_REDIS='redis://127.0.0.1:56379/10' \
MYDB_TEST_CLICKHOUSE='clickhouse://testuser:chpw123@127.0.0.1:59000/default' \
go test -p 1 ./internal/app/ -count=1
```

## 已知限制与后续方向

- 支持 SQLite、MySQL、MariaDB、PostgreSQL、CockroachDB、TimescaleDB、Greenplum、SQL Server、Oracle、TiDB、OceanBase、SingleStore、StarRocks、Doris、ClickHouse、Redshift、YugabyteDB、CrateDB、Materialize、RisingWave、Snowflake、Firebird、Trino、Presto、Vertica、SAP HANA、Databricks、Exasol、MonetDB、libSQL、Amazon Athena、Elasticsearch、MongoDB、FerretDB、DocumentDB、Valkey 与 Redis；尚未支持 DuckDB（需要 cgo）、Cassandra、SQLite 加密等其他引擎。
- **Elasticsearch / OpenSearch**：文档表格只展开 `_source` 顶层字段；查询 DSL 以 JSON 文本编辑（暂无可视化查询构建器或聚合编辑器）；Mapping 视图为只读；界面暂未提供索引别名、模板、reindex 与集群管理；以 `.` 开头的系统索引默认隐藏；CLI/MCP 目前只支持列出索引。
- **协议兼容引擎** — Redshift、YugabyteDB、OceanBase、SingleStore、StarRocks、Doris、Greenplum、TimescaleDB、CrateDB、Materialize、RisingWave、Valkey、FerretDB 与 Amazon DocumentDB 通过现有的纯 Go PostgreSQL、MySQL、Redis 与 MongoDB 协议驱动连接。Redshift、Greenplum、CrateDB、Materialize 与 RisingWave 使用 `information_schema` 读取元数据（可能不包含索引、触发器、函数与序列等 PostgreSQL 专属目录信息）；Redshift 不支持二级索引、触发器与序列。YugabyteDB 与 TimescaleDB 沿用 PostgreSQL 元数据；OceanBase、SingleStore、StarRocks 与 Doris 沿用 MySQL 元数据；StarRocks、Doris、CrateDB、Materialize 与 RisingWave 不提供表管理/表设计器 DDL。Valkey 复用 Redis；FerretDB 与 DocumentDB 复用 MongoDB，DocumentDB 默认要求 TLS。实机容器测试仍只覆盖原有的十种服务端容器，新增引擎由单元测试覆盖，不在 `live.yml` 中。
- **专用驱动引擎** — Snowflake（`gosnowflake`）、Firebird（`firebirdsql`）、Trino（`trino-go-client`）、Presto（`prestodb/presto-go-client`）、Vertica（`vertica-sql-go`）、SAP HANA（`SAP/go-hdb`）、Databricks SQL（`databricks-sql-go`）、Exasol（`exasol-driver-go`）、MonetDB（`MonetDB-Go/v2`）、libSQL/Turso（`libsql-client-go`）与 Amazon Athena（`athenadriver`）使用各自的纯 Go 驱动。元数据分别来自 `information_schema`（Snowflake、Trino、Presto、Databricks SQL、Athena）、`v_catalog`（Vertica）、`SYS`（SAP HANA、Exasol）、Firebird 的 `RDB$` 系统表、MonetDB 的 `sys` 系统目录，或 SQLite 的 `sqlite_master` / PRAGMA（libSQL）。表管理/表设计器 DDL 保留给 SQL 编辑器，这些引擎暂未实现用户与服务器活动管理；导出支持已读取的表、视图与数据。libSQL/Turso 连接面向远程 libSQL 服务（连接对话框不提供本地文件 URL）；Presto 客户端仅支持只读查询（SHOW/SELECT/DESCRIBE）；Amazon Athena 需要在 Params 中提供 S3 `outputBucket` 以及 AWS 凭证（或使用环境凭证）。
- **SQL Server**：仅支持 SQL 登录（暂不支持 Windows 集成认证 / Azure AD / Entra），不切分 T-SQL `GO` 批处理，也不展示存储过程返回的多个结果集；导出包含表、视图、索引与数据，但不含外键、触发器、存储过程与序列。
- **Oracle**：仅支持 `go-ora` 的服务名连接（暂不支持 TNS 别名、wallet 与 SYSDBA 模式）；标识符沿用 Oracle 系统目录的大写名称；导出包含表、视图、索引与数据（不含 PL/SQL、触发器、序列与授权）；执行计划依赖 `PLAN_TABLE` 与 `DBMS_XPLAN` 权限。
- **CockroachDB / TiDB**：CockroachDB 导出不包含触发器、函数、序列与属主信息；TiDB 复用 MySQL 结构读取，MySQL 特有但 TiDB 未实现的功能不适用；TiDB 的 `METRICS_SCHEMA` 等系统库会被隐藏。
- ClickHouse 的表数据浏览器为只读：不能编辑单元格、新增行，CSV/Excel 导入也不可用（仍可复制为 INSERT），增删改请使用 SQL 编辑器；ClickHouse 连接不接受额外 URI 参数。
- 表管理覆盖新建表、重命名/清空/删除表、添加/重命名/删除列以及普通列索引的创建/删除；修改列类型/可空性/默认值、主键、调整列顺序、表达式/部分索引与外键编辑仍需使用 SQL。TiDB 不支持重命名列，ClickHouse 的数据跳过索引不通过该对话框管理。SQL 格式化是面向常见语句的排版工具，不是完整方言格式化器，也不会重排依附子句的注释。
- SQL 导出包含表、视图、数据，以及独立索引与触发器（SQLite）、索引/函数/触发器/无归属序列（PostgreSQL）和触发器（MySQL/MariaDB）；不包含 MySQL/MariaDB 存储过程与事件、PostgreSQL 过程与聚合函数/归属序列、属主/授权、注释与跨库引用。导出为流式读取，没有跨表一致性快照，导出期间的并发写入不会被隔离。
- MongoDB 浏览器面向日常文档浏览与 CRUD，以及原始聚合管道和单字段/复合索引增删：表格只展开顶层字段（嵌套值以扩展 JSON 显示），文档在整份 JSON 编辑器中修改，管道以 JSON 文本编辑；暂不支持可视化管道构建器、原始 mongosh 控制台、GridFS、分片/副本集拓扑管理。
- 执行计划以表格展示数据库原始结果（`EXPLAIN QUERY PLAN` 或 `EXPLAIN`、SQL Server `SHOWPLAN_XML`、Oracle `DBMS_XPLAN` 文本）；暂不支持 `EXPLAIN ANALYZE` 或可视化计划树/字段血缘。
- Redis 仅支持单机连接（不支持 Cluster、Sentinel）；Stream 条目可添加和删除（Redis 字段本身不可修改），仅显示前 1,000 条；键列表按每次最多 500 个分批扫描。重命名会保留值与 TTL，并拒绝覆盖已存在的键（`RENAMENX`）。
- SSH 隧道支持密码、OpenSSH 私钥、ssh-agent 以及基于 TOFU 的主机密钥校验；暂不支持 ProxyJump/多级跳板、界面中的严格主机密钥策略、ssh-agent 转发与数据库客户端证书。
- 会话恢复不保存查询结果、Redis 命令输出、表筛选/排序条件与页码（表数据与 MongoDB 文档从第一页、默认 `_id` 排序重新加载）。
- 原地自动更新需要能够写入安装目录的签名发布版本（`mygo.Updater.Enabled()`）：开发版本与包管理器安装的版本（`/opt`、AppImage）只能回退到只读的版本检查，无法自动更新；只有设置中开启预发布后才会收到预发布更新；下载不支持取消，跳过版本只对自动检查生效。
- 结果对比只检查本地筛选后已加载的行。普通值按显示文本比较，区分 SQL `NULL` 和文本，二进制值逐字节比较。暂不支持整库比对或自动同步。按行号匹配时，建议先指定稳定的排序。
- Excel 导入只读取第一个工作表，公式单元格取缓存值（没有缓存值时为空），合并单元格、样式和 Excel 日期序列号按原始值读取；完整日期格式化、`.xls` 旧格式与多工作表选择尚未支持。
- 快捷键暂不支持自定义。查询超时通过驱动请求取消，已完成的写入不会自动回滚。
- 可视化筛选支持一组条件，嵌套逻辑和表达式可写在原始 SQL 筛选框中。
- 二进制单元格在网格中只读展示（十六进制或字节数）；暂不支持在界面中直接编辑 SQL BLOB。
- 查询结果网格为只读；要在表格中编辑数据，请打开对应表的数据标签（需要主键）。
- 可考虑的方向：可视化执行计划、ER 图、修改已有表的对话框、SQL 导出导入、更多数据库引擎、多窗口、AI / MCP 集成。
