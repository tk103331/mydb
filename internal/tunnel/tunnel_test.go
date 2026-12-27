package tunnel

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
	"golang.org/x/crypto/ssh/knownhosts"
)

// echoServer starts a TCP server that echoes everything it receives.
func echoServer(t *testing.T) (string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}(c)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

// sshServer starts a tiny in-process SSH server that supports password
// and public key auth and forwards direct-tcpip channels.
func sshServer(t *testing.T, user, password string, allowed ssh.PublicKey) (string, int) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if c.User() == user && string(pw) == password {
				return nil, nil
			}
			return nil, fmt.Errorf("authentication failed")
		},
	}
	if allowed != nil {
		cfg.PublicKeyCallback = func(c ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if c.User() == user && bytes.Equal(key.Marshal(), allowed.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("unknown public key")
		}
	}
	cfg.AddHostKey(hostSigner)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	})
	go func() {
		for {
			raw, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, raw)
			mu.Unlock()
			go func(raw net.Conn) {
				sconn, chans, reqs, err := ssh.NewServerConn(raw, cfg)
				if err != nil {
					_ = raw.Close()
					return
				}
				defer sconn.Close()
				go ssh.DiscardRequests(reqs)
				for newCh := range chans {
					if newCh.ChannelType() != "direct-tcpip" {
						_ = newCh.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					var payload struct {
						DestAddr   string
						DestPort   uint32
						OriginAddr string
						OriginPort uint32
					}
					if err := ssh.Unmarshal(newCh.ExtraData(), &payload); err != nil {
						_ = newCh.Reject(ssh.ConnectionFailed, "bad payload")
						continue
					}
					target, err := net.DialTimeout("tcp", net.JoinHostPort(payload.DestAddr, strconv.Itoa(int(payload.DestPort))), 5*time.Second)
					if err != nil {
						_ = newCh.Reject(ssh.ConnectionFailed, "dial failed")
						continue
					}
					ch, chReqs, err := newCh.Accept()
					if err != nil {
						_ = target.Close()
						continue
					}
					go ssh.DiscardRequests(chReqs)
					go func(ch ssh.Channel, target net.Conn) {
						defer ch.Close()
						defer target.Close()
						var wg sync.WaitGroup
						wg.Add(2)
						go func() {
							defer wg.Done()
							_, _ = io.Copy(target, ch)
							if tc, ok := target.(*net.TCPConn); ok {
								_ = tc.CloseWrite()
							}
						}()
						go func() {
							defer wg.Done()
							_, _ = io.Copy(ch, target)
							_ = ch.CloseWrite()
						}()
						wg.Wait()
					}(ch, target)
				}
			}(raw)
		}
	}()
	addr := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", addr.Port
}

func echoThrough(t *testing.T, tun *Tunnel, msg string) {
	t.Helper()
	host, port := tun.Endpoint()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 5*time.Second)
	if err != nil {
		t.Fatalf("dial tunnel: %v", err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte(msg)); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, len(msg))
	if _, err := io.ReadFull(c, buf); err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(buf) != msg {
		t.Fatalf("echo = %q, want %q", buf, msg)
	}
}

func TestTunnelPasswordAuth(t *testing.T) {
	echoHost, echoPort := echoServer(t)
	sshHost, sshPort := sshServer(t, "tester", "secret", nil)
	tun, err := Open(context.Background(), Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "tester", Password: "secret"}, echoHost, echoPort)
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	if got, want := tun.Target(), net.JoinHostPort(echoHost, strconv.Itoa(echoPort)); got != want {
		t.Fatalf("target = %q, want %q", got, want)
	}
	echoThrough(t, tun, "hello through the tunnel")

	// Several connections at once share the tunnel.
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			echoThrough(t, tun, fmt.Sprintf("message-%d", i))
		}(i)
	}
	wg.Wait()

	// After Close, new connections cannot reach the local endpoint.
	host, port := tun.Endpoint()
	if err := tun.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), time.Second); err == nil {
		_ = c.Close()
		t.Fatal("tunnel still accepts connections after Close")
	}
}

func writeKeyFile(t *testing.T, block *pem.Block) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTunnelKeyAuthWithAndWithoutPassphrase(t *testing.T) {
	echoHost, echoPort := echoServer(t)
	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatal(err)
	}
	sshHost, sshPort := sshServer(t, "keyuser", "", sshPub)

	// Unencrypted OpenSSH private key.
	plainBlock, err := ssh.MarshalPrivateKey(clientPriv, "test")
	if err != nil {
		t.Fatal(err)
	}
	plainPath := writeKeyFile(t, plainBlock)
	tun, err := Open(context.Background(), Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "keyuser", KeyPath: plainPath}, echoHost, echoPort)
	if err != nil {
		t.Fatalf("key auth: %v", err)
	}
	echoThrough(t, tun, "key auth works")
	_ = tun.Close()

	// Encrypted key: needs the right passphrase.
	encBlock, err := ssh.MarshalPrivateKeyWithPassphrase(clientPriv, "test", []byte("keypass"))
	if err != nil {
		t.Fatal(err)
	}
	encPath := writeKeyFile(t, encBlock)
	if _, err := Open(context.Background(), Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "keyuser", KeyPath: encPath}, echoHost, echoPort); err == nil {
		t.Fatal("encrypted key without passphrase should fail")
	} else if !strings.Contains(err.Error(), "passphrase") {
		t.Fatalf("missing-passphrase error = %v", err)
	}
	if _, err := Open(context.Background(), Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "keyuser", KeyPath: encPath, Passphrase: "wrong"}, echoHost, echoPort); err == nil {
		t.Fatal("encrypted key with wrong passphrase should fail")
	}
	tun, err = Open(context.Background(), Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "keyuser", KeyPath: encPath, Passphrase: "keypass"}, echoHost, echoPort)
	if err != nil {
		t.Fatalf("encrypted key auth: %v", err)
	}
	echoThrough(t, tun, "passphrase works")
	_ = tun.Close()
}

func TestTunnelErrors(t *testing.T) {
	echoHost, echoPort := echoServer(t)
	sshHost, sshPort := sshServer(t, "tester", "secret", nil)
	ctx := context.Background()

	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "tester"}, echoHost, echoPort); err == nil || !strings.Contains(err.Error(), "or ssh-agent") {
		t.Fatalf("no auth err = %v", err)
	}
	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: "", User: "tester", Password: "x"}, echoHost, echoPort); err == nil {
		t.Fatal("missing host should fail")
	}
	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "", Password: "secret"}, echoHost, echoPort); err == nil {
		t.Fatal("missing user should fail")
	}
	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: 70000, User: "tester", Password: "secret"}, echoHost, echoPort); err == nil {
		t.Fatal("invalid port should fail")
	}
	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "tester", Password: "wrong"}, echoHost, echoPort); err == nil || !strings.Contains(err.Error(), "handshake") {
		t.Fatalf("wrong password err = %v", err)
	}
	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "tester", KeyPath: filepath.Join(t.TempDir(), "missing")}, echoHost, echoPort); err == nil {
		t.Fatal("missing key file should fail")
	}
	if _, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: "127.0.0.1", Port: 1, User: "tester", Password: "secret"}, echoHost, echoPort); err == nil || !strings.Contains(err.Error(), "connect to SSH server") {
		t.Fatalf("unreachable server err = %v", err)
	}
	// Destination unreachable: the tunnel opens, but forwarding fails and
	// the local connection closes without echoing.
	tun, err := Open(ctx, Config{HostKeyCallback: ssh.InsecureIgnoreHostKey(), Host: sshHost, Port: sshPort, User: "tester", Password: "secret"}, "127.0.0.1", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	host, port := tun.Endpoint()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), time.Second)
	if err == nil {
		_ = c.SetDeadline(time.Now().Add(3 * time.Second))
		_, _ = c.Write([]byte("x"))
		buf := make([]byte, 1)
		if _, rerr := c.Read(buf); rerr == nil {
			t.Fatal("expected forwarded connection to fail")
		}
		_ = c.Close()
	}
}

func TestConfigNormalizeAndExpandHome(t *testing.T) {
	cfg := Config{Host: "  example.com ", User: " me "}.Normalize()
	if cfg.Port != 22 || cfg.Addr() != "example.com:22" || cfg.User != "me" {
		t.Fatalf("normalize = %+v addr=%q", cfg, cfg.Addr())
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := ExpandHome("~/keys/id_ed25519"), filepath.Join(home, "keys", "id_ed25519"); got != want {
		t.Fatalf("ExpandHome = %q, want %q", got, want)
	}
	if got := ExpandHome("/abs/path"); got != "/abs/path" {
		t.Fatalf("absolute path changed: %q", got)
	}
}

func TestHostKeyVerificationAndTOFU(t *testing.T) {
	sshHost, sshPort := sshServer(t, "tester", "secret", nil)
	echoHost, echoPort := echoServer(t)
	ctx := context.Background()
	kh := filepath.Join(t.TempDir(), "known_hosts")

	// Without trust-on-first-use an unknown host is rejected with its fingerprint.
	_, err := Open(ctx, Config{Host: sshHost, Port: sshPort, User: "tester", Password: "secret", KnownHostsPath: kh}, echoHost, echoPort)
	var unknown *UnknownHostKeyError
	if !errors.As(err, &unknown) || unknown.Fingerprint == "" || unknown.KeyType == "" {
		t.Fatalf("unknown host err = %v", err)
	}
	if _, statErr := os.Stat(kh); !os.IsNotExist(statErr) {
		t.Fatalf("known_hosts must not be written without TOFU: %v", statErr)
	}

	// Trust on first use records the key and connects.
	tun, err := Open(ctx, Config{Host: sshHost, Port: sshPort, User: "tester", Password: "secret", KnownHostsPath: kh, AcceptNewHostKeys: true}, echoHost, echoPort)
	if err != nil {
		t.Fatalf("TOFU open: %v", err)
	}
	if err := tun.Close(); err != nil {
		t.Logf("close: %v", err)
	}
	info, err := os.Stat(kh)
	if err != nil {
		t.Fatalf("known_hosts not written: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("known_hosts permissions = %o, want 600", perm)
	}
	data, _ := os.ReadFile(kh)
	if !strings.Contains(string(data), "sshPort]") && !strings.Contains(string(data), ":"+strconv.Itoa(sshPort)+" ") {
		t.Fatalf("known_hosts line = %q", data)
	}
	if !strings.Contains(string(data), "ssh-ed25519 ") {
		t.Fatalf("known_hosts line missing key: %q", data)
	}

	// The recorded key is now trusted without TOFU.
	tun2, err := Open(ctx, Config{Host: sshHost, Port: sshPort, User: "tester", Password: "secret", KnownHostsPath: kh}, echoHost, echoPort)
	if err != nil {
		t.Fatalf("recorded key rejected: %v", err)
	}
	_ = tun2.Close()

	// A different key for the same host is a mismatch, even with TOFU on.
	_, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	otherSigner, err := ssh.NewSignerFromKey(otherPriv)
	if err != nil {
		t.Fatal(err)
	}
	line := knownhosts.Line([]string{knownhosts.Normalize(net.JoinHostPort(sshHost, strconv.Itoa(sshPort)))}, otherSigner.PublicKey())
	if err := os.WriteFile(kh, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = Open(ctx, Config{Host: sshHost, Port: sshPort, User: "tester", Password: "secret", KnownHostsPath: kh, AcceptNewHostKeys: true}, echoHost, echoPort)
	var mismatch *HostKeyMismatchError
	if !errors.As(err, &mismatch) || len(mismatch.Expected) == 0 || mismatch.Fingerprint == "" {
		t.Fatalf("mismatch err = %v", err)
	}
	if !strings.Contains(err.Error(), "man-in-the-middle") {
		t.Fatalf("mismatch message = %v", err)
	}
}

func TestSSHAgentAuth(t *testing.T) {
	echoHost, echoPort := echoServer(t)
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshHost, sshPort := sshServer(t, "agentuser", "unused", nil)
	// The server uses its own key; the agent key is the client's auth key.
	// Start a server that accepts the agent's public key instead.
	clientSigner, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	_ = sshHost
	_ = sshPort
	keyHost, keyPort := sshServer(t, "agentuser", "unused", clientSigner.PublicKey())
	_ = keyPort

	keyring := agent.NewKeyring()
	if err := keyring.Add(agent.AddedKey{PrivateKey: priv}); err != nil {
		t.Fatal(err)
	}
	sock := filepath.Join(t.TempDir(), "agent.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(keyring, c) }()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", sock)
	base := Config{Host: keyHost, Port: keyPort, User: "agentuser", UseAgent: true, HostKeyCallback: ssh.InsecureIgnoreHostKey()}
	tun, err := Open(context.Background(), base, echoHost, echoPort)
	if err != nil {
		t.Fatalf("agent open: %v", err)
	}
	defer tun.Close()
	if err := tun.forwardEcho(echoHost, echoPort); err != nil {
		t.Fatalf("forward through agent tunnel: %v", err)
	}

	// A missing agent socket gives a useful error.
	t.Setenv("SSH_AUTH_SOCK", "")
	if _, err := Open(context.Background(), base, echoHost, echoPort); err == nil || !strings.Contains(err.Error(), "SSH_AUTH_SOCK") {
		t.Fatalf("missing agent err = %v", err)
	}
	// An agent with no keys loaded is reported too.
	t.Setenv("SSH_AUTH_SOCK", sock)
	emptySock := filepath.Join(t.TempDir(), "empty.sock")
	emptyLn, err := net.Listen("unix", emptySock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = emptyLn.Close() })
	go func() {
		for {
			c, err := emptyLn.Accept()
			if err != nil {
				return
			}
			go func() { _ = agent.ServeAgent(agent.NewKeyring(), c) }()
		}
	}()
	t.Setenv("SSH_AUTH_SOCK", emptySock)
	if _, err := Open(context.Background(), base, echoHost, echoPort); err == nil || !strings.Contains(err.Error(), "no keys") {
		t.Fatalf("empty agent err = %v", err)
	}
}

// forwardEcho dials the tunnel and checks that bytes are echoed back.
func (t *Tunnel) forwardEcho(echoHost string, echoPort int) error {
	host, port := t.Endpoint()
	c, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write([]byte("ping")); err != nil {
		return err
	}
	buf := make([]byte, 4)
	if _, err := io.ReadFull(c, buf); err != nil {
		return err
	}
	if string(buf) != "ping" {
		return fmt.Errorf("echo = %q", buf)
	}
	_ = echoHost
	_ = echoPort
	return nil
}
