// Package database connects to SQLite, MySQL-family, PostgreSQL-family,
// ClickHouse, SQL Server, Oracle, MongoDB and Redis databases and exposes what
// a database client needs: metadata inspection, script execution, paged table
// reads and row editing. All drivers are pure Go, so the app builds without
// cgo.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	_ "github.com/MonetDB/MonetDB-Go/v2"
	_ "github.com/SAP/go-hdb/driver"
	_ "github.com/databricks/databricks-sql-go"
	_ "github.com/exasol/exasol-driver-go"
	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "github.com/microsoft/go-mssqldb"
	_ "github.com/nakagami/firebirdsql"
	_ "github.com/prestodb/presto-go-client/presto"
	go_ora "github.com/sijms/go-ora/v2"
	_ "github.com/trinodb/trino-go-client/trino"
	_ "github.com/tursodatabase/libsql-client-go/libsql"
	_ "github.com/uber/athenadriver/go"
	_ "github.com/vertica/vertica-sql-go"
	_ "modernc.org/sqlite"

	"mydb/internal/sqlutil"
)

// Kind is a database engine.
type Kind string

const (
	SQLite        Kind = "sqlite"
	MySQL         Kind = "mysql"
	MariaDB       Kind = "mariadb"
	Postgres      Kind = "postgres"
	CockroachDB   Kind = "cockroachdb"
	TimescaleDB   Kind = "timescaledb"
	Greenplum     Kind = "greenplum"
	SQLServer     Kind = "sqlserver"
	Oracle        Kind = "oracle"
	TiDB          Kind = "tidb"
	OceanBase     Kind = "oceanbase"
	SingleStore   Kind = "singlestore"
	StarRocks     Kind = "starrocks"
	Doris         Kind = "doris"
	ClickHouse    Kind = "clickhouse"
	Redshift      Kind = "redshift"
	YugabyteDB    Kind = "yugabytedb"
	CrateDB       Kind = "cratedb"
	Materialize   Kind = "materialize"
	RisingWave    Kind = "risingwave"
	Snowflake     Kind = "snowflake"
	Firebird      Kind = "firebird"
	Trino         Kind = "trino"
	Vertica       Kind = "vertica"
	HANA          Kind = "hana"
	Databricks    Kind = "databricks"
	Exasol        Kind = "exasol"
	MonetDB       Kind = "monetdb"
	LibSQL        Kind = "libsql"
	Presto        Kind = "presto"
	Athena        Kind = "athena"
	Elasticsearch Kind = "elasticsearch"
	MongoDB       Kind = "mongodb"
	FerretDB      Kind = "ferretdb"
	DocumentDB    Kind = "documentdb"
	Valkey        Kind = "valkey"
	Redis         Kind = "redis"
)

// IsRedisKind reports whether k speaks the Redis RESP protocol.
func IsRedisKind(k Kind) bool { return k == Redis || k == Valkey }

// IsMongoKind reports whether k speaks the MongoDB wire protocol.
func IsMongoKind(k Kind) bool { return k == MongoDB || k == FerretDB || k == DocumentDB }

// AllKinds lists the engines in the order the UI offers them.
var AllKinds = []Kind{SQLite, MySQL, MariaDB, Postgres, CockroachDB, TimescaleDB, Greenplum, SQLServer, Oracle, TiDB, OceanBase, SingleStore, StarRocks, Doris, ClickHouse, Redshift, YugabyteDB, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, HANA, Databricks, Exasol, MonetDB, LibSQL, Athena, Elasticsearch, MongoDB, FerretDB, DocumentDB, Valkey, Redis}

// ParseKind maps a stored string to a Kind, defaulting to SQLite.
func ParseKind(s string) Kind {
	switch Kind(strings.ToLower(strings.TrimSpace(s))) {
	case MySQL:
		return MySQL
	case MariaDB:
		return MariaDB
	case Postgres, "postgresql", "pg", "pgsql":
		return Postgres
	case ClickHouse, "ch":
		return ClickHouse
	case SQLServer, "mssql", "sql server", "microsoft sql server":
		return SQLServer
	case Oracle, "ora", "oracledb":
		return Oracle
	case CockroachDB, "cockroach", "crdb":
		return CockroachDB
	case TiDB:
		return TiDB
	case TimescaleDB, "timescale":
		return TimescaleDB
	case Greenplum, "gp":
		return Greenplum
	case StarRocks, "sr":
		return StarRocks
	case Doris, "apache doris":
		return Doris
	case CrateDB, "crate":
		return CrateDB
	case Materialize:
		return Materialize
	case RisingWave, "rw":
		return RisingWave
	case FerretDB:
		return FerretDB
	case DocumentDB, "docdb", "aws documentdb":
		return DocumentDB
	case Valkey:
		return Valkey
	case Snowflake, "sf":
		return Snowflake
	case Firebird, "fb":
		return Firebird
	case Trino:
		return Trino
	case Presto, "prestodb":
		return Presto
	case Vertica:
		return Vertica
	case HANA, "sap hana", "saphana", "ha":
		return HANA
	case Databricks, "databricks sql":
		return Databricks
	case Exasol, "exa":
		return Exasol
	case MonetDB, "monet":
		return MonetDB
	case LibSQL, "turso", "sqld":
		return LibSQL
	case Athena, "aws athena", "amazon athena":
		return Athena
	case Elasticsearch, "es", "elastic", "opensearch":
		return Elasticsearch
	case Redshift, "rs":
		return Redshift
	case YugabyteDB, "yugabyte", "yb":
		return YugabyteDB
	case OceanBase, "ob":
		return OceanBase
	case SingleStore, "memsql":
		return SingleStore
	case MongoDB, "mongo":
		return MongoDB
	case Redis:
		return Redis
	default:
		return SQLite
	}
}

// ParseKnownKind maps an engine name or common alias to a Kind and reports
// whether the name is recognized. Unlike ParseKind it never falls back to
// SQLite for unknown input.
func ParseKnownKind(raw string) (Kind, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "", false
	}
	for _, k := range AllKinds {
		if s == string(k) || s == strings.ToLower(k.Label()) {
			return k, true
		}
	}
	switch s {
	case "postgresql", "pg", "pgsql":
		return Postgres, true
	case "ch":
		return ClickHouse, true
	case "mssql", "sql server", "microsoft sql server":
		return SQLServer, true
	case "ora", "oracledb":
		return Oracle, true
	case "cockroach", "crdb":
		return CockroachDB, true
	case "timescale":
		return TimescaleDB, true
	case "gp":
		return Greenplum, true
	case "sr":
		return StarRocks, true
	case "apache doris":
		return Doris, true
	case "crate":
		return CrateDB, true
	case "rw":
		return RisingWave, true
	case "docdb", "aws documentdb":
		return DocumentDB, true
	case "sf":
		return Snowflake, true
	case "fb":
		return Firebird, true
	case "prestodb":
		return Presto, true
	case "sap hana", "saphana", "ha":
		return HANA, true
	case "databricks sql":
		return Databricks, true
	case "exa":
		return Exasol, true
	case "monet":
		return MonetDB, true
	case "turso", "sqld":
		return LibSQL, true
	case "aws athena", "amazon athena":
		return Athena, true
	case "es", "elastic", "opensearch":
		return Elasticsearch, true
	case "rs":
		return Redshift, true
	case "yugabyte", "yb":
		return YugabyteDB, true
	case "ob":
		return OceanBase, true
	case "memsql":
		return SingleStore, true
	case "mongo":
		return MongoDB, true
	}
	return "", false
}

// Label is the engine's display name.
func (k Kind) Label() string {
	switch k {
	case MySQL:
		return "MySQL"
	case MariaDB:
		return "MariaDB"
	case Postgres:
		return "PostgreSQL"
	case ClickHouse:
		return "ClickHouse"
	case SQLServer:
		return "SQL Server"
	case Oracle:
		return "Oracle"
	case CockroachDB:
		return "CockroachDB"
	case TiDB:
		return "TiDB"
	case TimescaleDB:
		return "TimescaleDB"
	case Greenplum:
		return "Greenplum"
	case StarRocks:
		return "StarRocks"
	case Doris:
		return "Doris"
	case CrateDB:
		return "CrateDB"
	case Materialize:
		return "Materialize"
	case RisingWave:
		return "RisingWave"
	case FerretDB:
		return "FerretDB"
	case DocumentDB:
		return "DocumentDB"
	case Valkey:
		return "Valkey"
	case Snowflake:
		return "Snowflake"
	case Firebird:
		return "Firebird"
	case Trino:
		return "Trino"
	case Presto:
		return "Presto"
	case Vertica:
		return "Vertica"
	case HANA:
		return "SAP HANA"
	case Databricks:
		return "Databricks"
	case Athena:
		return "Amazon Athena"
	case Elasticsearch:
		return "Elasticsearch"
	case Exasol:
		return "Exasol"
	case MonetDB:
		return "MonetDB"
	case LibSQL:
		return "libSQL"
	case Redshift:
		return "Redshift"
	case YugabyteDB:
		return "YugabyteDB"
	case OceanBase:
		return "OceanBase"
	case SingleStore:
		return "SingleStore"
	case MongoDB:
		return "MongoDB"
	case Redis:
		return "Redis"
	default:
		return "SQLite"
	}
}

// Short is a compact engine name for badges.
func (k Kind) Short() string {
	switch k {
	case MySQL:
		return "MY"
	case MariaDB:
		return "MA"
	case Postgres:
		return "PG"
	case ClickHouse:
		return "CH"
	case SQLServer:
		return "MS"
	case Oracle:
		return "OR"
	case CockroachDB:
		return "CR"
	case TiDB:
		return "TI"
	case TimescaleDB:
		return "TS"
	case Greenplum:
		return "GP"
	case StarRocks:
		return "SR"
	case Doris:
		return "DR"
	case CrateDB:
		return "CD"
	case Materialize:
		return "MZ"
	case RisingWave:
		return "RW"
	case FerretDB:
		return "FD"
	case DocumentDB:
		return "DD"
	case Valkey:
		return "VK"
	case Snowflake:
		return "SF"
	case Firebird:
		return "FB"
	case Trino:
		return "TR"
	case Presto:
		return "PR"
	case Vertica:
		return "VE"
	case HANA:
		return "HA"
	case Databricks:
		return "DB"
	case Athena:
		return "AT"
	case Elasticsearch:
		return "ES"
	case Exasol:
		return "EX"
	case MonetDB:
		return "MD"
	case LibSQL:
		return "LS"
	case Redshift:
		return "RS"
	case YugabyteDB:
		return "YB"
	case OceanBase:
		return "OB"
	case SingleStore:
		return "SS"
	case MongoDB:
		return "MO"
	case Redis:
		return "RD"
	default:
		return "SQ"
	}
}

// DefaultPort is the engine's usual TCP port.
func (k Kind) DefaultPort() int {
	switch k {
	case MySQL, MariaDB:
		return 3306
	case Postgres:
		return 5432
	case ClickHouse:
		return 9000
	case SQLServer:
		return 1433
	case Oracle:
		return 1521
	case CockroachDB:
		return 26257
	case TiDB:
		return 4000
	case TimescaleDB, Greenplum, CrateDB:
		return 5432
	case StarRocks, Doris:
		return 9030
	case Materialize:
		return 6875
	case RisingWave:
		return 4566
	case FerretDB, DocumentDB:
		return 27017
	case Valkey:
		return 6379
	case Snowflake, Databricks:
		return 443
	case Firebird:
		return 3050
	case Trino, Presto:
		return 8080
	case Athena:
		return 443
	case Elasticsearch:
		return 9200
	case Vertica:
		return 5433
	case HANA:
		return 30015
	case Exasol:
		return 8563
	case MonetDB:
		return 50000
	case LibSQL:
		return 443
	case Redshift:
		return 5439
	case YugabyteDB:
		return 5433
	case OceanBase:
		return 2881
	case SingleStore:
		return 3306
	case MongoDB:
		return 27017
	case Redis:
		return 6379
	default:
		return 0
	}
}

// Dialect is the SQL lexer for the engine.
func (k Kind) Dialect() sqlutil.Dialect {
	switch k {
	case SQLServer:
		return sqlutil.TSQL
	case MySQL, MariaDB, ClickHouse, TiDB, OceanBase, SingleStore, StarRocks, Doris, Databricks:
		return sqlutil.MySQL
	case Postgres, Oracle, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, HANA, Exasol, MonetDB, Athena:
		return sqlutil.Postgres
	case LibSQL:
		return sqlutil.SQLite
	default:
		return sqlutil.SQLite
	}
}

// DefaultSSLMode is the engine's default transport security mode.
func (k Kind) DefaultSSLMode() string {
	if k == MySQL || k == MariaDB || k == TiDB || k == OceanBase || k == SingleStore || k == StarRocks || k == Doris {
		return "preferred"
	}
	if k == DocumentDB || k == Snowflake || k == Databricks || k == Exasol || k == LibSQL || k == Athena {
		return "require"
	}
	return "disable"
}

// SSLModes lists the transport modes the connection dialog offers.
func (k Kind) SSLModes() []string {
	switch k {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris:
		return []string{"preferred", "disable", "require", "skip-verify"}
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave:
		return []string{"disable", "prefer", "require", "verify-ca", "verify-full"}
	case SQLServer:
		return []string{"disable", "require", "verify-full"}
	case Oracle:
		return []string{"disable", "require", "verify-full"}
	case ClickHouse, MongoDB, FerretDB, DocumentDB, Redis, Valkey:
		return []string{"disable", "require", "skip-verify"}
	case Snowflake, Databricks:
		return []string{"require"}
	case Firebird:
		return []string{"disable"}
	case Trino:
		return []string{"disable", "require", "verify-ca", "verify-full", "skip-verify"}
	case Presto:
		return []string{"disable", "require"}
	case Athena:
		return []string{"require"}
	case Elasticsearch:
		return []string{"disable", "require", "verify-full", "skip-verify"}
	case Vertica:
		return []string{"disable", "prefer", "require", "verify-full", "skip-verify"}
	case HANA:
		return []string{"disable", "require", "verify-full"}
	case Exasol:
		return []string{"disable", "require", "verify-full"}
	case MonetDB:
		return []string{"disable"}
	case LibSQL:
		return []string{"require", "disable"}
	}
	return nil
}

// Placeholder is the engine's n-th (1-based) bind parameter marker.
func (k Kind) Placeholder(n int) string {
	switch k {
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave:
		return fmt.Sprintf("$%d", n)
	case SQLServer:
		return fmt.Sprintf("@p%d", n)
	case Oracle:
		return fmt.Sprintf(":%d", n)
	}
	return "?"
}

// QuoteIdent quotes an identifier for the engine.
func (k Kind) QuoteIdent(name string) string {
	return sqlutil.IdentQuote(name, k.Dialect())
}

// QuoteQualified quotes a namespace and table name for use in SQL. SQLite
// ignores the namespace unless it is present and not "main".
func (k Kind) QuoteQualified(namespace, table string) string {
	if k == SQLite || k == LibSQL || k == Firebird {
		if namespace == "" || namespace == "main" {
			return k.QuoteIdent(table)
		}
		return k.QuoteIdent(namespace) + "." + k.QuoteIdent(table)
	}
	if namespace == "" {
		return k.QuoteIdent(table)
	}
	return k.QuoteIdent(namespace) + "." + k.QuoteIdent(table)
}

// Config describes one database connection.
type Config struct {
	Kind     Kind
	File     string // SQLite database file, or ":memory:"
	Host     string
	Port     int
	User     string
	Password string
	Database string
	SSLMode  string
	Params   string // extra "key=value&..." query parameters
}

func (c Config) normalized() Config {
	c.Kind = ParseKind(string(c.Kind))
	if c.Kind == SQLite {
		c.File = strings.TrimSpace(c.File)
		return c
	}
	c.Host = strings.TrimSpace(c.Host)
	if c.Host == "" {
		c.Host = "127.0.0.1"
	}
	if c.Port == 0 {
		c.Port = c.Kind.DefaultPort()
	}
	c.User = strings.TrimSpace(c.User)
	c.Database = strings.TrimSpace(c.Database)
	if IsRedisKind(c.Kind) || IsMongoKind(c.Kind) || c.Kind == ClickHouse {
		c.SSLMode = strings.TrimSpace(strings.ToLower(c.SSLMode))
		if c.SSLMode == "" {
			c.SSLMode = c.Kind.DefaultSSLMode()
		}
		if IsMongoKind(c.Kind) || c.Kind == ClickHouse {
			c.Params = strings.TrimPrefix(strings.TrimSpace(c.Params), "?")
		}
		if c.Kind == ClickHouse {
			if c.User == "" {
				c.User = "default"
			}
			if c.Database == "" {
				c.Database = "default"
			}
		}
		return c
	}
	switch {
	case c.Database == "" && (c.Kind == Postgres || c.Kind == TimescaleDB || c.Kind == Greenplum):
		c.Database = "postgres"
	case c.Database == "" && c.Kind == CockroachDB:
		c.Database = "defaultdb"
	case c.Database == "" && c.Kind == Redshift:
		c.Database = "dev"
	case c.Database == "" && c.Kind == YugabyteDB:
		c.Database = "yugabyte"
	case c.Database == "" && c.Kind == CrateDB:
		c.Database = "doc"
	case c.Database == "" && c.Kind == Materialize:
		c.Database = "materialize"
	case c.Database == "" && c.Kind == RisingWave:
		c.Database = "dev"
	case c.Database == "" && c.Kind == Athena:
		c.Database = "default"
	case c.Database == "" && c.Kind == SQLServer:
		c.Database = "master"
	case c.Database == "" && c.Kind == Oracle:
		c.Database = "FREEPDB1"
	}
	c.SSLMode = strings.TrimSpace(strings.ToLower(c.SSLMode))
	if c.SSLMode == "" {
		c.SSLMode = c.Kind.DefaultSSLMode()
	}
	c.Params = strings.TrimPrefix(strings.TrimSpace(c.Params), "?")
	return c
}

// ParseParams parses "key=value&other=value" into a map.
func ParseParams(s string) map[string]string {
	out := map[string]string{}
	s = strings.TrimPrefix(strings.TrimSpace(s), "?")
	if s == "" {
		return out
	}
	for _, kv := range strings.Split(s, "&") {
		if kv == "" {
			continue
		}
		k, v, _ := strings.Cut(kv, "=")
		if k != "" {
			out[k] = v
		}
	}
	return out
}

// DSN returns the driver name and data source name for cfg.
func DSN(cfg Config) (driver, dsn string, err error) {
	cfg = cfg.normalized()
	switch cfg.Kind {
	case SQLite:
		if cfg.File == "" {
			return "", "", errors.New("database file is required")
		}
		if cfg.File == ":memory:" {
			return "sqlite", "file::memory:?_pragma=busy_timeout(5000)", nil
		}
		abs, err := filepath.Abs(cfg.File)
		if err != nil {
			return "", "", err
		}
		q := url.Values{}
		q.Set("_pragma", "busy_timeout(5000)")
		for k, v := range ParseParams(cfg.Params) {
			q.Set(k, v)
		}
		p := filepath.ToSlash(abs)
		if runtime.GOOS == "windows" && !strings.HasPrefix(p, "/") {
			// file:///C:/dir/app.db is the URI form Windows SQLite expects.
			p = "/" + p
		}
		u := url.URL{Scheme: "file", Path: p, RawQuery: q.Encode()}
		return "sqlite", u.String(), nil
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris:
		mc := mysql.NewConfig()
		mc.User = cfg.User
		mc.Passwd = cfg.Password
		mc.Net = "tcp"
		mc.Addr = net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port))
		mc.DBName = cfg.Database
		mc.ParseTime = true
		mc.Loc = time.Local
		mc.Timeout = 10 * time.Second
		mc.Params = ParseParams(cfg.Params)
		if _, ok := mc.Params["charset"]; !ok {
			mc.Params["charset"] = "utf8mb4"
		}
		switch cfg.SSLMode {
		case "disable":
			mc.TLSConfig = "false"
		case "require", "verify-ca", "verify-full":
			mc.TLSConfig = "true"
		case "skip-verify":
			mc.TLSConfig = "skip-verify"
		default:
			mc.TLSConfig = "preferred"
		}
		return "mysql", mc.FormatDSN(), nil
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave:
		u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port)), Path: "/" + cfg.Database}
		if cfg.User != "" {
			u.User = url.UserPassword(cfg.User, cfg.Password)
		}
		q := url.Values{}
		switch cfg.SSLMode {
		case "disable", "allow", "prefer", "require", "verify-ca", "verify-full":
			q.Set("sslmode", cfg.SSLMode)
		default:
			q.Set("sslmode", "disable")
		}
		q.Set("connect_timeout", "10")
		for k, v := range ParseParams(cfg.Params) {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
		return "pgx", u.String(), nil
	case SQLServer:
		u := url.URL{Scheme: "sqlserver", Host: net.JoinHostPort(cfg.Host, fmt.Sprint(cfg.Port))}
		if cfg.User != "" {
			u.User = url.UserPassword(cfg.User, cfg.Password)
		}
		q := url.Values{}
		if cfg.Database != "" {
			q.Set("database", cfg.Database)
		}
		switch cfg.SSLMode {
		case "disable":
			q.Set("encrypt", "disable")
		case "require":
			q.Set("encrypt", "true")
			q.Set("TrustServerCertificate", "true")
		case "verify-full":
			q.Set("encrypt", "true")
			q.Set("TrustServerCertificate", "false")
		default:
			q.Set("encrypt", "disable")
		}
		q.Set("dial timeout", "10")
		for k, v := range ParseParams(cfg.Params) {
			q.Set(k, v)
		}
		u.RawQuery = q.Encode()
		return "sqlserver", u.String(), nil
	case Snowflake:
		return snowflakeDSN(cfg)
	case Firebird:
		return firebirdDSN(cfg)
	case Trino:
		return trinoDSN(cfg)
	case Vertica:
		return verticaDSN(cfg)
	case HANA:
		return hanaDSN(cfg)
	case Databricks:
		return databricksDSN(cfg)
	case Presto:
		return prestoDSN(cfg)
	case Athena:
		return athenaDSN(cfg)
	case Exasol:
		return exasolDSN(cfg)
	case MonetDB:
		return monetDBDSN(cfg)
	case LibSQL:
		return libsqlDSN(cfg)
	case Oracle:
		opts := map[string]string{}
		for k, v := range ParseParams(cfg.Params) {
			opts[k] = v
		}
		switch cfg.SSLMode {
		case "require":
			opts["SSL"] = "true"
			opts["SSL VERIFY"] = "false"
		case "verify-full":
			opts["SSL"] = "true"
			opts["SSL VERIFY"] = "true"
		default:
			opts["SSL"] = "false"
		}
		return "oracle", go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.Database, cfg.User, cfg.Password, opts), nil
	}
	return "", "", fmt.Errorf("%s does not use a SQL DSN", cfg.Kind.Label())
}

// Session is a live connection to one database server or file.
type Session struct {
	memoryDSN string
	cfg       Config
	kind      Kind
	db        *sql.DB
	mu        sync.Mutex // serializes writes on SQLite, whose single file likes one writer
}

var memoryID atomic.Uint64

// Open connects to cfg and verifies the connection with a ping.
func Open(ctx context.Context, cfg Config) (*Session, error) {
	cfg = cfg.normalized()
	if cfg.Kind == SQLite {
		if cfg.File == "" {
			return nil, errors.New("database file is required")
		}
	}
	if cfg.Kind == ClickHouse {
		return openClickHouse(ctx, cfg)
	}
	driver, dsn, err := DSN(cfg)
	if err != nil {
		return nil, err
	}
	memoryDSN := ""
	if cfg.Kind == SQLite && cfg.File == ":memory:" {
		dsn = fmt.Sprintf("file:mydb_%d?mode=memory&cache=shared&_pragma=busy_timeout(5000)", memoryID.Add(1))
		memoryDSN = dsn
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		return nil, err
	}
	if cfg.Kind == SQLite {
		// One connection keeps :memory: databases alive and avoids write
		// contention between pooled connections on a single file.
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(4)
		db.SetMaxIdleConns(2)
		db.SetConnMaxIdleTime(5 * time.Minute)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, connectionError(cfg, err)
	}
	return &Session{cfg: cfg, kind: cfg.Kind, db: db, memoryDSN: memoryDSN}, nil
}

// connectionError adds a hint to common network failures, keeping the
// driver's message intact.
func connectionError(cfg Config, err error) error {
	if cfg.Kind == SQLite {
		return err
	}
	msg := err.Error()
	lower := strings.ToLower(msg)
	switch {
	case strings.Contains(lower, "connection refused"):
		return fmt.Errorf("%w (is %s running at %s:%d?)", err, cfg.Kind.Label(), cfg.Host, cfg.Port)
	case strings.Contains(lower, "no such host"):
		return fmt.Errorf("%w (host %q was not found)", err, cfg.Host)
	case strings.Contains(lower, "i/o timeout"), strings.Contains(lower, "context deadline exceeded"), strings.Contains(lower, "timeout"):
		return fmt.Errorf("%w (timed out reaching %s:%d)", err, cfg.Host, cfg.Port)
	}
	return err
}

// Kind returns the engine of the session.
func (s *Session) Kind() Kind { return s.kind }

// Config returns the normalized configuration of the session.
func (s *Session) Config() Config { return s.cfg }

// DB exposes the underlying pool for tests and advanced callers.
func (s *Session) DB() *sql.DB { return s.db }

// Close closes the session's connection pool.
func (s *Session) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Ping verifies that the server still answers.
func (s *Session) Ping(ctx context.Context) error {
	if s == nil || s.db == nil {
		return errors.New("not connected")
	}
	return s.db.PingContext(ctx)
}

// Version asks the server for its version string.
func (s *Session) Version(ctx context.Context) string {
	var q, prefix string
	switch s.kind {
	case SQLite:
		q, prefix = "SELECT sqlite_version()", "SQLite "
	case LibSQL:
		q, prefix = "SELECT sqlite_version()", "libSQL "
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, StarRocks, Doris:
		q, prefix = "SELECT VERSION()", ""
	case ClickHouse:
		q, prefix = "SELECT version()", "ClickHouse "
	case Postgres:
		q, prefix = "SHOW server_version", "PostgreSQL "
	case YugabyteDB, Redshift, TimescaleDB, Greenplum, CrateDB, Materialize, RisingWave:
		q, prefix = "SELECT version()", string(s.kind.Label())+" "
	case Snowflake:
		q, prefix = "SELECT CURRENT_VERSION()", "Snowflake "
	case Firebird:
		q, prefix = "SELECT rdb$get_context('SYSTEM','ENGINE_VERSION') FROM rdb$database", "Firebird "
	case Trino:
		q, prefix = "SELECT node_version FROM system.runtime.nodes LIMIT 1", "Trino "
	case Vertica:
		q, prefix = "SELECT version()", ""
	case HANA:
		q, prefix = "SELECT VERSION FROM SYS.M_DATABASE", "SAP HANA "
	case Databricks:
		q, prefix = "SELECT version()", "Databricks "
	case Presto, Athena:
		q, prefix = "SELECT version()", string(s.kind.Label())+" "
	case Exasol:
		q, prefix = "SELECT PARAM_VALUE FROM SYS.EXA_PARAMETERS WHERE PARAM_NAME = 'databaseProductVersion'", "Exasol "
	case MonetDB:
		q, prefix = "SELECT sys.getversion()", "MonetDB "
	case CockroachDB:
		q, prefix = "SELECT version()", ""
	case SQLServer:
		q, prefix = "SELECT 'SQL Server ' + CAST(SERVERPROPERTY('ProductVersion') AS NVARCHAR(128)) + ' (' + CAST(SERVERPROPERTY('Edition') AS NVARCHAR(128)) + ')'", ""
	case Oracle:
		q, prefix = "SELECT banner FROM v$version WHERE ROWNUM = 1", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var v string
	if err := s.db.QueryRowContext(ctx, q).Scan(&v); err != nil {
		return ""
	}
	if s.kind == MySQL || s.kind == MariaDB {
		lower := strings.ToLower(v)
		switch {
		case strings.Contains(lower, "mariadb"):
			prefix = "MariaDB "
		case !strings.Contains(lower, "mysql"):
			prefix = "MySQL "
		}
	}
	return prefix + v
}
