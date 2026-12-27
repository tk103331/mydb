// Package tunnel opens a local TCP listener that forwards connections to a
// database server through an SSH connection. Database drivers connect to the
// local listener as if the server were on localhost.
package tunnel

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Config describes how to reach the SSH server.
type Config struct {
	Host       string
	Port       int
	User       string
	Password   string // password authentication; empty to skip
	KeyPath    string // private key file; empty to skip
	Passphrase string // passphrase for an encrypted private key
	UseAgent   bool   // authenticate with keys from $SSH_AUTH_SOCK
	// KnownHostsPath is a known_hosts file (in addition to ~/.ssh/known_hosts)
	// where trusted host keys are read from and newly accepted keys are
	// appended. Empty disables reading and trust-on-first-use recording.
	KnownHostsPath string
	// AcceptNewHostKeys trusts a host whose key is not in known_hosts yet and
	// records it in KnownHostsPath (trust on first use). Keys that are listed
	// but differ are always rejected.
	AcceptNewHostKeys bool
	// HostKeyCallback overrides host key verification entirely, for tests.
	HostKeyCallback ssh.HostKeyCallback
}

// UnknownHostKeyError is returned when the SSH server's key is not in
// known_hosts and trust-on-first-use is disabled.
type UnknownHostKeyError struct {
	Host        string
	KeyType     string
	Fingerprint string
}

func (e *UnknownHostKeyError) Error() string {
	return fmt.Sprintf("SSH host %s is not trusted yet: %s key %s is not in known_hosts; add it with ssh-keyscan or enable trust on first use", e.Host, e.KeyType, e.Fingerprint)
}

// HostKeyMismatchError is returned when the server presents a different key
// than the one recorded in known_hosts.
type HostKeyMismatchError struct {
	Host        string
	Fingerprint string
	Expected    []string
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("SSH host %s presented an unknown key %s that does not match known_hosts (expected %s); possible man-in-the-middle attack", e.Host, e.Fingerprint, strings.Join(e.Expected, ", "))
}

// Normalize fills default ports and trims whitespace.
func (c Config) Normalize() Config {
	c.Host = strings.TrimSpace(c.Host)
	c.User = strings.TrimSpace(c.User)
	c.KeyPath = strings.TrimSpace(c.KeyPath)
	if c.Host != "" && c.Port == 0 {
		c.Port = 22
	}
	return c
}

// Addr returns host:port of the SSH server.
func (c Config) Addr() string {
	c = c.Normalize()
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

// Tunnel is a running local TCP forwarder to a target through SSH.
type Tunnel struct {
	client *ssh.Client
	ln     net.Listener
	target string
	once   sync.Once
}

// OpenSSHKey reads and parses a private key file, accepting the formats
// OpenSSH produces (RSA, ECDSA, Ed25519), optionally encrypted with a
// passphrase.
func OpenSSHKey(path, passphrase string) (ssh.Signer, error) {
	path = ExpandHome(strings.TrimSpace(path))
	if path == "" {
		return nil, errors.New("no private key path given")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if passphrase != "" {
		signer, err := ssh.ParsePrivateKeyWithPassphrase(data, []byte(passphrase))
		if err != nil {
			return nil, fmt.Errorf("parse encrypted private key (check the passphrase): %w", err)
		}
		return signer, nil
	}
	signer, err := ssh.ParsePrivateKey(data)
	if err != nil {
		return nil, fmt.Errorf("parse private key (is it encrypted? enter its passphrase): %w", err)
	}
	return signer, nil
}

// ExpandHome expands a leading ~ or ~/ to the user's home directory.
func ExpandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(path, "~"), string(filepath.Separator)))
		}
	}
	return path
}

func authMethods(cfg Config) ([]ssh.AuthMethod, func(), error) {
	var methods []ssh.AuthMethod
	cleanup := func() {}
	if cfg.Password != "" {
		methods = append(methods, ssh.Password(cfg.Password))
	}
	if cfg.KeyPath != "" {
		signer, err := OpenSSHKey(cfg.KeyPath, cfg.Passphrase)
		if err != nil {
			return nil, cleanup, err
		}
		methods = append(methods, ssh.PublicKeys(signer))
	}
	if cfg.UseAgent {
		sock := strings.TrimSpace(os.Getenv("SSH_AUTH_SOCK"))
		if sock == "" {
			return nil, cleanup, errors.New("ssh-agent is not available: SSH_AUTH_SOCK is not set")
		}
		conn, err := net.DialTimeout("unix", sock, 5*time.Second)
		if err != nil {
			return nil, cleanup, fmt.Errorf("connect to ssh-agent: %w", err)
		}
		ag := agent.NewClient(conn)
		signers, err := ag.Signers()
		if err != nil {
			_ = conn.Close()
			return nil, cleanup, fmt.Errorf("list ssh-agent keys: %w", err)
		}
		if len(signers) == 0 {
			_ = conn.Close()
			return nil, cleanup, errors.New("ssh-agent has no keys loaded")
		}
		methods = append(methods, ssh.PublicKeys(signers...))
		prev := cleanup
		cleanup = func() { _ = conn.Close(); prev() }
	}
	if len(methods) == 0 {
		return nil, cleanup, errors.New("SSH needs a password, a private key or ssh-agent")
	}
	return methods, cleanup, nil
}

var knownHostsMu sync.Mutex

// hostKeyCallback builds the host key verifier for cfg. It checks the
// configured known_hosts path and ~/.ssh/known_hosts, optionally records an
// unknown key in cfg.KnownHostsPath (trust on first use), and always rejects
// a key that differs from a recorded one.
func hostKeyCallback(cfg Config) (ssh.HostKeyCallback, error) {
	if cfg.HostKeyCallback != nil {
		return cfg.HostKeyCallback, nil
	}
	var files []string
	appPath := ExpandHome(strings.TrimSpace(cfg.KnownHostsPath))
	if appPath != "" {
		if _, err := os.Stat(appPath); err == nil {
			files = append(files, appPath)
		} else if !os.IsNotExist(err) {
			return nil, fmt.Errorf("read SSH known_hosts %s: %w", appPath, err)
		}
	}
	if home, err := os.UserHomeDir(); err == nil {
		userPath := filepath.Join(home, ".ssh", "known_hosts")
		if userPath != appPath {
			if _, err := os.Stat(userPath); err == nil {
				files = append(files, userPath)
			}
		}
	}
	var check ssh.HostKeyCallback
	if len(files) > 0 {
		var err error
		check, err = knownhosts.New(files...)
		if err != nil {
			return nil, fmt.Errorf("read SSH known_hosts: %w", err)
		}
	}
	return func(hostname string, remote net.Addr, key ssh.PublicKey) error {
		fp := ssh.FingerprintSHA256(key)
		if check != nil {
			err := check(hostname, remote, key)
			if err == nil {
				return nil
			}
			var ke *knownhosts.KeyError
			if !errors.As(err, &ke) {
				return err
			}
			if len(ke.Want) > 0 {
				expected := make([]string, 0, len(ke.Want))
				for _, w := range ke.Want {
					expected = append(expected, ssh.FingerprintSHA256(w.Key))
				}
				return &HostKeyMismatchError{Host: hostname, Fingerprint: fp, Expected: expected}
			}
		}
		if !cfg.AcceptNewHostKeys || appPath == "" {
			return &UnknownHostKeyError{Host: hostname, KeyType: key.Type(), Fingerprint: fp}
		}
		line := knownhosts.Line([]string{knownhosts.Normalize(hostname)}, key)
		knownHostsMu.Lock()
		defer knownHostsMu.Unlock()
		if err := os.MkdirAll(filepath.Dir(appPath), 0o700); err != nil {
			return fmt.Errorf("record SSH host key: %w", err)
		}
		f, err := os.OpenFile(appPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return fmt.Errorf("record SSH host key: %w", err)
		}
		_, werr := f.WriteString(line + "\n")
		cerr := f.Close()
		if werr != nil {
			return fmt.Errorf("record SSH host key: %w", werr)
		}
		if cerr != nil {
			return fmt.Errorf("record SSH host key: %w", cerr)
		}
		return nil
	}, nil
}

// Open connects to the SSH server and starts listening on 127.0.0.1 for
// forwarded connections to targetHost:targetPort. Close the Tunnel when the
// database session is closed.
//
// Host keys are verified against KnownHostsPath and ~/.ssh/known_hosts; with
// AcceptNewHostKeys an unknown host's key is recorded in KnownHostsPath on
// first use, and a changed key is always rejected.
func Open(ctx context.Context, cfg Config, targetHost string, targetPort int) (*Tunnel, error) {
	cfg = cfg.Normalize()
	if cfg.Host == "" {
		return nil, errors.New("SSH host is required")
	}
	if cfg.User == "" {
		return nil, errors.New("SSH user is required")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, fmt.Errorf("invalid SSH port %d", cfg.Port)
	}
	auths, cleanupAuth, err := authMethods(cfg)
	if err != nil {
		return nil, err
	}
	defer cleanupAuth()
	hostKeys, err := hostKeyCallback(cfg)
	if err != nil {
		return nil, err
	}
	sshCfg := &ssh.ClientConfig{
		User:            cfg.User,
		Auth:            auths,
		HostKeyCallback: hostKeys,
		Timeout:         10 * time.Second,
	}
	addr := cfg.Addr()
	dialer := net.Dialer{Timeout: 10 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect to SSH server %s: %w", addr, err)
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = raw.SetDeadline(deadline)
	}
	conn, chans, reqs, err := ssh.NewClientConn(raw, addr, sshCfg)
	if err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("SSH handshake with %s@%s failed: %w", cfg.User, addr, err)
	}
	_ = raw.SetDeadline(time.Time{})
	client := ssh.NewClient(conn, chans, reqs)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("local listener for SSH tunnel: %w", err)
	}
	t := &Tunnel{
		client: client,
		ln:     ln,
		target: net.JoinHostPort(targetHost, strconv.Itoa(targetPort)),
	}
	go t.serve()
	return t, nil
}

// Endpoint returns the local 127.0.0.1 address drivers should connect to.
func (t *Tunnel) Endpoint() (host string, port int) {
	addr := t.ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

// Target returns the remote host:port that forwarded connections reach.
func (t *Tunnel) Target() string { return t.target }

// Close stops accepting connections and closes the SSH connection and every
// forwarded connection with it.
func (t *Tunnel) Close() error {
	var err error
	t.once.Do(func() {
		_ = t.ln.Close()
		err = t.client.Close()
	})
	return err
}

func (t *Tunnel) serve() {
	for {
		local, err := t.ln.Accept()
		if err != nil {
			return
		}
		go t.forward(local)
	}
}

func (t *Tunnel) forward(local net.Conn) {
	defer local.Close()
	remote, err := t.client.Dial("tcp", t.target)
	if err != nil {
		return
	}
	defer remote.Close()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(remote, local)
		closeWrite(remote)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(local, remote)
		closeWrite(local)
	}()
	wg.Wait()
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}
