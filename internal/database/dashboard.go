package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// InfoItem is one server/dashboard metric.
type InfoItem struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// DatabaseSize reports storage usage for one database (or tablespace).
type DatabaseSize struct {
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	Detail    string `json:"detail,omitempty"`
}

// ServerDashboard is the server information shown by the info panel.
type ServerDashboard struct {
	Items     []InfoItem     `json:"items"`
	Databases []DatabaseSize `json:"databases"`
}

func dashboardDuration(seconds int64) string {
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	days := seconds / 86400
	seconds %= 86400
	hours := seconds / 3600
	seconds %= 3600
	mins := seconds / 60
	secs := seconds % 60
	if days > 0 {
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, mins, secs)
	}
	return fmt.Sprintf("%dm %ds", mins, secs)
}

func dashboardBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	if n < 1024*1024*1024 {
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
	return fmt.Sprintf("%.2f GB", float64(n)/(1024*1024*1024))
}

// Dashboard gathers server information and database sizes. Individual metric
// failures are ignored so engines with restricted catalog privileges still
// show the metrics they can access.
func (s *Session) Dashboard(ctx context.Context) ServerDashboard {
	var d ServerDashboard
	add := func(label, value string) {
		if strings.TrimSpace(value) != "" {
			d.Items = append(d.Items, InfoItem{Label: label, Value: value})
		}
	}
	switch s.kind {
	case SQLite:
		var version, mode, encoding string
		var pageSize, pageCount, freePages int64
		_ = s.db.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&version)
		_ = s.db.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize)
		_ = s.db.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount)
		_ = s.db.QueryRowContext(ctx, "PRAGMA freelist_count").Scan(&freePages)
		_ = s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode)
		_ = s.db.QueryRowContext(ctx, "PRAGMA encoding").Scan(&encoding)
		add("Engine", "SQLite "+version)
		add("Database file", s.cfg.File)
		size := pageSize * pageCount
		add("Database size", dashboardBytes(size)+fmt.Sprintf(" · %d pages (%d free)", pageCount, freePages))
		add("Page size", fmt.Sprintf("%d bytes", pageSize))
		add("Journal mode", mode)
		add("Encoding", encoding)
		d.Databases = append(d.Databases, DatabaseSize{
			Name: filepath.Base(s.cfg.File), SizeBytes: size,
			Detail: fmt.Sprintf("%s · %d free pages", s.cfg.File, freePages),
		})
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		var version, host, user, database string
		var port, maxConnections int64
		if err := s.db.QueryRowContext(ctx, `SELECT VERSION(), @@hostname, @@port, CURRENT_USER(), COALESCE(DATABASE(),''), @@max_connections`).
			Scan(&version, &host, &port, &user, &database, &maxConnections); err == nil {
			add("Engine", s.kind.Label()+" "+version)
			add("Host", fmt.Sprintf("%s:%d", host, port))
			add("Current user", user)
			if database != "" {
				add("Current database", database)
			}
			add("Max connections", fmt.Sprint(maxConnections))
		}
		if rows, err := s.db.QueryContext(ctx, `SHOW GLOBAL STATUS WHERE Variable_name IN ('Uptime','Threads_connected','Threads_running','Questions','Slow_queries','Bytes_received','Bytes_sent')`); err == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					switch strings.ToLower(k) {
					case "uptime":
						var n int64
						fmt.Sscan(v, &n)
						add("Uptime", dashboardDuration(n))
					case "threads_connected":
						add("Active connections", v)
					case "threads_running":
						add("Running queries", v)
					case "questions":
						add("Queries", v)
					case "slow_queries":
						add("Slow queries", v)
					}
				}
			}
			rows.Close()
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT table_schema, COALESCE(SUM(data_length + index_length),0)
			FROM information_schema.tables
			WHERE table_schema NOT IN ('information_schema','performance_schema','mysql','sys','METRICS_SCHEMA')
			GROUP BY table_schema ORDER BY 2 DESC`); err == nil {
			for rows.Next() {
				var name string
				var size int64
				if rows.Scan(&name, &size) == nil {
					d.Databases = append(d.Databases, DatabaseSize{Name: name, SizeBytes: size, Detail: dashboardBytes(size)})
				}
			}
			rows.Close()
		}
	case StarRocks, Doris, CrateDB, Materialize, RisingWave, Snowflake, Firebird, Trino, Presto, Vertica, HANA, Databricks, Exasol, MonetDB, LibSQL, Athena:
		var version string
		if err := s.db.QueryRowContext(ctx, `SELECT VERSION()`).Scan(&version); err == nil && strings.TrimSpace(version) != "" {
			add("Engine", s.kind.Label()+" "+version)
		} else {
			add("Engine", s.kind.Label())
		}
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		var version, user, database string
		if err := s.db.QueryRowContext(ctx, `SELECT version(), current_user, current_database()`).Scan(&version, &user, &database); err == nil {
			add("Engine", version)
			add("Current user", user)
			add("Current database", database)
		}
		var pretty string
		var size int64
		if err := s.db.QueryRowContext(ctx, `SELECT pg_size_pretty(pg_database_size(current_database())), pg_database_size(current_database())`).Scan(&pretty, &size); err == nil {
			add("Current database size", pretty)
		}
		var sessions int64
		var maxConnections string
		if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM pg_stat_activity), COALESCE((SELECT setting FROM pg_settings WHERE name='max_connections'),'')`).Scan(&sessions, &maxConnections); err == nil {
			add("Active connections", fmt.Sprint(sessions))
			if maxConnections != "" {
				add("Max connections", maxConnections)
			}
		}
		var uptime int64
		if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(EXTRACT(EPOCH FROM (now()-pg_postmaster_start_time()))::bigint, 0)`).Scan(&uptime); err == nil && uptime > 0 {
			add("Uptime", dashboardDuration(uptime))
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT datname, pg_database_size(oid) FROM pg_database WHERE datistemplate = false ORDER BY 2 DESC`); err == nil {
			for rows.Next() {
				var name string
				var size int64
				if rows.Scan(&name, &size) == nil {
					d.Databases = append(d.Databases, DatabaseSize{Name: name, SizeBytes: size, Detail: dashboardBytes(size)})
				}
			}
			rows.Close()
		}
	case SQLServer:
		var version, user, database, server string
		if err := s.db.QueryRowContext(ctx, `SELECT @@VERSION, SUSER_SNAME(), DB_NAME(), @@SERVERNAME`).Scan(&version, &user, &database, &server); err == nil {
			if i := strings.IndexByte(version, '\n'); i >= 0 {
				version = strings.TrimSpace(version[:i])
			}
			add("Engine", version)
			add("Server", server)
			add("Current user", user)
			add("Current database", database)
		}
		var sessions int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM sys.dm_exec_sessions WHERE is_user_process = 1`).Scan(&sessions); err == nil {
			add("Active connections", fmt.Sprint(sessions))
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT DB_NAME(database_id), SUM(CAST(size AS BIGINT)) * 8 * 1024
			FROM sys.master_files GROUP BY database_id ORDER BY 2 DESC`); err == nil {
			for rows.Next() {
				var name sql.NullString
				var size int64
				if rows.Scan(&name, &size) == nil && name.Valid {
					d.Databases = append(d.Databases, DatabaseSize{Name: name.String, SizeBytes: size, Detail: dashboardBytes(size)})
				}
			}
			rows.Close()
		}
	case Oracle:
		var banner, user, dbname string
		if err := s.db.QueryRowContext(ctx, `SELECT banner FROM v$version WHERE ROWNUM = 1`).Scan(&banner); err == nil {
			add("Engine", banner)
		}
		if err := s.db.QueryRowContext(ctx, `SELECT USER FROM dual`).Scan(&user); err == nil {
			add("Current user", user)
		}
		if err := s.db.QueryRowContext(ctx, `SELECT SYS_CONTEXT('USERENV','DB_NAME') FROM dual`).Scan(&dbname); err == nil {
			add("Database", dbname)
		}
		var sessions int64
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM v$session WHERE type = 'USER'`).Scan(&sessions); err == nil {
			add("Active connections", fmt.Sprint(sessions))
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT tablespace_name, COALESCE(SUM(bytes),0) FROM user_segments GROUP BY tablespace_name ORDER BY 2 DESC`); err == nil {
			for rows.Next() {
				var name string
				var size int64
				if rows.Scan(&name, &size) == nil {
					d.Databases = append(d.Databases, DatabaseSize{Name: name, SizeBytes: size, Detail: dashboardBytes(size)})
				}
			}
			rows.Close()
		}
	case ClickHouse:
		var version, user, database string
		if err := s.db.QueryRowContext(ctx, `SELECT version(), currentUser(), currentDatabase()`).Scan(&version, &user, &database); err == nil {
			add("Engine", "ClickHouse "+version)
			add("Current user", user)
			add("Current database", database)
		}
		var uptime int64
		if err := s.db.QueryRowContext(ctx, `SELECT toInt64(uptime())`).Scan(&uptime); err == nil {
			add("Uptime", dashboardDuration(uptime))
		}
		var queries int64
		if err := s.db.QueryRowContext(ctx, `SELECT count() FROM system.processes`).Scan(&queries); err == nil {
			add("Running queries", fmt.Sprint(queries))
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT database, sum(bytes_on_disk) FROM system.parts WHERE active GROUP BY database ORDER BY 2 DESC`); err == nil {
			for rows.Next() {
				var name string
				var size int64
				if rows.Scan(&name, &size) == nil {
					d.Databases = append(d.Databases, DatabaseSize{Name: name, SizeBytes: size, Detail: dashboardBytes(size)})
				}
			}
			rows.Close()
		}
	}
	// Ensure SQLite file stat is reflected even for relative paths.
	if s.kind == SQLite && len(d.Databases) == 0 {
		if info, err := os.Stat(s.cfg.File); err == nil {
			d.Databases = append(d.Databases, DatabaseSize{Name: filepath.Base(s.cfg.File), SizeBytes: info.Size(), Detail: dashboardBytes(info.Size())})
		}
	}
	return d
}
