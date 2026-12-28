#!/usr/bin/env bash
# Runs MyDB's local end-to-end verification: starts throwaway database
# containers for every supported server engine, runs the full test suite
# (including all opt-in live integration and live browser-UI tests), and
# removes the containers afterwards.
#
#   scripts/e2e-local.sh            # run all tests
#   scripts/e2e-local.sh --shots    # also regenerate screenshots (MYDB_SHOTS=1)
#   MYDB_E2E_KEEP=1 scripts/e2e-local.sh   # keep containers for inspection
set -euo pipefail
cd "$(dirname "$0")/.."

SHOTS=0
for arg in "$@"; do
  case "$arg" in
    --shots) SHOTS=1 ;;
    -h|--help)
      sed -n '2,12p' "$0"
      exit 0
      ;;
    *) echo "unknown flag: $arg" >&2; exit 2 ;;
  esac
done

if ! docker info >/dev/null 2>&1; then
  echo "==> starting OrbStack"
  orb start
  for i in $(seq 1 30); do
    docker info >/dev/null 2>&1 && break
    sleep 2
  done
fi

CONTAINERS=(
  mydb-pg-test mydb-mysql-test mydb-mariadb-test mydb-mongo-test mydb-redis-test
  mydb-clickhouse-test mydb-cockroach-test mydb-tidb-test mydb-mssql-test mydb-oracle-test
)
cleanup() {
  if [ "${MYDB_E2E_KEEP:-0}" != "1" ]; then
    echo "==> removing test containers"
    docker rm -f "${CONTAINERS[@]}" >/dev/null 2>&1 || true
  else
    echo "==> keeping containers (MYDB_E2E_KEEP=1)"
  fi
}
trap cleanup EXIT

echo "==> removing old test containers"
docker rm -f "${CONTAINERS[@]}" >/dev/null 2>&1 || true

# Fixed passwords for the throwaway test containers. They match the values
# used by the documented live-test commands in the README.
PG_PW="testpw"
MSSQL_PW='Mydb_Test1!'
ORACLE_PW='Mydb_Test1'
MSSQL_URL_PW="$(python3 -c 'import urllib.parse;print(urllib.parse.quote("Mydb_Test1!",safe=""))')"

echo "==> starting containers"
docker run -d --name mydb-pg-test -e POSTGRES_PASSWORD="$PG_PW" -e POSTGRES_USER=testuser -e POSTGRES_DB=testdb -p 55432:5432 postgres:16-alpine >/dev/null
docker run -d --name mydb-mysql-test -e MYSQL_ROOT_PASSWORD=testpw -e MYSQL_DATABASE=testdb -p 53306:3306 mysql:8.4 >/dev/null
docker run -d --name mydb-mariadb-test -e MARIADB_ROOT_PASSWORD=testpw -e MARIADB_DATABASE=testdb -p 53307:3306 mariadb:11 >/dev/null
docker run -d --name mydb-mongo-test -p 57017:27017 mongo:7 >/dev/null
docker run -d --name mydb-redis-test -p 56379:6379 redis:7.4-alpine >/dev/null
docker run -d --name mydb-clickhouse-test -e CLICKHOUSE_USER=testuser -e CLICKHOUSE_PASSWORD=chpw123 -e CLICKHOUSE_DB=default -p 59000:9000 -p 58123:8123 clickhouse/clickhouse-server:24.8 >/dev/null
docker run -d --name mydb-cockroach-test -p 26257:26257 -p 58089:8080 cockroachdb/cockroach:latest start-single-node --insecure --listen-addr=:26257 --http-addr=:8080 >/dev/null
docker run -d --name mydb-tidb-test -p 54000:4000 pingcap/tidb:v8.5.0 --store=unistore >/dev/null
docker run -d --name mydb-mssql-test -e ACCEPT_EULA=Y -e "MSSQL_SA_PASSWORD=$MSSQL_PW" -e MSSQL_PID=Developer -p 51433:1433 mcr.microsoft.com/mssql/server:2022-latest >/dev/null
docker run -d --name mydb-oracle-test -e "ORACLE_PASSWORD=$ORACLE_PW" -e APP_USER=testuser -e "APP_USER_PASSWORD=$ORACLE_PW" -p 51521:1521 gvenzl/oracle-free:23-slim-faststart >/dev/null

wait_cmd() {
  local name="$1"; shift
  for i in $(seq 1 90); do
    if "$@" >/dev/null 2>&1; then
      echo "    $name ready"
      return 0
    fi
    sleep 2
  done
  echo "error: $name did not become ready" >&2
  docker logs "$name" 2>&1 | tail -30 || true
  return 1
}
wait_log() {
  local name="$1" pattern="$2"
  for i in $(seq 1 120); do
    # Read the entire log. With pipefail, grep -q can otherwise cause Docker
    # to exit with SIGPIPE after a successful match on a busy server.
    if docker logs "$name" 2>&1 | grep -F "$pattern" >/dev/null; then
      echo "    $name ready"
      return 0
    fi
    sleep 2
  done
  echo "error: $name did not become ready" >&2
  docker logs "$name" 2>&1 | tail -30 || true
  return 1
}

echo "==> waiting for databases"
wait_cmd mydb-pg-test docker exec mydb-pg-test pg_isready -U testuser -d testdb
wait_cmd mydb-mysql-test docker exec mydb-mysql-test mysqladmin ping -h 127.0.0.1 -uroot -ptestpw
wait_cmd mydb-mariadb-test docker exec mydb-mariadb-test mariadb-admin ping -h 127.0.0.1 -uroot -ptestpw
wait_cmd mydb-mongo-test docker exec mydb-mongo-test mongosh --quiet --eval 'db.runCommand({ping:1}).ok'
wait_cmd mydb-redis-test docker exec mydb-redis-test redis-cli ping
wait_cmd mydb-clickhouse-test docker exec mydb-clickhouse-test clickhouse-client --user testuser --password chpw123 -q 'SELECT 1'
wait_cmd mydb-cockroach-test docker exec mydb-cockroach-test cockroach sql --insecure --host=127.0.0.1:26257 -e 'SELECT 1'
wait_cmd mydb-tidb-test bash -c 'exec 3<>/dev/tcp/127.0.0.1/54000'
wait_log mydb-mssql-test "SQL Server is now ready for client connections"
wait_log mydb-oracle-test "DATABASE IS READY TO USE"
# TiDB's SQL layer can accept TCP a moment before it answers queries.
sleep 3

export MYDB_TEST_POSTGRES="postgres://testuser:${PG_PW}@127.0.0.1:55432/testdb?sslmode=disable"
export MYDB_TEST_MYSQL="mysql://root:${PG_PW}@127.0.0.1:53306/testdb"
export MYDB_TEST_MARIADB="mysql://root:${PG_PW}@127.0.0.1:53307/testdb"
export MYDB_TEST_MONGO="mongodb://127.0.0.1:57017/testdb"
export MYDB_TEST_REDIS="redis://127.0.0.1:56379/9"
export MYDB_TEST_CLICKHOUSE="clickhouse://testuser:chpw123@127.0.0.1:59000/default"
export MYDB_TEST_COCKROACH="postgres://root@127.0.0.1:26257/defaultdb?sslmode=disable"
export MYDB_TEST_TIDB="mysql://root@127.0.0.1:54000/?sslmode=disable"
export MYDB_TEST_SQLSERVER="sqlserver://sa:${MSSQL_URL_PW}@127.0.0.1:51433/master?sslmode=disable"
export MYDB_TEST_ORACLE="oracle://testuser:${ORACLE_PW}@127.0.0.1:51521/FREEPDB1?sslmode=disable"
if [ "$SHOTS" = "1" ]; then
  export MYDB_SHOTS=1
  export MYDB_SHOT_DIR="${MYDB_SHOT_DIR:-/tmp/mydb-shots}"
fi

echo "==> checking formatting and vet"
unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "error: these files need gofmt:" >&2
  echo "$unformatted" >&2
  exit 1
fi
go vet ./...
./scripts/check-version.sh

echo "==> running full test suite (live integration + browser UI)"
go test -p 1 -count=1 ./...

echo "==> local end-to-end verification passed"
