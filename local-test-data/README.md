# MyDB 本地测试数据

由 `scripts/local-test-db.sh` 创建，SQLite 使用本地文件，其余数据库运行在 Docker 本地端口上，数据可以直接用 MyDB 打开测试。

## 快速使用

```sh
./scripts/local-test-db.sh start     # 启动容器并重新生成/导入全部测试数据
./scripts/local-test-db.sh seed      # 只重新导入测试数据
./scripts/local-test-db.sh status    # 查看实例状态、行数和连接信息
./scripts/local-test-db.sh stop      # 停止容器（保留容器内数据）
./scripts/local-test-db.sh down      # 删除测试容器
./scripts/local-test-db.sh reset     # 删除容器并重新启动、导入数据
```

默认密码可以通过环境变量 `MYDB_LOCAL_PASSWORD` 修改；SQL Server 和 Oracle 的密码可分别通过 `MYDB_LOCAL_MSSQL_PASSWORD`、`MYDB_LOCAL_ORACLE_PASSWORD` 覆盖。

## 连接信息

| 数据库 | 地址 | 用户 | 密码 | 数据库/文件 |
|---|---|---|---|---|
| SQLite | 本地文件 | - | - | `local-test-data/sqlite/mydb_demo.db` |
| MySQL | `127.0.0.1:3306` | `mydb` | `mydb_test_pw` | `mydb_demo` |
| PostgreSQL | `127.0.0.1:5432` | `mydb` | `mydb_test_pw` | `mydb_demo` |
| MongoDB | `127.0.0.1:27017` | `mydb` | `mydb_test_pw` | `mydb_demo`（authSource=`admin`） |
| Redis | `127.0.0.1:6379` | - | `mydb_test_pw` | DB `0` |
| Elasticsearch | `http://127.0.0.1:9200` | 无认证 | - | 索引 `users`、`orders` |

## 数据集

- SQL 数据库和 MongoDB：`users` 10 条、`orders` 15 条、`products` 8 条；SQL 额外创建 `active_users`、`product_catalog`、`order_summary` 视图。
- SQL 例程/对象：SQLite 创建 `trg_orders_audit` 触发器；MySQL 创建 `fn_user_order_total` 函数、`sp_user_stats` 存储过程、`trg_orders_audit` 触发器与 `ev_purge_audit` 事件；PostgreSQL 创建 `fn_user_order_total` 函数、`sp_log_audit` 存储过程、`trg_orders_audit` 触发器与 `seq_audit_log` 序列。
- MongoDB：额外提供 `products` 8 条和 `reviews` 6 条文档及索引。
- Elasticsearch：`users` 10 条、`orders` 15 条、`products` 8 条文档，均包含 mapping。
- Redis：字符串、Hash、List、Set、Sorted Set、Stream、带 TTL 示例键，以及 `cache:homepage`、`user:1:preferences`、`products:featured`、`tags:active`、`metrics:orders:by_status`、`audit:events` 等扩展键。
- 所有种子文件位于 `local-test-data/seed/`（主数据与 `extras_*` 扩展数据分开，`seed` 时依次导入）。

## 扩展数据库实例

脚本同时管理以下扩展实例（均已导入 `users=10`、`orders=15`、`products=8` 及对应视图，供 UI 测试）：

| 数据库 | 地址/端口 | 用户 | 密码 / 说明 | 数据库/文件 |
|---|---|---|---|---|
| MariaDB | `127.0.0.1:3307` | `mydb` / `root` | `mydb_test_pw` | `mydb_demo`（含例程/触发器/事件） |
| ClickHouse | `127.0.0.1:9000`（HTTP `8123`） | `mydb` | `mydb_test_pw` | `mydb_demo`（只读数据浏览） |
| CockroachDB | `127.0.0.1:26257`（控制台 `8080`） | `root` | 无密码（insecure） | `mydb_demo` |
| TiDB | `127.0.0.1:4000` | `root` | 无密码 | `mydb_demo` |
| SQL Server | `127.0.0.1:1433` | `sa` | `Mydb_Local1!` | `mydb_demo`（`dbo`） |
| Oracle | `127.0.0.1:1521` | `mydb` | `Mydb_Local1` | `FREEPDB1`（Schema `MYDB`） |

对应种子文件：`seed/clickhouse_demo.sql`、`seed/cockroach_demo.sql`、`seed/sqlserver_demo.sql`、`seed/oracle_demo.sql`、`seed/tidb_demo.sql`；MariaDB 复用 `mysql.sql` 与 `extras_mysql.sql`。
