package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// ServerActivity is one database session or running statement.
type ServerActivity struct {
	ID          string `json:"id"`
	User        string `json:"user,omitempty"`
	Host        string `json:"host,omitempty"`
	Database    string `json:"database,omitempty"`
	State       string `json:"state,omitempty"`
	Query       string `json:"query,omitempty"`
	DurationSec int64  `json:"durationSec,omitempty"`
	BlockedBy   string `json:"blockedBy,omitempty"`
	Killable    bool   `json:"killable"`
}

// ServerActivities reads the active sessions/queries from the server. SQLite
// is in-process and returns a single local row.
func (s *Session) ServerActivities(ctx context.Context) ([]ServerActivity, error) {
	var out []ServerActivity
	switch s.kind {
	case SQLite:
		return []ServerActivity{{ID: "local", Database: s.cfg.File, State: "ready", Killable: false}}, nil
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		rows, err := s.db.QueryContext(ctx, `SELECT ID, USER, HOST, DB, COMMAND, TIME, STATE, INFO
			FROM information_schema.PROCESSLIST WHERE ID <> CONNECTION_ID() ORDER BY TIME DESC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id, dur int64
			var user, host, db, cmd, state, info sql.NullString
			if err := rows.Scan(&id, &user, &host, &db, &cmd, &dur, &state, &info); err != nil {
				return nil, err
			}
			out = append(out, ServerActivity{
				ID: fmt.Sprint(id), User: user.String, Host: host.String, Database: db.String,
				State: strings.TrimSpace(cmd.String + " " + state.String), Query: info.String,
				DurationSec: dur, Killable: true,
			})
		}
		return out, rows.Err()
	case Redshift:
		rows, err := s.db.QueryContext(ctx, `SELECT r.pid::text, COALESCE(u.usename,''), '', '',
			COALESCE(r.status,''), COALESCE(r.query,''), COALESCE(r.duration, 0), ''
			FROM stv_recents r
			LEFT JOIN pg_user u ON u.usesysid = r.userid
			WHERE r.status = 'Running'
			ORDER BY r.duration DESC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var a ServerActivity
			var app string
			if err := rows.Scan(&a.ID, &a.User, &a.Host, &a.Database, &a.State, &a.Query, &a.DurationSec, &app); err != nil {
				return nil, err
			}
			if a.Host == "" {
				a.Host = app
			}
			a.Killable = strings.TrimSpace(a.ID) != "" && strings.TrimSpace(a.ID) != "0"
			out = append(out, a)
		}
		return out, rows.Err()
	case Postgres, YugabyteDB, TimescaleDB, Greenplum:
		rows, err := s.db.QueryContext(ctx, `SELECT pid::text, COALESCE(usename,''), COALESCE(client_addr::text,''),
			COALESCE(datname,''), COALESCE(state,''), COALESCE(query,''),
			COALESCE(EXTRACT(EPOCH FROM (now()-query_start))::bigint, 0), COALESCE(application_name,'')
			FROM pg_stat_activity WHERE pid <> pg_backend_pid() ORDER BY query_start NULLS LAST`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var a ServerActivity
			var app string
			if err := rows.Scan(&a.ID, &a.User, &a.Host, &a.Database, &a.State, &a.Query, &a.DurationSec, &app); err != nil {
				return nil, err
			}
			if a.Host == "" {
				a.Host = app
			}
			a.Killable = strings.TrimSpace(a.ID) != "" && strings.TrimSpace(a.ID) != "0"
			out = append(out, a)
		}
		return out, rows.Err()
	case CockroachDB:
		rows, err := s.db.QueryContext(ctx, `SELECT pid::text, COALESCE(usename,''), COALESCE(client_addr::text,''),
			COALESCE(datname,''), COALESCE(state,''), COALESCE(query,''),
			COALESCE(EXTRACT(EPOCH FROM (now()-query_start))::bigint, 0), COALESCE(application_name,'')
			FROM pg_stat_activity WHERE pid <> pg_backend_pid() ORDER BY query_start NULLS LAST`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var a ServerActivity
			var app string
			if err := rows.Scan(&a.ID, &a.User, &a.Host, &a.Database, &a.State, &a.Query, &a.DurationSec, &app); err != nil {
				return nil, err
			}
			a.Killable = false
			out = append(out, a)
		}
		return out, rows.Err()
	case SQLServer:
		rows, err := s.db.QueryContext(ctx, `SELECT r.session_id, COALESCE(s.login_name,''), COALESCE(s.host_name,''),
			COALESCE(DB_NAME(r.database_id),''), COALESCE(r.status,''), COALESCE(t.text,''),
			COALESCE(r.wait_time/1000, 0), COALESCE(CAST(r.blocking_session_id AS nvarchar(20)),'')
			FROM sys.dm_exec_sessions s
			LEFT JOIN sys.dm_exec_requests r ON r.session_id = s.session_id
			OUTER APPLY sys.dm_exec_sql_text(r.sql_handle) t
			WHERE s.is_user_process = 1 AND s.session_id <> @@SPID
			ORDER BY r.total_elapsed_time DESC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var a ServerActivity
			if err := rows.Scan(&id, &a.User, &a.Host, &a.Database, &a.State, &a.Query, &a.DurationSec, &a.BlockedBy); err != nil {
				return nil, err
			}
			a.ID = fmt.Sprint(id)
			a.Killable = true
			out = append(out, a)
		}
		return out, rows.Err()
	case Oracle:
		rows, err := s.db.QueryContext(ctx, `SELECT s.sid || ',' || s.serial# AS id, NVL(s.username,''),
			NVL(s.machine,''), '', NVL(s.status,''), NVL(q.sql_text,''), NVL(s.seconds_in_wait, 0), ''
			FROM v$session s LEFT JOIN v$sql q ON s.sql_id = q.sql_id
			WHERE s.type = 'USER' AND s.sid <> SYS_CONTEXT('USERENV','SID')
			ORDER BY s.seconds_in_wait DESC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var a ServerActivity
			if err := rows.Scan(&a.ID, &a.User, &a.Host, &a.Database, &a.State, &a.Query, &a.DurationSec, &a.BlockedBy); err != nil {
				return nil, err
			}
			a.Killable = true
			out = append(out, a)
		}
		return out, rows.Err()
	case ClickHouse:
		rows, err := s.db.QueryContext(ctx, `SELECT query_id, user, address, current_database, 'running', query,
			toInt64(elapsed), '' FROM system.processes WHERE query_id <> queryID() ORDER BY elapsed DESC`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var a ServerActivity
			if err := rows.Scan(&a.ID, &a.User, &a.Host, &a.Database, &a.State, &a.Query, &a.DurationSec, &a.BlockedBy); err != nil {
				return nil, err
			}
			a.Killable = false
			out = append(out, a)
		}
		return out, rows.Err()
	default:
		return nil, fmt.Errorf("%s does not support server activity", s.kind.Label())
	}
}

var (
	numericActivityID = regexp.MustCompile(`^[0-9]+$`)
	oracleActivityID  = regexp.MustCompile(`^[0-9]+,[0-9]+$`)
)

// KillActivity terminates a server session/query. Callers must confirm this
// destructive action. Supported on MySQL/MariaDB/TiDB/ OceanBase/SingleStore,
// PostgreSQL/YugabyteDB, Redshift, SQL Server and Oracle. SQLite, CockroachDB
// and ClickHouse report an error.
func (s *Session) KillActivity(ctx context.Context, id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return errors.New("activity ID is required")
	}
	if s.kind == SQLite {
		return errors.New("SQLite runs in-process; there is no server session to kill")
	}
	if s.kind == ClickHouse {
		return errors.New("ClickHouse process termination is not supported here; use KILL QUERY in a SQL editor")
	}
	if s.kind == CockroachDB {
		return errors.New("CockroachDB query cancellation is not supported here")
	}
	var query string
	switch s.kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore, SQLServer:
		if !numericActivityID.MatchString(id) {
			return errors.New("invalid numeric activity ID")
		}
		query = "KILL " + id
	case Redshift:
		if !numericActivityID.MatchString(id) {
			return errors.New("invalid numeric activity ID")
		}
		query = "CANCEL " + id
	case Postgres, YugabyteDB, TimescaleDB, Greenplum:
		if !numericActivityID.MatchString(id) {
			return errors.New("invalid numeric activity ID")
		}
		query = "SELECT pg_terminate_backend(" + id + "::int)"
	case Oracle:
		if !oracleActivityID.MatchString(id) {
			return errors.New("invalid Oracle session ID; expected sid,serial#")
		}
		query = "ALTER SYSTEM KILL SESSION '" + id + "' IMMEDIATE"
	default:
		return fmt.Errorf("%s does not support server activity", s.kind.Label())
	}
	_, err := s.Exec(ctx, query)
	return err
}
