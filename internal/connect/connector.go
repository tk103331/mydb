// Package connect opens saved connections outside the desktop UI, including
// SSH tunnels, for the CLI, MCP server and AI assistant.
package connect

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"mydb/internal/database"
	"mydb/internal/store"
	"mydb/internal/tunnel"
)

// Secrets supplies stored connection credentials.
type Secrets interface {
	Password(id string) string
	SSHPassword(id string) string
	SSHPassphrase(id string) string
}

// Config returns the database configuration for a saved connection.
func Config(cfg store.Connection, password string) database.Config {
	return database.Config{
		Kind:     database.ParseKind(cfg.Kind),
		File:     cfg.File,
		Host:     cfg.Host,
		Port:     cfg.Port,
		User:     cfg.User,
		Password: password,
		Database: cfg.Database,
		SSLMode:  cfg.SSLMode,
		Params:   cfg.Params,
	}
}

func dial(ctx context.Context, cfg store.Connection, pw, sshPw, sshPa, knownHostsPath string) (database.Config, *tunnel.Tunnel, error) {
	dbCfg := Config(cfg, pw)
	if strings.TrimSpace(cfg.SSHHost) == "" {
		return dbCfg, nil, nil
	}
	kind := database.ParseKind(cfg.Kind)
	targetHost, targetPort := dbCfg.Host, dbCfg.Port
	if targetHost == "" {
		targetHost = "127.0.0.1"
	}
	if targetPort == 0 {
		targetPort = kind.DefaultPort()
	}
	tun, err := tunnel.Open(ctx, tunnel.Config{
		Host: cfg.SSHHost, Port: cfg.SSHPort, User: cfg.SSHUser,
		Password: sshPw, KeyPath: cfg.SSHKeyPath, Passphrase: sshPa,
		UseAgent: cfg.SSHAgent, KnownHostsPath: knownHostsPath, AcceptNewHostKeys: true,
	}, targetHost, targetPort)
	if err != nil {
		return dbCfg, nil, fmt.Errorf("SSH tunnel: %w", err)
	}
	dbCfg.Host, dbCfg.Port = tun.Endpoint()
	return dbCfg, tun, nil
}

func knownHosts(dir string) string {
	if strings.TrimSpace(dir) == "" {
		dir = store.DefaultDir()
	}
	return filepath.Join(dir, "known_hosts")
}

// SQL opens a SQL session and returns its cleanup function.
func SQL(ctx context.Context, cfg store.Connection, secrets Secrets, dir string) (*database.Session, func(), error) {
	var pw, spw, spa string
	if secrets != nil {
		pw, spw, spa = secrets.Password(cfg.ID), secrets.SSHPassword(cfg.ID), secrets.SSHPassphrase(cfg.ID)
	}
	dbCfg, tun, err := dial(ctx, cfg, pw, spw, spa, knownHosts(dir))
	if err != nil {
		return nil, func() {}, err
	}
	sess, err := database.Open(ctx, dbCfg)
	if err != nil {
		if tun != nil {
			_ = tun.Close()
		}
		return nil, func() {}, err
	}
	return sess, func() {
		_ = sess.Close()
		if tun != nil {
			_ = tun.Close()
		}
	}, nil
}

// Mongo opens a MongoDB session and returns its cleanup function.
func Mongo(ctx context.Context, cfg store.Connection, secrets Secrets, dir string) (*database.MongoSession, func(), error) {
	var pw, spw, spa string
	if secrets != nil {
		pw, spw, spa = secrets.Password(cfg.ID), secrets.SSHPassword(cfg.ID), secrets.SSHPassphrase(cfg.ID)
	}
	dbCfg, tun, err := dial(ctx, cfg, pw, spw, spa, knownHosts(dir))
	if err != nil {
		return nil, func() {}, err
	}
	sess, err := database.OpenMongo(ctx, dbCfg)
	if err != nil {
		if tun != nil {
			_ = tun.Close()
		}
		return nil, func() {}, err
	}
	return sess, func() {
		_ = sess.Close()
		if tun != nil {
			_ = tun.Close()
		}
	}, nil
}

// Redis opens a Redis session and returns its cleanup function.
func Redis(ctx context.Context, cfg store.Connection, secrets Secrets, dir string) (*database.RedisSession, func(), error) {
	var pw, spw, spa string
	if secrets != nil {
		pw, spw, spa = secrets.Password(cfg.ID), secrets.SSHPassword(cfg.ID), secrets.SSHPassphrase(cfg.ID)
	}
	dbCfg, tun, err := dial(ctx, cfg, pw, spw, spa, knownHosts(dir))
	if err != nil {
		return nil, func() {}, err
	}
	sess, err := database.OpenRedis(ctx, dbCfg)
	if err != nil {
		if tun != nil {
			_ = tun.Close()
		}
		return nil, func() {}, err
	}
	return sess, func() {
		_ = sess.Close()
		if tun != nil {
			_ = tun.Close()
		}
	}, nil
}

// ES opens an Elasticsearch session and returns its cleanup function.
func ES(ctx context.Context, cfg store.Connection, secrets Secrets, dir string) (*database.ESSession, func(), error) {
	var pw, spw, spa string
	if secrets != nil {
		pw, spw, spa = secrets.Password(cfg.ID), secrets.SSHPassword(cfg.ID), secrets.SSHPassphrase(cfg.ID)
	}
	dbCfg, tun, err := dial(ctx, cfg, pw, spw, spa, knownHosts(dir))
	if err != nil {
		return nil, func() {}, err
	}
	sess, err := database.OpenES(ctx, dbCfg)
	if err != nil {
		if tun != nil {
			_ = tun.Close()
		}
		return nil, func() {}, err
	}
	return sess, func() {
		_ = sess.Close()
		if tun != nil {
			_ = tun.Close()
		}
	}, nil
}
