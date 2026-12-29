#!/usr/bin/env bash
# Starts local Docker test instances (MySQL, MariaDB, PostgreSQL, ClickHouse,
# CockroachDB, TiDB, SQL Server, Oracle, MongoDB, Redis, Elasticsearch) on
# local ports, creates a SQLite test database, and seeds them with the demo
# dataset.
#
#   scripts/local-test-db.sh            # start containers + seed
#   scripts/local-test-db.sh seed       # re-seed existing containers
#   scripts/local-test-db.sh status     # show counts and connection info
#   scripts/local-test-db.sh stop       # stop containers (keep their data)
#   scripts/local-test-db.sh down       # remove containers
#   scripts/local-test-db.sh reset      # remove containers and re-create/seed
set -euo pipefail
cd "$(dirname "$0")/.."

ROOT="$(pwd)"
DATA_DIR="${MYDB_LOCAL_DATA:-$ROOT/local-test-data}"
SEED_DIR="$DATA_DIR/seed"
SQLITE_DIR="$DATA_DIR/sqlite"
SQLITE_DB="$SQLITE_DIR/mydb_demo.db"
PW="${MYDB_LOCAL_PASSWORD:-mydb_test_pw}"
MSSQL_PW="${MYDB_LOCAL_MSSQL_PASSWORD:-Mydb_Local1!}"
ORACLE_PW="${MYDB_LOCAL_ORACLE_PASSWORD:-Mydb_Local1}"
ES_IMAGE="${MYDB_ES_IMAGE:-docker.elastic.co/elasticsearch/elasticsearch:8.15.3}"

MYSQL=mydb-local-mysql
MARIADB=mydb-local-mariadb
POSTGRES=mydb-local-postgres
CLICKHOUSE=mydb-local-clickhouse
COCKROACH=mydb-local-cockroach
TIDB=mydb-local-tidb
MSSQL=mydb-local-mssql
ORACLE=mydb-local-oracle
MONGO=mydb-local-mongo
REDIS=mydb-local-redis
ES=mydb-local-es
CONTAINERS=("$MYSQL" "$MARIADB" "$POSTGRES" "$CLICKHOUSE" "$COCKROACH" "$TIDB" "$MSSQL" "$ORACLE" "$MONGO" "$REDIS" "$ES")

usage() { sed -n '2,12p' "$0"; }

docker_ok() {
  if ! docker info >/dev/null 2>&1; then
    echo "Docker is not running or not reachable" >&2
    exit 1
  fi
}

exists() { docker ps -a --format '{{.Names}}' | grep -qx "$1"; }
running() { docker ps --format '{{.Names}}' | grep -qx "$1"; }

ensure_running() {
  local name="$1"; shift
  if running "$name"; then return 0; fi
  if exists "$name"; then
    echo "==> starting existing container $name"
    docker start "$name" >/dev/null
    return 0
  fi
  echo "==> creating container $name"
  docker run -d --name "$name" "$@" >/dev/null
}

wait_for() {
  local label="$1" tries="${2:-90}" fn="$3"
  local i
  for ((i=1; i<=tries; i++)); do
    if "$fn" >/dev/null 2>&1; then
      echo "    $label ready"
      return 0
    fi
    sleep 2
  done
  echo "error: $label did not become ready" >&2
  return 1
}

mysql_ready() { docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -e 'SELECT 1' >/dev/null 2>&1; }
mariadb_ready() { docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb-admin ping -h 127.0.0.1 -uroot >/dev/null 2>&1; }
pg_ready() { docker exec "$POSTGRES" pg_isready -U mydb -d mydb_demo >/dev/null 2>&1; }
clickhouse_ready() { docker exec "$CLICKHOUSE" clickhouse-client --user mydb --password "$PW" -q 'SELECT 1' >/dev/null 2>&1; }
cockroach_ready() { docker exec "$COCKROACH" cockroach sql --insecure --host=127.0.0.1:26257 -e 'SELECT 1' >/dev/null 2>&1; }
tidb_ready() { (exec 3<>/dev/tcp/127.0.0.1/4000) >/dev/null 2>&1; }
mssql_ready() { docker exec "$MSSQL" /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "$MSSQL_PW" -C -Q 'SELECT 1' >/dev/null 2>&1; }
oracle_ready() { docker logs "$ORACLE" 2>&1 | grep -F "DATABASE IS READY TO USE" >/dev/null; }
mongo_ready() { docker exec "$MONGO" mongosh --quiet -u mydb -p "$PW" --authenticationDatabase admin --eval 'db.runCommand({ping:1}).ok' >/dev/null 2>&1; }
redis_ready() { docker exec "$REDIS" redis-cli -a "$PW" --no-auth-warning ping >/dev/null 2>&1; }
es_ready() { curl -fsS --max-time 3 http://127.0.0.1:9200/_cluster/health >/dev/null 2>&1; }

start_containers() {
  docker_ok
  [ -d "$SEED_DIR" ] || { echo "missing seed directory: $SEED_DIR" >&2; exit 1; }
  ensure_running "$MYSQL" -e MYSQL_ROOT_PASSWORD="$PW" -e MYSQL_DATABASE=mydb_demo \
    -e MYSQL_USER=mydb -e MYSQL_PASSWORD="$PW" -p 3306:3306 mysql:8.4
  ensure_running "$POSTGRES" -e POSTGRES_USER=mydb -e POSTGRES_PASSWORD="$PW" \
    -e POSTGRES_DB=mydb_demo -p 5432:5432 postgres:16-alpine
  ensure_running "$MONGO" -e MONGO_INITDB_ROOT_USERNAME=mydb \
    -e MONGO_INITDB_ROOT_PASSWORD="$PW" -e MONGO_INITDB_DATABASE=mydb_demo \
    -p 27017:27017 mongo:7
  ensure_running "$REDIS" -p 6379:6379 redis:7.4-alpine redis-server --appendonly yes --requirepass "$PW"
  ensure_running "$ES" -e discovery.type=single-node -e xpack.security.enabled=false \
    -e xpack.security.enrollment.enabled=false -e 'ES_JAVA_OPTS=-Xms512m -Xmx512m' \
    -p 9200:9200 -p 9300:9300 "$ES_IMAGE"
  ensure_running "$MARIADB" -e MARIADB_ROOT_PASSWORD="$PW" -e MARIADB_DATABASE=mydb_demo \
    -e MARIADB_USER=mydb -e MARIADB_PASSWORD="$PW" -p 3307:3306 mariadb:11
  ensure_running "$CLICKHOUSE" -e CLICKHOUSE_USER=mydb -e CLICKHOUSE_PASSWORD="$PW" \
    -e CLICKHOUSE_DB=mydb_demo -p 8123:8123 -p 9000:9000 clickhouse/clickhouse-server:24.8
  ensure_running "$COCKROACH" -p 26257:26257 -p 8080:8080 \
    cockroachdb/cockroach:latest start-single-node --insecure --listen-addr=:26257 --http-addr=:8080
  ensure_running "$TIDB" -p 4000:4000 pingcap/tidb:v8.5.0 --store=unistore
  ensure_running "$MSSQL" -e ACCEPT_EULA=Y -e "MSSQL_SA_PASSWORD=$MSSQL_PW" \
    -e MSSQL_PID=Developer -p 1433:1433 mcr.microsoft.com/mssql/server:2022-latest
  ensure_running "$ORACLE" -e "ORACLE_PASSWORD=$ORACLE_PW" -e APP_USER=mydb \
    -e "APP_USER_PASSWORD=$ORACLE_PW" -p 1521:1521 gvenzl/oracle-free:23-slim-faststart

  echo "==> waiting for databases"
  wait_for MySQL 90 mysql_ready
  wait_for MariaDB 90 mariadb_ready
  wait_for PostgreSQL 90 pg_ready
  wait_for ClickHouse 90 clickhouse_ready
  wait_for CockroachDB 90 cockroach_ready
  wait_for TiDB 90 tidb_ready
  wait_for SQLServer 120 mssql_ready
  wait_for Oracle 180 oracle_ready
  wait_for MongoDB 90 mongo_ready
  wait_for Redis 60 redis_ready
  wait_for Elasticsearch 120 es_ready
}

seed_all() {
  docker_ok
  for c in "$CONTAINERS"; do
    if ! running "$c"; then
      echo "error: container $c is not running (run: $0 start)" >&2
      exit 1
    fi
  done

  echo "==> seeding SQLite  $SQLITE_DB"
  mkdir -p "$SQLITE_DIR"
  rm -f "$SQLITE_DB"
  sqlite3 "$SQLITE_DB" < "$SEED_DIR/sqlite.sql"
  sqlite3 "$SQLITE_DB" < "$SEED_DIR/extras_sqlite.sql"

  echo "==> seeding MySQL"
  docker exec -i -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot --default-character-set=utf8mb4 < "$SEED_DIR/mysql.sql"
  docker exec -i -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot --default-character-set=utf8mb4 < "$SEED_DIR/extras_mysql.sql"

  echo "==> seeding MariaDB"
  docker exec -i -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot --default-character-set=utf8mb4 < "$SEED_DIR/mysql.sql"
  docker exec -i -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot --default-character-set=utf8mb4 < "$SEED_DIR/extras_mysql.sql"

  echo "==> seeding PostgreSQL"
  docker exec -i "$POSTGRES" psql -v ON_ERROR_STOP=1 -q -U mydb -d mydb_demo < "$SEED_DIR/postgres.sql"
  docker exec -i "$POSTGRES" psql -v ON_ERROR_STOP=1 -q -U mydb -d mydb_demo < "$SEED_DIR/extras_postgres.sql"

  echo "==> seeding ClickHouse"
  docker exec "$CLICKHOUSE" clickhouse-client --user mydb --password "$PW" -q 'DROP DATABASE IF EXISTS mydb_demo'
  docker exec -i "$CLICKHOUSE" clickhouse-client --user mydb --password "$PW" --multiquery < "$SEED_DIR/clickhouse_demo.sql"

  echo "==> seeding CockroachDB"
  docker exec "$COCKROACH" cockroach sql --insecure --host=127.0.0.1:26257 -d defaultdb -e 'CREATE DATABASE IF NOT EXISTS mydb_demo' >/dev/null
  docker exec -i "$COCKROACH" cockroach sql --insecure --host=127.0.0.1:26257 -d mydb_demo < "$SEED_DIR/cockroach_demo.sql"

  echo "==> seeding TiDB"
  docker exec -i "$MYSQL" mysql -h host.docker.internal -P 4000 -uroot --default-character-set=utf8mb4 -e 'DROP DATABASE IF EXISTS mydb_demo; CREATE DATABASE mydb_demo'
  docker exec -i "$MYSQL" mysql -h host.docker.internal -P 4000 -uroot --default-character-set=utf8mb4 < "$SEED_DIR/mysql.sql"
  docker exec -i "$MYSQL" mysql -h host.docker.internal -P 4000 -uroot --default-character-set=utf8mb4 < "$SEED_DIR/tidb_demo.sql"

  echo "==> seeding SQL Server"
  docker exec "$MSSQL" /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "$MSSQL_PW" -C -b -Q "IF DB_ID(N'mydb_demo') IS NULL CREATE DATABASE mydb_demo" >/dev/null
  docker exec "$MSSQL" /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "$MSSQL_PW" -C -b -d mydb_demo -Q "IF OBJECT_ID('dbo.order_summary','V') IS NOT NULL DROP VIEW dbo.order_summary; IF OBJECT_ID('dbo.product_catalog','V') IS NOT NULL DROP VIEW dbo.product_catalog; IF OBJECT_ID('dbo.active_users','V') IS NOT NULL DROP VIEW dbo.active_users; IF OBJECT_ID('dbo.orders','U') IS NOT NULL DROP TABLE dbo.orders; IF OBJECT_ID('dbo.products','U') IS NOT NULL DROP TABLE dbo.products; IF OBJECT_ID('dbo.users','U') IS NOT NULL DROP TABLE dbo.users" >/dev/null
  docker cp "$SEED_DIR/sqlserver_demo.sql" "$MSSQL:/tmp/mydb_sqlserver_demo.sql" >/dev/null
  docker exec "$MSSQL" /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "$MSSQL_PW" -C -b -d mydb_demo -i /tmp/mydb_sqlserver_demo.sql >/dev/null

  echo "==> seeding Oracle"
  docker cp "$SEED_DIR/oracle_demo.sql" "$ORACLE:/tmp/mydb_oracle_demo.sql" >/dev/null
  docker exec "$ORACLE" bash -c 'sqlplus -s "mydb/$APP_USER_PASSWORD@//localhost:1521/FREEPDB1" <<'"'"'SQLEOF'"'"'
WHENEVER SQLERROR CONTINUE
DROP VIEW active_users;
DROP VIEW product_catalog;
DROP VIEW order_summary;
DROP TABLE products CASCADE CONSTRAINTS;
DROP TABLE orders CASCADE CONSTRAINTS;
DROP TABLE users CASCADE CONSTRAINTS;
EXIT
SQLEOF' >/dev/null
  docker exec "$ORACLE" bash -c 'sqlplus -s "mydb/$APP_USER_PASSWORD@//localhost:1521/FREEPDB1" @/tmp/mydb_oracle_demo.sql' >/dev/null

  echo "==> seeding MongoDB"
  docker cp "$SEED_DIR/mongo.js" "$MONGO:/tmp/mydb_demo_mongo.js" >/dev/null
  docker exec "$MONGO" mongosh --quiet -u mydb -p "$PW" --authenticationDatabase admin /tmp/mydb_demo_mongo.js
  docker cp "$SEED_DIR/extras_mongo.js" "$MONGO:/tmp/mydb_extras_mongo.js" >/dev/null
  docker exec "$MONGO" mongosh --quiet -u mydb -p "$PW" --authenticationDatabase admin /tmp/mydb_extras_mongo.js

  echo "==> seeding Redis"
  grep -v '^[[:space:]]*#' "$SEED_DIR/redis.txt" | docker exec -i "$REDIS" redis-cli -a "$PW" --no-auth-warning >/dev/null
  grep -v '^[[:space:]]*#' "$SEED_DIR/extras_redis.txt" | docker exec -i "$REDIS" redis-cli -a "$PW" --no-auth-warning >/dev/null

  echo "==> seeding Elasticsearch"
  curl -fsS -X DELETE http://127.0.0.1:9200/users >/dev/null 2>&1 || true
  curl -fsS -X DELETE http://127.0.0.1:9200/orders >/dev/null 2>&1 || true
  curl -fsS -X DELETE http://127.0.0.1:9200/products >/dev/null 2>&1 || true
  curl -fsS -X PUT http://127.0.0.1:9200/users -H 'Content-Type: application/json' \
    --data-binary @"$SEED_DIR/es_users_mapping.json" >/dev/null
  curl -fsS -X PUT http://127.0.0.1:9200/orders -H 'Content-Type: application/json' \
    --data-binary @"$SEED_DIR/es_orders_mapping.json" >/dev/null
  curl -fsS -X PUT http://127.0.0.1:9200/products -H 'Content-Type: application/json' \
    --data-binary @"$SEED_DIR/es_products_mapping.json" >/dev/null
  local out
  out=$(curl -fsS -X POST 'http://127.0.0.1:9200/_bulk?refresh=true' \
    -H 'Content-Type: application/x-ndjson' --data-binary @"$SEED_DIR/es_users.ndjson")
  case "$out" in *'"errors":true'*) echo "Elasticsearch users bulk failed: $out" >&2; exit 1;; esac
  out=$(curl -fsS -X POST 'http://127.0.0.1:9200/_bulk?refresh=true' \
    -H 'Content-Type: application/x-ndjson' --data-binary @"$SEED_DIR/es_orders.ndjson")
  case "$out" in *'"errors":true'*) echo "Elasticsearch orders bulk failed: $out" >&2; exit 1;; esac
  out=$(curl -fsS -X POST 'http://127.0.0.1:9200/_bulk?refresh=true' \
    -H 'Content-Type: application/x-ndjson' --data-binary @"$SEED_DIR/es_products.ndjson")
  case "$out" in *'"errors":true'*) echo "Elasticsearch products bulk failed: $out" >&2; exit 1;; esac
  echo "    Elasticsearch seeded"
}

show_status() {
  docker_ok
  echo "==> instances"
  docker ps --filter 'name=mydb-local-' --format '    {{.Names}}  {{.Status}}  {{.Ports}}'

  if [ -f "$SQLITE_DB" ]; then
    echo "==> SQLite: users=$(sqlite3 "$SQLITE_DB" 'SELECT COUNT(*) FROM users') orders=$(sqlite3 "$SQLITE_DB" 'SELECT COUNT(*) FROM orders') products=$(sqlite3 "$SQLITE_DB" 'SELECT COUNT(*) FROM products') views=$(sqlite3 "$SQLITE_DB" "SELECT COUNT(*) FROM sqlite_master WHERE type='view'") triggers=$(sqlite3 "$SQLITE_DB" "SELECT COUNT(*) FROM sqlite_master WHERE type='trigger'")"
  else
    echo "==> SQLite: file not created yet ($SQLITE_DB)"
  fi
  if running "$MYSQL"; then
    echo "==> MySQL: users=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.users') orders=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.orders') products=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.products') views=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e "SELECT COUNT(*) FROM information_schema.views WHERE table_schema='mydb_demo'") routines=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e "SELECT COUNT(*) FROM information_schema.routines WHERE routine_schema='mydb_demo'") triggers=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e "SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema='mydb_demo'") events=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e "SELECT COUNT(*) FROM information_schema.events WHERE event_schema='mydb_demo'")"
  fi
  if running "$MARIADB"; then
    echo "==> MariaDB: users=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.users') orders=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.orders') products=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.products') views=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e "SELECT COUNT(*) FROM information_schema.views WHERE table_schema='mydb_demo'") routines=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e "SELECT COUNT(*) FROM information_schema.routines WHERE routine_schema='mydb_demo'") triggers=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e "SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema='mydb_demo'") events=$(docker exec -e MYSQL_PWD="$PW" "$MARIADB" mariadb -uroot -N -e "SELECT COUNT(*) FROM information_schema.events WHERE event_schema='mydb_demo'")"
  fi
  if running "$POSTGRES"; then
    echo "==> PostgreSQL: users=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc 'SELECT COUNT(*) FROM users') orders=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc 'SELECT COUNT(*) FROM orders') products=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc 'SELECT COUNT(*) FROM products') views=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc "SELECT COUNT(*) FROM information_schema.views WHERE table_schema='public'") routines=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc "SELECT COUNT(*) FROM information_schema.routines WHERE routine_schema='public'") triggers=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc "SELECT COUNT(*) FROM information_schema.triggers WHERE trigger_schema='public'") sequences=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc "SELECT COUNT(*) FROM information_schema.sequences WHERE sequence_schema='public'")"
  fi
  if running "$CLICKHOUSE"; then
    echo "==> ClickHouse: $(docker exec "$CLICKHOUSE" clickhouse-client --user mydb --password "$PW" -q "SELECT concat('users=', toString((SELECT count() FROM mydb_demo.users)), ' orders=', toString((SELECT count() FROM mydb_demo.orders)), ' products=', toString((SELECT count() FROM mydb_demo.products)))")"
  fi
  if running "$COCKROACH"; then
    echo "==> CockroachDB: users=$(docker exec "$COCKROACH" cockroach sql --insecure --host=127.0.0.1:26257 -d mydb_demo --format=tsv -e 'SELECT count(*) FROM users' 2>/dev/null | tail -1) orders=$(docker exec "$COCKROACH" cockroach sql --insecure --host=127.0.0.1:26257 -d mydb_demo --format=tsv -e 'SELECT count(*) FROM orders' 2>/dev/null | tail -1) products=$(docker exec "$COCKROACH" cockroach sql --insecure --host=127.0.0.1:26257 -d mydb_demo --format=tsv -e 'SELECT count(*) FROM products' 2>/dev/null | tail -1)"
  fi
  if running "$TIDB"; then
    echo "==> TiDB: users=$(docker exec -i "$MYSQL" mysql -h host.docker.internal -P 4000 -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.users' 2>/dev/null | tail -1) orders=$(docker exec -i "$MYSQL" mysql -h host.docker.internal -P 4000 -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.orders' 2>/dev/null | tail -1) products=$(docker exec -i "$MYSQL" mysql -h host.docker.internal -P 4000 -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.products' 2>/dev/null | tail -1)"
  fi
  if running "$MSSQL"; then
    echo "==> SQLServer: $(docker exec "$MSSQL" /opt/mssql-tools18/bin/sqlcmd -S localhost -U sa -P "$MSSQL_PW" -C -b -h -1 -W -d mydb_demo -Q "SET NOCOUNT ON; SELECT CONCAT('users=', (SELECT COUNT(*) FROM users), ' orders=', (SELECT COUNT(*) FROM orders), ' products=', (SELECT COUNT(*) FROM products))" 2>/dev/null | tr -d '\r' | sed '/^$/d')"
  fi
  if running "$ORACLE"; then
    echo "==> Oracle: $(docker exec "$ORACLE" bash -c 'sqlplus -s "mydb/$APP_USER_PASSWORD@//localhost:1521/FREEPDB1" <<'"'"'SQLEOF'"'"'
SET HEADING OFF FEEDBACK OFF PAGESIZE 0 VERIFY OFF
SELECT '"'"'users='"'"'||(SELECT COUNT(*) FROM users)||'"'"' orders='"'"'||(SELECT COUNT(*) FROM orders)||'"'"' products='"'"'||(SELECT COUNT(*) FROM products) FROM dual;
EXIT
SQLEOF' 2>/dev/null | tr -d '\r' | sed '/^$/d' | tail -1)"
  fi
  if running "$MONGO"; then
    echo "==> MongoDB: $(docker exec "$MONGO" mongosh --quiet -u mydb -p "$PW" --authenticationDatabase admin --eval 'const d=db.getSiblingDB("mydb_demo"); print("users="+d.users.countDocuments()+" orders="+d.orders.countDocuments()+" products="+d.products.countDocuments()+" reviews="+d.reviews.countDocuments())')"
  fi
  if running "$REDIS"; then
    echo "==> Redis: keys=$(docker exec "$REDIS" redis-cli -a "$PW" --no-auth-warning DBSIZE)"
  fi
  if running "$ES"; then
    echo "==> Elasticsearch: users=$(curl -fsS http://127.0.0.1:9200/users/_count 2>/dev/null | sed -E 's/.*"count":([0-9]+).*/\1/') orders=$(curl -fsS http://127.0.0.1:9200/orders/_count 2>/dev/null | sed -E 's/.*"count":([0-9]+).*/\1/') products=$(curl -fsS http://127.0.0.1:9200/products/_count 2>/dev/null | sed -E 's/.*"count":([0-9]+).*/\1/')"
  fi

  cat <<INFO

==> connection info (MyDB)
    SQLite        file  $SQLITE_DB
    MySQL         127.0.0.1:3306  user=mydb  password=$PW  database=mydb_demo
    MariaDB       127.0.0.1:3307  user=mydb  password=$PW  database=mydb_demo
    PostgreSQL    127.0.0.1:5432  user=mydb  password=$PW  database=mydb_demo
    ClickHouse    127.0.0.1:9000  user=mydb  password=$PW  database=mydb_demo  (HTTP 8123)
    CockroachDB   127.0.0.1:26257 user=root  (insecure)  database=mydb_demo  (console 8080)
    TiDB          127.0.0.1:4000  user=root  (no password)  database=mydb_demo
    SQL Server    127.0.0.1:1433  user=sa  password=$MSSQL_PW  database=mydb_demo
    Oracle        127.0.0.1:1521  user=mydb  password=$ORACLE_PW  service=FREEPDB1  schema=MYDB
    MongoDB       127.0.0.1:27017 user=mydb  password=$PW  database=mydb_demo  authSource=admin
    Redis         127.0.0.1:6379  password=$PW  database=0
    Elasticsearch http://127.0.0.1:9200  (no auth)  indices: users, orders, products
INFO
}

stop_containers() {
  docker_ok
  for c in "${CONTAINERS[@]}"; do
    if exists "$c"; then docker stop "$c" >/dev/null; echo "stopped $c"; fi
  done
}

down_containers() {
  docker_ok
  for c in "${CONTAINERS[@]}"; do
    if exists "$c"; then docker rm -f "$c" >/dev/null; echo "removed $c"; fi
  done
}

cmd="${1:-start}"
case "$cmd" in
  start)
    start_containers
    seed_all
    show_status
    ;;
  seed)
    seed_all
    show_status
    ;;
  status)
    show_status
    ;;
  stop)
    stop_containers
    ;;
  down)
    down_containers
    ;;
  reset)
    down_containers
    rm -f "$SQLITE_DB"
    start_containers
    seed_all
    show_status
    ;;
  -h|--help)
    usage
    ;;
  *)
    echo "unknown command: $cmd" >&2
    usage >&2
    exit 2
    ;;
esac
