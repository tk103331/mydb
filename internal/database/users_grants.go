package database

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// UserGrants returns the privilege statements/rows currently assigned to a
// user where the engine exposes them.
func (s *Session) UserGrants(ctx context.Context, user, host string) ([]string, error) {
	user = strings.TrimSpace(user)
	if user == "" {
		return nil, errors.New("user name is required")
	}
	var out []string
	switch s.kind {
	case SQLite:
		return nil, errors.New("SQLite has no server user or role management")
	case MySQL, MariaDB, TiDB, OceanBase, SingleStore:
		if strings.TrimSpace(host) == "" {
			host = "%"
		}
		rows, err := s.db.QueryContext(ctx, "SHOW GRANTS FOR "+mysqlLiteral(user)+"@"+mysqlLiteral(host))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				return nil, err
			}
			out = append(out, line)
		}
		return out, rows.Err()
	case Postgres, CockroachDB, Redshift, YugabyteDB, TimescaleDB, Greenplum:
		if rows, err := s.db.QueryContext(ctx, `SELECT table_schema, table_name, privilege_type
			FROM information_schema.role_table_grants WHERE grantee=$1 ORDER BY table_schema, table_name, privilege_type`, user); err == nil {
			for rows.Next() {
				var schema, table, priv string
				if rows.Scan(&schema, &table, &priv) == nil {
					out = append(out, fmt.Sprintf("%s ON %s.%s", priv, schema, table))
				}
			}
			rows.Close()
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT r.rolname FROM pg_auth_members m
			JOIN pg_roles r ON r.oid=m.roleid JOIN pg_roles u ON u.oid=m.member WHERE u.rolname=$1 ORDER BY r.rolname`, user); err == nil {
			for rows.Next() {
				var role string
				if rows.Scan(&role) == nil {
					out = append(out, "MEMBER OF "+role)
				}
			}
			rows.Close()
		}
		return out, nil
	case SQLServer:
		if rows, err := s.db.QueryContext(ctx, `SELECT p.permission_name, p.state_desc, p.class_desc,
			COALESCE(OBJECT_NAME(p.major_id),'')
			FROM sys.database_permissions p JOIN sys.database_principals u ON u.principal_id=p.grantee_principal_id
			WHERE u.name=@p1 ORDER BY p.permission_name`, user); err == nil {
			for rows.Next() {
				var perm, state, class, obj string
				if rows.Scan(&perm, &state, &class, &obj) == nil {
					line := state + " " + perm + " (" + class + ")"
					if obj != "" {
						line += " ON " + obj
					}
					out = append(out, line)
				}
			}
			rows.Close()
		}
		if rows, err := s.db.QueryContext(ctx, `SELECT r.name FROM sys.database_role_members m
			JOIN sys.database_principals r ON r.principal_id=m.role_principal_id
			JOIN sys.database_principals u ON u.principal_id=m.member_principal_id WHERE u.name=@p1 ORDER BY r.name`, user); err == nil {
			for rows.Next() {
				var role string
				if rows.Scan(&role) == nil {
					out = append(out, "ROLE "+role)
				}
			}
			rows.Close()
		}
		return out, nil
	case Oracle:
		for _, q := range []string{
			`SELECT privilege || ' ON ' || owner || '.' || table_name FROM all_tab_privs WHERE grantee=:1 ORDER BY owner, table_name, privilege`,
			`SELECT 'ROLE ' || granted_role FROM all_role_privs WHERE grantee=:1 ORDER BY granted_role`,
			`SELECT 'SYSTEM ' || privilege FROM all_sys_privs WHERE grantee=:1 ORDER BY privilege`,
		} {
			rows, err := s.db.QueryContext(ctx, q, strings.ToUpper(user))
			if err != nil {
				continue
			}
			for rows.Next() {
				var line string
				if rows.Scan(&line) == nil {
					out = append(out, line)
				}
			}
			rows.Close()
		}
		return out, nil
	case ClickHouse:
		rows, err := s.db.QueryContext(ctx, "SHOW GRANTS FOR "+s.kind.QuoteIdent(user))
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		cols, _ := rows.Columns()
		for rows.Next() {
			vals := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				return nil, err
			}
			for _, v := range vals {
				if b, ok := v.([]byte); ok && len(b) > 0 {
					out = append(out, string(b))
				} else if str, ok := v.(string); ok && str != "" {
					out = append(out, str)
				}
			}
		}
		return out, rows.Err()
	default:
		return nil, fmt.Errorf("%s user grants are not supported here", s.kind.Label())
	}
}
