package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"golang.org/x/crypto/ssh"

	"mydb/internal/store"
)

// startTestSSHServer runs an in-process SSH server that accepts a password
// and/or a public key and forwards direct-tcpip channels to any destination.
func startTestSSHServer(t *testing.T, user, password string, allowed ssh.PublicKey) (string, int) {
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

func TestSSHValidationAndDialog(t *testing.T) {
	a, _ := newTestApp(t, true)
	dlg := a.seedConnDialog(store.Connection{Name: "Tunneled", Kind: "mysql", Host: "db.internal", Port: 3306, User: "app"}, "", "")
	if dlg.sshEnabled || dlg.sshPortStr != "22" {
		t.Fatalf("seed SSH state = %+v port=%q", dlg.sshEnabled, dlg.sshPortStr)
	}
	dlg.sshEnabled = true
	if _, msg := a.validateConn(dlg); msg != a.T("ssh_required_host") {
		t.Fatalf("missing SSH host msg = %q", msg)
	}
	dlg.conn.SSHHost = "bastion.example.com"
	dlg.sshPortStr = "nope"
	if _, msg := a.validateConn(dlg); msg != a.T("ssh_port_invalid") {
		t.Fatalf("bad SSH port msg = %q", msg)
	}
	dlg.sshPortStr = "2222"
	if _, msg := a.validateConn(dlg); msg != a.T("ssh_required_user") {
		t.Fatalf("missing SSH user msg = %q", msg)
	}
	dlg.conn.SSHUser = "jump"
	if _, msg := a.validateConn(dlg); msg != a.T("ssh_required_auth") {
		t.Fatalf("missing SSH auth msg = %q", msg)
	}
	dlg.conn.SSHPassword = "sshpw"
	conn, msg := a.validateConn(dlg)
	if msg != "" || conn.SSHHost != "bastion.example.com" || conn.SSHPort != 2222 || conn.SSHUser != "jump" || conn.SSHPassword != "sshpw" {
		t.Fatalf("valid SSH conn = %+v msg=%q", conn, msg)
	}

	// A key path alone satisfies SSH authentication.
	dlg2 := a.seedConnDialog(store.Connection{Name: "Key", Kind: "postgres", Host: "db.internal", User: "app", Database: "app"}, "", "")
	dlg2.sshEnabled = true
	dlg2.conn.SSHHost, dlg2.conn.SSHUser, dlg2.conn.SSHKeyPath = "bastion", "jump", "/keys/id_ed25519"
	if conn, msg := a.validateConn(dlg2); msg != "" || conn.SSHKeyPath != "/keys/id_ed25519" {
		t.Fatalf("key auth conn = %+v msg=%q", conn, msg)
	}

	// ssh-agent alone also satisfies SSH authentication.
	dlg3 := a.seedConnDialog(store.Connection{Name: "Agent", Kind: "postgres", Host: "db.internal", User: "app", Database: "app"}, "", "")
	dlg3.sshEnabled = true
	dlg3.conn.SSHHost, dlg3.conn.SSHUser, dlg3.conn.SSHAgent = "bastion", "jump", true
	if conn, msg := a.validateConn(dlg3); msg != "" || !conn.SSHAgent {
		t.Fatalf("agent auth conn = %+v msg=%q", conn, msg)
	}

	// Turning SSH off, or choosing SQLite, clears every SSH field.
	dlg.sshEnabled = false
	if conn, msg := a.validateConn(dlg); msg != "" || conn.SSHHost != "" || conn.SSHUser != "" || conn.SSHPassword != "" || conn.SSHPort != 0 || conn.SSHAgent {
		t.Fatalf("disabled SSH fields not cleared: %+v msg=%q", conn, msg)
	}
	sq := a.seedConnDialog(store.Connection{Name: "Local", Kind: "sqlite", File: "/tmp/local.db"}, "", "")
	sq.sshEnabled = true
	sq.conn.SSHHost, sq.conn.SSHUser, sq.conn.SSHPassword = "h", "u", "p"
	if conn, msg := a.validateConn(sq); msg != "" || conn.SSHHost != "" || conn.SSHPassword != "" {
		t.Fatalf("sqlite should not keep SSH fields: %+v msg=%q", conn, msg)
	}

	// Editing an existing saved connection preloads its SSH secret.
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveConnection(store.Connection{
		Name: "Saved", Kind: "postgres", Host: "db", Port: 5432, User: "app", Database: "app",
		SSHHost: "bastion", SSHPort: 2222, SSHUser: "jump", SSHPassword: "savedssh",
	})
	if err != nil {
		t.Fatal(err)
	}
	a2, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a2.lang = "en"
	a2.openConnDialog(saved.ID)
	if a2.connDlg == nil || !a2.connDlg.sshEnabled || a2.connDlg.conn.SSHPassword != "savedssh" || a2.connDlg.sshPortStr != "2222" {
		t.Fatalf("edit dialog SSH preload = %+v", a2.connDlg)
	}

	// Render the dialog with the SSH section expanded.
	tt := ui.NewTester(a.view, 1360, 900)
	dlg.sshEnabled = true
	a.connDlg = dlg
	tt.Frame()
	for _, want := range []string{"Connect through an SSH tunnel", "SSH host", "SSH port", "SSH user", "Private key file", "Key passphrase", "Use ssh-agent keys"} {
		if !tt.HasText(want) {
			t.Fatalf("SSH dialog field %q missing: %v", want, tt.Texts())
		}
	}
	saveTesterShot(t, "47-ssh-connection-dialog", tt)
}

func TestSSHConnectErrorPaths(t *testing.T) {
	sshHost, sshPort := startTestSSHServer(t, "jumpuser", "jumppw", nil)
	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveConnection(store.Connection{
		Name: "Tunneled MySQL", Kind: "mysql", Host: "127.0.0.1", Port: 1, User: "root",
		SSHHost: sshHost, SSHPort: sshPort, SSHUser: "jumpuser", SSHPassword: "wrong",
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	a.connect(a.selected())
	c := a.selected()
	if c.status != ConnError || c.tunnel != nil {
		t.Fatalf("wrong SSH password should fail before dialing: status=%v tunnel=%v err=%q", c.status, c.tunnel, c.errMsg)
	}
	if !strings.Contains(c.errMsg, "SSH tunnel") || !strings.Contains(c.errMsg, "handshake") {
		t.Fatalf("wrong SSH password error = %q", c.errMsg)
	}

	// Correct SSH password: the tunnel opens, then the database dial
	// through it fails because nothing listens on the target port.
	saved.SSHPassword = "jumppw"
	saved2, err := st.SaveConnection(saved)
	if err != nil {
		t.Fatal(err)
	}
	a.applySavedConn(saved2, false)
	c = a.selected()
	if c.status != ConnError || c.tunnel != nil {
		t.Fatalf("expected DB failure through tunnel: status=%v tunnel=%v err=%q", c.status, c.tunnel, c.errMsg)
	}
	if !strings.Contains(c.errMsg, "through SSH tunnel to 127.0.0.1:1") {
		t.Fatalf("tunnel DB error = %q", c.errMsg)
	}
}

func TestLiveSSHTunnelConnection(t *testing.T) {
	raw := os.Getenv("MYDB_TEST_REDIS")
	if strings.TrimSpace(raw) == "" {
		t.Skip("MYDB_TEST_REDIS not set; skipping live SSH tunnel test")
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("MYDB_TEST_REDIS: %v", err)
	}
	port, _ := strconv.Atoi(u.Port())
	pw, _ := u.User.Password()
	db := strings.TrimPrefix(u.Path, "/")

	// SSH server accepting both password and a public key.
	clientPub, clientPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(clientPub)
	if err != nil {
		t.Fatal(err)
	}
	sshHost, sshPort := startTestSSHServer(t, "tunneluser", "tunnelpw", sshPub)

	dir := t.TempDir()
	secrets := store.NewMemorySecrets()
	st, err := store.Open(dir, secrets)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := st.SaveConnection(store.Connection{
		Name: "Tunneled Redis", Kind: "redis",
		Host: u.Hostname(), Port: port, Database: db, SSLMode: "disable", Password: pw,
		SSHHost: sshHost, SSHPort: sshPort, SSHUser: "tunneluser", SSHPassword: "tunnelpw",
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := New(Options{Dir: dir, Secrets: secrets, Version: "test", Async: func(f func()) { f() }, Post: func(f func()) { f() }})
	if err != nil {
		t.Fatal(err)
	}
	a.lang = "en"
	tt := ui.NewTester(a.view, 1360, 900)
	a.connect(a.selected())
	tt.Frame()
	c := a.selected()
	if c.status != ConnReady || c.redis == nil || c.tunnel == nil {
		t.Fatalf("redis through SSH tunnel failed: status=%v err=%q", c.status, c.errMsg)
	}
	if !strings.HasPrefix(c.version, "Redis ") {
		t.Fatalf("version = %q", c.version)
	}
	ctx := context.Background()
	if err := c.redis.SetString(ctx, "ssh:tunnel:test", "through ssh"); err != nil {
		t.Fatalf("redis write through tunnel: %v", err)
	}
	v, err := c.redis.GetValue(ctx, "ssh:tunnel:test", 10)
	if err != nil || v.StringValue.Text != "through ssh" {
		t.Fatalf("redis read through tunnel = %+v, %v", v, err)
	}
	_, _ = c.redis.Del(ctx, "ssh:tunnel:test")
	if !tt.HasText("Tunneled Redis") {
		t.Fatalf("sidebar missing connection: %v", tt.Texts())
	}

	// The dialog's Test Connection button works through SSH and preloads the
	// SSH password secret.
	a.openConnDialog(saved.ID)
	tt.Frame()
	dlg := a.connDlg
	if dlg == nil || !dlg.sshEnabled || dlg.conn.SSHPassword != "tunnelpw" || dlg.conn.SSHUser != "tunneluser" {
		t.Fatalf("dialog SSH preload = %+v", dlg)
	}
	a.testConnDialog(dlg)
	tt.Frame()
	if !dlg.testOK || !strings.Contains(dlg.testMsg, "Redis ") {
		t.Fatalf("test through SSH = ok:%v msg:%q", dlg.testOK, dlg.testMsg)
	}
	saveTesterShot(t, "48-ssh-tunnel-test-ok", tt)
	a.connDlg = nil
	tt.Frame()

	// Key authentication with an encrypted private key.
	block, err := ssh.MarshalPrivateKeyWithPassphrase(clientPriv, "test", []byte("keypass"))
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := saved
	cfg.SSHPassword = ""
	cfg.SSHKeyPath = keyPath
	cfg.SSHPassphrase = "keypass"
	savedKey, err := st.SaveConnection(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.applySavedConn(savedKey, false)
	tt.Frame()
	c = a.selected()
	if c.status != ConnReady || c.tunnel == nil {
		t.Fatalf("redis through SSH key auth failed: status=%v err=%q", c.status, c.errMsg)
	}

	// Disconnect closes the SSH tunnel and its local endpoint.
	tun := c.tunnel
	h, p := tun.Endpoint()
	a.disconnect(c)
	if c.redis != nil || c.tunnel != nil {
		t.Fatal("disconnect kept session or tunnel")
	}
	if conn, err := net.DialTimeout("tcp", net.JoinHostPort(h, strconv.Itoa(p)), time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("tunnel endpoint still open after disconnect")
	}
	// Reconnect still works with the saved encrypted key.
	a.connect(c)
	tt.Frame()
	if c.status != ConnReady || c.tunnel == nil {
		t.Fatalf("reconnect through SSH key failed: status=%v err=%q", c.status, c.errMsg)
	}
	a.disconnect(c)
}
