package database

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
)

// openClickHouse connects with ClickHouse's native protocol through the
// database/sql driver, so the rest of the Session methods work unchanged.
func openClickHouse(ctx context.Context, cfg Config) (*Session, error) {
	host := cfg.Host
	if host == "" {
		host = "127.0.0.1"
	}
	port := cfg.Port
	if port == 0 {
		port = 9000
	}
	opts := &clickhouse.Options{
		Protocol: clickhouse.Native,
		Addr:     []string{net.JoinHostPort(host, strconv.Itoa(port))},
		Auth: clickhouse.Auth{
			Database: cfg.Database,
			Username: cfg.User,
			Password: cfg.Password,
		},
		DialTimeout: 10 * time.Second,
		ReadTimeout: 60 * time.Second,
	}
	switch cfg.SSLMode {
	case "require":
		opts.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	case "skip-verify":
		opts.TLS = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}
	}
	db := clickhouse.OpenDB(opts)
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)
	pingCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		_ = db.Close()
		return nil, connectionError(cfg, err)
	}
	return &Session{cfg: cfg, kind: ClickHouse, db: db}, nil
}

func (s *Session) inspectClickHouse(ctx context.Context) ([]Namespace, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT name FROM system.databases WHERE name NOT IN ('system', 'information_schema', 'INFORMATION_SCHEMA') ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			rows.Close()
			return nil, err
		}
		names = append(names, n)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	var out []Namespace
	for _, db := range names {
		ns := Namespace{Name: db}
		trows, err := s.db.QueryContext(ctx, `SELECT name, engine, COALESCE(comment, ''), toInt64(ifNull(total_rows, 0)) FROM system.tables WHERE database = ? ORDER BY name`, db)
		if err != nil {
			return nil, err
		}
		type rawTable struct {
			name, engine, comment string
			rows                  int64
		}
		var raws []rawTable
		for trows.Next() {
			var rt rawTable
			if err := trows.Scan(&rt.name, &rt.engine, &rt.comment, &rt.rows); err != nil {
				trows.Close()
				return nil, err
			}
			raws = append(raws, rt)
		}
		if err := trows.Err(); err != nil {
			trows.Close()
			return nil, err
		}
		trows.Close()

		for _, rt := range raws {
			isView := false
			switch rt.engine {
			case "View", "MaterializedView", "LiveView", "WindowView":
				isView = true
			}
			t := &Table{
				Namespace: db,
				Name:      rt.name,
				IsView:    isView,
				Comment:   rt.comment,
				RowCount:  rt.rows,
			}
			crows, err := s.db.QueryContext(ctx, `SELECT name, type, COALESCE(default_kind, ''), COALESCE(default_expression, ''), COALESCE(comment, ''), toUInt8(is_in_primary_key) FROM system.columns WHERE database = ? AND table = ? ORDER BY position`, db, rt.name)
			if err != nil {
				return nil, err
			}
			pos := 0
			for crows.Next() {
				var name, typ, defKind, defExpr, comment string
				var isPK uint8
				if err := crows.Scan(&name, &typ, &defKind, &defExpr, &comment, &isPK); err != nil {
					crows.Close()
					return nil, err
				}
				c := Column{
					Name:       name,
					Type:       typ,
					Nullable:   strings.Contains(strings.ToLower(typ), "nullable("),
					Comment:    comment,
					PrimaryKey: isPK == 1,
					Position:   pos,
				}
				if defKind != "" {
					c.HasDefault = true
					c.Default = defExpr
				}
				switch strings.ToUpper(defKind) {
				case "MATERIALIZED", "ALIAS", "EPHEMERAL":
					c.Generated = true
				}
				if isPK == 1 {
					t.PrimaryKey = append(t.PrimaryKey, name)
				}
				pos++
				t.Columns = append(t.Columns, c)
			}
			if err := crows.Err(); err != nil {
				crows.Close()
				return nil, err
			}
			crows.Close()
			ns.Tables = append(ns.Tables, t)
		}
		out = append(out, ns)
	}
	return out, nil
}

// ClickHouseExplain returns the statement that shows the plan of stmt.
func (s *Session) clickHouseVersionString(ctx context.Context) string {
	var v string
	if err := s.db.QueryRowContext(ctx, "SELECT version()").Scan(&v); err != nil {
		return ""
	}
	return fmt.Sprint("ClickHouse ", v)
}
