package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// ConfigFormat identifies a portable MyDB configuration file.
	ConfigFormat = "mydb-config"
	// ConfigVersion is the current portable configuration schema version.
	ConfigVersion = 1
)

// ConfigConnection is the portable JSON form of a saved connection. Passwords
// are optional in an import file and omitted from exports unless explicitly
// requested; they are moved into the secret store when imported.
type ConfigConnection struct {
	Production bool   `json:"production,omitempty"`
	ReadOnly   bool   `json:"readOnly,omitempty"`
	ID         string `json:"id,omitempty"`
	Name       string `json:"name,omitempty"`
	Kind       string `json:"kind,omitempty"`
	File       string `json:"file,omitempty"`
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	User       string `json:"user,omitempty"`
	Database   string `json:"database,omitempty"`
	SSLMode    string `json:"sslMode,omitempty"`
	Params     string `json:"params,omitempty"`
	Password   string `json:"password,omitempty"`

	SSHHost       string `json:"sshHost,omitempty"`
	SSHPort       int    `json:"sshPort,omitempty"`
	SSHUser       string `json:"sshUser,omitempty"`
	SSHKeyPath    string `json:"sshKeyPath,omitempty"`
	SSHAgent      bool   `json:"sshAgent,omitempty"`
	SSHPassword   string `json:"sshPassword,omitempty"`
	SSHPassphrase string `json:"sshPassphrase,omitempty"`
}

// ConfigFile is the portable configuration exported by MyDB. It contains
// saved connections and preferences, but never history, snippets or the open
// session.
type ConfigFile struct {
	Format      string             `json:"format,omitempty"`
	Version     int                `json:"version,omitempty"`
	ExportedAt  time.Time          `json:"exportedAt,omitempty"`
	Connections []ConfigConnection `json:"connections"`
	Settings    *Settings          `json:"settings,omitempty"`
}

// UnmarshalJSON accepts both the portable "password" field and the
// lowercase "password" key used by MyDB exports.
func (c *ConfigConnection) UnmarshalJSON(data []byte) error {
	type plain ConfigConnection
	aux := struct {
		*plain
		PasswordAlt string `json:"password,omitempty"`
	}{plain: (*plain)(c)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	if c.Password == "" {
		c.Password = aux.PasswordAlt
	}
	return nil
}

// Connection converts a portable connection entry to a Connection. Secrets
// stay in the returned fields until the caller saves it through the store.
func (c ConfigConnection) Connection() Connection {
	return Connection{
		Production:    c.Production,
		ReadOnly:      c.ReadOnly,
		ID:            c.ID,
		Name:          c.Name,
		Kind:          c.Kind,
		File:          c.File,
		Host:          c.Host,
		Port:          c.Port,
		User:          c.User,
		Database:      c.Database,
		SSLMode:       c.SSLMode,
		Params:        c.Params,
		Password:      c.Password,
		SSHHost:       c.SSHHost,
		SSHPort:       c.SSHPort,
		SSHUser:       c.SSHUser,
		SSHKeyPath:    c.SSHKeyPath,
		SSHAgent:      c.SSHAgent,
		SSHPassword:   c.SSHPassword,
		SSHPassphrase: c.SSHPassphrase,
	}
}

func configConnection(c Connection, password, sshPassword, sshPassphrase string) ConfigConnection {
	return ConfigConnection{
		Production:    c.Production,
		ReadOnly:      c.ReadOnly,
		ID:            c.ID,
		Name:          c.Name,
		Kind:          c.Kind,
		File:          c.File,
		Host:          c.Host,
		Port:          c.Port,
		User:          c.User,
		Database:      c.Database,
		SSLMode:       c.SSLMode,
		Params:        c.Params,
		Password:      password,
		SSHHost:       c.SSHHost,
		SSHPort:       c.SSHPort,
		SSHUser:       c.SSHUser,
		SSHKeyPath:    c.SSHKeyPath,
		SSHAgent:      c.SSHAgent,
		SSHPassword:   sshPassword,
		SSHPassphrase: sshPassphrase,
	}
}

// ExportConfig builds a portable configuration from the saved connections
// and preferences. Secrets are only included when includeSecrets is true.
func (s *Store) ExportConfig(includeSecrets bool) ConfigFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := ConfigFile{
		Format:      ConfigFormat,
		Version:     ConfigVersion,
		ExportedAt:  time.Now().UTC(),
		Connections: make([]ConfigConnection, 0, len(s.connections)),
	}
	for _, c := range s.connections {
		password, sshPassword, sshPassphrase := "", "", ""
		if includeSecrets {
			password = s.sessionSecretLocked(c.ID, "password")
			sshPassword = s.sessionSecretLocked(c.ID, "ssh-password")
			sshPassphrase = s.sessionSecretLocked(c.ID, "ssh-passphrase")
		}
		out.Connections = append(out.Connections, configConnection(c, password, sshPassword, sshPassphrase))
	}
	settings := s.settings
	out.Settings = &settings
	return out
}

// ParseConfig reads a portable MyDB configuration, a full mydb.json data file,
// a plain JSON array of connections, or a single connection object.
func ParseConfig(data []byte) (ConfigFile, error) {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	if len(trimmed) == 0 {
		return ConfigFile{}, errors.New("the configuration file is empty")
	}
	var cfg ConfigFile
	switch trimmed[0] {
	case '[':
		var conns []ConfigConnection
		if err := json.Unmarshal(trimmed, &conns); err != nil {
			return ConfigFile{}, fmt.Errorf("invalid connection list JSON: %w", err)
		}
		cfg.Connections = conns
	case '{':
		var probe struct {
			Format      string          `json:"format"`
			Version     int             `json:"version"`
			Connections json.RawMessage `json:"connections"`
			Settings    json.RawMessage `json:"settings"`
			Kind        string          `json:"kind"`
			Host        string          `json:"host"`
			File        string          `json:"file"`
		}
		if err := json.Unmarshal(trimmed, &probe); err != nil {
			return ConfigFile{}, fmt.Errorf("invalid configuration JSON: %w", err)
		}
		if probe.Format != "" && !strings.EqualFold(probe.Format, ConfigFormat) {
			return ConfigFile{}, fmt.Errorf("unsupported configuration format %q", probe.Format)
		}
		if probe.Version > ConfigVersion {
			return ConfigFile{}, fmt.Errorf("configuration version %d is newer than supported version %d", probe.Version, ConfigVersion)
		}
		if len(probe.Connections) == 0 && len(probe.Settings) == 0 && (probe.Kind != "" || probe.File != "" || probe.Host != "") {
			var conn ConfigConnection
			if err := json.Unmarshal(trimmed, &conn); err != nil {
				return ConfigFile{}, fmt.Errorf("invalid connection JSON: %w", err)
			}
			cfg.Connections = []ConfigConnection{conn}
		} else {
			if err := json.Unmarshal(trimmed, &cfg); err != nil {
				return ConfigFile{}, fmt.Errorf("invalid configuration JSON: %w", err)
			}
		}
	default:
		return ConfigFile{}, errors.New("the file is not a JSON configuration")
	}
	cfg.Format = ConfigFormat
	if cfg.Version == 0 {
		cfg.Version = ConfigVersion
	}
	if len(cfg.Connections) == 0 && cfg.Settings == nil {
		return ConfigFile{}, errors.New("the configuration contains no connections or preferences")
	}
	return cfg, nil
}
