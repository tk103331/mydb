#!/usr/bin/env bash
# Starts local Docker test instances (MySQL, PostgreSQL, MongoDB, Redis,
# Elasticsearch) on their standard ports, creates a SQLite test database, and
# seeds all six with the same demo dataset.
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
ES_IMAGE="${MYDB_ES_IMAGE:-docker.elastic.co/elasticsearch/elasticsearch:8.15.3}"

MYSQL=mydb-local-mysql
POSTGRES=mydb-local-postgres
MONGO=mydb-local-mongo
REDIS=mydb-local-redis
ES=mydb-local-es
CONTAINERS=("$MYSQL" "$POSTGRES" "$MONGO" "$REDIS" "$ES")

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
pg_ready() { docker exec "$POSTGRES" pg_isready -U mydb -d mydb_demo >/dev/null 2>&1; }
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

  echo "==> waiting for databases"
  wait_for MySQL 90 mysql_ready
  wait_for PostgreSQL 90 pg_ready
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

  echo "==> seeding MySQL"
  docker exec -i -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot --default-character-set=utf8mb4 < "$SEED_DIR/mysql.sql"

  echo "==> seeding PostgreSQL"
  docker exec -i "$POSTGRES" psql -v ON_ERROR_STOP=1 -q -U mydb -d mydb_demo < "$SEED_DIR/postgres.sql"

  echo "==> seeding MongoDB"
  docker cp "$SEED_DIR/mongo.js" "$MONGO:/tmp/mydb_demo_mongo.js" >/dev/null
  docker exec "$MONGO" mongosh --quiet -u mydb -p "$PW" --authenticationDatabase admin /tmp/mydb_demo_mongo.js

  echo "==> seeding Redis"
  grep -v '^[[:space:]]*#' "$SEED_DIR/redis.txt" | docker exec -i "$REDIS" redis-cli -a "$PW" --no-auth-warning >/dev/null

  echo "==> seeding Elasticsearch"
  curl -fsS -X DELETE http://127.0.0.1:9200/users >/dev/null 2>&1 || true
  curl -fsS -X DELETE http://127.0.0.1:9200/orders >/dev/null 2>&1 || true
  curl -fsS -X PUT http://127.0.0.1:9200/users -H 'Content-Type: application/json' \
    --data-binary @"$SEED_DIR/es_users_mapping.json" >/dev/null
  curl -fsS -X PUT http://127.0.0.1:9200/orders -H 'Content-Type: application/json' \
    --data-binary @"$SEED_DIR/es_orders_mapping.json" >/dev/null
  local out
  out=$(curl -fsS -X POST 'http://127.0.0.1:9200/_bulk?refresh=true' \
    -H 'Content-Type: application/x-ndjson' --data-binary @"$SEED_DIR/es_users.ndjson")
  case "$out" in *'"errors":true'*) echo "Elasticsearch users bulk failed: $out" >&2; exit 1;; esac
  out=$(curl -fsS -X POST 'http://127.0.0.1:9200/_bulk?refresh=true' \
    -H 'Content-Type: application/x-ndjson' --data-binary @"$SEED_DIR/es_orders.ndjson")
  case "$out" in *'"errors":true'*) echo "Elasticsearch orders bulk failed: $out" >&2; exit 1;; esac
  echo "    Elasticsearch seeded"
}

show_status() {
  docker_ok
  echo "==> instances"
  docker ps --filter 'name=mydb-local-' --format '    {{.Names}}  {{.Status}}  {{.Ports}}'

  if [ -f "$SQLITE_DB" ]; then
    echo "==> SQLite: users=$(sqlite3 "$SQLITE_DB" 'SELECT COUNT(*) FROM users') orders=$(sqlite3 "$SQLITE_DB" 'SELECT COUNT(*) FROM orders')"
  else
    echo "==> SQLite: file not created yet ($SQLITE_DB)"
  fi
  if running "$MYSQL"; then
    echo "==> MySQL: users=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.users') orders=$(docker exec -e MYSQL_PWD="$PW" "$MYSQL" mysql -uroot -N -e 'SELECT COUNT(*) FROM mydb_demo.orders')"
  fi
  if running "$POSTGRES"; then
    echo "==> PostgreSQL: users=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc 'SELECT COUNT(*) FROM users') orders=$(docker exec "$POSTGRES" psql -U mydb -d mydb_demo -tAc 'SELECT COUNT(*) FROM orders')"
  fi
  if running "$MONGO"; then
    echo "==> MongoDB: $(docker exec "$MONGO" mongosh --quiet -u mydb -p "$PW" --authenticationDatabase admin --eval 'const d=db.getSiblingDB("mydb_demo"); print("users="+d.users.countDocuments()+" orders="+d.orders.countDocuments())')"
  fi
  if running "$REDIS"; then
    echo "==> Redis: keys=$(docker exec "$REDIS" redis-cli -a "$PW" --no-auth-warning DBSIZE)"
  fi
  if running "$ES"; then
    echo "==> Elasticsearch: users=$(curl -fsS http://127.0.0.1:9200/users/_count 2>/dev/null | sed -E 's/.*"count":([0-9]+).*/\1/') orders=$(curl -fsS http://127.0.0.1:9200/orders/_count 2>/dev/null | sed -E 's/.*"count":([0-9]+).*/\1/')"
  fi

  cat <<INFO

==> connection info (MyDB)
    SQLite        file  $SQLITE_DB
    MySQL         127.0.0.1:3306  user=mydb  password=$PW  database=mydb_demo
    PostgreSQL    127.0.0.1:5432  user=mydb  password=$PW  database=mydb_demo
    MongoDB       127.0.0.1:27017 user=mydb  password=$PW  database=mydb_demo  authSource=admin
    Redis         127.0.0.1:6379  password=$PW  database=0
    Elasticsearch http://127.0.0.1:9200  (no auth)  indices: users, orders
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
