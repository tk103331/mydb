# MyDB 本地测试数据

由 `scripts/local-test-db.sh` 创建，Docker 实例使用标准端口，数据可以直接用 MyDB 打开测试。

## 快速使用

```sh
./scripts/local-test-db.sh start     # 启动容器并重新生成/导入全部测试数据
./scripts/local-test-db.sh seed      # 只重新导入测试数据
./scripts/local-test-db.sh status    # 查看实例状态、行数和连接信息
./scripts/local-test-db.sh stop      # 停止容器（保留容器内数据）
./scripts/local-test-db.sh down      # 删除测试容器
./scripts/local-test-db.sh reset     # 删除容器并重新启动、导入数据
```

默认密码可以通过环境变量 `MYDB_LOCAL_PASSWORD` 修改。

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

- SQL 数据库和 MongoDB：`users` 10 条、`orders` 15 条；SQL 额外创建 `active_users` 视图。
- Elasticsearch：`users` 索引 10 条文档、`orders` 索引 15 条文档，包含 mapping。
- Redis：字符串、Hash、List、Set、Sorted Set、Stream 和带 TTL 的示例键。
- 所有种子文件位于 `local-test-data/seed/`。
