package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// UserAccount is a database user or role reported by the server.
type UserAccount struct {
	Name      string `json:"name"`
	Host      string `json:"host,omitempty"`
	Login     string `json:"login,omitempty"`
	Status    string `json:"status,omitempty"`
	Superuser bool   `json:"superuser,omitempty"`
	CanLogin  bool   `json:"canLogin,omitempty"`
	Type      string `json:"type,omitempty"`
}

// ListUsers reads users/roles from the connected server.
func (s *Session) ListUsers(ctx context.Context) ([]UserAccount, error) {
	var out []UserAccount
	switch s.kind {
	case SQLite:
		return nil, errors.New("SQLite has no server user or role management")
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		rows, err := s.db.QueryContext(ctx, `SELECT user, host FROM mysql.user ORDER BY user, host`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u UserAccount
			if err := rows.Scan(&u.Name, &u.Host); err != nil {
				return nil, err
			}
			u.Type = "user"
			u.Status = "active"
			out = append(out, u)
		}
		return out, rows.Err()
	case Redshift:
		rows, err := s.db.QueryContext(ctx, `SELECT usename, usesuper FROM pg_user
			WHERE usename NOT LIKE 'pg_%' AND usename <> 'rdsadmin' ORDER BY usename`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u UserAccount
			if err := rows.Scan(&u.Name, &u.Superuser); err != nil {
				return nil, err
			}
			u.Type, u.Status, u.CanLogin = "user", "active", true
			out = append(out, u)
		}
		return out, rows.Err()
	case Postgres, CockroachDB, YugabyteDB, TimescaleDB, Greenplum:
		rows, err := s.db.QueryContext(ctx, `SELECT rolname, rolcanlogin, rolsuper FROM pg_roles
			WHERE rolname NOT LIKE 'pg_%' AND rolname <> 'public' ORDER BY rolname`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u UserAccount
			if err := rows.Scan(&u.Name, &u.CanLogin, &u.Superuser); err != nil {
				return nil, err
			}
			u.Status = "active"
			u.Type = "role"
			if u.CanLogin {
				u.Type = "user"
			}
			out = append(out, u)
		}
		return out, rows.Err()
	case SQLServer:
		rows, err := s.db.QueryContext(ctx, `SELECT dp.name, COALESCE(sp.name,''), dp.type_desc,
			CASE WHEN sp.is_disabled = 1 THEN 'disabled' ELSE 'active' END
			FROM sys.database_principals dp
			LEFT JOIN sys.server_principals sp ON dp.sid = sp.sid
			WHERE dp.type IN ('S','U','G') AND dp.principal_id >= 5 AND dp.name NOT LIKE '##%'
			ORDER BY dp.name`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u UserAccount
			var login string
			if err := rows.Scan(&u.Name, &login, &u.Type, &u.Status); err != nil {
				return nil, err
			}
			u.Login = login
			u.CanLogin = login != ""
			out = append(out, u)
		}
		return out, rows.Err()
	case Oracle:
		rows, err := s.db.QueryContext(ctx, `SELECT username, account_status FROM all_users ORDER BY username`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u UserAccount
			if err := rows.Scan(&u.Name, &u.Status); err != nil {
				return nil, err
			}
			u.Type = "user"
			u.CanLogin = strings.EqualFold(u.Status, "OPEN")
			out = append(out, u)
		}
		return out, rows.Err()
	case ClickHouse:
		rows, err := s.db.QueryContext(ctx, `SELECT name FROM system.users ORDER BY name`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var u UserAccount
			if err := rows.Scan(&u.Name); err != nil {
				return nil, err
			}
			u.Type, u.Status, u.CanLogin = "user", "active", true
			out = append(out, u)
		}
		return out, rows.Err()
	default:
		return nil, fmt.Errorf("%s user management is not supported here", s.kind.Label())
	}
}

func userLiteral(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "", errors.New("user name is required")
	}
	if strings.ContainsAny(v, "\x00\r\n") {
		return "", errors.New("invalid user name")
	}
	return v, nil
}

func sqlLiteral(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func mysqlLiteral(v string) string {
	v = strings.ReplaceAll(v, `\`, `\\`)
	return sqlLiteral(v)
}

// CreateUserSQL builds a CREATE USER statement. host is used by MySQL and
// MariaDB (defaults to %). Password is optional for engines that allow
// passwordless accounts; SQL Server creates a contained user without login.
func CreateUserSQL(kind Kind, name, host, password string) (string, error) {
	name, err := userLiteral(name)
	if err != nil {
		return "", err
	}
	if kind == SQLite || IsMongoKind(kind) || IsRedisKind(kind) {
		return "", fmt.Errorf("%s user management is not supported here", kind.Label())
	}
	if strings.ContainsAny(password, "\x00\r\n") {
		return "", errors.New("invalid password")
	}
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		host = strings.TrimSpace(host)
		if host == "" {
			host = "%"
		}
		if strings.ContainsAny(host, "\x00\r\n") {
			return "", errors.New("invalid host")
		}
		pw := ""
		if password != "" {
			pw = " IDENTIFIED BY " + mysqlLiteral(password)
		}
		return "CREATE USER " + mysqlLiteral(name) + "@" + mysqlLiteral(host) + pw, nil
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		if password != "" {
			return "CREATE USER " + kind.QuoteIdent(name) + " WITH PASSWORD " + sqlLiteral(password), nil
		}
		return "CREATE USER " + kind.QuoteIdent(name), nil
	case SQLServer:
		return "CREATE USER " + kind.QuoteIdent(name) + " WITHOUT LOGIN", nil
	case Oracle:
		if password == "" {
			return "", errors.New("password is required for Oracle users")
		}
		return "CREATE USER " + kind.QuoteIdent(strings.ToUpper(name)) + " IDENTIFIED BY " + sqlLiteral(password), nil
	case ClickHouse:
		if password != "" {
			return "CREATE USER " + kind.QuoteIdent(name) + " IDENTIFIED WITH sha256_password BY " + sqlLiteral(password), nil
		}
		return "CREATE USER " + kind.QuoteIdent(name), nil
	}
	return "", fmt.Errorf("%s user management is not supported here", kind.Label())
}

// DropUserSQL builds a DROP USER statement.
func DropUserSQL(kind Kind, name, host string) (string, error) {
	name, err := userLiteral(name)
	if err != nil {
		return "", err
	}
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		host = strings.TrimSpace(host)
		if host == "" {
			host = "%"
		}
		if strings.ContainsAny(host, "\x00\r\n") {
			return "", errors.New("invalid host")
		}
		return "DROP USER " + mysqlLiteral(name) + "@" + mysqlLiteral(host), nil
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum, SQLServer, ClickHouse:
		return "DROP USER " + kind.QuoteIdent(name), nil
	case Oracle:
		return "DROP USER " + kind.QuoteIdent(strings.ToUpper(name)) + " CASCADE", nil
	}
	return "", fmt.Errorf("%s user management is not supported here", kind.Label())
}

func validPrivilege(p string) (string, error) {
	p = strings.ToUpper(strings.Join(strings.Fields(p), " "))
	if p == "" {
		return "", errors.New("privilege is required")
	}
	for _, r := range p {
		if !(r >= 'A' && r <= 'Z' || r == ' ') {
			return "", errors.New("invalid privilege")
		}
	}
	switch p {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "ALL", "ALL PRIVILEGES", "CREATE", "DROP", "ALTER",
		"TRUNCATE", "REFERENCES", "TRIGGER", "EXECUTE", "USAGE", "CONNECT", "RESOURCE", "CREATE VIEW", "CREATE TEMPORARY TABLES":
		return p, nil
	}
	return "", fmt.Errorf("unsupported privilege %q", p)
}

// PrivilegeSQL builds GRANT or REVOKE for a table/schema/database object.
func PrivilegeSQL(kind Kind, action, privilege, objectType, namespace, table, user, host string) (string, error) {
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "grant" && action != "revoke" {
		return "", errors.New("action must be grant or revoke")
	}
	privilege, err := validPrivilege(privilege)
	if err != nil {
		return "", err
	}
	user, err = userLiteral(user)
	if err != nil {
		return "", err
	}
	objType := strings.ToLower(strings.TrimSpace(objectType))
	namespace = strings.TrimSpace(namespace)
	table = strings.TrimSpace(table)
	if namespace == "" {
		return "", errors.New("database/schema is required")
	}
	if objType == "" {
		objType = "table"
		if table == "" {
			objType = "schema"
		}
	}
	if table == "" && (objType == "table" || objType == "all_tables") && objType != "all_tables" {
		return "", errors.New("table is required")
	}
	if kind == SQLite || IsMongoKind(kind) || IsRedisKind(kind) {
		return "", fmt.Errorf("%s privilege management is not supported here", kind.Label())
	}
	var scope string
	var target string
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		if host = strings.TrimSpace(host); host == "" {
			host = "%"
		}
		target = mysqlLiteral(user) + "@" + mysqlLiteral(host)
		switch objType {
		case "table":
			if table == "" {
				return "", errors.New("table is required")
			}
			scope = kind.QuoteIdent(namespace) + "." + kind.QuoteIdent(table)
		default:
			scope = kind.QuoteIdent(namespace) + ".*"
		}
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		target = kind.QuoteIdent(user)
		switch objType {
		case "table":
			if table == "" {
				return "", errors.New("table is required")
			}
			scope = "TABLE " + kind.QuoteQualified(namespace, table)
		case "all_tables":
			scope = "ALL TABLES IN SCHEMA " + kind.QuoteIdent(namespace)
		case "sequence":
			if table == "" {
				return "", errors.New("sequence name is required")
			}
			scope = "SEQUENCE " + kind.QuoteQualified(namespace, table)
		case "database":
			scope = "DATABASE " + kind.QuoteIdent(namespace)
		default:
			scope = "SCHEMA " + kind.QuoteIdent(namespace)
		}
	case SQLServer:
		target = kind.QuoteIdent(user)
		switch objType {
		case "table":
			if table == "" {
				return "", errors.New("table is required")
			}
			scope = "OBJECT::" + kind.QuoteQualified(namespace, table)
		case "database":
			scope = "DATABASE::" + kind.QuoteIdent(namespace)
		default:
			scope = "SCHEMA::" + kind.QuoteIdent(namespace)
		}
	case Oracle:
		target = kind.QuoteIdent(strings.ToUpper(user))
		if objType != "table" || table == "" {
			return "", errors.New("Oracle privilege grants here require a schema and table")
		}
		scope = kind.QuoteQualified(strings.ToUpper(namespace), strings.ToUpper(table))
	case ClickHouse:
		target = kind.QuoteIdent(user)
		switch objType {
		case "table":
			if table == "" {
				return "", errors.New("table is required")
			}
			scope = kind.QuoteQualified(namespace, table)
		default:
			scope = kind.QuoteIdent(namespace) + ".*"
		}
	default:
		return "", fmt.Errorf("%s privilege management is not supported here", kind.Label())
	}
	if action == "grant" {
		return "GRANT " + privilege + " ON " + scope + " TO " + target, nil
	}
	return "REVOKE " + privilege + " ON " + scope + " FROM " + target, nil
}

// SetUserPasswordSQL builds an ALTER USER statement for engines with local
// password authentication.
func SetUserPasswordSQL(kind Kind, name, host, password string) (string, error) {
	name, err := userLiteral(name)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(password, "\x00\r\n") {
		return "", errors.New("invalid password")
	}
	switch kind {
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		host = strings.TrimSpace(host)
		if host == "" {
			host = "%"
		}
		if strings.ContainsAny(host, "\x00\r\n") {
			return "", errors.New("invalid host")
		}
		return "ALTER USER " + mysqlLiteral(name) + "@" + mysqlLiteral(host) + " IDENTIFIED BY " + mysqlLiteral(password), nil
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		if password == "" {
			return "", errors.New("password is required")
		}
		return "ALTER USER " + kind.QuoteIdent(name) + " WITH PASSWORD " + sqlLiteral(password), nil
	case Oracle:
		if password == "" {
			return "", errors.New("password is required")
		}
		return "ALTER USER " + kind.QuoteIdent(strings.ToUpper(name)) + " IDENTIFIED BY " + sqlLiteral(password), nil
	case ClickHouse:
		if password == "" {
			return "", errors.New("password is required")
		}
		return "ALTER USER " + kind.QuoteIdent(name) + " IDENTIFIED WITH sha256_password BY " + sqlLiteral(password), nil
	case SQLServer:
		return "", errors.New("SQL Server passwords are managed on server logins; use ALTER LOGIN in the SQL editor")
	}
	return "", fmt.Errorf("%s user password management is not supported here", kind.Label())
}
