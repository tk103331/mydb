// Package store keeps the app's connections, query history and layout
// settings in a small JSON file. Passwords go to a SecretStore (the system
// keychain in the app, with an encrypted-permissions file fallback) and are
// never written to the JSON file.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Connection is a saved database connection. Password is filled in by the
// app when loading and is never marshaled into the JSON file.
type Connection struct {
	Production bool   `json:"production,omitempty"`
	ReadOnly   bool   `json:"readOnly,omitempty"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Kind       string `json:"kind"`
	File       string `json:"file,omitempty"`
	Host       string `json:"host,omitempty"`
	Port       int    `json:"port,omitempty"`
	User       string `json:"user,omitempty"`
	Database   string `json:"database,omitempty"`
	SSLMode    string `json:"sslMode,omitempty"`
	Params     string `json:"params,omitempty"`
	Password   string `json:"-"`

	// Optional SSH tunnel. Secrets are never written to the data file.
	SSHHost       string `json:"sshHost,omitempty"`
	SSHPort       int    `json:"sshPort,omitempty"`
	SSHUser       string `json:"sshUser,omitempty"`
	SSHKeyPath    string `json:"sshKeyPath,omitempty"`
	SSHAgent      bool   `json:"sshAgent,omitempty"`
	SSHPassword   string `json:"-"`
	SSHPassphrase string `json:"-"`
}

// Settings are the layout and preference values remembered between launches.
type Settings struct {
	SidebarWidth    float32 `json:"sidebarWidth,omitempty"`
	SidebarHidden   bool    `json:"sidebarHidden,omitempty"`
	ShowRecent      bool    `json:"showRecent,omitempty"`
	EditorSize      int     `json:"editorSize,omitempty"`
	SoftWrap        bool    `json:"softWrap,omitempty"`
	QueryLimit      int     `json:"queryLimit,omitempty"`
	QueryTimeout    int     `json:"queryTimeout,omitempty"` // seconds, zero disables the deadline
	SkipHistory     bool    `json:"skipHistory,omitempty"`
	ResultPercent   float32 `json:"resultPercent,omitempty"`
	LastConnection  string  `json:"lastConnection,omitempty"`
	Locale          string  `json:"locale,omitempty"`
	Theme           string  `json:"theme,omitempty"`           // "", light or dark
	TablePageSize   int     `json:"tablePageSize,omitempty"`   // 0 uses the default 200
	SkipConfirm     bool    `json:"skipConfirm,omitempty"`     // skip the destructive SQL confirmation
	NoUpdateCheck   bool    `json:"noUpdateCheck,omitempty"`   // do not check for updates at launch
	SkippedUpdate   string  `json:"skippedUpdate,omitempty"`   // version the user chose to skip
	Prereleases     bool    `json:"prereleases,omitempty"`     // also offer prerelease versions
	LastUpdateCheck int64   `json:"lastUpdateCheck,omitempty"` // unix seconds of the last update check
}

// TabState is one restored tab in the saved session.
type TabState struct {
	Pinned       bool   `json:"pinned,omitempty"`
	Named        bool   `json:"named,omitempty"`
	Cursor       int    `json:"cursor,omitempty"`
	FileDigest   string `json:"fileDigest,omitempty"`
	Kind         string `json:"kind"` // query, table, redis, redis-console
	ConnectionID string `json:"connectionId,omitempty"`
	Title        string `json:"title,omitempty"`
	SQL          string `json:"sql,omitempty"`
	FilePath     string `json:"filePath,omitempty"`
	Namespace    string `json:"namespace,omitempty"`
	Table        string `json:"table,omitempty"`
	Subview      int    `json:"subview,omitempty"`
	Key          string `json:"key,omitempty"`
}

// SessionState is the set of open tabs and counters remembered between
// launches. Active is the index in Tabs of the active tab, or -1.
type SessionState struct {
	Tabs       []TabState `json:"tabs,omitempty"`
	Active     int        `json:"active"`
	QuerySeq   int        `json:"querySeq,omitempty"`
	ConsoleSeq int        `json:"consoleSeq,omitempty"`
}

// HistoryEntry is one executed query or script.
type HistoryEntry struct {
	ID             string    `json:"id"`
	ConnectionID   string    `json:"connectionId"`
	ConnectionName string    `json:"connectionName,omitempty"`
	SQL            string    `json:"sql"`
	Success        bool      `json:"success"`
	Rows           int64     `json:"rows,omitempty"`
	ElapsedMS      int64     `json:"elapsedMs,omitempty"`
	At             time.Time `json:"at"`
	Error          string    `json:"error,omitempty"`
}

// SecretStore keeps passwords out of the main data file.
type SecretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// MemorySecrets is an in-memory SecretStore for tests.
type MemorySecrets struct {
	mu sync.Mutex
	m  map[string]string
}

// NewMemorySecrets returns an empty in-memory secret store.
func NewMemorySecrets() *MemorySecrets { return &MemorySecrets{m: map[string]string{}} }

// Get returns the secret under key, or "" when absent.
func (m *MemorySecrets) Get(key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.m[key], nil
}

// Set stores a secret.
func (m *MemorySecrets) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.m[key] = value
	return nil
}

// Delete removes a secret.
func (m *MemorySecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, key)
	return nil
}

// FileSecrets is a fallback for systems without a working keychain: secrets
// live in a JSON file readable only by the current user.
type FileSecrets struct {
	mu   sync.Mutex
	path string
}

// NewFileSecrets stores secrets in path.
func NewFileSecrets(path string) *FileSecrets { return &FileSecrets{path: path} }

func (f *FileSecrets) load() map[string]string {
	m := map[string]string{}
	data, err := os.ReadFile(f.path)
	if err == nil {
		_ = json.Unmarshal(data, &m)
	}
	return m
}

// Get returns the secret under key.
func (f *FileSecrets) Get(key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.load()[key], nil
}

// Set stores a secret, writing the file with owner-only permissions.
func (f *FileSecrets) Set(key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.load()
	m[key] = value
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(f.path), 0o700); err != nil {
		return err
	}
	tmp := f.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f.path)
}

// Delete removes a secret.
func (f *FileSecrets) Delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.load()
	if _, ok := m[key]; !ok {
		return nil
	}
	delete(m, key)
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(f.path, data, 0o600)
}

// Store is the app's saved state.
type Store struct {
	mu          sync.Mutex
	path        string
	secrets     SecretStore
	connections []Connection
	history     []HistoryEntry
	snippets    []Snippet
	settings    Settings
	session     SessionState
}

// DefaultDir is the directory the app keeps its files in, overridable with
// MYDB_HOME for tests, scripts and portable installs.
func DefaultDir() string {
	if dir := strings.TrimSpace(os.Getenv("MYDB_HOME")); dir != "" {
		return dir
	}
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".mydb")
	}
	return filepath.Join(dir, "mydb")
}

const fileName = "mydb.json"
const maxHistory = 200

type dataFile struct {
	Connections []Connection   `json:"connections"`
	History     []HistoryEntry `json:"history,omitempty"`
	Snippets    []Snippet      `json:"snippets,omitempty"`
	Settings    Settings       `json:"settings,omitempty"`
	Session     SessionState   `json:"session,omitempty"`
}

// Open loads the store in dir, creating it when needed. A corrupt file is
// moved aside as mydb.json.bak so the app can still start.
func Open(dir string, secrets SecretStore) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, fileName), secrets: secrets, session: SessionState{Active: -1}}
	data, err := os.ReadFile(s.path)
	if err == nil {
		var df dataFile
		if jerr := json.Unmarshal(data, &df); jerr != nil {
			_ = os.WriteFile(s.path+".bak", data, 0o600)
		} else {
			s.connections = df.Connections
			s.history = df.History
			s.snippets = df.Snippets
			s.settings = df.Settings
			s.session = df.Session
			if s.session.Active == 0 && len(s.session.Tabs) == 0 {
				s.session.Active = -1
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return s, nil
}

// NewMemory creates a store with no backing file, for tests.
func NewMemory(secrets SecretStore) *Store {
	if secrets == nil {
		secrets = NewMemorySecrets()
	}
	return &Store{secrets: secrets}
}

func newID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func secretKey(id string) string      { return "password:" + id }
func sshPasswordKey(id string) string { return "ssh-password:" + id }
func sshPhraseKey(id string) string   { return "ssh-passphrase:" + id }

// Connections returns the saved connections, in display order. Passwords
// are not read here so startup never waits on a keychain; call Password for
// the one being connected.
func (s *Store) Connections() []Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Connection, len(s.connections))
	copy(out, s.connections)
	for i := range out {
		out[i].Password = ""
		out[i].SSHPassword = ""
		out[i].SSHPassphrase = ""
	}
	return out
}

func clearSecrets(c *Connection) {
	c.Password = ""
	c.SSHPassword = ""
	c.SSHPassphrase = ""
}

func (s *Store) sessionSecretLocked(id, kind string) string {
	private := kind == "password" || kind == "ssh-password" || kind == "ssh-passphrase"
	if s.secrets == nil || !private {
		for _, c := range s.connections {
			if c.ID != id {
				continue
			}
			switch kind {
			case "password":
				return c.Password
			case "ssh-password":
				return c.SSHPassword
			case "ssh-passphrase":
				return c.SSHPassphrase
			}
		}
		return ""
	}
	key := secretKey(id)
	switch kind {
	case "ssh-password":
		key = sshPasswordKey(id)
	case "ssh-passphrase":
		key = sshPhraseKey(id)
	}
	v, err := s.secrets.Get(key)
	if err != nil {
		return ""
	}
	return v
}

// Password returns the saved database password of a connection.
func (s *Store) Password(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionSecretLocked(id, "password")
}

// SSHPassword returns the saved SSH password of a connection.
func (s *Store) SSHPassword(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionSecretLocked(id, "ssh-password")
}

// SSHPassphrase returns the saved passphrase of a connection's SSH key.
func (s *Store) SSHPassphrase(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionSecretLocked(id, "ssh-passphrase")
}

func (s *Store) saveSessionSecretLocked(id, kind, value string) error {
	if s.secrets == nil {
		return nil
	}
	key := secretKey(id)
	switch kind {
	case "ssh-password":
		key = sshPasswordKey(id)
	case "ssh-passphrase":
		key = sshPhraseKey(id)
	}
	if value == "" {
		return s.secrets.Delete(key)
	}
	return s.secrets.Set(key, value)
}

// Connection returns one saved connection.
func (s *Store) Connection(id string) (Connection, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.connections {
		if c.ID == id {
			clearSecrets(&c)
			return c, true
		}
	}
	return Connection{}, false
}

// SaveConnection adds or updates a connection and stores its password.
// Empty Name or Kind are filled with defaults. It returns the saved copy
// with its ID assigned.
func (s *Store) SaveConnection(c Connection) (Connection, error) {
	return s.saveConnection(c, false)
}

// SaveImportedConnection adds or updates an imported connection. When the
// imported entry omits passwords, secrets already saved for the same ID are
// kept instead of being cleared.
func (s *Store) SaveImportedConnection(c Connection) (Connection, error) {
	return s.saveConnection(c, true)
}

func (s *Store) saveConnection(c Connection, preserveSecrets bool) (Connection, error) {
	c.Name = strings.TrimSpace(c.Name)
	c.Kind = strings.ToLower(strings.TrimSpace(c.Kind))
	if c.Name == "" {
		if c.Kind == "sqlite" {
			base := filepath.Base(c.File)
			base = strings.TrimSuffix(base, filepath.Ext(base))
			if base != "" && base != "." {
				c.Name = base
			}
		}
		if c.Name == "" {
			c.Name = strings.ToUpper(c.Kind)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i := range s.connections {
		if s.connections[i].ID == c.ID {
			idx = i
			break
		}
	}
	if idx >= 0 && preserveSecrets {
		if c.Password == "" {
			c.Password = s.sessionSecretLocked(c.ID, "password")
		}
		if c.SSHPassword == "" {
			c.SSHPassword = s.sessionSecretLocked(c.ID, "ssh-password")
		}
		if c.SSHPassphrase == "" {
			c.SSHPassphrase = s.sessionSecretLocked(c.ID, "ssh-passphrase")
		}
	}
	if idx < 0 {
		if c.ID == "" || s.hasIDLocked(c.ID) {
			c.ID = newID()
		}
		s.connections = append(s.connections, c)
		idx = len(s.connections) - 1
	} else {
		s.connections[idx] = c
	}
	if s.secrets != nil {
		for _, sec := range []struct{ kind, value string }{
			{"password", c.Password},
			{"ssh-password", c.SSHPassword},
			{"ssh-passphrase", c.SSHPassphrase},
		} {
			if err := s.saveSessionSecretLocked(c.ID, sec.kind, sec.value); err != nil {
				return c, err
			}
		}
	}
	saved := s.connections[idx]
	saved.Password = c.Password
	saved.SSHPassword = c.SSHPassword
	saved.SSHPassphrase = c.SSHPassphrase
	if err := s.saveLocked(); err != nil {
		return saved, err
	}
	return saved, nil
}

func (s *Store) hasIDLocked(id string) bool {
	for _, c := range s.connections {
		if c.ID == id {
			return true
		}
	}
	return false
}

// DeleteConnection removes a connection and its saved password.
func (s *Store) DeleteConnection(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.connections[:0]
	found := false
	for _, c := range s.connections {
		if c.ID == id {
			found = true
			continue
		}
		out = append(out, c)
	}
	s.connections = out
	if found && s.secrets != nil {
		_ = s.secrets.Delete(secretKey(id))
		_ = s.secrets.Delete(sshPasswordKey(id))
		_ = s.secrets.Delete(sshPhraseKey(id))
	}
	if s.settings.LastConnection == id {
		s.settings.LastConnection = ""
	}
	return s.saveLocked()
}

// AddHistory prepends an entry to the history and trims old ones.
func (s *Store) AddHistory(h HistoryEntry) HistoryEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	if h.ID == "" {
		h.ID = newID()
	}
	if h.At.IsZero() {
		h.At = time.Now()
	}
	s.history = append([]HistoryEntry{h}, s.history...)
	if len(s.history) > maxHistory {
		s.history = s.history[:maxHistory]
	}
	_ = s.saveLocked()
	return h
}

// History returns the entries, newest first.
func (s *Store) History() []HistoryEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]HistoryEntry(nil), s.history...)
}

// DeleteHistory removes one entry.
func (s *Store) DeleteHistory(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.history[:0]
	for _, h := range s.history {
		if h.ID != id {
			out = append(out, h)
		}
	}
	s.history = out
	return s.saveLocked()
}

// ClearHistory removes every history entry.
func (s *Store) ClearHistory() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.history = nil
	return s.saveLocked()
}

// Settings returns the saved layout and preferences.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.settings
}

// SaveSettings replaces the settings and persists them.
func (s *Store) SaveSettings(v Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = v
	return s.saveLocked()
}

// Session returns the remembered tabs and counters.
func (s *Store) Session() SessionState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.session
	out.Tabs = append([]TabState(nil), s.session.Tabs...)
	return out
}

// SaveSession replaces the remembered tabs and persists them.
func (s *Store) SaveSession(v SessionState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	v.Tabs = append([]TabState(nil), v.Tabs...)
	s.session = v
	return s.saveLocked()
}

// Save writes the data file now.
func (s *Store) Save() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.saveLocked()
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	df := dataFile{Connections: s.connections, History: s.history, Snippets: s.snippets, Settings: s.settings, Session: s.session}
	if df.Connections == nil {
		df.Connections = []Connection{}
	}
	data, err := json.MarshalIndent(df, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
